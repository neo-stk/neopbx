#!/bin/bash
#
# Tests of the installer's and the manager's functions that need no Docker
# and no root: the settings file, the version check, the system check, the
# update's plan for Asterisk, the arguments, and the refusal to install a
# release. Runs in a second; CI runs it on every pull request.
#
#   install/test/unit.sh

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
install=$(cd "$here/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0

# The functions only: both scripts run main only when started directly
# shellcheck source=install/neopbx-docker.sh
. "$install/neopbx-docker.sh"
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

# --- The settings file ---

DIR=$work/opt
mkdir -p "$DIR"
# The server's container mounts .env read-only for its backups, so its
# group reads it (#254); the test cannot chgrp, so it notes the call
chgrp() { echo "$1" >>"$work/chgrp.log"; }
write_env >/dev/null
check "a new settings file has the template's content" "$(env_template)" "$(cat "$DIR/.env")"
check "a new settings file is not readable by others" 640 "$(stat -c %a "$DIR/.env")"
check "the server's group reads it" 5061 "$(cat "$work/chgrp.log")"
chmod 0604 "$DIR/.env"
write_env >/dev/null
check "an update gives an existing file to the server's group and takes others' rights" "640 5061 5061" \
	"$(stat -c %a "$DIR/.env") $(xargs <"$work/chgrp.log")"
unset -f chgrp
check "env_get reads a set key" 3376 "$(env_get NEOPBX_PORT)"
check "env_get takes the default for a commented-out key" fallback "$(env_get NEOPBX_EXTERNAL_ADDRESS fallback)"

# An existing file keeps its values and lines; only missing keys are added
cat >"$DIR/.env" <<'EOF'
# mine
NEOPBX_PORT="4000"
NEOPBX_SIP_PORT=5070
# NEOPBX_SIP_TLS_PORT=5071
NEOPBX_EXTERNAL_ADDRESS=pbx.example.net
NEOPBX_EXTERNAL_ADDRESS='pbx2.example.net'
EOF
before=$(cat "$DIR/.env")
write_env >/dev/null
after=$(cat "$DIR/.env")
check "an existing file keeps every line it had" "$before" "$(head -n "$(wc -l <<<"$before")" <<<"$after")"
check "the keys it lacks are added once" \
	"SERVER_IMAGE SERVER_TAG ASTERISK_IMAGE ASTERISK_TAG DATA_ROOT NEOPBX_SETUP_CODE_FILE NEOPBX_HTTPS NEOPBX_HTTPS_PORT NEOPBX_HTTP_PORT NEOPBX_PUBLIC_HOST NEOPBX_PLAIN_HOST NEOPBX_PROVISIONING_PORT NEOPBX_PROVISIONING_HTTP_PORT NEOPBX_CERT_SOURCE NEOPBX_ACME_DIRECTORY NEOPBX_ACME_EMAIL NEOPBX_RTP_PORT_START NEOPBX_RTP_PORT_END NEOPBX_LOCAL_NETWORKS NEOPBX_TRUST_PROXY NEOPBX_TIMEZONE NEOPBX_LOG_LEVEL NEOPBX_MEETINGS COMPOSE_PROFILES NEOPBX_MEETINGS_RTC_PORT_START NEOPBX_MEETINGS_RTC_PORT_END NEOPBX_MEETINGS_RTC_TCP_PORT NEOPBX_MEETINGS_NODE_IP NEOPBX_MEETINGS_DIAL_IN NEOPBX_MEETINGS_RECORDING" \
	"$(tail -n +"$(($(wc -l <<<"$before") + 1))" <<<"$after" | sed -n 's/^#\{0,1\} \{0,1\}\([A-Z][A-Z0-9_]*\)=.*/\1/p' | xargs)"
check "an added key is commented out, also one the template sets" "# NEOPBX_RTP_PORT_START=10082 # NEOPBX_TRUST_PROXY=off" \
	"$(grep -E '^# (NEOPBX_RTP_PORT_START|NEOPBX_TRUST_PROXY)=' "$DIR/.env" | xargs)"
# The host's addresses, the first on its own network
hostname() { [ "$1" = -I ] && echo "192.168.1.20 10.8.0.1"; }
check "an update leaves an install from before HTTPS on plain HTTP, at the LAN address" "off http://192.168.1.20:4000/" \
	"$(https_on && echo on || echo off) $(console_url)"
check "a commented-out key counts as present" 1 "$(grep -c 'NEOPBX_SIP_TLS_PORT' "$DIR/.env")"
write_env >/dev/null
check "a second run adds nothing" "$after" "$(cat "$DIR/.env")"
check "env_get strips double quotes" 4000 "$(env_get NEOPBX_PORT)"
check "env_get takes the last line and strips single quotes" pbx2.example.net "$(env_get NEOPBX_EXTERNAL_ADDRESS)"

# A key set with export is the admin's: an update reads it and adds no
# second line for it (#208)
printf 'export NEOPBX_SIP_PORT=5070\n' >"$DIR/.env"
write_env >/dev/null
check "an update keeps a key set with export and adds no line for it" "1 5070" \
	"$(grep -c 'NEOPBX_SIP_PORT=' "$DIR/.env") $(env_get NEOPBX_SIP_PORT)"

# The audio ports leave out 10080, which browsers never send to (#1201)
kept_env=$(cat "$DIR/.env")
check "a new settings file starts the audio ports above 10080" "10082 10999" \
	"$(env_template | sed -n 's/^NEOPBX_RTP_PORT_\(START\|END\)=//p' | xargs)"
printf 'NEOPBX_RTP_PORT_START=10000\nNEOPBX_RTP_PORT_END="10999"\n' >"$DIR/.env"
write_env >/dev/null
check "an update moves the old default range to 10082-10999" "10082 10999" \
	"$(env_get NEOPBX_RTP_PORT_START) $(env_get NEOPBX_RTP_PORT_END)"
printf 'NEOPBX_RTP_PORT_START=10000\nNEOPBX_RTP_PORT_END=20000\n' >"$DIR/.env"
write_env >/dev/null
check "an update keeps a range set by hand" "10000 20000" \
	"$(env_get NEOPBX_RTP_PORT_START) $(env_get NEOPBX_RTP_PORT_END)"
out=$( (check_rtp_range update) 2>&1)
check "an update warns about a range that holds 10080" "0 yes" \
	"$? $(grep -q 'browsers never send to' <<<"$out" && echo yes || echo no)"
out=$( (check_rtp_range install) 2>&1)
check "an install refuses a range that holds 10080" "1 yes" \
	"$? $(grep -q 'Browsers never send to port 10080: start the range above it.' <<<"$out" && echo yes || echo no)"
printf 'NEOPBX_RTP_PORT_START=10082\nNEOPBX_RTP_PORT_END=10999\n' >"$DIR/.env"
out=$( (check_rtp_range install) 2>&1)
check "an install takes a range above 10080 without a word" "0 " "$? $out"

# A SIP port below 1024, which Asterisk without capabilities cannot take (#218)
printf 'NEOPBX_SIP_PORT=506\n' >"$DIR/.env"
out=$( (check_sip_ports) 2>&1)
check "a SIP port below 1024 is refused and named, with the way out" "1 yes yes" \
	"$? $(grep -q 'NEOPBX_SIP_PORT=506 is below 1024' <<<"$out" && echo yes || echo no) $(grep -q 'from 1024 up' <<<"$out" && echo yes || echo no)"
printf 'NEOPBX_SIP_TLS_PORT=443\n' >"$DIR/.env"
out=$( (check_sip_ports) 2>&1)
check "a SIP over TLS port below 1024 is refused" "1 yes" "$? $(grep -q 'NEOPBX_SIP_TLS_PORT=443' <<<"$out" && echo yes || echo no)"
printf 'NEOPBX_SIP_PORT=5070\nNEOPBX_SIP_TLS_PORT=1024\n' >"$DIR/.env"
out=$( (check_sip_ports) 2>&1)
check "ports from 1024 up pass without a word" "0 " "$? $out"
printf '%s\n' "$kept_env" >"$DIR/.env"
check "every template key is a server setting or a compose variable" "" \
	"$(env_keys | grep -v -E '^(NEOPBX_[A-Z0-9_]+|SERVER_IMAGE|SERVER_TAG|ASTERISK_IMAGE|ASTERISK_TAG|DATA_ROOT|COMPOSE_PROFILES)$')"

# Every NEOPBX_ name the install uses is a documented server setting (P16)
settings=$(sed -n 's|^//[[:space:]]*\(NEOPBX_[A-Z0-9_]*\).*|\1|p' "$install/../neopbx-server/console/config/doc.go" | sort -u)
used=$(cat "$install"/*.sh "$install"/compose.yml "$install"/../docker/entrypoint.sh "$install"/../docker/healthcheck.sh "$install"/../docker/Dockerfile |
	grep -o 'NEOPBX_[A-Z0-9_]*' | sort -u)
check "the config package documents settings" yes "$([ "$(wc -l <<<"$settings")" -gt 40 ] && echo yes || echo no)"
check "every NEOPBX_ name the install uses is a server setting" "" "$(comm -13 <(printf '%s\n' "$settings") <(printf '%s\n' "$used") | xargs)"

check "data_root is under the install folder by default" "$DIR/data" "$(data_root)"
echo 'DATA_ROOT=/srv/pbx' >>"$DIR/.env"
check "data_root takes an absolute DATA_ROOT" /srv/pbx "$(data_root)"

# --- The meetings fence goes with the profile meetings-dial-in (#2407) ---

kept_env=$(cat "$DIR/.env")
for c in "meetings,meetings-dial-in yes" "meetings, meetings-dial-in yes" "meetings-dial-in yes" "meetings no" \
	"meetings-dial-in-x no" "x-meetings-dial-in no" ", no"; do
	printf 'COMPOSE_PROFILES=%s\n' "${c% *}" >"$DIR/.env"
	check "COMPOSE_PROFILES=${c% *} turns the fence ${c##* }" "${c##* }" "$(dial_in_profile && echo yes || echo no)"
done
printf '%s\n' "$kept_env" >"$DIR/.env"

# --- update --release: the release checked with the install's key ---

rel=$work/release
mkdir -p "$rel"
openssl genpkey -algorithm ed25519 -out "$work/k.pem" 2>/dev/null
openssl genpkey -algorithm ed25519 -out "$work/other.pem" 2>/dev/null
printf 'VERSION="9.9.9"\n' >"$rel/neopbx-docker.sh"
printf 'services: {}\n' >"$rel/compose.yml"
(cd "$rel" && sha256sum neopbx-docker.sh compose.yml >SHA256SUMS)
sign() { openssl pkeyutl -sign -inkey "$1" -rawin -in "$rel/SHA256SUMS" -out "$rel/SHA256SUMS.sig"; }
sign "$work/k.pem"
real_key=$RELEASE_KEY
RELEASE_KEY=$(openssl pkey -in "$work/k.pem" -pubout)
# curl -fsSL ... -o OUT URL: the file of that name from the fake release
curl() {
	local out="" url=""
	while [ $# -gt 0 ]; do
		case "$1" in -o) out=$2 && shift ;; https://*) url=$1 ;; esac
		shift
	done
	[ "${url%/*}" = "$RELEASES_URL/v9.9.9" ] && cp "$rel/${url##*/}" "$out"
}
got=$work/got
mkdir -p "$got"
out=$( (fetch_release 9.9.9 "$got") 2>&1)
check "a release signed with the install's key and matching its sums is taken" "0 yes" \
	"$? $(cmp -s "$rel/compose.yml" "$got/compose.yml" && cmp -s "$rel/neopbx-docker.sh" "$got/neopbx-docker.sh" && echo yes || echo no)"
sign "$work/other.pem"
out=$( (fetch_release 9.9.9 "$got") 2>&1)
check "a release signed with another key is refused, nothing changed" "1 yes" \
	"$? $(grep -q 'does not check with the release key of this install. Nothing was changed.' <<<"$out" && echo yes || echo no)"
sign "$work/k.pem"
printf 'services: {x: 1}\n' >"$rel/compose.yml"
out=$( (fetch_release 9.9.9 "$got") 2>&1)
check "a release file that does not match its signed sum is refused" "1 yes" \
	"$? $(grep -q 'compose.yml of the release 9.9.9 does not match its signed checksum' <<<"$out" && echo yes || echo no)"
# Another release's files, signed rightly, under the asked version's name
printf 'services: {}\n' >"$rel/compose.yml"
printf 'VERSION="9.9.7"\n' >"$rel/neopbx-docker.sh"
(cd "$rel" && sha256sum neopbx-docker.sh compose.yml >SHA256SUMS)
sign "$work/k.pem"
out=$( (fetch_release 9.9.9 "$got") 2>&1)
check "a rightly signed release of another version under the asked one's name is refused" "1 yes" \
	"$? $(grep -q 'The files at v9.9.9 are those of another release. Nothing was changed.' <<<"$out" && echo yes || echo no)"
out=$( (fetch_release 9.9.8 "$got") 2>&1)
check "a release that is not there is refused" "1 yes" "$? $(grep -q 'could not be downloaded' <<<"$out" && echo yes || echo no)"
# update --release: the release's manager runs, its status is the update's, and
# its folder goes, also when the release is refused. Its folder stays as long as
# it runs, also when the script that started it is told to end.
cat >"$rel/neopbx-docker.sh" <<EOF
VERSION="9.9.9"
kill -TERM "\$PPID"
sleep 0.3
[ -e "\$0" ] || echo "without its folder"
echo "manager \$*"
exit 7
EOF
(cd "$rel" && sha256sum neopbx-docker.sh compose.yml >SHA256SUMS)
sign "$work/k.pem"
mkdir -p "$work/tmp"
release_to() { (export TMPDIR=$work/tmp; RELEASE=$1; ARGS=(update --release "$1" --yes); update_to_release) >"$work/ran" 2>/dev/null; }
release_to 9.9.9
check "an update to a release runs its manager and leaves no folder" "7 manager update --yes --pull --dir $DIR 0" \
	"$? $(sed -n '/^without/p; /^manager/p' "$work/ran") $(find "$work/tmp" -mindepth 1 | wc -l)"
