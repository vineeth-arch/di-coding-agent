package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/modelcatalog"
	"github.com/gluonfield/jaz/backend/internal/provider"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type modelPreflightResult struct {
	OK        bool   `json:"ok"`
	Reason    string `json:"reason,omitempty"`
	Fix       string `json:"fix,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Reachable bool   `json:"reachable"`
}

type nextModelResolver interface {
	ResolveNextThreadModel(context.Context, storage.Session, acp.SpawnRequest) (storage.AgentSelection, error)
}

type modelProber interface {
	Probe(ctx context.Context, id string) modelcatalog.ProbeResult
}

// preflightAgentModel reports whether switching to choice would launch, without
// committing anything.
func (s *Server) preflightAgentModel(ctx context.Context, session storage.Session, choice acp.SpawnRequest) modelPreflightResult {
	resolver, ok := s.ACP.(nextModelResolver)
	if !ok {
		return modelPreflightResult{OK: true, Reachable: true}
	}
	selection, err := resolver.ResolveNextThreadModel(ctx, session, choice)
	providerID := strings.ToLower(strings.TrimSpace(selection.ModelProvider))
	if err != nil {
		result := modelPreflightResult{Reason: err.Error(), Reachable: true}
		if providerID == "" {
			providerID = strings.ToLower(strings.TrimSpace(choice.ModelProvider))
		}
		result.Provider = providerID
		if resolved, ok := provider.ModelProviderByID(providerID); ok {
			if isLocalPreflightProvider(providerID) {
				// Resolution may fail only because the local server is down.
				if probe := s.probeProvider(ctx, providerID); !probe.Reachable {
					return unreachableResult(providerID, s.providerBaseURL(providerID, resolved.BaseURL))
				}
			} else if resolved.RequiresAPIKey && !acp.AgentSignsInToProvider(choice.ACPAgent, providerID) && !s.providerKeyReady(providerID) {
				result.Reason = fmt.Sprintf("%s has no API key", resolved.Label)
				result.Fix = "Add the API key in Settings → Providers."
			}
		}
		return result
	}
	if providerID == "" {
		return modelPreflightResult{OK: true, Reachable: true}
	}
	builtin, known := provider.ModelProviderByID(providerID)
	if !known {
		return modelPreflightResult{OK: true, Provider: providerID, Reachable: true}
	}
	result := modelPreflightResult{Provider: providerID, Reachable: true}
	if builtin.RequiresAPIKey && !acp.AgentSignsInToProvider(selection.Agent, providerID) && !s.providerKeyReady(providerID) {
		result.Reason = fmt.Sprintf("%s has no API key", builtin.Label)
		result.Fix = "Add the API key in Settings → Providers."
		return result
	}
	local := isLocalPreflightProvider(providerID)
	if !local && providerID != provider.ProviderOpenRouter {
		result.OK = true
		return result
	}
	probe := s.probeProvider(ctx, providerID)
	if !probe.Reachable {
		if local {
			return unreachableResult(providerID, s.providerBaseURL(providerID, builtin.BaseURL))
		}
		result.Reachable = false
		result.Reason = "Couldn't load the " + builtin.Label + " model list"
		result.Fix = "Check your connection, then recheck."
		return result
	}
	if model := strings.TrimSpace(selection.Model); model != "" && len(probe.Models) > 0 && !catalogHasModel(probe.Models, model) {
		result.Reason = fmt.Sprintf("%s isn't available in %s", model, builtin.Label)
		switch providerID {
		case provider.ProviderOllama:
			result.Fix = fmt.Sprintf("Run `ollama pull %s`.", model)
		case provider.ProviderLMStudio:
			result.Fix = "Load the model in LM Studio's local server."
		case provider.ProviderMLX:
			result.Fix = "Start the MLX server with this model."
		default:
			result.Fix = "Pick another model."
		}
		return result
	}
	result.OK = true
	return result
}

func isLocalPreflightProvider(id string) bool {
	switch id {
	case provider.ProviderOllama, provider.ProviderLMStudio, provider.ProviderMLX:
		return true
	}
	return false
}

func (s *Server) providerBaseURL(id, fallback string) string {
	resolved := provider.ResolveModelProvider(id, s.modelProviders())
	if base := strings.TrimSpace(resolved.Meta.BaseURL); base != "" {
		return base
	}
	return fallback
}

func (s *Server) providerKeyReady(id string) bool {
	resolved := provider.ResolveModelProvider(id, s.modelProviders())
	return s.modelProviderKeyConfigured(resolved.Config, resolved.Meta)
}

func (s *Server) probeProvider(ctx context.Context, id string) modelcatalog.ProbeResult {
	if prober, ok := s.ModelCatalog.(modelProber); ok {
		return prober.Probe(ctx, id)
	}
	if s.ModelCatalog == nil {
		return modelcatalog.ProbeResult{Reachable: true}
	}
	models, err := s.ModelCatalog.ProviderModels(id)
	if err != nil {
		return modelcatalog.ProbeResult{Err: err.Error()}
	}
	return modelcatalog.ProbeResult{Reachable: true, Models: models}
}

func unreachableResult(id, baseURL string) modelPreflightResult {
	result := modelPreflightResult{Provider: id}
	switch id {
	case provider.ProviderOllama:
		result.Reason = "Ollama isn't running at " + displayBaseURL(baseURL)
		result.Fix = "Start Ollama (open the app or run `ollama serve`), then recheck."
	case provider.ProviderLMStudio:
		result.Reason = "LM Studio isn't running at " + displayBaseURL(baseURL)
		result.Fix = "Start LM Studio's local server and load a model."
	default:
		result.Reason = "The MLX server isn't running at " + displayBaseURL(baseURL)
		result.Fix = "Start the MLX server."
	}
	return result
}

func displayBaseURL(raw string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	return strings.TrimSuffix(raw, "/v1")
}

func catalogHasModel(models []modelcatalog.Model, want string) bool {
	want = strings.TrimSuffix(want, ":latest")
	for _, m := range models {
		if strings.TrimSuffix(m.Value, ":latest") == want {
			return true
		}
	}
	return false
}

// handleSessionAgentModelPreflight checks a model switch without applying it.
func (s *Server) handleSessionAgentModelPreflight(w http.ResponseWriter, r *http.Request, session storage.Session) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusNotFound, errors.New("not found"))
		return
	}
	var req struct {
		Agent           string `json:"agent"`
		Model           string `json:"model"`
		ModelProvider   string `json:"model_provider"`
		ReasoningEffort string `json:"reasoning_effort"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if s.ACP == nil || session.RuntimeRef == nil {
		writeError(w, http.StatusBadRequest, errors.New("this thread has no agent to switch"))
		return
	}
	choice := acp.SpawnRequest{
		ACPAgent:        acp.CanonicalAgentName(strings.TrimSpace(req.Agent)),
		Model:           strings.TrimSpace(req.Model),
		ModelProvider:   strings.TrimSpace(req.ModelProvider),
		ReasoningEffort: strings.TrimSpace(req.ReasoningEffort),
	}
	if choice.ACPAgent == "" {
		choice.ACPAgent = acp.CanonicalAgentName(session.RuntimeRef.Agent)
	}
	ctx, cancel := serverActionContext()
	defer cancel()
	writeJSON(w, http.StatusOK, s.preflightAgentModel(ctx, session, choice))
}
