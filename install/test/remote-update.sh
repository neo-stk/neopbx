#!/bin/bash
#
# Tests of remote-update.sh that need no Docker, no ssh and no host: the
# arguments, the quoting of commands for the remote shell, the host check,
# the health check, and a dry run that prints the whole update and runs
# nothing. Runs in a second; CI runs it with unit.sh.
#
#   install/test/remote-update.sh

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
install=$(cd "$here/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# The functions only: the script runs main only when started directly
# shellcheck source=install/remote-update.sh
NO_COLOR=1 . "$install/remote-update.sh"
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

# --- Arguments ---

# args ARG...: parse_args in a fresh subshell with the defaults; prints the
# settings or the error
args() {
	(
		CHECKOUT="" HOST="" REMOTE_DIR=/var/tmp/neopbx-update INSTALL_DIR=/opt/neopbx PORT=3376
		MODE=update FORCE=false KEEP=false DRY_RUN=false TIMEOUT=240
		parse_args "$@" && echo "$HOST|$MODE|$INSTALL_DIR|$REMOTE_DIR|$PORT|$TIMEOUT|$FORCE|$KEEP|$DRY_RUN"
	) 2>&1 | head -n 1
}
check "a host and the defaults" "pbx1|update|/opt/neopbx|/var/tmp/neopbx-update|3376|240|false|false|false" "$(args pbx1)"
check "every option" "admin@pbx1.example.net|update|/srv/neopbx|/srv/up|4000|60|true|true|true" \
	"$(args --dir /srv/neopbx/ --remote-dir /srv/up --port 4000 --timeout 60 --force --keep-images -n admin@pbx1.example.net)"
check "--install" "pbx1|install|/opt/neopbx|/var/tmp/neopbx-update|3376|240|false|false|true" "$(args --install --dry-run pbx1)"
check "--help needs no host" "|help|/opt/neopbx|/var/tmp/neopbx-update|3376|240|false|false|false" "$(args --help)"
check "no host is refused" "ERROR: Name the host to update." "$(args)"
check "two hosts are refused" "ERROR: Name one host, not \"pbx1\" and \"pbx2\"." "$(args pbx1 pbx2)"
check "an unknown option is refused" "ERROR: Unknown option: --nope" "$(args --nope pbx1)"
check "a host with a colon is refused (scp reads it as a path)" \
	"ERROR: The host takes letters, digits, dots, dashes, underscores and @, not \"pbx1:22\"." "$(args pbx1:22)"
check "a host with a space is refused" \
	"ERROR: The host takes letters, digits, dots, dashes, underscores and @, not \"pbx1 rm\"." "$(args 'pbx1 rm')"
check "a host with a semicolon is refused" \
	"ERROR: The host takes letters, digits, dots, dashes, underscores and @, not \"pbx1;id\"." "$(args 'pbx1;id')"
check "--dir / is refused" "ERROR: --dir cannot be /." "$(args --dir / pbx1)"
check "--remote-dir / is refused" "ERROR: --remote-dir cannot be /." "$(args --remote-dir // pbx1)"
check "a relative --dir is refused" \
	"ERROR: --dir takes an absolute path of letters, digits, dots, dashes, underscores and slashes, not \"opt/neopbx\"." \
	"$(args --dir opt/neopbx pbx1)"
check "a --remote-dir with a space is refused" \
	"ERROR: --remote-dir takes an absolute path of letters, digits, dots, dashes, underscores and slashes, not \"/var/tmp/a b\"." \
	"$(args --remote-dir '/var/tmp/a b' pbx1)"
check "a --remote-dir with \$( is refused" \
	"ERROR: --remote-dir takes an absolute path of letters, digits, dots, dashes, underscores and slashes, not \"/tmp/\$(id)\"." \
	"$(args --remote-dir "/tmp/\$(id)" pbx1)"
check "a --remote-dir with .. is refused" "ERROR: --remote-dir takes a path without \"..\", not \"/var/..\"." "$(args --remote-dir /var/.. pbx1)"
check "a --dir with .. inside is refused" "ERROR: --dir takes a path without \"..\", not \"/opt/../etc\"." "$(args --dir /opt/../etc pbx1)"
check "a name with dots is a path" "pbx1|update|/opt/neopbx..old|/var/tmp/neopbx-update|3376|240|false|false|false" "$(args --dir /opt/neopbx..old pbx1)"
check "--port 0 is refused" "ERROR: --port takes a number from 1 to 65535." "$(args --port 0 pbx1)"
check "--port 65536 is refused" "ERROR: --port takes a number from 1 to 65535." "$(args --port 65536 pbx1)"
check "--port 65535 is taken" "pbx1|update|/opt/neopbx|/var/tmp/neopbx-update|65535|240|false|false|false" "$(args --port 65535 pbx1)"
check "--port 08080 is read as decimal" "pbx1|update|/opt/neopbx|/var/tmp/neopbx-update|08080|240|false|false|false" "$(args --port 08080 pbx1)"
check "a huge --port is refused" "ERROR: --port takes a number from 1 to 65535." "$(args --port 99999999999999999999 pbx1)"
check "a --port that is not a number is refused" "ERROR: --port takes a number from 1 to 65535." "$(args --port 33a pbx1)"
check "a --timeout that is not a number is refused" "ERROR: --timeout takes seconds, at most 99999." "$(args --timeout 1m pbx1)"
check "--install with --force is refused" "ERROR: --force goes with an update, not with --install." "$(args --install --force pbx1)"
check "a missing checkout is refused" "ERROR: The checkout $work/none is not a folder." "$(args --checkout "$work/none" pbx1)"
check "the checkout defaults to the script's own" "$(cd "$install/.." && pwd)" \
	"$( (CHECKOUT="" HOST="" && parse_args pbx1 && echo "$CHECKOUT") 2>&1)"

# --- Commands for the remote shell ---

# quote must give a line the remote shell splits into the same words
# shellcheck disable=SC2016 # the words must stay as they are
words=(bash "/var/tmp/x y/neopbx-docker.sh" update "it's" '$(id)' '`id`' 'a;b' '' '*')
line=$(quote "${words[@]}")
back=()
eval "back=($line)"
check "quote keeps every word as it is through a shell" "$(printf '[%s]' "${words[@]}")" "$(printf '[%s]' "${back[@]}")"
check "quote leaves plain words plain" "sudo -n bash /var/tmp/neopbx-update/install/neopbx-docker.sh update" \
	"$(quote sudo -n bash /var/tmp/neopbx-update/install/neopbx-docker.sh update)"

# --- The host check ---

# host ANSWER ARCH SUDO_OK: check_host against a host that answers its
# uid and machine on two lines, a local Docker of ARCH, and a sudo that works or not. The
# stand-ins read fake_ names: check_host has locals of its own.
host() {
	(
		HOST=pbx1 DRY_RUN=false
		on_host() {
			case "$1" in
			sh) echo "$fake_answer" ;;
			sudo) [ "$fake_sudo" = yes ] ;;
			esac
		}
		docker() { echo "$fake_arch"; }
		fake_answer=$1 fake_arch=$2 fake_sudo=$3
		check_host >/dev/null && echo "ok|${SUDO[*]}"
	) 2>&1 | grep -v '^==>' | head -n 1
}
check "root on the host needs no sudo" "ok|" "$(host $'0\nx86_64' amd64 no)"
check "another user goes through sudo -n" "ok|sudo -n" "$(host $'1000\nx86_64' amd64 yes)"
check "a user without sudo is refused" "ERROR: The user on pbx1 may not use sudo without a password." "$(host $'1000\nx86_64' amd64 no)"
check "arm64 hosts match arm64 builds" "ok|" "$(host $'0\naarch64' arm64 no)"
check "another architecture is refused" "ERROR: pbx1 runs on arm64, this machine builds for amd64." "$(host $'0\naarch64' amd64 no)"
check "a host that does not answer is refused" "ERROR: ssh pbx1 does not answer." \
	"$( (HOST=pbx1 DRY_RUN=false && on_host() { return 255; } && check_host) 2>&1 | grep -v '^==>' | head -n 1)"

