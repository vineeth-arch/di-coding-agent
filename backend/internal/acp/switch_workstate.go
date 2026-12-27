package acp

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gluonfield/jaz/backend/internal/redact"
	"github.com/gluonfield/jaz/backend/internal/sessionevents"
)

const (
	maxWorkStateBytes   = 8 * 1024
	maxGitFiles         = 40
	maxGitBytes         = 4 * 1024
	maxTestOutputLines  = 30
	maxTestOutputBytes  = 2 * 1024
	maxDecisions        = 15
	maxDecisionRunes    = 300
	decisionLookupLimit = 3 * time.Second
)

// gitTimeout bounds the git commands that read the working tree.
var gitTimeout = 3 * time.Second

// HandoverDecision is a project decision as the model-switch handover shows it.
type HandoverDecision struct {
	Title     string
	Status    string
	Rationale string
}

// DecisionLister supplies a session's project decisions to the handover.
type DecisionLister interface {
	ListForSession(ctx context.Context, sessionID string) ([]HandoverDecision, error)
}

// SetDecisionLister sets the source of project decisions for model-switch
// handovers. With none set, the handover has no decisions part.
func (m *Manager) SetDecisionLister(l DecisionLister) {
	m.mu.Lock()
	m.decisionLister = l
	m.mu.Unlock()
}

// switchWorkState describes what the session's work looks like right now: git
// changes, the last test run and project decisions. Each part is dropped
// silently when it can't be read, so a model switch never fails on it.
func (m *Manager) switchWorkState(ctx context.Context, id string, events []sessionevents.Event) string {
	var cwd string
	if session, err := m.store.LoadSession(id); err == nil && session.RuntimeRef != nil {
		cwd = session.RuntimeRef.Cwd
	}
	m.mu.RLock()
	lister := m.decisionLister
	m.mu.RUnlock()
	return assembleWorkState(gitWorkState(ctx, cwd), lastTestRun(events), decisionsState(ctx, lister, id))
}

const (
	gitCleanText  = "Git changes in the working directory:\nworking tree clean"
	truncatedNote = "\n... (truncated)"
)

func assembleWorkState(parts ...string) string {
	// A clean tree says nothing on its own; it only adds context to other parts.
	if len(parts) > 0 && parts[0] == gitCleanText && strings.TrimSpace(strings.Join(parts[1:], "")) == "" {
		return ""
	}
	var out strings.Builder
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" {
			out.WriteString(part + "\n\n")
		}
	}
	if out.Len() == 0 {
		return ""
	}
	text := "Work state when the model was changed (read from the working directory and thread, so it may be newer than the conversation above):\n\n" + out.String()
	text = redact.Text(text)
	if len(text) > maxWorkStateBytes {
		text = truncateBytes(text, maxWorkStateBytes-len(truncatedNote)) + truncatedNote
	}
	return text
}

func gitWorkState(ctx context.Context, cwd string) string {
	if cwd == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	status, err := runGit(ctx, cwd, "status", "--porcelain", "--no-renames", "--untracked-files=normal")
	if err != nil {
		return ""
	}
	// A repository with no commit has no HEAD to diff against; status alone stands.
	stat, _ := runGit(ctx, cwd, "diff", "--no-ext-diff", "--no-textconv", "--stat", "HEAD", "--")
	patch, _ := runGit(ctx, cwd, "diff", "--no-ext-diff", "--no-textconv", "--no-color",
		"--no-renames", "--submodule=short", "--patch", "--unified=0", "HEAD", "--")
	if ctx.Err() != nil {
		return ""
	}
	return formatGitState(status, stat, patch)
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	// The repository is untrusted input: switch off every config-driven way for
	// git to run a program (fsmonitor, hooks, external diff, pager).
	safe := []string{"--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "diff.external=", "-c", "core.pager=cat"}
	cmd := exec.CommandContext(ctx, "git", append(safe, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_PAGER=cat", "GIT_OPTIONAL_LOCKS=0",
		"GIT_CONFIG_NOSYSTEM=1", "GCM_INTERACTIVE=never", "GIT_ASKPASS=true")
	isolateProcess(cmd)
	cmd.WaitDelay = 500 * time.Millisecond
	var out gitStateOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.text, nil
}

type gitStateOutput struct {
	text string
}

func (out *gitStateOutput) Write(p []byte) (int, error) {
	if remaining := maxGitBytes + 1 - len(out.text); remaining > 0 {
		out.text += string(p[:min(len(p), remaining)])
	}
	return len(p), nil
}

func formatGitState(status, stat, patch string) string {
	var out strings.Builder
	out.WriteString("Git changes in the working directory:\n")
	files := nonEmptyLines(status)
	if len(files) == 0 {
		return gitCleanText
	}
	out.WriteString("status:\n" + joinCapped(files, maxGitFiles, "files"))
	if lines := nonEmptyLines(stat); len(lines) > 0 {
		// The last line is the summary; keep it when the per-file lines are cut.
		body, summary := lines[:len(lines)-1], lines[len(lines)-1]
		out.WriteString("\ndiff --stat HEAD:\n" + joinCapped(body, maxGitFiles, "files"))
		out.WriteString("\n" + summary)
	}
	if patch != "" {
		out.WriteString("\ndiff HEAD (tracked files):\n" + patch)
	}
	text := redact.Text(strings.TrimRight(out.String(), "\n"))
	if len(text) > maxGitBytes {
		text = truncateBytes(text, maxGitBytes-len(truncatedNote)) + truncatedNote
	}
	return text
}

func joinCapped(lines []string, limit int, noun string) string {
	if len(lines) <= limit {
		return strings.Join(lines, "\n")
	}
	return strings.Join(lines[:limit], "\n") + fmt.Sprintf("\n... and %d more %s", len(lines)-limit, noun)
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, strings.TrimRight(line, "\r"))
		}
	}
	return out
}

