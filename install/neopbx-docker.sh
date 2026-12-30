#!/bin/bash
#
# NeoPBX Docker manager: installs, updates, starts, stops and removes NeoPBX
# on Docker Compose. Two containers, the server and Asterisk, both on the
# host's network, with compose.yml, the settings file .env and the data
# folders in one folder (/opt/neopbx). docs/install.md describes it.
#
#   sudo bash neopbx-docker.sh install --images-from DIR
#   sudo bash neopbx-docker.sh help
#
# The first install normally runs through install.sh, which checks the
# system and installs Docker first.

if [ -z "${BASH_VERSION:-}" ]; then
	echo "Run this script with bash: sudo bash $0" >&2
	exit 1
fi

set -Eeuo pipefail

VERSION="1.4.1-dev.68"
SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
SCRIPT_PATH="$SCRIPT_DIR/$(basename "${BASH_SOURCE[0]}")"

# Asterisk's user and group in its image, and the server's user in its
# image (docker/Dockerfile, docker/asterisk/Dockerfile)
ASTERISK_ID=5060
SERVER_ID=5061
SERVER_CONTAINER=neopbx-server
ASTERISK_CONTAINER=neopbx-asterisk
# The SIP keeper (#2016) holds the web caller's calls while the server
# restarts; an update waits this long for it to hold none
KEEPER_CONTAINER=neopbx-sip-keeper
# Its second slot (#2319): an update recreates the free slot with the new
# image and drains the keeper in the other
KEEPER_CONTAINER_B=neopbx-sip-keeper-b
# What renew_keeper says the keeper runs: after a rollback it is not the new one
KEEPER_IMAGE="the new image"
KEEPER_WAIT=${KEEPER_WAIT:-60}
KEEPER_ANSWER=${KEEPER_ANSWER:-15}
FIRST_PASSWORD_FILE=first-owner-password
# The real-network smoke test (docs/real-network-test.md), off until
# realnet-timer on. Tests point UNIT_DIR at a scratch folder.
UNIT_DIR=/etc/systemd/system
REALNET_SERVICE=neopbx-realnet.service
REALNET_TIMER=neopbx-realnet.timer
DOCKER_UPDATE_SERVICE=neopbx-docker-update.service
DOCKER_UPDATE_PATH=neopbx-docker-update.path

# The same ed25519 public key as neopbx-server/updater/release-key.pub and
# install.sh: it checks a release's SHA256SUMS next to --images-from's
# tarballs
RELEASE_KEY="-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEAQFt6U8jEDRTL3/8aPE20bzftW8H5i4O0rSdeSU2tsaY=
-----END PUBLIC KEY-----"
RELEASES_URL=${RELEASES_URL:-https://github.com/neo-stk/neopbx/releases/download}

DIR=/opt/neopbx
COMMAND=""
TARGET=""
ASSUME_YES=false
FORCE=false
PURGE=false
# SIP_FIREWALL: true or false from --sip-firewall and --no-sip-firewall;
# empty keeps what the install has (sip_firewall_wanted)
SIP_FIREWALL=
IMAGES_FROM=""
# RELEASE: update --release VERSION; ARGS: the arguments, for the
# release's own manager
RELEASE=""
ARGS=()
LOAD_UNCHECKED=false
PULL=false
SETUP=true
OWNER=owner
FOLLOW=false
TAIL=200
HEALTH_TIMEOUT=240
PASSPHRASE_FILE=""
BACKUP_NAME=""
NO_BACKUP=false
WAIT_HINT=""
RESTORE_FILE=""
REALNET_ACTION=""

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
	# Inside $(...) this ends only the subshell; the line that used it then
	# fails too, and its fault report would follow this error. The mark
	# (trap_faults) says the error was told.
	[ "${BASH_SUBSHELL:-0}" = 0 ] || [ -z "${TOLD:-}" ] ||
		printf 'told\n' >&"$TOLD" || true
	# The checked copies of image tarballs go with the script
	[ "${BASH_SUBSHELL:-0}" != 0 ] || [ -z "${IMAGES_STAGE:-}" ] || rm -rf "$IMAGES_STAGE"
	exit 1
}

usage() {
	cat <<EOF
NeoPBX Docker manager $VERSION

Usage: neopbx-docker.sh COMMAND [options]

Commands:
  install                 Write $DIR, get the images, start NeoPBX, make the owner account
  update                  Get the images again; recreate the server, and Asterisk when its
                          image changed and no call is up. A new server image gets a backup
                          first (without keys, recordings, voicemail and faxes), kept as the
                          way back until the next such update
  rollback                The way back from the last update that replaced the server: its
                          images from before and the data of the backup it made
  status                  Containers, health, calls, where the console is
  logs [server|asterisk]  The containers' logs (--follow, --tail N)
  stop [server|asterisk]  Stop both, or one; Asterisk keeps running when only the server stops
  start [server|asterisk] Start both, or one
  uninstall               Remove the containers; the data stays unless --purge
  owner-password          Print the first owner password the install made
  backup                  Make a backup with the settings file, while NeoPBX runs
                          (--passphrase-file FILE encrypts it and adds the keys)
  restore FILE            Stop the server, restore the backup FILE (a safety backup
                          comes first), start the server again
  realnet-timer on|off|status
                          Run the real-network smoke test every night, stop that, or show
                          the timer and the last result (docs/real-network-test.md)
  version                 Print this script's version

Options:
  --dir DIR               Install folder (default /opt/neopbx)
  --release VERSION       update: to that release, its files checked with the release key
                          this script holds
  --images-from DIR       Load the images from tarballs made by docker save (*.tar, *.tar.gz),
                          checked first against a release's SHA256SUMS(.sig) in DIR
  --load-unchecked-images With --images-from: load tarballs without a release's SHA256SUMS,
                          images you built or trust yourself
  --pull                  Pull the images from the registry (the default for install and update)
  --no-setup              Leave the owner account to the console's first-run page
  --owner NAME            User name of the owner account the install makes (default owner)
  --force                 update, rollback: recreate Asterisk even while calls are up
  --no-backup             update: no backup before it, and so no way back
  --purge                 uninstall: also delete the data, the settings and the images
  --sip-firewall          install, update: drop blocked addresses' SIP packets in the
                          firewall (nftables) through a helper container of its own, the
                          only part with NET_ADMIN; kept by updates
  --no-sip-firewall       install, update: remove that helper and its table
  --yes, -y               Answer yes to every question
  --follow, -f            logs: keep following
  --tail N                logs: lines to show (default 200)
  --timeout SECONDS       How long to wait for the containers to be healthy (default 240)
  --passphrase-file FILE  backup, restore: the file with the backup's passphrase
  --name NAME             backup: a name for the backup
EOF
}

parse_args() {
	while [ $# -gt 0 ]; do
		case "$1" in
		install | update | rollback | status | logs | stop | start | uninstall | owner-password | backup | restore | realnet-timer | run-update-request | version | help)
			[ -z "$COMMAND" ] || die "Name one command, not \"$COMMAND\" and \"$1\"."
			COMMAND=$1
			if [ "$1" = restore ] && [ $# -gt 1 ] && [ "${2#-}" = "$2" ]; then
				RESTORE_FILE=$2
				shift
			fi
			if [ "$1" = realnet-timer ] && [ $# -gt 1 ]; then
				REALNET_ACTION=$2
				shift
			fi
			;;
		server | asterisk)
			TARGET=$1
			;;
		--dir) DIR=${2:?--dir needs a folder}; shift ;;
		--images-from) IMAGES_FROM=${2:?--images-from needs a folder}; shift ;;
		--release) RELEASE=${2:?--release needs a version}; shift ;;
		--load-unchecked-images) LOAD_UNCHECKED=true ;;
		--pull) PULL=true ;;
		--no-setup) SETUP=false ;;
		--owner) OWNER=${2:?--owner needs a name}; shift ;;
		--force) FORCE=true ;;
		--purge) PURGE=true ;;
		--sip-firewall) SIP_FIREWALL=true ;;
		--no-sip-firewall) SIP_FIREWALL=false ;;
		--yes | -y) ASSUME_YES=true ;;
		--follow | -f) FOLLOW=true ;;
		--tail) TAIL=${2:?--tail needs a number}; shift ;;
		--timeout) HEALTH_TIMEOUT=${2:?--timeout needs seconds}; shift ;;
		--passphrase-file) PASSPHRASE_FILE=${2:?--passphrase-file needs a file}; shift ;;
		--name) BACKUP_NAME=${2:?--name needs a name}; shift ;;
		--no-backup) NO_BACKUP=true ;;
		--help | -h) COMMAND=help ;;
		*) die "Unknown argument: $1" "neopbx-docker.sh help lists the commands and options." ;;
		esac
		shift
	done
	[ -n "$COMMAND" ] || COMMAND=help
	if [ -n "$RELEASE" ]; then
		[ "$COMMAND" = update ] || die "--release goes with update."
		[[ $RELEASE =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || die "--release takes a version such as 1.0.0, not \"$RELEASE\"."
	fi
	if [ -n "$IMAGES_FROM" ] && [ "$PULL" = true ]; then
		die "Use --images-from or --pull, not both."
	fi
	if [ "$LOAD_UNCHECKED" = true ] && [ -z "$IMAGES_FROM" ]; then
		die "--load-unchecked-images goes with --images-from."
	fi
	if [ -n "$TARGET" ]; then
		case "$COMMAND" in
		logs | stop | start) ;;
		*) die "\"$TARGET\" goes with logs, stop and start only." ;;
		esac
	fi
	case "$TAIL" in '' | *[!0-9]*) die "--tail takes a number." ;; esac
	if [ "$COMMAND" = realnet-timer ]; then
		case "$REALNET_ACTION" in
		on | off | status) ;;
		*) die "realnet-timer takes on, off or status." ;;
		esac
	fi
	if [ "$COMMAND" = restore ] && [ -z "$RESTORE_FILE" ]; then
		die "restore needs the backup file: neopbx-docker.sh restore FILE"
	fi
	if [ "$NO_BACKUP" = true ] && [ "$COMMAND" != update ]; then
		die "--no-backup goes with update only."
	fi
	if [ -n "$PASSPHRASE_FILE" ] && [ "$COMMAND" != backup ] && [ "$COMMAND" != restore ]; then
		die "--passphrase-file goes with backup and restore only."
	fi
	case "$HEALTH_TIMEOUT" in '' | *[!0-9]*) die "--timeout takes seconds." ;; esac
	DIR=${DIR%/}
	[ -n "$DIR" ] || die "--dir cannot be /."
	case "$DIR" in /*) ;; *) DIR=$PWD/$DIR ;; esac
	# The server's rule for user names; the name also goes into JSON as it is
	[[ "$OWNER" =~ ^[a-z0-9][a-z0-9._@-]{0,63}$ ]] ||
		die "--owner takes 1 to 64 lower-case letters, digits, dots, dashes, underscores and @, starting with a letter or digit."
}

need_root() {
	[ "$(id -u)" = 0 ] || die "Run this as root: sudo bash $0 $COMMAND"
}

# ask QUESTION: yes with --yes; on a terminal the answer; without one no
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

compose() {
	local files=(-f "$DIR/compose.yml")
	[ -f "$DIR/$FIREWALL_FILE" ] && files+=(-f "$DIR/$FIREWALL_FILE")
	docker compose --project-directory "$DIR" "${files[@]}" --env-file "$DIR/.env" "$@"
}

# The firewall helper (decision P154b): its own container, only with
# --sip-firewall, the only part with NET_ADMIN. A file of its own next to
# compose.yml, which an update replaces, keeps the choice.
FIREWALL_FILE=compose.sip-firewall.yml
FIREWALL_CONTAINER=neopbx-sip-firewall

# sip_firewall_wanted: as --sip-firewall or --no-sip-firewall say, else as
# the install has it
sip_firewall_wanted() {
	case "$SIP_FIREWALL" in
	true) return 0 ;;
	false) return 1 ;;
	esac
	[ -f "$DIR/$FIREWALL_FILE" ]
}

# firewall_compose IMAGE prints compose.sip-firewall.yml. The helper runs
# the server image's binary as root with NET_ADMIN alone, a read-only root
# and no volume but its socket's; its group is the server's, so the socket
# is too, and it answers the server's user alone. It keeps the table inet
# neopbx_sip_neopbx, also when it stops or starts again (decision P154c).
firewall_compose() {
	cat <<EOF
# Written by neopbx-docker.sh --sip-firewall; an update writes it again,
# --no-sip-firewall removes it (docs/security.md).
services:
  sip-firewall:
    image: $1
    container_name: $FIREWALL_CONTAINER
    network_mode: host
    restart: unless-stopped
    user: "0:5061"
    entrypoint: [/usr/local/bin/neopbx-server, sip-firewall, --socket, /run/neopbx-sip-firewall/sock,
      --instance, neopbx, --peer-uid, "5061", --asterisk-uid, "5060"]
    cap_drop: [ALL]
    cap_add: [NET_ADMIN]
    security_opt: [no-new-privileges:true]
    read_only: true
    volumes:
      - sip-firewall:/run/neopbx-sip-firewall
    stop_grace_period: 15s
    logging:
      driver: json-file
      options:
        max-size: 10m
        max-file: "5"
  server:
    depends_on:
      sip-firewall:
        condition: service_started
EOF
}

# apply_sip_firewall writes or removes the helper's file as wanted; the
# table of a removed helper is removed after it. FIREWALL_CHANGED says whether the
# helper came or went: the server looks for it when it starts.
FIREWALL_CHANGED=false
apply_sip_firewall() {
	if sip_firewall_wanted; then
		local image
		image=$(image_of server)
		[ -n "$image" ] || die "compose.yml names no server image."
		[ -f "$DIR/$FIREWALL_FILE" ] || FIREWALL_CHANGED=true
		firewall_compose "$image" >"$DIR/$FIREWALL_FILE"
		return
	fi
	[ -f "$DIR/$FIREWALL_FILE" ] || return 0
	FIREWALL_CHANGED=true
	step "Removing the firewall helper"
	compose rm --stop --force sip-firewall >/dev/null 2>&1 || true
	remove_firewall_table
	rm -f "$DIR/$FIREWALL_FILE"
}

# remove_firewall_table removes the helper's table, which it keeps when it
# stops, through a one-off container with NET_ADMIN alone
remove_firewall_table() {
	local image=${1:-}
	[ -n "$image" ] || image=$(image_of server)
	[ -n "$image" ] || return 0
	docker run --rm --network host --cap-drop ALL --cap-add NET_ADMIN --entrypoint /bin/sh "$image" -c \
		'nft list table inet neopbx_sip_neopbx >/dev/null 2>&1 && nft delete table inet neopbx_sip_neopbx || true' >/dev/null 2>&1 || true
}

# The meetings fence (#2407): with the profile meetings-dial-in, its own
# container with NET_ADMIN alone keeps LiveKit SIP's RTP ports to this
# machine with the table inet neopbx_meetings_neopbx, which it keeps when
# it stops, and a mark in the volume meetings-fence while it holds them.
# LiveKit SIP starts only behind a fresh mark for its ports.
FENCE_CONTAINER=neopbx-meetings-fence
FENCE_VOLUME=neopbx_meetings-fence
SIP_CONTAINER=neopbx-livekit-sip

# dial_in_profile: .env turns on the profile meetings-dial-in
dial_in_profile() {
	local p
	p=$(env_get COMPOSE_PROFILES)
	grep -qx meetings-dial-in <<<"$(tr -d ' ' <<<"$p" | tr , '\n')"
}

# check_meetings_fence: with dial-in, nftables must take the fence's table
# (checked, not written), else the install or update stops before it
# starts or replaces a container: LiveKit SIP would not start without it
check_meetings_fence() {
	dial_in_profile || return 0
	local image out
	image=$(image_of server)
	[ -n "$image" ] || die "compose.yml names no server image."
	if ! out=$(docker run --rm --network host --cap-drop ALL --cap-add NET_ADMIN \
		--entrypoint /usr/local/bin/neopbx-server "$image" meetings-fence --try 2>&1); then
		die "Dial-in by phone needs nftables on this host, which keeps LiveKit SIP's RTP ports to this machine: ${out:-no answer}" \
			"Use a kernel with nf_tables, or remove meetings-dial-in from COMPOSE_PROFILES in $DIR/.env."
	fi
	ok "nftables takes the meetings fence's table"
}

# apply_meetings_fence, after the server is healthy (the fence reads the
# sip.yaml it writes): with dial-in, the fence starts or takes its new
# image. Without, LiveKit SIP goes first, which ends dial-in calls, then
# the fence with its table and mark.
apply_meetings_fence() {
	if dial_in_profile; then
		step "Updating the meetings fence"
		compose up -d --no-deps meetings-fence
		wait_healthy "$FENCE_CONTAINER"
		return
	fi
	if docker inspect "$SIP_CONTAINER" >/dev/null 2>&1; then
		step "Removing LiveKit SIP: dial-in is off"
		docker rm -f "$SIP_CONTAINER" >/dev/null 2>&1 || true
	fi
	if docker inspect "$FENCE_CONTAINER" >/dev/null 2>&1; then
		step "Removing the meetings fence"
		docker rm -f "$FENCE_CONTAINER" >/dev/null 2>&1 || true
	fi
	remove_fence_table
}

# remove_fence_table removes the fence's table, which it keeps when it
# stops, and its mark while the volume is there, through a one-off
# container with NET_ADMIN alone
remove_fence_table() {
	local image=${1:-} volume=()
	[ -n "$image" ] || image=$(image_of server)
	[ -n "$image" ] || return 0
	# Only a volume compose made: docker run would make a plain one
	docker volume inspect "$FENCE_VOLUME" >/dev/null 2>&1 && volume=(-v "$FENCE_VOLUME:/run/neopbx-meetings-fence")
	docker run --rm --network host --cap-drop ALL --cap-add NET_ADMIN --user 0:0 "${volume[@]}" \
		--entrypoint /usr/local/bin/neopbx-server "$image" meetings-fence --remove >/dev/null 2>&1 || true
}

# The meetings' services (#2449), in the order they start; the fence has
# its own step (apply_meetings_fence). An update brings each service of a
# profile that is on to what compose.yml and .env say, and removes those
# of profiles that are off. Replacing or removing a running one ends live
# meetings (LiveKit), dial-in calls (LiveKit SIP) or recordings (Egress),
# so it waits for none to be live, as the native install does; --force
# goes ahead.
MEETINGS_SERVICES="valkey livekit livekit-sip egress"
MEETINGS_UP=()
MEETINGS_GONE=()

# meetings_container SERVICE: its container's name
meetings_container() { printf 'neopbx-%s\n' "$1"; }

# meetings_plan sets MEETINGS_UP, the services of profiles that are on
# whose container is missing, stopped or made from another configuration
# or image than compose.yml and .env name, and MEETINGS_GONE, the
# containers of services whose profile is off
meetings_plan() {
	MEETINGS_UP=()
	MEETINGS_GONE=()
	local active svc c want have
	active=$(compose config --services 2>/dev/null) || die "docker compose config fails." "Check it: cd $DIR && docker compose config"
	for svc in $MEETINGS_SERVICES; do
		c=$(meetings_container "$svc")
		if grep -qx "$svc" <<<"$active"; then
			want=$(compose config --hash "$svc" 2>/dev/null | awk '{print $2}')
			have=$(docker inspect -f '{{index .Config.Labels "com.docker.compose.config-hash"}}' "$c" 2>/dev/null || true)
			if [ -z "$want" ] || [ "$want" != "$have" ] || ! running "$c"; then
				MEETINGS_UP+=("$svc")
			fi
		elif docker inspect "$c" >/dev/null 2>&1; then
			MEETINGS_GONE+=("$c")
		fi
	done
}

# meetings_live: how many meetings the server has live; fails when it
# does not say
meetings_live() {
	local n
	n=$(docker exec -u "$SERVER_ID:$SERVER_ID" "$SERVER_CONTAINER" /usr/local/bin/neopbx-server meetings live 2>/dev/null) || return 1
	n=$(tr -d '[:space:]' <<<"$n")
	[[ $n =~ ^[0-9]+$ ]] || return 1
	echo "$n"
}

# check_meetings_update, before a container changes: replacing or
# removing a running meetings container waits for no meeting to be live
check_meetings_update() {
	meetings_plan
	local svc touched=()
	for svc in "${MEETINGS_UP[@]}"; do
		running "$(meetings_container "$svc")" && touched+=("$svc")
	done
	for svc in "${MEETINGS_GONE[@]}"; do
		running "$svc" && touched+=("${svc#neopbx-}")
	done
	[ ${#touched[@]} -gt 0 ] || return 0
	[ "$FORCE" = true ] && return 0
	local live
	live=$(meetings_live) || live=""
	[ "$live" = 0 ] || die "The update replaces ${touched[*]}, but ${live:-an unknown number of} meeting(s) are live, so nothing changed." \
		"Run the update again when they have ended, or end them now: neopbx-docker.sh update --force"
}

# apply_meetings, after the server and the fence: the containers of
# profiles that are off go (LiveKit SIP and Egress before LiveKit and
# Valkey), and the others start or are made again from compose.yml
apply_meetings() {
	local c gone
	for c in neopbx-livekit-sip neopbx-egress neopbx-livekit neopbx-valkey; do
		for gone in "${MEETINGS_GONE[@]}"; do
			[ "$gone" = "$c" ] || continue
			step "Removing $c: its profile is off"
			docker rm -f "$c" >/dev/null 2>&1 || true
		done
	done
	[ ${#MEETINGS_UP[@]} -gt 0 ] || return 0
	step "Updating the meetings: ${MEETINGS_UP[*]}"
	compose up -d --no-deps "${MEETINGS_UP[@]}"
	local svc
	for svc in "${MEETINGS_UP[@]}"; do
		running "$(meetings_container "$svc")" || die "$(meetings_container "$svc") does not run after the update." \
			"Its log: neopbx-docker.sh logs ${svc}"
	done
	ok "Meetings: ${MEETINGS_UP[*]} run what compose.yml names"
}

# meetings_config SERVICE: the configuration file the server writes for it
meetings_config() {
	case "$1" in
	valkey) echo valkey.conf ;;
	livekit) echo livekit.yaml ;;
	livekit-sip) echo sip.yaml ;;
	egress) echo egress.yaml ;;
	esac
}

# restart_meetings_configs, after the server is healthy: a running
# meetings container whose configuration file the server wrote after the
# container started reads the new one only when it starts again. That
# waits for no meeting to be live, as replacing it does; --force goes
# ahead.
restart_meetings_configs() {
	local svc c file started stale_c=() up
	for svc in $MEETINGS_SERVICES; do
		c=$(meetings_container "$svc")
		running "$c" || continue
		for up in "${MEETINGS_UP[@]}"; do [ "$up" = "$svc" ] && continue 2; done
		file="$(data_root)/neopbx/meetings/$(meetings_config "$svc")"
		[ -f "$file" ] || continue
		started=$(date -d "$(docker inspect -f '{{.State.StartedAt}}' "$c")" +%s 2>/dev/null) || continue
		[ "$(stat -c %Y "$file")" -gt "$started" ] && stale_c+=("$c")
	done
	[ ${#stale_c[@]} -gt 0 ] || return 0
	if [ "$FORCE" != true ]; then
		local live
		live=$(meetings_live) || live=""
		if [ "$live" != 0 ]; then
			warn "The meetings settings changed, but ${live:-an unknown number of} meeting(s) are live, so ${stale_c[*]} keep the configuration from before."
			say "  Run the update again once they have ended, or end them now: neopbx-docker.sh update --force"
			return 0
		fi
	fi
	step "Starting ${stale_c[*]} again with the new configuration"
	docker restart "${stale_c[@]}" >/dev/null
}

need_docker() {
	command -v docker >/dev/null 2>&1 || die "Docker is not installed." "install.sh installs it from Docker's repository."
	command -v setpriv >/dev/null 2>&1 || die "setpriv is missing." "Install the package util-linux."
	docker info >/dev/null 2>&1 || die "Docker does not answer." "Start it: systemctl start docker"
	docker compose version >/dev/null 2>&1 || die "The Docker Compose plugin is missing." \
		"install.sh installs Docker with it from Docker's repository."
	local v
	# The health checks' start_interval needs Engine 25
	v=$(docker version --format '{{.Server.Version}}' 2>/dev/null || echo 0)
	if ! version_at_least "$v" 25.0.0; then
		die "Docker Engine $v is too old; NeoPBX needs 25 or newer." \
			"Install it from Docker's repository: install.sh does that, or https://docs.docker.com/engine/install/"
	fi
	v=$(docker compose version --short 2>/dev/null || echo 0)
	v=${v#v}
	if ! version_at_least "$v" 2.24.0; then
		die "Docker Compose $v is too old; NeoPBX needs 2.24 or newer." \
			"Update it from Docker's repository: apt-get install docker-compose-plugin"
	fi
}

# version_at_least A B: true when version A is B or newer (numbers only)
version_at_least() {
	local IFS=.
	# shellcheck disable=SC2206
	local a=($1) b=($2) i
	for i in 0 1 2; do
		local x=${a[i]:-0} y=${b[i]:-0}
		x=${x%%[!0-9]*} y=${y%%[!0-9]*}
		x=${x:-0} y=${y:-0}
		if ((10#$x != 10#$y)); then
			((10#$x > 10#$y))
			return
		fi
	done
	return 0
}

# ---- The settings file ----

# env_template prints the settings file a new install starts with. Every
# key here is added to an existing file that lacks it, commented out.
env_template() {
	cat <<'EOF'
# NeoPBX on Docker: settings for compose.yml and the server.
#
# neopbx-docker.sh wrote this file and never overwrites it; an update adds
# the settings it lacks at the end, commented out, so an update never
# changes how the server runs. After a change: neopbx-docker.sh update
# (or docker compose up -d in this folder). A value saved in the console wins
# over the variable here. docs/install.md lists every setting.

# The images. compose.yml names the versions it was made with; set these to
# run others, for example SERVER_TAG=dev for the newest build of main.
# SERVER_IMAGE=ghcr.io/neo-stk/neopbx
# SERVER_TAG=dev
# ASTERISK_IMAGE=ghcr.io/neo-stk/neopbx-asterisk
# ASTERISK_TAG=

# Where the data folders are, relative to this folder or absolute.
# DATA_ROOT=./data

# The console, the API and the web caller: plain HTTP on this port, for a
# reverse proxy or the machine itself (docs/install.md).
NEOPBX_PORT=3376

# The first-run setup asks for the code in this file, in the server's data
# folder, so nobody else on the network can make the owner while the
# server waits for it. The installer writes it and removes it once the
# owner exists.
NEOPBX_SETUP_CODE_FILE=/var/lib/neopbx/setup-code

# HTTPS on 443 with the server's certificate, and port 80 for Let's
# Encrypt's challenges and the redirect to HTTPS. Set the host name that
# points at this machine, then choose Let's Encrypt in the console
# (Settings, Certificates) or with: neopbx certificates use --source acme
# Until then the server uses a self-signed certificate. Behind your own
# reverse proxy set NEOPBX_HTTPS=off.
NEOPBX_HTTPS=on
NEOPBX_HTTPS_PORT=443
NEOPBX_HTTP_PORT=80
# NEOPBX_PUBLIC_HOST=pbx.example.com

# The plain HTTP port (NEOPBX_PORT) answers on this machine only, so nobody
# signs in from the network without TLS. For a reverse proxy on another
# machine name the address it reaches here instead (docs/install.md#https).
NEOPBX_PLAIN_HOST=127.0.0.1

# HTTPS for desk phones only, with the same certificate. It asks the phones
# for their device certificates, which the console's port must not do.
# Phones get https://<public host>:<this port>/ unless the provisioning
# settings name another address. Plain HTTP for phones stays off (0).
NEOPBX_PROVISIONING_PORT=3377
# NEOPBX_PROVISIONING_HTTP_PORT=0

# Let's Encrypt without the console: the source acme, and a mail address
# for its notices. Try a new setup with letsencrypt-staging first (its
# certificates are not trusted, its limits are higher), then set
# letsencrypt: the server orders the trusted certificate by itself.
# NEOPBX_CERT_SOURCE=acme
# NEOPBX_ACME_DIRECTORY=letsencrypt-staging
# NEOPBX_ACME_EMAIL=

# SIP over UDP and TCP, SIP over TLS, and the UDP ports for audio and video.
NEOPBX_SIP_PORT=5060
NEOPBX_SIP_TLS_PORT=5061
NEOPBX_RTP_PORT_START=10082
NEOPBX_RTP_PORT_END=10999

# The public IP address or host name phones outside the local networks
# reach this server on, and the networks (CIDR, comma separated) whose
# phones reach it without NAT.
# NEOPBX_EXTERNAL_ADDRESS=
# NEOPBX_LOCAL_NETWORKS=

# Which proxies in front of the server may name the client: off, on (one
# hop), loopback, or addresses and ranges.
# NEOPBX_TRUST_PROXY=off

# The server's time zone, an IANA name such as Europe/Berlin. Asterisk always
# runs in UTC.
# NEOPBX_TIMEZONE=UTC

# error, warn, info or debug
# NEOPBX_LOG_LEVEL=info

# Video meetings through the SFU next to the server (docs/meetings.md). Turn
# them on with NEOPBX_MEETINGS=on and the profile meetings; add the profile
# meetings-dial-in and NEOPBX_MEETINGS_DIAL_IN=on for dial-in by phone, and
# meetings-recording and NEOPBX_MEETINGS_RECORDING=on for recordings. Open
# the UDP ports and the TCP port of the media in the firewall; set the public
# address browsers reach them by when the machine is behind NAT.
# NEOPBX_MEETINGS=off
# COMPOSE_PROFILES=meetings
# NEOPBX_MEETINGS_RTC_PORT_START=50000
# NEOPBX_MEETINGS_RTC_PORT_END=50999
# NEOPBX_MEETINGS_RTC_TCP_PORT=7881
# NEOPBX_MEETINGS_NODE_IP=
# NEOPBX_MEETINGS_DIAL_IN=off
# NEOPBX_MEETINGS_RECORDING=off
EOF
}

# env_keys prints the keys of the template, set or commented out
env_keys() {
	env_template | sed -n 's/^#\{0,1\} \{0,1\}\([A-Z][A-Z0-9_]*\)=.*/\1/p'
}

