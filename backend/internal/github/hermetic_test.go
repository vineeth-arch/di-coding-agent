package github

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fake gh. State lives under $GH_CONFIG_DIR because the service passes gh an allowlisted env.
const fakeGH = `#!/bin/sh
{ for a in "$@"; do printf '%s\n' "$a"; done; echo ---; } >> "$GH_CONFIG_DIR/gh.log"
/usr/bin/env > "$GH_CONFIG_DIR/env.txt"
case "$1 $2" in
"issue list") echo '[{"number":7,"title":"Fix login","state":"OPEN","url":"https://github.com/o/r/issues/7","author":{"login":"a"},"labels":[{"name":"bug"}],"assignees":[],"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-02T00:00:00Z"}]' ;;
"issue view") echo '{"number":7,"title":"Fix: Login (SSO) bug!!","state":"OPEN","url":"https://github.com/o/r/issues/7","body":"details ghp_abcdefghijklmnop1234","author":{"login":"a"},"labels":[],"assignees":[]}' ;;
"pr list") case "$*" in
  *--head=*) if [ -f "$GH_CONFIG_DIR/existing-pr" ]; then echo '[{"number":3,"url":"https://github.com/o/r/pull/3"}]'; else echo '[]'; fi ;;
  *) echo '[{"number":3,"title":"t","state":"OPEN","isDraft":true,"headRefName":"feat","baseRefName":"main","url":"u","author":{"login":"a"}}]' ;;
  esac ;;
"pr create") if [ -f "$GH_CONFIG_DIR/bad-url" ]; then echo "warning: nothing"; else echo "Creating pull request"; echo "https://github.com/o/r/pull/9"; fi ;;
"pr view") echo '{"headRefName":"feat"}' ;;
"run list") echo '[{"databaseId":55,"name":"CI","workflowName":"CI","status":"completed","conclusion":"success","headBranch":"feat","headSha":"abc","event":"push","url":"u"}]' ;;
"repo view") echo '{"nameWithOwner":"o/r","defaultBranchRef":{"name":"main"}}' ;;
"api fail") echo "boom ghp_abcdefghijklmnop1234 https://bob:hunter2@github.com/x Authorization: Basic dXNlcjpwYXNzd29yZA== failed" >&2; exit 1 ;;
"api big") head -c 5000 /dev/zero | tr '\0' 'x' >&2; exit 1 ;;
"api missing") echo "GraphQL: Could not resolve to a Repository" >&2; exit 1 ;;
"api loggedout") echo "To get started with GitHub CLI, please run:  gh auth login" >&2; exit 1 ;;
esac
`

// hermetic isolates a test from the real gh, git config, credentials and network. It returns
// GH_CONFIG_DIR, where the fake gh keeps its log and markers.
func hermetic(t *testing.T, script string, tools ...string) string {
	t.Helper()
	bin, toolDir, cfg := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range append([]string{"git"}, tools...) {
		real, err := exec.LookPath(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, filepath.Join(toolDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+toolDir)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GH_CONFIG_DIR", cfg)
	t.Setenv("GH_TOKEN", "invalid")
	t.Setenv("GH_HOST", "localhost.invalid")
	return cfg
}

func gitOK(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-c", "user.email=a@b", "-c", "user.name=a", "-c", "init.defaultBranch=main"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// fixture returns a clone whose origin is <root>/o/r.git (so the URL matches the gh repo o/r).
func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	root, _ = filepath.EvalSymlinks(root)
	bare, work := filepath.Join(root, "o", "r.git"), filepath.Join(root, "repos", "r")
	gitOK(t, "init", "-q", "--bare", "-b", "main", bare)
	gitOK(t, "init", "-q", "-b", "main", work)
	gitOK(t, "-C", work, "remote", "add", "origin", bare)
	gitOK(t, "-C", work, "commit", "-q", "--allow-empty", "-m", "init")
	gitOK(t, "-C", work, "push", "-q", "origin", "main")
	return work
}

func readLog(t *testing.T, cfg string) string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(cfg, "gh.log"))
	return strings.ReplaceAll(string(b), "\n", " ")
}