// truncateBytes cuts s to at most limit bytes on a rune boundary.
func truncateBytes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

var testCommandPattern = regexp.MustCompile(`^(?:(?:npx|bunx|pnpm\s+exec|pnpm\s+dlx|python3?\s+-m|uv\s+run|poetry\s+run)\s+)?(?:node\s+--test|go\s+test|npm\s+(?:run\s+)?test|bun\s+test|pnpm\s+(?:run\s+)?test|yarn\s+(?:run\s+)?test|vitest|jest|playwright\s+test|pytest|cargo\s+test|make\s+test)(?:[\s:]|$)`)

var (
	nodeTestPattern     = regexp.MustCompile(`(?:^|[\s;&|({])node\s+--test(?:[\s;&|)}]|$)`)
	nodeTestFailures    = regexp.MustCompile(`(?m)^# fail[ \t]+[1-9][0-9]*[ \t]*\r?$`)
	shellWrapperPattern = regexp.MustCompile(`(?s)^(?:\S*/)?(?:bash|sh|zsh)\s+(?:-\w+\s+)*-\w*c\s+(?:"(.*)"|'(.*)')\s*$`)
	envAssignPattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=\S*$`)
)

// isTestCommand reports whether any command in a shell line runs a test suite.
// A test runner only counts at the start of a command, so text that merely
// mentions one (echo, grep, a commit message) does not.
func isTestCommand(command string) bool { return hasTestCommand(command, 0) }

func hasTestCommand(line string, depth int) bool {
	for _, segment := range splitShellCommands(line) {
		fields := strings.Fields(segment)
		for len(fields) > 0 && (fields[0] == "env" || envAssignPattern.MatchString(fields[0])) {
			fields = fields[1:]
		}
		segment = strings.Join(fields, " ")
		if segment == "" {
			continue
		}
		if m := shellWrapperPattern.FindStringSubmatch(segment); m != nil {
			if depth < 3 && hasTestCommand(m[1]+m[2], depth+1) {
				return true
			}
			continue
		}
		if testCommandPattern.MatchString(segment) {
			return true
		}
	}
	return false
}

// splitShellCommands cuts a line at ; && || | & newlines and ( ) that sit
// outside quotes.
func splitShellCommands(line string) []string {
	var parts []string
	var cur strings.Builder
	var quote rune
	flush := func() {
		parts = append(parts, cur.String())
		cur.Reset()
	}
	for _, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote = r
			cur.WriteRune(r)
		case strings.ContainsRune(";&|()\n{}", r):
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return parts
}

type testCall struct {
	command string
	status  string
	text    string
	exit    *int
	signal  *string
	seq     int
}

// lastTestRun reports the most recent shell call that looked like a test run.
func lastTestRun(events []sessionevents.Event) string {
	calls := map[string]*testCall{}
	seq := 0
	for _, event := range events {
		if event.Type != "acp_tool" || event.ACP == nil {
			continue
		}
		for i, call := range event.ACP.ToolCalls {
			key := cmp.Or(call.ID, fmt.Sprintf("anon-%d-%d", seq, i))
			c := calls[key]
			if c == nil {
				c = &testCall{}
				calls[key] = c
			}
			seq++
			c.seq = seq
			if command := toolCommand(call); command != "" {
				c.command = command
			}
			c.status = cmp.Or(call.Status, c.status)
			if text := toolOutputText(call); text != "" {
				c.text = text
			}
			if exit := call.Runtime.TerminalExitCode; exit != nil {
				c.exit = exit
			} else if exit := toolExitCode(call.RawOutput); exit != nil {
				c.exit = exit
			}
			if call.Runtime.TerminalExitSignal != nil {
				c.signal = call.Runtime.TerminalExitSignal
			}
		}
	}
	var last *testCall
	for _, c := range calls {
		if isTestCommand(c.command) && (last == nil || c.seq > last.seq) {
			last = c
		}
	}
	if last == nil {
		return ""
	}
	verdict := "result unknown"
	switch {
	case last.signal != nil, last.exit != nil && *last.exit != 0, last.exit == nil && last.status == "failed":
		verdict = "failed"
	case nodeTestPattern.MatchString(last.command) && nodeTestFailures.MatchString(last.text):
		// A pipeline can return the exit code of its last command even when Node's TAP report shows failures.
		verdict = "failed"
	case last.exit != nil && *last.exit == 0, last.status == "completed":
		verdict = "passed"
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Last test run: %s (%s)", truncateBytes(strings.TrimSpace(last.command), 300), verdict)
	if last.text != "" {
		label := "test output"
		if verdict == "failed" {
			label = "failure output"
		}
		out.WriteString("\n" + label + ":\n" + tailLines(redact.Text(last.text), maxTestOutputLines, maxTestOutputBytes))
	}
	return out.String()
}

func toolCommand(call sessionevents.ACPToolCall) string {
	for _, key := range []string{"command", "cmd"} {
		switch v := call.RawInput[key].(type) {
		case string:
			return strings.TrimSpace(v)
		case []any:
			parts := make([]string, 0, len(v))
			for _, p := range v {
				parts = append(parts, fmt.Sprint(p))
			}
			return strings.Join(parts, " ")
		}
	}
	if call.Kind == "execute" {
		return strings.TrimSpace(call.Title)
	}
	return ""
}

func toolOutputText(call sessionevents.ACPToolCall) string {
	if text := strings.TrimSpace(call.Runtime.TerminalOutput); text != "" {
		return text
	}
	var out strings.Builder
	for _, content := range call.Content {
		if content.Text != "" {
			out.WriteString(content.Text + "\n")
		}
	}
	text := strings.TrimSpace(out.String())
	if text == "" && len(call.RawOutput) > 0 {
		var fields map[string]any
		if json.Unmarshal(call.RawOutput, &fields) == nil {
			for _, key := range []string{"output", "stdout", "stderr"} {
				if s, ok := fields[key].(string); ok {
					text += s + "\n"
				}
			}
			text = strings.TrimSpace(text)
		} else {
			var s string
			if json.Unmarshal(call.RawOutput, &s) == nil {
				text = strings.TrimSpace(s)
			}
		}
	}
	return text
}

func toolExitCode(raw json.RawMessage) *int {
	var fields map[string]any
	if len(raw) == 0 || json.Unmarshal(raw, &fields) != nil {
		return nil
	}
	for _, key := range []string{"exit_code", "exitCode", "code"} {
		if n, ok := fields[key].(float64); ok {
			code := int(n)
			return &code
		}
	}
	if meta, ok := fields["metadata"].(map[string]any); ok {
		for _, key := range []string{"exit_code", "exitCode"} {
			if n, ok := meta[key].(float64); ok {
				code := int(n)
				return &code
			}
		}
	}
	return nil
}

// tailLines keeps the end of text, where a test run reports what failed.
func tailLines(text string, maxLines, maxBytes int) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	out := strings.Join(lines, "\n")
	if len(out) > maxBytes {
		cut := len(out) - maxBytes
		for cut < len(out) && !utf8.RuneStart(out[cut]) {
			cut++
		}
		out = out[cut:]
	}
	return out
}

func decisionsState(ctx context.Context, lister DecisionLister, sessionID string) string {
	if lister == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, decisionLookupLimit)
	defer cancel()
	decisions, err := lister.ListForSession(ctx, sessionID)
	if err != nil {
		return ""
	}
	var lines []string
	for _, status := range []string{"approved", "proposed"} {
		for _, d := range decisions {
			if len(lines) >= maxDecisions {
				break
			}
			if !strings.EqualFold(strings.TrimSpace(d.Status), status) {
				continue
			}
			line := fmt.Sprintf("- [%s] %s", status, strings.TrimSpace(d.Title))
			if why := strings.TrimSpace(d.Rationale); why != "" {
				line += ": " + why
			}
			line = strings.Join(strings.Fields(line), " ")
			if runes := []rune(line); len(runes) > maxDecisionRunes {
				line = string(runes[:maxDecisionRunes])
			}
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "Project decisions (approved first):\n" + strings.Join(lines, "\n")
}
