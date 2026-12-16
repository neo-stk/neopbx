#!/usr/bin/env bash
# Prints the backtrace of every Asterisk core the call tests saved
# (calls/sandbox: Report, CoreDir): the signal, the crashed thread, every
# thread's stack, with the function names the image keeps (its binaries
# lose only their debug information, bundle.sh), and the loaded modules.
#
#   backtrace.sh IMAGE [DIR]       backtrace.sh neopbx-asterisk:dev "$NEOPBX_CALLS_CORES"
#
# gdb runs in a Debian container and reads the image's own files as its
# sysroot, exported once, so the core meets exactly the binaries and
# libraries it came from: installing gdb into the image itself would
# upgrade its libc and break the unwinding. Without cores it says so and
# succeeds.
set -euo pipefail

image=${1:?the Asterisk image the cores come from}
dir=${2:-${NEOPBX_CALLS_CORES:-${TMPDIR:-/tmp}/neopbx-calls-cores}}
# The Debian of the image's runtime (docker/asterisk/Dockerfile, RUN_BASE)
gdb_image=${GDB_IMAGE:-mirror.gcr.io/library/debian:13-slim}

shopt -s nullglob
cores=("$dir"/*core*)
if [ ${#cores[@]} -eq 0 ]; then
	echo "backtrace.sh: no Asterisk core in $dir"
	exit 0
fi

root=$(mktemp -d)
cid=$(docker create "$image")
trap 'docker rm -f "$cid" >/dev/null 2>&1 || true; rm -rf "$root"' EXIT
docker export "$cid" | tar -x -C "$root" --exclude='dev/*' --exclude='proc/*' --exclude='sys/*' 2>/dev/null || true
bin=/opt/neopbx/asterisk/sbin/asterisk.bin
[ -f "$root$bin" ] || bin=/opt/neopbx/asterisk/sbin/asterisk

for core in "${cores[@]}"; do
	echo "backtrace.sh: $(basename "$core")"
	docker run --rm -v "$root:/sysroot:ro" -v "$core:/core:ro" -e BIN="$bin" "$gdb_image" sh -c '
		set -e
		apt-get -qq update >/dev/null
		DEBIAN_FRONTEND=noninteractive apt-get -qq install -y --no-install-recommends gdb >/dev/null
		gdb -batch -nx -q \
			-ex "set pagination off" \
			-ex "set sysroot /sysroot" \
			-ex "set solib-search-path /sysroot/opt/neopbx/asterisk/lib:/sysroot/opt/neopbx/asterisk/lib/deps:/sysroot/opt/neopbx/asterisk/lib/asterisk/modules" \
			-ex "print \$_siginfo" \
			-ex "bt" \
			-ex "thread apply all bt" \
			-ex "info sharedlibrary" \
			"/sysroot$BIN" /core 2>&1
	' || echo "backtrace.sh: gdb could not read $(basename "$core")"
done
