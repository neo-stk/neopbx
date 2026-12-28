#!/bin/bash
#
# The Docker install from start to end, on this machine: install with the
# images in IMAGES (tarballs made by docker save), sign in, update, stop the
# server alone, start, uninstall, install again over the kept data, a backup
# restored on a fresh install, purge.
# It takes the host's ports 80, 443, 3376, 3377, 5060, 5061, 8088 and 10000-10999: run it on
# a CI runner or inside a container with its own network (docker-in-docker),
# never on a machine where other stacks use those ports. E2E_HTTPS_PORT and
# E2E_HTTP_PORT move HTTPS and HTTP off 443 and 80, for a runner that holds
# them: every install then starts from a settings file with those ports.
#
#   sudo install/test/e2e.sh IMAGES [installer options]
#
# Any line with ERROR in either container's log fails the test, unless it
# matches a pattern in log-allow.txt next to this script.

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
images=$(cd "${1:?usage: e2e.sh IMAGES [installer options]}" && pwd)
shift
DIR=/opt/neopbx
manager=$DIR/neopbx-docker.sh
work=$(mktemp -d)
logs=$work/logs
mkdir -p "$logs"
SERVER=neopbx-server
ASTERISK=neopbx-asterisk
KEEPER=neopbx-sip-keeper
BASE=http://127.0.0.1:3376
HTTPS_PORT=${E2E_HTTPS_PORT:-443}
HTTP_PORT=${E2E_HTTP_PORT:-80}

step() { printf '\n=== %s\n' "$*"; }
pass() { printf 'ok   %s\n' "$*"; }
fail() {
	printf 'FAIL %s\n' "$*" >&2
	for c in "$SERVER" "$ASTERISK"; do
		printf -- '--- %s\n' "$c" >&2
		docker logs --tail 60 "$c" >&2 2>&1 || true
	done
	exit 1
}

# keep_logs: the log of both containers as they are now, kept for the
# check at the end (a recreated container starts a new log)
keep_logs() {
	local c id
	for c in "$SERVER" "$ASTERISK"; do
		id=$(docker inspect -f '{{.Id}}' "$c" 2>/dev/null) || continue
		docker logs "$c" >"$logs/$c-${id:0:12}.log" 2>&1 || true
	done
}

cid() { docker inspect -f '{{.Id}}' "$1"; }
started() { docker inspect -f '{{.State.StartedAt}}' "$1"; }
restarts() { docker inspect -f '{{.RestartCount}}' "$1"; }
health() { docker inspect -f '{{.State.Health.Status}}' "$1" 2>/dev/null || echo missing; }
ast() { docker exec "$ASTERISK" asterisk -rx "$1"; }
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

# owner_password: the password the install wrote
owner_password() { sed -n 's/^Password: *//p' "$DIR/data/neopbx/first-owner-password"; }

