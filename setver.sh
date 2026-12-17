#!/bin/sh
# Mine-Media 버전 바꾸기
#   sh setver.sh suite 2.0.3   → 음악·TubeDeck·사진 뷰어·설치 파일 (같은 번호)
#   sh setver.sh pc 1.0.3      → PC 리모컨 (따로 매기는 번호)
#   sh setver.sh tray 1.0.0    → MineMedia 트레이 (따로 매기는 번호)
# 바꾸는 곳: main.go 의 appVersion (suite 는 mcp 포함), exe 파일 정보(app.rc → rsrc_windows_amd64.syso), 설치 파일(MineMedia.nsi)
set -e
WHAT="$1"; V="$2"
case "$WHAT" in suite|pc|tray) ;; *) echo "usage: sh setver.sh suite|pc|tray X.Y[.Z]"; exit 1;; esac
[ -n "$V" ] || { echo "usage: sh setver.sh suite|pc X.Y[.Z]"; exit 1; }
case "$WHAT" in suite) echo "$V" > "$(dirname "$0")/VERSION";; pc) echo "$V" > "$(dirname "$0")/VERSION_PC";; tray) echo "$V" > "$(dirname "$0")/VERSION_TRAY";; esac
A=$(echo "$V" | cut -d. -f1); B=$(echo "$V" | cut -d. -f2); C=$(echo "$V" | cut -d. -f3)
[ -n "$B" ] || B=0; [ -n "$C" ] || C=0
NUM="$A,$B,$C,0"
COPY="© octopusy"
R=$(cd "$(dirname "$0")" && pwd)

rc() { # dir icon exe product description
	cat > "$R/$1/app.rc" <<EOF
1 ICON "$2"
1 VERSIONINFO
FILEVERSION $NUM
PRODUCTVERSION $NUM
BEGIN
  BLOCK "StringFileInfo"
  BEGIN
    BLOCK "041204B0"
    BEGIN
      VALUE "CompanyName", "octopusy"
      VALUE "FileDescription", "$5"
      VALUE "ProductName", "$4"
      VALUE "FileVersion", "$V"
      VALUE "ProductVersion", "$V"
      VALUE "OriginalFilename", "$3"
      VALUE "InternalName", "$4"
      VALUE "LegalCopyright", "$COPY"
    END
  END
  BLOCK "VarFileInfo"
  BEGIN
    VALUE "Translation", 0x412, 1200
  END
END
EOF
	(cd "$R/$1" && x86_64-w64-mingw32-windres --preprocessor=cpp --preprocessor-arg=-P -c 65001 -i app.rc -O coff -o rsrc_windows_amd64.syso)
	sed -i "s/appVersion = \"[^\"]*\"/appVersion = \"$V\"/" "$R/$1/main.go"
}
if [ "$WHAT" = tray ]; then
	rc traybox tray.ico MineMediaTray.exe MineMediaTray "MineMedia 트레이 - 프로그램 아이콘을 하나로"
elif [ "$WHAT" = pc ]; then
	rc pcremote web/icon.ico MinePCRemote.exe MinePCRemote "MinePCRemote - 폰으로 PC 조작"
else
	rc kpopplayer web/app.ico MineMusicPlayer.exe MineMusicPlayer "MineMusicPlayer - 광고 없는 음악 플레이어"
	rc tubedeck app.ico MineTubeDeck.exe TubeDeck "TubeDeck - 광고 없는 영상 플레이어"
	rc imageviewer app.ico MineImageViewer.exe MineImageViewer "MineImageViewer - 사진 뷰어"
	rc mcp app.ico MineMediaMCP.exe MineMediaMCP "MineMedia MCP - Claude 연결"
	N="$R/installer/MineMedia.nsi"
	sed -i "s/^!define VERSION .*/!define VERSION \"$V\"/" "$N"
	sed -i "s/^VIProductVersion .*/VIProductVersion \"$A.$B.$C.0\"/" "$N"
fi
grep -n "appVersion *=" "$R"/mcp/main.go "$R"/kpopplayer/main.go "$R"/tubedeck/main.go "$R"/imageviewer/main.go "$R"/pcremote/main.go "$R"/traybox/main.go
grep -n "^!define VERSION\|^VIProductVersion" "$R/installer/MineMedia.nsi"