# env_has FILE KEY: the file names the key, set or commented out
env_has() {
	grep -Eq "^[[:space:]]*#?[[:space:]]*(export[[:space:]]+)?$2=" "$1"
}

# env_get KEY [DEFAULT]: the key's value in the settings file (the last
# line that sets it), without quotes, or the default
env_get() {
	local file="$DIR/.env" value=""
	if [ -f "$file" ]; then
		value=$(sed -n "s/^[[:space:]]*\(export[[:space:]]\{1,\}\)\{0,1\}$1=//p" "$file" | tail -n 1)
		value=${value%$'\r'}
		case "$value" in
		\"*\") value=${value#\"} value=${value%\"} ;;
		\'*\') value=${value#\'} value=${value%\'} ;;
		esac
	fi
	printf '%s\n' "${value:-${2:-}}"
}

# env_readable FILE: the server's group reads the settings file, which the
# server's container mounts read-only for its backups (#254); others do not
env_readable() {
	chgrp "$SERVER_ID" "$1" 2>/dev/null || true
	chmod g+r,o-rwx "$1"
}

# write_env: a new settings file, or the keys an existing one lacks,
# commented out: a key a new install sets (NEOPBX_HTTPS=on) would change
# how an older install runs and which ports it takes. The setup code is
# the one key added set.
write_env() {
	local file="$DIR/.env"
	if [ ! -f "$file" ]; then
		env_template >"$file"
		chmod 0640 "$file"
		env_readable "$file"
		ok "Wrote $file"
		return
	fi
	env_readable "$file"
	move_old_rtp_range "$file"
	move_old_registry "$file"
	local key missing=()
	while read -r key; do
		env_has "$file" "$key" || missing+=("$key")
	done < <(env_keys)
	if [ ${#missing[@]} -eq 0 ]; then
		ok "Kept $file"
		return
	fi
	{
		printf '\n# Added by neopbx-docker.sh %s on %s\n' "$VERSION" "$(date -u +%Y-%m-%d)"
		local line
		for key in "${missing[@]}"; do
			line=$(env_template | grep -E "^#? ?$key=" | head -n 1)
			case "$key:$line" in
			# The setup code acts only while no owner exists, so it goes
			# in set: an install still without its owner gets it (#135)
			NEOPBX_SETUP_CODE_FILE:*) printf '%s\n' "${line#\# }" ;;
			*:\#*) printf '%s\n' "$line" ;;
			*) printf '# %s\n' "$line" ;;
			esac
		done
	} >>"$file"
	ok "Kept $file and added ${missing[*]}"
}

# The images' registry path before the organisation's rename, which
# answers 403 since: lines of SERVER_IMAGE and ASTERISK_IMAGE that name it,
# set or commented out, take the new one at an update.
OLD_REGISTRY=ghcr.io/neodeskapp
NEW_REGISTRY=ghcr.io/neo-stk

move_old_registry() {
	local file=$1 re
	re="^([[:space:]]*#?[[:space:]]*(export[[:space:]]+)?(SERVER|ASTERISK)_IMAGE=[\"']?)${OLD_REGISTRY//./\\.}/"
	grep -Eq "$re" "$file" || return 0
	sed -i -E "s@$re@\\1$NEW_REGISTRY/@" "$file"
	ok "Moved the images in $file to $NEW_REGISTRY: $OLD_REGISTRY is gone."
}

# Browsers never send to UDP port 10080, so a range that holds it leaves
# browser calls that get it without sound. The default before it left that
# port, exactly 10000 to 10999, moves to 10082 to 10999 at an update; a
# range set by hand that holds 10080 stops an install and is kept, with a
# warning, by an update (Admin Home names it too).
RTP_BLOCKED_PORT=10080

rtp_holds_blocked_port() {
	[ "$1" -le "$RTP_BLOCKED_PORT" ] && [ "$RTP_BLOCKED_PORT" -le "$2" ]
}

# move_old_rtp_range: an existing settings file with the old default range
# gets the new one
move_old_rtp_range() {
	local file=$1
	if [ "$(env_get NEOPBX_RTP_PORT_START)" = 10000 ] && [ "$(env_get NEOPBX_RTP_PORT_END)" = 10999 ]; then
		sed -i -E 's/^([[:space:]]*(export[[:space:]]+)?NEOPBX_RTP_PORT_START=)["'"'"']?10000["'"'"']?[[:space:]]*$/\110082/' "$file"
		ok "Moved the audio ports in $file to 10082-10999: browsers never send to port 10080."
	fi
}

# check_sip_ports: Asterisk runs without any capability, so it cannot
# listen on a port below 1024: such a SIP port stops an install or an
# update before anything changes (#218)
check_sip_ports() {
	local name port
	for name in NEOPBX_SIP_PORT NEOPBX_SIP_TLS_PORT; do
		case $name in
		NEOPBX_SIP_PORT) port=$(env_get "$name" 5060) ;;
		*) port=$(env_get "$name" 5061) ;;
		esac
		case "$port" in '' | *[!0-9]*) continue ;; esac
		if [ "$port" -lt 1024 ]; then
			die "$name=$port is below 1024, and Asterisk may not listen on such a port." \
				"Pick a port from 1024 up in $DIR/.env (5060 and 5061 are the usual ones), then run it again."
		fi
	done
}

# check_rtp_range install|update: a range that holds 10080 stops an install
# and is kept by an update with a warning
check_rtp_range() {
	local start end
	start=$(env_get NEOPBX_RTP_PORT_START 10082)
	end=$(env_get NEOPBX_RTP_PORT_END 10999)
	rtp_holds_blocked_port "$start" "$end" || return 0
	if [ "$1" = install ]; then
		die "The audio ports $start-$end hold port 10080. Browsers never send to port 10080: start the range above it." \
			"Set NEOPBX_RTP_PORT_START to 10082 or higher in $DIR/.env and run the install again."
	fi
	warn "The audio ports $start-$end hold port 10080, which browsers never send to: a browser call that gets it has no sound. Start the range above it in the console (Settings, Network) or in $DIR/.env."
}

# ---- Files and folders ----

