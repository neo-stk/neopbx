#!/usr/bin/env bash
# Checks that TLS without a CA file trusts the system's certificate store
# (src/trust.c), with the self-test's trust variant and the files of
# test/trust-ca.sh:
#
#   native/trusttest.sh before <dir> <how to run sipcore-cli...>
#       the authority is not in the store yet: the call must be refused
#   native/trusttest.sh after <dir> <how to run sipcore-cli...>
#       it is: the call must connect, and a certificate of the same
#       authority for another address must still be refused
#
# <dir> is the folder of server.pem and wrong-name.pem as sipcore-cli sees
# it (on the device for adb shell, the Mac's for simctl spawn).
set -uo pipefail
phase=$1 dir=$2
shift 2
run() { "$@" 2>&1 | grep '^selftest:'; return "${PIPESTATUS[0]}"; }
expect() {
	local want=$1 what=$2 pem=$3 out rc
	shift 3
	out=$(run "$@" --selftest trust "$dir/$pem")
	rc=$?
	if { [ "$want" = ok ] && [ $rc = 0 ]; } || { [ "$want" = refused ] && [ $rc != 0 ]; }; then
		echo "ok: $what ($want)"
		return 0
	fi
	printf '%s\n' "$out"
	echo "FAILED: $what: want $want, exit $rc"
	return 1
}
case $phase in
before)
	expect refused "an authority the system does not know" server.pem "$@"
	;;
after)
	fail=0
	expect ok "an authority of the system's store" server.pem "$@" || fail=1
	expect refused "its certificate for another address" wrong-name.pem "$@" || fail=1
	exit $fail
	;;
*)
	echo "usage: trusttest.sh before|after <dir> <sipcore-cli...>" >&2
	exit 2
	;;
esac
