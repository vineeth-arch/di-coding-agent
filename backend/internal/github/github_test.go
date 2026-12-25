package github

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fake gh logs every invocation (one arg per line, blank line between calls) to $FAKE_GH_LOG.
const fakeGH = `#!/bin/sh
{ for a in "$@"; do printf '%s\n' "$a"; done; echo ---; } >> "$FAKE_GH_LOG"
case "$1 $2" in
"issue list") echo '[{"number":7,"title":"Fix login","state":"OPEN","url":"https://github.com/o/r/issues/7","author":{"login":"a"},"labels":[{"name":"bug"}],"assignees":[],"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z"}]' ;;
"issue view") echo '{"number":7,"title":"Fix: Login (SSO) bug!!","state":"OPEN","url":"https://github.com/o/r/issues/7","body":"details","author":{"login":"a"},"labels":[],"assignees":[]}' ;;
"pr list") echo '[{"number":3,"title":"t","state":"OPEN","isDraft":true,"headRefName":"feat","baseRefName":"main","url":"u","author":{"login":"a"}}]' ;;
"pr create") echo "https://github.com/o/r/pull/9" ;;
"pr view") echo '{"headRefName":"feat"}' ;;
"run list") echo '[{"databaseId":55,"name":"CI","workflowName":"CI","status":"completed","conclusion":"success","headBranch":"feat","headSha":"abc","event":"push","url":"u"}]' ;;
"repo view") echo '{"nameWithOwner":"o/r","defaultBranchRef":{"name":"main"}}' ;;
"api fail") echo "boom ghp_abcdefghijklmnop1234 failed" >&2; exit 1 ;;
esac
`

func setup(t *testing.T) (*Service, string) {
	t.Helper()
	bin := t.TempDir()
	log := filepath.Join(t.TempDir(), "gh.log")
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fakeGH), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_GH_LOG", log)
	return NewService(), log
}

func calls(t *testing.T, log string) string {
	t.Helper()
	b, _ := os.ReadFile(log)
	return strings.ReplaceAll(string(b), "\n", " ")
}

func TestListAndViewIssues(t *testing.T) {
	s, log := setup(t)
	issues, err := s.ListIssues(context.Background(), "o/r", IssueFilter{State: "all", Labels: []string{"bug"}, Limit: 5})
	if err != nil || len(issues) != 1 || issues[0].Number != 7 || issues[0].Labels[0].Name != "bug" {
		t.Fatalf("issues = %+v, %v", issues, err)
	}
	for _, want := range []string{"issue list --repo o/r --state all --limit 5 --json", "--label=bug"} {
		if !strings.Contains(calls(t, log), want) {
			t.Fatalf("missing %q in %s", want, calls(t, log))
		}
	}
	issue, err := s.ViewIssue(context.Background(), "o/r", 7)
	if err != nil || issue.Body != "details" {
		t.Fatalf("view = %+v, %v", issue, err)
	}
}

