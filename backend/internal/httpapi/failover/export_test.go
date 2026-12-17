package failover

import (
	"net/http/httptest"
	"strings"
	"testing"

	domain "github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlite "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestExportCheckpoint(t *testing.T) {
	store, err := sqlite.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	session, err := store.CreateSession(storage.CreateSession{Title: "Stuck"})
	if err != nil {
		t.Fatal(err)
	}
	if err = store.AppendMessageRecords(session.ID,
		storage.Message{Role: "user", Content: "ship the release sk-ant-abcdefghijklmnop"},
		storage.Message{Role: "assistant", Blocks: []storage.Block{{Type: storage.BlockTypeTool, ID: "push", Name: "Bash", InputJSON: `{"command":"git push origin main"}`}}},
	); err != nil {
		t.Fatal(err)
	}
	svc := domain.NewService(store, nil, nil, nil)
	h := Handler{Service: svc, Sessions: store, Settings: store}
	get := func(id string) (int, string) {
		r := httptest.NewRequest("GET", "/", nil)
		r.SetPathValue("session", id)
		w := httptest.NewRecorder()
		h.ExportCheckpoint(w, r)
		return w.Code, w.Body.String()
	}
	code, body := get(session.ID)
	if code != 200 || !strings.Contains(body, "ship the release") || !strings.Contains(body, "git push") || !strings.Contains(body, "(uncertain)") {
		t.Fatalf("no checkpoint: %d %s", code, body)
	}
	if strings.Contains(body, "sk-ant-abcdefghijklmnop") {
		t.Fatalf("secret leaked: %s", body)
	}
	if _, err = svc.UpdateCheckpoint(session.ID, func(cp *domain.TaskCheckpoint) {
		cp.PendingToolOps = []domain.ToolOperation{{ID: "push", Reconciled: "done"}}
	}); err != nil {
		t.Fatal(err)
	}
	code, body = get(session.ID)
	if code != 200 || !strings.Contains(body, "reconciled: done") || strings.Contains(body, "(uncertain)") {
		t.Fatalf("reconciled: %d %s", code, body)
	}
	if code, _ = get("missing"); code != 404 {
		t.Fatalf("missing session: %d", code)
	}
}
