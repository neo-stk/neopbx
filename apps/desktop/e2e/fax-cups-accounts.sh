#!/usr/bin/env bash
# Two standard accounts get their fax queues from the admin step in a real
# cupsd (#1218, docs/desktop-fax.md): neither may change, redirect, remove,
# print into or read the other's queue, and neither is a CUPS administrator
# afterwards.
#
#   fax-cups-accounts.sh <the printer program>     (as an administrator with sudo)
set -euo pipefail
prog=$1
fail() {
	echo "FAIL: $*"
	exit 1
}
secret() { head -c 32 /dev/urandom | base64 | tr '+/' '-_' | tr -d '=\n' | tr 'A-Z' 'a-z'; }
declare -A sec q
for u in faxa faxb; do
	id "$u" >/dev/null 2>&1 || sudo useradd -m "$u"
done
for u in faxa faxb; do
	dir=/home/$u/.config/NeoPBX/fax-printer
	sec[$u]=$(secret)
	# The account alone: refused, it administers nothing
	out=$(printf '%s\n' "${sec[$u]}" | sudo -u "$u" "$prog" add --dir "$dir" || true)
	[[ $out == *needs-admin* ]] || fail "$u added its queue alone: $out"
	# Its app's printer program runs, as when the person asks: cupsd asks the printer what it is
	(printf '{"secret":"%s"}\n' "${sec[$u]}"; sleep 900) | sudo -u "$u" "$prog" run --dir "$dir" --manage=false >/dev/null 2>&1 &
	for _ in $(seq 1 50); do
		curl -sf -o /dev/null "http://127.0.0.1:$(sudo jq -r .port "$dir/state.json")/" && break
		sleep 0.2
	done
	# The admin prompt: pkexec names the account at the prompt
	out=$(printf '%s\n' "${sec[$u]}" | sudo env PKEXEC_UID="$(id -u "$u")" "$prog" cups-setup add --dir "$dir")
	if id -nG "$u" | grep -qw lpadmin; then fail "$u became a CUPS administrator"; fi
	q[$u]=$(sed -n 's/.*"queue":"\([^"]*\)".*/\1/p' <<<"$out")
	[ -n "${q[$u]}" ] || fail "no queue for $u: $out"
	echo "$u has ${q[$u]}"
done
echo x >/tmp/neopbx-fax-accounts.txt
chmod 644 /tmp/neopbx-fax-accounts.txt
for u in faxa faxb; do
	if [ "$u" = faxa ]; then o=faxb; else o=faxa; fi
	seen=$(sudo -u "$u" lpstat -v 2>&1 </dev/null; sudo -u "$u" lpoptions -p "${q[$o]}" 2>&1 </dev/null || true)
	if grep -qF -- "${sec[$o]}" <<<"$seen"; then fail "$u reads $o's secret"; fi
	if sudo -u "$u" lpadmin -p "${q[$o]}" -v ipp://127.0.0.1:1/ipp/print </dev/null 2>/dev/null; then fail "$u redirected $o's queue"; fi
	if sudo -u "$u" lpadmin -x "${q[$o]}" </dev/null 2>/dev/null; then fail "$u removed $o's queue"; fi
	if sudo -u "$u" lp -d "${q[$o]}" /tmp/neopbx-fax-accounts.txt </dev/null 2>/dev/null; then fail "$u printed into $o's queue"; fi
	if sudo -u "$u" lp -U "$o" -d "${q[$o]}" /tmp/neopbx-fax-accounts.txt </dev/null 2>/dev/null; then fail "$u printed into $o's queue in $o's name"; fi
	sudo -u "$u" lp -d "${q[$u]}" /tmp/neopbx-fax-accounts.txt </dev/null >/dev/null || fail "$u cannot print to its own queue"
done
# Both queues still point where the admin step put them, each with its own secret
for u in faxa faxb; do
	dev=$(sudo lpstat -v "${q[$u]}")
	if ! grep -q ":$(sudo jq -r .port "/home/$u/.config/NeoPBX/fax-printer/state.json")/ipp/print" <<<"$dev"; then fail "${q[$u]} points elsewhere: $dev"; fi
