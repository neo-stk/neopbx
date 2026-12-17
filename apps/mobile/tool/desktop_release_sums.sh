#!/usr/bin/env bash
# The SHA-256 of each file in a folder, one "<sum>  <name>" line per file in name order, the same on
# Linux, macOS and Windows (whose sha256sum marks binary files with "*"). Each desktop release build job
# prints its packages' sums this way, and the sign job compares them with what it downloaded
# (tool/desktop_release_check.sh, .github/workflows/desktop-release.yml, #1519).
#
#   tool/desktop_release_sums.sh <folder>
set -euo pipefail
dir=${1:?the folder}
cd "$dir"
sum() {
  if command -v sha256sum >/dev/null; then sha256sum -b -- "$1"; else shasum -a 256 -b -- "$1"; fi
}
find . -mindepth 1 -maxdepth 1 -type f | sed 's|^\./||' | LC_ALL=C sort | while IFS= read -r name; do
  printf '%s  %s\n' "$(sum "$name" | cut -d' ' -f1)" "$name"
done
