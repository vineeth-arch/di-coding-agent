package acp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessioncontext"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// SwitchAgent moves an idle ACP thread to another agent with that agent's
// default model and effort. The old agent's process is retired and the next
// turn starts a new native session, which keeps no memory of the earlier
// conversation while the Jaz transcript stays. An agent_switch event records
// the move, so resuming knows a fresh native session is intended.
func (m *Manager) SwitchAgent(ctx context.Context, sessionID, agent string) error {
	return m.switchAgent(ctx, sessionID, SpawnRequest{ACPAgent: agent})
}

func (m *Manager) switchAgent(ctx context.Context, sessionID string, choice SpawnRequest) error {
	return m.switchAgentWithContext(ctx, sessionID, choice, false)
}

func (m *Manager) switchAgentWithContext(ctx context.Context, sessionID string, choice SpawnRequest, preserveContext bool) error {
	return m.switchAgentOptions(ctx, sessionID, choice, switchOptions{preserveContext: preserveContext})
}

type switchOptions struct {
	preserveContext bool
	// revert is a return to an earlier selection after a failed launch: it
	// switches whatever the thread's status and leaves recording the switch
	// to the caller.
	revert bool
	// afterTurn is a switch made as the next turn is admitted, when the agent
	// may still be closing the turn that just ended.
	afterTurn bool
}

func (m *Manager) switchAgentOptions(ctx context.Context, sessionID string, choice SpawnRequest, opts switchOptions) error {
	defer m.resumeLocks.Lock(sessionID)()
	return m.switchAgentLocked(ctx, sessionID, choice, opts)
}

// switchAgentLocked switches with the thread's resume lock held.
func (m *Manager) switchAgentLocked(ctx context.Context, sessionID string, choice SpawnRequest, opts switchOptions) error {
	preserveContext, revert := opts.preserveContext, opts.revert
	session, err := m.store.LoadSession(sessionID)
	if err != nil {
		return err
	}
	if session.Runtime != storage.RuntimeACP || session.RuntimeRef == nil {
		return fmt.Errorf("session %s is not acp-backed", sessionID)
	}
	agent := CanonicalAgentName(choice.ACPAgent)
	choice.ModelProvider = requestedModelProvider(agent, strings.TrimSpace(choice.ModelProvider))
	if !revert && agent == CanonicalAgentName(session.RuntimeRef.Agent) &&
		choice.Model == "" &&
		(choice.ModelProvider == "" || choice.ModelProvider == requestedModelProvider(agent, session.ModelProvider)) &&
		strings.TrimSpace(choice.ReasoningEffort) == "" {
		return nil
	}
	selection, err := m.agentSelection(ctx, session, choice)
	if err != nil {
		return err
	}
	selection.PreserveContext = preserveContext
	selection.Reverted = revert
	choiceStore, ok := m.store.(storage.AgentSwitchStore)
	if !ok {
		return errors.New("agent switching requires transactional thread storage")
	}
	job := m.jobByID(sessionID)
	retired := job != nil && job.retire()
	if job != nil && !retired && !(opts.afterTurn && job.turnEnded()) {
		return errors.New("wait for the agent to become idle before switching")
	}
	event, err := choiceStore.SwitchSessionAgent(sessioncontext.WithWorkspaceID(ctx, session.WorkspaceID), sessionID, selection)
	if err != nil {
		if retired {
			job.mu.Lock()
			job.retired = false
			job.mu.Unlock()
		}
		return err
	}
	m.teardown(sessionID)
	if m.Events != nil && event.Type != "" {
		m.Events.Publish(event)
	}
	m.publishSessionChanged(sessionID)
	m.log.Info("switched agent", "session", sessionID, "agent", selection.Agent)
	return nil
}

