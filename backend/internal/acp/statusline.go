package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	statusLineTimeout  = 2 * time.Second
	statusLineThrottle = 300 * time.Millisecond
)

// StatusLineInput is what Claude Code feeds a statusLine command on stdin.
type StatusLineInput struct {
	SessionID string `json:"session_id"`
	Cwd       string `json:"cwd"`
	Model     struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"model"`
	Workspace struct {
		CurrentDir string `json:"current_dir"`
		ProjectDir string `json:"project_dir"`
	} `json:"workspace"`
}

// NewStatusLineInput fills the fields Claude Code sends from a session's facts.
func NewStatusLineInput(sessionID, cwd, projectDir, modelID, modelName string) StatusLineInput {
	in := StatusLineInput{SessionID: sessionID, Cwd: cwd}
	in.Model.ID, in.Model.DisplayName = modelID, modelName
	in.Workspace.CurrentDir, in.Workspace.ProjectDir = cwd, projectDir
	if projectDir == "" {
		in.Workspace.ProjectDir = cwd
	}
	return in
}

// StatusLineCommand returns the statusLine command Claude Code would run for
// cwd: .claude/settings.local.json, then .claude/settings.json in the project,
// then $CLAUDE_CONFIG_DIR/settings.json (default ~/.claude). Empty when unset.
func StatusLineCommand(cwd string) string {
	userDir := os.Getenv("CLAUDE_CONFIG_DIR")
	if userDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			userDir = filepath.Join(home, ".claude")
		}
	}
	for _, path := range []string{
		filepath.Join(cwd, ".claude", "settings.local.json"),
		filepath.Join(cwd, ".claude", "settings.json"),
		filepath.Join(userDir, "settings.json"),
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var settings struct {
			StatusLine struct {
				Type    string `json:"type"`
				Command string `json:"command"`
			} `json:"statusLine"`
		}
		if json.Unmarshal(raw, &settings) == nil && settings.StatusLine.Type == "command" && settings.StatusLine.Command != "" {
			return settings.StatusLine.Command
		}
	}
	return ""
}

// StatusLineRunner runs a session's statusLine command, at most once per
// throttle window; calls inside the window return the previous output. Set
// AgentSession.StatusLine to the result.
type StatusLineRunner struct {
	mu   sync.Mutex
	last time.Time
	out  string
	now  func() time.Time
}

func (r *StatusLineRunner) Run(ctx context.Context, in StatusLineInput) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now
	if r.now != nil {
		now = r.now
	}
	if !r.last.IsZero() && now().Sub(r.last) < statusLineThrottle {
		return r.out
	}
	r.last = now()
	command := StatusLineCommand(in.Cwd)
	if command == "" {
		r.out = ""
		return ""
	}
	payload, _ := json.Marshal(in)
	ctx, cancel := context.WithTimeout(ctx, statusLineTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Dir = in.Cwd
	cmd.Stdin = bytes.NewReader(payload)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		r.out = ""
		return ""
	}
	r.out = strings.TrimSpace(string(out))
	return r.out
}
