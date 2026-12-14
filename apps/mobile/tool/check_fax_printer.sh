#!/usr/bin/env bash
set -euo pipefail

dir="${1:?installed program folder}"
program="$dir/neopbx-fax-printer${2:-}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
for size in 48 128 512; do
  test -s "$dir/fax-printer-icons/${size}x${size}.png" || { echo "Missing $size px printer icon" >&2; exit 1; }
done
if ! printf '{}\n' | "$program" run --dir "$work" --manage=false --icons "$dir/fax-printer-icons" |
  grep -E '"port":[0-9]+,.*"token":"[[:alnum:]_-]+"' >/dev/null; then
  echo "The packaged fax printer did not start in $dir" >&2
  exit 1
fi
echo "Fax printer started and stopped in $dir"
