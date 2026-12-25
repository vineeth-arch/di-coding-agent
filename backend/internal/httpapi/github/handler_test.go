package github

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	githubcore "github.com/gluonfield/jaz/backend/internal/github"
)

const fakeGH = `#!/bin/sh
case "$1 $2" in
"api user") [ -f "$HOME/logged-out" ] && { echo "not logged in" >&2; exit 1; }; echo octo ;;
"api --paginate") echo '[{"id":1,"full_name":"octo/alpha","default_branch":"main","private":true,"html_url":"https://github.com/octo/alpha"}]'
  echo '[{"id":2,"full_name":"octo/beta","default_branch":"dev","archived":true,"html_url":"https://github.com/octo/beta"}]' ;;
"repo clone") git init -q "$4" && git -C "$4" remote add origin "https://github.com/$3.git" ;;
esac
`

func setup(t *testing.T) (*Handler, string) {
	t.Helper()
	bin, home := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fakeGH), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", home)
	return NewHandler(githubcore.NewService()), home
}

func call(fn http.HandlerFunc, method, target, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	fn(rec, req)
	return rec
}

func TestStatus(t *testing.T) {
	h, home := setup(t)
	if got := call(h.Status, "GET", "/v1/github/status", "").Body.String(); !strings.Contains(got, `"configured":true`) || !strings.Contains(got, `"github_login":"octo"`) || !strings.Contains(got, `"installations":[]`) {
		t.Fatalf("logged in status = %s", got)
	}
	if err := os.WriteFile(filepath.Join(home, "logged-out"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := call(h.Status, "GET", "/v1/github/status", "").Body.String(); !strings.Contains(got, `"configured":false`) || !strings.Contains(got, "gh auth login") {
		t.Fatalf("logged out status = %s", got)
	}
}

func TestReposPaginatesAndFilters(t *testing.T) {
	h, _ := setup(t)
	all := call(h.Repos, "GET", "/v1/github/repos", "").Body.String()
	if !strings.Contains(all, "octo/alpha") || !strings.Contains(all, "octo/beta") || !strings.Contains(all, `"user_linked":true`) {
		t.Fatalf("repos = %s", all)
	}
	if got := call(h.Repos, "GET", "/v1/github/repos?q=BET", "").Body.String(); strings.Contains(got, "alpha") || !strings.Contains(got, `"archived":true`) {
		t.Fatalf("filtered repos = %s", got)
	}
}

func TestCloneReusesMatchingCheckoutAndRejectsConflict(t *testing.T) {
	h, home := setup(t)
	dest := filepath.Join(home, "Vibe Code", "alpha")
	first := call(h.Clone, "POST", "/v1/github/clone", `{"full_name":"octo/alpha"}`)
	if first.Code != 200 || !strings.Contains(first.Body.String(), dest) {
		t.Fatalf("clone = %d %s", first.Code, first.Body)
	}
	if again := call(h.Clone, "POST", "/v1/github/clone", `{"full_name":"Octo/Alpha"}`); again.Code != 200 {
		t.Fatalf("existing match = %d %s", again.Code, again.Body)
	}
	if out, err := exec.Command("git", "-C", dest, "remote", "set-url", "origin", "https://github.com/other/alpha.git").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if conflict := call(h.Clone, "POST", "/v1/github/clone", `{"full_name":"octo/alpha"}`); conflict.Code != http.StatusConflict {
		t.Fatalf("conflict = %d %s", conflict.Code, conflict.Body)
	}
	for _, name := range []string{"../x", "-x/alpha", "octo/--upload-pack"} {
		if bad := call(h.Clone, "POST", "/v1/github/clone", `{"full_name":"`+name+`"}`); bad.Code != http.StatusBadRequest {
			t.Fatalf("%s: invalid = %d", name, bad.Code)
		}
	}
}
