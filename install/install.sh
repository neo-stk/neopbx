#!/bin/bash
#
# NeoPBX installer for Debian 12 and 13 and Ubuntu 22.04 and 24.04. It
# checks the system, installs Docker from Docker's own repository when it is
# missing (after asking), and hands over to neopbx-docker.sh, which installs
# NeoPBX on Docker Compose into /opt/neopbx. With --native it hands over to
# neopbx.sh instead, which installs the server and Asterisk as two systemd
# units without Docker. docs/install.md describes both.
#
#   sudo bash install/install.sh --images-from DIR   images made by docker save
#   sudo bash install/install.sh --pull              images from ghcr.io
#   sudo bash install/install.sh --native --from DIR the server binary and the Asterisk tarball
#   sudo bash install/install.sh --native --download the build of main neopbx.sh pins
#   sudo bash install/install.sh --help
#
# A release (--release VERSION) is downloaded from GitHub and checked: the
# signature of its SHA256SUMS with the public key below, then each file it
# uses against SHA256SUMS (docs/updates.md). Where NeoPBX is installed
# already, the release's manager updates it to that release instead.

if [ -z "${BASH_VERSION:-}" ]; then
	echo "Run this script with bash: sudo bash $0" >&2
	exit 1
fi

set -Eeuo pipefail

VERSION="1.4.1-dev.35"
# The script's folder; the current one when it comes through a pipe
SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]:-$0}")" 2>/dev/null && pwd) || SCRIPT_DIR=$PWD

# The same ed25519 public key as neopbx-server/updater/release-key.pub
RELEASE_KEY="-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAQFt6U8jEDRTL3/8aPE20bzftW8H5i4O0rSdeSU2tsaY=
-----END PUBLIC KEY-----"
RELEASES_URL=${RELEASES_URL:-https://github.com/neo-stk/neopbx/releases/download}

# The fingerprint of Docker's repository key (docs.docker.com/engine/install)
DOCKER_KEY_FINGERPRINT=9DC858229FC7DD38854AE2D88D81803C0EBFCD88

MODE=release
RELEASE=""
NATIVE=false
ASSUME_YES=false
ANY_OS=false
PASS=()

if [ -t 1 ] && [ -z "${NO_COLOR:-}" ] && [ "${TERM:-}" != dumb ]; then
	RED=$'\033[0;31m' GREEN=$'\033[0;32m' YELLOW=$'\033[0;33m' BOLD=$'\033[1m' NC=$'\033[0m'
else
	RED="" GREEN="" YELLOW="" BOLD="" NC=""
fi

say() { printf '%s\n' "$*"; }
step() { printf '%s==>%s %s\n' "$BOLD" "$NC" "$*"; }
ok() { printf '%sOK%s  %s\n' "$GREEN" "$NC" "$*"; }
warn() { printf '%sWARNING:%s %s\n' "$YELLOW" "$NC" "$*" >&2; }
die() {
	printf '%sERROR:%s %s\n' "$RED" "$NC" "$1" >&2
	shift
	local line
	for line in "$@"; do
		printf '  %s\n' "$line" >&2
	done
	# Inside $(...) this ends only the subshell; the line that used it then
	# fails too, and its fault report would follow this error. The mark
	# (trap_faults) says the error was told.
	[ "${BASH_SUBSHELL:-0}" = 0 ] || [ -z "${TOLD:-}" ] ||
		printf 'told\n' >&"$TOLD" || true
	exit 1
}

usage() {
	cat <<EOF
NeoPBX installer $VERSION

Usage: sudo bash install.sh [--images-from DIR | --pull] [options]
       sudo bash install.sh --native [--from DIR | --download] [options]

On Docker Compose, where the images come from:
  --images-from DIR   Load the server's and Asterisk's images from tarballs made by
                      docker save (*.tar, *.tar.gz) in DIR, checked first against a
                      release's SHA256SUMS and SHA256SUMS.sig there
  --load-unchecked-images  With --images-from: load tarballs without a release's
                      SHA256SUMS, images you built or trust yourself
  --pull              Pull them from ghcr.io/neo-stk
  --release VERSION   Check and install a signed release (also with --native).

Without Docker, two systemd units (--native), where the build comes from:
  --from DIR          The server binary (neopbx-server-*-linux-ARCH) and the Asterisk
                      tarball (neopbx-asterisk-*-linux-ARCH.tar.gz), each with its .sha256
  --download          The build of main neopbx.sh pins, from ghcr.io, checked against
                      the SHA-256 neopbx.sh names

Options:
  --dir DIR           Install folder (default /opt/neopbx; Docker only)
  --no-setup          Leave the owner account to the console's first-run page
  --owner NAME        User name of the owner account (default owner)
  --timeout SECONDS   How long to wait for the containers to be healthy (default 240)
  --yes, -y           Answer yes to every question (installing Docker too)
  --any-os            Go on on a system other than Debian 12/13 or Ubuntu 22.04/24.04
EOF
}

parse_args() {
	while [ $# -gt 0 ]; do
		case "$1" in
		--images-from)
			MODE=images
			PASS+=(--images-from "$(cd "${2:?--images-from needs a folder}" && pwd)")
			shift
			;;
		--pull) MODE=pull PASS+=(--pull) ;;
		--native) NATIVE=true ;;
		--from)
			MODE=from
			PASS+=(--from "$(cd "${2:?--from needs a folder}" && pwd)")
			shift
			;;
		--download) MODE=download PASS+=(--download) ;;
		--release)
			MODE=release
			if [ $# -gt 1 ] && [ "${2#-}" = "$2" ]; then
				RELEASE=$2
				shift
			fi
			;;
		--dir | --owner | --timeout)
			PASS+=("$1" "${2:?$1 needs a value}")
			shift
			;;
		--no-setup) PASS+=(--no-setup) ;;
		--load-unchecked-images) PASS+=(--load-unchecked-images) ;;
		--yes | -y) ASSUME_YES=true PASS+=(--yes) ;;
		--any-os) ANY_OS=true ;;
		--help | -h)
			usage
			exit 0
			;;
		*) die "Unknown argument: $1" "install.sh --help lists the options." ;;
		esac
		shift
	done
	case "$NATIVE $MODE" in
	"true images" | "true pull") die "--images-from and --pull are for the Docker install; with --native use --from or --download." ;;
	"false from" | "false download") die "--from and --download go with --native." ;;
	esac
	if [ "$NATIVE" = true ]; then
		local a
		for a in "${PASS[@]}"; do
			[ "$a" != --dir ] || die "--dir is for the Docker install; the native install has fixed folders."
		done
	fi
}

