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
