# shellcheck shell=bash disable=SC2034,SC2154
# The firewall helper on a real kernel, for the Docker and the native
# install test (decision P154b). Sourced by e2e.sh and native-e2e.sh after
# the owner signed in ($work/jar); they set BASE, work, fail, pass, step
# and wait_for. It needs root, ip, python3 and a kernel with nftables.
#
# Two addresses in a network namespace of their own send SIP OPTIONS to
# the host over a veth pair: one is blocked in the console, one is not.
# With the helper the blocked one gets no answer at all (Asterisk alone
# would answer it 403) and the other one gets an answer; once unblocked,
# the first one is answered again.

FW_NS=neopbx-fwtest
FW_HOST=198.51.100.1
FW_BLOCKED=198.51.100.2
FW_ALLOWED=198.51.100.3
FW_TABLE=neopbx_sip_neopbx
# The socket as the host sees it; e2e.sh sets the Docker volume's path
FW_SOCKET=${FW_SOCKET:-/run/neopbx-sip-firewall/sock}

# fw_net_up: the namespace and the veth pair, the host's end on FW_HOST
fw_net_up() {
	ip netns del "$FW_NS" 2>/dev/null || true
	ip link del neopbx-fw0 2>/dev/null || true
	ip netns add "$FW_NS"
	ip link add neopbx-fw0 type veth peer name neopbx-fw1
	ip link set neopbx-fw1 netns "$FW_NS"
	ip addr add "$FW_HOST/24" dev neopbx-fw0
	ip link set neopbx-fw0 up
	ip -n "$FW_NS" addr add "$FW_BLOCKED/24" dev neopbx-fw1
	ip -n "$FW_NS" addr add "$FW_ALLOWED/24" dev neopbx-fw1
	ip -n "$FW_NS" link set neopbx-fw1 up
	ip -n "$FW_NS" link set lo up
}

fw_net_down() {
	ip netns del "$FW_NS" 2>/dev/null || true
	ip link del neopbx-fw0 2>/dev/null || true
}

# fw_options FROM: "answered" or "silent" for an OPTIONS request from FROM
# to the host's SIP port over UDP
fw_options() {
	ip netns exec "$FW_NS" python3 - "$1" "$FW_HOST" <<'EOF'
import socket, sys, uuid
src, dst = sys.argv[1], sys.argv[2]
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.bind((src, 0))
s.settimeout(3)
port = s.getsockname()[1]
call = uuid.uuid4().hex
msg = (f"OPTIONS sip:{dst} SIP/2.0\r\nVia: SIP/2.0/UDP {src}:{port};branch=z9hG4bK{call[:16]};rport\r\n"
       f"Max-Forwards: 70\r\nFrom: <sip:probe@{src}>;tag={call[16:24]}\r\nTo: <sip:{dst}>\r\n"
       f"Call-ID: {call}\r\nCSeq: 1 OPTIONS\r\nContent-Length: 0\r\n\r\n")
answered = False
for _ in range(2):
    s.sendto(msg.encode(), (dst, 5060))
    try:
        data, _ = s.recvfrom(4096)
        answered = data.startswith(b"SIP/2.0 ")
        break
    except socket.timeout:
        pass
print("answered" if answered else "silent")
EOF
}

