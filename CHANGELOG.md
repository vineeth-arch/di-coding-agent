# Changelog

All notable changes to **Design Insaeit Agent** are documented in this file.

## 0.1.25 — 2026-12-29

Before installing: v0.1.24 still stops the app after 5 seconds during an update. Quit the app fully and install this DMG by hand, this one time.

### Recovers by itself

- The app restarts its backend after a crash or a freeze, and shows the real reason with Retry and Open logs if it cannot. Your page and typed text stay visible.
- Unsent messages survive a reload and are never sent twice.
- A chat could never start again if its old agent reported a subagent just after a model switch. It now continues, and its waiting messages are sent.
- A turn that crashes the backend on every start stops after three tries.
- Updates wait for the backend to close. The databases are backed up and checked before an upgrade, and a failed update brings back the old app with its matching data. `jaz backup list` and `jaz backup restore <id>` do the same by hand.
- A chat stopped by a usage limit continues once after the limit resets.
- A chat stopped by a network failure, or by a connection lost in the middle of a reply, tries again after 5 seconds, 30 seconds and 2 minutes on the same provider, then says it is offline.
- A question an agent asks just as its turn ends no longer disappears.
- First-time setup and agent settings can be saved while OpenRouter or the internet is unreachable.
- Error messages show the cause only, without unrelated log lines or Electron's own wrapper text.

### Never spends without permission

- **Behaviour change:** API-key logins, paid providers, OpenAI live voice and Mistral speech stay blocked until Paid API billing is on in Settings > Model Providers. This includes a key or helper in Claude Code's own settings and an API key in a cloud workspace profile.
- Automatic switching never falls back to a paid provider, never switches because of a network failure, and never overrides a newer message.

### New

- Supervised chats (Claude Code only): every command and file change waits for Allow.
- Compare models: send one message to 2 or 3 models side by side, each in its own worktree.
- Import old Claude Code and Codex chats from Settings > Import chats.
- Snooze threads from the sidebar, and optionally tuck finished chats into a collapsed group.
- Watch this pull request: a thread can be woken, at most three times per PR, when checks fail, the branch conflicts or a reviewer comments.
- Run a project's setup and dev commands from the thread overview, after approving their exact text.
- Comment on lines in the code changes panel and add the comments to your message.
- Composer: drafts survive restarts, Up/Down prompt history, stash (Cmd+Shift+X), Zen view (Ctrl+Shift+O), and a warning before sending a key.
- Phone and tablet preview sizes, and AI drafts of commit and pull request text in Claude Code threads.
- Hold Cmd+Q to quit. `dicoding://assistant` links open the assistant.
- `scripts/mobile.sh` opens the app on your phone over Tailscale.

### Simpler and faster

- One place each for providers, tools and usage in Settings. "Show advanced pages" brings back the rest. The sidebar has a Done filter, and archiving can be undone.
- Very long replies stay smooth while they stream.
- The app calls itself Design Insaeit Agent everywhere.

## v0.1.19 (2026-12-24)

- The model picker no longer lists Ollama's internal runner entry (`llamacpp:<digest>`) as a model.

## v0.1.18 (2026-12-24)

- Codex on a local provider now attaches only the Jaz tools MCP server, not the `jaz_mcp` proxy, which lists every connected server's tools (386 on this Mac). In the app, v0.1.17's apps/memories change alone left the local prompt at 112k tokens; the 113k→40k figure in the v0.1.17 notes was measured with `codex exec`, outside the app.

## v0.1.17 (2026-12-24)

- Codex "Warning: …" lines (marketplace, model metadata, and other agent notices) no longer appear as part of the assistant's reply. They're stored as a separate `agent_notice` event, shown as a muted warning row, and left out of replies, bot messages and model-switch handovers.
- Codex on a local provider (Ollama, LM Studio, MLX) now launches without ChatGPT apps and memories. Those had added about 230k tokens of connector tool schemas to every request: Ollama silently cut the prompt to its last 16k tokens, dropping Codex's instructions, and took minutes to read it. Measured on this Mac, the prompt fell from 113k to 40k tokens.
- Regression test: a turn's full answer is stored before the turn is recorded as finished. The earlier "idle before the reply is saved" report was a QA-script bug: it read one stored chunk of a multi-row reply.

## v0.1.16 (2026-12-23)

- Fix every Codex model switch being refused with "OpenAI has no API key": the switch preflight now knows Codex signs in to OpenAI with your ChatGPT account.
- Fix the switch preflight route returning 404, which made the picker's readiness check silently pass.
- Fix switching Codex to a local model (Ollama) failing with "reasoning effort xhigh is not supported": an effort inherited from the agent's defaults now falls back to the target model's own default; an effort you choose is still checked.
- Ollama models listed twice by Ollama now appear once in the picker.
- Fix v0.1.15 failing to launch on ad-hoc signed builds: local builds get `disable-library-validation`, and the build script now starts the packaged app once before declaring success.

## v0.1.15 (2026-12-23)

