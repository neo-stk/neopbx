#!/usr/bin/env bash
# The desktop app's release build for this system (.github/workflows/desktop-release.yml, #1519):
# the release build with VERSION as the build name and NEOPBX_VERSION, packaged as tool/package_*.sh
# do it, into build/packages. No test key goes into it: tool/ci_desktop_packages.sh builds with
# one, and the fax printer program made here is asked whether it carries one.
# On Windows build/packages gets the programs alone, as one archive: they are signed before they are packed,
# in the job windows-sign.
#
#   tool/desktop_release_build.sh <version>      (in apps/mobile)
set -euo pipefail
version=${1:?the version X.Y.Z or X.Y.Z-rc.N}
[[ "$version" =~ ^([0-9]+\.[0-9]+\.[0-9]+)(-rc\.[0-9]+)?$ ]] || { echo "desktop_release_build.sh: $version is no version X.Y.Z or X.Y.Z-rc.N" >&2; exit 2; }
# The build's own version numbers are X.Y.Z; the app knows the whole version, a candidate's too
base="${BASH_REMATCH[1]}"
case "$(uname -s)" in
  Linux) system=linux ;;
  MINGW* | MSYS* | CYGWIN*) system=windows ;;
  Darwin) system=macos ;;
  *) echo "desktop_release_build.sh: no packages for $(uname -s)" >&2; exit 2 ;;
esac
# The API client is not in git; the build compiles before its hook has written it
dart run tool/gen_api.dart
flutter build "$system" --release --build-name="$base" --dart-define=NEOPBX_VERSION="$version"
rm -rf build/packages
if [ "$system" = windows ]; then
  files="$(mktemp -d)"
  bash tool/package_windows.sh files "$version" "$files"
  mkdir -p build/packages
  helper="$files/neopbx-fax-printer.exe"
  tar -C "$files" -czf "build/packages/neopbx-desktop-$version-windows-$(bash tool/windows_arch.sh)-files.tar.gz" .
else
  bash "tool/package_$system.sh" "$version"
  helper="$(echo build/linux/*/release/bundle/neopbx-fax-printer)"
fi
if [ "$system" = macos ]; then
  image="$(mktemp -d)"
  hdiutil attach -nobrowse -readonly -noautoopen -mountpoint "$image" "build/packages/neopbx-desktop-$version-macos-universal.dmg" >/dev/null
  trap 'hdiutil detach "$image" -force >/dev/null' EXIT
  helper="$image/NeoPBX.app/Contents/MacOS/neopbx-fax-printer"
fi
"$helper" release-build || { echo "::error::desktop_release_build.sh: $helper is no release build" >&2; exit 1; }
ls -l build/packages
