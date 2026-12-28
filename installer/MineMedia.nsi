Unicode true
ManifestDPIAware true
!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "x64.nsh"
!include "Sections.nsh"
!include "StrFunc.nsh"
!include "nsDialogs.nsh"
!include "FileFunc.nsh"
!include "TextFunc.nsh"

; 제거 화면에서 고른 것
Var UnAI
Var UnData
Var UnMine
Var UnCbAI
Var UnCbData
Var UnCbMine
${StrStr}

!define APPNAME "MineMedia"
!define APPTITLE "MineMedia (TubeDeck + MineMusicPlayer + MineImageViewer + PC 리모컨)"
!define VERSION "2.1.189"
!define UNINSTKEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\MineMedia"

Name "${APPTITLE}"
OutFile "MineMedia_Setup.exe"
InstallDir "$PROGRAMFILES64\MineMedia"
InstallDirRegKey HKLM "Software\MineMedia" "InstallDir"
RequestExecutionLevel admin
SetCompressor /SOLID lzma
BrandingText "MineMedia ${VERSION} · © octopusy"
VIProductVersion "2.1.189.0"
VIAddVersionKey /LANG=1042 "ProductName" "${APPTITLE}"
VIAddVersionKey /LANG=1042 "FileDescription" "TubeDeck · MineMusicPlayer · MineImageViewer · PC 리모컨 설치"
VIAddVersionKey /LANG=1042 "FileVersion" "${VERSION}"
VIAddVersionKey /LANG=1042 "ProductVersion" "${VERSION}"
VIAddVersionKey /LANG=1042 "LegalCopyright" "© octopusy"
VIAddVersionKey /LANG=1042 "CompanyName" "octopusy"

!define MUI_ICON "files\setup.ico"
!define MUI_UNICON "files\setup.ico"
!define MUI_ABORTWARNING
!define MUI_COMPONENTSPAGE_SMALLDESC

!define MUI_WELCOMEPAGE_TITLE "MineMedia 설치"
!define MUI_WELCOMEPAGE_TEXT "이 프로그램은 다음 네 가지를 함께 설치합니다. (트레이 아이콘은 하나로 모아 보여 줍니다)$\r$\n$\r$\n  • TubeDeck — 광고 없이 보는 유튜브, 여러 영상 동시 보기$\r$\n  • MineMusicPlayer — 차트 음악 + PC 음악 파일 플레이어 (가사·내 리스트)$\r$\n  • MineImageViewer — 광고 없는 사진 뷰어 (자르기·크기·형식 변환)$\r$\n  • PC 리모컨 — 폰을 터치패드·키보드로 써서 이 PC를 조작$\r$\n$\r$\nProgram Files 폴더에 설치하므로 관리자 권한이 필요합니다.$\r$\n설정·내 리스트 같은 데이터는 지금처럼 사용자 폴더에 저장됩니다.$\r$\n설치 중에 실행 중인 프로그램은 자동으로 닫힙니다.$\r$\n$\r$\n[다음]을 눌러 계속하세요."
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "설치가 끝났습니다"
!define MUI_FINISHPAGE_TEXT "시작 메뉴의 'MineMedia' 폴더와 바탕 화면 아이콘으로 실행할 수 있습니다.$\r$\n$\r$\nWindows 11에서는 오른쪽 클릭하자마자 전체 메뉴가 보이도록 바뀌며, 다음에 로그인할 때 적용됩니다. TubeDeck·MineMusicPlayer 설정에서 바로 적용하거나 끌 수 있습니다.$\r$\n$\r$\n처음 실행할 때 재생 도구를 준비하느라 1~2분 걸릴 수 있습니다.$\r$\n'Windows의 PC 보호' 창이 뜨면 [추가 정보] → [실행]을 누르세요."
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
UninstPage custom un.OptsShow un.OptsLeave
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "Korean"

; 실행 중인 두 프로그램을 닫음 (먼저 정상 종료 요청, 안 되면 강제 종료)
!macro CloseApps
  DetailPrint "실행 중인 프로그램을 닫는 중…"
  nsExec::Exec 'powershell -NoProfile -NonInteractive -WindowStyle Hidden -Command "foreach($$p in 37861,37851,37871,37881,37890){ try { Invoke-WebRequest -UseBasicParsing -Method Post -TimeoutSec 2 -Uri (\"http://127.0.0.1:\" + $$p + \"/api/quit\") | Out-Null } catch {} }"'
  Pop $0
  Sleep 1500
  ; 트레이를 먼저 닫음 (트레이가 프로그램을 다시 띄우는 일이 없게)
  ; MineMedia AI 도우미(옛 판 코드로 떠 있으면 새 판이 안 쓰임)도 끔. 다음에 쓸 때 새 판으로 다시 켜짐
  nsExec::Exec 'powershell -NoProfile -NonInteractive -WindowStyle Hidden -Command "try { Invoke-WebRequest -UseBasicParsing -Method Post -TimeoutSec 2 -Uri http://127.0.0.1:37891/quit | Out-Null } catch {}"'
  Pop $0
  nsExec::Exec 'taskkill /F /IM MineMediaTray.exe'
  Pop $0
  nsExec::Exec 'taskkill /F /IM MineTubeDeck.exe'
  Pop $0
  nsExec::Exec 'taskkill /F /IM MineMusicPlayer.exe'
  Pop $0
  nsExec::Exec 'taskkill /F /IM MineImageViewer.exe'
  Pop $0
  nsExec::Exec 'taskkill /F /IM MinePCRemote.exe'
  Pop $0
  Sleep 1200 ; 강제 종료는 바로 끝나지 않아서 파일을 놓을 때까지 조금 기다림
!macroend

; 실행 파일을 덮어쓰기 전에 비켜 둠
; 프로그램을 닫아도 탐색기가 아이콘을 읽느라(사진 파일 아이콘 = MineImageViewer.exe 안의 아이콘) 파일을 잡고 있으면
; 덮어쓸 수 없어 '파일을 열 수 없습니다'가 뜸. 쓰는 중인 파일도 이름은 바꿀 수 있어서, 옛 파일은 이름을 바꿔 두고
; 새 파일을 쓴 뒤 옛 파일은 지금 지우거나(안 되면) 다음 재부팅 때 지움
!macro PrepExe PATH
  Delete "${PATH}.*.old"
  ClearErrors
  Delete "${PATH}"
  ${If} ${FileExists} "${PATH}"
    System::Call 'kernel32::GetTickCount()i.r9'
    Rename "${PATH}" "${PATH}.$9.old"
    Delete /REBOOTOK "${PATH}.$9.old"
    DetailPrint "사용 중인 파일을 비켜 두고 새로 씀: ${PATH}"
  ${EndIf}
!macroend


; 탐색기 오른쪽 클릭 'TubeDeck으로 열기' (동영상 파일·폴더)
!define TD_EXE "$INSTDIR\TubeDeck\MineTubeDeck.exe"
!macro SubCmd KEY ID LABEL EXE ARGS
  WriteRegStr HKLM "${KEY}\shell\${ID}" "MUIVerb" "${LABEL}"
  WriteRegStr HKLM "${KEY}\shell\${ID}\command" "" '"${EXE}" ${ARGS}'
