#!/bin/bash
#
# Tests of the native manager's functions that need no root, no systemd
# and no network: the settings file, the fixed folders, where the build
# comes from and how it is checked, the units, the update's plan for
# Asterisk, the binary swap and the database copy, the arguments, and the
# installer's --native options. Runs in a few seconds; CI runs it on every
# pull request.
#
#   install/test/native-unit.sh

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
install=$(cd "$here/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# The functions only: the script runs main only when started directly
# shellcheck source=install/neopbx.sh
. "$install/neopbx.sh"
set +e
trap 'rm -rf "$work"' EXIT

check() {
	local what=$1 want=$2 got=$3
	if [ "$want" = "$got" ]; then
		printf 'ok   %s\n' "$what"
	else
		printf 'FAIL %s\n  want: %s\n  got:  %s\n' "$what" "$want" "$got"
		failures=$((failures + 1))
	fi
}

# yes_no COMMAND...: yes when the command succeeds
yes_no() { if ("$@") >/dev/null 2>&1; then echo yes; else echo no; fi; }

# Everything the functions write goes under a scratch root; owners cannot
# change without root
ROOT=$work/root
mkdir -p "$ROOT"
chown() { :; }
# The manager's work folder; get_build makes its own when this is empty
WORK=$work/work
mkdir -p "$WORK"

# --- The settings file ---

write_env >/dev/null
env_file=$ROOT/etc/neopbx/neopbx.env
check "a new settings file has the template's content" "$(env_template)" "$(cat "$env_file")"
check "a new settings file is not readable by others" 640 "$(stat -c %a "$env_file")"
check "the server listens on every address" 0.0.0.0 "$(env_get NEOPBX_HOST)"
# A new install serves HTTPS on 443 as the Docker install does (#207): the
# unit gets the capability for ports below 1024, plain HTTP stays on this
# machine
check "a new settings file turns HTTPS on, with plain HTTP on the loopback" "on 443 80 127.0.0.1" \
	"$(https_on && echo on || echo off) $(env_get NEOPBX_HTTPS_PORT) $(env_get NEOPBX_HTTP_PORT) $(env_get NEOPBX_PLAIN_HOST)"
check "so the server's unit holds the capability for 443 and 80" \
	"AmbientCapabilities=CAP_NET_BIND_SERVICE CapabilityBoundingSet=CAP_NET_BIND_SERVICE" \
	"$(server_unit | grep -E '^(AmbientCapabilities|CapabilityBoundingSet)=' | xargs)"
check "env_get reads a set key" 3376 "$(env_get NEOPBX_PORT)"
check "env_get takes the default for a commented-out key" fallback "$(env_get NEOPBX_EXTERNAL_ADDRESS fallback)"

cat >"$env_file" <<'EOF'
# mine
NEOPBX_PORT="4000"
export NEOPBX_SIP_PORT=5070
# NEOPBX_SIP_TLS_PORT=5071
NEOPBX_EXTERNAL_ADDRESS=pbx.example.net
NEOPBX_EXTERNAL_ADDRESS='pbx2.example.net'
EOF
before=$(cat "$env_file")
write_env >/dev/null
after=$(cat "$env_file")
check "an existing file keeps every line it had" "$before" "$(head -n "$(wc -l <<<"$before")" <<<"$after")"
check "the keys it lacks are added once" \
	"NEOPBX_HOST NEOPBX_HTTPS NEOPBX_HTTPS_PORT NEOPBX_HTTP_PORT NEOPBX_PUBLIC_HOST NEOPBX_PLAIN_HOST NEOPBX_SETUP_CODE_FILE NEOPBX_PROVISIONING_PORT NEOPBX_PROVISIONING_HTTP_PORT NEOPBX_DATA_DIR NEOPBX_MEDIA_DIR NEOPBX_SOUND_PACKS_DIR NEOPBX_RTP_PORT_START NEOPBX_RTP_PORT_END NEOPBX_LOCAL_NETWORKS NEOPBX_TRUST_PROXY NEOPBX_TIMEZONE NEOPBX_LOG_LEVEL NEOPBX_MEETINGS NEOPBX_MEETINGS_DIAL_IN NEOPBX_MEETINGS_RTC_PORT_START NEOPBX_MEETINGS_RTC_PORT_END NEOPBX_MEETINGS_RTC_TCP_PORT NEOPBX_MEETINGS_NODE_IP" \
	"$(tail -n +"$(($(wc -l <<<"$before") + 1))" <<<"$after" | sed -n 's/^#\{0,1\} \{0,1\}\([A-Z][A-Z0-9_]*\)=.*/\1/p' | xargs)"
check "an existing file gets the HTTPS keys commented out, so an update does not turn HTTPS on" \
	"# NEOPBX_HTTPS=on|# NEOPBX_HTTPS_PORT=443|# NEOPBX_HTTP_PORT=80|# NEOPBX_PLAIN_HOST=127.0.0.1|off" \
	"$(grep -E '^# NEOPBX_(HTTPS|HTTPS_PORT|HTTP_PORT|PLAIN_HOST)=' "$env_file" | paste -sd'|')|$(https_on && echo on || echo off)"
write_env >/dev/null
check "a second run adds nothing" "$after" "$(cat "$env_file")"
check "env_get strips double quotes" 4000 "$(env_get NEOPBX_PORT)"
check "env_get reads an exported key" 5070 "$(env_get NEOPBX_SIP_PORT)"
check "env_get takes the last line and strips single quotes" pbx2.example.net "$(env_get NEOPBX_EXTERNAL_ADDRESS)"
# The console speaks plain HTTP, for this network: the LAN address, not the
# external one (#155)
hostname() { [ "$1" = -I ] && echo "192.168.1.20 10.8.0.1"; }
check "the console's address is the LAN address" "http://192.168.1.20:4000/" "$(console_url)"
check "and says where it can be opened from" "Plain HTTP, for this network only: keep port 4000 closed to the internet." \
	"$(console_note | xargs)"
kept_console=$(cat "$env_file")
printf 'NEOPBX_HTTPS=on\nNEOPBX_PUBLIC_HOST=pbx.example.com\n' >"$env_file"
check "with HTTPS the console's address is the public name, without a note" "https://pbx.example.com/ " \
	"$(console_url) $(console_note)"
printf '%s\n' "$kept_console" >"$env_file"
unset -f hostname

# The audio ports leave out 10080, which browsers never send to (#1201)
kept_env=$(cat "$env_file")
check "a new settings file starts the audio ports above 10080" "10082 10999" \
	"$(env_template | sed -n 's/^NEOPBX_RTP_PORT_\(START\|END\)=//p' | xargs)"
printf 'NEOPBX_RTP_PORT_START=10000\nNEOPBX_RTP_PORT_END="10999"\n' >"$env_file"
write_env >/dev/null
check "an update moves the old default range to 10082-10999" "10082 10999" \
	"$(env_get NEOPBX_RTP_PORT_START) $(env_get NEOPBX_RTP_PORT_END)"
printf 'NEOPBX_RTP_PORT_START=10000\nNEOPBX_RTP_PORT_END=20000\n' >"$env_file"
write_env >/dev/null
check "an update keeps a range set by hand" "10000 20000" \
	"$(env_get NEOPBX_RTP_PORT_START) $(env_get NEOPBX_RTP_PORT_END)"
out=$( (check_rtp_range update) 2>&1)
check "an update warns about a range that holds 10080" "0 yes" \
	"$? $(grep -q 'browsers never send to' <<<"$out" && echo yes || echo no)"
out=$( (check_rtp_range install) 2>&1)
check "an install refuses a range that holds 10080" "1 yes" \
	"$? $(grep -q 'Browsers never send to port 10080: start the range above it.' <<<"$out" && echo yes || echo no)"
printf 'NEOPBX_RTP_PORT_START=10082\nNEOPBX_RTP_PORT_END=10999\n' >"$env_file"
out=$( (check_rtp_range install) 2>&1)
check "an install takes a range above 10080 without a word" "0 " "$? $out"

# A SIP port below 1024, which Asterisk without capabilities cannot take (#218)
printf 'NEOPBX_SIP_PORT=506\n' >"$env_file"
out=$( (check_sip_ports) 2>&1)
check "a SIP port below 1024 is refused and named, with the way out" "1 yes yes" \
	"$? $(grep -q 'NEOPBX_SIP_PORT=506 is below 1024' <<<"$out" && echo yes || echo no) $(grep -q 'from 1024 up' <<<"$out" && echo yes || echo no)"
printf 'NEOPBX_SIP_TLS_PORT=443\n' >"$env_file"
out=$( (check_sip_ports) 2>&1)
check "a SIP over TLS port below 1024 is refused" "1 yes" "$? $(grep -q 'NEOPBX_SIP_TLS_PORT=443' <<<"$out" && echo yes || echo no)"
printf 'NEOPBX_SIP_PORT=5070\nNEOPBX_SIP_TLS_PORT=1024\n' >"$env_file"
out=$( (check_sip_ports) 2>&1)
check "ports from 1024 up pass without a word" "0 " "$? $out"
printf '%s\n' "$kept_env" >"$env_file"

# --- The fixed folders and the database ---

check "the template's folders pass" yes "$(yes_no check_paths)"
echo 'NEOPBX_DATA_DIR=/var/lib/neopbx/' >>"$env_file"
check "a trailing slash is the same folder" yes "$(yes_no check_paths)"
echo 'NEOPBX_DATA_DIR=/srv/pbx' >>"$env_file"
out=$( (check_paths) 2>&1)
check "a moved data folder is refused" yes "$(grep -q 'NEOPBX_DATA_DIR=/srv/pbx (the native install uses /var/lib/neopbx)' <<<"$out" && echo yes || echo no)"
echo 'NEOPBX_DATA_DIR=/var/lib/neopbx' >>"$env_file"
echo 'NEOPBX_ASTERISK_CONTROL=/run/other/asterisk.ctl' >>"$env_file"
check "a moved control socket is refused" no "$(yes_no check_paths)"
echo 'NEOPBX_ASTERISK_CONTROL=/run/asterisk/asterisk.ctl' >>"$env_file"

check "the database is the SQLite file in the data folder" /var/lib/neopbx/neopbx.db "$(sqlite_db)"
echo 'NEOPBX_DATABASE_URL=sqlite:///var/lib/neopbx/pbx.db' >>"$env_file"
check "a sqlite:// address names the file" /var/lib/neopbx/pbx.db "$(sqlite_db)"
echo 'NEOPBX_DATABASE_URL=postgres://pbx@db/pbx' >>"$env_file"
check "PostgreSQL has no file" "" "$(sqlite_db)"

# --- Where the build comes from ---

arch() { echo amd64; }
from=$work/from
mkdir -p "$from"
fake_server() {
	# shellcheck disable=SC2016 # $1 is the fake's argument
	printf '#!/bin/sh\n[ "$1" = version ] && echo "neopbx-server %s (abc, 2026-12-05T00:00:00.000Z)" && exit 0\nexit 1\n' "$2" >"$1"
	chmod 0755 "$1"
	(cd "$(dirname "$1")" && sha256sum "$(basename "$1")" >"$(basename "$1").sha256")
}
# fake_tarball FILE REF [EXTRA PATH]: a tarball laid out as the build packs it
fake_tarball() {
	local t
	t=$(mktemp -d)
	mkdir -p "$t/opt/neopbx/asterisk/sbin" "$t/opt/neopbx/asterisk/share/neopbx"
	printf '#!/bin/sh\necho "Asterisk 24.0.0"\n' >"$t/opt/neopbx/asterisk/sbin/asterisk"
	chmod 0755 "$t/opt/neopbx/asterisk/sbin/asterisk"
	printf 'recipe_ref=%s\n' "$2" >"$t/opt/neopbx/asterisk/share/neopbx/buildinfo.txt"
	if [ -n "${3:-}" ]; then
		mkdir -p "$t/$(dirname "$3")"
		echo x >"$t/$3"
	fi
	tar -C "$t" -czf "$1" opt ${3:+"$3"}
	rm -rf "$t"
	(cd "$(dirname "$1")" && sha256sum "$(basename "$1")" >"$(basename "$1").sha256")
}

FROM=$from
out=$( (get_build) 2>&1)
check "a folder without a server binary is refused" yes "$(grep -q 'has no server binary for amd64' <<<"$out" && echo yes || echo no)"
fake_server "$from/neopbx-server-0.0.9-linux-amd64" 0.0.9
fake_server "$from/neopbx-server-0.0.9-linux-arm64" 0.0.9
fake_tarball "$from/neopbx-asterisk-24.0.0-aaaaaaaaaaaa-linux-amd64.tar.gz" 24.0.0-aaaaaaaaaaaa
# A folder on read-only media: the files are not executable and cannot be
# changed
chmod 0644 "$from/neopbx-server-0.0.9-linux-amd64"
chmod 0555 "$from"
get_build >/dev/null 2>&1
chmod 0755 "$from"
check "--from takes copies of the files of this architecture" \
	"$WORK/neopbx-server-0.0.9-linux-amd64 $WORK/neopbx-asterisk-24.0.0-aaaaaaaaaaaa-linux-amd64.tar.gz" \
	"${NEW_SERVER:-} ${NEW_TARBALL:-}"
check "--from leaves the files in the folder as they are" 644 "$(stat -c %a "$from/neopbx-server-0.0.9-linux-amd64")"
check "the binary says its version" 0.0.9 "${NEW_SERVER_VERSION:-}"
check "the tarball says its recipe" 24.0.0-aaaaaaaaaaaa "${NEW_ASTERISK_REF:-}"

fake_server "$from/neopbx-server-0.0.8-linux-amd64" 0.0.8
out=$( (get_build) 2>&1)
check "two server binaries are refused" yes "$(grep -q 'more than one server binary' <<<"$out" && echo yes || echo no)"
rm -f "$from"/neopbx-server-0.0.8-*

echo garbage >>"$from/neopbx-server-0.0.9-linux-amd64"
out=$( (get_build) 2>&1)
check "a file that does not match its .sha256 is refused" yes "$(grep -q 'does not match its .sha256 file' <<<"$out" && echo yes || echo no)"
fake_server "$from/neopbx-server-0.0.9-linux-amd64" 0.0.9
rm "$from/neopbx-asterisk-24.0.0-aaaaaaaaaaaa-linux-amd64.tar.gz.sha256"
out=$( (get_build) 2>&1)
check "a file without its .sha256 is refused" yes "$(grep -q '.sha256 is missing' <<<"$out" && echo yes || echo no)"
(cd "$from" && sha256sum neopbx-asterisk-24.0.0-aaaaaaaaaaaa-linux-amd64.tar.gz >neopbx-asterisk-24.0.0-aaaaaaaaaaaa-linux-amd64.tar.gz.sha256)

printf '#!/bin/sh\necho "Asterisk 24.0.0"\n' >"$from/neopbx-server-0.0.9-linux-amd64"
(cd "$from" && sha256sum neopbx-server-0.0.9-linux-amd64 >neopbx-server-0.0.9-linux-amd64.sha256)
out=$( (get_build) 2>&1)
check "a binary that is no NeoPBX server is refused" yes "$(grep -q 'is not a NeoPBX server binary' <<<"$out" && echo yes || echo no)"
fake_server "$from/neopbx-server-0.0.9-linux-amd64" 0.0.9

evil=$work/evil
mkdir -p "$evil"
fake_tarball "$evil/t.tar.gz" 24.0.0-aaaaaaaaaaaa etc/cron.d/evil
out=$( (check_tarball "$evil/t.tar.gz") 2>&1)
check "a tarball with files outside opt/neopbx/asterisk is refused" yes "$(grep -q 'outside opt/neopbx/asterisk: etc/' <<<"$out" && echo yes || echo no)"
fake_tarball "$evil/t.tar.gz" 24.0.0-aaaaaaaaaaaa
check "the build's layout passes" yes "$(yes_no check_tarball "$evil/t.tar.gz")"
echo nope >"$evil/n.tar.gz"
check "a file that is no tarball is refused" no "$(yes_no check_tarball "$evil/n.tar.gz")"

FROM="" DOWNLOAD=true
out=$( (PIN_VERSION="" PIN_SERVER_AMD64="" PIN_ASTERISK_AMD64="" && get_build) 2>&1)
check "--download without a pinned build is refused" yes "$(grep -q 'pins no build to download yet' <<<"$out" && echo yes || echo no)"

# registry_get with a registry that answers from files
reg=$work/registry
mkdir -p "$reg"
echo "the blob" >"$reg/blob"
blob_digest="sha256:$(sha256sum "$reg/blob" | cut -d' ' -f1)"
curl() {
	local out="" url=""
	while [ $# -gt 0 ]; do
		case "$1" in
		-o) out=$2 && shift ;;
		-H | --max-time | --retry) shift ;;
		-*) ;;
		*) url=$1 ;;
		esac
		shift
	done
	case "$url" in
	*/token\?scope=repository:neo-stk/neopbx:pull) echo '{"token":"t0k"}' ;;
	*/v2/neo-stk/neopbx/blobs/*) cp "$reg/blob" "$out" ;;
	*) return 22 ;;
	esac
}
registry_get neo-stk/neopbx "$blob_digest" "$work/got" >/dev/null 2>&1
check "a blob that has its digest is taken" "the blob" "$(cat "$work/got" 2>/dev/null)"
out=$( (registry_get neo-stk/neopbx "sha256:$(printf '%064d' 0)" "$work/got2") 2>&1)
check "a blob with another digest is refused" yes "$(grep -q 'does not have the SHA-256 this script names' <<<"$out" && echo yes || echo no)"
out=$( (registry_get neodeskapp/other "$blob_digest" "$work/got3") 2>&1)
check "no token: refused" yes "$(grep -q 'does not give a download token' <<<"$out" && echo yes || echo no)"
unset -f curl

# --download from start to end, in the work folder it makes itself, with
# a registry that answers from files
mkdir -p "$reg/blobs"
fake_server "$reg/server" 0.0.9
fake_tarball "$reg/asterisk.tar.gz" 24.0.0-aaaaaaaaaaaa
echo "a sound pack" >"$reg/pack.tar.gz"
for f in server asterisk.tar.gz pack.tar.gz; do
	cp "$reg/$f" "$reg/blobs/sha256:$(sha256 "$reg/$f")"
done
# lock_file DIGEST SIZE: a lock as soundpack pin writes it, with one pack
lock_file() {
	cat <<LOCK
{
 "about": "The sound packs the server image and the installers fetch.",
 "registry": "ghcr.io/neo-stk/neopbx",
 "packs": [
  {
   "name": "prompts-de-thorsten",
   "version": "0123456789ab",
   "kind": "prompts",
   "language": "de",
   "tag": "sounds-prompts-de-thorsten-0123456789ab",
   "digest": "$1",
   "size_bytes": $2
  }
 ]
}
LOCK
}
lock_file "sha256:$(sha256 "$reg/pack.tar.gz")" "$(wc -c <"$reg/pack.tar.gz")" >"$reg/packs.json"
# shellcheck disable=SC2329 # get_build calls it
curl() {
	local out="" url=""
	while [ $# -gt 0 ]; do
		case "$1" in
		-o) out=$2 && shift ;;
		-H | --max-time | --retry) shift ;;
		-*) ;;
		*) url=$1 ;;
		esac
		shift
	done
	case "$url" in
	*/token\?scope=*) echo '{"token":"t0k"}' ;;
	*/blobs/*) cp "$reg/blobs/${url##*/}" "$out" ;;
	https://raw.githubusercontent.com/neo-stk/neopbx/c0ffee/neopbx-server/prompts/packs.json) cp "$reg/packs.json" "$out" ;;
	*) return 22 ;;
	esac
}
download() {
	# FROM is empty and DOWNLOAD true from above
	WORK="" PIN_VERSION=0.0.9 PIN_ASTERISK_REF=24.0.0-aaaaaaaaaaaa PIN_COMMIT=c0ffee
	PIN_SERVER_AMD64="sha256:$(sha256 "$reg/server")" PIN_ASTERISK_AMD64="sha256:$(sha256 "$reg/asterisk.tar.gz")"
	get_build && echo "server $NEW_SERVER_VERSION, Asterisk $NEW_ASTERISK_REF, sounds $(ls "$NEW_SOUNDS")"
}
out=$( (download) 2>&1)
check "--download gets, checks and reads both files and the sound packs of the commit" \
	"server 0.0.9, Asterisk 24.0.0-aaaaaaaaaaaa, sounds prompts-de-thorsten-0123456789ab.tar.gz" "$(tail -n 1 <<<"$out")"
