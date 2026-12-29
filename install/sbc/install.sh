#!/bin/sh
#
# Installs the NeoPBX remote site gateway, neopbx-sbc, on Debian 12 or 13,
# Ubuntu 22.04 or 24.04, or Raspberry Pi OS (64-bit or 32-bit), and pairs
# it with a site made in the console (docs/sbc.md). The console shows the
# whole line:
#
#   curl -fsSL https://raw.githubusercontent.com/neo-stk/neopbx/main/install/sbc/install.sh |
#     sudo sh -s -- --version 0.0.80 --server https://pbx.example.com --code KQ7M-2XJD-...
#
# What it does: puts the binary for this machine (amd64, arm64 or armv7)
# into /usr/local/bin, makes the system user neopbx-sbc, writes the unit
# neopbx-sbc.service, pairs (the state goes to /var/lib/neopbx-sbc, 0600
# in a folder of 0700) and starts the gateway. Run again, it replaces the
# binary and the unit and keeps the pairing.
#
# The binary comes from ghcr.io/neo-stk/neopbx:<version>-sbc-linux-<arch>,
# where the publish workflow puts it, and is checked against the digest the
# registry names for it. --from installs a binary you have instead.

set -eu

BIN=/usr/local/bin/neopbx-sbc
UNIT=/etc/systemd/system/neopbx-sbc.service
STATE=/var/lib/neopbx-sbc
USER_NAME=neopbx-sbc
REGISTRY=ghcr.io
REPO=neo-stk/neopbx

usage() {
	cat <<'EOF'
Usage: install.sh [--version V | --from FILE] [--server URL --code CODE [--pin sha256:HEX]] [--no-start]
       install.sh --uninstall [--purge]

  --version V       The gateway of this NeoPBX version (the console's line names the server's)
  --from FILE       Install this neopbx-sbc binary instead of downloading one
  --server URL      The console's address, as the console shows it
  --code CODE       The one-time pairing code from the console
  --pin sha256:HEX  The pin of the server's certificate, for a server without a public one
  --no-start        Install and pair, but leave the service stopped
  --uninstall       Stop and remove the gateway; its pairing stays unless --purge
  --purge           With --uninstall: remove the pairing too
EOF
}

die() {
	printf 'neopbx-sbc install: %s\n' "$*" >&2
	exit 1
}

step() {
	printf '==> %s\n' "$*"
}

VERSION=
FROM=
SERVER=
CODE=
PIN=
START=yes
UNINSTALL=no
PURGE=no

while [ $# -gt 0 ]; do
	case "$1" in
	--version) VERSION=${2:?--version needs a value}; shift 2 ;;
	--from) FROM=${2:?--from needs a file}; shift 2 ;;
	--server) SERVER=${2:?--server needs a value}; shift 2 ;;
	--code) CODE=${2:?--code needs a value}; shift 2 ;;
	--pin) PIN=${2:?--pin needs a value}; shift 2 ;;
	--no-start) START=no; shift ;;
	--uninstall) UNINSTALL=yes; shift ;;
	--purge) PURGE=yes; shift ;;
	-h | --help) usage; exit 0 ;;
	*) usage >&2; die "unknown option $1" ;;
	esac
done

[ "$(id -u)" = 0 ] || die "run it as root (sudo sh -s -- ...)."
command -v systemctl >/dev/null 2>&1 || die "this system has no systemd."

if [ "$UNINSTALL" = yes ]; then
	step "Stopping and removing the gateway"
	systemctl disable --now neopbx-sbc.service >/dev/null 2>&1 || true
	rm -f "$UNIT" "$BIN"
	systemctl daemon-reload
	if [ "$PURGE" = yes ]; then
		rm -rf "$STATE"
		if id "$USER_NAME" >/dev/null 2>&1; then userdel "$USER_NAME" 2>/dev/null || true; fi
		step "Removed, with the pairing"
	else
		step "Removed. The pairing stays in $STATE; --uninstall --purge removes it"
	fi
	exit 0
fi

if [ -n "$CODE" ] && [ -z "$SERVER" ]; then die "--code goes with --server."; fi
if [ -n "$SERVER" ] && [ -z "$CODE" ]; then die "--server goes with --code."; fi
[ -n "$FROM" ] || [ -n "$VERSION" ] || die "name the version with --version, or a binary with --from."

# The machine's architecture as the builds name it
arch() {
	a=
	if command -v dpkg >/dev/null 2>&1; then a=$(dpkg --print-architecture); fi
	[ -n "$a" ] || a=$(uname -m)
	case "$a" in
	amd64 | x86_64) echo amd64 ;;
	arm64 | aarch64) echo arm64 ;;
	armhf | armv7l | armv7) echo armv7 ;;
	*) die "there is no gateway build for $a; it runs on amd64, arm64 and armv7." ;;
	esac
}

TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
trap 'exit 1' INT TERM

