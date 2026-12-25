package registry

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/mcp"
	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
	"github.com/gluonfield/jaz/backend/internal/tools"
)

type HealthErrorClass string

const (
	HealthSpawnFailed   HealthErrorClass = "spawn_failed"
	HealthAuthRequired  HealthErrorClass = "auth_required"
	HealthTimeout       HealthErrorClass = "timeout"
	HealthProtocolError HealthErrorClass = "protocol_error"
)

const (
	DefaultHealthTimeout = 20 * time.Second
	// MaxHealthTimeout is internal/mcp's own per-connect cap (25 s); a longer
	// requested timeout is clamped to it because the connect would stop there anyway.
	MaxHealthTimeout = 25 * time.Second
)

// HealthInstallRequired and HealthCancelled complete the error classes.
const (
	HealthInstallRequired HealthErrorClass = "install_required"
	HealthCancelled       HealthErrorClass = "cancelled"
)

// HealthOptions describes the config being checked.
type HealthOptions struct {
	// Installed is true when the config is an MCP server already installed in
	// the app. Its command is run as-is, exactly as on every normal connect.
	// When false (for example a config built from a registry listing), a stdio
	// command whose basename is a package runner, installer or shell is
	// refused without spawning anything and reported as install_required.
	Installed bool
}

var installerCommands = map[string]bool{
	"npx": true, "pnpx": true, "pnpm": true, "bunx": true, "yarn": true, "npm": true,
	"uvx": true, "pipx": true, "pip": true, "pip3": true, "docker": true, "podman": true,
	"go": true, "cargo": true, "curl": true, "wget": true, "sh": true, "bash": true, "zsh": true,
}

func isInstallerCommand(command string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(command)))
	for _, ext := range []string{".exe", ".cmd", ".bat"} {
		base = strings.TrimSuffix(base, ext)
	}
	return installerCommands[base]
}

type HealthReport struct {
	OK         bool             `json:"ok"`
	Latency    time.Duration    `json:"latency"`
	ToolCount  int              `json:"tool_count"`
	ToolNames  []string         `json:"tool_names,omitempty"`
	ErrorClass HealthErrorClass `json:"error_class,omitempty"`
	Error      string           `json:"error,omitempty"`
}

func clampHealthTimeout(timeout time.Duration) time.Duration {
	if timeout <= 0 {
		return DefaultHealthTimeout
	}
	return min(timeout, MaxHealthTimeout)
}

// CheckHealth connects through internal/mcp (the code path the app uses),
// lists the server's tools and disconnects. timeout <= 0 means
// DefaultHealthTimeout and anything above MaxHealthTimeout (25 s) is clamped.
//
// Install safety: it never installs anything itself. If opts.Installed is
// true the configured command runs as-is, which the app already does on every
// normal connect. If false, a stdio command that is a package runner,
// installer or shell (npx, pnpx, pnpm, bunx, yarn, npm, uvx, pipx, pip, pip3,
// docker, podman, go, cargo, curl, wget, sh, bash, zsh, matched on the
// basename) is refused without spawning and reported as install_required.
//
// Success is status "connected". A deadline gives class timeout; a cancelled
// parent context gives class cancelled.
func CheckHealth(ctx context.Context, server mcpconfig.Server, timeout time.Duration, opts HealthOptions) HealthReport {
	timeout = clampHealthTimeout(timeout)
	stdio := server.Transport == mcpconfig.TransportStdio
	if stdio && strings.TrimSpace(server.Command) == "" {
		return HealthReport{ErrorClass: HealthSpawnFailed, Error: "no command configured"}
	}
	if stdio && !opts.Installed && isInstallerCommand(server.Command) {
		return HealthReport{ErrorClass: HealthInstallRequired, Error: "refusing to run " + filepath.Base(server.Command) + " for a server that is not installed: install it first, then run the health check"}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	manager := mcp.NewManager(emptyServerStore{}, nil, tools.NewRegistry(), log.New(io.Discard))
	defer manager.Close()
	start := time.Now()
	status := manager.Test(ctx, server)
	latency := time.Since(start)

	if status.Status == "connected" {
		names := make([]string, 0, len(status.Tools))
		for _, tool := range status.Tools {
			name := tool.RemoteName
			if name == "" {
				name = tool.Name
			}
			names = append(names, name)
		}
		return HealthReport{OK: true, Latency: latency, ToolCount: status.ToolCount, ToolNames: names}
	}
	report := HealthReport{Latency: latency, ErrorClass: classifyHealth(status, ctx.Err(), stdio), Error: status.Error}
	if report.Error == "" {
		switch report.ErrorClass {
		case HealthTimeout:
			report.Error = "timed out after " + timeout.String()
		case HealthCancelled:
			report.Error = "health check cancelled"
		}
	}
	return report
}

type emptyServerStore struct{}

func (emptyServerStore) ListMCPServers() ([]mcpconfig.Server, error) { return nil, nil }

var httpAuthPattern = regexp.MustCompile(`(?i)\((401|403)\)|\bstatus[ :]+(401|403)\b|\bunauthorized\b|\bforbidden\b`)

func classifyHealth(status mcpconfig.ServerStatus, ctxErr error, stdio bool) HealthErrorClass {
	msg := strings.ToLower(status.Error)
	switch {
	case status.Status == "needs_auth":
		return HealthAuthRequired
	case errors.Is(ctxErr, context.DeadlineExceeded) || strings.Contains(msg, "deadline exceeded"):
		return HealthTimeout
	case errors.Is(ctxErr, context.Canceled):
		return HealthCancelled
	case httpAuthPattern.MatchString(status.Error):
		return HealthAuthRequired
	case stdio && (strings.Contains(msg, "fork/exec") || strings.Contains(msg, "executable file not found") || strings.Contains(msg, "no such file") || strings.Contains(msg, "permission denied") || strings.Contains(msg, "not a directory") || strings.Contains(msg, "exec format error") ||
		strings.Contains(msg, "eof") || strings.Contains(msg, "closing") || strings.Contains(msg, "connection closed")):
		return HealthSpawnFailed
	}
	return HealthProtocolError
}