# --- Which images go over ---

copy() {
	(
		DRY_RUN=false HOST=pbx1 SUDO=()
		docker() { echo sha256:aaa; }
		on_host() { echo "$fake_there"; }
		fake_there=$1
		needs_copy ghcr.io/neodeskapp/neopbx-asterisk:x && echo copy || echo skip
	) 2>&1
}
check "the host has the same Asterisk build: skip it" skip "$(copy sha256:aaa)"
check "the host has another build: copy it" copy "$(copy sha256:bbb)"
check "the host has none: copy it" copy "$(copy '')"

# --- The upload folder on the host ---

# prepare DIR: the folder check as on_host sends it, read by a POSIX shell
# as the host's login shell would; prints ok or refused, then the mode
prepare() {
	sh -c "$(quote sh -c "$PREPARE_REMOTE_DIR" sh "$1")" 2>/dev/null && echo "ok $(stat -c %a "$1")" || echo refused
}
check "a new upload folder is made for the ssh user only" "ok 700" "$(prepare "$work/up-new")"
check "the folders for images and install files are there and empty" "images install" \
	"$(cd "$work/up-new" && echo * && find . -mindepth 2)"
mkdir -m 0777 "$work/up-open"
mkdir "$work/up-open/images" && : >"$work/up-open/images/old.tar.gz"
check "an upload folder open to everyone is closed" "ok 700" "$(prepare "$work/up-open")"
check "files of an earlier try are removed" "" "$(find "$work/up-open/images" -mindepth 1)"
mkdir "$work/up-target" && ln -s "$work/up-target" "$work/up-link"
check "an upload folder that is a link is refused" refused "$(prepare "$work/up-link")"
check "nothing is made through the link" "" "$(find "$work/up-target" -mindepth 1)"

