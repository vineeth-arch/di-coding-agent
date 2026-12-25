package qa

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/redact"
)

const (
	maxFailures    = 50
	maxBundleBytes = 64 << 10
	maxExcerpt     = 40
	maxMessage     = 1000
	maxLine        = 400
	gitTimeout     = 3 * time.Second
	maxSideLines   = 20
	maxChanged     = 200
	maxGitOutput   = 256 << 10
)

// EvidenceBundle is what a debugging agent receives instead of "tests failed".
type EvidenceBundle struct {
	Totals          []SuiteTotals   `json:"totals"`
	Failures        []BundleFailure `json:"failures"`
	Git             *GitEvidence    `json:"git,omitempty"`
	Console         []string        `json:"console,omitempty"`
	Network         []string        `json:"network,omitempty"`
	DurationMS      int64           `json:"duration_ms"`
	Truncated       bool            `json:"truncated,omitempty"`
	OmittedFailures int             `json:"omitted_failures,omitempty"`
}

// SuiteTotals summarises one suite run.
type SuiteTotals struct {
	Suite      string `json:"suite"`
	Status     string `json:"status"`
	Command    string `json:"command,omitempty"`
	Error      string `json:"error,omitempty"`
	Passed     int    `json:"passed"`
	Failed     int    `json:"failed"`
	Skipped    int    `json:"skipped"`
	DurationMS int64  `json:"duration_ms"`
}

