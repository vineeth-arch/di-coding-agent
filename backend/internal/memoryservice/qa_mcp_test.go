package memoryservice

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/mcpsession"
	"github.com/gluonfield/jaz/backend/internal/projects"
	"github.com/gluonfield/jaz/backend/internal/qa"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type qaFakeFolders map[string]string

func (f qaFakeFolders) StartFolder(_ context.Context, id string) (*projects.StartFolder, error) {
	p, ok := f[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return &projects.StartFolder{Path: p}, nil
}

type qaFakeSessions map[string]string

func (f qaFakeSessions) ProjectForSession(_ context.Context, id string) (string, error) {
	return f[id], nil
}

func qaReq(session string) *mcp.CallToolRequest {
	h := http.Header{}
	if session != "" {
		h.Set(mcpsession.HeaderName, session)
	}
	return &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: h}}
}

func TestRunQATool(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/x\n\ngo 1.22\n"), 0o644)
	testFile := filepath.Join(dir, "x_test.go")
	os.WriteFile(testFile, []byte("package x\nimport \"testing\"\nfunc TestBad(t *testing.T){ t.Fatal(\"boom\") }\n"), 0o644)

	svc := &Service{}
	svc.decisionProjects = qaFakeSessions{"s1": "p1", "s-nofolder": "p2"}
	tools := qaTools{service: svc}
	ctx := context.Background()

	if _, _, err := tools.Run(ctx, qaReq("s1"), RunQAInput{}); err == nil {
		t.Fatal("expected error without QA configured")
	}
	svc.SetQA(qaFakeFolders{"p1": dir, "p2": ""})

	if _, _, err := tools.Run(ctx, qaReq(""), RunQAInput{}); err == nil || !strings.Contains(err.Error(), "not in a project") {
		t.Fatalf("no session: %v", err)
	}
	if _, _, err := tools.Run(ctx, qaReq("s-nofolder"), RunQAInput{}); err == nil || !strings.Contains(err.Error(), "no folder") {
		t.Fatalf("no folder: %v", err)
	}

	_, out, err := tools.Run(ctx, qaReq("s1"), RunQAInput{Suites: []string{"go"}, TimeoutSeconds: 120})
	if err != nil {
		t.Fatal(err)
	}
	if out.Passed || !strings.Contains(out.Markdown, "TestBad") || len(out.Totals) == 0 {
		t.Fatalf("failing run: %+v", out)
	}

	os.WriteFile(testFile, []byte("package x\nimport \"testing\"\nfunc TestBad(t *testing.T){}\n"), 0o644)
	_, out, err = tools.Run(ctx, qaReq("s1"), RunQAInput{Suites: []string{"go"}})
	if err != nil || !out.Passed {
		t.Fatalf("fixed run: %v %+v", err, out)
	}

	// Lock exclusion with the shared (HTTP) lock.
	rel, ok := qa.TryLock("p1")
	if !ok {
		t.Fatal("lock")
	}
	if _, _, err := tools.Run(ctx, qaReq("s1"), RunQAInput{}); err == nil || !strings.Contains(err.Error(), "in progress") {
		t.Fatalf("busy: %v", err)
	}
	rel()
	if r, ok := qa.TryLock("p1"); !ok {
		t.Fatal("tool did not release lock")
	} else {
		r()
	}
}

func TestRunQARegistration(t *testing.T) {
	svc := &Service{}
	server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, nil)
	svc.addQATools(server) // neither set: must not panic or register
	svc.decisionProjects = qaFakeSessions{}
	svc.addQATools(server)
	svc.SetQA(qaFakeFolders{})
	svc.addQATools(server) // registers
}
