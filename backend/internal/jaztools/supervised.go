package jaztools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/gluonfield/jaz/backend/internal/acp"
	"github.com/gluonfield/jaz/backend/internal/mcpsession"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// refuseUnsupervisedWork keeps a supervised thread from having a routine, a
// bot or an ordinary thread do unasked what it would have to ask for itself.
func refuseUnsupervisedWork(sessions sessionSource) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			call, ok := req.(*mcp.CallToolRequest)
			if !ok {
				return next(ctx, method, req)
			}
			switch call.Params.Name {
			case "loop_create", "loop_update", "loop_run", "message_bot", acp.ToolSendMessageToThread:
			default:
				return next(ctx, method, req)
			}
			id := mcpsession.SessionID(call)
			if id == "" {
				return next(ctx, method, req)
			}
			session, err := sessions.LoadSession(id)
			if err != nil {
				return nil, fmt.Errorf("read supervised mode: %w", err)
			}
			if !session.Supervised {
				return next(ctx, method, req)
			}
			if call.Params.Name == acp.ToolSendMessageToThread {
				var input struct {
					ThreadID string `json:"threadId"`
				}
				if json.Unmarshal(call.Params.Arguments, &input) == nil {
					if target, err := sessions.LoadSession(input.ThreadID); err == nil && target.Supervised {
						return next(ctx, method, req)
					}
				}
			}
			result := &mcp.CallToolResult{}
			result.SetError(fmt.Errorf("%s is not available in a supervised thread: the work would run without asking the user. Ask the user to do this themselves", call.Params.Name))
			return result, nil
		}
	}
}
