//go:build !windows

package registry

import (
	"context"
	"os"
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
	report := CheckHealth(context.Background(), fakeStdioServer(t, nil), 15*time.Second)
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
	report := CheckHealth(context.Background(), fakeStdioServer(t, map[string]string{"DI_HEALTH_FAKE_HANG": "1"}), 500*time.Millisecond)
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
	report := CheckHealth(context.Background(), server, 5*time.Second)
	if report.OK || report.ErrorClass != HealthSpawnFailed || report.Error == "" {
		t.Fatalf("report = %#v", report)
	}
	server.Command = " "
	if report := CheckHealth(context.Background(), server, 5*time.Second); report.ErrorClass != HealthSpawnFailed {
		t.Fatalf("blank command report = %#v", report)
	}
}

func TestHealthProtocolErrorClassification(t *testing.T) {
	report := CheckHealth(context.Background(), fakeStdioServer(t, map[string]string{"DI_HEALTH_FAKE_GARBAGE": "1"}), 5*time.Second)
	if report.OK || report.ErrorClass != HealthProtocolError {
		t.Fatalf("report = %#v", report)
	}
}

func TestClassifyStatusAuthRequired(t *testing.T) {
	for _, status := range []mcpconfig.ServerStatus{
		{Status: "needs_auth", Error: "Sign in required"},
		{Status: "error", Error: `calling "initialize": Unauthorized (401)`},
	} {
		if got := classifyHealth(status, false, true); got != HealthAuthRequired {
			t.Fatalf("classify(%#v) = %q", status, got)
		}
	}
}

func TestHealthUsesProvidedContextCancellationAsTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	report := CheckHealth(ctx, fakeStdioServer(t, map[string]string{"DI_HEALTH_FAKE_HANG": "1"}), time.Minute)
	if report.ErrorClass != HealthTimeout {
		t.Fatalf("report = %#v", report)
	}
}
