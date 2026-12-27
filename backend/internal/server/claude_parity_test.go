package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

type fakeForker struct {
	ACPManager
	threadID, messageID string
}

func (f *fakeForker) ForkThread(_ context.Context, threadID, messageID string) (string, error) {
	f.threadID, f.messageID = threadID, messageID
	return "forked", nil
}

func rewindFixture(t *testing.T) (*Server, storage.Session, string, storage.ThreadCheckpoint) {
	t.Helper()
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	cwd := t.TempDir()
	session, err := store.CreateSession(storage.CreateSession{Slug: "rw", Runtime: storage.RuntimeACP, RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Cwd: cwd}})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(cwd, "a.txt")
	os.WriteFile(file, []byte("one"), 0o644)
	if err := acp.TakeCheckpoint(context.Background(), store, session.ID, cwd, "user-msg"); err != nil {
		t.Fatal(err)
	}
	cps, _ := store.ListThreadCheckpoints(session.ID)
	os.WriteFile(file, []byte("two"), 0o644)
	return &Server{Store: store}, session, file, cps[0]
}

func rewind(s *Server, session storage.Session, body string) *httptest.ResponseRecorder {
	res := httptest.NewRecorder()
	s.rewindThread(res, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)), session)
	return res
}

func TestRewindCodeRestoresFiles(t *testing.T) {
	s, session, file, cp := rewindFixture(t)
	res := rewind(s, session, `{"checkpoint_id":"`+cp.ID+`","restore":"code"}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), session.ID) || !strings.Contains(res.Body.String(), `"restored":["a.txt"]`) {
		t.Fatalf("rewind = %d %s", res.Code, res.Body.String())
	}
	if got, _ := os.ReadFile(file); string(got) != "one" {
		t.Fatalf("file = %q", got)
	}
}

func TestRewindBothForksAndRestores(t *testing.T) {
	s, session, file, cp := rewindFixture(t)
	forker := &fakeForker{}
	s.ACP = forker
	res := rewind(s, session, `{"checkpoint_id":"`+cp.ID+`","restore":"both"}`)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"forked"`) {
		t.Fatalf("rewind = %d %s", res.Code, res.Body.String())
	}
	if forker.threadID != session.ID || forker.messageID != "user-msg" {
		t.Fatalf("fork = %+v", forker)
	}
	if got, _ := os.ReadFile(file); string(got) != "one" {
		t.Fatalf("file = %q", got)
	}
}

type failingForker struct{ ACPManager }

func (failingForker) ForkThread(context.Context, string, string) (string, error) {
	return "", errors.New("fork failed")
}

func TestRewindBothRestoresNothingWhenForkFails(t *testing.T) {
	s, session, file, cp := rewindFixture(t)
	s.ACP = failingForker{}
	res := rewind(s, session, `{"checkpoint_id":"`+cp.ID+`","restore":"both"}`)
	if res.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", res.Code)
	}
	if got, _ := os.ReadFile(file); string(got) != "two" {
		t.Fatalf("files restored despite failed fork: %q", got)
	}
}

type unsupportedForker struct{ ACPManager }

func (unsupportedForker) ForkThread(context.Context, string, string) (string, error) {
	return "", acp.ErrForkUnsupported
}

func TestRewindConversationMapsUnsupportedAgentTo501(t *testing.T) {
	s, session, file, cp := rewindFixture(t)
	s.ACP = unsupportedForker{}
	res := rewind(s, session, `{"checkpoint_id":"`+cp.ID+`","restore":"both"}`)
	if res.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d", res.Code)
	}
	if got, _ := os.ReadFile(file); string(got) != "two" {
		t.Fatalf("files restored: %q", got)
	}
}

func TestRewindRefusedWhileTurnRunning(t *testing.T) {
	s, session, file, cp := rewindFixture(t)
	session.Status = storage.StatusRunning
	res := rewind(s, session, `{"checkpoint_id":"`+cp.ID+`","restore":"code"}`)
	if res.Code != http.StatusConflict {
		t.Fatalf("status = %d", res.Code)
	}
	if got, _ := os.ReadFile(file); string(got) != "two" {
		t.Fatalf("files restored mid-turn: %q", got)
	}
}

