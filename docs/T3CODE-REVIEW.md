# T3 Code vs Design Insaeit Agent: full review, wish list and goals

## Context

You asked for a review, not a build: what T3 Code has that we don't, what is good and bad in each app, and a wish list so you can decide. **No app code was changed for this review.**

- **Compared:** T3 Code source from 27 Dec 2026 against our `main`, v0.1.24.
- **Method:** two passes over the code, plus all of T3's main feature docs checked against ours, about 150 features.
- **Limits:** neither app was run. Speed points come from design, not measurement. "Missing" means searched for and not found.
- **Plugins:** Graphify and Superpowers are not enabled in this session, so they were not used.

## The short answer

**Don't switch to T3 Code, and don't try to match it.** T3 Code is the better *coding cockpit*: more reliable, faster by design, better review tools, real phone apps. Ours is the better *all-round assistant*: it keeps working when a limit hits, runs local models, remembers, and has bots, voice and computer control.

Three things matter most:
1. **Reliability.** This is what you have actually been hitting.
2. **Honesty of our own controls.** Several switches do nothing (listed below).
3. **The review loop.** This is T3's best idea and our biggest gap in daily coding.

## 1. T3 Code: good and bad

**Good**
- Restarts its own backend, explains failures, protects data during upgrades.
- Built for speed: only the changing part of a reply is redrawn, long threads are virtualized, and size budgets are checked in CI.
- Comment on diff lines, watch a PR, and wake the agent when a check fails.
- Four permission levels; a child agent cannot exceed its parent.
- iPhone and Android apps, device pairing and revocation.
- 11 agent integrations, several accounts per provider. About 60 user guides.

**Bad**
- **No automatic switch when a limit hits.** It can wait and resume.
- **No local models for agents.** Their FAQ says so.
- No built-in memory, bots, boards or spend alerts found.
- Full access is the default there too.
- Usage telemetry is on by default (not prompts or files), kept about five years.
- Its remote service relies on their cloud: free for 3 machines, then paid.
- API secrets sit in plain files, protected only by file permissions.
- Workflows, guest links, thread groups and pop-out windows are Labs or beta.
- Far too large to maintain as a solo fork, and most outside feature contributions are closed.
- Outside reviews are mixed: praise for the workflow, complaints about bugs, diff readability and speed. Quality of these sources is low, and the speed complaint is one user's report.

## 2. Our app: good and bad

**Good (T3 has no equivalent, or a weaker one)**
- Automatic handoff to another agent at a limit, with checks against repeating risky actions
- Ollama, LM Studio and MLX as real agents (slow: one live turn took about 6 minutes)
- Memory, bots and group chats, swarms, boards, canvas
- Live voice and Mac computer control
- Triggers from Gmail, WhatsApp, Telegram and Slack
- Private Mode, rupee spend alerts, encrypted connection secrets
- Undoable rewind, model switch that reverts if it fails
- Click a page element to find its source line; password and Bitwarden import

**Bad: controls that don't do what they say (first five checked by hand)**

| Control | Reality |
|---|---|
| Task-Based Routing | Never applies; nothing sets the task type |
| Suggest Fallback | The suggestion is thrown away, so you never see it |
| Paid API opt-in | Limits automatic failover only; I found no check when you start a normal thread with a saved key |
| Settings: `jaz://assistant` | Packaged app registers `dicoding://`, so these Shortcuts links should fail |
| Permission mode | Tool requests are auto-approved whatever mode you pick |
| Preferred Provider Order | Behaves like Automatic Safe Fallback |
| Enable experimental features | No section is marked experimental, so nothing changes |
| 11 role presets | Display only |

**Bad: risks**
- **Security:** Codex always starts with full disk access and nothing asks first. A hostile repo, page or message could run commands as you.
- **Dependence on Jaz:** the Codex, Claude and Kimi adapters download from Jaz's releases. Google and Slack sign-in use Jaz's client IDs. If Jaz removes these, those parts can break.
- **Live quota needs CodexBar.** Without it, limits show Unknown.
- **Data:** no database backup before an upgrade.
- **CI:** only 4 frontend test files run on PRs, out of 199.
- **Phone:** manual setup, and the `mobile.sh` script our notes cite is missing.
- **Install:** unsigned, so users must run a Terminal command.

