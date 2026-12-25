package memoryservice

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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
	skipWithoutGo(t)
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

func skipWithoutGo(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("shells out to go test")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
}

func TestClampQATimeout(t *testing.T) {
	for _, c := range []struct {
		in   int
		want time.Duration
	}{
		{0, 600 * time.Second},
		{-5, 600 * time.Second},
		{1, time.Second},
		{99999, 1800 * time.Second},
	} {
		if got := clampQATimeout(c.in); got != c.want {
			t.Errorf("clampQATimeout(%d) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestTruncateQAMarkdown(t *testing.T) {
	if got := truncateQAMarkdown("short"); got != "short" {
		t.Fatalf("short changed: %q", got)
	}
	// Open fence straddling the cut, with multibyte runes.
	md := "```\n" + strings.Repeat("é line\n", qaMaxMarkdown) + "```\n"
	got := truncateQAMarkdown(md)
	if !strings.Contains(got, "[truncated") {
		t.Fatal("missing truncation note")
	}
	body := got[:strings.Index(got, "\n\n[truncated")]
	if strings.Count(body, "```")%2 != 0 || !strings.HasSuffix(body, "\n```") {
		t.Fatalf("fence left open: %q", body[len(body)-20:])
	}
	if !utf8.ValidString(got) || len(got) > qaMaxMarkdown+100 {
		t.Fatalf("bad truncation: valid=%v len=%d", utf8.ValidString(got), len(got))
	}
}

func TestRunQASuiteFilter(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/x\n\ngo 1.22\n"), 0o644)
	svc := &Service{decisionProjects: qaFakeSessions{"s1": "pf"}}
	svc.SetQA(qaFakeFolders{"pf": dir})
	tools := qaTools{service: svc}
	ctx := context.Background()

	_, _, err := tools.Run(ctx, qaReq("s1"), RunQAInput{Suites: []string{"jest"}})
	if err == nil || !strings.Contains(err.Error(), "unknown suite") || !strings.Contains(err.Error(), "go, vitest, playwright") {
		t.Fatalf("unknown kind: %v", err)
	}
	_, _, err = tools.Run(ctx, qaReq("s1"), RunQAInput{Suites: []string{"vitest"}})
	if err == nil || !strings.Contains(err.Error(), "were detected") {
		t.Fatalf("no match: %v", err)
	}
	if r, ok := qa.TryLock("pf"); !ok {
		t.Fatal("lock leaked")
	} else {
		r()
	}
}

func TestRunQACancelReleasesLock(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/x\n\ngo 1.22\n"), 0o644)
	svc := &Service{decisionProjects: qaFakeSessions{"s1": "pc"}}
	svc.SetQA(qaFakeFolders{"pc": dir})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	qaTools{service: svc}.Run(ctx, qaReq("s1"), RunQAInput{Suites: []string{"go"}})
	r, ok := qa.TryLock("pc")
	if !ok {
		t.Fatal("lock not released after cancelled run")
	}
	r()
}
