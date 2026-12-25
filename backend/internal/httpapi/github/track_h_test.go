package github

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeGHFor(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	script := `#!/bin/sh
echo "$@" >> "$FAKE_GH_LOG"
case "$1 $2" in
"issue list") echo '[{"number":7,"title":"Fix","state":"OPEN","url":"u","author":{"login":"a"},"labels":[],"assignees":[]}]' ;;
"issue view") echo '{"number":7,"title":"Fix","state":"OPEN","url":"u","body":"b","author":{"login":"a"},"labels":[],"assignees":[]}' ;;
"pr list") echo '[{"number":3,"title":"t","state":"OPEN","isDraft":true,"headRefName":"feat","baseRefName":"main","url":"u","author":{"login":"a"}}]' ;;
"pr create") echo "https://github.com/o/r/pull/9" ;;
"run list") echo '[{"databaseId":5,"status":"completed","conclusion":"failure","headBranch":"feat"}]' ;;
"repo view") echo '{"nameWithOwner":"o/r","defaultBranchRef":{"name":"main"}}' ;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_GH_LOG", log)
	return log
}

func TestIssuesAndPullsHandlers(t *testing.T) {
	fakeGHFor(t)
	h, _ := setup(t)
	fakeGHFor(t) // setup replaced PATH's gh; put the track-h fake first again
	if rec := call(h.Issues, "GET", "/v1/github/issues?repo=o/r&state=open&labels=bug,ui&limit=5", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"number":7`) {
		t.Fatalf("issues = %d %s", rec.Code, rec.Body)
	}
	if rec := call(h.Issue, "GET", "/v1/github/issue?repo=o/r&number=7", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"body":"b"`) {
		t.Fatalf("issue = %d %s", rec.Code, rec.Body)
	}
	if rec := call(h.Pulls, "GET", "/v1/github/pulls?repo=o/r", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"isDraft":true`) {
		t.Fatalf("pulls = %d %s", rec.Code, rec.Body)
	}
	if rec := call(h.CreatePull, "POST", "/v1/github/pulls", `{"repo":"o/r","title":"t","base":"main","head":"feat"}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), "/pull/9") {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	if rec := call(h.ActionRuns, "GET", "/v1/github/actions/runs?repo=o/r&branch=feat", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"conclusion":"failure"`) {
		t.Fatalf("runs = %d %s", rec.Code, rec.Body)
	}
}

func TestIssueToPRHandlerDryRunDefault(t *testing.T) {
	log := fakeGHFor(t)
	h, _ := setup(t)
	log = fakeGHFor(t)
	rec := call(h.IssueToPR, "POST", "/v1/github/issue-pr", `{"dir":"`+t.TempDir()+`","issue":7}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"dry_run":true`) || !strings.Contains(rec.Body.String(), "issue-7-fix") {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body)
	}
	if b, _ := os.ReadFile(log); strings.Contains(string(b), "pr create") {
		t.Fatal("dry run opened a PR")
	}
}

func TestHandlersRejectBadInput(t *testing.T) {
	fakeGHFor(t)
	h, _ := setup(t)
	fakeGHFor(t)
	cases := []struct {
		fn     http.HandlerFunc
		method string
		target string
		body   string
	}{
		{h.Issues, "GET", "/x?repo=--bad", ""},
		{h.Issues, "GET", "/x?repo=o/r&limit=abc", ""},
		{h.Issue, "GET", "/x?repo=o/r&number=0", ""},
		{h.ActionRuns, "GET", "/x?repo=o/r&branch=-x", ""},
		{h.CreatePull, "POST", "/x", `{"repo":"o/r","title":"t","base":"main","head":"a..b"}`},
		{h.CreatePull, "POST", "/x", `not json`},
		{h.IssueToPR, "POST", "/x", `{"dir":"rel","issue":1}`},
	}
	for _, c := range cases {
		if rec := call(c.fn, c.method, c.target, c.body); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s %s = %d %s", c.method, c.target, rec.Code, rec.Body)
		}
	}
}
