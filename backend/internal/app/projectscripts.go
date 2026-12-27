package app

import (
	projectscriptsapi "github.com/gluonfield/jaz/backend/internal/httpapi/projectscripts"
	"github.com/gluonfield/jaz/backend/internal/server"
)

// projectScriptRoutes are the routes under /v1/di/project-scripts/, served by di.ProjectScripts.
func projectScriptRoutes(di *DIModuleServices) server.Routes {
	var routes server.Routes
	for pattern, handle := range (projectscriptsapi.Handler{Service: di.ProjectScripts}).Routes() {
		routes = append(routes, server.Route{Pattern: pattern, Handler: handle})
	}
	return routes
}
