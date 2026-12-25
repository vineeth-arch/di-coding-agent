package github

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const defaultTimeout = 60 * time.Second

var tokenPattern = regexp.MustCompile(`(gh[pousr]_[A-Za-z0-9]{8,}|github_pat_[A-Za-z0-9_]{8,}|(?i:authorization:\s*\S+(\s+\S+)?)|(?i:x-access-token:[^@\s]+)|(?i:(token|bearer)\s+[A-Za-z0-9._-]{16,}))`)

// scrub removes anything shaped like a GitHub credential from text that may reach a client.
func scrub(s string) string { return tokenPattern.ReplaceAllString(s, "[redacted]") }

// run executes name with an argument array (never a shell). The process is killed when ctx ends.
func run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	switch {
	case errors.Is(err, exec.ErrNotFound) && name == "gh":
		return nil, ErrNotInstalled
	case ctx.Err() != nil:
		return nil, fmt.Errorf("%s %s: %w", name, args[0], ctx.Err())
	case err != nil:
		return nil, errors.New(scrub(fmt.Sprintf("%s %s: %v: %s", name, args[0], err, strings.TrimSpace(stderr.String()))))
	}
	return out, nil
}
