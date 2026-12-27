package providershub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/modelcatalog"
	"github.com/gluonfield/jaz/backend/internal/provider"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

const (
	policyNamespace   = "dicoding"
	policyKey         = "provider_policies"
	appleSiliconRAMGB = 24
	localProbeTimeout = 2 * time.Second
)

type ACPInspector interface {
	Agents() []string
	AgentConfig(name string) (acp.AgentConfig, bool, error)
	DiscoverModels(ctx context.Context, agent string) (acp.AgentModelCatalog, error)
}

type ModelCatalogReader interface {
	ProviderModels(id string) ([]modelcatalog.Model, error)
}

type Service struct {
	root        string
	acp         ACPInspector
	catalog     ModelCatalogReader
	providers   provider.Source
	store       storage.SettingsStorage
	httpClient  *http.Client
	now         func() time.Time
	mu          sync.RWMutex
	lastRefresh map[string]time.Time
	// services are paid endpoints outside the model providers, by ID.
	services map[string]string
}

// AddPaidService lists a paid endpoint that is not a model provider, such as a
// voice service, so the user has a switch for it.
func (s *Service) AddPaidService(id, label string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.services == nil {
		s.services = map[string]string{}
	}
	s.services[id] = label
}

func NewService(
	root string,
	acpMgr ACPInspector,
	catalog ModelCatalogReader,
	providers provider.Source,
	store storage.SettingsStorage,
) *Service {
	return &Service{
		root:        root,
		acp:         acpMgr,
		catalog:     catalog,
		providers:   providers,
		store:       store,
		httpClient:  &http.Client{Timeout: localProbeTimeout},
		now:         time.Now,
		lastRefresh: map[string]time.Time{},
	}
}

func (s *Service) List(ctx context.Context) ([]ProviderView, error) {
	policies, err := s.loadPolicies()
	if err != nil {
		return nil, err
	}
	out := make([]ProviderView, 0, 16)

	seenACP := map[string]struct{}{}
	var acpNames []string
	if s.acp != nil {
		for _, name := range s.acp.Agents() {
			canon := acp.CanonicalAgentName(name)
			if canon != "" {
				if _, ok := seenACP[canon]; !ok {
					seenACP[canon] = struct{}{}
					acpNames = append(acpNames, canon)
				}
			}
		}
		for _, name := range acp.SelectableAgentNames(acp.BuiltinAgents().Names()) {
			if _, ok := seenACP[name]; !ok {
				seenACP[name] = struct{}{}
				acpNames = append(acpNames, name)
			}
		}
	}
	for idx, name := range acpNames {
		out = append(out, s.inspectACP(ctx, name, policies, idx+1))
	}

	var providerCfgs map[string]provider.ModelProviderConfig
	if s.providers != nil {
		providerCfgs = s.providers.Providers()
	}
	resolved := provider.ResolveModelProviders(providerCfgs)
	offset := len(out)
	for idx, entry := range resolved {
		if entry.ID == provider.ProviderMock {
			continue
		}
		out = append(out, s.inspectModelProvider(ctx, entry, policies, offset+idx+1))
	}

	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, id := range slices.Sorted(maps.Keys(s.services)) {
		if slices.ContainsFunc(out, func(v ProviderView) bool { return v.ID == id }) {
			continue
		}
		policy := policyFor(id, policies, false, false, len(out)+1)
		out = append(out, ProviderView{
			ID: id, Label: s.services[id], Kind: KindAPIProvider, Mode: ModePaidAPI,
			PaidAPI: true, PaidAPIEnabled: policy.PaidAPIEnabled, Enabled: policy.Enabled,
			PreferredOrder: policy.PreferredOrder, AuthMethod: "api_key", Authenticated: true,
			Health: HealthReady, Capabilities: []string{"voice"}, Models: []ModelDescriptor{},
		})
	}

	return out, nil
}