!macroend
!macro SubMenu KEY LABEL EXE
  DeleteRegKey HKLM "${KEY}"
  WriteRegStr HKLM "${KEY}" "MUIVerb" "${LABEL}"
  WriteRegStr HKLM "${KEY}" "Icon" '"${EXE}",0'
  WriteRegStr HKLM "${KEY}" "SubCommands" ""
  WriteRegStr HKLM "${KEY}" "MultiSelectModel" "Player"
!macroend
!macro CtxExt EXT
  !insertmacro SubMenu "Software\Classes\SystemFileAssociations\.${EXT}\shell\TubeDeck" "TubeDeck" "${TD_EXE}"
  !insertmacro SubCmd "Software\Classes\SystemFileAssociations\.${EXT}\shell\TubeDeck" "01play" "바로 재생" "${TD_EXE}" '--play "%1"'
  !insertmacro SubCmd "Software\Classes\SystemFileAssociations\.${EXT}\shell\TubeDeck" "02add" "내 동영상에 추가" "${TD_EXE}" '--add "%1"'
!macroend
!macro UnCtxExt EXT
  DeleteRegKey HKLM "Software\Classes\SystemFileAssociations\.${EXT}\shell\TubeDeck"
!macroend
!macro CtxAll MAC
  !insertmacro ${MAC} mp4
  !insertmacro ${MAC} m4v
  !insertmacro ${MAC} mkv
  !insertmacro ${MAC} avi
  !insertmacro ${MAC} wmv
  !insertmacro ${MAC} mov
  !insertmacro ${MAC} flv
  !insertmacro ${MAC} webm
  !insertmacro ${MAC} mpg
  !insertmacro ${MAC} mpeg
  !insertmacro ${MAC} ts
  !insertmacro ${MAC} m2ts
  !insertmacro ${MAC} mts
  !insertmacro ${MAC} 3gp
  !insertmacro ${MAC} vob
  !insertmacro ${MAC} asf
  !insertmacro ${MAC} divx
  !insertmacro ${MAC} ogv
  !insertmacro ${MAC} rm
  !insertmacro ${MAC} rmvb
  !insertmacro ${MAC} f4v
!macroend

!macro FwAllow NAME EXE PORT
  nsExec::Exec 'netsh advfirewall firewall delete rule name="${NAME}"'
  Pop $0
  nsExec::Exec 'netsh advfirewall firewall add rule name="${NAME}" dir=in action=allow program="${EXE}" protocol=TCP localport=${PORT} profile=any remoteip=localsubnet'
  Pop $0
!macroend
!macro FwAllowMdns NAME EXE
  nsExec::Exec 'netsh advfirewall firewall delete rule name="${NAME}"'
  Pop $0
  nsExec::Exec 'netsh advfirewall firewall add rule name="${NAME}" dir=in action=allow program="${EXE}" protocol=UDP localport=5353 profile=any'
  Pop $0
!macroend
!macro FwRemove NAME
  nsExec::Exec 'netsh advfirewall firewall delete rule name="${NAME}"'
  Pop $0
!macroend

; ---- MineMusicPlayer: 음악 파일 오른쪽 클릭 메뉴 ----
!define MP_EXE "$INSTDIR\MineMusicPlayer\MineMusicPlayer.exe"
!macro MpExt EXT
  !insertmacro SubMenu "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineMusicPlayer" "MineMusicPlayer" "${MP_EXE}"
  !insertmacro SubCmd "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineMusicPlayer" "01play" "바로 재생" "${MP_EXE}" '--play "%1"'
  !insertmacro SubCmd "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineMusicPlayer" "02add" "내 음악에 추가" "${MP_EXE}" '--add "%1"'
  WriteRegStr HKLM "Software\Classes\.${EXT}\OpenWithProgids" "MineMusicPlayer.Audio" ""
!macroend
!macro UnMpExt EXT
  DeleteRegKey HKLM "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineMusicPlayer"
  DeleteRegValue HKLM "Software\Classes\.${EXT}\OpenWithProgids" "MineMusicPlayer.Audio"
!macroend
!macro MpAll MAC
  !insertmacro ${MAC} mp3
  !insertmacro ${MAC} m4a
  !insertmacro ${MAC} m4b
  !insertmacro ${MAC} aac
  !insertmacro ${MAC} flac
  !insertmacro ${MAC} ogg
  !insertmacro ${MAC} oga
  !insertmacro ${MAC} opus
  !insertmacro ${MAC} wav
  !insertmacro ${MAC} weba
  !insertmacro ${MAC} wma
  !insertmacro ${MAC} ape
  !insertmacro ${MAC} aiff
  !insertmacro ${MAC} aif
  !insertmacro ${MAC} aifc
  !insertmacro ${MAC} dsf
  !insertmacro ${MAC} dff
  !insertmacro ${MAC} ac3
  !insertmacro ${MAC} mka
  !insertmacro ${MAC} wv
  !insertmacro ${MAC} tta
  !insertmacro ${MAC} mp2
  !insertmacro ${MAC} amr
  !insertmacro ${MAC} caf
!macroend

; ---- MineImageViewer: 오른쪽 클릭 메뉴·기본 앱 등록 ----
!define MIV_EXE "$INSTDIR\MineImageViewer\MineImageViewer.exe"
!define MIV_CAP "Software\MineMedia\MineImageViewer\Capabilities"
!macro MivSub KEY ID LABEL ARGS
  WriteRegStr HKLM "${KEY}\shell\${ID}" "MUIVerb" "${LABEL}"
  WriteRegStr HKLM "${KEY}\shell\${ID}\command" "" '"${MIV_EXE}" ${ARGS}'
!macroend
!macro MivExt EXT
  WriteRegStr HKLM "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineImageViewer" "MUIVerb" "MineImageViewer"
  WriteRegStr HKLM "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineImageViewer" "Icon" '"${MIV_EXE}",0'
  WriteRegStr HKLM "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineImageViewer" "SubCommands" ""
  !insertmacro MivSub "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineImageViewer" "01open" "열기" '"%1"'
  !insertmacro MivSub "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineImageViewer" "02slide" "고른 사진으로 슬라이드쇼" '--slideshow "%1"'
  !insertmacro MivSub "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineImageViewer" "03wall" "바탕 화면 배경으로 (여러 장이면 슬라이드쇼)" '--wallpaper "%1"'
  !insertmacro MivSub "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineImageViewer" "04jpg" "JPG로 저장" '--convert=jpg "%1"'
  !insertmacro MivSub "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineImageViewer" "05png" "PNG로 저장" '--convert=png "%1"'
  !insertmacro MivSub "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineImageViewer" "06shrink" "크기 줄이기 (긴 쪽 1920px)" '--shrink=1920 "%1"'
  WriteRegStr HKLM "Software\Classes\.${EXT}\OpenWithProgids" "MineImageViewer.Image" ""
  WriteRegStr HKLM "${MIV_CAP}\FileAssociations" ".${EXT}" "MineImageViewer.Image"
!macroend
!macro UnMivExt EXT
  DeleteRegKey HKLM "Software\Classes\SystemFileAssociations\.${EXT}\shell\MineImageViewer"
  DeleteRegValue HKLM "Software\Classes\.${EXT}\OpenWithProgids" "MineImageViewer.Image"
