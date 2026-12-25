package decisions

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"github.com/gluonfield/jaz/backend/internal/memoryservice"
)

func newStore(t *testing.T) *memoryservice.DecisionStore {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "d.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	p, err := goose.NewProvider(goose.DialectSQLite3, db, os.DirFS("../../storage/sqlite/migrations"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	return memoryservice.NewDecisionStore(db)
}

func do(h Handler, method, path string) (int, map[string]any) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/di/projects/{id}/decisions", h.List)
	mux.HandleFunc("POST /v1/di/projects/{id}/decisions/{decisionID}/approve", h.Approve)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body
}

func TestApproveAndListAreProjectScoped(t *testing.T) {
	store := newStore(t)
	d, err := store.Record(context.Background(), memoryservice.Decision{ProjectID: "p1", Title: "Use SQLite first"})
	if err != nil {
		t.Fatal(err)
	}
	h := Handler{Store: store}

	if code, _ := do(h, "POST", "/v1/di/projects/p2/decisions/"+d.ID+"/approve"); code != http.StatusNotFound {
		t.Fatalf("other project approve: %d", code)
	}
	code, body := do(h, "POST", "/v1/di/projects/p1/decisions/"+d.ID+"/approve")
	if code != http.StatusOK || body["status"] != "approved" || body["approved_by"] != "user" {
		t.Fatalf("approve: %d %v", code, body)
	}
	code, body = do(h, "GET", "/v1/di/projects/p1/decisions?status=approved")
	if list, _ := body["decisions"].([]any); code != http.StatusOK || len(list) != 1 {
		t.Fatalf("list p1: %d %v", code, body)
	}
	code, body = do(h, "GET", "/v1/di/projects/p2/decisions")
	if list, _ := body["decisions"].([]any); code != http.StatusOK || len(list) != 0 {
		t.Fatalf("list p2 leaked: %d %v", code, body)
	}
	if code, _ := do(Handler{}, "GET", "/v1/di/projects/p1/decisions"); code != http.StatusServiceUnavailable {
		t.Fatalf("nil store: %d", code)
	}
}
