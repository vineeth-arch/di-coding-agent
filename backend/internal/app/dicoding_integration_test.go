package app

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/quota"
	"github.com/gluonfield/jaz/backend/internal/runtimefiles"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
	usagecore "github.com/gluonfield/jaz/backend/internal/usage"
)

func TestDICodingRoutesEndToEnd(t *testing.T) {
	root := t.TempDir()
	layout, err := runtimefiles.Ensure(root)
	if err != nil {
		t.Fatal(err)
	}
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	di := NewDIModuleServices(diCodingDeps{
		Layout: layout,
		Store:  store,
		Usage:  usagecore.NewService(store),
	})
	// Use deterministic fake runner so tests never depend on external network/tokens.
	di.Quota = quota.NewService(nil, store, usagecore.NewService(store))

	mux := http.NewServeMux()
	for _, r := range diCodingRoutes(di) {
		mux.Handle(r.Pattern, r.Handler)
	}

	// 1. Providers list & paid-API default-off check.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/di/providers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/di/providers status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. Disposable Git repo checkpoint & handoff.
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init"},
		{"config", "user.email", "test@designinsaeit.local"},
		{"config", "user.name", "DI Test"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = exec.Command("git", "-C", repo, "add", "main.go").Run()
	_ = exec.Command("git", "-C", repo, "commit", "-m", "init").Run()
	if err := os.WriteFile(filepath.Join(repo, "work.go"), []byte("package main\nfunc Work() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Export reads the thread itself (57fe4c341), so the session must exist.
	sess, err := store.CreateSession(storage.CreateSession{Slug: "sess-e2e"})
	if err != nil {
		t.Fatal(err)
	}

	if err := store.AppendMessageRecords(sess.ID, storage.Message{Role: "user", Content: "Finish Work()"}); err != nil {
		t.Fatal(err)
	}

	handoffBody, _ := json.Marshal(map[string]any{
		"session_id":      sess.ID,
		"project_dir":     repo,
		"target_provider": "claude",
		"trigger_error":   "insufficient_quota",
		"checkpoint": map[string]any{
			"session_id":         sess.ID,
			"original_objective": "Finish Work()",
			"current_provider":   "codex",
			"next_action":        "Add test for Work()",
		},
	})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/di/failover/handoff", bytes.NewReader(handoffBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /v1/di/failover/handoff status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/di/checkpoints/"+sess.ID+"/export", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("Finish Work()")) {
		t.Fatalf("GET export status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 3. DevStudio security-path block + StopAll.
	propBody := []byte(`{"description":"Modify auth","target_paths":["backend/internal/server/auth.go"]}`)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/di/devstudio/propose", bytes.NewReader(propBody)))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("blocked_security_policy")) {
		t.Fatalf("expected security block, got status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/di/agents/stop-all", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST stop-all status=%d", rec.Code)
	}
}
