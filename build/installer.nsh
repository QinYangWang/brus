!macro customInstall
  WriteRegStr HKCU "Software\Classes\Directory\shell\Brus" "" "Open with Brus"
  WriteRegStr HKCU "Software\Classes\Directory\shell\Brus" "Icon" "$INSTDIR\Brus.exe,0"
  WriteRegStr HKCU "Software\Classes\Directory\shell\Brus\command" "" '"$INSTDIR\Brus.exe" "%1"'
!macroend

!macro customUnInstall
  DeleteRegKey HKCU "Software\Classes\Directory\shell\Brus"
!macroend
