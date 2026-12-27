package server

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/gluonfield/jaz/backend/internal/failover"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	limitWaitCheckEvery = 30 * time.Second
	limitWaitMargin     = time.Minute
	maxLimitReschedules = 3

	// limitTurnPrefix marks the ID of a turn that continues after a reset.
	limitTurnPrefix = "limit-reset-"

	limitPrompt = "The usage limit that stopped you has reset. Continue the task you were working on. First inspect what was already done and the existing results; do not repeat completed work, and never replay an uncertain operation."

	noResetNotice      = "Usage limit reached. No reset time is known, so this chat will not continue by itself."
	limitedAgainNotice = "Usage limit reached again after this chat continued once by itself. Send a message when you want it to go on."
	stillLimitedNotice = "The usage limit is still reached, so this chat will not continue by itself."
	notContinuedNotice = "Could not continue after the usage limit reset: "
)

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
	if !ok || ended.StartedAt.IsZero() || ended.Output != nil || len(ended.Owes) > 0 ||
		ended.PendingMessage != nil && ended.PendingMessage.Output != nil ||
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
	if strings.HasPrefix(ended.ID, limitTurnPrefix) {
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
	unlock := s.lockSession(session.ID)
	defer unlock()
	if session, err = s.Store.LoadSession(session.ID); err != nil || overtaken(session, ended) {
		return
	}
	if err := waits.SaveWait(wait); err != nil {
		s.logger().Error("save limit wait", "session", session.ID, "error", err)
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
	if err != nil || waits.Now().Before(wait.ResumeAt.Add(limitWaitMargin)) {
		return
	}
	reached, reset := waits.QuotaReset(ctx, wait.Agent, wait.ModelProvider)
	if !reached {
		s.continueAfterReset(waiter, wait)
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

// continueAfterReset removes the wait and only then queues the turn, so a
// crash between the two loses the continuation and never runs it twice.
func (s *Server) continueAfterReset(waiter limitWaiter, wait failover.LimitWait) {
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
		if err != nil || waitIsStale(waiter, session, wait) || !takesQueuedTurns(session.Status) ||
			s.sessionRuntimeRunning(session) || s.Store.CheckTaskAdmission(session.ID) != nil ||
			!waiter.LimitWaits().TakeWait(wait) {
			return false
		}
		message := storage.NewInternalQueuedMessage(limitPrompt)
		message.ID = limitTurnPrefix + uuid.NewString()
		if err := s.Store.QueueTurn(storage.TurnDelivery{SessionID: session.ID, Message: message}); err != nil {
			s.logger().Error("queue continuation after limit reset", "session", session.ID, "error", err)
			return false
		}
		return true
	}()
	if queued {
		s.drainQueueSoon(wait.SessionID)
	}
}
