#!/usr/bin/env bash
# Packs the WordPress plugin: pack.sh <version> <folder> writes
# neopbx-live-chat-<version>.zip there, with the version in the plugin's
# header and readme. The same sources give the same file.
set -euo pipefail
version=${1:?version} out=$(cd "${2:?folder}" && pwd)
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp -R "$here/neopbx-live-chat" "$work/"
cp "$here/../../LICENSE" "$work/neopbx-live-chat/LICENSE.txt"
cd "$work"
sed -i "s/^\( \* Version: *\)0\.0\.0$/\1$version/" neopbx-live-chat/neopbx-live-chat.php
sed -i "s/^Stable tag: 0\.0\.0$/Stable tag: $version/" neopbx-live-chat/readme.txt
grep -q "Version: *$version\$" neopbx-live-chat/neopbx-live-chat.php
grep -qx "Stable tag: $version" neopbx-live-chat/readme.txt
find . -exec touch -d '2026-01-01T00:00:00Z' {} +
rm -f "$out/neopbx-live-chat-$version.zip"
find neopbx-live-chat -type f | LC_ALL=C sort | TZ=UTC zip -X -9 -q "$out/neopbx-live-chat-$version.zip" -@
