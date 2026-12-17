#!/bin/bash
#
# Checks the tarballs install/bundled/build.sh made, on the system it runs
# on (CI runs it in a container of each system the native install takes,
# as root): each holds its program, licence and SOURCE; LiveKit SIP starts
# with the distribution's libraries the native install adds; Valkey
# answers only with its password, on 127.0.0.1 only, without writing to
# disk.
#
#   install/bundled/check.sh DIR

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
# shellcheck source=install/bundled/pins.env
. "$here/pins.env"
dir=${1:?usage: check.sh DIR}
arch=$(dpkg --print-architecture)
work=$(mktemp -d)
trap 'kill "$(cat "$work/valkey.pid" 2>/dev/null)" 2>/dev/null || true; rm -rf "$work"' EXIT
failures=0

check() {
	if [ "$2" = "$3" ]; then
		printf 'ok   %s\n' "$1"
	else
		printf 'FAIL %s\n  want: %s\n  got:  %s\n' "$1" "$2" "$3"
		failures=$((failures + 1))
	fi
}

export DEBIAN_FRONTEND=noninteractive
apt-get update -qq >/dev/null
apt-get install -y -qq --no-install-recommends libopus0 libopusfile0 libsoxr0 >/dev/null

sip=$dir/neopbx-livekit-sip-$LIVEKIT_SIP_VERSION-linux-$arch.tar.gz
valkey=$dir/neopbx-valkey-$VALKEY_VERSION-linux-$arch.tar.gz
for t in "$sip" "$valkey"; do
	check "$(basename "$t") matches its .sha256" ok "$(cd "$dir" && sha256sum -c --quiet "$(basename "$t").sha256" && echo ok)"
	tar -xzf "$t" -C "$work"
done

# has FILE: yes when the file is there
has() { [ -f "$1" ] && echo yes || echo no; }
check "LiveKit SIP has its licence, NOTICE and SOURCE with the pinned commit" "yes yes 1" \
	"$(has "$work/livekit-sip/LICENSE.txt") $(has "$work/livekit-sip/NOTICE") $(grep -c "$LIVEKIT_SIP_COMMIT" "$work/livekit-sip/SOURCE")"
check "LiveKit SIP carries the Go licence and one per Go module" "yes" \
	"$([ -f "$work/livekit-sip/licenses/go/LICENSE" ] && [ "$(find "$work/livekit-sip/licenses" -mindepth 2 -type d -name '*@*' | wc -l)" -gt 20 ] && echo yes || echo no)"
check "Valkey has its licence and SOURCE with the pinned commit" "yes 1" \
	"$(has "$work/valkey/COPYING") $(grep -c "$VALKEY_COMMIT" "$work/valkey/SOURCE")"
sip_help=$("$work/livekit-sip/bin/livekit-sip" --help 2>&1) && sip_ok=ok || sip_ok=$(tail -n 1 <<<"$sip_help")
check "LiveKit SIP starts on this system" ok "$sip_ok"
version=$("$work/valkey/bin/valkey-server" --version)
check "valkey-server is $VALKEY_VERSION" yes "$(grep -q "v=$VALKEY_VERSION sha=${VALKEY_COMMIT:0:8}" <<<"$version" && echo yes || echo no)"

# Valkey as the native install runs it: 127.0.0.1, a password, nothing on
# disk, a memory limit
password=$(head -c 24 /dev/urandom | od -An -tx1 | tr -d ' \n')
cat >"$work/valkey.conf" <<EOF
bind 127.0.0.1
port 16379
protected-mode yes
requirepass $password
save ""
appendonly no
maxmemory 64mb
dir $work
pidfile $work/valkey.pid
daemonize yes
EOF
"$work/valkey/bin/valkey-server" "$work/valkey.conf"
for _ in $(seq 1 50); do [ -s "$work/valkey.pid" ] && break; sleep 0.1; done
# ask COMMANDS...: Valkey's first answer line to the commands, in RESP
ask() {
	local reply
	exec 3<>/dev/tcp/127.0.0.1/16379
	printf '%s\r\n' "$@" >&3
	IFS= read -r -t 5 reply <&3 || true
	exec 3<&-
	printf '%s\n' "${reply%$'\r'}"
}
check "Valkey refuses a command without the password" "-NOAUTH Authentication required." "$(ask PING)"
check "Valkey answers with the password" "+OK" "$(ask "AUTH $password")"
check "Valkey listens on 127.0.0.1 only" "127.0.0.1:16379" \
	"$(awk 'NR > 1 && $4 == "0A" {print $2}' /proc/net/tcp /proc/net/tcp6 2>/dev/null | while read -r a; do
		ip=${a%:*} port=$((16#${a#*:}))
		[ "$port" = 16379 ] || continue
		if [ ${#ip} = 8 ]; then printf '%d.%d.%d.%d:%d\n' "0x${ip:6:2}" "0x${ip:4:2}" "0x${ip:2:2}" "0x${ip:0:2}" "$port"; else echo "[$ip]:$port"; fi
	done | sort -u | xargs)"
check "Valkey wrote nothing to disk" "" "$(cd "$work" && ls -- *.rdb *.aof appendonlydir 2>/dev/null)"

[ "$failures" -eq 0 ] || { printf '%d failed\n' "$failures"; exit 1; }
printf 'all passed\n'
