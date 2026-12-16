#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}"

TARGET_REF="${1:-upstream/main}"
DATE_STAMP="$(date +%Y%m%d-%H%M%S)"
SYNC_BRANCH="upstream-sync-${DATE_STAMP}"

echo "==> Fetching upstream Jaz (gluonfield/jaz)"
git fetch upstream --tags

CURRENT_BRANCH="$(git rev-parse --abbrev-ref HEAD)"
BASE_COMMIT="$(git rev-parse HEAD)"
UPSTREAM_COMMIT="$(git rev-parse "${TARGET_REF}")"

echo "==> Current branch: ${CURRENT_BRANCH} (${BASE_COMMIT})"
echo "==> Upstream target: ${TARGET_REF} (${UPSTREAM_COMMIT})"

echo "==> Upstream commits not yet in ${CURRENT_BRANCH}:"
git log --oneline "${CURRENT_BRANCH}..${TARGET_REF}" | head -n 40

if [[ "${2:-}" != "--apply" ]]; then
  echo ""
  echo "Dry-run report complete. To create an isolated sync branch and test merge, run:"
  echo "  scripts/upstream-sync.sh ${TARGET_REF} --apply"
  exit 0
fi

if [[ -n "$(git status --porcelain)" ]]; then
  echo "ERROR: Working tree is dirty. Commit or stash changes before creating ${SYNC_BRANCH}." >&2
  exit 1
fi

git checkout -b "${SYNC_BRANCH}"
if ! git merge --no-commit --no-ff "${TARGET_REF}"; then
  echo "WARNING: Merge conflicts detected on ${SYNC_BRANCH}. Resolve conflicts, run tests, or run 'git merge --abort && git checkout ${CURRENT_BRANCH}' to roll back." >&2
  exit 2
fi

git commit -m "chore: merge upstream ${TARGET_REF} (${UPSTREAM_COMMIT:0:9})"
echo "==> Running backend and frontend verification on ${SYNC_BRANCH}"
(cd backend && go test ./internal/quota/... ./internal/failover/... ./internal/registry/... ./internal/devstudio/... ./internal/usage/... ./internal/provider/...)
(cd frontend && bun run typecheck && bun run build:backend && bun run build:bundle)

echo "==> Candidate update branch ${SYNC_BRANCH} passed verification."
echo "    Review diff with: git diff ${CURRENT_BRANCH}..${SYNC_BRANCH}"
echo "    Approve merge:    git checkout ${CURRENT_BRANCH} && git merge --ff-only ${SYNC_BRANCH}"
echo "    Rollback:         git checkout ${CURRENT_BRANCH} && git branch -D ${SYNC_BRANCH}"