// BundleFailure is a failure with a trimmed excerpt.
type BundleFailure struct {
	Suite       string       `json:"suite"`
	Test        string       `json:"test"`
	File        string       `json:"file,omitempty"`
	Line        int          `json:"line,omitempty"`
	Message     string       `json:"message,omitempty"`
	Excerpt     string       `json:"excerpt,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

// GitEvidence is the working-tree state at failure time.
type GitEvidence struct {
	DiffStat     string   `json:"diff_stat"`
	ChangedFiles []string `json:"changed_files"`
}

// Evidence builds the bundle for a finished Run. Everything text-like goes
// through secret redaction; the JSON form never exceeds 64 KB.
func Evidence(ctx context.Context, projectDir string, res *Result) (*EvidenceBundle, error) {
	b := &EvidenceBundle{Totals: []SuiteTotals{}, Failures: []BundleFailure{}}
	if res == nil {
		return b, nil
	}
	b.DurationMS = res.DurationMS
	var console, network []string
	var all []BundleFailure
	for _, sr := range res.Suites {
		b.Totals = append(b.Totals, SuiteTotals{
			Suite: cleanClip(sr.Kind, maxLine), Status: sr.Status, Command: cleanClip(sr.Command, 1000), Error: cleanClip(sr.Error, 2000),
			Passed: sr.Passed, Failed: sr.Failed, Skipped: sr.Skipped, DurationMS: sr.DurationMS,
		})
		fs := sr.Failures
		if len(fs) == 0 && (sr.Status == "timeout" || sr.Status == "error" || sr.Status == "cancelled") {
			fs = []Failure{{Suite: sr.Kind, Test: "(suite " + sr.Status + ")", Message: sr.Error, Output: sr.Error}}
		}
		for _, f := range fs {
			if len(all) >= maxFailures {
				b.OmittedFailures++
				b.Truncated = true
				continue
			}
			ex := excerpt(scrub(f.Output), maxExcerpt) // scrub first: secrets can span lines
			bf := BundleFailure{
				Suite: cleanClip(f.Suite, maxLine), Test: cleanClip(f.Test, maxLine), File: cleanClip(f.File, 1000), Line: f.Line,
				Message: cleanClip(f.Message, maxMessage), Excerpt: ex,
			}
			for _, a := range f.Attachments {
				bf.Attachments = append(bf.Attachments, Attachment{
					Name: cleanClip(a.Name, maxLine), ContentType: cleanClip(a.ContentType, maxLine), Path: cleanClip(a.Path, 2000),
				})
			}
			all = append(all, bf)
			for _, l := range f.Console {
				console = append(console, cleanClip(l, maxLine))
			}
			for _, l := range append(append([]string{bf.Message}, console...), strings.Split(ex, "\n")...) {
				if netErrRe.MatchString(l) {
					network = append(network, clip(strings.TrimSpace(l), maxLine))
				}
			}
		}
	}
	b.Failures = append(b.Failures, all...)
	b.Console, b.Network = dedupeCap(console, maxSideLines), dedupeCap(network, maxSideLines)
	b.Git = gitEvidence(ctx, projectDir)
	b.fit()
	return b, nil
}

// fit shrinks the bundle until its JSON is within maxBundleBytes.
func (b *EvidenceBundle) fit() {
	size := func() int { raw, _ := json.Marshal(b); return len(raw) }
	if size() <= maxBundleBytes {
		return
	}
	b.Truncated = true
	for _, n := range []int{15, 6, 0} {
		for i := range b.Failures {
			b.Failures[i].Excerpt = excerpt(b.Failures[i].Excerpt, n)
		}
		if size() <= maxBundleBytes {
			return
		}
		if n == 15 {
			b.Console, b.Network = dedupeCap(b.Console, 5), dedupeCap(b.Network, 5)
			if b.Git != nil {
				b.Git.DiffStat, b.Git.ChangedFiles = clip(b.Git.DiffStat, 2000), capStrings(b.Git.ChangedFiles, 40)
			}
		}
	}
	for len(b.Failures) > 0 && size() > maxBundleBytes {
		b.Failures = b.Failures[:len(b.Failures)-1]
		b.OmittedFailures++
	}
}

func gitEvidence(ctx context.Context, dir string) *GitEvidence {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	run := func(max int, args ...string) (string, bool) {
		full := append([]string{"-c", "core.fsmonitor=false"}, args...)
		cmd := exec.CommandContext(ctx, "git", full...)
		cmd.Dir = dir
		cmd.Env = append(minimalEnv(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
		out := capBuffer{max: max}
		cmd.Stdout = &out
		err := cmd.Run()
		return out.String(), err == nil
	}
	if out, ok := run(64, "rev-parse", "--is-inside-work-tree"); !ok || strings.TrimSpace(out) != "true" {
		return nil
	}
	stat, ok := run(maxGitOutput, "diff", "--no-ext-diff", "--no-textconv", "--stat", "HEAD")
	if !ok {
		return nil
	}
	names, ok := run(maxGitOutput, "diff", "--no-ext-diff", "--no-textconv", "--name-only", "-z", "HEAD")
	if !ok {
		return nil
	}
	g := &GitEvidence{DiffStat: cleanClip(strings.TrimSpace(stat), 8000), ChangedFiles: []string{}}
	for _, n := range strings.Split(names, "\x00") {
		if n != "" && len(g.ChangedFiles) < maxChanged {
			g.ChangedFiles = append(g.ChangedFiles, cleanClip(n, 500))
		}
	}
	return g
}

var scrubbers = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`), "[REDACTED PRIVATE KEY]"},
	{regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*`), "[REDACTED PRIVATE KEY]"}, // clipped block
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]*`), "[REDACTED]"},
	{regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://)[^\s/@:]+:[^\s/@]+@`), "${1}[REDACTED]@"},
	{regexp.MustCompile(`(?i)("?secret_?access_?key"?\s*[:=]\s*"?)[A-Za-z0-9/+=]{40}`), "${1}[REDACTED]"},
	{regexp.MustCompile(`\b([A-Z][A-Z0-9_]*(?:TOKEN|SECRET|PASSWORD|PASSWD|KEY)[A-Z0-9_]*\s*=\s*)("[^"\n]*"|'[^'\n]*'|[^\s"']+)`), "${1}[REDACTED]"},
	{regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), "[REDACTED]"},
}

