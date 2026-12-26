#!/usr/bin/env bash
# Installs the deb or rpm $1 in a bare container of Debian, Ubuntu, Fedora or
# openSUSE, with nothing but what the package depends on, and starts the app on
# the X server of DISPLAY: what the package doesn't name is missing there.
# Runs as root in the container (tool/ci_desktop_packages.sh).
set -euo pipefail

package="${1:?the deb or rpm}"
fail() {
  echo "check_bare_linux.sh: $PRETTY_NAME: $*" >&2
  exit 1
}
# shellcheck source=/dev/null
. /etc/os-release
export DEBIAN_FRONTEND=noninteractive
quiet() { "$@" >/tmp/install.log 2>&1 || { tail -n 20 /tmp/install.log >&2; fail "$1 failed"; }; }
case "$package" in
  *.deb) quiet apt-get update; quiet apt-get install -y --no-install-recommends "$package" ;;
  *) if command -v zypper >/dev/null; then
       quiet zypper -n --no-gpg-checks install --no-recommends --allow-unsigned-rpm "$package"
     else
       quiet dnf install -y --setopt=install_weak_deps=False "$package"
     fi ;;
esac

# libjvm.so belongs to a library for Android that the Linux app doesn't load
missing="$(for f in /opt/neopbx/neopbx /opt/neopbx/lib/*.so; do
  LD_LIBRARY_PATH=/opt/neopbx/lib ldd "$f" 2>&1 | grep 'not found' | grep -v libjvm.so || true
done | sort -u)"
[ -z "$missing" ] || fail "the package doesn't name: $missing"

export HOME=/tmp/home XDG_RUNTIME_DIR=/tmp/run
mkdir -p "$HOME" "$XDG_RUNTIME_DIR"
chmod 700 "$XDG_RUNTIME_DIR"
/usr/bin/neopbx >/tmp/out.log 2>&1 &
pid=$!
for _ in $(seq 1 60); do
  grep -rqs '"event":"start"' "$HOME" && break
  kill -0 "$pid" 2>/dev/null || break
  sleep 1
done
grep -rqs '"event":"start"' "$HOME" || { cat /tmp/out.log >&2; fail "the app did not start"; }
sleep 3
kill -0 "$pid" 2>/dev/null || { cat /tmp/out.log >&2; fail "the app ended after its start"; }
# The app runs on without OpenGL, with a window that stays black
if grep -q 'Failed to create OpenGL context' /tmp/out.log; then
  cat /tmp/out.log >&2
  fail "the app has no OpenGL"
fi
kill "$pid"
echo "$PRETTY_NAME: installed and started with nothing but the package's dependencies"
