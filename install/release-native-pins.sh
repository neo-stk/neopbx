#!/bin/bash
# Pins a release's own server build in install/neopbx.sh, for the copy the
# release ships: install.sh --native --release VERSION runs that copy with
# --download, which takes the pinned build. Main's pins name the build of
# main before the release commit, since a commit cannot hold its own pins.
#
# The server's single-blob artifacts ghcr.io/neo-stk/neopbx:VERSION-linux-
# amd64 and -arm64, which Docker publish pushed for the release commit, are
# read without signing in and must name COMMIT as their revision. Asterisk's
# pins stay as main has them, and must belong to the recipe in this
# checkout: Native pins must have run on main since the recipe last
# changed. --check-asterisk checks that alone, without the registry, so a
# release stops at once on a commit whose pins lag behind.
#
# --check-binary compares a binary the release built with the artifact of
# its architecture: two builds of a commit are the same bytes (docs/updates.md),
# so another digest means that the native install would get another binary
# than the one the release ships and signs (#2474).
#
# Usage: install/release-native-pins.sh VERSION COMMIT
#        install/release-native-pins.sh --check-asterisk
#        install/release-native-pins.sh --check-binary VERSION COMMIT ARCH FILE
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/.." && pwd)

pin() { sed -n "s/^$1=\"\\(.*\\)\"$/\\1/p" "$repo/install/neopbx.sh"; }
ref=$(pin PIN_ASTERISK_REF)
recipe=$("$repo/docker/asterisk/ref.sh")
if [ "$ref" != "$recipe" ]; then
	echo "install/neopbx.sh pins Asterisk ${ref:-nothing}, but this commit's recipe is $recipe: Native pins has not run on main since the recipe changed." >&2
	echo "Run it with \"gh workflow run native-pins.yml --ref main\", wait for its commit \"chore: pin the native install to ...\", and release from a commit after it (docs/updates.md, Making a release)." >&2
	exit 1
fi
if [ "${1:-}" = --check-asterisk ]; then
	echo "install/neopbx.sh pins Asterisk $ref, this commit's recipe"
	exit 0
fi

binary=
if [ "${1:-}" = --check-binary ]; then
	shift
	arch=${3:?usage: release-native-pins.sh --check-binary VERSION COMMIT ARCH FILE}
	binary=${4:?usage: release-native-pins.sh --check-binary VERSION COMMIT ARCH FILE}
fi
version=${1:?usage: release-native-pins.sh VERSION COMMIT}
commit=${2:?usage: release-native-pins.sh VERSION COMMIT}
registry=${REGISTRY:-ghcr.io}
server_repo=neo-stk/neopbx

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
if [ -n "$binary" ]; then
	want=$(blob "$arch")
	got=sha256:$(sha256sum <"$binary" | cut -d' ' -f1)
	if [ "$got" != "$want" ]; then
		echo "$binary is $got, but Docker publish pushed $want for $arch from the same commit: the two builds differ. The native install would get another binary than the release ships." >&2
		exit 1
	fi
	echo "$binary is the binary Docker publish pushed for $arch: $want"
	exit 0
fi
amd64=$(blob amd64)
arm64=$(blob arm64)

go -C "$repo/neopbx-server" run ./cmd/repotool native-pins --set --version "$version" --commit "$commit" --asterisk-ref "$ref" \
	--server-amd64 "$amd64" --server-arm64 "$arm64" \
	--asterisk-amd64 "$(pin PIN_ASTERISK_AMD64)" --asterisk-arm64 "$(pin PIN_ASTERISK_ARM64)"
go -C "$repo/neopbx-server" run ./cmd/repotool native-pins --check
echo "install/neopbx.sh pins NeoPBX $version ($commit): $amd64 $arm64"
