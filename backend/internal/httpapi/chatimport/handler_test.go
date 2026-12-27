package chatimport_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/chatimport"
	api "github.com/gluonfield/jaz/backend/internal/httpapi/chatimport"
	"github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestListThenImportOverHTTP(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".claude/projects/-w/a.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"user","timestamp":"2025-03-01T10:00:00Z","cwd":"/w","message":{"content":"hello"}}` + "\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := sqlite.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	mux := http.NewServeMux()
	for pattern, handle := range (api.Handler{Service: chatimport.NewService(home, store)}).Routes() {
		mux.Handle(pattern, handle)
	}
	call := func(method, url, contentType, body string, status int, out any) {
		t.Helper()
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s = %d %s", method, url, rec.Code, rec.Body)
		}
		if out != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var list struct {
		Chats []struct {
			ID, Title string
			ThreadID  string `json:"thread_id"`
		}
	}
	call("GET", "/v1/di/chat-import?q=hel", "", "", http.StatusOK, &list)
	if len(list.Chats) != 1 || list.Chats[0].Title != "hello" {
		t.Fatalf("list = %+v", list)
	}
	ids := `{"ids":["` + list.Chats[0].ID + `"]}`
	call("POST", "/v1/di/chat-import", "text/plain", ids, http.StatusUnsupportedMediaType, nil)
	call("POST", "/v1/di/chat-import", "application/json", `{"ids":["/etc/passwd"]}`, http.StatusNotFound, nil)
	call("GET", "/v1/di/chat-import?cursor=x", "", "", http.StatusBadRequest, nil)
	var done struct {
		Results []struct {
			ThreadID string `json:"thread_id"`
		}
	}
	call("POST", "/v1/di/chat-import", "application/json", ids, http.StatusOK, &done)
	call("GET", "/v1/di/chat-import", "", "", http.StatusOK, &list)
	if len(done.Results) != 1 || done.Results[0].ThreadID == "" || list.Chats[0].ThreadID != done.Results[0].ThreadID {
		t.Fatalf("imported = %+v, list = %+v", done, list)
	}
}
