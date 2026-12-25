//go:build !windows

package registry

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestHealthFakeServerProcess is not a test: the health tests re-run this test
// binary as a tiny stdio MCP server (same pattern as internal/mcp/stdio_test.go).
func TestHealthFakeServerProcess(t *testing.T) {
	if os.Getenv("DI_HEALTH_FAKE_SERVER") != "1" {
		return
	}
	if os.Getenv("DI_HEALTH_FAKE_HANG") == "1" {
		time.Sleep(time.Hour)
		os.Exit(2)
	}
	if os.Getenv("DI_HEALTH_FAKE_EXIT") == "1" {
		os.Exit(0)
	}
	if os.Getenv("DI_HEALTH_FAKE_GARBAGE") == "1" {
		_, _ = os.Stdout.WriteString("this is not json-rpc\n")
		os.Exit(0)
	}
	server := mcpsdk.NewServer(&mcpsdk.Implementation{Name: "health-fake"}, nil)
	for _, name := range []string{"alpha", "beta"} {
		server.AddTool(&mcpsdk.Tool{Name: name, InputSchema: map[string]any{"type": "object"}}, func(context.Context, *mcpsdk.CallToolRequest) (*mcpsdk.CallToolResult, error) {
			return &mcpsdk.CallToolResult{}, nil
		})
	}
	_ = server.Run(context.Background(), &mcpsdk.StdioTransport{})
	os.Exit(0)
}

func fakeStdioServer(t *testing.T, extraEnv map[string]string) mcpconfig.Server {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"DI_HEALTH_FAKE_SERVER": "1"}
	for k, v := range extraEnv {
		env[k] = v
	}
	return mcpconfig.Server{
		ID: "fake", Name: "Fake", Transport: mcpconfig.TransportStdio, Enabled: true,
		Command: binary, Args: []string{"-test.run=^TestHealthFakeServerProcess$"}, Env: env,
	}
}

func TestHealthSuccessReport(t *testing.T) {
	report := CheckHealth(context.Background(), fakeStdioServer(t, nil), 15*time.Second, HealthOptions{Installed: true})
	if !report.OK || report.ErrorClass != "" || report.Error != "" {
		t.Fatalf("report = %#v", report)
	}
	if report.ToolCount != 2 || strings.Join(report.ToolNames, ",") != "alpha,beta" {
		t.Fatalf("tools = %d %v", report.ToolCount, report.ToolNames)
	}
	if report.Latency <= 0 {
		t.Fatalf("latency = %v", report.Latency)
	}
}

func TestHealthTimeoutClassification(t *testing.T) {
	start := time.Now()
	report := CheckHealth(context.Background(), fakeStdioServer(t, map[string]string{"DI_HEALTH_FAKE_HANG": "1"}), 500*time.Millisecond, HealthOptions{Installed: true})
	if report.OK || report.ErrorClass != HealthTimeout {
		t.Fatalf("report = %#v", report)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("hung server held the check for %v", elapsed)
	}
}

func TestHealthSpawnFailedClassification(t *testing.T) {
	server := fakeStdioServer(t, nil)
	server.Command = "/nonexistent/di-health-binary"
	report := CheckHealth(context.Background(), server, 5*time.Second, HealthOptions{Installed: true})
	if report.OK || report.ErrorClass != HealthSpawnFailed || report.Error == "" {
		t.Fatalf("report = %#v", report)
	}
	server.Command = " "
	if report := CheckHealth(context.Background(), server, 5*time.Second, HealthOptions{Installed: true}); report.ErrorClass != HealthSpawnFailed {
		t.Fatalf("blank command report = %#v", report)
	}
}

func TestHealthProtocolErrorClassification(t *testing.T) {
	report := CheckHealth(context.Background(), fakeStdioServer(t, map[string]string{"DI_HEALTH_FAKE_GARBAGE": "1"}), 5*time.Second, HealthOptions{Installed: true})
	if report.OK || report.ErrorClass != HealthProtocolError {
		t.Fatalf("report = %#v", report)
	}
}

