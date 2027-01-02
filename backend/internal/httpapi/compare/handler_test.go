package compare_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/compare"
	handler "github.com/gluonfield/jaz/backend/internal/httpapi/compare"
	"github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestRoutes(t *testing.T) {
	store, err := sqlite.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	mux := http.NewServeMux()
	for pattern, serve := range (handler.Handler{Service: compare.NewService(store, t.TempDir())}).Routes() {
		mux.HandleFunc(pattern, serve)
	}
	const json = "application/json"
	const two = `"choices":[{"agent":"claude"},{"agent":"codex"}]`
	for _, step := range []struct {
		method, path, contentType, body string
		status                          int
		want                            string
	}{
		{"POST", "", "text/plain", `{}`, 415, ""},
		{"POST", "", json, `{"id":"cmp-0123456789",` + two + `}`, 400, "project folder"},
		{"GET", "", "", "", 200, `[]`},
		{"GET", "/cmp-0123456789", "", "", 404, "not found"},
		{"PUT", "/cmp-0123456789/choices/0", json, `{"error":"x"}`, 404, ""},
		{"PUT", "/cmp-0123456789/choices/x", json, `{}`, 400, ""},
		{"PUT", "/cmp-0123456789/kept", json, `{"thread_id":"t"}`, 404, ""},
	} {
		req := httptest.NewRequest(step.method, "/v1/di/compare"+step.path, strings.NewReader(step.body))
		req.Header.Set("Content-Type", step.contentType)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != step.status || !strings.Contains(rec.Body.String(), step.want) {
			t.Fatalf("%s %s: %d %s", step.method, step.path, rec.Code, rec.Body)
		}
	}
}
