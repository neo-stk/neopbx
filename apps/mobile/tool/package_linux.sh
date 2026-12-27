#!/usr/bin/env bash
# Packages the Linux build of the desktop app as a deb, an rpm and an
# AppImage in build/packages/ (docs/mobile.md, "Packages"). Usage, from
# apps/mobile, after `flutter build linux --release --build-name=<version>
# --dart-define=NEOPBX_VERSION=<version>`:
#
#   tool/package_linux.sh <version> [deb|rpm|appimage ...]
#
# Without kinds it makes all three. Each package holds the bundle in
# /opt/neopbx (the AppImage: in itself), a package-kind file next to the
# program that the updater reads, the menu entry and the icons. dpkg-deb,
# rpmbuild and appimagetool (APPIMAGETOOL, or on PATH; its runtime from
# APPIMAGE_RUNTIME) make them.
set -euo pipefail

version="${1:?version, such as 0.0.284}"
shift
kinds=("$@")
[ ${#kinds[@]} -gt 0 ] || kinds=(deb rpm appimage)
# X.Y.Z, or X.Y.Z-rc.N for a release candidate: the files carry it, each package format its own
# form of it (base: X.Y.Z)
if ! [[ "$version" =~ ^([0-9]+\.[0-9]+\.[0-9]+)(-rc\.([0-9]+))?$ ]]; then
  echo "package_linux.sh: the version is X.Y.Z or X.Y.Z-rc.N, not $version" >&2
  exit 2
fi
# deb and rpm sort X.Y.Z~rc.N before X.Y.Z: the release replaces its candidate
pkgversion="${BASH_REMATCH[1]}${BASH_REMATCH[3]:+~rc.${BASH_REMATCH[3]}}"

cd "$(dirname "$0")/.."
case "$(uname -m)" in
  x86_64) flutter_arch=x64 deb_arch=amd64 rpm_arch=x86_64 ;;
  aarch64 | arm64) flutter_arch=arm64 deb_arch=arm64 rpm_arch=aarch64 ;;
  *) echo "package_linux.sh: no package for $(uname -m)" >&2; exit 2 ;;
esac
bundle="build/linux/$flutter_arch/release/bundle"
if [ ! -x "$bundle/neopbx" ]; then
  echo "package_linux.sh: no release build in $bundle" >&2
  exit 1
fi
out="$PWD/build/packages"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$out"
# The fax printer program of this commit next to the app (docs/desktop-fax.md)
bash tool/fax_printer.sh "$bundle" linux

name=neopbx-desktop
summary="NeoPBX phone for the desktop"
icons=macos/Runner/Assets.xcassets/AppIcon.appiconset

# The tree a package installs, below $1: the bundle in /opt/neopbx with the
# kind next to the program, /usr/bin/neopbx, the menu entry, the icons.
tree() {
  local root="$1" kind="$2"
  mkdir -p "$root/opt/neopbx" "$root/usr/bin" "$root/usr/share/applications"
  cp -a "$bundle/." "$root/opt/neopbx/"
  printf '%s\n' "$kind" >"$root/opt/neopbx/package-kind"
  ln -s /opt/neopbx/neopbx "$root/usr/bin/neopbx"
  entry >"$root/usr/share/applications/neopbx.desktop"
  for size in 16 32 64 128 256 512; do
    mkdir -p "$root/usr/share/icons/hicolor/${size}x${size}/apps"
    cp "$icons/app_icon_$size.png" "$root/usr/share/icons/hicolor/${size}x${size}/apps/org.neopbx.app.png"
  done
  # The administrator's password before an update from the app (install-update of neopbx-fax-printer)
  mkdir -p "$root/usr/share/polkit-1/actions"
  cp linux/org.neopbx.app.policy "$root/usr/share/polkit-1/actions/"
  # Only root changes what is installed, whatever the build's umask.
  chmod -R u+rwX,go+rX,go-w "$root"
}

# What the app needs to start on a bare system. The app and its libraries are
# linked against part of it; libepoxy opens libGLESv2, libEGL and libGL by name
# for Flutter, so nothing but these lists names them. Without libGL the app
# starts with a black window. The C library's version
# is the one this build asks for: an older system refuses the package instead
# of installing an app that cannot start.
glibc_needed() {
  find "$bundle" -type f \( -name '*.so' -o -name neopbx \) -exec objdump -T {} + 2>/dev/null |
    grep -oE 'GLIBC_[0-9.]+' | sort -uV | tail -n 1 | cut -d_ -f2
}

# The menu entry. The app writes its own, hidden one for phone links
# (DesktopIntegration.registerLinks); this one is the menu's.
entry() {
  cat <<'EOF'
[Desktop Entry]
Type=Application
Name=NeoPBX
Comment=NeoPBX phone for the desktop
Exec=neopbx %U
Icon=org.neopbx.app
Terminal=false
Categories=Network;Telephony;
StartupWMClass=org.neopbx.app
EOF
}

after_remove() {
  cat <<'EOF'
case "$1" in
  remove | 0) ;;
  *) exit 0 ;;
