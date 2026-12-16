#!/usr/bin/env bash
# The end of the computer's session on Linux (#1819): the session manager
# sends SIGTERM, a closed terminal SIGHUP. The running desktop app must end
# at once, without its quit question, with exit code 0 and the line
# "session_ending" in its log. Usage, from apps/mobile, with a display:
#
#   tool/ci_desktop_session_end.sh
set -euo pipefail
cd "$(dirname "$0")/.."

# The API client is not in git; write it before the build (docs/mobile.md).
dart run tool/gen_api.dart
flutter build linux --debug
app="build/linux/x64/debug/bundle/neopbx"

for signal in TERM HUP; do
  state="$(mktemp -d)"
  XDG_STATE_HOME="$state" XDG_DATA_HOME="$(mktemp -d)" XDG_CONFIG_HOME="$(mktemp -d)" "$app" &
  pid=$!
  log="$state/neopbx/logs/neopbx.log"
  for _ in $(seq 1 120); do
    if grep -q '"event":"start"' "$log" 2>/dev/null; then break; fi
    sleep 0.5
  done
  if ! grep -q '"event":"start"' "$log" 2>/dev/null; then
    echo "ci_desktop_session_end.sh: the app did not start (no start line in $log)" >&2
    kill -KILL "$pid" 2>/dev/null || true
    exit 1
  fi
  kill "-$signal" "$pid"
  code=0
  timeout 15 tail --pid="$pid" -f /dev/null || { echo "ci_desktop_session_end.sh: SIG$signal left the app running" >&2; kill -KILL "$pid"; exit 1; }
  wait "$pid" || code=$?
  source="$(echo "$signal" | tr 'A-Z' 'a-z')"
  if [ "$code" -ne 0 ]; then
    echo "ci_desktop_session_end.sh: SIG$signal ended the app with code $code" >&2
    exit 1
  fi
  if ! grep -q "\"event\":\"session_ending\",\"source\":\"sig$source\"" "$log"; then
    echo "ci_desktop_session_end.sh: no session_ending line for SIG$signal in the log:" >&2
    cat "$log" >&2
    exit 1
  fi
  echo "SIG$signal: the app ended with code 0 and logged the session's end"
done
