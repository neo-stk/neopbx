#!/bin/bash
#
# Updates the NeoPBX VM image through the console's routes and checks what
# the admin sees (docs/vm-image.md):
#
#   appliance/test/update.sh IMAGE.qcow2 OLD NEW GOOD.tar BROKEN.tar
#
# IMAGE runs version OLD and trusts the key GOOD.tar and BROKEN.tar are
# signed with. GOOD.tar is the bundle of version NEW; BROKEN.tar names the
# same version, but its server never starts. The checks, each through the
# routes the Updates page calls, with the owner signed in and stepped up:
#
#   - the broken bundle installs, does not answer, and the update service
#     puts OLD back by itself: the page says rolled_back, OLD answers and
#     the owner still signs in
#   - the good bundle installs: the page shows the steps while it runs,
#     NEW answers, connected to Asterisk, the owner signs in with the same
#     password, and the page offers to go back to OLD
#   - Go back puts OLD back: went_back, OLD answers, the owner signs in
#
# The test talks to the VM over HTTPS (443), as an admin does: the plain
# port answers inside the VM only. The image stays as it is; the VM writes
# to an overlay. APPLIANCE_TEST_PORT (default 18100) is the first of two
# ports on 127.0.0.1 it uses.

set -Eeuo pipefail

usage="usage: update.sh IMAGE.qcow2 OLD NEW GOOD.tar BROKEN.tar"
image=$(readlink -f "${1:?$usage}")
old=${2:?$usage}
new=${3:?$usage}
good=$(readlink -f "${4:?$usage}")
broken=$(readlink -f "${5:?$usage}")
port=${APPLIANCE_TEST_PORT:-18100}
P_HTTPS=$port P_MON=$((port + 1))
# The VM's certificate is its own self-signed one: curl does not check it
HTTPS=https://127.0.0.1:$P_HTTPS
work=$(mktemp -d "${TMPDIR:-/tmp}/neopbx-vm-image-update.XXXXXX")
pid=""

