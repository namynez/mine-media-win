# Mine-Media 이어서 작업하기

새 대화는 이 파일부터 읽는다. 답은 항상 한국어.
날짜별 자세한 옛 기록은 PC의 `C:\Work\Mine-Media\src\HANDOFF.md` (이 저장소로 옮기기 전까지의 기록).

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
- 저작권 음악 MP3 내보내기 금지. 비공식 스트림·불법 스트리밍 사이트 추출 금지. 밤에 예고 없이 음악 자동 재생 금지.
- 거절했던 것: Vanced식 로그인, 안드로이드 회원 전용 재생, BotGuard/attestation 흉내(PO token 포함), 불법 스트리밍 사이트 영상 추출.
- 로그인은 사용자가 실제 로그인 페이지에 직접. 비밀번호 보지 않음. 구글 로그인 페이지에 JS 주입 금지. 쿠키는 로컬(DPAPI). 시험 중 계정 쓰기 금지.
- Windows 설정·UAC·설치는 사용자가. PC 파일 삭제는 사용자에게 알려 줌. Apple ID·GitHub 로그인은 사용자가.
- PC 묶음 버전은 PC 동작이 바뀔 때만 올림. 안드로이드 앱은 각자 버전.
- 다시 제안 금지: 고정 ID 방식, 웹 영상(tvwiki 등), 곡 정보 추출(TubeDeck→MineMusic), 안드로이드 정보 카드 알림, 흔들어 기록/문제 기록 보내기 버튼, 유리/SF 테마, 아이폰 음악+TubeDeck 합치기, Mine 리모컨 iOS, 안드로이드 '다른 앱 위에 표시', 프리미엄 회원 로그인(AAC 256).
- 기본은 늘 가장 좋은 화질·음질(성능 위주), 딜레이 줄이기(싱크 우선). 모바일에서 안 보이거나 안 되는 게 있으면 먼저 말할 것. 증상 땜빵 말고 원인을 찾을 것.
- 실기기 확인: PC 연결(device_bash, `$HOME/mnt/Mine-Media`), scrcpy `C:\Work\scrcpy-win64-v4.1\`, 폰 SM-G991N(R3CR20HEWJV), TV Google TV Streamer(65291HFAG1WD38). TV를 직접 조작하기 전에 알림. 자동 승인 분류기가 막은 adb runner.bat 은 다시 시도하지 않음.
- 토큰 절약. 프로젝트 문서는 요청/마무리 때만.

## 빌드 (작업 공간에서 직접 할 때)
- 도구: go 1.24, nsis(makensis), mingw windres(x86_64-w64-mingw32-windres). Go 모듈 프록시 막힘 → 외부 라이브러리는 각 폴더 third_party 에 들여와 replace.
- 버전: `sh setver.sh suite X` (음악·TubeDeck·사진·설치 파일) / `pc X` (PC 리모컨) / `tray X`. app.rc→.syso 다시 만듦(windres 필요).
- exe: `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -ldflags="-H windowsgui -s -w"` (kpopplayer→MineMusicPlayer, tubedeck→MineTubeDeck, imageviewer→MineImageViewer, pcremote→MinePCRemote, traybox→MineMediaTray) → installer/files
- 설치 파일: `cd installer && (makensis -V2 MineMedia.nsi || LANG=C.UTF-8 makensis -V4 MineMedia.nsi)` (-V2 는 데비안에서 세그폴트)
- 안드로이드 .so: arm64 `GOOS=android`, armeabi-v7a `GOOS=linux GOARCH=arm GOARM=7`, x86_64 `GOOS=linux`, 모두 `CGO_ENABLED=0 -trimpath -ldflags "-s -w"` (GitHub 워크플로가 함).
- 아이폰: ios/ios-*/project.yml 의 MARKETING_VERSION·CURRENT_PROJECT_VERSION 올림. commit 끝에 `Co-Authored-By: Claude <noreply@anthropic.com>`, `git -c push.negotiate=true push`.
- PC로 넣기(연결됐을 때): zip → device_commit_files → `C:\Work\Mine-Media\src\_update.zip`, PC에서 python zipfile 로 풀고 md5 확인.

## 지금 버전 (2026-12-17)
- PC 묶음 2.1.35 · PC 리모컨 1.2.3 · 트레이 1.0.4
- TubeDeck 안드로이드 1.5.14 (128) · MineMusic 안드로이드 1.0.53 (54) · Mine 리모컨 1.1.4 (7)
- 아이폰 TubeDeck 1.0.30 (32) · MineMusic 1.0.32 (34)

## 2026-12-17 한 일
- TubeDeck 여러 언어 소리(BODA 등): 원래 언어/유튜브 '기본'(더빙) 구분(stream.go outFmt.Orig), 설정 '소리 언어'(S.audioLang, 기본 ko, 'orig'), DASH 언어 메뉴(daudio), HLS applyHlsLang, 안드로이드 재생기는 `/hls/master?...&lang=` 로 서버가 그 언어만 남김(filterMaster lang, engine.js nSetLang·nAudio).
- '소리 없음' 자동 감지·dashIds 기억 목록 삭제(언어 바꿀 때 잘못 걸려 DASH로 고정되던 원인). '소리가 안 나와요' 수동 메뉴만: PC·아이폰은 그때 한 번 DASH, 안드로이드는 안드로이드 재생기 ↔ 웹 재생기.
- 폰 검색 결과: 좁은 화면(≤700px)은 큰 카드(mode 'cards', .srchCards). 작은 썸네일 줄의 아이폰 [바로 보기]·[미리보기]는 아이콘만.
- 자막 겹침: hls.js subtitleDisplay·CEA-708 끔, filterMaster 가 SUBTITLES/CLOSED-CAPTIONS 묶음 뺌, capOnly(우리 자막 하나만 showing), cleanVTT 가 겹치는 자막 시간을 다음 자막 시작에서 끝냄. (영상 그림에 새겨진 자막은 못 지움)
- GitHub 빌드: 안드로이드(mine-media-android), PC(이 저장소), 아이폰 IPA 가지.

## 남은 것
- 사용자 실기기 확인 대기: BODA 언어(안드로이드 메뉴·PC), 자막 겹침, 폰 검색 카드, 아이폰 MineMusic Opus↔AAC 넘김, 동기화 '파일도 함께 받기', TV 자막 메뉴·조작 막대(1.5.10).
- `Release-Collect.bat` 의 파일 이름 규칙 확인해서 모음 zip 이름 맞추기 (PC 연결 필요).
- PC `src\HANDOFF.md` 에 오늘 기록 덧붙이기, 아이폰 `Release\iOS\읽어보기.txt` 링크 갱신 (PC 연결 필요).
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
- 새로 그려 넣기(하늘 바꾸기·물건 추가)는 바깥 이미지 생성 서비스(사용자 API 키, 유료, 사진이 밖으로 나감) — 사용자가 원할 때만.
