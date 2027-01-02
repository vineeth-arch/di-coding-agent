package failover

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/providershub"
	"github.com/gluonfield/jaz/backend/internal/quota"
)

func ready(id string) providershub.ProviderView {
	return providershub.ProviderView{ID: id, Enabled: true, Health: providershub.HealthReady, Mode: providershub.ModeSubscription}
}

func left(percent float64) *quota.WindowQuota {
	return &quota.WindowQuota{RemainingPercent: &percent}
}

func limitHit(service *Service, session, current string) (HandoffResult, error) {
	return service.ExecuteHandoff(context.Background(), HandoffRequest{
		SessionID: session, TriggerError: "usage_limit_reached",
		Checkpoint: TaskCheckpoint{SessionID: session, CurrentProvider: current},
	})
}

func TestSelectionRespectsBothLimitWindowsAndStaleness(t *testing.T) {
	spent := quota.ProviderQuota{Provider: "claude", Session: left(80), Weekly: left(0)}
	stale := quota.ProviderQuota{Provider: "antigravity", Session: left(99), Availability: quota.StatusStale}
	for name, tc := range map[string]struct {
		mode   RoutingMode
		views  []string
		quotas []quota.ProviderQuota
		want   string
	}{
		"weekly limit spent":       {ModeAutoSafeFallback, []string{"claude", "grok"}, []quota.ProviderQuota{spent}, "grok"},
		"stale is ranked last":     {ModeAutoSafeFallback, []string{"antigravity", "grok"}, []quota.ProviderQuota{stale}, "grok"},
		"stale alone is allowed":   {ModeAutoSafeFallback, []string{"antigravity"}, []quota.ProviderQuota{stale}, "antigravity"},
		"highest quota ignores it": {ModeHighestQuota, []string{"antigravity", "grok"}, []quota.ProviderQuota{stale, {Provider: "grok", Session: left(5)}}, "grok"},
		"tightest window ranks": {ModeHighestQuota, []string{"claude", "grok"}, []quota.ProviderQuota{
			{Provider: "claude", Session: left(90), Weekly: left(2)}, {Provider: "grok", Session: left(40), Weekly: left(50)},
		}, "grok"},
	} {
		var views []providershub.ProviderView
		for _, id := range tc.views {
			views = append(views, ready(id))
		}
		service := NewService(&memSettings{}, fakeDirectory{views}, fakeQuota{quota.DashboardSnapshot{Providers: tc.quotas}}, nil)
		policy := DefaultPolicy()
		policy.Mode = tc.mode
		if _, err := service.SavePolicy(policy); err != nil {
			t.Fatal(err)
		}
		if result, err := limitHit(service, "s", "codex"); err != nil || result.SelectedProvider != tc.want {
			t.Errorf("%s: selected %q (%v), want %q", name, result.SelectedProvider, err, tc.want)
		}
	}
}

func TestProviderThatJustHitALimitIsSkippedForTenMinutes(t *testing.T) {
	service := NewService(&memSettings{}, fakeDirectory{[]providershub.ProviderView{ready("codex"), ready("claude")}}, nil, nil)
	now := time.Now()
	service.now = func() time.Time { return now }
	if result, err := limitHit(service, "one", "codex"); err != nil || result.SelectedProvider != "claude" {
		t.Fatalf("%+v %v", result, err)
	}
	if result, err := limitHit(service, "two", "claude"); err != nil || result.OK {
		t.Fatalf("switched back to a provider at its limit: %q %v", result.SelectedProvider, err)
	}
	now = now.Add(11 * time.Minute)
	if result, err := limitHit(service, "three", "claude"); err != nil || result.SelectedProvider != "codex" {
		t.Fatalf("after ten minutes: %q %v", result.SelectedProvider, err)
	}
}

type brokenDirectory struct{}

func (brokenDirectory) List(context.Context) ([]providershub.ProviderView, error) {
	return nil, errors.New("read provider policies: disk I/O error")
}

func TestProviderListErrorIsReported(t *testing.T) {
	service := NewService(&memSettings{}, brokenDirectory{}, nil, nil)
	if _, err := limitHit(service, "s", "codex"); err == nil {
		t.Fatal("a list error read as every provider being exhausted")
	}
}
