#!/bin/bash

# Delete the link to the binary
# update-alternatives --remove <name> <path>: 'path' must be the registered alternative binary,
# not the generic symlink — see https://man7.org/linux/man-pages/man1/update-alternatives.1.html
if type update-alternatives >/dev/null 2>&1; then
    update-alternatives --remove '${executable}' '/opt/${sanitizedProductName}/${executable}'
else
    rm -f '/usr/bin/${executable}'
fi

APPARMOR_PROFILE_DEST='/etc/apparmor.d/${executable}'

# Remove and unload apparmor profile.
if [ -f "$APPARMOR_PROFILE_DEST" ]; then
  # Unload the profile from the running kernel before deleting the file so the
  # policy is not left enforced until the next reboot.  Mirror the chroot guard
  # used in the after-install script — live AppArmor operations are not
  # meaningful inside a chroot.
  # https://wiki.debian.org/AppArmor/HowToUse
  if apparmor_status --enabled > /dev/null 2>&1; then
    if ! { [ -x '/usr/bin/ischroot' ] && /usr/bin/ischroot; } && hash apparmor_parser 2>/dev/null; then
      apparmor_parser --remove "$APPARMOR_PROFILE_DEST" || true
    fi
  fi
  rm -f "$APPARMOR_PROFILE_DEST"
fi
# Take the fax printers out of CUPS (docs/desktop-fax.md): the queues the app
# made for its accounts, named NeoPBX_Fax or NeoPBX_Fax_<account> and sending
# to the loopback address. Not on an upgrade: deb calls this with "upgrade", rpm with
# the number of versions that stay (1 or more).
case "$1" in
  upgrade|failed-upgrade|[1-9]*) ;;
  *)
    if command -v lpstat >/dev/null 2>&1 && command -v lpadmin >/dev/null 2>&1; then
      for q in $(LC_ALL=C lpstat -v 2>/dev/null | sed -n 's|^device for \(NeoPBX_Fax[A-Za-z0-9_]*\): ipp://127\.0\.0\.1:[0-9]*/ipp/print$|\1|p'); do
        lpadmin -x "$q" || true
      done
    fi
    # The fax printer at each account's sign-in goes too (P94, P145): its autostart entry or systemd
    # user service, as the account, and the copies running now end, also those of the program the
    # account's folder keeps (NeoPBX/fax-printer/agent)
    getent passwd | while IFS=: read -r account _ uid _ _ home _; do
      [ "$uid" != 0 ] && [ -n "$home" ] || continue
      entry="$home/.config/autostart/org.neopbx.fax-printer.desktop"
      unit="$home/.config/systemd/user/org.neopbx.fax-printer.service"
      [ -f "$entry" ] && runuser -u "$account" -- rm -f -- "$entry"
      if [ -f "$unit" ]; then
        if [ -S "/run/user/$uid/bus" ]; then
          runuser -u "$account" -- env XDG_RUNTIME_DIR="/run/user/$uid" systemctl --user disable --now org.neopbx.fax-printer.service >/dev/null 2>&1 || true
        fi
        runuser -u "$account" -- rm -f -- "$unit"
      fi
    done
    pkill -f '^/opt/${sanitizedProductName}/resources/fax-printer/neopbx-fax-printer run --background( |$)' || true
    pkill -f '/NeoPBX/fax-printer/agent/neopbx-fax-printer run --background( |$)' || true
    ;;
esac
