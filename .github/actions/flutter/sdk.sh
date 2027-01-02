#!/usr/bin/env bash
# Flutter's SDK where subosito/flutter-action looks for it, downloaded here and compared with the sum in
# sums.json: the action itself compares nothing. It then finds the SDK and downloads none.
#
#   sdk.sh sum <version> <system-arch>            prints the archive's pinned SHA-256
#   sdk.sh get <version> <system-arch> <folder>   the SDK in <folder>/flutter, unless it is there already
#
# <system-arch> is the archive's: linux-x64, macos-arm64, macos-x64 or windows-x64.
set -euo pipefail

what="${1:?sum or get}" version="${2:?the version}" system="${3:?the system and processor}"
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
pins="$here/sums.json"
storage="${FLUTTER_SUMS_STORAGE:-https://storage.googleapis.com/flutter_infra_release/releases}"

fail() {
  echo "::error::Flutter's SDK: $*" >&2
  exit 1
}
pin() { jq -er "$1" "$pins" | tr -d '\r'; }

[ "$(pin .version)" = "$version" ] ||
  fail "$pins has the sums of $(pin .version), not of $version. update_sums.py beside it writes them."
sum="$(pin ".archives[\"$system\"].sha256")" || fail "$pins has no archive for $system"
[[ "$sum" =~ ^[0-9a-f]{64}$ ]] || fail "$pins has no SHA-256 for $system"
if [ "$what" = sum ]; then
  printf '%s\n' "$sum"
  exit 0
fi

folder="${4:?the folder}"
if [ ! -x "$folder/flutter/bin/flutter" ]; then
  archive="$(pin ".archives[\"$system\"].archive")"
  # One file in the folder of stable releases, nothing that leads out of it
  [[ "$archive" =~ ^stable/${system%-*}/flutter_[A-Za-z0-9._-]+$ ]] || fail "$pins names no archive of Flutter's for $system: $archive"
  work="$(mktemp -d)"
  trap 'rm -rf "$work"' EXIT
  file="$work/${archive##*/}"
  curl -fsSL --connect-timeout 15 --retry 5 --retry-all-errors -o "$file" "$storage/$archive"
  if command -v sha256sum >/dev/null; then got="$(sha256sum <"$file")"; else got="$(shasum -a 256 <"$file")"; fi
  got="${got%% *}"
  [ "$got" = "$sum" ] || fail "$archive has the SHA-256 $got, not $sum. Nothing of it was unpacked."
  mkdir -p "$folder"
  case "$file" in
    *.zip) unzip -q -o "$file" -d "$folder" ;;
    *) tar -xf "$file" -C "$folder" ;;
  esac
  echo "Flutter $version for $system: $archive, SHA-256 as pinned"
fi
# The engine that goes into the packages comes with the SDK; Android's is pinned by the same name
engine="$(tr -d '\r\n' <"$folder/flutter/bin/internal/engine.version")"
[ "$engine" = "$(pin .engine)" ] || fail "its engine is $engine, not $(pin .engine)"
