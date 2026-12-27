package acpadapter

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charmbracelet/log"
)

// source serves one archive source and counts the requests it receives.
func source(t *testing.T, handler http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

func serve(body []byte) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &out
}

func requireBinary(t *testing.T, manager *Manager, want string) {
	t.Helper()
	launch, err := manager.ResolveAdapter(t.Context(), "codex")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(launch.Command); err != nil || string(got) != want {
		t.Fatalf("installed binary = %q, %v, want %q", got, err, want)
	}
}

func TestOwnCopyIsTriedFirst(t *testing.T) {
	body := testTarball(t, map[string]string{"tool": "ok"})
	var asked string
	mirror, _ := source(t, func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Path
		_, _ = w.Write(body)
	})
	upstream, upstreamRequests := source(t, serve(body))
	manager := testManager(t, t.TempDir(), upstream, "codex", manifestAsset{URL: upstream.URL + "/a.tar.gz", SHA256: sha256Hex(body), Binary: "tool"})
	manager.mirror = mirror.URL
	requireBinary(t, manager, "ok")
	spec, err := manager.resolveSpec("codex")
	if err != nil {
		t.Fatal(err)
	}
	if want := "/codex-1.2.3-" + spec.Platform + ".tar.gz"; asked != want {
		t.Fatalf("own copy path = %q, want %q", asked, want)
	}
	if upstreamRequests.Load() != 0 {
		t.Fatal("upstream was contacted although our copy was good")
	}
}

func TestBadOwnCopyFallsThroughToUpstream(t *testing.T) {
	body := testTarball(t, map[string]string{"tool": "ok"})
	cases := map[string]struct {
		handler http.HandlerFunc
		logged  bool
	}{
		"missing":        {handler: http.NotFound},
		"wrong checksum": {handler: serve(testTarball(t, map[string]string{"tool": "evil"})), logged: true},
		"cut off": {handler: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			_, _ = w.Write(body[:len(body)/2])
		}},
		"hang before headers": {handler: func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }},
		"hang in body": {handler: func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(body[:len(body)/2])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			out := captureLog(t)
			mirror, mirrorRequests := source(t, c.handler)
			upstream, _ := source(t, serve(body))
			manager := testManager(t, t.TempDir(), upstream, "codex", manifestAsset{URL: upstream.URL + "/a.tar.gz", SHA256: sha256Hex(body), Binary: "tool"})
			manager.mirror = mirror.URL
			manager.stall = 200 * time.Millisecond
			requireBinary(t, manager, "ok")
			if mirrorRequests.Load() != 1 {
				t.Fatalf("own copy requests = %d", mirrorRequests.Load())
			}
			if logged := strings.Contains(out.String(), "mismatch"); logged != c.logged {
				t.Fatalf("log = %q", out.String())
			}
			if !c.logged && out.Len() != 0 {
				t.Fatalf("an unavailable own copy must be quiet, log = %q", out.String())
			}
		})
	}
}

func TestPreviousAdapterSurvivesFailedDownloads(t *testing.T) {
	captureLog(t)
	old := testTarball(t, map[string]string{"pkg-1.2.3/tool": "old"})
	cases := map[string]http.HandlerFunc{
		"missing":        http.NotFound,
		"wrong checksum": serve(testTarball(t, map[string]string{"pkg-2.0.0/tool": "evil"})),
		"cut off": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "1000")
			_, _ = w.Write([]byte("half"))
		},
		"hang": func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
	}
	for name, handler := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			first, _ := source(t, serve(old))
			requireBinary(t, testManager(t, root, first, "codex", manifestAsset{URL: first.URL + "/a.tar.gz", SHA256: sha256Hex(old), Binary: "pkg-1.2.3/tool"}), "old")

			broken, requests := source(t, handler)
			next := testManager(t, root, broken, "codex", manifestAsset{URL: broken.URL + "/a.tar.gz", SHA256: strings.Repeat("0", 64), Binary: "pkg-2.0.0/tool"})
			pin := next.manifest.Adapters["codex"]
			pin.Version = "2.0.0"
			next.manifest.Adapters["codex"] = pin
			next.mirror = broken.URL
			next.stall = 200 * time.Millisecond
			requireBinary(t, next, "old")
			if requests.Load() != 2 {
				t.Fatalf("requests = %d, want both sources tried", requests.Load())
			}
			if status := next.Status("codex"); status.State != StateReady || status.Version != "1.2.3" {
				t.Fatalf("status = %#v", status)
			}
		})
	}
}

func TestUnknownChecksumIsRefused(t *testing.T) {
	server, requests := source(t, serve(testTarball(t, map[string]string{"tool": "ok"})))
	manager := testManager(t, t.TempDir(), server, "codex", manifestAsset{URL: server.URL + "/a.tar.gz", Binary: "tool"})
	manager.mirror = server.URL
	if _, err := manager.ResolveAdapter(t.Context(), "codex"); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("error = %v", err)
	}
	if requests.Load() != 0 {
		t.Fatalf("requests = %d, want none", requests.Load())
	}
}
