#!/usr/bin/env bash
# The contract suite against fresh servers of the test stack, the same on a
# developer's machine and in CI. See docs/contract-tests.md.
#
#   contract.sh <layer> <bin dir> [go test arguments ...]
#
# <layer> is matrix, cases, limits, all or alone. Each layer gets a server of its
# own, started fresh and seeded, and stopped afterwards: the matrix writes
# to everything it reaches, the cases expect a server as the seed left it,
# and limits needs one whose rate limits are low. The console's websocket
# is opened after the cases, on their server. alone runs the cases once more
# with the server put back to its seed before each group, which proves that no
# group leans on another (SQLite only; CI runs it at night). It splits the
# groups over four servers.
# <bin dir> holds neopbx-server and devseed, as for up.sh.
#
# Environment: STACK_DB=postgres runs the servers on PostgreSQL (up.sh).
# CONTRACT_CASES names the groups of the cases to run, separated by spaces;
# unset, "all" runs every group. In CI (CONTRACT_REPEAT=0 turns it off) a layer
# that fails runs once more on a server of its own, since the first one is no
# longer as the seed left it (docs/flaky-tests.md).
# CONTRACT_RECORD=1 and CONTRACT_REWRITE=... record goldens instead of
# comparing (docs/contract-tests.md). The suite's summary is printed at
# the end of each layer.
set -euo pipefail

layer="${1:-}"
bin="${2:-}"
if [ -z "$layer" ] || [ -z "$bin" ]; then
    sed -n '2,21p' "$0"
    exit 2
fi
shift 2
case "$layer" in
    matrix) layers=(matrix) ;;
    cases) layers=(cases) ;;
    limits) layers=(limits) ;;
    all) layers=(matrix cases limits) ;;
    alone) layers=(alone-1 alone-2 alone-3 alone-4) ;;
    *)
        echo "contract.sh: the layer is matrix, cases, limits, all or alone" >&2
        exit 2
        ;;
esac

here="$(cd "$(dirname "$0")" && pwd)"
up="$here/up.sh"
suite="$here/../../neopbx-server/console/contract"
db="${STACK_DB:-sqlite}"
rc=0

# run_layer starts a layer's server, runs its tests and stops it
run_layer() {
    local l="$1" name="contract-$db-$1" run reset="" part="" rc=0
    shift
    # shellcheck disable=SC2064 # the name of this layer
    trap "'$up' stop '$name' || true" EXIT
    local settings=()
    case "$l" in
        matrix) run='^TestMatrix$' ;;
        cases)
            run='^(TestCases|TestSockets)$'
            if [ -n "${CONTRACT_CASES-all}" ] && [ "${CONTRACT_CASES-all}" != all ]; then
                # The websocket stands after the cases, whose goldens expect
                # the server as the seed left it
                run="^TestCases\$/^(${CONTRACT_CASES// /|})\$|^TestSockets\$"
            elif [ "${CONTRACT_CASES-all}" != all ]; then
                run='^TestSockets$'
            fi
            ;;
        alone-*)
            run='^TestCases$'
            reset="$up reset $name"
            part="${l#alone-}/${#layers[@]}"
            ;;
        limits)
            run='^TestLimits$'
            # The start waits for /api/health, which counts against the address
            settings=(NEOPBX_RATE_LIMIT_API=60 NEOPBX_RATE_LIMIT_READ=3)
            ;;
    esac
    STACK_SESSION_LIMIT=off "$up" start "$name" "$bin" ${settings[@]+"${settings[@]}"} >/dev/null
    echo "== contract $l on $db"
    # Without a package argument go test prints the suite's summary also
    # when it passes
    if ! (cd "$suite" && CONTRACT_URL="$("$up" url "$name")" CONTRACT_SECRETS_DIR="$("$up" secrets "$name")" \
        CONTRACT_RESET="$reset" CONTRACT_PART="$part" \
        go test -tags contract -count=1 -run "$run" "$@"); then
        rc=1
        "$up" logs "$name" || true
    fi
    "$up" stop "$name"
    trap - EXIT
    return "$rc"
}

if [ "$layer" = alone ]; then
    out="$(mktemp -d)"
    pids=()
    for l in "${layers[@]}"; do
        (run_layer "$l" "$@") >"$out/$l" 2>&1 &
        pids+=($!)
    done
    for i in "${!pids[@]}"; do
        wait "${pids[$i]}" || rc=1
        cat "$out/${layers[$i]}"
    done
    rm -rf "$out"
else
    for l in "${layers[@]}"; do
        if [ -n "${CI:-}" ] && [ "${CONTRACT_REPEAT:-1}" = 1 ] && [ -z "${CONTRACT_RECORD:-}" ]; then
            CONTRACT_REPEAT=0 python3 -I "$here/../ci/again.py" command "contract $l on $db" -- "$0" "$l" "$bin" "$@" || rc=1
        else
            run_layer "$l" "$@" || rc=1
        fi
    done
fi
exit "$rc"
