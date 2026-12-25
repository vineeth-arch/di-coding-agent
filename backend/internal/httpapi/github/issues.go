package github

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	githubcore "github.com/gluonfield/jaz/backend/internal/github"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
)

// writeFailure maps service errors to HTTP statuses: bad input is 400, a missing gh is 503, the rest 502.
func writeFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, githubcore.ErrInvalidRepo), errors.Is(err, githubcore.ErrInvalidNumber),
		errors.Is(err, githubcore.ErrInvalidBranch), errors.Is(err, githubcore.ErrInvalidInput):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	case errors.Is(err, githubcore.ErrNotInstalled):
		httpapi.WriteError(w, http.StatusServiceUnavailable, err)
	default:
		httpapi.WriteError(w, http.StatusBadGateway, err)
	}
}

func queryInt(r *http.Request, key string) (int, error) {
	v := r.URL.Query().Get(key)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, githubcore.ErrInvalidInput
	}
	return n, nil
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return false
	}
	return true
}

// Issues lists issues: GET ?repo=owner/name&state=&labels=a,b&limit=.
func (h *Handler) Issues(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := queryInt(r, "limit")
	if err != nil {
		writeFailure(w, err)
		return
	}
	f := githubcore.IssueFilter{State: q.Get("state"), Limit: limit}
	if l := q.Get("labels"); l != "" {
		f.Labels = strings.Split(l, ",")
	}
	issues, err := h.service.ListIssues(r.Context(), q.Get("repo"), f)
	if err != nil {
		writeFailure(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"issues": issues})
}

// Issue returns one issue: GET ?repo=owner/name&number=7.
func (h *Handler) Issue(w http.ResponseWriter, r *http.Request) {
	number, err := queryInt(r, "number")
	if err != nil {
		writeFailure(w, err)
		return
	}
	issue, err := h.service.ViewIssue(r.Context(), r.URL.Query().Get("repo"), number)
	if err != nil {
		writeFailure(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, issue)
}

// IssueToPR plans (dry run, the default) or executes the issue to PR flow. It never merges.
func (h *Handler) IssueToPR(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Dir     string `json:"dir"`
		Issue   int    `json:"issue"`
		Execute bool   `json:"execute"`
		Ready   bool   `json:"ready"`
	}
	if !decode(w, r, &req) {
		return
	}
	plan, err := h.service.IssueToPR(r.Context(), githubcore.IssueToPRInput{Dir: req.Dir, Issue: req.Issue, Execute: req.Execute, Ready: req.Ready})
	if err != nil {
		writeFailure(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, plan)
}
