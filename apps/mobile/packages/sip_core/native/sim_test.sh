#!/usr/bin/env bash
# Runs the example app's integration test in an iOS simulator with a time
# limit of its own, and says what it was waiting for when it runs out: its
# last output (the Xcode build, the app's start or a test), the simulator's
# state and the app's recent log (#1448). The step's own limit kills the
# job without a word.
#
# Once in a while the app never starts after its build: the tool waits for
# its debug connection until the limit (#2367). The whole test takes under a
# minute after the build, so an attempt that prints nothing for 3 minutes
# after it is stopped and tried once more; the build is cached by then.
#
#   sim_test.sh <simulator id> <seconds> [flutter test arguments ...]
#   (run in apps/mobile/packages/sip_core/example)
set -uo pipefail
sim=$1
limit=$2
shift 2
stall=${SIM_TEST_STALL:-180}
waited=0

# Says what the test was waiting for: its last output, the simulator, the
# app's log
waiting_for() {
	local out=$1 last
	last=$(grep -v '^[[:space:]]*$' "$out" | tail -1)
	echo "Its last output: ${last:-none}"
	echo "--- the simulator"
	xcrun simctl list devices | grep -F "$sim" || true
	# The tool reads the debug address from the app's log as it is written,
	# never from before it listened: an address here with no test output
	# means it missed the line; none means the app itself did not get there
	echo "--- the debug address in the app's log, last 10 minutes"
	xcrun simctl spawn "$sim" log show --last 10m --style compact \
		--predicate 'process == "Runner" AND eventMessage CONTAINS "VM service is listening"' 2>/dev/null | tail -3 || true
	echo "--- the machine"
	uptime
	echo "--- the app's log, last 3 minutes"
	xcrun simctl spawn "$sim" log show --last 3m --style compact \
		--predicate 'process == "Runner"' 2>/dev/null | tail -60 || true
}

stop() {
	pkill -TERM -P "$1" 2>/dev/null
	kill -TERM "$1" 2>/dev/null
	sleep 5
	kill -KILL "$1" 2>/dev/null
}

# One attempt: 0 or the test's own exit code when it ended, 124 when the
# time ran out, 125 when the app did not start after its build
attempt() {
	local out built_at=-1 built_lines=0 lines
	out=$(mktemp)
	flutter test integration_test/loopback_test.dart -d "$sim" -r expanded "$@" > >(tee "$out") 2>&1 &
	local test_pid=$!
	while kill -0 "$test_pid" 2>/dev/null; do
		if [ "$waited" -ge "$limit" ]; then
			echo "::error::The call test in the simulator did not finish within $limit s."
			waiting_for "$out"
			stop "$test_pid"
			return 124
		fi
		lines=$(wc -l <"$out")
		if [ "$built_at" = -1 ] && grep -q 'Xcode build done' "$out"; then
			built_at=$waited
			built_lines=$(grep -n 'Xcode build done' "$out" | tail -1 | cut -d: -f1)
		fi
		if [ "$built_at" -ge 0 ] && [ "$lines" -gt "$built_lines" ]; then
			# Output after the build: the app started
			built_at=-2
		fi
		if [ "$built_at" -ge 0 ] && [ $((waited - built_at)) -ge "$stall" ]; then
			echo "::warning::The app did not start in the simulator within $stall s after its build."
			waiting_for "$out"
			stop "$test_pid"
			return 125
		fi
		sleep 5
		waited=$((waited + 5))
	done
	wait "$test_pid"
}

attempt "$@"
code=$?
if [ "$code" = 125 ]; then
	echo "Trying once more (#2367)"
	attempt "$@"
	code=$?
	[ "$code" = 125 ] && echo "::error::The app did not start in the simulator after its build, twice."
fi
exit "$code"
