#!/bin/bash
#
# Turns Debian's generic cloud image into the NeoPBX appliance. build.sh
# runs it once, as root, inside the build VM, from the seed disk:
#
#   provision.sh PAYLOAD
#
# PAYLOAD holds install/ (the installers of this checkout), appliance/ (this
# folder) and dist/ (the server binary, the Asterisk tarball and the sound
# packs in the layout of install.sh --native --from). The native install
# runs as on any Debian server; then everything that belongs to one machine
# is removed again, so each VM made from the image makes its own secret,
# keys and certificate at its first start (docs/vm-image.md). The last line
# on the serial port is NEOPBX-PROVISION-OK, or NEOPBX-PROVISION-FAILED;
# after the OK it freezes the root file system and powers off at once.

set -Eeuo pipefail

payload=${1:?usage: provision.sh PAYLOAD}
trap 'echo "NEOPBX-PROVISION-FAILED at line $LINENO: $BASH_COMMAND"' ERR
export DEBIAN_FRONTEND=noninteractive LC_ALL=C.UTF-8
APT=(apt-get -y -q -o Dpkg::Options::=--force-confold -o Dpkg::Options::=--force-confdef)

step() { printf '==> %s\n' "$*"; }

step "System"
# shellcheck source=/dev/null
. /etc/os-release
echo "$PRETTY_NAME, kernel $(uname -r)"

# Copied from the seed disk first: vfat keeps no modes, so every file gets
# its mode here
rootfs=$payload/appliance/rootfs
work=$(mktemp -d /var/tmp/neopbx-provision.XXXXXX)
cp -R "$payload/install" "$payload/dist" "$payload/appliance" "$work/"

# shellcheck source=appliance/base.env
. "$payload/appliance/base.env"

step "Packages, from Debian's archive at $DEBIAN_SNAPSHOT"
# cloud-init may still hold the package lock for a moment
for _ in $(seq 1 60); do
	fuser /var/lib/dpkg/lock-frontend >/dev/null 2>&1 || break
	sleep 2
done
# The build takes its packages from the snapshot base.env names; the
# image's own sources, the live archive for its updates, go back at the
# end. The snapshot's security archive is past its Valid-Until date a week
# later, which says nothing about a fixed snapshot: the signatures are
# still checked.
sources=$work/apt-sources
mkdir -p "$sources"
[ ! -f /etc/apt/sources.list ] || mv /etc/apt/sources.list "$sources/"
mv /etc/apt/sources.list.d "$sources/"
mkdir -p /etc/apt/sources.list.d
cat >/etc/apt/sources.list.d/neopbx-snapshot.sources <<EOF
Types: deb
URIs: http://snapshot.debian.org/archive/debian/$DEBIAN_SNAPSHOT/
Suites: $DEBIAN_RELEASE $DEBIAN_RELEASE-updates
Components: main
Signed-By: /usr/share/keyrings/debian-archive-keyring.gpg
Check-Valid-Until: no

Types: deb
URIs: http://snapshot.debian.org/archive/debian-security/$DEBIAN_SNAPSHOT/
Suites: $DEBIAN_RELEASE-security
Components: main
Signed-By: /usr/share/keyrings/debian-archive-keyring.gpg
Check-Valid-Until: no
EOF
APT+=(-o Acquire::Retries=5)
"${APT[@]}" update
"${APT[@]}" full-upgrade
# unattended-upgrades: security updates in the window; cloud-guest-utils:
# growpart for a disk the admin made bigger; whiptail: the console screen;
# console-setup: its font, which draws the screen's languages
# (/etc/default/console-setup); sudo: for the account SSH lets in;
# systemd-resolved: DNS for systemd-networkd;
# the rest is what the native installer calls
"${APT[@]}" install --no-install-recommends unattended-upgrades cloud-guest-utils whiptail console-setup sudo \
	systemd-resolved systemd-timesyncd openssh-server curl ca-certificates openssl iproute2 \
	logrotate procps psmisc

step "NeoPBX, natively"
# The settings the appliance starts with; neopbx.sh adds the rest of its
# template and the server's other settings as comments
install -d -m 0755 /etc/neopbx
install -m 0640 "$rootfs/etc/neopbx/neopbx.env" /etc/neopbx/neopbx.env
bash "$work/install/install.sh" --native --from "$work/dist" --no-setup --yes

step "The appliance's own files"
bash "$work/appliance/apply.sh" --files-only "$work"

