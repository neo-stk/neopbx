#!/bin/bash
#
# NeoPBX native manager: installs, updates, starts, stops and removes NeoPBX
# on Debian and Ubuntu without Docker. Two systemd units, the server and
# Asterisk, run the server binary and NeoPBX's own Asterisk build from its
# tarball; Asterisk keeps running when the server stops. docs/install.md
# describes it.
#
#   sudo bash neopbx.sh install --from DIR
#   sudo bash neopbx.sh help
#
# The first install normally runs through install.sh --native, which checks
# the system first.

if [ -z "${BASH_VERSION:-}" ]; then
	echo "Run this script with bash: sudo bash $0" >&2
	exit 1
fi

set -Eeuo pipefail

VERSION="1.4.1-dev.68"
SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
SCRIPT_PATH="$SCRIPT_DIR/$(basename "${BASH_SOURCE[0]}")"

# ---- The pinned build ----
# The build of main this script downloads without --from: the server binary
# and the Asterisk tarball, each by the SHA-256 of its blob in the public
# registry packages. .github/workflows/native-pins.yml writes these lines on
# main after a build is published; repotool native-pins checks them.
PIN_VERSION="1.4.1-dev.68"
PIN_COMMIT="9f80bf592bf71660d2a38494a2c328860b79b6b5"
PIN_SERVER_AMD64="sha256:6439a645d274151d9fbc2888e2843441b852228b16f785bcc8e11dd8a877fdb5"
PIN_SERVER_ARM64="sha256:222c34c4631078aa8de130c2f4625a1b5d01e6b3ba04295e96e137b89dd51aba"
PIN_ASTERISK_REF="24.0.0-97e897fb324e"
PIN_ASTERISK_AMD64="sha256:df8546c4bb5e67be56aed855598a6d90bfddf17f599514dff949ea7a4fd3e0ab"
PIN_ASTERISK_ARM64="sha256:a2376e24c4fb93b989fe80848e51470a6dc9266b63260d3dc284105b83b87267"
# ---- End of the pinned build ----

REGISTRY=ghcr.io
SERVER_REPO=neo-stk/neopbx
# Where --download reads the sound pack lock of the pinned commit
SOURCE_RAW=https://raw.githubusercontent.com/neo-stk/neopbx
ASTERISK_REPO=neo-stk/neopbx-asterisk

# Where everything lives. The folders the server and Asterisk share are the
# ones docs/pbx-link.md names; they are fixed in the native install.
ROOT=/                       # tests point this at a scratch folder
OPT=/opt/neopbx
ETC=/etc/neopbx
DATA=/var/lib/neopbx
# Prompts, uploaded recordings and music on hold: the server writes,
# Asterisk reads. It lies outside DATA, which only the server may enter.
MEDIA=/var/lib/neopbx-media
# The sound pack archives the server installs into MEDIA at its start,
# where the Docker image keeps them too
SOUNDS=/usr/share/neopbx/sounds
AST_ETC=/etc/asterisk
AST_LIB=/var/lib/asterisk
AST_SPOOL=/var/spool/asterisk
AST_LOG=/var/log/asterisk
AST_CACHE=/var/cache/asterisk
AST_RUN=/run/asterisk
UNIT_DIR=/etc/systemd/system
LOGROTATE=/etc/logrotate.d/neopbx-asterisk
# The rotation of Asterisk's log files every quarter of an hour, when
# NEOPBX_ASTERISK_LOG_FILES turned them on; the system's daily logrotate
# run would let a SIP flood write gigabytes first
LOGROTATE_SERVICE=neopbx-asterisk-logrotate.service
LOGROTATE_TIMER=neopbx-asterisk-logrotate.timer
LOGROTATE_STATE=/var/lib/logrotate/neopbx-asterisk.status
CLI=/usr/local/bin/neopbx

SERVER_UNIT=neopbx-server.service
ASTERISK_UNIT=neopbx-asterisk.service
# The SIP keeper (#2016): holds the web caller's calls while the server
# restarts; its socket's folder is kept across its own restarts
KEEPER_UNIT=neopbx-sip-keeper.service
KEEPER_RUN=/run/neopbx-sip-keeper
# The second slot (#2319): an update starts the new keeper there while the
# one before still holds calls, and drains the one before
KEEPER_UNIT_B=neopbx-sip-keeper-b.service
KEEPER_SOCK=$KEEPER_RUN/sock
KEEPER_SOCK_B=$KEEPER_RUN/sock-b
# How long an update waits for a keeper to hold no call when both slots
# hold calls, and for the new keeper to answer
KEEPER_WAIT=${KEEPER_WAIT:-60}
KEEPER_ANSWER=${KEEPER_ANSWER:-15}
# Set when an update or rollback put another server binary in place
SERVER_CHANGED=false
# How long a rollback waits for calls that started meanwhile to end
CALLS_WAIT=120
# What renew_keeper says the keeper runs: after a rollback it is not the new one
KEEPER_BINARY="the new binary"
# The firewall helper, only with --sip-firewall (decision P154b)
FIREWALL_UNIT=neopbx-sip-firewall.service
FIREWALL_SOCKET=/run/neopbx-sip-firewall/sock
# The real-network smoke test (docs/real-network-test.md), off until
# realnet-timer on
REALNET_SERVICE=neopbx-realnet.service
REALNET_TIMER=neopbx-realnet.timer
# An update the console asks for (docs/updates.md): the server writes
# DATA/updates/request.json, the path unit starts the root service, which
# installs the signed release and restarts the server
UPDATE_PATH=neopbx-update.path
UPDATE_SERVICE=neopbx-update.service
SERVER_USER=neopbx
ASTERISK_USER=asterisk
# The ids the images use, taken when they are free, so a Docker install's
# data folders fit a native install and back
ASTERISK_ID=5060
SERVER_ID=5061
FIRST_PASSWORD_FILE=first-owner-password

COMMAND=""
TARGET=""
ASSUME_YES=false
FORCE=false
PURGE=false
FROM=""
DOWNLOAD=false
SETUP=true
OWNER=owner
FOLLOW=false
TAIL=200
HEALTH_TIMEOUT=240
WITH_DATABASE=false
UNDO=false
# SIP_FIREWALL: true or false from --sip-firewall and --no-sip-firewall;
# empty keeps what the installed unit grants (sip_firewall_wanted).
SIP_FIREWALL=
WORK=""
REALNET_ACTION=""
NEW_SOUNDS=""
SOUNDS_CHANGED=false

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
	exit 1
}

usage() {
	cat <<EOF
NeoPBX native manager $VERSION

Usage: neopbx.sh COMMAND [options]

Commands:
  install                 Install the server and Asterisk with two systemd units, start
                          them, make the owner account
  update                  Install a new server binary (the old one is kept, and comes back
                          when the new one does not start), and a new Asterisk when its
                          tarball changed and no call is up
  rollback                Go back to the server binary before the last update
  status                  Both units, health, calls, where the console is
  logs [server|asterisk]  The journal of both units, or of one (--follow, --tail N)
  stop [server|asterisk]  Stop both, or one; Asterisk keeps running when only the server stops
  start [server|asterisk] Start both, or one
  uninstall               Remove NeoPBX; the data and the settings stay unless --purge
  owner-password          Print the first owner password the install made
  realnet-timer on|off|status
                          Run the real-network smoke test every night, stop that, or show
                          the timer and the last result (docs/real-network-test.md)
  version                 Print this script's version

Where the build comes from (install and update):
  --from DIR              The server binary (neopbx-server-*-linux-ARCH) and the Asterisk
                          tarball (neopbx-asterisk-*-linux-ARCH.tar.gz) in DIR, each with
                          its .sha256 file
  --download              The build of main this script pins, from $REGISTRY, checked
                          against the SHA-256 the script names

Options:
  --no-setup              Leave the owner account to the console's first-run page
  --owner NAME            User name of the owner account the install makes (default owner)
  --force                 update, rollback: replace Asterisk even while calls are up; stop: without asking
  --with-database         rollback: also put back the database from before the update
  --undo                  rollback: take back the database a rollback that was cut off had set aside
  --sip-firewall          install, update: drop blocked addresses' SIP packets in the
                          firewall (nftables) through a helper of its own, the only part
                          with CAP_NET_ADMIN; kept by updates
  --no-sip-firewall       install, update: stop and remove that helper and its table
  --purge                 uninstall: also delete the data, the settings and the system users
  --yes, -y               Answer yes to every question
  --follow, -f            logs: keep following
  --tail N                logs: lines to show (default 200)
  --timeout SECONDS       How long to wait for the server and Asterisk to be up (default 240)
EOF
}

parse_args() {
	while [ $# -gt 0 ]; do
		case "$1" in
		install | update | rollback | status | logs | stop | start | uninstall | owner-password | realnet-timer | version | help)
			[ -z "$COMMAND" ] || die "Name one command, not \"$COMMAND\" and \"$1\"."
			COMMAND=$1
			if [ "$1" = realnet-timer ] && [ $# -gt 1 ]; then
				REALNET_ACTION=$2
				shift
			fi
			;;
		server | asterisk)
			TARGET=$1
			;;
		--from) FROM=${2:?--from needs a folder}; shift ;;
		--download) DOWNLOAD=true ;;
		--no-setup) SETUP=false ;;
		--owner) OWNER=${2:?--owner needs a name}; shift ;;
		--force) FORCE=true ;;
		--with-database) WITH_DATABASE=true ;;
		--undo) UNDO=true ;;
		--sip-firewall) SIP_FIREWALL=true ;;
		--no-sip-firewall) SIP_FIREWALL=false ;;
		--purge) PURGE=true ;;
		--yes | -y) ASSUME_YES=true ;;
		--follow | -f) FOLLOW=true ;;
		--tail) TAIL=${2:?--tail needs a number}; shift ;;
		--timeout) HEALTH_TIMEOUT=${2:?--timeout needs seconds}; shift ;;
		--help | -h) COMMAND=help ;;
		*) die "Unknown argument: $1" "neopbx.sh help lists the commands and options." ;;
		esac
		shift
	done
	[ -n "$COMMAND" ] || COMMAND=help
	if [ -n "$FROM" ] && [ "$DOWNLOAD" = true ]; then
		die "Use --from or --download, not both."
	fi
	if [ -n "$FROM" ] || [ "$DOWNLOAD" = true ]; then
		case "$COMMAND" in
		install | update) ;;
		*) die "--from and --download go with install and update only." ;;
		esac
	fi
	if [ -n "$TARGET" ]; then
		case "$COMMAND" in
		logs | stop | start) ;;
		*) die "\"$TARGET\" goes with logs, stop and start only." ;;
		esac
	fi
	case "$TAIL" in '' | *[!0-9]*) die "--tail takes a number." ;; esac
	case "$HEALTH_TIMEOUT" in '' | *[!0-9]*) die "--timeout takes seconds." ;; esac
	if [ "$COMMAND" = realnet-timer ]; then
		case "$REALNET_ACTION" in
		on | off | status) ;;
		*) die "realnet-timer takes on, off or status." ;;
		esac
	fi
	if [ -n "$FROM" ]; then
		case "$FROM" in /*) ;; *) FROM=$PWD/$FROM ;; esac
		FROM=${FROM%/}
	fi
	# The server's rule for user names; the name also goes into JSON as it is
	[[ "$OWNER" =~ ^[a-z0-9][a-z0-9._@-]{0,63}$ ]] ||
		die "--owner takes 1 to 64 lower-case letters, digits, dots, dashes, underscores and @, starting with a letter or digit."
}

# at PATH: PATH under ROOT (the tests use a scratch folder as /)
at() {
	printf '%s\n' "${ROOT%/}$1"
}

need_root() {
	[ "$(id -u)" = 0 ] || die "Run this as root: sudo bash $0 $COMMAND"
}

need_systemd() {
	[ -d /run/systemd/system ] || die "This system does not run systemd, which the native install needs." \
		"Use the Docker install instead: install.sh without --native"
	command -v systemctl >/dev/null 2>&1 || die "systemctl is missing."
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

# arch: the build's name for this machine's architecture
arch() {
	local m
	m=$(uname -m)
	case "$m" in
	x86_64 | amd64) echo amd64 ;;
	aarch64 | arm64) echo arm64 ;;
	*) die "NeoPBX is built for amd64 and arm64, not for $m." ;;
	esac
}

# clear_work: the folder workdir made goes
WORK_MADE=false
clear_work() { [ "$WORK_MADE" != true ] || rm -rf "$WORK"; }

# workdir: WORK becomes a folder for downloads and unpacking, removed at
# the end. Call it as a command, never in $(...): the folder and its trap
# must belong to this shell, not to a subshell that ends at once.
workdir() {
	if [ -z "$WORK" ]; then
		WORK=$(mktemp -d "${TMPDIR:-/var/tmp}/neopbx.XXXXXX")
		WORK_MADE=true
		trap clear_work EXIT
	fi
}

# sha256 FILE: the file's SHA-256 in hex
sha256() {
	sha256sum "$1" | cut -d' ' -f1
}

# ---- The settings file ----

ENV_FILE=$ETC/neopbx.env

# env_template prints the settings file a new install starts with. Every
# key here is added to an existing file that lacks it; the server adds the
# rest of its settings as commented-out lines.
env_template() {
	cat <<'EOF'
# NeoPBX: settings of the server.
#
# neopbx.sh wrote this file and never overwrites it; an update adds the
# settings it lacks at the end. After a change: systemctl restart
# neopbx-server. A value saved in the console wins over the variable here.
# docs/install.md lists the ones that matter for an install; neopbx-server
# env template prints every setting.

# The console, the API and the web caller: HTTPS on NEOPBX_HTTPS_PORT on
# this address, and plain HTTP on NEOPBX_PORT, for a reverse proxy or the
# machine itself (docs/install.md).
NEOPBX_HOST=0.0.0.0
NEOPBX_PORT=3376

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

# The first-run setup asks for the code in this file, so nobody else on the
# network can make the owner while the server waits for it. The installer
# writes it and removes it once the owner exists.
NEOPBX_SETUP_CODE_FILE=/etc/neopbx/setup-code

# HTTPS for desk phones only, with the server's certificate. It asks the
# phones for their device certificates, which the console's port must not
# do. Plain HTTP for phones stays off (0).
NEOPBX_PROVISIONING_PORT=3377
# NEOPBX_PROVISIONING_HTTP_PORT=0

# The server's data: database, secret, ARI password. The native install
# keeps it here; mount another disk at this folder to move it.
NEOPBX_DATA_DIR=/var/lib/neopbx

# Prompts, uploaded recordings and music on hold, which Asterisk reads, and
# the sound packs the server installs there at its start.
NEOPBX_MEDIA_DIR=/var/lib/neopbx-media
NEOPBX_SOUND_PACKS_DIR=/usr/share/neopbx/sounds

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

# Meetings with video in the browser (docs/meetings.md): on runs LiveKit,
# which an update fetches and checks. Open its UDP media range and its TCP
# port in the firewall. Dial-in by phone runs LiveKit SIP and Valkey too.
# Recordings need the Docker install for now.
# NEOPBX_MEETINGS=off
# NEOPBX_MEETINGS_DIAL_IN=off
# NEOPBX_MEETINGS_RTC_PORT_START=50000
# NEOPBX_MEETINGS_RTC_PORT_END=50999
# NEOPBX_MEETINGS_RTC_TCP_PORT=7881
# NEOPBX_MEETINGS_NODE_IP=
EOF
}

# env_keys prints the keys of the template, set or commented out
env_keys() {
	env_template | sed -n 's/^#\{0,1\} \{0,1\}\([A-Z][A-Z0-9_]*\)=.*/\1/p'
}

# env_has FILE KEY: the file names the key, set (also with export) or
# commented out
env_has() {
	grep -Eq "^[[:space:]]*#?[[:space:]]*(export[[:space:]]+)?$2=" "$1"
}

# env_get KEY [DEFAULT]: the key's value in the settings file (the last
# line that sets it), without quotes, or the default
env_get() {
	local file value=""
	file=$(at "$ENV_FILE")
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

# own_env: root may change the file, the server may read it
own_env() {
	local file
	file=$(at "$ENV_FILE")
	chown "root:$SERVER_USER" "$file" 2>/dev/null || true
	chmod 0640 "$file"
}

# write_env: a new settings file, or the keys an existing one lacks
write_env() {
	local file
	file=$(at "$ENV_FILE")
	mkdir -p "$(dirname "$file")"
	chmod 0755 "$(dirname "$file")"
	if [ ! -f "$file" ]; then
		env_template >"$file"
		own_env
		ok "Wrote $ENV_FILE"
		return
	fi
	local key line missing=()
	while read -r key; do
		env_has "$file" "$key" || missing+=("$key")
	done < <(env_keys)
	if [ ${#missing[@]} -gt 0 ]; then
		{
			printf '\n# Added by neopbx.sh %s on %s\n' "$VERSION" "$(date -u +%Y-%m-%d)"
			for key in "${missing[@]}"; do
				line=$(env_template | grep -E "^#? ?$key=" | head -n 1)
				# HTTPS would change how an existing install runs and which
				# ports it takes: those keys come commented out
				case $key in
				NEOPBX_HTTPS | NEOPBX_HTTPS_PORT | NEOPBX_HTTP_PORT | NEOPBX_PLAIN_HOST) line="# ${line#\# }" ;;
				esac
				printf '%s\n' "$line"
			done
		} >>"$file"
		ok "Kept $ENV_FILE and added ${missing[*]}"
	else
		ok "Kept $ENV_FILE"
	fi
	move_old_rtp_range "$file"
	own_env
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
				"Pick a port from 1024 up in $ENV_FILE (5060 and 5061 are the usual ones), then run it again."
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
			"Set NEOPBX_RTP_PORT_START to 10082 or higher in $(at "$ENV_FILE") and run the install again."
	fi
	warn "The audio ports $start-$end hold port 10080, which browsers never send to: a browser call that gets it has no sound. Start the range above it in the console (Settings, Network) or in $(at "$ENV_FILE")."
}

# server_env_missing BIN: the settings of the server binary BIN the file
# lacks, as commented-out lines. The server would add them at its start,
# but its unit keeps /etc read-only.
server_env_missing() {
	local file out
	file=$(at "$ENV_FILE")
	out=$(env -u NEOPBX_ENV_FILE "$1" env add-missing "$file" 2>&1) ||
		warn "The server's settings were not added to $ENV_FILE: $out"
	own_env
}

# check_paths refuses a settings file that moves the folders the units and
# the Asterisk build expect
check_paths() {
	local key want got bad=()
	for key in NEOPBX_DATA_DIR:$DATA NEOPBX_ASTERISK_CONFIG_DIR:$AST_ETC \
		NEOPBX_ASTERISK_SPOOL_DIR:$AST_SPOOL NEOPBX_ASTERISK_CONTROL:$AST_RUN/asterisk.ctl \
		NEOPBX_MEDIA_DIR:$MEDIA NEOPBX_SOUND_PACKS_DIR:$SOUNDS \
		NEOPBX_MEETINGS_CONFIG_DIR:$DATA/meetings; do
		want=${key#*:}
		key=${key%%:*}
		got=$(env_get "$key" "$want")
		got=${got%/}
		case $got in DATA_DIR/*) got=$DATA/${got#DATA_DIR/} ;; esac
		[ "$got" = "$want" ] || bad+=("$key=$got (the native install uses $want)")
	done
	[ ${#bad[@]} -eq 0 ] || die "$ENV_FILE moves folders the native install keeps at fixed places: ${bad[*]}." \
		"Remove those lines. To keep the data on another disk, mount it at the folder."
}

# sqlite_db: the SQLite file the server uses, or nothing for PostgreSQL
sqlite_db() {
	local url
	url=$(env_get NEOPBX_DATABASE_URL)
	case "$url" in
	'') printf '%s\n' "$DATA/neopbx.db" ;;
	postgres://* | postgresql://*) ;;
	sqlite://*) printf '%s\n' "${url#sqlite://}" ;;
	sqlite:*) printf '%s\n' "${url#sqlite:}" ;;
	*) printf '%s\n' "$url" ;;
	esac
}

# ---- Users and folders ----

# id_free KIND ID: no user (passwd) or group (group) has the id
id_free() {
	! getent "$1" "$2" >/dev/null 2>&1
}

# add_user NAME HOME COMMENT [--uid ID]: a system user in its own group.
# useradd warns about an id above the system range, which is meant here.
add_user() {
	local name=$1 home=$2 comment=$3 out
	shift 3
	out=$(useradd --system "$@" --gid "$name" --home-dir "$home" --no-create-home \
		--shell /usr/sbin/nologin --comment "$comment" "$name" 2>&1) || die "Could not make the user $name: $out"
}

# The accounts the install made, one per line ("group asterisk", "user
# asterisk", "member neopbx asterisk"), so a purge removes only those and
# leaves an asterisk user or group that was there before (#219). It lives
# with the settings, which an uninstall without --purge keeps.
ACCOUNTS_FILE=$ETC/accounts-made

# made WHAT...: notes an account the install made
made() {
	local file
	file=$(at "$ACCOUNTS_FILE")
	install -d -m 0755 "$(dirname "$file")"
	grep -qxF "$*" "$file" 2>/dev/null || printf '%s\n' "$*" >>"$file"
}

make_users() {
	if ! getent group "$ASTERISK_USER" >/dev/null; then
		if id_free group "$ASTERISK_ID"; then
			groupadd --system --gid "$ASTERISK_ID" "$ASTERISK_USER"
		else
			groupadd --system "$ASTERISK_USER"
		fi
		made group "$ASTERISK_USER"
	fi
	if ! id -u "$ASTERISK_USER" >/dev/null 2>&1; then
		local uid=()
		id_free passwd "$ASTERISK_ID" && uid=(--uid "$ASTERISK_ID")
		add_user "$ASTERISK_USER" "$AST_LIB" "Asterisk for NeoPBX" "${uid[@]}"
		made user "$ASTERISK_USER"
	fi
	if ! getent group "$SERVER_USER" >/dev/null; then
		if id_free group "$SERVER_ID"; then
			groupadd --system --gid "$SERVER_ID" "$SERVER_USER"
		else
			groupadd --system "$SERVER_USER"
		fi
		made group "$SERVER_USER"
	fi
	if ! id -u "$SERVER_USER" >/dev/null 2>&1; then
		local uid=()
		id_free passwd "$SERVER_ID" && uid=(--uid "$SERVER_ID")
		add_user "$SERVER_USER" "$DATA" "NeoPBX server" "${uid[@]}"
		made user "$SERVER_USER"
	fi
	# The server reads Asterisk's folders and reaches its control socket
	# through Asterisk's group (docs/pbx-link.md)
	if ! grep -qxF "$ASTERISK_USER" <<<"$(id -nG "$SERVER_USER" | tr ' ' '\n')"; then
		usermod -a -G "$ASTERISK_USER" "$SERVER_USER"
		made member "$SERVER_USER" "$ASTERISK_USER"
	fi
	ok "Users: $SERVER_USER ($(id -u "$SERVER_USER"), also in group $ASTERISK_USER), $ASTERISK_USER ($(id -u "$ASTERISK_USER"))"
}

# folder PATH OWNER:GROUP MODE: the folder exists with that owner and mode;
# a folder whose top had another owner (a restored backup) gets the owner
# for everything below it too. A service may put a link in a folder of its
# own, so its account sets the mode: that reaches nothing but its own.
folder() {
	local path user=${2%%:*} group
	path=$(at "$1")
	mkdir -p "$path" || die "Could not make $path."
	if [ "$(stat -c '%U:%G' "$path")" != "$2" ]; then
		chown -hR "$2" "$path"
	fi
	group=$(getent group "${2#*:}" | cut -d: -f3)
	(cd "$(dirname "$path")" && setpriv --reuid="$(id -u "$user")" --regid="$(id -g "$user")" --groups "$group" \
		chmod "$3" "$(basename "$path")") || die "Could not set the rights of $path." "Is it a link? It has to be a folder."
}

# make_folders gives every folder the owner and mode docs/install.md names
make_folders() {
	folder "$DATA" "$SERVER_USER:$SERVER_USER" 0700
	folder "$MEDIA" "$SERVER_USER:$ASTERISK_USER" 2750
	folder "$SOUNDS" root:root 0755
	folder "$AST_ETC" "$SERVER_USER:$ASTERISK_USER" 2750
	folder "$AST_LIB" "$ASTERISK_USER:$ASTERISK_USER" 0750
	folder "$AST_SPOOL" "$ASTERISK_USER:$ASTERISK_USER" 0750
	# Received faxes: Asterisk writes, the server reads and removes them
	folder "$AST_SPOOL/fax" "$ASTERISK_USER:$ASTERISK_USER" 2770
	# Asterisk records voicemail and calls into spool/recording and does not make it
	folder "$AST_SPOOL/recording" "$ASTERISK_USER:$ASTERISK_USER" 0750
	folder "$AST_LOG" "$ASTERISK_USER:$ASTERISK_USER" 0750
	folder "$AST_CACHE" "$ASTERISK_USER:$ASTERISK_USER" 0750
	ok "Folders: $DATA, $MEDIA, $SOUNDS, $AST_ETC, $AST_LIB, $AST_SPOOL, $AST_LOG, $AST_CACHE"
}

# ---- Where the build comes from ----

# pick DIR PATTERN WHAT: the one file in DIR that matches PATTERN
pick() {
	local dir=$1 pattern=$2 what=$3 found=() f
	for f in "$dir"/$pattern; do
		[ -f "$f" ] && found+=("$f")
	done
	[ ${#found[@]} -gt 0 ] || die "$dir has no $what ($pattern)."
	[ ${#found[@]} -eq 1 ] || die "$dir has more than one $what: ${found[*]##*/}." "Keep one of them there."
	printf '%s\n' "${found[0]}"
}

# check_sum FILE [SHOWN]: FILE matches the SHA-256 in FILE.sha256; errors
# name it SHOWN (default FILE)
check_sum() {
	local file=$1 shown=${2:-$1} want got
	[ -f "$file.sha256" ] || die "$(basename "$file").sha256 is missing next to $shown." \
		"Write it with: sha256sum $(basename "$file") > $(basename "$file").sha256"
	want=$(awk '{print $1; exit}' "$file.sha256")
	got=$(sha256 "$file")
	[ "$want" = "$got" ] || die "$shown does not match its .sha256 file (it has $got)." \
		"Copy it again; it may be cut short."
}

# registry_get REPO DIGEST OUT: one blob of the public package REPO, by
# digest, checked against it. No login: the packages are public.
registry_get() {
	local repo=$1 digest=$2 out=$3 token try
	token=$(curl -fsS --retry 3 --max-time 30 "https://$REGISTRY/token?scope=repository:$repo:pull" |
		sed -n 's/.*"token":"\([^"]*\)".*/\1/p') || true
	[ -n "$token" ] || die "$REGISTRY does not give a download token for $repo." \
		"Check the machine's connection to $REGISTRY, or install from files with --from DIR."
	# curl --retry does not repeat a connection the registry resets during
	# the download, so three tries around it
	for try in 1 2 3; do
		curl -fL --retry 3 --max-time 900 -sS -H "Authorization: Bearer $token" -o "$out" \
			"https://$REGISTRY/v2/$repo/blobs/$digest" && break
		[ "$try" -lt 3 ] || die "Could not download $repo@$digest from $REGISTRY."
		sleep $((try * 5))
	done
	[ "sha256:$(sha256 "$out")" = "$digest" ] ||
		die "The file from $REGISTRY does not have the SHA-256 this script names ($digest). Nothing was installed."
}

# pin_of NAME: the pinned digest NAME for this machine (SERVER, ASTERISK)
pin_of() {
	case "$1-$(arch)" in
	SERVER-amd64) printf '%s\n' "$PIN_SERVER_AMD64" ;;
	SERVER-arm64) printf '%s\n' "$PIN_SERVER_ARM64" ;;
	ASTERISK-amd64) printf '%s\n' "$PIN_ASTERISK_AMD64" ;;
	ASTERISK-arm64) printf '%s\n' "$PIN_ASTERISK_ARM64" ;;
	esac
}

