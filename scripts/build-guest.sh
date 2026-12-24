#!/usr/bin/env bash
# Builds minke-guest, Minke's helper inside sandboxes, for both architectures. The API
# embeds the files, so this comes before each build of the API. Go's cache makes a
# repeated run fast.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root/backend"
for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -buildvcs=false -ldflags "-s -w" \
    -o "internal/adapters/guest/programs/minke-guest-$arch" ./cmd/minke-guest
done
