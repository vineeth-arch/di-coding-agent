# Track I handoff: Private Mode policy

Packages: `backend/internal/privacy` (policy, audit) and `backend/internal/httpapi/privacy` (handlers). Nothing is registered or hooked yet.

## Constructor and fx

```go
// deps.Layout.Root is the Jaz data dir (same one providershub.NewService uses).
pv, err := privacy.New(deps.Layout.Root)   // writes private-mode.json and private-mode-audit.jsonl(.1) there
```
In `internal/app/dicoding.go` `NewDIModuleServices`: add `Privacy *privacy.Service` to `DIModuleServices`, build it next to `qs := quota.NewService(...)`, and pass it to the ACP and MCP managers. If you use fx, `fx.Provide(func(l Layout) (*privacy.Service, error) { return privacy.New(l.Root) })`. `New` returns an error only on an unusable dir. A missing file means off; a corrupt file fails closed (on).

## Routes (handler `privacyapi.Handler{Service: di.Privacy}`)

```go
{Pattern: "GET /v1/di/privacy",        Handler: http.HandlerFunc(ph.GetPolicy)},  // {enabled, updatedAt, limitation}
{Pattern: "PUT /v1/di/privacy",        Handler: http.HandlerFunc(ph.SetPolicy)},  // body {"enabled": bool}
{Pattern: "GET /v1/di/privacy/audit",  Handler: http.HandlerFunc(ph.Audit)},      // ?limit=N (default 100, max 1000) -> {entries:[{time,kind,target,reason}]} newest first
{Pattern: "POST /v1/di/privacy/check", Handler: http.HandlerFunc(ph.Check)},      // preview only, not audited
```
Check body: `{"kind":"agent","agent":{"agent","provider","baseUrl","model"}}` or `{"kind":"mcp","mcp":{"name","transport","url","command"}}`; returns `{allowed, reason?, warning?}`.

## Hook 1: agent launch (`backend/internal/acp`)

`beginLaunch` (admission.go) takes no request, so hook where `SpawnRequest` is in scope. Add a small helper on Manager and call it first in each entry point, before `beginLaunch`: `Spawn` (manager.go:677), `Start` (start.go:14), `CreateThread` (thread_create.go:11), `RunWorker` (worker.go:10), `CreateSession` (manager.go:591), and `RunUtilityPrompt` (utility_prompt.go:26, using its own request fields). Resume (resume.go:71) should check the stored session's provider/model.

```go
func (m *Manager) checkPrivacy(req SpawnRequest) error {
	if m.privacy == nil { return nil }
	d := m.privacy.CheckAgentLaunch(privacy.LaunchTarget{
		Agent: req.ACPAgent, Provider: req.ModelProvider, Model: req.Model, // add BaseURL if the resolved provider has one (providershub ProviderView.BaseURL)
	})
	if !d.Allowed { return errors.New(d.Reason) }
	return nil
}
// in Spawn:
if err := m.checkPrivacy(req); err != nil { return SpawnResult{}, err }
```
Notes: provider ids are in `internal/provider/catalog.go` (`ollama`, `lmstudio`, `mlx` are local). Built-in CLI agents (`codex`, `claude`, `kimi`, `grok`, ...) with no local provider/loopback BaseURL are denied by design. Resolve the effective provider (agent defaults) before calling if `ModelProvider` is empty, otherwise the jaz agent with defaults will be denied as "uses a remote model by default".

## Hook 2: MCP connect (`backend/internal/mcp/mcp.go`, `Manager.connect`, ~line 553)

Put it after the `LocalServer` / `localServer` branches (in-process servers need no check) and before the stdio branch:

```go
if m.privacy != nil {
	d := m.privacy.CheckMCPConnect(privacy.MCPTarget{
		Name: server.Name, Transport: server.Transport, URL: server.URL, Command: server.Command,
	})
	if !d.Allowed { return nil, errors.New(d.Reason) }
	// d.Warning is set for stdio; surface it in server status or logs.
}
```
Transport values from mcpconfig: `streamable_http`, `sse`, `stdio`, `in_process`. Args, env and headers are never passed, so they cannot reach the log. Also consider the same check in `internal/mcp/authorize.go` (OAuth start) so a blocked server does not open a browser.

## User-facing text

`privacy.LimitationText`, also returned as `limitation` by GET /v1/di/privacy:

> Private Mode blocks remote models and remote MCP servers at launch and connect. It can't stop a local tool or CLI from making its own network calls.

## Behaviour summary

- Loopback = `localhost`, 127.0.0.0/8, `::1` (and `::ffff:127.x`), parsed literally, no DNS. Userinfo, look-alikes, `127.1`, decimal/hex IPs and zoned IPv6 are rejected.
- A local provider id (ollama/lmstudio/mlx) with a non-loopback BaseURL is denied.
- stdio MCP: allowed with `Warning`. Unknown MCP transport: denied.
- Audit entries: denies plus enable/disable changes; URLs have userinfo and query stripped; MCP commands log the base name only. Rotates to `.1` at 5 MB.
