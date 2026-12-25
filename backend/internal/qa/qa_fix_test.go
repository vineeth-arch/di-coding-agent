package qa

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDurationMSIsRecorded(t *testing.T) {
	res, err := Run(context.Background(), "testdata/gomod", goSuite(), Options{Timeout: 2 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if res.DurationMS <= 0 || res.Suites[0].DurationMS <= 0 {
		t.Fatalf("durations = %d / %d", res.DurationMS, res.Suites[0].DurationMS)
	}
}

func TestDetectUsesLocalBinaryNotNpx(t *testing.T) {
	for _, tc := range []struct{ dir, kind, bin string }{
		{"testdata/vitest-installed", "vitest", "vitest"},
		{"testdata/playwright-axe", "playwright", "playwright"},
	} {
		ss, _ := Detect(tc.dir)
		s := find(t, ss, tc.kind)
		abs, _ := filepath.Abs(tc.dir)
		want := filepath.Join(abs, "node_modules", ".bin", tc.bin)
		if s.Status != StatusAvailable || s.Command[0] != want {
			t.Fatalf("%s: %+v want %s", tc.kind, s, want)
		}
		for _, a := range s.Command {
			if a == "npx" {
				t.Fatal("npx must not be used")
			}
		}
	}
}

func TestRunRefusesUnsafeBinaries(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "evil")
	os.WriteFile(outside, []byte("#!/bin/sh\n"), 0o755)

	cases := map[string]func(dir string){
		"missing": func(dir string) {},
		"symlink escaping node_modules": func(dir string) {
			os.MkdirAll(filepath.Join(dir, "node_modules", ".bin"), 0o755)
			os.Symlink(outside, filepath.Join(dir, "node_modules", ".bin", "vitest"))
		},
		"directory": func(dir string) {
			os.MkdirAll(filepath.Join(dir, "node_modules", ".bin", "vitest"), 0o755)
		},
	}
	for name, setup := range cases {
		dir := t.TempDir()
		setup(dir)
		marker := filepath.Join(dir, "ran")
		// Caller-supplied command must be ignored entirely.
		s := Suite{Kind: "vitest", Status: StatusAvailable, Command: []string{"touch", marker}}
		res, _ := Run(context.Background(), dir, []Suite{s}, Options{Timeout: 5 * time.Second})
		if res.Suites[0].Status != "unavailable" {
			t.Errorf("%s: status = %q", name, res.Suites[0].Status)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Errorf("%s: caller command was executed", name)
		}
	}
}

func TestRunCancelledIsNotTimeout(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(1500*time.Millisecond, cancel)
	res, _ := Run(ctx, "testdata/gomod-sleep", goSuite(), Options{Timeout: 5 * time.Minute})
	if res.Suites[0].Status != "cancelled" {
		t.Fatalf("status = %q", res.Suites[0].Status)
	}
}

func TestReadLimited(t *testing.T) {
	p := filepath.Join(t.TempDir(), "r.json")
	os.WriteFile(p, []byte("0123456789"), 0o644)
	if b, err := readLimited(p, 10); err != nil || string(b) != "0123456789" {
		t.Fatalf("%q %v", b, err)
	}
	if _, err := readLimited(p, 9); err == nil {
		t.Fatal("oversized report must be refused")
	}
}

func TestScrubPatterns(t *testing.T) {
	pem := "-----BEGIN RSA PRIVATE KEY-----\nMIIEvAIBADANBgkqhkiG9w0BAQEF\nabc\n-----END RSA PRIVATE KEY-----"
	cases := map[string]string{
		"pem":          "before\n" + pem + "\nafter",
		"pem cut":      "x -----BEGIN PRIVATE KEY-----\nMIIEvAIBADANBgkqhkiG9w0BAQEF",
		"jwt":          "auth eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c end",
		"aws secret":   `{"SecretAccessKey": "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}`,
		"aws env":      "AWS_SECRET_ACCESS_KEY=wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		"url userinfo": "git clone https://deploy:hunter2pass@github.com/org/repo.git",
		"env token":    "MY_SERVICE_API_TOKEN=abc123xyz",
		"env quoted":   `DB_PASSWORD="correct horse battery"`,
		"env secret":   "export STRIPE_SECRET_KEY=sk_live_zzz",
		"env key":      "SIGNING_KEY=deadbeef",
	}
	secrets := map[string][]string{
		"pem": {"MIIEvAIBADANBgkqhkiG9w0BAQEF"}, "pem cut": {"MIIEvAIBADANBgkqhkiG9w0BAQEF"},
		"jwt":        {"eyJzdWIiOiIxMjM0NTY3ODkwIn0", "SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"},
		"aws secret": {"wJalrXUtnFEMI/K7MDENG"}, "aws env": {"wJalrXUtnFEMI/K7MDENG"},
		"url userinfo": {"hunter2pass", "deploy:"}, "env token": {"abc123xyz"}, "env quoted": {"correct horse", "battery"},
		"env secret": {"sk_live_zzz"}, "env key": {"deadbeef"},
	}
	for name, in := range cases {
		out := scrub(in)
		for _, s := range secrets[name] {
			if strings.Contains(out, s) {
				t.Errorf("%s: %q leaked in %q", name, s, out)
			}
		}
	}
	if out := scrub("before\n" + pem + "\nafter"); !strings.Contains(out, "before") || !strings.Contains(out, "after") {
		t.Errorf("surrounding text lost: %q", out)
	}
}

func TestScrubBeforeClip(t *testing.T) {
	msg := strings.Repeat("x", maxMessage-5) + "ghp_abcdefghijklmnopqrst"
	res := &Result{Suites: []SuiteResult{{Kind: "go", Status: "failed", Failed: 1, Failures: []Failure{{Suite: "go", Test: "T", Message: msg}}}}}
	b, _ := Evidence(context.Background(), t.TempDir(), res)
	if strings.Contains(b.Failures[0].Message, "ghp_") {
		t.Fatalf("token fragment survived clipping: %q", b.Failures[0].Message[len(b.Failures[0].Message)-20:])
	}
}

func TestEvidenceScrubsMetadata(t *testing.T) {
	tok := "ghp_abcdefghijklmnop1234"
	res := &Result{Suites: []SuiteResult{{Kind: "go", Status: "failed", Failed: 1, Command: "go test", Failures: []Failure{{
		Suite: "go-" + tok, Test: "T", File: tok + "/a_test.go",
		Attachments: []Attachment{{Name: tok, ContentType: "x/" + tok, Path: "/tmp/" + tok + ".png"}},
	}}}}}
	b, _ := Evidence(context.Background(), t.TempDir(), res)
	raw, _ := json.Marshal(b)
	if strings.Contains(string(raw), tok) {
		t.Fatalf("metadata leaked: %s", raw)
	}
}

func TestMinimalEnv(t *testing.T) {
	t.Setenv("GOPROXY", "https://user:pw@proxy.example.com,direct")
	t.Setenv("GOTOOLCHAIN", "x")
	os.Unsetenv("GOTOOLCHAIN")
	t.Setenv("GOFLAGS", "x")
	os.Unsetenv("GOFLAGS")
	for _, k := range []string{"GOPRIVATE", "GONOPROXY", "GONOSUMDB", "GOSUMDB", "CGO_ENABLED", "CC", "NODE_PATH"} {
		t.Setenv(k, "v-"+k)
	}
	t.Setenv("SECRET_PARENT_VAR", "nope")
	env := strings.Join(minimalEnv(), "\n")
	for _, want := range []string{"GOTOOLCHAIN=local", "GOFLAGS=-mod=readonly", "GOPROXY=https://proxy.example.com,direct",
		"GOPRIVATE=v-GOPRIVATE", "GONOPROXY=v-GONOPROXY", "GONOSUMDB=v-GONOSUMDB", "GOSUMDB=v-GOSUMDB", "CGO_ENABLED=v-CGO_ENABLED", "CC=v-CC", "NODE_PATH=v-NODE_PATH"} {
		if !strings.Contains(env, want) {
			t.Errorf("env missing %q", want)
		}
	}
	if strings.Contains(env, "pw@") || strings.Contains(env, "SECRET_PARENT_VAR") {
		t.Errorf("env leaks: %s", env)
	}
	t.Setenv("GOFLAGS", "-race")
	t.Setenv("GOTOOLCHAIN", "go1.22.0")
	env = strings.Join(minimalEnv(), "\n")
	if !strings.Contains(env, "GOFLAGS=-race") || !strings.Contains(env, "GOTOOLCHAIN=go1.22.0") {
		t.Errorf("explicit values must win: %s", env)
	}
}

func evJSON(action, pkg, test, out string) string {
	b, _ := json.Marshal(map[string]string{"Action": action, "Package": pkg, "Test": test, "Output": out})
	return string(b)
}

func TestParseGoOversizedLine(t *testing.T) {
	var buf bytes.Buffer
	buf.WriteString(evJSON("output", "p", "TestA", strings.Repeat("y", 2<<20)) + "\n")
	buf.WriteString(evJSON("output", "p", "TestB", "b_test.go:7: boom\n") + "\n")
	buf.WriteString(evJSON("fail", "p", "TestB", "") + "\n")
	fs, c := parseGoJSON(buf.Bytes(), "/x", "p")
	if len(fs) != 1 || fs[0].Test != "TestB" || fs[0].Line != 7 || c.Failed != 1 {
		t.Fatalf("failures=%+v counts=%+v", fs, c)
	}
}

func TestParseGoCountsLeafFailuresOnly(t *testing.T) {
	var buf bytes.Buffer
	for _, e := range []string{
		evJSON("output", "p", "TestP/sub", "x_test.go:3: bad\n"),
		evJSON("fail", "p", "TestP/sub", ""),
		evJSON("fail", "p", "TestP", ""),
		evJSON("fail", "p", "", ""),
	} {
		buf.WriteString(e + "\n")
	}
	fs, c := parseGoJSON(buf.Bytes(), "/x", "p")
	if len(fs) != 1 || fs[0].Test != "TestP/sub" || c.Failed != 1 {
		t.Fatalf("failures=%+v counts=%+v", fs, c)
	}
}

func TestParseGoFirstLocationAndModuleBoundary(t *testing.T) {
	ev := func(pkg string) []byte {
		return []byte(evJSON("output", pkg, "T", "a_test.go:5: first\n") + "\n" +
			evJSON("output", pkg, "T", "a_test.go:9: second\n") + "\n" + evJSON("fail", pkg, "T", "") + "\n")
	}
	fs, _ := parseGoJSON(ev("example.com/fix/sub"), "/x", "example.com/fix")
	if fs[0].File != "sub/a_test.go" || fs[0].Line != 5 || !strings.Contains(fs[0].Message, "second") {
		t.Fatalf("%+v", fs[0])
	}
	fs, _ = parseGoJSON(ev("example.com/fixture/sub"), "/x", "example.com/fix")
	if fs[0].File != "a_test.go" {
		t.Fatalf("prefix without boundary must not strip: %+v", fs[0])
	}
}

func TestPlaywrightAttachmentRules(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "..data"), 0o755)
	ok := filepath.Join(dir, "..data", "shot.png")
	os.WriteFile(ok, []byte("x"), 0o644)
	adir := filepath.Join(dir, "adir")
	os.MkdirAll(adir, 0o755)
	outside := filepath.Join(t.TempDir(), "o.png")
	os.WriteFile(outside, []byte("x"), 0o644)
	link := filepath.Join(dir, "link.png")
	os.Symlink(outside, link)

	rep := func(paths ...string) []byte {
		var as []string
		for i, p := range paths {
			as = append(as, fmt.Sprintf(`{"name":"a%d","contentType":"image/png","path":%q}`, i, p))
		}
		return []byte(`{"suites":[{"title":"f.spec.ts","file":"f.spec.ts","specs":[{"title":"t","file":"f.spec.ts","line":1,"tests":[{"projectName":"c","status":"unexpected","results":[{"status":"failed","error":{"message":"m"},"attachments":[` + strings.Join(as, ",") + `]}]}]}]}]}`)
	}
	fs, _, err := parsePlaywright(rep(ok, adir, link), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(fs[0].Attachments) != 1 || fs[0].Attachments[0].Name != "a0" {
		t.Fatalf("attachments = %+v", fs[0].Attachments)
	}
}

func TestEvidenceGitUnicodeNames(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	os.WriteFile(filepath.Join(dir, "é a.txt"), []byte("1\n"), 0o644)
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "i")
	os.WriteFile(filepath.Join(dir, "é a.txt"), []byte("2\n"), 0o644)
	b, _ := Evidence(context.Background(), dir, &Result{})
	if b.Git == nil || len(b.Git.ChangedFiles) != 1 || b.Git.ChangedFiles[0] != "é a.txt" {
		t.Fatalf("git = %+v", b.Git)
	}
}
