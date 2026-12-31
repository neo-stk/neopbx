#!/usr/bin/env bash
# Signs the disk image tool/package_macos.sh made, and checks it (docs/updates.md, "macOS"). Runs on a
# macOS runner, with the system's bash 3.2; as scripts/macos_codesign.sh of neodesk-client.
#
#   mac_sign.sh keychain          imports MACOS_P12_BASE64 with MACOS_P12_PASSWORD into a keychain of its own
#                                 and checks that MACOS_CODESIGN_IDENTITY is our team's Developer ID in it
#   mac_sign.sh image IN OUT      takes the app out of the disk image IN, signs every program in it from the
#                                 inside out with the hardened runtime, has it notarised and stapled, and the
#                                 same for the new disk image OUT
#   mac_sign.sh verify IMAGE      signatures, team, hardened runtime, rights, both processors, Gatekeeper's
#                                 verdict and the stapled ticket, of the image and the app in it
#   mac_sign.sh cleanup           deletes the keychain and the notary key
#
# Without MACOS_CODESIGN_IDENTITY it signs for this computer only (ad hoc): everything but Apple's part,
# for a dry run. Nothing here prints a secret.
set -euo pipefail

# The team every release is signed by. The app's updater takes no other (lib/features/desktop/updates).
TEAM=8ZANF9LQ39
IDENTIFIER=org.neopbx.app

cd "$(dirname "$0")/.."
TMP="${RUNNER_TEMP:-${TMPDIR:-/tmp}}"
KEYCHAIN="$TMP/neopbx-signing.keychain-db"
NOTARY_KEY="$TMP/neopbx-notary-key.json"
NOTARY_MAX_WAIT="${NOTARY_MAX_WAIT:-3600}"
RIGHTS="$PWD/macos/Runner/Release.entitlements"
identity="${MACOS_CODESIGN_IDENTITY:-}"

fail() { echo "::error::mac_sign.sh: $*" >&2; exit 1; }

# An argument for `security -i`, which reads its commands from stdin: no password stands on a command line,
# where every process of the computer could read it
quoted() { printf '"%s"' "$(printf '%s' "$1" | sed 's/[\\"]/\\&/g')"; }

keychain() {
  : "${MACOS_P12_BASE64:?}" "${MACOS_P12_PASSWORD:?}" "${MACOS_CODESIGN_IDENTITY:?}"
  local p12 pass line
  p12="$(mktemp "$TMP/cert.XXXXXX")"
  printf '%s' "$MACOS_P12_BASE64" | base64 --decode >"$p12"
  pass="$(uuidgen)"
  echo "::add-mask::$pass"
  rm -f "$KEYCHAIN"
  security -i <<<"create-keychain -p $pass $(quoted "$KEYCHAIN")"
  security set-keychain-settings -lut 21600 "$KEYCHAIN"
  security -i <<<"unlock-keychain -p $pass $(quoted "$KEYCHAIN")"
  security -i >/dev/null <<<"import $(quoted "$p12") -k $(quoted "$KEYCHAIN") -f pkcs12 -P $(quoted "$MACOS_P12_PASSWORD") -T /usr/bin/codesign -T /usr/bin/security" || true
  rm -f "$p12"
  security find-certificate "$KEYCHAIN" >/dev/null 2>&1 || fail "MACOS_P12_BASE64 could not be imported with MACOS_P12_PASSWORD"
  security -i >/dev/null <<<"set-key-partition-list -S apple-tool:,apple: -s -k $pass $(quoted "$KEYCHAIN")"
  # shellcheck disable=SC2046 # one argument for each keychain
  security list-keychains -d user -s "$KEYCHAIN" $(security list-keychains -d user | tr -d '"')
  line="$(security find-identity -v -p codesigning "$KEYCHAIN" | grep -iF -- "$identity" | head -n 1 || true)"
  case "$line" in
    *"\"Developer ID Application: "*"($TEAM)\""*) echo "signing as team $TEAM" ;;
    '') fail "MACOS_CODESIGN_IDENTITY names no valid identity of the certificate" ;;
    *) fail "MACOS_CODESIGN_IDENTITY is no Developer ID Application identity of team $TEAM" ;;
  esac
}

# codesign with the identity, tried again: the timestamp server fails now and then
sign() {
  local try
  if [ -z "$identity" ]; then
    codesign --force -s - "$@" || fail "codesign failed for ${*: -1}"
    return
  fi
  for try in 1 2 3; do
    codesign --force --timestamp --keychain "$KEYCHAIN" -s "$identity" "$@" && return 0
    echo "codesign failed (try $try of 3)" >&2
    sleep $((try * 15))
  done
  fail "codesign failed for ${*: -1}"
}

is_program() { case "$(file -b "$1")" in *Mach-O*) return 0 ;; esac; return 1; }

