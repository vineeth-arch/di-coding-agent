package registry

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveRegistryNames guards against registry name drift. Opt in with
// DI_LIVE_REGISTRY=1; it talks to the real official MCP Registry.
func TestLiveRegistryNames(t *testing.T) {
	if os.Getenv("DI_LIVE_REGISTRY") != "1" {
		t.Skip("set DI_LIVE_REGISTRY=1 to query the live registry")
	}
	c := NewRemoteClient(RemoteOptions{})
	var recs []Recommendation
	for _, r := range rules {
		if r.registryName != "" {
			recs = append(recs, Recommendation{ID: r.id, registryName: r.registryName})
		}
	}
	if len(recs) == 0 {
		t.Fatal("no registry names to check")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	for _, r := range Resolve(ctx, c, recs) {
		if r.Registry == nil {
			t.Errorf("%s: registry name %q not found in the live registry", r.ID, r.registryName)
		} else {
			t.Logf("%s -> %s %s", r.ID, r.Registry.Name, r.Registry.Version)
		}
	}
}
