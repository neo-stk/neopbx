#!/bin/bash
#
# Every way of up to four steps through updates and rollbacks of the native
# install, with neopbx.sh's own functions and servers that are scripts
# (docs/updates.md, "Ways through updates and rollbacks"). After each step
# some version runs with its data, the kept database is one the version named
# with it opens, and each command the script names in a message is carried out
# on a copy of that state and has to help. native-unit.sh runs it.

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
walk=$(mktemp -d)
trap 'rm -rf "$walk"' EXIT
# shellcheck source=install/neopbx.sh
. "$here/../neopbx.sh"
set +e
trap - ERR
trap 'rm -rf "$walk"' EXIT
fail() {
	{
		echo "FAIL $1"
		[ -z "${2:-}" ] || sed 's/^/       /' <<<"$2"
	} >>"$walk/failed.$BASHPID"
}

# A server: a script that knows its version and its migrations. A database is
# a file with the number of its migrations and what was written last.
server() { # FILE VERSION KNOWN
	cat >"$1" <<EOF
#!/bin/bash
[ "\$1" = version ] && echo "neopbx-server $2" && exit 0
[ "\$1 \$2" = "update room" ] && printf 'copy=server\nneed=1\nfree=2\n' && exit 0
[ "\$1 \$2" = "migrate --status" ] || exit 0
db=\${NEOPBX_DATABASE_URL#sqlite://}
[ -n "\$db" ] || db=\${NEOPBX_ENV_FILE:+\${NEOPBX_ENV_FILE%/etc/*}/var/lib/neopbx/neopbx.db}
have=0
[ -z "\$db" ] || read -r have _ <"\$db"
for ((i = 1; i <= $3; i++)); do
	[ "\$i" -le "\$have" ] && s="applied 2026-12-24" || s=pending
	printf '%04d_step  %s\n' "\$i" "\$s"
done
# 1.0.0 does not list those it does not have
[ "$2" = 1.0.0 ] || for ((; i <= have; i++)); do printf '%04d_step  applied 2026-12-24, by a newer release\n' "\$i"; done
EOF
	chmod 0755 "$1"
}
known() { case "$1" in 1.0.0) echo 1 ;; 1.1.0 | 1.1.1) echo 3 ;; 1.2.0) echo 4 ;; *) echo 0 ;; esac; }
after() { case "$1" in 1.0.0) echo 1.1.0 ;; 1.1.0) echo 1.1.1 ;; 1.1.1) echo 1.2.0 ;; esac; }
for v in 1.0.0 1.1.0 1.1.1 1.2.0; do server "$walk/s$v" "$v" "$(known "$v")"; done

# What the machine is made of. $R/model holds what the test expects: what the
# database (data) and the kept one (kept) have to hold, and what runs.
use() {
	R=$1 ROOT=$1
	D=$R/var/lib/neopbx B=$R/opt/neopbx/bin/neopbx-server K=$R/var/lib/neopbx/before-update
}
is() { sed -n 's/^\[ "\$1" = version \].*neopbx-server \([0-9.]*\)" .*/\1/p' "$1" 2>/dev/null; }
said() { cat "$R/model/$1" 2>/dev/null; }

# starts: what a start of the server does with its database (serve_update.go,
# dbupdate.Decide). DIES names a version that does not come up.
starts() {
	local v=$1 p="" have word n from="" keep=false first=false
	: >"$R/model/runs"
	[ -x "$B" ] || return 1
	rm -f "$D"/neopbx.db.*
	read -r have word <"$D/neopbx.db" || return 1
	[ "$have" -le "$(known "$v")" ] || return 1
	[ ! -f "$B.prev" ] || p=$(is "$B.prev")
	[[ -n $p && $p < $v ]] || p=""
	if [ "$have" -lt "$(known "$v")" ] || [ "$(cat "$D/updates/ran.json" 2>/dev/null)" != "$v" ]; then
		if [ -n "$p" ] && [ "$(known "$p")" -ge "$have" ]; then
			first=true keep=true from=$p
		elif [ "$have" -lt "$(known "$v")" ]; then
			first=true
			[ -f "$K/neopbx.db" ] || keep=true
		fi
	fi
	# 1.0.0 knows nothing of all this
	[ "$v" != 1.0.0 ] || first=false
	[ "$v" != "${DIES:-}" ] || return 1
	if [ "$first" = true ] && [ "$keep" = true ]; then
		rm -rf "$K"
		mkdir -p "$K"
		cp "$D/neopbx.db" "$K/neopbx.db"
		n=$(($(said clock) + 1))
		echo "$n" >"$R/model/clock"
		printf '{\n  "from": "%s",\n  "to": "%s",\n  "at": "2026-12-24T12:%02d:00Z",\n  "file": "neopbx.db",\n  "inode": 1,\n  "settled": "2026-12-24T13:00:00Z"\n}\n' "$from" "$v" "$n" >"$K/.version.json"
		echo "$word" >"$R/model/kept"
	fi
	n=$(($(said count) + 1))
	echo "$n" >"$R/model/count"
	echo "$(known "$v") $v-wrote-$n" >"$D/neopbx.db"
	echo "$v-wrote-$n" >"$R/model/data"
	[ "$v" = 1.0.0 ] || { mkdir -p "$D/updates"; echo "$v" >"$D/updates/ran.json"; }
	echo "$v" >"$R/model/runs"
}

# The script's surroundings
# shellcheck disable=SC2329 # the script's functions call them
stubs() {
	need_root() { :; }
	need_systemd() { :; }
	need_installed() { :; }
	chown() { :; }
	as_server() { "$@"; }
	timeout() { shift && "$@"; }
	place() { command ln -f "$1" "$(at "$2")"; }
	rollback_calls_check() { :; }
	keeper_slots_known() { return 0; }
	renew_keeper() { :; }
	rollback_asterisk() { :; }
	wait_link() { :; }
	journal() { :; }
	restarts() { echo 0; }
	server_env_missing() { :; }
	write_system_files() { :; }
	active() { [ -s "$R/model/runs" ]; }
	wait_server() { active; }
	systemctl() {
		case "$1" in
		start | enable) starts "$(is "$B")" ;;
		stop) : >"$R/model/runs" ;;
		esac
		return 0
	}
	ASSUME_YES=true
}

script() { # COMMAND: what it printed; its status
	(
		stubs
		WITH_DATABASE=false
		case "$1" in
		"rollback --with-database") WITH_DATABASE=true cmd_rollback ;;
		rollback) cmd_rollback ;;
		update*)
			NEW_SERVER=$walk/s${1#update } NEW_SERVER_VERSION=${1#update }
			update_server
			;;
		esac
	) 2>&1
}

