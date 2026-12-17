#!/bin/bash
#
# Builds one of the programs install/bundled/pins.env pins into a tarball
# for the native install (#2257), for this machine's architecture:
#
#   install/bundled/build.sh livekit-sip OUT   neopbx-livekit-sip-VERSION-linux-ARCH.tar.gz
#   install/bundled/build.sh valkey OUT        neopbx-valkey-VERSION-linux-ARCH.tar.gz
#
# It runs in a container of BUILD_IMAGE (the oldest system the native
# install takes) with Docker, and needs nothing else on the machine but the
# Go toolchain for LiveKit SIP (GOROOT, or the go on PATH). Inside, the
# network reaches the distribution's packages, the Go module proxy and its
# checksum database (LiveKit SIP), and GitHub for Valkey's commit, nothing
# else.
#
# Each tarball holds NAME/bin/PROGRAM, the project's licence and NOTICE,
# the licences of everything linked into it (licenses/), and SOURCE: the
# commit it was built from and how to build it again. The tar is
# reproducible from the same inputs (sorted, no owners, no times).

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=install/bundled/pins.env
. "$here/pins.env"

fail() {
	printf 'bundled/build.sh: %s\n' "$*" >&2
	exit 1
}

# ---- Inside the build container ----

# stage_licence FROM_DIR TO_DIR: the licence, copying and notice files of
# a source tree; fails when there is none
stage_licence() {
	local f n=0
	mkdir -p "$2"
	for f in "$1"/LICENSE* "$1"/LICENCE* "$1"/COPYING* "$1"/NOTICE* "$1"/License* "$1"/license*; do
		[ -f "$f" ] || continue
		# Licence texts only, not a source file named like one (license_test.go)
		case "$f" in *.go | *.c | *.h | *.sh | *.py) continue ;; esac
		cp "$f" "$2/"
		n=$((n + 1))
	done
	[ "$n" -gt 0 ]
}

