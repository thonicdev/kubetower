; KubeTower's Windows setup wizard.
;
; It wraps the same kubetower.exe the Windows zip carries, and adds nothing to
; it: a license page, an install folder, two shortcuts, one uninstaller and one
; Apps & features entry. internal/launch/installsetup.go records why this is
; NSIS, what it replaced, and the operator's answers it follows.
;
; HOW IT IS BUILT. Through `go run ./cmd/ktbuild -os windows -arch amd64
; -setup`, never by hand: ktbuild runs makensis with `-NOCD`, from a staging
; folder that holds kubetower.exe, LICENSE, LICENSING.md and, in a release,
; THIRD_PARTY_NOTICES.txt - so every `File` below is relative to that folder -
; and passes the defines this script refuses to build without. Then it reads
; the result back: a PE file whose version resource says VERSION.
;
; Defines:
;   VERSION       the release version without the v, or `dev`
;   VIVERSION     the same as four numbers, which a version resource requires
;   OUTFILE       where the setup is written
;   ICON          KubeTower's icon (internal/launch/winres/icon.ico)
;   NOTICES       defined when the staging folder holds THIRD_PARTY_NOTICES.txt
;   LICENSE_FILE  the license page, LICENSE by default. A build that carries
;                 other parts than the core passes the file that describes
;                 what that binary carries. The extras are part of the core, so
;                 the default is the whole binary's.
;
; PER USER, NEVER FOR THE MACHINE. No elevation, nothing under HKLM and nothing
; in Program Files: this process holds administrator credentials for
; production clusters (install_windows.go says the rest), and a colleague can
; install it without an administrator. That argument holds for the default
; folder, which only its account can write. A folder chosen elsewhere - say
; C:\Tools\KubeTower - inherits that place's permissions, which on a drive's
; root let every signed-in account modify it.
;
; THE FOLDER IS NOT TRUSTED WHOLE. The install writes, and the uninstaller
; deletes, a fixed list of names and nothing else; `$INSTDIR` is never removed
; recursively, and a folder that already holds files and is not KubeTower's
; registered install is refused unless the person says otherwise (checkFolder).
; internal/launch's install_test.go holds these rules: no recursive removal
; but the state folder's, no wildcard delete, every prompt answered under /S.

Unicode true
ManifestDPIAware true
SetCompressor /SOLID lzma
RequestExecutionLevel user

!ifndef VERSION
  !error "VERSION is not defined: build this through `go run ./cmd/ktbuild -setup`"
!endif
!ifndef VIVERSION
  !error "VIVERSION is not defined: build this through `go run ./cmd/ktbuild -setup`"
!endif
!ifndef OUTFILE
  !error "OUTFILE is not defined: build this through `go run ./cmd/ktbuild -setup`"
!endif
!ifndef ICON
  !error "ICON is not defined: build this through `go run ./cmd/ktbuild -setup`"
!endif
!ifndef LICENSE_FILE
  !define LICENSE_FILE "LICENSE"
!endif

!define EXE "kubetower.exe"
!define UNINSTALLER "uninstall.exe"
; The key the binary's own `--install` wrote before this wizard existed. The
; same key, so an upgrade over that install replaces its Apps & features row
; instead of adding a second one. internal/launch holds the same string
; (installKey), and a test there holds the two together.
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\KubeTower"
; The folders an upgrade moved away from while their executable was held:
; one value each, named by the folder (internal/updater, sweepLeftFolderMarks).
!define ASIDE_KEY "${UNINSTALL_KEY}\AsideIn"
; The file sameFolder writes for a moment to tell one folder by two names.
!define SAME_PROBE "kubetower-same-folder.probe"
; The same path as the shortcut `--install` wrote, so a shortcut somebody
; pinned from the Start menu keeps working across the upgrade.
!define START_MENU_LINK "$SMPROGRAMS\KubeTower.lnk"
!define DESKTOP_LINK "$DESKTOP\KubeTower.lnk"
; statefile.Dir() without KT_STATE_DIR: the password hash, the cluster names
; and colors, the layouts and the event archive.
!define STATE_DIR "$PROFILE\.kubetower"

