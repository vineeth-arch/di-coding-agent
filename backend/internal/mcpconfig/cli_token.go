package mcpconfig

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// cliTokens maps a bearer token variable to the signed-in CLI that holds the
// same credential, so a plugin works without copying the token into the
// environment every agent process inherits.
var cliTokens = map[string][]string{
	"GITHUB_PAT_TOKEN": {"gh", "auth", "token"},
}

func cliToken(envVar string) string {
	cmd, ok := cliTokens[envVar]
	if !ok {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, cmd[0], cmd[1:]...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
