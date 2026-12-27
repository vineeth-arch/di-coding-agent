package app

import (
	"net/http"

	prwatchapi "github.com/gluonfield/jaz/backend/internal/httpapi/prwatch"
	"github.com/gluonfield/jaz/backend/internal/server"
)

// prWatchRoutes are the routes under /v1/di/pr-watch/, served by di.PRWatch.
func prWatchRoutes(di *DIModuleServices) server.Routes {
	h := prwatchapi.Handler{Service: di.PRWatch}
	return server.Routes{
		{Pattern: "GET /v1/di/pr-watch/{session}", Handler: http.HandlerFunc(h.Get)},
		{Pattern: "PUT /v1/di/pr-watch/{session}", Handler: http.HandlerFunc(h.Enable)},
		{Pattern: "DELETE /v1/di/pr-watch/{session}", Handler: http.HandlerFunc(h.Disable)},
		{Pattern: "POST /v1/di/pr-watch/{session}/reset", Handler: http.HandlerFunc(h.Reset)},
	}
}
