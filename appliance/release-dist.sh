#!/bin/bash
#
# Lays out what a release's VM image is built from (#821), as build.sh and
# bundle.sh take it (the native install's --from layout):
#
#   appliance/release-dist.sh SERVER_BINARY OUT
#
# - the release's own amd64 server binary, as
#   neopbx-server-VERSION-linux-amd64 with its .sha256; it must say this
#   checkout's version;
# - the Asterisk tarball install/neopbx.sh pins (PIN_ASTERISK_AMD64),
#   downloaded from the registry and checked against that SHA-256, with its
#   .sha256; its ref must be this checkout's Asterisk recipe
#   (docker/asterisk/ref.sh), the one compose.yml names;
# - sounds/ with the sound packs neopbx-server/prompts/packs.json locks.
#
# REGISTRY_GET replaces neopbx.sh's registry_get, FETCH_SOUNDS
# docker/fetch-sounds.sh and ASTERISK_RECIPE_REF the ref docker/asterisk/ref.sh
# prints (the tests).

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/.." && pwd)
binary=${1:?usage: release-dist.sh SERVER_BINARY OUT}
out=${2:?usage: release-dist.sh SERVER_BINARY OUT}

fail() {
	printf 'release-dist: %s\n' "$*" >&2
	exit 1
}

# The pins and the download of install/neopbx.sh, functions only
# shellcheck source=install/neopbx.sh
. "$repo/install/neopbx.sh"
set -Eeuo pipefail
trap - ERR

version=$(tr -d '[:space:]' <"$repo/VERSION")
ref=${ASTERISK_RECIPE_REF:-$("$repo/docker/asterisk/ref.sh")}
[ "$PIN_ASTERISK_REF" = "$ref" ] ||
	fail "install/neopbx.sh pins Asterisk $PIN_ASTERISK_REF, but this checkout's recipe is $ref. Run Native pins on main, then tag the commit that has the new pins."
[[ $PIN_ASTERISK_AMD64 =~ ^sha256:[0-9a-f]{64}$ ]] || fail "install/neopbx.sh pins no amd64 Asterisk tarball."
said=$("$binary" version 2>/dev/null) || fail "$binary does not run here, so it is no amd64 server binary."
[[ $said == "neopbx-server $version ("* ]] || fail "$binary says \"$said\", not version $version."

mkdir -p "$out/sounds"
server=neopbx-server-$version-linux-amd64
tarball=neopbx-asterisk-$ref-linux-amd64.tar.gz
install -m 0755 "$binary" "$out/$server"
"${REGISTRY_GET:-registry_get}" "$ASTERISK_REPO" "$PIN_ASTERISK_AMD64" "$out/$tarball"
[ "sha256:$(sha256sum "$out/$tarball" | cut -d' ' -f1)" = "$PIN_ASTERISK_AMD64" ] ||
	fail "$tarball does not have the SHA-256 install/neopbx.sh pins."
(cd "$out" && sha256sum "$server" >"$server.sha256" && sha256sum "$tarball" >"$tarball.sha256")
${FETCH_SOUNDS:-"$repo/docker/fetch-sounds.sh"} "$repo/neopbx-server/prompts/packs.json" "$out/sounds"
printf '%s\n' "$server" "$tarball" "sounds/: $(find "$out/sounds" -name '*.tar.gz' | wc -l) packs"
