// Package committext serves drafts of commit and pull request text.
package committext

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	core "github.com/gluonfield/jaz/backend/internal/committext"
	"github.com/gluonfield/jaz/backend/internal/httpapi"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type Handler struct{ runner core.Runner }

func NewHandler(runner core.Runner) *Handler { return &Handler{runner: runner} }

// Draft takes {"kind":"commit"|"pr"} and answers with a title and body.
func (h *Handler) Draft(w http.ResponseWriter, r *http.Request, session storage.Session) {
	var input struct {
		Kind core.Kind `json:"kind"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil ||
		(input.Kind != core.Commit && input.Kind != core.PullRequest) {
		httpapi.WriteError(w, http.StatusBadRequest, errors.New(`kind must be "commit" or "pr"`))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), core.Timeout)
	defer cancel()
	draft, err := core.Write(ctx, h.runner, session, input.Kind)
	var refusal core.Refusal
	switch {
	case errors.As(err, &refusal):
		httpapi.WriteError(w, http.StatusConflict, err)
	case errors.Is(err, context.DeadlineExceeded):
		httpapi.WriteError(w, http.StatusGatewayTimeout, errors.New("the agent took too long to write a draft"))
	case err != nil:
		httpapi.WriteError(w, http.StatusBadGateway, err)
	default:
		httpapi.WriteJSON(w, http.StatusOK, draft)
	}
}
