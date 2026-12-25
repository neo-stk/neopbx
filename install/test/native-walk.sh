#!/bin/bash
#
# Every way of up to four steps through updates and rollbacks of the native
# install, with neopbx.sh's own functions and servers that are scripts
# (docs/updates.md, "Ways through updates and rollbacks").
#
#   install/test/native-walk.sh [same|cuts-update|cuts-rollback|other|mute]...
#
# same: the database is on the disk of the data folder. cuts-update and
# cuts-rollback: the same, with the power gone in one of the first two steps, an
# update or a rollback. other: on another disk.
# In every part but other, 1.1.0 is 1.1.0-rc.2 as it was released, with its own
# rule for a first start: the older, the middle and the newer server of the ways.
# mute: the server 1.1.1 does not say what it has or what a database has.
# Without a part all five run side by side, several one after the other. The
# last two walk three steps, with the power gone in the first two as well.
#
# Every start of a server that comes up leaves its own mark in its database. A
# step is wrong when a mark is gone everywhere, except when the script said that
# it is lost and got the older version up, when nothing runs any more, when the
# server that runs does not hold what it held, or when the version named with
# the kept database cannot open it. Each command that a message names is
# carried out on a copy of that state and has to get a server up.

# The servers are scripts written with echo: their text expands when they run
# shellcheck disable=SC2001,SC2016,SC2028
set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
if [ $# -gt 1 ]; then
	bad=0
	for part in "$@"; do "$here/$(basename "$0")" "$part" || bad=1; done
	exit "$bad"
fi
if [ $# = 0 ]; then
	bad=0 pids=()
	for part in same cuts-update cuts-rollback other mute; do
		"$here/$(basename "$0")" "$part" &
		pids+=($!)
	done
	for pid in "${pids[@]}"; do wait "$pid" || bad=1; done
	exit "$bad"
fi
part=$1
walk=$(mktemp -d)
# shellcheck source=install/neopbx.sh
. "$here/../neopbx.sh"
set +e
trap - ERR
trap 'rm -rf "$walk"' EXIT
fail() {
	{
		echo "FAIL $part: $1"
		[ -z "${2:-}" ] || sed 's/^/       /' <<<"$2"
	} >>"$walk/failed.$BASHPID"
}

known() { case "$1" in 1.0.0) echo 1 ;; 1.1.0 | 1.1.1) echo 3 ;; 1.2.0) echo 4 ;; *) echo 0 ;; esac; }
after() { case "$1" in 1.0.0) echo 1.1.0 ;; 1.1.0) echo 1.1.1 ;; 1.1.1) echo 1.2.0 ;; esac; }
mute() { [ "$part" = mute ] && [ "$1" = 1.1.1 ]; }
rc2() { [ "$part" != other ] && [ "$1" = 1.1.0 ]; }

