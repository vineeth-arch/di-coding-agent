package acp

import (
	"encoding/json"
	"fmt"
)

// pureModeReader is the store query behind a thread's pure_mode flag.
type pureModeReader interface {
	ThreadPureMode(threadID string) (bool, error)
}

// pureModeLaunch says what a pure-mode thread skips at launch: the Jaz prompt
// append and the jaztools MCP server, so the agent runs as stock Claude Code.
// A failed read counts as off so a thread never fails to start over it.
func pureModeLaunch(store pureModeReader, threadID string) (skipPromptAppend, skipJaztools bool) {
	pure, err := store.ThreadPureMode(threadID)
	pure = pure && err == nil
	return pure, pure
}

// applyPureMode strips Jaz's additions from a session request for a thread in
// pure mode: the appended system prompt (_meta.systemPrompt / _meta.rules) and
// every Jaz MCP server (jaztools, jaz_mcp proxy). The agent still loads the
// user's own Claude settings, plugins and MCP servers from CLAUDE_CONFIG_DIR.
// ponytail: Claude records the prompt at a conversation's first request, so
// switching an existing thread to pure mode only takes effect for new threads.
func (m *Manager) applyPureMode(threadID string, meta map[string]any, servers []json.RawMessage) (map[string]any, []json.RawMessage) {
	store, ok := m.store.(pureModeReader)
	if !ok {
		return meta, servers
	}
	skipPrompt, skipTools := pureModeLaunch(store, threadID)
	if skipPrompt && meta != nil {
		delete(meta, "systemPrompt")
		delete(meta, "rules")
	}
	if skipTools {
		servers = []json.RawMessage{}
	}
	return meta, servers
}

// storePureMode records a pure thread before its agent session starts; Claude
// fixes its system prompt on the first session/new.
func (m *Manager) storePureMode(threadID string, pure bool) error {
	if !pure {
		return nil
	}
	store, ok := m.store.(interface{ SetThreadPureMode(string, bool) error })
	if !ok {
		return fmt.Errorf("pure mode is not supported by this store")
	}
	if err := store.SetThreadPureMode(threadID, true); err != nil {
		return fmt.Errorf("set pure mode: %w", err)
	}
	return nil
}
