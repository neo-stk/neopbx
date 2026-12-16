#!/bin/bash
# Makes the installed tree under /stage$PREFIX self-contained: copies every
# shared library it needs, except glibc's own, into lib/deps and points each
# binary at its libraries with a RPATH relative to its own place ($ORIGIN).
# The tree then runs on any system with the build system's glibc or newer.
#
# Usage: bundle.sh <recipe dir>
set -euo pipefail

recipe=$1
. "$recipe/versions.env"

root=/stage$PREFIX
deps=$root/lib/deps
mkdir -p "$deps"

# glibc's libraries come from the system. Everything else travels along.
is_glibc() {
	case "$1" in
	linux-vdso.so.* | ld-linux*.so.* | libc.so.* | libm.so.* | libmvec.so.* | \
		libpthread.so.* | libdl.so.* | librt.so.* | libresolv.so.* | \
		libutil.so.* | libanl.so.* | libnss_*.so.* | libBrokenLocale.so.*)
		return 0 ;;
	esac
	return 1
}

# elf_files: the tree's dynamically linked ELF files. A static executable
# (the log filter, a Go program without cgo) needs no library, RPATH or
# strip of its own.
elf_files() {
	find "$root" -type f | while read -r f; do
		if file -b "$f" | grep -q '^ELF' && ! file -b "$f" | grep -q 'statically linked'; then
			echo "$f"
		fi
	done
}

# The tree's own libraries (libasteriskssl, libasteriskpj) are found through
# RPATH, so ldd needs them on its path while the RPATHs are not set yet.
export LD_LIBRARY_PATH=$root/lib:/usr/local/lib

: > /build/needed
: > /build/bundled
for f in $(elf_files); do
	ldd "$f" | awk '/=>/ { print $1, $3 }' >> /build/needed
done
sort -u /build/needed | while read -r name path; do
	if is_glibc "$name" || [ "${path#"$root"/}" != "$path" ]; then
		continue
	fi
	if [ "$path" = "not" ] || [ ! -f "$path" ]; then
		echo "bundle: $name is not found on the build system" >&2
		exit 1
	fi
	cp -L "$path" "$deps/$name"
	chmod 0644 "$deps/$name"
	echo "$name $path" >> /build/bundled
done
unset LD_LIBRARY_PATH

# Debug information stays out of the tarball; symbol tables stay in, so a
# backtrace still names functions.
for f in $(elf_files); do
	strip --strip-debug "$f"
done

for f in $(elf_files); do
	dir=$(dirname "$f")
	case "$dir" in
	"$root/sbin") rp='$ORIGIN/../lib:$ORIGIN/../lib/deps' ;;
	"$root/lib") rp='$ORIGIN:$ORIGIN/deps' ;;
	"$root/lib/deps") rp='$ORIGIN' ;;
	"$root/lib/asterisk/modules") rp='$ORIGIN/../..:$ORIGIN/../../deps' ;;
	*)
		echo "bundle: no RUNPATH rule for $f" >&2
		exit 1 ;;
	esac
	patchelf --set-rpath "$rp" --force-rpath "$f"
done

# Check that fax uses the libtiff we built, without the JBIG dependency.
if ! grep -Eq '^libtiff\.so\.[^ ]+ /usr/local/lib/' /build/bundled; then
	echo "bundle: the rebuilt libtiff is missing" >&2
	exit 1
fi
# grep without -q reads all of readelf's output, so pipefail sees no SIGPIPE.
if ! readelf -V "$deps"/libtiff.so.* | grep 'Name: LIBTIFF_4\.0$' > /dev/null; then
	echo "bundle: libtiff does not define LIBTIFF_4.0, which libspandsp asks for" >&2
	exit 1
fi
if compgen -G "$deps/libjbig.so*" > /dev/null; then
	echo "bundle: libjbig must not be shipped" >&2
	exit 1
fi

# Check: every library of every binary resolves, and only to glibc or to a
# file inside the tree.
bad=0
for f in $(elf_files); do
	while read -r name path; do
		if [ "$path" = "not" ]; then
			echo "bundle: $f needs $name, which is not found" >&2
			bad=1
		elif ! is_glibc "$name" && [ "${path#"$root"/}" = "$path" ]; then
			echo "bundle: $f takes $name from $path, outside the tree" >&2
			bad=1
		fi
	done < <(ldd "$f" | awk '/=>/ { print $1, $3 }')
done
[ "$bad" = 0 ] || exit 1

# The libraries' licences and versions, from the packages they came from.
# libsrtp and libtiff are built here from source.
: > "$root/share/neopbx/libraries.txt"
sort -u /build/bundled | while read -r name path; do
	case "$path" in
	/usr/local/lib/libsrtp2.*)
		printf '%s libsrtp %s source\n' "$name" "$LIBSRTP_VERSION" >> "$root/share/neopbx/libraries.txt"
		mkdir -p "$root/share/licenses/libsrtp"
		cp "/build/libsrtp-$LIBSRTP_VERSION/LICENSE" "$root/share/licenses/libsrtp/LICENSE"
		continue ;;
	/usr/local/lib/libtiff.so.*)
		printf '%s libtiff %s source\n' "$name" "$TIFF_VERSION" >> "$root/share/neopbx/libraries.txt"
		mkdir -p "$root/share/licenses/libtiff"
		cp /build/tiff/COPYRIGHT /build/tiff/debian/copyright "$root/share/licenses/libtiff/"
		continue ;;
	/usr/local/*)
		echo "bundle: no source licence rule for $path" >&2
		exit 1 ;;
	esac
	src=$(dpkg -S "*/$name" 2>/dev/null | head -n1 | cut -d: -f1)
	if [ -z "$src" ]; then
		echo "bundle: no package owns $name" >&2
		exit 1
	fi
	ver=$(dpkg-query -W -f '${Version}' "$src")
	printf '%s %s %s\n' "$name" "$src" "$ver" >> "$root/share/neopbx/libraries.txt"
	pkg=${src%%:*}
	mkdir -p "$root/share/licenses/$pkg"
	cp "/usr/share/doc/$pkg/copyright" "$root/share/licenses/$pkg/copyright"
done

# Debian's copyright files point to the full licence texts in
# /usr/share/common-licenses, which the tarball's target system may not
# have. Ship every text they name.
common=$root/share/licenses/common-licenses
mkdir -p "$common"
grep -rhoE '/usr/share/common-licenses/[A-Za-z0-9.+-]*[A-Za-z0-9+-]' "$root/share/licenses" |
	sed 's|.*/||' | sort -u > /build/common-licenses
while read -r name; do
	if [ ! -f "/usr/share/common-licenses/$name" ]; then
		echo "bundle: a copyright file refers to /usr/share/common-licenses/$name, which does not exist" >&2
		exit 1
	fi
	cp -L "/usr/share/common-licenses/$name" "$common/$name"
done < /build/common-licenses

echo "bundle: $(ls "$deps" | wc -l) libraries in $deps"