func (s *Service) TestConnection(ctx context.Context, id string) (ConnectionTestResult, error) {
	id = strings.ToLower(strings.TrimSpace(id))
	if id == "" {
		return ConnectionTestResult{}, fmt.Errorf("provider id is required")
	}
	start := s.now()
	views, err := s.List(ctx)
	if err != nil {
		return ConnectionTestResult{}, err
	}
	for _, view := range views {
		if view.ID == id {
			ok := view.Health == HealthReady
			msg := fmt.Sprintf("%s is %s", view.Label, view.Health)
			if view.Error != "" {
				msg = view.Error
			} else if ok && len(view.Models) > 0 {
				msg = fmt.Sprintf("Connected (%d models discovered)", len(view.Models))
			}
			return ConnectionTestResult{
				ID:          id,
				OK:          ok,
				Health:      view.Health,
				LatencyMS:   s.now().Sub(start).Milliseconds(),
				ModelsFound: len(view.Models),
				Message:     msg,
				TestedAt:    s.now().UTC(),
			}, nil
		}
	}
	return ConnectionTestResult{}, fmt.Errorf("unknown provider %q", id)
}

func (s *Service) SetPolicy(policy ProviderPolicy) (ProviderPolicy, error) {
	policy.ID = strings.ToLower(strings.TrimSpace(policy.ID))
	if policy.ID == "" {
		return ProviderPolicy{}, fmt.Errorf("provider id is required")
	}
	policies, err := s.loadPolicies()
	if err != nil {
		return ProviderPolicy{}, err
	}
	policies[policy.ID] = policy
	// An agent's card shows its billing provider's switch, so saving the card
	// saves that switch.
	if entry, ok := s.agentProvider(policy.ID); ok && paidProvider(entry) {
		id := policyID(entry.ID)
		backing := policyFor(id, policies, false, false, 0)
		backing.PaidAPIEnabled = policy.PaidAPIEnabled
		policies[id] = backing
	}
	if s.store != nil {
		raw, err := json.Marshal(policies)
		if err != nil {
			return ProviderPolicy{}, err
		}
		if _, err := s.store.SaveSetting(policyNamespace, policyKey, raw); err != nil {
			return ProviderPolicy{}, err
		}
	}
	return policy, nil
}

// PaidAPIAllowed reports the user's paid API switch for an agent or model
// provider ID; false when it cannot be read.
func (s *Service) PaidAPIAllowed(id string) bool {
	allowed, _ := s.paidAPIAllowed(strings.ToLower(strings.TrimSpace(id)))
	return allowed
}

func (s *Service) paidAPIAllowed(id string) (bool, error) {
	policies, err := s.loadPolicies()
	if err != nil {
		return false, err
	}
	if p, ok := policies[id]; ok {
		return p.PaidAPIEnabled, nil
	}
	if isAgent(id) {
		return false, nil
	}
	return s.modelProvider(strings.TrimPrefix(id, sharedNamePrefix)).Config.PaidAPIEnabled, nil
}

// Kimi is both an agent and a paid API. The API's card and saved switch carry
// this prefix, so a switch flipped for one never changes the other.
const sharedNamePrefix = "provider:"

func policyID(modelProvider string) string {
	if isAgent(modelProvider) {
		return sharedNamePrefix + modelProvider
	}
	return modelProvider
}

func isAgent(id string) bool {
	_, ok := acp.BuiltinAgents().Agent(id)
	return ok
}

func (s *Service) modelProvider(id string) provider.ResolvedModelProvider {
	var configs map[string]provider.ModelProviderConfig
	if s.providers != nil {
		configs = s.providers.Providers()
	}
	return provider.ResolveModelProvider(id, configs)
}

// agentProvider is the model provider that bills an agent as configured, when
// its own login does not decide.
func (s *Service) agentProvider(agent string) (provider.ResolvedModelProvider, bool) {
	var billed string
	if s.acp != nil {
		if cfg, ok, _ := s.acp.AgentConfig(agent); ok {
			billed = acp.BilledModelProvider(agent, cfg)
		}
	}
	return s.modelProvider(billed), billed != ""
}

// paidProvider reports a model provider that bills per use. One Jaz does not
// know counts as paid: the agent may hold its own key for it.
func paidProvider(entry provider.ResolvedModelProvider) bool {
	known := entry.BuiltIn || entry.Configured
	return !provider.IsLocalProvider(entry.ID, entry.Meta.BaseURL) && (!known || entry.Meta.PaidAPI || entry.Meta.RequiresAPIKey)
}

