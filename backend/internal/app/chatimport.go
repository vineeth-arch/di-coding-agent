package app

import (
	chatimportapi "github.com/gluonfield/jaz/backend/internal/httpapi/chatimport"
	"github.com/gluonfield/jaz/backend/internal/server"
)

// chatImportRoutes are the routes under /v1/di/chat-import, served by di.ChatImport.
func chatImportRoutes(di *DIModuleServices) server.Routes {
	var routes server.Routes
	for pattern, handle := range (chatimportapi.Handler{Service: di.ChatImport}).Routes() {
		routes = append(routes, server.Route{Pattern: pattern, Handler: handle})
	}
	return routes
}
