#!/usr/bin/env bash
# The desktop app's calls with sound on a runner without Docker
# (integration_test/desktop_standin_calls_test.dart): the calling harness stands in for the phone system.
#
#   tool/ci_desktop_standin_calls.sh linux|macos|windows
#
# What feeds the app's microphone and records what it plays (openSound in
# packages/call_engine/tool/asterisk_test) is set here: on macOS two virtual devices, on Windows one. On
# Linux whoever calls this sets CALL_ENGINE_MIC_CMD and CALL_ENGINE_SPEAKER_CMD.
set -euo pipefail

device="${1:?linux, macos or windows}"
cd "$(dirname "$0")/.."
mobile="$PWD"
port=3399
sip=127.0.0.1:3398

if [ "$device" = macos ]; then
  bash tool/mac_sound_devices.sh
  # The app hears BlackHole 2ch and plays on BlackHole 16ch, the system's defaults
  SwitchAudioSource -t input -s 'BlackHole 2ch'
  SwitchAudioSource -t output -s 'BlackHole 16ch'
  into=$(ffmpeg -hide_banner -f lavfi -i anullsrc -t 0 -f audiotoolbox -list_devices true - 2>&1 |
    sed -n 's/.*\[ *\([0-9]*\)\].*BlackHole 2ch.*/\1/p' | head -1)
  [ -n "$into" ] || { echo "ci_desktop_standin_calls.sh: ffmpeg does not list BlackHole 2ch" >&2; exit 1; }
  pcm='-f s16le -ar 48000 -ac 1'
  export CALL_ENGINE_MIC_CMD="ffmpeg -hide_banner -loglevel error -fflags nobuffer $pcm -i pipe:0 -f audiotoolbox -audio_device_index $into -"
  export CALL_ENGINE_SPEAKER_CMD="ffmpeg -hide_banner -loglevel error -nostdin -fflags nobuffer -f avfoundation -i ':BlackHole 16ch' $pcm -flush_packets 1 pipe:1"
fi
if [ "$device" = windows ]; then
  pwsh -NoProfile -File tool/windows_sound_devices.ps1
  export CALL_ENGINE_MIC_DEVICE='Speakers (VB' CALL_ENGINE_SPEAKER_DEVICE='CABLE Output (VB'
  (cd packages/call_engine/tool/asterisk_test && go test -count=1 -run TestTheCableIsHeard .)
  bash tool/fax_printer.sh "build/windows/$(bash tool/windows_arch.sh)/runner/Debug" windows
fi
if [ "$device" = linux ]; then
  XDG_DATA_HOME="$(mktemp -d)" XDG_CONFIG_HOME="$(mktemp -d)" XDG_STATE_HOME="$(mktemp -d)"
  export XDG_DATA_HOME XDG_CONFIG_HOME XDG_STATE_HOME
fi

# The API client is not in git; the build compiles before its hook has written it (docs/mobile.md)
dart run tool/gen_api.dart

log="$(mktemp)"
dart run tool/fake_server.dart --port "$port" --sip "ws://$sip/ws/sip" >"$log" 2>&1 &
fake=$!
trap 'kill "$fake" 2>/dev/null || true; rm -f "$log"' EXIT
for _ in $(seq 1 120); do
  if grep -q '^password: ' "$log"; then break; fi
  sleep 0.5
done
password="$(sed -n 's/^password: \([^,]*\),.*/\1/p' "$log")"
[ -n "$password" ] || { cat "$log" >&2; echo "ci_desktop_standin_calls.sh: the fake server did not start" >&2; exit 1; }

export CALL_ENGINE_STANDIN=1 CALL_ENGINE_STANDIN_LISTEN="$sip"
export STANDIN_MOBILE="$mobile" STANDIN_DEVICE="$device" STANDIN_URL="http://127.0.0.1:$port" STANDIN_PASSWORD="$password"
# shellcheck disable=SC2016 # the harness's shell reads the names
export CALL_ENGINE_DRIVER_CMD='cd "$STANDIN_MOBILE" && flutter test "${DESKTOP_TEST:-integration_test/desktop_standin_calls_test.dart}" -d "$STANDIN_DEVICE" \
  --dart-define=NEOPBX_ALLOW_HTTP=true --dart-define="NEOPBX_TEST_URL=$STANDIN_URL" \
  --dart-define="NEOPBX_TEST_PASSWORD=$STANDIN_PASSWORD" --dart-define="NEOPBX_CONTROL_URL=$NEOPBX_CONTROL_URL"'
cd packages/call_engine/tool/asterisk_test
go run .