done
# From the admin prompt the program does the admin step and nothing else: polkit cannot limit its arguments
if out=$(sudo env PKEXEC_UID="$(id -u faxb)" "$prog" remove --dir /home/faxb/.config/NeoPBX/fax-printer </dev/null 2>&1); then fail "the admin prompt ran remove: $out"; fi
[[ $out == *"only runs cups-setup"* ]] || fail "the admin prompt ran remove: $out"
lpstat -v "${q[faxb]}" >/dev/null 2>&1 || fail "the admin prompt's remove took faxb's queue out"
# Taking out: the account alone is refused; the admin step takes its queue only
if sudo -u faxb "$prog" remove --dir /home/faxb/.config/NeoPBX/fax-printer </dev/null >/dev/null 2>&1; then fail "faxb took its queue out alone"; fi
sudo env PKEXEC_UID="$(id -u faxb)" "$prog" cups-setup remove
if lpstat -v "${q[faxb]}" >/dev/null 2>&1; then fail "faxb's queue is still there"; fi
lpstat -v "${q[faxa]}" >/dev/null 2>&1 || fail "faxa's queue went with faxb's"
sudo cancel -a "${q[faxa]}" || true
sudo usermod -aG lpadmin faxa
printf '%s\n' "${sec[faxa]}" | sudo env PKEXEC_UID="$(id -u faxa)" "$prog" cups-setup add --dir /home/faxa/.config/NeoPBX/fax-printer
id -nG faxa | grep -qw lpadmin || fail "setup removed faxa's existing CUPS rights"
sudo env PKEXEC_UID="$(id -u faxa)" "$prog" cups-setup remove
id -nG faxa | grep -qw lpadmin || fail "removal took away faxa's existing CUPS rights"
sudo pkill -u faxa -f "$prog" || true
sudo pkill -u faxb -f "$prog" || true
echo "two standard accounts: passed"

id faxrestart >/dev/null 2>&1 || sudo useradd -m faxrestart
dir=/home/faxrestart/.config/NeoPBX/fax-printer
saved=$(secret)
asuser() { sudo -u faxrestart "$@"; }
out=$(printf '%s\n' "$saved" | asuser "$prog" add --dir "$dir" || true)
[[ $out == *needs-admin* ]] || fail "faxrestart added its queue alone"
asuser jq '.registered=true | .queue="NeoPBX_Fax"' "$dir/state.json" | asuser tee "$dir/state.new" >/dev/null
asuser mv "$dir/state.new" "$dir/state.json"
temp=$(mktemp -d)
trap 'rm -f "$temp/input" "$temp/hello"; rmdir "$temp"' EXIT
mkfifo "$temp/input"
start() {
	(printf '{"secret":"%s"}\n' "$saved"; exec sleep 300) >"$temp/input" &
	owner=$!
	: >"$temp/hello"
	sudo -u faxrestart "$prog" run --dir "$dir" <"$temp/input" >"$temp/hello" &
	child=$!
	for _ in $(seq 1 100); do
		[ -s "$temp/hello" ] && break
		sleep 0.1
	done
	port=$(jq -er .port "$temp/hello")
	token=$(jq -er .token "$temp/hello")
}
api() { curl -sf --max-time 10 -H "Authorization: Bearer $token" "http://127.0.0.1:$port/app/$@"; }
wait_for_page() {
	for _ in $(seq 1 60); do
		if api printouts | jq -e 'length == 1 and .[0].pages > 0' >/dev/null; then return; fi
		sleep 1
	done
	fail 'no page from the print system'
}
start
original=$port
printf '%s\n' "$saved" | sudo env PKEXEC_UID="$(id -u faxrestart)" "$prog" cups-setup add --dir "$dir" >/dev/null
api printer -d '{"want":true}' | jq -e '.state == "ready" and .waiting.count == 0' >/dev/null
sample=/usr/share/cups/data/default-testpage.pdf
asuser lp -d NeoPBX_Fax "$sample" >/dev/null
wait_for_page
job=$(asuser lp -d NeoPBX_Fax -H hold "$sample" | awk '{print $4}')
[[ $job == NeoPBX_Fax-[0-9]* ]] || fail 'no held job ID'
kill -KILL "$owner"
wait "$owner" 2>/dev/null || true
for _ in $(seq 1 50); do
	kill -0 "$child" 2>/dev/null || break
	sleep 0.1
done
if kill -0 "$child" 2>/dev/null; then fail 'printer program outlived its owner by five seconds'; fi
wait "$child"
start
[[ $original == "$port" ]] || fail 'lost the installed printer port'
api printer -d '{"want":true}' | jq -e '.state == "ready" and .waiting.count == 1' >/dev/null
asuser lp -i "$job" -H resume
wait_for_page
api printouts | jq -e '.[0].offer_only == true' >/dev/null
api quit -d '{"action":"pause"}' >/dev/null
api quit -d '{"action":"discard"}' >/dev/null
kill "$owner"
wait "$child"
sudo env PKEXEC_UID="$(id -u faxrestart)" "$prog" cups-setup remove
echo 'owner killed after acceptance: same port, no administrator, held job offered'
