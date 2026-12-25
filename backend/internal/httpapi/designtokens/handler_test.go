package designtokens

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/projects"
)

type fakeFolders struct {
	path string
	err  error
	nilF bool
}

func (f fakeFolders) StartFolder(_ context.Context, id string) (*projects.StartFolder, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.nilF || id == "missing" {
		return nil, nil
	}
	return &projects.StartFolder{Path: f.path}, nil
}

func setup(t *testing.T) (*Handler, string) {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "src"), 0o755)
	os.WriteFile(filepath.Join(dir, "src/a.css"), []byte(":root {\n  --c: #111;\n}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "src/App.tsx"), []byte(`<button id="go">Go now</button>`+"\n"), 0o644)
	return &Handler{Folders: fakeFolders{path: dir}}, dir
}

func do(h http.HandlerFunc, method, body, id string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/x", strings.NewReader(body))
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func TestGetTokens(t *testing.T) {
	h, _ := setup(t)
	rec := do(h.GetTokens, "GET", "", "p1")
	if rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var out struct {
		Tokens []struct{ Name, Value, File, Selector string }
	}
	json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Tokens) != 1 || out.Tokens[0].Name != "--c" || out.Tokens[0].File != "src/a.css" {
		t.Fatalf("%s", rec.Body)
	}
}

func TestPutToken(t *testing.T) {
	h, dir := setup(t)
	body := func(old, nv string) string {
		b, _ := json.Marshal(updateRequest{File: "src/a.css", Name: "--c", Selector: ":root", OldValue: old, NewValue: nv})
		return string(b)
	}
	if rec := do(h.PutToken, "PUT", body("#111", "#222"), "p1"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "diff") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "src/a.css")); !strings.Contains(string(b), "#222") {
		t.Fatal("not written")
	}
	if rec := do(h.PutToken, "PUT", body("#111", "#333"), "p1"); rec.Code != 409 {
		t.Fatalf("want 409 got %d", rec.Code)
	}
	if rec := do(h.PutToken, "PUT", body("#222", "a;b"), "p1"); rec.Code != 400 {
		t.Fatalf("want 400 got %d", rec.Code)
	}
	if rec := do(h.PutToken, "PUT", `{"file":"../a.css","name":"--c","selector":":root","oldValue":"1","newValue":"2"}`, "p1"); rec.Code != 400 {
		t.Fatalf("want 400 got %d", rec.Code)
	}
	if rec := do(h.PutToken, "PUT", "not json", "p1"); rec.Code != 400 {
		t.Fatalf("want 400 got %d", rec.Code)
	}
}

func TestInspect(t *testing.T) {
	h, _ := setup(t)
	rec := do(h.Inspect, "POST", `{"tag":"button","id":"go","classes":[],"text":"Go now"}`, "p1")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "src/App.tsx") {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	rec = do(h.Inspect, "POST", `{"dataSource":"/etc/passwd:1"}`, "p1")
	if rec.Code != 400 {
		t.Fatalf("want 400 got %d", rec.Code)
	}
}

func TestUnavailableAndMissing(t *testing.T) {
	var nilH *Handler
	for _, fn := range []http.HandlerFunc{nilH.GetTokens, (&Handler{}).PutToken, (&Handler{}).Inspect} {
		if rec := do(fn, "GET", "{}", "p1"); rec.Code != 503 {
			t.Fatalf("want 503 got %d", rec.Code)
		}
	}
	h, _ := setup(t)
	if rec := do(h.GetTokens, "GET", "", "missing"); rec.Code != 404 {
		t.Fatalf("want 404 got %d", rec.Code)
	}
	h.Folders = fakeFolders{err: errors.New("boom")}
	if rec := do(h.GetTokens, "GET", "", "p1"); rec.Code != 500 {
		t.Fatalf("want 500 got %d", rec.Code)
	}
}