Name "KubeTower"
OutFile "${OUTFILE}"
; The default is where Windows itself puts per-user installs. An existing
; install's folder wins over it, and `/D=` on the command line over both.
InstallDir "$LOCALAPPDATA\Programs\KubeTower"
InstallDirRegKey HKCU "${UNINSTALL_KEY}" "InstallLocation"
BrandingText "KubeTower ${VERSION}"

!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "Sections.nsh"
!include "FileFunc.nsh"

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"

; The folder checkFolder last accepted, so the directory page and the install
; section do not ask twice about the same one.
Var FolderChecked
!define MUI_ABORTWARNING
!define MUI_UNABORTWARNING

; ---------------------------------------------------------------------------
; Pages
; ---------------------------------------------------------------------------

!define MUI_WELCOMEPAGE_TEXT "This installs KubeTower ${VERSION} for your account only. It needs no administrator rights.$\r$\n$\r$\nClick Next to continue."
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "${LICENSE_FILE}"
!define MUI_PAGE_CUSTOMFUNCTION_LEAVE checkFolder
!insertmacro MUI_PAGE_DIRECTORY
!define MUI_COMPONENTSPAGE_TEXT_TOP "Choose the shortcuts to create. Both open the KubeTower window."
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
; One short line, and not the wall of text the binary's `--install` used to put
; in a message box: the window opens signed in, on this machine only.
!define MUI_FINISHPAGE_TEXT "KubeTower is installed. It opens already signed in, on this machine only."
!define MUI_FINISHPAGE_RUN "$INSTDIR\${EXE}"
!define MUI_FINISHPAGE_RUN_PARAMETERS "--app"
!define MUI_FINISHPAGE_RUN_TEXT "Launch KubeTower"
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!define MUI_COMPONENTSPAGE_TEXT_TOP "KubeTower is removed. Your settings are kept unless you tick the box below."
!insertmacro MUI_UNPAGE_COMPONENTS
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

; The setup's own version resource: Explorer's Properties dialog shows it, and
; ktbuild reads VERSION back out of it.
VIProductVersion "${VIVERSION}"
VIFileVersion "${VIVERSION}"
VIAddVersionKey /LANG=${LANG_ENGLISH} "ProductName" "KubeTower"
VIAddVersionKey /LANG=${LANG_ENGLISH} "ProductVersion" "${VERSION}"
VIAddVersionKey /LANG=${LANG_ENGLISH} "FileVersion" "${VERSION}"
VIAddVersionKey /LANG=${LANG_ENGLISH} "FileDescription" "KubeTower Setup"
VIAddVersionKey /LANG=${LANG_ENGLISH} "LegalCopyright" "GNU AGPL-3.0-only"

; ---------------------------------------------------------------------------
; KubeTower running
; ---------------------------------------------------------------------------

