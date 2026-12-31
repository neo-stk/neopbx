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
#     Applications as a person would, updated by its own helper to a next
#     version, back from one that crashes and one that hangs, and deleted again.
#
# Started, each must write its start with the build's version into the app's
# log and keep running; removed, nothing of it may stay. Usage, from
# apps/mobile:
#
#   tool/ci_desktop_packages.sh <version>
set -euo pipefail

version="${1:?version}"
# A build between releases (X.Y.Z-dev.N, X.Y.Z-rc.N.dev.M) is packaged under the release it leads
# to: the package scripts take release versions only
version="${version%[-.]dev.*}"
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
# Windows and macOS: a key of this run's own for the lists of the test updates, which the helper checks
# itself (P155a), built into the fax printer program of these packages only (tool/fax_printer.sh); a release
# never has one (tool/desktop_release_build.sh). On macOS such a helper also takes an update that is signed
# ad hoc and has no team (update_mac_darwin.go).
openssl=openssl
if [ "$system" != linux ]; then
  # Apple's own has no Ed25519
  [ "$system" != macos ] || openssl="$(brew --prefix openssl@3)/bin/openssl"
  update_keys="$(mktemp -d)"
  "$openssl" genpkey -algorithm ed25519 -out "$update_keys/key.pem"
  NEOPBX_TEST_RELEASE_KEY="$("$openssl" pkey -in "$update_keys/key.pem" -pubout -outform DER | tail -c 32 | od -An -tx1 | tr -d ' \n')"
  export NEOPBX_TEST_RELEASE_KEY
fi
flutter build "$system" --release --build-name="$version" --dart-define=NEOPBX_VERSION="$version"
rm -rf build/packages
bash "tool/package_$system.sh" "$version"
packages="$PWD/build/packages"

fail() {
  echo "ci_desktop_packages.sh: $*" >&2
  exit 1
}

# Writes the signed list of version $1 with the package $2 beside it, signed with $3 (this run's key, when left out).
signed_list() {
  local folder sum
  folder="$(dirname "$2")"
  sum="$("$openssl" dgst -sha256 -r "$2" | cut -d' ' -f1)"
  printf '{"schema_version":1,"product":"neopbx-desktop","version":"%s","prerelease":false,"files":[{"name":"%s","os":"%s","arch":"any","size_bytes":%s,"sha256":"%s"}]}' \
    "$1" "$(basename "$2")" "$system" "$(($(wc -c <"$2")))" "$sum" >"$folder/manifest.json"
  "$openssl" pkeyutl -sign -inkey "${3:-$update_keys/key.pem}" -rawin -in "$folder/manifest.json" -out "$folder/manifest.json.sig"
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

  # Both on bare systems, the oldest and one that names its packages in
  # another way, with an X server from here.
  local x image package
  Xvfb :77 -ac -screen 0 1100x800x24 >/dev/null 2>&1 &
  x=$!
  for image in debian:12 fedora:41; do
    package="$deb"
    [ "$image" = debian:12 ] || package="$rpm"
    docker run --rm --ipc=host -e DISPLAY=:77 -v /tmp/.X11-unix:/tmp/.X11-unix -v "$packages:/packages:ro" \
      -v "$PWD/tool/check_bare_linux.sh:/check.sh:ro" "$image" bash /check.sh "/packages/$(basename "$package")"
  done
  kill "$x"
}

