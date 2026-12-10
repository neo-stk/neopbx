#!/usr/bin/env bash
# Makes the Linux packages of the desktop app from a release bundle
# (flutter build linux --release):
#
#   packaging/linux/package.sh BUNDLE VERSION OUT
#
# Writes into OUT: neopbx-desktop-VERSION-linux-x64.deb, .rpm and .AppImage.
# The deb and rpm install into /opt/neopbx with the menu entry and the icon;
# each writes package-kind next to the program, so an update comes as the
# same kind. The AppImage needs appimagetool and its runtime: APPIMAGETOOL
# and APPIMAGE_RUNTIME name them (both pinned in CI).
set -euo pipefail

bundle=$(realpath "$1")
version=$2
out=$(realpath -m "$3")
here=$(cd "$(dirname "$0")" && pwd)
[ -x "$bundle/neopbx" ] || { echo "package.sh: no program in $bundle" >&2; exit 1; }
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || { echo "package.sh: version X.Y.Z[-pre]" >&2; exit 1; }
# A pre-release sorts before its release: 1.2.0~rc.1 < 1.2.0.
pkgversion=${version/-/\~}
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$out"

stage() { # ROOT KIND
  install -d "$1/opt/neopbx" "$1/usr/share/applications" "$1/usr/share/icons/hicolor/256x256/apps" "$1/usr/bin"
  cp -a "$bundle/." "$1/opt/neopbx/"
  echo "$2" >"$1/opt/neopbx/package-kind"
  install -m 644 "$here/org.neopbx.app.desktop" "$1/usr/share/applications/"
  install -m 644 "$here/org.neopbx.app.png" "$1/usr/share/icons/hicolor/256x256/apps/"
  ln -s /opt/neopbx/neopbx "$1/usr/bin/neopbx"
}

# deb
root=$work/deb
stage "$root" deb
install -d "$root/DEBIAN"
sed -e "s/@VERSION@/$pkgversion/" -e "s/@SIZE@/$(du -sk "$root" | cut -f1)/" "$here/debian-control" >"$root/DEBIAN/control"
install -m 755 "$here/postinst" "$here/postrm" "$root/DEBIAN/"
dpkg-deb --root-owner-group -Zxz --build "$root" "$out/neopbx-desktop-$version-linux-x64.deb" >/dev/null

# rpm
if command -v rpmbuild >/dev/null; then
  root=$work/rpm-stage
  stage "$root" rpm
  rpmbuild -bb --quiet \
    --define "_topdir $work/rpm" --define "stage $root" --define "pkg_version $pkgversion" \
    --define "_build_id_links none" --define "__strip /bin/true" \
    "$here/neopbx-desktop.spec"
  cp "$work"/rpm/RPMS/*/neopbx-desktop-*.rpm "$out/neopbx-desktop-$version-linux-x64.rpm"
else
  echo "package.sh: no rpmbuild, no rpm" >&2
fi

# AppImage
if [ -n "${APPIMAGETOOL:-}" ] && [ -n "${APPIMAGE_RUNTIME:-}" ]; then
  app=$work/NeoPBX.AppDir
  install -d "$app"
  cp -a "$bundle/." "$app/"
  install -m 644 "$here/org.neopbx.app.png" "$app/org.neopbx.app.png"
  sed -e 's|^Exec=.*|Exec=neopbx %u|' "$here/org.neopbx.app.desktop" >"$app/org.neopbx.app.desktop"
  cat >"$app/AppRun" <<'RUN'
#!/bin/sh
exec "$(dirname "$(readlink -f "$0")")/neopbx" "$@"
RUN
  chmod 755 "$app/AppRun"
  ARCH=x86_64 "$APPIMAGETOOL" --appimage-extract-and-run --no-appstream --runtime-file "$APPIMAGE_RUNTIME" "$app" "$out/neopbx-desktop-$version-linux-x64.AppImage" >/dev/null
else
  echo "package.sh: no APPIMAGETOOL and APPIMAGE_RUNTIME, no AppImage" >&2
fi
ls -l "$out"
