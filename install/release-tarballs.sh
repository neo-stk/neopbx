#!/bin/bash
#
# Saves the server's and Asterisk's images a release's compose.yml names
# by digest (install/pin-digests.sh) as tarballs for docker load, one per
# image and architecture, into OUT (#2332):
#
#   neopbx-image-linux-amd64.tar.gz           neopbx-image-linux-arm64.tar.gz
#   neopbx-asterisk-image-linux-amd64.tar.gz  neopbx-asterisk-image-linux-arm64.tar.gz
#
# Each is copied from the registry by digest and carries the image's name
# and tag, which a loaded image runs under (neopbx-docker.sh --images-from).
# Then each tarball is checked from the outside: it holds one image, under
# that name and tag, whose config has the digest the pinned index names
# for its architecture, so a copier that wrote another image fails the
# release. OUT should be an empty folder the copier may write and nothing
# else; the release workflow moves the checked tarballs into dist before
# Sign, so SHA256SUMS names each one.
#
#   install/release-tarballs.sh dist/compose.yml OUT
#
# SKOPEO replaces "skopeo" and IMAGETOOLS "docker buildx imagetools
# inspect" (the tests).

set -Eeuo pipefail

compose=${1:?usage: release-tarballs.sh COMPOSE OUT}
out=${2:?usage: release-tarballs.sh COMPOSE OUT}
read -r -a skopeo <<<"${SKOPEO:-skopeo}"
read -r -a inspect <<<"${IMAGETOOLS:-docker buildx imagetools inspect}"

fail() {
	echo "release-tarballs: $*" >&2
	exit 1
}

# default KEY: the default compose.yml names for an image setting
default() { sed -n "s/.*\${$1:-\([^}]*\)}.*/\1/p" "$compose" | head -n 1; }

# config_of REPO DIGEST ARCH: the config digest the index REPO@DIGEST
# names for linux/ARCH
config_of() {
	local index manifest
	index=$("${inspect[@]}" --raw "$1@$2" </dev/null) || fail "the registry does not answer for $1@$2."
	manifest=$(ARCH=$3 python3 -c '
import json, os, sys
index = json.load(sys.stdin)
for m in index.get("manifests", []):
    p = m.get("platform") or {}
    if p.get("os") == "linux" and p.get("architecture") == os.environ["ARCH"]:
        print(m["digest"])
        break' <<<"$index")
	[ -n "$manifest" ] || fail "$1@$2 has no image for linux/$3."
	"${inspect[@]}" --raw "$1@$manifest" </dev/null | python3 -c 'import json, sys; print(json.load(sys.stdin)["config"]["digest"])' ||
		fail "the registry does not answer for $1@$manifest."
}

# tarball_image TAR: "CONFIG_DIGEST REPO_TAG" of the one image in TAR
tarball_image() {
	local list config
	list=$(tar -tf "$1") || return 1
	grep -qx manifest.json <<<"$list" || return 1
	config=$(tar -xOf "$1" manifest.json | python3 -c '
import json, sys
images = json.load(sys.stdin)
if len(images) != 1 or len(images[0].get("RepoTags") or []) != 1:
    sys.exit(1)
print(images[0]["Config"], images[0]["RepoTags"][0])') || return 1
	printf 'sha256:%s %s\n' "$(tar -xOf "$1" "${config%% *}" | sha256sum | cut -d' ' -f1)" "${config#* }"
}

for pair in SERVER:neopbx-image ASTERISK:neopbx-asterisk-image; do
	key=${pair%%:*}
	file=${pair#*:}
	repo=$(default "${key}_IMAGE")
	ref=$(default "${key}_TAG")
	tag=${ref%@*}
	digest=${ref#"$tag"}
	digest=${digest#@}
	if [ -z "$repo" ] || ! [[ $digest =~ ^sha256:[0-9a-f]{64}$ ]]; then
		fail "$compose does not name ${key}_TAG by digest (\"$ref\"); run install/pin-digests.sh first."
	fi
	for arch in amd64 arm64; do
		tar=$out/$file-linux-$arch.tar
		rm -f "$tar" "$tar.gz"
		if ! "${skopeo[@]}" copy --quiet --override-os linux --override-arch "$arch" \
			"docker://$repo@$digest" "docker-archive:$tar:$repo:$tag" </dev/null; then
			fail "$repo@$digest for linux/$arch could not be saved."
		fi
		[ -s "$tar" ] || fail "$(basename "$tar") is empty."
		want="$(config_of "$repo" "$digest" "$arch") $repo:$tag"
		got=$(tarball_image "$tar") || fail "$(basename "$tar") is no docker-archive with one image under one name."
		[ "$got" = "$want" ] || fail "$(basename "$tar") holds $got, not $want, which $repo@$digest names for linux/$arch."
		gzip -n -6 "$tar"
		printf '%s  %s:%s linux/%s %s\n' "$(basename "$tar.gz")" "$repo" "$tag" "$arch" "${want%% *}"
	done
done