release_to 9.9.8
check "a refused release leaves no folder either" "1 0" "$? $(find "$work/tmp" -mindepth 1 | wc -l)"
# install.sh --release the same
installer_to() {
	(
		export TMPDIR=$work/tmp
		key=$RELEASE_KEY
		# shellcheck source=install/install.sh
		. "$install/install.sh"
		RELEASE_KEY=$key RELEASE=$1
		install_release
		run_manager "$SCRIPT_DIR/neopbx-docker.sh" update "${PASS[@]}"
	) >"$work/ran" 2>/dev/null
}
installer_to 9.9.9
check "install.sh --release runs the release's manager and leaves no folder" "7 manager update --pull 0" \
	"$? $(sed -n '/^without/p; /^manager/p' "$work/ran") $(find "$work/tmp" -mindepth 1 | wc -l)"
installer_to 9.9.8
check "install.sh leaves no folder of a refused release either" "1 0" "$? $(find "$work/tmp" -mindepth 1 | wc -l)"
unset -f curl
RELEASE_KEY=$real_key
for c in "1.0.0-rc.1 1.0.0 yes" "1.0.0 1.0.0-rc.1 no" "1.0.0-rc.9 1.0.0-rc.10 yes" \
	"1.0.0-rc.1.dev.2 1.0.0-rc.1.dev.10 yes" "1.0.0-rc.1 1.0.0-rc.1.dev.1 yes" "1.0.1 1.0.0 no" "1.0.0 1.0.0 no" "0.0.669 1.0.0-rc.1 yes"; do
	read -r va vb want <<<"$c"
	check "$va is older than $vb: $want" "$want" "$(version_older "$va" "$vb" && echo yes || echo no)"
done
check "update --release takes a version only" "1" "$( (parse_args update --release '1.0.0;id') >/dev/null 2>&1; echo $?)"

# --- An update and the meetings' containers (#2449) ---

# LiveKit runs from an older configuration, Valkey from the current one,
# and Egress's profile is off while its container is still there
real_fns=$(declare -f compose running meetings_live)
compose() {
	case "$*" in
	"config --services") printf 'server\nasterisk\nvalkey\nlivekit\n' ;;
	"config --hash livekit") echo "livekit new" ;;
	"config --hash valkey") echo "valkey same" ;;
	esac
}
docker() {
	case "$*" in
	*config-hash*neopbx-livekit) echo old ;;
	*config-hash*neopbx-valkey) echo same ;;
	"inspect neopbx-egress") return 0 ;;
	*) return 1 ;;
	esac
}
running() { return 0; }
meetings_live() { [ -n "$stub_live" ] && echo "$stub_live"; }
meetings_plan
check "the plan makes LiveKit again and removes Egress, whose profile is off" "livekit|neopbx-egress" "${MEETINGS_UP[*]}|${MEETINGS_GONE[*]}"
stub_live=2 FORCE=false
out=$( (check_meetings_update) 2>&1)
check "with 2 meetings live the update stops before a container changes, naming them and --force" "1 yes" \
	"$? $(grep -q 'replaces livekit egress, but 2 meeting(s) are live, so nothing changed' <<<"$out" && grep -q 'update --force' <<<"$out" && echo yes || echo no)"
stub_live=""
out=$( (check_meetings_update) 2>&1)
check "when the server does not say how many are live it stops too" "1" "$?"
stub_live=0
out=$( (check_meetings_update) 2>&1)
check "with none live it goes ahead" "0" "$?"
stub_live=2 FORCE=true
out=$( (check_meetings_update) 2>&1)
check "with --force it goes ahead" "0" "$?"
FORCE=false
unset -f compose docker running meetings_live
eval "$real_fns"

# --- Versions ---

version_at_least 2.24.0 2.24.0
check "2.24.0 is at least 2.24.0" 0 $?
version_at_least 2.40.3 2.24.0
check "2.40.3 is at least 2.24.0" 0 $?
version_at_least 2.9.1 2.24.0
check "2.9.1 is older than 2.24.0" 1 $?
version_at_least 5.0.0 2.24.0
check "5.0.0 is at least 2.24.0" 0 $?
version_at_least 2.24.0-desktop.1 2.24.0
check "a suffix does not count" 0 $?

# --- What an update does with Asterisk ---

check "Asterisk does not run: start it" start "$(asterisk_plan new old false 0 false)"
check "same image: keep it" keep "$(asterisk_plan same same true 0 false)"
check "new image, no call up: recreate it" recreate "$(asterisk_plan new old true 0 false)"
check "new image, calls up: wait" wait "$(asterisk_plan new old true 2 false)"
check "new image, calls up, --force: recreate it" recreate "$(asterisk_plan new old true 2 true)"
check "same image, --force: hand it to compose" recreate "$(asterisk_plan same same true 0 true)"

# The same image with a configuration compose.yml changed (a new mount)
# is a change too (#259)
real_fns=$(declare -f compose docker image_of)
image_of() { echo asterisk-image; }
compose() { [ "$*" = "config --hash asterisk" ] && echo "asterisk new-hash"; }
docker() {
	case "$*" in
	"image inspect -f {{.Id}} asterisk-image") echo sha256:ast ;;
	"inspect -f {{.Image}} {{index .Config.Labels \"com.docker.compose.config-hash\"}} $ASTERISK_CONTAINER") echo "sha256:ast old-hash" ;;
	*) return 1 ;;
	esac
}
check "same image, changed configuration, no call up: recreate it" recreate \
	"$(asterisk_plan "$(asterisk_want)" "$(asterisk_have)" true 0 false)"
check "same image, changed configuration, calls up: wait" wait \
	"$(asterisk_plan "$(asterisk_want)" "$(asterisk_have)" true 1 false)"
compose() { [ "$*" = "config --hash asterisk" ] && echo "asterisk old-hash"; }
check "same image and configuration: keep it" keep \
	"$(asterisk_plan "$(asterisk_want)" "$(asterisk_have)" true 0 false)"
unset -f docker
eval "$real_fns"

# --- HTTPS ---

printf 'NEOPBX_HTTPS=on\nNEOPBX_PUBLIC_HOST=pbx.example.com\n' >"$DIR/.env"
check "the console's address with HTTPS" "https://pbx.example.com/" "$(console_url)"
printf 'NEOPBX_HTTPS_PORT=8443\n' >>"$DIR/.env"
check "the console's address with HTTPS on another port" "https://pbx.example.com:8443/" "$(console_url)"
printf 'NEOPBX_HTTPS=off\n' >>"$DIR/.env"
# Plain HTTP is for this network: never the public name or the external
# address, whose port stays closed to the internet (#155)
printf 'NEOPBX_EXTERNAL_ADDRESS=203.0.113.7\n' >>"$DIR/.env"
check "the console's address without HTTPS is the LAN address" "http://192.168.1.20:3376/" "$(console_url)"
check "and says where it can be opened from" "Plain HTTP, for this network only: keep port 3376 closed to the internet." \
	"$(console_note | xargs)"
printf 'NEOPBX_HTTPS=on\n' >>"$DIR/.env"
check "with HTTPS there is no such note" "" "$(console_note)"

# ports: check_ports while one program listens on TCP $busy_port
ports() {
	(
		ss() {
			[ "$1" = -Hltn ] && printf 'LISTEN 0 4096 0.0.0.0:%s 0.0.0.0:*\n' "$busy_port"
			true
		}
		check_ports
	) 2>&1
}
printf 'NEOPBX_HTTPS=on\n' >"$DIR/.env"
busy_port=443
check "HTTPS on: a program on 443 stops the install" yes "$(grep -q 'TCP 443' <<<"$(ports)" && echo yes || echo no)"
busy_port=80
check "HTTPS on: a program on 80 stops the install" yes "$(grep -q 'TCP 80' <<<"$(ports)" && echo yes || echo no)"
printf 'NEOPBX_HTTP_PORT=0\n' >>"$DIR/.env"
check "HTTPS on without the HTTP port: 80 may be taken" no "$(grep -q 'TCP 80' <<<"$(ports)" && echo yes || echo no)"
printf 'NEOPBX_HTTPS=off\n' >>"$DIR/.env"
busy_port=443
check "HTTPS off: 443 may be taken" no "$(grep -q 'TCP 443' <<<"$(ports)" && echo yes || echo no)"

# --- The calls Asterisk has up ---

calls() { (docker() { printf '%b' "$answer"; return "$code"; } && active_calls) 2>&1 || echo failed; }
answer='0 active calls\n0 calls processed\n' code=0
check "no call up" 0 "$(calls)"
answer='1 active call\n7 calls processed\n' code=0
check "one call up" 1 "$(calls)"
answer='12 active calls\n40 calls processed\n' code=0
check "twelve calls up" 12 "$(calls)"
answer='' code=1
check "Asterisk does not answer: unknown, not none" failed "$(calls)"
answer='Unable to connect to remote asterisk\n' code=0
check "an answer without a count: unknown, not none" failed "$(calls)"

# --- The SIP keeper at an update ---

# renew: renew_keeper with the keeper running or not ($up), holding $holds
# connections ("x" when it does not say), and the image it runs ($runs) or a
# new one; prints the compose calls and the warning
renew() {
	(
		KEEPER_WAIT=4
		running() { [ "$up" = true ]; }
		keeper_held() { [ "$holds" != x ] && echo "$holds"; }
		image_of() { echo img; }
		docker() { case "$*" in "image inspect"*) echo new ;; inspect*) echo "$runs" ;; esac; }
		compose() { echo "compose $*"; }
		sleep() { :; }
		renew_keeper
	) 2>&1 | sed 's/\x1b\[[0-9;]*m//g'
}
up=false holds=0 runs=new
check "a keeper that does not run is started" yes "$(grep -qx 'compose up -d --no-deps sip-keeper' <<<"$(renew)" && echo yes || echo no)"
up=true holds=0 runs=old
check "a keeper that holds no connection takes the new image" yes "$(grep -qx 'compose up -d --no-deps sip-keeper' <<<"$(renew)" && echo yes || echo no)"
up=true holds=2 runs=old
check "a keeper that holds calls keeps running" no "$(grep -q 'compose up' <<<"$(renew)" && echo yes || echo no)"
check "and says the next update replaces it" yes "$(grep -q 'holds 2 connection(s) of signed-in apps and web callers' <<<"$(renew)" && echo yes || echo no)"
up=true holds=x runs=old
check "a keeper that does not say what it holds keeps running" no "$(grep -q 'compose up' <<<"$(renew)" && echo yes || echo no)"
up=true holds=2 runs=new
check "a keeper with the same image and calls is left alone" "OK  The SIP keeper's image is unchanged; it keeps running" "$(renew)"

# The keeper's two slots (#2319): renew2 with slot a and b running or not
# ($run_a, $run_b), what each holds ("" when it does not answer: drained or
# stopped), the image they run ($runs), and whether a recreated keeper
# answers ($answers); prints the compose calls and what the update says
renew2() {
	(
		KEEPER_WAIT=0 KEEPER_ANSWER=0
		recreated=""
		two_keepers() { :; }
		running() { { [ "$1" = neopbx-sip-keeper ] && [ "$run_a" = true ]; } || { [ "$1" = neopbx-sip-keeper-b ] && [ "$run_b" = true ]; }; }
		keeper_held() {
			if [ "$1" = "$recreated" ]; then
				[ "$answers" = no ] || echo 0
				[ "$answers" = no ] && return 1
				return 0
			fi
			local h=$held_a
			[ "$1" = sip-keeper ] || h=$held_b
			[ -n "$h" ] && echo "$h"
		}
		keeper_drain() {
			echo "drain $1" >&2
			# A keeper from before the second slot has no drain
			[ "${drains:-yes}" = yes ] || return 1
			if [ "$1" = sip-keeper ]; then echo "$held_a"; else echo "$held_b"; fi
		}
		image_of() { echo img; }
		docker() {
			case "$*" in
			"image inspect"*) echo new ;;
			inspect*) echo "$runs" ;;
			update* | exec*) echo "docker $*" >>"$work/docker.log" ;;
			esac
		}
		compose() {
			echo "compose $*"
			case "$*" in *--force-recreate*) recreated=${*: -1} ;; esac
		}
		sleep() { :; }
		renew_keeper
	) 2>&1 | sed 's/\x1b\[[0-9;]*m//g'
}
run_a=true held_a=2 run_b=true held_b="" runs=old answers=yes
out=$(renew2)
check "calls held, the second slot drained: the second slot takes the new image" yes \
	"$(grep -qx 'compose up -d --no-deps --force-recreate sip-keeper-b' <<<"$out" && echo yes || echo no)"
check "and the keeper before is drained" yes "$(grep -q 'drain sip-keeper$' <<<"$out" && echo yes || echo no)"
check "and the keeper before is not recreated" no "$(grep -q 'force-recreate sip-keeper$' <<<"$out" && echo yes || echo no)"
check "the drained container does not come back by itself, and its slot is noted for start (review 107)" "yes sip-keeper" \
	"$(grep -qx 'docker update --restart=no neopbx-sip-keeper' "$work/docker.log" && echo yes || echo no) $(cat "$DIR/sip-keeper-drained" 2>/dev/null)"
check "the slot that gets the new image loses its drained mark first" yes \
	"$(grep -qx 'docker exec neopbx-sip-keeper rm -f /run/neopbx-sip-keeper/sock-b.drained' "$work/docker.log" && echo yes || echo no)"
rm -f "$work/docker.log"
run_a=true held_a="" run_b=true held_b=3 runs=old answers=yes
out=$(renew2)
check "the next update swaps back" yes "$(grep -qx 'compose up -d --no-deps --force-recreate sip-keeper' <<<"$out" && grep -q 'drain sip-keeper-b' <<<"$out" && echo yes || echo no)"
check "and the slot drained before is no longer noted, the other one is" sip-keeper-b "$(cat "$DIR/sip-keeper-drained" 2>/dev/null)"
rm -f "$DIR/sip-keeper-drained"