cp "$reg/pack.tar.gz" "$reg/blobs/sha256:$(printf '%064d' 0)"
lock_file "sha256:$(printf '%064d' 0)" "$(wc -c <"$reg/pack.tar.gz")" >"$reg/packs.json"
out=$( (download) 2>&1)
check "--download refuses a sound pack that does not have its digest" yes \
	"$(grep -q 'does not have the SHA-256 this script names' <<<"$out" && echo yes || echo no)"
lock_file "sha256:$(sha256 "$reg/pack.tar.gz")" 1 >"$reg/packs.json"
out=$( (download) 2>&1)
check "--download refuses a sound pack of another size" yes \
	"$(grep -q 'does not have the size the lock names' <<<"$out" && echo yes || echo no)"
lock_file "sha256:../../etc/passwd" 1 >"$reg/packs.json"
out=$( (download) 2>&1)
check "--download refuses a lock whose values do not read" yes \
	"$(grep -q 'names a pack that does not read' <<<"$out" && echo yes || echo no)"
lock_file x 1 | sed 's#ghcr.io/neo-stk/neopbx#ghcr.io/someone/else#' >"$reg/packs.json"
out=$( (download) 2>&1)
check "--download refuses a lock of another registry" yes "$(grep -q 'names another registry' <<<"$out" && echo yes || echo no)"
printf '{\n "about": "",\n "registry": "ghcr.io/neo-stk/neopbx",\n "packs": []\n}\n' >"$reg/packs.json"
out=$( (download) 2>&1)
check "--download with a lock without packs leaves the sound packs alone" "server 0.0.9, Asterisk 24.0.0-aaaaaaaaaaaa, sounds " "$(tail -n 1 <<<"$out")"
unset -f curl download

# --from takes the sound packs in DIR/sounds
mkdir -p "$from/sounds"
echo "music" >"$from/sounds/music-default-0123456789ab.tar.gz"
FROM=$from DOWNLOAD=false
get_build >/dev/null 2>&1
check "--from takes the sound packs of DIR/sounds" music-default-0123456789ab.tar.gz "$(ls "${NEW_SOUNDS:-/nonexistent}" 2>/dev/null)"
rm -rf "$from/sounds"
FROM="" DOWNLOAD=true

# install_sounds: the new archives replace the old ones
sounds=$ROOT/usr/share/neopbx/sounds
mkdir -p "$sounds" "$work/new-sounds"
echo old >"$sounds/prompts-de-thorsten-000000000000.tar.gz"
echo new >"$work/new-sounds/prompts-de-thorsten-0123456789ab.tar.gz"
NEW_SOUNDS=$work/new-sounds
install_sounds
check "install_sounds puts the new packs in place of the old ones" "prompts-de-thorsten-0123456789ab.tar.gz $SOUNDS_CHANGED" \
	"$(ls "$sounds") $SOUNDS_CHANGED"
install_sounds
check "install_sounds changes nothing the second time" false "$SOUNDS_CHANGED"
NEW_SOUNDS=""
install_sounds
check "install_sounds without new packs keeps the ones there" "prompts-de-thorsten-0123456789ab.tar.gz" "$(ls "$sounds")"

PIN_SERVER_AMD64=$blob_digest PIN_SERVER_ARM64=sha256:arm
check "the pin of this architecture" "$blob_digest" "$(pin_of SERVER)"
# shellcheck disable=SC2329 # pin_of calls it
check "the pin of the other" sha256:arm "$(arch() { echo arm64; } && pin_of SERVER)"
PIN_SERVER_AMD64="" PIN_SERVER_ARM64=""

# --- The units ---

check "the server unit asks for nothing of Asterisk" "" \
	"$(server_unit | grep -E '^(Requires|BindsTo|PartOf|Requisite|Wants|After)=.*asterisk')"
check "the Asterisk unit asks for nothing of the server" "" \
	"$(asterisk_unit | grep -E '^(Requires|BindsTo|PartOf|Requisite|Wants|After)=.*neopbx-server')"
check "the server is in Asterisk's group" yes "$(server_unit | grep -x 'SupplementaryGroups=asterisk' >/dev/null && echo yes || echo no)"
check "the server reads its settings file" yes "$(server_unit | grep -x 'Environment=NEOPBX_ENV_FILE=/etc/neopbx/neopbx.env' >/dev/null && echo yes || echo no)"
check "the server writes only its data, the media folder, Asterisk's configuration and the received faxes" \
	"ReadWritePaths=/var/lib/neopbx /var/lib/neopbx-media /etc/asterisk -/var/spool/asterisk/fax" \
	"$(server_unit | grep '^ReadWritePaths=')"
check "Asterisk starts through the tarball's launcher" \
	"ExecStart=/opt/neopbx/asterisk/sbin/asterisk -f -n -C /etc/asterisk/asterisk.conf" "$(asterisk_unit | grep '^ExecStart=')"
check "Asterisk does not start without its configuration" "AssertPathExists=/etc/asterisk/asterisk.conf" \
	"$(asterisk_unit | grep '^AssertPathExists=')"
for unit in server_unit asterisk_unit; do
	for want in NoNewPrivileges=yes ProtectSystem=strict Restart=always; do
		check "$unit: $want" yes "$($unit | grep -x "$want" >/dev/null && echo yes || echo no)"
	done
done
check "Asterisk holds no capability" "CapabilityBoundingSet=" "$(asterisk_unit | grep '^CapabilityBoundingSet=')"

# The SIP keeper (#2016): the server's binary and user, no capability, its
# socket folder kept across its restarts, and nothing that ties it to the
# server, so a restart of the server leaves it running
check "the keeper runs the server's binary as the server's user" \
	"User=neopbx Group=neopbx Environment=NEOPBX_ENV_FILE=/etc/neopbx/neopbx.env ExecStart=/opt/neopbx/bin/neopbx-server sip-keeper --socket /run/neopbx-sip-keeper/sock" \
	"$(keeper_unit | grep -E '^(User|Group|ExecStart|Environment)=' | xargs)"
# The second slot (#2319): the same unit on the other socket, in the same folder
check "the second keeper slot listens on its own socket in the same folder" \
	"ExecStart=/opt/neopbx/bin/neopbx-server sip-keeper --socket /run/neopbx-sip-keeper/sock-b RuntimeDirectory=neopbx-sip-keeper RuntimeDirectoryPreserve=yes" \
	"$(keeper_unit b | grep -E '^(ExecStart|RuntimeDirectory|RuntimeDirectoryPreserve)=' | xargs)"
check "the second slot differs from the first only in its socket and name" \
	"2" "$(diff <(keeper_unit) <(keeper_unit b) | grep -c '^>')"
check "the keeper's socket folder is its own and outlives its restarts" \
	"RuntimeDirectory=neopbx-sip-keeper RuntimeDirectoryMode=0700 RuntimeDirectoryPreserve=yes" \
	"$(keeper_unit | grep -E '^RuntimeDirectory' | xargs)"
check "the keeper asks for nothing of the server" "" "$(keeper_unit | grep -E '^(Requires|BindsTo|PartOf|Requisite|Wants|After)=.*neopbx-server')"
check "the keeper holds no capability and restarts when it fails" "Restart=on-failure CapabilityBoundingSet=" \
	"$(keeper_unit | grep -E '^(Restart|CapabilityBoundingSet)=' | xargs)"
check "the keeper has the server's hardening" yes "$(keeper_unit | grep -x 'ProtectSystem=strict' >/dev/null && keeper_unit | grep -x 'NoNewPrivileges=yes' >/dev/null && echo yes || echo no)"
check "the keeper starts with the machine" "WantedBy=multi-user.target" "$(keeper_unit | grep '^WantedBy=')"

# An update starts the new keeper in the free slot and drains the one
# before once the new one answers (#2319)
keeper_run() {
	# shellcheck disable=SC2329 # the stubs run inside renew_keeper
	(
		started=""
		systemctl() {
			echo "$*" >>"$work/keeper.log"
			[ "$1" != restart ] || started=$2
		}
		active() { { [ "$1" = "$KEEPER_UNIT" ] && [ "$run_a" = yes ]; } || { [ "$1" = "$KEEPER_UNIT_B" ] && [ "$run_b" = yes ]; }; }
		keeper_calls() {
			local unit=$KEEPER_UNIT held=$held_a
			[ "$1" != "$KEEPER_SOCK_B" ] || { unit=$KEEPER_UNIT_B held=$held_b; }
			if [ "$unit" = "$started" ]; then
				[ "$answers" = no ] || echo 0
				return 0
			fi
			echo "$held"
		}
		keeper_drain() {
			# A keeper from before the second slot has no drain
			[ "${drains:-yes}" = yes ] || return 1
			if [ "$1" = "$KEEPER_SOCK_B" ]; then echo "$held_b"; else echo "$held_a"; fi
		}
		sleep() { :; }
		KEEPER_WAIT=0 KEEPER_ANSWER=0 SERVER_CHANGED=$changed
		renew_keeper
	) 2>&1
	cat "$work/keeper.log" 2>/dev/null | paste -sd'|'
	rm -f "$work/keeper.log"
}
run_a=yes held_a=2 run_b=no held_b="" answers=yes changed=true
out=$(keeper_run)
check "calls held: the new keeper starts in the second slot and the one before is drained" \
	"enable neopbx-sip-keeper-b.service|restart neopbx-sip-keeper-b.service|disable neopbx-sip-keeper.service" "$(tail -n 1 <<<"$out")"
check "and the update says the one before ends with its calls" yes \
	"$(grep -q 'the one before (neopbx-sip-keeper.service) ends once its 2 connection(s)' <<<"$out" && echo yes || echo no)"
run_a=no held_a="" run_b=yes held_b=3 answers=yes changed=true
check "the next update swaps back" \
	"enable neopbx-sip-keeper.service|restart neopbx-sip-keeper.service|disable neopbx-sip-keeper-b.service" "$(keeper_run | tail -n 1)"
run_a=yes held_a=0 run_b=yes held_b=4 answers=yes changed=true
check "both run: the one that holds nothing takes the new binary" \
	"enable neopbx-sip-keeper.service|restart neopbx-sip-keeper.service|disable neopbx-sip-keeper-b.service" "$(keeper_run | tail -n 1)"
run_a=yes held_a=2 run_b=no held_b="" answers=no changed=true
out=$(keeper_run)
check "a new keeper that does not answer: the one before is not drained" \
	"enable neopbx-sip-keeper-b.service|restart neopbx-sip-keeper-b.service" "$(tail -n 1 <<<"$out")"
check "and the update says the one before keeps taking connections" yes \
	"$(grep -q 'does not answer, so the one before keeps taking' <<<"$out" && echo yes || echo no)"
run_a=yes held_a=1 run_b=yes held_b=2 answers=yes changed=true
out=$(keeper_run)
check "both hold calls: neither is restarted" "" "$(tail -n 1 <<<"$out" | grep restart)"
check "and the update says so" yes "$(grep -q 'Both SIP keepers hold connections of signed-in apps and web callers (1 and 2)' <<<"$out" && echo yes || echo no)"
run_a=yes held_a=0 run_b=no held_b="" answers=yes changed=true
check "a keeper that holds nothing is replaced in place, the second slot stays free" \
	"enable neopbx-sip-keeper.service|restart neopbx-sip-keeper.service" "$(keeper_run | tail -n 1)"
run_a=yes held_a=2 run_b=no held_b="" answers=yes changed=true drains=no
out=$(keeper_run)
check "a keeper from before the second slot takes no drain: it is not disabled" \
	"enable neopbx-sip-keeper-b.service|restart neopbx-sip-keeper-b.service" "$(tail -n 1 <<<"$out")"
check "and the update says it keeps taking connections until it holds none" yes \
	"$(grep -q 'did not take the drain (a release before the second slot)' <<<"$out" && echo yes || echo no)"
drains=yes
run_a=yes held_a=0 run_b=no held_b="" answers=yes changed=false
check "the same binary: the keepers are left alone" "" "$(keeper_run | grep -E 'restart|start')"
run_a=no held_a="" run_b=no held_b="" answers=yes changed=false
check "no keeper runs: the first starts" "enable --now neopbx-sip-keeper.service" "$(keeper_run | tail -n 1)"

# A rollback to a server from before the second slot (review 107)
printf '#!/bin/sh\nexit 2\n' >"$work/old-server" && chmod +x "$work/old-server"
printf '#!/bin/sh\nexit 1\n' >"$work/new-server" && chmod +x "$work/new-server"
check "a server binary from before the second slot is told apart" "no yes" \
	"$(keeper_slots_known "$work/old-server" && echo yes || echo no) $(keeper_slots_known "$work/new-server" && echo yes || echo no)"
# shellcheck disable=SC2329 # the stubs run inside the functions
rollback_keepers() {
	(
		active() { [ "$1" = "$KEEPER_UNIT" ] || [ "$run_b" = yes ]; }
		keeper_calls() { if [ "$1" = "$KEEPER_SOCK_B" ]; then echo "$held_b"; else echo "$held_a"; fi; }
		FORCE=$force
		rollback_keeper_check 0.0.600
	) 2>&1
}
run_b=yes held_a=1 held_b=2 force=false
out=$(rollback_keepers)
check "a rollback across the second slot stops while the keepers hold connections" yes \
	"$(grep -q 'knows only the SIP keeper.s first slot.*cuts the 3 connection(s)' <<<"$out" && echo yes || echo no)"
run_b=yes held_a=1 held_b=2 force=true
check "with --force it says what it cuts and goes on" yes \
	"$(grep -q 'Cutting 3 connection(s)' <<<"$(rollback_keepers)" && echo yes || echo no)"
run_b=no held_a=0 held_b="" force=false
check "with no connection held it goes on without a word" "" "$(rollback_keepers)"
# shellcheck disable=SC2329
first_slot_run() {
	(
		systemctl() { echo "$*" >>"$work/keeper.log"; }
		keeper_first_slot
	) >/dev/null 2>&1
	paste -sd'|' "$work/keeper.log"
	rm -f "$work/keeper.log"
}
check "after it the first slot runs the binary rolled back to, the second stops" \
	"disable --now neopbx-sip-keeper-b.service|enable neopbx-sip-keeper.service|restart neopbx-sip-keeper.service" "$(first_slot_run)"
check "the server on 3376 holds no capability" "CapabilityBoundingSet=" "$(server_unit | grep -E '^(Ambient|CapabilityBounding)' | xargs)"
echo 'NEOPBX_PORT=80' >>"$env_file"
check "the server on 80 holds only the capability to bind it" \
	"AmbientCapabilities=CAP_NET_BIND_SERVICE CapabilityBoundingSet=CAP_NET_BIND_SERVICE" \
	"$(server_unit | grep -E '^(Ambient|CapabilityBounding)' | xargs)"
echo 'NEOPBX_PORT=3376' >>"$env_file"
echo 'NEOPBX_HTTPS=on' >>"$env_file"
check "the server with HTTPS on 443 holds only the capability to bind it" \
	"AmbientCapabilities=CAP_NET_BIND_SERVICE CapabilityBoundingSet=CAP_NET_BIND_SERVICE" \
	"$(server_unit | grep -E '^(Ambient|CapabilityBounding)' | xargs)"
check "the ports of the server with HTTPS on" "3376 3377 443 80" "$(server_ports | xargs)"
printf '%s\n' 'NEOPBX_HTTPS_PORT=8443' 'NEOPBX_HTTP_PORT=0' >>"$env_file"
check "the server with HTTPS on high ports holds no capability" "CapabilityBoundingSet=" \
	"$(server_unit | grep -E '^(Ambient|CapabilityBounding)' | xargs)"
# The firewall set of blocked SIP addresses (#1187): a helper of its own
# holds the right, only on request; the server never does, and an update
# keeps the choice of the installed helper unit (decision P154b)
check "without --sip-firewall there is no helper" no \
	"$(sip_firewall_wanted && echo yes || echo no)"
