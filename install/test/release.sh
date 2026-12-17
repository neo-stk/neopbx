#!/bin/bash
#
# Tests of the installer's release check: a SHA256SUMS signed with a key
# made here passes, a changed one or another key's signature fails, and a
# file that does not match its line fails. Needs openssl; no network, no
# root. CI runs it with the other install tests.
#
#   install/test/release.sh

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
install=$(cd "$here/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# shellcheck source=install/install.sh
. "$install/install.sh"
set +e

check() {
	local what=$1 want=$2 got=$3
	if [ "$want" = "$got" ]; then
		printf 'ok   %s\n' "$what"
	else
		printf 'FAIL %s\n  want: %s\n  got:  %s\n' "$what" "$want" "$got"
		failures=$((failures + 1))
	fi
}

openssl genpkey -algorithm ed25519 -out "$work/key.pem" 2>/dev/null
openssl pkey -in "$work/key.pem" -pubout -out "$work/pub.pem"
openssl genpkey -algorithm ed25519 -out "$work/other.pem" 2>/dev/null
mkdir "$work/rel"
printf 'services: {}\n' >"$work/rel/compose.yml"
(cd "$work/rel" && sha256sum compose.yml >SHA256SUMS)
openssl pkeyutl -sign -inkey "$work/key.pem" -rawin -in "$work/rel/SHA256SUMS" -out "$work/rel/SHA256SUMS.sig"

verify_sums "$work/rel" "$work/pub.pem"
check "a SHA256SUMS signed with the release key checks" 0 $?
check_sum "$work/rel" compose.yml
check "a file that matches its line checks" 0 $?
check_sum "$work/rel" neopbx.sh
check "a file SHA256SUMS does not name fails" 1 $?

printf 'services: {x: 1}\n' >"$work/rel/compose.yml"
check_sum "$work/rel" compose.yml
check "a changed file fails" 1 $?

cp "$work/rel/SHA256SUMS" "$work/sums"
printf '%s  neopbx.sh\n' "$(printf x | sha256sum | cut -d' ' -f1)" >>"$work/rel/SHA256SUMS"
verify_sums "$work/rel" "$work/pub.pem"
check "a changed SHA256SUMS fails" 1 $?
cp "$work/sums" "$work/rel/SHA256SUMS"

openssl pkeyutl -sign -inkey "$work/other.pem" -rawin -in "$work/rel/SHA256SUMS" -out "$work/rel/SHA256SUMS.sig"
verify_sums "$work/rel" "$work/pub.pem"
check "another key's signature fails" 1 $?

# The installer carries the key the server checks updates with
want=$(grep -v '^#' "$install/../neopbx-server/updater/release-key.pub" | sed '/^$/d')
check "install.sh carries the server's release key" "$want" "$RELEASE_KEY"

# Without a key a release is refused, and says so
out=$( (RELEASE_KEY="" NATIVE=false RELEASE=1.0.0 install_release) 2>&1)
check "without a release key a release is refused" 1 "$(grep -c 'no release key yet' <<<"$out")"

# The release's compose.yml names the server's and Asterisk's images by
# digest (#121): pin-digests.sh writes them into the tags' defaults
cp "$install/compose.yml" "$work/compose.yml"
sd=sha256:$(printf server | sha256sum | cut -d' ' -f1)
ad=sha256:$(printf asterisk | sha256sum | cut -d' ' -f1)
PIN_SERVER_DIGEST=$sd PIN_ASTERISK_DIGEST=$ad bash "$install/pin-digests.sh" "$work/compose.yml"
check "pin-digests names both images by digest in their tags' defaults" "1 1" \
	"$(grep -c "\${SERVER_TAG:-[^}@]*@$sd}" "$work/compose.yml") $(grep -c "\${ASTERISK_TAG:-[^}@]*@$ad}" "$work/compose.yml")"
if command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1; then
	refs() { (cd "$work" && env "$@" docker compose -f compose.yml --env-file /dev/null config 2>/dev/null | sed -n 's/^ *image: //p' | sort -u); }
	out=$(refs)
	check "compose takes the release's images by tag and digest" "yes yes" \
		"$(grep -q "neopbx:[^@]*@$sd\$" <<<"$out" && echo yes || echo no) $(grep -q "neopbx-asterisk:[^@]*@$ad\$" <<<"$out" && echo yes || echo no)"
	check "a tag set replaces the default whole, digest and all" "ghcr.io/neodeskapp/neopbx:dev" \
		"$(refs SERVER_TAG=dev | grep 'neopbx:')"
fi
out=$(PIN_SERVER_DIGEST=$sd PIN_ASTERISK_DIGEST=$ad bash "$install/pin-digests.sh" "$work/compose.yml" 2>&1)
check "a compose.yml pinned already is refused" "1 yes" "$? $(grep -q 'pinned already' <<<"$out" && echo yes || echo no)"
cp "$install/compose.yml" "$work/compose.yml"
out=$(PIN_SERVER_DIGEST=latest PIN_ASTERISK_DIGEST=$ad bash "$install/pin-digests.sh" "$work/compose.yml" 2>&1)
check "a digest that is no sha256 is refused" "1 yes" "$? $(grep -q 'not sha256' <<<"$out" && echo yes || echo no)"