# Every file below $1, the deepest first
deepest_first() { find "$1" -type f | awk -F/ '{ print NF "\t" $0 }' | sort -rn | cut -f2-; }

sign_app() {
  local app="$1" main="$1/Contents/MacOS/NeoPBX" rights="$RIGHTS" f b
  if [ -z "$identity" ]; then
    # Signed ad hoc the app's libraries have no team, and the hardened runtime would refuse them
    rights="$TMP/ad-hoc.entitlements"
    cp "$RIGHTS" "$rights"
    /usr/libexec/PlistBuddy -c 'Add :com.apple.security.cs.disable-library-validation bool true' "$rights"
  fi
  while IFS= read -r f; do
    if [ "$f" = "$main" ] || ! is_program "$f"; then continue; fi
    case "$f" in
      "$app/Contents/MacOS/"*) sign --options runtime --identifier "$IDENTIFIER.$(basename "$f")" "$f" ;;
      *) sign --options runtime "$f" ;;
    esac
  done < <(deepest_first "$app")
  while IFS= read -r b; do
    case "$b" in
      *.framework | *.app | *.xpc | *.appex) ;;
      *) [ -f "$b/Contents/Info.plist" ] || continue ;;
    esac
    sign --options runtime "$b"
  done < <(find "$app/Contents" -depth -type d \( -name '*.framework' -o -name '*.app' -o -name '*.xpc' -o -name '*.appex' \
    -o -name '*.bundle' -o -name '*.plugin' \))
  # Last, with its rights: Xcode's own carry get-task-allow, which Apple refuses
  sign --options runtime --entitlements "$rights" "$app"
  codesign --verify --deep --strict --verbose=2 "$app"
}

notary_key() {
  [ -s "$NOTARY_KEY" ] && return 0
  : "${MACOS_NOTARIZE_JSON:?}"
  (umask 077 && python3 -I - "$NOTARY_KEY" <<'PY'
import base64, binascii, json, os, sys
raw = os.environ["MACOS_NOTARIZE_JSON"].strip()
try:
    key = json.loads(raw)
except ValueError:
    try:
        key = json.loads(base64.b64decode(raw))
    except (ValueError, binascii.Error):
        sys.exit("::error::MACOS_NOTARIZE_JSON is neither rcodesign's key as JSON nor that in base64")
missing = [k for k in ("issuer_id", "key_id", "private_key") if not key.get(k)]
if missing:
    sys.exit("::error::MACOS_NOTARIZE_JSON lacks " + ", ".join(missing))
for value in [key["issuer_id"], key["key_id"]] + [l.strip() for l in key["private_key"].splitlines() if len(l.strip()) > 8 and l[0] != "-"]:
    print("::add-mask::" + value)
with open(sys.argv[1], "w", encoding="utf-8") as f:
    json.dump(key, f)
PY
  )
}

# Sends an app or an image to Apple, waits for the answer and staples the ticket to it
notarize() {
  local path="$1" log id status try start left
  [ -n "$identity" ] || return 0
  command -v rcodesign >/dev/null || fail "rcodesign is not installed"
  notary_key
  log="$(mktemp "$TMP/notary.XXXXXX")"
  start="$(date +%s)"
  # An upload that fails never ends as a submission: the file is sent again as a new one
  for try in 1 2 3; do
    status=0
    rcodesign notary-submit --api-key-file "$NOTARY_KEY" --wait --max-wait-seconds "$NOTARY_MAX_WAIT" "$path" 2>&1 |
      tee "$log" || status=$?
    if [ "$status" -eq 0 ] || [ "$try" = 3 ] || ! grep -q 's3 upload error' "$log"; then break; fi
    sleep $((try * 30))
  done
  id="$(sed -n 's/.*submission ID: \([0-9a-fA-F-]\{36\}\).*/\1/p' "$log" | head -n 1)"
  # Apple goes on with it when only asking for the answer failed
  for try in 1 2 3 4 5; do
    if [ "$status" -eq 0 ] || [ -z "$id" ] || ! grep -q 'error sending request' "$log"; then break; fi
    left=$((NOTARY_MAX_WAIT - ($(date +%s) - start)))
    [ "$left" -gt 0 ] || break
    sleep 20
    status=0
    rcodesign notary-wait --api-key-file "$NOTARY_KEY" --max-wait-seconds "$left" "$id" 2>&1 | tee "$log" || status=$?
  done
  if [ "$status" -ne 0 ]; then
    [ -z "$id" ] || rcodesign notary-log --api-key-file "$NOTARY_KEY" "$id" || true
    fail "Apple did not notarise $(basename "$path") (submission ${id:-none}); its log, if there is one, is above"
  fi
  # The ticket can take a moment to reach the servers stapler asks
  for try in 1 2 3 4 5 6; do
    if xcrun stapler staple "$path"; then
      xcrun stapler validate "$path"
      return 0
    fi
    sleep $((try * 20))
  done
  fail "no ticket for $(basename "$path") (submission $id)"
}

