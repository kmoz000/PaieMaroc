Unicode true

####
## Please note: Template replacements don't work in this file. They are provided with default defines like
## mentioned underneath.
## If the keyword is not defined, "wails_tools.nsh" will populate them with the values from ProjectInfo.
## If they are defined here, "wails_tools.nsh" will not touch them. This allows to use this project.nsi manually
## from outside of Wails for debugging and development of the installer.
##
## For development first make a wails nsis build to populate the "wails_tools.nsh":
## > wails build --target windows/amd64 --nsis
## Then you can call makensis on this file with specifying the path to your binary:
## For a AMD64 only installer:
## > makensis -DARG_WAILS_AMD64_BINARY=..\..\bin\app.exe
## For a ARM64 only installer:
## > makensis -DARG_WAILS_ARM64_BINARY=..\..\bin\app.exe
## For a installer with both architectures:
## > makensis -DARG_WAILS_AMD64_BINARY=..\..\bin\app-amd64.exe -DARG_WAILS_ARM64_BINARY=..\..\bin\app-arm64.exe
####
## The following information is taken from the ProjectInfo file, but they can be overwritten here.
####
## !define INFO_PROJECTNAME    "MyProject" # Default "{{.Name}}"
## !define INFO_COMPANYNAME    "MyCompany" # Default "{{.Info.CompanyName}}"
## !define INFO_PRODUCTNAME    "MyProduct" # Default "{{.Info.ProductName}}"
## !define INFO_PRODUCTVERSION "1.0.0"     # Default "{{.Info.ProductVersion}}"
## !define INFO_COPYRIGHT      "Copyright" # Default "{{.Info.Copyright}}"
###
## !define PRODUCT_EXECUTABLE  "Application.exe"      # Default "${INFO_PROJECTNAME}.exe"
## !define UNINST_KEY_NAME     "UninstKeyInRegistry"  # Default "${INFO_COMPANYNAME}${INFO_PRODUCTNAME}"
####
## !define REQUEST_EXECUTION_LEVEL "admin"            # Default "admin"  see also https://nsis.sourceforge.io/Docs/Chapter4.html
####
## Include the wails tools
####
## Radex Paie & RH: fixed identifiers (the product name contains "&" and spaces).
!define UNINST_KEY_NAME "RadexPaieRH"
!define PRODUCT_EXECUTABLE "RadexPaieRH.exe"
!define FIREWALL_RULE "Radex Paie & RH - Collecteur pointeuses"
## Pre-rename installation (PaieMaroc 0.4.x and earlier), removed by this installer.
!define LEGACY_UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\PaieMarocPaieMaroc"
!define LEGACY_SHORTCUT "PaieMaroc.lnk"
!define LEGACY_FIREWALL_RULE "PaieMaroc - Collecteur pointeuses"

!include "wails_tools.nsh"

## Sign the application before NSIS embeds it in the installer.
!if "$%PAIEMAROC_SIGN_SCRIPT%" != ""
  !ifdef ARG_WAILS_AMD64_BINARY
    !system 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$%PAIEMAROC_SIGN_SCRIPT%" "${ARG_WAILS_AMD64_BINARY}"' = 0
  !endif
  !ifdef ARG_WAILS_ARM64_BINARY
    !system 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$%PAIEMAROC_SIGN_SCRIPT%" "${ARG_WAILS_ARM64_BINARY}"' = 0
  !endif
!endif

# The version information for this two must consist of 4 parts
VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion    "${INFO_PRODUCTVERSION}.0"

VIAddVersionKey "CompanyName"     "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "${INFO_PRODUCTNAME} Installer"
VIAddVersionKey "ProductVersion"  "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion"     "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright"  "${INFO_COPYRIGHT}"
VIAddVersionKey "ProductName"     "${INFO_PRODUCTNAME}"

# Enable HiDPI support. https://nsis.sourceforge.io/Reference/ManifestDPIAware
ManifestDPIAware true

!include "MUI.nsh"
!include "LogicLib.nsh"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
# !define MUI_WELCOMEFINISHPAGE_BITMAP "resources\leftimage.bmp" #Include this to add a bitmap on the left side of the Welcome Page. Must be a size of 164x314
!define MUI_FINISHPAGE_NOAUTOCLOSE # Wait on the INSTFILES page so the user can take a look into the details of the installation steps
!define MUI_ABORTWARNING # This will warn the user if they exit from the installer.

!insertmacro MUI_PAGE_WELCOME # Welcome to the installer page.
!insertmacro MUI_PAGE_LICENSE "resources\eula.txt" # EULA (UTF-8 with BOM, CRLF). No page is shown in silent mode (/S).
!insertmacro MUI_PAGE_DIRECTORY # In which folder install page.
!insertmacro MUI_PAGE_INSTFILES # Installing page.
!insertmacro MUI_PAGE_FINISH # Finished installation page.

