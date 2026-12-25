# Penpot integration spike (Wave 4, Track K)

All sources accessed 2026-12-25. USD figures converted at an assumed rate of about ₹88 per USD. "Unverified" means I could not confirm it from a primary source.

## Recommendation in one line

Take path (a) in two steps: first export and import design tokens as W3C DTCG JSON, then add Penpot's MCP server as an optional, user-configured connector. Do not embed or bundle Penpot, and keep our own canvas for agent-native work.

## Fit with what we have

Our canvas (`backend/internal/canvas`, documented in `docs/canvas.md`) stores JSON Canvas 1.0 boards, which are diagrams and notes, not vector design. `backend/internal/mcp` already connects to external MCP servers, so Penpot's MCP server needs no new client code. I found no design-token editor or "Private Mode" code in this branch; both come from the brief and are treated as planned.

## Licence

Penpot is under MPL-2.0 ([LICENSE](https://github.com/penpot/penpot/blob/develop/LICENSE), [MCP repo](https://github.com/penpot/penpot-mcp)). The copyleft is file-level. Mozilla's FAQ says new files containing no MPL code are not Modifications and can be proprietary, even in a larger work, and that MPL code may be statically linked into proprietary software. If you distribute an executable, you must tell recipients where to get the source. If you modify MPL files, those modified files stay MPL and must be published ([MPL FAQ](https://www.mozilla.org/en-US/MPL/2.0/FAQ/)). So bundling an unmodified Penpot is legally workable for open or closed apps, with a source-offer notice. The real cost is shipping and supporting a large Clojure/Postgres stack, not the licence. This is general information, not legal advice.

Trademark: the MPL FAQ does not cover it. I could not find an official Penpot trademark policy (a direct fetch of penpot.app/trademark returned 404, and search found only third-party notes). Unverified. Assume the name and logo are not licensed by the code licence, and ask Penpot before using them beyond plain "works with Penpot" wording.

## Deployment

Self-hosting is Docker Compose with `penpot-frontend` (port 9001), `penpot-backend`, `penpot-postgres`, and an admin console in recent versions ([Docker guide](https://help.penpot.app/technical-guide/getting-started/docker/)). Valkey/Redis is also used, with a default maxmemory of 128 MB ([recommended settings](https://help.penpot.app/technical-guide/getting-started/recommended-settings/)). Penpot says 4 CPUs and 16 GB RAM serve thousands of users, and suggests 50 to 100 GB of database disk for up to about 10 editors. Those are server sizings for teams. I found no figure for a single-user idle footprint, so whether it runs comfortably beside Electron, Docker Desktop, and an Ollama model on a 16 GB Mac is unverified. My expectation is that it is tight, especially with local models loaded; measure before promising it.

Cloud pricing ([pricing](https://penpot.app/pricing)): Professional is $0 (₹0). Unlimited is $7 per editor per month (about ₹616), capped at $175 (about ₹15,400). Enterprise is $25 per member (about ₹2,200). Private Server is $50,000 per year (about ₹44,00,000). Free-tier storage and seat limits could not be read reliably from the page.

## Auth and API

Personal access tokens are created under Account > Integrations, with expiry of never, 30, 60, 90, or 180 days, and sent as `Authorization: Token <token>` to `/api/rpc/command/...`. Webhooks are per team and POST JSON or Transit on file and comment events. Webhook docs are thin and the RPC reference is generated from source at `/api/_doc`. The page calls the integration system "relatively simple for now" and gives no stability guarantee ([integration guide](https://help.penpot.app/technical-guide/integration/)). Treat the RPC API as internal and liable to change. The Plugin API is documented at [help.penpot.app/plugins](https://help.penpot.app/plugins/); its permission model and self-host behaviour were not stated there (unverified).

## Official MCP server

Penpot's MCP server is official. The standalone repo is archived and merged into the main repo's `mcp` folder ([penpot-mcp](https://github.com/penpot/penpot-mcp), [mcp folder](https://github.com/penpot/penpot/tree/develop/mcp)). It talks to a Penpot plugin over WebSocket, and the plugin runs code through the Plugin API. Documented tools are `execute_code`, `high_level_overview`, `penpot_api_info`, `export_shape`, `import_image`, and `submit_feedback` ([MCP help](https://help.penpot.app/mcp/)). Local mode runs via `npx @penpot/mcp@stable` on `localhost:4401/mcp` and needs Node and the Penpot tab kept open. Remote mode uses `https://<your-penpot-domain>/mcp/stream` with OAuth or a per-user key, and the README calls remote deployment work in progress. Maturity: newly consolidated, with one general `execute_code` tool, so agents write Plugin API JavaScript rather than call typed tools. Expect brittleness.

## Design tokens

Penpot tokens follow the W3C DTCG draft format (`$value`, `$type`, `$description`), with sets, themes, and single-file or multi-file JSON import and export. Types include color, dimension, spacing, sizing, radius, opacity, typography, and shadow ([tokens guide](https://help.penpot.app/user-guide/design-systems/design-tokens/)). The guide mentions no CSS export and no Tokens Studio compatibility.

Round-trip with our planned editor: feasible but lossy. CSS custom properties map cleanly to DTCG for color, dimension, and number. Aliases (`var(--x)`), `calc()`, and non-token CSS do not map. Penpot sets and themes would need a convention such as a set per `:root` or `[data-theme]` block. Our editor edits CSS in place, so the CSS file stays the source of truth and DTCG is a generated artefact.

## Options ranked by effort and risk

| Path | Effort | Risk | Notes |
|---|---|---|---|
| (c) Token and SVG import/export only | Low | Low | Works offline, no Penpot dependency |
| (a) Link out plus MCP connector | Low to medium | Medium | Uses existing MCP client; depends on young MCP and open browser tab |
| (b) Embed web UI in Electron webview | Medium | High | Needs a hosted or local instance; framing headers unverified; heavy UI in our process; ties us to Penpot UI changes |
| (d) Extend own canvas | High | Medium | Full control and Private Mode safe, but rebuilding a vector editor is a large scope |

## Privacy

Cloud Penpot, and the hosted remote MCP, send design data to a remote service, so Private Mode must block them. Only a self-hosted instance on localhost would qualify, and that carries the RAM cost above. Path (c) is fully local and Private Mode safe by default.

## Phased plan and no-go conditions

Phase 1: DTCG export and import for CSS tokens, plus SVG import to our canvas. No Penpot instance needed. Phase 2: documented, opt-in Penpot MCP connector config (local `npx` mode first), disabled in Private Mode unless the target is localhost. Phase 3 (only if demand shows): self-host recipe, with a measured footprint.

No-go: skip phase 2 if the MCP server needs more than `execute_code` workarounds to read tokens reliably, or if the Plugin API changes break it between minor releases. Do not bundle or embed if an idle self-host exceeds roughly 3 GB RAM on a 16 GB Mac, if Penpot refuses trademark use we need, or if legal review finds the source-offer duty unacceptable for our distribution. Abandon DTCG mapping if more than a small share of real projects use aliases or `calc()` heavily.
