# MineMedia 안드로이드 앱 설치 (adb, USB 디버깅)
#  · adb 가 없으면 구글 공식 platform-tools 를 받아 필요한 파일 3개(adb.exe·AdbWinApi.dll·AdbWinUsbApi.dll)만 이 폴더의 adb\ 에 둠
#  · 이 폴더에서 앱마다 가장 새 버전 APK 를 골라, 폰에 깔린 버전과 비교해 보여 주고 설치 (앱 데이터는 그대로)
# adb 는 평소 안내도 오류 출력(stderr)으로 내서, Windows PowerShell 5.1 에서 'Stop' 이면 그걸 오류로 보고 멈춤 → 'Continue', 중요한 곳만 -ErrorAction Stop
$ErrorActionPreference = 'Continue'
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$here = $PSScriptRoot
$adbDir = Join-Path $here 'adb'

function Get-Adb {
  $mine = Join-Path $adbDir 'adb.exe'
  if (Test-Path $mine) { return $mine }
  $w = Get-Command adb.exe -ErrorAction SilentlyContinue
  if ($w) { return $w.Source }
  Write-Host 'adb 가 없어서 구글 공식 platform-tools 에서 필요한 파일 3개만 받아요 (한 번만)...'
  $tmp = Join-Path $env:TEMP ('mm-pt-' + [guid]::NewGuid().ToString('N'))
  New-Item -ItemType Directory $tmp -ErrorAction Stop | Out-Null
  try {
    $zip = Join-Path $tmp 'platform-tools.zip'
    [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
    $ProgressPreference = 'SilentlyContinue'
    Invoke-WebRequest 'https://dl.google.com/android/repository/platform-tools-latest-windows.zip' -OutFile $zip -UseBasicParsing -ErrorAction Stop
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $z = [IO.Compression.ZipFile]::OpenRead($zip)
    try {
      New-Item -ItemType Directory -Force $adbDir -ErrorAction Stop | Out-Null
      foreach ($n in 'adb.exe', 'AdbWinApi.dll', 'AdbWinUsbApi.dll') {
        $e = $z.Entries | Where-Object { $_.FullName -eq "platform-tools/$n" }
        if (-not $e) { throw "$n 이(가) 받은 파일에 없어요" }
        [IO.Compression.ZipFileExtensions]::ExtractToFile($e, (Join-Path $adbDir $n), $true)
      }
    } finally { $z.Dispose() }
  } finally { Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue }
  Write-Host "adb 준비됨: $adbDir"
  return $mine
}

function Get-Devices($a) {
  $out = & $a devices -l 2>$null
  foreach ($l in ($out | Select-Object -Skip 1)) {
    if ($l -notmatch '\S') { continue }
    $p = $l -split '\s+'
    $m = if ($l -match 'model:(\S+)') { $Matches[1] -replace '_', ' ' } else { '' }
    [pscustomobject]@{ Serial = $p[0]; State = $p[1]; Model = $m }
  }
}

$apps = @(
  [pscustomobject]@{ Name = 'MineMusic';   Pat = 'MineMusic-android-*.apk';  Pkg = 'com.octopusy.minemusic' },
  [pscustomobject]@{ Name = 'TubeDeck';    Pat = 'TubeDeck-android-*.apk';   Pkg = 'com.octopusy.tubedeck' },
  [pscustomobject]@{ Name = 'Mine 리모컨'; Pat = 'MineRemote-android-*.apk'; Pkg = 'com.octopusy.mineremote' }
)
function Get-Latest($pat) {
  Get-ChildItem -LiteralPath $here -Filter $pat | ForEach-Object {
    $v = $_.BaseName -replace '^.*-android-', ''
    $ver = $null; if (-not [version]::TryParse($v, [ref]$ver)) { $ver = [version]'0.0' }
    [pscustomobject]@{ File = $_; Ver = $ver }
  } | Sort-Object Ver -Descending | Select-Object -First 1
}

try {
  Write-Host '=== MineMedia 안드로이드 앱 설치 ===' -ForegroundColor Cyan
  $a = Get-Adb
  & $a start-server 2>$null | Out-Null

  # 기기 찾기 (USB, 또는 무선 디버깅 IP:포트)
  while ($true) {
    $ds = @(Get-Devices $a)
    $ok = @($ds | Where-Object { $_.State -eq 'device' })
    if ($ok.Count -gt 0) { break }
    if ($ds | Where-Object { $_.State -eq 'unauthorized' }) {
      Write-Host '폰 화면에 뜬 "USB 디버깅을 허용하시겠습니까?" 에서 [허용]을 눌러 주세요 (이 컴퓨터 항상 허용 체크).' -ForegroundColor Yellow
    } else {
      Write-Host ''
      Write-Host '연결된 폰이 없어요.' -ForegroundColor Yellow
      Write-Host '  1) 폰 설정 › 휴대전화 정보 › 소프트웨어 정보 › 빌드번호를 7번 눌러 개발자 옵션을 켬'
      Write-Host '  2) 설정 › 개발자 옵션 › USB 디버깅 켬'
      Write-Host '  3) USB 로 연결 (충전만 되는 케이블이면 안 돼요)'
    }
    $r = Read-Host 'Enter = 다시 찾기 · 무선이면 IP:포트 입력 · q = 끝'
    if ($r -eq 'q') { exit 0 }
    if ($r -match '^\d{1,3}(\.\d{1,3}){3}(:\d+)?$') {
      if ($r -notmatch ':') { $r += ':5555' }
      & $a connect $r
    }
  }

  # 여러 대면 고르기
  $dev = $ok[0]
  if ($ok.Count -gt 1) {
    Write-Host ''
    for ($i = 0; $i -lt $ok.Count; $i++) { Write-Host ("  {0}) {1}  ({2})" -f ($i + 1), $ok[$i].Model, $ok[$i].Serial) }
    $n = Read-Host '설치할 기기 번호'
    $k = 0; if ([int]::TryParse($n, [ref]$k) -and $k -ge 1 -and $k -le $ok.Count) { $dev = $ok[$k - 1] }
  }
  $s = $dev.Serial
  Write-Host ("기기: {0} ({1})" -f $dev.Model, $s) -ForegroundColor Green

  # 앱 목록: 이 폴더의 가장 새 APK + 폰에 깔린 버전
  $rows = @()
  foreach ($ap in $apps) {
    $l = Get-Latest $ap.Pat
    if (-not $l) { continue }
    $inst = (& $a -s $s shell dumpsys package $ap.Pkg 2>$null | Select-String 'versionName=(\S+)' | Select-Object -First 1)
    $iv = if ($inst) { $inst.Matches[0].Groups[1].Value } else { '' }
    $rows += [pscustomobject]@{ App = $ap; File = $l.File; Ver = $l.Ver; Inst = $iv }
  }
  if (-not $rows) { throw '이 폴더에 설치할 APK 가 없어요' }
  Write-Host ''
  for ($i = 0; $i -lt $rows.Count; $i++) {
    $r = $rows[$i]
    $st = if (-not $r.Inst) { '폰에 없음' } elseif ($r.Inst -eq $r.Ver.ToString()) { "폰에 같은 버전 $($r.Inst)" } else { "폰에 $($r.Inst)" }
    Write-Host ("  {0}) {1,-12} {2,-8} ({3})" -f ($i + 1), $r.App.Name, $r.Ver, $st)
  }
  $pick = Read-Host '설치할 번호 (예: 1 또는 1,2 · Enter = 폰보다 새것 모두)'
  $sel = @()
  if ($pick -match '\S') {
    foreach ($t in ($pick -split '[,\s]+')) { $k = 0; if ([int]::TryParse($t, [ref]$k) -and $k -ge 1 -and $k -le $rows.Count) { $sel += $rows[$k - 1] } }
  } else {
    $sel = @($rows | Where-Object { -not $_.Inst -or $_.Inst -ne $_.Ver.ToString() })
    if (-not $sel) { Write-Host '모두 이미 같은 버전이에요.' -ForegroundColor Green }
  }

  foreach ($r in $sel) {
    Write-Host ''
    Write-Host ("{0} {1} 설치 중..." -f $r.App.Name, $r.Ver)
    $o = (& $a -s $s install -r $r.File.FullName 2>&1 | Out-String)
    if ($o -match 'Success') { Write-Host '  완료' -ForegroundColor Green }
    elseif ($o -match 'INSTALL_FAILED_UPDATE_INCOMPATIBLE') {
      Write-Host '  실패: 폰에 깔린 앱이 다른 키로 서명돼 있어요. 지우고 다시 깔아야 하는데, 그러면 앱 안의 리스트·설정이 지워져요.' -ForegroundColor Red
      Write-Host '        먼저 MineMusic 동기화로 PC 에 옮겨 둔 뒤 폰에서 앱을 지우고 이 파일을 다시 실행하세요.' -ForegroundColor Red
    }
    elseif ($o -match 'INSTALL_FAILED_VERSION_DOWNGRADE') { Write-Host '  건너뜀: 폰에 더 새 버전이 깔려 있어요.' -ForegroundColor Yellow }
    elseif ($o -match 'INSTALL_FAILED_USER_RESTRICTED|INSTALL_CANCELED_BY_USER') { Write-Host '  실패: 폰에서 설치를 막았어요. 폰 화면의 설치 확인을 눌러 주세요 (샤오미 등은 개발자 옵션 › USB 로 설치 허용).' -ForegroundColor Red }
    else { Write-Host ('  실패: ' + $o.Trim()) -ForegroundColor Red }
  }
  & $a kill-server 2>$null | Out-Null
} catch {
  Write-Host ''
  Write-Host ('오류: ' + $_.Exception.Message) -ForegroundColor Red
  if ($_.Exception.Message -match 'dl.google.com|원격 서버|remote|연결') { Write-Host '인터넷 연결을 확인하세요 (처음 한 번 adb 파일을 받아야 해요).' }
}
