#!/bin/bash
#
# Checks the appliance's root tasks without a VM (docs/vm-image.md):
# what they refuse of what people type on the VM's screen, the network
# file they write, and the setup code's form. The tasks run against a
# scratch folder (NEOPBX_APPLIANCE_ROOT) with stubs of the programs they
# call.
#
#   appliance/test/unit.sh

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
agent=$here/../rootfs/usr/lib/neopbx-appliance/neopbx-appliance
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

pass() { printf 'ok   %s\n' "$*"; }
fail() {
	printf 'FAIL %s\n' "$*" >&2
	failures=$((failures + 1))
}

# The programs the tasks call, as stubs that log their arguments
mkdir -p "$work/bin" "$work/root/usr/share/zoneinfo/Europe" "$work/root/usr/local/bin"
: >"$work/root/usr/share/zoneinfo/Europe/Berlin"
for p in networkctl timedatectl systemctl agetty chown; do
	printf '#!/bin/sh\necho "%s $*" >>"%s/calls"\n' "$p" "$work" >"$work/bin/$p"
	chmod +x "$work/bin/$p"
done
# No server answers: the setup counts as not done
printf '#!/bin/sh\nexit 7\n' >"$work/bin/curl"
chmod +x "$work/bin/curl"

# No server answers for the texts either, unless a test names a stub
cli=$work/bin/no-server
printf '#!/bin/sh\nexit 1\n' >"$cli"
chmod +x "$cli"

run() {
	PATH=$work/bin:$PATH NEOPBX_APPLIANCE_ROOT=$work/root NEOPBX_APPLIANCE_CLI=$cli bash "$agent" "$@"
}

net=$work/root/etc/systemd/network/10-neopbx.network

# refused DESCRIPTION ARGS...: the task fails and writes no network file
refused() {
	local what=$1
	shift
	rm -f "$net"
	if run "$@" >/dev/null 2>&1; then
		fail "accepted $what: $*"
	elif [ -f "$net" ]; then
		fail "wrote the network file for $what"
	else
		pass "refuses $what"
	fi
}

refused "an address without a prefix" network static 192.168.1.20 192.168.1.1 192.168.1.1
refused "a prefix of 33" network static 192.168.1.20/33 192.168.1.1 192.168.1.1
refused "a prefix of 0" network static 192.168.1.20/0 192.168.1.1 192.168.1.1
refused "a part above 255" network static 192.168.1.256/24 192.168.1.1 192.168.1.1
refused "a host name as gateway" network static 192.168.1.20/24 router.local 192.168.1.1
refused "an empty DNS list" network static 192.168.1.20/24 192.168.1.1 ""
refused "a DNS server that is no address" network static 192.168.1.20/24 192.168.1.1 "192.168.1.1,dns.example"
refused "a line break in an address" network static $'192.168.1.20/24\nDNS=1.1.1.1' 192.168.1.1 192.168.1.1
refused "a time zone outside the zone files" timezone set Mars/Olympus
refused "a time zone with a path" timezone set ../../etc/passwd
refused "a user name with a space" new-password "own er"
refused "an empty user name" new-password ""
refused "an unknown option of a new password" new-password owner --other

# The server's command as a stub: olivia is an owner who signs in through a
# provider, nobody is no account
stub=$work/bin/server-cli
cat >"$stub" <<'EOF'
#!/bin/sh
[ "$2" = reset-password ] || exit 1
read -r pw
case "$3 $5" in
"olivia ") echo "add --sign-in-here" >&2; exit 4 ;;
"nobody ") echo 'neopbx-server: there is no account "nobody"' >&2; exit 1 ;;
esac
echo "the log's line" >&2
echo "set: $pw"
EOF
chmod +x "$stub"
new_password() {
	status=0
	out=$(PATH=$work/bin:$PATH NEOPBX_APPLIANCE_ROOT=$work/root NEOPBX_APPLIANCE_CLI=$stub bash "$agent" new-password "$@" 2>&1) || status=$?
}
for args in "owner" "olivia --sign-in-here"; do
	# shellcheck disable=SC2086
	new_password $args
	if [ "$status" = 0 ] && [[ $out =~ ^[0-9a-f]{24}$ ]]; then
		pass "a new password for $args is all it prints"
	else
		fail "a new password for $args: $status $out"
	fi
