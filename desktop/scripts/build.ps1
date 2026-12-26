<#
.SYNOPSIS
  Builds Kyro Desktop for Windows: the frontend, the window (kyro-desktop.exe)
  and the session core (kyro-desktop-core.exe, cmd/kyro built with the
  desktop tag), into desktop\bin.

.DESCRIPTION
  Needs Go 1.27 (go on PATH, or -Go), Node 22+ and wails3
  (go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0). The Windows
  resources (icon, manifest, version) are made for each program and removed
  right after its build: a .syso left in cmd/kyro would go into Kyro Code's
  own builds.

.EXAMPLE
  pwsh desktop\scripts\build.ps1 -Version 0.1.0
#>
param(
  [string]$Version = "0.1.0-dev",
  [string]$Out = "",
  [string]$Go = "go",
  [string]$Wails = "wails3",
  [switch]$SkipFrontend,
  [switch]$Dev
)
$ErrorActionPreference = "Stop"
$desk = (Resolve-Path "$PSScriptRoot\..").Path
$root = (Resolve-Path "$desk\..").Path
if (-not $Out) { $Out = Join-Path $desk "bin" }
New-Item -ItemType Directory -Force $Out | Out-Null
if (-not (Get-Command $Wails -ErrorAction SilentlyContinue)) {
  $w = Join-Path $env:USERPROFILE "go\bin\wails3.exe"
  if (Test-Path $w) { $Wails = $w } else { throw "wails3 is missing: go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0" }
}
$num = ($Version -replace '^v', '') -replace '-.*$', ''
if ($num -notmatch '^\d+\.\d+\.\d+$') { $num = "0.1.0" }

function Write-Info($src, $dst, $fileVersion) {
  $j = Get-Content $src -Raw | ConvertFrom-Json
  $j.fixed.file_version = $fileVersion; $j.fixed.product_version = $fileVersion
  $j.info."0409".FileVersion = $fileVersion; $j.info."0409".ProductVersion = $Version
  $j | ConvertTo-Json -Depth 5 | Set-Content -Encoding UTF8 $dst
}

# 1. The frontend.
if (-not $SkipFrontend) {
  Push-Location (Join-Path $desk "frontend")
  try {
    if (-not (Test-Path node_modules)) { npm ci --no-audit --no-fund; if ($LASTEXITCODE) { throw "npm ci failed" } }
    npm run build; if ($LASTEXITCODE) { throw "the frontend did not build" }
  } finally { Pop-Location }
}

$tmp = Join-Path ([IO.Path]::GetTempPath()) ("kd-build-" + [guid]::NewGuid().ToString("N").Substring(0, 8))
New-Item -ItemType Directory $tmp | Out-Null
try {
  # 2. The window.
  Write-Info "$desk\build\windows\info.json" "$tmp\info.json" $num
  $syso = Join-Path $desk "rsrc_windows_amd64.syso"
  & $Wails generate syso -arch amd64 -icon "$desk\build\windows\icon.ico" -manifest "$desk\build\windows\kyro-desktop.exe.manifest" -info "$tmp\info.json" -out $syso | Out-Null
  try {
    Push-Location $desk
    $tags = if ($Dev) { "" } else { "-tags=production" }
    $ld = "-w -s -H windowsgui -X github.com/sirxsniper/kyro-harness/desktop/internal/ui.Version=$Version -X github.com/sirxsniper/kyro-harness/internal/version.Version=$Version"
    & $Go build $tags -trimpath -buildvcs=false -ldflags $ld -o (Join-Path $Out "kyro-desktop.exe") .
    if ($LASTEXITCODE) { throw "the window did not build" }
  } finally { Pop-Location; Remove-Item -Force $syso -ErrorAction SilentlyContinue }

  # 3. The session core: cmd/kyro with the desktop tag.
  Write-Info "$desk\build\windows\core-info.json" "$tmp\core-info.json" $num
  $coreSyso = Join-Path $root "cmd\kyro\zz_desktop_core_windows_amd64.syso"
  & $Wails generate syso -arch amd64 -icon "$desk\build\windows\icon.ico" -manifest "$desk\build\windows\kyro-desktop-core.exe.manifest" -info "$tmp\core-info.json" -out $coreSyso | Out-Null
  try {
    Push-Location $root
    $ld = "-s -w -X github.com/sirxsniper/kyro-harness/internal/version.Version=$Version"
    & $Go build -tags=desktop -trimpath -buildvcs=false -ldflags $ld -o (Join-Path $Out "kyro-desktop-core.exe") ./cmd/kyro
    if ($LASTEXITCODE) { throw "the session core did not build" }
  } finally { Pop-Location; Remove-Item -Force $coreSyso -ErrorAction SilentlyContinue }
} finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}

Get-ChildItem $Out -Filter "kyro-desktop*.exe" | ForEach-Object { "{0,-24} {1,8:N1} MB" -f $_.Name, ($_.Length / 1MB) }
