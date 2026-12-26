// Package qa runs a project's own test suites and turns failures into an
// evidence bundle (failing tests, output excerpts, screenshots/traces, git
// diff) so a debugging agent gets real evidence instead of "tests failed".
//
// It never installs dependencies and only runs the exact commands listed in
// Detect.
package qa

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// Suite kinds.
const (
	KindGo         = "go"
	KindVitest     = "vitest"
	KindPlaywright = "playwright"
	KindAxe        = "axe"
)

// Suite statuses reported by Detect.
const (
	StatusAvailable   = "available"
	StatusUnavailable = "unavailable"
	StatusPresent     = "present" // informational only, never run on its own
)

// Suite is a test suite found in a project.
type Suite struct {
	Kind    string   `json:"kind"`
	Status  string   `json:"status"`
	Reason  string   `json:"reason,omitempty"`
	Command []string `json:"command,omitempty"`
}

const reasonNoDeps = "dependencies not installed"

// outputPlaceholder in a command is replaced with a temp file path at Run time.
const outputPlaceholder = "<tmp>"

// Detect reports the suites present in projectDir without running anything.
func Detect(projectDir string) ([]Suite, error) {
	dir, err := filepath.Abs(projectDir)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(dir); err != nil {
		return nil, err
	}
	var out []Suite
	if exists(filepath.Join(dir, "go.mod")) {
		out = append(out, makeSuite(KindGo, dir))
	}
	deps := packageDeps(dir)
	if deps["vitest"] || hasConfig(dir, "vitest.config") {
		out = append(out, makeSuite(KindVitest, dir))
	}
	if hasConfig(dir, "playwright.config") {
		out = append(out, makeSuite(KindPlaywright, dir))
	}
	if deps["@axe-core/playwright"] || deps["axe-core"] {
		out = append(out, Suite{Kind: KindAxe, Status: StatusPresent, Reason: "runs inside Playwright tests"})
	}
	return out, nil
}

func makeSuite(kind, dir string) Suite {
	cmd, reason := canonicalCommand(kind, dir)
	if reason != "" {
		return Suite{Kind: kind, Status: StatusUnavailable, Reason: reason}
	}
	return Suite{Kind: kind, Status: StatusAvailable, Command: cmd}
}

// canonicalCommand is the only place commands are defined. Run rebuilds the
// command from the suite kind and never trusts a caller-supplied one. Node
// tools run from the project's own node_modules/.bin, never through npx, so
// nothing can be downloaded.
func canonicalCommand(kind, dir string) ([]string, string) {
	switch kind {
	case KindGo:
		return []string{"go", "test", "-json", "./..."}, ""
	case KindVitest:
		bin, reason := localBin(dir, "vitest")
		if reason != "" {
			return nil, reason
		}
		return []string{bin, "run", "--reporter=json", "--outputFile=" + outputPlaceholder}, ""
	case KindPlaywright:
		bin, reason := localBin(dir, "playwright")
		if reason != "" {
			return nil, reason
		}
		return []string{bin, "test", "--reporter=json"}, ""
	}
	return nil, "suite kind is not runnable"
}

// localBin returns node_modules/.bin/<name> if it is a regular file, or a
// symlink resolving to one inside the project's node_modules.
func localBin(dir, name string) (string, string) {
	if runtime.GOOS == "windows" {
		name += ".cmd"
	}
	nm := filepath.Join(dir, "node_modules")
	p := filepath.Join(nm, ".bin", name)
	if _, err := os.Lstat(p); err != nil {
		return "", reasonNoDeps
	}
	const bad = "binary is not a regular file inside node_modules"
	rp, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", bad
	}
	rnm, err := filepath.EvalSymlinks(nm)
	if err != nil || !within(rnm, rp) {
		return "", bad
	}
	if st, err := os.Stat(rp); err != nil || !st.Mode().IsRegular() {
		return "", bad
	}
	return p, ""
}

// within reports whether p is strictly inside base.
func within(base, p string) bool {
	rel, err := filepath.Rel(base, p)
	if err != nil || rel == "." || rel == ".." {
		return false
	}
	return !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func hasConfig(dir, prefix string) bool {
	for _, ext := range []string{".ts", ".js", ".mts", ".mjs", ".cts", ".cjs"} {
		if exists(filepath.Join(dir, prefix+ext)) {
			return true
		}
	}
	return false
}

func packageDeps(dir string) map[string]bool {
	deps := map[string]bool{}
	raw, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return deps
	}
	var pkg map[string]json.RawMessage
	if json.Unmarshal(raw, &pkg) != nil {
		return deps
	}
	for _, field := range []string{"dependencies", "devDependencies", "peerDependencies", "optionalDependencies"} {
		var m map[string]string
		if json.Unmarshal(pkg[field], &m) == nil {
			for k := range m {
				deps[strings.TrimSpace(k)] = true
			}
		}
	}
	return deps
}

// RunnableKinds are the suite kinds a caller may request by name.
var RunnableKinds = []string{KindGo, KindVitest, KindPlaywright}

// ErrUnknownSuite and ErrNoMatchingSuite are matched with errors.Is.
var (
	ErrUnknownSuite    = errors.New("unknown suite")
	ErrNoMatchingSuite = errors.New("no matching suite")
)

// suiteError carries a caller-facing message and unwraps to a sentinel.
type suiteError struct {
	msg      string
	sentinel error
}

func (e *suiteError) Error() string { return e.msg }
func (e *suiteError) Unwrap() error { return e.sentinel }

// ValidateSuiteNames errors on any requested kind that is not runnable. It
// needs no detection, so callers can reject bad input before doing work.
func ValidateSuiteNames(requested []string) error {
	for _, k := range requested {
		if k = strings.TrimSpace(k); !slices.Contains(RunnableKinds, k) {
			return &suiteError{fmt.Sprintf("unknown suite %q; valid suites: %s", k, strings.Join(RunnableKinds, ", ")), ErrUnknownSuite}
		}
	}
	return nil
}

// FilterSuites narrows detected to the requested kinds. An empty request keeps
// everything. It errors on an unknown kind, or when nothing detected matches.
func FilterSuites(requested []string, detected []Suite) ([]Suite, error) {
	if len(requested) == 0 {
		return detected, nil
	}
	if err := ValidateSuiteNames(requested); err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, k := range requested {
		want[strings.TrimSpace(k)] = true
	}
	var kept []Suite
	for _, s := range detected {
		if want[s.Kind] {
			kept = append(kept, s)
		}
	}
	if len(kept) == 0 {
		return nil, &suiteError{fmt.Sprintf("none of the requested suites (%s) were detected in this project", strings.Join(requested, ", ")), ErrNoMatchingSuite}
	}
	return kept, nil
}
