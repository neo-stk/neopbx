#!/bin/bash
#
# The release's publish job checks vm-release's files before it ships them
# or signs a bundle from them (#821):
#
#   SUMS="$(vm-release's output)" appliance/release-check.sh DIR SERVER_BINARY
#
# - every file in DIR (the artifact vm-release) has the SHA-256 vm-release
#   printed in SUMS, and no file is missing or extra: the images are the
#   ones it booted and checked, byte for byte;
# - the server binary the images and the bundle were made from
#   (DIR/layout/neopbx-server-*-linux-amd64) is SERVER_BINARY, the binary
#   the release ships and its manifest signs;
# - the Asterisk tarball in the layout has the SHA-256 install/neopbx.sh
#   pins (ASTERISK_PIN replaces that pin in the tests).

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
dir=${1:?usage: SUMS=... release-check.sh DIR SERVER_BINARY}
binary=${2:?usage: SUMS=... release-check.sh DIR SERVER_BINARY}

fail() {
	printf 'release-check: %s\n' "$*" >&2
	exit 1
}

[ -n "${SUMS:-}" ] || fail "vm-release printed no sums, so nothing can be checked."
got=$(cd "$dir" && find . -type f | sort | xargs sha256sum)
if [ "$got" != "$SUMS" ]; then
	diff <(printf '%s\n' "$SUMS") <(printf '%s\n' "$got") >&2 || true
	fail "$dir is not what vm-release checked."
fi

servers=("$dir"/layout/neopbx-server-*-linux-amd64)
[ ${#servers[@]} -eq 1 ] && [ -f "${servers[0]}" ] || fail "$dir/layout has not exactly one neopbx-server-VERSION-linux-amd64."
cmp -s "${servers[0]}" "$binary" ||
	fail "the server binary in the images and the bundle ($(basename "${servers[0]}")) is not the release's $(basename "$binary")."

pin=${ASTERISK_PIN:-$(sed -n 's/^PIN_ASTERISK_AMD64="\(sha256:[0-9a-f]\{64\}\)"$/\1/p' "$here/../install/neopbx.sh")}
[ -n "$pin" ] || fail "install/neopbx.sh pins no amd64 Asterisk tarball."
tarballs=("$dir"/layout/neopbx-asterisk-*-linux-amd64.tar.gz)
[ ${#tarballs[@]} -eq 1 ] && [ -f "${tarballs[0]}" ] || fail "$dir/layout has not exactly one Asterisk tarball."
[ "sha256:$(sha256sum <"${tarballs[0]}" | cut -d' ' -f1)" = "$pin" ] ||
	fail "the Asterisk tarball in the layout does not have the SHA-256 install/neopbx.sh pins."
echo "release-check: vm-release's files are the ones it checked, built from the release's server binary and the pinned Asterisk tarball"
