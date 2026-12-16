# Integrations Inventory — DI Coding

| Integration | Source / Interface | Purpose in DI Coding |
|---|---|---|
| **gluonfield/jaz** (`v0.0.323`) | Foundation fork (Apache-2.0) | Core Go backend, Electron/React UI, ACP/MCP, bots, swarm, worktrees, canvas, boards, memory, mobile push |
| **CodexBar** (`0.87.0`, `steipete/CodexBar`) | Local CLI (`codexbar usage/cost/guard --json`, MIT) | Live subscription quota, reset countdowns, cost history, guard checks |
| **OpenAI Codex** | Native CLI + `codex-acp` | Subscription coding agent via native OAuth |
| **Anthropic Claude Code** | Native CLI (`2.1.287`) + ACP | Subscription coding agent via native auth |
| **Google Antigravity** | Antigravity CLI / ACP (`acp-adapters.json`) | Google AI subscription coding agent |
| **xAI Grok** | Jaz Grok ACP runtime | Grok coding agent integration |
| **Ollama / OpenCode / LM Studio / MLX** | Local HTTP APIs (`11434`, `1234`, `8080`) + `opencode` CLI | Local model discovery, capability checking, offline/lightweight routing |
| **Rulesync & CC-Switch** | Config schema & adapter patterns (MIT) | Non-destructive agent config import, canonical skills, cross-agent format export |
| **jaz-ios / Mobile Web** | Preserved Jaz REST/SSE/push contracts + `vite.web.config.ts` | iPhone app compatibility + Android/iPhone browser control |
| **Playwright MCP / Context7 / GitHub / Supabase / Vercel / Cloudflare** | Existing MCP & CLI discovery | Development workflow tools |
