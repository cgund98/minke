#!/usr/bin/env bash
# Builds the default image for VMs with Docker, and loads it into microsandbox, which has a
# store of its own and does not see Docker's images. For work on the image: without this, Minke
# pulls it from its registry.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
home="${MINKE_MICROSANDBOX_HOME:-$HOME/.minke/microsandbox}"
msb=("$home"/runtime/*/msb)
# The tag is in one place.
image="$(sed -n 's/^    image: \(.*minke-vm-agent:.*\)$/\1/p' "$root/resources/docker/compose.yaml")"
docker build --pull=false --tag "$image" --file "$root/resources/docker/vm-agent.Dockerfile" "$root/resources/docker"
docker save "$image" | env -i HOME="$home" MSB_HOME="$home" PATH=/usr/bin:/bin "${msb[${#msb[@]}-1]}" load --quiet --tag "$image"
echo "loaded $image for VMs"
