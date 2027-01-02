# Agent Handoff — Design Insaeit Agent

## 2026-12-29 — v0.1.25 built and checked

- DMG `frontend/dist/Design Insaeit Agent-0.1.25-arm64.dmg`, SHA-256 `c58547d37455b2d23cf207db533fc93de19a024299de0f36011ec192bbebe023`, ad-hoc signed. Launch and signature checks passed. Built with Bun 1.4.0 (CI uses 1.4.4).
- All 18 drills passed against the backend inside the packaged app.
- 2-hour soak of the same backend code: 1421/1421 turns, 120/120 routine runs, memory 68 to 70 MB, 142 forced restarts with nothing lost or repeated. The planned 24-hour run did not finish (the Mac restarted after about 13 hours).
- Left: the owner reviews and merges PR 2; publishing adapter copies needs their approval.

## 2026-12-28 — Reliability program, Wave 4: all lanes merged, final checks and packaging next

Work lands on `integration/reliability-abc` (draft PR 2 to `main`). Do not merge to `main` before Wave 4; only the owner merges. No upstream sync until it ships.

| Lane | Branch | State |
|---|---|---|
| Wave 0: CI, build, dev port, drills | `rel/0ab`, `rel/0c` | Merged. CI is green, macOS build included |
| 1A desktop shell | `rel/1a` | Merged |
| 1C failover and paid API | `rel/1c` | Merged |
| 1D interface recovery | `rel/1d` | Merged |
| 1B backend survival | `rel/1b` | Merged |
| 1E data safety | `rel/1e` | Merged |