# --- Health ---

VERSION=0.0.22
health_ok '{"success":true,"data":{"status":"ok","version":"0.0.22","store_reachable":true,"asterisk":"connected"}}'
check "the new version, connected: healthy" 0 $?
health_ok '{"success":true,"data":{"status":"ok","version":"0.0.21","store_reachable":true,"asterisk":"connected"}}'
check "the old version still answers: not yet" 1 $?
health_ok '{"success":true,"data":{"status":"ok","version":"0.0.22","store_reachable":true,"asterisk":"disconnected"}}'
check "not connected to Asterisk: not yet" 1 $?
health_ok ''
check "no answer: not yet" 1 $?
VERSION=0.0.2
health_ok '{"data":{"version":"0.0.22","asterisk":"connected"}}'
check "a version that is a prefix of the running one does not count" 1 $?

check "x86_64 is amd64" amd64 "$(docker_arch x86_64)"
check "aarch64 is arm64" arm64 "$(docker_arch aarch64)"

# --- A dry run prints everything and runs nothing ---

# Stand-ins that note any call: a dry run must not reach them
mkdir -p "$work/bin"
for t in ssh scp docker gzip; do
	printf '#!/bin/sh\necho "%s $*" >>"%s/called"\nexit 1\n' "$t" "$work" >"$work/bin/$t"
	chmod +x "$work/bin/$t"
done
dry() { PATH="$work/bin:$PATH" NO_COLOR=1 bash "$install/remote-update.sh" --dry-run "$@" 2>&1; }

out=$(dry pbx1)
code=$?
check "a dry run ends well" 0 "$code"
check "a dry run calls no ssh, scp, docker or gzip" "" "$(cat "$work/called" 2>/dev/null)"
version=$(tr -d '[:space:]' <"$install/../VERSION")
check "it builds the server image with the checkout's version" yes \
	"$(grep -qF "+ docker build -f $(cd "$install/.." && pwd)/docker/Dockerfile -t ghcr.io/neodeskapp/neopbx:$version" <<<"$out" && echo yes || echo no)"
check "it makes the upload folder its own before copying" yes \
	"$(grep -qF "+ on pbx1: sh -c $(printf '%q' "$PREPARE_REMOTE_DIR") sh /var/tmp/neopbx-update" <<<"$out" && echo yes || echo no)"
check "it copies both images and the install files" 2 "$(grep -c '^+ scp -q -o BatchMode=yes' <<<"$out")"
check "it runs the manager's update from the copied files with the images" yes \
	"$(grep -qx '+ on pbx1: sudo -n bash /var/tmp/neopbx-update/install/neopbx-docker.sh update --images-from /var/tmp/neopbx-update/images --load-unchecked-images --dir /opt/neopbx --timeout 240' <<<"$out" && echo yes || echo no)"
check "it asks the health of the server's port on the host" yes \
	"$(grep -qx '+ on pbx1: curl -fsS --max-time 5 http://127.0.0.1:3376/api/health' <<<"$out" && echo yes || echo no)"
check "it removes the copied files at the end" yes \
	"$(grep -qx '+ on pbx1: rm -rf /var/tmp/neopbx-update/images /var/tmp/neopbx-update/install' <<<"$(tail -n 1 <<<"$out")" && echo yes || echo no)"

out=$(dry --install --dir /srv/pbx --remote-dir /srv/up --port 4000 --keep-images pbx1)
check "--install runs the installer with --yes" yes \
	"$(grep -qx '+ on pbx1: sudo -n bash /srv/up/install/install.sh --images-from /srv/up/images --load-unchecked-images --dir /srv/pbx --timeout 240 --yes' <<<"$out" && echo yes || echo no)"
check "--port goes into the health check" yes \
	"$(grep -qx '+ on pbx1: curl -fsS --max-time 5 http://127.0.0.1:4000/api/health' <<<"$out" && echo yes || echo no)"
check "--keep-images leaves the files" yes "$(grep -qx 'OK  The tarballs stay in pbx1:/srv/up/images' <<<"$(tail -n 1 <<<"$out")" && echo yes || echo no)"
out=$(dry --force pbx1)
check "--force goes to the manager's update" yes "$(grep -q 'neopbx-docker.sh update .* --force$' <<<"$out" && echo yes || echo no)"
check "the dry runs still called nothing" "" "$(cat "$work/called" 2>/dev/null)"

out=$(dry 'pbx1;id')
check "a refused host stops before anything runs" "1 " "$? $(cat "$work/called" 2>/dev/null)"

if [ "$failures" -gt 0 ]; then
	printf '\n%d failed\n' "$failures"
	exit 1
fi
printf '\nAll passed.\n'
