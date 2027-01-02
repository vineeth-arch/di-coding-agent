#!/usr/bin/env bash
# Serve the web PWA (proxying to the backend on 127.0.0.1:5399) for iPhone over Tailscale.
set -euo pipefail
cd "$(dirname "$0")/../frontend"

PORT="${MOBILE_PORT:-4173}"
curl -fsS http://127.0.0.1:5399/health >/dev/null || { echo "Backend not listening on 127.0.0.1:5399. Open Design Insaeit Agent first."; exit 1; }

bun run build:web
bunx vite preview --config vite.web.config.ts --host 127.0.0.1 --port "$PORT" --strictPort &
PREVIEW=$!
trap 'kill $PREVIEW; tailscale serve --https=443 off 2>/dev/null || true' EXIT

tailscale serve --bg --https=443 "http://127.0.0.1:$PORT"
echo "Open on iPhone: https://$(tailscale status --json | jq -r '.Self.DNSName | rtrimstr(".")')"
wait $PREVIEW
