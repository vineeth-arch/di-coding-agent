package github

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestListAndViewIssues(t *testing.T) {
	cfg := hermetic(t, fakeGH)
	s := NewService()
	issues, err := s.ListIssues(context.Background(), "o/r", IssueFilter{State: "all", Labels: []string{"bug"}, Limit: 5})
	if err != nil || len(issues) != 1 || issues[0].Number != 7 || issues[0].Labels[0].Name != "bug" {
		t.Fatalf("issues = %+v, %v", issues, err)
	}
	for _, want := range []string{"issue list --repo o/r --state all --limit 5 --json", "--label=bug"} {
		if !strings.Contains(readLog(t, cfg), want) {
			t.Fatalf("missing %q in %s", want, readLog(t, cfg))
		}
	}
	issue, err := s.ViewIssue(context.Background(), "o/r", 7)
	if err != nil || !strings.HasPrefix(issue.Body, "details") || strings.Contains(issue.Body, "ghp_abc") {
		t.Fatalf("view = %+v, %v", issue, err)
	}
}

func TestValidationTable(t *testing.T) {
	cfg := hermetic(t, fakeGH)
	s, ctx := NewService(), context.Background()
	long := strings.Repeat("a", 257)
	cases := []struct {
		name string
		call func() error
		want error
	}{
		{"flag-like repo", func() error { _, err := s.ListIssues(ctx, "--x/y", IssueFilter{}); return err }, ErrInvalidRepo},
		{"newline in repo", func() error { _, err := s.ListIssues(ctx, "o/r\n--json", IssueFilter{}); return err }, ErrInvalidRepo},
		{"dot repo", func() error { _, err := s.ListIssues(ctx, "o/..", IssueFilter{}); return err }, ErrInvalidRepo},
		{"bad state", func() error { _, err := s.ListIssues(ctx, "o/r", IssueFilter{State: "--json"}); return err }, ErrInvalidInput},
		{"flag label", func() error { _, err := s.ListIssues(ctx, "o/r", IssueFilter{Labels: []string{"-x"}}); return err }, ErrInvalidInput},
		{"too many labels", func() error { _, err := s.ListIssues(ctx, "o/r", IssueFilter{Labels: make([]string, 21)}); return err }, ErrInvalidInput},
		{"long label", func() error {
			_, err := s.ListIssues(ctx, "o/r", IssueFilter{Labels: []string{strings.Repeat("l", 51)}})
			return err
		}, ErrInvalidInput},
		{"zero number", func() error { _, err := s.ViewIssue(ctx, "o/r", 0); return err }, ErrInvalidNumber},
		{"big limit", func() error { _, err := s.ListPRs(ctx, "o/r", PRFilter{Limit: 1000}); return err }, ErrInvalidInput},
		{"NUL title", func() error {
			_, err := s.CreatePR(ctx, CreatePRInput{Repo: "o/r", Title: "a\x00b", Base: "main", Head: "x"})
			return err
		}, ErrInvalidInput},
		{"newline title", func() error {
			_, err := s.CreatePR(ctx, CreatePRInput{Repo: "o/r", Title: "a\nb", Base: "main", Head: "x"})
			return err
		}, ErrInvalidInput},
		{"long title", func() error {
			_, err := s.CreatePR(ctx, CreatePRInput{Repo: "o/r", Title: long, Base: "main", Head: "x"})
			return err
		}, ErrInvalidInput},
		{"bad utf8 title", func() error {
			_, err := s.CreatePR(ctx, CreatePRInput{Repo: "o/r", Title: "a\xffb", Base: "main", Head: "x"})
			return err
		}, ErrInvalidInput},
		{"huge body", func() error {
			_, err := s.CreatePR(ctx, CreatePRInput{Repo: "o/r", Title: "t", Body: strings.Repeat("b", 61<<10), Base: "main", Head: "x"})
			return err
		}, ErrInvalidInput},
		{"bad issue dir", func() error { _, err := s.Prepare(ctx, PrepareInput{Dir: "rel", Issue: 1}); return err }, ErrInvalidInput},
		{"bad issue number", func() error { _, err := s.Prepare(ctx, PrepareInput{Dir: t.TempDir(), Issue: -1}); return err }, ErrInvalidNumber},
		{"non-git dir", func() error { _, err := s.Prepare(ctx, PrepareInput{Dir: t.TempDir(), Issue: 1}); return err }, ErrInvalidInput},
	}
	for _, b := range []string{"", "-x", "a..b", "a b", "a\x01b", "a~b", "x.lock", "a.lock/b", "/a", "a//b", "a@{b", ".hidden", "a/.b", "end."} {
		b := b
		cases = append(cases,
			struct {
				name string
				call func() error
				want error
			}{"branch " + b, func() error { _, err := s.BranchRuns(ctx, "o/r", b, 1); return err }, ErrInvalidBranch},
			struct {
				name string
				call func() error
				want error
			}{"head " + b, func() error {
				_, err := s.CreatePR(ctx, CreatePRInput{Repo: "o/r", Title: "t", Base: "main", Head: b})
				return err
			}, ErrInvalidBranch})
	}
	for _, c := range cases {
		if err := c.call(); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v want %v", c.name, err, c.want)
		}
	}
	if got := readLog(t, cfg); got != "" {
		t.Fatalf("gh must not run on invalid input, got %s", got)
	}
}

