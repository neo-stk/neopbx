#!/usr/bin/env bash
# The fax printer at sign-in with a real cupsd (#1081, docs/desktop-fax.md):
# the program starts as the account with the secret from the account's key
# store; with no app, a printout stays in CUPS's queue and the program opens
# the app's link; once an app follows the program's channel, CUPS hands the
# printout over. Nothing of the secret or the printout goes into its log.
#
#   fax-background-cups.sh <the printer program>     (as an administrator with sudo)
set -euo pipefail
prog=$1
fail() {
	echo "FAIL: $*"
	exit 1
}
check_elevated() {
	local root_dir rc=0
	root_dir=$(mktemp -d)
	sudo env HOME="$root_dir" XDG_CONFIG_HOME="$root_dir" timeout 5 "$prog" "$@" --dir "$root_dir/printer" </dev/null >/dev/null || rc=$?
	[ "$rc" = 4 ] || fail "an elevated $* returned $rc instead of 4"
	sudo test ! -e "$root_dir/printer" || fail "elevated startup touched the printer folder"
	rmdir "$root_dir"
}
check_elevated run --background
check_elevated background on
u=faxbg
id "$u" >/dev/null 2>&1 || sudo useradd -m -d /srv/faxbg "$u"
home=$(getent passwd "$u" | cut -d: -f6)
dir=$home/.config/NeoPBX/fax-printer
# sudo keeps the caller's HOME and XDG_CONFIG_HOME on the runners: the program finds the sign-in folder by them
as() { sudo -u "$u" env HOME="$home" XDG_CONFIG_HOME="$home/.config" PATH="$home/bin:$PATH" "$@" </dev/null; }
# The system's opener, as the program finds it: here it only notes what it was asked to open
as mkdir -p "$home/bin"
printf '#!/bin/sh\necho "$@" >> %s/opened\n' "$home" | sudo -u "$u" tee "$home/bin/xdg-open" >/dev/null
as chmod 755 "$home/bin/xdg-open"
# The printer's folder, as the app's first add leaves it: the account alone is refused
secret=$(head -c 32 /dev/urandom | base64 | tr '+/' '-_' | tr -d '=\n' | tr 'A-Z' 'a-z')
out=$(printf '%s\n' "$secret" | sudo -u "$u" env HOME="$home" XDG_CONFIG_HOME="$home/.config" "$prog" add --dir "$dir" || true)
[[ $out == *needs-admin* ]] || fail "the account added its queue alone: $out"
# The admin prompt with a new secret, which the account keeps (no Secret Service here: its 0600 file)
setstate() { as sh -c "jq $1 '$dir/state.json' > '$dir/state.new' && mv '$dir/state.new' '$dir/state.json'"; }
setstate "'.registered=true'"
# cupsd asks the account's printer what it is while the queue goes in
printf '{"secret":"%s"}\n' "$secret" | sudo -u "$u" env HOME="$home" XDG_CONFIG_HOME="$home/.config" "$prog" background on --from-stdin --dir "$dir" >/dev/null
for _ in $(seq 1 50); do sudo test -f "$dir/agent.json" && break; sleep 0.2; done
out=$(printf '%s\n' "$secret" | sudo env PKEXEC_UID="$(id -u "$u")" "$prog" cups-setup add --dir "$dir")
queue=$(sed -n 's/.*"queue":"\([^"]*\)".*/\1/p' <<<"$out")
[ -n "$queue" ] || fail "no queue: $out"
setstate "--arg q $queue '.queue=\$q'"
first=$(sudo cat "$dir/agent.json")
curl -sf -X POST -H "Authorization: Bearer $(jq -r .token <<<"$first")" "http://127.0.0.1:$(jq -r .port <<<"$first")/app/agent/quit" >/dev/null
for _ in $(seq 1 50); do sudo test -f "$dir/agent.json" || break; sleep 0.2; done
# The next sign-in: the program starts as the account, as its autostart entry starts it (here with
# every request logged, to show none of them carries the secret or the printout)
as touch "$home/program.log"
# (the log is opened by the account: the runner may not write into its home)
sudo -u "$u" env HOME="$home" XDG_CONFIG_HOME="$home/.config" PATH="$home/bin:$PATH" sh -c 'exec "$0" run --background --debug --dir "$1" 2>>"$2"' "$prog" "$dir" "$home/program.log" </dev/null >/dev/null &
for _ in $(seq 1 50); do sudo test -f "$dir/agent.json" && break; sleep 0.2; done
# Turning it on, with the settings the app passes, keeps the one that runs and adds the entry
as "$prog" background on --dir "$dir" --media=letter --icons="$(dirname "$prog")/icons" >/dev/null || fail "background on failed"
entry=$home/.config/autostart/org.neopbx.fax-printer.desktop
sudo grep -q '"--media=letter"' "$entry" || fail "no autostart entry with the paper: $(sudo cat "$entry" 2>&1)"
info=$(sudo cat "$dir/agent.json")
[ "$(sudo stat -c '%a %U' "$dir/agent.json")" = "600 $u" ] || fail "agent.json is not the account's only"
pid=$(jq -r .pid <<<"$info")
port=$(jq -r .port <<<"$info")
token=$(jq -r .token <<<"$info")
[ "$(ps -o user= -p "$pid")" = "$u" ] || fail "the program does not run as the account"
api() { curl -sf -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app$1"; }
apipost() { curl -sf -H "Authorization: Bearer $token" -d "$2" "http://127.0.0.1:$port/app$1"; }
# Printed while the app is closed
echo "printed while NeoPBX was closed" >/tmp/neopbx-fax-background.txt
chmod 644 /tmp/neopbx-fax-background.txt
sudo -u "$u" lp -d "$queue" /tmp/neopbx-fax-background.txt </dev/null >/dev/null
for _ in $(seq 1 60); do sudo test -s "$home/opened" && break; sleep 1; done
sudo grep -qx "neopbx-fax://printouts" "$home/opened" || fail "the app was not opened: $(sudo cat "$home/opened" 2>/dev/null)"
[ "$(api /printouts | jq length)" = 0 ] || fail "the program took a printout with no app there"
lpstat -o "$queue" | grep -q . || fail "the printout is not in CUPS's queue"
[ "$(api /printer | jq .waiting.count)" = 1 ] || fail "the program does not say what waits"
# An app follows the channel: CUPS's next try hands the printout over
curl -sf -H "Authorization: Bearer $token" -d '{"want":true}' "http://127.0.0.1:$port/app/printer" | jq -e '.state == "ready" and .waiting.count == 1' > /dev/null || fail "the waiting job was not offered on activation"
curl -sN -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/events" >/dev/null &
follower=$!
for _ in $(seq 1 120); do [ "$(api /printouts | jq length)" = 1 ] && break; sleep 1; done
[ "$(api /printouts | jq length)" = 1 ] || fail "the printout did not come once the app was there"
api /printouts | jq -e '.[0].offer_only == true' >/dev/null || fail "the waiting printout could open by itself"
kill "$follower"
if as "$prog" background off --dir "$dir" >/dev/null 2>&1; then fail "the program stopped with a page still waiting"; fi
sudo test -f "$entry" || fail "the entry went away with a page still waiting"
page=$(api /printouts | jq -r '.[0].id')
curl -sf -X DELETE -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/printouts/$page" >/dev/null
# Signed out of every phone system with a print waiting, the app closed, the session ends (P145): the
# program holds the print in CUPS before it goes, and another account on the free port gets nothing
sudo -u "$u" lp -d "$queue" /tmp/neopbx-fax-background.txt </dev/null >/dev/null
for _ in $(seq 1 30); do [ "$(api /printer | jq .waiting.count)" = 1 ] && break; sleep 1; done
apipost /printer '{"keep":true}' | jq -e '.state == "kept"' >/dev/null || fail "the queue did not stay at sign-out with a print in it"
opened=$(sudo cat "$home/opened" | wc -l)
sudo kill -TERM "$pid"
for _ in $(seq 1 50); do kill -0 "$pid" 2>/dev/null || break; sleep 0.2; done
kill -0 "$pid" 2>/dev/null && fail "the program did not end at the session's end"
sudo test -s "$dir/held-jobs.json" || fail "the waiting print was not held before the program ended"
id faxsq >/dev/null 2>&1 || sudo useradd -m faxsq
heard=$(mktemp)
chmod 666 "$heard"
sudo -u faxsq python3 -c '
import socket, sys
s = socket.socket()
s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
s.bind(("127.0.0.1", int(sys.argv[1])))
s.listen(8)
while True:
    c, _ = s.accept()
    data = c.recv(65536)
    open(sys.argv[2], "ab").write(data or b"a connection\n")
    c.close()
' "$port" "$heard" &
listener=$!
sleep 45
sudo kill "$listener" 2>/dev/null || true
pkill -u faxsq -f "socket.SOL_SOCKET" 2>/dev/null || true
if [ -s "$heard" ]; then fail "another account's listener on the free port got: $(head -c 300 "$heard" | tr -cd '[:print:]\n')"; fi
lpstat -o "$queue" | grep -q . || fail "the print left the queue while no program of the account was there"
# The next sign-in: the program answers on the port again and lets CUPS send the print, which waits
# for sign-in and opens nothing
sudo -u "$u" env HOME="$home" XDG_CONFIG_HOME="$home/.config" PATH="$home/bin:$PATH" sh -c 'exec "$0" run --background --dir "$1" 2>>"$2"' "$prog" "$dir" "$home/program.log" </dev/null >/dev/null &
for _ in $(seq 1 50); do sudo test -f "$dir/agent.json" && break; sleep 0.2; done
info=$(sudo cat "$dir/agent.json")
pid=$(jq -r .pid <<<"$info")
token=$(jq -r .token <<<"$info")
[ "$(jq -r .port <<<"$info")" = "$port" ] || fail "the program moved off the queue's port"
for _ in $(seq 1 30); do sudo test -e "$dir/held-jobs.json" || break; sleep 1; done
sudo test -e "$dir/held-jobs.json" && fail "the held print was not released"
sleep 15
[ "$(sudo cat "$home/opened" | wc -l)" = "$opened" ] || fail "the app was opened while the person was signed out"
apipost /printer '{"want":true}' >/dev/null
curl -sN -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/events" >/dev/null &
follower=$!
for _ in $(seq 1 120); do [ "$(api /printouts | jq length)" = 1 ] && break; sleep 1; done
[ "$(api /printouts | jq length)" = 1 ] || fail "the held print did not come after sign-in"
api /printouts | jq -e '.[0].offer_only == true' >/dev/null || fail "the held print could open by itself"
kill "$follower"
page=$(api /printouts | jq -r '.[0].id')
curl -sf -X DELETE -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/printouts/$page" >/dev/null
# Off: the entry goes and the program ends
as "$prog" background off --dir "$dir" >/dev/null || fail "background off failed"
sudo test -f "$entry" && fail "the autostart entry stayed"
for _ in $(seq 1 30); do kill -0 "$pid" 2>/dev/null || break; sleep 0.2; done
kill -0 "$pid" 2>/dev/null && fail "the program still runs"
sudo test -f "$dir/agent.json" && fail "agent.json stayed"
sudo test -f "$dir/secret" && fail "the sign-in copy of the queue value stayed"
# Its log says nothing of the secret or the printout
log=$(sudo cat "$home/program.log")
grep -q . <<<"$log" || fail "nothing was logged"
if grep -qF -- "$secret" <<<"$log"; then fail "the secret is in the log"; fi
if grep -qF "printed while NeoPBX was closed" <<<"$log"; then fail "the printout is in the log"; fi
sudo env PKEXEC_UID="$(id -u "$u")" "$prog" cups-setup remove
echo "the printer at sign-in: passed"
