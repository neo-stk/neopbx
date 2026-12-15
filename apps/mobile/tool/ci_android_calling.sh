#!/usr/bin/env bash
# Runs the Android emulator calling integration test against a seeded NeoPBX
# server, real Asterisk 24 and phonefarm. Expected to run inside
# reactivecircus/android-emulator-runner after PulseAudio, NeoPBX and Asterisk
# are started.
set -euo pipefail

repo_root="$(cd "$(dirname "$0")/../../.." && pwd)"
mobile_dir="$repo_root/apps/mobile"

if [ -z "${NEOPBX_URL:-}" ] || [ -z "${NEOPBX_PORT:-}" ] || [ -z "${NEOPBX_PASSWORD:-}" ]; then
  echo "ci_android_calling.sh: NEOPBX_URL, NEOPBX_PORT and NEOPBX_PASSWORD are required" >&2
  exit 2
fi

echo "=== Configuring emulator audio and permissions ==="
(timeout 90 adb shell am wait-for-broadcast-idle || true)
echo "=== Keep calls on emulator Wi-Fi when Android drops the temporary cellular network ==="
adb shell svc wifi enable
adb shell svc data disable
# Wi-Fi may still be connecting: without a route the app's first request to
# the host fails with "Network is unreachable" (#1728)
"$repo_root/.github/emulator/route.sh" 10.0.2.2 60
adb reverse "tcp:${NEOPBX_PORT}" "tcp:${NEOPBX_PORT}"
adb emu avd hostmicon || true
adb shell settings put system sound_effects_enabled 0 || true
adb shell settings put system dtmf_tone 0 || true
adb shell cmd audio set-ringer-mode SILENT >/dev/null 2>&1 || true
for _ in $(seq 1 15); do
  adb shell cmd media_session volume --stream 0 --adj raise >/dev/null 2>&1 || true
  adb shell cmd media_session volume --stream 3 --adj raise >/dev/null 2>&1 || true
  # The ring (stream 2) is heard once a step sets the ringer to normal.
  adb shell cmd media_session volume --stream 2 --adj raise >/dev/null 2>&1 || true
done

echo "=== PulseAudio state ==="
pactl info || true
pactl list short sinks || true
pactl list short sources || true
pactl list short sink-inputs || true
pactl list short source-outputs || true

driver_script="$(mktemp /tmp/neopbx-android-driver-XXXXXX.sh)"
cleanup() {
  local rc=$?
  rm -f "$driver_script"
  if [ "$rc" -ne 0 ]; then
    echo "=== PulseAudio streams on failure ===" >&2
    pactl list short sink-inputs >&2 || true
    pactl list short source-outputs >&2 || true
    echo "=== Android logcat (filtered calling/audio + tail) ===" >&2
    adb logcat -d | grep -E "flutter|WebRTC|AudioRecord|AudioTrack|Telecom|neopbx|ActivityManager.*(Foreground|neopbx)|AppOps" | tail -n 200 >&2 || true
    echo "=== dumpsys audio (communication) ===" >&2
    adb shell dumpsys audio | grep -iE "communication|mode owner|setMode|focus" | tail -n 40 >&2 || true
    echo "=== Android logcat (raw tail 60) ===" >&2
    adb logcat -d -t 60 >&2 || true
  fi
  exit "$rc"
}
trap cleanup EXIT

control_port="${CALL_ENGINE_CONTROL_PORT:-18954}"

cd "$mobile_dir"
# The API client is not in git; flutter build compiles before its hook has
# written it, so write it first (docs/mobile.md)
dart run tool/gen_api.dart
echo "=== Building debug integration test APK ==="
flutter build apk --debug \
  -t integration_test/calling_test.dart \
  --dart-define=NEOPBX_ALLOW_HTTP=true \
  --dart-define=NEOPBX_TEST_PURE_TONES=true \
  --dart-define="NEOPBX_TEST_URL=http://127.0.0.1:${NEOPBX_PORT}" \
  --dart-define="NEOPBX_TEST_PASSWORD=${NEOPBX_PASSWORD}" \
  --dart-define="NEOPBX_CONTROL_URL=http://10.0.2.2:${control_port}"

echo "=== Installing APK with runtime permissions granted ==="
adb install -r -g build/app/outputs/flutter-apk/app-debug.apk
adb shell pm grant org.neopbx.app android.permission.RECORD_AUDIO || true
adb shell pm grant org.neopbx.app android.permission.POST_NOTIFICATIONS || true
adb shell pm grant org.neopbx.app android.permission.BLUETOOTH_CONNECT || true
# A side-loaded app on Android 14 may lose the full-screen incoming call
# screen; a phone app from the store has it (docs/mobile-telecom.md).
adb shell appops set org.neopbx.app USE_FULL_SCREEN_INTENT allow || true
# The emulator's lock screen is a swipe; it shows when the screen goes off.
adb shell locksettings set-disabled false >/dev/null 2>&1 || true

# The app's icon as the launcher draws it, kept with the calling screenshots:
# the list of all apps and the system's page about the app.
echo "=== The app's icon on the launcher ==="
shots="$mobile_dir/build/screenshots"
mkdir -p "$shots"
(
  adb shell input keyevent KEYCODE_HOME
  sleep 2
  adb shell input swipe 540 2000 540 700 300
  sleep 3
  adb exec-out screencap -p >"$shots/app-icon-all-apps.png"
  adb shell am start -a android.settings.APPLICATION_DETAILS_SETTINGS -d package:org.neopbx.app
  sleep 3
  adb exec-out screencap -p >"$shots/app-icon-app-info.png"
  adb shell input keyevent KEYCODE_HOME
) || true

cat >"$driver_script" <<'DRIVER'
#!/usr/bin/env bash
set -euo pipefail
cd "$MOBILE_DIR"

(timeout 60 adb shell am wait-for-broadcast-idle || true)
adb reverse "tcp:${NEOPBX_PORT}" "tcp:${NEOPBX_PORT}"
"$REPO_ROOT/.github/emulator/route.sh" 10.0.2.2 60

echo "=== Running calling_test.dart on Android emulator ==="
flutter drive \
  --driver=test_driver/integration_test.dart \
  --target=integration_test/calling_test.dart \
  --use-application-binary=build/app/outputs/flutter-apk/app-debug.apk
DRIVER
chmod +x "$driver_script"

export MOBILE_DIR="$mobile_dir"
export REPO_ROOT="$repo_root"
export NEOPBX_PORT
export NEOPBX_SIP_ADDR="${NEOPBX_SIP_ADDR:-127.0.0.1:5060}"
export CALL_ENGINE_CONTROL_LISTEN="0.0.0.0:${control_port}"
export CALL_ENGINE_DRIVER_CMD="bash '$driver_script'"
# Audio through the emulator drops blocks and wobbles; the checks know its
# pattern (emulator.go in the harness, #853)
export CALL_ENGINE_EMULATOR_AUDIO=1
# What each party heard at the audio checks, kept with the screenshots
export CALL_ENGINE_AUDIO_DIR="$mobile_dir/build/screenshots/audio"

cd "$repo_root/apps/mobile/packages/call_engine/tool/asterisk_test"
go run .
