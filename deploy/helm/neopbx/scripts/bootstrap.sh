# Run inside the server container as its startup probe. Keep the existing
# health check's configuration gate and provision only an empty database.
set -eu
/usr/local/bin/neopbx-health
base="http://127.0.0.1:${NEOPBX_PORT}/api"
umask 077
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
wget -qS -T 4 -O "$scratch/state" "$base/auth/state" 2>"$scratch/headers"
if grep -q '"setup_needed":false' "$scratch/state"; then
    exit 0
fi
grep -q '"setup_needed":true' "$scratch/state"
if [ ! -r /etc/neopbx/owner/password ]; then
    echo "First-run setup needs the owner password Secret." >&2
    exit 1
fi
password=$(cat /etc/neopbx/owner/password)
case "$password" in
    *[!0-9a-fA-F]*) password='' ;;
esac
if [ "${#password}" -lt 24 ]; then
    echo "First-run setup needs a password of at least 24 hex characters." >&2
    exit 1
fi
csrf=$(sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p' "$scratch/state")
cookie=$(sed -n 's/^[[:space:]]*[Ss]et-[Cc]ookie: \(neopbx_csrf=[^;]*\);.*/\1/p' "$scratch/headers")
test -n "$csrf"
test -n "$cookie"
printf '{"username":"%s","password":"%s","setup_code":"%s"}' "$OWNER_USERNAME" "$password" "$password" >"$scratch/setup"
if ! wget -q -T 10 -O /dev/null --header="Content-Type: application/json" \
    --header="X-CSRF-Token: $csrf" --header="Cookie: $cookie" \
    --post-file="$scratch/setup" "$base/setup"; then
    echo "NeoPBX refused the first-run setup request." >&2
    exit 1
fi
