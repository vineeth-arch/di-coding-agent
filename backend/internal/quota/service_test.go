package quota

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

type fakeRunner struct {
	available bool
	version   string
	usageJSON []byte
	err       error
}

func (f fakeRunner) Available() (string, bool) { return f.version, f.available }
func (f fakeRunner) UsageJSON(context.Context, string) ([]byte, error) {
	return f.usageJSON, f.err
}
func (f fakeRunner) CostJSON(context.Context, string) ([]byte, error) { return nil, nil }
func (f fakeRunner) GuardJSON(context.Context, string, float64) ([]byte, error) {
	return nil, nil
}

type fakeSettingStore struct {
	vals map[string]storage.Setting
}

func (f *fakeSettingStore) LoadSetting(ns, key string) (storage.Setting, error) {
	v, ok := f.vals[ns+"/"+key]
	if !ok {
		return storage.Setting{}, storage.ErrSettingNotFound
	}
	return v, nil
}

func (f *fakeSettingStore) SaveSetting(ns, key string, val json.RawMessage) (storage.Setting, error) {
	if f.vals == nil {
		f.vals = map[string]storage.Setting{}
	}
	s := storage.Setting{Namespace: ns, Key: key, Value: val}
	f.vals[ns+"/"+key] = s
	return s, nil
}

func (f *fakeSettingStore) DeleteSetting(ns, key string) error {
	delete(f.vals, ns+"/"+key)
	return nil
}

func (f *fakeSettingStore) ListSettings(string) ([]storage.Setting, error) { return nil, nil }

func TestQuotaParsesLiveCodexBarPayloadAndThresholds(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	payload := `[{
		"provider":"codex",
		"source":"oauth",
		"usage":{
			"accountEmail":"user@example.com",
			"loginMethod":"plus",
			"updatedAt":"2026-12-16T11:58:00Z",
			"dataConfidence":"exact",
			"primary":{"usedPercent":100,"resetsAt":"2026-12-16T12:43:00Z","windowMinutes":300},
			"secondary":{"usedPercent":31,"resetsAt":"2026-12-23T02:33:00Z","windowMinutes":10080}
		}
	}]`

	svc := NewService(fakeRunner{available: true, version: "0.87.0", usageJSON: []byte(payload)}, &fakeSettingStore{}, nil)
	svc.now = func() time.Time { return now }

	snap := svc.Snapshot(context.Background(), true)
	if !snap.CodexBarAvailable {
		t.Fatal("expected CodexBarAvailable=true")
	}

	var codex *ProviderQuota
	var claude *ProviderQuota
	for i := range snap.Providers {
		switch snap.Providers[i].Provider {
		case "codex":
			codex = &snap.Providers[i]
		case "claude":
			claude = &snap.Providers[i]
		}
	}
	if codex == nil || codex.Availability != StatusAvailable || codex.Alert != AlertExhausted {
		t.Fatalf("unexpected codex quota: %+v", codex)
	}
	if codex.Session == nil || *codex.Session.RemainingPercent != 0 {
		t.Fatalf("expected 0%% session remaining, got %+v", codex.Session)
	}
	if claude == nil || claude.Availability != StatusUnknown || claude.Provenance != ProvenanceUnknown || claude.Session != nil {
		t.Fatalf("missing provider must remain Unknown without fabricated numbers, got %+v", claude)
	}
}

func TestQuotaMarksStaleSnapshotsSeparately(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 30, 0, 0, time.UTC)
	payload := `[{
		"provider":"claude",
		"source":"cli",
		"usage":{
			"updatedAt":"2026-12-16T12:00:00Z",
			"primary":{"usedPercent":86}
		}
	}]`

	svc := NewService(fakeRunner{available: true, usageJSON: []byte(payload)}, &fakeSettingStore{}, nil)
	svc.now = func() time.Time { return now }

	snap := svc.Snapshot(context.Background(), true)
	for _, p := range snap.Providers {
		if p.Provider == "claude" {
			if p.Availability != StatusStale || p.Alert != AlertCheckpoint {
				t.Fatalf("expected stale + checkpoint alert at 14%% remaining, got %+v", p)
			}
			return
		}
	}
	t.Fatal("claude entry missing")
}

func TestQuotaParsesPerModelExtraWindows(t *testing.T) {
	now := time.Date(2026, 12, 17, 4, 10, 0, 0, time.UTC)
	payload := `[{"provider":"claude","source":"claude","usage":{"updatedAt":"2026-12-17T04:09:33Z",
		"primary":{"usedPercent":13,"windowMinutes":300,"resetsAt":"2026-12-17T08:30:00Z"},
		"secondary":{"usedPercent":52,"windowMinutes":10080,"resetsAt":"2026-12-22T20:00:00Z"},
		"extraRateWindows":[{"title":"Fable only","window":{"usedPercent":20,"windowMinutes":10080,"resetsAt":"2026-12-22T20:00:00Z"}},
			{"title":"Offline","window":{"usedPercent":0}}]}}]`
	got, err := parseUsagePayload([]byte(payload), now, DefaultThresholds())
	if err != nil || len(got) != 1 {
		t.Fatalf("parse: %v %d", err, len(got))
	}
	p := got[0]
	if *p.Session.RemainingPercent != 87 || *p.Weekly.RemainingPercent != 48 {
		t.Fatalf("session/weekly remaining wrong: %v %v", *p.Session.RemainingPercent, *p.Weekly.RemainingPercent)
	}
	if len(p.Extra) != 1 || p.Extra[0].Label != "Fable only" || *p.Extra[0].RemainingPercent != 80 {
		t.Fatalf("extra windows wrong: %+v", p.Extra)
	}
}

func TestQuotaDiscoversSignedInProvidersBeyondTheFixedList(t *testing.T) {
	payload := `[{"provider":"gemini","usage":{"primary":{"usedPercent":40,"windowMinutes":300}}},
		{"provider":"cursor","error":{"message":"not signed in"}}]`
	svc := NewService(fakeRunner{available: true, version: "1", usageJSON: []byte(payload)}, &fakeSettingStore{}, nil)
	svc.tracked(time.Now()) // kicks off discovery
	deadline := time.Now().Add(5 * time.Second)
	for {
		svc.discoverMu.Lock()
		done := !svc.discovering
		svc.discoverMu.Unlock()
		if done || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := svc.tracked(time.Now())
	if !slices.Contains(got, "gemini") || slices.Contains(got, "cursor") || !slices.Contains(got, "claude") {
		t.Fatalf("tracked = %v, want fixed list plus gemini, without cursor", got)
	}
}
