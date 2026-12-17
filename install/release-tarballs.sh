#!/bin/bash
#
# Saves the server's and Asterisk's images a release's compose.yml names
# by digest (install/pin-digests.sh) as tarballs for docker load, one per
# image and architecture, into OUT (#2332):
#
#   neopbx-image-linux-amd64.tar.gz           neopbx-image-linux-arm64.tar.gz
#   neopbx-asterisk-image-linux-amd64.tar.gz  neopbx-asterisk-image-linux-arm64.tar.gz
#
# Each is copied from the registry by digest, so it holds exactly the image
# the release names, and carries the image's name and tag, which a loaded
# image runs under (neopbx-docker.sh --images-from). The release workflow
# writes them into dist before Sign, so SHA256SUMS names each one.
#
#   install/release-tarballs.sh dist/compose.yml dist
#
# SKOPEO replaces "skopeo" (the tests).

set -Eeuo pipefail

compose=${1:?usage: release-tarballs.sh COMPOSE OUT}
out=${2:?usage: release-tarballs.sh COMPOSE OUT}
read -r -a skopeo <<<"${SKOPEO:-skopeo}"

# default KEY: the default compose.yml names for an image setting
default() { sed -n "s/.*\${$1:-\([^}]*\)}.*/\1/p" "$compose" | head -n 1; }

for pair in SERVER:neopbx-image ASTERISK:neopbx-asterisk-image; do
	key=${pair%%:*}
	file=${pair#*:}
	repo=$(default "${key}_IMAGE")
	ref=$(default "${key}_TAG")
	tag=${ref%@*}
	digest=${ref#"$tag"}
	digest=${digest#@}
	if [ -z "$repo" ] || ! [[ $digest =~ ^sha256:[0-9a-f]{64}$ ]]; then
		echo "release-tarballs: $compose does not name ${key}_TAG by digest (\"$ref\"); run install/pin-digests.sh first." >&2
		exit 1
	fi
	for arch in amd64 arm64; do
		tar=$out/$file-linux-$arch.tar
		rm -f "$tar" "$tar.gz"
		if ! "${skopeo[@]}" copy --quiet --override-os linux --override-arch "$arch" \
			"docker://$repo@$digest" "docker-archive:$tar:$repo:$tag" </dev/null; then
			echo "release-tarballs: $repo@$digest for linux/$arch could not be saved." >&2
			exit 1
		fi
		gzip -n -6 "$tar"
		printf '%s  %s:%s linux/%s\n' "$(basename "$tar.gz")" "$repo" "$tag" "$arch"
	done
done
