package registry

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
	"github.com/gluonfield/jaz/backend/internal/registry"
)

type fakeLister []mcpconfig.Server

func (f fakeLister) ListMCPServers() ([]mcpconfig.Server, error) { return f, nil }

func serve(t *testing.T, h http.HandlerFunc, method, pattern, path string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc(method+" "+pattern, h)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec, body
}

func TestRemoteServersRoute(t *testing.T) {
	fixture, err := os.ReadFile("../../registry/testdata/registry_servers.json")
	if err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(fixture) }))
	defer up.Close()
	h := Handler{Remote: registry.NewRemoteClient(registry.RemoteOptions{BaseURL: up.URL})}
	rec, body := serve(t, h.RemoteServers, "GET", "/v1/di/registry/remote/servers", "/v1/di/registry/remote/servers?search=git")
	if rec.Code != http.StatusOK || body["servers"] == nil {
		t.Fatalf("status %d body %v", rec.Code, body)
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"nope":1}`)) }))
	defer bad.Close()
	h = Handler{Remote: registry.NewRemoteClient(registry.RemoteOptions{BaseURL: bad.URL})}
	rec, body = serve(t, h.RemoteServers, "GET", "/v1/di/registry/remote/servers", "/v1/di/registry/remote/servers")
	if rec.Code != http.StatusBadGateway || body["error"] != "registry_schema_mismatch" {
		t.Fatalf("schema mismatch: status %d body %v", rec.Code, body)
	}

	rec, _ = serve(t, Handler{}.RemoteServers, "GET", "/v1/di/registry/remote/servers", "/v1/di/registry/remote/servers")
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil remote: status %d", rec.Code)
	}
}

func TestMCPHealthRoute(t *testing.T) {
	h := Handler{MCPServers: fakeLister{{ID: "broken", Name: "broken", Transport: mcpconfig.TransportStdio, Command: "/nonexistent/di-health-test-bin"}}}
	rec, body := serve(t, h.MCPHealth, "POST", "/v1/di/registry/mcp/{id}/health", "/v1/di/registry/mcp/missing/health")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing: status %d body %v", rec.Code, body)
	}
	rec, body = serve(t, h.MCPHealth, "POST", "/v1/di/registry/mcp/{id}/health", "/v1/di/registry/mcp/broken/health")
	if rec.Code != http.StatusOK || body["ok"] != false || body["error_class"] != "spawn_failed" {
		t.Fatalf("broken: status %d body %v", rec.Code, body)
	}
	if _, ok := body["latency_ms"]; !ok {
		t.Fatalf("latency_ms missing: %v", body)
	}
}