# get_build: the server binary and the Asterisk tarball for this machine
# into NEW_SERVER and NEW_TARBALL, checked
get_build() {
	local a dir
	a=$(arch)
	if [ -n "$FROM" ]; then
		[ -d "$FROM" ] || die "$FROM is not a folder."
		NEW_SERVER=$(pick "$FROM" "neopbx-server-*-linux-$a" "server binary for $a")
		NEW_TARBALL=$(pick "$FROM" "neopbx-asterisk-*-linux-$a.tar.gz" "Asterisk tarball for $a")
		# Copies in the work folder are checked and used: FROM may be
		# read-only, its files stay as they are, and nothing there can
		# change between the check and the install
		workdir
		dir=$WORK
		local f
		for f in "$NEW_SERVER" "$NEW_SERVER.sha256" "$NEW_TARBALL" "$NEW_TARBALL.sha256"; do
			rm -f "$dir/$(basename "$f")"
			[ ! -f "$f" ] || cp "$f" "$dir/" || die "Could not copy $f to $dir."
		done
		NEW_SERVER=$dir/$(basename "$NEW_SERVER")
		NEW_TARBALL=$dir/$(basename "$NEW_TARBALL")
		check_sum "$NEW_SERVER" "$FROM/$(basename "$NEW_SERVER")"
		check_sum "$NEW_TARBALL" "$FROM/$(basename "$NEW_TARBALL")"
		ok "Build from $FROM: $(basename "$NEW_SERVER"), $(basename "$NEW_TARBALL")"
	elif [ "$DOWNLOAD" = true ]; then
		if [ -z "$PIN_VERSION" ] || [ -z "$(pin_of SERVER)" ] || [ -z "$(pin_of ASTERISK)" ]; then
			die "This copy of neopbx.sh pins no build to download yet." \
				"Install from files with --from DIR, or take neopbx.sh from a newer checkout of main."
		fi
		workdir
		dir=$WORK
		NEW_SERVER=$dir/neopbx-server-$PIN_VERSION-linux-$a
		NEW_TARBALL=$dir/neopbx-asterisk-$PIN_ASTERISK_REF-linux-$a.tar.gz
		step "Downloading NeoPBX $PIN_VERSION (commit ${PIN_COMMIT:0:12}) and Asterisk $PIN_ASTERISK_REF for $a from $REGISTRY"
		registry_get "$SERVER_REPO" "$(pin_of SERVER)" "$NEW_SERVER"
		registry_get "$ASTERISK_REPO" "$(pin_of ASTERISK)" "$NEW_TARBALL"
		ok "Downloaded and checked against the SHA-256 this script names"
	else
		die "Name where the build comes from: --from DIR or --download."
	fi
	chmod 0755 "$NEW_SERVER"
	# A binary of another architecture, or no server at all, does not say
	# its version
	NEW_SERVER_VERSION=$(binary_version "$NEW_SERVER") ||
		die "$NEW_SERVER is not a NeoPBX server binary for this machine: $NEW_SERVER_VERSION"
	check_tarball "$NEW_TARBALL"
	NEW_ASTERISK_REF=$(tarball_ref "$NEW_TARBALL")
	get_sounds
}

# ---- The sound packs ----

