#!/bin/bash
#
# Names the server's and Asterisk's images in a release's compose.yml by
# digest as well as by tag (#121): ${SERVER_DIGEST-} becomes
# ${SERVER_DIGEST-@sha256:...}, and the same for ASTERISK_DIGEST. The
# release workflow runs it on the copy it signs, with the digests the
# registry has for the file's tags.
#
#   PIN_SERVER_DIGEST=sha256:... PIN_ASTERISK_DIGEST=sha256:... install/pin-digests.sh dist/compose.yml

set -Eeuo pipefail

file=${1:?usage: PIN_SERVER_DIGEST=sha256:... PIN_ASTERISK_DIGEST=sha256:... pin-digests.sh COMPOSE}
for pair in "SERVER_DIGEST:${PIN_SERVER_DIGEST:-}" "ASTERISK_DIGEST:${PIN_ASTERISK_DIGEST:-}"; do
	key=${pair%%:*}
	digest=${pair#*:}
	if ! [[ $digest =~ ^sha256:[0-9a-f]{64}$ ]]; then
		echo "pin-digests: the digest for $key is not sha256:<64 hex digits>: \"$digest\"" >&2
		exit 1
	fi
	if [ "$(grep -c "\${$key-}" "$file")" != 1 ]; then
		echo "pin-digests: $file does not name \${$key-} once, so it cannot be pinned (pinned already?)" >&2
		exit 1
	fi
	sed -i "s|\${$key-}|\${$key-@$digest}|" "$file"
done
