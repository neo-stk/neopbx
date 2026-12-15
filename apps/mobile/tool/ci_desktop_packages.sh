#!/usr/bin/env bash
# Builds the desktop app for release with <version>, packages it for this
# system, then installs, starts and removes each package on this runner
# (docs/mobile.md, "Packages"):
#
#   - Linux (tool/package_linux.sh): the deb with apt, the AppImage as it
#     is, the rpm with dnf in a Fedora container;
#   - Windows (tool/package_windows.sh, in Git Bash): the installer for one
#     person silently, the MSI with msiexec and a preset server;
#   - macOS (tool/package_macos.sh): the disk image, its app copied to
#     Applications as a person would, and deleted again.
#
# Started, each must write its start with the build's version into the app's
# log and keep running; removed, nothing of it may stay. Usage, from
# apps/mobile:
#
#   tool/ci_desktop_packages.sh <version>
set -euo pipefail

version="${1:?version}"
cd "$(dirname "$0")/.."
case "$(uname -s)" in
  Linux) system=linux ;;
  MINGW* | MSYS*) system=windows ;;
  Darwin) system=macos ;;
  *) echo "ci_desktop_packages.sh: no packages for $(uname -s)" >&2; exit 2 ;;
esac
# The API client is not in git; the build compiles before its hook has
# written it, so write it first (docs/mobile.md)
dart run tool/gen_api.dart
flutter build "$system" --release --build-name="$version" --dart-define=NEOPBX_VERSION="$version"
rm -rf build/packages
bash "tool/package_$system.sh" "$version"
packages="$PWD/build/packages"

fail() {
  echo "ci_desktop_packages.sh: $*" >&2
  exit 1
}

# Waits until the app's log under $1 has its start, with the version the
# package was built with, and $2 (the app's process) still runs five
# seconds later. $3 says which package, $4 is the program's output.
started() {
  local logs="$1" pid="$2" label="$3" out="$4" found=""
  for _ in $(seq 1 60); do
    found="$(grep -rhs '"event":"start"' "$logs" || true)"
    [ -n "$found" ] && break
    kill -0 "$pid" 2>/dev/null || break
    sleep 1
  done
  if [ -z "$found" ]; then
    cat "$out" >&2 || true
    fail "$label did not start"
  fi
  grep -q "\"version\":\"$version\"" <<<"$found" || fail "$label started as another version: $found"
  sleep 5
  kill -0 "$pid" 2>/dev/null || { cat "$out" >&2 || true; fail "$label ended after its start"; }
  echo "$label: started as $version"
}

# Waits up to 20 seconds for process $1 to end; $2 says when.
gone() {
  for _ in $(seq 1 20); do
    kill -0 "$1" 2>/dev/null || { wait "$1" 2>/dev/null || true; return 0; }
    sleep 1
  done
  kill "$1" 2>/dev/null || true
  fail "the app still ran 20 seconds $2"
}

check_queue_removal() (
  local fixture script="$1" action
  fixture="$(mktemp -d)"
  trap 'rm -rf "$fixture"' EXIT
  export PATH="$fixture:$PATH" removed="$fixture/removed"
  cat >"$fixture/lpstat" <<'EOF'
#!/bin/sh
case "$*" in
  -v) echo 'device for NeoPBX_Fax: ipp://127.0.0.1:25123/ipp/print'
      echo 'device for NeoPBX_Fax_archive: ipp://127.0.0.1:25124/ipp/print'
      echo 'device for NeoPBX_Fax_other: ipp://127.0.0.1:25125/ipp/print'
      echo 'device for NeoPBX_Fax_clara_2: ipp://127.0.0.1:25123/ipp/print'
      echo 'device for NeoPBX_Fax_moved: ipp://127.0.0.1:40777/ipp/print' ;;
  '-l -p NeoPBX_Fax' | '-l -p NeoPBX_Fax_other') printf '\tDescription: NeoPBX Fax\n\tUsers allowed:\n\t\tclara\n\tForms allowed:\n' ;;
  '-l -p NeoPBX_Fax_archive') printf '\tDescription: Archive\n\tUsers allowed:\n\t\tarchive\n' ;;
  '-l -p NeoPBX_Fax_clara_2') printf '\tDescription: NeoPBX Fax (clara)\n\tUsers allowed:\n\t\tclara\n' ;;
  '-l -p NeoPBX_Fax_moved') printf '\tDescription: NeoPBX Fax (moved)\n\tUsers allowed:\n\t\tmoved\n' ;;