# fw_api METHOD PATH [BODY]: the owner's request, with the CSRF token
fw_api() {
	local csrf
	csrf=$(curl -fsS -c "$work/jar" -b "$work/jar" "$BASE/api/auth/state" | sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p')
	curl -sS -c "$work/jar" -b "$work/jar" -H 'Content-Type: application/json' -H "X-CSRF-Token: $csrf" \
		-X "$1" ${3:+--data-binary "$3"} "$BASE$2"
}

# fw_mode: the Security page's mode of blocked SIP addresses, firewall or acl
fw_mode() { fw_api GET /api/security/status | sed -n 's/.*"sip_block":{"mode":"\([a-z]*\)".*/\1/p'; }
fw_in_mode() { [ "$(fw_mode)" = "$1" ]; }
fw_reason() { fw_api GET /api/security/status | sed -n 's/.*"sip_block":{"mode":"[a-z]*","reason":"\([a-z_]*\)".*/\1/p'; }
fw_with_reason() { [ "$(fw_reason)" = "$1" ]; }

# fw_stop_check STOP START LISTER...: the helper stops and starts again, as
# at an update. Its table keeps the blocked address meanwhile, the server
# hears at once that it went, and takes it up again by itself (P154c).
fw_stop_check() {
	local stop=$1 start=$2
	shift 2
	step "the firewall helper: its table stays when it stops, and the server takes it up again"
	$stop
	fw_listed "$@" || fail "the helper's stop took the blocked address out of the firewall"
	wait_for "the Security page to say the helper went" 5 fw_with_reason helper_gone
	$start
	wait_for "the Security page in firewall mode again" 30 fw_in_mode firewall
	fw_listed "$@" || fail "the blocked address is not in the table after the helper came back"
	pass "the table kept the blocked address while the helper was away; the server heard it went and took it up again without a restart"
}
fw_answered() { [ "$(fw_options "$1")" = answered ]; }

# fw_hello UID GID: the helper's answer to a hello from that user and
# group. Root steps into the socket's folder first, so only the folder's
# and the socket's own modes decide, not the ones above (Docker's volume
# folder is root's alone).
fw_hello() {
	(cd "$(dirname "$FW_SOCKET")" && setpriv --reuid "$1" --regid "$2" --clear-groups python3 - "$(basename "$FW_SOCKET")") <<'EOF'
import json, socket, sys
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
try:
    s.connect(sys.argv[1])
except OSError as e:
    print("cannot connect: " + e.strerror)
    sys.exit(0)
# The helper may answer a caller it refuses and close at once, before
# this hello is sent: the answer is read either way
try:
    s.sendall(json.dumps({"op": "hello", "instance": "neopbx"}).encode() + b"\n")
except OSError:
    pass
try:
    print(s.makefile().readline().strip() or "closed")
except OSError as e:
    print("closed: " + e.strerror)
EOF
}

# fw_block: blocks FW_BLOCKED in the console after a step-up and prints
# the entry's id. The helper keeps no table while nothing is blocked.
fw_block() {
	local answer id
	fw_api POST /api/auth/step-up "$(printf '{"password":"%s"}' "$FW_PASSWORD")" >/dev/null
	answer=$(fw_api POST /api/security/addresses "{\"action\":\"block\",\"address\":\"$FW_BLOCKED\",\"reason\":\"firewall test\"}")
	id=$(sed -n 's/.*"data":{"id":"\([^"]*\)".*/\1/p' <<<"$answer")
	[ -n "$id" ] || fail "blocking $FW_BLOCKED answered $answer"
	printf '%s\n' "$id"
}

# fw_listed LISTER...: the blocked address is in the helper's table. grep
# reads the whole listing, so the lister never writes into a closed pipe,
# which pipefail would count as a failure
fw_listed() { "$@" | grep -F -- "$FW_BLOCKED" >/dev/null; }

# fw_check LISTER...: the whole check; the command given lists the
# helper's table (nft list table inet neopbx_sip_neopbx, on the host or
# through a container with the right)
fw_check() {
	local answer id
	step "the firewall helper drops a blocked address's SIP packets"
	fw_net_up
	wait_for "the Security page in firewall mode" 60 fw_in_mode firewall
	[ "$(fw_options "$FW_ALLOWED")" = answered ] || fail "Asterisk does not answer an address that is not blocked"
	[ "$(fw_options "$FW_BLOCKED")" = answered ] || fail "Asterisk does not answer the address before it is blocked"
	id=$(fw_block)
	wait_for "the blocked address in the helper's table" 60 fw_listed "$@"
	[ "$(fw_options "$FW_BLOCKED")" = silent ] || fail "the blocked address still gets an answer"
	[ "$(fw_options "$FW_ALLOWED")" = answered ] || fail "the address that is not blocked gets no answer while the other one is blocked"
	pass "a blocked address's OPTIONS gets no answer at all, another address's does"
	fw_api DELETE "/api/security/addresses/$id" >/dev/null
	wait_for "the unblocked address answered again" 30 fw_answered "$FW_BLOCKED"
	pass "unblocked, the address is answered again"
	fw_net_down

	step "the helper's socket answers the server's user alone"
	[ "$(fw_hello "$FW_SERVER_UID" "$FW_SERVER_UID")" = '{"ok":true}' ] ||
		fail "the server's user gets $(fw_hello "$FW_SERVER_UID" "$FW_SERVER_UID")"
	answer=$(fw_hello 4242 4242)
	grep -q '^cannot connect: Permission denied$' <<<"$answer" || fail "another user gets $answer"
	answer=$(fw_hello 4242 "$FW_SERVER_UID")
	grep -q '"code":"refused"' <<<"$answer" || fail "another user in the server's group gets $answer"
	pass "the server's user is answered; another user cannot connect, and in the server's group is refused"
}

# fw_logged PATTERN LOGGER...: the log the command prints has a line with
# the fixed text PATTERN
fw_logged() {
	local pattern=$1
	shift
	"$@" 2>&1 | grep -qF -- "$pattern"
}

# fw_acl_check LOGGER...: without the firewall, Asterisk's list rejects a
# blocked address with 403, and the log filter between Asterisk and its log
# (neopbx-asterisk-log) keeps Asterisk's two lines per rejected packet out
# of the log the command prints: one line when the address is first
# rejected and one with the count once it has been quiet for a minute. An
# unrelated line of Asterisk's passes untouched.
#
# The quiet minute passes for real only with FW_QUIET_MINUTE=1, which the
# native install on Debian 13 sets: the filter is the same program
# everywhere, and docker/asterisk/test/quiet-acl.sh tests its counts.
fw_acl_check() {
	local id i
	step "without the firewall: the log counts a blocked address's rejected packets"
	fw_net_up
	[ "$(fw_mode)" = acl ] || fail "the Security page says $(fw_mode) before the helper runs"
	id=$(fw_block)
	# Asterisk's list takes the block with its next reload: until then the
	# address is answered as any other
	for ((i = 0; i < 30; i++)); do
		fw_answered "$FW_BLOCKED" || true
		fw_logged "SIP from $FW_BLOCKED is rejected by the address list" "$@" && break
		sleep 1
	done
	fw_logged "SIP from $FW_BLOCKED is rejected by the address list" "$@" ||
		fail "no first-rejection line of the log filter for $FW_BLOCKED"
	for ((i = 0; i < 3; i++)); do
		[ "$(fw_options "$FW_BLOCKED")" = answered ] || fail "Asterisk's list does not answer the blocked address with a refusal"
	done
	fw_answered "$FW_ALLOWED" || fail "the address that is not blocked gets no answer"
	fw_logged "SIP ACL: Rejecting '$FW_BLOCKED'" "$@" && fail "Asterisk's ACL line for $FW_BLOCKED reached the log"
	fw_logged "Incoming SIP message from $FW_BLOCKED:" "$@" && fail "Asterisk's res_pjsip_acl line for $FW_BLOCKED reached the log"
	fw_logged "probe@$FW_ALLOWED" "$@" || fail "Asterisk's line about the address that is not blocked did not pass"
	pass "Asterisk rejects the blocked address; its two lines are out of the log, the filter's first line in, other lines pass"
	if [ "${FW_QUIET_MINUTE:-0}" = 1 ]; then
		wait_for "the count once the address was quiet for a minute" 100 \
			fw_logged "SIP from $FW_BLOCKED: " "$@"
		"$@" 2>&1 | grep -E -- "SIP from $FW_BLOCKED: [0-9]+ messages? rejected by the address list" | grep -qvE ': [012] messages? ' ||
			fail "the count of $FW_BLOCKED is not at least three: $("$@" 2>&1 | grep -F "SIP from $FW_BLOCKED: ")"
		pass "the count line follows a quiet minute"
	fi
	fw_api DELETE "/api/security/addresses/$id" >/dev/null
	fw_net_down
}
