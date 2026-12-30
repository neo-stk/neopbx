#!/usr/bin/env bash
# The disk image of a folder that holds NeoPBX.app, with the link to Applications beside it.
#
#   tool/mac_image.sh <folder> <image.dmg>
set -euo pipefail
folder="${1:?the folder with NeoPBX.app}"
out="${2:?the disk image}"
[ -d "$folder/NeoPBX.app" ] || { echo "mac_image.sh: no NeoPBX.app in $folder" >&2; exit 2; }
ln -sfn /Applications "$folder/Applications"
said="$(mktemp)"
trap 'rm -f "$said"' EXIT
# hdiutil fails now and then while the system still looks at the files just signed
for try in 1 2 3; do
  if hdiutil create -volname NeoPBX -srcfolder "$folder" -ov -format UDZO "$out" >"$said" 2>&1; then
    exit 0
  fi
  echo "mac_image.sh: hdiutil create failed (try $try of 3):" >&2
  cat "$said" >&2
  sleep 10
done
exit 1
