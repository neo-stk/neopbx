#!/bin/bash
# Maps every ELF file of the tree to its sources and licence with the rules
# in manifest.txt. Writes share/neopbx/sources.txt, one line per file:
#
#   <path> <sha256> <source>=<version>[,<source>=<version>...] <licence>
#
# and /build/ubuntu-sources.txt, the Ubuntu source packages the source bundle
# must hold. Stops when a file matches no rule, when a bundled library comes
# from another Ubuntu source package than its rule names, and when a rule
# matches no file. Runs after bundle.sh.
#
# Usage: manifest.sh <recipe dir>
set -euo pipefail

recipe=$1
. "$recipe/versions.env"

root=/stage$PREFIX
out=$root/share/neopbx/sources.txt

mapfile -t rules < <(grep -v -e '^#' -e '^[[:space:]]*$' "$recipe/manifest.txt")
declare -A used=()
declare -A ubuntu=()
bad=0
fail() {
	echo "manifest: $*" >&2
	bad=1
}

is_elf() {
	[ "$(od -An -tx1 -N4 "$1" | tr -d ' ')" = 7f454c46 ]
}

# The Ubuntu source package of a bundled library and its version, with the
# sources its package was built with (Built-Using), as <source>=<version>.
ubuntu_sources() {
	local name=$1 pkg
	pkg=$(dpkg -S "*/$name" 2> /dev/null | head -n1 | cut -d: -f1)
	[ -n "$pkg" ] || return 1
	dpkg-query -W -f '${source:Package}=${source:Version}|${Built-Using}, ${Static-Built-Using}\n' "$pkg" |
		sed -e 's/ (= /=/g' -e 's/)//g' -e 's/|, *$//' -e 's/|, */,/' -e 's/|/,/' -e 's/, */,/g' -e 's/,$//'
}

: > "$out.tmp"
while read -r f; do
	is_elf "$f" || continue
	rel=${f#"$root"/}
	rule=
	for i in "${!rules[@]}"; do
		read -r glob _ <<< "${rules[$i]}"
		# shellcheck disable=SC2053 # the rule is a pattern
		if [[ $rel == $glob ]]; then
			rule=$i
			break
		fi
	done
	if [ -z "$rule" ]; then
		fail "$rel has no entry in manifest.txt"
		continue
	fi
	used[$rule]=1
	read -r _ ids licence <<< "${rules[$rule]}"

	resolved=()
	IFS=, read -ra idlist <<< "$ids"
	for id in "${idlist[@]}"; do
		case $id in
		asterisk) resolved+=("asterisk=$ASTERISK_VERSION") ;;
		pjproject) resolved+=("pjproject=$PJPROJECT_VERSION") ;;
		libsrtp) resolved+=("libsrtp=$LIBSRTP_VERSION") ;;
		asterisk-opus) resolved+=("asterisk-opus=$OPUS_CODEC_COMMIT") ;;
		# The recipe's own code: the log filter, in the bundle's
		# recipe/logfilter, under the recipe's tag as source-bundle.sh names it
		recipe) resolved+=("recipe=${RECIPE_REF:-unknown}") ;;
		ubuntu:tiff) resolved+=("ubuntu:tiff=$TIFF_VERSION") ;;
		ubuntu:*)
			name=$(basename "$rel")
			if ! got=$(ubuntu_sources "$name"); then
				fail "$rel: no Ubuntu package owns $name, but manifest.txt names $id"
				continue
			fi
			if [ "${got%%=*}" != "${id#ubuntu:}" ]; then
				fail "$rel comes from Ubuntu source package ${got%%=*}, manifest.txt names $id"
				continue
			fi
			IFS=, read -ra gotlist <<< "$got"
			for g in "${gotlist[@]}"; do
				resolved+=("ubuntu:$g")
				ubuntu[$g]=1
			done ;;
		*) fail "$rel: unknown source $id in manifest.txt" ;;
		esac
	done
	sum=$(sha256sum "$f" | cut -d' ' -f1)
	printf '%s %s %s %s\n' "$rel" "$sum" "$(IFS=,; echo "${resolved[*]}")" "$licence" >> "$out.tmp"
done < <(find "$root" -type f | LC_ALL=C sort)

for i in "${!rules[@]}"; do
	if [ -z "${used[$i]:-}" ]; then
		fail "manifest.txt: no file matches: ${rules[$i]}"
	fi
done
[ "$bad" = 0 ] || exit 1

mv "$out.tmp" "$out"
for g in "${!ubuntu[@]}"; do
	echo "${g%%=*} ${g#*=}"
done | LC_ALL=C sort > /build/ubuntu-sources.txt
echo "manifest: $(wc -l < "$out") ELF files from $(wc -l < /build/ubuntu-sources.txt) Ubuntu source packages and the upstream sources"