esac
# What the update from the app keeps
rm -rf /var/lib/neopbx-desktop
if command -v lpstat >/dev/null 2>&1 && command -v lpadmin >/dev/null 2>&1; then
  LC_ALL=C lpstat -v 2>/dev/null |
    sed -nE 's|^device for (NeoPBX_Fax(_[A-Za-z0-9_]+)?): ipp://127\.0\.0\.1:[0-9]+/ipp/print$|\1|p' |
    while read -r queue; do
      if ! LC_ALL=C lpstat -l -p "$queue" 2>/dev/null | awk -v queue="$queue" '
        /^\tDescription: / { description = substr($0, 15) }
        /^\tUsers allowed:$/ { allowed = 1; next }
        allowed && /^\t\t/ { user = substr($0, 3); users++; next }
        { allowed = 0 }
        END {
          if (users != 1 || user == "" || user == "(none)" || user == "(all)") exit 1
          if (description != "NeoPBX Fax" && description != "NeoPBX Fax (" user ")") exit 1
          gsub(/[^a-zA-Z0-9_]/, "_", user)
          if (queue != "NeoPBX_Fax" && queue !~ ("^NeoPBX_Fax_" substr(user, 1, 100) "(_[0-9]+)?$")) exit 1
        }'; then
        echo "Left $queue in Printers: could not confirm it belongs to NeoPBX." >&2
        continue
      fi
      lpadmin -x "$queue" || echo "Could not remove $queue. Remove it in Printers." >&2
  done
fi
exit 0
EOF
}

make_deb() {
  local root="$work/deb"
  tree "$root" deb
  mkdir -p "$root/DEBIAN"
  local size
  local glibc
  glibc="$(glibc_needed)"
  size="$(du -sk "$root/opt" | cut -f1)"
  cat >"$root/DEBIAN/control" <<EOF
Package: $name
Version: $pkgversion
Architecture: $deb_arch
Maintainer: NeoPBX <support@neode.sk>
Installed-Size: $size
Depends: libc6 (>= $glibc), libgtk-3-0 | libgtk-3-0t64, libsecret-1-0, libpulse0, libgbm1, libdrm2, libgles2, libegl1, libgl1
Recommends: xdg-utils, pulseaudio-utils | pipewire-bin | alsa-utils
Section: net
Priority: optional
Homepage: https://neopbx.org
Description: $summary
 Calls, chat, voicemail and fax of a NeoPBX phone system.
EOF
  { echo '#!/bin/sh'; after_remove; } >"$root/DEBIAN/postrm"
  chmod 755 "$root/DEBIAN/postrm"
  dpkg-deb --root-owner-group --build "$root" "$out/$name-$version-linux-$deb_arch.deb" >/dev/null
}

make_rpm() {
  local top="$work/rpm"
  mkdir -p "$top"/{BUILD,RPMS,SOURCES,SPECS,SRPMS,BUILDROOT}
  local root="$top/root" glibc
  glibc="$(glibc_needed)"
  tree "$root" rpm
  cat >"$top/SPECS/$name.spec" <<EOF
Name: $name
Version: $pkgversion
Release: 1
Summary: $summary
License: AGPL-3.0-or-later
URL: https://neopbx.org
Requires: libc.so.6(GLIBC_$glibc)(64bit)
Requires: libgtk-3.so.0()(64bit), libsecret-1.so.0()(64bit), libpulse.so.0()(64bit), libpulse-simple.so.0()(64bit)
Requires: libgbm.so.1()(64bit), libdrm.so.2()(64bit), libGLESv2.so.2()(64bit), libEGL.so.1()(64bit), libGL.so.1()(64bit)
Recommends: xdg-utils, pulseaudio-utils
AutoReqProv: no
%description
Calls, chat, voicemail and fax of a NeoPBX phone system.
%install
mkdir -p %{buildroot}
cp -a $root/. %{buildroot}/
%postun
$(after_remove)
%files
/opt/neopbx
/usr/bin/neopbx
/usr/share/applications/neopbx.desktop
/usr/share/icons/hicolor/*/apps/org.neopbx.app.png
/usr/share/polkit-1/actions/org.neopbx.app.policy
EOF
  rpmbuild --quiet --define "_topdir $top" --define "_build_id_links none" --target "$rpm_arch" \
    -bb "$top/SPECS/$name.spec"
  cp "$top/RPMS/$rpm_arch/$name-$pkgversion-1.$rpm_arch.rpm" "$out/$name-$version-linux-$rpm_arch.rpm"
}

make_appimage() {
  local dir="$work/NeoPBX.AppDir"
  mkdir -p "$dir/usr"
  cp -a "$bundle/." "$dir/usr/"
  # The kind the updater reads; it takes APPIMAGE as this file only while the program runs from its image.
  printf '%s\n' appimage >"$dir/usr/package-kind"
  entry >"$dir/org.neopbx.app.desktop"
  cp "$icons/app_icon_256.png" "$dir/org.neopbx.app.png"
  cat >"$dir/AppRun" <<'EOF'
#!/bin/sh
here="$(dirname "$(readlink -f "$0")")"
exec "$here/usr/neopbx" "$@"
EOF
  chmod 755 "$dir/AppRun"
  chmod -R u+rwX,go+rX,go-w "$dir"
  local tool="${APPIMAGETOOL:-appimagetool}"
  # The runtime from a file (APPIMAGE_RUNTIME): appimagetool would fetch
  # whatever is newest otherwise.
  ARCH="$rpm_arch" "$tool" --no-appstream ${APPIMAGE_RUNTIME:+--runtime-file "$APPIMAGE_RUNTIME"} \
    "$dir" "$out/$name-$version-linux-$rpm_arch.AppImage" >/dev/null
}

for kind in "${kinds[@]}"; do
  case "$kind" in
    deb) make_deb ;;
    rpm) make_rpm ;;
    appimage) make_appimage ;;
    *) echo "package_linux.sh: no package kind $kind" >&2; exit 2 ;;
  esac
done
ls -l "$out"
