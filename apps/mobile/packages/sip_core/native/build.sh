#!/usr/bin/env bash
# Builds the native SIP engine (libre, baresip, Opus, libg722, speexdsp and the
# sipcore facade with its command line tool) for one target.
#
#   native/build.sh <target> <out-dir>
#
# Targets: linux-x64, linux-arm64, macos-arm64, macos-x64, windows-x64,
# windows-arm64 (run on that system); android-arm64-v8a, android-armeabi-v7a,
# android-x86_64 (ANDROID_NDK_HOME set, ANDROID_API the lowest Android,
# default 28); ios-arm64, ios-sim-arm64, ios-sim-x64 (on macOS with Xcode).
# IOS_VERSION and MACOS_VERSION are the lowest versions (16.0, 11.0).
#
# Sources are fetched at the commits in versions.env into SIPCORE_SRC
# (default <out-dir>/src). JOBS limits the parallel compile jobs (default 4).
# TEST_AUDIO_ONLY=1 leaves the system's audio drivers out, for a build that
# runs where there is no sound system (the call tests' container).
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
. "$here/versions.env"

target=${1:?target}
out=${2:?out dir}
mkdir -p "$out"
out=$(cd "$out" && pwd)
src=${SIPCORE_SRC:-$out/src}
jobs=${JOBS:-4}
prefix=$out/prefix
mkdir -p "$src" "$prefix"

say() { echo "build.sh: $*" >&2; }

win=0
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) win=1 ;; esac
# CMake on Windows wants C:/... paths.
p() { if [ $win = 1 ]; then cygpath -m "$1"; else echo "$1"; fi; }

fetch() { # name repo tag commit
	local dir=$src/$1
	if [ -z "${SIPCORE_SRC:-}" ] && [ -d "$dir/.git" ] && [ "$(git -C "$dir" rev-parse HEAD)" != "$4" ]; then
		# versions.env names another commit than the last build here had:
		# nothing built from the old one stays. Clones in a SIPCORE_SRC of
		# the caller's are never deleted.
		rm -rf "$dir" "$out/build" "$prefix"
		mkdir -p "$prefix"
	fi
	if [ ! -d "$dir/.git" ]; then
		say "fetching $1 $3"
		git -c advice.detachedHead=false clone -q --depth 1 -b "$3" "$2" "$dir"
	fi
	local have
	have=$(git -C "$dir" rev-parse HEAD)
	if [ "$have" != "$4" ]; then
		say "$1 is at $have, versions.env wants $4"
		exit 1
	fi
}

fetch re "$RE_REPO" "$RE_TAG" "$RE_COMMIT"
fetch baresip "$BARESIP_REPO" "$BARESIP_TAG" "$BARESIP_COMMIT"
fetch opus "$OPUS_REPO" "$OPUS_TAG" "$OPUS_COMMIT"
fetch libg722 "$G722_REPO" "$G722_TAG" "$G722_COMMIT"
fetch speexdsp "$SPEEXDSP_REPO" "$SPEEXDSP_TAG" "$SPEEXDSP_COMMIT"

