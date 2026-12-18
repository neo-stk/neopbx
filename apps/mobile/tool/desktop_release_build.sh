#!/usr/bin/env bash
# The desktop app's release build for this system (.github/workflows/desktop-release.yml, #1519):
# the release build with VERSION as the build name and NEOPBX_VERSION, packaged as tool/package_*.sh
# do it, into build/packages. No test key goes into it (tool/ci_desktop_packages.sh builds with one).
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
bash "tool/package_$system.sh" "$version"
ls -l build/packages