windows() {
  local exe msi arch
  arch="$(bash tool/windows_arch.sh)"
  exe="$(ls "$packages"/neopbx-desktop-"$version"-windows-"$arch".exe)"
  msi="$(ls "$packages"/neopbx-desktop-"$version"-windows-"$arch".msi)"
  local uninstall_key='HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.neopbx.app'
  local local_app_data
  local_app_data="$(cygpath -u "$LOCALAPPDATA")"

  # Starts $1 with an app folder of its own (LOCALAPPDATA), as a new
  # person's first start; $3, when given, is a line its log must show, $4 one
  # it must not show (looked for after 15 seconds).
  start() {
    local program="$1" label="$2" want="${3:-}" unwanted="${4:-}" home
    bash tool/check_fax_printer.sh "$(dirname "$program")" .exe
    home="$(mktemp -d)"
    LOCALAPPDATA="$(cygpath -w "$home")" APPDATA="$(cygpath -w "$home")" "$program" >"$home/out.log" 2>&1 &
    local pid=$!
    started "$home/NeoPBX/logs" "$pid" "$label" "$home/out.log"
    if [ -n "$want" ]; then
      for _ in $(seq 1 30); do grep -rEqs "$want" "$home/NeoPBX/logs" && break; sleep 1; done
      grep -rEqs "$want" "$home/NeoPBX/logs" || fail "$label: the app's log does not show $want"
    fi
    if [ -n "$unwanted" ]; then
      sleep 15
      if grep -rEqs "$unwanted" "$home/NeoPBX/logs"; then fail "$label: the app's log shows $unwanted"; fi
    fi
    taskkill //F //IM neopbx.exe >/dev/null 2>&1 || true
    wait "$pid" 2>/dev/null || true
  }

  # The packages of version $1 as a release makes them: the programs and the uninstaller signed before they
  # are packed, the packages after it (.github/workflows/desktop-release.yml), here with a test certificate.
  # The build itself is not signed, so an update to them is one from an unsigned version.
  local signer='NeoPBX test signature' signed_files=""
  signed_packages() {
    local made
    made="$(mktemp -d)"
    if [ -z "$signed_files" ]; then
      signed_files="$(mktemp -d)"
      bash tool/package_windows.sh files "$version" "$signed_files"
      pwsh -NoProfile -File tool/windows_sign_test.ps1 "$(cygpath -w "$signed_files")"
    fi
    bash tool/package_windows.sh uninstaller "$1" "$signed_files" "$made/uninstall.exe" >/dev/null
    pwsh -NoProfile -File tool/windows_sign_test.ps1 "$(cygpath -w "$made/uninstall.exe")"
    bash tool/package_windows.sh pack "$1" "$signed_files" "$arch" "$made/packages" "$made/uninstall.exe" >/dev/null
    pwsh -NoProfile -File tool/windows_sign_test.ps1 "$(cygpath -w "$made/packages")"
    pwsh -NoProfile -File tool/windows_signed.ps1 "$signer" "$(cygpath -w "$made")"
    cp "$made/packages"/* "$packages/"
  }
  unsigned() {
    ask_windows "if ((Get-AuthenticodeSignature -LiteralPath '$(cygpath -w "$1")').Status -ne 'NotSigned') { exit 1 }" ||
      fail "$1 is signed: the update would not be one from an unsigned version"
  }
  # Not the updates folder: the old version's helper ran from there, and goes with the next clean-up
  all_signed() {
    local mine=()
    mapfile -t mine < <(find "$1" -mindepth 1 -maxdepth 1 ! -name updates -exec cygpath -w {} \;)
    pwsh -NoProfile -File tool/windows_signed.ps1 "$signer" "${mine[@]}" || fail "$2"
  }

  # PowerShell for what Git Bash can't ask Windows.
  ask_windows() { powershell -NoProfile -NonInteractive -Command "$1"; }

  local printer_data="$APPDATA\\NeoPBX\\fax-printer"
  # The Visual C++ runtime comes with the app (#1970): a Windows without it starts the app all the same
  runtime_beside() {
    local f names=(msvcp140.dll vcruntime140.dll)
    # For x64 programs alone
    [ "$arch" = arm64 ] || names+=(vcruntime140_1.dll)
    for f in "${names[@]}"; do
      [ -f "$1/$f" ] || fail "$2: $f is not next to neopbx.exe"
    done
    echo "$2: the Visual C++ runtime is next to neopbx.exe"
  }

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
  # The per-account installer's update (P155, P155a), as the app runs it: the fax printer program's helper,
  # from a copy beside the package, waits for the app with no time limit, gives up when the app cancels
  # (a call or a fax during the hand-over), and otherwise installs once the app and its fax printer
  # programs ended and starts the app again in the tray
  helpers() { ask_windows "@(Get-Process -Name 'neopbx-update' -ErrorAction SilentlyContinue).Count" | tr -d '\r\n '; }
  update_running() {
    local dir="$1" next home pid winpid work fax result
    next="${version%.*}.$((${version##*.} + 1))"
    signed_packages "$next"
    unsigned "$dir/neopbx.exe"
    work="$(mktemp -d)"
    cp "$packages/neopbx-desktop-$next-windows-$arch.exe" "$work/"
    signed_list "$next" "$work/neopbx-desktop-$next-windows-$arch.exe"
    cp "$dir/neopbx-fax-printer.exe" "$work/neopbx-update.exe"
    home="$(mktemp -d)"
    LOCALAPPDATA="$(cygpath -w "$home")" APPDATA="$(cygpath -w "$home")" "$dir/neopbx.exe" >"$home/out.log" 2>&1 &
    pid=$!
    started "$home/NeoPBX/logs" "$pid" "app before the update" "$home/out.log"
    winpid="$(cat "/proc/$pid/winpid")"
    # A fax printer program of the install folder that ends a while after the app
    "$dir/neopbx-fax-printer.exe" serve --port=18698 --secret=updatewaitupdatewaitupdatewait00 >/dev/null 2>&1 &
    fax=$!
    result="$(cygpath -w "$home")\\update-result"
    helper() {
      local at="$1" want="${2:-ready}"
      "$work/neopbx-update.exe" update helper --kind exe --dir "$(cygpath -w "$dir")" \
        --package "$(cygpath -w "$work/neopbx-desktop-$next-windows-$arch.exe")" --version "$next" --running "$version" --app-pid "$winpid" \
        --result "$result" --status "$(cygpath -w "$at/status")" --cancel "$(cygpath -w "$at/cancel")" \
        --nonce 0123456789abcdef0123456789abcdef --hidden >/dev/null 2>&1 &
      for _ in $(seq 1 30); do [ -s "$at/status" ] && break; sleep 1; done
      grep -q "^$want" "$at/status" 2>/dev/null || fail "the update helper answered $(cat "$at/status" 2>/dev/null), not $want"
    }
    # Another file than the one its signed list names
    printf x >>"$work/neopbx-desktop-$next-windows-$arch.exe"
    helper "$(mktemp -d)" 'refused refused'
    cp "$packages/neopbx-desktop-$next-windows-$arch.exe" "$work/"
    echo "installer: the helper refused a package its signed list does not name"
    # A call or a fax during the hand-over: the app cancels, nothing installs, the app runs on
    local first second
    first="$(mktemp -d)"
    helper "$first"
    : >"$first/cancel"
    for _ in $(seq 1 20); do [ "$(helpers)" = 0 ] && break; sleep 1; done
    [ "$(helpers)" = 0 ] || fail "the update helper went on after the app cancelled it"
    kill -0 "$pid" 2>/dev/null || fail "the cancelled update ended the app"
    reg query "$uninstall_key" //v DisplayVersion | grep "$version" >/dev/null || fail "the cancelled update installed"
    echo "installer: an update the app cancelled installed nothing and left the app running"
    second="$(mktemp -d)"
    helper "$second"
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
    back_in_tray "$dir" || fail "the app did not come back in the tray after the update"
    all_signed "$dir" "the update left programs that are not the signed ones"
    echo "installer: updated from an unsigned version to a signed one"
    taskkill //F //IM neopbx.exe >/dev/null 2>&1 || true
    taskkill //F //IM neopbx-fax-printer.exe >/dev/null 2>&1 || true
    echo "installer: a running app updated to $next and came back in the tray"
  }

  # Whether the app of the install folder $1 runs again, in the tray (--hidden)
  back_in_tray() {
    local back=0 dir
    dir="$(cygpath -w "$1")"
    for _ in $(seq 1 60); do
      back="$(ask_windows "@(Get-CimInstance Win32_Process -Filter \"Name='neopbx.exe'\" | Where-Object { \$_.CommandLine -like '*--hidden*' -and \$_.ExecutablePath -like '$dir\\*' }).Count")"
      [ "${back//[$'\r\n ']/}" -gt 0 ] && return 0
      sleep 1
    done
    return 1
  }

  # The installer for one person, silently.
  local dir="$local_app_data/Programs/NeoPBX"
  MSYS_NO_PATHCONV=1 "$exe" /S
  for _ in $(seq 1 60); do [ -f "$dir/neopbx.exe" ] && [ -f "$dir/uninstall.exe" ] && break; sleep 1; done
  [ -f "$dir/neopbx.exe" ] || fail "the installer put no neopbx.exe in $dir"
  [ "$(tr -d '\r\n' <"$dir/package-kind")" = exe ] || fail "the installer's package kind is not exe"
  runtime_beside "$dir" installer
  if "$dir/neopbx-fax-printer.exe" release-build; then fail "a program with the test key passes as a release build"; fi
  reg query "$uninstall_key" //v DisplayVersion | grep "$version" >/dev/null || fail "Apps & features does not list $version"
  # A server under HKCU, which the account writes itself, is no administrator's preset (#1900): HKLM only
  reg add 'HKCU\SOFTWARE\NeoPBX' //v Server //t REG_SZ //d https://pbx.account.example //f >/dev/null
  start "$dir/neopbx.exe" installer '' '"event":"preset_server"'
  reg delete 'HKCU\SOFTWARE\NeoPBX' //f >/dev/null
  echo "installer: a server under HKCU is no preset"
  add_printer "$dir"
  update_running "$dir"
  # One kind of install a computer: the MSI stops while this account has the installer's
  local refused
  refused="$(ask_windows "(Start-Process msiexec -ArgumentList '/i','$(cygpath -w "$msi")','/qn' -Wait -PassThru).ExitCode")"
  [ "${refused//[$'\r\n ']/}" = 1603 ] || fail "the MSI installed next to the installer's install: $refused"
  [ ! -e "$(cygpath -u "$PROGRAMFILES")/NeoPBX/neopbx.exe" ] || fail "the refused MSI left files in Program Files"
  echo "installer: the MSI refuses to install next to it"
  # A print that starts the app (the fax printer's link) keeps the main window hidden, not even in the
  # taskbar: the fax window shows the printout (#2023). With no printout waiting the main window comes
  # up after 20 s, so it is read for the first 12 s after the app's start.
  # The fax window comes up before anything that needs the network (#2391): this app has no phone system
  # to reach, and the window still shows, "Receiving the printout", within 1 s of the process's start, as
  # a watcher started before the app sees it on screen (#2401). It takes about 0.1 s on the runners. A
  # runner that stood still for a moment gets up to three starts, and an app that waits for something
  # before it shows the window is late in each.
  local printhome printapp seen watcher looker shown try
  for try in 1 2 3; do
    printhome="$(mktemp -d)"
    powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$(cygpath -w "$PWD/tool/windows_app_windows.ps1")" \
      -Ready "$(cygpath -w "$printhome/looks")" -Stop "$(cygpath -w "$printhome/stop")" >"$printhome/windows.txt" 2>&1 &
    looker=$!
    for _ in $(seq 1 120); do [ -e "$printhome/looks" ] && break; sleep 0.5; done
    [ -e "$printhome/looks" ] || fail "nobody looks at the app's windows: $(cat "$printhome/windows.txt")"
    powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$(cygpath -w "$PWD/tool/windows_fax_window_time.ps1")" \
      -Seconds 30 -Ready "$(cygpath -w "$printhome/ready")" >"$printhome/visible.txt" 2>&1 &
    watcher=$!
    for _ in $(seq 1 120); do [ -e "$printhome/ready" ] && break; sleep 0.5; done
    [ -e "$printhome/ready" ] || fail "the watcher did not start: $(cat "$printhome/visible.txt")"
    LOCALAPPDATA="$(cygpath -w "$printhome")" "$dir/neopbx.exe" neopbx-fax://printouts >"$printhome/out.log" 2>&1 &
    printapp=$!
    for _ in $(seq 1 60); do grep -rqs '"event":"start"' "$printhome/NeoPBX/logs" && break; sleep 1; done
    grep -rqs '"event":"start"' "$printhome/NeoPBX/logs" || { cat "$printhome/out.log" >&2; fail "the app a print started did not start"; }
    sleep 12
    : >"$printhome/stop"
    wait "$looker" 2>/dev/null || true
    seen="$(tr -d '\r' <"$printhome/windows.txt" | sort -u)"
    grep -q '^NeoPBX|hidden' <<<"$seen" || fail "no main window after a print's start: $seen"
    if grep -q '^NeoPBX|visible' <<<"$seen"; then fail "a print's start showed the main window: $seen"; fi
    grep -q '^NeoPBX Fax|visible' <<<"$seen" || fail "a print's start showed no fax window: $seen"
    wait "$watcher" 2>/dev/null || true
    shown="$(tr -d '\r' <"$printhome/visible.txt" | sed -n 's/^fax_window_visible_ms=\([0-9]*\)$/\1/p')"
    [ -n "$shown" ] || fail "the watcher saw no fax window after a print's start: $(cat "$printhome/visible.txt")"
    echo "installer: the fax window was on screen ${shown} ms after a print started the app (start $try)"
    taskkill //F //IM neopbx.exe >/dev/null 2>&1 || true
    wait "$printapp" 2>/dev/null || true
    [ "$shown" -gt 1000 ] || break
    # Where the time went, as the app's own log has it
    cat "$printhome"/NeoPBX/logs/*.log
  done
  [ "$shown" -le 1000 ] || fail "the fax window took ${shown} ms after a print's start, also at the third start (1000 at most)"
  echo "installer: a print's start kept the main window hidden for 12 s, with the fax window up"
  # The uninstall as Apps & features runs it quietly, with the app running: the app quits first, as Quit
  # does, and the uninstaller's exit code is its own (#2351)
  local apphome app quiet code=0
  apphome="$(mktemp -d)"
  LOCALAPPDATA="$(cygpath -w "$apphome")" "$dir/neopbx.exe" --hidden >"$apphome/out.log" 2>&1 &
  app=$!
  for _ in $(seq 1 60); do grep -rqs '"event":"start"' "$apphome/NeoPBX/logs" && break; sleep 1; done
  grep -rqs '"event":"start"' "$apphome/NeoPBX/logs" || { cat "$apphome/out.log" >&2; fail "the app did not start before the uninstall"; }
  sleep 5
  quiet="$(reg query "$uninstall_key" //v QuietUninstallString | sed -n 's/.*REG_SZ *//p' | tr -d '\r')"
  case "$quiet" in *'_?='*) ;; *) fail "the quiet uninstall does not run in place: $quiet" ;; esac
  # "C:\...\uninstall.exe" /S _?=C:\...: the program, then its arguments as Windows passes them
  local program="${quiet#\"}"
  program="${program%%\"*}"
  MSYS_NO_PATHCONV=1 "$(cygpath -u "$program")" /S "_?=${quiet##*_?=}" || code=$?
  [ "$code" = 0 ] || fail "the uninstall ended with $code"
  for _ in $(seq 1 60); do [ ! -e "$dir" ] && break; sleep 1; done
  [ ! -e "$dir" ] || fail "$dir is still there after uninstalling: $(ls "$dir" 2>&1)"
  if kill -0 "$app" 2>/dev/null; then fail "the app runs on after the uninstall"; fi
  [ "$(ask_windows "@(Get-Process -Name neopbx -ErrorAction SilentlyContinue).Count" | tr -d '\r\n ')" = 0 ] ||
    fail "a NeoPBX process runs on after the uninstall"
  printer_removed installer
  if reg query "$uninstall_key" >/dev/null 2>&1; then fail "Apps & features still lists NeoPBX"; fi
  echo "installer: installed, started and removed; the uninstall quit the running app first and ended with 0"

  # The MSI for every person, with a preset server, as an administrator
  # rolls it out.
  local code
  code="$(ask_windows "(Start-Process msiexec -ArgumentList '/i','$(cygpath -w "$msi")','/qn','SERVER=https://pbx.fernhill.example' -Wait -PassThru).ExitCode")"
  [ "${code//[$'\r\n ']/}" = 0 ] || fail "msiexec /i ended with $code"
  local program_files
  program_files="$(cygpath -u "$PROGRAMFILES")/NeoPBX"
  [ -f "$program_files/neopbx.exe" ] || fail "the MSI put no neopbx.exe in $program_files"
  [ "$(tr -d '\r\n' <"$program_files/package-kind")" = msi ] || fail "the MSI's package kind is not msi"
  runtime_beside "$program_files" MSI
  # The server where the app reads it at every start, for administrators only.
  local preset
  preset="$(reg query 'HKLM\SOFTWARE\NeoPBX' //v Server //reg:64 || true)"
  grep -q 'https://pbx.fernhill.example' <<<"$preset" || fail "the MSI did not keep the preset server: $preset"
  # The app reads it through the registry's API and takes it for the sign-in (#1900)
  start "$program_files/neopbx.exe" MSI '"event":"preset_server".*"from":"msi".*"taken":true'
  echo "MSI: the app took the administrator's server from the registry"
  # And the installer for one person stops while the MSI is there
  code=0
  MSYS_NO_PATHCONV=1 "$exe" /S || code=$?
  sleep 3
  [ "$code" = 3 ] || fail "the installer for one person ran next to the MSI: exit $code"
  [ ! -e "$local_app_data/Programs/NeoPBX/neopbx.exe" ] || fail "the installer for one person installed next to the MSI"
  echo "MSI: the installer for one person refuses to install next to it"
  # The MSI's update (P155a): the raised step works only in a folder it makes inside the install folder and
  # proves. A normal account cannot make that folder; one made for it all the same is refused.
  local nonce=0123456789abcdef0123456789abcdef pw program_win updates_win
  pw="Up-$RANDOM-$RANDOM-x9!"
  program_win="$(cygpath -w "$program_files")"
  updates_win="$program_win\\updates"
  # PowerShell, not net user: net asks Y/N for a password longer than 14 characters
  ask_windows "New-LocalUser -Name updnorm -Password (ConvertTo-SecureString '$pw' -AsPlainText -Force) -PasswordNeverExpires | Out-Null; Add-LocalGroupMember -Group 'Performance Log Users' -Member updnorm" >/dev/null
  # Runs PowerShell as the normal account (a scheduled task), and gives what it said
  as_normal() {
    local d=/c/Users/Public/neopbx-updnorm
    rm -rf "$d"
    mkdir -p "$d"
    printf '%s\r\n' "& { $1 } *>&1 | Out-File '$(cygpath -w "$d/out.txt")' -Encoding utf8" >"$d/run.ps1"
    MSYS_NO_PATHCONV=1 schtasks /create /tn neopbx-updnorm /tr "powershell -NoProfile -ExecutionPolicy Bypass -File $(cygpath -w "$d/run.ps1")" \
      /sc once /st 23:59 /ru updnorm /rp "$pw" /f >/dev/null
    MSYS_NO_PATHCONV=1 schtasks /run /tn neopbx-updnorm >/dev/null
    for _ in $(seq 1 90); do [ -s "$d/out.txt" ] && break; sleep 1; done
    sleep 1
    MSYS_NO_PATHCONV=1 schtasks /delete /tn neopbx-updnorm /f >/dev/null
    cat "$d/out.txt" 2>/dev/null || true
  }
  local tried
  tried="$(as_normal "try { New-Item -ItemType Directory -Force -Path '$updates_win\\$nonce' -ErrorAction Stop | Out-Null; 'made' } catch { 'refused' }")"
  grep -q refused <<<"$tried" || fail "a normal account made the raised step's folder in the install folder: $tried"
  echo "MSI: a normal account cannot make the raised step's folder"

  # The next version, with its list signed with this run's key (tool/fax_printer.sh), and a list signed
  # with another key. Windows Installer takes numeric X.Y.Z only (package_windows.sh), so for a release
  # candidate the installed DisplayVersion is the numeric base and the test upgrade moves to the next patch.
  local msi_version next next_msi source other_key
  msi_version="${version%%-*}"
  next="${msi_version%.*}.$((${msi_version##*.} + 1))"
  signed_packages "$next"
  unsigned "$program_files/neopbx.exe"
  next_msi="$(ls "$packages"/neopbx-desktop-"$next"-windows-"$arch".msi)"
  source="$(mktemp -d)"
  cp "$next_msi" "$source/"
  other_key="$(mktemp -d)"
  openssl genpkey -algorithm ed25519 -out "$other_key/key.pem"
  signed_list "$next" "$source/$(basename "$next_msi")" "$other_key/key.pem"
  # The raised step as the system's prompt starts it (the runner's account is an administrator without one)
  raised() {
    MSYS_NO_PATHCONV=1 "$program_files/neopbx-fax-printer.exe" update raised --source "$(cygpath -w "$source")" \
      --name "$(basename "$next_msi")" --version "$next" --app-pid "$$" --nonce "$1" --cancel "$(cygpath -w "$source/cancel")"
  }
  local code=0
  raised 1111111111111111111111111111111a || code=$?
  [ "$code" = 3 ] || fail "the raised step took a list signed with another key: $code"
  [ ! -e "$program_files/updates/1111111111111111111111111111111a" ] || fail "the refused package stayed in the raised step's folder"
  echo "MSI: the raised step refused a list signed with another key, and kept nothing"
  signed_list "$next" "$source/$(basename "$next_msi")"
  # The attack: the step's folder made beforehand and given to the normal account (its owner, its full control)
  ask_windows "New-Item -ItemType Directory -Force -Path '$updates_win\\$nonce' | Out-Null; & (Join-Path \$env:SystemRoot 'System32\\icacls.exe') '$updates_win\\$nonce' /setowner updnorm | Out-Null; & (Join-Path \$env:SystemRoot 'System32\\icacls.exe') '$updates_win\\$nonce' /grant 'updnorm:(OI)(CI)F' | Out-Null" >/dev/null
  code=0
  raised "$nonce" || code=$?
  [ "$code" = 6 ] || fail "the raised step used a folder made beforehand for a normal account: $code"
  [ ! -e "$program_files/updates/$nonce/$(basename "$next_msi")" ] || fail "the raised step copied the package into a folder it did not make"
  ask_windows "Remove-Item -Recurse -Force -LiteralPath '$updates_win\\$nonce'" >/dev/null
  # And the folder above, open to the normal account
  ask_windows "& (Join-Path \$env:SystemRoot 'System32\\icacls.exe') '$updates_win' /grant 'updnorm:(OI)(CI)M' | Out-Null" >/dev/null
  code=0
  raised 2222222222222222222222222222222b || code=$?
  [ "$code" = 6 ] || fail "the raised step worked in an updates folder a normal account may change: $code"
  ask_windows "Remove-Item -Recurse -Force -LiteralPath '$updates_win'" >/dev/null
  echo "MSI: the raised step refused a folder made beforehand for a normal account, and one the account may change"

  # The update itself, as the app runs it: from the app in the tray, through the helper, the system's
  # prompt (none for this account) and the raised step, to the next version and the app back in the tray
  local home pid winpid fax at result work
  home="$(mktemp -d)"
  LOCALAPPDATA="$(cygpath -w "$home")" APPDATA="$(cygpath -w "$home")" "$program_files/neopbx.exe" --hidden >"$home/out.log" 2>&1 &
  pid=$!
  started "$home/NeoPBX/logs" "$pid" "MSI app before the update" "$home/out.log"
  winpid="$(cat "/proc/$pid/winpid")"
  "$program_files/neopbx-fax-printer.exe" serve --port=18699 --secret=updatewaitupdatewaitupdatewait01 >/dev/null 2>&1 &
  fax=$!
  at="$(mktemp -d)"
  result="$(cygpath -w "$home")\\update-result"
  MSYS_NO_PATHCONV=1 "$program_files/neopbx-fax-printer.exe" update helper --kind msi --dir "$program_win" \
    --package "$(cygpath -w "$source/$(basename "$next_msi")")" --version "$next" --running "$version" --app-pid "$winpid" --result "$result" \
    --status "$(cygpath -w "$at/status")" --cancel "$(cygpath -w "$at/cancel")" --nonce "$nonce" --hidden >/dev/null 2>&1 &
  for _ in $(seq 1 120); do [ -s "$at/status" ] && break; sleep 1; done
  grep -q '^ready' "$at/status" 2>/dev/null || fail "the MSI's update did not start: $(cat "$at/status" 2>/dev/null)"
  work="$program_files/updates/$nonce"
  # The step's own folder, read back: owned by the administrators or the system, and nobody else may change it
  local folder
  folder="$(ask_windows "\$a = Get-Acl -LiteralPath '$(cygpath -w "$work")'; 'owner ' + \$a.GetOwner([Security.Principal.SecurityIdentifier]).Value; \$write = [Security.AccessControl.FileSystemRights]'WriteData, AppendData, WriteExtendedAttributes, DeleteSubdirectoriesAndFiles, WriteAttributes, Delete, ChangePermissions, TakeOwnership'; foreach (\$r in \$a.Access) { if (\$r.AccessControlType -eq 'Allow') { 'entry ' + \$r.IdentityReference.Translate([Security.Principal.SecurityIdentifier]).Value + ' ' + [int]((\$r.FileSystemRights -band \$write) -ne 0) } }" | tr -d '\r')"
  echo "$folder"
  grep -Eq '^owner (S-1-5-32-544|S-1-5-18)' <<<"$folder" || fail "the raised step's folder has another owner: $folder"
  grep -q '^entry ' <<<"$folder" || fail "the raised step's folder's entries were not read: $folder"
  local others
  others="$(grep -E '^entry ' <<<"$folder" | grep -Ev '^entry (S-1-5-32-544|S-1-5-18) ' || true)"
  if grep -q ' 1$' <<<"$others"; then
    fail "someone else may change the raised step's folder: $folder"
  fi
  # The MSI's version as Apps & features lists it: the next package carries the same program files, so
  # neopbx.exe's own version does not change
  installed() {
    ask_windows "@(Get-ItemProperty 'HKLM:\\SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\Uninstall\\*' | Where-Object { \$_.DisplayName -like 'NeoPBX*' } | ForEach-Object { \$_.DisplayVersion }) -join ','" | tr -d '\r\n '
  }
  [[ "$(installed)" == "$msi_version"* ]] || fail "Apps & features does not list the MSI's $msi_version: $(installed)"
  sleep 5
  [[ "$(installed)" == "$msi_version"* ]] || fail "the MSI's update did not wait for the running app: $(installed)"
  # The app quits for the update itself; here it ends as it would
  taskkill //F //PID "$winpid" >/dev/null 2>&1 || true
  sleep 5
  [[ "$(installed)" == "$msi_version"* ]] || fail "the MSI's update did not wait for the fax printer program: $(installed)"
  taskkill //F //IM neopbx-fax-printer.exe >/dev/null 2>&1 || true
  wait "$fax" 2>/dev/null || true
  for _ in $(seq 1 300); do [ -f "$work/result" ] && break; sleep 1; done
  [ -f "$work/result" ] || fail "the MSI's update left no result"
  grep -q "^ok $next" "$work/result" || fail "the MSI's update ended with: $(cat "$work/result")"
  [[ "$(installed)" == "$next"* ]] || fail "the MSI's update did not install $next: $(installed)"
  back_in_tray "$program_files" || fail "the app did not come back in the tray after the MSI's update"
  all_signed "$program_files" "the MSI's update left programs that are not the signed ones"
  echo "MSI: updated from an unsigned version to a signed one"
  # An upgrade without SERVER keeps the preset server (#1838)
  preset="$(reg query 'HKLM\SOFTWARE\NeoPBX' //v Server //reg:64 || true)"
  grep -q 'https://pbx.fernhill.example' <<<"$preset" || fail "the MSI's update lost the preset server: $preset"
  taskkill //F //IM neopbx.exe >/dev/null 2>&1 || true
  echo "MSI: a raised update from $version to $next, the app back in the tray, the preset server kept"
  ask_windows "Remove-LocalUser -Name updnorm -ErrorAction SilentlyContinue" >/dev/null || true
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

