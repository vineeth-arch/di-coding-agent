package server

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	limitWaitCheckEvery = 5 * time.Second
	limitWaitMargin     = time.Minute
	maxLimitReschedules = 3

	// limitTurnPrefix marks the ID of a turn that continues by itself. A network
	// retry adds networkMark, its number and, when it retries the continuation
	// after a limit reset, limitedMark, so the counts are stored with the turn
	// and a turn the person starts has none.
	limitTurnPrefix = "limit-reset-"
	networkMark     = "network-"
	limitedMark     = "limited-"

	limitPrompt = "The usage limit that stopped you has reset. Continue the task you were working on. First inspect what was already done and the existing results; do not repeat completed work, and never replay an uncertain operation."

	networkPrompt = "The connection to the provider failed. Continue the task you were working on. First inspect what was already done and the existing results; do not repeat completed work, and never replay an uncertain operation."

	offlineNotice      = "The provider could not be reached after 3 retries. When you are back online, send a message to try again."
	noResetNotice      = "Usage limit reached. No reset time is known, so this chat will not continue by itself."
	limitedAgainNotice = "Usage limit reached again after this chat continued once by itself. Send a message when you want it to go on."
	stillLimitedNotice = "The usage limit is still reached, so this chat will not continue by itself."
	notContinuedNotice = "Could not continue this chat by itself: "
)

var networkRetryDelays = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute}

// networkRetry reads a turn ID: which network retry it is, and whether it
// already used the one continuation after a limit reset.
func networkRetry(turnID string) (number int, afterLimit bool) {
	rest, continued := strings.CutPrefix(turnID, limitTurnPrefix)
	rest, retry := strings.CutPrefix(rest, networkMark)
	if !continued || !retry {
		return 0, continued
	}
	digit, rest, _ := strings.Cut(rest, "-")
	number, _ = strconv.Atoi(digit)
	return number, strings.HasPrefix(rest, limitedMark)
}

// limitWaiter is an AutoFailover that can also continue a thread after its
// limit resets.
type limitWaiter interface {
	LimitWaits() *failover.Service
	// MayWait reports whether the thread may continue without the person.
	MayWait(session storage.Session) bool
}

// recordLimitWait notes when a thread a limit stopped, and that failover left
// where it was, continues. Turns that answer a routine run, a bot or a parent
// were settled when they ended, so they never continue.
func (s *Server) recordLimitWait(ctx context.Context, before storage.Session, ended storage.Turn, errText string, failed bool) {
	waiter, ok := s.AutoFailover.(limitWaiter)
	if !ok || !unattended(ended) ||
		failover.ClassifyFailure(errText, 0, "").Category != failover.FailureQuotaExhausted ||
		// A turn that ended well waits for nothing, however near its limit is.
		!failed && !failover.IsLimitMessage(errText) {
		return
	}
	session, err := s.Store.LoadSession(before.ID)
	if err != nil || session.RuntimeRef == nil || !sameAgent(session, limitWaitFor(before, ended)) || !waiter.MayWait(session) {
		return
	}
	// One continuation for each turn the person started, so an unattended
	// thread cannot use up limit after limit.
	if _, afterLimit := networkRetry(ended.ID); afterLimit {
		s.postLimitNotice(session.ID, limitedAgainNotice)
		return
	}
	waits := waiter.LimitWaits()
	wait := limitWaitFor(session, ended)
	_, at := waits.QuotaReset(ctx, wait.Agent, wait.ModelProvider)
	if !failover.UsableReset(at, waits.Now()) {
		at = failover.ResetInMessage(errText, waits.Now())
	}
	if !failover.UsableReset(at, waits.Now()) {
		s.postLimitNotice(session.ID, noResetNotice)
		return
	}
	wait.ResumeAt = at.UTC()
	s.saveWait(waits, wait, ended)
}

// recordNetworkWait notes when a turn whose provider could not be reached is
// tried again, on the same agent and model.
func (s *Server) recordNetworkWait(before storage.Session, ended storage.Turn, errText string) {
	waiter, ok := s.AutoFailover.(limitWaiter)
	if !ok || !unattended(ended) || failover.ClassifyFailure(errText, 0, "").Category != failover.FailureNetworkFailure {
		return
	}
	session, err := s.Store.LoadSession(before.ID)
	if err != nil || session.RuntimeRef == nil || !sameAgent(session, limitWaitFor(before, ended)) || !waiter.MayWait(session) {
		return
	}
	done, _ := networkRetry(ended.ID)
	if done >= len(networkRetryDelays) {
		s.postLimitNotice(session.ID, offlineNotice)
		return
	}
	waits := waiter.LimitWaits()
	wait := limitWaitFor(session, ended)
	wait.Retry, wait.ResumeAt = done+1, waits.Now().Add(networkRetryDelays[done]).UTC()
	s.saveWait(waits, wait, ended)
}

// unattended reports a turn that nobody else was waiting on.
func unattended(ended storage.Turn) bool {
	return !ended.StartedAt.IsZero() && len(ended.Owes) == 0 && answersNobodyElse(ended.Output) &&
		(ended.PendingMessage == nil || answersNobodyElse(ended.PendingMessage.Output))
}

// answersNobodyElse reports an output that goes to no routine run or bot. A
// turn the person starts has an output too.
func answersNobodyElse(o *storage.TurnOutput) bool {
	return o == nil || o.Run == "" && o.ReplyTo == "" && o.Hops == 0
}

func (s *Server) saveWait(waits *failover.Service, wait failover.LimitWait, ended storage.Turn) {
	unlock := s.lockSession(wait.SessionID)
	defer unlock()
	if session, err := s.Store.LoadSession(wait.SessionID); err != nil || overtaken(session, ended) {
		return
	}
	if err := waits.SaveWait(wait); err != nil {
		s.logger().Error("save wait", "session", wait.SessionID, "error", err)
	}
}

