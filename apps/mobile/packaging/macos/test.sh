#!/usr/bin/env bash
# Installs, starts, updates and removes the desktop app from its disk image,
# as a person does on a Mac (CI: desktop packages (macos)):
#
#   packaging/macos/test.sh OLD.dmg NEW.dmg NEW_VERSION
#
# Install is dragging NeoPBX to Applications; remove is moving it to the
# bin. Starting means: the app runs, and a second start with a tel: link
# goes to it instead of a second NeoPBX.
set -euo pipefail

old=$1 new=$2 want=$3
app=/Applications/NeoPBX.app
say() { echo "package test (dmg): $*"; }
fail() {
  echo "package test (dmg): FAIL: $*" >&2
  exit 1
}

install() {
  mnt=$(mktemp -d)
  hdiutil attach -quiet -nobrowse -mountpoint "$mnt" "$1"
  rm -rf "$app"
  cp -R "$mnt/NeoPBX.app" /Applications/
  hdiutil detach -quiet "$mnt"
  # A copy from a download carries the quarantine; this one came from CI.
  xattr -dr com.apple.quarantine "$app" 2>/dev/null || true
}
version_of() { /usr/libexec/PlistBuddy -c 'Print CFBundleShortVersionString' "$app/Contents/Info.plist"; }

start() {
  open -a "$app"
  for _ in $(seq 1 60); do pgrep -f "$app/Contents/MacOS/NeoPBX" >/dev/null && break; sleep 1; done
  pgrep -f "$app/Contents/MacOS/NeoPBX" >/dev/null || fail "the app did not start"
  sleep 3
  pgrep -f "$app/Contents/MacOS/NeoPBX" >/dev/null || fail "the app ended at the start"
  say "the app runs"
  open -a "$app" 'tel:+493023125417'
  sleep 3
  [ "$(pgrep -f "$app/Contents/MacOS/NeoPBX" | wc -l | tr -d ' ')" = 1 ] || fail "a second NeoPBX runs"
  say "a second start went to the running app"
  pkill -f "$app/Contents/MacOS/NeoPBX"
  sleep 2
}

install "$old"
[ "$(cat "$app/Contents/Resources/package-kind")" = dmg ] || fail "package-kind is not dmg"
codesign --verify --deep "$app" || fail "the signature does not check"
say "installed $(version_of)"
start

install "$new"
[ "$(version_of)" = "$want" ] || fail "the update left $(version_of), not $want"
say "updated to $want"
start

rm -rf "$app"
[ ! -e "$app" ] || fail "$app is left"
say "removed"
say "passed"
