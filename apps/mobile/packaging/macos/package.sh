#!/usr/bin/env bash
# Makes the macOS disk image of the desktop app from a release build
# (flutter build macos --release), on a Mac:
#
#   packaging/macos/package.sh NeoPBX.app VERSION OUT
#
# Writes OUT/neopbx-desktop-VERSION-macos-universal.dmg: the app and a link
# to Applications to drag it to. The app carries package-kind (dmg) in its
# resources, so an update comes as a disk image. The build is signed only
# ad hoc until the owner's Developer ID exists (P60).
set -euo pipefail

app=$(cd "$1" && pwd)
version=$2
mkdir -p "$3"
out=$(cd "$3" && pwd)
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || { echo "package.sh: version X.Y.Z[-pre]" >&2; exit 1; }
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

cp -R "$app" "$work/NeoPBX.app"
printf dmg >"$work/NeoPBX.app/Contents/Resources/package-kind"
# The resources changed: sign the bundle again (ad hoc).
codesign --force --deep --sign - "$work/NeoPBX.app"
ln -s /Applications "$work/Applications"
hdiutil create -quiet -volname NeoPBX -srcfolder "$work" -format UDZO -ov "$out/neopbx-desktop-$version-macos-universal.dmg"
ls -l "$out"
