#!/usr/bin/env bash
# Fetches microsandbox, which runs VMs for sandboxes, to ~/.minke/microsandbox/runtime/. The
# API looks there, and never downloads a program itself. The checksums are ours: a list from
# the same place as the archive would only prove that the download was complete.
set -euo pipefail

# Also in backend/internal/adapters/microsandbox/program.go, with the checksums of the files.
version=0.8.7
case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) name=darwin-aarch64 sum=1956b5435c507b37953a03042d4ef9b82a9874a7016432a893552cd927f8a37f ;;
  Linux-aarch64) name=linux-aarch64 sum=32df073f60645ba4be28b10beac30b47b6ea2d1511d42064efc9a49cdf7ead6d ;;
  Linux-x86_64) name=linux-x86_64 sum=7a7b6914f58bc0806585b128ce99b26088b2572a42be87531ef4424281b42572 ;;
  *) echo "fetch-microsandbox: this computer cannot run VMs with it" >&2; exit 1 ;;
esac

home="${MINKE_MICROSANDBOX_HOME:-$HOME/.minke/microsandbox}"
target="$home/runtime/$version"
# msb and the kernel of the VMs, whose name has more in it.
is_complete() { [ -x "$1/msb" ] && compgen -G "$1/libkrunfw*" > /dev/null; }
if is_complete "$target"; then
  echo "microsandbox $version is there: $target"
  exit 0
fi
mkdir -p -m 700 "$home"
mkdir -p "$home/runtime"
passing="$(mktemp -d "$home/runtime/.fetch.XXXXXX")"
trap 'rm -rf "$passing"' EXIT
curl -fsSL --proto '=https' -o "$passing/archive.tar.gz" \
  "https://github.com/superradcompany/microsandbox/releases/download/v$version/microsandbox-$name.tar.gz"
echo "$sum  $passing/archive.tar.gz" | shasum -a 256 -c - > /dev/null \
  || { echo "fetch-microsandbox: the archive is not the one that was checked" >&2; exit 1; }
mkdir "$passing/files"
tar -xzf "$passing/archive.tar.gz" -C "$passing/files"
is_complete "$passing/files" || { echo "fetch-microsandbox: the archive lacks a file" >&2; exit 1; }
if [ -e "$target" ]; then # Something is missing. What is there goes with $passing.
  mv "$target" "$passing/incomplete"
fi
mv "$passing/files" "$target"
echo "fetched microsandbox $version to $target"
