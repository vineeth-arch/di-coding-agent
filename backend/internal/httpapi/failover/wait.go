package failover

import (
	"net/http"
	"time"

	"github.com/gluonfield/jaz/backend/internal/httpapi"
)

func (h Handler) GetWait(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ResumeAt time.Time `json:"resume_at,omitzero"`
	}
	if wait, ok := h.Service.Wait(r.PathValue("session")); ok {
		body.ResumeAt = wait.ResumeAt
	}
	httpapi.WriteJSON(w, http.StatusOK, body)
}

func (h Handler) CancelWait(w http.ResponseWriter, r *http.Request) {
	if err := h.Service.DropWait(r.PathValue("session")); err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, err)
		return
	}
	httpapi.WriteJSON(w, http.StatusOK, map[string]any{"ok": true})
}
