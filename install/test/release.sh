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
	check "a tag set replaces the default whole, digest and all" "ghcr.io/neo-stk/neopbx:dev" \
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

# release-tarballs.sh saves both images for both architectures by the
# digests compose.yml names, under their tags, and checks each tarball's
# image against the pinned index before it counts (#2332)
cp "$install/compose.yml" "$work/compose.yml"
PIN_SERVER_DIGEST=$sd PIN_ASTERISK_DIGEST=$ad bash "$install/pin-digests.sh" "$work/compose.yml"
# The fake copier writes a docker-archive: manifest.json and a config
# whose bytes name the source and architecture (FAKE_CONFIG changes it,
# FAKE_TAG the tag, FAKE_EMPTY leaves the file empty)
cat >"$work/skopeo" <<'EOF'
#!/bin/bash
# copy --quiet --override-os linux --override-arch ARCH docker://SRC docker-archive:PATH:REF
printf '%s\n' "$*" >>"$FAKE_LOG"
[ -z "${FAKE_FAIL:-}" ] || [[ $* != *"$FAKE_FAIL"* ]] || { echo "manifest unknown" >&2; exit 1; }
arch=$6 src=${7#docker://} dest=${8#docker-archive:}
path=${dest%%:*} ref=${dest#*:}
if [ -n "${FAKE_EMPTY:-}" ] && [[ $* == *"$FAKE_EMPTY"* ]]; then : >"$path"; exit 0; fi
[ -z "${FAKE_TAG:-}" ] || [[ $* != *"$FAKE_TAG"* ]] || ref=$ref-other
d=$(mktemp -d)
config="config of ${src%@*} for $arch"
[ -z "${FAKE_CONFIG:-}" ] || [[ $* != *"$FAKE_CONFIG"* ]] || config="another image"
printf '%s' "$config" >"$d/config.json"
printf '[{"Config":"config.json","RepoTags":["%s"],"Layers":[]}]' "$ref" >"$d/manifest.json"
tar -cf "$path" -C "$d" manifest.json config.json
rm -rf "$d"
EOF
# The fake registry: the index names a manifest per architecture, and each
# manifest the config the fake copier writes for it
cat >"$work/imagetools-raw" <<'EOF'
#!/bin/bash
[ "$1" = --raw ] || exit 2
ref=$2 repo=${2%@*}
case "$ref" in
*@sha256:*-amd64 | *@sha256:*-arm64)
	arch=${ref##*-}
	printf '{"config":{"digest":"sha256:%s"}}\n' "$(printf '%s' "config of $repo for $arch" | sha256sum | cut -d' ' -f1)"
	;;
*)
	printf '{"manifests":[{"digest":"%s-amd64","platform":{"os":"linux","architecture":"amd64"}},{"digest":"%s-arm64","platform":{"os":"linux","architecture":"arm64"}}]}\n' "${ref#*@}" "${ref#*@}"
	;;
esac
EOF
chmod +x "$work/skopeo" "$work/imagetools-raw"
rt() {
	local out=$work/out-$RANDOM
	mkdir "$out"
	FAKE_LOG=$work/skopeo.log SKOPEO=$work/skopeo IMAGETOOLS=$work/imagetools-raw \
		bash "$install/release-tarballs.sh" "$work/compose.yml" "$out" 2>&1
	echo "exit $?"
	printf 'files:'
	(cd "$out" && printf ' %s' *)
	echo
}
: >"$work/skopeo.log"
out=$(rt)
check "release-tarballs.sh writes one checked tarball per image and architecture" \
	"exit 0|files: neopbx-asterisk-image-linux-amd64.tar.gz neopbx-asterisk-image-linux-arm64.tar.gz neopbx-image-linux-amd64.tar.gz neopbx-image-linux-arm64.tar.gz" \
	"$(grep '^exit' <<<"$out")|$(grep '^files:' <<<"$out")"
check "each is copied by the pinned digest for its architecture, under the image's tag" "1 1 1 1" \
	"$(grep -c "override-arch amd64 docker://ghcr.io/neo-stk/neopbx@$sd docker-archive:[^ ]*neopbx-image-linux-amd64.tar:ghcr.io/neo-stk/neopbx:[0-9A-Za-z.-]*\$" "$work/skopeo.log") $(grep -c "override-arch arm64 docker://ghcr.io/neo-stk/neopbx@$sd .*:ghcr.io/neo-stk/neopbx:[0-9A-Za-z.-]*\$" "$work/skopeo.log") $(grep -c "override-arch amd64 docker://ghcr.io/neo-stk/neopbx-asterisk@$ad " "$work/skopeo.log") $(grep -c "override-arch arm64 docker://ghcr.io/neo-stk/neopbx-asterisk@$ad " "$work/skopeo.log")"
out=$(FAKE_CONFIG="arm64 docker://ghcr.io/neo-stk/neopbx@" rt)
check "a tarball holding another image than the index names stops the release, naming it" "exit 1 1" \
	"$(grep '^exit' <<<"$out") $(grep -c 'neopbx-image-linux-arm64.tar holds sha256:.*, not sha256:' <<<"$out")"
out=$(FAKE_TAG="amd64 docker://ghcr.io/neo-stk/neopbx-asterisk" rt)
check "a tarball under another tag stops the release" "exit 1 1" \
	"$(grep '^exit' <<<"$out") $(grep -c 'neopbx-asterisk-image-linux-amd64.tar holds' <<<"$out")"
out=$(FAKE_EMPTY="amd64 docker://ghcr.io/neo-stk/neopbx@" rt)
check "an empty tarball stops the release" "exit 1 1" "$(grep '^exit' <<<"$out") $(grep -c 'neopbx-image-linux-amd64.tar is empty' <<<"$out")"
out=$(FAKE_FAIL="arm64 docker://ghcr.io/neo-stk/neopbx-asterisk" rt)
check "a copy that fails stops the release and names the image" "exit 1 1" \
	"$(grep '^exit' <<<"$out") $(grep -c "neopbx-asterisk@$ad for linux/arm64 could not be saved" <<<"$out")"
out=$(FAKE_LOG=/dev/null SKOPEO=$work/skopeo IMAGETOOLS=$work/imagetools-raw bash "$install/release-tarballs.sh" "$install/compose.yml" "$work" 2>&1)
check "a compose.yml without digests is refused" "1 1" "$? $(grep -c 'run install/pin-digests.sh first' <<<"$out")"

# The workflow's tarball step: skopeo by digest, given only an empty folder
# of its own, the tarballs into dist only after release-tarballs.sh
step=$(awk '/- name: Save the server.s and Asterisk.s images as tarballs/ { on = 1 } on && /^      - name: / && !/tarballs/ { exit } on' "$install/../.github/workflows/release.yml")
# shellcheck disable=SC2016 # the workflow's text, not expansions
check "release.yml runs skopeo by digest, with only its own empty folder, and moves the checked tarballs into dist" "1 1 0 1 1" \
	"$(grep -cE 'quay\.io/skopeo/stable:v[0-9.]+@sha256:[0-9a-f]{64}"' <<<"$step") $(grep -c -- '-v \$out:\$out ' <<<"$step") $(grep -c 'dist:' <<<"$step") $(grep -cx '          install/release-tarballs.sh dist/compose.yml "\$out"' <<<"$step") $(grep -c 'mv "\$out"/neopbx-image-linux-\*.tar.gz "\$out"/neopbx-asterisk-image-linux-\*.tar.gz dist/' <<<"$step")"

# The workflow's steps pin and save the tarballs, run (no condition), and
# come before Sign, in that order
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
save = [i for i, s in enumerate(steps) if runs(s, 'install/release-tarballs.sh dist/compose.yml "$out"')]
sign = [i for i, s in enumerate(steps) if s.startswith("name: Sign\n")]
print("yes" if len(pin) == 1 and len(save) == 1 and len(sign) == 1 and pin[0] < save[0] < sign[0] else "no")
PY
)
check "release.yml runs pin-digests, then release-tarballs, in steps before Sign" yes "$order"