step() { printf '\n=== %s\n' "$*"; }
pass() { printf 'ok   %s\n' "$*"; }
fail() {
	printf 'FAIL %s\n' "$*" >&2
	[ ! -f "$work/serial.log" ] || tail -n 40 "$work/serial.log" | tr -d '\r' >&2
	exit 1
}
cleanup() {
	[ -z "$pid" ] || kill "$pid" 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

accel=(-accel tcg -cpu max)
[ -w /dev/kvm ] && accel=(-accel kvm -cpu host)

qemu-img create -q -f qcow2 -F qcow2 -b "$image" "$work/disk.qcow2"
qemu-system-x86_64 -machine q35 "${accel[@]}" -smp 2 -m 3072 -display none \
	-serial "file:$work/serial.log" -monitor "tcp:127.0.0.1:$P_MON,server=on,wait=off" \
	-drive "file=$work/disk.qcow2,if=virtio,format=qcow2" \
	-nic "user,model=virtio-net-pci,hostfwd=tcp:127.0.0.1:$P_HTTPS-:443" \
	-pidfile "$work/qemu.pid" -daemonize
pid=$(cat "$work/qemu.pid")

wait_for() {
	local what=$1 seconds=$2 i
	shift 2
	for ((i = 0; i < seconds; i++)); do
		"$@" >/dev/null 2>&1 && return 0
		kill -0 "$pid" 2>/dev/null || fail "the VM stopped while waiting: $what"
		sleep 1
	done
	fail "$what (waited $seconds s)"
}

health() { curl -fsSk --max-time 5 "$HTTPS/api/health"; }
runs() { # VERSION: the server answers as VERSION and is connected to Asterisk
	local h
	h=$(health) || return 1
	grep -q "\"version\":\"$1\"" <<<"$h" && grep -q '"asterisk":"connected"' <<<"$h"
}
state() { curl -fsSk --max-time 5 -c "$work/jar" -b "$work/jar" "$HTTPS/api/auth/state"; }
csrf() { sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p' <<<"$(state)"; }
# post PATH JSON: the status, the answer in $work/answer
post() {
	curl -sSk --max-time 60 -o "$work/answer" -w '%{http_code}' -c "$work/jar" -b "$work/jar" \
		-H 'Content-Type: application/json' -H "X-CSRF-Token: $(csrf)" --data-binary "$2" "$HTTPS$1"
}
updates() { curl -fsSk --max-time 10 -b "$work/jar" "$HTTPS/api/system/updates"; }
outcome_is() { grep -q "\"outcome\":\"$1\"" <<<"$(updates)"; }

password=$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')
sign_in() {
	rm -f "$work/jar"
	local c
	c=$(post /api/auth/login "{\"username\":\"owner\",\"password\":\"$password\"}")
	[ "$c" = 200 ] || fail "sign-in as owner answered $c: $(cat "$work/answer")"
	c=$(post /api/auth/step-up "{\"password\":\"$password\"}")
	[ "$c" = 200 ] || fail "the step-up answered $c: $(cat "$work/answer")"
}
upload() { # FILE: the status, the answer in $work/answer
	curl -sSk --max-time 600 -o "$work/answer" -w '%{http_code}' -c "$work/jar" -b "$work/jar" \
		-H 'Content-Type: application/x-tar' -H "X-CSRF-Token: $(csrf)" --data-binary "@$1" "$HTTPS/api/system/updates/upload"
}

step "the VM with $old and its first owner"
wait_for "$old answers and is connected to Asterisk" 600 runs "$old"
wait_for "the serial port shows the setup code" 120 grep -a -q '^Setup code for the first owner: ' "$work/serial.log"
code=$(tr -d '\r' <"$work/serial.log" | sed -n 's/^Setup code for the first owner: \([A-Z0-9-]*\).*/\1/p' | tail -n 1)
c=$(post /api/setup "{\"username\":\"owner\",\"password\":\"$password\",\"setup_code\":\"$code\"}")
[[ $c == 20? ]] || fail "the setup answered $c: $(cat "$work/answer")"
sign_in
updates | grep '"install_kind":"appliance"' >/dev/null || fail "the server is not the VM image's install: $(updates)"
updates | grep '"can_upload":true' >/dev/null || fail "the page offers no upload: $(updates)"
pass "$old runs as the VM image, the owner signs in"

step "a broken $new rolls back by itself"
c=$(upload "$broken")
[ "$c" = 202 ] || fail "the upload of the broken bundle answered $c: $(cat "$work/answer")"
pass "the server took the file"
started=$(date +%s)
wait_for "the page says the update rolled back" 900 outcome_is rolled_back
wait_for "$old answers again" 300 runs "$old"
pass "rolled back to $old after $(($(date +%s) - started)) s"
sign_in
pass "the owner signs in with the same password"

step "$new installs"
c=$(upload "$good")
[ "$c" = 202 ] || fail "the upload of $new answered $c: $(cat "$work/answer")"
started=$(date +%s)
seen=""
while ! runs "$new"; do
	if s=$(updates 2>/dev/null); then
		s=$(sed -n 's/.*"step":"\([a-z_]*\)".*/\1/p' <<<"$s")
		[ -z "$s" ] || [[ " $seen " == *" $s "* ]] || seen+=" $s"
	fi
	[ $(($(date +%s) - started)) -lt 900 ] || fail "$new does not answer after 15 minutes; steps seen:$seen"
	kill -0 "$pid" 2>/dev/null || fail "the VM stopped"
	sleep 1
done
pass "$new answers and is connected to Asterisk after $(($(date +%s) - started)) s; steps seen:$seen"
[[ $seen == *install* ]] || fail "the page never showed the install step"
sign_in
wait_for "the page says the update installed" 120 outcome_is installed
updates | grep '"reason":""' >/dev/null || fail "an update that did all of it names a reason: $(updates)"
updates | grep "\"previous_version\":\"$old\"" >/dev/null || fail "the page offers no way back to $old: $(updates)"
pass "the owner signs in with the same password, the page offers to go back to $old"

step "Go back to $old"
c=$(post /api/system/updates/go-back '{}')
[ "$c" = 202 ] || fail "go back answered $c: $(cat "$work/answer")"
wait_for "$old answers after going back" 600 runs "$old"
sign_in
wait_for "the page says it went back" 120 outcome_is went_back
pass "$old is back, the owner signs in"

step "passed"
