package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	githubcore "github.com/gluonfield/jaz/backend/internal/github"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/projects"
)

// The JSON shapes mirror the Jaz Cloud /v1/github endpoints the desktop already reads.
type Handler struct {
	service *githubcore.Service
	// Projects resolves a project id to its folder for the issue to PR flow. While nil those
	// endpoints answer 503. Set it with WithProjects.
	Projects ProjectFolders
}

// ProjectFolders is satisfied by *projects.Service.
type ProjectFolders interface {
	StartFolder(ctx context.Context, id string) (*projects.StartFolder, error)
}

// WithProjects sets the project resolver and returns the handler for chaining.
func (h *Handler) WithProjects(p ProjectFolders) *Handler { h.Projects = p; return h }

func NewHandler(service *githubcore.Service) *Handler { return &Handler{service: service} }

type installation struct{}

type statusResponse struct {
	Configured    bool           `json:"configured"`
	Source        string         `json:"source"`
	UserLinked    bool           `json:"user_linked"`
	GitHubLogin   string         `json:"github_login,omitempty"`
	Installations []installation `json:"installations"`
	Message       string         `json:"message,omitempty"`
}

type repoDTO struct {
	Scope         string `json:"scope"`
	RepoID        int64  `json:"repo_id"`
	FullName      string `json:"full_name"`
	DefaultBranch string `json:"default_branch"`
	Private       bool   `json:"private"`
	Archived      bool   `json:"archived"`
	HTMLURL       string `json:"html_url"`
}

type reposResponse struct {
	Repos      []repoDTO `json:"repos"`
	UserLinked bool      `json:"user_linked"`
}

func (h *Handler) Status(w http.ResponseWriter, r *http.Request) {
	login, err := h.service.Login(r.Context())
	if err != nil {
		httpapi.WriteJSON(w, http.StatusOK, statusResponse{Source: "gh", Installations: []installation{}, Message: err.Error()})
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, statusResponse{Configured: true, Source: "gh", UserLinked: true, GitHubLogin: login, Installations: []installation{}})
}

func (h *Handler) Repos(w http.ResponseWriter, r *http.Request) {
	repos, err := h.service.Repos(r.Context())
	if err != nil {
		httpapi.WriteError(w, http.StatusBadGateway, err)
		return
	}
	query := strings.ToLower(r.URL.Query().Get("q"))
	out := reposResponse{Repos: []repoDTO{}, UserLinked: true}
	for _, repo := range repos {
		if strings.Contains(strings.ToLower(repo.FullName), query) {
			out.Repos = append(out.Repos, repoDTO{"user", repo.ID, repo.FullName, repo.DefaultBranch, repo.Private, repo.Archived, repo.HTMLURL})
		}
	}
	httpapi.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) Clone(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FullName string `json:"full_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, err)
		return
	}
	path, err := h.service.Clone(r.Context(), req.FullName)
	switch {
	case errors.Is(err, githubcore.ErrInvalidRepo):
		httpapi.WriteError(w, http.StatusBadRequest, err)
	case errors.Is(err, githubcore.ErrConflict):
		httpapi.WriteError(w, http.StatusConflict, err)
	case err != nil:
		httpapi.WriteError(w, http.StatusBadGateway, err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, map[string]string{"path": path})
	}
}
