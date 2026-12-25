package registry

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Project profiling is strictly read-only: it parses a handful of well-known
// manifest files and never executes anything. .env files are never opened;
// only .env.example style templates are read, and only their key names are
// kept.

const (
	maxProfileDepth    = 2
	maxProfileFileSize = 1 << 20 // 1 MB
	profileDeadline    = 2 * time.Second
	maxHintBytes       = 64 << 10 // README/docs hints only need the head of the file
)

// Evidence records which file (and key inside it) produced a signal. An empty
// Key means the file or directory itself is the evidence.
type Evidence struct {
	Signal string `json:"signal"`
	File   string `json:"file"`
	Key    string `json:"key,omitempty"`
}

// Describe renders the evidence for a human, e.g. "`pg` in package.json".
func (e Evidence) Describe() string {
	if e.Key == "" {
		return "`" + e.File + "`"
	}
	return "`" + e.Key + "` in " + e.File
}

// ProjectProfile is what DI learned about a project directory.
type ProjectProfile struct {
	Languages  []string   `json:"languages"`
	Frameworks []string   `json:"frameworks"`
	Databases  []string   `json:"databases"`
	Cloud      []string   `json:"cloud"`
	Payments   []string   `json:"payments"`
	Testing    []string   `json:"testing"`
	Services   []string   `json:"services"` // observability, design, project management
	VCSHost    string     `json:"vcs_host,omitempty"`
	Evidence   []Evidence `json:"evidence"`
	// Truncated is set when the deadline or context ended the scan early.
	Truncated bool `json:"truncated,omitempty"`
}

func (p ProjectProfile) evidenceFor(signal string) []Evidence {
	var out []Evidence
	for _, e := range p.Evidence {
		if e.Signal == signal {
			out = append(out, e)
		}
	}
	return out
}

type profileLimits struct {
	maxDepth    int
	maxFileSize int64
	deadline    time.Duration
}

type category int

const (
	catLanguage category = iota
	catFramework
	catDatabase
	catCloud
	catPayments
	catTesting
	catService
)

// sig is one detected signal: which profile list it lands in, its display
// name, and the stable key the recommendation rules match on.
type sig struct {
	cat     category
	display string
	signal  string
}

var (
	sPostgres = sig{catDatabase, "PostgreSQL", "postgres"}
	sMySQL    = sig{catDatabase, "MySQL", "mysql"}
	sRedis    = sig{catDatabase, "Redis", "redis"}
	sMongo    = sig{catDatabase, "MongoDB", "mongo"}
	sSQLite   = sig{catDatabase, "SQLite", "sqlite"}
	sSupabase = sig{catCloud, "Supabase", "supabase"}
	sNeon     = sig{catCloud, "Neon", "neon"}
	sVercel   = sig{catCloud, "Vercel", "vercel"}
	sNetlify  = sig{catCloud, "Netlify", "netlify"}
	sCF       = sig{catCloud, "Cloudflare", "cloudflare"}
	sFirebase = sig{catCloud, "Firebase", "firebase"}
	sStripe   = sig{catPayments, "Stripe", "stripe"}
	sPW       = sig{catTesting, "Playwright", "playwright"}
	sSentry   = sig{catService, "Sentry", "sentry"}
	sFigma    = sig{catService, "Figma", "figma"}
	sLinear   = sig{catService, "Linear", "linear"}
	sJira     = sig{catService, "Jira", "jira"}
	sWeb      = sig{catFramework, "", "web"} // hidden marker: project renders a web UI
)

func fw(name string) sig { return sig{catFramework, name, "framework:" + strings.ToLower(name)} }

var jsDeps = map[string][]sig{
	"next":                     {fw("Next.js"), sWeb},
	"react":                    {fw("React"), sWeb},
	"vue":                      {fw("Vue"), sWeb},
	"nuxt":                     {fw("Nuxt"), sWeb},
	"svelte":                   {fw("Svelte"), sWeb},
	"@sveltejs/kit":            {fw("SvelteKit"), sWeb},
	"@angular/core":            {fw("Angular"), sWeb},
	"astro":                    {fw("Astro"), sWeb},
	"@remix-run/react":         {fw("Remix"), sWeb},
	"express":                  {fw("Express")},
	"@nestjs/core":             {fw("NestJS")},
	"pg":                       {sPostgres},
	"postgres":                 {sPostgres},
	"@neondatabase/serverless": {sPostgres, sNeon},
	"mysql2":                   {sMySQL},
	"redis":                    {sRedis},
	"ioredis":                  {sRedis},
	"mongodb":                  {sMongo},
	"mongoose":                 {sMongo},
	"@supabase/supabase-js":    {sSupabase},
	"stripe":                   {sStripe},
	"@stripe/stripe-js":        {sStripe},
	"playwright":               {sPW},
	"@playwright/test":         {sPW},
	"firebase":                 {sFirebase},
	"firebase-admin":           {sFirebase},
	"wrangler":                 {sCF},
	"@linear/sdk":              {sLinear},
}

