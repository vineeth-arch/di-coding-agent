package qa

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/projects"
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
	h.running.Store("p1", struct{}{})
	if rec := serve(h, "POST", "/p/p1/run", ""); rec.Code != 409 {
		t.Fatalf("busy: %d", rec.Code)
	}
	h.running.Delete("p1")
	rec = serve(h, "POST", "/p/p1/run", `{"suites":["go"],"timeout_seconds":120}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "TestBad") || !strings.Contains(rec.Body.String(), `"markdown"`) {
		t.Fatalf("run: %d %.500s", rec.Code, rec.Body)
	}
	if _, busy := h.running.Load("p1"); busy {
		t.Fatal("run lock not released")
	}
}
