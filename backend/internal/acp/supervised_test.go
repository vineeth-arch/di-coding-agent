package acp_test

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

type fakeAdapter struct{}

func (fakeAdapter) ResolveAdapter(context.Context, string) (acp.AdapterLaunch, error) {
	return acp.AdapterLaunch{Command: os.Args[0], Args: []string{"-test.run=TestFakeACPAgentProcess"}}, nil
}

type supervisedJaz struct {
	t       *testing.T
	ctx     context.Context
	store   *sqlitestore.Store
	root    string
	manager *acp.Manager
}

func newSupervisedJaz(t *testing.T) *supervisedJaz {
	store, root := newTestStore(t)
	p := &supervisedJaz{t: t, ctx: testContext(t), store: store, root: root}
	p.start()
	return p
}

// start runs a manager whose Claude is the fake agent behind the managed
// adapter, the only launch a supervised thread accepts.
func (p *supervisedJaz) start() {
	env := map[string]string{
		"JAZ_FAKE_ACP_AGENT": "1", "JAZ_FAKE_ACP_LOAD": "1", "JAZ_FAKE_ACP_ASKING_MODES": "1",
		"JAZ_FAKE_ACP_SESSIONS":     filepath.Join(p.root, "provider-sessions"),
		"JAZ_FAKE_ACP_REQUEST_LOG":  filepath.Join(p.root, "requests.jsonl"),
		"JAZ_FAKE_ACP_RELEASE_FILE": filepath.Join(p.root, "release"),
		"JAZ_FAKE_ACP_RAN":          p.ranFile(),
	}
	p.manager = acp.NewManager(p.store, acp.Config{
		Root: p.root, Workspace: p.t.TempDir(), Adapters: fakeAdapter{},
		Agents: map[string]acp.AgentConfig{
			acp.AgentClaude: {ManagedAdapter: acp.AgentClaude, Env: env},
			acp.AgentCodex:  {ManagedAdapter: acp.AgentCodex, Env: env},
		},
	}, log.New(io.Discard))
	p.manager.Events = sessionevents.New()
	p.t.Cleanup(p.manager.Close)
}

func (p *supervisedJaz) ranFile() string { return filepath.Join(p.root, "ran") }

func (p *supervisedJaz) ran() bool {
	_, err := os.Stat(p.ranFile())
	return err == nil
}

func (p *supervisedJaz) requests() string {
	raw, err := os.ReadFile(filepath.Join(p.root, "requests.jsonl"))
	if err != nil {
		p.t.Fatal(err)
	}
	return string(raw)
}

func (p *supervisedJaz) spawn(req acp.SpawnRequest) string {
	p.t.Helper()
	req.ACPAgent = acp.AgentClaude
	spawned, err := p.manager.Spawn(p.ctx, req)
	if err != nil {
		p.t.Fatal(err)
	}
	return spawned.SessionID
}

func (p *supervisedJaz) send(id, message string) {
	p.t.Helper()
	if _, err := p.manager.Send(p.ctx, acp.SendRequest{Session: id, Message: message, Completion: acp.CompletionInline}); err != nil {
		p.t.Fatal(err)
	}
}

