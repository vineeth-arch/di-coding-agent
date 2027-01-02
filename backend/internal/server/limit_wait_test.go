package server

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/quota"
	"github.com/gluonfield/jaz/backend/internal/sessionlock"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

// waitHook is a failover that never finds another provider.
type waitHook struct {
	testAutoFailoverAdapter
	refuse bool
}

func (h waitHook) TryAutoFailover(context.Context, storage.Session, string, bool) (string, string, string, bool) {
	return "", "", "", false
}

func (h waitHook) LimitWaits() *failover.Service { return h.failover }

func (h waitHook) MayWait(storage.Session) bool { return !h.refuse }

type waitFixture struct {
	store   *sqlitestore.Store
	srv     *Server
	acp     *fakeACPManager
	service *failover.Service
	id      string
	mu      sync.Mutex
	now     time.Time
	window  quota.WindowQuota
}

func (f *waitFixture) Snapshot(context.Context, bool) quota.DashboardSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	window := f.window
	return quota.DashboardSnapshot{Providers: []quota.ProviderQuota{{Provider: "codex", Session: &window}}}
}

func (f *waitFixture) limit(remaining float64, resetsIn time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	at := f.now.Add(resetsIn)
	f.window = quota.WindowQuota{RemainingPercent: &remaining, ResetsAt: &at}
}

func (f *waitFixture) advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now = f.now.Add(d)
}

func (f *waitFixture) clock() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// start is a new process over the same data.
func (f *waitFixture) start(refuse bool) {
	f.service = failover.NewService(f.store, nil, f, nil)
	f.service.SetClock(f.clock)
	f.acp = &fakeACPManager{job: acp.Job{ID: f.id, ACPAgent: acp.AgentCodex, State: acp.StateFailed}}
	f.srv = &Server{Store: f.store, ACP: f.acp, Locks: sessionlock.New(),
		AutoFailover: waitHook{testAutoFailoverAdapter: testAutoFailoverAdapter{store: f.store, failover: f.service}, refuse: refuse}}
}

