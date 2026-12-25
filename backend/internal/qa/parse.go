package qa

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const maxStoredOutputLines = 400

var (
	ansiRe     = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	goFileLine = regexp.MustCompile(`^\s*([^\s:]+\.go):(\d+):\s?(.*)$`)
	netErrRe   = regexp.MustCompile(`(?i)net::ERR_|ECONNREFUSED|ENOTFOUND|fetch failed|failed to load resource`)
)

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

// relPath makes p relative to dir (already symlink-resolved) when it lives
// under it.
func relPath(dir, p string) string {
	if p == "" || !filepath.IsAbs(p) {
		return filepath.ToSlash(p)
	}
	if within(dir, p) {
		r, _ := filepath.Rel(dir, p)
		return filepath.ToSlash(r)
	}
	return filepath.ToSlash(p)
}

func resolveDir(dir string) string {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		return r
	}
	return dir
}

type goEvent struct {
	Action  string
	Package string
	Test    string
	Output  string
}

const maxEventLine = 1 << 20

// parseGoJSON parses `go test -json` output. Lines that are not JSON events
// (a killed run can leave a partial last line) and oversized lines are
// skipped without losing later events. Only leaf failures are reported: a
// parent test that fails merely because a subtest failed is not counted.
func parseGoJSON(data []byte, dir, module string) ([]Failure, Counts) {
	var (
		counts  Counts
		order   []string
		output  = map[string][]string{}
		failed  = map[string]goEvent{}
		pkgFail = map[string]bool{}
		pkgTest = map[string]bool{} // packages with at least one failed test
	)
	for len(data) > 0 {
		line := data
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			line, data = data[:i], data[i+1:]
		} else {
			data = nil
		}
		if len(line) > maxEventLine || len(line) == 0 {
			continue
		}
		var ev goEvent
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		key := ev.Package + "\x00" + ev.Test
		switch ev.Action {
		case "output":
			if len(output[key]) < maxStoredOutputLines {
				output[key] = append(output[key], strings.TrimRight(ev.Output, "\r\n"))
			}
		case "pass":
			if ev.Test != "" {
				counts.Passed++
			}
		case "skip":
			if ev.Test != "" {
				counts.Skipped++
			}
		case "fail":
			if ev.Test != "" {
				if _, dup := failed[key]; !dup {
					order = append(order, key)
				}
				failed[key] = ev
				pkgTest[ev.Package] = true
			} else {
				pkgFail[ev.Package] = true
			}
		}
	}
	var out []Failure
	for _, key := range order {
		ev := failed[key]
		if hasFailedSubtest(failed, ev) {
			continue
		}
		counts.Failed++
		out = append(out, goFailure(ev, output[key], module))
	}
	// Package failed without any failing test: build error, panic, or timeout.
	var pkgs []string
	for p := range pkgFail {
		if !pkgTest[p] {
			pkgs = append(pkgs, p)
		}
	}
	sort.Strings(pkgs)
	for _, p := range pkgs {
		lines := output[p+"\x00"]
		out = append(out, Failure{Suite: KindGo, Test: "(package) " + p, Output: strings.Join(lines, "\n"), Message: lastMeaningful(lines)})
		counts.Failed++
	}
	return out, counts
}

func hasFailedSubtest(failed map[string]goEvent, ev goEvent) bool {
	prefix := ev.Package + "\x00" + ev.Test + "/"
	for k := range failed {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

// goFailure uses the first file:line in the output as the location and the
// last one's text as the message.
func goFailure(ev goEvent, lines []string, module string) Failure {
	f := Failure{Suite: KindGo, Test: ev.Test, Output: strings.Join(lines, "\n")}
	pkgDir := ""
	if module != "" && strings.HasPrefix(ev.Package, module+"/") {
		pkgDir = strings.TrimPrefix(ev.Package, module+"/")
	}
	for _, l := range lines {
		if m := goFileLine.FindStringSubmatch(l); m != nil {
			if f.File == "" {
				n, _ := strconv.Atoi(m[2])
				f.File, f.Line = filepath.ToSlash(filepath.Join(pkgDir, m[1])), n
			}
			f.Message = strings.TrimSpace(m[3])
		}
	}
	if f.Message == "" {
		f.Message = lastMeaningful(lines)
	}
	return f
}

func lastMeaningful(lines []string) string {
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" || l == "FAIL" || strings.HasPrefix(l, "--- FAIL") || strings.HasPrefix(l, "FAIL\t") || strings.HasPrefix(l, "=== ") {
			continue
		}
		return l
	}
	return ""
}