SIP_FIREWALL=true
check "with --sip-firewall the server still holds no right to the firewall" no \
	"$(grep -q CAP_NET_ADMIN <<<"$(server_unit)" && echo yes || echo no)"
check "the server wants the helper and starts after it" \
	"After=network-online.target neopbx-sip-firewall.service Wants=network-online.target neopbx-sip-firewall.service" \
	"$(server_unit | grep -E '^(After|Wants)=' | xargs)"
check "the helper holds only the right to change the firewall" \
	"AmbientCapabilities=CAP_NET_ADMIN CapabilityBoundingSet=CAP_NET_ADMIN" \
	"$(firewall_unit | grep -E '^(Ambient|CapabilityBounding)' | xargs)"
check "the helper runs the server binary's subcommand for this instance and the server's user" yes \
	"$(grep -qE "^ExecStart=$OPT/bin/neopbx-server sip-firewall --socket /run/neopbx-sip-firewall/sock --instance neopbx --peer-uid [0-9]+ --asterisk-uid [0-9]+$" <<<"$(firewall_unit)" && echo yes || echo no)"
check "the helper is hardened like the server" \
	"DynamicUser=yes Group=neopbx NoNewPrivileges=yes ProtectSystem=strict RestrictAddressFamilies=AF_UNIX AF_NETLINK" \
	"$(firewall_unit | grep -E '^(DynamicUser|Group|NoNewPrivileges|ProtectSystem|RestrictAddressFamilies)=' | xargs)"
mkdir -p "$ROOT$UNIT_DIR"
firewall_unit >"$ROOT$UNIT_DIR/$FIREWALL_UNIT"
SIP_FIREWALL=
check "an update keeps the helper of the installed unit" yes \
	"$(sip_firewall_wanted && echo yes || echo no)"
SIP_FIREWALL=false
check "--no-sip-firewall takes the helper away" no \
	"$(sip_firewall_wanted && echo yes || echo no)"
check "without the helper the server neither wants it" \
	"After=network-online.target neopbx-sip-firewall.service Wants=network-online.target" \
	"$(server_unit | grep -E '^(After|Wants)=' | xargs)"
rm -f "$ROOT$UNIT_DIR/$FIREWALL_UNIT"
SIP_FIREWALL=
echo 'NEOPBX_HTTPS=off' >>"$env_file"
check "the command line runs local commands as the server's user" yes \
	"$(cli_wrapper | grep 'setpriv --reuid=neopbx --regid=neopbx --init-groups -- /opt/neopbx/bin/neopbx' >/dev/null && echo yes || echo no)"
check "the rotation reopens Asterisk's log files" yes "$(logrotate_conf | grep "rx 'logger reload'" >/dev/null && echo yes || echo no)"
check "the rotation caps each log file" yes "$(logrotate_conf | grep -x $'\tmaxsize 50M' >/dev/null && echo yes || echo no)"
check "Asterisk's output goes to the journal with a rate limit" \
	"StandardOutput=journal StandardError=journal LogRateLimitIntervalSec=60s LogRateLimitBurst=1000" \
	"$(asterisk_unit | grep -E '^(Standard(Output|Error)|LogRateLimit)' | xargs)"
check "the rotation runs every 15 minutes" "OnCalendar=*:0/15" "$(logrotate_timer_unit | grep '^OnCalendar=')"
check "the timer runs the rotation service" "Unit=neopbx-asterisk-logrotate.service" "$(logrotate_timer_unit | grep '^Unit=')"
check "the rotation service rotates Asterisk's files with its own state" \
	"ExecStart=/usr/sbin/logrotate --state /var/lib/logrotate/neopbx-asterisk.status /etc/logrotate.d/neopbx-asterisk" \
	"$(logrotate_service_unit | grep '^ExecStart=')"
check "the rotation is skipped without log files" "ConditionPathExistsGlob=/var/log/asterisk/*.log" \
	"$(logrotate_service_unit | grep '^ConditionPathExistsGlob=')"

# The command line wrapper: local commands get the settings file
mkdir -p "$work/cli/bin"
# shellcheck disable=SC2016 # expanded by the fake binary
printf '#!/bin/sh\necho "env=$NEOPBX_ENV_FILE args=$*"\n' >"$work/cli/bin/neopbx"
chmod 0755 "$work/cli/bin/neopbx"
cli_wrapper | sed "s|/opt/neopbx|$work/cli|g" >"$work/cli/neopbx"
if [ "$(id -u)" != 0 ]; then
	check "neopbx local gets the settings file" "env=/etc/neopbx/neopbx.env args=local migrate" \
		"$(env -u NEOPBX_ENV_FILE sh "$work/cli/neopbx" local migrate)"
	check "other commands go to the binary as they are" "env= args=server health" \
		"$(env -u NEOPBX_ENV_FILE sh "$work/cli/neopbx" server health)"
fi

# --- What an update does with Asterisk ---

check "same tarball, running: keep it" keep "$(asterisk_plan same same true 0 false)"
check "same tarball, not running: start it" start "$(asterisk_plan same same false 0 false)"
check "new tarball, no call up: replace it" replace "$(asterisk_plan new old true 0 false)"
check "new tarball, calls up: wait" wait "$(asterisk_plan new old true 2 false)"
check "new tarball, calls up, --force: replace it" replace "$(asterisk_plan new old true 2 true)"
check "new tarball, not running: replace it" replace "$(asterisk_plan new old false 0 false)"

# With calls up the update keeps the old build and tells the VM image's
# update service so (#841)
notes=$work/notes
echo "new build" >"$work/new.tar.gz"
mkdir -p "$ROOT/opt/neopbx"
# shellcheck disable=SC2329 # the stubs run inside update_asterisk
out=$( (
	active() { return 0; }
	active_calls() { echo 2; }
	NEW_TARBALL=$work/new.tar.gz APPLIANCE_UPDATE_NOTES=$notes
	update_asterisk
) 2>&1)
check "Asterisk with calls up keeps its build" "0 yes" "$? $(grep -q 'the old one keeps running' <<<"$out" && echo yes || echo no)"
check "and the notes say so" asterisk_waits "$(cat "$notes" 2>/dev/null)"
out=$( (
	active() { return 0; }
	active_calls() { echo 2; }
	NEW_TARBALL=$work/new.tar.gz
	unset APPLIANCE_UPDATE_NOTES
	update_asterisk
) 2>&1)
check "without the notes file the update says it alone" "0 yes" "$? $(grep -q 'the old one keeps running' <<<"$out" && echo yes || echo no)"
rm -f "$notes" "$work/new.tar.gz"

# An update that is run once more, with the server and the Asterisk that are
# there already, leaves the way back as it is. One with another server alone
# takes Asterisk out of it.
echo "the build" >"$work/same.tar.gz"
# shellcheck disable=SC2329 # the stubs run inside update_asterisk
marker_after() { # RUNNING CALLS TARBALL SERVER_CHANGED [VERSION]
	(
		up=$1 count=$2
		active() { [ "$up" = yes ]; }
		active_calls() { echo "$count"; }
		systemctl() { up=yes; }
		wait_asterisk() { :; }
		# shellcheck disable=SC2034 # neopbx.sh's
		SERVER_CHANGED=$4 NEW_TARBALL=$work/$3 NEW_SERVER_VERSION=${5:-0.0.9}
		state_set asterisk_changed_by 0.0.9 asterisk_sha256 "$(sha256 "$work/same.tar.gz")"
		update_asterisk
	) >/dev/null 2>&1
	echo "[$(state_get asterisk_changed_by)]"
}
echo "another build" >"$work/other.tar.gz"
check "the same update again keeps Asterisk's way back: running, stopped, with calls up" "[0.0.9] [0.0.9] [0.0.9]" \
	"$(marker_after yes 0 same.tar.gz false) $(marker_after no 0 same.tar.gz false) $(marker_after yes 2 other.tar.gz false)"
check "another server with the same Asterisk has none" "[] [] []" \
	"$(marker_after yes 0 same.tar.gz true) $(marker_after no 0 same.tar.gz true) $(marker_after yes 2 other.tar.gz true)"
check "nor has one that was cut before Asterisk's turn, from the update before" "[]" "$(marker_after yes 0 same.tar.gz false 0.0.10)"
rm -f "$work/same.tar.gz" "$work/other.tar.gz" "$ROOT/opt/neopbx/state"

# --- The calls Asterisk has up ---

calls() { (ast() { printf '%b' "$answer"; return "$code"; } && active_calls) 2>&1 || echo failed; }
answer='0 active calls\n0 calls processed\n' code=0
check "no call up" 0 "$(calls)"
answer='3 active calls\n7 calls processed\n' code=0
check "three calls up" 3 "$(calls)"
answer='' code=1
check "Asterisk does not answer: unknown, not none" failed "$(calls)"
answer='Unable to connect to remote asterisk\n' code=0
check "an answer without a count: unknown, not none" failed "$(calls)"

# --- The binary swap, the tree swap and the database copy ---

fake_server "$work/s1" 0.0.8
fake_server "$work/s2" 0.0.9
stage_server "$work/s1" && install_server >/dev/null
check "the first binary goes in" "$(sha256 "$work/s1")" "$(sha256 "$ROOT/opt/neopbx/bin/neopbx-server")"
check "the first install keeps no .prev" no "$([ -e "$ROOT/opt/neopbx/bin/neopbx-server.prev" ] && echo yes || echo no)"
check "neopbx is the server binary" neopbx-server "$(readlink "$ROOT/opt/neopbx/bin/neopbx")"
stage_server "$work/s2" && install_server >/dev/null
check "the new binary goes in" "$(sha256 "$work/s2")" "$(sha256 "$ROOT/opt/neopbx/bin/neopbx-server")"
check "the one before stays as .prev" "$(sha256 "$work/s1")" "$(sha256 "$ROOT/opt/neopbx/bin/neopbx-server.prev")"
check "the state names the new version" 0.0.9 "$(state_get server_version)"
check "the state names the new binary" "$(sha256 "$work/s2")" "$(state_get server_sha256)"
# The power went before the update noted it (#3544)
state_set server_version 0.0.8
check "status names the version in place, not the one in the notes" "0.0.9 1" \
	"$(server_there) $(declare -f cmd_status | grep -c 'server_there')"
state_set server_version 0.0.9
# shellcheck disable=SC2329 # server_there runs the stub
check "a binary that does not say it: the noted one" 0.0.9 "$(binary_version() { echo broken; return 1; }; server_there)"
check "the binary is not writable by others" 755 "$(stat -c %a "$ROOT/opt/neopbx/bin/neopbx-server")"

fake_tarball "$work/t1.tar.gz" 24.0.0-111111111111
fake_tarball "$work/t2.tar.gz" 24.0.0-222222222222
unpack_asterisk "$work/t1.tar.gz" >/dev/null && swap_asterisk "$work/t1.tar.gz"
unpack_asterisk "$work/t2.tar.gz" >/dev/null && swap_asterisk "$work/t2.tar.gz"
check "the new tree is in place" recipe_ref=24.0.0-222222222222 "$(cat "$ROOT/opt/neopbx/asterisk/share/neopbx/buildinfo.txt")"
check "the tree before is kept" recipe_ref=24.0.0-111111111111 "$(cat "$ROOT/opt/neopbx/asterisk.prev/share/neopbx/buildinfo.txt")"
check "no unpacking leftovers" no "$([ -e "$ROOT/opt/neopbx/asterisk.new" ] || [ -e "$ROOT/opt/neopbx/.unpack" ] && echo yes || echo no)"
check "the state names the new tarball" "24.0.0-222222222222 $(sha256 "$work/t2.tar.gz")" \
	"$(state_get asterisk_ref) $(state_get asterisk_sha256)"
mkdir -p "$work/x/opt/neopbx/asterisk/sbin"
printf '#!/bin/sh\necho "cannot run" >&2\nexit 1\n' >"$work/x/opt/neopbx/asterisk/sbin/asterisk"
chmod 0755 "$work/x/opt/neopbx/asterisk/sbin/asterisk"
tar -C "$work/x" -czf "$work/t3.tar.gz" opt
out=$( (unpack_asterisk "$work/t3.tar.gz") 2>&1)
check "a tree whose Asterisk does not start is refused" yes "$(grep -q 'does not start on this system' <<<"$out" && echo yes || echo no)"
check "and leaves no half tree" no "$([ -e "$ROOT/opt/neopbx/asterisk.new" ] && echo yes || echo no)"

# shellcheck disable=SC2329 # unpack_asterisk runs the stub
out=$( (tar() { mkdir -p "$ROOT/opt/neopbx/.unpack/opt"; return 2; }; unpack_asterisk "$work/t2.tar.gz") 2>&1)
check "a build that does not fit leaves the tree there and nothing half unpacked" "1 yes recipe_ref=24.0.0-222222222222 no" \
	"$? $(grep -q 'could not be unpacked into /opt/neopbx.*stays' <<<"$out" && echo yes || echo no) $(cat "$ROOT/opt/neopbx/asterisk/share/neopbx/buildinfo.txt") $([ -e "$ROOT/opt/neopbx/.unpack" ] && echo yes || echo no)"

# Going back puts back the Asterisk tree of the update it leaves, and
# going forward again swaps the trees once more (#823)
buildinfo() { cat "$ROOT/opt/neopbx/asterisk/share/neopbx/buildinfo.txt" "$ROOT/opt/neopbx/asterisk.prev/share/neopbx/buildinfo.txt" | paste -sd' '; }
was=$(state_get asterisk_ref)
state_set asterisk_ref 24.0.0-111111111111
check "status names the Asterisk build in place" 24.0.0-222222222222 "$(asterisk_there)"
state_set asterisk_ref "$was"
state_set asterisk_changed_by 0.0.9
# shellcheck disable=SC2329 # the stubs run inside the functions
( systemctl() { :; }; wait_asterisk() { return 0; }; rollback_asterisk 0.0.9 0.0.8 ) >/dev/null
check "going back puts the tree from before in place" "recipe_ref=24.0.0-111111111111 recipe_ref=24.0.0-222222222222" "$(buildinfo)"
check "the state names it" "24.0.0-111111111111 $(sha256 "$work/t1.tar.gz") $(sha256 "$work/t2.tar.gz") 0.0.8" \
	"$(state_get asterisk_ref) $(state_get asterisk_sha256) $(state_get asterisk_prev_sha256) $(state_get asterisk_changed_by)"
( systemctl() { :; }; wait_asterisk() { return 0; }; rollback_asterisk 0.0.8 0.0.9 ) >/dev/null
check "going forward again swaps them back" "recipe_ref=24.0.0-222222222222 recipe_ref=24.0.0-111111111111" "$(buildinfo)"
state_set asterisk_changed_by ""
( systemctl() { :; }; wait_asterisk() { return 0; }; rollback_asterisk 0.0.9 0.0.8 ) >/dev/null
check "an update that kept Asterisk leaves its tree alone" "recipe_ref=24.0.0-222222222222 recipe_ref=24.0.0-111111111111" "$(buildinfo)"
state_set asterisk_changed_by 0.0.9
out=$( (active() { return 0; }; active_calls() { echo 2; }; rollback_calls_check 0.0.9) 2>&1)
check "with calls up the rollback stops before it changes anything" "1 yes" "$? $(grep -q 'Calls are up' <<<"$out" && echo yes || echo no)"
check "--force goes back anyway" yes "$(yes_no bash -c "$(declare -f rollback_calls_check asterisk_goes_back state_get at active active_calls die); FORCE=true; ROOT=$ROOT; rollback_calls_check 0.0.9")"
check "no call up: it goes back" yes "$(yes_no eval '(active() { return 0; }; active_calls() { echo 0; }; rollback_calls_check 0.0.9)')"
state_set asterisk_changed_by ""

# A full disk while the state is written: every line it had stays. A program
# that may write nothing (ulimit -f 0) stands for it
noted=$(cat "$ROOT/opt/neopbx/state")
out=$( (trap '' XFSZ; ulimit -f 0; state_set asterisk_changed_by 0.0.9 asterisk_ref x) 2>&1)
check "a state file that cannot be written stays whole, and the run goes on" "0 $noted" "$? $(cat "$ROOT/opt/neopbx/state")"
check "it is said, and no half file is left" "yes no" \
	"$(grep -q 'Could not note asterisk_changed_by=0.0.9 asterisk_ref=x' <<<"$out" && echo yes || echo no) $([ -e "$ROOT/opt/neopbx/state.tmp" ] && echo yes || echo no)"
state_set asterisk_changed_by 0.0.7 new_key 1
check "several values go in at once" "0.0.7 1 1" "$(state_get asterisk_changed_by) $(state_get new_key) $(grep -c '^asterisk_changed_by=' "$ROOT/opt/neopbx/state")"
state_set asterisk_changed_by "" new_key ""

