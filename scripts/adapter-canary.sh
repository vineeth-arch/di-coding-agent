#!/bin/sh
# Adapter canary: run after bumping claude-agent-acp in acp-adapters.json and
# before merging. Re-records the live parity fixtures with the new adapter and
# runs the parity gate, so new Claude Code events fail loudly instead of
# vanishing from the UI. Needs macOS, the adapter installed by the app, and a
# signed-in Claude profile (records real sessions, costs a few cents).
# Usage: scripts/adapter-canary.sh 0.108.0-jaz.1
set -eu
version="${1:?usage: scripts/adapter-canary.sh <adapter-version>}"
root="$(cd "$(dirname "$0")/.." && pwd)"
CLAUDE_ADAPTER_VERSION="$version" bun "$root/scripts/record-claude-parity.ts"
cd "$root/backend" && go test ./internal/acp/ -run 'TestClaudeParityGate|TestClaudeSubagent' -count=1
git -C "$root" diff --stat -- backend/internal/acp/testdata/claude-parity
echo "canary passed for $version; review the fixture diff above and commit it with the bump"
