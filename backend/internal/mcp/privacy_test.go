package mcp

import (
	"context"
	"github.com/charmbracelet/log"
	"io"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
	"github.com/gluonfield/jaz/backend/internal/privacy"
	"github.com/gluonfield/jaz/backend/internal/tools"
)

func TestPrivateModeBlocksRemoteMCP(t *testing.T) {
	remote := mcpconfig.Server{ID: "r", Name: "Remote", Transport: mcpconfig.TransportStreamableHTTP, URL: "https://mcp.example.com/mcp", Enabled: true}
	m := NewManager(&testStore{servers: []mcpconfig.Server{remote}}, nil, tools.NewRegistry(), log.New(io.Discard))
	defer m.Close()
	p, err := privacy.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	m.SetPrivacy(p)
	if _, err := m.connect(context.Background(), remote, nil); err == nil || !strings.Contains(err.Error(), "private mode") {
		t.Fatalf("remote connect must be denied, got %v", err)
	}
	st := m.Authorize(context.Background(), remote, mcpconfig.AuthorizeOptions{})
	if !strings.Contains(st.Error, "private mode") {
		t.Fatalf("OAuth must be denied before discovery, got %+v", st)
	}
	entries, _ := p.RecentAudit(10)
	if len(entries) == 0 {
		t.Fatal("deny not audited")
	}
}
