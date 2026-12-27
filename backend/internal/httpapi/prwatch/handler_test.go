package prwatch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gluonfield/jaz/backend/internal/github"
	"github.com/gluonfield/jaz/backend/internal/prwatch"
	"github.com/gluonfield/jaz/backend/internal/storage"
)

type fake struct{ err error }

func (f fake) View(id string) (prwatch.View, error) {
	return prwatch.View{State: "off", WakesAllowed: 3}, f.err
}

func (f fake) Enable(context.Context, string) (prwatch.View, error) {
	return prwatch.View{On: true, Repo: "o/r", Number: 3, State: "watching"}, f.err
}
func (f fake) Disable(id string) (prwatch.View, error) { return f.View(id) }
func (f fake) Reset(id string) (prwatch.View, error)   { return f.View(id) }

func TestStatusAndBody(t *testing.T) {
	for _, c := range []struct {
		err  error
		code int
		body string
	}{
		{nil, http.StatusOK, `"on":true,"repo":"o/r","number":3`},
		{storage.ErrSessionNotFound, http.StatusNotFound, "session not found"},
		{github.ErrNoPR, http.StatusConflict, "no pull request"},
		{github.ErrNotInstalled, http.StatusConflict, "not installed"},
		{github.ErrNotLoggedIn, http.StatusConflict, "not signed in"},
		{prwatch.ErrFinished, http.StatusConflict, "already merged"},
		{errors.New("gh broke"), http.StatusBadGateway, "gh broke"},
	} {
		w := httptest.NewRecorder()
		Handler{Service: fake{c.err}}.Enable(w, httptest.NewRequest(http.MethodPut, "/v1/di/pr-watch/s", nil))
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.body) {
			t.Errorf("%v: %d %s", c.err, w.Code, w.Body)
		}
	}
}
