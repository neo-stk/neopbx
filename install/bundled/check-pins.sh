#!/bin/bash
#
# The pins in install/bundled/pins.env (#2257): each project's tag still
# names the pinned commit (a tag can be moved), and the versions are the
# ones install/compose.yml runs, so Docker and the native install bump
# together. Needs the network for the tags; with --offline only the
# versions are compared.
#
#   install/bundled/check-pins.sh [--offline]

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=install/bundled/pins.env
. "$here/pins.env"
failures=0

check() {
	if [ "$2" = "$3" ]; then
		printf 'ok   %s\n' "$1"
	else
		printf 'FAIL %s\n  want: %s\n  got:  %s\n' "$1" "$2" "$3"
		failures=$((failures + 1))
	fi
}

# compose_tag KEY: the tag compose.yml's default names, without a digest
compose_tag() {
	sed -n "s/.*\${$1:-\([^}@]*\).*/\1/p" "$here/../compose.yml" | head -n 1
}

check "LiveKit SIP is the version compose.yml runs" "v$LIVEKIT_SIP_VERSION" "$(compose_tag LIVEKIT_SIP_TAG)"
check "Valkey is the version compose.yml runs" "$VALKEY_VERSION" "$(compose_tag VALKEY_TAG | sed 's/-alpine$//')"

# tag_commit URL TAG: the commit the tag names (an annotated tag's target)
tag_commit() {
	local out
	out=$(git ls-remote "$1" "refs/tags/$2" "refs/tags/$2^{}")
	awk -v t="refs/tags/$2^{}" '$2 == t {print $1; found = 1} END {if (!found) exit 1}' <<<"$out" ||
		awk -v t="refs/tags/$2" '$2 == t {print $1}' <<<"$out"
}

if [ "${1:-}" != --offline ]; then
	check "LiveKit SIP's tag v$LIVEKIT_SIP_VERSION still names the pinned commit" "$LIVEKIT_SIP_COMMIT" \
		"$(tag_commit https://github.com/livekit/sip "v$LIVEKIT_SIP_VERSION")"
	check "Valkey's tag $VALKEY_VERSION still names the pinned commit" "$VALKEY_COMMIT" \
		"$(tag_commit https://github.com/valkey-io/valkey "$VALKEY_VERSION")"
fi

[ "$failures" -eq 0 ] || { printf '%d failed\n' "$failures"; exit 1; }
printf 'all passed\n'
