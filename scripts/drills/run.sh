#!/bin/sh
# Failure drills: run.sh [drill-name...]. Uses only temp dirs and free ports.
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/drills.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
trap 'exit 130' INT TERM
(cd "$repo/backend" && go build -o "$tmp/jaz" ./cmd/jaz)
(cd "$repo/scripts/drills" && go build -o "$tmp/drills" main.go)
"$tmp/drills" "$tmp" "$@"
