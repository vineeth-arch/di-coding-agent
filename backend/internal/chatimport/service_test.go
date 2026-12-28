package chatimport_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/log"
	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/chatimport"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

const fakeAgentPrompts = "FAKE_IMPORT_AGENT_PROMPTS"

// TestMain doubles as a minimal ACP agent that records what it is prompted.
func TestMain(m *testing.M) {
	out := os.Getenv(fakeAgentPrompts)
	if out == "" {
		os.Exit(m.Run())
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<22)
	for in.Scan() {
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &req) != nil || req.ID == nil || req.Method == "" {
			continue
		}
		result := `{}`
		switch req.Method {
		case "initialize":
			result = `{"protocolVersion":1,"agentCapabilities":{"loadSession":true}}`
		case "session/new":
			result = `{"sessionId":"fresh"}`
		case "session/prompt":
			_ = os.WriteFile(out, req.Params, 0o600)
			result = `{"stopReason":"end_turn"}`
		}
		fmt.Printf(`{"jsonrpc":"2.0","id":%s,"result":%s}`+"\n", req.ID, result)
	}
	os.Exit(0)
}

func line(v any) string {
	b, _ := json.Marshal(v)
	return string(b) + "\n"
}

type m = map[string]any

func claudeLine(kind, at string, content any, extra m) string {
	v := m{"type": kind, "timestamp": at, "cwd": "/work/kite", "entrypoint": "cli", "message": m{"id": "msg" + at, "content": content}}
	for k, x := range extra {
		v[k] = x
	}
	return line(v)
}

var claudeChat = claudeLine("user", "2025-03-01T10:00:00Z", "<system-reminder>hidden rules</system-reminder>How do kites fly?", nil) +
	claudeLine("user", "2025-03-01T10:00:01Z", "meta note", m{"isMeta": true}) +
	claudeLine("assistant", "2025-03-01T10:00:02Z", []any{m{"type": "thinking", "thinking": "secret thought"}}, nil) +
	claudeLine("assistant", "2025-03-01T10:00:03Z", []any{m{"type": "text", "text": "Lift from wind."}, m{"type": "tool_use", "name": "Bash"}}, nil) +
	claudeLine("user", "2025-03-01T10:00:04Z", []any{m{"type": "tool_result", "content": "tool output"}}, nil) +
	"not json\n" +
	`{"type":"user","message":{"content":"` + strings.Repeat("x", 9<<20) + `"}}` + "\n" +
	claudeLine("user", "2025-03-01T10:05:00Z", []any{m{"type": "text", "text": "And gliders?"}}, nil) +
	claudeLine("assistant", "2025-03-01T10:05:05Z", []any{m{"type": "text", "text": "Rising air."}}, nil) +
	`{"type":"assistant","message":{"content":[{"type":"te`

func codexMeta(extra m) string {
	p := m{"cwd": "/work/boat", "originator": "codex_cli", "source": "cli"}
	for k, x := range extra {
		p[k] = x
	}
	return line(m{"type": "session_meta", "timestamp": "2025-04-01T09:00:00Z", "payload": p})
}

func codexItem(at, kind, text string) string {
	return line(m{"type": "event_msg", "timestamp": at, "payload": m{"type": "item_completed",
		"item": m{"type": kind, "id": at, "content": []any{m{"type": "text", "text": text}}}}})
}

var codexChat = codexMeta(nil) +
	line(m{"type": "response_item", "payload": m{"type": "message", "role": "user", "content": []any{m{"type": "input_text", "text": "# AGENTS.md injected"}}}}) +
	codexItem("2025-04-01T09:00:01Z", "UserMessage", "Why do boats float?") +
	codexItem("2025-04-01T09:00:02Z", "Reasoning", "secret thought") +
	codexItem("2025-04-01T09:00:03Z", "AgentMessage", "Buoyancy.")

