#!/usr/bin/env bash
# The desktop app's release build for this system (.github/workflows/desktop-release.yml, #1519):
# the release build with VERSION as the build name and NEOPBX_VERSION, packaged as tool/package_*.sh
# do it, into build/packages. No test key goes into it (tool/ci_desktop_packages.sh builds with one).
#
#   tool/desktop_release_build.sh <version>      (in apps/mobile)
set -euo pipefail
version=${1:?the version X.Y.Z}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || { echo "desktop_release_build.sh: $version is no version X.Y.Z" >&2; exit 2; }
case "$(uname -s)" in
  Linux) system=linux ;;
  MINGW* | MSYS* | CYGWIN*) system=windows ;;
  Darwin) system=macos ;;
  *) echo "desktop_release_build.sh: no packages for $(uname -s)" >&2; exit 2 ;;
esac
unset NEOPBX_TEST_RELEASE_KEY
# The API client is not in git; the build compiles before its hook has written it
dart run tool/gen_api.dart
flutter build "$system" --release --build-name="$version" --dart-define=NEOPBX_VERSION="$version"
rm -rf build/packages
bash "tool/package_$system.sh" "$version"
ls -l build/packages
