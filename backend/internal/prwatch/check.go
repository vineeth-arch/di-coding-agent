package prwatch

import (
	"context"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	maxBackoff = 15 * time.Minute
	// A tick that arrives a moment early still counts as due.
	tickSlack = 5 * time.Second
)

// check runs every due watch, one after another.
func (s *Service) check(ctx context.Context) {
	watches, err := s.watches()
	if err != nil {
		log.Printf("pr watch: %v", err)
		return
	}
	for sessionID, w := range watches {
		if ctx.Err() != nil {
			return
		}
		started := s.now()
		err := s.checkOne(ctx, sessionID, w, started)
		if err == nil || ctx.Err() != nil {
			continue
		}
		log.Printf("pr watch %s#%d: %v", w.Repo, w.Number, err)
		s.update(sessionID, w, func(w *watch) {
			w.LastCheck, w.LastError = started, err.Error()
			w.Failures = min(w.Failures+1, 5)
			w.NextCheck = started.Add(min(checkEvery<<(w.Failures-1), maxBackoff))
		})
	}
}

// current reports whether the thread still watches the pull request of w.
// The caller holds mu.
func (s *Service) current(sessionID string, w *watch) bool {
	var now watch
	ok, err := s.load(watchPrefix+sessionID, &now)
	if err != nil || !ok || now.historyKey() != w.historyKey() {
		return false
	}
	*w = now
	return true
}

func (s *Service) update(sessionID string, w watch, change func(*watch)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.current(sessionID, &w) {
		return
	}
	change(&w)
	if err := s.save(watchPrefix+sessionID, w); err != nil {
		log.Printf("pr watch: %v", err)
	}
}

// busy reports a thread that a wake has to wait for.
func busy(s storage.Session) bool {
	return s.Archived || (s.Status != storage.StatusIdle && s.Status != storage.StatusError) ||
		len(s.QueuedMessages) > 0 || s.PendingSteer != nil
}

func (s *Service) checkOne(ctx context.Context, sessionID string, w watch, started time.Time) error {
	session, err := s.store.LoadSession(sessionID)
	if errors.Is(err, storage.ErrSessionNotFound) {
		_, err = s.Disable(sessionID)
		return err
	}
	if err != nil || started.Add(tickSlack).Before(w.NextCheck) {
		return err
	}
	status, err := s.gh.PRStatus(ctx, w.Repo, w.Number)
	if err != nil {
		return err
	}
	if status.State != "OPEN" {
		return s.finish(sessionID, w, status.State)
	}
	feedback, err := s.gh.PRFeedback(ctx, w.Repo, w.Number)
	if err != nil {
		return err
	}

	s.mu.Lock()
	var h history
	_, err = s.load(w.historyKey(), &h)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	events := unseen(h, status, feedback)
	due := len(events) > 0 && !busy(session)

	var prompt string
	if due && h.Wakes < maxWakes {
		prompt = s.prompt(ctx, w, status.Head, events)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil || !s.current(sessionID, &w) {
		return nil
	}
	w.LastCheck, w.LastError, w.Failures, w.NextCheck = started, "", 0, time.Time{}
	w.Waiting = len(events) > 0 && busy(session)
	if err := s.save(watchPrefix+sessionID, w); err != nil || !due {
		return err
	}
	// The thread or the count may have moved while gh ran.
	session, err = s.store.LoadSession(sessionID)
	if err != nil || busy(session) {
		return err
	}
	h = history{}
	if _, err := s.load(w.historyKey(), &h); err != nil {
		return err
	}
	if h.Wakes >= maxWakes {
		if h.Noticed {
			return nil
		}
		h.Noticed = true
		if err := s.save(w.historyKey(), h); err != nil {
			return err
		}
		return s.ops.PostNotice(sessionID, fmt.Sprintf("Pull request %s#%d needs work again, but this thread has already been woken %d times for it. Press Reset under Watch this pull request to allow more.", w.Repo, w.Number, maxWakes))
	}
	if prompt == "" {
		return nil
	}
	before := h
	h.Wakes++
	for _, e := range events {
		h.Seen = append(slices.Clip(h.Seen), e.key)
	}
	// Stored before queueing, so no event can wake twice.
	if err := s.save(w.historyKey(), h); err != nil {
		return err
	}
	message := storage.NewInternalQueuedMessage(prompt)
	if err := s.ops.QueueInternalTurn(ctx, storage.TurnDelivery{SessionID: sessionID, Message: message}); err != nil {
		// Nothing was queued, so the events have not woken anyone.
		return errors.Join(err, s.save(w.historyKey(), before))
	}
	return nil
}

// finish ends the watch of a merged or closed pull request.
func (s *Service) finish(sessionID string, w watch, state string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.current(sessionID, &w) {
		return nil
	}
	if err := s.ops.PostNotice(sessionID, fmt.Sprintf("Pull request %s#%d was %s. Stopped watching it.", w.Repo, w.Number, strings.ToLower(state))); err != nil {
		return err
	}
	return s.store.DeleteSetting(namespace, watchPrefix+sessionID)
}