# lock_packs LOCK: the packs a lock file (neopbx-server/prompts/packs.json,
# as soundpack pin writes it) names, one "name version digest size" line
# each. It fails, naming the pack, when a value does not read.
lock_packs() {
	local lines name version digest size
	lines=$(awk '
		function value(line) {
			sub(/^[^:]*:[[:space:]]*/, "", line)
			sub(/,[[:space:]]*$/, "", line)
			gsub(/"/, "", line)
			return line
		}
		/"packs"[[:space:]]*:/ { inpacks = 1; next }
		!inpacks { next }
		/"name"[[:space:]]*:/ { name = value($0) }
		/"version"[[:space:]]*:/ { version = value($0) }
		/"digest"[[:space:]]*:/ { digest = value($0) }
		/"size_bytes"[[:space:]]*:/ { size = value($0) }
		/}/ {
			if (name != "") print name, version, digest, size
			name = version = digest = size = ""
		}
	' "$1") || return 1
	while read -r name version digest size; do
		[ -n "$name" ] || continue
		if ! [[ $name =~ ^[a-z][a-z0-9]*(-[a-z0-9]+)*$ && $version =~ ^[0-9a-f]{12}$ &&
			$digest =~ ^sha256:[0-9a-f]{64}$ && $size =~ ^[0-9]+$ ]]; then
			printf '%s\n' "$name $version $digest $size"
			return 1
		fi
		printf '%s %s %s %s\n' "$name" "$version" "$digest" "$size"
	done <<<"$lines"
}

# get_sounds: the sound pack archives of the new build into NEW_SOUNDS, the
# same packs the Docker image of that build carries. --download fetches the
# lock of the pinned commit and every pack it names by its digest, as
# docker/fetch-sounds.sh does for the image; --from takes the archives in
# DIR/sounds. NEW_SOUNDS stays empty when there are none: the server then
# keeps the packs it has and plays a chime for music on hold.
get_sounds() {
	NEW_SOUNDS=""
	workdir
	local dir=$WORK/sounds lock packs name version digest size f n=0
	rm -rf "$dir"
	mkdir -p "$dir"
	if [ -n "$FROM" ]; then
		[ -d "$FROM/sounds" ] || {
			warn "$FROM/sounds holds no sound packs; the server keeps the ones it has."
			return 0
		}
		for f in "$FROM"/sounds/*.tar.gz; do
			[ -f "$f" ] || continue
			cp "$f" "$dir/" || die "Could not copy $f to $dir."
			n=$((n + 1))
		done
	else
		lock=$WORK/packs.json
		curl -fsS --retry 3 --max-time 60 -o "$lock" \
			"$SOURCE_RAW/$PIN_COMMIT/neopbx-server/prompts/packs.json" ||
			die "Could not read the sound pack lock of commit ${PIN_COMMIT:0:12}." \
				"Check the machine's connection to raw.githubusercontent.com, or install from files with --from DIR."
		grep -q "\"registry\": *\"$REGISTRY/$SERVER_REPO\"" "$lock" ||
			die "The sound pack lock of commit ${PIN_COMMIT:0:12} names another registry than $REGISTRY/$SERVER_REPO."
		packs=$(lock_packs "$lock") ||
			die "The sound pack lock of commit ${PIN_COMMIT:0:12} names a pack that does not read: $(tail -n 1 <<<"$packs")"
		while read -r name version digest size; do
			[ -n "$name" ] || continue
			f=$dir/$name-$version.tar.gz
			registry_get "$SERVER_REPO" "$digest" "$f"
			[ "$(wc -c <"$f" | tr -d ' ')" = "$size" ] ||
				die "The sound pack $name $version does not have the size the lock names ($size bytes)."
			n=$((n + 1))
		done <<<"$packs"
	fi
	if [ "$n" = 0 ]; then
		warn "The build names no sound packs; the server keeps the ones it has."
		return 0
	fi
	NEW_SOUNDS=$dir
	ok "Sound packs: $n"
}

# install_sounds: NEW_SOUNDS become the archives in SOUNDS. SOUNDS_CHANGED
# is true when that changed anything; the server installs them into MEDIA
# at its next start.
install_sounds() {
	SOUNDS_CHANGED=false
	[ -n "$NEW_SOUNDS" ] || return 0
	local to f
	to=$(at "$SOUNDS")
	for f in "$to"/*.tar.gz; do
		[ -f "$f" ] || continue
		if [ ! -f "$NEW_SOUNDS/$(basename "$f")" ]; then
			rm -f "$f"
			SOUNDS_CHANGED=true
		fi
	done
	for f in "$NEW_SOUNDS"/*.tar.gz; do
		if [ -f "$to/$(basename "$f")" ] && [ "$(sha256 "$f")" = "$(sha256 "$to/$(basename "$f")")" ]; then
			continue
		fi
		install -m 0644 "$f" "$to/$(basename "$f")"
		SOUNDS_CHANGED=true
	done
}

# binary_version BIN: the version BIN says it is ("neopbx-server 1.2.3 ...")
binary_version() {
	local out
	out=$(env -u NEOPBX_ENV_FILE timeout 10 "$1" version 2>&1) || {
		printf '%s\n' "$out"
		return 1
	}
	case "$out" in
	"neopbx-server "*) out=${out#neopbx-server } && printf '%s\n' "${out%% *}" ;;
	*) printf '%s\n' "$out" && return 1 ;;
	esac
}

# check_tarball FILE: every entry lies under opt/neopbx/asterisk/
check_tarball() {
	local bad
	bad=$(tar -tzf "$1" 2>/dev/null | grep -v -E '^(\./)?opt/neopbx/asterisk(/|$)|^(\./)?(opt/(neopbx/)?)?$' | head -n 3) ||
		true
	tar -tzf "$1" >/dev/null 2>&1 || die "$1 is not a gzip tarball."
	[ -z "$bad" ] || die "$1 holds files outside opt/neopbx/asterisk: $bad"
	if tar -tzf "$1" | grep -E '(^|/)\.\.(/|$)' >/dev/null; then
		die "$1 holds paths with .."
	fi
}

# tarball_ref FILE: the recipe ref the tarball's buildinfo.txt names
tarball_ref() {
	tar -xzOf "$1" opt/neopbx/asterisk/share/neopbx/buildinfo.txt 2>/dev/null |
		sed -n 's/^recipe_ref=//p' | head -n 1
}

# ---- What is installed ----

STATE_FILE=$OPT/state

# state_get KEY: a value of the install's state file
state_get() {
	local file
	file=$(at "$STATE_FILE")
	[ -f "$file" ] || return 0
	sed -n "s/^$1=//p" "$file" | tail -n 1
}

# state_set KEY VALUE [KEY VALUE]...: changes these lines of the state file,
# all of them or none. On a full disk the file stays as it was, with a warning:
# what is under way goes on, and put_right catches up with it later.
state_set() {
	local file tmp sum=0
	local -a drop=() add=()
	file=$(at "$STATE_FILE")
	tmp=$file.tmp
	while [ $# -gt 0 ]; do
		drop+=(-e "^$1=")
		add+=("$1=$2")
		shift 2
	done
	if [ -f "$file" ]; then
		# 1 is no other line, above it an error
		grep -v "${drop[@]}" "$file" >"$tmp" || sum=$?
	else
		: >"$tmp" || sum=2
	fi
	if [ "$sum" -le 1 ] && printf '%s\n' "${add[@]}" >>"$tmp" && chmod 0644 "$tmp" && mv -f "$tmp" "$file"; then
		return 0
	fi
	rm -f "$tmp"
	warn "Could not note ${add[*]} in $file. Is the disk full? df -h $OPT"
}

installed() {
	[ -f "$(at "$OPT/bin/neopbx-server")" ] || [ -f "$(at "$UNIT_DIR/$SERVER_UNIT")" ]
}

# ---- Files ----

# place FILE DEST MODE: DEST becomes a copy of FILE by a rename in DEST's
# folder, never by writing over it: a running program or script keeps the
# file it opened
place() {
	local src=$1 dest dir tmp
	dest=$(at "$2")
	dir=$(dirname "$dest")
	mkdir -p "$dir"
	tmp=$(mktemp "$dir/.$(basename "$dest").XXXXXX")
	if cp "$src" "$tmp" && chmod "$3" "$tmp" && mv -f "$tmp" "$dest"; then
		return 0
	fi
	rm -f "$tmp"
	die "Could not write $dest."
}

# write_file DEST MODE: DEST from standard input, by a rename
write_file() {
	local dest=$1 mode=$2 tmp
	tmp=$(mktemp)
	cat >"$tmp"
	place "$tmp" "$dest" "$mode"
	rm -f "$tmp"
}

# copy_self: this script into the install folder, when it runs from
# another folder (a checkout or an unpacked bundle)
copy_self() {
	mkdir -p "$(at "$OPT")"
	chmod 0755 "$(at "$OPT")"
	[ "$SCRIPT_PATH" = "$(at "$OPT/neopbx.sh")" ] && return
	place "$SCRIPT_PATH" "$OPT/neopbx.sh" 0755
}

# https_on: NEOPBX_HTTPS is on in the settings file (the server's on/off
# words)
https_on() {
	case "$(env_get NEOPBX_HTTPS off | tr '[:upper:]' '[:lower:]' | tr -d '[:space:]')" in
	1 | true | yes | y | on) return 0 ;;
	esac
	return 1
}

# server_ports prints the TCP ports the server listens on: NEOPBX_PORT, the
# phones' ports (0 is none), and with NEOPBX_HTTPS on the HTTPS port and
# the HTTP port (0 is none)
server_ports() {
	env_get NEOPBX_PORT 3376
	local phones
	for phones in "$(env_get NEOPBX_PROVISIONING_PORT 0)" "$(env_get NEOPBX_PROVISIONING_HTTP_PORT 0)"; do
		[ "$phones" = 0 ] || printf '%s\n' "$phones"
	done
	if https_on; then
		env_get NEOPBX_HTTPS_PORT 443
		local http
		http=$(env_get NEOPBX_HTTP_PORT 80)
		[ "$http" = 0 ] || printf '%s\n' "$http"
	fi
}

# low_ports: the server listens on a port below 1024 and needs the one
# capability to bind it
low_ports() {
	local p
	while read -r p; do
		case "$p" in '' | *[!0-9]*) continue ;; esac
		[ "$p" -lt 1024 ] && return 0
	done < <(server_ports)
	return 1
}

# sip_firewall_wanted: whether the firewall helper keeps a table of blocked
# SIP addresses (docs/security.md): as --sip-firewall or --no-sip-firewall
# say, else as the installed helper unit says, so an update keeps the
# choice.
sip_firewall_wanted() {
	case "$SIP_FIREWALL" in
	true) return 0 ;;
	false) return 1 ;;
	esac
	[ -f "$(at "$UNIT_DIR/$FIREWALL_UNIT")" ]
}

# uid_of USER FALLBACK: the user's id, or FALLBACK before it exists
uid_of() {
	id -u "$1" 2>/dev/null || echo "$2"
}

# firewall_unit prints neopbx-sip-firewall.service: the helper that alone
# holds CAP_NET_ADMIN and keeps the table inet neopbx_sip_neopbx. It
# answers the server's user alone on its socket, in the server's group, and
# keeps its table when it stops or starts again (decisions P154b, P154c).
firewall_unit() {
	cat <<EOF
# Written by neopbx.sh $VERSION; an update writes it again, --no-sip-firewall removes it.
[Unit]
Description=NeoPBX firewall helper for blocked SIP addresses
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/security.md
Before=$SERVER_UNIT

[Service]
Type=simple
DynamicUser=yes
User=neopbx-sip-firewall
Group=$SERVER_USER
ExecStart=$OPT/bin/neopbx-server sip-firewall --socket $FIREWALL_SOCKET --instance neopbx --peer-uid $(uid_of "$SERVER_USER" "$SERVER_ID") --asterisk-uid $(uid_of "$ASTERISK_USER" "$ASTERISK_ID")
RuntimeDirectory=neopbx-sip-firewall
RuntimeDirectoryMode=0750
Restart=always
RestartSec=2
TimeoutStopSec=30
UMask=0007
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
RestrictAddressFamilies=AF_UNIX AF_NETLINK
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
SystemCallFilter=@system-service
AmbientCapabilities=CAP_NET_ADMIN
CapabilityBoundingSet=CAP_NET_ADMIN

[Install]
WantedBy=multi-user.target
EOF
}

# remove_firewall stops the helper, takes its unit away and removes its
# table, which the helper keeps when it stops (decision P154c)
remove_firewall() {
	if [ -f "$(at "$UNIT_DIR/$FIREWALL_UNIT")" ]; then
		systemctl disable --now "$FIREWALL_UNIT" >/dev/null 2>&1 || true
		rm -f "$(at "$UNIT_DIR/$FIREWALL_UNIT")"
		systemctl reset-failed "$FIREWALL_UNIT" >/dev/null 2>&1 || true
		reload_units
	fi
	if command -v nft >/dev/null 2>&1 && nft list table inet neopbx_sip_neopbx >/dev/null 2>&1; then
		nft delete table inet neopbx_sip_neopbx || warn "Could not remove the firewall table inet neopbx_sip_neopbx."
	fi
}

# server_unit prints neopbx-server.service. The unit asks for nothing of
# Asterisk: stopping, restarting or failing the server never touches it.
server_unit() {
	local list=
	low_ports && list="CAP_NET_BIND_SERVICE"
	local caps="CapabilityBoundingSet="
	# The firewall helper starts first, so the server finds it
	local wants=network-online.target
	sip_firewall_wanted && wants="$wants $FIREWALL_UNIT"
	if [ -n "$list" ]; then
		caps="AmbientCapabilities=$list
CapabilityBoundingSet=$list"
	fi
	cat <<EOF
# Written by neopbx.sh $VERSION; an update writes it again.
# Settings belong in $ENV_FILE. docs/install.md describes the unit.
[Unit]
Description=NeoPBX server
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/install.md
After=network-online.target $FIREWALL_UNIT
Wants=$wants

[Service]
Type=simple
User=$SERVER_USER
Group=$SERVER_USER
SupplementaryGroups=$ASTERISK_USER
Environment=NEOPBX_ENV_FILE=$ENV_FILE
Environment=NEOPBX_INSTALL_KIND=native
Environment=NEOPBX_MEETINGS_NATIVE_DIAL_IN=$(dial_in_on && echo on || echo off)$(dial_in_on && printf '\nEnvironment=NEOPBX_MEETINGS_BUS_ADDRESS=%s' "$BUS_SOCKET")
ExecStart=$OPT/bin/neopbx-server
WorkingDirectory=$DATA
# Exit status 3 is a restart the server asked for
Restart=always
RestartSec=2
SuccessExitStatus=3
TimeoutStopSec=30
LimitNOFILE=65536
UMask=0027
ReadWritePaths=$DATA $MEDIA $AST_ETC -$AST_SPOOL/fax
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
SystemCallFilter=@system-service
$caps

[Install]
WantedBy=multi-user.target
EOF
}

# keeper_unit [b] prints neopbx-sip-keeper.service, or with b the second
# slot's neopbx-sip-keeper-b.service: the SIP keeper (#2016) holds
# Asterisk's side of the web caller's WebSocket while the server restarts,
# so a restart of the server alone ends no web caller call. It runs the
# server's binary as the server's user and depends on nothing of the
# server: a restart or update of the server leaves it running. An update
# starts the new binary in the slot that is free and drains the keeper in
# the other, which ends once it holds no connection (renew_keeper, #2319).
keeper_unit() {
	local socket=$KEEPER_SOCK slot=""
	[ "${1:-}" != b ] || { socket=$KEEPER_SOCK_B; slot=", second slot"; }
	cat <<EOF
# Written by neopbx.sh $VERSION; an update writes it again.
# docs/install.md describes the unit.
[Unit]
Description=NeoPBX SIP keeper (the web caller's calls across a server restart$slot)
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/web-caller.md
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$SERVER_USER
Group=$SERVER_USER
Environment=NEOPBX_ENV_FILE=$ENV_FILE
ExecStart=$OPT/bin/neopbx-server sip-keeper --socket $socket
RuntimeDirectory=${KEEPER_RUN#/run/}
RuntimeDirectoryMode=0700
RuntimeDirectoryPreserve=yes
Restart=on-failure
RestartSec=2
TimeoutStopSec=10
UMask=0077
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
SystemCallFilter=@system-service
CapabilityBoundingSet=

[Install]
WantedBy=multi-user.target
EOF
}

# keeper_calls [SOCKET] prints how many connections of signed-in apps and
# web callers the keeper at SOCKET (the first slot's) holds, asked as the
# server's user; empty when it does not answer
keeper_calls() {
	runuser -u "$SERVER_USER" -- "$(at "$OPT/bin/neopbx-server")" sip-keeper status --socket "${1:-$KEEPER_SOCK}" 2>/dev/null | tr -d '[:space:]'
}

# keeper_slots_known BIN: the server binary BIN knows the SIP keeper's
# second slot (#2319); one from before takes status --json as a usage error
keeper_slots_known() {
	local rc=0
	"$1" sip-keeper status --json --socket /nonexistent/neopbx-sip-keeper/sock >/dev/null 2>&1 || rc=$?
	[ "$rc" != 2 ]
}

# keepers_held prints how many connections the keepers of both slots hold;
# it fails when a running one does not say
keepers_held() {
	local n=0 h unit sock
	for unit in "$KEEPER_UNIT" "$KEEPER_UNIT_B"; do
		sock=$KEEPER_SOCK
		[ "$unit" = "$KEEPER_UNIT" ] || sock=$KEEPER_SOCK_B
		active "$unit" || continue
		h=$(keeper_calls "$sock") || return 1
		[ -n "$h" ] || return 1
		n=$((n + h))
	done
	echo "$n"
}

# rollback_keeper_check VERSION: a server from before the second slot
# dials only the first slot's keeper, which then has to run that version:
# both keepers restart (review 107 of #2319). That cuts what they hold, so
# without --force it stops here.
rollback_keeper_check() {
	local n
	n=$(keepers_held) || n=""
	[ "$n" != 0 ] || return 0
	[ "$FORCE" = true ] ||
		die "The server $1 knows only the SIP keeper's first slot, so going back restarts the SIP keeper and cuts the ${n:-unknown number of} connection(s) of signed-in apps and web callers it holds. Nothing changed." \
			"Wait until they are over, or run the rollback with --force."
	warn "Cutting ${n:-the} connection(s) of signed-in apps and web callers: the SIP keeper restarts with the server before (--force)."
}

# keeper_first_slot: after going back to a server from before the second
# slot, the first slot's keeper runs that binary and the second stops
keeper_first_slot() {
	systemctl disable --now "$KEEPER_UNIT_B" >/dev/null 2>&1 || true
	systemctl enable "$KEEPER_UNIT" >/dev/null 2>&1 || true
	if systemctl restart "$KEEPER_UNIT" >/dev/null 2>&1; then
		ok "The SIP keeper runs the binary before in its first slot; the second slot waits for the next update"
	else
		warn "Could not start $KEEPER_UNIT. Its log: journalctl -u $KEEPER_UNIT"
	fi
}

# keeper_drain SOCKET: the keeper there takes no new device and ends once
# it holds no connection; prints how many it holds now
keeper_drain() {
	runuser -u "$SERVER_USER" -- "$(at "$OPT/bin/neopbx-server")" sip-keeper drain --socket "$1" 2>/dev/null | tr -d '[:space:]'
}

# renew_keeper (#2016, #2319): with no keeper running, the first slot's
# starts. After a new server binary, it goes into the slot whose keeper
# holds no connection (replaced in place, as with one slot), else into the
# slot where no keeper runs; once that keeper answers, the keeper in the
# other slot is drained (it ends once it holds nothing) and its unit
# disabled. A new keeper that does not answer leaves the one before taking
# connections. A keeper from before the second slot takes no drain and
# keeps running until an update finds it holding none. When both slots
# hold connections it waits up to KEEPER_WAIT seconds for one to hold none;
# else both keep running the binary before, and the next update tries again.
renew_keeper() {
	local slot_units=("$KEEPER_UNIT" "$KEEPER_UNIT_B") slot_socks=("$KEEPER_SOCK" "$KEEPER_SOCK_B")
	local slot_on=(false false) slot_held=("" "") i target="" deadline=$((SECONDS + KEEPER_WAIT))
	for i in 0 1; do ! active "${slot_units[$i]}" || slot_on[i]=true; done
	if [ "${slot_on[0]}" = false ] && [ "${slot_on[1]}" = false ]; then
		systemctl enable --now "$KEEPER_UNIT" >/dev/null 2>&1 || warn "Could not start $KEEPER_UNIT."
		return 0
	fi
	[ "$SERVER_CHANGED" = true ] || return 0
	while :; do
		# A keeper that holds nothing is replaced in place, as with one slot;
		# else the new one starts in the slot that does not run
		for i in 0 1; do
			slot_held[i]=""
			[ "${slot_on[$i]}" = false ] || slot_held[i]=$(keeper_calls "${slot_socks[$i]}") || slot_held[i]=""
		done
		for i in 0 1; do
			if [ "${slot_held[$i]}" = 0 ]; then
				target=$i
				break
			fi
		done
		if [ -z "$target" ]; then
			for i in 0 1; do
				if [ "${slot_on[$i]}" = false ]; then
					target=$i
					break
				fi
			done
		fi
		[ -z "$target" ] || break
		[ "$SECONDS" -lt "$deadline" ] || {
			warn "Both SIP keepers hold connections of signed-in apps and web callers (${slot_held[0]:-an unknown number} and ${slot_held[1]:-an unknown number}), so they keep running the binary before; the next update replaces one."
			return 0
		}
		sleep 2
	done
	local other=$((1 - target)) n=""
	systemctl enable "${slot_units[$target]}" >/dev/null 2>&1 || true
	if ! systemctl restart "${slot_units[$target]}" >/dev/null 2>&1; then
		warn "The new SIP keeper (${slot_units[$target]}) did not start, so the one before keeps taking the connections of signed-in apps and web callers. Its log: journalctl -u ${slot_units[$target]}"
		return 0
	fi
	deadline=$((SECONDS + KEEPER_ANSWER))
	until n=$(keeper_calls "${slot_socks[$target]}") && [ -n "$n" ]; do
		if [ "$SECONDS" -ge "$deadline" ]; then
			warn "The new SIP keeper (${slot_units[$target]}) does not answer, so the one before keeps taking the connections of signed-in apps and web callers. Its log: journalctl -u ${slot_units[$target]}"
			return 0
		fi
		sleep 1
	done
	if [ "${slot_on[$other]}" = true ]; then
		n=$(keeper_drain "${slot_socks[$other]}") || n=""
		if [ -z "$n" ]; then
			warn "The SIP keeper before (${slot_units[$other]}) did not take the drain (a release before the second slot), so it keeps taking the connections of signed-in apps and web callers; the next update that finds it holding none replaces it."
			return 0
		fi
		systemctl disable "${slot_units[$other]}" >/dev/null 2>&1 || true
		if [ "$n" != 0 ]; then
			ok "The SIP keeper runs $KEEPER_BINARY (${slot_units[$target]}); the one before (${slot_units[$other]}) ends once its $n connection(s) of signed-in apps and web callers are over"
			return 0
		fi
	fi
	ok "The SIP keeper runs $KEEPER_BINARY (${slot_units[$target]})"
}

# ---- Meetings: LiveKit (#506) ----
# With NEOPBX_MEETINGS on, the native install runs LiveKit, the meetings'
# SFU, from its release binary, pinned here by version and SHA-256. Dial-in
# by phone has units of its own (below); recordings (Egress) need the Docker
# install for now (#2257). The unit runs as a user systemd makes for each start
# (DynamicUser), which cannot read the server's data or settings. Before
# each start a step of the unit that runs as root copies livekit.yaml,
# which the server writes, into the unit's own runtime folder, which only
# that user enters and which goes when the unit stops. No credentials:
# systemd cannot hand them over in a container (Docker; a Proxmox LXC
# install is common for a PBX), and this works there too.
#
# What LiveKit runs is in the state file: livekit_started holds the SHA-256
# of the binary and of livekit.yaml the script last started it with,
# livekit_running that binary's version, livekit_version the version on
# disk. An update or start compares livekit_started with the disk, so a
# replacement held back for a live meeting happens at the next one with
# none. A restart systemd makes by itself (Restart=on-failure) already
# reads the disk; the next update then restarts LiveKit once more while no
# meeting is live, which changes nothing.
LIVEKIT_VERSION=1.13.11
LIVEKIT_AMD64="sha256:1e9ee90ca301e1842b2887fc77cb122759756a9c8aeb4334ee91de3325ec43fb"
LIVEKIT_ARM64="sha256:2af6ce091d6b3c79d1677f8ff1bbb91a8007f40b2325c059b52d38383c0830b6"
LIVEKIT_RELEASES=https://github.com/livekit/livekit/releases/download
LIVEKIT_DIR=$OPT/livekit
LIVEKIT_UNIT=neopbx-livekit.service
LIVEKIT_CONFIG=$DATA/meetings/livekit.yaml
# The unit's runtime folder, under /run
LIVEKIT_RUN=neopbx-livekit
NEW_LIVEKIT=""

# on_off KEY: the setting is on in the settings file
on_off() {
	case "$(env_get "$1" off | tr '[:upper:]' '[:lower:]' | tr -d '[:space:]')" in
	1 | true | yes | y | on) return 0 ;;
	esac
	return 1
}

meetings_on() { on_off NEOPBX_MEETINGS; }

# MEETINGS_KEYS are the settings the server reads for meetings, only at
# its start
MEETINGS_KEYS="NEOPBX_MEETINGS NEOPBX_MEETINGS_RTC_PORT_START NEOPBX_MEETINGS_RTC_PORT_END
NEOPBX_MEETINGS_RTC_TCP_PORT NEOPBX_MEETINGS_EVENTS_PORT NEOPBX_MEETINGS_NODE_IP
NEOPBX_MEETINGS_SFU_URL NEOPBX_MEETINGS_CONFIG_DIR NEOPBX_MEETINGS_DIAL_IN
NEOPBX_MEETINGS_RECORDING NEOPBX_MEETINGS_SIP_PORT NEOPBX_MEETINGS_BUS_ADDRESS
NEOPBX_MEETINGS_RECORDINGS_DIR"

# meetings_settings: the SHA-256 of the meetings' settings as the settings
# file has them now
meetings_settings() {
	local key
	for key in $MEETINGS_KEYS; do
		printf '%s=%s\n' "$key" "$(env_get "$key")"
	done | sha256sum | cut -d' ' -f1
}

# meetings_changed: the meetings' settings differ from those the server
# was last started with by this script
meetings_changed() {
	[ "$(meetings_settings)" != "$(state_get meetings_settings)" ]
}

# meetings_live: how many meetings are live, as the server's database
# says; it fails when the count does not come
meetings_live() {
	local n
	n=$(runuser -u "$SERVER_USER" -- env NEOPBX_ENV_FILE="$ENV_FILE" "$(at "$OPT/bin/neopbx-server")" meetings live 2>/dev/null) || return 1
	n=$(tr -d '[:space:]' <<<"$n")
	[[ $n =~ ^[0-9]+$ ]] || return 1
	echo "$n"
}

# check_meetings, before anything changes: recordings run in the Docker
# install only, and dial-in by phone needs its builds; the ICE TCP port is one LiveKit can bind
# without a capability; and meetings turned off end live ones only with
# --force, like a restart of LiveKit
check_meetings() {
	if ! meetings_on; then
		if active "$LIVEKIT_UNIT" && [ "$FORCE" != true ]; then
			local live
			live=$(meetings_live) || live=""
			[ "$live" = 0 ] || die "NEOPBX_MEETINGS is off, but ${live:-an unknown number of} meeting(s) are live, so nothing changed." \
				"Run the update again when they have ended, or end them now: --force"
		fi
		return 0
	fi
	local key port live
	# Dial-in turned off while meetings stay on stops LiveKit SIP and Valkey,
	# which ends the phone callers, so it waits like meetings off does
	if ! dial_in_on && { active "$SIP_UNIT" || active "$VALKEY_UNIT"; } && [ "$FORCE" != true ]; then
		live=$(meetings_live) || live=""
		[ "$live" = 0 ] || die "NEOPBX_MEETINGS_DIAL_IN is off, but ${live:-an unknown number of} meeting(s) are live, so nothing changed." \
			"Run the update again when they have ended, or end them now: --force"
	fi
	if dial_in_on && ! bundled_ready && [ -f "$(at "$UNIT_DIR/$SIP_UNIT")" ]; then
		die "NEOPBX_MEETINGS_DIAL_IN is on, and this update has no build of LiveKit SIP and Valkey, so nothing changed." \
			"Put $(bundled_file sip) and $(bundled_file valkey) with their .sha256 beside the build and run it with --from DIR," \
			"or set NEOPBX_MEETINGS_DIAL_IN=off in $ENV_FILE."
	fi
	for key in NEOPBX_MEETINGS_DIAL_IN NEOPBX_MEETINGS_RECORDING; do
		# Dial-in runs natively with LiveKit SIP's and Valkey's builds at hand
		[ "$key" != NEOPBX_MEETINGS_DIAL_IN ] || ! bundled_ready || continue
		if on_off "$key"; then
			local what=recordings
			[ "$key" != NEOPBX_MEETINGS_DIAL_IN ] || what="dial-in by phone on this machine"
			die "$key is on, and the native install runs meetings without $what for now (#2257)." \
				"Set it off in $ENV_FILE, or install NeoPBX with Docker for them: install.sh without --native (docs/meetings.md)."
		fi
	done
	port=$(env_get NEOPBX_MEETINGS_RTC_TCP_PORT 7881)
	if [[ $port =~ ^[0-9]+$ ]] && [ "$port" -lt 1024 ]; then
		die "NEOPBX_MEETINGS_RTC_TCP_PORT is $port. LiveKit runs without the capability for ports below 1024, so it could not take it." \
			"Set a port from 1024 up in $ENV_FILE (the default is 7881)."
	fi
}

# LISTEN_PORTS_AWK prints the port of each line of ss, but not of the
# lines that name one of the "pid=N," in own
# shellcheck disable=SC2016 # an awk program, for awk to expand
LISTEN_PORTS_AWK='BEGIN { k = split(own, o, " ") } { for (i = 1; i <= k; i++) if (index($0, o[i])) next; n = split($4, a, ":"); print a[n] }'

# check_meeting_ports: with meetings on, the TCP ports LiveKit and the
# server's listener for its events take are free; the processes of
# NeoPBX's own units count as free. The UDP media range lies inside the
# range Linux gives outgoing sockets (32768-60999), so a port another
# program holds there for a moment only warns: LiveKit takes its media
# ports per call within the range.
check_meeting_ports() {
	meetings_on || return 0
	command -v ss >/dev/null 2>&1 || return 0
	local sfu tcp_port events start end p tcp udp busy=() others=() own="" unit sip_port sip_start sip_end
	sfu=$(env_get NEOPBX_MEETINGS_SFU_URL http://127.0.0.1:7880)
	sfu=${sfu%/}
	sfu=${sfu##*:}
	tcp_port=$(env_get NEOPBX_MEETINGS_RTC_TCP_PORT 7881)
	events=$(env_get NEOPBX_MEETINGS_EVENTS_PORT 3378)
	start=$(env_get NEOPBX_MEETINGS_RTC_PORT_START 50000)
	end=$(env_get NEOPBX_MEETINGS_RTC_PORT_END 50999)
	for unit in "$LIVEKIT_UNIT" "$SERVER_UNIT" "$ASTERISK_UNIT" "$KEEPER_UNIT" "$KEEPER_UNIT_B" "$SIP_UNIT" "$VALKEY_UNIT"; do
		p=$(main_pid "$unit")
		[ "${p:-0}" = 0 ] || own+=" pid=$p,"
	done
	# awk drops the own processes' lines and always succeeds: a filter that
	# leaves no line must not end the script under pipefail
	tcp=$( { ss -Hltnp 2>/dev/null || true; } | awk -v own="$own" "$LISTEN_PORTS_AWK" | sort -u)
	udp=$( { ss -Hlunp 2>/dev/null || true; } | awk -v own="$own" "$LISTEN_PORTS_AWK" | sort -u)
	for p in "$sfu" "$events" "$tcp_port"; do
		grep -qx "$p" <<<"$tcp" && busy+=("TCP $p")
	done
	# Dial-in: LiveKit SIP's SIP port (TCP and UDP), and its RTP ports beside
	# the media range, which, like the media range, lie among the ports
	# Linux gives outgoing sockets, so another program's port there only
	# warns. Valkey takes no port: its socket is in $BUS_DIR.
	if dial_in_on; then
		sip_port=$(env_get NEOPBX_MEETINGS_SIP_PORT 5070)
		read -r sip_start sip_end <<<"$(sip_rtp_range)"
		grep -qx "$sip_port" <<<"$tcp" && busy+=("TCP $sip_port")
		grep -qx "$sip_port" <<<"$udp" && busy+=("UDP $sip_port")
		while read -r p; do
			[ -n "$p" ] || continue
			if [ "$p" -ge "$sip_start" ] && [ "$p" -le "$sip_end" ]; then
				others+=("UDP $p$(port_holder UDP "$p")")
			fi
		done <<<"$udp"
	fi
	while read -r p; do
		[ -n "$p" ] || continue
		if [ "$p" -ge "$start" ] && [ "$p" -le "$end" ]; then
			others+=("UDP $p$(port_holder UDP "$p")")
		fi
	done <<<"$udp"
	if [ ${#busy[@]} -gt 0 ]; then
		local named=() b
		for b in "${busy[@]}"; do
			# shellcheck disable=SC2086
			named+=("$b$(port_holder $b)")
		done
		die "Another program uses ports the meetings need: ${named[*]}." \
			"See which: ss -ltnup" \
			"Or give the meetings other ports in $ENV_FILE (docs/meetings.md)."
	fi
	[ ${#others[@]} -eq 0 ] || warn "Inside the meetings' UDP ports other programs hold ${others[*]}; LiveKit and LiveKit SIP use the rest."
	ok "Meeting ports free: TCP $sfu, $events (loopback), $tcp_port; UDP $start-$end"
	if dial_in_on; then
		ok "Dial-in ports free: LiveKit SIP TCP and UDP $sip_port (loopback), UDP $sip_start-$sip_end"
	fi
}

# sip_rtp_range: "START END" of LiveKit SIP's RTP ports, as the server
# sets them: the 200 ports after the meetings' media range, or before it
# when they would pass 65535
sip_rtp_range() {
	local start end
	start=$(env_get NEOPBX_MEETINGS_RTC_PORT_START 50000)
	end=$(env_get NEOPBX_MEETINGS_RTC_PORT_END 50999)
	if [ $((end + 200)) -gt 65535 ]; then
		echo "$((start - 200)) $((start - 1))"
	else
		echo "$((end + 1)) $((end + 200))"
	fi
}

# livekit_file: the release tarball's name for this machine
livekit_file() {
	printf 'livekit_%s_linux_%s.tar.gz\n' "$LIVEKIT_VERSION" "$(arch)"
}

# get_livekit: with meetings on, the pinned LiveKit binary into
# NEW_LIVEKIT: from FROM (the release tarball beside the build), else from
# LiveKit's releases; checked against the SHA-256 this script names
get_livekit() {
	NEW_LIVEKIT=""
	meetings_on || return 0
	local name want got dir
	name=$(livekit_file)
	case "$(arch)" in
	amd64) want=$LIVEKIT_AMD64 ;;
	arm64) want=$LIVEKIT_ARM64 ;;
	esac
	workdir
	dir=$WORK/livekit
	rm -rf "$dir"
	mkdir -p "$dir"
	if [ -n "$FROM" ]; then
		[ -f "$FROM/$name" ] || die "Meetings are on, and $FROM has no $name." \
			"Put LiveKit's release tarball there: $LIVEKIT_RELEASES/v$LIVEKIT_VERSION/$name"
		cp "$FROM/$name" "$dir/$name" || die "Could not copy $FROM/$name."
	else
		step "Downloading LiveKit $LIVEKIT_VERSION for meetings"
		curl -fsSL --proto '=https' --tlsv1.2 -o "$dir/$name" "$LIVEKIT_RELEASES/v$LIVEKIT_VERSION/$name" ||
			die "LiveKit $LIVEKIT_VERSION could not be downloaded from $LIVEKIT_RELEASES."
	fi
	got="sha256:$(sha256sum "$dir/$name" | cut -d' ' -f1)"
	[ "$got" = "$want" ] || die "$name does not match the SHA-256 this script names. Nothing was installed." \
		"Someone may have changed it; report it at github.com/neo-stk/neopbx/issues."
	tar -xzf "$dir/$name" -C "$dir" --no-same-owner --no-same-permissions livekit-server || die "$name holds no livekit-server."
	NEW_LIVEKIT=$dir/livekit-server
	ok "LiveKit $LIVEKIT_VERSION checked against its SHA-256"
}

# install_livekit: the new binary in place, root's, when it differs from
# the one there
install_livekit() {
	[ -n "$NEW_LIVEKIT" ] || return 0
	local to
	to=$(at "$LIVEKIT_DIR/livekit-server")
	if [ -f "$to" ] && cmp -s "$NEW_LIVEKIT" "$to"; then
		return 0
	fi
	install -d -m 0755 "$(at "$LIVEKIT_DIR")"
	install -m 0755 "$NEW_LIVEKIT" "$to.new"
	mv -f "$to.new" "$to"
	state_set livekit_version "$LIVEKIT_VERSION"
}

# livekit_unit prints neopbx-livekit.service
livekit_unit() {
	cat <<EOF
# Written by neopbx.sh $VERSION; an update writes it again.
# docs/meetings.md describes the unit.
[Unit]
Description=NeoPBX meetings (LiveKit)
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/meetings.md
After=network-online.target $SERVER_UNIT $VALKEY_UNIT
Wants=network-online.target

[Service]
Type=simple
# A user of its own for each start: it reaches neither the server's data
# nor its settings. The step with "+" runs as root, outside the sandbox,
# and copies the configuration the server writes into the unit's runtime
# folder (0700, the unit's user's; gone when it stops).
DynamicUser=yes
RuntimeDirectory=$LIVEKIT_RUN
RuntimeDirectoryMode=0700
ExecStartPre=+$COPY_CONFIG $LIVEKIT_CONFIG %t/$LIVEKIT_RUN/livekit.yaml $SERVER_USER
ExecStart=$LIVEKIT_DIR/livekit-server --config %t/$LIVEKIT_RUN/livekit.yaml$(dial_in_on && printf '\n# With dial-in on, the bus is in the group'"'"'s folder\nSupplementaryGroups=%s' "$BUS_GROUP")
Restart=on-failure
RestartSec=5
TimeoutStopSec=20
UMask=0077
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
SystemCallFilter=@system-service
CapabilityBoundingSet=

[Install]
WantedBy=multi-user.target
EOF
}

# write_livekit: with meetings on the unit and its binary; without, neither
# (check_meetings has held this back while meetings are live)
write_livekit() {
	if ! meetings_on; then
		if [ -f "$(at "$UNIT_DIR/$LIVEKIT_UNIT")" ]; then
			systemctl disable --now "$LIVEKIT_UNIT" >/dev/null 2>&1 || true
			systemctl reset-failed "$LIVEKIT_UNIT" 2>/dev/null || true
			rm -f "$(at "$UNIT_DIR/$LIVEKIT_UNIT")"
			reload_units
			ok "Meetings are off: $LIVEKIT_UNIT is removed"
		fi
		rm -rf "$(at "$LIVEKIT_DIR")"
		state_set livekit_started ""
		state_set livekit_running ""
		state_set livekit_version ""
		return 0
	fi
	install_livekit
	livekit_unit | write_file "$UNIT_DIR/$LIVEKIT_UNIT" 0644
	reload_units
}

# apply_meetings: the server reads the meetings' settings, and writes
# livekit.yaml from them, only at its start. When they changed since the
# start this script last gave it, the server starts again; that ends no
# call (Asterisk holds the calls, the keeper the web caller's). The file
# from the settings before goes first, so LiveKit waits for the new one.
apply_meetings() {
	local now
	now=$(meetings_settings)
	if [ "$now" = "$(state_get meetings_settings)" ] && { ! meetings_on || [ -f "$(at "$LIVEKIT_CONFIG")" ]; }; then
		return 0
	fi
	if [ "$SERVER_CHANGED" != true ] && active "$SERVER_UNIT"; then
		step "Restarting the server for the new meetings settings"
		rm -f "$(at "$LIVEKIT_CONFIG")"
		local base
		base=$(restarts "$SERVER_UNIT")
		systemctl restart "$SERVER_UNIT" || true
		wait_server "$base" || {
			journal "$SERVER_UNIT"
			die "The server did not come up with the new meetings settings." "Its log: sudo bash $OPT/neopbx.sh logs server"
		}
	fi
	state_set meetings_settings "$now"
}

# livekit_want: what LiveKit should run, the SHA-256 of its binary and of
# livekit.yaml
livekit_want() {
	printf '%s:%s\n' "$(sha256 "$(at "$LIVEKIT_DIR/livekit-server")")" "$(sha256 "$(at "$LIVEKIT_CONFIG")")"
}

# livekit_waits: LiveKit runs, and something else waits on disk for it
livekit_waits() {
	active "$LIVEKIT_UNIT" && [ -f "$(at "$LIVEKIT_CONFIG")" ] && [ "$(state_get livekit_started)" != "$(livekit_want)" ]
}

# livekit_started WANT: notes what LiveKit was started with
livekit_started() {
	state_set livekit_started "$1"
	state_set livekit_running "$(state_get livekit_version)"
}

# renew_livekit: after the server has written the configuration, LiveKit
# runs it. A running LiveKit starts again for another binary or
# configuration only while no meeting is live; else it keeps running and
# the next update or start tries again. --force ends the meetings. The
# count and the restart are a moment apart: a meeting that starts in that
# moment ends with the restart. It fails when LiveKit does not start.
renew_livekit() {
	meetings_on || return 0
	local wait=0 want live
	until [ -f "$(at "$LIVEKIT_CONFIG")" ]; do
		[ "$wait" -lt 30 ] || {
			warn "The server wrote no $LIVEKIT_CONFIG, so $LIVEKIT_UNIT does not start. Its log: sudo bash $OPT/neopbx.sh logs server"
			return 1
		}
		sleep 1
		wait=$((wait + 1))
	done
	want=$(livekit_want)
	if ! active "$LIVEKIT_UNIT"; then
		systemctl reset-failed "$LIVEKIT_UNIT" 2>/dev/null || true
		if ! systemctl enable --now "$LIVEKIT_UNIT" >/dev/null 2>&1; then
			warn "Could not start $LIVEKIT_UNIT. Its log: journalctl -u $LIVEKIT_UNIT"
			return 1
		fi
		livekit_started "$want"
		ok "LiveKit $(state_get livekit_running) runs"
		return 0
	fi
	[ "$(state_get livekit_started)" != "$want" ] || return 0
	if ! live=$(meetings_live); then
		if [ "$FORCE" != true ]; then
			warn "LiveKit has a new binary or configuration, but the live meetings could not be counted, so it keeps running; the next update or start tries again, or start it now: --force"
			return 0
		fi
		live=""
	fi
	if [ "$live" != 0 ] && [ "$FORCE" != true ]; then
		warn "LiveKit has a new binary or configuration, but $live meeting(s) are live, so it keeps running; the next update or start replaces it, or end them now: --force"
		return 0
	fi
	[ "$live" = 0 ] || warn "Ending ${live:-the} live meeting(s): LiveKit starts again (--force)."
	if ! systemctl restart "$LIVEKIT_UNIT" >/dev/null 2>&1; then
		warn "Could not start $LIVEKIT_UNIT again. Its log: journalctl -u $LIVEKIT_UNIT"
		return 1
	fi
	livekit_started "$want"
	ok "LiveKit $(state_get livekit_running) runs the new binary and configuration"
}

# ---- Dial-in by phone: LiveKit SIP and Valkey (#2257) ----
# With NEOPBX_MEETINGS on and NEOPBX_MEETINGS_DIAL_IN on, the native
# install runs LiveKit SIP (the meeting's side of a phone caller) and
# Valkey (the bus LiveKit and LiveKit SIP talk over) as units of their own,
# from the builds install/bundled/ makes. Each is a tarball with the
# program, its licences and SOURCE. Without --from it is downloaded from
# the public package of its own on $REGISTRY by the digest this script
# pins, which is its SHA-256 (.github/workflows/native-bundled.yml
# publishes them); with --from it is checked against its .sha256 beside it
# and against that pin.
#
# Both units work like LiveKit's: a user systemd makes for each start, no
# capability (all their ports are above 1024), and the configuration the
# server writes into $DATA/meetings (0640, the server's) copied by a root
# step into the unit's runtime folder (0700, the unit's user's; gone when
# it stops). The server makes Valkey's password itself, at random, keeps
# it sealed in its database and writes it into valkey.conf, livekit.yaml
# and sip.yaml only. Valkey listens on 127.0.0.1 only, keeps nothing on
# disk and has a memory limit. A new binary or configuration replaces
# a running one only while no meeting is live, as for LiveKit.
SIP_VERSION=1.25.0
VALKEY_VERSION=9.1.4
# ghcr.io/neo-stk/neopbx-livekit-sip and neopbx-valkey,
# <version>-5e01b02eed55-linux-<arch> (install/bundled/ref.sh)
BUNDLED_SIP_AMD64="sha256:67deb8da144f7b39335286c067699189db705287c3b04abb6e23d671aa59d78e"
BUNDLED_SIP_ARM64="sha256:995f1b3a70763ca134fa1e1ab12989bfbe6bd75ae5932a6a4df6462e1febbbde"
BUNDLED_VALKEY_AMD64="sha256:8a33732a82ed43833398ad721fdb3fe3add27302b366807ff6618ebbfb5a9ea7"
BUNDLED_VALKEY_ARM64="sha256:5f3c417c7e00822c85f9de3f2027dfd8e09a4beb73ed1337ae86a704502251a2"
# Where the pinned builds are downloaded from
SIP_REPO=neo-stk/neopbx-livekit-sip
VALKEY_REPO=neo-stk/neopbx-valkey
SIP_DIR=$OPT/livekit-sip
VALKEY_DIR=$OPT/valkey
SIP_UNIT=neopbx-livekit-sip.service
VALKEY_UNIT=neopbx-valkey.service
SIP_CONFIG=$DATA/meetings/sip.yaml
VALKEY_CONFIG=$DATA/meetings/valkey.conf
SIP_RUN=neopbx-livekit-sip
VALKEY_RUN=neopbx-valkey
# Valkey takes no TCP port: its socket is in a folder of the group the
# three meetings units share, which no other user is in
BUS_GROUP=neopbx-bus
BUS_DIR=/run/neopbx-bus
BUS_SOCKET=$BUS_DIR/valkey.sock
# COPY_CONFIG copies a configuration file the server wrote into a unit's
# runtime folder (the units' root step), see copy_config_script
COPY_CONFIG=$OPT/libexec/neopbx-copy-config
# The distribution's libraries LiveKit SIP links at run time
SIP_LIBS="libopus0 libopusfile0 libsoxr0"
NEW_SIP=""
NEW_VALKEY=""

dial_in_on() { meetings_on && on_off NEOPBX_MEETINGS_DIAL_IN; }

# bundled_file sip|valkey: the tarball's name for this machine
bundled_file() {
	case "$1" in
	sip) printf 'neopbx-livekit-sip-%s-linux-%s.tar.gz\n' "$SIP_VERSION" "$(arch)" ;;
	valkey) printf 'neopbx-valkey-%s-linux-%s.tar.gz\n' "$VALKEY_VERSION" "$(arch)" ;;
	esac
}

# bundled_pin sip|valkey: the SHA-256 this script pins for this machine,
# empty while the builds are not published
bundled_pin() {
	case "$1-$(arch)" in
	sip-amd64) printf '%s\n' "$BUNDLED_SIP_AMD64" ;;
	sip-arm64) printf '%s\n' "$BUNDLED_SIP_ARM64" ;;
	valkey-amd64) printf '%s\n' "$BUNDLED_VALKEY_AMD64" ;;
	valkey-arm64) printf '%s\n' "$BUNDLED_VALKEY_ARM64" ;;
	esac
}

# bundled_ready: the builds dial-in needs are at hand: both tarballs in
# --from, or pinned to download
bundled_ready() {
	if [ -n "$FROM" ] && [ -f "$FROM/$(bundled_file sip)" ] && [ -f "$FROM/$(bundled_file valkey)" ]; then
		return 0
	fi
	[ -n "$(bundled_pin sip)" ] && [ -n "$(bundled_pin valkey)" ]
}

# bundled_get sip|valkey DIR: the tarball into DIR, checked; prints the
# folder it unpacked
bundled_get() {
	local name want got file dir=$2 inner
	file=$(bundled_file "$1")
	want=$(bundled_pin "$1")
	if [ -n "$FROM" ] && [ -f "$FROM/$file" ]; then
		[ -f "$FROM/$file.sha256" ] || die "$FROM has $file but not $file.sha256 beside it."
		cp "$FROM/$file" "$dir/$file" || die "Could not copy $FROM/$file."
		got=$(sha256sum "$dir/$file" | cut -d' ' -f1)
		[ "$got" = "$(awk '{print $1; exit}' "$FROM/$file.sha256")" ] ||
			die "$file does not match its .sha256 file. Nothing was installed." "Copy it again; it may be cut short."
		[ -z "$want" ] || [ "sha256:$got" = "$want" ] ||
			die "$file is not the build this script pins. Nothing was installed." \
				"Take the one from the same release as this script, or let it download it: no --from."
	else
		[ -n "$want" ] || die "This copy of neopbx.sh pins no build of $file to download." \
			"Put it with its .sha256 beside the build and run with --from DIR."
		case "$1" in sip) name=$SIP_REPO ;; valkey) name=$VALKEY_REPO ;; esac
		# stdout carries the folder, so the step goes to stderr
		step "Downloading $file from $REGISTRY/$name" >&2
		# registry_get checks the file against the pin
		registry_get "$name" "$want" "$dir/$file"
	fi
	case "$1" in sip) inner=livekit-sip ;; valkey) inner=valkey ;; esac
	tar -xzf "$dir/$file" -C "$dir" --no-same-owner --no-same-permissions "$inner" || die "$file could not be unpacked."
	[ -x "$dir/$inner/bin/${inner/valkey/valkey-server}" ] || die "$file holds no $inner/bin/${inner/valkey/valkey-server}."
	printf '%s\n' "$dir/$inner"
}

# get_bundled: with dial-in on, LiveKit SIP and Valkey into NEW_SIP and
# NEW_VALKEY, checked (check_meetings refused dial-in without them)
get_bundled() {
	NEW_SIP=""
	NEW_VALKEY=""
	dial_in_on || return 0
	local dir
	workdir
	dir=$WORK/bundled
	rm -rf "$dir"
	mkdir -p "$dir"
	# bundled_get has said why when it fails
	NEW_SIP=$(bundled_get sip "$dir") || exit 1
	NEW_VALKEY=$(bundled_get valkey "$dir") || exit 1
	if [ -n "$(bundled_pin sip)" ] && [ -n "$(bundled_pin valkey)" ]; then
		ok "LiveKit SIP $SIP_VERSION and Valkey $VALKEY_VERSION checked against the SHA-256 this script pins"
	else
		ok "LiveKit SIP $SIP_VERSION and Valkey $VALKEY_VERSION match the .sha256 beside them (no pin yet)"
	fi
}

# sip_libs: the distribution's libraries LiveKit SIP links, installed when
# missing
sip_libs() {
	local p missing=()
	for p in $SIP_LIBS; do
		[ "$(dpkg-query -W -f='${Status}' "$p" 2>/dev/null)" = "install ok installed" ] || missing+=("$p")
	done
	[ ${#missing[@]} -gt 0 ] || return 0
	step "Installing ${missing[*]} for LiveKit SIP"
	if ! DEBIAN_FRONTEND=noninteractive apt-get update -q >/dev/null 2>&1 ||
		! DEBIAN_FRONTEND=noninteractive apt-get install -y -q --no-install-recommends "${missing[@]}" >/dev/null 2>&1; then
		die "Could not install ${missing[*]}, which LiveKit SIP needs." "Install them: apt-get install ${missing[*]}"
	fi
}

# install_bundled_dir NEW TO STATE VERSION: the unpacked folder in place,
# root's, when its program differs from the one there
install_bundled_dir() {
	local to
	to=$(at "$2")
	if [ -d "$to" ] && diff -rq "$1" "$to" >/dev/null 2>&1; then
		return 0
	fi
	rm -rf "$to.new"
	cp -R "$1" "$to.new"
	chown -R root:root "$to.new" 2>/dev/null || true
	chmod -R u=rwX,go=rX "$to.new"
	rm -rf "$to"
	mv "$to.new" "$to"
	state_set "$3" "$4"
}

# copy_config_script prints the step the meetings units run as root
# before each start: it copies a configuration file the server wrote into
# the unit's runtime folder, which systemd has just made (0700, the unit's
# user's). The file must be a plain file of the server's user, not a link
# or anything else, and it is read as that user, never as root: a link the
# server's user puts there in the moment between the check and the read
# reaches nothing the server's user could not read anyway. A FIFO in its
# place ends the read after five seconds.
copy_config_script() {
	cat <<'EOF'
#!/bin/sh
# Written by neopbx.sh. Copies SRC, the server's configuration file for a
# meetings unit, to DST in the unit's runtime folder, reading it as OWNER.
#   neopbx-copy-config SRC DST OWNER
set -eu
src=$1 dst=$2 owner=$3
if [ ! -f "$src" ] || [ -L "$src" ]; then
	echo "neopbx-copy-config: $src is not a plain file; the meetings unit does not start" >&2
	exit 1
fi
if [ "$(stat -c %U "$src")" != "$owner" ]; then
	echo "neopbx-copy-config: $src is not $owner's; the meetings unit does not start" >&2
	exit 1
fi
umask 077
if [ "$(id -u)" = 0 ]; then
	setpriv --reuid="$owner" --regid="$owner" --clear-groups timeout 5 cat -- "$src" >"$dst.new"
else
	timeout 5 cat -- "$src" >"$dst.new"
fi
chmod 0644 "$dst.new"
mv -f "$dst.new" "$dst"
EOF
}

# bundled_unit DESCRIPTION RUN CONFIG FILE EXEC AFTER WANTS EXTRA: a unit
# of LiveKit's kind for LiveKit SIP or Valkey; EXTRA holds the unit's own
# lines (its group, its network)
bundled_unit() {
	cat <<EOF
# Written by neopbx.sh $VERSION; an update writes it again.
# docs/meetings.md describes the unit.
[Unit]
Description=$1
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/meetings.md
After=network-online.target $SERVER_UNIT $6
Wants=network-online.target $7

[Service]
Type=simple
# A user of its own for each start: it reaches neither the server's data
# nor its settings. The step with "+" runs as root, outside the sandbox,
# and copies the configuration the server writes into the unit's runtime
# folder (0700, the unit's user's; gone when it stops).
DynamicUser=yes
RuntimeDirectory=$2
RuntimeDirectoryMode=0700
WorkingDirectory=%t/$2
ExecStartPre=+$COPY_CONFIG $3 %t/$2/$4 $SERVER_USER
ExecStart=$5
$8
Restart=on-failure
RestartSec=5
TimeoutStopSec=20
UMask=0077
MemoryMax=512M
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
ProtectProc=invisible
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
SystemCallFilter=@system-service
CapabilityBoundingSet=

[Install]
WantedBy=multi-user.target
EOF
}

# valkey_unit: Valkey on its socket alone, in the bus group's folder, which
# the step as root makes (0770, root and the bus group) and the stop
# removes; no network at all
valkey_unit() {
	bundled_unit "NeoPBX meetings bus (Valkey)" "$VALKEY_RUN" "$VALKEY_CONFIG" valkey.conf \
		"$VALKEY_DIR/bin/valkey-server %t/$VALKEY_RUN/valkey.conf" "" "" \
		"Group=$BUS_GROUP
ExecStartPre=+/usr/bin/install -d -m 0770 -o root -g $BUS_GROUP $BUS_DIR
ExecStopPost=+/bin/rm -rf $BUS_DIR
RestrictAddressFamilies=AF_UNIX
IPAddressDeny=any"
}

# sip_unit: LiveKit SIP reaches the bus through the bus group, and the
# network on the loopback only: it opens each call's RTP socket on every
# address, and systemd keeps every other address out
sip_unit() {
	bundled_unit "NeoPBX meetings by phone (LiveKit SIP)" "$SIP_RUN" "$SIP_CONFIG" sip.yaml \
		"$SIP_DIR/bin/livekit-sip --config=%t/$SIP_RUN/sip.yaml" "$VALKEY_UNIT $LIVEKIT_UNIT" "$VALKEY_UNIT" \
		"SupplementaryGroups=$BUS_GROUP
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
IPAddressDeny=any
IPAddressAllow=localhost"
}

# remove_bundled_unit UNIT DIR: the unit, its program and its notes go
remove_bundled_unit() {
	if [ -f "$(at "$UNIT_DIR/$1")" ]; then
		systemctl disable --now "$1" >/dev/null 2>&1 || true
		systemctl reset-failed "$1" 2>/dev/null || true
		rm -f "$(at "$UNIT_DIR/$1")"
		REMOVED_UNITS=true
	fi
	rm -rf "$(at "$2")"
}

# write_bundled: with dial-in on, the units and their programs; without,
# neither (check_meetings has held this back while meetings are live)
write_bundled() {
	if ! dial_in_on; then
		REMOVED_UNITS=false
		remove_bundled_unit "$SIP_UNIT" "$SIP_DIR"
		remove_bundled_unit "$VALKEY_UNIT" "$VALKEY_DIR"
		if [ "$REMOVED_UNITS" = true ]; then
			reload_units
			ok "Dial-in by phone is off: $SIP_UNIT and $VALKEY_UNIT are removed"
		fi
		local key
		for key in sip_started sip_running sip_version valkey_started valkey_running valkey_version; do
			state_set "$key" ""
		done
		return 0
	fi
	sip_libs
	if ! getent group "$BUS_GROUP" >/dev/null; then
		groupadd --system "$BUS_GROUP"
		made group "$BUS_GROUP"
	fi
	install_bundled_dir "$NEW_VALKEY" "$VALKEY_DIR" valkey_version "$VALKEY_VERSION"
	install_bundled_dir "$NEW_SIP" "$SIP_DIR" sip_version "$SIP_VERSION"
	"$(at "$SIP_DIR/bin/livekit-sip")" --help >/dev/null 2>&1 ||
		die "LiveKit SIP does not start on this system: $("$(at "$SIP_DIR/bin/livekit-sip")" --help 2>&1 | tail -n 1)"
	valkey_unit | write_file "$UNIT_DIR/$VALKEY_UNIT" 0644
	sip_unit | write_file "$UNIT_DIR/$SIP_UNIT" 0644
	reload_units
}

# bundled_want DIR PROGRAM CONFIG: what a unit should run, the SHA-256 of
# its program and of its configuration
bundled_want() {
	printf '%s:%s\n' "$(sha256 "$(at "$1/bin/$2")")" "$(sha256 "$(at "$3")")"
}

# bundled_waits: LiveKit SIP or Valkey runs, and something else waits on
# disk for it
bundled_waits() {
	{ active "$VALKEY_UNIT" && [ "$(state_get valkey_started)" != "$(bundled_want "$VALKEY_DIR" valkey-server "$VALKEY_CONFIG")" ]; } ||
		{ active "$SIP_UNIT" && [ "$(state_get sip_started)" != "$(bundled_want "$SIP_DIR" livekit-sip "$SIP_CONFIG")" ]; }
}

# renew_bundled NAME UNIT DIR PROGRAM CONFIG KEY: after the server has
# written the configuration, the unit runs it; a running one starts again
# for another program or configuration only while no meeting is live, as
# renew_livekit does. It fails when the unit does not start.
renew_bundled() {
	local name=$1 unit=$2 dir=$3 program=$4 config=$5 key=$6 wait=0 want live
	until [ -f "$(at "$config")" ]; do
		[ "$wait" -lt 30 ] || {
			warn "The server wrote no $config, so $unit does not start. Its log: sudo bash $OPT/neopbx.sh logs server"
			return 1
		}
		sleep 1
		wait=$((wait + 1))
	done
	want=$(bundled_want "$dir" "$program" "$config")
	if ! active "$unit"; then
		systemctl reset-failed "$unit" 2>/dev/null || true
		if ! systemctl enable --now "$unit" >/dev/null 2>&1; then
			warn "Could not start $unit. Its log: journalctl -u $unit"
			return 1
		fi
		state_set "${key}_started" "$want"
		state_set "${key}_running" "$(state_get "${key}_version")"
		ok "$name $(state_get "${key}_running") runs"
		return 0
	fi
	[ "$(state_get "${key}_started")" != "$want" ] || return 0
	if ! live=$(meetings_live); then
		if [ "$FORCE" != true ]; then
			warn "$name has a new program or configuration, but the live meetings could not be counted, so it keeps running; the next update or start tries again, or start it now: --force"
			return 0
		fi
		live=""
	fi
	if [ "$live" != 0 ] && [ "$FORCE" != true ]; then
		warn "$name has a new program or configuration, but $live meeting(s) are live, so it keeps running; the next update or start replaces it, or end them now: --force"
		return 0
	fi
	[ "$live" = 0 ] || warn "Ending ${live:-the} live meeting(s): $name starts again (--force)."
	if ! systemctl restart "$unit" >/dev/null 2>&1; then
		warn "Could not start $unit again. Its log: journalctl -u $unit"
		return 1
	fi
	state_set "${key}_started" "$want"
	state_set "${key}_running" "$(state_get "${key}_version")"
	ok "$name $(state_get "${key}_running") runs the new program and configuration"
}

# renew_meetings: Valkey first (LiveKit's configuration names it with
# dial-in on), then LiveKit, then LiveKit SIP; it fails at the first unit
# that does not start
renew_meetings() {
	meetings_on || return 0
	if dial_in_on; then
		renew_bundled Valkey "$VALKEY_UNIT" "$VALKEY_DIR" valkey-server "$VALKEY_CONFIG" valkey || return 1
	fi
	renew_livekit || return 1
	if dial_in_on; then
		renew_bundled "LiveKit SIP" "$SIP_UNIT" "$SIP_DIR" livekit-sip "$SIP_CONFIG" sip || return 1
	fi
}

# meetings_units: the units of the meetings that run here
meetings_units() {
	printf '%s\n' "$LIVEKIT_UNIT"
	if dial_in_on; then
		printf '%s\n' "$VALKEY_UNIT" "$SIP_UNIT"
	fi
}

# asterisk_unit prints neopbx-asterisk.service. It starts Asterisk through
# the tarball's launcher, which sets the bundled OpenSSL's variables, and
# keeps it running whatever the server does: no dependency on the server.
# Without asterisk.conf, which the server writes on its first start, the
# start fails at once.
asterisk_unit() {
	cat <<EOF
# Written by neopbx.sh $VERSION; an update writes it again.
# Asterisk's configuration is written by the NeoPBX server into $AST_ETC.
[Unit]
Description=Asterisk for NeoPBX
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/install.md
After=network-online.target
Wants=network-online.target
AssertPathExists=$AST_ETC/asterisk.conf

[Service]
Type=simple
User=$ASTERISK_USER
Group=$ASTERISK_USER
Environment=TZ=UTC
# An update or a rollback that a power cut ended between two renames: the build
# that was in place comes back (put_right_asterisk does the same)
ExecStartPre=-+/bin/sh -c '[ -d $OPT/asterisk ] || mv -T $OPT/asterisk.swap $OPT/asterisk || mv -T $OPT/asterisk.prev $OPT/asterisk'
ExecStart=$OPT/asterisk/sbin/asterisk -f -n -C $AST_ETC/asterisk.conf
WorkingDirectory=$AST_LIB
RuntimeDirectory=asterisk
RuntimeDirectoryMode=0750
# Asterisk keeps running when the server stops; the failsafe dialplan
# carries emergency and inbound calls then
Restart=always
RestartSec=2
# Asterisk waits up to ten seconds for ARI's task processor on the way down
TimeoutStopSec=30
LimitNOFILE=65536
UMask=0027
ReadWritePaths=$AST_LIB $AST_SPOOL $AST_LOG $AST_CACHE
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
SystemCallArchitectures=native
SystemCallFilter=@system-service
CapabilityBoundingSet=
# Asterisk logs to its output, the journal, which keeps at most 10 % of
# the file system. A SIP flood makes it log a line or two per packet:
# beyond 1000 lines a minute the journal drops its lines and says how many
# it dropped, so a flood cannot push the rest of the journal out.
StandardOutput=journal
StandardError=journal
LogRateLimitIntervalSec=60s
LogRateLimitBurst=1000

[Install]
WantedBy=multi-user.target
EOF
}

# logrotate_conf prints the rotation of Asterisk's own log files, which
# exist only with NEOPBX_ASTERISK_LOG_FILES on. Both programs' output goes
# to the journal, which rotates itself.
logrotate_conf() {
	cat <<EOF
# Written by neopbx.sh $VERSION
$AST_LOG/messages.log $AST_LOG/security.log {
	su $ASTERISK_USER $ASTERISK_USER
	weekly
	rotate 8
	maxsize 50M
	missingok
	notifempty
	compress
	delaycompress
	sharedscripts
	postrotate
		$OPT/asterisk/sbin/asterisk -C $AST_ETC/asterisk.conf -rx 'logger reload' >/dev/null 2>&1 || true
	endscript
}
EOF
}

# logrotate_service_unit and logrotate_timer_unit print the rotation of
# Asterisk's log files every 15 minutes, so maxsize holds within a quarter
# of an hour and not only at the system's daily logrotate run. Without the
# files (the default) the run is skipped.
logrotate_service_unit() {
	cat <<EOF
# Written by neopbx.sh $VERSION; an update writes it again.
[Unit]
Description=Rotate Asterisk's log files for NeoPBX
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/install.md
ConditionPathExistsGlob=$AST_LOG/*.log
ConditionFileIsExecutable=/usr/sbin/logrotate

[Service]
Type=oneshot
ExecStart=/usr/sbin/logrotate --state $LOGROTATE_STATE $LOGROTATE
Nice=19
IOSchedulingClass=idle
EOF
}

logrotate_timer_unit() {
	cat <<EOF
# Written by neopbx.sh $VERSION; an update writes it again.
[Unit]
Description=Rotate Asterisk's log files for NeoPBX every 15 minutes
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/install.md

[Timer]
OnCalendar=*:0/15
Unit=$LOGROTATE_SERVICE

[Install]
WantedBy=timers.target
EOF
}

# update_path_unit prints neopbx-update.path: it starts the update service
# when the server writes a request
update_path_unit() {
	cat <<EOF
# Written by neopbx.sh $VERSION; an update writes it again.
[Unit]
Description=Install a NeoPBX release the console asked for
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/updates.md

[Path]
PathExists=$DATA/updates/request.json
Unit=$UPDATE_SERVICE

[Install]
WantedBy=multi-user.target
EOF
}

# update_service_unit prints neopbx-update.service: as root, the installed
# binary checks the release's signature itself, swaps the binary, restarts
# the server and puts the old binary back when the new one does not answer
update_service_unit() {
	cat <<EOF
# Written by neopbx.sh $VERSION; an update writes it again.
[Unit]
Description=Install a NeoPBX release the console asked for
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/updates.md

[Service]
Type=oneshot
Environment=NEOPBX_ENV_FILE=$ENV_FILE
Environment=NEOPBX_INSTALL_KIND=native
ExecStart=$OPT/bin/neopbx-server update install --request --systemd-unit $SERVER_UNIT --sip-keeper-unit $KEEPER_UNIT
TimeoutStartSec=20min
EOF
}

# cli_wrapper prints the command neopbx on the PATH: the server binary as
# the command line. "neopbx local ..." runs the server's own commands with
# its settings file, as the server's user, so the files they write keep
# their owner.
cli_wrapper() {
	cat <<EOF
#!/bin/sh
# NeoPBX's command line, written by neopbx.sh $VERSION. docs/cli.md describes it.
if [ "\${1:-}" = local ]; then
	NEOPBX_ENV_FILE=\${NEOPBX_ENV_FILE:-$ENV_FILE}
	export NEOPBX_ENV_FILE
	if [ "\$(id -u)" = 0 ]; then
		exec setpriv --reuid=$SERVER_USER --regid=$SERVER_USER --init-groups -- $OPT/bin/neopbx "\$@"
	fi
fi
exec $OPT/bin/neopbx "\$@"
EOF
}

# realnet_service_unit prints neopbx-realnet.service: one run of the
# real-network smoke test as the server's user, with the server's settings
# file, which may write only its own folder in the data folder.
realnet_service_unit() {
	cat <<EOF
# Written by neopbx.sh $VERSION (realnet-timer on); realnet-timer off removes it.
# docs/real-network-test.md describes the test.
[Unit]
Description=NeoPBX real-network smoke test
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/real-network-test.md
After=$SERVER_UNIT $ASTERISK_UNIT

[Service]
Type=oneshot
User=$SERVER_USER
Group=$SERVER_USER
Environment=NEOPBX_ENV_FILE=$ENV_FILE
ExecStart=$OPT/bin/neopbx-server realnet run
TimeoutStartSec=20min
UMask=0077
ReadWritePaths=$DATA/realnet
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
SystemCallArchitectures=native
SystemCallFilter=@system-service
CapabilityBoundingSet=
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

# realnet_local ARGS...: the server binary's realnet command as the
# server's user with its settings file
realnet_local() {
	runuser -u "$SERVER_USER" -- env NEOPBX_ENV_FILE="$ENV_FILE" "$(at "$OPT")/bin/neopbx-server" realnet "$@"
}

cmd_realnet_timer() {
	need_root
	need_systemd
	installed || die "NeoPBX is not installed natively on this machine."
	case "$REALNET_ACTION" in
	on)
		[ -f "$(at "$DATA/realnet/settings.json")" ] ||
			die "There is no $DATA/realnet/settings.json yet." "docs/real-network-test.md says how a setup job writes it."
		realnet_local status >/dev/null || die "The settings do not read; see the line above." \
			"Check them: sudo -u $SERVER_USER NEOPBX_ENV_FILE=$ENV_FILE $OPT/bin/neopbx-server realnet run --dry-run"
		realnet_service_unit | write_file "$UNIT_DIR/$REALNET_SERVICE" 0644
		realnet_timer_unit | write_file "$UNIT_DIR/$REALNET_TIMER" 0644
		systemctl daemon-reload
		systemctl enable --now "$REALNET_TIMER" >/dev/null
		ok "The real-network smoke test runs every night. Once by hand: systemctl start $REALNET_SERVICE"
		;;
	off)
		systemctl disable --now "$REALNET_TIMER" >/dev/null 2>&1 || true
		rm -f "$(at "$UNIT_DIR/$REALNET_TIMER")" "$(at "$UNIT_DIR/$REALNET_SERVICE")"
		systemctl daemon-reload
		ok "The real-network smoke test no longer runs by itself. Its settings and results stay in $DATA/realnet."
		;;
	status)
		if systemctl is-enabled --quiet "$REALNET_TIMER" 2>/dev/null; then
			systemctl list-timers "$REALNET_TIMER" --no-pager || true
		else
			say "The nightly run is off (realnet-timer on switches it on)."
		fi
		if [ -f "$(at "$DATA/realnet/settings.json")" ]; then
			realnet_local status || true
		fi
		;;
	esac
}

# reload_units has systemd read the changed units. An error of systemd's must
# not end an update half-way: what does not start is noticed by the checks after
# it, which go back to the version before (#3190)
reload_units() {
	systemctl daemon-reload || warn "systemd could not read the changed units: systemctl daemon-reload says why."
}

# write_system_files: units, rotation, the command line, and systemd told
write_system_files() {
	if sip_firewall_wanted && ! command -v nft >/dev/null 2>&1; then
		warn "The firewall helper needs nft: install nftables (apt-get install nftables). Until then Asterisk rejects blocked SIP addresses (docs/security.md)."
	fi
	if [ ! -x "$(at /usr/sbin/logrotate)" ] && on_off NEOPBX_ASTERISK_LOG_FILES; then
		warn "NEOPBX_ASTERISK_LOG_FILES is on and logrotate is missing, so the files in $AST_LOG grow without end. Install it: apt-get install logrotate"
	fi
	# The server looks for the helper when it starts, so a running server
	# starts again when the helper comes or goes
	local had_helper=false changed=false
	[ -f "$(at "$UNIT_DIR/$FIREWALL_UNIT")" ] && had_helper=true
	if sip_firewall_wanted; then
		firewall_unit | write_file "$UNIT_DIR/$FIREWALL_UNIT" 0644
		[ "$had_helper" = true ] || changed=true
	else
		remove_firewall
		[ "$had_helper" = false ] || changed=true
	fi
	server_unit | write_file "$UNIT_DIR/$SERVER_UNIT" 0644
	asterisk_unit | write_file "$UNIT_DIR/$ASTERISK_UNIT" 0644
	keeper_unit | write_file "$UNIT_DIR/$KEEPER_UNIT" 0644
	keeper_unit b | write_file "$UNIT_DIR/$KEEPER_UNIT_B" 0644
	logrotate_conf | write_file "$LOGROTATE" 0644
	logrotate_service_unit | write_file "$UNIT_DIR/$LOGROTATE_SERVICE" 0644
	logrotate_timer_unit | write_file "$UNIT_DIR/$LOGROTATE_TIMER" 0644
	update_path_unit | write_file "$UNIT_DIR/$UPDATE_PATH" 0644
	update_service_unit | write_file "$UNIT_DIR/$UPDATE_SERVICE" 0644
	cli_wrapper | write_file "$CLI" 0755
	install -d -m 0755 "$(at "${COPY_CONFIG%/*}")"
	copy_config_script | write_file "$COPY_CONFIG" 0755
	reload_units
	systemctl enable --now "$LOGROTATE_TIMER" >/dev/null 2>&1 || warn "Could not start $LOGROTATE_TIMER."
	systemctl enable --now "$UPDATE_PATH" >/dev/null 2>&1 || warn "Could not start $UPDATE_PATH."
	if sip_firewall_wanted; then
		# Started again, so it runs this release's binary
		{ systemctl enable "$FIREWALL_UNIT" >/dev/null 2>&1 && systemctl restart "$FIREWALL_UNIT" >/dev/null 2>&1; } ||
			warn "Could not start $FIREWALL_UNIT."
	fi
	if [ "$changed" = true ]; then
		systemctl try-restart "$SERVER_UNIT" >/dev/null 2>&1 || warn "Could not start $SERVER_UNIT again."
	fi
	ok "Wrote $UNIT_DIR/$SERVER_UNIT, $UNIT_DIR/$ASTERISK_UNIT, the SIP keeper's two units, $LOGROTATE with its timer, and $CLI"
}

# stage_server BIN: BIN and a copy of the server binary that runs, beside it, so
# that install_server only renames. It fails when they do not fit.
stage_server() {
	local bin
	bin=$(at "$OPT/bin/neopbx-server")
	mkdir -p "$(dirname "$bin")"
	chmod 0755 "$(dirname "$bin")"
	if cp "$1" "$bin.new" && chmod 0755 "$bin.new" && { [ ! -f "$bin" ] || cp -p "$bin" "$bin.prev.tmp"; }; then
		return 0
	fi
	unstage_server
	return 1
}

# unstage_server: what stage_server put beside goes
unstage_server() {
	local bin
	bin=$(at "$OPT/bin/neopbx-server")
	rm -f "$bin.new" "$bin.prev.tmp"
}

# install_server: the binary stage_server put beside becomes the server binary;
# the one before stays as neopbx-server.prev
install_server() {
	local bin
	bin=$(at "$OPT/bin/neopbx-server")
	if [ -f "$bin" ]; then
		# The one before that comes back when this update fails, so the
		# copy of its database still has its server (rollback_server)
		rm -f "$bin.older"
		[ ! -f "$bin.prev" ] || ln "$bin.prev" "$bin.older"
		mv -f "$bin.prev.tmp" "$bin.prev"
	fi
	mv -f "$bin.new" "$bin"
	ln -sfn neopbx-server "$(at "$OPT/bin/neopbx")"
	state_set server_version "$(binary_version "$bin" || echo unknown)" server_sha256 "$(sha256 "$bin")"
}

# unpack_asterisk TARBALL: the tree into $OPT/asterisk.new, checked that
# its launcher starts
unpack_asterisk() {
	local new stage
	new=$(at "$OPT/asterisk.new")
	stage=$(at "$OPT/.unpack")
	rm -rf "$new" "$stage"
	mkdir -p "$stage"
	if ! tar -xzf "$1" -C "$stage" --no-same-owner; then
		rm -rf "$stage"
		die "Asterisk's build $1 could not be unpacked into $OPT: $(free_bytes "$(at "$OPT")") bytes free there. The Asterisk that is there stays." \
			"Free some disk space (df -h $OPT) and run this again."
	fi
	mv "$stage/opt/neopbx/asterisk" "$new"
	rm -rf "$stage"
	chown -R root:root "$new"
	chmod -R go-w "$new"
	local out
	out=$(timeout 20 "$new/sbin/asterisk" -V 2>&1) || {
		rm -rf "$new"
		die "The Asterisk of $1 does not start on this system: $out"
	}
	# Which build it is, for put_right_asterisk
	mkdir -p "$new/share/neopbx"
	sha256 "$1" >"$new/share/neopbx/tarball.sha256"
	say "    $out"
}

# tree_ref DIR: the recipe ref of an installed Asterisk
tree_ref() { sed -n 's/^recipe_ref=//p' "$1/share/neopbx/buildinfo.txt" 2>/dev/null || true; }

# tree_sha DIR: the SHA-256 of the tarball an installed Asterisk came from,
# empty for one that 1.4.0 or older put there
tree_sha() { cat "$1/share/neopbx/tarball.sha256" 2>/dev/null || true; }

# swap_asterisk TARBALL: the unpacked tree in place; the one before stays
# as asterisk.prev, and going back from this server puts it back too (#823)
swap_asterisk() {
	local dir was="" from=""
	dir=$(at "$OPT/asterisk")
	if [ -d "$dir" ]; then
		was=$(state_get asterisk_sha256)
		from=${NEW_SERVER_VERSION:-}
		# Gone at once, not half: a cut leaves no broken tree to go back to
		rm -rf "$dir.failed"
		[ ! -d "$dir.prev" ] || mv -T "$dir.prev" "$dir.failed"
		rm -rf "$dir.failed"
		mv -T "$dir" "$dir.prev"
	fi
	mv -T "$dir.new" "$dir"
	state_set asterisk_ref "$(tarball_ref "$1")" asterisk_sha256 "$(sha256 "$1")" asterisk_prev_sha256 "$was" \
		asterisk_changed_by "$from"
}

# put_right_asterisk: finishes what a cut left between the renames of an update
# or a rollback. The build that was in place comes back when none is, and the
# state says which one is there.
put_right_asterisk() {
	local dir f have was sha
	dir=$(at "$OPT/asterisk")
	for f in "$dir.swap" "$dir.prev"; do
		if [ ! -d "$dir" ] && [ -d "$f" ]; then
			mv -T "$f" "$dir"
			ok "Put back $dir, which a cut had left as $(basename "$f")"
		fi
	done
	[ -d "$dir" ] || return 0
	if [ -d "$dir.swap" ] && [ ! -d "$dir.prev" ]; then
		mv -T "$dir.swap" "$dir.prev"
	fi
	rm -rf "$dir.swap" "$dir.failed"
	sha=$(state_get asterisk_sha256)
	have=$(tree_sha "$dir")
	was=$(tree_sha "$dir.prev")
	if [ -n "$have" ]; then
		[ "$have" != "$sha" ] || return 0
	elif [ "$(tree_ref "$dir")" = "$(state_get asterisk_ref)" ] && { [ -z "$was" ] || [ "$was" != "$sha" ]; }; then
		return 0
	fi
	# The trees changed places and the state does not say so yet. The server had
	# changed before them, so going back from it changes them again
	f=""
	[ ! -d "$dir.prev" ] || f=$(binary_version "$(at "$OPT/bin/neopbx-server")" || true)
	state_set asterisk_ref "$(tree_ref "$dir")" asterisk_sha256 "${have:-$(state_get asterisk_prev_sha256)}" \
		asterisk_prev_sha256 "${was:-$sha}" asterisk_changed_by "$f"
}

# ---- Running state ----

active() {
	systemctl is-active --quiet "$1"
}

main_pid() {
	systemctl show -p MainPID --value "$1" 2>/dev/null || echo 0
}

restarts() {
	systemctl show -p NRestarts --value "$1" 2>/dev/null || echo 0
}

server_port() {
	env_get NEOPBX_PORT 3376
}

# api PATH: GET from the server on the loopback address
api() {
	curl -fsS --max-time 5 "http://127.0.0.1:$(server_port)$1"
}

# ast COMMAND: one command on Asterisk's control socket
ast() {
	timeout 10 "$(at "$OPT/asterisk/sbin/asterisk")" -C "$AST_ETC/asterisk.conf" -rx "$1" 2>/dev/null
}

asterisk_up() {
	grep -q 'fully booted' <<<"$(ast 'core waitfullybooted')"
}

# active_calls: the calls Asterisk has up. It fails when Asterisk runs but
# does not say: callers must then assume calls are up, never none.
active_calls() {
	local out n
	out=$(ast 'core show calls') || return 1
	n=$(sed -n 's/^\([0-9][0-9]*\) active call.*/\1/p' <<<"$out" | head -n 1)
	[ -n "$n" ] || return 1
	echo "$n"
}

# server_healthy: the server answers GET /api/health and has written
# Asterisk's configuration
server_healthy() {
	api /api/health >/dev/null 2>&1 && [ -f "$(at "$AST_ETC/asterisk.conf")" ]
}

# wait_server [OLD_RESTARTS]: until the server is healthy. It fails (and
# returns 1) after the timeout, or at once when the unit restarted three
# times: a server that cannot start does not get better.
wait_server() {
	local deadline=$((SECONDS + HEALTH_TIMEOUT + ${WAIT_MORE:-0})) base=${1:-$(restarts "$SERVER_UNIT")}
	while :; do
		if active "$SERVER_UNIT" && server_healthy; then
			ok "The server is up"
			return 0
		fi
		if [ "$(($(restarts "$SERVER_UNIT") - base))" -ge 3 ]; then
			warn "The server stopped three times since it was started."
			return 1
		fi
		if [ "$SECONDS" -ge "$deadline" ]; then
			warn "The server is not up after $((HEALTH_TIMEOUT + ${WAIT_MORE:-0})) seconds."
			return 1
		fi
		sleep 1
	done
}

# wait_asterisk: until Asterisk answers on its control socket, fully booted
wait_asterisk() {
	local deadline=$((SECONDS + HEALTH_TIMEOUT))
	while :; do
		if active "$ASTERISK_UNIT" && asterisk_up; then
			ok "Asterisk is up"
			return 0
		fi
		if [ "$SECONDS" -ge "$deadline" ]; then
			warn "Asterisk is not up after $HEALTH_TIMEOUT seconds."
			return 1
		fi
		sleep 1
	done
}

# journal UNIT: its last lines, indented, for an error
journal() {
	journalctl -u "$1" -n 40 --no-pager 2>/dev/null | sed 's/^/  | /' >&2 || true
}

# wait_link waits a little for the server's link to Asterisk and says how it is
wait_link() {
	local _ health=""
	for _ in $(seq 1 30); do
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

# lan_address: the host's address on its own network: its first address,
# else the address of the route out
lan_address() {
	local host
	host=$(hostname -I 2>/dev/null | awk '{print $1}')
	if [ -z "$host" ]; then
		# A lookup only, nothing is sent
		host=$(ip -o route get 192.0.2.1 2>/dev/null | sed -n 's/.* src \([^ ]*\).*/\1/p')
	fi
	printf '%s\n' "$host"
}

# console_url: the address people open. With NEOPBX_HTTPS the public host
# name or the external address; plain HTTP is for this network, so the LAN
# address, never the external one, whose port the docs keep closed to the
# internet (#155)
console_url() {
	local host port
	if https_on; then
		host=$(env_get NEOPBX_EXTERNAL_ADDRESS)
		[ -n "$host" ] || host=$(lan_address)
		host=$(env_get NEOPBX_PUBLIC_HOST "$host")
		case "$host" in *:*) host="[$host]" ;; esac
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

# ---- Checks before an install ----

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
	local port sip tls ari rtp_start rtp_end busy=() ports=()
	mapfile -t ports < <(server_ports)
	port=${ports[*]}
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
	for p in "${ports[@]}" "$sip" "$tls" "$ari"; do
		grep -qx "$p" <<<"$tcp" && busy+=("TCP $p")
	done
	grep -qx "$sip" <<<"$udp" && busy+=("UDP $sip")
	while read -r p; do
		[ -n "$p" ] || continue
		if [ "$p" -ge "$rtp_start" ] && [ "$p" -le "$rtp_end" ]; then
			busy+=("UDP $p")
		fi
	done <<<"$udp"
	if [ ${#busy[@]} -gt 0 ]; then
		local named=() b
		for b in "${busy[@]}"; do
			# shellcheck disable=SC2086
			named+=("$b$(port_holder $b)")
		done
		local web=""
		if https_on; then
			for b in "${busy[@]}"; do
				case $b in "TCP $(env_get NEOPBX_HTTPS_PORT 443)" | "TCP $(env_get NEOPBX_HTTP_PORT 80)") web=yes ;; esac
			done
		fi
		if [ -n "$web" ]; then
			die "Another program uses ports NeoPBX needs: ${named[*]}." \
				"See which: ss -ltnup" \
				"Free the port, or keep that web server: set NEOPBX_HTTPS=off in $ENV_FILE and let it proxy to port 3376 (docs/install.md#https), or move NEOPBX_HTTPS_PORT and NEOPBX_HTTP_PORT; then run the install again."
		fi
		die "Another program uses ports NeoPBX needs: ${named[*]}." \
			"See which: ss -ltnup" \
			"Or give NeoPBX other ports in $ENV_FILE and run the install again."
	fi
	ok "Ports free: TCP $port, $sip, $tls, $ari (loopback); UDP $sip, $rtp_start-$rtp_end"
	check_meeting_ports
}

# check_foreign_asterisk refuses an Asterisk configuration NeoPBX did not
# write: the server would write over it
check_foreign_asterisk() {
	local conf
	conf=$(at "$AST_ETC/asterisk.conf")
	if [ -f "$conf" ] && ! grep -q 'Written by NeoPBX' "$conf"; then
		die "$AST_ETC holds an Asterisk configuration NeoPBX did not write, which the server would replace." \
			"Remove the other Asterisk and move $AST_ETC away, then run the install again."
	fi
	if [ -f "$(at /etc/systemd/system/asterisk.service)" ] || [ -f "$(at /lib/systemd/system/asterisk.service)" ]; then
		die "Another Asterisk is installed (asterisk.service). NeoPBX brings its own." \
			"Remove it first: apt-get purge asterisk"
	fi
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
		code=$(tr -d '[:space:]' <"$(at "$(setup_code_file)")")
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
	# The data folder is the server's: its account writes the file, so a
	# link the server put there leads root nowhere (#135)
	printf '%s\n' \
		"NeoPBX's first owner account, made by neopbx.sh on $(date -u +%Y-%m-%dT%H:%M:%SZ)." \
		"Sign in and change the password: the server deletes this file then." \
		"" \
		"User name: $OWNER" \
		"Password:  $password" | write_as_server "$(at "$DATA/$FIRST_PASSWORD_FILE")"
	drop_setup_code
	ok "Made the owner account $OWNER; its password is in $DATA/$FIRST_PASSWORD_FILE"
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

# audio_ports_note: audio_ports_warn with the server's answer from its
# database
audio_ports_note() {
	local out
	[ -x "$(at "$OPT/bin/neopbx-server")" ] || return 0
	out=$(runuser -u "$SERVER_USER" -- env NEOPBX_ENV_FILE="$ENV_FILE" "$(at "$OPT/bin/neopbx-server")" audio-ports </dev/null 2>/dev/null) || return 0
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
	# What the running server asks for, not what the settings file says: a
	# change there acts only once the server restarts
	if grep -q '"setup_code_required":true' <<<"$state" && make_setup_code; then
		warn "The server has no owner account yet. Make it on the console's first-run page, $(console_url), with the setup code: sudo cat $(setup_code_file)"
		return 0
	fi
	warn "The server has no owner account yet, and whoever reaches port $(server_port) first can make it. Make it now on the console's first-run page: $(console_url)" \
		"Set NEOPBX_SETUP_CODE_FILE=/etc/neopbx/setup-code in $ENV_FILE and restart the server to make the page ask for a code."
}

# as_server COMMAND...: runs the command as the server's account, for the
# files of its data folder: root never writes there by name, where the
# server could have put a link (#135)
as_server() {
	setpriv --reuid="$(id -u "$SERVER_USER")" --regid="$(id -g "$SERVER_USER")" --clear-groups "$@"
}

# write_as_server FILE: standard input into FILE, as the server's account,
# mode 0600 before anything goes in, through a new file and a rename
write_as_server() {
	# shellcheck disable=SC2016 # the variables are the inner shell's
	as_server sh -c 'umask 077; rm -f "$1.tmp"; : >"$1.tmp" && chmod 0600 "$1.tmp" && cat >"$1.tmp" && mv -f "$1.tmp" "$1"' sh "$1"
}

# The first-run setup's code (#135), as the VM image makes it: 8 letters
# and digits that cannot be mixed up, in two groups
SETUP_CODE_ALPHABET=ACDEFGHJKMNPQRTUVWXY34679

# setup_code_file: the file NEOPBX_SETUP_CODE_FILE names, "" without it
setup_code_file() {
	env_get NEOPBX_SETUP_CODE_FILE
}

# make_setup_code: the code file, written when it is missing (root and the
# server's group may read it). Fails without NEOPBX_SETUP_CODE_FILE.
make_setup_code() {
	local file code="" byte n=${#SETUP_CODE_ALPHABET}
	file=$(setup_code_file)
	[ -n "$file" ] || return 1
	file=$(at "$file")
	[ -s "$file" ] && return 0
	while [ ${#code} -lt 8 ]; do
		byte=$(od -An -N1 -tu1 /dev/urandom | tr -d ' ')
		[ "$byte" -lt $((256 / n * n)) ] || continue
		code+=${SETUP_CODE_ALPHABET:byte%n:1}
	done
	# A folder that is there keeps its mode
	[ -d "$(dirname "$file")" ] || install -d -m 0755 "$(dirname "$file")"
	# In a folder root does not own (a path set by hand in the data
	# folder), the server's account writes it, not root
	if [ "$(stat -c %u "$(dirname "$file")")" != 0 ]; then
		printf '%s-%s\n' "${code:0:4}" "${code:4:4}" | write_as_server "$file"
		return
	fi
	rm -f "$file.tmp"
	(umask 077 && printf '%s-%s\n' "${code:0:4}" "${code:4:4}" >"$file.tmp")
	chown "root:$SERVER_USER" "$file.tmp" 2>/dev/null || true
	chmod 0640 "$file.tmp"
	mv "$file.tmp" "$file"
}

# setup_code_ready: the code file is there and not empty
setup_code_ready() {
	local file
	file=$(setup_code_file)
	[ -n "$file" ] && [ -s "$(at "$file")" ]
}

# drop_setup_code: the owner exists, so the code has done its work
drop_setup_code() {
	local file
	file=$(setup_code_file)
	[ -z "$file" ] || rm -f "$(at "$file")"
}

# ---- Commands ----

cmd_install() {
	need_root
	need_systemd
	if installed; then
		die "NeoPBX is installed already." "Update it: sudo bash $OPT/neopbx.sh update --from DIR"
	fi
	check_foreign_asterisk
	write_env
	check_rtp_range install
	check_meetings
	check_sip_ports
	check_paths
	check_ports
	get_build
	get_livekit
	get_bundled
	# From here on a failed install leaves files behind; a second install
	# refuses them
	trap 'install_failed $?' EXIT
	make_users
	own_env
	make_folders
	copy_self
	step "Installing the server $NEW_SERVER_VERSION and Asterisk $NEW_ASTERISK_REF"
	install_sounds
	unpack_asterisk "$NEW_TARBALL"
	swap_asterisk "$NEW_TARBALL"
	stage_server "$NEW_SERVER" || die "Could not write $OPT/bin/neopbx-server. Is the disk full? df -h $OPT"
	install_server
	server_env_missing "$(at "$OPT/bin/neopbx-server")"
	write_system_files
	write_livekit
	write_bundled
	# Before the server listens: the first-run setup asks for this code
	make_setup_code || true
	step "Starting the server"
	systemctl enable --now "$SERVER_UNIT" >/dev/null 2>&1 || true
	wait_server || {
		journal "$SERVER_UNIT"
		die "The server did not come up." "Its log: sudo bash $OPT/neopbx.sh logs server"
	}
	state_set meetings_settings "$(meetings_settings)"
	systemctl enable --now "$KEEPER_UNIT" >/dev/null 2>&1 || warn "Could not start $KEEPER_UNIT."
	step "Starting Asterisk"
	systemctl enable --now "$ASTERISK_UNIT" >/dev/null 2>&1 || true
	wait_asterisk || {
		journal "$ASTERISK_UNIT"
		die "Asterisk did not come up." "Its log: sudo bash $OPT/neopbx.sh logs asterisk"
	}
	wait_link
	renew_meetings || die "Meetings are on, and one of their units did not start." "Their logs: journalctl -u $(meetings_units | xargs | sed 's/ / -u /g')"
	if [ "$SETUP" = true ]; then
		make_owner
	fi
	trap - EXIT
	[ -z "$WORK" ] || rm -rf "$WORK"
	say ""
	say "${BOLD}NeoPBX is running.${NC}"
	say "  Console:  $(console_url)"
	console_note
	audio_ports_note
	if [ "$SETUP" = true ] && [ -f "$(at "$DATA/$FIRST_PASSWORD_FILE")" ]; then
		say "  Sign in:  as $OWNER, with the password in $DATA/$FIRST_PASSWORD_FILE"
		say "            (sudo bash $OPT/neopbx.sh owner-password prints it)"
	elif [ "$SETUP" = false ] && setup_code_ready; then
		say "  Sign in:  make the owner account on the console's first-run page; it asks for"
		say "            the setup code: sudo cat $(setup_code_file)"
	elif [ "$SETUP" = false ]; then
		say "  Sign in:  open the console now and make the owner account on its first-run page."
		say "            Until then, whoever reaches port $(server_port) first can make it."
	fi
	say "  Settings: $ENV_FILE"
	say "  Manage:   sudo bash $OPT/neopbx.sh status | update | logs | stop | start"
	https_on && return
	say ""
	say "The console speaks plain HTTP. Put a reverse proxy with HTTPS in front of it before"
	say "people sign in from other machines; the web caller needs HTTPS (docs/install.md)."
}

# install_failed STATUS: after an install that stopped half way, how to
# start it again (the data and the settings stay)
install_failed() {
	[ -z "$WORK" ] || rm -rf "$WORK"
	[ "$1" = 0 ] && return
	printf '  %s\n' "The install did not finish. Fix the cause above, then start it again:" \
		"sudo bash $OPT/neopbx.sh uninstall --yes" \
		"and run the install again; the data and $ENV_FILE stay." >&2
}

# asterisk_plan WANT HAVE RUNNING CALLS FORCE: what an update does with
# Asterisk, from the tarball's SHA-256 (WANT), the installed one's (HAVE),
# whether it runs, the calls it has up and --force: start (it does not
# run), keep (same tarball), replace (a new tarball and no call up, or
# --force), wait (a new tarball but calls are up). Replacing Asterisk ends
# every call; the server's update ends none.
asterisk_plan() {
	if [ "$1" = "$2" ]; then
		if [ "$3" = true ]; then echo keep; else echo start; fi
	elif [ "$3" != true ] || [ "$5" = true ] || [ "$4" -eq 0 ]; then
		echo replace
	else
		echo wait
	fi
}

# free_bytes DIR: the bytes free on the file system that holds DIR, empty
# when df cannot tell
free_bytes() { df -B1 --output=avail "$1" 2>/dev/null | tail -n 1 | tr -d ' '; }

# SNAPSHOT_SPARE is what the copy of the database leaves free: the new
# version migrates the database and the logs go on
SNAPSHOT_SPARE=$((256 * 1024 * 1024))

# The database from before the last update lies in $DATA/before-update with
# .version.json beside it (docs/updates.md, "The database at an update"). The
# server writes both at the first start of a new version; snapshot_db does it
# for a server that copies nothing itself.
SERVER_COPIES=false
# When the copy that lay there before the update was made, and whether
# snapshot_db made one in this run
COPY_BEFORE=""
SNAPSHOT_MADE=false
# How much longer than HEALTH_TIMEOUT an update waits for the new server
WAIT_MORE=0

# copy_info [KEY]: .version.json, or one member of it, without anything but
# the characters of versions, times and numbers: the server's user owns it
copy_info() {
	local file
	file=$(at "$DATA/before-update/.version.json")
	[ -f "$file" ] && [ ! -L "$file" ] || return 0
	if [ -z "${1:-}" ]; then
		head -c 4096 "$file"
		return
	fi
	head -c 4096 "$file" | sed -n "s/^ *\"$1\": *\"\{0,1\}\([0-9A-Za-z.:+-]*\)\"\{0,1\},\{0,1\}\$/\1/p" | head -n 1
}

# install_kind: native, or appliance on the VM image, whose unit says so
install_kind() {
	local kind
	kind=$(systemctl show -p Environment --value "$SERVER_UNIT" 2>/dev/null | tr ' ' '\n' | sed -n 's/^NEOPBX_INSTALL_KIND=\([a-z]*\)$/\1/p' | tail -n 1)
	printf '%s\n' "${kind:-native}"
}

# Whose database it is, its migrations say, never the names of the binaries: a
# version opens a database with as many migrations as it has itself, or
# fewer. "migrate --status" lists them in every release since 1.0.0.

# known_by BIN: how many migrations a server binary has, empty when it does
# not say. SQLite and PostgreSQL always have the same number (dbupdate's
# TestBothDatabasesHaveTheSameMigrations), so it counts on an empty SQLite
# database. It runs on a folder of its own, as root like "version" does:
# a new release's binary lies in a folder only root can enter. That takes a
# second, so the answer is kept with the file's inode, size and time.
known_by() {
	local dir n id cache
	[ -f "$1" ] || return 0
	cache=$(at "$OPT/.migrations-known")
	id=$(stat -c %i:%s:%Y "$1")
	n=$(sed -n "s/^$id //p" "$cache" 2>/dev/null | tail -n 1)
	[ -z "$n" ] || { printf '%s\n' "$n"; return; }
	dir=$(mktemp -d) || return 0
	n=$(env -i PATH=/usr/bin:/bin NEOPBX_DATA_DIR="$dir" timeout 30 "$1" migrate --status 2>/dev/null | grep -cE '^[0-9]{4}_[a-z0-9_]+ +pending$')
	rm -rf "$dir"
	[ "$n" != 0 ] || return 0
	{
		tail -n 9 "$cache" 2>/dev/null || true
		printf '%s %s\n' "$id" "$n"
	} >"$cache.tmp" && mv -f "$cache.tmp" "$cache"
	printf '%s\n' "$n"
}

# ask_server BIN ARGS: runs a server binary as the server's user with the
# server's settings
ask_server() {
	local bin=$1
	shift
	as_server env NEOPBX_ENV_FILE="$(at "$ENV_FILE")" timeout 30 "$bin" "$@"
}

# listed COMMAND: how many migrations a database has, from "COMMAND migrate
# --status" of a server that has KNOWN of them. 1.0.0 to 1.1.0-rc.2 list no more
# than they have themselves. When all of theirs are applied, "migrate" has
# nothing to do, and with a database that has more it stops before it does
# anything: that counts as one more. Empty when it cannot tell.
listed() { # KNOWN COMMAND...
	local known=$1 out n
	shift
	out=$("$@" migrate --status 2>/dev/null) || return 0
	n=$(grep -cE '^[0-9]{4}_[a-z0-9_]+ +applied ' <<<"$out") || true
	if [ "$n" = "$known" ] && ! out=$("$@" migrate 2>&1); then
		grep -q 'newer release' <<<"$out" || return 0
		n=$((n + 1))
	fi
	printf '%s\n' "$n"
}

# applied_in BIN: how many migrations the server's database has, as BIN says
applied_in() {
	local file known
	# A question makes no database
	file=$(db_file || true)
	[ -z "$file" ] || [ -f "$file" ] || return 0
	known=$(known_by "$1")
	[ -z "$known" ] || listed "$known" ask_server "$1"
}

# opens BIN: yes, no, or unknown: BIN can open the server's database
opens() {
	local known have
	known=$(known_by "$1")
	have=$(applied_in "$1")
	if [ -z "$known" ] || [ -z "$have" ]; then echo unknown; elif [ "$have" -le "$known" ]; then echo yes; else echo no; fi
}

# opens_new BIN: the same for a release that is not in place yet, whose file
# only root can run: the servers here say what the database has
opens_new() {
	local bin b known n have=""
	bin=$(at "$OPT/bin/neopbx-server")
	known=$(known_by "$1")
	for b in "$bin" "$bin.prev"; do
		[ -f "$b" ] || continue
		n=$(applied_in "$b")
		[ -z "$n" ] || [ "$n" -le "${have:-0}" ] || have=$n
	done
	if [ -z "$known" ] || [ -z "$have" ]; then echo unknown; elif [ "$have" -le "$known" ]; then echo yes; else echo no; fi
}

# note_ran VERSION: updates/ran.json names the version whose database it is, as
# the server writes it once it is through a start
note_ran() {
	local dir
	dir=$(at "$DATA/updates")
	[ "$(sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' "$dir/ran.json" 2>/dev/null)" != "$1" ] || return 0
	[ -d "$dir" ] || as_server mkdir -m 0750 "$dir" || return 0
	printf '{"version": "%s"}\n' "$1" | write_as_server "$dir/ran.json" || warn "Could not write $dir/ran.json."
}

# starts_on_its_own VERSION OPENS: to call before VERSION starts. OPENS is
# whether the server that will lie beside it opens the database. 1.1.0-rc.2 does
# not ask that: unless ran.json names itself, it takes the database for the one
# of an older server beside it and drops the kept one (#3109).
starts_on_its_own() { [ "$2" != no ] || note_ran "$1"; }

# stuck BIN: the server in place cannot open the database. One that does not
# answer counts when it does not run either.
stuck() {
	case "$(opens "$1")" in
	no) return 0 ;;
	unknown) ! active "$SERVER_UNIT" ;;
	*) return 1 ;;
	esac
}

# migrations_of FILE: how many migrations a kept database has. Nothing writes
# to it: a server from before "update migrations" would change its header, so
# it gets a copy of it, unless that is too large.
migrations_of() {
	local bin b n dir size most=0 best="" free
	bin=$(at "$OPT/bin/neopbx-server")
	for b in "$bin" "$bin.prev"; do
		[ -f "$b" ] || continue
		n=$(ask_server "$b" update migrations "$1" 2>/dev/null) || n=""
		[[ ! $n =~ ^[0-9]+$ ]] || { echo "$n"; return; }
		n=$(known_by "$b")
		[ "${n:-0}" -le "$most" ] || { most=$n best=$b; }
	done
	size=$(stat -c %s "$1" 2>/dev/null) || return 0
	free=$(free_bytes "${TMPDIR:-/var/tmp}")
	[ -n "$best" ] && [ "$size" -le $((512 * 1024 * 1024)) ] && [ "${free:-0}" -ge $((size + 64 * 1024 * 1024)) ] || return 0
	dir=$(mktemp -d "${TMPDIR:-/var/tmp}/neopbx-copy.XXXXXX") || return 0
	if as_server cat "$1" >"$dir/db" && { [ ! -f "$1-wal" ] || as_server cat "$1-wal" >"$dir/db-wal"; }; then
		chown -R "$SERVER_USER:$SERVER_USER" "$dir"
		listed "$most" as_server env -i PATH=/usr/bin:/bin NEOPBX_DATA_DIR="$dir" NEOPBX_DATABASE_URL="sqlite://$dir/db" timeout 60 "$best"
	fi
	rm -rf "$dir"
}

# opens_copy BIN FILE: yes, no or unknown for a kept database
opens_copy() {
	local known have
	known=$(known_by "$1")
	have=$(migrations_of "$2")
	if [ -z "$known" ] || [ -z "$have" ]; then echo unknown; elif [ "$have" -le "$known" ]; then echo yes; else echo no; fi
}

# copy_file: the kept database, empty when there is none
copy_file() {
	local db file
	db=$(db_file) || return 0
	file=$(at "$DATA/before-update")/$(basename "$db")
	[ ! -f "$file" ] || printf '%s\n' "$file"
}

# copy_made: when it was kept
copy_made() {
	local made
	made=$(copy_info at)
	printf '%s\n' "${made:-$(date -u -r "$(at "$DATA/before-update")" +%Y-%m-%dT%H:%M:%SZ)}"
}

LOST="What came since then is lost: settings, accounts, the call log, and the entries of new recordings, voicemail messages and faxes."

# copy_for VERSION BIN: the kept database goes with this server
copy_for() {
	local of file
	file=$(copy_file)
	[ -n "$file" ] || return 1
	of=$(copy_info from)
	[ -z "$of" ] || [ "$of" = "$1" ] || return 1
	[ "$(opens_copy "$2" "$file")" != no ]
}

# way_on: the step that helps from here, for a message. It names only one that
# works: the kept database with the server it belongs to, the other binary when
# that one opens the database, else a newer release or a backup.
way_on() {
	local bin now before self="sudo bash $OPT/neopbx.sh"
	bin=$(at "$OPT/bin/neopbx-server")
	now=$(binary_version "$bin" || echo unknown)
	before=$(binary_version "$bin.prev" 2>/dev/null || echo unknown)
	local down=false
	! stuck "$bin" || down=true
	if [ "$down" = true ] && copy_for "$now" "$bin"; then
		echo "To go on with $now and its database from $(copy_made): $self rollback --with-database. $LOST"
		[ ! -f "$bin.prev" ] || [ "$now" = "$before" ] || [ "$(opens "$bin.prev")" != yes ] || echo "  To go on with $before and everything there is: $self rollback"
	elif [ "$down" = true ] && [ -f "$bin.prev" ] && [ "$now" != "$before" ] && [ "$(opens "$bin.prev")" = yes ]; then
		echo "To go on with $before and everything there is: $self rollback"
	elif [ -f "$bin.prev" ] && [ "$now" != "$before" ] && copy_for "$before" "$bin.prev"; then
		echo "To go back to $before with its database from $(copy_made): $self rollback --with-database. $LOST"
	else
		echo "There is no copy of an older database here. An older version needs a backup it made itself (docs/updates.md); a newer release opens this database: $self update --download"
	fi
}

# check_room BIN: asks the new server whether it copies the database itself
# (SERVER_COPIES) and stops the update, before anything changed, when the
# disk has no room for the copy. A server that does not know the question
# copies nothing.
check_room() {
	local out need free
	SERVER_COPIES=false
	out=$(NEOPBX_ENV_FILE=$(at "$ENV_FILE") NEOPBX_INSTALL_KIND=$(install_kind) timeout 30 "$1" update room 2>/dev/null) || return 0
	grep -qx 'copy=server' <<<"$out" || return 0
	SERVER_COPIES=true
	need=$(sed -n 's/^need=\([0-9]\{1,18\}\)$/\1/p' <<<"$out")
	free=$(sed -n 's/^free=\([0-9]\{1,18\}\)$/\1/p' <<<"$out")
	[ "${free:-0}" -ge "${need:-0}" ] ||
		die "The disk has no room for a copy of the database: $free bytes free, it needs $need. Nothing changed; the server runs on." \
			"Free some disk space (df -h $DATA) and update again."
	# The server copies and migrates before it answers: a slow disk does
	# 10 MB a second
	WAIT_MORE=$(((need - SNAPSHOT_SPARE) / (10 * 1024 * 1024)))
	[ "$WAIT_MORE" -ge 0 ] || WAIT_MORE=0
	[ "$WAIT_MORE" -le 3600 ] || WAIT_MORE=3600
}

# snapshot_db: a copy of the SQLite database while the server is stopped,
# for a rollback past the new binary's migrations. It fails, leaving no
# half copy, when the disk has no room for it or a copy fails.
snapshot_db() {
	local db dir snap f need=0 free fits from
	db=$(sqlite_db)
	if [ -z "$db" ]; then
		warn "The database is PostgreSQL, so the update keeps no copy of it. A rollback works only while the new binary added no migration; take a backup first (pg_dump)."
		return
	fi
	db=$(at "$db")
	dir=$(at "$DATA/before-update")
	[ -f "$db" ] || return 0
	fits=$(opens "$(at "$OPT/bin/neopbx-server")")
	from=$(state_get server_version)
	if [ "$fits" = no ] || { [ "$fits" = unknown ] && [ -n "$(copy_file)" ]; }; then
		warn "The database may not be one $from can open, so the update keeps no copy of it. A copy from before stays."
		return
	fi
	[ "$fits" = yes ] || from=""
	for f in "$db" "$db-wal" "$db-shm"; do
		[ -f "$f" ] && need=$((need + $(stat -c %s "$f")))
	done
	free=$(free_bytes "$(dirname "$dir")")
	if [ -n "$free" ] && [ "$free" -lt $((need + SNAPSHOT_SPARE)) ]; then
		warn "The disk has no room for a copy of the database: $free bytes free, it needs $((need + SNAPSHOT_SPARE))."
		return 1
	fi
	# Beside the one from an earlier update, which goes only once this is whole
	snap=$dir.snap
	rm -rf "$snap"
	if ! as_server mkdir -m 0700 "$snap"; then
		warn "The copy of the database failed."
		return 1
	fi
	for f in "$db" "$db-wal" "$db-shm"; do
		if [ -f "$f" ] && ! as_server cp -p "$f" "$snap/"; then
			rm -rf "$snap"
			warn "The copy of the database failed."
			return 1
		fi
	done
	printf '{\n  "from": "%s",\n  "to": "%s",\n  "at": "%s",\n  "file": "%s",\n  "inode": %s\n}\n' "$from" \
		"${NEW_SERVER_VERSION:-}" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$(basename "$db")" "$(stat -c %i "$db")" | write_as_server "$snap/.version.json"
	rm -rf "$dir.old"
	[ ! -d "$dir" ] || as_server mv -T "$dir" "$dir.old"
	if ! as_server mv -T "$snap" "$dir"; then
		[ ! -d "$dir.old" ] || as_server mv -T "$dir.old" "$dir"
		warn "The copy of the database failed."
		return 1
	fi
	rm -rf "$dir.old"
	SNAPSHOT_MADE=true
	ok "Kept a copy of the database in $DATA/before-update"
}

# db_file: the SQLite file itself, also when the setting names a link to it
db_file() {
	local db
	db=$(sqlite_db)
	[ -n "$db" ] || return 1
	readlink -f "$(at "$db")"
}

# own_database DB: the server's account may change the database, its log and
# their folder. Links can lead elsewhere, and what they name is not touched.
own_database() {
	local f
	for f in "$1" "$1-wal" "$(dirname "$1")"; do
		[ "$f" = "$1-wal" ] && [ ! -e "$f" ] && continue
		as_server test -w "$f" && continue
		warn "The server's account may not change $f, so no database is put there. Is it a link?"
		return 1
	done
}

# same_disk A B: both are on one file system, so a rename moves between them
same_disk() { [ "$(stat -c %d "$1" 2>/dev/null)" = "$(stat -c %d "$2" 2>/dev/null)" ]; }

# How the kept database gets into place (restore_prepare): copy, a second copy
# of it, or move, the only one, when the disk has no room for a second
RESTORE_BY=copy
# What helps when restore_prepare fails
RESTORE_HINT=""

# restore_prepare: writes the second copy beside the database as *.back while
# the server still runs, so no server ever starts on the only one. It prints
# why it cannot.
restore_prepare() {
	local db copy need free f
	db=$(db_file) || return 1
	copy=$(copy_file)
	# Every version gives the copy to the server's account; one that came back
	# with a backup may be root's, and no server could open it
	for f in "$copy" "$copy-wal"; do
		if [ -e "$f" ] && ! { as_server test -r "$f" && as_server test -w "$f"; }; then
			RESTORE_HINT="Give the kept copy to it and run the rollback again: sudo chown -hR $SERVER_USER:$SERVER_USER $DATA/before-update"
			warn "The server's account may not read and change $f."
			return 1
		fi
	done
	RESTORE_HINT="Put a file of the server's own there and run the rollback again."
	own_database "$db" || return 1
	RESTORE_HINT="Free some disk space and run the rollback again."
	need=$(($(stat -c %s "$copy") + 16 * 1024 * 1024))
	free=$(free_bytes "$(dirname "$db")")
	as_server rm -f "$db.back" "$db.back-wal"
	RESTORE_BY=copy
	if [ -n "$free" ] && [ "$free" -lt "$need" ]; then
		RESTORE_BY=move
		same_disk "$(dirname "$copy")" "$(dirname "$db")" && return 0
		warn "The disk of the database has no room for the copy: $free bytes free, it needs $need."
		return 1
	fi
	if ! as_server cp -p "$copy" "$db.back" || { [ -f "$copy-wal" ] && ! as_server cp -p "$copy-wal" "$db.back-wal"; } || ! as_server sync "$db.back"; then
		as_server rm -f "$db.back" "$db.back-wal"
		warn "The copy of the database could not be read or written."
		return 1
	fi
}

# The database a rollback sets aside: beside it, under a name with the time and
# the version that ran on it.
# No server of any release removes it at a start (1.1.0-rc.2 does that with
# neopbx.db.undo). The script removes it once the version before runs. After a
# cut it may hold the only newest data, so it stays: a server deletes it after
# 14 days, and "rollback --undo" takes it back (docs/updates.md).
ASIDE=""

# set_aside [undone]: a second name for the database in place and its log. One
# that --undo puts away ends in .undone: it is older than the one in place, so
# nobody has to take it back. A server that
# was killed leaves a log. Opening the database writes it into the file, so
# nothing depends on two files that a cut could part.
set_aside() {
	local db
	db=$(db_file) || return 1
	[ ! -s "$db-wal" ] || ask_server "$(at "$OPT/bin/neopbx-server")" migrate --status >/dev/null 2>&1 || true
	ASIDE=$db.before-rollback-$(date -u +%Y%m%dT%H%M%SZ)-$(binary_version "$(at "$OPT/bin/neopbx-server")" 2>/dev/null | tr -cd '0-9A-Za-z.-')
	while [ -e "$ASIDE" ] || [ -e "$ASIDE.undone" ]; do ASIDE=${ASIDE}x; done
	ASIDE=$ASIDE${1:+.$1}
	if ! as_server ln "$db" "$ASIDE" || { [ -s "$db-wal" ] && ! as_server ln "$db-wal" "$ASIDE-wal"; }; then
		as_server rm -f "$ASIDE" "$ASIDE-wal"
		ASIDE=""
		return 1
	fi
	as_server sync "$(dirname "$db")" || true
}

# into_place FILE: a database file and its log become the server's, with the
# server stopped and the one in place set aside
into_place() {
	local db
	db=$(db_file) || return 1
	as_server rm -f "$db-wal" "$db-shm" "$db-journal"
	as_server mv -f "$1" "$db" || return 1
	[ ! -f "$1-wal" ] || as_server mv -f "$1-wal" "$db-wal" || return 1
	as_server sync "$(dirname "$db")" || true
}

# restore_db: the kept database into place, after restore_prepare and with the
# server stopped. When it fails, the database is the one from before.
restore_db() {
	local db copy from
	db=$(db_file) || return 1
	copy=$(copy_file)
	[ -n "$copy" ] || return 1
	from=$db.back
	[ "$RESTORE_BY" = copy ] || from=$copy
	if ! set_aside; then
		as_server rm -f "$db.back" "$db.back-wal"
		return 1
	fi
	into_place "$from" && return 0
	undo_restore
	return 1
}

# end_sign_ins BIN MADE COMMAND...: puts another database into place with COMMAND
# (restore_db, into_place FILE), with the server stopped. The newer server's
# binary carries over what has ended since that one was kept (MADE), and ends its
# sign-ins. The way back goes on without that.
end_sign_ins() {
	local bin=$1 made=$2 noted=true run
	shift 2
	run=$$-$(date -u +%s)
	ask_server "$bin" way-back before --run "$run" --kept-at "$made" || noted=false
	"$@" || return 1
	if ! ask_server "$bin" way-back after --run "$run" || [ "$noted" = false ]; then
		warn "Not every sign-in of this database could be ended. Look through the accounts, API tokens and app sign-ins once the server runs."
	fi
}

# undo_restore: what set_aside put away is the database again. What stood in
# its place goes: a second copy, or the only one back to where it was. It
# fails, and says where the database lies, when it cannot.
undo_restore() {
	local db copy
	db=$(db_file) || return 1
	copy=$(at "$DATA/before-update")/$(basename "$db")
	as_server rm -f "$db.back" "$db.back-wal"
	if [ -z "$ASIDE" ] || [ ! -f "$ASIDE" ]; then
		warn "The database from before the rollback is not where it was put (${ASIDE:-nowhere})."
		return 1
	fi
	if [ "$ASIDE" -ef "$db" ]; then
		# The other one never got here
		as_server rm -f "$ASIDE"
		[ ! -f "$ASIDE-wal" ] || as_server mv -f "$ASIDE-wal" "$db-wal"
		ASIDE=""
		return 0
	fi
	if [ "$RESTORE_BY" = move ] && [ ! -f "$copy" ]; then
		if ! as_server ln "$db" "$copy" || { [ -s "$db-wal" ] && ! as_server cp -p "$db-wal" "$copy-wal"; }; then
			warn "The kept database could not be put back; it stays beside the server's."
			as_server ln "$db" "$db.before-rollback-only-copy" || return 1
		fi
	fi
	if ! into_place "$ASIDE"; then
		warn "The database from before the rollback lies in $ASIDE."
		return 1
	fi
	ASIDE=""
}

# restore_done: the version before runs, so the database it replaced goes, and
# the kept one is used up
restore_done() {
	local db
	db=$(db_file) || return 0
	[ -z "$ASIDE" ] || as_server rm -f "$ASIDE" "$ASIDE-wal"
	ASIDE=""
	as_server rm -f "$db.back" "$db.back-wal"
	rm -rf "$(at "$DATA/before-update")"
}

# swap_binaries: the binary and the one from before change places, so a
# second rollback goes forward again. Both names are there at every moment;
# put_right finishes after a cut.
swap_binaries() {
	local bin
	bin=$(at "$OPT/bin/neopbx-server")
	rm -f "$bin.swap" "$bin.next"
	if ln "$bin.prev" "$bin.next" && ln "$bin" "$bin.swap" && mv -f "$bin.swap" "$bin.prev"; then
		mv -f "$bin.next" "$bin" && return 0
		mv -f "$bin.next" "$bin.prev"
	fi
	rm -f "$bin.swap" "$bin.next"
	return 1
}

# asides: the databases that rollbacks set aside and nobody finished with, the
# newest last. Not the kept database that could not go back to its folder, and
# not what --undo put away.
asides() {
	local db f
	db=$(db_file) || return 0
	for f in "$db".before-rollback-*; do
		case "$f" in *-wal | *-shm | *.undone | *-only-copy | *'*') ;; *) printf '%s\n' "$f" ;; esac
	done
}

# only_a_name FILE DB: FILE was set aside and is still the database in place, so
# the name goes. The log goes back to its database, unless a server has started
# on that without it: then it does not fit any more and stays for its 14 days.
only_a_name() {
	if [ "$1-wal" -ef "$2-wal" ]; then
		as_server rm -f "$1-wal"
	elif [ -f "$1-wal" ] && [ ! -e "$2-wal" ] && [ "$(stat -c %Y "$2")" -le "$(stat -c %Z "$1-wal")" ]; then
		as_server mv -f "$1-wal" "$2-wal"
	fi
	as_server rm -f "$1"
}

# asides_note: where a rollback that was cut off left the newest database, until
# when, and how to take it back. It changes nothing (status).
asides_note() {
	local db f until
	db=$(db_file) || return 0
	# put_right gives 1.1.0-rc.2's name another one first
	while read -r f; do
		if [ ! -f "$f" ] || [ "$f" -ef "$db" ] || [ -n "$(find "$f" -maxdepth 0 -ctime +13)" ]; then
			continue
		fi
		until=$(date -u -d "@$(($(stat -c %Z "$f") + 14 * 24 * 3600))" +%Y-%m-%d)
		if [ -n "$(opener "$f")" ]; then
			warn "A rollback was cut off, and the server runs on an older database. The one from before the rollback is in $f and stays there until $until. To take it back: sudo bash $OPT/neopbx.sh rollback --undo"
		else
			warn "A rollback was cut off, and the server runs on an older database. The one from before the rollback is in $f and stays there until $until. It is of a newer version than the servers here."
		fi
	done <<<"$(asides)"$'\n'"$db.undo"
}

# put_right: finishes what a cut left of an update or a rollback, before
# anything else is done
put_right() {
	local bin db dir f now
	bin=$(at "$OPT/bin/neopbx-server")
	# Between the two names of swap_binaries
	if [ -f "$bin.next" ] && [ "$bin.prev" -ef "$bin" ]; then
		mv -f "$bin.next" "$bin.prev"
	fi
	# 1.0.0 to 1.1.0-rc.2 rename the binary in place to .swap first
	if [ ! -f "$bin" ] && [ -f "$bin.swap" ]; then
		mv -f "$bin.swap" "$bin"
		ok "Put back $bin, which a cut had left as $(basename "$bin.swap")"
	fi
	for f in "$bin.swap" "$bin.older"; do
		if [ ! -f "$bin.prev" ] && [ -f "$f" ] && ! [ "$f" -ef "$bin" ]; then
			mv -f "$f" "$bin.prev"
			ok "Put back $bin.prev, which a cut had left as $(basename "$f")"
		fi
	done
	# Only second names go. One that is nowhere else stays, under a name that no
	# rollback uses
	for f in "$bin.swap" "$bin.next"; do
		if [ "$f" -ef "$bin" ] || [ "$f" -ef "$bin.prev" ]; then
			rm -f "$f"
		elif [ -f "$f" ]; then
			mv -f "$f" "$bin.left-$(binary_version "$f" 2>/dev/null | tr -cd '0-9A-Za-z.-')"
		fi
	done
	unstage_server
	now=$(binary_version "$bin" 2>/dev/null || true)
	if [ -n "$now" ] && [ "$(state_get server_version)" != "$now" ]; then
		state_set server_version "$now"
		state_set server_sha256 "$(sha256 "$bin")"
	fi
	put_right_asterisk
	dir=$(at "$DATA/before-update")
	rm -rf "$dir.snap"
	if [ -d "$dir.old" ]; then
		if [ -d "$dir" ]; then rm -rf "$dir.old"; else as_server mv -T "$dir.old" "$dir" || true; fi
	fi
	db=$(db_file) || return 0
	# A restored backup may be root's: make_folders gives it to the server first
	as_server test -w "$(dirname "$db")" || return 0
	as_server rm -f "$db.back" "$db.back-wal"
	# 1.1.0-rc.2's name, which its own start removes
	if [ -f "$db.undo" ]; then
		f=$db.before-rollback-$(date -u -d "@$(stat -c %Z "$db.undo")" +%Y%m%dT%H%M%SZ)
		[ ! -f "$db.undo-wal" ] || as_server mv -f "$db.undo-wal" "$f-wal"
		as_server mv -f "$db.undo" "$f"
	fi
	while read -r f; do
		if [ -z "$f" ]; then
			continue
		elif [ "$f" -ef "$db" ]; then
			# The cut came before the other one got here
			only_a_name "$f" "$db"
		elif [ -n "$(find "$f" -maxdepth 0 -ctime +13)" ]; then
			as_server rm -f "$f" "$f-wal"
		fi
	done <<<"$(asides)"
	asides_note
	# What --undo put away: it said so then, and it goes by itself
	for f in "$db".before-rollback-*.undone; do
		[ -f "$f" ] || continue
		if [ "$f" -ef "$db" ]; then
			only_a_name "$f" "$db"
		elif [ -n "$(find "$f" -maxdepth 0 -ctime +13)" ]; then
			as_server rm -f "$f" "$f-wal"
		fi
	done
}

# stay_as_before WHY: a rollback that failed before anything changed starts
# the server again as it was
stay_as_before() {
	local base db
	! db=$(db_file) || as_server rm -f "$db.back" "$db.back-wal" || true
	systemctl reset-failed "$SERVER_UNIT" 2>/dev/null || true
	base=$(restarts "$SERVER_UNIT")
	systemctl start "$SERVER_UNIT" || true
	wait_server "$base" || warn "The server did not come up again; its log: sudo bash $OPT/neopbx.sh logs server"
	[ -z "$ASIDE" ] || die "$1 The database from before the rollback lies in $ASIDE." "To take it back: sudo bash $OPT/neopbx.sh rollback --undo"
	die "$1 Nothing changed: the server runs $(state_get server_version) with its database, and the copy is still there." \
		"The disk and its messages: df -h $DATA; journalctl -k"
}

# data_free: no server holds the data folder, so its database may change
data_free() {
	local lock
	lock=$(at "$DATA/.lock")
	[ -f "$lock" ] || return 0
	flock -n -x "$lock" true
}

# rollback_server: after an update that failed, the database from before back
# when the new server had put its own in place, then the binary. When one of
# them cannot be put back, both stay the new ones (STAYS), which fit together.
STAYS=false
rollback_server() {
	local bin base restored=false
	bin=$(at "$OPT/bin/neopbx-server")
	STAYS=false
	systemctl stop "$SERVER_UNIT" || true
	# The new server puts its database in place only once it is healthy;
	# before that, the database is still the one from before
	if [ "$SNAPSHOT_MADE" = true ] || [ "$(copy_info at)" != "$COPY_BEFORE" ]; then
		if restore_prepare && restore_db; then restored=true; else STAYS=true; fi
	fi
	if [ "$STAYS" = false ] && [ -f "$bin.older" ]; then
		starts_on_its_own "$(binary_version "$bin.prev" || echo unknown)" "$(opens "$bin.older")"
	fi
	if [ "$STAYS" = false ] && ! mv -f "$bin.prev" "$bin"; then
		[ "$restored" = false ] || undo_restore || true
		STAYS=true
	fi
	if [ "$STAYS" = false ]; then
		[ ! -f "$bin.older" ] || mv -f "$bin.older" "$bin.prev"
		state_set server_version "$(binary_version "$bin" || echo unknown)"
		state_set server_sha256 "$(sha256 "$bin")"
	fi
	systemctl reset-failed "$SERVER_UNIT" 2>/dev/null || true
	base=$(restarts "$SERVER_UNIT")
	systemctl start "$SERVER_UNIT" || true
	if ! wait_server "$base"; then
		[ "$restored" = false ] || [ -z "$ASIDE" ] || warn "The database of the new version lies in $ASIDE."
		return 1
	fi
	if [ "$STAYS" = false ] && [ "$restored" = true ]; then
		restore_done
		ok "Put back the database from before the update. What the new version wrote in the meantime is lost."
	fi
	[ "$STAYS" = false ]
}

# server_comes_back SHA256: the update ended between the server's stop and its
# start, such as on a full disk. When the new binary was in place already, the
# one before (with this sum) goes back. The server starts again.
server_comes_back() {
	local bin base up=false
	trap - EXIT
	set +e
	bin=$(at "$OPT/bin/neopbx-server")
	warn "The update stopped half way; going back to the server before."
	if [ -f "$bin" ] && [ "$(sha256 "$bin")" = "$1" ]; then
		# mv does nothing between two names of one file
		if [ "$bin.older" -ef "$bin.prev" ]; then
			rm -f "$bin.older"
		elif [ -f "$bin.older" ]; then
			mv -f "$bin.older" "$bin.prev"
		fi
		unstage_server
		base=$(restarts "$SERVER_UNIT")
		systemctl start "$SERVER_UNIT"
		! wait_server "$base" || up=true
	else
		! rollback_server || up=true
	fi
	if [ "$up" = true ]; then
		ok "The server runs $(state_get server_version) again."
	else
		warn "The server before does not come up. Its log: sudo bash $OPT/neopbx.sh logs server"
	fi
	clear_work
}

# running_version: the version a healthy server answers with, empty for none
running_version() { api /api/health 2>/dev/null | sed -n 's/.*"version":"\([^"]*\)".*/\1/p'; }

# came_late: the new server answers after all, and it kept no copy, because the
# one before does not say whether the database is its own. That one may not
# open the database any more, so there is nothing to go back to (#3130).
came_late() {
	[ "$SNAPSHOT_MADE" = false ] && [ "$(copy_info at)" = "$COPY_BEFORE" ] && [ "$(running_version)" = "$NEW_SERVER_VERSION" ]
}

# drop_older SHA256: the new server runs, so the binary from before the one
# before goes. When --force put the same binary in again, which SHA256 names, it
# stays the way back; without one there is none.
drop_older() {
	local bin
	bin=$(at "$OPT/bin/neopbx-server")
	if [ "$1" != "$(sha256 "$bin")" ]; then
		rm -f "$bin.older"
	elif [ -f "$bin.older" ]; then
		mv -f "$bin.older" "$bin.prev"
	else
		rm -f "$bin.prev"
	fi
}

# update_server: the new binary, and back to the old one when it does not
# come up
update_server() {
	local bin have
	bin=$(at "$OPT/bin/neopbx-server")
	have=$(sha256 "$bin")
	if [ "$have" = "$(sha256 "$NEW_SERVER")" ] && [ "$FORCE" != true ]; then
		ok "The server binary is unchanged ($NEW_SERVER_VERSION)"
		if active "$SERVER_UNIT" && [ "$SOUNDS_CHANGED" = true ]; then
			# The server installs the sound packs at its start
			step "Restarting the server for the new sound packs"
			systemctl restart "$SERVER_UNIT" || true
			wait_server || die "The server did not come up." "Its log: sudo bash $OPT/neopbx.sh logs server"
		fi
		active "$SERVER_UNIT" || {
			systemctl enable --now "$SERVER_UNIT" >/dev/null 2>&1 || true
			wait_server || die "The server did not come up." "Its log: sudo bash $OPT/neopbx.sh logs server"
		}
		return
	fi
	step "Updating the server from $(state_get server_version) to $NEW_SERVER_VERSION"
	check_room "$NEW_SERVER"
	if [ "$(opens_new "$NEW_SERVER")" = no ]; then
		local way="Take a newer release: https://github.com/neo-stk/neopbx/releases"
		active "$SERVER_UNIT" || way="$way. $(way_on)"
		die "NeoPBX $NEW_SERVER_VERSION cannot open the database: a newer version changed it. Nothing changed." "$way"
	fi
	stage_server "$NEW_SERVER" ||
		die "There is no room in $OPT for the new server beside the one that runs: $(free_bytes "$(at "$OPT")") bytes free, it needs $(($(stat -c %s "$NEW_SERVER") + $(stat -c %s "$bin"))). Nothing changed; the server runs on." \
			"Free some disk space (df -h $OPT) and update again."
	local fits
	fits=$(opens "$bin")
	COPY_BEFORE=$(copy_info at)
	SNAPSHOT_MADE=false
	if ! systemctl stop "$SERVER_UNIT" && active "$SERVER_UNIT"; then
		unstage_server
		die "The update stopped before it changed anything: systemd could not stop the server. It runs $(state_get server_version)." \
			"systemctl status $SERVER_UNIT says why. Then update again."
	fi
	if [ "$SERVER_COPIES" != true ] && ! snapshot_db; then
		# Nothing changed yet: the server before starts again
		local again
		unstage_server
		again=$(restarts "$SERVER_UNIT")
		systemctl start "$SERVER_UNIT" || true
		wait_server "$again" || warn "The server did not come up again; its log: sudo bash $OPT/neopbx.sh logs server"
		die "The update stopped before it changed anything: there is no copy of the database to go back to. The server runs $(state_get server_version) again." \
			"Free some disk space (df -h $DATA) and update again."
	fi
	# Until the new server is started, whatever ends this script brings the one
	# before back
	trap 'server_comes_back "$have"' EXIT
	starts_on_its_own "$NEW_SERVER_VERSION" "$fits"
	install_server
	SERVER_CHANGED=true
	server_env_missing "$bin"
	write_system_files
	trap clear_work EXIT
	systemctl reset-failed "$SERVER_UNIT" 2>/dev/null || true
	systemctl enable "$SERVER_UNIT" >/dev/null 2>&1 || warn "The server may not start with the computer: systemctl enable $SERVER_UNIT says why."
	local base
	base=$(restarts "$SERVER_UNIT")
	systemctl start "$SERVER_UNIT" || true
	if wait_server "$base"; then
		drop_older "$have"
		if [ "$have" = "$(sha256 "$bin")" ]; then
			ok "The server runs $NEW_SERVER_VERSION again, with the same binary"
			return
		fi
		ok "The server runs $NEW_SERVER_VERSION; the binary before is $OPT/bin/neopbx-server.prev"
		return
	fi
	if came_late; then
		drop_older "$have"
		warn "The server $NEW_SERVER_VERSION came up only now. It stays: it has changed the database, and there is no copy to go back to."
		return
	fi
	journal "$SERVER_UNIT"
	warn "The new server did not come up; going back to the binary before."
	if rollback_server; then
		die "The update failed and was rolled back: the server runs $(state_get server_version) again." \
			"The new binary's log is above, and in: sudo bash $OPT/neopbx.sh logs server"
	fi
	[ "$STAYS" = false ] ||
		die "The update failed, and the version before could not be put back. The server stays $NEW_SERVER_VERSION with its database." \
			"Free some disk space first (df -h $DATA). $(way_on)"
	die "The update failed, and the version before does not come up either. Its log: sudo bash $OPT/neopbx.sh logs server" "$(way_on)"
}

# note_update NOTE: tells the caller of an update what it did besides
# succeeding, one word a line, in the file APPLIANCE_UPDATE_NOTES names (the
# VM image's update service, which shows it on the Updates page)
note_update() {
	[ -n "${APPLIANCE_UPDATE_NOTES:-}" ] || return 0
	echo "$1" >>"$APPLIANCE_UPDATE_NOTES"
}

# new_server_alone: Asterisk's build stays in this update, so going back leaves
# it alone too. When it is the same update once more, the server and Asterisk
# still belong together as they did.
new_server_alone() {
	[ "$SERVER_CHANGED" != true ] && [ "$(state_get asterisk_changed_by)" = "$NEW_SERVER_VERSION" ] ||
		state_set asterisk_changed_by ""
}

# update_asterisk: the new tarball when it changed and no call is up
update_asterisk() {
	local want have is_running=false calls=0 shown plan
	want=$(sha256 "$NEW_TARBALL")
	have=$(state_get asterisk_sha256)
	if active "$ASTERISK_UNIT"; then
		is_running=true
		# Unknown counts as calls up: an update never ends calls it could not see
		calls=$(active_calls) || calls=unknown
	fi
	shown=$calls
	[ "$calls" = unknown ] && calls=1
	plan=$(asterisk_plan "$want" "$have" "$is_running" "$calls" "$FORCE")
	case "$plan" in
	keep)
		ok "Asterisk's tarball is unchanged; it keeps running"
		new_server_alone
		return
		;;
	start)
		step "Starting Asterisk"
		new_server_alone
		systemctl enable --now "$ASTERISK_UNIT" >/dev/null 2>&1 || true
		wait_asterisk || die "Asterisk did not come up." "Its log: sudo bash $OPT/neopbx.sh logs asterisk"
		return
		;;
	wait)
		if [ "$shown" = unknown ]; then
			warn "Asterisk has a new build, but it does not say how many calls are up, so the old one keeps running."
		else
			warn "Asterisk has a new build, but $calls call(s) are up, so the old one keeps running."
		fi
		say "  Update again once the calls are over, or end them now: neopbx.sh update --force"
		note_update asterisk_waits
		new_server_alone
		return
		;;
	esac
	step "Updating Asterisk from $(state_get asterisk_ref) to $NEW_ASTERISK_REF"
	unpack_asterisk "$NEW_TARBALL"
	[ "$calls" -gt 0 ] && warn "Ending $shown call(s): Asterisk is replaced (--force)."
	systemctl stop "$ASTERISK_UNIT" || true
	swap_asterisk "$NEW_TARBALL"
	systemctl reset-failed "$ASTERISK_UNIT" 2>/dev/null || true
	systemctl enable --now "$ASTERISK_UNIT" >/dev/null 2>&1 || true
	if wait_asterisk; then
		ok "Asterisk runs $NEW_ASTERISK_REF; the tree before is $OPT/asterisk.prev"
		return
	fi
	journal "$ASTERISK_UNIT"
	warn "The new Asterisk did not come up; going back to the one before."
	local dir
	dir=$(at "$OPT/asterisk")
	systemctl stop "$ASTERISK_UNIT" || true
	if [ -d "$dir.prev" ]; then
		rm -rf "$dir.failed"
		mv -T "$dir" "$dir.failed"
		mv -T "$dir.prev" "$dir"
		rm -rf "$dir.failed"
		state_set asterisk_sha256 "$have" asterisk_ref "$(tree_ref "$dir")" asterisk_changed_by ""
	fi
	systemctl reset-failed "$ASTERISK_UNIT" 2>/dev/null || true
	systemctl start "$ASTERISK_UNIT" || true
	wait_asterisk || die "The new Asterisk did not come up, and the one before does not either." \
		"Look at the log: sudo bash $OPT/neopbx.sh logs asterisk"
	die "The Asterisk update failed and was rolled back."
}

