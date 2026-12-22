#!/bin/bash
# Runs every test that needs a real Asterisk: the call tests, the carrier
# simulator, desk phone provisioning, the phone farm through Asterisk (tag "calls"), the ARI
# integration tests, the config writer's test, the server's link to
# Asterisk and the certificates against Pebble and Asterisk (tag
# "asterisk").
# docs/call-tests.md describes them.
#
# Usage: run.sh [go test flags...]     for example: run.sh -count=20 -failfast
#
# CALLS_PART splits the run in six for CI, whose job runs them side by
# side (#1465, #1389, #1499): "fax" runs only the fax tests (package
# calls/faxcalls), "tryout" only the comparison of every try-out with a real
# call (each case brings its own phone system), "slow" the five call tests
# that took a third of the package's time (the connection tests against the
# carrier simulator and the real network, the slow provider, the incoming
# paths) and the session timers' test, which waits 65 seconds, "restart" the tests of calls that go on across a server restart
# (every test in calls/adopt_test.go, each with a second engine start).
# "rest-1" and "rest-2" run everything else: the calls package's other
# tests in two halves, by the last byte of the MD5 of each test's name (read
# from the test files: go test -list would start the sandbox), so a test
# stays in its half and a new one needs no list; rest-1 adds the
# calls package's other packages, rest-2 the other packages. Both skip the
# same tests the other parts run.
# Unset runs all of it.
#
# In CI each go test has an explicit -timeout below the step's 15 minutes,
# so a test that hangs is named in a stack dump instead of the step being
# cut off.
#
# The image is NEOPBX_ASTERISK_IMAGE, by default neopbx-asterisk:dev
# (docker/asterisk/get.sh makes it).
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
cd "$here/../../neopbx-server"
export NEOPBX_ASTERISK_IMAGE=${NEOPBX_ASTERISK_IMAGE:-neopbx-asterisk:dev}
go=${GO:-go}
part=${CALLS_PART:-}
tryout='^TestTheTryOutTakesTheWayARealCallTakes$'
slow='^(TestConnectionTestAgainstAsteriskAndTheCarrierSimulator|TestTheIncomingPathSaysWhereTheCallGoes|TestRealnetSetupProbeAndSmokeAgainstTheSimulator|TestRealnetProbeStepsPastPlacesWithoutTheNumber|TestASlowProviderIsSignedInAgainAfterATestThatEndsStillTrying|TestTheOriginalSlowUnregisterCompletesWithoutASecondUnregister|TestAnExplicitUnregisterCancelsTheDeferredSignIn|TestChangingThePasswordWhileTheUnregisterWaits|TestRegisterAgainBringsBackALineAtAnAlwaysSlowProvider|TestSessionTimersKeepACallUp)$'
# Every test calls/adopt_test.go defines, so a new one there is in the part
restart="^($(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' calls/adopt_test.go | paste -sd '|'))\$"
# A part has 12 of the step's 15 minutes per test binary; "$@" may say
# otherwise, the last -timeout wins
limit=()
[ -z "$part" ] || limit=(-timeout 12m)

