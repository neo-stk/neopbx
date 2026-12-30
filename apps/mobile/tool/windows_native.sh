#!/usr/bin/env bash
# Every program and library in a folder is built for one processor: nothing of the app runs in emulation,
# and no x64 library is left for an ARM program to fail on.
#
#   tool/windows_native.sh <folder> x64|arm64
set -euo pipefail

dir="${1:?the folder}"
case "${2:?x64 or arm64}" in
  x64) want=8664 ;;
  arm64) want=aa64 ;;
  *) echo "windows_native.sh: x64 or arm64, not $2" >&2; exit 2 ;;
esac
n=0
wrong=""
while IFS= read -r -d '' file; do
  # The file's header says where the program's header is, and that one names the machine
  at=$(od -An -tu4 -j 60 -N 4 "$file" | tr -d ' ')
  machine=$(od -An -tx2 -j "$((at + 4))" -N 2 "$file" | tr -d ' ')
  n=$((n + 1))
  [ "$machine" = "$want" ] || wrong+="  ${file#"$dir"/}: 0x$machine"$'\n'
done < <(find "$dir" -type f \( -iname '*.exe' -o -iname '*.dll' \) -print0)
[ "$n" -gt 0 ] || { echo "windows_native.sh: no programs in $dir" >&2; exit 1; }
if [ -n "$wrong" ]; then
  printf 'windows_native.sh: not built for %s:\n%s' "$2" "$wrong" >&2
  exit 1
fi
echo "$n programs and libraries, all built for $2"
