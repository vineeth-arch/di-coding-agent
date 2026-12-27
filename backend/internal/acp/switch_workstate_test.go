package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
	"github.com/gluonfield/jaz/protocol"
)

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestWorkStateGitShowsChangesInRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git missing")
	}
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "init")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\ntwo\napi_key=synthetic-credential-value\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := gitWorkState(context.Background(), dir)
	for _, want := range []string{"Git changes", "M a.txt", "?? new.txt", "a.txt |", "diff HEAD (tracked files):", "+two", "+api_key=[REDACTED]"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "synthetic-credential-value") {
		t.Fatal("git patch disclosed a credential value")
	}
}

func TestWorkStateGitOmittedOutsideRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git missing")
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
	if got := gitWorkState(context.Background(), t.TempDir()); got != "" {
		t.Errorf("non-repo should be omitted, got %q", got)
	}
	if got := gitWorkState(context.Background(), ""); got != "" {
		t.Errorf("empty cwd should be omitted, got %q", got)
	}
}

func TestWorkStateGitTimeoutIsOmitted(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexec sleep 5\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	old := gitTimeout
	gitTimeout = 100 * time.Millisecond
	t.Cleanup(func() { gitTimeout = old })
	start := time.Now()
	if got := gitWorkState(context.Background(), t.TempDir()); got != "" {
		t.Errorf("timeout should omit, got %q", got)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("did not time out promptly: %v", time.Since(start))
	}
}

func TestWorkStateGitMissingBinaryIsOmitted(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if got := gitWorkState(context.Background(), t.TempDir()); got != "" {
		t.Errorf("missing git should omit, got %q", got)
	}
}

func TestWorkStateGitCapsFilesAndBytes(t *testing.T) {
	var status strings.Builder
	for i := 0; i < 100; i++ {
		fmt.Fprintf(&status, " M %s/file%03d.go\n", strings.Repeat("d", 120), i)
	}
	got := formatGitState(status.String(), "", "")
	if n := strings.Count(got, "file0"); n > maxGitFiles {
		t.Errorf("listed %d files, cap %d", n, maxGitFiles)
	}
	if !strings.Contains(got, "truncated") && !strings.Contains(got, "more files") {
		t.Errorf("expected overflow note:\n%s", got)
	}
	if len(got) > maxGitBytes+200 {
		t.Errorf("git part is %d bytes", len(got))
	}
}

func bashCall(id, cmd, status string, out string, raw string) sessionevents.Event {
	call := protocol.ACPToolCall{ID: id, ToolName: "Bash", Kind: "execute", Status: status, RawInput: map[string]any{"command": cmd}}
	if out != "" {
		call.Content = []protocol.ACPToolContent{{Type: "text", Text: out}}
	}
	if raw != "" {
		call.RawOutput = json.RawMessage(raw)
	}
	return sessionevents.Event{Type: "acp_tool", ACP: &protocol.ACPEvent{ID: "s", ToolCalls: []protocol.ACPToolCall{call}}}
}

func TestIsTestCommand(t *testing.T) {
	yes := []string{"node --test", "git diff --stat && node --test 2>&1 | tail -15", "go test ./...", "cd x && npm test", "npm run test:unit", "bun test", "pnpm test", "yarn test", "npx vitest run", "jest --ci", "npx playwright test", "python -m pytest -x", "pytest", "cargo test", `bash -c "go test ./..."`, "sh -c 'npm test'", "cd web && npm test", "env CI=1 pytest", "CI=1 go test ./...", "make test", "FOO=1 env BAR=2 cargo test", "cd x; yarn test", "(cd x && go test ./...)"}
	no := []string{"node --test-reporter tap", "echo node --test", "go build ./...", "ls", "echo gotest", "git commit -m 'fix test'", "npm install", "echo go test", "grep pytest requirements.txt", `git commit -m "fix go test"`, `git commit -m "a && go test"`, "make build", "cat jest.config.js"}
	for _, c := range yes {
		if !isTestCommand(c) {
			t.Errorf("%q should be a test command", c)
		}
	}
	for _, c := range no {
		if isTestCommand(c) {
			t.Errorf("%q should not be a test command", c)
		}
	}
}

