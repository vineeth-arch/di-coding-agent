package threads

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

// SessionActivity summarizes a whole thread for the Overview sidebar. It is
// computed per request from every stored record and event, never from the
// paginated message window the client happens to hold.
type SessionActivity struct {
	Plans          []ActivityPlan `json:"plans"`
	Plugins        []ActivityUse  `json:"plugins"`
	Tools          []ActivityUse  `json:"tools"`
	FilesRead      []ActivityFile `json:"files_read"`
	ContextFiles   []ContextFile  `json:"context_files"`
	StoppedReason  string         `json:"stopped_reason,omitempty"`
	PlansCompacted bool           `json:"plans_compacted,omitempty"`
}

type ActivityPlan struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Markdown  string    `json:"markdown"`
	Done      int       `json:"done"`
	Total     int       `json:"total"`
	CreatedAt time.Time `json:"created_at"`
}

// ActivityFile is a file the agent read and how many times.
type ActivityFile struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// ContextFile is an instruction or memory file present for the thread.
// Source is "project", "user" or "memory".
type ContextFile struct {
	Path   string `json:"path"`
	Source string `json:"source"`
}

const maxFilesRead = 200

type ActivityUse struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"` // tool | skill | mcp
	Count  int    `json:"count"`
	Failed int    `json:"failed,omitempty"`
}

// BuildActivity derives plans, plugins and tools from every record and event.
// The stored tool blocks carry no error flag, so Failed stays 0.
func BuildActivity(records []storage.Message, events []sessionevents.Event) SessionActivity {
	a := SessionActivity{Plans: []ActivityPlan{}, Plugins: []ActivityUse{}, Tools: []ActivityUse{}, FilesRead: []ActivityFile{}, ContextFiles: []ContextFile{}}
	plans := map[string]ActivityPlan{}
	tools, plugins := map[string]*ActivityUse{}, map[string]*ActivityUse{}
	reads := map[string]int{}
	bump := func(m map[string]*ActivityUse, name, kind string) {
		if m[name] == nil {
			m[name] = &ActivityUse{Name: name, Kind: kind}
		}
		m[name].Count++
	}
	for _, u := range collectToolUses(records, events) {
		b := u.block
		tool, plugin, pkind := NormalizeTool(b.Name, b.InputJSON)
		kind := "tool"
		if pkind == "mcp" {
			kind = "mcp"
		}
		bump(tools, tool, kind)
		if u.failed {
			tools[tool].Failed++
		}
		if plugin != "" {
			bump(plugins, plugin, pkind)
		}
		// collectToolUses merges stored blocks with ACP event tool calls, so
		// reads made by ACP agents are counted too.
		if p := readPath(b); p != "" {
			reads[p]++
		}
		if title, entries := toolPlan(b); len(entries) > 0 {
			plans[title] = newPlan("tool-"+b.ID, title, entries, u.at)
		}
	}
	for _, e := range events {
		var entries []sessionevents.PlanEntry
		if e.Plan != nil {
			entries = e.Plan.Plan
		} else if e.ACP != nil {
			entries = e.ACP.Plan
		}
		if len(entries) > 0 {
			plans["Plan"] = newPlan(fmt.Sprintf("evt-%d", e.Seq), "Plan", entries, e.At)
		}
		perms := []sessionevents.ACPPermission{}
		if e.Permission != nil {
			perms = append(perms, *e.Permission)
		}
		if e.ACP != nil {
			perms = append(perms, e.ACP.Permissions...)
		}
		for _, p := range perms {
			if md := strings.TrimSpace(p.Content); md != "" {
				title := "Approved plan"
				for _, line := range strings.Split(md, "\n") {
					if t := strings.TrimSpace(strings.TrimLeft(line, "# ")); strings.HasPrefix(line, "#") && t != "" {
						title = t
						break
					}
				}
				done, total := checkboxes(md)
				plans["approval:"+md] = ActivityPlan{ID: fmt.Sprintf("evt-%d-%s", e.Seq, p.ID), Title: title, Markdown: md, Done: done, Total: total, CreatedAt: e.At}
			}
		}
	}
	// ACP agents emit both a TodoWrite call and a plan event for the same list; keep one.
	if ev, ok := plans["Plan"]; ok {
		for key, p := range plans {
			if key != "Plan" && planSignature(p.Markdown) == planSignature(ev.Markdown) {
				delete(plans, "Plan")
				break
			}
		}
	}
	for _, p := range plans {
		a.Plans = append(a.Plans, p)
	}
	sort.Slice(a.Plans, func(i, j int) bool {
		if !a.Plans[i].CreatedAt.Equal(a.Plans[j].CreatedAt) {
			return a.Plans[i].CreatedAt.After(a.Plans[j].CreatedAt)
		}
		return a.Plans[i].ID > a.Plans[j].ID
	})
	a.Tools, a.Plugins = sortedUses(tools), sortedUses(plugins)
	for p, n := range reads {
		a.FilesRead = append(a.FilesRead, ActivityFile{Path: p, Count: n})
	}
	sort.Slice(a.FilesRead, func(i, j int) bool {
		if a.FilesRead[i].Count != a.FilesRead[j].Count {
			return a.FilesRead[i].Count > a.FilesRead[j].Count
		}
		return a.FilesRead[i].Path < a.FilesRead[j].Path
	})
	if len(a.FilesRead) > maxFilesRead {
		a.FilesRead = a.FilesRead[:maxFilesRead]
	}
	return a
}

