package github

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const (
	defaultTimeout = 60 * time.Second
	pushTimeout    = 5 * time.Minute
	killGrace      = 2 * time.Second
	maxErrText     = 2 << 10
	maxStderrRead  = 64 << 10
)

var (
	ErrNotFound = errors.New("not found on GitHub")

	notFoundText = regexp.MustCompile(`(?i)(could not resolve to|HTTP 404|not found)`)
	loggedOutTxt = regexp.MustCompile(`(?i)(gh auth login|not logged in|authentication required|bad credentials|HTTP 401)`)
)

var scrubbers = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`(://)[^/\s@]*:[^/\s@]*@`), "${1}[redacted]@"},
	{regexp.MustCompile(`(gh[pousr]_[A-Za-z0-9]{8,}|github_pat_[A-Za-z0-9_]{8,})`), "[redacted]"},
	{regexp.MustCompile(`(?i)authorization:\s*\S+(\s+\S+)?`), "[redacted]"},
	{regexp.MustCompile(`(?i)x-access-token:[^@\s]+`), "[redacted]"},
	{regexp.MustCompile(`(?i)\b(basic|token|bearer)\s+[A-Za-z0-9+/=._-]{8,}`), "[redacted]"},
}

// scrub removes anything shaped like a GitHub credential from text that may reach a client.
func scrub(s string) string {
	for _, sc := range scrubbers {
		s = sc.re.ReplaceAllString(s, sc.repl)
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "..."
}

var passthroughEnv = []string{"PATH", "HOME", "USER", "TMPDIR", "LANG", "GH_CONFIG_DIR", "GH_TOKEN", "GITHUB_TOKEN", "GH_HOST", "SSH_AUTH_SOCK", "SYSTEMROOT"}

// childEnv is an allowlisted environment: nothing else from the server process reaches gh or git.
func childEnv() []string {
	env := []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1"}
	for _, k := range passthroughEnv {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

type cappedBuffer struct{ bytes.Buffer }

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if room := maxStderrRead - b.Len(); room > 0 {
		b.Buffer.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

// run executes name with an argument array (never a shell) under the default timeout.
func run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	return runFor(ctx, defaultTimeout, dir, name, name+" "+args[0], args...)
}

// gitRun runs git with hooks and fsmonitor disabled.
func gitRun(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return gitFor(ctx, defaultTimeout, dir, args...)
}

func gitFor(ctx context.Context, timeout time.Duration, dir string, args ...string) ([]byte, error) {
	full := append([]string{"-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}, args...)
	return runFor(ctx, timeout, dir, "git", "git "+args[0], full...)
}

// runFor caps the lifetime at min(caller deadline, timeout) and kills the whole process group on end.
func runFor(ctx context.Context, timeout time.Duration, dir, name, label string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = childEnv()
	cmd.WaitDelay = killGrace
	configureGroup(cmd)
	var stderr cappedBuffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	switch {
	case errors.Is(err, exec.ErrNotFound) && name == "gh":
		return nil, ErrNotInstalled
	case ctx.Err() != nil:
		return nil, fmt.Errorf("%s: %w", label, ctx.Err())
	case err != nil:
		raw := stderr.String()
		text := fmt.Errorf("%s: %v: %s", label, err, truncate(scrub(strings.TrimSpace(raw)), maxErrText))
		switch {
		case name == "gh" && loggedOutTxt.MatchString(raw):
			return nil, fmt.Errorf("%w: %s", ErrNotLoggedIn, text)
		case name == "gh" && notFoundText.MatchString(raw):
			return nil, fmt.Errorf("%w: %s", ErrNotFound, text)
		}
		return nil, text
	}
	return out, nil
}
