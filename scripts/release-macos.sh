#!/usr/bin/env bash
set -euo pipefail

# Release script: bumps patch version (+0.0.1), builds macOS .app & DMG,
# commits version + CHANGELOG.md, tags vX.Y.Z, pushes main + tag, and creates
# a GitHub Release with notes from CHANGELOG.md (or git log).

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}"

./scripts/build-macos.sh "$@"

VERSION="$(node -e 'console.log(JSON.parse(require("fs").readFileSync("frontend/package.json","utf8")).version)')"
TAG="v${VERSION}"

if ! git diff --quiet -- frontend/package.json CHANGELOG.md; then
  git add frontend/package.json CHANGELOG.md
  git commit -m "release: ${TAG}"
fi

if ! git rev-parse "${TAG}" >/dev/null 2>&1; then
  git tag "${TAG}"
fi

git push origin main "${TAG}"

if command -v gh >/dev/null 2>&1; then
  GH_REPO="$(git remote get-url origin | sed -E 's#^(git@github.com:|https://github.com/)##; s#\.git$##')"
  NOTES_FILE="$(mktemp)"
  awk -v ver="## ${TAG}" '
    $0 ~ "^"ver { in_sec=1; next }
    in_sec && /^## v/ { exit }
    in_sec { print }
  ' CHANGELOG.md > "${NOTES_FILE}"
  if [[ ! -s "${NOTES_FILE}" ]]; then
    git log -n 10 --pretty=format:"- %s" > "${NOTES_FILE}"
  fi
  if gh release view "${TAG}" -R "${GH_REPO}" >/dev/null 2>&1; then
    gh release edit "${TAG}" -R "${GH_REPO}" --notes-file "${NOTES_FILE}"
  else
    gh release create "${TAG}" -R "${GH_REPO}" --title "${TAG}" --notes-file "${NOTES_FILE}"
  fi
  rm -f "${NOTES_FILE}"
fi

echo "==> Released ${TAG} to GitHub."