- Change model at any time: while a reply runs, after stopping, after an interrupted turn, or idle. Idle picks apply at once; any other pick is saved as pending and applied at exactly one point, when your next message (or queued input) starts a turn. Picking the current model cancels a pending change.
- Fix a thread getting stuck "running" forever when a queued model change met a turn that finished as interrupted (the change used to apply inside turn completion and roll it back).
- The new model now receives the previous assistant replies and tool results, not just your messages, and no longer sees your newest prompt twice (handover is built from the thread's events up to the switch).
- If the new model can't start on its first turn, the thread reverts to the previous model, retries your message, and shows "Couldn't start X: reason. Continued on Y." A pending pick that can no longer apply is dropped with the same notice instead of blocking the queue. A same-agent change that the running agent refuses live restarts the agent on the new model with context kept.
- Preflight before every switch: agent, credentials, catalog and local server are checked, with fix text such as "Start Ollama (open the app or run `ollama serve`)" or "Run `ollama pull <model>`". The server enforces it too.
- Local providers (Ollama, LM Studio, MLX): 1.5 s health probe, last known model list kept when the server is briefly down, and online/offline status in the picker. Includes the Ollama launch metadata fix from v0.1.12.
- Fix "model provider catalog has not loaded for openrouter": the catalog loads on demand instead of only at startup, with a 30 s failure cache.
- Full-screen model switch dialog: live readiness check, blocking "Switching…" state, Applied/Queued result, and a "Next: <model>" titlebar badge with one-click cancel.
- Database migration `0127_pending_agent` adds `threads.pending_agent` and moves any existing queued selection into it.

## v0.1.14 (2026-12-23)

- Fix `"unknown model provider \"claude\""` (and other agents without a separate model provider such as Grok) when confirming model or agent switches in `ThreadModelPicker` / `SetThreadModel`: normalize agent-own-name providers via `requestedModelProvider` in `SetThreadModel`, `SetIdleThreadModel`, `ResolveNextThreadModel`, `switchAgentWithContext`, and `spawnConfig`.
- Reject unsupported external model providers when an agent does not use `agent_defaults` provider mode, and route launch-configured non-native providers (such as Codex on OpenRouter) through context-preserving restart when changing models.
- Match context-tagged live model options (e.g. `opus[1m]` vs `opus`) in `setConfigCategory` for live same-agent switches.
- Fix `ThreadModelPicker` comparing an agent's own stored provider name against an empty UI provider selection (preventing spurious no-op change detection on Claude threads), clear stale errors when editing the selection, and display an explicit `(current)` fallback option when a thread's model is outside the catalog.

## v0.1.13 (2026-12-22)

- Replace inline model confirmation with a large blocking dialog showing agent, provider, model and reasoning effort. Saving disables dismissal; errors stay visible for retry; unchanged selections cannot be submitted.
- Accept model changes during a response. The current turn finishes on its original model; the latest validated selection is saved durably and applied atomically before subsequent queued inputs run.
- Preserve pending selections across restart and resume. Inputs submitted after confirmation wait instead of steering the previous model. The titlebar distinguishes the active model from the next model.
- Transfer redacted recent conversation and tool results to the first prompt of a new native session after a user model change, without starting an extra response. The transfer is bounded to 20 messages and 24,000 text characters; the full transcript remains available in the thread.
- Keep save results tied to the originating thread and retain keyboard focus when confirmation changes state.
- Includes the earlier plan-approval repair. No database migration or new dependency is required.

## v0.1.12 (2026-12-22)

- Intermediate model-switch candidate. Superseded by v0.1.13 after the final navigation/save-state review. Patch increments were retained for build tracking.

## v0.1.11 (2026-12-22)

- Route Antigravity plan proposals to their thread and persist them for reload; proposals previously omitted the session ID and were never delivered.
- Display the full proposed plan document, falling back to its summary when the document is unavailable.
- Preserve approval controls for mode-switch requests that carry plan text as tool content or only a title.
- Remove Antigravity's blanket permission-bypass launch flag. Ordinary ACP tool permissions retain the existing automatic handling; mode switches require a user decision.
- Built as an isolated plan-approval candidate; excludes unfinished Done/Not done and model-picker changes from the other checkout.

## v0.1.10 (2026-12-22)

### Features
- **Arc, Ardia & Bitwarden Browser Import**: Added profile, cookie, and password import support for Arc (`Arc/User Data`) and Ardia (`com.ardia.browser/Chromium`) on macOS, plus Bitwarden vault login import via Bitwarden CLI (`bw`) or `.json`/`.csv` vault exports.
- **Sidebar Status & AI Badges**: Updated `SessionRow` to display both the AI runtime icon and the user status mark badge side-by-side instead of hiding the AI icon when a status mark is set.
- **Antigravity `/plan` Approval Card**: Automatically surfaces the `PlanDecisionCard` (`Approve`, `Request changes`, `Deny`) when an Antigravity turn produces a plan artifact with `requestFeedback: true`.

### Fixes
- **Plugin Updates (`base44`, `claude-mem`)**:
  - Use `--depth 1` shallow clones when no specific Git ref is requested, extend the clone/install timeout to 5 minutes, and report distinct timeout errors instead of misleading Git credential errors.
  - Materialize intra-repo symlinks in `readRepoPackage` so marketplace plugins with symlinked sub-directories (such as `base44/skills`) install and update cleanly.
- **Plan Document Viewer & Reveal**: Resolve stale `~/.dicoding/acp/antigravity-mcp-*/antigravity-cli/brain/...` paths and `~/.gemini/antigravity-cli/brain/...` in both `openSessionFileRead` and `fileActions.ts`, fixing `"Couldn't open this document"` and `"The file could not be located on this machine"`.
- **Browser Profile Discovery (macOS TCC)**: Skip `EPERM`/`EACCES` on individual browser directories (e.g. Chrome) so other browsers remain discoverable, and surface a clear System Settings → Privacy & Security permission hint when no profiles are readable.
- **Agent Settings (OpenRouter)**: Warm the OpenRouter model catalog on demand when saving agent or onboarding settings if startup warming had not completed.
- **Session Recovery**: Extend restart recovery retry delays (`5s`, `15s`) so Antigravity keyring authentication has time to settle after app restarts.

## v0.1.9 (2026-12-22)
- Plan decision UX, robust updater, file-actions fix, DeepSeek & Kimi providers, registry consolidation, symlink handling in skills, and app version display.
