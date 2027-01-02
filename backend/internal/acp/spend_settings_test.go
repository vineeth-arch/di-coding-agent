package acp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type paidOff struct{}

func (paidOff) AllowLaunch(id LaunchIdentity) error {
	if id.AuthKind == AuthKindAPIKey {
		return errors.New("paid API is off")
	}
	return nil
}

// Claude Code reads a key from its own settings files, which no launch env
// shows, so those files decide who is billed too.
func TestClaudeSettingsThatBillAKeyNeedPaidAPI(t *testing.T) {
	const secret = "made-up-key-value"
	for _, tc := range []struct {
		name, file, body string
		paid             bool
	}{
		{name: "no settings"},
		{name: "nothing billed", file: "user", body: `{"env":{"ANTHROPIC_API_KEY":"","CLAUDE_CODE_USE_BEDROCK":"0","CLAUDE_CODE_USE_VERTEX":false,"LANG":"C"},"apiKeyHelper":""}`},
		{name: "api key", file: "user", body: `{"env":{"ANTHROPIC_API_KEY":"` + secret + `"}}`, paid: true},
		{name: "bearer token", file: "user", body: `{"env":{"ANTHROPIC_AUTH_TOKEN":"` + secret + `"}}`, paid: true},
		{name: "bedrock", file: "user", body: `{"env":{"CLAUDE_CODE_USE_BEDROCK":"1"}}`, paid: true},
		{name: "vertex", file: "user", body: `{"env":{"CLAUDE_CODE_USE_VERTEX":true}}`, paid: true},
		{name: "foundry", file: "user", body: `{"env":{"CLAUDE_CODE_USE_FOUNDRY":1}}`, paid: true},
		{name: "key helper", file: "user", body: `{"apiKeyHelper":"/bin/` + secret + `"}`, paid: true},
		{name: "broken file", file: "user", body: `{"env":{"ANTHROPIC_API_KEY":"` + secret, paid: true},
		{name: "unreadable file", file: "user-dir", paid: true},
		{name: "default config dir", file: "home", body: `{"apiKeyHelper":"x"}`, paid: true},
		{name: "project settings", file: "project", body: `{"env":{"ANTHROPIC_API_KEY":"` + secret + `"}}`, paid: true},
		{name: "local settings", file: "local", body: `{"apiKeyHelper":"x"}`, paid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, config, cwd := t.TempDir(), t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			for _, key := range []string{"ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "CLAUDE_CONFIG_DIR"} {
				t.Setenv(key, "")
			}
			env := map[string]string{"HOME": home, "CLAUDE_CONFIG_DIR": config}
			path := map[string]string{
				"user":     filepath.Join(config, "settings.json"),
				"user-dir": filepath.Join(config, "settings.json", "x"),
				"home":     filepath.Join(home, ".claude", "settings.json"),
				"project":  filepath.Join(cwd, ".claude", "settings.json"),
				"local":    filepath.Join(cwd, ".claude", "settings.local.json"),
			}[tc.file]
			if tc.file == "home" {
				delete(env, "CLAUDE_CONFIG_DIR")
			}
			if path != "" {
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			m := NewManager(nil, Config{Root: t.TempDir()}, nil)
			m.SetLaunchPolicy(paidOff{})
			_, _, err := m.openConn(context.Background(), AgentClaude, AgentConfig{Command: "/does/not/exist"}, env, cwd, "", nil)
			if err == nil {
				t.Fatal("launched a missing command")
			}
			if paid := strings.HasPrefix(err.Error(), "paid API is off"); paid != tc.paid {
				t.Fatalf("err = %v, want paid=%v", err, tc.paid)
			}
			if tc.paid && !strings.Contains(err.Error(), "settings") {
				t.Fatalf("err does not name the settings file: %v", err)
			}
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("err leaks the value: %v", err)
			}
		})
	}
}