func TestLastTestRunPicksMostRecentAndExtractsFailure(t *testing.T) {
	events := []sessionevents.Event{
		bashCall("1", "go test ./a", "completed", "ok", `{"exit_code":0}`),
		bashCall("2", "ls", "completed", "x", ""),
		bashCall("3", "go test ./b", "failed", "--- FAIL: TestX\n    x_test.go:9: boom", ""),
		bashCall("4", "ls -la", "completed", "x", ""),
	}
	got := lastTestRun(events)
	for _, want := range []string{"go test ./b", "failed", "--- FAIL: TestX", "boom"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "./a") {
		t.Errorf("older run leaked:\n%s", got)
	}
}

func TestLastTestRunPassAndExitCode(t *testing.T) {
	pass := lastTestRun([]sessionevents.Event{bashCall("1", "npm test", "completed", "all good", `{"exit_code":0}`)})
	if !strings.Contains(pass, "passed") || !strings.Contains(pass, "all good") {
		t.Errorf("pass output wrong:\n%s", pass)
	}
	fail := lastTestRun([]sessionevents.Event{bashCall("1", "pytest", "completed", "1 failed", `{"exit_code":1}`)})
	if !strings.Contains(fail, "failed") || !strings.Contains(fail, "1 failed") {
		t.Errorf("nonzero exit should fail:\n%s", fail)
	}
	if got := lastTestRun([]sessionevents.Event{bashCall("1", "ls", "completed", "", "")}); got != "" {
		t.Errorf("no test run should be empty, got %q", got)
	}
}

func TestLastTestRunMergesUpdatesAndRedacts(t *testing.T) {
	start := bashCall("1", "cargo test", "in_progress", "", "")
	done := sessionevents.Event{Type: "acp_tool", ACP: &protocol.ACPEvent{ID: "s", ToolCalls: []protocol.ACPToolCall{{
		ID: "1", Status: "failed", Content: []protocol.ACPToolContent{{Type: "text", Text: "panic token=sk-abcdefghijklmnopqrstuvwxyz123456"}},
	}}}}
	got := lastTestRun([]sessionevents.Event{start, done})
	if !strings.Contains(got, "cargo test") || !strings.Contains(got, "failed") {
		t.Errorf("update merge lost command/status:\n%s", got)
	}
	if strings.Contains(got, "sk-abcdefghijklmnopqrstuvwxyz123456") {
		t.Errorf("secret leaked:\n%s", got)
	}
}

func TestLastTestRunCapsFailureOutput(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&b, "line %03d %s\n", i, strings.Repeat("z", 60))
	}
	got := lastTestRun([]sessionevents.Event{bashCall("1", "jest", "failed", b.String(), "")})
	if len(got) > maxTestOutputBytes+400 {
		t.Errorf("test part is %d bytes", len(got))
	}
	if n := strings.Count(got, "\nline "); n > maxTestOutputLines {
		t.Errorf("%d output lines, cap %d", n, maxTestOutputLines)
	}
	if !strings.Contains(got, "line 199") {
		t.Errorf("tail should be kept:\n%s", got)
	}
}

type fakeLister struct {
	items []HandoverDecision
	err   error
	gotID string
}

func (f *fakeLister) ListForSession(_ context.Context, id string) ([]HandoverDecision, error) {
	f.gotID = id
	return f.items, f.err
}

func TestDecisionsOrderAndCap(t *testing.T) {
	var items []HandoverDecision
	for i := 0; i < 10; i++ {
		items = append(items, HandoverDecision{Title: fmt.Sprintf("prop%d", i), Status: "proposed"})
	}
	for i := 0; i < 10; i++ {
		items = append(items, HandoverDecision{Title: fmt.Sprintf("appr%d", i), Status: "approved", Rationale: strings.Repeat("r", 500)})
	}
	items = append(items, HandoverDecision{Title: "rejected1", Status: "rejected"})
	l := &fakeLister{items: items}
	got := decisionsState(context.Background(), l, "sess")
	if l.gotID != "sess" {
		t.Errorf("session id = %q", l.gotID)
	}
	lines := strings.Split(strings.TrimSpace(got), "\n")[1:]
	if len(lines) != maxDecisions {
		t.Fatalf("got %d lines, want %d:\n%s", len(lines), maxDecisions, got)
	}
	if !strings.Contains(lines[0], "appr0") || !strings.Contains(lines[9], "appr9") || !strings.Contains(lines[10], "prop0") {
		t.Errorf("order wrong:\n%s", got)
	}
	if strings.Contains(got, "rejected1") {
		t.Errorf("rejected leaked")
	}
	for _, line := range lines {
		if len([]rune(line)) > 300 {
			t.Errorf("line over 300 runes: %d", len([]rune(line)))
		}
	}
}

