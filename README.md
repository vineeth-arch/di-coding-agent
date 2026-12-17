<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/readme/hero-dark.svg">
  <img src="docs/readme/hero-light.svg" alt="Design Insaeit Agent: every coding agent you pay for, in one local thread" width="100%">
</picture>

<br>
<br>

[![Release](https://img.shields.io/github/v/release/vineeth-arch/di-coding-agent?style=flat-square&color=eb6c36&label=release)](https://github.com/vineeth-arch/di-coding-agent/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/vineeth-arch/di-coding-agent/total?style=flat-square&color=4f5d75)](https://github.com/vineeth-arch/di-coding-agent/releases)
[![Platform](https://img.shields.io/badge/macOS-Apple%20Silicon-2d3142?style=flat-square&logo=apple)](#install)
[![License: MIT](https://img.shields.io/badge/license-MIT-2e5aa8?style=flat-square)](LICENSE)
[![Stars](https://img.shields.io/github/stars/vineeth-arch/di-coding-agent?style=flat-square&color=eb6c36)](https://github.com/vineeth-arch/di-coding-agent/stargazers)

**[Download for Mac](https://github.com/vineeth-arch/di-coding-agent/releases/latest)** &nbsp;·&nbsp;
[Features](#what-you-get) &nbsp;·&nbsp;
[How it works](#how-it-works) &nbsp;·&nbsp;
[Install](#install) &nbsp;·&nbsp;
[Build from source](#build-from-source)

</div>

---

You pay for Claude. You pay for ChatGPT. Maybe Gemini too. Each one ships its own coding agent, its own terminal, its own memory, and its own usage limit that runs out at the worst moment.

**Design Insaeit Agent puts all of them in one desktop app.** Claude Code, Codex, Antigravity, Grok and local models share the same threads, the same skills and the same project context. When one hits its limit, the work moves to the next without losing the plan, the diff or the conversation. Everything runs on your Mac, on a loopback port, with your data in a folder you own.

<br>

## What you get

<table>
<tr>
<td width="50%" valign="top">

### One window, every agent
Run Claude Code, OpenAI Codex, Google Antigravity, xAI Grok and local models (Ollama, LM Studio, MLX, OpenCode) side by side. You sign in with your own subscriptions. Paid API calls stay off until you turn them on.

</td>
<td width="50%" valign="top">

### Limits you can see coming
Live subscription quota for each provider, with reset countdowns and alerts at 25%, 15% and 10%. Powered by [CodexBar](https://github.com/steipete/CodexBar). It shows `Unknown` instead of making up a number.

</td>
</tr>
<tr>
<td valign="top">

### Failover that keeps your work
When a provider runs dry, a safe handoff moves the transcript, plan and diff to the next agent. Duplicate actions are blocked and loops are guarded. The thread just keeps going.

</td>
<td valign="top">

### "In this chat," at a glance
A resizable side panel shows to-do progress ("2 of 5"), connectors, auto-loaded context files, files read, skills, and a live view of every subagent with its current step.

</td>
</tr>
<tr>
<td valign="top">

### Your skills, everywhere
Imports skills and MCP servers from `~/.claude`, `~/.codex`, `~/.gemini`, `~/.agents` and OpenCode into one registry without touching the originals. Every import is snapshotted and can be rolled back.

</td>
<td valign="top">

### Environment in one click
Working folders, git branch, instruction and memory files, connectors that need re-auth, outputs, and the `+added −deleted` change count, all in one popover.

</td>
</tr>
<tr>
<td valign="top">

### Drive it from your phone
A responsive web client over your own Tailscale network. Start a task at your desk and check on it from the sofa.

</td>
<td valign="top">

### Updates itself
New releases install from this repo's GitHub Releases: download, verify, swap, relaunch. Upstream builds can never overwrite it.

</td>
</tr>
</table>

Also from [Jaz](https://github.com/gluonfield/jaz), the open-source foundation: isolated git worktrees for parallel agents, swarms, canvas pages, boards, long-term memory, chat bots, voice and native computer use.

<br>

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/readme/architecture-dark.svg">
  <img src="docs/readme/architecture-light.svg" alt="Architecture: desktop and phone clients talk to one local Go backend, which drives every agent CLI and keeps threads and quota on disk" width="100%">
</picture>

A single Go backend runs on `127.0.0.1:5399` and speaks the [Agent Client Protocol](https://agentclientprotocol.com) to each agent's own CLI, so you keep each vendor's native sign-in. Threads live in `~/.dicoding`, secrets live in the macOS Keychain, and nothing listens on a public interface unless you expose it yourself.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/readme/failover-dark.svg">
  <img src="docs/readme/failover-light.svg" alt="Failover: quota is watched; when the limit is hit, a safe handoff moves transcript, plan and diff to Codex, which continues the same thread" width="100%">
</picture>

<br>

## Why not just use the terminals?

| | Separate agent CLIs | Design Insaeit Agent |
|---|---|---|
| Switching providers | Copy-paste context by hand | One thread, automatic handoff |
| Usage limits | Find out when it fails | Live quota with early warnings |
| Skills and MCP servers | Configured once per tool | One registry, shared by all |
| Parallel work | Juggle terminals and branches | Isolated worktrees, live subagent view |
| Your data | Spread across vendors | Local, in `~/.dicoding` |

<br>

## Install

**Requirements:** macOS 13 or later on Apple Silicon, plus at least one agent CLI you're signed in to (for example [Claude Code](https://docs.anthropic.com/en/docs/claude-code) or [Codex](https://github.com/openai/codex)). [CodexBar](https://github.com/steipete/CodexBar) is optional and powers live quota.

1. Download the latest `.dmg` from **[Releases](https://github.com/vineeth-arch/di-coding-agent/releases/latest)**.
2. Drag **Design Insaeit Agent** into Applications.
3. The app isn't signed with an Apple Developer ID yet, so macOS will block the first launch. Clear the quarantine flag once:

   ```bash
   xattr -dr com.apple.quarantine "/Applications/Design Insaeit Agent.app"
   ```

   Or right-click the app in Finder and choose **Open**.

After that, the app updates itself whenever a new release is published.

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
| `backend/` | Go server: agents (ACP), quota, failover, registry, Dev Studio |
| `frontend/` | Electron + React 19 desktop app and the mobile web build |
| `protocol/` | Shared wire types; regenerate with `go run ./cmd/protocolgen` |
| `~/.dicoding` | Your threads, settings and registry (override with `DICODING_HOME`) |

Tests: `cd backend && go test ./...` and `cd frontend && bun run typecheck && bun test`.

<details>
<summary><b>Configuration and troubleshooting</b></summary>

<br>

- **Port `5399` already in use:** set `DICODING_ADDR=127.0.0.1:5499` before launching.
- **Quota shows `Unknown`:** install CodexBar and sign in for that provider (`codexbar usage --format json --provider <name>`).
- **Back up everything:** archive `~/.dicoding/` and `~/Library/Application Support/Design Insaeit Agent/`.
- **Roll back a skills import:** in the app, go to Studio → Skills & MCP Registry → Rollback, or call `POST /v1/di/registry/backups/{id}/rollback`.
- **Phone access:** build the web client with `bun run build:web`, then serve it over a trusted VPN such as Tailscale. Never expose it to the open internet.
- **Pull in upstream Jaz changes safely:** `./scripts/upstream-sync.sh upstream/main` (dry run), then add `--apply` to merge on a candidate branch with tests.

</details>

<br>

## Contributing

Issues and pull requests are welcome. Good first stops are [`ARCHITECTURE.md`](ARCHITECTURE.md) for how the pieces fit and [`SECURITY.md`](SECURITY.md) for the boundaries agents must never cross. If this saves you from one more copy-paste between agents, a ⭐ helps other people find it.

<div align="center">

<br>

<a href="https://star-history.com/#vineeth-arch/di-coding-agent&Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=vineeth-arch/di-coding-agent&type=Date&theme=dark">
    <img alt="Star history" src="https://api.star-history.com/svg?repos=vineeth-arch/di-coding-agent&type=Date" width="600">
  </picture>
</a>

</div>

<br>

## License

Changes in this repository are released under the [MIT License](LICENSE). Design Insaeit Agent is a fork of [Jaz](https://github.com/gluonfield/jaz) by gluonfield; code that comes from Jaz stays under the [Apache License 2.0](LICENSE-APACHE). See [`NOTICE`](NOTICE) and [`THIRD_PARTY_NOTICES.md`](THIRD_PARTY_NOTICES.md).
