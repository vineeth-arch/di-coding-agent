# Track G handoff: cost per task in INR and spend alerts

Integrator-only edits. Nothing here is registered yet.

## Routes

Add to `usageRoutes` in `backend/internal/app/routes.go`. Give it a `limits *usagecore.LimitStore` parameter.

```go
{Pattern: "GET /v1/usage/cost",    Handler: usageapi.NewCostHandler(usage)},
{Pattern: "GET /v1/usage/limits",  Handler: usageapi.NewLimitsGetHandler(limits)},
{Pattern: "PUT /v1/usage/limits",  Handler: usageapi.NewLimitsPutHandler(limits)},
{Pattern: "GET /v1/usage/alerts",  Handler: usageapi.NewAlertsHandler(usage, limits)},
```

Add `GET /v1/usage/cost` and `GET /v1/usage/alerts` to `deviceRoutePatterns` in `backend/internal/server/workspace_routes.go` if mobile devices should read them. Limits are probably desktop-only.

## Constructor and fx wiring

```go
limits := usagecore.NewLimitStore(usagecore.LimitsPath(<jaz data root>))
```

Use the same root that `onboardingstate.Path(s.runtimeRoot())` uses (`backend/internal/server/onboarding.go:254`). The file is `<root>/spend_limits.json`. A missing file means no limits.

Provide `*usagecore.LimitStore` in fx next to the existing `usagecore.Service` provider, and add it to the `usageRoutes` call.

## Query parameters

- `GET /v1/usage/cost?range=today|7d|30d` (default `today`).
- `timezone` (IANA) or `tz_offset_minutes`, the same as `/v1/usage/daily`.
- Handlers do not check the HTTP method; the route pattern must carry `GET` or `PUT`.
- `timezone` defaults to `Asia/Kolkata`.
- `PUT /v1/usage/limits` merges into the stored limits: omitted fields keep their value. It takes `{"daily_inr": n, "monthly_inr": n}`. Zero means no limit. The range is 0 to 100,000,000. Unknown fields and negative values return 400.
- `GET /v1/usage/alerts` returns `{daily, monthly}`. Each has `state` of `none`, `ok`, `warn` (80% or more) or `exceeded` (100% or more), plus `spent_inr`, `limit_inr`, `percent`, `label` and `partial`.

## Notes for the integrator

- `UsageEvent` carries no reported cost today, so every figure currently has `label: "estimate"`. The `reported` label is supported by `usagecore.CostWithReported(provider, model, usage, *usd)` for when a runtime starts reporting cost. `CloudUsageEvent.CostUSD` (`storage/cloud_mirror.go`) is not wired into `usage_events`.
- Cost covers the same events as `/v1/usage/models` (turn events from the ACP and cloud runtimes).
- An unknown model gives `known:false` with null `usd` and `inr`. It is listed in `unknown_models` and `complete` is false.
- Per-task cost is `Service.SessionCost(sessionID)`. There is no route yet. Add `GET /v1/sessions/{session}/cost` if the UI needs it.
- The USD to INR rate is `DefaultUSDINR` (88.0, as of 2026-12-01, a guess), overridable with `DI_USD_INR` (1 to 1000). Every response includes `rate`.
- Claude prices follow the coordinator's Anthropic table (cached 2026-11-03), matched on exact version. Cache write is an assumed 1.25x input. Haiku 5.5 is priced at its above-100K tier. GPT/Codex rows remain unverified guesses.
- No CHANGELOG, version or migration changes were made.
- Alert state `unknown` means spend is not fully priced and is below the warn level. A corrupt limits file gives no limits plus `warnings`, not a 500.
- Cost counts turn events from every runtime. Reasoning tokens are costed as output only for the part that exceeds output tokens (see `reasoningOutsideOutput` in `pricing.go`). This can undercount disjoint reasoning that is smaller than output.
- Haiku 5.5 uses the 0.10/0.50 tier per turn up to 100K input tokens and 0.50/2.50 above.
