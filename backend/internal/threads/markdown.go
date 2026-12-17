package threads

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/redact"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

const markdownToolChars = 4000

// TranscriptMarkdown renders the whole thread as redacted markdown.
func TranscriptMarkdown(session storage.Session, records []storage.Message, running bool) string {
	var sb strings.Builder
	title := strings.TrimSpace(session.Title)
	if title == "" {
		title = "Untitled thread"
	}
	fmt.Fprintf(&sb, "# %s\n\n", redact.Text(title))
	if session.RuntimeRef != nil && session.RuntimeRef.Agent != "" {
		fmt.Fprintf(&sb, "- Agent: %s\n", session.RuntimeRef.Agent)
	}
	if session.Model != "" {
		model := session.Model
		if session.ReasoningEffort != "" {
			model += " (" + session.ReasoningEffort + ")"
		}
		fmt.Fprintf(&sb, "- Model: %s\n", model)
	}
	if session.RuntimeRef != nil && session.RuntimeRef.Cwd != "" {
		fmt.Fprintf(&sb, "- Cwd: %s\n", session.RuntimeRef.Cwd)
	}
	fmt.Fprintf(&sb, "- Created: %s\n- Exported: %s\n", session.CreatedAt.UTC().Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339))
	if running {
		sb.WriteString("\n> Exported while a turn was in progress\n")
	}
	for _, rec := range records {
		heading := map[string]string{"user": "User", "assistant": "Assistant"}[rec.Role]
		if heading == "" {
			continue
		}
		text := redact.Text(transcriptText(rec))
		var tools strings.Builder
		for _, b := range rec.Blocks {
			if b.Type == storage.BlockTypeTool {
				writeToolMarkdown(&tools, b)
			}
		}
		if text == "" && tools.Len() == 0 {
			continue
		}
		fmt.Fprintf(&sb, "\n## %s", heading)
		if !rec.CreatedAt.IsZero() {
			fmt.Fprintf(&sb, " (%s)", rec.CreatedAt.UTC().Format(time.RFC3339))
		}
		sb.WriteString("\n\n")
		if text != "" {
			sb.WriteString(text + "\n")
		}
		sb.WriteString(tools.String())
	}
	if counts := ToolCounts(records); len(counts) > 0 {
		names := make([]string, 0, len(counts))
		for n := range counts {
			names = append(names, n)
		}
		sort.Slice(names, func(i, j int) bool {
			if counts[names[i]] != counts[names[j]] {
				return counts[names[i]] > counts[names[j]]
			}
			return names[i] < names[j]
		})
		sb.WriteString("\n## Tools used\n\n| Tool | Count |\n| --- | --- |\n")
		for _, n := range names {
			fmt.Fprintf(&sb, "| %s | %d |\n", strings.ReplaceAll(redact.Text(n), "|", "\\|"), counts[n])
		}
	}
	return sb.String()
}

func writeToolMarkdown(sb *strings.Builder, b storage.Block) {
	name := b.Name
	if name == "" {
		name = "unknown"
	}
	fmt.Fprintf(sb, "\n<details><summary>Tool: %s</summary>\n\n", strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(redact.Text(name)))
	if in := mdClamp(b.InputJSON); in != "" {
		f := fence(in)
		fmt.Fprintf(sb, "%sjson\n%s\n%s\n\n", f, in, f)
	}
	if res := mdClamp(b.Result); res != "" {
		f := fence(res)
		fmt.Fprintf(sb, "Result:\n%s\n%s\n%s\n", f, res, f)
	}
	sb.WriteString("</details>\n")
}

func mdClamp(s string) string {
	s = redact.Text(strings.TrimSpace(s))
	if r := []rune(s); len(r) > markdownToolChars {
		return string(r[:markdownToolChars]) + "…"
	}
	return s
}

// fence returns a backtick fence longer than any backtick run in s.
func fence(s string) string {
	longest, run := 2, 0
	for _, c := range s {
		if c == '`' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}
	return strings.Repeat("`", longest+1)
}