# Our changes to the sources, patches/<source>-<what>.patch, each applied
# once.
for patch in "$here"/patches/*.patch; do
	[ -e "$patch" ] || continue
	name=$(basename "$patch")
	dir=$src/${name%%-*}
	if git -C "$dir" apply --reverse --check "$patch" 2> /dev/null; then
		continue
	fi
	say "applying $name"
	git -C "$dir" apply "$patch"
done

cmake_args=(
	-DCMAKE_BUILD_TYPE=Release
	-DCMAKE_INSTALL_PREFIX="$(p "$prefix")"
	-DCMAKE_PREFIX_PATH="$(p "$prefix")"
	-DCMAKE_FIND_ROOT_PATH="$(p "$prefix")"
	-DCMAKE_POSITION_INDEPENDENT_CODE=ON
	-DBUILD_SHARED_LIBS=OFF
)
modules="g711;libg722;opus;srtp;dtls_srtp;ice;stun;turn;mwi;presence;mixminus"
openssl_root=""

android_api=${ANDROID_API:-28}
ios_version=${IOS_VERSION:-16.0}
macos_version=${MACOS_VERSION:-11.0}

case $target in
linux-x64|linux-arm64)
	[ "${TEST_AUDIO_ONLY:-0}" = 1 ] || modules="$modules;alsa;pulse"
	;;
macos-arm64|macos-x64)
	arch=${target#macos-}
	[ "$arch" = x64 ] && arch=x86_64
	cmake_args+=(-DCMAKE_OSX_ARCHITECTURES=$arch
		-DCMAKE_OSX_DEPLOYMENT_TARGET="$macos_version")
	modules="$modules;coreaudio"
	;;
windows-x64)
	cmake_args+=(-A x64)
	modules="$modules;wasapi"
	;;
windows-arm64)
	cmake_args+=(-A ARM64)
	modules="$modules;wasapi"
	;;
android-*)
	abi=${target#android-}
	ndk=${ANDROID_NDK_HOME:?ANDROID_NDK_HOME}
	cmake_args+=(
		-DCMAKE_TOOLCHAIN_FILE="$(p "$ndk/build/cmake/android.toolchain.cmake")"
		-DANDROID_ABI="$abi" -DANDROID_PLATFORM=android-"$android_api"
		-DCMAKE_FIND_ROOT_PATH_MODE_PACKAGE=BOTH
	)
	modules="$modules;aaudio;opensles"
	;;
ios-arm64|ios-sim-arm64|ios-sim-x64)
	sysroot=iphoneos
	arch=arm64
	case $target in ios-sim-*) sysroot=iphonesimulator ;; esac
	[ "$target" = ios-sim-x64 ] && arch=x86_64
	cmake_args+=(
		-DCMAKE_SYSTEM_NAME=iOS -DCMAKE_OSX_SYSROOT=$sysroot
		-DCMAKE_OSX_ARCHITECTURES=$arch
		-DCMAKE_OSX_DEPLOYMENT_TARGET="$ios_version"
		-DCMAKE_FIND_ROOT_PATH_MODE_PACKAGE=BOTH
		-DCMAKE_FIND_ROOT_PATH_MODE_LIBRARY=BOTH
		-DCMAKE_FIND_ROOT_PATH_MODE_INCLUDE=BOTH
		# Plain executables, not app bundles, for simctl spawn.
		-DCMAKE_MACOSX_BUNDLE=OFF
	)
	modules="$modules;audiounit"
	;;
*)
	say "unknown target $target"
	exit 2
	;;
esac

# Apple's SDK and compiler named outright: inside Xcode's build (Flutter's
# build hooks) the compiler on PATH may know no SDK.
case $target in
macos-*|ios-*)
	case $target in
	macos-*) apple_sdk=macosx ;;
	ios-sim-*) apple_sdk=iphonesimulator ;;
	*) apple_sdk=iphoneos ;;
	esac
	apple_sysroot=$(xcrun --sdk "$apple_sdk" --show-sdk-path)
	apple_cc=$(xcrun --sdk "$apple_sdk" -f clang)
	cmake_args+=(-DCMAKE_OSX_SYSROOT="$apple_sysroot" -DCMAKE_C_COMPILER="$apple_cc")
	;;
esac

# OpenSSL for every system but Linux (which has its own): built here,
# static, no programs, so nothing of the build machine's ends up in the app.
case $target in
windows-x64|windows-arm64)
	fetch openssl "$OPENSSL_REPO" "$OPENSSL_TAG" "$OPENSSL_COMMIT"
	if [ ! -f "$prefix/lib/libssl.lib" ]; then
		say "building OpenSSL for $target"
		rm -rf "$out/openssl" && cp -R "$src/openssl" "$out/openssl"
		# OpenSSL's Windows build wants a Windows perl (Strawberry Perl),
		# not Git's, and nmake from Visual Studio's environment.
		perl=${OPENSSL_PERL:-}
		[ -n "$perl" ] || for c in /c/Strawberry/perl/bin/perl.exe "/c/Program Files/Strawberry/perl/bin/perl.exe"; do
			[ -x "$c" ] && perl=$c && break
		done
		[ -n "$perl" ] || { say "OpenSSL needs Strawberry Perl (or OPENSSL_PERL)"; exit 1; }
		vswhere="/c/Program Files (x86)/Microsoft Visual Studio/Installer/vswhere.exe"
		[ -x "$vswhere" ] || vswhere="/c/Program Files/Microsoft Visual Studio/Installer/vswhere.exe"
		case $target in
		windows-x64)
			vs_req=Microsoft.VisualStudio.Component.VC.Tools.x86.x64
			vcvars_arg=x64
			ossl=VC-WIN64A
			;;
		windows-arm64)
			vs_req=Microsoft.VisualStudio.Component.VC.Tools.ARM64
			ossl=VC-WIN64-ARM
			;;
		esac
		vs=$("$vswhere" -latest -products '*' -requires "$vs_req" \
			-property installationPath | tr -d '\r')
		[ -n "$vs" ] || { say "OpenSSL needs Visual Studio's C++ tools ($vs_req)"; exit 1; }
		if [ "$target" = windows-arm64 ]; then
			# Native ARM64 tools on an ARM64 host (Git Bash runs under Prism
			# with PROCESSOR_ARCHITECTURE=AMD64, while uname -s ends in -ARM64),
			# x64-hosted cross tools when building from an x64 host.
			vs_unix=$(cygpath -u "$vs")
			vcvars_arg=amd64_arm64
			case "$(uname -s):${PROCESSOR_ARCHITECTURE:-}:${PROCESSOR_ARCHITEW6432:-}" in
			*-ARM64:*|*:ARM64:*|*:*:ARM64)
				for cl in "$vs_unix"/VC/Tools/MSVC/*/bin/Hostarm64/arm64/cl.exe; do
					[ -x "$cl" ] && vcvars_arg=arm64 && break
				done
				;;
			esac
		fi
		# no-asm: no NASM to install; AES for SRTP and TLS stays fast enough
		# for calls.
		cat > "$out/openssl/sipcore-build.bat" <<BAT
