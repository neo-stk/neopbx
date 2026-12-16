; The desktop app's installer for one person (tool/package_windows.sh,
; docs/mobile.md "Packages"): the release build in
; %LOCALAPPDATA%\Programs\NeoPBX, a Start menu entry and an uninstaller that
; Apps & features lists. No administrator rights. /S installs and removes it
; without asking (as CI does).
;
;   makensis /DVERSION=X.Y.Z /DBUILD=<release folder> /DOUT=<installer> neopbx.nsi

Unicode true
RequestExecutionLevel user
SetCompressor /SOLID lzma

!include "MUI2.nsh"
!include "StrFunc.nsh"
${UnStrStr}

; A link handler of this install goes on uninstall; another program's stays.
!macro DropScheme SCHEME
  ReadRegStr $1 HKCU "Software\Classes\${SCHEME}\shell\open\command" ""
  ${UnStrStr} $2 $1 "$INSTDIR\neopbx.exe"
  StrCmp $2 "" +2
  DeleteRegKey HKCU "Software\Classes\${SCHEME}"
!macroend

Name "NeoPBX"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\NeoPBX"
BrandingText "NeoPBX ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "NeoPBX"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "NeoPBX installer"
VIAddVersionKey "LegalCopyright" "NeoPBX contributors, AGPL-3.0-or-later"

!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\org.neopbx.app"

!define MUI_ICON "..\runner\resources\app_icon.ico"
!define MUI_UNICON "..\runner\resources\app_icon.ico"
!define MUI_FINISHPAGE_RUN "$INSTDIR\neopbx.exe"
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

; One kind of install a computer: the MSI for everyone or this installer for one person. With the MSI
; there, this one stops and says what to remove (Program Files has the MSI's package-kind file).
Function .onInit
  IfFileExists "$PROGRAMFILES64\NeoPBX\package-kind" 0 done
    IfSilent +2
      MessageBox MB_OK|MB_ICONSTOP "NeoPBX is already installed for everyone on this computer. Remove it in Settings > Apps > Installed apps first (an administrator can), then run this installer again."
    SetErrorLevel 3
    Quit
  done:
FunctionEnd

Section "NeoPBX"
  SetOutPath "$INSTDIR"
  ; A new version replaces the old files: nothing of an older one stays.
  RMDir /r "$INSTDIR\data"
  File /r "${BUILD}\*.*"
  ; Which package this is, for the updater.
  FileOpen $0 "$INSTDIR\package-kind" w
  FileWrite $0 "exe$\r$\n"
  FileClose $0
  WriteUninstaller "$INSTDIR\uninstall.exe"
  CreateShortcut "$SMPROGRAMS\NeoPBX.lnk" "$INSTDIR\neopbx.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "NeoPBX"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "NeoPBX"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\neopbx.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  Delete "$SMPROGRAMS\NeoPBX.lnk"
  ; The app's own entries (start at sign-in, phone links) go with it.
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "NeoPBX"
  !insertmacro DropScheme "neopbx"
  !insertmacro DropScheme "org.neopbx.app"
  !insertmacro DropScheme "neopbx-fax"
  !insertmacro DropScheme "tel"
  !insertmacro DropScheme "callto"
  !insertmacro DropScheme "sip"
  ; The fax printer, its start at sign-in, the program's copy and the printouts it holds go with the app; a
  ; removal that could not finish makes the uninstaller's exit code 4 (the program says why on its error output)
  ExecWait '"$INSTDIR\neopbx-fax-printer.exe" remove --discard --dir "$APPDATA\NeoPBX\fax-printer"' $0
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "NeoPBX Fax"
  StrCmp $0 0 +2
    SetErrorLevel 4
  RMDir /r "$INSTDIR"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
SectionEnd
