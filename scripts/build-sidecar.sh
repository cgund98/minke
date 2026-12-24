#!/usr/bin/env bash
# Builds minke-api where Tauri looks for it: binaries/minke-api-<target triple>.
# Tauri sets TAURI_ENV_TARGET_TRIPLE when it runs this for a build.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
tauri="$root/frontend/src-tauri"
triple="${TAURI_ENV_TARGET_TRIPLE:-$(cd "$tauri" && rustc --print host-tuple)}"
version="$(sed -n 's/^ *"version": *"\(.*\)".*/\1/p' "$root/frontend/package.json" | head -n 1)"

case "$triple" in
  aarch64-*) arch=arm64 ;;
  x86_64-*) arch=amd64 ;;
  *) echo "build-sidecar: unsupported target $triple" >&2; exit 1 ;;
esac
case "$triple" in
  *-apple-darwin) os=darwin ;;
  *-linux-*) os=linux ;;
  *) echo "build-sidecar: unsupported target $triple" >&2; exit 1 ;;
esac

"$root/scripts/build-guest.sh"
mkdir -p "$tauri/binaries"
cd "$root/backend"
CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
  -ldflags "-s -w -X main.version=$version" \
  -o "$tauri/binaries/minke-api-$triple" ./cmd/minke-api
echo "built minke-api $version for $triple"
