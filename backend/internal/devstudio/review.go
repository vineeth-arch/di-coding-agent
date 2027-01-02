package devstudio

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// A separate index includes staged, unstaged and untracked files without changing the agent's index.
func (s *Service) snapshot(ctx context.Context, p ImprovementProposal) (string, string, error) {
	root, err := filepath.EvalSymlinks(s.rootDir)
	if err != nil {
		return "", "", err
	}
	expected := filepath.Join(root, "devstudio-worktrees", p.ID)
	actual, err := filepath.EvalSymlinks(p.WorktreePath)
	if err != nil {
		return "", "", err
	}
	if actual != expected {
		return "", "", errors.New("proposal worktree path mismatch")
	}
	branch, err := gitOutput(ctx, actual, "branch", "--show-current")
	if err != nil || branch != p.WorktreeBranch {
		return "", "", errors.New("proposal worktree branch mismatch")
	}
	f, err := os.CreateTemp("", "devstudio-index-*")
	if err != nil {
		return "", "", err
	}
	index := f.Name()
	f.Close()
	os.Remove(index)
	defer os.Remove(index)
	run := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", actual}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+index)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("snapshot: %s: %w", out, err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err = run("read-tree", p.RollbackRef); err != nil {
		return "", "", err
	}
	if _, err = run("add", "-A", "--", "."); err != nil {
		return "", "", err
	}
	tree, err := run("write-tree")
	if err != nil {
		return "", "", err
	}
	names, err := run("diff", "--name-only", "--no-renames", "-z", p.RollbackRef, tree, "--")
	if err != nil {
		return "", "", err
	}
	for _, name := range strings.Split(names, "\x00") {
		if IsProtectedSecurityPath(name) {
			return tree, "", fmt.Errorf("security policy prohibits changed path %q", name)
		}
		if name != "" {
			info, e := os.Lstat(filepath.Join(actual, name))
			if e == nil && info.Mode()&os.ModeSymlink != 0 {
				return tree, "", fmt.Errorf("review does not permit changed symlink %q", name)
			}
		}
	}
	diff, err := run("diff", "--no-ext-diff", "--no-textconv", "--no-renames", p.RollbackRef, tree, "--")
	return tree, diff, err
}

func (s *Service) CollectProposal(ctx context.Context, id string) (ImprovementProposal, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	p, err := s.proposal(id)
	if err != nil {
		return p, err
	}
	if !p.RunFinished || (p.Status != StatusRunning && p.Status != StatusFailed && p.Status != StatusReady) {
		return p, errors.New("collect requires a finished Design Insaeit Agent execution")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	tree, diff, err := s.snapshot(ctx, p)
	if err != nil {
		p.Status = StatusBlockedSecurity
		p.BlockedReason = err.Error()
		return p, errors.Join(err, s.saveProposal(p))
	}
	p.DiffPreview = diff
	p.TestsPassed = false
	p.TestOutput = ""
	p.BuildLog = ""
	p.PreviewPath = ""
	p.FailureReason = ""
	if diff == "" {
		return s.failure(p, errors.New("proposal contains no changes"))
	}
	checks := []struct {
		dir  string
		args []string
	}{{"backend", []string{"go", "test", "./..."}}}
	if _, err := os.Stat(filepath.Join(p.WorktreePath, "frontend", "package.json")); err == nil {
		checks = append(checks, struct {
			dir  string
			args []string
		}{"frontend", []string{"bun", "run", "typecheck"}})
	}
	for _, check := range checks {
		cmd := exec.CommandContext(ctx, check.args[0], check.args[1:]...)
		cmd.Dir = filepath.Join(p.WorktreePath, check.dir)
		out, e := cmd.CombinedOutput()
		p.TestOutput += "$ " + strings.Join(check.args, " ") + "\n" + string(out)
		if e != nil {
			return s.failure(p, fmt.Errorf("%s: %w", strings.Join(check.args, " "), e))
		}
	}
	p.TestsPassed = true
	if len(checks) > 1 {
		cmd := exec.CommandContext(ctx, "bun", "run", "build:web")
		cmd.Dir = filepath.Join(p.WorktreePath, "frontend")
		out, e := cmd.CombinedOutput()
		p.BuildLog = string(out)
		if e != nil {
			return s.failure(p, fmt.Errorf("web preview build: %w", e))
		}
		p.PreviewPath = filepath.Join(p.WorktreePath, "frontend", "dist-web")
		if _, e := os.Stat(filepath.Join(p.PreviewPath, "index.html")); e != nil {
			return s.failure(p, errors.New("web build did not produce frontend/dist-web/index.html"))
		}
	}
	after, _, err := s.snapshot(ctx, p)
	if err != nil {
		return s.failure(p, err)
	}
	if tree != after {
		return s.failure(p, errors.New("source changed during checks; collect again to review and test current content"))
	}
	p.ReviewedTree = tree
	p.Status = StatusReady
	p.UpdatedAt = s.now().UTC()
	return p, s.saveProposal(p)
}

func (s *Service) ActivateProposal(ctx context.Context, id string) (ImprovementProposal, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	p, err := s.proposal(id)
	if err != nil {
		return p, err
	}
	if p.Status != StatusReady || !p.TestsPassed || p.ReviewedTree == "" {
		return p, errors.New("activation requires reviewed, passing checks")
	}
	tree, _, err := s.snapshot(ctx, p)
	if err != nil {
		return s.failure(p, err)
	}
	if tree != p.ReviewedTree {
		return s.failure(p, errors.New("source changed since review; collect again"))
	}
	if s.activator == nil || !s.activator.Available() {
		p.FailureReason = "Installed-build activation is unavailable on this host. The reviewed worktree and preview are preserved; no running application was changed."
		p.UpdatedAt = s.now().UTC()
		return p, errors.Join(errors.New(p.FailureReason), s.saveProposal(p))
	}
	p.ActivatedRef, p.BuildLog, err = s.activator.Activate(ctx, p.WorktreePath, p.ID, p.ReviewedTree)
	if err != nil {
		return s.failure(p, err)
	}
	p.Status = StatusActivated
	p.FailureReason = ""
	p.UpdatedAt = s.now().UTC()
	return p, s.saveProposal(p)
}