done
new_password olivia
if [ "$status" = 4 ] && [ -z "$out" ]; then
	pass "an owner who signs in elsewhere is for the screen to ask about"
else
	fail "an owner who signs in elsewhere: $status $out"
fi
new_password nobody
if [ "$status" = 1 ] && [[ $out == *'no account "nobody"' ]]; then
	pass "a refused new password says why"
else
	fail "a refused new password: $status $out"
fi

if run network static 192.168.1.20/24 192.168.1.1 "192.168.1.1, 9.9.9.9" >/dev/null 2>&1 && grep -q '^DNS=9.9.9.9$' "$net"; then
	pass "spaces in the DNS list do not count"
else
	fail "a DNS list with a space after the comma"
fi

if run network static 192.168.1.20/24 192.168.1.1 192.168.1.1,2001:db8::53 && [ -f "$net" ]; then
	want=$(printf '%s\n' "[Network]" "Address=192.168.1.20/24" "Gateway=192.168.1.1" "DNS=192.168.1.1" "DNS=2001:db8::53")
	got=$(sed -n '/^\[Network\]/,/^DNS=2001/p' "$net")
	if [ "$got" = "$want" ] && grep -q '^Type=ether$' "$net" && ! grep -q '^DHCP=' "$net"; then
		pass "a fixed address writes Address, Gateway and one DNS line each, for every Ethernet port"
	else
		fail "the network file for a fixed address: $(cat "$net")"
	fi
	if [ "$(run network show)" = "$(printf '%s\n' "mode static" "address 192.168.1.20/24" "gateway 192.168.1.1" "dns 192.168.1.1" "dns 2001:db8::53")" ]; then
		pass "network show reads the fixed address back"
	else
		fail "network show: $(run network show)"
	fi
else
	fail "a fixed address was refused"
fi
if run network dhcp && grep -q '^DHCP=yes$' "$net" && ! grep -q '^Address=' "$net" && [ "$(run network show)" = "mode dhcp" ]; then
	pass "DHCP replaces the fixed address"
else
	fail "the network file for DHCP: $(cat "$net")"
fi
if [ "$(stat -c %a "$net")" = 644 ]; then
	pass "the network file has mode 0644"
else
	fail "the network file has mode $(stat -c %a "$net")"
fi

if run timezone set Europe/Berlin && grep -q '^timedatectl set-timezone Europe/Berlin$' "$work/calls"; then
	pass "a known time zone is set"
else
	fail "the time zone was not set"
fi

# The setup code: made once at boot, two groups of four from the alphabet,
# not shown on the prompts before the server says the setup is open
codes=$work/root/etc/neopbx/setup-code
run boot
code=$(cat "$codes")
if [[ $code =~ ^[ACDEFGHJKMNPQRTUVWXY34679]{4}-[ACDEFGHJKMNPQRTUVWXY34679]{4}$ ]]; then
	pass "the setup code has two groups of four characters that cannot be mixed up"
else
	fail "the setup code is $code"
fi
run boot
if [ "$(cat "$codes")" = "$code" ]; then
	pass "a second start keeps the code"
else
	fail "a second start made a new code"
fi
if grep -q "$code" "$work/root/etc/issue.d/neopbx.issue"; then
	fail "the prompts show the code before the server says the setup is open"
else
	pass "the prompts do not show the code before the server answers"
fi
seen=""
for _ in $(seq 1 40); do
	rm -f "$codes"
	run boot
	seen+=$(tr -d '-' <"$codes")
done
if [ "$(fold -w1 <<<"$seen" | sort -u | tr -d '\n')" = "34679ACDEFGHJKMNPQRTUVWXY" ]; then
	pass "320 characters of new codes use every character of the alphabet and no other"
else
	fail "the codes use $(fold -w1 <<<"$seen" | sort -u | tr -d '\n')"
fi