# The VM image the release ships (#821): vm-release builds and boots it on
# the build job's binary without a secret; publish checks its files and
# their server binary in a step without the key, makes the bundle in a step
# of its own with the key, both before Sign; every job checks out the
# commit check resolved, and publish checks the tag still names it
vm=$(python3 - "$wf" "$install/../.github/workflows/vm-release.yml" <<'PY'
import re, sys
text = open(sys.argv[1]).read()
def job(name, src=text):
    body = src[src.index("\n  %s:\n" % name):]
    nxt = re.search(r"\n  [a-z-]+:\n", body[1:])
    return body[:nxt.start() + 1] if nxt else body
vmr, pub = job("vm-release"), job("publish")
needs = re.search(r"needs: \[([^]]*)\]", pub).group(1).replace(" ", "").split(",")
steps = re.split(r"\n      - ", pub)[1:]
def lines(step):
    return [l.strip() for l in step.splitlines()]
def runs(step, cmd):
    return not any(l.startswith("if:") for l in lines(step)) and any(l.startswith(cmd) for l in lines(step))
check = [i for i, s in enumerate(steps) if runs(s, "appliance/release-check.sh vm-release dist/neopbx-server-linux-amd64")]
bundle = [i for i, s in enumerate(steps) if runs(s, "appliance/bundle.sh --from vm-release/layout")]
sign = [i for i, s in enumerate(steps) if s.startswith("name: Sign\n")]
publish = [i for i, s in enumerate(steps) if s.startswith("name: Publish the release\n")]
key = [i for i, s in enumerate(steps) if "secrets.RELEASE_SIGNING_KEY" in s]
# In vm-release.yml, every step that puts a server binary into release-bin
# other than the download runs only when the binary is not the artifact
called = open(sys.argv[2]).read()
csteps = re.split(r"\n      - ", job("vm-release", called))[1:]
own = [s for s in csteps if "release-bin" in s and "download-artifact" not in s and "release-dist.sh" not in s and "chmod" not in s]
own_ok = bool(own) and all("if: inputs.binary-from != 'artifact'" in lines(s) for s in own)
print(" ".join([
    "uses" if "uses: ./.github/workflows/vm-release.yml" in vmr and "if:" not in vmr and "build" in vmr and "binary-from: artifact" in vmr else "no-uses",
    "own-binary-only-by-hand" if own_ok else "own-binary-always",
    "needs" if {"vm-release", "vm-image"} <= set(needs) else "no-needs",
    "order" if len(check) == 1 and len(bundle) == 1 and len(sign) == 1 and check[0] < bundle[0] < sign[0] else "no-order",
    "key-only-to-bundle-and-sign" if key == sorted(bundle + sign) else "key-elsewhere",
    "nosecret" if "secrets." not in called and "secrets" not in vmr else "secret",
    "by-commit" if "needs.check.outputs.tag }}\n" not in "\n".join(l for l in text.splitlines() if l.strip().startswith("ref:")) + "\n" and text.count("ref: ${{ needs.check.outputs.commit }}") == 4 else "by-tag",
    "tag-checked" if len(publish) == 1 and 'if [ "$now" != "$COMMIT" ]; then' in lines(steps[publish[0]]) else "tag-unchecked",
]))
PY
)
check "the release's VM image: built on the release's binary without a secret, checked with it before the key's own bundle step and Sign, every job on one commit" \
	"uses own-binary-only-by-hand needs order key-only-to-bundle-and-sign nosecret by-commit tag-checked" "$vm"
