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
# CALLS_PART splits the run in seven for CI, whose job runs them side by
# side (#1465, #1389, #1499): "fax" runs only the fax tests (package
# calls/faxcalls), "tryout" only the comparison of every try-out with a real
# call (each case brings its own phone system), "slow" the five call tests
# that took a third of the package's time (the connection tests against the
# carrier simulator and the real network, the slow provider, the incoming
# paths) and the tests that wait for a session timer or for a line that is
# gone, about a minute each, "restart" the tests of calls that go on across a server restart
# (every test in calls/adopt_test.go, each with a second engine start).
# "rest-1", "rest-2" and "rest-3" run everything else: the calls package's
# other tests in three thirds, by the last byte of the MD5 of each test's
# name (read from the test files: go test -list would start the sandbox), so
# a test stays in its third and a new one needs no list; rest-1 adds the
# calls package's other packages, rest-2 the carrier simulator and
# provisioning, rest-3 the other packages. All three skip the same tests the
# other parts run.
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
slow='^(TestConnectionTestAgainstAsteriskAndTheCarrierSimulator|TestTheIncomingPathSaysWhereTheCallGoes|TestRealnetSetupProbeAndSmokeAgainstTheSimulator|TestRealnetProbeStepsPastPlacesWithoutTheNumber|TestASlowProviderIsSignedInAgainAfterATestThatEndsStillTrying|TestTheOriginalSlowUnregisterCompletesWithoutASecondUnregister|TestAnExplicitUnregisterCancelsTheDeferredSignIn|TestChangingThePasswordWhileTheUnregisterWaits|TestRegisterAgainBringsBackALineAtAnAlwaysSlowProvider|TestSessionTimersKeepACallUp|TestSessionRefreshesSayWhatTheFirstInviteSaid|TestASilentLineKeepsItsCallsUntilItIsGone|TestALineThatIsGoneEndsNoEmergencyCall|TestALineThatRefusesConnectionsLosesItsCalls)$'
# Every test calls/adopt_test.go defines, so a new one there is in the part
restart="^($(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' calls/adopt_test.go | paste -sd '|'))\$"
# A part has 12 of the step's 15 minutes per test binary. A call test waits
# for most of its time, on ringing, audio and Asterisk's timers, so eight run
# at once: Go's own limit is one per core, four on a runner, and left it
# idle. "$@" may say otherwise, the last flag wins
limit=()
[ -z "$part" ] || limit=(-timeout 12m -parallel 8)

# third N: the calls package's tests of third N (1 to 3), as a -run pattern
third() {
	local name sum names=()
	while read -r name; do
		sum=$(printf '%s' "$name" | md5sum)
		[ $((16#${sum:30:2} % 3 + 1)) = "$1" ] && names+=("$name")
	done < <(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(t \*testing\.T).*/\1/p' calls/*_test.go)
	if [ "${#names[@]}" = 0 ]; then
		echo "run.sh: no test of the calls package in third $1" >&2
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
rest-1 | rest-2 | rest-3 | "") ;;
*)
	echo "run.sh: CALLS_PART is fax, tryout, slow, restart, rest-1, rest-2, rest-3 or unset, not $part" >&2
	exit 2
	;;
esac

skip=(-skip "$tryout|$slow|$restart")
case "$part" in
rest-1 | rest-2 | rest-3)
	n=${part#rest-}
	tests=$(third "$n")
	"$go" test -race -count=1 -tags calls "${limit[@]}" "${skip[@]}" -run "$tests" "$@" ./calls/
	if [ "$n" = 1 ]; then
		# The calls package's other packages, but the fax tests
		# shellcheck disable=SC2046 # one package per word
		exec "$go" test -race -count=1 -tags calls "${limit[@]}" "$@" \
			$("$go" list -tags calls ./calls/... | grep -v -e '/calls$' -e '/calls/faxcalls$')
	fi
	if [ "$n" = 2 ]; then
		exec "$go" test -race -count=1 -tags calls "${limit[@]}" "$@" ./carriersim/... ./provisioning/...
	fi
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
