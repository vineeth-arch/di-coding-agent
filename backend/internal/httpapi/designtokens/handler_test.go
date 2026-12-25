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
	req.Header.Set("Content-Type", "application/json")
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
		b, _ := json.Marshal(updateRequest{File: "src/a.css", Name: "--c", Selector: ":root", Line: 2, OldValue: old, NewValue: nv})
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
	if rec := do(h.PutToken, "PUT", `{"file":"../a.css","name":"--c","selector":":root","line":2,"oldValue":"1","newValue":"2"}`, "p1"); rec.Code != 400 {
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

func TestRequestHardening(t *testing.T) {
	h, dir := setup(t)
	good := `{"file":"src/a.css","name":"--c","selector":":root","line":2,"oldValue":"#111","newValue":"#222"}`
	mk := func(ct, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("PUT", "/x", strings.NewReader(body))
		if ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		req.SetPathValue("id", "p1")
		rec := httptest.NewRecorder()
		h.PutToken(rec, req)
		return rec
	}
	if rec := mk("text/plain", good); rec.Code != 415 {
		t.Fatalf("want 415 got %d", rec.Code)
	}
	if rec := mk("", good); rec.Code != 415 {
		t.Fatalf("want 415 got %d", rec.Code)
	}
	if rec := mk("application/json", strings.Replace(good, "}", `,"extra":1}`, 1)); rec.Code != 400 {
		t.Fatalf("unknown field: got %d", rec.Code)
	}
	if rec := mk("application/json", good+`{"x":1}`); rec.Code != 400 {
		t.Fatalf("trailing: got %d", rec.Code)
	}
	if rec := mk("application/json; charset=utf-8", `{"file":"`+strings.Repeat("a", 70<<10)+`"}`); rec.Code != 413 {
		t.Fatalf("want 413 got %d", rec.Code)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "src/a.css")); strings.Contains(string(b), "#222") {
		t.Fatal("rejected request modified file")
	}
	if rec := mk("application/json", good); rec.Code != 200 {
		t.Fatalf("good request: %d %s", rec.Code, rec.Body)
	}
}

func TestErrorsAreFixedMessages(t *testing.T) {
	h, dir := setup(t)
	rec := do(h.PutToken, "PUT", `{"file":"../../etc/x.css","name":"a","selector":":root","line":1,"oldValue":"1","newValue":"2"}`, "p1")
	if rec.Code != 400 || strings.Contains(rec.Body.String(), dir) || strings.Contains(rec.Body.String(), "x.css") {
		t.Fatalf("leaky: %d %s", rec.Code, rec.Body)
	}
	rec = do(h.PutToken, "PUT", `{"file":"src/missing.css","name":"a","selector":":root","line":1,"oldValue":"1","newValue":"2"}`, "p1")
	if rec.Code != 404 || strings.Contains(rec.Body.String(), dir) || strings.Contains(rec.Body.String(), "lstat") {
		t.Fatalf("leaky: %d %s", rec.Code, rec.Body)
	}
	h.Folders = fakeFolders{err: projects.ErrNotFound}
	if rec := do(h.GetTokens, "GET", "", "zzz"); rec.Code != 404 {
		t.Fatalf("want 404 got %d", rec.Code)
	}
	h.Folders = fakeFolders{err: errors.New("secret /path/detail")}
	if rec := do(h.GetTokens, "GET", "", "p1"); rec.Code != 500 || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("leaky 500: %s", rec.Body)
	}
}
