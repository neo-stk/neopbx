#!/bin/bash
# Builds Asterisk from the sources fetch.sh verified, with exactly the modules
# in modules.txt, and installs it into /stage$PREFIX. Runs in the build
# container after packages.sh and fetch.sh.
#
# Usage: build.sh <recipe dir>
set -euo pipefail

recipe=$1
. "$recipe/versions.env"
export SOURCE_DATE_EPOCH

modules=$(grep -v -e '^#' -e '^[[:space:]]*$' "$recipe/modules.txt")

rm -rf /build /stage /usr/local/lib/libsrtp2* /usr/local/include/srtp2 /usr/local/lib/libtiff.so*
mkdir -p /build /stage
cd /build

# The two libraries built from source get the hardening flags Ubuntu builds
# its own packages with (#101): above all -z now (BIND_NOW) on top of the
# compiler's defaults. No LTO, so the objects stay as before.
hardening() {
	DEB_BUILD_MAINT_OPTIONS="hardening=+all optimize=-lto" dpkg-buildflags --get "$1"
}
lib_flags=(CFLAGS="$(hardening CFLAGS)" CPPFLAGS="$(hardening CPPFLAGS)" LDFLAGS="$(hardening LDFLAGS)")

# libsrtp with OpenSSL as its crypto backend, as a shared library in
# /usr/local. bundle.sh carries it along like the other libraries.
tar -xzf "/src/libsrtp-$LIBSRTP_VERSION.tar.gz"
# set -e does not apply inside a subshell followed by ||, hence the &&.
(
	cd "libsrtp-$LIBSRTP_VERSION" &&
		env "${lib_flags[@]}" ./configure --prefix=/usr/local --enable-openssl > /build/libsrtp.log 2>&1 &&
		make -j"$(nproc)" shared_library >> /build/libsrtp.log 2>&1 &&
		make install >> /build/libsrtp.log 2>&1
) || {
	tail -40 /build/libsrtp.log
	exit 1
}
rm -f /usr/local/lib/libsrtp2.a
# SpanDSP reads and writes G3/G4 TIFFs. Keep Ubuntu's patches and libtiff5
# ABI, including the symbol versions Ubuntu's libspandsp asks for
# (LIBTIFF_4.0), and omit the JBIG codec that pulls libjbig into the bundle.
dpkg-source -x "/src/tiff/tiff_$TIFF_VERSION.dsc" /build/tiff > /build/tiff.log 2>&1
# Only the library: the helper programs in libtiff/ need port/ as well.
(
	cd /build/tiff &&
		env "${lib_flags[@]}" ./configure --prefix=/usr/local --enable-ld-version-script --disable-jbig --disable-cxx \
			--disable-static >> /build/tiff.log 2>&1 &&
		make -j"$(nproc)" -C libtiff libtiff.la >> /build/tiff.log 2>&1 &&
		make -C libtiff install-libLTLIBRARIES >> /build/tiff.log 2>&1
) || {
	tail -40 /build/tiff.log
	exit 1
}
ldconfig

tar -xzf "/src/asterisk-$ASTERISK_VERSION.tar.gz"
cd "asterisk-$ASTERISK_VERSION"

# A patch applies exactly where it was made or the build stops: --fuzz=0
# refuses changed context, and a hunk that still applies at an offset (the
# file moved under it) stops the build too, so a new Asterisk version gets
# its patches looked at again.
apply() {
	local out
	if ! out=$(LC_ALL=C patch --forward --fuzz=0 -p1 < "$recipe/$1" 2>&1); then
		printf '%s\n' "$out" >&2
		echo "build.sh: $1 does not apply to Asterisk $ASTERISK_VERSION" >&2
		exit 1
	fi
	printf '%s\n' "$out"
	if grep -qE 'offset|fuzz' <<<"$out"; then
		echo "build.sh: $1 applies to Asterisk $ASTERISK_VERSION only at an offset or with fuzz; check it again" >&2
		exit 1
	fi
}

# The XML generator must visit the same source files in the same order on
# every build filesystem.
apply sort-xml-docs.patch

# Name the bundled LGPL libraries wherever Asterisk prints its copyright.
apply lgpl-notices.patch

# Keep a scheduled sign-in until the unregister before it has its final
# answer (A2 in the Asterisk notes, #1314). On an upgrade, read the header of
# the patch: a clean apply is not enough.
apply defer-register.patch

