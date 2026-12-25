package memoryservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/mcpsession"
	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jazmem/pkg/jazmem"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestGatedJazmemGetPageAcceptsAbsoluteMemoryPage(t *testing.T) {
	root := t.TempDir()
	mem, err := jazmem.Open(jazmem.Config{Root: root, DBPath: filepath.Join(t.TempDir(), "index.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mem.Close() })
	if err := os.MkdirAll(filepath.Join(root, "sources", "chat", "telegram", "42"), 0o755); err != nil {
		t.Fatal(err)
	}
	pagePath := filepath.Join(root, "sources", "chat", "telegram", "42", "contacts.md")
	if err := os.WriteFile(pagePath, []byte("# Contacts\n\n- Alice"), 0o644); err != nil {
		t.Fatal(err)
	}

	page, err := (gatedJazmem{service: New(mem, memorySettingsStore{}, nil, "")}).GetPage(context.Background(), pagePath)
	if err != nil {
		t.Fatal(err)
	}
	if page.Slug != "sources/chat/telegram/42/contacts" || page.Body != "# Contacts\n\n- Alice" {
		t.Fatalf("page = %#v", page)
	}
}

func TestMemorySearchDelegatesWithCallingSession(t *testing.T) {
	for _, limit := range []int{0, 5, 100} {
		service := New(nil, memorySettingsStore{}, nil, "")
		var got SearchRequest
		service.SetSearcher(searcherFunc(func(_ context.Context, req SearchRequest) (string, error) {
			got = req
			return "Answer [source](projects/jaz)", nil
		}))
		result, structured, err := (memoryTools{service: service}).Search(context.Background(), &mcp.CallToolRequest{
			Extra: &mcp.RequestExtra{Header: mcpsession.Header("parent-session")},
		}, SearchInput{Query: "  active chat context  ", Limit: limit, Deep: true})
		if err != nil {
			t.Fatal(err)
		}
		wantLimit := min(limit, 50)
		if limit == 0 {
			wantLimit = 10
		}
		if got != (SearchRequest{Query: "active chat context", Limit: wantLimit, Deep: true, ParentID: "parent-session"}) {
			t.Fatalf("request = %#v", got)
		}
		if structured != nil || len(result.Content) != 1 || result.Content[0].(*mcp.TextContent).Text != "Answer [source](projects/jaz)" {
			t.Fatalf("result = %#v, structured = %#v", result, structured)
		}
	}
}

func TestMemorySearchReturnsWorkerError(t *testing.T) {
	service := New(nil, memorySettingsStore{}, nil, "")
	want := errors.New("provider unavailable")
	service.SetSearcher(searcherFunc(func(context.Context, SearchRequest) (string, error) {
		return "", want
	}))
	_, _, err := (memoryTools{service: service}).Search(context.Background(), nil, SearchInput{Query: "Jaz"})
	if !errors.Is(err, want) {
		t.Fatalf("error = %v", err)
	}
}

type searcherFunc func(context.Context, SearchRequest) (string, error)

func (f searcherFunc) SearchMemory(ctx context.Context, req SearchRequest) (string, error) {
	return f(ctx, req)
}

func TestGatedJazmemGetPageRejectsAbsolutePathOutsideMemoryRoot(t *testing.T) {
	root := t.TempDir()
	mem, err := jazmem.Open(jazmem.Config{Root: root, DBPath: filepath.Join(t.TempDir(), "index.sqlite")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mem.Close() })

	_, err = (gatedJazmem{service: New(mem, memorySettingsStore{}, nil, "")}).GetPage(context.Background(), filepath.Join(t.TempDir(), "raw.jsonl"))
	if err == nil {
		t.Fatal("expected absolute non-memory path to be rejected")
	}
}

func TestNormalizeMemoryPagePath(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name  string
		input string
		want  string
	}{
		{"slug", "people/alice", "people/alice"},
		{"relative markdown", "sources/chat/telegram/42/contacts.md", "sources/chat/telegram/42/contacts"},
		{"absolute markdown", filepath.Join(root, "sources", "chat", "telegram", "42", "contacts.md"), "sources/chat/telegram/42/contacts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeMemoryPagePath(root, tc.input)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("normalizeMemoryPagePath(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

type memorySettingsStore struct{}

func (memorySettingsStore) LoadSetting(_, _ string) (storage.Setting, error) {
	return storage.Setting{}, storage.ErrSettingNotFound
}

func (memorySettingsStore) SaveSetting(namespace, key string, value json.RawMessage) (storage.Setting, error) {
	return storage.Setting{Namespace: namespace, Key: key, Value: value}, nil
}

func (memorySettingsStore) DeleteSetting(_, _ string) error { return nil }

func (memorySettingsStore) ListSettings(string) ([]storage.Setting, error) { return nil, nil }

type projectResolverFunc func(context.Context, string) (string, error)

func (f projectResolverFunc) ProjectForSession(ctx context.Context, sessionID string) (string, error) {
	return f(ctx, sessionID)
}

func decisionToolsFixture(t *testing.T, sessions map[string]string) decisionTools {
	t.Helper()
	service := New(nil, memorySettingsStore{}, nil, "")
	service.SetDecisions(newTestDecisionStore(t), projectResolverFunc(func(_ context.Context, id string) (string, error) {
		return sessions[id], nil
	}))
	return decisionTools{service: service}
}

func decisionReq(session string) *mcp.CallToolRequest {
	return &mcp.CallToolRequest{Extra: &mcp.RequestExtra{Header: mcpsession.Header(session)}}
}

func TestRecordAndListDecisionTools(t *testing.T) {
	tools := decisionToolsFixture(t, map[string]string{"s1": "prj_a", "s2": "prj_b"})
	ctx := context.Background()
	_, rec, err := tools.Record(ctx, decisionReq("s1"), RecordDecisionInput{
		Title: " Use goose ", Rationale: "already vendored", Files: []string{"a.go"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Decision.Title != "Use goose" || rec.Decision.Status != DecisionProposed || rec.Decision.ProjectID != "prj_a" || rec.Decision.ThreadID != "s1" {
		t.Fatalf("recorded = %#v", rec.Decision)
	}
	_, other, err := tools.List(ctx, decisionReq("s2"), ListDecisionsInput{})
	if err != nil || len(other.Decisions) != 0 {
		t.Fatalf("other project saw %#v, %v", other, err)
	}
	_, listed, err := tools.List(ctx, decisionReq("s1"), ListDecisionsInput{Status: "proposed"})
	if err != nil || len(listed.Decisions) != 1 || listed.Decisions[0].ID != rec.Decision.ID {
		t.Fatalf("listed = %#v, %v", listed, err)
	}
}

func TestRecordDecisionSupersedesExisting(t *testing.T) {
	tools := decisionToolsFixture(t, map[string]string{"s1": "prj_a"})
	ctx := context.Background()
	_, first, _ := tools.Record(ctx, decisionReq("s1"), RecordDecisionInput{Title: "old"})
	_, second, err := tools.Record(ctx, decisionReq("s1"), RecordDecisionInput{Title: "new", SupersedesID: first.Decision.ID})
	if err != nil || second.Decision.SupersedesID != first.Decision.ID {
		t.Fatalf("second = %#v, %v", second, err)
	}
	_, superseded, _ := tools.List(ctx, decisionReq("s1"), ListDecisionsInput{Status: DecisionSuperseded})
	if len(superseded.Decisions) != 1 || superseded.Decisions[0].ID != first.Decision.ID {
		t.Fatalf("superseded = %#v", superseded)
	}
}

func TestRecordDecisionCannotSupersedeApproved(t *testing.T) {
	tools := decisionToolsFixture(t, map[string]string{"s1": "prj_a"})
	ctx := context.Background()
	_, first, _ := tools.Record(ctx, decisionReq("s1"), RecordDecisionInput{Title: "user call"})
	if _, err := tools.service.decisions.Approve(ctx, "prj_a", first.Decision.ID, "user"); err != nil {
		t.Fatal(err)
	}
	_, _, err := tools.Record(ctx, decisionReq("s1"), RecordDecisionInput{Title: "override", SupersedesID: first.Decision.ID})
	if err == nil || !strings.Contains(err.Error(), "approved decisions can only be superseded by the user") {
		t.Fatalf("err = %v", err)
	}
	_, all, _ := tools.List(ctx, decisionReq("s1"), ListDecisionsInput{})
	if len(all.Decisions) != 1 || all.Decisions[0].Status != DecisionApproved {
		t.Fatalf("nothing may be written: %#v", all)
	}
}

func TestDecisionToolsRequireProject(t *testing.T) {
	tools := decisionToolsFixture(t, map[string]string{"s1": "prj_a"})
	ctx := context.Background()
	for name, req := range map[string]*mcp.CallToolRequest{
		"no session":      nil,
		"unknown session": decisionReq("nope"),
	} {
		if _, _, err := tools.Record(ctx, req, RecordDecisionInput{Title: "x"}); err == nil || !strings.Contains(err.Error(), "not in a project") {
			t.Fatalf("%s record err = %v", name, err)
		}
		if _, _, err := tools.List(ctx, req, ListDecisionsInput{}); err == nil || !strings.Contains(err.Error(), "not in a project") {
			t.Fatalf("%s list err = %v", name, err)
		}
	}
}

func TestDecisionToolsRejectBadInput(t *testing.T) {
	tools := decisionToolsFixture(t, map[string]string{"s1": "prj_a"})
	ctx := context.Background()
	if _, _, err := tools.Record(ctx, decisionReq("s1"), RecordDecisionInput{Title: " "}); err == nil {
		t.Fatal("blank title accepted")
	}
	if _, _, err := tools.Record(ctx, decisionReq("s1"), RecordDecisionInput{Title: "x", SupersedesID: "missing"}); !errors.Is(err, ErrDecisionNotFound) {
		t.Fatalf("missing supersedes err = %v", err)
	}
	if _, _, err := tools.List(ctx, decisionReq("s1"), ListDecisionsInput{Status: "bogus"}); err == nil {
		t.Fatal("bad status accepted")
	}
}

func TestDecisionToolsRegistration(t *testing.T) {
	names := func(service *Service) map[string]bool {
		server := mcp.NewServer(&mcp.Implementation{Name: "t", Version: "0"}, nil)
		service.AddMCPTools(server)
		ct, st := mcp.NewInMemoryTransports()
		if _, err := server.Connect(context.Background(), st, nil); err != nil {
			t.Fatal(err)
		}
		client := mcp.NewClient(&mcp.Implementation{Name: "c", Version: "0"}, nil)
		cs, err := client.Connect(context.Background(), ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer cs.Close()
		res, err := cs.ListTools(context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, tool := range res.Tools {
			out[tool.Name] = true
		}
		return out
	}
	bare := New(nil, memorySettingsStore{}, nil, "")
	if got := names(bare); got["record_decision"] || got["list_decisions"] {
		t.Fatalf("decision tools registered without a store: %v", got)
	}
	wired := New(nil, memorySettingsStore{}, nil, "")
	wired.SetDecisions(newTestDecisionStore(t), projectResolverFunc(func(context.Context, string) (string, error) { return "", nil }))
	if got := names(wired); !got["record_decision"] || !got["list_decisions"] {
		t.Fatalf("decision tools missing: %v", got)
	}
}
