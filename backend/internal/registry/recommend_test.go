package registry

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
)

// copyFixture copies testdata/projects/<name> into a temp dir. Fixture entries
// named dotgit and dotenv become .git and .env (a nested .git cannot be
// committed, and .env is gitignored).
func copyFixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("testdata", "projects", name)
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		parts := strings.Split(rel, string(filepath.Separator))
		for i, s := range parts {
			if s == "dotgit" || s == "dotenv" {
				parts[i] = "." + s[3:]
			}
		}
		target := filepath.Join(dst, filepath.Join(parts...))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func recByID(recs []Recommendation, id string) *Recommendation {
	for i := range recs {
		if recs[i].ID == id {
			return &recs[i]
		}
	}
	return nil
}

func ids(recs []Recommendation) []string {
	var out []string
	for _, r := range recs {
		out = append(out, r.ID)
	}
	return out
}

func TestNextjsPostgresStripe(t *testing.T) {
	dir := copyFixture(t, "nextjs-postgres-stripe")
	p := Profile(dir)
	if p.VCSHost != "github" {
		t.Fatalf("vcs host = %q", p.VCSHost)
	}
	recs := Recommend(p, nil)
	for _, id := range []string{"github", "postgres", "stripe", "playwright", "vercel"} {
		if recByID(recs, id) == nil {
			t.Fatalf("missing %s in %v", id, ids(recs))
		}
	}
	pg := recByID(recs, "postgres")
	if !strings.Contains(pg.Reason, "`pg` in package.json") || !strings.Contains(pg.Reason, "`image: postgres:16` in docker-compose.yml") {
		t.Fatalf("postgres reason: %s", pg.Reason)
	}
	if len(pg.Evidence) != 2 || pg.Transport != "local" {
		t.Fatalf("postgres rec: %+v", pg)
	}
	st := recByID(recs, "stripe")
	if !strings.Contains(st.Reason, "`stripe` in package.json") || !strings.Contains(st.Reason, "`STRIPE_SECRET_KEY` in .env.example") {
		t.Fatalf("stripe reason: %s", st.Reason)
	}
	if !strings.Contains(recByID(recs, "github").Reason, "github.com") {
		t.Fatalf("github reason: %s", recByID(recs, "github").Reason)
	}
	if !strings.Contains(recByID(recs, "playwright").Reason, "`next` in package.json") {
		t.Fatalf("playwright reason: %s", recByID(recs, "playwright").Reason)
	}
	if !strings.Contains(recByID(recs, "vercel").Reason, "vercel.json") {
		t.Fatalf("vercel reason: %s", recByID(recs, "vercel").Reason)
	}
	// Sorted by evidence count descending.
	for i := 1; i < len(recs); i++ {
		if len(recs[i-1].Evidence) < len(recs[i].Evidence) {
			t.Fatalf("not sorted by evidence: %v", ids(recs))
		}
	}
	for _, r := range recs {
		if r.AlreadyInstalled {
			t.Fatalf("%s should not be installed", r.ID)
		}
	}
	has := func(list []string, s string) bool {
		for _, x := range list {
			if x == s {
				return true
			}
		}
		return false
	}
	if !has(p.Languages, "TypeScript") || !has(p.Frameworks, "Next.js") || !has(p.Databases, "PostgreSQL") || !has(p.Payments, "Stripe") {
		t.Fatalf("profile: %+v", p)
	}
}

func TestGoServiceNoRecsWithoutRemote(t *testing.T) {
	dir := copyFixture(t, "go-service")
	p := Profile(dir)
	if len(p.Languages) != 1 || p.Languages[0] != "Go" {
		t.Fatalf("languages: %v", p.Languages)
	}
	if recs := Recommend(p, nil); len(recs) != 0 {
		t.Fatalf("expected none, got %v", ids(recs))
	}
}

func TestGoServiceWithGitHubRemote(t *testing.T) {
	dir := copyFixture(t, "go-service")
	writeFile(t, filepath.Join(dir, ".git", "config"), "[remote \"origin\"]\n\turl = git@github.com:acme/svc.git\n")
	recs := Recommend(Profile(dir), nil)
	if got := ids(recs); len(got) != 1 || got[0] != "github" {
		t.Fatalf("got %v", got)
	}
}

func TestGitConfigNeverLeaksURLCredentials(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".git", "config"), "[remote \"origin\"]\n\turl = https://user:TOKEN_SENTINEL@github.com/a/b.git\n")
	p := Profile(dir)
	if p.VCSHost != "github" {
		t.Fatalf("vcs: %q", p.VCSHost)
	}
	if strings.Contains(dump(p), "TOKEN_SENTINEL") {
		t.Fatal("remote credentials leaked into profile")
	}
}