; The running executable cannot be deleted, so it is deleted first and, for
; an install, renamed aside when that fails: Windows lets a running program's
; file be renamed, and the process holding it - KubeTower itself, a
; `kubetower mcp` an assistant keeps running, a second instance - goes on with
; the old code while the new file takes the name. `--install` does the same
; (internal/launch, replaceExecutable), with the same `.old` name, swept by the
; next install. The uninstall never renames: it must not leave a program
; running from a folder it removes.
;
; Silent (`/S`, the console's own update), each attempt is tried again for ten
; seconds: just after KubeTower exits an antivirus or the indexer may still
; hold the file for a moment. Only then is the person asked to close
; KubeTower; silent, the answer is Cancel, the install stops with exit code 2
; and nothing changed. The console's update reads that exit code from its
; install log and says it (internal/updater).
; The names an executable is set aside to, in $R9, each by its exact name:
; `.old`, then `.1.old` to `.9.old` where that one was still held.
!define ASIDE_SLOTS 10

; isKubeTower takes a path off the stack and puts 1 there when it is a
; KubeTower executable, 0 for everything else: no such file, a folder, a link,
; and a file that names itself nothing or cannot be read. It is known by the
; InternalName of its version resource, which every release since 0.1.0
; carries (internal/launch/winres) and no setup does; the file is never run.
; A person's own file under one of the names above is not the setup's to
; remove, nor a reason to stop (internal/updater, RemoveAside).
!macro IS_KUBETOWER UN
  Function ${UN}isKubeTower
    Exch $0
    Push $1
    Push $2
    Push $3
    Push $4
    StrCpy $4 0
    ; FILE_ATTRIBUTE_REPARSE_POINT; every bit is set when nothing is there.
    System::Call 'kernel32::GetFileAttributesW(w r0) i .r1'
    IntOp $1 $1 & 0x400
    ${If} $1 == 0
      System::Call '$SYSDIR\version.dll::GetFileVersionInfoSizeW(w r0, p 0) i .r1'
      ${If} $1 > 0
        System::Alloc $1
        Pop $2
        ${If} $2 != 0
          System::Call '$SYSDIR\version.dll::GetFileVersionInfoW(w r0, i 0, i r1, p r2) i .r3'
          ${If} $3 != 0
            System::Call '$SYSDIR\version.dll::VerQueryValueW(p r2, w "\StringFileInfo\040904B0\InternalName", *p .r3, *i .r1) i .r0'
            ; The length counts the closing zero, and bounds the copy.
            ${If} $0 != 0
            ${AndIf} $1 > 0
            ${AndIf} $1 < 64
              System::Call 'kernel32::lstrcpynW(w .r0, p r3, i r1) p'
              ${If} $0 == "${EXE}"
                StrCpy $4 1
              ${EndIf}
            ${EndIf}
          ${EndIf}
          System::Free $2
        ${EndIf}
      ${EndIf}
    ${EndIf}
    StrCpy $0 $4
    Pop $4
    Pop $3
    Pop $2
    Pop $1
    Exch $0
  FunctionEnd
!macroend
!insertmacro IS_KUBETOWER ""
!insertmacro IS_KUBETOWER "un."

; asideAt puts the name of slot $R5, in $R9, in $R3, and in $R2 whether a KubeTower
; executable is there.
!macro ASIDE_AT UN
  ${If} $R5 == 0
    StrCpy $R3 "$R9\${EXE}.old"
  ${Else}
    StrCpy $R3 "$R9\${EXE}.$R5.old"
  ${EndIf}
  Push $R3
  Call ${UN}isKubeTower
  Pop $R2
!macroend

!macro DELETE_ASIDE UN
  Function ${UN}deleteAside
    StrCpy $R5 0
    ${Do}
      !insertmacro ASIDE_AT "${UN}"
      ${If} $R2 == 1
        Delete $R3
      ${EndIf}
      IntOp $R5 $R5 + 1
    ${LoopWhile} $R5 < ${ASIDE_SLOTS}
  FunctionEnd
!macroend
!insertmacro DELETE_ASIDE ""
!insertmacro DELETE_ASIDE "un."

!macro CLOSE_RUNNING UN
  Function ${UN}closeRunning
    StrCpy $R8 0
    retry:
    ClearErrors
    Delete "$R9\${EXE}"
    ${IfNot} ${Errors}
      Return
    ${EndIf}
    !if "${UN}" == ""
      ; An aside an earlier update left, when nothing holds it any more.
      Call deleteAside
      StrCpy $R7 0
      aside:
      ${If} $R7 == 0
        StrCpy $R6 "$R9\${EXE}.old"
      ${Else}
        StrCpy $R6 "$R9\${EXE}.$R7.old"
      ${EndIf}
      ${IfNot} ${FileExists} $R6
        ClearErrors
        Rename "$R9\${EXE}" $R6
        ${IfNot} ${Errors}
          DetailPrint "$R9\${EXE} is in use: renamed to $R6, removed by a later install."
          Return
        ${EndIf}
      ${EndIf}
      ; That name is taken too (an older aside still running, or a person's
      ; own file): the next one.
      IntOp $R7 $R7 + 1
      ${If} $R7 < ${ASIDE_SLOTS}
        Goto aside
      ${EndIf}
    !endif
    ${If} ${Silent}
    ${AndIf} $R8 < 20
      IntOp $R8 $R8 + 1
      Sleep 500
      Goto retry
    ${EndIf}
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "$R9\${EXE} cannot be replaced: KubeTower is running, or another program (an antivirus scan, for instance) holds the file.$\r$\n$\r$\nClose KubeTower, then click Retry." /SD IDCANCEL IDRETRY retry
    !if "${UN}" == ""
      Abort "KubeTower is still running. It was not updated; only earlier copies nothing ran were removed."
    !else
      Abort "KubeTower is still running. It was not uninstalled; only earlier copies nothing ran were removed."
    !endif
  FunctionEnd
!macroend
!insertmacro CLOSE_RUNNING ""
!insertmacro CLOSE_RUNNING "un."

; asideLeft sets $R4 to 1 when a KubeTower executable set aside is still in
; $R9, by the names deleteAside removes.
!macro ASIDE_LEFT UN
  Function ${UN}asideLeft
    StrCpy $R4 0
    StrCpy $R5 0
    ${Do}
      !insertmacro ASIDE_AT "${UN}"
      ${If} $R2 == 1
        StrCpy $R4 1
        Return
      ${EndIf}
      IntOp $R5 $R5 + 1
    ${LoopWhile} $R5 < ${ASIDE_SLOTS}
  FunctionEnd
!macroend
!insertmacro ASIDE_LEFT ""
!insertmacro ASIDE_LEFT "un."

; The uninstall, before it changes anything: an executable an update set
; aside in $R9 and something still runs (a `kubetower mcp` an assistant
; kept) would keep its folder and keep running from a removed install. Each
; is deleted, tried again for ten seconds when silent, then the person is
; asked to close it; silent, the answer is Cancel and the uninstall stops
; with exit code 2, having removed only the set-aside copies nothing ran.
Function un.closeAside
  StrCpy $R8 0
  retry:
  Call un.deleteAside
  Call un.asideLeft
  ${If} $R4 == 0
    Return
  ${EndIf}
  ${If} ${Silent}
  ${AndIf} $R8 < 20
    IntOp $R8 $R8 + 1
    Sleep 500
    Goto retry
  ${EndIf}
  MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "An earlier KubeTower, set aside in $R9 by an update, is still running (an assistant's kubetower mcp, for instance).$\r$\n$\r$\nClose it, then click Retry." /SD IDCANCEL IDRETRY retry
  Abort "An earlier KubeTower is still running. KubeTower was not uninstalled; only earlier copies nothing ran were removed."
FunctionEnd

; ---------------------------------------------------------------------------
; The install folder
; ---------------------------------------------------------------------------

; sameFolder sets $R0 to 1 when $R1 and $R2 name the same existing folder,
; however each is spelled: the same text (case aside), or the same 8.3 short
; form. Long names and short names map one to one, so a short /D= of the
; registered install compares equal and no other folder does. An empty $R1
; (nothing registered) is never the same.
Function sameFolder
  StrCpy $R0 0
  ${If} $R1 == ""
    Return
  ${EndIf}
  ${If} $R1 == $R2
    StrCpy $R0 1
    Return
  ${EndIf}
  ClearErrors
  GetFullPathName /SHORT $R3 $R1
  GetFullPathName /SHORT $R4 $R2
  ${IfNot} ${Errors}
  ${AndIf} $R3 != ""
  ${AndIf} $R3 == $R4
    StrCpy $R0 1
    Return
  ${EndIf}
  ; The same folder through another name: a drive letter `subst` made, or
  ; a junction. A file written through one name, then found through the
  ; other, says so; it is removed at once.
  ${If} ${FileExists} "$R1\*.*"
  ${AndIf} ${FileExists} "$R2\*.*"
    Delete "$R1\${SAME_PROBE}"
    ClearErrors
    FileOpen $R3 "$R2\${SAME_PROBE}" w
    ${IfNot} ${Errors}
      FileClose $R3
      ${If} ${FileExists} "$R1\${SAME_PROBE}"
        StrCpy $R0 1
      ${EndIf}
      Delete "$R2\${SAME_PROBE}"
    ${EndIf}
  ${EndIf}
FunctionEnd

; A folder is accepted when it is KubeTower's registered install (an upgrade),
; or does not exist yet, or is empty. The registered install is recognised
; however it is spelled (sameFolder): the console's own update passes `/D=` the
; folder it runs from as Windows gave it to the process, which may be its 8.3
; short name. Anything else - Downloads, a profile, a tools folder typed by
; hand or passed with /D=, a folder where the portable zip sits beside another
; product's uninstall.exe - is somebody's, and the files named like
; KubeTower's in it would be overwritten now and deleted on uninstall. So the
; person is asked, with No as the default; silent, the answer is No and the
; install stops with exit code 2. A registered install reached through a
; junction or a `subst` drive is recognised too (sameFolder).
;
; One more is accepted: the console's own update passes `/OWNFOLDER` when it
; read, in the folder it runs from, the setup's own uninstaller - its version
; resource names KubeTower (internal/updater, Detect). That is a setup install
; the registry no longer names: the folder or the profile moved, or it is seen
; through another drive letter. It is taken only where the folder holds
; KubeTower's executable, an uninstaller and LICENSING.md, which only
; KubeTower's setup writes, and only where the registered folder holds no
; KubeTower any more: a copy of an install, updated from its own console,
; would otherwise take the install over and delete the original's files. It is the console's, not a script's: the setup
; cannot read whose the uninstaller is.
Function checkFolder
  ${If} $FolderChecked == $INSTDIR
    Return
  ${EndIf}
  ReadRegStr $R1 HKCU "${UNINSTALL_KEY}" "InstallLocation"
  StrCpy $R2 $INSTDIR
  Call sameFolder
  ${If} $R0 == 1
    ; Installed under the name the registry has: a short name or a `subst`
    ; letter would name the shortcuts and Apps & features after a path that
    ; may not outlive the session.
    StrCpy $INSTDIR $R1
    StrCpy $FolderChecked $INSTDIR
    Return
  ${EndIf}
  StrCpy $R5 "gone"
  ${If} $R1 != ""
  ${AndIf} ${FileExists} "$R1\${EXE}"
    StrCpy $R5 "held"
  ${EndIf}
  ${GetParameters} $R3
  ClearErrors
  ${GetOptions} $R3 "/OWNFOLDER" $R4
  ${IfNot} ${Errors}
  ${AndIf} $R5 == "gone"
  ${AndIf} ${FileExists} "$INSTDIR\${EXE}"
  ${AndIf} ${FileExists} "$INSTDIR\${UNINSTALLER}"
  ${AndIf} ${FileExists} "$INSTDIR\LICENSING.md"
    StrCpy $FolderChecked $INSTDIR
    Return
  ${EndIf}
  StrCpy $1 "empty"
  ClearErrors
  FindFirst $2 $3 "$INSTDIR\*"
  ${DoUntil} ${Errors}
    ${If} $3 != "."
    ${AndIf} $3 != ".."
      StrCpy $1 "used"
      ${Break}
    ${EndIf}
    FindNext $2 $3
  ${Loop}
  FindClose $2
  ${If} $1 == "empty"
    StrCpy $FolderChecked $INSTDIR
    Return
  ${EndIf}
  MessageBox MB_YESNO|MB_ICONEXCLAMATION|MB_DEFBUTTON2 "$INSTDIR already holds files, and it is not where KubeTower is installed.$\r$\n$\r$\nInstall there anyway? Files in it named like KubeTower's (kubetower.exe, uninstall.exe, LICENSE, LICENSING.md, THIRD_PARTY_NOTICES.txt) would be replaced, and removed on uninstall. A folder of its own keeps them apart." /SD IDNO IDYES accept
  Abort
  accept:
  StrCpy $FolderChecked $INSTDIR
FunctionEnd

; ---------------------------------------------------------------------------
; Install
; ---------------------------------------------------------------------------

Section "KubeTower" SecApp
  SectionIn RO
  ; Again here, for /S, which shows no directory page.
  Call checkFolder
  StrCpy $R9 $INSTDIR
  Call closeRunning

  ; An upgrade that moves (/D=, or another folder chosen): the registered
  ; install is taken out of the old folder, by the same names the uninstaller
  ; uses, so it is neither orphaned without an uninstaller nor left running.
  ; The Apps & features row and the shortcuts are rewritten below.
  ReadRegStr $0 HKCU "${UNINSTALL_KEY}" "InstallLocation"
  StrCpy $R1 $0
  StrCpy $R2 $INSTDIR
  Call sameFolder
  ${If} $0 != ""
  ${AndIf} $R0 != 1
  ${AndIf} ${FileExists} "$0\${EXE}"
    StrCpy $R9 $0
    Call closeRunning
    Call deleteAside
    ; LICENSE and the rest were installed only by a setup, which leaves its
    ; uninstaller beside them; `--install` copied the executable alone.
    ${If} ${FileExists} "$0\${UNINSTALLER}"
      Delete "$0\LICENSE"
      Delete "$0\LICENSING.md"
      Delete "$0\THIRD_PARTY_NOTICES.txt"
      Delete "$0\${UNINSTALLER}"
    ${EndIf}
    RMDir "$0"
    ; Something still ran the old executable, so it was set aside there and
    ; the folder stays: named under ASIDE_KEY, beside any folder an earlier
    ; move left, for the console's next start to sweep (internal/updater,
    ; sweepLeftFolderMarks) and the uninstall to remove.
    StrCpy $R9 $0
    Call asideLeft
    ${If} $R4 == 1
      WriteRegStr HKCU "${ASIDE_KEY}" "$0" ""
    ${EndIf}
  ${EndIf}

  SetOutPath "$INSTDIR"
  ; What the binary's own install, or closeRunning above, set aside, once
  ; nothing holds it.
  StrCpy $R9 $INSTDIR
  Call deleteAside

  File "${EXE}"
  File "LICENSE"
  File "LICENSING.md"
  !ifdef NOTICES
    File "THIRD_PARTY_NOTICES.txt"
  !endif
  WriteUninstaller "$INSTDIR\${UNINSTALLER}"

  ; One Apps & features row, under the current user. Every value is written
  ; again on an upgrade, so the row a `--install` made now points at this
  ; uninstaller.
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "KubeTower"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "KubeTower"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\${EXE}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\${UNINSTALLER}"'
  ; What Apps & features and winget run to uninstall silently, as they expect
  ; it. **It returns before anything is uninstalled**: an NSIS uninstaller
  ; started without `_?=` copies itself to the temporary folder, starts the
  ; copy and exits 0, so it can delete itself. A script that needs the
  ; uninstall's own exit code runs `"<folder>\uninstall.exe" /S _?=<folder>`
  ; and waits on that - the uninstaller then cannot delete itself, so the
  ; script removes uninstall.exe and the folder afterwards (README, Install).
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\${UNINSTALLER}" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  ; The files this section installs, as the compiler measured them - not a
  ; walk of the folder, which would count whatever else is in it.
  SectionGetSize ${SecApp} $0
  IntFmt $0 "0x%08X" $0
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" "$0"
SectionEnd