# start leaves a drained keeper slot out (review 107)
start_run() {
	(
		compose() {
			case "$*" in
			"config --services") printf '%s\n' server asterisk sip-keeper sip-keeper-b ;;
			*) echo "compose $*" ;;
			esac
		}
		start_all
	)
}
check "start with no drained slot starts everything" "compose up -d --no-recreate" "$(start_run)"
echo sip-keeper >"$DIR/sip-keeper-drained"
check "start leaves the drained slot out" "compose up -d --no-recreate server asterisk sip-keeper-b" "$(start_run)"
rm -f "$DIR/sip-keeper-drained"

# A rollback to a server image from before the second slot (review 107)
# shellcheck disable=SC2329 # the stubs run inside the functions
slots_of() { (docker() { return "$code"; }; image_keeper_slots img && echo yes || echo no); }
code=2
check "a server image from before the second slot is told apart" no "$(slots_of)"
code=1
check "and one with it" yes "$(slots_of)"
# shellcheck disable=SC2329
rollback_keepers() {
	(
		running() { [ "$1" = neopbx-sip-keeper ] || [ "$run_b" = true ]; }
		keeper_held() {
			local h=$held_a
			[ "$1" = sip-keeper ] || h=$held_b
			[ -n "$h" ] && echo "$h"
		}
		FORCE=$force
		rollback_keeper_check 0.0.600
	) 2>&1 | sed 's/\x1b\[[0-9;]*m//g'
}
touch "$DIR/compose.yml.prev"
run_b=true held_a=1 held_b=2 force=false
check "a rollback across the second slot stops while the keepers hold connections" yes \
	"$(grep -q 'knows only the SIP keeper.s first slot.*cuts the 3 connection(s)' <<<"$(rollback_keepers)" && echo yes || echo no)"
run_b=true held_a=1 held_b=2 force=true
check "with --force it says what it cuts and goes on" yes \
	"$(grep -q 'Cutting 3 connection(s)' <<<"$(rollback_keepers)" && echo yes || echo no)"
run_b=true held_a=0 held_b="" force=false
echo sip-keeper-b >"$DIR/sip-keeper-drained"
check "a drained slot that does not answer counts as none" "" "$(rollback_keepers)"
rm -f "$DIR/compose.yml.prev"
check "without the compose file from before it stops" yes \
	"$(grep -q 'compose file from before the update.*is gone' <<<"$(rollback_keepers)" && echo yes || echo no)"
echo 'old: compose' >"$DIR/compose.yml.prev"
echo 'new: compose' >"$DIR/compose.yml"
# shellcheck disable=SC2329
first_slot_out=$( (
	docker() { echo "docker $*" >>"$work/docker.log"; }
	compose() { echo "compose $*"; }
	keeper_first_slot
) 2>&1)
check "after it the first slot runs the image rolled back to, with its compose file, and the second slot goes" "yes yes old: compose no" \
	"$(grep -qx 'docker rm -f neopbx-sip-keeper-b' "$work/docker.log" && echo yes || echo no) $(grep -qx 'compose up -d --no-deps --force-recreate sip-keeper' <<<"$first_slot_out" && echo yes || echo no) $(cat "$DIR/compose.yml") $([ -e "$DIR/sip-keeper-drained" ] && echo yes || echo no)"
rm -f "$DIR/compose.yml" "$DIR/compose.yml.prev" "$work/docker.log"

# Both keeper slots of compose.yml stay idle once drained (review 107)
check "both keeper slots wait idle once drained" 2 \
	"$(grep -c '^    command: \[neopbx-server, sip-keeper.*--when-drained, idle\]$' "$install/compose.yml")"
run_a=true held_a=2 run_b=true held_b="" runs=old answers=no
out=$(renew2)
check "a new keeper that does not answer: the one before is not drained" no "$(grep -q 'drain' <<<"$out" && echo yes || echo no)"
check "and the update says the one before keeps taking connections" yes "$(grep -q 'does not answer, so the one before keeps taking' <<<"$out" && echo yes || echo no)"
run_a=true held_a=1 run_b=true held_b=2 runs=old answers=yes
out=$(renew2)
check "both hold calls: neither is recreated" no "$(grep -q 'force-recreate' <<<"$out" && echo yes || echo no)"
check "and the update says so" yes "$(grep -q 'Both SIP keepers hold connections of signed-in apps and web callers (1 and 2)' <<<"$out" && echo yes || echo no)"
run_a=true held_a=2 run_b=true held_b="" runs=new answers=yes
check "the keeper that answers runs the image already: nothing changes" "OK  The SIP keeper's image is unchanged; it keeps running" "$(renew2)"
run_a=true held_a=0 run_b=true held_b="" runs=old answers=yes
out=$(renew2)
check "a keeper that holds nothing is recreated in place" yes \
	"$(grep -qx 'compose up -d --no-deps --force-recreate sip-keeper' <<<"$out" && ! grep -q 'drain' <<<"$out" && echo yes || echo no)"
run_a=true held_a=2 run_b=true held_b=0 runs=old answers=yes drains=no
out=$(renew2)
check "a keeper from before the second slot takes no drain, and the update says so" yes \
	"$(grep -q 'did not take the drain (a release before the second slot)' <<<"$out" && echo yes || echo no)"
drains=yes
run_a=false held_a="" run_b=false held_b="" runs=new answers=yes
check "no keeper runs: both slots start" yes "$(grep -qx 'compose up -d --no-deps sip-keeper sip-keeper-b' <<<"$(renew2)" && echo yes || echo no)"

# --- An install that stops half way says how to start again ---

# half STEP: cmd_install that fails at the port check (ports) or later (images)
half() {
	local at=$1
	(
		need_root() { :; }
		need_docker() { :; }
		installed() { return 1; }
		write_env() { :; }
		check_ports() { [ "$at" != ports ] || die "ports busy"; }
		copy_files() { :; }
		make_folders() { :; }
		get_images() { die "no images"; }
		cmd_install
	) 2>&1
}
check "a failed install says how to start again" yes "$(grep -q 'uninstall --yes' <<<"$(half images)" && echo yes || echo no)"
# Without compose.yml an uninstall names the containers itself: all of them
out=$( (
	need_root() { :; }
	need_docker() { :; }
	realnet_timer_off() { :; }
	remove_docker_updater() { :; }
	# shellcheck disable=SC2329 # cmd_uninstall runs it
	docker() { [ "$1 $2" != "rm -f" ] || echo "$*" >>"$work/rm"; [ "$1" != inspect ] || echo sha256:1; }
	# shellcheck disable=SC2030,SC2034 # neopbx-docker.sh's, for this one run
	DIR=$work/gone ASSUME_YES=true PURGE=false
	mkdir -p "$DIR"
	cmd_uninstall
) 2>&1)
missed=""
while read -r c; do
	grep -qE -- " $c( |\$)" "$work/rm" || missed="$missed $c"
done < <(sed -n 's/^    container_name: //p' "$install/compose.yml")
check "an uninstall without compose.yml removes every container" "" "$missed"
check "a refused port check leaves nothing to clean up" no "$(grep -q 'uninstall --yes' <<<"$(half ports)" && echo yes || echo no)"

# --- The data folders, as root ---

# as_root COMMAND...: with root's rights; CI's runners have sudo without a password
as_root() {
	if [ "$(id -u)" = 0 ]; then "$@"; else sudo -n "$@"; fi
}

# folders_run BODY: BODY as root, with the manager's functions, in a scratch install folder
# with the data folders made; "theirs" is a folder of root's outside of it
folders_run() {
	# shellcheck disable=SC2016 # the body runs in that shell
	as_root bash -c '. "$1"; set +e
		top=$(mktemp -d) && trap "rm -rf \"$top\"" EXIT
		chmod 0755 "$top"
		DIR=$top/opt
		mkdir -p "$DIR" "$top/theirs"
		chmod 0755 "$top/theirs"
		data=$DIR/data
		make_folders || exit 1
		rights() { stat -c "%u:%g %a" "$@" | paste -sd" "; }
		eval "$2"' _ "$install/neopbx-docker.sh" "$1" 2>&1
}
if as_root true 2>/dev/null; then
	# shellcheck disable=SC2016 # the bodies run in that shell
	check "the data folders get their owners and rights" "0:5061 710 5061:5061 700 5061:5060 2750 5060:5060 750 5060:5060 750 5061:5061 750" \
		"$(folders_run 'rights "$data" "$data/neopbx" "$data/neopbx/media" "$data/asterisk/spool" "$data/asterisk/spool/recording" "$data/neopbx/updates"')"
	# shellcheck disable=SC2016
	check "a folder from a restored backup gets them again" "5060:5060 750 5061:5060 2750" \
		"$(folders_run 'r=$data/asterisk/spool/recording m=$data/neopbx/media; chown 0:0 "$r" "$m"; chmod 0700 "$r" "$m"; make_folders; rights "$r" "$m"')"
	for inside in asterisk/spool/recording neopbx/media; do
		# shellcheck disable=SC2016
		check "$inside as a link changes nothing outside the data folder" "refused 0:0 755" \
			"$(folders_run 'rm -r "$data/'"$inside"'"; ln -s "$top/theirs" "$data/'"$inside"'"
				(make_folders) >/dev/null 2>&1 || printf "refused "; rights "$top/theirs"')"
	done
	# shellcheck disable=SC2016
	check "below a folder no other account may enter they are made all the same" "5061:5061 750 5061:5060 2750 5060:5060 750" \
		"$(folders_run 'chmod 0700 "$top"; rm -r "$data"; (set -e; make_folders) >/dev/null 2>&1
			rights "$data/neopbx/updates" "$data/neopbx/media" "$data/asterisk/spool/recording"')"
else
	printf 'skip the data folders: no root here\n'
fi

# --- Arguments ---

args() { (parse_args "$@" && echo "$COMMAND|$TARGET|$IMAGES_FROM|$PULL|$FORCE|$PURGE|$ASSUME_YES") 2>&1; }
check "stop server" "stop|server||false|false|false|false" "$(COMMAND="" TARGET="" args stop server)"
check "update --images-from --force --yes" "update||/tmp/i|false|true|false|true" "$(COMMAND="" args update --images-from /tmp/i --force --yes)"
check "two commands are refused" "ERROR: Name one command, not \"install\" and \"update\"." "$(COMMAND="" args install update)"
check "a target goes with stop, start and logs only" "ERROR: \"server\" goes with logs, stop and start only." "$(COMMAND="" TARGET="" args update server)"
check "--images-from and --pull together are refused" "ERROR: Use --images-from or --pull, not both." "$(COMMAND="" IMAGES_FROM="" PULL=false args install --pull --images-from /x)"
check "an owner name the server refuses is refused" "ERROR: --owner takes 1 to 64 lower-case letters, digits, dots, dashes, underscores and @, starting with a letter or digit." \
	"$(COMMAND="" OWNER=owner args install --owner 'x","role":"y')"
# shellcheck disable=SC2031 # DIR is this run's own
check "a relative install folder becomes absolute" "$PWD/rel/opt" "$( (COMMAND="" && parse_args status --dir rel/opt/ && echo "$DIR") 2>&1)"
check "an unknown option is refused" "ERROR: Unknown argument: --nope" "$(COMMAND="" args install --nope | head -n 1)"
check "restore takes the file after it" "/tmp/b.tar|/tmp/p" "$( (COMMAND="" RESTORE_FILE="" PASSPHRASE_FILE="" && parse_args restore /tmp/b.tar --passphrase-file /tmp/p --yes && echo "$RESTORE_FILE|$PASSPHRASE_FILE") 2>&1)"
check "restore without a file is refused" "ERROR: restore needs the backup file: neopbx-docker.sh restore FILE" "$(COMMAND="" RESTORE_FILE="" args restore --yes | head -n 1)"
check "a passphrase file goes with backup and restore only" "ERROR: --passphrase-file goes with backup and restore only." "$(COMMAND="" PASSPHRASE_FILE="" args update --passphrase-file /tmp/p | head -n 1)"
check "backup takes a name" "backup|Before the update" "$( (COMMAND="" BACKUP_NAME="" && parse_args backup --name "Before the update" && echo "$COMMAND|$BACKUP_NAME") 2>&1)"
check "realnet-timer takes on, off and status" "realnet-timer|on realnet-timer|off realnet-timer|status" \
	"$(for a in on off status; do (COMMAND="" REALNET_ACTION="" && parse_args realnet-timer "$a" && printf '%s|%s\n' "$COMMAND" "$REALNET_ACTION"); done | xargs)"
check "realnet-timer without on, off or status is refused" "ERROR: realnet-timer takes on, off or status." "$(COMMAND="" REALNET_ACTION="" args realnet-timer | head -n 1)"
check "realnet-timer start is refused" "ERROR: realnet-timer takes on, off or status." "$(COMMAND="" REALNET_ACTION="" args realnet-timer start | head -n 1)"

# --- The real-network smoke test's timer ---

svc=$(realnet_service_unit /usr/bin/docker)
check "the realnet service runs the test in the server's container as its user" \
	"ExecStart=/usr/bin/docker exec -u neopbx neopbx-server neopbx-server realnet run" "$(grep '^ExecStart=' <<<"$svc")"
check "the realnet service runs once per start and needs Docker" "Type=oneshot Requires=docker.service" "$(grep -E '^(Type|Requires)=' <<<"$svc" | sort -r | xargs)"
check "the realnet timer runs every night and names its service" "OnCalendar=*-*-* 03:40:00 Unit=neopbx-realnet.service WantedBy=timers.target" \
	"$(realnet_timer_unit | grep -E '^(OnCalendar|Unit|WantedBy)=' | xargs)"