data_root() {
	local root
	root=$(env_get DATA_ROOT ./data)
	case "$root" in
	/*) printf '%s\n' "$root" ;;
	*) printf '%s\n' "$DIR/${root#./}" ;;
	esac
}

# host_path PATH: where a file of the server's container is on this machine;
# empty when it is not in the data folder
host_path() {
	case "$1" in
	/var/lib/neopbx/*) printf '%s\n' "$(data_root)/neopbx/${1#/var/lib/neopbx/}" ;;
	esac
}

# database_kb: the size of the SQLite database with its log in KB; empty for
# PostgreSQL and for one outside the data folder
database_kb() {
	local db f files=()
	db=$(env_get NEOPBX_DATABASE_URL)
	case "$db" in
	'') db=/var/lib/neopbx/neopbx.db ;;
	postgres://* | postgresql://*) return 0 ;;
	sqlite://*) db=${db#sqlite://} ;;
	sqlite:*) db=${db#sqlite:} ;;
	esac
	db=$(host_path "$db")
	for f in "$db" "$db-wal" "$db-shm"; do
		[ -z "$db" ] || [ ! -f "$f" ] || files+=("$f")
	done
	[ ${#files[@]} -eq 0 ] || du -ck "${files[@]}" | tail -n 1 | cut -f1
}

# make_folders gives the data folders the owner and mode both containers
# need. The server's entrypoint checks the same at every start.
make_folders() {
	local root
	root=$(data_root)
	# spool/recording is where Asterisk records voicemail and calls; it does not make
	# the folder itself
	mkdir -p "$root/neopbx" "$root/asterisk/etc" "$root/asterisk/spool" "$root/asterisk/lib"
	# The server's group passes through to its own folder: the installer
	# does the file work there as the server's account (as_server), and
	# nobody else gets in
	chown "root:$SERVER_ID" "$root"
	chmod 0710 "$root"
	chmod 0755 "$root/asterisk"
	chown "$SERVER_ID:$SERVER_ID" "$root/neopbx"
	chmod 0700 "$root/neopbx"
	ensure_updates_dir
	service_folder "$root/neopbx/media" "$SERVER_ID" 2750
	chown "$SERVER_ID:$ASTERISK_ID" "$root/asterisk/etc"
	chmod 2750 "$root/asterisk/etc"
	chown "$ASTERISK_ID:$ASTERISK_ID" "$root/asterisk/spool" "$root/asterisk/lib"
	chmod 0750 "$root/asterisk/spool" "$root/asterisk/lib"
	service_folder "$root/asterisk/spool/recording" "$ASTERISK_ID" 0750
}

# service_folder PATH ID MODE: a folder, in Asterisk's group, inside one that
# belongs to the account ID. The service may put a link there, so its account
# sets the mode: that reaches nothing but its own.
service_folder() {
	mkdir -p "$1" || die "Could not make $1."
	chown -h "$2:$ASTERISK_ID" "$1"
	(cd "$(dirname "$1")" && setpriv --reuid="$2" --regid="$2" --groups "$ASTERISK_ID" \
		chmod "$3" "$(basename "$1")") || die "Could not set the rights of $1." "Is it a link? It has to be a folder."
}

# copy_files puts compose.yml and this script into the install folder when
# they come from another folder (a checkout or an unpacked bundle). The
# previous compose.yml stays as compose.yml.prev.
copy_files() {
	mkdir -p "$DIR"
	chmod 0755 "$DIR"
	if [ "$SCRIPT_DIR" = "$DIR" ]; then
		[ -f "$DIR/compose.yml" ] || die "$DIR/compose.yml is missing."
		return
	fi
	[ -f "$SCRIPT_DIR/compose.yml" ] || die "compose.yml is not next to this script in $SCRIPT_DIR."
	if [ -f "$DIR/compose.yml" ] && ! cmp -s "$SCRIPT_DIR/compose.yml" "$DIR/compose.yml"; then
		cp "$DIR/compose.yml" "$DIR/compose.yml.prev"
	fi
	install -m 0644 "$SCRIPT_DIR/compose.yml" "$DIR/compose.yml"
	install -m 0755 "$SCRIPT_PATH" "$DIR/neopbx-docker.sh"
	ok "Wrote $DIR/compose.yml and $DIR/neopbx-docker.sh"
}

# ---- Images by digest (#121) ----
# compose.yml's defaults name each image by tag and, where one is known, by
# digest (tag@sha256:...): the meetings' images always, the server's and
# Asterisk's in a release (install/pin-digests.sh writes them). A tag set in
# .env replaces the default whole, so that image is taken by tag alone,
# whoever starts the stack (this script, or docker compose by hand). The
# script sets such a tag itself, as a marked pair of lines, in two cases:
# images loaded with --images-from carry no registry digest (the server's
# and Asterisk's, and each meetings image a tarball brought; an update
# without --images-from removes the lines), and a rollback runs the image
# from before the update under its tag (the next update removes them).
# Every image taken by tag instead of its digest says so in one line at
# install, update and status.

# IMAGE_TAGS: each image's tag setting and its name
IMAGE_TAGS="SERVER_TAG:server ASTERISK_TAG:Asterisk LIVEKIT_TAG:LiveKit VALKEY_TAG:Valkey LIVEKIT_SIP_TAG:LiveKit-SIP EGRESS_TAG:Egress"

PIN_LOADED="# Set by neopbx-docker.sh: images loaded unchecked with --images-from carry no registry digest, so the next line takes this one by tag. An update without --images-from removes both lines."
PIN_LOADED_CHECKED="# Set by neopbx-docker.sh: images loaded with --images-from and checked against a release's signed SHA256SUMS carry no registry digest, so the next line takes this one by tag. An update without --images-from removes both lines."
PIN_ROLLBACK="# Set by neopbx-docker.sh rollback: the next line takes the image from before the update by tag. The next update removes both lines."

# compose_default TAG_KEY: the default compose.yml names for the tag
compose_default() {
	sed -n "s/.*\${$1:-\([^}]*\)}.*/\1/p" "$DIR/compose.yml" 2>/dev/null | head -n 1
}

# pinned_default TAG_KEY: compose.yml names the image by digest too
pinned_default() {
	case "$(compose_default "$1")" in *@sha256:*) return 0 ;; esac
	return 1
}

# tag_set_by TAG_KEY: who set the tag in .env, by its last line: loaded
# (unchecked), checked, rollback (the script's marked lines), user, or
# nothing for none or an empty value, which compose takes as the default
tag_set_by() {
	[ -f "$DIR/.env" ] || return 0
	KEY=$1 LOADED=$PIN_LOADED CHECKED=$PIN_LOADED_CHECKED ROLLBACK=$PIN_ROLLBACK awk '
		$0 ~ "^[[:space:]]*(export[[:space:]]+)?" ENVIRON["KEY"] "=" {
			value = $0
			sub(/^[^=]*=/, "", value)
			gsub(/["\047[:space:]]/, "", value)
			who = "user"
			if (prev == ENVIRON["LOADED"]) who = "loaded"
			if (prev == ENVIRON["CHECKED"]) who = "checked"
			if (prev == ENVIRON["ROLLBACK"]) who = "rollback"
			if (value == "") who = ""
		}
		{ prev = $0 }
		END { print who }' "$DIR/.env"
}

# unpin_tags MARKER [TAG_KEY]: the pairs of lines the script wrote with that
# marker leave .env, or only the one of TAG_KEY
unpin_tags() {
	[ -f "$DIR/.env" ] && grep -qxF "$1" "$DIR/.env" || return 0
	local tmp
	tmp=$(mktemp "$DIR/.env.XXXXXX")
	awk -v pin="$1" -v key="${2:-}" '
		held { held = 0; if (key == "" || index($0, key "=") == 1) next; print pin }
		$0 == pin { held = 1; next }
		{ print }' "$DIR/.env" >"$tmp"
	chmod --reference="$DIR/.env" "$tmp" 2>/dev/null || chmod 0640 "$tmp"
	chown --reference="$DIR/.env" "$tmp" 2>/dev/null || true
	mv -f "$tmp" "$DIR/.env"
}

# pin_tag TAG_KEY MARKER [TAG]: .env takes the image compose.yml names by its
# tag alone, or by TAG, as a marked pair of lines, in place of the pair an
# update before wrote for another version (#3055); a tag the admin set stays
# as it is
pin_tag() {
	local by tag
	by=$(tag_set_by "$1")
	tag=${3:-$(compose_default "$1")}
	tag=${tag%@sha256:*}
	case "$by:$2" in
	user:*) return 0 ;;
	loaded:"$PIN_LOADED" | checked:"$PIN_LOADED_CHECKED" | rollback:"$PIN_ROLLBACK")
		[ "$(env_get "$1")" != "$tag" ] || return 0
		unpin_tags "$2" "$1"
		;;
	esac
	[ -n "${3:-}" ] || pinned_default "$1" || return 0
	if [ -s "$DIR/.env" ] && [ -n "$(tail -c 1 "$DIR/.env")" ]; then
		printf '\n' >>"$DIR/.env"
	fi
	printf '%s\n%s=%s\n' "$2" "$1" "$tag" >>"$DIR/.env"
}

# loaded_marker: the marker for images this run loads, by whether
# check_image_tarballs checked them against a release's sums
loaded_marker() {
	if [ "$IMAGES_CHECKED" = yes ]; then
		printf '%s\n' "$PIN_LOADED_CHECKED"
	else
		printf '%s\n' "$PIN_LOADED"
	fi
}

# pin_loaded_images: with --images-from the server's and Asterisk's images
# are taken by tag, before anything names them, under the marker that says
# whether they were checked; without, the lines an earlier --images-from
# wrote go
pin_loaded_images() {
	if [ -z "$IMAGES_FROM" ]; then
		unpin_tags "$PIN_LOADED"
		unpin_tags "$PIN_LOADED_CHECKED"
		return 0
	fi
	local marker
	marker=$(loaded_marker)
	if [ "$marker" = "$PIN_LOADED" ]; then
		unpin_tags "$PIN_LOADED_CHECKED"
	else
		unpin_tags "$PIN_LOADED"
	fi
	pin_tag SERVER_TAG "$marker"
	pin_tag ASTERISK_TAG "$marker"
}

# pin_loaded_others: after the tarballs are loaded, each other image
# compose.yml names by digest that is now here under its tag is taken by
# that tag (a loaded tarball has no registry digest); one no tarball
# brought keeps its digest
pin_loaded_others() {
	[ -n "$IMAGES_FROM" ] || return 0
	local pair key image tag
	for pair in $IMAGE_TAGS; do
		key=${pair%%:*}
		case "$key" in SERVER_TAG | ASTERISK_TAG) continue ;; esac
		pinned_default "$key" || continue
		image=$(compose_default "${key%_TAG}_IMAGE")
		tag=$(compose_default "$key")
		docker image inspect "$image:${tag%@sha256:*}" >/dev/null 2>&1 || continue
		pin_tag "$key" "$(loaded_marker)"
	done
}

# check_image_tags: a tag in .env that names a digest names a whole one
check_image_tags() {
	local pair key value
	for pair in $IMAGE_TAGS; do
		key=${pair%%:*}
		value=$(env_get "$key")
		case "$value" in
		*@*)
			[[ $value =~ @sha256:[0-9a-f]{64}$ ]] || die "$key=$value in $DIR/.env names a digest that is not @sha256: and 64 hex digits." \
				"Write it as $key=<tag>@sha256:<digest>, or the tag alone."
			;;
		esac
	done
}

# digest_notes: one line for each image compose.yml names by digest that
# runs by tag here, and why
digest_notes() {
	local pair key name value
	for pair in $IMAGE_TAGS; do
		key=${pair%%:*}
		name=${pair#*:}
		name=${name//-/ }
		pinned_default "$key" || continue
		value=$(env_get "$key")
		case "$(tag_set_by "$key")" in
		loaded) warn "The $name's image is taken from tarballs loaded unchecked (--images-from with --load-unchecked-images), by tag $value, not by the release's digest." ;;
		checked) warn "The $name's image is taken from tarballs checked against a release's signed SHA256SUMS (--images-from), by tag $value, not by the release's digest." ;;
		rollback) warn "The $name's image is the one from before the last update (rollback), taken by tag $value, not by the release's digest; the next update takes the release's again." ;;
		user)
			case "$value" in
			*@sha256:*) ;;
			*) warn "The $name's image is taken by tag ($key=$value), not by the release's digest. Remove $key from $DIR/.env to go back to it." ;;
			esac
			;;
		esac
	done
	return 0
}

# image_tag_of SERVICE: the image compose runs for the service, by tag
# alone, as docker tag takes it
image_tag_of() {
	local ref
	ref=$(image_of "$1")
	printf '%s\n' "${ref%@sha256:*}"
}

# own_tag IMAGE: the tag a build of ours carries, Asterisk's recipe or the
# server's version; empty when the image does not say
own_tag() {
	local ref
	ref=$(docker image inspect -f '{{index .Config.Labels "io.neopbx.recipe-ref"}}' "$1" 2>/dev/null || true)
	if [[ $ref =~ ^[0-9][0-9A-Za-z._-]*$ ]]; then
		printf '%s\n' "$ref"
	else
		image_version "$1"
	fi
}

# back_to_image TAG_KEY SERVICE IMAGE NEWER: IMAGE, the one from before the
# update, has the name of the update's by now. It gets the one of its own tag,
# so docker ps and status name the version that runs (#3544), and the update's
# image, NEWER, its name back. The name stays for an image that does not say
# its tag, and with a tag the admin set.
back_to_image() {
	local was own
	was=$(image_tag_of "$2")
	own=$(own_tag "$3")
	[ -n "$own" ] || return 0
	pin_tag "$1" "$PIN_ROLLBACK" "$own"
	[ "$(image_tag_of "$2")" != "$was" ] || return 0
	docker tag "$3" "$(image_tag_of "$2")"
	[ -z "$4" ] || docker tag "$4" "$was"
}

# ---- Images ----

# image_of SERVICE: the image compose runs for the service
image_of() {
	compose config 2>/dev/null | awk -v s="  $1:" '$0 == s { found = 1; next } found && /^  [^ ]/ { exit } found && $1 == "image:" { print $2; exit }'
}

# machine_arch: this machine's architecture as images name it
machine_arch() {
	case "$(uname -m)" in
	x86_64 | amd64) echo amd64 ;;
	aarch64 | arm64) echo arm64 ;;
	*) uname -m ;;
	esac
}

# IMAGE_FILES: the tarballs get_images loads, listed once by
# check_image_tarballs; with a release's sums, the checked copies in
# IMAGES_STAGE, a folder only root can enter, not the files in the folder
# --images-from names. IMAGES_CHECKED: yes when they were checked against
# the release's signed sums, no when loaded unchecked on purpose.
IMAGE_FILES=()
IMAGES_CHECKED=""
IMAGES_STAGE=""
IMAGES_STAGE_IN=/var/tmp

# collect_image_tarballs: IMAGE_FILES from the folder, once: every *.tar
# and *.tar.gz except a release's tarball for another architecture, so a
# folder with the whole release loads this machine's. A name outside
# letters, digits, dot, dash and underscore, or a tarball that is no plain
# file, stops.
collect_image_tarballs() {
	local f name arch
	arch=$(machine_arch)
	IMAGE_FILES=()
	for f in "$IMAGES_FROM"/*.tar "$IMAGES_FROM"/*.tar.gz; do
		[ -e "$f" ] || [ -L "$f" ] || continue
		name=${f##*/}
		[[ $name =~ ^[A-Za-z0-9._-]+$ ]] || die "A tarball in $IMAGES_FROM has a name with other characters than letters, digits, dot, dash and underscore, so no image was loaded." \
			"Rename it, or take it out of the folder."
		[ -f "$f" ] && [ ! -L "$f" ] || die "$name in $IMAGES_FROM is not a plain file, so no image was loaded." \
			"Put the tarball itself into the folder, not a link or a folder."
		case "$name" in
		neopbx-image-linux-*.tar.gz | neopbx-asterisk-image-linux-*.tar.gz)
			case "$name" in neopbx-image-linux-"$arch".tar.gz | neopbx-asterisk-image-linux-"$arch".tar.gz) ;; *) continue ;; esac
			;;
		esac
		IMAGE_FILES+=("$f")
	done
}

# looks_like_release: the folder holds a release's SHA256SUMS.sig or a
# tarball with a release's name
looks_like_release() {
	local f
	[ ! -e "$IMAGES_FROM/SHA256SUMS.sig" ] || return 0
	for f in "$IMAGES_FROM"/neopbx-image-linux-*.tar.gz "$IMAGES_FROM"/neopbx-asterisk-image-linux-*.tar.gz; do
		[ ! -e "$f" ] || return 0
	done
	return 1
}

# sums_line SUMS NAME: the SHA-256 SUMS names for the file NAME
sums_line() {
	NAME=$2 awk '$2 == ENVIRON["NAME"] || $2 == "*" ENVIRON["NAME"] { print $1; exit }' "$1"
}

# drop_image_copies: the checked copies go
drop_image_copies() {
	[ -z "$IMAGES_STAGE" ] || rm -rf "$IMAGES_STAGE"
	IMAGES_STAGE=""
}

