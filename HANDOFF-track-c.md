# Handoff: Track C (MCP marketplace: remote discovery + health check)

Branch wave1/track-c-registry. Everything is in package `registry`; no existing file was modified.

## New API (all in backend/internal/registry)

- `NewRemoteClient(RemoteOptions{}) *RemoteClient` with `Search(ctx, query, cursor, limit) (RemotePage, error)` and `SearchAll(ctx, query, maxPages) ([]RemoteServer, error)`.
  Defaults: base https://registry.modelcontextprotocol.io, TTL 10 min, page size 30, sends `version=latest`.
  Errors: `*RemoteSchemaError` (matches `errors.Is(err, ErrRemoteSchema)`), `*RemoteHTTPError{Status}`. Errors are never cached. Limit clamps to 100, SearchAll to 50 pages and errors on a repeated cursor, cache holds at most 256 entries. A caller-supplied HTTPClient must set a Timeout.
- `CheckHealth(ctx, mcpconfig.Server, timeout, registry.HealthOptions{Installed bool}) HealthReport`. Reuses `mcp.Manager.Test`.
  Classes: spawn_failed, auth_required, timeout, protocol_error, install_required, cancelled.
  Timeout <= 0 means 20 s; anything above 25 s is clamped (internal/mcp's cap).
  `Installed: true` runs the config's command as-is (the app already does that on every connect). `Installed: false` (a config built from a registry listing) refuses stdio commands whose basename is npx, pnpx, pnpm, bunx, yarn, npm, uvx, pipx, pip, pip3, docker, podman, go, cargo, curl, wget, sh, bash or zsh, without spawning, class install_required.
  The installed-server route passes `Installed: true`.

## Wiring to add (owner of httpapi / app composition does this)

1. Construct once at app start, next to wherever `registry.NewService` is built:

       remoteRegistry := registry.NewRemoteClient(registry.RemoteOptions{})

2. Routes (existing registry handler lives in backend/internal/httpapi/registry/handler.go; add alongside it):

       GET  /api/registry/remote/servers?search=<q>&cursor=<c>&limit=<n>
            -> page, err := remoteRegistry.Search(r.Context(), q, cursor, limit); JSON(page)
            map errors.Is(err, registry.ErrRemoteSchema) -> 502 {"error":"registry_schema_mismatch"};
            *registry.RemoteHTTPError / network error -> 502 {"error":"registry_unavailable"}
       POST /api/registry/mcp/{id}/health
            -> find the installed server via the MCP store (ListMCPServers, match ID),
               report := registry.CheckHealth(r.Context(), server, 0, registry.HealthOptions{Installed: true}); JSON(report)

3. HealthReport.Latency is a time.Duration (nanoseconds in JSON). Convert to ms in the handler if the UI wants ms.

## Notes

- CheckHealth launches the command already in the server config (stdio) or dials its URL. It never runs install steps. The remote client never installs anything either.
- Health check for OAuth remote servers: with no token store it reports auth_required (needs_auth) rather than starting a sign-in flow.
- A hung stdio server is stopped by the 2 s terminate grace in internal/mcp, so a timeout check can take about 2 s past the timeout.
- Glama intentionally not implemented.
- go.mod unchanged. Imports internal/mcp from registry: no cycle (build passes).
