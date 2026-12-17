MineMusicPlayer for Android · © octopusy
=========================================

[APK 만들기 - 보통은 이것]
위 폴더의 MineMusic-Android-Build.bat 실행 → 릴리스 APK(MineMusic-android-release.apk)를 만들고 USB로 연결된 폰에 설치.
서명 키는 TubeDeck과 같은 Android\keystore\ 의 키를 함께 씁니다 (꼭 백업).

[구성]
- app/src/main/jniLibs/arm64-v8a/libminemusic.so : 음악 엔진(PC판 MineMusicPlayer와 같은 Go 코드를 안드로이드용으로 빌드한 실행 파일)
- 앱(WebView)이 엔진을 띄우고 127.0.0.1:37851 의 음악 화면을 보여 줌
- 폰에는 yt-dlp가 없으므로 유튜브 검색·소리는 엔진이 직접 (TubeDeck 안드로이드와 같은 방식)
- PC와 동기화: PC 설정 › [폰 앱과 동기화]의 QR → 앱 설정 › [PC와 동기화] › QR 찍기
- 알림창의 [끝내기]로 완전히 종료