systemctl() { printf '%s\n' "$*" >>"$work/systemctl.log"; }
UNIT_DIR=$work/units
mkdir -p "$UNIT_DIR"
realnet_timer_off
check "realnet-timer off without a timer asks systemd nothing" no "$([ -s "$work/systemctl.log" ] && echo yes || echo no)"
touch "$UNIT_DIR/neopbx-realnet.timer" "$UNIT_DIR/neopbx-realnet.service"
realnet_timer_off
check "realnet-timer off disables the timer and removes both units" "disable --now neopbx-realnet.timer|daemon-reload|0" \
	"$(paste -sd '|' "$work/systemctl.log")|$(find "$UNIT_DIR" -type f | wc -l)"
unset -f systemctl
UNIT_DIR=/etc/systemd/system

# --- The installer ---

# shellcheck source=install/install.sh
. "$install/install.sh"
set +e
os() {
	printf 'ID=%s\nVERSION_ID="%s"\nPRETTY_NAME="%s"\n' "$1" "$2" "$3" >"$work/os-release"
	(check_os "$work/os-release" >/dev/null 2>&1)
	echo $?
}
check "Debian 12 is supported" 0 "$(os debian 12 'Debian GNU/Linux 12 (bookworm)')"
check "Debian 13 is supported" 0 "$(os debian 13 'Debian GNU/Linux 13 (trixie)')"
check "Ubuntu 22.04 is supported" 0 "$(os ubuntu 22.04 'Ubuntu 22.04.5 LTS')"
check "Ubuntu 24.04 is supported" 0 "$(os ubuntu 24.04 'Ubuntu 24.04.3 LTS')"
check "Debian 11 is refused" 1 "$(os debian 11 'Debian GNU/Linux 11 (bullseye)')"
check "Ubuntu 25.10 is refused" 1 "$(os ubuntu 25.10 'Ubuntu 25.10')"
check "Fedora is refused" 1 "$(os fedora 43 'Fedora Linux 43')"
ANY_OS=true
check "--any-os goes on" 0 "$(os fedora 43 'Fedora Linux 43')"

# Without a release key a release is refused, before anything else and without root
for run in "" "--release" "--release 1.0.0" "--yes"; do
	# shellcheck disable=SC2086
	out=$(RELEASE_KEY="" main $run 2>&1)
	code=$?
	check "install.sh $run refuses to install a release" "1 yes" \
		"$code $(grep -q 'has no release key yet to check a release with' <<<"$out" && echo yes || echo no)"
done
out=$(RELEASE_KEY="" main --release 1.0.0 2>&1)
check "the refusal names the release asked for" yes "$(grep -q 'cannot install 1.0.0' <<<"$out" && echo yes || echo no)"

# A release over a Docker install in --dir updates it instead (the
# release's manager runs update)
mkdir -p "$work/existing"
NATIVE=false PASS=(--dir "$work/existing")
check "an empty --dir is no install" no "$(already_installed && echo yes || echo no)"
: >"$work/existing/compose.yml"
check "a --dir with compose.yml is an install, which a release updates" yes "$(already_installed && echo yes || echo no)"
PASS=()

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
unset -f ss

# --- Old images after a healthy update (#160) ---

# The update replaced server 2 with 3 and Asterisk a with b; the SIP keeper
# still runs server 2. Server 1 and an untagged one are older.
image_of() { case "$1" in server) echo ghcr.io/x/neopbx:3 ;; asterisk) echo ghcr.io/x/ast:b ;; esac; }
docker() {
	case "$1 $2" in
	"inspect -f")
		case "${*: -1}" in
		neopbx-server) echo sha256:s3 ;;
		neopbx-asterisk) echo sha256:ab ;;
		neopbx-sip-keeper) echo sha256:s2 ;;
		esac
		;;
	"image ls")
		case "${*: -1}" in
		ghcr.io/x/neopbx) printf '%s\n' "ghcr.io/x/neopbx:3 sha256:s3" "ghcr.io/x/neopbx:2 sha256:s2" \
			"ghcr.io/x/neopbx:1 sha256:s1" "ghcr.io/x/neopbx:<none> sha256:s0" ;;
		ghcr.io/x/ast) printf '%s\n' "ghcr.io/x/ast:b sha256:ab" "ghcr.io/x/ast:a sha256:aa" ;;
		esac
		;;
	"image rm") echo "$3" >>"$work/rm.log" ;;
	esac
}
: >"$work/rm.log"
remove_old_images "$(printf '%s\n' sha256:s2 sha256:aa)" >/dev/null
check "an update removes only the images older than the ones it replaced" "ghcr.io/x/neopbx:1 sha256:s0" \
	"$(xargs <"$work/rm.log")"
: >"$work/rm.log"
remove_old_images "" >/dev/null
check "without a replaced image nothing the containers run goes" "ghcr.io/x/neopbx:1 sha256:s0 ghcr.io/x/ast:a" \
	"$(xargs <"$work/rm.log")"
# A 1.0.0 install has its images under the registry path from before the
# organisation's rename (ghcr.io/neodeskapp, 403 since): they go as the
# older ones do, but the way back's stays
docker() {
	case "$1 $2" in
	"inspect -f") echo sha256:s3 ;;
	"image ls")
		case "${*: -1}" in
		"$OLD_REGISTRY/neopbx") echo "$OLD_REGISTRY/neopbx:1.0.0 sha256:o1" ;;
		"$OLD_REGISTRY/neopbx-asterisk") echo "$OLD_REGISTRY/neopbx-asterisk:24.0.0-4b9ae9a1162c sha256:oa" ;;
		esac
		;;
	"image rm") echo "$3" >>"$work/rm.log" ;;
	esac
}
: >"$work/rm.log"
remove_old_images sha256:o1 >/dev/null
check "an update removes the old registry path's images but the way back's" "$OLD_REGISTRY/neopbx-asterisk:24.0.0-4b9ae9a1162c" \
	"$(xargs <"$work/rm.log")"
unset -f docker image_of

# --- An update of a 1.0.0 install: no registry path from before the rename stays ---

# The release's manager puts its compose.yml and itself into the install
# folder; the settings file names the images in lines of its template
DIR=$work/renamed
SCRIPT_DIR=$work/renamed-release
SCRIPT_PATH=$SCRIPT_DIR/neopbx-docker.sh
mkdir -p "$DIR" "$SCRIPT_DIR"
cp "$install/compose.yml" "$install/neopbx-docker.sh" "$SCRIPT_DIR/"
sed "s|$NEW_REGISTRY/|$OLD_REGISTRY/|g" "$install/compose.yml" >"$DIR/compose.yml"
sed "s|$NEW_REGISTRY/|$OLD_REGISTRY/|g" "$install/neopbx-docker.sh" >"$DIR/neopbx-docker.sh"
env_template | sed "s|$NEW_REGISTRY/|$OLD_REGISTRY/|g" >"$DIR/.env"
printf 'ASTERISK_IMAGE="%s/neopbx-asterisk"\n' "$OLD_REGISTRY" >>"$DIR/.env"
chgrp() { :; }
(copy_files && write_env) >/dev/null
unset -f chgrp
check "the update puts the release's manager and compose.yml in place" "yes" \
	"$(cmp -s "$DIR/neopbx-docker.sh" "$install/neopbx-docker.sh" && cmp -s "$DIR/compose.yml" "$install/compose.yml" && echo yes)"
check "after the update only the way back's compose.yml.prev names the old registry path" "compose.yml.prev" \
	"$(grep -rlF "$OLD_REGISTRY/" "$DIR" --exclude=neopbx-docker.sh | xargs -n1 basename | sort | xargs)"
check "a set image keeps its key and takes the new path" "ghcr.io/neo-stk/neopbx-asterisk" "$(env_get ASTERISK_IMAGE)"
SCRIPT_DIR=$install SCRIPT_PATH=$install/neopbx-docker.sh

# --- The first-run setup's code (#135) ---

# The data folder is the server's: its account does the file work there.
# Here the test's own account stands in for it, and the calls are noted.
aslog=$work/as-server.log
as_server() { echo "$1" >>"$aslog"; "$@"; }
: >"$aslog"
DIR=$work/setup-code
mkdir -p "$DIR" "$work/setup-data/neopbx"
printf 'DATA_ROOT=%s\nNEOPBX_SETUP_CODE_FILE=/var/lib/neopbx/setup-code\n' "$work/setup-data" >"$DIR/.env"
check "the code is in the server's data folder on the host" "$work/setup-data/neopbx/setup-code" "$(setup_code_file)"
make_setup_code
code=$(cat "$work/setup-data/neopbx/setup-code")
check "the setup code is 8 letters and digits in two groups" yes \
	"$(grep -qxE '[ACDEFGHJKMNPQRTUVWXY34679]{4}-[ACDEFGHJKMNPQRTUVWXY34679]{4}' <<<"$code" && echo yes)"
check "only the server's account reads the code" 600 "$(stat -c %a "$work/setup-data/neopbx/setup-code")"
check "the server's account wrote the code, not root" "sh test" "$(sort -u "$aslog" | xargs)"
make_setup_code
check "a second run keeps the code" "$code" "$(cat "$work/setup-data/neopbx/setup-code")"
drop_setup_code
check "the code goes once the owner exists" no "$([ -e "$work/setup-data/neopbx/setup-code" ] && echo yes || echo no)"
check "the server's account removed it" yes "$(grep -qx rm "$aslog" && echo yes || echo no)"

# What the running server says decides the warning, not .env
state_answer=
api() { printf '%s' "$state_answer"; }
state_answer='{"data":{"setup_needed":true,"setup_code_required":false}}'
out=$(warn_setup_open 2>&1)
check "a server that asks for no code gets the old warning and no code" "yes no" \
	"$(grep -q 'whoever reaches port' <<<"$out" && echo yes || echo no) $([ -e "$work/setup-data/neopbx/setup-code" ] && echo yes || echo no)"
state_answer='{"data":{"setup_needed":true,"setup_code_required":true}}'
out=$(warn_setup_open 2>&1)
check "a server that asks for the code gets one, and the warning names it" "yes yes" \
	"$(grep -q "sudo cat $work/setup-data/neopbx/setup-code" <<<"$out" && echo yes || echo no) $([ -s "$work/setup-data/neopbx/setup-code" ] && echo yes || echo no)"
state_answer='{"data":{"setup_needed":false,"setup_code_required":true}}'
warn_setup_open >/dev/null 2>&1
check "the code goes once the owner was made on the page" no "$([ -e "$work/setup-data/neopbx/setup-code" ] && echo yes || echo no)"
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
check "a refused setup names the code's file" yes "$(grep -q "with the setup code: sudo cat $work/setup-data/neopbx/setup-code" <<<"$out" && echo yes || echo no)"
unset -f curl


# An update of an older .env adds the code's setting set, the rest
# commented out
printf 'DATA_ROOT=%s\nNEOPBX_PORT=3376\n' "$work/setup-data" >"$DIR/.env"
write_env >/dev/null
check "an update adds the setup code's setting set" /var/lib/neopbx/setup-code "$(env_get NEOPBX_SETUP_CODE_FILE)"
check "and the other keys commented out" "# NEOPBX_HTTPS=on" "$(grep -E '^#? ?NEOPBX_HTTPS=' "$DIR/.env")"
printf 'DATA_ROOT=%s\nNEOPBX_SETUP_CODE_FILE=/var/lib/neopbx/codes/setup-code\n' "$work/setup-data" >"$DIR/.env"
check "a code in a folder below the data folder is not the installer's" "" "$(setup_code_file)"
printf 'DATA_ROOT=%s\nNEOPBX_SETUP_CODE_FILE=/etc/elsewhere\n' "$work/setup-data" >"$DIR/.env"
check "a code outside the data folder is not the installer's" "failed" "$(make_setup_code && echo made || echo failed)"
check "a new install's settings ask for the code" /var/lib/neopbx/setup-code \
	"$(env_template | sed -n 's/^NEOPBX_SETUP_CODE_FILE=//p')"

# --- The way back from an update (#123) ---

DIR=$work/wayback
mkdir -p "$DIR" "$work/wayback-data/neopbx/backups"
printf 'DATA_ROOT=%s\n' "$work/wayback-data" >"$DIR/.env"
backups=$work/wayback-data/neopbx/backups
rollback_set A=1 B=2
rollback_set A=3 B=
check "rollback.env takes new values and drops empty ones" "3||600" "$(rollback_get A)|$(rollback_get B)|$(stat -c %a "$DIR/rollback.env")"

out=$( (trap '' XFSZ; ulimit -f 0; rollback_set C=4) 2>&1)
check "one that cannot be written stays whole and says so" "1 A=3 yes" \
	"$? $(cat "$DIR/rollback.env") $(grep -q 'Could not write .*rollback.env' <<<"$out" && echo yes || echo no)"

# The backup before an update: the server's own backup command, without
# keys and without the groups an update does not change
# shellcheck disable=SC2329 # the stubs run inside the functions
docker() {
	echo "docker $*" >>"$work/wb.log"
	case "$1 $2" in
	"exec -u")
		: >"$backups/neopbx-20261217-120000-manual-abc123.tar"
		printf 'Wrote /var/lib/neopbx/backups/neopbx-20261217-120000-manual-abc123.tar (1234 bytes): database, asterisk_custom.\nThe backup has no keys.\n' ;;
	"inspect -f") echo sha256:ast-old ;;
	esac
}
: >"$work/wb.log"
check "the backup before an update names its file" neopbx-20261217-120000-manual-abc123.tar "$(update_backup)"
check "it asks the server for a backup without keys or the optional groups" \
	"docker exec -u neopbx neopbx-server neopbx-server backup --name Before the update --out /var/lib/neopbx/backups --leave-out recordings,voicemail,fax" \
	"$(head -n 1 "$work/wb.log")"
# A backup that is not where the way back looks for it is none
rm "$backups"/neopbx-*.tar
# shellcheck disable=SC2329
docker() { echo "Wrote /var/lib/neopbx/snapshots/b0.tar (1 bytes): database."; }
out=$( (update_backup) 2>&1)
check "a backup that is not in its folder stops the update" "1 yes" \
	"$? $(grep -q "b0.tar, is not in $backups, so nothing was updated" <<<"$out" && echo yes || echo no)"