func TestClassifyStatusAuthRequired(t *testing.T) {
	for _, status := range []mcpconfig.ServerStatus{
		{Status: "needs_auth", Error: "Sign in required"},
		{Status: "error", Error: `calling "initialize": Unauthorized (401)`},
	} {
		if got := classifyHealth(status, nil, true); got != HealthAuthRequired {
			t.Fatalf("classify(%#v) = %q", status, got)
		}
	}
}

func TestHealthUsesProvidedContextCancellationAsTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	report := CheckHealth(ctx, fakeStdioServer(t, map[string]string{"DI_HEALTH_FAKE_HANG": "1"}), time.Minute, HealthOptions{Installed: true})
	if report.ErrorClass != HealthTimeout {
		t.Fatalf("report = %#v", report)
	}
}

func TestHealthImmediateExitIsSpawnFailed(t *testing.T) {
	report := CheckHealth(context.Background(), fakeStdioServer(t, map[string]string{"DI_HEALTH_FAKE_EXIT": "1"}), 5*time.Second, HealthOptions{Installed: true})
	if report.OK || report.ErrorClass != HealthSpawnFailed {
		t.Fatalf("report = %#v", report)
	}
}

func TestClassifyAuthIsAnchored(t *testing.T) {
	notAuth := mcpconfig.ServerStatus{Status: "error", Error: "dial tcp 127.0.0.1:4013: connection refused (port 4013)"}
	if got := classifyHealth(notAuth, nil, false); got == HealthAuthRequired {
		t.Fatalf("port 4013 classified as %q", got)
	}
	for _, msg := range []string{"server said (403)", "unexpected status 401", "Unauthorized"} {
		if got := classifyHealth(mcpconfig.ServerStatus{Status: "error", Error: msg}, nil, false); got != HealthAuthRequired {
			t.Fatalf("%q classified as %q", msg, got)
		}
	}
	if got := classifyHealth(mcpconfig.ServerStatus{Status: "needs_auth", Error: "deadline exceeded"}, nil, false); got != HealthAuthRequired {
		t.Fatalf("needs_auth must win, got %q", got)
	}
}

func TestHealthCancelledParentIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(300*time.Millisecond, cancel)
	report := CheckHealth(ctx, fakeStdioServer(t, map[string]string{"DI_HEALTH_FAKE_HANG": "1"}), time.Minute, HealthOptions{Installed: true})
	if report.ErrorClass != HealthCancelled {
		t.Fatalf("report = %#v", report)
	}
	if got := classifyHealth(mcpconfig.ServerStatus{Status: "error"}, context.DeadlineExceeded, true); got != HealthTimeout {
		t.Fatalf("deadline = %q", got)
	}
}

func TestHealthTimeoutIsClamped(t *testing.T) {
	if got := clampHealthTimeout(time.Hour); got != MaxHealthTimeout {
		t.Fatalf("clamp = %v", got)
	}
	if got := clampHealthTimeout(0); got != DefaultHealthTimeout {
		t.Fatalf("default = %v", got)
	}
}

func TestHealthRefusesUninstalledRunnersWithoutSpawning(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "ran")
	for _, name := range []string{"npx", "bash", "uvx", "docker"} {
		script := "#!/bin/sh\ntouch " + marker + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, command := range []string{"npx", "/usr/local/bin/NPX", "bash", "uvx", "docker"} {
		server := mcpconfig.Server{ID: "x", Transport: mcpconfig.TransportStdio, Command: command, Args: []string{"-y", "x"}}
		report := CheckHealth(context.Background(), server, 5*time.Second, HealthOptions{Installed: false})
		if report.OK || report.ErrorClass != HealthInstallRequired || report.Error == "" {
			t.Fatalf("%s report = %#v", command, report)
		}
	}
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused command was spawned (stat err %v)", err)
	}
	// Positive control: the same command for an installed server does run.
	server := mcpconfig.Server{ID: "x", Transport: mcpconfig.TransportStdio, Command: "npx", Args: []string{"-y", "x"}}
	if report := CheckHealth(context.Background(), server, 5*time.Second, HealthOptions{Installed: true}); report.ErrorClass == HealthInstallRequired {
		t.Fatalf("installed server was refused: %#v", report)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("installed command did not run: %v", err)
	}
}