build_livekit_sip() {
	local stage=$1 dl dir sum hash missing=() path dir_of
	apt-get install -y -qq --no-install-recommends pkg-config libopus-dev libopusfile-dev libsoxr-dev >/dev/null
	export GOTOOLCHAIN=local GOFLAGS=-mod=readonly GOPATH=/tmp/gopath CGO_ENABLED=1
	dl=$(cd /tmp && go mod download -json "github.com/livekit/sip@v$LIVEKIT_SIP_VERSION")
	sum=$(sed -n 's/^\t"Sum": "\(.*\)",$/\1/p' <<<"$dl")
	hash=$(sed -n 's/^\t\t"Hash": "\(.*\)",*$/\1/p' <<<"$dl")
	dir=$(sed -n 's/^\t"Dir": "\(.*\)",$/\1/p' <<<"$dl")
	[ "$sum" = "$LIVEKIT_SIP_SUM" ] || fail "github.com/livekit/sip@v$LIVEKIT_SIP_VERSION has the sum $sum, not the pinned $LIVEKIT_SIP_SUM."
	[ "$hash" = "$LIVEKIT_SIP_COMMIT" ] || fail "the module proxy says v$LIVEKIT_SIP_VERSION is commit $hash, not the pinned $LIVEKIT_SIP_COMMIT."
	cp -R "$dir" /tmp/sip
	chmod -R u+w /tmp/sip
	cd /tmp/sip
	go mod verify >/dev/null
	go build -trimpath -ldflags "-s -w -X github.com/livekit/sip/version.Version=$LIVEKIT_SIP_VERSION" -o "$stage/bin/livekit-sip" ./cmd/livekit-sip
	stage_licence /tmp/sip "$stage" || fail "LiveKit SIP's source has no licence file."
	# The Go modules and the Go standard library linked into the binary
	stage_licence "$(go env GOROOT)" "$stage/licenses/go" || fail "the Go toolchain has no licence file."
	while IFS=$'\t' read -r path dir_of; do
		stage_licence "$dir_of" "$stage/licenses/$path" && continue
		case " $LICENCE_IN_README " in
		*" ${path%@*} "*) [ -f "$dir_of/README.md" ] && cp "$dir_of/README.md" "$stage/licenses/$path/README.md" && continue ;;
		esac
		missing+=("$path")
	done < <(go list -deps -f '{{with .Module}}{{if not .Main}}{{with .Replace}}{{.Path}}@{{.Version}}{{"\t"}}{{.Dir}}{{else}}{{.Path}}@{{.Version}}{{"\t"}}{{.Dir}}{{end}}{{end}}{{end}}' ./cmd/livekit-sip | sort -u)
	[ ${#missing[@]} -eq 0 ] || fail "these Go modules in LiveKit SIP have no licence file: ${missing[*]}"
	# The distribution's libraries it links stay the distribution's (libsoxr
	# is LGPL); the native install takes them from its own packages
	cat >"$stage/SOURCE" <<EOF
LiveKit SIP $LIVEKIT_SIP_VERSION, built by NeoPBX for its native install.
Source: github.com/livekit/sip at commit $LIVEKIT_SIP_COMMIT (tag v$LIVEKIT_SIP_VERSION),
module sum $LIVEKIT_SIP_SUM, built on $BUILD_IMAGE
with Go $(go env GOVERSION) and the distribution's libopus, libopusfile and libsoxr, which it
links at run time (the native install adds libopus0, libopusfile0 and libsoxr0).
Build it again from a NeoPBX checkout: install/bundled/build.sh livekit-sip OUT
EOF
}

build_valkey() {
	local stage=$1
	apt-get install -y -qq --no-install-recommends git make >/dev/null
	git init -q /tmp/valkey
	cd /tmp/valkey
	git fetch -q --depth 1 https://github.com/valkey-io/valkey "$VALKEY_COMMIT"
	git checkout -q FETCH_HEAD
	[ "$(git rev-parse HEAD)" = "$VALKEY_COMMIT" ] || fail "GitHub gave Valkey commit $(git rev-parse HEAD), not $VALKEY_COMMIT."
	# The build ID from the commit's time, not the machine's name and clock,
	# so the same commit gives the same binary
	SOURCE_DATE_EPOCH=$(git log -1 --format=%ct) make -j"$(nproc)" BUILD_TLS=no USE_SYSTEMD=no >/tmp/valkey-make.log 2>&1 || {
		tail -n 40 /tmp/valkey-make.log >&2
		fail "Valkey's build failed."
	}
	install -D -m 0755 src/valkey-server "$stage/bin/valkey-server"
	strip "$stage/bin/valkey-server"
	stage_licence /tmp/valkey "$stage" || fail "Valkey's source has no licence file."
	cat >"$stage/SOURCE" <<EOF
Valkey $VALKEY_VERSION (valkey-server only), built by NeoPBX for its native install.
Source: github.com/valkey-io/valkey at commit $VALKEY_COMMIT (tag $VALKEY_VERSION),
built on $BUILD_IMAGE with make BUILD_TLS=no USE_SYSTEMD=no; jemalloc and Lua from its deps/
are linked in, under the licences in COPYING.
Build it again from a NeoPBX checkout: install/bundled/build.sh valkey OUT
EOF
}

inside() {
	local name=$1 out=$2 version arch stage
	export DEBIAN_FRONTEND=noninteractive
	apt-get update -qq >/dev/null
	apt-get install -y -qq --no-install-recommends ca-certificates gcc libc6-dev binutils >/dev/null
	arch=$(dpkg --print-architecture)
	case "$name" in
	livekit-sip) version=$LIVEKIT_SIP_VERSION ;;
	valkey) version=$VALKEY_VERSION ;;
	esac
	stage=/tmp/stage/$name
	mkdir -p "$stage/bin"
	"build_${name//-/_}" "$stage"
	tar --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -C /tmp/stage -cf - "$name" |
		gzip -n -9 >"$out/neopbx-$name-$version-linux-$arch.tar.gz"
	(cd "$out" && sha256sum "neopbx-$name-$version-linux-$arch.tar.gz" >"neopbx-$name-$version-linux-$arch.tar.gz.sha256")
	chown "$HOST_UID:$HOST_GID" "$out"/neopbx-"$name"-* 2>/dev/null || true
	cat "$out/neopbx-$name-$version-linux-$arch.tar.gz.sha256"
}

# ---- On the machine ----

if [ "${1:-}" = --inside ]; then
	shift
	inside "$@"
	exit
fi

name=${1:?usage: build.sh livekit-sip|valkey OUT}
out=${2:?usage: build.sh livekit-sip|valkey OUT}
case "$name" in livekit-sip | valkey) ;; *) fail "build livekit-sip or valkey, not $name." ;; esac
mkdir -p "$out"
out=$(cd "$out" && pwd)
repo=$(cd "$here/../.." && pwd)
mounts=(-v "$repo/install/bundled:/bundled:ro" -v "$out:/out")
if [ "$name" = livekit-sip ]; then
	goroot=${GOROOT:-$(go env GOROOT 2>/dev/null || true)}
	[ -x "$goroot/bin/go" ] || fail "LiveKit SIP needs a Go toolchain: set GOROOT or put go on PATH."
	mounts+=(-v "$goroot:/usr/local/go:ro" -e PATH=/usr/local/go/bin:/usr/sbin:/usr/bin:/sbin:/bin)
fi
docker run --rm "${mounts[@]}" -e HOST_UID="$(id -u)" -e HOST_GID="$(id -g)" "$BUILD_IMAGE" \
	bash /bundled/build.sh --inside "$name" /out </dev/null