@echo off
call "$(cygpath -w "$vs")\VC\Auxiliary\Build\vcvarsall.bat" $vcvars_arg || exit /b 1
where cl nmake
"$(cygpath -w "$perl")" Configure $ossl no-shared no-asm no-tests no-apps no-docs ^
  --prefix="$(cygpath -w "$prefix")" --openssldir="$(cygpath -w "$prefix")\ssl" --libdir=lib || exit /b 1
nmake /nologo build_libs || exit /b 1
nmake /nologo install_dev || exit /b 1
BAT
		(cd "$out/openssl" && MSYS2_ARG_CONV_EXCL='*' cmd /c sipcore-build.bat) > "$out/build-openssl.log" 2>&1 ||
			{ tail -60 "$out/build-openssl.log"; exit 1; }
	fi
	openssl_root=$prefix
	;;
android-*|ios-*|macos-*)
	fetch openssl "$OPENSSL_REPO" "$OPENSSL_TAG" "$OPENSSL_COMMIT"
	if [ ! -f "$prefix/lib/libssl.a" ]; then
		say "building OpenSSL for $target"
		rm -rf "$out/openssl" && cp -R "$src/openssl" "$out/openssl"
		case $target in
		android-arm64-v8a) ossl=android-arm64 ;;
		android-armeabi-v7a) ossl=android-arm ;;
		android-x86_64) ossl=android-x86_64 ;;
		ios-arm64) ossl=ios64-xcrun; minver=-mios-version-min=$ios_version ;;
		ios-sim-arm64) ossl=iossimulator-arm64-xcrun
			minver=-mios-simulator-version-min=$ios_version ;;
		ios-sim-x64) ossl=iossimulator-xcrun
			minver=-mios-simulator-version-min=$ios_version ;;
		macos-arm64) ossl=darwin64-arm64-cc
			minver=-mmacosx-version-min=$macos_version ;;
		macos-x64) ossl=darwin64-x86_64-cc
			minver=-mmacosx-version-min=$macos_version ;;
		esac
		(
			cd "$out/openssl"
			if [ "${target%%-*}" = android ]; then
				export ANDROID_NDK_ROOT=$ndk
				host=$(ls "$ndk/toolchains/llvm/prebuilt" | head -1)
				export PATH=$ndk/toolchains/llvm/prebuilt/$host/bin:$PATH
				./Configure "$ossl" -D__ANDROID_API__="$android_api" no-shared no-tests \
					no-apps no-docs --prefix="$prefix" --libdir=lib > /dev/null
			elif [ "${target%%-*}" = macos ]; then
				CC=$apple_cc ./Configure "$ossl" -isysroot "$apple_sysroot" "$minver" \
					no-shared no-tests no-apps no-docs --prefix="$prefix" --libdir=lib > /dev/null
			else
				./Configure "$ossl" "$minver" no-shared no-tests no-apps no-docs \
					--prefix="$prefix" --libdir=lib > /dev/null
			fi
			make -s -j"$jobs" build_libs > /dev/null
			make -s install_dev > /dev/null
		)
	fi
	openssl_root=$prefix
	;;
esac
if [ -n "$openssl_root" ]; then
	cmake_args+=(-DOPENSSL_ROOT_DIR="$(p "$openssl_root")" -DOPENSSL_USE_STATIC_LIBS=TRUE)
fi

