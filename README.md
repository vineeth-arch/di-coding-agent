<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/readme/hero-dark.svg">
  <img src="docs/readme/hero-light.svg" alt="Design Insaeit Agent. Every agent you pay for. One thread. Built by Design Innsaeit." width="100%">
</picture>

<br>
<br>

[![Release](https://img.shields.io/github/v/release/vineeth-arch/di-coding-agent?style=for-the-badge&color=29009d&label=release)](https://github.com/vineeth-arch/di-coding-agent/releases/latest)
[![macOS](https://img.shields.io/badge/macOS_13+-Apple_Silicon-29009d?style=for-the-badge&logo=apple&logoColor=white)](#install)
[![License](https://img.shields.io/badge/license-MIT-ff006c?style=for-the-badge)](LICENSE)

<h3>
  <a href="https://github.com/vineeth-arch/di-coding-agent/releases/latest">Download for Mac</a>
  &nbsp;·&nbsp;
  <a href="#what-it-does">What it does</a>
  &nbsp;·&nbsp;
  <a href="#how-it-works">How it works</a>
  &nbsp;·&nbsp;
  <a href="#build-from-source">Build</a>
</h3>

</div>

<br>

You pay for Claude. You pay for ChatGPT. Maybe Gemini too. Each one ships its own coding agent, its own terminal, its own memory, and its own usage limit that runs out mid-task.

**Design Insaeit Agent runs all of them in one Mac app.** They share the same threads, the same skills and the same project context. When one hits its limit, the work moves to the next with the plan, the diff and the conversation intact. Everything stays on your machine.

```bash
# After installing the DMG from Releases, clear macOS quarantine once (the app is not notarized yet)
xattr -dr com.apple.quarantine "/Applications/Design Insaeit Agent.app"
```

<br>

## What it does

### Run every agent you already pay for
Claude Code, OpenAI Codex, Google Antigravity, xAI Grok, and local models through Ollama, LM Studio, MLX or OpenCode. Each signs in with its own subscription. Paid API calls stay off until you switch them on.

### See the limit before it hits
Live quota for every provider, with reset countdowns and alerts at 25%, 15% and 10%, read from [CodexBar](https://github.com/steipete/CodexBar). When a number isn't known, it says `Unknown`. It never guesses.

### Keep working when it does
A safe handoff moves the transcript, plan and diff to the next agent. Duplicate actions are blocked, loops are guarded, and the thread carries on where it stopped.

### Know what is happening in every chat
- **In this chat:** a resizable panel with to-do progress, connectors, auto-loaded context files, files read, skills, and a live card for each subagent showing its current step.
- **Environment:** working folders, git branch, instruction and memory files, connectors that need re-auth, outputs, and the `+added −deleted` change count, one click away.

### Bring your setup with you
Skills and MCP servers from `~/.claude`, `~/.codex`, `~/.gemini`, `~/.agents` and OpenCode land in one registry without touching the originals. Every import is snapshotted and reversible.

### Take it anywhere
Check on a long task from your phone over your own Tailscale network. The app updates itself from this repository's releases, and upstream builds can never overwrite it.

Built on [Jaz](https://github.com/gluonfield/jaz), so it also brings isolated git worktrees for parallel agents, swarms, canvas pages, boards, long-term memory, chat bots, voice and native computer use.

<br>

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/readme/architecture-dark.svg">
  <img src="docs/readme/architecture-light.svg" alt="Architecture. The desktop app and a phone browser talk to one local Go backend, which drives each agent's own CLI and keeps threads and quota on disk." width="100%">
</picture>

One Go backend listens on `127.0.0.1:5399` and talks to each agent's own CLI over the [Agent Client Protocol](https://agentclientprotocol.com), so every vendor keeps its native sign-in. Threads live in `~/.dicoding`, secrets live in the macOS Keychain, and nothing listens on a public interface unless you expose it.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/readme/failover-dark.svg">
  <img src="docs/readme/failover-light.svg" alt="Failover. Quota is watched; when the limit is hit, a safe handoff passes the transcript, plan and diff to Codex, which continues the same thread." width="100%">
</picture>

<br>

## Separate terminals, or one app

| | Agent CLIs side by side | Design Insaeit Agent |
|---|---|---|
| Switching providers | Copy context by hand | Same thread, automatic handoff |
| Usage limits | Discovered when a task fails | Live quota with early alerts |
| Skills and MCP servers | Set up once per tool | One registry for every agent |
| Parallel work | Juggled terminals and branches | Isolated worktrees, live subagent cards |
| Your data | Spread across vendors | On your Mac, in `~/.dicoding` |

<br>

## Install

**You need** macOS 13 or later on Apple Silicon, and at least one agent CLI you are signed in to, such as [Claude Code](https://docs.anthropic.com/en/docs/claude-code) or [Codex](https://github.com/openai/codex). [CodexBar](https://github.com/steipete/CodexBar) is optional and powers live quota.

1. Download the latest `.dmg` from **[Releases](https://github.com/vineeth-arch/di-coding-agent/releases/latest)** and drag the app into Applications.
2. Run the `xattr` command above once, or right-click the app in Finder and choose **Open**. The app is signed ad hoc, not with an Apple Developer ID, so macOS asks the first time.
3. Open it and pick an agent. New versions install themselves from here on.

<br>

## Build from source

```bash
git clone https://github.com/vineeth-arch/di-coding-agent.git
cd di-coding-agent
./scripts/bootstrap.sh      # Go, Bun and native dependencies
./scripts/dev.sh            # run in development mode
./scripts/build-macos.sh    # build frontend/dist/Design Insaeit Agent-<version>-arm64.dmg
```

| Path | What lives there |
|---|---|
| `backend/` | Go server: agents over ACP, quota, failover, registry, Dev Studio |
| `frontend/` | Electron and React 19 desktop app, plus the mobile web build |
| `protocol/` | Shared wire types; regenerate with `go run ./cmd/protocolgen` |
| `~/.dicoding` | Your threads, settings and registry (override with `DICODING_HOME`) |

Run the tests with `cd backend && go test ./...` and `cd frontend && bun run typecheck && bun test`.

<details>
<summary><b>Configuration and troubleshooting</b></summary>

<br>

- **Port `5399` already in use:** set `DICODING_ADDR=127.0.0.1:5499` before launching.
- **Quota shows `Unknown`:** install CodexBar and sign in for that provider (`codexbar usage --format json --provider <name>`).
- **Back up everything:** archive `~/.dicoding/` and `~/Library/Application Support/Design Insaeit Agent/`.
- **Undo a skills import:** Settings → Tools → Skills registry → Rollback, or `POST /v1/di/registry/backups/{id}/rollback`.
- **Phone access:** build the web client with `bun run build:web` and serve it only over a trusted VPN such as Tailscale, never the open internet.
- **Pull in upstream Jaz changes:** `./scripts/upstream-sync.sh upstream/main` for a dry run, then `--apply` to merge on a candidate branch with tests.

</details>

<br>

## Contributing

Issues and pull requests are welcome. Start with [`ARCHITECTURE.md`](ARCHITECTURE.md) for how the pieces fit and [`SECURITY.md`](SECURITY.md) for the lines agents must never cross. If it saves you one copy-paste between agents, starring the repo helps the next developer find it.

<br>

---

<br>

<div align="center">

<a href="https://designinnsaeit.com">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/readme/design-innsaeit-logo-dark.svg">
    <img src="docs/readme/design-innsaeit-logo-light.svg" alt="Design Innsaeit. Find your niche." width="360">
  </picture>
</a>

**Made by [Design Innsaeit](https://designinnsaeit.com)**

A brand, packaging and systems design agency that helps businesses scale.<br>
We design brands, and the systems that let a business run them without us.<br>
Design Insaeit Agent is one of those systems, built in-house and now open to everyone.

</div>

<br>

## License

Changes in this repository are released under the [MIT License](LICENSE). Design Insaeit Agent is a fork of [Jaz](https://github.com/gluonfield/jaz) by gluonfield; code that comes from Jaz stays under the [Apache License 2.0](LICENSE-APACHE). See [`NOTICE`](NOTICE) and [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md).
