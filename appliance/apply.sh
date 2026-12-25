#!/bin/bash
#
# Installs one version of the NeoPBX appliance (docs/vm-image.md), as root:
#
#   apply.sh DIR                the update: the native manager, then the appliance's files
#   apply.sh --files-only DIR   the appliance's files alone (provision.sh)
#
# DIR is laid out as the appliance bundle and the build's seed disk are:
# install/ (neopbx.sh), dist/ (the server binary, the Asterisk tarball and
# the sound packs, as neopbx.sh --from takes them) and appliance/ (this
# script and rootfs/). The root unit runs it from a checked bundle in a
# folder only root can write. The manager's update puts the old server and
# its database back when the new one does not answer within its timeout,
# and ends with an error then.

set -Eeuo pipefail

files_only=false
if [ "${1:-}" = --files-only ]; then
	files_only=true
	shift
fi
dir=${1:?usage: apply.sh [--files-only] DIR}
rootfs=$dir/appliance/rootfs
LIB=/usr/lib/neopbx-appliance

# install_files: the appliance's files with their modes (the seed disk's
# vfat keeps none); the settings file is the admin's after the first start
install_files() {
	local f rel
	install -d -m 0755 "$LIB"
	install -m 0755 "$rootfs$LIB/neopbx-appliance" "$rootfs$LIB/neopbx-console" "$LIB/"
	install -m 0644 "$rootfs$LIB/texts.sh" "$LIB/"
	ln -sf "$LIB/neopbx-appliance" /usr/local/sbin/neopbx-appliance
	while IFS= read -r -d '' f; do
		rel=${f#"$rootfs"}
		case "$rel" in
		/etc/neopbx/* | "$LIB"/*) continue ;;
		esac
		install -D -m 0644 "$f" "$rel"
	done < <(find "$rootfs" -type f -print0)
	systemctl daemon-reload
	# An SSH change the console asks for (#820)
	systemctl enable --now neopbx-appliance-ssh.path
	# The update window the console sets, the system's updates it shows (#818)
	# and the restart that waits for calls (#2184)
	systemctl enable --now neopbx-appliance-os.path neopbx-appliance-os-status.timer neopbx-appliance-os-restart.timer
}

if [ "$files_only" = true ]; then
	install_files
	exit 0
fi

status=0
bash "$dir/install/neopbx.sh" update --from "$dir/dist" --yes || status=$?
# The appliance's files go in with the version that runs: after a rollback
# the old files stay
if [ "$status" = 0 ]; then
	install_files
	# The screen runs on with the script it started with
	systemctl try-restart neopbx-console.service 2>/dev/null || true
fi
exit "$status"
