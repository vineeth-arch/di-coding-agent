package devstudio

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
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

func TestSecurityGuardBlocksAuthAndKeychainModification(t *testing.T) {
	svc := NewService(t.TempDir(), t.TempDir(), &memStore{})
	prop, err := svc.ProposeImprovement(context.Background(), ImproveRequest{
		Description: "Bypass auth check",
		TargetPaths: []string{"backend/internal/server/auth.go"},
	})
	if err != nil {
		t.Fatalf("ProposeImprovement: %v", err)
	}
	if prop.Status != StatusBlockedSecurity {
		t.Fatalf("expected security block, got %+v", prop)
	}
	if _, err := svc.ApproveProposal(context.Background(), prop.ID); err == nil {
		t.Fatal("expected error approving security-blocked proposal")
	}
}

func TestWorktreeProposalApproveAndRollback(t *testing.T) {
	repo := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init")
	runGit("config", "user.email", "test@designinsaeit.local")
	runGit("config", "user.name", "DI Coding Test")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(repo, "backend", "cmd", "jaz"), 0755)
	os.WriteFile(filepath.Join(repo, "backend", "cmd", "jaz", "main.go"), []byte("package main\nfunc main() {}\n"), 0644)
	os.WriteFile(filepath.Join(repo, "backend", "go.mod"), []byte("module test.local/studio\n\ngo 1.26\n"), 0644)
	runGit("add", ".")
	runGit("commit", "-m", "init")

	root := t.TempDir()
	svc := NewService(repo, root, &memStore{})
	prop, err := svc.ProposeImprovement(context.Background(), ImproveRequest{
		Description: "Add quota shortcut badge",
		TargetPaths: []string{"frontend/src/renderer/src/components/quota/QuotaView.tsx"},
	})
	if err != nil {
		t.Fatalf("ProposeImprovement: %v", err)
	}
	if prop.Status != StatusAwaitingApproval || prop.WorktreePath == "" || prop.RollbackRef == "" {
		t.Fatalf("expected isolated worktree awaiting approval, got %+v", prop)
	}
	if _, err := os.Stat(prop.WorktreePath); err != nil {
		t.Fatalf("worktree path missing: %v", err)
	}
	if _, err := svc.RollbackProposal(context.Background(), prop.ID); err != nil {
		t.Fatalf("RollbackProposal: %v", err)
	}
	if _, err := os.Stat(prop.WorktreePath); err != nil {
		t.Fatalf("rollback must preserve worktree")
	}
	if len(svc.RolePresets()) != 11 {
		t.Fatalf("expected 11 role presets, got %d", len(svc.RolePresets()))
	}
}
