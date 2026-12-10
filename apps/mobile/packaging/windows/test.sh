#!/usr/bin/env bash
# Installs, starts, updates and removes the Windows packages of the desktop
# app as a person and an administrator do (CI: desktop packages (windows)):
#
#   packaging/windows/test.sh exe OLD.exe NEW.exe NEW_VERSION
#   packaging/windows/test.sh msi OLD.msi NEW.msi NEW_VERSION
#
# Starting means: the window comes up, and a second start hands its tel:
# link to the running app and ends. The MSI is installed with SERVER= and
# the test checks the machine policy the app reads.
set -euo pipefail

kind=$1 old=$(cygpath -w "$(realpath "$2")") new=$(cygpath -w "$(realpath "$3")") want=$4
say() { echo "package test ($kind): $*"; }
fail() {
  echo "package test ($kind): FAIL: $*" >&2
  exit 1
}
ps() { powershell -NoProfile -NonInteractive -Command "$1"; }
# msiexec's log, at a Windows path: it refuses to run with one it cannot open.
msilog="$(cygpath -w "$(mktemp -d)")\\neopbx-msi.log"
# Starts a program with arguments and waits at most SECONDS for it to end;
# one still running is ended and counts as a failure (exit 9).
run_for() {
  ps "\$p = Start-Process -PassThru -FilePath '$1' -ArgumentList $2; if (-not \$p.WaitForExit($3 * 1000)) { \$p.Kill(); exit 9 }; exit \$p.ExitCode"
}

if [ "$kind" = exe ]; then
  dir="$LOCALAPPDATA\\Programs\\NeoPBX"
else
  dir="$PROGRAMFILES\\NeoPBX"
fi
exe="$dir\\neopbx.exe"
version_of() { sed -n 's/.*"version":"\([^"]*\)".*/\1/p' "$(cygpath -u "$dir")/data/flutter_assets/version.json"; }

install() {
  if [ "$kind" = exe ]; then
    run_for "$1" "'/S'" 300 || fail "the installer did not end within 5 minutes"
  else
    run_for msiexec "'/i','$1','/qn','SERVER=https://pbx.example.com','/l*v','$msilog'" 300 ||
      { tail -40 "$(cygpath -u "$msilog")" >&2; fail "msiexec"; }
  fi
}

# The window shows; a second start hands over its link and ends.
start() {
  ps "Start-Process -FilePath '$exe'"
  for _ in $(seq 1 60); do
    title=$(ps "(Get-Process neopbx -ErrorAction SilentlyContinue | Where-Object MainWindowTitle -eq 'NeoPBX' | Measure-Object).Count")
    [ "${title//[$'\r\n ']/}" = 1 ] && break
    sleep 1
  done
  [ "${title//[$'\r\n ']/}" = 1 ] || fail "no window"
  say "the window is up"
  run_for "$exe" "'tel:+493023125417'" 60 ||
    fail "the second start did not hand over its link and end within a minute"
  count=$(ps "(Get-Process neopbx -ErrorAction SilentlyContinue | Measure-Object).Count")
  [ "${count//[$'\r\n ']/}" = 1 ] || fail "$count programs run, not one"
  say "a second start handed its tel: link over and ended"
  ps "Stop-Process -Name neopbx -Force"
  sleep 2
}

install "$old"
[ -f "$(cygpath -u "$exe")" ] || fail "no $exe"
[ "$(cat "$(cygpath -u "$dir")/package-kind")" = "$kind" ] || fail "package-kind is not $kind"
for dll in msvcp140.dll vcruntime140.dll vcruntime140_1.dll; do
  [ -f "$(cygpath -u "$dir")/$dll" ] || fail "no $dll: the Visual C++ runtime does not come with the app"
done
if [ "$kind" = exe ]; then
  [ -f "$(cygpath -u "$APPDATA")/Microsoft/Windows/Start Menu/Programs/NeoPBX.lnk" ] || fail "no Start menu entry"
  ps "Get-ItemProperty 'HKCU:\\Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\NeoPBX' | Out-Null" ||
    fail "not in Installed apps"
else
  [ -f "$(cygpath -u "$PROGRAMDATA")/Microsoft/Windows/Start Menu/Programs/NeoPBX.lnk" ] || fail "no Start menu entry"
  server=$(ps "(Get-ItemProperty 'HKLM:\\SOFTWARE\\Policies\\NeoPBX').Server")
  [ "${server//[$'\r\n']/}" = https://pbx.example.com ] || fail "no server policy: $server"
fi
say "installed $(version_of)"
start

install "$new"
[ "$(version_of)" = "$want" ] || fail "the update left $(version_of), not $want"
say "updated to $want"
start

if [ "$kind" = exe ]; then
  run_for "$dir\\Uninstall NeoPBX.exe" "'/S'" 300 || fail "the uninstaller did not end within 5 minutes"
  # The uninstaller runs on from a copy of itself.
  for _ in $(seq 1 30); do [ -e "$(cygpath -u "$dir")" ] || break; sleep 1; done
  ps "if (Test-Path 'HKCU:\\Software\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\NeoPBX') { exit 1 }" ||
    fail "still in Installed apps"
  [ ! -e "$(cygpath -u "$APPDATA")/Microsoft/Windows/Start Menu/Programs/NeoPBX.lnk" ] || fail "the Start menu entry is left"
else
  run_for msiexec "'/x','$new','/qn'" 300 || fail "msiexec /x"
  ps "if (Test-Path 'HKLM:\\SOFTWARE\\Policies\\NeoPBX') { if ((Get-ItemProperty 'HKLM:\\SOFTWARE\\Policies\\NeoPBX').Server) { exit 1 } }" ||
    fail "the server policy is left"
fi
[ ! -e "$(cygpath -u "$dir")" ] || fail "$dir is left"
say "removed, nothing left"
say "passed"