func newWaitFixture(t *testing.T) *waitFixture {
	t.Helper()
	root := t.TempDir()
	store, err := sqlitestore.New(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	session, err := store.CreateSession(storage.CreateSession{
		Runtime:    storage.RuntimeACP,
		RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: acp.AgentCodex, Cwd: root},
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &waitFixture{store: store, id: session.ID, now: time.Now().UTC().Truncate(time.Second)}
	f.limit(0, time.Hour)
	f.start(false)
	return f
}

// fail runs a turn that ends with errText and the failover that follows it.
func (f *waitFixture) fail(t *testing.T, errText string) {
	t.Helper()
	if err := f.store.StartSessionTurn(f.id, storage.Turn{ID: f.store.NewSessionID(), Output: &storage.TurnOutput{User: true}}); err != nil {
		t.Fatal(err)
	}
	job := acp.Job{ID: f.id, ACPAgent: acp.AgentCodex, State: acp.StateFailed, Error: errText}
	trigger, turn, err := f.srv.finishTurnWithFailover(job)
	if err != nil {
		t.Fatal(err)
	}
	if trigger != "" {
		f.srv.runAutoFailover(f.id, turn, trigger, true)
	}
}

func (f *waitFixture) check() {
	f.srv.checkLimitWaits(context.Background())
}

func (f *waitFixture) continuations() int {
	time.Sleep(100 * time.Millisecond)
	f.acp.mu.Lock()
	defer f.acp.mu.Unlock()
	return f.acp.internalCalls
}

func (f *waitFixture) waiting() (failover.LimitWait, bool) { return f.service.Wait(f.id) }

func (f *waitFixture) lastMessage(t *testing.T) string {
	t.Helper()
	messages, err := f.store.LoadMessageRecords(f.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) == 0 {
		return ""
	}
	return messages[len(messages)-1].Content
}

const limitError = "usage_limit_reached"

func TestAWaitContinuesOnceAfterTheResetAndARestart(t *testing.T) {
	f := newWaitFixture(t)
	f.fail(t, limitError)
	w, ok := f.waiting()
	if !ok || !w.ResumeAt.Equal(f.clock().Add(time.Hour)) || w.Agent != acp.AgentCodex {
		t.Fatalf("wait = %+v %v", w, ok)
	}
	f.start(false)
	f.advance(time.Hour + 59*time.Second)
	f.check()
	if n := f.continuations(); n != 0 {
		t.Fatalf("continued %d times before the margin passed", n)
	}
	f.limit(80, 5*time.Hour)
	f.advance(time.Second)
	// The next start picks the overdue wait up by itself.
	t.Cleanup(f.srv.BeginDrain)
	if err := f.srv.ResumeQueuedTurns(); err != nil {
		t.Fatal(err)
	}
	if n := f.continuations(); n != 1 {
		t.Fatalf("continuations = %d, want 1", n)
	}
	if _, ok := f.waiting(); ok {
		t.Fatal("wait kept after continuing")
	}
	f.acp.mu.Lock()
	prompt := f.acp.internal.Message
	f.acp.mu.Unlock()
	if !strings.Contains(prompt, "never replay an uncertain operation") {
		t.Fatalf("prompt = %q", prompt)
	}
	f.check()
	if n := f.continuations(); n != 1 {
		t.Fatalf("continuations = %d after a second check", n)
	}
}

func TestAContinuationThatHitsTheLimitAgainDoesNotWaitAgain(t *testing.T) {
	f := newWaitFixture(t)
	f.fail(t, limitError)
	f.limit(80, 5*time.Hour)
	f.advance(2 * time.Hour)
	f.check()
	if n := f.continuations(); n != 1 {
		t.Fatalf("continuations = %d, want 1", n)
	}
	f.limit(0, time.Hour)
	trigger, turn, err := f.srv.finishTurnWithFailover(acp.Job{ID: f.id, ACPAgent: acp.AgentCodex, State: acp.StateFailed, Error: limitError})
	if err != nil || trigger == "" {
		t.Fatalf("trigger = %q, %v", trigger, err)
	}
	f.srv.runAutoFailover(f.id, turn, trigger, true)
	if w, ok := f.waiting(); ok {
		t.Fatalf("waits again: %+v", w)
	}
	if got := f.lastMessage(t); !strings.Contains(got, "limit reached again") {
		t.Fatalf("notice = %q", got)
	}
	f.fail(t, limitError)
	if _, ok := f.waiting(); !ok {
		t.Fatal("a turn the person starts afterwards may wait again")
	}
}

func TestTwoChecksAtOnceContinueOnce(t *testing.T) {
	f := newWaitFixture(t)
	f.fail(t, limitError)
	f.limit(80, 5*time.Hour)
	f.advance(2 * time.Hour)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(f.check)
	}
	wg.Wait()
	if n := f.continuations(); n != 1 {
		t.Fatalf("continuations = %d, want 1", n)
	}
	session, err := f.store.LoadSession(f.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(session.QueuedMessages) != 0 {
		t.Fatalf("a second continuation is queued: %+v", session.QueuedMessages)
	}
}

func TestAStillReachedLimitMovesThreeTimesThenStops(t *testing.T) {
	f := newWaitFixture(t)
	f.fail(t, limitError)
	for i := 1; i <= 3; i++ {
		f.advance(2 * time.Hour)
		f.limit(0, time.Hour)
		f.check()
		w, ok := f.waiting()
		if !ok || w.Reschedules != i || !w.ResumeAt.Equal(f.clock().Add(time.Hour)) {
			t.Fatalf("move %d: wait = %+v %v", i, w, ok)
		}
	}
	f.advance(2 * time.Hour)
	f.limit(0, time.Hour)
	f.check()
	if _, ok := f.waiting(); ok || f.continuations() != 0 {
		t.Fatal("kept waiting or continued past a reached limit")
	}
	if got := f.lastMessage(t); !strings.Contains(got, "will not continue") {
		t.Fatalf("notice = %q", got)
	}
}

func TestAnythingNewerOrChangedCancelsTheWait(t *testing.T) {
	for name, change := range map[string]func(*testing.T, *waitFixture){
		"a queued message": func(t *testing.T, f *waitFixture) {
			if err := f.store.QueueTurn(storage.TurnDelivery{SessionID: f.id, Message: storage.NewQueuedMessage("do this instead", nil)}); err != nil {
				t.Fatal(err)
			}
		},
		"a running turn": func(t *testing.T, f *waitFixture) {
			if err := f.store.StartSessionTurn(f.id, storage.Turn{ID: "newer"}); err != nil {
				t.Fatal(err)
			}
		},
		"a stopped newer turn": func(t *testing.T, f *waitFixture) {
			if err := f.store.StartSessionTurn(f.id, storage.Turn{ID: "newer"}); err != nil {
				t.Fatal(err)
			}
			if err := f.srv.finishTurn(acp.Job{ID: f.id, State: acp.StateCancelled, StopReason: acp.StopReasonCancelled}); err != nil {
				t.Fatal(err)
			}
		},
		"another agent": func(t *testing.T, f *waitFixture) {
			if _, err := f.store.SwitchSessionAgent(context.Background(), f.id, storage.AgentSelection{Agent: acp.AgentClaude}); err != nil {
				t.Fatal(err)
			}
		},
		"another model": func(t *testing.T, f *waitFixture) {
			if _, err := f.store.SwitchSessionAgent(context.Background(), f.id, storage.AgentSelection{Agent: acp.AgentCodex, Model: "other"}); err != nil {
				t.Fatal(err)
			}
		},
		"archived": func(t *testing.T, f *waitFixture) {
			if err := f.store.SetArchived(f.id, true); err != nil {
				t.Fatal(err)
			}
		},
		"deleted": func(t *testing.T, f *waitFixture) {
			if err := f.store.DeleteThread(f.id); err != nil {
				t.Fatal(err)
			}
		},
		"no longer allowed": func(t *testing.T, f *waitFixture) { f.start(true) },
		"cancelled": func(t *testing.T, f *waitFixture) {
			if err := f.service.DropWait(f.id); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWaitFixture(t)
			f.fail(t, limitError)
			f.limit(80, 5*time.Hour)
			change(t, f)
			f.advance(2 * time.Hour)
			f.check()
			if n := f.continuations(); n != 0 {
				t.Errorf("continuations = %d, want 0", n)
			}
			if w, ok := f.waiting(); ok {
				t.Errorf("wait kept: %+v", w)
			}
		})
	}
}

func TestStartingANewTurnRemovesTheWaitAtOnce(t *testing.T) {
	f := newWaitFixture(t)
	f.fail(t, limitError)
	if err := f.store.QueueTurn(storage.TurnDelivery{SessionID: f.id, Message: storage.NewQueuedMessage("carry on", nil)}); err != nil {
		t.Fatal(err)
	}
	f.srv.drainQueueSoon(f.id)
	if _, ok := f.waiting(); ok {
		t.Fatal("wait kept while the person's turn runs")
	}
}

func TestNoWaitWithoutALimitOrAResetTime(t *testing.T) {
	for name, tc := range map[string]struct {
		error, notice string
		change        func(*waitFixture)
	}{
		"login error":    {"401 unauthorized", "", func(*waitFixture) {}},
		"unknown error":  {"something broke", "", func(*waitFixture) {}},
		"rate limit":     {"429 too many requests", "", func(*waitFixture) {}},
		"not allowed":    {limitError, "", func(f *waitFixture) { f.start(true) }},
		"no reset time":  {limitError, "No reset time is known", func(f *waitFixture) { f.limit(50, time.Hour) }},
		"nine days away": {limitError, "No reset time is known", func(f *waitFixture) { f.limit(0, 9*24*time.Hour) }},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWaitFixture(t)
			tc.change(f)
			f.fail(t, tc.error)
			if w, ok := f.waiting(); ok {
				t.Errorf("waiting: %+v", w)
			}
			if got := f.lastMessage(t); tc.notice == "" && got != "" || !strings.Contains(got, tc.notice) {
				t.Errorf("notice = %q, want %q", got, tc.notice)
			}
		})
	}
}