# The backup an admin asks for says where it is, with NEOPBX_BACKUP_DIR too
backup_says() { # PATH: where the server wrote it
	(
		need_root() { :; }
		need_docker() { :; }
		running() { true; }
		install() { :; }
		eval "docker() { echo 'Wrote $1 (1 bytes): database.'; }"
		cmd_backup
	) 2>&1 | tail -n 1
}
touch "$DIR/compose.yml"
check "the backup names its file on this machine" "OK  The backup is $work/wayback-data/neopbx/snapshots/a.tar. Copy it off this machine." \
	"$(backup_says /var/lib/neopbx/snapshots/a.tar)"
check "or in the container, when its folder is not in the data" "OK  The backup is /backup/a.tar in the container neopbx-server. Copy it off this machine." \
	"$(backup_says /backup/a.tar)"
rm "$DIR/compose.yml"
# shellcheck disable=SC2329
docker() { echo "the disk is full" >&2; return 1; }
out=$( (update_backup) 2>&1)
check "a failed backup stops the update and says why and the way out" "1 yes yes" \
	"$? $(grep -q 'the disk is full' <<<"$out" && echo yes || echo no) $(grep -q -- '--no-backup' <<<"$out" && echo yes || echo no)"

# keep_way_back notes the backup and the images it replaces
# shellcheck disable=SC2329
docker() { case "$1 $2" in "exec -u") : >"$backups/b2.tar"; echo "Wrote /var/lib/neopbx/backups/b2.tar (1 bytes): database." ;; "inspect -f") echo sha256:ast-old ;; esac; }
# shellcheck disable=SC2329
running() { [ "$wb_running" = true ]; }
rollback_set UPDATE_BACKUP=b1.tar
: >"$backups/b1.tar"
wb_running=true NO_BACKUP=false
keep_way_back sha256:srv-old >/dev/null 2>&1
check "an update notes the images it replaces and its backup" "sha256:srv-old sha256:ast-old b2.tar b1.tar" \
	"$(rollback_get ROLLBACK_SERVER) $(rollback_get ROLLBACK_ASTERISK) $(rollback_get UPDATE_BACKUP) $(rollback_get PREVIOUS_BACKUP)"
settle_way_back >/dev/null
check "a healthy update removes the backup of the update before, and keeps its own" "no " \
	"$([ -e "$backups/b1.tar" ] && echo yes || echo no) $(rollback_get PREVIOUS_BACKUP)"
check "the old images' cleanup keeps the way back's" "sha256:srv-old sha256:ast-old" "$(way_back_images | xargs)"
wb_running=false
out=$( (keep_way_back sha256:srv-new) 2>&1)
check "a server that does not run stops the update before anything changes" "1 yes" \
	"$? $(grep -q -- '--no-backup' <<<"$out" && echo yes || echo no)"
NO_BACKUP=true
: >"$backups/b2.tar"
keep_way_back sha256:srv-new >/dev/null 2>&1
check "--no-backup leaves no way back" "|" "$(rollback_get ROLLBACK_SERVER)|$(rollback_get UPDATE_BACKUP)"
settle_way_back >/dev/null
check "and its healthy end removes the earlier way back's backup" no "$([ -e "$backups/b2.tar" ] && echo yes || echo no)"
NO_BACKUP=false

# The way back itself, on the admin's command
# wb_rollback: cmd_rollback with docker, compose and the counts stubbed;
# prints their calls, keeps its output in $work/wb.out. wb_calls is what
# Asterisk counts at each ask (space separated; "fail" for no answer),
# wb_restores what each restore returns, wb_healthy whether the server
# comes up after a failed restore.
# wb_way is whether the update's server can note and end the sign-ins.
wb_calls="0" wb_restores="0" wb_healthy=true wb_way=true
wb_rollback() {
	# shellcheck disable=SC2329 # the stubs run inside cmd_rollback
	(
		need_root() { :; }
		need_docker() { :; }
		running() { true; }
		active_calls() {
			local c
			c=$(cut -d' ' -f1 <"$work/wb.calls")
			cut -s -d' ' -f2- <"$work/wb.calls" >"$work/wb.calls.n"
			[ -s "$work/wb.calls.n" ] && mv "$work/wb.calls.n" "$work/wb.calls"
			[ "$c" != fail ] && echo "$c"
		}
		wait_healthy() { :; }
		healthy_within() { [ "$wb_healthy" = true ]; }
		wait_link() { :; }
		renew_keeper() { :; }
		# A compose file with one keeper; two_keepers has its own tests
		two_keepers() { return 1; }
		image_of() { echo "ghcr.io/x/$1:dev"; }
		way_back_run() { echo r1; }
		docker() {
			case "$1 $2" in
			"inspect -f") echo sha256:ast-new ;;
			"image inspect")
				[ "$3" = -f ] && echo sha256:srv-new
				return 0
				;;
			"exec -u") printf 'calls=3\nvoicemails=1\nfaxes=0\nrecordings=2\nchat_messages=5\n' ;;
			*) echo "docker $*" >>"$work/wb.log" ;;
			esac
		}
		compose() {
			echo "compose $*" >>"$work/wb.log"
			case "$*" in *" way-back "*) [ "$wb_way" = true ]; return ;; esac
			if [ "$1" = run ]; then
				local rc
				rc=$(cut -d' ' -f1 <"$work/wb.restores")
				cut -s -d' ' -f2- <"$work/wb.restores" >"$work/wb.restores.n"
				[ -s "$work/wb.restores.n" ] && mv "$work/wb.restores.n" "$work/wb.restores"
				return "$rc"
			fi
		}
		# As the script runs
		set -Eeuo pipefail
		cmd_rollback
	) >"$work/wb.out" 2>&1
	local rc=$?
	paste -sd'|' "$work/wb.log"
	: >"$work/wb.log"
	return $rc
}
# wb_way_back: a way back from an update at 2026-12-17T10:00:00Z
wb_way_back() {
	: >"$backups/b3.tar"
	rollback_set ROLLBACK_SERVER=sha256:srv-old ROLLBACK_ASTERISK=sha256:ast-old UPDATE_BACKUP=b3.tar ROLLBACK_AT=2026-12-17T10:00:00Z
	printf '%s\n' "$wb_calls" >"$work/wb.calls"
	printf '%s\n' "$wb_restores" >"$work/wb.restores"
}
touch "$DIR/compose.yml"
: >"$work/wb.log"
rm -f "$DIR/rollback.env"
wb_rollback >/dev/null
check "without a way back the rollback refuses" "1 yes" "$? $(grep -q 'There is no way back' "$work/wb.out" && echo yes || echo no)"
ASSUME_YES=true
restore_old="docker tag sha256:srv-old ghcr.io/x/server:dev|compose run --rm --no-deps -T server neopbx-server restore /var/lib/neopbx/backups/b3.tar --yes --database-as-is"
start_old="compose up -d --no-deps --force-recreate server"
way_back="compose run --rm --no-deps -T server neopbx-server way-back"
stop="compose stop server|docker tag sha256:srv-new ghcr.io/x/server:dev|$way_back before --run r1 --kept-at 2026-12-17T10:00:00Z"
end="docker tag sha256:srv-new ghcr.io/x/server:dev|$way_back after --run r1|docker tag sha256:srv-old ghcr.io/x/server:dev"
ast_back="docker tag sha256:ast-old ghcr.io/x/asterisk:dev|compose up -d --no-deps --force-recreate asterisk"

# The question says what goes and what is kept where, also with --yes
media=$work/wayback-data/neopbx/media
mkdir -p "$media/voicemail/1" "$media/fax/7" "$media/recordings/2026"
: >"$media/voicemail/1/old.wav"
touch -d 2026-12-17T09:00:00Z "$media/voicemail/1/old.wav"
: >"$media/voicemail/1/new.wav"
touch -d 2026-12-17T11:00:00Z "$media/voicemail/1/new.wav"
: >"$media/recordings/2026/new.ogg"
touch -d 2026-12-17T12:00:00Z "$media/recordings/2026/new.ogg"
wb_calls="0" wb_restores="0"
wb_way_back
check "the rollback restores with the server from before, starts it, then puts Asterisk back" \
	"$stop|$restore_old|$end|$start_old|$ast_back" "$(wb_rollback)"
check "the question counts what came since the update" yes \
	"$(grep -q 'Since then: 3 call(s) in the journal, 1 voicemail(s), 0 fax(es), 2 recording(s), 5 chat message(s).' "$work/wb.out" && echo yes || echo no)"
check "and says that everyone signs in again and where the files go" yes \
	"$(grep -q 'a password changed since then works again, and everyone signs in again. A token revoked' "$work/wb.out" && grep -q "are kept in $work/wayback-data/after-update-2026-12-17T100000Z, where nothing deletes them" "$work/wb.out" && echo yes || echo no)"
aside=$work/wayback-data/after-update-2026-12-17T100000Z
check "the files made since the update are kept beside the data" "recordings/2026/new.ogg voicemail/1/new.wav" \
	"$(cd "$aside" && find . -type f | sed 's#^\./##' | sort | xargs)"
check "and stay where the restored data can name them, without a second copy" "new.ogg new.wav old.wav 2 2" \
	"$(find "$media" -type f -printf '%f\n' | sort | xargs) $(stat -c %h "$media/voicemail/1/new.wav" "$media/recordings/2026/new.ogg" 2>/dev/null | xargs)"
rm "$media/voicemail/1/new.wav"
check "what the server deletes later is still there" yes "$([ -f "$aside/voicemail/1/new.wav" ] && echo yes || echo no)"
# shellcheck disable=SC2329 # keep_after_update runs the stubs
out=$( (ln() { return 1; }; keep_after_update 2026-12-17T10:00:00Z "$work/other-disk") 2>&1)
check "on another disk they are copied" "1 yes" "$out $([ -f "$work/other-disk/recordings/2026/new.ogg" ] && echo yes || echo no)"
# shellcheck disable=SC2329
out=$( (ln() { return 1; }; cp() { return 1; }; keep_after_update 2026-12-17T10:00:00Z "$work/full-disk") 2>&1)
check "and when that fails it is said" "yes yes" \
	"$(grep -q '1 file(s) .* could not be copied' <<<"$out" && echo yes || echo no) $([ -f "$media/recordings/2026/new.ogg" ] && echo yes || echo no)"
check "and the way back is used up, the backup kept" "||b3.tar yes" \
	"$(rollback_get ROLLBACK_SERVER)|$(rollback_get ROLLBACK_ASTERISK)|$(rollback_get UPDATE_BACKUP) $([ -e "$backups/b3.tar" ] && echo yes || echo no)"

# The server goes back also when the sign-ins cannot be ended, and that is said
wb_way=false
wb_way_back
check "without the sign-ins ended the server goes back all the same" "$stop|$restore_old|$end|$start_old|$ast_back yes" \
	"$(wb_rollback) $(grep -q 'Look through the accounts and API tokens' "$work/wb.out" && echo yes || echo no)"
wb_way=true

# Calls that start while the server goes back keep Asterisk as it is
wb_calls="0" wb_restores="0"
wb_way_back
printf '2\n' >"$work/wb.calls"
check "calls up at Asterisk's step: the server goes back, Asterisk stays" "$stop|$restore_old|$end|$start_old" "$(wb_rollback)"
check "and says how to finish, keeping Asterisk's way back" "yes |sha256:ast-old" \
	"$(grep -q 'keeps its image from after the update while 2 call(s) are up' "$work/wb.out" && echo yes || echo no) $(rollback_get ROLLBACK_SERVER)|$(rollback_get ROLLBACK_ASTERISK)"
printf '0\n' >"$work/wb.calls"
check "the next rollback, with no call up, puts Asterisk back alone" "$ast_back" "$(wb_rollback)"
check "and Asterisk's way back is used up" "" "$(rollback_get ROLLBACK_ASTERISK)"
wb_way_back
printf 'fail\n' >"$work/wb.calls"
check "a count that fails counts as calls up" "$stop|$restore_old|$end|$start_old" "$(wb_rollback)"
check "and keeps Asterisk's way back" sha256:ast-old "$(rollback_get ROLLBACK_ASTERISK)"

# The restore with the server from before fails when the update's
# migrations ran: the update's server restores then
wb_calls="0" wb_restores="1 0"
wb_way_back
check "an old server without --database-as-is leaves the restore to the new one, then the old one starts" \
	"$stop|$restore_old|docker tag sha256:srv-new ghcr.io/x/server:dev|compose run --rm --no-deps -T server neopbx-server restore /var/lib/neopbx/backups/b3.tar --yes --database-as-is|docker tag sha256:srv-old ghcr.io/x/server:dev|$end|$start_old|$ast_back" \
	"$(wb_rollback)"
# Both fail: the new server starts again, and the message says how it is
wb_restores="1 1" wb_healthy=true
wb_way_back
out=$(wb_rollback)
check "both restores failing start the server of the update again and stop" "1 yes" \
	"$? $(grep -q 'docker tag sha256:srv-new ghcr.io/x/server:dev|compose up -d --no-deps server$' <<<"$out" && echo yes || echo no)"
check "and say it runs, with the way back kept" "yes sha256:srv-old" \
	"$(grep -q 'the server runs the new version again' "$work/wb.out" && echo yes || echo no) $(rollback_get ROLLBACK_SERVER)"
wb_restores="1 1" wb_healthy=false
wb_way_back
wb_rollback >/dev/null
check "a server that does not come up after them is said as it is" "1 yes no" \
	"$? $(grep -q 'does not come up either' "$work/wb.out" && echo yes || echo no) $(grep -q 'runs the new version again' "$work/wb.out" && echo yes || echo no)"
wb_healthy=true

