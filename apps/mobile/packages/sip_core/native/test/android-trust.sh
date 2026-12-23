#!/usr/bin/env bash
# The trust check (native/trusttest.sh) in the Android emulator: the engine
# reads the system's authorities from /system/etc/security/cacerts and the
# Conscrypt module's folder, so the throwaway authority goes into /system,
# which needs an emulator started with -writable-system and a root shell.
#
#   native/test/android-trust.sh <the hook's prefix for android-x86_64>
#
# Runs on the CI machine with adb; the emulator is thrown away after.
set -euo pipefail
prefix=$1
native=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
dev=/data/local/tmp/sipcore-trust

"$native/test/trust-ca.sh" "$work"
adb shell rm -rf "$dev"
adb shell mkdir -p "$dev/trust"
adb push "$prefix/bin/sipcore-cli" "$prefix/bin/libsipcore.so" "$dev/" > /dev/null
adb push "$work/server.pem" "$work/wrong-name.pem" "$work/expired.pem" "$dev/trust/" > /dev/null
adb shell chmod 755 "$dev/sipcore-cli"
cli=(adb shell "cd $dev && LD_LIBRARY_PATH=. ./sipcore-cli")

"$native/trusttest.sh" before "$dev/trust" "${cli[@]}"

boot_completed() { [ "$(adb shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = 1 ]; }
reboot_and_wait() {
	adb reboot
	adb wait-for-device
	for _ in $(seq 1 120); do
		boot_completed && return 0
		sleep 2
	done
	echo "android-trust: the emulator did not come back" >&2
	return 1
}
adb root > /dev/null
adb wait-for-device
# The first remount turns verity off and asks for a reboot.
adb remount > "$work/remount.log" 2>&1 || true
cat "$work/remount.log"
if grep -qi 'reboot' "$work/remount.log"; then
	reboot_and_wait
	adb root > /dev/null
	adb wait-for-device
	adb remount
fi
adb push "$work/ca.pem" /system/etc/security/cacerts/sipcore-test.0 > /dev/null
adb shell chmod 644 /system/etc/security/cacerts/sipcore-test.0

"$native/trusttest.sh" after "$dev/trust" "${cli[@]}"
rm -rf "$work"
