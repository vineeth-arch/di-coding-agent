package registry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

func testMCPInput(name string) mcpconfig.ServerInput {
	return mcpconfig.ServerInput{WorkspaceID: "local", Name: name, Command: "npx", Args: []string{name}, Enabled: true}
}

type memStore struct{ m map[string]storage.Setting }

func (s *memStore) LoadSetting(ns, k string) (storage.Setting, error) {
	v, ok := s.m[ns+"/"+k]
	if !ok {
		return storage.Setting{}, storage.ErrSettingNotFound
	}
	return v, nil
}
func (s *memStore) SaveSetting(ns, k string, val json.RawMessage) (storage.Setting, error) {
	if s.m == nil {
		s.m = map[string]storage.Setting{}
	}
	v := storage.Setting{Namespace: ns, Key: k, Value: val}
	s.m[ns+"/"+k] = v
	return v, nil
}
func (s *memStore) DeleteSetting(ns, k string) error               { delete(s.m, ns+"/"+k); return nil }
func (s *memStore) ListSettings(string) ([]storage.Setting, error) { return nil, nil }

func TestDiscoverImportBackupRollbackAndNoSecretCopy(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(t.TempDir(), ".dicoding")

	// Seed Claude & Codex duplicate skill + Antigravity MCP with secret env.
	claudeSkill := filepath.Join(home, ".claude", "skills", "brandkit")
	codexSkill := filepath.Join(home, ".codex", "skills", "brandkit")
	for _, dir := range []string{claudeSkill, codexSkill} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: brandkit\ndescription: Brand design skill\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	agMCP := filepath.Join(home, ".gemini", "antigravity", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(agMCP), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agMCP, []byte(`{"mcpServers":{"neon":{"command":"npx","args":["neon-mcp"],"env":{"NEON_API_KEY":"super-secret-token"}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewService(home, root, &memStore{})
	svc.SetRuntime(&runtimeStore{}, nil)
	entries, err := svc.Discover()
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 consolidated entries, got %d: %+v", len(entries), entries)
	}

	var importIDs []string
	var sawMultiSource bool
	for _, e := range entries {
		if e.Name == "brandkit" && len(e.Sources) == 2 {
			sawMultiSource = true
		}
		importIDs = append(importIDs, e.ID)
	}
	if !sawMultiSource {
		t.Fatal("expected brandkit consolidated across claude and codex")
	}

	backup, imported, err := svc.Import(ImportRequest{EntryIDs: importIDs, Note: "initial import"})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if len(imported) != 2 {
		t.Fatalf("expected 2 imported entries, got %d", len(imported))
	}

	// Ensure secret was NEVER copied into canonical MCP file.
	mcpOut, err := os.ReadFile(filepath.Join(root, "canonical", "mcp", "neon.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(mcpOut), "super-secret-token") {
		t.Fatal("secret copied during MCP import!")
	}

	// Verify Rulesync export.
	exp, err := svc.ExportRulesync(ExportRequest{Targets: []string{"codex", "claude"}})
	if err != nil || len(exp.Files) < 2 {
		t.Fatalf("ExportRulesync: %+v, err=%v", exp, err)
	}

	// Verify Rollback restores pre-import empty canonical state cleanly.
	if err := svc.Rollback(backup.ID); err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "canonical", "skills", "brandkit")); !os.IsNotExist(err) {
		t.Fatalf("expected brandkit removed after rollback to pre-import backup")
	}
}

func TestConsolidateSymlinksAndExistingMCPStore(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(t.TempDir(), ".dicoding")

	// Symlinked skill in ~/.claude/skills/linked -> ~/.agents/skills/linked
	agentsSkill := filepath.Join(home, ".agents", "skills", "linked")
	if err := os.MkdirAll(agentsSkill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agentsSkill, "SKILL.md"), []byte("---\nname: linked\ndescription: \"Linked skill\"\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	claudeSkillsDir := filepath.Join(home, ".claude", "skills")
	if err := os.MkdirAll(claudeSkillsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(agentsSkill, filepath.Join(claudeSkillsDir, "linked")); err != nil {
		t.Fatal(err)
	}

	// Native dicoding skill
	nativeSkill := filepath.Join(root, "skills", "native-one")
	if err := os.MkdirAll(nativeSkill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nativeSkill, "SKILL.md"), []byte("---\nname: native-one\ndescription: Native\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// External MCP config + existing MCPStore server with same name ("playwright")
	claudeCfg := filepath.Join(home, ".claude.json")
	if err := os.WriteFile(claudeCfg, []byte(`{"mcpServers":{"playwright":{"command":"npx","args":["playwright-mcp"]},"unsafe":{"url":"https://example.com/mcp?token=secret"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	rt := &runtimeStore{}
	_, _ = rt.CreateMCPServer(testMCPInput("playwright"))
	_, _ = rt.CreateMCPServer(testMCPInput("native-only"))

	svc := NewService(home, root, &memStore{})
	svc.SetRuntime(rt, nil)

	entries, err := svc.Discover()
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	byName := map[string]RegistryEntry{}
	for _, e := range entries {
		byName[e.Name] = e
	}

	if !byName["native-one"].Managed || !byName["native-one"].Imported {
		t.Fatalf("expected native-one managed & imported: %+v", byName["native-one"])
	}
	if !byName["playwright"].Managed || !byName["playwright"].Imported || byName["playwright"].RuntimeServerID == "" {
		t.Fatalf("expected playwright linked to MCPStore: %+v", byName["playwright"])
	}
	if !byName["native-only"].Managed || !byName["native-only"].Imported {
		t.Fatalf("expected native-only MCPStore entry surfaced: %+v", byName["native-only"])
	}
	if byName["linked"].Description != "Linked skill" {
		t.Fatalf("expected quotes stripped from description, got %q", byName["linked"].Description)
	}

	// Batch consolidate including linked (symlink) + unsafe (invalid URL)
	res, err := svc.Consolidate(ImportRequest{EntryIDs: []string{byName["linked"].ID, byName["unsafe"].ID}, Note: "batch"})
	if err != nil {
		t.Fatalf("Consolidate should not fail whole batch: %v", err)
	}
	if len(res.Imported) != 1 || res.Imported[0].Name != "linked" || !res.Imported[0].Managed {
		t.Fatalf("expected linked imported, got %+v", res.Imported)
	}
	if len(res.Errors) != 1 || res.Errors[0].Name != "unsafe" {
		t.Fatalf("expected unsafe error recorded, got %+v", res.Errors)
	}
	if len(rt.servers) != 2 {
		t.Fatalf("expected no duplicate MCP servers created, got %d", len(rt.servers))
	}

	// Toggle native skill
	if err := svc.Toggle(byName["native-one"].ID, false); err != nil {
		t.Fatalf("Toggle native skill: %v", err)
	}
	entries2, _ := svc.Discover()
	for _, e := range entries2 {
		if e.Name == "native-one" && e.Enabled {
			t.Fatal("expected native-one disabled after Toggle(false)")
		}
	}
}