func (m *Manager) agentSelection(ctx context.Context, session storage.Session, choice SpawnRequest) (storage.AgentSelection, error) {
	choice.ACPAgent = CanonicalAgentName(choice.ACPAgent)
	choice.CloudCredentialProfileID = ""
	if session.RuntimeRef.CloudCredentialProfileID != "" {
		choice.CloudCredentialProfileID = "acp:" + choice.ACPAgent
	}
	choice.SourceType = session.SourceType
	choice.ArtifactSurface = session.RuntimeRef.ArtifactSurface
	choice.MCPServerPolicy = session.RuntimeRef.MCPServerPolicy
	req, cfg, effort, err := m.spawnConfig(choice)
	if err != nil {
		return storage.AgentSelection{}, err
	}
	if session.Supervised {
		if err := checkSupervised(req.ACPAgent, cfg); err != nil {
			return storage.AgentSelection{}, err
		}
	}
	ctx = sessioncontext.WithWorkspaceID(ctx, session.WorkspaceID)
	if _, err := m.cloudLaunchAuth(ctx, choice.CloudCredentialProfileID, 0); err != nil {
		return storage.AgentSelection{}, err
	}
	return storage.AgentSelection{
		Agent: req.ACPAgent, CredentialProfileID: choice.CloudCredentialProfileID,
		ModelProvider: sessionModelProvider(req.ACPAgent, cfg), Model: strings.TrimSpace(cfg.Model), ReasoningEffort: effort,
	}, nil
}

// SetModel picks the model and reasoning effort an ACP thread runs with and
// stores them on the thread. Before the current agent's first turn the stored
// choice is applied when its native session starts, as a new thread's is.
// After that it goes through the agent's own model and effort options first.
func (m *Manager) SetModel(ctx context.Context, sessionID, model, effort string) error {
	unlock := m.resumeLocks.Lock(sessionID)
	session, cfg, effort, live, err := m.modelChoice(sessionID, model, effort)
	if err == nil && !live {
		err = m.saveModel(session, cfg, effort)
	}
	unlock()
	if err != nil || !live {
		return err
	}
	if err := m.setLiveModel(ctx, sessionID, cfg, effort); err != nil {
		// An agent that cannot start is a real failure; a restart would only
		// hide it until the next turn.
		if !errors.Is(err, errLiveModelRejected) {
			return err
		}
		// The running agent refused the pick live: restart it on the new
		// model, keeping the conversation.
		m.log.Warn("live model change failed, restarting the agent", "session", sessionID, "model", cfg.Model, "error", err)
		return m.switchAgentWithContext(ctx, sessionID, SpawnRequest{
			ACPAgent: session.RuntimeRef.Agent, ModelProvider: requestedModelProvider(session.RuntimeRef.Agent, session.ModelProvider),
			Model: cfg.Model, ReasoningEffort: effort,
		}, true)
	}
	defer m.resumeLocks.Lock(sessionID)()
	if session, err = m.store.LoadSession(sessionID); err != nil {
		return err
	}
	return m.saveModel(session, cfg, effort)
}

// modelChoice validates a pick for a thread's current agent and reports
// whether the agent already has a native session or a process to apply it to.
func (m *Manager) modelChoice(sessionID, model, effort string) (storage.Session, AgentConfig, string, bool, error) {
	session, err := m.store.LoadSession(sessionID)
	if err != nil {
		return storage.Session{}, AgentConfig{}, "", false, err
	}
	if session.Runtime != storage.RuntimeACP || session.RuntimeRef == nil {
		return storage.Session{}, AgentConfig{}, "", false, fmt.Errorf("session %s is not acp-backed", sessionID)
	}
	_, cfg, effort, err := m.spawnConfig(SpawnRequest{ACPAgent: session.RuntimeRef.Agent, Model: model, ModelProvider: requestedModelProvider(session.RuntimeRef.Agent, session.ModelProvider), ReasoningEffort: effort, CloudCredentialProfileID: session.RuntimeRef.CloudCredentialProfileID})
	job, _ := m.job(sessionID)
	return session, cfg, effort, session.RuntimeRef.SessionID != "" || job != nil, err
}

func (m *Manager) saveModel(session storage.Session, cfg AgentConfig, effort string) error {
	session.ModelProvider = sessionModelProvider(CanonicalAgentName(session.RuntimeRef.Agent), cfg)
	session.Model = strings.TrimSpace(cfg.Model)
	session.ReasoningEffort = effort
	if err := m.store.SaveSession(session); err != nil {
		return err
	}
	m.publishSessionChanged(session.ID)
	return nil
}

func (m *Manager) setLiveModel(ctx context.Context, sessionID string, cfg AgentConfig, effort string) error {
	job, err := m.resume(ctx, sessionID)
	if err != nil {
		return err
	}
	if job, err = m.acquireSessionProcess(ctx, job); err != nil {
		return err
	}
	defer job.release()
	policy := agentPolicyForAgent(job.ACPAgent)
	if err := m.setConfigCategory(ctx, job, "model", policy.sessionConfigModel(cfg)); err != nil {
		return fmt.Errorf("%w: %w", errLiveModelRejected, err)
	}
	if policy.effortEncodedInModel(cfg.Model) {
		return nil
	}
	if err := m.setConfigCategory(ctx, job, "thought_level", policy.sessionConfigEffort(effort)); err != nil {
		return fmt.Errorf("%w: %w", errLiveModelRejected, err)
	}
	return nil
}