func TestRewindConversationWithoutForkerLeavesFilesAlone(t *testing.T) {
	s, session, file, cp := rewindFixture(t)
	res := rewind(s, session, `{"checkpoint_id":"`+cp.ID+`","restore":"both"}`)
	if res.Code != http.StatusNotImplemented {
		t.Fatalf("status = %d", res.Code)
	}
	if got, _ := os.ReadFile(file); string(got) != "two" {
		t.Fatalf("files restored despite 501: %q", got)
	}
}

func TestListCheckpointsAndPureModeRoutes(t *testing.T) {
	s, session, _, cp := rewindFixture(t)
	res := httptest.NewRecorder()
	s.listThreadCheckpoints(res, httptest.NewRequest(http.MethodGet, "/", nil), session)
	if !strings.Contains(res.Body.String(), `"commit_sha":"`+cp.CommitSHA+`"`) || !strings.Contains(res.Body.String(), `"message_id":"user-msg"`) {
		t.Fatalf("list = %s", res.Body.String())
	}
	res = httptest.NewRecorder()
	s.setThreadPureMode(res, httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"enabled":true}`)), session)
	on, _ := s.Store.(parityStore).(interface{ ThreadPureMode(string) (bool, error) }).ThreadPureMode(session.ID)
	if res.Code != http.StatusOK || !on {
		t.Fatalf("pure-mode = %d on=%v", res.Code, on)
	}
}

func TestCheckpointBeforeTurnKeysByClientRequestID(t *testing.T) {
	s, session, _, _ := rewindFixture(t)
	s.checkpointBeforeTurn(context.Background(), session, "client-req-42")
	cps, err := s.Store.(parityStore).ListThreadCheckpoints(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, cp := range cps {
		found = found || (cp.MessageID == "client-req-42" && cp.CommitSHA != "")
	}
	if !found {
		t.Fatalf("no checkpoint for client-req-42 in %+v", cps)
	}
}

func TestCheckpointBeforeTurnSkipsThreadWithoutCwd(t *testing.T) {
	s, _, _, _ := rewindFixture(t)
	store := s.Store.(parityStore)
	bare, err := s.Store.CreateSession(storage.CreateSession{Slug: "bare", Runtime: storage.RuntimeACP})
	if err != nil {
		t.Fatal(err)
	}
	s.checkpointBeforeTurn(context.Background(), bare, "x")
	if cps, _ := store.ListThreadCheckpoints(bare.ID); len(cps) != 0 {
		t.Fatalf("checkpoints = %+v", cps)
	}
}

type notFoundForker struct{ ACPManager }

func (notFoundForker) ForkThread(context.Context, string, string) (string, error) {
	return "", acp.ErrMessageNotFound
}

func TestRewindMapsMissingMessageTo404(t *testing.T) {
	s, session, _, cp := rewindFixture(t)
	s.ACP = notFoundForker{}
	if res := rewind(s, session, `{"checkpoint_id":"`+cp.ID+`","restore":"conversation"}`); res.Code != http.StatusNotFound {
		t.Fatalf("status = %d", res.Code)
	}
}

func TestRewindBothArchivesTheForkWhenFileRestoreFails(t *testing.T) {
	s, session, file, cp := rewindFixture(t)
	// A forked thread the fake manager hands back.
	forked, err := s.Store.CreateSession(storage.CreateSession{Slug: "fork-out", Runtime: storage.RuntimeACP})
	if err != nil {
		t.Fatal(err)
	}
	s.ACP = &fixedForker{id: forked.ID}
	// Break the restore after the fork: git cannot replace a file in a
	// read-only directory.
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	dir := filepath.Dir(file)
	os.Chmod(dir, 0o500)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	res := rewind(s, session, `{"checkpoint_id":"`+cp.ID+`","restore":"both"}`)
	if res.Code == http.StatusOK {
		t.Fatalf("rewind succeeded: %s", res.Body.String())
	}
	got, err := s.Store.LoadSession(forked.ID)
	if err != nil || !got.Archived {
		t.Fatalf("fork left behind: %+v, %v", got, err)
	}
	if b, _ := os.ReadFile(file); string(b) != "two" {
		t.Fatalf("file = %q", b)
	}
}

type fixedForker struct {
	ACPManager
	id string
}

func (f *fixedForker) ForkThread(context.Context, string, string) (string, error) { return f.id, nil }
