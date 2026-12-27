package failover

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gluonfield/jaz/backend/internal/redact"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gluonfield/jaz/backend/internal/gitinfo"
	"github.com/gluonfield/jaz/backend/internal/providershub"
	"github.com/gluonfield/jaz/backend/internal/quota"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	settingsNamespace = "dicoding"
	policyKey         = "failover_policy"
	checkpointPrefix  = "checkpoint_"
)

type AgentRuntime interface {
	PauseAndQuiesce(ctx context.Context, sessionID string) error
	// AgentFor maps a provider to the agent that runs it, if one can.
	AgentFor(providerID string) (string, bool)
	SwitchAgent(ctx context.Context, sessionID string, choice ModelChoice) error
}

type ProviderDirectory interface {
	List(ctx context.Context) ([]providershub.ProviderView, error)
}

type QuotaReader interface {
	Snapshot(ctx context.Context, force bool) quota.DashboardSnapshot
}

type Service struct {
	store     storage.SettingsStorage
	providers ProviderDirectory
	quota     QuotaReader
	runtime   AgentRuntime
	now       func() time.Time
	// locks serialises every read-modify-write of one session's checkpoint.
	locks sync.Map // sessionID -> *sync.Mutex
	// limited remembers when a provider last hit a limit; limits belong to the
	// account, so every session shares them.
	limited sync.Map // provider -> time.Time
	// waitMu serialises every change of a limit wait.
	waitMu sync.Mutex
}

const limitCooldown = 10 * time.Minute

var errProviderList = errors.New("list providers")

const maxHandoffHistory = 50

func (s *Service) sessionLock(sessionID string) *sync.Mutex {
	m, _ := s.locks.LoadOrStore(strings.TrimSpace(sessionID), &sync.Mutex{})
	return m.(*sync.Mutex)
}

// UpdateCheckpoint loads (or starts) a session's checkpoint, applies fn and
// saves it, holding the session lock so concurrent writers cannot lose data.
func (s *Service) UpdateCheckpoint(sessionID string, fn func(*TaskCheckpoint)) (TaskCheckpoint, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return TaskCheckpoint{}, fmt.Errorf("session_id is required")
	}
	mu := s.sessionLock(sessionID)
	mu.Lock()
	defer mu.Unlock()
	cp, err := s.LoadCheckpoint(sessionID)
	if errors.Is(err, storage.ErrSettingNotFound) {
		cp = TaskCheckpoint{SessionID: sessionID}
	} else if err != nil {
		return TaskCheckpoint{}, fmt.Errorf("read checkpoint: %w", err)
	}
	fn(&cp)
	cp.SessionID = sessionID
	return s.saveCheckpoint(cp)
}

// handoffsSinceSuccess counts handoffs after the last successful turn; the
// per-run cap applies to these only, while the full history is kept.
func handoffsSinceSuccess(cp TaskCheckpoint) int {
	n := 0
	for _, rec := range cp.HandoffHistory {
		if rec.Timestamp.After(cp.LastSucceededAt) {
			n++
		}
	}
	return n
}

func NewService(store storage.SettingsStorage, providers ProviderDirectory, quotaReader QuotaReader, runtime AgentRuntime) *Service {
	return &Service{
		store:     store,
		providers: providers,
		quota:     quotaReader,
		runtime:   runtime,
		now:       time.Now,
	}
}

func (s *Service) Policy() RoutingPolicy {
	policy := DefaultPolicy()
	if s.store == nil {
		return policy
	}
	setting, err := s.store.LoadSetting(settingsNamespace, policyKey)
	if errors.Is(err, storage.ErrSettingNotFound) {
		return policy
	}
	if err == nil {
		err = json.Unmarshal(setting.Value, &policy)
	}
	if err != nil {
		// An unreadable policy may hold the user's stop; assume it does.
		policy = DefaultPolicy()
		policy.Stopped = true
		return policy
	}
	if policy.MaxHandoffsPerRun <= 0 {
		policy.MaxHandoffsPerRun = 3
	}
	if policy.Allowlist.MaxMessages <= 0 {
		policy.Allowlist.MaxMessages = 20
	}
	return policy
}

func (s *Service) SavePolicy(policy RoutingPolicy) (RoutingPolicy, error) {
	if policy.MaxHandoffsPerRun <= 0 {
		policy.MaxHandoffsPerRun = 3
	}
	if policy.Allowlist.MaxMessages <= 0 {
		policy.Allowlist.MaxMessages = 20
	}
	if s.store != nil {
		raw, err := json.Marshal(policy)
		if err != nil {
			return RoutingPolicy{}, err
		}
		if _, err := s.store.SaveSetting(settingsNamespace, policyKey, raw); err != nil {
			return RoutingPolicy{}, err
		}
	}
	return policy, nil
}

