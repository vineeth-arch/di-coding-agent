package failover

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/providershub"
	"github.com/gluonfield/jaz/backend/internal/quota"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type memSettings struct{ m map[string]storage.Setting }

func (s *memSettings) LoadSetting(ns, k string) (storage.Setting, error) {
	v, ok := s.m[ns+"/"+k]
	if !ok {
		return storage.Setting{}, storage.ErrSettingNotFound
	}
	return v, nil
}
func (s *memSettings) SaveSetting(ns, k string, val json.RawMessage) (storage.Setting, error) {
	if s.m == nil {
		s.m = map[string]storage.Setting{}
	}
	v := storage.Setting{Namespace: ns, Key: k, Value: val}
	s.m[ns+"/"+k] = v
	return v, nil
}
func (s *memSettings) DeleteSetting(ns, k string) error { delete(s.m, ns+"/"+k); return nil }
func (s *memSettings) ListSettings(string) ([]storage.Setting, error) {
	return nil, nil
}

type fakeDirectory struct{ views []providershub.ProviderView }

func (f fakeDirectory) List(context.Context) ([]providershub.ProviderView, error) {
	return f.views, nil
}

type fakeQuota struct{ snap quota.DashboardSnapshot }

func (f fakeQuota) Snapshot(context.Context, bool) quota.DashboardSnapshot { return f.snap }

type fakeRuntime struct {
	paused   []string
	switched []string
	choices  []ModelChoice
}

func (f *fakeRuntime) PauseAndQuiesce(_ context.Context, id string) error {
	f.paused = append(f.paused, id)
	return nil
}
func (f *fakeRuntime) AgentFor(providerID string) (string, bool) { return providerID, true }
func (f *fakeRuntime) SwitchAgent(_ context.Context, id string, choice ModelChoice) error {
	f.switched = append(f.switched, id+"->"+choice.Agent)
	f.choices = append(f.choices, choice)
	return nil
}

func TestManualHandoverKeepsExactProviderAndModelOnSameAgent(t *testing.T) {
	runtime := &fakeRuntime{}
	service := NewService(&memSettings{}, nil, nil, runtime)
	result, err := service.ExecuteHandoff(context.Background(), HandoffRequest{
		SessionID: "same-thread", TargetProvider: "codex", TargetModelProvider: "ollama", TargetModel: "local-coder",
		ManualOverride: true,
		Checkpoint:     TaskCheckpoint{SessionID: "same-thread", CurrentProvider: "codex", OriginalObjective: "Keep the previous context"},
	})
	if err != nil || !result.OK {
		t.Fatalf("manual provider handover: %+v, %v", result, err)
	}
	if len(runtime.choices) != 1 || runtime.choices[0] != (ModelChoice{Agent: "codex", ModelProvider: "ollama", Model: "local-coder", StrictModel: true}) {
		t.Fatalf("manual choice changed: %+v", runtime.choices)
	}
	if !strings.Contains(result.BoundedContextPrompt, "Keep the previous context") {
		t.Fatal("continuation lost the objective")
	}
}

func TestClassifyFailureSeparatesAuthFromQuota(t *testing.T) {
	auth := ClassifyFailure("401 unauthorized: invalid_api_key", 401, "")
	if auth.Category != FailureAuthError || auth.EligibleFallback {
		t.Fatalf("auth error must not trigger quota fallback: %+v", auth)
	}
	q := ClassifyFailure("weekly limit reached: insufficient_quota", 429, "")
	if q.Category != FailureQuotaExhausted || !q.EligibleFallback {
		t.Fatalf("expected quota_exhausted fallback, got %+v", q)
	}
}

// The texts are the limit notices the installed Claude Code and Codex CLIs emit.
func TestClassifyFailureRecognisesRealProviderLimits(t *testing.T) {
	for _, text := range []string{
		"You've hit your limit · resets 3pm (Asia/Calcutta)",
		"You’ve hit your usage limit. Upgrade to Pro or try again later.",
		"usage_limit_reached",
		"workspace_owner_credits_depleted",
		"You're out of extra usage",
		"Credit balance is too low",
		"API Error: 403 authentication failed: usage_limit_reached",
	} {
		if c := ClassifyFailure(text, 0, ""); c.Category != FailureQuotaExhausted || !c.EligibleFallback {
			t.Errorf("%q: got %+v, want quota_exhausted fallback", text, c)
		}
	}
	if !IsLimitMessage("You've hit your limit · resets 3pm") {
		t.Error("short Claude limit notice in a reply must count as a limit")
	}
	if !IsLimitMessage("You’ve hit your usage limit. Upgrade to Pro or try again later.") {
		t.Error("Codex limit notice with a typographic apostrophe must count as a limit")
	}
	for _, reply := range []string{
		"The disk is 100% used, so the build failed.",
		"I set the session limit to 30 minutes.",
		"Here is how the usage limit reached banner works in this codebase: " + strings.Repeat("details ", 60),
	} {
		if IsLimitMessage(reply) {
			t.Errorf("%q is an ordinary reply, not a limit notice", reply)
		}
	}
	if c := ClassifyFailure("You've hit your rate limit, retry in 30s", 0, ""); c.Category != FailureRateLimited {
		t.Errorf("rate limit notice classified as %s, want rate_limited", c.Category)
	}
}

