package acp

import (
	"encoding/json"
	"testing"
)

func TestJaztoolsOnlyKeepsTheJazToolsServer(t *testing.T) {
	servers := []json.RawMessage{
		json.RawMessage(`{"type":"http","name":"jaz_mcp","url":"u1","headers":[]}`),
		json.RawMessage(`{"type":"http","name":"jaztools","url":"u2","headers":[]}`),
	}
	got := jaztoolsOnly(servers)
	if len(got) != 1 || string(got[0]) != string(servers[1]) {
		t.Fatalf("got %s", got)
	}
	if got := jaztoolsOnly(nil); got == nil || len(got) != 0 {
		t.Fatalf("an empty list must stay an empty array for codex-acp: %#v", got)
	}
}
