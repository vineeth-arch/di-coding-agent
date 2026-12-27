package acp

import (
	"context"
	"errors"
	"testing"
)

type denyLaunch struct{ seen LaunchIdentity }

func (d *denyLaunch) AllowLaunch(id LaunchIdentity) error {
	d.seen = id
	return errors.New("paid API is off")
}

func TestLaunchPolicyStopsAnAgentBeforeItsProcessStarts(t *testing.T) {
	policy := &denyLaunch{}
	m := NewManager(nil, Config{Root: t.TempDir()}, nil)
	m.SetLaunchPolicy(policy)
	env := map[string]string{"JAZ_ACP_CLAUDE_API_KEY": "test-key", "HOME": t.TempDir()}
	_, _, err := m.openConn(context.Background(), AgentClaude, AgentConfig{Command: "/does/not/exist"}, env, "", "", nil)
	if err == nil || err.Error() != "paid API is off" {
		t.Fatalf("err = %v", err)
	}
	if policy.seen.Agent != AgentClaude || policy.seen.AuthKind != AuthKindAPIKey {
		t.Fatalf("identity = %+v", policy.seen)
	}
}
