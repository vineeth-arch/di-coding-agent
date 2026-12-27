package acp

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Parity gate: every frame recorded from the real Claude adapter
// (scripts/record-claude-parity.ts) must use only session-update kinds,
// _meta keys and jetbrains.air keys this package translates. When an adapter
// bump makes Claude Code send something new, re-record the fixtures
// (scripts/adapter-canary.sh) and this test fails with the list, so a new
// Claude Code feature shows up as a red test instead of silently missing from
// the UI. Handle the new field in the translator first, then add it below.
var (
	parityKinds = parityset("user_message_chunk", "agent_message_chunk", "agent_thought_chunk", "tool_call",
		"tool_call_update", "plan", "available_commands_update", "current_mode_update", "config_option_update",
		"session_info_update", "usage_update", "async_task_spawned", "async_task_progress", "async_task_state_update")
	parityMetaKeys = parityset("jaz", "claudeCode", "jetbrains", "terminal_info", "terminal_output_delta", "terminal_exit",
		"_claude/model", "_claude/origin", "_claude/rateLimit", "promptSuggestions")
	parityAirKeys = parityset("version", "commandTitle", "asyncTasks", "contextCompaction", "subagent")
	// Agent->client requests the backend answers.
	parityRequests = parityset("session/request_permission", "_auth/status_update", "auth/status_update",
		"fs/read_text_file", "fs/write_text_file", "elicitation/create")
)

func TestClaudeParityGate(t *testing.T) {
	files, _ := filepath.Glob("testdata/claude-parity/*.jsonl")
	more, _ := filepath.Glob("testdata/claude-subagents/*.jsonl")
	files = append(files, more...)
	if len(files) == 0 {
		t.Fatal("no parity fixtures; run bun scripts/record-claude-parity.ts")
	}
	unknown := map[string]string{}
	for _, path := range files {
		if strings.HasSuffix(path, ".requests.jsonl") {
			parityLines(t, path, func(raw []byte) {
				var req struct{ Method string }
				if json.Unmarshal(raw, &req) != nil {
					t.Fatalf("%s: bad json", path)
				}
				if !strings.HasSuffix(req.Method, ":result") && !parityRequests[req.Method] {
					unknown["request "+req.Method] = path
				}
			})
			continue
		}
		parityLines(t, path, func(raw []byte) {
			var frame struct {
				Update struct {
					Kind string                     `json:"sessionUpdate"`
					Meta map[string]json.RawMessage `json:"_meta"`
				} `json:"update"`
			}
			if json.Unmarshal(raw, &frame) != nil {
				t.Fatalf("%s: bad json", path)
			}
			if !parityKinds[frame.Update.Kind] {
				unknown["sessionUpdate "+frame.Update.Kind] = path
			}
			for key, value := range frame.Update.Meta {
				if !parityMetaKeys[key] {
					unknown["_meta."+key] = path
				}
				if key != "jetbrains" {
					continue
				}
				var jb struct {
					Air map[string]json.RawMessage `json:"air"`
				}
				_ = json.Unmarshal(value, &jb)
				for air := range jb.Air {
					if !parityAirKeys[air] {
						unknown["_meta.jetbrains.air."+air] = path
					}
				}
			}
		})
	}
	if len(unknown) > 0 {
		keys := make([]string, 0, len(unknown))
		for k, path := range unknown {
			keys = append(keys, k+" (first seen in "+filepath.Base(path)+")")
		}
		sort.Strings(keys)
		t.Fatalf("Claude adapter sends fields Jaz does not translate yet:\n  %s", strings.Join(keys, "\n  "))
	}
}

func parityset(values ...string) map[string]bool {
	m := make(map[string]bool, len(values))
	for _, v := range values {
		m[v] = true
	}
	return m
}

func parityLines(t *testing.T, path string, fn func([]byte)) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 1<<20), 16<<20)
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			fn([]byte(line))
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
}