# An update's step left behind by a run that lost its power goes at boot
mkdir -p "$work/root/var/lib/neopbx/updates"
echo '{"step":"install"}' >"$work/root/var/lib/neopbx/updates/progress.json"
run boot
if [ -e "$work/root/var/lib/neopbx/updates/progress.json" ]; then
	fail "the step of an update that ended with the power stays after a start"
else
	pass "the step of an update that ended with the power goes at the next start"
fi

# SSH, which the console switches on (#820): the screen says it is on and
# switches it off through the server's root command
# ssh show asks the system, never a file the server's account writes:
# sshd running, or keys in root's file
state=$work/root/var/lib/neopbx/updates/ssh-state.json
keys=$work/root/etc/ssh/neopbx-authorized-keys/admin
mkdir -p "$(dirname "$state")" "$work/sshd-off" "$(dirname "$keys")"
printf '#!/bin/sh\nexit 3\n' >"$work/sshd-off/systemctl"
chmod +x "$work/sshd-off/systemctl"
show() { PATH=$work/sshd-off:$work/bin:$PATH NEOPBX_APPLIANCE_ROOT=$work/root NEOPBX_APPLIANCE_CLI=$cli bash "$agent" ssh show; }
if [ "$(show)" = off ]; then
	pass "SSH counts as off while sshd does not run and root's key file is not there"
else
	fail "ssh show with nothing on: $(show)"
fi
printf '{\n  "enabled": false\n}\n' >"$state"
: >"$keys"
if [ "$(show)" = on ]; then
	pass "SSH shows as on while root's key file is there, whatever the state file says"
else
	fail "ssh show with the key file there: $(show)"
fi
rm -f "$keys"
if [ "$(run ssh show)" = on ]; then
	pass "SSH shows as on while sshd runs"
else
	fail "ssh show with sshd running: $(run ssh show)"
fi
# The questions on the screen are drawn there and not into the journal, their
# answers come back, and the menu offers Switch SSH off whatever SSH seems to be
# shellcheck disable=SC2329,SC2034 # the sourced menus call the stubs and read the names
screen_questions() {
	(
		# shellcheck disable=SC1090 # the screen's menus alone, without its loop
		. <(sed -n '/^exec 4>&1$/p; /^[a-z_]*menu() {/,/^}/p' "$here/../rootfs/usr/lib/neopbx-appliance/neopbx-console")
		t() { printf '%s' "$2"; }
		box() {
			printf '%s\n' "$@"
			echo static >&2
		}
		message() { :; }
		AGENT=/bin/false TITLE=NeoPBX
		menu
		network_menu
		timezone_menu
		password_menu
	) 2>"$work/journal"
}
questions=$(screen_questions) || true
drawn=true
for text in 'Switch SSH off' 'Gateway, such as 192.168.1.1' 'Time zone, such as Europe/Berlin. The update window follows it.' 'User name of the account that gets a new password. Its sessions end.'; do
	grep -qxF "$text" <<<"$questions" || drawn=false
done
if [ "$drawn" = true ] && [ ! -s "$work/journal" ]; then
	pass "the screen's questions are drawn on the screen, and its menu offers Switch SSH off also while SSH seems off"
else
	fail "the screen's questions: $questions; in the journal: $(cat "$work/journal")"
fi
# shellcheck disable=SC2016 # the stub expands them when it runs
printf '#!/bin/sh\necho "$NEOPBX_ENV_FILE $*" >"%s/server-args"\n' "$work" >"$work/bin/server"
chmod +x "$work/bin/server"
if NEOPBX_APPLIANCE_SERVER_BIN=$work/bin/server run ssh off && [ "$(cat "$work/server-args")" = "/etc/neopbx/neopbx.env appliance ssh-off" ]; then
	pass "ssh off runs the server's root command with the settings file"
else
	fail "ssh off ran: $(cat "$work/server-args" 2>/dev/null)"
fi
printf '#!/bin/sh\nexit 1\n' >"$work/bin/server"
if [ "$(NEOPBX_APPLIANCE_SERVER_BIN=$work/bin/server run ssh off 2>&1)" = "neopbx-appliance: SSH did not switch off; the journal of this machine says why." ]; then
	pass "a failed ssh off says so"
else
	fail "a failed ssh off: $(NEOPBX_APPLIANCE_SERVER_BIN=$work/bin/server run ssh off 2>&1)"
