package projectscripts_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	handler "github.com/gluonfield/jaz/backend/internal/httpapi/projectscripts"
	"github.com/gluonfield/jaz/backend/internal/projectscripts"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type store struct {
	storage.SettingsStorage
	dir      string
	settings map[string]json.RawMessage
}

func (s store) LoadSession(id string) (storage.Session, error) {
	if id != "t" {
		return storage.Session{}, storage.ErrSessionNotFound
	}
	return storage.Session{ID: id, RuntimeRef: &storage.RuntimeRef{Cwd: s.dir}}, nil
}

func (s store) LoadSetting(ns, key string) (storage.Setting, error) {
	v, ok := s.settings[ns+key]
	if !ok {
		return storage.Setting{}, storage.ErrSettingNotFound
	}
	return storage.Setting{Value: v}, nil
}

func (s store) SaveSetting(ns, key string, v json.RawMessage) (storage.Setting, error) {
	s.settings[ns+key] = v
	return storage.Setting{Value: v}, nil
}

func TestRoutes(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	service := projectscripts.NewService(store{dir: t.TempDir(), settings: map[string]json.RawMessage{}}, t.TempDir())
	t.Cleanup(func() { _ = service.Stop(t.Context()) })
	mux := http.NewServeMux()
	for pattern, serve := range (handler.Handler{Service: service}).Routes() {
		mux.HandleFunc(pattern, serve)
	}
	call := func(method, path, contentType, body string) (int, string) {
		req := httptest.NewRequest(method, "/v1/di/project-scripts/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	const json = "application/json"
	for _, step := range []struct {
		method, path, contentType, body string
		status                          int
		want                            string
	}{
		{"PUT", "t", "text/plain", `{"dev":{"web":"sleep 60"}}`, 415, ""},
		{"PUT", "t", json, `{"dev":{"web":"sleep 60"}}`, 204, ""},
		{"GET", "t", "", "", 200, `"approved":false`},
		{"POST", "t/start", json, `{"id":"dev:web"}`, 409, `"code":"approval_required"`},
		{"POST", "t/approve", json, `{"id":"dev:web","text":"sleep 6"}`, 409, `"text":"sleep 60"`},
		{"POST", "t/approve", json, `{"id":"dev:web","text":"sleep 60"}`, 204, ""},
		{"POST", "t/start", json, `{"id":"dev:web"}`, 200, `"status":"running"`},
		{"GET", "t/output?id=dev%3Aweb", "", "", 200, `"output":""`},
		{"POST", "t/stop", json, `{"id":"dev:web"}`, 204, ""},
		{"GET", "t", "", "", 200, `"status":"stopped"`},
		{"POST", "t/start", json, `{"id":"dev:none"}`, 404, ""},
		{"GET", "other", "", "", 404, ""},
		{"GET", "t?folder=%2Ftmp", "", "", 400, "not a folder of this thread"},
	} {
		status, body := call(step.method, step.path, step.contentType, step.body)
		if status != step.status || !strings.Contains(body, step.want) {
			t.Fatalf("%s %s: %d %s", step.method, step.path, status, body)
		}
	}
}