# download VERSION ARCH OUT fetches the build from the registry and checks
# it against the digest the registry names for it.
download() {
	tag=$1-sbc-linux-$2
	command -v curl >/dev/null 2>&1 || die "curl is missing: apt-get install curl"
	token=$(curl -fsS --max-time 30 "https://$REGISTRY/token?scope=repository:$REPO:pull" |
		sed -n 's/.*"token":"\([^"]*\)".*/\1/p') || true
	[ -n "$token" ] || die "$REGISTRY gives no download token; check the machine's internet access."
	manifest=$(curl -fsS --max-time 30 -H "Authorization: Bearer $token" \
		-H "Accept: application/vnd.oci.image.manifest.v1+json" \
		"https://$REGISTRY/v2/$REPO/manifests/$tag") ||
		die "there is no gateway $tag on $REGISTRY. Is the version right? A server built by hand needs --from."
	digest=$(printf '%s' "$manifest" | tr -d ' \n' |
		sed -n 's/.*"layers":\[{[^]]*"digest":"\(sha256:[0-9a-f]\{64\}\)".*/\1/p')
	[ -n "$digest" ] || die "$REGISTRY answered an unexpected manifest for $tag."
	curl -fL --retry 3 --max-time 600 -sS -H "Authorization: Bearer $token" -o "$3" \
		"https://$REGISTRY/v2/$REPO/blobs/$digest" || die "the download of $tag failed."
	got=sha256:$(sha256sum "$3" | cut -d' ' -f1)
	[ "$got" = "$digest" ] || die "the download of $tag is $got, the registry names $digest."
}

ARCH=$(arch)
if [ -n "$FROM" ]; then
	[ -f "$FROM" ] || die "$FROM does not exist."
	cp "$FROM" "$TMP/neopbx-sbc"
else
	step "Downloading the gateway $VERSION for linux/$ARCH"
	download "$VERSION" "$ARCH" "$TMP/neopbx-sbc"
fi
# Tried where it will live: /tmp may not allow running programs
install -m 0755 "$TMP/neopbx-sbc" "$BIN.new"
"$BIN.new" version >/dev/null 2>&1 || {
	rm -f "$BIN.new"
	die "the binary does not run on this machine ($ARCH)."
}
step "Installing $("$BIN.new" version)"
was_active=no
if systemctl is-active --quiet neopbx-sbc.service; then was_active=yes; fi
mv -f "$BIN.new" "$BIN"

if ! id "$USER_NAME" >/dev/null 2>&1; then
	nologin=/usr/sbin/nologin
	[ -x "$nologin" ] || nologin=/bin/false
	useradd --system --user-group --no-create-home --home-dir "$STATE" --shell "$nologin" "$USER_NAME"
fi

# The unit: the same text as install/sbc/neopbx-sbc.service
cat >"$UNIT.new" <<'UNIT'
# The NeoPBX remote site gateway (docs/sbc.md). install/sbc/install.sh
# writes this unit to /etc/systemd/system; a test keeps the copy in the
# script equal to this file.
[Unit]
Description=NeoPBX remote site gateway
Documentation=https://github.com/neo-stk/neopbx/blob/main/docs/sbc.md
After=network-online.target
Wants=network-online.target
# Not paired yet: nothing to run. neopbx-sbc pair writes the file.
ConditionPathExists=/var/lib/neopbx-sbc/state.json

[Service]
Type=simple
User=neopbx-sbc
Group=neopbx-sbc
Environment=SBC_STATE_DIR=/var/lib/neopbx-sbc
ExecStart=/usr/local/bin/neopbx-sbc run
Restart=always
RestartSec=5
# 2 is a wrong flag, 3 a gateway without state: a restart does not help
RestartPreventExitStatus=2 3
StateDirectory=neopbx-sbc
StateDirectoryMode=0700
UMask=0077
# Ports below 1024 without root, such as 80 for phones that probe plain HTTP
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectSystem=strict
ProtectHome=yes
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

[Install]
WantedBy=multi-user.target
UNIT
chmod 0644 "$UNIT.new"
mv -f "$UNIT.new" "$UNIT"
systemctl daemon-reload
systemctl enable neopbx-sbc.service >/dev/null 2>&1

if [ -n "$CODE" ]; then
	step "Pairing with $SERVER"
	set -- --state-dir "$STATE" --server "$SERVER" --code "$CODE"
	if [ -n "$PIN" ]; then set -- "$@" --pin "$PIN"; fi
	"$BIN" pair "$@" || die "the pairing failed (above). Make a new code in the console and run this again."
fi

if [ -f "$STATE/state.json" ]; then
	chown -R "$USER_NAME:$USER_NAME" "$STATE"
	chmod 0700 "$STATE"
	# The gateway may put a link in its folder: its account sets the mode,
	# which reaches nothing but its own
	setpriv --reuid="$(id -u "$USER_NAME")" --regid="$(id -g "$USER_NAME")" --clear-groups chmod 0600 "$STATE/state.json" ||
		die "$STATE/state.json is not the gateway's own file. Remove it and pair the gateway again."
	if [ "$START" = yes ]; then
		step "Starting the gateway"
		systemctl restart neopbx-sbc.service
		step "Done. neopbx-sbc status shows the tunnel; the console's site page shows the gateway"
	else
		if [ "$was_active" = yes ]; then systemctl stop neopbx-sbc.service; fi
		step "Done. Start it with: systemctl start neopbx-sbc"
	fi
else
	step "Installed, not paired. Make a site in the console, choose Pair a gateway and run its line"
fi