# check_image_tarballs, before anything changes (#2332): with --images-from
# the tarballs to load are listed once. With a release's SHA256SUMS beside
# them, SHA256SUMS.sig checks with RELEASE_KEY, compose.yml of this script
# is the release's, and each tarball is copied into a folder only root can
# enter, the copy hashed against its line and only the copies loaded, so a
# file changed or added in the folder afterwards is not what loads.
# Without SHA256SUMS nothing loads unless --load-unchecked-images says so;
# a folder that looks like a release's download says SHA256SUMS is missing.
check_image_tarballs() {
	[ -n "$IMAGES_FROM" ] || return 0
	[ -d "$IMAGES_FROM" ] || die "$IMAGES_FROM is not a folder."
	collect_image_tarballs
	[ ${#IMAGE_FILES[@]} -gt 0 ] || die "$IMAGES_FROM has no image tarballs for linux/$(machine_arch) (*.tar or *.tar.gz from docker save). Nothing was changed."
	local sums=$IMAGES_FROM/SHA256SUMS f name want copy copies=() compose
	if [ ! -e "$sums" ]; then
		if [ "$LOAD_UNCHECKED" != true ]; then
			if looks_like_release; then
				die "$IMAGES_FROM looks like a release's download, but SHA256SUMS is missing, so the tarballs cannot be checked. Nothing was changed." \
					"Put the release's SHA256SUMS and SHA256SUMS.sig beside the tarballs." \
					"To load these tarballs unchecked on purpose: --load-unchecked-images"
			fi
			die "The tarballs in $IMAGES_FROM cannot be checked: no release's SHA256SUMS and SHA256SUMS.sig are beside them. Nothing was changed." \
				"For a release's tarballs, put its SHA256SUMS and SHA256SUMS.sig beside them." \
				"For images you built or trust yourself: --load-unchecked-images"
		fi
		warn "The tarballs in $IMAGES_FROM load unchecked (--load-unchecked-images)."
		IMAGES_CHECKED=no
		return 0
	fi
	[ -f "$sums.sig" ] || die "$IMAGES_FROM has SHA256SUMS but not its signature, SHA256SUMS.sig. Nothing was changed." \
		"Download SHA256SUMS.sig from the same release, next to SHA256SUMS."
	command -v openssl >/dev/null 2>&1 || die "openssl is missing; it checks the signature of $sums." \
		"Install it: apt-get install openssl"
	openssl pkeyutl -verify -pubin -inkey <(printf '%s\n' "$RELEASE_KEY") -rawin -in "$sums" -sigfile "$sums.sig" >/dev/null 2>&1 ||
		die "The signature of $sums does not check, so no image was loaded. Nothing was changed." \
			"Download SHA256SUMS and SHA256SUMS.sig again from the release the tarballs come from," \
			"and use the install.sh and neopbx-docker.sh of that same release." \
			"An openssl older than 1.1.1 cannot check the signature either: openssl version"
	compose=$SCRIPT_DIR/compose.yml
	want=$(sums_line "$sums" compose.yml)
	if [ -f "$compose" ] && [ -n "$want" ] && [ "$(sha256sum <"$compose" | cut -d' ' -f1)" != "$want" ]; then
		die "The tarballs in $IMAGES_FROM come from another release than $compose. Nothing was changed." \
			"Run the neopbx-docker.sh (or install.sh) of the same release as the tarballs."
	fi
	IMAGES_STAGE=$(mktemp -d "$IMAGES_STAGE_IN/neopbx-images.XXXXXX") ||
		die "Could not make a folder in $IMAGES_STAGE_IN for the checked copies of the tarballs."
	chmod 0700 "$IMAGES_STAGE"
	for f in "${IMAGE_FILES[@]}"; do
		name=${f##*/}
		want=$(sums_line "$sums" "$name")
		if [ -z "$want" ]; then
			drop_image_copies
			die "$name is not in the release's SHA256SUMS in $IMAGES_FROM, so no image was loaded. Nothing was changed." \
				"Take it out of the folder; load other images in a separate run."
		fi
		copy=$IMAGES_STAGE/$name
		if ! cp -- "$f" "$copy" || [ "$(sha256sum <"$copy" | cut -d' ' -f1)" != "$want" ]; then
			drop_image_copies
			die "$name does not match its line in the release's SHA256SUMS, so no image was loaded. Nothing was changed." \
				"Download it again from the release."
		fi
		copies+=("$copy")
	done
	IMAGE_FILES=("${copies[@]}")
	IMAGES_CHECKED=yes
	ok "Image tarballs in $IMAGES_FROM: the release's signature and checksums check"
}

get_images() {
	local server asterisk
	server=$(image_of server)
	asterisk=$(image_of asterisk)
	[ -n "$server" ] && [ -n "$asterisk" ] || die "compose.yml names no images; docker compose config fails." \
		"Check it: cd $DIR && docker compose config"
	if [ -n "$IMAGES_FROM" ]; then
		# Only what check_image_tarballs listed and checked, never the
		# folder again
		[ ${#IMAGE_FILES[@]} -gt 0 ] || die "No checked image tarballs to load from $IMAGES_FROM."
		local f
		for f in "${IMAGE_FILES[@]}"; do
			step "Loading ${f##*/}"
			docker load -q -i "$f" </dev/null >/dev/null || die "docker load could not read ${f##*/}."
		done
		drop_image_copies
	else
		step "Pulling $server and $asterisk"
		if ! compose pull --quiet; then
			die "The images could not be pulled: $server, $asterisk." \
				"Check this machine's connection to the registry, and any tag or digest .env sets (SERVER_TAG, ASTERISK_TAG)." \
				"Or load images with --images-from DIR (tarballs made by docker save)."
		fi
	fi
	local image
	for image in "$server" "$asterisk"; do
		docker image inspect "$image" >/dev/null 2>&1 || die "The image $image is not there." \
			"Load it with --images-from, or name another tag in $DIR/.env (SERVER_TAG, ASTERISK_TAG)."
	done
	ok "Images: $server, $asterisk"
}

# ---- Containers ----

health_of() {
	docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$1" 2>/dev/null || echo missing
}

# wait_healthy CONTAINER...: until each is healthy, or the timeout
wait_healthy() {
	local deadline=$((SECONDS + HEALTH_TIMEOUT)) c state
	for c in "$@"; do
		while :; do
			state=$(health_of "$c")
			[ "$state" = healthy ] && break
			if [ "$SECONDS" -ge "$deadline" ]; then
				# The log holds text callers sent: no control characters
				# reach the terminal
				docker logs --tail 40 "$c" 2>&1 | LC_ALL=C tr -d '\000-\010\013-\037\177' | sed 's/^/  | /' >&2 || true
				die "$c is not healthy after $HEALTH_TIMEOUT seconds (state: $state)." \
					"Its log: neopbx-docker.sh logs ${c#neopbx-}" ${WAIT_HINT:+"$WAIT_HINT"}
			fi
			sleep 2
		done
		ok "$c is healthy"
	done
}

# active_calls: the calls Asterisk has up. It fails when Asterisk runs but
# does not say: callers must then assume calls are up, never none.
active_calls() {
	local out n
	out=$(docker exec "$ASTERISK_CONTAINER" asterisk -rx 'core show calls' 2>/dev/null) || return 1
	n=$(sed -n 's/^\([0-9][0-9]*\) active call.*/\1/p' <<<"$out" | head -n 1)
	[ -n "$n" ] || return 1
	echo "$n"
}

running() {
	[ "$(docker inspect -f '{{.State.Running}}' "$1" 2>/dev/null || echo false)" = true ]
}

server_port() {
	env_get NEOPBX_PORT 3376
}

# api PATH: GET from the server on the host's loopback
api() {
	curl -fsS --max-time 5 "http://127.0.0.1:$(server_port)$1"
}

# lan_address: the host's address on its own network, for the plain HTTP
# console: its first address, else the address of the route out
lan_address() {
	local host
	host=$(hostname -I 2>/dev/null | awk '{print $1}')
	if [ -z "$host" ]; then
		# A lookup only, nothing is sent
		host=$(ip -o route get 192.0.2.1 2>/dev/null | sed -n 's/.* src \([^ ]*\).*/\1/p')
	fi
	printf '%s\n' "$host"
}

# console_url: the address people open. With HTTPS the public host name or
# the external address; plain HTTP is for this network, so the LAN address,
# never the external one, whose port the docs keep closed to the internet
# (#155)
console_url() {
	local host
	if https_on; then
		host=$(env_get NEOPBX_EXTERNAL_ADDRESS)
		[ -n "$host" ] || host=$(lan_address)
		host=$(env_get NEOPBX_PUBLIC_HOST "$host")
		case "$host" in *:*) host="[$host]" ;; esac
		local port
		port=$(env_get NEOPBX_HTTPS_PORT 443)
		if [ "$port" = 443 ]; then
			printf 'https://%s/\n' "${host:-<this server>}"
		else
			printf 'https://%s:%s/\n' "${host:-<this server>}" "$port"
		fi
		return
	fi
	host=$(lan_address)
	case "$host" in *:*) host="[$host]" ;; esac
	printf 'http://%s:%s/\n' "${host:-<this server>}" "$(server_port)"
}

# console_note: under the console's address with plain HTTP, where it can
# be opened from
console_note() {
	https_on && return 0
	say "          Plain HTTP, for this network only: keep port $(server_port) closed to the internet."
}

# https_on: the server serves HTTPS (NEOPBX_HTTPS)
https_on() {
	case "$(env_get NEOPBX_HTTPS off | tr '[:upper:]' '[:lower:]')" in
	1 | true | yes | y | on) return 0 ;;
	esac
	return 1
}

# ---- Checks before an install ----

installed() {
	[ -f "$DIR/compose.yml" ] || docker inspect "$SERVER_CONTAINER" >/dev/null 2>&1 ||
		docker inspect "$ASTERISK_CONTAINER" >/dev/null 2>&1
}

# port_holder PROTO PORT: " (name)" of the programs that listen on the port,
# for the refusal of a port another program holds; nothing when ss cannot
# say (it names other users' programs to root only)
port_holder() {
	local flags=-Hltnp names
	[ "$1" = UDP ] && flags=-Hlunp
	names=$(ss "$flags" "sport = :$2" 2>/dev/null | grep -o 'users:(("[^"]*' | sed 's/^users:(("//' | sort -u | paste -sd, -)
	[ -z "$names" ] || printf ' (%s)' "$names"
}

# check_ports refuses ports another program listens on
check_ports() {
	if ! command -v ss >/dev/null 2>&1; then
		warn "ss is missing (package iproute2), so the ports are not checked."
		return
	fi
	local port sip tls ari rtp_start rtp_end web=() busy=()
	port=$(env_get NEOPBX_PORT 3376)
	if https_on; then
		web+=("$(env_get NEOPBX_HTTPS_PORT 443)")
		[ "$(env_get NEOPBX_HTTP_PORT 80)" = 0 ] || web+=("$(env_get NEOPBX_HTTP_PORT 80)")
	fi
	[ "$(env_get NEOPBX_PROVISIONING_PORT 0)" = 0 ] || web+=("$(env_get NEOPBX_PROVISIONING_PORT 0)")
	[ "$(env_get NEOPBX_PROVISIONING_HTTP_PORT 0)" = 0 ] || web+=("$(env_get NEOPBX_PROVISIONING_HTTP_PORT 0)")
	sip=$(env_get NEOPBX_SIP_PORT 5060)
	tls=$(env_get NEOPBX_SIP_TLS_PORT 5061)
	ari=$(env_get NEOPBX_ASTERISK_ARI_URL http://127.0.0.1:8088)
	ari=${ari##*:}
	ari=${ari%%/*}
	rtp_start=$(env_get NEOPBX_RTP_PORT_START 10082)
	rtp_end=$(env_get NEOPBX_RTP_PORT_END 10999)
	local tcp udp p
	tcp=$(ss -Hltn 2>/dev/null | awk '{n = split($4, a, ":"); print a[n]}' | sort -u)
	udp=$(ss -Hlun 2>/dev/null | awk '{n = split($4, a, ":"); print a[n]}' | sort -u)
	for p in "$port" "${web[@]}" "$sip" "$tls" "$ari"; do
		grep -qx "$p" <<<"$tcp" && busy+=("TCP $p")
	done
	grep -qx "$sip" <<<"$udp" && busy+=("UDP $sip")
	while read -r p; do
		[ -n "$p" ] || continue
		if [ "$p" -ge "$rtp_start" ] && [ "$p" -le "$rtp_end" ]; then
			busy+=("UDP $p")
		fi
	done <<<"$udp"
	# The meetings' SFU, when meetings are on (docs/meetings.md)
	local meet_start meet_end meet_tcp
	case "$(env_get NEOPBX_MEETINGS off)" in
	on | ON | On | true | yes | 1)
		meet_start=$(env_get NEOPBX_MEETINGS_RTC_PORT_START 50000)
		meet_end=$(env_get NEOPBX_MEETINGS_RTC_PORT_END 50999)
		meet_tcp=$(env_get NEOPBX_MEETINGS_RTC_TCP_PORT 7881)
		for p in "$meet_tcp" 7880 "$(env_get NEOPBX_MEETINGS_EVENTS_PORT 3378)"; do
			grep -qx "$p" <<<"$tcp" && ! running neopbx-livekit && busy+=("TCP $p")
		done
		while read -r p; do
			[ -n "$p" ] || continue
			if [ "$p" -ge "$meet_start" ] && [ "$p" -le "$meet_end" ] && ! running neopbx-livekit; then
				busy+=("UDP $p")
			fi
		done <<<"$udp"
		;;
	esac
	if [ ${#busy[@]} -gt 0 ]; then
		local named=() b
		for b in "${busy[@]}"; do
			# shellcheck disable=SC2086
			named+=("$b$(port_holder $b)")
		done
		die "Another program uses ports NeoPBX needs: ${named[*]}." \
			"See which: ss -ltnup" \
			"Or give NeoPBX other ports in $DIR/.env and run the install again."
	fi
	local list=$port
	for p in "${web[@]}"; do list+=", $p"; done
	ok "Ports free: TCP $list, $sip, $tls, $ari (loopback); UDP $sip, $rtp_start-$rtp_end"
}

# ---- The owner account ----

# make_owner makes the owner account through the server's first-run setup
# route on the loopback address, with a random password that goes into a
# file in the server's data folder (mode 0600) and nowhere else: not on the
# terminal, not into a log. Nobody can take the server over through the
# setup page between the start and the first sign-in.
make_owner() {
	command -v curl >/dev/null 2>&1 || {
		warn "curl is missing, so the owner account is left to the console's first-run page."
		return
	}
	local tmp base state csrf password file code=""
	tmp=$(mktemp -d)
	base="http://127.0.0.1:$(server_port)"
	if setup_code_ready; then
		code=$(as_server cat "$(setup_code_file)" | tr -d '[:space:]')
	fi
	state=$(curl -fsS --max-time 10 -c "$tmp/jar" -b "$tmp/jar" "$base/api/auth/state") || {
		rm -rf "$tmp"
		die "The server does not answer GET /api/auth/state."
	}
	if ! grep -q '"setup_needed":true' <<<"$state"; then
		rm -rf "$tmp"
		ok "The owner account exists already"
		return
	fi
	csrf=$(sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p' <<<"$state")
	password=$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')
	[ ${#password} -eq 24 ] || die "Could not make a random password."
	if ! printf '{"username":"%s","password":"%s","setup_code":"%s"}' "$OWNER" "$password" "$code" |
		curl -fsS --max-time 30 -o "$tmp/answer" -c "$tmp/jar" -b "$tmp/jar" \
			-H 'Content-Type: application/json' -H "X-CSRF-Token: $csrf" \
			--data-binary @- "$base/api/setup"; then
		rm -rf "$tmp"
		if setup_code_ready; then
			die "The server refused to make the owner account $OWNER." \
				"Make it on the console's first-run page, $(console_url), with the setup code: sudo cat $(setup_code_file)"
		fi
		die "The server refused to make the owner account $OWNER." \
			"Make it on the console's first-run page: $(console_url)"
	fi
	rm -rf "$tmp"
	file="$(data_root)/neopbx/$FIRST_PASSWORD_FILE"
	printf '%s\n' \
		"NeoPBX's first owner account, made by neopbx-docker.sh on $(date -u +%Y-%m-%dT%H:%M:%SZ)." \
		"Sign in and change the password: the server deletes this file then." \
		"" \
		"User name: $OWNER" \
		"Password:  $password" | write_as_server "$file"
	drop_setup_code
	ok "Made the owner account $OWNER; its password is in $file"
}

# audio_ports_warn ANSWER: one line when "neopbx-server audio-ports"
# says the audio port range carries fewer calls at once than the trunks'
# and bridges' call limits add up to (#1815); nothing for an answer
# without both numbers
audio_ports_warn() {
	local carried limits
	carried=$(sed -n 's/^carried=\([0-9][0-9]*\)$/\1/p' <<<"$1")
	limits=$(sed -n 's/^limits=\([0-9][0-9]*\)$/\1/p' <<<"$1")
	[ -n "$carried" ] && [ -n "$limits" ] && [ "$carried" -lt "$limits" ] || return 0
	warn "The audio ports carry $carried calls at once, fewer than the trunks' and bridges' call limits add up to ($limits). Make the range larger in the console: Settings, Network, Audio ports."
}

# audio_ports_note: audio_ports_warn with the running server's answer
audio_ports_note() {
	local out
	running "$SERVER_CONTAINER" || return 0
	out=$(docker exec -u neopbx "$SERVER_CONTAINER" neopbx-server audio-ports </dev/null 2>/dev/null) || return 0
	audio_ports_warn "$out"
}

# warn_setup_open: the server still has no account. With a setup code the
# first-run page asks for it (one is made when it is missing); without one,
# whoever reaches the port first can make the owner.
warn_setup_open() {
	local state
	state=$(api /api/auth/state 2>/dev/null) || return 0
	if ! grep -q '"setup_needed":true' <<<"$state"; then
		# The owner was made, maybe on the first-run page: the code has
		# done its work (the server ignores it from now on)
		drop_setup_code
		return 0
	fi
	# What the running server asks for, not what .env says: a changed
	# .env acts only once the server is made again
	if grep -q '"setup_code_required":true' <<<"$state" && make_setup_code; then
		warn "The server has no owner account yet. Make it on the console's first-run page, $(console_url), with the setup code: sudo cat $(setup_code_file)"
		return 0
	fi
	warn "The server has no owner account yet, and whoever reaches port $(server_port) first can make it. Make it now on the console's first-run page: $(console_url)" \
		"Set NEOPBX_SETUP_CODE_FILE=/var/lib/neopbx/setup-code in $DIR/.env and run neopbx-docker.sh update to make the page ask for a code."
}

# The first-run setup's code (#135), as the VM image makes it: 8 letters
# and digits that cannot be mixed up, in two groups
SETUP_CODE_ALPHABET=ACDEFGHJKMNPQRTUVWXY34679

# setup_code_file: on the host, the file NEOPBX_SETUP_CODE_FILE names in
# the server's data folder (/var/lib/neopbx in the container); "" without
# the setting or for a file elsewhere, also in a folder below it
setup_code_file() {
	local file
	file=$(env_get NEOPBX_SETUP_CODE_FILE)
	case "$file" in
	/var/lib/neopbx/*/*) printf '\n' ;;
	/var/lib/neopbx/?*) printf '%s\n' "$(data_root)/neopbx/${file#/var/lib/neopbx/}" ;;
	*) printf '\n' ;;
	esac
}

# as_server COMMAND...: runs the command as the server's account. The data
# folder is the server's, and the server could put links into it: root
# never writes, changes or reads a file there by name, the server's
# account does (#135).
as_server() {
	setpriv --reuid="$SERVER_ID" --regid="$SERVER_ID" --clear-groups "$@"
}

# write_as_server FILE: standard input into FILE, as the server's account,
# mode 0600 before anything goes in, through a new file and a rename
write_as_server() {
	# shellcheck disable=SC2016 # the variables are the inner shell's
	as_server sh -c 'umask 077; rm -f "$1.tmp"; : >"$1.tmp" && chmod 0600 "$1.tmp" && cat >"$1.tmp" && mv -f "$1.tmp" "$1"' sh "$1"
}

# setup_code_ready: the code file is there and not empty
setup_code_ready() {
	local file
	file=$(setup_code_file)
	[ -n "$file" ] && as_server test -s "$file"
}

# make_setup_code: the code file, written when it is missing; only the
# server's account reads it. Fails without NEOPBX_SETUP_CODE_FILE.
make_setup_code() {
	local file code="" byte n=${#SETUP_CODE_ALPHABET}
	file=$(setup_code_file)
	[ -n "$file" ] || return 1
	setup_code_ready && return 0
	while [ ${#code} -lt 8 ]; do
		byte=$(od -An -N1 -tu1 /dev/urandom | tr -d ' ')
		[ "$byte" -lt $((256 / n * n)) ] || continue
		code+=${SETUP_CODE_ALPHABET:byte%n:1}
	done
	printf '%s-%s\n' "${code:0:4}" "${code:4:4}" | write_as_server "$file"
}

# drop_setup_code: the owner exists, so the code has done its work
drop_setup_code() {
	local file
	file=$(setup_code_file)
	[ -z "$file" ] || as_server rm -f "$file"
}

# ---- Commands ----

cmd_install() {
	need_root
	need_docker
	if installed; then
		die "NeoPBX is installed already in $DIR." "Update it: neopbx-docker.sh update"
	fi
	check_image_tarballs
	mkdir -p "$DIR"
	write_env
	check_rtp_range install
	check_sip_ports
	check_ports
	# From here on a failed install leaves files and maybe containers; a
	# second install refuses them, and update would not make the owner
	trap 'install_failed $?' EXIT
	copy_files
	check_image_tags
	pin_loaded_images
	apply_sip_firewall
	make_folders
	# Before the server listens: the first-run setup asks for this code
	make_setup_code || true
	get_images
	pin_loaded_others
	digest_notes
	check_meetings_fence
	step "Starting NeoPBX"
	compose up -d
	wait_healthy "$SERVER_CONTAINER" "$ASTERISK_CONTAINER"
	wait_link
	if [ "$SETUP" = true ]; then
		make_owner
	fi
	setup_docker_updater
	trap - EXIT
	say ""
	say "${BOLD}NeoPBX is running.${NC}"
	say "  Console:  $(console_url)"
	console_note
	audio_ports_note
	if [ "$SETUP" = true ] && [ -f "$(data_root)/neopbx/$FIRST_PASSWORD_FILE" ]; then
		say "  Sign in:  as $OWNER, with the password in $(data_root)/neopbx/$FIRST_PASSWORD_FILE"
		say "            (sudo bash $DIR/neopbx-docker.sh owner-password prints it)"
	elif [ "$SETUP" = false ] && setup_code_ready; then
		say "  Sign in:  make the owner account on the console's first-run page; it asks for"
		say "            the setup code: sudo cat $(setup_code_file)"
	elif [ "$SETUP" = false ]; then
		say "  Sign in:  open the console now and make the owner account on its first-run page."
		say "            Until then, whoever reaches port $(server_port) first can make it."
	fi
	say "  Settings: $DIR/.env"
	say "  Manage:   sudo bash $DIR/neopbx-docker.sh status | update | logs | stop | start"
	https_on && return
	say ""
	say "The console speaks plain HTTP. Put a reverse proxy with HTTPS in front of it before"
	say "people sign in from other machines; the web caller needs HTTPS (docs/install.md)."
}

# install_failed STATUS: after an install that stopped half way, how to
# start it again (the data and .env stay)
install_failed() {
	[ "$1" = 0 ] && return
	printf '  %s\n' "The install did not finish. Fix the cause above, then start it again:" \
		"sudo bash $DIR/neopbx-docker.sh uninstall --yes --dir $DIR" \
		"and run the install again; the data and .env stay." >&2
}

# wait_link waits a little for the server's link to Asterisk and says how it is
wait_link() {
	local i health=""
	for i in $(seq 1 30); do
		health=$(api /api/health 2>/dev/null || true)
		grep -q '"asterisk":"connected"' <<<"$health" && {
			ok "The server is connected to Asterisk"
			return
		}
		grep -q '"asterisk":"off"' <<<"$health" && {
			ok "Asterisk is off on this server"
			return
		}
		sleep 1
	done
	warn "The server is not connected to Asterisk yet: ${health:-no answer}"
}

# keeper_held [SERVICE]: how many connections of signed-in apps and web callers the SIP keeper of
# SERVICE (sip-keeper or sip-keeper-b) holds. It fails when the keeper does
# not say: callers must then assume some, or a drained keeper that waits
# without its socket.
keeper_held() {
	local n service=${1:-sip-keeper} sock=/run/neopbx-sip-keeper/sock
	[ "$service" = sip-keeper ] || sock=/run/neopbx-sip-keeper/sock-b
	n=$(compose exec -T "$service" neopbx-server sip-keeper status --socket "$sock" 2>/dev/null | tr -d '[:space:]') || return 1
	[[ "$n" =~ ^[0-9]+$ ]] || return 1
	echo "$n"
}

# keeper_drain SERVICE: the keeper there takes no new device and waits
# without its socket once it holds no connection; prints how many it holds
keeper_drain() {
	local sock=/run/neopbx-sip-keeper/sock
	[ "$1" = sip-keeper ] || sock=/run/neopbx-sip-keeper/sock-b
	compose exec -T "$1" neopbx-server sip-keeper drain --socket "$sock" 2>/dev/null | tr -d '[:space:]'
}

# KEEPER_DRAINED_FILE names the keeper's slot an update drained (#2319,
# review 107): start leaves it out, so it does not come back as a fresh
# keeper of the old image. Beside it, the drained keeper's own mark in its
# volume brings a restarted container back idle, and the container's
# restart policy is off, so a reboot does not start it.
KEEPER_DRAINED_FILE="sip-keeper-drained"

# keeper_mark SERVICE CONTAINER: the slot's keeper was drained
keeper_mark() {
	docker update --restart=no "$2" >/dev/null 2>&1 || true
	printf '%s\n' "$1" >"$DIR/$KEEPER_DRAINED_FILE"
}

# keeper_unmark SERVICE CONTAINER...: the slot gets a new image: its marks
# go. The mark in the keepers' volume is removed through a running keeper
# container; recreating the slot restores its restart policy.
keeper_unmark() {
	local service=$1 sock=/run/neopbx-sip-keeper/sock c
	shift
	[ "$service" = sip-keeper ] || sock=/run/neopbx-sip-keeper/sock-b
	for c in "$@"; do
		if running "$c"; then
			docker exec "$c" rm -f "$sock.drained" >/dev/null 2>&1 || true
			break
		fi
	done
	if [ "$(cat "$DIR/$KEEPER_DRAINED_FILE" 2>/dev/null)" = "$service" ]; then
		rm -f "$DIR/$KEEPER_DRAINED_FILE"
	fi
}

# image_keeper_slots IMAGE: the server image knows the SIP keeper's second
# slot (#2319); one from before takes status --json as a usage error
image_keeper_slots() {
	local rc=0
	docker run --rm --network none --entrypoint neopbx-server "$1" sip-keeper status --json --socket /nonexistent/neopbx-sip-keeper/sock >/dev/null 2>&1 || rc=$?
	[ "$rc" != 2 ]
}

# keepers_held prints how many connections the keepers of both slots
# hold. A running keeper that does not answer counts as none when the
# install noted it drained; otherwise it fails.
keepers_held() {
	local n=0 h c service drained
	drained=$(cat "$DIR/$KEEPER_DRAINED_FILE" 2>/dev/null || true)
	for service in sip-keeper sip-keeper-b; do
		c=$KEEPER_CONTAINER
		[ "$service" = sip-keeper ] || c=$KEEPER_CONTAINER_B
		running "$c" || continue
		if h=$(keeper_held "$service"); then
			n=$((n + h))
		elif [ "$service" != "$drained" ]; then
			return 1
		fi
	done
	echo "$n"
}

# rollback_keeper_check VERSION: a server image from before the second
# slot dials only the first slot's keeper, which then has to run that
# image with the command it knows: both keepers are replaced (review 107
# of #2319). That cuts what they hold, so without --force it stops here.
rollback_keeper_check() {
	local n
	[ -f "$DIR/compose.yml.prev" ] ||
		die "The server $1 knows only the SIP keeper's first slot, and the compose file from before the update ($DIR/compose.yml.prev) is gone, so its SIP keeper could not run. Nothing changed."
	n=$(keepers_held) || n=""
	[ "$n" != 0 ] || return 0
	[ "$FORCE" = true ] ||
		die "The server $1 knows only the SIP keeper's first slot, so going back replaces the SIP keeper and cuts the ${n:-unknown number of} connection(s) of signed-in apps and web callers it holds. Nothing changed." \
			"Wait until they are over, or run the rollback with --force."
	warn "Cutting ${n:-the} connection(s) of signed-in apps and web callers: the SIP keeper is replaced with the server before (--force)."
}

# keeper_first_slot: after going back to a server image from before the
# second slot, the compose file from before the update comes back, so the
# first slot's keeper runs that image with the command it knows, and the
# second slot's container goes
keeper_first_slot() {
	cp "$DIR/compose.yml.prev" "$DIR/compose.yml"
	docker rm -f "$KEEPER_CONTAINER_B" >/dev/null 2>&1 || true
	rm -f "$DIR/$KEEPER_DRAINED_FILE"
	step "Starting the SIP keeper from before the update"
	compose up -d --no-deps --force-recreate sip-keeper
	ok "The SIP keeper runs the image from before the update; the second slot comes back with the next update"
}

# two_keepers: compose has the keeper's second slot
two_keepers() {
	local services
	services=$(compose config --services 2>/dev/null) || return 1
	grep -qx sip-keeper-b <<<"$services"
}

# renew_keeper: after the server's update the SIP keeper takes the new
# image. With the keeper's two slots (#2319) the free slot is recreated
# with it: one whose container does not run, whose keeper does not answer
# (drained by the update before), or which holds nothing. Once the new
# keeper answers, the keeper in the other slot is drained: it takes no new
# device and waits without its socket once its calls are over. A new
# keeper that does not answer leaves the one before taking connections.
# When both hold calls it waits up to KEEPER_WAIT seconds for one to hold
# none; else both keep the old image and the next update tries again.
renew_keeper() {
	if ! two_keepers; then
		renew_one_keeper
		return
	fi
	local services=(sip-keeper sip-keeper-b) containers=("$KEEPER_CONTAINER" "$KEEPER_CONTAINER_B")
	local held=("" "") i target="" want have answering=0 stale=0 deadline=$((SECONDS + KEEPER_WAIT))
	if ! running "$KEEPER_CONTAINER" && ! running "$KEEPER_CONTAINER_B"; then
		step "Starting the SIP keeper"
		compose up -d --no-deps sip-keeper sip-keeper-b
		return
	fi
	# Every keeper that answers runs the image already: nothing to do
	want=$(docker image inspect -f '{{.Id}}' "$(image_of sip-keeper)" 2>/dev/null || true)
	for i in 0 1; do
		running "${containers[$i]}" && held[i]=$(keeper_held "${services[$i]}") || held[i]=""
		[ -n "${held[$i]}" ] || continue
		answering=$((answering + 1))
		have=$(docker inspect -f '{{.Image}}' "${containers[$i]}" 2>/dev/null || true)
		[ -n "$want" ] && [ "$want" = "$have" ] || stale=$((stale + 1))
	done
	if [ "$answering" -gt 0 ] && [ "$stale" = 0 ]; then
		ok "The SIP keeper's image is unchanged; it keeps running"
		return
	fi
	while :; do
		# A keeper that holds nothing is recreated in place, else the slot
		# whose keeper does not answer (drained, or not running)
		for i in 0 1; do
			if [ "${held[$i]}" = 0 ]; then
				target=$i
				break
			fi
		done
		if [ -z "$target" ]; then
			for i in 0 1; do
				if [ -z "${held[$i]}" ]; then
					target=$i
					break
				fi
			done
		fi
		[ -z "$target" ] || break
		if [ "$SECONDS" -ge "$deadline" ]; then
			warn "Both SIP keepers hold connections of signed-in apps and web callers (${held[0]} and ${held[1]}), so they keep running the old image; the next update replaces one."
			return
		fi
		sleep 2
		for i in 0 1; do held[i]=$(keeper_held "${services[$i]}") || held[i]=""; done
	done
	local other=$((1 - target)) n=""
	step "Starting the new SIP keeper (${services[$target]})"
	keeper_unmark "${services[$target]}" "${containers[@]}"
	compose up -d --no-deps --force-recreate "${services[$target]}"
	deadline=$((SECONDS + KEEPER_ANSWER))
	until n=$(keeper_held "${services[$target]}"); do
		if [ "$SECONDS" -ge "$deadline" ]; then
			warn "The new SIP keeper (${containers[$target]}) does not answer, so the one before keeps taking the connections of signed-in apps and web callers. Its log: docker logs ${containers[$target]}"
			return
		fi
		sleep 1
	done
	if [ -n "${held[$other]}" ]; then
		n=$(keeper_drain "${services[$other]}") || n=""
		if [ -z "$n" ]; then
			warn "The SIP keeper before (${containers[$other]}) did not take the drain (a release before the second slot), so it keeps taking the connections of signed-in apps and web callers; the next update that finds it holding none replaces it."
			return
		fi
		keeper_mark "${services[$other]}" "${containers[$other]}"
		if [ "$n" != 0 ]; then
			ok "The SIP keeper runs $KEEPER_IMAGE (${containers[$target]}); the one before (${containers[$other]}) waits idle once its $n connection(s) of signed-in apps and web callers are over"
			return
		fi
	fi
	ok "The SIP keeper runs $KEEPER_IMAGE (${containers[$target]})"
}

# renew_one_keeper: the keeper of a compose file without the second slot
# takes the new image only while it holds no connection of a signed-in app
# or web caller, since recreating it ends them. It waits up to KEEPER_WAIT
# seconds for them to end; otherwise the old keeper keeps running and the
# next update tries again.
renew_one_keeper() {
	local want have held i
	if ! running "$KEEPER_CONTAINER"; then
		step "Starting the SIP keeper"
		compose up -d --no-deps sip-keeper
		return
	fi
	held=$(keeper_held) || held=unknown
	want=$(docker image inspect -f '{{.Id}}' "$(image_of sip-keeper)" 2>/dev/null || true)
	have=$(docker inspect -f '{{.Image}}' "$KEEPER_CONTAINER" 2>/dev/null || true)
	if [ "$held" != 0 ] && [ -n "$want" ] && [ "$want" = "$have" ]; then
		ok "The SIP keeper's image is unchanged; it keeps running"
		return
	fi
	i=0
	while [ "$held" != 0 ] && [ "$i" -lt "$KEEPER_WAIT" ]; do
		sleep 2
		i=$((i + 2))
		held=$(keeper_held) || held=unknown
	done
	if [ "$held" = 0 ]; then
		step "Updating the SIP keeper"
		compose up -d --no-deps sip-keeper
	else
		warn "The SIP keeper holds $held connection(s) of signed-in apps and web callers, so it keeps running the old image; the next update replaces it."
	fi
}

# asterisk_want: the image and the configuration compose makes Asterisk
# from; asterisk_have: those of the running container. The configuration
# counts as well as the image: a release that only adds a mount (#229)
# needs the container made again too (#259).
asterisk_want() {
	printf '%s %s\n' "$(docker image inspect -f '{{.Id}}' "$(image_of asterisk)" 2>/dev/null)" \
		"$(compose config --hash asterisk 2>/dev/null | awk '{print $2}')"
}

asterisk_have() {
	docker inspect -f '{{.Image}} {{index .Config.Labels "com.docker.compose.config-hash"}}' "$ASTERISK_CONTAINER" 2>/dev/null || true
}

# asterisk_plan WANT HAVE RUNNING CALLS FORCE: what an update does with
# Asterisk, from the image and configuration compose names (WANT), those
# the container runs (HAVE), whether it runs, the calls it has up and
# --force: start (it does not run), keep (same image and configuration),
# recreate (a change and no call up, or --force), wait (a change but calls
# are up). A recreated Asterisk ends every call; the server's update ends
# none.
asterisk_plan() {
	if [ "$3" != true ]; then
		echo start
	elif [ "$5" = true ]; then
		echo recreate
	elif [ "$1" = "$2" ]; then
		echo keep
	elif [ "$4" -gt 0 ]; then
		echo wait
	else
		echo recreate
	fi
}

# ---- The way back from an update (#123) ----
# Before an update replaces the server's image it makes a backup, and it
# notes that backup with the images it replaces in $DIR/rollback.env. Until
# the next update that replaces the server again, neopbx-docker.sh rollback
# puts those images back and restores that backup; only on the admin's
# command, never by itself. The backup holds no keys, because an update
# needs no passphrase: the keys stay in the data folder, which an update
# does not change and a restore there keeps. It leaves out recordings,
# voicemail and faxes too, which an update does not change either, and
# which a restore without them leaves as they are.
ROLLBACK_FILE=rollback.env
UPDATE_LEAVE_OUT=recordings,voicemail,fax

# rollback_get KEY: a value of rollback.env, empty without one
rollback_get() {
	[ -f "$DIR/$ROLLBACK_FILE" ] || return 0
	sed -n "s/^$1=//p" "$DIR/$ROLLBACK_FILE" | tail -n 1
}

# rollback_set KEY=VALUE...: rollback.env with these values, all of them or
# none; an empty value removes its key
rollback_set() {
	local file=$DIR/$ROLLBACK_FILE tmp kv sum=0
	local -a drop=() add=()
	for kv in "$@"; do
		drop+=(-e "^${kv%%=*}=")
		[ -z "${kv#*=}" ] || add+=("$kv")
	done
	tmp=$(mktemp "$DIR/.rollback.XXXXXX")
	# grep's 1 is no other line, above it an error
	[ ! -f "$file" ] || grep -v "${drop[@]}" "$file" >"$tmp" || sum=$?
	if [ "$sum" -le 1 ] && { [ ${#add[@]} -eq 0 ] || printf '%s\n' "${add[@]}" >>"$tmp"; } &&
		chmod 0600 "$tmp" && mv -f "$tmp" "$file"; then
		return 0
	fi
	rm -f "$tmp"
	die "Could not write $file, which notes the way back from an update." "Free some disk space (df -h $DIR), then run this again."
}

# drop_update_backup NAME: removes a backup an earlier update made
drop_update_backup() {
	[ -n "$1" ] || return 0
	case "$1" in */* | .*) return 0 ;; esac
	rm -f "$(data_root)/neopbx/backups/$1"
}

# update_backup: the backup before an update, made by the running server into
# the folder the way back takes it from, also when NEOPBX_BACKUP_DIR names
# another one; prints its file name
update_backup() {
	local out file errs dir=/var/lib/neopbx/backups
	errs=$(mktemp)
	# What the server says while it works (the conversion of transcripts
	# can take long) shows as it comes; its answer is read afterwards
	if ! out=$(docker exec -u neopbx "$SERVER_CONTAINER" neopbx-server backup --name "Before the update" --out "$dir" \
		--leave-out "$UPDATE_LEAVE_OUT" 2> >(tee "$errs" | LC_ALL=C tr -d '\000-\010\013-\037\177' | sed 's/^/  | /' >&2)); then
		if grep -q 'can be left out' "$errs"; then
			# A server that knows other optional groups: the whole backup
			warn "The server does not take the groups this script leaves out ($UPDATE_LEAVE_OUT); the backup holds them."
			out=$(docker exec -u neopbx "$SERVER_CONTAINER" neopbx-server backup --name "Before the update" --out "$dir" \
				2> >(LC_ALL=C tr -d '\000-\010\013-\037\177' | sed 's/^/  | /' >&2)) || out=""
		else
			out=""
		fi
	fi
	rm -f "$errs"
	if [ -z "$out" ]; then
		die "The backup before the update failed, so nothing was updated." \
			"Free disk space in $(data_root)/neopbx/backups if it is full, or update without a way back: --no-backup"
	fi
	file=$(sed -n 's/^Wrote \([^ ]*\.tar\) .*/\1/p' <<<"$out" | head -n 1)
	file=${file##*/}
	[ -n "$file" ] || die "The backup before the update did not name its file, so nothing was updated." \
		"Update without a way back: --no-backup"
	[ -f "$(host_path "$dir/$file")" ] || die "The backup before the update, $file, is not in $(host_path "$dir"), so nothing was updated." \
		"Is that folder the one the server's container has as /var/lib/neopbx? Or update without a way back: --no-backup"
	printf '%s\n' "$file"
}

# keep_way_back SERVER_IMAGE: before an update replaces the server's
# image, the backup and the note of the images it replaces. --no-backup
# updates without them.
keep_way_back() {
	local old_server=$1 old_asterisk backup old_version
	if [ "$NO_BACKUP" = true ]; then
		warn "No backup before this update (--no-backup): there is no way back from it."
		rollback_set "PREVIOUS_BACKUP=$(rollback_get UPDATE_BACKUP)" ROLLBACK_SERVER= ROLLBACK_ASTERISK= ROLLBACK_VERSION= UPDATE_BACKUP=
		return 0
	fi
	running "$SERVER_CONTAINER" || die "The server does not run, so the update cannot make the backup it keeps as the way back." \
		"Start it (neopbx-docker.sh start server), or update without a way back: --no-backup"
	if [ -n "${DOCKER_UPDATE_PROGRESS_STARTED:-}" ]; then
		write_progress install "${DOCKER_UPDATE_PROGRESS_VERSION:-$VERSION}" backup "$DOCKER_UPDATE_PROGRESS_STARTED"
	fi
	step "Backing up before the update (without keys, recordings, voicemail and faxes; this takes a while on a large install)"
	local at
	at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
	backup=$(update_backup)
	old_asterisk=$(docker inspect -f '{{.Image}}' "$ASTERISK_CONTAINER" 2>/dev/null || true)
	old_version=$(image_version "$old_server")
	# A backup an update that did not end healthy kept as the one before
	# is no way back any more
	drop_update_backup "$(rollback_get PREVIOUS_BACKUP)"
	rollback_set "PREVIOUS_BACKUP=$(rollback_get UPDATE_BACKUP)" "ROLLBACK_SERVER=$old_server" \
		"ROLLBACK_ASTERISK=$old_asterisk" "ROLLBACK_VERSION=$old_version" "UPDATE_BACKUP=$backup" "ROLLBACK_AT=$at"
	ok "Backup $backup; the way back while this update is the last: neopbx-docker.sh rollback"
}

# settle_way_back: after a healthy update the backup of the update before
# goes; this update's stays until the next one replaces the server
settle_way_back() {
	drop_update_backup "$(rollback_get PREVIOUS_BACKUP)"
	rollback_set PREVIOUS_BACKUP=
}

# way_back_images: the images the way back puts back, for the old images'
# cleanup to keep
way_back_images() {
	rollback_get ROLLBACK_SERVER
	rollback_get ROLLBACK_ASTERISK
}

# healthy_within SECONDS CONTAINER: the container is healthy within that
# time (no exit, unlike wait_healthy)
healthy_within() {
	local deadline=$((SECONDS + $1))
	while [ "$SECONDS" -lt "$deadline" ]; do
		[ "$(health_of "$2")" = healthy ] && return 0
		sleep 2
	done
	[ "$(health_of "$2")" = healthy ]
}

# MEDIA_KINDS are the folders of the server's media folder whose files a
# rollback's restore leaves as they are: recordings, voicemail, faxes
MEDIA_KINDS="recordings voicemail fax"

# keep_after_update AT TO: the files of recordings, voicemail and faxes made
# after AT are in TO too, with their folders, as second names where the disk
# allows. The server's housekeeping removes the ones that no row names, and
# cannot delete them there. They stay in place as well: the backup was made a
# while after AT, so its database can name some of them. Prints how many.
keep_after_update() {
	local at=$1 to=$2 media kind f rel n=0 failed=0
	media=$(data_root)/neopbx/media
	for kind in $MEDIA_KINDS; do
		[ -d "$media/$kind" ] || continue
		while IFS= read -r -d '' f; do
			rel=${f#"$media"/}
			if mkdir -p "$to/$(dirname "$rel")" && { ln -f "$f" "$to/$rel" 2>/dev/null || cp -p "$f" "$to/$rel"; }; then
				n=$((n + 1))
			else
				failed=$((failed + 1))
			fi
		done < <(find "$media/$kind" -type f -newermt "$at" -print0 2>/dev/null)
	done
	[ "$failed" = 0 ] || warn "$failed file(s) of voicemail, faxes and recordings since the update could not be copied to $to." \
		"The server deletes those that the restored data does not name. Copy them from $media by hand soon."
	printf '%s\n' "$n"
}

# rollback_question FILE AT KEPT_IN: what the way back changes, in plain
# words, with what the server counts since the backup
rollback_question() {
	local file=$1 at=$2 to=$3 counts line="" k v
	if counts=$(docker exec -u neopbx "$SERVER_CONTAINER" neopbx-server backup changes "/var/lib/neopbx/backups/$file" 2>/dev/null) &&
		[ -n "$counts" ]; then
		while IFS='=' read -r k v; do
			case $k in
			calls) line+="$v call(s) in the journal, " ;;
			voicemails) line+="$v voicemail(s), " ;;
			faxes) line+="$v fax(es), " ;;
			recordings) line+="$v recording(s), " ;;
			chat_messages) line+="$v chat message(s), " ;;
			esac
		done <<<"$counts"
		line="Since then: ${line%, }."
	else
		line="The server did not say what came since then."
	fi
	cat <<EOF
The way back puts back the version from before the update of $at and the data of the backup $file from then.
$line
They leave the lists, and so do the accounts, settings, extensions and API tokens changed since then:
a password changed since then works again, and everyone signs in again. A token revoked or an account
disabled since then stays so, and an account deleted since then comes back disabled.
The files of voicemail, faxes and recordings since then are kept in $to, where nothing deletes them.
Items deleted since then come back in the lists without their files.
The database as it is now is kept first, in the backup folder (database-as-is-...).
EOF
}

# rollback_asterisk IMAGE: Asterisk's image from before the update back,
# which ends its calls: only while none is up (a count that fails counts
# as calls up), unless --force; else it keeps its new image and the next
# rollback or update tries again
rollback_asterisk() {
	local image=$1 calls=0 shown
	if [ -z "$image" ] || [ "$image" = "$(docker inspect -f '{{.Image}}' "$ASTERISK_CONTAINER" 2>/dev/null || true)" ]; then
		rollback_set ROLLBACK_ASTERISK=
		return 0
	fi
	if ! docker image inspect "$image" >/dev/null 2>&1; then
		warn "Asterisk's image from before the update ($image) is no longer on this machine; Asterisk keeps the one it runs."
		rollback_set ROLLBACK_ASTERISK=
		return 0
	fi
	if running "$ASTERISK_CONTAINER"; then
		calls=$(active_calls) || calls=unknown
	fi
	shown=$calls
	[ "$calls" = unknown ] && calls=1
	if [ "$calls" -gt 0 ] && [ "$FORCE" != true ]; then
		warn "Asterisk keeps its image from after the update while $shown call(s) are up." \
			"Put the one from before back when they are over: neopbx-docker.sh rollback; or end them now: neopbx-docker.sh rollback --force"
		return 0
	fi
	[ "$calls" -eq 0 ] || warn "Ending $shown call(s): Asterisk gets its image from before the update (--force)."
	pin_tag ASTERISK_TAG "$PIN_ROLLBACK"
	docker tag "$image" "$(image_tag_of asterisk)"
	back_to_image ASTERISK_TAG asterisk "$image" "$(docker inspect -f '{{.Image}}' "$ASTERISK_CONTAINER" 2>/dev/null || true)"
	compose up -d --no-deps --force-recreate asterisk
	WAIT_HINT="Its image is the one from before the update; the next update installs the new one again."
	wait_healthy "$ASTERISK_CONTAINER"
	WAIT_HINT=""
	rollback_set ROLLBACK_ASTERISK=
}

# restore_with IMAGE FILE: tags IMAGE under the server's name and has it
# restore FILE, the server stopped. --database-as-is: the restore does not
# open the current database, which the update may have left so that no
# server opens it (a migration that failed); it keeps it as it lies in the
# backup folder instead of a safety backup.
restore_with() {
	docker tag "$1" "$(image_tag_of server)"
	compose run --rm --no-deps -T server neopbx-server restore "/var/lib/neopbx/backups/$2" --yes --database-as-is </dev/null
}

# way_back_run: a name for this run, so its second step takes no other one's note
way_back_run() { echo "$$-$(date -u +%s)"; }

# way_back ARGS: neopbx-server way-back with the image under the server's name,
# the server stopped
way_back() {
	compose run --rm --no-deps -T server neopbx-server way-back "$@" </dev/null
}

# cmd_rollback: the images from before the last update that replaced the
# server, and the data from the backup it made then. Only on the admin's
# command; the server part and Asterisk's are noted done each on its own.
cmd_rollback() {
	need_root
	need_docker
	[ -f "$DIR/compose.yml" ] || die "NeoPBX is not installed in $DIR."
	local server asterisk file root at
	server=$(rollback_get ROLLBACK_SERVER)
	asterisk=$(rollback_get ROLLBACK_ASTERISK)
	file=$(rollback_get UPDATE_BACKUP)
	at=$(rollback_get ROLLBACK_AT)
	KEEPER_IMAGE="the image from before the update"
	# The server went back already; Asterisk waited for its calls
	if [ -z "$server" ] && [ -n "$asterisk" ]; then
		step "Asterisk's image from before the update"
		rollback_asterisk "$asterisk"
		wait_link
		renew_keeper
		refresh_docker_updater_status
		return 0
	fi
	[ -n "$server" ] && [ -n "$file" ] || die "There is no way back: no update replaced the server since the last rollback, or it ran with --no-backup."
	root=$(data_root)
	[ -f "$root/neopbx/backups/$file" ] || die "The backup from before the update, $file, is no longer in $root/neopbx/backups."
	docker image inspect "$server" >/dev/null 2>&1 || die "The server's image from before the update ($server) is no longer on this machine."
	# The restore keeps the database as it lies in the backup folder
	local need free copies
	need=$(database_kb)
	# The restore puts the copy into the server's own backup folder
	copies=$(host_path "$(env_get NEOPBX_BACKUP_DIR /var/lib/neopbx/backups)")
	free=$({ [ -z "$copies" ] || df -Pk "$copies" 2>/dev/null || true; } | awk 'NR == 2 {print $4}')
	if [ -n "$need" ] && [ -n "$free" ] && [ "$free" -lt $((need + need / 10)) ]; then
		die "The copy of the database the restore keeps needs about $((need / 1024)) MB, and $copies has $((free / 1024)) MB free. Nothing changed." \
			"Free some disk space, then run rollback again."
	fi
	local kept_in
	kept_in=$root/after-update-$(tr -d ':' <<<"${at:-unknown}")
	step "What the way back changes"
	rollback_question "$file" "$at" "$kept_in" | sed 's/^/  /'
	ask "Go back to the version from before the update?" || die "Nothing changed."
	local one_slot=false
	if two_keepers && ! image_keeper_slots "$server"; then
		one_slot=true
		rollback_keeper_check "$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.version"}}' "$server" 2>/dev/null || echo before)"
	fi
	local new
	new=$(docker image inspect -f '{{.Id}}' "$(image_of server)" 2>/dev/null || true)
	# The image from before goes under the server's name, which compose
	# then has to take by tag, not by the release's digest
	pin_tag SERVER_TAG "$PIN_ROLLBACK"
	step "Stopping the server; Asterisk keeps running"
	compose stop server
	# The update's image carries over what has ended since the backup, and ends
	# the sign-ins it brings back
	# An update by digest leaves its image without a tag
	[ -z "$new" ] || docker tag "$new" "$(image_tag_of server)"
	local noted=true run
	run=$(way_back_run)
	way_back before --run "$run" --kept-at "$at" || noted=false
	# The image from before wrote the backup and restores it without
	# opening the database the update left; an image from before this
	# option knew no --database-as-is, and then the update's image does
	step "Restoring $file with the server from before the update"
	if ! restore_with "$server" "$file"; then
		step "Restoring $file with the server of the update"
		if [ -z "$new" ] || ! restore_with "$new" "$file"; then
			[ -z "$new" ] || docker tag "$new" "$(image_tag_of server)"
			compose up -d --no-deps server
			if healthy_within "$HEALTH_TIMEOUT" "$SERVER_CONTAINER"; then
				die "The restore failed, so nothing was put back; the server runs the new version again." \
					"Its log: neopbx-docker.sh logs server"
			fi
			die "The restore failed, and the server of the update does not come up either." \
				"What the restore left: cd $DIR && docker compose run --rm --no-deps server neopbx-server restore --status" \
				"Its log: neopbx-docker.sh logs server"
		fi
		docker tag "$server" "$(image_tag_of server)"
	fi
	if [ -n "$new" ]; then
		docker tag "$new" "$(image_tag_of server)"
		way_back after --run "$run" || noted=false
		docker tag "$server" "$(image_tag_of server)"
	else
		noted=false
	fi
	[ "$noted" = true ] ||
		warn "Not everything that was revoked or disabled since the backup could be carried over. Look through the accounts and API tokens once the server runs."
	local kept
	kept=$(keep_after_update "$at" "$kept_in")
	[ "$kept" = 0 ] || ok "Kept $kept file(s) of voicemail, faxes and recordings since the update in $kept_in"
	back_to_image SERVER_TAG server "$server" "$new"
	step "Starting the server from before the update"
	compose up -d --no-deps --force-recreate server
	WAIT_HINT="Its data is the backup's and its image the one from before the update. To go forward again: neopbx-docker.sh update"
	wait_healthy "$SERVER_CONTAINER"
	WAIT_HINT=""
	rollback_set ROLLBACK_SERVER= ROLLBACK_VERSION=
	rollback_asterisk "$asterisk"
	wait_link
	if [ "$one_slot" = true ]; then
		keeper_first_slot
	else
		renew_keeper
	fi
	refresh_docker_updater_status
	ok "Back on the version from before the update, with the data of $file. The next update installs the new version again."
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

# fetch_release VERSION DIR: the release's SHA256SUMS, checked with the
# release key this script holds, then its neopbx-docker.sh and
# compose.yml, each checked against it, into DIR
fetch_release() {
	local version=$1 dir=$2 base name want got
	base="$RELEASES_URL/v$version"
	command -v openssl >/dev/null 2>&1 || die "openssl is missing; it checks the release's signature." "Install it: apt-get install openssl"
	if ! curl -fsSL --proto '=https' --tlsv1.2 -o "$dir/SHA256SUMS" "$base/SHA256SUMS" ||
		! curl -fsSL --proto '=https' --tlsv1.2 -o "$dir/SHA256SUMS.sig" "$base/SHA256SUMS.sig"; then
		die "The release $version could not be downloaded from $base. Nothing was changed." \
			"Check the version on github.com/neo-stk/neopbx/releases and this machine's connection."
	fi
	openssl pkeyutl -verify -pubin -inkey <(printf '%s\n' "$RELEASE_KEY") -rawin -in "$dir/SHA256SUMS" -sigfile "$dir/SHA256SUMS.sig" >/dev/null 2>&1 ||
		die "The signature of the release $version does not check with the release key of this install. Nothing was changed." \
			"Someone may have changed its files; report it at github.com/neo-stk/neopbx/issues."
	for name in neopbx-docker.sh compose.yml; do
		curl -fsSL --proto '=https' --tlsv1.2 -o "$dir/$name" "$base/$name" ||
			die "$name of the release $version could not be downloaded. Nothing was changed."
		want=$(awk -v n="$name" '$2 == n {print $1}' "$dir/SHA256SUMS")
		got=$(sha256sum "$dir/$name" | cut -d' ' -f1)
		[ -n "$want" ] && [ "$want" = "$got" ] ||
			die "$name of the release $version does not match its signed checksum. Nothing was changed." \
				"Someone may have changed its files; report it at github.com/neo-stk/neopbx/issues."
	done
	# Signed files are a release of ours; the asked one names its version
	[ "$(sed -n 's/^VERSION="\(.*\)"$/\1/p' "$dir/neopbx-docker.sh" | head -n 1)" = "$version" ] ||
		die "The files at v$version are those of another release. Nothing was changed." \
			"Report it at github.com/neo-stk/neopbx/issues."
	ok "Release $version: signature and checksums check with this install's release key"
}

# update_to_release: update --release VERSION hands the update to that
# release's own manager and compose.yml, once they check
update_to_release() {
	if version_older "$RELEASE" "$VERSION"; then
		warn "$RELEASE is older than this install's $VERSION. A server older than the one that last ran refuses its database; the way back from an update is neopbx-docker.sh rollback."
	fi
	local dir arg skip=false args=() status=0
	dir=$(mktemp -d)
	RELEASE_STAGE=$dir
	trap 'rm -rf "$RELEASE_STAGE"' EXIT
	fetch_release "$RELEASE" "$dir"
	# The same options, but the release named again and the images pulled
	# by the digests its compose.yml names
	for arg in "${ARGS[@]}"; do
		if [ "$skip" = true ]; then skip=false && continue; fi
		case "$arg" in --release) skip=true && continue ;; esac
		args+=("$arg")
	done
	[ -n "$IMAGES_FROM" ] || [ "$PULL" = true ] || args+=(--pull)
	step "Updating to the release $RELEASE with its own manager"
	# Not exec: the folder goes when the manager is done, also when only this
	# script is told to end
	trap : TERM HUP
	bash "$dir/neopbx-docker.sh" "${args[@]}" --dir "$DIR" || status=$?
	exit "$status"
}

# container_version: the version the server in the container is, as its own
# binary says; empty when it does not say
container_version() {
	docker exec "$SERVER_CONTAINER" neopbx-server version 2>/dev/null | sed -n '1s/^neopbx-server \([^ ]*\).*/\1/p'
}

# check_updated: an update ends well only when the server that runs is this
# script's version (#3055). A tag the admin set in .env keeps its image: by
# hand that is said instead of "Updated", and a release the console asked
# for was not installed.
check_updated() {
	local have
	have=$(container_version) || true
	[ "$have" != "$VERSION" ] || return 0
	if [ "$(tag_set_by SERVER_TAG)" = user ] && [ -z "${DOCKER_UPDATE_PROGRESS_VERSION:-}" ]; then
		KEPT_VERSION=${have:-unknown}
		return 0
	fi
	die "The update did not install $VERSION: the server that runs is ${have:-one that does not say its version}." \
		"Look at SERVER_IMAGE and SERVER_TAG in $DIR/.env: without them the update takes the image of $VERSION."
}

cmd_update() {
	need_root
	need_docker
	[ -z "$RELEASE" ] || update_to_release
	[ -f "$DIR/compose.yml" ] || [ -f "$SCRIPT_DIR/compose.yml" ] || die "NeoPBX is not installed in $DIR."
	[ -f "$DIR/.env" ] || die "NeoPBX is not installed in $DIR: .env is missing." "Install it: neopbx-docker.sh install"
	check_image_tarballs
	copy_files
	# The images by tag or digest before anything names them: the firewall
	# helper's file below takes the server's image (#121)
	check_image_tags
	unpin_tags "$PIN_ROLLBACK"
	pin_loaded_images
	apply_sip_firewall
	write_env
	check_rtp_range update
	check_sip_ports
	make_folders
	# The images the containers run before the update: they stay as the
	# way back, older ones go once the update is healthy (#160)
	local replaced
	replaced=$(running_images)
	# Before the server is made again: while it has no owner, its setup
	# asks for this code
	make_setup_code || true
	get_images
	pin_loaded_others
	digest_notes
	check_meetings_fence
	check_meetings_update
	local old_server
	old_server=$(docker inspect -f '{{.Image}}' "$SERVER_CONTAINER" 2>/dev/null || true)
	if [ -n "$old_server" ] && [ "$old_server" != "$(docker image inspect -f '{{.Id}}' "$(image_of server)" 2>/dev/null)" ]; then
		keep_way_back "$old_server"
	fi

	if sip_firewall_wanted; then
		step "Updating the firewall helper"
		compose up -d --no-deps sip-firewall
	fi
	note_docker_update server_replaced
	if [ -n "${DOCKER_UPDATE_PROGRESS_STARTED:-}" ]; then
		write_progress install "${DOCKER_UPDATE_PROGRESS_VERSION:-$VERSION}" install "$DOCKER_UPDATE_PROGRESS_STARTED"
	fi
	step "Updating the server"
	if [ "$FIREWALL_CHANGED" = true ]; then
		compose up -d --no-deps --force-recreate server
	else
		compose up -d --no-deps server
	fi
	if [ -n "$(rollback_get ROLLBACK_SERVER)" ]; then
		WAIT_HINT="The way back to the version before: neopbx-docker.sh rollback"
	fi
	wait_healthy "$SERVER_CONTAINER"
	WAIT_HINT=""
	local KEPT_VERSION=""
	check_updated
	apply_meetings_fence
	apply_meetings
	restart_meetings_configs

	local want have is_running=false calls=0 shown
	want=$(asterisk_want)
	have=$(asterisk_have)
	if running "$ASTERISK_CONTAINER"; then
		is_running=true
		# Unknown counts as calls up: an update never ends calls it could not see
		calls=$(active_calls) || calls=unknown
	fi
	shown=$calls
	[ "$calls" = unknown ] && calls=1
	case "$(asterisk_plan "$want" "$have" "$is_running" "$calls" "$FORCE")" in
	start)
		step "Starting Asterisk"
		compose up -d --no-deps asterisk
		;;
	recreate)
		[ "$calls" -gt 0 ] && [ "$want" != "$have" ] && warn "Ending $shown call(s): Asterisk is recreated (--force)."
		step "Updating Asterisk"
		compose up -d --no-deps asterisk
		;;
	wait)
		if [ "$shown" = unknown ]; then
			warn "Asterisk has a new image or configuration, but it does not say how many calls are up, so it keeps running the old one."
		else
			warn "Asterisk has a new image or configuration, but $calls call(s) are up, so it keeps running the old one."
		fi
		say "  Update it once the calls are over, or end them now: neopbx-docker.sh update --force"
		note_docker_update asterisk_waits
		;;
	keep)
		ok "Asterisk's image and configuration are unchanged; it keeps running"
		;;
	esac
	if [ -n "$(rollback_get ROLLBACK_SERVER)" ]; then
		WAIT_HINT="The way back to the version before: neopbx-docker.sh rollback"
	fi
	wait_healthy "$ASTERISK_CONTAINER"
	WAIT_HINT=""
	wait_link
	renew_keeper
	settle_way_back
	setup_docker_updater
	remove_old_images "$replaced" "$(way_back_images)"
	warn_setup_open
	audio_ports_note
	if [ -n "$KEPT_VERSION" ]; then
		warn "The server runs $KEPT_VERSION, not $VERSION, because $DIR/.env sets SERVER_TAG. Remove SERVER_TAG and update again to run $VERSION. Console: $(console_url)"
		return 0
	fi
	ok "Updated to $VERSION. Console: $(console_url)"
}

