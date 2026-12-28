package devstudio

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/diops"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type threadOps struct {
	calls int
	agent string
}

func (o *threadOps) CreateLocalThread(_ context.Context, _, agent, _, _ string) (string, error) {
	o.calls++
	o.agent = agent
	return "test-thread", nil
}
func (*threadOps) QueueInternalTurn(context.Context, storage.TurnDelivery) error { return nil }
func (*threadOps) PostNotice(string, string) error                               { return nil }
func (*threadOps) RefreshMCP()                                                   {}
func (*threadOps) ActiveWorkspaceID() string                                     { return storage.LocalWorkspaceID }

func fixture(t *testing.T) (*Service, ImprovementProposal) {
	t.Helper()
	repo := t.TempDir()
	for path, body := range map[string]string{"backend/go.mod": "module test.local/studio\n\ngo 1.26\n", "backend/cmd/jaz/main.go": "package main\nfunc main() {}\n", "README.md": "initial\n"} {
		full := filepath.Join(repo, path)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init"}, {"add", "."}, {"-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "init"}} {
		if out, err := gitOutput(context.Background(), repo, args...); err != nil {
			t.Fatalf("%v: %s %v", args, out, err)
		}
	}
	s := NewService(repo, t.TempDir(), &memStore{})
	ops := &diops.Late{}
	ops.Bind(&threadOps{})
	s.SetOps(ops)
	p, err := s.ProposeImprovement(context.Background(), ImproveRequest{Description: "update readme"})
	if err != nil {
		t.Fatal(err)
	}
	return s, p
}

func TestApprovedProposalRunsWithTheChosenAgent(t *testing.T) {
	s, _ := fixture(t)
	ops := &threadOps{}
	late := &diops.Late{}
	late.Bind(ops)
	s.SetOps(late)
	ctx := context.Background()
	p, err := s.ProposeImprovement(ctx, ImproveRequest{Description: "update readme", Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApproveProposal(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if ops.agent != "claude" {
		t.Fatalf("thread started with agent %q", ops.agent)
	}
}

func TestExecutionReviewAndNonDestructiveDiscard(t *testing.T) {
	s, p := fixture(t)
	ctx := context.Background()
	if _, err := s.CollectProposal(ctx, p.ID); err == nil {
		t.Fatal("collect before execution")
	}
	var wg sync.WaitGroup
	success := make(chan bool, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := s.ApproveProposal(ctx, p.ID); success <- err == nil }()
	}
	wg.Wait()
	close(success)
	count := 0
	for ok := range success {
		if ok {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("started %d times", count)
	}
	if _, err := s.RollbackProposal(ctx, p.ID); err == nil {
		t.Fatal("discarded running thread")
	}
	if err := os.WriteFile(filepath.Join(p.WorktreePath, "new.txt"), []byte("new untracked content\n"), 0644); err != nil {
		t.Fatal(err)
	}
	s.turnFinished("test-thread", false)
	p, err := s.CollectProposal(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status != StatusReady || !p.TestsPassed || p.DiffPreview == "" || p.ReviewedTree == "" {
		t.Fatalf("review missing: %+v", p)
	}
	if _, err := s.ActivateProposal(ctx, p.ID); err == nil {
		t.Fatal("claimed unsupported installation")
	}
	p, _ = s.proposal(p.ID)
	if p.Status != StatusReady || p.FailureReason == "" {
		t.Fatal("missing persisted activation limitation")
	}
	if _, err := s.RollbackProposal(ctx, p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(p.WorktreePath, "new.txt")); err != nil {
		t.Fatal("discard lost user work")
	}
}

func TestActualDiffSecurityAndChangedReview(t *testing.T) {
	for _, path := range []string{"backend/internal/server/auth.go", "frontend/src/main/secretstore.ts"} {
		t.Run(path, func(t *testing.T) {
			s, p := fixture(t)
			s.ApproveProposal(context.Background(), p.ID)
			s.turnFinished("test-thread", false)
			full := filepath.Join(p.WorktreePath, path)
			os.MkdirAll(filepath.Dir(full), 0755)
			os.WriteFile(full, []byte("secret change"), 0644)
			p, err := s.CollectProposal(context.Background(), p.ID)
			if err == nil || p.Status != StatusBlockedSecurity {
				t.Fatalf("security bypass: %+v %v", p, err)
			}
		})
	}
	t.Run("changed after review", func(t *testing.T) {
		s, p := fixture(t)
		ctx := context.Background()
		s.ApproveProposal(ctx, p.ID)
		s.turnFinished("test-thread", false)
		path := filepath.Join(p.WorktreePath, "README.md")
		os.WriteFile(path, []byte("reviewed\n"), 0644)
		if _, err := s.CollectProposal(ctx, p.ID); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(path, []byte("changed again\n"), 0644)
		p, err := s.ActivateProposal(ctx, p.ID)
		if err == nil || p.Status != StatusFailed {
			t.Fatalf("stale review accepted: %+v %v", p, err)
		}
	})
}
