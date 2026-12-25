package qa

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func find(t *testing.T, ss []Suite, kind string) Suite {
	t.Helper()
	for _, s := range ss {
		if s.Kind == kind {
			return s
		}
	}
	t.Fatalf("suite %q not detected in %+v", kind, ss)
	return Suite{}
}

func TestDetectGo(t *testing.T) {
	ss, err := Detect("testdata/gomod")
	if err != nil {
		t.Fatal(err)
	}
	g := find(t, ss, "go")
	if g.Status != StatusAvailable || strings.Join(g.Command, " ") != "go test -json ./..." {
		t.Fatalf("go suite = %+v", g)
	}
}

func TestDetectVitestWithoutNodeModules(t *testing.T) {
	ss, _ := Detect("testdata/vitest-nodeps")
	v := find(t, ss, "vitest")
	if v.Status != StatusUnavailable || v.Reason != "dependencies not installed" {
		t.Fatalf("vitest = %+v", v)
	}
}

func TestDetectVitestInstalledAndConfigOnly(t *testing.T) {
	ss, _ := Detect("testdata/vitest-installed")
	if v := find(t, ss, "vitest"); v.Status != StatusAvailable || !strings.HasSuffix(v.Command[0], "vitest") {
		t.Fatalf("vitest = %+v", v)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "vitest.config.mts"), []byte("x"), 0o644)
	ss, _ = Detect(dir)
	if v := find(t, ss, "vitest"); v.Status != StatusUnavailable {
		t.Fatalf("config-only vitest = %+v", v)
	}
}

func TestDetectPlaywrightAndAxe(t *testing.T) {
	ss, _ := Detect("testdata/playwright")
	if p := find(t, ss, "playwright"); p.Status != StatusUnavailable {
		t.Fatalf("playwright = %+v", p)
	}
	for _, s := range ss {
		if s.Kind == "axe" {
			t.Fatal("axe must not be detected without dependency")
		}
	}
	ss, _ = Detect("testdata/playwright-axe")
	p := find(t, ss, "playwright")
	if p.Status != StatusAvailable || !strings.HasSuffix(strings.Join(p.Command, " "), "playwright test --reporter=json") {
		t.Fatalf("playwright = %+v", p)
	}
	if a := find(t, ss, "axe"); a.Status != StatusPresent {
		t.Fatalf("axe = %+v", a)
	}
}

func TestDetectEmpty(t *testing.T) {
	ss, err := Detect(t.TempDir())
	if err != nil || len(ss) != 0 {
		t.Fatalf("got %+v, %v", ss, err)
	}
}

func goSuite() []Suite {
	return []Suite{{Kind: "go", Status: StatusAvailable, Command: []string{"go", "test", "-json", "./..."}}}
}