// SaveCheckpoint replaces a session's checkpoint under the session lock.
func (s *Service) SaveCheckpoint(cp TaskCheckpoint) (TaskCheckpoint, error) {
	if strings.TrimSpace(cp.SessionID) == "" {
		return TaskCheckpoint{}, fmt.Errorf("session_id is required")
	}
	mu := s.sessionLock(cp.SessionID)
	mu.Lock()
	defer mu.Unlock()
	return s.saveCheckpoint(cp)
}

// saveCheckpoint writes cp; callers hold the session lock.
func (s *Service) saveCheckpoint(cp TaskCheckpoint) (TaskCheckpoint, error) {
	if strings.TrimSpace(cp.SessionID) == "" {
		return TaskCheckpoint{}, fmt.Errorf("session_id is required")
	}
	if len(cp.HandoffHistory) > maxHandoffHistory {
		cp.HandoffHistory = cp.HandoffHistory[len(cp.HandoffHistory)-maxHandoffHistory:]
	}
	now := s.now().UTC()
	if cp.CheckpointID == "" {
		cp.CheckpointID = fmt.Sprintf("chk_%d", now.UnixNano())
	}
	if cp.CreatedAt.IsZero() {
		cp.CreatedAt = now
	}
	cp.LastSafeCheckpoint = cp.CheckpointID
	cp.Controls = PortableControls{
		SourceAuthority:     "invalidated",
		TargetAuthorization: "re_evaluate",
		Attachments:         "not_transferred",
	}
	if s.store != nil {
		raw, err := json.Marshal(cp)
		if err != nil {
			return TaskCheckpoint{}, err
		}
		if _, err := s.store.SaveSetting(settingsNamespace, checkpointPrefix+cp.SessionID, raw); err != nil {
			return TaskCheckpoint{}, err
		}
	}
	return cp, nil
}

// ResetHandoffs marks a successful turn so the per-run cap counts only
// handoffs after it. History is kept for the recovery view. It never waits:
// if a handoff holds the session, that handoff is not a success to record.
func (s *Service) ResetHandoffs(sessionID string) {
	mu := s.sessionLock(sessionID)
	if !mu.TryLock() {
		return
	}
	defer mu.Unlock()
	cp, err := s.LoadCheckpoint(sessionID)
	if err != nil || handoffsSinceSuccess(cp) == 0 {
		return
	}
	cp.LastSucceededAt = s.now().UTC()
	_, _ = s.saveCheckpoint(cp)
}

func (s *Service) LoadCheckpoint(sessionID string) (TaskCheckpoint, error) {
	if s.store == nil {
		return TaskCheckpoint{}, storage.ErrSettingNotFound
	}
	setting, err := s.store.LoadSetting(settingsNamespace, checkpointPrefix+strings.TrimSpace(sessionID))
	if err != nil {
		return TaskCheckpoint{}, err
	}
	var cp TaskCheckpoint
	if err := json.Unmarshal(setting.Value, &cp); err != nil {
		return TaskCheckpoint{}, err
	}
	return cp, nil
}

func (s *Service) ForkCheckpoint(sourceSessionID, newSessionID string) (TaskCheckpoint, error) {
	cp, err := s.LoadCheckpoint(sourceSessionID)
	if err != nil {
		return TaskCheckpoint{}, err
	}
	cp.SessionID = strings.TrimSpace(newSessionID)
	cp.CheckpointID = ""
	cp.CreatedAt = s.now().UTC()
	return s.SaveCheckpoint(cp)
}

