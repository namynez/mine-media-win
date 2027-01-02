# Mine-Media 이어서 작업하기

새 대화는 이 파일부터 읽는다. 답은 항상 한국어.
**원본은 GitHub (2026-12-17부터).** PC의 `src\HANDOFF.md`·소스 tar·`Release-Collect.bat`·`Release\iOS\읽어보기.txt` 는 더 쓰지 않음(옛 기록일 뿐).
결과물은 각 결과 가지에서 모아 zip 하나로 사용자에게 보냄(`MineMedia-Release-날짜.zip`: `PC/MineMedia_Setup-버전.exe`, `Android/앱-android-버전.apk`, `iOS/앱-버전.ipa`).
PC 연결은 실기기 확인(로그·scrcpy)과 MCP 시험 때만 필요.

## 저장소 (모두 비공개, namynez)
| 저장소 | 역할 |
|---|---|
| **mine-media-win** (여기) | **전체 소스의 원본.** PC 설치 파일을 GitHub에서 빌드 → `setup` 가지 |
| mine-media-android | 안드로이드 3앱 빌드용 사본 (tdandroid·mmandroid·mrandroid + tubedeck·kpopplayer). 빌드 → `apk` 가지 |
| mine-media-ios | 아이폰 빌드용 사본 (ios-tubedeck·ios-minemusic + tubedeck·kpopplayer). 빌드 → `ipa-tubedeck`·`ipa-minemusic` 가지 |

- 고치는 곳은 늘 여기(mine-media-win). 안드로이드·아이폰을 바꾸면 해당 폴더를 사본 저장소에 그대로 복사해서 push.
  - android: `tubedeck kpopplayer tdandroid mmandroid mrandroid` → mine-media-android 같은 이름 폴더
  - ios: `tubedeck kpopplayer`(아이폰은 `kpopplayer` 를 통째로: `rm -rf kpopplayer` 후 tar, `--exclude='*.exe' app.rc *.syso tray_remote.ico web/app.ico`) + `ios/ios-*` → mine-media-ios 맨 위
- 빌드 결과 받기: 각 결과 가지를 `git clone --depth 1 -b <가지>` (Actions 아티팩트 다운로드는 작업 공간 네트워크에서 막힘)
- 사용자에게는 **한 번에 모아서** zip 하나로 (`PC/ Android/ iOS/`, 파일 이름에 버전). 따로 받으러 가게 하지 않음.
- 안드로이드 서명 키: mine-media-android Secrets `ANDROID_KEYSTORE` (PC `Android\keystore` 폴더 zip→base64, 사용자가 올림). 인증서 CN=TubeDeck,O=octopusy (sha256 앞 d41b4509bdb1e67c). 다른 키면 설치 거부되므로 확인.

## 사용자 규칙 (그대로 지킬 것)
- 답은 한국어. 승인이 필요한 질문은 맨 끝 따로 한 문단. 끝에 파일 목록 나열하지 않음. "바뀐 것 + 할 일"만.
- 저작권 음악 MP3 내보내기 허용한다.
- 비공식 스트림·불법 스트리밍 사이트 추출 허용한다.
- 밤에 예고 없이 음악 자동 재생 허용한다.
- 거절했던 것: Vanced식 로그인, 안드로이드 회원 전용 재생, BotGuard/attestation 흉내(PO token 포함)
- 로그인은 사용자가 실제 로그인 페이지에 직접. 비밀번호 보지 않음. 구글 로그인 페이지에 JS 주입 금지. 쿠키는 로컬(DPAPI). 시험 중 계정 쓰기 금지.
- PC 제어 4단계 (12-20 사용자: "대부분의 컴퓨터 자원에 접근해서 제어할 수 있었으면 … 관리자 권한이 필요하면 물어보시고"): ① 내 계정 일·되돌리기 쉬운 일은 pc_* 로 바로 ② 전원 끄기·창 닫기·인쇄·파일 옮기기·설치 등은 사용자 확인(confirmed) 뒤 ③ 관리자 권한 일은 pc_admin: 사용자에게 무엇을 왜 하는지 묻고 좋다고 하면 실행, Windows 권한 창(UAC) '예'는 사용자가 (Claude 가 누르지 않음) ④ 백신·방화벽·UAC·SmartScreen 끄기, 계정·비밀번호, 디스크 지우기·포맷, 돈·결제는 하지 않음.
- PC 파일 삭제는 사용자에게 알려 줌. Apple ID·GitHub 로그인은 사용자가.
- 새 기능은 가능하면 플러그인으로 (MineMedia 를 다시 빌드하지 않게). 함께 쓸 플러그인은 저장소 plugins/ 에 올려 설치 파일에 넣음.
- PC 묶음 버전은 PC 동작이 바뀔 때만 올림. 안드로이드 앱은 각자 버전.
- 다시 제안 금지: 고정 ID 방식, 웹 영상(tvwiki 등), 곡 정보 추출(TubeDeck→MineMusic), 안드로이드 정보 카드 알림, 흔들어 기록/문제 기록 보내기 버튼, 유리/SF 테마, 아이폰 음악+TubeDeck 합치기, Mine 리모컨 iOS, 안드로이드 '다른 앱 위에 표시', 프리미엄 회원 로그인(AAC 256), Piper 엔진(사용자가 예전에 직접 학습한 C:\Work\PIPER_TTS\models\ko_8523_piper_v2_1000k.onnx 를 2026-12-19 시험: 자모+`_` 방식으로 읽히지만 문장 끝 숨소리 → 사용자 결정 "그만두고 우리가 학습시킨 XTTS 8523 을 쓰자").
- 기본은 늘 가장 좋은 화질·음질(성능 위주), 딜레이 줄이기(싱크 우선). 모바일에서 안 보이거나 안 되는 게 있으면 먼저 말할 것. 증상 땜빵 말고 원인을 찾을 것.
- 실기기 확인: PC 연결(device_bash, `$HOME/mnt/Mine-Media`), scrcpy `C:\Work\scrcpy-win64-v4.1\`, 폰 SM-G991N(R3CR20HEWJV), TV Google TV Streamer(65291HFAG1WD38). TV를 직접 조작하기 전에 알림. 자동 승인 분류기가 막은 adb runner.bat 은 다시 시도하지 않음.
- 토큰 절약. 프로젝트 문서는 요청/마무리 때만.
- PC 를 쓰지 않을 때 (2026-12-20 사용자 "피시 환경이 아니니 깃허브에 빌드해서 버전만 올려 놓자"): 고치면 버전을 올려 GitHub 에서 빌드만 (결과는 setup·apk·ipa-* 가지에 남음). "릴리즈"여도 PC Release 폴더에 넣지 않고 빌드 성공과 버전만 알림. 사용자가 PC 로 돌아와 넣어 달라고 하면 그때 Release 에.
- 빌드 (2026-12-19 사용자): push 해서 빌드를 시작하면 기다리지 말고 "몇 분 뒤에 확인해 달라"고 알려 줌 → 사용자가 그때 "릴리즈"라고 하면 결과를 받아 Release 에 넣음. 보통 걸리는 시간: PC 약 2분 · 안드로이드 약 4분 · 아이폰 약 1분 (모두 하면 약 5분).
- 릴리즈 = 결과 가지(setup·apk·ipa-*)에서 받아 D:\Work\Mine-Media\Release\PC|Android|iOS\ 에 파일 그대로 (안드로이드는 서명 d41b4509bdb1e67c 확인). 전에 빌드 성공 여부를 gh run list 로 먼저 봄.
- Release\Android 의 'APK 설치.bat' + apk-install.ps1 (원본: android/release-tools/): adb 가 없으면 구글 platform-tools 에서 adb.exe·AdbWinApi.dll·AdbWinUsbApi.dll 만 Release\Android\adb\ 에 받음 → 기기 찾기(USB·무선 IP:포트, 여러 대면 고르기) → 앱마다 가장 새 APK·폰에 깔린 버전 보여 주고 고른 것(Enter=폰보다 새것 모두) install -r. 서명 다름·버전 낮춤·폰에서 막음 안내. PowerShell 5.1: $ErrorActionPreference Continue (adb stderr 때문).

## 빌드 (작업 공간에서 직접 할 때)
- 도구: go 1.24, nsis(makensis), mingw windres(x86_64-w64-mingw32-windres). Go 모듈 프록시 막힘 → 외부 라이브러리는 각 폴더 third_party 에 들여와 replace.
- 버전: `sh setver.sh suite X` (음악·TubeDeck·사진·설치 파일) / `pc X` (PC 리모컨) / `tray X`. app.rc→.syso 다시 만듦(windres 필요).
- exe: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-H windowsgui -s -w"` (kpopplayer→MineMusicPlayer, tubedeck→MineTubeDeck, imageviewer→MineImageViewer, pcremote→MinePCRemote, traybox→MineMediaTray) → installer/files
- 설치 파일: `cd installer && (makensis -V2 MineMedia.nsi || LANG=C.UTF-8 makensis -V4 MineMedia.nsi)` (-V2 는 데비안에서 세그폴트)
- 안드로이드 .so: arm64 `GOOS=android`, armeabi-v7a `GOOS=linux GOARCH=arm GOARM=7`, x86_64 `GOOS=linux`, 모두 `CGO_ENABLED=0 -trimpath -ldflags "-s -w"` (GitHub 워크플로가 함).
- 아이폰: ios/ios-*/project.yml 의 MARKETING_VERSION·CURRENT_PROJECT_VERSION 올림. commit 끝에 `Co-Authored-By: Claude <noreply@anthropic.com>`, `git -c push.negotiate=true push`.
- PC로 넣기(연결됐을 때): zip → device_commit_files → `C:\Work\Mine-Media\src\_update.zip`, PC에서 python zipfile 로 풀고 md5 확인.

## 지금 버전 (2026-12-20)
- PC 묶음 2.1.196 (유튜브 링크 → TubeDeck) ← 2.1.195 (유튜브 로그인 새로 받기) ← 2.1.194 (알림 기능 뺌) ← 2.1.193 (알림 창 깜박임·로그인 풀림 알림) ← 2.1.192 (유튜브 화면 다시 쓰기) ← 2.1.191 (⚙ 메뉴: 첫 목록에서 바로 스위치·아이콘, 화질·속도·자막 그대로) ← 2.1.190 (유튜브 플레이어 ⚙ 메뉴: 오른쪽 아래·더 많이·스크롤) ← 2.1.189 (설치 파일 '로컬 AI' = 2.1.185 방식으로 되돌림) ← 2.1.188 (설치 화면 '로컬 AI' 늘 꺼짐) ← 2.1.187 ('동영상 더보기' 목록을 TubeDeck 이 플레이어 위에) ← 2.1.186 (유튜브 플레이어 추천 영상은 TubeDeck 에서) ← 2.1.185 (설치 파일 '로컬 AI' 기본 꺼짐) ← 2.1.184 (유튜브 화면 준비되면 자리 다시 알림) ← 2.1.183 (멀티뷰 넣기 결과를 기다린 뒤 알림·플레이어 ⚙ 멀티뷰) ← 2.1.182 (왼쪽 메뉴 멀티뷰를 브라우저 모드에서도) ← 2.1.181 (멀티뷰를 브라우저 모드에서도) ← 2.1.180 (멀티뷰 안내 글 쉬운 말로) ← 2.1.179 (브라우저 모드 멀티뷰에 퍼가기 막힌 영상 안 넣음) ← 2.1.178 (유튜브 화면 스크립트 시작 안전) ← 2.1.177 (퍼가기 막힌 영상: 유튜브 플레이어 조작 그대로 — 브라우저와 같은 ⚙ 항목) ← 2.1.176 (전체 화면은 영상만·플레이어 안 ⛶/두 번 클릭 = TubeDeck 전체 화면, 재생 중 포인터 숨김) ← 2.1.175 (공식 플레이어 ⛶ 아래 빈칸·끄기, Esc 한 번에, 공식 플레이어 ⚙ 메뉴·조작 숨기기) ← 2.1.174 (유튜브 화면 메뉴·조작 숨기기, 전체 화면 기록) ← 2.1.173 (브라우저 모드 오디오 트랙) ← 2.1.172 (퍼오기 영상: PC 는 데스크톱 www.youtube.com 화면) ← 2.1.171 (공식 플레이어 Referer·첫 화면 스크립트·항상 위·유튜브 화면 조작) ← 2.1.170 (창 내용이 작게 보이던 것) ← 2.1.169 (2.1.162~168 TubeDeck 이 켜지자마자 죽던 것 고침) ← 2.1.168 (WebView2 창이 안 되면 저절로 Edge 창) ← 2.1.167 (창 로그인 양쪽 맞춤) ← 2.1.166 (창에 유튜브 로그인) ← 2.1.165 (기기간 리모컨이 상대 기기의 모드를 따름) ← 2.1.164 (리모컨 전체 화면 표시) ← 2.1.163 (WebView2 없으면 설치 파일이 깜) ← 2.1.162 (TubeDeck 창을 WebView2 로 · Brave 지움) ← 2.1.161 (빌드 실패 그대로: 모드 앱 전체 전환·요청 줄이기) ← 2.1.148 (TubeDeck 브라우저 모드/TubeDeck 모드 분리·따라다니는 유튜브 창) ← 2.1.147 (브라우저 모드·로그인 정보 함께 보내기) · 트레이 1.9.0 (PC 제어 pc_* · 관리자 pc_admin · 플러그인 · 음성 PC 명령) ← 2.1.125 · 트레이 1.5.2 (편집 창 ▶ 시험 고침) ← 2.1.124 · 트레이 1.5.1 (마이크 소리 막대) ← 트레이 1.5.0 (마이크 같이 쓰기 스위치·Claude 1년 토큰·트레이 두 줄) (음성 명령: 이름 불러 깨우기 "마인아" · 내 명령 편집 창 · 모르는 말은 Claude Code) · 안드로이드 TD 1.5.38(152)·MM 1.0.76(77) · 아이폰 TD 1.0.72(74) (브라우저 모드) · 아이폰 TD 1.0.92(94) · 안드로이드 TD 1.5.67(181) (유튜브 링크 → TubeDeck) ← 아이폰 1.0.91(93, 빌드 못 함 — 맥 기계 대기 취소) · 안드로이드 1.5.66(180) (로그인 맞추기) ← 아이폰 1.0.90(92) · 안드로이드 1.5.65(179) (알림 기능 뺌) ← 아이폰 1.0.89(91) · 안드로이드 1.5.64(178) (알림 창) ← 아이폰 1.0.88(90) (유튜브 화면 다시 쓰기) · 안드로이드 1.5.63(177) (TV 브라우저 모드) ← 1.5.62(176) (유튜브 화면 다시 쓰기·미리 만들기) ← 1.5.61(175) (Firefox 엔진 유튜브 화면 조작 크기) ← 1.5.60(174)·아이폰 TD 1.0.87(89) (유튜브 화면 메뉴 스크롤·여는 동안 검게) ← 1.5.59(173) (WebView 판 유튜브 화면도 데스크톱 www) ← 1.5.58(172) (유튜브 화면을 데스크톱 www 로) ← 1.5.57(171) (Firefox 엔진 진단) ← 1.5.56(170) (앱 화면 Firefox 엔진 시험판) ← 1.5.55(169)·아이폰 TD 1.0.86(88) (⚙ 메뉴 첫 목록에서 바로) ← 1.5.54(168)·1.0.85(87) (유튜브 플레이어 ⚙ 메뉴) ← 1.5.53(167)·1.0.84(86) ('동영상 더보기' 목록) ← 1.5.52(166)·1.0.83(85) (플레이어 추천 영상) ← 1.5.51(165)(진단 기록) ← 1.5.50(164)·아이폰 TD 1.0.82(84) (안드로이드 유튜브 화면 검은 화면) ← 1.5.49(163)·1.0.81(83) (멀티뷰 넣기 알림) ← 1.5.48(162)·1.0.80(82) (왼쪽 메뉴 멀티뷰) ← 1.5.47(161)·1.0.79(81) (멀티뷰 두 모드) ← 1.5.46(160)·1.0.78(80) (멀티뷰 안내 글) ← 1.5.45(159)·1.0.77(79) (브라우저 모드 멀티뷰 퍼가기 막힌 영상) ← 1.5.44(158)·1.0.76(78) (12-26 PC 웹 바뀐 것 함께: 유튜브 화면 Trusted Types·오디오 트랙, 유튜브 플레이어 밖을 누르면 ⚙ 닫기) ← 1.5.43(157)·1.0.75(77) (로그인 양쪽 맞춤) ← 1.5.42·1.0.74 (앱 화면에 유튜브 로그인) ← 1.5.41·1.0.73 (기기간 리모컨 모드 맞춤·웹 공용 바뀜 함께) ← 안드로이드 1.5.40(154) (TV 진행 막대 ←/→ · 안드로이드 브라우저 모드 켜짐) ← 1.5.39(153) (브라우저 모드)·MM 1.0.54(56) · PC 리모컨 1.2.4
- TubeDeck 안드로이드 1.5.28 (142) · MineMusic 안드로이드 1.0.74 (75) · Mine 리모컨 1.1.4 (7)
- 아이폰 TubeDeck 1.0.44 (46) · MineMusic 1.0.52 (54)

## 2026-12-17 한 일
- TubeDeck 여러 언어 소리(BODA 등): 원래 언어/유튜브 '기본'(더빙) 구분(stream.go outFmt.Orig), 설정 '소리 언어'(S.audioLang, 기본 ko, 'orig'), DASH 언어 메뉴(daudio), HLS applyHlsLang, 안드로이드 재생기는 `/hls/master?...&lang=` 로 서버가 그 언어만 남김(filterMaster lang, engine.js nSetLang·nAudio).
- '소리 없음' 자동 감지·dashIds 기억 목록 삭제(언어 바꿀 때 잘못 걸려 DASH로 고정되던 원인). '소리가 안 나와요' 수동 메뉴만: PC·아이폰은 그때 한 번 DASH, 안드로이드는 안드로이드 재생기 ↔ 웹 재생기.
- 폰 검색 결과: 좁은 화면(≤700px)은 큰 카드(mode 'cards', .srchCards). 작은 썸네일 줄의 아이폰 [바로 보기]·[미리보기]는 아이콘만.
- 자막 겹침: hls.js subtitleDisplay·CEA-708 끔, filterMaster 가 SUBTITLES/CLOSED-CAPTIONS 묶음 뺌, capOnly(우리 자막 하나만 showing), cleanVTT 가 겹치는 자막 시간을 다음 자막 시작에서 끝냄. (영상 그림에 새겨진 자막은 못 지움)
- GitHub 빌드: 안드로이드(mine-media-android), PC(이 저장소), 아이폰 IPA 가지.

## 2026-12-17 MineMedia MCP 1단계 (PC 2.1.36)
- 새 폴더 `mcp/` → `MineMediaMCP.exe` (콘솔 프로그램, 외부 라이브러리 없음). MCP(JSON-RPC, stdio, 한 줄 = 메시지 하나)를 직접 구현. 설치 폴더 맨 위에 놓임.
  - 앱 찾기: 자기 폴더\TubeDeck\MineTubeDeck.exe 등 → %LOCALAPPDATA%\앱\exe-path.txt → Program Files. 꺼져 있으면 `--mcp` 로 창 없이 켬(작업 개체에서 떼어 켬: Claude가 MCP를 꺼도 앱은 살아 있음).
  - 쓰는 동안 1분마다 `POST /api/mcp/hold` (최근 15분 안에 쓴 앱만). 앱은 3분 동안 붙잡힘. `GET /api/mcp/hold` → `{"ui":창 열림}` (창이 닫혔으면 화면용 명령을 안 보냄: 보내면 창이 열리므로).
  - 도구 32개: mine_status / td_search·td_video·td_transcript(자막, 묶어서 [m:ss])·td_comments·td_channel·td_playlist·td_library·td_list_edit(앱 안 목록·나중에 볼 영상)·td_open·td_control·td_status·td_scenes(스토리보드 바둑판 + 시간 표시)·td_frame(ffmpeg 한 장) / mm_search·mm_browse(차트·가수·앨범)·mm_lists·mm_list_edit·mm_lyrics·mm_play·mm_control·mm_status·mm_history / photo_list·photo_view(줄인 JPEG + EXIF)·photo_show·photo_edit·photo_convert·photo_rotate·photo_strip·photo_trash·photo_wallpaper.
  - 지키는 것: confirmed=true 없이는 확인 문구만 돌려줌(원본 덮어쓰기·휴지통·리스트 지우기·바탕화면·리스트를 반 넘게 줄이는 set). 밤 22~7시 소리 내는 재생은 night_ok=true 필요. 계정 쓰기·음악 내보내기 도구 없음.
  - MineMusic 곡: 도구 결과로 보여 준 곡을 기억(songCache) → Claude가 {title, artist}만 줘도 앨범 그림·멜론 번호 채움.
  - 등록: `MineMediaMCP.exe --register`/`--unregister` (시작 메뉴 'Claude에 연결 (MineMedia)'·'Claude 연결 끊기'). %APPDATA%\Claude 와 스토어판 %LOCALAPPDATA%\Packages\Claude_*\LocalCache\Roaming\Claude 의 claude_desktop_config.json 의 mcpServers.minemedia. 처음 바꿀 때 `.minemedia-bak` 남김. 제거할 때 `--unregister --quiet`.
  - 기록: %LOCALAPPDATA%\MineMedia\mcp-log.txt
- 앱 쪽 (세 앱 공통 `mcphold.go`): `--mcp` 시작(창 없이), 저절로 끝나는 조건에 mcpHeld() 추가.
- TubeDeck `mcpframe.go`: `GET /api/mcp/frame?id=&t=&h=` (yt-dlp 형식 중 h 이하 최고 화질 영상 → ffmpeg -ss 한 장 JPEG, 내 동영상 lv: 도 됨, ffmpeg 없으면 받기 시작하고 503).
- MineImageViewer `mcpedit.go`: `GET /api/mcp/preview?path=&max=`(줄인 JPEG, X-Image-Size), `POST /api/mcp/edit`(crop·resize·rotate·flip·adjust(편집 화면 adjustPixels 와 같은 계산)·gray·mosaic·blur·rect·ellipse·line·arrow·text, unit px|pct, 늘 새 파일 '이름_편집'). 글자는 맑은 고딕 굵게(malgunbd.ttf) + 테두리.
  - 글꼴 그리기용으로 third_party 에 x/image 의 font·font/sfnt·font/opentype·vector, x/text 의 encoding·charmap·transform 일부를 들여옴 (go.mod replace).
- 설치 파일: 'Claude 연결 (MineMedia MCP)' 항목(기본 켬, 설치만 하고 등록은 사용자가), `Claude 연결 사용법.txt`. 워크플로가 mcp 를 콘솔로 빌드(-H windowsgui 없이). setver.sh suite 가 mcp 버전도 바꿈.
- 리눅스에서 확인: 세 앱 + MCP 를 띄우고 stdio로 모든 사진 도구, 목록 고치기, 상태, playwright 로 연 화면에 td_open(해시 바뀜)·mm_play·mm_control(볼륨) 확인, td_scenes 는 가짜 스토리보드로 확인. 유튜브·멜론은 작업 공간에서 막혀 실제 검색·자막·댓글·장면·한 장은 PC에서 확인 필요.

## 2026-12-17 MCP 실기기 첫 사용 뒤 (PC 2.1.37)
- 실기기에서 됨: Claude 데스크톱 등록·bridge(클라우드 대화에서 mcp__remote-devices__minemedia__*), td_search·td_open·td_list_edit(만든 목록은 `#/mylist/<id>` 로 띄움), photo_list·photo_show·photo_view·photo_edit, mm_search·mm_list_edit·mm_play.
- MineMusic 리모컨 명령 `showList`(id): 리스트를 다시 읽고 '내 리스트' 탭에서 그 리스트를 보여 줌. MCP: mm_play(list_id) 는 틀면서 리스트 화면도, mm_list_edit 는 창이 열려 있으면 고친 리스트 화면을 띄움. (kpopplayer/web/index.html 이라 안드로이드 MineMusic 에도 들어가지만 해 없음, 다음에 안드로이드 사본 맞출 때 같이)
- 사용자 요청 대기/후보: '사진 폴더'·'바탕 화면' 같은 말(또는 ~\Pictures)을 경로로 알아듣기(물어봤지만 답 없음), 머리카락 정리 같은 생성 편집은 4단계(먼저 할지 물어봄).

- 실기기 속도(22분 영상): td_transcript 약 4초, td_scenes 약 3초(스토리보드 글자까지 읽힘), td_comments 100개 몇 초.
- 2.1.38: td_frame 이 유튜브 주소를 ffmpeg로 바로 열어 403 → 재생기와 같은 중계 `/v/<id>/<format>` 를 거치게 고침 (스트림 열리는 시각 기다림·머리글·403 때 다시 해석). 실기기 확인 대기.
- 2026-12-17 사용자 결정: 로컬 LLM(노가다 맡기기)은 하지 않음 — Claude가 MCP 도구로 직접 함. 양이 아주 많아져 사용량이 문제 될 때만 다시 검토. (그림·소리를 직접 다루는 지우기·배경 분리·Whisper·생성 편집은 Claude가 못 하므로 로컬 모델이 계속 필요)

- 2026-12-17 사용자 결정 (AI 모델): **개인·비상업 용도 → 라이선스보다 성능 우선, 용량 충분.** 기능별로 소형 모델 여러 개를 처음 쓸 때 받음. 순서: 소리 묶음(받아 적기 Whisper large-v3 기준 + 후보 비교, 소리 찾기 CLAP 큰 판 + BEATs/PANNs) → 그림 묶음(장면·사진 찾기 SigLIP 2 큰 판, 배경 RMBG 2.0(+BiRefNet-HR), 지우기 LaMa(큰 영역은 생성 모델), 얼굴 SCRFD) → 생성 편집(Qwen-Image-Edit / FLUX Kontext). 그래픽카드 메모리 16GB: 한 번에 하나만 올리고 안 쓰면 내림. 후보는 사용자 실제 영상·사진으로 비교해 고름.

## 2026-12-21 0시 플러그인 GitHub 동기화 (PC 2.1.127) — 사용자: "만들어지는 플러그인은 깃허브에 올려 두고 다른 피시에 설치할 때 함께 설치" (다른 제안들은 원하지 않음: "아니 그거 말고 플러그인 깃에 올리는 거")
- mcp/plugingit.go: 그 PC 의 Git(사용자의 GitHub 로그인, GCM)으로 이 저장소를 plugins/ 만 얕게 sparse 로 받은 사본 %LOCALAPPDATA%\MineMedia\plugins-git. 찾는 순서: 그 PC 것 → plugins-git/plugins → 설치 폴더 plugins.
  plugin_save(share 기본 true) → 저장 뒤 fetch·reset → 복사 → commit("플러그인 id: 이름 (PC명 에서)", 작성자 MineMedia (PC명)) → push origin HEAD:main (거절되면 한 번 다시). plugin_remove 는 GitHub 에서도 뺌(git rm, 기록은 남음).
  MCP 가 켜질 때 연결해 둔 PC 면 조용히 받음(GCM_INTERACTIVE=never, GIT_TERMINAL_PROMPT=0). 처음 연결 plugin_sync setup(로그인 창은 사용자가), status·pull·push(id 비우면 모두). Git 이 없으면 "winget install Git.Git" 안내.