# Register a whole block of numbers with one REGISTER (RFC 6140, #211). It
# changes the file defer-register.patch changes, so it comes after it.
apply bulk-registration.patch

# A transfer with Replaces keeps its own reference to the replaced call's
# channel while it reports its progress to the application.
apply refer-replaces-channel.patch

# An endpoint that may not transfer (a line) may not move a call with an
# INVITE with Replaces either (#2940). It changes the file
# refer-replaces-channel.patch changes, so it comes after it.
apply refuse-replaces.patch

# Each endpoint sends only so many texts, and none that is too long, before
# they reach the server (#2715).
apply message-limits.patch

# A subscription ends when its endpoint may not subscribe any more: a phone
# that was taken away sees nobody's state from then on (#2859).
apply end-subscriptions.patch

# A caller the dial plan marked as hidden stays so until the call ends,
# whatever the line sends about them during the call (#2933), and so does a
# person here who hides their number, whatever changes on this side (#2936).
# Any other call on a line keeps the caller ID it went out with (#2950).
apply hidden-caller.patch

# A call goes on while media arrives on any of its streams, so a web call
# with a video line that gets no picture stays up (#3016). A backport: drop it
# with the first Asterisk release that has the commit its header names.
apply rtp-timeout-any-stream.patch

# A line that sends nothing on an answered call is asked whether the call is
# still there, and only a line that does not answer loses it (#2959). It
# changes the check rtp-timeout-any-stream.patch writes, so it comes after it.
apply silent-line.patch

# The file of a recorded bridge keeps its time while a digit is pressed, so a
# recording that is cut ends where it was cut (#2996).
apply recorder-time.patch

# A line that gave no answer to its check is asked again after seconds, not only
# after a minute, so calls leave over it soon after its provider is back (#3224).
apply line-check.patch

# A phone or browser that changes its network during a call is heard again, however
# long it sent nothing: on a call with ICE and DTLS-SRTP the signature of a packet
# says whose it is, not the address it comes from (#3314).
apply signed-source.patch

# Build the bundled pjproject libraries one after the other where its own
# makefiles build one again from another, so make -j never has two sub-makes
# write the same library (#1864).
apply pjproject-order.patch

# Order every pjproject object after the mkdir of its folder, so make -j
# never compiles into a folder that isn't there yet (#1927). It patches
# pjproject, not Asterisk: Asterisk applies the files in this folder when it
# unpacks the bundled pjproject, and the check after make below makes sure
# this one was applied.
cp "$recipe/pjproject-object-dirs.patch" third-party/pjproject/patches/0900-neopbx-object-dirs.patch

# The open-source Opus codec builds as one more module of the codecs folder.
cp /src/opus/codec_opus_open_source.c /src/opus/ex_opus.h codecs/

# NeoPBX's own module: the limit of SIP requests per address and phone (#409).
cp "$recipe/res_pjsip_neopbx_limits.c" res/
# And the host names of the lines, as the server looked them up (#2991).
cp "$recipe/res_neopbx_names.c" res/

# Fixed build information, so two builds of the same recipe report the same
# host, user and date in "core show settings". The user names NeoPBX's level
# of the build and its recipe (versions.env, NEOPBX_LEVEL): the server reads
# it from "core show version" and GET /asterisk/info.
build_date=$(date -u -d "@$SOURCE_DATE_EPOCH" '+%Y-%m-%d %H:%M:%S')
cat > build_tools/make_build_h <<EOF
#!/bin/sh
cat << END
#define BUILD_HOSTNAME "neopbx-build"
#define BUILD_KERNEL "linux"
#define BUILD_MACHINE "\$(uname -m)"
#define BUILD_OS "Linux"
#define BUILD_DATE "$build_date UTC"
#define BUILD_USER "neopbx level $NEOPBX_LEVEL ${RECIPE_REF:-unknown}"
END
EOF