var jsPrefixes = []struct {
	prefix string
	sigs   []sig
}{
	{"@sentry/", []sig{sSentry}},
	{"@vercel/", []sig{sVercel}},
	{"@cloudflare/", []sig{sCF}},
	{"@neondatabase/", []sig{sNeon}},
}

var pyDeps = map[string][]sig{
	"django":            {fw("Django"), sWeb},
	"fastapi":           {fw("FastAPI")},
	"flask":             {fw("Flask")},
	"psycopg":           {sPostgres},
	"psycopg2":          {sPostgres},
	"psycopg2-binary":   {sPostgres},
	"asyncpg":           {sPostgres},
	"pymysql":           {sMySQL},
	"mysqlclient":       {sMySQL},
	"redis":             {sRedis},
	"pymongo":           {sMongo},
	"motor":             {sMongo},
	"supabase":          {sSupabase},
	"stripe":            {sStripe},
	"sentry-sdk":        {sSentry},
	"playwright":        {sPW},
	"pytest-playwright": {sPW},
}

var goDeps = map[string][]sig{
	"github.com/jackc/pgx":                          {sPostgres},
	"github.com/lib/pq":                             {sPostgres},
	"github.com/go-sql-driver/mysql":                {sMySQL},
	"github.com/redis/go-redis":                     {sRedis},
	"github.com/go-redis/redis":                     {sRedis},
	"go.mongodb.org/mongo-driver":                   {sMongo},
	"github.com/stripe/stripe-go":                   {sStripe},
	"github.com/getsentry/sentry-go":                {sSentry},
	"github.com/playwright-community/playwright-go": {sPW},
	"github.com/gin-gonic/gin":                      {fw("Gin")},
	"github.com/labstack/echo":                      {fw("Echo")},
	"github.com/gofiber/fiber":                      {fw("Fiber")},
}

var cargoDeps = map[string][]sig{
	"axum":           {fw("Axum")},
	"actix-web":      {fw("Actix Web")},
	"rocket":         {fw("Rocket")},
	"tokio-postgres": {sPostgres},
	"postgres":       {sPostgres},
	"redis":          {sRedis},
	"mongodb":        {sMongo},
	"async-stripe":   {sStripe},
	"sentry":         {sSentry},
}

var gemDeps = map[string][]sig{
	"rails":                  {fw("Rails"), sWeb},
	"sinatra":                {fw("Sinatra")},
	"pg":                     {sPostgres},
	"mysql2":                 {sMySQL},
	"redis":                  {sRedis},
	"mongoid":                {sMongo},
	"stripe":                 {sStripe},
	"sentry-ruby":            {sSentry},
	"playwright-ruby-client": {sPW},
}

var composerDeps = map[string][]sig{
	"laravel/framework":        {fw("Laravel"), sWeb},
	"symfony/framework-bundle": {fw("Symfony"), sWeb},
	"stripe/stripe-php":        {sStripe},
	"sentry/sentry-laravel":    {sSentry},
	"sentry/sentry-php":        {sSentry},
}

// presenceFiles are detected by file name alone.
var presenceFiles = map[string][]sig{
	"vercel.json":    {sVercel},
	"netlify.toml":   {sNetlify},
	"wrangler.toml":  {sCF},
	"wrangler.json":  {sCF},
	"wrangler.jsonc": {sCF},
	"firebase.json":  {sFirebase},
}

