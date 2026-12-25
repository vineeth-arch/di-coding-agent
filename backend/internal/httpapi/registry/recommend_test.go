package registry

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
	"github.com/gluonfield/jaz/backend/internal/projects"
)

type fakeFolders map[string]string

func (f fakeFolders) StartFolder(_ context.Context, id string) (*projects.StartFolder, error) {
	p, ok := f[id]
	if !ok {
		return nil, errors.New("not found")
	}
	if p == "" {
		return nil, nil
	}
	return &projects.StartFolder{Path: p}, nil
}

func TestRecommendationsRoute(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"dependencies":{"next":"15","pg":"8","stripe":"17"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("STRIPE_SECRET_KEY=sk_live_SENTINEL_DO_NOT_READ"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := Handler{
		Projects:   fakeFolders{"p1": dir, "empty": ""},
		MCPServers: fakeLister{{ID: "gh", Name: "github", Transport: mcpconfig.TransportStdio, Command: "github-mcp-server"}},
	}
	code, body := serve(t, h.Recommendations, "GET", "/v1/di/registry/recommendations", "/v1/di/registry/recommendations?project=p1")
	if code.Code != http.StatusOK {
		t.Fatalf("status %d %v", code.Code, body)
	}
	recs, _ := body["recommendations"].([]any)
	ids := map[string]bool{}
	for _, r := range recs {
		ids[r.(map[string]any)["id"].(string)] = true
	}
	if !ids["stripe"] || !ids["postgres"] {
		t.Fatalf("expected stripe and postgres recommendations, got %v", ids)
	}
	if raw := code.Body.String(); strings.Contains(raw, "SENTINEL") {
		t.Fatal(".env content leaked into recommendations response")
	}
	for path, want := range map[string]int{
		"/v1/di/registry/recommendations":                 http.StatusBadRequest,
		"/v1/di/registry/recommendations?project=missing": http.StatusNotFound,
		"/v1/di/registry/recommendations?project=empty":   http.StatusConflict,
	} {
		if rec, _ := serve(t, h.Recommendations, "GET", "/v1/di/registry/recommendations", path); rec.Code != want {
			t.Fatalf("%s: got %d want %d", path, rec.Code, want)
		}
	}
	if rec, _ := serve(t, Handler{}.Recommendations, "GET", "/v1/di/registry/recommendations", "/v1/di/registry/recommendations?project=p1"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil projects: %d", rec.Code)
	}
}