# asterisk_goes_back FROM: the update that brought server FROM changed
# Asterisk, and its tree from before is still there
asterisk_goes_back() {
	[ -n "$1" ] && [ "$(state_get asterisk_changed_by)" = "$1" ] && [ -d "$(at "$OPT/asterisk").prev" ]
}

# no_calls_now FROM: a call can have started since rollback_calls_check, while
# the servers changed places. It is waited for, CALLS_WAIT seconds at most; then
# Asterisk keeps the build of FROM, with which the older server runs too.
no_calls_now() {
	local calls deadline=$((SECONDS + CALLS_WAIT)) said=false
	active "$ASTERISK_UNIT" && [ "$FORCE" != true ] || return 0
	while :; do
		calls=$(active_calls) || calls=unknown
		[ "$calls" != 0 ] || return 0
		[ "$SECONDS" -lt "$deadline" ] || break
		[ "$said" = true ] || say "    A call has started ($calls up). Asterisk goes back once it is over"
		said=true
		sleep 2
	done
	warn "Calls are up ($calls), so Asterisk keeps the build of $1; the server from before works with it. Install $1 again, or an update, to have both of one version."
	return 1
}

# rollback_asterisk FROM TO: the Asterisk tree from before the update that
# brought FROM back in place, as the binaries change places, so going
# forward again (TO back to FROM) swaps the trees once more (#823)
rollback_asterisk() {
	local dir now prev
	asterisk_goes_back "$1" || return 0
	dir=$(at "$OPT/asterisk")
	now=$(state_get asterisk_sha256)
	prev=$(state_get asterisk_prev_sha256)
	step "Putting back the Asterisk build from before $1"
	systemctl stop "$ASTERISK_UNIT" || true
	mv -T "$dir" "$dir.swap"
	mv -T "$dir.prev" "$dir"
	mv -T "$dir.swap" "$dir.prev"
	state_set asterisk_sha256 "$prev" asterisk_prev_sha256 "$now" asterisk_ref "$(tree_ref "$dir")" asterisk_changed_by "$2"
	systemctl reset-failed "$ASTERISK_UNIT" 2>/dev/null || true
	systemctl start "$ASTERISK_UNIT" || true
	wait_asterisk || die "The Asterisk build from before does not come up." "Its log: sudo bash $OPT/neopbx.sh logs asterisk"
	ok "Asterisk runs $(state_get asterisk_ref) again; the newer build is $OPT/asterisk.prev"
}