func (s *Service) ExportHandoffMarkdown(cp TaskCheckpoint) string {
	var b strings.Builder
	b.WriteString("# Design Insaeit Agent Handoff Packet\n\n")
	fmt.Fprintf(&b, "- **Session**: `%s`\n", cp.SessionID)
	fmt.Fprintf(&b, "- **Checkpoint**: `%s`\n", cp.CheckpointID)
	fmt.Fprintf(&b, "- **Provider / Model**: `%s` (`%s`)\n", cp.CurrentProvider, cp.CurrentModel)
	if cp.GitBranch != "" {
		fmt.Fprintf(&b, "- **Branch**: `%s` (uncommitted=%v)\n", cp.GitBranch, cp.UncommittedChanges)
	}
	b.WriteString("\n## Objective\n" + redactSecrets(cp.OriginalObjective) + "\n")
	if len(cp.Constraints) > 0 {
		b.WriteString("\n## Constraints\n")
		for _, c := range cp.Constraints {
			b.WriteString("- " + redactSecrets(c) + "\n")
		}
	}
	if len(cp.CompletedTasks) > 0 {
		b.WriteString("\n## Completed Tasks\n")
		for _, t := range cp.CompletedTasks {
			b.WriteString("- [x] " + redactSecrets(t) + "\n")
		}
	}
	if len(cp.OpenTasks) > 0 {
		b.WriteString("\n## Open Tasks\n")
		for _, t := range cp.OpenTasks {
			b.WriteString("- [ ] " + redactSecrets(t) + "\n")
		}
	}
	if len(cp.FilesChanged) > 0 {
		b.WriteString("\n## Files Changed\n")
		for _, f := range cp.FilesChanged {
			b.WriteString("- `" + f + "`\n")
		}
	}
	if cp.NextAction != "" {
		b.WriteString("\n## Exact Next Action\n" + redactSecrets(cp.NextAction) + "\n")
	}
	return b.String()
}

