#!/bin/bash
#
# Boots the NeoPBX VM image in QEMU and checks it from the outside, the way
# an admin meets it (docs/vm-image.md):
#
#   appliance/test/boot.sh IMAGE.qcow2 [VERSION]
#
# The image stays as it is: the VM writes to an overlay, which is 8 GB
# bigger than the image, so the test also sees the appliance grow its file
# system. The checks:
#
#   - the server answers on HTTPS with its own certificate, names VERSION
#     and is connected to Asterisk; the plain HTTP port (3376) is closed
#     from outside the VM
#   - the serial port shows the address and a setup code, SSH is closed
#   - SSH switched on in the console lets the key in as admin with sudo,
#     no other key and not root; off closes it again
#   - the first-run setup refuses no code and a wrong one, and makes the
#     owner with the code; the owner signs in, the root file system was
#     grown to the bigger disk
#   - two farm phones register on the VM's Asterisk and call each other:
#     ringing, audio both ways, DTMF, hang-up (package phonefarm/vmcall);
#     only with NEOPBX_VM_TAP, a tap interface whose network gives the VM
#     192.168.100.10 by DHCP and the runner 192.168.100.1, as the VM image
#     workflow sets up: RTP needs addresses both sides reach
#   - the console shows the system's updates as the root timer read them,
#     and the root unit sets the update window the console asks for, as
#     systemd's timer and apt have it in effect, read over SSH; with the
#     window on and no call up, the restart unit restarts the VM for an
#     update that needs it (a waiting call is a unit test: it needs a call
#     held through the check)
#   - after a clean shutdown and a new start the owner still signs in, the
#     server is connected to Asterisk again and the setup code is gone
#
# It needs qemu-system-x86_64, qemu-img and curl, and Go for the call;
# /dev/kvm makes it fast. APPLIANCE_TEST_PORT (default 18000) is the first
# of four ports on 127.0.0.1 it forwards into the VM.

set -Eeuo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
image=$(readlink -f "${1:?usage: boot.sh IMAGE.qcow2 [VERSION]}")
want_version=${2:-}
port=${APPLIANCE_TEST_PORT:-18000}
P_HTTP=$port P_HTTPS=$((port + 1)) P_SSH=$((port + 2)) P_MON=$((port + 3))
HTTP=http://127.0.0.1:$P_HTTP
HTTPS=https://127.0.0.1:$P_HTTPS
work=$(mktemp -d "${TMPDIR:-/tmp}/neopbx-vm-image-test.XXXXXX")
run=0
pid=""
TAP=${NEOPBX_VM_TAP:-}
tap_nic=()
[ -z "$TAP" ] || tap_nic=(-nic "tap,ifname=$TAP,script=no,downscript=no,model=virtio-net-pci")

step() { printf '\n=== %s\n' "$*"; }
pass() { printf 'ok   %s\n' "$*"; }
fail() {
	printf 'FAIL %s\n' "$*" >&2
	for f in "$work"/serial-*.log; do
		[ -f "$f" ] || continue
		printf -- '--- the last lines of %s\n' "${f##*/}" >&2
		tail -n 40 "$f" | tr -d '\r' >&2
	done
	exit 1
}

