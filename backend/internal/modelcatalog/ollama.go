package modelcatalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
)

const ollamaShowConcurrency = 8

type ollamaShowResponse struct {
	Capabilities []string                   `json:"capabilities"`
	ModelInfo    map[string]json.RawMessage `json:"model_info"`
}

type ollamaShowRequest struct {
	Model string `json:"model"`
}

func fetchOllamaModels(ctx context.Context, baseURL string) ([]Model, error) {
	ctx, cancel := context.WithTimeout(ctx, modelCatalogRequestTimeout)
	defer cancel()
	models, err := fetchOpenAICompatibleModels(ctx, baseURL, "")
	if err != nil {
		return nil, err
	}
	// Ollama also lists the runner it loads a model into as
	// "llamacpp:<blob digest>"; it is no model anyone can pick.
	models = slices.DeleteFunc(models, func(model Model) bool { return strings.HasPrefix(model.Value, "llamacpp:") })
	endpoint, err := ollamaShowURL(baseURL)
	if err != nil {
		return nil, err
	}
	limit := make(chan struct{}, ollamaShowConcurrency)
	var probes sync.WaitGroup
	for i := range models {
		probes.Go(func() {
			limit <- struct{}{}
			defer func() { <-limit }()
			var show ollamaShowResponse
			if err := fetchJSON(ctx, http.MethodPost, endpoint, "", ollamaShowRequest{Model: models[i].Value}, &show); err != nil {
				return
			}
			var architecture string
			if json.Unmarshal(show.ModelInfo["general.architecture"], &architecture) == nil {
				var contextLength int
				if json.Unmarshal(show.ModelInfo[architecture+".context_length"], &contextLength) == nil && contextLength > 0 {
					models[i].ContextLength = contextLength
				}
			}
			for _, capability := range show.Capabilities {
				switch strings.ToLower(strings.TrimSpace(capability)) {
				case "completion":
					models[i].InputModalities = append(models[i].InputModalities, "text")
				case "vision":
					models[i].InputModalities = append(models[i].InputModalities, "image")
				case "thinking":
					models[i].Reasoning.Status = ReasoningReady
					models[i].Reasoning.Automatic = true
				}
			}
		})
	}
	probes.Wait()
	return models, nil
}

func ollamaShowURL(baseURL string) (string, error) {
	endpoint, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return "", err
	}
	path := strings.TrimRight(endpoint.Path, "/")
	path = strings.TrimSuffix(path, "/v1")
	endpoint.Path = strings.TrimRight(path, "/") + "/api/show"
	endpoint.RawQuery = ""
	endpoint.Fragment = ""
	return endpoint.String(), nil
}