# rollback_calls_check FROM: Asterisk goes back with the server when the
# update that brought FROM changed it, never while calls are up unless
# asked (calls it cannot count count as up)
rollback_calls_check() {
	local calls
	asterisk_goes_back "$1" && active "$ASTERISK_UNIT" && [ "$FORCE" != true ] || return 0
	calls=$(active_calls) || calls=unknown
	[ "$calls" = 0 ] || die "Calls are up, and going back also puts back the Asterisk build from before $1, which ends them. Nothing changed." \
		"Go back once the calls are over, or end them now: neopbx.sh rollback --force"
}

need_installed() {
	installed || die "NeoPBX is not installed natively on this machine." \
		"Install it: sudo bash install/install.sh --native --from DIR"
}

cmd_update() {
	need_root
	need_systemd
	need_installed
	put_right
	get_build
	copy_self
	write_env
	check_rtp_range update
	check_sip_ports
	check_meetings
	check_paths
	if meetings_changed; then
		check_meeting_ports
	fi
	get_livekit
	get_bundled
	make_users
	make_folders
	install_sounds
	update_server
	update_asterisk
	write_system_files
	write_livekit
	write_bundled
	apply_meetings
	wait_link
	renew_keeper
	renew_meetings || warn "Meetings are on, and one of their units does not run. Their logs: journalctl -u $(meetings_units | xargs | sed 's/ / -u /g')"
	warn_setup_open
	audio_ports_note
	[ -z "$WORK" ] || rm -rf "$WORK"
	local have
	have=$(running_version) || true
	[ "$have" = "$NEW_SERVER_VERSION" ] ||
		die "The update did not end on $NEW_SERVER_VERSION: the server that runs says ${have:-no version}." \
			"Restart it: systemctl restart $SERVER_UNIT; its log: sudo bash $OPT/neopbx.sh logs server"
	ok "Updated to $NEW_SERVER_VERSION. Console: $(console_url)"
}

