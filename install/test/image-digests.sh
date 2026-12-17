#!/bin/bash
#
# Each image install/compose.yml names by tag and digest has the digest
# the registry has for that tag (the multi-arch index), so a tag bumped
# without its digest cannot keep pulling the old image under the new name.
# Needs the network: CI runs it beside livekit-pins.sh.
#
#   install/test/image-digests.sh

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
compose=$here/../compose.yml
failures=0
checked=0
# Each line naming an image with ${X_IMAGE:-repo}:${X_TAG:-tag@sha256:...}
# shellcheck disable=SC2016 # a sed pattern, not an expansion
pattern='s/.*\${[A-Z_]*_IMAGE:-\([^}]*\)}:\${[A-Z_]*_TAG:-\([^}]*@sha256:[0-9a-f]*\)}.*/\1 \2/p'
while read -r repo ref; do
	tag=${ref%@*}
	want=${ref#*@}
	# The whole answer first: awk leaving early would end docker on SIGPIPE
	out=$(docker buildx imagetools inspect "$repo:$tag" </dev/null 2>&1) || true
	got=$(awk '/^Digest:/ {print $2; exit}' <<<"$out")
	checked=$((checked + 1))
	if [ "$got" = "$want" ]; then
		printf 'ok   %s:%s is %s\n' "$repo" "$tag" "$want"
	else
		printf 'FAIL %s:%s\n  compose.yml: %s\n  registry:    %s\n' "$repo" "$tag" "$want" "${got:-not found}"
		failures=$((failures + 1))
	fi
done < <(sed -n "$pattern" "$compose")
[ "$checked" -gt 0 ] || { echo "FAIL compose.yml names no image by digest"; exit 1; }
[ "$failures" -eq 0 ] || exit 1