func (p *supervisedJaz) wait(what string, ready func() bool) {
	p.t.Helper()
	for !ready() {
		select {
		case <-p.ctx.Done():
			p.t.Fatalf("timed out waiting for %s", what)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func (p *supervisedJaz) pending(id string) sessionevents.ACPPermission {
	p.t.Helper()
	var out sessionevents.ACPPermission
	p.wait("a permission request", func() bool {
		job, err := p.manager.Status(id)
		if err != nil || len(job.Permissions) == 0 {
			return false
		}
		out = job.Permissions[0]
		return true
	})
	return out
}

func (p *supervisedJaz) finish(id string) acp.Job {
	p.t.Helper()
	job, err := p.manager.Wait(p.ctx, acp.WaitRequest{Session: id})
	if err != nil {
		p.t.Fatal(err)
	}
	return job
}

func (p *supervisedJaz) answer(id, request, option string) {
	p.t.Helper()
	if err := p.manager.AnswerInteractive(p.ctx, acp.InteractiveAnswer{Session: id, RequestID: request, OptionID: option}); err != nil {
		p.t.Fatal(err)
	}
}

func TestSupervisedThreadRunsOnlyWhatIsAllowed(t *testing.T) {
	for _, tc := range []struct {
		option string
		ran    bool
	}{{"once", true}, {"reject", false}} {
		t.Run(tc.option, func(t *testing.T) {
			p := newSupervisedJaz(t)
			id := p.spawn(acp.SpawnRequest{Supervised: true})
			p.send(id, "run the command")
			permission := p.pending(id)
			if p.ran() {
				t.Fatal("the command ran before anyone allowed it")
			}
			if permission.ToolKind != "execute" || !strings.HasPrefix(permission.Detail, "touch ran\necho done\n") || permission.Content != "" {
				t.Fatalf("permission = %#v", permission)
			}
			if len(permission.Options) != 2 || permission.Options[0].ID != "once" || permission.Options[1].ID != "reject" {
				t.Fatalf("options = %#v, want no always option", permission.Options)
			}
			if err := p.manager.AnswerInteractive(p.ctx, acp.InteractiveAnswer{Session: id, RequestID: permission.ID, OptionID: "always"}); err == nil {
				t.Fatal("an always option was accepted")
			}
			p.answer(id, permission.ID, tc.option)
			p.finish(id)
			if p.ran() != tc.ran {
				t.Fatalf("ran = %v after %q", p.ran(), tc.option)
			}
			log := p.requests()
			for _, want := range []string{`"ask":["Bash"`, `"allowDangerouslySkipPermissions":false`, `"modeId":"default"`} {
				if !strings.Contains(log, want) {
					t.Fatalf("agent was not sent %s:\n%s", want, log)
				}
			}
		})
	}
}

func TestUnsupervisedThreadRunsWithoutAsking(t *testing.T) {
	p := newSupervisedJaz(t)
	id := p.spawn(acp.SpawnRequest{})
	p.send(id, "run the command")
	if job := p.finish(id); len(job.Permissions) != 0 || !p.ran() {
		t.Fatalf("job = %#v, ran = %v", job, p.ran())
	}
	if strings.Contains(p.requests(), `"ask":`) {
		t.Fatal("unsupervised session got supervised settings")
	}
}

func TestSupervisedPlanTurnKeepsPlanModeWhenAToolIsAllowed(t *testing.T) {
	p := newSupervisedJaz(t)
	id := p.spawn(acp.SpawnRequest{Supervised: true})
	if _, err := p.manager.Send(p.ctx, acp.SendRequest{Session: id, Message: "run the command and wait until released", PlanRequested: true, Completion: acp.CompletionInline}); err != nil {
		t.Fatal(err)
	}
	p.answer(id, p.pending(id).ID, "once")
	session, err := p.store.LoadSession(id)
	if err != nil {
		t.Fatal(err)
	}
	if session.Turn == nil || !session.Turn.PlanRequested {
		t.Fatalf("turn = %#v, want it still a plan turn", session.Turn)
	}
	if err := os.WriteFile(filepath.Join(p.root, "release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	p.finish(id)
}

func TestSupervisedResumeAsksAgain(t *testing.T) {
	p := newSupervisedJaz(t)
	id := p.spawn(acp.SpawnRequest{Supervised: true})
	p.send(id, "hello")
	p.finish(id)
	p.manager.Close()
	if err := os.Remove(filepath.Join(p.root, "requests.jsonl")); err != nil {
		t.Fatal(err)
	}
	p.start()
	p.send(id, "run the command")
	permission := p.pending(id)
	if p.ran() {
		t.Fatal("the command ran before anyone allowed it")
	}
	log := p.requests()
	if !strings.Contains(log, `"ask":["Bash"`) || !strings.Contains(log, `"modeId":"default"`) {
		t.Fatalf("resumed without supervised settings:\n%s", log)
	}
	p.answer(id, permission.ID, "reject")
	p.finish(id)
}

func TestSupervisedIgnoresThePickedMode(t *testing.T) {
	p := newSupervisedJaz(t)
	id := p.spawn(acp.SpawnRequest{Supervised: true})
	p.send(id, "hello")
	p.finish(id)
	job, err := p.manager.Status(id)
	if err != nil {
		t.Fatal(err)
	}
	if job.Modes.CurrentModeID != "default" {
		t.Fatalf("mode = %q", job.Modes.CurrentModeID)
	}
}

func TestSupervisedRefusesAgentsThatCannotBeShownToAsk(t *testing.T) {
	p := newSupervisedJaz(t)
	_, err := p.manager.Spawn(p.ctx, acp.SpawnRequest{ACPAgent: acp.AgentCodex, Supervised: true})
	if !errors.Is(err, acp.ErrSupervisedUnsupported) || !strings.Contains(err.Error(), `"codex"`) {
		t.Fatalf("spawn = %v", err)
	}
	id := p.spawn(acp.SpawnRequest{Supervised: true})
	if err := p.manager.SwitchAgent(p.ctx, id, acp.AgentCodex); !errors.Is(err, acp.ErrSupervisedUnsupported) {
		t.Fatalf("switch = %v", err)
	}
	// A child, and a thread started on behalf of a supervised one, are
	// supervised too.
	for _, req := range []acp.SpawnRequest{
		{ACPAgent: acp.AgentCodex, ParentID: id},
		{ACPAgent: acp.AgentCodex, SourceType: storage.SourceBotMember, SourceID: id},
	} {
		if _, err := p.manager.Spawn(p.ctx, req); !errors.Is(err, acp.ErrSupervisedUnsupported) {
			t.Fatalf("spawn %#v = %v", req, err)
		}
	}
	member := p.spawn(acp.SpawnRequest{SourceType: storage.SourceBotMember, SourceID: id})
	if session, err := p.store.LoadSession(member); err != nil || !session.Supervised {
		t.Fatalf("thread on behalf of a supervised one = %#v, %v", session.Supervised, err)
	}
}

func TestSupervisedUnwatchedRequestIsDeniedAfterTheLimit(t *testing.T) {
	acp.SetUnwatchedPermissionLimit(t, 100*time.Millisecond)
	p := newSupervisedJaz(t)
	id := p.spawn(acp.SpawnRequest{Supervised: true, SourceType: storage.SourceLoopRun})
	p.send(id, "run the command")
	job := p.finish(id)
	if p.ran() || len(job.Permissions) != 0 || !strings.Contains(job.Assistant, "answered reject") {
		t.Fatalf("job = %#v, ran = %v", job, p.ran())
	}
	events, err := p.store.LoadSessionEvents(id)
	if err != nil {
		t.Fatal(err)
	}
	var said, recorded bool
	for _, event := range events {
		said = said || event.AgentSession != nil && strings.Contains(strings.Join(event.AgentSession.Notices, " "), "nobody answered")
		recorded = recorded || event.Permission != nil && event.Permission.Origin == "timeout"
	}
	if !said || !recorded {
		t.Fatalf("thread said = %v, request recorded as timed out = %v", said, recorded)
	}
}

func TestSupervisedChatWaitsPastTheUnwatchedLimit(t *testing.T) {
	acp.SetUnwatchedPermissionLimit(t, 50*time.Millisecond)
	p := newSupervisedJaz(t)
	id := p.spawn(acp.SpawnRequest{Supervised: true})
	p.send(id, "run the command")
	permission := p.pending(id)
	time.Sleep(200 * time.Millisecond)
	p.answer(id, permission.ID, "once")
	p.finish(id)
	if !p.ran() {
		t.Fatal("the allowed command did not run")
	}
}

func TestSupervisedStopAndShutdownEndAWaitingRequest(t *testing.T) {
	for name, end := range map[string]func(*supervisedJaz, string){
		"stop": func(p *supervisedJaz, id string) {
			if _, err := p.manager.Stop(p.ctx, id); err != nil {
				p.t.Fatal(err)
			}
		},
		"shutdown": func(p *supervisedJaz, _ string) { p.manager.Close() },
	} {
		t.Run(name, func(t *testing.T) {
			p := newSupervisedJaz(t)
			id := p.spawn(acp.SpawnRequest{Supervised: true})
			p.send(id, "run the command")
			permission := p.pending(id)
			end(p, id)
			p.wait("the request to be closed", func() bool {
				events, err := p.store.LoadSessionEvents(id)
				if err != nil {
					t.Fatal(err)
				}
				for _, event := range events {
					if event.Type == "permission_response" && event.Permission.ID == permission.ID {
						return event.Permission.Status == "cancelled"
					}
				}
				return false
			})
			if p.ran() {
				t.Fatal("the command ran")
			}
		})
	}
}

func TestSupervisedCreatedThreadStoresItAndRefusesOtherAgents(t *testing.T) {
	p := newSupervisedJaz(t)
	create := func(key string, req acp.SpawnRequest) (storage.ThreadCreationResult, error) {
		req.Slug = key
		return p.manager.CreateThread(p.ctx, req, storage.ThreadCreation{Key: key, Fingerprint: key}, nil)
	}
	parent, err := create("parent", acp.SpawnRequest{ACPAgent: acp.AgentClaude, Supervised: true})
	if err != nil || !parent.Session.Supervised {
		t.Fatalf("created = %#v, %v", parent.Session.Supervised, err)
	}
	behalf, err := create("behalf", acp.SpawnRequest{ACPAgent: acp.AgentClaude, SourceType: storage.SourceBotMember, SourceID: parent.Session.ID})
	if err != nil || !behalf.Session.Supervised {
		t.Fatalf("created on its behalf = %#v, %v", behalf.Session.Supervised, err)
	}
	if _, err := create("codex", acp.SpawnRequest{ACPAgent: acp.AgentCodex, ParentID: parent.Session.ID}); !errors.Is(err, acp.ErrSupervisedUnsupported) {
		t.Fatalf("codex child = %v", err)
	}
}

func TestSupervisedUtilityPromptIsSupervised(t *testing.T) {
	p := newSupervisedJaz(t)
	id := p.spawn(acp.SpawnRequest{Supervised: true})
	if err := os.Remove(filepath.Join(p.root, "requests.jsonl")); err != nil {
		t.Fatal(err)
	}
	_, err := p.manager.RunUtilityPrompt(p.ctx, acp.UtilityPromptRequest{SessionID: id, ACPAgent: acp.AgentCodex, Message: "title"})
	if !errors.Is(err, acp.ErrSupervisedUnsupported) {
		t.Fatalf("utility prompt on codex = %v", err)
	}
	// The request is cancelled, whatever the agent then answers.
	_, _ = p.manager.RunUtilityPrompt(p.ctx, acp.UtilityPromptRequest{SessionID: id, ACPAgent: acp.AgentClaude, Message: "run the command"})
	if p.ran() || !strings.Contains(p.requests(), `"ask":["Bash"`) {
		t.Fatalf("ran = %v, requests:\n%s", p.ran(), p.requests())
	}
}

func TestNoToolsUtilityPromptGetsNoTools(t *testing.T) {
	p := newSupervisedJaz(t)
	id := p.spawn(acp.SpawnRequest{})
	_, err := p.manager.RunUtilityPrompt(p.ctx, acp.UtilityPromptRequest{SessionID: id, ACPAgent: acp.AgentCodex, Message: "draft", NoTools: true})
	if !errors.Is(err, acp.ErrSupervisedUnsupported) {
		t.Fatalf("no-tools prompt on codex = %v", err)
	}
	_, _ = p.manager.RunUtilityPrompt(p.ctx, acp.UtilityPromptRequest{SessionID: id, ACPAgent: acp.AgentClaude, Message: "run the command", NoTools: true})
	if p.ran() || !strings.Contains(p.requests(), `"tools":[]`) || !strings.Contains(p.requests(), `"ask":["Bash"`) {
		t.Fatalf("ran = %v, requests:\n%s", p.ran(), p.requests())
	}
}

func TestSupervisedThreadCannotWriteThroughTheApp(t *testing.T) {
	for _, supervised := range []bool{true, false} {
		p := newSupervisedJaz(t)
		dir := t.TempDir()
		id := p.spawn(acp.SpawnRequest{Supervised: supervised, Directory: dir})
		p.send(id, "write through the app")
		p.finish(id)
		_, err := os.Stat(filepath.Join(dir, "written.txt"))
		if wrote := err == nil; wrote == supervised {
			t.Errorf("supervised = %v, wrote = %v", supervised, wrote)
		}
	}
}
