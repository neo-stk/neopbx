#!/bin/sh
# The server container's health check. Healthy when GET /api/health answers
# 200 and, unless NEOPBX_ASTERISK is off, the server has written Asterisk's
# configuration. The compose file starts Asterisk only once the server is
# healthy, so Asterisk never starts on an empty folder (where it would stop
# with status 78). The link to Asterisk does not count: the server serves
# without it, and GET /api/health names its state.
set -eu

# Docker runs the check as root, which may not look into Asterisk's folder
# (the container has no DAC capabilities); the server's user may.
if [ "$(id -u)" = 0 ]; then
	exec su-exec neopbx "$0" "$@"
fi

# The plain HTTP port, on NEOPBX_PLAIN_HOST when that names its own address
host=${NEOPBX_PLAIN_HOST:-${NEOPBX_HOST:-127.0.0.1}}
case "$host" in
'' | 0.0.0.0 | :: | '[::]') host=127.0.0.1 ;;
*:*) host="[$host]" ;;
esac
wget -q -T 4 -O /dev/null "http://$host:${NEOPBX_PORT:-3376}/api/health"

case "$(printf '%s' "${NEOPBX_ASTERISK:-on}" | tr '[:upper:]' '[:lower:]')" in
0 | false | no | n | off) exit 0 ;;
esac
test -f "${NEOPBX_ASTERISK_CONFIG_DIR:-/etc/asterisk}/asterisk.conf"