!macroend
!macro MivAll MAC
  !insertmacro ${MAC} jpg
  !insertmacro ${MAC} jpeg
  !insertmacro ${MAC} jpe
  !insertmacro ${MAC} jfif
  !insertmacro ${MAC} png
  !insertmacro ${MAC} gif
  !insertmacro ${MAC} webp
  !insertmacro ${MAC} avif
  !insertmacro ${MAC} bmp
  !insertmacro ${MAC} dib
  !insertmacro ${MAC} ico
  !insertmacro ${MAC} tif
  !insertmacro ${MAC} tiff
  !insertmacro ${MAC} heic
  !insertmacro ${MAC} heif
  !insertmacro ${MAC} hif
  !insertmacro ${MAC} svg
  !insertmacro ${MAC} psd
  !insertmacro ${MAC} tga
  !insertmacro ${MAC} jxl
  !insertmacro ${MAC} qoi
  !insertmacro ${MAC} dng
  !insertmacro ${MAC} cr2
  !insertmacro ${MAC} cr3
  !insertmacro ${MAC} nef
  !insertmacro ${MAC} nrw
  !insertmacro ${MAC} arw
  !insertmacro ${MAC} orf
  !insertmacro ${MAC} rw2
  !insertmacro ${MAC} raf
  !insertmacro ${MAC} pef
  !insertmacro ${MAC} srw
!macroend