!insertmacro MUI_UNPAGE_COMPONENTS # « Supprimer aussi les données » (unchecked; never in silent mode)
!insertmacro MUI_UNPAGE_INSTFILES # Uinstalling page

!insertmacro MUI_LANGUAGE "French" # Interface d'installation Radex Paie & RH

## The following two statements can be used to sign the installer and the uninstaller. The path to the binaries are provided in %1
## The release workflow sets PAIEMAROC_SIGN_SCRIPT. Both executables must be
## signed: Windows otherwise identifies the uninstaller as an unknown publisher.
!if "$%PAIEMAROC_SIGN_SCRIPT%" != ""
!uninstfinalize 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$%PAIEMAROC_SIGN_SCRIPT%" "%1"' = 0
!finalize 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$%PAIEMAROC_SIGN_SCRIPT%" "%1"' = 0
!endif

Name "${INFO_PRODUCTNAME}" "Radex Paie && RH"
OutFile "..\..\bin\${INFO_PROJECTNAME}-${ARCH}-installer.exe" # Name of the installer's file.
!ifdef WAILS_INSTALL_SCOPE
  !if "${WAILS_INSTALL_SCOPE}" == "user"
    # A non-elevated installer must only write inside the current user's profile.
    InstallDir "$LOCALAPPDATA\Programs\RadexPaieRH"
  !else
    InstallDir "$PROGRAMFILES64\Radex\RadexPaieRH"
  !endif
!else
  InstallDir "$PROGRAMFILES64\Radex\RadexPaieRH"
!endif
ShowInstDetails show # This will always show the installation details.

Function .onInit
   !insertmacro wails.checkArchitecture
FunctionEnd

; Removes the program files, shortcuts, firewall rule and uninstall entry of
; a pre-rename (PaieMaroc) per-user installation. Payroll data is never
; touched: it lives in %APPDATA% and %ProgramData%, and the application
; migrates it (and the PaieMarocDB service) on its first start.
Function RemoveLegacyInstall
    ReadRegStr $0 HKCU "${LEGACY_UNINST_KEY}" "DisplayIcon"
    ${If} $0 == ""
        Return
    ${EndIf}
    ${If} $0 == "$LOCALAPPDATA\Programs\PaieMaroc\PaieMaroc.exe"
        ; Ask a running pre-rename instance to close (it holds its folder).
        nsExec::ExecToLog 'taskkill /IM PaieMaroc.exe'
        Sleep 1000
        RMDir /r "$LOCALAPPDATA\Programs\PaieMaroc"
    ${EndIf}
    Delete "$SMPROGRAMS\${LEGACY_SHORTCUT}"
    Delete "$DESKTOP\${LEGACY_SHORTCUT}"
    nsExec::ExecToLog 'netsh advfirewall firewall delete rule name="${LEGACY_FIREWALL_RULE}"'
    DeleteRegKey HKCU "${LEGACY_UNINST_KEY}"
FunctionEnd


; Closes a running Radex Paie & RH of this Windows account before files are
; replaced or removed: asks first in interactive mode, closes by itself in
; silent mode (/S, in-app update). The window is asked to close (WM_CLOSE,
; normal shutdown), then forced after 15 s. The PostgreSQL server of the
; account keeps running: its files are in %LOCALAPPDATA%, not in $INSTDIR.
!macro RADEX_CLOSE_APP UN
Function ${UN}CloseRunningApp
    ReadEnvStr $R1 "USERNAME"
    StrCpy $R2 0
    loop:
        nsExec::ExecToStack 'cmd /c tasklist /FI "IMAGENAME eq ${PRODUCT_EXECUTABLE}" /FI "USERNAME eq $R1" /NH | find /I "${PRODUCT_EXECUTABLE}"'
        Pop $0
        Pop $1
        ${If} $0 != 0
            Return
        ${EndIf}
        ${If} $R2 == 0
            ${IfNot} ${Silent}
                MessageBox MB_OKCANCEL|MB_ICONINFORMATION "Radex Paie & RH est ouvert. Il va être fermé pour continuer (vos données sont enregistrées)." IDOK closeit
                Abort
                closeit:
            ${EndIf}
            nsExec::Exec 'taskkill /FI "USERNAME eq $R1" /IM ${PRODUCT_EXECUTABLE}'
        ${EndIf}
        IntOp $R2 $R2 + 1
        ${If} $R2 > 15
            nsExec::Exec 'taskkill /F /FI "USERNAME eq $R1" /IM ${PRODUCT_EXECUTABLE}'
            Sleep 1500
            Return
        ${EndIf}
        Sleep 1000
        Goto loop