# A cut after each rename of an update, of one that fails and of a rollback:
# the unit finds an Asterisk to start, and the manager's next run leaves trees
# and state that belong together. Trees of 1.4.0 and older do not say which
# tarball they are of.
A=$ROOT/opt/neopbx/asterisk
pre=$(asterisk_unit | sed -n "s/^ExecStartPre=-+\/bin\/sh -c '\(.*\)'$/\1/p" | sed "s#/opt/neopbx#$ROOT/opt/neopbx#g")
sha1=$(sha256 "$work/t1.tar.gz") sha2=$(sha256 "$work/t2.tar.gz")
one="24.0.0-111111111111 $sha1" two="24.0.0-222222222222 $sha2"
trees() { # AGE: 0.0.8 with the first build runs, as after an install
	rm -rf "$A" "$A".*
	unpack_asterisk "$work/t1.tar.gz" >/dev/null && swap_asterisk "$work/t1.tar.gz"
	[ "$1" = new ] || rm "$A/share/neopbx/tarball.sha256"
}
# shellcheck disable=SC2329 # the stubs run inside the functions
cut_after() { # RENAMES COMMAND...: whether it was cut
	(
		left=$1
		shift
		mv() {
			command mv "$@"
			case "$*" in *asterisk.*) left=$((left - 1)) ;; esac
			[ "$left" -gt 0 ] || exit 9
		}
		systemctl() { :; }
		active() { return 1; }
		journal() { :; }
		"$@"
	) >/dev/null 2>&1
	[ $? = 9 ] && echo cut || echo through
}
matches() { # the build in place, what the state says, and whether both agree
	local say=wrong with
	with="$(tree_ref "$A") $(state_get asterisk_sha256)"
	[ "$with" != "$one" ] || say=one
	[ "$with" != "$two" ] || say=two
	[ "$(state_get asterisk_ref)" = "$(tree_ref "$A")" ] || say=wrong
	if [ "$say" = two ] && [ "$(tree_ref "$A.prev") $(state_get asterisk_prev_sha256)" != "$one" ]; then say="two, before it wrong"; fi
	echo "$say, back from [$(state_get asterisk_changed_by)] $(cd "$A/.." && echo asterisk.*)"
}
for age in new old; do
	for renames in 1 2; do
		trees "$age"
		unpack_asterisk "$work/t2.tar.gz" >/dev/null
		cut=$(NEW_SERVER_VERSION=0.0.9 cut_after "$renames" swap_asterisk "$work/t2.tar.gz")
		sh -c "$pre" 2>/dev/null
		started=$(yes_no "$A/sbin/asterisk" -V)
		(binary_version() { echo 0.0.9; }; put_right_asterisk) >/dev/null
		case $renames in 1) want="one, back from [] asterisk.new" ;; 2) want="two, back from [0.0.9] asterisk.prev" ;; esac
		check "an update cut after rename $renames, trees of an $age release: one starts, and all agree" "cut yes $want" "$cut $started $(matches)"
	done
	for renames in 1 2 3; do
		trees "$age"
		unpack_asterisk "$work/t2.tar.gz" >/dev/null
		NEW_SERVER_VERSION=0.0.9 swap_asterisk "$work/t2.tar.gz"
		# shellcheck disable=SC2329 # cut_after runs it
		cut=$(wait_asterisk() { :; }; cut_after "$renames" rollback_asterisk 0.0.9 0.0.8)
		sh -c "$pre" 2>/dev/null
		started=$(yes_no "$A/sbin/asterisk" -V)
		(binary_version() { echo 0.0.8; }; put_right_asterisk) >/dev/null
		case $renames in
		1) want="two, back from [0.0.9] asterisk.prev" ;;
		*) want="one, back from [0.0.8] asterisk.prev" ;;
		esac
		check "a rollback cut after rename $renames, trees of an $age release: one starts, and all agree" "cut yes $want" "$cut $started $(matches)"
	done
	# The first of them unpacks the build, two swap it in
	for renames in 4 5; do
		trees "$age"
		# shellcheck disable=SC2329 # cut_after runs it
		cut=$(wait_asterisk() { return 1; }; NEW_SERVER_VERSION=0.0.9 NEW_ASTERISK_REF=two NEW_TARBALL=$work/t2.tar.gz cut_after "$renames" update_asterisk)
		sh -c "$pre" 2>/dev/null
		started=$(yes_no "$A/sbin/asterisk" -V)
		(binary_version() { echo 0.0.9; }; put_right_asterisk) >/dev/null
		check "an update that fails and is cut after rename $renames, trees of an $age release: the one before is back" "cut yes one, back from [] asterisk.*" \
			"$cut $started $(matches)"
	done
done
trees new
before=$(cat "$ROOT/opt/neopbx/state")
put_right_asterisk
check "without a cut nothing changes" "$before" "$(cat "$ROOT/opt/neopbx/state")"

sed -i '/NEOPBX_DATABASE_URL/d' "$env_file"
mkdir -p "$ROOT/var/lib/neopbx"
echo "the database" >"$ROOT/var/lib/neopbx/neopbx.db"
echo "its log" >"$ROOT/var/lib/neopbx/neopbx.db-wal"
as_server() { "$@"; }
snapshot_db >/dev/null
echo "changed by a migration" >"$ROOT/var/lib/neopbx/neopbx.db"
rm "$ROOT/var/lib/neopbx/neopbx.db-wal"
echo "a new one" >"$ROOT/var/lib/neopbx/neopbx.db-shm"
restore_prepare
restore_db
check "the database it replaces stays until all of it is through" "changed by a migration" "$(cat "$ROOT"/var/lib/neopbx/neopbx.db.before-rollback-*)"
check "and the only copy is not the one in place" "the database" "$(cat "$ROOT/var/lib/neopbx/before-update/neopbx.db")"
restore_done
check "the database copy comes back" "the database|its log|none" \
	"$(cat "$ROOT/var/lib/neopbx/neopbx.db")|$(cat "$ROOT/var/lib/neopbx/neopbx.db-wal")|$([ -e "$ROOT/var/lib/neopbx/neopbx.db-shm" ] && echo shm || echo none)"
check "nothing is left beside the database, and the copy is used up" "neopbx.db neopbx.db-wal" \
	"$(cd "$ROOT/var/lib/neopbx" && echo neopbx.db*)$([ -e "$ROOT/var/lib/neopbx/before-update" ] && echo " copy")"
# A copy from before goes only once the new one is whole (#3109)
mkdir -p "$ROOT/var/lib/neopbx/before-update"
echo "an earlier copy" >"$ROOT/var/lib/neopbx/before-update/neopbx.db"
# shellcheck disable=SC2329 # the stubs run inside snapshot_db
for bad in 'free_bytes() { echo 1000; }; opens() { echo yes; }' 'cp() { return 1; }; opens() { echo yes; }' 'opens() { echo unknown; }' 'opens() { echo no; }'; do
	(eval "$bad"; snapshot_db) >/dev/null 2>&1
	check "with [$bad] the earlier copy stays" "an earlier copy before-update" \
		"$(cat "$ROOT/var/lib/neopbx/before-update/neopbx.db") $(cd "$ROOT/var/lib/neopbx" && echo before-update*)"
done
rm -rf "$ROOT/var/lib/neopbx/before-update"
# A new server that makes the copy itself (#3051)
# shellcheck disable=SC2016 # the script's own arguments
room_server() { # FILE NEED FREE
	printf '#!/bin/sh\n[ "$1 $2" = "update room" ] || { echo "neopbx-server 0.0.8"; exit 0; }\necho copy=server\necho need=%s\necho free=%s\n' "$2" "$3" >"$1"
	chmod 0755 "$1"
}
room_server "$work/r1" 100 200
room_server "$work/r2" 200 100
check "a server that copies the database itself says so" true "$( (check_room "$work/r1"; echo "$SERVER_COPIES") 2>&1)"
check "one from before does not" false "$( (check_room "$work/s1"; echo "$SERVER_COPIES") 2>&1)"
units=$work/units.log
# shellcheck disable=SC2329
out=$( (
	systemctl() { [ "$1" = show ] || echo "$*" >>"$units"; }
	NEW_SERVER=$work/r2 NEW_SERVER_VERSION=0.0.8
	update_server
) 2>&1)
check "without room for its copy the update ends before the server stops" "1 yes no" \
	"$? $(grep -q 'no room for a copy.*200' <<<"$out" && echo yes || echo no) $([ -e "$units" ] && echo yes || echo no)"
# Going back in one piece: the database and the binary, or neither
D=$ROOT/var/lib/neopbx B=$ROOT/opt/neopbx/bin/neopbx-server
updated() { # FROM TO SETTLED: a server TO, FROM beside it, the database kept
	fake_server "$B" "$2"
	fake_server "$B.prev" "$1"
	rm -rf "$D/before-update" "$D"/neopbx.db*
	mkdir -p "$D/before-update"
	echo new >"$D/neopbx.db"
	echo old >"$D/before-update/neopbx.db"
	printf '{\n  "from": "%s",\n  "to": "%s",\n  "at": "2026-12-24T12:00:00Z",\n  "file": "neopbx.db",\n  "inode": 1%s\n}\n' "$1" "$2" "$3" \
		>"$D/before-update/.version.json"
	state_set server_version "$2"
	: >"$units"
}
SETTLED=$',\n  "settled": "2026-12-24T12:00:20Z"'
now_is() { # binary, the one beside it, database, the copy, what else is there
	echo "$(binary_version "$B") $(binary_version "$B.prev") $(cat "$D/neopbx.db") $(cat "$D/before-update/neopbx.db" 2>/dev/null || echo none)$(cd "$D" && ls neopbx.db.* 2>/dev/null)"
}
# shellcheck disable=SC2329 # the stubs run inside cmd_rollback and rollback_server
go_back() { # STUBS: rollback --with-database with these functions replaced
	(
		need_root() { :; }
		need_systemd() { :; }
		need_installed() { :; }
		restarts() { echo 0; }
		wait_server() { return 0; }
		wait_link() { :; }
		renew_keeper() { :; }
		rollback_asterisk() { :; }
		systemctl() { case "$1" in show | is-active) ;; *) echo "$1" >>"$units" ;; esac; }
		eval "$1"
		WITH_DATABASE=true ASSUME_YES=true
		"${2:-cmd_rollback}" </dev/null
	) 2>&1
}
updated 0.0.8 0.0.9 "$SETTLED"
: >"$units"
# shellcheck disable=SC2016 # go_back expands them
with_asterisk='asterisk_goes_back() { return 0; }
	rollback_calls_check() { :; }
	active() { true; }
	sleep() { :; }
	systemctl() { case "$1" in show | is-active) ;; *) echo "$1" >>"$units" ;; esac; }
	rollback_asterisk() { echo asterisk >>"$units"; }
	renew_keeper() { echo "keeper: $KEEPER_BINARY" >>"$units"; }'
out=$(go_back "$with_asterisk; active_calls() { echo 0; }")
check "Asterisk goes back after the server from before wrote its configuration, and the keeper is not called new (#3544)" \
	"stop reset-failed start asterisk keeper: the binary from before the update" "$(xargs <"$units")"
# A call that starts while the servers change places is not cut
updated 0.0.8 0.0.9 "$SETTLED"
: >"$units"
out=$(go_back "$with_asterisk; CALLS_WAIT=0; active_calls() { echo 1; }")
check "a call that started meanwhile: Asterisk stays, and that is said" "stop reset-failed start keeper: the binary from before the update yes" \
	"$(xargs <"$units") $(grep -q 'Calls are up (1), so Asterisk keeps the build of 0.0.9' <<<"$out" && echo yes || echo no)"
updated 0.0.8 0.0.9 "$SETTLED"
: >"$units"
out=$(go_back "$with_asterisk; active_calls() { return 1; }; CALLS_WAIT=0")
check "calls that cannot be counted count as calls up" "stop reset-failed start keeper: the binary from before the update" "$(xargs <"$units")"
updated 0.0.8 0.0.9 "$SETTLED"
: >"$units"
: >"$work/asked"
out=$(go_back "$with_asterisk; active_calls() { echo x >>$work/asked; [ \$(wc -l <$work/asked) -gt 2 ] && echo 0 || echo 1; }")
check "a call that ends in time: Asterisk goes back after it" "stop reset-failed start asterisk keeper: the binary from before the update" "$(xargs <"$units")"
updated 0.0.8 0.0.9 "$SETTLED"
out=$(go_back "")
check "the rollback puts both back, and the copy is used up" "0.0.8 0.0.9 old none" "$(now_is)"
check "it names the copy, its version and its time" yes "$(grep -q 'database of 0.0.8, kept at 2026-12-24T12:00:00Z' <<<"$out" && echo yes || echo no)"
updated 0.0.8 0.0.9 "$SETTLED"
# shellcheck disable=SC2016 # expanded by the script under test
out=$(go_back 'ask() { echo "$1"; return 1; }')
check "the question says what is lost, and no changes nothing" "yes 0.0.9 0.0.8 new old" \
	"$(grep -q 'is lost: settings, accounts, the call log' <<<"$out" && echo yes || echo no) $(now_is)"
for failure in 'ln() { return 1; }' \
	'mv() { case "$*" in *neopbx-server.prev*) return 1 ;; esac; command mv "$@"; }' \
	'mv() { case "$*" in *neopbx.db.back*) return 1 ;; esac; command mv "$@"; }' \
	'free_bytes() { echo 1000; }; mv() { case "$*" in *before-update*) return 1 ;; esac; command mv "$@"; }'; do
	updated 0.0.8 0.0.9 "$SETTLED"
	out=$(go_back "$failure")
	check "it fails with [$failure]: all as before, and the server starts again" "1 0.0.9 0.0.8 new old start" "$? $(now_is) $(tail -n 1 "$units")"
	out=$(go_back "")
	check "and the same command goes through afterwards" "0.0.8 0.0.9 old none" "$(now_is)"
	updated 0.0.8 0.0.9 ""
	go_back "COPY_BEFORE=none SNAPSHOT_MADE=false; $failure" rollback_server >/dev/null
	check "a failed update keeps the new server with its database" "1 0.0.9 0.0.8 new old start" "$? $(now_is) $(tail -n 1 "$units")"
done
check "a disk without room for a second copy still goes back" 0 "$(updated 0.0.8 0.0.9 "$SETTLED"; go_back 'free_bytes() { echo 1000; }' >/dev/null; echo $?)"
updated 0.0.8 0.0.9 "$SETTLED"
out=$(go_back 'same_disk() { return 1; }; free_bytes() { echo 1000; }')
check "without room on the database's own disk it ends before the server stops" "1 yes 0.0.9 0.0.8 new old 0" \
	"$? $(grep -q 'no room for the copy: 1000' <<<"$out" && echo yes || echo no) $(now_is) $(wc -l <"$units")"
updated 0.0.7 0.0.9 "$SETTLED"
fake_server "$B.prev" 0.0.8
out=$(go_back "")
check "a copy of another version than the one it goes back to is refused" "yes 0.0.9 0.0.8 new old" \
	"$(grep -q 'is the database of 0.0.7, and the server 0.0.7 is not here any more' <<<"$out" && echo yes || echo no) $(now_is)"
updated 0.0.8 0.0.9 "$SETTLED"
fake_server "$B" 0.0.8
out=$(go_back "")
check "so is one of the version that runs already" yes "$(grep -q 'The server is 0.0.8 already, with everything up to now' <<<"$out" && echo yes || echo no)"
updated 0.0.8 0.0.9 "$SETTLED"$',\n  "deleted": "2027-01-07T12:00:20Z"'
rm "$D/before-update/neopbx.db"
out=$(go_back "")
check "a copy whose time is over: it says so and points to the backups" yes "$(grep -q 'deleted it at 2027-01-07.*' <<<"$out" && grep -q 'needs a backup it made itself' <<<"$out" && echo yes || echo no)"
# An update that failed: only a copy it made itself goes back
updated 0.0.8 0.0.9 ""
# shellcheck disable=SC2016 # expanded by the script under test
go_back 'COPY_BEFORE=$(copy_info at) SNAPSHOT_MADE=false' rollback_server >/dev/null
check "a copy of an earlier update stays where it is" "0.0.8 new old" "$(binary_version "$B") $(cat "$D/neopbx.db") $(cat "$D/before-update/neopbx.db")"
updated 0.0.8 0.0.9 ""
go_back 'COPY_BEFORE=none SNAPSHOT_MADE=false' rollback_server >/dev/null
check "the copy of this update goes back" "0.0.8 old" "$(binary_version "$B") $(cat "$D/neopbx.db")"
updated 0.0.8 0.0.9 ""
out=$(go_back 'COPY_BEFORE=none SNAPSHOT_MADE=false; wait_server() { return 1; }' rollback_server)
check "when that one does not come up either, both databases are still there" "old old new yes" \
	"$(cat "$D/neopbx.db") $(cat "$D/before-update/neopbx.db") $(cat "$D"/neopbx.db.before-rollback-*-0.0.9) $(grep -q 'lies in .*before-rollback' <<<"$out" && echo yes || echo no)"
rm -rf "$D"/neopbx.db.before-rollback-* "$D/before-update"
# What a cut leaves (#3109): put_right
left() { # a new, clean state: 0.0.9 in place, 0.0.8 beside, the database new
	updated 0.0.8 0.0.9 "$SETTLED"
	rm -f "$B".swap "$B".next "$B".older "$B".left-*
}
right() { (stubs_right; put_right) 2>&1; }
# shellcheck disable=SC2329
stubs_right() { opener() { echo now; }; }
left; mv "$B" "$B.swap"
right >/dev/null
check "1.0.0's script cut after its first rename: the newer binary is in place again" "0.0.9 0.0.8 new old" "$(now_is)"
left; fake_server "$B.swap" 0.0.7
right >/dev/null
check "a binary that is nowhere else is never removed" "0.0.9 0.0.8 0.0.7" "$(binary_version "$B") $(binary_version "$B.prev") $(binary_version "$B".left-0.0.7)"
rm -f "$B".left-*
left; F=$D/neopbx.db.before-rollback-20261224T210000Z-0.0.9
ln "$D/neopbx.db" "$F"; echo log >"$F-wal"
right >/dev/null
check "a set-aside name of the database in place gives the log back" "new log none" \
	"$(cat "$D/neopbx.db") $(cat "$D/neopbx.db-wal") $(ls "$D"/neopbx.db.before-* 2>/dev/null || echo none)"
left; ln "$D/neopbx.db" "$F"; echo log >"$F-wal"; touch -d "+1 hour" "$D/neopbx.db"
right >/dev/null
check "a log that a server went on without does not come back" "new no log" "$(cat "$D/neopbx.db") $([ -e "$D/neopbx.db-wal" ] && echo yes || echo no) $(cat "$F-wal")"
rm -f "$F-wal"
left; echo newest >"$F"
check "a database that a cut left is named, with the way to it" yes "$(grep -q 'A rollback was cut off.*rollback --undo' <<<"$(right)" && echo yes || echo no)"
mv "$F" "$F.undone"; echo old >"$D/neopbx.db.before-rollback-only-copy"
check "what --undo put away and the kept copy are not" "" "$(right)"
rm -f "$D"/neopbx.db.before-*
# status names it too, and changes nothing (#3133)
left; echo newest >"$F"
out=$( (stubs_right; need_root() { :; }; active() { return 1; }; api() { return 1; }; systemctl() { echo active; }; cmd_status) 2>&1)
check "status says where the newest database lies, until when and how to take it back" yes \
	"$(grep -q "in $F and stays there until $(date -u -d '+14 days' +%Y-%m-%d). To take it back: sudo bash /opt/neopbx/neopbx.sh rollback --undo" <<<"$out" && echo yes || echo no)"
