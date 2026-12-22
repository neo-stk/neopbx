#!/usr/bin/env bash
# The contract suite against fresh servers of the test stack, the same on a
# developer's machine and in CI. See docs/contract-tests.md.
#
#   contract.sh <layer> <bin dir> [go test arguments ...]
#
# <layer> is matrix, cases, limits or all. Each layer gets a server of its
# own, started fresh and seeded, and stopped afterwards: the matrix writes
# to everything it reaches, the cases expect a server as the seed left it,
# and limits needs one whose rate limits are low. The console's websocket
# is opened after the cases, on their server.
# <bin dir> holds neopbx-server and devseed, as for up.sh.
#
# Environment: STACK_DB=postgres runs the servers on PostgreSQL (up.sh).
# CONTRACT_RECORD=1 and CONTRACT_REWRITE=... record goldens instead of
# comparing (docs/contract-tests.md). The suite's summary is printed at
# the end of each layer.
set -euo pipefail

layer="${1:-}"
bin="${2:-}"
if [ -z "$layer" ] || [ -z "$bin" ]; then
    sed -n '2,17p' "$0"
    exit 2
fi
shift 2
case "$layer" in
    matrix) layers=(matrix) ;;
    cases) layers=(cases) ;;
    limits) layers=(limits) ;;
    all) layers=(matrix cases limits) ;;
    *)
        echo "contract.sh: the layer is matrix, cases, limits or all" >&2
        exit 2
        ;;
esac

here="$(cd "$(dirname "$0")" && pwd)"
up="$here/up.sh"
suite="$here/../../neopbx-server/console/contract"
db="${STACK_DB:-sqlite}"
rc=0
for l in "${layers[@]}"; do
    name="contract-$db-$l"
    trap '"$up" stop "$name" || true' EXIT
    settings=()
    case "$l" in
        matrix) run='^TestMatrix$' ;;
        cases) run='^(TestCases|TestSockets)$' ;;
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
        go test -tags contract -count=1 -run "$run" "$@"); then
        rc=1
        "$up" logs "$name" || true
    fi
    "$up" stop "$name"
    trap - EXIT
done
exit "$rc"
