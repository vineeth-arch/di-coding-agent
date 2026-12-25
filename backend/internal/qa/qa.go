// Package qa runs a project's own test suites and turns failures into an
// evidence bundle (failing tests, output excerpts, screenshots/traces, git
// diff) so a debugging agent gets real evidence instead of "tests failed".
//
// It never installs dependencies and only runs the exact commands listed in
// Detect.
package qa

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	if _, err := os.Stat(projectDir); err != nil {
		return nil, err
	}
	var out []Suite
	if exists(filepath.Join(projectDir, "go.mod")) {
		out = append(out, Suite{Kind: KindGo, Status: StatusAvailable, Command: []string{"go", "test", "-json", "./..."}})
	}
	deps := packageDeps(projectDir)
	if deps["vitest"] || hasConfig(projectDir, "vitest.config") {
		out = append(out, nodeSuite(projectDir, KindVitest, "vitest",
			[]string{"npx", "vitest", "run", "--reporter=json", "--outputFile=" + outputPlaceholder}))
	}
	if hasConfig(projectDir, "playwright.config") {
		out = append(out, nodeSuite(projectDir, KindPlaywright, "playwright",
			[]string{"npx", "playwright", "test", "--reporter=json"}))
	}
	if deps["@axe-core/playwright"] || deps["axe-core"] {
		out = append(out, Suite{Kind: KindAxe, Status: StatusPresent, Reason: "runs inside Playwright tests"})
	}
	return out, nil
}

func nodeSuite(dir, kind, bin string, cmd []string) Suite {
	s := Suite{Kind: kind, Status: StatusAvailable, Command: cmd}
	if !exists(filepath.Join(dir, "node_modules", ".bin", bin)) {
		s.Status, s.Reason = StatusUnavailable, reasonNoDeps
	}
	return s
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
