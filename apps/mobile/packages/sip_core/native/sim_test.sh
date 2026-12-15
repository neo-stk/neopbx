#!/usr/bin/env bash
# Runs the example app's integration test in an iOS simulator with a time
# limit of its own, and says what it was waiting for when it runs out: its
# last output (the Xcode build, the app's start or a test), the simulator's
# state and the app's recent log (#1448). The step's own limit kills the
# job without a word.
#
#   sim_test.sh <simulator id> <seconds> [flutter test arguments ...]
#   (run in apps/mobile/packages/sip_core/example)
set -uo pipefail
sim=$1
limit=$2
shift 2
out=$(mktemp)
flutter test integration_test/loopback_test.dart -d "$sim" -r expanded "$@" > >(tee "$out") 2>&1 &
test_pid=$!
waited=0
while kill -0 "$test_pid" 2>/dev/null; do
	if [ "$waited" -ge "$limit" ]; then
		last=$(grep -v '^[[:space:]]*$' "$out" | tail -1)
		echo "::error::The call test in the simulator did not finish within $limit s. Its last output: ${last:-none}"
		echo "--- the simulator"
		xcrun simctl list devices | grep -F "$sim" || true
		echo "--- the app's log, last 3 minutes"
		xcrun simctl spawn "$sim" log show --last 3m --style compact \
			--predicate 'process == "Runner"' 2>/dev/null | tail -60 || true
		pkill -TERM -P "$test_pid" 2>/dev/null
		kill -TERM "$test_pid" 2>/dev/null
		sleep 5
		kill -KILL "$test_pid" 2>/dev/null
		exit 124
	fi
	sleep 5
	waited=$((waited + 5))
done
wait "$test_pid"