func TestPythonFastAPISupabase(t *testing.T) {
	recs := Recommend(Profile(copyFixture(t, "python-fastapi-supabase")), nil)
	sb := recByID(recs, "supabase")
	if sb == nil {
		t.Fatalf("no supabase in %v", ids(recs))
	}
	if !strings.Contains(sb.Reason, "`supabase/`") {
		t.Fatalf("reason: %s", sb.Reason)
	}
	if recByID(recs, "playwright") != nil {
		t.Fatal("FastAPI alone should not trigger playwright")
	}
	p := Profile(copyFixture(t, "python-fastapi-supabase"))
	if len(p.Frameworks) != 1 || p.Frameworks[0] != "FastAPI" {
		t.Fatalf("frameworks: %v", p.Frameworks)
	}
}

func TestAlreadyInstalledAndOverlap(t *testing.T) {
	p := Profile(copyFixture(t, "nextjs-postgres-stripe"))
	recs := Recommend(p, []mcpconfig.Server{
		{Name: "My-GitHub", Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-github"}},
		{Name: "db", Command: "uvx", Args: []string{"NEON-mcp"}},
	})
	gh := recByID(recs, "github")
	if !gh.AlreadyInstalled {
		t.Fatal("github should be installed")
	}
	pg := recByID(recs, "postgres")
	if pg.AlreadyInstalled || pg.OverlapsWith != "db" {
		t.Fatalf("postgres: installed=%v overlap=%q", pg.AlreadyInstalled, pg.OverlapsWith)
	}
	// Command-only match, case-insensitive.
	recs = Recommend(p, []mcpconfig.Server{{Name: "x", Command: "/usr/bin/PLAYWRIGHT-mcp"}})
	if !recByID(recs, "playwright").AlreadyInstalled {
		t.Fatal("playwright should match by command")
	}
	recs = RecommendNames(p, []string{"GitHub"})
	if !recByID(recs, "github").AlreadyInstalled {
		t.Fatal("RecommendNames match failed")
	}
}

func dump(p ProjectProfile) string {
	var b strings.Builder
	b.WriteString(strings.Join(p.Languages, ","))
	b.WriteString(strings.Join(p.Frameworks, ","))
	b.WriteString(strings.Join(p.Databases, ","))
	b.WriteString(strings.Join(p.Cloud, ","))
	b.WriteString(strings.Join(p.Payments, ","))
	b.WriteString(strings.Join(p.Testing, ","))
	b.WriteString(p.VCSHost)
	for _, e := range p.Evidence {
		b.WriteString(e.Signal + e.File + e.Key)
	}
	return b.String()
}

func TestDotEnvNeverRead(t *testing.T) {
	dir := copyFixture(t, "nextjs-postgres-stripe")
	if _, err := os.Stat(filepath.Join(dir, ".env")); err != nil {
		t.Fatal("fixture .env missing")
	}
	p := Profile(dir)
	recs := Recommend(p, nil)
	all := dump(p)
	for _, r := range recs {
		all += r.Reason + strings.Join(r.Evidence, "|")
	}
	if strings.Contains(all, "SENTINEL_DOTENV_SECRET_42") || strings.Contains(all, "DB_PASSWORD") {
		t.Fatal(".env content leaked")
	}
	// .env.example: key names only, never values.
	if strings.Contains(all, "SENTINEL_EXAMPLE_VALUE") {
		t.Fatal(".env.example value leaked")
	}
	// A project whose only signal lives in .env produces nothing.
	d2 := t.TempDir()
	writeFile(t, filepath.Join(d2, ".env"), "STRIPE_SECRET_KEY=SENTINEL_DOTENV_SECRET_42\n")
	writeFile(t, filepath.Join(d2, ".env.local"), "SENTRY_DSN=x\n")
	if p2 := Profile(d2); len(p2.Evidence) != 0 {
		t.Fatalf("evidence from .env files: %+v", p2.Evidence)
	}
}

func TestDepthLimit(t *testing.T) {
	dir := t.TempDir()
	pkg := `{"dependencies":{"stripe":"1"}}`
	writeFile(t, filepath.Join(dir, "a", "b", "c", "package.json"), pkg)
	if p := Profile(dir); len(p.Payments) != 0 {
		t.Fatalf("depth 3 file was read: %+v", p)
	}
	writeFile(t, filepath.Join(dir, "a", "b", "package.json"), pkg)
	p := Profile(dir)
	if len(p.Payments) != 1 {
		t.Fatalf("depth 2 file not read: %+v", p)
	}
	if p.Evidence[0].File != filepath.Join("a", "b", "package.json") {
		t.Fatalf("evidence file: %q", p.Evidence[0].File)
	}
}

func TestSkippedDirs(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"node_modules", "vendor", "dist", "build"} {
		writeFile(t, filepath.Join(dir, d, "package.json"), `{"dependencies":{"stripe":"1"}}`)
	}
	writeFile(t, filepath.Join(dir, ".git", "HEAD"), "ref")
	writeFile(t, filepath.Join(dir, ".git", "package.json"), `{"dependencies":{"stripe":"1"}}`)
	if p := Profile(dir); len(p.Evidence) != 0 {
		t.Fatalf("skipped dirs read: %+v", p.Evidence)
	}
}

