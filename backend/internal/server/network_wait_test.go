package server

import (
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

const networkError = "API Error: Unable to connect to API (ConnectionRefused)"

// finish ends the thread's current turn and runs what follows a turn.
func (f *waitFixture) finish(t *testing.T, state, errText, reply string) {
	t.Helper()
	trigger, turn, err := f.srv.finishTurnWithFailover(acp.Job{ID: f.id, ACPAgent: acp.AgentCodex, State: state, Error: errText, Reply: reply})
	if err != nil {
		t.Fatal(err)
	}
	if trigger != "" {
		f.srv.runAutoFailover(f.id, turn, trigger, state == acp.StateFailed)
	}
}

// retry lets the pending network wait come due in a new process and returns
// after its continuation has been claimed.
func (f *waitFixture) retry(t *testing.T, after time.Duration) {
	t.Helper()
	w, ok := f.waiting()
	if !ok || !w.ResumeAt.Equal(f.clock().Add(after)) {
		t.Fatalf("wait = %+v %v, want in %s", w, ok, after)
	}
	f.start(false)
	f.advance(after - time.Second)
	f.check()
	if n := f.continuations(); n != 0 {
		t.Fatalf("continued %d times early", n)
	}
	f.advance(time.Second)
	f.check()
	f.check()
	if n := f.continuations(); n != 1 {
		t.Fatalf("continuations = %d, want 1", n)
	}
	session, err := f.store.LoadSession(f.id)
	if err != nil {
		t.Fatal(err)
	}
	if session.Turn == nil || session.RuntimeRef.Agent != acp.AgentCodex || session.Model != "" || len(session.QueuedMessages) != 0 {
		t.Fatalf("session after retry = %+v", session)
	}
}

func TestANetworkFailureRetriesThreeTimesThenSaysOffline(t *testing.T) {
	f := newWaitFixture(t)
	f.fail(t, networkError)
	for _, after := range []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute} {
		if got := f.lastMessage(t); got != "" {
			t.Fatalf("notice while retrying: %q", got)
		}
		f.retry(t, after)
		f.finish(t, acp.StateFailed, networkError, "")
	}
	if w, ok := f.waiting(); ok {
		t.Fatalf("waits again: %+v", w)
	}
	if got := f.lastMessage(t); !strings.Contains(got, "could not be reached") {
		t.Fatalf("notice = %q", got)
	}
	f.fail(t, networkError)
	if w, ok := f.waiting(); !ok || !w.ResumeAt.Equal(f.clock().Add(5*time.Second)) {
		t.Fatalf("the person's next turn starts over: %+v %v", w, ok)
	}
}

func TestASuccessfulRetryClearsTheCount(t *testing.T) {
	f := newWaitFixture(t)
	f.fail(t, networkError)
	f.retry(t, 5*time.Second)
	f.finish(t, acp.StateIdle, "", "done")
	if w, ok := f.waiting(); ok {
		t.Fatalf("waiting: %+v", w)
	}
	f.fail(t, networkError)
	if w, ok := f.waiting(); !ok || !w.ResumeAt.Equal(f.clock().Add(5*time.Second)) {
		t.Fatalf("wait = %+v %v", w, ok)
	}
}

func TestANetworkRetryIsNotALimitContinuation(t *testing.T) {
	f := newWaitFixture(t)
	f.fail(t, networkError)
	f.retry(t, 5*time.Second)
	f.finish(t, acp.StateFailed, limitError, "")
	if w, ok := f.waiting(); !ok || !w.ResumeAt.Equal(f.clock().Add(time.Hour-5*time.Second)) {
		t.Fatalf("a retried turn may wait for a limit reset: %+v %v", w, ok)
	}
}

func TestANetworkRetryOfALimitContinuationDoesNotWaitForASecondReset(t *testing.T) {
	f := newWaitFixture(t)
	f.fail(t, limitError)
	f.limit(80, 5*time.Hour)
	f.advance(2 * time.Hour)
	f.check()
	if n := f.continuations(); n != 1 {
		t.Fatalf("continuations = %d, want 1", n)
	}
	f.finish(t, acp.StateFailed, networkError, "")
	f.retry(t, 5*time.Second)
	f.limit(0, time.Hour)
	f.finish(t, acp.StateFailed, limitError, "")
	if w, ok := f.waiting(); ok {
		t.Fatalf("waits again: %+v", w)
	}
	if got := f.lastMessage(t); !strings.Contains(got, "limit reached again") {
		t.Fatalf("notice = %q", got)
	}
}

func TestOnlyAFailedTurnRetriesForTheNetwork(t *testing.T) {
	for name, tc := range map[string]struct{ state, err, reply string }{
		"a reply that mentions the network": {acp.StateIdle, "", "The test fails with connection refused; check the network."},
		"a stopped turn":                    {acp.StateCancelled, networkError, ""},
		"an error that only says network":   {acp.StateFailed, "tool failed: could not parse network.yaml", ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWaitFixture(t)
			if err := f.store.StartSessionTurn(f.id, storage.Turn{ID: "turn"}); err != nil {
				t.Fatal(err)
			}
			f.finish(t, tc.state, tc.err, tc.reply)
			if w, ok := f.waiting(); ok {
				t.Errorf("waiting: %+v", w)
			}
		})
	}
}

func TestNoNetworkRetryWhereTheThreadMayNotContinueAlone(t *testing.T) {
	f := newWaitFixture(t)
	f.start(true)
	f.fail(t, networkError)
	if w, ok := f.waiting(); ok {
		t.Fatalf("waiting: %+v", w)
	}
	f.start(false)
	if err := f.store.StartSessionTurn(f.id, storage.Turn{ID: "run", Output: &storage.TurnOutput{ReplyTo: "bot"}}); err != nil {
		t.Fatal(err)
	}
	f.finish(t, acp.StateFailed, networkError, "")
	if w, ok := f.waiting(); ok {
		t.Fatalf("a routine or bot turn waits: %+v", w)
	}
}

func TestANewerMessageCancelsTheNetworkRetry(t *testing.T) {
	f := newWaitFixture(t)
	f.fail(t, networkError)
	if err := f.store.QueueTurn(storage.TurnDelivery{SessionID: f.id, Message: storage.NewQueuedMessage("do this instead", nil)}); err != nil {
		t.Fatal(err)
	}
	f.advance(time.Minute)
	f.check()
	if n := f.continuations(); n != 0 {
		t.Fatalf("continuations = %d", n)
	}
	if w, ok := f.waiting(); ok {
		t.Fatalf("wait kept: %+v", w)
	}
}