ask() {
	[ "$ASSUME_YES" = true ] && return 0
	if ! (: </dev/tty) 2>/dev/null; then
		warn "$1 There is no terminal to answer on; pass --yes to agree."
		return 1
	fi
	local answer
	printf '%s [y/N] ' "$1" >/dev/tty
	read -r answer </dev/tty || answer=""
	case "$answer" in y | Y | yes | Yes | YES) return 0 ;; esac
	return 1
}

# check_os FILE: Debian 12 or 13, Ubuntu 22.04 or 24.04, from os-release
check_os() {
	local file=${1:-/etc/os-release} id="" version="" name=""
	[ -r "$file" ] || die "$file is missing, so this system is not one the installer knows."
	id=$(sed -n 's/^ID=//p' "$file" | tr -d '"')
	version=$(sed -n 's/^VERSION_ID=//p' "$file" | tr -d '"')
	name=$(sed -n 's/^PRETTY_NAME=//p' "$file" | tr -d '"')
	case "$id $version" in
	"debian 12" | "debian 13" | "ubuntu 22.04" | "ubuntu 24.04")
		ok "System: ${name:-$id $version}"
		return 0
		;;
	esac
	if [ "$ANY_OS" = true ]; then
		warn "${name:-$id $version} is not Debian 12/13 or Ubuntu 22.04/24.04; going on (--any-os)."
		return 0
	fi
	die "NeoPBX installs on Debian 12 and 13 and Ubuntu 22.04 and 24.04, not on ${name:-$id $version}." \
		"To try anyway: --any-os"
}

# verify_sums DIR KEYFILE: DIR/SHA256SUMS is signed (DIR/SHA256SUMS.sig, the
# 64 raw bytes of an ed25519 signature) with the key in KEYFILE
verify_sums() {
	local dir=$1 key=$2
	command -v openssl >/dev/null 2>&1 || die "openssl is missing; the installer needs it to check the release's signature."
	openssl pkeyutl -verify -pubin -inkey "$key" -rawin -in "$dir/SHA256SUMS" -sigfile "$dir/SHA256SUMS.sig" >/dev/null 2>&1
}

