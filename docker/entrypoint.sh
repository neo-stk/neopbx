#!/bin/sh
# The server image's entrypoint. Started as root, it gives the server's data
# folder and the folders it shares with Asterisk their owner and mode, then
# runs the command as the user neopbx. Started as another user (docker run
# --user), it runs the command as it is.
#
# Who owns what (docs/install.md, "Folders and owners"):
#
#   folder                 owner:group          mode  why
#   /var/lib/neopbx        neopbx:neopbx        0700  the server's data, the ARI password
#   /etc/asterisk          neopbx:asterisk      2750  the server writes, Asterisk reads
#                                                     through its group; setgid keeps
#                                                     new files in Asterisk's group
#   /var/spool/asterisk    asterisk:asterisk    0750  Asterisk writes, the server reads
#   /var/spool/asterisk/fax asterisk:asterisk   2770  faxes Asterisk received; the server
#                                                     reads and removes them
#   /var/lib/asterisk      asterisk:asterisk    0750  Asterisk's own data
#   /run/asterisk          asterisk:asterisk    0750  the control socket (0660), which the
#                                                     server reaches through the group
#   /var/lib/neopbx/media  neopbx:asterisk      2750  sound packs, uploaded prompts, music
#                                                     on hold: the server writes, Asterisk
#                                                     reads through its group
#
# Each folder is fixed only at its top, which is cheap. When the top had the
# wrong owner (a new bind mount, a restored backup), everything below gets
# the owner too.
set -eu

ASTERISK_ID=5060

# fix PATH OWNER:GROUP MODE
fix() {
	[ -d "$1" ] || return 0
	if [ "$(stat -c '%u:%g' "$1")" != "$2" ]; then
		chown -R "$2" "$1"
	fi
	chmod "$3" "$1"
}

# has_cap N: this process holds capability number N (10 is NET_BIND_SERVICE)
has_cap() {
	eff=$(sed -n 's/^CapEff:[[:space:]]*//p' /proc/self/status)
	[ $(((0x$eff >> $1) & 1)) = 1 ]
}

is_off() {
	case "$(printf '%s' "${1:-}" | tr '[:upper:]' '[:lower:]')" in
	0 | false | no | n | off) return 0 ;;
	esac
	return 1
}

if [ "$(id -u)" = 0 ]; then
	me="$(id -u neopbx):$(id -g neopbx)"
	data=${NEOPBX_DATA_DIR:-/var/lib/neopbx}
	mkdir -p "$data"
	fix "$data" "$me" 0700
	if ! is_off "${NEOPBX_ASTERISK:-on}"; then
		fix "${NEOPBX_ASTERISK_CONFIG_DIR:-/etc/asterisk}" "$(id -u neopbx):$ASTERISK_ID" 2750
		spool=${NEOPBX_ASTERISK_SPOOL_DIR:-/var/spool/asterisk}
		fix "$spool" "$ASTERISK_ID:$ASTERISK_ID" 0750
		# Asterisk writes the faxes it receives into spool/fax; the server
		# reads and removes them through Asterisk's group (docs/fax.md). Root
		# cannot enter the spool without DAC_OVERRIDE, so Asterisk's user
		# makes the folder; a spool with the wrong owner was fixed above,
		# with everything below it
		# shellcheck disable=SC2016 # the inner shell expands its arguments
		su-exec "$ASTERISK_ID:$ASTERISK_ID" sh -c 'mkdir -p "$1" && chmod 2770 "$1"' sh "$spool/fax"
		# Asterisk records calls into recording/ of its spool and does not
		# make that folder itself; root cannot enter the spool without
		# DAC_OVERRIDE, so Asterisk's user makes it
		su-exec "$ASTERISK_ID:$ASTERISK_ID" mkdir -p "$spool/recording"
		fix /var/lib/asterisk "$ASTERISK_ID:$ASTERISK_ID" 0750
		# The media folder lies inside the data folder, which root cannot
		# enter without DAC_OVERRIDE; neopbx makes it and gives it Asterisk's
		# group, which neopbx is a member of
		# shellcheck disable=SC2016 # the inner shell expands its arguments
		su-exec neopbx sh -c '
			mkdir -p "$1"
			if [ "$(stat -c %g "$1")" != "$2" ]; then
				chgrp -R "$2" "$1"
				find "$1" -type d -exec chmod g+s {} +
			fi
			chmod 2750 "$1"' sh "${NEOPBX_MEDIA_DIR:-$data/media}" "$ASTERISK_ID"
		control=${NEOPBX_ASTERISK_CONTROL:-/run/asterisk/asterisk.ctl}
		fix "${control%/*}" "$ASTERISK_ID:$ASTERISK_ID" 0750
	fi
	# With NET_BIND_SERVICE (compose.yml adds it) the server keeps that one
	# capability as an ambient capability, so it can open the HTTPS and
	# HTTP ports below 1024 as neopbx. Ambient capabilities pass
	# no-new-privileges; file capabilities would not. NET_ADMIN, only when
	# the compose file grants it, lets the server keep its firewall set of
	# blocked SIP addresses (docs/security.md).
	caps=
	has_cap 10 && caps=$caps,+net_bind_service
	has_cap 12 && caps=$caps,+net_admin
	if [ -n "$caps" ]; then
		exec setpriv --reuid=neopbx --regid=neopbx --init-groups \
			--inh-caps=-all$caps --ambient-caps=-all$caps -- "$@"
	fi
	# su-exec takes neopbx's groups from /etc/group: neopbx and asterisk
	exec su-exec neopbx "$@"
fi
exec "$@"