# Only these paths are compiled in. Every one of them can be changed in
# asterisk.conf ([directories]); NeoPBX writes that file.
dirs=(
	ASTETCDIR=/etc/asterisk
	ASTCONFPATH=/etc/asterisk/asterisk.conf
	ASTVARLIBDIR=/var/lib/asterisk
	ASTDBDIR=/var/lib/asterisk
	ASTKEYDIR=/var/lib/asterisk
	ASTSPOOLDIR=/var/spool/asterisk
	ASTLOGDIR=/var/log/asterisk
	ASTVARRUNDIR=/run/asterisk
	ASTCACHEDIR=/var/cache/asterisk
	ASTDATADIR="$PREFIX/share/asterisk"
	ASTMODDIR="$PREFIX/lib/asterisk/modules"
	ASTLIBDIR="$PREFIX/lib"
	ASTSBINDIR="$PREFIX/sbin"
	ASTHEADERDIR="$PREFIX/include/asterisk"
	ASTMANDIR="$PREFIX/share/man"
)

./configure \
	--prefix="$PREFIX" \
	--sysconfdir=/etc \
	--localstatedir=/var \
	--with-pjproject-bundled \
	--with-externals-cache=/src \
	> /build/configure.log 2>&1 || {
	tail -40 /build/configure.log
	exit 1
}

make menuselect.makeopts > /build/menuselect.log 2>&1

# Start from nothing: every module category, the utilities, the sound
# downloads and the tests off. BUILD_NATIVE off, so the code runs on every
# CPU of the architecture and not only on the build host's.
ms=(menuselect/menuselect)
for c in ADDONS APPS BRIDGES CDR CEL CHANNELS CODECS FORMATS FUNCS PBX RES TESTS \
	UTILS AGIS CORE_SOUNDS MOH EXTRA_SOUNDS; do
	ms+=(--disable-category "MENUSELECT_$c")
done
ms+=(--disable BUILD_NATIVE)
for m in $modules; do
	ms+=(--enable "$m")
done
"${ms[@]}" menuselect.makeopts
menuselect/menuselect --check-deps menuselect.makeopts

# menuselect quietly drops a module whose dependencies are missing. Stop
# here instead. The module categories in menuselect.makeopts list the
# modules that will not be built.
excluded=$(grep -E '^MENUSELECT_(ADDONS|APPS|BRIDGES|CDR|CEL|CHANNELS|CODECS|FORMATS|FUNCS|PBX|RES)=' menuselect.makeopts |
	cut -d= -f2- | tr ' ' '\n')
missing=""
for m in $modules; do
	if grep -qx "$m" <<<"$excluded"; then
		missing="$missing $m"
	fi
done
if [ -n "$missing" ]; then
	echo "build: menuselect cannot build:$missing" >&2
	grep -E '^MENUSELECT_DEPSFAILED' menuselect.makeopts | grep -E "=($(echo "$missing" | tr ' ' '|'))\$" >&2 || true
	exit 1
fi

# REALLY_QUIET is empty so the bundled libraries' compiler messages reach
# make.log: Asterisk's third-party makefiles send them to /dev/null otherwise,
# and a failed pjproject library left only make's "Error 2" (#1864).
make -j"$(nproc)" "${dirs[@]}" REALLY_QUIET= > /build/make.log 2>&1 || {
	# A parallel build fails far from its cause, and make's own "Error 2"
	# lines hide the compiler's message (#100): the lines with errors
	# first, then the end of the log.
	echo "build: make failed; lines with errors:" >&2
	grep -n -E 'error|Error' /build/make.log | tail -40 >&2
	first=$(grep -n -m1 -E ': (fatal )?error:|error reading|No such file' /build/make.log | cut -d: -f1)
	if [ -n "$first" ]; then
		echo "build: the first error in make.log, at line $first:" >&2
		sed -n "$((first > 15 ? first - 15 : 1)),$((first + 15))p" /build/make.log >&2
	fi
	echo "build: the last 120 lines of make.log:" >&2
	tail -120 /build/make.log >&2
	exit 1
}
if ! grep -q 'NeoPBX (#1927)' third-party/pjproject/source/build/rules.mak; then
	echo "build: pjproject-object-dirs.patch is not in the bundled pjproject's build/rules.mak" >&2
	exit 1