func TestCreatePRDraftByDefaultAndLastLineURL(t *testing.T) {
	cfg := hermetic(t, fakeGH)
	s := NewService()
	url, err := s.CreatePR(context.Background(), CreatePRInput{Repo: "o/r", Title: "-weird title", Body: "b", Base: "main", Head: "feat"})
	if err != nil || url != "https://github.com/o/r/pull/9" {
		t.Fatalf("%q %v", url, err)
	}
	if got := readLog(t, cfg); !strings.Contains(got, "--draft") || !strings.Contains(got, "--title=-weird title") {
		t.Fatalf("args = %s", got)
	}
	notDraft := false
	if _, err := s.CreatePR(context.Background(), CreatePRInput{Repo: "o/r", Title: "t", Base: "main", Head: "feat", Draft: &notDraft}); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(readLog(t, cfg), "---")
	if strings.Contains(parts[len(parts)-2], "--draft") {
		t.Fatalf("explicit non-draft still drafted: %s", parts[len(parts)-2])
	}
	if err := os.WriteFile(filepath.Join(cfg, "bad-url"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreatePR(context.Background(), CreatePRInput{Repo: "o/r", Title: "t", Base: "main", Head: "feat"}); err == nil {
		t.Fatal("non-https output accepted")
	}
}

func TestRunsForBranchAndPR(t *testing.T) {
	cfg := hermetic(t, fakeGH)
	runs, err := NewService().PRRuns(context.Background(), "o/r", 3, 10)
	if err != nil || len(runs) != 1 || runs[0].Conclusion != "success" || runs[0].ID != 55 {
		t.Fatalf("%+v %v", runs, err)
	}
	if got := readLog(t, cfg); !strings.Contains(got, "run list --repo o/r --branch=feat --limit 10") {
		t.Fatalf("args = %s", got)
	}
}

func TestBranchName(t *testing.T) {
	if got := BranchName(7, "Fix: Login (SSO) bug!!"); got != "issue-7-fix-login-sso-bug" {
		t.Fatal(got)
	}
	if got := BranchName(7, "!!! ---"); got != "issue-7" {
		t.Fatal(got)
	}
	if got := BranchName(1, strings.Repeat("abc ", 30)); len(got) > 50 || strings.HasSuffix(got, "-") {
		t.Fatal(got)
	}
}

func TestPrepareDryRunLeavesEverythingAlone(t *testing.T) {
	cfg := hermetic(t, fakeGH)
	work := fixture(t)
	plan, err := NewService().Prepare(context.Background(), PrepareInput{Dir: work, Issue: 7})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.DryRun || plan.Branch != "issue-7-fix-login-sso-bug" || plan.Title != "Fixes #7: Fix: Login (SSO) bug!!" ||
		!strings.Contains(plan.Body, "Closes #7") || !plan.Draft || plan.Base != "main" ||
		plan.Worktree != filepath.Join(filepath.Dir(filepath.Dir(work)), "repos", ".worktrees", "r", plan.Branch) && !strings.Contains(plan.Worktree, "/.worktrees/r/issue-7-") {
		t.Fatalf("plan = %+v", plan)
	}
	if _, err := os.Stat(plan.Worktree); err == nil {
		t.Fatal("dry run created the worktree")
	}
	if strings.Contains(readLog(t, cfg), "pr create") {
		t.Fatal("dry run created a PR")
	}
}

func TestPrepareExecuteCreatesWorktreeWithoutTouchingCheckout(t *testing.T) {
	hermetic(t, fakeGH)
	work := fixture(t)
	hook := filepath.Join(work, ".git", "hooks", "post-checkout")
	marker := filepath.Join(t.TempDir(), "hook-ran")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	headBefore := gitOK(t, "-C", work, "rev-parse", "--abbrev-ref", "HEAD")
	plan, err := NewService().Prepare(context.Background(), PrepareInput{Dir: work, Issue: 7, Execute: true})
	if err != nil || plan.DryRun {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	if !strings.HasPrefix(plan.Worktree, filepath.Join(filepath.Dir(work), ".worktrees", "r")) {
		t.Fatalf("worktree path = %s", plan.Worktree)
	}
	if got := gitOK(t, "-C", plan.Worktree, "rev-parse", "--abbrev-ref", "HEAD"); got != plan.Branch {
		t.Fatalf("worktree on %s", got)
	}
	if got := gitOK(t, "-C", work, "rev-parse", "--abbrev-ref", "HEAD"); got != headBefore {
		t.Fatalf("user checkout moved from %s to %s", headBefore, got)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("repo hook ran")
	}
}

func TestPrepareRefusals(t *testing.T) {
	ctx := context.Background()
	t.Run("dirty tree", func(t *testing.T) {
		hermetic(t, fakeGH)
		work := fixture(t)
		if err := os.WriteFile(filepath.Join(work, "x.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := NewService().Prepare(ctx, PrepareInput{Dir: work, Issue: 7, Execute: true}); !errors.Is(err, ErrDirtyTree) {
			t.Fatal(err)
		}
	})
	t.Run("existing local branch", func(t *testing.T) {
		hermetic(t, fakeGH)
		work := fixture(t)
		gitOK(t, "-C", work, "branch", "issue-7-fix-login-sso-bug")
		if _, err := NewService().Prepare(ctx, PrepareInput{Dir: work, Issue: 7, Execute: true}); !errors.Is(err, ErrBranchExists) {
			t.Fatal(err)
		}
	})
	t.Run("existing remote branch", func(t *testing.T) {
		hermetic(t, fakeGH)
		work := fixture(t)
		gitOK(t, "-C", work, "push", "-q", "origin", "main:refs/heads/issue-7-fix-login-sso-bug")
		if _, err := NewService().Prepare(ctx, PrepareInput{Dir: work, Issue: 7, Execute: true}); !errors.Is(err, ErrBranchExists) {
			t.Fatal(err)
		}
	})
}

func TestOpenPRFlow(t *testing.T) {
	ctx := context.Background()
	prepared := func(t *testing.T) (*Service, string, string, IssuePRPlan) {
		cfg := hermetic(t, fakeGH)
		work := fixture(t)
		s := NewService()
		plan, err := s.Prepare(ctx, PrepareInput{Dir: work, Issue: 7, Execute: true})
		if err != nil {
			t.Fatal(err)
		}
		return s, cfg, work, plan
	}
	t.Run("no worktree", func(t *testing.T) {
		hermetic(t, fakeGH)
		if _, err := NewService().OpenPR(ctx, OpenPRInput{Dir: fixture(t), Issue: 7}); !errors.Is(err, ErrNoWorktree) {
			t.Fatal(err)
		}
	})
	t.Run("no commits ahead", func(t *testing.T) {
		s, cfg, work, _ := prepared(t)
		if _, err := s.OpenPR(ctx, OpenPRInput{Dir: work, Issue: 7}); !errors.Is(err, ErrNoCommits) {
			t.Fatal(err)
		}
		if strings.Contains(readLog(t, cfg), "pr create") {
			t.Fatal("PR created without commits")
		}
	})
	t.Run("pushes and opens a draft", func(t *testing.T) {
		s, cfg, work, plan := prepared(t)
		gitOK(t, "-C", plan.Worktree, "commit", "-q", "--allow-empty", "-m", "work")
		got, err := s.OpenPR(ctx, OpenPRInput{Dir: work, Issue: 7})
		if err != nil || !got.Pushed || got.Existing || got.PRURL != "https://github.com/o/r/pull/9" {
			t.Fatalf("%+v %v", got, err)
		}
		if gitOK(t, "-C", work, "ls-remote", "--heads", "origin", plan.Branch) == "" {
			t.Fatal("branch not pushed")
		}
		if log := readLog(t, cfg); !strings.Contains(log, "--draft") || strings.Contains(log, "merge") {
			t.Fatalf("args = %s", log)
		}
	})
	t.Run("skips creation when a PR is open", func(t *testing.T) {
		s, cfg, work, plan := prepared(t)
		gitOK(t, "-C", plan.Worktree, "commit", "-q", "--allow-empty", "-m", "work")
		if err := os.WriteFile(filepath.Join(cfg, "existing-pr"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := s.OpenPR(ctx, OpenPRInput{Dir: work, Issue: 7})
		if err != nil || !got.Existing || got.PRURL != "https://github.com/o/r/pull/3" || strings.Contains(readLog(t, cfg), "pr create") {
			t.Fatalf("%+v %v", got, err)
		}
	})
	t.Run("origin mismatch", func(t *testing.T) {
		s, _, work, plan := prepared(t)
		gitOK(t, "-C", plan.Worktree, "commit", "-q", "--allow-empty", "-m", "work")
		gitOK(t, "-C", work, "remote", "set-url", "origin", "https://github.com/evil/r.git")
		if _, err := s.OpenPR(ctx, OpenPRInput{Dir: work, Issue: 7}); !errors.Is(err, ErrRemoteMismatch) {
			t.Fatal(err)
		}
	})
}

func TestErrorsAreScrubbedClassifiedAndTruncated(t *testing.T) {
	hermetic(t, fakeGH)
	_, err := gh(context.Background(), "api", "fail")
	for _, leak := range []string{"ghp_abc", "hunter2", "dXNlcjpwYXNzd29yZA"} {
		if err == nil || strings.Contains(err.Error(), leak) {
			t.Fatalf("leaked %s: %v", leak, err)
		}
	}
	if _, err := gh(context.Background(), "api", "big"); err == nil || len(err.Error()) > 2200 {
		t.Fatalf("not truncated: %d", len(err.Error()))
	}
	if _, err := gh(context.Background(), "api", "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := gh(context.Background(), "api", "loggedout"); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatal(err)
	}
}

func TestChildEnvIsAllowlisted(t *testing.T) {
	cfg := hermetic(t, fakeGH)
	t.Setenv("AWS_SECRET_ACCESS_KEY", "shh")
	if _, err := NewService().ListIssues(context.Background(), "o/r", IssueFilter{}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(cfg, "env.txt"))
	env := string(b)
	for _, want := range []string{"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1", "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GH_TOKEN=invalid"} {
		if !strings.Contains(env, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(env, "AWS_SECRET") {
		t.Error("secret leaked into child env")
	}
}

func TestDeadlineIsReportedAsContextError(t *testing.T) {
	hermetic(t, "#!/bin/sh\nexec sleep 30\n", "sleep")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := NewService().ListIssues(ctx, "o/r", IssueFilter{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}
