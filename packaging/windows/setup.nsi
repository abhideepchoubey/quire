; Installs Quire for the current user. Built by packaging/build.sh.
Unicode true
!include MUI2.nsh
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Quire"
Name "Quire"
OutFile "${OUT}"
RequestExecutionLevel user
InstallDir "$LOCALAPPDATA\Programs\Quire"
SetCompressor /SOLID lzma
ManifestDPIAware true
VIProductVersion "${VERSION}.0"
VIAddVersionKey ProductName "Quire"
VIAddVersionKey FileDescription "Quire Setup"
VIAddVersionKey FileVersion "${VERSION}"
VIAddVersionKey CompanyName "Abhideep Choubey"
VIAddVersionKey LegalCopyright "The Quire authors"
!define MUI_ICON "quire.ico"
!define MUI_UNICON "quire.ico"
!define MUI_FINISHPAGE_RUN "$INSTDIR\quire.exe"
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Section
  SetOutPath "$INSTDIR"
again:
  ClearErrors
  Delete "$INSTDIR\quire.exe"
  IfErrors 0 free
    MessageBox MB_RETRYCANCEL "Quire is open. Save your work, close it, then choose Retry." /SD IDCANCEL IDRETRY again
    SetErrorLevel 1
    Abort
free:
  File "${SRC}\quire.exe"
  File "${SRC}\LICENSE"
  File "${SRC}\THIRD_PARTY_LICENSES"
  WriteUninstaller "$INSTDIR\uninstall.exe"
  CreateShortcut "$SMPROGRAMS\Quire.lnk" "$INSTDIR\quire.exe"
  WriteRegStr HKCU "Software\Classes\Quire.pdf" "" "PDF document"
  WriteRegStr HKCU "Software\Classes\Quire.pdf\DefaultIcon" "" "$INSTDIR\quire.exe,0"
  WriteRegStr HKCU "Software\Classes\Quire.pdf\shell\open\command" "" '"$INSTDIR\quire.exe" "%1"'
  WriteRegStr HKCU "Software\Classes\.pdf\OpenWithProgids" "Quire.pdf" ""
  WriteRegStr HKCU "Software\Quire\Capabilities" "ApplicationName" "Quire"
  WriteRegStr HKCU "Software\Quire\Capabilities" "ApplicationDescription" "Mark up, sign, fill in and edit PDF documents"
  WriteRegStr HKCU "Software\Quire\Capabilities\FileAssociations" ".pdf" "Quire.pdf"
  WriteRegStr HKCU "Software\RegisteredApplications" "Quire" "Software\Quire\Capabilities"
  WriteRegStr HKCU "${KEY}" "DisplayName" "Quire"
  WriteRegStr HKCU "${KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${KEY}" "Publisher" "Abhideep Choubey"
  WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\quire.exe"
  WriteRegStr HKCU "${KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${KEY}" "NoRepair" 1
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
SectionEnd

; Settings, signatures and digital IDs stay in %LOCALAPPDATA%\Quire\Data.
Section Uninstall
  Delete "$INSTDIR\quire.exe"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\THIRD_PARTY_LICENSES"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  RMDir /r "$LOCALAPPDATA\Quire\Cache"
  Delete "$SMPROGRAMS\Quire.lnk"
  DeleteRegKey HKCU "Software\Classes\Quire.pdf"
  DeleteRegValue HKCU "Software\Classes\.pdf\OpenWithProgids" "Quire.pdf"
  DeleteRegKey HKCU "Software\Quire"
  DeleteRegValue HKCU "Software\RegisteredApplications" "Quire"
  DeleteRegKey HKCU "${KEY}"
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
SectionEnd
