#!/bin/sh
# Fetches the sound packs a lock file names (neopbx-server/prompts/packs.json)
# from the registry and checks each against its SHA-256. The image build runs
# it; an install without Docker can run it the same way. It needs curl, jq and
# sha256sum, and nothing but the anonymous pull every public package allows.
#
#   fetch-sounds.sh <lock file> <folder>
#
# Each pack lands in <folder> as <name>-<version>.tar.gz. A file that is
# there with the right checksum is kept. A lock without packs fetches nothing.
set -eu

lock=${1:?usage: fetch-sounds.sh <lock file> <folder>}
out=${2:?usage: fetch-sounds.sh <lock file> <folder>}
mkdir -p "$out"

registry=$(jq -r '.registry' "$lock")
host=${registry%%/*}
repo=${registry#*/}
count=$(jq '.packs | length' "$lock")
[ "$count" -gt 0 ] || {
	echo "fetch-sounds.sh: $lock names no sound packs" >&2
	exit 0
}

# fetch <file> <curl arguments>: up to three tries, since curl --retry does
# not repeat a connection the registry resets during the download (#2605)
fetch() {
	to=$1
	shift
	try=1
	until curl -fsSL --retry 5 -o "$to" "$@"; do
		[ "$try" -lt 3 ] || return 1
		echo "fetch-sounds.sh: download failed, try $try of 3" >&2
		sleep $((try * 5))
		try=$((try + 1))
	done
}

fetch "$out/token.part" "https://$host/token?scope=repository:$repo:pull&service=$host"
token=$(jq -r '.token' "$out/token.part")
rm -f "$out/token.part"
i=0
while [ "$i" -lt "$count" ]; do
	name=$(jq -r ".packs[$i].name" "$lock")
	version=$(jq -r ".packs[$i].version" "$lock")
	digest=$(jq -r ".packs[$i].digest" "$lock")
	size=$(jq -r ".packs[$i].size_bytes" "$lock")
	file="$out/$name-$version.tar.gz"
	want=${digest#sha256:}
	if [ -f "$file" ] && [ "$(sha256sum < "$file" | cut -d' ' -f1)" = "$want" ]; then
		echo "fetch-sounds.sh: $name $version is there" >&2
	else
		fetch "$file.part" -H "Authorization: Bearer $token" "https://$host/v2/$repo/blobs/$digest"
		got=$(sha256sum < "$file.part" | cut -d' ' -f1)
		bytes=$(wc -c < "$file.part" | tr -d ' ')
		if [ "$got" != "$want" ] || [ "$bytes" != "$size" ]; then
			rm -f "$file.part"
			echo "fetch-sounds.sh: $name $version came with $bytes bytes and SHA-256 $got; the lock pins $size bytes and $want" >&2
			exit 1
		fi
		mv "$file.part" "$file"
		echo "fetch-sounds.sh: fetched $name $version" >&2
	fi
	i=$((i + 1))
done