# check_sum DIR NAME: DIR/NAME has the SHA-256 that DIR/SHA256SUMS names
check_sum() {
	local dir=$1 name=$2 want got
	want=$(awk -v n="$name" '$2 == n {print $1}' "$dir/SHA256SUMS")
	[ -n "$want" ] || return 1
	got=$(sha256sum "$dir/$name" | cut -d' ' -f1)
	[ "$want" = "$got" ]
}

# fetch_release VERSION DIR NAME...: SHA256SUMS and its signature, checked
# with RELEASE_KEY, then each NAME, checked against it, into DIR
fetch_release() {
	local version=$1 dir=$2 name base
	shift 2
	[ -n "$RELEASE_KEY" ] || return 2
	base="$RELEASES_URL/v$version"
	printf '%s\n' "$RELEASE_KEY" >"$dir/release-key.pub"
	if ! curl -fsSL --proto '=https' --tlsv1.2 -o "$dir/SHA256SUMS" "$base/SHA256SUMS" ||
		! curl -fsSL --proto '=https' --tlsv1.2 -o "$dir/SHA256SUMS.sig" "$base/SHA256SUMS.sig"; then
		die "The release $version could not be downloaded from $base."
	fi
	verify_sums "$dir" "$dir/release-key.pub" ||
		die "The signature of the release $version does not check. Nothing was installed." \
			"Someone may have changed its files; report it at github.com/neo-stk/neopbx/issues."
	for name in "$@"; do
		curl -fsSL --proto '=https' --tlsv1.2 -o "$dir/$name" "$base/$name" || die "$name of the release $version could not be downloaded."
		check_sum "$dir" "$name" || die "$name of the release $version does not match its signed checksum. Nothing was installed."
	done
	ok "Release $version: signature and checksums check"
}

# install_release downloads the release's install files, checks them and
# runs the release's manager, which installs the builds that release pins
install_release() {
	if [ -z "$RELEASE_KEY" ]; then
		if [ "$NATIVE" = true ]; then
			die "This installer has no release key yet to check a release with, so it cannot install ${RELEASE:-a release}." \
				"To try NeoPBX now, install the build of main that neopbx.sh pins: --native --download," \
				"or a server binary and an Asterisk tarball you have: --native --from DIR"
		fi
		die "This installer has no release key yet to check a release with, so it cannot install ${RELEASE:-a release}." \
			"To try NeoPBX now, use images you have: --images-from DIR (tarballs made by docker save)," \
			"or pull the builds of main from the registry: --pull"
	fi
	[ -n "$RELEASE" ] || die "Name the release to install: --release VERSION"
	local dir
	dir=$(mktemp -d)
	RELEASE_STAGE=$dir
	trap 'rm -rf "$RELEASE_STAGE"' EXIT
	if [ "$NATIVE" = true ]; then
		fetch_release "$RELEASE" "$dir" neopbx.sh
		SCRIPT_DIR=$dir
		PASS+=(--download)
	else
		fetch_release "$RELEASE" "$dir" neopbx-docker.sh compose.yml
		SCRIPT_DIR=$dir
		PASS+=(--pull)
	fi
}

apt_install() {
	DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends "$@" >/dev/null
}

# install_docker installs Docker Engine and the compose plugin from Docker's
# apt repository, after checking the repository key's fingerprint.
install_docker() {
	command -v apt-get >/dev/null 2>&1 || die "apt-get is missing; install Docker by hand: https://docs.docker.com/engine/install/"
	local id codename arch key
	id=$(sed -n 's/^ID=//p' /etc/os-release | tr -d '"')
	codename=$(sed -n 's/^VERSION_CODENAME=//p' /etc/os-release | tr -d '"')
	arch=$(dpkg --print-architecture)
	step "Installing Docker from Docker's repository (download.docker.com)"
	apt-get update -q >/dev/null
	apt_install ca-certificates curl gnupg
	install -m 0755 -d /etc/apt/keyrings
	key=/etc/apt/keyrings/docker.asc
	curl -fsSL "https://download.docker.com/linux/$id/gpg" -o "$key.new" ||
		die "Could not download Docker's repository key."
	if ! grep -q "^fpr:::::::::$DOCKER_KEY_FINGERPRINT:" <<<"$(gpg --show-keys --with-colons "$key.new" 2>/dev/null)"; then
		rm -f "$key.new"
		die "Docker's repository key does not have the fingerprint $DOCKER_KEY_FINGERPRINT."
	fi
	mv "$key.new" "$key"
	chmod a+r "$key"
	printf 'deb [arch=%s signed-by=%s] https://download.docker.com/linux/%s %s stable\n' \
		"$arch" "$key" "$id" "$codename" >/etc/apt/sources.list.d/docker.list
	apt-get update -q >/dev/null
	apt_install docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
	systemctl enable --now docker >/dev/null 2>&1 || true
	docker info >/dev/null 2>&1 || die "Docker was installed but does not answer." "Look: systemctl status docker"
	ok "Docker $(docker version --format '{{.Server.Version}}') with Compose $(docker compose version --short)"
}