// scrub masks credentials: the shared redact patterns plus PEM blocks, JWTs,
// URL userinfo, AWS keys and env-style secret assignments. Always scrub the
// whole string before clipping or splitting it into lines.
func scrub(s string) string {
	for _, sc := range scrubbers[:6] {
		s = sc.re.ReplaceAllString(s, sc.repl)
	}
	s = redact.Text(s)
	return scrubbers[6].re.ReplaceAllString(s, scrubbers[6].repl)
}

func cleanClip(s string, n int) string { return clip(scrub(s), n) }

// excerpt keeps at most n lines: the head and, mostly, the tail, where
// failure detail usually lives. Long lines are clipped.
func excerpt(s string, n int) string {
	s = strings.TrimSpace(stripANSI(s))
	if s == "" || n <= 0 {
		return ""
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = clip(strings.TrimRight(l, " \t\r"), maxLine)
	}
	if len(lines) <= n {
		return strings.Join(lines, "\n")
	}
	head := n / 3
	tailN := n - head - 1
	marker := fmt.Sprintf("... %d lines omitted ...", len(lines)-head-tailN)
	out := append(append(append([]string{}, lines[:head]...), marker), lines[len(lines)-tailN:]...)
	return strings.Join(out, "\n")
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

func capStrings(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func dedupeCap(in []string, n int) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range in {
		if l != "" && !seen[l] && len(out) < n {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}

// Markdown renders the bundle for handing to an agent.
func (b *EvidenceBundle) Markdown() string {
	var sb strings.Builder
	sb.WriteString("# QA evidence\n\n## Suites\n")
	if len(b.Totals) == 0 {
		sb.WriteString("No test suites were run.\n")
	}
	for _, t := range b.Totals {
		fmt.Fprintf(&sb, "- %s: %s (passed %d, failed %d, skipped %d, %.1fs)", t.Suite, t.Status, t.Passed, t.Failed, t.Skipped, float64(t.DurationMS)/1000)
		if t.Command != "" {
			fmt.Fprintf(&sb, " `%s`", t.Command)
		}
		if t.Error != "" {
			fmt.Fprintf(&sb, "\n  note: %s", firstLine(t.Error))
		}
		sb.WriteString("\n")
	}
	if len(b.Failures) > 0 {
		sb.WriteString("\n## Failures\n")
	}
	for i, f := range b.Failures {
		fmt.Fprintf(&sb, "\n### %d. [%s] %s\n", i+1, f.Suite, f.Test)
		if f.File != "" {
			loc := f.File
			if f.Line > 0 {
				loc = fmt.Sprintf("%s:%d", f.File, f.Line)
			}
			fmt.Fprintf(&sb, "Location: %s\n", loc)
		}
		if f.Message != "" {
			fmt.Fprintf(&sb, "Message: %s\n", f.Message)
		}
		if f.Excerpt != "" {
			fmt.Fprintf(&sb, "```\n%s\n```\n", f.Excerpt)
		}
		for _, a := range f.Attachments {
			fmt.Fprintf(&sb, "Attachment (%s): %s\n", a.Name, a.Path)
		}
	}
	section := func(title string, lines []string) {
		if len(lines) == 0 {
			return
		}
		fmt.Fprintf(&sb, "\n## %s\n", title)
		for _, l := range lines {
			fmt.Fprintf(&sb, "- %s\n", l)
		}
	}
	section("Browser console", b.Console)
	section("Network", b.Network)
	if b.Git != nil {
		sb.WriteString("\n## Git working tree vs HEAD\n")
		if len(b.Git.ChangedFiles) == 0 {
			sb.WriteString("No uncommitted changes to tracked files.\n")
		} else {
			fmt.Fprintf(&sb, "```\n%s\n```\n", b.Git.DiffStat)
		}
	}
	if b.Truncated {
		fmt.Fprintf(&sb, "\nNote: evidence was truncated (%d failures omitted).\n", b.OmittedFailures)
	}
	return sb.String()
}
