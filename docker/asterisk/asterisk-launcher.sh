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

# neopbx-asterisk-log passes Asterisk's log through, but for the two lines
# Asterisk writes for every SIP packet its address list rejects: it writes
# one line when an address is first rejected and one with the count once
# the address has been quiet for a minute (decisions P154, P154a). It is a
# program of its own (logfilter/): the launcher hands it the output and
# reads none of it. Only standard output goes through it. When it stops,
# cat passes the rest, so Asterisk never meets a closed pipe. One filter
# for each Asterisk: a restart of Asterisk runs this launcher again, with
# the marker set, and keeps writing into the same filter.
if [ -z "${NEOPBX_ASTERISK_LOG_FILTER:-}" ] && [ -x "$bindir/neopbx-asterisk-log" ]; then
	for arg in "$@"; do
		# Asterisk in the foreground (-f, as the container and the systemd
		# unit start it) writes its log to standard output
		if [[ $arg =~ ^-[a-zA-Z]*f ]]; then
			export NEOPBX_ASTERISK_LOG_FILTER=1
			exec > >(
				"$bindir/neopbx-asterisk-log" || true
				exec cat
			)
			break
		fi
	done
fi

# Asterisk uses argv[0] to recognise rasterisk and to restart itself.
exec -a "$0" "$bindir/asterisk.bin" "$@"