fi
# The C files our patches change, and our own, compile without a warning: what the
# compiler says about them is printed, and any warning stops the build.
patched=$(sed -n 's|^+++ b/\(.*\.c\)$|\1|p' "$recipe"/*.patch | sort -u)
patched="$patched res/res_pjsip_neopbx_limits.c res/res_neopbx_names.c"
for f in $patched; do
	if grep -F "$f:" /build/make.log | grep -E 'warning|error' >&2; then
		echo "build: the compiler warns about $f, which is ours or a patch changes" >&2
		exit 1
	fi
done
echo "build: no compiler warning in the patched files:" $patched
make "${dirs[@]}" DESTDIR=/stage install > /build/install.log 2>&1 || {
	tail -40 /build/install.log
	exit 1
}

# The tarball holds only the prefix. The empty folders make install created
# for config, data, spool, logs and run belong to whoever runs Asterisk.
root=/stage$PREFIX
rm -rf "$root/include" "$root/share/man"
# Helper scripts NeoPBX does not use: the restart loop (NeoPBX or systemd
# supervise Asterisk) and the support bundle collector.
rm -f "$root/sbin/safe_asterisk" "$root/sbin/autosupport" "$root/sbin/astversion"
# Folders for content NeoPBX keeps elsewhere: sounds, music on hold, AGI
# scripts, phone firmware and provisioning templates.
rm -rf "$root/share/asterisk/agi-bin" "$root/share/asterisk/firmware" \
	"$root/share/asterisk/moh" "$root/share/asterisk/phoneprov" \
	"$root/share/asterisk/sounds"
if ! grep -q '^#define HAVE_SRTP_GCM 1' include/asterisk/autoconfig.h; then
	echo "build: res_srtp was built without AES-GCM" >&2
	exit 1
fi

# Exactly the listed modules, no more and no fewer.
built=$(cd "$root/lib/asterisk/modules" && ls ./*.so | sed -e 's|^\./||' -e 's|\.so$||' | sort)
wanted=$(printf '%s\n' $modules | sort)
if [ "$built" != "$wanted" ]; then
	echo "build: the built modules differ from modules.txt" >&2
	diff <(echo "$wanted") <(echo "$built") >&2 || true
	exit 1
fi

mkdir -p "$root/share/neopbx"
printf '%s\n' $modules > "$root/share/neopbx/modules.txt"

mv "$root/sbin/asterisk" "$root/sbin/asterisk.bin"
install -m 0755 "$recipe/asterisk-launcher.sh" "$root/sbin/asterisk"
install -m 0755 "$recipe/logfilter-build/neopbx-asterisk-log" "$root/sbin/neopbx-asterisk-log"
mkdir -p "$root/share/licenses/neopbx-asterisk-log"
install -m 0644 "$recipe/logfilter-build/go-LICENSE" "$root/share/licenses/neopbx-asterisk-log/Go-LICENSE"
install -m 0644 "$recipe/openssl.cnf" "$root/share/neopbx/openssl.cnf"
mkdir -p "$root/lib/ossl-modules"

# Licences of Asterisk and pjproject. bundle.sh adds the libraries'.
mkdir -p "$root/share/licenses/asterisk" "$root/share/licenses/pjproject"
cp COPYING LICENSE "$root/share/licenses/asterisk/"
cp third-party/pjproject/source/COPYING "$root/share/licenses/pjproject/"
cat > "$root/share/licenses/pjproject/README" <<EOF
libasteriskpj.so.2 contains pjproject $PJPROJECT_VERSION by Teluu Inc., under the
GNU General Public License version 2 or (at your option) any later version
(COPYING here). Teluu publishes the exception below on its licence page,
https://docs.pjsip.org/en/latest/overview/license_pjsip.html#special-exception,
and names OpenSSL in the third-party list it refers to,
https://docs.pjsip.org/en/latest/overview/license_3rd_party.html#openssl.
The pjproject source tarball does not contain the exception.

  As a special exception to GPL, the author of the SOFTWARE gives permission
  to link the SOFTWARE with Open Source Third Party Software in the following
  section, and distribute the linked combinations. GNU General Public License
  must be obeyed in all respects for all of the code used other than those
  Third Party Software.
EOF
mkdir -p "$root/share/licenses/asterisk-opus"
cat > "$root/share/licenses/asterisk-opus/README" <<EOF
codec_opus_open_source.so is built from
https://github.com/traud/asterisk-opus/tree/$OPUS_CODEC_COMMIT
Copyright (C) 2014, Lorenzo Miniero. GPL-2.0, see ../asterisk/COPYING.
EOF

echo "build: asterisk $ASTERISK_VERSION with $(echo "$wanted" | wc -l) modules in $root"