check "and changes nothing" "0.0.9 0.0.8 new newest" "$(binary_version "$B") $(binary_version "$B.prev") $(cat "$D/neopbx.db") $(cat "$F")"
rm -f "$F"
out=$( (stubs_right; need_root() { :; }; active() { return 1; }; api() { return 1; }; systemctl() { echo active; }; cmd_status) 2>&1)
check "without one it says nothing about a rollback" no "$(grep -q 'rollback' <<<"$out" && echo yes || echo no)"
# --undo after a cut: 0.0.8 runs with its database, and its Asterisk is back too
cut_off() {
	left
	fake_server "$B" 0.0.8
	fake_server "$B.prev" 0.0.9
	echo old >"$D/neopbx.db"
	echo new >"$F"
	mkdir -p "$ROOT/opt/neopbx/asterisk.prev"
	state_set asterisk_changed_by "$1"
}
for case in "0.0.8 yes" "0.0.9 no" " no"; do
	cut_off "${case% *}"
	out=$(go_back 'UNDO=true; opener() { echo before; }')
	check "--undo with the Asterisk of [${case% *}] names the command for the right build: ${case##* }" "0.0.9 0.0.8 new ${case##* }" \
		"$(binary_version "$B") $(binary_version "$B.prev") $(cat "$D/neopbx.db") $(grep -q 'Asterisk is still the build of 0.0.8. To put in the one that belongs to 0.0.9: sudo bash /opt/neopbx/neopbx.sh update --download' <<<"$out" && echo yes || echo no)"
done
# The sign-ins of the database that is taken back end, in one run around the swap
cut_off ""
# shellcheck disable=SC2016 # go_back runs it
go_back 'UNDO=true; opener() { echo before; }; ask_server() { shift; echo "$(cat "$D/neopbx.db") $*" >>"$D/asked"; }' >/dev/null
check "--undo notes what has ended before the swap and ends the sign-ins after it, in the same run" yes \
	"$(grep -qE '^old way-back before --run ([0-9]+-[0-9]+) --kept-at [0-9TZ:-]+ new way-back after --run \1$' <<<"$(grep way-back "$D/asked" | xargs)" && echo yes || echo no)"
rm -f "$D/asked"
state_set asterisk_changed_by ""
rm -rf "$D"/neopbx.db.before-* "$ROOT/opt/neopbx/asterisk.prev"
# A new server that comes up after the script gave up (#3130)
came() { # COPY ANSWER: whether it stays
	(
		copy_info() { echo "$1"; }
		api() { echo "{\"data\":{\"version\":\"$ANSWER\"}}"; }
		# shellcheck disable=SC2034 # neopbx.sh's
		COPY_BEFORE=$1 SNAPSHOT_MADE=$2 NEW_SERVER_VERSION=0.1.0 ANSWER=$3
		came_late && echo stays || echo "goes back"
	)
}
check "a late server without a copy to go back to stays" stays "$(came at false 0.1.0)"
check "with a copy of this update it goes back" "goes back" "$(came at true 0.1.0)"
check "and when the server does not answer" "goes back" "$(came at false "")"
# One command at a time
MANAGER_LOCK=/manager.lock
id() { if [ "$1" = -u ]; then echo 0; else command id "$@"; fi; }
(exec 9>"$ROOT/manager.lock"; flock -n 9; sleep 3) &
sleep 0.3
out=$( (one_at_a_time) 2>&1)
check "a second run says that another one is at work" "1 yes" "$? $(grep -q 'Another run of neopbx.sh or an update from the console is at work. Nothing changed' <<<"$out" && echo yes || echo no)"
wait
check "and goes through afterwards" 0 "$( (one_at_a_time) 2>&1; echo $?)"
unset -f id
rm -rf "$D/before-update"
room_server "$work/r3" $((1024 * 1024 * 1024 + SNAPSHOT_SPARE)) $((8 * 1024 * 1024 * 1024))
check "the update waits longer for a large database" 102 "$( (check_room "$work/r3"; echo "$WAIT_MORE") 2>&1)"
# As the tests after this one expect it
fake_server "$work/s2" 0.0.9
cp -p "$work/s2" "$B"
state_set server_version 0.0.9
rm -f "$units"
check "df says how many bytes are free" yes "$([[ $(free_bytes "$ROOT") =~ ^[0-9]+$ ]] && echo yes || echo no)"
# No room on the disk, or a copy that fails: no copy, nothing half done (#840)
# shellcheck disable=SC2329 # the stubs run inside snapshot_db and update_server
out=$( (free_bytes() { echo 1000; }; snapshot_db) 2>&1)
check "a disk without room for the copy fails it" "1 yes" "$? $(grep -q 'no room for a copy of the database' <<<"$out" && echo yes || echo no)"
check "and leaves no copy" no "$([ -e "$ROOT/var/lib/neopbx/before-update" ] && echo yes || echo no)"
# shellcheck disable=SC2329 # as_server runs the stub
out=$( (cp() { return 1; }; snapshot_db) 2>&1)
check "a copy that fails fails the snapshot" "1 yes" "$? $(grep -q 'copy of the database failed' <<<"$out" && echo yes || echo no)"
check "and leaves no half copy" no "$([ -e "$ROOT/var/lib/neopbx/before-update" ] && echo yes || echo no)"
# The update stops before it changes anything and starts the server before
units=$work/units.log
# shellcheck disable=SC2329
out=$( (
	systemctl() { [ "$1" = show ] || echo "$*" >>"$units"; }
	restarts() { echo 0; }
	wait_server() { return 0; }
	free_bytes() { echo 1000; }
	NEW_SERVER=$work/s1 NEW_SERVER_VERSION=0.0.8
	update_server
) 2>&1)
check "an update without room for the copy ends with an error" 1 "$?"
check "and says the server runs the version before again" yes "$(grep -q 'stopped before it changed anything.*runs 0.0.9 again' <<<"$out" && echo yes || echo no)"
check "the server is stopped and started again" "stop neopbx-server.service|start neopbx-server.service" "$(paste -sd'|' "$units")"
check "the binary stays the one before" "$(sha256 "$work/s2")" "$(sha256 "$ROOT/opt/neopbx/bin/neopbx-server")"
rm -f "$units"
# systemctl start itself returns an error: the check goes on and the server
# from before comes back (#3190). With the script's own set -e.
# shellcheck disable=SC2329
out=$( (
	set -e
	systemctl() {
		case "$1" in
		show) ;;
		start) echo start >>"$units"; [ "$(binary_version "$B")" != 0.0.8 ] ;;
		*) echo "$1" >>"$units" ;;
		esac
	}
	restarts() { echo 0; }
	wait_server() { [ "$(binary_version "$B")" != 0.0.8 ]; }
	running_version() { :; }
	journal() { :; }
	write_system_files() { :; }
	NEW_SERVER=$work/s1 NEW_SERVER_VERSION=0.0.8
	update_server
) 2>&1)
check "a start that returns an error puts the server from before back" "1 yes 0.0.9 start start" \
	"$? $(grep -q 'rolled back: the server runs 0.0.9 again' <<<"$out" && echo yes || echo no) $(binary_version "$B") $(grep start "$units" | xargs)"