// AllowLaunch is the acp.LaunchPolicy: an agent process that would bill per use
// starts only when the user turned that on. The model provider's switch decides
// when the provider bills; otherwise the agent's, for an API key login.
func (s *Service) AllowLaunch(launch acp.LaunchIdentity) error {
	if launch.Local {
		return nil
	}
	if launch.Agent == "" {
		return errors.New("paid API check failed: the agent could not be identified")
	}
	id, label := "", ""
	if entry := s.modelProvider(launch.ModelProvider); launch.ModelProvider != "" && paidProvider(entry) {
		id, label = policyID(entry.ID), firstNonEmpty(entry.Meta.Label, entry.ID)
	} else if launch.AuthKind == acp.AuthKindAPIKey {
		id, label = launch.Agent, displayLabel(launch.Agent, "")
	} else {
		return nil
	}
	return s.RequirePaidAPI(id, label)
}

// RequirePaidAPI is the refusal every paid path returns while its switch is off.
func (s *Service) RequirePaidAPI(id, label string) error {
	allowed, err := s.paidAPIAllowed(id)
	if err != nil {
		return fmt.Errorf("paid API for %s (%s) is blocked because the saved setting cannot be read: %w", label, id, err)
	}
	if !allowed {
		return fmt.Errorf("paid API is off for %s (%s): turn on Paid API billing for it in Settings > Model Providers", label, id)
	}
	return nil
}

func (s *Service) inspectACP(ctx context.Context, name string, policies map[string]ProviderPolicy, defaultOrder int) ProviderView {
	id := strings.ToLower(strings.TrimSpace(name))
	policy := policyFor(id, policies, true, false, defaultOrder)
	view := ProviderView{
		ID:             id,
		Label:          displayLabel(id, ""),
		Kind:           KindSubscriptionCLI,
		Mode:           ModeSubscription,
		Enabled:        policy.Enabled,
		PreferredOrder: policy.PreferredOrder,
		Capabilities:   []string{"acp", "coding", "tools"},
		ToolCompatible: true,
		Models:         []ModelDescriptor{},
	}
	cfg, ok, _ := s.acp.AgentConfig(id)
	if !ok {
		if builtinCfg, bOK := acp.BuiltinAgents().Agent(id); bOK {
			cfg = builtinCfg
			ok = true
		}
	}
	if !ok {
		view.Health = HealthError
		view.Error = "agent configuration missing"
		return view
	}

	auth := acp.ProbeAgentAuth(id, cfg, s.root, nil)
	view.Authenticated = auth.Authenticated
	view.AuthMethod = auth.AuthMode
	if auth.AuthKind != "" && auth.AuthKind != acp.AuthKindNone {
		view.AuthMethod = auth.AuthKind
	}
	switchID := ""
	entry, billed := s.agentProvider(id)
	switch {
	case billed && paidProvider(entry):
		switchID = policyID(entry.ID)
	case billed && provider.IsLocalProvider(entry.ID, entry.Meta.BaseURL):
		view.Kind, view.Mode = KindLocalRuntime, ModeLocal
	case auth.AuthKind == acp.AuthKindAPIKey || auth.APIKeyConfigured && !auth.Authenticated,
		id == acp.AgentCodex && auth.AuthKind != acp.AuthKindOAuth && acp.CodexAPIKeyLogin(auth.AuthPath):
		switchID = id
	}
	if switchID != "" {
		view.PaidAPI = true
		view.PaidAPIEnabled = s.PaidAPIAllowed(switchID)
		view.Mode = ModePaidAPI
	}

	if !policy.Enabled {
		view.Health = HealthDisabled
	} else if !auth.Authenticated {
		view.Health = HealthUnauthenticated
		view.Error = auth.Reason
	} else {
		view.Health = HealthReady
	}

	discoverCtx, cancel := context.WithTimeout(ctx, localProbeTimeout)
	defer cancel()
	if catalog, err := s.acp.DiscoverModels(discoverCtx, id); err == nil {
		view.DefaultModel = catalog.DefaultModel
		for _, m := range catalog.Models {
			view.Models = append(view.Models, ModelDescriptor{
				ID:               m.Value,
				Label:            firstNonEmpty(m.Label, m.Value),
				ContextLength:    m.ContextLength,
				SupportsTools:    true,
				LocalInference:   view.Mode == ModeLocal,
				ReasoningEfforts: m.Reasoning.Efforts,
			})
		}
	}
	now := s.now().UTC()
	view.LastRefresh = &now
	return view
}

