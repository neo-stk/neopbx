#!/bin/bash
# Keep the bundled OpenSSL's config and provider search path inside the tree.
# Resolve symlinks so this also works via /usr/local/bin and after relocation.
set -eu

launcher=$(readlink -f -- "$0")
bindir=${launcher%/*}
prefix=${bindir%/*}

export OPENSSL_CONF=$prefix/share/neopbx/openssl.cnf
export OPENSSL_MODULES=$prefix/lib/ossl-modules
# NeoPBX writes logger.conf with times in UTC and a trailing Z, which is
# only true when Asterisk runs in UTC. The same for every start: the
# container, systemd and the console (#19).
export TZ=UTC

# quiet_acl passes Asterisk's log through, but for the two lines Asterisk
# writes for every SIP packet its ACL rejects ("SIP ACL: Rejecting ..." and
# "Incoming SIP message from ... did not pass ACL test"). A blocked address
# that sends a hundred packets a second would turn the journal or the
# container log over within minutes. Instead it writes one line when an
# address is first rejected and one with the count once the address has
# been quiet for a minute (decision P154). Where the server manages the
# firewall set, such packets never reach Asterisk at all.
quiet_acl() {
	local line raw addr now a rc
	local -A count seen
	stamp() { date -u +%Y-%m-%dT%H:%M:%S.000Z; }
	flush() {
		for a in "${!seen[@]}"; do
			if [ "${1:-}" = all ] || ((now - seen[$a] >= 60)); then
				printf '[%s] NOTICE[neopbx]: SIP from %s: %d messages rejected by the address list\n' "$(stamp)" "$a" "${count[$a]}"
				unset 'seen[$a]' 'count[$a]'
			fi
		done
	}
	while :; do
		rc=0
		IFS= read -r -t 30 line || rc=$?
		now=$(date +%s)
		if ((rc == 0)); then
			raw=
			if [[ $line =~ Incoming\ SIP\ message\ from\ ([^ ]+)\ did\ not\ pass\ ACL\ test ]]; then
				raw=${BASH_REMATCH[1]}
			elif [[ $line =~ Rejecting\ \'([^\']+)\'\ due\ to\ a\ failure\ to\ pass\ ACL ]]; then
				raw=${BASH_REMATCH[1]}
			fi
			if [ -n "$raw" ]; then
				# 203.0.113.9:5060 and [2001:db8::9]:5060 without the port
				if [[ $raw == \[* ]]; then
					addr=${raw#\[}
					addr=${addr%%\]*}
				elif [[ $raw == *:*:* ]]; then
					addr=$raw
				else
					addr=${raw%%:*}
				fi
				if [ -z "${seen[$addr]+x}" ]; then
					printf '[%s] NOTICE[neopbx]: SIP from %s is rejected by the address list; its messages are counted, not logged\n' "$(stamp)" "$addr"
					count[$addr]=0
				fi
				# Two lines for each packet: count one of them
				[[ $line == *"did not pass ACL test"* ]] && count[$addr]=$((count[$addr] + 1))
				seen[$addr]=$now
			else
				printf '%s\n' "$line"
			fi
		elif ((rc <= 128)); then
			# The end of Asterisk's output
			[ -n "$line" ] && printf '%s' "$line"
			flush all
			return 0
		fi
		flush
	done
}

# Asterisk in the foreground (-f, as the container and the systemd unit
# start it) writes its log to standard output and standard error.
for arg in "$@"; do
	if [[ $arg =~ ^-[a-zA-Z]*f ]]; then
		# Without set -e, and cat after it: whatever happens to the filter,
		# Asterisk's output keeps flowing, so Asterisk never meets a closed
		# pipe
		exec > >(
			set +eu
			quiet_acl
			cat
		) 2>&1
		break
	fi
done

# Asterisk uses argv[0] to recognise rasterisk and to restart itself.
exec -a "$0" "$bindir/asterisk.bin" "$@"