func TestRunGoFixture(t *testing.T) {
	res, err := Run(context.Background(), "testdata/gomod", goSuite(), Options{Timeout: 2 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	sr := res.Suites[0]
	if sr.Status != "failed" || sr.Passed != 1 || sr.Failed != 1 || sr.Skipped != 1 {
		t.Fatalf("suite = %+v", sr)
	}
	if len(sr.Failures) != 1 {
		t.Fatalf("failures = %+v", sr.Failures)
	}
	f := sr.Failures[0]
	if f.Test != "TestAddBroken" || f.File != "a_test.go" || f.Line != 12 {
		t.Fatalf("failure = %+v", f)
	}
	if !strings.Contains(f.Output, "Add(2,2) = 4, want 5") || !strings.Contains(f.Output, "about to fail") {
		t.Fatalf("output = %q", f.Output)
	}
	if !strings.Contains(f.Message, "want 5") {
		t.Fatalf("message = %q", f.Message)
	}
}

func TestRunTimeout(t *testing.T) {
	start := time.Now()
	res, err := Run(context.Background(), "testdata/gomod-sleep", goSuite(), Options{Timeout: 4 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if res.Suites[0].Status != "timeout" {
		t.Fatalf("status = %q", res.Suites[0].Status)
	}
	if time.Since(start) > 40*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
	b, _ := Evidence(context.Background(), "testdata/gomod-sleep", res)
	if len(b.Failures) != 1 || !strings.Contains(b.Failures[0].Message, "timed out") {
		t.Fatalf("timeout evidence = %+v", b.Failures)
	}
}

func TestRunSkipsUnavailableAndAxe(t *testing.T) {
	ss, _ := Detect("testdata/playwright-axe")
	ss = append(ss, Suite{Kind: "vitest", Status: StatusUnavailable, Reason: "dependencies not installed"})
	res, _ := Run(context.Background(), "testdata/playwright-axe", ss[:0:0], Options{})
	if len(res.Suites) != 0 {
		t.Fatal("no suites expected")
	}
	res, _ = Run(context.Background(), "testdata/playwright-axe", []Suite{ss[len(ss)-1], find(t, ss, "axe")}, Options{})
	if len(res.Suites) != 1 || res.Suites[0].Status != "unavailable" || res.Suites[0].Error != "dependencies not installed" {
		t.Fatalf("suites = %+v", res.Suites)
	}
}

const vitestSample = `{"numTotalTests":4,"numPassedTests":1,"numFailedTests":2,"numPendingTests":1,"success":false,
"testResults":[
 {"name":"%DIR%/src/math.test.ts","status":"failed","message":"","assertionResults":[
  {"ancestorTitles":["math"],"fullName":"math adds","title":"adds","status":"passed","failureMessages":[]},
  {"ancestorTitles":["math"],"fullName":"math subtracts","title":"subtracts","status":"failed","location":{"line":12,"column":3},
   "failureMessages":["\u001b[31mAssertionError: expected 1 to be 2\u001b[39m\n    at src/math.test.ts:12:3"]},
  {"ancestorTitles":["math"],"fullName":"math todo","title":"todo","status":"pending","failureMessages":[]}]},
 {"name":"%DIR%/src/broken.test.ts","status":"failed","message":"Error: Failed to resolve import \"./nope\"","assertionResults":[]}
]}`

func TestParseVitest(t *testing.T) {
	dir := "/proj"
	fs, c, err := parseVitest([]byte(strings.ReplaceAll(vitestSample, "%DIR%", dir)), dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Passed != 1 || c.Failed != 2 || c.Skipped != 1 {
		t.Fatalf("counts = %+v", c)
	}
	if len(fs) != 2 {
		t.Fatalf("failures = %+v", fs)
	}
	if fs[0].Test != "math subtracts" || fs[0].File != "src/math.test.ts" || fs[0].Line != 12 ||
		!strings.Contains(fs[0].Message, "expected 1 to be 2") || strings.Contains(fs[0].Message, "\x1b") {
		t.Fatalf("f0 = %+v", fs[0])
	}
	if fs[1].File != "src/broken.test.ts" || !strings.Contains(fs[1].Message, "Failed to resolve import") {
		t.Fatalf("f1 = %+v", fs[1])
	}
}

func playwrightReport(shot, missing, trace string) string {
	return `{"config":{},"suites":[{"title":"login.spec.ts","file":"login.spec.ts","line":0,"column":0,
 "specs":[{"title":"works","ok":true,"file":"login.spec.ts","line":3,"column":1,"tests":[{"projectName":"chromium","status":"expected","results":[{"status":"passed","attachments":[]}]}]}],
 "suites":[{"title":"checkout","file":"login.spec.ts","line":5,"column":1,"specs":[
  {"title":"pays","ok":false,"file":"login.spec.ts","line":9,"column":5,"tests":[{"projectName":"chromium","status":"unexpected","results":[
    {"status":"failed","error":{"message":"\u001b[31mExpected: visible\u001b[39m","stack":"Error: Expected: visible\n   at login.spec.ts:11:5"},
     "errors":[],"stdout":[{"text":"console.error: Failed to load resource: net::ERR_CONNECTION_REFUSED\n"}],"stderr":[],
     "attachments":[{"name":"screenshot","contentType":"image/png","path":"` + shot + `"},
                    {"name":"video","contentType":"video/webm","path":"` + missing + `"},
                    {"name":"trace","contentType":"application/zip","path":"` + trace + `"}]}]}]},
  {"title":"skipped one","ok":true,"file":"login.spec.ts","line":20,"column":5,"tests":[{"projectName":"chromium","status":"skipped","results":[]}]}
 ]}]}],
 "errors":[],"stats":{"expected":1,"unexpected":1,"flaky":0,"skipped":1}}`
}

func TestParsePlaywrightAttachments(t *testing.T) {
	dir := t.TempDir()
	shot := filepath.Join(dir, "test-results", "shot.png")
	trace := filepath.Join(dir, "test-results", "trace.zip")
	os.MkdirAll(filepath.Dir(shot), 0o755)
	os.WriteFile(shot, []byte("png"), 0o644)
	os.WriteFile(trace, []byte("zip"), 0o644)
	outside := filepath.Join(t.TempDir(), "secret.png")
	os.WriteFile(outside, []byte("x"), 0o644)
	missing := filepath.Join(dir, "test-results", "gone.webm")

	fs, c, err := parsePlaywright([]byte(playwrightReport(shot, missing, trace)), dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Passed != 1 || c.Failed != 1 || c.Skipped != 1 {
		t.Fatalf("counts = %+v", c)
	}
	if len(fs) != 1 {
		t.Fatalf("failures = %+v", fs)
	}
	f := fs[0]
	if f.Test != "checkout > pays [chromium]" || f.File != "login.spec.ts" || f.Line != 11 {
		t.Fatalf("failure = %+v", f)
	}
	if !strings.Contains(f.Message, "Expected: visible") || strings.Contains(f.Message, "\x1b") || !strings.Contains(f.Output, "at login.spec.ts:11:5") {
		t.Fatalf("message/output = %q / %q", f.Message, f.Output)
	}
	if len(f.Attachments) != 2 || f.Attachments[0].Name != "screenshot" || f.Attachments[1].Name != "trace" {
		t.Fatalf("attachments = %+v", f.Attachments)
	}
	if len(f.Console) != 1 || !strings.Contains(f.Console[0], "ERR_CONNECTION_REFUSED") {
		t.Fatalf("console = %+v", f.Console)
	}

	fs, _, _ = parsePlaywright([]byte(playwrightReport(outside, missing, trace)), dir)
	if len(fs[0].Attachments) != 1 || fs[0].Attachments[0].Name != "trace" {
		t.Fatalf("outside-dir attachment must be dropped: %+v", fs[0].Attachments)
	}
}

func TestEvidenceCapsFailuresAndSize(t *testing.T) {
	var fails []Failure
	long := strings.Repeat("x", 400)
	for i := 0; i < 200; i++ {
		var lines []string
		for j := 0; j < 100; j++ {
			lines = append(lines, long)
		}
		fails = append(fails, Failure{Suite: "go", Test: "T" + string(rune('A'+i%26)), Message: "m", Output: strings.Join(lines, "\n")})
	}
	res := &Result{Suites: []SuiteResult{{Kind: "go", Status: "failed", Failed: 200, Failures: fails}}}
	b, err := Evidence(context.Background(), t.TempDir(), res)
	if err != nil {
		t.Fatal(err)
	}
	if !b.Truncated || len(b.Failures) > maxFailures || len(b.Failures) == 0 {
		t.Fatalf("truncated=%v failures=%d", b.Truncated, len(b.Failures))
	}
	raw, _ := json.Marshal(b)
	if len(raw) > maxBundleBytes {
		t.Fatalf("bundle %d bytes", len(raw))
	}
	if b.Totals[0].Failed != 200 {
		t.Fatalf("totals must keep real counts: %+v", b.Totals)
	}
}

func TestEvidenceExcerptLimit(t *testing.T) {
	var lines []string
	for i := 0; i < 100; i++ {
		lines = append(lines, "line")
	}
	res := &Result{Suites: []SuiteResult{{Kind: "go", Status: "failed", Failed: 1, Failures: []Failure{{Suite: "go", Test: "T", Output: strings.Join(lines, "\n")}}}}}
	b, _ := Evidence(context.Background(), t.TempDir(), res)
	if n := len(strings.Split(b.Failures[0].Excerpt, "\n")); n > 40 {
		t.Fatalf("excerpt lines = %d", n)
	}
	if b.Truncated {
		t.Fatal("excerpt trimming alone is not bundle truncation")
	}
}

func TestEvidenceRedaction(t *testing.T) {
	out := "token ghp_abcdefghijklmnop1234\nkey AKIAABCDEFGHIJKLMNOP\nAuthorization: Bearer abcdef1234567890xyz\nsk-abcdefghijklmnopqrst"
	res := &Result{Suites: []SuiteResult{{Kind: "go", Status: "failed", Failed: 1, Command: "go test",
		Failures: []Failure{{Suite: "go", Test: "T", Message: "got xoxb-1234567890-abcdef", Output: out}}}}}
	b, _ := Evidence(context.Background(), t.TempDir(), res)
	raw, _ := json.Marshal(b)
	md := b.Markdown()
	for _, secret := range []string{"ghp_abcdefghijklmnop1234", "AKIAABCDEFGHIJKLMNOP", "abcdef1234567890xyz", "sk-abcdefghijklmnopqrst", "xoxb-1234567890"} {
		if strings.Contains(string(raw), secret) || strings.Contains(md, secret) {
			t.Errorf("secret %q leaked", secret)
		}
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func TestEvidenceGit(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "init")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644)
	res := &Result{Suites: []SuiteResult{{Kind: "go", Status: "passed", Passed: 1}}}
	b, _ := Evidence(context.Background(), dir, res)
	if b.Git == nil || !strings.Contains(b.Git.DiffStat, "a.txt") || len(b.Git.ChangedFiles) != 1 || b.Git.ChangedFiles[0] != "a.txt" {
		t.Fatalf("git = %+v", b.Git)
	}
	if !strings.Contains(b.Markdown(), "a.txt") {
		t.Fatal("markdown should include git section")
	}
}

func TestEvidenceNoGit(t *testing.T) {
	b, _ := Evidence(context.Background(), t.TempDir(), &Result{})
	if b.Git != nil {
		t.Fatalf("git should be omitted: %+v", b.Git)
	}
}
