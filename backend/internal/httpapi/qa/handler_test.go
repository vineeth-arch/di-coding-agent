package qa

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/projects"
	"github.com/gluonfield/jaz/backend/internal/qa"
)

type fakeFolders map[string]string

func (f fakeFolders) StartFolder(_ context.Context, id string) (*projects.StartFolder, error) {
	p, ok := f[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return &projects.StartFolder{Path: p}, nil
}

func serve(h *Handler, method, path, body string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /p/{id}/suites", h.Suites)
	mux.HandleFunc("POST /p/{id}/run", h.Run)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func TestQAHandler(t *testing.T) {
	skipWithoutGo(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/x\n\ngo 1.22\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "x_test.go"), []byte("package x\nimport \"testing\"\nfunc TestBad(t *testing.T){ t.Fatal(\"boom\") }\n"), 0o644)
	h := &Handler{Projects: fakeFolders{"p1": dir, "empty": ""}}

	if rec := serve(&Handler{}, "GET", "/p/p1/suites", ""); rec.Code != 503 {
		t.Fatalf("nil projects: %d", rec.Code)
	}
	if rec := serve(h, "GET", "/p/nope/suites", ""); rec.Code != 404 {
		t.Fatalf("unknown: %d", rec.Code)
	}
	if rec := serve(h, "GET", "/p/empty/suites", ""); rec.Code != 409 {
		t.Fatalf("no folder: %d", rec.Code)
	}
	if rec := serve(h, "POST", "/p/p1/run", "{bad"); rec.Code != 400 {
		t.Fatalf("bad json: %d", rec.Code)
	}
	rec := serve(h, "GET", "/p/p1/suites", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"go"`) {
		t.Fatalf("suites: %d %s", rec.Code, rec.Body)
	}
	rel, _ := qa.TryLock("p1")
	if rec := serve(h, "POST", "/p/p1/run", ""); rec.Code != 409 {
		t.Fatalf("busy: %d", rec.Code)
	}
	rel()
	rec = serve(h, "POST", "/p/p1/run", `{"suites":["go"],"timeout_seconds":120}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "TestBad") || !strings.Contains(rec.Body.String(), `"markdown"`) {
		t.Fatalf("run: %d %.500s", rec.Code, rec.Body)
	}
	if r2, ok := qa.TryLock("p1"); !ok {
		t.Fatal("run lock not released")
	} else {
		r2()
	}
}

func TestRunSuiteFilter(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/x\n\ngo 1.22\n"), 0o644)
	h := &Handler{Projects: fakeFolders{"p1": dir}}

	rec := serve(h, "POST", "/p/p1/run", `{"suites":["gp"]}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"unknown_suite"`) || !strings.Contains(rec.Body.String(), "valid suites: go, vitest, playwright") {
		t.Fatalf("unknown: %d %s", rec.Code, rec.Body)
	}
	rec = serve(h, "POST", "/p/p1/run", `{"suites":["go","nope"]}`)
	if rec.Code != 400 {
		t.Fatalf("mixed unknown: %d %s", rec.Code, rec.Body)
	}
	rec = serve(h, "POST", "/p/p1/run", `{"suites":["vitest"]}`)
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), `"no_matching_suite"`) {
		t.Fatalf("no match: %d %s", rec.Code, rec.Body)
	}
	rel, _ := qa.TryLock("p1") // unknown names must be rejected before the lock
	if rec := serve(h, "POST", "/p/p1/run", `{"suites":["gp"]}`); rec.Code != 400 {
		t.Fatalf("unknown while busy: %d", rec.Code)
	}
	rel()
	if r2, ok := qa.TryLock("p1"); !ok {
		t.Fatal("lock leaked on rejected filter")
	} else {
		r2()
	}
}

func TestDebugPrompt(t *testing.T) {
	h := &Handler{}
	do := func(ct, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/x", strings.NewReader(body))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		rec := httptest.NewRecorder()
		h.DebugPrompt(rec, req)
		return rec
	}
	if rec := do("text/plain", `{}`); rec.Code != 415 {
		t.Fatalf("ct: %d", rec.Code)
	}
	if rec := do("application/json", `{bad`); rec.Code != 400 {
		t.Fatalf("bad: %d", rec.Code)
	}
	if rec := do("application/json; charset=utf-8", `{"markdown":"EVIDENCE-X"}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), "EVIDENCE-X") || !strings.Contains(rec.Body.String(), "run_qa") {
		t.Fatalf("ok: %d %s", rec.Code, rec.Body)
	}
	for _, b := range []string{`{}`, `{"markdown":"  \n\t "}`} {
		if rec := do("application/json", b); rec.Code != 400 {
			t.Fatalf("empty markdown %s: %d", b, rec.Code)
		}
	}
	big := `{"markdown":"` + strings.Repeat("a", 300<<10) + `"}`
	if rec := do("application/json", big); rec.Code != 413 {
		t.Fatalf("big: %d", rec.Code)
	}
}

func skipWithoutGo(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("shells out to go test")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
}