# The safety backup needs room. A PostgreSQL install has no database file, and
# a SQLite one can have a name of its own
wb_restores="0"
D=$work/wayback-data/neopbx
size_of() { # URL: what it says for this setting, with the script's own set -e
	sed -i '/^NEOPBX_DATABASE_URL=/d' "$DIR/.env"
	[ -z "$1" ] || echo "NEOPBX_DATABASE_URL=$1" >>"$DIR/.env"
	(set -Eeuo pipefail; need=$(database_kb); echo "[${need:+some}]") 2>&1
}
check "without a database file there is no size, and no error" "[] [] []" \
	"$(size_of "") $(size_of postgres://neopbx@db/neopbx) $(size_of sqlite:///srv/elsewhere.db)"
echo x >"$D/neopbx.db"
echo x >"$D/own.db"
check "a SQLite database has one, under any name in the data folder" "[some] [some] []" \
	"$(size_of "") $(size_of sqlite:///var/lib/neopbx/own.db) $(size_of postgresql://neopbx@db/neopbx)"
rm "$D/neopbx.db" "$D/own.db"
wb_way_back
check "the rollback of a PostgreSQL install goes through" "$stop|$restore_old|$end|$start_old|$ast_back" "$(wb_rollback)"
size_of "" >/dev/null
echo x >"$D/neopbx.db"
wb_way_back
# shellcheck disable=SC2329 # the stubs run inside cmd_rollback
du() { printf '1048576\ttotal\n'; }
# shellcheck disable=SC2329
df() { printf 'Filesystem 1K-blocks Used Available Use%% Mounted\n/dev/x 2000000 1500000 500000 75%% /\n'; }
out=$(wb_rollback)
check "without room for the safety backup nothing changes" "1 yes" \
	"$? $([ -z "$out" ] && grep -q 'keeps needs about 1024 MB' "$work/wb.out" && echo yes || echo no)"
unset -f du df
rm "$D/neopbx.db"
ASSUME_YES=false
unset -f docker running

# --- A command that fails where no check expects it (set -e) ---

# fault_run SCRIPT BODY: BODY under the script's own settings and trap
# shellcheck disable=SC2016 # the bodies run in that shell
fault_run() {
	bash -c 'set -Eeuo pipefail; . "$1"; trap_faults; eval "$2"' _ "$1" "$2" 2>&1
}
for script in "$install/neopbx-docker.sh" "$install/install.sh"; do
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
done

# --- Images by digest (#121) ---

DIR=$work/digests
mkdir -p "$DIR"
cp "$install/compose.yml" "$DIR/compose.yml"
sd=sha256:$(printf server | sha256sum | cut -d' ' -f1)
PIN_SERVER_DIGEST=$sd PIN_ASTERISK_DIGEST=sha256:$(printf asterisk | sha256sum | cut -d' ' -f1) bash "$install/pin-digests.sh" "$DIR/compose.yml"
# rendered: the images plain docker compose takes, as an admin's hand-run
# compose in /opt/neopbx would
rendered() {
	(cd "$DIR" && docker compose -f compose.yml --env-file .env --profile meetings --profile meetings-dial-in --profile meetings-recording config 2>/dev/null |
		sed -n 's/^ *image: //p' | sort -u)
}
has_compose=false
command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1 && has_compose=true
printf 'NEOPBX_PORT=3376\n' >"$DIR/.env"
IMAGES_FROM=""
check "a release install takes every image by digest, and says nothing" "" "$(digest_notes 2>&1)"
# A tag the admin sets replaces the default whole
printf 'NEOPBX_PORT=3376\nSERVER_TAG=dev\n' >"$DIR/.env"
out=$(digest_notes 2>&1)
check "a tag in .env says the server is taken by it, at install, update and status" yes \
	"$(grep -q "The server's image is taken by tag (SERVER_TAG=dev), not by the release's digest" <<<"$out" && echo yes || echo no)"
if [ "$has_compose" = true ]; then
	check "and a plain docker compose takes that tag alone" "yes" \
		"$(grep -qx 'ghcr.io/neo-stk/neopbx:dev' <<<"$(rendered)" && echo yes || echo no)"
fi
printf 'NEOPBX_PORT=3376\nSERVER_TAG=\n' >"$DIR/.env"
check "an empty tag is no tag: the release's image, no note" "" "$(digest_notes 2>&1)"
printf 'NEOPBX_PORT=3376\nSERVER_TAG=dev@%s\n' "$sd" >"$DIR/.env"
check "a tag with its own digest gets no note" "" "$(digest_notes 2>&1)"
printf 'NEOPBX_PORT=3376\nSERVER_TAG=dev@sha256:abc\n' >"$DIR/.env"
out=$( (check_image_tags) 2>&1)
check "a digest that is no whole sha256 stops, naming the setting" "1 yes" "$? $(grep -q 'SERVER_TAG=dev@sha256:abc' <<<"$out" && echo yes || echo no)"
# Loaded images: marked lines, so every later command and a plain compose
# take them by tag; an update without --images-from takes them out
printf 'NEOPBX_PORT=3376\nLIVEKIT_TAG=v9\n' >"$DIR/.env"
before=$(cat "$DIR/.env")
IMAGES_FROM=$work/images
pin_loaded_images
pin_loaded_images
check "--images-from marks the server's and Asterisk's tags at once" 2 "$(grep -cxF "$PIN_LOADED" "$DIR/.env")"
# After the load: the meetings images a tarball brought (Valkey here), not
# those it did not (SIP, Egress); the admin's LiveKit tag stays as it is
# shellcheck disable=SC2329 # runs inside pin_loaded_others
docker() { [ "$1 $2" = "image inspect" ] && [[ $3 == valkey/valkey:* ]]; }
pin_loaded_others
pin_loaded_others
unset -f docker
check "after the load, only a meetings image that was loaded is marked, the admin's own tag kept" "3 1 1 v9" \
	"$(grep -cxF "$PIN_LOADED" "$DIR/.env") $(grep -c '^VALKEY_TAG=' "$DIR/.env") $(grep -c '^LIVEKIT_TAG=' "$DIR/.env") $(env_get LIVEKIT_TAG)"
IMAGES_FROM=""
out=$(digest_notes 2>&1)
check "status without the flag still says the images are the loaded ones, unchecked" 3 "$(grep -c 'loaded unchecked' <<<"$out")"
if [ "$has_compose" = true ]; then
	check "and a plain docker compose takes them by tag, the others by digest" "no no yes" \
		"$(grep -q 'neopbx:[^@]*@' <<<"$(rendered)" && echo yes || echo no) $(grep -q 'valkey:[^@]*@' <<<"$(rendered)" && echo yes || echo no) $(grep -q 'egress:[^@]*@' <<<"$(rendered)" && echo yes || echo no)"
fi
pin_loaded_images
check "an update without --images-from takes the lines out, and only them" "$before" "$(cat "$DIR/.env")"
# The next release's tarballs over an install made from tarballs (#3055):
# 1.0.0 left its tags in .env
new=$(compose_default SERVER_TAG | sed 's/@.*//')
printf 'NEOPBX_PORT=3376\n%s\nSERVER_TAG=1.0.0\n%s\nASTERISK_TAG=24.0.0-4b9ae9a1162c\n%s\nVALKEY_TAG=v1\n' "$PIN_LOADED" "$PIN_LOADED" "$PIN_LOADED" >"$DIR/.env"
updated() { (IMAGES_FROM=$work/images; pin_loaded_images; container_version() { echo "$ran"; }; check_updated) 2>&1; }
ran=1.0.0
out=$(updated)
check "an update from tarballs takes the new release's tags in place of the old, and only those" "1 $new 1 yes v1" \
	"$(grep -c '^SERVER_TAG=' "$DIR/.env") $(env_get SERVER_TAG) $(grep -c '^ASTERISK_TAG=' "$DIR/.env") $([ "$(env_get ASTERISK_TAG)" = "$(compose_default ASTERISK_TAG | sed 's/@.*//')" ] && echo yes) $(env_get VALKEY_TAG)"
check "and it fails when the old server still runs, naming it" yes \
	"$(grep -q "did not install $VERSION: the server that runs is 1.0.0" <<<"$out" && echo yes || echo no)"
ran=$VERSION
check "and says nothing when the new one runs" "" "$(updated)"
printf '%s\n' "$before" >"$DIR/.env"
# A rollback takes the image from before by tag until the next update
pin_tag SERVER_TAG "$PIN_ROLLBACK"
pin_tag SERVER_TAG "$PIN_ROLLBACK"
check "a rollback writes the server's tag without its digest, once" "1 ${PIN_ROLLBACK:0:20}" \
	"$(grep -c '^SERVER_TAG=' "$DIR/.env") $(grep -F "$PIN_ROLLBACK" "$DIR/.env" | cut -c1-20)"
check "it is the tag of compose.yml's default" "$(compose_default SERVER_TAG | sed 's/@.*//')" "$(env_get SERVER_TAG)"
check "and the note says it is the image from before" yes \
	"$(grep -q "the one from before the last update (rollback)" <<<"$(digest_notes 2>&1)" && echo yes || echo no)"
# It runs under its own version, so docker ps and status name that one (#3544)
# back_run KEY SERVICE LABEL: back_to_image with an image that says LABEL
back_run() {
	# shellcheck disable=SC2329 # the stubs run inside back_to_image
	(
		image_of() {
			local tag
			tag=$(env_get "$1_TAG")
			echo "ghcr.io/x/$1:${tag:-$(compose_default "$1_TAG")}"
		}
		docker() {
			case "$1 $2 ${5:-}" in
			"image inspect sha256:old") [[ $4 != *"$label_of"* ]] || echo "$label" ;;
			tag*) echo "$*" ;;
			esac
		}
		label_of=$2 label=$3
		back_to_image "$1_TAG" "$1" sha256:old sha256:new
	) | paste -sd'|'
}
newer=$(compose_default SERVER_TAG | sed 's/@.*//')
check "the server from before gets its own version's name, the update's its name back" \
	"tag sha256:old ghcr.io/x/SERVER:1.0.0|tag sha256:new ghcr.io/x/SERVER:$newer 1.0.0 1" \
	"$(back_run SERVER image.version 1.0.0) $(env_get SERVER_TAG) $(grep -c '^SERVER_TAG=' "$DIR/.env")"
newer=$(compose_default ASTERISK_TAG | sed 's/@.*//')
check "Asterisk's gets its recipe's" \
	"tag sha256:old ghcr.io/x/ASTERISK:24.0.0-b2ee9753e4bb|tag sha256:new ghcr.io/x/ASTERISK:$newer 24.0.0-b2ee9753e4bb" \
	"$(back_run ASTERISK recipe-ref 24.0.0-b2ee9753e4bb) $(env_get ASTERISK_TAG)"
check "an image that names no version keeps the name it has" " 1.0.0" "$(back_run SERVER image.version "<no value>") $(env_get SERVER_TAG)"
printf 'SERVER_TAG=dev\n' >"$DIR/.env.own" && mv "$DIR/.env" "$DIR/.env.kept" && mv "$DIR/.env.own" "$DIR/.env"
check "a tag the admin set stays" " dev" "$(back_run SERVER image.version 1.0.0) $(env_get SERVER_TAG)"
mv "$DIR/.env.kept" "$DIR/.env"
unpin_tags "$PIN_ROLLBACK"
check "the next update takes the lines out, and .env is as it was" "$before" "$(cat "$DIR/.env")"
# The update takes these out before the firewall helper's file names the
# server's image (review 94, B4)
body=$(declare -f cmd_update)
# shellcheck disable=SC2016 # a pattern, not an expansion
pins=$(grep -n 'unpin_tags "\$PIN_ROLLBACK"' <<<"$body" | head -n 1 | cut -d: -f1)
loaded=$(grep -n 'pin_loaded_images' <<<"$body" | head -n 1 | cut -d: -f1)
helper=$(grep -n 'apply_sip_firewall' <<<"$body" | head -n 1 | cut -d: -f1)
check "an update settles the tags before the firewall helper's file is written" yes \
	"$([ -n "$pins" ] && [ -n "$loaded" ] && [ -n "$helper" ] && [ "$pins" -lt "$helper" ] && [ "$loaded" -lt "$helper" ] && echo yes || echo no)"
# docker tag takes the name without the digest
image_of() { echo "ghcr.io/x/neopbx:1.0.0@$sd"; }
check "the name for docker tag drops the digest" ghcr.io/x/neopbx:1.0.0 "$(image_tag_of server)"
unset -f image_of
# A repository build names no digest for the server and Asterisk
cp "$install/compose.yml" "$DIR/compose.yml"
printf 'SERVER_TAG=dev\n' >"$DIR/.env"
check "a build from the repository has no release digest to note" "" "$(digest_notes 2>&1)"

# --- The image tarballs against a release's SHA256SUMS (#2332) ---

