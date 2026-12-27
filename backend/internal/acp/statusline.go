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
	statusLineTimeout   = 2 * time.Second
	statusLineThrottle  = 300 * time.Millisecond
	statusLineMaxOutput = 64 << 10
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

// StatusLineCommand returns the statusLine command from the user-level
// $CLAUDE_CONFIG_DIR/settings.json (default ~/.claude). Project settings are
// deliberately ignored: an untrusted repo must not get to run a command.
func StatusLineCommand() string {
	dir := os.Getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".claude")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return ""
	}
	var settings struct {
		StatusLine struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		} `json:"statusLine"`
	}
	if json.Unmarshal(raw, &settings) != nil || settings.StatusLine.Type != "command" {
		return ""
	}
	return settings.StatusLine.Command
}

// cappedBuffer keeps the first limit bytes and silently drops the rest, so a
// chatty command is never blocked or killed by a full pipe.
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	if room := c.limit - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

// StatusLineRunner runs the user's statusLine command, at most once per
// throttle window. A call inside the window returns the previous output and
// how long to wait before calling again, so the caller can schedule one
// trailing run. Runs are numbered; a slower, older run never replaces a newer
// result. The command runs outside the mutex.
type StatusLineRunner struct {
	mu     sync.Mutex
	last   time.Time
	out    string
	seq    uint64
	stored uint64
	now    func() time.Time
}

func (r *StatusLineRunner) Run(ctx context.Context, in StatusLineInput) (string, time.Duration) {
	r.mu.Lock()
	now := time.Now
	if r.now != nil {
		now = r.now
	}
	if !r.last.IsZero() {
		if since := now().Sub(r.last); since < statusLineThrottle {
			defer r.mu.Unlock()
			return r.out, statusLineThrottle - since
		}
	}
	r.last = now()
	r.seq++
	seq := r.seq
	r.mu.Unlock()

	out := runStatusLine(ctx, in)
	r.mu.Lock()
	defer r.mu.Unlock()
	if seq > r.stored {
		r.stored, r.out = seq, out
	}
	return r.out, 0
}

func runStatusLine(ctx context.Context, in StatusLineInput) string {
	command := StatusLineCommand()
	if command == "" {
		return ""
	}
	payload, _ := json.Marshal(in)
	ctx, cancel := context.WithTimeout(ctx, statusLineTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Dir = in.Cwd
	cmd.Stdin = bytes.NewReader(payload)
	out := &cappedBuffer{limit: statusLineMaxOutput}
	cmd.Stdout = out
	cmd.WaitDelay = time.Second
	killGroupOnCancel(cmd)
	if cmd.Run() != nil {
		return ""
	}
	return strings.TrimSpace(out.buf.String())
}
