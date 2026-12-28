package committext

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type agent struct {
	reply string
	asked []acp.UtilityPromptRequest
}

func (a *agent) RunUtilityPrompt(_ context.Context, req acp.UtilityPromptRequest) (string, error) {
	a.asked = append(a.asked, req)
	return a.reply, nil
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s", args, out)
	}
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func repo(t *testing.T) string {
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "app.go", "package app\n")
	write(t, dir, "server.key", "old\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "first")
	return dir
}

func thread(dir string) storage.Session {
	return storage.Session{
		ID:            "s1",
		ModelProvider: "anthropic",
		Model:         "some/model",
		RuntimeRef:    &storage.RuntimeRef{Agent: "claude", Cwd: dir},
	}
}

const reply = "```json\n{\"title\":\"Add greeting\",\"body\":\"Says hello.\"}\n```"

func TestWriteDraftsFromTheDiffThroughTheThreadsOwnAgent(t *testing.T) {
	dir := repo(t)
	write(t, dir, "app.go", "package app\n\nconst greeting = \"hello\"\n")
	write(t, dir, "sub/new.go", "package sub // untracked\n")
	a := &agent{reply: reply}
	draft, err := Write(context.Background(), a, thread(filepath.Join(dir, "sub")), Commit)
	if err != nil {
		t.Fatal(err)
	}
	if draft != (Draft{Title: "Add greeting", Body: "Says hello."}) {
		t.Fatalf("draft = %+v", draft)
	}
	req := a.asked[0]
	if req.ACPAgent != "claude" || !req.NoTools || req.ModelProvider != "anthropic" || req.Model != "some/model" || req.SessionID != "s1" {
		t.Fatalf("request = %+v", req)
	}
	if strings.HasPrefix(req.Directory, dir) {
		t.Fatalf("the agent must not run inside the repository, ran in %s", req.Directory)
	}
	for _, want := range []string{"+const greeting", "+package sub // untracked", "untrusted"} {
		if !strings.Contains(req.Message, want) {
			t.Fatalf("prompt misses %q:\n%s", want, req.Message)
		}
	}
}

func TestWriteKeepsSecretsOutOfThePrompt(t *testing.T) {
	dir := repo(t)
	for _, name := range []string{".env", "web/.env.local", "cert.pem", "server.key", ".secrets", "id_rsa.pub", "aws/credentials", "client_credentials.json",
		".npmrc", "web/.pypirc", ".pgpass", "sign.p12", "sign.pfx", "release.jks", "release.keystore", "putty.ppk", "id_ecdsa", "id_dsa"} {
		write(t, dir, name, "hunter-two-"+name+"\n")
	}
	// An untracked link must show its target's name, not its content.
	if err := os.Symlink(".env", filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "config.go", "var k = \"sk-abcdefghijklmnop1234\"\n")
	write(t, dir, "credentials.go", "package app // keeps source\n")
	a := &agent{reply: reply}
	draft, err := Write(context.Background(), a, thread(dir), Commit)
	if err != nil {
		t.Fatal(err)
	}
	prompt := a.asked[0].Message
	if strings.Contains(prompt, "hunter-two") || strings.Contains(prompt, "sk-abcdefghijklmnop1234") {
		t.Fatalf("secret reached the prompt:\n%s", prompt)
	}
	if !strings.Contains(prompt, "[REDACTED]") || !strings.Contains(prompt, "keeps source") {
		t.Fatalf("prompt:\n%s", prompt)
	}
	if !strings.Contains(draft.Note, "secrets: 18") {
		t.Fatalf("note = %q", draft.Note)
	}
}

func TestWriteCutsAHugeDiffAndSaysSo(t *testing.T) {
	dir := repo(t)
	write(t, dir, "big.txt", strings.Repeat("a line of text\n", 100_000))
	a := &agent{reply: reply}
	draft, err := Write(context.Background(), a, thread(dir), Commit)
	if err != nil {
		t.Fatal(err)
	}
	if prompt := a.asked[0].Message; len(prompt) > maxDiffBytes+2000 || !strings.Contains(prompt, "[diff cut") {
		t.Fatalf("prompt is %d bytes", len(prompt))
	}
	if !strings.Contains(draft.Note, "first part") {
		t.Fatalf("note = %q", draft.Note)
	}
}

func TestWriteDescribesTheWholeBranchForAPullRequest(t *testing.T) {
	origin, dir := repo(t), t.TempDir()
	git(t, origin, "clone", "-q", origin, dir)
	git(t, dir, "checkout", "-qb", "feature")
	write(t, dir, "committed.go", "package app // committed on the branch\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "work")
	write(t, dir, "pending.go", "package app // not committed yet\n")
	a := &agent{reply: reply}
	if _, err := Write(context.Background(), a, thread(dir), PullRequest); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"committed on the branch", "not committed yet", "pull request"} {
		if !strings.Contains(a.asked[0].Message, want) {
			t.Fatalf("prompt misses %q:\n%s", want, a.asked[0].Message)
		}
	}
}

func TestWriteRefusesWithoutStartingAnAgent(t *testing.T) {
	clean := repo(t)
	onlySecrets := repo(t)
	write(t, onlySecrets, ".env", "A=1\n")
	dirty := repo(t)
	write(t, dirty, "app.go", "package changed\n")
	noAgent := thread(dirty)
	noAgent.RuntimeRef.Agent, noAgent.ModelProvider = "", ""
	cloudKey := thread(dirty)
	cloudKey.RuntimeRef.CloudCredentialProfileID = "acp:claude"
	otherAgent := thread(dirty)
	otherAgent.RuntimeRef.Agent = "codex"
	for name, session := range map[string]storage.Session{
		"no changes":        thread(clean),
		"only secret files": thread(onlySecrets),
		"not a repository":  thread(t.TempDir()),
		"no directory":      thread(""),
		"no agent":          noAgent,
		"agent with tools":  otherAgent,
		"cloud credential":  cloudKey,
	} {
		a := &agent{reply: reply}
		_, err := Write(context.Background(), a, session, Commit)
		var refusal Refusal
		if !errors.As(err, &refusal) || len(a.asked) != 0 {
			t.Fatalf("%s: err = %v, agent runs = %d", name, err, len(a.asked))
		}
	}
}

func TestWriteRejectsAReplyThatIsNotADraft(t *testing.T) {
	dir := repo(t)
	write(t, dir, "app.go", "package changed\n")
	if _, err := Write(context.Background(), &agent{reply: "I cannot."}, thread(dir), Commit); err == nil {
		t.Fatal("want an error")
	}
}
