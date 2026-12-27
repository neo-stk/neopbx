#!/usr/bin/env bash
# Packages the macOS build of the desktop app as a disk image in
# build/packages/ (docs/mobile.md, "Packages"): NeoPBX.app with its
# package-kind file next to the program, signed again for this computer only
# (ad hoc, no developer ID), beside a link to Applications. Usage, from
# apps/mobile, after `flutter build macos --release --build-name=<version>
# --dart-define=NEOPBX_VERSION=<version>`:
#
#   tool/package_macos.sh <version>
set -euo pipefail

version="${1:?version, such as 0.0.284}"
# X.Y.Z, or X.Y.Z-rc.N for a release candidate: the files carry it, each package format its own
# form of it (base: X.Y.Z)
if ! [[ "$version" =~ ^([0-9]+\.[0-9]+\.[0-9]+)(-rc\.([0-9]+))?$ ]]; then
  echo "package_macos.sh: the version is X.Y.Z or X.Y.Z-rc.N, not $version" >&2
  exit 2
fi
cd "$(dirname "$0")/.."
app=build/macos/Build/Products/Release/NeoPBX.app
if [ ! -x "$app/Contents/MacOS/NeoPBX" ]; then
  echo "package_macos.sh: no release build in $app" >&2
  exit 1
fi
out="$PWD/build/packages"
mkdir -p "$out"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

mkdir -p "$work/image"
cp -R "$app" "$work/image/NeoPBX.app"
# Which package this is, for the updater; the bundle's seal then covers it.
printf 'dmg\n' >"$work/image/NeoPBX.app/Contents/MacOS/package-kind"
# The fax printer program of this commit next to the app (docs/desktop-fax.md)
bash tool/fax_printer.sh "$work/image/NeoPBX.app/Contents/MacOS" macos
codesign --force --deep --sign - "$work/image/NeoPBX.app"
ln -s /Applications "$work/image/Applications"
# hdiutil fails now and then while the system still looks at the files just signed
for try in 1 2 3; do
  if hdiutil create -volname NeoPBX -srcfolder "$work/image" -ov -format UDZO \
    "$out/neopbx-desktop-$version-macos-universal.dmg" >"$work/hdiutil.out" 2>&1; then
    break
  fi
  echo "package_macos.sh: hdiutil create failed (attempt $try of 3):" >&2
  cat "$work/hdiutil.out" >&2
  [ "$try" -lt 3 ] || exit 1
  sleep 10
done
ls -l "$out"
