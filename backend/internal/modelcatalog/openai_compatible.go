package modelcatalog

import (
	"context"
	"net/http"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/provider"
)

type openAICompatibleModelsResponse struct {
	Data []struct {
		ID            string `json:"id"`
		Name          string `json:"name"`
		ContextLength int    `json:"context_length"`
	} `json:"data"`
}

func fetchOpenAICompatibleModels(ctx context.Context, baseURL, apiKey string) ([]Model, error) {
	endpoint, err := provider.ModelsURL(baseURL)
	if err != nil {
		return nil, err
	}
	var body openAICompatibleModelsResponse
	if err := fetchJSON(ctx, http.MethodGet, endpoint, apiKey, nil, &body); err != nil {
		return nil, err
	}
	out := make([]Model, 0, len(body.Data))
	seen := make(map[string]bool, len(body.Data))
	for _, entry := range body.Data {
		id := strings.TrimSpace(entry.ID)
		// Ollama can list one model twice; a picker needs unique values.
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		label := strings.TrimSpace(entry.Name)
		if label == "" {
			label = id
		}
		model := modelWithoutProviderReasoning(id, label, "")
		model.ContextLength = entry.ContextLength
		out = append(out, completeModelMetadata(model))
	}
	return out, nil
}