step "The network: systemd-networkd, DHCP on every Ethernet port"
# The running network stays up until the VM powers off; the image starts
# with the file in /etc/systemd/network
"${APT[@]}" purge netplan.io ifupdown isc-dhcp-client dhcpcd-base 2>/dev/null || true
rm -rf /etc/netplan /etc/network/interfaces.d
[ ! -f /etc/network/interfaces ] || printf 'source /etc/network/interfaces.d/*\n' >/etc/network/interfaces
systemctl enable systemd-networkd.service systemd-resolved.service systemd-timesyncd.service
ln -sf ../run/systemd/resolve/stub-resolv.conf /etc/resolv.conf

step "Units"
systemctl daemon-reload
systemctl enable neopbx-appliance-boot.service neopbx-appliance-asterisk.service neopbx-console.service
systemctl mask getty@tty1.service autovt@tty1.service
# Security updates in the window; Debian's own list of origins takes only
# the security archive
systemctl enable apt-daily.timer apt-daily-upgrade.timer unattended-upgrades.service

step "Sign-in: no password anywhere, SSH off"
passwd -l root
if id debian >/dev/null 2>&1; then
	userdel -r debian 2>/dev/null || userdel debian
fi
rm -f /etc/sudoers.d/90-cloud-init-users
systemctl disable ssh.service ssh.socket 2>/dev/null || true
systemctl mask ssh.socket 2>/dev/null || true
rm -f /etc/ssh/ssh_host_*

step "cloud-init goes"
"${APT[@]}" purge cloud-init cloud-initramfs-growroot 2>/dev/null || true
rm -rf /etc/cloud /var/lib/cloud

step "Name"
echo neopbx >/etc/hostname
sed -i 's/^127\.0\.1\.1.*/127.0.1.1\tneopbx/' /etc/hosts
grep -q '^127\.0\.1\.1' /etc/hosts || printf '127.0.1.1\tneopbx\n' >>/etc/hosts

step "What belongs to one machine goes"
systemctl stop neopbx-asterisk.service neopbx-server.service
# The server makes its secret, the ARI password, the certificate, the
# database and Asterisk's configuration again at the first start. Folders
# stay with their owners and modes.
for d in /var/lib/neopbx /var/lib/neopbx-media /etc/asterisk /var/lib/asterisk /var/spool/asterisk \
	/var/log/asterisk /var/cache/asterisk; do
	[ ! -d "$d" ] || find "$d" -mindepth 1 ! -type d -delete
done
rm -f /etc/neopbx/setup-code
"${APT[@]}" autoremove --purge

step "The packages in the image"
echo NEOPBX-PACKAGES-BEGIN
dpkg-query -W -f '${binary:Package} ${Version}\n' | LC_ALL=C sort
echo NEOPBX-PACKAGES-END
rm -rf /etc/apt/sources.list.d
mv "$sources/sources.list.d" /etc/apt/
[ ! -f "$sources/sources.list" ] || mv "$sources/sources.list" /etc/apt/
apt-get clean
rm -rf /var/lib/apt/lists/* /tmp/* /var/tmp/* /root/.bash_history /root/.cache /root/.ssh
rm -f /var/lib/systemd/random-seed /var/lib/systemd/credential.secret /var/lib/dhcp/*
rm -rf /var/lib/systemd/network/* /var/lib/systemd/timesync/*
journalctl --rotate >/dev/null 2>&1 || true
journalctl --vacuum-time=1s >/dev/null 2>&1 || true
rm -rf /var/log/journal/*
find /var/log -type f \( -name '*.gz' -o -name '*.[0-9]' -o -name '*.old' \) -delete
find /var/log -type f -exec truncate -s 0 {} +
truncate -s 0 /etc/machine-id
rm -f /var/lib/dbus/machine-id
ln -s /etc/machine-id /var/lib/dbus/machine-id 2>/dev/null || true

# Nothing may write after the cleanup: cloud-init, which runs this script,
# writes its state and log when the script returns or the machine stops,
# unattended-upgrades' shutdown helper and the random seed's unit write
# when they stop, and journald writes until it stops. Journald stops now,
# what they all wrote goes, and below the root file system is frozen,
# which leaves its journal clean, and the machine powers off at once:
# no unit stops and cloud-init never runs again.
step "The last writers stop"
systemctl stop systemd-journald.socket systemd-journald-dev-log.socket \
	systemd-journald-audit.socket systemd-journald.service 2>/dev/null || true
rm -rf /var/log/journal/* /var/lib/systemd/random-seed /var/lib/cloud
find /var/log -type f -exec truncate -s 0 {} +

step "Free blocks back to the disk"
fstrim -av || true
sync
echo "NEOPBX-PROVISION-OK $(/opt/neopbx/bin/neopbx-server version)"
fsfreeze -f /
echo o >/proc/sysrq-trigger
