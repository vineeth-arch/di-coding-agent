# Security Policy — DI Coding

- **Local-First Binding**: The Go backend binds to `127.0.0.1:5399` by default (`DICODING_ADDR`). Remote access is disabled unless explicitly configured over trusted private networks (e.g., Tailscale).
- **Credential & Keychain Isolation**: Secrets are stored via macOS Keychain (`com.designinsaeit.dicoding.master-key`) or AES-256-GCM encrypted vault files under `~/.dicoding`. Secrets are never logged, copied between providers, or persisted into shared memory.
- **Native Authentication Only**: OpenAI Codex, Claude Code, Antigravity, Grok, and OpenCode use their supported native authentication flows. Subscription tokens are never extracted or replayed across providers.
- **Paid API Guardrail**: Paid API endpoints default to disabled (`paid_api_enabled: false`) and never auto-activate during failover.
- **Permission & Consequential Action Preservation**: Handoffs never auto-elevate tool permissions. Uncertain-completion consequential actions (deployments, `git push`, database migrations, deletions) pause for reconciliation rather than replaying blindly.
- **Preview Isolation**: Untrusted HTML/React previews render inside sandboxed webviews/iframes without privileged Electron or Node IPC access.
- **Self-Modification Guard**: Developer Studio blocks autonomous edits to auth, credential, permission, and security-policy files (`backend/internal/server/auth.go`, `backend/internal/acp/auth_*`, `backend/internal/vault/*`, `frontend/src/main/secretStore.ts`, `frontend/src/main/permissions.ts`).
- **OS Security Controls**: Gatekeeper, SIP, and hardened runtime protections are never disabled.
