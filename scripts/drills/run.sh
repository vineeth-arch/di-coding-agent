#!/bin/sh
# Failure drills: run.sh [drill-name...]. Uses only temp dirs and free ports.
# DRILL_BIN=<path> tests that backend, such as the packaged app's.
# Long run: SOAK=24h SOAK_LOG=<file> run.sh soak-steady soak-crashes
set -eu
repo=$(cd "$(dirname "$0")/../.." && pwd)
tmp=$(mktemp -d "${TMPDIR:-/tmp}/drills.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
trap 'exit 130' INT TERM
if [ -n "${DRILL_BIN:-}" ]; then
	cp "$DRILL_BIN" "$tmp/jaz"
else
	(cd "$repo/backend" && go build -o "$tmp/jaz" ./cmd/jaz)
fi
(cd "$repo/scripts/drills" && go build -o "$tmp/drills" main.go soak.go)
"$tmp/drills" "$tmp" "$@"
