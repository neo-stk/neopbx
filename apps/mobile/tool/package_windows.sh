#!/usr/bin/env bash
# Packages the Windows build of the desktop app as an installer for one
# person (NSIS, windows/packaging/neopbx.nsi) and an MSI for roll-out (WiX 5,
# windows/packaging/neopbx.wxs) in build/packages/ (docs/mobile.md,
# "Packages"). Usage, in Git Bash from apps/mobile, after `flutter build
# windows --release --build-name=<version> --dart-define=NEOPBX_VERSION=<version>`:
#
#   tool/package_windows.sh <version>
#
# makensis (MAKENSIS, on PATH or in NSIS's folder) and wix (on PATH) make them.
set -euo pipefail

version="${1:?version, such as 0.0.284}"
# X.Y.Z, or X.Y.Z-rc.N for a release candidate: the files carry it, each package format its own
# form of it (base: X.Y.Z)
if ! [[ "$version" =~ ^([0-9]+\.[0-9]+\.[0-9]+)(-rc\.([0-9]+))?$ ]]; then
  echo "package_windows.sh: the version is X.Y.Z or X.Y.Z-rc.N, not $version" >&2
  exit 2
fi
base="${BASH_REMATCH[1]}"
cd "$(dirname "$0")/.."
# What Flutter builds for is this computer's processor
arch="$(bash tool/windows_arch.sh)"
build="$PWD/build/windows/$arch/runner/Release"
if [ ! -f "$build/neopbx.exe" ]; then
  echo "package_windows.sh: no release build in $build" >&2
  exit 1
fi
# The fax printer program of this commit next to the app (docs/desktop-fax.md)
NEOPBX_VERSION="$version" bash tool/fax_printer.sh "$build" windows
# Microsoft's runtime for ARM64 brings one library that is for x64 programs in emulation only
[ "$arch" != arm64 ] || rm -f "$build/vcruntime140_1.dll"
bash tool/windows_native.sh "$build" "$arch"
out="$PWD/build/packages"
mkdir -p "$out"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

makensis="${MAKENSIS:-}"
if [ -z "$makensis" ]; then
  if command -v makensis >/dev/null; then
    makensis=makensis
  else
    makensis="/c/Program Files (x86)/NSIS/makensis.exe"
  fi
fi

win() { cygpath -w "$1"; }

# The installer for one person. Options with - so Git Bash leaves them alone.
(cd windows/packaging && "$makensis" -V2 -DVERSION="$version" -DNUMERIC="$base" -DBUILD="$(win "$build")" \
  -DOUT="$(win "$out/neopbx-desktop-$version-windows-$arch.exe")" neopbx.nsi)

# The MSI, with its package-kind file from a folder of its own. Windows Installer takes numbers only: a
# candidate is X.Y.Z too, and the release of the same X.Y.Z replaces it (AllowSameVersionUpgrades).
mkdir -p "$work/kind"
printf 'msi\r\n' >"$work/kind/package-kind"
(cd windows/packaging && wix build -arch "$arch" -d Version="$base" -d Build="$(win "$build")" \
  -d Kind="$(win "$work/kind")" -o "$(win "$out/neopbx-desktop-$version-windows-$arch.msi")" neopbx.wxs)
rm -f "$out"/*.wixpdb
ls -l "$out"