func TestConsequentialCommandUncertainPausesHandoff(t *testing.T) {
	svc := NewService(&memSettings{}, fakeDirectory{}, fakeQuota{}, &fakeRuntime{})
	res, err := svc.ExecuteHandoff(context.Background(), HandoffRequest{
		TriggerError: "quota_exhausted",
		Checkpoint: TaskCheckpoint{
			SessionID:         "sess_1",
			OriginalObjective: "Deploy app",
			CurrentProvider:   "codex",
		},
		ActiveToolOps: []ToolOperation{{ID: "t1", Tool: "bash", Command: "git push origin main", Status: "uncertain", Consequential: true}},
	})
	if err != nil {
		t.Fatalf("ExecuteHandoff: %v", err)
	}
	if !res.PausedForReconcile || res.SelectedProvider != "" {
		t.Fatalf("expected pause for reconciliation without switching provider, got %+v", res)
	}
}

func TestDisposableGitRepoSafeHandoffRetainsChangesAndSkipsPaidAPI(t *testing.T) {
	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@designinsaeit.local")
	runGit("config", "user.name", "DI Coding Test")
	if err := os.WriteFile(filepath.Join(repo, "app.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "app.go")
	runGit("commit", "-m", "init")

	// Simulate partial work by first agent before quota exhaustion.
	if err := os.WriteFile(filepath.Join(repo, "feature.go"), []byte("package main\nfunc Feature() int { return 42 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	remCodex := 0.0
	remClaude := 82.0
	rt := &fakeRuntime{}
	svc := NewService(
		&memSettings{},
		fakeDirectory{views: []providershub.ProviderView{
			{ID: "codex", Enabled: true, Health: providershub.HealthReady, Mode: providershub.ModeSubscription, ToolCompatible: true},
			{ID: "openai", Enabled: true, Health: providershub.HealthReady, Mode: providershub.ModePaidAPI, PaidAPI: true, PaidAPIEnabled: false, ToolCompatible: true},
			{ID: "claude", Enabled: true, Health: providershub.HealthReady, Mode: providershub.ModeSubscription, ToolCompatible: true, DefaultModel: "sonnet"},
		}},
		fakeQuota{snap: quota.DashboardSnapshot{Providers: []quota.ProviderQuota{
			{Provider: "codex", Session: &quota.WindowQuota{RemainingPercent: &remCodex}},
			{Provider: "claude", Session: &quota.WindowQuota{RemainingPercent: &remClaude}},
		}}},
		rt,
	)

	res, err := svc.ExecuteHandoff(context.Background(), HandoffRequest{
		ProjectDir:    repo,
		TriggerError:  "usage limit reached: 100% used",
		RequiredTools: []string{"bash"},
		Checkpoint: TaskCheckpoint{
			SessionID:         "sess_repo",
			OriginalObjective: "Implement Feature() and verify tests",
			CurrentProvider:   "codex",
			CompletedTasks:    []string{"Created feature.go"},
			OpenTasks:         []string{"Add unit test for Feature()"},
			NextAction:        "Create feature_test.go and run go test",
			ConversationMessages: []ConversationMessage{
				{Role: "user", Content: "Build Feature with key sk-1234567890abcdef"},
			},
		},
	})
	if err != nil {
		t.Fatalf("ExecuteHandoff: %v", err)
	}
	if !res.OK || res.SelectedProvider != "claude" {
		t.Fatalf("expected safe fallback to claude (skipping paid openai), got %+v", res)
	}
	if !res.Checkpoint.UncommittedChanges || len(res.Checkpoint.FilesChanged) == 0 {
		t.Fatalf("expected uncommitted feature.go recorded in checkpoint: %+v", res.Checkpoint)
	}
	if strings.Contains(res.BoundedContextPrompt, "sk-1234567890abcdef") {
		t.Fatal("secret leaked into cross-provider handoff prompt")
	}
	if len(rt.switched) != 1 || rt.switched[0] != "sess_repo->claude" {
		t.Fatalf("expected runtime SwitchAgent call, got %v", rt.switched)
	}
	if res.Checkpoint.Controls.SourceAuthority != "invalidated" || res.Checkpoint.Controls.TargetAuthorization != "re_evaluate" {
		t.Fatalf("expected Harness Remote portable authority boundary, got %+v", res.Checkpoint.Controls)
	}
	if res.Checkpoint.Workspace == nil || res.Checkpoint.Workspace.Decision != "automatic" || res.Checkpoint.Workspace.Reason != "exact_workspace" || res.Checkpoint.Workspace.GitHead == "" {
		t.Fatalf("expected verified exact workspace evidence with git HEAD, got %+v", res.Checkpoint.Workspace)
	}

	// Diverged workspace path across hops must pause for review rather than blind automatic switch.
	divergedDir := t.TempDir()
	divRes, err := svc.ExecuteHandoff(context.Background(), HandoffRequest{
		ProjectDir:   divergedDir,
		TriggerError: "rate limit",
		Checkpoint:   res.Checkpoint,
	})
	if err != nil {
		t.Fatalf("ExecuteHandoff diverged: %v", err)
	}
	if !divRes.PausedForReconcile || divRes.Checkpoint.Workspace == nil || divRes.Checkpoint.Workspace.Reason != "workspace_diverged" {
		t.Fatalf("expected workspace_diverged pause for review, got %+v", divRes)
	}
}
