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

Section
    !insertmacro wails.setShellContext

    Call RemoveLegacyInstall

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

Section "uninstall"
    !insertmacro wails.setShellContext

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
