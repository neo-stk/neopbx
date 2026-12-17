#!/bin/bash
#
# Checks that an image holds nothing that belongs to one machine
# (docs/vm-image.md), by reading its root file system without booting it:
#
#   appliance/test/contents.sh IMAGE.qcow2
#
# No machine id, SSH host keys, setup code, server secret, database,
# certificate, Asterisk configuration or spool, random seed, cloud-init
# state, DHCP leases, shell history or log content; root locked, no other
# account with a password, SSH masked, the apt sources Debian's own. Every
# VM made from the image makes its own at its first start. It needs
# qemu-img, sfdisk and debugfs, and no root: the raw copy is read through
# debugfs's offset option.

set -Eeuo pipefail

image=${1:?usage: contents.sh IMAGE.qcow2}
work=$(mktemp -d "${TMPDIR:-/tmp}/neopbx-vm-image-contents.XXXXXX")
trap 'rm -rf "$work"' EXIT
failures=0

pass() { printf 'ok   %s\n' "$*"; }
fail() {
	printf 'FAIL %s\n' "$*" >&2
	failures=$((failures + 1))
}

qemu-img convert -q -O raw "$image" "$work/disk.raw"
# The root file system is the largest partition (Debian's image adds a
# small BIOS boot and EFI partition)
read -r start sectorsize < <(sfdisk -J "$work/disk.raw" | python3 -c '
import json, sys
t = json.load(sys.stdin)["partitiontable"]
p = max(t["partitions"], key=lambda p: p["size"])
print(p["start"], t.get("sectorsize", 512))')
fs="$work/disk.raw?offset=$((start * sectorsize))"
debugfs -R "stats" "$fs" 2>/dev/null | grep 'Filesystem magic number:  0xEF53' >/dev/null ||
	{ echo "contents.sh: no ext4 file system at sector $start of $image" >&2; exit 1; }

# dbg CMD: one debugfs command against the image, quiet
dbg() { debugfs -R "$1" "$fs" 2>/dev/null; }
# exists PATH
exists() { dbg "stat $1" | grep '^Inode:' >/dev/null; }
# size PATH
size() { dbg "stat $1" | sed -n 's/.*Size: \([0-9]*\).*/\1/p' | head -n 1; }
# files DIR: the regular files and links under DIR, one path a line
files() {
	local dir=$1 line name type
	while read -r line; do
		# ls -p: /inode/mode/uid/gid/name/size/
		IFS=/ read -r _ _ type _ _ name _ <<<"$line"
		case "$name" in . | .. | '') continue ;; esac
		if [ "${type:0:2}" = "04" ]; then
			files "$dir/$name"
		else
			printf '%s\n' "$dir/$name"
		fi
	done < <(dbg "ls -p $dir")
}

if [ "$(size /etc/machine-id)" = 0 ]; then
	pass "the machine id is empty, so each VM makes its own"
else
	fail "/etc/machine-id holds a machine id"
fi
for p in /var/lib/dbus/machine-id /var/lib/systemd/random-seed /var/lib/systemd/credential.secret \
	/etc/neopbx/setup-code /root/.bash_history /root/.ssh /etc/cloud /var/lib/cloud \
	/etc/sudoers.d/90-cloud-init-users /var/lib/neopbx-appliance/setup-done; do
	# /var/lib/dbus/machine-id may stay as the link to /etc/machine-id
	if [ "$p" = /var/lib/dbus/machine-id ] && dbg "stat $p" | grep 'Type: symlink' >/dev/null; then
		continue
	fi
	if exists "$p"; then fail "$p is in the image"; else pass "no $p"; fi
done

for d in /etc/ssh /var/lib/neopbx /var/lib/neopbx-media /etc/asterisk /var/lib/asterisk \
	/var/spool/asterisk /var/log/asterisk /var/lib/systemd/network /var/lib/dhcp /home; do
	left=$(files "$d" | grep -v '^/etc/ssh/\(ssh_config\|sshd_config\|moduli\|ssh_import_id\)$' |
		grep -v '^/etc/ssh/\(ssh_config\|sshd_config\)\.d/' || true)
	if [ -n "$left" ]; then
		fail "$d holds files of one machine: $(tr '\n' ' ' <<<"$left")"
	else
		pass "$d holds no files of one machine"
	fi
done

journal=$(files /var/log/journal)
if [ -z "$journal" ]; then pass "no journal files"; else fail "journal files: $(tr '\n' ' ' <<<"$journal")"; fi
logs=""
while read -r f; do
	dbg "stat $f" | grep 'Type: regular' >/dev/null || continue
	[ "$(size "$f")" = 0 ] || logs+="$f "
done < <(files /var/log | grep -v '^/var/log/journal/')
if [ -z "$logs" ]; then pass "every log file is empty"; else fail "log files with content: $logs"; fi

dbg "dump /etc/shadow $work/shadow" >/dev/null
[ -s "$work/shadow" ] || fail "/etc/shadow does not read"
root=$(awk -F: '$1 == "root" {print $2}' "$work/shadow")
case "$root" in
'!'* | '*'*) pass "root is locked" ;;
*) fail "root has a password" ;;
esac
users=$(awk -F: '$1 != "root" && $2 ~ /^\$/ {print $1}' "$work/shadow")
if [ -z "$users" ]; then pass "no account has a password"; else fail "accounts with a password: $users"; fi

if dbg "stat /etc/systemd/system/ssh.socket" | grep 'Fast link dest: "/dev/null"' >/dev/null; then
	pass "ssh.socket is masked"
else
	fail "ssh.socket is not masked"
fi

# The build took its packages from a snapshot of Debian's archive; the
# image's updates come from the live archive again
if exists /etc/apt/sources.list.d/neopbx-snapshot.sources; then
	fail "the image still takes its packages from the build's snapshot"
elif ! exists /etc/apt/sources.list.d/debian.sources && ! exists /etc/apt/sources.list; then
	fail "the image has no apt sources"
else
	pass "the image's apt sources are Debian's own, not the build's snapshot"
fi

if [ "$failures" -gt 0 ]; then
	echo "$failures failed"
	exit 1
fi
echo "all passed"