// ExecuteHandoff implements the 13-step safe cross-provider continuity protocol.
func (s *Service) ExecuteHandoff(ctx context.Context, req HandoffRequest) (HandoffResult, error) {
	policy := s.Policy()
	classification := ClassifyFailure(req.TriggerError, req.TriggerStatus, req.AIRCategory)

	if policy.Stopped && !req.ManualOverride {
		return HandoffResult{Classification: classification, Checkpoint: req.Checkpoint}, errors.New("automatic routing is stopped by user override")
	}

	cp := req.Checkpoint
	if strings.TrimSpace(cp.SessionID) == "" {
		cp.SessionID = req.SessionID
	}
	if cp.SessionID != "" {
		mu := s.sessionLock(cp.SessionID)
		mu.Lock()
		defer mu.Unlock()
		// The caller built cp from an earlier read; the stored copy owns the
		// history, the success marker and reconciled tool operations.
		stored, err := s.LoadCheckpoint(cp.SessionID)
		switch {
		case err == nil:
			cp.HandoffHistory = stored.HandoffHistory
			cp.LastSucceededAt = stored.LastSucceededAt
			cp.PendingToolOps = MergeOperations(cp.PendingToolOps, stored.PendingToolOps)
		case !errors.Is(err, storage.ErrSettingNotFound):
			return HandoffResult{Classification: classification}, fmt.Errorf("read checkpoint: %w", err)
		}
	}
	steps := make([]string, 0, 13)
	switch classification.Category {
	case FailureQuotaExhausted, FailureRateLimited:
		s.limited.Store(strings.ToLower(cp.CurrentProvider), s.now())
	}

	// 1-2. Pause active agent & ensure file writes have quiesced.
	if s.runtime != nil && cp.SessionID != "" && !req.TurnEnded {
		if err := s.runtime.PauseAndQuiesce(ctx, cp.SessionID); err != nil {
			return HandoffResult{Classification: classification, Checkpoint: cp}, err
		}
	}
	steps = append(steps, "1_pause_agent", "2_quiesce_file_writes")

	if reader, ok := s.store.(storage.MessageRecordReader); ok && cp.SessionID != "" {
		messages, err := reader.LoadMessageRecords(cp.SessionID)
		if err != nil {
			return HandoffResult{}, fmt.Errorf("read tool operations before handoff: %w", err)
		}
		req.ActiveToolOps = MergeOperations(TranscriptOperations(messages), req.ActiveToolOps)
	}
	// 3. Record active and pending tool operations; pause uncertain consequential actions.
	cp.PendingToolOps = MergeOperations(req.ActiveToolOps, cp.PendingToolOps)
	if reason := ReconcileReason(cp); reason != "" {
		saved, err := s.saveCheckpoint(cp)
		if err != nil {
			return HandoffResult{}, err
		}
		return HandoffResult{PausedForReconcile: true, ReconcileReason: reason, Classification: classification, Checkpoint: saved}, nil
	}
	steps = append(steps, "3_record_tool_ops")

	// 4-5. Capture repository state, verify workspace identity, & save safe checkpoint.
	if req.ProjectDir != "" {
		if prev := cp.Workspace; prev != nil && prev.ProjectDir != "" && filepath.Clean(prev.ProjectDir) != filepath.Clean(req.ProjectDir) && !req.ManualOverride {
			cp.Workspace.Decision = "review"
			cp.Workspace.Reason = "workspace_diverged"
			saved, _ := s.saveCheckpoint(cp)
			return HandoffResult{
				OK:                 false,
				PausedForReconcile: true,
				ReconcileReason:    fmt.Sprintf("Workspace path diverged (%s -> %s); review before automatic handoff.", prev.ProjectDir, req.ProjectDir),
				Classification:     classification,
				Checkpoint:         saved,
			}, nil
		}
		captureGitState(ctx, req.ProjectDir, &cp)
	}
	cp, err := s.saveCheckpoint(cp)
	if err != nil {
		return HandoffResult{Classification: classification, Checkpoint: cp}, err
	}
	steps = append(steps, "4_save_checkpoint", "5_record_repo_state")

	// Auth and network errors never trigger blind quota failover unless the user explicitly requested a manual switch.
	if (classification.Category == FailureAuthError || classification.Category == FailureNetworkFailure) && !req.ManualOverride {
		return HandoffResult{
			OK:             false,
			Classification: classification,
			Checkpoint:     cp,
		}, nil
	}

	// Infinite loop prevention.
	if !req.ManualOverride && handoffsSinceSuccess(cp) >= policy.MaxHandoffsPerRun {
		return HandoffResult{
			OK:                 false,
			Classification:     classification,
			Checkpoint:         cp,
			AllExhaustedAdvice: "Maximum automatic handoffs reached for this run; review manually or switch to a local model.",
		}, nil
	}

	// 6-7. Select eligible target provider and verify tool & permission compatibility.
	target, targetModel, err := s.selectTarget(ctx, policy, req, cp)
	if errors.Is(err, errProviderList) {
		return HandoffResult{Classification: classification, Checkpoint: cp}, err
	}
	if err != nil {
		return HandoffResult{
			OK:                 false,
			Classification:     classification,
			Checkpoint:         cp,
			AllExhaustedAdvice: "No eligible cloud subscription has remaining allowance. Enable an installed local model (Ollama/OpenCode/LM Studio) or wait for quota reset.",
		}, nil
	}
	steps = append(steps, "6_select_provider", "7_verify_tool_and_permission_compat")

	if policy.Mode == ModeSuggestFallback && !req.ManualOverride {
		return HandoffResult{
			OK:               true,
			SuggestedOnly:    true,
			Classification:   classification,
			SelectedProvider: target,
			SelectedModel:    targetModel,
			Checkpoint:       cp,
		}, nil
	}

	// 8. Build bounded continuation context honoring explicit allowlist (zero secret leakage).
	prompt := buildBoundedPrompt(cp, policy.Allowlist)
	steps = append(steps, "8_build_bounded_context")

	// 9. Start or resume native session on target provider.
	if s.runtime != nil && cp.SessionID != "" {
		modelProvider := req.TargetModelProvider
		if agent, ok := s.runtime.AgentFor(target); ok && modelProvider == "" && agent != target {
			// The target is a model provider that another agent runs.
			modelProvider = target
		}
		choice := ModelChoice{Agent: target, Model: targetModel, ModelProvider: modelProvider, ReasoningEffort: req.TargetEffort, StrictModel: req.ManualOverride}
		if err := s.runtime.SwitchAgent(ctx, cp.SessionID, choice); err != nil {
			return HandoffResult{Classification: classification, Checkpoint: cp}, err
		}
	}
	steps = append(steps, "9_switch_native_session")

	// 10. Verify existing workspace modifications remain intact.
	if req.ProjectDir != "" {
		captureGitState(ctx, req.ProjectDir, &cp)
	}
	steps = append(steps, "10_verify_modifications", "11_queue_next_action")

	// 12-13. Record transfer details & persist final checkpoint.
	if cp.CurrentProvider != "" && cp.CurrentProvider != target {
		cp.PreviousProviders = append(cp.PreviousProviders, cp.CurrentProvider)
	}
	rec := HandoffRecord{
		Timestamp:     s.now().UTC(),
		FromProvider:  cp.CurrentProvider,
		FromModel:     cp.CurrentModel,
		ToProvider:    target,
		ToModel:       targetModel,
		Reason:        classification.Category,
		CheckpointID:  cp.CheckpointID,
		StepsExecuted: append(steps, "12_record_transfer", "13_notify_user"),
	}
	cp.CurrentProvider = target
	if targetModel != "" {
		cp.CurrentModel = targetModel
	}
	cp.HandoffHistory = append(cp.HandoffHistory, rec)
	cp, err = s.saveCheckpoint(cp)
	if err != nil {
		return HandoffResult{Classification: classification, Checkpoint: cp}, err
	}

	return HandoffResult{
		OK:                   true,
		Classification:       classification,
		SelectedProvider:     target,
		SelectedModel:        targetModel,
		Checkpoint:           cp,
		BoundedContextPrompt: prompt,
		Record:               &rec,
	}, nil
}

