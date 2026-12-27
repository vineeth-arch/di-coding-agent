package failover

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/storage"
)

// flakySettings fails every read while still accepting writes.
type flakySettings struct{ memSettings }

func (*flakySettings) LoadSetting(string, string) (storage.Setting, error) {
	return storage.Setting{}, errors.New("disk I/O error")
}

func TestUnreadablePolicyStopsAutomaticRouting(t *testing.T) {
	corrupt := &memSettings{}
	_, _ = corrupt.SaveSetting(settingsNamespace, policyKey, json.RawMessage(`{`))
	for name, store := range map[string]storage.SettingsStorage{"read error": &flakySettings{}, "bad JSON": corrupt} {
		policy := NewService(store, nil, nil, nil).Policy()
		if !policy.Stopped || policy.PaidAPIEnabled {
			t.Errorf("%s: %+v", name, policy)
		}
	}
}

func TestUnreadableCheckpointIsNeverOverwritten(t *testing.T) {
	store := &flakySettings{}
	service := NewService(store, nil, nil, nil)
	if _, err := service.UpdateCheckpoint("s", func(*TaskCheckpoint) {}); err == nil {
		t.Error("update replaced a checkpoint it could not read")
	}
	if _, err := service.ExecuteHandoff(context.Background(), HandoffRequest{
		SessionID: "s", TargetProvider: "claude", ManualOverride: true,
	}); err == nil {
		t.Error("handoff replaced a checkpoint it could not read")
	}
	if len(store.m) != 0 {
		t.Errorf("wrote %v", store.m)
	}
}