# cut N COMMAND: the power goes before the script's Nth change of a file, and
# the machine starts again
cut_at() {
	(
		stubs
		echo 0 >"$R/model/changes"
		change() {
			local c
			c=$(($(cat "$R/model/changes") + 1))
			echo "$c" >"$R/model/changes"
			[ "$c" != "$CUT" ] || exit 99
		}
		# shellcheck disable=SC2329
		mv() { change; command mv "$@"; }
		# shellcheck disable=SC2329
		ln() { change; command ln "$@"; }
		CUT=$1
		WITH_DATABASE=$2
		cmd_rollback
	) >/dev/null 2>&1
	[ "$?" = 99 ] || return 1
	# The database it put in place before the cut, or the one that was there
	local word
	read -r _ word <"$D/neopbx.db"
	echo "$word" >"$R/model/data"
	starts "$(is "$B")"
	return 0
}

# step_is NAME: does it; false when it is none here
OUT=""
step_is() {
	local v to
	v=$(is "$B") OUT=""
	case "$1" in
	update | "failed update" | "update to the newest")
		to=$(after "$v")
		[ "$1" != "update to the newest" ] || to=1.2.0
		[ -n "$to" ] && [ "$to" != "$v" ] || return 1
		[ "$1" != "failed update" ] || local DIES=$to
		OUT=$(script "update $to")
		;;
	rollback | "rollback --with-database")
		OUT=$(script "$1")
		;;
	"failed rollback")
		[ -f "$B.prev" ] || return 1
		local DIES
		DIES=$(is "$B.prev")
		[ "$DIES" != "$v" ] || return 1
		OUT=$(script "rollback --with-database")
		;;
	"rollback of 1.0.0's script")
		# It looks at nothing, and names --with-database afterwards
		[ -f "$B.prev" ] || return 1
		: >"$R/model/runs"
		command mv "$B" "$B.swap" && command mv "$B.prev" "$B" && command mv "$B.swap" "$B.prev"
		rm -f "$D/updates/ran.json"
		(stubs; state_set server_version "$(is "$B")")
		starts "$(is "$B")"
		;;
	cut*)
		[ -f "$B.prev" ] || return 1
		local db=true
		[[ $1 != *plain ]] || db=false
		cut_at "$(tr -dc 0-9 <<<"$1")" "$db" || return 1
		;;
	esac
	return 0
}

