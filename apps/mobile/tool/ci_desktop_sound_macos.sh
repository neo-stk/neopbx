#!/usr/bin/env bash
# The ring on a chosen output on a Mac (#1502), heard. Two virtual outputs go in (BlackHole 2ch, the
# one chosen; BlackHole 16ch, the default). integration_test/desktop_sound_test.dart first plays while
# nothing records: TCC's log for that time must hold no microphone request (a ring starts no input;
# on the runner every request counts as the runner's agent, so any request then is the app's). Then
# both outputs are recorded from their input side while the test plays its cases, and
# tool/ci_sound_heard.py measures every case in the recordings by name.
#
#   tool/ci_desktop_sound_macos.sh
set -euo pipefail
cd "$(dirname "$0")/.."

work="${RUNNER_TEMP:-/tmp}/neopbx-sound"
rm -rf "$work"
mkdir -p "$work/sync"

brew install --cask blackhole-2ch blackhole-16ch
brew install switchaudio-osx ffmpeg
# The audio server takes new drivers at its start
sudo killall coreaudiod || true
for _ in $(seq 1 30); do
  outputs=$(SwitchAudioSource -a -t output)
  if grep -qx 'BlackHole 2ch' <<<"$outputs" && grep -qx 'BlackHole 16ch' <<<"$outputs"; then break; fi
  sleep 1
done
SwitchAudioSource -a -t output
# Both at full volume, the default last
for out in 'BlackHole 2ch' 'BlackHole 16ch'; do
  SwitchAudioSource -t output -s "$out"
  osascript -e 'set volume output volume 100 without output muted'
done

swiftc -O -o "$work/aggregate" tool/macos_sound_aggregate.swift

dart run tool/gen_api.dart

flutter test integration_test/desktop_sound_test.dart -d macos \
  --dart-define="NEOPBX_SOUND_TIMELINE=$work/timeline.jsonl" \
  --dart-define="NEOPBX_SOUND_AGGREGATE=$work/aggregate" \
  --dart-define="NEOPBX_SOUND_SYNC=$work/sync" &
test=$!

# The quiet part first, then the recorders
for _ in $(seq 1 1200); do
  [ -e "$work/sync/quiet-done" ] && break
  kill -0 "$test" 2>/dev/null || break
  sleep 0.5
done
recorders_from=$(python3 -c 'import time; print(int(time.time() * 1000) - 1000)')
record() {
  ffmpeg -hide_banner -loglevel error -nostdin -f avfoundation -i ":$1" -ac 1 -ar 16000 -c:a pcm_s16le -y "$2" &
}
record 'BlackHole 2ch' "$work/2ch.wav"
rec2=$!
record 'BlackHole 16ch' "$work/16ch.wav"
rec16=$!
sleep 2
recorders_to=$(python3 -c 'import time; print(int(time.time() * 1000) + 1000)')
touch "$work/sync/recording"

status=0
wait "$test" || status=$?
sleep 1
stopped=$(python3 -c 'import time; print(int(time.time() * 1000))')
kill -INT "$rec2" "$rec16"
wait "$rec2" "$rec16" || true
[ "$status" -eq 0 ] || exit "$status"

python3 -I tool/ci_sound_heard.py "$work/timeline.jsonl" \
  "BlackHole 2ch=$work/2ch.wav:$stopped" "BlackHole 16ch=$work/16ch.wav:$stopped"

# Microphone requests in TCC's log between two times (local, as log show takes them)
asks() {
  log show --start "$1" --end "$2" --style compact \
    --predicate 'subsystem == "com.apple.TCC" AND eventMessage CONTAINS "kTCCServiceMicrophone"' 2>/dev/null |
    grep -v '^Timestamp' || true
}
local_time() { python3 -I -c 'import datetime,sys; print(datetime.datetime.fromtimestamp(int(sys.argv[1]) / 1000).strftime("%Y-%m-%d %H:%M:%S"))' "$1"; }

# The check sees requests: the recorders' start made some
control=$(asks "$(local_time "$recorders_from")" "$(local_time "$recorders_to")")
if [ -z "$control" ]; then
  echo "FAIL TCC's log shows no microphone request even for the recorders' start: the check would see nothing" >&2
  exit 1
fi
echo "ok   the recorders' start shows in TCC's log ($(wc -l <<<"$control") lines)"

# Two numbers, the quiet part's start and end (macOS' bash 3.2 has no mapfile)
read -r quiet_from quiet_to <<<"$(python3 -I -c '
import json, sys
for line in open(sys.argv[1]):
    c = json.loads(line)
    if c.get("quiet"):
        print(c["from"] - 1000, c["to"] + 1000)
' "$work/timeline.jsonl")"
[ -n "${quiet_to:-}" ] || { echo "FAIL the test played no quiet part" >&2; exit 1; }
from=$(local_time "$quiet_from")
to=$(local_time "$quiet_to")
requests=$(asks "$from" "$to")
if [ -n "$requests" ]; then
  echo "FAIL a microphone request while the app rang and nothing recorded ($from to $to):" >&2
  echo "$requests" >&2
  exit 1
fi
echo "ok   played while nothing records: no microphone request ($from to $to)"