fi

# The texts the console screen shows: the server's, in the owner's
# language; English while the server does not answer
if [ "$(run timezone set Mars/Olympus 2>&1)" = "neopbx-appliance: Mars/Olympus is no time zone this system knows." ]; then
	pass "a refusal is in English while the server does not answer"
else
	fail "a refusal without the server: $(run timezone set Mars/Olympus 2>&1)"
fi
cli=$work/bin/texts
printf '#!/bin/sh\necho "$*" >"%s/texts-args"\nprintf '"'"'error_zone_unknown\\tDie Zeitzone {value} kennt dieses System nicht.\\n'"'"'\n' "$work" >"$cli"
chmod +x "$cli"
if [ "$(run timezone set Mars/Olympus 2>&1)" = "neopbx-appliance: Die Zeitzone Mars/Olympus kennt dieses System nicht." ]; then
	pass "a refusal is in the server's language, with its value"
else
	fail "a refusal with the server's texts: $(run timezone set Mars/Olympus 2>&1)"
fi
if [ "$(cat "$work/texts-args")" = "local texts --within cs,da,de,en,es,fi,fr,hu,id,it,nb,nl,pl,pt,ro,sv,tr,uk appliance.console" ]; then
	pass "the texts are asked for in the languages the console font draws"
else
	fail "the texts were asked for with: $(cat "$work/texts-args")"
fi
cli=$work/bin/no-server

# Each English text in the scripts is the one of en.json, which the other
# languages translate
lib=$here/../rootfs/usr/lib/neopbx-appliance
if out=$(python3 - "$lib/neopbx-console" "$lib/neopbx-appliance" "$here/../../neopbx-server/console/static/files/lang/en.json" <<'PY'
import json, re, sys
en = json.load(open(sys.argv[-1]))["appliance"]["console"]
calls = []
for path in sys.argv[1:-1]:
    calls += re.findall(r'\b(?:t|refuse) ([a-z_]+) "((?:[^"\\]|\\.)*)"', open(path).read())
used = set()
for key, text in calls:
    used.add(key)
    want = en.get(key)
    if want is None:
        print("%s is not in en.json" % key)
    elif text.replace("\\n", "\n") != want:
        print("%s: %r in the script, %r in en.json" % (key, text, want))
for key in sorted(set(en) - used):
    print("%s is in en.json but no script shows it" % key)
PY
) && [ -z "$out" ]; then
	pass "the scripts' English texts are en.json's, and en.json has no others"
else
	fail "the scripts' texts and en.json differ: $out"
fi

# release-dist.sh (#821): the release's binary must say this checkout's
# version, and the Asterisk tarball must have the SHA-256 neopbx.sh pins
rd=$work/rd
mkdir -p "$rd"
version=$(tr -d '[:space:]' <"$here/../../VERSION")
printf '#!/bin/sh\necho "neopbx-server %s (test)"\n' "$version" >"$rd/good"
printf '#!/bin/sh\necho "neopbx-server 0.0.1 (test)"\n' >"$rd/old"
cat >"$rd/registry" <<'EOF'
#!/bin/sh
echo "not the pinned tarball" >"$3"
EOF
cat >"$rd/sounds" <<'EOF'
#!/bin/sh
mkdir -p "$2"
EOF
chmod +x "$rd/good" "$rd/old" "$rd/registry" "$rd/sounds"
# The recipe as the pins name it: main's recipe runs ahead of the pins
# from a merge that changes it until Native pins ran
pinned_ref=$(sed -n 's/^PIN_ASTERISK_REF="\(.*\)"$/\1/p' "$here/../../install/neopbx.sh")
# release_dist BINARY [ASTERISK_RECIPE_REF]: its output, then "exit N"
release_dist() {
	ASTERISK_RECIPE_REF=${2:-$pinned_ref} REGISTRY_GET=$rd/registry FETCH_SOUNDS=$rd/sounds \
		"$here/../release-dist.sh" "$1" "$rd/out-$(basename "$1")" 2>&1
	echo "exit $?"
}
out=$(release_dist "$rd/good" 24.0.0-000000000000)
if grep -q 'Run Native pins on main' <<<"$out" && grep -qx 'exit 1' <<<"$out"; then
	pass "release-dist.sh refuses pins of another Asterisk recipe"
