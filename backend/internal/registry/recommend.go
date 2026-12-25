package registry

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gluonfield/jaz/backend/internal/mcpconfig"
)

// Permission levels shown next to a recommendation.
const (
	PermReadOnly        = "read-only"
	PermLocalWrite      = "local write"
	PermNetwork         = "network"
	PermExternalService = "external service"
)

// Recommendation explains why one MCP server suits a project.
type Recommendation struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Category         string   `json:"category"`
	Reason           string   `json:"reason"`
	Evidence         []string `json:"evidence"`
	Transport        string   `json:"transport"` // "local" or "remote"
	Permissions      string   `json:"permissions"`
	AlreadyInstalled bool     `json:"already_installed"`
	// OverlapsWith names an installed server that covers similar ground.
	OverlapsWith string `json:"overlaps_with,omitempty"`
	// Registry is filled in by Resolve when the official registry lists the server.
	Registry *RemoteServer `json:"registry,omitempty"`

	registryName string
}

type recRule struct {
	id, name, category string
	signals            []string // profile signals that trigger the rule
	match              []string // lowercase substrings that identify an installed server
	overlaps           []string // rule ids of installed servers that cover similar ground
	transport, perms   string
	why                string
	registryName       string // official MCP Registry name; unverified names simply fail to resolve
}

var categoryOrder = []string{"Source control", "Database", "Payments", "Testing", "Deployment", "Observability", "Design", "Project management"}

// rules is the reviewed recommendation table. Add entries here, not in callers.
var rules = []recRule{
	{id: "github", name: "GitHub", category: "Source control", signals: []string{"github"}, match: []string{"github"},
		transport: "remote", perms: PermExternalService,
		why:          "the GitHub MCP lets the agent read issues, pull requests and CI results for this repository",
		registryName: "io.github.github/github-mcp-server"},
	{id: "postgres", name: "Postgres", category: "Database", signals: []string{"postgres"}, match: []string{"postgres", "postgresql", "pgsql"}, overlaps: []string{"neon", "supabase"},
		transport: "local", perms: PermNetwork,
		why:          "a Postgres MCP lets the agent inspect the schema and run queries against your database",
		registryName: ""},
	{id: "supabase", name: "Supabase", category: "Database", signals: []string{"supabase"}, match: []string{"supabase"}, overlaps: []string{"postgres", "neon"},
		transport: "remote", perms: PermExternalService,
		why:          "the Supabase MCP manages tables, migrations and edge functions for the linked project",
		registryName: "com.supabase/mcp"},
	{id: "neon", name: "Neon", category: "Database", signals: []string{"neon"}, match: []string{"neon"}, overlaps: []string{"postgres", "supabase"},
		transport: "remote", perms: PermExternalService,
		why:          "the Neon MCP can branch databases and run migrations safely",
		registryName: "com.neon/mcp"},
	{id: "stripe", name: "Stripe", category: "Payments", signals: []string{"stripe"}, match: []string{"stripe"},
		transport: "remote", perms: PermExternalService,
		why:          "the Stripe MCP can look up customers, products and payments while you build the integration",
		registryName: "com.stripe/mcp"},
	{id: "playwright", name: "Playwright", category: "Testing", signals: []string{"playwright", "web"}, match: []string{"playwright"},
		transport: "local", perms: PermLocalWrite,
		why:          "the Playwright MCP lets the agent drive a browser to test and debug the web UI",
		registryName: "io.github.microsoft/playwright-mcp"},
	{id: "vercel", name: "Vercel", category: "Deployment", signals: []string{"vercel"}, match: []string{"vercel"},
		transport: "remote", perms: PermExternalService,
		why:          "the Vercel MCP exposes deployments, logs and project settings",
		registryName: "com.vercel/vercel-mcp"},
	{id: "cloudflare", name: "Cloudflare", category: "Deployment", signals: []string{"cloudflare"}, match: []string{"cloudflare"},
		transport: "remote", perms: PermExternalService,
		why:          "the Cloudflare MCP manages Workers, KV, D1 and R2 for this project",
		registryName: "com.cloudflare.mcp/mcp"},
	{id: "sentry", name: "Sentry", category: "Observability", signals: []string{"sentry"}, match: []string{"sentry"},
		transport: "remote", perms: PermExternalService,
		why:          "the Sentry MCP brings production errors and stack traces into the conversation",
		registryName: "io.github.getsentry/sentry-mcp"},
	{id: "figma", name: "Figma", category: "Design", signals: []string{"figma"}, match: []string{"figma"},
		transport: "remote", perms: PermExternalService,
		why:          "the Figma MCP reads design frames so the agent can build UI that matches them",
		registryName: "com.figma.mcp/mcp"},
	{id: "linear", name: "Linear", category: "Project management", signals: []string{"linear"}, match: []string{"linear"},
		transport: "remote", perms: PermExternalService,
		why:          "the Linear MCP lets the agent read and update the issues this project tracks",
		registryName: "app.linear/linear"},
}

