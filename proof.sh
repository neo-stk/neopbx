#!/usr/bin/env bash
# Proof of #3228 (not for main): key | windows
set -euo pipefail
root="$PWD"
case "$1" in
key)
  cp proof/keys/release-key.pub neopbx-server/cmd/neopbx-fax-printer/release-key.pub
  cp proof/keys/release-key.pub neopbx-server/updater/release-key.pub
  { printf "const releaseKeyPem = r'''\n"; cat proof/keys/release-key.pub; printf "''';\n"; } >apps/mobile/lib/features/desktop/updates/release_key.dart
  ;;
windows)
  mkdir -p proof-logs
  hosts=/c/Windows/System32/drivers/etc/hosts
  cp "$hosts" "$RUNNER_TEMP/hosts"
  trap 'cp "$RUNNER_TEMP/hosts" "$hosts"; cp -r "$(cygpath -u "$LOCALAPPDATA")/NeoPBX/logs" proof-logs/ || true; taskkill //F //IM neopbx.exe || true' EXIT
  MSYS_NO_PATHCONV=1 certutil -addstore -f Root "$(cygpath -w proof/keys/ca.crt)" >/dev/null
  printf '\r\n127.0.0.1 api.github.com objects.githubusercontent.com pbx.fernhill.test\r\n' >>"$hosts"
  proof/updateproof.exe serve proof/keys proof/new "$NEW" >proof-logs/rig.log 2>&1 &
  cd apps/mobile
  dart run tool/fake_server.dart --port 3399 --app-sign-in >"$root/proof-logs/server.log" 2>&1 &
  for _ in $(seq 60); do grep -q "fake NeoPBX at" "$root/proof-logs/server.log" && break; sleep 1; done
  password="$(sed -n 's/^password: \([^,]*\),.*/\1/p' "$root/proof-logs/server.log")"
  bash tool/fax_printer.sh build/windows/x64/runner/Debug windows || true
  flutter test integration_test/proof_seed_test.dart -d windows \
    --dart-define=NEOPBX_TEST_URL=https://pbx.fernhill.test --dart-define="NEOPBX_TEST_PASSWORD=$password"
  cd "$root"
  echo "--- $(date -u +%T) installed app starts" | tee -a proof-logs/rig.log
  dir="$(cygpath -u "$LOCALAPPDATA")/Programs/NeoPBX"
  MSYS_NO_PATHCONV=1 "proof/old/neopbx-desktop-$OLD-windows-x64.exe" /S
  for _ in $(seq 60); do [ -f "$dir/neopbx.exe" ] && [ -f "$dir/uninstall.exe" ] && break; sleep 1; done
  sleep 3
  powershell -NoProfile -Command "Start-Process -FilePath '$(cygpath -w "$dir/neopbx.exe")' -ArgumentList '--hidden'"
  # A minute to the check, ten without use, a minute between two looks
  for i in $(seq 100); do
    sleep 10
    grep -hs '"event":"start"' "$(cygpath -u "$LOCALAPPDATA")"/NeoPBX/logs/* | grep -q "\"version\":\"$NEW\"" && { sleep 60; break; }
    [ "$i" = 6 ] && cat proof-logs/rig.log
  done
  cat proof-logs/rig.log
  grep -hE '"event":"(start|update|quit|lifecycle)"' "$(cygpath -u "$LOCALAPPDATA")"/NeoPBX/logs/* | tail -40
  grep -hs '"event":"start"' "$(cygpath -u "$LOCALAPPDATA")"/NeoPBX/logs/* | grep -q "\"version\":\"$NEW\"" || { echo "not updated"; exit 1; }
  powershell -NoProfile -Command "Get-CimInstance Win32_Process -Filter \"Name='neopbx.exe'\" | Select-Object CommandLine, CreationDate | Format-List"
  ;;
esac