# server FILE VERSION: a script that knows its version and its migrations. A
# database is a file with the number of its migrations and the marks. 1.0.0
# and 1.1.0-rc.2 answer like those releases.
server() {
	local n
	n=$(known "$2")
	{
		cat <<EOF
#!/bin/bash
[ "\$1" != version ] || { echo "neopbx-server $2"; exit 0; }
[ "\$1 \$2" != "update room" ] || [ "$2" = 1.0.0 ] || { printf 'copy=server\nneed=1\nfree=2\n'; exit 0; }
EOF
		! mute "$2" || echo '[ "$1" = env ] && exit 0; exit 1'
		[ "$2" = 1.0.0 ] || rc2 "$2" || echo '[ "$1 $2" != "update migrations" ] || { read -r have _ <"$3" && echo "$have"; exit; }'
		cat <<EOF
[ "\$1" = migrate ] || exit 2
db=\${NEOPBX_DATABASE_URL#sqlite://}
[ -n "\$db" ] || db=\${NEOPBX_ENV_FILE:+\$(cat "\${NEOPBX_ENV_FILE%/etc/*}/model/db")}
have=0
[ -z "\$db" ] || read -r have _ <"\$db"
if [ "\${2:-}" != --status ]; then
	[ "\$have" -gt $n ] || exit 0
	echo "neopbx-server: the database was set up by a newer release of NeoPBX" >&2
	exit 1
fi
# Asking opens the file, which changes its header
[ -z "\$db" ] || echo "\$db" >>"$walk/asked"
[ -z "\$db" ] || [ ! -f "\$db" ] || touch "\$db"
for ((i = 1; i <= $n; i++)); do
	[ "\$i" -le "\$have" ] && s="applied 2026-12-24" || s=pending
	printf '%04d_step  %s\n' "\$i" "\$s"
done
EOF
		[ "$2" != 1.2.0 ] || echo 'for ((; i <= have; i++)); do printf "%04d_step  applied 2026-12-24, by a newer release\n" "$i"; done'
	} >"$1"
	chmod 0755 "$1"
}
for v in 1.0.0 1.1.0 1.1.1 1.2.0; do server "$walk/s$v" "$v"; done

# What the machine is made of. $R/model holds what the test follows
use() {
	# shellcheck disable=SC2034 # neopbx.sh's
	R=$1 ROOT=$1
	D=$R/var/lib/neopbx B=$R/opt/neopbx/bin/neopbx-server K=$R/var/lib/neopbx/before-update
	DB=$D/neopbx.db
	[ "$part" != other ] || DB=$R/disk/neopbx.db
	mkdir -p "$R/model"
	echo "$DB" >"$R/model/db"
	[ "$part" != other ] || echo "NEOPBX_DATABASE_URL=sqlite:///disk/neopbx.db" >"$R/etc/neopbx/neopbx.env"
}
is() { [ ! -f "$1" ] || sed -n '2s/.*neopbx-server \([0-9.]*\)".*/\1/p' "$1"; }
said() { cat "$R/model/$1" 2>/dev/null; }
marks() { cat "$@" 2>/dev/null | cut -d' ' -f2- | tr ' ' '\n' | grep . | sort -u; }
all_marks() { marks "$DB" "$DB".* "$D"/before-update*/neopbx.db*; }

# starts VERSION: what a start of the server does with its database
# (serve_update.go, dbupdate.Decide). DIES comes not up. 1.1.0-rc.2 goes by the
# names alone: with an older server beside it or in ran.json, and ran.json not
# naming itself, it takes the database for that one's, whatever it holds. It
# also removes <database>.undo, before it knows whether it comes up.
starts() {
	local v=$1 p="" have old n from="" keep=false ran
	: >"$R/model/runs"
	[ -x "$B" ] || return 1
	[ "$v" = 1.0.0 ] || rm -f "$DB".update*
	! rc2 "$v" || rm -f "$DB".undo*
	read -r have old <"$DB" || return 1
	[ "$have" -le "$(known "$v")" ] || return 1
	[ ! -f "$B.prev" ] || p=$(is "$B.prev")
	[[ -n $p && $p < $v ]] || p=""
	ran=$(sed -n 's/^{"version": "\(.*\)"}$/\1/p' "$D/updates/ran.json" 2>/dev/null)
	if rc2 "$v"; then
		from=$p
		[ -n "$p" ] || [[ ! ( -n $ran && $ran < $v ) ]] || from=$ran
		if [ "$have" -lt "$(known "$v")" ] || { [ -n "$from" ] && [ "$ran" != "$v" ]; }; then keep=true; fi
	fi
	! mute "$p" || p=""
	if [ "$v" != 1.0.0 ] && ! rc2 "$v" && { [ "$have" -lt "$(known "$v")" ] || [ "$ran" != "$v" ]; }; then
		if [ -n "$p" ] && [ "$(known "$p")" -ge "$have" ]; then
			keep=true from=$p
		elif [ "$have" -lt "$(known "$v")" ] && [ ! -f "$K/neopbx.db" ]; then
			keep=true
		fi
	fi
	[ "$v" != "${DIES:-}" ] || return 1
	if [ "$keep" = true ]; then
		rm -rf "$K"
		mkdir -p "$K"
		cp "$DB" "$K/neopbx.db"
		n=$(($(said clock) + 1))
		echo "$n" >"$R/model/clock"
		printf '{\n  "from": "%s",\n  "to": "%s",\n  "at": "2026-12-24T12:%02d:00Z",\n  "file": "neopbx.db",\n  "inode": 1,\n  "settled": "2026-12-24T13:00:00Z"\n}\n' "$from" "$v" "$n" >"$K/.version.json"
		# What a released script and server do together is not ours to judge
		[ "${RELEASED:-}" != yes ] || cp "$K/.version.json" "$R/model/theirs"
	fi
	n=$(($(said count) + 1))
	echo "$n" >"$R/model/count"
	echo "$(known "$v") $old $v-$n" >"$DB.new" && command mv "$DB.new" "$DB"
	[ "$v" = 1.0.0 ] || { mkdir -p "$D/updates"; echo "{\"version\": \"$v\"}" >"$D/updates/ran.json"; }
	echo "$v" >"$R/model/runs"
}

# The script's surroundings
# shellcheck disable=SC2329 # the script's functions call them
stubs() {
	need_root() { :; }
	need_systemd() { :; }
	need_installed() { :; }
	chown() { :; }
	sync() { :; }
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
	wait_server() {
		# LATE is a new version that comes up right after the script gave up
		[ "$(is "$B")" != "${LATE:-}" ] || { LATE="" && return 1; }
		active && ok "The server is up"
	}
	# Every name with the time gets a later one
	date() {
		[[ $* == *%Y%m%dT* ]] || { command date "$@"; return; }
		echo $(($(said clock) + 1)) >"$R/model/clock"
		printf '20261224T%06dZ\n' "$(said clock)"
	}
	[ "$part" != other ] || same_disk() { return 1; }
	systemctl() {
		case "$1" in
		start | enable) starts "$(is "$B")" ;;
		stop) : >"$R/model/runs" ;;
		esac
		return 0
	}
	# shellcheck disable=SC2034 # neopbx.sh's
	ASSUME_YES=true
}

