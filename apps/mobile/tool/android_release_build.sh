#!/usr/bin/env bash
# The Android package a release comes with (.github/workflows/desktop-release.yml, docs/mobile.md,
# "The APK from GitHub"): the build that updates itself and stays connected without push, UNSIGNED.
# The signing job signs it; no key is in reach here.
#
#   tool/android_release_build.sh <version> <version code> <apk> [android-arm64]     (in apps/mobile)
#
# The last argument is Flutter's target platform: android-x64 for an emulator.
set -euo pipefail
version=${1:?the version X.Y.Z or X.Y.Z-rc.N}
code=${2:?the version code (releasesign android-info)}
apk=${3:?the file to write}
platform=${4:-android-arm64}
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ && "$code" =~ ^[0-9]+$ ]] ||
  { echo "android_release_build.sh: $version ($code) is no version X.Y.Z or X.Y.Z-rc.N with its code" >&2; exit 2; }
[ ! -e android/key.properties ] || { echo "android_release_build.sh: android/key.properties would sign this build" >&2; exit 2; }
# The API client is not in git; the build compiles before its hook has written it
dart run tool/gen_api.dart
flutter build apk --release --target-platform "$platform" --build-name="$version" --build-number="$code" \
  --dart-define=NEOPBX_VERSION="$version" --dart-define=NEOPBX_DIRECT=true --android-project-arg=neopbxDirect=true
cp build/app/outputs/flutter-apk/app-release.apk "$apk"
ls -l "$apk"
