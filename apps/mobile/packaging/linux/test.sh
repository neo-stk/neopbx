#!/usr/bin/env bash
# Installs, starts, updates and removes a Linux package of the desktop app,
# as a person does (CI: desktop packages (linux)):
#
#   packaging/linux/test.sh deb|rpm OLD NEW NEW_VERSION
#   packaging/linux/test.sh appimage APPIMAGE VERSION
#
# Starting means: the window comes up on a virtual screen, and a second
# start hands its tel: link to the running app and ends. It runs as root in
# a container or with sudo on a runner; Xvfb and dbus-launch must be there.
set -euo pipefail

kind=$1
shift
sudo=""
[ "$(id -u)" = 0 ] || sudo=sudo
say() { echo "package test ($kind): $*"; }
fail() {
  echo "package test ($kind): FAIL: $*" >&2
  [ -f "${log:-/nonexistent}" ] && tail -30 "$log" >&2
  exit 1
}

session() {
  export XDG_RUNTIME_DIR XDG_CONFIG_HOME XDG_DATA_HOME XDG_STATE_HOME
  XDG_RUNTIME_DIR=$(mktemp -d) XDG_CONFIG_HOME=$(mktemp -d) XDG_DATA_HOME=$(mktemp -d) XDG_STATE_HOME=$(mktemp -d)
  chmod 700 "$XDG_RUNTIME_DIR"
  if [ -z "${DISPLAY:-}" ]; then
    Xvfb :97 -screen 0 1280x900x24 >/dev/null 2>&1 &
    export DISPLAY=:97
    sleep 1
  fi
  eval "$(dbus-launch --sh-syntax)"
}

# start PROGRAM: the window shows, a second start hands over its link.
start() {
  log=$(mktemp)
  "$@" >"$log" 2>&1 &
  app=$!
  for _ in $(seq 1 60); do
    if xwininfo -name NeoPBX >/dev/null 2>&1; then break; fi
    kill -0 "$app" 2>/dev/null || fail "the app ended at the start"
    sleep 1
  done
  xwininfo -name NeoPBX >/dev/null 2>&1 || fail "no window"
  say "the window is up"
  timeout 30 "$@" 'tel:+493023125417' || fail "the second start did not hand over"
  kill -0 "$app" 2>/dev/null || fail "the first start ended"
  say "a second start handed its tel: link over and ended"
  kill "$app"
  wait "$app" 2>/dev/null || true
}

version_of() { sed -n 's/.*"version":"\([^"]*\)".*/\1/p' "$1/data/flutter_assets/version.json"; }

session
case "$kind" in
deb | rpm)
  old=$(realpath "$1") new=$(realpath "$2") want=$3
  install() {
    if [ "$kind" = deb ]; then
      $sudo env DEBIAN_FRONTEND=noninteractive apt-get install -y -qq "$1" >/dev/null
    else
      $sudo dnf install -y -q "$1" >/dev/null
    fi
  }
  install "$old"
  [ -x /opt/neopbx/neopbx ] || fail "no /opt/neopbx/neopbx"
  [ "$(cat /opt/neopbx/package-kind)" = "$kind" ] || fail "package-kind is not $kind"
  [ -f /usr/share/applications/org.neopbx.app.desktop ] || fail "no menu entry"
  [ -f /usr/share/icons/hicolor/256x256/apps/org.neopbx.app.png ] || fail "no icon"
  say "installed $(version_of /opt/neopbx)"
  start neopbx

  install "$new"
  [ "$(version_of /opt/neopbx)" = "$want" ] || fail "the update left $(version_of /opt/neopbx), not $want"
  say "updated to $want"
  start neopbx

  if [ "$kind" = deb ]; then
    $sudo env DEBIAN_FRONTEND=noninteractive apt-get remove -y -qq neopbx-desktop >/dev/null
  else
    $sudo dnf remove -y -q neopbx-desktop >/dev/null
  fi
  for f in /opt/neopbx /usr/bin/neopbx /usr/share/applications/org.neopbx.app.desktop; do
    [ ! -e "$f" ] || fail "$f is left after the removal"
  done
  say "removed, nothing left"
  ;;
appimage)
  want=$2
  image=$(mktemp -d)/NeoPBX.AppImage
  cp "$1" "$image"
  chmod 755 "$image"
  # Runners and containers have no FUSE: the AppImage unpacks itself.
  export APPIMAGE_EXTRACT_AND_RUN=1
  start "$image"
  say "version $want started"
  ;;
*)
  echo "usage: test.sh deb|rpm OLD NEW NEW_VERSION | appimage APPIMAGE VERSION" >&2
  exit 2
  ;;
esac
say "passed"