func TestSizeLimit(t *testing.T) {
	dir := t.TempDir()
	big := `{"dependencies":{"stripe":"1"},"pad":"` + strings.Repeat("x", maxProfileFileSize) + `"}`
	writeFile(t, filepath.Join(dir, "package.json"), big)
	if p := Profile(dir); len(p.Evidence) != 0 {
		t.Fatalf("oversize file parsed: %+v", p.Evidence)
	}
	writeFile(t, filepath.Join(dir, "package.json"), `{"dependencies":{"stripe":"1"}}`)
	if p := Profile(dir); len(p.Payments) != 1 {
		t.Fatalf("small file not parsed: %+v", p)
	}
}

func TestDeadline(t *testing.T) {
	dir := copyFixture(t, "nextjs-postgres-stripe")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := ProfileContext(ctx, dir)
	if !p.Truncated || len(p.Evidence) != 0 {
		t.Fatalf("canceled ctx: truncated=%v evidence=%d", p.Truncated, len(p.Evidence))
	}
	start := time.Now()
	p = profileWith(context.Background(), dir, profileLimits{maxDepth: 2, maxFileSize: maxProfileFileSize, deadline: time.Nanosecond})
	if !p.Truncated {
		t.Fatal("1ns deadline should truncate")
	}
	if time.Since(start) > time.Second {
		t.Fatal("deadline not honoured")
	}
	if Profile(dir).Truncated {
		t.Fatal("normal run truncated")
	}
}

func TestMissingDir(t *testing.T) {
	p := Profile(filepath.Join(t.TempDir(), "nope"))
	if len(p.Evidence) != 0 {
		t.Fatal("expected empty profile")
	}
}

const resolveBody = `{"servers":[{"server":{"name":"io.github.github/github-mcp-server","description":"GitHub","version":"1.0.0","remotes":[{"type":"streamable-http","url":"https://api.githubcopilot.com/mcp/"}]}}],"metadata":{"count":1}}`

func newResolveClient(t *testing.T, h http.HandlerFunc) *RemoteClient {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return NewRemoteClient(RemoteOptions{BaseURL: srv.URL, HTTPClient: srv.Client()})
}

func TestResolveAttachesEntry(t *testing.T) {
	var queries []string
	c := newResolveClient(t, func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.Query().Get("search"))
		_, _ = io.WriteString(w, resolveBody)
	})
	recs := []Recommendation{
		{ID: "github", registryName: "io.github.github/github-mcp-server", registryQuery: "github"},
		{ID: "other", registryName: "com.example/nothing", registryQuery: "nothing"},
		{ID: "noname"},
	}
	out := Resolve(context.Background(), c, recs)
	if out[0].Registry == nil || out[0].Registry.Name != "io.github.github/github-mcp-server" {
		t.Fatalf("not attached: %+v", out[0])
	}
	if out[1].Registry != nil || out[2].Registry != nil {
		t.Fatal("unexpected attachment")
	}
	if recs[0].Registry != nil {
		t.Fatal("input slice mutated")
	}
	if len(queries) != 2 {
		t.Fatalf("queries: %v", queries)
	}
}

func TestResolveFailureLeavesUnchanged(t *testing.T) {
	c := newResolveClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	recs := []Recommendation{{ID: "github", Reason: "r", registryName: "io.github.github/github-mcp-server", registryQuery: "github"}}
	out := Resolve(context.Background(), c, recs)
	if out[0].Registry != nil || out[0].Reason != "r" {
		t.Fatalf("changed on failure: %+v", out[0])
	}
	if got := Resolve(context.Background(), nil, recs); got[0].Registry != nil {
		t.Fatal("nil client should be a no-op")
	}
}

func TestResolveTimeout(t *testing.T) {
	release := make(chan struct{})
	c := newResolveClient(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	})
	defer close(release)
	old := resolveTimeout
	resolveTimeout = 50 * time.Millisecond
	defer func() { resolveTimeout = old }()
	start := time.Now()
	out := Resolve(context.Background(), c, []Recommendation{{ID: "github", registryName: "x", registryQuery: "github"}})
	if out[0].Registry != nil || time.Since(start) > 2*time.Second {
		t.Fatalf("timeout not honoured (%v)", time.Since(start))
	}
}
