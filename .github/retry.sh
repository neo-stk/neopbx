#!/usr/bin/env bash
# Runs a command that fetches or starts something from outside the
# repository again when it fails: a download, a package install, a
# container pull. Never put it around a test: a retry there hides a fault.
#
#   retry.sh <tries> <seconds per try> <command> [args ...]
#
# Each try ends after <seconds per try> (TERM, then KILL 10 s later).
# Between tries it waits RETRY_WAIT seconds (10), twice that, ... The
# exit status is the last try's; the run log shows each failed try
# as a warning.
set -uo pipefail

tries="${1:-}"
limit="${2:-}"
if ! [[ "$tries" =~ ^[1-9][0-9]*$ ]] || ! [[ "$limit" =~ ^[1-9][0-9]*$ ]] || [ "$#" -lt 3 ]; then
    echo "retry.sh <tries> <seconds per try> <command> [args ...]" >&2
    exit 2
fi
shift 2

# One try, ended after $limit seconds. macOS runners have no timeout(1):
# gtimeout when Homebrew's coreutils are there, else a watchdog in bash.
limited() {
    if command -v timeout >/dev/null 2>&1; then
        timeout -k 10 "$limit" "$@"
        return
    fi
    if command -v gtimeout >/dev/null 2>&1; then
        gtimeout -k 10 "$limit" "$@"
        return
    fi
    local started=$SECONDS
    "$@" &
    local pid=$!
    (sleep "$limit" && kill -TERM "$pid" 2>/dev/null && sleep 10 && kill -KILL "$pid" 2>/dev/null) &
    local dog=$!
    wait "$pid"
    local code=$?
    pkill -P "$dog" 2>/dev/null
    kill "$dog" 2>/dev/null
    wait "$dog" 2>/dev/null
    # Ended by the watchdog: the same status as timeout(1)
    if [ $((SECONDS - started)) -ge "$limit" ] && { [ "$code" -eq 143 ] || [ "$code" -eq 137 ]; }; then
        return 124
    fi
    return "$code"
}

for ((i = 1; ; i++)); do
    limited "$@"
    rc=$?
    if [ "$rc" -eq 0 ]; then
        exit 0
    fi
    what="failed with $rc"
    if [ "$rc" -eq 124 ] || [ "$rc" -eq 137 ]; then
        what="ran longer than $limit s"
    fi
    if [ "$i" -ge "$tries" ]; then
        echo "::error::'$1' $what, try $i of $tries; giving up."
        exit "$rc"
    fi
    echo "::warning::'$1' $what, try $i of $tries; trying again."
    sleep $((${RETRY_WAIT:-10} * i))
done