check_docker() {
	if command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1; then
		docker info >/dev/null 2>&1 || die "Docker does not answer." "Start it: systemctl start docker"
		ok "Docker $(docker version --format '{{.Server.Version}}' 2>/dev/null) with Compose $(docker compose version --short)"
		return
	fi
	if command -v docker >/dev/null 2>&1; then
		die "Docker is installed but its compose plugin is missing." \
			"Install it: apt-get install docker-compose-plugin (Docker's repository)" \
			"or apt-get install docker-compose-v2 (Ubuntu's packages)."
	fi
	ask "Docker is missing. Install Docker Engine and its compose plugin from Docker's repository?" ||
		die "NeoPBX needs Docker." "Install it: https://docs.docker.com/engine/install/"
	install_docker
}

check_curl() {
	command -v curl >/dev/null 2>&1 && return
	ask "curl is missing; the installer needs it to make the owner account. Install it?" ||
		die "Install curl and run the installer again."
	apt-get update -q >/dev/null
	apt_install ca-certificates curl
}

# check_logrotate: a minimal system has none, and Asterisk's own log files,
# where they are on, would grow without end
check_logrotate() {
	[ ! -x "${LOGROTATE_BIN:-/usr/sbin/logrotate}" ] || return 0
	if ask "logrotate is missing; it keeps Asterisk's log files small. Install it?"; then
		if apt-get update -q >/dev/null && apt_install logrotate; then
			ok "Installed logrotate"
			return
		fi
		warn "logrotate could not be installed."
	fi
	warn "Install logrotate before you turn NEOPBX_ASTERISK_LOG_FILES on: apt-get install logrotate"
}