- Wave 1 gate on 2026-12-28: full Go suite, frontend typecheck, lint and 1,180 tests pass; all 16 drills passed three times in a row.
- Wave 2 contracts are in (`d0f24344d`): `threads.supervised` (migration `0130`), `ToolKind`/`Detail` on permission requests, `appendToDraft`.
- Lane 2E merged: hold ⌘Q to quit, `dicoding://assistant` links (text in a link is sent only after a confirmation), adapter downloads from our copy, then Jaz's, then the previous install, always checksum-pinned. Tap and hold of ⌘Q work in the packaged app; menu Quit and Dock Quit have not been tried.
- Our adapter copies are not published. They need the owner's approval, a release tagged `adapters` that is not marked latest (the updater reads the latest release), and a licence check for Antigravity and Copilot. File names: `<adapter>-<version>-<platform>.<tar.gz|zip>`.
- Lane 2A merged: Supervised threads (new chat option, Claude Code only). Every command and file change waits for Allow; other agents are refused because none was shown to ask every time. A supervised thread cannot start routines, message bots or ordinary threads (`jaztools/supervised.go`), or write through `fs/write_text_file`. Tried with the real Claude adapter on 2026-12-28: the file did not exist before Allow, and a refused command did not run. The user's own Claude hooks still run without asking.
- Lane 2D merged: preview sizes, AI drafts of commit and pull request text (`internal/committext`). Drafts run with no tools (`UtilityPromptRequest.NoTools`), so only in Claude Code threads. Not seen in the running app.
- Lane 2C merged: drafts survive restarts, prompt history, stash (⌘⇧X), Zen view (Ctrl+Shift+O), warning before a key is sent. Only seen on a test page. The new-chat page wiring has no test of its own. Comments attached to a selection are still saved to disk with a key in them.
- Lane 2B merged: keys, order, paid billing and automatic switching are in Settings > Model Providers; plugins, MCP, skills and discover in Settings > Tools; "Show advanced pages" replaces the experimental switch; Done filter and archive Undo. The Kimi API has its own switch ID (`provider:kimi`), because it shared one with the Kimi agent. Archiving from the overview panel or a feed card has no Undo.
- Lane 2F merged: a chat stopped by a limit continues once after the reset (`server/limit_wait.go`, `failover/wait.go`). The continuation's turn ID starts with `limit-reset-`; such a turn never books another wait. Off switch: Settings > Model Providers. Notice and Cancel were seen on a scratch backend with a sample wait; it has never run against a real limit, only against the real messages (drill `limit-reset`). Any newer turn, model change or archive removes the wait. Routine, bot and child threads never wait. Cloud and iOS clients do not show the notice.
- Wave 2 gate on 2026-12-28: full Go suite, 1,246 frontend tests, typecheck and lint pass; all 16 drills passed three times. Race tests of `internal/server` and `internal/acp` need `-timeout 40m`: every test opens a database.
- Lane 3A merged: only the changing block of a streaming reply is drawn again (`components/session/markdownBlocks.ts`). Seen in a browser: a 6,200-line reply streamed with no task over 50 ms after page load, then about 0.9 s of work when it finished. Replies with reference links or footnotes still draw whole.
- Lane 3C merged: "Watch this pull request" in the overview (`internal/prwatch`). Off by default, one check a minute, at most three wakes per PR, waits for a commit's other jobs. Seen with a fake `gh`; it has never woken a real agent.
- Lane 3D merged: project commands in the overview (`internal/projectscripts`). A command runs only after its exact text is approved; repository commands with invisible characters or blank lines are hidden. Approval covers the text, not the files it calls, and an agent with shell access can read the app's key and approve for itself. Approve, run, open, output, fail and Stop were seen in a browser.
- Lane 3B merged: comments on diff lines, sent through `appendToDraft`. A very common line such as `}` can be matched to the wrong copy after an edit; the message always quotes the line.
- Wave 3 round 1 gate on 2026-12-28: 143 Go packages, 1,276 frontend tests, race tests and all 16 drills three times pass. `internal/server` passes under race with `-timeout 40m` (25 minutes); `internal/acp` under race has not finished yet.
- Lane 3G merged: Settings > Import chats (`internal/chatimport`). Originals are only read. Tool activity is left out. A continued chat starts a new native session with the last 24,000 characters. Claude chats with entrypoint `sdk-ts` are hidden, because this app makes those. Seen in a browser with made-up chats; continued with real Claude on 2026-12-28, never with real Codex, and a chat whose folder is gone will probably fail to continue.
- Lane 3E merged: snooze (`threads.snoozed_until_ms`, migration `0131`) and "Tuck away finished chats", both worked out in `sidebarSessionModel.ts`. Hide, Undo toast, Snoozed filter, restart and return on time were seen in a browser. The sidebar cannot tell that a read plan still waits for review. Cloud chats have no snooze: `cloudThreadToSession` drops the field.
- Lane 3F merged: Compare models (`internal/compare`, `/compare/$compareId`), 2 or 3 ordinary worktree threads, 5 GB kept free. Not offered with Supervised or Pure mode on, because other agents cannot honour them. Run with two real Claude models on 2026-12-28 (each changed only its own worktree); the page itself has not been seen running.
- Shutdown and the next start end what agents left running, dev servers they started included. Three starts in a row that die with the same turn open fail that turn. A starting agent has 60 s to answer and 2 minutes to open its session. Turn goroutines are deliberately not wrapped in `safego`: a panic there can leave a lock held, so the process restarts and resumes instead.
- Data: backups are in `<data root>/backups/db/<id>`; `latest.json` there names the one a failed update rolls back to. `jaz backup list` and `jaz backup restore <id>` run from the app's bundled backend with the app closed. `before-restore-*` folders are never pruned. A key file set through `JAZ_SECRET_KEY_FILE` outside the data folder is not backed up.
- Behaviour change to announce: API-key logins, paid providers, OpenAI live voice and Mistral speech stay blocked until Paid API billing is on in Settings > Model Providers. An OpenCode provider the app does not know counts as paid. OpenCode without a provider is an error and never falls back to OpenRouter.
- Wave 4 so far: visible name changed, `docs/DEFERRED.md` and `scripts/mobile.sh` added, whole-branch review done and its findings fixed. The upgrade was tested on a copy of real v0.1.24 data (migration 129 to 131, same counts and checksums, restore works).
- Lane 4A merged: Claude's settings files count as paid when they hold a key or `apiKeyHelper` (`acp/spend_claude.go`), and a network failure is retried on the same provider after 5 s, 30 s and 2 min (`failover/wait.go` `LimitWait.Retry`). `GET /waits/{session}` says `"reason":"network"` for these. A cloud profile with an API key counts as paid too.
- Known limits: managed (admin) Claude settings and a console key stored in `.claude.json` by `/login` are not checked for paid logins. The network retry runs only where limit waiting is allowed, and stops if the agent itself cannot start offline; it was tried on 2026-12-28 with real Claude Code and the network cut mid-reply: the retry was booked and the reply finished once the network was back.
- Packaged app window check on 2026-12-28, with a redirected home (`HOME`, `CFFIXED_USER_HOME`, `DICODING_HOME`), `--use-mock-keychain` and a fake agent: first-time setup, chat, backend killed mid-turn (new one in 0.8 s, turn resumed, draft kept), giving up after repeated kills, Retry, port taken by another program, every settings page, preview sizes, tap and hold ⌘Q, dark mode. It found three faults, all fixed: setup and agent settings could not be saved while the OpenRouter catalogue was unreachable (`settings/agents.go` now accepts an effort it cannot check, launch still checks it), the banner quoted unrelated log lines after a kill, and errors carried Electron's wrapper text (stripped once in `preload/index.ts`).
- Until 2026-12-28 neither the limit continuation nor the network retry ever fired for an ordinary chat: a turn the person starts has `Output{User: true}`, and `unattended` in `server/limit_wait.go` took any output for a routine or bot turn. The tests started turns without an output. Start test turns with the output real ones have. The drills `network-retry` and `limit-reset` (about 75 s) cover both on the real backend.
- Claude Code does not get `HTTP_PROXY`/`HTTPS_PROXY` from the backend (`acp/process.go`), unlike the other agents, so Claude ignores a proxy set only for the app.
- Restart tests in `internal/acp` that close a thread while its agent starts must reopen the store: opening it is what marks running threads interrupted.
- Tests use a temporary `DICODING_HOME` (`frontend/bunfig.toml` preload). Never run them against the installed app's data.
- v0.1.24 performs the first update to this work with its old 5-second kill: quit the app and install that DMG by hand once.