# undo_rollback NOW BEFORE SWAPPED: the server BEFORE does not come up, so all of
# it goes back as it was. The binary first: the newer one starts with either
# database, should the power go in between.
undo_rollback() {
	local base whole="Nothing changed."
	journal "$SERVER_UNIT"
	if [ "$3" = true ]; then
		warn "The server $2 does not come up; going back to $1."
	else
		warn "The server $2 does not come up with the kept database either; putting back the one that was there."
	fi
	systemctl stop "$SERVER_UNIT" || true
	if [ "$3" = true ]; then
		swap_binaries || die "The binary of $1 could not be put back.${ASIDE:+ The database from before the rollback lies in $ASIDE.}" "$(way_on)"
		state_set server_version "$1"
		state_set server_sha256 "$(sha256 "$(at "$OPT/bin/neopbx-server")")"
	fi
	[ "$WITH_DATABASE" != true ] || undo_restore ||
		whole="Its newest database could not be put back; it lies in $ASIDE. To take it back: sudo bash $OPT/neopbx.sh rollback --undo"
	systemctl reset-failed "$SERVER_UNIT" 2>/dev/null || true
	base=$(restarts "$SERVER_UNIT")
	systemctl start "$SERVER_UNIT" || true
	if wait_server "$base"; then
		die "The server $2 did not come up, so $1 runs again. $whole" "The log of $2 is above, and in: sudo bash $OPT/neopbx.sh logs server"
	fi
	[ "$3" = true ] || die "The server $1 comes up with neither database. Its log: sudo bash $OPT/neopbx.sh logs server"
	die "Neither $2 nor $1 comes up. Their log: sudo bash $OPT/neopbx.sh logs server" "$(way_on)"
}