openssl genpkey -algorithm ed25519 -out "$work/tk.pem" 2>/dev/null
openssl genpkey -algorithm ed25519 -out "$work/tk-other.pem" 2>/dev/null
kept_key=$RELEASE_KEY kept_script_dir=$SCRIPT_DIR
RELEASE_KEY=$(openssl pkey -in "$work/tk.pem" -pubout)
SCRIPT_DIR=$work/release-scripts
mkdir -p "$SCRIPT_DIR" "$work/stage"
printf 'services: {}\n' >"$SCRIPT_DIR/compose.yml"
IMAGES_STAGE_IN=$work/stage
# shellcheck disable=SC2329 # runs inside machine_arch
uname() { echo x86_64; }
tb=$work/tarballs
mkdir -p "$tb"
printf 'server image\n' | gzip -n >"$tb/neopbx-image-linux-amd64.tar.gz"
printf 'asterisk image\n' | gzip -n >"$tb/neopbx-asterisk-image-linux-amd64.tar.gz"
printf 'arm64 server image\n' | gzip -n >"$tb/neopbx-image-linux-arm64.tar.gz"
kept_server=$(sha256sum <"$tb/neopbx-image-linux-amd64.tar.gz" | cut -d' ' -f1)
kept_asterisk=$(sha256sum <"$tb/neopbx-asterisk-image-linux-amd64.tar.gz" | cut -d' ' -f1)
sign_sums() { openssl pkeyutl -sign -inkey "${1:-$work/tk.pem}" -rawin -in "$tb/SHA256SUMS" -out "$tb/SHA256SUMS.sig"; }
(cd "$tb" && sha256sum neopbx-image-linux-amd64.tar.gz neopbx-asterisk-image-linux-amd64.tar.gz neopbx-image-linux-arm64.tar.gz) >"$tb/SHA256SUMS"
(cd "$SCRIPT_DIR" && sha256sum compose.yml) >>"$tb/SHA256SUMS"
sign_sums
kept_sums=$(cat "$tb/SHA256SUMS")
stage_left() { find "$work/stage" -mindepth 1 | wc -l; }
# ct [VAR=VALUE...]: check_image_tarballs in a subshell, then what it left:
# the files to load (stage/NAME for a checked copy) and whether checked
ct() {
	(
		for a in "$@"; do export "${a?}"; done
		IMAGES_FROM=$tb check_image_tarballs || exit
		printf 'files:'
		for f in "${IMAGE_FILES[@]}"; do
			case "$f" in "$IMAGES_STAGE"/*) printf ' stage/%s' "${f##*/}" ;; *) printf ' %s' "$f" ;; esac
		done
		printf ' checked:%s\n' "$IMAGES_CHECKED"
		drop_image_copies
	) 2>&1
}
out=$(ct)
check "signed sums that name every tarball pass, say so, and list this machine's checked copies" \
	"0 1 files: stage/neopbx-asterisk-image-linux-amd64.tar.gz stage/neopbx-image-linux-amd64.tar.gz checked:yes" \
	"$? $(grep -c 'signature and checksums check' <<<"$out") $(grep '^files:' <<<"$out")"

# What is loaded is what was checked: the copies, from the one list, even
# when the folder changes between the check and the load
load_log=$work/loaded
lt() {
	(
		IMAGES_FROM=$tb
		check_image_tarballs >/dev/null 2>&1 || exit
		printf 'changed\n' | gzip -n >"$tb/neopbx-image-linux-amd64.tar.gz"
		printf 'added\n' >"$tb/zz-added.tar"
		# shellcheck disable=SC2329 # run by get_images
		docker() { case "$1" in load) sha256sum <"$4" | cut -d' ' -f1 >>"$load_log" ;; esac; }
		# shellcheck disable=SC2329
		image_of() { echo "img-$1"; }
		get_images >/dev/null 2>&1
		echo "stage left: $(stage_left)"
	) 2>&1
}
: >"$load_log"
out=$(lt)
check "a tarball changed and one added after the check: the checked bytes load, the new file does not, the copies go" \
	"$kept_asterisk $kept_server|stage left: 0" "$(xargs <"$load_log")|$out"
rm -f "$tb/zz-added.tar"
printf 'server image\n' | gzip -n >"$tb/neopbx-image-linux-amd64.tar.gz"

printf 'another image\n' >"$tb/livekit.tar"
out=$(ct)
check "a tarball the sums do not name stops, is named, and leaves no copy" "1 1 0" \
	"$? $(grep -c 'livekit.tar is not in the release' <<<"$out") $(stage_left)"
rm -f "$tb/livekit.tar"
# The last tarball is the unnamed one: a check that stops there has loaded
# none of the good ones before it
printf 'last\n' | gzip -n >"$tb/zz-last.tar.gz"
: >"$load_log"
# shellcheck disable=SC2329 # a load inside the check would call it
out=$( (docker() { echo "$*" >>"$load_log"; } && IMAGES_FROM=$tb check_image_tarballs) 2>&1)
check "a check that stops at the last tarball has loaded none before it" "1 1 0" \
	"$? $(grep -c 'zz-last.tar.gz is not in the release' <<<"$out") $(wc -l <"$load_log")"
rm -f "$tb/zz-last.tar.gz"
printf 'changed\n' | gzip -n >"$tb/neopbx-asterisk-image-linux-amd64.tar.gz"
out=$(ct)
check "a tarball that does not match its line stops, is named, and leaves no copy" "1 1 0" \
	"$? $(grep -c 'neopbx-asterisk-image-linux-amd64.tar.gz does not match' <<<"$out") $(stage_left)"
printf 'asterisk image\n' | gzip -n >"$tb/neopbx-asterisk-image-linux-amd64.tar.gz"
sign_sums "$work/tk-other.pem"
out=$(ct)
check "sums signed with another key stop, naming the release's own scripts as the way out" "1 1 1" \
	"$? $(grep -c 'signature of .* does not check' <<<"$out") $(grep -c 'install.sh and neopbx-docker.sh of that same release' <<<"$out")"
sign_sums
printf '%s  livekit.tar\n' "$(printf y | sha256sum | cut -d' ' -f1)" >>"$tb/SHA256SUMS"
out=$(ct)
check "sums changed after signing stop" "1 1" "$? $(grep -c 'does not check' <<<"$out")"
printf '%s\n' "$kept_sums" >"$tb/SHA256SUMS"
sign_sums
printf 'services: {other: 1}\n' >"$SCRIPT_DIR/compose.yml"
out=$(ct)
check "tarballs of another release than this compose.yml stop" "1 1" "$? $(grep -c 'come from another release' <<<"$out")"
printf 'services: {}\n' >"$SCRIPT_DIR/compose.yml"
mv "$tb/SHA256SUMS.sig" "$work/sig"
out=$(ct)
check "sums without their signature stop" "1 1" "$? $(grep -c 'not its signature' <<<"$out")"

# Without SHA256SUMS: refused, unless loading unchecked on purpose; a
# folder that looks like a release says SHA256SUMS is missing
mv "$tb/SHA256SUMS" "$work/sums"
out=$(ct)
check "release tarballs without SHA256SUMS are refused, naming the missing file and both ways out" "1 1 1" \
	"$? $(grep -c "looks like a release's download, but SHA256SUMS is missing" <<<"$out") $(grep -c -- '--load-unchecked-images' <<<"$out")"
own=$work/own
mkdir -p "$own"
printf 'mine\n' >"$own/server.tar"
mv "$work/sig" "$own/SHA256SUMS.sig"
out=$( (IMAGES_FROM=$own check_image_tarballs) 2>&1)
check "a SHA256SUMS.sig without SHA256SUMS also looks like a release" "1 1" "$? $(grep -c "looks like a release's download" <<<"$out")"
rm -f "$own/SHA256SUMS.sig"
out=$( (IMAGES_FROM=$own check_image_tarballs) 2>&1)
check "own tarballs without sums are refused unless loaded unchecked on purpose" "1 1" "$? $(grep -c 'cannot be checked' <<<"$out")"
out=$( (IMAGES_FROM=$own LOAD_UNCHECKED=true check_image_tarballs && echo "checked:$IMAGES_CHECKED ${IMAGE_FILES[*]}") 2>&1)
check "--load-unchecked-images loads the folder's own tarballs, in one line" "0 1 checked:no $own/server.tar" \
	"$? $(grep -c 'load unchecked (--load-unchecked-images)' <<<"$out") $(grep '^checked:' <<<"$out")"
out=$(ct LOAD_UNCHECKED=true)
check "--load-unchecked-images also takes release tarballs without sums" "0 checked:no" "$? $(grep -o 'checked:.*' <<<"$out")"
mv "$work/sums" "$tb/SHA256SUMS"
sign_sums
check "without --images-from nothing is checked" "" "$(IMAGES_FROM="" check_image_tarballs 2>&1)"
check "--load-unchecked-images without --images-from is refused" "ERROR: --load-unchecked-images goes with --images-from." \
	"$(bash "$install/neopbx-docker.sh" install --load-unchecked-images 2>&1)"

# The folder: this machine's architecture, names and plain files
arm=$work/arm
mkdir -p "$arm"
printf 'x\n' >"$arm/neopbx-image-linux-arm64.tar.gz"
out=$( (IMAGES_FROM=$arm LOAD_UNCHECKED=true check_image_tarballs) 2>&1)
check "only another architecture's tarballs stop before anything changes" "1 1" \
	"$? $(grep -c 'no image tarballs for linux/amd64 .*Nothing was changed' <<<"$out")"
odd=$work/odd
mkdir -p "$odd"
printf 'x\n' >"$odd/neopbx-image\055linux\055arm64.tar.gz"
out=$( (IMAGES_FROM=$odd LOAD_UNCHECKED=true check_image_tarballs) 2>&1)
check "a name with other characters stops" "1 1" "$? $(grep -c 'other characters than letters' <<<"$out")"
odd2=$work/odd2
mkdir -p "$odd2"
ln -s "$tb/neopbx-image-linux-amd64.tar.gz" "$odd2/neopbx-image-linux-amd64.tar.gz"
out=$( (IMAGES_FROM=$odd2 LOAD_UNCHECKED=true check_image_tarballs) 2>&1)
check "a link named like a tarball stops" "1 1" "$? $(grep -c 'not a plain file' <<<"$out")"
rel=$work/release
mkdir -p "$rel"
for f in neopbx-image-linux-amd64.tar.gz neopbx-image-linux-arm64.tar.gz neopbx-asterisk-image-linux-amd64.tar.gz \
	neopbx-asterisk-image-linux-arm64.tar.gz own-linux-arm64.tar.gz own.tar compose.yml; do
	: >"$rel/$f"
done
files_of() { (IMAGES_FROM=$rel && collect_image_tarballs && printf '%s\n' "${IMAGE_FILES[@]##*/}" | sort | xargs); }
check "on amd64 the release's amd64 tarballs and every other tarball load" \
	"neopbx-asterisk-image-linux-amd64.tar.gz neopbx-image-linux-amd64.tar.gz own-linux-arm64.tar.gz own.tar" "$(files_of)"
# shellcheck disable=SC2329 # runs inside machine_arch
uname() { echo aarch64; }
check "on arm64 the release's arm64 tarballs and every other tarball load" \
	"neopbx-asterisk-image-linux-arm64.tar.gz neopbx-image-linux-arm64.tar.gz own-linux-arm64.tar.gz own.tar" "$(files_of)"
unset -f uname

# status says whether the running images were checked
printf 'NEOPBX_PORT=3376\n' >"$DIR/.env"
cp "$install/compose.yml" "$DIR/compose.yml"
# shellcheck disable=SC2016 # a sed expression, not an expansion
sed -i 's/\${SERVER_TAG:-\([^}@]*\)}/${SERVER_TAG:-\1@sha256:'"$(printf s | sha256sum | cut -d' ' -f1)"'}/' "$DIR/compose.yml"
IMAGES_FROM=$tb IMAGES_CHECKED=no
pin_loaded_images
IMAGES_CHECKED=yes
pin_loaded_images
check "a checked load replaces the unchecked lines with checked ones" "0 1" \
	"$(grep -cxF "$PIN_LOADED" "$DIR/.env") $(grep -cxF "$PIN_LOADED_CHECKED" "$DIR/.env")"
check "status says the server's image was checked against a release's sums" 1 \
	"$(digest_notes 2>&1 | grep -c "server's image is taken from tarballs checked against a release's signed SHA256SUMS")"
IMAGES_FROM="" IMAGES_CHECKED=""
pin_loaded_images
check "an update without --images-from removes the checked lines too" "NEOPBX_PORT=3376" "$(cat "$DIR/.env")"

RELEASE_KEY=$kept_key SCRIPT_DIR=$kept_script_dir
check "neopbx-docker.sh carries the server's release key" \
	"$(grep -v '^#' "$install/../neopbx-server/updater/release-key.pub" | sed '/^$/d')" "$RELEASE_KEY"
# Install and update check the tarballs before anything changes
# shellcheck disable=SC2016 # a pattern, not an expansion
first_of() { declare -f "$1" | grep -Eo '^ *(check_image_tarballs|mkdir -p "\$DIR"|copy_files|write_env);?$' | head -n 1 | tr -d ' ;'; }
check "install checks the tarballs before it writes anything" check_image_tarballs "$(first_of cmd_install)"
check "update checks the tarballs before it writes anything" check_image_tarballs "$(first_of cmd_update)"

# --- The audio ports against the call limits (#1815) ---

# shellcheck disable=SC2329 # the stubs run inside audio_ports_note
ap() { (running() { [ "$ap_running" = true ]; } && docker() { [ "$1" = exec ] && printf '%b' "$ap_answer" && return "$ap_code"; } && audio_ports_note) 2>&1; }
ap_running=true ap_answer='carried=5\nlimits=30\n' ap_code=0
out=$(ap)
check "a range too small names both numbers" "1 1" \
	"$(grep -c 'carry 5 calls at once' <<<"$out") $(grep -c '(30)' <<<"$out")"
ap_answer='carried=30\nlimits=30\n'
check "a range that carries the limits says nothing" "" "$(ap)"
ap_answer='carried=2500\nlimits=0\n'
check "no call limits say nothing" "" "$(ap)"
ap_answer='' ap_code=1
check "a server without the command says nothing" "" "$(ap)"
ap_answer='carried=5\nlimits=30\n' ap_code=0 ap_running=false
check "a server that does not run is not asked" "" "$(ap)"
check "update and status say it" "2" "$(declare -f cmd_update cmd_status | grep -c '^ *audio_ports_note;\?$')"
check "install says it" "1" "$(declare -f cmd_install | grep -c '^ *audio_ports_note;\?$')"

# --- Browser updates without the Docker socket ---

du_dir=$work/du-opt
du_data=$work/du-data
du_units=$work/du-units
mkdir -p "$du_dir" "$du_data/neopbx/backups" "$du_units"
printf 'DATA_ROOT=%s\n' "$du_data" >"$du_dir/.env"
printf 'services: {}\n' >"$du_dir/compose.yml"
DIR=$du_dir
UNIT_DIR=$du_units

