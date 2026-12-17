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
# CALLS_PART splits the run in five for CI, whose job runs them side by
# side (#1465, #1389, #1499): "fax" runs only the fax tests (package
# calls/faxcalls), "tryout" only the comparison of every try-out with a real
# call (each case brings its own phone system), "slow" the five call tests
# that took a third of the package's time (the connection tests against the
# carrier simulator and the real network, the slow provider, the incoming
# paths), "restart" the tests of calls that go on across a server restart
# (every test in calls/adopt_test.go, each with a second engine start),
# "rest" everything else.
# Unset runs all of it.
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
slow='^(TestConnectionTestAgainstAsteriskAndTheCarrierSimulator|TestTheIncomingPathSaysWhereTheCallGoes|TestRealnetSetupProbeAndSmokeAgainstTheSimulator|TestRealnetProbeStepsPastPlacesWithoutTheNumber|TestASlowProviderIsSignedInAgainAfterATestThatEndsStillTrying|TestTheOriginalSlowUnregisterCompletesWithoutASecondUnregister|TestAnExplicitUnregisterCancelsTheDeferredSignIn|TestChangingThePasswordWhileTheUnregisterWaits|TestRegisterAgainBringsBackALineAtAnAlwaysSlowProvider)$'
# Every test calls/adopt_test.go defines, so a new one there is in the part
restart="^($(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' calls/adopt_test.go | paste -sd '|'))\$"

case "$part" in
restart)
	exec "$go" test -race -count=1 -v -tags calls -run "$restart" "$@" ./calls/
	;;
fax)
	exec "$go" test -race -count=1 -tags calls "$@" ./calls/faxcalls/
	;;
tryout)
	exec "$go" test -race -count=1 -tags calls -run "$tryout" "$@" ./calls/
	;;
slow)
	# -v: the log names each test and its time, so a review can read them.
	# The image is the checkout's own, of the level versions.env names.
	NEOPBX_ASTERISK_LEVEL=$(sed -n 's/^NEOPBX_LEVEL=//p' "$here/../../docker/asterisk/versions.env") \
		"$go" test -race -count=1 -v -tags calls -run "$slow" "$@" ./calls/
	# The slow provider once more on a stock Asterisk, which the server
	# must still bring back (P159)
	if [ -n "${NEOPBX_ASTERISK_STOCK_IMAGE:-}" ]; then
		docker image inspect "$NEOPBX_ASTERISK_STOCK_IMAGE" >/dev/null 2>&1 || docker pull --quiet "$NEOPBX_ASTERISK_STOCK_IMAGE"
		NEOPBX_ASTERISK_IMAGE=$NEOPBX_ASTERISK_STOCK_IMAGE NEOPBX_ASTERISK_LEVEL=0 \
			"$go" test -race -count=1 -v -tags calls -run '^TestRegisterAgainBringsBackALineAtAnAlwaysSlowProvider$' "$@" ./calls/
	fi
	exit 0
	;;
rest | "") ;;
*)
	echo "run.sh: CALLS_PART is fax, tryout, slow, restart, rest or unset, not $part" >&2
	exit 2
	;;
esac

calls=$("$go" list -tags calls ./calls/...)
skip=()
if [ "$part" = rest ]; then
	calls=$(echo "$calls" | grep -v '/calls/faxcalls$')
	skip=(-skip "$tryout|$slow|$restart")
fi
# shellcheck disable=SC2086 # one package per word
"$go" test -race -count=1 -tags calls "${skip[@]}" "$@" $calls ./carriersim/... ./provisioning/...
# Only the phone farm's test through Asterisk: CI's job "phone farm" runs
# its self-tests.
"$go" test -race -count=1 -tags calls -run '^TestAsterisk' "$@" ./phonefarm/
# Only the remote site gateway's calls through Asterisk: CI's job "go vet
# and test" runs the package's other tests (docs/sbc.md)
"$go" test -race -count=1 -tags calls -run '^TestCallsThroughTheGateway' "$@" ./sites/
"$go" test -race -count=1 -tags asterisk "$@" ./asterisk/...
# ACME against Pebble, Let's Encrypt's test directory, and SIP over TLS
# with the server's certificate (package certs/certtest)
pebble=$(sed -n 's/^const PebbleImage = "\(.*\)"$/\1/p' certs/certtest/doc.go)
docker image inspect "$pebble" >/dev/null 2>&1 || docker pull --quiet "$pebble"
"$go" test -race -count=1 -tags asterisk "$@" ./certs/certtest/
# Only the link's tests through Asterisk: CI's job "go vet and test" runs
# the rest of the package.
"$go" test -race -count=1 -tags asterisk -run '^TestRealAsterisk' "$@" ./pbx/
