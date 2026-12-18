#!/bin/bash
# Checks that a commit on main is a release commit before Version bump
# starts Docker publish for it (.github/workflows/version-bump.yml): its
# subject is exactly "chore: release VERSION" with VERSION as the commit's
# VERSION file names it, that version is a release (X.Y.Z) or a release
# candidate (X.Y.Z-rc.N), CHANGELOG.md has a section for it with text in
# it, and the registry has no image tagged with it yet, so a published
# release's tags are never built again from another commit.
#
# Usage, from the commit's checkout: .github/release-commit.sh SUBJECT
set -euo pipefail

subject=${1:?usage: release-commit.sh SUBJECT}
registry=${REGISTRY:-ghcr.io}
repo=${IMAGE_REPO:-neodeskapp/neopbx}

refuse() {
	echo "Not a release commit to publish: $*" >&2
	exit 1
}

version=$(tr -d '[:space:]' <VERSION)
[ "$subject" = "chore: release $version" ] ||
	refuse "the subject is \"$subject\", not \"chore: release $version\" for the VERSION of this commit"
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]] ||
	refuse "$version is not a release (X.Y.Z) or a release candidate (X.Y.Z-rc.N)"
# The section's text: from its heading to the next rule, without blank lines
notes=$(awk -v head="## [$version] " 'index($0, head) == 1 {on = 1; next} on && /^---$/ {exit} on && NF' CHANGELOG.md)
[ -n "$notes" ] || refuse "CHANGELOG.md has no section for $version with text in it"
token=$(curl -fsS --retry 3 "https://$registry/token?scope=repository:$repo:pull" | jq -r .token)
code=$(curl -sS --retry 3 -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $token" \
	-H "Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json" \
	"https://$registry/v2/$repo/manifests/$version")
[ "$code" = 404 ] || refuse "$registry/$repo:$version answers $code: a published version's tags are not built again"
echo "Release commit for $version"
