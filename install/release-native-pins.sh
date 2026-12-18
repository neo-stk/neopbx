#!/bin/bash
# Pins a release's own server build in install/neopbx.sh, for the copy the
# release ships: install.sh --native --release VERSION runs that copy with
# --download, which takes the pinned build. Main's pins name the build of
# main before the release commit, since a commit cannot hold its own pins.
#
# The server's single-blob artifacts ghcr.io/neodeskapp/neopbx:VERSION-linux-
# amd64 and -arm64, which Docker publish pushed for the release commit, are
# read without signing in and must name COMMIT as their revision. Asterisk's
# pins stay as main has them, and must belong to the recipe in this
# checkout.
#
# Usage: install/release-native-pins.sh VERSION COMMIT
set -euo pipefail

version=${1:?usage: release-native-pins.sh VERSION COMMIT}
commit=${2:?usage: release-native-pins.sh VERSION COMMIT}
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/.." && pwd)
registry=${REGISTRY:-ghcr.io}
server_repo=neodeskapp/neopbx

token=$(curl -fsS --retry 3 "https://$registry/token?scope=repository:$server_repo:pull" | jq -r .token)
# blob ARCH: the one blob of the server's artifact for ARCH, after checking
# it was built from COMMIT
blob() {
	local m
	m=$(curl -fsS --retry 3 -H "Authorization: Bearer $token" -H "Accept: application/vnd.oci.image.manifest.v1+json" \
		"https://$registry/v2/$server_repo/manifests/$version-linux-$1") || {
		echo "$registry/$server_repo:$version-linux-$1 is not there: run Docker publish on the release commit first" >&2
		return 1
	}
	local layers rev
	layers=$(jq -r '.layers | length' <<<"$m")
	rev=$(jq -r '.annotations["org.opencontainers.image.revision"] // empty' <<<"$m")
	if [ "$layers" != 1 ] || [ "$rev" != "$commit" ]; then
		echo "$registry/$server_repo:$version-linux-$1 holds $layers blob(s) built from ${rev:-an unnamed commit}, not one from $commit" >&2
		return 1
	fi
	jq -r '.layers[0].digest' <<<"$m"
}
amd64=$(blob amd64)
arm64=$(blob arm64)

pin() { sed -n "s/^$1=\"\\(.*\\)\"$/\\1/p" "$repo/install/neopbx.sh"; }
ref=$(pin PIN_ASTERISK_REF)
if [ "$ref" != "$("$repo/docker/asterisk/ref.sh")" ]; then
	echo "install/neopbx.sh pins Asterisk $ref, but this checkout's recipe is $("$repo/docker/asterisk/ref.sh"): let Native pins run on main first" >&2
	exit 1
fi
go -C "$repo/neopbx-server" run ./cmd/repotool native-pins --set --version "$version" --commit "$commit" --asterisk-ref "$ref" \
	--server-amd64 "$amd64" --server-arm64 "$arm64" \
	--asterisk-amd64 "$(pin PIN_ASTERISK_AMD64)" --asterisk-arm64 "$(pin PIN_ASTERISK_ARM64)"
go -C "$repo/neopbx-server" run ./cmd/repotool native-pins --check
echo "install/neopbx.sh pins NeoPBX $version ($commit): $amd64 $arm64"