func TestValidationRejectsFlagLikeInput(t *testing.T) {
	s, log := setup(t)
	ctx := context.Background()
	if _, err := s.ListIssues(ctx, "--x/y", IssueFilter{}); !errors.Is(err, ErrInvalidRepo) {
		t.Fatal(err)
	}
	if _, err := s.ListIssues(ctx, "o/r", IssueFilter{State: "--json"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	if _, err := s.ListIssues(ctx, "o/r", IssueFilter{Labels: []string{"-x"}}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	if _, err := s.ViewIssue(ctx, "o/r", 0); !errors.Is(err, ErrInvalidNumber) {
		t.Fatal(err)
	}
	if _, err := s.ListPRs(ctx, "o/r", PRFilter{Limit: 1000}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	for _, b := range []string{"", "-x", "a..b", "a b", "a\x01b", "a~b", "x.lock", "/a", "a//b", "a@{b"} {
		if _, err := s.BranchRuns(ctx, "o/r", b, 1); !errors.Is(err, ErrInvalidBranch) {
			t.Fatalf("branch %q: %v", b, err)
		}
		if _, err := s.CreatePR(ctx, CreatePRInput{Repo: "o/r", Title: "t", Base: "main", Head: b}); !errors.Is(err, ErrInvalidBranch) {
			t.Fatalf("head %q: %v", b, err)
		}
	}
	if _, err := s.CreatePR(ctx, CreatePRInput{Repo: "o/r", Title: "a\nb", Base: "main", Head: "x"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	if got := calls(t, log); got != "" {
		t.Fatalf("gh must not run on invalid input, got %s", got)
	}
}

func TestCreatePRDraftByDefault(t *testing.T) {
	s, log := setup(t)
	url, err := s.CreatePR(context.Background(), CreatePRInput{Repo: "o/r", Title: "-weird title", Body: "b", Base: "main", Head: "feat"})
	if err != nil || url != "https://github.com/o/r/pull/9" {
		t.Fatalf("%q %v", url, err)
	}
	got := calls(t, log)
	if !strings.Contains(got, "--draft") || !strings.Contains(got, "--title=-weird title") || !strings.Contains(got, "--base=main") {
		t.Fatalf("args = %s", got)
	}
	notDraft := false
	_, _ = s.CreatePR(context.Background(), CreatePRInput{Repo: "o/r", Title: "t", Base: "main", Head: "feat", Draft: &notDraft})
	if parts := strings.Split(calls(t, log), "---"); strings.Contains(parts[len(parts)-2], "--draft") {
		t.Fatalf("explicit non-draft still drafted: %s", parts[len(parts)-2])
	}
}

func TestRunsForBranchAndPR(t *testing.T) {
	s, log := setup(t)
	runs, err := s.PRRuns(context.Background(), "o/r", 3, 10)
	if err != nil || len(runs) != 1 || runs[0].Conclusion != "success" || runs[0].ID != 55 {
		t.Fatalf("%+v %v", runs, err)
	}
	if got := calls(t, log); !strings.Contains(got, "run list --repo o/r --branch=feat --limit 10") {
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

func gitRepoWithOrigin(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	bare, work := filepath.Join(root, "origin.git"), filepath.Join(root, "work")
	for _, c := range [][]string{
		{"init", "-q", "--bare", bare},
		{"init", "-q", work},
		{"-C", work, "remote", "add", "origin", bare},
		{"-C", work, "-c", "user.email=a@b", "-c", "user.name=a", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if out, err := exec.Command("git", c...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	return work
}

func TestIssueToPRDryRunThenExecute(t *testing.T) {
	s, log := setup(t)
	work := gitRepoWithOrigin(t)
	plan, err := s.IssueToPR(context.Background(), IssueToPRInput{Dir: work, Issue: 7})
	if err != nil {
		t.Fatal(err)
	}
	if !plan.DryRun || plan.Branch != "issue-7-fix-login-sso-bug" || plan.Title != "Fixes #7: Fix: Login (SSO) bug!!" ||
		!strings.Contains(plan.Body, "Closes #7") || !plan.Draft || plan.Base != "main" || plan.Pushed || plan.PRURL != "" {
		t.Fatalf("plan = %+v", plan)
	}
	if strings.Contains(calls(t, log), "pr create") {
		t.Fatal("dry run created a PR")
	}
	if out, _ := exec.Command("git", "-C", work, "branch", "--list", plan.Branch).Output(); len(out) != 0 {
		t.Fatal("dry run created a branch")
	}

	plan, err = s.IssueToPR(context.Background(), IssueToPRInput{Dir: work, Issue: 7, Execute: true})
	if err != nil || plan.DryRun || !plan.Pushed || plan.PRURL != "https://github.com/o/r/pull/9" {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	if out, _ := exec.Command("git", "-C", work, "ls-remote", "--heads", "origin", plan.Branch).Output(); len(out) == 0 {
		t.Fatal("branch not pushed")
	}
	if got := calls(t, log); strings.Contains(got, "merge") || !strings.Contains(got, "--draft") {
		t.Fatalf("args = %s", got)
	}
}

func TestIssueToPRRejectsBadDirAndNumber(t *testing.T) {
	s, _ := setup(t)
	if _, err := s.IssueToPR(context.Background(), IssueToPRInput{Dir: "rel", Issue: 1}); !errors.Is(err, ErrInvalidInput) {
		t.Fatal(err)
	}
	if _, err := s.IssueToPR(context.Background(), IssueToPRInput{Dir: t.TempDir(), Issue: -1}); !errors.Is(err, ErrInvalidNumber) {
		t.Fatal(err)
	}
}

func TestErrorsAreScrubbed(t *testing.T) {
	setup(t)
	_, err := gh(context.Background(), "api", "fail")
	if err == nil || strings.Contains(err.Error(), "ghp_abc") || !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("err = %v", err)
	}
}

func TestCancelKillsProcess(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := NewService().ListIssues(ctx, "o/r", IssueFilter{}); err == nil || time.Since(start) > 10*time.Second {
		t.Fatalf("err=%v elapsed=%v", err, time.Since(start))
	}
}
