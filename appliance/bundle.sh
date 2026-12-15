#!/bin/bash
#
# Makes the appliance bundle of one version (docs/vm-image.md): the file the
# VM image's update service installs, a release's asset and the file an
# admin uploads.
#
#   appliance/bundle.sh --from DIST --releasesign BIN --out FILE [--commit SHA]
#
# DIST is the native install's --from layout (the server binary and the
# Asterisk tarball for amd64 with their .sha256, sounds/), as for build.sh.
# BIN is a build of neopbx-server/cmd/releasesign; it signs with the key in
# the variable RELEASE_SIGNING_KEY. The bundle holds install/neopbx.sh,
# dist/ and appliance/ (apply.sh and rootfs/) of this checkout, laid out as
# apply.sh takes them.

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/.." && pwd)
FROM="" BIN="" OUT="" COMMIT=""

die() {
	printf 'bundle.sh: %s\n' "$*" >&2
	exit 1
}

while [ $# -gt 0 ]; do
	case "$1" in
	--from) FROM=${2:?} && shift ;;
	--releasesign) BIN=${2:?} && shift ;;
	--out) OUT=${2:?} && shift ;;
	--commit) COMMIT=${2:?} && shift ;;
	-h | --help) sed -n '3,15s/^# \{0,1\}//p' "$0" && exit 2 ;;
	*) die "unknown argument $1" ;;
	esac
	shift
done
[ -n "$FROM" ] && [ -n "$BIN" ] && [ -n "$OUT" ] || die "--from, --releasesign and --out are needed."
[ -n "${RELEASE_SIGNING_KEY:-}" ] || die "RELEASE_SIGNING_KEY is empty: a bundle is never made unsigned."

server=$(find "$FROM" -maxdepth 1 -name 'neopbx-server-*-linux-amd64' -type f | head -n 1)
[ -n "$server" ] || die "$FROM has no neopbx-server-VERSION-linux-amd64."
version=${server##*/neopbx-server-}
version=${version%-linux-amd64}

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
mkdir -p "$stage/install" "$stage/dist/sounds" "$stage/appliance"
cp "$repo/install/neopbx.sh" "$stage/install/"
cp "$FROM"/neopbx-server-*-linux-amd64 "$FROM"/neopbx-server-*-linux-amd64.sha256 \
	"$FROM"/neopbx-asterisk-*-linux-amd64.tar.gz "$FROM"/neopbx-asterisk-*-linux-amd64.tar.gz.sha256 "$stage/dist/"
if [ -d "$FROM/sounds" ]; then
	cp "$FROM"/sounds/*.tar.gz "$stage/dist/sounds/" 2>/dev/null || true
fi
rmdir "$stage/dist/sounds" 2>/dev/null || true
cp -R "$here/apply.sh" "$here/rootfs" "$stage/appliance/"
rm -f "$OUT"
"$BIN" bundle -dir "$stage" -version "$version" -commit "$COMMIT" -arch amd64 -out "$OUT"