func (s *Service) selectTarget(ctx context.Context, policy RoutingPolicy, req HandoffRequest, cp TaskCheckpoint) (string, string, error) {
	if strings.TrimSpace(req.TargetProvider) != "" {
		return strings.ToLower(strings.TrimSpace(req.TargetProvider)), req.TargetModel, nil
	}
	if policy.Mode == ModeManual && !req.ManualOverride {
		return "", "", fmt.Errorf("manual mode requires explicit target_provider")
	}

	var views []providershub.ProviderView
	if s.providers != nil {
		var err error
		if views, err = s.providers.List(ctx); err != nil {
			return "", "", fmt.Errorf("%w: %w", errProviderList, err)
		}
	}
	quotas, stale := map[string]float64{}, map[string]bool{}
	if s.quota != nil {
		snap := s.quota.Snapshot(ctx, false)
		for _, q := range snap.Providers {
			if q.Availability == quota.StatusStale {
				stale[q.Provider] = true
				continue
			}
			for _, w := range []*quota.WindowQuota{q.Session, q.Weekly} {
				if w == nil || w.RemainingPercent == nil {
					continue
				}
				if rem, ok := quotas[q.Provider]; !ok || *w.RemainingPercent < rem {
					quotas[q.Provider] = *w.RemainingPercent
				}
			}
		}
	}

	needTools := len(req.RequiredTools) > 0
	eligible := make([]providershub.ProviderView, 0, len(views))
	for _, v := range views {
		if v.ID == strings.ToLower(cp.CurrentProvider) {
			continue
		}
		if s.runtime != nil {
			agent, ok := s.runtime.AgentFor(v.ID)
			if !ok || agent == strings.ToLower(cp.CurrentProvider) {
				continue
			}
			// With no installed model the agent would use its own default,
			// which another provider serves.
			if agent != v.ID && len(v.Models) == 0 {
				continue
			}
		}
		if !v.Enabled || v.Health != providershub.HealthReady {
			continue
		}
		if v.PaidAPI && (!policy.PaidAPIEnabled || !v.PaidAPIEnabled) {
			continue
		}
		if policy.Mode == ModeLocalOnly && v.Mode != providershub.ModeLocal {
			continue
		}
		if (policy.Mode == ModeSubscriptionOnly || policy.SubscriptionOnly) && v.Mode == providershub.ModePaidAPI {
			continue
		}
		if needTools && !v.ToolCompatible {
			continue
		}
		if rem, ok := quotas[v.ID]; ok && rem <= 0 {
			continue
		}
		if at, ok := s.limited.Load(v.ID); ok && s.now().Sub(at.(time.Time)) < limitCooldown {
			continue
		}
		eligible = append(eligible, v)
	}
	if len(eligible) == 0 {
		return "", "", fmt.Errorf("no eligible fallback provider available")
	}

	// A provider with stale limits is chosen only when no other is left.
	if fresh := slices.DeleteFunc(slices.Clone(eligible), func(v providershub.ProviderView) bool { return stale[v.ID] }); len(fresh) > 0 {
		eligible = fresh
	}

	if policy.Mode == ModeTaskBased && req.TaskType != "" {
		if preferred, ok := policy.TaskPreferences[req.TaskType]; ok {
			for _, v := range eligible {
				if v.ID == strings.ToLower(preferred) {
					return v.ID, targetModelOf(v), nil
				}
			}
		}
	}

	if policy.Mode == ModeHighestQuota {
		slices.SortFunc(eligible, func(a, b providershub.ProviderView) int {
			qa, qb := quotas[a.ID], quotas[b.ID]
			if qa > qb {
				return -1
			}
			if qa < qb {
				return 1
			}
			return strings.Compare(a.ID, b.ID)
		})
		return eligible[0].ID, targetModelOf(eligible[0]), nil
	}

	for _, pref := range policy.PreferredOrder {
		pref = strings.ToLower(strings.TrimSpace(pref))
		for _, v := range eligible {
			if v.ID == pref {
				return v.ID, targetModelOf(v), nil
			}
		}
	}
	return eligible[0].ID, targetModelOf(eligible[0]), nil
}

