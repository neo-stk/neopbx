#!/bin/bash
#
# The native install from start to end, on this machine, as root, with
# systemd: install from the files in FIRST, sign in, update to the second
# server build in SECOND, roll back and forward, stop the server alone,
# update to a broken binary and see it rolled back, update Asterisk to a
# changed tarball, uninstall, install again over the kept data, purge. At
# the end no file of the install is left but the data, and after the purge
# not even that.
#
# It takes the ports 80, 443, 3376, 5060, 5061, 8088 and 10000-10999 and writes to
# /etc, /opt and /var: run it in a throwaway container or machine only.
# install/test/native-container.sh runs it in a systemd container.
#
#   install/test/native-e2e.sh FIRST SECOND
#
# FIRST holds a server binary and an Asterisk tarball as install.sh --native
# --from takes them, SECOND another build of the server binary (with its
# .sha256). Any line with ERROR in the units' journal fails the test, unless
# it matches a pattern in log-allow.txt next to this script.

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
first=$(cd "${1:?usage: native-e2e.sh FIRST SECOND}" && pwd)
second=$(cd "${2:?usage: native-e2e.sh FIRST SECOND}" && pwd)
manager=/opt/neopbx/neopbx.sh
work=$(mktemp -d /var/tmp/neopbx-e2e.XXXXXX)
BASE=http://127.0.0.1:3376
SERVER=neopbx-server.service
ASTERISK=neopbx-asterisk.service
KEEPER=neopbx-sip-keeper.service
KEEPER_B=neopbx-sip-keeper-b.service
since=$(date '+%Y-%m-%d %H:%M:%S')

step() { printf '\n=== %s\n' "$*"; }
pass() { printf 'ok   %s\n' "$*"; }
fail() {
	printf 'FAIL %s\n' "$*" >&2
	journalctl -u "$SERVER" -u "$ASTERISK" -n 80 --no-pager >&2 || true
	exit 1
}

arch=$(uname -m)
case "$arch" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac

# one DIR PATTERN: the one file in DIR that matches
one() {
	local f
	for f in "$1"/$2; do
		[ -f "$f" ] && printf '%s\n' "$f" && return
	done
	fail "no $2 in $1"
}
server_a=$(one "$first" "neopbx-server-*-linux-$arch")
tarball_a=$(one "$first" "neopbx-asterisk-*-linux-$arch.tar.gz")
server_b=$(one "$second" "neopbx-server-*-linux-$arch")
sum() { sha256sum "$1" | cut -d' ' -f1; }
[ "$(sum "$server_a")" != "$(sum "$server_b")" ] || fail "the two server builds are the same file"

# build DIR SERVER TARBALL: a folder as --from takes it
build() {
	mkdir -p "$1"
	cp "$2" "$1/$(basename "$2")"
	cp "$3" "$1/$(basename "$3")"
	(cd "$1" && sha256sum "$(basename "$2")" >"$(basename "$2").sha256" &&
		sha256sum "$(basename "$3")" >"$(basename "$3").sha256")
}

# files: every file and folder of the system the install may touch, for
# the check that nothing is left behind. What the system changes by itself
# during the test stays out: its state folders, and /var/backups, where
# Debian's dpkg-db-backup writes around midnight (#1326).
files() {
	find / -xdev \( -path /proc -o -path /sys -o -path /dev -o -path /run -o -path /tmp \
		-o -path /var/tmp -o -path /var/log/journal -o -path /var/lib/systemd -o -path /var/cache/apt \
		-o -path /var/lib/apt -o -path /var/cache/debconf -o -path /var/cache/ldconfig -o -path /root \
		-o -path /var/lib/logrotate -o -path /var/backups \
		-o -path /src -o -path /artifacts \) -prune -o -print 2>/dev/null | LC_ALL=C sort
}

# What useradd and userdel leave: the backup copies of the user files
user_backups='^/etc/(passwd|group|shadow|gshadow)-$|^/var/log/(lastlog|faillog)$'

pid() { systemctl show -p MainPID --value "$1"; }
mode() { stat -c '%U:%G %a' "$1"; }
ast() { timeout 10 /opt/neopbx/asterisk/sbin/asterisk -C /etc/asterisk/asterisk.conf -rx "$1"; }
# moh_files: how many files Asterisk lists in the default music on hold
# class
moh_files() { ast "moh show files" | awk '/^Class: /{c=($2=="default")} c && /File:/{n++} END{print n+0}'; }
moh_listed() { [ "$(moh_files)" -gt 0 ]; }

# wait_for WHAT SECONDS COMMAND...: until the command succeeds
wait_for() {
	local what=$1 seconds=$2 i
	shift 2
	for ((i = 0; i < seconds; i++)); do
		"$@" >/dev/null 2>&1 && return 0
		sleep 1
	done
	fail "$what (waited $seconds s)"
}

connected() { grep -q '"asterisk":"connected"' <<<"$(curl -fsS "$BASE/api/health")"; }
owner_password() { sed -n 's/^Password: *//p' /var/lib/neopbx/first-owner-password; }