# running_images: the image IDs the server, Asterisk and the SIP keeper run
running_images() {
	local c
	for c in "$SERVER_CONTAINER" "$ASTERISK_CONTAINER" "$KEEPER_CONTAINER" "$KEEPER_CONTAINER_B"; do
		docker inspect -f '{{.Image}}' "$c" 2>/dev/null || true
	done
}

# remove_old_images KEEP...: after a healthy update, the images of the
# server's and Asterisk's repositories that no container runs and that are
# not one the update replaced (KEEP, the way back). An image still in use
# stays: nothing is forced.
remove_old_images() {
	local keep repo line ref id removed=0
	keep=" $(printf '%s\n' "$@" | xargs) $(running_images | xargs) "
	# The images under the registry path before the rename go the same way
	for repo in "$(image_tag_of server)" "$(image_tag_of asterisk)" "$OLD_REGISTRY/neopbx" "$OLD_REGISTRY/neopbx-asterisk"; do
		repo=${repo%:*}
		[ -n "$repo" ] || continue
		while read -r line; do
			ref=${line% *} id=${line##* }
			case "$keep" in *" $id "*) continue ;; esac
			case "$ref" in *:\<none\>) ref=$id ;; esac
			docker image rm "$ref" >/dev/null 2>&1 && removed=$((removed + 1))
		done < <(docker image ls --no-trunc --format '{{.Repository}}:{{.Tag}} {{.ID}}' "$repo" 2>/dev/null)
	done
	[ "$removed" -eq 0 ] || ok "Removed $removed image(s) older than the one the update replaced"
}

