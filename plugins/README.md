# MineMedia 플러그인 (함께 쓰는 것)

여기 있는 폴더는 PC 설치 파일에 들어가 설치 폴더(`C:\Program Files\MineMedia\plugins`)에 깔립니다.
PC 에서 새로 만든 플러그인은 먼저 `%LOCALAPPDATA%\MineMedia\plugins\<id>` 에 생기고(같은 id 면 이쪽이 먼저),
쓸 만하면 이 폴더로 옮겨 커밋하면 다음 설치 파일부터 다른 PC 에도 깔립니다.

    <id>/plugin.json   {"name","description","run","params","voice","voice_param","confirm","admin","timeout"}
    <id>/<run 파일>    .ps1 · .py · .js · .bat · .cmd · .exe — 인자는 MINEMEDIA_ARGS(JSON 파일 경로)·표준 입력, 결과는 표준 출력(한국어로 짧게)

비밀번호·토큰·개인 정보는 넣지 않습니다 (설치 파일·저장소에 그대로 들어감).
