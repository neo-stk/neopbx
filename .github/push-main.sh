#!/usr/bin/env bash
# Pushes the commit a workflow made (HEAD) to main: a version bump or a pin
# (version-bump.yml, native-pins.yml, soundpacks.yml, speech-engine.yml).
# When main moved meanwhile it rebases and tries again, five times in all.
#
#   push-main.sh        in the checkout, with the commit made
#
# With MAIN_PUSH_KEY, the deploy key of the environment main-push, it pushes
# over SSH with that key, which main's rules let through. A key that GitHub
# refuses fails the run: the workflow token does not step in, since that would
# hide it. Without the key, it pushes with the token the checkout holds.
#
# A push with the workflow token starts no workflow, one with a key does. So
# the commit's message has to hold [skip ci], which GitHub reads on a push:
# without it a pin would start a bump, the bump a build, and the build the
# next pin. The marker goes below the subject line.
set -euo pipefail

if [[ "$(git log -1 --format=%B)" != *"[skip ci]"* ]]; then
    echo "The commit \"$(git log -1 --format=%s)\" does not say [skip ci], so its push would start workflows. Nothing was pushed." >&2
    exit 1
fi

to=origin
if [ -n "${MAIN_PUSH_KEY:-}" ]; then
    dir=$(mktemp -d "${RUNNER_TEMP:-/tmp}/main-push.XXXXXX")
    trap 'rm -rf "$dir"' EXIT
    (umask 077 && printf '%s\n' "${MAIN_PUSH_KEY//$'\r'/}" >"$dir/key")
    # GitHub's host key, from https://api.github.com/meta
    echo "github.com ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl" >"$dir/known_hosts"
    export GIT_SSH_COMMAND="ssh -F /dev/null -i '$dir/key' -o IdentitiesOnly=yes -o IdentityAgent=none -o BatchMode=yes \
-o StrictHostKeyChecking=yes -o UserKnownHostsFile='$dir/known_hosts' -o GlobalKnownHostsFile=/dev/null"
    to=git@github.com:$GITHUB_REPOSITORY.git
fi
unset MAIN_PUSH_KEY

for attempt in 1 2 3 4 5; do
    if git push "$to" HEAD:refs/heads/main; then
        exit 0
    fi
    echo "Push failed (attempt $attempt of 5), rebasing and trying again"
    if ! git pull --rebase origin refs/heads/main; then
        git rebase --abort || true
        echo "The commit does not rebase onto main without conflicts"
        exit 1
    fi
done
echo "The commit could not be pushed"
exit 1
