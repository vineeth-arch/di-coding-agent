package quota

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gluonfield/jaz/backend/internal/storage"
	"github.com/gluonfield/jaz/backend/internal/usage"
)

const (
	settingsNamespace = "dicoding"
	thresholdsKey     = "quota_thresholds"
	historyKey        = "quota_history"
	maxHistoryEntries = 200
)

var trackedSubscriptionProviders = []string{"codex", "claude", "antigravity", "grok", "opencode"}

type LocalUsageSource interface {
	Daily(query usage.DailyQuery) ([]usage.DailyBucket, error)
}

type Service struct {
	runner     Runner
	store      storage.SettingsStorage
	localUsage LocalUsageSource
	now        func() time.Time

	mu       sync.RWMutex
	cached   *DashboardSnapshot
	cachedAt time.Time

	// Providers signed in beyond the fixed list, found with `--provider all`
	// (slow, so it runs in the background at most every 30 minutes).
	discoverMu   sync.Mutex
	discovered   []string
	discoveredAt time.Time
	discovering  bool
}

const discoverEvery = 30 * time.Minute

// tracked is the fixed provider list plus any discovered ones; a stale
// discovery is refreshed in the background so a snapshot never waits on it.
func (s *Service) tracked(now time.Time) []string {
	s.discoverMu.Lock()
	defer s.discoverMu.Unlock()
	if !s.discovering && now.Sub(s.discoveredAt) > discoverEvery {
		s.discovering = true
		go s.discover()
	}
	out := slices.Clone(trackedSubscriptionProviders)
	for _, id := range s.discovered {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func (s *Service) discover() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	raw, err := s.runner.UsageJSON(ctx, "all")
	var ids []string
	if err == nil {
		parsed, _ := parseUsagePayload(raw, s.now().UTC(), DefaultThresholds()) // only window presence matters
		for _, p := range parsed {
			if p.Session != nil || p.Weekly != nil {
				ids = append(ids, p.Provider)
			}
		}
	}
	s.discoverMu.Lock()
	defer s.discoverMu.Unlock()
	s.discovering = false
	s.discoveredAt = s.now().UTC()
	if len(ids) > 0 { // a failed run keeps the last known list
		s.discovered = ids
	}
}

func NewService(runner Runner, store storage.SettingsStorage, localUsage LocalUsageSource) *Service {
	if runner == nil {
		runner = NewCLIRunner()
	}
	return &Service{
		runner:     runner,
		store:      store,
		localUsage: localUsage,
		now:        time.Now,
	}
}

func (s *Service) Thresholds() ThresholdConfig {
	cfg := DefaultThresholds()
	if s.store == nil {
		return cfg
	}
	setting, err := s.store.LoadSetting(settingsNamespace, thresholdsKey)
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(setting.Value, &cfg)
	if cfg.RefreshSeconds <= 0 {
		cfg.RefreshSeconds = 60
	}
	if cfg.StaleAfterSeconds <= 0 {
		cfg.StaleAfterSeconds = 300
	}
	return cfg
}

func (s *Service) SaveThresholds(cfg ThresholdConfig) (ThresholdConfig, error) {
	if cfg.RefreshSeconds <= 0 {
		cfg.RefreshSeconds = 60
	}
	if cfg.StaleAfterSeconds <= 0 {
		cfg.StaleAfterSeconds = 300
	}
	if s.store != nil {
		raw, err := json.Marshal(cfg)
		if err != nil {
			return ThresholdConfig{}, err
		}
		if _, err := s.store.SaveSetting(settingsNamespace, thresholdsKey, raw); err != nil {
			return ThresholdConfig{}, err
		}
	}
	s.mu.Lock()
	s.cached = nil
	s.mu.Unlock()
	return cfg, nil
}

func (s *Service) Snapshot(ctx context.Context, forceRefresh bool) DashboardSnapshot {
	thresholds := s.Thresholds()
	now := s.now().UTC()

	s.mu.RLock()
	if !forceRefresh && s.cached != nil && now.Sub(s.cachedAt) < time.Duration(thresholds.RefreshSeconds)*time.Second {
		snap := *s.cached
		s.mu.RUnlock()
		return snap
	}
	s.mu.RUnlock()

	version, available := s.runner.Available()
	byProvider := map[string]ProviderQuota{}
	tracked := trackedSubscriptionProviders
	if available {
		tracked = s.tracked(now)
	}

	if available {
		queryCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()

		var wg sync.WaitGroup
		var mapMu sync.Mutex
		for _, id := range tracked {
			wg.Add(1)
			go func(providerID string) {
				defer wg.Done()
				rawOne, errOne := s.runner.UsageJSON(queryCtx, providerID)
				if errOne != nil || len(rawOne) == 0 {
					return
				}
				parsed, parseErr := parseUsagePayload(rawOne, now, thresholds)
				if parseErr != nil {
					return
				}
				mapMu.Lock()
				for _, item := range parsed {
					byProvider[item.Provider] = item
				}
				mapMu.Unlock()
			}(id)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rawCost, err := s.runner.CostJSON(queryCtx, "all"); err == nil && len(rawCost) > 0 {
				mapMu.Lock()
				applyCostEstimates(rawCost, byProvider)
				mapMu.Unlock()
			}
		}()
		wg.Wait()
	}

	s.mergeLocalUsage(byProvider, now)

	for _, id := range tracked {
		if _, ok := byProvider[id]; !ok {
			byProvider[id] = ProviderQuota{
				Provider:     id,
				DataSource:   "unknown",
				Provenance:   ProvenanceUnknown,
				Availability: StatusUnknown,
				Alert:        AlertUnknown,
			}
		}
	}

	keys := slices.Sorted(maps.Keys(byProvider))
	providers := make([]ProviderQuota, 0, len(keys))
	for _, k := range keys {
		providers = append(providers, byProvider[k])
	}

	history := s.recordHistory(providers, now)
	snap := DashboardSnapshot{
		CodexBarAvailable: available,
		CodexBarVersion:   version,
		Thresholds:        thresholds,
		Providers:         providers,
		History:           history,
		RefreshedAt:       now,
	}

	s.mu.Lock()
	s.cached = &snap
	s.cachedAt = now
	s.mu.Unlock()
	return snap
}

func (s *Service) mergeLocalUsage(byProvider map[string]ProviderQuota, now time.Time) {
	if s.localUsage == nil {
		return
	}
	buckets, err := s.localUsage.Daily(usage.DailyQuery{Days: 7})
	if err != nil {
		return
	}
	totals := map[string]*LocalTokenUsage{}
	for _, b := range buckets {
		for _, m := range b.Models {
			key := canonicalProviderForAgent(m.Agent, m.ModelProvider)
			if key == "" {
				continue
			}
			cur := totals[key]
			if cur == nil {
				cur = &LocalTokenUsage{}
				totals[key] = cur
			}
			cur.InputTokens += m.Usage.InputTokens
			cur.OutputTokens += m.Usage.OutputTokens
			cur.CachedTokens += m.Usage.CachedInputTokens
			cur.SessionCount += m.SessionCount
		}
	}
	for key, tok := range totals {
		existing, ok := byProvider[key]
		if !ok {
			byProvider[key] = ProviderQuota{
				Provider:     key,
				LocalTokens:  tok,
				DataSource:   "jaz_local_counter",
				Provenance:   ProvenanceLocalCounted,
				Availability: StatusUnknown,
				Alert:        AlertUnknown,
				LastRefresh:  &now,
			}
			continue
		}
		existing.LocalTokens = tok
		byProvider[key] = existing
	}
}

func applyCostEstimates(raw []byte, byProvider map[string]ProviderQuota) {
	var list []codexBarCostItem
	if err := json.Unmarshal(raw, &list); err != nil {
		return
	}
	for _, item := range list {
		id := strings.ToLower(strings.TrimSpace(item.Provider))
		if id == "" {
			continue
		}
		cost := item.TotalUSD
		if cost == nil {
			cost = item.CostUSD
		}
		if cost == nil {
			continue
		}
		cur, ok := byProvider[id]
		if !ok {
			cur = ProviderQuota{
				Provider:     id,
				DataSource:   "codexbar_cost",
				Provenance:   ProvenanceCostEstimate,
				Availability: StatusUnknown,
				Alert:        AlertUnknown,
			}
		}
		cur.EstimatedCost = cost
		byProvider[id] = cur
	}
}

func (s *Service) recordHistory(providers []ProviderQuota, now time.Time) []HistoryEntry {
	history := s.loadHistory()
	for _, p := range providers {
		if p.Session == nil && p.Weekly == nil {
			continue
		}
		entry := HistoryEntry{
			CapturedAt: now,
			Provider:   p.Provider,
			Alert:      p.Alert,
			Provenance: string(p.Provenance),
		}
		if p.Session != nil {
			entry.SessionRemaining = p.Session.RemainingPercent
		}
		if p.Weekly != nil {
			entry.WeeklyRemaining = p.Weekly.RemainingPercent
		}
		history = append(history, entry)
	}
	if len(history) > maxHistoryEntries {
		history = history[len(history)-maxHistoryEntries:]
	}
	if s.store != nil {
		if raw, err := json.Marshal(history); err == nil {
			_, _ = s.store.SaveSetting(settingsNamespace, historyKey, raw)
		}
	}
	return history
}

func (s *Service) loadHistory() []HistoryEntry {
	if s.store == nil {
		return nil
	}
	setting, err := s.store.LoadSetting(settingsNamespace, historyKey)
	if err != nil {
		if errors.Is(err, storage.ErrSettingNotFound) {
			return nil
		}
		return nil
	}
	var out []HistoryEntry
	_ = json.Unmarshal(setting.Value, &out)
	return out
}

func evaluateAlert(session, weekly *WindowQuota, cfg ThresholdConfig) AlertLevel {
	minRem, ok := minRemaining(session, weekly)
	if !ok {
		return AlertUnknown
	}
	switch {
	case minRem <= 0:
		return AlertExhausted
	case minRem <= cfg.HandoffPercent:
		return AlertHandoff
	case minRem <= cfg.CheckpointPercent:
		return AlertCheckpoint
	case minRem <= cfg.NoticePercent:
		return AlertNotice
	default:
		return AlertOK
	}
}

func minRemaining(windows ...*WindowQuota) (float64, bool) {
	found := false
	minVal := 100.0
	for _, w := range windows {
		if w == nil || w.RemainingPercent == nil {
			continue
		}
		if !found || *w.RemainingPercent < minVal {
			minVal = *w.RemainingPercent
			found = true
		}
	}
	return minVal, found
}

// CachedAlert is the last snapshot's alert for an agent's provider, without
// refreshing: turn completion must not wait on the CodexBar CLI.
func (s *Service) CachedAlert(agent, modelProvider string) AlertLevel {
	id := canonicalProviderForAgent(agent, modelProvider)
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.cached == nil || id == "" {
		return AlertUnknown
	}
	for _, p := range s.cached.Providers {
		if p.Provider == id {
			return p.Alert
		}
	}
	return AlertUnknown
}

func canonicalProviderForAgent(agent, modelProvider string) string {
	a := strings.ToLower(strings.TrimSpace(agent))
	switch a {
	case "codex", "claude", "antigravity", "grok", "opencode":
		return a
	}
	return strings.ToLower(strings.TrimSpace(modelProvider))
}
