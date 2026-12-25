package usage

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	usagecore "github.com/gluonfield/jaz/backend/internal/usage"
)

type costDTO struct {
	USD   *float64 `json:"usd"` // nil when the model has no known price
	INR   *float64 `json:"inr"`
	Label string   `json:"label,omitempty"`
	Known bool     `json:"known"`
}

type modelCostDTO struct {
	ModelProvider string         `json:"model_provider"`
	Model         string         `json:"model"`
	Usage         usageTotalsDTO `json:"usage"`
	Cost          costDTO        `json:"cost"`
}

type costResponse struct {
	Range         string         `json:"range"`
	Rate          usagecore.Rate `json:"rate"`
	Total         costDTO        `json:"total"`
	Complete      bool           `json:"complete"`
	UnknownModels []string       `json:"unknown_models"`
	UnknownTokens int64          `json:"unknown_tokens"`
	Models        []modelCostDTO `json:"models"`
}

func toCostDTO(c usagecore.Cost) costDTO {
	if !c.Known {
		return costDTO{}
	}
	return costDTO{USD: &c.USD, INR: &c.INR, Label: c.Label, Known: true}
}

type costHandler struct{ service usagecore.Service }

// NewCostHandler serves GET cost summaries for range=today|7d|30d.
func NewCostHandler(service usagecore.Service) http.Handler { return costHandler{service} }

func (h costHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpapi.WriteError(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	params := r.URL.Query()
	loc, err := parseLocation(params.Get("timezone"), params.Get("tz_offset_minutes"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	rng := params.Get("range")
	if rng == "" {
		rng = usagecore.CostToday
	}
	b, err := h.service.CostSummary(rng, loc)
	switch {
	case errors.Is(err, usagecore.ErrUnsupported):
		httpapi.WriteError(w, http.StatusNotImplemented, err)
	case errors.Is(err, usagecore.ErrInvalidCostRange):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	case err != nil:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, costDTOs(b))
	}
}

func costDTOs(b usagecore.CostBreakdown) costResponse {
	out := costResponse{Range: b.Range, Rate: b.Rate, Total: toCostDTO(b.Total), Complete: b.Complete,
		UnknownModels: append([]string{}, b.UnknownModels...), UnknownTokens: b.UnknownTokens,
		Models: make([]modelCostDTO, len(b.Models))}
	for i, m := range b.Models {
		out.Models[i] = modelCostDTO{ModelProvider: m.ModelProvider, Model: m.Model, Usage: usageDTO(m.Usage), Cost: toCostDTO(m.Cost)}
	}
	return out
}

type limitsHandler struct{ store *usagecore.LimitStore }

// NewLimitsHandler serves GET and PUT of the daily/monthly INR spend limits.
func NewLimitsHandler(store *usagecore.LimitStore) http.Handler { return limitsHandler{store} }

func (h limitsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		l, err := h.store.Load()
		if err != nil {
			httpapi.WriteError(w, http.StatusInternalServerError, err)
			return
		}
		httpapi.WriteJSON(w, http.StatusOK, l)
	case http.MethodPut:
		var l usagecore.Limits
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&l); err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, errors.New("body must be JSON {daily_inr, monthly_inr}"))
			return
		}
		if err := l.Validate(); err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, err)
			return
		}
		if err := h.store.Save(l); err != nil {
			httpapi.WriteError(w, http.StatusInternalServerError, err)
			return
		}
		httpapi.WriteJSON(w, http.StatusOK, l)
	default:
		httpapi.WriteError(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
	}
}

type alertsHandler struct {
	service usagecore.Service
	store   *usagecore.LimitStore
}

// NewAlertsHandler serves GET spend alert states against the saved limits.
func NewAlertsHandler(service usagecore.Service, store *usagecore.LimitStore) http.Handler {
	return alertsHandler{service, store}
}

func (h alertsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpapi.WriteError(w, http.StatusMethodNotAllowed, errors.New("method not allowed"))
		return
	}
	params := r.URL.Query()
	loc, err := parseLocation(params.Get("timezone"), params.Get("tz_offset_minutes"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	limits, err := h.store.Load()
	if err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return
	}
	alerts, err := h.service.SpendAlerts(limits, loc)
	switch {
	case errors.Is(err, usagecore.ErrUnsupported):
		httpapi.WriteError(w, http.StatusNotImplemented, err)
	case err != nil:
		httpapi.WriteError(w, http.StatusInternalServerError, err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, alerts)
	}
}
