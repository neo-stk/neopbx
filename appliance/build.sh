#!/bin/bash
#
# Builds the NeoPBX VM image (docs/vm-image.md):
#
#   appliance/build.sh --from DIST --out DIR [--formats qcow2,raw,ova,vhdx]
#                      [--cache DIR] [--timeout SECONDS] [--keep-work]
#
# DIST is the native install's --from layout: the server binary and the
# Asterisk tarball for amd64, each with its .sha256, and sounds/ with the
# sound packs. The script takes Debian's generic cloud image that base.env
# pins, checks its SHA-512, makes the disk the size base.env names, boots
# it in QEMU with a seed disk that runs provision.sh once (the native
# install, then everything that belongs to one machine removed), and
# converts the result:
#
#   neopbx-VERSION-amd64.qcow2      Proxmox VE and KVM
#   neopbx-VERSION-amd64.raw.xz     any hypervisor or a cloud that takes a raw disk
#   neopbx-VERSION-amd64.ova        VMware and VirtualBox
#   neopbx-VERSION-amd64.vhdx       Hyper-V (generation 2)
#   neopbx-VERSION-amd64.packages.txt  the Debian packages in the image, with their versions
#   SHA256SUMS                      the SHA-256 of each
#
# It needs qemu-system-x86_64, qemu-img, mkfs.vfat, mcopy, xz and curl. With
# /dev/kvm the build takes a few minutes; without it QEMU emulates the
# processor and takes much longer.

set -Eeuo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/.." && pwd)
# shellcheck source=appliance/base.env
. "$here/base.env"

FROM="" OUT="" FORMATS=qcow2,raw,ova,vhdx CACHE="" TIMEOUT=1800 KEEP=false

die() {
	printf 'build.sh: %s\n' "$*" >&2
	exit 1
}
step() { printf '==> %s\n' "$*"; }

usage() {
	sed -n '3,25s/^# \{0,1\}//p' "$0"
	exit 2
}

while [ $# -gt 0 ]; do
	case "$1" in
	--from) FROM=${2:?} && shift ;;
	--out) OUT=${2:?} && shift ;;
	--formats) FORMATS=${2:?} && shift ;;
	--cache) CACHE=${2:?} && shift ;;
	--timeout) TIMEOUT=${2:?} && shift ;;
	--keep-work) KEEP=true ;;
	-h | --help) usage ;;
	*) die "unknown argument $1" ;;
	esac
	shift
done
[ -n "$FROM" ] && [ -n "$OUT" ] || usage
[ -d "$FROM" ] || die "$FROM is not a folder."
[[ $TIMEOUT =~ ^[0-9]+$ ]] || die "--timeout takes seconds."
IFS=, read -r -a formats <<<"$FORMATS"
for f in "${formats[@]}"; do
	case "$f" in qcow2 | raw | ova | vhdx) ;; *) die "unknown format $f" ;; esac
done
for t in qemu-system-x86_64 qemu-img mkfs.vfat mcopy xz curl sha256sum sha512sum tar; do
	command -v "$t" >/dev/null 2>&1 || die "$t is missing."
done

FROM=$(cd "$FROM" && pwd)
mkdir -p "$OUT"
OUT=$(cd "$OUT" && pwd)
CACHE=${CACHE:-$OUT/cache}
mkdir -p "$CACHE"