# The app's own update (docs/updates.md, "macOS") with the real helper, as the app calls it: to a next
# version that starts, to one that never gives a sign of life, and to a program that is not NeoPBX.
macos_update() {
  local app="$1" work next status cancel result pid old
  work="$(mktemp -d)"
  result="$HOME/Library/Application Support/org.neopbx.app/update-result"
  old="$(short_version "$app")"

  # An image with the app as version $1. $2, before it is signed: "hangs" gives it a program that runs and
  # shows no life, "crashes" one that ends in a crash at its start, "another" makes it an app that is not
  # NeoPBX.
  image() {
    rm -rf "$work/image"
    mkdir "$work/image"
    ditto "$app" "$work/image/NeoPBX.app"
    plutil -replace CFBundleShortVersionString -string "$1" "$work/image/NeoPBX.app/Contents/Info.plist"
    case "${2:-}" in
      hangs | crashes)
        local body='for (;;) sleep(60);'
        [ "$2" = hangs ] || body='abort();'
        printf '#include <stdlib.h>\n#include <unistd.h>\nint main(void) { %s }\n' "$body" >"$work/broken.c"
        cc -o "$work/image/NeoPBX.app/Contents/MacOS/NeoPBX" "$work/broken.c"
        ;;
      another)
        plutil -replace CFBundleIdentifier -string org.example.other "$work/image/NeoPBX.app/Contents/Info.plist"
        ;;
    esac
    codesign --force --deep --sign - "$work/image/NeoPBX.app"
    mkdir "$work/$1"
    bash tool/mac_image.sh "$work/image" "$work/$1/NeoPBX.dmg"
    signed_list "$1" "$work/$1/NeoPBX.dmg"
  }
  # The app's process, the oldest: a program it starts carries the app's name until it runs
  running() { pgrep -o -f "^$app/Contents/MacOS/NeoPBX" || true; }
  # Says what became of the app before the test fails with $1
  lost_app() {
    echo "processes: $(pgrep -fl "^$app/Contents/MacOS/" || echo none)" >&2
    tail -n 60 "$(dirname "$result")"/logs/* >&2 || true
    find "$HOME/Library/Logs/DiagnosticReports" -name 'NeoPBX*' -mmin -10 -exec head -c 6000 {} \; >&2 || true
    fail "$1"
  }
  # Starts the installed app as the Finder does and leaves its process in $pid.
  open_app() {
    open -n "$app"
    pid=""
    for _ in $(seq 1 60); do
      pid="$(running)"
      [ -z "$pid" ] || break
      sleep 1
    done
    [ -n "$pid" ] || fail "the installed app did not start"
    # Up to its first read of the result, which it does with the updater
    sleep 10
  }
  # Hands version $1 to the helper; its answer is in $said, its process in $helper.
  hand_over() {
    status="$work/status-$1" cancel="$work/cancel-$1" said=""
    rm -f "$status"
    "$app/Contents/MacOS/neopbx-fax-printer" update helper --kind dmg --dir "$app" --package "$work/$1/NeoPBX.dmg" \
      --version "$1" --running "$(short_version "$app")" --result "$result" --status "$status" --cancel "$cancel" --nonce ci --app-pid "$pid" \
      >"$work/helper-$1.log" 2>&1 &
    helper=$!
    for _ in $(seq 1 300); do
      [ ! -s "$status" ] || break
      sleep 1
    done
    said="$(cat "$status" 2>/dev/null || true)"
  }
  # Waits until the app's process $1 has ended; it is no child of this shell.
  gone_app() {
    local i
    for i in $(seq 1 40); do
      kill -0 "$1" 2>/dev/null || return 0
      sleep 0.5
    done
    lost_app "the app still ran $((i / 2)) seconds after Quit"
  }
  nothing_left() {
    local left
    left="$(find "$(dirname "$app")" -maxdepth 1 -name '.NeoPBX-*')"
    [ -z "$left" ] || fail "$1 left $left"
  }
  local said helper code

  image 90.0.1
  image 90.0.2 hangs
  image 90.0.3 another
  image 90.0.4 crashes

  open_app
  hand_over 90.0.1
  [ "$said" = ready ] || { cat "$work/helper-90.0.1.log" >&2; fail "the update was not taken: $said"; }
  [ "$(short_version "$app")" = "$old" ] || fail "the update replaced the app while it ran"
  echo "Quit to $pid: $(swift tool/quit_event.swift "$pid")"
  code=0; wait "$helper" || code=$?
  [ "$code" = 0 ] || { cat "$work/helper-90.0.1.log" >&2; fail "the update's helper ended with $code"; }
  [ "$(short_version "$app")" = 90.0.1 ] || fail "the update left version $(short_version "$app")"
  pid="$(running)"
  [ -n "$pid" ] || lost_app "the new version does not run"
  [ ! -e "$result" ] || fail "the new version did not take the result"
  codesign --verify --deep "$app" || fail "the updated app's signature does not hold"
  nothing_left "the update"
  echo "disk image: updated from $old to 90.0.1 by its own helper, and started"

  # The version that runs already, and an image its signed list does not name
  hand_over 90.0.1
  [ "$said" = "refused refused" ] || fail "the version that runs was offered again and answered with: $said"
  cp "$work/90.0.2/NeoPBX.dmg" "$work/whole.dmg"
  printf x >>"$work/90.0.2/NeoPBX.dmg"
  hand_over 90.0.2
  [ "$said" = "refused refused" ] || fail "an image the signed list does not name was answered with: $said"
  mv "$work/whole.dmg" "$work/90.0.2/NeoPBX.dmg"
  [ "$(running)" = "$pid" ] || lost_app "a refused update ended the app (process $pid before)"
  echo "disk image: the helper refused the version that runs and an image its signed list does not name"

  hand_over 90.0.3
  code=0; wait "$helper" || code=$?
  [ "$said" = "refused refused" ] || fail "an app that is not NeoPBX was answered with: $said"
  [ "$(running)" = "$pid" ] || lost_app "the refused update ended the app (process $pid before)"
  nothing_left "the refused update"
  echo "disk image: an app that is not NeoPBX was refused, the running one stayed"

  # The one from before comes back, says why, and runs on
  local broken what from why
  for broken in 90.0.4 90.0.2; do
    what=crashes
    [ "$broken" = 90.0.4 ] || what=hangs
    hand_over "$broken"
    [ "$said" = ready ] || { cat "$work/helper-$broken.log" >&2; fail "the version that $what was not taken: $said"; }
    echo "Quit to $pid: $(swift tool/quit_event.swift "$pid")"
    gone_app "$pid"
    from=$SECONDS
    code=0; wait "$helper" || code=$?
    [ "$code" = 1 ] || { cat "$work/helper-$broken.log" >&2; fail "the helper of the version that $what ended with $code"; }
    # A crash is noticed at once, only an app that hangs takes the whole 90 seconds
    [ "$what" = hangs ] || [ $((SECONDS - from)) -le 30 ] || fail "the old version waited $((SECONDS - from)) seconds after one that $what"
    [ "$(short_version "$app")" = 90.0.1 ] || fail "the version that $what left version $(short_version "$app")"
    for _ in $(seq 1 60); do
      pid="$(running)"
      [ -z "$pid" ] || [ -e "$result" ] || break
      sleep 1
    done
    [ -n "$pid" ] || lost_app "the version from before did not start again after one that $what"
    [ ! -e "$result" ] || fail "the version from before did not read why: $(cat "$result")"
    why="$(grep -rhs '"install_failed"' "$(dirname "$result")/logs" | grep "\"$broken\"" || true)"
    grep -q '"start"' <<<"$why" || fail "the version from before does not say that $broken did not start: $why"
    codesign --verify --deep "$app" || fail "the signature of the app that came back does not hold"
    nothing_left "the version that $what"
    echo "disk image: a version that $what at its start went, the one from before runs again $((SECONDS - from)) seconds after Quit"
    sleep 10
  done

  echo "Quit to $pid: $(swift tool/quit_event.swift "$pid")"
  for _ in $(seq 1 20); do
    [ -n "$(running)" ] || break
    sleep 1
  done
  [ -z "$(running)" ] || lost_app "the app still ran 20 seconds after Quit"
  rm -rf "$work"
}

short_version() { plutil -extract CFBundleShortVersionString raw -o - "$1/Contents/Info.plist"; }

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
  if "$app/Contents/MacOS/neopbx-fax-printer" release-build; then fail "a program with the test key passes as a release build"; fi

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

  macos_update "$app"

  # Removed as a person would: the app to the bin.
  rm -rf "$app"
  [ ! -e "$app" ] || fail "$app is still there"
  echo "disk image: installed, started and removed"
}

"$system"
