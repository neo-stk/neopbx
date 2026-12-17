#!/bin/bash
#
# Builds NeoPBX's two images from a checkout, copies them to another machine
# over ssh and updates the Docker install there with neopbx-docker.sh, then
# waits until the server runs the new version and is connected to Asterisk.
# One command for a test instance that follows main. docs/install.md
# describes it.
#
#   install/remote-update.sh HOST              update the install on HOST
#   install/remote-update.sh --install HOST    first install on HOST
#   install/remote-update.sh --dry-run HOST    print the commands, run none
#   install/remote-update.sh --help
#
# HOST is anything ssh takes: a name from ~/.ssh/config, or user@host. The
# user there must be root or may use sudo without a password.

if [ -z "${BASH_VERSION:-}" ]; then
	echo "Run this script with bash: bash $0" >&2
	exit 1
fi

set -Eeuo pipefail

SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

SERVER_REPO=ghcr.io/neodeskapp/neopbx

CHECKOUT=""
HOST=""
REMOTE_DIR=/var/tmp/neopbx-update
INSTALL_DIR=/opt/neopbx
PORT=3376
MODE=update
FORCE=false
KEEP=false
DRY_RUN=false
TIMEOUT=240
SUDO=()
WORK=""
COPIED=false

if [ -t 1 ] && [ -z "${NO_COLOR:-}" ] && [ "${TERM:-}" != dumb ]; then
	RED=$'\033[0;31m' GREEN=$'\033[0;32m' YELLOW=$'\033[0;33m' BOLD=$'\033[1m' NC=$'\033[0m'
else
	RED="" GREEN="" YELLOW="" BOLD="" NC=""
fi

say() { printf '%s\n' "$*"; }
step() { printf '%s==>%s %s\n' "$BOLD" "$NC" "$*"; }
ok() { printf '%sOK%s  %s\n' "$GREEN" "$NC" "$*"; }
warn() { printf '%sWARNING:%s %s\n' "$YELLOW" "$NC" "$*" >&2; }
# die MESSAGE [WHAT TO DO...]: the error, then one line for each hint
die() {
	printf '%sERROR:%s %s\n' "$RED" "$NC" "$1" >&2
	shift
	local line
	for line in "$@"; do
		printf '  %s\n' "$line" >&2
	done
	exit 1
}

usage() {
	cat <<'EOF'
Usage: remote-update.sh [options] HOST

Builds the server's and Asterisk's images from a checkout, copies them to HOST
over ssh and runs neopbx-docker.sh update there (or the installer with
--install). Then it waits until the server answers with the checkout's
version and is connected to Asterisk.

HOST is anything ssh takes: a name from ~/.ssh/config or user@host. The user
there must be root or may use sudo without a password.

Options:
  --checkout DIR      The checkout to build from (default: the one this script is in)
  --dir DIR           NeoPBX's install folder on HOST (default /opt/neopbx)
  --remote-dir DIR    Where the images and the install files go on HOST
                      (default /var/tmp/neopbx-update; removed after a good update)
  --port PORT         The server's port on HOST, for the health check (default 3376)
  --install           Install instead of update: runs install.sh --images-from --load-unchecked-images --yes
  --force             update: recreate Asterisk even while calls are up
  --timeout SECONDS   How long to wait for health (default 240)
  --keep-images       Leave the copied tarballs on HOST
  --dry-run, -n       Print the commands, run none of them
  --help, -h          This text
EOF
}