# The servers stay the same files (hard links), as on a machine, where the
# script asks each one once
copy() { # FROM TO
	mkdir -p "$2/opt/neopbx"
	cp -al "$1/opt/neopbx/bin" "$2/opt/neopbx/"
	cp -a "$1/opt/neopbx/.migrations-known" "$1"/opt/neopbx/*state* "$2/opt/neopbx/" 2>/dev/null
	cp -a "$1/etc" "$1/var" "$1/model" "$1/usr" "$2/"
}

key() {
	local have
	read -r have _ <"$D/neopbx.db"
	echo "$(is "$B") $(is "$B.prev") $(is "$B.older") $have $(said runs) $(cat "$D/updates/ran.json" 2>/dev/null) $(sed -n 's/^  "\(from\|to\)": //p' "$K/.version.json" 2>/dev/null | tr -d '\n') $(cut -d' ' -f1 "$K/neopbx.db" 2>/dev/null)"
}

good() { # WAY: what holds after each step
	local have word v from kept
	read -r have word <"$D/neopbx.db"
	v=$(said runs)
	[ "$word" = "$(said data)" ] || fail "$1: the database holds $word, not $(said data)" "$OUT"
	if [ -z "$v" ]; then
		# 1.0.0's script brings it down. From there it may stay down when the
		# power goes, when the step fails on purpose or when it is refused;
		# every other step has to bring a server up
		case "$RAN|${1##* > }|$OUT" in
		*"|rollback of 1.0.0's script|"* | "|cut"* | "|failed"* | "|update"*"cannot open the database"*) ;;
		*) fail "$1: nothing runs" "$OUT" ;;
		esac
	fi
	[ ! -e "$D/neopbx.db.undo" ] || [ -z "$v" ] || [[ $1 == *cut* ]] || fail "$1: neopbx.db.undo is left"
	if [ -f "$K/neopbx.db" ]; then
		from=$(copy_info from)
		read -r have kept <"$K/neopbx.db"
		[ -z "$from" ] || [ "$have" -le "$(known "$from")" ] || fail "$1: the kept database has $have migrations, $from opens $(known "$from")" "$OUT"
		[ "$kept" = "$(said kept)" ] || fail "$1: the kept database holds $kept, not $(said kept)" "$OUT"
	fi
	# What a message names has to help
	local named here=$R there
	while read -r named; do
		[ -n "$named" ] || continue
		there=$(mktemp -d -p "$walk")
		copy "$here" "$there"
		use "$there"
		[[ $named != update* ]] || named="update 1.2.0"
		named=$(script "$named")
		[ -s "$there/model/runs" ] || fail "$1: a message names a step that leaves nothing running" "$OUT
-- that step:
$named"
		use "$here"
		rm -rf "$there"
	done < <(grep -oE 'neopbx\.sh (rollback --with-database|rollback|update --download)' <<<"$OUT" | sed 's/^neopbx.sh //' | sort -u)
}

STEPS=("update" "update to the newest" "failed update" "rollback" "rollback --with-database" "failed rollback" "rollback of 1.0.0's script"
	"cut 1" "cut 2" "cut 3" "cut 4" "cut 5" "cut 6" "cut 7" "cut 2 plain" "cut 3 plain")

# try FOLDER WAY STEP TO: one step from a state, checked; TO gets the state
try() {
	copy "$1" "$4"
	use "$4"
	RAN=$(said runs)
	if step_is "$3"; then
		good "${2:+$2 > }$3"
		key >"$4/key"
		echo "${2:+$2 > }$3" >"$4/way"
	else
		rm -rf "$4"
	fi
}

use "$walk/start"
mkdir -p "$R/opt/neopbx/bin" "$D" "$R/etc/neopbx" "$R/model" "$R/usr/local/bin"
: >"$R/etc/neopbx/neopbx.env"
ln "$walk/s1.0.0" "$B"
echo "1 at-first" >"$D/neopbx.db"
echo 0 >"$R/model/count"
echo 0 >"$R/model/clock"
(stubs; state_set server_version 1.0.0)
starts 1.0.0
echo "" >"$R/way"

# Level by level: a state is the same whatever way led there, so the steps
# from it are taken once
declare -A SEEN
states=0 taken=0 level=("$walk/start")
for ((left = ${WALK_STEPS:-4}; left > 0 && ${#level[@]} > 0; left--)); do
	n=0
	for from in "${level[@]}"; do
		for s in "${STEPS[@]}"; do
			n=$((n + 1))
			while [ "$(jobs -rp | wc -l)" -ge "${WALK_JOBS:-4}" ]; do wait -n; done
			try "$from" "$(cat "$from/way")" "$s" "$walk/$left.$n" &
		done
	done
	wait
	level=()
	for ((i = 1; i <= n; i++)); do
		to=$walk/$left.$i
		[ -f "$to/key" ] || continue
		taken=$((taken + 1))
		k=$(cat "$to/key")
		[ -z "${SEEN[$k]:-}" ] || continue
		SEEN[$k]=1
		states=$((states + 1))
		level+=("$to")
	done
done
cat "$walk"/failed.* 2>/dev/null
echo "$taken steps through $states states"
if [ "$states" -lt "${WALK_STATES:-10}" ]; then
	echo "FAIL too few states"
	exit 1
fi
! compgen -G "$walk/failed.*" >/dev/null
