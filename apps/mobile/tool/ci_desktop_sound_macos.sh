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

# One after the other: Homebrew's downloads side by side take each other's folder away
brew install --cask blackhole-2ch
brew install --cask blackhole-16ch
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
# The processes while the app still runs, to name the ones TCC's log names by process id
ps -axo pid=,comm= >"$work/ps.txt" 2>/dev/null || true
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

# Each quiet part: its microphone requests (TCC's requests that would prompt, preflight=no). The outputs
# here have an input side, as a headset has; just_audio, macOS' player before, plays one part for
# comparison. Our player must not ask where just_audio does not.
ours=0
chosen=0
before=0
compared=0
while IFS=$'\t' read -r name from to; do
  lines=$(asks "$(local_time "$from")" "$(local_time "$((to + 1000))")" | grep 'service=kTCCServiceMicrophone, preflight=no' || true)
  n=$(grep -c . <<<"$lines" || true)
  echo "     $name: $n microphone requests"
  # Which process asked, as TCC wrote it: msgID starts with its process id
  if [ "$n" -gt 0 ]; then
    cut -c1-400 <<<"$lines" | sed 's/^/       /'
    grep -o 'msgID=[0-9]*' <<<"$lines" | cut -d= -f2 | sort -u | while read -r p; do
      echo "       process $p: $(awk -v p="$p" '$1 == p { $1 = ""; print; exit }' "$work/ps.txt" 2>/dev/null)"
    done
  fi
  case "$name" in
    just_audio*) before=$((before + n)) compared=1 ;;
    # Settings' list, no ring: said, not counted as the ring's
    "the outputs listed"*) ;;
    *chosen*) chosen=$((chosen + n)) ;;
    *) ours=$((ours + n)) ;;
  esac
done < <(python3 -I -c '
import json, sys
for line in open(sys.argv[1]):
    c = json.loads(line)
    if c.get("quiet"):
        print(c["case"], c["from"], c["to"], sep="\t")
' "$work/timeline.jsonl")
[ "$compared" = 1 ] || { echo "FAIL the test played no quiet parts" >&2; exit 1; }
# On the default output our player must ask no more than just_audio: macOS checks a process's first
# player, whichever it is. A chosen output with an input side, without the microphone permission, rings
# on the default: no check at all (P160)
if [ "$ours" -gt "$before" ]; then
  echo "FAIL our player on the default output asked $ours times, just_audio $before" >&2
  exit 1
fi
if [ "$chosen" -gt 0 ]; then
  echo "FAIL our player on a chosen output with an input side, without the permission, asked $chosen times" >&2
  exit 1
fi
echo "ok   the default output: our player $ours, just_audio $before"
echo "ok   a chosen output with an input side, without the microphone permission: $chosen checks (it rings on the default)"
