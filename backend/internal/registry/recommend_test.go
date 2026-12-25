package registry

import (
	"context"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
	var mu sync.Mutex
	var queries []string
	c := newResolveClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.Query().Get("search"))
		mu.Unlock()
		_, _ = io.WriteString(w, resolveBody)
	})
	recs := []Recommendation{
		{ID: "github", registryName: "io.github.github/github-mcp-server"},
		{ID: "other", registryName: "com.example/nothing"},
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
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(queries)
	if !slices.Equal(queries, []string{"com.example/nothing", "io.github.github/github-mcp-server"}) {
		t.Fatalf("must search by full registry name, got %v", queries)
	}
}

func TestResolveFailureLeavesUnchanged(t *testing.T) {
	c := newResolveClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	recs := []Recommendation{{ID: "github", Reason: "r", registryName: "io.github.github/github-mcp-server"}}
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
	out := Resolve(context.Background(), c, []Recommendation{{ID: "github", registryName: "x"}})
	if out[0].Registry != nil || time.Since(start) > 2*time.Second {
		t.Fatalf("timeout not honoured (%v)", time.Since(start))
	}
}

func TestResolveSkipsEmptyRegistryName(t *testing.T) {
	calls := 0
	var mu sync.Mutex
	c := newResolveClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		_, _ = io.WriteString(w, resolveBody)
	})
	Resolve(context.Background(), c, []Recommendation{{ID: "postgres"}})
	mu.Lock()
	defer mu.Unlock()
	if calls != 0 {
		t.Fatalf("empty registryName must not be searched, got %d calls", calls)
	}
	if r := recByID(Recommend(Profile(copyFixture(t, "nextjs-postgres-stripe")), nil), "postgres"); r == nil || r.registryName != "" {
		t.Fatal("postgres rule must have no registry name")
	}
}

func TestInstalledMatchingWholeTokens(t *testing.T) {
	p := Profile(copyFixture(t, "nextjs-postgres-stripe"))
	p.Evidence = append(p.Evidence,
		Evidence{Signal: "neon", File: "x", Key: "k"}, Evidence{Signal: "linear", File: "x", Key: "k"})
	recs := Recommend(p, []mcpconfig.Server{{
		Name: "files", Command: "npx",
		Args: []string{"-y", "@modelcontextprotocol/server-filesystem", "/Users/neon/x", "/Users/me/linear-clone"},
		URL:  "https://mcp.github.example.com/linear",
	}})
	for _, id := range []string{"neon", "linear", "github"} {
		r := recByID(recs, id)
		if r == nil || r.AlreadyInstalled || r.OverlapsWith != "" {
			t.Fatalf("%s: false positive %+v", id, r)
		}
	}
	// Substring of a longer word is not a token match.
	recs = Recommend(p, []mcpconfig.Server{{Name: "neonatal-notes"}, {Name: "my-github-server"}})
	if recByID(recs, "neon").AlreadyInstalled {
		t.Fatal("neonatal must not match neon")
	}
	if !recByID(recs, "github").AlreadyInstalled {
		t.Fatal("my-github-server should match github")
	}
	// Overlap is also token based.
	recs = Recommend(p, []mcpconfig.Server{{Name: "files", Args: []string{"/srv/neon/data"}}})
	if recByID(recs, "postgres").OverlapsWith != "" {
		t.Fatal("path arg caused overlap")
	}
}