# sign_in [PASSWORD]: a session in $work/jar for the owner, with the
# password the install wrote or the one given
sign_in() {
	local state csrf password=${1:-}
	rm -f "$work/jar"
	state=$(curl -fsS -c "$work/jar" -b "$work/jar" "$BASE/api/auth/state")
	grep -q '"setup_needed":false' <<<"$state" || fail "the setup is still open after the install: $state"
	csrf=$(sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p' <<<"$state")
	[ -n "$password" ] || password=$(owner_password)
	printf '{"username":"owner","password":"%s"}' "$password" |
		curl -fsS -c "$work/jar" -b "$work/jar" -H 'Content-Type: application/json' -H "X-CSRF-Token: $csrf" \
			--data-binary @- "$BASE/api/auth/login" >"$work/login" || fail "sign-in as owner failed"
	grep -q '"username":"owner"' "$work/login" || fail "sign-in answered $(cat "$work/login")"
}

# failsafe_loaded: the failsafe's contexts for devices and inbound calls
# are loaded (the emergency context exists once an emergency trunk does)
failsafe_loaded() {
	local ctx
	for ctx in neopbx-failsafe-devices neopbx-failsafe-inbound; do
		grep -q "created by 'pbx_config'" <<<"$(ast "dialplan show $ctx")" || return 1
	done
}

# mode PATH: owner:group and mode as stat prints them
mode() { stat -c '%u:%g %a' "$1"; }

# hold_keeper: one connection of the SIP keeper held, as for a web caller's
# call, until release_keeper. The holder enters the keeper's volume as root
# and connects as the server's user.
hold_keeper() {
	local folder
	folder=$(docker inspect -f '{{range .Mounts}}{{if eq .Destination "/run/neopbx-sip-keeper"}}{{.Source}}{{end}}{{end}}' "$KEEPER")
	python3 "$here/keeper-hold.py" "$folder/sock" 5061 >"$work/hold.out" 2>&1 &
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
keeper_held() { docker exec "$KEEPER" neopbx-server sip-keeper status; }
# The keeper's second slot (#2319)
KEEPER_B=neopbx-sip-keeper-b
keeper_held_b() { docker exec "$KEEPER_B" neopbx-server sip-keeper status --socket /run/neopbx-sip-keeper/sock-b; }

# rebuilt IMAGE OUT: the image with one more label, under the same name, saved to OUT
rebuilt() {
	printf 'FROM %s\nLABEL io.neopbx.test.rebuilt="%s"\n' "$1" "$(date +%s%N)" |
		docker build -q -t "$1" - >/dev/null
	docker save -o "$2" "$1"
}

# seed_env: with other ports than 443 and 80, the settings file a new
# install starts from: the template with those ports (docs/install.md: an
# existing .env is kept)
seed_env() {
	[ "$HTTPS_PORT" != 443 ] || [ "$HTTP_PORT" != 80 ] || return 0
	[ ! -f "$DIR/.env" ] || return 0
	mkdir -p "$DIR"
	# The manager's template, from a shell of its own: sourcing it here
	# would set this script's DIR and the rest
	bash -c '. "$1" && env_template' _ "$repo/install/neopbx-docker.sh" |
		sed -e "s/^NEOPBX_HTTPS_PORT=443$/NEOPBX_HTTPS_PORT=$HTTPS_PORT/" -e "s/^NEOPBX_HTTP_PORT=80$/NEOPBX_HTTP_PORT=$HTTP_PORT/" >"$DIR/.env"
	if ! grep -qx "NEOPBX_HTTPS_PORT=$HTTPS_PORT" "$DIR/.env" || ! grep -qx "NEOPBX_HTTP_PORT=$HTTP_PORT" "$DIR/.env"; then
		fail "the template no longer sets the HTTPS ports this test moves"
	fi
	chmod 0640 "$DIR/.env"
	printf 'note HTTPS on %s and HTTP on %s, not 443 and 80\n' "$HTTPS_PORT" "$HTTP_PORT"
}

step "install"
seed_env
bash "$repo/install/install.sh" --images-from "$images" --load-unchecked-images --yes "$@" 2>&1 | tee "$work/install.out"
[ "$(health $SERVER)" = healthy ] || fail "the server is not healthy after the install"
[ "$(health $ASTERISK)" = healthy ] || fail "Asterisk is not healthy after the install"
pass "both containers are healthy"
# Asterisk started once, after the server wrote its configuration
[ "$(restarts $ASTERISK)" = 0 ] || fail "Asterisk restarted $(restarts $ASTERISK) times on the first start"
[ "$(restarts $SERVER)" = 0 ] || fail "the server restarted $(restarts $SERVER) times on the first start"
grep -q 'asterisk.conf is missing' <<<"$(docker logs "$ASTERISK" 2>&1)" && fail "Asterisk started before its configuration existed"
pass "first start without restarts"
[ "$(docker inspect -f '{{.State.Running}}' $KEEPER)" = true ] || fail "the SIP keeper does not run after the install"
[ "$(docker inspect -f '{{.Config.Image}}' $KEEPER)" = "$(docker inspect -f '{{.Config.Image}}' $SERVER)" ] ||
	fail "the SIP keeper does not run the server's image"
[ "$(docker inspect -f '{{.Config.User}}' $KEEPER)" = 5061:5061 ] || fail "the SIP keeper does not run as the server's user"
[ "$(keeper_held)" = 0 ] || fail "the SIP keeper does not say it holds 0 connections: $(keeper_held 2>&1)"
[ "$(docker inspect -f '{{.State.Running}}' $KEEPER_B)" = true ] || fail "the SIP keeper's second slot does not run after the install"
[ "$(docker inspect -f '{{.Config.User}}' $KEEPER_B)" = 5061:5061 ] || fail "the SIP keeper's second slot does not run as the server's user"
[ "$(keeper_held_b)" = 0 ] || fail "the SIP keeper's second slot does not say it holds 0 connections: $(keeper_held_b 2>&1)"
pass "the SIP keeper runs the server's image as its user in both slots and holds nothing"

wait_for "the server's link to Asterisk" 60 connected
pass "GET /api/health says asterisk connected"

step "folders, owners and modes"
[ "$(mode $DIR/data)" = "0:5061 710" ] || fail "data/ is $(mode $DIR/data)"
[ "$(mode $DIR/data/neopbx)" = "5061:5061 700" ] || fail "data/neopbx is $(mode $DIR/data/neopbx)"
[ "$(mode $DIR/data/asterisk/etc)" = "5061:5060 2750" ] || fail "data/asterisk/etc is $(mode $DIR/data/asterisk/etc)"
[ "$(mode $DIR/data/asterisk/spool)" = "5060:5060 750" ] || fail "data/asterisk/spool is $(mode $DIR/data/asterisk/spool)"
[ "$(mode $DIR/data/asterisk/lib)" = "5060:5060 750" ] || fail "data/asterisk/lib is $(mode $DIR/data/asterisk/lib)"
[ "$(mode $DIR/data/neopbx/media)" = "5061:5060 2750" ] || fail "data/neopbx/media is $(mode $DIR/data/neopbx/media)"
# Asterisk reads the default music on hold class the server set up (#79)
docker exec "$ASTERISK" sh -c 'ls -L /var/lib/neopbx/media/moh/default/ | grep -q "\.ulaw$"' || fail "Asterisk sees no music on hold file"
grep -q 'No music on hold classes configured' <<<"$(docker logs "$ASTERISK" 2>&1)" && fail "Asterisk has no music on hold class"
[ "$(moh_files)" -gt 0 ] || fail "Asterisk lists no file of the default music on hold: $(ast 'moh show files')"
# The server's image has no shell tools: the folder as Asterisk sees it,
# then on the host
music=$(docker exec "$ASTERISK" readlink -f /var/lib/neopbx/media/moh/default)
case $music in /var/lib/neopbx/media/*) ;; *) fail "the default music is outside the media folder: $music" ;; esac
music="$DIR/data/neopbx/media/${music#/var/lib/neopbx/media/}"
[ "$(mode "$music")" = "5061:5060 2750" ] || fail "the music folder is $(mode "$music")"
[ "$(mode $DIR/data/asterisk/etc/asterisk.conf)" = "5061:5060 640" ] || fail "asterisk.conf is $(mode $DIR/data/asterisk/etc/asterisk.conf)"
[ "$(mode $DIR/data/asterisk/etc/custom)" = "5061:5060 2750" ] || fail "custom/ is $(mode $DIR/data/asterisk/etc/custom)"
[ "$(mode $DIR/data/neopbx/first-owner-password)" = "5061:5061 600" ] || fail "the password file is $(mode $DIR/data/neopbx/first-owner-password)"
# The first-run setup asked for a code (#135): the install sent it and
# removed it once the owner existed
grep -qx 'NEOPBX_SETUP_CODE_FILE=/var/lib/neopbx/setup-code' "$DIR/.env" || fail "the settings do not ask for a setup code"
[ ! -e "$DIR/data/neopbx/setup-code" ] || fail "the setup code is still there after the owner was made"
[ "$(mode $DIR/data/neopbx/ari-password)" = "5061:5061 600" ] || fail "ari-password is $(mode $DIR/data/neopbx/ari-password)"
# The processes: the server as neopbx in Asterisk's group, Asterisk as asterisk
docker exec "$SERVER" grep -q '^Uid:[[:space:]]*5061' /proc/1/status || fail "the server does not run as uid 5061"
docker exec "$SERVER" grep -Eq '^Groups:.*\b5060\b' /proc/1/status || fail "the server is not in group 5060"
docker exec "$ASTERISK" grep -q '^Uid:[[:space:]]*5060' /proc/1/status || fail "Asterisk does not run as uid 5060"
[ "$(docker exec "$ASTERISK" stat -c '%u:%g %a' /run/asterisk/asterisk.ctl)" = "5060:5060 660" ] ||
	fail "the control socket is $(docker exec "$ASTERISK" stat -c '%u:%g %a' /run/asterisk/asterisk.ctl)"
# Asterisk logs to Docker's capped log only: nothing rotates files in the
# container (#576)
[ -z "$(docker exec "$ASTERISK" ls -A /var/log/asterisk)" ] ||
	fail "Asterisk writes log files in its container: $(docker exec "$ASTERISK" ls -A /var/log/asterisk | xargs)"
pass "folders, files and processes have the owners docs/install.md names; Asterisk writes no log file"

step "the owner account"
password=$(owner_password)
[ ${#password} -ge 16 ] || fail "no password in the first owner password file"
grep -qF "$password" "$work/install.out" && fail "the installer printed the owner password"
grep -qF "$password" <<<"$(docker logs "$SERVER" 2>&1)" && fail "the owner password is in the server's log"
grep -qF "$password" <<<"$(docker logs "$ASTERISK" 2>&1)" && fail "the owner password is in Asterisk's log"
[ "$(bash "$manager" owner-password | sed -n 's/^Password: *//p')" = "$password" ] || fail "owner-password does not print it"
sign_in
pass "signed in as owner with the password from the file; it is in no log"

status=$(curl -fsS -b "$work/jar" "$BASE/api/pbx/status")
grep -q '"connected":true' <<<"$status" || fail "pbx status: not connected: $status"
grep -q '"matches_disk":true' <<<"$status" || fail "pbx status: the files differ from the applied revision: $status"
grep -q '"restart":{"needed":false' <<<"$status" || fail "pbx status: Asterisk needs a restart after the install: $status"
pass "GET /api/pbx/status: connected, the configuration matches the disk, no restart needed"
failsafe_loaded || fail "the failsafe dialplan is not loaded"
pass "the failsafe dialplan is loaded"
bash "$manager" status >"$work/status.out" 2>&1
grep -q 'Calls:    0 up' "$work/status.out" || fail "status does not count the calls: $(cat "$work/status.out")"
pass "status names the calls"

step "HTTPS and SIP over TLS with the server's certificate"
[ "$(mode $DIR/data/neopbx/certs/self_signed/key.pem)" = "5061:5061 600" ] ||
	fail "the certificate's key is $(mode $DIR/data/neopbx/certs/self_signed/key.pem)"
[ "$(mode $DIR/data/asterisk/etc/keys/neopbx-tls.pem)" = "5061:5060 640" ] ||
	fail "Asterisk's copy of the certificate is $(mode $DIR/data/asterisk/etc/keys/neopbx-tls.pem)"
docker exec "$SERVER" grep -Eq '^CapAmb:[[:space:]]*0000000000000400$' /proc/1/status ||
	fail "the server does not hold NET_BIND_SERVICE alone: $(docker exec "$SERVER" grep '^Cap' /proc/1/status)"
curl -fsSk "https://127.0.0.1:$HTTPS_PORT/api/health" | grep '"status":"ok"' >/dev/null || fail "HTTPS on port $HTTPS_PORT does not answer"
redirect=$(curl -sS -o /dev/null -w '%{http_code} %{redirect_url}' -H 'Host: pbx.example.com' "http://127.0.0.1:$HTTP_PORT/users")
want_redirect="301 https://pbx.example.com/users"
[ "$HTTPS_PORT" = 443 ] || want_redirect="301 https://pbx.example.com:$HTTPS_PORT/users"
[ "$redirect" = "$want_redirect" ] || fail "port $HTTP_PORT answers $redirect"
ast "pjsip show transports" | grep 'transport-tls' >/dev/null || fail "Asterisk has no TLS transport"
pass "HTTPS on $HTTPS_PORT and the redirect on $HTTP_PORT; Asterisk's TLS transport with the certificate the server wrote"
# With HTTPS on, the plain port answers on this machine only (#857)
lan=$(hostname -I 2>/dev/null | awk '{print $1}')
if [ -n "$lan" ]; then
	curl -fsS --max-time 5 "http://$lan:3376/api/health" >/dev/null 2>&1 &&
		fail "the plain HTTP port answers on $lan with HTTPS on"
	pass "the plain HTTP port answers on this machine only, not on $lan"
fi

step "update with a new server image: the server is recreated, Asterisk keeps running"
# A music folder as a sound pack unpacked before #359 left it: the server's
# own group, mode 750. Asterisk cannot list it and plays no music (#1885)
chgrp -R 5061 "$music" && chmod 750 "$music"
ast "moh reload" >/dev/null
[ "$(moh_files)" = 0 ] || fail "Asterisk still lists music it cannot read: $(ast 'moh show files')"
keep_logs
server_before=$(cid $SERVER)
asterisk_before=$(cid $ASTERISK)
asterisk_started=$(started $ASTERISK)
keeper_before=$(cid $KEEPER)
# The images the way back puts back (#123)
server_image_before=$(docker inspect -f '{{.Image}}' $SERVER)
asterisk_image_before=$(docker inspect -f '{{.Image}}' $ASTERISK)
keeper_pid=$(docker inspect -f '{{.State.Pid}}' $KEEPER)
mkdir -p "$work/update1"
# CI's update brings a server with one more migration (E2E_MIGRATED_SERVER),
# so the way back below meets a database the image from before cannot open
if [ -n "${E2E_MIGRATED_SERVER:-}" ]; then
	cp "$E2E_MIGRATED_SERVER" "$work/update1/server.tar"
else
	rebuilt "$(docker inspect -f '{{.Config.Image}}' $SERVER)" "$work/update1/server.tar"
fi
hold_keeper
KEEPER_WAIT=4 bash "$manager" update --images-from "$work/update1" --load-unchecked-images 2>&1 | tee "$work/update1.out"
[ "$(cid $SERVER)" != "$server_before" ] || fail "the server was not recreated with its new image"
[ "$(cid $ASTERISK)" = "$asterisk_before" ] || fail "Asterisk was recreated although its image did not change"
[ "$(started $ASTERISK)" = "$asterisk_started" ] || fail "Asterisk was restarted by the server's update"
grep -q "Asterisk's image and configuration are unchanged" "$work/update1.out" || fail "the update does not say Asterisk stays"
wait_for "the link after the server's update" 60 connected
pass "the server runs its new image, Asterisk ran on"
# The backup before the update, kept as the way back with the images it
# replaced
update_backup=$(sed -n 's/^UPDATE_BACKUP=//p' "$DIR/rollback.env")
[ -n "$update_backup" ] && [ -f "$DIR/data/neopbx/backups/$update_backup" ] || fail "the update kept no backup: $(cat "$DIR/rollback.env" 2>&1)"
[ "$(sed -n 's/^ROLLBACK_SERVER=//p' "$DIR/rollback.env")" = "$server_image_before" ] || fail "rollback.env does not name the server's image from before"
[ "$(stat -c %a "$DIR/rollback.env")" = 600 ] || fail "rollback.env is $(stat -c %a "$DIR/rollback.env")"
manifest=$(tar -xOf "$DIR/data/neopbx/backups/$update_backup" manifest.json | tr -d " \n\t")
grep -q '"database"' <<<"$manifest" || fail "the backup before the update holds no database: $manifest"
grep -q '"contents":\[[^]]*"keys"' <<<"$manifest" && fail "the backup before the update holds the keys: $manifest"
pass "the update made a backup first and keeps it, with the images it replaced, as the way back"
[ "$(cid $KEEPER)" = "$keeper_before" ] || fail "the SIP keeper was recreated while it held a connection"
[ "$(docker inspect -f '{{.State.Pid}}' $KEEPER)" = "$keeper_pid" ] || fail "the SIP keeper was restarted while it held a connection"
[ "$(keeper_held)" = 1 ] || fail "the SIP keeper lost the connection it held over the server's update"
# Two keepers side by side (#2319): the second slot runs the new image, the
# keeper before drains with its connection
[ "$(docker inspect -f '{{.Image}}' $KEEPER_B)" = "$(docker inspect -f '{{.Image}}' $SERVER)" ] ||
	fail "the second slot does not run the server's new image"
[ "$(keeper_held_b)" = 0 ] || fail "the new keeper does not answer: $(keeper_held_b 2>&1)"
grep -q '"draining":true' <<<"$(docker exec "$KEEPER" neopbx-server sip-keeper status --json)" || fail "the keeper before does not say it drains"
grep -q "The SIP keeper runs the new image ($KEEPER_B); the one before ($KEEPER) waits idle once its 1 connection(s)" "$work/update1.out" ||
	fail "the update does not say the keeper before ends with its connection"
pass "the SIP keeper with a call ran on through the server's update with the same process, the new keeper beside it"
release_keeper
# The dropped connection waits 30 s for its browser; then the keeper before
# closes its socket and waits idle, its container still up so it does not
# come back as a fresh keeper of the old image
for _ in $(seq 1 45); do
	keeper_held >/dev/null 2>&1 || break
	sleep 1
done
keeper_held >/dev/null 2>&1 && fail "the keeper before still answers once it holds nothing"
[ "$(docker inspect -f '{{.State.Running}}' $KEEPER)" = true ] || fail "the drained keeper's container stopped, so its restart policy brings it back"
[ "$(docker inspect -f '{{.RestartCount}}' $KEEPER)" = 0 ] || fail "the drained keeper's container restarted"
[ "$(docker inspect -f '{{.HostConfig.RestartPolicy.Name}}' $KEEPER)" = no ] || fail "the drained keeper's container would start again after a reboot"
[ "$(cat "$DIR/sip-keeper-drained" 2>/dev/null)" = sip-keeper ] || fail "the install does not note the drained slot for start"
pass "the keeper before closed its socket once it held nothing; the new one runs"
# A restart of the drained container brings it back idle, not as a fresh
# keeper of the old image (review 107)
docker restart "$KEEPER" >/dev/null
sleep 5
[ "$(docker inspect -f '{{.State.Running}}' $KEEPER)" = true ] || fail "the drained keeper's container did not come back"
keeper_held >/dev/null 2>&1 && fail "the drained keeper came back as a keeper after its container's restart"
grep -q 'drained before this start' <<<"$(docker logs --tail 5 "$KEEPER" 2>&1)" || fail "the restarted keeper does not say it stays drained"
pass "the drained keeper's container comes back idle after a restart"
# The server's start gave the folder Asterisk's group back and had Asterisk
# load the music again
[ "$(mode "$music")" = "5061:5060 2750" ] || fail "the music folder after the start is $(mode "$music")"
wait_for "the music on hold back in Asterisk" 30 moh_listed
pass "a music folder Asterisk could not read is put right by the server's next start"

step "update with a new Asterisk image while no call is up: Asterisk is recreated"
keep_logs
asterisk_before=$(cid $ASTERISK)
mkdir -p "$work/update2"
rebuilt "$(docker inspect -f '{{.Config.Image}}' $ASTERISK)" "$work/update2/asterisk.tar"
bash "$manager" update --images-from "$work/update2" --load-unchecked-images 2>&1 | tee "$work/update2.out"
[ "$(cid $ASTERISK)" != "$asterisk_before" ] || fail "Asterisk was not recreated with its new image"
[ "$(health $ASTERISK)" = healthy ] || fail "Asterisk is not healthy after its update"
wait_for "the link after Asterisk's update" 60 connected
pass "Asterisk runs its new image and the server is connected again"
# The keeper that answers runs the server's image already: an update of
# Asterisk alone leaves the keepers as they are
grep -q "The SIP keeper's image is unchanged" "$work/update2.out" || fail "the update touched the SIP keepers"
[ "$(keeper_held_b)" = 0 ] || fail "the SIP keeper's second slot does not answer after Asterisk's update"
pass "the SIP keepers stay through an update of Asterisk alone"

step "stop the server only: Asterisk keeps running with the failsafe"
keep_logs
asterisk_before=$(cid $ASTERISK)
asterisk_started=$(started $ASTERISK)
bash "$manager" stop server
[ "$(docker inspect -f '{{.State.Running}}' $SERVER)" = false ] || fail "the server still runs"
sleep 15
[ "$(docker inspect -f '{{.State.Running}}' $ASTERISK)" = true ] || fail "Asterisk stopped with the server"
if [ "$(cid $ASTERISK)" != "$asterisk_before" ] || [ "$(started $ASTERISK)" != "$asterisk_started" ]; then
	fail "Asterisk was restarted when the server stopped"
fi
[ "$(health $ASTERISK)" = healthy ] || fail "Asterisk is $(health $ASTERISK) without the server"
failsafe_loaded || fail "the failsafe dialplan is gone without the server"
grep -qw neopbx <<<"$(ast 'ari show apps')" && fail "the ARI application is still registered without the server"
pass "Asterisk runs on, healthy, with the failsafe dialplan and without the ARI application"

step "start"
bash "$manager" start
[ "$(health $SERVER)" = healthy ] || fail "the server is not healthy after the start"
wait_for "the link after the start" 60 connected
sign_in
pass "both run again and the owner signs in"

# The firewall helper (decision P154b), switched on and off by update
# shellcheck source=install/test/sip-firewall.sh
. "$here/sip-firewall.sh"
HELPER=neopbx-sip-firewall
# helper_table: the helper's table, through a container that holds only
# the right to read and change the firewall
helper_table() {
	docker run --rm --network host --cap-drop ALL --cap-add NET_ADMIN --entrypoint nft \
		"$(docker inspect -f '{{.Config.Image}}' $SERVER)" list table inet "$FW_TABLE"
}
# caps CONTAINER FIELD: a capability set of the container's first process
caps() { docker exec "$1" sed -n "s/^$2:[[:space:]]*//p" /proc/1/status; }

FW_PASSWORD=$(owner_password)
fw_log() { docker logs --since "$1" "$ASTERISK"; }
fw_restart() { docker restart "$ASTERISK" >/dev/null; }
fw_refuse_check module
fw_module_away fw_restart docker exec -u 0 "$ASTERISK"
fw_refuse_check acl

step "the firewall helper: update --sip-firewall adds it, the server holds no right to the firewall"
keep_logs
[ "$(fw_mode)" = acl ] || fail "the Security page says $(fw_mode) before the helper runs"
bash "$manager" update --sip-firewall --images-from "$work/update1" --load-unchecked-images 2>&1 | tee "$work/update-fw.out"
[ -f "$DIR/compose.sip-firewall.yml" ] || fail "update --sip-firewall wrote no compose.sip-firewall.yml"
[ "$(docker inspect -f '{{.State.Running}}' $HELPER)" = true ] || fail "the helper container does not run"
[ "$(caps $HELPER CapEff)" = 0000000000001000 ] || fail "the helper holds $(caps $HELPER CapEff), not NET_ADMIN alone"
[ "$(caps $HELPER CapBnd)" = 0000000000001000 ] || fail "the helper's bounding set is $(caps $HELPER CapBnd)"
[ "$(docker inspect -f '{{.HostConfig.ReadonlyRootfs}} {{.HostConfig.NetworkMode}}' $HELPER)" = "true host" ] ||
	fail "the helper's root or network: $(docker inspect -f '{{.HostConfig.ReadonlyRootfs}} {{.HostConfig.NetworkMode}}' $HELPER)"
[ "$(docker inspect -f '{{range .Mounts}}{{.Destination}} {{end}}' $HELPER)" = "/run/neopbx-sip-firewall " ] ||
	fail "the helper mounts $(docker inspect -f '{{range .Mounts}}{{.Destination}} {{end}}' $HELPER)"
(( 16#$(caps $SERVER CapBnd) & 16#1000 )) && fail "the server's bounding set holds NET_ADMIN: $(caps $SERVER CapBnd)"
wait_for "the link after the helper came" 60 connected
pass "the helper holds NET_ADMIN alone, read-only and with its socket only; the server holds no NET_ADMIN"
FW_SOCKET=$(docker volume inspect -f '{{.Mountpoint}}' neopbx_sip-firewall)/sock
FW_SERVER_UID=5061
FW_PASSWORD=$(owner_password)
fw_check helper_table

step "the firewall helper: update --no-sip-firewall removes it and its table"
bash "$manager" update --no-sip-firewall --images-from "$work/update1" --load-unchecked-images 2>&1 | tee "$work/update-nofw.out"
docker inspect $HELPER >/dev/null 2>&1 && fail "the helper container is still there"
[ ! -f "$DIR/compose.sip-firewall.yml" ] || fail "compose.sip-firewall.yml is still there"
helper_table >/dev/null 2>&1 && fail "the table inet $FW_TABLE is still there"
wait_for "the link after the helper went" 60 connected
wait_for "the Security page in ACL mode" 60 fw_in_mode acl
pass "helper, file and table gone; Asterisk's ACL rejects blocked addresses again"
bash "$manager" update --sip-firewall --images-from "$work/update1" --load-unchecked-images >"$work/update-fw2.out" 2>&1 || {
	cat "$work/update-fw2.out"
	fail "update --sip-firewall failed the second time"
}
wait_for "the Security page in firewall mode again" 60 fw_in_mode firewall
fw_block >/dev/null
wait_for "the blocked address in the helper's table again" 60 fw_listed helper_table
bash "$manager" update --images-from "$work/update1" --load-unchecked-images >"$work/update-keep.out" 2>&1 || {
	cat "$work/update-keep.out"
	fail "an update after --sip-firewall failed"
}
[ "$(docker inspect -f '{{.State.Running}}' $HELPER)" = true ] || fail "an update without the switch dropped the helper"
wait_for "the blocked address in the table after the update" 60 fw_listed helper_table
pass "an update without the switch keeps the helper and its table"
helper_stop() { docker stop $HELPER >/dev/null; }
helper_start() { docker start $HELPER >/dev/null; }
server_started=$(docker inspect -f '{{.State.StartedAt}}' $SERVER)
fw_stop_check helper_stop helper_start helper_table
[ "$(docker inspect -f '{{.State.StartedAt}}' $SERVER)" = "$server_started" ] || fail "the server was restarted with the helper"
fw_module_back fw_restart helper_table docker exec -u 0 "$ASTERISK"
[ "$(docker inspect -f '{{.State.StartedAt}}' $SERVER)" = "$server_started" ] || fail "the server was restarted with the module"

step "dial-in by phone: the meetings fence keeps LiveKit SIP's RTP ports to this machine (#2407)"
keep_logs
FENCE=neopbx-meetings-fence
SIP=neopbx-livekit-sip
FENCE_TABLE=neopbx_meetings_neopbx
# nft_in_host ARGS...: nft on the host's ruleset, through a container that
# holds only the right to read and change the firewall
nft_in_host() {
	docker run --rm --network host --cap-drop ALL --cap-add NET_ADMIN --entrypoint nft \
		"$(docker inspect -f '{{.Config.Image}}' $SERVER)" "$@"
}
fence_table() { nft_in_host list table inet "$FENCE_TABLE"; }
fence_rule() { grep -qF "iifname != \"lo\" udp dport $1 drop" <<<"$(fence_table 2>/dev/null)"; }
# meetings_logs: the meetings containers' state and log, on a failure
meetings_logs() {
	docker ps -a --filter name=neopbx- --format '{{.Names}} {{.Status}}' >&2 || true
	local c
	for c in $FENCE $SIP neopbx-livekit neopbx-valkey; do
		printf -- '--- %s\n' "$c" >&2
		docker logs --tail 30 "$c" 2>&1 | LC_ALL=C tr -d '\000-\010\013-\037\177' >&2 || true
	done
}
# set_env KEY VALUE: the one line that sets the key in .env
set_env() {
	sed -i -E "/^#? ?$1=/d" "$DIR/.env"
	printf '%s=%s\n' "$1" "$2" >>"$DIR/.env"
}
# until_or_logs WHAT SECONDS COMMAND...: wait_for that shows the meetings
# containers when it gives up
until_or_logs() {
	local what=$1 seconds=$2 i
	shift 2
	for ((i = 0; i < seconds; i++)); do
		"$@" >/dev/null 2>&1 && return 0
		sleep 1
	done
	meetings_logs
	fail "$what (waited $seconds s)"
}
set_env NEOPBX_MEETINGS on
set_env NEOPBX_MEETINGS_DIAL_IN on
set_env COMPOSE_PROFILES meetings,meetings-dial-in
bash "$manager" update --images-from "$work/update1" --load-unchecked-images >"$work/update-dial-in.out" 2>&1 || {
	cat "$work/update-dial-in.out"
	meetings_logs
	fail "the update that turns dial-in on failed"
}
grep -q "nftables takes the meetings fence's table" "$work/update-dial-in.out" || fail "the update did not check nftables: $(cat "$work/update-dial-in.out")"
[ "$(health $FENCE)" = healthy ] || fail "the fence is $(health $FENCE)"
[ "$(caps $FENCE CapEff)" = 0000000000001000 ] && [ "$(caps $FENCE CapBnd)" = 0000000000001000 ] ||
	fail "the fence holds $(caps $FENCE CapEff) (bounding $(caps $FENCE CapBnd)), not NET_ADMIN alone"
[ "$(docker inspect -f '{{.HostConfig.ReadonlyRootfs}} {{.HostConfig.NetworkMode}}' $FENCE)" = "true host" ] ||
	fail "the fence's root or network: $(docker inspect -f '{{.HostConfig.ReadonlyRootfs}} {{.HostConfig.NetworkMode}}' $FENCE)"
mounts=$(docker inspect -f '{{range .Mounts}}{{.Destination}}:{{.RW}}{{"\n"}}{{end}}' $FENCE | sed '/^$/d' | sort | paste -sd ' ')
[ "$mounts" = "/meetings:false /run/neopbx-meetings-fence:true" ] || fail "the fence mounts $mounts"
fence_rule 51000-51199 || fail "the fence's table: $(fence_table 2>&1)"
pass "an update with dial-in starts the fence, which holds NET_ADMIN alone, reads the meetings folder only and drops UDP to 51000-51199 that does not come in on the loopback"
# The update started the meetings' services of the profiles that are on
# (#2449), each from the image compose.yml and .env name
# compose_image SERVICE: the image compose takes for the service
compose_image() {
	(cd "$DIR" && docker compose -f compose.yml --env-file .env config --format json 2>/dev/null) |
		python3 -c 'import json, sys; print(json.load(sys.stdin)["services"][sys.argv[1]]["image"])' "$1"
}
runs_image() { [ "$(docker inspect -f '{{.State.Running}} {{.Config.Image}}' "neopbx-$1" 2>/dev/null)" = "true $(compose_image "$1")" ]; }
for svc in valkey livekit livekit-sip; do
	runs_image "$svc" || {
		cat "$work/update-dial-in.out"
		meetings_logs
		fail "after the update neopbx-$svc does not run $(compose_image "$svc"): $(docker inspect -f '{{.State.Status}} {{.Config.Image}}' "neopbx-$svc" 2>&1)"
	}
done
docker inspect neopbx-egress >/dev/null 2>&1 && fail "the update started Egress, whose profile is off"
pass "the update started Valkey, LiveKit and LiveKit SIP from compose.yml's images, and not Egress"
sip_runs() { grep -qx livekit-sip <<<"$(docker exec $SIP sh -c 'cat /proc/[0-9]*/comm 2>/dev/null')"; }
sip_waits() { [ "$(docker inspect -f '{{.State.Running}}' $SIP 2>/dev/null)" = true ] && ! sip_runs; }
until_or_logs "LiveKit SIP runs" 120 sip_runs
sign_in
dial_in_is() { grep -q "\"dial_in_state\":\"$1\"" <<<"$(curl -fsS -b "$work/jar" "$BASE/api/meetings/status")"; }
until_or_logs "dial-in offered" 90 dial_in_is ok
pass "LiveKit SIP runs once the fence is in, and the server offers dial-in"
# A packet that comes in on another interface than the loopback: from a
# container on Docker's bridge to the host's address there. A listener on
# every address of the host, in LiveKit SIP's RTP ports and just after
# them, gets what reaches it; the loopback is the control.
gw=$(docker network inspect bridge -f '{{(index .IPAM.Config 0).Gateway}}')
[ -n "$gw" ] || fail "Docker's bridge has no gateway address"
fence_got() {
	local port=$1
	rm -f "$work/fence-got"
	python3 -c '
import socket, sys
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.bind(("0.0.0.0", int(sys.argv[1])))
s.settimeout(6)
got = []
try:
    while True:
        got.append(s.recvfrom(100)[0].decode().strip())
except socket.timeout:
    pass
open(sys.argv[2], "w").write(" ".join(sorted(got)))' "$port" "$work/fence-got" &
	local listener=$!
	sleep 1
	docker run --rm --network bridge --entrypoint /bin/sh "$(docker inspect -f '{{.Config.Image}}' $SERVER)" \
		-c 'echo bridge | nc -u -w1 "$1" "$2"' _ "$gw" "$port" >/dev/null 2>&1 || true
	python3 -c 'import socket, sys; socket.socket(socket.AF_INET, socket.SOCK_DGRAM).sendto(b"loopback", ("127.0.0.1", int(sys.argv[1])))' "$port"
	wait "$listener" || true
	cat "$work/fence-got" 2>/dev/null || echo "no log"
}
[ "$(fence_got 51200)" = "bridge loopback" ] || fail "past LiveKit SIP's RTP ports the listener did not get both packets: $(fence_got 51200)"
[ "$(fence_got 51150)" = "loopback" ] || fail "the fence let UDP from $gw reach LiveKit SIP's RTP ports: $(fence_got 51150)"
pass "UDP from Docker's bridge reaches port 51200 but not 51150, among LiveKit SIP's RTP ports; the loopback reaches both"
# Other media ports, so other RTP ports for LiveKit SIP: the server writes
# them into sip.yaml, the fence follows, and LiveKit SIP starts again
# behind it for them
# and, in the same update, another image for Valkey (the same version by
# tag alone): the update makes Valkey again from it, and starts LiveKit
# again for its new configuration
sip_started=$(started $SIP)
livekit_started=$(started neopbx-livekit)
valkey_id=$(cid neopbx-valkey)
set_env NEOPBX_MEETINGS_RTC_PORT_START 40000
set_env NEOPBX_MEETINGS_RTC_PORT_END 40999
set_env VALKEY_TAG 9.1.4-alpine
bash "$manager" update --images-from "$work/update1" --load-unchecked-images >"$work/update-dial-in-ports.out" 2>&1 || {
	cat "$work/update-dial-in-ports.out"
	meetings_logs
	fail "the update with other media ports failed"
}
until_or_logs "the fence on 41000-41199" 60 fence_rule 41000-41199
sip_restarted() { [ "$(started $SIP)" != "$sip_started" ] && sip_runs; }
until_or_logs "LiveKit SIP started again for the new ports" 60 sip_restarted
[ "$(cid neopbx-valkey)" != "$valkey_id" ] && runs_image valkey && [ "$(compose_image valkey)" = valkey/valkey:9.1.4-alpine ] ||
	fail "the update did not make Valkey again from valkey/valkey:9.1.4-alpine: $(docker inspect -f '{{.Config.Image}}' neopbx-valkey 2>&1)"
[ "$(started neopbx-livekit)" != "$livekit_started" ] || fail "LiveKit did not start again for its new configuration: $(cat "$work/update-dial-in-ports.out")"
until_or_logs "dial-in offered on the new ports" 60 dial_in_is ok
[ "$(fence_got 41150)" = "loopback" ] || fail "the fence let UDP from $gw reach LiveKit SIP's new RTP ports: $(fence_got 41150)"
pass "with other media ports the fence drops UDP to 41000-41199 from Docker's bridge, LiveKit SIP and LiveKit started again for them, and Valkey runs its new image"
# As after a reboot: no mark and no fence. LiveKit SIP waits for it, and
# the server says why dial-in is not offered
docker stop $FENCE >/dev/null
rm -f "$(docker volume inspect -f '{{.Mountpoint}}' neopbx_meetings-fence)/ready"
docker restart $SIP >/dev/null
until_or_logs "LiveKit SIP waiting for the fence" 30 sip_waits
grep -q "Waiting for the meetings fence" <<<"$(docker logs --since 1m $SIP 2>&1)" || fail "LiveKit SIP does not say what it waits for"
until_or_logs "dial-in refused with the fence down" 60 dial_in_is fence_down
docker start $FENCE >/dev/null
until_or_logs "LiveKit SIP runs once the fence is back" 60 sip_runs
until_or_logs "dial-in offered again" 60 dial_in_is ok
pass "without the fence's mark LiveKit SIP waits and the server says fence_down; with the fence back both go on"
# Dial-in off: LiveKit SIP goes, then the fence with its table
set_env COMPOSE_PROFILES meetings
set_env NEOPBX_MEETINGS_DIAL_IN off
bash "$manager" update --images-from "$work/update1" --load-unchecked-images >"$work/update-dial-in-off.out" 2>&1 || {
	cat "$work/update-dial-in-off.out"
	fail "the update that turns dial-in off failed"
}
docker inspect $SIP >/dev/null 2>&1 && fail "LiveKit SIP's container is still there"
docker inspect $FENCE >/dev/null 2>&1 && fail "the fence's container is still there"
tables=$(nft_in_host list tables) || fail "nft does not list the tables"
grep -q "$FENCE_TABLE" <<<"$tables" && fail "the table inet $FENCE_TABLE is still there: $tables"
pass "an update without dial-in removes LiveKit SIP, the fence and its table"
# Meetings off again for the steps after this one
set_env NEOPBX_MEETINGS off
set_env COMPOSE_PROFILES ""
set_env NEOPBX_MEETINGS_RTC_PORT_START 50000
set_env NEOPBX_MEETINGS_RTC_PORT_END 50999
sed -i '/^VALKEY_TAG=/d' "$DIR/.env"
bash "$manager" update --images-from "$work/update1" --load-unchecked-images >"$work/update-meetings-off.out" 2>&1 || {
	cat "$work/update-meetings-off.out"
	fail "the update that turns meetings off failed"
}
for c in neopbx-livekit neopbx-valkey; do
	docker inspect "$c" >/dev/null 2>&1 && fail "an update with meetings off left $c"
done
pass "an update with meetings off removes LiveKit and Valkey"
wait_for "the link after meetings went" 60 connected

step "the way back from the last update that replaced the server (#123)"
keep_logs
# A session from after the update: the restore of the backup from before
# ends it
sign_in
curl -fsS -b "$work/jar" "$BASE/api/pbx/status" >/dev/null || fail "no session after the update"
bash "$manager" rollback --yes >"$work/rollback.out" 2>&1 || {
	cat "$work/rollback.out"
	fail "the rollback failed"
}
[ "$(docker inspect -f '{{.Image}}' $SERVER)" = "$server_image_before" ] || fail "the server does not run its image from before the update"
[ "$(docker inspect -f '{{.Image}}' $ASTERISK)" = "$asterisk_image_before" ] || fail "Asterisk does not run its image from before the update"
[ "$(health $SERVER)" = healthy ] && [ "$(health $ASTERISK)" = healthy ] || fail "not healthy after the rollback"
wait_for "the link after the rollback" 60 connected
[ "$(curl -s -o /dev/null -w '%{http_code}' -b "$work/jar" "$BASE/api/pbx/status")" = 401 ] || fail "a session from after the update survived the rollback"
grep -q "Restored" "$work/rollback.out" || fail "the rollback did not say it restored: $(cat "$work/rollback.out")"
# The database the update left is kept as it lay, beside the backups
ls -d "$DIR"/data/neopbx/backups/database-as-is-* >/dev/null 2>&1 || fail "the rollback kept no copy of the database it replaced"
if [ -n "${E2E_MIGRATED_SERVER:-}" ]; then
	# The update's migration ran: the image from before restores its
	# backup without opening the database, which is ahead of it
	if ! grep -q "with the server from before the update" "$work/rollback.out" || grep -q "with the server of the update" "$work/rollback.out"; then
		fail "the server from before did not restore its backup over the migrated database: $(cat "$work/rollback.out")"
	fi
	pass "the update's migration ran, and the server from before restores its backup over it and runs"
fi
if ! grep -q "What the way back changes" "$work/rollback.out" || ! grep -q "Since then:" "$work/rollback.out"; then
	fail "the rollback did not say what it changes: $(cat "$work/rollback.out")"
fi
pass "rollback puts back the server's and Asterisk's images from before and restores the backup"
grep -q '^ROLLBACK_SERVER=' "$DIR/rollback.env" && fail "rollback.env still offers the way back"
out=$(bash "$manager" rollback --yes 2>&1) && fail "a second rollback went through: $out"
grep -q 'There is no way back' <<<"$out" || fail "a second rollback says: $out"
pass "the way back is used once"
sign_in

if [ -n "${E2E_FAILING_SERVER:-}" ]; then
	step "the way back from an update whose migration fails (#123)"
	keep_logs
	server_image_before=$(docker inspect -f '{{.Image}}' $SERVER)
	mkdir -p "$work/failing"
	cp "$E2E_FAILING_SERVER" "$work/failing/server.tar"
	# The server ends within a second or two, each time Docker starts it again
	if bash "$manager" update --timeout 20 --images-from "$work/failing" --load-unchecked-images >"$work/update-failing.out" 2>&1; then
		fail "an update whose migration fails went through: $(cat "$work/update-failing.out")"
	fi
	grep -q "neopbx-docker.sh rollback" "$work/update-failing.out" || fail "the failed update does not name the way back: $(cat "$work/update-failing.out")"
	pass "an update whose migration fails stops and names the way back"
	rm -rf "$DIR"/data/neopbx/backups/database-as-is-*
	bash "$manager" rollback --yes >"$work/rollback-failing.out" 2>&1 || {
		cat "$work/rollback-failing.out"
		fail "the rollback after the failed migration failed"
	}
	[ "$(docker inspect -f '{{.Image}}' $SERVER)" = "$server_image_before" ] || fail "the server does not run its image from before the failed update"
	[ "$(health $SERVER)" = healthy ] || fail "the server is not healthy after the rollback"
	wait_for "the link after the rollback from the failed update" 60 connected
	ls -d "$DIR"/data/neopbx/backups/database-as-is-* >/dev/null 2>&1 || fail "the rollback kept no copy of the half-migrated database"
	sign_in
	pass "rollback brings the server from before back over the half-migrated database, healthy, and keeps that database"
fi

step "uninstall: the data stays"
keep_logs
server_image=$(docker inspect -f '{{.Config.Image}}' $SERVER)
bash "$manager" uninstall --yes
docker inspect $SERVER >/dev/null 2>&1 && fail "the server container is still there"
docker inspect $ASTERISK >/dev/null 2>&1 && fail "the Asterisk container is still there"
docker inspect $KEEPER >/dev/null 2>&1 && fail "the SIP keeper's container is still there"
grep -q 'sip-keeper$' <<<"$(docker volume ls -q)" && fail "the SIP keeper's volume is still there"
docker inspect $HELPER >/dev/null 2>&1 && fail "the firewall helper's container is still there"
docker run --rm --network host --cap-drop ALL --cap-add NET_ADMIN --entrypoint nft "$server_image" \
	list table inet "$FW_TABLE" >/dev/null 2>&1 && fail "the uninstall left the table inet $FW_TABLE"
[ ! -f "$DIR/compose.sip-firewall.yml" ] || fail "compose.sip-firewall.yml is still there"
if [ ! -f "$DIR/.env" ] || [ ! -f "$DIR/data/neopbx/neopbx.db" ]; then
	fail "the data or the settings are gone"
fi
[ ! -f "$DIR/compose.yml" ] || fail "compose.yml is still there"
pass "containers gone, data and settings kept"

step "install again over the kept data"
seed_env
bash "$repo/install/install.sh" --images-from "$images" --load-unchecked-images --yes "$@" >"$work/install2.out" 2>&1 || {
	cat "$work/install2.out"
	fail "the second install failed"
}
grep -q 'The owner account exists already' "$work/install2.out" || fail "the second install made a new owner"
wait_for "the link after the second install" 60 connected
sign_in
pass "the second install uses the kept data: the owner signs in with the first password"

step "a backup restored on another install"
printf 'Fernhill passphrase\n' >"$work/passphrase"
old_password=$(owner_password)
# The backups the updates above made stay in the kept data: this step's
# file is the one that was not there before
before_e2e=$(find "$DIR/data/neopbx/backups" -name 'neopbx-*.tar' | sort)
bash "$manager" backup --passphrase-file "$work/passphrase" --name "e2e" >"$work/backup.out" 2>&1 || {
	cat "$work/backup.out"
	fail "the backup failed"
}
backup_file=$(comm -13 <(printf '%s\n' "$before_e2e") <(find "$DIR/data/neopbx/backups" -name 'neopbx-*.tar' | sort) | head -n 1)
[ -n "$backup_file" ] || fail "no backup file in $DIR/data/neopbx/backups"
cp "$backup_file" "$work/backup.tar"
grep -qx 'payload.tar.gz.age' <<<"$(tar -tf "$work/backup.tar")" || fail "the backup is not encrypted: $(tar -tf "$work/backup.tar")"
grep -q '"settings_file"' <(tar -xOf "$work/backup.tar" manifest.json) || fail "the backup lacks the settings file"
pass "the backup holds the settings file and is encrypted"
# A backup the server makes by itself, as the console's and the schedule's
# do, holds .env too: the container mounts it read-only for that (#254)
before_backups=$(find "$DIR/data/neopbx/backups" -name 'neopbx-*.tar' | sort)
docker exec -i -u neopbx "$SERVER" neopbx-server backup --passphrase-file - --name server-made <"$work/passphrase" >"$work/backup-server.out" 2>&1 || {
	cat "$work/backup-server.out"
	fail "the server's own backup failed"
}
server_made=$(comm -13 <(printf '%s\n' "$before_backups") <(find "$DIR/data/neopbx/backups" -name 'neopbx-*.tar' | sort) | head -n 1)
[ -n "$server_made" ] || fail "the server's own backup made no file"
tar -xOf "$server_made" manifest.json | python3 -c 'import json, sys; sys.exit(0 if "settings_file" in json.load(sys.stdin)["contents"] else 1)' ||
	fail "the server's own backup lacks the settings file: $(tar -xOf "$server_made" manifest.json)"
docker exec "$SERVER" sh -c ': >>/etc/neopbx/settings.env' 2>/dev/null && fail "the server's container can write the settings file"
pass "a backup the server makes by itself holds the settings file, which the container cannot change"
keep_logs
bash "$manager" uninstall --purge --yes
seed_env
bash "$repo/install/install.sh" --images-from "$images" --load-unchecked-images --yes "$@" >"$work/install3.out" 2>&1 || {
	cat "$work/install3.out"
	fail "the fresh install failed"
}
wait_for "the link of the fresh install" 60 connected
[ "$(owner_password)" != "$old_password" ] || fail "the fresh install has the old owner password"
asterisk_before=$(cid $ASTERISK)
bash "$manager" restore "$work/backup.tar" --passphrase-file "$work/passphrase" --yes >"$work/restore.out" 2>&1 || {
	cat "$work/restore.out"
	fail "the restore failed"
}
wait_for "the link after the restore" 60 connected
[ "$(cid $ASTERISK)" = "$asterisk_before" ] || fail "the restore recreated Asterisk"
sign_in "$old_password"
pass "after the restore the owner signs in with the password of the first install"
[ -f "$DIR/data/neopbx/restored-settings.env" ] || fail "the backup's settings file was not put beside"
safety=("$DIR"/data/neopbx/backups/neopbx-*-safety-*.tar)
[ -f "${safety[0]}" ] || fail "no safety backup of the fresh install"
pass "the backup's settings file and a safety backup are there"

step "a new owner password deletes the first owner password file (#124)"
[ -f "$DIR/data/neopbx/first-owner-password" ] || fail "the fresh install left no first owner password file"
new_password=$(od -An -N12 -tx1 /dev/urandom | tr -d ' \n')
csrf=$(curl -fsS -c "$work/jar" -b "$work/jar" "$BASE/api/auth/state" | sed -n 's/.*"csrf_token":"\([^"]*\)".*/\1/p')
printf '{"current_password":"%s","new_password":"%s"}' "$old_password" "$new_password" |
	curl -fsS -o "$work/password.out" -c "$work/jar" -b "$work/jar" -X PUT -H 'Content-Type: application/json' \
		-H "X-CSRF-Token: $csrf" --data-binary @- "$BASE/api/me/password" || fail "the owner's password change failed"
[ ! -e "$DIR/data/neopbx/first-owner-password" ] || fail "the first owner password file stays after the owner's new password"
bash "$manager" status >"$work/status-password.out" 2>&1 || true
grep -q 'first owner password' "$work/status-password.out" && fail "status still warns of the file: $(cat "$work/status-password.out")"
pass "the owner's new password deletes the file, and status no longer warns of it"

step "the logs"
keep_logs
bash "$manager" uninstall --purge --yes
[ ! -e "$DIR" ] || fail "$DIR is still there after uninstall --purge"
pass "uninstall --purge removed $DIR"

# An empty line matches no log line, so the list is never empty
allow=(-e '^$')
while IFS= read -r line; do
	case "$line" in '' | '#'*) continue ;; esac
	allow+=(-e "$line")
done <"$here/log-allow.txt"
found=$(cat "$logs"/*.log | grep -E '(^|[^A-Za-z_])ERROR([^A-Za-z_]|$)' | grep -v -E "${allow[@]}" || true)
if [ -n "$found" ]; then
	# Only the lines it objects to: the containers' tails would bury them
	printf 'FAIL ERROR lines in the containers'"'"' logs that log-allow.txt does not list:\n%s\n' "$found" >&2
	exit 1
fi
pass "no ERROR in either container's log outside the allow list ($(find "$logs" -name "*.log" | wc -l) logs)"

step "the first-run setup asks for its code while no owner exists (#135)"
seed_env
bash "$repo/install/install.sh" --images-from "$images" --load-unchecked-images --no-setup --yes "$@" >"$work/install4.out" 2>&1 || {
	cat "$work/install4.out"
	fail "the install with --no-setup failed"
}
code_file=$DIR/data/neopbx/setup-code
grep -q "sudo cat $code_file" "$work/install4.out" || fail "the summary does not say where the setup code is: $(cat "$work/install4.out")"
[ "$(mode "$code_file")" = "5061:5061 600" ] || fail "the code file is $(mode "$code_file")"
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
bash "$manager" status >"$work/status4.out" 2>&1 || true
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
printf '\nThe Docker install works from start to end.\n'