Section "-공통" SecCommon
  SetOutPath "$INSTDIR"
  !insertmacro CloseApps
  ; 예전 설치판(사용자 폴더에 설치한 것)이 있으면 데이터는 남기고 조용히 제거
  ReadRegStr $1 HKCU "Software\MineMedia" "InstallDir"
  ${If} $1 != ""
  ${AndIf} $1 != $INSTDIR
  ${AndIf} ${FileExists} "$1\Uninstall.exe"
    DetailPrint "예전 설치를 정리하는 중: $1"
    ExecWait '"$1\Uninstall.exe" /S _?=$1'
    Delete "$1\Uninstall.exe"
    RMDir "$1"
  ${EndIf}
  DeleteRegKey HKCU "${UNINSTKEY}"
  DeleteRegKey HKCU "Software\MineMedia"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateDirectory "$SMPROGRAMS\MineMedia"
  CreateShortcut "$SMPROGRAMS\MineMedia\MineMedia 제거.lnk" "$INSTDIR\Uninstall.exe"
  WriteRegStr HKLM "Software\MineMedia" "InstallDir" "$INSTDIR"
  WriteRegStr HKLM "${UNINSTKEY}" "DisplayName" "${APPTITLE}"
  WriteRegStr HKLM "${UNINSTKEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKLM "${UNINSTKEY}" "Publisher" "octopusy"
  WriteRegStr HKLM "${UNINSTKEY}" "DisplayIcon" "$INSTDIR\Uninstall.exe"
  WriteRegStr HKLM "${UNINSTKEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKLM "${UNINSTKEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKLM "${UNINSTKEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKLM "${UNINSTKEY}" "NoModify" 1
  WriteRegDWORD HKLM "${UNINSTKEY}" "NoRepair" 1
  WriteRegDWORD HKLM "${UNINSTKEY}" "EstimatedSize" 30000
SectionEnd

; ---- MineMedia 트레이: 네 프로그램의 트레이 아이콘을 하나로 모음 (필수, 끌 수 없음) ----
Section "MineMedia 트레이 (아이콘 하나로 모으기 · 필수)" SecTray
  SectionIn RO
  SetOutPath "$INSTDIR"
  !insertmacro PrepExe "$INSTDIR\MineMediaTray.exe"
  File "files\MineMediaTray.exe"
  CreateShortcut "$SMPROGRAMS\MineMedia\MineMedia 트레이.lnk" "$INSTDIR\MineMediaTray.exe" "" "$INSTDIR\MineMediaTray.exe" 0
SectionEnd

Section "TubeDeck (유튜브 · 멀티뷰)" SecTube
  SetOutPath "$INSTDIR\TubeDeck"
  !insertmacro PrepExe "$INSTDIR\TubeDeck\MineTubeDeck.exe"
  File "files\MineTubeDeck.exe"
  File "files\TubeDeck 사용법.txt"
  CreateShortcut "$SMPROGRAMS\MineMedia\TubeDeck.lnk" "$INSTDIR\TubeDeck\MineTubeDeck.exe" "" "$INSTDIR\TubeDeck\MineTubeDeck.exe" 0
  CreateShortcut "$SMPROGRAMS\MineMedia\TubeDeck 사용법.lnk" "$INSTDIR\TubeDeck\TubeDeck 사용법.txt"
  ${If} ${RunningX64}
    SetRegView 64
  ${EndIf}
  !insertmacro CtxAll CtxExt
  !insertmacro SubMenu "Software\Classes\Directory\shell\TubeDeck" "TubeDeck" "${TD_EXE}"
  !insertmacro SubCmd "Software\Classes\Directory\shell\TubeDeck" "01play" "이 폴더 동영상 재생" "${TD_EXE}" '--play "%1"'
  !insertmacro SubCmd "Software\Classes\Directory\shell\TubeDeck" "02add" "내 동영상에 보관 폴더로 추가" "${TD_EXE}" '--add "%1"'
  SetRegView default
  ; 폰으로 조작: PC와 같은 네트워크(공유기·PC 핫스팟) 안의 기기에서 오는 접속만 허용 (프로그램 설정에서 켰을 때만 열림)
  !insertmacro FwAllow "MineMedia Remote - TubeDeck" "${TD_EXE}" 37862
  ; 이름 주소(mine-PC이름.local): 같은 네트워크의 폰이 PC를 이름으로 찾을 수 있게
  !insertmacro FwAllowMdns "MineMedia Remote mDNS - TubeDeck" "${TD_EXE}"
  Call TdWebView2
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
SectionEnd

; TubeDeck 창은 WebView2 로 띄움 (12-25). 윈도우 11·대부분의 10 에는 이미 있음 — 없으면 마이크로소프트 설치 도우미로 깔기
; (설치 도우미는 빌드할 때 마이크로소프트에서 받아 넣음. 인터넷이 없거나 실패해도 TubeDeck 은 Edge 창으로 열림)
!define WV2_KEY "Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"
Function TdWebView2
  ${If} ${RunningX64}
    SetRegView 64
    ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\${WV2_KEY}" "pv"
    SetRegView default
  ${Else}
    ReadRegStr $0 HKLM "SOFTWARE\${WV2_KEY}" "pv"
  ${EndIf}
  ${If} $0 == ""
  ${OrIf} $0 == "0.0.0.0"
    ReadRegStr $0 HKCU "Software\${WV2_KEY}" "pv"
  ${EndIf}
  ${If} $0 != ""
  ${AndIf} $0 != "0.0.0.0"
    DetailPrint "WebView2 $0 (이미 있음)"
    Return
  ${EndIf}
!if /FileExists "files\MicrosoftEdgeWebview2Setup.exe"
  DetailPrint "WebView2 설치 중 (TubeDeck 창에 필요, 인터넷으로 받음)…"
  InitPluginsDir
  File "/oname=$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe" "files\MicrosoftEdgeWebview2Setup.exe"
  ExecWait '"$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe" /silent /install' $1
  DetailPrint "WebView2 설치 끝 ($1)"
!else
  DetailPrint "WebView2 가 없음 — TubeDeck 은 Edge 창으로 열림"
!endif
FunctionEnd

Section "MineMusicPlayer (차트 음악)" SecMusic
  SetOutPath "$INSTDIR\MineMusicPlayer"
  !insertmacro PrepExe "$INSTDIR\MineMusicPlayer\MineMusicPlayer.exe"
  File "files\MineMusicPlayer.exe"
  File "files\MineMusicPlayer 사용법.txt"
  CreateShortcut "$SMPROGRAMS\MineMedia\MineMusicPlayer.lnk" "$INSTDIR\MineMusicPlayer\MineMusicPlayer.exe" "" "$INSTDIR\MineMusicPlayer\MineMusicPlayer.exe" 0
  CreateShortcut "$SMPROGRAMS\MineMedia\MineMusicPlayer 사용법.lnk" "$INSTDIR\MineMusicPlayer\MineMusicPlayer 사용법.txt"
  ${If} ${RunningX64}
    SetRegView 64
  ${EndIf}
  !insertmacro MpAll MpExt
  !insertmacro SubMenu "Software\Classes\Directory\shell\MineMusicPlayer" "MineMusicPlayer" "${MP_EXE}"
  !insertmacro SubCmd "Software\Classes\Directory\shell\MineMusicPlayer" "01play" "이 폴더 음악 재생" "${MP_EXE}" '--play "%1"'
  !insertmacro SubCmd "Software\Classes\Directory\shell\MineMusicPlayer" "02add" "내 음악에 폴더로 추가" "${MP_EXE}" '--add "%1"'
  ; '연결 프로그램'에 보이도록
  WriteRegStr HKLM "Software\Classes\MineMusicPlayer.Audio" "" "음악 파일 (MineMusicPlayer)"
  WriteRegStr HKLM "Software\Classes\MineMusicPlayer.Audio\DefaultIcon" "" '"${MP_EXE}",0'
  WriteRegStr HKLM "Software\Classes\MineMusicPlayer.Audio\shell\open\command" "" '"${MP_EXE}" --play "%1"'
  WriteRegStr HKLM "Software\Classes\Applications\MineMusicPlayer.exe" "FriendlyAppName" "MineMusicPlayer"
  WriteRegStr HKLM "Software\Classes\Applications\MineMusicPlayer.exe\shell\open\command" "" '"${MP_EXE}" --play "%1"'
  SetRegView default
  !insertmacro FwAllow "MineMedia Remote - MineMusicPlayer" "${MP_EXE}" 37852
  !insertmacro FwAllowMdns "MineMedia Remote mDNS - MineMusicPlayer" "${MP_EXE}"
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
SectionEnd

Section "MineImageViewer (사진 보기·편집)" SecImage
  SetOutPath "$INSTDIR\MineImageViewer"
  !insertmacro PrepExe "$INSTDIR\MineImageViewer\MineImageViewer.exe"
  File "files\MineImageViewer.exe"
  File "files\MineImageViewer 사용법.txt"
  CreateShortcut "$SMPROGRAMS\MineMedia\MineImageViewer.lnk" "${MIV_EXE}" "" "${MIV_EXE}" 0
  CreateShortcut "$SMPROGRAMS\MineMedia\MineImageViewer 사용법.lnk" "$INSTDIR\MineImageViewer\MineImageViewer 사용법.txt"
  ${If} ${RunningX64}
    SetRegView 64
  ${EndIf}
  ; 기본 앱으로 고를 수 있게 (Windows 설정 › 기본 앱)
  WriteRegStr HKLM "Software\Classes\MineImageViewer.Image" "" "사진 (MineImageViewer)"
  WriteRegStr HKLM "Software\Classes\MineImageViewer.Image" "FriendlyTypeName" "사진"
  WriteRegStr HKLM "Software\Classes\MineImageViewer.Image\DefaultIcon" "" '"${MIV_EXE}",0'
  WriteRegStr HKLM "Software\Classes\MineImageViewer.Image\shell\open\command" "" '"${MIV_EXE}" "%1"'
  WriteRegStr HKLM "Software\Classes\Applications\MineImageViewer.exe" "FriendlyAppName" "MineImageViewer"
  WriteRegStr HKLM "Software\Classes\Applications\MineImageViewer.exe\shell\open\command" "" '"${MIV_EXE}" "%1"'
  WriteRegStr HKLM "${MIV_CAP}" "ApplicationName" "MineImageViewer"
  WriteRegStr HKLM "${MIV_CAP}" "ApplicationDescription" "광고 없는 사진 뷰어 — 보기·자르기·크기 조정·형식 변환"
  WriteRegStr HKLM "${MIV_CAP}" "ApplicationIcon" '"${MIV_EXE}",0'
  WriteRegStr HKLM "Software\RegisteredApplications" "MineImageViewer" "${MIV_CAP}"
  !insertmacro MivAll MivExt
  ; 폴더 오른쪽 클릭
  WriteRegStr HKLM "Software\Classes\Directory\shell\MineImageViewer" "MUIVerb" "MineImageViewer"
  WriteRegStr HKLM "Software\Classes\Directory\shell\MineImageViewer" "Icon" '"${MIV_EXE}",0'
  WriteRegStr HKLM "Software\Classes\Directory\shell\MineImageViewer" "SubCommands" ""
  !insertmacro MivSub "Software\Classes\Directory\shell\MineImageViewer" "01open" "이 폴더 사진 보기" '"%1"'
  !insertmacro MivSub "Software\Classes\Directory\shell\MineImageViewer" "02slide" "이 폴더로 슬라이드쇼" '--slideshow "%1"'
  !insertmacro MivSub "Software\Classes\Directory\shell\MineImageViewer" "03wall" "이 폴더 사진으로 바탕 화면 슬라이드쇼" '--wallpaper "%1"'
  !insertmacro MivSub "Software\Classes\Directory\shell\MineImageViewer" "04shrink" "안의 사진 크기 줄이기 (긴 쪽 1920px)" '--shrink=1920 "%1"'
  ; 알림(캡처)에서 여는 주소
  WriteRegStr HKLM "Software\Classes\mineimageviewer" "" "URL:MineImageViewer"
  WriteRegStr HKLM "Software\Classes\mineimageviewer" "URL Protocol" ""
  WriteRegStr HKLM "Software\Classes\mineimageviewer\shell\open\command" "" '"${MIV_EXE}" "%1"'
  SetRegView default
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
SectionEnd


; ---- PC 리모컨: 폰으로 이 PC(마우스·키보드·미디어 키·전원) 조작 ----
!define PC_EXE "$INSTDIR\PCRemote\MinePCRemote.exe"
Section "PC 리모컨 (폰으로 PC 조작)" SecPC
  SetOutPath "$INSTDIR\PCRemote"
  !insertmacro PrepExe "$INSTDIR\PCRemote\MinePCRemote.exe"
  File "files\MinePCRemote.exe"
  File "files\PC 리모컨 사용법.txt"
  CreateShortcut "$SMPROGRAMS\MineMedia\PC 리모컨.lnk" "${PC_EXE}" "" "${PC_EXE}" 0
  CreateShortcut "$SMPROGRAMS\MineMedia\PC 리모컨 사용법.lnk" "$INSTDIR\PCRemote\PC 리모컨 사용법.txt"
  ; 같은 네트워크(공유기·PC 핫스팟) 안의 폰에서 오는 접속만 허용
  !insertmacro FwAllow "MineMedia Remote - PC" "${PC_EXE}" 37882
  !insertmacro FwAllowMdns "MineMedia Remote mDNS - PC" "${PC_EXE}"
SectionEnd


; ---- AI 앱 연결 (MineMedia MCP): Claude·ChatGPT·Gemini 가 TubeDeck·MineMusic·사진·AI 를 쓰게 하는 연결 프로그램 ----
; 고른 앱마다 시작 메뉴에 'OO에 연결' 바로 가기만 만듦 (AI 앱 설정은 사용자가 그 바로 가기를 눌러야 바뀜).
; 하나도 고르지 않으면 연결 프로그램을 설치하지 않고, 예전에 설치했던 것은 연결을 풀고 지움 (받아 둔 AI 모델은 물어보고 지움).
; 처음 설치하는 PC 에서는 기본으로 꺼져 있음. 다시 설치할 때는 지금 연결된 앱이 골라져 있음 (.onInit).
!define MCP_EXE "$INSTDIR\MineMediaMCP.exe"
SectionGroup "AI 앱 연결 (MineMedia MCP)" SecMCPG
  Section "Claude 데스크톱 앱" SecMCPClaude
    CreateDirectory "$SMPROGRAMS\MineMedia"
    CreateShortcut "$SMPROGRAMS\MineMedia\Claude에 연결 (MineMedia).lnk" "${MCP_EXE}" "--register claude" "${MCP_EXE}" 0 SW_SHOWMINIMIZED
  SectionEnd
  Section /o "ChatGPT 데스크톱 앱 (Codex)" SecMCPGpt
    CreateDirectory "$SMPROGRAMS\MineMedia"
    CreateShortcut "$SMPROGRAMS\MineMedia\ChatGPT에 연결 (MineMedia).lnk" "${MCP_EXE}" "--register chatgpt" "${MCP_EXE}" 0 SW_SHOWMINIMIZED
  SectionEnd
  Section /o "Gemini CLI" SecMCPGem
    CreateDirectory "$SMPROGRAMS\MineMedia"
    CreateShortcut "$SMPROGRAMS\MineMedia\Gemini에 연결 (MineMedia).lnk" "${MCP_EXE}" "--register gemini" "${MCP_EXE}" 0 SW_SHOWMINIMIZED
  SectionEnd
  ; 기본 꺼짐 — 사용자가 고름 (12-28 사용자)
  Section /o "로컬 AI (음성 명령·받아 적기·사진/영상 AI)" SecAI
    ; 실제 받기는 MineMediaMCP 가 처음 켜질 때 (아래 -mcp 에서 ai-off 표시를 지우거나 남김)
  SectionEnd
SectionGroupEnd

Section "-mcp" SecMCPCore
  ${If} ${SectionIsSelected} ${SecMCPClaude}
  ${OrIf} ${SectionIsSelected} ${SecMCPGpt}
  ${OrIf} ${SectionIsSelected} ${SecMCPGem}
    SetOutPath "$INSTDIR"
    !insertmacro PrepExe "${MCP_EXE}"
    File "files\MineMediaMCP.exe"
    File "files\Claude 연결 사용법.txt"
    ; 함께 쓰는 플러그인 (GitHub 저장소 plugins\): 설치 폴더 plugins 를 새로. 이 PC 에서 만든 것은 %LOCALAPPDATA%\MineMedia\plugins 에 따로 있어 그대로
    RMDir /r "$INSTDIR\plugins"
    SetOutPath "$INSTDIR\plugins"
    File /nonfatal /r "files\plugins\*.*"
    SetOutPath "$INSTDIR"
    Delete "$SMPROGRAMS\MineMedia\Claude 연결 끊기 (MineMedia).lnk"
    CreateShortcut "$SMPROGRAMS\MineMedia\AI 앱 연결 끊기 (MineMedia).lnk" "${MCP_EXE}" "--unregister" "${MCP_EXE}" 0 SW_SHOWMINIMIZED
    CreateShortcut "$SMPROGRAMS\MineMedia\AI 앱 연결 사용법.lnk" "$INSTDIR\Claude 연결 사용법.txt"
    Delete "$SMPROGRAMS\MineMedia\Claude 연결 사용법.lnk"
    ; 로컬 AI (12-24 사용자): 고르면 받게 두고, 끄면 받지 않음 (트레이에도 AI 칸이 안 보임)
    SetShellVarContext current
    ${If} ${SectionIsSelected} ${SecAI}
      Delete "$LOCALAPPDATA\MineMedia\ai-off.json"
    ${Else}
      CreateDirectory "$LOCALAPPDATA\MineMedia"
      FileOpen $0 "$LOCALAPPDATA\MineMedia\ai-off.json" w
      FileWrite $0 '{"by":"installer"}$\r$\n'
      FileClose $0
      ${If} ${FileExists} "$LOCALAPPDATA\MineMedia\ai\*.*"
      ${AndIfNot} ${Silent}
        MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "'로컬 AI' 를 고르지 않았습니다. 이 PC에 받아 둔 AI 실행 환경과 모델(수십 GB)도 지울까요?$\r$\n$\r$\n[아니요]를 누르면 파일은 남겨 두되 쓰지 않습니다." IDNO ai_keep
          DetailPrint "로컬 AI 를 지우는 중 (시간이 조금 걸릴 수 있음)"
          nsExec::Exec 'cmd /c rd /s /q "\\?\$LOCALAPPDATA\MineMedia\ai"'
          Pop $1
        ai_keep:
      ${EndIf}
    ${EndIf}
    SetShellVarContext all
    ; 고르지 않은 앱은 연결을 풀고 바로 가기를 지움
    ${IfNot} ${SectionIsSelected} ${SecMCPClaude}
      nsExec::Exec '"${MCP_EXE}" --unregister claude --quiet'
      Pop $0
      Delete "$SMPROGRAMS\MineMedia\Claude에 연결 (MineMedia).lnk"
    ${EndIf}
    ${IfNot} ${SectionIsSelected} ${SecMCPGpt}
      nsExec::Exec '"${MCP_EXE}" --unregister chatgpt --quiet'
      Pop $0
      Delete "$SMPROGRAMS\MineMedia\ChatGPT에 연결 (MineMedia).lnk"
    ${EndIf}
    ${IfNot} ${SectionIsSelected} ${SecMCPGem}
      nsExec::Exec '"${MCP_EXE}" --unregister gemini --quiet'
      Pop $0
      Delete "$SMPROGRAMS\MineMedia\Gemini에 연결 (MineMedia).lnk"
    ${EndIf}
  ${ElseIf} ${FileExists} "${MCP_EXE}"
    ; 이번에는 고르지 않음: 연결을 풀고 연결 프로그램을 지움
    DetailPrint "AI 앱 연결을 빼는 중"
    nsExec::Exec '"${MCP_EXE}" --unregister --quiet'
    Pop $0
    Delete /REBOOTOK "${MCP_EXE}"
    Delete /REBOOTOK "$INSTDIR\MineMediaMCP.exe.*.old"
    Delete "$INSTDIR\Claude 연결 사용법.txt"
    Delete "$SMPROGRAMS\MineMedia\Claude에 연결 (MineMedia).lnk"
    Delete "$SMPROGRAMS\MineMedia\ChatGPT에 연결 (MineMedia).lnk"
    Delete "$SMPROGRAMS\MineMedia\Gemini에 연결 (MineMedia).lnk"
    Delete "$SMPROGRAMS\MineMedia\Claude 연결 끊기 (MineMedia).lnk"
    Delete "$SMPROGRAMS\MineMedia\AI 앱 연결 끊기 (MineMedia).lnk"
    Delete "$SMPROGRAMS\MineMedia\Claude 연결 사용법.lnk"
    Delete "$SMPROGRAMS\MineMedia\AI 앱 연결 사용법.lnk"
    SetShellVarContext current
    ${If} ${FileExists} "$LOCALAPPDATA\MineMedia\ai\*.*"
    ${AndIfNot} ${Silent}
      MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "이 PC에 받아 둔 AI 실행 환경과 모델(수십 GB)도 지울까요?$\r$\n$\r$\n[아니요]를 누르면 남겨 두고, 나중에 'AI 앱 연결'을 다시 설치하면 받지 않고 바로 씁니다." IDNO mcp_keep
        DetailPrint "AI 모델을 지우는 중 (시간이 조금 걸릴 수 있음)"
        RMDir /r "$LOCALAPPDATA\MineMedia\ai"
      mcp_keep:
    ${EndIf}
    SetShellVarContext all
  ${EndIf}
SectionEnd


; Windows 11은 새 오른쪽 클릭 메뉴에 스토어 앱이 아닌 프로그램의 항목을 숨기고 [추가 옵션 표시] 안에만 보여 줌.
; 이 항목을 고르면 오른쪽 클릭하자마자 전체 메뉴(TubeDeck·MineMusicPlayer·MineImageViewer 포함)가 나오도록 바꿈 (이 사용자만, 제거하면 원래대로)
!define CLASSIC_KEY "Software\Classes\CLSID\{86ca1aa0-34aa-4e8b-a509-50c905bae2a2}"
Section "-classic"
  ; Windows 11(빌드 22000 이상)에서만. 앱 설정(TubeDeck·MineMusicPlayer)에서 켜고 끌 수 있고, 거기서 끈 적이 있으면 다시 설치해도 그대로 둠
  ReadRegStr $1 HKLM "SOFTWARE\Microsoft\Windows NT\CurrentVersion" "CurrentBuildNumber"
  ${If} $1 >= 22000
    SetRegView 64
    ClearErrors
    ReadRegDWORD $0 HKCU "Software\MineMedia" "ClassicMenu"
    ${If} ${Errors}
      WriteRegStr HKCU "${CLASSIC_KEY}\InprocServer32" "" ""
      WriteRegDWORD HKCU "Software\MineMedia" "ClassicMenu" 1
    ${EndIf}
    SetRegView default
  ${EndIf}
SectionEnd

Section "바탕 화면 바로 가기" SecDesk
  ${If} ${FileExists} "$INSTDIR\TubeDeck\MineTubeDeck.exe"
    CreateShortcut "$DESKTOP\TubeDeck.lnk" "$INSTDIR\TubeDeck\MineTubeDeck.exe" "" "$INSTDIR\TubeDeck\MineTubeDeck.exe" 0
  ${EndIf}
  ${If} ${FileExists} "$INSTDIR\MineImageViewer\MineImageViewer.exe"
    CreateShortcut "$DESKTOP\MineImageViewer.lnk" "$INSTDIR\MineImageViewer\MineImageViewer.exe" "" "$INSTDIR\MineImageViewer\MineImageViewer.exe" 0
  ${EndIf}
  ${If} ${FileExists} "$INSTDIR\MineMusicPlayer\MineMusicPlayer.exe"
    CreateShortcut "$DESKTOP\MineMusicPlayer.lnk" "$INSTDIR\MineMusicPlayer\MineMusicPlayer.exe" "" "$INSTDIR\MineMusicPlayer\MineMusicPlayer.exe" 0
  ${EndIf}
  ${If} ${FileExists} "${PC_EXE}"
    CreateShortcut "$DESKTOP\PC 리모컨.lnk" "${PC_EXE}" "" "${PC_EXE}" 0
  ${EndIf}
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${SecTube} "광고 없이 유튜브 보기, 멀티뷰, 실시간 TV, 내 동영상(PC 동영상 재생·탐색기 오른쪽 클릭 열기)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMusic} "멜론·지니·벅스 차트를 광고 없이 곡 전체 재생, 노래에 맞춰 흐르는 가사, 내 리스트·오프라인 재생"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecImage} "광고 없는 사진 뷰어: 보기·자르기·복사/붙여넣기·크기/해상도·형식 변환·보정·그리기, 슬라이드쇼·바탕 화면·화면 보호기, 탐색기 오른쪽 클릭 메뉴"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecPC} "폰을 터치패드·키보드로 써서 이 PC를 조작: 마우스·클릭·스크롤, 한글 입력, 단축키, 미디어 키·PC 볼륨, 잠금·절전·종료. 폰 카메라로 QR 코드만 찍으면 연결됩니다(앱 설치 필요 없음)."
  !insertmacro MUI_DESCRIPTION_TEXT ${SecTray} "작업 표시줄 오른쪽 알림 영역(트레이)에 프로그램마다 따로 뜨던 아이콘을 하나로 모읍니다. 아이콘을 누르면 설치된 프로그램 목록이 나오고, 켜진 프로그램의 메뉴를 쓰거나 꺼진 프로그램을 바로 실행할 수 있습니다. (꼭 필요해서 뺄 수 없습니다)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMCPG} "AI 앱(Claude·ChatGPT·Gemini)이 TubeDeck·MineMusic·사진 뷰어와 이 PC의 AI 기능(받아 적기·통역·지켜보기·강의노트·사진 복원 등)을 말로 쓰게 해 줍니다. 쓰지 않는 PC는 고르지 마세요: 아무것도 설치하지 않습니다. 고르면 설치 뒤 시작 메뉴의 'OO에 연결'을 눌러야 연결되고, AI 기능은 처음 쓸 때 실행 환경과 모델(약 65GB)을 받습니다."
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMCPClaude} "Claude 데스크톱 앱에 연결 (모든 기능)"
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMCPGpt} "ChatGPT 데스크톱 앱의 Codex(로컬) 대화에 연결. 웹·휴대폰 ChatGPT 에서는 쓸 수 없습니다."
  !insertmacro MUI_DESCRIPTION_TEXT ${SecAI} "이 PC 에서 돌리는 AI (음성 명령·이름 부르기, 받아 적기·통역, 사진 복원, 영상 분석, 8523 목소리). 기본으로 꺼져 있어요. 고르면 처음 쓸 때 실행 환경과 모델(약 70GB)을 받습니다. 끄면 받지 않고 트레이에도 보이지 않으며, Claude 연결과 다른 기능은 그대로 씁니다."
  !insertmacro MUI_DESCRIPTION_TEXT ${SecMCPGem} "Gemini CLI 에 연결. Gemini 웹·휴대폰 앱은 PC 안의 프로그램에 연결할 수 없습니다."
  !insertmacro MUI_DESCRIPTION_TEXT ${SecDesk} "바탕 화면에 실행 아이콘을 만듭니다"