# safe_path NAME VALUE: an absolute path of plain characters, not /. The
# folders go into commands the remote shell reads.
safe_path() {
	[ "${2%/}" != "" ] || die "$1 cannot be /."
	[[ "$2" =~ ^/[A-Za-z0-9._/-]+$ ]] || die "$1 takes an absolute path of letters, digits, dots, dashes, underscores and slashes, not \"$2\"."
	case "/$2/" in */../*) die "$1 takes a path without \"..\", not \"$2\"." ;; esac
}

parse_args() {
	while [ $# -gt 0 ]; do
		case "$1" in
		--checkout) CHECKOUT=${2:?--checkout needs a folder}; shift ;;
		--dir) INSTALL_DIR=${2:?--dir needs a folder}; shift ;;
		--remote-dir) REMOTE_DIR=${2:?--remote-dir needs a folder}; shift ;;
		--port) PORT=${2:?--port needs a number}; shift ;;
		--install) MODE=install ;;
		--force) FORCE=true ;;
		--timeout) TIMEOUT=${2:?--timeout needs seconds}; shift ;;
		--keep-images) KEEP=true ;;
		--dry-run | -n) DRY_RUN=true ;;
		--help | -h) MODE=help ;;
		-*) die "Unknown option: $1" "remote-update.sh --help lists the options." ;;
		*)
			[ -z "$HOST" ] || die "Name one host, not \"$HOST\" and \"$1\"."
			HOST=$1
			;;
		esac
		shift
	done
	[ "$MODE" = help ] && return
	[ -n "$HOST" ] || die "Name the host to update." "remote-update.sh --help lists the options."
	# ssh and scp read a colon as the start of a path and a leading dash as
	# an option; IPv6 addresses go through a name in ~/.ssh/config
	[[ "$HOST" =~ ^[A-Za-z0-9_][A-Za-z0-9._@-]*$ ]] ||
		die "The host takes letters, digits, dots, dashes, underscores and @, not \"$HOST\"." \
			"For an IPv6 address, give it a name in ~/.ssh/config."
	INSTALL_DIR=${INSTALL_DIR%/}
	REMOTE_DIR=${REMOTE_DIR%/}
	safe_path --dir "${INSTALL_DIR:-/}"
	safe_path --remote-dir "${REMOTE_DIR:-/}"
	case "$PORT" in '' | *[!0-9]* | ??????*) die "--port takes a number from 1 to 65535." ;; esac
	{ [ "$((10#$PORT))" -ge 1 ] && [ "$((10#$PORT))" -le 65535 ]; } || die "--port takes a number from 1 to 65535."
	case "$TIMEOUT" in '' | *[!0-9]* | ??????*) die "--timeout takes seconds, at most 99999." ;; esac
	if [ "$MODE" = install ] && [ "$FORCE" = true ]; then
		die "--force goes with an update, not with --install."
	fi
	CHECKOUT=${CHECKOUT:-$SCRIPT_DIR/..}
	[ -d "$CHECKOUT" ] || die "The checkout $CHECKOUT is not a folder."
	CHECKOUT=$(cd "$CHECKOUT" && pwd)
}

# quote ARG...: the arguments as one line a shell reads back as the same
# words
quote() {
	local out="" a
	for a in "$@"; do
		out+=$(printf '%q' "$a")" "
	done
	printf '%s\n' "${out% }"
}

# run CMD...: runs a command here, or prints it in a dry run
run() {
	if [ "$DRY_RUN" = true ]; then
		printf '+ %s\n' "$(quote "$@")"
		return
	fi
	"$@"
}

# on_host CMD...: runs a command on the host over ssh, or prints it in a
# dry run as "on HOST: CMD". BatchMode: ssh never waits for a password
# nobody types.
on_host() {
	if [ "$DRY_RUN" = true ]; then
		printf '+ on %s: %s\n' "$HOST" "$(quote "$@")"
		return
	fi
	ssh -o BatchMode=yes "$HOST" "$(quote "$@")"
}

check_checkout() {
	local f
	for f in VERSION docker/Dockerfile docker/asterisk/get.sh docker/asterisk/ref.sh \
		install/compose.yml install/neopbx-docker.sh install/install.sh; do
		[ -f "$CHECKOUT/$f" ] || die "$CHECKOUT is not a NeoPBX checkout: $f is missing."
	done
	VERSION=$(tr -d '[:space:]' <"$CHECKOUT/VERSION")
	[[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+([-+][A-Za-z0-9.-]+)?$ ]] || die "$CHECKOUT/VERSION holds no version."
	SERVER_IMAGE=$SERVER_REPO:$VERSION
	ASTERISK_IMAGE=$("$CHECKOUT/docker/asterisk/ref.sh" --image)
	if [ -n "$(git -C "$CHECKOUT" status --porcelain --untracked-files=no 2>/dev/null)" ]; then
		warn "$CHECKOUT has changes that are not committed; they go into the images."
	fi
}

check_tools() {
	[ "$DRY_RUN" = true ] && return
	local t
	for t in docker ssh scp gzip git; do
		command -v "$t" >/dev/null 2>&1 || die "$t is missing here."
	done
	docker info >/dev/null 2>&1 || die "Docker does not answer here."
}

# docker_arch MACHINE: Docker's name for a uname -m
docker_arch() {
	case "$1" in
	x86_64 | amd64) echo amd64 ;;
	aarch64 | arm64) echo arm64 ;;
	*) echo "$1" ;;
	esac
}

# check_host: ssh works, sudo works, and the host has this machine's
# architecture (get.sh pulls or builds Asterisk for this machine only)
check_host() {
	step "Checking $HOST"
	local answer
	answer=$(on_host sh -c 'id -u && uname -m') || die "ssh $HOST does not answer." \
		"Check that ssh -o BatchMode=yes $HOST works without a password."
	if [ "$DRY_RUN" = true ]; then
		printf '%s\n' "$answer"
		SUDO=(sudo -n)
		return
	fi
	local uid machine here there
	uid=${answer%%$'\n'*}
	machine=${answer##*$'\n'}
	if [ "$uid" = 0 ]; then
		SUDO=()
	else
		SUDO=(sudo -n)
		on_host sudo -n true >/dev/null 2>&1 || die "The user on $HOST may not use sudo without a password."
	fi
	here=$(docker version -f '{{.Server.Arch}}')
	there=$(docker_arch "$machine")
	[ "$here" = "$there" ] || die "$HOST runs on $there, this machine builds for $here." \
		"Run this script on a machine with the same architecture."
	ok "$HOST answers ($there)"
}

build_images() {
	step "Building $SERVER_IMAGE"
	run docker build -f "$CHECKOUT/docker/Dockerfile" -t "$SERVER_IMAGE" "$CHECKOUT"
	step "Getting $ASTERISK_IMAGE"
	if [ "$DRY_RUN" = true ]; then
		run "$CHECKOUT/docker/asterisk/get.sh"
	else
		"$CHECKOUT/docker/asterisk/get.sh" >/dev/null
	fi
}

# needs_copy IMAGE: the host lacks the image, or has another build under
# its name
needs_copy() {
	[ "$DRY_RUN" = true ] && return 0
	local here there
	here=$(docker image inspect -f '{{.Id}}' "$1")
	there=$(on_host "${SUDO[@]}" docker image inspect -f '{{.Id}}' "$1" 2>/dev/null || true)
	[ "$here" != "$there" ]
}

# The upload folder on the host ($1) holds the scripts that run as root
# there and the images it loads, and its default is under /var/tmp, where
# any user may create it first. The script makes it, refuses a link or a
# folder of another user, closes it to everyone else and empties it.
# shellcheck disable=SC2016 # $1 is the host shell's
PREPARE_REMOTE_DIR='mkdir -p -m 0700 "$1" && [ ! -L "$1" ] && [ -O "$1" ] && chmod 0700 "$1" && rm -rf "$1/images" "$1/install" && mkdir "$1/images" "$1/install"'

# copy_images saves the images that the host lacks and copies them with
# the checkout's install files. The server's image always goes, so the
# manager has at least one tarball to load.
copy_images() {
	WORK=$(mktemp -d)
	local tarballs=() name image
	for name in server asterisk; do
		image=$SERVER_IMAGE
		[ "$name" = asterisk ] && image=$ASTERISK_IMAGE
		if [ "$name" = asterisk ] && ! needs_copy "$image"; then
			ok "$HOST has $image already"
			continue
		fi
		step "Saving $image"
		if [ "$DRY_RUN" = true ]; then
			printf '+ %s | gzip -1 > %s\n' "$(quote docker save "$image")" "$(quote "$WORK/$name.tar.gz")"
		else
			docker save "$image" | gzip -1 >"$WORK/$name.tar.gz"
		fi
		tarballs+=("$WORK/$name.tar.gz")
	done
	step "Copying to $HOST:$REMOTE_DIR"
	on_host sh -c "$PREPARE_REMOTE_DIR" sh "$REMOTE_DIR" ||
		die "$HOST:$REMOTE_DIR is not a folder of the ssh user's own." \
			"Remove it on the host, or choose another one with --remote-dir."
	run scp -q -o BatchMode=yes "${tarballs[@]}" "$HOST:$REMOTE_DIR/images/"
	run scp -q -o BatchMode=yes "$CHECKOUT/install/compose.yml" "$CHECKOUT/install/neopbx-docker.sh" \
		"$CHECKOUT/install/install.sh" "$HOST:$REMOTE_DIR/install/"
	COPIED=true
}

# apply runs the manager's update, or the installer, on the host. Run from
# the copied install folder, the manager first copies its compose.yml and
# itself into the install folder (docs/install.md, "Update").
apply() {
	if [ "$MODE" = install ]; then
		step "Installing NeoPBX on $HOST"
		on_host "${SUDO[@]}" bash "$REMOTE_DIR/install/install.sh" --images-from "$REMOTE_DIR/images" --load-unchecked-images \
			--dir "$INSTALL_DIR" --timeout "$TIMEOUT" --yes
	else
		local force=()
		[ "$FORCE" = true ] && force=(--force)
		step "Updating NeoPBX on $HOST"
		on_host "${SUDO[@]}" bash "$REMOTE_DIR/install/neopbx-docker.sh" update --images-from "$REMOTE_DIR/images" --load-unchecked-images \
			--dir "$INSTALL_DIR" --timeout "$TIMEOUT" "${force[@]}"
	fi
}

# health_ok ANSWER: the answer of GET /api/health names this version and
# a link to Asterisk
health_ok() {
	grep -qF "\"version\":\"$VERSION\"" <<<"$1" && grep -qF '"asterisk":"connected"' <<<"$1"
}

# wait_health asks the server on the host's loopback until it runs the
# checkout's version and is connected to Asterisk
wait_health() {
	step "Waiting for $VERSION on $HOST"
	local url="http://127.0.0.1:$PORT/api/health" answer="" deadline=$((SECONDS + TIMEOUT))
	if [ "$DRY_RUN" = true ]; then
		on_host curl -fsS --max-time 5 "$url"
		return
	fi
	while :; do
		answer=$(on_host curl -fsS --max-time 5 "$url" 2>/dev/null || true)
		if health_ok "$answer"; then
			ok "$HOST runs $VERSION and is connected to Asterisk"
			return
		fi
		[ "$SECONDS" -lt "$deadline" ] || die "$HOST does not report $VERSION connected to Asterisk after $TIMEOUT seconds." \
			"Its answer: ${answer:-none}" \
			"Look on the host: sudo bash $INSTALL_DIR/neopbx-docker.sh status"
		sleep 2
	done
}

cleanup_host() {
	if [ "$KEEP" = true ]; then
		ok "The tarballs stay in $HOST:$REMOTE_DIR/images"
		return
	fi
	step "Removing the copied files on $HOST"
	on_host rm -rf "$REMOTE_DIR/images" "$REMOTE_DIR/install"
}

# finish STATUS: removes the local tarballs; after a failure it says what
# stays on the host
finish() {
	if [ -n "${WORK:-}" ]; then
		rm -rf "$WORK"
	fi
	if [ "$1" != 0 ] && [ "$COPIED" = true ]; then
		printf '  %s\n' "The images and install files stay in $HOST:$REMOTE_DIR for a second try." >&2
	fi
}

main() {
	parse_args "$@"
	if [ "$MODE" = help ]; then
		usage
		return
	fi
	check_checkout
	check_tools
	[ "$DRY_RUN" = true ] && say "Dry run: these commands would run."
	trap 'finish $?' EXIT
	check_host
	build_images
	copy_images
	apply
	wait_health
	cleanup_host
	[ "$DRY_RUN" = true ] || ok "Done: $HOST runs NeoPBX $VERSION from $CHECKOUT"
}

# Sourced by the tests: functions only
if [ "${BASH_SOURCE[0]}" = "$0" ]; then
	main "$@"
fi
