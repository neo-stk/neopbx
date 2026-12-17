#!/bin/bash
#
# Compares the LiveKit pins in install/neopbx.sh, amd64 and arm64, with the
# checksums.txt LiveKit publishes for that release. Needs the network: CI
# runs it beside native-unit.sh, which checks how the pins are used
# without it.
#
#   install/test/livekit-pins.sh

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
# The variables only: the script runs main only when started directly
# shellcheck source=install/neopbx.sh
. "$here/../neopbx.sh"
set -e

sums=$(curl -fsSL --proto '=https' --tlsv1.2 "$LIVEKIT_RELEASES/v$LIVEKIT_VERSION/checksums.txt") || {
	echo "FAIL LiveKit's checksums.txt for $LIVEKIT_VERSION could not be downloaded" >&2
	exit 1
}
failures=0
for pin in "amd64 $LIVEKIT_AMD64" "arm64 $LIVEKIT_ARM64"; do
	read -r arch want <<<"$pin"
	name=livekit_${LIVEKIT_VERSION}_linux_$arch.tar.gz
	got=$(awk -v n="$name" '$2 == n {print "sha256:" $1}' <<<"$sums")
	if [ "$got" = "$want" ]; then
		printf 'ok   %s matches LiveKit'"'"'s checksums.txt\n' "$name"
	else
		printf 'FAIL %s\n  pinned:   %s\n  LiveKit:  %s\n' "$name" "$want" "${got:-not listed}"
		failures=$((failures + 1))
	fi
done
[ "$failures" -eq 0 ] || exit 1
