package failover

import (
	"net/http"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
)

// Session recovery endpoints. Lane D implements them.

func (h Handler) ListCheckpoints(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, http.StatusNotImplemented, errNotImplemented)
}

func (h Handler) ResumeCheckpoint(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, http.StatusNotImplemented, errNotImplemented)
}

// ForkCheckpoint creates a new thread continuing from this checkpoint.
func (h Handler) ForkCheckpoint(w http.ResponseWriter, r *http.Request) {
	httpapi.WriteError(w, http.StatusNotImplemented, errNotImplemented)
}
