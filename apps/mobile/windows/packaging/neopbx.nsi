; The desktop app's installer for one person (tool/package_windows.sh,
; docs/mobile.md "Packages"): the release build in
; %LOCALAPPDATA%\Programs\NeoPBX, a Start menu entry and an uninstaller that
; Apps & features lists. No administrator rights. /S installs and removes it
; without asking (as CI does).
;
;   makensis /DVERSION=X.Y.Z[-rc.N] /DNUMERIC=X.Y.Z /DBUILD=<release folder> /DOUT=<installer> neopbx.nsi

Unicode true
RequestExecutionLevel user
SetCompressor /SOLID lzma

!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "StrFunc.nsh"
!insertmacro un.GetParameters
!insertmacro un.GetOptions
${UnStrStr}

; A link handler of this install goes on uninstall; another program's stays.
!macro DropScheme SCHEME
  ReadRegStr $1 HKCU "Software\Classes\${SCHEME}\shell\open\command" ""
  ${UnStrStr} $2 $1 "$INSTDIR\neopbx.exe"
  StrCmp $2 "" +2
  DeleteRegKey HKCU "Software\Classes\${SCHEME}"
!macroend

; A file or folder of the installed version goes out of the way of the new one.
!macro MoveAside FILE
  IfFileExists "$INSTDIR\${FILE}" 0 +2
    Rename "$INSTDIR\${FILE}" "$9\${FILE}"
!macroend