cmd_status() {
	need_root
	need_docker
	[ -f "$DIR/compose.yml" ] || die "NeoPBX is not installed in $DIR."
	say "NeoPBX Docker manager $VERSION in $DIR"
	compose ps
	say ""
	say "Server:   $(health_of "$SERVER_CONTAINER")  $(image_of server)"
	say "Asterisk: $(health_of "$ASTERISK_CONTAINER")  $(image_of asterisk)"
	digest_notes
	say "Health:   $(api /api/health 2>/dev/null || echo 'no answer')"
	if running "$ASTERISK_CONTAINER"; then
		say "Calls:    $(active_calls || echo unknown) up"
	fi
	local c service n
	for c in "$KEEPER_CONTAINER" "$KEEPER_CONTAINER_B"; do
		service="sip-keeper"
		[ "$c" = "$KEEPER_CONTAINER" ] || service="sip-keeper-b"
		if running "$c"; then
			if n=$(keeper_held "$service"); then
				say "Keeper:   running, $n connection(s) of signed-in apps and web callers held  $c"
			elif [ "$(cat "$DIR/$KEEPER_DRAINED_FILE" 2>/dev/null)" = "$service" ]; then
				# An update drained it; it waits without its socket by design
				say "Keeper:   drained, idle until the next update replaces it  $c"
			else
				say "Keeper:   running, not answering  $c"
			fi
		elif [ "$c" = "$KEEPER_CONTAINER" ] || docker inspect "$c" >/dev/null 2>&1; then
			say "Keeper:   $(health_of "$c")  $c"
		fi
	done
	say "Console:  $(console_url)"
	console_note
	warn_setup_open
	audio_ports_note
	if [ -f "$(data_root)/neopbx/$FIRST_PASSWORD_FILE" ]; then
		warn "$(data_root)/neopbx/$FIRST_PASSWORD_FILE still holds the first owner password. Change it in the console: the server deletes the file then."
	fi
}