# opener FILE: which server here opens a database that was set aside: now,
# before, or empty when none is known to. The version that ran on it goes first:
# the other one may be the one that did not come up.
opener() {
	local bin of
	bin=$(at "$OPT/bin/neopbx-server")
	of=${1##*.before-rollback-} of=${of#*-}
	if [ -f "$bin.prev" ] && [ "$(binary_version "$bin.prev")" = "$of" ] && [ "$(binary_version "$bin")" != "$of" ] && [ "$(opens_copy "$bin.prev" "$1")" = yes ]; then
		echo before
	elif [ "$(opens_copy "$bin" "$1")" = yes ]; then
		echo now
	elif [ -f "$bin.prev" ] && [ "$(opens_copy "$bin.prev" "$1")" = yes ]; then
		echo before
	fi
}

# cmd_undo: takes back the database that a rollback set aside before it was cut
# off, with the server that opens it. The one in place is set aside in turn, so
# this loses nothing either.
cmd_undo() {
	local bin db file now with swap=false base mine who since beside runs="Nothing changed."
	bin=$(at "$OPT/bin/neopbx-server")
	db=$(db_file) || die "The database is PostgreSQL: a rollback sets none aside."
	file=$(asides | tail -n 1)
	if [ -z "$file" ]; then
		local help=""
		! stuck "$bin" || help=$(way_on)
		die "No rollback was cut off, so there is no database to take back. $runs" ${help:+"$help"}
	fi
	now=$(binary_version "$bin" || echo unknown)
	with=$now
	who=$(opener "$file")
	if [ "$who" = before ]; then
		swap=true
		with=$(binary_version "$bin.prev" || echo unknown)
	elif [ -z "$who" ]; then
		die "No server here can open $file: it is of a newer version. $runs" "Update to that version or a newer one first: sudo bash $OPT/neopbx.sh update --download"
	fi
	own_database "$db" || die "The database cannot be taken back. $runs"
	since=${file##*.before-rollback-} since=${since%%-*}
	since=${since:0:4}-${since:4:2}-${since:6:2}T${since:9:2}:${since:11:2}:${since:13:2}Z
	say "The database in place took over at $since, with the server $now. $LOST It lies beside for 14 days. Everybody signs in again."
	ask "Take back the database from before the rollback, with the server $with?" || die "Nothing changed."
	step "Taking back $file"
	systemctl stop "$SERVER_UNIT" || true
	if ! data_free; then
		systemctl start "$SERVER_UNIT" || true
		die "Another NeoPBX server or a restore uses $DATA. Nothing changed." "Stop it, then run it again."
	fi
	set_aside undone || stay_as_before "The database in place could not be set aside."
	mine=$ASIDE
	beside=$bin.prev
	[ "$swap" = false ] || beside=$bin
	[ ! -f "$beside" ] || starts_on_its_own "$with" "$(opens_copy "$beside" "$file")"
	if [ "$swap" = true ] && ! swap_binaries; then
		as_server rm -f "$mine" "$mine-wal"
		ASIDE=""
		stay_as_before "The binary could not be changed."
	fi
	if end_sign_ins "$bin" "$since" into_place "$file"; then
		state_set server_version "$with"
		state_set server_sha256 "$(sha256 "$bin")"
		systemctl reset-failed "$SERVER_UNIT" 2>/dev/null || true
		base=$(restarts "$SERVER_UNIT")
		systemctl start "$SERVER_UNIT" || true
		if wait_server "$base"; then
			note_ran "$with"
			wait_link
			ok "The server runs $with with the database from before the rollback. The one that was in place is in $mine and goes by itself after 14 days."
			# The rollback had put that server's build back before the cut
			if [ -f "$bin.prev" ] && asterisk_goes_back "$(binary_version "$bin.prev" || echo unknown)"; then
				warn "Asterisk is still the build of $(binary_version "$bin.prev"). To put in the one that belongs to $with: sudo bash $OPT/neopbx.sh update --download"
			fi
			return
		fi
		journal "$SERVER_UNIT"
		systemctl stop "$SERVER_UNIT" || true
	fi
	# Back to what was there, and the other one under its name again
	if [ ! -f "$file" ] && ! [ "$mine" -ef "$db" ]; then
		as_server ln "$db" "$file" || die "The database could not be put aside again; it is the one in place." "The one from before this step lies in $mine."
		[ ! -s "$db-wal" ] || as_server mv -f "$db-wal" "$file-wal"
	fi
	[ "$swap" = false ] || swap_binaries || true
	if [ "$mine" -ef "$db" ]; then
		as_server rm -f "$mine"
		[ ! -f "$mine-wal" ] || as_server mv -f "$mine-wal" "$db-wal"
		ASIDE=""
	elif into_place "$mine"; then
		ASIDE=""
	fi
	state_set server_version "$now"
	state_set server_sha256 "$(sha256 "$bin")"
	stay_as_before "The server $with does not come up with the database from before the rollback."
}

cmd_rollback() {
	need_root
	need_systemd
	need_installed
	put_right
	if [ "$UNDO" = true ]; then
		cmd_undo
		return
	fi
	local bin now before of made file swap=true runs="Nothing changed."
	bin=$(at "$OPT/bin/neopbx-server")
	now=$(binary_version "$bin" || echo unknown)
	before=$(binary_version "$bin.prev" 2>/dev/null || echo unknown)
	! active "$SERVER_UNIT" || runs="Nothing changed; the server $now runs on."
	if [ "$WITH_DATABASE" = true ]; then
		[ -n "$(sqlite_db)" ] || die "The database is PostgreSQL, and an update keeps no copy of it. $runs" \
			"Stop the server, put back a backup made with the version you go back to (pg_restore), then run the rollback without --with-database."
		file=$(copy_file)
		if [ -z "$file" ]; then
			made=$(copy_info deleted)
			die "There is no copy of the database from before an update${made:+: the server deleted it at $made, 14 days after the update}. $runs" "$(way_on)"
		fi
		of=$(copy_info from)
		made=$(copy_made)
		if [ "${of:-$now}" = "$now" ] && stuck "$bin"; then
			# The binary went back alone, now its database follows
			swap=false before=$now
		elif [ "$of" = "$now" ]; then
			active "$SERVER_UNIT" ||
				die "The server $now is down, and the database in place is its own, with everything up to now. The copy is from $made, so it would not help. Nothing changed." "Its log says why it is down: sudo bash $OPT/neopbx.sh logs server"
			die "The server is $now already, with everything up to now. The copy is its database from $made, before a later update. $runs"
		elif [ ! -f "$bin.prev" ] || [ "${of:-$before}" != "$before" ]; then
			die "The copy is the database of $of, and the server $of is not here any more. $runs" "$(way_on)"
		fi
		local target=$bin.prev
		[ "$swap" = true ] || target=$bin
		[ "$(opens_copy "$target" "$file")" != no ] ||
			die "The copy from $made cannot be opened by $before: a newer version had changed the database when it was made. $runs" "$(way_on)"
		say "The copy: the database of ${of:-the version before}, kept at $made in $DATA/before-update. $LOST Everybody signs in again. Passwords and roles are the ones from then."
		if [ "$swap" = true ]; then
			ask "Go back from $now to $before with this copy?" || die "Nothing changed."
		else
			ask "Go on with $now and this copy?" || die "Nothing changed."
		fi
	else
		[ -f "$bin.prev" ] || die "There is no server from before an update ($OPT/bin/neopbx-server.prev). $runs"
		if [ "$(opens "$bin.prev")" = no ]; then
			die "The server $before cannot open the database: a newer version changed it. $runs" "$(way_on)"
		fi
		ask "Go back from the server $now to $before? The database stays as it is." || die "Nothing changed."
	fi
	local one_slot=false
	if [ "$swap" = true ]; then
		rollback_calls_check "$now"
		keeper_slots_known "$bin.prev" || one_slot=true
		[ "$one_slot" = false ] || rollback_keeper_check "$before"
	fi
	if [ "$WITH_DATABASE" = true ]; then
		restore_prepare || die "The copy cannot be put in place. $runs" "$RESTORE_HINT"
	fi
	step "Going back to $before"
	systemctl stop "$SERVER_UNIT" || true
	if [ "$WITH_DATABASE" = true ] && ! data_free; then
		systemctl start "$SERVER_UNIT" || true
		die "Another NeoPBX server or a restore uses $DATA. Nothing changed." "Stop it, then run the rollback again."
	fi
	# The database first: with the binary from before and the newer database
	# the server would not start
	local newer=$bin
	[ "$swap" = true ] || newer=$bin.prev
	if [ "$WITH_DATABASE" = true ] && ! end_sign_ins "$newer" "$made" restore_db; then
		stay_as_before "The copy of the database could not be put back."
	fi
	if [ "$swap" = true ]; then
		starts_on_its_own "$before" "$(opens "$bin")"
	elif [ -f "$bin.prev" ]; then
		starts_on_its_own "$before" "$(opens "$bin.prev")"
	fi
	if [ "$swap" = true ]; then
		if ! swap_binaries; then
			[ "$WITH_DATABASE" != true ] || undo_restore || true
			stay_as_before "The binary from before could not be put back."
		fi
		state_set server_version "$before"
		state_set server_sha256 "$(sha256 "$bin")"
	fi
	systemctl reset-failed "$SERVER_UNIT" 2>/dev/null || true
	local base
	base=$(restarts "$SERVER_UNIT")
	systemctl start "$SERVER_UNIT" || true
	wait_server "$base" || undo_rollback "$now" "$before" "$swap"
	if [ "$WITH_DATABASE" = true ]; then
		restore_done
		ok "Put back the database of ${of:-the version before}, kept at $made"
	fi
	# 1.0.0 does not note itself. Going forward again then counts as an update
	# and keeps a new copy
	note_ran "$before"
	wait_link
	if [ "$swap" = false ]; then
		ok "The server runs $now again."
		return
	fi
	# After the server, which writes Asterisk's configuration as it starts:
	# an Asterisk that read the newer one owes a restart (#3544). In a shell of
	# its own: the server runs also when that Asterisk does not come up
	if asterisk_goes_back "$now" && no_calls_now "$now"; then
		(rollback_asterisk "$now" "$before") || warn "Asterisk did not go back with the server. Update again to put the build of this release in: sudo bash $OPT/neopbx.sh update --download"
		wait_link
	fi
	if [ "$one_slot" = true ]; then
		keeper_first_slot
	else
		SERVER_CHANGED=true KEEPER_BINARY="the binary from before the update"
		renew_keeper
	fi
	ok "The server runs $before again."
}

# server_there and asterisk_there: the version of the binary and the build that
# are in place. The notes can be behind them when the power went in an update,
# until the next one puts them right (#3544).
server_there() {
	local out
	out=$(binary_version "$(at "$OPT/bin/neopbx-server")" 2>/dev/null) || out=$(state_get server_version)
	printf '%s\n' "$out"
}

asterisk_there() {
	local ref
	ref=$(tree_ref "$(at "$OPT/asterisk")")
	printf '%s\n' "${ref:-$(state_get asterisk_ref)}"
}

cmd_status() {
	need_root
	need_installed
	say "NeoPBX native manager $VERSION"
	say "Server:   $(systemctl is-active "$SERVER_UNIT" 2>/dev/null || true)  $(server_there)  $OPT/bin/neopbx-server"
	say "Asterisk: $(systemctl is-active "$ASTERISK_UNIT" 2>/dev/null || true)  $(asterisk_there)  $OPT/asterisk"
	local unit sock
	for unit in "$KEEPER_UNIT" "$KEEPER_UNIT_B"; do
		sock=$KEEPER_SOCK
		[ "$unit" = "$KEEPER_UNIT" ] || sock=$KEEPER_SOCK_B
		if active "$unit"; then
			say "Keeper:   active  $(keeper_calls "$sock" || true) connection(s) of signed-in apps and web callers held  $unit"
		elif [ "$unit" = "$KEEPER_UNIT" ] || systemctl is-enabled --quiet "$unit" 2>/dev/null; then
			say "Keeper:   $(systemctl is-active "$unit" 2>/dev/null || true)  $unit"
		fi
	done
	if meetings_on; then
		say "Meetings: $(systemctl is-active "$LIVEKIT_UNIT" 2>/dev/null || true)  LiveKit $(state_get livekit_running)  $(meetings_live || echo unknown) live"
		if livekit_waits; then
			say "          LiveKit $(state_get livekit_version) or a new configuration waits until no meeting is live (or: update --force)"
		fi
		if dial_in_on; then
			say "Dial-in:  LiveKit SIP $(systemctl is-active "$SIP_UNIT" 2>/dev/null || true) $(state_get sip_running), Valkey $(systemctl is-active "$VALKEY_UNIT" 2>/dev/null || true) $(state_get valkey_running)"
			if bundled_waits; then
				say "          A new LiveKit SIP or Valkey, or a new configuration, waits until no meeting is live (or: update --force)"
			fi
		fi
		if meetings_changed; then
			say "          The server runs other meetings settings than $ENV_FILE has: sudo bash $OPT/neopbx.sh update"
		fi
	fi
	say "Health:   $(api /api/health 2>/dev/null || echo 'no answer')"
	if active "$ASTERISK_UNIT"; then
		say "Calls:    $(active_calls || echo unknown) up"
	fi
	say "Console:  $(console_url)"
	console_note
	say "Settings: $ENV_FILE"
	asides_note
	warn_setup_open
	audio_ports_note
	if [ -f "$(at "$DATA/$FIRST_PASSWORD_FILE")" ]; then
		warn "$DATA/$FIRST_PASSWORD_FILE still holds the first owner password. Change it in the console: the server deletes the file then."
	fi
}

cmd_logs() {
	need_root
	local args=(--no-pager -n "$TAIL")
	[ "$FOLLOW" = true ] && args+=(--follow)
	case "$TARGET" in
	server) args+=(-u "$SERVER_UNIT") ;;
	asterisk) args+=(-u "$ASTERISK_UNIT") ;;
	*) args+=(-u "$SERVER_UNIT" -u "$ASTERISK_UNIT") ;;
	esac
	journalctl "${args[@]}"
}