// errLiveModelRejected marks a running agent refusing a live model or effort
// change, as opposed to the agent failing to start.
var errLiveModelRejected = errors.New("agent rejected the live model change")

// setConfigCategory sets the agent's live option of one category, such as its
// model, which the agent advertises under an id of its own.
func (m *Manager) setConfigCategory(ctx context.Context, job *jobState, category, value string) error {
	if value == "" {
		return nil
	}
	job.mu.RLock()
	i := slices.IndexFunc(job.agentSession.ConfigOptions, func(option sessionevents.AgentConfigOption) bool { return option.Category == category })
	var option sessionevents.AgentConfigOption
	if i >= 0 {
		option = job.agentSession.ConfigOptions[i]
	}
	job.mu.RUnlock()
	if i < 0 {
		return fmt.Errorf("agent %q offers no %s option", CanonicalAgentName(job.ACPAgent), category)
	}
	if category == "model" && !slices.ContainsFunc(option.Options, func(opt sessionevents.AgentConfigValue) bool { return opt.Value == value }) {
		base := contextTagBase(value)
		for _, opt := range option.Options {
			if contextTagBase(opt.Value) == base {
				value = opt.Value
				break
			}
		}
	}
	if option.CurrentValue == value {
		return nil
	}
	return m.setSessionConfig(ctx, job, option.ID, value)
}

// revertFailedModelSwitch returns a thread whose first launch after a user's
// model change failed to the selection it had before, and records why. It
// reports whether it did. Only the latest switch is ever reverted, and the
// revert is itself recorded as a switch that is not, so one change is undone
// at most once.
func (m *Manager) revertFailedModelSwitch(ctx context.Context, sessionID string, cause error) bool {
	session, err := m.store.LoadSession(sessionID)
	if err != nil || session.Runtime != storage.RuntimeACP || session.RuntimeRef == nil || session.RuntimeRef.SessionID != "" {
		return false
	}
	events, err := m.store.LoadSessionOverviewEvents(sessionID)
	if err != nil {
		return false
	}
	var latest *sessionevents.Event
	for i := range events {
		if events[i].Type == sessionevents.TypeAgentSwitch {
			latest = &events[i]
		}
	}
	if latest == nil || latest.ACP == nil || latest.ACP.Origin != originUserModelChange ||
		latest.ACP.Previous == nil || latest.ACP.Previous.Agent == "" {
		return false
	}
	previous := latest.ACP.Previous
	failed := cmp.Or(session.Model, session.RuntimeRef.Agent)
	restored := cmp.Or(previous.Model, previous.Agent)
	// The thread's lock is held by the launch that failed.
	err = m.switchAgentLocked(ctx, sessionID, SpawnRequest{
		ACPAgent: previous.Agent, ModelProvider: requestedModelProvider(previous.Agent, previous.ModelProvider),
		Model: previous.Model, ReasoningEffort: previous.ReasoningEffort,
	}, switchOptions{preserveContext: true, revert: true})
	if err != nil {
		m.log.Warn("could not revert failed model switch", "session", sessionID, "error", err)
		return false
	}
	notice := sessionevents.Event{
		SessionID: sessionID, Type: sessionevents.TypeAgentSwitch, At: time.Now().UTC(),
		Content: fmt.Sprintf("Couldn't start %s: %s. Continued on %s.", failed, shortLaunchError(cause), restored),
		ACP:     &sessionevents.ACPEvent{ID: sessionID, Origin: originModelSwitchReverted, Agent: previous.Agent, Model: previous.Model},
	}
	if err := m.recordAndPublishEventsDirect(sessionID, []sessionevents.Event{notice}); err != nil {
		m.log.Warn("record reverted model switch", "session", sessionID, "error", err)
	}
	m.log.Warn("reverted failed model switch", "session", sessionID, "from", failed, "to", restored, "error", cause)
	return true
}

func shortLaunchError(err error) string {
	text, _, _ := strings.Cut(strings.TrimSpace(err.Error()), "\n")
	if runes := []rune(text); len(runes) > 160 {
		text = string(runes[:160]) + "..."
	}
	return strings.TrimRight(text, ".")
}