rm -rf "$D/before-update" "$D"/neopbx.db.before-rollback-*
rm -f "$units"
# No room beside the server that runs: it is not stopped. A write that fails
# once it is stopped, at whatever step, brings it back
# shellcheck disable=SC2329,SC2030,SC2031 # the stubs run inside update_server
stops_at() { # STUBS: the update from 0.0.9 to 0.0.8 with these functions replaced
	cp "$work/s2" "$B"
	cp "$work/s0" "$B.prev"
	rm -f "$B".older "$B".new "$B".prev.tmp "$units"
	state_set server_version 0.0.9
	(
		set -e
		systemctl() { case "$1" in show) ;; stop | start) echo "$1" >>"$units" ;; esac; }
		restarts() { echo 0; }
		active() { return 0; }
		wait_server() { return 0; }
		write_system_files() { :; }
		NEW_SERVER=$work/s1 NEW_SERVER_VERSION=0.0.8
		eval "$1"
		update_server
	) 2>&1
	echo "status $?"
}
stands() { echo "$(binary_version "$B") $(binary_version "$B.prev") $(state_get server_version) [$(xargs <"$units" 2>/dev/null)] $(find "${B%/*}" -name 'neopbx-server*' ! -name '*.sha256' -printf '%f\n' | sort | xargs)"; }
fake_server "$work/s0" 0.0.7
# shellcheck disable=SC2016 # expanded by the script under test
out=$(stops_at 'cp() { case "$*" in *prev.tmp*) return 1 ;; esac; command cp "$@"; }')
check "without room for both binaries the server is not stopped" "yes 0.0.9 0.0.7 0.0.9 [] neopbx-server neopbx-server.prev" \
	"$(grep -q 'There is no room in /opt/neopbx.*Nothing changed; the server runs on' <<<"$out" && grep -q 'status 1' <<<"$out" && echo yes || echo no) $(stands)"
for step in 'starts_on_its_own() { false; }' \
	'mv() { case "$*" in *prev.tmp*) return 1 ;; esac; command mv "$@"; }' \
	'mv() { case "$*" in *server.new*) return 1 ;; esac; command mv "$@"; }' \
	'ln() { case "$*" in *-sfn*) return 1 ;; esac; command ln "$@"; }' \
	'write_system_files() { die "Could not write /etc/systemd/system/neopbx-server.service."; }'; do
	out=$(stops_at "$step")
	check "it stops with [$step]: the server before runs again" "yes 0.0.9 0.0.7 0.0.9 [stop start] neopbx-server neopbx-server.prev" \
		"$(grep -q 'runs 0.0.9 again' <<<"$out" && grep -q 'status 1' <<<"$out" && echo yes || echo no) $(stands | sed 's/stop stop/stop/')"
	rm -rf "$D/before-update" "$D"/neopbx.db.before-rollback-*
done
# --force puts the same binary in again: the version before stays the way back
fake_server "$B.prev" 0.0.7
# shellcheck disable=SC2329
out=$( (
	set -e
	systemctl() { :; }
	restarts() { echo 0; }
	wait_server() { return 0; }
	write_system_files() { :; }
	NEW_SERVER=$work/s2 NEW_SERVER_VERSION=0.0.9 FORCE=true
	update_server
) 2>&1)
check "a forced update to the same binary keeps the version before" "0 0.0.9 0.0.7 no" \
	"$? $(binary_version "$B") $(binary_version "$B.prev") $([ -e "$B.older" ] && echo yes || echo no)"
rm -rf "$B.prev" "$D/before-update" "$D"/neopbx.db.before-rollback-*
rm -f "$units" "$B.prev"
cp "$work/s1" "$B.prev"
# So does every other call of systemctl: with the new program in place the
# check goes on and says it, and before that nothing has changed
# shellcheck disable=SC2329
with_errors_of() { # CALLS
	(
		set -e
		calls=" $1 " up=true
		systemctl() {
			case "$1" in
			show) return 0 ;;
			stop | start) echo "$1" >>"$units" ;;
			esac
			case "$calls" in *" $1 "*) return 1 ;; esac
		}
		active() { [ "$up" = true ]; }
		restarts() { echo 0; }
		wait_server() { return 0; }
		write_system_files() { reload_units; }
		NEW_SERVER=$work/s1 NEW_SERVER_VERSION=0.0.8
		update_server
	) 2>&1
}
before=$(sha256 "$B")
out=$(with_errors_of "stop")
check "a server that cannot be stopped is not updated" "1 yes stop" \
	"$? $(grep -q 'stopped before it changed anything' <<<"$out" && echo yes || echo no) $(xargs <"$units")"
check "and its binary stays" "$before" "$(sha256 "$B")"
rm -f "$units"
out=$(with_errors_of "daemon-reload enable")
check "an error of daemon-reload and of enable does not end an update" "0 0.0.8 2" \
	"$? $(binary_version "$B") $(grep -cE 'could not read the changed units|may not start with the computer' <<<"$out")"
cp "$work/s2" "$B"
state_set server_version 0.0.9
rm -rf "$D/before-update" "$D"/neopbx.db.before-rollback-*
rm -f "$units"

echo 'NEOPBX_DATABASE_URL=postgres://pbx@db/pbx' >>"$env_file"
out=$(snapshot_db 2>&1)
check "PostgreSQL: no copy, and a warning" yes "$(grep -q 'keeps no copy of it' <<<"$out" && echo yes || echo no)"
check "PostgreSQL: nothing to put back" no "$(yes_no restore_db)"

# --- Arguments ---

args() { (parse_args "$@" && echo "$COMMAND|$TARGET|$FROM|$DOWNLOAD|$FORCE|$PURGE|$ASSUME_YES|$WITH_DATABASE") 2>&1; }
reset_args() { COMMAND="" TARGET="" FROM="" DOWNLOAD=false FORCE=false PURGE=false ASSUME_YES=false WITH_DATABASE=false; }
reset_args
check "stop server" "stop|server||false|false|false|false|false" "$(args stop server)"
reset_args
check "update --from --force --yes" "update||/tmp/b|false|true|false|true|false" "$(args update --from /tmp/b/ --force --yes)"
reset_args
check "a relative --from becomes absolute" "install||$PWD/rel|false|false|false|false|false" "$(args install --from rel)"
reset_args
check "rollback --with-database" "rollback|||false|false|false|false|true" "$(args rollback --with-database)"
reset_args
check "--from and --download together are refused" "ERROR: Use --from or --download, not both." "$(args install --download --from /x)"
reset_args
check "--from goes with install and update only" "ERROR: --from and --download go with install and update only." "$(args status --from /x)"
reset_args
check "a target goes with stop, start and logs only" "ERROR: \"server\" goes with logs, stop and start only." "$(args update server)"
reset_args
check "realnet-timer on" "realnet-timer|on" "$( (parse_args realnet-timer on && echo "$COMMAND|$REALNET_ACTION") 2>&1)"
reset_args
check "realnet-timer without on, off or status is refused" "ERROR: realnet-timer takes on, off or status." "$(args realnet-timer | head -n 1)"
reset_args
svc=$(realnet_service_unit)
check "the realnet service runs the test once as the server's user with its settings file" \
	"Type=oneshot User=neopbx Environment=NEOPBX_ENV_FILE=/etc/neopbx/neopbx.env ExecStart=/opt/neopbx/bin/neopbx-server realnet run" \
	"$(grep -E '^(Type|User|Environment|ExecStart)=' <<<"$svc" | xargs)"
check "the realnet service writes only its own folder and holds no capability" "CapabilityBoundingSet= NoNewPrivileges=yes ProtectSystem=strict ReadWritePaths=/var/lib/neopbx/realnet" \
	"$(grep -E '^(ReadWritePaths|CapabilityBoundingSet|ProtectSystem|NoNewPrivileges)=' <<<"$svc" | sort | xargs)"
check "the realnet timer runs every night and names its service" "OnCalendar=*-*-* 03:40:00 Unit=neopbx-realnet.service WantedBy=timers.target" \
	"$(realnet_timer_unit | grep -E '^(OnCalendar|Unit|WantedBy)=' | xargs)"
reset_args
check "an owner name the server refuses is refused" "ERROR: --owner takes 1 to 64 lower-case letters, digits, dots, dashes, underscores and @, starting with a letter or digit." \
	"$(args install --owner 'x","role":"y')"

# --- The installer's --native ---

inst() { (bash "$install/install.sh" "$@" 2>&1); }
check "--native with --images-from is refused" yes \
	"$(grep -q 'with --native use --from or --download' <<<"$(inst --native --images-from "$work")" && echo yes || echo no)"
check "--from without --native is refused" yes \
	"$(grep -q -- '--from and --download go with --native' <<<"$(inst --from "$work")" && echo yes || echo no)"
check "--native with --dir is refused" yes \
	"$(grep -q 'the native install has fixed folders' <<<"$(inst --native --download --dir /srv)" && echo yes || echo no)"
out=$( (
	# shellcheck source=install/install.sh
	. "$install/install.sh"
	RELEASE_KEY="" main --native
) 2>&1)
check "--native without a source refuses a release without a release key and names --download" yes \
	"$(grep -q 'has no release key yet' <<<"$out" && grep -q -- '--native --download' <<<"$out" && echo yes || echo no)"

# A minimal system has no logrotate, which keeps Asterisk's own log files small
# shellcheck disable=SC2329,SC2034 # the stubs run inside check_logrotate
logrotate_check() { # PRESENT ANSWER APT
	(
		# shellcheck source=install/install.sh
		. "$install/install.sh"
		LOGROTATE_BIN=$work/no-logrotate
		[ "$1" = no ] || LOGROTATE_BIN=/bin/sh
		answer=$2 apt=$3
		ask() { echo asked; [ "$answer" = yes ]; }
		apt-get() { echo "apt-get $*" >>"$work/apt.log"; [ "$apt" = works ]; }
		check_logrotate 2>&1 | cut -c1-50 | paste -sd'|'
		echo "${PIPESTATUS[0]}"
	) | xargs
	rm -f "$work/apt.log"
}
check "with logrotate there the installer asks nothing" "0" "$(logrotate_check yes yes works)"
check "without it the installer asks and installs it" "asked|OK Installed logrotate 0" "$(logrotate_check no yes works)"
check "a no, or an install that fails, goes on and says what to do" \
	"asked|WARNING: Install logrotate before you turn NEOPBX_ 0 / asked|WARNING: logrotate could not be installed.|WARNING: Install logrotate before you turn NEOPBX_ 0" \
	"$(logrotate_check no no works) / $(logrotate_check no yes fails)"
# An update of an install that has none says it, while the files are written
# shellcheck disable=SC2329 # the stubs run inside write_system_files
rotation_note() { # SETTING
	(
		env_get() { [ "$1" = NEOPBX_ASTERISK_LOG_FILES ] && echo "$setting" || echo "${2:-}"; }
		setting=$1
		systemctl() { :; }
		write_system_files
	) 2>&1 | grep -c 'logrotate is missing, so the files in /var/log/asterisk grow'
}
check "an update without logrotate warns while the log files are on" "1 0" "$(rotation_note on) $(rotation_note off)"
mkdir -p "$ROOT/usr/sbin" && : >"$ROOT/usr/sbin/logrotate" && chmod 0755 "$ROOT/usr/sbin/logrotate"
check "and not with it" 0 "$(rotation_note on)"
rm -r "${ROOT:?}/usr"

# A refused port names the program that holds it (#1172)
ss() {
	case "$*" in
	*"sport = :443"*) echo 'LISTEN 0 511 0.0.0.0:443 0.0.0.0:* users:(("nginx",pid=12,fd=6),("nginx",pid=13,fd=6))' ;;
	*"sport = :5060"*) echo 'UNCONN 0 0 0.0.0.0:5060 0.0.0.0:* users:(("kamailio",pid=40,fd=5))' ;;
	esac
}
check "a held TCP port names its program once" " (nginx)" "$(port_holder TCP 443)"
check "a held UDP port names its program" " (kamailio)" "$(port_holder UDP 5060)"
check "a port ss names no program for adds nothing" "" "$(port_holder TCP 3376)"

# A web server on 443 stops a new install with HTTPS on before anything is
# installed, naming it and the ways out (#207)
ss() {
	case "$*" in
	-Hltn) echo 'LISTEN 0 511 0.0.0.0:443 0.0.0.0:*' ;;
	-Hlun) ;;
	*"sport = :443"*) echo 'LISTEN 0 511 0.0.0.0:443 0.0.0.0:* users:(("nginx",pid=12,fd=6))' ;;
	esac
}
kept_ports_env=$(cat "$env_file")
printf 'NEOPBX_HTTPS=on
' >"$env_file"
out=$( (check_ports) 2>&1)
check "a web server on 443 stops the install, names it and says NEOPBX_HTTPS=off" "1 yes yes" \
	"$? $(grep -q 'TCP 443 (nginx)' <<<"$out" && echo yes || echo no) $(grep -q 'NEOPBX_HTTPS=off' <<<"$out" && echo yes || echo no)"
printf 'NEOPBX_HTTPS=off
NEOPBX_PORT=443
' >"$env_file"
out=$( (check_ports) 2>&1)
check "with HTTPS off a held port gets the plain hint" "1 no" \
	"$? $(grep -q 'NEOPBX_HTTPS=off' <<<"$out" && echo yes || echo no)"
printf '%s\n' "$kept_ports_env" >"$env_file"
unset -f ss

# --- The accounts a purge removes (#219) ---

# A fake account database: "user NAME", "group NAME", "member USER GROUP",
# and the commands that change it as a log
accounts=$work/accounts
acclog=$work/accounts.log
has() { grep -qxF "$*" "$accounts"; }
getent() { [ "$1" = group ] && has group "$2"; }
id() {
	case "$1" in
	-u) has user "$2" && echo 900 ;;
	-nG) printf '%s' "$2"; sed -n "s/^member $2 //p" "$accounts" | while read -r g; do printf ' %s' "$g"; done; echo ;;
	esac
}
id_free() { return 0; }
groupadd() { echo "group ${*: -1}" >>"$accounts"; echo "groupadd ${*: -1}" >>"$acclog"; }
useradd() { echo "user ${*: -1}" >>"$accounts"; echo "useradd ${*: -1}" >>"$acclog"; }
usermod() { echo "member $4 $3" >>"$accounts"; echo "usermod $4 $3" >>"$acclog"; }
userdel() { sed -i "/^user $1\$/d" "$accounts"; echo "userdel $1" >>"$acclog"; }
groupdel() { sed -i "/^group $1\$/d" "$accounts"; echo "groupdel $1" >>"$acclog"; }
gpasswd() { sed -i "/^member $2 $3\$/d" "$accounts"; echo "gpasswd $1 $2 $3" >>"$acclog"; }

# Another package's asterisk user and group were there before
printf 'user asterisk\ngroup asterisk\n' >"$accounts"
: >"$acclog"
rm -f "$ROOT$ACCOUNTS_FILE"
make_users >/dev/null
check "the install notes only what it made" "group neopbx|user neopbx|member neopbx asterisk" \
	"$(paste -sd '|' "$ROOT$ACCOUNTS_FILE")"
make_users >/dev/null
check "an update notes nothing twice" 3 "$(wc -l <"$ROOT$ACCOUNTS_FILE")"
: >"$acclog"
remove_users >/dev/null
check "a purge removes what the install made, the membership first" "gpasswd -d neopbx asterisk|userdel neopbx|groupdel neopbx" \
	"$(paste -sd '|' "$acclog")"
check "the asterisk user and group that were there before stay" "user asterisk|group asterisk" "$(paste -sd '|' "$accounts")"
check "the notes go with them" no "$([ -e "$ROOT$ACCOUNTS_FILE" ] && echo yes || echo no)"

# An install from before the notes: nothing is removed
printf 'user asterisk\ngroup asterisk\nuser neopbx\ngroup neopbx\n' >"$accounts"
: >"$acclog"
remove_users >/dev/null 2>&1
check "without notes a purge removes no account" "" "$(cat "$acclog")"
unset -f getent id id_free groupadd useradd usermod userdel groupdel gpasswd

# --- Meetings: LiveKit (#506) ---

kept_env=$(cat "$env_file")
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_DIAL_IN=on\n' >"$env_file"
out=$( (BUNDLED_SIP_AMD64="" BUNDLED_SIP_ARM64="" BUNDLED_VALKEY_AMD64="" BUNDLED_VALKEY_ARM64="" check_meetings) 2>&1)
check "dial-in by phone without its builds stops a native install and names Docker" "1 yes" \
	"$? $(grep -q 'NEOPBX_MEETINGS_DIAL_IN is on' <<<"$out" && grep -q 'with Docker' <<<"$out" && echo yes || echo no)"
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_RECORDING=true\n' >"$env_file"
out=$( (check_meetings) 2>&1)
check "so do recordings" "1 yes" "$? $(grep -q 'NEOPBX_MEETINGS_RECORDING is on' <<<"$out" && echo yes || echo no)"
printf 'NEOPBX_MEETINGS=on\n' >"$env_file"
out=$( (check_meetings) 2>&1)
check "meetings alone pass" "0 " "$? $out"

unit=$(livekit_unit)
check "LiveKit runs as a user of its own start, not the server's" "yes no" \
	"$(grep -qx 'DynamicUser=yes' <<<"$unit" && echo yes || echo no) $(grep -qE '^(User|Group|SupplementaryGroups)=' <<<"$unit" && echo yes || echo no)"
check "a step as root copies the server's configuration into the unit's own runtime folder" \
	"RuntimeDirectory=neopbx-livekit|RuntimeDirectoryMode=0700|ExecStartPre=+/opt/neopbx/libexec/neopbx-copy-config /var/lib/neopbx/meetings/livekit.yaml %t/neopbx-livekit/livekit.yaml neopbx|ExecStart=/opt/neopbx/livekit/livekit-server --config %t/neopbx-livekit/livekit.yaml" \
	"$(grep -E '^(RuntimeDirectory|RuntimeDirectoryMode|ExecStartPre|ExecStart)=' <<<"$unit" | paste -sd '|')"
check "and no credentials, which systemd cannot hand over in a container" "" "$(grep -E '^(LoadCredential|SetCredential|ImportCredential)' <<<"$unit")"
check "LiveKit holds no capability" "CapabilityBoundingSet=" "$(grep '^CapabilityBoundingSet' <<<"$unit")"

# The release tarball from --from, checked against the pin
lk=$work/lkfrom
mkdir -p "$lk/x"
printf '#!/bin/sh\necho livekit\n' >"$lk/x/livekit-server"
chmod 0755 "$lk/x/livekit-server"
tar -czf "$lk/$(livekit_file)" -C "$lk/x" livekit-server
saved_amd=$LIVEKIT_AMD64 saved_arm=$LIVEKIT_ARM64
LIVEKIT_AMD64="sha256:$(sha256sum "$lk/$(livekit_file)" | cut -d' ' -f1)" LIVEKIT_ARM64=$LIVEKIT_AMD64
FROM=$lk
get_livekit >/dev/null
check "a tarball that matches the pin gives the binary" "livekit" "$("$NEW_LIVEKIT")"
LIVEKIT_AMD64="sha256:$(printf '0%.0s' $(seq 64))" LIVEKIT_ARM64=$LIVEKIT_AMD64
out=$( (get_livekit) 2>&1)
check "a tarball that does not match the pin is refused" "1 yes" "$? $(grep -q 'does not match the SHA-256' <<<"$out" && echo yes || echo no)"
LIVEKIT_AMD64=$saved_amd LIVEKIT_ARM64=$saved_arm
FROM=""
printf '%s\n' "$kept_env" >"$env_file"
NEW_LIVEKIT=""
check "with meetings off nothing is fetched" "" "$(get_livekit; echo "$NEW_LIVEKIT")"

# --- LiveKit's restart rule: decided from what runs, not from the disk ---

printf 'NEOPBX_MEETINGS=on\n' >"$env_file"
lkbin=$ROOT$LIVEKIT_DIR/livekit-server
lkconf=$ROOT$LIVEKIT_CONFIG
mkdir -p "$(dirname "$lkbin")" "$(dirname "$lkconf")"
printf 'binary 1\n' >"$lkbin"
printf 'keys: 1\n' >"$lkconf"
state_set livekit_version 1.0.0
FORCE=false
lk_active=false lk_live=0
# lk_run: renew_livekit with systemd and the count stubbed; prints the
# systemctl calls, keeps its output in $work/lk.out
lk_run() {
	# shellcheck disable=SC2329 # the stubs run inside renew_livekit
	(
		systemctl() { echo "$*" >>"$work/lk.log"; }
		active() { [ "$1" = "$LIVEKIT_UNIT" ] && [ "$lk_active" = true ]; }
		meetings_live() { [ "$lk_live" != fail ] && echo "$lk_live"; }
		renew_livekit
	) >"$work/lk.out" 2>&1
	grep -v reset-failed "$work/lk.log" 2>/dev/null | paste -sd'|'
	rm -f "$work/lk.log"
}
check "a LiveKit that does not run starts" "enable --now neopbx-livekit.service" "$(lk_run)"
check "and the state says what it started with" "$(livekit_want) 1.0.0" "$(state_get livekit_started) $(state_get livekit_running)"
lk_active=true
check "the same binary and configuration: LiveKit is left alone" "" "$(lk_run)"
# An update brings a new binary while two meetings are live
printf 'binary 2\n' >"$lkbin"
state_set livekit_version 2.0.0
lk_live=2
check "a new binary with meetings live: LiveKit keeps running" "" "$(lk_run)"
check "and says why" yes "$(grep -q '2 meeting(s) are live' "$work/lk.out" && echo yes || echo no)"
check "the state still names the binary that runs" "1.0.0" "$(state_get livekit_running)"
check "status says a new one waits" yes "$( (active() { true; }; livekit_waits) && echo yes || echo no)"
# The next update or start finds the same binary on disk and no meeting
lk_live=0
check "the held binary replaces the running one at the next update with no meeting" "restart neopbx-livekit.service" "$(lk_run)"
check "and the state follows" "$(livekit_want) 2.0.0" "$(state_get livekit_started) $(state_get livekit_running)"
printf 'keys: 2\n' >"$lkconf"
lk_live=fail
check "a count that fails holds the restart" "" "$(lk_run)"
check "and says so" yes "$(grep -q 'could not be counted' "$work/lk.out" && echo yes || echo no)"
lk_live=1 FORCE=true
check "--force restarts with a meeting live" "restart neopbx-livekit.service" "$(lk_run)"
check "and says it ends the meeting" yes "$(grep -q 'Ending 1 live meeting' "$work/lk.out" && echo yes || echo no)"
FORCE=false

# Turning meetings off follows the same rule
printf 'NEOPBX_MEETINGS=off\n' >"$env_file"
lk_off() {
	# shellcheck disable=SC2329 # the stubs run inside check_meetings
	(
		active() { [ "$1" = "$LIVEKIT_UNIT" ]; }
		meetings_live() { [ "$lk_live" != fail ] && echo "$lk_live"; }
		check_meetings
	) 2>&1
}
lk_live=1
out=$(lk_off)
check "meetings off with one live: the update stops before anything changes" "1 yes" "$? $(grep -q '1 meeting(s) are live' <<<"$out" && echo yes || echo no)"
lk_live=fail
out=$(lk_off)
check "meetings off and the count fails: it stops too" 1 "$?"
lk_live=0
out=$(lk_off)
check "meetings off and none live: it goes on" 0 "$?"
lk_live=1 FORCE=true
out=$(lk_off)
check "meetings off with --force: it goes on" 0 "$?"
FORCE=false

# A TCP port for ICE that LiveKit cannot bind without a capability
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_RTC_TCP_PORT=443\n' >"$env_file"
out=$( (check_meetings) 2>&1)
check "an ICE TCP port below 1024 is refused and says why" "1 yes" "$? $(grep -q 'without the capability for ports below 1024' <<<"$out" && echo yes || echo no)"

# The meetings' folder stays where the unit reads livekit.yaml
printf 'NEOPBX_MEETINGS_CONFIG_DIR=/srv/meetings\n' >"$env_file"
out=$( (check_paths) 2>&1)
check "a moved meetings folder is refused" "1 yes" "$? $(grep -q 'NEOPBX_MEETINGS_CONFIG_DIR=/srv/meetings' <<<"$out" && echo yes || echo no)"
printf 'NEOPBX_MEETINGS_CONFIG_DIR=DATA_DIR/meetings\n' >"$env_file"
out=$( (check_paths) 2>&1)
check "DATA_DIR/meetings is the same folder" "0" "$?"

# An update applies changed meetings settings: the server starts again
# and writes livekit.yaml anew
printf 'NEOPBX_MEETINGS=on\n' >"$env_file"
state_set meetings_settings "$(meetings_settings)"
# lk_apply: apply_meetings with systemd stubbed; prints the systemctl calls
lk_apply() {
	# shellcheck disable=SC2329 # the stubs run inside apply_meetings
	(
		systemctl() { echo "$*" >>"$work/lk.log"; }
		active() { true; }
		restarts() { echo 0; }
		wait_server() { return 0; }
		apply_meetings
	) >"$work/lk.out" 2>&1
	paste -sd'|' "$work/lk.log" 2>/dev/null
	rm -f "$work/lk.log"
}
check "unchanged settings: the server is left alone" "" "$(lk_apply)"
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_RTC_TCP_PORT=7882\n' >"$env_file"
check "changed settings: the server starts again" "restart neopbx-server.service" "$(lk_apply)"
check "after the old livekit.yaml went, so LiveKit waits for the new one" no "$([ -e "$lkconf" ] && echo yes || echo no)"
check "and the state takes the new settings" "$(meetings_settings)" "$(state_get meetings_settings)"
check "a second update leaves the server alone" "" "$(printf 'keys: 3\n' >"$lkconf"; lk_apply)"
printf 'NEOPBX_MEETINGS=off\n' >"$env_file"
SERVER_CHANGED=true
check "a server the update started anyway is not started twice" "" "$(lk_apply)"
SERVER_CHANGED=false

# The meetings' ports: TCP held by another program stops, the UDP range
# only warns (it overlaps the ports Linux gives outgoing sockets), and
# NeoPBX's own processes count as free
printf 'NEOPBX_MEETINGS=on\n' >"$env_file"
mp_run() {
	# shellcheck disable=SC2329 # the stubs run inside check_meeting_ports
	(
		# As neopbx.sh runs: a command that fails ends it
		set -eo pipefail
		main_pid() { case "$1" in "$ASTERISK_UNIT") echo 300 ;; *) echo 0 ;; esac; }
		ss() {
			case "$*" in
			-Hltnp) printf '%s\n' "$mp_tcp" ;;
			-Hlunp) printf '%s\n' "$mp_udp" ;;
			-Hltnp*sport*|-Hlunp*sport*)
				local q="$*"
				printf '%s\n' "$mp_tcp" "$mp_udp" | grep -F ":${q##*:} "
				;;
			esac
		}
		check_meeting_ports
	) 2>&1
}
mp_tcp="" mp_udp='UNCONN 0 0 0.0.0.0:50386 0.0.0.0:* users:(("resolver",pid=77,fd=3))'
out=$(mp_run)
check "another program's UDP port inside the media range warns and goes on" "0 yes" \
	"$? $(grep -q 'other programs hold UDP 50386 (resolver)' <<<"$out" && echo yes || echo no)"
mp_udp='UNCONN 0 0 0.0.0.0:50111 0.0.0.0:* users:(("asterisk",pid=300,fd=9))'
out=$(mp_run)
check "Asterisk's own UDP port in the range is no warning" "0 no" \
	"$? $(grep -q 'other programs hold' <<<"$out" && echo yes || echo no)"
mp_tcp='LISTEN 0 4096 127.0.0.1:7880 0.0.0.0:* users:(("neopbx-server",pid=300,fd=7))' mp_udp=""
out=$(mp_run)
check "only NeoPBX's own ports, under set -e and pipefail: the check goes on and says so" "0 yes" \
	"$? $(grep -q 'Meeting ports free' <<<"$out" && echo yes || echo no)"
mp_tcp='LISTEN 0 511 0.0.0.0:7881 0.0.0.0:* users:(("nginx",pid=12,fd=6))' mp_udp=""
out=$(mp_run)
check "another program on ICE's TCP port stops, naming it" "1 yes" \
	"$? $(grep -q 'TCP 7881 (nginx)' <<<"$out" && echo yes || echo no)"
printf '%s\n' "$kept_env" >"$env_file"

# --- Dial-in by phone natively: LiveKit SIP and Valkey (#2257) ---

kept_env=$(cat "$env_file")
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_DIAL_IN=on\n' >"$env_file"
out=$( (FROM="" BUNDLED_SIP_AMD64="" BUNDLED_SIP_ARM64="" BUNDLED_VALKEY_AMD64="" BUNDLED_VALKEY_ARM64="" check_meetings) 2>&1)
check "without the builds, dial-in is refused as before: no pin, no --from" "1 yes" \
	"$? $(grep -q 'NEOPBX_MEETINGS_DIAL_IN is on.*for now (#2257)' <<<"$out" && echo yes || echo no)"
check "each build is pinned by its SHA-256" "yes yes yes yes" \
	"$(for p in "$BUNDLED_SIP_AMD64" "$BUNDLED_SIP_ARM64" "$BUNDLED_VALKEY_AMD64" "$BUNDLED_VALKEY_ARM64"; do [[ $p =~ ^sha256:[0-9a-f]{64}$ ]] && printf 'yes ' || printf 'no '; done | sed 's/ $//')"
out=$( (FROM="" check_meetings) 2>&1)
check "with the pins, dial-in passes without --from" "0 " "$? $out"
check "the versions are install/bundled's" "$(sed -n 's/^LIVEKIT_SIP_VERSION=//p' "$here/../bundled/pins.env") $(sed -n 's/^VALKEY_VERSION=//p' "$here/../bundled/pins.env")" \
	"$SIP_VERSION $VALKEY_VERSION"
# Two tarballs as install/bundled/build.sh makes them, beside the build;
# the pins are set aside for these, which are no published build
pinned=("$BUNDLED_SIP_AMD64" "$BUNDLED_SIP_ARM64" "$BUNDLED_VALKEY_AMD64" "$BUNDLED_VALKEY_ARM64")
BUNDLED_SIP_AMD64="" BUNDLED_SIP_ARM64="" BUNDLED_VALKEY_AMD64="" BUNDLED_VALKEY_ARM64=""
bd=$work/bundled-from
mkdir -p "$bd/x/livekit-sip/bin" "$bd/x/valkey/bin"
printf '#!/bin/sh\necho sip "$@"\n' >"$bd/x/livekit-sip/bin/livekit-sip"
printf '#!/bin/sh\necho valkey "$@"\n' >"$bd/x/valkey/bin/valkey-server"
chmod 0755 "$bd/x/livekit-sip/bin/livekit-sip" "$bd/x/valkey/bin/valkey-server"
tar -czf "$bd/$(bundled_file sip)" -C "$bd/x" livekit-sip
tar -czf "$bd/$(bundled_file valkey)" -C "$bd/x" valkey
(cd "$bd" && sha256sum "$(bundled_file sip)" >"$(bundled_file sip).sha256" && sha256sum "$(bundled_file valkey)" >"$(bundled_file valkey).sha256")
out=$( (FROM=$bd check_meetings) 2>&1)
check "with both tarballs beside the build, dial-in passes; recordings do not" "0 " "$? $out"
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_DIAL_IN=on\nNEOPBX_MEETINGS_RECORDING=on\n' >"$env_file"
out=$( (FROM=$bd check_meetings) 2>&1)
check "recordings stay refused with the dial-in builds" "1 yes" "$? $(grep -q 'NEOPBX_MEETINGS_RECORDING is on' <<<"$out" && echo yes || echo no)"
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_DIAL_IN=on\n' >"$env_file"
mv "$bd/$(bundled_file valkey)" "$work/valkey.keep"
out=$( (FROM=$bd check_meetings) 2>&1)
check "one tarball alone is not enough" "1" "$?"
mv "$work/valkey.keep" "$bd/$(bundled_file valkey)"
FROM=$bd
get_bundled >/dev/null
check "the tarballs unpack to LiveKit SIP and Valkey" "sip --help|valkey --version" \
	"$("$NEW_SIP/bin/livekit-sip" --help)|$("$NEW_VALKEY/bin/valkey-server" --version)"
cp "$bd/$(bundled_file sip)" "$work/sip.keep"
printf 'cut' >>"$bd/$(bundled_file sip)"
out=$( (get_bundled) 2>&1)
check "a tarball that does not match its .sha256 is refused" "1 yes" "$? $(grep -q 'does not match its .sha256' <<<"$out" && echo yes || echo no)"
cp "$work/sip.keep" "$bd/$(bundled_file sip)"
BUNDLED_SIP_AMD64="sha256:$(printf '0%.0s' $(seq 64))" BUNDLED_SIP_ARM64=$BUNDLED_SIP_AMD64
out=$( (get_bundled) 2>&1)
check "once pinned, a tarball other than the pinned build is refused" "1 yes" "$? $(grep -q 'is not the build this script pins' <<<"$out" && echo yes || echo no)"
BUNDLED_SIP_AMD64=${pinned[0]} BUNDLED_SIP_ARM64=${pinned[1]} BUNDLED_VALKEY_AMD64=${pinned[2]} BUNDLED_VALKEY_ARM64=${pinned[3]}
FROM=""
# Without --from: each tarball from its own package, by the pinned digest
got_from=$work/bundled-got
registry_get() {
	printf '%s %s\n' "$1" "$2" >>"$got_from"
	cp "$bd/$(basename "$3")" "$3"
}
: >"$got_from"
get_bundled >/dev/null
check "without --from, each build comes from its package by the digest this script pins" \
	"neo-stk/neopbx-livekit-sip $(bundled_pin sip)|neo-stk/neopbx-valkey $(bundled_pin valkey)" "$(paste -sd '|' "$got_from")"
unset -f registry_get

# The units: users of their own, no capability, the configuration copied
# as root into a runtime folder only the unit's user enters
for u in valkey sip; do
	unit=$(${u}_unit)
	check "$u runs as a user of its own start, in no group but the bus's, with no capability and no credentials" "yes no neopbx-bus CapabilityBoundingSet= " \
		"$(grep -qx 'DynamicUser=yes' <<<"$unit" && echo yes || echo no) $(grep -qE '^User=' <<<"$unit" && echo yes || echo no) $(sed -n 's/^\(Group\|SupplementaryGroups\)=//p' <<<"$unit") $(grep '^CapabilityBoundingSet' <<<"$unit") $(grep -E '^(LoadCredential|SetCredential|ImportCredential)' <<<"$unit")"
	check "$u's unit carries no password: no Environment, nothing secret on its command lines" "" \
		"$(grep -iE '^Environment|password|requirepass' <<<"$unit")"
done
check "Valkey's unit copies valkey.conf into its own runtime folder, makes the bus folder for its socket and runs it" \
	"RuntimeDirectory=neopbx-valkey|RuntimeDirectoryMode=0700|ExecStartPre=+/opt/neopbx/libexec/neopbx-copy-config /var/lib/neopbx/meetings/valkey.conf %t/neopbx-valkey/valkey.conf neopbx|ExecStart=/opt/neopbx/valkey/bin/valkey-server %t/neopbx-valkey/valkey.conf|ExecStartPre=+/usr/bin/install -d -m 0770 -o root -g neopbx-bus /run/neopbx-bus" \
	"$(valkey_unit | grep -E '^(RuntimeDirectory|RuntimeDirectoryMode|ExecStartPre|ExecStart)=' | paste -sd '|')"
check "Valkey has no network at all: its socket alone" "RestrictAddressFamilies=AF_UNIX|IPAddressDeny=any|" \
	"$(valkey_unit | grep -E '^(RestrictAddressFamilies|IPAddressDeny|IPAddressAllow)=' | paste -sd '|')|"
check "LiveKit SIP reaches the loopback alone, whatever address its RTP sockets take" "IPAddressDeny=any|IPAddressAllow=localhost" \
	"$(sip_unit | grep -E '^(IPAddressDeny|IPAddressAllow)=' | paste -sd '|')"
check "LiveKit SIP's unit copies sip.yaml and starts after Valkey and LiveKit" \
	"RuntimeDirectory=neopbx-livekit-sip|ExecStartPre=+/opt/neopbx/libexec/neopbx-copy-config /var/lib/neopbx/meetings/sip.yaml %t/neopbx-livekit-sip/sip.yaml neopbx|ExecStart=/opt/neopbx/livekit-sip/bin/livekit-sip --config=%t/neopbx-livekit-sip/sip.yaml|yes" \
	"$(sip_unit | grep -E '^(RuntimeDirectory|ExecStartPre|ExecStart)=' | paste -sd '|')|$(grep -q '^After=.*neopbx-valkey.service neopbx-livekit.service' <<<"$(sip_unit)" && echo yes || echo no)"
check "LiveKit starts after Valkey" yes "$(grep -q '^After=.*neopbx-valkey.service' <<<"$(livekit_unit)" && echo yes || echo no)"
check "the server's unit names the bus socket only with dial-in on" "/run/neopbx-bus/valkey.sock|" \
	"$(server_unit | sed -n 's/^Environment=NEOPBX_MEETINGS_BUS_ADDRESS=//p')|$(printf 'NEOPBX_MEETINGS=on\n' >"$env_file"; server_unit | sed -n 's/^Environment=NEOPBX_MEETINGS_BUS_ADDRESS=//p')"
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_DIAL_IN=on\n' >"$env_file"
check "LiveKit joins the bus group only with dial-in on" "neopbx-bus|" \
	"$(livekit_unit | sed -n 's/^SupplementaryGroups=//p')|$(printf 'NEOPBX_MEETINGS=on\n' >"$env_file"; livekit_unit | sed -n 's/^SupplementaryGroups=//p')"
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_DIAL_IN=on\n' >"$env_file"
check "the server's unit says dial-in runs natively only with dial-in on" "on off" \
	"$(server_unit | sed -n 's/^Environment=NEOPBX_MEETINGS_NATIVE_DIAL_IN=//p') $(printf 'NEOPBX_MEETINGS=on\n' >"$env_file"; server_unit | sed -n 's/^Environment=NEOPBX_MEETINGS_NATIVE_DIAL_IN=//p')"
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_DIAL_IN=on\n' >"$env_file"

# Dial-in turned off while meetings stay on waits for the live meetings, as
# meetings off does, since it stops LiveKit SIP and Valkey
printf 'NEOPBX_MEETINGS=on\n' >"$env_file"
b2() {
	# shellcheck disable=SC2329 # the stubs run inside check_meetings
	(
		active() { [ "$1" = "$SIP_UNIT" ]; }
		meetings_live() { echo "$b2_live"; }
		FORCE=$b2_force check_meetings
	) 2>&1
}
b2_live=2 b2_force=false
out=$(b2)
check "dial-in off with 2 meetings live and LiveKit SIP running is refused" "1 yes" \
	"$? $(grep -q 'NEOPBX_MEETINGS_DIAL_IN is off, but 2 meeting(s) are live' <<<"$out" && echo yes || echo no)"
b2_live=0
out=$(b2)
check "with none live it goes ahead" "0" "$?"
b2_live=2 b2_force=true
out=$(b2)
check "with --force it goes ahead" "0" "$?"
# A later update of a dial-in install by a script without pins and
# without the builds says which two files to give it
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_DIAL_IN=on\n' >"$env_file"
mkdir -p "$ROOT$UNIT_DIR"
: >"$ROOT$UNIT_DIR/$SIP_UNIT"
out=$( (FROM="" BUNDLED_SIP_AMD64="" BUNDLED_SIP_ARM64="" BUNDLED_VALKEY_AMD64="" BUNDLED_VALKEY_ARM64="" check_meetings) 2>&1)
check "a dial-in install updated without the builds names both files and --from" "1 yes yes" \
	"$? $(grep -q "$(bundled_file sip) and $(bundled_file valkey) with their .sha256 beside the build" <<<"$out" && echo yes || echo no) $(grep -q -- '--from DIR' <<<"$out" && echo yes || echo no)"
rm -f "$ROOT$UNIT_DIR/$SIP_UNIT"

# The root step copies only a plain file of the server's user, read as that
# user (here the test's own), never a link or a file of another
cc=$work/copy-config
mkdir -p "$cc/run"
copy_config_script >"$cc/copy"
chmod 0755 "$cc/copy"
me=$(id -un)
printf 'bind 127.0.0.1\n' >"$cc/valkey.conf"
"$cc/copy" "$cc/valkey.conf" "$cc/run/valkey.conf" "$me" 2>/dev/null
check "a plain file of the server's user is copied, 0644, in the runtime folder" "bind 127.0.0.1 644" \
	"$(cat "$cc/run/valkey.conf") $(stat -c %a "$cc/run/valkey.conf")"
printf 'secret of another\n' >"$cc/other"
rm -f "$cc/run/valkey.conf" "$cc/valkey.conf"
ln -s "$cc/other" "$cc/valkey.conf"
out=$("$cc/copy" "$cc/valkey.conf" "$cc/run/valkey.conf" "$me" 2>&1)
check "a link in its place stops the start and copies nothing" "1 yes no" \
	"$? $(grep -q 'is not a plain file; the meetings unit does not start' <<<"$out" && echo yes || echo no) $([ -e "$cc/run/valkey.conf" ] && echo yes || echo no)"
rm -f "$cc/valkey.conf"
mkfifo "$cc/valkey.conf"
out=$("$cc/copy" "$cc/valkey.conf" "$cc/run/valkey.conf" "$me" 2>&1)
check "a FIFO in its place stops the start at once" "1 yes" "$? $(grep -q 'is not a plain file' <<<"$out" && echo yes || echo no)"
rm -f "$cc/valkey.conf"
printf 'x\n' >"$cc/valkey.conf"
out=$("$cc/copy" "$cc/valkey.conf" "$cc/run/valkey.conf" "nobody" 2>&1)
check "a file that is not the server's user's stops the start" "1 yes" "$? $(grep -q "is not nobody's" <<<"$out" && echo yes || echo no)"
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_DIAL_IN=on\n' >"$env_file"

# The ports: LiveKit SIP's on the loopback and Valkey's, named when taken
check "LiveKit SIP's RTP ports follow the media range, as the server sets them" "51000 51199|65136 65335" \
	"$(sip_rtp_range)|$(printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_DIAL_IN=on\nNEOPBX_MEETINGS_RTC_PORT_START=65336\nNEOPBX_MEETINGS_RTC_PORT_END=65400\n' >"$env_file"; sip_rtp_range)"
printf 'NEOPBX_MEETINGS=on\nNEOPBX_MEETINGS_DIAL_IN=on\n' >"$env_file"
mp_tcp='LISTEN 0 511 127.0.0.1:6390 0.0.0.0:* users:(("redis-server",pid=44,fd=6))' mp_udp=""
out=$(mp_run)
check "Valkey takes no TCP port, so another program on 6390 is none of the meetings' business" "0" "$?"
mp_tcp="" mp_udp='UNCONN 0 0 127.0.0.1:5070 0.0.0.0:* users:(("kamailio",pid=45,fd=6))'
out=$(mp_run)
check "another program on LiveKit SIP's port stops, naming it" "1 yes" "$? $(grep -q 'UDP 5070 (kamailio)' <<<"$out" && echo yes || echo no)"
mp_tcp="" mp_udp='UNCONN 0 0 127.0.0.1:51010 0.0.0.0:* users:(("other",pid=46,fd=6))'
out=$(mp_run)
check "another program in LiveKit SIP's RTP ports (ports Linux gives outgoing sockets) warns, naming it" "0 yes" "$? $(grep -q 'other programs hold UDP 51010 (other)' <<<"$out" && echo yes || echo no)"
mp_tcp="" mp_udp=""
out=$(mp_run)
check "free dial-in ports are said" "0 yes" "$? $(grep -q 'Dial-in ports free: LiveKit SIP TCP and UDP 5070 (loopback), UDP 51000-51199' <<<"$out" && echo yes || echo no)"

# Dial-in turned off: both units, their programs and notes go
mkdir -p "$ROOT$UNIT_DIR" "$ROOT$SIP_DIR/bin" "$ROOT$VALKEY_DIR/bin"
: >"$ROOT$UNIT_DIR/$SIP_UNIT"
: >"$ROOT$UNIT_DIR/$VALKEY_UNIT"
state_set sip_started x
printf 'NEOPBX_MEETINGS=on\n' >"$env_file"
# shellcheck disable=SC2329 # the stub runs inside write_bundled
systemctl() { echo "systemctl $*" >>"$work/bundled-systemctl"; }
: >"$work/bundled-systemctl"
write_bundled >/dev/null
unset -f systemctl
check "dial-in off removes both units, their programs and notes" "no no no no " \
	"$([ -e "$ROOT$UNIT_DIR/$SIP_UNIT" ] && echo yes || echo no) $([ -e "$ROOT$UNIT_DIR/$VALKEY_UNIT" ] && echo yes || echo no) $([ -e "$ROOT$SIP_DIR" ] && echo yes || echo no) $([ -e "$ROOT$VALKEY_DIR" ] && echo yes || echo no) $(state_get sip_started)"
check "and stops them first" 2 "$(grep -c 'disable --now neopbx-\(livekit-sip\|valkey\).service' "$work/bundled-systemctl")"
check "stop, start and uninstall name both units" "yes yes" \
	"$(grep -q 'SIP_UNIT.*LIVEKIT_UNIT.*VALKEY_UNIT' <<<"$(declare -f cmd_stop)" && echo yes || echo no) $(grep -q 'SIP_UNIT.*LIVEKIT_UNIT.*VALKEY_UNIT' <<<"$(declare -f cmd_uninstall)" && echo yes || echo no)"
printf '%s\n' "$kept_env" >"$env_file"

# The count of live meetings
# shellcheck disable=SC2329 # the stub runs inside meetings_live
runuser() { echo " 3 "; }
check "the count of live meetings" 3 "$(meetings_live)"
# shellcheck disable=SC2329
runuser() { return 1; }
check "a count that fails says unknown in status" unknown "$(meetings_live || echo unknown)"
# shellcheck disable=SC2329
runuser() { echo "Error"; }
check "an answer that is no number is no count" unknown "$(meetings_live || echo unknown)"
unset -f runuser
printf '%s\n' "$kept_env" >"$env_file"
# --- The first-run setup's code (#135) ---

# The test runs without root: its own account stands in for the server's,
# and the folders are not root's, so the server's account writes the code
aslog=$work/as-server.log
as_server() { echo "$1" >>"$aslog"; "$@"; }
: >"$aslog"
printf 'NEOPBX_SETUP_CODE_FILE=/etc/neopbx/setup-code\n' >"$env_file"
chmod 0700 "$ROOT/etc/neopbx"
make_setup_code
code=$(cat "$ROOT/etc/neopbx/setup-code")
check "the setup code is 8 letters and digits in two groups" yes \
	"$(grep -qxE '[ACDEFGHJKMNPQRTUVWXY34679]{4}-[ACDEFGHJKMNPQRTUVWXY34679]{4}' <<<"$code" && echo yes)"
check "in a folder root does not own the server's account writes the code, 0600" "sh 600" \
	"$(sort -u "$aslog" | xargs) $(stat -c %a "$ROOT/etc/neopbx/setup-code")"
check "the code's folder keeps its mode" 700 "$(stat -c %a "$ROOT/etc/neopbx")"
chmod 0755 "$ROOT/etc/neopbx"
make_setup_code
check "a second run keeps the code" "$code" "$(cat "$ROOT/etc/neopbx/setup-code")"
check "setup_code_ready sees it" yes "$(setup_code_ready && echo yes)"
drop_setup_code
check "the code goes once the owner exists" no "$([ -e "$ROOT/etc/neopbx/setup-code" ] && echo yes || echo no)"
printf '# NEOPBX_SETUP_CODE_FILE=/etc/neopbx/setup-code\n' >"$env_file"
check "without the setting there is no code" "failed no" \
	"$(make_setup_code && echo made || echo failed) $(setup_code_ready && echo yes || echo no)"

# What the running server says decides the warning, not the settings file
printf 'NEOPBX_SETUP_CODE_FILE=/etc/neopbx/setup-code\n' >"$env_file"
state_answer=
api() { printf '%s' "$state_answer"; }
state_answer='{"data":{"setup_needed":true,"setup_code_required":false}}'
out=$(warn_setup_open 2>&1)
check "a server that asks for no code gets the old warning and no code" "yes no" \
	"$(grep -q 'whoever reaches port' <<<"$out" && echo yes || echo no) $([ -e "$ROOT/etc/neopbx/setup-code" ] && echo yes || echo no)"
state_answer='{"data":{"setup_needed":true,"setup_code_required":true}}'
out=$(warn_setup_open 2>&1)
check "a server that asks for the code gets one, and the warning names it" "yes yes" \
	"$(grep -q 'sudo cat /etc/neopbx/setup-code' <<<"$out" && echo yes || echo no) $([ -s "$ROOT/etc/neopbx/setup-code" ] && echo yes || echo no)"
state_answer='{"data":{"setup_needed":false,"setup_code_required":true}}'
warn_setup_open >/dev/null 2>&1
check "the code goes once the owner was made on the page" no "$([ -e "$ROOT/etc/neopbx/setup-code" ] && echo yes || echo no)"
unset -f api
# A refused setup says where the code is and how to finish
curl() {
	case "$*" in
	*/api/auth/state*) printf '{"data":{"setup_needed":true,"csrf_token":"t"}}' ;;
	*) return 22 ;;
	esac
}
make_setup_code
out=$( (make_owner) 2>&1)
check "a refused setup names the code's file" yes "$(grep -q "with the setup code: sudo cat /etc/neopbx/setup-code" <<<"$out" && echo yes || echo no)"
unset -f curl