sign_in() {
	local state csrf
	rm -f "$work/jar"
	state=$(curl -fsS -c "$work/jar" -b "$work/jar" "$BASE/api/auth/state")
	grep -q '"setup_needed":false' <<<"$state" || fail "the setup is still open after the install: $state"
	csrf=$(sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p' <<<"$state")
	printf '{"username":"owner","password":"%s"}' "$(owner_password)" |
		curl -fsS -c "$work/jar" -b "$work/jar" -H 'Content-Type: application/json' -H "X-CSRF-Token: $csrf" \
			--data-binary @- "$BASE/api/auth/login" >"$work/login" || fail "sign-in as owner failed"
	grep -q '"username":"owner"' "$work/login" || fail "sign-in answered $(cat "$work/login")"
}

failsafe_loaded() {
	local ctx
	for ctx in neopbx-failsafe-devices neopbx-failsafe-inbound; do
		grep -q "created by 'pbx_config'" <<<"$(ast "dialplan show $ctx")" || return 1
	done
}

# hold_keeper: one connection of the SIP keeper held, as for a web caller's
# call, until release_keeper
hold_keeper() {
	python3 "$here/keeper-hold.py" /run/neopbx-sip-keeper/sock "$(id -u neopbx)" >"$work/hold.out" 2>&1 &
	holder=$!
	for _ in $(seq 1 15); do
		grep -qx held "$work/hold.out" && return
		sleep 1
	done
	fail "the SIP keeper took no connection: $(cat "$work/hold.out")"
}
release_keeper() {
	kill "$holder"
	wait "$holder" 2>/dev/null || true
}
# keeper_held [SOCKET]: what the keeper at SOCKET (the first slot's) holds
keeper_held() { runuser -u neopbx -- /opt/neopbx/bin/neopbx-server sip-keeper status --socket "${1:-/run/neopbx-sip-keeper/sock}"; }
# keepers_active: how many of the two keeper units run
keepers_active() {
	local n=0 unit
	for unit in "$KEEPER" "$KEEPER_B"; do ! systemctl is-active --quiet "$unit" || n=$((n + 1)); done
	echo "$n"
}

# status_of PID FIELD: a line of /proc/PID/status, without its name
status_of() { sed -n "s/^$2:[[:space:]]*//p" "/proc/$1/status"; }

step "the system before the install"
files >"$work/files-before"
pass "$(wc -l <"$work/files-before") paths"

step "install"
build "$work/a" "$server_a" "$tarball_a"
# Straight from FIRST, which native-container.sh mounts read-only, as an
# air-gapped machine has the files on read-only media
bash "$repo/install/install.sh" --native --from "$first" --yes 2>&1 | tee "$work/install.out"
systemctl is-active --quiet "$SERVER" || fail "the server unit is not active"
systemctl is-active --quiet "$ASTERISK" || fail "the Asterisk unit is not active"
systemctl is-enabled --quiet "$SERVER" || fail "the server unit is not enabled"
systemctl is-enabled --quiet "$ASTERISK" || fail "the Asterisk unit is not enabled"
[ "$(systemctl show -p NRestarts --value "$SERVER")" = 0 ] || fail "the server restarted on the first start"
[ "$(systemctl show -p NRestarts --value "$ASTERISK")" = 0 ] || fail "Asterisk restarted on the first start"
wait_for "the server's link to Asterisk" 60 connected
pass "both units are active and enabled, started once; GET /api/health says asterisk connected"
systemctl is-active --quiet "$KEEPER" || fail "the SIP keeper's unit is not active"
systemctl is-enabled --quiet "$KEEPER" || fail "the SIP keeper's unit is not enabled"
[ "$(keeper_held)" = 0 ] || fail "the SIP keeper does not say it holds 0 connections: $(keeper_held 2>&1)"
systemctl cat "$KEEPER_B" >/dev/null 2>&1 || fail "the SIP keeper's second slot has no unit"
systemctl is-active --quiet "$KEEPER_B" && fail "the SIP keeper's second slot runs before any update"
pass "the SIP keeper runs, is enabled and holds nothing; its second slot waits for an update"

step "units"
for unit in "$SERVER" "$ASTERISK"; do
	for want in NoNewPrivileges=yes ProtectSystem=strict ProtectHome=yes PrivateTmp=yes Restart=always; do
		[ "$(systemctl show -p "${want%%=*}" --value "$unit")" = "${want#*=}" ] || fail "$unit: ${want%%=*} is not ${want#*=}"
	done
done
for dep in Requires BindsTo PartOf Requisite Wants; do
	grep -q neopbx-asterisk <<<"$(systemctl show -p "$dep" --value "$SERVER")" &&
		fail "the server unit names Asterisk in $dep, so stopping the server could stop it"
done
grep -q '/opt/neopbx/asterisk/sbin/asterisk ' <<<"$(systemctl show -p ExecStart --value "$ASTERISK")" ||
	fail "the Asterisk unit does not start Asterisk through the tarball's launcher"
pass "both units are hardened, restart always, and the server's does not hold on to Asterisk"
for unit in "$KEEPER" "$KEEPER_B"; do
	for want in NoNewPrivileges=yes ProtectSystem=strict ProtectHome=yes PrivateTmp=yes Restart=on-failure User=neopbx RuntimeDirectoryPreserve=yes; do
		[ "$(systemctl show -p "${want%%=*}" --value "$unit")" = "${want#*=}" ] || fail "$unit: ${want%%=*} is not ${want#*=}"
	done
	for dep in Requires BindsTo PartOf Requisite; do
		grep -q neopbx-server <<<"$(systemctl show -p "$dep" --value "$unit")" &&
			fail "the SIP keeper's unit $unit names the server in $dep, so the server's restart could stop it"
	done
done
pass "the SIP keeper's unit is hardened, runs as neopbx and does not follow the server"

step "users, folders, owners and modes"
[ "$(id -u neopbx)" = 5061 ] && [ "$(id -u asterisk)" = 5060 ] || fail "the users have ids $(id -u neopbx) and $(id -u asterisk)"
grep -qw asterisk <<<"$(id -nG neopbx)" || fail "neopbx is not in the group asterisk"
[ "$(mode /var/lib/neopbx)" = "neopbx:neopbx 700" ] || fail "/var/lib/neopbx is $(mode /var/lib/neopbx)"
# The first-run setup asked for a code (#135): the install sent it and
# removed it once the owner existed
grep -qx 'NEOPBX_SETUP_CODE_FILE=/etc/neopbx/setup-code' /etc/neopbx/neopbx.env || fail "the settings do not ask for a setup code"
[ ! -e /etc/neopbx/setup-code ] || fail "the setup code is still there after the owner was made"
[ "$(mode /etc/asterisk)" = "neopbx:asterisk 2750" ] || fail "/etc/asterisk is $(mode /etc/asterisk)"
[ "$(mode /var/lib/neopbx-media)" = "neopbx:asterisk 2750" ] || fail "/var/lib/neopbx-media is $(mode /var/lib/neopbx-media)"
[ "$(mode /usr/share/neopbx/sounds)" = "root:root 755" ] || fail "/usr/share/neopbx/sounds is $(mode /usr/share/neopbx/sounds)"
# Asterisk plays prompts and music on hold from the media folder the
# server fills
[ -d /var/lib/neopbx-media/moh ] || fail "the server made no music on hold folder in /var/lib/neopbx-media"
runuser -u asterisk -- ls /var/lib/neopbx-media/moh >/dev/null || fail "Asterisk cannot read the media folder"
music=$(readlink -f /var/lib/neopbx-media/moh/default)
[ "$(mode "$music")" = "neopbx:asterisk 2750" ] || fail "the music folder is $(mode "$music")"
wait_for "Asterisk to list the default music on hold" 30 moh_listed
for d in /var/lib/asterisk /var/spool/asterisk /var/log/asterisk /var/cache/asterisk /run/asterisk; do
	[ "$(mode "$d")" = "asterisk:asterisk 750" ] || fail "$d is $(mode "$d")"
done
[ "$(mode /etc/asterisk/asterisk.conf)" = "neopbx:asterisk 640" ] || fail "asterisk.conf is $(mode /etc/asterisk/asterisk.conf)"
[ "$(mode /etc/asterisk/custom)" = "neopbx:asterisk 2750" ] || fail "custom/ is $(mode /etc/asterisk/custom)"
[ "$(mode /var/lib/neopbx/first-owner-password)" = "neopbx:neopbx 600" ] || fail "the password file is $(mode /var/lib/neopbx/first-owner-password)"
[ "$(mode /var/lib/neopbx/ari-password)" = "neopbx:neopbx 600" ] || fail "ari-password is $(mode /var/lib/neopbx/ari-password)"
[ "$(mode /etc/neopbx/neopbx.env)" = "root:neopbx 640" ] || fail "the settings file is $(mode /etc/neopbx/neopbx.env)"
[ "$(mode /opt/neopbx/bin/neopbx-server)" = "root:root 755" ] || fail "the binary is $(mode /opt/neopbx/bin/neopbx-server)"
[ "$(mode /run/asterisk/asterisk.ctl)" = "asterisk:asterisk 660" ] || fail "the control socket is $(mode /run/asterisk/asterisk.ctl)"
[ -z "$(find /opt/neopbx/asterisk \( -type f -o -type d \) -perm /022 -print -quit)" ] || fail "files of the Asterisk tree are writable by others than root"
grep -q '^NEOPBX_METRICS=' <<<"$(sed -n 's/^# *//p' /etc/neopbx/neopbx.env)" || fail "the settings file lacks the server's settings"
pass "users, groups, folders and files have the owners and modes docs/install.md names"

step "processes"
spid=$(pid "$SERVER")
apid=$(pid "$ASTERISK")
[ "$(status_of "$spid" Uid | awk '{print $1}')" = 5061 ] || fail "the server does not run as neopbx"
grep -qw 5060 <<<"$(status_of "$spid" Groups)" || fail "the server is not in Asterisk's group"
[ "$(status_of "$spid" NoNewPrivs)" = 1 ] || fail "the server may gain privileges"
# HTTPS on 443 and 80 as in the Docker install (#207): CAP_NET_BIND_SERVICE
# alone, ambient, and nothing else
[ "$(status_of "$spid" CapEff)" = 0000000000000400 ] || fail "the server holds $(status_of "$spid" CapEff), not CAP_NET_BIND_SERVICE alone"
[ "$(status_of "$spid" CapAmb)" = 0000000000000400 ] || fail "the server's ambient capabilities are $(status_of "$spid" CapAmb), not CAP_NET_BIND_SERVICE"
[ "$(status_of "$apid" Uid | awk '{print $1}')" = 5060 ] || fail "Asterisk does not run as asterisk"
[ "$(status_of "$apid" CapEff)" = 0000000000000000 ] || fail "Asterisk holds capabilities"
grep -q "OPENSSL_CONF=/opt/neopbx/asterisk/share/neopbx/openssl.cnf" <<<"$(tr '\0' '\n' <"/proc/$apid/environ")" ||
	fail "Asterisk runs without the launcher's OpenSSL settings"
pass "the server as neopbx in Asterisk's group with CAP_NET_BIND_SERVICE alone, Asterisk as asterisk with its OpenSSL and no capability"
curl -fsSk --max-time 10 https://127.0.0.1/api/health >/dev/null || fail "the server does not answer HTTPS on 443"
redirect=$(curl -sS -o /dev/null -w '%{http_code} %{redirect_url}' --max-time 10 http://127.0.0.1/api/health || true)
[ "$redirect" = "301 https://127.0.0.1/api/health" ] || fail "port 80 does not send to HTTPS: $redirect"
plain=$(ss -Hltn 'sport = :3376' | awk '{print $4}' | sort -u | xargs)
[ "$plain" = 127.0.0.1:3376 ] || fail "plain HTTP listens on $plain, not on the loopback alone"
pass "a new native install serves HTTPS on 443, sends port 80 to it, and keeps plain HTTP on the loopback"

step "the owner account and the command line"
password=$(owner_password)
[ ${#password} -ge 16 ] || fail "no password in the first owner password file"
grep -qF "$password" "$work/install.out" && fail "the installer printed the owner password"
grep -qF "$password" <<<"$(journalctl -u "$SERVER" -u "$ASTERISK" --no-pager --since "$since")" &&
	fail "the owner password is in the journal"
[ "$(bash "$manager" owner-password | sed -n 's/^Password: *//p')" = "$password" ] || fail "owner-password does not print it"
sign_in
[ "$(command -v neopbx)" = /usr/local/bin/neopbx ] || fail "neopbx is not on the PATH"
neopbx local migrate --status >"$work/migrate.out" 2>&1 || fail "neopbx local migrate --status: $(cat "$work/migrate.out")"
[ -z "$(find /var/lib/neopbx -user root -print -quit)" ] || fail "neopbx local left files owned by root in the data folder"
pass "signed in as owner with the password from the file; it is in no log; neopbx local runs as neopbx"

step "a backup and a restore by root, from files only root may read (#3191)"
(umask 077; echo a-passphrase-for-the-test >"$work/passphrase")
as_root() { NEOPBX_ENV_FILE=/etc/neopbx/neopbx.env /opt/neopbx/bin/neopbx-server "$@"; }
as_root backup --name root --passphrase-file "$work/passphrase" >"$work/backup.out" 2>&1 || fail "backup as root: $(cat "$work/backup.out")"
file=$(sed -n 's/^Wrote \(.*\) ([0-9]* bytes).*/\1/p' "$work/backup.out")
cp "$file" "$work/root.tar"
chown root:root "$work/root.tar"
chmod 0600 "$work/root.tar"
# A nightly job of root's, into a folder that is root's alone
nightly=/root/neopbx-e2e-nightly
as_root backup --out "$nightly/backups" >"$work/backup.out" 2>&1 || fail "backup --out as root: $(cat "$work/backup.out")"
[ "$(stat -c '%U %a' "$nightly"/backups/*)" = "root 600" ] || fail "backup --out as root left: $(ls -lA "$nightly/backups")"
rm -rf "$nightly"
# The same below a folder of root's in /var/tmp, where everybody may write
as_root backup --out "$work/nightly" >"$work/backup.out" 2>&1 || fail "backup --out below /var/tmp: $(cat "$work/backup.out")"
[ "$(stat -c '%U %a' "$work"/nightly/*)" = "root 600" ] || fail "backup --out below /var/tmp left: $(ls -lA "$work/nightly")"
# Into the server's own folder the file is the server's, and its list has it
as_root backup --name listed --out /var/lib/neopbx/backups >"$work/backup.out" 2>&1 || fail "backup --out into the backup folder: $(cat "$work/backup.out")"
[ -z "$(find /var/lib/neopbx -user root -print -quit)" ] || fail "the backup left files owned by root"
as_root backup list >"$work/list.out" 2>&1 || fail "backup list as root: $(cat "$work/list.out")"
grep -q listed "$work/list.out" || fail "the list misses the backup root made: $(cat "$work/list.out")"
systemctl stop "$SERVER"
# What a restore by root left up to 1.2.0
chown root:root /var/lib/neopbx/neopbx.db /var/lib/neopbx/secret /var/lib/neopbx/backups
as_root restore "$work/root.tar" --passphrase-file "$work/passphrase" --yes >"$work/restore.out" 2>&1 || fail "restore as root: $(cat "$work/restore.out")"
[ -z "$(find /var/lib/neopbx -user root -print -quit)" ] || fail "the restore left files owned by root"
systemctl start "$SERVER"
wait_for "the server on the restored data" 60 connected
sign_in
pass "the server runs on what root restored, and nothing of it is root's"

status=$(curl -fsS -b "$work/jar" "$BASE/api/pbx/status")
grep -q '"connected":true' <<<"$status" || fail "pbx status: not connected: $status"
grep -q '"matches_disk":true' <<<"$status" || fail "pbx status: the files differ from the applied revision: $status"
grep -q '"restart":{"needed":false' <<<"$status" || fail "pbx status: Asterisk needs a restart after the install: $status"
failsafe_loaded || fail "the failsafe dialplan is not loaded"
bash "$manager" status >"$work/status.out" 2>&1
grep -q 'Calls:    0 up' "$work/status.out" || fail "status does not count the calls: $(cat "$work/status.out")"
pass "GET /api/pbx/status connected and matching the disk, the failsafe loaded, status counts the calls"

step "Asterisk restarts in place over its control socket, as the server restarts it"
apid=$(pid "$ASTERISK")
ast 'core restart now' >/dev/null || true
sleep 3
wait_for "Asterisk after core restart now" 60 sh -c "/opt/neopbx/asterisk/sbin/asterisk -C /etc/asterisk/asterisk.conf -rx 'core waitfullybooted' | grep -q 'fully booted'"
uptime=$(ast 'core show uptime seconds' | sed -n 's/^System uptime: *\([0-9]*\).*/\1/p')
[ -n "$uptime" ] && [ "$uptime" -lt 60 ] || fail "Asterisk did not restart (up for ${uptime:-?} seconds)"
[ "$(pid "$ASTERISK")" = "$apid" ] || fail "Asterisk did not restart in its own process (the unit's main process changed)"
[ "$(systemctl show -p NRestarts --value "$ASTERISK")" = 0 ] || fail "systemd had to start Asterisk again after core restart"
grep -q "OPENSSL_CONF=/opt/neopbx/asterisk/share/neopbx/openssl.cnf" <<<"$(tr '\0' '\n' <"/proc/$apid/environ")" ||
	fail "Asterisk lost the launcher's OpenSSL settings in the restart"
wait_for "the link after Asterisk's restart" 60 connected
pass "core restart now: the same process, through the launcher again, connected again"

step "Asterisk's log files: off by default, rotated when on"
[ -z "$(find /var/log/asterisk -type f -print -quit)" ] ||
	fail "Asterisk writes log files without NEOPBX_ASTERISK_LOG_FILES: $(ls /var/log/asterisk)"
grep -q 'Asterisk Ready' <<<"$(journalctl -u "$ASTERISK" --no-pager --since "$since")" ||
	fail "Asterisk's output does not reach the journal"
[ "$(systemctl show -p LogRateLimitBurst --value "$ASTERISK")" = 1000 ] ||
	fail "the Asterisk unit has no log rate limit"
systemctl is-active --quiet neopbx-asterisk-logrotate.timer || fail "the rotation timer is not active"
systemctl start neopbx-asterisk-logrotate.service
[ "$(systemctl show -p ConditionResult --value neopbx-asterisk-logrotate.service)" = no ] ||
	fail "the rotation ran without log files"
echo 'NEOPBX_ASTERISK_LOG_FILES=on' >>/etc/neopbx/neopbx.env
# With this restart: a music folder as a sound pack unpacked before #359
# left it, the server's own group and mode 750 (#1885)
chgrp -R neopbx "$music" && chmod 750 "$music"
ast "moh reload" >/dev/null
[ "$(moh_files)" = 0 ] || fail "Asterisk still lists music it cannot read: $(ast 'moh show files')"
systemctl restart "$SERVER"
wait_for "messages.log and security.log after NEOPBX_ASTERISK_LOG_FILES=on" 60 \
	test -f /var/log/asterisk/messages.log -a -f /var/log/asterisk/security.log
wait_for "the link after the server's restart" 60 connected
[ "$(mode "$music")" = "neopbx:asterisk 2750" ] || fail "the music folder after the restart is $(mode "$music")"
wait_for "the music on hold back in Asterisk after the restart" 30 moh_listed
pass "a music folder Asterisk could not read is put right by the server's restart"
systemctl start neopbx-asterisk-logrotate.service || fail "the rotation service failed"
[ "$(systemctl show -p ConditionResult --value neopbx-asterisk-logrotate.service)" = yes ] ||
	fail "the rotation service skipped the log files"
grep -q '/var/log/asterisk/messages.log' /var/lib/logrotate/neopbx-asterisk.status ||
	fail "the rotation service did not run logrotate on Asterisk's files"
logrotate -f /etc/logrotate.d/neopbx-asterisk || fail "logrotate refuses the rotation"
[ -f /var/log/asterisk/messages.log.1 ] || fail "messages.log was not rotated"
ast 'logger reload' >/dev/null
[ -f /var/log/asterisk/messages.log ] || fail "Asterisk did not open a new messages.log"
pass "no log files by default, output in the journal with a rate limit; with the setting on the files appear, the timer's run and logrotate rotate them and Asterisk opens new ones"

step "update to the second server build: Asterisk keeps running"
build "$work/b" "$server_b" "$tarball_a"
spid=$(pid "$SERVER")
apid=$(pid "$ASTERISK")
kpid=$(pid "$KEEPER")
hold_keeper
KEEPER_WAIT=4 bash "$manager" update --from "$work/b" 2>&1 | tee "$work/update-b.out"
[ "$(sum /opt/neopbx/bin/neopbx-server)" = "$(sum "$server_b")" ] || fail "the server binary is not the second build"
[ "$(sum /opt/neopbx/bin/neopbx-server.prev)" = "$(sum "$server_a")" ] || fail "the first build is not kept as .prev"
[ "$(pid "$SERVER")" != "$spid" ] || fail "the server was not restarted"
[ "$(pid "$ASTERISK")" = "$apid" ] || fail "Asterisk was restarted although its tarball did not change"
grep -q "Asterisk's tarball is unchanged" "$work/update-b.out" || fail "the update does not say Asterisk stays"
wait_for "the link after the update" 60 connected
pass "the server runs the second build, the first is kept, Asterisk ran on"
[ "$(pid "$KEEPER")" = "$kpid" ] || fail "the SIP keeper was restarted while it held a connection"
[ "$(keeper_held)" = 1 ] || fail "the SIP keeper lost the connection it held over the server's update"
# Two keepers side by side (#2319): the new binary in the second slot, the
# one before drained with its connection
systemctl is-active --quiet "$KEEPER_B" || fail "the update did not start the new keeper in the second slot"
[ "$(keeper_held /run/neopbx-sip-keeper/sock-b)" = 0 ] || fail "the new keeper does not answer: $(keeper_held /run/neopbx-sip-keeper/sock-b 2>&1)"
systemctl is-enabled --quiet "$KEEPER" && fail "the keeper before is still enabled after the update"
grep -q "The SIP keeper runs the new binary ($KEEPER_B); the one before ($KEEPER) ends once its 1 connection(s)" "$work/update-b.out" ||
	fail "the update does not say the keeper before ends with its connection"
grep -q '"draining":true' <<<"$(runuser -u neopbx -- /opt/neopbx/bin/neopbx-server sip-keeper status --json)" ||
	fail "the keeper before does not say it drains"
pass "the SIP keeper with a call ran on through the server's update with the same process, the new keeper beside it"
release_keeper
# The dropped connection waits 30 s for its browser; then the keeper before ends
for _ in $(seq 1 45); do
	systemctl is-active --quiet "$KEEPER" || break
	sleep 1
done
systemctl is-active --quiet "$KEEPER" && fail "the keeper before still runs once it holds nothing"
systemctl is-active --quiet "$KEEPER_B" || fail "the new keeper stopped with the one before"
pass "the keeper before ended once it held nothing; the new one runs"

step "rollback and forward again"
bash "$manager" rollback --yes
[ "$(sum /opt/neopbx/bin/neopbx-server)" = "$(sum "$server_a")" ] || fail "rollback did not bring the first build back"
wait_for "the link after the rollback" 60 connected
bash "$manager" rollback --yes
[ "$(sum /opt/neopbx/bin/neopbx-server)" = "$(sum "$server_b")" ] || fail "a second rollback did not go forward again"
[ "$(pid "$ASTERISK")" = "$apid" ] || fail "Asterisk was restarted by a rollback"
wait_for "the link after the second rollback" 60 connected
pass "rollback swaps the two builds, Asterisk ran on"
# Each rollback put the other build into the free keeper slot and drained
# the keeper before, which held nothing and ended
for _ in $(seq 1 15); do
	[ "$(keepers_active)" = 1 ] && break
	sleep 1
done
[ "$(keepers_active)" = 1 ] || fail "after the rollbacks $(keepers_active) SIP keepers run, not one"
[ "$(pid "$KEEPER")" != "$kpid" ] || fail "the SIP keeper still runs the first build once it holds nothing"
pass "the rollbacks move the keeper between its slots; one runs"

step "stop the server only: Asterisk keeps running with the failsafe"
bash "$manager" stop server
systemctl is-active --quiet "$SERVER" && fail "the server still runs"
sleep 15
systemctl is-active --quiet "$ASTERISK" || fail "Asterisk stopped with the server"
[ "$(pid "$ASTERISK")" = "$apid" ] || fail "Asterisk was restarted when the server stopped"
ast 'core waitfullybooted' | grep 'fully booted' >/dev/null || fail "Asterisk does not answer without the server"
failsafe_loaded || fail "the failsafe dialplan is gone without the server"
grep -qw neopbx <<<"$(ast 'ari show apps')" && fail "the ARI application is still registered without the server"
bash "$manager" start server
wait_for "the link after the start" 60 connected
sign_in
pass "Asterisk answered alone with the failsafe; the server came back"

step "update to a broken binary: rolled back"
mkdir -p "$work/broken"
cat >"$work/broken/neopbx-server-0.0.0-broken-linux-$arch" <<'EOF'
#!/bin/sh
# Says it is a server, then never starts
[ "${1:-}" = version ] && echo "neopbx-server 0.0.0-broken" && exit 0
[ "${1:-}" = env ] && exit 0
echo "broken on purpose" >&2
exit 1
EOF
chmod 0755 "$work/broken/neopbx-server-0.0.0-broken-linux-$arch"
(cd "$work/broken" && sha256sum "neopbx-server-0.0.0-broken-linux-$arch" >"neopbx-server-0.0.0-broken-linux-$arch.sha256")
cp "$work/b/$(basename "$tarball_a")" "$work/b/$(basename "$tarball_a").sha256" "$work/broken/"
if bash "$manager" update --from "$work/broken" --timeout 60 >"$work/update-broken.out" 2>&1; then
	cat "$work/update-broken.out"
	fail "the update to a broken binary reported success"
fi
cat "$work/update-broken.out"
grep -q 'rolled back' "$work/update-broken.out" || fail "the update does not say it rolled back"
[ "$(sum /opt/neopbx/bin/neopbx-server)" = "$(sum "$server_b")" ] || fail "the binary before is not back"
systemctl is-active --quiet "$SERVER" || fail "the server does not run after the rollback"
[ "$(pid "$ASTERISK")" = "$apid" ] || fail "Asterisk was restarted by the failed update"
wait_for "the link after the rollback" 60 connected
sign_in
pass "the broken binary never came up; the build before runs again with the same data"

step "update Asterisk to a changed tarball while no call is up"
mkdir -p "$work/c/x"
tar -xzf "$tarball_a" -C "$work/c/x"
echo "changed for the test" >"$work/c/x/opt/neopbx/asterisk/share/neopbx/e2e-changed.txt"
tarball_c=$work/c/$(basename "$tarball_a")
tar -C "$work/c/x" -czf "$tarball_c" opt
rm -rf "$work/c/x"
cp "$server_b" "$work/c/"
(cd "$work/c" && sha256sum "$(basename "$tarball_c")" >"$(basename "$tarball_c").sha256" &&
	sha256sum "$(basename "$server_b")" >"$(basename "$server_b").sha256")
spid=$(pid "$SERVER")
bash "$manager" update --from "$work/c" 2>&1 | tee "$work/update-c.out"
[ "$(pid "$ASTERISK")" != "$apid" ] || fail "Asterisk was not restarted with its new tarball"
[ "$(pid "$SERVER")" = "$spid" ] || fail "the server was restarted although its binary did not change"
[ -f /opt/neopbx/asterisk/share/neopbx/e2e-changed.txt ] || fail "the new Asterisk tree is not in place"
[ -d /opt/neopbx/asterisk.prev ] || fail "the Asterisk tree before is not kept"
wait_for "the link after Asterisk's update" 60 connected
failsafe_loaded || fail "the failsafe dialplan is not loaded after Asterisk's update"
pass "Asterisk runs the new tree, the old one is kept, the server reconnected"

# The firewall helper (decision P154b), switched on and off by update
# shellcheck source=install/test/sip-firewall.sh
. "$here/sip-firewall.sh"
FIREWALL=neopbx-sip-firewall.service
helper_table() { nft list table inet "$FW_TABLE"; }

FW_PASSWORD=$(owner_password)
# Debian 13 waits for the count of a quiet minute
! grep -qx 'VERSION_ID="13"' /etc/os-release || FW_QUIET_MINUTE=1
fw_log() { journalctl -u "$ASTERISK" -o cat --no-pager --since "@$1"; }
fw_restart() { systemctl restart "$ASTERISK"; }
fw_refuse_check module
fw_module_away fw_restart env
FW_QUIET_MINUTE=0 fw_refuse_check acl

step "the firewall helper: update --sip-firewall adds it, the server holds no right to the firewall"
[ "$(fw_mode)" = acl ] || fail "the Security page says $(fw_mode) before the helper runs"
bash "$manager" update --sip-firewall --from "$work/c" 2>&1 | tee "$work/update-fw.out"
systemctl is-active --quiet "$FIREWALL" || fail "the helper unit is not active"
[ "$(status_of "$(pid "$FIREWALL")" CapEff)" = 0000000000001000 ] ||
	fail "the helper holds $(status_of "$(pid "$FIREWALL")" CapEff), not CAP_NET_ADMIN alone"
[ "$(status_of "$(pid "$FIREWALL")" CapBnd)" = 0000000000001000 ] ||
	fail "the helper's bounding set is $(status_of "$(pid "$FIREWALL")" CapBnd)"
[ "$(status_of "$(pid "$FIREWALL")" Uid | cut -f1)" != 0 ] || fail "the helper runs as root"
wait_for "the link after the helper came" 60 connected
(( 16#$(status_of "$(pid "$SERVER")" CapBnd) & 16#1000 )) && fail "the server's bounding set holds CAP_NET_ADMIN"
[ "$(stat -c '%G %a' /run/neopbx-sip-firewall)" = "neopbx 750" ] ||
	fail "the socket's folder is $(mode /run/neopbx-sip-firewall)"
pass "the helper holds CAP_NET_ADMIN alone as a user of its own; the server holds none"
sign_in
FW_SERVER_UID=$(id -u neopbx)
FW_PASSWORD=$(owner_password)
fw_check helper_table

step "the firewall helper: update --no-sip-firewall removes it and its table"
bash "$manager" update --no-sip-firewall --from "$work/c" 2>&1 | tee "$work/update-nofw.out"
systemctl cat "$FIREWALL" >/dev/null 2>&1 && fail "the helper unit is still there"
helper_table >/dev/null 2>&1 && fail "the table inet $FW_TABLE is still there"
wait_for "the link after the helper went" 60 connected
sign_in
wait_for "the Security page in ACL mode" 60 fw_in_mode acl
pass "helper unit and table gone; Asterisk's ACL rejects blocked addresses again"
bash "$manager" update --sip-firewall --from "$work/c" >"$work/update-fw2.out" 2>&1 || {
	cat "$work/update-fw2.out"
	fail "update --sip-firewall failed the second time"
}
wait_for "the Security page in firewall mode again" 60 fw_in_mode firewall
fw_block >/dev/null
wait_for "the blocked address in the helper's table again" 60 fw_listed helper_table
bash "$manager" update --from "$work/c" >"$work/update-keep.out" 2>&1 || {
	cat "$work/update-keep.out"
	fail "an update after --sip-firewall failed"
}
systemctl is-active --quiet "$FIREWALL" || fail "an update without the switch dropped the helper"
wait_for "the link after the update" 60 connected
wait_for "the blocked address in the table after the update" 60 fw_listed helper_table
pass "an update without the switch keeps the helper and its table"
helper_stop() { systemctl stop "$FIREWALL"; }
helper_start() { systemctl start "$FIREWALL"; }
spid=$(pid "$SERVER")
fw_stop_check helper_stop helper_start helper_table
fw_module_back fw_restart helper_table env
[ "$(pid "$SERVER")" = "$spid" ] || fail "the server was restarted with the helper or the module"

step "uninstall: the data stays"
journalctl -u "$SERVER" -u "$ASTERISK" -u "$FIREWALL" --no-pager --since "$since" >"$work/journal-1.log" 2>&1 || true
bash "$manager" uninstall --yes
systemctl cat "$SERVER" >/dev/null 2>&1 && fail "the server unit is still there"
systemctl cat "$ASTERISK" >/dev/null 2>&1 && fail "the Asterisk unit is still there"
systemctl cat "$KEEPER" >/dev/null 2>&1 && fail "the SIP keeper's unit is still there"
systemctl cat "$KEEPER_B" >/dev/null 2>&1 && fail "the SIP keeper's second unit is still there"
systemctl cat "$FIREWALL" >/dev/null 2>&1 && fail "the firewall helper's unit is still there"
helper_table >/dev/null 2>&1 && fail "the uninstall left the table inet $FW_TABLE"
pgrep -f /opt/neopbx/ >/dev/null && fail "a NeoPBX process still runs"
for f in /var/lib/neopbx/neopbx.db /etc/neopbx/neopbx.env /etc/asterisk/asterisk.conf; do
	[ -f "$f" ] || fail "$f is gone"
done
files >"$work/files-after"
left=$(comm -13 "$work/files-before" "$work/files-after" |
	grep -v -E '^/(var/lib/neopbx|var/lib/neopbx-media|etc/neopbx|etc/asterisk|var/lib/asterisk|var/spool/asterisk)(/|$)' |
	grep -v -E "$user_backups" || true)
[ -z "$left" ] || fail "the uninstall left files that are not data: $left"
gone=$(comm -23 "$work/files-before" "$work/files-after" || true)
[ -z "$gone" ] || fail "the install or uninstall removed files it did not make: $gone"
pass "units, binaries, Asterisk, the SIP keeper, the command line and the logs are gone; data, settings and users stay"

step "install again over the kept data"
bash "$repo/install/install.sh" --native --from "$work/a" --yes >"$work/install2.out" 2>&1 || {
	cat "$work/install2.out"
	fail "the second install failed"
}
grep -q 'The owner account exists already' "$work/install2.out" || fail "the second install made a new owner"
grep -q 'Kept /etc/neopbx/neopbx.env' "$work/install2.out" || fail "the second install did not keep the settings"
wait_for "the link after the second install" 60 connected
sign_in
pass "the second install uses the kept data: the owner signs in with the first password"

step "uninstall --purge: nothing is left"
journalctl -u "$SERVER" -u "$ASTERISK" --no-pager --since "$since" >"$work/journal-2.log" 2>&1 || true
bash "$manager" uninstall --purge --yes
id neopbx >/dev/null 2>&1 && fail "the user neopbx is still there"
id asterisk >/dev/null 2>&1 && fail "the user asterisk is still there"
files >"$work/files-purged"
left=$(comm -13 "$work/files-before" "$work/files-purged" | grep -v -E "$user_backups" || true)
[ -z "$left" ] || fail "uninstall --purge left files: $left"
pass "no file of the install is left"

step "the journal"
# An empty line matches no log line, so the list is never empty
allow=(-e '^$')
while IFS= read -r line; do
	case "$line" in '' | '#'*) continue ;; esac
	allow+=(-e "$line")
done <"$here/log-allow.txt"
found=$(cat "$work"/journal-*.log | grep -E '(^|[^A-Za-z_])ERROR([^A-Za-z_]|$)' | grep -v -E "${allow[@]}" |
	grep -v 'broken on purpose' || true)
if [ -n "$found" ]; then
	# Only the lines it objects to: the journal's tail would bury them
	printf 'FAIL ERROR lines in the journal that log-allow.txt does not list:\n%s\n' "$found" >&2
	exit 1
fi
pass "no ERROR in the journal outside the allow list"

step "meetings: turned on by an update, LiveKit as a unit of its own (#506)"
cp -R "$work/a" "$work/m"
lk=livekit_1.13.11_linux_$(dpkg --print-architecture 2>/dev/null || echo amd64).tar.gz
curl -fsSL -o "$work/m/$lk" "https://github.com/livekit/livekit/releases/download/v1.13.11/$lk" || fail "LiveKit's release tarball could not be downloaded"
install -d -m 0750 /etc/neopbx
printf 'NEOPBX_MEETINGS=off\n' >/etc/neopbx/neopbx.env
bash "$repo/install/install.sh" --native --from "$work/m" --yes >"$work/install-meetings.out" 2>&1 || {
	cat "$work/install-meetings.out"
	fail "the install for meetings failed"
}
! grep -q 'LiveKit' "$work/install-meetings.out" || fail "an install with meetings off fetched LiveKit: $(cat "$work/install-meetings.out")"
livekit_active() { systemctl is-active -q neopbx-livekit.service; }
# meetings_update on|off: the route docs/meetings.md gives, the setting
# changed, then an update from the same build
meetings_update() {
	sed -i "s/^NEOPBX_MEETINGS=.*/NEOPBX_MEETINGS=$1/" /etc/neopbx/neopbx.env
	bash "$manager" update --from "$work/m" >"$work/update-meetings-$1.out" 2>&1 || {
		cat "$work/update-meetings-$1.out"
		fail "the update that turns meetings $1 failed"
	}
}
meetings_update on
grep -q 'LiveKit 1.13.11 checked against its SHA-256' "$work/update-meetings-on.out" || fail "the update did not check LiveKit: $(cat "$work/update-meetings-on.out")"
grep -q 'Restarting the server for the new meetings settings' "$work/update-meetings-on.out" || fail "the update did not restart the server for meetings: $(cat "$work/update-meetings-on.out")"
wait_for "neopbx-livekit.service runs" 60 livekit_active
# A simple unit is active from the fork: until systemd has set up the
# dynamic user and run ExecStart, its main process is systemd's, as root
livekit_execd() {
	local p
	p=$(systemctl show -p MainPID --value neopbx-livekit.service)
	[ "${p:-0}" != 0 ] && [ "$(readlink "/proc/$p/exe")" = /opt/neopbx/livekit/livekit-server ]
}
for ((i = 0; i < 30; i++)); do
	livekit_execd && break
	sleep 1
done
livekit_execd || {
	journalctl -u neopbx-livekit.service -n 60 --no-pager >&2 || true
	fail "LiveKit's process does not run its binary after 30 s (its journal is above)"
}
pass "meetings turned on by an update: the server starts again, writes livekit.yaml, and LiveKit runs"
lk_pid=$(systemctl show -p MainPID --value neopbx-livekit.service)
lk_uid=$(ps -o uid= -p "$lk_pid" | tr -d ' ')
lk_gid=$(ps -o gid= -p "$lk_pid" | tr -d ' ')
[ "$lk_uid" != 0 ] && [ "$lk_uid" != "$(id -u neopbx)" ] || fail "LiveKit runs as uid $lk_uid, not a user of its own"
[ "$(awk '/^CapEff/ {print $2}' "/proc/$lk_pid/status")" = 0000000000000000 ] || fail "LiveKit holds capabilities: $(grep Cap "/proc/$lk_pid/status")"
# The same setpriv reads a file anyone may read: the refusals below are
# then the files' modes, not setpriv failing
setpriv --reuid="$lk_uid" --regid="$lk_gid" --clear-groups cat /etc/os-release >/dev/null 2>&1 || fail "setpriv cannot read as LiveKit's user, so the checks below would prove nothing"
for f in /var/lib/neopbx/neopbx.db /etc/neopbx/neopbx.env /var/lib/neopbx/meetings/livekit.yaml; do
	setpriv --reuid="$lk_uid" --regid="$lk_gid" --clear-groups cat "$f" >/dev/null 2>&1 && fail "LiveKit's user reads $f"
done
pass "LiveKit runs as a user of its own, with no capability, and reads neither the server's database, its settings nor its own configuration file"
sign_in
sfu_ok() { grep -q '"sfu":"ok"' <<<"$(curl -fsS -b "$work/jar" "$BASE/api/meetings/status")"; }
wait_for "the server reaches LiveKit" 60 sfu_ok
# Every socket LiveKit listens on: its API on the loopback, ICE over TCP,
# and UDP in the media range; nothing else (no TURN, no metrics)
socks=$(ss -Hltunp | grep "pid=$lk_pid," | awk '{print $1, $5}' | sort -u)
[ -n "$socks" ] || fail "ss lists no socket of LiveKit (pid $lk_pid)"
while read -r proto addr; do
	port=${addr##*:}
	case "$proto:$port" in
	tcp:7880) [ "$addr" = 127.0.0.1:7880 ] || fail "LiveKit's API listens on $addr, not on the loopback alone" ;;
	tcp:7881) ;;
	udp:*) [ "$port" -ge 50000 ] && [ "$port" -le 50999 ] || fail "LiveKit listens on UDP $addr, outside the media range" ;;
	*) fail "LiveKit listens on $proto $addr, which NeoPBX does not open: $socks" ;;
	esac
done <<<"$socks"
grep -qx 'tcp 127.0.0.1:7880' <<<"$socks" || fail "LiveKit's API is not on 127.0.0.1:7880: $socks"
pass "LiveKit listens on its API on 127.0.0.1:7880, ICE on 7881 and UDP in the media range alone, and the server reaches it"

step "dial-in by phone: LiveKit SIP and Valkey as units of their own (#2257)"
# LiveKit SIP and Valkey are not in the build folder: the update downloads
# them from their packages by the digests neopbx.sh pins
for f in "neopbx-livekit-sip-1.25.0-linux-$(dpkg --print-architecture).tar.gz" "neopbx-valkey-9.1.4-linux-$(dpkg --print-architecture).tar.gz"; do
	[ ! -e "$work/m/$f" ] || fail "the build folder has $f; this part checks the download"
done
sed -i '/^NEOPBX_MEETINGS_DIAL_IN=/d' /etc/neopbx/neopbx.env
printf 'NEOPBX_MEETINGS_DIAL_IN=on\n' >>/etc/neopbx/neopbx.env
bash "$manager" update --from "$work/m" >"$work/update-dial-in-on.out" 2>&1 || {
	cat "$work/update-dial-in-on.out"
	fail "the update that turns dial-in on failed"
}
if ! grep -q 'Downloading neopbx-livekit-sip-1.25.0-linux-.*from ghcr.io/neo-stk/neopbx-livekit-sip' "$work/update-dial-in-on.out" ||
	! grep -q 'Downloading neopbx-valkey-9.1.4-linux-.*from ghcr.io/neo-stk/neopbx-valkey' "$work/update-dial-in-on.out" ||
	! grep -q 'LiveKit SIP 1.25.0 and Valkey 9.1.4 checked against the SHA-256 this script pins' "$work/update-dial-in-on.out"; then
	fail "the update did not check LiveKit SIP and Valkey: $(cat "$work/update-dial-in-on.out")"
fi
grep -q 'Dial-in ports free: LiveKit SIP TCP and UDP 5070 (loopback)' "$work/update-dial-in-on.out" || fail "the update did not check the dial-in ports: $(cat "$work/update-dial-in-on.out")"
unit_pid() { systemctl show -p MainPID --value "$1"; }
unit_runs() {
	local p
	systemctl is-active -q "$1" || return 1
	p=$(unit_pid "$1")
	[ "${p:-0}" != 0 ] && [ "$(readlink "/proc/$p/exe")" = "$2" ]
}
wait_for "Valkey runs its binary" 60 unit_runs neopbx-valkey.service /opt/neopbx/valkey/bin/valkey-server
wait_for "LiveKit SIP runs its binary" 60 unit_runs neopbx-livekit-sip.service /opt/neopbx/livekit-sip/bin/livekit-sip
wait_for "LiveKit runs" 60 livekit_active
pass "dial-in turned on by an update: the server starts again, writes sip.yaml and valkey.conf, and Valkey, LiveKit and LiveKit SIP run"
[ "$(stat -c '%U:%G %a' /var/lib/neopbx/meetings/valkey.conf)" = "neopbx:neopbx 640" ] &&
	[ "$(stat -c '%U:%G %a' /var/lib/neopbx/meetings/sip.yaml)" = "neopbx:neopbx 640" ] ||
	fail "the files with Valkey's password are $(stat -c '%n %U:%G %a' /var/lib/neopbx/meetings/valkey.conf /var/lib/neopbx/meetings/sip.yaml)"
! grep -rq "$(sed -n 's/^requirepass "\(.*\)"$/\1/p' /var/lib/neopbx/meetings/valkey.conf)" /etc/systemd/system/neopbx-*.service /etc/neopbx/neopbx.env ||
	fail "Valkey's password is in a unit file or the settings"
pass "Valkey's password is only in the server's files under /var/lib/neopbx/meetings (neopbx:neopbx 0640), not in a unit or the settings"
for unit in neopbx-valkey.service neopbx-livekit-sip.service; do
	p=$(unit_pid "$unit")
	uid=$(awk '/^Uid:/ {print $2}' "/proc/$p/status")
	gid=$(awk '/^Gid:/ {print $2}' "/proc/$p/status")
	[ "$uid" != 0 ] && [ "$uid" != "$(id -u neopbx)" ] && [ "$uid" != "$lk_uid" ] || fail "$unit runs as uid $uid, not a user of its own"
	[ "$(awk '/^CapEff/ {print $2}' "/proc/$p/status")" = 0000000000000000 ] || fail "$unit holds capabilities: $(grep Cap "/proc/$p/status")"
	for f in /var/lib/neopbx/neopbx.db /etc/neopbx/neopbx.env /var/lib/neopbx/meetings/valkey.conf /var/lib/neopbx/meetings/sip.yaml /var/lib/neopbx/meetings/livekit.yaml; do
		setpriv --reuid="$uid" --regid="$gid" --clear-groups cat "$f" >/dev/null 2>&1 && fail "$unit's user reads $f"
	done
done
setpriv --reuid="$(awk '/^Uid:/ {print $2}' "/proc/$(unit_pid neopbx-valkey.service)/status")" --regid=65534 --clear-groups \
	cat "/run/neopbx-livekit-sip/sip.yaml" >/dev/null 2>&1 && fail "Valkey's user reads LiveKit SIP's copy of its configuration"
pass "Valkey and LiveKit SIP run as users of their own, with no capability, and read neither the server's database, its settings, the server's configuration files nor each other's copy"
# The sockets: Valkey on its socket alone (no TCP or UDP port), in a folder
# only root and the bus group reach; LiveKit SIP's SIP port on 127.0.0.1
# only
socks_of() { ss -Htunlp 2>/dev/null | awk -v p="pid=$1," 'index($0, p) {print $1, $5}' | sort -u; }
vsocks=$(socks_of "$(unit_pid neopbx-valkey.service)")
[ -z "$vsocks" ] || fail "Valkey listens on a port: $vsocks"
[ "$(stat -c '%U:%G %a' /run/neopbx-bus)" = "root:neopbx-bus 770" ] && [ -S /run/neopbx-bus/valkey.sock ] ||
	fail "the bus folder is $(stat -c '%U:%G %a' /run/neopbx-bus 2>&1), its socket $(ls -l /run/neopbx-bus 2>&1)"
# bus_ask: Valkey's first answer to PING on its socket, or the error
bus_ask() {
	python3 -c '
import socket, sys
s = socket.socket(socket.AF_UNIX, socket.SOCK_STREAM)
s.settimeout(5)
try:
    s.connect("/run/neopbx-bus/valkey.sock")
    s.sendall(b"PING\r\n")
    print(s.recv(200).decode().split("\r\n")[0])
except OSError as e:
    print("error:", e.strerror)'
}
[ "$(bus_ask)" = "-NOAUTH Authentication required." ] || fail "Valkey answers without the password: $(bus_ask)"
[ "$(setpriv --reuid=65534 --regid=65534 --clear-groups bash -c "$(declare -f bus_ask); bus_ask")" = "error: Permission denied" ] ||
	fail "a user outside the bus group reaches Valkey's socket"
ssocks=$(socks_of "$(unit_pid neopbx-livekit-sip.service)")
if ! grep -qx 'tcp 127.0.0.1:5070' <<<"$ssocks" || ! grep -qx 'udp 127.0.0.1:5070' <<<"$ssocks"; then
	fail "LiveKit SIP does not listen on 127.0.0.1:5070: $ssocks"
fi
pass "Valkey takes no port: its socket is in /run/neopbx-bus (root:neopbx-bus 0770), which another user cannot reach, and it answers nothing without its password; LiveKit SIP's SIP port is 127.0.0.1:5070"
# LiveKit SIP opens each call's RTP socket on every address. systemd keeps
# every address but the loopback away from its sockets: the unit says so,
# and this systemd holds such a fence for UDP (a listener on every address
# behind the same two lines gets a packet from 127.0.0.1 but none from the
# machine's other address; without them it gets both)
fence_deny=$(systemctl show -p IPAddressDeny --value neopbx-livekit-sip.service)
fence_allow=$(systemctl show -p IPAddressAllow --value neopbx-livekit-sip.service)
if ! grep -q '0.0.0.0/0' <<<"$fence_deny" || ! grep -q '127.0.0.0/8' <<<"$fence_allow"; then
	fail "LiveKit SIP's unit is not fenced to the loopback: IPAddressDeny=$fence_deny IPAddressAllow=$fence_allow"
fi
other=$(ip -4 -o addr show scope global 2>/dev/null | awk '{print $4}' | cut -d/ -f1 | head -n 1)
[ -n "$other" ] || fail "the machine has no address but the loopback to send from"
# fence_got PROPERTIES...: what a UDP listener on every address in a unit
# with these properties receives from 127.0.0.1 and from the other address
fence_got() {
	rm -f /run/neopbx-e2e-fence.log
	systemd-run --quiet --unit=neopbx-e2e-fence "$@" python3 -c '
import socket
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.bind(("0.0.0.0", 51150))
s.settimeout(8)
got = []
try:
    while True:
        data, src = s.recvfrom(100)
        got.append(data.decode())
except socket.timeout:
    pass
open("/run/neopbx-e2e-fence.log", "w").write(" ".join(sorted(got)))'
	sleep 1
	python3 -c '
import socket, sys
for src, word in ((sys.argv[1], "other"), ("127.0.0.1", "loopback")):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.bind((src, 0))
    s.sendto(word.encode(), (src, 51150))' "$other"
	for _ in $(seq 1 12); do
		[ -f /run/neopbx-e2e-fence.log ] && break
		sleep 1
	done
	cat /run/neopbx-e2e-fence.log 2>/dev/null || echo "no log"
	systemctl stop neopbx-e2e-fence.service >/dev/null 2>&1 || true
}
[ "$(fence_got)" = "loopback other" ] || fail "without the fence the listener did not get both packets: $(fence_got)"
[ "$(fence_got -p IPAddressDeny=any -p IPAddressAllow=localhost)" = "loopback" ] ||
	fail "this systemd does not keep UDP from $other out of a fenced unit: $(fence_got -p IPAddressDeny=any -p IPAddressAllow=localhost)"
pass "LiveKit SIP's unit lets the loopback alone reach its sockets, and this systemd drops UDP from $other at such a fence (proven with a listener on every address)"
# A link the server's user puts in place of sip.yaml stops LiveKit SIP's
# start: the root step copies only a plain file of the server's user
cp -a /var/lib/neopbx/meetings/sip.yaml "$work/sip.yaml.keep"
runuser -u neopbx -- sh -c 'rm -f /var/lib/neopbx/meetings/sip.yaml && ln -s /etc/shadow /var/lib/neopbx/meetings/sip.yaml'
if systemctl restart neopbx-livekit-sip.service >/dev/null 2>&1; then
	fail "LiveKit SIP started with a link in place of sip.yaml"
fi
grep -q 'sip.yaml is not a plain file; the meetings unit does not start' <<<"$(journalctl -u neopbx-livekit-sip.service --no-pager 2>/dev/null)" ||
	fail "the refused start does not say why"
! grep -rqs ':' /run/neopbx-livekit-sip/ || fail "something landed in LiveKit SIP's runtime folder"
rm -f /var/lib/neopbx/meetings/sip.yaml
cp -a "$work/sip.yaml.keep" /var/lib/neopbx/meetings/sip.yaml
systemctl reset-failed neopbx-livekit-sip.service 2>/dev/null || true
systemctl restart neopbx-livekit-sip.service || fail "LiveKit SIP did not start again with its sip.yaml back"
wait_for "LiveKit SIP runs again" 30 unit_runs neopbx-livekit-sip.service /opt/neopbx/livekit-sip/bin/livekit-sip
pass "a link in place of sip.yaml stops LiveKit SIP's start, says why and copies nothing; with the file back it starts"
# A call from Asterisk to LiveKit SIP, placed through ARI (NeoPBX's
# Asterisk has no "channel originate"): LiveKit SIP matches the server's
# dispatch rule and asks LiveKit over Valkey to put it into the room,
# which does not exist, so it ends the call
ari_password=$(sed -n 's/^password *= *//p' /etc/asterisk/ari.conf)
code=$(curl -sS -o "$work/originate.out" -w '%{http_code}' -u "neopbx:$ari_password" -X POST \
	"http://127.0.0.1:8088/ari/channels?endpoint=PJSIP/meet-sfu/sip:e2e-room@127.0.0.1:5070&context=neopbx-meetings&extension=s&timeout=5")
[ "$code" = 200 ] || fail "Asterisk did not place the call to LiveKit SIP (ARI answered $code: $(cat "$work/originate.out"))"
sip_decided() {
	grep -q 'Closing inbound call.*"toUser": "e2e-room"' <<<"$(journalctl -u neopbx-livekit-sip.service --no-pager 2>/dev/null)"
}
for _ in $(seq 1 30); do
	sip_decided && break
	sleep 1
done
sip_decided || {
	journalctl -u neopbx-livekit-sip.service -n 40 --no-pager >&2 || true
	fail "LiveKit SIP did not decide Asterisk's call within 30 s (its journal is above)"
}
pass "a call from Asterisk reaches LiveKit SIP, which decides it with LiveKit over Valkey"
bash "$manager" status >"$work/status-dial-in.out" 2>&1 || true
grep -q '^Dial-in:  LiveKit SIP active 1.25.0, Valkey active 9.1.4' "$work/status-dial-in.out" || fail "status does not show dial-in: $(cat "$work/status-dial-in.out")"
pass "status shows LiveKit SIP and Valkey with their versions"
# Off again: both units and their programs go, LiveKit stays
sed -i 's/^NEOPBX_MEETINGS_DIAL_IN=.*/NEOPBX_MEETINGS_DIAL_IN=off/' /etc/neopbx/neopbx.env
bash "$manager" update --from "$work/m" >"$work/update-dial-in-off.out" 2>&1 || {
	cat "$work/update-dial-in-off.out"
	fail "the update that turns dial-in off failed"
}
! systemctl is-active -q neopbx-valkey.service && ! systemctl is-active -q neopbx-livekit-sip.service &&
	[ ! -e /etc/systemd/system/neopbx-valkey.service ] && [ ! -e /etc/systemd/system/neopbx-livekit-sip.service ] &&
	[ ! -e /opt/neopbx/valkey ] && [ ! -e /opt/neopbx/livekit-sip ] && [ ! -e /var/lib/neopbx/meetings/valkey.conf ] ||
	fail "an update with dial-in turned off left LiveKit SIP or Valkey: $(cat "$work/update-dial-in-off.out")"
wait_for "LiveKit runs on without them" 60 livekit_active
pass "dial-in turned off by an update: LiveKit SIP's and Valkey's units, programs and Valkey's configuration are gone, LiveKit runs on"
# On again: the units come back, and the purge below must remove them too
sed -i 's/^NEOPBX_MEETINGS_DIAL_IN=.*/NEOPBX_MEETINGS_DIAL_IN=on/' /etc/neopbx/neopbx.env
bash "$manager" update --from "$work/m" >"$work/update-dial-in-on2.out" 2>&1 || {
	cat "$work/update-dial-in-on2.out"
	fail "the second update that turns dial-in on failed"
}
wait_for "LiveKit SIP runs again" 60 unit_runs neopbx-livekit-sip.service /opt/neopbx/livekit-sip/bin/livekit-sip
meetings_update off
! livekit_active && [ ! -e /etc/systemd/system/neopbx-livekit.service ] && [ ! -e /opt/neopbx/livekit ] ||
	fail "an update with meetings turned off left LiveKit: $(cat "$work/update-meetings-off.out")"
! systemctl is-active -q neopbx-livekit-sip.service && ! systemctl is-active -q neopbx-valkey.service &&
	[ ! -e /etc/systemd/system/neopbx-livekit-sip.service ] && [ ! -e /etc/systemd/system/neopbx-valkey.service ] ||
	fail "an update with meetings turned off left LiveKit SIP or Valkey: $(cat "$work/update-meetings-off.out")"
pass "meetings turned off by an update with none live: LiveKit's, LiveKit SIP's and Valkey's units and programs are gone"
meetings_update on
wait_for "neopbx-livekit.service runs again" 60 livekit_active
wait_for "neopbx-livekit-sip.service runs again" 60 systemctl is-active -q neopbx-livekit-sip.service
bash "$manager" uninstall --purge --yes >/dev/null
! livekit_active && [ ! -e /etc/systemd/system/neopbx-livekit.service ] && [ ! -e /opt/neopbx/livekit ] &&
	[ ! -e /run/neopbx-livekit ] || fail "uninstall --purge left LiveKit behind"
! systemctl is-active -q neopbx-livekit-sip.service && ! systemctl is-active -q neopbx-valkey.service &&
	[ ! -e /etc/systemd/system/neopbx-livekit-sip.service ] && [ ! -e /etc/systemd/system/neopbx-valkey.service ] &&
	[ ! -e /opt/neopbx/livekit-sip ] && [ ! -e /opt/neopbx/valkey ] && [ ! -e /run/neopbx-livekit-sip ] && [ ! -e /run/neopbx-valkey ] ||
	fail "uninstall --purge left LiveKit SIP or Valkey behind"
pass "uninstall --purge stops LiveKit, LiveKit SIP and Valkey and removes their units, programs and runtime folders with the copies of their configuration"

step "the first-run setup asks for its code while no owner exists (#135)"
bash "$repo/install/install.sh" --native --from "$work/a" --no-setup --yes >"$work/install3.out" 2>&1 || {
	cat "$work/install3.out"
	fail "the install with --no-setup failed"
}
code_file=/etc/neopbx/setup-code
grep -q "sudo cat $code_file" "$work/install3.out" || fail "the summary does not say where the setup code is: $(cat "$work/install3.out")"
[ "$(mode "$code_file")" = "root:neopbx 640" ] || fail "the code file is $(mode "$code_file")"
# setup BODY: POST /api/setup with a fresh session; prints the status
setup() {
	local state csrf
	rm -f "$work/setup-jar"
	state=$(curl -fsS -c "$work/setup-jar" -b "$work/setup-jar" "$BASE/api/auth/state")
	csrf=$(sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p' <<<"$state")
	curl -sS -o "$work/setup-answer" -w '%{http_code}' -c "$work/setup-jar" -b "$work/setup-jar" \
		-H 'Content-Type: application/json' -H "X-CSRF-Token: $csrf" --data-binary "$1" "$BASE/api/setup"
}
grep -q '"setup_code_required":true' <<<"$(curl -fsS "$BASE/api/auth/state")" || fail "the server asks for no setup code"
intruder=$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')
answer=$(setup "{\"username\":\"intruder\",\"password\":\"$intruder\"}")
if [ "$answer" != 403 ] || ! grep -q '"setup_code_wrong"' "$work/setup-answer"; then
	fail "a setup without the code answered $answer: $(cat "$work/setup-answer")"
fi
answer=$(setup "{\"username\":\"intruder\",\"password\":\"$intruder\",\"setup_code\":\"ACDE-FGHJ\"}")
if [ "$answer" != 403 ] || ! grep -q '"setup_code_wrong"' "$work/setup-answer"; then
	fail "a setup with a wrong code answered $answer: $(cat "$work/setup-answer")"
fi
pass "while the install waits, a setup without the code or with a wrong one is refused"
code=$(tr -d '[:space:]' <"$code_file")
answer=$(setup "{\"username\":\"owner\",\"password\":\"$intruder\",\"setup_code\":\"$code\"}")
if [ "$answer" != 201 ] || ! grep -q '"success":true' "$work/setup-answer"; then
	fail "the setup with the code from the file answered $answer: $(cat "$work/setup-answer")"
fi
bash "$manager" status >"$work/status3.out" 2>&1 || true
[ ! -e "$code_file" ] || fail "status left the setup code after the owner was made on the page"
pass "the code from the file opens the setup, and status removes it afterwards"
bash "$manager" uninstall --purge --yes >/dev/null

step "no command reported a fault of the installer"
# The scripts' ERR trap reports a failure no check expected; none of the
# runs above, the failed and rolled-back updates among them, may hit it
faults=$(grep -h -B1 "This is a fault in the installer" "$work"/*.out 2>/dev/null || true)
[ -z "$faults" ] || fail "the installer reported a fault of its own: $faults"
pass "no output of the install, the updates, the rollbacks and the uninstalls reports a fault of the installer"
rm -rf "$work"
printf '\nThe native install works from start to end.\n'