esac
EOF
  cat >"$fixture/lpadmin" <<'EOF'
#!/bin/sh
echo "$*" >>"$removed"
EOF
  chmod +x "$fixture/lpstat" "$fixture/lpadmin"
  for action in upgrade 1 remove 0; do
    : >"$removed"
    sh "$script" "$action" 2>"$fixture/notice"
    case "$action" in
      upgrade | 1) [ ! -s "$removed" ] || fail 'upgrade removed a printer' ;;
      *) [ "$(cat "$removed")" = $'-x NeoPBX_Fax\n-x NeoPBX_Fax_clara_2\n-x NeoPBX_Fax_moved' ] || fail 'removal did not select just the NeoPBX printers'
         grep -q NeoPBX_Fax_archive "$fixture/notice" || fail 'no notice for the ambiguous queue'
         grep -q NeoPBX_Fax_other "$fixture/notice" || fail 'no notice for the mismatched account' ;;
    esac
  done
)

linux() {
  local deb rpm appimage
  deb="$(ls "$packages"/neopbx-desktop-"$version"-linux-*.deb)"
  rpm="$(ls "$packages"/neopbx-desktop-"$version"-linux-*.rpm)"
  appimage="$(ls "$packages"/neopbx-desktop-"$version"-linux-*.AppImage)"
  dpkg-deb --control "$deb" "$packages/deb-control"
  check_queue_removal "$packages/deb-control/postrm"
  rpm -qp --queryformat '%{POSTUN}\n' "$rpm" >"$packages/rpm-postun"
  check_queue_removal "$packages/rpm-postun"

  # Starts $1 as a new person on an X server of its own.
  start() {
    local program="$1" label="$2" home
    home="$(mktemp -d)"
    mkdir -p "$home/state" "$home/config" "$home/data"
    HOME="$home" XDG_STATE_HOME="$home/state" XDG_CONFIG_HOME="$home/config" XDG_DATA_HOME="$home/data" \
      xvfb-run -a dbus-run-session -- "$program" >"$home/out.log" 2>&1 &
    local pid=$!
    started "$home/state/neopbx/logs" "$pid" "$label" "$home/out.log"
    pkill -TERM -P "$pid" 2>/dev/null || true
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
    pkill -f /opt/neopbx/neopbx 2>/dev/null || true
  }

  # The deb, with apt as a person would.
  sudo apt-get install -y "$deb" >/dev/null
  [ "$(cat /opt/neopbx/package-kind)" = deb ] || fail "the deb's package kind is not deb"
  [ -f /usr/share/applications/neopbx.desktop ] || fail "the deb has no menu entry"
  bash tool/check_fax_printer.sh /opt/neopbx
  start /usr/bin/neopbx deb
  sudo apt-get remove -y neopbx-desktop >/dev/null
  for p in /opt/neopbx /usr/bin/neopbx /usr/share/applications/neopbx.desktop; do
    [ ! -e "$p" ] && [ ! -L "$p" ] || fail "$p is still there after removing the deb"
  done
  echo "deb: installed, started and removed"

  # The AppImage, as it is downloaded.
  chmod +x "$appimage"
  (cd "$packages" && "$appimage" --appimage-extract 'usr/*' >/dev/null)
  bash tool/check_fax_printer.sh "$packages/squashfs-root/usr"
  rm -rf "$packages/squashfs-root"
  start "$appimage" AppImage

  # The rpm, with dnf on Fedora: installed, its kind, removed.
  docker run --rm -v "$packages:/packages:ro" -v "$PWD/tool/check_fax_printer.sh:/check.sh:ro" fedora:41 bash -c "
    set -e
    dnf -q install -y /packages/$(basename "$rpm") >/dev/null
    [ \"\$(cat /opt/neopbx/package-kind)\" = rpm ]
    [ -x /opt/neopbx/neopbx ] && [ -L /usr/bin/neopbx ]
    bash /check.sh /opt/neopbx
    dnf -q remove -y neopbx-desktop >/dev/null
    [ ! -e /opt/neopbx ] && [ ! -L /usr/bin/neopbx ]
  "
  echo "rpm: installed and removed on Fedora"
}

windows() {
  local exe msi
  exe="$(ls "$packages"/neopbx-desktop-"$version"-windows-x64.exe)"
  msi="$(ls "$packages"/neopbx-desktop-"$version"-windows-x64.msi)"
  local uninstall_key='HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.neopbx.app'
  local local_app_data
  local_app_data="$(cygpath -u "$LOCALAPPDATA")"

  # Starts $1 with an app folder of its own (LOCALAPPDATA), as a new
  # person's first start.
  start() {
    local program="$1" label="$2" home
    bash tool/check_fax_printer.sh "$(dirname "$program")" .exe
    home="$(mktemp -d)"
    LOCALAPPDATA="$(cygpath -w "$home")" APPDATA="$(cygpath -w "$home")" "$program" >"$home/out.log" 2>&1 &
    local pid=$!
    started "$home/NeoPBX/logs" "$pid" "$label" "$home/out.log"
    taskkill //F //IM neopbx.exe >/dev/null 2>&1 || true
    wait "$pid" 2>/dev/null || true
  }

  # PowerShell for what Git Bash can't ask Windows.
  ask_windows() { powershell -NoProfile -NonInteractive -Command "$1"; }

  local printer_data="$APPDATA\\NeoPBX\\fax-printer"
  add_printer() {
    "$1/neopbx-fax-printer.exe" add --dir "$printer_data" >/dev/null || fail 'could not add the fax printer'
    ask_windows "if (-not (Get-Printer -Name 'NeoPBX Fax' -ErrorAction SilentlyContinue)) { exit 1 }" || fail 'no fax printer after setup'
  }
  printer_removed() {
    ask_windows "if (Get-Printer -Name 'NeoPBX Fax' -ErrorAction SilentlyContinue) { exit 1 }" || fail "$1 left the fax printer"
    [ ! -f "$(cygpath -u "$printer_data")/state.json" ] || fail "$1 left the printer state"
  }

  # An update of the running app as the app starts it (P155): the helper waits until the app and a fax
  # printer program from the install folder have ended, installs the next version, writes its result
  # and starts the app again, in the tray as it was.
  update_running() {
    local dir="$1" next home pid winpid work fax
    next="${version%.*}.$((${version##*.} + 1))"
    bash tool/package_windows.sh "$next" >/dev/null
    work="$(mktemp -d)"
    cp "$packages/neopbx-desktop-$next-windows-x64.exe" "$work/"
    home="$(mktemp -d)"
    LOCALAPPDATA="$(cygpath -w "$home")" APPDATA="$(cygpath -w "$home")" "$dir/neopbx.exe" >"$home/out.log" 2>&1 &
    pid=$!
    started "$home/NeoPBX/logs" "$pid" "app before the update" "$home/out.log"
    winpid="$(cat "/proc/$pid/winpid")"
    # A fax printer program of the install folder that ends a while after the app
    "$dir/neopbx-fax-printer.exe" serve --port=18698 --secret=updatewaitupdatewaitupdatewait00 >/dev/null 2>&1 &
    fax=$!
    local result
    result="$(cygpath -w "$home")\\update-result"
    dart run tool/update_install_script.dart "$winpid" "$(cygpath -w "$dir")" \
      "$(cygpath -w "$work/neopbx-desktop-$next-windows-x64.exe")" "$next" "$result" --hidden >"$home/update.ps1"
    ask_windows "Start-Process -WindowStyle Hidden -FilePath powershell.exe -ArgumentList '-NoProfile','-ExecutionPolicy','Bypass','-File','$(cygpath -w "$home/update.ps1")'"
    sleep 5
    reg query "$uninstall_key" //v DisplayVersion | grep "$version" >/dev/null || fail "the update did not wait for the running app"
    # The app quits for the update itself; here it ends as it would (a close only puts it in the tray)
    taskkill //F //PID "$winpid" >/dev/null 2>&1 || true
    sleep 5
    [ ! -f "$(cygpath -u "$result")" ] || fail "the update did not wait for the fax printer program: $(cat "$(cygpath -u "$result")")"
    reg query "$uninstall_key" //v DisplayVersion | grep "$version" >/dev/null || fail "the update did not wait for the fax printer program"
    taskkill //F //IM neopbx-fax-printer.exe >/dev/null 2>&1 || true
    wait "$fax" 2>/dev/null || true
    for _ in $(seq 1 180); do [ -f "$(cygpath -u "$result")" ] && break; sleep 1; done
    [ -f "$(cygpath -u "$result")" ] || fail "the update left no result"
    grep -q "^ok $next" "$(cygpath -u "$result")" || fail "the update ended with: $(cat "$(cygpath -u "$result")")"
    reg query "$uninstall_key" //v DisplayVersion | grep "$next" >/dev/null || fail "Apps & features does not list $next after the update"
    local back=0
    for _ in $(seq 1 30); do
      back="$(ask_windows "@(Get-CimInstance Win32_Process -Filter \"Name='neopbx.exe'\" | Where-Object { \$_.CommandLine -like '*--hidden*' }).Count")"
      [ "${back//[$'\r\n ']/}" -gt 0 ] && break
      sleep 1
    done
    [ "${back//[$'\r\n ']/}" -gt 0 ] || fail "the app did not come back in the tray after the update"
    taskkill //F //IM neopbx.exe >/dev/null 2>&1 || true
    taskkill //F //IM neopbx-fax-printer.exe >/dev/null 2>&1 || true
    echo "installer: a running app updated to $next and came back in the tray"
  }

  # The installer for one person, silently.
  local dir="$local_app_data/Programs/NeoPBX"
  MSYS_NO_PATHCONV=1 "$exe" /S
  for _ in $(seq 1 60); do [ -f "$dir/neopbx.exe" ] && [ -f "$dir/uninstall.exe" ] && break; sleep 1; done
  [ -f "$dir/neopbx.exe" ] || fail "the installer put no neopbx.exe in $dir"
  [ "$(tr -d '\r\n' <"$dir/package-kind")" = exe ] || fail "the installer's package kind is not exe"
  reg query "$uninstall_key" //v DisplayVersion | grep "$version" >/dev/null || fail "Apps & features does not list $version"
  start "$dir/neopbx.exe" installer
  add_printer "$dir"
  update_running "$dir"
  MSYS_NO_PATHCONV=1 "$dir/uninstall.exe" /S
  for _ in $(seq 1 60); do [ ! -e "$dir" ] && break; sleep 1; done
  [ ! -e "$dir" ] || fail "$dir is still there after uninstalling"
  printer_removed installer
  if reg query "$uninstall_key" >/dev/null 2>&1; then fail "Apps & features still lists NeoPBX"; fi
  echo "installer: installed, started and removed"

  # The MSI for every person, with a preset server, as an administrator
  # rolls it out.
  local code
  code="$(ask_windows "(Start-Process msiexec -ArgumentList '/i','$(cygpath -w "$msi")','/qn','SERVER=https://pbx.fernhill.example' -Wait -PassThru).ExitCode")"
  [ "${code//[$'\r\n ']/}" = 0 ] || fail "msiexec /i ended with $code"
  local program_files
  program_files="$(cygpath -u "$PROGRAMFILES")/NeoPBX"
  [ -f "$program_files/neopbx.exe" ] || fail "the MSI put no neopbx.exe in $program_files"
  [ "$(tr -d '\r\n' <"$program_files/package-kind")" = msi ] || fail "the MSI's package kind is not msi"
  # The server where the app reads it at every start, for administrators only.
  local preset
  preset="$(reg query 'HKLM\SOFTWARE\NeoPBX' //v Server //reg:64 || true)"
  grep -q 'https://pbx.fernhill.example' <<<"$preset" || fail "the MSI did not keep the preset server: $preset"
  start "$program_files/neopbx.exe" MSI
  # The administrator's raised update step (P155) refuses a package whose list the release key did not
  # sign, in a folder only administrators can write, before anything is installed
  local raised_src raised_out
  raised_src="$(mktemp -d)"
  cp "$msi" "$raised_src/"
  printf '{"schema_version":1,"product":"neopbx-desktop","version":"%s","files":[]}' "$version" >"$raised_src/manifest.json"
  head -c 64 /dev/zero >"$raised_src/manifest.json.sig"
  dart run tool/update_install_script.dart raised 1 "$(cygpath -w "$program_files")" "$(cygpath -w "$raised_src")" \
    "$(basename "$msi")" "$version" "$(cygpath -w "$raised_src")\\result" >"$raised_src/raised.ps1"
  raised_out="$(ask_windows "& powershell -NoProfile -ExecutionPolicy Bypass -File '$(cygpath -w "$raised_src/raised.ps1")'; \$LASTEXITCODE")"
  [ "${raised_out//[$'\r\n ']/}" = 3 ] || fail "the raised update step took an unsigned package: $raised_out"
  local acl
  acl="$(ask_windows "(Get-Acl (Join-Path \$env:ProgramData 'NeoPBX\\updates')).Access | ForEach-Object { \$_.IdentityReference.Value }")"
  grep -qi 'Users' <<<"$acl" && fail "accounts may change the raised step's folder: $acl"
  [ -z "$(ls -A "$(cygpath -u "$PROGRAMDATA")/NeoPBX/updates" 2>/dev/null)" ] || fail "the refused package stayed in the raised step's folder"
  echo "MSI: the raised update step refused an unsigned package"
  # A newer MSI without SERVER (an administrator's roll-out of the update) keeps the preset server
  local next next_msi
  next="${version%.*}.$((${version##*.} + 1))"
  bash tool/package_windows.sh "$next" >/dev/null
  next_msi="$(ls "$packages"/neopbx-desktop-"$next"-windows-x64.msi)"
  code="$(ask_windows "(Start-Process msiexec -ArgumentList '/i','$(cygpath -w "$next_msi")','/qn' -Wait -PassThru).ExitCode")"
  [ "${code//[$'\r\n ']/}" = 0 ] || fail "the upgrade to $next ended with $code"
  preset="$(reg query 'HKLM\SOFTWARE\NeoPBX' //v Server //reg:64 || true)"
  grep -q 'https://pbx.fernhill.example' <<<"$preset" || fail "the upgrade without SERVER lost the preset server: $preset"
  msi="$next_msi"
  add_printer "$program_files"
  code="$(ask_windows "(Start-Process msiexec -ArgumentList '/x','$(cygpath -w "$msi")','/qn' -Wait -PassThru).ExitCode")"
  [ "${code//[$'\r\n ']/}" = 0 ] || fail "msiexec /x ended with $code"
  [ ! -e "$program_files" ] || fail "$program_files is still there after uninstalling the MSI"
  printer_removed MSI
  if reg query 'HKLM\SOFTWARE\NeoPBX' //v Server //reg:64 >/dev/null 2>&1; then
    fail "the preset server is still there after uninstalling the MSI"
  fi
  echo "MSI: installed with a preset server, started and removed"
}

macos() {
  local dmg mount=/Volumes/NeoPBX app=/Applications/NeoPBX.app
  dmg="$(ls "$packages"/neopbx-desktop-"$version"-macos-*.dmg)"

  # From the disk image to Applications, as a person would.
  hdiutil attach -nobrowse -quiet -mountpoint "$mount" "$dmg"
  [ -L "$mount/Applications" ] || fail "the disk image has no link to Applications"
  cp -R "$mount/NeoPBX.app" /Applications/
  hdiutil detach -quiet "$mount"
  [ "$(cat "$app/Contents/MacOS/package-kind")" = dmg ] || fail "the disk image's package kind is not dmg"
  codesign --verify --deep "$app" || fail "the app's signature does not hold"
  bash tool/check_fax_printer.sh "$app/Contents/MacOS"

  # Started as a new person (its folder in HOME).
  local home
  home="$(mktemp -d)"
  HOME="$home" "$app/Contents/MacOS/NeoPBX" >"$home/out.log" 2>&1 &
  local pid=$!
  started "$home/Library/Application Support/org.neopbx.app/logs" "$pid" "disk image" "$home/out.log"

  # Quit asks the app first: AppKit answers the quit event as cancelled
  # while the app decides, then the app ends by itself.
  local answer
  answer="$(swift tool/quit_event.swift "$pid")"
  [ "${answer%% *}" = cancelled ] || fail "a plain quit was answered with: $answer"
  gone "$pid" "after Quit"

  # The end of the session (P141): loginwindow's quit event with its reason
  # (logout, restart, shutdown) is answered at once, never held to ask.
  home="$(mktemp -d)"
  HOME="$home" "$app/Contents/MacOS/NeoPBX" >"$home/out.log" 2>&1 &
  pid=$!
  started "$home/Library/Application Support/org.neopbx.app/logs" "$pid" "disk image" "$home/out.log"
  answer="$(swift tool/quit_event.swift "$pid" logout)"
  [ "${answer%% *}" = quit ] || fail "the quit at logout was answered with: $answer"
  gone "$pid" "at logout"
  echo "disk image: a plain quit asks first, the quit at logout goes through at once"

  # Removed as a person would: the app to the bin.
  rm -rf "$app"
  [ ! -e "$app" ] || fail "$app is still there"
  echo "disk image: installed, started and removed"
}

"$system"
