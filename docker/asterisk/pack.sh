#!/bin/bash
# Packs /stage$PREFIX into /out/neopbx-asterisk-<version>-linux-<arch>.tar.gz.
# The archive is the same for the same tree: sorted names, fixed times and
# owners, no gzip timestamp. Before that it writes share/neopbx/buildinfo.txt
# and share/neopbx/SOURCE.txt, which name the recipe ref and commit and the
# source bundle source-bundle.sh made, by registry reference and SHA-256.
#
# Usage: pack.sh <recipe dir> <git commit of the recipe, or "unknown">
set -euo pipefail

recipe=$1
commit=${2:-unknown}
. "$recipe/versions.env"

ref=$("$recipe/ref.sh" --dir "$recipe")
source_name=neopbx-asterisk-$ref-source.tar
source_ref=$("$recipe/ref.sh" --dir "$recipe" --image)-source
source_sum=$(cut -d' ' -f1 "/source/$source_name.sha256")
if [ "$(sha256sum < "/source/$source_name" | cut -d' ' -f1)" != "$source_sum" ]; then
	echo "pack: /source/$source_name does not match its .sha256 file" >&2
	exit 1
fi
repo_image=${source_ref%:*}
registry=${repo_image%%/*}
repo_path=${repo_image#*/}
if [ "$commit" != unknown ]; then
	recipe_url=https://github.com/neo-stk/neopbx/tree/$commit/docker/asterisk
else
	recipe_url=unknown
fi

root=/stage$PREFIX
arch=$(dpkg --print-architecture)

cat > "$root/share/neopbx/buildinfo.txt" <<EOF
asterisk_version=$ASTERISK_VERSION
asterisk_sha256=$ASTERISK_SHA256
pjproject_version=$PJPROJECT_VERSION
pjproject_sha256=$PJPROJECT_SHA256
libsrtp_version=$LIBSRTP_VERSION
libsrtp_sha256=$LIBSRTP_SHA256
tiff_version=$TIFF_VERSION
tiff_dsc_sha256=$TIFF_DSC_SHA256
opus_codec_commit=$OPUS_CODEC_COMMIT
recipe_ref=$ref
recipe_commit=$commit
recipe_url=$recipe_url
source_ref=$source_ref
source_digest=sha256:$source_sum
source_file=$source_name
arch=$arch
build_system=$(. /etc/os-release && echo "$ID $VERSION_ID")
glibc=$(ldd --version | head -n1 | awk '{ print $NF }')
apt_snapshot=$(cat /etc/neopbx-apt-snapshot)
prefix=$PREFIX
EOF

cat > "$root/share/neopbx/SOURCE.txt" <<EOF
NeoPBX's build of Asterisk $ASTERISK_VERSION, recipe $ref
Built from commit $commit of https://github.com/neo-stk/neopbx
(docker/asterisk: $recipe_url)

The complete corresponding source of this tree, and of the container image
$repo_image:$ref, which carries this tree on a Debian base, is one file:

  $source_name
  SHA-256 $source_sum

It holds the build recipe, the Asterisk, pjproject, libsrtp and Opus module
sources, the Ubuntu source packages of every library in lib/deps and the
Debian source packages of the image's base. NeoPBX publishes it next to the
image, in the same registry package, as long as the image is published:

  $source_ref

Download it with oras (https://oras.land):

  oras pull $source_ref

or with curl, by its SHA-256:

  token=\$(curl -fsS "https://$registry/token?scope=repository:$repo_path:pull" | sed 's/.*"token":"\([^"]*\)".*/\1/')
  curl -fL -H "Authorization: Bearer \$token" -o $source_name \\
    https://$registry/v2/$repo_path/blobs/sha256:$source_sum
  echo "$source_sum  $source_name" | sha256sum -c

A workflow run that built this tarball also keeps the file as the artifact
neopbx-asterisk-$ref-source-$arch next to the tarball.

share/neopbx/sources.txt lists every program and library file here with its
SHA-256, its sources and its licence. The licence texts are in
share/licenses/; share/licenses/common-licenses/ holds the texts the Debian
copyright files refer to as /usr/share/common-licenses/.
EOF

mkdir -p /out
out=/out/neopbx-asterisk-$ASTERISK_VERSION-linux-$arch.tar.gz
tar --sort=name --mtime="@$SOURCE_DATE_EPOCH" \
	--owner=0 --group=0 --numeric-owner \
	--pax-option=exthdr.name=%d/PaxHeaders/%f,delete=atime,delete=ctime \
	-C /stage -c "${PREFIX#/}" | gzip -n -9 > "$out"
(cd /out && sha256sum "$(basename "$out")" > "$(basename "$out").sha256")
echo "pack: $out ($(du -h "$out" | cut -f1)), source $source_ref (sha256:$source_sum)"
