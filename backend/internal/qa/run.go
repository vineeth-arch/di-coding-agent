package qa

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	defaultTimeout   = 10 * time.Minute
	defaultMaxOutput = 16 << 20
	killGrace        = 5 * time.Second
)

// Options tunes Run.
type Options struct {
	Timeout   time.Duration // per suite, default 10 minutes
	MaxOutput int           // bytes captured per stream, default 16 MiB
}

// Counts are pass/fail/skip totals for one suite.
type Counts struct {
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
}

// Attachment is a file produced by a test (screenshot, trace, video).
type Attachment struct {
	Name        string `json:"name"`
	ContentType string `json:"content_type,omitempty"`
	Path        string `json:"path"`
}

// Failure is one failed test with the raw evidence the runner produced.
type Failure struct {
	Suite       string       `json:"suite"`
	Test        string       `json:"test"`
	File        string       `json:"file,omitempty"`
	Line        int          `json:"line,omitempty"`
	Message     string       `json:"message,omitempty"`
	Output      string       `json:"output,omitempty"`
	Console     []string     `json:"console,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
}

// SuiteResult is the outcome of one suite. Status is one of passed, failed,
// timeout, error, canceled or unavailable.
type SuiteResult struct {
	Kind       string    `json:"kind"`
	Status     string    `json:"status"`
	Command    string    `json:"command,omitempty"`
	Error      string    `json:"error,omitempty"`
	DurationMS int64     `json:"duration_ms"`
	Passed     int       `json:"passed"`
	Failed     int       `json:"failed"`
	Skipped    int       `json:"skipped"`
	Failures   []Failure `json:"failures,omitempty"`
}

// Result is the outcome of Run.
type Result struct {
	Suites     []SuiteResult `json:"suites"`
	DurationMS int64         `json:"duration_ms"`
}

// Run runs every available suite sequentially in projectDir. Unavailable
// suites are reported with their reason; informational suites (axe) are skipped.
func Run(ctx context.Context, projectDir string, suites []Suite, opts Options) (*Result, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.MaxOutput <= 0 {
		opts.MaxOutput = defaultMaxOutput
	}
	dir, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	start := time.Now()
	res := &Result{}
	for _, s := range suites {
		switch s.Status {
		case StatusAvailable:
			res.Suites = append(res.Suites, runSuite(ctx, dir, s, opts))
		case StatusUnavailable:
			res.Suites = append(res.Suites, SuiteResult{Kind: s.Kind, Status: "unavailable", Error: s.Reason})
		}
	}
	res.DurationMS = time.Since(start).Milliseconds()
	return res, nil
}

func runSuite(ctx context.Context, dir string, s Suite, opts Options) (sr SuiteResult) {
	sr = SuiteResult{Kind: s.Kind}
	start := time.Now()
	defer func() { sr.DurationMS = time.Since(start).Milliseconds() }()

	// Rebuild the command and re-verify binaries right before exec.
	command, reason := canonicalCommand(s.Kind, dir)
	if reason != "" {
		sr.Status, sr.Error = "unavailable", reason
		return sr
	}
	sr.Command = strings.Join(command, " ")

	tmp, err := os.MkdirTemp("", "di-qa-")
	if err != nil {
		sr.Status, sr.Error = "error", err.Error()
		return sr
	}
	defer os.RemoveAll(tmp)
	outFile := filepath.Join(tmp, "report.json")
	args := make([]string, len(command))
	for i, a := range command {
		args[i] = strings.ReplaceAll(a, outputPlaceholder, outFile)
	}

	rctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	cmd := exec.CommandContext(rctx, args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = minimalEnv()
	var stdout, stderr capBuffer
	stdout.max, stderr.max = opts.MaxOutput, opts.MaxOutput/4
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	setProcessGroup(cmd, killGrace)

	runErr := cmd.Run()
	killGroup(cmd) // webServer/worker children must not outlive the run
	switch {
	case ctx.Err() != nil:
		sr.Status, sr.Error = "cancelled", ctx.Err().Error()
	case errors.Is(rctx.Err(), context.DeadlineExceeded):
		// Only our own per-suite deadline counts as a timeout.
		sr.Status = "timeout"
		sr.Error = fmt.Sprintf("suite timed out after %s", opts.Timeout)
	}

	var (
		failures []Failure
		counts   Counts
		perr     error
	)
	switch s.Kind {
	case KindGo:
		failures, counts = parseGoJSON(stdout.Bytes(), dir, goModule(dir))
	case KindVitest:
		var raw []byte
		if raw, perr = readLimited(outFile, opts.MaxOutput); perr == nil {
			failures, counts, perr = parseVitest(raw, dir)
		}
	case KindPlaywright:
		failures, counts, perr = parsePlaywright(stdout.Bytes(), dir)
	}
	sr.Passed, sr.Failed, sr.Skipped, sr.Failures = counts.Passed, counts.Failed, counts.Skipped, failures
	if sr.Status != "" { // timeout or canceled; keep partial results
		return sr
	}
	switch {
	case perr != nil:
		sr.Status = "error"
		sr.Error = fmt.Sprintf("no usable %s report (%v); %s", s.Kind, perr, tail(stderr.String(), 2000))
		if runErr == nil {
			sr.Error = fmt.Sprintf("no usable %s report: %v", s.Kind, perr)
		}
	case counts.Failed > 0 || len(failures) > 0:
		sr.Status = "failed"
	case runErr != nil:
		// Non-zero exit with no failing tests: build error, config error, etc.
		sr.Status = "error"
		sr.Error = tail(strings.TrimSpace(stderr.String()+"\n"+nonJSONTail(stdout.String())), 2000)
		if sr.Error == "" {
			sr.Error = runErr.Error()
		}
	default:
		sr.Status = "passed"
	}
	return sr
}

var envAllow = []string{
	"PATH", "HOME", "USER", "LOGNAME", "TMPDIR", "TEMP", "TMP", "LANG", "LC_ALL", "SystemRoot",
	"GOPATH", "GOCACHE", "GOMODCACHE", "GOROOT", "GOENV", "GOPRIVATE", "GONOPROXY", "GONOSUMDB", "GOSUMDB",
	"CGO_ENABLED", "CC", "NODE_PATH", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "PLAYWRIGHT_BROWSERS_PATH",
}

var proxyUserinfo = regexp.MustCompile(`(://)[^/@,|\s]*@`)

// minimalEnv passes through only what toolchains need; secrets in the parent
// environment never reach project test code. GOTOOLCHAIN=local and
// GOFLAGS=-mod=readonly (unless set) stop the runner downloading a toolchain
// or rewriting go.mod.
func minimalEnv() []string {
	var env []string
	for _, k := range envAllow {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	if v, ok := os.LookupEnv("GOPROXY"); ok {
		env = append(env, "GOPROXY="+proxyUserinfo.ReplaceAllString(v, "$1"))
	}
	if v, ok := os.LookupEnv("GOTOOLCHAIN"); ok {
		env = append(env, "GOTOOLCHAIN="+v)
	} else {
		env = append(env, "GOTOOLCHAIN=local")
	}
	if v, ok := os.LookupEnv("GOFLAGS"); ok {
		env = append(env, "GOFLAGS="+v)
	} else {
		env = append(env, "GOFLAGS=-mod=readonly")
	}
	return append(env, "CI=1", "FORCE_COLOR=0", "NO_COLOR=1", "TERM=dumb", "npm_config_yes=false")
}

// readLimited reads a report file, refusing anything larger than max bytes.
func readLimited(path string, max int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > max {
		return nil, fmt.Errorf("report larger than %d bytes", max)
	}
	return b, nil
}

// capBuffer keeps the first max bytes and drops the rest.
type capBuffer struct {
	buf bytes.Buffer
	max int
}

func (c *capBuffer) Write(p []byte) (int, error) {
	if room := c.max - c.buf.Len(); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		c.buf.Write(p[:room])
	}
	return len(p), nil
}
func (c *capBuffer) Bytes() []byte  { return c.buf.Bytes() }
func (c *capBuffer) String() string { return c.buf.String() }

func tail(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return "..." + s[len(s)-n:]
	}
	return s
}

func nonJSONTail(s string) string {
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(l), "{") {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

func goModule(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(raw), "\n") {
		if f := strings.Fields(l); len(f) == 2 && f[0] == "module" {
			return strings.Trim(f[1], `"`)
		}
	}
	return ""
}
