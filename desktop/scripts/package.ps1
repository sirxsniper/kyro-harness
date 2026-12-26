<#
.SYNOPSIS
  Makes Kyro Desktop's two downloads for Windows x64: the per-user installer
  "KyroDesktop-Setup-x64.exe" and the one-file portable app
  "KyroDesktop-x64.exe", with checksums.txt, into an output folder. The
  version is in each program's file details (and the release's tag,
  desktop-v<v>), not in the names, so a release's links stay the same.

.DESCRIPTION
  1. Builds the frontend, the window and the session core into desktop\bin
     (scripts/build.ps1), unless -SkipBuild.
  2. The portable app: the window built with -tags portable, carrying the
     core (desktop/portable.go embeds bin\kyro-desktop-core.exe); it puts
     the core once in "Kyro Desktop Data\bin" beside itself and keeps its
     home there.
  3. The installer (desktop/build/installer/setup, Go, no NSIS needed): the
     window and the core compressed inside it; installs into
     %LOCALAPPDATA%\Programs\Kyro Desktop without administrator rights, a
     Start menu entry, "Open in Kyro Desktop" on folders, App Paths, its
     uninstall entry (HKCU); /S silent for updates; the uninstaller keeps
     %APPDATA%\Kyro Desktop unless asked.
  4. checksums.txt: "<sha256>  <name>" for both, as the app's updater reads.

  Nothing is installed or run: the packages are only made.

.EXAMPLE
  pwsh desktop\scripts\package.ps1 -Version 0.1.0
#>
param(
  [string]$Version = "0.1.0-dev",
  [string]$Out = "",
  [string]$Go = "",
  [string]$Wails = "wails3",
  [switch]$SkipBuild
)
$ErrorActionPreference = "Stop"
$desk = (Resolve-Path "$PSScriptRoot\..").Path
if (-not $Out) { $Out = Join-Path $desk "bin\packages" }
New-Item -ItemType Directory -Force $Out | Out-Null
if (-not $Go) {
  $sdk = Join-Path $env:USERPROFILE "sdk\go1.27.5\go\bin\go.exe"
  $Go = if (Test-Path $sdk) { $sdk } else { "go" }
}
if (-not (Get-Command $Wails -ErrorAction SilentlyContinue)) {
  $w = Join-Path $env:USERPROFILE "go\bin\wails3.exe"
  if (Test-Path $w) { $Wails = $w } else { throw "wails3 is missing: go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0" }
}
$num = ($Version -replace '^v', '') -replace '-.*$', ''
if ($num -notmatch '^\d+\.\d+\.\d+$') { $num = "0.1.0" }
$bin = Join-Path $desk "bin"

function Write-Info($src, $dst) {
  $j = Get-Content $src -Raw | ConvertFrom-Json
  $j.fixed.file_version = $num; $j.fixed.product_version = $num
  $j.info."0409".FileVersion = $num; $j.info."0409".ProductVersion = $Version
  $j | ConvertTo-Json -Depth 5 | Set-Content -Encoding UTF8 $dst
}

function Write-Gzip($src, $dst) {
  $in = [IO.File]::OpenRead($src)
  $out = [IO.File]::Create($dst)
  $gz = New-Object IO.Compression.GZipStream($out, [IO.Compression.CompressionLevel]::SmallestSize)
  try { $in.CopyTo($gz) } finally { $gz.Dispose(); $out.Dispose(); $in.Dispose() }
}

# 1. The app.
if (-not $SkipBuild) {
  & pwsh -NoProfile -File (Join-Path $desk "scripts\build.ps1") -Version $Version -Go $Go -Wails $Wails
  if ($LASTEXITCODE) { throw "the build failed" }
}
foreach ($f in "kyro-desktop.exe", "kyro-desktop-core.exe") {
  if (-not (Test-Path (Join-Path $bin $f))) { throw "$f is not in $bin (build first)" }
}

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("kd-pkg-" + [guid]::NewGuid().ToString("N").Substring(0, 8))
New-Item -ItemType Directory $tmp | Out-Null
$portable = Join-Path $Out "KyroDesktop-x64.exe"
$setup = Join-Path $Out "KyroDesktop-Setup-x64.exe"
try {
  # 2. The portable app: the window with its core inside.
  Write-Info "$desk\build\windows\info.json" "$tmp\info.json"
  $syso = Join-Path $desk "rsrc_windows_amd64.syso"
  & $Wails generate syso -arch amd64 -icon "$desk\build\windows\icon.ico" -manifest "$desk\build\windows\kyro-desktop.exe.manifest" -info "$tmp\info.json" -out $syso | Out-Null
  try {
    Push-Location $desk
    $ld = "-w -s -H windowsgui -X github.com/sirxsniper/kyro-harness/desktop/internal/ui.Version=$Version -X github.com/sirxsniper/kyro-harness/internal/version.Version=$Version"
    & $Go build "-tags=production,portable" -trimpath -buildvcs=false -ldflags $ld -o $portable .
    if ($LASTEXITCODE) { throw "the portable app did not build" }
  } finally { Pop-Location; Remove-Item -Force $syso -ErrorAction SilentlyContinue }

  # 3. The installer: the programs compressed inside it.
  $setupDir = Join-Path $desk "build\installer\setup"
  $payload = Join-Path $setupDir "payload"
  Remove-Item -Recurse -Force $payload -ErrorAction SilentlyContinue
  New-Item -ItemType Directory $payload | Out-Null
  try {
    foreach ($f in "kyro-desktop.exe", "kyro-desktop-core.exe") { Write-Gzip (Join-Path $bin $f) (Join-Path $payload "$f.gz") }
    Set-Content -NoNewline -Encoding ASCII (Join-Path $payload "version.txt") $Version
    Write-Info "$desk\build\installer\setup-info.json" "$tmp\setup-info.json"
    $setupSyso = Join-Path $setupDir "rsrc_windows_amd64.syso"
    & $Wails generate syso -arch amd64 -icon "$desk\build\windows\icon.ico" -manifest "$desk\build\installer\setup.exe.manifest" -info "$tmp\setup-info.json" -out $setupSyso | Out-Null
    try {
      Push-Location $desk
      & $Go build -tags=setup -trimpath -buildvcs=false -ldflags "-w -s -H windowsgui" -o $setup ./build/installer/setup
      if ($LASTEXITCODE) { throw "the installer did not build" }
    } finally { Pop-Location; Remove-Item -Force $setupSyso -ErrorAction SilentlyContinue }
  } finally { Remove-Item -Recurse -Force $payload -ErrorAction SilentlyContinue }

  # 4. Checksums, as the updater reads them.
  $lines = foreach ($f in $setup, $portable) { "{0}  {1}" -f (Get-FileHash -Algorithm SHA256 $f).Hash.ToLower(), (Split-Path $f -Leaf) }
  Set-Content -Encoding ASCII (Join-Path $Out "checksums.txt") $lines
} finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}

Get-ChildItem $Out | ForEach-Object { "{0,-40} {1,8:N1} MB" -f $_.Name, ($_.Length / 1MB) }