# check_native: what the native install needs besides curl: systemd as the
# service manager and the tools neopbx.sh calls
check_native() {
	[ -d /run/systemd/system ] || die "This system does not run systemd, which the native install needs." \
		"Use the Docker install: install.sh without --native"
	local tool missing=()
	for tool in systemctl journalctl tar gzip sha256sum setpriv useradd timeout; do
		command -v "$tool" >/dev/null 2>&1 || missing+=("$tool")
	done
	[ ${#missing[@]} -eq 0 ] || die "The native install needs these commands, which are missing: ${missing[*]}."
	check_logrotate
	ok "systemd $(systemctl --version | awk 'NR == 1 {print $2}')"
}

# already_installed: NeoPBX is in the folder this install would take (the
# Docker install's, or the native install's fixed one)
already_installed() {
	if [ "$NATIVE" = true ]; then
		[ -f /opt/neopbx/bin/neopbx-server ] || [ -f /etc/systemd/system/neopbx.service ]
		return
	fi
	local dir=/opt/neopbx a prev=""
	for a in "${PASS[@]}"; do
		[ "$prev" != --dir ] || dir=$a
		prev=$a
	done
	[ -f "$dir/compose.yml" ]
}

# version_older A B: version A comes before B, as SemVer orders them (a
# pre-release before its release, numeric identifiers as numbers)
version_older() {
	local va=$1 vb=$2 ca cb pa="" pb="" i x y
	ca=${va%%-*} cb=${vb%%-*}
	[ "$ca" = "$va" ] || pa=${va#*-}
	[ "$cb" = "$vb" ] || pb=${vb#*-}
	local IFS=.
	# shellcheck disable=SC2206
	local na=($ca) nb=($cb)
	for i in 0 1 2; do
		x=${na[i]:-0} y=${nb[i]:-0}
		[ "$x" -eq "$y" ] || { [ "$x" -lt "$y" ]; return; }
	done
	[ -n "$pa" ] || return 1
	[ -n "$pb" ] || return 0
	# shellcheck disable=SC2206
	local ia=($pa) ib=($pb)
	for ((i = 0; i < ${#ia[@]} && i < ${#ib[@]}; i++)); do
		x=${ia[i]} y=${ib[i]}
		[ "$x" != "$y" ] || continue
		if [[ $x =~ ^[0-9]+$ ]] && [[ $y =~ ^[0-9]+$ ]]; then
			[ "$x" -lt "$y" ]
			return
		fi
		[[ $x =~ ^[0-9]+$ ]] && return 0
		[[ $y =~ ^[0-9]+$ ]] && return 1
		[[ $x < $y ]]
		return
	done
	[ ${#ia[@]} -lt ${#ib[@]} ]
}

# installed_version: the version of the manager the install runs
installed_version() {
	local file
	if [ "$NATIVE" = true ]; then
		file=/opt/neopbx/neopbx.sh
	else
		local dir=/opt/neopbx a prev=""
		for a in "${PASS[@]}"; do
			[ "$prev" != --dir ] || dir=$a
			prev=$a
		done
		file=$dir/neopbx-docker.sh
	fi
	sed -n 's/^VERSION="\(.*\)"$/\1/p' "$file" 2>/dev/null | head -n 1
}

# run_manager SCRIPT ARGUMENT...: the manager takes over. A downloaded one runs
# as a child, so its folder goes when it is done, also when only this script is
# told to end.
run_manager() {
	[ -n "${RELEASE_STAGE:-}" ] || exec bash "$@"
	local status=0
	trap : TERM HUP
	bash "$@" || status=$?
	exit "$status"
}

main() {
	parse_args "$@"
	say "${BOLD}NeoPBX installer $VERSION${NC}"
	if [ "$MODE" = release ] && [ -z "$RELEASE_KEY" ]; then
		install_release
	fi
	[ "$(id -u)" = 0 ] || die "Run the installer as root: sudo bash $0 $*"
	check_os /etc/os-release
	check_curl
	if [ "$MODE" = release ]; then
		install_release
	fi
	# A release over an install: the release's manager updates it
	local verb=install
	if [ "$MODE" = release ] && already_installed; then
		verb=update
		say "NeoPBX is installed here already: updating it to the release $RELEASE."
		local have
		have=$(installed_version)
		if [ -n "$have" ] && version_older "$RELEASE" "$have"; then
			warn "$RELEASE is older than the installed $have. A server older than the one that last ran refuses its database; the way back from an update is rollback."
		fi
	fi
	if [ "$NATIVE" = true ]; then
		[ -f "$SCRIPT_DIR/neopbx.sh" ] || die "neopbx.sh is not next to this script." \
			"Run it from a checkout of github.com/neo-stk/neopbx: sudo bash install/install.sh --native ..."
		check_native
		run_manager "$SCRIPT_DIR/neopbx.sh" "$verb" "${PASS[@]}"
	fi
	check_docker
	local manager="$SCRIPT_DIR/neopbx-docker.sh"
	if [ ! -f "$manager" ] || [ ! -f "$SCRIPT_DIR/compose.yml" ]; then
		die "neopbx-docker.sh and compose.yml are not next to this script." \
			"Run it from a checkout of github.com/neo-stk/neopbx: sudo bash install/install.sh ..."
	fi
	run_manager "$manager" "$verb" "${PASS[@]}"
}

# trap_faults: a command that fails where no check expects it ends the
# script under set -e; this says where and that the fault is the
# installer's, instead of ending without a word. Only the script itself,
# not a subshell, says it: a failure inside $(...) is said once, at the
# line that used it. TOLD is an open file with no name, which subshells
# share: die marks there that it told the error.
trap_faults() {
	local file
	if file=$(mktemp 2>/dev/null); then
		exec {TOLD}<>"$file"
		rm -f "$file"
	fi
	trap 'installer_fault "$LINENO" "$BASH_COMMAND" "$?"' ERR
}

# installer_fault LINE COMMAND STATUS
installer_fault() {
	[ "$BASH_SUBSHELL" = 0 ] || return 0
	[ -z "${TOLD:-}" ] || [ ! -s "/dev/fd/$TOLD" ] || return 0
	printf '%sERROR:%s %s stopped at line %s: %s failed (status %s).\n' "$RED" "$NC" \
		"$(basename "${BASH_SOURCE[1]:-$0}")" "$1" "$2" "$3" >&2
	printf '  This is a fault in the installer, not in your system. Report these lines at github.com/neo-stk/neopbx/issues\n' >&2
}

# Sourced by the tests: functions only
if [ "${BASH_SOURCE[0]:-$0}" = "$0" ]; then
	trap_faults
	main "$@"
fi
