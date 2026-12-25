# Track D handoff: work state in the model-switch handover

## What changed
- `backend/internal/acp/switch_workstate.go` (new): builds a bounded "Work state" section: git changes, last test run, project decisions. Everything goes through `internal/redact`; total capped at 8 KB.
- `backend/internal/acp/model_switch_context.go`: `modelSwitchContext` appends `m.switchWorkState(...)` after the conversation. Empty work state leaves the output byte-identical to before.
- `backend/internal/acp/manager.go`: ONE new field, `decisionLister DecisionLister` (guarded by `m.mu`).
- Tests: `backend/internal/acp/switch_workstate_test.go`.

## Wiring the integrator must do
Implement the adapter over memoryservice.DecisionStore and call it once at startup:

    type DecisionLister interface {
        ListForSession(ctx context.Context, sessionID string) ([]acp.HandoverDecision, error)
    }
    // acp.HandoverDecision{Title, Status, Rationale string}
    manager.SetDecisionLister(adapter)

Status values used: "approved" (listed first) and "proposed"; all others are skipped. Max 15 lines, 300 chars each. Nil lister, error or empty result omits the part silently. Without the call, the handover just has no decisions part.

## Behaviour notes
- Git: hardened `status --porcelain --no-renames` and `diff --stat HEAD` (fsmonitor, hooks, external diff, textconv, pager and prompts disabled; own process group, killed on timeout) in the session `RuntimeRef.Cwd`. No session cwd means no git part (no workspace fallback). Shared 3 s timeout (`gitTimeout`), 40 files, 4 KB. Not a repo, git missing or timeout omits the part. A repo with no commits still shows status.
- Last test run: scans `acp_tool` events from before the switch for the latest call whose command (RawInput `command`/`cmd`, or Title for kind=execute) matches go test, npm [run] test, bun test, pnpm test, yarn test, vitest, jest, playwright test, pytest or cargo test. Verdict from exit code (RawOutput `exit_code`/`exitCode`/`code`/`metadata.exit_code`), else status. Failure output is the last 30 lines / 2 KB.
- Nothing touched in migrations, memoryservice, registry, httpapi, cmd, CHANGELOG or version files.
- Test-command detection is anchored at command position (after `;`, `&&`, `||`, `|`, `(`), strips `env`/`VAR=x` prefixes, looks inside `bash|sh|zsh -c "..."`, and includes `make test`.
- A clean tree with no test run and no decisions adds no section. A cut at the 8 KB total cap appends `... (truncated)`.
