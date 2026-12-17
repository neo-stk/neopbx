#!/bin/bash
#
# The digests a release names its images by (#121), checked before the
# release workflow pins them into compose.yml (install/pin-digests.sh):
#
# - the server's image for the file's version tag is in the registry for
#   linux/amd64 and linux/arm64, and both carry the release tag's commit as
#   their org.opencontainers.image.revision: Docker publish built them from
#   that very commit;
# - Asterisk's image for the file's recipe ref is there; its tag is the
#   recipe's hash, so the tag alone names what is in it.
#
# Both share one deadline (WAIT_SECONDS, default 600), for the registry to
# show a push that just ended. On a miss it stops with what the registry
# said and which commit to tag. Prints server=sha256:... and
# asterisk=sha256:... for the workflow.
#
#   install/release-images.sh dist/compose.yml "$(git rev-parse HEAD)"
#
# IMAGETOOLS replaces "docker buildx imagetools inspect" (the tests).

set -Eeuo pipefail

compose=${1:?usage: release-images.sh COMPOSE COMMIT}
commit=${2:?usage: release-images.sh COMPOSE COMMIT}
read -r -a inspect <<<"${IMAGETOOLS:-docker buildx imagetools inspect}"
deadline=$((SECONDS + ${WAIT_SECONDS:-600}))

# default KEY: the default compose.yml names for an image setting
default() { sed -n "s/.*\${$1:-\([^}]*\)}.*/\1/p" "$compose" | head -n 1; }

server_ref="$(default SERVER_IMAGE):$(default SERVER_TAG)"
asterisk_ref="$(default ASTERISK_IMAGE):$(default ASTERISK_TAG)"

# digest REF: the index digest of REF, tried until the deadline
digest() {
	local out err
	err=$(mktemp)
	while :; do
		if out=$("${inspect[@]}" "$1" 2>"$err") && d=$(awk '/^Digest:/ {print $2; exit}' <<<"$out") && [ -n "$d" ]; then
			rm -f "$err"
			printf '%s\n' "$d"
			return 0
		fi
		if [ "$SECONDS" -ge "$deadline" ]; then
			echo "release-images: $1 is not in the registry. What it said last:" >&2
			sed 's/^/  /' "$err" >&2
			rm -f "$err"
			return 1
		fi
		sleep 15
	done
}

# revisions REF: each platform of REF with its revision label, one
# "platform revision" a line
revisions() {
	"${inspect[@]}" "$1" --format '{{json .Image}}' | python3 -c '
import json, sys
images = json.load(sys.stdin)
if "config" in images:  # one platform only
    images = {"(one platform)": images}
for platform, image in sorted(images.items()):
    labels = (image.get("config") or {}).get("Labels") or {}
    print(platform, labels.get("org.opencontainers.image.revision", "(none)"))'
}

server=$(digest "$server_ref")
asterisk=$(digest "$asterisk_ref")
bad=""
seen=""
while read -r platform revision; do
	seen+=" $platform"
	[ "$revision" = "$commit" ] || bad+="  $platform was built from $revision"$'\n'
done < <(revisions "$server_ref")
for want in linux/amd64 linux/arm64; do
	case "$seen " in *" $want "*) ;; *) bad+="  $want is missing"$'\n' ;; esac
done
if [ -n "$bad" ]; then
	echo "release-images: $server_ref is not the release tag's commit $commit:" >&2
	printf '%s' "$bad" >&2
	echo "Tag the commit Docker publish built $server_ref from (its version bump on main), after that run has ended; or run Docker publish while the tag's commit is main's head, then tag it." >&2
	exit 1
fi
printf 'server=%s\nasterisk=%s\n' "$server" "$asterisk"
