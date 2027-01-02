package acp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// claudeSettingsBilling says why Claude's own settings make this launch bill
// per use, or "" when they do not. The adapter loads the user settings and the
// thread folder's project and local ones. A file that cannot be understood
// counts, as it may hold a key. Values are never returned.
func claudeSettingsBilling(env map[string]string, cwd string) string {
	dir := env["CLAUDE_CONFIG_DIR"]
	if dir == "" {
		dir = filepath.Join(env["HOME"], ".claude")
	}
	paths := []string{filepath.Join(dir, "settings.json")}
	if cwd != "" {
		if !filepath.IsAbs(dir) {
			paths[0] = filepath.Join(cwd, paths[0])
		}
		paths = append(paths, filepath.Join(cwd, ".claude", "settings.json"), filepath.Join(cwd, ".claude", "settings.local.json"))
	}
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		var settings struct {
			Env          map[string]any `json:"env"`
			APIKeyHelper string         `json:"apiKeyHelper"`
		}
		if err != nil || json.Unmarshal(raw, &settings) != nil {
			return "Claude settings file " + path + " cannot be read, so it may hold an API key"
		}
		billed := settings.APIKeyHelper != ""
		for _, key := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"} {
			value, _ := settings.Env[key].(string)
			billed = billed || value != ""
		}
		for _, key := range []string{"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"} {
			if value := settings.Env[key]; value != nil {
				v := strings.ToLower(strings.TrimSpace(fmt.Sprint(value)))
				billed = billed || v != "" && v != "0" && v != "false"
			}
		}
		if billed {
			return "Claude settings file " + path + " sets up per-use billing"
		}
	}
	return ""
}