cmd_logs() {
	need_root
	[ -f "$DIR/compose.yml" ] || die "NeoPBX is not installed in $DIR."
	local args=(logs --tail "$TAIL")
	[ "$FOLLOW" = true ] && args+=(--follow)
	[ -n "$TARGET" ] && args+=("$TARGET")
	compose "${args[@]}"
}

cmd_stop() {
	need_root
	need_docker
	[ -f "$DIR/compose.yml" ] || die "NeoPBX is not installed in $DIR."
	if [ "$TARGET" != server ] && running "$ASTERISK_CONTAINER"; then
		local calls
		calls=$(active_calls) || calls=unknown
		if [ "$calls" != 0 ] && [ "$FORCE" != true ]; then
			ask "$calls call(s) are up and end when Asterisk stops. Stop it?" || die "Nothing stopped."
		fi
	fi
	if [ -n "$TARGET" ]; then
		compose stop "$TARGET"
	else
		compose stop
	fi
	case "$TARGET" in
	server) ok "The server stopped. Asterisk keeps running: emergency calls and inbound calls take the failsafe." ;;
	asterisk) ok "Asterisk stopped. No calls until it starts again." ;;
	*) ok "NeoPBX stopped." ;;
	esac
}

# start_all starts every service but a keeper slot an update drained
# (KEEPER_DRAINED_FILE), which waits stopped for the next update.
start_all() {
	local drained services=()
	drained=$(cat "$DIR/$KEEPER_DRAINED_FILE" 2>/dev/null || true)
	if [ -z "$drained" ]; then
		compose up -d --no-recreate
		return
	fi
	mapfile -t services < <(compose config --services 2>/dev/null | grep -vx "$drained")
	compose up -d --no-recreate "${services[@]}"
}

cmd_start() {
	need_root
	need_docker
	[ -f "$DIR/compose.yml" ] || die "NeoPBX is not installed in $DIR."
	case "$TARGET" in
	server)
		compose up -d --no-recreate --no-deps server
		wait_healthy "$SERVER_CONTAINER"
		;;
	asterisk)
		compose up -d --no-recreate --no-deps asterisk
		wait_healthy "$ASTERISK_CONTAINER"
		;;
	*)
		start_all
		wait_healthy "$SERVER_CONTAINER" "$ASTERISK_CONTAINER"
		;;
	esac
	wait_link
	warn_setup_open
}

cmd_uninstall() {
	need_root
	need_docker
	installed || die "NeoPBX is not installed in $DIR."
	local root
	root=$(data_root)
	if [ "$PURGE" = true ]; then
		ask "Remove NeoPBX and DELETE its data in $root, its settings and its images?" || die "Nothing removed."
	else
		ask "Remove NeoPBX's containers? The data in $root and the settings in $DIR/.env stay." || die "Nothing removed."
	fi
	realnet_timer_off
	remove_docker_updater
	local server="" asterisk="" image
	if [ -f "$DIR/compose.yml" ]; then
		server=$(image_of server)
		asterisk=$(image_of asterisk)
		# The firewall helper keeps its table when it stops: removed after it
		compose down --volumes --remove-orphans
		[ -f "$DIR/$FIREWALL_FILE" ] && remove_firewall_table
		docker rm -f "$FENCE_CONTAINER" >/dev/null 2>&1 || true
		remove_fence_table
	else
		# Every container_name of compose.yml. The tables go with the image the
		# server ran, as after compose down
		image=$(docker inspect -f '{{.Image}}' "$SERVER_CONTAINER" 2>/dev/null || true)
		docker rm -f "$SERVER_CONTAINER" "$ASTERISK_CONTAINER" "$KEEPER_CONTAINER" "$KEEPER_CONTAINER_B" "$FIREWALL_CONTAINER" \
			"$SIP_CONTAINER" "$FENCE_CONTAINER" neopbx-livekit neopbx-valkey neopbx-egress >/dev/null 2>&1 || true
		if [ -n "$image" ]; then
			remove_firewall_table "$image"
			remove_fence_table "$image"
		fi
	fi
	rm -f "$DIR/compose.yml" "$DIR/compose.yml.prev" "$DIR/neopbx-docker.sh" "$DIR/$FIREWALL_FILE" "$DIR/$ROLLBACK_FILE" "$DIR/$KEEPER_DRAINED_FILE"
	if [ "$PURGE" = true ]; then
		# Only the folders the install made: DATA_ROOT may name a folder that
		# holds other things too
		rm -rf "$root/neopbx" "$root/asterisk" "$DIR/.env"
		rmdir "$root" "$DIR" 2>/dev/null || true
		for image in "$server" "$asterisk"; do
			[ -n "$image" ] && docker image rm "$image" >/dev/null 2>&1 || true
		done
		ok "NeoPBX and its data are removed."
	else
		ok "NeoPBX is removed. Kept: $root and $DIR/.env; an install into $DIR uses them again."
	fi
}

cmd_owner_password() {
	need_root
	local file
	file="$(data_root)/neopbx/$FIRST_PASSWORD_FILE"
	[ -f "$file" ] || die "There is no first owner password in $file." \
		"It was deleted, or the install left the owner account to the console's first-run page." \
		"A new password for an account: docker exec -it -u neopbx $SERVER_CONTAINER neopbx-server reset-password USERNAME"
	cat "$file"
}

# cmd_backup: a backup from the running server. The server cannot read
# .env in its container, so the script hands it a copy in the data folder
# for the time of the backup; it goes into the backup only with a
# passphrase.
cmd_backup() {
	need_root
	need_docker
	[ -f "$DIR/compose.yml" ] || die "NeoPBX is not installed in $DIR."
	running "$SERVER_CONTAINER" || die "The server does not run. Start it first: neopbx-docker.sh start"
	if [ -n "$PASSPHRASE_FILE" ] && [ ! -r "$PASSPHRASE_FILE" ]; then
		die "The passphrase file $PASSPHRASE_FILE cannot be read."
	fi
	local root settings args out file rc=0
	root=$(data_root)
	settings="$root/neopbx/.backup-settings.env"
	args=(neopbx-server backup)
	if [ -f "$DIR/.env" ]; then
		install -m 600 -o "$SERVER_ID" -g "$SERVER_ID" "$DIR/.env" "$settings"
		args+=(--env-file /var/lib/neopbx/.backup-settings.env)
	fi
	[ -n "$BACKUP_NAME" ] && args+=(--name "$BACKUP_NAME")
	if [ -n "$PASSPHRASE_FILE" ]; then
		args+=(--passphrase-file -)
		out=$(docker exec -i -u neopbx "$SERVER_CONTAINER" "${args[@]}" <"$PASSPHRASE_FILE") || rc=$?
	else
		out=$(docker exec -u neopbx "$SERVER_CONTAINER" "${args[@]}") || rc=$?
	fi
	rm -f "$settings"
	[ -z "$out" ] || printf '%s\n' "$out"
	[ "$rc" = 0 ] || die "The backup failed."
	# NEOPBX_BACKUP_DIR can be another folder than data/neopbx/backups
	file=$(sed -n 's/^Wrote \([^ ]*\.tar\) .*/\1/p' <<<"$out" | head -n 1)
	if [ -n "$(host_path "$file")" ]; then
		ok "The backup is $(host_path "$file"). Copy it off this machine."
	else
		ok "The backup is $file in the container $SERVER_CONTAINER. Copy it off this machine."
	fi
}

# cmd_restore: stop the server (Asterisk keeps running with the
# failsafe), restore FILE with a one-off container of the server's image,
# start the server again. The server swaps nothing in while it runs.
cmd_restore() {
	need_root
	need_docker
	[ -f "$DIR/compose.yml" ] || die "NeoPBX is not installed in $DIR."
	[ -f "$RESTORE_FILE" ] || die "There is no file $RESTORE_FILE."
	if [ -n "$PASSPHRASE_FILE" ] && [ ! -r "$PASSPHRASE_FILE" ]; then
		die "The passphrase file $PASSPHRASE_FILE cannot be read."
	fi
	ask "Replace the accounts, settings and keys of this NeoPBX with the backup $(basename "$RESTORE_FILE")? A safety backup is made first." ||
		die "Nothing restored."
	local root upload args rc=0
	root=$(data_root)
	upload="$root/neopbx/.restore-upload.tar"
	install -m 600 -o "$SERVER_ID" -g "$SERVER_ID" "$RESTORE_FILE" "$upload"
	step "Stopping the server; Asterisk keeps running"
	compose stop server
	args=(run --rm --no-deps -T server neopbx-server restore /var/lib/neopbx/.restore-upload.tar --yes)
	if [ -n "$PASSPHRASE_FILE" ]; then
		args+=(--passphrase-file -)
		compose "${args[@]}" <"$PASSPHRASE_FILE" || rc=$?
	else
		compose "${args[@]}" </dev/null || rc=$?
	fi
	rm -f "$upload"
	step "Starting the server"
	compose up -d --no-deps server
	wait_healthy "$SERVER_CONTAINER"
	wait_link
	[ "$rc" = 0 ] || die "The restore failed; the server runs on its data from before."
	if [ -f "$root/neopbx/restored-settings.env" ]; then
		say "The backup's settings file is in $root/neopbx/restored-settings.env. Compare it with $DIR/.env."
	fi
	ok "Restored. Everyone signs in again, with the accounts of the backup."
}

# realnet_service_unit DOCKER prints neopbx-realnet.service: one run of
# the real-network smoke test in the server's container, as the server's
# user, with the docker command DOCKER.
realnet_service_unit() {
	cat <<EOF
# Written by neopbx-docker.sh $VERSION (realnet-timer on); realnet-timer off removes it.
# docs/real-network-test.md describes the test.
[Unit]
Description=NeoPBX real-network smoke test
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/real-network-test.md
After=docker.service
Requires=docker.service

[Service]
Type=oneshot
ExecStart=$1 exec -u neopbx $SERVER_CONTAINER neopbx-server realnet run
TimeoutStartSec=20min
EOF
}

# realnet_timer_unit prints neopbx-realnet.timer: every night at a moment
# between 03:40 and 04:00 local time.
realnet_timer_unit() {
	cat <<EOF
# Written by realnet-timer on; realnet-timer off removes it.
[Unit]
Description=Run the NeoPBX real-network smoke test every night
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/real-network-test.md

[Timer]
OnCalendar=*-*-* 03:40:00
RandomizedDelaySec=20min
Persistent=false
Unit=$REALNET_SERVICE

[Install]
WantedBy=timers.target
EOF
}

cmd_realnet_timer() {
	need_root
	need_docker
	[ -f "$DIR/compose.yml" ] || die "NeoPBX is not installed in $DIR."
	command -v systemctl >/dev/null 2>&1 || die "The timer needs systemd."
	local settings
	settings="$(data_root)/neopbx/realnet/settings.json"
	case "$REALNET_ACTION" in
	on)
		[ -f "$settings" ] || die "There is no $settings yet." "docs/real-network-test.md says how a setup job writes it."
		running "$SERVER_CONTAINER" || die "The server does not run. Start it first: neopbx-docker.sh start"
		docker exec -u neopbx "$SERVER_CONTAINER" neopbx-server realnet status >/dev/null ||
			die "The settings do not read; see the line above." \
				"Check them: docker exec -u neopbx $SERVER_CONTAINER neopbx-server realnet run --dry-run"
		mkdir -p "$UNIT_DIR"
		realnet_service_unit "$(command -v docker)" >"$UNIT_DIR/$REALNET_SERVICE"
		realnet_timer_unit >"$UNIT_DIR/$REALNET_TIMER"
		chmod 644 "$UNIT_DIR/$REALNET_SERVICE" "$UNIT_DIR/$REALNET_TIMER"
		systemctl daemon-reload
		systemctl enable --now "$REALNET_TIMER" >/dev/null
		ok "The real-network smoke test runs every night. Once by hand: systemctl start $REALNET_SERVICE"
		;;
	off)
		realnet_timer_off
		ok "The real-network smoke test no longer runs by itself. Its settings and results stay in $(dirname "$settings")."
		;;
	status)
		if systemctl is-enabled --quiet "$REALNET_TIMER" 2>/dev/null; then
			systemctl list-timers "$REALNET_TIMER" --no-pager || true
		else
			say "The nightly run is off (realnet-timer on switches it on)."
		fi
		if [ -f "$settings" ] && running "$SERVER_CONTAINER"; then
			docker exec -u neopbx "$SERVER_CONTAINER" neopbx-server realnet status || true
		fi
		;;
	esac
}

# realnet_timer_off removes the timer and its service, when they are there.
realnet_timer_off() {
	[ -f "$UNIT_DIR/$REALNET_TIMER" ] || [ -f "$UNIT_DIR/$REALNET_SERVICE" ] || return 0
	systemctl disable --now "$REALNET_TIMER" >/dev/null 2>&1 || true
	rm -f "$UNIT_DIR/$REALNET_TIMER" "$UNIT_DIR/$REALNET_SERVICE"
	systemctl daemon-reload || true
}

# ---- Browser updates without the Docker socket ----

# systemd_active: systemd runs PID 1 on this host and systemctl is available
systemd_active() {
	command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]
}

# ensure_updates_dir creates <data_root>/neopbx/updates owned by the
# server's account, refusing symlinks.
ensure_updates_dir() {
	local root dir
	root=$(data_root)
	[ -d "$root/neopbx" ] && [ ! -L "$root/neopbx" ] || die "$root/neopbx is not a directory."
	dir=$root/neopbx/updates
	if [ -L "$dir" ]; then
		die "$dir is a symbolic link, not a directory."
	fi
	if [ -e "$dir" ] && [ ! -d "$dir" ]; then
		die "$dir is not a directory."
	fi
	if [ ! -d "$dir" ]; then
		mkdir -m 0750 "$dir"
	fi
	if [ "$(id -u)" = 0 ]; then
		chown -h "$SERVER_ID:$SERVER_ID" "$dir"
		# Entered as root: a folder above may let no other account through
		(cd "$root/neopbx" && as_server chmod 0750 updates) || die "Could not set the rights of $dir."
	else
		chmod 0750 "$dir"
	fi
}

