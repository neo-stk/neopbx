#!/bin/bash
#
# Tests install/sbc/install.sh and the unit on a system that boots systemd,
# in a throwaway privileged container (as install/test/native-container.sh
# does for the server):
#
#   install/sbc/test.sh IMAGE DIST
#
# IMAGE is the system (debian:12, ubuntu:24.04, ...), DIST the folder
# install/sbc/build.sh filled. The container is removed at the end.
#
# The checks: the unit in the script is the unit file; the script refuses
# to run without a version or a binary; it installs without a pairing and
# the unit then stays off; a failed pairing says so; a paired gateway runs
# as its own user, holds the SIP and provisioning ports (80 without root),
# keeps its state private and answers neopbx-sbc status; a second run
# keeps the pairing; --uninstall --purge leaves nothing behind.

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
image=${1:?usage: test.sh IMAGE DIST}
dist=$(cd "${2:?usage: test.sh IMAGE DIST}" && pwd)
prefix=${SBC_TEST_PREFIX:-neopbx-sbc-test-}
tag=$prefix$(tr -c 'a-z0-9\n' - <<<"$image")
name=$prefix$$

# The unit the script writes is the unit file, line for line
diff -u "$here/neopbx-sbc.service" <(sed -n "/^cat >\"\$UNIT.new\" <<'UNIT'$/,/^UNIT$/p" "$here/install.sh" | sed '1d;$d') ||
	{
		echo "install.sh writes another unit than install/sbc/neopbx-sbc.service"
		exit 1
	}

# The build for this machine: the container runs the host's architecture
case "$(uname -m)" in
x86_64) arch=amd64 ;;
aarch64) arch=arm64 ;;
armv7l) arch=armv7 ;;
*)
	echo "no gateway build for $(uname -m)"
	exit 1
	;;
esac
bin=$(find "$dist" -maxdepth 1 -name "neopbx-sbc-*-linux-$arch" | head -n1)
[ -n "$bin" ] || {
	echo "no neopbx-sbc-*-linux-$arch in $dist"
	exit 1
}

cleanup() {
	docker rm -f "$name" >/dev/null 2>&1 || true
}
trap cleanup EXIT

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
		ca-certificates curl iproute2 procps passwd >/dev/null \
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

docker run -d --name "$name" --privileged --cgroupns=private \
	--tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
	-v "$here:/src:ro" -v "$bin:/dist/neopbx-sbc:ro" \
	"$tag" >/dev/null

for _ in $(seq 1 60); do
	state=$(docker exec "$name" systemctl is-system-running 2>/dev/null || true)
	case "$state" in running | degraded) break ;; esac
	sleep 1
done
echo "=== $image ($arch): systemd is $state"

docker exec -i "$name" bash -s <<'EOF'
set -Eeuo pipefail
fail() { echo "FAIL: $*"; exit 1; }
ok() { echo "ok: $*"; }

# within SECONDS CMD... runs CMD until it succeeds or the time is up
within() {
	local until=$((SECONDS + $1))
	shift
	until "$@" >/dev/null 2>&1; do
		[ $SECONDS -lt $until ] || return 1
		sleep 0.5
	done
}

# Docker lets every user bind low ports in a container; a real system does
# not, and the unit's capability is what lets the gateway take port 80.
sysctl -qw net.ipv4.ip_unprivileged_port_start=1024

if out=$(sh /src/install.sh 2>&1); then fail "it ran without a version or a binary"; fi
grep -q -- "--version" <<<"$out" || fail "no word on --version: $out"
ok "refuses to guess the version"

sh /src/install.sh --from /dist/neopbx-sbc >/tmp/first.log 2>&1 || { cat /tmp/first.log; fail "the first install"; }
grep -q "not paired" /tmp/first.log || fail "it does not say that it is not paired"
/usr/local/bin/neopbx-sbc version | grep -q '^neopbx-sbc ' || fail "the binary does not run"
id neopbx-sbc >/dev/null || fail "no user neopbx-sbc"
[ "$(systemctl is-enabled neopbx-sbc)" = enabled ] || fail "the unit is not enabled"
systemctl start neopbx-sbc
! systemctl is-active --quiet neopbx-sbc || fail "the unit runs without a pairing"
ok "installs without a pairing, and the unit waits for one"