**Bad: clutter**
- MCP tools are managed in 4 places, providers in 3, usage and cost in 3. There are 19 settings pages and 10 Studio tabs.
- "Jaz" still appears in visible text. The app uses two names, and "Insaeit" and "Innsaeit" are both in use.
- Changelog stops at v0.1.19.

## 3. What T3 has that we don't

**Value** is for you: one owner running agents on a Mac. **Effort:** S = small, M = medium, L = large.

| Area | Feature | Ours today | Value | Effort |
|---|---|---|---|---|
| **Reliability** | Self-restarting backend with clear errors | Partial | High | M |
| | Database backup before upgrade | Missing | High | M |
| | Stop after repeated crashes | Missing | Med | S |
| | Diagnostics page, "Open logs" | Log file only | High | S–M |
| **Speed** | Redraw only the changing part of a reply | Missing | High | M |
| | Split app loading, size budget | Missing | Med | S |
| | Virtualized long threads | Partial | Med | L |
| **Review** | Comment on diff lines | Missing | High | M |
| | Watch PR and CI, wake the agent | Missing | High | M |
| | Review, comment on and merge PRs in app | List only | High | L |
| | AI commit and PR text | Uses thread title | Med | S |
| | Diff one turn or commit, search, split view | Missing | Med | S–M |
| **Projects** | Saved setup and dev commands | Missing | High | M |
| | List, open and stop dev servers | Partial | High | M |
| | Tools per project | Missing | High | M |
| | Same prompt to several models, compare | Missing | High | M |
| | Worktree cleanup rules | Partial | High | S–M |
| **Threads** | Snooze, auto-settle finished work | Marks only | High | M |
| | Resume when a limit resets | Hands off instead | High | S–M |
| | Side chat for every agent | Codex only | High | M |
| | Import old Claude and Codex chats | Missing | High | M |
| | Undo archive, multi-select, pop-out | Missing | Med | S–M |
| **Composer** | Prompt history, prompt stash | Missing | Med | S |
| | Zen view: hide tool noise | Partial | High | S |
| | Attach files when answering questions | Missing | Med | M |
| | Favourite models, `@model` mentions | Missing | Med | S |
| **Browser** | Phone and tablet sizes | Missing | High | S |
| | Force light or dark, record video | Missing | Med | S–M |
| | Separate login profiles, iOS simulator | Missing | Med | M–L |
| **Safety** | Working permission levels | Ignored | High | M |
| | Warn when a key is pasted in chat | Missing | High | S |
| | Private form for giving an agent a key | Partial | High | M |
| **Accounts** | Several Claude or Codex accounts | One each | High | M–L |
| | Kiro, Pi, fx, any custom agent | Missing | Low–Med | M |
| **Remote** | Phone pairing by QR | Manual | High | M |
| | Native phone apps, notifications | Web only | High | L |
| | Guest link where a client can reply | Read-only code | High | L |
| **Interface** | Custom shortcuts, hold ⌘Q to quit | Missing | Med | S–M |
| | Dictation dictionary for client names | Missing | Med | M |
| | Other languages, theme import | Missing | Low | M |
| **Automation** | Multi-step workflows with approvals | One prompt per run | Med | L |
| | One-off future task | Missing | Med | S |
| | Signed webhooks, GitHub triggers | Partial | Med | M |
| **Other** | GitLab, Jira, Linear, stacks, load balancing, yearly recap | Missing | Low | L |

**Already level:** queue and reorder, goals, worktrees, message search, delegation, shared tools, scheduled tasks, page annotation, terminal, usage history, restart recovery, onboarding.

## 4. Wish list, in my order

**A. Fix first: trust**
1. Self-restarting backend, clear errors, diagnostics page
2. Database backup before upgrades
3. Make the misleading controls work, or remove them
4. Opt-in Supervised mode *(you already chose this)*
5. Run all frontend tests on every PR
6. Keep our own copies of the Jaz adapters

**B. Quick wins, all small**

7. Phone and tablet preview sizes
8. Zen view
9. Prompt history and stash
10. Pasted-key warning
11. Resume at limit reset
12. AI commit and PR text
13. Hold ⌘Q to quit, undo archive

**C. Big daily gains**

14. Faster long replies
15. Diff line comments
16. PR and CI watching
17. Project setup commands and dev server list
18. Snooze and auto-settle
19. Same prompt to several models
20. Import old chats

**D. Bigger bets: choose one, not all**

