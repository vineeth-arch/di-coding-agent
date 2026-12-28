package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/bots"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

func (s *Server) HandleACPTurnFinished(_ context.Context, job acp.Job) {
	trigger, turn, err := s.finishTurnWithFailover(job)
	if err != nil {
		s.logger().Error("finish turn and deliver result", "session", job.ID, "error", err)
		_ = s.Store.UpdateSessionStatus(job.ID, storage.StatusInterrupted, err.Error(), time.Time{})
		s.publishSessionChanged(job.ID)
		return
	}
	if s.TurnFinished != nil && job.ID != "" {
		go s.TurnFinished(job.ID, job.State == acp.StateFailed)
	}
	if trigger != "" {
		go s.runAutoFailover(job.ID, turn, trigger, job.State == acp.StateFailed)
	}
}

func (s *Server) finishTurn(job acp.Job) error {
	_, _, err := s.finishTurnWithFailover(job)
	return err
}

// finishTurnWithFailover does the bookkeeping of a turn that ended: it delivers the
// turn's result to whoever waits for it, closes its routine run, records
// how it ended, and returns the limit notice that should move the thread to
// another provider, or "" when no failover should run, with the turn that ended.
func (s *Server) finishTurnWithFailover(job acp.Job) (string, storage.Turn, error) {
	status := storage.SessionStatusForACPState(job.State, job.StopReason)
	if job.ID == "" || status == "" {
		return "", storage.Turn{}, nil
	}
	session, err := s.Store.LoadSession(job.ID)
	if err != nil {
		return "", storage.Turn{}, err
	}
	ids := []string{job.ID}
	if session.ParentID != "" {
		ids = append(ids, session.ParentID)
	}
	if session.Turn != nil {
		for _, recipient := range session.Turn.Recipients() {
			if !recipient.Parent {
				ids = append(ids, recipient.ReplyTo)
			}
		}
	}
	unlock := s.lockSession(ids...)
	session, err = s.Store.LoadSession(job.ID)
	var deliveries []storage.TurnDelivery
	if err == nil && session.Turn != nil && status != storage.StatusInterrupted {
		var parent *storage.Session
		if session.Turn.NotifyParent && session.ParentID != "" {
			loaded, loadErr := s.Store.LoadSession(session.ParentID)
			if loadErr != nil {
				err = loadErr
			} else if loaded.RuntimeRef != nil && loaded.RuntimeRef.Agent != acp.AgentJaz {
				parent = &loaded
			}
		}
		for _, recipient := range session.Turn.Recipients() {
			if !recipient.Parent {
				if answer := bots.Answer(session, recipient); answer != nil {
					deliveries = append(deliveries, *answer)
				}
				continue
			}
			if parent == nil {
				continue
			}
			message := storage.NewInternalQueuedMessage(acp.CompletionPrompt(job, "the user"))
			message.From = job.ID
			// Work started for another bot reports to that bot while it is
			// still there.
			if recipient.ReplyTo != "" {
				if asker, err := s.Store.LoadSession(recipient.ReplyTo); err == nil && !asker.Archived {
					message.Text = bots.ResultPrompt(job)
					message.Output = &storage.TurnOutput{ReplyTo: recipient.ReplyTo, Hops: recipient.Hops}
				}
			}
			deliveries = append(deliveries, storage.TurnDelivery{SessionID: parent.ID, Message: message})
		}
		output := session.Turn.Output
		// The run closes before its turn does; a restart in between finds the
		// run closed and only finishes the turn's bookkeeping.
		if run := loopRun(session); run != "" && err == nil {
			err = s.Loops.Finish(run, LoopRunStatus(job.State), job.Error, output != nil && (output.Shown || len(output.Replies) > 0))
		}
		if err == nil {
			err = s.Store.FinishSessionTurn(job.ID, status, job.Error, time.Now().UTC(), deliveries)
		}
	} else if err == nil && job.State == acp.StateIdle {
		err = s.Store.CompleteSession(job.ID, time.Now().UTC())
	} else if err == nil {
		err = s.Store.UpdateSessionStatus(job.ID, status, job.Error, time.Time{})
	}
	unlock()
	if err != nil {
		return "", storage.Turn{}, err
	}
	// Any turn that ends is newer than a wait for an earlier one.
	if session.Turn != nil {
		s.dropLimitWait(job.ID)
	}
	s.publishMessagesChanged(job.ID)
	s.publishSessionChanged(job.ID)
	if s.Events != nil {
		s.Events.Publish(sessionevents.Event{SessionID: job.ID, Type: sessionevents.TypeTurnFinished, ACP: acp.FinishedEvent(job, session.Turn)})
	}
	for _, delivery := range deliveries {
		s.publishSessionChanged(delivery.SessionID)
		s.drainQueueSoon(delivery.SessionID)
	}
	trigger := s.failoverTrigger(session, job)
	var turn storage.Turn
	if session.Turn != nil {
		turn = *session.Turn
	}
	if trigger == "" && job.State == acp.StateFailed {
		s.recordNetworkWait(session, turn, job.Error)
	}
	// A stop that makes way for a steered prompt leaves the next turn to it.
	if trigger == "" && status != storage.StatusInterrupted && (job.State != acp.StateCancelled || session.PendingSteer == nil) {
		s.drainQueueSoon(job.ID)
	}
	return trigger, turn, nil
}

