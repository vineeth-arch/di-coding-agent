package modelcatalog

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/gluonfield/jaz/backend/internal/provider"
)

const localProbeTimeout = 1500 * time.Millisecond

// ProbeResult reports whether a provider's model list could be loaded now.
// Stale means the server was unreachable and Models is the last good list.
type ProbeResult struct {
	Reachable bool
	Models    []Model
	Err       string
	Stale     bool
}

func isLocalCatalogProvider(id string) bool {
	switch strings.TrimSpace(id) {
	case provider.ProviderOllama, provider.ProviderLMStudio, provider.ProviderMLX:
		return true
	}
	return false
}

func (s *Service) fetchLocal(ctx context.Context, resolved provider.ResolvedModelProvider) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, localProbeTimeout)
	defer cancel()
	meta := resolved.Meta
	if meta.ID == provider.ProviderOllama {
		return fetchOllamaModels(ctx, meta.BaseURL)
	}
	return fetchOpenAICompatibleModels(ctx, meta.BaseURL, s.resolveAPIKey(resolved))
}

func (s *Service) lastGood(meta provider.ModelProvider) ([]Model, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	models, ok := s.localLastGood[modelCatalogKey(meta)]
	if !ok || len(models) == 0 {
		return nil, false
	}
	return cloneModels(models), true
}

func (s *Service) setLastGood(meta provider.ModelProvider, models []Model) {
	s.mu.Lock()
	if s.localLastGood == nil {
		s.localLastGood = map[string][]Model{}
	}
	s.localLastGood[modelCatalogKey(meta)] = cloneModels(models)
	s.mu.Unlock()
}

func defaultModelList(meta provider.ModelProvider) []Model {
	if model := strings.TrimSpace(meta.DefaultModel); model != "" {
		return []Model{completeModelMetadata(modelWithoutProviderReasoning(model, model, ""))}
	}
	return nil
}

// localProviderModels serves ollama, lmstudio and mlx. A stopped server falls
// back to the last list seen, then to the configured default model.
func (s *Service) localProviderModels(resolved provider.ResolvedModelProvider) ([]Model, error) {
	meta := resolved.Meta
	models, err := s.fetchLocal(context.Background(), resolved)
	if err == nil {
		s.setLastGood(meta, models)
		if len(models) > 0 {
			return models, nil
		}
	} else if cached, ok := s.lastGood(meta); ok {
		return cached, nil
	}
	if fallback := defaultModelList(meta); fallback != nil {
		return fallback, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%w for %q: %w", ErrCatalogUnavailable, meta.ID, err)
	}
	return []Model{}, nil
}

// Probe checks that a provider's catalog can be loaded right now.
func (s *Service) Probe(ctx context.Context, id string) ProbeResult {
	resolved, ok := s.resolvedProvider(strings.ToLower(strings.TrimSpace(id)))
	if !ok {
		return ProbeResult{Err: fmt.Sprintf("unknown model provider %q", id)}
	}
	meta := resolved.Meta
	if !isLocalCatalogProvider(meta.ID) {
		models, err := s.ProviderModels(id)
		if err != nil {
			return ProbeResult{Err: err.Error()}
		}
		return ProbeResult{Reachable: true, Models: models}
	}
	models, err := s.fetchLocal(ctx, resolved)
	if err == nil {
		s.setLastGood(meta, models)
		return ProbeResult{Reachable: true, Models: models}
	}
	cached, _ := s.lastGood(meta)
	if cached == nil {
		cached = defaultModelList(meta)
	}
	return ProbeResult{Models: cached, Err: err.Error(), Stale: true}
}
