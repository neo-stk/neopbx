#!/usr/bin/env bash
# The desktop release's sign job checks each build job's packages before anything is signed (#1519):
#
#   SUMS="<the build job's sums>" NAMES="<releasesign desktop-names -os PART>" \
#     tool/desktop_release_check.sh <folder> <part>
#
# - the folder holds plain files only, and exactly the names of that system's full set: a build job
#   cannot add or replace another system's package;
# - each file has the SHA-256 its build job printed as its output (tool/desktop_release_sums.sh), so
#   what is signed is what that job made, byte for byte.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
dir=${1:?usage: SUMS=... NAMES=... desktop_release_check.sh FOLDER PART}
part=${2:?usage: SUMS=... NAMES=... desktop_release_check.sh FOLDER PART}

fail() {
  printf 'desktop_release_check: %s\n' "$*" >&2
  exit 1
}

[ -n "${SUMS:-}" ] || fail "the $part build job printed no sums, so nothing can be checked."
[ -n "${NAMES:-}" ] || fail "no names of the $part packages to check against."
others=$(find "$dir" -mindepth 1 ! -type f)
[ -z "$others" ] || fail "the $part packages hold something other than files: $others"
have=$(find "$dir" -mindepth 1 -type f | sed "s|^$dir/||" | LC_ALL=C sort)
want=$(printf '%s\n' "$NAMES" | LC_ALL=C sort)
if [ "$have" != "$want" ]; then
  diff <(printf '%s\n' "$want") <(printf '%s\n' "$have") >&2 || true
  fail "the $part packages are not the $part set."
fi
got=$(bash "$here/desktop_release_sums.sh" "$dir")
if [ "$got" != "$SUMS" ]; then
  diff <(printf '%s\n' "$SUMS") <(printf '%s\n' "$got") >&2 || true
  fail "the $part packages are not the ones its build job made."
fi
echo "desktop_release_check: the $part packages are its build job's, byte for byte"