!insertmacro MUI_FUNCTION_DESCRIPTION_END


; ---------------- 제거 ----------------
Section "Uninstall"
  !insertmacro CloseApps
  Delete /REBOOTOK "$INSTDIR\TubeDeck\MineTubeDeck.exe"
  Delete /REBOOTOK "$INSTDIR\TubeDeck\MineTubeDeck.exe.*.old"
  Delete "$INSTDIR\TubeDeck\TubeDeck 사용법.txt"
  RMDir "$INSTDIR\TubeDeck"
  Delete /REBOOTOK "$INSTDIR\MineImageViewer\MineImageViewer.exe"
  Delete /REBOOTOK "$INSTDIR\MineImageViewer\MineImageViewer.exe.*.old"
  Delete "$INSTDIR\MineImageViewer\MineImageViewer 사용법.txt"
  RMDir "$INSTDIR\MineImageViewer"
  Delete /REBOOTOK "$INSTDIR\MineMusicPlayer\MineMusicPlayer.exe"
  Delete /REBOOTOK "$INSTDIR\MineMusicPlayer\MineMusicPlayer.exe.*.old"
  Delete "$INSTDIR\MineMusicPlayer\MineMusicPlayer 사용법.txt"
  RMDir "$INSTDIR\MineMusicPlayer"
  Delete /REBOOTOK "$INSTDIR\PCRemote\MinePCRemote.exe"
  Delete /REBOOTOK "$INSTDIR\PCRemote\MinePCRemote.exe.*.old"
  Delete "$INSTDIR\PCRemote\PC 리모컨 사용법.txt"
  RMDir "$INSTDIR\PCRemote"
  ${If} ${FileExists} "$INSTDIR\MineMediaMCP.exe"
    nsExec::Exec '"$INSTDIR\MineMediaMCP.exe" --unregister --quiet'
    Pop $0
  ${EndIf}
  Delete /REBOOTOK "$INSTDIR\MineMediaMCP.exe"
  Delete /REBOOTOK "$INSTDIR\MineMediaMCP.exe.*.old"
  Delete "$INSTDIR\Claude 연결 사용법.txt"
  RMDir /r "$INSTDIR\plugins"
  Delete /REBOOTOK "$INSTDIR\MineMediaTray.exe"
  Delete /REBOOTOK "$INSTDIR\MineMediaTray.exe.*.old"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\MineMedia\*.lnk"
  RMDir "$SMPROGRAMS\MineMedia"
  Delete "$DESKTOP\TubeDeck.lnk"
  Delete "$DESKTOP\MineMusicPlayer.lnk"
  Delete "$DESKTOP\MineImageViewer.lnk"
  Delete "$DESKTOP\PC 리모컨.lnk"
  SetShellVarContext current
  Delete "$DESKTOP\MineImageViewer.lnk"
  Delete "$DESKTOP\TubeDeck.lnk"
  Delete "$DESKTOP\MineMusicPlayer.lnk"
  Delete "$DESKTOP\PC 리모컨.lnk"
  SetShellVarContext all
  ; Windows 11 전체 메뉴 설정을 이 설치 프로그램이 켰다면 되돌림
  SetRegView 64
  ReadRegDWORD $0 HKCU "Software\MineMedia" "ClassicMenu"
  ${If} $0 = 1
    DeleteRegKey HKCU "${CLASSIC_KEY}"
    DeleteRegKey HKCU "Software\MineMedia"
  ${EndIf}
  SetRegView default
  ; 리모컨 대기 자동 실행 지우기
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "TubeDeck Remote"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "MineMusicPlayer Remote"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "MinePCRemote Remote"
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "MineMediaTray"
  !insertmacro FwRemove "MineMedia Remote - PC"
  !insertmacro FwRemove "MineMedia Remote mDNS - PC"
  !insertmacro FwRemove "MineMedia Remote - TubeDeck"
  !insertmacro FwRemove "MineMedia Remote mDNS - TubeDeck"
  !insertmacro FwRemove "MineMedia Remote mDNS - MineMusicPlayer"
  !insertmacro FwRemove "MineMedia Remote - MineMusicPlayer"
  DeleteRegKey HKLM "${UNINSTKEY}"
  DeleteRegKey HKLM "Software\MineMedia"
  ${If} ${RunningX64}
    SetRegView 64
  ${EndIf}
  !insertmacro CtxAll UnCtxExt
  DeleteRegKey HKLM "Software\Classes\Directory\shell\TubeDeck"
  !insertmacro MpAll UnMpExt
  DeleteRegKey HKLM "Software\Classes\Directory\shell\MineMusicPlayer"
  DeleteRegKey HKLM "Software\Classes\MineMusicPlayer.Audio"
  DeleteRegKey HKLM "Software\Classes\Applications\MineMusicPlayer.exe"
  !insertmacro MivAll UnMivExt
  DeleteRegKey HKLM "Software\Classes\Directory\shell\MineImageViewer"
  DeleteRegKey HKLM "Software\Classes\MineImageViewer.Image"
  DeleteRegKey HKLM "Software\Classes\Applications\MineImageViewer.exe"
  DeleteRegKey HKLM "Software\Classes\mineimageviewer"
  DeleteRegKey HKLM "Software\MineMedia\MineImageViewer"
  DeleteRegValue HKLM "Software\RegisteredApplications" "MineImageViewer"
  SetRegView default
  ; 사용자 설정(시작 시 실행·화면 보호기)에서도 빼기
  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "MineImageViewer"
  nsExec::Exec `powershell -NoProfile -NonInteractive -WindowStyle Hidden -Command "$$k='HKCU:\Control Panel\Desktop'; if ((Get-ItemProperty $$k).'SCRNSAVE.EXE' -like '*MineImageViewer*') { Remove-ItemProperty $$k -Name 'SCRNSAVE.EXE'; Set-ItemProperty $$k -Name ScreenSaveActive -Value 0 }"`
  Pop $0
  ; 사용자 폴더의 것: 제거 화면에서 고른 대로 (12-24 사용자: 로컬 AI 포함 모두 지우기)
  ;  조용히(/S) 지울 때는 데이터를 남김 — 새 판 설치가 옛 설치를 /S 로 지우기 때문. 모두 지우려면 /S /ALL
  SetShellVarContext current
  ${If} ${Silent}
    ${GetParameters} $0
    ClearErrors
    ${GetOptions} $0 "/ALL" $1
    ${IfNot} ${Errors}
      StrCpy $UnAI 1
      StrCpy $UnData 1
      StrCpy $UnMine 1
    ${EndIf}
  ${EndIf}
  StrCpy $0 ""
  ${If} $UnAI == 1
    StrCpy $0 "$0 -AI"
  ${EndIf}
  ${If} $UnData == 1
    StrCpy $0 "$0 -Data"
  ${EndIf}
  ${If} $UnMine == 1
    StrCpy $0 "$0 -Mine"
  ${EndIf}
  ${If} $0 != ""
    DetailPrint "로컬 AI·데이터를 지우는 중… (크면 몇 분 걸릴 수 있어요)"
    InitPluginsDir
    SetOutPath "$PLUGINSDIR"
    File "uninstall-clean.ps1"
    nsExec::ExecToLog 'powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -WindowStyle Hidden -File "$PLUGINSDIR\uninstall-clean.ps1"$0 -Report "$PLUGINSDIR\clean-report.txt"'
    Pop $1
    SetOutPath "$TEMP"
    ; 남은 것·지우지 않은 폴더 알려 주기
    StrCpy $2 ""
    StrCpy $3 ""
    ClearErrors
    FileOpen $4 "$PLUGINSDIR\clean-report.txt" r
    ${IfNot} ${Errors}
      ${Do}
        ClearErrors
        FileReadUTF16LE $4 $5
        ${If} ${Errors}
          ${ExitDo}
        ${EndIf}
        ${TrimNewLines} $5 $5
        StrCpy $6 $5 5
        StrCpy $7 $5 "" 5
        ${If} $6 == "LEFT|"
          StrCpy $2 "$2$\r$\n  • $7"
        ${EndIf}
        StrCpy $6 $5 7
        StrCpy $7 $5 "" 7
        ${If} $6 == "CUSTOM|"
          StrCpy $3 "$3$\r$\n  • $7"
        ${EndIf}
      ${Loop}
      FileClose $4
    ${EndIf}
    ${IfNot} ${Silent}
      ${If} $2 != ""
        MessageBox MB_ICONEXCLAMATION "쓰는 중이라 다 지우지 못한 폴더가 있습니다. PC 를 다시 켠 뒤 직접 지워 주세요:$2"
      ${EndIf}
      ${If} $3 != ""
      ${AndIf} $UnData == 1
        MessageBox MB_ICONINFORMATION "설정에서 직접 고른 저장 폴더는 다른 파일이 함께 있을 수 있어 지우지 않았습니다. 필요 없으면 직접 지워 주세요:$3"
      ${EndIf}
    ${EndIf}
  ${EndIf}