Name "NeoPBX"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\NeoPBX"
BrandingText "NeoPBX ${VERSION}"
VIProductVersion "${NUMERIC}.0"
VIAddVersionKey "CompanyName" "NeoPBX"
VIAddVersionKey "ProductName" "NeoPBX"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${NUMERIC}"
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
  ; The app may still run: its files can be renamed, but it would miss them. Without anybody to ask, exit code 6
  app_runs:
  FindWindow $0 "FLUTTER_RUNNER_WIN32_WINDOW" "NeoPBX"
  StrCmp $0 0 app_ended
    IfSilent in_use
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "NeoPBX is still running. Quit it in the tray first, then choose Retry." IDRETRY app_runs
    Quit
  app_ended:
  SetOutPath "$INSTDIR"
  ; The fax printer at sign-in runs from here: an idle one ends, one that holds printouts goes on from its
  ; renamed file. 1.0.0 ran it from a copy in the person's data, which the app replaces at its next start
  Delete "$INSTDIR\neopbx-fax-printer.old"
  IfFileExists "$INSTDIR\neopbx-fax-printer.exe" 0 printer_free
    IfFileExists "$APPDATA\NeoPBX\fax-printer\agent\neopbx-fax-printer.exe" printer_free
    ExecWait '"$INSTDIR\neopbx-fax-printer.exe" background off --dir "$APPDATA\NeoPBX\fax-printer"'
    ClearErrors
    Delete "$INSTDIR\neopbx-fax-printer.exe"
    IfFileExists "$INSTDIR\neopbx-fax-printer.exe" 0 printer_free
      Rename "$INSTDIR\neopbx-fax-printer.exe" "$INSTDIR\neopbx-fax-printer.old"
  printer_free:
  ; The new files come beside the old ones first and take their places by renaming, which is done in a moment
  ; and works for a program and its libraries in use. A start while they are written over would load half of each:
  ; Windows then shows an error and keeps the files. neopbx.exe goes first and comes last, so nothing starts meanwhile
  RMDir /r "$INSTDIR\new-files"
  RMDir /r "$INSTDIR\old-files"
  SetOutPath "$INSTDIR\new-files"
  ClearErrors
  ; The runner's own test program stays out
  File /r /x desktop_sound_test.exe "${BUILD}\*.*"
  SetOutPath "$INSTDIR"
  IfErrors in_use
  ; A folder of its own: one of an earlier update may hold a file in use still
  CreateDirectory "$INSTDIR\old-files"
  GetTempFileName $9 "$INSTDIR\old-files"
  Delete "$9"
  CreateDirectory "$9"
  ClearErrors
  !insertmacro MoveAside "neopbx.exe"
  FindFirst $0 $1 "$INSTDIR\new-files\*.*"
  swap_next:
    StrCmp $1 "" swap_done
    StrCmp $1 "." swap_skip
    StrCmp $1 ".." swap_skip
    StrCmp $1 "neopbx.exe" swap_skip
    !insertmacro MoveAside "$1"
    Rename "$INSTDIR\new-files\$1" "$INSTDIR\$1"
  swap_skip:
    ; The end of the list is an error too
    StrCpy $2 0
    IfErrors 0 +2
      StrCpy $2 1
    FindNext $0 $1
    ClearErrors
    StrCmp $2 0 swap_next
      SetErrors
      StrCmp $1 "" swap_done swap_next
  swap_done:
  FindClose $0
  IfErrors swap_failed
  Rename "$INSTDIR\new-files\neopbx.exe" "$INSTDIR\neopbx.exe"
  IfErrors swap_failed
  RMDir /r "$INSTDIR\new-files"
  RMDir /r "$INSTDIR\old-files"
  Goto files_there
  swap_failed:
    ; Not without a program: the next try goes on from here
    IfFileExists "$INSTDIR\neopbx.exe" in_use
      Rename "$9\neopbx.exe" "$INSTDIR\neopbx.exe"
  in_use:
    SetErrorLevel 6
    IfSilent +2
      MessageBox MB_OK|MB_ICONSTOP "Some files of NeoPBX are in use, so it was not installed. Close NeoPBX and run this installer again."
    Quit
  files_there:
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
  ; The uninstaller runs in place (_?=): only then does the one who started it get its exit code; a copy in
  ; the temp folder always ends with 0 (#2351)
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe" _?=$INSTDIR'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S _?=$INSTDIR'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
SectionEnd

; /TIDY: only the uninstaller itself and its folder are left, and go once the one that ran in place has ended
Function un.onInit
  ${un.GetParameters} $R0
  ClearErrors
  ${un.GetOptions} $R0 "/TIDY" $R1
  IfErrors tidy_no
    StrCpy $R2 0
    tidy_wait:
      Sleep 500
      Delete "$INSTDIR\uninstall.exe"
      IfFileExists "$INSTDIR\uninstall.exe" 0 tidy_done
      IntOp $R2 $R2 + 1
      IntCmp $R2 40 tidy_done tidy_wait tidy_done
    tidy_done:
    RMDir "$INSTDIR"
    Quit
  tidy_no:
FunctionEnd

Section "Uninstall"
  ; A running app quits first, as Quit does, and asks nothing. During a call, a fax being sent or a hang-up
  ; that has not reached its server it stays: then nothing is removed, the person is told why and the exit
  ; code is 5 (#2351)
  FindWindow $1 "FLUTTER_RUNNER_WIN32_WINDOW" "NeoPBX"
  StrCmp $1 0 app_closed
    ExecWait '"$INSTDIR\neopbx.exe" --quit'
    StrCpy $2 0
    app_waits:
      Sleep 500
      FindWindow $1 "FLUTTER_RUNNER_WIN32_WINDOW" "NeoPBX"
      StrCmp $1 0 app_quit
      IntOp $2 $2 + 1
      IntCmp $2 30 0 app_waits
    IfSilent +2
      MessageBox MB_OK|MB_ICONSTOP "NeoPBX is in a call, sending a fax or still sending a hang-up, so it was not removed. When that is done, quit NeoPBX in the tray and remove it again."
    SetErrorLevel 5
    Quit
  app_quit:
    ; The app's processes end a moment after its window
    Sleep 2000
  app_closed:
  Delete "$SMPROGRAMS\NeoPBX.lnk"
  ; The app's own entries (start at sign-in, phone links) go with it.
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "NeoPBX"
  !insertmacro DropScheme "neopbx"
  !insertmacro DropScheme "org.neopbx.app"
  !insertmacro DropScheme "neopbx-fax"
  !insertmacro DropScheme "tel"
  !insertmacro DropScheme "callto"
  !insertmacro DropScheme "sip"
  ; The app's name and icon for Windows' notifications (message_notifications.dart)
  ReadRegStr $1 HKCU "Software\Classes\AppUserModelId\org.neopbx.app" "IconUri"
  ${UnStrStr} $2 $1 "$INSTDIR\data"
  StrCmp $2 "" +2
  DeleteRegKey HKCU "Software\Classes\AppUserModelId\org.neopbx.app"
  ; The fax printer, its start at sign-in, the program's copy and the printouts it holds go with the app; a
  ; removal that could not finish makes the uninstaller's exit code 4 (the program says why on its error output)
  ExecWait '"$INSTDIR\neopbx-fax-printer.exe" remove --discard --dir "$APPDATA\NeoPBX\fax-printer"' $0
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "NeoPBX Fax"
  StrCmp $0 0 +2
    SetErrorLevel 4
  RMDir /r "$INSTDIR"
  ; A file that could not go (one in use) makes the exit code 6, and Apps & features keeps the entry. Run in
  ; place, the uninstaller itself stays: it is no such file
  StrCpy $5 0
  FindFirst $3 $4 "$INSTDIR\*.*"
  left_files:
    StrCmp $4 "" left_done
    StrCmp $4 "." left_next
    StrCmp $4 ".." left_next
    StrCmp $4 "uninstall.exe" left_next
    StrCpy $5 1
  left_next:
    FindNext $3 $4
    Goto left_files
  left_done:
  FindClose $3
  StrCmp $5 0 all_gone
    DetailPrint "Some files in $INSTDIR are in use and stayed."
    SetErrorLevel 6
    Goto uninstalled
  all_gone:
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  ; The uninstaller and its folder go a moment after it ended: started once more without _?=, it runs from
  ; its own copy in the temp folder (un.onInit)
  SetOutPath "$TEMP"
  Exec '"$INSTDIR\uninstall.exe" /S /TIDY'
  uninstalled:
SectionEnd