else
	fail "release-dist.sh took pins of another Asterisk recipe: $out"
fi
out=$(release_dist "$rd/old")
if grep -q 'not version' <<<"$out" && grep -qx 'exit 1' <<<"$out"; then
	pass "release-dist.sh refuses a binary of another version"
else
	fail "release-dist.sh took a binary of another version: $out"
fi
out=$(release_dist "$rd/good")
if grep -q 'does not have the SHA-256 install/neopbx.sh pins' <<<"$out" && grep -qx 'exit 1' <<<"$out"; then
	pass "release-dist.sh refuses a tarball without the pinned SHA-256"
else
	fail "release-dist.sh took a tarball without the pinned SHA-256: $out"
fi

# release-check.sh (#821): publish takes vm-release's files only as that job
# printed them, made from the release's own server binary and the pinned
# Asterisk tarball
rc=$work/rc
mkdir -p "$rc/vm/layout" "$rc/dist"
printf 'qcow2\n' >"$rc/vm/neopbx-1.0.0-amd64.qcow2"
printf 'server\n' >"$rc/vm/layout/neopbx-server-1.0.0-linux-amd64"
printf 'asterisk\n' >"$rc/vm/layout/neopbx-asterisk-24-linux-amd64.tar.gz"
cp "$rc/vm/layout/neopbx-server-1.0.0-linux-amd64" "$rc/dist/neopbx-server-linux-amd64"
rc_pin=sha256:$(sha256sum <"$rc/vm/layout/neopbx-asterisk-24-linux-amd64.tar.gz" | cut -d' ' -f1)
rc_sums() { (cd "$rc/vm" && find . -type f | sort | xargs sha256sum); }
sums=$(rc_sums)
# release_check [VAR=VALUE...]: its output, then "exit N"
release_check() {
	env SUMS="$sums" ASTERISK_PIN="$rc_pin" "$@" "$here/../release-check.sh" "$rc/vm" "$rc/dist/neopbx-server-linux-amd64" 2>&1
	echo "exit $?"
}
expect_rc() {
	local what=$1 want=$2 out=$3
	if grep -q -- "$want" <<<"$out" && grep -qx "exit ${4:-1}" <<<"$out"; then pass "$what"; else fail "$what: $out"; fi
}
expect_rc "release-check.sh takes vm-release's files as it printed them" "built from the release's server binary" "$(release_check)" 0
printf 'changed\n' >>"$rc/vm/neopbx-1.0.0-amd64.qcow2"
expect_rc "release-check.sh refuses a changed file" "is not what vm-release checked" "$(release_check)"
printf 'qcow2\n' >"$rc/vm/neopbx-1.0.0-amd64.qcow2"
printf 'extra\n' >"$rc/vm/extra"
expect_rc "release-check.sh refuses an extra file" "is not what vm-release checked" "$(release_check)"
rm -f "$rc/vm/extra"
mv "$rc/vm/neopbx-1.0.0-amd64.qcow2" "$rc/qcow2"
expect_rc "release-check.sh refuses a missing file" "is not what vm-release checked" "$(release_check)"
mv "$rc/qcow2" "$rc/vm/neopbx-1.0.0-amd64.qcow2"
expect_rc "release-check.sh refuses empty sums" "printed no sums" "$(release_check SUMS=)"
printf 'another build\n' >"$rc/dist/neopbx-server-linux-amd64"
expect_rc "release-check.sh refuses images made from another server binary than the release's" "is not the release's" "$(release_check)"
cp "$rc/vm/layout/neopbx-server-1.0.0-linux-amd64" "$rc/dist/neopbx-server-linux-amd64"
expect_rc "release-check.sh refuses an Asterisk tarball without the pinned SHA-256" "does not have the SHA-256" \
	"$(release_check ASTERISK_PIN="sha256:$(printf x | sha256sum | cut -d' ' -f1)")"

if [ "$failures" -gt 0 ]; then
	echo "$failures failed"
	exit 1
fi
echo "all passed"
