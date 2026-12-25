#!/usr/bin/env bash
set -euo pipefail

# Release script: bumps patch version (+0.0.1), builds macOS .app & DMG,
# commits version + CHANGELOG.md, tags vX.Y.Z, pushes main + tag, and publishes a
# non-draft, latest GitHub Release carrying the DMG, a zip of the .app and SHA256SUMS
# (the in-app updater and Homebrew both read the release), then bumps the Homebrew cask.
#
# --dry-run prints the git/gh/brew commands instead of running them (and skips the build).
# Any other argument is passed to build-macos.sh (for example --no-bump).

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}"

DRY_RUN=0
BUILD_ARGS=()
for arg in "$@"; do
  if [[ "${arg}" == "--dry-run" ]]; then DRY_RUN=1; else BUILD_ARGS+=("${arg}"); fi
done

run() {
  if [[ "${DRY_RUN}" == "1" ]]; then
    printf '[dry-run]'; printf ' %q' "$@"; printf '\n'
  else
    "$@"
  fi
}

TAP_REPO="vineeth-arch/homebrew-tap"
CASK_FILE="Casks/design-insaeit-agent.rb"
APP_SLUG="Design-Insaeit-Agent"

run ./scripts/build-macos.sh ${BUILD_ARGS[@]+"${BUILD_ARGS[@]}"}

VERSION="$(node -e 'console.log(JSON.parse(require("fs").readFileSync("frontend/package.json","utf8")).version)')"
TAG="v${VERSION}"

if ! git diff --quiet -- frontend/package.json CHANGELOG.md; then
  run git add frontend/package.json CHANGELOG.md
  run git commit -m "release: ${TAG}"
fi

if ! git rev-parse "${TAG}" >/dev/null 2>&1; then
  run git tag "${TAG}"
fi

# Push HEAD to main only as a fast-forward (never force); the tag always goes with it.
run git fetch origin main
if ! git merge-base --is-ancestor origin/main HEAD; then
  if [[ "${DRY_RUN}" == "1" ]]; then
    echo "[dry-run] WARNING: HEAD is not a fast-forward of origin/main; a real run would abort here."
  else
    echo "ERROR: HEAD is not a fast-forward of origin/main; rebase or merge first (never forced)." >&2
    exit 1
  fi
fi
run git push origin HEAD:main "${TAG}"

if ! command -v gh >/dev/null 2>&1; then
  echo "==> gh not installed: tag ${TAG} pushed, but no GitHub Release was created." >&2
  exit 1
fi

GH_REPO="$(git remote get-url origin | sed -E 's#^(git@github.com:|https://github.com/)##; s#\.git$##')"

# Release assets use space-free names: GitHub rewrites spaces to dots, which would break SHA256SUMS.
STAGE="$(mktemp -d)"
trap 'rm -rf "${STAGE}"' EXIT
DMG_OUT="${STAGE}/${APP_SLUG}-${VERSION}-arm64.dmg"
ZIP_OUT="${STAGE}/${APP_SLUG}-${VERSION}-arm64.zip"
DMG_SRC="$(ls -t frontend/dist/*.dmg 2>/dev/null | head -n1 || true)"
APP_SRC="frontend/dist/mac-arm64/Design Insaeit Agent.app"
if [[ "${DRY_RUN}" == "1" && -z "${DMG_SRC}" ]]; then DMG_SRC="frontend/dist/Design Insaeit Agent-${VERSION}-arm64.dmg"; fi
if [[ "${DRY_RUN}" != "1" && ( -z "${DMG_SRC}" || ! -d "${APP_SRC}" ) ]]; then
  echo "ERROR: build produced no DMG or .app under frontend/dist" >&2
  exit 1
fi

run cp "${DMG_SRC}" "${DMG_OUT}"
run ditto -c -k --keepParent "${APP_SRC}" "${ZIP_OUT}"
if [[ "${DRY_RUN}" == "1" ]]; then
  echo "[dry-run] (cd ${STAGE} && shasum -a 256 ${APP_SLUG}-${VERSION}-arm64.dmg ${APP_SLUG}-${VERSION}-arm64.zip > SHA256SUMS)"
  echo "[dry-run] cp SHA256SUMS checksums.txt  # same content, read by updaters older than the next release"