attach() { hdiutil attach -nobrowse -readonly -noautoopen -mountpoint "$2" "$1" >/dev/null; }

image() {
  local in="$1" out="$2" work
  [ -f "$in" ] || fail "no disk image $in"
  work="$(mktemp -d "$TMP/sign.XXXXXX")"
  mkdir "$work/in" "$work/image"
  attach "$in" "$work/in"
  ditto "$work/in/NeoPBX.app" "$work/image/NeoPBX.app"
  hdiutil detach "$work/in" -force >/dev/null
  sign_app "$work/image/NeoPBX.app"
  notarize "$work/image/NeoPBX.app"
  bash tool/mac_image.sh "$work/image" "$out"
  sign "$out"
  notarize "$out"
  rm -rf "$work"
}

# One signature: our team with a secure timestamp, or ad hoc in a dry run
check_signature() {
  local about
  about="$(codesign -dvv "$1" 2>&1)" || fail "$2 is not signed"
  if [ -z "$identity" ]; then
    grep -q '^Signature=adhoc' <<<"$about" || fail "$2: not signed ad hoc"
  else
    grep -q "^TeamIdentifier=$TEAM\$" <<<"$about" || fail "$2: not signed by team $TEAM"
    grep -q '^Authority=Developer ID Application: ' <<<"$about" || fail "$2: no Developer ID Application certificate"
    grep -q '^Timestamp=' <<<"$about" || fail "$2: no secure timestamp"
  fi
  [ "$3" != runtime ] || grep -q '^CodeDirectory.*flags=.*runtime' <<<"$about" || fail "$2: no hardened runtime"
}

verify() {
  local dmg="$1" at app f n=0 rights
  codesign --verify --strict --verbose=2 "$dmg" || fail "$dmg: the signature does not verify"
  check_signature "$dmg" "$(basename "$dmg")" image
  at="$(mktemp -d "$TMP/look.XXXXXX")"
  attach "$dmg" "$at"
  # shellcheck disable=SC2064 # the folder of now
  trap "hdiutil detach '$at' -force >/dev/null 2>&1 || true" EXIT
  app="$at/NeoPBX.app"
  codesign --verify --deep --strict --verbose=2 "$app" || fail "the app's signature does not verify"
  [ "$(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$app/Contents/Info.plist")" = "$IDENTIFIER" ] || fail "not the app $IDENTIFIER"
  while IFS= read -r f; do
    is_program "$f" || continue
    n=$((n + 1))
    check_signature "$f" "${f#"$app/"}" runtime
    lipo "$f" -verify_arch arm64 x86_64 || fail "${f#"$app/"} is not for both processors"
  done < <(deepest_first "$app")
  [ "$n" -gt 3 ] || fail "only $n programs in the app"
  echo "$n programs, each signed, with the hardened runtime, for Apple silicon and Intel"
  rights="$(codesign -d --entitlements - --xml "$app" 2>/dev/null)"
  case "$rights" in
    *get-task-allow*) fail "the app carries get-task-allow" ;;
    *com.apple.security.device.audio-input*) ;;
    *) fail "the app has no right to the microphone" ;;
  esac
  if [ -n "$identity" ]; then
    case "$rights" in *disable-library-validation*) fail "the app would load libraries of others" ;; esac
    spctl --global-enable 2>/dev/null || sudo spctl --global-enable 2>/dev/null || true
    spctl -a -t exec -vv "$app" 2>&1 | tee "$TMP/verdict"
    grep -q '^source=Notarized Developer ID' "$TMP/verdict" || fail "Gatekeeper does not take the app"
    spctl -a -t open --context context:primary-signature -vv "$dmg" 2>&1 | tee "$TMP/verdict"
    grep -q '^source=Notarized Developer ID' "$TMP/verdict" || fail "Gatekeeper does not take the image"
    xcrun stapler validate "$app" || fail "no ticket stapled to the app"
    xcrun stapler validate "$dmg" || fail "no ticket stapled to the image"
  fi
}

cleanup() {
  # shellcheck disable=SC2046 # one argument for each keychain
  security list-keychains -d user -s $(security list-keychains -d user | tr -d '" ' | grep -vF "/$(basename "$KEYCHAIN")") || true
  security delete-keychain "$KEYCHAIN" 2>/dev/null || true
  rm -f "$KEYCHAIN" "$NOTARY_KEY"
}

case "${1:-}" in
  keychain | cleanup) "$1" ;;
  image) image "${2:?the disk image}" "${3:?the new one}" ;;
  verify) verify "${2:?the disk image}" ;;
  *) sed -n '2,20p' "$0" >&2; exit 2 ;;
esac