var envKeyRules = []struct {
	match func(string) bool
	sig   sig
}{
	{func(k string) bool { return strings.HasPrefix(k, "STRIPE_") || strings.Contains(k, "_STRIPE_") }, sStripe},
	{func(k string) bool { return strings.Contains(k, "SUPABASE") }, sSupabase},
	{func(k string) bool { return strings.Contains(k, "NEON") }, sNeon},
	{func(k string) bool { return strings.HasPrefix(k, "SENTRY_") || strings.Contains(k, "_SENTRY_") }, sSentry},
	{func(k string) bool {
		return strings.HasPrefix(k, "POSTGRES") || k == "PGHOST" || k == "PGUSER" || k == "PGDATABASE"
	}, sPostgres},
	{func(k string) bool { return strings.HasPrefix(k, "MYSQL_") }, sMySQL},
	{func(k string) bool { return strings.HasPrefix(k, "REDIS_") }, sRedis},
	{func(k string) bool { return strings.HasPrefix(k, "MONGO") }, sMongo},
	{func(k string) bool { return strings.HasPrefix(k, "VERCEL_") }, sVercel},
	{func(k string) bool { return strings.HasPrefix(k, "CLOUDFLARE_") }, sCF},
	{func(k string) bool { return strings.HasPrefix(k, "FIREBASE_") }, sFirebase},
	{func(k string) bool { return strings.HasPrefix(k, "LINEAR_") }, sLinear},
	{func(k string) bool { return strings.HasPrefix(k, "FIGMA_") }, sFigma},
	{func(k string) bool { return strings.HasPrefix(k, "JIRA_") }, sJira},
}

var skipDirs = map[string]bool{
	"node_modules": true, ".git": true, "vendor": true, "dist": true, "build": true,
	".venv": true, "venv": true, "target": true, "__pycache__": true, ".next": true,
}

var (
	tokenRe    = regexp.MustCompile(`[A-Za-z0-9_.\-/@]+`)
	envKeyRe   = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)
	prismaProv = regexp.MustCompile(`provider\s*=\s*"(postgresql|postgres|mysql|mongodb|sqlite)"`)
	gitURLRe   = regexp.MustCompile(`(?m)^\s*url\s*=\s*(\S+)`)
)

// Profile inspects projectDir with default limits (depth 2, 1 MB per file,
// 2 s overall). It never fails: a missing directory yields an empty profile.
func Profile(projectDir string) ProjectProfile {
	return ProfileContext(context.Background(), projectDir)
}

// ProfileContext is Profile with a caller context; cancelling it truncates the scan.
func ProfileContext(ctx context.Context, projectDir string) ProjectProfile {
	return profileWith(ctx, projectDir, profileLimits{maxDepth: maxProfileDepth, maxFileSize: maxProfileFileSize, deadline: profileDeadline})
}

type scanner struct {
	ctx        context.Context
	root       string
	lim        profileLimits
	p          ProjectProfile
	seen       map[Evidence]bool
	perSigFile map[string]bool
	truncated  bool
}

func profileWith(ctx context.Context, projectDir string, lim profileLimits) ProjectProfile {
	ctx, cancel := context.WithTimeout(ctx, lim.deadline)
	defer cancel()
	s := &scanner{ctx: ctx, root: projectDir, lim: lim, seen: map[Evidence]bool{}, perSigFile: map[string]bool{}}
	s.walk("", 0)
	if !s.truncated {
		s.readGitConfig()
	}
	s.p.Truncated = s.truncated
	s.finish()
	return s.p
}

func (s *scanner) expired() bool {
	if s.ctx.Err() != nil {
		s.truncated = true
	}
	return s.truncated
}

func (s *scanner) add(sg sig, file, key string) {
	ev := Evidence{Signal: sg.signal, File: filepath.ToSlash(file), Key: key}
	if s.seen[ev] {
		return
	}
	// One piece of evidence per signal per file keeps big manifests readable.
	if k := sg.signal + "|" + ev.File; s.perSigFile[k] {
		return
	} else {
		s.perSigFile[k] = true
	}
	s.seen[ev] = true
	s.p.Evidence = append(s.p.Evidence, ev)
	if sg.display == "" {
		return
	}
	var list *[]string
	switch sg.cat {
	case catLanguage:
		list = &s.p.Languages
	case catFramework:
		list = &s.p.Frameworks
	case catDatabase:
		list = &s.p.Databases
	case catCloud:
		list = &s.p.Cloud
	case catPayments:
		list = &s.p.Payments
	case catTesting:
		list = &s.p.Testing
	default:
		list = &s.p.Services
	}
	if !slices.Contains(*list, sg.display) {
		*list = append(*list, sg.display)
	}
}

