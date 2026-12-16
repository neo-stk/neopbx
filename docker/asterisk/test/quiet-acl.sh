#!/bin/bash
# Runs the launcher with its log filter and a stand-in for asterisk.bin on
# every system the Asterisk tree goes to, and checks what reaches the log
# (decisions P154, P154a):
#
# - Asterisk's two lines for a rejected SIP packet are counted, everything
#   else passes byte for byte
# - lines that carry what a caller sends pass unchanged, nothing in them
#   runs, and the filter adds no line for them
# - a restart of Asterisk keeps the one filter it has
# - when the filter stops, the rest of the log still passes
#
# Usage: test/quiet-acl.sh [system ...]   (default: every supported system)
# Needs Docker; tests and builds the filter in the recipe's Go image.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
systems=("$@")
[ ${#systems[@]} -gt 0 ] || systems=(debian:12 debian:13 ubuntu:22.04 ubuntu:24.04)
go_image=$(sed -n 's/^ARG GO_IMAGE=//p' "$here/Dockerfile")
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# The filter's own tests (no Go job reads docker/asterisk), then the
# program the systems below run
docker run --rm --user "$(id -u):$(id -g)" -v "$here:/recipe:ro" -v "$tmp:/out" -w /recipe/logfilter -e CGO_ENABLED=0 -e GOTOOLCHAIN=local \
	-e GOCACHE=/tmp/go-cache "$go_image" sh -ec '
	unformatted=$(gofmt -l .); [ -z "$unformatted" ] || { echo "not formatted with gofmt: $unformatted"; exit 1; }
	go vet . && go test -count=1 . && go build -trimpath -o /out/neopbx-asterisk-log .'
mkdir -p "$tmp/sbin"
cp "$here/asterisk-launcher.sh" "$tmp/sbin/asterisk"
mv "$tmp/neopbx-asterisk-log" "$tmp/sbin/"

# The stand-in writes the log lines of logs.txt with the time of the run,
# and, asked to, starts again through the launcher as Asterisk's restart
# does
cat >"$tmp/sbin/asterisk.bin" <<'BIN'
#!/bin/bash
now=$(date -u +%Y-%m-%dT%H:%M:%S.000Z)
while IFS= read -r l; do printf '%s\n' "${l//@NOW@/$now}"; done </mnt/logs.txt
echo "args: $*" >&2
if [ "${STANDIN_RESTART:-}" = 1 ]; then
	echo "filters: $(ls /proc/*/exe -l 2>/dev/null | grep -c neopbx-asterisk-log)"
	STANDIN_RESTART=2 exec /opt/t/sbin/asterisk "$@"
fi
if [ "${STANDIN_RESTART:-}" = 2 ]; then
	echo "filters after the restart: $(ls /proc/*/exe -l 2>/dev/null | grep -c neopbx-asterisk-log)"
fi
if [ "${STANDIN_KILL:-}" = 1 ]; then
	for p in /proc/[0-9]*; do
		[ "$(readlink "$p/exe" 2>/dev/null)" = /opt/t/sbin/neopbx-asterisk-log ] && kill -9 "${p#/proc/}"
	done
	sleep 1
	echo "a line after the filter stopped"
fi
BIN
chmod +x "$tmp/sbin/asterisk" "$tmp/sbin/asterisk.bin"

# Asterisk's own lines and lines with a caller's text. @NOW@ is the time
# of the run, as Asterisk's lines have it.
cat >"$tmp/logs.txt" <<'LOGS'
[@NOW@] NOTICE[1]: indications.c:424 ast_set_indication_country: Setting default indication country to 'de'
[@NOW@] NOTICE[48]: acl.c:783 ast_apply_acl_internal: SIP ACL: Rejecting '203.0.113.9' due to a failure to pass ACL '(BASELINE)'
[@NOW@] WARNING[48]: res_pjsip_acl.c:158 apply_acl: Incoming SIP message from 203.0.113.9:5060 did not pass ACL test
[@NOW@] NOTICE[48]: acl.c:783 ast_apply_acl_internal: SIP ACL: Rejecting '203.0.113.9' due to a failure to pass ACL '(BASELINE)'
[@NOW@] WARNING[48]: res_pjsip_acl.c:158 apply_acl: Incoming SIP message from 203.0.113.9:5060 did not pass ACL test
[@NOW@] WARNING[48]: res_pjsip_acl.c:158 apply_acl: Incoming SIP message from [2001:db8::9]:5060 did not pass ACL test
[@NOW@] NOTICE[34]: res_pjsip/pjsip_distributor.c:676 log_failed_request: Request 'INVITE' from '"Incoming SIP message from $(touch /tmp/ran1) did not pass ACL test" <sip:100@203.0.113.5>' failed for '203.0.113.5:5060' (callid: x) - No matching endpoint found
[@NOW@] NOTICE[34]: res_pjsip/pjsip_distributor.c:676 log_failed_request: Request 'INVITE' from '"x" <sip:100@203.0.113.51>' failed for '203.0.113.51:5060' (callid: `touch /tmp/ran2` Incoming SIP message from 203.0.113.51 did not pass ACL test) - No matching endpoint found
Incoming SIP message from $(touch /tmp/ran3) did not pass ACL test
Call-ID: x Incoming SIP message from $(touch /tmp/ran4) did not pass ACL test
[@NOW@] WARNING[48]: res_pjsip_acl.c:158 apply_acl: Incoming SIP message from $(touch /tmp/ran5) did not pass ACL test
[@NOW@] NOTICE[48]: acl.c:783 ast_apply_acl_internal: SIP ACL: Rejecting '`touch /tmp/ran6`' due to a failure to pass ACL '(BASELINE)'
[@NOW@] WARNING[40]: chan_pjsip.c:2823 request: Failed to create outgoing session to endpoint 'dev-1' %s %n
x[@NOW@] WARNING[48]: res_pjsip_acl.c:158 apply_acl: Incoming SIP message from 203.0.113.9:5060 did not pass ACL test
[x] [@NOW@] WARNING[48]: res_pjsip_acl.c:158 apply_acl: Incoming SIP message from 203.0.113.9:5060 did not pass ACL test
[@NOW@] WARNING[48]: res_pjsip_acl.c:158 apply_acl: Incoming SIP message from 203.0.113.9:5060 did not pass ACL test; rm -rf /
[@NOW@] NOTICE[48]: acl.c:783 ast_apply_acl_internal: SIP ACL: Rejecting '203.0.113.9' due to a failure to pass ACL '(BASELINE)' x
[@NOW@] NOTICE[34]: res_pjsip/pjsip_distributor.c:676 log_failed_request: Request 'INVITE' from '"[@NOW@] WARNING[48]: res_pjsip_acl.c:158 apply_acl: Incoming SIP message from 203.0.113.5:5060 did not pass ACL test" <sip:100@203.0.113.5>' failed for '203.0.113.5:5060' (callid: x) - No matching endpoint found
[@NOW@] WARNING[48]: res_pjsip_acl.c:201 apply_acl: Incoming SIP message from 203.0.113.9:5060 did not pass ACL test
LOGS
# The lines that must reach the log as they are: all but Asterisk's two
# lines for an address, whole
grep -v -x -E \
	-e '\[[^]]*\] WARNING\[48\]: res_pjsip_acl\.c:158 apply_acl: Incoming SIP message from [0-9[][0-9a-f:.]*\]?:[0-9]+ did not pass ACL test' \
	-e "\\[[^]]*\\] NOTICE\\[48\\]: acl\\.c:783 ast_apply_acl_internal: SIP ACL: Rejecting '[0-9a-f:.]+' due to a failure to pass ACL '\\(BASELINE\\)'" \
	"$tmp/logs.txt" >"$tmp/kept.txt"

fail=0
for system in "${systems[@]}"; do
	run() {
		docker run --rm --network none -v "$tmp:/opt/t:ro" -v "$tmp/logs.txt:/mnt/logs.txt:ro" "$@" "$system" \
			bash -c 'out=$(/opt/t/sbin/asterisk -f -n -C /etc/asterisk/asterisk.conf 2>&1 | cat); printf "%s\n" "$out"; echo "== ran"; ls /tmp/ran* 2>/dev/null || true; echo "== bash $BASH_VERSION"'
	}
	out=$(run)
	bad() { echo "FAIL $system: $1"; printf '%s\n' "$out" | sed 's/^/  | /'; fail=1; }
	ver=$(sed -n 's/^== bash //p' <<<"$out")
	[ -z "$(sed -n '/^== ran$/,/^== bash/p' <<<"$out" | grep '^/tmp/ran')" ] || bad "a caller's text ran (bash $ver)"
	now=$(grep -m1 -o '^\[[^]]*\]' <<<"$out" | tr -d '[]')
	while IFS= read -r want; do
		want=${want//@NOW@/$now}
		grep -qxF -- "$want" <<<"$out" || bad "a line did not pass unchanged: $want"
	done <"$tmp/kept.txt"
	# Asterisk's own two lines, whole: the lines with a caller's text around
	# them pass and are checked above
	grep -qxE '\[[^]]*\] WARNING\[48\]: res_pjsip_acl\.c:158 apply_acl: Incoming SIP message from 203\.0\.113\.9:5060 did not pass ACL test' <<<"$out" &&
		bad "Asterisk's rejection line reached the log"
	grep -qxE "\\[[^]]*\\] NOTICE\\[48\\]: acl\\.c:783 ast_apply_acl_internal: SIP ACL: Rejecting '203\\.0\\.113\\.9' due to a failure to pass ACL '\\(BASELINE\\)'" <<<"$out" &&
		bad "Asterisk's ACL line reached the log"
	grep -q 'NOTICE\[neopbx\]: SIP from 203.0.113.9: 2 messages rejected by the address list$' <<<"$out" || bad "no count of 203.0.113.9"
	grep -q 'NOTICE\[neopbx\]: SIP from 2001:db8::9: 1 message rejected by the address list$' <<<"$out" || bad "no count of 2001:db8::9"
	[ "$(grep -c 'NOTICE\[neopbx\]' <<<"$out")" = 4 ] || bad "the filter wrote other lines than the two addresses' (a line forged)"
	grep -qx 'args: -f -n -C /etc/asterisk/asterisk.conf' <<<"$out" || bad "standard error did not pass"
	[ "$(grep -c 'is rejected by the address list' <<<"$out")" = 2 ] || bad "not one first line per address"

	out=$(run -e STANDIN_RESTART=1)
	grep -qx 'filters: 1' <<<"$out" || bad "not one filter before the restart"
	grep -qx 'filters after the restart: 1' <<<"$out" || bad "a restart added a filter"

	out=$(run -e STANDIN_KILL=1)
	grep -qx 'a line after the filter stopped' <<<"$out" || bad "the log stopped with the filter"

	# Without -f (the console, rasterisk) the output is untouched
	out=$(docker run --rm --network none -v "$tmp:/opt/t:ro" -v "$tmp/logs.txt:/mnt/logs.txt:ro" "$system" \
		bash -c '/opt/t/sbin/asterisk -rx "core show version" | cat')
	grep -q 'apply_acl: Incoming SIP message from 203.0.113.9:5060' <<<"$out" || bad "the console lost a line"
	[ $fail = 0 ] && echo "quiet-acl: $system (bash $ver) ok"
done
exit $fail