// planSignature is a plan's step text without checkbox state, for de-duplication.
func planSignature(md string) string {
	var steps []string
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimSpace(line)
		for _, box := range []string{"- [x] ", "- [X] ", "- [ ] ", "- [~] "} {
			line = strings.TrimPrefix(line, box)
		}
		if line != "" {
			steps = append(steps, line)
		}
	}
	return strings.Join(steps, "\n")
}

// readPath returns the file a read-style tool block opened, or "".
func readPath(b storage.Block) string {
	name := strings.TrimSpace(b.Name)
	isRead := name == "Read" || name == "read_file" || name == "view_file"
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		_, fn, _ := strings.Cut(rest, "__")
		isRead = strings.HasPrefix(fn, "read")
	}
	if !isRead {
		return ""
	}
	var in struct {
		FilePath string `json:"file_path"`
		Path     string `json:"path"`
	}
	if json.Unmarshal([]byte(b.InputJSON), &in) != nil {
		return ""
	}
	if p := strings.TrimSpace(in.FilePath); p != "" {
		return p
	}
	return strings.TrimSpace(in.Path)
}

func sortedUses(m map[string]*ActivityUse) []ActivityUse {
	out := make([]ActivityUse, 0, len(m))
	for _, u := range m {
		out = append(out, *u)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// NormalizeTool maps a raw tool name to its tools-list name and, for MCP
// servers and skills, the plugin it belongs to (kind "mcp" or "skill").
func NormalizeTool(name, inputJSON string) (tool, plugin, pluginKind string) {
	name = strings.TrimSpace(name)
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		server, fn, _ := strings.Cut(rest, "__")
		server = strings.TrimPrefix(strings.TrimPrefix(server, "plugin_"), "claude_ai_")
		if h := len(server) / 2; len(server)%2 == 1 && server[h] == '_' && server[:h] == server[h+1:] {
			server = server[:h]
		}
		return server + "/" + fn, server, "mcp"
	}
	if name == "Skill" {
		var in struct{ Skill, Name string }
		_ = json.Unmarshal([]byte(inputJSON), &in)
		if in.Skill == "" {
			in.Skill = in.Name
		}
		if in.Skill != "" {
			return "Skill", clip(in.Skill, 40), "skill"
		}
		return "Skill", "", ""
	}
	if strings.HasPrefix(name, "codex.") {
		return "Subagent", "", "" // Codex subagent lifecycle markers (started, interacted, …)
	}
	// Title-style names: "server: tool" is an MCP call (Codex), else keep the verb.
	// Codex MCP titles use a lowercase server id and a dotless tool ("github: list_issues");
	// verb titles like "Edit: main.go" or "Search: foo" must not become connectors.
	if server, fn, ok := strings.Cut(name, ": "); ok && server != "" && fn != "" && !strings.ContainsAny(server, " /") && !strings.ContainsAny(fn, " /.") && server == strings.ToLower(server) {
		return clip(server+"/"+fn, 40), clip(server, 40), "mcp"
	}
	if f := strings.Fields(name); len(f) > 0 {
		return clip(strings.TrimSuffix(f[0], ":"), 40), "", ""
	}
	return "unknown", "", ""
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func toolPlan(b storage.Block) (string, []sessionevents.PlanEntry) {
	var in struct {
		Title string                             `json:"title"`
		Steps []struct{ Text, Status string }    `json:"steps"`
		Todos []struct{ Content, Status string } `json:"todos"`
	}
	if !(b.Name == "mcp__helper-desk__plan" || strings.HasSuffix(b.Name, "__plan") || b.Name == "TodoWrite") ||
		json.Unmarshal([]byte(b.InputJSON), &in) != nil {
		return "", nil
	}
	var out []sessionevents.PlanEntry
	for _, s := range in.Steps {
		out = append(out, sessionevents.PlanEntry{Content: s.Text, Status: s.Status})
	}
	for _, t := range in.Todos {
		out = append(out, sessionevents.PlanEntry{Content: t.Content, Status: t.Status})
	}
	if in.Title == "" {
		in.Title = "Plan"
		if b.Name == "TodoWrite" {
			in.Title = "Todos"
		}
	}
	return in.Title, out
}

func newPlan(id, title string, entries []sessionevents.PlanEntry, at time.Time) ActivityPlan {
	var sb strings.Builder
	done := 0
	for _, e := range entries {
		mark := " "
		if s := strings.ToLower(e.Status); s == "completed" || s == "done" {
			mark = "x"
			done++
		}
		fmt.Fprintf(&sb, "- [%s] %s\n", mark, e.Content)
	}
	return ActivityPlan{ID: id, Title: title, Markdown: strings.TrimRight(sb.String(), "\n"), Done: done, Total: len(entries), CreatedAt: at}
}

func checkboxes(md string) (done, total int) {
	for _, line := range strings.Split(md, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "- [x]") || strings.HasPrefix(line, "- [X]") {
			done++
			total++
		} else if strings.HasPrefix(line, "- [ ]") {
			total++
		}
	}
	return
}
