#!/usr/bin/env bash
# On a Windows runner, in Git Bash from apps/mobile: the desktop app's policy
# check takes PowerShell from the folder Windows names, also when SystemRoot
# and windir point somewhere else (a person can set them for their own
# programs). The check runs in a program of its own
# (tool/policy_check_probe.dart) with them pointing at a folder whose
# PowerShell (tool/fake_powershell.dart) answers with another file; it must
# read the file an administrator wrote. tool/ci_desktop_smoke.sh runs it.
set -euo pipefail
cd "$(dirname "$0")/.."

probe="$(mktemp -d)"
dart compile exe tool/policy_check_probe.dart -o "$probe/probe.exe" >/dev/null
dart compile exe tool/fake_powershell.dart -o "$probe/fake.exe" >/dev/null
mkdir -p "$probe/fake/System32/WindowsPowerShell/v1.0"
cp "$probe/fake.exe" "$probe/fake/System32/WindowsPowerShell/v1.0/powershell.exe"
policy_dir="$(cygpath -u "${ProgramData:-${PROGRAMDATA:-C:\\ProgramData}}")/NeoPBX"
mkdir -p "$policy_dir"
printf '{"open_phone_links": false}' >"$policy_dir/policy.json"
fake_root="$(cygpath -w "$probe/fake")"
read_back="$(SystemRoot="$fake_root" windir="$fake_root" "$probe/probe.exe" "$(cygpath -w "$policy_dir/policy.json")")"
rm -rf "$policy_dir" "$probe"
read_back="${read_back//$'\r'/}"
if [ "$read_back" != '{"open_phone_links": false}' ]; then
  echo "policy_probe_check.sh: with SystemRoot elsewhere the policy check read: $read_back" >&2
  exit 1
fi
echo "policy check: PowerShell from Windows' own folder, SystemRoot elsewhere"