// targetModelOf is the model to start on: a local runtime's installed one,
// preferring its default and then one that supports tools.
func targetModelOf(v providershub.ProviderView) string {
	if v.Mode != providershub.ModeLocal || len(v.Models) == 0 ||
		slices.ContainsFunc(v.Models, func(m providershub.ModelDescriptor) bool { return m.ID == v.DefaultModel }) {
		return v.DefaultModel
	}
	if i := slices.IndexFunc(v.Models, func(m providershub.ModelDescriptor) bool { return m.SupportsTools }); i >= 0 {
		return v.Models[i].ID
	}
	return v.Models[0].ID
}

func captureGitState(ctx context.Context, dir string, cp *TaskCheckpoint) {
	summary, err := gitinfo.DiffSummary(ctx, dir)
	if err == nil {
		cp.GitDiffRef = summary.Base
		files := make([]string, 0, len(summary.Files))
		for _, f := range summary.Files {
			files = append(files, f.Path)
		}
		cp.FilesChanged = files
		cp.UncommittedChanges = len(summary.Files) > 0
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD").Output(); err == nil {
		cp.GitBranch = strings.TrimSpace(string(out))
	}
	head := ""
	if out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "HEAD").Output(); err == nil {
		head = strings.TrimSpace(string(out))
	}
	cp.GitWorktree = dir
	cp.Workspace = &WorkspaceEvidence{
		ProjectDir: filepath.Clean(dir),
		GitBranch:  cp.GitBranch,
		GitHead:    head,
		Dirty:      cp.UncommittedChanges,
		Decision:   "automatic",
		Reason:     "exact_workspace",
	}
}

func buildBoundedPrompt(cp TaskCheckpoint, allow DataBoundaryAllowlist) string {
	var b strings.Builder
	b.WriteString("Continue the existing development objective safely without repeating completed work.\n")
	for _, op := range cp.PendingToolOps {
		if op.Reconciled != "" {
			fmt.Fprintf(&b, "Operation %s (%s): user confirmed %s. Do not replay completed operations; not_done is not permission to execute.\n", op.ID, redactSecrets(op.Tool), op.Reconciled)
		}
	}
	b.WriteString("Authority boundary: prior agent approvals are invalidated; re-evaluate permissions before consequential actions.\n")
	if allow.IncludeObjective && cp.OriginalObjective != "" {
		b.WriteString("\nObjective:\n" + redactSecrets(cp.OriginalObjective) + "\n")
	}
	if allow.IncludeConstraints && len(cp.Constraints) > 0 {
		b.WriteString("\nConstraints:\n")
		for _, c := range cp.Constraints {
			b.WriteString("- " + redactSecrets(c) + "\n")
		}
	}
	if allow.IncludeGitSummary && len(cp.FilesChanged) > 0 {
		b.WriteString("\nModified files already present on branch " + cp.GitBranch + ":\n")
		for _, f := range cp.FilesChanged {
			b.WriteString("- " + f + "\n")
		}
	}
	if allow.IncludeDecisionsAndTest {
		if len(cp.CompletedTasks) > 0 {
			b.WriteString("\nCompleted (do not repeat):\n")
			for _, t := range cp.CompletedTasks {
				b.WriteString("- " + redactSecrets(t) + "\n")
			}
		}
		if len(cp.OpenTasks) > 0 {
			b.WriteString("\nRemaining tasks:\n")
			for _, t := range cp.OpenTasks {
				b.WriteString("- " + redactSecrets(t) + "\n")
			}
		}
		if cp.TestResults != "" {
			b.WriteString("\nLatest test results:\n" + redactSecrets(cp.TestResults) + "\n")
		}
	}
	if allow.IncludeMessages && len(cp.ConversationMessages) > 0 {
		start := max(0, len(cp.ConversationMessages)-max(1, allow.MaxMessages))
		b.WriteString("\nRecent conversation messages:\n")
		for _, m := range cp.ConversationMessages[start:] {
			fmt.Fprintf(&b, "[%s] %s\n", m.Role, redactSecrets(m.Content))
		}
	}
	if cp.NextAction != "" {
		b.WriteString("\nNext action:\n" + redactSecrets(cp.NextAction) + "\n")
	}
	return b.String()
}

func redactSecrets(text string) string { return redact.Text(text) }
