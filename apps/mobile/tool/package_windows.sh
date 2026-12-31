#!/usr/bin/env bash
# Packages the Windows build of the desktop app as an installer for one
# person (NSIS, windows/packaging/neopbx.nsi) and an MSI for roll-out (WiX 5,
# windows/packaging/neopbx.wxs) in build/packages/ (docs/mobile.md,
# "Packages"). Usage, in Git Bash from apps/mobile, after `flutter build
# windows --release --build-name=<version> --dart-define=NEOPBX_VERSION=<version>`:
#
#   tool/package_windows.sh <version>
#
# A release signs the programs before they are packed, in another job (.github/workflows/desktop-release.yml),
# so its parts can be called one by one:
#
#   tool/package_windows.sh files <version> <folder>
#       the build's programs as they go into the packages
#   tool/package_windows.sh uninstaller <version> <folder> <uninstall.exe>
#       the installer's uninstaller, which NSIS makes itself
#   tool/package_windows.sh pack <version> <folder> <x64|arm64> <out> [<uninstall.exe>]
#       both packages from that folder, with that uninstaller in the installer
#
# makensis (MAKENSIS, on PATH or in NSIS's folder) and wix (on PATH) make them.
set -euo pipefail

part=all
case "${1:-}" in files | uninstaller | pack) part="$1"; shift ;; esac
version="${1:?version, such as 0.0.284}"
# X.Y.Z, or X.Y.Z-rc.N for a release candidate: the files carry it, each package format its own
# form of it (base: X.Y.Z)
if ! [[ "$version" =~ ^([0-9]+\.[0-9]+\.[0-9]+)(-rc\.([0-9]+))?$ ]]; then
  echo "package_windows.sh: the version is X.Y.Z or X.Y.Z-rc.N, not $version" >&2
  exit 2
fi
base="${BASH_REMATCH[1]}"
here="$PWD"
at() { case "$1" in /* | ?:*) printf '%s\n' "$1" ;; *) printf '%s\n' "$here/$1" ;; esac; }
cd "$(dirname "$0")/.."
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

win() { cygpath -w "$1"; }

nsis() {
  local makensis="${MAKENSIS:-}"
  if [ -z "$makensis" ]; then
    if command -v makensis >/dev/null; then
      makensis=makensis
    else
      makensis="/c/Program Files (x86)/NSIS/makensis.exe"
    fi
  fi
  # Options with - so Git Bash leaves them alone
  (cd windows/packaging && "$makensis" -V2 -DVERSION="$version" -DNUMERIC="$base" "$@" neopbx.nsi)
}

# The programs of this computer's build in $1
files() {
  local arch build
  # What Flutter builds for is this computer's processor
  arch="$(bash tool/windows_arch.sh)"
  build="$PWD/build/windows/$arch/runner/Release"
  if [ ! -f "$build/neopbx.exe" ]; then
    echo "package_windows.sh: no release build in $build" >&2
    exit 1
  fi
  mkdir -p "$1"
  cp -R "$build/." "$1/"
  # The runner's own test program stays out
  rm -f "$1/desktop_sound_test.exe"
  # The fax printer program of this commit next to the app (docs/desktop-fax.md)
  NEOPBX_VERSION="$version" bash tool/fax_printer.sh "$1" windows
  # Microsoft's runtime for ARM64 brings one library that is for x64 programs in emulation only
  [ "$arch" != arm64 ] || rm -f "$1/vcruntime140_1.dll"
  bash tool/windows_native.sh "$1" "$arch"
}

pack() {
  local from="$1" arch="$2" out="$3" uninstaller="${4:-}" with=()
  bash tool/windows_native.sh "$from" "$arch"
  mkdir -p "$out"
  # The installer for one person
  [ -z "$uninstaller" ] || with=(-DUNINSTALLER="$(win "$uninstaller")")
  nsis -DBUILD="$(win "$from")" -DOUT="$(win "$out/neopbx-desktop-$version-windows-$arch.exe")" "${with[@]}"
  # The MSI, with its package-kind file from a folder of its own. Windows Installer takes numbers only: a
  # candidate is X.Y.Z too, and the release of the same X.Y.Z replaces it (AllowSameVersionUpgrades).
  mkdir -p "$work/kind"
  printf 'msi\r\n' >"$work/kind/package-kind"
  (cd windows/packaging && wix build -arch "$arch" -d Version="$base" -d Build="$(win "$from")" \
    -d Kind="$(win "$work/kind")" -o "$(win "$out/neopbx-desktop-$version-windows-$arch.msi")" neopbx.wxs)
  rm -f "$out"/*.wixpdb
  ls -l "$out"
}

case "$part" in
  files) files "$(at "${2:?the folder}")" ;;
  uninstaller)
    to="$(at "${3:?the uninstaller}")"
    mkdir -p "$(dirname "$to")"
    nsis -DBUILD="$(win "$(at "${2:?the folder}")")" -DOUT="$(win "$work/installer.exe")" -DUNINSTALLER_TO="$(win "$to")"
    ;;
  pack)
    pack "$(at "${2:?the folder}")" "${3:?x64 or arm64}" "$(at "${4:?where the packages go}")" "${5:+$(at "$5")}"
    ;;
  all)
    files "$work/files"
    pack "$work/files" "$(bash tool/windows_arch.sh)" "$PWD/build/packages"
    ;;
esac