func (s *scanner) finish() {
	for _, l := range []*[]string{&s.p.Languages, &s.p.Frameworks, &s.p.Databases, &s.p.Cloud, &s.p.Payments, &s.p.Testing, &s.p.Services} {
		slices.Sort(*l)
	}
}

func (s *scanner) walk(rel string, depth int) {
	if s.expired() {
		return
	}
	entries, err := os.ReadDir(filepath.Join(s.root, rel))
	if err != nil {
		return
	}
	for _, e := range entries {
		if s.expired() {
			return
		}
		name := e.Name()
		child := filepath.Join(rel, name)
		if e.IsDir() {
			if skipDirs[name] || depth >= s.lim.maxDepth {
				continue
			}
			if name == "supabase" {
				s.add(sSupabase, child+"/", "")
			}
			s.walk(child, depth+1)
			continue
		}
		if !e.Type().IsRegular() {
			continue
		}
		s.file(rel, child, name)
	}
}

func isEnvTemplate(name string) bool {
	return name == ".env.example" || name == ".env.sample" || name == ".env.template"
}

func (s *scanner) file(rel, path, name string) {
	lower := strings.ToLower(name)
	// Anything starting with ".env" other than the templates is never opened.
	if strings.HasPrefix(lower, ".env") && !isEnvTemplate(lower) {
		return
	}
	if sgs, ok := presenceFiles[lower]; ok {
		for _, sg := range sgs {
			s.add(sg, path, "")
		}
		return
	}
	switch {
	case strings.HasPrefix(lower, "playwright.config."):
		s.add(sPW, path, "")
	case filepath.ToSlash(rel) == ".github/workflows" && (strings.HasSuffix(lower, ".yml") || strings.HasSuffix(lower, ".yaml")):
		s.add(sig{catService, "", "github"}, path, "")
	case lower == "package.json":
		s.packageJSON(path)
	case lower == "pyproject.toml" || (strings.HasPrefix(lower, "requirements") && strings.HasSuffix(lower, ".txt")):
		s.tokens(path, "Python", pyDeps, false)
	case lower == "go.mod":
		s.tokens(path, "Go", goDeps, true)
	case lower == "cargo.toml":
		s.tokens(path, "Rust", cargoDeps, false)
	case lower == "gemfile":
		s.tokens(path, "Ruby", gemDeps, false)
	case lower == "composer.json":
		s.tokens(path, "PHP", composerDeps, false)
	case (strings.HasPrefix(lower, "docker-compose") || strings.HasPrefix(lower, "compose.")) && (strings.HasSuffix(lower, ".yml") || strings.HasSuffix(lower, ".yaml")):
		s.compose(path)
	case isEnvTemplate(lower):
		s.envKeys(path)
	case lower == "schema.prisma" && filepath.Base(rel) == "prisma":
		s.prisma(path)
	case (rel == "" && strings.HasPrefix(lower, "readme")) || (rel == "docs" && strings.HasSuffix(lower, ".md")):
		s.hints(path)
	}
}

// read returns the file body if it is within the size limit.
func (s *scanner) read(path string, limit int64) ([]byte, bool) {
	f, err := os.Open(filepath.Join(s.root, path))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() > s.lim.maxFileSize {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(f, limit))
	return b, err == nil
}

func (s *scanner) language(name, file string) {
	s.add(sig{catLanguage, name, "lang:" + strings.ToLower(name)}, file, "")
}

