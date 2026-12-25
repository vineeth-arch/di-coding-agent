package github

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"strconv"
	"strings"

	githubcore "github.com/gluonfield/jaz/backend/internal/github"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
)

// statusClientClosed is the de facto status for a request the client abandoned (nginx 499).
const statusClientClosed = 499

// writeFailure maps service errors to HTTP statuses.
func writeFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, context.Canceled):
		w.WriteHeader(statusClientClosed)
	case errors.Is(err, context.DeadlineExceeded):
		httpapi.WriteError(w, http.StatusGatewayTimeout, err)
	case errors.Is(err, githubcore.ErrNotLoggedIn):
		httpapi.WriteError(w, http.StatusUnauthorized, err)
	case errors.Is(err, githubcore.ErrNotFound), errors.Is(err, githubcore.ErrNoWorktree), errors.Is(err, fs.ErrNotExist):
		httpapi.WriteError(w, http.StatusNotFound, err)
	case errors.Is(err, githubcore.ErrInvalidRepo), errors.Is(err, githubcore.ErrInvalidNumber),
		errors.Is(err, githubcore.ErrInvalidBranch), errors.Is(err, githubcore.ErrInvalidInput):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	case errors.Is(err, githubcore.ErrDirtyTree), errors.Is(err, githubcore.ErrBranchExists),
		errors.Is(err, githubcore.ErrNoCommits), errors.Is(err, githubcore.ErrRemoteMismatch):
		httpapi.WriteError(w, http.StatusConflict, err)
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

// decode reads a JSON POST body: application/json only, unknown fields rejected.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		httpapi.WriteError(w, http.StatusUnsupportedMediaType, errors.New("Content-Type must be application/json"))
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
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

// projectDir resolves a project id to its folder server side; clients never send paths.
func (h *Handler) projectDir(w http.ResponseWriter, r *http.Request, id string) (string, bool) {
	if h.Projects == nil {
		httpapi.WriteError(w, http.StatusServiceUnavailable, errors.New("projects are not available"))
		return "", false
	}
	if strings.TrimSpace(id) == "" {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New("project is required"))
		return "", false
	}
	folder, err := h.Projects.StartFolder(r.Context(), id)
	if err != nil {
		writeFailure(w, err)
		return "", false
	}
	if folder == nil || folder.Path == "" {
		httpapi.WriteError(w, http.StatusNotFound, errors.New("project has no folder on this device"))
		return "", false
	}
	return folder.Path, true
}

// IssueToPR is step one: plan the branch (dry run unless execute is true) and, when executing,
// create it in a separate git worktree. The project's own checkout is never switched.
func (h *Handler) IssueToPR(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Project string `json:"project"`
		Issue   int    `json:"issue"`
		Execute bool   `json:"execute"`
	}
	if !decode(w, r, &req) {
		return
	}
	dir, ok := h.projectDir(w, r, req.Project)
	if !ok {
		return
	}
	plan, err := h.service.Prepare(r.Context(), githubcore.PrepareInput{Dir: dir, Issue: req.Issue, Execute: req.Execute})
	if err != nil {
		writeFailure(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, plan)
}

// OpenIssuePR is step two: push the issue's worktree branch and open a draft PR. It never merges.
func (h *Handler) OpenIssuePR(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Project string `json:"project"`
		Issue   int    `json:"issue"`
	}
	if !decode(w, r, &req) {
		return
	}
	dir, ok := h.projectDir(w, r, req.Project)
	if !ok {
		return
	}
	plan, err := h.service.OpenPR(r.Context(), githubcore.OpenPRInput{Dir: dir, Issue: req.Issue})
	if err != nil {
		writeFailure(w, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, plan)
}
