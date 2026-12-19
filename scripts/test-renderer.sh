#!/bin/bash
# Exercise the video renderer without registering a wallpaper extension.
set -euo pipefail
if [[ $# != 2 ]]; then
  echo "Usage: $0 <short video A> <short video B>" >&2
  exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd)"
sources=()
for file in "$root"/LoopwallExtension/*.swift; do
  case "${file##*/}" in LoopwallExtension.swift|Logging.swift) continue ;; esac
  sources+=("$file")
done
mkdir -p "$root/build/tests"
swiftc -swift-version 6 -O -whole-module-optimization \
  -import-objc-header "$root/LoopwallExtension/WallpaperExtension-Bridging-Header.h" \
  "${sources[@]}" "$root/tests/renderer.swift" -o "$root/build/tests/renderer"
"$root/build/tests/renderer" "$1" "$2"