// ---- Vitest (Jest-compatible JSON reporter) ----

type vitestReport struct {
	TestResults []struct {
		Name             string `json:"name"`
		Status           string `json:"status"`
		Message          string `json:"message"`
		AssertionResults []struct {
			FullName        string   `json:"fullName"`
			Title           string   `json:"title"`
			Status          string   `json:"status"`
			FailureMessages []string `json:"failureMessages"`
			Location        *struct {
				Line int `json:"line"`
			} `json:"location"`
		} `json:"assertionResults"`
	} `json:"testResults"`
}

func parseVitest(data []byte, dir string) ([]Failure, Counts, error) {
	var rep vitestReport
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, Counts{}, err
	}
	dir = resolveDir(dir)
	var (
		out []Failure
		c   Counts
	)
	for _, tr := range rep.TestResults {
		file := relPath(dir, tr.Name)
		anyFailed := false
		for _, a := range tr.AssertionResults {
			switch a.Status {
			case "passed":
				c.Passed++
			case "failed":
				c.Failed++
				anyFailed = true
				msg := stripANSI(strings.Join(a.FailureMessages, "\n"))
				name := a.FullName
				if name == "" {
					name = a.Title
				}
				f := Failure{Suite: KindVitest, Test: name, File: file, Message: firstLine(msg), Output: msg}
				if a.Location != nil {
					f.Line = a.Location.Line
				}
				out = append(out, f)
			default: // pending, skipped, todo, disabled
				c.Skipped++
			}
		}
		if !anyFailed && tr.Status == "failed" {
			// The file failed to load (import error, syntax error): no assertions ran.
			msg := stripANSI(tr.Message)
			c.Failed++
			out = append(out, Failure{Suite: KindVitest, Test: "(file) " + file, File: file, Message: firstLine(msg), Output: msg})
		}
	}
	return out, c, nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// ---- Playwright JSON reporter ----

type pwSuite struct {
	Title  string    `json:"title"`
	File   string    `json:"file"`
	Specs  []pwSpec  `json:"specs"`
	Suites []pwSuite `json:"suites"`
}

type pwSpec struct {
	Title string   `json:"title"`
	File  string   `json:"file"`
	Line  int      `json:"line"`
	Tests []pwTest `json:"tests"`
}

type pwTest struct {
	ProjectName string     `json:"projectName"`
	Status      string     `json:"status"`
	Results     []pwResult `json:"results"`
}

type pwError struct {
	Message  string `json:"message"`
	Stack    string `json:"stack"`
	Location *struct {
		File string `json:"file"`
		Line int    `json:"line"`
	} `json:"location"`
}

type pwResult struct {
	Status      string    `json:"status"`
	Error       *pwError  `json:"error"`
	Errors      []pwError `json:"errors"`
	Stdout      []pwText  `json:"stdout"`
	Stderr      []pwText  `json:"stderr"`
	Attachments []struct {
		Name        string `json:"name"`
		ContentType string `json:"contentType"`
		Path        string `json:"path"`
	} `json:"attachments"`
}

type pwText struct {
	Text string `json:"text"`
}

type pwReport struct {
	Suites []pwSuite `json:"suites"`
	Errors []pwError `json:"errors"`
}

