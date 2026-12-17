package failover

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	domain "github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlite "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

type recoveryOps struct {
	queued []storage.TurnDelivery
	forks  int
}

func (o *recoveryOps) QueueInternalTurn(_ context.Context, d storage.TurnDelivery) error {
	o.queued = append(o.queued, d)
	return nil
}
func (o *recoveryOps) CreateLocalThread(context.Context, string, string, string, string) (string, error) {
	o.forks++
	return "fork", nil
}
func (*recoveryOps) PostNotice(string, string) error { return nil }
func (*recoveryOps) RefreshMCP()                     {}
func (*recoveryOps) ActiveWorkspaceID() string       { return storage.LocalWorkspaceID }

func TestRecoveryRoutesPreserveAndReconcileInterruptedOperation(t *testing.T) {
	store, err := sqlite.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	session, err := store.CreateSession(storage.CreateSession{Title: "Interrupted work"})
	if err != nil {
		t.Fatal(err)
	}
	session.Status = storage.StatusInterrupted
	if err = store.SaveSession(session); err != nil {
		t.Fatal(err)
	}
	if err = store.AppendMessageRecords(session.ID, storage.Message{Role: "assistant", Blocks: []storage.Block{{Type: storage.BlockTypeTool, ID: "send", Name: "send_email", InputJSON: `{"to":"test"}`}}}); err != nil {
		t.Fatal(err)
	}
	ops := &recoveryOps{}
	h := Handler{Service: domain.NewService(store, nil, nil, nil), Sessions: store, Ops: ops, Settings: store}
	list := httptest.NewRecorder()
	h.ListCheckpoints(list, httptest.NewRequest("GET", "/", nil))
	if list.Code != 200 || !strings.Contains(list.Body.String(), `"paused":true`) {
		t.Fatalf("list: %d %s", list.Code, list.Body.String())
	}
	run := func(body string, which string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.SetPathValue("session", session.ID)
		w := httptest.NewRecorder()
		switch which {
		case "resume":
			h.ResumeCheckpoint(w, r)
		case "fork":
			h.ForkCheckpoint(w, r)
		case "reconcile":
			h.Reconcile(w, r)
		}
		return w
	}
	for _, action := range []string{"resume", "fork"} {
		if w := run("", action); w.Code != 409 {
			t.Fatalf("unsafe %s: %d %s", action, w.Code, w.Body.String())
		}
	}
	if len(ops.queued) != 0 || ops.forks != 0 {
		t.Fatal("uncertain operation replayed")
	}
	if w := run(`{"op_id":"send","outcome":"done"}`, "reconcile"); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	// Reopening the service proves the resolution survives process replacement.
	h.Service = domain.NewService(store, nil, nil, nil)
	if w := run("", "resume"); w.Code != 200 {
		t.Fatalf("resume: %d %s", w.Code, w.Body.String())
	}
	if len(ops.queued) != 1 || !strings.Contains(ops.queued[0].Message.Text, "user confirmed done") {
		t.Fatalf("missing safe context: %+v", ops.queued)
	}
}