build() { # name source-dir extra-args...
	local name=$1 dir=$2
	shift 2
	say "building $name"
	cmake -S "$(p "$dir")" -B "$(p "$out/build/$name")" "${cmake_args[@]}" "$@" > "$out/build-$name.log" 2>&1 ||
		{ tail -40 "$out/build-$name.log"; exit 1; }
	if [ "$name" = baresip ]; then
		# Only the library: baresip's own tests and program are not needed
		# (and its tests do not build against Android's headers).
		cmake --build "$(p "$out/build/$name")" --config Release --parallel "$jobs" --target baresip \
			>> "$out/build-$name.log" 2>&1 || { tail -60 "$out/build-$name.log"; exit 1; }
		mkdir -p "$prefix/lib" "$prefix/include"
		cp "$dir/include/baresip.h" "$prefix/include/"
		find "$out/build/$name" -maxdepth 3 \( -name 'libbaresip.a' -o -name 'baresip.lib' \
			-o -name 'libbaresip.lib' \) -exec cp {} "$prefix/lib/" \;
		ls "$prefix/lib" | grep -q baresip || {
			say "no libbaresip after the build; libraries in the build:"
			find "$out/build/$name" \( -name '*.lib' -o -name '*.a' \) >&2
			tail -30 "$out/build-$name.log"
			exit 1
		}
		return
	fi
	cmake --build "$(p "$out/build/$name")" --config Release --parallel "$jobs" >> "$out/build-$name.log" 2>&1 ||
		{ tail -60 "$out/build-$name.log"; exit 1; }
	cmake --install "$(p "$out/build/$name")" --config Release >> "$out/build-$name.log" 2>&1 ||
		{ tail -20 "$out/build-$name.log"; exit 1; }
}

opus_args=(-DOPUS_BUILD_PROGRAMS=OFF -DOPUS_BUILD_TESTING=OFF -DOPUS_INSTALL_CMAKE_CONFIG_MODULE=ON)
if [ "$target" = windows-arm64 ]; then
	# Opus 1.6.1 enables runtime ARM detection on Windows ARM64, where
	# celt/arm/armcpu.c probes with 32-bit ARM __emit opcodes and
	# arm_dnn_map.c references disabled DNN symbols. Plain C is fast enough
	# for voice calls.
	opus_args+=(-DOPUS_DISABLE_INTRINSICS=ON)
fi
build opus "$src/opus" "${opus_args[@]}"
build libg722 "$here/libg722" -DG722_SRC="$(p "$src/libg722")"
build speexdsp "$here/speexdsp" -DSPEEXDSP_SRC="$(p "$src/speexdsp")"
build re "$src/re" -DLIBRE_BUILD_SHARED=OFF -DLIBRE_BUILD_STATIC=ON -DUSE_OPENSSL=ON -DUSE_ZLIB=OFF
# baresip finds re next to itself or through the prefix; its modules go
# into libbaresip itself (STATIC).
build baresip "$src/baresip" -DSTATIC=ON -DMODULES="$modules" \
	-DRE_INCLUDE_DIR="$(p "$prefix/include/re")" \
	-Dre_DIR="$(p "$prefix/lib/cmake/re")" \
	-DLIBG722_INCLUDE_DIR="$(p "$prefix/include")" \
	-DOPUS_INCLUDE_DIR="$(p "$prefix/include")"
grep -o 'MODULES_DETECTED=.*' "$out/build-baresip.log" | tail -1 >&2
for m in g711 libg722 opus srtp dtls_srtp ice; do
	grep 'MODULES_DETECTED=' "$out/build-baresip.log" | tail -1 | grep -qw "$m" ||
		{ say "baresip was built without the $m module"; exit 1; }
done

build sipcore "$here" -DSIPCORE_TARGET="$target" -DSIPCORE_MODULES="$modules" \
	-Dre_DIR="$(p "$prefix/lib/cmake/re")"

# Verify Windows PE binaries carry the target's machine type (0x8664 x64,
# 0xaa64 arm64) so a wrong-arch binary cannot slip through.
check_pe_machine() { # file want-hex
	local file=$1 want=$2 off sig mach
	off=$(od -An -tu4 -j 60 -N 4 "$file" | tr -d ' \r\n')
	sig=$(od -An -tx1 -j "$off" -N 4 "$file" | tr -d ' \r\n')
	mach=$(od -An -tx2 -j "$((off + 4))" -N 2 "$file" | tr -d ' \r\n')
	if [ "$sig" != "50450000" ] || [ "$mach" != "$want" ]; then
		say "$file: PE machine 0x$mach (sig $sig), want 0x$want"
		exit 1
	fi
}
case $target in
windows-x64) want_pe=8664 ;;
windows-arm64) want_pe=aa64 ;;
*) want_pe="" ;;
esac
if [ -n "$want_pe" ]; then
	for bin in "$prefix/bin/sipcore.dll" "$prefix/bin/sipcore-cli.exe" "$prefix/bin/sipcore-patches-test.exe"; do
		check_pe_machine "$bin" "$want_pe"
	done
fi

say "done: $out/prefix"
