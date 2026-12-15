#!/usr/bin/env bash
# Prints the backtrace of every Asterisk core the call tests saved
# (calls/sandbox: Report, CoreDir): every thread's stack, with the
# function names the image keeps (its binaries lose only their debug
# information, bundle.sh), and the loaded modules.
#
#   backtrace.sh IMAGE [DIR]       backtrace.sh neopbx-asterisk:dev "$NEOPBX_CALLS_CORES"
#
# gdb comes from Debian's archive into a throwaway container of the same
# image, so the core meets the binaries and libraries it came from. Without
# cores it says so and succeeds.
set -euo pipefail

image=${1:?the Asterisk image the cores come from}
dir=${2:-${NEOPBX_CALLS_CORES:-${TMPDIR:-/tmp}/neopbx-calls-cores}}

shopt -s nullglob
cores=("$dir"/*core*)
if [ ${#cores[@]} -eq 0 ]; then
	echo "backtrace.sh: no Asterisk core in $dir"
	exit 0
fi

for core in "${cores[@]}"; do
	echo "backtrace.sh: $(basename "$core")"
	docker run --rm --user 0 --entrypoint sh -v "$core:/core:ro" "$image" -c '
		set -e
		apt-get -qq update >/dev/null
		DEBIAN_FRONTEND=noninteractive apt-get -qq install -y --no-install-recommends gdb libc6-dbg >/dev/null
		bin=/opt/neopbx/asterisk/sbin/asterisk.bin
		[ -x "$bin" ] || bin=/opt/neopbx/asterisk/sbin/asterisk
		gdb -batch -nx -q \
			-ex "set pagination off" \
			-ex "set solib-search-path /opt/neopbx/asterisk/lib:/opt/neopbx/asterisk/lib/deps:/opt/neopbx/asterisk/lib/asterisk/modules" \
			-ex "print \$_siginfo" \
			-ex "bt" \
			-ex "thread apply all bt" \
			-ex "info sharedlibrary" \
			"$bin" /core 2>&1
	' || echo "backtrace.sh: gdb could not read $(basename "$core")"
done
