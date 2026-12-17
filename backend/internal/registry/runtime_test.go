package registry

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
	"github.com/gluonfield/jaz/backend/internal/skills"
)

type runtimeStore struct{ servers []mcpconfig.Server }

func (s *runtimeStore) ListMCPServers() ([]mcpconfig.Server, error) { return s.servers, nil }
func (s *runtimeStore) CreateMCPServer(input mcpconfig.ServerInput) (mcpconfig.Server, error) {
	input, err := mcpconfig.ValidateInput(input)
	if err != nil {
		return mcpconfig.Server{}, err
	}
	server := input.Server(fmt.Sprintf("server-%d", len(s.servers)), time.Now(), time.Now())
	s.servers = append(s.servers, server)
	return server, nil
}
func (s *runtimeStore) UpdateMCPServer(id string, input mcpconfig.ServerInput) (mcpconfig.Server, error) {
	for i, server := range s.servers {
		if server.ID == id {
			s.servers[i] = input.Server(id, server.CreatedAt, time.Now())
			return s.servers[i], nil
		}
	}
	return mcpconfig.Server{}, fmt.Errorf("missing server")
}
func seed(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}
func entryNamed(t *testing.T, s *Service, name string) RegistryEntry {
	t.Helper()
	entries, err := s.Discover()
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name == name && entry.SourceAgent != "dicoding" {
			return entry
		}
	}
	t.Fatalf("missing %s", name)
	return RegistryEntry{}
}

func TestRuntimeImportToggleAndRollback(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	skill := filepath.Join(home, ".claude", "skills", "design", "SKILL.md")
	seed(t, skill, "---\nname: design\ndescription: Design\n---\nInstructions")
	config := filepath.Join(home, ".claude.json")
	original := `{"other":"untouched","mcpServers":{"plain":{"command":"node","args":["server.js"]},"auth":{"url":"https://example.com/mcp","headers":{"Authorization":"secret"}}}}`
	seed(t, config, original)
	runtime := &runtimeStore{servers: []mcpconfig.Server{{ID: "unmanaged", Name: "user", Enabled: true, BearerToken: "user-secret"}}}
	s := NewService(home, root, &memStore{})
	s.SetRuntime(runtime, nil)
	design, plain, auth := entryNamed(t, s, "design"), entryNamed(t, s, "plain"), entryNamed(t, s, "auth")
	backup, imported, err := s.Import(ImportRequest{EntryIDs: []string{design.ID, plain.ID, auth.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if len(imported) != 3 || len(runtime.servers) != 3 || !runtime.servers[1].Enabled || runtime.servers[2].Enabled {
		t.Fatalf("runtime not applied: %+v", runtime.servers)
	}
	if runtime.servers[2].Headers != nil {
		t.Fatal("secret header imported")
	}
	catalog, err := skills.Load(root)
	if err != nil || len(catalog.Skills) != 1 {
		t.Fatalf("catalog: %+v %v", catalog, err)
	}
	if err := s.Toggle(design.ID, false); err != nil {
		t.Fatal(err)
	}
	catalog, err = skills.Load(root)
	if err != nil || len(catalog.Skills) != 0 {
		t.Fatalf("disabled skill available: %+v %v", catalog, err)
	}
	if entryNamed(t, s, "design").Enabled {
		t.Fatal("discovery reports disabled skill enabled")
	}
	if err := s.Toggle(design.ID, true); err != nil {
		t.Fatal(err)
	}
	catalog, err = skills.Load(root)
	if err != nil || len(catalog.Skills) != 1 {
		t.Fatalf("enabled skill missing: %+v %v", catalog, err)
	}
	runtime.servers[2].BearerToken = "new-secret"
	if err := s.Toggle(auth.ID, true); err != nil {
		t.Fatal(err)
	}
	if !runtime.servers[2].Enabled || runtime.servers[2].BearerToken != "new-secret" {
		t.Fatal("toggle erased credentials")
	}
	if _, _, err := s.Import(ImportRequest{EntryIDs: []string{plain.ID}}); err != nil {
		t.Fatal(err)
	}
	if len(runtime.servers) != 3 {
		t.Fatal("duplicate import created a second runtime server")
	}
	if err := s.Rollback(backup.ID); err != nil {
		t.Fatal(err)
	}
	if runtime.servers[1].Enabled || runtime.servers[2].Enabled {
		t.Fatal("rollback left imported servers active")
	}
	if !runtime.servers[0].Enabled || runtime.servers[0].BearerToken != "user-secret" {
		t.Fatal("unmanaged server changed")
	}
	catalog, err = skills.Load(root)
	if err != nil || len(catalog.Skills) != 0 {
		t.Fatal("rollback left skill available")
	}
	actual, _ := os.ReadFile(config)
	if string(actual) != original {
		t.Fatal("native config changed")
	}
	actual, _ = os.ReadFile(skill)
	if len(actual) == 0 {
		t.Fatal("native skill removed")
	}
}

func TestInvalidImportDoesNotMutateRuntime(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	seed(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"unsafe":{"url":"https://example.com/mcp?token=secret"}}}`)
	runtime := &runtimeStore{}
	s := NewService(home, root, &memStore{})
	s.SetRuntime(runtime, nil)
	entry := entryNamed(t, s, "unsafe")
	if _, _, err := s.Import(ImportRequest{EntryIDs: []string{entry.ID}}); err == nil {
		t.Fatal("expected credential URL rejection")
	}
	if len(runtime.servers) != 0 {
		t.Fatal("invalid config created runtime server")
	}
	if err := s.Toggle("unknown", false); err == nil {
		t.Fatal("unknown toggle accepted")
	}
	if _, err := s.ExportRulesync(ExportRequest{Targets: []string{"../../escape"}}); err == nil {
		t.Fatal("export path traversal accepted")
	}
}
