package threads

import (
	"fmt"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/redact"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

const markdownToolChars = 4000

// TranscriptMarkdown renders the whole thread as redacted markdown.
func TranscriptMarkdown(session storage.Session, records []storage.Message, events []sessionevents.Event, running bool) string {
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
	// One timeline: messages plus tool calls, which ACP threads keep only in events.
	uses := collectToolUses(records, events)
	inRecord := map[string]bool{}
	for _, rec := range records {
		for _, b := range rec.Blocks {
			if b.Type == storage.BlockTypeTool && b.ID != "" {
				inRecord[b.ID] = true
			}
		}
	}
	var pending []toolUse
	for _, u := range uses {
		if u.block.ID == "" || !inRecord[u.block.ID] {
			pending = append(pending, u)
		}
	}
	flush := func(before time.Time, all bool) {
		var tools strings.Builder
		for len(pending) > 0 && (all || !pending[0].at.After(before)) {
			writeToolMarkdown(&tools, pending[0].block, pending[0].failed)
			pending = pending[1:]
		}
		if tools.Len() > 0 {
			sb.WriteString("\n### Tool calls\n")
			sb.WriteString(tools.String())
		}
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
				writeToolMarkdown(&tools, b, false)
			}
		}
		if text == "" && tools.Len() == 0 {
			continue
		}
		if rec.Role == "assistant" {
			flush(rec.CreatedAt, false)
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
	flush(time.Time{}, true)
	if activity := BuildActivity(records, events); len(activity.Tools) > 0 {
		sb.WriteString("\n## Tools used\n\n| Tool | Count | Failed |\n| --- | --- | --- |\n")
		for _, u := range activity.Tools {
			fmt.Fprintf(&sb, "| %s | %d | %d |\n", strings.ReplaceAll(redact.Text(u.Name), "|", "\\|"), u.Count, u.Failed)
		}
	}
	return sb.String()
}

func writeToolMarkdown(sb *strings.Builder, b storage.Block, failed bool) {
	name := b.Name
	if name == "" {
		name = "unknown"
	}
	status := ""
	if failed {
		status = " (failed)"
	}
	fmt.Fprintf(sb, "\n<details><summary>Tool: %s%s</summary>\n\n", strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(redact.Text(name)), status)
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
