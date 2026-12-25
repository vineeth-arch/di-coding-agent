package github

import (
	"net/http"

	githubcore "github.com/gluonfield/jaz/backend/internal/github"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
)

// Pulls lists pull requests: GET ?repo=owner/name&state=&limit=.
func (h *Handler) Pulls(w http.ResponseWriter, r *http.Request) {
	limit, err := queryInt(r, "limit")
	if err != nil {
		writeFailure(w, err)
		return
	}
	q := r.URL.Query()
	prs, err := h.service.ListPRs(r.Context(), q.Get("repo"), githubcore.PRFilter{State: q.Get("state"), Limit: limit})
	if err != nil {
		writeFailure(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"pulls": prs})
}

// CreatePull opens a pull request, as a draft unless draft is explicitly false.
func (h *Handler) CreatePull(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Repo  string `json:"repo"`
		Title string `json:"title"`
		Body  string `json:"body"`
		Base  string `json:"base"`
		Head  string `json:"head"`
		Draft *bool  `json:"draft"`
	}
	if !decode(w, r, &req) {
		return
	}
	url, err := h.service.CreatePR(r.Context(), githubcore.CreatePRInput{Repo: req.Repo, Title: req.Title, Body: req.Body, Base: req.Base, Head: req.Head, Draft: req.Draft})
	if err != nil {
		writeFailure(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]string{"url": url})
}
