package acp

import (
	"context"
	"errors"

	"github.com/gluonfield/jaz/backend/internal/goal"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// ErrStopped ends a turn the user stopped before its agent had it.
var ErrStopped = errors.New("stopped before the agent started")

// Stoppable lets Stop end what is about to run a turn of thread id, until the
// caller is done. claimTurn is where the turn itself takes over.
func (m *Manager) Stoppable(ctx context.Context, id string) (context.Context, func()) {
	ctx, cancel := context.WithCancelCause(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.starting == nil {
		m.starting = make(map[*context.CancelCauseFunc]string)
	}
	m.starting[&cancel] = id
	return ctx, func() {
		m.mu.Lock()
		delete(m.starting, &cancel)
		m.mu.Unlock()
		cancel(nil)
	}
}

// stopStarting stops the thread's turn that no agent has yet, if there is one.
// Its goal goes first, or the ended turn would be followed by the goal's next.
func (m *Manager) stopStarting(session storage.Session) (bool, error) {
	m.mu.RLock()
	var starts []context.CancelCauseFunc
	for cancel, id := range m.starting {
		if id == session.ID {
			starts = append(starts, *cancel)
		}
	}
	m.mu.RUnlock()
	if len(starts) == 0 {
		return false, nil
	}
	if err := m.cancelQuestions(session.ID, "user_stop"); err != nil {
		return false, err
	}
	if goal.Active(session.Goal) {
		if err := m.clearGoal(session.ID, nil); err != nil {
			return false, err
		}
	}
	for _, cancel := range starts {
		cancel(ErrStopped)
	}
	return true, nil
}

// StoppedErr is err, or ErrStopped when a stop is what ended ctx.
func StoppedErr(ctx context.Context, err error) error {
	if err != nil && errors.Is(context.Cause(ctx), ErrStopped) {
		return ErrStopped
	}
	return err
}

func (m *Manager) beginLaunch(ctx context.Context) (context.Context, func(), error) {
	release, err := m.admit()
	if err != nil {
		return nil, nil, err
	}
	m.launches.Add(1)
	release()
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(m.launchCtx, cancel)
	return ctx, func() {
		stop()
		cancel()
		m.launches.Done()
	}, nil
}

// ErrClosed refuses new work while Jaz shuts down.
var ErrClosed = errors.New("jaz is restarting; try again once it is back")

// admit holds Close off until the caller releases, or refuses once Close has
// begun: Close stops whatever it finds in place, and nothing new comes after.
func (m *Manager) admit() (func(), error) {
	m.admission.RLock()
	if m.closed {
		m.admission.RUnlock()
		return nil, ErrClosed
	}
	return m.admission.RUnlock, nil
}

func (m *Manager) isClosed() bool {
	m.admission.RLock()
	defer m.admission.RUnlock()
	return m.closed
}

// register makes a started agent's job live unless Jaz shuts down, so Close
// stops every process it did not refuse.
func (m *Manager) register(job *jobState, process *agentProcess) error {
	release, err := m.admit()
	if err != nil {
		return err
	}
	defer release()
	m.addJob(job, process)
	return nil
}