; `--app`, as the Start-menu shortcut has always run it: a bare launch from a
; shortcut would infer the window, and a shortcut says so instead.
Section "Start-menu shortcut" SecStartMenu
  CreateShortcut "${START_MENU_LINK}" "$INSTDIR\${EXE}" "--app" "$INSTDIR\${EXE}" 0 SW_SHOWNORMAL "" "A Kubernetes console that runs on your own machine"
SectionEnd

Section "Desktop shortcut" SecDesktop
  CreateShortcut "${DESKTOP_LINK}" "$INSTDIR\${EXE}" "--app" "$INSTDIR\${EXE}" 0 SW_SHOWNORMAL "" "A Kubernetes console that runs on your own machine"
SectionEnd

; A shortcut left unticked on an upgrade is one the person does not want, so an
; earlier one is removed rather than left pointing at the new install.
Section "-shortcuts not asked for"
  ${IfNot} ${SectionIsSelected} ${SecStartMenu}
    Delete "${START_MENU_LINK}"
  ${EndIf}
  ${IfNot} ${SectionIsSelected} ${SecDesktop}
    Delete "${DESKTOP_LINK}"
  ${EndIf}
SectionEnd

; ---------------------------------------------------------------------------
; Uninstall
; ---------------------------------------------------------------------------

