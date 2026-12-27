package jaztools

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/mcpsession"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestSupervisedThreadCannotStartUnsupervisedWork(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	thread := func(slug string, supervised bool) string {
		session, err := store.CreateSession(storage.CreateSession{Slug: slug, Supervised: supervised})
		if err != nil {
			t.Fatal(err)
		}
		return session.ID
	}
	supervised, other, ordinary := thread("supervised", true), thread("other", true), thread("ordinary", false)

	server := (&Service{sessions: store}).newServer(searchWorkerSurface)
	for _, name := range []string{"loop_create", "loop_update", "loop_run", "loop_list", "message_bot", "send_message_to_thread"} {
		server.AddTool(&mcp.Tool{Name: name, InputSchema: map[string]any{"type": "object"}},
			func(_ context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				return &mcp.CallToolResult{}, nil
			})
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{JSONResponse: true})

	for _, tc := range []struct {
		caller, tool, target string
		refused              bool
	}{
		{supervised, "loop_create", "", true},
		{supervised, "loop_update", "", true},
		{supervised, "loop_run", "", true},
		{supervised, "message_bot", "", true},
		{supervised, "send_message_to_thread", ordinary, true},
		{supervised, "send_message_to_thread", "missing", true},
		{supervised, "send_message_to_thread", other, false},
		{supervised, "loop_list", "", false},
		{ordinary, "loop_create", "", false},
		{ordinary, "send_message_to_thread", ordinary, false},
	} {
		host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Set(mcpsession.HeaderName, tc.caller)
			handler.ServeHTTP(w, r)
		}))
		client, err := mcp.NewClient(&mcp.Implementation{Name: "fixture"}, nil).Connect(t.Context(), &mcp.StreamableClientTransport{
			Endpoint: host.URL, DisableStandaloneSSE: true,
		}, nil)
		if err != nil {
			t.Fatal(err)
		}
		result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: tc.tool, Arguments: map[string]any{"threadId": tc.target}})
		if err != nil {
			t.Fatal(err)
		}
		if result.IsError != tc.refused {
			t.Errorf("%s to %q: refused = %v", tc.tool, tc.target, result.IsError)
		}
		if result.IsError && !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "supervised thread") {
			t.Errorf("%s: %+v", tc.tool, result.Content)
		}
		_ = client.Close()
		host.Close()
	}
}