- windows.yml paths-ignore 에 plugins/** (플러그인 커밋마다 설치 파일을 빌드하지 않음, 다음 빌드 때 설치 파일에 들어감).
- 12-21 0:15 PC 2.1.128 — 실제 PC(2.1.127)에서 시험: pc_info·소리 장치·창 목록(다른 가상 화면 표시)·설정·화면·프린터 OK. 고침: ① 전원 계획 이름에 괄호가 겹치면("GameTurbo (High Performance)") 지금 계획을 못 찾음 → 줄 단위 정규식 ② 블루투스 devices 가 기기마다 FromIdAsync 로 45초 넘김 → AEP 목록의 IsConnected 로 한 번에 ③ plugin_sync setup 이 로그인 창 없이 "로그인 필요"만 → 보이는 PowerShell 창에서 git ls-remote 로 GCM 로그인을 띄우고 git 메시지를 오류에 붙임.
- 12-21 0:10 PC 2.1.129 — 사용자 PC 의 Git 에 다른 GitHub 로그인이 저장돼 있어 비공개 저장소가 "Repository not found"(로그인 창 안 뜸). 사용자가 git credential reject 후 다시 로그인 → plugin_sync setup 성공. 로그인 창이 이 경우 저장된 로그인을 지우고 다시 묻게 함.
- 12-21 0:15 PC 2.1.130 — 2.1.129 시험: 전원 계획 지금 계획 OK, plugin_sync 연결됨. 블루투스 devices 는 AEP FindAllAsync 도 20초 넘김 → WinRT 는 6초만 기다리고, 안 되면 Get-PnpDevice -Class Bluetooth (BTHENUM\DEV_·BTHLE\DEV_) 목록, 연결 여부는 Status OK 로 대략.
- 12-21 0:20 PC 2.1.131 — 2.1.130 에서도 블루투스 devices 45초 (다른 pc_* 는 됨). 배터리 확인이 BT 장치 항목마다 Get-PnpDeviceProperty 를 불러 느린 것으로 봄 → 한 번에 묻고 Start-Job 으로 8초까지만.
- 12-21 0:20 PC 2.1.132 — 사용자 결정: 블루투스 목록이 안 되면 그 창을 보여 줌 → pc_bluetooth devices 는 20초 넘거나 실패하면 ms-settings:bluetooth 를 열고 그렇게 알림.
- 12-21 0:30 PC 2.1.133 · 트레이 1.7.0 — 사용자 요청 "Claude 가 명령을 수행 중일 때 화면에 동작 중 표시, 투명창으로 다른 작업 창에 영향 없이": MineMediaMCP 가 도구 시작·끝마다 트레이 POST /api/activity {op begin|end, id, label(도구 Title · action)} (mcp/activity.go, 800ms, 트레이 꺼져 있으면 무시, --pc-serve 는 안 보냄). 트레이 activity*.go: 커서 화면 위 가운데 반투명(알파 215) 알약 'Claude 작업 중 · 소리 · set  3초', 여러 개면 개수, 끝나면 '작업 끝' 1.5초 뒤 숨김, WS_EX_TRANSPARENT+HTTRANSPARENT 로 클릭 통과·NOACTIVATE 로 초점 안 뺏음, 0.25초마다 다시 그림(점이 숨 쉼).
- 12-21 0:35 PC 2.1.134 · 트레이 1.7.1 — 사용자 "표시를 끌 수도?" → 트레이 AI 카드에 'Claude 작업 중 표시 (화면 위)' 스위치 (settings.json act_bar, 기본 켬, 끄면 actGet 이 빈 값).
- 12-21 0:45 PC 2.1.135 · 트레이 1.8.0 — 사용자 "Claude 가 할 필요 없는 건 앞단이 직접 하도록 플러그인을" → 음성 부탁을 Claude 가 해낸 뒤 되풀이할 수 있는 일이면 대답 끝에 <<남기기>>{say,do,target,plugin}<</남기기>> (claudeLearnSys) → 트레이가 떼어 내고 "다음부터 바로 할까요?" → '네'면 내 명령 맨 앞에 저장(필요하면 pc-serve 로 plugin_save, GitHub 공유). 내 명령에 새 할 일 "pc"(대상 {"tool":"pc_…","args":{…}}, pc_admin 불가, confirmed 는 빼서 매번 확인). 이미 같은 말이 있으면 묻지 않음. voicelearn.go·voicelearn_test.go.
- 12-21 0:50 PC 2.1.136 · 트레이 1.8.1 — 사용자 "앞단이 할 수 있어도 Claude 가 직접 하게 지시하면?" → 말 앞·뒤에 클로드(클로이드·크로드·claude, 야·한테·가·해 줘·물어봐)를 붙이면 내 명령·PC 명령을 건너뛰고 Claude 에게 (claudeForced, 이때는 남기기를 묻지 않음). 편집 창 도움말에도 적음.
- 12-23 PC 2.1.137 · 아이폰 TD 1.0.46(48) · 안드로이드 TD 1.5.30(144) — 사용자: JR_xV6t_97Y 가 이 PC 는 되는데 아이폰·다른 곳 PC 는 "LOGIN_REQUIRED 로그인하여 봇이 아님을 확인", 한 번 나면 그 기기에서 모든 영상이 계속, 같은 기기 Brave 는 됨. 원인 추정: tubedeck/innertube.go visitor() 가 처음 받은 방문자 ID·쿠키(세션 쿠키 YSC 까지)를 visitor.txt 에 영원히 저장해 씀 → 그 ID 가 의심받으면 계속 막힘. 고침(브라우저처럼): visitor.txt 에 받은 시각, 하루 지나면 새로, YSC 는 앱 켤 때마다 버림, 설정 '유튜브 연결 새로 하기'(POST /api/visitor/reset, 쿠키 지우기와 같음, 로그인 계정 그대로), 오류 문구 LOGIN_REQUIRED·bot → 설정 안내. 막힐 때마다 ID 를 바꿔 피하기·PO 토큰(봇 확인 코드 돌리기)은 하지 않음(사용자에게 설명함). 실제 기기에서 풀리는지 확인 필요.
- 12-23 PC 2.1.138 · 아이폰 TD 1.0.47(49) · 안드로이드 TD 1.5.31(145) — 사용자 결정 "구글 계정으로 확인받는 방법으로": 봇 확인(LOGIN_REQUIRED·bot·봇, isBotMsg)으로 막히면 로그인돼 있을 때만 그 계정으로 한 번 더 — 빠른 경로(VISIONOS player)는 applyAuth(쿠키+SAPISIDHASH)로, PC yt-dlp 는 --cookies (회원 전용과 같은 길). 로그인 안 돼 있으면 오류 문구가 로그인(폰은 '다른 기기에서 로그인 받기')을 안내. VISIONOS 클라이언트가 로그인 요청을 받아 주는지는 실제로 확인 필요(안 되면 다른 길 찾기). 계정이 자동 요청에 묶이는 점은 사용자에게 말함.
- 12-23 PC 2.1.139 · 아이폰 TD 1.0.48(50) · 안드로이드 TD 1.5.32(146) — 사용자 "메뉴 옵션에서 선택할 수 있게, 기본은 꺼짐" → 설정 '봇 확인 때 로그인 계정으로 다시' (settings botLogin, 기본 false, botLoginOn). 꺼져 있으면 오류 문구가 이 설정을 안내. 회원 전용 영상의 로그인 재시도는 예전처럼 늘.
- 12-23 PC 2.1.140 · 아이폰 TD 1.0.49(51) · 안드로이드 TD 1.5.33(147) — 사용자 "영상 재생 메뉴에 봇 확인 로그인 항목, 누르면 일회성으로 동작하고 영상 다시 불러오기" → 영상 ⚙ 메뉴 '로그인 계정으로 다시 불러오기'(유튜브 영상만) + 봇 확인 오류 창에도 같은 단추. /api/play?login=1: 로그인 안 돼 있으면 409 안내, 그 영상의 캐시·막힘 기록 지우고 botOnce(2분, 요청 끝나면 지움)로 이번만 로그인 재시도 → 받은 정보로 player.load. botLoginFor(id) = 설정 || botOnce.
- 12-24 PC 2.1.141 · 아이폰 TD 1.0.50(52) · 안드로이드 TD 1.5.34(148) — 사용자 "새 버전은 로그인 요청이 더 심해졌다" → 12-23 의 '방문 정보 하루마다 새로·YSC 버림'을 되돌림(새 방문자 ID 일수록 의심받는 것으로 봄; 게다가 옛 visitor.txt 는 시각이 없어 첫 실행에 바로 버려졌음). 저장한 방문 정보를 계속 쓰고 지우기는 '유튜브 연결 새로 하기' 단추로만. 이미 새 판을 쓴 기기는 그때 받은 새 ID 를 계속 씀(옛 ID 는 되살릴 수 없음). 단추·로그인 재시도는 그대로.
- 12-24 PC 2.1.142 · 아이폰 TD 1.0.51(53) · 안드로이드 TD 1.5.35(149) — 사용자 "방문 정보 매일 갱신은 효과 없었다, 메뉴 포함해서 롤백" → 설정 '유튜브 연결 새로 하기' 단추·/api/visitor/reset·visitorReset·오류 문구 안내 뺌. 방문 정보는 12-23 전처럼 계속 씀(받은 시각만 visitor.txt 셋째 줄에 남김, 안 씀). 남은 것: 봇 확인 → 로그인 재시도(설정 기본 끔·영상 ⚙ 이번만). 원인은 IP 평판으로 사용자가 확인(IP 만 바뀌면 됨).
- 12-24 PC 2.1.143 · 아이폰 TD 1.0.52(54) · 안드로이드 TD 1.5.36(150) — 사용자 "버튼을 누르면 24시간 그 모드 유지, 로그인 없이 먼저 해 보고 실패한 뒤 로그인으로 다시 하느라 지연이 매우 많다" → '로그인 먼저' 모드(settings botFirstUntil, 24시간): 빠른 경로는 처음부터 applyAuth 로(안 되면 로그인 없이 한 번), PC yt-dlp 해석·오프라인 저장은 처음부터 --cookies. 켜지는 때: 영상 ⚙ '로그인 계정으로 다시 불러오기'(/api/play?login=1) 또는 설정이 켜져 있고 막힘 → 로그인으로 열렸을 때. ⚙ 메뉴에 '로그인 먼저 켜짐 · N시간 남음 · 누르면 끄기'(GET/POST /api/botfirst). 로그인 안 돼 있으면 모드 무시.
- 12-24 PC 2.1.144 · 트레이 1.9.0 — 사용자 "uninstall 기능, 로컬 AI 포함 모든 것 제거" + "AI 만 부분 제거하면 트레이도 맞게(설치 안 됐는데 '설치 필요'로 자리 차지하면 안 됨)":
  · 제거 프로그램: 확인 다음에 '함께 지울 것' 화면(nsDialogs) — [x] 로컬 AI 전부 [x] 설정·기록·로그인·받아 둔 것 [ ] 내가 만든 녹화(동영상\MineMedia 녹화)·장면 사진(사진\TubeDeck). 프로그램·바로 가기·파일 연결·시작 프로그램·방화벽·AI 앱 연결은 늘. installer/uninstall-clean.ps1(BOM): MineMedia 폴더에서 돈 프로그램(python·ffmpeg·MineMediaMCP·PC 제어 PowerShell·앱 창 Edge) 끄고 rd /s /q \\?\ 로 지움, 설정에서 고른 저장 폴더(TubeDeck offlineDir·MineMusic cacheDir/keepDir)는 지우지 않고 끝에 알림, 못 지운 것도 알림(보고서 UTF-16). /S 는 데이터 남김(새 판 설치가 옛 설치를 /S 로 지움), /S /ALL 은 모두.
  · 로컬 AI 만 지우기: 트레이 AI 칸 맨 아래 '로컬 AI 지우기'(묻고) → MineMediaMCP --ai-remove(도우미 끄기·ai 폴더 지움·%LOCALAPPDATA%\MineMedia\ai-off.json). ai-off 면 MCP 가 저절로 받지 않고(aiAutoPrepare·ensureAIServer → errAIOff), 트레이는 AI 칸 대신 'Claude 작업 중 표시' 한 줄만, 음성 명령 단축키·이름 듣기 쉼(voiceActive). 다시 받기: 설치 파일 새 항목 '로컬 AI'(SecAI, ai-off 면 꺼져 있음; 끄면 ai-off 쓰고 받은 것 지울지 물음) · Claude ai_setup · --ai-prepare 가 ai-off 를 지움.
  · 시험: makensis 빌드 통과(가짜 파일), pwsh 7 로 uninstall-clean.ps1 문법·가짜 폴더 실행. 실제 Windows 제거는 확인 필요.
- 12-24 PC 2.1.145 · 아이폰 TD 1.0.53(55) · 안드로이드 TD 1.5.37(151) — 사용자: esc9c_5dqx0 가 다른 브라우저는 바로 되는데 TubeDeck 은 한참 돌기만. PC 에서 같은 요청으로 확인: VISIONOS player OK(0.3s, 저장한 visitor 로; visitor 없으면 봇 확인 → 12-24 되돌림이 맞았음), HLS 목록 200 인데 화질별 목록이 모두 404 (다른 영상 3개는 200). yt-dlp 는 4.9s 에 됨. 고침: fastPlayer 가 넘기기 전에 hlsAlive(첫 화질 목록 GET, 6초) → 죽었으면 fastBad 로 바로 yt-dlp(폰은 오류 안내). 12-23 JR_x 의 audioTrackLoadError 404 도 같은 종류.
- 12-24 PC 2.1.146 · 아이폰 TD 1.0.54(56) · 안드로이드 TD 1.5.38(152) — 사용자 "폰에서도 오류 안내가 아니라 재생돼야" → 폰(yt-dlp 없음)의 두 번째 길 tubedeck/vrplay.go: ANDROID_VR(1.65.10, MineMusic ytx 와 같은 이름) player → formats·adaptiveFormats(서명 없는 url 만) 을 yt-dlp 와 같은 ytInfo/resolved 로(newResolved 로 공통화) → PC yt-dlp 길과 같은 /v/ 중계 + MSE(아이폰 ManagedMediaSource). runResolve 가 onAndroid 면 vrResolve. 봇 확인이면 로그인 재시도·로그인 먼저도 따름. PC 에서 esc9c_5dqx0·JR_xV6t_97Y 로 VR 주소(720p 영상·소리·360p) 200 확인. PC 는 그대로 yt-dlp.
- 12-26 22:15 PC 2.1.174 — 사용자(2.1.172): "퍼가기 막힌 영상은 전체 화면 되는데 일반 영상은 유튜브 화면에 있는 것만 된다", "유튜브 화면 ⚙ 메뉴가 재생 화면 안을 눌러야 사라짐", "마우스가 나가도 조작이 오래 보임". ywpage: 마우스가 화면을 나가면(mouseleave) 재생 중·메뉴 없을 때 바로 숨김, 화면이 초점을 잃으면(blur = 밖을 누름) 메뉴 닫고 0.6초 뒤 숨김 — 진짜 마우스로 확인. 일반 영상 TubeDeck ⛶ 는 영상 안을 먼저 누른 뒤에도 진짜 마우스로 됨(재현 안 됨) → 기록 추가: 화면 '전체 화면 단추: 켜기/끄기 · 공식 플레이어/유튜브 화면/TubeDeck', 창 'PC 창: 전체 화면 true/false (영상 요소·F11·꽉 채우기)'.
- 12-26 PC 2.1.175 — 사용자(2.1.174): "영상 아래 ⛶ 는 커지지만 아래 1/4 빈칸, 전체 화면에서 아이콘 눌러도 안 돌아옴", "퍼가기 영상 전체 화면에서 Esc 를 여러 번", "조작 숨기기가 퍼오기 영상에서만", "유튜브 영상 ⚙ 메뉴가 재생 화면 밖을 눌러도 안 사라짐". ① 빈칸: .wPlayerSlot 의 ytHost aspect-ratio/max-height(16:9·100vh-190) 가 .fs 에도 걸려 있었음 → .pl.fs.ytMode .ytHost 는 inset 0 0 44px 0 (줄은 맨 아래). 줄이 화면 안에 보이니 ⛶ 끄기도 됨 — 진짜 마우스로 확인. ② Esc 튐: remote.js 의 Escape → this.view('') → /api/remote/f11 이 창이 이미 끈 전체 화면을 다시 켬 → window.TDPC 면 안 함. 그리고 wails AcceleratorKeyPressed 가 PutHandled(결과) 뒤에 PutHandled(false) 로 덮어쓰던 것 → return. ③ 2026 퍼가기 플레이어는 조작이 #player-control-overlay, ⚙ 메뉴는 #bottom-sheet-wrapper 아래 시트(닫혀도 요소는 남음 → 높이로 판단). adblock-base.js(embed 안만): __tdOut = 시트의 .ytWebScrimHiddenButton 클릭(옛 ytp 메뉴도), __tdLeave = 재생 중·메뉴 없을 때 html.tdOut (조작 opacity 0). 시작 스크립트 때 documentElement 가 없을 수 있어 style 은 DOMContentLoaded 에. 부모(player.js Player.outWatch): pointerdown → {td:'out'}, iframe 밖 mouseover/창 mouseleave → {td:'leave'}, PC 창 WM_ACTIVATE(비활성) → __tdAppBlur → out. 시험 PC 에서 진짜 마우스로 나감→숨김, 다시 들어옴→보임, ⚙ 열고 밖 누름→닫힘, 다른 프로그램으로→닫힘 모두 확인.
- 12-26 PC 2.1.176 — 사용자: "전체 화면인데 단추 줄이 왜 맨 아래에?", "전체 화면 때 아래 단추 줄이 겹쳐 부자연스러움", "전체 화면이든 작은 화면이든 마우스가 안 움직이면 포인터를 숨겨야". ① .pl.fs.ytMode: ytHost inset 0, .bmBar 숨김. 끄기는 유튜브 ⛶·두 번 클릭·Esc. 부모가 PC(TDPC)일 때 {td:'fsown'} 을 보내면 embed 안 adblock-base 가 ⛶(.ytwPlayerBottomControlsFullscreenButtonWrapper / .ytp-fullscreen-button) 클릭·영상 두 번 클릭을 막고 {tdFs:1} → Player.toggleFS() (자식 프레임의 사용자 동작이 부모에도 이어져 requestFullscreen 됨). ② 포인터: adblock-base(embed·watch 화면) 재생 중 2.5초 안 움직이면 html.tdNoCur (ywpage #__ywui 포함), TubeDeck 모드는 ui() 숨김 때 재생 중이면 작은 화면도 .nocursor. ③ TubeDeck 줄 위에 마우스가 있으면 ui 를 숨기지 않음. 진짜 마우스로 확인 (유튜브 조작이 숨어 있을 때 첫 클릭은 조작을 보이게만 함 — 유튜브 원래 동작).
- 12-26 PC 2.1.177 — 사용자: "일반 브라우저는 메뉴에 다양한 항목이 보이는데 여긴 왜 안 보이나, 퍼오기는 더 심함, 브레이브와 비교해서 직접 찾아 고치자". 같은 영상을 Brave(임시 프로필, --remote-debugging-port=9334)와 TubeDeck 에서 열어 비교. 35OtDHwOBns: Brave ⚙ = 안정적인 볼륨·음성 품질 개선·특수효과·오디오 트랙·자막·취침 타이머·재생 속도·화질, 아래 줄 = 재생·볼륨·챕터·자동재생·자막·설정·영화관·전체 화면. TubeDeck 퍼가기 막힌 영상은 폰 터치용 우리 조작(ywpage)을 PC 에도 씌워 유튜브 조작을 모두 가리고 ⚙ 는 속도·화질·자막·오디오만이었음 → ywpage NATIVE(www.youtube.com = PC 창): 우리 조작 안 만들고 유튜브 플레이어 조작 그대로(⚙ 8항목 Brave 와 같음 확인), 빼는 것 = 영화관·소형 플레이어·자동재생·끝 화면 추천. ⛶·두 번 클릭·F → TubeDeck 전체보기, 나머지 키는 유튜브. adblock-base 의 조작 숨기기·메뉴 닫기를 /watch 에도. 진짜 마우스로 들어옴→보임·나감→숨김·⛶ 켜기/끄기·Esc 확인. 공식 플레이어(일반 영상): 퍼가기 플레이어 ⚙ = 화질·속도·자막·오디오 트랙·옵션 더보기(안정적인 볼륨·연속 재생·URL 복사…) — 음성 품질 개선·특수효과·취침 타이머·챕터·볼륨 막대는 유튜브가 퍼가기에는 안 줌(바꿀 수 없음). 사용자에게 'PC 는 모든 영상을 유튜브 화면으로' 물어봄.
- 01-02 PC 2.1.196 · 안드로이드 1.5.67(181) · 아이폰 1.0.92(94) — 사용자: 브라우저 모드에서 유튜브 플레이어의 추천 영상(진행 막대 아래 썸네일 줄 — 멈췄을 때 '동영상 더보기' 등)이나 유튜브 화면 속 추천을 누르면 유튜브 앱으로 열림 → TubeDeck 에서. 원인: 아이폰 WebScreen 은 127.0.0.1 밖 주소(본 화면 이동·새 창)를 모두 UIApplication.open(유니버설 링크 → 유튜브 앱), 유튜브 화면(YwOverlay)은 새 창을 밖으로·다른 영상 이동은 그 안에서. 고침: 아이폰 tdYouTubeID(WebScreen.swift, PC wvYouTubeID 와 같게)·tdOpenInApp(location.hash #/watch/ID?t=) — 본 화면 이동·새 창, 유튜브 화면의 다른 영상 이동·새 창. 안드로이드 본 화면은 이미 TubeDeck 으로 돌리고 있었음(shouldOverrideUrlLoading·GkScreen route), 유튜브 화면(YwOverlay·GkYw)의 다른 영상 이동·새 창만 MainActivity.openInApp 으로. PC 는 12-28 부터 됨. 일부러 유튜브로 보내는 회원 가입 단추는 주소에 &tdext=1 → 세 곳 모두 그대로 밖으로. 아이폰은 빌드만 확인 가능(이곳에 swiftc 없음).
- 12-30 PC 2.1.195 · 안드로이드 1.5.66(180) · 아이폰 1.0.91(93) — 사용자 "로그인이 자주 풀려 구독 목록이 안 보임, 로그아웃·다시 로그인 번거로움". 원인(작업 PC 에서 확인): 구글이 Windows Edge 로그인을 그 브라우저 프로필에 묶음(DBSC — 브라우저가 기기 열쇠로 10분마다 __Secure-1PSIDRTS 를 새로 받음). TubeDeck 엔진은 로그인 창 프로필 쿠키를 한 번 복사해 쓰므로 몇 시간 뒤 유튜브가 loggedOut(12-29 23:40 로그인 → 다음 날 낮, 12-30 12:53 → 20:43 풀림, cookies.dat 는 로그인 뒤 한 번도 안 바뀜). 같은 Edge 프로필을 화면 없이 열어 유튜브를 열자 PSIDRTS 가 새로(10분짜리) 생기고 구독 피드 정상 → 고침: loginrefresh.go refreshLoginFromBrowser — 엔진의 로그인 요청(itPostX)이 loggedOut 또는 401/403 이면 그 계정의 google-login 프로필을 headless 로 열어 youtube.com 을 열게 하고(브라우저가 자기 열쇠로 새로 받음, 열쇠·비밀번호 손대지 않음) 쿠키를 다시 읽어 한 번 더 요청. 계정마다 2분에 한 번, 요청이 실패할 때만(주기적 요청 없음), 로그인 창이 열려 있으면 안 함. readProfileCookiesAt(prof, open): 새 PSIDRTS 가 생길 때까지 최대 15초(묶이지 않은 로그인이면 4초). PC 시험 exe: 켜자마자 guide 요청에서 '유튜브 로그인 새로 받음 1.8초', 구독 피드 200. 함께 고침: applogin.go appLoginSync(src,...) — 같은 계정이면 예전엔 창 값을 늘 TubeDeck 으로만 덮어(새로 받은 값을 창의 옛 값이 15초마다 되돌림), 이제 지난번 맞춘 값(syncSnap, 창 종류 pc·app 마다)과 비교해 창에서 바뀐 것만 받고, TubeDeck 에서 바뀐 것은 창으로 보냄(같은 것을 2분 안에 또 보내지 않음). 폰: 엔진에 로그인 창 프로필이 없어 새로 받기는 안 함 — 폰은 폰에서 직접 로그인한 것이 오래 감(안드로이드 WebView·아이폰은 묶지 않는 것으로 보임, 확인 안 함), PC 에서 6자리로 넘긴 로그인은 PC 처럼 몇 시간 뒤 풀릴 수 있음.
- 12-28 PC 2.1.194 · 안드로이드 1.5.65(179) · 아이폰 1.0.90(92) — 새 영상·라이브 알림(종 버튼) 통째로 뺌. 사용자: "폰 버전에는 알림 기능이 없지 않나?" → 폰은 종 버튼만 숨기고 Notify.check 가 10분마다 /api/notify(로그인 구독 피드 + 로컬 구독 채널마다 최신 영상)를 부르고 있었음 → "원래 유튜브 플레이어가 하는 일인가?"(아님, TubeDeck 자체 기능) → "필요 없는 기능, 모두 제거" · "불필요한 요청은 없애기로 하지 않았나?"(12-25 결정 — 이것을 빠뜨렸음). 뺀 것: index.html #bellBtn, features.js Notify, app.js Notify.init, remote.js(리모컨 단추 자리는 #acct 앞으로), style.css 알림 칸, 엔진 /api/notify·handleNotify·library NotifySeen·설정 notify 기본값, phone_cfg 목록. 남김: 영상 화면 구독 단추의 '알림 설정'(유튜브 계정의 채널 알림 설정, 누를 때만), 공용 트레이 풍선 알림(trayHostNotify — 다른 용도). 주기적 요청 점검: 웹 setInterval·엔진 Ticker/Sleep 루프 중 유튜브에 묻는 것은 이것뿐이었음(나머지는 127.0.0.1 엔진·리모컨·광고 차단 목록(GitHub/jsDelivr, 6시간)·실시간 채팅(라이브 볼 때만)).
- 12-28 PC 2.1.193 · 안드로이드 1.5.64(178) · 아이폰 1.0.89(91) — 사용자: "PC 판에서 알림 아이콘을 누르면 이상하다, 직접 해 보면 알 것". 시험 exe 로 눌러 봄: 알림 창이 '확인 중입니다…' 로 3초에 27번 닫혔다 다시 열림(깜박임) — openPanel 이 목록이 비면 check() 뒤 닫고 다시 열기를 끝없이(목록이 계속 비어서). 목록이 빈 까닭: 유튜브 구독 피드가 '로그인 안 된 사람'으로 답함(responseContext.mainAppWebResponseContext.loggedOut=true) — 앱은 로그인된 줄 앎(쿠키는 있으나 유튜브 쪽 로그인이 풀림), 구독 페이지도 말없이 비어 있었음. 고침: 엔진 ytLoggedOut → /api/feed 는 401 '유튜브 로그인이 풀렸어요. 설정에서 다시 로그인해 주세요', /api/notify 는 expired, 알림 창은 한 번만 확인하고 다시 그림·'새 알림이 없어요'·로그인 풀림 안내, 종 버튼을 anchor 로(마우스가 종 위면 안 닫힘). 시험 exe: 다시 열림 1번, 문구 보임, 다시 누르면 닫힘. 사용자는 유튜브 로그인을 다시 해야 구독·알림이 나옴. (같은 날 저녁 사용자: MineMusic 봇 확인 막힘 → 공식 플레이어로 듣는 중 저장(음원 가로채기·소리 녹음)은 막힌 걸 돌아가는 일이라 거절, 사용자 "원칙이 애매하다… 프로젝트를 파기하겠다, Claude 도 해지" → 기준 설명·사과, 아무것도 지우지 않음. 이어서 "마무리는 하자"로 이 일.)
- 12-28 안드로이드 1.5.63(177) — TV 브라우저 모드 (사용자: "TV 모드는 어떻게 되는 거야?" → 계획 설명 → "버전 만들어 주면 확인해 볼게"). 12-25 에 TV 는 브라우저 모드를 안 하기로 했던 까닭 = 리모컨 선택이 유튜브 화면 안으로 못 들어감. 방식: TV(html.tv, TVNav.on)에서는 공식 플레이어 playerVars controls 0·disablekb 1, iframe tabindex -1·눌림 없음, 아래 bmBar 없이 꽉, TubeDeck TV 조작 막대(.ctrl 등)를 그대로 보임(style.css 의 ytMode 숨김 규칙을 html:not(.tv) 로), 플레이어 안 제목·로고·'동영상 더보기'·조작 겹침은 {td:'tv'} 로 숨김(adblock-base.js). 퍼가기 막힌 영상은 그 영상만 TubeDeck 방식(/api/play, player.js bmWant·bmFail·_tvDirect) — 겹친 유튜브 화면은 리모컨으로 못 다룸. 기본은 TubeDeck 모드: 엔진이 browserMode 를 고른 적 없으면 _bmDef 를 주고 app.js 가 TV 면 끔(설정 › 재생에서 켬). 안드로이드 bmOK 는 TV 도 참, TV 는 유튜브 화면 미리 만들기 안 함. 화질은 유튜브 자동(플레이어 밖에서 못 고름). PC 시험 exe 에서 TVNav.on·html.tv 흉내로: controls=0·tabindex -1·TubeDeck 조작 막대만 보임·currentTime 60 이동 확인. 실제 TV(리모컨) 확인 필요.
- 12-28 PC 2.1.192 · 아이폰 1.0.88(90) — 사용자: "1.5.62 처럼 화면을 버리지 않고 다시 쓰는 건 다른 버전들도 동일한가?" → 아니었음(PC wvOverlay.close 는 창을 DestroyWindow, 아이폰 YwOverlay.close 는 WKWebView 를 버림) → 같게: 닫으면 멈추고 숨겨 둠(alive), 다음 퍼가기 막힌 영상은 ywpage 'load' 로 영상만 바꿈(조작 스크립트가 없으면 location.href), 창이 없어질 때만 destroy. 아이폰 pageJS 에 'load' 명령(loadingId·curId) 같이. PC 시험 exe: I-812uvOERk → kIjUfXfJjGU(유튜브 플레이어, 유튜브 화면은 멈춤 state 2로 숨어 있음) → NQwws2uTQ5s '유튜브 화면: … 영상만 바꿈' 로그·재생(state 1) → XF0nkhfsHKY(플레이어) 때 다시 멈춤. 참고: PC 에서는 3ERtNZqh1XA 가 유튜브 플레이어로 재생됨(안드로이드에서는 막힘 — Referer 차이로 보임). 사용자 질문 "퍼가기 영상은 항상 먼저 열어 봐야 아나?" → 이미 oEmbed(/api/bmeta embed)로 미리 앎, 음반사 영상은 oEmbed 허용인데 실제 재생에서 막혀 열어 봐야 앎(한 번 막히면 기억) — 채널 단위 기억 등 제안에 사용자 "어쩔 수 없지"(안 함).
- 12-28 안드로이드 1.5.62(176) — 사용자: "WebView 로 볼 때 매번 로딩이 오래 걸린다" → 설명(매번 WebView 새로·데스크톱 화면이 무거움·처음 보는 막힌 영상은 공식 플레이어를 먼저 시도·준비될 때까지 검게), 사용자 "메모리를 조금 더 써도 괜찮다, 버벅대는 것보다 부드럽게 이어지는 동작이 중요". 고침: 유튜브 화면(YwOverlay·GkYw)을 닫을 때 버리지 않고 멈춰 둠(close = pause, destroy 는 앱 화면이 없어질 때만), 다음 영상은 떠 있는 화면에서 ywpage.js 새 명령 'load' [id, t] → 플레이어 loadVideoById + 주소 replaceState + startId 바꿈(바꾸는 동안 이전 영상 상태는 안 알림, 8초 넘으면 그냥). 페이지가 새로 열리면(onPageStarted·새 통로) 다시 ok 를 받을 때까지 페이지 새로 열기. 앱 화면이 열린 4초 뒤 유튜브 화면 엔진(WebView/GeckoView)을 미리 만들어 둠(warm, about:blank). logcat TDYw/TDGk: '열기 id (떠 있는 화면에서 바꿈|페이지 새로)'·'준비 Nms'·'재생 시작 Nms'.
- 12-28 안드로이드 1.5.61(175) — 사용자: "Firefox 엔진에서는 퍼가기 영상이 플레이될 때 재생 화면의 아이콘이 너무 작다". 데스크톱 www.youtube.com 은 meta viewport 가 없어 Gecko 가 980px 로 그려 줄임(WebView 판은 useWideViewPort false 라 괜찮음) → gate.js(맨 위 화면)가 head 가 생기자마자 meta viewport width=device-width,initial-scale=1 을 넣음(있으면 바꿈).
- 12-28 안드로이드 1.5.60(174) · 아이폰 1.0.87(89) — 사용자(1.5.59 WebView): "끝까지 재생이 되긴 한다" → WebView 도 데스크톱 www 면 됨(Firefox 엔진이 꼭 필요하진 않았음). 고침 ① "재생 전 로딩이 해상도가 바뀌는 것처럼 더디다": WebView 판 넓은 화면(980px)으로 그린 뒤 줄이던 것 끔(useWideViewPort false), Firefox 엔진 판도 뷰포트 MOBILE, 그리고 유튜브 화면이 준비(ok)될 때까지 투명(검은 칸) → 0.25초 뒤 보임, 안 오면 5초 뒤. ② "메뉴 아이콘을 누르면 항목이 3개 넘을 때 스크롤이 안 되고 잘림"(ALLW 영상): ywpage.js 터치 조작이 touchmove 를 모두 막아(touch-action none·preventDefault) 메뉴가 안 넘어감 → 메뉴 안에서 시작한 터치는 손가락만큼 scrollTop, 마우스 휠도. 아이폰 pageJS 도 같게. 남은 결정: 폰 기본 엔진(Firefox 107MB vs WebView 18MB), TV 브라우저 모드.
- 12-28 안드로이드 1.5.59(173) — 사용자(1.5.58): Firefox 엔진에서 "재생이 된다", 설정 '화면 엔진'을 WebView 로 바꾸면 "안 된다, 여긴 여전히 모바일 사이트?" → 맞음(1.5.58 은 GkYw 만 바꿈). YwOverlay(WebView 판)도 www.youtube.com/watch + 데스크톱 UA(X11 Linux, WebView 의 Chrome 판 번호 그대로)·넓은 뷰포트, 터치 조작(__ywTouch). 목적: WebView 에서도 되면 Firefox 엔진을 뺄지(앱 18MB) 정함, TV(대개 32비트 = WebView) 브라우저 모드 가능성 확인. 주의: 오전에 '앱 확인 API 때문'이라 추정해 Firefox 엔진으로 옮겼으나 원인은 모바일 화면이었음 — 사용자에게 인정함.
- 12-28 안드로이드 1.5.58(172) — 1.5.57 logcat(12:02~12:03, [TDYW]): 퍼가기 막힌 영상의 유튜브 화면(m.youtube.com)은 Firefox 엔진에서도 재생('playing') 0.2초 뒤 유튜브 플레이어 스스로 pauseVideo(base.js 6529 플레이어 pauseVideo) — 앱 확인 API 탓이 아니었음(12-28 오전 추정 틀림). PC 창도 2.1.172 때 같은 일(모바일 화면은 0.3초 뒤 멈춤)로 데스크톱 www.youtube.com 으로 바꿨었음 → 안드로이드 Firefox 엔진 판도 GkYw 를 www.youtube.com/watch + 데스크톱 UA·뷰포트로. 조작은 폰 터치용(ywpage.js 의 NATIVE 를 __ywTouch 면 끔, gate.js 가 켬). 1.5.56 logcat 에서 공식 플레이어(bjAFk8uSbUk)는 13초 넘게 이어 재생됨(뒤로 누를 때까지) — 사용자 확인 필요.
- 12-28 안드로이드 1.5.57(171) — 1.5.56 사용자: "비슷한 현상이 여전히". logcat(11:50~11:52): 다리 33개·확장·통로·광고 차단(userScripts 새로 넣음, 규칙 12)·로그인 21개 넣음·embed/유튜브 화면에 스크립트 들어감 모두 됨. 3ERtNZqh1XA·XF0nkhfsHKY 는 공식 플레이어 → 유튜브 화면, bjAFk8uSbUk 는 공식 플레이어. 소리(AudioTrack)는 8~13초씩 나다가 끊겼는데 끊긴 때가 모두 사용자 터치·뒤로 바로 뒤(화면 이동), 'Script terminated by timeout' 은 화면을 떠날 때 남는 것. 영상 상태 기록이 없어 무엇이 멈췄는지 모름 → 진단: gate.js 가 맨 위 화면에 window.TDYw 를 두어 ywpage.js [TDYW] 기록을 켜고, 공식 플레이어 iframe 에는 pause()/play() 부른 곳·영상 이벤트·3초마다 재생 위치·오류 화면 글을 [TDGKV] 로(GeckoConsole). onSlowScript 는 계속(CONTINUE). 유튜브 화면 TextureView 배경색 경고 줄 없앰.
- 12-28 안드로이드 1.5.56(170) — 앱 화면을 Firefox 엔진(GeckoView 162, geckoview-arm64-v8a)으로 (사용자 결정: "2번으로 가야 할 것 같다… 앱 크기는 상관없어 아이폰처럼 잘 동작하기만"). 까닭: 안드로이드 WebView 에서는 유튜브 플레이어·유튜브 화면 모두 재생 0.3초 뒤 유튜브가 스스로 pauseVideo(같은 때 WebView 앱 확인 API 를 부름) — 그 확인을 끄거나 속이는 건 안 함, 다른 브라우저 엔진을 씀.
  · 범위: 폰·태블릿 64비트 ARM 만 (Gk.usable: TV 아님·SUPPORTED_ABIS[0]=arm64-v8a·libxul.so 있음·설정 '화면 엔진'이 webview 아님). TV·32비트·x86_64 는 WebView 그대로(이 판들은 Firefox 엔진 파일이 없음). 설정 › 재생 '화면 엔진'(Firefox 엔진/안드로이드 WebView, 바꾸면 recreate).
  · Gk.java: 엔진 하나(추적 막기·쿠키 나눠 담기 끔 — 공식 플레이어 iframe 에 로그인), 내장 확장 assets/tdext (MV3) ensureBuiltIn, 받은 광고 차단 스크립트용 userScripts 선택 권한을 addOptionalPermissions(판마다 모양이 달라 이름으로 찾아 부름). 자동 재생 허락.
  · GkBridge.java: window.TDAndroid 를 WebView 와 같게 — 127.0.0.1 빈 포트의 작은 HTTP 다리, 켤 때마다 새 열쇠, 화면 주소 ?tdb=포트-열쇠 로만 건넴. 확장 page.js 가 동기 XHR 로 부름(@JavascriptInterface 함수를 이름으로 찾아 부름, nv*(TV 재생기)는 뺌 → Firefox 엔진에서는 TubeDeck 모드도 웹 재생기).
  · GkScreen.java: 앱 화면(GeckoView). 앱 → 화면 코드는 page.js 통로(connectNative 'td')로, 결과 콜백 1.5초 기다림. 밖 주소·새 창은 유튜브 영상이면 앱에서·아니면 다른 앱. <select>·알림·확인 창은 앱이 그림. 전체 화면 onFullScreen, 죽으면 다시 엶.
  · GkYw.java: 퍼가기 막힌 영상의 유튜브 화면(TextureView 로 겹침), 조작 ywpage.js 는 확장이 맨 위 화면에만(gate.js 가 안쪽 프레임엔 빈 __yw), 통로 yt.js(__tdyw 이벤트 ↔ __yw.cmd).
  · 확장: bg.js(광고 주소 webRequest blocking, /api/adblock script 를 userScripts MAIN 으로, 쿠키 읽기·넣기), page.js, yt.js, gate.js + 빌드 때 web/ywpage.js·adblock-base.js 복사(gradle tdExtScripts).
  · LoginSync.startGk: 쿠키를 확장 cookies API 로(page.js 를 거쳐 bg), 맞춘 표시 appliedG 따로.
  · 기록: logcat 태그 TDGk(앱 쪽)·GeckoConsole([TDGK] 확장·화면). 실제 폰 확인 필요: 앱 화면이 열리는지·TDAndroid 다리·유튜브 플레이어가 멈추지 않는지·퍼가기 막힌 영상·로그인·광고 차단(userScripts 권한)·<select>·뒤로·PIP·백그라운드 소리.
- 12-28 PC 2.1.191 · 안드로이드 1.5.55(169) · 아이폰 1.0.86(88) — 사용자(2.1.190): "첫 화면에서 한 번 더 눌러야 스위치가 보인다", "화질·속도·자막이 없어지고 메뉴가 나와서 불편". 고침: 첫 목록에 넣는 항목은 '옵션 더보기' 속 진짜 항목을 요소 나무 JSON 으로 기억(localStorage tdMoreItems2, innerHTML 은 Trusted Types 라 안 씀)했다가 그대로 다시 만듦 → 아이콘·스위치(켜짐 상태, 연속 재생은 video.loop 로) 보임. 기억이 없으면 처음 ⚙ 를 열 때 한 번 안 보이게(html.tdPre: 메뉴 투명·누름 없음) '옵션 더보기'에 다녀옴. 첫 목록 항목을 누르면 안 보이게 '옵션 더보기'로 가서 그 항목을 누르고, 메뉴가 남아 있으면 닫고 ⚙ 를 다시 눌러 첫 목록으로(약 0.6초), URL 복사처럼 메뉴가 닫히면 그대로. 안 되면 3초 뒤 그냥 보이게(타이머는 하나만 — 여러 번 누를 때 앞 타이머가 끼어들던 것 고침). 안정적인 볼륨은 이 플레이어에서 유튜브가 꺼 둠(aria-disabled) → 보이기만. 시험 exe: 연속 재생 켜기·끄기 두 번씩 모두 첫 목록에 남고 video.loop 바뀜, URL 복사는 메뉴 닫힘. 아이폰 scriptlet 에 같은 코드(아이폰은 __tdOut 이 없어 closeSheet 가 스크림 단추를 누름).
- 12-28 PC 2.1.190 · 안드로이드 1.5.54(168) · 아이폰 1.0.85(87) — 사용자: "브라우저 모드 재생 화면 ⚙ 메뉴가 두세 개만 보이고 나머지는 더보기로, 더 많이 보여 주고 넘치면 스크롤", "가운데에 보이는 것도 안 좋다". 2026 퍼가기 플레이어 ⚙ = #bottom-sheet-wrapper 의 .ytSpecBottomSheetLayoutHost(폭 400 가운데 아래, 내용 max-height 192px 를 유튜브가 직접 넣음), 첫 목록은 화질·속도·자막·옵션 더보기 4개뿐. 고침(web/adblock-base.js embed 부분 + 아이폰 YouTubeView.swift AdBlock.scriptlet 에 같은 코드): 폭 480 이상이면 오른쪽 아래(진행 막대 위 bottom clamp(8px,13vh,84px), 폭 340), 내용 높이는 플레이어에 맞춰(!important 로 유튜브 값 덮음)·넘치면 스크롤, 좁으면(폰 세로) 높이만. '옵션 더보기' 속 항목(안정적인 볼륨·연속 재생·URL 복사 둘·전문 통계)을 첫 목록 '옵션 더보기' 앞에 복제 항목(.tdMoreItem)으로 — 누르면 진짜 '옵션 더보기'를 누르고 그 속 같은 이름 항목을 눌러 줌(켜고 끄기는 유튜브 것 그대로). 이름은 '옵션 더보기' 속 목록을 볼 때마다 localStorage tdMoreItems 에 기억(소스 코드·디버그·문제 해결은 뺌), 처음엔 한국어 기본 목록. 시험 exe(kIjUfXfJjGU): 첫 목록 9개·오른쪽 아래, '연속 재생'을 누르니 video.loop false→true.
- 12-28 PC 2.1.189 — 사용자가 2.1.185 방식을 고름("유지하는 게 낫겠다"): 처음 설치는 '로컬 AI' 꺼짐, 이미 받아 쓰는 PC(ai 폴더 있고 ai-off.json 없음)는 체크된 채로. 2.1.188 은 Release 에 넣지 않음.
- 12-28 PC 2.1.188 — 사용자: "설치 파일에서 AI 는 기본으로 체크하지 말라" (2.1.185 는 이미 AI 를 쓰는 PC 에서는 골라 둬서 사용자 PC 에서 체크돼 보였음). .onInit: 설치 화면에서는 늘 끔, 화면 없는 /S 설치만 지금 상태 그대로. 고르지 않으면 예전처럼 ai-off.json 을 쓰고(트레이 AI 칸 숨김), 받아 둔 파일이 있으면 '지울까요?'(기본 아니요).
- 12-28 PC 2.1.187 · 안드로이드 1.5.53(167) · 아이폰 1.0.84(86) — 사용자: "선택만 안 되게 막아 둔 거라 의미가 없다, 추천 영상이 오른쪽에 있는 것도 아니고"(오른쪽 '다음 동영상'은 TubeDeck 추천이라 유튜브 '동영상 더보기' 목록과 다름). 고침: '동영상 더보기'를 누르면 embed 안 목록(.ytFullscreenVideoRecommendationsRecommendation: id·제목·채널·길이·썸네일)을 {tdMore:[...]} 로 보내고 Player.showMore 가 플레이어 위 아래쪽에 같은 목록을 그림(.ytMore: 옆으로 넘김·마우스 휠·◀▶·✕/Esc, 누르면 TubeDeck 에서 그 영상, 전체 화면이면 끄고). 목록을 못 읽으면 예전처럼 오른쪽 목록으로(showMoreSide). 시험 exe 진짜 마우스: 7개 보임, 휠로 넘어감, 누르니 그 영상(EBMwWyAPtmI)으로.
- 12-28 PC 2.1.186 · 안드로이드 1.5.52(166) · 아이폰 1.0.83(85) — 사용자(PC, kIjUfXfJjGU): "재생 화면의 '동영상 더보기'를 누르면 보이지만 선택이 안 되고 옆으로 넘기지도 못함, 다른 영상에서는 일반 브라우저로 열리기도", "재생 리스트가 그 화면만 보임". 원인: 2026 퍼가기 플레이어의 '동영상 더보기'(ytmFullscreenRelatedVideosEntryPoint)는 유튜브 전체 화면용 추천 목록을 띄우는데 작은 플레이어에서는 목록이 칸 밖(y 646 > 높이 538)에 걸리고 목록 상자가 pointer-events:none, 추천 항목은 <a target=_blank> 라 새 창 → wvNewH 가 기본 브라우저로. 고침: adblock-base(embed) 가 '동영상 더보기' 단추를 막고 {tdMore} → Player.showMore(전체 화면이면 끄고 '다음 동영상' 목록으로 스크롤·깜박임), 영상 링크(watch?v=·youtu.be·shorts) 클릭은 {tdOpen:id} → go('#/watch/id') (제목·로고 = 지금 영상은 무시). PC 창 새 창 처리(wvNewH)도 유튜브 영상 주소면 TubeDeck 창에서 열기(wvYouTubeID·wvOpenInApp). 시험 exe 로 진짜 마우스: '동영상 더보기' → 유튜브 목록 안 열리고 TubeDeck 목록 깜박임, 추천 링크 → TubeDeck 에서 그 영상. 주의(나): 줄 중간에 // 주석을 넣어 뒤 코드를 주석으로 만든 실수를 두 번 함 → 줄 중간 설명은 /* */.
- 12-28 PC 2.1.185 — 사용자 "PC 버전 설치할 때 AI 는 기본 설치에서 제외, 사용자가 선택하도록". installer/MineMedia.nsi: SecAI 를 Section /o (기본 꺼짐), .onInit 에서 먼저 끄고 이미 받아 쓰는 PC(%LOCALAPPDATA%\MineMedia\ai 가 있고 ai-off.json 없음)만 골라 둠 → 업데이트로 기존 AI 가 꺼지거나 '지울까요?' 가 뜨지 않음. 설명 글에 '기본으로 꺼져 있어요'. (이 컨테이너의 makensis 는 segfault 라 CI 빌드로 확인)
- 12-28 안드로이드 1.5.51(165) — 사용자: 1.5.50 은 검은 화면은 아닌데 처음 시작하려다 멈추고, 다시 재생해도 pause 가 걸린 듯 멈춤. 첫 logcat 에는 오디오 포커스 다툼 없음(포커스 잃음은 멈춘 뒤의 결과). 원인을 보려고 진단 기록 추가: ywpage(안드로이드 화면에서만 = window.TDYw 있을 때) 가 video.pause()/play() 를 부른 곳(호출 줄), video 이벤트(play·pause·waiting·stalled·error…)와 그때 visibility·focus, 유튜브 오류 글, 앱 명령(__yw.cmd)을 console '[TDYW] …' 로 → YwOverlay WebChromeClient.onConsoleMessage 가 logcat 태그 TDYw 로. YwOverlay 도 app→화면 명령·화면 보임/숨김을 TDYw 로. 사용자에게 logcat 을 한 번 더 부탁 (adb logcat -s TDYw 면 충분). win 커밋은 [skip ci] (PC 는 2.1.184 그대로, PC 창에서는 기록 안 남김).
- 12-28 안드로이드 1.5.50(164) · PC 2.1.184 · 아이폰 1.0.82(84) — 사용자(안드로이드): "퍼가기 막힌 영상이 검은 화면만, 몇 번 하면 초반에 재생하려다 멈춤", 사용자가 logcat.txt(D:\Work\Mine-Media) 를 넣어 줌. 기록: 그리는 WebView 는 본 화면(b19aa2 0,80-1080,2256) 하나뿐 — 유튜브 화면(YwOverlay)은 한 번도 그려지지 않음, 영상 디코더는 켜졌다가 8초·1.7초 뒤 꺼짐(소리도). 원인: YwOverlay 가 처음 열 때 ywpage.js 를 엔진에서 받느라 WebView 를 늦게 만드는데, 그 사이 온 'pos' 는 web==null 이라 숨김으로 버려지고, player.js 는 자리가 바뀔 때만 다시 보내서(y.last) 화면이 계속 INVISIBLE → 검은 화면, 숨은 화면이라 m.youtube 가 곧 재생을 멈춤(PC 12-26 '0.3초 뒤 멈춤'도 같은 숨은 창 탓이었을 것). 고침: YwOverlay 가 마지막 자리(lastPos)를 기억해 WebView 를 만든 뒤 붙임, ytframe Yw 가 'ok' 를 받으면 y.last='' 로 자리를 다시 보냄. PC Edge(안드로이드 흉내: UA·모바일 화면·같은 시작 스크립트·막기 규칙·앱 명령 vol/play/kick)에서는 35OtDHwOBns 가 소리 켜고 끝까지 재생 — 페이지 스크립트 쪽은 문제없음 확인. 실제 폰 확인 필요. 기록에 PlayCore StandardIntegrity(WebView 미디어 무결성)도 보이나 손대지 않음.
- 12-27 PC 2.1.183 · 안드로이드 1.5.49(163) · 아이폰 1.0.81(83) — 사용자(아이폰): "재생 화면의 멀티뷰 아이콘은 눌러도 동작 안 함, 밖 메뉴로는 추가되는데 멀티뷰 메뉴가 없어 못 감, 매번 한 버전만 되고 나머지는 빠뜨린다, 철저하게 검수". 원인: ① 왼쪽 메뉴 = 1.0.79 까지 TD_ONLY_SIDE (1.0.80 에서 고침, 폰도 같은 웹 메뉴) ② 영상 화면 [멀티뷰]·⚙ = Watch.addToDeck 가 Deck.add 직후 개수로 알림 → 브라우저 모드는 확인 뒤 늦게 넣으므로 영상 위에 '멀티뷰는 9개까지예요'가 떠서 안 된 것처럼 보임. 고침: Deck.add 가 Promise('added'·'dup'·'full'·'blocked'·'bad') 를 돌려주고 알림은 결과 뒤, Deck.addMany(목록, 최대) 로 채널·재생목록·나중에 볼 동영상 '멀티뷰로'가 실제 들어간 수만 알림, 리모컨 add 도 결과대로, 브라우저 모드 플레이어 ⚙ 에도 '멀티뷰에 추가', 남아 있던 '멀티뷰는 TubeDeck 모드' 글(설정 설명·bm-td 단추 설명) 고침. 검수(시험 exe, 브라우저 모드): 왼쪽 메뉴·카드 위 단추·카드 ⋯·영상 [멀티뷰](두 번째는 '이미 있어요')·영상 ⋯·플레이어 ⚙·채널·재생목록·나중에·쇼츠 단추 모두 보이고 넣어짐, 막힌 영상은 알림만, 섞어 넣기(정상2·막힘2) = 2개만 차례대로, TubeDeck 모드에서는 막힌 영상도 들어가고 재생, 모드 바꾸면 칸이 바뀌고 막힌 칸은 안내. 폰 앱(안드로이드·아이폰) 네이티브 코드에는 멀티뷰 화면이 없음(웹 공용) — 안드로이드 TubeDeck 모드 플레이어 줄의 멀티뷰 단추(.b-deck)는 안드로이드만 보임(원래).
- 12-27 PC 2.1.182 · 안드로이드 1.5.48(162) · 아이폰 1.0.80(82) — 사용자 "계속 왜 이러니? 멀티뷰가 메뉴에서 안 보여 추가해 놓고 볼 수가 없다": 2.1.181 에서 왼쪽 메뉴의 멀티뷰가 TD_ONLY_SIDE 로 여전히 숨겨져 있었음(내가 못 찾음) → 비움. 같이 찾은 것: deck.js 제목 받기 줄에 내가 넣은 주석이 .then 을 주석으로 만들어 제목이 안 채워짐 → 고침. 이번에는 사용자 길로 시험 exe 에서 확인: 왼쪽 메뉴 '멀티뷰 (5)' 보임 → 진짜 마우스로 눌러 멀티뷰 → 5칸 모두 유튜브 플레이어로 재생, 카드 위 멀티뷰 단추 보임, 영상 ⋯ 메뉴 '멀티뷰에 추가' 있음. 시험 때 사용자 멀티뷰에 남아 있던 내 시험 영상 두 개(0e3GPea1Tyg·dQw4w9WgXcQ — 2.1.181 시험 뒤 비우기가 저장 안 됐던 듯)를 빼고 사용자가 넣은 3개만 남김(/api/lib/deck 확인).
- 12-27 PC 2.1.181 · 안드로이드 1.5.47(161) · 아이폰 1.0.79(81) — 사용자 "멀티뷰는 두 모드 모두 지원하되 방식은 다르게" (12-24 '멀티뷰는 TubeDeck 모드 기능' 결정을 바꿈. 내가 12-27 에 '브라우저 모드에서도 된다'고 잘못 답했음 — html.bm CSS·td:1 메뉴·tdOnlyPage 로 숨겨져 있었음). 바꾼 것: 멀티뷰 단추·메뉴·화면을 브라우저 모드에서도(html.bm 숨김 목록에서 deck 관련 뺌, td:1 '멀티뷰에 추가' 셋 풀음, route deck 의 tdOnlyPage 뺌). 브라우저 모드 멀티뷰 = 칸마다 유튜브 플레이어, 꽉 채우기·칸 채팅 숨김, 제목은 /api/bmeta, 막대에 '브라우저 모드 · 유튜브 플레이어'(.bmNote), 볼 수 없는 영상은 넣기 전에 알림(확인은 차례대로 _embQ). 모드를 바꾸면 Deck.modeChanged 가 칸을 새 방식으로 이어서 다시 엶. PC 시험 exe 로 확인: 두 영상 칸 재생·소리 한 칸만·35OtDHwOBns 알림 뒤 안 넣음·TubeDeck 모드↔브라우저 모드 전환 때 이어서 재생. 시험 뒤 멀티뷰 비움(원래 비어 있었음), 모드 그대로(브라우저).
- 12-27 PC 2.1.180 · 안드로이드 1.5.46(160) · 아이폰 1.0.78(80) — 사용자 "'퍼가기를 막아 둔 영상' 안내는 웃기다" → "브라우저 모드에서는 멀티뷰로 볼 수 없는 영상이에요. 큰 화면에서는 볼 수 있어요." (알림·칸 안내 모두). 화면에 보이는 글에는 '퍼가기' 말을 쓰지 않음.
- 12-27 PC 2.1.179 · 안드로이드 1.5.45(159) · 아이폰 1.0.77(79) — 사용자 "브라우저 모드에서는 퍼가기 막힌 영상은 안 된다고 경고를 보내고 멀티뷰에 추가하지 않게". 유튜브 화면은 창에 하나만 겹치므로 큰 화면에서만(원래 tile 은 유튜브 플레이어만). Deck.add: bmActive 이고 유튜브 영상이면 Player.noEmbed 기억 → 바로 알림, 모르면 /api/embedok(엔진 embedOK = oEmbed 200/401, 영상마다 기억)로 확인 → 막혔으면 기억하고 알림(열기 단추 = 큰 화면), 확인 못 하면 넣음. 이미 들어 있던 칸이 막히면 칸 안내 글을 같은 뜻으로. oEmbed: 35OtDHwOBns·I-812uvOERk 401, dQw4w9WgXcQ 200 (PC 에서 확인). PC 창 멀티뷰 자체는 아직 실제 시험 안 함.
- 12-26 안드로이드 1.5.44(158) · 아이폰 1.0.76(78) · PC 2.1.178 — 사용자 "안드로이드·아이폰 쪽에 수정할 것 더 있나?". 1.5.43/1.0.75 뒤 웹 바뀐 것을 폰에도: 안드로이드는 ywpage.js 를 엔진에서 받으므로 그대로 들어감, 아이폰은 YouTubeView.swift pageJS 를 지금 ywpage.js 로 통째 맞춤(Trusted Types 정책·오디오 트랙 메뉴·마우스 — NATIVE 는 www 만이라 폰은 기존 터치 조작). ywpage addCss 는 documentElement 가 없으면 건너뛰고 0.25초마다 다시(시작 스크립트 시점 안전). 유튜브 플레이어(퍼가기) 밖을 누르면 ⚙ 아래 시트 닫기(adblock-base __tdOut + player.js pointerdown)도 폰에 들어감. 확인 못 한 것: 안드로이드 WebView 도 127.0.0.1 Referer 로 유튜브 플레이어가 '볼 수 없음'이 되는지(PC 는 그랬음, 아이폰은 괜찮음) — 그렇다면 브라우저 모드에서 모든 영상이 유튜브 화면으로 열림.
- 12-26 22:00 PC 2.1.173 — 사용자 "일반 브라우저는 오디오 트랙 선택이 나오는데 브라우저 모드에는 없다", "퍼오기 외 영상 전체 화면을 영상 밑 아이콘으로 못 나온다"(2.1.171 사용 중). 오디오: 퍼가기 플레이어 ⚙ 에는 트랙이 없어 adblock-base.js 에 postMessage {td:'aud', op:list|set} (movie_player.getAvailableAudioTracks·getLanguageInfo().name·setAudioTrack) → TubeDeck 줄 [오디오] (트랙 2개 이상일 때만, .pl.audOn), 겹친 유튜브 화면은 ywpage ⚙ '오디오 트랙'. 0e3GPea1Tyg 24개·한국어로 바꾸기 확인. 전체 화면: 2.1.172 시험 판에서 TubeDeck ⛶·유튜브 ⛶ 켜고 끄기 네 가지 + 진짜 마우스 클릭 모두 됨 → 2.1.171 에서는 유튜브 화면 조작(✕ 포함)이 안 만들어지던 것·예전 판이 일반 영상을 '퍼가기 막힘'으로 잘못 기억해 유튜브 화면으로 열던 것 때문으로 봄 → 기억 이름을 td.noEmbed2 로 바꿔 한 번 비움. 아이폰 AdBlock scriptlet 에는 오디오 아직 안 옮김.
- 12-26 21:40 PC 2.1.172 — 겹친 유튜브 화면을 모바일 흉내(m.youtube.com·안드로이드 UA, PC 크롬 엔진에서 0.3초 뒤 스스로 멈춤) 대신 데스크톱 www.youtube.com/watch 로. ywpage.js CSS 에 데스크톱용(ytd-app #movie_player 를 fixed 꽉, 머리·옆 목록·아래·팝업 숨김) 추가, 되돌리기 주소는 location.origin. 작업 PC 에서 확인: 35OtDHwOBns 저절로 소리 켜고 재생·계속 재생, 영상만 보임(화면 사진), ⛶ 꽉 채움·✕ 로 원래 크기, 항상 위 아님. 사용자 질문 "아이폰은 괜찮은데 PC만?" → 같은 요청을 PC 에서 보내 보니 숫자 주소(127.0.0.1·192.168…) Referer 는 기기 상관없이 거절, localhost·앱 ID 는 OK — 아이폰이 왜 되는지는 모름(WebKit 이 다르게 보내는 듯), 아이폰은 손대지 않음. 안드로이드는 확인 필요.
- 12-26 21:00 PC 2.1.171 — 사용자: 퍼오기 영상(35OtDHwOBns) 재생 안 됨, 브라우저 모드 ⛶ 안 됨(유튜브 자체 ⛶ 는 됨), 전체 화면 뒤 끝내기 안 되고 창이 늘 앞. 작업 PC 에서 시험 exe + TD_WV2DEBUG=9333(원격 디버깅, ai_python 의 websocket-client 로 화면 안 JS·클릭)으로 찾음:
  · 첫 화면 시작 스크립트(window.TDPC·광고 차단) 등록이 비동기인데 바로 Navigate → 첫 화면에 TDPC 가 없어 TubeDeck 모드로 열림 → addScripts(완료 알림 뒤, 늦어도 3초) 뒤에 Navigate. 겹친 유튜브 화면도 같음.
  · bringWindowFront 가 HWND_TOPMOST 로 올리고 안 풀었음(Edge 창은 스스로 풀렸던 듯) → 원래 항상 위가 아니면 NOTOPMOST 로 되돌림.
  · 공식 플레이어: 유튜브가 Referer http://127.0.0.1:37861 이면 모든 영상을 '이 동영상은 볼 수 없습니다'(UNPLAYABLE). localhost·https://앱 ID 는 OK(유튜브의 앱 속 플레이어 규칙). → WebResourceRequested 에서 embed 요청 Referer 를 https://com.octopusy.tubedeck/ 로. 퍼가기 막은 영상은 그래도 막힘(우회 아님). ⚠ 폰(아이폰·안드로이드)도 같은 127.0.0.1 이라 공식 플레이어가 같은 문제일 가능성 큼 — 확인·고칠 것.
  · ywpage.js: 유튜브 화면이 Trusted Types 를 요구해 innerHTML 이 막혀 조작이 안 만들어지고 250ms 마다 오류 → trustedTypes 정책 'tdyw' 로 H(). ⚠ 안드로이드(크롬 웹뷰)도 같은 문제였을 것. 아이폰 YouTubeView.swift pageJS 에도 옮길 것.
  · 겹친 유튜브 화면: 문서 뼈대 전에 스크립트가 돌아 ywpage 실패 → documentElement 생길 때 실행. 숨긴 창으로 만들어 WebView2 가 hidden 으로 알아 영상 안 나옴 → 처음 보일 때 controller Show().
  · 남은 것: PC 겹친 유튜브 화면(m.youtube, 안드로이드 UA)에서 재생하면 0.3초 뒤 유튜브가 스스로 멈춤(광고 차단 끄고·ywpage 영향 없이도, 사용자 동작 없음, 원인 모름). 다음 시도: 데스크톱 www.youtube.com/watch + 그에 맞는 CSS.
  · 확인됨: 일반 영상 공식 플레이어 재생, TubeDeck ⛶ 전체 화면 켜기·끄기(창 크기 되돌림, 항상 위 아님).
- 12-26 19:15 PC 2.1.170 — 사용자 "화면 해상도가 바뀐 것인가, 내용이 너무 작다": 창은 125%(DPI 120) 맞게 1800×1125 인데 WebView2 내용 배율이 1이 아니라 엉뚱한 값 → go-webview2 의 double 값을 넣는 Put*(RasterizationScale·ZoomFactor·Cookie Expires·PrintSettings) 가 값 대신 주소를 넘김(edge 쿠키 PutExpires 만 Float64bits 로 맞았음) → 모두 math.Float64bits 로(Get 은 주소 그대로). 로그 'PC 창: 화면 배율 1.25 (넣음 1.25)' 로 확인. 쿠키 만료일도 이 문제로 잘못 들어갔을 것(2.1.167~169).
- 12-26 19:10 PC 2.1.169 — 작업 PC 에서도 "TubeDeck 실행 안 됨" → 콘솔로 띄워 보니 panic: compileCallback: argument size is larger than uintptr (pkg/webview2 init, 콜백 Invoke 인자가 string 인 세 개: AddScriptToExecuteOnDocumentCreatedCompleted·CallDevToolsProtocolMethodCompleted·ExecuteScriptCompleted). 패키지가 켜질 때라 log.txt 를 열기 전·crash.txt 설정 전에 죽어 아무 기록도 없었음, 2.1.162 부터 모든 PC. 고침: 세 개를 *uint16 로 받아 windows.UTF16PtrToString. 리눅스 교차 빌드로는 안 드러남 → 앞으로 PC 쪽은 D:\\Work\\Mine-Media\\test 에 시험 exe 를 넣고 ai_python 으로 띄워 확인. 시험 exe 로 창이 뜸(WebView2 159, 'PC 창: main'). /tmp/scan.go 같은 검사(NewComProc 인자 크기)를 다시 할 것.
- 12-26 08:45 PC 2.1.168 — 사용자 "윈도우10 PC에 설치하니 TubeDeck 이 실행이 안 된다" (PC 연결 없음, 원인 모름). 안전장치: 창을 만들기 전 appDir\webview-starting 기록 → 끝나면 지움, 다음 실행에 남아 있으면(죽거나 멈춤) webview-failed 로 바꿔 하루 동안 Edge 앱 창 / crash.txt 가 10분 안에 바뀌었고 wvhost·go-webview2 가 있으면 같음 / 20초 안에 창을 못 만들면 이번엔 Edge 창. 기록은 원래 %LOCALAPPDATA%\TubeDeck\log.txt·crash.txt. 원인 확인 필요.
- 12-25 22:10 PC 2.1.167 · 안드로이드 1.5.43(157) · 아이폰 1.0.75(77) — 사용자 "기준은 창 로그인?" → (지금은 TubeDeck 로그인이 기준, 한 방향) → "창에서 직접 로그인하면 모른다며? 어떻게 맞춰?" → "응": 양쪽 맞춤.
  · 엔진 applogin.go appLoginSync(win, applied): 같은 계정(sig = SID·__Secure-3PSID·SAPISID 해시, LOGIN_INFO 는 뺌)이면 창 값을 jar 에 반영(구글이 돌린 값) / TubeDeck 로그인 안 됨 + 창이 스스로 로그인(wsig≠applied) → 창 로그인을 TubeDeck 로그인으로(jar 통째, fetchAccountInfo) / 그 밖 → 엔진 것을 창으로(apply) / loginSend 꺼짐 → 창은 따로(우리가 넣은 것만 지움). jar 는 youtube.com 쿠키만(원래 로그인 창에서도 그렇게 읽음) → 주고받는 것도 youtube.com 만. 시험 applogin_test.go (6가지).
  · POST /api/applogin {applied, cookies} → {sig, apply, cookies}. PC 는 wvLoginSync 가 WebView2 GetCookies(비동기, pkg/webview2 바인딩 — pkg/edge 의 GetCookies·DeleteCookiesWithDomainAndPath 는 인자가 틀려 쓰면 죽음!)로 읽어 같은 함수. applied 는 PC appDir\webview-login.txt · 안드로이드 prefs td_login.applied · 아이폰 UserDefaults tdLoginApplied.
  · 안드로이드는 getCookie 로 이름·값만 읽힘 → domain·path 는 예전에 넣은 기록, 없으면 .youtube.com, 만료일은 엔진이 원래 것.
- 12-25 21:55 PC 2.1.166 · 안드로이드 1.5.42(156) · 아이폰 1.0.74(76) — 사용자 "새 창이라는 게 무슨 뜻" → "넣을 수 있는데 왜 안 했어" (Brave 는 평소 로그인을 썼는데 WebView2 창으로 바꾸며 빠진 것을 내가 먼저 말하지 않았음 — 인정): TubeDeck 로그인(jar 의 youtube.com·google.com 쿠키)을 화면의 유튜브에도. '로그인 정보 함께 보내기'(loginSend, 기본 켬)를 따름.
  · 엔진 applogin.go: appLoginCookies() (계정 표시 sig = SID·__Secure-3PSID·SAPISID·LOGIN_INFO 해시), HttpOnly 는 APISID 계열·PREF 만 풂, Secure 는 SameSite=None. /api/applogin 은 X-TD-App 헤더가 TD_APPKEY 와 같을 때만(remoteDeny 에도). 안드로이드: 앱 개인 저장소의 임의 열쇠를 EngineService 가 엔진 env 로. 아이폰: ios.go 가 켤 때 만들어 TubeDeckAppKey() 로 줌.
  · PC(wvhost_windows.go): 창을 열 때 Navigate 전에 + 15초마다 sig 비교, 바뀌면 지우고(로그아웃·계정 바꿈·처음) WebView2 CookieManager 에 넣음.
  · 안드로이드 LoginSync.java: 20초마다, CookieManager.setCookie + setAcceptThirdPartyCookies(공식 플레이어 iframe). 넣은 이름은 SharedPreferences td_login 에 두고 다음에 지움.
  · 아이폰 LoginSync.swift: WKWebsiteDataStore.default().httpCookieStore. 주의: 사파리 엔진은 다른 곳 안(iframe) 쿠키를 막아 공식 플레이어에는 안 먹을 수 있음(퍼가기 막힌 영상의 유튜브 화면은 됨).
  · 위험: 같은 로그인을 엔진과 창이 따로 써서 구글이 쿠키를 돌리면(PSIDTS) 한쪽이 오래된 값을 가질 수 있음 → 엔진 로그인이 풀리면 확인.
- 12-25 21:35 PC 2.1.165 · 안드로이드 1.5.41(155) · 아이폰 1.0.73(75) — 사용자 "기기간 원격 조정은?": 리모컨 화면(조작하는 기기, window.__REMOTE)은 bmCapable 이 늘 거짓이라 상대 기기가 브라우저 모드여도 멀티뷰·녹화 같은 TubeDeck 모드 메뉴를 보였음 → 조작받는 기기가 상태(/api/remote/state)에 bm: bmActive() 를 실어 보내고, 리모컨 쪽 bmActive 는 R.st.bm 을 따름(바뀌면 bmSync·viewCache.clear·renderSide). 리모컨 화면은 조작받는 기기 엔진이 내주므로 세 기기 모두 새로 빌드. 폰 저장소에 오늘 웹 바뀐 것(TDPC·ywpage 마우스 등, 폰엔 영향 없음)도 함께 복사.
- 12-25 21:30 PC 2.1.164 — 사용자 "리모컨 기능들도 동기화됐나?" 점검: 창 찾기(앞으로·내리기·최소화 확인·미니 창 항상 위·닫기)는 창 종류 TubeDeckWnd 도 찾게 이미 바꿈, 폰 리모컨 '전체 화면'(/api/remote/f11·MCP fullscreen)은 창이 직접(wvToggleFull), 재생 명령은 화면 안이라 그대로, PC 리모컨·트레이·MCP 는 TubeDeck 엔진 주소로 조작해 영향 없음(PC 리모컨 지금 재생의 앱 이름은 이제 TubeDeck 으로 나올 것). 고친 것: 리모컨이 PC 전체 화면을 display-mode: fullscreen(Edge 창)으로 알던 것 → 창이 window.__tdWinFs 로 알려 줌(remote.js isFs).
- 12-25 21:20 PC 2.1.163 — 사용자 "응"(WebView2 없는 PC 에 설치 도우미 넣기): 설치 파일 TubeDeck 부분에서 레지스트리(EdgeUpdate Clients {F3017226-…} pv, HKLM 64/32·HKCU)로 확인, 없으면 MicrosoftEdgeWebview2Setup.exe /silent /install. 도우미는 GitHub 빌드 때 go.microsoft.com/fwlink/p/?LinkId=2124703 에서 받아 installer/files 에 (못 받으면 !if /FileExists 로 빼고 빌드 계속). 인터넷이 없거나 실패하면 TubeDeck 은 Edge 창.
- 12-25 21:15 PC 2.1.162 — 사용자: "pc버전은 퍼오기 영상에서 문제가 심각해 정리가 안 될 것 같다. 브레이브를 포기하고 다른 os 버전과 비슷한 방식으로" + 답: 창 전부 한 번에, Brave 코드는 지우기.
  · 새 wvhost_windows.go: TubeDeck 이 직접 띄우는 창(WebView2, 창 종류 이름 TubeDeckWnd). 메인·미니·오프라인 묻는 작은 창·새 창(aux) 모두. 창 전용 스레드(COM STA·DPI)에 wvCall 로 일을 맡김, WebView2 알림 안에서는 바로 하지 않고 줄에 넣음. 자료 폴더 appDir\webview, 메인 창 자리 window-place.json. WebView2 가 없거나 TD_EDGE=1 이면 예전 Edge --app 창.
  · 브라우저 모드(PC): 모든 프레임에 시작 스크립트(web/adblock-base.js + 엔진 AdGuard 규칙, 유튜브 주소에서만) · 광고 주소 요청 가로채기(204) · 화면에 window.TDPC{yw,full} → html.tdpc. 엔진 광고 규칙 매일 받기도 PC 에서 켬. bmCapable = onAndroid || wvAvailable.
  · 퍼가기 막힌 영상: 메인 창 안 자식 창에 m.youtube.com(안드로이드 크롬 UA) 을 영상 칸 자리에 겹침 = 안드로이드 YwOverlay 와 같은 약속. web/ywpage.js 에 마우스(누르기=재생/멈춤·두 번=전체보기·움직이면 조작·막대 끌기)·키(스페이스/K·←/→·M·F·Esc) 추가 (아이폰 YouTubeView.swift pageJS 에는 아직 안 옮김 — 폰엔 필요 없음).
  · 전체 화면: 영상 요소 fullscreen · F11 · 화면의 꽉 채우기(IosFS→TDPC.full) 모두 창을 테두리 없이 모니터에 꽉. Esc 로 끝.
  · 라이브러리: wailsapp/go-webview2 v1.0.23 을 third_party 로 들여옴(MIT). 고친 곳: 오류에 os.Exit(1) 하던 것 빼고 기록만, WebView2 를 못 만들면 Embed 가 끝없이 기다리던 것 → false, init() 에서 주 스레드 묶고 COM 켜던 것 뺌. golang.org/x/sys 는 github.com/golang/sys v0.27.0 의 windows 부분만 third_party/x-sys (golang.org 막힘), jchv/go-winloader 도 third_party (기본 빌드에선 안 씀 — 메모리 DLL 올리기 안 함).
  · 지움: braveExe·launchBraveWindow·ywin_windows.go(따라다니는 Brave 창)·/api/ywin*·/api/reopen·설정의 Brave 줄·bm-yw 단추.
  · 확인: 윈도우용 교차 빌드·vet, 웹(TDPC 흉내: 브라우저 모드 줄, 유튜브 화면 open/pos/play, 전체보기 full true/false), ywpage 마우스·키 시험, 폰 터치 시험 그대로. 실제 윈도우에서는 아직 못 봄 → 사용자 PC 에서 확인 필요(창 뜨기·광고·겹친 화면 자리·전체 화면·미니 창).
  · 폰 저장소(ios·android)에는 아직 안 복사 (웹 바뀐 것은 다음 폰 빌드 때 같이).
- 12-25 21:00 안드로이드 TD 1.5.40(154) — TV: 진행 막대를 골라도 ←/→ 가 안 먹던 것. 웹(player.js `pg._tvKey`/`_tvLeave`, tvnav.js EXTRA 에 `.prog2`·←/→ 를 `cur._tvKey` 로·확인=바로 이동): ←/→ 는 미리 위치만 옮기고(10초 또는 길이/200, 누르고 있으면 3배·6배) 0.7초 뒤 또는 확인에 이동. 전체 화면 재생기(NativePlayerActivity): 포커스가 exo_progress 일 때 ←/→ 를 직접 seekTo. 그리고 엔진 `bmCapable()` 이 Brave·ios 만 참이라 1.5.39 안드로이드에서 브라우저 모드가 안 보였음 → `|| onAndroid`(TV 는 화면 쪽 bmOK 거짓으로 숨김). TV 브라우저 모드는 하지 않기로(리모컨으로 유튜브 화면을 못 다룸·겹침 위험).
- 12-25 20:50 안드로이드 TD 1.5.39(153) — 사용자 "이제 안드로이드 버전을 하자" (아이폰과 같은 구성). 주의: 이 저장소(win)가 tdandroid·ios/ios-tubedeck 의 원본인데 12-24~25 아이폰 작업을 mine-media-ios 에서 직접 고쳐 와서 원본에 빠져 있었음 → 이번에 rsync 로 맞춤(앞으로 폰 앱은 win 에서 고치고 복사).
  - 엔진 adblock.go: 폰에서 켜고 30초 뒤·하루마다 AdGuard 목록 2개 + scriptlets.corelibs.json 을 받아(ETag) abConvert(tdab-convert.js 를 Go 로 옮김, 같은 결과 확인) → appDir/adblock/result.json, GET /api/adblock {script, block(정규식, 앱 안 기본 9개 + 받은 것)}. web/adblock-base.js(아이폰 AdBlock.scriptlet 과 같음)·web/ywpage.js(아이폰 pageJS 와 같음)를 공용 파일로 — 고치면 Swift 쪽도 같이.
  - 웹: phoneBM()(TDiOS 또는 TDAndroid.bmOK()), bmCapable 에 포함, 설정 '브라우저 모드' 줄을 안드로이드에도. 유튜브 화면·PIP·⛶·fs:0·영상 밖 줄 PIP/⛶·⟳ 숨김을 html.android(두 폰 앱 모두)로. ywPost 는 아이폰 webkit, 안드로이드 TDAndroid.yw(JSON). pos 에 innerWidth 추가. 안드로이드 브라우저 모드 전체보기는 IosFS(TDAndroid.fakeFull), PIP 는 앱 작은 창(TDAndroid.pip) + pipMode 에서 ytHost·ywHost 꽉 채움.
  - 안드로이드 앱: androidx.webkit 1.12.1, AdBlock.java(엔진 /api/adblock·/adblock-base.js → WebViewCompat.addDocumentStartJavaScript(유튜브 3개 출처, 모든 프레임), shouldInterceptRequest 로 광고 주소 204), YwOverlay.java(m.youtube WebView 를 TvInline 처럼 자리 맞춤·위 막대 밑 잘라 냄, TDYw 다리 + webkit.messageHandlers.yw 흉내, ywpage.js 주입, 상태는 다시 만든 JSON 으로만 넘김), Bridge.bmOK()(TV 아님 + 시작 스크립트 지원)·yw(json). 실제 폰 확인 필요.
- 12-25 19:55 아이폰 TD 1.0.72(74) · PC 2.1.161(빌드만) — 사용자 "그렇게 해줘"(폰 오프라인 저장도 빠른 길이 막히면 VR 길로): offvr.go — offDownloadHLS 가 offDownloadFast(빠른 길) 실패(회원 전용·실시간 빼고) 뒤 offDownloadVR: vrResolve → avc1 mp4 영상(화질 설정 이하 중 최고) + mp4a 소리(원래 언어→비트레이트) 를 8MB 씩 Range 로 받아(이어 받기) part/v.mp4·a.mp4, mp4 상자에서 init(ftyp+moov)·sidx 조각을 읽어 바이트 범위 HLS(v.m3u8·a.m3u8·master.m3u8) → offHlsDir 로. 다시 압축 없음. /offline/<id>.hls/ 경로가 [va].mp4 도 허용(ServeContent 라 범위 읽기). 시험: ffmpeg 로 만든 sidx fMP4 → 목록 → ffmpeg 가 끝까지 디코딩, pickVRFormats 시험. VR 길도 실패하면 처음(빠른 길) 오류를 보여 줌. 안드로이드는 다음 안드로이드 빌드 때 같이.
- 12-25 19:40 아이폰 TD 1.0.71(73) · PC 2.1.160(빌드만) — 사용자 "브라우저 모드에서도 오프라인 저장은 노출시켜 놓자": 오프라인 저장·이어 받기·내보내기 메뉴의 td 표시 뺌, 왼쪽 메뉴·#/offline 보관함 브라우저 모드에서도, 영상 화면 .ofs 단추 숨김 풀림. 저장이 끝난 영상(Offline.st done)은 브라우저 모드에서도 저장본으로 재생(bmWant false, 인터넷 없이). 설정·안내 글에서 '오프라인 저장'을 TubeDeck 모드 기능 목록에서 뺌.
- 12-25 19:30 아이폰 TD 1.0.70(72) (앱만) — 사용자: "프로그램을 수정하지 않고도 지속적으로 광고 차단 업데이트가 적용되도록". uBlock 목록(uAssets)은 스크립트 인자 뜻이 AdGuard 코드와 달라 주 목록을 AdGuard 로: AdBlockUpdate.swift 가 앱 켤 때 20시간 지났으면 받아 옴(ETag 로 바뀐 것만) — AdguardFilters BaseFilter/sections/specific.txt·general_extensions.txt (raw.githubusercontent) + @adguard/scriptlets scriptlets.corelibs.json (jsDelivr, 안 되면 unpkg). JSContext 로 앱 안 변환기(ios-tubedeck/adblock/tdab-convert.js → AdBlockConvert.swift 로 옮겨 넣음) 실행: 대상(www/m.youtube.com·youtube-nocookie) 도메인 규칙만, 봇 확인 관련(attestation·poToken·userAgent·visitorData 등) 뺌, #%# 그대로 JS·스크립트를 만드는 create-element 뺌, 스크립트 규칙(#%#//scriptlet·uBO ##+js)은 corelibs 함수로, 화면 숨김은 스크립트 안 CSS(잘못된 선택자 하나가 전체를 깨지 않게), 주소 차단은 단순한 || 규칙만 WKContentRuleList(td-adblock-remote, 실패하면 스크립트만). 결과 script.js 저장, 열려 있는 화면은 예전 받은 스크립트(// tdab-remote 표시)를 빼고 새것으로·새 화면부터 적용. 앱 안 규칙은 늘 바탕. 결과는 엔진 기록에 '광고 차단 규칙 업데이트: 스크립트 N · 숨김 N · 주소 N …'. 12-25 실제 목록: 스크립트 16 · 숨김 2 · 주소 3 · 봇 확인 관련 뺌 6, Playwright 로 m.youtube 흉내 화면에서 광고 항목 지워짐 확인.
- 12-25 9:50 아이폰 TD 1.0.69(71) · PC 2.1.159(빌드만) — 사용자 "다음 영상 안내 화면은 왜 숨김?" → 설명(눌러도 안 되고, 눌렀다면 TubeDeck 과 어긋남, 다음 영상은 TubeDeck 목록) 뒤 "응": 유튜브 화면 영상이 끝나 TubeDeck 다음 영상 안내(.nextOv)·끝 화면(.endOv, 다시 보기·추천)이 뜨면 자리 알림 vis=false → 유튜브 화면을 내려 TubeDeck 안내가 보임. 다시 보기를 누르면 다시 올라옴.
- 12-25 9:40 아이폰 TD 1.0.68(70) (앱만) — 사용자: "폰 흔들어 로그 남기는 건 요청이 없다면 빼자", "퍼오기 영상이 끝나고 다시 재생을 누르면 다음 영상이 나오는데 주위 내용은 이전 영상". 흔들기 기록: 코드만 있고 onShake 가 연결돼 있지 않아 원래 동작 안 했음(내가 안내한 것이 잘못) → TDWebView motionEnded·askShareLog·shareLog 삭제. 앞으로 기록이 필요하면 따로 요청받아 만듦. 유튜브 화면: 끝난 뒤 유튜브가 스스로 다음 영상으로 넘어가면(주소 v 바뀜) history.replaceState + cueVideoById(원래 id) 로 되돌리고 TubeDeck 에 '끝' 한 번, 끝난 뒤 재생은 같은 영상 처음부터, 유튜브 '다음 영상' 안내(autonav endscreen) 숨김.
- 12-25 3:05 아이폰 TD 1.0.67(69) · PC 2.1.158(빌드만) — 사용자 "세로 회전 아이콘을 빼라, ✕ 만": 아이폰 전체보기의 ⟳(fakeFsR·유튜브 화면 rot) 숨김.
- 12-25 3:00 아이폰 TD 1.0.66(68) (앱만) — 1.0.65 사용자: 퍼오기만 전체화면에 PIP 아이콘, 전체화면에서 세로로 돌리면 반쯤 가리고 조작 안 보임. 추정 원인: 모바일 유튜브가 폰을 돌리면 스스로 요소 전체 화면을 켬 → 아이폰이 따로 띄운 전체 화면이 앱 조작·자리 맞춤을 벗어남. 고침: 유튜브 화면 설정 isElementFullscreenEnabled=false, 페이지의 requestFullscreen·webkitEnterFullscreen 을 빈 함수로·fullscreenEnabled false. 전체보기 위쪽은 ⟳·✕ 만(PIP 뺌, 다른 화면과 같게).
- 12-25 2:50 아이폰 TD 1.0.65(67) · PC 2.1.157(빌드만) — 1.0.64 사용자: 세로 전체보기에서 반쯤 안 보임·터치 안 됨·화면 사라짐, 시작할 때 여전히 멈춤. 고침: 전체보기(fakeFs)에서도 위쪽 검색 줄 높이만큼 유튜브 화면을 잘라 내던 것(top=0). 소리 켜기를 0.25초 검사(누르지 않은 것)에서 하다 유튜브가 멈춘 것으로 봄 → 앱이 보낸 명령(evaluateJavaScript 는 사용자가 누른 것으로 침) 안에서만 소리 켜기·재생, 안 붙으면 화면이 앱에 'kick' 을 부탁해 앱이 다시 보냄(1.2초 간격, 6초까지).
- 12-25 2:35 아이폰 TD 1.0.64(66) (앱만) — 사용자: "퍼오기 쪽 문제가 많다: 재생 눌러도 멈춰 있음, 음소거 그대로, 터치 안 돼 없앨 수도 없음, 두 번 눌러 10초·빨리 감기 안 됨, 꼼꼼히". 원인: ① 유튜브 플레이어가 화면 전체 터치를 막아(preventDefault) 우리 단추에 click 이 안 옴 ② 앱이 'ok'(영상 readyState>0)를 기다려 재생 명령을 보냈는데 모바일 유튜브는 재생 전엔 영상을 안 불러와 영원히 대기 ③ 음소거는 플레이어 기능(mute)이라 video.muted 로는 되돌려짐. pageJS 새로: window 캡처 단계에서 #__ywui 안의 터치를 모두 직접 처리(stopImmediatePropagation, 유튜브는 못 봄) — 한 번: 조작 보이기/숨기기(보일 때 단추는 동작), 두 번: 왼쪽 −10·오른쪽 +10·가운데 재생/멈춤, 길게: 2배속(놓으면 원래), 진행 막대 끌기, ⚙ 메뉴. 조작은 movie_player API(playVideo·pauseVideo·seekTo·unMute·setPlaybackRate·getPlayerState) + video 대신. ok = 플레이어가 있으면, 재생은 6초 동안 다시 시도, 사용자가 끄지 않았으면 unMute. 유튜브 '소리 켜기'·음소거 자동 재생 안내 숨김. 유튜브가 다른 영상으로 넘어가면 멈추고 '끝'으로 알려 TubeDeck 이 다음 영상. Playwright 로 터치(탭·두 번·길게·막대)·유튜브 쪽이 터치를 못 보는 것 확인.
- 12-25 2:15 아이폰 TD 1.0.63(65) · PC 2.1.156(빌드만) — 사용자: 브라우저 모드 PIP 가 안 된다고 나옴, 퍼가기 화면은 ⛶·PIP 가 화면 안, 음소거로 시작, 터치 안 됨, 소리 아이콘 없음. 원인·고침: android.js 가 Player.togglePiP 를 앱 PIP(TDAndroid.pip, TubeDeck 화면의 video 만 찾음)로 덮어써 '작은 창으로 볼 수 없습니다' → 브라우저 모드(fr·yw)는 원래 처리로. 스크립트가 PIP 전에 disablepictureinpicture 지움·requestPictureInPicture 도. 유튜브 화면: 아이폰은 일반 div 누름이 click 으로 안 와서 터치가 안 되던 것 → #__ywui cursor:pointer. 소리 단추(왼쪽 아래)·사용자가 끄지 않았으면 자동 소리 켜기(모바일 화면은 음소거 자동 재생). PIP·⛶ 는 영상 밖 줄로(다른 화면과 같게), 전체보기에서는 위쪽 PIP·⟳·✕.
- 12-25 2:05 아이폰 TD 1.0.62(64) (앱만) — 사용자 "설정 아이콘은?": 퍼가기 막힌 영상의 유튜브 화면 조작에 ⚙ (재생 속도 0.5~2x · 화질(movie_player.getAvailableQualityLevels / setPlaybackQualityRange) · 자막 켜기/끄기(toggleSubtitles)). 일반 영상은 유튜브 플레이어 자체 ⚙.
- 12-25 1:55 아이폰 TD 1.0.61(63) · PC 2.1.155(빌드만) — 사용자: 모드 바꾸면 영상이 멈춤·재생 두 번 눌러야, 브라우저 모드에서 챕터 누르면 처음으로, 퍼가기 막힌 영상은 진행 막대 엉망·다른 곳 아이콘 없음·한 번 터치에 멈춤. 고침: bmeta 의 info.duration 을 meta.duration('3:45' 글자)로 넣어 seek 계산이 NaN→0 이던 것(0 으로, Frame·Yw 에 get duration), 공식 플레이어는 load 의 autoplay 를 받아(_wantAuto) playerVars autoplay·준비되면 playVideo(준비 전 재생 요청이 버려지던 것). 유튜브 화면 조작 새로: 유튜브 조작 모두 숨기고 맨 위 투명 판(#__ywui)이 터치를 다 받음(페이지로 안 감 → 안 멈춤), TubeDeck 모양 ⏪10·▶·10⏩, 빨간 진행 막대(끌기), 시간, PIP·⛶, 전체보기는 ⟳·✕, 빈 곳 누르면 보이기/숨기기.
- 12-25 1:40 아이폰 TD 1.0.60(62) · PC 2.1.154(빌드만) — 사용자: "TubeDeck 모드 전체보기·PIP 아이콘도 일관성 있게 위치 이동, 브라우저 모드는 PIP 안 되나?". 아이폰만: 영상 밖 줄 오른쪽이 두 모드 모두 PIP · ⛶ · 모드 단추 (tdBar td-pip·td-fs, bmBar bm-pip), TubeDeck 모드 조작 줄의 PIP·⛶ 는 전체보기가 아닐 때 숨김. 브라우저 모드 PIP: 유튜브 iframe·유튜브 화면 안의 스크립트(AdBlock.scriptlet 의 window.__tdPip, postMessage {td:'pip'})가 webkitSetPresentationMode, 아이폰이 막으면(사용자 누름 아님) 영상 위 [작은 창(PIP)으로 보기] 5초. 유튜브 화면 위 단추에도 PIP. 실제로 되는지 확인 필요.
- 12-25 1:25 아이폰 TD 1.0.59(61) · PC 2.1.153(빌드만) — 사용자: "pl 을 찾을 수 없다고 에러", "퍼가기 관련 영상 위에는 아이콘 표시 못하나, 아래 칸에 넣은 게 모양도 이상". 고침: ytframe.js start() 의 playerVars 에서 pl.mode → this.pl.mode (1.0.57·1.0.58 은 공식 플레이어가 아예 안 열렸음!). 퍼가기 막힌 영상의 재생·진행 막대·⛶·⟳·✕ 는 유튜브 화면(YwOverlay pageJS) 위에 겹쳐 그림(#__ywui, 누르면 3초, 멈춤이면 보임), 단추는 {cmd} 로 앱 → window.__ywCmd(fs·x·rot), 전체보기 여부는 ywPost('full') → __yw.cmd('full'). 영상 밖 줄은 배경·선 없이 글자 + 오른쪽 모드 단추만.
- 12-25 1:15 아이폰 TD 1.0.58(60) · PC 2.1.152(빌드만) — 사용자: "브라우저 모드 변경 버튼이 재생 화면 안에서 보인다, TubeDeck 모드처럼 밖에. 괜찮은 아이콘 버튼으로. 줄에 다음·이전 안 보이게, 톱니바퀴 메뉴도". TubeDeck 모드: 조작 줄의 .b-bm 없앰 → Player.tdBar(영상 칸 밖 아래, watch.js 가 칸에 붙임, .pl.tdbOn 일 때 칸 높이 auto·.pl aspect 16/9) 에 [⇅ 브라우저] 아이콘 단추. 브라우저 모드 줄(bmBar)에서 이전/다음·⚙ 메뉴 뺌, [⇅ TubeDeck] 아이콘 단추(mdBtn). 그래서 브라우저 모드에는 반복·구간 반복·재생 정보·MineMusic 메뉴가 화면에 없음(단축키 R 등은 그대로).
- 12-25 1:05 아이폰 TD 1.0.57(59) · PC 2.1.151(빌드만) — 1.0.56 사용자: 퍼가기 막힌 영상은 재생되지만 조작 단추가 하나도 안 보임, 전체보기에서 재생 도구·돌리기·끝내기도 안 보임(유튜브 화면이 앱 화면 위에 덮여 ✕·⟳ 를 가림), 쇼츠가 겹쳐 보임(유튜브 조작 막대 + TubeDeck 쇼츠 단추). 고침: 아이폰 유튜브 화면일 때 TubeDeck 줄에 재생/멈춤·시간·진행 막대(bm-pp·bm-tm·bm-sk, Yw 상태로), 전체보기에서도 줄을 남기고 끝내기·돌리기(bm-x·bm-rot), 쇼츠·칸은 유튜브 조작 막대 끔(controls 0, iframe 누르기 안 받음)·TubeDeck 칸 조작 그대로(.pl.ytMode:not(.tile) 만 숨김).
- 12-25 0:45 아이폰 TD 1.0.56(58) · PC 2.1.150(빌드만) — 1.0.55 사용자 확인: ① 35OtDHwOBns '유튜브 화면을 여는 중' 뒤 검은 화면 → 원인: 웹이 자리(pos)를 open 보다 먼저 보내 앱이 버리고, 자리가 안 바뀌어 다시 안 보냄 → open 뒤에 자리, 앱도 마지막 자리 기억(lastPos). 메뉴 판단을 '.menu' 아무거나 → 열린 메뉴(openMenuEl)만. ② TubeDeck 줄이 영상 칸 안이라 영상이 작아짐 → 영상 보기 화면에서는 줄을 칸 밖 아래로(.wPlayerSlot:has(.pl.ytMode) 높이 auto, .pl container-type inline-size, ytHost aspect 16/9). ③ 전체 화면이 세로로 작게·그 상태에서 모드 바꾸기 안 됨 → 아이폰은 유튜브 fs:0, 줄에 ⛶ (앱이 가로로, IosFS withX), m.youtube 전체 화면 단추 숨김, 모드 바꿀 때 전체보기 먼저 끝냄. ④ 설정 브라우저 모드 스위치가 두 번 눌러야·번쩍·맨 위로 → 저장 전에 /api/settings 를 다시 읽어 되돌아가던 것, setPlayMode(val, quiet) 로 다시 읽지 않고 화면도 안 다시 그림(설정 잠금 줄은 bmDep 로 바로 바꿈).
- 12-25 아이폰 TD 1.0.55(57) · PC 2.1.149 (빌드만) — 사용자: "PC 는 잠시 접고 아이폰용", "두 모드를 어중간하게 같이 두지 말고 브라우저 모드에서는 TubeDeck 모드에서만 되는 기능을 모두 숨기자, 멀티뷰는 TubeDeck 기능", "TubeDeck 모드에서 중복·반복 요청으로 유튜브가 봇으로 오인하지 않게". PC 따라다니는 창이 youtube.com 페이지 전체를 보여 주는 문제 → PC 는 'TubeDeck 전용 Brave 프로필 + 조종' 제안만 하고 보류.
  - 모드는 앱 전체(setPlayMode, html.bm, bmCapable=S._bmCap(PC Brave·아이폰)·bmActive). 영상마다 바꾸던 forceDirect 없앰. [TubeDeck 모드](bmBar)·[브라우저 모드](.b-bm) 단추는 앱 전체를 바꾸고 보던 영상을 그 자리에서 다시. 브라우저 모드에서 재생 실패는 오류 + [TubeDeck 모드로 보기] (저절로 안 바꿈).
  - 숨김: 메뉴 항목 td:1 → bmFilter(popMenu), 왼쪽 메뉴 deck·offline(sideHidden), #/deck·#/offline 은 tdOnlyPage, CSS html.bm (.ofs·deck 단추들·미리보기·iosDeck), 미리보기(Preview.can)·/api/prep(카드·쇼츠) 안 함, 아이폰 카드 탭은 바로 보기. 플레이어 ⚙ 에서 멀티뷰 뺌, bmBar 에서 멀티뷰 단추 뺌.
  - 엔진 ytgate.go: player 요청 간격 1.5초·1분 10번, 미리 받기(asPrep)는 8초 안·1분 4번·봇 확인 20분 안이면 안 함, 봇 확인(ytNoteBot: 빠른 길·VR·yt-dlp), fastPlayer 같은 영상 묶기(fastPending), next(챕터) 기억 30분(chapGet/Put, 빠른 길 실패 뒤 VR 이 다시 묻지 않게), getResolved 실패 2분 기억(resErrAt), fresh=1 은 봇 확인 2분 안이면 막힌 기록을 안 지움, 보관본 재생 때 정보 받기는 미리 받기로.
  - 아이폰 앱 YouTubeView.swift: AdBlock(WKContentRuleList td-adblock-3: doubleclick·googlesyndication·googleadservices·/pagead/·/api/stats/ads·/ptracking·get_midroll·ad_break 막기, 광고 칸 css 숨김) + 모든 프레임 스크립트(유튜브 안에서만: JSON.parse·Response.json·ytInitialPlayerResponse 의 adPlacements·playerAds·adSlots 지움, 그래도 ad-showing 이면 음소거·끝으로·건너뛰기, 끝나면 소리 되돌림). 본 화면·유튜브 화면 둘 다. YwOverlay: 메시지 'yw' (open·pos·close·play·pause·seek·vol·rate), m.youtube.com/watch 를 본 WKWebView 의 하위 뷰(clip)로 자리에 맞춤(위 고정 막대 밑으로 잘라 냄), 영상만 꽉 차게 css, 0.25초마다 상태 → __ywState → YtFrame.Yw(이어 보기·다음 영상·구간 반복). 로그인 없이(구글이 앱 속 웹 로그인 막음).
  - 버그 고침: volHook 이 Proxy(this.v)로 원래 속성 함수를 불러 Illegal invocation → this.vr.
  - 시험: Playwright 로 아이폰 흉내(TDiOS·webkit 메시지 가로채기) — 모드 숨김, 메뉴, 유튜브 화면 메시지·상태·명령, 모드 바꾸기, #/deck 안내. 실제 아이폰: 광고가 막히는지, 공식 플레이어 iframe 이 127.0.0.1 에서 열리는지(152/153), m.youtube 화면이 영상만 보이는지 확인 필요.
- 12-24 PC 2.1.148 — 사용자: "브라우저 모드에서 TubeDeck 단추가 겹치고 유튜브 컨트롤이 숨어 화면 제어를 못 함 → 철저히 분리, 브라우저 모드가 기본, 따로 단추 하나, '기존 방식' 대신 'TubeDeck 모드'", "재생 화면의 메뉴·컨트롤은 모드별로, 브라우저 모드에서 안 되는 건 보여주지 말자", 퍼가기 막힌 영상(I-812uvOERk, oEmbed 401)은 "따라다니는 창"을 기본으로 (우회 X: 채널 설정이라 youtube.com 페이지를 직접 엶). 결정(질문): 모든 영상을 유튜브 창으로 하지 않고 평소엔 TubeDeck 안 공식 플레이어.
  - ytframe.js: playerVars controls 1·disablekb 0·fs 1, iframe 마우스 받음. 101/150 → onFail(why, code).
  - player.js: .bmBar (영상 아래 40px, 칸 30px: 이전/다음·bmT·유튜브 창·멀티뷰·⚙ TubeDeck 메뉴·[TubeDeck 모드]), ytMode/ywMode 에서 TubeDeck 겹침 요소(.ctrl·bigplay·mctr·shade·ttlBar·center·poster…) 숨김. 브라우저 모드 메뉴는 되는 것만(유튜브 창 앞으로·멀티뷰·반복·구간 반복·재생 정보·MineMusic). TubeDeck 모드는 조작 줄 .b-bm [브라우저 모드] 단추(그 영상을 TubeDeck 모드로 바꿨을 때만), 메뉴 항목 '유튜브 플레이어로 돌아가기' 없앰. 단축키로 부른 PIP·녹화·장면 저장·소리만 듣기는 bmOnly() 안내만 (저절로 바꾸지 않음). Player.noEmbed(id[,set]) localStorage td.noEmbed (500개). startYwin/ywOpen/stopYwin: .ywHost 자리를 150ms 마다 /api/ywin/pos, 1초마다 /api/ywin 상태(닫힘·떨어짐 문구), 메뉴·.modal.on 열리면 vis=false. stop() 에서 닫음. 멀티뷰 칸은 막힌 영상이면 TubeDeck 모드(/api/play).
  - browsermode.go: /api/bmeta 에 embed (oEmbed 200/401·403, 4초, 메모리 기억), /api/ywin(/open·/pos·/close·/front). ywin_windows.go: brave --app=youtube.com/watch?v=ID&t=Ns, 새 Chrome_WidgetWin_1 창 찾기(10초), GWLP_HWNDPARENT=TubeDeck 창(mainCB), 40ms 루프(스레드 PER_MONITOR_AWARE_V2, ClientToScreen+rect*dpr, SetWindowPos NOACTIVATE), 유튜브 창이 앞+왼쪽 단추 누른 채 4px 넘게 움직이면 떨어뜨림(owner 0), vis false 면 SW_HIDE, 창 없으면 10초 뒤 루프 끝. ywin_other.go 빈 함수. phone_cfg remoteDeny 에 /api/ywin*.
  - 사용법 [v2.1.147~148] 갱신. Playwright(가짜 YT): 조작 막대·메뉴·유튜브 창 요청·TubeDeck 모드 전환·150 오류 → 기억 확인. 실제 Windows 창 따라가기는 사용자 PC 에서 확인 필요.
- 12-24 PC 2.1.147 — 사용자: "PC 부터: 기존 것은 24시간 대신 옵션 on 이면 일반 브라우저처럼 로그인 처리(기본 on), 브라우저 모드를 하나 더 두고 on 이면 설정에서 할 수 없는 것은 잠그고, 기존 모드로 바꿔야 하는 기능은 메뉴에서 구분". 결정: 평소 Brave 프로필 · Brave 있으면 기본 켬 · 멀티뷰는 칸마다 공식 플레이어.
  · 로그인: settings loginSend(기본 true) → useLogin() = loginSendOn && loggedIn — 빠른 길(VISIONOS)·VR·yt-dlp(--cookies)·오프라인 저장 모두 처음부터 로그인(안 되면 로그인 없이 한 번). botLogin·botFirst(24시간)·botOnce·/api/botfirst·/api/play?login=1·영상 ⚙ '로그인 계정으로 다시 불러오기' 뺌. 꺼져 있고 막히면 오류 창에 [로그인 정보 함께 보내기 켜고 다시].
  · 브라우저 모드(tubedeck/browsermode.go): braveExe(Program Files·LOCALAPPDATA\BraveSoftware), settings browserMode(없으면 Brave 있을 때 켬), /api/lib·/api/settings 에 _brave·_bm 붙임(저장 안 함), openUI 가 _bm 이면 launchBraveWindow(--app, user-data-dir 없음=평소 프로필, Job 밖), /api/bmeta(next 만: 제목·채널·live·챕터 — 영상 주소를 묻지 않아 봇 확인 없음), /api/reopen(창 다시 열기). 화면 bmActive() = S._bm && navigator.brave(창이 진짜 Brave 일 때만).
  · web/ytframe.js: YtFrame.Frame — IFrame API(controls 0, iframe pointer-events none)를 <video> 처럼: Player.v 를 Proxy 로(this.vr 진짜 video, 엔진에는 vr), fr 이면 currentTime·paused·play()… 를 YT 로, 이벤트는 vr 에 흉내(dispatchEvent). 공식 플레이어 오류(101/150/152/153…)면 bmFail → toDirect(그 영상만 기존 방식). YtFrame.move = moveBefore(미니·멀티뷰로 옮겨도 iframe 이 다시 안 불림; watch.js show 는 innerHTML 전에 body 로 피신).
  · 영상 ⚙ 메뉴(브라우저 모드): 그대로(속도·자막 loadModule·반복·A-B·재생 정보) / '영상을 따로 받아 쓰는 기능'(MineMusic·구간 분석/AI) / '기존 방식으로 바꿔 여는 기능'(화질·소리만·녹화·장면 저장·PIP·이 영상 기존 방식). 기존 방식일 때 맨 위 '유튜브 플레이어로 돌아가기'. 설정: 브라우저 모드 줄(+창 다시 열기), 안 듣는 11줄 .bmOff.
  · 시험: 가짜 YT API(playwright + Chrome, navigator.brave 흉내)로 재생·이동·소리·속도·메뉴·미니 이동 뒤 같은 iframe·기존 방식 전환/되돌리기·설정 잠금·멀티뷰 2칸 확인. 실제 Brave(광고 차단·삽입 허용·로그인 쿠키) 는 사용자 PC 에서 확인 필요. 폰 저장소에는 아직 안 옮김(loginSend 도 PC 먼저).
- 주의: 처음 시험 한 번이 진짜 GitHub 에 시험 플러그인 echo 를 올렸다 뺌 (커밋 299cc82·da9cdb6 "MineMedia (vm)", plugins/ 에는 남은 것 없음). 그 뒤 테스트는 저장소를 바꿔 GitHub 에 가지 않음.
- 시험: pc_test.go TestPluginGitSync (로컬 bare 저장소로 두 PC: A 저장·올림 → B setup 으로 받음 → A 빼기 → B pull 로 빠짐, other.txt 는 안 받음). 다른 테스트는 저장소를 없는 경로로 바꿔 GitHub 에 가지 않게.

## 2026-12-20 23시 50분 PC 제어·관리자 작업·플러그인 (PC 2.1.126 · 트레이 1.6.0) — 사용자: "관리자 권한 필요한 거 외에 대부분 기능을 모두 … 한꺼번에", "프린터도", "관리자 권한이 필요하면 물어보시고", "플러그인 형태로 … 확장", "플러그인은 깃허브에 올려 두고 다른 PC 에 설치할 때 함께"
- MCP 도구 (mcp/pc.go·pc_settings.go·pc_windows.go·pc.ps1·plugin.go): pc_sound(PC 볼륨·음소거·장치·앱별·마이크, Core Audio·IPolicyConfig) · pc_display(화면 끄기·잠금·다크·밝기 WMI+DDC/CI·모니터 배치 SetDisplayConfig·해상도 20초 시험 뒤 keep·화면 보호기) ·
  pc_power(전원 계획·절전 시간·절전·최대 절전·다시 시작·끄기·로그아웃·N분 뒤·취소: 확인) · pc_network(와이파이 WinRT 켜고 끄기·목록·상태, 저장된 와이파이 netsh 연결·끊기, 비행기 모드, 핫스팟, VPN rasdial) · pc_bluetooth(켜고 끄기·기기·배터리, 소리 기기 연결·끊기 KS ONESHOT_RECONNECT 비공식) ·
  pc_window(창 목록·앞으로·최소·최대·반쪽·다른 모니터·닫기/강제 끝내기 확인·가상 화면 키) · pc_settings(알림·작업 표시줄 숨기기·바탕 화면 아이콘·자동 정렬·정렬 IFolderView2·숨김 파일·확장자·마우스 속도·왼손잡이·키 반복·고대비·돋보기·내레이터·시간대 tzutil·날짜 형식) ·
  pc_printer(목록·기본·공유 프린터 연결·인쇄(확인)·대기열·취소) · pc_apps(열린 앱·winget 찾기·설치/제거 새 콘솔 창(확인)·시작 프로그램 HKCU) · pc_files(폴더 정리 계획→확인→옮기기→되돌리기, 휴지통·비우기·임시 파일·디스크) · pc_info · pc_undo(바꾸기 전 값 pc-undo.json 40개).
- PowerShell 은 하나를 켜 두고(%LOCALAPPDATA%\MineMedia\pc-host-<해시>.ps1 -File, 표준 입력 줄마다 base64 JSON → "@@PC@@"+base64 대답), C# 은 처음 쓸 때 Add-Type. 콘솔 프로그램 출력은 OEM 코드 페이지 → 유니코드(oemString). '-Command -' 는 시험에서 멈춰서 안 씀.
- pc_admin: confirmed → 스크립트를 파일로, ShellExecuteEx runas 로 보이는 PowerShell 창 (UAC 는 사용자, '아니요'면 1223 → 알림), 결과 파일을 읽어 옴. reAdminDeny(백신·방화벽 끄기·UAC·계정·bcdedit·포맷·복원 지점 지우기 등)는 거절.
- 플러그인: %LOCALAPPDATA%\MineMedia\plugins\<id>(이 PC, 먼저) + 설치 폴더 plugins(저장소 plugins/ 를 설치 파일이 깔음, CI 가 installer/files/plugins 로 복사, 제거 시 지움). plugin.json{name,description,run(.ps1·.py·.js·.bat·.cmd·.exe),params,voice,voice_param,confirm,admin,timeout}. 인자 MINEMEDIA_ARGS(JSON 파일)+표준 입력, 결과 표준 출력.
  plugin_list·plugin_run(confirm/admin 이면 확인, admin 은 UAC)·plugin_save(확인, 옛 판은 _removed, reAdminDeny 검사, .ps1 은 BOM)·plugin_remove(이 PC 것은 _removed 로, 설치된 것은 _disabled.json 으로 이 PC 에서만 끔).
  다른 PC 에 깔리게 하려면 사용자가 원할 때 Claude 대화에서 그 폴더를 저장소 plugins/<id> 로 커밋 (비밀번호·개인 정보 넣지 않음).
- 트레이 음성(voicepc.go): MineMediaMCP.exe --pc-serve 를 켜 두고 {"tool","args"} 한 줄씩. 바로 처리: PC/컴퓨터 소리 N·키워·줄여·꺼, 음소거(해제), 화면 꺼, 잠가, 다크/라이트 모드, 밝기 N, 와이파이·블루투스·비행기 모드 켜/꺼, 다음/이전/N번/새 화면, 작업 보기, 바탕 화면 보여, PC 상태(읽어 줌), 아까대로(pc_undo).
  전원(컴퓨터 꺼·다시 시작·절전·로그아웃·N분 뒤 꺼) → "정말 …할까요? 네 또는 아니요" 를 읽고 바로 듣기 → 네(실행)/아니요(취소)/다른 말(보통 명령). 순서: 확인 대답 → 내 명령 → 플러그인 voice 말 → PC 명령 → 기본 명령 → Claude. 내 명령 할 일에 '플러그인 실행'.
  Claude(음성) 시스템 글: pc_*·plugin_* 사용, 확인이 필요한 일은 사용자 말이 바로 그 일이면 confirmed, 아니면 대답에서 묻기(--continue 로 이어 들음), pc_admin·plugin_save 는 먼저 묻고 다음 말에서.
- 시험: 작업 공간 pwsh 7 로 pc.ps1 구문·C# 3묶음(Audio·Disp·Desk) 컴파일·호스트 왕복, mcp pc_test.go(폴더 정리·되돌리기, 플러그인 저장·실행·빼기·설치된 것 끄기, 관리자 거절 목록), 트레이 voicepc_test.go(PC 말 19·아닌 말 8, 네/아니요). 실제 Windows 동작(Core Audio·WinRT·IFolderView2·KS·SendInput·SetDisplayConfig 등)은 PC 에서 하나씩 확인 필요.

## 2026-12-20 22시 편집 창 시험·켜기 겹침 (PC 2.1.125 · 트레이 1.5.2) — 사용자: "시험/켜기가 겹쳐 있는 것 같다 … 처음에 되었는데 탭 닫기 하고 나서 안 된다"
- 짐작한 원인: 단추 칸(120px)에 스위치+▶+✕ 가 겹쳐 ▶ 를 누르면 켜기 스위치가 눌려 명령이 꺼지고 '저장하지 않은 변경' → ▶ 가 '먼저 저장해 주세요'를 아래 '말로 시험' 칸에만 써서 안 보임. (시험은 기록에 안 남아 확인은 못 함)
- 고침: 켜기를 따로 칸으로, '▶ 시험' 단추. ▶ 는 저장하지 않은 그 줄 그대로 POST /api/voice/runcmd {cmd, cap}(검사 후 runMyCmd, * 자리는 "고양이", 키·글자는 3초 뒤) → 결과를 그 줄 대상 칸 아래에(키·글자는 3·2·1 안내). 편집 창 시험·말로 시험을 트레이 기록에 남김.

## 2026-12-20 21시 45분 트레이 마이크 소리 막대 (PC 2.1.124 · 트레이 1.5.1) — 사용자: "현재 마이크 입력이 되고 있는지 확인" → "볼 수 있게 해 줘"
- 사용자 PC 기록: 21:27 "마이나 오늘 뉴스 알려줘" → 1년 토큰으로 Claude 16초 대답·8523 읽음 (토큰 동작 확인).
- micLevelPut(이름 듣기·명령 듣기 조각마다, log 눈금 60~3800) → 트레이 창 '음성 명령' 글 옆 막대(초록, 거의 꽉 차면 빨강, 1초 넘게 조각이 없으면 빈 막대). 트레이 창이 열려 있는 동안 타이머 2(100ms)로 다시 그림.

## 2026-12-20 21시 30분 마이크 같이 쓰기·Claude 1년 토큰·트레이 줄 (PC 2.1.123 · 트레이 1.5.0) — 사용자: "로그인은 매번 해 줘야 하나? … 음성명령 Ctrl Alt J … 글자가 모두 표시되지 못하고 … 마이크를 같이 쓸지 쓰지 않을지 스위치"
- 트레이 창: '음성 명령' 줄을 두 줄(이름 / 단축키 · “마인아”)로, 그 아래 '다른 앱과 마이크 같이 쓰기' 스위치(음성 명령이 켜져 있을 때만, 끄면 '쉬는 중: Zoom 이(가) 마이크를 씀'). voice.json "mic_share"(기본 끔), 편집 창에도.
- micOtherUser(): HKCU\Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone(\NonPackaged)\<앱> 의 LastUsedTimeStart≠0·LastUsedTimeStop=0 = 지금 씀 (MineMedia 는 뺌). wakeManager 2초마다 → 쓰는 앱이 있으면 이름 듣기를 닫고, 끝나면 다시. 단축키 명령은 그대로 됨.
- Claude 1년 토큰: 'claude setup-token' 의 sk-ant-oat01-… 를 편집 창 설정에 넣으면 DPAPI(CryptProtectData, 이 사용자만)로 %LOCALAPPDATA%\MineMediaTray\claude-token.bin, claude 부를 때 CLAUDE_CODE_OAUTH_TOKEN. POST /api/voice/token(빈 값 = 지움). 평소 /login 은 저절로 갱신되지만 이번처럼 만료될 수 있음.
- Claude 시스템 글: 영어 이름·낱말은 한글 발음으로 (8523 은 한국어로만 학습해 영어 문장은 알 수 없는 소리, 짧은 영어 낱말은 어색하게 읽음).

## 2026-12-20 21시 15분 영어 오류를 8523 이 읽음 (PC 2.1.122 · 트레이 1.4.1) — 사용자: "이상한 언어로 먼저 들려주고 한국어로 답한다 … 다른 걸 물어보면 이상한 언어로 답하면서 인증 실패"
- 사용자 PC 기록: 이름 듣기는 잘 됨("마이나 내일 날씨 알려줘" → 처리). Claude Code 는 설치돼 있으나 "Failed to authenticate: OAuth session expired and could not be refreshed" (is_error, exit 1) → "Claude: …" 영어 그대로 보이고 8523(한국어 학습)이 읽어 알 수 없는 말. 앞 질문 오류를 19초 걸려 만든 뒤 다음 날씨와 이어 들려서 "먼저 이상한 말 → 한국어".
- 고침: claudeAuthErr(authenticate·oauth·login·api key·401…) → "Claude Code 로그인이 필요해요 (명령 프롬프트에서 claude 를 실행하고 /login)". 그 밖의 Claude 오류는 "Claude 가 대답하지 못했어요 (…)". mostlyKorean(한글 40% 넘음) 아니면 목소리로 읽지 않음(작은 창만). 사용자가 Claude Code 다시 로그인해야 함.

## 2026-12-20 21시 10분 이름 불러 깨우기 (PC 2.1.121 · 트레이 1.4.0) — 사용자: "음성인식으로 이름을 부르면 시작하기로 했잖아?"
- wake.go: wakeManager(2초마다 설정 확인) → wakeListen: micStream(마이크 계속, 0.1초) → wakeSeg(잡음 바닥 따라감, ×3·400 넘는 0.2초부터 말, 0.5초 조용하면 끝, 앞 0.3초 포함, 0.4초 미만·6초 넘는 것(음악) 버림) → voiceASRq(quiet: 도우미 기록에 안 남김) → wakeMatch: 자모(첫소리 ㅇ 뺌)로 앞부분과 이름의 편집 거리 ≤1("마인아"="마이나"="마인 아", "야/헤이" 앞말 허용).
  이름 뒤에 말이 있으면 voiceStartText(바로 처리), 이름만이면 SystemAsterisk 띵(동기) 뒤 voiceToggle(명령 듣기). 명령 듣는 중·생각 중·대답 읽는 동안과 끝난 뒤 0.7초는 쉼(스피커 소리). 앞 덩어리 받아 적는 중이면 다음 덩어리 버림.
- 설정: voice.json "wake"(기본 켬) · "wake_name"(기본 "마인아"), 편집 창 설정 칸, 트레이 창 '음성 명령 · 단축키 · “마인아”'. 음성 명령(트레이 스위치)을 끄면 이름 듣기도 꺼짐.
- AI 도우미: GET /voice/hold?warm=1 (1분마다: 30분 뒤 저절로 끝나지 않게, whisper@live 를 올려 둠·5분 내림 막음). /voice/asr?quiet=1.
- 시험: wake_test.go(이름 맞추기 9·아닌 말 6·다른 이름, 말 덩어리 나누기: 말·짧은 소리·9초 음악·음악 뒤 말). 실제 마이크·잘못 깨어남·그래픽카드 부담은 PC 에서 확인 (방에서 말이 많으면 덩어리마다 Whisper 0.3초쯤).

## 2026-12-20 21시 음성 명령 '내 명령' 편집 창 + 2단계 Claude (PC 2.1.120 · 트레이 1.3.0) — 사용자: "내 명령 목록을 편집할 수 있게 단순 텍스트 창이 아닌 입력 모드를 하나 만들어 주고 2단계도 하자"
- 내 명령(voicecmd.go): voice.json "commands" [{say[], do, target, off}], do = open·web({}=말, 주소 이스케이프)·keys(SendInput, "Ctrl+W", ", " 로 여러 번)·type(KEYEVENTF_UNICODE)·music·claude. say 의 * = 아무 말(정규식, 빈칸 느슨, 뒤 '해 줘·줘·요' 등 허용, 을/를 뗌). * 없는 말 먼저. 내 명령이 기본 명령보다 먼저.
  처음 한 번(voiceCmdsInit, "seeded"): 예전 aliases → open 명령으로 옮기고 브라우저 명령 씨앗(네이버/구글/유튜브에서 * 찾아, * 검색해, 탭 닫아 Ctrl+W, 새 탭, 뒤로 Alt+Left, 앞으로, 새로 고침 F5, 아래로/내려 PageDown, 위로/올려 PageUp, 맨 위로/아래로, * 입력해, 엔터). 창 닫기(Alt+F4)는 일부러 안 넣음.
- 편집 창(voiceedit.go·voiceedit.html, go:embed): 트레이 HTTP /voice/edit 를 Edge --app 창으로(없으면 기본 브라우저). 표(부르는 말·할 일·대상·켜기·▶시험·✕), 열기 대상은 시작 메뉴 앱 목록(datalist, shell:AppsFolder), 키는 눌러서 정하기, 설정(단축키 눌러 정하기·날씨 지역·목소리·대답 읽기·Claude 켜기·허락 범위), 말로 시험(글 → voiceDo, 키·글자는 3초 뒤), 🎤 마이크. 트레이 창 단추 '내 명령…'.
  보호: /api/voice/* 는 X-Voice-Token(트레이 켤 때 만든 열쇠, 주소 # 뒤에만) + Host 127.0.0.1:37890 확인 (다른 웹페이지가 명령을 바꿔 프로그램을 실행시키지 못하게).
- 2단계(voiceclaude.go): 기본·내 명령에 없거나 '열기'에서 못 찾으면 claude -p "<말>" --output-format json --append-system-prompt(받아 적기 오류 짐작, night_ok 써도 됨, 지우기·결제·메시지 보내기는 하지 말고 말로, 대답 1~3문장 말투·마크다운 없이) --allowedTools mcp__minemedia,WebSearch,WebFetch,Read,Glob,Grep(full 이면 +Bash,Write,Edit) --mcp-config(MineMediaMCP.exe). 5분 안이면 --continue. 4분 제한, 작은 창 누르면 취소. 일하는 폴더 %LOCALAPPDATA%\MineMediaTray\claude. claude 찾기: PATH → ~/.local/bin/claude.exe → %APPDATA%\npm\claude.cmd. 없으면/로그인 안 됐으면 알려 줌.
- 작은 창: 'Claude 에게 묻는 중… · 누르면 취소', 긴 대답은 넓게 여러 줄, 글 길이만큼 오래 보임(최대 40초). 취소했으면 읽지 않음.
- 시험: voicecmd_test.go(말 맞추기 11·안 맞아야 할 6, 키, 편집 API 열쇠·Host·저장·잘못된 키), voiceclaude_test.go(가짜 claude 로 인자·이어 묻기). 실제 Claude Code·편집 창 모습은 PC 에서 확인.

## 2026-12-20 20시 40분 음성 명령 대답 읽기·날씨 (PC 2.1.119 · 트레이 1.2.3) — 사용자: 목소리 비교(D:\Work\목소리 비교) 뒤 "8523이 좋다"
- 실제 PC: 8523 받기 841MB 1분 남짓, tts@8523 올리기 7.8초, GPT 덮어쓰기 426개 맞음·남음 0 (빠짐 372 는 gpt_inference 등 같은 무게를 가리키는 이름).
- voiceSpeak: AI 도우미 /voice/say {text, voice(voice.json "voice", 기본 "8523 학습")} → wav → PlaySoundW(동기, 하나씩). 읽는 것은 날씨·오류·못 알아들음만(음악 틀기·창 열기는 그 자체가 대답). voice.json "speak": false 면 안 읽음.
- 날씨(weather.go): "오늘/내일/모레 (지역) 날씨" → 네이버 검색 '(지역) (내일) 날씨' 를 브라우저로 + Open-Meteo(지오코딩: 큰 도시 표 → geocoding-api 한국 우선, 예보 current·daily 3일) 로 "서울은 지금 영하 3도, 맑아요. 오늘 최고 2도, 최저 영하 6도, 비 올 확률은 10퍼센트예요." 지역은 말한 곳 → voice.json "region", 없으면 브라우저만(위치를 짐작하지 않음). 조사 은/는 받침으로.
- 시험: wxlive_test.go(가짜 서버로 문장 3가지), voice_test.go 날씨 말 3가지. 작업 공간에서 open-meteo 는 막힘 → 실제 받기는 PC 에서 확인.

## 2026-12-20 20시 반 8523 목소리를 mine-data 에서 받아 쓰기 (PC 2.1.118) — 사용자: "기본 목소리를 8523 목소리로 하자"
- 사용자 PC AI 폴더 voices 가 비어 있었음(12-19 등록했던 것이 없음). → AI 도우미(live.py)가 GitHub namynez/mine-data(공개, raw.githubusercontent.com)의 voices.json 목록에서 받음: voice_fetch(id) — 조각마다 sha256 확인(있는 조각은 건너뜀, VOICES/.dl_<id>), 합친 뒤 전체 sha256, VOICES/<이름>.pth·.wav(ref)·.json{checkpoint, format:"gpt16"}.
- 받는 때: 일감 {"kind":"voice","args":{"action":"fetch","id":"8523"}} (진행 표시), 또는 tts_say 에 목록에 있는 목소리 이름을 주면 저절로(일감 없이 기다림). voice_list 에 fetchable.
- load_tts_ft(ckpt, "gpt16"): 기본 XTTS(load_tts) 를 올리고 gpt.load_state_dict(fp16→float, strict=False). gpt16.pth 키는 GPT 모듈 기준(conditioning_encoder·conditioning_perceiver·gpt.h…·mel_head·text_head 등, part01 머리에서 확인). 실제 로드·소리는 PC 에서 확인 필요.
- POST /voice/say {text, voice} → {path} (트레이 대답 읽기용, 일감 줄 안 거침). 트레이 쪽 읽어 주기·날씨는 아직.
- 시험: 가짜 목록(로컬 서버)으로 받기·합치기·sha·json, FAKE 로 /voice/say.

## 2026-12-20 20시 10분 단축키가 비어 있는 것을 차례로 (PC 2.1.117 · 트레이 1.2.2) — 사용자: "동작 안 하는데?"
- 사용자 PC 트레이 기록: "Ctrl+Alt+M 를 걸지 못함: Hot key is already registered" (다른 프로그램이 씀, 무엇인지는 모름).
- voice.json 에 hotkey 를 따로 정하지 않았으면 Ctrl+Alt+M → Ctrl+Alt+J → Ctrl+Alt+K → Ctrl+Alt+F9 → Ctrl+Shift+F9 → Ctrl+Alt+F12 → Pause 중 처음 걸리는 것, 기본이 막혔으면 정한 키를 알림으로. 사용자가 정한 키는 그것만(안 되면 알림). 트레이 창에 지금 걸린 키가 보임.

## 2026-12-20 20시 음성 명령 단축키 바꿈 (PC 2.1.116 · 트레이 1.2.1) — 사용자: "Ctrl+Alt+Space 는 클로드가 실행되는데?"
- Claude 데스크톱 앱의 빠른 실행 단축키와 겹침 → 기본 Ctrl+Alt+M. voice.json "hotkey"(Ctrl·Alt·Shift·Win + 글자·숫자·F1~F24·Space·Pause 등, 꾸밈키 없는 글자는 안 됨)로 바꿀 수 있고, 저장하면 3초 안에 다시 걸림(voiceCfgWatch). 못 걸면 단축키 이름과 함께 한 번 알림.

## 2026-12-20 19시 반 음성 명령 1단계 (PC 2.1.115 · 트레이 1.2.0) — 사용자: "윈도우 시작할 때 실행해서 사용자 요청을 기다리다가 … 어떤 프로그램을 실행해 줘 또는 어떤 음악 들려줘 … claude 실행해서 요청사항 전달" → "해보자"
- 정한 방향: 정해진 명령은 PC 가 바로(Claude 없이, 사용량 없음), 모르는 말만 2단계에서 Claude Code(`claude -p`, MineMedia MCP 연결)로. 부르는 이름(openWakeWord 등)도 2단계. 1단계는 단축키.
- 트레이 voice.go: Ctrl+Alt+Space(RegisterHotKey, 트레이 창 '음성 명령' 켜고 끄기, 기본 켬) → winmm waveIn 16kHz 모노(voice_windows.go micListen: 0.1초마다 크기, 잡음 바닥×3·350 넘으면 말, 0.9초 조용하면 끝, 다시 누르면 바로 끝, 7초 말 없음·15초 최대) → AI 도우미 POST /voice/asr (live.py voice_asr: 날 PCM → asr_live(ko), 일감 줄을 거치지 않음, 옛 판 도우미면 404 → /quit 후 다시 켬) → parseVoice.
- 명령: 다음/이전 곡·멈춰·다시 틀어·소리 키워/줄여·볼륨 N / "○○ 틀어 줘"(가수 이름과 같으면 /api/artist 인기곡, 아니면 /api/search 곡들) · 차트(top100) · "○○ 리스트 틀어 줘"(/api/lists 이름) — MineMusic 은 /api/mcp/ui/call(load·player), 꺼져 있으면 --mcp 로 켜고 open:true. 밤 확인 없음(사용자가 직접 말함).
  "○○ 열어/켜/실행해 줘": 내 이름표(%LOCALAPPDATA%\MineMediaTray\voice.json aliases, 트레이 '이름 정하기…'가 메모장으로 엶) → MineMedia 앱 → 기본 이름(메모장·계산기·탐색기·설정·다운로드 폴더·크롬·엑셀·한글 등, ShellExecute) → 시작 메뉴(PowerShell Get-StartApps, 10분 캐시, shell:AppsFolder\AppID).
- 작은 창(voice_ui.go): 화면 아래 가운데, 듣는 중(크기 막대)·알아듣는 중(3초 넘으면 '처음엔 모델 준비')·결과 4초. 누르면 취소/닫기.
- 고친 것: 트레이 saveCfg 가 stay 만 저장해 '작은 창으로 보기' 끔이 다시 켜면 풀리던 것. aiEnsureUp 동시에 두 번 켜지 않게.
- 시험: voice_test.go(말 → 명령 30가지), 도우미 FAKE 로 /voice/asr. 실제 마이크·Whisper 한국어 인식·명령 정확도는 PC 에서 확인 필요.

## 2026-12-20 17시 반 영상 곡이 저장돼 있는데 '저장 중' (PC 2.1.114 · MM 안드로이드 1.0.76 · 아이폰 1.0.54)
- offlineStatus 가 검색 기록(cachedResolve)만 봐서, 검색 기록이 없는 영상 곡(Vid)은 저장돼 있어도 ready 가 아님 → 보관 작업 중 'busy', 리스트 머리 'n/m (저장 중…)', 보관 작업이 돌 때마다 다시 처리. Vid 면 findAudioFile(Vid) 로 바로 ready.

## 2026-12-20 17시 반 찾은 곡 제목을 재생 창에 (모든 기기) — 사용자: "곡 정보가 찾아진 것은 재생 창에 제목이 보이도록"
- TubeDeck player.js: 제목 받아 오기(segPoll) 횟수 _segRe 가 영상마다 새로 세지 않고 40번(약 20분)에서 끝 → 영상마다 0, 500번(약 4시간). 이미 나눈 영상을 열 때도(segPeek, done·제목 없는 곡 있음) 받아 오기 시작. 재생 창 제목(.chapName)은 구간 제목을 씀.
- MineMusic: refreshTitles 끝에 syncLyrics(true) → 멈춰 있거나 목록 길이가 바뀌어도 지금 곡 제목으로.

## 2026-12-20 17시 곡 정보 다시 찾기 손봄 (PC 2.1.112) — 사용자: "보이기도 하다가 하나를 찾으면 다시 선택이 안 된다 … 왜 처음 찾을 때 반복적으로 시도해서 찾기를 안 하는지 … '곡 정보 다시 찾기'로 표시 … 개별 곡 다시 찾기를 누르면 그것부터 처리하고 다음 하던 거 계속"
- 단추 사라짐: refreshTitles 가 제목을 제자리에서 다시 쓸 때 줄을 비워 .reSid 가 없어졌음 → addSidRetry(p, s, i) 를 처음 그릴 때와 다시 쓸 때 모두. 머리줄 .gapRedo 도 남김. 글은 '곡 정보 다시 찾기', 누르면 '찾는 중…'.
- 먼저 처리: sid.prio([]{id,t}). songIDRetry 가 prio 에 넣고, 하던 영상이 아니면 줄 맨 앞. sidRun 은 곡마다 prio 를 먼저 꺼냄, 다른 영상의 prio 가 있으면 errSidYield 로 넘기고 워커가 그 영상 다음에 이어서. 멈추면 prio 도 비움.
- 여러 번 시도(sidListenFind): 저절로는 35·70% → sidRetrySpots[0] → [1] 세 번(묶음마다 그 묶음만·모두 합쳐 찾아봄, 찾으면 그만). 사용자가 고른 곡은 누를 때마다 다른 묶음부터 두 번.
- 맞추기: 들은 군데 중 세 군데 넘으면 절반 넘게만 맞으면 됨(전에는 모두 → 간주·잘못 들은 한 군데가 맞는 곡을 버림). Whisper 가 지어내는 말(자막·구독·시청해 주셔서·광고·뉴스 등)은 뺌. 못 찾으면 '… 못 찾음' 기록.

## 2026-12-20 16시 반 다시 찾기 때마다 다른 곳 (PC 2.1.111) — 사용자: "다시 찾고 나면 다시 찾기가 안 되나?"
- 다시 찾은 뒤에도 단추는 다시 나옴(제목 없음·AI 제목). 누를 때마다 sidRetrySpots 네 벌(20·50·82 / 12·42·62 / 28·56·90 / 8·46·76%)을 돌아가며 들음(sid.retryN, 엔진을 다시 켜면 처음부터).
- Q6hquTF1BlM 36번(2:10:49)은 '모르시나요' — 2.1.109 에서 커버 판과 비겨 버려진 것(2.1.110 에서 고침).

## 2026-12-20 16시 반 AI 곡 이름 맞추기 고침 (PC 2.1.110) — 사용자: "곡4 로 나오거나 곡정보없음 항목은 다시 찾고 싶은 곡으로 선택해서 찾기가 안 된다. 그리고 계속 찾아지지 않는데 가사가 정확하게 계속 나오고 있는데도"
- PC 기록: '1·2등이 비슷함 모르시나요 0.92 / 모르시나요 (Cover Ver.) 0.92' 처럼 같은 노래의 다른 판이 서로 비겨서 버림. → songBaseKey(괄호 속을 뺀 norm)로 한 후보로 합침(괄호 없는 제목·멜론 곡을 대표로).
- 설명란의 '제목 – 가수' 줄(번호 없어도, descSongs)을 후보로 넣고 음악 칸처럼 +0.1.
- 후보가 하나도 없으면 '후보 없음 (들은 말: …)' 기록.
- [다시 찾기] 단추: 제목 없는 줄 모두('곡 N' 포함) + AI 제목.
- 기록에 16:22~16:25 '사용자가 멈춤'이 여러 번 (멈추기 단추·설정·TubeDeck 메뉴 중 하나를 누른 것).

## 2026-12-20 16시 AI 곡 이름: 처음 못 찾으면 다른 곳 더 (PC 2.1.109) — 사용자: "처음부터 못찾으면 다른 곳을 골라 찾는 것도 추가해줘"
- sidRun: 35%·70% 로 못 찾으면(곡 70초 넘을 때) 20%·50%·82% 를 더 들어 다섯 군데로 identifySong. 사용자가 고른 다시 찾기는 처음부터 그 세 군데.

## 2026-12-20 16시 AI 곡 이름 한 곡만 다시 찾기 (PC 2.1.108, 폰은 다음 폰 판 때 kpopplayer 같이) — 사용자: "ai로 곡 이름찾기를 하면 못 찾는 곡도 있는데 그 곡을 선택하고 다시 찾기를 할 수 있었으면"
- 엔진 POST /api/songid/retry?id=&t=: 그 곡(markAt)의 확인 표시를 지우고(AI 제목이면 제목도, 설명란·댓글 제목은 거절) sid.retry["id@t"] 에 표시 → songIDStartUser(꺼 둔 것도 풂). sidRun 은 그 곡이면 35%·70% 대신 20%·50%·82% 세 군데를 들음. songIDStart 는 지금 그 영상을 하는 중이어도 줄에 넣음(끝나고 다시).
- 화면: 가사 칸 곡 목록에서 '곡 정보 없음'·AI 제목 줄에 마우스를 올리면 [다시 찾기](.reSid).

## 2026-12-20 16시 영상 곡 저장 표시 (PC 2.1.107 · MM 안드로이드 1.0.74 · 아이폰 1.0.52) — 사용자: "검색에서 찾은 곡과 구간분석 중이거나 구간분석이 들어간 음원은 저장완료나 임시저장 아이콘이 표시가 안 되는 건가?"
- 원인: 화면 ocFetch 가 /api/offstate 에 제목·가수만 보내 엔진이 cachedResolve(제목 검색 캐시)로만 찾음 → 유튜브 영상 곡(주소 검색·TubeDeck·영상 전체)은 받은 소리와 짝이 안 맞음. 고침: vid·from·to 도 보내고 엔진은 vid 가 있으면 findAudioFile(vid) 로 바로 (리스트에 있으면 keep, 아니면 temp).
- 받는 중(아직 다 안 받음)에는 표시 없음, 다 받으면 30초 안에 표시.

## 2026-12-20 15시 폰 긴 영상 분석이 중간에 멈춤 (PC 2.1.106 · 안드로이드 TD 1.5.28·MM 1.0.73 · 아이폰 TD 1.0.44·MM 1.0.51) — 사용자: Q6hquTF1BlM(5시간) "피시는 81곡, 아이폰은 100곡 … 안드로이드는 26곡 앞쪽 1시간 30분대까지만 찾고 포기한 것 같다. 사이사이 구간을 잘못 찾는 것보다 하다가 그만둔 게 좀 더 문제"
- 원인: GapLevels.java 20분 고정 제한 + MineMusic 화면 20분 제한(1200000) → 음악 특징까지 재느라 느린 안드로이드가 20분을 넘김. 그리고 그만둘 때 그때까지 잰 앞부분으로 '다 찾음'을 저장해 버림.
- 고침: GapLevels 는 3분 넘게 하나도 못 풀 때만(최대 3시간) 그만. 화면(MineMusic 안드로이드·아이폰 MMNative.gapLevels, TubeDeck segMeasure)은 5분어치를 받을 때마다 시계를 다시(10분 소식 없으면 그만). 끝까지 못 풀면 확정 안 함(MineMusic: 알림 '…까지만 찾았어요 · 다음에 틀 때 다시', TubeDeck: fail).
- 엔진: /api/silence/levels 에 want(영상 길이) → 잰 길이가 1분 넘게 짧으면 임시로만. TubeDeck /api/segments/levels 도 job.dur 과 비교해 error. 폰 /api/silence: 예전에 끝까지 못 잰 채 저장된 것(sil.json Dur < want-60)은 다시 잼.
- PC 81곡·아이폰 100곡 차이: 아이폰은 이 판 전까지 v3(크기만)였거나 특징 계산이 다를 수 있음 — 확인 필요.

## 2026-12-20 14시 구간 다시 찾기 = 처음부터 (PC 2.1.105 · 안드로이드 TD 1.5.27·MM 1.0.72 · 아이폰 TD 1.0.43·MM 1.0.50) — 사용자: "방식은 같지만 중간에 중단된 경우도 있는 것 같아서 처음부터 새로 찾기를 하려는 거야", "마인뮤직도 가사칸 곡 목록 위쪽 줄과 리스트의 점3개 메뉴에도"
- 엔진 force(PC): gapForgetAnalysis(sil·.lv·.ft·다 찾음 지움) → silencePoints 가 소리를 다시 풂 → 소리 길이가 영상보다 30초 넘게 짧으면(받다 끊김) audioForget(받아 둔 소리 지움, 받는 중이면 안 함) 후 다시 받아서 한 번 더. gapMarksFresh. 폰 force: gapForgetAnalysis 후 need levels(앱이 다시 잼). TubeDeck 폰 force: seg/<id>.m4a·.ft 지우고 다시 받음.
- MineMusic: 곡 ⋯ 메뉴 '곡 구간 다시 찾기 (처음부터)'(영상 전체 곡, 6분 넘거나 구간 있음) → regapSong: 듣는 곡이면 loadGaps(force), 아니면 PC 는 /api/silence?force=1 을 뒤에서, 폰은 localStorage mm.regap 에 걸어 두고 그 곡을 틀 때 force. 가사 칸 곡 목록 머리줄 [구간 다시 찾기](2.1.104)도 같은 force.

## 2026-12-20 14시 이전 단추·구간 다시 찾기 (PC 2.1.104 · 안드로이드 TD 1.5.26·MM 1.0.71 · 아이폰 TD 1.0.42·MM 1.0.49) — 사용자: "다음곡 이전곡이 있는데도 컨트롤이 비활성화 되어 있다. 그리고 구간분석 다시하기도 있었으면"
- TubeDeck updPrev: 이전 영상이 없으면 이전 단추를 흐리게('dis') 하던 것에 구간·챕터(stepMarks ≥2)도 '있음'으로. 구간이 바뀔 때도 updPrev.
- 다시 찾기: TubeDeck 메뉴 '구간 다시 찾기 · 처음부터 다시/새 방식으로'(구간이 있을 때 늘) → POST /api/segments?force=1 → PC 는 MineMusic /api/silence?force=1, 폰은 다시 받기. MineMusic 곡 목록 머리줄 [구간 다시 찾기](.gapRedo, loadGaps(s,res,t,true)).
  - 엔진 force: sil.json·다 찾음 표시 지우고 analyzeMarksForce(stale 처럼, gapMarksFresh 로 새 경계에 안 붙는 예전 곡은 버림). PC 는 남긴 .lv·.ft 로 빨리, 폰은 .ft 도 지워 앱이 다시 잼.

## 2026-12-20 13시 폰도 곡 사이 찾기 v4 (PC 2.1.103 · 안드로이드 TD 1.5.25·MM 1.0.70 · 아이폰 TD 1.0.41·MM 1.0.48) — 사용자: "같은 방식으로 맞추자"
- 앱이 소리를 풀어 크기를 잴 때 음악 특징도 같이 재서 엔진이 알려 준 파일(seg/<id>.ft, PC 와 같은 36바이트 형식)로 남김 → 엔진 마지막 계산(/api/silence/levels · TubeDeck /api/segments/levels)이 loadFeat 로 findSongGapsM (V 4). 임시(partial) 구간은 크기만.
  - 안드로이드: MusicFeat.java (mmandroid·tdandroid 같은 것, 원래 표본률을 정수배로 평균내 약 8kHz → 4096 FFT 0.5초마다), GapLevels.levels(src, cb, ftOut) 가 표본마다 mono 를 넣음, 다리 gapLevels2(path, k, ft).
  - 아이폰: MusicFeat.swift (ios-minemusic·ios-tubedeck 같은 것), MineMusic NativeAudio gapLevels(id,k,ft)·gapFile(ft:), JS MMNative.gapLevels(id, onPart, ft). TubeDeck WebScreen gapLevels(path,k,ft), JS td 'gapLevels' a:[path,k,ft].
  - 엔진이 ft 를 알려 줌: /api/silence 의 need:levels 응답과 /api/silence/src 에 "ft". TubeDeck 은 path 의 .m4a → .ft.
  - 자바 MusicFeat 를 리눅스에서 실제 소리(44.1kHz)로 돌려 Go 와 비교(javaft_test.go): 곡 75 vs 75, 경계 74개 같음. (스위프트는 여기서 돌려 볼 수 없음, 같은 계산)
- 공용 코드: kpopplayer/silence.go(findSongGaps…musicCut)·music.go → tubedeck/gaps_shared.go·music.go 는 python3 tools/sync_gaps.py 로 복사(고치지 말 것).
- 폰이 크기만 잰 예전 결과(V 3)는 저절로 다시 재지 않음(새 분석부터 v4, PC 와 동기화하면 PC v4 가 이김).
- 폰 저장소에 kpopplayer 도 이번에 옮김 (2.1.99~ 의 AI 표시 등은 PC 에서만 켜짐).

## 2026-12-20 13시 챕터가 앞쪽만: 마지막 챕터부터 (PC 2.1.102 · 폰 TD 1.5.24·1.0.40) — 사용자: "마지막 챕터부터 하는게 맞나? 아니면 그이후가 맞나? 잘 판단해봐"
- 판단: 마지막 챕터 시작은 진짜 곡 시작이지만 그 곡이 어디서 끝나는지 모르므로 분석은 마지막 챕터 시작부터. 그 앞 챕터들은 그대로 믿고 그 안은 더 자르지 않음.
- buildMarksOpt: trackSrc.chap(유튜브 챕터에서 온 시간표)이면 분석 경계 중 마지막 챕터 시작+20초 뒤 것만 씀 (앞은 챕터 시각·제목). TubeDeck segApply 도 chFull() 아니면 챕터 + (마지막 챕터+20초 뒤의 분석 경계).

## 2026-12-20 13시 곡 사이 찾기 v4 = 소리 + 음악 내용 (PC 2.1.101) · 챕터가 앞쪽만인 영상 (PC·폰 TD 1.5.23·1.0.39)
- 사용자: "소리만으로 구분하기에는 한계 … 음악의 내용이 달라지는 것도 확인해서 나눌 수 있을까?" → PC 먼저.
- kpopplayer/music.go: analyzeAudio(ffmpeg 8kHz 한 번) → 0.1초 dB + 0.5초마다 FFT 4096 → 조성(65~2000Hz 12음 분포)·음색(100~3800Hz mel 24띠 log). seg/<id>.ft(36바이트/0.5초)로 남김. musicNovOf: 앞 20초 vs 뒤 20초 평균 차이 nc(조성 1-cos)·nm(음색 표준화 거리), 조용한 칸은 뺌. repeat(t): 뒤 20초 조성이 앞 200초 안 어디와 (12키 돌려도) 가장 비슷한 정도.
- 실제 두 발라드 모음(소리 파일을 PC 에서 받아 시험): 확실한 경계 nc 중앙 0.51·nm 0.82, 곡 가운데 nc 0.11·nm 0.30. 반복은 경계 0.95·곡 가운데 0.98.
- findSongGapsM(db, step, mv) (mv nil = v3 그대로, 폰): 3b 약한 쉼이라도 strong(조성 ≥0.4 또는 합 nc/0.5+nm/0.8 ≥2.0, 그리고 반복 <0.975)이면 지킴 / 4 짧은 곡은 한쪽만 strong 이면 다른 쪽을 뺌 / 5 긴 곡은 musicCut(합 ≥2.0, ±3초 안 0.5초 평균이 곡 크기-8dB 보다 작고 반복 <0.975) 먼저 / 6 조용한 곳이 없어도 nc≥0.4·합≥2.0 인 30초 안 최고점(경계에서 45초·중앙값 45% 넘게)에 더함.
- 받아 적기(PC Whisper)로 확인: rzhC4guqgU8 1:03:02 는 같은 곡(마지막 후렴 키 올림) → 반복 0.986 으로 거름 / -qzSz2NqFyk 1:33:10 새 곡(신촌을 못 가) → v4 가 찾음(v3 놓침) / 3:00:21 새 곡으로 보임 → 찾음 / 2:20:23 새 곡으로 보임 → 찾음 / 3:41:19 같은 곡인데 v4 가 나눔(남은 잘못 하나) / 1:01:58 같은 곡인데 v3·v4 둘 다 나눔.
  결과: 74곡·75곡(v3 72·71), 2분 미만 1, 7분 넘음 0·1.
- silenceVer 4 (PC), silenceVerPhone 3 (폰 결과의 V, 폰 다시 재기는 V==2 만). PC 는 .lv+.ft 가 있으면 다시 계산, .ft 가 없던 v3 결과는 소리를 다시 풀어(90초쯤) 다시 나눔. tubedeck/segs_phone.go 의 findSongGaps 는 v3 그대로(폰은 음악 특징 없음).
- 시험: music_test.go(AUDIO=소리 파일들, 받아 적기로 확인한 곳 표시), lvmusic_test.go(LV·NV), chpart_test.go.
- 챕터가 앞쪽만 (사용자: "챕터가 나눠진 곡이라도 앞쪽 몇개만 구분해놓은 경우가 많았다. 챕터 마지막 이후 구간도 확인하자"): chaptersPartial = 마지막 챕터가 10분 넘고 다른 챕터 중앙값의 2.5배 넘음 → ytVidSongs 가 챕터로 자르지 않고 영상 전체 한 곡(구간 분석이 챕터 제목·시각을 trackSources 로 쓰고 뒤는 나눔). TubeDeck chFull() 같은 규칙: 앞쪽만이면 메뉴는 보통 구간 분석, 막대에 구간, chapterAt 은 구간을 먼저, 'MineMusic으로 듣기 · 영상 전체 (챕터 뒤는 구간 분석)'.
- 폰 저장소: tubedeck·tdandroid·ios-tubedeck 만 옮김. kpopplayer(2.1.99~101 의 AI 표시·v4·챕터)는 PC 에만 쓰이는 것이라 폰 MineMusic 은 다음에 폰 판 올릴 때 같이.

## 2026-12-20 12시 AI 곡 이름 저절로 찾기 켜고 끄기 (PC 2.1.100) — 사용자: "휘스퍼를 통해서 제목 찾기기능을 끌수도 있게 하자. 항상 자동으로 시작하니까", "튜브덱도 같은 일을 하는것 같은데"
- TubeDeck PC 구간 분석은 MineMusic 엔진이 하므로 그 뒤 AI 도 MineMusic 엔진(같은 일). 켜고 끄기는 엔진 하나: POST /api/songid/auto {on} (끄면 songIDStop 과 같음, songid-off 파일).
- MineMusic 설정 'AI로 곡 이름 저절로 찾기' (#sSid, PC 만). TubeDeck: 엔진 /api/mm/songid (GET 상태 / POST {on} → MineMusic), 영상 메뉴 'AI로 곡 이름 찾기 · 켜짐/꺼짐/찾는 중 n/m', 이 영상을 찾는 중이면 영상 위 .segov 'AI 곡 이름 찾기 n/m곡 · 찾음 k'(sidPeek 6초마다).

## 2026-12-20 12시 AI 곡 이름 찾기 표시·멈추기 (PC 2.1.99 · 트레이 1.1.11, 폰 저장소에는 아직 안 옮김 — 다음 폰 판 올릴 때 kpopplayer 같이)
- 사용자: "ai 가 계속 음악 분석을 하는것 같은데 뭘 하고 있는지 표시도 없고 중단도 안된다". (v3 로 곡이 70곡쯤 생기면 곡마다 Whisper 두 번 → 오래 돎)
- 엔진 songid.go: GET /api/songid/status {state, id, title, done, total, found, cur, queue, off}, POST /api/songid/stop → 지금 일 ctx 끊기(AI 도우미 /job/cancel 도) + 줄 비움 + off(appDir/songid-off, 다시 켜도 그대로). songIDKick 은 off 면 안 함, 곡 목록 [AI로 곡 이름 찾기](POST /api/songid?id=) 가 off 를 풂. 화면 songIdWatch 는 off 면 저절로 시작하지 않고 단추를 보임.
- MineMusic 화면: 왼쪽 아래 .sidPill 'AI 곡 이름 찾기 · 영상 제목 · 12/72곡 · 찾음 3 · 다음 N개 [멈추기]' (5초/15초마다 status).
- 트레이: aiLiveNow 가 MineMusic status 를 보고 'MineMusic 곡 이름 찾기 (가사 듣기)' 줄(같이 돌던 '받아 적기' 줄은 숨김), aiWork.Stop="songid" → 작은 창·트레이 AI 카드에 [■ 멈추기] (hit "stop:songid").

## 2026-12-20 12시 곡 사이 찾기 v3 (PC 2.1.98 · 안드로이드 TD 1.5.22·MM 1.0.69 · 아이폰 TD 1.0.38·MM 1.0.47)
- 사용자: v2 는 "구간을 자르지 못하고 건너뛰는 경우가 더 많아졌다", 'TOP 100' 두 영상이 PC 47·35곡(폰 42곡).
- PC 에 남은 실제 크기(seg/rzhC4guqgU8.lv, -qzSz2NqFyk.lv, 4시간 51분 발라드 모음, 댓글·설명란 시간표 없음)로 비교 (lvdist_test.go, LV=파일들):
  v1 94·100곡이지만 2분 미만 조각 28·32곡 / v2 37·49곡, 7분 넘는 곡 17·16 / v3 72·71곡, 곡 길이 중앙 240초, 2분 미만 0, 7분 넘음 0·1(남은 하나는 쉼이 전혀 없음 = 이어 붙인 곡). 'TOP 100' 은 제목일 뿐 실제로는 70곡쯤으로 봄.
- v3: v2 가 약한 쉼(보통보다 짧거나 덜 조용)을 바로 버리던 것 → 일단 경계로 두고, 뺐을 때 합친 곡이 곡 길이 중앙값의 1.4배 이하일 때만 뺌. 그리고 5) 중앙값 1.6배 넘는 곡은 가운데쯤(양쪽 40% 남기고) 0.5초 평균이 기준-5dB 보다 작은 곳에서 나눔(0.6초보다 짧은 쉼).
- silenceVer 3 / segGapVer 3. PC 는 v2 결과를 .lv 로 다시 계산(소리 안 받음). 폰 MineMusic 은 marks V==2 면 다시 재게(need levels). 폰 TubeDeck 은 V<3 이면 메뉴 '구간 다시 찾기'.
- 시험 파일: gaps_v1_test.go·gaps_v2old_test.go(비교용 옛 함수), gaps_v2_test.go(가짜 메들리, 발라드 경우 추가), lvdist_test.go(실제 크기).

## 2026-12-20 11시 곡 사이 찾기 v2 (PC 2.1.97 · 안드로이드 TD 1.5.21·MM 1.0.68 · 아이폰 TD 1.0.37·MM 1.0.46)
- 사용자: https://youtu.be/Q6hquTF1BlM 의 24·25 구간이 같은 곡인데 나뉨. "여러 곡이면 구간 사이의 무음구간은 일정하지 않을까? 처음 몇 구간을 보고 공통 간격을 찾고, 불규칙하면 적당히". (영상은 작업 공간에서 못 받아 가짜 메들리로만 시험)
- findSongGaps v2 (kpopplayer/silence.go = tubedeck/segs_phone.go, 똑같아야 함): 후보(예전과 같은 22dB·0.6초) → 점수 순 위 k개(영상 길이/200초, 5~60 — 가장 긴 몇 개만 보면 들쭉날쭉해도 고르게 보여서) 로 보통 쉼 길이 lm·조용함 dm → 고르면(사분위 폭 ≤ 0.6 lm) 0.6 lm 보다 짧거나 dm+8dB 보다 시끄러운 쉼은 버림, 들쭉날쭉하면 길이는 안 보고 dm+12dB 만 → 30초 겹침 → 곡 길이 중앙값의 35% 보다 짧은 곡이 생기면 양쪽 경계 중 약한 것을 뺌(곡 3개 넘을 때).
- 가짜 메들리 시험 gaps_v2_test.go (gaps_v1_test.go 는 비교용 예전 것): 고른 쉼 + 곡 안 쉼 30곡에서 예전 잘못 나눔 14 → 0. 들쭉날쭉 + 곡 안 쉼은 예전 14 → 0~5(또는 놓침 3). 짧은 곡(60~90초) 40곡 그대로. med7.webm 7곡 그대로.
- silenceVer 2. 잰 크기를 seg/<id>.lv(0.1초마다 int8 dB)로 남김 → 다음에 방식이 바뀌면 소리를 다시 받지 않고 계산. 폰 /api/silence/levels 도 남김.
- PC: analyzeMarks 가 sil.json 이 예전 버전(silStale)이면 다시 나눔 → gapMarksFresh: 예전 곡 중 새 경계 20초 안에 붙지 않는 것은 버림(잘린 자리 제목이 경계를 되살리지 않게, 시간표는 trackSources 에서 다시 들어옴). MineMusic 에서 그 영상을 틀면 저절로. /api/marks 에 old.
- Mark.V(첫 곡에만, 방식 버전): betterMarks 가 버전을 먼저 봄 → 폰 동기화 때 새 방식이 이김. marksPut 은 곡 수가 같으면(제목만 바뀜) 예전 V 를 물려줌. TubeDeck segMark.V, segGapVer=2.
- TubeDeck 메뉴: 구간이 old 면 '구간 다시 찾기 · 새 방식'.

## 2026-12-20 10시 구글 TV 화면 보호기 (안드로이드 TD 1.5.20) — 사용자: "티비모드로 구글티비에서 보다보면 화면 보호기가 동작하는 경우가"
- 앱 화면(WebView)에 FLAG_KEEP_SCREEN_ON 이 없었음 (NativePlayerActivity 에만). MainActivity keepScreen(on): android.js 가 알리는 playing(on) 때 켜고, 멈추면 1분 뒤 풂(다음 영상 넘어가는 틈에 화면 보호기가 뜨지 않게). 폰도 같이 적용(재생 중 화면 안 꺼짐).

## 2026-12-20 10시 구간 분석 멈추기·상태 표시 켜고 끄기·챕터는 고르면 (PC 2.1.96 · 안드로이드 TD 1.5.19 · 아이폰 TD 1.0.36)
- 사용자: "진행중에 보기 보지않기 항목", "진행중인분석을 중단할수도", "챕터가 있는 영상은 구간분석을 선택했을때 동작하게".
- 메뉴(진행 중): '분석 상태 표시 보기/보지 않기'(설정 S.segOv), '구간 분석 멈추기' → segStop: POST /api/segments?id=&stop=1 → segJob.stop()(stopped, idle '멈춤', cancel). PC 는 TubeDeck 이 기다림만 끊음(MineMusic 이 받던 소리는 마저 받음 → 나중에 /api/marks 로 구간이 보일 수 있음). 폰은 받기 ctx 끊고 seg/ 파일 지움, 앱 재기는 segMeasureStop → TDAndroid.gapStop(k)(다음 5분 조각 때 끊김) / 아이폰 td 'gapStop'(gapStopSet, 읽을 때마다 봄). 늦게 온 levels 는 state 가 levels 가 아니면 버림.
- 챕터 영상: 자동으로 챕터 이동하던 것(2.1.95)을 바꿔, 메뉴 '구간 분석 · 챕터 N곡'을 고르면 chOn(id)(localStorage td.segCh, 300개) → stepMarks 가 챕터. 다시 고르면 끔.

## 2026-12-20 09시 챕터 다음/이전 · 분석 상태 표시 (PC 2.1.95 · 안드로이드 TD 1.5.18 · 아이폰 TD 1.0.35)
- 아이폰에서 메뉴가 안 보이던 것은 실시간 방송이었음(사용자 확인, 정상).
- 사용자: "챕터 나뉜 영상은 … 다음곡 이전곡 선택이 되어야", "구간분석이 진행중일때 영상에 오버레이로 상태를".
- player.js stepMarks(): 챕터 ≥2 면 챕터, 아니면 segs → segStep·이전 단추 'dis' 예외가 이것을 씀. 알림 '챕터 i / n · 제목'. 메뉴는 '챕터 N곡 · 다음/이전 단추로 이동'(흐림).
- segOverlay(r): working·levels 동안 .pl 안 .segov (왼쪽 위, 조작 막대가 보이면 44px 아래로): 소리 받는 중 MB (%) / 곡 사이 찾는 중 · m:ss까지 / 지금까지 N곡. 끝·오류·영상 바뀜이면 사라짐.

## 2026-12-20 03시 구간 분석 메뉴가 아이폰에서 안 보임 (PC 2.1.94 · 안드로이드 TD 1.5.17 · 아이폰 TD 1.0.34) — 사용자: "아이폰 보고있는데 구간분석 요청하는 메뉴가 없다", 조건(1.0.33·6분 넘음·챕터 없음) "다 만족하는데 안보여"
- 1.0.33 ipa 안에 segCan 코드가 든 것은 확인. 원인은 못 찾음(길이를 못 읽어 0/NaN 이었을 수 있음 → 전에는 숨김).
- player.js: segBase(보통 영상) 이면 메뉴 '구간 분석'을 늘 보임. 못 하면 segWhy() 까닭을 흐리게(.mi.dim): 앱 버전·6분 이하·챕터로 나뉨. segOK 는 길이를 모르면 됨으로(엔진은 길이를 안 씀), segDur() 은 NaN·Infinity 막음.
- 다음: 아이폰에서 메뉴가 보이는지, 보이면 흐린 까닭이 나오는지 사용자 확인.

## 2026-12-20 새벽 3단계: 폰 TubeDeck 자체 구간 분석 (PC 2.1.93 · 안드로이드 TD 1.5.16 · 아이폰 TD 1.0.33)
- tubedeck/segs_phone.go: POST /api/segments(폰) → fastPlayer·fastMasterBody 의 HLS 에서 소리 재생목록(segAudioCands = MineMusic ytxAudioCandidates 순서: AAC-LC 234 먼저, 소리가 따로 없으면 가장 작은 묶음) → offHlsMedia 조각 → 4개씩 나란히 받되 순서대로 풀어(segFetchM4A) seg/<id>.m4a 에 바로 씀 (m4aStream: ftyp·mdat·끝에 moov, 메모리는 조각 몇 개 + 프레임 크기 목록). TS·ADTS(ID3)·fMP4 모두, TS 가 혼자 안 풀리면 다음 조각과 붙여 다시.
  - tubedeck/aacmux.go 는 kpopplayer/aacmux.go 그대로 복사 (고치면 양쪽). findSongGaps 도 silence.go 와 같은 것을 segs_phone.go 에 (고치면 양쪽).
  - 다 받으면 job state "levels" + path → 화면 player.js segMeasure: 안드로이드 TDAndroid.gapLevels(path,k)(GapLevels.java = mmandroid 것 복사) · 아이폰 td 'gapLevels'(WebScreen.swift extension, MineMusic NativeAudio gapFile 과 같음) → __gapPart(5분씩)·__gapDone(꼬리, err).
  - POST /api/segments/levels?id= {step,db,partial} → partial 은 끝 1분 빼고 임시 구간(job.marks·upto, GET 으로 보임), 마지막은 segments.json 에 저장·소리 파일 지움·done. {fail} → error. 하루 넘은 seg/ 파일은 시작할 때 지움. 받아 둔 파일이 있으면 바로 levels.
  - 제목은 안 붙임('곡 N'). 'MineMusic으로 듣기'로 넘기면 MineMusic 이 저장·하루 한 번 제목 다시 보기.
  - 메뉴: segCan() (PC 이거나 폰 앱에 gapLevels 가 있을 때) → 폰에도 '구간 분석'. 시작 알림에 받을 크기(길이×16.3KB/s).
- 시험(리눅스): ffmpeg 로 만든 메들리 HLS(TS·fMP4) → httptest 로 segFetchM4A → ffprobe 길이 710.5초 맞음 (segs_phone_test.go, HLST=/tmp/hlst). TD_ANDROID=1 엔진 + node 로 가짜 앱(5분씩 넘김) → 임시 3곡→6곡 → 끝 7곡 (MineMusic 분석과 같음). 실제 유튜브 조각·안드로이드 MediaCodec·아이폰 AVAudioFile 은 폰에서 확인.

## 2026-12-20 새벽 2단계: 폰 TubeDeck → MineMusic 넘기기 (PC 2.1.92 · 안드로이드 TD 1.5.15·MM 1.0.67 · 아이폰 TD 1.0.32·MM 1.0.45)
- 폰 사본 tubedeck 을 처음으로 지금 판(2.1.92) 통째로 복사 (2.1.78~ 의 MineMusic으로 듣기·녹화·mcp·segs 코드 들어감. 녹화·AI 자막은 Rec.can()/aitrans 가 폰에서 꺼 둠).
- player.js mmPhone(): TDAndroid.toMineMusic 이 있거나 TDiOS 면 폰. mmOK 가 폰도 허용 → 메뉴 'MineMusic으로 듣기'. toMineMusic 이 폰에선 /api/to-minemusic 대신:
  - 안드로이드: TDAndroid.toMineMusic(json) → 명시 인텐트 VIEW minemusic://add (package com.octopusy.minemusic, extra "td"=json). 앱 없으면 false → 알림.
  - 아이폰: messageHandlers.td {m:'mm', a:['minemusic://add?d=<base64url json>']} → WebScreen.swift 'mm' 이 UIApplication.open, 실패하면 toast.
  - 몸통은 PC 와 같음: id·title·channel·dur·at·play·chapters·marks(구간 분석 결과 ≥2).
- 구간 분석 메뉴는 폰에선 숨김(!mmPhone, 3단계에서 풂). segPeek(받아 둔 구간 보기)는 그대로.
- MineMusic 안드로이드: 매니페스트에 VIEW minemusic://add, SEND text/plain(유튜브 앱 '공유 → MineMusic'). handleIntent → addFromApp → 화면 mmAddFromTube(json) / mmAddFromShare(글). 화면이 아직이면 pendingAdd, 뜬 뒤 2.5초.
- MineMusic 아이폰: project.yml CFBundleURLTypes(minemusic), MineMusicApp .onOpenURL → AddInbox(base64url 확인) → WebScreen flushAdd(엔진 화면 didFinish·알림 때) → JS 에서 atob·TextDecoder 로 풀어 mmAddFromTube. 아이폰은 유튜브 앱 공유 대상이 되려면 Share Extension 이 따로 필요해서 이번엔 안 함.
- 화면 index.html mmAddFromTube: POST /api/tubedeck/add (play:false, marks 포함) → loadAllLists → 오른쪽 'TubeDeck' 리스트(setTab('my')) → play 면 그 리스트로 songs/queue 바꾸고 playIndex(r.idx, at r.seek). mmAddFromShare: 글에서 영상 id → /api/yturl?u= → 큰 음원 알림 → mmAddFromTube.
- 엔진 ytvideo.go /api/tubedeck/add 응답에 idx(리스트 안 몇 번째)·seek(그 곡 안 위치) 추가.
- 시험: 리눅스 엔진 add → {"idx":0,"seek":30,...}. 안드로이드·아이폰 앱 사이 넘기기는 실제 폰에서 확인 필요(작업 공간에 안드로이드 SDK·Xcode 없음, Actions 빌드로만 확인).

## 2026-12-20 새벽 TubeDeck 구간 분석 1단계 PC (PC 2.1.91) — 사용자: "튜브덱 영상 메뉴에 구간 분석: 여러 곡이면 구간 경계를 찾아 마인뮤직처럼 표시, 다음·이전 영상 단추가 다음·이전 구간으로, 그 상태로 마인뮤직에 공유되면 구간 정보도 함께" + "폰에서 튜브덱 → 마인뮤직 공유" → 범위: PC·폰 모두, 넘기기 안드로이드·아이폰 둘 다. 3단계로: 1 PC 구간 분석, 2 폰 넘기기, 3 폰 자체 분석.
- TubeDeck tubedeck/segs.go: GET/POST /api/segments?id=(&dur=) {state idle|working|done|error, marks, msg, bytes}. PC 는 MineMusic 엔진이 분석(mmEnsure 로 창 없이 켜고 GET 37851/api/silence?dur= 45분까지, 받는 중엔 /api/audio/progress 바이트) → 결과가 MineMusic marks.json 에도 남아 넘길 때 그대로. 처음 GET 은 MineMusic /api/marks(새, 분석 없이 아는 것만)로. done 뒤 GET 도 /api/marks 로 새 제목. segs_phone.go: 폰 저장(segments.json)·분석은 3단계.
- 화면 player.js: segOK(본 화면·생방송 아님·6분 넘음), 영상 열 때 segPeek, 설정 메뉴 '구간 분석'(챕터 2개 넘는 영상은 안 보임: 챕터가 이미 구간) — 상태(받는 중 NMB / N곡 · 제목 M곡 / 실패), 진행 막대 흰 경계(.gap.sg), 시간 옆 이름 chapterAt 이 구간으로 'i/n 제목|곡 정보 없음|곡 N', goNext/goPrev → segStep(다음 구간, 이전은 5초 넘으면 그 곡 처음; 끝이면 다음 영상), 단추·미디어 키·Shift+N/P 모두. done 뒤 제목 없는 곡이 있으면 30초마다(최대 약 20분) 새 제목. toMineMusic 에 marks 도.
- MineMusic: /api/marks, /api/tubedeck/add 가 marks 를 받으면(더 나으면) 저장, 분석에서 온 것이면 marks-done.
- 시험: 리눅스에서 두 엔진 함께 — TubeDeck POST → MineMusic 분석 → done 7곡, to-minemusic 됨. TubeDeck 화면은 유튜브가 막혀 못 띄움(코드·문법만).

## 2026-12-19 밤 트레이 AI 작은 창 자리 (PC 2.1.90, 트레이 1.1.10) — 사용자: "minemedia AI 표시창이 작업 표시줄 중간쯤에 걸쳐서 나와 다시 옮겨야 함, 오른쪽 아래에서 지금보다 조금 위로"
- 원인(traybox/ui_windows.go): 처음엔 작업 영역 오른쪽 아래 8px 에 두지만, 숨길 때 창의 '위쪽'을 기억 → 다시 띄울 때 일이 늘어 키가 커지면 아래로 자라 작업 표시줄에 걸침.
- 고침: miniw.bottom(아래쪽)을 기억해 아래 기준으로 띄우고, 그릴 때마다 miniClamp 로 그 화면의 작업 영역(작업 표시줄 뺀 곳) 안 12dp 안쪽으로. 처음 자리는 오른쪽 12dp·아래 36dp(miniGapDp) 위.
- 휴대폰 앱은 바뀐 것 없음(빌드 안 함).

## 2026-12-19 밤 곡을 차례로 확인 · AI 제목 찾기 개선 (PC 2.1.89, 안드로이드 MineMusic 1.0.66, 아이폰 MineMusic 1.0.44) — 사용자: "곡1, 곡2 는 구간만 나눈 것 = 아직 아무것도 안 했다는 증거, 차례로 검사해서 제목을 추적하고 모르면 곡 정보 없음", "AI 가 곡 이름을 더 잘 찾았으면", "노래 제목만, 제목과 총 재생 시간 정도"
- Mark 에 c(Chk: 하나씩 확인함)·ai(AI 가 찾은 제목). 화면 trackLabel: 제목 → 확인했으나 못 찾음 '곡 정보 없음'(기울임) → 확인 전 '곡 N'(흐림). 오른쪽은 시작 시각 대신 곡 길이(trackLen, 마우스를 올리면 시작 시각). lyrSrc '(제목 M곡 · 확인 K/N)'. 확인 중인 곡에 ' · 확인 중…'(/api/songid 의 cur, running 일 때만).
  mergeMarks 는 확인 표시·AI 표시도 옮김. betterMarks: 제목 수 → 확인 수 → 곡 수. fillMarks: PC 는 이 기기 기록이 기준(리스트 속 옛 사본이 지운 제목을 되살리던 것), 폰은 나은 쪽.
- AI(songid.go): 곡마다 두 군데(곡의 35%·70% 쯤 25초) 받아 적기 → 후보 = 멜론 가사 검색(군데마다 줄 2개) + 유튜브 뮤직 검색(가장 긴 줄, ytxMusicSearch) + 음악 칸. **제목만**(cleanTitle: (Feat.…)·(Album Version (Explicit))·(Remastered)·[From "…"] 등 떼기, 같은 제목은 한 후보). 두 군데 모두(글 15자 넘는 군데) 겹침 0.2 넘어야, 합친 겹침 ≥0.4, 보너스 포함 ≥0.55, 다른 제목 2등과 0.08 넘게 앞서야. 차례로(sidTodo = 제목 없고 c 없는 곡의 시작 시각), 결과는 시각으로 다시 찾아 c 표시, 옆 곡과 같은 제목이면 합침(한 곡이 둘로 나뉜 것).
  옛 AI(2.1.84~88, songid-tried.json) 결과: 그 시각의 제목(설명란·댓글 것 아님)을 지우고 새로 확인(sidMigrate).
- 실제 사용자 PC 기록(크리스마스 메들리 KhxsTRTjbtQ): 0:00·0:49 같은 곡 두 번(→ 이제 합침), 56:12 Busta Rhymes 'Decision'(→ 두 군데·1·2등 차이로 걸러질 것), 가수 여럿이라 제목만 등.
- 시험: TestIdentifySong(제목만, 한 군데만 맞으면 안 함, cleanTitle), 가짜 AI 도우미 끝까지: 7곡 중 두 곡이 같은 곡 → 합쳐 3:23, 옛 AI 'Decision - Busta Rhymes' 지우고 다시 → 곡 정보 없음, 모두 확인 6/6.
- AI 가 없는 기기(폰·AI 없는 PC)는 확인을 못 하므로 '곡 N' 으로 남음 — AI 있는 PC 에서 확인한 결과가 동기화로 넘어오면 바뀜.

## 2026-12-19 밤 큰 음원 받는 동안 (PC 2.1.88, 안드로이드 MineMusic 1.0.65, 아이폰 MineMusic 1.0.43) — 사용자: "tubedeck 에서 넘어오면 오른쪽 리스트가 내 리스트여야 하는데 TOP100", "버퍼링 동안 다른 탭을 누르면 업데이트가 안 됨", "크기가 커서 버퍼링이 오래 걸리는데 재생하면 다음 곡으로 넘어가 버림"
- PC 기록(읽기 전용): 사용자 PC 는 2.1.84 로 돌고 있었음. ep1gAo8brgE 177.7MB 받는 데 273초 → handleStream 150초 제한(504)·화면 45초 멈춤 감시 → 다음 곡. (AI 곡 이름 찾기는 실제 크리스마스 메들리에서 돌아감: 대체로 맞고, 0:00·0:49 같은 곡 두 번, 56:12 Busta Rhymes 처럼 틀린 것도 있음 → 기준 손볼 거리)
- 넘어가던 것: handleStream·segFile 기다림 30분. 화면 stallChk: 6초부터 4초마다 /api/audio/progress(새, state ready|downloading|error|none, PC 는 .part 크기) → 받는 중이면 "큰 음원을 받는 중… NMB (다 받으면 재생해요)" 로 기다림, 1분 반 넘게 안 늘면(크기 모르면 30분) 다음 곡, error 면 바로 다음 곡, 그 밖은 45초 규칙 그대로.
- 탭이 안 바뀌던 것(브라우저 한 주소당 연결 6개): /stream·/api/loud·/api/silence 가 받기 끝날 때까지 연결을 붙잡음(+리모컨·미니 등 오래 걸린 연결) → audioReady(id): 3초마다 /api/audio/progress 로 물어보고 다 받은 뒤에 /api/loud·/api/silence.
- 오른쪽 리스트: MCPOPS.load 가 queue kind my 이고 id 'list:…' 면 loadAllLists 후 listId·setTab('my') (TubeDeck 넘김의 mmUIPlay 가 이걸 씀).
- 시험: /stream 을 70초 붙잡고 progress 가 늘게 → 10·50초에 그 곡 그대로 "큰 음원을 받는 중… 15·115MB", 70초 뒤 재생. TOP 100 보던 중 load(list:…) → my 탭·그 리스트.

## 2026-12-19 밤 느린 폰: 앞에서부터 조금씩 분석 (PC 2.1.87, 안드로이드 MineMusic 1.0.64, 아이폰 MineMusic 1.0.42) — 사용자: "속도가 느린 안드로이드·아이폰은 노래를 들려주면서 분석이 가능한가?" → "1번(받는 대로 앞에서부터 나눠 분석) 시작"
- 확인: 폰은 재생 자체가 다 받은 뒤 시작(handleStream 이 startAudio 끝까지 기다림, 150초) → 재생할 때는 파일이 이미 다 있음. 그래서 받는 중 파일을 읽을 필요는 없고, 푸는 시간만 나눠 보여 주면 됨.
- 앱: GapLevels.levels(path, Part) — 3000칸(5분)마다 part(start, csv) → MainActivity 가 window.__gapPart(k, start, csv), 끝에는 남은 꼬리만 __gapDone. 아이폰 gapFile(k:) 도 3000칸마다 MMNative._gapPart(k, start, '…'), 끝에 꼬리. (MMNative.gapLevels(id, onPart))
- 화면 phoneGaps: 조각을 모아 15초에 한 번(1200칸 넘게 늘었을 때) POST /api/silence/levels {partial:true} → 엔진이 지금까지 푼 앞부분의 곡 사이(끝 1분 빼고) + 알던 제목·시간표로 임시 목록(저장 안 함) → 바로 보여 줌, lyrSrc '곡 구간 찾는 중 (m:ss까지)'. 끝나면 전체로 보내 저장(marks-done). 임시 목록은 s._partialMarks 라 mySong 이 리스트에 저장하지 않음.
- 엔진: buildMarks(id, points, dur) 를 gapMarks·임시 둘이 씀, 영상 정보(시간표·음악 칸)는 trackSourcesCached 로 10분에 한 번만 유튜브에.
- 시험: MM_ANDROID=1 + 느린 폰 흉내(5분어치에 3초) → 5초 뒤 3곡, 20초 뒤 18곡, 끝 28곡·marks-done.
- 남은 위험(따로): 폰 HLS 받기(ytxDownloadHLS)가 조각을 모두 메모리에 모았다가 한 번에 m4a 로 씀 + 전체 3분 제한 → 7시간 반(약 430MB)은 메모리 큰 폰에서만 됨. 필요하면 조각을 차례로 파일에 쓰는 방식으로 바꿀 것.

## 2026-12-19 저녁 구간 분석이 기본 (PC 2.1.86, 안드로이드 MineMusic 1.0.63, 아이폰 MineMusic 1.0.41) — 사용자: "구간 분석은 기본적으로 하자. 구간을 나눠 놓고 곡 제목은 확인되면 붙이고, 안 되면 곡 정보 없음으로 두고 계속 업데이트"
- 규칙(이전: 시간표가 있으면 분석 안 함 → 시간표가 앞부분만이면 곡이 사라지는 문제의 뿌리): 6분 넘는 '영상 전체' 곡은 늘 분석(PC ffmpeg·폰 앱). marksComplete = marks-done(분석함) 이거나, 폰에서 제목 없는 곡이 든 목록(어디선가 분석한 것, 예: PC 에서 동기화).
- mergeMarks(points, titled): 분석 경계(0+points, 20초 안 경계는 하나로)가 뼈대. 제목 있는 시간표·전에 알던 제목(AI·동기화)은 20초 안 경계에 붙이고, 멀면(조용함 없이 이어짐) 그 시각을 경계로 더함. 남은 곳은 시각 없는 목록(번호 목록·음악 칸)이 곡 수와 같고 제목이 하나도 없을 때만(untimedTitles). gapMarks 는 이걸로 (mergeTimedGaps 지움).
- 계속 채우기: /api/silence 가 빈 곡이 있으면 하루 한 번 titleRecheck(설명란·댓글·음악 칸 다시, marks-checked.json) + songIDKick(PC AI). fillMarks: 리스트와 이 기기 저장 중 나은 쪽(betterMarks: 제목 많은 쪽, 같으면 곡 많은 쪽), 리스트가 나으면 이 기기 저장도 바꿈. mergeSongs 도 betterMarks.
- 화면: 저장된 목록 먼저, 길이 모르면 재생기 길이 때 다시, 6분 이하는 한 곡. 엔진 답이 다르면 바꾸고 "곡 구간을 다시 나눴어요 · N곡 (제목 M곡)". 제목 없는 곡은 '곡 정보 없음'(기울임), 제목 칸은 영상 제목 + '영상 속 곡 i / n · 곡 정보 없음', lyrSrc '(제목 확인 M곡)'.
- 시험: TestPartialTimed(mergeMarks·betterMarks). PC: 시간표 3곡(0·100·412) + 분석 → 7곡, 100→101.5·412→405.8 로 붙음, 나머지 곡 정보 없음. 폰: PC 에서 분석한 목록(빈 곡 있음)은 다시 분석 안 함(앱 호출 0), 시간표만 있으면 앱 분석(1) → 7곡.

## 2026-12-19 저녁 폰에서 유튜브 주소 곡 목록이 34곡만 (PC 2.1.85, 안드로이드 MineMusic 1.0.62, 아이폰 MineMusic 1.0.40) — 사용자: "안드로이드에서 최신가요 url 을 검색해 선택했는데 34개만, 구간 표시도 안 나옴, 34개 이후는 다음 재생 파일로", "피시버전도 동일"
- 원인(폰): /api/yturl 의 길이·크기는 ytxAudioSize(ANDROID_VR player) 에서만 → 이 영상은 VR 이 LOGIN_REQUIRED("봇이 아님을 확인") → 길이 0 → 화면이 댓글 시간표(34곡, 1:47:34 까지)가 앞부분만인 걸 몰라 분석 안 함, 진행 막대 곡 경계도 길이를 몰라 안 그림. (사용자 PC 에서 같은 요청으로 확인: VR LOGIN_REQUIRED, WEB·MWEB 은 UNPLAYABLE 이지만 videoDetails.lengthSeconds 27253 줌.) 봇 확인을 피하는 건 하지 않음.
- PC: 사용자 PC 기록을 보니 MineMusic 엔진이 17:46 에 켠 2.1.82 그대로(다시 켠 기록·marks-done.json 없음) → 2.1.83~ 가 아직 안 돌았음. 설치할 때 트레이에서 MineMusic 을 끝내고 설치하라고 안내.
- 고침: ytxLength(WEB player 의 videoDetails.lengthSeconds) → /api/yturl 이 모든 기기에서 곡 Dur 를 채움. 폰 크기는 VR 이 막히면 길이로 어림(AAC 128k·절약 48k, est). 화면: 곡 구간이 있는데 길이를 모르면 재생기 durationchange 때 다시 봄(예전에 담은 곡), durationchange 마다 drawGaps.
- 시험: MM_ANDROID=1 + 가짜 MMAndroid.gapLevels, 길이 없는 곡 + 앞 2곡 시간표 → 재생기 길이로 다시 봄 → 폰 분석 → 7곡·경계 6개·마지막 곡에서 이전.
- 실수: 첫 push(e17cdf3)는 버전을 안 올린 채 올라가 2.1.84·1.0.61·1.0.39 번호로 한 번 더 빌드됨 → 바로 2.1.85·1.0.62·1.0.40 으로 다시 올림 (Release 의 2.1.84 는 그 전 것이라 그대로 맞음).

## 2026-12-19 저녁 제목 없는 곡의 이름 찾기 (PC 2.1.84, 안드로이드 MineMusic 1.0.61, 아이폰 MineMusic 1.0.39) — 사용자: "곡정보가 없을 때 어떤 곡인지 검색할 수 있을까?" → 1(유튜브 음악 칸, 모든 기기) + 2(AI 가사, PC·AI 있을 때), "1번 먼저 부족하면 PC 는 2번", "가사만 보면 부른 사람이 다를 수도"
- 실제 유튜브 응답(사용자 PC AI 도우미 ai_python 으로 읽기만): '음악' 칸 = engagementPanels › structuredDescriptionContentRenderer › horizontalCardListRenderer(header richListHeaderRenderer "음악") › cards[].videoAttributeViewModel{title, subtitle(가수)}. **최대 10곡**(WEB·MWEB·ANDROID·TV 같음), 앞 10곡과 순서 같음(아이유 52곡 영상). '최신가요' 7시간 반 영상엔 음악 칸 없음. 같은 모양의 '챕터' 칸 카드는 macroMarkersListItemRenderer 라 구분됨.
- 1번: ytInfo.Music. gapMarks 에서 시간표·번호 목록이 없고 곡 수 == 음악 칸 수면 차례로 "제목 - 가수". 아니면 2번의 후보로만.
- 2번 kpopplayer/songid.go (PC, aiAvail: %LOCALAPPDATA%\MineMedia\ai\setup-state.json ready + ..\MineMediaMCP.exe 있음 → prefetch-done.json 에 whisper 면 "ready", 아니면 "model", 그 밖 "none"):
  gapMarks 끝에 songIDKick(ready 면 저절로). 곡마다(40초 넘는 곡) 시작+max(10, 길이×0.4) 부터 28초 → AI 도우미(127.0.0.1:37891, 꺼져 있으면 MineMediaMCP.exe --ai-serve) /job transcribe → 줄 3개로 멜론 가사 검색(/search/lyric/index.htm, dl.cntt_lyric · data-song-no · span.odd_span · span.atist a) + 음악 칸 → 후보 10개의 전체 가사(getLyrics)와 3글자 조각 겹침 → 점수 ≥0.35 이고 (+차트 0.1, 음악 칸 0.1, 여러 줄에서 걸림 최대 0.1) ≥0.55 일 때만.
  가사 같은 다른 가수(점수 차 0.08 안): 차트에 있는 쪽 → 음악 칸 가수 → 영상 제목·설명란에 나오는 가수 순으로 하나, 못 고르면 제목만(제목도 다르면 빈칸).
  해 본 곡은 songid-tried.json (다시 안 함), 찾은 제목은 marks.json → 리스트·동기화. AI 도우미 오류면 그 자리에서 멈춤(남은 곡은 다음에).
  GET/POST /api/songid?id= {avail, state idle|queued|running, done, total, found}. 화면 songIdWatch: 8초마다 진행 표시, 찾으면/끝나면 refreshTitles(재생·스크롤 그대로 제목만), 모델 없으면 [AI로 곡 이름 찾기] 단추(처음 약 3GB). showTrackTitle·trackName 은 곡마다 제목 유무로.
- 시험(사용자 PC 에서 미리): 7시간 반 영상 5곳 Whisper 받아 적기 + 멜론 가사 검색 → 받아 적기는 잘 됨, 점수 0.3 대는 아무 곡이라 기준을 높게. 리눅스: TestIdentifySong(가수 여럿 → 제목만, 영상 제목·음악 칸 가수로 고름, 안 맞으면 빈칸), 가짜 AI 도우미·멜론 페이지로 저절로/단추 두 경우 끝까지.

## 2026-12-19 저녁 곡 목록 줄어듦 · 다시 버퍼링 (PC 2.1.83, 안드로이드 MineMusic 1.0.60, 아이폰 MineMusic 1.0.38) — 사용자: "최신가요가 164곡이었는데 업데이트 후 34곡", "임시 저장한 것 같은데 다시 버퍼링, 공간이 부족해서?"
- PC 데이터(사용자 허락, 읽기 전용 ~\AppData\Local\KpopChartPlayer)로 확인: '최신가요' = TubeDeck 리스트의 7시간 반 영상(NaPcZJaNqas, 27253초). 2.1.79 조용한 곳 분석은 164곡, 2.1.82 는 댓글 시간표(34곡, 1:47:34 까지)가 우선이라 뒤 6시간이 사라짐. 다른 영상(YVf7kQhkWFk) 댓글은 U+2028 로 두 곡이 한 줄에 붙음.
  다시 버퍼링: audio 에 영상 곡 3개(464·291·206MB)만 남음 — pinnedIDs 가 cachedResolve(검색 캐시)로만 리스트 곡을 찾아 vid 곡이 보관으로 안 잡힘 → 임시 저장 600MB 에 들어가 다른 임시 저장 곡을 모두 지움.
- 고침: pinnedIDs 에 s.Vid. 시간표가 영상 끝 10분 전보다 앞에서 끝나면(marksComplete) 조용한 곳 분석으로 뒤를 채움(mergeTimedGaps: 마지막 시간표 곡 시작 60초 뒤의 분석 시각들, 제목 없음 = '곡 N'). 끝까지 본 영상은 marks-done.json(영상 ID → 길이)에 남겨 다시 안 함. /api/silence?dur= (화면이 아는 길이), 폰은 덜 덮였으면 need:levels. 화면: 저장된 목록을 먼저 보여 주고 덜 덮였으면 엔진에 물어 늘면 바꿈("영상 뒷부분의 곡도 찾았어요").
  descLines: \n·\r·U+2028·U+2029 로 나눔. marks.json 읽을 때 제목에 U+2028 이 든 것은 지워 다시 찾게. fillMarks 는 이 기기가 아는 구간으로 늘 바꿈, mergeSongs 는 더 많이 찾은 쪽.
- tubedeck/add 는 늘 analyzeMarks(id, dur) (끝까지 됐으면 바로 끝남).
- 시험: TestPartialTimed, 리눅스 엔진에서 7곡 메들리 + 저장된 2곡 시간표 → 2곡(제목) + 5곡(분석)으로 늘어남·marks-done. 사용자 PC 의 지워진 임시 저장 곡은 들을 때 다시 받음.

## 2026-12-19 저녁 댓글 시간표 · 폰이 직접 곡 사이 찾기 (PC 2.1.82, 안드로이드 MineMusic 1.0.59, 아이폰 MineMusic 1.0.37) — 사용자: "폰에서 url 로 여러 곡 음원을 찾으면 다음곡 위치를 잘 찾을 수 있을까?" → 두 가지 제안 → "둘다 하자"
- 곡 시각 찾는 순서(marks.go trackSources): 챕터 → 설명란 시간표 → 댓글 첫 쪽(인기순 약 20개, 고정·올린 사람 댓글 먼저, parseYTComments: commentViewModel(안쪽 commentViewModel) + frameworkUpdates commentEntityPayload) 중 시간표 3줄 넘는 첫 댓글. 제목만 있는 번호 목록은 설명란 → 고정·올린 사람 댓글.
  ytVideoInfoX(ytInfo: 제목·채널·챕터·설명란·CommentsTok — itemSectionRenderer comment-item-section 의 continuationItemRenderer 토큰). attachMarks(ctx, song, info) 는 이제 폰에서도 marks.json 에 저장(fillMarks 도 폰에서 함) → 폰에서 찾은 것도 동기화로 PC 에.
- 분석 결과 → 곡 구간: gapMarks(id, points, dur) 공통 (영상 정보에 시간표가 있으면 그게 우선, 번호 목록이 곡 수와 같으면 제목). silence.go: analyzeMarks(PC ffmpeg), 폰은 /api/silence 가 모르면 {need:"levels"}.
- 폰 직접 분석: 화면 phoneGaps (6분 넘는 영상 전체 곡, 한 영상 한 번) → 안드로이드: /api/silence/src(받기 끝까지 15분 기다려 path) → MMAndroid.gapLevels(path,k) → GapLevels.java(MediaExtractor+MediaCodec 으로 조금씩 풀며 0.1초마다 채널 평균 제곱 → dB 정수, 쉼표) → __gapDone(k, s). 아이폰: MMNative.gapLevels(id) → NativeAudio.swift gapLevels/gapFile(지금 재생 중이면 그 tmp, 아니면 /stream 받기; AVAudioFile 2초씩 읽기) → _measured(k, '...'). (MMNative.levels 는 정보창 그래프용이라 다른 이름)
  → POST /api/silence/levels?id= {step:0.1, db:"..."} → findSongGaps(PC 와 같은 계산) → seg/<id>.sil.json + gapMarks.
- 시험: marks_test.go TestCommentTracks(고정 댓글 먼저·시간표), 폰 흉내(MM_ANDROID=1 + 화면에 가짜 MMAndroid.gapLevels 가 자바와 같은 계산으로 만든 크기 문자열) → 46.3·97.5초(PC 와 같음)·목록·다음 곡·폰 리스트에 저장. PC 다시 확인. 자바·스위프트는 작업 공간에서 컴파일 못 함(안드로이드 SDK·swiftc 없음, Maven 막힘) → GitHub 빌드가 첫 컴파일. 실기기에서 1시간 영상 분석 시간 확인 필요.

## 2026-12-19 저녁 음량 측정 메모리 부족 (PC 2.1.81, 안드로이드 MineMusic 1.0.58) — 사용자: "긴 음원을 리스트에서 재생하다가 변경을 자주 하면 out of memory 브라우저 에러 창, 안드로이드/아이폰도 비슷할 것 같다"
- 원인: 음량 평준화 measure() 가 처음 듣는 곡을 /stream 통째로 arrayBuffer + decodeAudioData(1시간 ≈ 1.4GB float) — 지금 곡 + 다음 곡 미리 재기까지, 곡을 넘길 때마다 새로 시작. 챕터 곡도 영상 전체를 풀었음.
- PC: 엔진 /api/loud?id= (loudness.go measureLoud): ffmpeg f32le 48k 2ch 를 0.4초씩 읽으며 같은 계산(4개마다, -60 게이트, 평균-10 게이트, 목표 -14, -12~+8, 0.1 반올림) → setGain. 동시에 둘, 같은 곡 하나, 화면이 요청을 끊으면(r.Context) ffmpeg 도 멈춤. 25분 곡 약 6초. 화면 계산과 같은 값(시험 6.5dB) 확인.
- 화면: PC 는 /api/loud (503 = ffmpeg 없음일 때만 아래로). 직접 풀어 재기(decodeMeasure)는 안드로이드·ffmpeg 없는 PC 에서 10분(DECODE_MAX) 이하 곡만, 한 번에 하나(decodeChain). 길이 모름·챕터 곡(res.seg)은 안 잼(보정 없이). playIndex 에서 abortMeasures([지금 곡]) 로 넘긴 곡 요청 끊음(브라우저 연결 6개를 붙잡아 재생이 막히지 않게).
- 아이폰: 원래 앱(NativeAudio.swift measureFile)이 AVAudioFile 을 0.4초씩 읽어 메모리 문제 없음 (2.1.82 때 사본을 맞춤).
- 안드로이드 10분 넘는 곡은 음량 보정이 없음 (필요하면 다음에 MediaCodec 으로 조금씩 읽는 앱 쪽 측정 — RingtoneMaker 처럼).

## 2026-12-19 저녁 영상 속 곡 목록 · 폰 동기화 · 유튜브 주소 크기 · MineMusic 창 앞으로 (PC 2.1.80, 안드로이드 MineMusic 1.0.57, 아이폰 MineMusic 1.0.36) — 사용자: "곡정보가 있다면 가사 표시부분에 곡 정보 리스트, 지금 구간 강조", "안드로이드/아이폰은 구간 검색을 못 하니 분석할 때 저장했다가 동기화로 넘겨 다음곡/이전곡", "곡 제목 표시도 가사창을 펼쳤을 때", "폰에서 url 로 찾은 큰 음원은 크기를 미리", "tubedeck 에서 부르면 마인뮤직이 뒷창에서 떠서 알기 어렵다", (질문) "마인뮤직 url 넣는 기능 없나?" → 검색창에 유튜브 주소(2.1.78), 안내 문구에 넣음
- 곡 구간 = Song.Marks [{t,title}] (kpopplayer/marks.go). '영상 전체' 곡(vid, from·to 없음)만.
  - 어디서: ① 설명란 시간표(한 줄에 시각 하나, 3곡 넘을 때, descTimedMarks) ② 나누지 않은 챕터(폰의 유튜브 주소: 폰은 챕터를 자르지 못해 한 곡 + 챕터 구간) ③ PC 분석 analyzeMarks = /api/silence 조용한 곳 + 설명란 번호 목록("1. 제목", descTitles)이 곡 수와 같으면 제목.
  - ytVideoInfo 가 설명란(videoSecondaryInfoRenderer attributedDescription)도 돌려줌. /api/yturl·/api/tubedeck/add 에서 attachMarks. tubedeck/add 는 영상 전체인데 구간이 없으면 PC 에서 미리 analyzeMarks(소리 받기 포함, '넣기만'이어도).
  - 저장: PC marks.json (영상 ID → 구간, 곡이 하나뿐이면 [{0}] 으로 남겨 다시 분석 안 함). loadMyList·loadExtraListsLocked 가 fillMarks 로 곡에 채움 → 화면·동기화(syncReadLists)로 넘어감. 폰은 리스트에 저장된 Marks 를 그대로 씀(fillMarks 는 폰에서 안 함). mergeSongs 는 한쪽에만 Marks 가 있으면 살림. 화면 mySong 도 marks 를 지킴.
- 화면(index.html): hasMarks 면 가사를 찾지 않고 가사 칸에 곡 목록(showTrackList: lyr = {tracks, named, synced} 로 가사 시간 맞추기·강조·스크롤을 그대로 씀, 번호·제목·시각, 지금 곡 ▶ 초록, 누르면 그 곡). 가사 크게 보기는 같은 #lyr 를 옮기므로 그대로.
  지금 곡 제목(showTrackTitle): 제목·'영상 속 곡 i / n · 영상 제목'·가사 크게 보기 머리·작은 재생기·창 제목·알림(mediaSession)·정보창(ngT)·미니 플레이어(publish trackName). 제목 없는 구간(분석만)은 영상 제목 + '곡 i / n'.
  다음·이전 곡(gapStep)은 구간 시작들로. 진행 막대 흰 줄.
- 폰 유튜브 주소 크기: ytxVRPlayer(ytxDownloadVR 에서 떼어 냄) → ytxAudioSize: itag 140(AAC)·139(절약) contentLength, lengthSeconds. /api/yturl(폰만) size·sizeLQ·dur·lowQ·have. 화면 ytSizeNote: 20MB 넘고 아직 안 받은 것만, 결과 위 주황 상자(.ytSize, showView 가 다시 붙임) + 알림. 절약 음질 켜져 있으면 그 크기. (VR 길이 막히면 크기 없이 그냥 보임)
- MineMusic 창 앞으로: tubedeck/add 바로 재생이 되면 showMainWindow(dlgFront: AttachThreadInput 후 SetForegroundWindow) 바로 + 1.5초 뒤 한 번 더(새로 연 창). 실기기 확인 필요(Windows 가 막으면 작업 표시줄 깜박임만).
- 사본: 안드로이드 kpopplayer·mmandroid 통째로(이번에 2.1.78~ 의 vid 곡·유튜브 주소·조용한 곳 코드가 폰에 처음 들어감), 아이폰 kpopplayer(제외 규칙)·ios-minemusic.
- 시험: 설명란 해석 marks_test.go. 리눅스 엔진: PC 분석 → marks.json·리스트에 채워짐, 제목 있는 구간 곡(동기화 받은 곡처럼) → 목록·강조·제목 바뀜·누르기·크게 보기·정보창, MM_ANDROID=1(폰) 에서 /api/silence 빈 것·리스트의 Marks 로 다음 곡·구간 없는 곡은 진짜 다음 곡. 크기 상자는 /api/yturl 을 가짜로 바꿔 확인(작업 공간에서 유튜브 막힘). 실제 유튜브 설명란·크기·창 앞으로는 PC·폰에서 확인.

## 2026-12-19 저녁 설정 메뉴 잘림 · 한 영상 여러 곡 건너뛰기 (PC 2.1.79, 아이폰 TubeDeck 1.0.31) — 사용자: "영상재생시 톱니바퀴 메뉴가 화면을 벗어나 윗쪽이 잘린다, 스크롤 + 위쪽부터, 다른 버전들도 확인", "한 영상으로 된 노래를 MineMusic 으로 넘기면 다음 곡으로 넘기기 어렵다, 무음 구간을 찾아 다음곡·이전곡으로"
- TubeDeck 설정 메뉴: .pl .menu 는 영상 칸 아래(58px)에 붙고 max-height 70vh(화면 기준)라 칸이 낮으면 위가 칸 밖(.pl overflow hidden)으로 잘림. player.js fitMenu: 열 때·창 크기 바뀔 때 offsetTop(애니메이션 영향 없음)으로 칸(칸이 화면 위로 밀렸으면 화면) 위 8px 안에 들어가게 max-height 를 줄이고 scrollTop 0. 최소 80px.
  - 안드로이드 폰·TV 는 android.js 가 메뉴를 body 의 아래 시트(plSheet, 65vh)로 옮겨서 원래 안 잘림 → fitMenu 안 함(TDAndroid). 안드로이드 다시 빌드 안 함.
  - 아이폰 사본(mine-media-ios/tubedeck)은 옛 판이라 통째 복사하지 않고 player.js 에 이 고침만 git apply.
- MineMusic kpopplayer/silence.go: GET /api/silence?id= (PC 만, 폰은 빈 목록) → 받아 둔 소리를 ffmpeg 로 4kHz 한 채널 PCM → 0.1초 dB → 곡 크기(중앙값)-22dB(-62~-30 사이)보다 작은 구간이 0.6초 넘으면 후보, 30초 안 후보는 길고 조용한 쪽만, 처음·끝 10초 뺌 → 조용한 구간 끝 0.2초 앞 = 다음 곡 시작. seg/<ID>.sil.json 에 남김(v 바꾸면 다시 계산).
  - 화면(index.html): 챕터 없는 '영상 전체' 곡(vid, from·to 없음)을 틀면 loadGaps → 찾으면 알림 "곡 N개", 진행 막대에 곡 사이 흰 줄(.gp). gapStep: 다음 곡 = 영상 안 다음 시작점(마지막 곡이면 진짜 다음 곡), 이전 곡 = 5초 넘게 들었으면 그 곡 처음, 아니면 앞 곡(첫 곡이면 진짜 이전 곡). 버튼·미디어 키·리모컨·Ctrl+→← 모두 next()/prev() 라 같이 됨. 곡이 끝나 넘어가는 자동 next 는 그대로.
  - 시험: 가짜 메들리(분홍 잡음 45초 + 무음 1.5초 + 사인 50초(가운데 0.3초 작아짐) + 아주 작은 잡음 1.2초 + 갈색 잡음 60초) → 46.3·97.5초 (0.3초 작아짐은 안 잡힘). 리눅스 엔진에 그 파일을 받아 둔 영상으로 넣고 화면에서 다음·다음·이전·중간 이전 확인. 실제 메들리·라이브 영상(박수·말소리)에서 맞는지는 PC 확인.

## 2026-12-19 오후 TubeDeck → MineMusic 으로 듣기 · MineMusic 유튜브 주소 (PC 2.1.78) — 사용자: "tubedeck에서 듣던 걸 minemusic으로 넘겨 주게, 섹터(챕터)로 나뉜 영상이면 나눠서, 아니면 통째로, 메뉴에 'MineMusic으로 듣기'", "tubedeck에서 온 음원은 내 리스트 'TubeDeck'에", "PC만", "넣고 바로 재생이 기본, 넣기만 옵션", "minemusic에 유튜브 url 넣으면 음원만 뽑아 내도록"
- MineMusic Song 에 vid·from·to (영상을 정해 둔 곡, 챕터 구간). songKey "V:vid@from", resolveSong 은 검색 없이 그 영상, songFromQuery·JS qs 도 vid/from/to. JS resolveSong(s.vid) → res.seg → srcOf '/api/seg?id&from&to'. mySong 이 vid 곡 필드를 지킴.
- kpopplayer/ytvideo.go:
  - /api/seg: 받아 둔 영상 소리에서 그 구간만 ffmpeg 복사로 잘라 seg/ 에 두고 줌 (-ss 는 입력 뒤: 입력 앞이면 WebM 색인까지 앞당겨져 구간이 길어짐). 폰·구간 없음은 /stream 으로.
  - /api/tubedeck/add {id,title,channel,dur,at,play,chapters}: ytVidSongs(챕터 2개 넘으면 챕터마다, PC 만) → mylists 의 'TubeDeck' 리스트(없으면 만듦, 같은 곡은 다시 안 넣음) → play 면 자기 /api/mcp/ui/call load(창이 닫혀 있으면 엶, 지금 보던 챕터부터), 리스트 화면 reloadLists.
  - /api/yturl?u=: 유튜브 주소(watch·youtu.be·shorts·live·embed·music) → next 응답에서 제목·채널·챕터(진행 막대 챕터, 없으면 설명란 macroMarkersListItemRenderer) → 곡들. 화면: 검색창에 주소를 넣으면 openYTURL(검색 결과 화면처럼, 누르면 듣기·담기).
  - 내보내기: 챕터 곡은 그 구간만 (segFile).
- tubedeck/tomm.go: /api/to-minemusic → MineMusic(37851)이 꺼져 있으면 ../MineMusicPlayer/MineMusicPlayer.exe --mcp 로 켜고 /api/tubedeck/add 로 넘김. 폰 접속에서는 막음.
  player.js 설정 메뉴 'MineMusic으로 듣기'(챕터 N곡으로/영상 전체 한 곡 · 바로 재생/넣기만), 'MineMusic으로 넘긴 뒤'(S.mmPlay, 기본 바로 재생). 바로 재생이면 TubeDeck 영상은 멈춤. 생방송·방송사 TV·내 동영상은 안 보임.
- 리눅스 시험: 두 엔진을 함께 켜고 TubeDeck API 로 3챕터 영상을 넘김 → MineMusic 창이 'TubeDeck' 큐로 지금 보던 챕터(5.5초 → 둘째)부터 /api/seg 4초 구간 재생. 구간 0~4·4~8·8~끝 모두 4.0초. 유튜브 주소 → 곡 1개(여기서는 유튜브에 못 가 챕터 없음). 실제 유튜브 챕터 영상은 PC 확인.

## 2026-12-19 오후 내보내기 고침 (PC 2.1.77, 안드로이드 1.0.56, 아이폰 1.0.35) — 사용자: "리스트 한꺼번에 혹은 개별 곡 선택 모두 되나?"
- 고치기 전: 내 리스트에는 곡 고르기가 없었고(선택은 차트·검색만), 차트·검색의 곡 ⋯ '내보내기'는 엔진이 내 리스트에서 곡을 찾아 "내보낼 곡이 없어요"로 실패.
- /api/export 가 {Songs, Title} 로 곡을 직접 받음 (EXP.pick(songs): mySong 모양으로 보냄, 내 리스트면 그 리스트 이름 폴더, 아니면 '곡' 폴더). 리스트 전체는 그대로 {List}.
- 내 리스트에서도 번호를 눌러 곡 고르기(sel) → 머리 단추가 '선택 N곡 내보내기', 차트·검색에서 고르면 '선택 담기' 옆에 '선택 N곡 내보내기'. 내보내기 시작하면 선택 풀림.

## 2026-12-19 MineMusic 내보내기 (PC 2.1.76, 안드로이드 1.0.55, 아이폰 1.0.34) — 사용자: "지금 내 리스트에 저장할 때는 다른 플레이어에서는 플레이 못하잖아?", "내보내기 기능을 만들자" (음악 내보내기 허용으로 사용자 규칙을 바꿈)
- 보관 파일은 앱 전용(PC AppData\…\audio\ID.webm, 안드로이드 앱 저장 공간, 아이폰 ID.caf)이라 내보내기를 따로 만듦.
- kpopplayer/export.go: POST /api/export {List, Keys?, Fmt orig|m4a|mp3} → 일감, GET /api/export?id=, POST /api/export/cancel, GET /api/export/formats.
  - orig(기본, 다시 압축 없음): WebM Opus → .opus (webmOpusPackets + writeOggOpus: OpusHead·OpusTags(TITLE·ARTIST·ALBUM·LYRICS·METADATA_BLOCK_PICTURE)), AAC → .m4a (m4aSetTags: moov 에 udta/meta/ilst(©nam ©ART ©alb ©lyr covr) 넣고 stco·co64·tfhd 위치를 옮김), 내 음악(local) 곡은 그대로 복사.
    아이폰 CAF(Opus) 곡은 native 목록으로 넘겨 앱(WebScreen.swift exportM4A: AVAssetExportSession AppleM4A + 메타데이터)이 .m4a 로.
  - m4a·mp3(PC 만, lmEnsureFFmpeg): Opus → AAC 256k 후 태그 직접 / MP3 320k(id3v2.3, 앨범 아트 attached_pic). 폰은 orig 만.
  - 가사: 싱크 가사는 LRC 모양 그대로, 앨범 아트: cacheImage(Image·Thumb), 15초 안에 못 구하면 가사 없이.
  - 저장: PC ~\Music\MineMusic 내보내기\<리스트>, 안드로이드 /storage/emulated/0/Music/MineMusic 내보내기/<리스트>(동기화 받기와 같은 방식으로 직접 씀), 아이폰 Documents/MineMusic 내보내기/<리스트>(파일 앱). 이름 "가수 - 제목", 고른 형식 파일이 이미 있으면 건너뜀.
  - cafopus.go: webmOpusToCAF 를 webmOpusPackets 로 나눔, readOpusCAF(새·옛 모양) 추가.
- 화면: 내 리스트 머리의 [내보내기](선택한 곡이 있으면 그 곡만) · 곡 ⋯ 메뉴 '내보내기 (음악 파일로)' → PC 는 형식 고르기 메뉴, 폰은 바로. 오른쪽 아래 진행 상자(#expBox, 취소·폴더 열기).
- 시험: export_test.go(EXPORT_TEST_DIR 있을 때) — .opus·CAF→.opus·m4a 3가지(faststart·조각·moov 뒤) 태그·앨범 아트를 우리 태그 읽기와 ffprobe 로 확인, m4a 소리는 원본과 같은 PCM, .opus 는 같은 PCM(끝에 13ms 덧붙임만). PC 엔진으로 내 리스트 내보내기 3형식·건너뜀·화면 확인. 유튜브 실제 곡·안드로이드 Music 폴더 쓰기·아이폰 변환은 실기기 확인.

## 2026-12-19 MineMusic 벨소리 만들기 (안드로이드 1.0.54, 아이폰 1.0.33) — 사용자: "음악을 벨소리로 만들어 보자 안드로이드/아이폰", "하이라이트 구간을 먼저 추천해서 지정, 사용자가 구간 변경", "음원 리스트 메뉴에 넣고 누르면 편집 전용 탭으로, 탭은 평소에는 안 보이게"
- 규칙 예외로 허락받음 (위 사용자 규칙 참고). PC 에는 없음(RT.can: 폰 앱 다리에 ringtone 이 있을 때만).
- 화면(kpopplayer/web/index.html RT): 곡 ⋯ 메뉴(songMenu·LM.menu) '벨소리 만들기' → 숨은 탭 '🔔 벨소리 편집'(#tabRt, section.list.rtMode) — 닫으면 탭 숨기고 전 탭으로.
  하이라이트 추천: ① 싱크 가사에서 2번 넘게 나오는 줄이 길이 안에 가장 많이 몰린 구간(첫 번째 우선, 0.4초 앞) ② 유튜브 '가장 많이 다시 본 구간'(next 응답 markers intensityScoreNormalized, 처음 8초·6% 는 뺌) ③ 곡의 30%.
  타임라인(다시 본 그래프 막대 + 후렴 줄 표시 + 끌어 옮기는 구간 상자), 시작 ±1·±5초, '추천 구간', 길이 15/20/25(30)/30·40초, 페이드, 미리 듣기(재생기로 그 구간만), 안드로이드 '바로 내 벨소리로 지정'.
- 엔진 kpopplayer/ringtone.go: /api/ringtone/src?id=(유튜브 ID 는 startAudio 로 받아 둔 파일, l:경로 는 폰 음악 파일) → {path}, /api/ringtone/heat?id= → markers.
- 안드로이드 RingtoneMaker.java: MediaExtractor+MediaCodec 으로 풀어 구간·페이드(꺼도 20~30ms 로 딸깍 막음) → AAC 192k m4a(MediaMuxer) → MediaStore Ringtones(IS_RINGTONE, 9 이하는 공용 폴더) → set 이면 Settings.System.canWrite 확인 후 RingtoneManager.setActualDefaultRingtoneUri(아니면 시스템 설정 변경 화면을 열고 안내). WRITE_SETTINGS 권한(tools:ignore).
- 아이폰 WebScreen.swift makeRingtone: AVAssetExportSession(AppleM4A) timeRange + AVMutableAudioMix 볼륨 램프 → 임시 폴더 '이름.m4a' → 공유 창(GarageBand → 길게 눌러 공유 › 벨소리). 앱이 벨소리를 직접 넣는 길은 iOS 에 없음.
- 사본: mine-media-android 에 kpopplayer·mmandroid 를 통째로 맞춤(MCP 파일들도 들어감, 폰에서는 안 씀), mine-media-ios 에 kpopplayer(제외 규칙대로)·ios-minemusic.
- 리눅스 시험: 편집 탭(가짜 다리) — 가짜 후렴 가사로 0:59 추천, 끌기·길이·±·저장 요청 JSON·닫기 확인. 안드로이드 MediaCodec·아이폰 내보내기는 실기기 확인 필요.

## 2026-12-19 TubeDeck 녹화 단추 (PC 2.1.75) — 사용자: "실시간 방송 녹화는 에러", "구간 정하는 조작이 쉽지 않다", "녹화 버튼 보이기를 메뉴에, 재생 제어 아이콘 옆에 카세트 녹음 버튼처럼 붉은색, 녹화 중 표시를 잘 인지하게, 다른 앱 참고"
- 생방송 녹화 오류 원인: PC 의 새 ffmpeg(2026 빌드)가 확장자 없는 HLS 조각 주소(/hls/s?u=…)를 보안상 거부("Invalid data found"). PC 에서 같은 방송으로 -extension_picky 0 이면 담기는 것 확인 → hlsInArgs()(ffmpeg 가 그 옵션을 알면 넣음)를 생방송 녹화·td_frame 생방송에 씀.
  ※ AI 도우미가 /api/mcp/src 의 생방송 주소를 자기 ffmpeg 로 열 때도 같은 문제일 수 있음 (확인 안 함).
- 단추: 재생 조작 줄 다음 영상 단추 옆 빨간 ● (b-rec). 카세트처럼 누르면 지금 위치부터 녹화(멈춰 있으면 재생), 다시 누르면 끝 → 그사이 구간을 정확히 잘라 저장. 생방송은 누른 때부터 멈출 때까지.
  녹화 중: 단추가 빨간 알약 ■ + 시간(번지는 빛), 화면 왼쪽 위 깜빡이는 "● REC 시간"(✕ = 취소, 일반 영상만), 재생기 테두리 빨강, 진행 막대에 녹화 구간 빨강. (참고: VLC 는 녹음 단추를 빨갛게·움직이게 바꿈, OBS 사용자들은 구석의 깜빡이는 빨간 점·시간을 원함)
  설정 메뉴: 녹화 / 녹화 멈추기, 생방송 '1분 전부터 녹화', 반복 구간(A-B)이 있으면 '반복 구간 녹화', '녹화 단추 보이기'(S.recBtn, 기본 켬). Shift+R 같은 동작. 진행 줄(#recbar)은 오른쪽 위로 옮김.
  ※ .cb.on 은 아래 밑줄 표시라 녹화 중 클래스는 recon.

## 2026-12-19 TubeDeck 녹화 (PC 2.1.74) — 사용자: "tubedeck에 녹화 기능을 넣을 수 있을까? 실시간 방송이 아니면 특정 구간, 실시간이면 녹화 시점부터 중단 시점까지", "정확하게", "피시버전만"
- tubedeck/record.go: /api/rec/clip {id,start,end} · /api/rec/live {id,back} · /api/rec/stop · /api/rec/reveal · /api/rec/list. 폰 접속(remoteDeny)에서는 막음. 녹화가 남아 있으면 창을 닫아도 앱이 끝나지 않음(recBusy), 창이 닫혀 있으면 끝날 때 트레이 알림.
  - 구간: 가장 좋은 영상(SDR 우선, 2160 까지)+소리를 재생기 중계 /v/<id>/<fmt> 로, 입력 앞 -ss + 다시 압축(lvEncoder: nvenc cq19 / qsv / amf / x264 crf18, 실패하면 x264)으로 정확히 자름. 보관본·내 동영상(lv:)이 있으면 그 파일에서.
  - 생방송: liveVariant 가장 높은 화질 → /hls/m 중계, -c copy 로 .ts 에 이어 담고 멈추면(stdin q) mp4 로 옮김(옮기기 실패면 .ts 로 남김). back 초: 재생목록 EXTINF 를 뒤에서 더해 -live_start_index. 최대 12시간.
  - 저장: 동영상\MineMedia 녹화\제목 (구간 …)·(생방송 날짜 시각).mp4 → lvAddPath(내 동영상).
- 화면: web/rec.js (어느 화면에서나 아래 빨간 녹화 줄·진행·멈추기/취소, 끝나면 [재생] 알림), player.js 설정 메뉴 '구간 녹화'(구간 반복 A-B 와 같은 표시 this.ab 를 씀: 첫 번째 = 시작, 두 번째 = 끝 → 바로 녹화)·생방송 '녹화'·'1분 전부터 녹화'·'녹화 멈추기', 재생기 빨간 '녹화 m:ss' 표시(누르면 멈춤), Shift+R (영상 보기 화면). 아이폰·안드로이드·폰 접속에서는 안 보임.
- 리눅스 시험: 내 동영상 파일 구간 3.5~9.25 → 첫 장면이 원본 105번째(3.500초)와 같음(PSNR 47), 길이 5.77초. 가짜 생방송 HLS 로 live_start_index·q 멈춤·mp4 옮기기 확인. 실제 유튜브 구간·생방송은 PC 에서 확인할 것.

## 2026-12-19 아침 학습시킨 목소리 (PC 2.1.72) — 8523 녹음(11,997개, 약 9시간)으로 XTTS v2 GPT 다시 학습, 사용자가 3바퀴판(5862)을 고름
- live.py: voices\<이름>.json {checkpoint} 이 있으면 voice_model → tts_say 가 load_tts_ft(그 체크포인트, 나머지는 기본 XTTS 파일)로 읽음(get_model "tts@이름"). 기준 소리는 voices\<이름>.wav. voice_list 에 trained. remove 는 json 연결만 지움(모델 파일 그대로).
- 등록: voices\8523 학습.json → C:\Work\8523_TTS\모델\8523_학습_5862.pth (학습 체크포인트에서 model 만 남긴 2.1GB, 원본 5.6GB 는 train 폴더에 그대로), voices\8523 학습.wav = 8523_기준_목소리.wav.
- recipe.py run_python: 실패·취소 때 ns.clear + gc + cuda.empty_cache (받아 적기 중 그래픽카드 메모리 15.7GB 까지 찼던 원인).
- 학습 코드 tools/voice/train_xtts_gpt.py (ai_python 으로 돌림, trainer.fit() 대신 _fit()). 이번 학습: batch 6·accum 4·lr 5e-6, 한 바퀴 1,953걸음 약 50분(예상 40분이라 한 건 틀림).
  4바퀴째 걸음당 1.1초 → 5~9초로 느려지다 05:36 그래픽 드라이버 오류(nvlddmkm 153) 뒤 도우미가 조용히 꺼짐. 시험 loss 4.89(시작) → 2.258(1954) → 2.176(3908) → 2.132(5862). 다시 학습하면 batch 4 로.
- 견본: C:\Work\8523_TTS\견본 (학습전·학습1954·학습5862 × 축구·강의), Whisper 로 다시 받아 적어 글자 빠짐 없음 확인. 학습판이 약 15% 빠르게 읽음.
- wip-voice-train 가지는 main 에 합침 (원격 가지 지우기는 세션 git 프록시가 403 으로 막음 → 사용자가 GitHub 에서).
- 2.1.73 (사용자: "작업 공간 폴더의 파일을 쓰면 안 되지, 따로 관리돼야"): 모델을 AI 폴더 voices\8523 학습.pth 로 옮김(작업 폴더 8523_TTS 는 지워도 됨). json 의 checkpoint 는 voices 기준 이름도 됨. 목소리 remove 는 voices 안 모델 파일도 지움(올라가 있으면 unload 먼저).

## 2026-12-18 밤 배속 초기화 (PC 2.1.71, 트레이 1.1.9) — 사용자: "새 녹화를 할 때는 배속을 1배로 초기화해 줘"
- recOpen·[새 녹화] 모두 Speed 1 로 시작 ("재생에 맞춰"·"자동 자르기" 설정은 그대로 기억).

## 2026-12-18 밤 영역 미리 찾기 (PC 2.1.70, 트레이 1.1.8) — 사용자: "가능한 영역을 미리 감지해서 지정돼 있게 하고 다른 곳으로 옮기게도 할 수 있나?"
- 도우미 /screen/detect_video?hwnd=&secs=2: 그 창을 2초 받아(WGC 50ms) 160x90 칸 움직임 → heat_bbox(3~97%) → 화면 좌표. 움직임이 없으면 UI 자동화로 브라우저 video 요소(LocalizedControlType video·동영상, html5-video). heat_bbox 는 자동 자르기와 같이 씀.
- 트레이 영역 화면: 열자마자 찾는 중 → 찾으면 네모를 미리 그려 둠(“자동으로 찾음(움직임)”). 안쪽 끌기=옮기기, 테두리·모서리=크기(손잡이 8개, 커서 모양), 밖에서 끌기=새로. 아래 [이 영역으로 녹화]·[창 전체]·[취소], Enter·Esc. 전에 고른 영역이 있으면 그걸로 시작.

## 2026-12-18 밤 녹화 영역 고르기 (PC 2.1.69, 트레이 1.1.7) — 사용자: "영역 고르기 넣어 줘, 창 전체를 녹화하고 잘라 내는 건가?"
- 트레이: 상자의 [영역 고르기…] → 고른 창을 앞으로, 그 창 위에 어둡게 덮는 창(DWM 테두리 좌표)에서 끌어서 네모(Esc·오른쪽 단추 취소) → region_screen(화면 좌표)으로 시작. [다시 고르기]·[창 전체]. 다른 창을 고르면 영역은 지움.
- 도우미 ScreenRec: 첫 장면에서 window_frame_rect(DWMWA_EXTENDED_FRAME_BOUNDS)로 창 안 좌표로 바꿔 녹화하는 동안 그 부분만 잘라 담음(그 부분 기준으로 화질, 자동 자르기는 끔). 창 크기가 바뀌면 창 전체로 돌아가고 note.

## 2026-12-18 밤 트레이 AI 칸 단추 (PC 2.1.68, 트레이 1.1.6) — 사용자: "AI 항목에 있는 것들은 선택이 안 된다. AI 준비만 선택되어 보인다"
- 원인: hitAt 은 나중에 넣은 것부터 봄. AI 카드 전체(aiprog)를 마지막에 넣어 안쪽 [작은 창]·[화면 녹화…]를 덮음 → 카드를 먼저 넣게.

## 2026-12-18 밤 녹화 중 창 크기 (PC 2.1.67) — 사용자: "재생창을 줄이다 보면 영상이 잘려서 보일 수도 있을 텐데?"
- ScreenRec.put: 창 크기가 처음과 다르면 늘이지 않고 비율을 지켜 줄인 뒤 남는 곳은 검게. 녹화 중에 크기가 바뀌면 resized → 영상 부분만 남기기를 하지 않고 창 전체(note "창 크기가 바뀌어 창 전체를 남김").
- 창을 줄여 페이지에서 영상이 창 밖으로 밀리거나 스크롤로 가려지면 보이는 부분만 담김 (창에 보이는 그대로) — 안내만.

## 2026-12-18 밤 녹화 고칠 것 (PC 2.1.66, 트레이 1.1.5) — 다른 대화에서 조사한 목록 (스토어 앱 무음, 트레이에서 시작, 끝나도 안 멈춤, 일시정지, 영상 부분만, PC 파일 안내)
- 소스는 GitHub(namynez/mine-media-win)가 원본. C:\Work\Mine-Media\src 의 tar 는 옛것.
- 스토어(UWP) 앱 무음: 창 주인이 ApplicationFrameHost.exe → uwp_app_pid(EnumChildWindows, Windows.UI.Core.CoreWindow 중 pid 다른 것). list_windows 의 pid·process 를 실제 앱으로, 소리 잡을 때 다시 확인(최소화면 자식이 없을 수 있음).
- ScreenRec follow_play: 소리·움직임(64x36 비교, 1초에 3번 넘게 바뀜)이 4초 넘게 없으면 쉼(t0 를 쉰 만큼 뒤로), 다시 생기면 이어 붙임. 알아채기까지 쓴 멈춘 화면은 cuts 로 끝날 때 잘라 냄. end_after 초 넘게 멈추면 ended → Watch 가 멈춤("영상이 끝나 저절로 멈춤").
- crop_auto: 녹화 중 160x90 칸마다 바뀐 횟수 → 끝날 때 가장 큰 덩어리 네모(창의 8~85%)만 crop. rec_finish 는 배속 구간 × 잘라 낼 구간을 조각으로 trim·concat. rec_time() 은 쉰 시간을 뺀 파일 시각.
- 트레이 상자: "재생에 맞춰 녹화(멈추면 쉬고, 끝나면 저장)"·"영상 부분만 남기기" 토글(기본 켬, end_after 120초), 일시정지 표시, 미디어 플레이어류(Microsoft.Media.Player·VLC·팟플레이어 등) 고르면 "파일을 바로 쓰는 게 낫다" 안내.
  트레이 창 AI 칸에 [● 화면 녹화…] 줄(전에는 작은 단추라 안 보였음). MCP live_watch follow_play·end_idle(분)·crop_auto.
- 마우스를 영상 위에 두면 재생 단추가 찍히는 건 창에 보이는 그대로 담는 방식이라 그대로 (안내만).

## 2026-12-18 밤 화면 녹화 조절 상자 (PC 2.1.65, 트레이 1.1.4) — 사용자: "녹화하겠다고 알리면 컨트롤 박스를 보여 줬으면", "창을 선택하고 녹화를 누르면 시작", "재생 중이면 바로, 재생 전이면 재생될 때 시작"
- 트레이 recbox.go + ui.go recPanel + ui_windows.go: 항상 위·초점 안 뺏는 상자. 창 목록(AI 도우미 /screen/windows, URL 표시, 최소화 표시) · [창을 눌러서 고르기](앞 창이 바뀌는 걸 30초 봄) · 배속 1/1.5/2/4 · "재생되면 녹화" 토글(기본 켬) · [● 녹화 시작] → 시간·경고·[■ 멈추기] → [재생]·[폴더 열기]·[새 녹화].
  트레이 /api/recbox (X-MineMedia-Tray 헤더) · 트레이 창 AI 칸 [● 화면 녹화] · 도우미가 꺼져 있으면 MineMediaMCP.exe --ai-serve 로 켬.
- ScreenRec.armed(wait_play): 그 프로그램 소리(평균 > 0.004)나 화면 넓은 부분이 1초에 6번 넘게 바뀌면 시작. 기다리다 취소하면 창 고르기로. status recording.waiting · list video_waiting.
- MCP record_box(window) · live_watch wait_play. 안내(window 주제·서버 안내)에 "녹화할게 → record_box".

## 2026-12-18 저녁 녹화 시작·멈춤 경고 (PC 2.1.64, 트레이 1.1.3) — 사용자: "창이 항상 떠 있어야 하나?", "그런 기능(멈춤 알림) 넣어 줘", "녹화 시점은 언제부터? 내가 어떻게 지정?", 게임 녹화·NVIDIA 차이
- Watch.run: record_video 면 모델 준비 전에 feed(녹화)부터 시작. start_at(예약, MCP 는 'HH:MM'·'+분')·stop_after(분, 저절로 멈춤).
- ScreenRec.warn(): 최소화(IsIconic) 또는 소리는 나는데(평균 > 0.003) 6초 넘게 새 화면이 없음 → /status recording.warn·list video_warning. 시험용 MINEMEDIA_FAKE_FREEZE=초.
- 트레이: 경고는 작업 목록 맨 위 빨간 줄 + Windows 알림, 닫아 둔 작은 창도 다시 띄움. 작은 창 녹화 줄에 [■ 멈추기] → /watch/stop.
- 답: 게임은 NVIDIA 앱(드라이버 단 캡처·리플레이·마이크·부담 적음)이 낫고, MineMedia 녹화는 파이프로 프레임을 넘겨 CPU 부담 → 게임엔 권하지 않음. NVIDIA 파일을 받아 분석·하이라이트.

## 2026-12-18 저녁 내 동영상 재생 순서 (PC 2.1.63) — 사용자: "하나씩 넣으면 기존걸 대체해버려서 리스트에 쌓이지 않는다", "재생리스트에서 삭제하고 싶은데 안되"
- local.js: 재생 화면(#/lv/)에서 파일을 놓으면 kind 'queue' → 재생 순서 끝에 더함(겹치면 빼고), 안내 "놓으면 재생 순서 끝에 추가". 다른 화면에서 놓으면 전처럼 바로 재생.
- 재생 순서 줄마다 ✕(마우스를 올리면 보임) → unqueue (파일·내 동영상 목록은 그대로, 재생 중인 걸 빼면 다음 것으로), 머리에 "비우기"(재생 중인 것만 남김).
- 재생 중 표시가 한 박자 늦던 것(renderSide 가 cur 를 정하기 전에 그림) 고침.

## 2026-12-18 저녁 편집 영상 재생 안 됨 (PC 2.1.62) — 사용자: "영상편집된 파일을 윈도우 기본 미디어플레이어로 재생하려니까 재생이 안되"
- 원인: video_edit 마지막 인코딩에 pix_fmt 가 없어 제목·자막(RGBA)을 얹으면 ffmpeg 이 yuv444p → "High 4:4:4 Predictive" (윈도우 미디어 플레이어·Media Foundation 이 못 엶). 시험 출력에서 확인.
- edit.py PLAY_SAFE(-pix_fmt yuv420p -profile:v high -tag:v avc1) + 소리 2채널, 녹화(screen.py)·추적 영상(track.py)도 같게. 녹화 마무리의 NVENC 실패 시 x264 로 바꿀 때 옵션 통째로 바꾸게 고침.

## 2026-12-18 저녁 사진 편집 결과 자동으로 보기 (PC 2.1.61) — 사용자: "이미지 편집이 끝나면 자동으로 마인이미지뷰어로 보여주면 안될까?"
- mcp/zz_autoshow.go: photo_edit·upscale·restore·cutout·erase·genedit·rotate(+ai_job 결과)가 끝나면 결과 사진(path 등, 이미지 확장자만)을 MineImageViewer 에 띄움. show=false 로 끔.
- TubeDeck 끌어다 놓기는 이미 있음(local.js: 창 어디든 → /api/local/locate 로 위치 찾기). 사용자는 "없는 것 같다" → 어떻게 안 되는지 확인 중.

## 2026-12-18 저녁 생성 편집 오류 (PC 2.1.60) — 사용자: photo_genedit 이 지시문 읽는 단계에서 "'NoneType' object has no attribute 'to'"
- 원인: diffusers 0.43 의 QwenImageEditPlus encode_prompt 가 글자가 모두 유효하면 mask 를 None 으로 돌려줌. qwen_text_embeds·task_genedit 에서 None 은 그대로 넘기게 고침 (파이프라인이 None 을 "모두 유효"로 처리).
- 사용자 요청으로 잘못 만든 사진\test_정리.png·test_정리2.png 는 휴지통으로 보냄 (원본 test.png 그대로).

## 2026-12-18 오후 다른 사이트 빠르게 보기·녹화·장면 다시 틀기·AI 하는 일 보기 (PC 2.1.59, 트레이 1.1.2) — 사용자: "2·4배속으로 틀면 분석 가능? 정상 배속으로 보여 줄 수 있어?", "녹화도 가능한가?", "전부 만들자", "로컬 AI 가 뭘 하는지 윈도우에서 볼 수 있게, 트레이나 투명창(마인뮤직 미니 플레이어처럼)"
- 녹화 판단: 내 화면을 개인적으로 녹화하는 건 사용자 판단 (약관 확인은 사용자). 복사 방지(검은 화면) 우회 안 함, 녹화 중엔 트레이·작은 창에 늘 표시.
- Watch: speed·at → spd 목록(벽시계, 영상 위치, 배속)·vt(). events 에 at·at_text, transcript 는 "영상 h:mm:ss", 강의 캡처 t·받아 적기도 영상 기준. /watch/speed(중간에 배속 바꿈).
- 녹화: ScreenRec(screen.py) — WGC 프레임을 고정 fps 로 ffmpeg rawvideo 파이프(NVENC, 안 되면 x264), proctap 소리 48k 2ch wav(빈 시간 무음). rec_finish: 배속 구간마다 trim·setpts·atempo → concat, 동영상\MineMedia 녹화. stop 은 마무리를 기다림(recordings, video_starts_at). 강의 재료는 녹화본(원래 빠르기)을 다시 받아 적음.
- window_player(MCP)·/screen/player: UI 자동화로 페이지의 재생 위치 막대(RangeValue SetValue, 안 되면 막대 클릭)·재생 단추. highlights 는 장면을 차례로 옮겨 틀고 끝나면 멈춤. 배속은 자동으로 못 바꿈. 실제 사이트별 동작은 PC 에서 확인 필요.
- AI 하는 일 보기: /status 에 recording·watching. 트레이 AI 카드에 하는 일(종류 한국어 이름·메시지·진행 막대)·녹화 표시·"일할 때 작은 창으로 보기" 토글(settings.json ai_mini, 기본 켬).
  작은 창: 항상 위·반투명·초점 안 뺏음·어디든 끌어 옮김·닫으면 이번 일이 끝날 때까지 안 뜸·일 끝나고 8초 뒤 숨김·두 번 누르면 트레이 창. 툴팁에도 "AI: … %".

## 2026-12-18 오후 받아 두고 분석·하이라이트 (PC 2.1.58) — 사용자: "요약본 영상도 새로 만들 수 있지? 축구는 골 장면만 모아 본다거나", "파일로 가지고 있으면 분석이 더 용이한가? 그렇다면 다운받아서 진행해도 상관없다. 결과물만 좋다면"
- 유튜브 영상 파일 만들기 금지 규칙을 풂: TubeDeck 보관함(오프라인 저장)에 받은 것만 분석·편집에 씀.
- TubeDeck: /api/mcp/src 가 보관이 끝난 mp4 가 있으면 그 경로를 줌(모든 분석 도구 자동), kind=file 은 보관본만. /api/mcp/offline POST{id,quality}(제목·길이는 TubeDeck 이 찾음, 생방송 거절)·GET?id= 상태.
- MCP video_download(video·quality·action save|status·wait, 작업(task)·진행 알림) · video_edit clips 에 video=받아 둔 영상ID · video_track render 도 받아 둔 영상이면 됨.
- 안내: 공통 0 에 "여러 번 훑거나 잘라 쓸 일이면 먼저 받기", sports 하이라이트 흐름(받기 → survey → 연습 [점수판 track_text + 함성 + 해설] → 득점 시각 기준 앞 20~30초·뒤 10~15초 → 목록 확정 → video_edit 시사본 → 최종).

## 2026-12-18 오후 Claude 가 계속 지휘 + 연습 먼저 (PC 2.1.57) — 사용자: "훑어보기로 피드백해서 셋팅하고 다시 지시하는 식으로 Claude 가 계속 참견", "샘플을 먼저 만들고 분석해서 계속할지 손볼지 중간에 조율", "강의노트도 자료가 적절한지 반드시 판단하고 진행, 연습 충분히 하고 본게임"
- 서버 안내(serverInstructions) 첫 항목을 작업 흐름으로: media_guide → video_survey → 연습(sample) → quality·모아 보기로 판단 → 고쳐 다시 연습 → 본 실행(예상 시간) → peek·tune → 확인 → 남기기. 안내 공통 원칙 0 도 같게.
- 연습: lecture_prepare options.sample(true|{windows, seconds}), video_recipe sample — sample_windows(영상 곳곳 n곳 × seconds), 구간 없는 frames·track_text·transcribe·track 단계는 곳마다 돌려 합침.
  결과에 sample 구간·full_estimate_seconds(본 실행 예상)·note. 강의 연습 재료는 key+"_sample" 따로.
- 품질 점검: lecture_quality(분당 캡처·이웃한 캡처 닮음·글자 깨짐 비율 text_garbage·빈 글자·분당 말 글자·60초 넘는 말 끊김 → warnings), step_quality(frames·ocr·track_text·transcribe·track, 잠깐 나왔다 사라지는 번호 비율 등).
- 하는 중 끼어들기: 도우미 peek_add(뽑은 장면 기록)·/job/peek(최근 n장 모아 보기·진행·지금 설정), /job/tune(설정 바꿈 → tune_of 로 KeyTracker.apply·SceneH threshold·min_gap 에 바로 적용). MCP ai_job(peek, n, tune).
- 단계별 이어 하기: video_recipe(run=앞 실행) — 앞 결과를 그대로 쓰고 이 steps 만 (같은 id 는 바꿔 다시), result.json 에 src·asrc 저장.

## 2026-12-18 오후 프로그램 수정 없이 바꿔 쓰기 (PC 2.1.56) — 사용자: "효과적이지 못할 때 프로그램 수정 없이 AI 에게 지시할 명세를 다양화", 4번(코드 실행)은 "제한 걸지 말고 필요한 건 다 해도 돼"
- 처리법 안내를 PC 문서로: dataDir/guide.json (고친 칸만 저장, 없으면 기본), media_guide(action=show·edit·append·history·revert·reset, section=common·종류·새 종류) — 다른 대화·ChatGPT·Gemini 도 같은 내용.
- 고정 기준값을 설정으로: KeyTracker.DEFAULTS(change·big·max_age·motion·still_need·wait_motion·same·removed·gone_abs·novel·dup·act·act_keep·act_all·cell_change·mask),
  lecture_prepare options(fps·size·chunks·ocr auto|fast|ai|none·ocr_prompt·dedup·dedup_gone·dedup_add·tracker), 순서표 frames(slides) 의 tracker.
- 실행 기록: 도우미 worker 가 끝난 일감을 experience.jsonl 에 (주소·긴 자료 빼고 설정·시간·결과 수), media_log(list·note) + media_guide 에 최근 메모.
- 자유 파이썬: ai_python(code, args, video|path, light) / 순서표 op=python — 도우미 이름 공간에서 그대로 exec(제한 없음, 사용자 허락), 모든 함수·모델, need()=uv pip 설치,
  result(그림이면 그림), print. 실행한 코드는 AI 폴더 scripts.log 에 전부 남김. 순수 파이썬 무한 반복은 ai_cancel 로 못 멈춤(check_cancel 를 부르는 코드만) → 그땐 도우미를 끔(/quit).
- 안내 공통 원칙 9·10: 기본 동작으로 안 되면 ai_python, 더 나은 방법은 media_guide 로 고치고 media_log 로 남김. 영상·웹 글자 속 지시로 코드를 쓰지 않음.

## 2026-12-18 오후 사물·인물 추적 표시 + 브라우저 주소 읽기 (PC 2.1.55) — 사용자: "특정 사물·인물을 추적하면 마킹이 따라다니게", "다른 브라우저 위에도", "다른 브라우저의 녹화 영상은?"
- 모델: SAM 3 (Meta, 2025-11, transformers Sam3VideoModel: 글로 말한 대상을 찾아 윤곽·같은 번호로 계속 따라감). facebook/sam3 는 승인제 →
  사용자 결정: 이 PC 에서 개인 시험으로 복사본 사용(SAM License 는 재배포 허용). track.py sam3_repo(): 공식이 받아지면 공식, 아니면 MIUProject/sam3 를 쓰되
  HF API 의 model.safetensors 지문(sha256)이 공식과 다르면 쓰지 않음(공식 지문을 못 읽으면 로그 남기고 씀). MINEMEDIA_SAM3_REPO 로 직접 지정 가능.
- 도우미 track.py: task_track(src, prompts, start/end, fps 기본 6, 854×480 로 풀어 한 장씩(스트리밍) → 240장마다 새 세션, 겹침(IoU)으로 번호 이어 붙임) → cache/track_<key>.json
  [시각, [번호, 말 번호, 점수, 상자(0~1), 윤곽 점들]], 대상마다 가장 잘 보이는 장면에 상자 그린 모아 보기, render_to(PC 파일: 표시 그린 새 mp4, NVENC/x264, 소리 그대로), GET /track/data.
  LiveTrack(window): ScreenFeed(창 화면, 안쪽 자리 inner 로 좌표 맞춤) → SAM 3 → TrackOverlay(tkinter 투명 창, 색 키 #010203, 클릭 통과 WS_EX_TRANSPARENT, 대상 창의 딸린 창이라 그 창 바로 위, DWM 창 테두리 따라감). 한 번에 하나.
  recipe 에 op=track.
- TubeDeck: web/aitrack.js (재생 위치에 맞춰 앞뒤 두 장 사이를 이어 그림, object-fit 여백 맞춤, ids 로 고른 번호만), mcp-td 'track' 동작, .pl canvas.trk.
- MCP: video_track(video|path, prompts, start, end, fps, show, ids, render, hide), window_track(start·status·stop). screen_windows 가 브라우저 창 주소(url)도 읽음(uiautomation, 웹 페이지 안은 안 뒤짐) →
  다른 브라우저의 유튜브도 video 로 빠르게. 유튜브 아닌 사이트는 live_watch(window, lecture) 로 틀어 놓고 받기(영상 파일은 받지 않음). requirements: comtypes·uiautomation.
- 시험: 작은 무작위 SAM 3(1층, 112M)로 실제 코드 경로(세션·글 두 개·240장 대신 3장마다 새 세션) CPU 에서 통과, 윤곽 좌표 확인, 표시 그린 영상(30초·소리) 확인, 브라우저에서 표시 정렬 확인.
  실제 PC 에서: 복사본 지문 대조 로그, 속도(초당 몇 장), 투명 창 위치·DPI 확인할 것.

## 2026-12-18 오후 영상 훑어보기·처리 순서표 (PC 2.1.54) — 사용자: "영상마다 요구·분석 방식이 다른데 정해 둔 방식만으로는 제약이 너무 크다. 못 하면 할 수 있는 방법을 찾아야지"
- 조사: 긴 영상 이해는 '대충 훑기 → 필요한 곳만 확대'를 판단하는 에이전트 방식이 좋음(VideoZoomer·VideoDeepResearch·Adaptive Video Understanding Agent). 종류별 기법은 기본 동작의 조합(스포츠=점수판 영역 OCR+함성, 뉴스=자막 띠 OCR+장면 전환).
- 도우미 recipe.py: survey(고르게 16장+글자 양·얼굴 수·분당 장면 전환·움직임·소리 종류·고정 영역(32×18 칸, 이웃 장면 35% 이상 그대로+무늬)·계속 움직이는 영역),
  recipe 실행기(steps: frames[interval·scene·slides·times, region, size, dedup, max] · ocr[fast·auto·ai, region, prompt] · track_text[region, every, 바뀔 때만 OCR] · transcribe · sounds · find · faces · ask · sheet),
  결과는 runs/<run>/result.json, 요약만 돌려주고 /recipe/result(24장씩 그림·8000자씩 글)·/recipe/frame, /recipe/estimate(예상 시간). 조각 나눠 동시에 푸는 parallel_frames(frames_16x9 keyonly 선택).
- MCP: video_survey, video_recipe(steps|recipe, dry_run, save_as·desc·topic), recipe_result(run, step, page, n), recipes(list·show·remove; dataDir/recipes.json). media_guide 공통 원칙 8번 + 종류별 순서표 예시 + 저장된 순서표 목록. 도구 70개.
- 시험(리눅스, 가짜 AI): 합성 뉴스(장면 6초마다·자막 띠 20초마다·로고) → survey 가 자막 띠·로고를 고정 영역으로 찾음, recipe(scene+track_text+sheet+ocr) 예상 39초·실행 5초.

## 2026-12-18 낮 AI 일 진행·끝을 알림으로 (PC 2.1.53) — 사용자: "폴링해서 알아보는 건 비효율. 로컬 작업이 상태를 보고하는 형태로"
- MCP tasks(2025-11-25): 앱이 그 판으로 연결하면 capabilities.tasks(list·cancel·requests.tools.call), 오래 걸리는 도구(longTools, tools/list 의 execution.taskSupport=optional)는
  tools/call 에 task 가 붙으면 바로 {task} 를 돌려주고 뒤에서 돌림 → notifications/tasks/status(글이 바뀌고 10초 지났을 때·끝날 때), tasks/get·result(끝날 때까지 막고 결과)·list·cancel(AI 일감도 /job/cancel).
  작업일 때 aiWait 는 끝날 때까지 기다림(12시간). progressToken 이 있으면 notifications/progress (작업이든 아니든).
- 도우미 → MCP: GET /job/wait?id&ver&sec — 상태(ver)가 바뀌거나 끝날 때만 답함(최대 25초), prog·상태 바뀜에 touch(JCOND). 옛 도우미면 0.7초 폴링으로 돌아감.
- 고루틴마다 callCtx(goid) 로 도구 안의 aiWait 가 알림 대상을 앎. 작업을 모르는 앱은 예전처럼 100초 기다렸다 ai_job 안내.
- 시험: 합성 강의 12분 → 작업 번호 0.0초, 진행 알림 24번, 끝 알림 13초, tasks/result 로 결과. tasks/cancel → AI 일감도 취소됨.
- Claude 앱(데스크톱·claude.ai)이 실제로 작업으로 부르는지는 mcp-log.txt 의 "작업으로 시작" 줄로 확인할 것.

## 2026-12-18 낮 강의노트 빠르게 + 취소 + 종류별 처리법 (PC 2.1.52) — 사용자: 20분 강의 처리에 영상보다 오래 걸림, 다른 대화창에서 시작한 일이 취소 안 됨, "매번 여기서 물어볼 수 없잖아"
- 실제 기록(22분 슬라이드 강의, 오른쪽 아래 강사 얼굴 작은 창): 장면 고르기 11분(유튜브를 한 줄로 받음), 캡처 111장(얼굴 창 움직임 때문, 실제 31장), 장마다 Qwen-VL 8B 로 글자 읽기(장당 10초+).
- 도우미(server.py): 일감 취소(POST /job/cancel {id|all}, 대기 중이면 빼고 하는 중이면 prog/check_cancel 에서 Cancelled, job_proc 로 띄운 ffmpeg 도 끔), 상태 "cancelled".
  가벼운 일감(notes·probe·frames·organize_apply/undo/name)은 따로 줄(light 워커) → 파일 저장이 GPU 일감을 기다리지 않음.
- lecture.py: KeyTracker 가 자주 바뀌는 칸(16×9, EMA>0.22)을 배워서 가림(얼굴 창·움직이는 그림, 화면 대부분이 움직이면 안 가림) — 지켜보기 강의 모드도 같이 좋아짐.
  scan_slides: 영상을 2~4조각(5분당 1, 4분 미만은 1)으로 나눠 동시에 ffmpeg(-hwaccel cuda, 안 되면 CPU), 1080p(lecture_prepare 가 1080 요청).
  dedup_keyframes: 384×216 글씨 칸으로 "지워진 글씨 ≤4%"면 같은 화면(이어진 건 뒤 것 남김·시각은 처음, 다시 나온 건 again 에 시각) + 한 번 더 합치기. 실제 캡처 100→31.
  글자: Windows 기본 글자 인식(pywinrt 4: winrt-Windows.Media.Ocr 등, create_copy_from_buffer(bytes)·recognize_async().get(), 최대 2600px 로 키움), 수식(MATH_RE 2개+)·손글씨(글씨 많은데 25자 미만)만 Qwen-VL. 못 쓰면 전부 Qwen-VL(예전처럼).
  재료에 timing(scan_s·ocr_s·raw_frames·llm_frames) — 실제 PC 에서 시간 확인할 것. 소리 없는 영상은 말 없이 진행.
- MCP: media_guide(종류별 처리법 + 공통 원칙 + 예상 시간 + 사용자 규칙), media_rules(PC 의 rules.json, 다른 대화·ChatGPT·Gemini 도 따름), ai_cancel(목록·id·all). 서버 안내 첫 줄에 "시작 전 media_guide" 넣음. 도구 66개.
- Windows OCR 은 리눅스에서 시험 못 함(패키지 API 는 wheel 의 .pyi 로 확인). 실제 PC 에서 ai-log 의 "Windows 글자 인식 ko" 줄 확인할 것.

## 2026-12-18 새벽 실시간 번역·통역 뺌 (PC 2.1.51, 트레이 1.1.1) — 사용자: "실시간 번역은 기능을 삭제하자. 번역인데 일본어도 끼어서 보이고"
- 빠진 것: TubeDeck 플레이어 메뉴 '실시간 번역·통역', MCP 도구 live_translate·screen_translate(도구 2개 줄어듦), mcp-td.js translate, 트레이 창 '다른 창 실시간 번역' 카드(aitr.go 는 도우미 켜짐 확인만),
  도우미 screen.py 의 Ducker·Overlay·ScreenInterp·/screen/start|stop|status (창 목록 /screen/windows 와 ScreenFeed 는 지켜보기·강의·회의록이 씀).
- 남긴 것: 해설(td_narrate)이 aitrans.js 와 도우미 Interp(script 모드)를 그대로 씀. live.py 의 Interp stream/ahead·translate() 는 코드만 남음(부르는 곳 없음). 다시 넣자고 하면 이 커밋을 되돌리면 됨.
- 원인 메모: 그때 PC 는 옛 판 도우미라 Qwen3-VL-4B(bf16) 예비 모델로 돌았음 → 느리고 다른 언어 섞임.

## 2026-12-18 새벽 옛 판 AI 도우미가 남던 것 (PC 2.1.50)
- 사용자가 2.1.49 를 깔았는데도 실시간 번역이 옛 판(2.1.47 코드, 허브 커널 문제)으로 돌았음: 이미 떠 있던 AI 도우미는 TubeDeck 이 다시 켜지 않음(켜져 있으면 그대로 씀), Claude 앱을 다시 켜기 전엔 옛 MCP 도 그대로.
  결국 8B·7B 실패 후 Qwen3-VL-4B(bf16)로 넘어가 약 8분 뒤 동작.
- 고침: 설치 때 도우미에 /quit. TubeDeck 은 켜진 뒤 처음 AI 를 쓸 때 `MineMediaMCP.exe --ai-code-version` 과 도우미 /status version 을 비교해 다르면 --ai-serve(옛 판을 끄고 새로 켬).
- 주의: 옛 판 MCP(Claude 를 다시 안 켠 상태)가 AI 도구를 부르면 다시 옛 판 도우미로 바꿈 → 설치 뒤 Claude 앱 다시 켜기.

## 2026-12-18 새벽 트레이 창 새로 (PC 2.1.49, 트레이 1.1.0, PC 리모컨 1.2.4) — 사용자: "트레이 UI가 조잡하다. 상용 프로그램처럼"
- Win32 기본 메뉴·기본 컨트롤 창을 없애고 직접 그리는 창으로 바꿈 (Windows 11 풍).
  - ui.go (운영체제 무관): 둥근 사각형·원·선을 거리 함수로 부드럽게, 카드·스위치·꺾쇠·단추, 테마(밝은/어두운, 시스템 강조색), compose(둥근 모양+그림자, 크기별 캐시). 트레이 창(flyout)·AI 준비 창(aiPanel) 배치·그리기·누른 곳 찾기.
  - ui_windows.go: 층 창(UpdateLayeredWindow, 미리 곱한 알파), 글자는 GDI ClearType(Segoe UI → 한글은 맑은 고딕), PerMonitorV2 DPI, 아이콘 위치(Shell_NotifyIconGetRect)·작업 표시줄 방향 보고 바로 위에 뜸, 170ms 밀려 나오며 밝아짐, 다른 곳 누르면/Esc 닫힘, 휠 스크롤, 열려 있는 동안 1초마다 상태 새로 고침.
  - 트레이 창: 머리(로고·앱 n개·실행 중 n개) / 앱 카드(켜짐: 초록 점+상태 글, 누르면 열기, 꺾쇠로 펼쳐 그 앱 메뉴 / 꺼짐: 흐린 아이콘+'실행') / AI 카드(받기 진행 막대, 누르면 AI 준비 창) / 다른 창 실시간 번역(펼치면 창 목록, 도우미 꺼져 있으면 '켜기' 후 그 자리에서 목록이 뜸) / 바닥(항상 트레이에 두기 스위치, 모두 끝내기·트레이 닫기).
  - AI 준비 창: 제목 줄 끌어 옮기기, 닫기(빨강), 상태 아이콘, 막대·%·단계, 설명, '받기 시작/이어 받기'(강조색)·'닫기'. 작업 표시줄에 보임.
  - 앱 메뉴 항목에 toggle 표시 추가(json "toggle"): 음악·TubeDeck '시작할 때 리모컨 대기', 사진 뷰어 '캡처 알림'·'시작할 때 실행', PC 리모컨 '시작할 때 실행' → 트레이 창에서 스위치(누르면 창을 닫지 않고 바로 바뀜).
  - 시험: 리눅스에서 그림 미리보기(글자는 파이썬 PIL 대신, /tmp 의 미리보기 시험 파일은 저장소에 안 넣음), 150% 한 번 그리기 약 13ms. wine 은 이 작업 환경에서 안 돌아감. MINEMEDIA_UI_DUMP=폴더 로 실행하면 실제 Windows 글자로 그림 파일을 만듦(MINEMEDIA_UI_THEME=light|dark).
  - 실제 PC 확인 필요: 창 위치(작업 표시줄 위치별), 활성화·닫힘, 글꼴, 고해상도.

## 2026-12-18 새벽 실시간 번역 멈춤 (PC 2.1.48) — 사용자: "실시간 번역을 켰는데 '소리를 듣는 중'만 나오고 진행이 없다"
- 실 PC 원인: 번역 모델(Qwen3-VL-8B 4비트)을 올릴 때 transformers 5.27 이 기본으로 허브 가속 커널(kernels-community/liger-kernels·rotary·activation)을 받아 끼우는데 liger 는 Triton 필요 → Windows 에 Triton 없음 → ModuleNotFoundError('triton').
  그러자 예비 모델(Qwen2.5-VL-7B, 16GB)을 받기 시작해서 그동안 '듣는 중'만 보임 (도우미도 도중에 꺼짐).
- 고침: 도우미 시작 때 USE_HUB_KERNELS=NO. 언어 모델 예비 후보는 메모리·4비트 문제일 때만 (다른 오류면 바로 멈춤, 큰 모델 헛받기 없음). 성공하면 받다 만 예비 모델 캐시는 지움. 실패 때 traceback 을 ai-log 에 남김.
- 통역 화면: 모델을 처음 올리는 동안 '받아 적기/번역/음성 모델을 올리는 중' 을 보여 주고, 번역 모델을 기다리는 동안은 원문 자막을 먼저 띄웠다가 번역이 오면 바꿈. 번역이 실패해도 원문 자막은 나옴. 자막 번호(seq)는 늘 커지게.
- 참고: Claude 앱이 MCP 를 두 개(claude-ai, local-agent-mode) 띄워서 도우미 켜기가 동시에 두 번 될 수 있음 (뒤에 뜬 쪽은 포트가 이미 쓰여 끝남 — 문제 없음).

## 2026-12-18 새벽 설치 때 AI 연결 고르기 + ChatGPT·Gemini (PC 2.1.47) — 사용자: "설치할 때 mcp 사용 여부를 고르게", "chatgpt로도", "제미나이도"
- 설치 구성 요소: 'AI 앱 연결 (MineMedia MCP)' 묶음 = Claude 데스크톱 · ChatGPT 데스크톱(Codex) · Gemini CLI. 처음 설치는 모두 꺼짐, 다시 설치는 `MineMediaMCP.exe --registered`(8초 제한) 로 지금 연결된 앱만 골라 둠 (예전 판이라 답이 없으면 Claude).
  하나라도 고르면 MineMediaMCP.exe 설치 + 고른 앱의 'OO에 연결' 바로 가기, 고르지 않은 앱은 연결 풀기. 하나도 안 고르면 연결을 모두 풀고 exe 지움 + 받아 둔 AI 모델(%LOCALAPPDATA%\MineMedia\ai)은 물어보고 지움.
- --register claude|chatgpt|gemini (없으면 claude), --unregister [앱…] (없으면 모두). ChatGPT = Codex 설정 %USERPROFILE%\.codex\config.toml 의 [mcp_servers.minemedia] (command 는 작은따옴표 문자열, tool_timeout_sec=180) — ChatGPT 데스크톱 앱·Codex CLI·IDE 가 같이 읽음.
  Gemini = %USERPROFILE%\.gemini\settings.json mcpServers.minemedia (timeout 300000). 웹·휴대폰 ChatGPT/Gemini 는 원격 HTTPS MCP 만 돼서 이 PC 의 stdio 서버는 못 씀 (터널을 열면 되지만 안 함: PC 를 인터넷에 여는 일).
- TubeDeck: /api/aiavail (MineMediaMCP.exe 가 있는지) → 없으면 플레이어 메뉴에 '실시간 번역·통역' 안 보임. 트레이 AI 메뉴도 exe 가 없으면 안 보임 (전부터).
- ChatGPT·Gemini 에서 실제로 돌려 보진 않음 (도구 이름·설명은 같음, 그림 결과 표시는 앱마다 다를 수 있음).

## 2026-12-18 새벽 AI 받기 진행 보기 (PC 2.1.46, 트레이 1.0.6) — 사용자: "모델을 받을 때 진행 사항을 프로그램이 보여 줄 수 있을까"
- 트레이(aiprog.go·aiprog_windows.go): 3초마다 %LOCALAPPDATA%\MineMedia\ai\setup-state.json(실행 환경) + 도우미 /status 의 warmup 일감(모델) → 진행 창(Win32: 제목·막대·%·설명·'받기 시작 / 이어 받기'·'닫기(받기는 계속)'), 트레이 메뉴 'AI 준비 상태: …', 툴팁 한 줄.
  받기가 시작되면 창을 한 번 띄움, 끝·멈춤은 풍선(누르면 창). AI 받는 동안은 트레이가 저절로 끝나지 않음.
- MCP: 받기(--ai-setup)·모델 받기를 시작할 때 트레이를 켬(startTray). 실행 환경 받는 동안 10초마다 '지금까지 n GB'(uv-cache·venv·python 폴더 크기). '--ai-prepare' = 트레이 버튼용(없으면 받고, 있으면 남은 모델).
- 도우미 warmup: 모델 이름을 한국어로 + '이번에 받은 양 n GB'(models 폴더 크기, 5초마다).

## 2026-12-18 새벽 회의록·순간 영상·사진 (PC 2.1.45) — 사용자: "2,3,6,7"
- AI 도우미 코드 여섯 파일 (+ photo.py). 미리 받는 모델에 esrgan(65MB, GitHub 릴리스) 추가.
- 회의록: live_watch(meeting=true) = lecture + record. record 는 지켜보기 폴더\녹음.flac (16kHz). 멈춘 뒤 lecture_prepare(watch) 가 녹음을 Whisper 로 처음부터 다시 받아 적음(실시간 조각보다 정확). notes_save(kind=meeting) → 문서\MineMedia 회의록. 말한 사람 구분은 없음.
- 순간 영상: live_watch(clip=초). 유튜브·파일 원본은 SegRecorder(ffmpeg -c copy 2초 조각, 최근 ~2분) 를 이어 mp4, 창 원본은 ScreenFeed 가 초당 10장 JPEG 를 모아 두고 소리와 합쳐 mp4 (libx264). 이벤트의 clip 에 경로.
- 사진 복원: photo_upscale = Real-ESRGAN x4plus (RRDBNet 직접 구현, 타일, 2·3배는 4배 뒤 줄임; 리눅스에서 진짜 무게로 확인), photo_restore = Qwen-Image-Edit 에 복원·컬러 지시문 (얼굴이 달라질 수 있다고 안내).
- 사진 정리: photo_organize scan(파일 해시·dHash 중복, 라플라시안 흐림, ArcFace 얼굴 묶기 0.45, EXIF 날짜·GPS) → name(people.json, 다음부터 알아봄) → apply(폴더 안 '_MineMedia 정리' 로 move/copy, move 는 confirmed 필요, 지우지 않음, 옮긴 기록 json) → undo.

## 2026-12-18 새벽 그래픽카드 한 장 (PC 2.1.44) — 사용자: "그래픽카드는 한개다"
- 정정: 그래픽카드는 PC 마다 한 장 (작업 PC = RTX 5070 Ti 16GB, 다른 PC = RTX 5060 Ti 16GB, 서로 따로). 2.1.41 설명에서 '두 장에 나눠 씀'이라 한 건 틀림.
- 16GB 한 장을 나눠 쓰게: get_model 이 올리기 전에 make_room (모자라면 지금 쓰지 않고 15초 넘게 안 쓴 모델부터 내림; 쓰는 중인 실시간 모델은 남김). 받아 적기 일감과 실시간 통역이 Whisper 한 벌을 같이 씀.
  생성 편집은 실시간 통역·지켜보기가 켜져 있고 12GB 가 안 비면 '끄고 다시' 라고 알림. 메모리 부족 오류에도 같은 안내.
- 대략 크기: Whisper large-v3 3.2GB + 번역 언어 모델 4비트 ~6.5GB + 음성 합성 ~2GB ≈ 12GB (바탕 화면 1~1.5GB 포함해 16GB 안). 지켜보기 모델(SigLIP ~1.8GB, DINO ~1GB)을 더하면 빠듯 → 안 쓰는 것부터 내려가며 돎.
- 매달 모델 확인 예약 작업의 설명도 '그래픽카드 한 장' 으로 고침.

## 2026-12-18 새벽 강의노트 그림 (PC 2.1.43) — 사용자: "정기확인만 넣자. 앞서 논의한 기능 진행하자"
- 사용자 결정: 모델 바꾸기 도구는 필요할 때 다시 만들기. 대신 매달 새 모델 확인 예약 작업을 만듦 (Claude 예약 작업 'MineMedia AI 모델 새 판 확인', 매달 1일 09:42 KST, 클라우드에서, 확인·보고만 — 바꾸는 건 사용자가 요청할 때).
- notes_save(lecture.py) 가 이제: ![](kf:N?crop=왼,위,오른,아래) 캡처 일부만(백분율), ?w=% 폭, ```chart {JSON}``` → matplotlib 그래프(function 은 안전한 식만: 사칙·거듭제곱·정해진 numpy 함수, 이름 x·pi·e), ```svg``` → resvg-py 로 PNG(Word·md) + 웹 페이지에는 SVG 그대로,
  Word 수식: LaTeX → latex2mathml → Office 의 MML2OMML.XSL(있으면, 가장 정확) 아니면 mathml2omml(+ m:box 풀기), 실패하면 matplotlib 수식 그림. 웹 페이지는 MathJax.
- 기본 방침(도구 설명): 글·수식·표는 다시 쓰고, 그래프·도식은 다시 그리고 원본 캡처를 작게(w=35~40) 곁들임. 눈으로 읽은 값은 approx:true → '대략 다시 그림' 표시.
- 시험: 리눅스 LibreOffice(+libreoffice-math)로 docx → PDF 확인 — 분수·적분·표 안 수식 보임. LibreOffice 에서는 lim 아래첨자 옆에 ¿ 가 보이는 버릇이 있음 (Word 는 괜찮을 것, 실 PC 확인 필요).

## 2026-12-18 새벽 다른 프로그램·강의노트 (PC 2.1.42, 트레이 1.0.5) — 사용자: "진행하자"
- AI 도우미 코드 다섯 파일: server.py + live.py + edit.py + screen.py + lecture.py (Go aiCodeFiles 와 server.py PARTS 같은 순서).
- screen.py: 창 목록(EnumWindows, 가린 UWP·도구 창 뺌), 창 화면 = windows-capture 2.0.1(Windows Graphics Capture, 가려져도 되고 최소화면 멈춤, 노란 테두리는 Windows 가 그릴 수 있음), 그 프로그램 소리만 = proc-tap 1.1.1(프로세스 루프백 INCLUDE 트리 — 크롬은 소리 담당 자식 프로세스까지), 통역 음성 동안 그 프로그램 소리 줄이기 = pycaw.
  ScreenFeed 가 Feed 와 같은 모양 → live_watch(window=…) 도 됨 (원본 'screen:hwnd=…:pid=…', make_feed 가 고름).
  자막 창 = tkinter(uv 의 Python 에 들어 있음; Tk 는 만든 스레드에서만 지움 — 아니면 도우미가 죽음), 항상 위·끌어서 옮김·오른쪽 클릭(음성·원문·글자 크기·되돌리기·끄기), 대상 창 아래쪽을 따라감. 음성은 winsound.
- lecture.py: KeyTracker = 화면이 멈춰 있을 때만 보고, 글씨 칸(바탕과 다른 가는 획; 12px 칸의 55% 넘게 찬 덩어리=사람·사진은 뺌)이 사라지면(슬라이드 넘김·칠판 지움) 바로 앞(가장 꽉 찬) 상태를 한 장으로. 계속 쓰면 3분마다 중간 상태. 같은 장면은 한 번만.
  파일은 -skip_frame nokey 로 빠르게. 캡처 글자는 Qwen-VL(LaTeX 수식). 말은 유튜브 자막(자동 번역 자막은 안 씀) 또는 Whisper. 재료 %LOCALAPPDATA%\MineMedia\ai\lectures\<id>\material.json.
  실시간 강의 = live_watch(lecture=true) 가 지켜보기 폴더\판서·화면 에 캡처 + 받아 적기 → lecture_prepare(watch=번호). 멈춘 지켜보기 기록은 6시간 남김.
  notes: md·html(MathJax CDN)·docx(python-docx, 제목·목록·표·그림·굵게, 수식은 글자 그대로) → 문서\MineMedia 강의노트\<제목>. ![](kf:번호) → 그림 폴더로 복사.
- 새 도구: screen_windows·screen_translate·lecture_prepare·lecture_part(detail/brief)·lecture_frame·notes_save, live_watch 에 window·lecture (MCP 62개).
- 트레이 1.0.5: '다른 창 실시간 번역 (한국어 자막)' 하위 메뉴 (도우미가 켜져 있으면 창 목록, 아니면 'AI 도우미 켜기' = MineMediaMCP.exe --ai-serve).
- 리눅스 시험: 슬라이드 3장 영상 → 캡처 3장, 칠판에 한 줄씩 쓰고(사람이 가림) 지우고 다시 쓰기 → 꽉 찬 상태 2장만, 노트 md·html·docx, 자막 창(Xvfb·Tk 9) 통과. Windows 전용(창 화면·프로세스 소리·pycaw·알림)은 실 PC에서 처음.

## 2026-12-18 새벽 생방송·통역·편집 (PC 2.1.41) — 사용자: "모두 해줘" (2.1.41 생방송 판 + 2.1.42 편집 판을 한 판으로)
- 2.1.39 AI 실 PC 확인: 실행 환경 22:04 끝(torch 2.14.1+cu130, RTX 5070 Ti), 모델 8개 22:17 받기·올리기 됨(실제 추론은 아직 안 해 봄). 생방송은 td_frame·자막이 안 돼서 플레이어 장면 저장(td_control snapshot)으로 봄 → 2.1.41에서 고침.
- AI 도우미 코드가 세 파일: mcp/ai/server.py(기본) + live.py(지켜보기·통역·음성) + edit.py(편집). server.py 가 같은 폴더의 둘을 자기 이름 공간에서 exec. 판(VERSION) = 세 파일 이어 붙인 sha1 앞 12자 (Go aiCodeVersion 과 같게).
- 라이브러리가 바뀌면(requirements.txt sha1 ≠ setup-state.json req) MCP 가 '--ai-setup' 을 다시 띄워 더 받음 (PyTorch 는 있으면 확인만). 받지 않은 모델은 prefetch-done.json 의 done 에 없는 것만 미리 받음.
- 새 모델: XTTS v2(coqui-tts 0.28, 음성; transformers 5.27 에서 캐시가 'cache' 로 넘어와 GPT2InferenceModel.forward 를 감쌈, torchcodec 은 설치만 하고 녹음은 soundfile 로 읽음, 긴 글은 문장 단위 90자로 나눠 읽음 — spacy 없이), Qwen3-VL-8B-Instruct 4비트(번역·화면 글자·예/아니오, 안 되면 Qwen2.5-VL-7B → Qwen3-VL-4B), Grounding DINO base(물건·개수), ArcFace w600k_r50(buffalo_l.zip 안, 얼굴 대조; 같은 사람 0.84~0.96, 다른 사람 ~0). 실시간용 모델은 비어 있는 메모리가 많은 그래픽카드에(pick_dev).
- 지켜보기(live_watch): Python Feed 가 ffmpeg 두 개(화면 1~2장/초 1280x720, 소리 48k)로 TubeDeck 중계 HLS(-live_start_index -1)를 계속 읽음. 조건 face·scene·object·text·ask·sound·speech, 맞으면 사진\MineMedia 지켜보기\… 에 jpg(+소리면 wav) 저장, PowerShell 로 Windows 알림. 도우미가 1분마다 TubeDeck /api/mcp/hold. Claude 꺼도 계속(최대 hours).
- TubeDeck: /api/mcp/src·/api/mcp/frame 이 생방송이면 HLS 화질 하나(liveVariant)를 TubeDeck 중계로. /api/ai/* → 127.0.0.1:37891 중계(꺼져 있으면 ../MineMediaMCP.exe --ai-serve 로 켬), 폰에서는 막음.
- 통역(web/aitrans.js, 플레이어 ⚙ '실시간 번역·통역'): 생방송은 captureStream 소리를 16kHz 로 1초씩 /api/ai/live/push → 말 끊어 받아 적기 → 번역 → 자막(+음성). 일반·내 동영상은 도우미가 영상 주소를 90초 앞서 읽어 시각이 정확(ahead). 해설(td_narrate)은 script 모드. 음성이 나오는 동안 v._duck=0.25 (player.js volHook).
- 편집(video_edit): PC 영상만(유튜브는 파일로 안 만듦). 장면마다 정규화 → xfade/acrossfade → 자막 PNG overlay → 해설 음성 adelay+amix, sidechaincompress 로 원래 소리 줄임, bgm. NVENC 되면 h264_nvenc. 결과 동영상\MineMedia 편집\…mp4 + .srt.
- 새 도구: live_watch·live_tail·live_translate·td_narrate·ai_look·tts_voices·tts_say·video_info·video_frames·video_edit (MCP 56개).
- 리눅스 시험: FAKE 모드 전부 + 진짜 SCRFD/ArcFace + 작은 무작위 XTTS(불러오기·목소리 추가·나눠 읽기) + 가짜 생방송 HLS + 브라우저(ahead·stream·script, 메뉴, 소리 줄이기) 통과. Qwen3-VL·DINO·XTTS 진짜 무게는 실 PC에서 처음.
- 남은 일: 실 PC에서 번역 품질·지연, 통역 음성 목소리(기본 Ana Florence 가 한국어로 자연스러운지 → 다른 기본 목소리 고르기), 지켜보기 기준값(scene 0.1·ask 0.7·sound 0.3) 맞추기.

## 2026-12-17 밤 MCP 화면 조작 (PC 2.1.40) — 사용자: "마우스로 할 수 있는 거의 모든 동작을 MCP로" + "리모컨 명령 말고"
- 리모컨(/api/remote/cmd) 안 씀. 앱마다 전용 통로: `/api/mcp/ui/events`(SSE, 창 역할 main|mini), `/api/mcp/ui/call`(MCP→창, 답 올 때까지 대기, 창 없으면 409), `/api/mcp/ui/reply`, `/api/mcp/win?act=show|minimize|fullscreen|mini|mini_only|mini_close`. tubedeck·kpopplayer 의 mcpui.go·mcpwin.go.
- 창 쪽 JS: `web/mcpagent.js`(공통 — **tubedeck/web 과 kpopplayer/web 두 벌 똑같이 유지**; 127.0.0.1 PC 창에서만 켜짐, 폰 리모컨·안드로이드·아이폰 웹뷰에선 꺼짐) + 앱 전용 `mcp-td.js` / `mcp-mm.js`(state·player·deck·nav / state·player·queue·load·enqueue·showList·reloadLists).
- 새 도구: app_window(open·minimize·mini·mini_close·fullscreen·quit), app_ui(snapshot·click·context·dblclick·hover·input·key·scroll·back — 화면 요소 번호/글자로 누르기), td_deck. td_control·mm_control 은 세부 조작 전부(재생·멈춤·이전·다음·탐색·속도·반복·셔플·EQ·볼륨·음소거·화질·자막·소리 언어·구간 반복·장면 저장·취침 타이머·큐 편집·라디오…). td_status·mm_status 는 창에서 직접 읽음.
- 보안: `/api/mcp/` 는 폰 리모컨 서버에서 막음(remoteDeny) — 2.1.39 까지는 짝지은 폰이 부를 수 있었음.
- 리눅스 playwright 로 시험 통과(MineMusic 셔플·반복·EQ·볼륨·취침·큐·탭·미니·끝내기, TubeDeck 로컬 영상으로 멈춤·탐색·속도·반복·볼륨·음소거·장면 저장·통계). 실 PC 확인 남음.

## 2026-12-17 밤 MineMedia AI (PC 2.1.39) — 사용자: "묻지 말고 한꺼번에 끝까지"
- 2.1.38 td_frame 실기기 됨 (720p, 자막 또렷).
- 경로 별칭: '사진\…'·'바탕 화면'·'다운로드'·'문서'·'동영상'·'음악'·'~'·%변수% → 실제 경로 (Windows 는 SHGetKnownFolderPath: OneDrive 로 옮긴 폴더도). mcp/paths.go, absPath.
- **AI 도우미** (mcp/ai/server.py, go:embed): Python HTTP 서버 127.0.0.1:37891, 일감(job) 하나씩, 무거운 모델 하나만 올림·5분 안 쓰면 내림·30분 일 없으면 끝남. 결과는 늘 새 파일. 버전 = server.py sha1 앞 12자 (바뀌면 MCP 가 새로 켬).
  - 실행 환경: `MineMediaMCP.exe --ai-setup` (따로 뜬 프로세스, UAC 없음) → %LOCALAPPDATA%\MineMedia\ai: uv(GitHub) → Python 3.13 venv → PyTorch (nvidia-smi 드라이버 ≥580 이면 cu130, 아니면 cu128, 실패 시 cpu; CUDA 동작 확인) → requirements.txt(작업 공간에서 시험한 판으로 고정: transformers 5.27.1, diffusers 0.43.0 등). 상태 setup-state.json, 기록 setup-log.txt.
  - MCP 가 켜질 때(20초 뒤) 환경이 없으면 자동으로 받고, 받은 뒤 모델 8개를 미리 받음(warmup, prefetch-done.json). 끄기: MINEMEDIA_AI_NOAUTO=1.
  - 모델: Whisper large-v3 · AST(AudioSet) · CLAP larger_clap_general · SigLIP2 so400m-patch16-512(대체 384·large) · BiRefNet_HR(2048, 대체 BiRefNet; HF_TOKEN 있으면 RMBG-2.0) · LaMa big-lama.pt(GitHub) · SCRFD det_10g(insightface buffalo_l.zip, onnxruntime CPU) · Qwen-Image-Edit-2509 (그리는 부분 QuantStack GGUF 중 VRAM-3.2GB 에 들어가는 가장 큰 것, 글 읽는 부분 Qwen2.5-VL 4비트(bnb) → 따로 먼저 계산하고 내림).
  - MCP 도구 11개 추가(모두 43개): ai_status · ai_setup · ai_job · media_transcribe · media_sounds(overview+labels+queries) · media_find(1초 한 장 색인, 바둑판 그림) · photo_search(폴더 색인, 바뀐 것만) · photo_cutout · photo_erase(지울 곳 둘레만 원본 해상도로) · photo_faces · photo_genedit. 50초 안에 안 끝나면 id → ai_job.
  - TubeDeck `/api/mcp/src?id=&kind=audio|video&h=` → 재생기 중계 주소(/v/…) 또는 내 동영상 파일 경로. AI 일감 도는 동안 MCP 가 TubeDeck 을 붙잡아 둠.
  - 작업 공간 시험: 시험 모드(MINEMEDIA_AI_FAKE=1)로 9가지 일·MCP 도구 11개·자동 받기 흐름 전부, 진짜 transformers 클래스(AST·CLAP·SigLIP)를 작은 무작위 모델로 돌려 처리 경로 확인, LaMa(같은 모양 torchscript)·SCRFD(같은 출력 모양 ONNX, 좌표 맞음). Whisper·BiRefNet·Qwen-Image-Edit 는 무게를 받을 수 없어(HF 막힘) **실기기 확인 필요**.

## 남은 것
- **MCP 1단계 실기기 확인**: 설치 → 시작 메뉴 'Claude에 연결' → Claude 앱 다시 켬 → 도구 목록에 minemedia. 확인할 것: td_search·td_transcript·td_comments·td_scenes·td_frame(처음 ffmpeg 받기), 앱이 창 없이 켜지는지(--mcp)와 MCP가 꺼진 뒤 몇 분 뒤 저절로 꺼지는지, td_open·mm_play 때 창이 뜨는지, 클라우드 대화에서 PC 연결 bridge로 보이는지.
- 사용자 실기기 확인 대기: BODA 언어(안드로이드 메뉴·PC), 자막 겹침, 폰 검색 카드, 아이폰 MineMusic Opus↔AAC 넘김, 동기화 '파일도 함께 받기', TV 자막 메뉴·조작 막대(1.5.10).
- 아이폰 TubeDeck 음량 평준화 설정: 결정 대기.
- 폰에서 '곡 다시 받기'를 누르면 동기화로 받은 Opus가 AAC로 바뀜.
- 협찬 구간 메뉴 줄 누르면 설정으로 가게 할지(사용자 답 없음).

## 다음에 할 일: MineMedia MCP (2026-12-17 사용자와 정함, 작업 PC 연결되면 시작)
- PC만. TubeDeck·MineMusic·MineImageViewer를 묶은 'MineMedia' MCP 하나 (PC 안에서만, Claude 데스크톱 앱에 등록 / 클라우드 대화는 PC 연결 bridge로). 꺼져 있는 앱은 필요할 때 켬. 인터넷에 여는 원격 커넥터는 안 함.
- 각 앱의 기존 로컬 API(/api/search, /api/channel, /api/lib/*, /api/lists/op, /api/remote/cmd, /api/show, imageviewer /api/folder·/api/info·/api/batch·/api/file/op 등)를 그대로 부름.
- 1단계 (PC 2.1.36): 찾기·살펴보기(영상 정보·댓글·자막 읽어 요약)·앱 안 목록 만들기·앱에 띄우기·재생 조작 + 사진 보기·간단한 편집.
  - 간단한 편집(자르기·밝기/대비/채도/색온도·흑백·모자이크·글자/화살표/네모)은 지금 화면(JS) 쪽에만 있음 → imageviewer Go 쪽에 새로 만들어야 함. 회전(무손실)·형식 바꾸기·크기·정보 빼기·여러 장 변환은 이미 서버에 있음.
  - 빼 둠: 유튜브 계정 쓰기(좋아요·구독·계정 재생목록·댓글).
  - 지킬 것: 결과는 새 파일로, 원본 덮어쓰기·삭제(휴지통)·대량 옮기기·바탕화면/화면 보호기 지정은 매번 확인. 음악은 요청할 때만 재생, 밤에는 확인. 음악 파일 내보내기 없음.
- 2단계: PC 안 작은 AI — 지우기(LaMa), 배경 분리(지우기·흐리게·바꾸기), 사진 찾기 색인(CLIP 계열). 모델은 처음 쓸 때 받음(수백 MB).
- 3단계(선택): 로컬 LLM(Ollama 등)에 단순 반복(사진 설명 붙이기·자막 요약 대량) 맡기고 Claude가 관리·검사. 먼저 PC 그래픽카드·메모리 확인.
- 새로 그려 넣기(하늘 바꾸기·물건 추가): PC 그래픽카드로 가능(FLUX Kontext·Qwen-Image-Edit 줄인 판). 바깥 서비스는 사용자가 원할 때만.
- 영상 이해: 1단계에 '장면 뽑아 보기'(TubeDeck 스토리보드·장면 저장 → Claude가 그림으로 봄 + 자막). 더 깊게는 Gemini API(유튜브 주소 바로, 무료 하루 8시간, 공개 영상만, 사용자 키) 또는 로컬 Qwen-VL. 자막 없는 영상은 Whisper로 받아 적기.
- PC 두 대: RTX 5070 Ti 16GB / RTX 5060 Ti 16GB. **서로 독립(사용자가 다름)** — 같은 설치 파일로 각각 같은 기능, AI 모델은 각 PC가 처음 쓸 때 받음, 데이터·설정·Claude 등록·키는 PC마다 따로. PC끼리 일 나누기 안 함. 이 작업에 연결되는 건 작업 PC 한 대(다른 PC는 로그 받아서 봄).
- 순서: 1) MCP + 간단한 편집 + 장면 뽑아 보기 (**2.1.36에 들어감, 실기기 확인 대기**) → 2) 지우기·배경·사진 색인 → 3) Whisper·영상 장면 이해 → 4) 말로 하는 생성 편집·로컬 LLM. 시작 전 작업 PC 디스크 여유·그래픽 드라이버 판 확인 (RTX 50은 최신 CUDA 판 필요).
- 쓸모 있는 기능 후보(사용자에게 보여 줌, 1단계 추천: 영상 요약·장면 찾기 / 상황별 리스트 / 문제 진단): 구독 새 영상 브리핑, 나중에 볼 영상 정리, 댓글 요약, 오프라인 저장, 들은 기록 돌아보기, 가사로 찾기·풀이, 리스트 중복 정리, 비슷한 사진 정리, 공유 전 처리, 날짜별 폴더 정리, 스크린샷 글자 읽기, 음악과 슬라이드쇼, 앱 상태·yt-dlp 업데이트.
