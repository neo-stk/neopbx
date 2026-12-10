; The Windows installer of the desktop app: for the person who runs it, no
; administrator needed, into %LOCALAPPDATA%\Programs\NeoPBX
; (packaging/windows/package.ps1 builds it):
;
;   makensis /DBUNDLE=<release folder> /DICON=<.ico> /DVERSION=X.Y.Z[-pre]
;            /DVERSION_NUMBERS=X.Y.Z /DOUT=<file> neopbx.nsi
;
; /S installs without asking; with --updated (the app's own update) it starts
; the app again afterwards. A running NeoPBX ends first, so its files can be
; replaced. The uninstaller removes the program, its Start menu entry, its
; start at sign-in and the links it took.

Unicode true
SetCompressor /SOLID lzma
RequestExecutionLevel user
ManifestDPIAware true

!include "FileFunc.nsh"
!include "StrFunc.nsh"
${Using:StrFunc} StrStr
${Using:StrFunc} UnStrStr

!ifndef BUNDLE
  !error "BUNDLE is the release folder"
!endif

Name "NeoPBX"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\NeoPBX"
Icon "${ICON}"
UninstallIcon "${ICON}"
VIProductVersion "${VERSION_NUMBERS}.0"
VIAddVersionKey "ProductName" "NeoPBX"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "NeoPBX installer"
VIAddVersionKey "LegalCopyright" "NeoPBX, AGPL-3.0"

!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\NeoPBX"

Page directory
Page instfiles
UninstPage uninstConfirm
UninstPage instfiles

; Ends a running NeoPBX: asks it to close, then makes it.
!macro EndApp
  nsExec::Exec 'taskkill /IM neopbx.exe'
  Sleep 1500
  nsExec::Exec 'taskkill /F /IM neopbx.exe'
  Sleep 500
!macroend

Section "NeoPBX"
  !insertmacro EndApp
  SetOutPath "$INSTDIR"
  File /r "${BUNDLE}\*.*"
  FileOpen $0 "$INSTDIR\package-kind" w
  FileWrite $0 "exe"
  FileClose $0
  WriteUninstaller "$INSTDIR\Uninstall NeoPBX.exe"
  CreateShortcut "$SMPROGRAMS\NeoPBX.lnk" "$INSTDIR\neopbx.exe"

  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "NeoPBX"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "NeoPBX"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\neopbx.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall NeoPBX.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall NeoPBX.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" $0

  ; The app's own update: start it again.
  ${GetParameters} $1
  ${StrStr} $2 $1 "--updated"
  StrCmp $2 "" +2
    Exec '"$INSTDIR\neopbx.exe"'
SectionEnd

; Removes a link the app took, only while it still starts this program.
!macro DropLink SCHEME
  ReadRegStr $1 HKCU "Software\Classes\${SCHEME}\shell\open\command" ""
  ${UnStrStr} $2 $1 "$INSTDIR\neopbx.exe"
  StrCmp $2 "" +2
    DeleteRegKey HKCU "Software\Classes\${SCHEME}"
!macroend

Section "Uninstall"
  !insertmacro EndApp
  Delete "$SMPROGRAMS\NeoPBX.lnk"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "NeoPBX"
  !insertmacro DropLink "neopbx"
  !insertmacro DropLink "org.neopbx.app"
  !insertmacro DropLink "tel"
  !insertmacro DropLink "callto"
  !insertmacro DropLink "sip"
  !insertmacro DropLink "sips"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  RMDir /r "$INSTDIR"
SectionEnd
