package app

import (
	compareapi "github.com/gluonfield/jaz/backend/internal/httpapi/compare"
	"github.com/gluonfield/jaz/backend/internal/server"
)

// compareRoutes are the routes under /v1/di/compare, served by di.Compare.
func compareRoutes(di *DIModuleServices) server.Routes {
	var routes server.Routes
	for pattern, handle := range (compareapi.Handler{Service: di.Compare}).Routes() {
		routes = append(routes, server.Route{Pattern: pattern, Handler: handle})
	}
	return routes
}
