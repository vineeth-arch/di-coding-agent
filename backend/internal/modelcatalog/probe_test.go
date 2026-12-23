package modelcatalog

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gluonfield/jaz/backend/internal/provider"
)

func openRouterService(url string) *Service {
	return NewService(provider.StaticSource(map[string]provider.ModelProviderConfig{
		provider.ProviderOpenRouter: {BaseURL: url + "/api/v1"},
	}))
}

func TestOpenRouterLazyLoadAfterFailedWarm(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"a/b","name":"A B"}]}`))
	}))
	defer upstream.Close()
	service := openRouterService(upstream.URL)
	if err := service.Warm(context.Background()); err == nil {
		t.Fatal("expected warm to fail")
	}
	fail.Store(false)
	models, err := service.ProviderModels(provider.ProviderOpenRouter)
	if err != nil || len(models) != 1 {
		t.Fatalf("models = %v, err = %v", models, err)
	}
}

func TestOpenRouterFailureCacheWindow(t *testing.T) {
	var requests atomic.Int32
	var fail atomic.Bool
	fail.Store(true)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if fail.Load() {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"a/b"}]}`))
	}))
	defer upstream.Close()
	now := time.Now()
	service := openRouterService(upstream.URL)
	service.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if _, err := service.ProviderModels(provider.ProviderOpenRouter); !errors.Is(err, ErrCatalogUnavailable) {
			t.Fatalf("err = %v, want ErrCatalogUnavailable", err)
		}
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d, want 1 inside failure window", requests.Load())
	}
	fail.Store(false)
	now = now.Add(openRouterFailureTTL + time.Second)
	if _, err := service.ProviderModels(provider.ProviderOpenRouter); err != nil {
		t.Fatalf("after window: %v", err)
	}
}

func ollamaService(url string) *Service {
	return NewService(provider.StaticSource(map[string]provider.ModelProviderConfig{
		provider.ProviderOllama: {BaseURL: url + "/v1"},
	}))
}

func TestOllamaDownProbeUnreachableServesCachedList(t *testing.T) {
	var down atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == "/api/show" {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"llama3"}]}`))
	}))
	defer upstream.Close()
	service := ollamaService(upstream.URL)
	if probe := service.Probe(context.Background(), provider.ProviderOllama); !probe.Reachable || probe.Stale || len(probe.Models) != 1 {
		t.Fatalf("up probe = %+v", probe)
	}
	down.Store(true)
	probe := service.Probe(context.Background(), provider.ProviderOllama)
	if probe.Reachable || !probe.Stale || probe.Err == "" || len(probe.Models) != 1 {
		t.Fatalf("down probe = %+v", probe)
	}
	models, err := service.ProviderModels(provider.ProviderOllama)
	if err != nil || len(models) != 1 || models[0].Value != "llama3" {
		t.Fatalf("models = %v, err = %v", models, err)
	}
}

func TestOllamaNeverSeenAndDownErrors(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := upstream.URL
	upstream.Close()
	service := ollamaService(url)
	if _, err := service.ProviderModels(provider.ProviderOllama); !errors.Is(err, ErrCatalogUnavailable) {
		t.Fatalf("err = %v, want ErrCatalogUnavailable", err)
	}
	if probe := service.Probe(context.Background(), provider.ProviderOllama); probe.Reachable || len(probe.Models) != 0 {
		t.Fatalf("probe = %+v", probe)
	}
}

func TestLMStudioDownUsesDefaultModel(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := upstream.URL
	upstream.Close()
	service := NewService(provider.StaticSource(map[string]provider.ModelProviderConfig{
		provider.ProviderLMStudio: {BaseURL: url + "/v1", DefaultModel: "qwen-local"},
	}))
	models, err := service.ProviderModels(provider.ProviderLMStudio)
	if err != nil || len(models) != 1 || models[0].Value != "qwen-local" {
		t.Fatalf("models = %v, err = %v", models, err)
	}
	probe := service.Probe(context.Background(), provider.ProviderLMStudio)
	if probe.Reachable || !probe.Stale {
		t.Fatalf("probe = %+v", probe)
	}
}