FunctionEnd
!macroend
!insertmacro RADEX_CLOSE_APP ""
!insertmacro RADEX_CLOSE_APP "un."

; Interrupted first starts leave %LOCALAPPDATA%\RadexPaieRH\postgres\postgres-partial-*
; (the application also removes them at start).
Function CleanPartialExtractions
    FindFirst $0 $1 "$LOCALAPPDATA\RadexPaieRH\postgres\postgres-partial-*"
    loop:
        StrCmp $1 "" done
        RMDir /r "$LOCALAPPDATA\RadexPaieRH\postgres\$1"
        FindNext $0 $1
        Goto loop
    done:
    FindClose $0
FunctionEnd

Section
    !insertmacro wails.setShellContext

    Call CloseRunningApp
    Call RemoveLegacyInstall
    Call CleanPartialExtractions

    !insertmacro wails.webview2runtime

    SetOutPath $INSTDIR

    !insertmacro wails.files

    ; Bundled PostgreSQL (extracted and started by the app on first launch).
    SetOutPath "$INSTDIR\postgres"
    File "..\..\postgres\postgres-windows-x86_64.txz"
    SetOutPath $INSTDIR

    CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
    CreateShortCut "$DESKTOP\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"

    !insertmacro wails.associateFiles
    !insertmacro wails.associateCustomProtocols

    ; Allow the ZKTeco PUSH/ADMS collector on private/domain networks only (never public Wi-Fi).
    nsExec::ExecToLog 'netsh advfirewall firewall delete rule name="${FIREWALL_RULE}"'
    nsExec::ExecToLog 'netsh advfirewall firewall add rule name="${FIREWALL_RULE}" dir=in action=allow program="$INSTDIR\${PRODUCT_EXECUTABLE}" protocol=TCP profile=private,domain enable=yes'

    !insertmacro wails.writeUninstaller
SectionEnd

; Interactive uninstall only (unchecked by default, never in silent mode):
; this account's database, backups and settings. Its PostgreSQL server is
; stopped first (only processes running from this account's folder).
Section /o "un.Supprimer aussi les données (base de paie, sauvegardes, réglages)" SecRemoveData
    nsExec::ExecToLog `powershell.exe -NoProfile -NonInteractive -Command "Get-Process postgres,pg_ctl -ErrorAction SilentlyContinue | Where-Object { try { $$_.Path -like ($$env:LOCALAPPDATA + '\RadexPaieRH\*') } catch { $$false } } | Stop-Process -Force"`
    Sleep 2000
    RMDir /r "$LOCALAPPDATA\RadexPaieRH"
    RMDir /r "$APPDATA\RadexPaieRH"
SectionEnd

Section "-un.Programme"
    !insertmacro wails.setShellContext

    Call un.CloseRunningApp

    nsExec::ExecToLog 'netsh advfirewall firewall delete rule name="${FIREWALL_RULE}"'
    nsExec::ExecToLog 'netsh advfirewall firewall delete rule name="${LEGACY_FIREWALL_RULE}"'

    ; Remove the RadexPaieRHDB service (and PaieMarocDB, used by installations
    ; whose data was not migrated yet) with one UAC prompt, but keep the
    ; payroll data in %ProgramData%\RadexPaieRH\postgres (or
    ; %ProgramData%\PaieMaroc\postgres): deleting it is the user's decision.
    StrCpy $2 0
    nsExec::ExecToStack 'sc.exe query RadexPaieRHDB'
    Pop $0
    Pop $1
    ${If} $0 == 0
        StrCpy $2 1
    ${EndIf}
    nsExec::ExecToStack 'sc.exe query PaieMarocDB'
    Pop $0
    Pop $1
    ${If} $0 == 0
        StrCpy $2 1
    ${EndIf}
    ${If} $2 == 1
        nsExec::ExecToLog `powershell.exe -NoProfile -NonInteractive -Command "Start-Process -FilePath powershell.exe -Verb RunAs -Wait -WindowStyle Hidden -ArgumentList '-NoProfile','-Command','foreach ($$n in @(''RadexPaieRHDB'',''PaieMarocDB'')) { Stop-Service -Name $$n -ErrorAction SilentlyContinue; sc.exe delete $$n }'"`
    ${EndIf}

    RMDir /r "$AppData\${PRODUCT_EXECUTABLE}" # Remove the WebView2 DataPath

    RMDir /r $INSTDIR

    Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
    Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"
    Delete "$SMPROGRAMS\${LEGACY_SHORTCUT}"
    Delete "$DESKTOP\${LEGACY_SHORTCUT}"

    !insertmacro wails.unassociateFiles
    !insertmacro wails.unassociateCustomProtocols

    !insertmacro wails.deleteUninstaller
SectionEnd
