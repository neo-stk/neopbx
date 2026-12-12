#!/usr/bin/env bash
# Runs integration_test/fax_test.dart on Linux against a seeded NeoPBX server
# with the simulated Asterisk, which plays a sent fax page by page
# (docs/test-stack.md, "A simulated Asterisk"). Starts the server, stops it
# at the end. Expects an X display and a session keyring, as the CI job
# "desktop app (linux)" has. Usage, from the repository's root:
#
#   apps/mobile/tool/ci_desktop_fax.sh <bin dir with neopbx-server and devseed>
set -euo pipefail

bin="${1:?the folder with neopbx-server and devseed}"
repo_root="$(cd "$(dirname "$0")/../../.." && pwd)"
stack="desktop-app-fax"
cd "$repo_root"

up="$repo_root/.github/test-stack/up.sh"
STACK_SESSION_LIMIT=off "$up" start "$stack" "$bin" \
  NEOPBX_ASTERISK=on NEOPBX_ASTERISK_SIMULATED=on
trap '"$up" logs "$stack" | grep -v "^\[seed\]" | tail -n 40 || true; "$up" stop "$stack" || true' EXIT
url="$("$up" url "$stack")"
password="$(cat "$("$up" secrets "$stack")/e2e_password")"
if [ -n "${GITHUB_ACTIONS:-}" ]; then echo "::add-mask::$password"; fi

# The seed's main line is off: a fax to an outside number needs a line,
# which the owner turns on as an admin would.
jar="$(mktemp)"
trap '"$up" logs "$stack" | grep -v "^\[seed\]" | tail -n 40 || true; "$up" stop "$stack" || true; rm -f "$jar"' EXIT
csrf() { curl -sf -c "$jar" -b "$jar" "$url/api/auth/state" | python3 -c 'import json,sys;print(json.load(sys.stdin)["data"]["csrf_token"])'; }
token="$(csrf)"
python3 -c 'import json,sys;print(json.dumps({"username":"e2e_owner","password":sys.argv[1]}))' "$password" |
  curl -sf -c "$jar" -b "$jar" -H 'Content-Type: application/json' -H "X-CSRF-Token: $token" \
    --data-binary @- "$url/api/auth/login" >/dev/null
token="$(csrf)"
curl -sf -c "$jar" -b "$jar" -X PATCH -H 'Content-Type: application/json' -H "X-CSRF-Token: $token" \
  -d '{"enabled":true}' "$url/api/trunks/1" >/dev/null

# A new person's folders: the app starts signed out.
XDG_DATA_HOME="$(mktemp -d)" XDG_CONFIG_HOME="$(mktemp -d)" XDG_STATE_HOME="$(mktemp -d)"
export XDG_DATA_HOME XDG_CONFIG_HOME XDG_STATE_HOME

cd "$repo_root/apps/mobile"
# The API client is not in git; write it before the build (docs/mobile.md).
dart run tool/gen_api.dart
flutter test integration_test/fax_test.dart -d linux \
  --dart-define=NEOPBX_ALLOW_HTTP=true \
  --dart-define="NEOPBX_TEST_URL=$url" \
  --dart-define="NEOPBX_TEST_PASSWORD=$password"
