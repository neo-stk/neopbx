#!/usr/bin/env bash
# Lists the tests that failed in CI and passed on the same commit: the
# flaky ones. See docs/flaky-tests.md.
#
#   .github/flaky.sh [days]     the last <days> days of the CI workflow (7)
#
# It reads the runs, the jobs of each attempt that failed and passed later,
# and those jobs' logs, through gh. Everything it fetched stays in
# ${FLAKY_CACHE:-$TMPDIR/neopbx-flaky}, so a second run asks GitHub only
# for what is new. The API quota is shared: keep the days small.
#
# Output: one line per test, the most frequent first, with the number of
# failures, the test's name and the address of one failed job. A failed job
# with no test name in its log is listed by the job's step that failed.
set -euo pipefail

days="${1:-7}"
if ! [[ "$days" =~ ^[0-9]+$ ]] || [ "$days" -lt 1 ] || [ "$days" -gt 30 ]; then
    echo "flaky.sh: days is a number from 1 to 30" >&2
    exit 2
fi
repo="${FLAKY_REPO:-neo-stk/neopbx}"
cache="${FLAKY_CACHE:-${TMPDIR:-/tmp}/neopbx-flaky}"
mkdir -p "$cache/jobs" "$cache/logs"
since="$(date -u -d "$days days ago" +%Y-%m-%d 2>/dev/null || date -u -v-"$days"d +%Y-%m-%d)"

# Runs are listed again every time: their conclusions change
gh run list -R "$repo" --workflow CI --created ">=$since" --limit 1000 \
    --json databaseId,headSha,conclusion,attempt >"$cache/runs.json"

# Commits that went green, with a failed run or a run that needed a retry:
# every attempt before the green one of such a run
jq -r '
    group_by(.headSha)[]
    | select(any(.conclusion == "success"))
    | .[] | select(.conclusion == "failure" or .attempt > 1)
    | . as $r
    | if .conclusion == "success" then range(1; .attempt) else range(1; .attempt + 1) end
    | "\($r.databaseId) \(.)"' "$cache/runs.json" >"$cache/attempts.txt"

: >"$cache/failures.txt"
while read -r run attempt; do
    jobs="$cache/jobs/$run-$attempt.json"
    if ! jq -e '.jobs | type == "array"' "$jobs" >/dev/null 2>&1; then
        gh api "repos/$repo/actions/runs/$run/attempts/$attempt/jobs?per_page=100" >"$jobs.tmp"
        mv "$jobs.tmp" "$jobs"
    fi
    jq -r '.jobs[]
        | select((.conclusion == "failure" or .conclusion == "timed_out") and .name != "CI passed")
        | "\(.id)\t\(.html_url)\t\(.name)\t\([.steps[]? | select(.conclusion == "failure") | .name] | first // "no step")"' \
        "$jobs" | while IFS=$'\t' read -r job url name step; do
        log="$cache/logs/$job.log"
        if [ ! -s "$log" ]; then
            gh api --allow-escape-sequences "repos/$repo/actions/jobs/$job/logs" >"$log.tmp" 2>/dev/null || true
            mv "$log.tmp" "$log"
        fi
        # Go: a failed top-level test, or a package that timed out.
        # Playwright: the numbered summary lines. Flutter: its failed lines.
        tests="$(sed -E 's/^[0-9TZ:.-]+ //; s/\x1b\[[0-9;]*m//g' "$log" | grep -oE \
            -e '^--- FAIL: [A-Za-z0-9_/]+' \
            -e '^FAIL[[:space:]]+github\.com/[^[:space:]]+' \
            -e '^ +[0-9]+\) (\[[a-z]+\] › )?[^ ]+\.spec\.ts:[0-9]+:[0-9]+ › .*[^ ]' \
            -e '❌ [^ ]+_test\.dart: .*' |
            sed -E 's/^--- FAIL: /go /; s/^FAIL[[:space:]]+/go package /; s/^ +[0-9]+\) (\[[a-z]+\] › )?/e2e /; s/^❌ .*\/(apps\/[^:]+)/dart \1/; s/ \(failed\)$//' |
            sort -u || true)"
        # A package line only names where the test was; keep it when it is
        # all there is (a timeout or a panic)
        if grep -q '^go [^p]' <<<"$tests"; then
            tests="$(grep -v '^go package ' <<<"$tests")"
        fi
        if [ -z "$tests" ]; then
            tests="job $name: $step"
        fi
        while read -r t; do
            printf '%s\t%s\n' "$t" "$url" >>"$cache/failures.txt"
        done <<<"$tests"
    done
done <"$cache/attempts.txt"

if [ ! -s "$cache/failures.txt" ]; then
    echo "No test failed and passed on the same commit since $since."
    exit 0
fi
echo "Tests that failed and passed on the same commit since $since:"
awk -F'\t' '{n[$1]++; u[$1] = $2} END {for (t in n) printf "%3d  %s\n     %s\n", n[t], t, u[t]}' \
    "$cache/failures.txt" | paste - - | sort -rn | tr '\t' '\n'