# --- A command that fails where no check expects it (set -e) ---

# fault_run SCRIPT BODY: BODY under the script's own settings and trap
# shellcheck disable=SC2016 # the bodies run in that shell
fault_run() {
	bash -c 'set -Eeuo pipefail; . "$1"; trap_faults; eval "$2"' _ "$1" "$2" 2>&1
}
for script in "$install/neopbx.sh" "$install/neopbx-docker.sh" "$install/install.sh"; do
	# shellcheck disable=SC2016
	out=$(fault_run "$script" 'probe() { local x; x=$(false); echo "$x"; }; probe')
	rc=$?
	# shellcheck disable=SC2016 # the text the script prints
	check "$(basename "$script"): an unexpected failure says the line and that the installer is at fault" "1 yes" \
		"$rc $(grep -q 'stopped at line [0-9]*: x=$(false) failed' <<<"$out" && grep -q 'This is a fault in the installer, not in your system' <<<"$out" && echo yes || echo no)"
	# shellcheck disable=SC2016
	out=$(fault_run "$script" 'told() { die "a reason"; }; x=$(told)')
	rc=$?
	check "$(basename "$script"): an error the script told inside \$(...) gets no fault report on top" "1 yes no" \
		"$rc $(grep -q 'ERROR: a reason' <<<"$out" && echo yes || echo no) $(grep -q 'fault in the installer' <<<"$out" && echo yes || echo no)"
	# A name in the temporary folder that somebody made first
	told=$work/told
	rm -rf "$told"
	mkdir -p "$told"
	echo kept >"$work/theirs"
	# shellcheck disable=SC2016
	out=$(TMPDIR=$told fault_run "$script" 'ln -s "$TMPDIR/../theirs" "$TMPDIR/neopbx-told.$$"
		told() { die "a reason"; }; x=$(told)')
	check "$(basename "$script"): an error follows no link in the temporary folder and leaves no file there" "kept 1" \
		"$(cat "$work/theirs") $(find "$told" -mindepth 1 | wc -l)"
	rm -rf "$told"
	mkdir -p "$told"
	# shellcheck disable=SC2016
	out=$(TMPDIR=$told fault_run "$script" ': >"$TMPDIR/neopbx-told.$$"; probe() { local x; x=$(false); echo "$x"; }; probe')
	check "$(basename "$script"): a file somebody left there hides no fault report" yes \
		"$(grep -q 'This is a fault in the installer' <<<"$out" && echo yes || echo no)"
done

# --- The data folders and the database's copy, as root ---

# as_root COMMAND...: with root's rights; CI's runners have sudo without a password
as_root() {
	if [ "$(id -u)" = 0 ]; then "$@"; else sudo -n "$@"; fi
}

# folders_run BODY: BODY as root, with the manager's functions, on a scratch folder as / with the
# folders made for two accounts every system has; "theirs" is a folder of root's outside of them
folders_run() {
	# shellcheck disable=SC2016 # the body runs in that shell
	as_root bash -c '. "$1"; set +e
		top=$(mktemp -d) && trap "rm -rf \"$top\"" EXIT
		chmod 0755 "$top"
		ROOT=$top/root SERVER_USER=daemon ASTERISK_USER=games
		mkdir -p "$ROOT" "$top/theirs"
		chmod 0755 "$top/theirs"
		make_folders >/dev/null || exit 1
		rights() { stat -c "%U:%G %a" "$@" | paste -sd" "; }
		eval "$2"' _ "$install/neopbx.sh" "$1" 2>&1
}
if as_root true 2>/dev/null; then
	# shellcheck disable=SC2016 # the bodies run in that shell
	check "the folders get their owners and rights" "daemon:daemon 700 daemon:games 2750 root:root 755 games:games 2770 games:games 750" \
		"$(folders_run 'rights "$ROOT$DATA" "$ROOT$MEDIA" "$ROOT$SOUNDS" "$ROOT$AST_SPOOL/fax" "$ROOT$AST_SPOOL/recording"')"
	# shellcheck disable=SC2016
	check "a folder from a restored backup gets them again, with what it holds" "daemon:games 2750 daemon:games 644" \
		"$(folders_run 'm=$ROOT$MEDIA; touch "$m/f"; chown -R 0:0 "$m"; chmod 0644 "$m/f"; chmod 0700 "$m"; make_folders >/dev/null; rights "$m" "$m/f"')"
	for inside in fax recording; do
		# shellcheck disable=SC2016
		check "$inside as a link changes nothing outside the folders" "refused root:root 755" \
			"$(folders_run 'f=$ROOT$AST_SPOOL/'"$inside"'; rm -r "$f"; ln -s "$top/theirs" "$f"
				(make_folders) >/dev/null 2>&1 || printf "refused "; rights "$top/theirs"')"
	done
	# shellcheck disable=SC2016
	check "the copy of the database holds only what the server's account may read" "kept refused none" \
		"$(folders_run 'opens() { echo yes; }; sqlite_db() { echo "$DATA/neopbx.db"; }; copies() { cat "$ROOT$DATA/before-update/neopbx.db" 2>/dev/null || echo none; }
			db=$ROOT$DATA/neopbx.db; echo kept >"$db"; chown daemon "$db"; snapshot_db >/dev/null 2>&1; copies
			rm -r "$ROOT$DATA/before-update" "$db"; echo secret >"$top/secret"; chmod 0600 "$top/secret"; ln -s "$top/secret" "$db"
			snapshot_db >/dev/null 2>&1 || echo refused; copies' | paste -sd" ")"
	# shellcheck disable=SC2016
	check "the look at a kept database reads only what the server's account may" kept \
		"$(folders_run 'ask_server() { :; }; known_by() { echo 5; }; listed() { cat "$dir/db"; }
			db=$ROOT$DATA/neopbx.db; echo kept >"$db"; chown daemon "$db"; echo secret >"$top/secret"; chmod 0600 "$top/secret"
			mkdir -p "$ROOT$OPT/bin"; echo >"$ROOT$OPT/bin/neopbx-server"
			as_server() { setpriv --reuid=daemon --regid=daemon --clear-groups "$@"; local e=$?; ln -sf "$top/secret" "$db"; return $e; }
			migrations_of "$db"')"
	# back_run BODY: BODY as root, after an update from 0.0.8 to 0.0.9 that kept the database;
	# "go" is the rollback, "now" the version, the database, its owner and what lies beside it
	back_run() {
		# shellcheck disable=SC2016 # the body runs in that shell
		folders_run "$(declare -f fake_server)"'
			D=$ROOT$DATA B=$ROOT$OPT/bin/neopbx-server units=$top/units
			mkdir -p "$ROOT$OPT/bin" "$D/before-update"
			fake_server "$B" 0.0.9; fake_server "$B.prev" 0.0.8
			echo new >"$D/neopbx.db"; echo old >"$D/before-update/neopbx.db"
			printf "{\n  \"from\": \"0.0.8\",\n  \"to\": \"0.0.9\",\n  \"at\": \"2026-12-24T12:00:00Z\"\n}\n" >"$D/before-update/.version.json"
			chown -R daemon:daemon "$D/neopbx.db" "$D/before-update"
			: >"$units"
			sqlite_db() { echo "$DATA/neopbx.db"; }
			need_systemd() { :; }; need_installed() { :; }; wait_link() { :; }; renew_keeper() { :; }; restarts() { echo 0; }
			wait_server() { return 0; }
			systemctl() { case "$1" in show | is-active) ;; *) echo "$1" >>"$units" ;; esac; }
			go() { (WITH_DATABASE=true ASSUME_YES=true; "${1:-cmd_rollback}") </dev/null >/dev/null 2>&1; }
			now() { echo "$(binary_version "$B") $(cat "$D/neopbx.db") $(stat -c %U "$D/neopbx.db") $(cd "$D" && ls -d neopbx.db.* before-update 2>/dev/null | xargs)"; }
			'"$1"
	}
	for room in "" 'free_bytes() { echo 1000; }; '; do
		# shellcheck disable=SC2016
		check "a rollback puts the kept database back as the server's own [$room]" "0.0.8 old daemon " "$(back_run "$room"'go; now')"
		# shellcheck disable=SC2016
		check "and one whose server does not come up puts everything back [$room]" "0.0.9 new daemon before-update old daemon" \
			"$(back_run "$room"'wait_server() { [ "$(cat "$D/neopbx.db")" = new ]; }; go; echo "$(now) $(cat "$D/before-update/neopbx.db") $(stat -c %U "$D/before-update/neopbx.db")"')"
		for run in cmd_rollback rollback_server; do
			# shellcheck disable=SC2016
			check "$run with the database as a link changes nothing outside the folder [$room]" "outside root:root 644 1 0.0.9" \
				"$(back_run "$room"'o=$top/theirs/neopbx.db; echo outside >"$o"; ln -sf "$o" "$D/neopbx.db"; SNAPSHOT_MADE=true; go '"$run"'
					echo "$(cat "$o") $(rights "$o") $(ls "$top/theirs" | wc -l) $(binary_version "$B")"')"
		done
	done
	# shellcheck disable=SC2016
	check "with the database as a link the rollback ends before the server stops" 0 \
		"$(back_run 'o=$top/theirs/neopbx.db; echo outside >"$o"; ln -sf "$o" "$D/neopbx.db"; go; wc -l <"$units"')"
	# shellcheck disable=SC2016
	check "and says what helps, for a link and for a full disk" "1 0 0 1" \
		"$(back_run 'said() { (WITH_DATABASE=true ASSUME_YES=true; cmd_rollback) </dev/null 2>&1; }
			count() { echo "$(grep -c "a file of the server.s own" <<<"$1") $(grep -c "Free some disk space" <<<"$1")"; }
			free_bytes() { echo 1000; }; same_disk() { return 1; }; full=$(said)
			o=$top/theirs/neopbx.db; echo outside >"$o"; ln -sf "$o" "$D/neopbx.db"; link=$(said)
			echo "$(count "$link") $(count "$full")"')"
	# shellcheck disable=SC2016
	check "a kept copy of root's ends the rollback before the server stops, and the command it names helps" "1 0 0.0.9 new daemon before-update 0.0.8 old daemon " \
		"$(back_run 'chown -R 0:0 "$D/before-update"; chmod 0600 "$D/before-update/neopbx.db"
			out=$( (WITH_DATABASE=true ASSUME_YES=true; cmd_rollback) </dev/null 2>&1)
			printf "%s %s %s " "$(grep -c "sudo chown -hR $SERVER_USER:$SERVER_USER $DATA/before-update" <<<"$out")" "$(wc -l <"$units")" "$(now)"
			chown -hR daemon:daemon "$D/before-update"; go; now')"
	# shellcheck disable=SC2016
	check "--undo takes the set-aside database back as the server's own" "0.0.9 newest daemon 1" \
		"$(back_run 'f=$D/neopbx.db.before-rollback-20261224T210000Z-0.0.9; echo newest >"$f"; chown daemon "$f"; rm -r "$D/before-update"
			opener() { echo now; }; UNDO=true; go; echo "$(binary_version "$B") $(cat "$D/neopbx.db") $(stat -c %U "$D/neopbx.db") $(ls "$D"/neopbx.db.before-rollback-*.undone | wc -l)"')"
	# shellcheck disable=SC2016
	check "a data folder that is still root's stops no update" "0 daemon:daemon 700" \
		"$(back_run 'chown -R 0:0 "$D"; mv "$D/before-update" "$D/before-update.old"; (set -e; put_right) >/dev/null 2>&1; printf "%s " $?; make_folders >/dev/null; rights "$D"')"