# half N: the calls package's tests of half N (1 or 2), as a -run pattern
half() {
	local name sum names=()
	while read -r name; do
		sum=$(printf '%s' "$name" | md5sum)
		[ $((16#${sum:30:2} % 2 + 1)) = "$1" ] && names+=("$name")
	done < <(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(t \*testing\.T).*/\1/p' calls/*_test.go)
	if [ "${#names[@]}" = 0 ]; then
		echo "run.sh: no test of the calls package in half $1" >&2
		exit 1
	fi
	local IFS='|'
	echo "^(${names[*]})\$"
}

case "$part" in
restart)
	exec "$go" test -race -count=1 -v -tags calls "${limit[@]}" -run "$restart" "$@" ./calls/
	;;
fax)
	exec "$go" test -race -count=1 -tags calls "${limit[@]}" "$@" ./calls/faxcalls/
	;;
tryout)
	exec "$go" test -race -count=1 -tags calls "${limit[@]}" -run "$tryout" "$@" ./calls/
	;;
slow)
	# -v: the log names each test and its time, so a review can read them.
	# The image is the checkout's own, of the level versions.env names.
	NEOPBX_ASTERISK_LEVEL=$(sed -n 's/^NEOPBX_LEVEL=//p' "$here/../../docker/asterisk/versions.env") \
		"$go" test -race -count=1 -v -tags calls "${limit[@]}" -run "$slow" "$@" ./calls/
	# The slow provider once more on a stock Asterisk, which the server
	# must still bring back (P159)
	if [ -n "${NEOPBX_ASTERISK_STOCK_IMAGE:-}" ]; then
		docker image inspect "$NEOPBX_ASTERISK_STOCK_IMAGE" >/dev/null 2>&1 || docker pull --quiet "$NEOPBX_ASTERISK_STOCK_IMAGE"
		NEOPBX_ASTERISK_IMAGE=$NEOPBX_ASTERISK_STOCK_IMAGE NEOPBX_ASTERISK_LEVEL=0 \
			"$go" test -race -count=1 -v -tags calls "${limit[@]}" -run '^TestRegisterAgainBringsBackALineAtAnAlwaysSlowProvider$' "$@" ./calls/
	fi
	exit 0
	;;
rest-1 | rest-2 | "") ;;
*)
	echo "run.sh: CALLS_PART is fax, tryout, slow, restart, rest-1, rest-2 or unset, not $part" >&2
	exit 2
	;;
esac

skip=(-skip "$tryout|$slow|$restart")
case "$part" in
rest-1 | rest-2)
	n=${part#rest-}
	tests=$(half "$n")
	"$go" test -race -count=1 -tags calls "${limit[@]}" "${skip[@]}" -run "$tests" "$@" ./calls/
	if [ "$n" = 1 ]; then
		# The calls package's other packages, but the fax tests
		# shellcheck disable=SC2046 # one package per word
		exec "$go" test -race -count=1 -tags calls "${limit[@]}" "$@" \
			$("$go" list -tags calls ./calls/... | grep -v -e '/calls$' -e '/calls/faxcalls$')
	fi
	"$go" test -race -count=1 -tags calls "${limit[@]}" "$@" ./carriersim/... ./provisioning/...
	;;
*)
	# shellcheck disable=SC2046 # one package per word
	"$go" test -race -count=1 -tags calls "$@" $("$go" list -tags calls ./calls/...) ./carriersim/... ./provisioning/...
	;;
esac
# Only the phone farm's test through Asterisk: CI's job "phone farm" runs
# its self-tests.
"$go" test -race -count=1 -tags calls "${limit[@]}" -run '^TestAsterisk' "$@" ./phonefarm/
# Only the remote site gateway's calls through Asterisk: CI's job "go vet
# and test" runs the package's other tests (docs/sbc.md)
"$go" test -race -count=1 -tags calls "${limit[@]}" -run '^TestCallsThroughTheGateway' "$@" ./sites/
"$go" test -race -count=1 -tags asterisk "${limit[@]}" "$@" ./asterisk/...
# ACME against Pebble, Let's Encrypt's test directory, and SIP over TLS
# with the server's certificate (package certs/certtest)
pebble=$(sed -n 's/^const PebbleImage = "\(.*\)"$/\1/p' certs/certtest/doc.go)
docker image inspect "$pebble" >/dev/null 2>&1 || docker pull --quiet "$pebble"
"$go" test -race -count=1 -tags asterisk "${limit[@]}" "$@" ./certs/certtest/
# Only the link's tests through Asterisk: CI's job "go vet and test" runs
# the rest of the package.
"$go" test -race -count=1 -tags asterisk "${limit[@]}" -run '^TestRealAsterisk' "$@" ./pbx/
