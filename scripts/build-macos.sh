#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}/frontend"

echo "==> Building Design Insaeit Agent Go backend binary"
bun run build:backend

echo "==> Building native macOS Swift helpers + Electron bundle"
bun run build:bundle

echo "==> Building responsive mobile web bundle"
bun run build:web

echo "==> Packaging Design Insaeit Agent.app & DMG (darwin-arm64)"
if [[ -z "${CSC_NAME:-}" ]] && ! security find-identity -v -p codesigning 2>/dev/null | grep -q "Developer ID Application"; then
  echo "INFO: No Apple Developer ID Application certificate found; packaging with local ad-hoc signing."
  export CSC_IDENTITY_AUTO_DISCOVERY=false
fi

bunx electron-builder --mac --arm64

echo "==> Packaged artifacts:"
ls -lh "${ROOT_DIR}/frontend/dist/"