func (s *Service) inspectModelProvider(ctx context.Context, entry provider.ResolvedModelProvider, policies map[string]ProviderPolicy, defaultOrder int) ProviderView {
	isLocal := provider.IsLocalProvider(entry.ID, entry.Meta.BaseURL)
	paidAPI := paidProvider(entry)
	defaultEnabled := isLocal
	policy := policyFor(policyID(entry.ID), policies, defaultEnabled, entry.Config.PaidAPIEnabled, defaultOrder)

	kind := KindAPIProvider
	mode := ModePaidAPI
	if isLocal {
		kind = KindLocalRuntime
		mode = ModeLocal
	}

	view := ProviderView{
		ID:             policyID(entry.ID),
		Label:          firstNonEmpty(entry.Meta.Label, entry.ID),
		Kind:           kind,
		Mode:           mode,
		PaidAPI:        paidAPI,
		PaidAPIEnabled: policy.PaidAPIEnabled,
		Enabled:        policy.Enabled,
		PreferredOrder: policy.PreferredOrder,
		BaseURL:        entry.Meta.BaseURL,
		DefaultModel:   entry.Meta.DefaultModel,
		Capabilities:   slices.Clone(entry.Meta.Capabilities),
		Models:         []ModelDescriptor{},
		MemoryBudgetGB: appleSiliconRAMGB,
	}

	if paidAPI && !policy.PaidAPIEnabled {
		view.Health = HealthDisabled
		view.AuthMethod = "api_key_opt_in_required"
		view.Error = "Paid API access is disabled by default; enable opt-in explicitly to use API billing."
		now := s.now().UTC()
		view.LastRefresh = &now
		return view
	}

	if paidAPI {
		apiKey := strings.TrimSpace(entry.Config.APIKey)
		if apiKey == "" && entry.Meta.APIKeyEnv != "" {
			apiKey = strings.TrimSpace(os.Getenv(entry.Meta.APIKeyEnv))
		}
		view.AuthMethod = "api_key"
		view.Authenticated = apiKey != ""
		if !view.Authenticated {
			view.Health = HealthUnauthenticated
			view.Error = fmt.Sprintf("Missing %s", firstNonEmpty(entry.Meta.APIKeyEnv, "API key"))
			now := s.now().UTC()
			view.LastRefresh = &now
			return view
		}
	} else {
		view.AuthMethod = "local_loopback"
		view.Authenticated = true
	}

	models, err := s.discoverLocalOrCatalogModels(ctx, entry)
	if err != nil {
		if isLocal {
			view.Health = HealthOffline
			view.Error = fmt.Sprintf("%s runtime is not running at %s", view.Label, entry.Meta.BaseURL)
		} else {
			view.Health = HealthError
			view.Error = err.Error()
		}
	} else {
		view.Health = HealthReady
		view.Models = models
		view.ToolCompatible = slices.ContainsFunc(models, func(m ModelDescriptor) bool { return m.SupportsTools })
		if isLocal && len(models) > 1 {
			view.ConcurrencyWarning = "M4 24 GB unified memory: keep one large (>14B) model loaded at a time; route summarization and file classification to <=8B models."
		}
	}

	now := s.now().UTC()
	view.LastRefresh = &now
	return view
}

func (s *Service) discoverLocalOrCatalogModels(ctx context.Context, entry provider.ResolvedModelProvider) ([]ModelDescriptor, error) {
	if provider.IsLocalProvider(entry.ID, entry.Meta.BaseURL) {
		return s.probeOpenAICompatible(ctx, entry.ID, entry.Meta.BaseURL)
	}
	if s.catalog == nil {
		return nil, nil
	}
	raw, err := s.catalog.ProviderModels(entry.ID)
	if err != nil {
		return nil, err
	}
	out := make([]ModelDescriptor, 0, len(raw))
	for _, m := range raw {
		out = append(out, ModelDescriptor{
			ID:               m.Value,
			Label:            firstNonEmpty(m.Label, m.Value),
			ContextLength:    m.ContextLength,
			SupportsTools:    true,
			LocalInference:   false,
			ReasoningEfforts: m.Reasoning.Efforts,
		})
	}
	return out, nil
}

