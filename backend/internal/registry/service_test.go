package registry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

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
	if len(entries) != 3 {
		t.Fatalf("expected 3 discovered entries, got %d: %+v", len(entries), entries)
	}

	var importIDs []string
	var sawConflict bool
	for _, e := range entries {
		if e.Name == "brandkit" && len(e.Conflicts) > 0 {
			sawConflict = true
		}
		if e.SourceAgent == "claude" || e.Kind == KindMCP {
			importIDs = append(importIDs, e.ID)
		}
	}
	if !sawConflict {
		t.Fatal("expected duplicate conflict flagged for brandkit across claude and codex")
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