cleanup() {
	[ -z "$pid" ] || kill "$pid" 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

accel=(-accel tcg -cpu max)
[ -w /dev/kvm ] && accel=(-accel kvm -cpu host)

start_vm() {
	run=$((run + 1))
	qemu-system-x86_64 -machine q35 "${accel[@]}" -smp 2 -m 3072 -display none \
		-serial "file:$work/serial-$run.log" \
		-monitor "tcp:127.0.0.1:$P_MON,server=on,wait=off" \
		-drive "file=$work/disk.qcow2,if=virtio,format=qcow2" \
		-nic "user,model=virtio-net-pci,hostfwd=tcp:127.0.0.1:$P_HTTP-:3376,hostfwd=tcp:127.0.0.1:$P_HTTPS-:443,hostfwd=tcp:127.0.0.1:$P_SSH-:22" \
		"${tap_nic[@]}" \
		-pidfile "$work/qemu.pid" -daemonize
	pid=$(cat "$work/qemu.pid")
}

# stop_vm: a clean shutdown, as the hypervisor's "shut down" button asks.
# logind ignores the power button for 30 seconds after it starts, so the
# button is pressed again every 15 seconds until the VM is off.
stop_vm() {
	local i
	for i in $(seq 0 179); do
		if [ $((i % 15)) = 0 ]; then
			exec 3<>"/dev/tcp/127.0.0.1/$P_MON"
			printf 'system_powerdown\n' >&3
			sleep 1
			exec 3>&-
		fi
		kill -0 "$pid" 2>/dev/null || {
			pid=""
			return 0
		}
		sleep 1
	done
	fail "the VM did not shut down within three minutes"
}

# wait_for WHAT SECONDS COMMAND...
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

# The VM's certificate is its own self-signed one, so curl does not check
# it (-k); the plain port must not answer from outside the VM (#839).
health() { curl -fsSk --max-time 5 "$HTTPS/api/health"; }
plain_answers() { curl -sS -o /dev/null --max-time 5 "$HTTP/api/health"; }
connected() { grep -q '"asterisk":"connected"' <<<"$(health)"; }
serial() { tr -d '\r' <"$work/serial-$run.log"; }
setup_code() { serial | sed -n 's/^Setup code for the first owner: \([A-Z0-9-]*\).*/\1/p' | tail -n 1; }

# state: GET /api/auth/state with the cookie jar; prints the answer
state() { curl -fsSk -c "$work/jar" -b "$work/jar" "$HTTPS/api/auth/state"; }
csrf_of() { sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p' <<<"$1"; }

# post PATH JSON [METHOD]: status code, answer in $work/answer
post() {
	local csrf
	csrf=$(csrf_of "$(state)")
	curl -sSk -o "$work/answer" -w '%{http_code}' -c "$work/jar" -b "$work/jar" -X "${3:-POST}" \
		-H 'Content-Type: application/json' -H "X-CSRF-Token: $csrf" --data-binary "$2" "$HTTPS$1"
}

# SSH, which the console switches on (#820)
ssh_status() { curl -fsSk -b "$work/jar" "$HTTPS/api/system/ssh"; }
ssh_on() { grep -q '"enabled":true' <<<"$(ssh_status)" && grep -q '"waiting":false' <<<"$(ssh_status)"; }
ssh_off() { grep -q '"enabled":false' <<<"$(ssh_status)" && grep -q '"waiting":false' <<<"$(ssh_status)"; }
ssh_banner() { timeout 5 bash -c "exec 3<>/dev/tcp/127.0.0.1/$P_SSH && head -c 4 <&3" 2>/dev/null || true; }
ssh_closed() { [ "$(ssh_banner)" != "SSH-" ]; }
# guest USER KEY COMMAND: runs COMMAND over SSH on the VM
guest() {
	ssh -i "$2" -p "$P_SSH" -o BatchMode=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null \
		-o ConnectTimeout=10 -o LogLevel=ERROR "$1@127.0.0.1" "$3"
}

password=$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')

sign_in() {
	rm -f "$work/jar"
	local code
	code=$(post /api/auth/login "{\"username\":\"owner\",\"password\":\"$password\"}")
	[ "$code" = 200 ] || fail "sign-in as owner answered $code: $(cat "$work/answer")"
	pass "the owner signs in"
}

step "the VM starts"
qemu-img create -q -f qcow2 -F qcow2 -b "$image" "$work/disk.qcow2"
image_bytes=$(qemu-img info "$image" | sed -n 's/^virtual size: .*(\([0-9]*\) bytes).*/\1/p')
qemu-img resize -q "$work/disk.qcow2" "+8G"
started=$(date +%s)
start_vm
wait_for "the server answers GET /api/health" 600 health
pass "the server answers after $(($(date +%s) - started)) s"
wait_for "the server is connected to Asterisk" 300 connected
pass "connected to Asterisk after $(($(date +%s) - started)) s"
h=$(health)
if [ -n "$want_version" ]; then
	grep -q "\"version\":\"$want_version\"" <<<"$h" || fail "the server is not $want_version: $h"
	pass "version $want_version"
fi
issuer=$(curl -sS -k -v --max-time 10 "$HTTPS/api/health" 2>&1 | sed -n 's/^\*  *issuer: *//p' | head -n 1)
[ -n "$issuer" ] || fail "HTTPS shows no certificate"
pass "HTTPS on 443 with the server's own certificate ($issuer)"
! plain_answers 2>/dev/null || fail "the plain HTTP port 3376 answers from outside the VM"
pass "the plain HTTP port 3376 is closed from outside"

step "the console and SSH"
wait_for "the serial port shows the address" 60 grep -a -q 'NeoPBX: open https://' "$work/serial-$run.log"
pass "the serial port shows where to open NeoPBX"
code=$(setup_code)
[[ $code =~ ^[A-Z0-9]{4}-[A-Z0-9]{4}$ ]] || fail "the serial port shows no setup code"
pass "the serial port shows a setup code"
ssh_closed || fail "SSH answers on port 22"
pass "SSH is closed"

step "the first owner"
s=$(state)
grep -q '"setup_needed":true' <<<"$s" || fail "the setup is not open on a new VM: $s"
grep -q '"setup_code_required":true' <<<"$s" || fail "the setup does not ask for the code: $s"
pass "the setup is open and asks for the code"
owner="{\"username\":\"owner\",\"password\":\"$password\""
c=$(post /api/setup "$owner}")
[ "$c" = 403 ] || fail "the setup without a code answered $c: $(cat "$work/answer")"
c=$(post /api/setup "$owner,\"setup_code\":\"AAAA-AAAA\"}")
[ "$c" = 403 ] || fail "the setup with a wrong code answered $c: $(cat "$work/answer")"
pass "the setup refuses no code and a wrong one"
c=$(post /api/setup "$owner,\"setup_code\":\"$code\"}")
[[ $c == 20? ]] || fail "the setup with the code answered $c: $(cat "$work/answer")"
pass "the setup with the code makes the owner"
sign_in
curl -fsSk -b "$work/jar" "$HTTPS/api/pbx/status" | grep '"connected":true' >/dev/null || fail "GET /api/pbx/status is not connected"
pass "GET /api/pbx/status is connected"
total=$(curl -fsSk -b "$work/jar" "$HTTPS/api/system/storage" | grep -o '"total_bytes":[0-9]*' | head -n 1 | cut -d: -f2)
[ -n "$total" ] && [ "$total" -gt "$image_bytes" ] || fail "the root file system has $total bytes, the image's disk $image_bytes"
pass "the root file system grew to the bigger disk ($((total / 1024 / 1024 / 1024)) GiB)"

step "a call through the VM"
if [ -n "$TAP" ]; then
	(cd "$repo/neopbx-server" && NEOPBX_VM_URL=$HTTPS NEOPBX_VM_PASSWORD=$password \
		NEOPBX_VM_SIP=192.168.100.10:5060 NEOPBX_VM_PHONE_IP=192.168.100.1 \
		go test -count=1 -v -run '^TestACallThroughTheVMImage$' ./phonefarm/vmcall/) || fail "the call through the VM failed"
	pass "two farm phones registered on the VM and called each other, with audio both ways and DTMF"
else
	echo "skipped: no tap network (NEOPBX_VM_TAP), so no call"
fi

step "SSH, switched on in the console"
ssh-keygen -q -t ed25519 -N '' -C boot-test -f "$work/id"
ssh-keygen -q -t ed25519 -N '' -C other -f "$work/other"
c=$(post /api/auth/step-up "{\"password\":\"$password\"}")
[ "$c" = 200 ] || fail "the step-up answered $c: $(cat "$work/answer")"
c=$(post /api/system/ssh "$(python3 -c 'import json, sys; print(json.dumps({"keys": open(sys.argv[1]).read()}))' "$work/id.pub")" PUT)
[ "$c" = 202 ] || fail "switching SSH on answered $c: $(cat "$work/answer")"
ssh_on_or_say() {
	ssh_on && return 0
	[ "${ssh_tries:=0}" -lt 59 ] || echo "SSH's state at the end: $(ssh_status)" >&2
	ssh_tries=$((ssh_tries + 1))
	return 1
}
wait_for "the root unit switches SSH on" 60 ssh_on_or_say
[ "$(guest admin "$work/id" 'sudo -n id -un')" = root ] || fail "the key does not get in as admin with sudo"
pass "the key gets in as admin, and admin has sudo"
guest root "$work/id" true 2>/dev/null && fail "the key gets in as root"
guest admin "$work/other" true 2>/dev/null && fail "another key gets in"
pass "neither root nor another key gets in"

step "the system's updates and their window, in the console"
os_status() { curl -fsSk -b "$work/jar" "$HTTPS/api/system/os"; }
os_read() { grep -q '"status":{' <<<"$(os_status)"; }
wait_for "the root timer reads the system's updates" 240 os_read
grep -q '"clock_synced":' <<<"$(os_status)" || fail "the system's state: $(os_status)"
pass "the console shows the system's updates as the root timer read them"
c=$(post /api/system/os '{"window_start":5,"restart":false}' PUT)
[ "$c" = 202 ] || fail "the update window answered $c: $(cat "$work/answer")"
os_set() { grep -q '"settings":{"window_start":5,"window_hours":3,"restart":false},"waiting":false' <<<"$(os_status)"; }
wait_for "the root unit sets the update window" 60 os_set
calendar=$(guest admin "$work/id" 'systemctl show -p TimersCalendar --value apt-daily-upgrade.timer')
if ! grep -q 'OnCalendar=\*-\*-\* 05:00:00' <<<"$calendar" || grep -q 'OnCalendar=\*-\*-\* 03:00:00' <<<"$calendar"; then
	fail "systemd's timer has another window: $calendar"
fi
reboot=$(guest admin "$work/id" 'apt-config dump Unattended-Upgrade::Automatic-Reboot')
grep -q 'Automatic-Reboot "false"' <<<"$reboot" || fail "apt still restarts the VM: $reboot"
pass "systemd's timer starts the update window at 05:00 and apt does not restart the VM, as the console asked"

step "a restart an update needs, in the window once no call is up"
boot_id() { guest admin "$work/id" 'cat /proc/sys/kernel/random/boot_id'; }
first_boot=$(boot_id)
hour=$((10#$(guest admin "$work/id" 'date +%H')))
c=$(post /api/system/os "{\"window_start\":$hour,\"window_hours\":2,\"restart\":true}" PUT)
[ "$c" = 202 ] || fail "the window from now on answered $c: $(cat "$work/answer")"
os_now() { grep -q "\"settings\":{\"window_start\":$hour,\"window_hours\":2,\"restart\":true},\"waiting\":false" <<<"$(os_status)"; }
wait_for "the root unit sets the window from now on" 60 os_now
guest admin "$work/id" 'sudo -n systemctl start neopbx-appliance-os-restart.service'
[ "$(boot_id)" = "$first_boot" ] || fail "the VM restarted although no update needed it"
pass "no restart while no update needs one"
guest admin "$work/id" 'sudo -n touch /run/reboot-required && sudo -n systemctl start --no-block neopbx-appliance-os-restart.service'
booted_again() { b=$(boot_id) && [ -n "$b" ] && [ "$b" != "$first_boot" ]; }
wait_for "the VM restarts for the update" 300 booted_again
wait_for "the server answers after the restart" 300 health
wait_for "the server is connected to Asterisk after the restart" 300 connected
sign_in
c=$(post /api/auth/step-up "{\"password\":\"$password\"}")
[ "$c" = 200 ] || fail "the step-up after the restart answered $c: $(cat "$work/answer")"
pass "with no call up the restart unit restarted the VM in the window, and the server is back"
last_restart() { grep -q '"last_restart":{"at":' <<<"$(os_status)"; }
wait_for "the System page shows the restart for updates" 300 last_restart
restart_audited() { grep -q '"action":"system.restarted_for_updates"' <<<"$(curl -fsSk -b "$work/jar" "$HTTPS/api/audit-log?action=system.restarted_for_updates")"; }
wait_for "the audit log has the restart for updates" 60 restart_audited
pass "the System page and the audit log show the restart for updates"

step "SSH, switched off in the console"
c=$(post /api/system/ssh '' DELETE)
[ "$c" = 202 ] || fail "switching SSH off answered $c: $(cat "$work/answer")"
wait_for "the root unit switches SSH off" 60 ssh_off
wait_for "port 22 closes" 30 ssh_closed
pass "off closes SSH"

step "a clean shutdown and a new start"
stop_vm
pass "the VM shut down"
start_vm
wait_for "the server answers after the new start" 300 health
wait_for "the server is connected to Asterisk after the new start" 300 connected
pass "the server is up and connected to Asterisk again"
! plain_answers 2>/dev/null || fail "the plain HTTP port 3376 answers from outside the VM after the new start"
sign_in
wait_for "the serial port shows the address after the new start" 60 grep -a -q 'NeoPBX: open https://' "$work/serial-$run.log"
[ -z "$(setup_code)" ] || fail "the serial port still shows a setup code"
pass "the setup code is gone"
stop_vm

step "passed"