SectionEnd

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "64비트 Windows에서만 설치할 수 있습니다."
    Abort
  ${EndIf}
  SetRegView 64
  SetShellVarContext all
  ; 예전에 고른 위치가 있으면 그대로, 없으면 Program Files
  ReadRegStr $0 HKLM "Software\MineMedia" "InstallDir"
  ${If} $0 != ""
    StrCpy $INSTDIR $0
  ${Else}
    StrCpy $INSTDIR "$PROGRAMFILES64\MineMedia"
  ${EndIf}
  ; 로컬 AI: 처음 설치는 꺼 둠(사용자가 고름, 12-28 사용자). 다시 설치·업데이트는 지금 상태 그대로 —
  ; 이미 받아 쓰고 있으면(ai 폴더가 있고 ai-off.json 이 없음) 골라 둠, 지워 둔 상태면 꺼 둠
  ; (12-28: 늘 끄는 것(2.1.188)도 해 봤으나 사용자가 이 방식을 고름 — AI 를 쓰던 PC 가 업데이트로 꺼지지 않게)
  SetShellVarContext current
  !insertmacro UnselectSection ${SecAI}
  ${If} ${FileExists} "$LOCALAPPDATA\MineMedia\ai\*.*"
  ${AndIfNot} ${FileExists} "$LOCALAPPDATA\MineMedia\ai-off.json"
    !insertmacro SelectSection ${SecAI}
  ${EndIf}
  SetShellVarContext all
  ; AI 앱 연결: 처음 설치면 모두 끔, 다시 설치면 지금 연결된 앱만 골라 둠
  !insertmacro UnselectSection ${SecMCPClaude}
  !insertmacro UnselectSection ${SecMCPGpt}
  !insertmacro UnselectSection ${SecMCPGem}
  ${If} ${FileExists} "$INSTDIR\MineMediaMCP.exe"
    nsExec::ExecToStack /TIMEOUT=8000 '"$INSTDIR\MineMediaMCP.exe" --registered'
    Pop $1
    Pop $2
    StrCpy $4 0
    ${StrStr} $3 $2 "claude"
    ${If} $3 != ""
      !insertmacro SelectSection ${SecMCPClaude}
      StrCpy $4 1
    ${EndIf}
    ${StrStr} $3 $2 "chatgpt"
    ${If} $3 != ""
      !insertmacro SelectSection ${SecMCPGpt}
      StrCpy $4 1
    ${EndIf}
    ${StrStr} $3 $2 "gemini"
    ${If} $3 != ""
      !insertmacro SelectSection ${SecMCPGem}
      StrCpy $4 1
    ${EndIf}
    ${If} $4 == 0 ; 예전 판(Claude 만 있던 때)이거나 연결을 모두 끊어 둔 경우: 설치돼 있었으니 Claude 를 골라 둠
      !insertmacro SelectSection ${SecMCPClaude}
    ${EndIf}
  ${EndIf}
