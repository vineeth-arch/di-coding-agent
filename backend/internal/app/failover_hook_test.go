package app

import (
	"testing"

	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func TestAutoFailoverHookShouldAttemptOnRealLimits(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	hook := newAutoFailoverHook(store, failover.NewService(store, nil, nil, nil))
	thread := storage.Session{ID: "t1"}

	if !hook.ShouldAttempt(thread, "You’ve hit your usage limit. Upgrade to Pro or try again later.", true) {
		t.Error("a failed Codex turn at its usage limit must fail over")
	}
	if !hook.ShouldAttempt(thread, "You've hit your limit · resets 3pm", false) {
		t.Error("a Claude reply that is only a limit notice must fail over")
	}
	if hook.ShouldAttempt(thread, "401 unauthorized: invalid_api_key", true) {
		t.Error("an auth error must not fail over")
	}
	if hook.ShouldAttempt(storage.Session{ID: "child", ParentID: "t1"}, "usage_limit_reached", true) {
		t.Error("child threads must not fail over on their own")
	}
}
