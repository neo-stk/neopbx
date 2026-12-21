#!/bin/bash
# Packs the complete corresponding source of the tarball and of the image
# into /source/neopbx-asterisk-<ref>-source.tar, with a .sha256 file:
#
#   recipe/     this folder as the build saw it (what ref.sh hashes)
#   upstream/   the Asterisk, pjproject and libsrtp release tarballs and the
#               two files of the Opus module, as fetch.sh verified them
#   ubuntu/     the Ubuntu source packages of the bundled libraries,
#               including the libtiff source the build patches and rebuilds
#   debian/     the Debian source packages of the image's base
#   SOURCES     "<source>=<version> <file> <sha256> <origin>" for every file
#   README.txt  what the bundle is and how to rebuild from it
#
# The bundle depends only on the recipe and the sources it names, not on the
# commit or the architecture: amd64 and arm64 builds of one ref make the same
# file. The tarball names its SHA-256. Stops when the recipe does not hash to
# the ref the workflow passes, or when check-sources.sh finds a gap.
#
# Usage: source-bundle.sh <recipe dir> <ubuntu sources> <debian sources> <ref|unknown>
#   <ubuntu sources>, <debian sources>: what fetch-sources.sh wrote
set -euo pipefail

recipe=$1
ubuntu=$2
debian=$3
want_ref=$4
. "$recipe/versions.env"

ref=$("$recipe/ref.sh" --dir "$recipe")
if [ "$want_ref" != unknown ] && [ "$want_ref" != "$ref" ]; then
	echo "source-bundle: the build was asked for recipe $want_ref, but its files hash to $ref" >&2
	exit 1
fi
name=neopbx-asterisk-$ref-source

# A tree of links; tar -h stores the files they point to.
tmp=$(mktemp -d)
dir=$tmp/$name
mkdir -p "$dir/upstream/asterisk-opus" "$dir/ubuntu" "$dir/debian"
cp -a "$recipe" "$dir/recipe"

sources=$tmp/SOURCES
: > "$sources"
add() { # <id> <path in the bundle> <file> <origin>
	ln -s "$3" "$dir/$2"
	echo "$1 $2 $(sha256sum < "$3" | cut -d' ' -f1) $4" >> "$sources"
}

(cd "$recipe" && find . -type f | sed 's|^\./||') | while read -r f; do
	echo "recipe=$ref recipe/$f $(sha256sum < "$recipe/$f" | cut -d' ' -f1) -" >> "$sources"
done

ast=asterisk-$ASTERISK_VERSION.tar.gz
add "asterisk=$ASTERISK_VERSION" "upstream/$ast" "/src/$ast" "$ASTERISK_URL"
add "asterisk=$ASTERISK_VERSION" "upstream/$ast.asc" "/src/$ast.asc" "$ASTERISK_URL.asc"
pj=pjproject-$PJPROJECT_VERSION.tar.bz2
add "pjproject=$PJPROJECT_VERSION" "upstream/$pj" "/src/$pj" "$PJPROJECT_URL"
srtp=libsrtp-$LIBSRTP_VERSION.tar.gz
add "libsrtp=$LIBSRTP_VERSION" "upstream/$srtp" "/src/$srtp" "$LIBSRTP_URL"
for f in codec_opus_open_source.c ex_opus.h; do
	add "asterisk-opus=$OPUS_CODEC_COMMIT" "upstream/asterisk-opus/$f" "/src/opus/$f" "$OPUS_CODEC_URL/$f"
done
tiff_url=https://snapshot.ubuntu.com/ubuntu/$(cat /etc/neopbx-apt-snapshot)/pool/main/t/tiff
for f in "tiff_$TIFF_VERSION.dsc" "tiff_$TIFF_UPSTREAM_VERSION.orig.tar.gz" \
	"tiff_$TIFF_UPSTREAM_VERSION.orig.tar.gz.asc" "tiff_$TIFF_VERSION.debian.tar.xz"; do
	add "ubuntu:tiff=$TIFF_VERSION" "ubuntu/$f" "/src/tiff/$f" "$tiff_url/$f"
done
for d in "$ubuntu:ubuntu" "$debian:debian"; do
	from=${d%:*}
	dist=${d##*:}
	while read -r id file sum url; do
		ln -s "$from/$file" "$dir/$file"
		echo "$id $file $sum $url" >> "$sources"
	done < "$from/SOURCES.$dist"
done
LC_ALL=C sort -o "$dir/SOURCES" "$sources"

cat > "$dir/README.txt" <<EOF
NeoPBX's build of Asterisk $ASTERISK_VERSION, recipe $ref: complete corresponding source

This file is the source of the tarballs
neopbx-asterisk-$ref-linux-<arch>.tar.gz and of the image
$("$recipe/ref.sh" --dir "$recipe" --image), for amd64 and arm64.

recipe/     The build recipe, docker/asterisk of the NeoPBX repository
            (https://github.com/neo-stk/neopbx): the Dockerfile, every
            script, patch, pin and config the build uses. Its files hash to
            the ref $ref (recipe/ref.sh --dir recipe).
upstream/   The Asterisk, pjproject and libsrtp release tarballs and the
            two files of the open-source Opus module, unchanged.
ubuntu/     The Ubuntu 22.04 source packages of every library in the
            tarball's lib/deps, from the archive snapshot named in
            recipe/packages.sh. libtiff is rebuilt from its source here.
debian/     The Debian source packages of every package in the image's
            Debian base, including those named in Built-Using fields.
SOURCES     One line per file: <source>=<version> <file> <sha256> <origin>.

The tarball's share/neopbx/sources.txt maps each program and library file
to its sources and licence; recipe/manifest.txt has the rules it follows.
The licence texts are in the tarball under share/licenses/.

Rebuild, with Docker and network access to the snapshot archives:

  tar -xf $name.tar
  cd $name/recipe
  docker build --target tarball --output type=local,dest=../dist .
  docker build --target image --tag neopbx-asterisk:rebuilt .

Build a modified version the same way after changing files in recipe/;
recipe/build.sh shows where each upstream source is unpacked. The build
downloads the files in upstream/, ubuntu/ and debian/ again and checks them
against the SHA-256 pins in recipe/versions.env and the snapshots' signed
indexes, so it makes this same bundle.
EOF

"$recipe/check-sources.sh" "/stage$PREFIX" "$dir"

mkdir -p /source
tar --sort=name --mtime="@$SOURCE_DATE_EPOCH" \
	--owner=0 --group=0 --numeric-owner --mode='u=rwX,go=rX' \
	--pax-option=exthdr.name=%d/PaxHeaders/%f,delete=atime,delete=ctime \
	--dereference -C "$tmp" -cf "/source/$name.tar" "$name"
(cd /source && sha256sum "$name.tar" > "$name.tar.sha256")
rm -rf "$tmp"
echo "source-bundle: /source/$name.tar ($(du -h "/source/$name.tar" | cut -f1))"