type installedServer struct {
	name   string
	tokens map[string]bool // whole lowercase tokens from name, id, command basename and package-style args
}

func (s installedServer) matches(r recRule) bool {
	for _, m := range r.match {
		if s.tokens[m] {
			return true
		}
	}
	return false
}

// tokenize splits strings into lowercase alphanumeric tokens.
func tokenize(parts ...string) map[string]bool {
	out := map[string]bool{}
	for _, p := range parts {
		for _, t := range strings.FieldsFunc(strings.ToLower(p), func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
		}) {
			out[t] = true
		}
	}
	return out
}

// Recommend maps a project profile to MCP server suggestions, most relevant
// first (evidence count, then category, then ID).
func Recommend(p ProjectProfile, installed []mcpconfig.Server) []Recommendation {
	inst := make([]installedServer, 0, len(installed))
	for _, s := range installed {
		parts := []string{s.Name, s.ID, filepath.Base(s.Command)}
		for _, a := range s.Args {
			// Package-style args only: "@scope/pkg" or a bare name. Flags,
			// paths and URLs are ignored.
			if strings.HasPrefix(a, "@") || (a != "" && !strings.HasPrefix(a, "-") && !strings.ContainsAny(a, `/\:`)) {
				parts = append(parts, a)
			}
		}
		inst = append(inst, installedServer{name: s.Name, tokens: tokenize(parts...)})
	}
	return recommend(p, inst)
}

// RecommendNames is Recommend for callers that only have installed server names.
func RecommendNames(p ProjectProfile, installedNames []string) []Recommendation {
	inst := make([]installedServer, 0, len(installedNames))
	for _, n := range installedNames {
		inst = append(inst, installedServer{name: n, tokens: tokenize(n)})
	}
	return recommend(p, inst)
}

func recommend(p ProjectProfile, inst []installedServer) []Recommendation {
	out := []Recommendation{}
	for _, r := range rules {
		var ev []Evidence
		for _, sg := range r.signals {
			for _, e := range p.evidenceFor(sg) {
				if !slices.Contains(ev, e) {
					ev = append(ev, e)
				}
			}
		}
		if len(ev) == 0 {
			continue
		}
		descs := make([]string, len(ev))
		for i, e := range ev {
			descs[i] = e.Describe()
		}
		rec := Recommendation{
			ID: r.id, Name: r.name, Category: r.category, Evidence: descs,
			Reason:    "Found " + joinWords(descs) + ": " + r.why + ".",
			Transport: r.transport, Permissions: r.perms,
			registryName: r.registryName,
		}
		for _, s := range inst {
			if s.matches(r) {
				rec.AlreadyInstalled = true
				break
			}
		}
		if !rec.AlreadyInstalled {
			rec.OverlapsWith = overlap(r, inst)
		}
		out = append(out, rec)
	}
	slices.SortStableFunc(out, func(a, b Recommendation) int {
		if d := len(b.Evidence) - len(a.Evidence); d != 0 {
			return d
		}
		if d := slices.Index(categoryOrder, a.Category) - slices.Index(categoryOrder, b.Category); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

func overlap(r recRule, inst []installedServer) string {
	for _, id := range r.overlaps {
		for _, other := range rules {
			if other.id != id {
				continue
			}
			for _, s := range inst {
				if s.matches(other) {
					return s.name
				}
			}
		}
	}
	return ""
}

func joinWords(items []string) string {
	const maxItems = 5
	more := 0
	if len(items) > maxItems {
		more = len(items) - maxItems
		items = items[:maxItems]
	}
	var s string
	switch len(items) {
	case 1:
		s = items[0]
	default:
		s = strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
	}
	if more > 0 {
		s += " (and " + strconv.Itoa(more) + " more)"
	}
	return s
}

// resolveTimeout bounds each registry lookup made by Resolve.
var resolveTimeout = 5 * time.Second

// Resolve looks each recommendation up in the official registry and attaches
// the entry when the exact registry name is found. Any error leaves that
// recommendation unchanged. The input slice is not modified.
func Resolve(ctx context.Context, client *RemoteClient, recs []Recommendation) []Recommendation {
	out := slices.Clone(recs)
	if client == nil {
		return out
	}
	var wg sync.WaitGroup
	for i := range out {
		if out[i].registryName == "" {
			continue
		}
		wg.Add(1)
		go func(r *Recommendation) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, resolveTimeout)
			defer cancel()
			page, err := client.Search(cctx, r.registryName, "", 30)
			if err != nil {
				return
			}
			for _, s := range page.Servers {
				if strings.EqualFold(s.Name, r.registryName) {
					entry := s
					r.Registry = &entry
					return
				}
			}
		}(&out[i])
	}
	wg.Wait()
	return out
}