func (s *scanner) packageJSON(path string) {
	b, ok := s.read(path, s.lim.maxFileSize)
	if !ok {
		return
	}
	var m struct {
		Deps map[string]json.RawMessage `json:"dependencies"`
		Dev  map[string]json.RawMessage `json:"devDependencies"`
		Peer map[string]json.RawMessage `json:"peerDependencies"`
	}
	if json.Unmarshal(b, &m) != nil {
		return
	}
	var names []string
	for _, group := range []map[string]json.RawMessage{m.Deps, m.Dev, m.Peer} {
		for n := range group {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	ts := false
	for _, n := range names {
		if n == "typescript" {
			ts = true
		}
		if sgs, ok := jsDeps[n]; ok {
			for _, sg := range sgs {
				s.add(sg, path, n)
			}
			continue
		}
		for _, pf := range jsPrefixes {
			if strings.HasPrefix(n, pf.prefix) {
				for _, sg := range pf.sigs {
					s.add(sg, path, n)
				}
				break
			}
		}
	}
	if ts {
		s.language("TypeScript", path)
	} else {
		s.language("JavaScript", path)
	}
}

// tokens matches dependency names in a text manifest. Go module paths match
// by prefix so sub-packages and /vN suffixes count.
func (s *scanner) tokens(path, lang string, table map[string][]sig, prefix bool) {
	b, ok := s.read(path, s.lim.maxFileSize)
	if !ok {
		return
	}
	s.language(lang, path)
	var found []string
	hits := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		if t := strings.TrimSpace(line); strings.HasPrefix(t, "#") || strings.HasPrefix(t, "//") {
			continue
		}
		for _, tok := range tokenRe.FindAllString(strings.ToLower(line), -1) {
			key := ""
			if _, ok := table[tok]; ok {
				key = tok
			} else if prefix {
				for k := range table {
					if strings.HasPrefix(tok, k+"/") {
						key = k
						break
					}
				}
			}
			if key != "" && !hits[key] {
				hits[key] = true
				found = append(found, key)
			}
		}
	}
	for _, k := range found {
		for _, sg := range table[k] {
			s.add(sg, path, k)
		}
	}
}

func (s *scanner) compose(path string) {
	b, ok := s.read(path, s.lim.maxFileSize)
	if !ok {
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(line)
		t = strings.TrimPrefix(t, "- ")
		if !strings.HasPrefix(t, "image:") {
			continue
		}
		img := strings.Trim(strings.TrimSpace(strings.TrimPrefix(t, "image:")), `"'`)
		l := strings.ToLower(img)
		var sg sig
		switch {
		case strings.Contains(l, "postgres") || strings.Contains(l, "postgis"):
			sg = sPostgres
		case strings.Contains(l, "mysql") || strings.Contains(l, "mariadb"):
			sg = sMySQL
		case strings.Contains(l, "redis") || strings.Contains(l, "valkey"):
			sg = sRedis
		case strings.Contains(l, "mongo"):
			sg = sMongo
		default:
			continue
		}
		s.add(sg, path, "image: "+img)
	}
}

// envKeys records key names only. Values are discarded as each line is parsed.
func (s *scanner) envKeys(path string) {
	b, ok := s.read(path, s.lim.maxFileSize)
	if !ok {
		return
	}
	for _, line := range strings.Split(string(b), "\n") {
		t := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		k, _, found := strings.Cut(t, "=")
		k = strings.TrimSpace(k)
		if !found || !envKeyRe.MatchString(k) {
			continue
		}
		for _, r := range envKeyRules {
			if r.match(k) {
				s.add(r.sig, path, k)
				break
			}
		}
	}
}

func (s *scanner) prisma(path string) {
	b, ok := s.read(path, s.lim.maxFileSize)
	if !ok {
		return
	}
	m := prismaProv.FindStringSubmatch(string(b))
	if m == nil {
		return
	}
	sg := map[string]sig{"postgresql": sPostgres, "postgres": sPostgres, "mysql": sMySQL, "mongodb": sMongo, "sqlite": sSQLite}[m[1]]
	s.add(sg, path, `provider = "`+m[1]+`"`)
}

func (s *scanner) hints(path string) {
	b, ok := s.read(path, maxHintBytes)
	if !ok {
		return
	}
	l := strings.ToLower(string(b))
	for _, h := range []struct {
		needle string
		sig    sig
	}{
		{"figma.com", sFigma}, {"linear.app", sLinear}, {"atlassian.net", sJira}, {"jira", sJira},
	} {
		if strings.Contains(l, h.needle) {
			s.add(h.sig, path, h.needle)
		}
	}
}

// readGitConfig reads only .git/config at the project root and keeps just the
// remote host, never the URL (which can embed credentials).
func (s *scanner) readGitConfig() {
	b, ok := s.read(filepath.Join(".git", "config"), s.lim.maxFileSize)
	if !ok {
		return
	}
	for _, m := range gitURLRe.FindAllStringSubmatch(string(b), -1) {
		u := strings.ToLower(m[1])
		for _, host := range []string{"github.com", "gitlab.com", "bitbucket.org"} {
			if !strings.Contains(u, host) {
				continue
			}
			name := strings.Split(host, ".")[0]
			s.p.VCSHost = name
			s.add(sig{catService, "", name}, ".git/config", "remote origin: "+host)
			return
		}
	}
}