// failoverTrigger is the limit notice a finished turn ran into: a failed
// turn's error, or the reply of a turn whose provider answered with only a
// limit notice. A turn that ends normally otherwise resets the handoff count.
func (s *Server) failoverTrigger(session storage.Session, job acp.Job) string {
	if s.AutoFailover == nil {
		return ""
	}
	switch job.State {
	case acp.StateFailed:
		if s.AutoFailover.ShouldAttempt(session, job.Error, true) {
			return job.Error
		}
	case acp.StateIdle:
		if s.AutoFailover.ShouldAttempt(session, job.Reply, false) {
			return job.Reply
		}
		s.AutoFailover.TurnSucceeded(job.ID)
		// Switch between turns, never mid-turn, while the limit still holds.
		if trigger := s.AutoFailover.LimitApproaching(session); trigger != "" {
			return trigger
		}
	}
	return ""
}

// overtaken reports that the user has moved past the turn that ended.
func overtaken(session storage.Session, ended storage.Turn) bool {
	if turn := session.Turn; turn != nil && (turn.ID != ended.ID || !turn.StartedAt.Equal(ended.StartedAt)) {
		return true
	}
	if !ended.StartedAt.IsZero() && session.CompletedTurnStartedAt.After(ended.StartedAt) {
		return true
	}
	return session.PendingSteer != nil || slices.ContainsFunc(session.QueuedMessages, func(m storage.QueuedMessage) bool { return !m.IsInternal() })
}

func (s *Server) runAutoFailover(sessionID string, ended storage.Turn, errText string, failed bool) {
	if s.AutoFailover == nil || sessionID == "" {
		return
	}
	session, err := s.Store.LoadSession(sessionID)
	if err != nil {
		return
	}
	if overtaken(session, ended) {
		s.drainQueueSoon(sessionID)
		return
	}
	prompt, switchedTo, pausedReason, handled := s.AutoFailover.TryAutoFailover(context.Background(), session, errText, failed)
	if pausedReason != "" {
		if err := s.PostNotice(sessionID, pausedReason); err != nil {
			s.logger().Warn("post auto failover pause notice", "session", sessionID, "error", err)
		}
	}
	// A turn can arrive while the thread switches.
	if current, err := s.Store.LoadSession(sessionID); err != nil || overtaken(current, ended) {
		handled = false
	} else if !handled {
		s.recordLimitWait(context.Background(), session, ended, errText, failed)
	}
	if !handled {
		s.drainQueueSoon(sessionID)
		return
	}
	if err := s.QueueInternalTurn(context.Background(), storage.TurnDelivery{
		SessionID: sessionID,
		Message:   storage.NewInternalQueuedMessage(prompt),
	}); err != nil {
		s.logger().Warn("queue auto failover continuation", "session", sessionID, "provider", switchedTo, "error", err)
		s.drainQueueSoon(sessionID)
	}
}

