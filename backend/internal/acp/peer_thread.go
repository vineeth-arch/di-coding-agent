package acp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

func (m *Manager) LiveThreadState(id string) string {
	if job := m.jobByID(id); job != nil {
		job.mu.RLock()
		defer job.mu.RUnlock()
		return job.State
	}
	return StateNotRunning
}

func (m *Manager) PrepareThreadPark(id string) func() {
	job := m.jobByID(id)
	if job == nil {
		return nil
	}
	turn := job.turnDone()
	if turn == nil {
		return nil
	}
	return func() {
		go func() {
			ctx, finish, err := m.beginLaunch(context.Background())
			if err != nil {
				return
			}
			defer finish()
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			_, _ = m.cancel(ctx, id, "park", cancelTarget{done: turn})
		}()
	}
}

func (m *Manager) UnloadThread(ctx context.Context, id string) error {
	defer m.resumeLocks.Lock(id)()
	if _, err := m.Cancel(ctx, id); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	m.teardown(id)
	m.publishSessionChanged(id)
	return nil
}

func (m *Manager) SetIdleThreadModel(ctx context.Context, id string, choice SpawnRequest) error {
	session, err := m.store.LoadSession(id)
	if err != nil {
		return err
	}
	if session.RuntimeRef == nil {
		return errors.New("agent thread is unavailable")
	}
	if session.Turn != nil {
		return errors.New("wait for the active turn before changing models")
	}
	choice.ACPAgent = CanonicalAgentName(choice.ACPAgent)
	current := CanonicalAgentName(session.RuntimeRef.Agent)
	if choice.ACPAgent == "" {
		choice.ACPAgent = current
	}
	choice.Model = strings.TrimSpace(choice.Model)
	choice.ModelProvider = requestedModelProvider(choice.ACPAgent, strings.TrimSpace(choice.ModelProvider))
	choice.ReasoningEffort = strings.TrimSpace(choice.ReasoningEffort)
	if choice.ACPAgent != current || (choice.ModelProvider != "" && choice.ModelProvider != session.ModelProvider) || agentPolicyForAgent(current).modelMetaKey != "" {
		if choice.ACPAgent == current && choice.ModelProvider == "" {
			choice.ModelProvider = requestedModelProvider(current, session.ModelProvider)
		}
		return m.switchAgent(ctx, id, choice)
	}
	return m.SetModel(ctx, id, choice.Model, choice.ReasoningEffort)
}

func (m *Manager) SetThreadModel(ctx context.Context, id string, choice SpawnRequest) error {
	session, err := m.store.LoadSession(id)
	if err != nil {
		return err
	}
	if session.RuntimeRef == nil || session.Runtime != storage.RuntimeACP {
		return errors.New("agent thread is unavailable")
	}
	selection, err := m.ResolveNextThreadModel(ctx, session, choice)
	if err != nil {
		return err
	}
	if choice.HandoverOnly && selection.Agent == CanonicalAgentName(session.RuntimeRef.Agent) {
		return errors.New("handover only requires choosing a different agent")
	}
	selection.PreserveContext = true
	selection.HandoverOnly = choice.HandoverOnly
	stager, _ := m.store.(storage.ThreadModelStager)
	if session.Turn != nil || session.Status != storage.StatusIdle && session.Status != storage.StatusError {
		if stager == nil {
			return errors.New("model changes during a turn require transactional thread storage")
		}
		if sameSelection(session, selection) {
			return stager.ClearPendingThreadModel(ctx, id)
		}
		return stager.StageThreadModel(ctx, id, selection)
	}
	resolved := SpawnRequest{
		HandoverOnly:    selection.HandoverOnly,
		ACPAgent:        selection.Agent,
		ModelProvider:   requestedModelProvider(selection.Agent, selection.ModelProvider),
		Model:           selection.Model,
		ReasoningEffort: selection.ReasoningEffort,
	}
	policy := agentPolicyForAgent(selection.Agent)
	if selection.Agent != CanonicalAgentName(session.RuntimeRef.Agent) ||
		selection.ModelProvider != session.ModelProvider ||
		policy.modelMetaKey != "" ||
		(policy.providerInLaunch && !agentOwnsModelMetadata(selection.Agent, resolved.ModelProvider) && selection.Model != session.Model) {
		err = m.switchAgentWithContext(ctx, id, resolved, true)
	} else {
		err = m.SetIdleThreadModel(ctx, id, resolved)
	}
	if err == nil && session.PendingAgent != nil && stager != nil {
		err = stager.ClearPendingThreadModel(ctx, id)
	}
	return err
}