server=$(find "$FROM" -maxdepth 1 -name 'neopbx-server-*-linux-amd64' -type f | head -n 1)
[ -n "$server" ] || die "$FROM has no neopbx-server-VERSION-linux-amd64."
version=${server##*/neopbx-server-}
version=${version%-linux-amd64}
name=neopbx-$version-amd64
work=$OUT/work-$name
rm -rf "$work"
mkdir -p "$work"
cleanup() {
	[ "$KEEP" = true ] || rm -rf "$work"
}
trap cleanup EXIT

step "Debian's image $DEBIAN_IMAGE"
base=$CACHE/$DEBIAN_IMAGE
if [ ! -f "$base" ] || ! echo "$DEBIAN_IMAGE_SHA512  $base" | sha512sum -c --status; then
	curl -fsSL --retry 3 -o "$base.part" "$DEBIAN_IMAGE_URL"
	mv "$base.part" "$base"
fi
echo "$DEBIAN_IMAGE_SHA512  $base" | sha512sum -c --status ||
	die "$DEBIAN_IMAGE does not have the SHA-512 base.env names."

step "The disk, $DISK_SIZE"
qemu-img convert -q -O qcow2 "$base" "$work/disk.qcow2"
qemu-img resize -q "$work/disk.qcow2" "$DISK_SIZE"

step "The seed disk"
payload=$work/payload
mkdir -p "$payload/appliance" "$payload/dist/sounds"
cp -RL "$repo/install" "$payload/"
rm -rf "$payload/install/test"
cp -RL "$here/provision.sh" "$here/apply.sh" "$here/base.env" "$here/rootfs" "$payload/appliance/"
for f in "$FROM"/neopbx-server-*-linux-amd64 "$FROM"/neopbx-server-*-linux-amd64.sha256 \
	"$FROM"/neopbx-asterisk-*-linux-amd64.tar.gz "$FROM"/neopbx-asterisk-*-linux-amd64.tar.gz.sha256; do
	cp "$f" "$payload/dist/"
done
if [ -d "$FROM/sounds" ]; then
	cp "$FROM"/sounds/*.tar.gz "$payload/dist/sounds/" 2>/dev/null || true
fi
kb=$(du -sk "$payload" | cut -f1)
mkfs.vfat -n CIDATA -C "$work/seed.img" $((kb + 65536)) >/dev/null
mcopy -i "$work/seed.img" "$here/seed/user-data" "$here/seed/meta-data" ::/
mcopy -s -i "$work/seed.img" "$payload" ::/

step "Provisioning in QEMU"
accel=(-accel tcg -cpu max)
if [ -w /dev/kvm ]; then
	accel=(-accel kvm -cpu host)
else
	echo "No /dev/kvm here: QEMU emulates the processor, which takes much longer."
fi
# The system's console on the first serial port, provision.sh's output on
# the second, where no login prompt hangs up the line
log=$OUT/$name.provision.log
start=$(date +%s)
timeout "$TIMEOUT" qemu-system-x86_64 -machine q35 "${accel[@]}" -smp 2 -m 2048 \
	-display none -serial "file:$work/console.log" -serial "file:$log" -monitor none -no-reboot \
	-drive "file=$work/disk.qcow2,if=virtio,format=qcow2,discard=unmap" \
	-drive "file=$work/seed.img,if=virtio,format=raw,readonly=on" \
	-nic user,model=virtio-net-pci ||
	die "QEMU stopped with an error or after $TIMEOUT seconds; the serial log is $log."
echo "Provisioned in $(($(date +%s) - start)) seconds."
if ! grep -a -q '^NEOPBX-PROVISION-OK' "$log"; then
	tail -n 30 "$log" >&2 || true
	cp "$work/console.log" "$OUT/$name.console.log" 2>/dev/null || true
	die "provision.sh did not finish; its output is $log, the system's console $OUT/$name.console.log."
fi
grep -a '^NEOPBX-PROVISION-OK' "$log"

step "The packages in the image"
sed -n '/^NEOPBX-PACKAGES-BEGIN/,/^NEOPBX-PACKAGES-END/{//!p}' "$log" | tr -d '\r' >"$OUT/$name.packages.txt"
[ -s "$OUT/$name.packages.txt" ] || die "provision.sh listed no packages; its output is $log."
echo "$(wc -l <"$OUT/$name.packages.txt") packages, from Debian's archive at $DEBIAN_SNAPSHOT"

out_files=("$name.packages.txt")
for f in "${formats[@]}"; do
	case "$f" in
	qcow2)
		step "qcow2"
		qemu-img convert -q -c -O qcow2 "$work/disk.qcow2" "$OUT/$name.qcow2"
		out_files+=("$name.qcow2")
		;;
	raw)
		step "raw, compressed with xz"
		qemu-img convert -q -O raw "$work/disk.qcow2" "$work/$name.raw"
		xz -T0 -6 -c "$work/$name.raw" >"$OUT/$name.raw.xz"
		rm -f "$work/$name.raw"
		out_files+=("$name.raw.xz")
		;;
	vhdx)
		step "VHDX"
		qemu-img convert -q -O vhdx -o subformat=dynamic "$work/disk.qcow2" "$OUT/$name.vhdx"
		out_files+=("$name.vhdx")
		;;
	ova)
		step "OVA"
		"$here/ova.sh" "$work/disk.qcow2" "$OUT/$name.ova" "$name" "$version"
		out_files+=("$name.ova")
		;;
	esac
done

step "SHA256SUMS"
(cd "$OUT" && sha256sum "${out_files[@]}" >SHA256SUMS && cat SHA256SUMS)