func (s *Service) probeOpenAICompatible(ctx context.Context, providerID, baseURL string) ([]ModelDescriptor, error) {
	endpoint, err := provider.ModelsURL(baseURL)
	if err != nil {
		return nil, err
	}
	reqCtx, cancel := context.WithTimeout(ctx, localProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, endpoint)
	}
	var payload struct {
		Data []struct {
			ID            string `json:"id"`
			Name          string `json:"name"`
			ContextLength int    `json:"context_length"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil, err
	}
	out := make([]ModelDescriptor, 0, len(payload.Data))
	for _, item := range payload.Data {
		id := strings.TrimSpace(item.ID)
		if id == "" {
			continue
		}
		ramGB, role := estimateLocalModelProfile(id)
		supportsTools, source := inferToolSupport(reqCtx, s.httpClient, providerID, baseURL, id)
		out = append(out, ModelDescriptor{
			ID:                id,
			Label:             firstNonEmpty(item.Name, id),
			ContextLength:     item.ContextLength,
			SupportsTools:     supportsTools,
			ToolSupportSource: source,
			EstimatedRAMGB:    ramGB,
			RecommendedRole:   role,
			LocalInference:    true,
		})
	}
	return out, nil
}

func inferToolSupport(ctx context.Context, client *http.Client, providerID, baseURL, modelID string) (bool, string) {
	if providerID == provider.ProviderOllama {
		showURL := strings.TrimSuffix(strings.TrimRight(baseURL, "/"), "/v1") + "/api/show"
		body, _ := json.Marshal(map[string]string{"model": modelID})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, showURL, strings.NewReader(string(body)))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
			if resp, err := client.Do(req); err == nil {
				defer resp.Body.Close()
				var show struct {
					Capabilities []string `json:"capabilities"`
				}
				if json.NewDecoder(resp.Body).Decode(&show) == nil && len(show.Capabilities) > 0 {
					return slices.Contains(show.Capabilities, "tools"), "ollama_show"
				}
			}
		}
	}
	lower := strings.ToLower(modelID)
	for _, marker := range []string{"qwen", "llama3", "llama-3", "mistral", "deepseek", "devstral", "codestral", "gpt-oss", "command"} {
		if strings.Contains(lower, marker) {
			return true, "heuristic_family"
		}
	}
	return false, "unverified"
}

func estimateLocalModelProfile(modelID string) (float64, string) {
	lower := strings.ToLower(modelID)
	switch {
	case strings.Contains(lower, "70b"), strings.Contains(lower, "72b"):
		return 42, "exceeds_24gb_unified_memory"
	case strings.Contains(lower, "32b"), strings.Contains(lower, "30b"), strings.Contains(lower, "34b"):
		return 19, "heavy_coding_solo_only"
	case strings.Contains(lower, "14b"), strings.Contains(lower, "22b"):
		return 10, "balanced_coding"
	case strings.Contains(lower, "7b"), strings.Contains(lower, "8b"), strings.Contains(lower, "9b"):
		return 5.5, "fast_summarization_and_classification"
	case strings.Contains(lower, "3b"), strings.Contains(lower, "1.5b"), strings.Contains(lower, "1b"), strings.Contains(lower, "mini"), strings.Contains(lower, "flash"):
		return 2.2, "lightweight_compression_and_tagging"
	default:
		return 0, "general_local"
	}
}

func (s *Service) loadPolicies() (map[string]ProviderPolicy, error) {
	out := map[string]ProviderPolicy{}
	if s.store == nil {
		return out, nil
	}
	setting, err := s.store.LoadSetting(policyNamespace, policyKey)
	if errors.Is(err, storage.ErrSettingNotFound) {
		return out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read provider policies: %w", err)
	}
	if err := json.Unmarshal(setting.Value, &out); err != nil {
		return nil, fmt.Errorf("read provider policies: %w", err)
	}
	return out, nil
}

func policyFor(id string, policies map[string]ProviderPolicy, defaultEnabled, defaultPaidAPI bool, defaultOrder int) ProviderPolicy {
	if p, ok := policies[id]; ok {
		return p
	}
	return ProviderPolicy{
		ID:             id,
		Enabled:        defaultEnabled,
		PaidAPIEnabled: defaultPaidAPI,
		PreferredOrder: defaultOrder,
	}
}

func displayLabel(id, title string) string {
	if strings.TrimSpace(title) != "" {
		return title
	}
	switch id {
	case acp.AgentCodex:
		return "OpenAI Codex"
	case acp.AgentClaude:
		return "Anthropic Claude Code"
	case acp.AgentAntigravity:
		return "Google Antigravity"
	case acp.AgentGrok:
		return "xAI Grok"
	case acp.AgentOpenCode:
		return "OpenCode"
	default:
		return id
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
