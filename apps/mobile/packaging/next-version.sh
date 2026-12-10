#!/usr/bin/env bash
# Copies a release build and gives the copy another version, for the
# update step of the package tests (packaging/*/test.sh): the next package
# installs over the first as a newer version would.
#
#   packaging/next-version.sh BUILD COPY VERSION
#
# BUILD is a release folder (Linux, Windows) or NeoPBX.app (macOS).
set -euo pipefail

from=$1 to=$2 version=$3
rm -rf "$to"
cp -R "$from" "$to"
if [ -f "$to/Contents/Info.plist" ]; then
  /usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString $version" "$to/Contents/Info.plist"
  json="$to/Contents/Frameworks/App.framework/Resources/flutter_assets/version.json"
else
  json="$to/data/flutter_assets/version.json"
fi
# Flutter writes version.json only on Linux; the package tests read the
# version from it everywhere, so a copy without one gets it.
if [ -f "$json" ]; then
  sed -i.bak "s/\"version\":\"[^\"]*\"/\"version\":\"$version\"/" "$json"
  rm -f "$json.bak"
else
  mkdir -p "$(dirname "$json")"
  printf '{"app_name":"neopbx","version":"%s","package_name":"neopbx"}\n' "$version" >"$json"
fi
