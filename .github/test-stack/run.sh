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
# CALLS_PART=2/6 runs the second of six parts of the same length, for CI, whose
# job runs them side by side: .github/ci/plan.py splits every test by the time it
# took (.github/ci/seconds.json, which .github/ci/seconds.py writes from a run
# of CI), so a new test needs no list and no part grows apart from the others
# (#3053). A failed test is repeated once (docs/flaky-tests.md). Unset runs all.
#
# The image is NEOPBX_ASTERISK_IMAGE, by default neopbx-asterisk:dev
# (docker/asterisk/get.sh makes it).
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
cd "$here/../../neopbx-server"
export NEOPBX_ASTERISK_IMAGE=${NEOPBX_ASTERISK_IMAGE:-neopbx-asterisk:dev}
go=${GO:-go}
if [ -n "${CALLS_PART:-}" ]; then
	shard=$(mktemp)
	trap 'rm -f "$shard"' EXIT
	python3 -I "$here/../ci/plan.py" farm "$CALLS_PART" >"$shard"
	images=$(sed -n 's/^const PebbleImage = "\(.*\)"$/\1/p' certs/certtest/doc.go)
	images+=" $(python3 -I -c 'import json, sys; print(*{r["env"]["NEOPBX_ASTERISK_IMAGE"] for r in json.load(open(sys.argv[1]))["runs"] if r.get("env")})' "$shard")"
	for image in $images; do
		docker image inspect "$image" >/dev/null 2>&1 || "$here/../retry.sh" 2 180 docker pull --quiet "$image"
	done
	# The image is the checkout's own, of the level versions.env names
	NEOPBX_ASTERISK_LEVEL=$(sed -n 's/^NEOPBX_LEVEL=//p' "$here/../../docker/asterisk/versions.env")
	export NEOPBX_ASTERISK_LEVEL
	python3 -I "$here/../ci/again.py" shard "$shard"
	exit
fi

# shellcheck disable=SC2046 # one package per word
"$go" test -race -count=1 -tags calls "$@" $("$go" list -tags calls ./calls/...) ./carriersim/... ./provisioning/...
# Only the phone farm's test through Asterisk: another job of CI runs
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
