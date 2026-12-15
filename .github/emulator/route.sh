#!/usr/bin/env bash
# Waits until the Android emulator has a route to an address, so a test does
# not start while it has no network at all (#1728). The calling and car
# scripts turn the emulator's mobile data off and keep it on Wi-Fi (#1760);
# until Wi-Fi is connected there is no default network, and the app's first
# request to the host fails with "Network is unreachable" (errno 101).
# `ip route get` on the device follows the same rules as the app's sockets.
#
#   route.sh [address] [seconds]        route.sh 10.0.2.2 60
#
# After half the time without a route it turns Wi-Fi off and on once. When
# no route comes it fails and prints the emulator's network state.
set -uo pipefail

addr="${1:-10.0.2.2}"
limit="${2:-60}"
adb="${ADB:-adb}"
start=$SECONDS
toggled=0

while :; do
    route=$("$adb" shell ip route get "$addr" 2>&1 | tr -d '\r')
    if [[ "$route" == *" dev "* ]]; then
        echo "route.sh: the emulator reaches $addr after $((SECONDS - start)) s: $route"
        exit 0
    fi
    waited=$((SECONDS - start))
    if [ "$waited" -ge "$limit" ]; then
        break
    fi
    if [ "$toggled" -eq 0 ] && [ "$waited" -ge $((limit / 2)) ]; then
        echo "route.sh: no route to $addr after $waited s ($route); turning Wi-Fi off and on"
        "$adb" shell svc wifi disable || true
        "$adb" shell svc wifi enable || true
        toggled=1
    fi
    sleep 2
done

echo "route.sh: the emulator has no route to $addr after $limit s: $route" >&2
echo "route.sh: its networks:" >&2
"$adb" shell ip addr >&2 || true
"$adb" shell cmd wifi status >&2 || true
"$adb" shell dumpsys connectivity 2>/dev/null | grep -E "Active default network|NetworkAgentInfo" | head -n 10 >&2 || true
exit 1
