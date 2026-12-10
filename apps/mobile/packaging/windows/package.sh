#!/usr/bin/env bash
# Makes the Windows packages of the desktop app from a release folder
# (flutter build windows --release), on a Windows runner with NSIS and WiX 5:
#
#   packaging/windows/package.sh RELEASE VERSION OUT
#
# Writes into OUT: neopbx-desktop-VERSION-windows-x64-setup.exe (for one
# person) and neopbx-desktop-VERSION-windows-x64.msi (for every person on
# the computer, with SERVER=).
set -euo pipefail

release=$(cygpath -w "$(realpath "$1")")
version=$2
mkdir -p "$3"
out=$(cygpath -w "$(realpath "$3")")
here=$(cd "$(dirname "$0")" && pwd)
icon=$(cygpath -w "$here/../../windows/runner/resources/app_icon.ico")
[[ $version =~ ^([0-9]+\.[0-9]+\.[0-9]+)(-[0-9A-Za-z.]+)?$ ]] || { echo "package.sh: version X.Y.Z[-pre]" >&2; exit 1; }
numbers=${BASH_REMATCH[1]}

makensis=${MAKENSIS:-makensis}
"$makensis" -V2 "-DBUNDLE=$release" "-DICON=$icon" "-DVERSION=$version" "-DVERSION_NUMBERS=$numbers" \
  "-DOUT=$out\\neopbx-desktop-$version-windows-x64-setup.exe" "$(cygpath -w "$here/neopbx.nsi")"

kind=$(mktemp -d)/package-kind
printf msi >"$kind"
wix build "$(cygpath -w "$here/neopbx.wxs")" -arch x64 \
  -d "Bundle=$release" -d "VersionNumbers=$numbers" -d "Icon=$icon" -d "KindFile=$(cygpath -w "$kind")" \
  -o "$out\\neopbx-desktop-$version-windows-x64.msi"
ls -l "$3"
