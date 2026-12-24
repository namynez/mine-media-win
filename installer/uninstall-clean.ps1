# MineMedia 제거 정리 (제거 프로그램이 실행). -AI 로컬 AI · -Data 설정·기록·받아 둔 것 · -Mine 내가 만든 녹화·장면 사진
param([switch]$AI, [switch]$Data, [switch]$Mine, [string]$Report)
$ErrorActionPreference = 'SilentlyContinue'
$L = $env:LOCALAPPDATA
$apps = @('TubeDeck', 'KpopChartPlayer', 'MineImageViewer', 'MinePCRemote', 'MineMediaTray', 'MineMedia')
$roots = $apps | ForEach-Object { Join-Path $L $_ }
$out = New-Object System.Collections.Generic.List[string]

# 1) MineMedia 가 띄워 둔 것을 끔: AI 도우미(python), ffmpeg·yt-dlp, Claude 가 띄운 MineMediaMCP, PC 제어 PowerShell, 앱 창(Edge 프로필)
$me = $PID
foreach ($p in @(Get-CimInstance Win32_Process)) {
  if ($p.ProcessId -eq $me) { continue }
  $hit = $p.Name -ieq 'MineMediaMCP.exe'
  if (-not $hit) {
    foreach ($r in $roots) {
      if (($p.ExecutablePath -and $p.ExecutablePath.StartsWith($r + '\', 'OrdinalIgnoreCase')) -or ($p.CommandLine -and $p.CommandLine.IndexOf($r, [StringComparison]::OrdinalIgnoreCase) -ge 0)) { $hit = $true; break }
    }
  }
  if ($hit) { Stop-Process -Id $p.ProcessId -Force }
}
Start-Sleep -Milliseconds 1500

# 2) 사용자가 설정에서 바꾼 저장 폴더 (지우지 않고 알려 줌: 다른 파일이 함께 있을 수 있음)
$custom = @()
foreach ($f in @(Get-ChildItem -LiteralPath (Join-Path $L 'TubeDeck') -Recurse -Depth 3 -Filter 'library.json')) {
  try { $j = Get-Content -LiteralPath $f.FullName -Raw -Encoding UTF8 | ConvertFrom-Json; if ($j.settings.offlineDir) { $custom += [string]$j.settings.offlineDir } } catch {}
}
$ks = Join-Path $L 'KpopChartPlayer\settings.json'
if (Test-Path -LiteralPath $ks) {
  try { $j = Get-Content -LiteralPath $ks -Raw -Encoding UTF8 | ConvertFrom-Json; if ($j.cacheDir) { $custom += [string]$j.cacheDir }; if ($j.keepDir) { $custom += [string]$j.keepDir } } catch {}
}
foreach ($c in ($custom | Sort-Object -Unique)) {
  $inside = $false
  foreach ($r in $roots) { if ($c.StartsWith($r, 'OrdinalIgnoreCase')) { $inside = $true } }
  if (-not $inside -and (Test-Path -LiteralPath $c)) { $out.Add("CUSTOM|$c") }
}

# 3) 지우기 (경로가 길어도 되게 \\?\ 로)
function Remove-Dir([string]$d) {
  if (-not (Test-Path -LiteralPath $d)) { return }
  cmd /c "rd /s /q `"\\?\$d`"" 2>$null | Out-Null
  if (Test-Path -LiteralPath $d) { Start-Sleep -Seconds 2; cmd /c "rd /s /q `"\\?\$d`"" 2>$null | Out-Null }
  if (Test-Path -LiteralPath $d) { Remove-Item -LiteralPath $d -Recurse -Force }
  if (Test-Path -LiteralPath $d) { $script:out.Add("LEFT|$d") }
}
$mm = Join-Path $L 'MineMedia'
if ($AI) { Remove-Dir (Join-Path $mm 'ai') }
if ($Data) {
  foreach ($a in $apps) {
    $d = Join-Path $L $a
    if ($a -eq 'MineMedia' -and -not $AI -and (Test-Path -LiteralPath $d)) {
      # 로컬 AI 는 남기고 나머지(플러그인·되돌리기 기록·PC 제어 사본 등)만
      foreach ($c in @(Get-ChildItem -LiteralPath $d -Force)) { if ($c.Name -ne 'ai') { if ($c.PSIsContainer) { Remove-Dir $c.FullName } else { Remove-Item -LiteralPath $c.FullName -Force } } }
    } else { Remove-Dir $d }
  }
}
if ((Test-Path -LiteralPath $mm) -and -not (Get-ChildItem -LiteralPath $mm -Force)) { Remove-Dir $mm } # 비었으면
if ($Mine) {
  $vid = [Environment]::GetFolderPath('MyVideos'); $pic = [Environment]::GetFolderPath('MyPictures')
  foreach ($d in @((Join-Path $vid 'MineMedia 녹화'), (Join-Path $env:USERPROFILE 'Videos\MineMedia 녹화'), (Join-Path $pic 'TubeDeck'), (Join-Path $env:USERPROFILE 'Pictures\TubeDeck')) | Sort-Object -Unique) { Remove-Dir $d }
}
if ($Report) { $out.Insert(0, 'MM'); [IO.File]::WriteAllLines($Report, $out, [Text.Encoding]::Unicode) } # NSIS FileReadUTF16LE 로 읽음, 첫 줄은 BOM 자리
