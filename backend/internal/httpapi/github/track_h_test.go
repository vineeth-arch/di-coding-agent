package github

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/projects"
)

const hermeticGH = `#!/bin/sh
{ for a in "$@"; do printf '%s\n' "$a"; done; echo ---; } >> "$GH_CONFIG_DIR/gh.log"
case "$1 $2" in
"issue list") echo '[{"number":7,"title":"Fix","state":"OPEN","url":"u","author":{"login":"a"},"labels":[],"assignees":[]}]' ;;
"issue view") echo '{"number":7,"title":"Fix","state":"OPEN","url":"u","body":"b","author":{"login":"a"},"labels":[],"assignees":[]}' ;;
"pr list") echo '[{"number":3,"title":"t","state":"OPEN","isDraft":true,"headRefName":"feat","baseRefName":"main","url":"u","author":{"login":"a"}}]' ;;
"pr create") echo "https://github.com/o/r/pull/9" ;;
"run list") echo '[{"databaseId":5,"status":"completed","conclusion":"failure","headBranch":"feat"}]' ;;
"repo view") echo '{"nameWithOwner":"o/r","defaultBranchRef":{"name":"main"}}' ;;
"api missing") echo "HTTP 404: Not Found" >&2; exit 1 ;;
"api loggedout") echo "run: gh auth login" >&2; exit 1 ;;
esac
`

func hermetic(t *testing.T) string {
	t.Helper()
	bin, tools, cfg := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(hermeticGH), 0o755); err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(git, filepath.Join(tools, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+tools)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GH_CONFIG_DIR", cfg)
	t.Setenv("GH_TOKEN", "invalid")
	t.Setenv("GH_HOST", "localhost.invalid")
	return cfg
}

type fakeProjects map[string]string

func (f fakeProjects) StartFolder(_ context.Context, id string) (*projects.StartFolder, error) {
	if id == "boom" {
		return nil, errors.New("db down")
	}
	if id == "gone" {
		return nil, fs.ErrNotExist
	}
	if p, ok := f[id]; ok {
		return &projects.StartFolder{Path: p}, nil
	}
	return nil, nil
}

func newHandler(t *testing.T) (*Handler, string) {
	t.Helper()
	cfg := hermetic(t)
	root, _ := filepath.EvalSymlinks(t.TempDir())
	work := filepath.Join(root, "r")
	for _, c := range [][]string{
		{"init", "-q", "-b", "main", work},
		{"-C", work, "-c", "user.email=a@b", "-c", "user.name=a", "commit", "-q", "--allow-empty", "-m", "i"},
	} {
		if out, err := exec.Command("git", c...).CombinedOutput(); err != nil {
			t.Fatal(err, string(out))
		}
	}
	h := NewHandler(nil)
	_ = cfg
	return h, work
}

func TestReadHandlers(t *testing.T) {
	hermetic(t)
	h := NewHandler(newService())
	if rec := call(h.Issues, "GET", "/x?repo=o/r&state=open&labels=bug,ui&limit=5", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"number":7`) {
		t.Fatalf("issues = %d %s", rec.Code, rec.Body)
	}
	if rec := call(h.Issue, "GET", "/x?repo=o/r&number=7", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"body":"b"`) {
		t.Fatalf("issue = %d %s", rec.Code, rec.Body)
	}
	if rec := call(h.Pulls, "GET", "/x?repo=o/r", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"isDraft":true`) {
		t.Fatalf("pulls = %d %s", rec.Code, rec.Body)
	}
	if rec := call(h.CreatePull, "POST", "/x", `{"repo":"o/r","title":"t","base":"main","head":"feat"}`); rec.Code != 200 || !strings.Contains(rec.Body.String(), "/pull/9") {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	if rec := call(h.ActionRuns, "GET", "/x?repo=o/r&branch=feat", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"conclusion":"failure"`) {
		t.Fatalf("runs = %d %s", rec.Code, rec.Body)
	}
}

func TestIssueToPRResolvesProjectAndDryRuns(t *testing.T) {
	h, work := newHandler(t)
	h = NewHandler(newService()).WithProjects(fakeProjects{"p1": work})
	rec := call(h.IssueToPR, "POST", "/x", `{"project":"p1","issue":7}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"dry_run":true`) || !strings.Contains(rec.Body.String(), "issue-7-fix") {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body)
	}
}

func TestStatusMapping(t *testing.T) {
	h, work := newHandler(t)
	h = NewHandler(newService())
	if rec := call(h.IssueToPR, "POST", "/x", `{"project":"p1","issue":7}`); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil projects = %d", rec.Code)
	}
	h.WithProjects(fakeProjects{"p1": work})
	cases := []struct {
		fn     http.HandlerFunc
		target string
		body   string
		ctype  string
		want   int
	}{
		{h.Issues, "/x?repo=--bad", "", "", 400},
		{h.Issues, "/x?repo=o/r&limit=abc", "", "", 400},
		{h.Issue, "/x?repo=o/r&number=0", "", "", 400},
		{h.ActionRuns, "/x?repo=o/r&branch=-x", "", "", 400},
		{h.ActionRuns, "/x?repo=o/r&branch=a&pr=3", "", "", 400},
		{h.CreatePull, "/x", `{"repo":"o/r","title":"t","base":"main","head":"a..b"}`, "application/json", 400},
		{h.CreatePull, "/x", `not json`, "application/json", 400},
		{h.CreatePull, "/x", `{"repo":"o/r","title":"t","base":"main","head":"x","extra":1}`, "application/json", 400},
		{h.CreatePull, "/x", `{"repo":"o/r","title":"t","base":"main","head":"x"}`, "text/plain", 415},
		{h.CreatePull, "/x", `{"repo":"o/r","title":"t","base":"main","head":"x"}`, "", 415},
		{h.IssueToPR, "/x", `{"project":"","issue":7}`, "application/json", 400},
		{h.IssueToPR, "/x", `{"project":"nope","issue":7}`, "application/json", 404},
		{h.IssueToPR, "/x", `{"project":"gone","issue":7}`, "application/json", 404},
		{h.IssueToPR, "/x", `{"project":"boom","issue":7}`, "application/json", 502},
		{h.IssueToPR, "/x", `{"project":"p1","issue":7,"dir":"/etc"}`, "application/json", 400},
		{h.OpenIssuePR, "/x", `{"project":"p1","issue":7}`, "application/json", 404},
	}
	for _, c := range cases {
		req := httptest.NewRequest("POST", c.target, strings.NewReader(c.body))
		if c.ctype != "" {
			req.Header.Set("Content-Type", c.ctype)
		}
		rec := httptest.NewRecorder()
		c.fn(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s %q = %d %s, want %d", c.target, c.body, rec.Code, rec.Body, c.want)
		}
	}
}

func TestWriteFailureMapping(t *testing.T) {
	for _, c := range []struct {
		err  error
		want int
	}{
		{context.DeadlineExceeded, 504}, {context.Canceled, 499}, {errNotLoggedIn(), 401}, {errNotFound(), 404},
	} {
		rec := httptest.NewRecorder()
		writeFailure(rec, c.err)
		if rec.Code != c.want {
			t.Errorf("%v = %d want %d", c.err, rec.Code, c.want)
		}
		if c.want == 499 && rec.Body.Len() != 0 {
			t.Errorf("499 has a body: %s", rec.Body)
		}
	}
}
