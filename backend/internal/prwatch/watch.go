package prwatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	namespace   = "di_pr_watch"
	watchPrefix = "watch:"
	maxWakes    = 3
)

var (
	ErrFinished    = errors.New("this pull request is already merged or closed")
	ErrNoDirectory = errors.New("this thread has no working folder")
	ErrNotWatching = errors.New("this thread is not watching a pull request")
)

// watch is a thread's switched-on watch, keyed by thread.
type watch struct {
	Repo      string    `json:"repo"`
	Number    int       `json:"number"`
	URL       string    `json:"url"`
	LastCheck time.Time `json:"last_check,omitzero"`
	LastError string    `json:"last_error,omitempty"`
	Failures  int       `json:"failures,omitempty"`
	NextCheck time.Time `json:"next_check,omitzero"`
	Waiting   bool      `json:"waiting,omitempty"`
}

// history is what a pull request has already woken for. It outlives the watch,
// so switching it off and on neither repeats a wake nor resets the count.
type history struct {
	Wakes   int      `json:"wakes,omitempty"`
	Noticed bool     `json:"noticed,omitempty"`
	Seen    []string `json:"seen,omitempty"`
}

func (w watch) historyKey() string { return fmt.Sprintf("pr:%s#%d", w.Repo, w.Number) }

type View struct {
	On           bool      `json:"on"`
	Repo         string    `json:"repo,omitempty"`
	Number       int       `json:"number,omitempty"`
	URL          string    `json:"url,omitempty"`
	WakesUsed    int       `json:"wakes_used"`
	WakesAllowed int       `json:"wakes_allowed"`
	LastCheck    time.Time `json:"last_check,omitzero"`
	LastError    string    `json:"last_error,omitempty"`
	State        string    `json:"state"` // off, watching, waiting, limit
}

// load reads a record, leaving v untouched when there is none.
func (s *Service) load(key string, v any) (bool, error) {
	setting, err := s.store.LoadSetting(namespace, key)
	if errors.Is(err, storage.ErrSettingNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(setting.Value, v)
}

func (s *Service) save(key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.store.SaveSetting(namespace, key, raw)
	return err
}

// watches are the switched-on watches by thread.
func (s *Service) watches() (map[string]watch, error) {
	settings, err := s.store.ListSettings(namespace)
	if err != nil {
		return nil, err
	}
	out := map[string]watch{}
	for _, setting := range settings {
		id, ok := strings.CutPrefix(setting.Key, watchPrefix)
		if !ok {
			continue
		}
		var w watch
		if err := json.Unmarshal(setting.Value, &w); err != nil {
			return nil, err
		}
		out[id] = w
	}
	return out, nil
}

func (s *Service) View(sessionID string) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.view(sessionID)
}

func (s *Service) view(sessionID string) (View, error) {
	view := View{State: "off", WakesAllowed: maxWakes}
	var w watch
	if ok, err := s.load(watchPrefix+sessionID, &w); !ok || err != nil {
		return view, err
	}
	var h history
	if _, err := s.load(w.historyKey(), &h); err != nil {
		return view, err
	}
	view.On, view.Repo, view.Number, view.URL = true, w.Repo, w.Number, w.URL
	view.WakesUsed, view.LastCheck, view.LastError = h.Wakes, w.LastCheck, w.LastError
	switch {
	case h.Wakes >= maxWakes:
		view.State = "limit"
	case w.Waiting:
		view.State = "waiting"
	default:
		view.State = "watching"
	}
	return view, nil
}

// Enable watches the pull request of the thread's checked-out branch. Comments
// and reviews already there do not wake it; a check already failing does.
func (s *Service) Enable(ctx context.Context, sessionID string) (View, error) {
	session, err := s.store.LoadSession(sessionID)
	if err != nil {
		return View{}, err
	}
	if current, err := s.View(session.ID); err != nil || current.On {
		return current, err
	}
	if session.RuntimeRef == nil || session.RuntimeRef.Cwd == "" {
		return View{}, ErrNoDirectory
	}
	ref, err := s.gh.CurrentPR(ctx, session.RuntimeRef.Cwd)
	if err != nil {
		return View{}, err
	}
	if ref.State != "OPEN" {
		return View{}, ErrFinished
	}
	feedback, err := s.gh.PRFeedback(ctx, ref.Repo, ref.Number)
	if err != nil {
		return View{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	w := watch{Repo: ref.Repo, Number: ref.Number, URL: ref.URL}
	var h history
	if _, err := s.load(w.historyKey(), &h); err != nil {
		return View{}, err
	}
	for _, f := range feedback {
		if !slices.Contains(h.Seen, f.ID) {
			h.Seen = append(h.Seen, f.ID)
		}
	}
	if err := errors.Join(s.save(w.historyKey(), h), s.save(watchPrefix+session.ID, w)); err != nil {
		return View{}, err
	}
	return s.view(session.ID)
}

func (s *Service) Disable(sessionID string) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store.DeleteSetting(namespace, watchPrefix+sessionID); err != nil && !errors.Is(err, storage.ErrSettingNotFound) {
		return View{}, err
	}
	return s.view(sessionID)
}

// Reset gives the watched pull request its wakes back.
func (s *Service) Reset(sessionID string) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var w watch
	ok, err := s.load(watchPrefix+sessionID, &w)
	if err != nil {
		return View{}, err
	}
	if !ok {
		return View{}, ErrNotWatching
	}
	var h history
	if _, err := s.load(w.historyKey(), &h); err != nil {
		return View{}, err
	}
	h.Wakes, h.Noticed = 0, false
	if err := s.save(w.historyKey(), h); err != nil {
		return View{}, err
	}
	return s.view(sessionID)
}
