; The NSIS installer's own steps (electron-builder.yml, nsis.include).
;
; Uninstalling takes the account's fax printer out of Windows (docs/desktop-fax.md):
; the printer program knows from its folder in the app's data which printer is
; this account's and removes it. An update runs the old uninstaller too, with
; isUpdated set: then the printer stays, and a fax being sent is not touched
; (the phone system sends it, not the app).
!macro customUnInstall
  ${ifNot} ${isUpdated}
    ExecWait '"$INSTDIR\resources\fax-printer\neopbx-fax-printer.exe" remove --discard --dir "$APPDATA\NeoPBX\fax-printer"'
    ; The fax printer's link, which the app registered for the account
    DeleteRegKey HKCU "Software\Classes\neopbx-fax"
  ${endIf}
!macroend