# script COMMAND: one command of neopbx.sh. CUT is the number of the change of
# a file before which the power goes, 0 for none
script() {
	(
		stubs
		MAIN=$BASHPID CHANGES=0
		change() { # FILES: counts when one of them is there
			local f
			[ "$BASHPID" = "$MAIN" ] || return 0
			for f in "$@"; do
				[[ $f == /* ]] && [ -e "$f" ] || continue
				CHANGES=$((CHANGES + 1))
				[ "$CHANGES" != "${CUT:-0}" ] || exit 99
				return 0
			done
		}
		if [ "${CUT:-0}" != 0 ]; then
			# shellcheck disable=SC2329
			mv() { change "$@"; command mv "$@"; }
			# shellcheck disable=SC2329
			ln() { change "$@"; command ln "$@"; }
			# shellcheck disable=SC2329
			rm() { change "$@"; command rm "$@"; }
			# shellcheck disable=SC2329
			cp() { change "$@"; command cp "$@"; }
		fi
		# shellcheck disable=SC2034 # neopbx.sh's
		WITH_DATABASE=false UNDO=false
		case "$1" in
		"rollback --with-database") WITH_DATABASE=true cmd_rollback ;;
		"rollback --undo") UNDO=true cmd_rollback ;;
		rollback) cmd_rollback ;;
		update*)
			# shellcheck disable=SC2034 # neopbx.sh's
			NEW_SERVER=$walk/s${1#update } NEW_SERVER_VERSION=${1#update }
			put_right
			update_server
			;;
		esac
	) 2>&1
}

# old_script NAME'S COMMAND: 1.0.0's own script, which looks at nothing, or the
# plain rollback of 1.1.0-rc.2's to an older server, which removes ran.json too
old_script() {
	local d=$K RELEASED=yes of=${1%%"'s "*}
	set -- "${1#*"'s "}"
	if [ "$of" = rc.2 ]; then
		rc2 "$(is "$B")" && [ -f "$B.prev" ] && [ "$(is "$B.prev")" = 1.0.0 ] || return 1
		rm -f "$D/updates/ran.json"
	fi
	: >"$R/model/runs"
	case "$1" in
	rollback*)
		[ -f "$B.prev" ] || return 1
		[ "$1" = rollback ] || [ -d "$d" ] || return 1
		command mv "$B" "$B.swap" && command mv "$B.prev" "$B" && command mv "$B.swap" "$B.prev"
		if [ "$1" != rollback ] && [ -f "$d/neopbx.db" ]; then
			rm -f "$DB"
			cp "$d/neopbx.db" "$DB"
		fi
		;;
	update)
		rm -rf "$d"
		mkdir -p "$d"
		cp "$DB" "$d/"
		cp "$B" "$B.prev.tmp" && command mv "$B.prev.tmp" "$B.prev"
		command ln -f "$walk/s1.1.0" "$B"
		;;
	esac
	starts "$(is "$B")"
	return 0
}

# step_is NAME: does it; false when it is none here
OUT="" RC=0
step_is() {
	local v to name=$1 CUT=0 DIES="" LATE=""
	v=$(is "$B") OUT="" RC=0
	if [[ $name == "cut "* ]]; then
		CUT=${name#cut } CUT=${CUT%%:*}
		name=${name#*: }
	fi
	case "$name" in
	update | "failed update" | "late update" | "update to the newest")
		to=$(after "$v")
		[ "$name" != "update to the newest" ] || to=1.2.0
		[ -n "$to" ] && [ "$to" != "$v" ] || return 1
		[ "$name" != "failed update" ] || DIES=$to
		[ "$name" != "late update" ] || LATE=$to
		OUT=$(script "update $to")
		RC=$?
		;;
	rollback*)
		OUT=$(script "$name")
		RC=$?
		;;
	"failed rollback")
		[ -f "$B.prev" ] || return 1
		DIES=$(is "$B.prev")
		[ "$DIES" != "$v" ] || return 1
		OUT=$(script "rollback --with-database")
		RC=$?
		;;
	*"'s "*) old_script "$name" || return 1 ;;
	restart) starts "$v" ;;
	esac
	if [ "$CUT" != 0 ]; then
		[ "$RC" = 99 ] || return 1
		# The machine starts again
		DIES=""
		starts "$(is "$B")"
	fi
	return 0
}

# The servers stay the same files (hard links), as on a machine, where the
# script asks each one once
copy() { # FROM TO
	mkdir -p "$2/opt/neopbx"
	cp -al "$1/opt/neopbx/bin" "$2/opt/neopbx/"
	cp -a "$1/opt/neopbx/.migrations-known" "$1/opt/neopbx/state" "$2/opt/neopbx/" 2>/dev/null
	cp -a "$1/etc" "$1/var" "$1/model" "$1/usr" "$2/"
	[ ! -d "$1/disk" ] || cp -a "$1/disk" "$2/"
}

key() {
	local f
	echo "$(is "$B") $(is "$B.prev") $(is "$B.older") $(is "$B.next") $(is "$B.swap") $(said runs) $(cat "$D/updates/ran.json" 2>/dev/null) $(sed -n 's/^  "\(from\|to\)": //p' "$K/.version.json" 2>/dev/null | tr -d '\n')"
	for f in "$DB" "$DB".* "$D"/before-update*/neopbx.db; do
		[ ! -f "$f" ] || echo "$(sed 's/-rollback-.*//' <<<"${f#"$R"}") $(cut -d' ' -f1 "$f")"
	done
}

good() { # WAY RAN MARKS HELD KEPT NEWEST: what holds after each step
	local name=${1##* > } v gone from have
	v=$(said runs)
	[[ $name != *"'s "* ]] || return 0
	# A message says what is lost, and the older version came up. --undo loses
	# nothing: what was in place lies beside
	gone=$(comm -23 <(echo "$3") <(all_marks))
	if [ -n "$gone" ] && ! { grep -q 'What came since then is lost\|wrote in the meantime is lost' <<<"$OUT" && [[ $name != *--undo ]] && [ -n "$v" ] && grep -q 'The server is up' <<<"$OUT"; }; then
		fail "$1: lost $(tr '\n' ' ' <<<"$gone")" "$OUT"
	fi
	if [ -z "$v" ]; then
		if [ -n "$2" ] && mute "$2" && [ "$name" = "late update" ]; then
			# The new version kept no copy, since the one before does not say
			# whether it opens the database. The message has to name the way
			grep -q 'neopbx\.sh rollback' <<<"$OUT" || fail "$1: nothing runs, and no message says what helps" "$OUT"
		elif [ -n "$2" ]; then
			fail "$1: nothing runs" "$OUT"
		elif [[ $name != "cut "* && $name != "failed "* && $name != restart ]] && ! grep -q 'neopbx\.sh \(rollback\|update\)' <<<"$OUT"; then
			fail "$1: it stays down, and no message says what helps" "$OUT"
		fi
	elif [ "$RC" != 99 ] && ! { { [ "$RC" = 0 ] && [[ $name == rollback\ --* || $name == "failed rollback" ]]; } || [ "$name" = "late update" ]; }; then
		# Only a rollback with a database that went through changes the data
		gone=$(comm -23 <(echo "$4") <(marks "$DB"))
		[ -z "$gone" ] || fail "$1: the server runs without $(tr '\n' ' ' <<<"$gone")" "$OUT"
	fi
	# --undo takes back the newest of those that a cut left
	if [[ $name == *--undo && $RC = 0 ]]; then
		gone=$(comm -23 <(echo "$6") <(marks "$DB"))
		[ -z "$gone" ] || fail "$1: it took another one than that with $(tr '\n' ' ' <<<"$gone")" "$OUT"
	fi
	if [ -f "$K/neopbx.db" ]; then
		from=$(copy_info from)
		read -r have _ <"$K/neopbx.db"
		if [ -n "$from" ] && [ "$have" -gt "$(known "$from")" ] && ! cmp -s "$K/.version.json" "$R/model/theirs"; then
			fail "$1: the kept database has $have migrations, $from opens $(known "$from")" "$OUT"
		fi
		if [ "$5" = "$(cat "$K/.version.json" 2>/dev/null)" ] && grep -q "$K/neopbx.db" "$walk/asked" 2>/dev/null; then
			fail "$1: a server was asked on the kept database itself" "$OUT"
		fi
	fi
	[ -f "$B.prev" ] || [ ! -f "$R/model/had-prev" ] || [ "$RC" = 99 ] || [ "$name" = restart ] || fail "$1: no binary from before" "$OUT"
	# What a message names has to help
	local named here=$R there
	while read -r named; do
		[ -n "$named" ] || continue
		# Once for each state
		mkdir "$walk/named-$(key | cat - <(echo "$named") | cksum | tr -d ' ')" 2>/dev/null || continue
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
	done < <(grep -oE 'neopbx\.sh (rollback --with-database|rollback --undo|rollback|update --download)' <<<"$OUT" | sed 's/^neopbx.sh //' | sort -u)
}

# try FOLDER WAY STEP TO: one step from a state, checked; TO gets the state
try() {
	copy "$1" "$4"
	use "$4"
	local ran had held kept newest
	# The set-aside one with the highest number in a mark
	newest=$(for f in "$DB".before-rollback-*; do [[ ! -f $f || $f == *.undone ]] || echo "$(marks "$f" | sed 's/.*-//' | sort -n | tail -n 1) $f"; done | sort -n | tail -n 1 | cut -d' ' -f2-)
	[ -z "$newest" ] || newest=$(marks "$newest")
	ran=$(said runs) had=$(all_marks) held=$(marks "$DB") kept=$(cat "$K/.version.json" 2>/dev/null)
	[ ! -f "$B.prev" ] || : >"$R/model/had-prev"
	if step_is "$3"; then
		good "${2:+$2 > }$3" "$ran" "$had" "$held" "$kept" "$newest"
		key >"$4/key"
		echo "${2:+$2 > }$3" >"$4/way"
	else
		rm -rf "$4"
	fi
}

STEPS=("update" "update to the newest" "failed update" "rollback" "rollback --with-database" "rollback --undo" "failed rollback"
	"late update" "1.0.0's rollback" "1.0.0's rollback --with-database" "1.0.0's update" "rc.2's rollback" "restart")
CUT_UPDATES=("update" "failed update")
CUT_ROLLBACKS=("rollback" "rollback --with-database" "failed rollback" "rollback --undo")
case "$part" in
cuts-update) CUT_STEPS=("${CUT_UPDATES[@]}") ;;
cuts-rollback) CUT_STEPS=("${CUT_ROLLBACKS[@]}") ;;
*) CUT_STEPS=("${CUT_UPDATES[@]}" "${CUT_ROLLBACKS[@]}") ;;
esac

# try_cuts FOLDER WAY STEP TO: the step with the power gone before each change
# of a file it makes, until it is through before that
try_cuts() {
	local i=1
	while try "$1" "$2" "cut $i: $3" "$4.$i" && [ -d "$4.$i" ]; do i=$((i + 1)); done
}

mkdir -p "$walk/start/opt/neopbx/bin" "$walk/start/var/lib/neopbx" "$walk/start/etc/neopbx" "$walk/start/usr/local/bin"
[ "$part" != other ] || mkdir -p "$walk/start/disk"
: >"$walk/start/etc/neopbx/neopbx.env"
use "$walk/start"
ln "$walk/s1.0.0" "$B"
echo "1 at-first" >"$DB"
echo 0 >"$R/model/count"
echo 0 >"$R/model/clock"
(stubs; state_set server_version 1.0.0)
starts 1.0.0
echo "" >"$R/way"

# Level by level: a state is the same whatever way led there, so the steps
# from it are taken once. The power goes in the first two steps, and each state
# that leaves behind is walked on.
declare -A SEEN
states=0 taken=0 level=("$walk/start") steps=${WALK_STEPS:-4}
room() { while [ "$(jobs -rp | wc -l)" -ge "${WALK_JOBS:-2}" ]; do wait -n; done; }
case "$part" in
same) WALK_CUT_DEPTH=0 ;;
other | mute) steps=${WALK_STEPS:-3} ;;
esac
for ((depth = 1; depth <= steps && ${#level[@]} > 0; depth++)); do
	n=0
	for from in "${level[@]}"; do
		way=$(cat "$from/way")
		# The part "same" goes on from where no power was cut
		[[ $part != cuts* ]] || [ "$depth" -le 2 ] || [[ $way == *cut* ]] || continue
		for s in "${STEPS[@]}"; do
			n=$((n + 1))
			room
			try "$from" "$way" "$s" "$walk/$depth.$n" &
		done
		[ "$depth" -le "${WALK_CUT_DEPTH:-2}" ] || continue
		# Not again from what a cut left
		[[ $way != *cut* ]] || continue
		for s in "${CUT_STEPS[@]}"; do
			n=$((n + 1))
			room
			try_cuts "$from" "$way" "$s" "$walk/$depth.$n" &
		done
	done
	wait
	level=()
	for to in "$walk/$depth".*; do
		[ -f "$to/key" ] || continue
		taken=$((taken + 1))
		k=$(cat "$to/key")
		if [ -n "${SEEN[$k]:-}" ]; then
			rm -rf "$to"
			continue
		fi
		SEEN[$k]=1
		states=$((states + 1))
		level+=("$to")
	done
done
# Two rollbacks cut off, one after the other: two databases lie beside
if [ "$part" = cuts-rollback ]; then
	two=0
	for ((i = 6; i <= 14; i++)); do
		from=$walk/start way="" n=0
		for s in "update" "cut $i: rollback --with-database" "update to the newest" "cut $i: rollback --with-database" "rollback --undo"; do
			n=$((n + 1))
			try "$from" "$way" "$s" "$walk/two.$i.$n"
			[ -d "$walk/two.$i.$n" ] || break
			from=$walk/two.$i.$n way=${way:+$way > }$s
			use "$from"
			[ "$n" != 4 ] || [ "$(find "$D" -name 'neopbx.db.before-rollback-*' | wc -l)" -lt 2 ] || two=$((two + 1))
		done
	done
	[ "$two" -gt 0 ] || { echo "FAIL $part: never two databases beside" >"$walk/failed.two"; }
fi
cat "$walk"/failed.* 2>/dev/null
echo "$part: $taken steps through $states states"
if [ "$states" -lt "${WALK_STATES:-10}" ]; then
	echo "FAIL $part: too few states"
	exit 1
fi
! compgen -G "$walk/failed.*" >/dev/null
