# Where these files come from

The icons are copies from neo-stk/branding at commit a46653b, folder `neopbx/png`, unchanged:
`app-icon.icns` and `app-icon.ico` as they are, `app-icon-1024.png` as `icon.png`, and
`app-icon-<size>.png` as `icons/<size>x<size>.png` (the names electron-builder looks for on Linux).
`src/pages/app-icon-16.png`, `-32` and `-64` (the tray and the app's own pages) come from the same
folder. To change them, change the logo in the branding repository and copy the files again.

`entitlements.mac.plist` lets the signed and notarised macOS app use the microphone under the
hardened runtime; an unsigned build ignores it.

`installer.nsh` is the NSIS installer's own step: uninstalling runs the printer program with
`remove` to take the account's fax printer out of Windows (not on an update). `fax-printer/`
holds the printer program built by `node build-fax-printer.ts` and is not in the repository.
`linux/after-remove.tpl` is electron-builder's after-remove script of the deb and rpm packages
(app-builder-lib 26.18.0, `templates/linux/after-remove.tpl`) with one part added at the end:
removing the package takes the fax printers out of CUPS, upgrading it does not.
