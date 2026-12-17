TubeDeck for Android · © octopusy
====================================

[APK 만들기 - 보통은 이것]
위 폴더의 TubeDeck-Android-Build.bat 실행 → 릴리스 APK(TubeDeck-android-release.apk)를 만들고 USB로 연결된 폰에 설치.
서명 키는 Android\keystore\ 에 처음 한 번 만들어지고, 이후 계속 같은 키로 서명됩니다 (꼭 백업).

[APK 만들기 - Android Studio로 직접 (개발용)]
1. Android Studio 실행 → File > Open → 이 폴더(TubeDeckAndroid) 선택
2. 처음 열면 아래쪽에 Gradle Sync가 진행됨 (필요한 도구를 인터넷에서 받음, 몇 분 걸림)
   - "Android SDK Platform 34 가 없다"는 안내가 나오면 [Install] 눌러 설치
   - Gradle/AGP 업그레이드 권유(Upgrade Assistant)는 일단 무시해도 됨
3. 메뉴 Build > Build App Bundle(s) / APK(s) > Build APK(s)
4. 끝나면 오른쪽 아래 알림의 [locate] → app\build\outputs\apk\debug\app-debug.apk

[폰에 설치]
- 방법 1: 폰을 USB로 연결(개발자 옵션의 USB 디버깅 켜기) 후 Android Studio 위쪽의 ▶(Run) 버튼
- 방법 2: app-debug.apk 를 폰으로 복사해서 열기 ("출처를 알 수 없는 앱 설치" 허용 필요)

[구성]
- app/src/main/jniLibs/arm64-v8a/libtubedeck.so : TubeDeck 엔진(PC판과 같은 Go 코드를 안드로이드용으로 빌드한 실행 파일)
- 앱(WebView)이 엔진을 띄우고 127.0.0.1:37861 의 TubeDeck 화면을 보여 줌
- 알림창의 [끝내기]로 완전히 종료