cmd_stop() {
	need_root
	need_systemd
	need_installed
	if [ "$TARGET" != server ] && active "$ASTERISK_UNIT"; then
		local calls
		calls=$(active_calls) || calls=unknown
		if [ "$calls" != 0 ] && [ "$FORCE" != true ]; then
			ask "$calls call(s) are up and end when Asterisk stops. Stop it?" || die "Nothing stopped."
		fi
	fi
	# Stopped stays stopped after a reboot, until start
	case "$TARGET" in
	server)
		systemctl disable --now "$SERVER_UNIT" >/dev/null 2>&1
		ok "The server stopped. Asterisk keeps running: emergency calls and inbound calls take the failsafe."
		;;
	asterisk)
		systemctl disable --now "$ASTERISK_UNIT" >/dev/null 2>&1
		ok "Asterisk stopped. No calls until it starts again."
		;;
	*)
		systemctl disable --now "$SERVER_UNIT" "$ASTERISK_UNIT" "$KEEPER_UNIT" "$KEEPER_UNIT_B" >/dev/null 2>&1
		systemctl disable --now "$SIP_UNIT" "$LIVEKIT_UNIT" "$VALKEY_UNIT" >/dev/null 2>&1 || true
		ok "NeoPBX stopped."
		;;
	esac
}

cmd_start() {
	need_root
	need_systemd
	need_installed
	if [ -z "$TARGET" ]; then
		systemctl enable --now "$KEEPER_UNIT" >/dev/null 2>&1 || warn "Could not start $KEEPER_UNIT."
	fi
	if [ "$TARGET" != asterisk ]; then
		local was=false
		! active "$SERVER_UNIT" || was=true
		systemctl reset-failed "$SERVER_UNIT" 2>/dev/null || true
		systemctl enable --now "$SERVER_UNIT" >/dev/null 2>&1 || true
		wait_server || {
			journal "$SERVER_UNIT"
			die "The server did not come up." "Its log: sudo bash $OPT/neopbx.sh logs server"
		}
		# A server this start started read the settings as they are now
		[ "$was" = true ] || state_set meetings_settings "$(meetings_settings)"
	fi
	if [ "$TARGET" != server ]; then
		put_right_asterisk
		systemctl reset-failed "$ASTERISK_UNIT" 2>/dev/null || true
		systemctl enable --now "$ASTERISK_UNIT" >/dev/null 2>&1 || true
		wait_asterisk || {
			journal "$ASTERISK_UNIT"
			die "Asterisk did not come up." "Its log: sudo bash $OPT/neopbx.sh logs asterisk"
		}
	fi
	wait_link
	[ -n "$TARGET" ] || renew_meetings || warn "Meetings are on, and one of their units does not run. Their logs: journalctl -u $(meetings_units | xargs | sed 's/ / -u /g')"
	warn_setup_open
}

# remove_users: the users, groups and group memberships the install made,
# as it noted them; an account that was there before stays. Before the
# settings folder goes, which holds the notes.
remove_users() {
	local file kind name group kept=()
	file=$(at "$ACCOUNTS_FILE")
	if [ ! -f "$file" ]; then
		warn "The users $SERVER_USER and $ASTERISK_USER stay: this install did not note whether it made them. Remove them with userdel if nothing else uses them."
		return 0
	fi
	# Memberships first, then the users, then their groups
	while read -r kind name group; do
		[ "$kind" = member ] || continue
		id -u "$name" >/dev/null 2>&1 && gpasswd -d "$name" "$group" >/dev/null 2>&1 || true
	done <"$file"
	while read -r kind name _; do
		[ "$kind" = user ] || continue
		if id -u "$name" >/dev/null 2>&1; then
			userdel "$name" >/dev/null 2>&1 || warn "Could not remove the user $name."
		fi
	done <"$file"
	while read -r kind name _; do
		[ "$kind" = group ] || continue
		if getent group "$name" >/dev/null 2>&1; then
			groupdel "$name" >/dev/null 2>&1 || true
		fi
	done <"$file"
	for name in "$SERVER_USER" "$ASTERISK_USER"; do
		grep -qx "user $name" "$file" || kept+=("$name")
	done
	[ ${#kept[@]} -eq 0 ] || ok "Kept the user(s) ${kept[*]}: they were there before the install."
	rm -f "$file"
}

cmd_uninstall() {
	need_root
	need_systemd
	installed || [ -d "$(at "$DATA")" ] || die "NeoPBX is not installed natively on this machine."
	if [ "$PURGE" = true ]; then
		ask "Remove NeoPBX and DELETE its data ($DATA, $MEDIA, $AST_ETC, $AST_LIB, $AST_SPOOL), its settings ($ETC) and the system users it made?" ||
			die "Nothing removed."
	else
		ask "Remove NeoPBX? The data in $DATA, $MEDIA, $AST_ETC, $AST_LIB and $AST_SPOOL and the settings in $ETC stay." ||
			die "Nothing removed."
	fi
	local unit
	# The helper and its table
	remove_firewall
	for unit in "$UPDATE_PATH" "$UPDATE_SERVICE" "$REALNET_TIMER" "$REALNET_SERVICE" "$LOGROTATE_TIMER" "$LOGROTATE_SERVICE" "$SERVER_UNIT" "$ASTERISK_UNIT" "$KEEPER_UNIT" "$KEEPER_UNIT_B" "$SIP_UNIT" "$LIVEKIT_UNIT" "$VALKEY_UNIT"; do
		systemctl disable --now "$unit" >/dev/null 2>&1 || true
		rm -f "$(at "$UNIT_DIR/$unit")"
		systemctl reset-failed "$unit" >/dev/null 2>&1 || true
	done
	systemctl daemon-reload
	# The keeper's socket folder outlives its unit (RuntimeDirectoryPreserve)
	rm -rf "$(at "$KEEPER_RUN")"
	# The script runs from $OPT; bash keeps the file it opened
	rm -rf "$(at "$OPT")" "$(at "$CLI")" "$(at "$LOGROTATE")" "$(at "$LOGROTATE_STATE")" "$(at "$AST_LOG")" "$(at "$AST_CACHE")" "$(at "$SOUNDS")"
	# /usr/share/neopbx, which the install made for the sound packs
	rmdir "$(at "${SOUNDS%/*}")" 2>/dev/null || true
	if [ "$PURGE" = true ]; then
		# The notes of what the install made are in $ETC
		remove_users
		rm -rf "$(at "$DATA")" "$(at "$MEDIA")" "$(at "$ETC")" "$(at "$AST_ETC")" "$(at "$AST_LIB")" "$(at "$AST_SPOOL")"
		ok "NeoPBX and its data are removed."
	else
		ok "NeoPBX is removed. Kept: $DATA, $MEDIA, $AST_ETC, $AST_LIB, $AST_SPOOL, $ETC and the users $SERVER_USER and $ASTERISK_USER; an install uses them again."
	fi
}

cmd_owner_password() {
	need_root
	local file
	file=$(at "$DATA/$FIRST_PASSWORD_FILE")
	[ -f "$file" ] || die "There is no first owner password in $DATA/$FIRST_PASSWORD_FILE." \
		"It was deleted, or the install left the owner account to the console's first-run page." \
		"A new password for an account: sudo neopbx local reset-password USERNAME"
	cat "$file"
}

# one_at_a_time: one command that changes something at a time, the update service
# of the console included (neopbx-server/update_lock.go; not those of 1.0.0 to
# 1.1.0-rc.2). The lock ends with the script.
MANAGER_LOCK=/run/neopbx-manager.lock
one_at_a_time() {
	[ "$(id -u)" = 0 ] || return 0
	exec 9>"$(at "$MANAGER_LOCK")" || die "Could not open $MANAGER_LOCK."
	flock -n 9 || die "Another run of neopbx.sh or an update from the console is at work. Nothing changed." \
		"Wait until it is through, then run this again. It shows with: ps -ef | grep neopbx; journalctl -u $UPDATE_SERVICE"
}

main() {
	parse_args "$@"
	case "$COMMAND" in
	install | update | rollback | stop | start | uninstall) one_at_a_time ;;
	esac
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
	realnet-timer) cmd_realnet_timer ;;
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
