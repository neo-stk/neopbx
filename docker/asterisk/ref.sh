#!/bin/bash
# Prints the image tag that belongs to the Asterisk recipe in this checkout:
# "<asterisk version>-<first 12 hex digits of the recipe hash>", for example
# 24.0.0-3f2a9c1d0b7e. The workflow pushes the image under this tag, so a job
# can pull exactly the image its checkout describes.
#
# The recipe is every file under docker/asterisk except test/ and the notes
# (*.md): what goes into the build. The hash covers each file's path and
# content, as the working tree has them, so local edits change the tag too.
# .dockerignore keeps the same files out of the build context, so the build
# and the source bundle see exactly these files.
#
# Usage: ref.sh                  prints the tag
#        ref.sh --image          prints the full image name with the tag
#        ref.sh --dir <dir> ...  hashes every file in <dir> instead of the
#                                git checkout (no git needed); the source
#                                bundle's recipe/ folder gives the same tag
set -euo pipefail

# The registry package the workflow publishes the image and its source to.
repo_image=ghcr.io/neo-stk/neopbx-asterisk

dir=
if [ "${1:-}" = "--dir" ]; then
	dir=$(cd "$2" && pwd)
	shift 2
fi

if [ -n "$dir" ]; then
	files() {
		find . -type f | sed 's|^\./||'
	}
else
	dir=$(cd "$(dirname "$0")" && pwd)
	files() {
		git ls-files -co --exclude-standard -- .
	}
fi
. "$dir/versions.env"

hash=$(
	cd "$dir"
	files |
		grep -v -e '^test/' -e '\.md$' |
		LC_ALL=C sort |
		while read -r f; do
			[ -f "$f" ] || continue
			printf '%s\0' "$f"
			sha256sum < "$f" | cut -d' ' -f1
		done | sha256sum | cut -c1-12
)
tag=$ASTERISK_VERSION-$hash

if [ "${1:-}" = "--image" ]; then
	echo "$repo_image:$tag"
else
	echo "$tag"
fi