else
	printf 'skip the data folders: no root here\n'
fi

# --- The audio ports against the call limits (#1815) ---

ap_bin=$(at "$OPT/bin/neopbx-server")
mkdir -p "$(dirname "$ap_bin")"
[ -e "$ap_bin" ] || { printf '#!/bin/sh\n' >"$ap_bin" && chmod +x "$ap_bin" && ap_made=1; }
# shellcheck disable=SC2329 # the stub runs inside audio_ports_note
runuser() { case "$*" in *" audio-ports") printf 'carried=5\nlimits=30\n' ;; *) return 1 ;; esac; }
out=$(audio_ports_note 2>&1)
check "a range too small names both numbers" "1 1" \
	"$(grep -c 'carry 5 calls at once' <<<"$out") $(grep -c '(30)' <<<"$out")"
# shellcheck disable=SC2329
runuser() { printf 'carried=2500\nlimits=30\n'; }
check "a range that carries the limits says nothing" "" "$(audio_ports_note 2>&1)"
# shellcheck disable=SC2329
runuser() { return 1; }
check "a server without the command says nothing" "" "$(audio_ports_note 2>&1)"
unset -f runuser
[ -z "${ap_made:-}" ] || rm -f "$ap_bin"
check "update and status say it" "2" "$(declare -f cmd_update cmd_status | grep -c '^ *audio_ports_note;\?$')"
check "install says it" "1" "$(declare -f cmd_install | grep -c '^ *audio_ports_note;\?$')"

# --- An update of a 1.0.0 install takes the registry path after the rename ---

# 1.0.0's copy in /opt/neopbx downloads from ghcr.io/neodeskapp, which
# answers 403 since the organisation's rename. The release's neopbx.sh,
# run for the update, puts itself in its place.
mkdir -p "$(at "$OPT")"
sed 's|neo-stk/|neodeskapp/|g' "$SCRIPT_PATH" >"$(at "$OPT/neopbx.sh")"
copy_self
check "the update's neopbx.sh replaces the one of 1.0.0 in /opt/neopbx" "yes" \
	"$(cmp -s "$SCRIPT_PATH" "$(at "$OPT/neopbx.sh")" && ! grep -q 'neodeskapp/' "$(at "$OPT/neopbx.sh")" && echo yes)"
# After an update from the console the update service does the same
# (neopbx-server/updater/manager.go): it finds the script beside bin/ and
# reads its version from this one line
check "the server finds the manager's version in its one VERSION line" 1 \
	"$(grep -cE '^VERSION="[0-9][^"]*"$' "$(at "$OPT/neopbx.sh")")"
check "the update service runs the binary in bin/ beside the manager" yes \
	"$(grep -q "^ExecStart=$OPT/bin/neopbx-server update install --request " <<<"$(update_service_unit)" && echo yes)"

# --- wait_link with Asterisk off (standby server) ---
rm -f "$work/wl.sleeps"
wl_out=$(
	# shellcheck disable=SC2329
	api() { echo '{"data":{"status":"ok","asterisk":"off"}}'; }
	# shellcheck disable=SC2329
	sleep() { echo s >>"$work/wl.sleeps"; }
	wait_link 2>&1
)
wl_sleeps=0
[ -f "$work/wl.sleeps" ] && wl_sleeps=$(wc -l <"$work/wl.sleeps")
check "wait_link returns at once when Asterisk is off on a standby server" "0 0 1" \
	"$wl_sleeps $(grep -c 'WARNING:' <<<"$wl_out") $(grep -c 'Asterisk is off' <<<"$wl_out")"
rm -f "$work/wl.sleeps"

if [ "$failures" -gt 0 ]; then
	printf '\n%d failed\n' "$failures"
	exit 1
fi
printf '\nAll passed.\n'
