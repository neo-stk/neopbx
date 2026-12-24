#!/usr/bin/env bash
# Gets a release past the tests of pull requests. The organisation has 60
# runners at once for all its repositories and the queue knows no priority, so a
# release's jobs wait behind every test that was there first (docs/updates.md).
#
#   release-room.sh make             cancels the runs of CI for pull requests
#                                    that wait or run, and writes their ids to
#                                    $GITHUB_OUTPUT (runs)
#   release-room.sh give-back <ids>  starts those runs again, unless their pull
#                                    request has a newer commit or was closed
#   ROOM_DRY=1                       says what it would do and does nothing
#
# It needs GH_TOKEN with actions: write, and GH_REPO. Runs on main, at night, by
# hand and those of releases go on. Nothing here fails a release: what GitHub
# refuses is a warning.
set -uo pipefail
repo="${GH_REPO:?}"

run() {
    if [ -n "${ROOM_DRY:-}" ]; then
        echo "would run: $*"
    else
        "$@" >/dev/null 2>&1
    fi
}

case "${1:-}" in
    make)
        ids=()
        for status in queued pending in_progress; do
            while read -r id; do
                [[ "$id" =~ ^[0-9]+$ ]] || continue
                # --force: a plain cancel leaves "CI passed", which always runs,
                # in the queue, and GitHub starts a run again only once it ended
                if run gh run cancel --force "$id" -R "$repo"; then
                    ids+=("$id")
                else
                    echo "::warning::Run $id could not be cancelled"
                fi
            done < <(gh api "repos/$repo/actions/workflows/ci.yml/runs?event=pull_request&status=$status&per_page=100" --jq '.workflow_runs[].id')
        done
        echo "Cancelled for the release, to start again after it: ${ids[*]:-none}"
        echo "runs=${ids[*]:-}" >>"${GITHUB_OUTPUT:-/dev/stdout}"
        ;;
    give-back)
        shift
        # shellcheck disable=SC2048,SC2086 # one word per id
        for id in $*; do
            [[ "$id" =~ ^[0-9]+$ ]] || continue
            IFS=$'\t' read -r sha branch < <(gh api "repos/$repo/actions/runs/$id" --jq '[.head_sha, .head_branch] | @tsv')
            open=$(gh pr list -R "$repo" --state open --head "$branch" --json headRefOid --jq '.[].headRefOid')
            if [ -z "$sha" ] || ! grep -qx "$sha" <<<"$open"; then
                echo "Run $id: $branch moved on or was closed"
            elif run gh run rerun "$id" -R "$repo"; then
                echo "Run $id of $branch starts again"
            else
                echo "::warning::Run $id of $branch could not be started again: gh run rerun $id"
            fi
        done
        ;;
    *)
        echo "usage: release-room.sh make | give-back <run ids>" >&2
        exit 2
        ;;
esac
exit 0