func TestDependencySectionsOnly(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "pyproject.toml"), `[project]
name = "stripe"
description = "uses redis maybe"
dependencies = [
  "fastapi[standard]>=0.1",
  "psycopg2-binary",
]
[tool.poetry.dependencies]
python = "^3.11"
Django = "^5"
[tool.other]
pymongo = "1"
`)
	writeFile(t, filepath.Join(dir, "Cargo.toml"), `[package]
name = "redis"
[dependencies]
axum = "0.7"
[dependencies.sentry]
version = "1"
`)
	writeFile(t, filepath.Join(dir, "go.mod"), `module github.com/stripe/stripe-go-wrapper

go 1.22

require (
	github.com/jackc/pgx/v5 v5.0.0
	github.com/getsentry/sentry-go v0.1.0 // indirect
)

require github.com/redis/go-redis/v9 v9.0.0
`)
	writeFile(t, filepath.Join(dir, "requirements.txt"), "# redis\n-r other.txt\nstripe==1.0\n")
	p := Profile(dir)
	for _, want := range []string{"PostgreSQL", "Redis"} {
		if !slices.Contains(p.Databases, want) {
			t.Fatalf("missing %s: %v", want, p.Databases)
		}
	}
	if slices.Contains(p.Databases, "MongoDB") {
		t.Fatal("tool.other section matched")
	}
	if !slices.Contains(p.Frameworks, "FastAPI") || !slices.Contains(p.Frameworks, "Django") || !slices.Contains(p.Frameworks, "Axum") {
		t.Fatalf("frameworks: %v", p.Frameworks)
	}
	// Sentry via [dependencies.sentry] yes; sentry-go is // indirect so no extra evidence for go.mod.
	for _, e := range p.Evidence {
		if e.File == "go.mod" && e.Signal == "sentry" {
			t.Fatal("indirect require matched")
		}
		if e.File == "Cargo.toml" && e.Signal == "redis" {
			t.Fatal("[package] name matched")
		}
		if e.File == "pyproject.toml" && (e.Signal == "stripe" || e.Signal == "redis") {
			t.Fatalf("non-dependency text matched: %+v", e)
		}
		if e.File == "go.mod" && e.Signal == "stripe" {
			t.Fatal("module line matched")
		}
	}
	if !slices.Contains(p.Payments, "Stripe") { // from requirements.txt
		t.Fatal("requirements.txt stripe missing")
	}
	var sentryCargo bool
	for _, e := range p.evidenceFor("sentry") {
		if e.File == "Cargo.toml" {
			sentryCargo = true
		}
	}
	if !sentryCargo {
		t.Fatal("[dependencies.sentry] not detected")
	}
}

func TestComposeExactImageNames(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "docker-compose.yml"), `services:
  exp:
    image: quay.io/prometheuscommunity/postgres-exporter:v0.15
  redisexp:
    image: oliver006/redis_exporter
  a:
    image: bitnami/postgresql:16
  b:
    image: "redis:7@sha256:abc"
  c:
    image: mariadb
`)
	p := Profile(dir)
	if !slices.Equal(p.Databases, []string{"MySQL", "PostgreSQL", "Redis"}) {
		t.Fatalf("databases: %v", p.Databases)
	}
	for _, e := range p.Evidence {
		if strings.Contains(e.Key, "exporter") {
			t.Fatalf("exporter matched: %+v", e)
		}
	}
}

func TestJiraWordBoundary(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "README.md"), "Tracking in Jiraiya module. Dijiraffe.")
	if len(Profile(dir).evidenceFor("jira")) != 0 {
		t.Fatal("jira matched inside a word")
	}
	writeFile(t, filepath.Join(dir, "README.md"), "See our Jira board.")
	if len(Profile(dir).evidenceFor("jira")) != 1 {
		t.Fatal("jira word missed")
	}
	writeFile(t, filepath.Join(dir, "README.md"), "https://acme.atlassian.net/browse/X-1")
	if len(Profile(dir).evidenceFor("jira")) != 1 {
		t.Fatal("atlassian.net missed")
	}
}

func TestGitRemoteHostParsing(t *testing.T) {
	cases := map[string]string{
		"git@github.com:acme/x.git":            "github",
		"ssh://git@github.com/acme/x.git":      "github",
		"https://user:tok@gitlab.com/a/b.git":  "gitlab",
		"https://bitbucket.org/a/b":            "bitbucket",
		"https://evil.example/github.com/a/b":  "",
		"https://notgithub.com/a/b":            "",
		"git@github.com.evil.io:a/b":           "",
		"https://github.com.evil.io/a/b":       "",
		"https://example.com/?next=github.com": "",
	}
	for url, want := range cases {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, ".git", "config"), "[remote \"origin\"]\n\turl = "+url+"\n")
		if got := Profile(dir).VCSHost; got != want {
			t.Errorf("%s: host %q want %q", url, got, want)
		}
	}
}

func TestLineLoopsHonourDeadline(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "docker-compose.yml"), "services:\n  a:\n    image: postgres:16\n")
	writeFile(t, filepath.Join(dir, ".env.example"), "STRIPE_KEY=\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := &scanner{ctx: ctx, root: dir, lim: profileLimits{maxDepth: 2, maxFileSize: maxProfileFileSize}, seen: map[Evidence]bool{}, perSigFile: map[string]bool{}}
	s.compose("docker-compose.yml")
	s.envKeys(".env.example")
	if len(s.p.Evidence) != 0 || !s.truncated {
		t.Fatalf("line loops ignored cancelled ctx: %+v truncated=%v", s.p.Evidence, s.truncated)
	}
}
