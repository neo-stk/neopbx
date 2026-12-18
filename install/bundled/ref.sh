#!/bin/bash
# Prints the registry tag of a bundled build (#2257) for the recipe in this
# checkout: "<version>-<first 12 hex digits of the recipe hash>", for
# example 1.25.0-3f2a9c1d0b7e. .github/workflows/native-bundled.yml
# publishes, on main, each tarball as ghcr.io/neodeskapp/neopbx-NAME:<tag>-linux-ARCH,
# one blob whose digest is the tarball's SHA-256, which install/neopbx.sh
# pins. A changed recipe makes a new tag; a published tag never moves.
#
# The recipe is build.sh and pins.env: what goes into the build.
#
# Usage: ref.sh livekit-sip|valkey
set -euo pipefail

dir=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=install/bundled/pins.env
. "$dir/pins.env"
case "${1:-}" in
livekit-sip) version=$LIVEKIT_SIP_VERSION ;;
valkey) version=$VALKEY_VERSION ;;
*)
	echo "usage: ref.sh livekit-sip|valkey" >&2
	exit 2
	;;
esac
hash=$(
	cd "$dir"
	for f in build.sh pins.env; do
		printf '%s\0' "$f"
		sha256sum <"$f" | cut -d' ' -f1
	done | sha256sum | cut -c1-12
)
echo "$version-$hash"
