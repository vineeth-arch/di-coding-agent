package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	acpschema "github.com/gluonfield/acp-transport/acp"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// ErrSupervisedUnsupported refuses a supervised thread on an agent that cannot
// be shown to ask before every command and file change.
var ErrSupervisedUnsupported = errors.New("supervised mode is not supported by this agent")

const claudeModeDefault = "default"

// claudeAskTools ask even where a user's or project's allow rule, a read-only
// command or an accept-edits mode would have let them run.
var claudeAskTools = []string{"Bash", "PowerShell", "Monitor", "Edit", "Write", "NotebookEdit", "EnterWorktree", "ExitWorktree", "mcp__*"}

var (
	unwatchedPermissionLimit = 10 * time.Minute
	errNobodyAnswered        = errors.New("nobody answered the permission request")
)

// checkSupervised admits only the managed Claude adapter. Codex's asking modes
// run sandboxed commands without asking, Kimi's manual mode writes inside a git
// worktree without asking, and no other agent has been shown to ask.
func checkSupervised(agent string, cfg AgentConfig) error {
	if CanonicalAgentName(agent) == AgentClaude && cfg.ManagedAdapter == AgentClaude && cfg.URL == "" {
		return nil
	}
	return fmt.Errorf("%w: %q cannot be shown to ask before every command and file change; use Claude Code", ErrSupervisedUnsupported, agent)
}

// supervisedSpawn reports whether req is supervised: asked for, or started
// under or on behalf of a supervised thread.
func (m *Manager) supervisedSpawn(req SpawnRequest) (bool, error) {
	if req.Supervised {
		return true, nil
	}
	for _, id := range []string{req.ParentID, req.SourceID} {
		if id == "" {
			continue
		}
		session, err := m.store.LoadSession(id)
		// SourceID also names things that are not threads, such as loop runs.
		if errors.Is(err, storage.ErrSessionNotFound) {
			continue
		}
		if err != nil {
			return false, fmt.Errorf("read supervised mode: %w", err)
		}
		if session.Supervised {
			return true, nil
		}
	}
	return false, nil
}

// applySupervised makes Claude Code ask: bypass and auto modes leave the
// session's mode list, and ask rules outrank every allow rule and mode.
func applySupervised(supervised bool, meta map[string]any) map[string]any {
	if !supervised {
		return meta
	}
	if meta == nil {
		meta = map[string]any{}
	}
	options := nestedMap(nestedMap(meta, "claudeCode"), "options")
	options["allowDangerouslySkipPermissions"] = false
	settings := nestedMap(options, "settings")
	settings["permissions"] = map[string]any{
		"ask":                          claudeAskTools,
		"disableAutoMode":              "disable",
		"disableBypassPermissionsMode": "disable",
	}
	nestedMap(settings, "sandbox")["autoAllowBashIfSandboxed"] = false
	return meta
}

// superviseMode returns the agent to its asking mode, whatever mode it
// reports or the person picked.
func (m *Manager) superviseMode(ctx context.Context, job *jobState, modes ModeState) error {
	if !slices.ContainsFunc(modes.AvailableModes, func(mode ModeSnapshot) bool { return mode.ID == claudeModeDefault }) {
		return fmt.Errorf("%w: %q offers no mode that asks", ErrSupervisedUnsupported, job.ACPAgent)
	}
	return m.applyTurnMode(ctx, job, claudeModeDefault)
}

// onceOptions drops "always" options: they can outlive the session, and some
// switch to a mode that does not ask.
func onceOptions(options []acpschema.PermissionOption) []acpschema.PermissionOption {
	return slices.DeleteFunc(slices.Clone(options), func(option acpschema.PermissionOption) bool {
		return option.Kind == acpschema.PermissionOptionKindAllowAlways
	})
}

// unwatchedSource reports whether nobody is expected to be looking at a
// thread: a bot, a routine or a worker.
func unwatchedSource(sourceType string) bool {
	return sourceType != "" && sourceType != "app_remix"
}

// permissionDetail is everything the tool was asked to do, never shortened.
func permissionDetail(raw json.RawMessage, call sessionevents.ACPToolCall) string {
	var input map[string]any
	if json.Unmarshal(raw, &input) != nil || len(input) == 0 {
		input = call.RawInput
	}
	var parts []string
	if command, ok := input["command"].(string); ok {
		parts = append(parts, command)
	}
	for _, key := range slices.Sorted(maps.Keys(input)) {
		value, text := input[key].(string)
		if key == "command" && text {
			continue
		}
		if !text {
			encoded, _ := json.Marshal(input[key])
			value = string(encoded)
		}
		if strings.Contains(value, "\n") {
			value = "\n" + value
		}
		parts = append(parts, key+": "+value)
	}
	if len(parts) == 0 {
		for _, location := range call.Locations {
			parts = append(parts, location.Path)
		}
		parts = append(parts, "The agent sent no further detail of this request.")
	}
	return strings.Join(parts, "\n")
}

// denyUnanswered answers a request nobody saw and says so in the thread.
func (m *Manager) denyUnanswered(job *jobState, title string, options []acpschema.PermissionOption) (acpschema.PermissionOptionID, bool) {
	job.mu.Lock()
	job.agentSession.Notices = append(slices.Clone(job.agentSession.Notices),
		fmt.Sprintf("Denied %q: nobody answered within %s.", title, unwatchedPermissionLimit))
	job.mu.Unlock()
	m.publishAgentSession(job)
	for _, option := range options {
		if option.Kind == acpschema.PermissionOptionKindRejectOnce {
			return option.OptionID, true
		}
	}
	return "", false
}
