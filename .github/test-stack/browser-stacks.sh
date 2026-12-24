#!/usr/bin/env bash
# Starts the servers the browser tests need, side by side, and gives their
# addresses to the job's next steps through $GITHUB_ENV:
#
#   main    seeded, for every flow
#   fresh   no seed, for the first-run setup
#   idle    seeded, sessions end after a minute without activity
#   live    seeded, with the simulated Asterisk, for the live calls
#
#   browser-stacks.sh <bin dir>      the server built with the web app
#   browser-stacks.sh reset          puts the four back to how they started, at
#                                    the same addresses, for a second try
set -euo pipefail
bin="${1:?usage: browser-stacks.sh <bin dir>}"
up="$(dirname "$0")/up.sh"
pids=()
if [ "$bin" = reset ]; then
    for name in main fresh idle live; do
        "$up" reset "$name" >/dev/null &
        pids+=($!)
    done
    for pid in "${pids[@]}"; do
        wait "$pid"
    done
    exit 0
fi
STACK_SESSION_LIMIT=off "$up" start main "$bin" &
pids+=($!)
STACK_SEED=0 "$up" start fresh "$bin" &
pids+=($!)
"$up" start idle "$bin" NEOPBX_SESSION_IDLE_SECONDS=60 &
pids+=($!)
STACK_SESSION_LIMIT=off "$up" start live "$bin" NEOPBX_ASTERISK=on NEOPBX_ASTERISK_SIMULATED=on &
pids+=($!)
for pid in "${pids[@]}"; do
    wait "$pid"
done
{
    echo "NEOPBX_URL=$("$up" url main)"
    echo "E2E_SECRETS_DIR=$("$up" secrets main)"
    echo "E2E_FRESH_URL=$("$up" url fresh)"
    echo "E2E_IDLE_URL=$("$up" url idle)"
    echo "E2E_IDLE_SECRETS_DIR=$("$up" secrets idle)"
    echo "E2E_LIVE_URL=$("$up" url live)"
    echo "E2E_LIVE_SECRETS_DIR=$("$up" secrets live)"
} >>"$GITHUB_ENV"
