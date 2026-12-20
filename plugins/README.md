# MineMedia 플러그인 (함께 쓰는 것)

PC 에서 플러그인을 만들면(plugin_save) 그 PC 의 `%LOCALAPPDATA%\MineMedia\plugins\<id>` 에 저장하고 **이 폴더로 저절로 올립니다** (그 PC 의 Git·GitHub 로그인).
다른 PC 는 MineMedia(MCP)가 켜질 때마다 이 폴더를 받아 씁니다 (`%LOCALAPPDATA%\MineMedia\plugins-git`, 처음 한 번 plugin_sync setup).
PC 설치 파일에도 다음 빌드부터 들어갑니다 (설치 폴더 `plugins`). 찾는 순서: 그 PC 에서 만든 것 → GitHub 에서 받은 것 → 설치 폴더.
이 폴더만 바뀐 커밋은 설치 파일을 다시 빌드하지 않습니다 (workflow paths-ignore).

    <id>/plugin.json   {"name","description","run","params","voice","voice_param","confirm","admin","timeout"}
    <id>/<run 파일>    .ps1 · .py · .js · .bat · .cmd · .exe — 인자는 MINEMEDIA_ARGS(JSON 파일 경로)·표준 입력, 결과는 표준 출력(한국어로 짧게)

비밀번호·토큰·개인 정보는 넣지 않습니다 (설치 파일·저장소에 그대로 들어감).