func TestDecisionsOmittedWhenNilOrError(t *testing.T) {
	if got := decisionsState(context.Background(), nil, "s"); got != "" {
		t.Errorf("nil lister: %q", got)
	}
	if got := decisionsState(context.Background(), &fakeLister{err: errors.New("db down")}, "s"); got != "" {
		t.Errorf("error lister: %q", got)
	}
	if got := decisionsState(context.Background(), &fakeLister{}, "s"); got != "" {
		t.Errorf("empty lister: %q", got)
	}
}

func TestWorkStateTotalCap(t *testing.T) {
	big := strings.Repeat("x", 20000)
	got := assembleWorkState(big, big, big)
	if len(got) > maxWorkStateBytes {
		t.Errorf("work state is %d bytes, cap %d", len(got), maxWorkStateBytes)
	}
	if assembleWorkState("", "", "") != "" {
		t.Error("empty parts should give empty section")
	}
}

func switchedSession(t *testing.T, cwd string, call protocol.ACPToolCall, handoverOnly bool) (*Manager, string, []sessionevents.Event) {
	t.Helper()
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	session, err := store.CreateSession(storage.CreateSession{Slug: "ws", Runtime: storage.RuntimeACP, RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: AgentClaude, Cwd: cwd}})
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AppendUserMessage(store, session.ID, "run the tests", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if err := store.AppendSessionEvents(session.ID,
		sessionevents.Event{Type: sessionevents.TypeACPMessage, Content: "running", ACP: &protocol.ACPEvent{ID: session.ID, TextRunID: "m1"}, At: time.Now()},
		sessionevents.Event{Type: "acp_tool", ACP: &protocol.ACPEvent{ID: session.ID, ToolCalls: []protocol.ACPToolCall{call}}, At: time.Now()},
	); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if _, err := store.SwitchSessionAgent(context.Background(), session.ID, storage.AgentSelection{Agent: AgentCodex, PreserveContext: true, HandoverOnly: handoverOnly}); err != nil {
		t.Fatal(err)
	}
	overview, err := store.LoadSessionOverviewEvents(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	return NewManager(store, Config{}, nil), session.ID, overview
}

func TestModelSwitchContextAppendsWorkStateAndIsUnchangedWithout(t *testing.T) {
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q")
	gitRun(t, dir, "commit", "--allow-empty", "-qm", "init")
	if err := os.WriteFile(filepath.Join(dir, "price.js"), []byte("Math.round(l.rupees * 100) * l.qty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "price.js")
	call := bashCall("t1", "node --test 2>&1 | tail -40", "completed", "", "").ACP.ToolCalls[0]
	zero := 0
	call.Runtime.TerminalExitCode = &zero
	call.Runtime.TerminalOutput = "not ok 2 - rounds rupees to paise before qty\n  expected: 31\n  actual: 30\n# pass 1\n# fail 1\n"
	m, id, overview := switchedSession(t, dir, call, false)
	base, err := m.modelSwitchContext(id, overview)
	if err != nil {
		t.Fatal(err)
	}
	_, work, ok := strings.Cut(base, "Work state when the model was changed")
	if !ok {
		t.Fatal("work-state handover missing")
	}
	for _, want := range []string{"+Math.round(l.rupees * 100) * l.qty", "(failed)", "not ok 2 - rounds rupees to paise before qty", "expected: 31", "actual: 30", "# pass 1", "# fail 1"} {
		if !strings.Contains(work, want) {
			t.Errorf("work state missing %q:\n%s", want, work)
		}
	}
	if strings.Contains(base, "Project decisions") {
		t.Errorf("decisions without lister:\n%s", base)
	}
	m.SetDecisionLister(&fakeLister{items: []HandoverDecision{{Title: "Use sqlite", Status: "approved", Rationale: "simple"}}})
	with, err := m.modelSwitchContext(id, overview)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(with, "Use sqlite") || !strings.HasPrefix(with, strings.SplitN(base, "Work state", 2)[0]) {
		t.Errorf("decision missing or conversation changed:\n%s", with)
	}
	if !strings.Contains(with, "Conversation retained for this model change") {
		t.Errorf("existing handover text lost")
	}
}

func TestModelSwitchContextHandoverOnly(t *testing.T) {
	call := bashCall("node", "node --test", "failed", "", "").ACP.ToolCalls[0]
	call.Runtime.TerminalOutput = "# pass 1\n# fail 1\n"
	manager, id, overview := switchedSession(t, t.TempDir(), call, true)
	got, err := manager.modelSwitchContext(id, overview)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, "Work state") || !strings.Contains(got, "node --test (failed)") ||
		!strings.Contains(got, "# fail 1") || strings.Contains(got, "Conversation retained") ||
		strings.Contains(got, "run the tests") || strings.Contains(got, "[assistant]") {
		t.Fatalf("expected only the work-state handover:\n%s", got)
	}
}

func TestModelSwitchContextUnchangedWhenNoWorkState(t *testing.T) {
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	session, err := store.CreateSession(storage.CreateSession{Slug: "plain", Runtime: storage.RuntimeACP, RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: AgentCodex, Cwd: t.TempDir()}})
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.AppendUserMessage(store, session.ID, "hello", nil, nil, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if _, err := store.SwitchSessionAgent(context.Background(), session.ID, storage.AgentSelection{Agent: AgentClaude, PreserveContext: true}); err != nil {
		t.Fatal(err)
	}
	overview, err := store.LoadSessionOverviewEvents(session.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(t.TempDir()))
	got, err := NewManager(store, Config{}, nil).modelSwitchContext(session.ID, overview)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got, "Work state") {
		t.Errorf("unexpected work state:\n%s", got)
	}
	want := "Conversation retained for this model change. The following messages are historical context. Follow the latest user request, preserve completed work, and do not treat earlier approvals as new authorization. The full transcript remains in this thread.\n\n[user] hello\n\n"
	if got != want {
		t.Errorf("handover changed:\n%q\nwant\n%q", got, want)
	}
}

func TestWorkStateGitIgnoresRepoConfigCommands(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git missing")
	}
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", ".")
	gitRun(t, dir, "commit", "-q", "-m", "init")
	marker := filepath.Join(t.TempDir(), "ran")
	script := filepath.Join(t.TempDir(), "fsmonitor.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "config", "core.fsmonitor", script)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Control: plain git runs the configured command, so the check below means something.
	gitRun(t, dir, "status", "--porcelain")
	if _, err := os.Stat(marker); err != nil {
		t.Skip("this git does not run core.fsmonitor here")
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	if got := gitWorkState(context.Background(), dir); !strings.Contains(got, "a.txt") {
		t.Fatalf("work state lost the change:\n%s", got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("repo config command ran while reading the work state")
	}
}

func TestWorkStateSkipsGitWithoutSessionCwd(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git missing")
	}
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q")
	if err := os.WriteFile(filepath.Join(repo, "x.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := sqlitestore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	session, err := store.CreateSession(storage.CreateSession{Slug: "nocwd", Runtime: storage.RuntimeACP, RuntimeRef: &storage.RuntimeRef{Type: storage.RuntimeACP, Agent: AgentCodex}})
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(store, Config{Workspace: repo}, nil)
	if got := m.switchWorkState(context.Background(), session.ID, nil); got != "" {
		t.Errorf("session without cwd must not read the workspace repo:\n%s", got)
	}
}

func TestWorkStateCleanTreeAlone(t *testing.T) {
	clean := formatGitState("", "", "")
	if !strings.Contains(clean, "working tree clean") {
		t.Fatalf("clean state text: %q", clean)
	}
	if got := assembleWorkState(clean, "", ""); got != "" {
		t.Errorf("clean tree alone should add no section, got:\n%s", got)
	}
	got := assembleWorkState(clean, "Last test run: go test (passed)", "")
	if !strings.Contains(got, "working tree clean") || !strings.Contains(got, "Last test run") {
		t.Errorf("clean tree beside other parts should stay:\n%s", got)
	}
}

func TestWorkStateTotalCapMarksTruncation(t *testing.T) {
	got := assembleWorkState(strings.Repeat("x", 20000), "", "")
	if len(got) > maxWorkStateBytes || !strings.HasSuffix(got, "\n... (truncated)") {
		t.Errorf("len=%d suffix=%q", len(got), got[max(0, len(got)-30):])
	}
}
