#!/bin/sh
# Installs the build dependencies in the build container (Ubuntu 22.04, the
# oldest glibc of the supported systems). Packages come from a fixed snapshot
# of the Ubuntu archive, so the same recipe gets the same package versions.
# Move SNAPSHOT forward to pick up security fixes in the libraries the
# tarball carries; that changes the image tag.
set -eu

SNAPSHOT=20261201T000000Z

export DEBIAN_FRONTEND=noninteractive

# The snapshot server speaks HTTPS only. The base image has no CA
# certificates yet, so take them from the image's own sources first. They
# only open the TLS connection; apt still checks the archive's signatures.
apt-get update -qq
apt-get install -y -qq --no-install-recommends ca-certificates >/dev/null

cat > /etc/apt/sources.list <<EOF
deb [check-valid-until=no] https://snapshot.ubuntu.com/ubuntu/$SNAPSHOT jammy main universe
deb [check-valid-until=no] https://snapshot.ubuntu.com/ubuntu/$SNAPSHOT jammy-updates main universe
deb [check-valid-until=no] https://snapshot.ubuntu.com/ubuntu/$SNAPSHOT jammy-security main universe
EOF
rm -f /etc/apt/sources.list.d/*

apt-get update -qq
apt-get install -y -qq --no-install-recommends \
	build-essential \
	bzip2 \
	curl \
	file \
	gnupg \
	libdeflate-dev \
	libedit-dev \
	libjansson-dev \
	libjpeg-dev \
	liblzma-dev \
	libogg-dev \
	libopus-dev \
	libspandsp-dev \
	libsqlite3-dev \
	libssl-dev \
	libvorbis-dev \
	libwebp-dev \
	libxml2-dev \
	libxslt1-dev \
	libzstd-dev \
	patch \
	patchelf \
	pkg-config \
	uuid-dev \
	xz-utils \
	zlib1g-dev \
	>/dev/null
rm -rf /var/lib/apt/lists/*
echo "$SNAPSHOT" > /etc/neopbx-apt-snapshot
