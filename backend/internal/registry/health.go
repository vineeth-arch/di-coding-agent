package registry

import (
	"context"
	"errors"
	"io"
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

const DefaultHealthTimeout = 20 * time.Second

type HealthReport struct {
	OK         bool             `json:"ok"`
	Latency    time.Duration    `json:"latency"`
	ToolCount  int              `json:"tool_count"`
	ToolNames  []string         `json:"tool_names,omitempty"`
	ErrorClass HealthErrorClass `json:"error_class,omitempty"`
	Error      string           `json:"error,omitempty"`
}

// CheckHealth connects to an already-configured MCP server through
// internal/mcp (the same code path the app uses), lists its tools and
// disconnects. It only launches the command the config names; it never
// installs anything.
func CheckHealth(ctx context.Context, server mcpconfig.Server, timeout time.Duration) HealthReport {
	if timeout <= 0 {
		timeout = DefaultHealthTimeout
	}
	stdio := server.Transport == mcpconfig.TransportStdio
	if stdio && strings.TrimSpace(server.Command) == "" {
		return HealthReport{ErrorClass: HealthSpawnFailed, Error: "no command configured"}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	manager := mcp.NewManager(emptyServerStore{}, nil, tools.NewRegistry(), log.New(io.Discard))
	defer manager.Close()
	start := time.Now()
	status := manager.Test(ctx, server)
	latency := time.Since(start)

	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
	if status.Status == "connected" && !timedOut {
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
	report := HealthReport{Latency: latency, ErrorClass: classifyHealth(status, timedOut, stdio), Error: status.Error}
	if report.Error == "" && timedOut {
		report.Error = "timed out after " + timeout.String()
	}
	return report
}

type emptyServerStore struct{}

func (emptyServerStore) ListMCPServers() ([]mcpconfig.Server, error) { return nil, nil }

func classifyHealth(status mcpconfig.ServerStatus, timedOut, stdio bool) HealthErrorClass {
	msg := strings.ToLower(status.Error)
	switch {
	case timedOut || strings.Contains(msg, "deadline exceeded"):
		return HealthTimeout
	case status.Status == "needs_auth" || strings.Contains(msg, "unauthorized") || strings.Contains(msg, "401") || strings.Contains(msg, "403") || strings.Contains(msg, "forbidden"):
		return HealthAuthRequired
	case stdio && (strings.Contains(msg, "fork/exec") || strings.Contains(msg, "executable file not found") || strings.Contains(msg, "no such file") || strings.Contains(msg, "permission denied") || strings.Contains(msg, "not a directory") || strings.Contains(msg, "exec format error")):
		return HealthSpawnFailed
	}
	return HealthProtocolError
}