// sameSelection reports whether selection is what the thread already runs
// with, so picking it cancels a pending change.
func sameSelection(session storage.Session, selection storage.AgentSelection) bool {
	return selection.Agent == CanonicalAgentName(session.RuntimeRef.Agent) &&
		selection.ModelProvider == session.ModelProvider &&
		selection.Model == session.Model &&
		selection.ReasoningEffort == session.ReasoningEffort &&
		selection.CredentialProfileID == session.RuntimeRef.CloudCredentialProfileID
}

// CommitPendingThreadModel applies the selection picked while a turn ran, as
// the next turn is about to start, and clears it once applied. A selection that
// cannot be applied stays pending and its error is returned, so the turn does
// not start on a half-switched agent.
func (m *Manager) CommitPendingThreadModel(ctx context.Context, id string) error {
	session, err := m.store.LoadSession(id)
	if err != nil {
		return err
	}
	pending := session.PendingAgent
	if pending == nil {
		return nil
	}
	stager, ok := m.store.(storage.ThreadModelStager)
	if !ok {
		return errors.New("model changes during a turn require transactional thread storage")
	}
	if session.RuntimeRef == nil || session.Runtime != storage.RuntimeACP {
		return stager.ClearPendingThreadModel(ctx, id)
	}
	if sameSelection(session, *pending) {
		return stager.ClearPendingThreadModel(ctx, id)
	}
	choice := SpawnRequest{
		HandoverOnly: pending.HandoverOnly, ACPAgent: pending.Agent, ModelProvider: requestedModelProvider(pending.Agent, pending.ModelProvider),
		Model: pending.Model, ReasoningEffort: pending.ReasoningEffort,
	}
	if err := m.switchAgentOptions(ctx, id, choice, switchOptions{preserveContext: true, afterTurn: true}); err != nil {
		// A pick that cannot apply (say its local server stopped since) must
		// not jam the queue: drop it, say so, and run on the current model.
		if pending.HandoverOnly {
			return err
		}
		if clearErr := stager.ClearPendingThreadModel(ctx, id); clearErr != nil {
			return errors.Join(err, clearErr)
		}
		notice := sessionevents.Event{
			SessionID: id, Type: sessionevents.TypeAgentSwitch, At: time.Now().UTC(),
			Content: fmt.Sprintf("Couldn't switch to %s: %s. Continued on %s.",
				cmp.Or(pending.Model, pending.Agent), shortLaunchError(err), cmp.Or(session.Model, session.RuntimeRef.Agent)),
			ACP: &sessionevents.ACPEvent{ID: id, Origin: originModelSwitchReverted, Agent: session.RuntimeRef.Agent, Model: session.Model},
		}
		if recordErr := m.recordAndPublishEventsDirect(id, []sessionevents.Event{notice}); recordErr != nil {
			m.log.Warn("record dropped model switch", "session", id, "error", recordErr)
		}
		m.log.Warn("dropped pending model switch", "session", id, "model", pending.Model, "error", err)
		m.publishSessionChanged(id)
		return nil
	}
	// The switch clears the column in its own transaction; this covers a
	// no-op switch.
	return stager.ClearPendingThreadModel(ctx, id)
}

func (m *Manager) ResolveNextThreadModel(ctx context.Context, session storage.Session, choice SpawnRequest) (storage.AgentSelection, error) {
	current := CanonicalAgentName(session.RuntimeRef.Agent)
	choice.ACPAgent = CanonicalAgentName(choice.ACPAgent)
	if choice.ACPAgent == "" {
		choice.ACPAgent = current
	}
	choice.ModelProvider = requestedModelProvider(choice.ACPAgent, strings.TrimSpace(choice.ModelProvider))
	if choice.ACPAgent == current && choice.ModelProvider == "" {
		choice.ModelProvider = requestedModelProvider(current, session.ModelProvider)
	}
	return m.agentSelection(ctx, session, choice)
}
