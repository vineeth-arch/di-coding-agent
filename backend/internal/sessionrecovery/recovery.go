package sessionrecovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/safego"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/sessionlock"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type Runtime interface {
	ResumeInterruptedTurn(context.Context, string) error
	// FailInterruptedTurn ends a chat's interrupted turn that cannot resume
	// as a turn that failed while it ran ends.
	FailInterruptedTurn(ctx context.Context, id string, cause error) error
}

// retryDelays are the waits before each further try at the chats whose resume
// failed, as when an agent's process dies on its way up. A chat that fails its
// last try ends its turn as failed, so no later startup tries it again; one
// whose failure cannot be recorded stays interrupted for the next startup.
var retryDelays = []time.Duration{5 * time.Second, 15 * time.Second}

// resumeTimeout bounds one try.
var resumeTimeout = 2 * time.Minute

// A resume is counted before it is made, so one that takes the process down is
// counted too. A turn that ends and a clean stop clear the count, which leaves
// only starts that died with the turn still open.
const (
	attemptsNamespace = "session_recovery"
	maxAttempts       = 3
)

var errCrashLoop = fmt.Errorf("the app stopped %d times while resuming this turn, so it was not resumed again. Send a message to retry it", maxAttempts)

type Store interface {
	storage.SessionStore
	storage.SettingsStorage
}

// Forget clears the resume count of a chat whose turn ended.
func Forget(store storage.SettingsStorage, id string) error {
	err := store.DeleteSetting(attemptsNamespace, id)
	if errors.Is(err, storage.ErrSettingNotFound) {
		return nil
	}
	return err
}

// ForgetAll clears every resume count, on a clean stop.
func ForgetAll(store storage.SettingsStorage) error {
	return forgetExcept(store, nil)
}

func forgetExcept(store storage.SettingsStorage, keep []string) error {
	settings, err := store.ListSettings(attemptsNamespace)
	if err != nil {
		return err
	}
	for _, setting := range settings {
		if !slices.Contains(keep, setting.Key) {
			if err := Forget(store, setting.Key); err != nil {
				return err
			}
		}
	}
	return nil
}

func countAttempt(store storage.SettingsStorage, id string) error {
	attempts := 0
	setting, err := store.LoadSetting(attemptsNamespace, id)
	switch {
	case err == nil:
		if err := json.Unmarshal(setting.Value, &attempts); err != nil {
			return err
		}
	case !errors.Is(err, storage.ErrSettingNotFound):
		return err
	}
	if attempts >= maxAttempts {
		// The turn ends here, so the chat's next one starts its own count.
		return errors.Join(errCrashLoop, Forget(store, id))
	}
	_, err = store.SaveSetting(attemptsNamespace, id, json.RawMessage(strconv.Itoa(attempts+1)))
	return err
}

func Resume(ctx context.Context, store Store, runtime Runtime, locks *sessionlock.Locks, events *sessionevents.Bus, logger *log.Logger) error {
	// No agent of the last process outlives it, so none of their background
	// tasks still runs.
	if err := store.ClearBackgroundWork(); err != nil {
		return err
	}
	sessions, err := store.ListSessions(storage.SessionFilter{Runtime: storage.RuntimeACP, IncludeChildren: true, IncludeSourced: true})
	if err != nil {
		return err
	}
	var pending []string
	for _, candidate := range sessions {
		if candidate.Status == storage.StatusInterrupted && resumable(candidate.SourceType) {
			pending = append(pending, candidate.ID)
		}
	}
	if err := forgetExcept(store, pending); err != nil {
		return err
	}
	for attempt := 0; len(pending) > 0; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(retryDelays[attempt-1]):
			}
		}
		var failed []string
		for _, id := range pending {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			unlock := locks.Lock(id)
			retry, err := resume(ctx, store, runtime, logger, id, attempt == 0, attempt == len(retryDelays))
			unlock()
			switch {
			case retry:
				logger.Warn("resume interrupted chat failed; trying again", "session", id, "error", err)
				failed = append(failed, id)
			case err != nil:
				logger.Error("resume interrupted chat", "session", id, "error", err)
				if ctx.Err() != nil {
					break
				}
				if err := runtime.FailInterruptedTurn(ctx, id, fmt.Errorf("Could not resume chat after restart: %w", err)); err != nil {
					logger.Error("end a chat that cannot resume", "session", id, "error", err)
				}
			}
			events.Publish(sessionevents.Event{SessionID: id, Type: sessionevents.TypeSession})
		}
		pending = failed
	}
	return ctx.Err()
}

// resume tries to resume one chat's interrupted turn and reports whether its
// failure is worth another try. A try that used its whole time is not.
func resume(ctx context.Context, store Store, runtime Runtime, logger *log.Logger, id string, first, last bool) (bool, error) {
	session, err := store.LoadSession(id)
	if err != nil {
		return false, err
	}
	if err := store.CheckTaskAdmission(session.ID); err != nil {
		if errors.Is(err, storage.ErrTaskStopped) {
			return false, nil
		}
		return false, err
	}
	if session.Status != storage.StatusInterrupted || session.Archived || ctx.Err() != nil {
		return false, ctx.Err()
	}
	// The retries of one start count once.
	if first {
		if err := countAttempt(store, id); err != nil {
			return false, err
		}
	}
	startCtx, cancel := context.WithTimeout(ctx, resumeTimeout)
	defer cancel()
	panicked := false
	safego.Run(logger, "resume chat "+session.ID, func() { err = runtime.ResumeInterruptedTurn(startCtx, session.ID) },
		func(cause error) { err, panicked = cause, true })
	if panicked {
		return false, err
	}
	return err != nil && !errors.Is(err, storage.ErrPromptUnconfirmed) && !last && startCtx.Err() == nil, err
}

// resumable reports whether chats with this source resume after a restart:
// the user's own chats, the threads bots work in and routine runs.
func resumable(sourceType string) bool {
	switch sourceType {
	case "", storage.SourceBot, storage.SourceBotWorker, storage.SourceBotMember, storage.SourceLoopRun, storage.SourceSwarmWorker:
		return true
	}
	return false
}
