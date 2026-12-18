Unicode true

!define UNINST_KEY_NAME "AtlasDesktop"
!include "wails_tools.nsh"
!include "MUI2.nsh"
!include "..\..\bin\renderer-cleanup.nsh"

VIProductVersion "${INFO_PRODUCTVERSION}.0"
VIFileVersion "${INFO_PRODUCTVERSION}.0"
VIAddVersionKey "CompanyName" "${INFO_COMPANYNAME}"
VIAddVersionKey "FileDescription" "Atlas Windows Installer"
VIAddVersionKey "ProductVersion" "${INFO_PRODUCTVERSION}"
VIAddVersionKey "FileVersion" "${INFO_PRODUCTVERSION}"
VIAddVersionKey "LegalCopyright" "${INFO_COMPANYNAME}"
VIAddVersionKey "ProductName" "${INFO_PRODUCTNAME}"
ManifestDPIAware true

Name "${INFO_PRODUCTNAME}"
OutFile "..\..\bin\${INFO_PROJECTNAME}-${ARCH}-installer.exe"
InstallDir "$LOCALAPPDATA\Programs\Atlas"
InstallDirRegKey HKCU "${UNINST_KEY}" "InstallLocation"

!define MUI_ICON "..\icon.ico"
!define MUI_UNICON "..\icon.ico"
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "Russian"

Function .onInit
  !insertmacro wails.checkArchitecture
FunctionEnd

Section
  !insertmacro wails.setShellContext
  !insertmacro AtlasCheckRendererTree
  SetRegView 64
  ReadRegStr $0 HKCU "${UNINST_KEY}" "InstallLocation"
  StrCmp $0 $INSTDIR 0 new_install
  IfFileExists "$INSTDIR\uninstall.exe" 0 new_install
  ExecWait '"$INSTDIR\uninstall.exe" /S _?=$INSTDIR' $1
  StrCmp $1 0 new_install
  Abort "Close Atlas and retry installation."
  new_install:
  SetOutPath "$INSTDIR"
  !insertmacro wails.files
  File "..\..\bin\THIRD-PARTY-NOTICES.txt"
  SetOutPath "$INSTDIR\renderers"
  File /r "..\..\bin\renderers\*"
  SetOutPath "$INSTDIR"
  CreateShortcut "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk" "$INSTDIR\${PRODUCT_EXECUTABLE}"
  !insertmacro wails.writeUninstaller
  SetRegView 64
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
SectionEnd

Section "uninstall"
  !insertmacro wails.setShellContext
  !insertmacro AtlasCheckRendererTree
  Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"
  Delete "$INSTDIR\THIRD-PARTY-NOTICES.txt"
  Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"
  !insertmacro AtlasDeleteRenderers
  !insertmacro wails.deleteUninstaller
  RMDir "$INSTDIR"
SectionEnd
