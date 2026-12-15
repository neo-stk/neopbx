#!/usr/bin/env bash
# The fax printer at sign-in with a real cupsd (#1081, P149, docs/desktop-fax.md):
# the program starts as the account with the secret from the account's key
# store; every print is held in CUPS's queue from the moment it is made;
# with no app the program opens the app's link and releases nothing; once
# an app follows the program's channel, the program releases the prints
# one at a time to itself. Another account that takes the port (a kill, a
# restart, before the program starts) gets nothing. Nothing of the secret
# or the printout goes into its log.
#
#   fax-background-cups.sh <the printer program>     (as an administrator with sudo)
set -euo pipefail
prog=$1
fail() {
	echo "FAIL: $*"
	# What the program said, and which copies of it run (nothing of the secret or a printout is in them)
	if [ -n "${home:-}" ]; then
		sudo tail -n 40 "$home/program.log" 2>/dev/null || true
		sudo tail -n 20 "$dir/agent.log" 2>/dev/null || true
		pgrep -a -f 'neopbx-fax-printer run' || true
	fi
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
held() { lpstat -l -o "$queue" | grep -c "job-hold-until-specified" || true; }
[ "$(held)" = 1 ] || fail "the print is not held in CUPS: $(lpstat -l -o "$queue")"
[ "$(api /printer | jq .waiting.count)" = 1 ] || fail "the program does not say what waits"
# An app follows the channel: the program releases the print to itself
curl -sf -H "Authorization: Bearer $token" -d '{"want":true}' "http://127.0.0.1:$port/app/printer" | jq -e '.state == "ready" and .waiting.count == 1' > /dev/null || fail "the waiting job was not offered on activation"
curl -sN -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/events" >/dev/null &
follower=$!
for _ in $(seq 1 120); do [ "$(api /printouts | jq length)" = 1 ] && break; sleep 1; done
[ "$(api /printouts | jq length)" = 1 ] || fail "the printout did not come once the app was there"
# The print that opened the app opens the fax window (P149)
api /printouts | jq -e '.[0].offer_only == false' >/dev/null || fail "the print that opened the app is only offered"
kill "$follower"
if as "$prog" background off --dir "$dir" >/dev/null 2>&1; then fail "the program stopped with a page still waiting"; fi
sudo test -f "$entry" || fail "the entry went away with a page still waiting"
page=$(api /printouts | jq -r '.[0].id')
curl -sf -X DELETE -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/printouts/$page" >/dev/null
# Signed out of every phone system with a print waiting, the app closed, the session ends: the print
# stays held in CUPS, and another account on the free port gets nothing
sudo -u "$u" lp -d "$queue" /tmp/neopbx-fax-background.txt </dev/null >/dev/null
for _ in $(seq 1 30); do [ "$(api /printer | jq .waiting.count)" = 1 ] && break; sleep 1; done
apipost /printer '{"keep":true}' | jq -e '.state == "kept"' >/dev/null || fail "the queue did not stay at sign-out with a print in it"
opened=$(sudo cat "$home/opened" | wc -l)
sudo kill -TERM "$pid"
for _ in $(seq 1 50); do sudo kill -0 "$pid" 2>/dev/null || break; sleep 0.2; done
sudo kill -0 "$pid" 2>/dev/null && fail "the program did not end at the session's end"
[ "$(held)" = 1 ] || fail "the waiting print is not held after the program ended"
id faxsq >/dev/null 2>&1 || sudo useradd -m faxsq
# In a folder of its own: /tmp's sticky bit (fs.protected_regular) keeps another account from writing a file it does not own
heard_dir=$(mktemp -d)
chmod 777 "$heard_dir"
heard=$heard_dir/heard
: >"$heard"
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
sleep 15
[ "$(sudo cat "$home/opened" | wc -l)" = "$opened" ] || fail "the app was opened while the person was signed out"
[ "$(held)" = 1 ] || fail "the print was released while the person was signed out"
apipost /printer '{"want":true}' >/dev/null
curl -sN -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/events" >/dev/null &
follower=$!
for _ in $(seq 1 120); do [ "$(api /printouts | jq length)" = 1 ] && break; sleep 1; done
[ "$(api /printouts | jq length)" = 1 ] || fail "the held print did not come after sign-in"
api /printouts | jq -e '.[0].offer_only == true' >/dev/null || fail "the held print could open by itself"
kill "$follower"
page=$(api /printouts | jq -r '.[0].id')
curl -sf -X DELETE -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/printouts/$page" >/dev/null
lpstat -o "$queue" | grep -q . && fail "a print stayed in the queue: $(lpstat -l -o "$queue")"
start_program() {
	sudo rm -f "$dir/agent.json"
	sudo -u "$u" env HOME="$home" XDG_CONFIG_HOME="$home/.config" PATH="$home/bin:$PATH" ${APPIMAGE:+APPIMAGE=$APPIMAGE} sh -c 'exec "$0" run --background --dir "$1" 2>>"$2"' "$prog" "$dir" "$home/program.log" </dev/null >/dev/null &
	for _ in $(seq 1 50); do sudo test -f "$dir/agent.json" && break; sleep 0.2; done
	info=$(sudo cat "$dir/agent.json")
	pid=$(jq -r .pid <<<"$info")
	port=$(jq -r .port <<<"$info")
	token=$(jq -r .token <<<"$info")
}
# Another account that binds a port as soon as it is free, and notes every request it gets
squat() {
	: >"$heard"
	sudo -u faxsq python3 -I -c '
import socket, sys, time
port, out = int(sys.argv[1]), sys.argv[2]
while True:
    s = socket.socket()
    s.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    try:
        s.bind(("127.0.0.1", port))
        break
    except OSError:
        s.close()
        time.sleep(0.001)
s.listen(8)
open(out, "a").write("bound\n")
while True:
    c, _ = s.accept()
    data = c.recv(65536)
    c.sendall(b"HTTP/1.1 401 Unauthorized\r\nWWW-Authenticate: Basic realm=\"x\"\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
    open(out, "ab").write(data or b"a connection\n")
    c.close()
' "$1" "$heard" &
	squatter=$!
}
unsquat() { sudo pkill -u faxsq -f "socket.socket" 2>/dev/null || true; sleep 0.3; }
got_nothing() { [ "$(grep -cv '^bound$' "$heard" || true)" = 0 ] || fail "$1: another account got $(grep -v '^bound$' "$heard" | head -c 300 | tr -cd '[:print:]\n')"; }
signed_in_app() {
	apipost /printer '{"want":true}' | jq -r .state
}
# Killed (kill -9, a crash) with a print waiting: another account binds the port at once, and gets
# nothing, then or with the next print. The program the system starts again moves to another port and
# runs on; a standard account learns that the set-up step points the queue there (P149)
queue_port=$port
apipost /printer '{"want":true}' >/dev/null
sudo -u "$u" lp -d "$queue" /tmp/neopbx-fax-background.txt </dev/null >/dev/null
for _ in $(seq 1 10); do [ "$(held)" = 1 ] && break; sleep 0.5; done
[ "$(held)" = 1 ] || fail "a print made with no app there is not held"
squat "$queue_port"
sudo kill -KILL "$pid"
for _ in $(seq 1 50); do grep -q bound "$heard" && break; sleep 0.1; done
grep -q bound "$heard" || fail "the other account did not get the port"
sleep 5
start_program
[ "$port" != "$queue_port" ] || fail "the program answers on the other account's port"
sleep 3
sudo kill -0 "$pid" 2>/dev/null || fail "the program ended with its port taken"
sudo -u "$u" lp -d "$queue" /tmp/neopbx-fax-background.txt </dev/null >/dev/null
[ "$(signed_in_app)" = port-taken ] || fail "the app is not told that the port is taken"
curl -sN -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/events" >/dev/null &
follower=$!
sleep 15
kill "$follower"
got_nothing "after kill -9"
[ "$(held)" = 2 ] || fail "the prints are not held while the port is another's: $(lpstat -l -o "$queue")"
[ "$(api /printouts | jq length)" = 0 ] || fail "a print came while the queue sends to another account"
# The set-up step points the queue at the program's new port: the prints come, one at a time
unsquat
printf '%s\n' "$secret" | sudo env PKEXEC_UID="$(id -u "$u")" "$prog" cups-setup add --dir "$dir" >/dev/null
# As the account: cupsd shows a queue only to who may print to it
as lpstat -v "$queue" | grep -q ":$port/" || fail "the set-up step did not point the queue at port $port: $(as lpstat -v "$queue")"
[ "$(signed_in_app)" = ready ] || fail "not ready after the set-up step"
curl -sN -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/events" >/dev/null &
follower=$!
for _ in $(seq 1 60); do [ "$(api /printouts | jq length)" = 2 ] && break; sleep 1; done
[ "$(api /printouts | jq length)" = 2 ] || fail "the held prints did not come after the set-up step"
kill "$follower"
for page in $(api /printouts | jq -r '.[].id'); do
	curl -sf -X DELETE -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/printouts/$page" >/dev/null
done
# The restart race: the program ends (an app update restarts it) and another account wins the free port
# before the new one listens; the next print goes nowhere
queue_port=$port
squat "$queue_port"
sudo kill -TERM "$pid"
for _ in $(seq 1 50); do grep -q bound "$heard" && break; sleep 0.1; done
start_program
[ "$port" != "$queue_port" ] || fail "the restarted program answers on the other account's port"
sudo -u "$u" lp -d "$queue" /tmp/neopbx-fax-background.txt </dev/null >/dev/null
signed_in_app >/dev/null
curl -sN -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/events" >/dev/null &
follower=$!
sleep 15
kill "$follower"
got_nothing "after a restart"
[ "$(held)" = 1 ] || fail "the print is not held after a restart: $(lpstat -l -o "$queue")"
unsquat
printf '%s\n' "$secret" | sudo env PKEXEC_UID="$(id -u "$u")" "$prog" cups-setup add --dir "$dir" >/dev/null
signed_in_app >/dev/null
curl -sN -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/events" >/dev/null &
follower=$!
for _ in $(seq 1 60); do [ "$(api /printouts | jq length)" = 1 ] && break; sleep 1; done
[ "$(api /printouts | jq length)" = 1 ] || fail "the held print did not come after the restart"
kill "$follower"
page=$(api /printouts | jq -r '.[0].id')
curl -sf -X DELETE -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/printouts/$page" >/dev/null
# "Open NeoPBX when something is printed" off, the app closed: the print stays in CUPS, not in the
# program's memory, and outlives the program's end
apipost /agent/mode '{"open_app":false}' >/dev/null || fail "the mode was not set"
opened=$(sudo cat "$home/opened" | wc -l)
sudo -u "$u" lp -d "$queue" /tmp/neopbx-fax-background.txt </dev/null >/dev/null
sleep 5
[ "$(api /printouts | jq length)" = 0 ] || fail "the program took a print with the setting off"
[ "$(held)" = 1 ] || fail "the print is not held with the setting off"
[ "$(sudo cat "$home/opened" | wc -l)" = "$opened" ] || fail "the app was opened with the setting off"
sudo kill -TERM "$pid"
for _ in $(seq 1 50); do sudo kill -0 "$pid" 2>/dev/null || break; sleep 0.2; done
start_program
[ "$(held)" = 1 ] || fail "the print did not outlive the program with the setting off"
apipost /agent/mode '{"open_app":true}' >/dev/null
signed_in_app >/dev/null
curl -sN -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/events" >/dev/null &
follower=$!
for _ in $(seq 1 60); do [ "$(api /printouts | jq length)" = 1 ] && break; sleep 1; done
[ "$(api /printouts | jq length)" = 1 ] || fail "the print kept with the setting off did not come"
api /printouts | jq -e '.[0].offer_only == true' >/dev/null || fail "a print from before could open by itself"
kill "$follower"
page=$(api /printouts | jq -r '.[0].id')
curl -sf -X DELETE -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/printouts/$page" >/dev/null
# An AppImage renamed between two sessions (an update by hand) is not an app that went: the queue, the
# print waiting in it, the printer's state and the entry stay, and the program runs (P149)
appimage=$home/Apps/NeoPBX-1.0.0.AppImage
as mkdir -p "$home/Apps"
as cp "$prog" "$appimage"
sudo -u "$u" env HOME="$home" XDG_CONFIG_HOME="$home/.config" APPIMAGE="$appimage" "$prog" background on --dir "$dir" </dev/null >/dev/null || fail "background on from the AppImage failed"
sudo -u "$u" lp -d "$queue" /tmp/neopbx-fax-background.txt </dev/null >/dev/null
sudo kill -TERM "$pid"
for _ in $(seq 1 50); do sudo kill -0 "$pid" 2>/dev/null || break; sleep 0.2; done
as mv "$appimage" "$home/Apps/NeoPBX-1.0.1.AppImage"
start_program
sleep 3
sudo kill -0 "$pid" 2>/dev/null || fail "the program ended at the first start without its AppImage"
as lpstat -v "$queue" >/dev/null 2>&1 || fail "the queue went with the renamed AppImage"
[ "$(held)" = 1 ] || fail "the waiting print went with the renamed AppImage"
sudo test -f "$dir/state.json" || fail "the printer's state went with the renamed AppImage"
sudo test -f "$entry" || fail "the entry went with the renamed AppImage"
as mv "$home/Apps/NeoPBX-1.0.1.AppImage" "$appimage"
signed_in_app >/dev/null
curl -sN -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/events" >/dev/null &
follower=$!
for _ in $(seq 1 60); do [ "$(api /printouts | jq length)" = 1 ] && break; sleep 1; done
kill "$follower"
page=$(api /printouts | jq -r '.[0].id')
curl -sf -X DELETE -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/printouts/$page" >/dev/null
# A queue made before every print was held by default (P149a): the account, which may not change its
# queue, learns that it needs setting up again; the set-up step gives it the default
sudo lpadmin -p "$queue" -o job-hold-until-default=no-hold
[ "$(signed_in_app)" = set-up-again ] || fail "a queue without the hold default is not set up again"
printf '%s\n' "$secret" | sudo env PKEXEC_UID="$(id -u "$u")" "$prog" cups-setup add --dir "$dir" >/dev/null
[ "$(signed_in_app)" = ready ] || fail "not ready after the set-up step gave the queue its default"
sudo -u "$u" lp -d "$queue" /tmp/neopbx-fax-background.txt </dev/null >/dev/null
for _ in $(seq 1 10); do [ "$(held)" = 1 ] && break; sleep 0.5; done
[ "$(held)" = 1 ] || fail "the queue does not hold prints after the set-up step"
cancel -a "$queue" 2>/dev/null || sudo cancel -a "$queue"
# The program ends (a sign-out, an update) while a released print of many pages is on its way: it holds
# that print before it goes, and another account on the free port gets nothing
python3 -c 'print("\f".join("Page %d of a long fax\n" % (i + 1) + "line\n" * 40 for i in range(40)))' >/tmp/neopbx-fax-long.txt
chmod 644 /tmp/neopbx-fax-long.txt
signed_in_app >/dev/null
curl -sN -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/events" >/dev/null &
follower=$!
sudo -u "$u" lp -d "$queue" /tmp/neopbx-fax-long.txt </dev/null >/dev/null
on_its_way() { lpstat -o "$queue" 2>/dev/null | grep -q . && [ "$(held)" = 0 ]; }
for _ in $(seq 1 100); do on_its_way && break; sleep 0.05; done
on_its_way || fail "the long print was not released"
queue_port=$port
squat "$queue_port"
sudo kill -TERM "$pid"
for _ in $(seq 1 50); do sudo kill -0 "$pid" 2>/dev/null || break; sleep 0.1; done
kill "$follower" 2>/dev/null || true
sleep 10
got_nothing "a print on its way when the program ended"
[ "$(held)" = 1 ] || fail "the print on its way was not held when the program ended: $(lpstat -l -o "$queue")"
unsquat
cancel -a "$queue" 2>/dev/null || sudo cancel -a "$queue"
start_program
# Off: the entry goes and the program ends
as "$prog" background off --dir "$dir" >/dev/null || fail "background off failed"
sudo test -f "$entry" && fail "the autostart entry stayed"
for _ in $(seq 1 30); do sudo kill -0 "$pid" 2>/dev/null || break; sleep 0.2; done
sudo kill -0 "$pid" 2>/dev/null && fail "the program still runs"
sudo test -f "$dir/agent.json" && fail "agent.json stayed"
sudo test -f "$dir/secret" && fail "the sign-in copy of the queue value stayed"
# Its log says nothing of the secret or the printout
log=$(sudo cat "$home/program.log")
grep -q . <<<"$log" || fail "nothing was logged"
if grep -qF -- "$secret" <<<"$log"; then fail "the secret is in the log"; fi
if grep -qF "printed while NeoPBX was closed" <<<"$log"; then fail "the printout is in the log"; fi
sudo env PKEXEC_UID="$(id -u "$u")" "$prog" cups-setup remove
echo "the printer at sign-in: passed"
