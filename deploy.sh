#!/bin/sh
# 빌드한 결과물을 Mine-Media 구조로 모음 (/mnt/user-data/outputs/Mine-Media)
# 이후 device_commit_files 로 C:\Work\Mine-Media\... 에 씀 (지금 PC "device". 예전 PC desktop-mini는 D:\Work\Mine-Media)
set -e
F=/home/claude/installer/files
O=/mnt/user-data/outputs/Mine-Media
mkdir -p "$O/TubeDeck" "$O/MineMusicPlayer" "$O/MineImageViewer" "$O/PCRemote"
cp /home/claude/installer/MineMedia_Setup.exe "$O/"
cp "$F/MineMediaTray.exe" "$O/"
cp "$F/MineTubeDeck.exe" "$F/TubeDeck 사용법.txt" "$O/TubeDeck/"
cp "$F/MineMusicPlayer.exe" "$F/MineMusicPlayer 사용법.txt" "$O/MineMusicPlayer/"
cp "$F/MineImageViewer.exe" "$F/MineImageViewer 사용법.txt" "$O/MineImageViewer/"
cp "$F/MinePCRemote.exe" "$F/PC 리모컨 사용법.txt" "$O/PCRemote/"
echo "Mine-Media ready"