21. **Client guest link.** A client views a preview and leaves comments. The best fit for an agency, and T3's version is still experimental.
22. **Phone access done properly.** QR pairing and notifications on the web app, before any native app.
23. **Several accounts per provider.** Check each provider's terms first.

**Skip:** extra Git hosts, Jira and Linear, workflow engine, load balancing, native Android, themes, yearly recap.

## 5. Goals

| Goal | How we know it is met |
|---|---|
| **Never stuck** | After a backend crash, the app recovers in under 10 seconds or says why |
| **Never lose work** | Every upgrade has a restorable backup |
| **Every switch is real** | No control in Settings or Studio is without effect |
| **Safe when you want it** | In Supervised mode, no command runs without your yes |
| **Fast on long work** | Long replies stay smooth; measured before and after |
| **Review without leaving** | Comment, fix, check and merge from one thread |
| **Simpler** | One page each for tools, providers and usage; Studio mostly gone |
| **We own it** | The core works even if Jaz disappears |

**Position to aim for:** *the agent app that doesn't stop when a limit hits, and that a client can look into.* T3 is not focused on either.

## 6. Decisions for you

1. **Order:** I recommend A, then B, then C. Two or three items per release.
2. **Which bet from D?** I recommend the client guest link, if clients would really use it.
3. **Simplify?** I recommend hiding pages, not deleting code, so Jaz updates still merge.
4. **Is this for you, or a public product?** If public, Apple signing and removing Jaz's sign-in IDs move to the top.

## Appendix: evidence

Ours is `main` at `04740b06` (v0.1.24). T3 Code is `pingdotgg/t3code` at `b042d63d`.

| Finding | Ours | T3 Code |
|---|---|---|
| Backend restart | `frontend/src/main/backend.ts` (exit handler records, does not restart); `frontend/src/renderer/src/lib/connection.ts` (`schedulePoll`) | `apps/desktop/src/backend/DesktopBackendManager.ts` |
| Error reason hidden | `useNewThreadControls.tsx` (hover title only), `SidebarSessions.tsx`, `BotsPanel.tsx` | `ProviderStatusBanner.tsx`, `DesktopStartupRecovery.ts` |
| No backup before migration | `backend/internal/storage/sqlite/migrations.go` | `docs/internals/07_server-updates.md` |
| Streaming re-parse | `MessageMarkdown.tsx`, `useStreamReveal.ts` | `packages/shared/src/markdownStreamBlocks.ts` |
| No route splitting | `frontend/vite.renderer.ts` | `apps/web/vite.config.ts` |
| Auto-approval | `backend/internal/acp/events.go` (`awaitPermission`), `codex_config.go`, `mode_policy.go` | `docs/user/permission-modes.md` |
| Task-Based Routing unused | `backend/internal/failover/service.go:497` | - |
| Suggestion discarded | `backend/internal/app/failover_hook.go:93` | - |
| Paid opt-in scope | `backend/internal/providershub/service.go:164` (`PaidAPIAllowed` has no callers) | - |
| `jaz://` links | `frontend/src/shared/assistant.ts:50-59`, `frontend/src/main/index.ts:81` | - |
| Jaz-hosted adapters | `backend/internal/acpadapter/acp-adapters.json` | - |
| Quota failover | `backend/internal/failover/`, `backend/internal/app/failover_hook.go` | `usageLimitRecovery.ts` (resume at reset) |
| Local models | `backend/internal/provider/catalog.go` | `docs/user/faq.md` (not supported) |
| Frontend tests on PRs | `.github/workflows/protocol.yml` | `.github/workflows/ci.yml` |
| Diff comments, PR watch | None found | `docs/user/diffs.md`, `PullRequestWatchReactor.ts` |
| Telemetry, secrets | - | `docs/user/telemetry.md`, `apps/server/src/auth/ServerSecretStore.ts` |

T3 Code's source is MIT licensed, but its name and logos are not. Credit any copied code in `THIRD_PARTY_NOTICES.md`.

Outside opinions came from web search summaries, not full articles: [Agent Native](https://www.agent-native.com/apps/reviews/t3/), [Leonard Martinis](https://leonardmartinis.com/blog/t3-code-review/), [Medium](https://medium.com/@springmusk/t3-code-vs-codex-is-the-free-gui-actually-better-352df1c23932), [daily.dev](https://daily.dev/posts/t3-code-another-agentic-gui-that-is-good-but-not-usable--jorrdkvkz).