; NSIS runs this from a copy in the temporary folder, which is what lets it
; delete kubetower.exe and itself: the binary's own `--uninstall` could only
; apologize that Windows never deletes a running program.
Section "un.KubeTower" UnSecApp
  SectionIn RO
  ; Before anything is removed: what an update set aside, here and in every
  ; folder a move left (ASIDE_KEY), runs no more.
  StrCpy $R9 $INSTDIR
  Call un.closeAside
  StrCpy $6 0
  ${Do}
    EnumRegValue $7 HKCU "${ASIDE_KEY}" $6
    ${If} $7 == ""
      ${Break}
    ${EndIf}
    StrCpy $R9 $7
    Call un.closeAside
    IntOp $6 $6 + 1
  ${Loop}
  StrCpy $R9 $INSTDIR
  Call un.closeRunning
  ; The names the install wrote, and only those. The notices file only where
  ; this build installed one: a development build carries none, and a file of
  ; that name in the folder is then not this install's.
  Call un.deleteAside
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\LICENSING.md"
  !ifdef NOTICES
    Delete "$INSTDIR\THIRD_PARTY_NOTICES.txt"
  !endif
  Delete "$INSTDIR\${UNINSTALLER}"
  ; Only when empty: anything else in the folder is the person's.
  RMDir "$INSTDIR"
  ; The folders upgrades moved away from (ASIDE_KEY), emptied above.
  StrCpy $6 0
  ${Do}
    EnumRegValue $7 HKCU "${ASIDE_KEY}" $6
    ${If} $7 == ""
      ${Break}
    ${EndIf}
    StrCpy $R9 $7
    Call un.deleteAside
    RMDir "$7"
    IntOp $6 $6 + 1
  ${Loop}
  Delete "${START_MENU_LINK}"
  Delete "${DESKTOP_LINK}"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
SectionEnd

; Unticked by default. The state directory is the one thing here that cannot
; be regenerated - the event archive above all - and a reinstall next week
; picks all of it up again.
Section /o "un.Also delete my KubeTower settings" UnSecState
  RMDir /r "${STATE_DIR}"
SectionEnd

; ---------------------------------------------------------------------------
; What each checkbox does, under the list
; ---------------------------------------------------------------------------

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecApp} "The program, its uninstaller and its Apps & features entry."
  !insertmacro MUI_DESCRIPTION_TEXT ${SecStartMenu} "KubeTower in the Start menu."
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesktop} "KubeTower on the desktop."
!insertmacro MUI_FUNCTION_DESCRIPTION_END

!insertmacro MUI_UNFUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${UnSecApp} "The program, its shortcuts and its Apps & features entry."
  !insertmacro MUI_DESCRIPTION_TEXT ${UnSecState} "Deletes ${STATE_DIR}: the password hash, the cluster names and colors, the layouts and the event archive. Left alone, reinstalling picks all of it up again."
!insertmacro MUI_UNFUNCTION_DESCRIPTION_END
