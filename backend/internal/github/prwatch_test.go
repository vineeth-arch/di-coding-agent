package github

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

const fakeWatchGH = `#!/bin/sh
{ for a in "$@"; do printf '%s\n' "$a"; done; echo ---; } >> "$GH_CONFIG_DIR/gh.log"
case "$*" in
"pr view --json"*) if [ -f "$GH_CONFIG_DIR/no-pr" ]; then echo 'no pull requests found for branch "feat"' >&2; exit 1; fi
  echo '{"number":3,"state":"OPEN","url":"https://github.com/o/r/pull/3"}' ;;
"pr view 3"*) echo '{"state":"OPEN","mergeable":"CONFLICTING","headRefOid":"abc","statusCheckRollup":[
  {"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"FAILURE","detailsUrl":"https://github.com/o/r/actions/runs/5/job/77"},
  {"__typename":"CheckRun","name":"lint","status":"IN_PROGRESS","conclusion":"","detailsUrl":"https://github.com/o/r/actions/runs/5/job/78"},
  {"__typename":"CheckRun","name":"ok","status":"COMPLETED","conclusion":"SUCCESS"},
  {"__typename":"StatusContext","context":"ci/ext","state":"ERROR","targetUrl":"https://ci.example/1"}]}' ;;
*"issues/3/comments"*) echo '[{"id":1,"body":"hi","author_association":"OWNER","user":{"login":"a","type":"User"}}]'; echo '[{"id":2,"body":"yo","author_association":"NONE","user":{"login":"b","type":"Bot"}}]' ;;
*"pulls/3/comments"*) echo '[{"id":1,"body":"nit","path":"x.go","line":4,"author_association":"MEMBER","user":{"login":"c","type":"User"}}]' ;;
*"pulls/3/reviews"*) echo '[{"id":9,"body":"","state":"CHANGES_REQUESTED","author_association":"COLLABORATOR","user":{"login":"d","type":"User"}},{"id":10,"body":"lgtm","state":"APPROVED","author_association":"OWNER","user":{"login":"a","type":"User"}},{"id":11,"body":"","state":"COMMENTED","author_association":"OWNER","user":{"login":"a","type":"User"}}]' ;;
"run view"*) printf 'boom ghp_abcdefghijklmnop1234\n' ;;
esac
`

func TestPullRequestWatchQueries(t *testing.T) {
	cfg := hermetic(t, fakeWatchGH)
	s, ctx := NewService(), context.Background()

	ref, err := s.CurrentPR(ctx, t.TempDir())
	if err != nil || ref != (PRRef{Repo: "o/r", Number: 3, URL: "https://github.com/o/r/pull/3", State: "OPEN"}) {
		t.Fatalf("ref = %+v, %v", ref, err)
	}
	status, err := s.PRStatus(ctx, "o/r", 3)
	if err != nil || status.Head != "abc" || status.Mergeable != "CONFLICTING" || !status.Running || len(status.Failed) != 2 ||
		status.Failed[0].Name != "test" || status.Failed[0].JobID != 77 || status.Failed[1].Name != "ci/ext" || status.Failed[1].JobID != 0 {
		t.Fatalf("status = %+v, %v", status, err)
	}
	feedback, err := s.PRFeedback(ctx, "o/r", 3)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, f := range feedback {
		ids = append(ids, f.ID)
	}
	if got := strings.Join(ids, " "); got != "comment:1 comment:2 line:1 review:9" {
		t.Fatalf("feedback = %s", got)
	}
	if feedback[1].Association != "NONE" || !feedback[1].Bot || feedback[2].Path != "x.go:4" || !feedback[3].ChangesRequested {
		t.Fatalf("feedback = %+v", feedback)
	}
	log, err := s.FailedLog(ctx, "o/r", 77)
	if err != nil || !strings.Contains(log, "boom") || strings.Contains(log, "ghp_abc") {
		t.Fatalf("log = %q, %v", log, err)
	}
	if got := readLog(t, cfg); !strings.Contains(got, "run view --repo github.com/o/r --job 77 --log-failed") {
		t.Fatalf("args = %s", got)
	}
}

// gh asks its default server unless it is told which one.
func TestPullRequestWatchAsksTheServerOfThePullRequest(t *testing.T) {
	cfg := hermetic(t, strings.ReplaceAll(fakeWatchGH, "https://github.com/", "https://git.corp.example/"))
	s, ctx := NewService(), context.Background()
	ref, err := s.CurrentPR(ctx, t.TempDir())
	if err != nil || ref.Repo != "git.corp.example/o/r" {
		t.Fatalf("ref = %+v, %v", ref, err)
	}
	if _, err := s.PRStatus(ctx, ref.Repo, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PRFeedback(ctx, ref.Repo, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := s.FailedLog(ctx, ref.Repo, 77); err != nil {
		t.Fatal(err)
	}
	log := readLog(t, cfg)
	if strings.Count(log, "--repo git.corp.example/o/r") != 2 || strings.Count(log, "--hostname git.corp.example") != 3 || strings.Contains(log, "github.com") {
		t.Fatalf("args = %s", log)
	}
	for _, repo := range []string{"-x/o/r", "a b/o/r", "h/o/r/x"} {
		if _, err := s.PRStatus(ctx, repo, 3); !errors.Is(err, ErrInvalidRepo) {
			t.Fatalf("%q was accepted: %v", repo, err)
		}
	}
}

func TestCurrentPRWithoutOne(t *testing.T) {
	cfg := hermetic(t, fakeWatchGH)
	writeFile(t, cfg+"/no-pr")
	if _, err := NewService().CurrentPR(context.Background(), t.TempDir()); !errors.Is(err, ErrNoPR) {
		t.Fatalf("err = %v", err)
	}
}

func writeFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}