func parsePlaywright(data []byte, dir string) ([]Failure, Counts, error) {
	raw := extractJSON(data)
	if raw == nil {
		return nil, Counts{}, errors.New("stdout contained no JSON report")
	}
	var rep pwReport
	if err := json.Unmarshal(raw, &rep); err != nil {
		return nil, Counts{}, err
	}
	dir = resolveDir(dir)
	var (
		out []Failure
		c   Counts
	)
	var walk func(s pwSuite, path []string)
	walk = func(s pwSuite, path []string) {
		if s.Title != "" && s.Title != s.File {
			path = append(path[:len(path):len(path)], s.Title)
		}
		for _, sp := range s.Specs {
			for _, t := range sp.Tests {
				switch t.Status {
				case "skipped":
					c.Skipped++
				case "unexpected":
					c.Failed++
					name := strings.Join(append(path[:len(path):len(path)], sp.Title), " > ")
					if t.ProjectName != "" {
						name += " [" + t.ProjectName + "]"
					}
					out = append(out, playwrightFailure(t, name, sp, dir))
				default: // expected, flaky
					c.Passed++
				}
			}
		}
		for _, sub := range s.Suites {
			walk(sub, path)
		}
	}
	for _, s := range rep.Suites {
		walk(s, nil)
	}
	for _, e := range rep.Errors {
		c.Failed++
		msg := stripANSI(e.Message)
		out = append(out, Failure{Suite: KindPlaywright, Test: "(global error)", Message: firstLine(msg), Output: joinNonEmpty(msg, stripANSI(e.Stack))})
	}
	return out, c, nil
}

func playwrightFailure(t pwTest, name string, sp pwSpec, dir string) Failure {
	f := Failure{Suite: KindPlaywright, Test: name, File: relPath(dir, sp.File), Line: sp.Line}
	var consoleSeen = map[string]bool{}
	resolvedDir := dir
	for _, r := range t.Results {
		errs := r.Errors
		if len(errs) == 0 && r.Error != nil {
			errs = []pwError{*r.Error}
		}
		if len(errs) > 0 && (r.Status == "failed" || r.Status == "timedOut" || f.Message == "") {
			e := errs[0]
			msg := stripANSI(e.Message)
			f.Message = firstLine(msg)
			f.Output = joinNonEmpty(msg, stripANSI(e.Stack))
			if f.Output == msg || strings.Contains(stripANSI(e.Stack), msg) {
				f.Output = joinNonEmpty(stripANSI(e.Stack), "")
				if f.Output == "" {
					f.Output = msg
				}
			}
			if e.Location != nil && e.Location.Line > 0 {
				f.File, f.Line = relPath(dir, e.Location.File), e.Location.Line
			} else if m := stackLoc.FindStringSubmatch(stripANSI(e.Stack)); m != nil && filepath.Base(m[1]) == filepath.Base(sp.File) {
				n, _ := strconv.Atoi(m[2])
				f.Line = n
			}
		}
		for _, tx := range append(append([]pwText{}, r.Stdout...), r.Stderr...) {
			for _, l := range strings.Split(strings.TrimRight(stripANSI(tx.Text), "\n"), "\n") {
				if l = strings.TrimSpace(l); l != "" && !consoleSeen[l] && len(f.Console) < 50 {
					consoleSeen[l] = true
					f.Console = append(f.Console, l)
				}
			}
		}
		for _, a := range r.Attachments {
			if p, ok := existingUnder(dir, resolvedDir, a.Path); ok {
				f.Attachments = append(f.Attachments, Attachment{Name: a.Name, ContentType: a.ContentType, Path: p})
			}
		}
	}
	return f
}

var stackLoc = regexp.MustCompile(`([^\s():]+\.(?:ts|js|tsx|jsx|mts|mjs)):(\d+):\d+`)

func joinNonEmpty(a, b string) string {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "\n" + b
}

// existingUnder returns the resolved absolute path when p is an existing
// regular file inside dir (dir must already be symlink-resolved).
func existingUnder(dir, resolvedDir, p string) (string, bool) {
	if p == "" {
		return "", false
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	rp, err := filepath.EvalSymlinks(p)
	if err != nil || !within(resolvedDir, rp) {
		return "", false
	}
	if st, err := os.Stat(rp); err != nil || !st.Mode().IsRegular() {
		return "", false
	}
	return rp, true
}

// extractJSON returns the JSON object in data, tolerating log noise around it.
func extractJSON(data []byte) []byte {
	data = bytes.TrimSpace(data)
	if json.Valid(data) {
		return data
	}
	i, j := bytes.IndexByte(data, '{'), bytes.LastIndexByte(data, '}')
	for i >= 0 && j > i {
		if cand := data[i : j+1]; json.Valid(cand) {
			return cand
		}
		next := bytes.IndexByte(data[i+1:], '{')
		if next < 0 {
			break
		}
		i += 1 + next
	}
	return nil
}
