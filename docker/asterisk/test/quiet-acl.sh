#!/bin/bash
# Runs the launcher with a stand-in for asterisk.bin that writes the two
# lines Asterisk writes for every SIP packet its ACL rejects, between
# ordinary log lines, and checks what reaches the log (decision P154).
#
# Usage: test/quiet-acl.sh
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/sbin"
cp "$here/asterisk-launcher.sh" "$tmp/sbin/asterisk"
cat >"$tmp/sbin/asterisk.bin" <<'BIN'
#!/bin/bash
echo "[2026-12-15T09:19:32.324Z] NOTICE[1]: indications.c:424 ast_set_indication_country: Setting default indication country to 'de'"
for i in 1 2 3; do
	echo "[2026-12-15T09:19:33.000Z] NOTICE[34]: acl.c:820 ast_apply_acl_internal: SIP ACL: Rejecting '203.0.113.9' due to a failure to pass ACL 'neopbx-addresses'"
	echo "[2026-12-15T09:19:33.000Z] NOTICE[34]: res_pjsip/pjsip_distributor.c:687 apply_acl: Incoming SIP message from 203.0.113.9:5060 did not pass ACL test"
done
echo "[2026-12-15T09:19:34.000Z] NOTICE[34]: res_pjsip/pjsip_distributor.c:687 apply_acl: Incoming SIP message from [2001:db8::9]:5060 did not pass ACL test" >&2
echo "[2026-12-15T09:19:35.000Z] WARNING[40]: chan_pjsip.c:2823 request: Failed to create outgoing session to endpoint 'dev-1'"
echo "args: $*"
BIN
chmod +x "$tmp/sbin/asterisk" "$tmp/sbin/asterisk.bin"
fail=0
check() { if ! grep -qF -- "$2" <<<"$out"; then echo "FAIL: $1: no \"$2\" in:"; echo "$out"; fail=1; fi; }
refuse() { if grep -qF -- "$2" <<<"$out"; then echo "FAIL: $1: \"$2\" in:"; echo "$out"; fail=1; fi; }

out=$("$tmp/sbin/asterisk" -f -n -C /etc/asterisk/asterisk.conf | cat)
check "ordinary lines pass" "Setting default indication country"
check "warnings pass" "Failed to create outgoing session"
check "standard error passes" "args: -f -n -C /etc/asterisk/asterisk.conf"
refuse "no rejection line" "did not pass ACL test"
refuse "no ACL line" "SIP ACL: Rejecting"
check "one line at the start" "SIP from 203.0.113.9 is rejected by the address list"
check "the count at the end" "SIP from 203.0.113.9: 3 messages rejected by the address list"
check "IPv6 without brackets and port" "SIP from 2001:db8::9: 1 messages rejected"
[ "$(grep -c 'is rejected by the address list' <<<"$out")" = 2 ] || { echo "FAIL: one start line per address"; echo "$out"; fail=1; }

# Without -f (the console, rasterisk) the output is untouched
out=$("$tmp/sbin/asterisk" -rx "core show version" | cat)
check "the console keeps every line" "did not pass ACL test"

[ $fail = 0 ] && echo "quiet-acl: ok"
exit $fail
