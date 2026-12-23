package modelcatalog

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gluonfield/jaz/backend/internal/provider"
)

const codexOpenAIAPIKeyProvider = "openai-api-key"

var ErrCatalogUnavailable = errors.New("model provider catalog has not loaded")

type ProviderSource interface {
	Providers() map[string]provider.ModelProviderConfig
}

type Service struct {
	providers    ProviderSource
	apiKeyLookup func(string) string

	warmMu         sync.Mutex
	mu             sync.RWMutex
	providerModels map[string][]Model
	localLastGood  map[string][]Model
	openRouterErr  error
	openRouterAt   time.Time
	now            func() time.Time
}

const (
	openRouterLazyTimeout = 8 * time.Second
	openRouterFailureTTL  = 30 * time.Second
)

func NewService(providers ProviderSource) *Service {
	return &Service{providers: providers}
}

func NewServiceWithAPIKeyLookup(providers ProviderSource, lookup func(string) string) *Service {
	return &Service{providers: providers, apiKeyLookup: lookup}
}

func (s *Service) Warm(ctx context.Context) error {
	return s.loadOpenRouter(ctx, false)
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// loadOpenRouter fetches the OpenRouter catalog once under warmMu so concurrent
// callers share a single request. Lazy callers cache a failure briefly.
func (s *Service) loadOpenRouter(ctx context.Context, lazy bool) error {
	resolved, ok := s.resolvedProvider(provider.ProviderOpenRouter)
	if !ok {
		return nil
	}
	meta := resolved.Meta
	key := modelCatalogKey(meta)
	s.warmMu.Lock()
	defer s.warmMu.Unlock()
	s.mu.RLock()
	_, loaded := s.providerModels[key]
	s.mu.RUnlock()
	if loaded {
		return nil
	}
	if lazy {
		if s.openRouterErr != nil && s.clock().Sub(s.openRouterAt) < openRouterFailureTTL {
			return s.openRouterErr
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, openRouterLazyTimeout)
		defer cancel()
	}
	models, err := fetchOpenRouterModels(ctx, meta.BaseURL)
	if err != nil {
		if lazy {
			s.openRouterErr = fmt.Errorf("%w for %q: %w", ErrCatalogUnavailable, meta.ID, err)
			s.openRouterAt = s.clock()
			return s.openRouterErr
		}
		return err
	}
	s.openRouterErr = nil
	s.setProviderModels(meta, models)
	return nil
}

func (s *Service) ProviderModels(id string) ([]Model, error) {
	resolved, ok := s.resolvedProvider(strings.ToLower(strings.TrimSpace(id)))
	if !ok {
		return nil, fmt.Errorf("unknown model provider %q", id)
	}
	meta := resolved.Meta
	switch strings.TrimSpace(meta.ID) {
	case provider.ProviderOpenAI, codexOpenAIAPIKeyProvider:
		return s.enrichReasoning(cloneModels(openAIModels)), nil
	case provider.ProviderOpenRouter:
		if models, ok := s.providerModelSnapshot(meta); ok {
			return models, nil
		}
		if err := s.loadOpenRouter(context.Background(), true); err != nil {
			return nil, err
		}
		models, ok := s.providerModelSnapshot(meta)
		if !ok {
			return nil, fmt.Errorf("%w for %q", ErrCatalogUnavailable, provider.ProviderOpenRouter)
		}
		return models, nil
	case provider.ProviderOllama, provider.ProviderLMStudio, provider.ProviderMLX:
		return s.localProviderModels(resolved)
	case provider.ProviderDeepSeek, provider.ProviderKimi:
		apiKey := s.resolveAPIKey(resolved)
		if meta.OpenAICompatible && (!meta.RequiresAPIKey || apiKey != "") {
			models, err := fetchOpenAICompatibleModels(context.Background(), meta.BaseURL, apiKey)
			if err == nil && len(models) > 0 {
				return models, nil
			}
		}
		return curatedBuiltinProviderModels(meta), nil
	default:
		apiKey := s.resolveAPIKey(resolved)
		if meta.OpenAICompatible && (!meta.RequiresAPIKey || apiKey != "") {
			models, err := fetchOpenAICompatibleModels(context.Background(), meta.BaseURL, apiKey)
			if err == nil && len(models) > 0 {
				return models, nil
			}
			if strings.TrimSpace(meta.DefaultModel) == "" && err != nil {
				return nil, fmt.Errorf("%w for %q: %w", ErrCatalogUnavailable, meta.ID, err)
			}
		}
		if model := strings.TrimSpace(meta.DefaultModel); model != "" {
			return []Model{completeModelMetadata(modelWithoutProviderReasoning(model, model, ""))}, nil
		}
		return []Model{}, nil
	}
}

func (s *Service) resolveAPIKey(resolved provider.ResolvedModelProvider) string {
	apiKey := resolved.Config.APIKey
	if strings.TrimSpace(apiKey) == "" && s.apiKeyLookup != nil && resolved.Meta.APIKeyEnv != "" {
		apiKey = s.apiKeyLookup(resolved.Meta.APIKeyEnv)
	}
	return apiKey
}

func curatedBuiltinProviderModels(meta provider.ModelProvider) []Model {
	var curated []Model
	switch strings.TrimSpace(meta.ID) {
	case provider.ProviderDeepSeek:
		curated = []Model{
			completeModelMetadata(modelWithoutProviderReasoning("deepseek-chat", "DeepSeek Chat", "Fast general-purpose and coding model")),
			completeModelMetadata(modelWithoutProviderReasoning("deepseek-reasoner", "DeepSeek Reasoner", "Reasoning model for complex tasks")),
		}
	case provider.ProviderKimi:
		curated = []Model{
			completeModelMetadata(modelWithoutProviderReasoning("kimi-k2.5", "Kimi K2.5", "Flagship Moonshot coding and reasoning model")),
			completeModelMetadata(modelWithoutProviderReasoning("kimi-k2-thinking", "Kimi K2 Thinking", "Extended reasoning model")),
		}
	}
	if defaultModel := strings.TrimSpace(meta.DefaultModel); defaultModel != "" {
		found := false
		for _, m := range curated {
			if m.Value == defaultModel {
				found = true
				break
			}
		}
		if !found {
			curated = append([]Model{completeModelMetadata(modelWithoutProviderReasoning(defaultModel, defaultModel, ""))}, curated...)
		}
	}
	return curated
}

func (s *Service) AgentModels(agent string) []Model {
	agent = strings.ToLower(strings.TrimSpace(agent))
	return s.enrichReasoning(cloneModels(agentModels[agent]))
}

func (s *Service) enrichReasoning(models []Model) []Model {
	sources, loaded := s.openRouterModels()
	if !loaded {
		return models
	}
	byID := make(map[string]Model, len(sources))
	for _, source := range sources {
		byID[source.Value] = source
	}
	for i := range models {
		if models[i].Reasoning.Status != ReasoningPending {
			continue
		}
		source, ok := byID[models[i].OpenRouterID]
		if !ok {
			models[i].Reasoning.Status = ReasoningUnavailable
			continue
		}
		models[i].Reasoning = source.Reasoning
	}
	return models
}

func (s *Service) openRouterModels() ([]Model, bool) {
	resolved, ok := s.resolvedProvider(provider.ProviderOpenRouter)
	if !ok {
		return nil, false
	}
	return s.providerModelSnapshot(resolved.Meta)
}

func (s *Service) resolvedProvider(id string) (provider.ResolvedModelProvider, bool) {
	if id == "" {
		return provider.ResolvedModelProvider{}, false
	}
	key := id
	if id == codexOpenAIAPIKeyProvider {
		key = provider.ProviderOpenAI
	}
	var cfg map[string]provider.ModelProviderConfig
	if s.providers != nil {
		cfg = s.providers.Providers()
	}
	resolved := provider.ResolveModelProvider(key, cfg)
	if !resolved.BuiltIn && !provider.ModelProviderConfigPresent(resolved.Config) {
		return provider.ResolvedModelProvider{}, false
	}
	if id == codexOpenAIAPIKeyProvider {
		if !resolved.Meta.SupportsCapability(provider.CapabilityResponses) {
			return provider.ResolvedModelProvider{}, false
		}
		resolved.Meta.ID = codexOpenAIAPIKeyProvider
	}
	return resolved, true
}

func (s *Service) providerModelSnapshot(meta provider.ModelProvider) ([]Model, bool) {
	key := modelCatalogKey(meta)
	s.mu.RLock()
	defer s.mu.RUnlock()
	entry, ok := s.providerModels[key]
	if !ok {
		return nil, false
	}
	return cloneModels(entry), true
}

func (s *Service) setProviderModels(meta provider.ModelProvider, models []Model) {
	key := modelCatalogKey(meta)
	s.mu.Lock()
	if s.providerModels == nil {
		s.providerModels = map[string][]Model{}
	}
	s.providerModels[key] = cloneModels(models)
	s.mu.Unlock()
}

func modelCatalogKey(meta provider.ModelProvider) string {
	return strings.TrimSpace(meta.ID) + " " + strings.TrimRight(strings.TrimSpace(meta.BaseURL), "/")
}