if out=$(sh /src/install.sh --from /dist/neopbx-sbc --server https://127.0.0.1:9 --code AAAA-BBBB-CCCC-DDDD-EEEE 2>&1); then
	fail "a pairing with no server succeeded"
fi
grep -q "pairing failed" <<<"$out" || fail "the failed pairing is not named: $out"
[ ! -e /var/lib/neopbx-sbc/state.json ] || fail "a failed pairing left a state"
ok "a failed pairing says so and leaves no state"

# A paired gateway whose server does not answer (TEST-NET-1): it runs,
# holds its ports and retries the tunnel.
mkdir -p /var/lib/neopbx-sbc
umask 077
cat >/var/lib/neopbx-sbc/state.json <<'JSON'
{"server": "https://192.0.2.10", "site_id": "1", "site_name": "Test", "secret": "not-a-real-secret",
 "tunnel_port": 0, "pins": [], "settings": {"provisioning_port": 3377, "provisioning_http_port": 80}}
JSON
sh /src/install.sh --from /dist/neopbx-sbc >/tmp/second.log 2>&1 || { cat /tmp/second.log; fail "the second install"; }
within 30 systemctl is-active --quiet neopbx-sbc || { journalctl -u neopbx-sbc --no-pager | tail -20; fail "the paired gateway does not run"; }
within 30 neopbx-sbc status || { journalctl -u neopbx-sbc --no-pager | tail -20; fail "status does not answer"; }
neopbx-sbc status | grep -q '^tunnel: down' || fail "status: $(neopbx-sbc status)"
[ "$(ps -o user= -C neopbx-sbc | head -n1 | tr -d ' ')" = neopbx-sbc ] || fail "it does not run as neopbx-sbc"
within 10 sh -c 'ss -Hlun | grep -q ":5060 "' || fail "it does not hold UDP 5060"
within 10 sh -c 'ss -Hltn | grep -q ":5060 "' || fail "it does not hold TCP 5060"
within 10 sh -c 'ss -Hltn | grep -q ":3377 "' || fail "it does not hold TCP 3377"
within 10 sh -c 'ss -Hltn | grep -q ":80 "' || { journalctl -u neopbx-sbc --no-pager | tail -5; fail "it does not hold TCP 80"; }
[ "$(stat -c '%U %a' /var/lib/neopbx-sbc)" = "neopbx-sbc 700" ] || fail "state folder: $(stat -c '%U %a' /var/lib/neopbx-sbc)"
[ "$(stat -c '%U %a' /var/lib/neopbx-sbc/state.json)" = "neopbx-sbc 600" ] || fail "state file: $(stat -c '%U %a' /var/lib/neopbx-sbc/state.json)"
! journalctl -u neopbx-sbc --no-pager | grep -q not-a-real-secret || fail "the log holds the secret"
ok "a paired gateway runs as its user, holds 5060, 3377 and 80, keeps its state private and answers status"

systemctl restart neopbx-sbc
within 30 neopbx-sbc status || fail "no status after a restart"
ok "it comes back after a restart"

# The folder is the gateway's: what it puts there cannot change a file outside of it
echo outside >/root/outside
chmod 0644 /root/outside
mv /var/lib/neopbx-sbc/state.json /var/lib/neopbx-sbc/state.kept
ln -s /root/outside /var/lib/neopbx-sbc/state.json
if out=$(sh /src/install.sh --from /dist/neopbx-sbc 2>&1); then fail "it took a state that is not the gateway's"; fi
grep -q "not the gateway's own file" <<<"$out" || fail "the state is not named: $out"
[ "$(stat -c '%U %a' /root/outside)" = "root 644" ] || fail "a file outside the state folder changed: $(stat -c '%U %a' /root/outside)"
mv -f /var/lib/neopbx-sbc/state.kept /var/lib/neopbx-sbc/state.json
sh /src/install.sh --from /dist/neopbx-sbc >/dev/null 2>&1 || fail "the install after it"
ok "the installer changes nothing outside the gateway's folder"

sh /src/install.sh --uninstall --purge >/dev/null
[ ! -e /usr/local/bin/neopbx-sbc ] || fail "the binary is left"
[ ! -e /etc/systemd/system/neopbx-sbc.service ] || fail "the unit is left"
[ ! -e /var/lib/neopbx-sbc ] || fail "the state is left"
! id neopbx-sbc >/dev/null 2>&1 || fail "the user is left"
ok "--uninstall --purge leaves nothing"
EOF
echo "=== $image: the gateway's install passed"
