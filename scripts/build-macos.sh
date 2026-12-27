#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT_DIR}/frontend"

# A failed build must cost nothing: keep the version and the last good DMG until every check passes.
mkdir -p dist
KEEP="$(mktemp -d dist/.previous.XXXXXX)"
MOUNT=""
cp package.json "${KEEP}/package.json"
finish() {
  local status=$?
  if [[ -n "${MOUNT}" ]]; then
    hdiutil detach "${MOUNT}" -force >/dev/null 2>&1 || true
    rmdir "${MOUNT}" 2>/dev/null || true
  fi
  if [[ "${status}" != 0 ]]; then
    cp "${KEEP}/package.json" package.json
    if compgen -G "${KEEP}/*.dmg*" >/dev/null; then
      rm -f dist/*.dmg*
      mv "${KEEP}/"*.dmg* dist/
    fi
    echo "==> Build failed; version and previous DMG restored" >&2
  fi
  rm -rf "${KEEP}"
}
trap finish EXIT

# Automatically increment the patch version on every release build so macOS upgrades
# replace /Applications/Design Insaeit Agent.app in place and preserve all settings.
# Pass --no-bump (or DICODING_NO_BUMP=1) to keep the current version, or set DICODING_VERSION=x.y.z.
BUMP=1
for arg in "$@"; do
  if [[ "$arg" == "--no-bump" ]]; then
    BUMP=0
  fi
done

if [[ -n "${DICODING_VERSION:-}" ]]; then
  NEW_VERSION="${DICODING_VERSION}"
  node -e 'const fs=require("fs"),p="package.json",pkg=JSON.parse(fs.readFileSync(p,"utf8"));pkg.version=process.argv[1];fs.writeFileSync(p,JSON.stringify(pkg,null,2)+"\n")' "${NEW_VERSION}"
elif [[ "${DICODING_NO_BUMP:-0}" != "1" && "${BUMP}" == "1" ]]; then
  NEW_VERSION=$(node -e 'const fs=require("fs"),p="package.json",pkg=JSON.parse(fs.readFileSync(p,"utf8")),parts=String(pkg.version||"0.1.0").split(".").map(Number);while(parts.length<3)parts.push(0);parts[2]=(parts[2]||0)+1;pkg.version=parts.slice(0,3).join(".");fs.writeFileSync(p,JSON.stringify(pkg,null,2)+"\n");console.log(pkg.version)')
else
  NEW_VERSION=$(node -e 'console.log(JSON.parse(require("fs").readFileSync("package.json","utf8")).version)')
fi

echo "==> Building Design Insaeit Agent Go backend binary (v${NEW_VERSION})"
bun run build:backend

echo "==> Building native macOS Swift helpers + Electron bundle"
bun run build:bundle

echo "==> Building responsive mobile web bundle"
bun run build:web

echo "==> Packaging Design Insaeit Agent.app v${NEW_VERSION} & DMG (darwin-arm64)"
if [[ -z "${CSC_NAME:-}" ]] && ! security find-identity -v -p codesigning 2>/dev/null | grep -q "Developer ID Application"; then
  echo "INFO: No Apple Developer ID Application certificate found; packaging with local ad-hoc signing."
  export CSC_IDENTITY_AUTO_DISCOVERY=false
  SIGN_ARGS=(
    -c.mac.identity=-
    -c.mac.entitlements=build/entitlements.adhoc.mac.plist
    -c.mac.entitlementsInherit=build/entitlements.adhoc.mac.plist
  )
fi

if compgen -G "dist/*.dmg*" >/dev/null; then
  mv dist/*.dmg* "${KEEP}/"
fi
bunx electron-builder --mac --arm64 ${SIGN_ARGS[@]+"${SIGN_ARGS[@]}"}

# A valid signature does not prove the app can start. Load the framework once.
APP="${ROOT_DIR}/frontend/dist/mac-arm64/Design Insaeit Agent.app"
codesign --verify --deep --strict "${APP}"
ELECTRON_RUN_AS_NODE=1 "${APP}/Contents/MacOS/Design Insaeit Agent" -e 'process.exit(0)'
echo "==> Launch check passed"

# The DMG is what users and the updater install, so verify the app inside it too.
DMG="$(ls -t "${ROOT_DIR}/frontend/dist/"*.dmg | head -n1)"
MOUNT="$(mktemp -d)"
hdiutil attach -nobrowse -readonly -mountpoint "${MOUNT}" "${DMG}" >/dev/null
codesign --verify --deep --strict "${MOUNT}/Design Insaeit Agent.app"
echo "==> DMG signature check passed"

echo "==> Packaged artifacts:"
ls -lh "${ROOT_DIR}/frontend/dist/"