func TestTheResetTimeCanComeFromTheMessage(t *testing.T) {
	f := newWaitFixture(t)
	f.limit(50, time.Hour)
	f.fail(t, "usage_limit_reached, try again in 2 hours")
	if w, ok := f.waiting(); !ok || !w.ResumeAt.Equal(f.clock().Add(2*time.Hour)) {
		t.Fatalf("wait = %+v %v", w, ok)
	}
}

func TestRoutineAndBotTurnsDoNotWait(t *testing.T) {
	for name, output := range map[string]storage.TurnOutput{
		"routine":     {Run: "run"},
		"bot":         {ReplyTo: "bot"},
		"bot message": {Hops: 1},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWaitFixture(t)
			if err := f.store.StartSessionTurn(f.id, storage.Turn{ID: "run", Output: &output}); err != nil {
				t.Fatal(err)
			}
			session, err := f.store.LoadSession(f.id)
			if err != nil {
				t.Fatal(err)
			}
			ended := *session.Turn
			if err := f.store.FinishSessionTurn(f.id, storage.StatusError, limitError, time.Now().UTC(), nil); err != nil {
				t.Fatal(err)
			}
			f.srv.runAutoFailover(f.id, ended, limitError, true)
			if w, ok := f.waiting(); ok {
				t.Fatalf("waiting: %+v", w)
			}
		})
	}
}

func TestARefusedLaunchEndsTheContinuationForGood(t *testing.T) {
	f := newWaitFixture(t)
	f.fail(t, limitError)
	f.limit(80, 5*time.Hour)
	f.acp.internalErr = errors.New("paid API is off for openai")
	f.advance(2 * time.Hour)
	f.check()
	if n := f.continuations(); n != 1 {
		t.Fatalf("launch attempts = %d, want 1", n)
	}
	session, err := f.store.LoadSession(f.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(session.QueuedMessages) != 0 || session.Turn != nil {
		t.Fatalf("refused continuation is still pending: %+v", session)
	}
	if got := f.lastMessage(t); !strings.Contains(got, "paid API is off") {
		t.Fatalf("notice = %q", got)
	}
}