func write(t *testing.T, path, body string, mod time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

type fixture struct {
	home, root, claude, codex string
	mod                       time.Time
	store                     *sqlite.Store
	service                   *chatimport.Service
}

func setup(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{home: t.TempDir(), root: t.TempDir(), mod: time.Date(2025, 5, 1, 0, 0, 0, 0, time.UTC)}
	f.claude = filepath.Join(f.home, ".claude/projects/-work-kite/one.jsonl")
	f.codex = filepath.Join(f.home, ".codex/sessions/2025/04/01/rollout-two.jsonl")
	write(t, f.claude, claudeChat, f.mod)
	write(t, f.codex, codexChat, f.mod.Add(-time.Hour))
	f.open(t)
	return f
}

func (f *fixture) open(t *testing.T) {
	t.Helper()
	store, err := sqlite.New(f.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	f.store, f.service = store, chatimport.NewService(f.home, store)
}

func (f *fixture) list(t *testing.T, query string) []chatimport.Chat {
	t.Helper()
	chats, _, err := f.service.List(context.Background(), query, "")
	if err != nil {
		t.Fatal(err)
	}
	return chats
}

func (f *fixture) importAll(t *testing.T) []chatimport.Result {
	t.Helper()
	var ids []string
	for _, c := range f.list(t, "") {
		ids = append(ids, c.ID)
	}
	results, err := f.service.Import(context.Background(), ids)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Err != nil {
			t.Fatal(r.Err)
		}
	}
	return results
}

func (f *fixture) threads(t *testing.T) []storage.Session {
	t.Helper()
	sessions, err := f.store.ListSessions(storage.SessionFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return sessions
}

// said is a thread's messages and replies in time order.
func (f *fixture) said(t *testing.T, id string) []string {
	t.Helper()
	records, err := f.store.LoadMessageRecords(id)
	if err != nil {
		t.Fatal(err)
	}
	events, err := f.store.LoadSessionEvents(id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	next := 0
	for _, r := range records {
		for ; next < len(events) && events[next].At.Before(r.CreatedAt); next++ {
			out = append(out, "assistant: "+events[next].Content)
		}
		out = append(out, r.Role+": "+r.Content)
	}
	for _, e := range events[next:] {
		if e.Type == sessionevents.TypeACPMessage {
			out = append(out, "assistant: "+e.Content)
		}
	}
	return out
}

func TestListsNewestFirstWithoutSubagentsOrOwnChats(t *testing.T) {
	f := setup(t)
	// Without the oversized line, the whole chat is within what the list reads.
	write(t, f.claude, strings.ReplaceAll(claudeChat, `{"type":"user","message":{"content":"`+strings.Repeat("x", 9<<20)+`"}}`, ""), f.mod)
	write(t, filepath.Join(f.home, ".claude/projects/-work-kite/own.jsonl"), claudeLine("user", "2025-03-01T10:00:00Z", "hi", m{"entrypoint": "sdk-ts"}), f.mod)
	write(t, filepath.Join(f.home, ".claude/projects/-work-kite/side.jsonl"), claudeLine("user", "2025-03-01T10:00:00Z", "hi", m{"isSidechain": true}), f.mod)
	write(t, filepath.Join(f.home, ".claude/projects/-work-kite/one/subagents/agent.jsonl"), claudeChat, f.mod)
	write(t, filepath.Join(f.home, ".codex/sessions/own.jsonl"), codexMeta(m{"originator": "jaz"})+codexItem("2025-04-01T09:00:01Z", "UserMessage", "hi"), f.mod)
	write(t, filepath.Join(f.home, ".codex/sessions/sub.jsonl"), codexMeta(m{"source": m{"subagent": m{}}})+codexItem("2025-04-01T09:00:01Z", "UserMessage", "hi"), f.mod)

	chats := f.list(t, "")
	if len(chats) != 2 {
		t.Fatalf("chats = %+v", chats)
	}
	got := chats[0]
	if got.Agent != "claude" || got.Title != "How do kites fly?" || got.Folder != "/work/kite" || !got.Date.Equal(f.mod) || got.Messages != 4 || got.ThreadID != "" {
		t.Fatalf("claude chat = %+v", got)
	}
	if chats[1].Agent != "codex" || chats[1].Title != "Why do boats float?" || chats[1].Folder != "/work/boat" || chats[1].Messages != 2 {
		t.Fatalf("codex chat = %+v", chats[1])
	}
	if boats := f.list(t, "BOAT"); len(boats) != 1 || boats[0].Agent != "codex" {
		t.Fatalf("search = %+v", boats)
	}
}

// Codex copies the parent's records, its session_meta included, into a fork's file.
func TestAForkedCodexChatKeepsItsOwnFolderAndKind(t *testing.T) {
	f := setup(t)
	parent := codexChat
	write(t, filepath.Join(f.home, ".codex/sessions/fork.jsonl"), codexMeta(m{"cwd": "/work/fork"})+parent, f.mod)
	write(t, filepath.Join(f.home, ".codex/sessions/forked-sub.jsonl"), codexMeta(m{"cwd": "/work/sub", "source": m{"subagent": m{}}})+parent, f.mod)
	if chats := f.list(t, "/work/fork"); len(chats) != 1 || chats[0].Folder != "/work/fork" {
		t.Fatalf("fork = %+v", chats)
	}
	for _, chat := range f.list(t, "") {
		if strings.Contains(chat.ID, "forked-sub") || chat.Folder == "/work/sub" {
			t.Fatalf("a subagent is listed: %+v", chat)
		}
	}
}

func TestPagesEveryChatOnce(t *testing.T) {
	f := setup(t)
	for i := range 60 {
		write(t, filepath.Join(f.home, ".codex/sessions", fmt.Sprintf("%02d.jsonl", i)), codexChat, f.mod.Add(-time.Duration(i/2)*time.Minute))
	}
	first, next, err := f.service.List(context.Background(), "", "")
	if err != nil || len(first) != 50 || next == "" {
		t.Fatalf("first page = %d %q %v", len(first), next, err)
	}
	second, next, err := f.service.List(context.Background(), "", next)
	if err != nil || len(second) != 12 || next != "" {
		t.Fatalf("second page = %d %q %v", len(second), next, err)
	}
	seen := map[string]bool{}
	for _, c := range append(first, second...) {
		seen[c.ID] = true
	}
	if len(seen) != 62 {
		t.Fatalf("distinct chats = %d", len(seen))
	}
}

func TestImportsIdleReadThreadsAndLeavesOriginals(t *testing.T) {
	f := setup(t)
	before, _ := os.ReadFile(f.claude)
	results := f.importAll(t)
	if results[0].SkippedLines != 2 || results[1].SkippedLines != 0 {
		t.Fatalf("skipped = %d, %d", results[0].SkippedLines, results[1].SkippedLines)
	}
	for i, want := range []struct {
		agent, title, folder string
		from, to             string
		said                 []string
	}{
		{"claude", "How do kites fly?", "/work/kite", "2025-03-01T10:00:00Z", "2025-03-01T10:05:05Z",
			[]string{"user: How do kites fly?", "assistant: Lift from wind.", "user: And gliders?", "assistant: Rising air."}},
		{"codex", "Why do boats float?", "/work/boat", "2025-04-01T09:00:01Z", "2025-04-01T09:00:03Z",
			[]string{"user: Why do boats float?", "assistant: Buoyancy."}},
	} {
		s, err := f.store.LoadSession(results[i].ThreadID)
		if err != nil {
			t.Fatal(err)
		}
		if s.Status != storage.StatusIdle || s.Turn != nil || s.Unread || s.Archived || len(s.QueuedMessages) != 0 {
			t.Fatalf("thread is not idle and read: %+v", s)
		}
		if s.Title != want.title || s.RuntimeRef == nil || s.RuntimeRef.Agent != want.agent || s.RuntimeRef.Cwd != want.folder || s.RuntimeRef.SessionID != "" {
			t.Fatalf("thread = %+v %+v", s, s.RuntimeRef)
		}
		if got := s.CreatedAt.Format(time.RFC3339); got != want.from {
			t.Fatalf("created = %s, want %s", got, want.from)
		}
		for _, at := range []time.Time{s.UpdatedAt, s.LastAttentionAt} {
			if got := at.UTC().Format(time.RFC3339); got != want.to {
				t.Fatalf("updated = %s, want %s", got, want.to)
			}
		}
		if got := f.said(t, s.ID); strings.Join(got, "|") != strings.Join(want.said, "|") {
			t.Fatalf("said = %q, want %q", got, want.said)
		}
		// A resume must not look for a native session of this history.
		if has, err := f.store.HasAgentTranscript(s.ID); err != nil || has {
			t.Fatalf("native transcript = %v %v", has, err)
		}
	}
	after, _ := os.ReadFile(f.claude)
	info, _ := os.Stat(f.claude)
	if string(after) != string(before) || !info.ModTime().Equal(f.mod) {
		t.Fatal("original changed")
	}
}

func TestImportAgainAddsNoDuplicate(t *testing.T) {
	f := setup(t)
	ids := []string{f.list(t, "")[0].ID}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			if _, err := f.service.Import(context.Background(), ids); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	_ = f.store.Close()
	f.open(t)
	again, err := f.service.Import(context.Background(), ids)
	if err != nil || len(again) != 1 || !again[0].Already || len(f.threads(t)) != 1 {
		t.Fatalf("again = %+v %v, threads %d", again, err, len(f.threads(t)))
	}
	if got := f.list(t, "")[0].ThreadID; got != again[0].ThreadID {
		t.Fatalf("listed thread = %q", got)
	}
	if err := f.store.DeleteThread(again[0].ThreadID); err != nil {
		t.Fatal(err)
	}
	if got := f.list(t, "")[0].ThreadID; got != "" {
		t.Fatalf("deleted thread still listed as imported: %q", got)
	}
	once, err := f.service.Import(context.Background(), ids)
	if err != nil || once[0].Already || len(f.threads(t)) != 1 {
		t.Fatalf("after delete = %+v %v", once, err)
	}
}

// crashingStore dies before the replies are stored.
type crashingStore struct{ *sqlite.Store }

func (crashingStore) AppendSessionEvents(string, ...sessionevents.Event) error { panic("crash") }

func TestCrashLeavesNoImportedHalfThread(t *testing.T) {
	f := setup(t)
	id := f.list(t, "")[0].ID
	func() {
		defer func() { _ = recover() }()
		_, _ = chatimport.NewService(f.home, crashingStore{f.store}).Import(context.Background(), []string{id})
	}()
	if got := f.list(t, "")[0].ThreadID; got != "" || len(f.threads(t)) != 0 {
		t.Fatalf("half thread is shown: %q, %d threads", got, len(f.threads(t)))
	}
	results, err := f.service.Import(context.Background(), []string{id})
	if err != nil || results[0].Err != nil || results[0].Already {
		t.Fatalf("retry = %+v %v", results, err)
	}
	all, err := f.store.ListSessions(storage.SessionFilter{Archived: true})
	if err != nil || len(all) != 0 {
		t.Fatalf("half thread kept: %d %v", len(all), err)
	}
}

type crashOnceVisibleStore struct{ *sqlite.Store }

func (s crashOnceVisibleStore) PatchThreadUserState(id string, patch storage.ThreadUserStatePatch) (storage.ThreadUserState, error) {
	_, _ = s.Store.PatchThreadUserState(id, patch)
	panic("crash")
}

func TestCrashOnceVisibleKeepsTheThread(t *testing.T) {
	f := setup(t)
	id := f.list(t, "")[0].ID
	func() {
		defer func() { _ = recover() }()
		_, _ = chatimport.NewService(f.home, crashOnceVisibleStore{f.store}).Import(context.Background(), []string{id})
	}()
	visible := f.threads(t)
	if len(visible) != 1 {
		t.Fatalf("%d threads are visible", len(visible))
	}
	results, err := f.service.Import(context.Background(), []string{id})
	if err != nil || !results[0].Already || results[0].ThreadID != visible[0].ID {
		t.Fatalf("a thread the person could have used was replaced: %+v %v", results, err)
	}
}

type failingStore struct{ *sqlite.Store }

func (failingStore) AppendSessionEvents(string, ...sessionevents.Event) error {
	return errors.New("disk full")
}

func TestFailedImportStoresNothing(t *testing.T) {
	f := setup(t)
	id := f.list(t, "")[0].ID
	results, err := chatimport.NewService(f.home, failingStore{f.store}).Import(context.Background(), []string{id})
	if err != nil || results[0].Err == nil || results[0].ThreadID != "" {
		t.Fatalf("results = %+v %v", results, err)
	}
	all, _ := f.store.ListSessions(storage.SessionFilter{Archived: true})
	if len(all)+len(f.threads(t)) != 0 {
		t.Fatal("thread left behind")
	}
}

func TestRefusesUnknownIDsAndLinksOutOfTheFolders(t *testing.T) {
	f := setup(t)
	outside := filepath.Join(t.TempDir(), "other/secret.jsonl")
	write(t, outside, claudeLine("user", "2025-03-01T10:00:00Z", "outside", nil), f.mod)
	projects := filepath.Join(f.home, ".claude/projects")
	if err := os.Symlink(outside, filepath.Join(projects, "-work-kite/link.jsonl")); err != nil {
		t.Skip(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(projects, "linked")); err != nil {
		t.Fatal(err)
	}
	if chats := f.list(t, ""); len(chats) != 2 {
		t.Fatalf("chats = %+v", chats)
	}
	for _, id := range []string{"nope", outside, "../../secret"} {
		if _, err := f.service.Import(context.Background(), []string{f.list(t, "")[0].ID, id}); !errors.Is(err, chatimport.ErrUnknownChat) {
			t.Fatalf("id %q: %v", id, err)
		}
	}
	if len(f.threads(t)) != 0 {
		t.Fatal("a refused request made a thread")
	}
}

func TestNextTurnOfAnImportedThreadGetsTheEarlierText(t *testing.T) {
	f := setup(t)
	thread := f.importAll(t)[0].ThreadID
	prompts := filepath.Join(t.TempDir(), "prompt.json")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	manager := acp.NewManager(f.store, acp.Config{
		Root: f.root, Workspace: t.TempDir(),
		Agents: map[string]acp.AgentConfig{acp.AgentClaude: {Command: exe, Env: map[string]string{fakeAgentPrompts: prompts}}},
	}, log.New(io.Discard))
	manager.Events = sessionevents.New()
	t.Cleanup(manager.Close)
	// The folder of the old chat must exist for an agent to start in it.
	s, err := f.store.LoadSession(thread)
	if err != nil {
		t.Fatal(err)
	}
	s.RuntimeRef.Cwd = t.TempDir()
	if err := f.store.SaveSession(s); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(prompts); err == nil {
		t.Fatal("import ran an agent")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := manager.Send(ctx, acp.SendRequest{Session: thread, Message: "And balloons?", FromUser: true}); err != nil {
		t.Fatal(err)
	}
	var got []byte
	for got, err = os.ReadFile(prompts); err != nil || len(got) == 0; got, err = os.ReadFile(prompts) {
		if ctx.Err() != nil {
			t.Fatal("agent was not prompted")
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, want := range []string{"How do kites fly?", "Lift from wind.", "And gliders?", "Rising air.", "And balloons?"} {
		if !strings.Contains(string(got), want) {
			t.Fatalf("prompt lacks %q: %s", want, got)
		}
	}
}