# Non-systemd host: skipped cleanly, no unit files or docker-updater.json written
(
	# shellcheck disable=SC2329 # stubbed for setup_docker_updater
	systemd_active() { return 1; }
	# shellcheck disable=SC2329
	systemctl() { echo "$*" >>"$work/du-nosys.log"; }
	setup_docker_updater
)
check "without systemd setup_docker_updater writes no units and no docker-updater.json" "no no no" \
	"$([ -e "$du_units/$DOCKER_UPDATE_PATH" ] && echo yes || echo no) $([ -e "$du_data/neopbx/updates/docker-updater.json" ] && echo yes || echo no) $([ -s "$work/du-nosys.log" ] && echo yes || echo no)"

# Systemd active: writes path + service units, enables path unit, writes docker-updater.json
: >"$work/du-systemctl.log"
(
	# shellcheck disable=SC2329 # stubs for setup_docker_updater
	systemd_active() { return 0; }
	# shellcheck disable=SC2329
	systemctl() { printf '%s\n' "$*" >>"$work/du-systemctl.log"; }
	setup_docker_updater
)
check "setup_docker_updater installs path unit watching request.json" \
	"PathExists=$du_data/neopbx/updates/request.json Unit=neopbx-docker-update.service WantedBy=multi-user.target" \
	"$(grep -E '^(PathExists|Unit|WantedBy)=' "$du_units/$DOCKER_UPDATE_PATH" | xargs)"
check "setup_docker_updater installs service unit running run-update-request" \
	"Type=oneshot ExecStart=$du_dir/neopbx-docker.sh run-update-request --dir $du_dir TimeoutStartSec=20min" \
	"$(grep -E '^(Type|ExecStart|TimeoutStartSec)=' "$du_units/$DOCKER_UPDATE_SERVICE" | xargs)"
check "setup_docker_updater reloads and enables path unit" \
	"daemon-reload|enable --now neopbx-docker-update.path" \
	"$(paste -sd '|' "$work/du-systemctl.log")"
check "docker-updater.json has enabled=true, empty previous_version, mode 644" \
	'{"enabled":true,"previous_version":""}|644' \
	"$(cat "$du_data/neopbx/updates/docker-updater.json")|$(stat -c %a "$du_data/neopbx/updates/docker-updater.json")"

# With rollback.env + backup + image label, docker-updater.json reports previous_version
: >"$du_data/neopbx/backups/pre.tar"
rollback_set ROLLBACK_SERVER=sha256:old-img UPDATE_BACKUP=pre.tar
(
	# shellcheck disable=SC2329 # stubs for write_docker_updater_status
	docker() {
		case "$*" in
		"image inspect sha256:old-img") return 0 ;;
		*"org.opencontainers.image.version"*sha256:old-img) echo "1.0.0" ;;
		esac
		return 1
	}
	write_docker_updater_status
)
check "docker-updater.json reads previous_version from rollback.env image label" \
	'{"enabled":true,"previous_version":"1.0.0"}' \
	"$(cat "$du_data/neopbx/updates/docker-updater.json")"

# Uninstall removes both units and docker-updater.json
: >"$work/du-systemctl.log"
(
	# shellcheck disable=SC2329 # stub for remove_docker_updater
	systemctl() { printf '%s\n' "$*" >>"$work/du-systemctl.log"; }
	remove_docker_updater
)
check "remove_docker_updater disables path unit and deletes units and docker-updater.json" \
	"disable --now neopbx-docker-update.path|daemon-reload|no|no|no" \
	"$(paste -sd '|' "$work/du-systemctl.log")|$([ -e "$du_units/$DOCKER_UPDATE_PATH" ] && echo yes || echo no)|$([ -e "$du_units/$DOCKER_UPDATE_SERVICE" ] && echo yes || echo no)|$([ -e "$du_data/neopbx/updates/docker-updater.json" ] && echo yes || echo no)"

# Symlink safety: write_update_file refuses a symlink target without touching the victim
du_victim=$work/du-victim
printf 'untouched' >"$du_victim"
ln -s "$du_victim" "$du_data/neopbx/updates/docker-updater.json"
out=$( (printf '{"enabled":true}\n' | write_update_file docker-updater.json) 2>&1)
check "write_update_file refuses a symlink and leaves its target untouched" "1 untouched" \
	"$? $(cat "$du_victim")"
rm -f "$du_data/neopbx/updates/docker-updater.json"

# run-update-request helper: runs cmd_run_update_request with stubbed root/docker/manager
du_run_req() {
	local mode=$1
	(
		# shellcheck disable=SC2329 # stubs for cmd_run_update_request
		need_root() { :; }
		# shellcheck disable=SC2329
		need_docker() { :; }
		# shellcheck disable=SC2329
		api() { return 1; }
		# shellcheck disable=SC2329
		docker() {
			case "$*" in
			"inspect -f {{.Image}} $SERVER_CONTAINER") cat "$work/du-cur-img" 2>/dev/null || echo sha256:v100 ;;
			"image inspect sha256:v100") return 0 ;;
			*"org.opencontainers.image.version"*sha256:v100) echo "1.0.0" ;;
			"image inspect sha256:v110") return 0 ;;
			*"org.opencontainers.image.version"*sha256:v110) echo "1.1.0" ;;
			esac
			return 1
		}
		# shellcheck disable=SC2329
		run_manager() {
			printf '%s\n' "$*" >>"$work/du-mgr.log"
			case "$mode:$1" in
			ok:update)
				# Verify progress.json exists while update runs
				[ -f "$du_data/neopbx/updates/progress.json" ] && cp "$du_data/neopbx/updates/progress.json" "$work/du-progress-seen.json"
				: >"$du_data/neopbx/backups/b-ok.tar"
				rollback_set ROLLBACK_SERVER=sha256:v100 UPDATE_BACKUP=b-ok.tar
				echo sha256:v110 >"$work/du-cur-img"
				return 0
				;;
			asterisk_waits:update)
				: >"$du_data/neopbx/backups/b-ast.tar"
				rollback_set ROLLBACK_SERVER=sha256:v100 UPDATE_BACKUP=b-ast.tar
				echo sha256:v110 >"$work/du-cur-img"
				note_docker_update asterisk_waits
				echo "WARNING: Asterisk has a new image, but 2 call(s) are up, so it keeps running the old one."
				return 0
				;;
			fail_before:update)
				echo "ERROR: The signature of the release 1.1.0 does not check with the release key of this install. Nothing was changed." >&2
				return 1
				;;
			fail_health:update)
				: >"$du_data/neopbx/backups/b-fail.tar"
				rollback_set ROLLBACK_SERVER=sha256:v100 UPDATE_BACKUP=b-fail.tar
				note_docker_update server_replaced
				echo sha256:v110 >"$work/du-cur-img"
				echo "ERROR: neopbx-server is not healthy after 240 seconds (state: unhealthy)." >&2
				return 1
				;;
			fail_health:rollback | goback_ok:rollback)
				rollback_set ROLLBACK_SERVER= ROLLBACK_VERSION=
				echo sha256:v100 >"$work/du-cur-img"
				return 0
				;;
			esac
			return 1
		}
		cmd_run_update_request
	) >"$work/du-req.out" 2>&1
}

# Strict validation of request.json
rm -f "$du_data/neopbx/updates/result.json" "$du_data/neopbx/updates/progress.json" "$work/du-mgr.log"
for bad in \
	'{"action":"install","version":"../1.1.0"}' \
	'{"action":"install","version":"1.1.0;id"}' \
	'{"action":"install","version":"--force"}' \
	'{"action":"install","version":"1.1.0-.."}' \
	'{"action":"uninstall","version":"1.1.0"}' \
	'not-json'; do
	printf '%s\n' "$bad" >"$du_data/neopbx/updates/request.json"
	: >"$work/du-mgr.log"
	du_run_req ok
	rc=$?
	check "bad request rejected and deleted without running manager: $bad" "1 no no" \
		"$rc $([ -e "$du_data/neopbx/updates/request.json" ] && echo yes || echo no) $([ -s "$work/du-mgr.log" ] && echo yes || echo no)"
done

# Symlinked request.json is refused and unlinked without reading target
printf '{"action":"install","version":"1.1.0"}\n' >"$du_victim"
ln -s "$du_victim" "$du_data/neopbx/updates/request.json"
: >"$work/du-mgr.log"
du_run_req ok
check "symlinked request.json is refused without running manager and target stays" "1 no no yes" \
	"$? $([ -L "$du_data/neopbx/updates/request.json" ] && echo yes || echo no) $([ -s "$work/du-mgr.log" ] && echo yes || echo no) $([ -f "$du_victim" ] && echo yes || echo no)"

# Oversized (>4096 bytes) request.json is refused and deleted
python3 -c 'print("{\"action\":\"install\",\"version\":\"1.1.0\",\"pad\":\"" + "a"*5000 + "\"}")' >"$du_data/neopbx/updates/request.json"
: >"$work/du-mgr.log"
du_run_req ok
check "request.json larger than 4096 bytes is refused and deleted" "1 no no" \
	"$? $([ -e "$du_data/neopbx/updates/request.json" ] && echo yes || echo no) $([ -s "$work/du-mgr.log" ] && echo yes || echo no)"

# Install success: records progress while running, writes installed result, refreshes docker-updater.json, removes progress
echo sha256:v100 >"$work/du-cur-img"
rm -f "$du_dir/rollback.env" "$work/du-progress-seen.json"
printf '{"action":"install","version":"1.1.0","by":"admin","at":"2026-12-20T09:00:00Z"}\n' >"$du_data/neopbx/updates/request.json"
: >"$work/du-mgr.log"
du_run_req ok
check "install success runs update --release, removes request and progress, writes installed result and previous_version" \
	"0|update --release 1.1.0 --yes --dir $du_dir|no|no|download|1.0.0 1.1.0 installed |1.0.0" \
	"$?|$(cat "$work/du-mgr.log")|$([ -e "$du_data/neopbx/updates/request.json" ] && echo yes || echo no)|$([ -e "$du_data/neopbx/updates/progress.json" ] && echo yes || echo no)|$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["step"])' "$work/du-progress-seen.json")|$(python3 -c 'import json,sys; r=json.load(open(sys.argv[1])); print(r["from"], r["to"], r["outcome"], r.get("reason",""))' "$du_data/neopbx/updates/result.json")|$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["previous_version"])' "$du_data/neopbx/updates/docker-updater.json")"

# Install with Asterisk waiting on active calls: no --force, records reason asterisk_waits
echo sha256:v100 >"$work/du-cur-img"
printf '{"action":"install","version":"1.1.0"}\n' >"$du_data/neopbx/updates/request.json"
: >"$work/du-mgr.log"
du_run_req asterisk_waits
check "install with active calls does not pass --force and records reason asterisk_waits" \
	"0|no|1.0.0 1.1.0 installed asterisk_waits" \
	"$?|$(grep -q -- '--force' "$work/du-mgr.log" && echo yes || echo no)|$(python3 -c 'import json,sys; r=json.load(open(sys.argv[1])); print(r["from"], r["to"], r["outcome"], r.get("reason",""))' "$du_data/neopbx/updates/result.json")"

# Failure before replacing server: does NOT trigger rollback even when an older rollback.env exists
echo sha256:v100 >"$work/du-cur-img"
: >"$du_data/neopbx/backups/older.tar"
rollback_set ROLLBACK_SERVER=sha256:v100 UPDATE_BACKUP=older.tar
printf '{"action":"install","version":"1.1.0"}\n' >"$du_data/neopbx/updates/request.json"
: >"$work/du-mgr.log"
du_run_req fail_before
check "failure before replacing server records failed and does not run rollback" \
	"1|no|no|1.0.0 1.1.0 failed" \
	"$?|$(grep -q '^rollback ' "$work/du-mgr.log" && echo yes || echo no)|$([ -e "$du_data/neopbx/updates/progress.json" ] && echo yes || echo no)|$(python3 -c 'import json,sys; r=json.load(open(sys.argv[1])); print(r["from"], r["to"], r["outcome"])' "$du_data/neopbx/updates/result.json")"

# Failure after replacing server: auto-rolls back and records outcome rolled_back
echo sha256:v100 >"$work/du-cur-img"
printf '{"action":"install","version":"1.1.0"}\n' >"$du_data/neopbx/updates/request.json"
: >"$work/du-mgr.log"
du_run_req fail_health
check "health failure after replacing server auto-rolls back and records rolled_back" \
	"1|update --release 1.1.0 --yes --dir $du_dir|rollback --yes --dir $du_dir|1.0.0 1.1.0 rolled_back||no" \
	"$?|$(paste -sd '|' "$work/du-mgr.log")|$(python3 -c 'import json,sys; r=json.load(open(sys.argv[1])); print(r["from"], r["to"], r["outcome"])' "$du_data/neopbx/updates/result.json")|$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["previous_version"])' "$du_data/neopbx/updates/docker-updater.json")|$([ -e "$du_data/neopbx/updates/progress.json" ] && echo yes || echo no)"

# go_back: runs rollback --yes, records went_back, clears previous_version
echo sha256:v110 >"$work/du-cur-img"
: >"$du_data/neopbx/backups/b-ok.tar"
rollback_set ROLLBACK_SERVER=sha256:v100 UPDATE_BACKUP=b-ok.tar
printf '{"action":"go_back","version":"1.0.0","by":"admin","at":"2026-12-20T09:05:00Z"}\n' >"$du_data/neopbx/updates/request.json"
: >"$work/du-mgr.log"
du_run_req goback_ok
check "go_back runs rollback --yes, records went_back and clears previous_version" \
	"0|rollback --yes --dir $du_dir|1.1.0 1.0.0 went_back||no" \
	"$?|$(cat "$work/du-mgr.log")|$(python3 -c 'import json,sys; r=json.load(open(sys.argv[1])); print(r["from"], r["to"], r["outcome"])' "$du_data/neopbx/updates/result.json")|$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["previous_version"])' "$du_data/neopbx/updates/docker-updater.json")|$([ -e "$du_data/neopbx/updates/progress.json" ] && echo yes || echo no)"

UNIT_DIR=/etc/systemd/system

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
