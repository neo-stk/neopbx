#!/usr/bin/env bash
# Checks that TLS and secure WebSockets without a CA file trust the system's
# certificate store and nothing else (src/trust.c), and that a refused
# certificate says why, with the self-test's trust variant and the files of
# test/trust-ca.sh:
#
#   native/trusttest.sh before <dir> <how to run sipcore-cli...>
#       the authority is not in the store yet: refused as unknown
#   native/trusttest.sh after <dir> <how to run sipcore-cli...>
#       it is: connected, and its certificates for another address and from
#       2020 are refused as such
#
# <dir> is the folder of the .pem files as sipcore-cli sees it (on the
# device for adb shell, the Mac's for simctl spawn).
set -uo pipefail
phase=$1 dir=$2
shift 2
fail=0
expect() { # ok|<why it is refused> <what> <pem file> <cli...>
	local want=$1 what=$2 pem=$3 transport out line
	shift 3
	for transport in tls wss; do
		out=$("$@" --selftest trust "$transport" "$dir/$pem" 2>&1 | tr -d '\r')
		[ "$want" = ok ] && line="selftest: ok" || line="selftest: refused: $want"
		if printf '%s\n' "$out" | grep -qx "$line"; then
			echo "ok: $transport, $what ($want)"
		else
			printf '%s\n' "$out" | tail -40
			echo "FAILED: $transport, $what: want $want"
			fail=1
		fi
	done
}
case $phase in
before)
	expect authority "an authority the system does not know" server.pem "$@"
	;;
after)
	expect ok "an authority of the system's store" server.pem "$@"
	expect name "its certificate for another address" wrong-name.pem "$@"
	expect expired "its certificate from 2020" expired.pem "$@"
	;;
*)
	echo "usage: trusttest.sh before|after <dir> <sipcore-cli...>" >&2
	exit 2
	;;
esac
exit $fail