## 2026-12-23 — v0.1.16 Codex/Ollama switch fixes

- Live QA on installed v0.1.15 found: preflight demanded an OpenAI API key from Codex (ChatGPT sign-in), blocking every Codex switch; preflight route missing from `knownSessionAction` (404, picker treated as ready); inherited Codex `xhigh` effort blocked switching to Ollama. All fixed with tests. Ollama duplicate ids collapsed.
- v0.1.15 ad-hoc build was unlaunchable (hardened runtime without Team ID rejects Electron Framework). Build script now uses `build/entitlements.adhoc.mac.plist` (disable-library-validation) for ad-hoc builds and runs a launch check.
- Live on v0.1.15: Codex+Ollama turn completed (about 6 min, qwen3.5:9b is slow under Codex's prompt); Ollama-stopped switch refused with fix text; idle switch immediate.
- Packaged v0.1.16, launch check passed, deep/strict signature verified on app and mounted DMG (SHA-256 `17d8fe339f42a52728358b95925515fb24eea735de75f3a92f7f64c3bc56c14e`).

## 2026-12-23 — v0.1.15 model switching rebuilt

- Pending model selection moved to `threads.pending_agent` (migration 0127) and committed only at next-turn admission (`claimNextTurn` → `CommitPendingThreadModel`); turn finish no longer applies it, fixing interrupted turns wedging as running. Handover now built from events (assistant text + tool results, cut at the switch). Launch failure after a switch reverts once with a notice; unapplicable pending picks are dropped with a notice; live same-agent rejection restarts with context.
- Catalog: OpenRouter lazy load with 30 s failure cache; Ollama/LM Studio/MLX probe with last-good cache; `POST /v1/sessions/:id/agent/model/preflight`, also enforced by the switch endpoint. Full-screen picker with preflight, pending badge and revert notice.
- Passed: full `go test ./...` except baseline TestProcessEnvUsesHostHomeForClaude, TestProbeReadinessRequiresClaudeExecutable, TestApprovedPlanClearsTurnPlanIntent, TestDICodingRoutesEndToEnd; `go vet ./...`; frontend typecheck and 172 session tests.
- Packaged v0.1.15, re-signed ad hoc with entitlements, rebuilt DMG (SHA-256 `cc358a76fd0d0039e17e0bc0916cd61497badd3859f5d2c2ec43f4d737aca539`); deep/strict signature verified on app and mounted DMG.

## 2026-12-23 — v0.1.14 non-provider model-switch fix candidate

- Root cause of `unknown model provider "claude"` in `v0.1.13`: `ResolveNextThreadModel` stores the agent's own name (`"claude"`) in `selection.ModelProvider` for agents without a separate provider (`!cfg.UsesProvider()`). `SetThreadModel` then forwarded `selection.ModelProvider` directly into `SpawnRequest.ModelProvider`, causing `spawnConfig` / `ValidateReasoningEffort` to look up `"claude"` in `modelcatalog.ProviderModels`.
- Backend fixes: normalize agent-own-name providers via `requestedModelProvider` in `SetThreadModel`, `SetIdleThreadModel`, `ResolveNextThreadModel`, `switchAgentWithContext`, and `spawnConfig`; reject external providers on non-provider agents; route launch-configured non-native providers through `switchAgentWithContext` on model changes; match context-tagged live model options (`opus[1m]` vs `opus`) in `setConfigCategory`.
- Frontend fixes (`ThreadModelPicker.tsx`, `threadModelSelection.ts`): normalize agent-own-name providers in baseline comparison and `applied` detection, reset `change.error` on selection edits, and show a disabled `(current)` option when a thread's model is outside the catalog.
- Verification: `TestSpawnConfigNormalizesAgentOwnNameProviderAndRejectsExternalProvider`, `TestSetModelAppliesBeforeAndAfterTheAgentStarts`, `TestSetModelMatchesContextTaggedLiveModelOption`, `TestSwitchAgentStartsAFreshNativeSessionThatSurvivesARestart`, `TestRunningModelSelectionValidatesBeforeReplacingPending`, `TestIdleAndRunningSwitchToNonProviderAgentWithCatalog`, `TestPendingThreadModelSurvivesRestartAndPrecedesQueuedInput`, `internal/acp` `TestModel` (`-race`), full `internal/modelcatalog`, `internal/server`, `internal/provider`, `internal/httpapi/modelcapabilities`, `internal/swarm`, `internal/sessionview`, `internal/storage/json`, `go vet ./...`, frontend `typecheck`, targeted ESLint, and `threadModelSelection.test.mjs` all passed.
- Packaging: `frontend/dist/Design Insaeit Agent-0.1.14-arm64.dmg` (SHA-256 `8f10f2df1025f367f93fad4fb1429ef41fdd989448813860689d7e8e5158dc7d`); deep/strict `codesign --verify` passed on both `frontend/dist/mac-arm64/Design Insaeit Agent.app` and the mounted DMG app. Installed `/Applications/Design Insaeit Agent.app` remains v0.1.13 until the user installs/relaunches v0.1.14.

## 2026-12-23 — v0.1.13 installed and live verified

- User explicitly approved backup, installation, relaunch and running/stopped switching checks. Installed `/Applications/Design Insaeit Agent.app` is v0.1.13; deep/strict signature verification passed and the relaunched backend returned `/health` 200.
- Original v0.1.12 app preserved at `/Users/vineethnair/.dicoding/backups/apps/install-v0.1.13-20261223-085450/Design Insaeit Agent-v0.1.12.app`. App settings/data were not replaced.
- Live Codex account test in thread `20261223T032546-d15d03f0`: `gpt-6-astra` kept running while `gpt-6.3-astra` was accepted as pending; stopping committed the pending target; changing back while idle applied immediately. The next live reply recovered the original marker. An additional turn on `gpt-6.3-astra` also answered with the retained marker.
- Result/checkpoint: `/Users/vineethnair/.dicoding/backups/apps/install-v0.1.13-20261223-085450/result.json`, phase `verification_complete`, verified `true`. The initial verifier falsely checked only message records; assistant replies are streamed events. Existing evidence was inspected before the final alternate-model check; no ambiguous request was replayed.
- Test thread remains available for review. Other providers were not exercised in this installation check. GitHub push/release and merge remain unapproved.

## 2026-12-22 — Queued model switching, v0.1.13

- Worktree `/Users/vineethnair/Vibe Code/di-coding-agent-model-switch`, branch `feat/queued-model-switch`. Includes the plan-approval branch plus provider-switch commit `c1968edb9` (cherry-picked as `124d4c240`). The original checkout's unfinished Done/Not done edits remain untouched.
- `ThreadModelPicker.tsx` uses a large modal, separates active/pending selections, keeps errors visible, prevents duplicate/no-op confirmation and captures the originating thread for saves. `Modal.tsx` blocks dismissal during saving and contains keyboard focus through content changes. `SessionTitlebar.tsx` keys picker state by thread.
- The model endpoint takes admission/session locks, validates through ACP and returns public `next_model` state. Running selections reuse `Turn.NextAgent`; SQLite commits them with turn completion, preserves them when the same turn resumes, and retains the killed-worker guard. New inputs wait instead of entering the old model. Latest valid selection wins; a rejected selection preserves the earlier one.
- User model changes mark their agent-switch event with ACP origin `user_model_change`. Only those fresh native sessions receive the redacted recent transcript/tool context in their first prompt. Ordinary provider failover is unchanged. This context is bounded to 20 messages/24,000 text characters; no extra handover response is started.
- Checks passed: focused storage/server/ACP regression tests with race detection; swarm model regression; Go vet; frontend typecheck and targeted ESLint; desktop/web builds. Real backend started under a scratch `DICODING_HOME`, returned `/health` 200 and was stopped. Existing baseline suite failures from the earlier milestone remain outside this change; the full suites were not rerun here.
- Browser fixture using the actual picker/modal verified disabled no-op confirmation, pending save, error retention/retry, pending/active success, focus containment, 672px dialog width and no horizontal overflow at an 800px viewport. It used simulated backend responses and did not change live threads. Screenshot capture timed out; authenticated provider switching and installed UI still need checking.
- v0.1.12 was an intermediate candidate; v0.1.13 includes final review fixes. The v0.1.13 candidate was ad-hoc re-signed with identifiers/entitlements preserved and the DMG regenerated. DMG checksum and deep/strict signature of the app mounted from that DMG both passed. Installer: `frontend/dist/Design Insaeit Agent-0.1.13-arm64.dmg`.
- Installed app was observed at v0.1.12 during this turn. Installation/restart, GitHub push/release and merge are not authorized by the prior approvals. Abruptly interrupted turns must be resumed or stopped before replacing their model; existing pending selections survive that recovery.

## 2026-12-22 — Plan approval repair candidate

- Worktree: `/Users/vineethnair/Vibe Code/di-coding-agent-plan-approval`, branch `fix/plan-approval-review`, based on `14233b0c6`.
- Fixed missing session ID in Antigravity proposal events (delivery and persistence), included full plan documents, retained approval UI for mode switches without inline raw-input plan text, and removed the native blanket permission-bypass flag.
- Regression coverage exercises real ACP permission handling and turn completion, event delivery, persisted plan text, stale-artifact exclusion, and explicit denial.
- Native Antigravity 1.5.14 accepted initialize, session creation, and Plan mode without the bypass flag. No AI prompt was sent.
- v0.1.11 candidate is separate from ongoing edits in `di-coding-agent`; do not overwrite or bundle those edits accidentally.
- Verification: focused ACP regressions passed normally and with `-race`; `go vet ./internal/acp` passed. Desktop/web builds completed. The initial local signature was invalid; re-signed the candidate ad hoc with preserved identifiers/entitlements and regenerated the DMG. DMG checksum and deep/strict signature of the app mounted from that DMG both passed. The reusable build script's signing path still needs separate investigation.
- Full server suite passed. Full ACP suite failed in `TestProcessEnvUsesHostHomeForClaude`, `TestProbeReadinessRequiresClaudeExecutable`, and `TestApprovedPlanClearsTurnPlanIntent/plan`. The first two were already recorded as baseline failures; the third was reproduced against the original checkout with no ACP diff. It conflicts with the newer explicit-denial-clears-intent tests and was left outside this repair.
- Source/build commit: `3ac4b6db4`; installer: `frontend/dist/Design Insaeit Agent-0.1.11-arm64.dmg`. Dependencies were reused through a temporary node_modules symlink, removed after packaging.
- Installation, restart, GitHub push/release and live authenticated plan execution remain pending. Earlier approvals were explicitly invalidated.

This implementation milestone is **complete and packaged**.

1. **Repository & Remotes**:
   - Local repo: `di-coding-agent (repo root)` (branch `main`, commits kept local; not pushed to `origin`).
   - `upstream`: `https://github.com/gluonfield/jaz.git` (`v0.0.323` / `bc26db013`).
2. **Packaged Artifacts**:
   - Mac app bundle: `frontend/dist/mac-arm64/Design Insaeit Agent.app` (`v0.1.2`, `com.designinsaeit.dicoding`, ad-hoc local signed).
   - Installer DMG: `frontend/dist/Design Insaeit Agent-0.1.2-arm64.dmg`.
   - Mobile web bundle: `frontend/dist-web/`.
3. **Isolation Verified**:
   - Existing `/Applications/Jaz.app` and `~/Library/Application Support/Jaz` remain completely untouched.
   - Design Insaeit Agent runs on `127.0.0.1:5399` (`DICODING_ADDR`), `~/.dicoding` (`DICODING_HOME`), and `~/Library/Application Support/Design Insaeit Agent`.
4. **How to Continue / Extend**:
   - Run `./scripts/dev.sh` for hot development or `./scripts/build-macos.sh` to rebuild `Design Insaeit Agent.app` & `.dmg`.
   - Run `./scripts/upstream-sync.sh upstream/main` to review future upstream `gluonfield/jaz` updates.

## 2026-12-16 — iPhone PWA over Tailscale
- `frontend/vite.web.config.ts` proxy now targets 127.0.0.1:5399 (was 5299).
- `scripts/mobile.sh`: builds `dist-web`, runs `vite preview` on 127.0.0.1:4173, exposes via `tailscale serve` HTTPS. Verified page + proxied `/health` 200 locally. Live at the tailnet HTTPS URL; `preview.allowedHosts` permits `.ts.net` (Vite otherwise 403s).

## 2026-12-16 — Local GitHub repos, live model switching, Finder picker
- Repos list/clone needs `gh auth login`; nothing else. Routes in `backend/internal/httpapi/github`.
- Model/agent switch: `backend/internal/server/agent_model.go`; auto-failover hook `backend/internal/app/failover_hook.go`. Paid APIs still never auto-selected.
- Not click-tested in UI yet: header model picker cross-agent switch, Finder picker, repo clone.

## 2026-12-19 — "Reconnecting to backend…" never recovered
- Cause: if the local backend process died mid-session (crash, killed port holder), nothing restarted it; the renderer poll showed "Reconnecting…" / "Couldn't load agents" forever.
- Fix: `frontend/src/renderer/src/lib/connection.ts` `schedulePoll` calls `startLocalBackend()` after the second consecutive missed poll on the local URL (idempotent: adopts a healthy backend, else respawns; `auth.json` key is stable so the token stays valid). Test in `connection.test.mjs`.
- Root cause of the original death is unknown; `main.log` in the app's logs dir has `local backend child exit ... detail=` lines.