# shellcheck disable=SC2016 # the workflow's text, not expansions
check "vm-release tests the VHDX's zip and compares what it holds with the checked VHDX" "1 1" \
	"$(grep -c 'unzip -tq "vm-release/neopbx-$VERSION-amd64.vhdx.zip"' "$install/../.github/workflows/vm-release.yml") $(grep -cF '[ "$(unzip -p "vm-release/neopbx-$VERSION-amd64.vhdx.zip" | sha256sum)" = "$(sha256sum < "vm-out/neopbx-$VERSION-amd64.vhdx")" ]' "$install/../.github/workflows/vm-release.yml")"

# vm-release.yml pins install/neopbx.sh to the release's own build before
# ./.github/actions/vm-image when binary-from == 'artifact', with no secrets (#2474)
vmpin=$(python3 - "$install/../.github/workflows/vm-release.yml" <<'PY'
import re, sys
text = open(sys.argv[1]).read()
body = text[text.index("\n  vm-release:\n"):]
nxt = re.search(r"\n  [a-z-]+:\n", body[1:])
body = body[:nxt.start() + 1] if nxt else body
steps = re.split(r"\n      - ", body)[1:]
def lines(step):
    return [l.strip() for l in step.splitlines()]
go = [i for i, s in enumerate(steps) if "uses: ./.github/actions/go" in lines(s) and "if: inputs.binary-from == 'artifact'" in lines(s)]
pin = [i for i, s in enumerate(steps) if any("install/release-native-pins.sh" in l for l in lines(s)) and "if: inputs.binary-from == 'artifact'" in lines(s)]
img = [i for i, s in enumerate(steps) if "uses: ./.github/actions/vm-image" in lines(s)]
print(" ".join([
    "order" if len(go) == 1 and len(pin) == 1 and len(img) == 1 and go[0] < pin[0] < img[0] else "no-order",
    "nosecret" if "secrets." not in text else "secret",
]))
PY
)
check "vm-release.yml runs Go and release-native-pins.sh before vm-image for artifact builds without secrets" \
	"order nosecret" "$vmpin"