# release-images.sh takes the server's image only when both platforms were
# built from the release tag's commit, and Asterisk's when it is there
fake=$work/imagetools
cat >"$fake" <<'EOF'
#!/bin/bash
ref=$1
if [ "${2:-}" = --format ]; then
	case "$ref" in
	*/neopbx:*) printf '{"linux/amd64":{"config":{"Labels":{"org.opencontainers.image.revision":"%s"}}},"linux/arm64":{"config":{"Labels":{"org.opencontainers.image.revision":"%s"}}}}\n' "$FAKE_AMD" "$FAKE_ARM" ;;
	esac
	exit 0
fi
case "$ref" in
*/neopbx:*) [ -n "$FAKE_SERVER" ] && printf 'Name: %s\nMediaType: x\nDigest:    %s\n' "$ref" "$FAKE_SERVER" || { echo "ERROR: $ref: not found" >&2; exit 1; } ;;
*/neopbx-asterisk:*) printf 'Name: %s\nDigest:    %s\n' "$ref" "$ad" ;;
esac
EOF
chmod +x "$fake"
c=0123456789abcdef0123456789abcdef01234567
ri() { IMAGETOOLS=$fake WAIT_SECONDS=0 ad=$ad "$@" bash "$install/release-images.sh" "$install/compose.yml" "$c" 2>&1; }
check "images built from the tag's commit give both digests" "server=$sd asterisk=$ad" \
	"$(ri env FAKE_SERVER="$sd" FAKE_AMD=$c FAKE_ARM=$c | xargs)"
out=$(ri env FAKE_SERVER="$sd" FAKE_AMD=$c FAKE_ARM=fedcba9876)
check "an arm64 image from another commit stops the release and names it" "1 yes" \
	"$? $(grep -q 'linux/arm64 was built from fedcba9876' <<<"$out" && echo yes || echo no)"
out=$(ri env FAKE_SERVER="" FAKE_AMD=$c FAKE_ARM=$c)
check "a missing image stops with what the registry said" "1 yes" \
	"$? $(grep -q 'not found' <<<"$out" && echo yes || echo no)"

# The workflow's step pins, runs (no condition), and comes before Sign
wf=$install/../.github/workflows/release.yml
order=$(python3 - "$wf" <<'PY'
import re, sys
text = open(sys.argv[1]).read()
job = text[text.index("\n  publish:\n"):]
nxt = re.search(r"\n  [a-z-]+:\n", job[1:])
job = job[:nxt.start() + 1] if nxt else job
steps = re.split(r"\n      - ", job)[1:]
def runs(step, cmd):
    lines = [l.strip() for l in step.splitlines()]
    return not any(l.startswith("if:") for l in lines) and cmd in lines
pin = [i for i, s in enumerate(steps) if runs(s, "install/pin-digests.sh dist/compose.yml")]
sign = [i for i, s in enumerate(steps) if s.startswith("name: Sign\n")]
print("yes" if len(pin) == 1 and len(sign) == 1 and pin[0] < sign[0] else "no")
PY
)
check "release.yml runs pin-digests in a step before Sign" yes "$order"

# The VM image the release ships (#821): vm-release builds and boots it
# without a secret, publish takes exactly its files, makes the bundle and
# both land in dist before Sign; publish waits for the update test too
vm=$(python3 - "$wf" "$install/../.github/workflows/vm-release.yml" <<'PY'
import re, sys
text = open(sys.argv[1]).read()
def job(name):
    body = text[text.index("\n  %s:\n" % name):]
    nxt = re.search(r"\n  [a-z-]+:\n", body[1:])
    return body[:nxt.start() + 1] if nxt else body
vmr, pub = job("vm-release"), job("publish")
needs = re.search(r"needs: \[([^]]*)\]", pub).group(1).replace(" ", "").split(",")
steps = re.split(r"\n      - ", pub)[1:]
def runs(step, cmd):
    lines = [l.strip() for l in step.splitlines()]
    return not any(l.startswith("if:") for l in lines) and any(cmd in l for l in lines)
vm = [i for i, s in enumerate(steps) if runs(s, 'appliance/bundle.sh --from vm-release/layout') and 'if [ -z "$SUMS" ] || [ "$got" != "$SUMS" ]; then' in s]
sign = [i for i, s in enumerate(steps) if s.startswith("name: Sign\n")]
called = open(sys.argv[2]).read()
print(" ".join([
    "uses" if "uses: ./.github/workflows/vm-release.yml" in vmr and "if:" not in vmr and "build" in vmr and "binary-from: artifact" in vmr else "no-uses",
    "needs" if {"vm-release", "vm-image"} <= set(needs) else "no-needs",
    "order" if len(vm) == 1 and len(sign) == 1 and vm[0] < sign[0] else "no-order",
    "nosecret" if "secrets." not in called and "secrets." not in vmr else "secret",
]))
PY
)
check "vm-release runs after build on its binary, publish needs it and the update test, checks its files and bundles them before Sign, no secret in vm-release" \
	"uses needs order nosecret" "$vm"

[ "$failures" -eq 0 ] || { printf '%d failed\n' "$failures"; exit 1; }
printf 'all passed\n'
