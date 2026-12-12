#!/usr/bin/env bash
# Runs the engine's self-test (cli/selftest.c) in every variant the CI
# checks: plain UDP with G.711, TLS with SDES-SRTP and G.722, UDP with SRTP
# and Opus, TCP with G.711 mu-law, and echo cancellation with noise
# suppression at 8 kHz mono (G.711) and 48 kHz stereo (Opus).
#
#   native/selftest.sh <how to run sipcore-cli...>
#
# SIPCORE_SELFTEST_NO_AEC=1 leaves the echo cancellation variants out. A
# variant that is not done within 180 s fails (SIPCORE_SELFTEST_LIMIT, in
# seconds), so a hang ends instead of keeping a runner or container busy.
#
# For example: selftest.sh ./out/prefix/bin/sipcore-cli
#              selftest.sh adb shell "cd /data/local/tmp/sc && LD_LIBRARY_PATH=. ./sipcore-cli"
#              selftest.sh xcrun simctl spawn booted /path/to/sipcore-cli
set -uo pipefail
fail=0
variants=("udp PCMA" "tls G722 srtp" "udp opus srtp" "tcp PCMU")
[ "${SIPCORE_SELFTEST_NO_AEC:-0}" = 1 ] || variants+=("aec PCMU" "aec opus")
for variant in "${variants[@]}"; do
	out=$("$@" --selftest $variant 2>&1)
	if printf '%s\n' "$out" | grep -q '^selftest: ok'; then
		printf '%s\n' "$out" | grep '^selftest:' | head -1
		echo "ok: $variant"
	else
		printf '%s\n' "$out" | tail -40
		echo "FAILED: $variant"
		fail=1
	fi
done
exit $fail
