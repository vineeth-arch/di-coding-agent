package usage

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
	usagecore "github.com/gluonfield/jaz/backend/internal/usage"
)

var errInternal = errors.New("internal error")

func internalError(w http.ResponseWriter, op string, err error) {
	slog.Error("usage cost: "+op, "error", err)
	httpapi.WriteError(w, http.StatusInternalServerError, errInternal)
}

// costDTO has null usd/inr when nothing could be priced.
type costDTO struct {
	USD           *float64 `json:"usd"`
	INR           *float64 `json:"inr"`
	Label         string   `json:"label,omitempty"`
	Known         bool     `json:"known"`
	Partial       bool     `json:"partial,omitempty"`
	UnknownModels []string `json:"unknown_models,omitempty"`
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
	Notes         []string       `json:"notes"`
}

func toCostDTO(c usagecore.Cost) costDTO {
	d := costDTO{Partial: c.Partial, UnknownModels: c.UnknownModels}
	if c.Known {
		d.USD, d.INR, d.Label, d.Known = &c.USD, &c.INR, c.Label, true
	}
	return d
}

type costHandler struct{ service usagecore.Service }

// NewCostHandler serves cost summaries for range=today|7d|30d. Register it
// with a GET pattern.
func NewCostHandler(service usagecore.Service) http.Handler { return costHandler{service} }

func (h costHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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
		internalError(w, "summary", err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, costDTOs(b))
	}
}

func costDTOs(b usagecore.CostBreakdown) costResponse {
	out := costResponse{Range: b.Range, Rate: b.Rate, Total: toCostDTO(b.Total), Complete: b.Complete,
		UnknownModels: append([]string{}, b.UnknownModels...), UnknownTokens: b.UnknownTokens,
		Models: make([]modelCostDTO, len(b.Models)), Notes: b.Notes}
	for i, m := range b.Models {
		out.Models[i] = modelCostDTO{ModelProvider: m.ModelProvider, Model: m.Model, Usage: usageDTO(m.Usage), Cost: toCostDTO(m.Cost)}
	}
	return out
}

type limitsResponse struct {
	usagecore.Limits
	Warnings []string `json:"warnings,omitempty"`
}

const corruptLimitsWarning = "spend limits file is unreadable; no limits are applied until limits are saved again"

// loadLimits treats a corrupt file as "no limits" plus a warning.
func loadLimits(store *usagecore.LimitStore) (usagecore.Limits, []string, error) {
	l, err := store.Load()
	if errors.Is(err, usagecore.ErrCorruptLimits) {
		slog.Warn("usage cost: " + err.Error())
		return usagecore.Limits{}, []string{corruptLimitsWarning}, nil
	}
	return l, nil, err
}

type limitsGetHandler struct{ store *usagecore.LimitStore }

// NewLimitsGetHandler serves the saved spend limits (GET).
func NewLimitsGetHandler(store *usagecore.LimitStore) http.Handler { return limitsGetHandler{store} }

func (h limitsGetHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l, warnings, err := loadLimits(h.store)
	if err != nil {
		internalError(w, "load limits", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, limitsResponse{Limits: l, Warnings: warnings})
}

type limitsPutHandler struct{ store *usagecore.LimitStore }

// NewLimitsPutHandler updates spend limits (PUT). Omitted fields keep their
// stored value.
func NewLimitsPutHandler(store *usagecore.LimitStore) http.Handler { return limitsPutHandler{store} }

type limitsPatch struct {
	DailyINR   *float64 `json:"daily_inr"`
	MonthlyINR *float64 `json:"monthly_inr"`
}

func (h limitsPutHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var p limitsPatch
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	err := dec.Decode(&p)
	if err == nil {
		if _, extra := dec.Token(); extra != io.EOF {
			err = errors.New("trailing data")
			if extra != nil {
				var tooBig *http.MaxBytesError
				if errors.As(extra, &tooBig) {
					err = extra
				}
			}
		}
	}
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		httpapi.WriteError(w, http.StatusRequestEntityTooLarge, errors.New("request body too large"))
		return
	case err != nil || (p.DailyINR == nil && p.MonthlyINR == nil):
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("body must be a single JSON object with daily_inr and/or monthly_inr"))
		return
	}
	for name, v := range map[string]*float64{"daily_inr": p.DailyINR, "monthly_inr": p.MonthlyINR} {
		if v == nil {
			continue
		}
		if err := (usagecore.Limits{}).ValidateField(name, *v); err != nil {
			httpapi.WriteError(w, http.StatusBadRequest, err)
			return
		}
	}
	l, err := h.store.Patch(p.DailyINR, p.MonthlyINR)
	if err != nil {
		internalError(w, "save limits", err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, limitsResponse{Limits: l})
}

type alertsHandler struct {
	service usagecore.Service
	store   *usagecore.LimitStore
}

// NewAlertsHandler serves spend alert states against the saved limits (GET).
func NewAlertsHandler(service usagecore.Service, store *usagecore.LimitStore) http.Handler {
	return alertsHandler{service, store}
}

func (h alertsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	loc, err := parseLocation(params.Get("timezone"), params.Get("tz_offset_minutes"))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	limits, warnings, err := loadLimits(h.store)
	if err != nil {
		internalError(w, "load limits", err)
		return
	}
	alerts, err := h.service.SpendAlerts(limits, loc)
	switch {
	case errors.Is(err, usagecore.ErrUnsupported):
		httpapi.WriteError(w, http.StatusNotImplemented, err)
	case err != nil:
		internalError(w, "alerts", err)
	default:
		alerts.Warnings = warnings
		httpapi.WriteJSON(w, http.StatusOK, alerts)
	}
}
