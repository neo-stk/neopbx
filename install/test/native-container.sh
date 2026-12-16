#!/bin/bash
#
# Runs native-e2e.sh in a throwaway container that boots systemd, so the
# native install can be tested on each supported system on one machine:
# the container has its own network (no port of the host is taken) and its
# own cgroup tree for systemd to manage. It needs Docker on a host with
# cgroup v2 and runs the container privileged; the container is removed at
# the end.
#
#   install/test/native-container.sh IMAGE FIRST SECOND
#
# IMAGE is the system: debian:12, debian:13, ubuntu:22.04 or ubuntu:24.04.
# FIRST and SECOND are what native-e2e.sh takes.

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
image=${1:?usage: native-container.sh IMAGE FIRST SECOND}
first=$(cd "${2:?usage: native-container.sh IMAGE FIRST SECOND}" && pwd)
second=$(cd "${3:?usage: native-container.sh IMAGE FIRST SECOND}" && pwd)
prefix=${NATIVE_TEST_PREFIX:-neopbx-native-}
tag=$prefix$(tr -c 'a-z0-9\n' - <<<"$image")
name=$prefix$$

cleanup() {
	docker rm -f "$name" >/dev/null 2>&1 || true
}
trap cleanup EXIT

# The system as a server has it: systemd as init, and the tools the
# installer expects on a Debian or Ubuntu server (nftables for the
# firewall helper), with python3 for the firewall test. Nothing of NeoPBX.
# A failed package step fails the build (apt tries each download again),
# the build is tried three times, and its output is shown when it fails:
# an image without systemd used to fail later at "docker run" with no word
# about apt (#1001).
build_image() {
	docker build -q -t "$tag" --build-arg BASE="$image" - <<'EOF'
ARG BASE
FROM ${BASE}
ENV container=docker DEBIAN_FRONTEND=noninteractive
RUN apt-get -o Acquire::Retries=5 update -q \
	&& apt-get -o Acquire::Retries=5 install -y -q --no-install-recommends systemd systemd-sysv dbus \
		ca-certificates curl iproute2 logrotate procps nftables python3 >/dev/null \
	&& rm -rf /var/lib/apt/lists/* \
	&& test -x /sbin/init
RUN systemctl mask getty@tty1.service console-getty.service systemd-firstboot.service >/dev/null 2>&1 || true
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
EOF
}
built=0
for try in 1 2 3; do
	if out=$(build_image 2>&1); then
		built=1
		break
	fi
	printf 'The test image did not build (try %s of 3):\n%s\n' "$try" "$out" >&2
	sleep $((try * 20))
done
[ "$built" = 1 ] || exit 1

# privileged: systemd mounts, and the units' sandboxing makes namespaces.
# A private cgroup namespace gives systemd its own writable cgroup tree.
docker run -d --name "$name" --privileged --cgroupns=private \
	--tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
	-v "$repo/install:/src/install:ro" \
	-v "$first:/artifacts/first:ro" -v "$second:/artifacts/second:ro" \
	"$tag" >/dev/null

for _ in $(seq 1 60); do
	state=$(docker exec "$name" systemctl is-system-running 2>/dev/null || true)
	case "$state" in running | degraded) break ;; esac
	sleep 1
done
echo "=== $image: systemd is $state"
docker exec "$name" sh -c '. /etc/os-release && echo "$PRETTY_NAME, systemd $(systemctl --version | head -n1 | cut -d" " -f2)"'

docker exec "$name" bash /src/install/test/native-e2e.sh /artifacts/first /artifacts/second
