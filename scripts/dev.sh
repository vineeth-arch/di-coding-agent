#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export DICODING_HOME="${DICODING_HOME:-$HOME/.dicoding}"
export DICODING_ADDR="${DICODING_ADDR:-127.0.0.1:5399}"

echo "==> Launching Design Insaeit Agent Dev (data=${DICODING_HOME}, addr=${DICODING_ADDR})"
cd "${ROOT_DIR}/frontend"
exec bun run dev
