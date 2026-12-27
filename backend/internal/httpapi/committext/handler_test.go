package committext

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

func thread(t *testing.T, agent string) storage.Session {
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("new\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return storage.Session{ID: "s1", RuntimeRef: &storage.RuntimeRef{Agent: agent, Cwd: dir}}
}

func post(ctx context.Context, runner *Handler, session storage.Session, body string) (int, string) {
	w := httptest.NewRecorder()
	runner.Draft(w, httptest.NewRequestWithContext(ctx, http.MethodPost, "/", strings.NewReader(body)), session)
	return w.Code, strings.TrimSpace(w.Body.String())
}

type refuse struct{ agents []string }

func (p *refuse) AllowLaunch(id acp.LaunchIdentity) error {
	p.agents = append(p.agents, id.Agent)
	return errors.New("paid API is off for fake")
}

// The real manager: the paid service check sits on the path a draft takes.
func TestDraftShowsWhyTheThreadsAgentMayNotStartAndTriesNoOther(t *testing.T) {
	policy := &refuse{}
	manager := acp.NewManager(nil, acp.Config{Root: t.TempDir(), Workspace: t.TempDir(), Agents: map[string]acp.AgentConfig{
		"fake":  {Command: "/does/not/exist"},
		"other": {Command: "/does/not/exist"},
	}}, log.New(io.Discard))
	manager.SetLaunchPolicy(policy)
	h := NewHandler(manager)

	code, body := post(context.Background(), h, thread(t, "fake"), `{"kind":"commit"}`)
	if code != http.StatusBadGateway || body != `{"error":"paid API is off for fake"}` {
		t.Fatalf("%d %s", code, body)
	}
	code, body = post(context.Background(), h, thread(t, "gone"), `{"kind":"commit"}`)
	if code != http.StatusBadGateway || !strings.Contains(body, "not configured") {
		t.Fatalf("%d %s", code, body)
	}
	if len(policy.agents) != 1 || policy.agents[0] != "fake" {
		t.Fatalf("launch attempts = %v", policy.agents)
	}
}

type runner func(context.Context) (string, error)

func (f runner) RunUtilityPrompt(ctx context.Context, _ acp.UtilityPromptRequest) (string, error) {
	return f(ctx)
}

func TestDraftStatusCodes(t *testing.T) {
	answer := runner(func(context.Context) (string, error) { return `{"title":"T","body":""}`, nil })
	slow := runner(func(context.Context) (string, error) { return "", context.DeadlineExceeded })
	for _, tc := range []struct {
		name    string
		h       *Handler
		session storage.Session
		body    string
		code    int
		want    string
	}{
		{"draft", NewHandler(answer), thread(t, "fake"), `{"kind":"commit"}`, 200, `{"title":"T","body":""}`},
		{"unknown kind", NewHandler(answer), thread(t, "fake"), `{"kind":"tag"}`, 400, "kind"},
		{"not json", NewHandler(answer), thread(t, "fake"), `nope`, 400, "kind"},
		{"nothing to describe", NewHandler(answer), storage.Session{}, `{"kind":"pr"}`, 409, "no working directory"},
		{"too slow", NewHandler(slow), thread(t, "fake"), `{"kind":"commit"}`, 504, "too long"},
	} {
		code, body := post(context.Background(), tc.h, tc.session, tc.body)
		if code != tc.code || !strings.Contains(body, tc.want) {
			t.Fatalf("%s: %d %s", tc.name, code, body)
		}
	}
}

func TestCancellingTheRequestStopsTheAgent(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan error, 1)
	h := NewHandler(runner(func(ctx context.Context) (string, error) {
		close(started)
		<-ctx.Done()
		stopped <- ctx.Err()
		return "", ctx.Err()
	}))
	ctx, cancel := context.WithCancel(context.Background())
	session := thread(t, "fake")
	go post(ctx, h, session, `{"kind":"commit"}`)
	<-started
	cancel()
	select {
	case err := <-stopped:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the agent run was not cancelled")
	}
}
