package github

import (
	"net/http"

	githubcore "github.com/gluonfield/jaz/backend/internal/github"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
)

// ActionRuns lists Actions runs: GET ?repo=owner/name&branch=x or &pr=3, plus optional &limit=.
func (h *Handler) ActionRuns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, err := queryInt(r, "limit")
	if err != nil {
		writeFailure(w, err)
		return
	}
	if q.Get("pr") != "" && q.Get("branch") != "" {
		writeFailure(w, githubcore.ErrInvalidInput)
		return
	}
	var runs []githubcore.WorkflowRun
	if q.Get("pr") != "" {
		var pr int
		if pr, err = queryInt(r, "pr"); err == nil {
			runs, err = h.service.PRRuns(r.Context(), q.Get("repo"), pr, limit)
		}
	} else {
		runs, err = h.service.BranchRuns(r.Context(), q.Get("repo"), q.Get("branch"), limit)
	}
	if err != nil {
		writeFailure(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"runs": runs})
}