else
  (cd "${STAGE}" && shasum -a 256 "${APP_SLUG}-${VERSION}-arm64.dmg" "${APP_SLUG}-${VERSION}-arm64.zip" > SHA256SUMS && cp SHA256SUMS checksums.txt)
fi
ASSETS=("${DMG_OUT}" "${ZIP_OUT}" "${STAGE}/SHA256SUMS" "${STAGE}/checksums.txt")

NOTES_FILE="$(mktemp)"
awk -v ver="## ${TAG}" '
  $0 ~ "^"ver { in_sec=1; next }
  in_sec && /^## v/ { exit }
  in_sec { print }
' CHANGELOG.md > "${NOTES_FILE}"
if [[ ! -s "${NOTES_FILE}" ]]; then
  git log -n 10 --pretty=format:"- %s" > "${NOTES_FILE}"
fi

# Publish: upload to an existing release (e.g. an old draft) and make it published + latest, else create it.
publish_existing() {
  run gh release upload "${TAG}" "${ASSETS[@]}" -R "${GH_REPO}" --clobber
  run gh release edit "${TAG}" -R "${GH_REPO}" --notes-file "${NOTES_FILE}" --draft=false --latest
}
if gh release view "${TAG}" -R "${GH_REPO}" >/dev/null 2>&1; then
  publish_existing
elif ! run gh release create "${TAG}" "${ASSETS[@]}" -R "${GH_REPO}" --title "${TAG}" --notes-file "${NOTES_FILE}" --latest; then
  # create can fail after the release was made (for example an asset upload error): finish via upload + edit
  if gh release view "${TAG}" -R "${GH_REPO}" >/dev/null 2>&1; then
    publish_existing
  else
    echo "ERROR: could not create release ${TAG}" >&2
    exit 1
  fi
fi
rm -f "${NOTES_FILE}"

[[ "${DRY_RUN}" == "1" ]] && echo "==> (dry-run) nothing was released." || echo "==> Released ${TAG} to GitHub."

# Homebrew cask bump. The tap repo is created by hand once (see packaging/homebrew/README.md); never created here.
TAP_EXISTS=0
gh repo view "${TAP_REPO}" >/dev/null 2>&1 && TAP_EXISTS=1
if [[ "${DRY_RUN}" == "1" ]]; then
  [[ "${TAP_EXISTS}" == "1" ]] || echo "[dry-run] NOTE: ${TAP_REPO} does not exist yet; a real run would skip the cask bump and print how to create it."
  echo "[dry-run] gh repo clone ${TAP_REPO} <tmp>; set version \"${VERSION}\" and sha256 <sha256 of ${DMG_OUT##*/}> in ${CASK_FILE}"
  echo "[dry-run] git -C <tmp> commit -m 'design-insaeit-agent ${VERSION}' && git -C <tmp> push"
elif [[ "${TAP_EXISTS}" == "1" ]]; then
  SHA="$(shasum -a 256 "${DMG_OUT}" | awk '{print $1}')"
  TAP_DIR="$(mktemp -d)"
  gh repo clone "${TAP_REPO}" "${TAP_DIR}" -- --depth 1
  mkdir -p "${TAP_DIR}/Casks"
  cp "packaging/homebrew/${CASK_FILE}" "${TAP_DIR}/${CASK_FILE}"
  sed -E -i '' -e "s/^( *version )\".*\"/\\1\"${VERSION}\"/" -e "s/^( *sha256 )\".*\"/\\1\"${SHA}\"/" "${TAP_DIR}/${CASK_FILE}"
  git -C "${TAP_DIR}" add "${CASK_FILE}"
  if git -C "${TAP_DIR}" diff --cached --quiet; then
    echo "==> Homebrew cask already at ${VERSION}."
  else
    git -C "${TAP_DIR}" commit -m "design-insaeit-agent ${VERSION}"
    git -C "${TAP_DIR}" push
    echo "==> Homebrew cask bumped to ${VERSION}."
  fi
  rm -rf "${TAP_DIR}"
else
  echo "==> Homebrew tap ${TAP_REPO} does not exist; cask not updated. Create it once with: gh repo create ${TAP_REPO} --public (see packaging/homebrew/README.md)."
fi
