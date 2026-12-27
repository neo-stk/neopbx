#!/usr/bin/env bash
# After the debug APK of CI (a store's build): that its manifest has nothing of the APK we release
# ourselves, and that build's own Kotlin tests, compiled code and manifest (docs/mobile.md, "The APK from
# GitHub").
#
#   tool/check_android_direct.sh      (in apps/mobile)
set -euo pipefail
cd "$(dirname "$0")/.."
only=(REQUEST_INSTALL_PACKAGES UPDATE_PACKAGES_WITHOUT_USER_ACTION FOREGROUND_SERVICE_SPECIAL_USE
  RECEIVE_BOOT_COMPLETED REQUEST_IGNORE_BATTERY_OPTIMIZATIONS EXACT_ALARM StayConnectedService AppUpdateReceiver)
manifest=build/app/intermediates/merged_manifests/debug/processDebugManifest/AndroidManifest.xml
fail() { echo "check_android_direct: $*" >&2; exit 1; }
has() { grep -q "$1" "$manifest"; }

[ -f "$manifest" ] || fail "no merged manifest: build the debug APK first"
for name in "${only[@]}"; do ! has "$name" || fail "a store's build has $name"; done
echo "A store's build has nothing of the APK from GitHub."
(cd android && ./gradlew :app:testDebugUnitTest :app:processDebugManifest -PneopbxDirect=true --no-daemon)
for name in "${only[@]}"; do has "$name" || fail "the APK from GitHub has no $name"; done
echo "The APK from GitHub has its installer and its connection service."