func (s *Server) internalPrompt(prompt storage.QueuedMessage) (string, error) {
	if prompt.From == "" {
		return prompt.Text, nil
	}
	source, err := s.Store.LoadSession(prompt.From)
	if errors.Is(err, storage.ErrSessionNotFound) {
		return prompt.Text, nil
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\n\nCurrent state of thread %s: %s. The result above describes a completed turn. Newer user instructions and current thread state take precedence over its earlier directions.", prompt.Text, source.Slug, source.Status), nil
}

// loopRun is the routine run a thread's current turn does: the one its turn
// or claimed message names.
func loopRun(session storage.Session) string {
	if session.Turn == nil {
		return ""
	}
	if session.Turn.PendingMessage != nil {
		return session.Turn.PendingMessage.Output.LoopRun()
	}
	return session.Turn.Output.LoopRun()
}

// ResumeLoopRuns settles the routine runs the last process left open, once
// resumed turns and queues hold theirs again.
func (s *Server) ResumeLoopRuns(ctx context.Context) error {
	sessions, err := s.Store.ListSessions(storage.SessionFilter{Runtime: storage.RuntimeACP, IncludeChildren: true, IncludeSourced: true})
	if err != nil {
		return err
	}
	held := map[string]bool{}
	for _, session := range sessions {
		for _, message := range session.QueuedMessages {
			held[message.Output.LoopRun()] = true
		}
		if session.Status == storage.StatusRunning {
			held[loopRun(session)] = true
		}
	}
	return s.Loops.Resume(ctx, held)
}

func (s *Server) ResumeQueuedTurns() error {
	sessions, err := s.Store.ListSessions(storage.SessionFilter{Runtime: storage.RuntimeACP, IncludeChildren: true, IncludeSourced: true})
	if err != nil {
		return err
	}
	s.watchLimitWaits()
	for _, session := range sessions {
		if takesQueuedTurns(session.Status) && len(session.QueuedMessages) > 0 {
			s.drainQueueSoon(session.ID)
		}
	}
	return nil
}

// FailInterruptedTurn ends an interrupted turn that cannot resume as failed,
// so the thread or bot waiting on it hears, as when a running turn fails.
func (s *Server) FailInterruptedTurn(_ context.Context, id string, cause error) error {
	session, err := s.Store.LoadSession(id)
	if err != nil {
		return err
	}
	if session.Turn == nil && session.Status != storage.StatusInterrupted {
		return nil
	}
	job := acp.Job{ID: id, Slug: session.Slug, State: acp.StateFailed, Error: cause.Error()}
	if errors.Is(cause, storage.ErrPromptUnconfirmed) {
		job.State, job.Error = acp.StateInterrupted, storage.ErrPromptUnconfirmed.Error()
		if session.Turn != nil && !session.Turn.ContinuationOf.IsZero() {
			job.Error = "Design Insaeit Agent restarted before the agent confirmed the continuation. Earlier task progress is saved."
		}
	}
	if session.RuntimeRef != nil {
		job.ACPAgent = session.RuntimeRef.Agent
	}
	return s.finishTurn(job)
}

func (s *Server) ResumeInterruptedTurn(ctx context.Context, id string) error {
	if err := s.Store.CheckTaskAdmission(id); err != nil {
		return err
	}
	session, err := s.Store.LoadSession(id)
	if err != nil {
		return err
	}
	if runID := loopRun(session); runID != "" {
		run, closed, err := s.Loops.Closed(runID)
		if err != nil {
			return err
		}
		if closed {
			// Recovery holds this thread's lock, which the bookkeeping takes.
			go s.HandleACPTurnFinished(context.WithoutCancel(ctx), acp.Job{ID: id, State: loopRunState(run.Status), Error: run.Error})
			return nil
		}
	}
	if session.Turn != nil && session.Turn.PendingMessage != nil {
		if session.Turn.PendingMessage.IsAction() {
			go s.runClaimedTurn(context.WithoutCancel(ctx), session, session.Turn.PendingMessage)
			return nil
		}
		prompt := *session.Turn.PendingMessage
		err := s.startQueuedPrompt(ctx, session, prompt)
		if errors.Is(err, acp.ErrPlanRejected) {
			prompt.StartError = err.Error()
			return s.restoreQueuedPromptLocked(id, prompt, 0, prompt.StartError)
		}
		return err
	}
	return s.ACP.ResumeInterruptedTurn(ctx, id)
}
