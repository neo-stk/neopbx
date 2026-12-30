#!/usr/bin/env bash
set -euo pipefail

out="${1:?the folder next to the program of the app}"
system="${2:?linux, windows or macos}"
app="$(cd "$(dirname "$0")/.." && pwd)"
server="$app/../../neopbx-server"
go="${GO:-go}"
mkdir -p "$out"
out="$(cd "$out" && pwd)"

build() {
  local goos="$1" goarch="$2" file="$3" ldflags='-s -w'
  # Windows: a program without a console, so starting it opens no window
  [ "$goos" = windows ] && ldflags='-s -w -H windowsgui'
  # The CI's package job only: a key for its own signed test update (never set for a release)
  if [ -n "${NEOPBX_TEST_RELEASE_KEY:-}" ]; then
    [[ "$NEOPBX_TEST_RELEASE_KEY" =~ ^[0-9a-f]{64}$ ]] || { echo "fax_printer.sh: NEOPBX_TEST_RELEASE_KEY is not a key" >&2; exit 2; }
    ldflags="$ldflags -X main.testReleaseKey=$NEOPBX_TEST_RELEASE_KEY"
  fi
  (cd "$server" && CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" "$go" build -trimpath -ldflags="$ldflags" \
    -o "$file" ./cmd/neopbx-fax-printer)
}

case "$system" in
  linux)
    case "$(uname -m)" in
      aarch64 | arm64) arch=arm64 ;;
      *) arch=amd64 ;;
    esac
    build linux "$arch" "$out/neopbx-fax-printer"
    ;;
  windows)
    # Its version details (company, product, version) come from a file the linker takes from the program's folder
    case "$(bash "$app/tool/windows_arch.sh")" in arm64) arch=arm64 ;; *) arch=amd64 ;; esac
    details="$server/cmd/neopbx-fax-printer/version_windows_$arch.syso"
    trap 'rm -f "$details"' EXIT
    (cd "$server" && "$go" run ./cmd/winversion -version "${NEOPBX_VERSION:-0.0.0}" -description "NeoPBX Fax" \
      -name neopbx-fax-printer.exe -arch "$arch" -out "$details")
    build windows "$arch" "$out/neopbx-fax-printer.exe"
    ;;
  macos)
    work="$(mktemp -d)"
    trap 'rm -rf "$work"' EXIT
    build darwin arm64 "$work/arm64"
    build darwin amd64 "$work/amd64"
    lipo -create -output "$out/neopbx-fax-printer" "$work/arm64" "$work/amd64"
    ;;
  *) echo "fax_printer.sh: no printer for $system" >&2; exit 2 ;;
esac

icons="$out/fax-printer-icons"
mkdir -p "$icons"
cp "$app/tool/fax_printer_icon_48.png" "$icons/48x48.png"
cp "$app/macos/Runner/Assets.xcassets/AppIcon.appiconset/app_icon_128.png" "$icons/128x128.png"
cp "$app/macos/Runner/Assets.xcassets/AppIcon.appiconset/app_icon_512.png" "$icons/512x512.png"