# release-native-pins.sh against a fake registry (#2474): a copy of the
# script in a tree of its own, with a fake curl for the registry, a fake
# go that records what it would write, and a fake recipe
np=$work/native-pins
mkdir -p "$np/install" "$np/docker/asterisk" "$np/bin"
cp "$install/release-native-pins.sh" "$np/install/"
asd=sha256:$(printf asterisk-amd64 | sha256sum | cut -d' ' -f1)
asr=sha256:$(printf asterisk-arm64 | sha256sum | cut -d' ' -f1)
printf 'PIN_ASTERISK_REF="24.0.0-0123456789ab"\nPIN_ASTERISK_AMD64="%s"\nPIN_ASTERISK_ARM64="%s"\n' "$asd" "$asr" >"$np/install/neopbx.sh"
# shellcheck disable=SC2016 # the fake's own text, not expansions
printf '#!/bin/sh\necho "${FAKE_RECIPE:-24.0.0-0123456789ab}"\n' >"$np/docker/asterisk/ref.sh"
# The manifest of VERSION-linux-ARCH: FAKE_REV_ARCH as its revision, one
# blob (FAKE_LAYERS=2: two), none at all for FAKE_MISSING=ARCH
cat >"$np/bin/curl" <<'EOF2'
#!/bin/bash
url=${*: -1}
case "$url" in
*/token*) echo '{"token":"t"}' ;;
*/manifests/*)
	arch=${url##*-linux-}
	[ "${FAKE_MISSING:-}" != "$arch" ] || exit 22
	rev=FAKE_REV_$arch
	layers=$(printf '{"digest":"sha256:%s"}' "$(printf "server-$arch" | sha256sum | cut -d' ' -f1)")
	[ "${FAKE_LAYERS:-1}" = 1 ] || layers="$layers,$layers"
	printf '{"layers":[%s],"annotations":{"org.opencontainers.image.revision":"%s"}}\n' "$layers" "${!rev}"
	;;
*) exit 22 ;;
esac
EOF2
# shellcheck disable=SC2016 # the fake's own text, not expansions
printf '#!/bin/sh\nprintf "%%s\\n" "$*" >>"$FAKE_GO_LOG"\n' >"$np/bin/go"
chmod +x "$np/install/release-native-pins.sh" "$np/docker/asterisk/ref.sh" "$np/bin/curl" "$np/bin/go"
sd64=sha256:$(printf server-amd64 | sha256sum | cut -d' ' -f1)
sr64=sha256:$(printf server-arm64 | sha256sum | cut -d' ' -f1)
npins() {
	: >"$work/go.log"
	PATH=$np/bin:$PATH FAKE_GO_LOG=$work/go.log FAKE_REV_amd64=$c FAKE_REV_arm64=$c "$@" \
		bash "$np/install/release-native-pins.sh" 1.2.0 "$c" 2>&1
	echo "exit $?"
}
out=$(npins env)
check "release-native-pins.sh pins both blobs of the release's commit, with main's Asterisk pins" "exit 0 1" \
	"$(tail -1 <<<"$out") $(grep -c -- "native-pins --set --version 1.2.0 --commit $c --asterisk-ref 24.0.0-0123456789ab --server-amd64 $sd64 --server-arm64 $sr64 --asterisk-amd64 $asd --asterisk-arm64 $asr\$" "$work/go.log")"
out=$(npins env FAKE_REV_arm64=fedcba9876)
check "an arm64 build of another commit is refused and nothing is pinned" "exit 1 1 0" \
	"$(tail -1 <<<"$out") $(grep -c "1.2.0-linux-arm64 holds 1 blob(s) built from fedcba9876, not one from $c" <<<"$out") $(grep -c -- --set "$work/go.log")"
out=$(npins env FAKE_LAYERS=2)
check "an artifact of two blobs is refused and nothing is pinned" "exit 1 1 0" \
	"$(tail -1 <<<"$out") $(grep -c "1.2.0-linux-amd64 holds 2 blob(s)" <<<"$out") $(grep -c -- --set "$work/go.log")"
out=$(npins env FAKE_MISSING=amd64)
check "a build Docker publish has not pushed is refused and says so" "exit 1 1" \
	"$(tail -1 <<<"$out") $(grep -c 'run Docker publish on the release commit first' <<<"$out")"
out=$(npins env FAKE_RECIPE=24.0.0-ba9876543210)
check "pins that lag behind the Asterisk recipe stop the release and say what to run" "exit 1 1 0" \
	"$(tail -1 <<<"$out") $(grep -c 'gh workflow run native-pins.yml --ref main' <<<"$out") $(grep -c -- --set "$work/go.log")"
out=$(PATH=$np/bin:$PATH FAKE_RECIPE=24.0.0-ba9876543210 bash "$np/install/release-native-pins.sh" --check-asterisk 2>&1)
check "--check-asterisk alone refuses lagging pins" "1 1" "$? $(grep -c 'Native pins has not run on main since the recipe changed' <<<"$out")"
out=$(PATH=$np/bin:$PATH bash "$np/install/release-native-pins.sh" --check-asterisk 2>&1)
check "--check-asterisk passes pins of the recipe" 0 "$?"
printf server-arm64 >"$work/built"
cb() { PATH=$np/bin:$PATH FAKE_REV_amd64=$c FAKE_REV_arm64=$c bash "$np/install/release-native-pins.sh" --check-binary 1.2.0 "$c" "$1" "$work/built" 2>&1; }
out=$(cb arm64)
check "--check-binary passes the binary Docker publish pushed" 0 "$?"
out=$(cb amd64)
check "--check-binary refuses a binary of other bytes and names both digests" "1 1" "$? $(grep -c "is $sr64, but Docker publish pushed $sd64 for amd64" <<<"$out")"

# The workflow: the key test in the check job, next to the Asterisk pins'
# check; the publish job pins the release's own build before Sign
order=$(python3 - "$wf" <<'PY'
import re, sys
text = open(sys.argv[1]).read()
def job(name):
    body = text[text.index("\n  %s:\n" % name):]
    nxt = re.search(r"\n  [a-z-]+:\n", body[1:])
    return body[:nxt.start() + 1] if nxt else body
def steps(body):
    return re.split(r"\n      - ", body)[1:]
check, pub, build = steps(job("check")), steps(job("publish")), steps(job("build"))
same = [i for i, s in enumerate(build) if "install/release-native-pins.sh --check-binary" in s and "if:" not in s]
up = [i for i, s in enumerate(build) if s.startswith("uses: actions/upload-artifact@")]
dates = ["date=$(TZ=UTC git show -s " in open(f).read() for f in (sys.argv[1], sys.argv[1].replace("release.yml", "docker-publish.yml"))]
key = [i for i, s in enumerate(check) if s.startswith("name: The signing key exists\n") and "secrets.RELEASE_SIGNING_KEY" in s]
ast = [i for i, s in enumerate(check) if "install/release-native-pins.sh --check-asterisk" in s and "if:" not in s]
pins = [i for i, s in enumerate(pub) if 'install/release-native-pins.sh "$VERSION"' in s and "if:" not in s]
sign = [i for i, s in enumerate(pub) if s.startswith("name: Sign\n")]
print(" ".join([
    "key-in-check" if len(key) == 1 else "no-key-check",
    "asterisk-in-check" if len(ast) == 1 else "no-asterisk-check",
    "pins-before-sign" if len(pins) == 1 and len(sign) == 1 and pins[0] < sign[0] else "no-pins-before-sign",
    "same-binary" if len(same) == 1 and len(up) == 1 and same[0] < up[0] and all(dates) else "no-same-binary",
]))
PY
)
check "release.yml checks the key and the Asterisk pins in check, compares its binary with Docker publish's, both dated by the commit, and pins the release's build before Sign" \
	"key-in-check asterisk-in-check pins-before-sign same-binary" "$order"

# Release notes (#2493): release.yml rewrites relative docs/ links to the tag's
# GitHub blob URL without double-prefixing absolute links, and desktop-release.yml
# writes notes describing the packages and linking to the matching server release
notes_check=$(python3 - "$wf" "$install/../.github/workflows/desktop-release.yml" <<'PY'
import re, sys
rel = open(sys.argv[1]).read()
desk = open(sys.argv[2]).read()
pub = rel[rel.index("      - name: Publish the release\n"):]
dpub = desk[desk.index("      - name: Publish the release\n"):]
awk_pos = pub.find('>"$RUNNER_TEMP/notes.md"')
sed_line = 'sed -i "s|](docs/|](https://github.com/${GITHUB_REPOSITORY}/blob/${TAG}/docs/|g" "$RUNNER_TEMP/notes.md"'
sed_pos = pub.find(sed_line)
gh_pos = pub.find('gh release create "$TAG"')
rel_ok = 0 <= awk_pos < sed_pos < gh_pos
desk_ok = (
    '--notes "See CHANGELOG.md for what changed."' not in dpub
    and '--notes-file "$RUNNER_TEMP/desktop-notes.md"' in dpub
    and '>"$RUNNER_TEMP/desktop-notes.md"' in dpub
    and 'https://github.com/${GITHUB_REPOSITORY}/releases/tag/v${VERSION}' in dpub
    and 'https://github.com/${GITHUB_REPOSITORY}/blob/${TAG}/CHANGELOG.md' in dpub
)
print(" ".join([
    "rel-links" if rel_ok else "no-rel-links",
    "desk-notes" if desk_ok else "no-desk-notes",
]))
PY
)
check "release.yml rewrites docs/ links to the tag blob URL and desktop-release.yml links to server release v\$VERSION" \
	"rel-links desk-notes" "$notes_check"

cat >"$work/notes.md" <<'EOF'
- Relative ([install.md](docs/install.md)) and second ([updates.md](docs/updates.md#top)).
- Already absolute ([accounts.md](https://github.com/neo-stk/neopbx/blob/v1.0.0-rc.2/docs/accounts.md)).
EOF
GITHUB_REPOSITORY=neo-stk/neopbx TAG=v1.0.0-rc.2 \
	bash -c 'sed -i "s|](docs/|](https://github.com/${GITHUB_REPOSITORY}/blob/${TAG}/docs/|g" "$1"' _ "$work/notes.md"
check "rewriting docs/ links leaves already-absolute links untouched" "0 3 0" \
	"$(grep -c '](docs/' "$work/notes.md") $(grep -o '](https://github.com/neo-stk/neopbx/blob/v1.0.0-rc.2/docs/' "$work/notes.md" | wc -l) $(grep -c 'blob/v1.0.0-rc.2/docs/https://' "$work/notes.md")"

[ "$failures" -eq 0 ] || { printf '%d failed\n' "$failures"; exit 1; }
printf 'all passed\n'
