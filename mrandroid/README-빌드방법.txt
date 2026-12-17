Mine 리모컨 for Android · © octopusy
====================================

[APK 만들기]
위 폴더의 MineRemote-Android-Build.bat 실행 → 릴리스 APK(MineRemote-android-release.apk)를 만들고 USB로 연결된 폰에 설치.
서명 키는 MineMusic·TubeDeck과 같은 Android\keystore\ 의 키를 함께 씁니다.

[구성]
- 엔진 없이 WebView만 있는 가벼운 앱 (com.octopusy.mineremote)
- 첫 화면(app/src/main/assets/home.html): 같은 Wi-Fi에서 PC 찾기(:37882/near), 저장된 PC, QR 찍기, 주소로 연결
- 처음 연결: PC의 /pair (6자리 번호 또는 QR) → 받은 열쇠를 앱에 저장 → PC의 /app 화면
- PC 쪽 화면(/app, PC 리모컨, 음악·TubeDeck 전용 화면)은 PC의 MinePCRemote 가 보내 줌 → 화면을 고칠 때는 PC 프로그램만 업데이트

[블루투스] (앱 1.1.0, PC MinePCRemote 1.2.0부터)
- PC의 MinePCRemote가 블루투스(BLE)로 서비스를 광고하고, 앱이 찾아서 붙음 (Windows 설정에서 짝 맺기 필요 없음)
- 앱 안에 127.0.0.1:임의 포트를 열고, WebView의 연결을 BLE로 PC에 보냄 → PC가 127.0.0.1:37882 에 이어 줌 (TunnelMux.java ↔ pcremote/btmux.go)
- BtLink.java: 찾기·연결·MTU·알림·다시 연결 / TunnelMux.java: 여러 연결을 BLE 하나로 (raw deflate로 줄임)
- PC에 블루투스가 있고, 그 블루투스가 '주변 장치(peripheral)' 역할을 지원해야 함 (요즘 노트북·USB 동글 대부분)
