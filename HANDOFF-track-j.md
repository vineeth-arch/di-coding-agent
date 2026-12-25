# Track J handoff: design tokens and click-to-source

Routes are NOT registered. Packages: `backend/internal/designtokens`, `backend/internal/inspect`, `backend/internal/httpapi/designtokens`.

## Routes

| Method | Path | Handler |
|---|---|---|
| GET | `/v1/di/projects/{id}/design/tokens` | `GetTokens` |
| PUT | `/v1/di/projects/{id}/design/tokens` | `PutToken` |
| POST | `/v1/di/projects/{id}/design/inspect` | `Inspect` |

The project folder never comes from the client. The handler calls `StartFolder(ctx, id)` and reads `PathValue("id")`, so register with Go 1.22 mux patterns.

## Wiring (for example in `internal/app/project_routes.go`, inside `server.Routes{...}`)

```go
import designapi "github.com/gluonfield/jaz/backend/internal/httpapi/designtokens"

design := &designapi.Handler{Folders: service} // *projects.Service has StartFolder(ctx, id)
...
{Pattern: "GET /v1/di/projects/{id}/design/tokens", Handler: http.HandlerFunc(design.GetTokens)},
{Pattern: "PUT /v1/di/projects/{id}/design/tokens", Handler: http.HandlerFunc(design.PutToken)},
{Pattern: "POST /v1/di/projects/{id}/design/inspect", Handler: http.HandlerFunc(design.Inspect)},
```

A nil `*Handler` or nil `Folders` answers 503. A project without a folder answers 404. Cloud projects: use `route(...)` with `http.NotFound` as the remote fallback, as `start-folder` does.

## Contracts

- GET tokens returns `{"tokens":[{name,value,file,line,selector}],"truncated":bool}` (caps: 50k entries, 5k tokens). `file` is relative to the project folder.
- PUT tokens body is `{file,name,selector,line,oldValue,newValue}. Content-Type must be application/json (415), unknown fields and trailing data give 400, bodies over 64 KB give 413. `line` must match the token's `line` from GET, otherwise 409`. It returns 200 `{"diff":"<unified diff>"}`, 409 when the current value differs from `oldValue`, 404 when the declaration does not exist, and 400 for an invalid value or a path outside the folder. Values are capped at 200 chars and may not contain `; { } \n </ /* */` or `url(javascript:`.
- POST inspect body is the element descriptor `{tag,id,classes[],text<=200,dataSource?}`. It returns `{source?:{file,line,column?}, candidates:[{file,line,score,snippet}], truncated?}`. A `dataSource` of `file:line[:col]` (relative or absolute) is validated to resolve inside the folder, and when present no search runs. Otherwise the top 5 candidates come back, searched with a 10s timeout, 2000 files and a 1 MB per-file cap.

## Capturing the element descriptor in the preview

`internal/httpapi/preview` is a reverse proxy and file server for the user's dev server (`createProxy`, `serveFile`). It does not inject anything today, and the preview runs in a separate origin per proxy. `internal/browsercontrol/dom_scripts.go` has no hook for this either, but `elementResolverJS()` already shows the pattern: self-contained JS strings evaluated in the page.

Suggested hook, in the frontend (no backend change needed):

1. When "inspect" mode is on, inject a script into the preview webview (Electron `webContents.executeJavaScript` or `<webview>` preload). The script adds a capture-phase `click` listener that calls `preventDefault`/`stopPropagation` and builds the descriptor from `e.target`.
2. Descriptor fields:
   - `tag` is `el.tagName.toLowerCase()`.
   - `id` is `el.id`.
   - `classes` is `[...el.classList]`.
   - `text` is `el.innerText` collapsed and sliced to 200 chars.
   - `dataSource` is `el.closest('[data-source],[data-inspector-relative-path]')`. Read `data-source`, or join `data-inspector-relative-path` with `data-inspector-line` and `data-inspector-column`. If neither exists, take React's `_debugSource` from the fiber key (`Object.keys(el).find(k => k.startsWith('__reactFiber$'))`, then walk `.return` until `_debugSource` is set) and emit `${fileName}:${lineNumber}:${columnNumber}`.
3. Post the result through the preload/IPC bridge to the renderer, which POSTs it to `/v1/di/projects/{id}/design/inspect`.
4. Frontend can cache the last `tokens` response and send `oldValue` back unchanged for optimistic concurrency, handling 409 by re-fetching.

For the `data-source` attribute, projects need a dev-time plugin (`@react-dev-inspector`, `vite-plugin-vue-inspector`, or Babel `jsx-source`). Without one the backend falls back to the text/id/class search.

## Notes

- Scan covers `.css`, `.scss`, `.pcss` blocks whose selector is a compound starting with `:root`, `html`, `.dark` or `[data-theme`, including inside `@media`. Combinator selectors such as `.dark .card` are ignored.
- `Update` identifies a declaration by `file + name + selector + oldValue`. If two identical declarations exist in the same block, the first is rewritten.
- Writes are atomic (temp file plus rename in the same directory) and keep the file mode.