FunctionEnd

Function un.onInit
  SetRegView 64
  SetShellVarContext all
  ; 기본: 모두 지움 (12-24 사용자). 내가 만든 녹화·장면 사진만 기본 남김
  StrCpy $UnAI 1
  StrCpy $UnData 1
  StrCpy $UnMine 0
  ${If} ${Silent}
    StrCpy $UnAI 0
    StrCpy $UnData 0
  ${EndIf}
FunctionEnd


; 제거 화면: 무엇을 함께 지울지
Function un.OptsShow
  !insertmacro MUI_HEADER_TEXT "함께 지울 것 고르기" "프로그램·바로 가기·파일 연결·시작 프로그램·방화벽 규칙·AI 앱(Claude 등) 연결은 늘 지웁니다."
  nsDialogs::Create 1018
  Pop $0
  ${If} $0 == error
    Abort
  ${EndIf}
  ${NSD_CreateCheckbox} 0 0 100% 24u "로컬 AI 전부 — 파이썬 환경, Whisper·XTTS 등 모델, 8523 목소리 (수 GB)"
  Pop $UnCbAI
  ${If} $UnAI == 1
    ${NSD_Check} $UnCbAI
  ${EndIf}
  ${NSD_CreateCheckbox} 0 30u 100% 34u "설정·기록·로그인 정보와 받아 둔 것 — 시청 기록, 내 리스트, TubeDeck 보관 영상, MineMusic 저장 곡, 내 명령, 플러그인, Claude 연결 토큰"
  Pop $UnCbData
  ${If} $UnData == 1
    ${NSD_Check} $UnCbData
  ${EndIf}
  ${NSD_CreateCheckbox} 0 70u 100% 24u "내가 만든 것 — 녹화(동영상\MineMedia 녹화), 장면 사진(사진\TubeDeck)"
  Pop $UnCbMine
  ${If} $UnMine == 1
    ${NSD_Check} $UnCbMine
  ${EndIf}
  ${NSD_CreateLabel} 0 102u 100% 36u "지운 것은 되살릴 수 없습니다. 고르지 않은 것은 남겨 두고, 다시 설치하면 그대로 이어서 쓸 수 있습니다.$\r$\n설정에서 직접 고른 저장 폴더(다른 드라이브 등)는 지우지 않고 끝에 알려 드립니다."
  Pop $0
  nsDialogs::Show
FunctionEnd

Function un.OptsLeave
  ${NSD_GetState} $UnCbAI $UnAI
  ${NSD_GetState} $UnCbData $UnData
  ${NSD_GetState} $UnCbMine $UnMine
  ${If} $UnAI == ${BST_CHECKED}
    StrCpy $UnAI 1
  ${Else}
    StrCpy $UnAI 0
  ${EndIf}
  ${If} $UnData == ${BST_CHECKED}
    StrCpy $UnData 1
  ${Else}
    StrCpy $UnData 0
  ${EndIf}
  ${If} $UnMine == ${BST_CHECKED}
    StrCpy $UnMine 1
  ${Else}
    StrCpy $UnMine 0
  ${EndIf}
FunctionEnd