func limitWaitFor(session storage.Session, ended storage.Turn) failover.LimitWait {
	wait := failover.LimitWait{SessionID: session.ID, TurnID: ended.ID, TurnStartedAt: ended.StartedAt, Model: session.Model, ModelProvider: session.ModelProvider}
	if session.RuntimeRef != nil {
		wait.Agent = session.RuntimeRef.Agent
	}
	return wait
}

func sameAgent(session storage.Session, wait failover.LimitWait) bool {
	now := limitWaitFor(session, storage.Turn{})
	return now.Agent == wait.Agent && now.Model == wait.Model && now.ModelProvider == wait.ModelProvider
}

// waitIsStale reports that the thread is no longer the one the wait was for.
func waitIsStale(waiter limitWaiter, session storage.Session, wait failover.LimitWait) bool {
	return session.Archived || session.Status == storage.StatusInterrupted || !sameAgent(session, wait) ||
		overtaken(session, storage.Turn{ID: wait.TurnID, StartedAt: wait.TurnStartedAt}) || !waiter.MayWait(session)
}

func (s *Server) dropLimitWait(sessionID string) {
	waiter, ok := s.AutoFailover.(limitWaiter)
	if !ok {
		return
	}
	if err := waiter.LimitWaits().DropWait(sessionID); err != nil {
		s.logger().Error("remove limit wait", "session", sessionID, "error", err)
	}
}

func (s *Server) postLimitNotice(sessionID, text string) {
	if err := s.PostNotice(sessionID, text); err != nil {
		s.logger().Warn("post limit notice", "session", sessionID, "error", err)
	}
}

// watchLimitWaits compares the wall clock on a short interval: one long timer
// would drift by however long the computer slept.
func (s *Server) watchLimitWaits() {
	if _, ok := s.AutoFailover.(limitWaiter); !ok {
		return
	}
	go func() {
		ticker := time.NewTicker(limitWaitCheckEvery)
		defer ticker.Stop()
		for !s.draining.Load() {
			s.checkLimitWaits(context.Background())
			<-ticker.C
		}
	}()
}

func (s *Server) checkLimitWaits(ctx context.Context) {
	waiter, ok := s.AutoFailover.(limitWaiter)
	if !ok || s.draining.Load() {
		return
	}
	waits, err := waiter.LimitWaits().Waits()
	if err != nil {
		s.logger().Error("list limit waits", "error", err)
		return
	}
	for _, wait := range waits {
		s.checkLimitWait(ctx, waiter, wait)
	}
}

func (s *Server) checkLimitWait(ctx context.Context, waiter limitWaiter, wait failover.LimitWait) {
	waits := waiter.LimitWaits()
	session, err := s.Store.LoadSession(wait.SessionID)
	if errors.Is(err, storage.ErrSessionNotFound) || err == nil && waitIsStale(waiter, session, wait) {
		waits.TakeWait(wait)
		return
	}
	if err != nil {
		return
	}
	if wait.Retry > 0 {
		if !waits.Now().Before(wait.ResumeAt) {
			s.continueWait(waiter, wait)
		}
		return
	}
	// Reading the quota asks the provider, so not while the thread is busy.
	if waits.Now().Before(wait.ResumeAt.Add(limitWaitMargin)) || !s.takesTurnNow(session) {
		return
	}
	reached, reset := waits.QuotaReset(ctx, wait.Agent, wait.ModelProvider)
	if !reached {
		s.continueWait(waiter, wait)
		return
	}
	if wait.Reschedules < maxLimitReschedules && failover.UsableReset(reset, waits.Now()) {
		next := wait
		next.ResumeAt, next.Reschedules = reset.UTC(), wait.Reschedules+1
		waits.MoveWait(wait, next)
		return
	}
	if waits.TakeWait(wait) {
		s.postLimitNotice(wait.SessionID, stillLimitedNotice)
	}
}

func (s *Server) takesTurnNow(session storage.Session) bool {
	return takesQueuedTurns(session.Status) && !s.sessionRuntimeRunning(session) && s.Store.CheckTaskAdmission(session.ID) == nil
}

// continueWait removes the wait and only then queues the turn, so a
// crash between the two loses the continuation and never runs it twice.
func (s *Server) continueWait(waiter limitWaiter, wait failover.LimitWait) {
	queued := func() bool {
		unlock := s.lockSession(wait.SessionID)
		defer unlock()
		// A prompt being admitted is newer than the wait.
		if s.Locks != nil {
			release, ok := s.Locks.TryLock(promptAdmissionKey(wait.SessionID))
			if !ok {
				return false
			}
			defer release()
		}
		session, err := s.Store.LoadSession(wait.SessionID)
		if err != nil || waitIsStale(waiter, session, wait) || !s.takesTurnNow(session) ||
			!waiter.LimitWaits().TakeWait(wait) {
			return false
		}
		prompt, id := limitPrompt, limitTurnPrefix
		if wait.Retry > 0 {
			prompt, id = networkPrompt, id+networkMark+strconv.Itoa(wait.Retry)+"-"
			if _, afterLimit := networkRetry(wait.TurnID); afterLimit {
				id += limitedMark
			}
		}
		message := storage.NewInternalQueuedMessage(prompt)
		message.ID = id + uuid.NewString()
		if err := s.Store.QueueTurn(storage.TurnDelivery{SessionID: session.ID, Message: message}); err != nil {
			s.logger().Error("queue continuation", "session", session.ID, "error", err)
			return false
		}
		return true
	}()
	if queued {
		s.drainQueueSoon(wait.SessionID)
	}
}
