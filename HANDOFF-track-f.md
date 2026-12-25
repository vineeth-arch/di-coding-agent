# Track F handoff: project-based MCP recommendations

Package `backend/internal/registry`, files `recommend.go`, `recommend_profile.go`, tests and `testdata/projects/**`.

## API
- `Profile(dir) ProjectProfile`, `ProfileContext(ctx, dir)`: read-only, depth 2, 1 MB per file, 2 s deadline (`Truncated` set if cut short). Never opens `.env*` except `.env.example/.sample/.template` (key names only). `.git/config` yields only the host, never the URL.
- `Recommend(profile, []mcpconfig.Server) []Recommendation`, `RecommendNames(profile, []string)`.
- `Resolve(ctx, *RemoteClient, recs) []Recommendation`: optional, concurrent, 5 s per lookup, errors leave the rec unchanged, exact registry-name match only.

## Wanted route (httpapi, not written here)
`GET /v1/di/registry/recommendations?project=<id>[&resolve=1]`
1. Resolve `<id>` to the project's root directory with the existing project store (reject unknown ids; never accept a raw path from the client).
2. `p := registry.ProfileContext(r.Context(), dir)`.
3. `installed` = the workspace's `mcpconfig` servers (same list the registry service already loads).
4. `recs := registry.Recommend(p, installed)`; if `resolve=1` and a `*RemoteClient` is configured, `recs = registry.Resolve(r.Context(), client, recs)`.
5. Respond `{"profile": p, "recommendations": recs}`. Both types already have JSON tags; `recs` is never null.

Open on a project: call it once and show each rec's `reason`, `permissions`, `transport` and an Install action; grey out `already_installed`, show `overlaps_with` as a hint.

## Review needed
- Registry names were verified live on 2026-12-25 (`DI_LIVE_REGISTRY=1 go test -run TestLiveRegistryNames ./internal/registry/` re-checks them). Postgres has no official entry, so its `registryName` is empty and it is never resolved. `Resolve` searches by the full registry name.
- Rules for MySQL, Redis, Mongo, Firebase, Netlify, Jira are detected in the profile but have no recommendation yet.
