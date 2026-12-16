#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
echo "==> Bootstrapping Design Insaeit Agent in: ${ROOT_DIR}"

for cmd in git go bun node; do
  if ! command -v "$cmd" >/dev/null 2>&1; then
    echo "ERROR: Required tool '$cmd' is not installed or not in PATH." >&2
    exit 1
  fi
done

echo "  git:      $(git --version)"
echo "  go:       $(go version)"
echo "  bun:      $(bun --version)"
echo "  node:     $(node --version)"
command -v codexbar >/dev/null 2>&1 && echo "  codexbar: $(codexbar --version)" || echo "  codexbar: not installed (quota live probe will report Unknown)"

echo "==> Installing frontend dependencies"
(cd "${ROOT_DIR}/frontend" && bun install)

echo "==> Verifying Go modules"
(cd "${ROOT_DIR}/backend" && go mod download)

echo "==> Bootstrap complete. Isolated data dir defaults to ~/.dicoding (port 5399)."
