#!/bin/bash
#
# Names the server's and Asterisk's images in a release's compose.yml by
# digest as well as by tag (#121): the default ${SERVER_TAG:-0.0.9}
# becomes ${SERVER_TAG:-0.0.9@sha256:...}, and the same for ASTERISK_TAG.
# A tag set in .env replaces the default whole and takes its image by that
# tag alone. The release workflow runs it on the copy it signs, with the
# digests of the tag's own images (install/release-images.sh).
#
#   PIN_SERVER_DIGEST=sha256:... PIN_ASTERISK_DIGEST=sha256:... install/pin-digests.sh dist/compose.yml

set -Eeuo pipefail

file=${1:?usage: PIN_SERVER_DIGEST=sha256:... PIN_ASTERISK_DIGEST=sha256:... pin-digests.sh COMPOSE}
for pair in "SERVER_TAG:${PIN_SERVER_DIGEST:-}" "ASTERISK_TAG:${PIN_ASTERISK_DIGEST:-}"; do
	key=${pair%%:*}
	digest=${pair#*:}
	if ! [[ $digest =~ ^sha256:[0-9a-f]{64}$ ]]; then
		echo "pin-digests: the digest for $key is not sha256:<64 hex digits>: \"$digest\"" >&2
		exit 1
	fi
	if [ "$(grep -c "\${$key:-[^}@]*}" "$file")" != 1 ]; then
		echo "pin-digests: $file does not name \${$key:-<tag>} once without a digest, so it cannot be pinned (pinned already?)" >&2
		exit 1
	fi
	sed -i "s|\(\${$key:-[^}@]*\)}|\1@$digest}|" "$file"
done