# json_str TEXT: prints TEXT as a valid JSON string literal.
json_str() {
	if command -v python3 >/dev/null 2>&1; then
		python3 -c 'import json, sys; print(json.dumps(sys.argv[1]))' "$1"
	elif command -v jq >/dev/null 2>&1; then
		jq -Rn --arg s "$1" '$s'
	else
		local s=$1
		s=${s//\\/\\\\}
		s=${s//\"/\\\"}
		s=${s//$'\n'/\\n}
		s=${s//$'\r'/\\r}
		s=${s//$'\t'/\\t}
		printf '"%s"\n' "$s"
	fi
}

# write_update_file NAME: writes stdin atomically to <data_root>/neopbx/updates/NAME
# as the server's account (mode 0644), refusing symlinks.
write_update_file() {
	local name=$1 root dir
	root=$(data_root)
	[ -d "$root/neopbx" ] && [ ! -L "$root/neopbx" ] || return 1
	dir=$root/neopbx/updates
	[ -d "$dir" ] && [ ! -L "$dir" ] || return 1
	[ ! -L "$dir/$name" ] || return 1
	# shellcheck disable=SC2016 # inner shell expands its arguments
	as_server sh -c '
		dir=$1 name=$2
		[ ! -L "$dir" ] && [ -d "$dir" ] && [ ! -L "$dir/$name" ] || exit 1
		tmp=$(mktemp "$dir/.$name.XXXXXX") || exit 1
		chmod 0644 "$tmp" || { rm -f "$tmp"; exit 1; }
		cat >"$tmp" || { rm -f "$tmp"; exit 1; }
		mv -f "$tmp" "$dir/$name" || { rm -f "$tmp"; exit 1; }
	' sh "$dir" "$name"
}

# remove_update_file NAME: removes <data_root>/neopbx/updates/NAME without
# following symlinks.
remove_update_file() {
	local name=$1 root dir
	root=$(data_root)
	[ -d "$root/neopbx" ] && [ ! -L "$root/neopbx" ] || return 0
	dir=$root/neopbx/updates
	[ -d "$dir" ] && [ ! -L "$dir" ] || return 0
	# shellcheck disable=SC2016 # inner shell expands its arguments
	as_server sh -c '[ ! -L "$1" ] && [ -d "$1" ] && [ ! -L "$1/$2" ] && rm -f "$1/$2" || true' sh "$dir" "$name"
}

# image_version IMAGE: version from the image's OCI label or version tag,
# empty when unknown.
image_version() {
	local img=$1 v=""
	[ -n "$img" ] || return 0
	v=$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.version"}}' "$img" 2>/dev/null || true)
	if [ -z "$v" ] || [ "$v" = "<no value>" ]; then
		v=$(docker image inspect -f '{{range .RepoTags}}{{.}}{{"\n"}}{{end}}' "$img" 2>/dev/null |
			sed -n 's/^[^:]*:\([0-9][0-9]*\.[0-9][0-9]*\.[0-9][0-9]*\(-[0-9A-Za-z.-]*\)\?\)$/\1/p' | head -n 1 || true)
	fi
	if [[ "$v" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] && [[ "$v" != *..* ]]; then
		printf '%s\n' "$v"
	fi
}

# running_server_version: the version of the running server container,
# from its image label, /api/health, or the installed script's VERSION.
running_server_version() {
	local img v=""
	img=$(docker inspect -f '{{.Image}}' "$SERVER_CONTAINER" 2>/dev/null || true)
	[ -n "$img" ] && v=$(image_version "$img")
	if [ -z "$v" ]; then
		local health
		health=$(api /api/health 2>/dev/null || true)
		v=$(sed -n 's/.*"version":"\([^"]*\)".*/\1/p' <<<"$health" | head -n 1)
		if ! [[ "$v" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || [[ "$v" == *..* ]]; then
			v=""
		fi
	fi
	if [ -z "$v" ]; then
		v=$(sed -n 's/^VERSION="\(.*\)"$/\1/p' "$DIR/neopbx-docker.sh" 2>/dev/null | head -n 1)
	fi
	printf '%s\n' "${v:-$VERSION}"
}

# rollback_previous_version: the version rollback would put back, from
# rollback.env and the image it names; empty when no rollback is ready.
rollback_previous_version() {
	local server file v=""
	server=$(rollback_get ROLLBACK_SERVER)
	file=$(rollback_get UPDATE_BACKUP)
	[ -n "$server" ] && [ -n "$file" ] || return 0
	[ -f "$(data_root)/neopbx/backups/$file" ] || return 0
	docker image inspect "$server" >/dev/null 2>&1 || return 0
	v=$(image_version "$server")
	if [ -z "$v" ]; then
		v=$(rollback_get ROLLBACK_VERSION)
		if ! [[ "$v" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || [[ "$v" == *..* ]]; then
			v=""
		fi
	fi
	printf '%s\n' "$v"
}

# note_docker_update NOTE: records a milestone for run-update-request
# when DOCKER_UPDATE_NOTES is set.
note_docker_update() {
	[ -n "${DOCKER_UPDATE_NOTES:-}" ] || return 0
	printf '%s\n' "$1" >>"$DOCKER_UPDATE_NOTES"
}

# docker_update_path_unit prints neopbx-docker-update.path: it starts the
# update service when the server writes a request into its updates folder.
docker_update_path_unit() {
	cat <<EOF
# Written by neopbx-docker.sh $VERSION; an update writes it again, uninstall removes it.
[Unit]
Description=Install a NeoPBX Docker release the console asked for
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/updates.md

[Path]
PathExists=$(data_root)/neopbx/updates/request.json
Unit=$DOCKER_UPDATE_SERVICE

[Install]
WantedBy=multi-user.target
EOF
}

# docker_update_service_unit prints neopbx-docker-update.service: runs on
# the host as root so the container never holds /var/run/docker.sock.
docker_update_service_unit() {
	cat <<EOF
# Written by neopbx-docker.sh $VERSION; an update writes it again, uninstall removes it.
[Unit]
Description=Install a NeoPBX Docker release the console asked for
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/updates.md
After=docker.service
Requires=docker.service

[Service]
Type=oneshot
ExecStart=$DIR/neopbx-docker.sh run-update-request --dir $DIR
TimeoutStartSec=20min
EOF
}

# write_docker_updater_status writes docker-updater.json with enabled=true
# and previous_version from rollback.env.
write_docker_updater_status() {
	local prev
	prev=$(rollback_previous_version)
	printf '{"enabled":true,"previous_version":%s}\n' "$(json_str "$prev")" |
		write_update_file docker-updater.json
}

# setup_docker_updater installs and enables the host systemd path unit and
# writes docker-updater.json. Skipped cleanly when systemd is not active.
setup_docker_updater() {
	if ! systemd_active; then
		remove_update_file docker-updater.json
		return 0
	fi
	ensure_updates_dir
	mkdir -p "$UNIT_DIR"
	local tmp
	tmp=$(mktemp "$UNIT_DIR/.neopbx-unit.XXXXXX")
	docker_update_path_unit >"$tmp"
	chmod 0644 "$tmp"
	mv -f "$tmp" "$UNIT_DIR/$DOCKER_UPDATE_PATH"
	tmp=$(mktemp "$UNIT_DIR/.neopbx-unit.XXXXXX")
	docker_update_service_unit >"$tmp"
	chmod 0644 "$tmp"
	mv -f "$tmp" "$UNIT_DIR/$DOCKER_UPDATE_SERVICE"
	if ! systemctl daemon-reload || ! systemctl enable --now "$DOCKER_UPDATE_PATH" >/dev/null; then
		warn "Could not enable $DOCKER_UPDATE_PATH; browser updates stay off."
		remove_update_file docker-updater.json
		return 0
	fi
	write_docker_updater_status
}

# refresh_docker_updater_status refreshes docker-updater.json when browser
# updates are active.
refresh_docker_updater_status() {
	local udir
	udir=$(data_root)/neopbx/updates
	if { systemd_active && [ -f "$UNIT_DIR/$DOCKER_UPDATE_PATH" ]; } || [ -f "$udir/docker-updater.json" ]; then
		ensure_updates_dir
		write_docker_updater_status
	fi
}

# remove_docker_updater disables and removes the update path unit, its
# service unit and docker-updater.json.
remove_docker_updater() {
	if [ -f "$UNIT_DIR/$DOCKER_UPDATE_PATH" ] || [ -f "$UNIT_DIR/$DOCKER_UPDATE_SERVICE" ]; then
		if command -v systemctl >/dev/null 2>&1; then
			systemctl disable --now "$DOCKER_UPDATE_PATH" >/dev/null 2>&1 || true
		fi
		rm -f "$UNIT_DIR/$DOCKER_UPDATE_PATH" "$UNIT_DIR/$DOCKER_UPDATE_SERVICE"
		if command -v systemctl >/dev/null 2>&1; then
			systemctl daemon-reload >/dev/null 2>&1 || true
		fi
	fi
	remove_update_file docker-updater.json
}

# write_progress ACTION VERSION STEP STARTED_AT: writes progress.json in
# the schema updater.Progress reads.
write_progress() {
	local action=$1 ver=$2 step_name=$3 started=$4 at
	at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
	printf '{"action":%s,"version":%s,"step":%s,"started_at":%s,"at":%s}\n' \
		"$(json_str "$action")" "$(json_str "$ver")" "$(json_str "$step_name")" \
		"$(json_str "$started")" "$(json_str "$at")" | write_update_file progress.json || true
}

# write_result FROM TO OUTCOME [REASON] [ERROR]: writes result.json in the
# schema updater.Result reads.
write_result() {
	local from=$1 to=$2 outcome=$3 reason=${4:-} err=${5:-} at json
	at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
	json="{\"from\":$(json_str "$from"),\"to\":$(json_str "$to"),\"outcome\":$(json_str "$outcome"),\"at\":$(json_str "$at")"
	[ -z "$err" ] || json+=",\"error\":$(json_str "$err")"
	[ -z "$reason" ] || json+=",\"reason\":$(json_str "$reason")"
	json+="}"
	printf '%s\n' "$json" | write_update_file result.json || true
}

# last_error_line LOG FALLBACK: extracts the last ERROR line (or last
# non-empty line) from LOG, stripped of ANSI escapes and control bytes.
last_error_line() {
	local log=$1 fallback=$2 line=""
	if [ -s "$log" ]; then
		line=$(sed 's/\x1b\[[0-9;]*m//g' "$log" | LC_ALL=C tr -d '\000-\010\013-\037\177' |
			grep -E '^ERROR:' | tail -n 1 || true)
		line=${line#ERROR: }
		if [ -z "$line" ]; then
			line=$(sed 's/\x1b\[[0-9;]*m//g' "$log" | LC_ALL=C tr -d '\000-\010\013-\037\177' |
				grep -v '^[[:space:]]*$' | tail -n 1 || true)
		fi
		line=${line:0:500}
	fi
	printf '%s\n' "${line:-$fallback}"
}

# read_update_request FILE: reads and parses a regular non-symlink
# request.json (<= 4096 bytes), printing action on line 1 and version on
# line 2. Never uses eval or source.
read_update_request() {
	local file=$1
	if command -v python3 >/dev/null 2>&1; then
		as_server python3 - "$file" <<'PY'
import json, os, stat, sys

path = sys.argv[1]
flags = os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK
try:
    fd = os.open(path, flags)
except OSError as exc:
    sys.stderr.write(f"cannot open request: {exc}\n")
    sys.exit(1)
f = None
try:
    st = os.fstat(fd)
    if not stat.S_ISREG(st.st_mode):
        sys.stderr.write("request is not a regular file\n")
        sys.exit(1)
    if st.st_size > 4096:
        sys.stderr.write("request is larger than 4096 bytes\n")
        sys.exit(1)
    f = os.fdopen(fd, "rb")
    raw = f.read(4097)
finally:
    if f is not None:
        f.close()
    else:
        os.close(fd)
if len(raw) > 4096:
    sys.stderr.write("request is larger than 4096 bytes\n")
    sys.exit(1)
try:
    obj = json.loads(raw.decode("utf-8"))
except Exception as exc:
    sys.stderr.write(f"invalid request JSON: {exc}\n")
    sys.exit(1)
if not isinstance(obj, dict):
    sys.stderr.write("request must be a JSON object\n")
    sys.exit(1)
action = obj.get("action", "")
version = obj.get("version", "")
if action is None:
    action = ""
if version is None:
    version = ""
if not isinstance(action, str) or not isinstance(version, str):
    sys.stderr.write("action and version must be strings\n")
    sys.exit(1)
if any(c in action or c in version for c in ("\n", "\r", "\x00")):
    sys.stderr.write("control character in request\n")
    sys.exit(1)
print(action)
print(version)
PY
		return
	fi
	if command -v jq >/dev/null 2>&1; then
		local size raw
		[ -f "$file" ] && [ ! -L "$file" ] || return 1
		size=$(as_server stat -c %s "$file" 2>/dev/null) || return 1
		[ "$size" -le 4096 ] || return 1
		raw=$(as_server head -c 4097 "$file") || return 1
		[ "${#raw}" -le 4096 ] || return 1
		jq -er '
			if type != "object" then error("not object") else . end
			| (.action // "") as $a
			| (.version // "") as $v
			| if ($a | type) != "string" or ($v | type) != "string" then error("bad field") else . end
			| if ($a | test("[\r\n]")) or ($v | test("[\r\n]")) then error("newline") else . end
			| "\($a)\n\($v)"
		' <<<"$raw"
		return
	fi
	die "python3 or jq is needed to read $file."
}

# run_manager ARGS...: invokes the installed Docker manager script.
run_manager() {
	"$DIR/neopbx-docker.sh" "$@"
}

# cmd_run_update_request executes a request written to
# <data_root>/neopbx/updates/request.json by the console.
cmd_run_update_request() {
	need_root
	need_docker
	[ -f "$DIR/compose.yml" ] || die "NeoPBX is not installed in $DIR."
	ensure_updates_dir
	local root udir req
	root=$(data_root)
	udir=$root/neopbx/updates
	req=$udir/request.json
	if [ ! -e "$req" ] && [ ! -L "$req" ]; then
		return 0
	fi
	if [ -L "$req" ] || [ ! -f "$req" ]; then
		[ -L "$req" ] && as_server rm -f "$req" 2>/dev/null || true
		die "The update request $req is not a regular file."
	fi
	local parsed action="" req_version="" parse_ok=true
	parsed=$(read_update_request "$req") || parse_ok=false
	# Delete request.json immediately before executing so a crash cannot loop
	as_server rm -f "$req" 2>/dev/null || true
	[ "$parse_ok" = true ] || die "The update request $req could not be read."
	{
		IFS= read -r action || true
		IFS= read -r req_version || true
	} <<<"$parsed"
	[ -n "$action" ] || action=install
	case "$action" in
	install | go_back) ;;
	*) die "Unknown update request action: $action" ;;
	esac
	if [ "$action" = install ]; then
		if ! [[ "$req_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || [[ "$req_version" == *..* ]]; then
			die "Invalid update request version: $req_version"
		fi
	elif [ -n "$req_version" ]; then
		if ! [[ "$req_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || [[ "$req_version" == *..* ]]; then
			req_version=""
		fi
	fi

	local started_at from_version req_work notes outlog
	started_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
	from_version=$(running_server_version)
	req_work=$(mktemp -d)
	chmod 0700 "$req_work"
	notes=$req_work/notes
	outlog=$req_work/out.log
	: >"$notes"
	: >"$outlog"

	if [ "$action" = go_back ]; then
		local target_version to_version rc=0 err_msg=""
		target_version=$(rollback_previous_version)
		[ -n "$target_version" ] || target_version=$req_version
		write_progress go_back "" go_back "$started_at"
		if (set -o pipefail; run_manager rollback --yes --dir "$DIR" 2>&1 | tee "$outlog"); then
			rc=0
		else
			rc=$?
		fi
		if [ "$rc" -eq 0 ]; then
			to_version=$(running_server_version)
			[ -n "$to_version" ] || to_version=$target_version
			write_docker_updater_status || true
			write_result "$from_version" "$to_version" went_back
		else
			err_msg=$(last_error_line "$outlog" "Rollback failed.")
			write_docker_updater_status || true
			write_result "$from_version" "$target_version" failed "" "$err_msg"
		fi
		remove_update_file progress.json
		rm -rf "$req_work"
		return "$rc"
	fi

	if [ -n "$from_version" ] && [[ "$from_version" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] &&
		! version_older "$from_version" "$req_version"; then
		write_result "$from_version" "$req_version" failed "" "$req_version is not newer than $from_version."
		rm -rf "$req_work"
		return 1
	fi

	local prev_server_id rc=0 err_msg="" reason=""
	prev_server_id=$(docker inspect -f '{{.Image}}' "$SERVER_CONTAINER" 2>/dev/null || true)
	write_progress install "$req_version" download "$started_at"
	if (set -o pipefail; DOCKER_UPDATE_PROGRESS_STARTED=$started_at \
		DOCKER_UPDATE_PROGRESS_VERSION=$req_version \
		DOCKER_UPDATE_NOTES=$notes \
		run_manager update --release "$req_version" --yes --dir "$DIR" 2>&1 | tee "$outlog"); then
		rc=0
	else
		rc=$?
	fi

	if grep -qx asterisk_waits "$notes" 2>/dev/null ||
		grep -q 'Asterisk has a new image\( or configuration\)\{0,1\}, but .* keeps running the old one' "$outlog" 2>/dev/null; then
		reason=asterisk_waits
	fi

	if [ "$rc" -eq 0 ]; then
		write_docker_updater_status || true
		write_result "$from_version" "$req_version" installed "$reason"
		remove_update_file progress.json
		rm -rf "$req_work"
		return 0
	fi

	err_msg=$(last_error_line "$outlog" "Update to $req_version failed.")
	local cur_server_id replaced=false rb_server rb_backup
	cur_server_id=$(docker inspect -f '{{.Image}}' "$SERVER_CONTAINER" 2>/dev/null || true)
	if grep -qx server_replaced "$notes" 2>/dev/null ||
		{ [ -n "$prev_server_id" ] && [ -n "$cur_server_id" ] && [ "$cur_server_id" != "$prev_server_id" ]; }; then
		replaced=true
	fi
	rb_server=$(rollback_get ROLLBACK_SERVER)
	rb_backup=$(rollback_get UPDATE_BACKUP)
	if [ "$replaced" = true ] && [ -n "$rb_server" ] && [ -n "$rb_backup" ] &&
		[ -f "$root/neopbx/backups/$rb_backup" ]; then
		warn "The new server did not become healthy; rolling back to the version before."
		write_progress install "$req_version" go_back "$started_at"
		local rb_rc=0 rb_log=$req_work/rollback.log
		: >"$rb_log"
		if (set -o pipefail; run_manager rollback --yes --dir "$DIR" 2>&1 | tee "$rb_log"); then
			rb_rc=0
		else
			rb_rc=$?
		fi
		write_docker_updater_status || true
		if [ "$rb_rc" -eq 0 ]; then
			write_result "$from_version" "$req_version" rolled_back "" "$err_msg"
		else
			local rb_err
			rb_err=$(last_error_line "$rb_log" "Automatic rollback failed.")
			write_result "$from_version" "$req_version" failed "" "$err_msg; $rb_err"
		fi
		remove_update_file progress.json
		rm -rf "$req_work"
		return 1
	fi

	write_docker_updater_status || true
	write_result "$from_version" "$req_version" failed "$reason" "$err_msg"
	remove_update_file progress.json
	rm -rf "$req_work"
	return 1
}

main() {
	ARGS=("$@")
	parse_args "$@"
	case "$COMMAND" in
	install) cmd_install ;;
	update) cmd_update ;;
	rollback) cmd_rollback ;;
	status) cmd_status ;;
	logs) cmd_logs ;;
	stop) cmd_stop ;;
	start) cmd_start ;;
	uninstall) cmd_uninstall ;;
	owner-password) cmd_owner_password ;;
	backup) cmd_backup ;;
	restore) cmd_restore ;;
	realnet-timer) cmd_realnet_timer ;;
	run-update-request) cmd_run_update_request ;;
	version) say "$VERSION" ;;
	help) usage ;;
	esac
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
	[ -z "${IMAGES_STAGE:-}" ] || rm -rf "$IMAGES_STAGE"
	[ -z "${TOLD:-}" ] || [ ! -s "/dev/fd/$TOLD" ] || return 0
	printf '%sERROR:%s %s stopped at line %s: %s failed (status %s).\n' "$RED" "$NC" \
		"$(basename "${BASH_SOURCE[1]:-$0}")" "$1" "$2" "$3" >&2
	printf '  This is a fault in the installer, not in your system. Report these lines at github.com/neo-stk/neopbx/issues\n' >&2
}

# Sourced by the tests: functions only
if [ "${BASH_SOURCE[0]}" = "$0" ]; then
	trap_faults
	main "$@"
fi
