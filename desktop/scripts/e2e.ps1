<#
.SYNOPSIS
  Runs Kyro Desktop's end-to-end tests in the real window: builds the app
  and the fake model server into a throwaway run folder, runs the Playwright
  specs (project app, or another), and removes the run folder when they
  pass (it is kept, with its screenshots and logs, when they fail).

.DESCRIPTION
  Every app a spec starts gets its own throwaway home (KYRO_DESKTOP_HOME and
  KYRO_HOME inside the run folder), a fake model server on a free port, and
  WebView2's debugging port on another free port (KYRO_DESKTOP_CDP_PORT);
  the real %APPDATA%\Kyro Desktop and ~/.kyro are never touched, and no
  reserved port (8080, 8090-8092, 8888, 18080) is used. Each app is closed
  with `kyro-desktop --quit` on its own home.

  Needs Go 1.27, Node 22+, wails3 (for the build) and the installed
  WebView2 runtime; no browser is downloaded.

.EXAMPLE
  pwsh desktop\scripts\e2e.ps1
.EXAMPLE
  pwsh desktop\scripts\e2e.ps1 -SkipBuild -Grep smoke
.EXAMPLE
  pwsh desktop\scripts\e2e.ps1 -Project mock
.EXAMPLE
  pwsh desktop\scripts\e2e.ps1 -SkipBuild -PackageDir desktop\bin\packages -Grep "portable|installer"
.EXAMPLE
  pwsh desktop\scripts\e2e.ps1 -SkipBuild -PackageDir desktop\bin\packages -PreviousSetup <last release>\KyroDesktop-Setup-x64.exe -Grep packages
#>
param(
  [string]$Project = "app",
  [string]$Grep = "",
  [string]$Go = "",
  [switch]$SkipBuild,
  [switch]$Keep,
  [string]$AppDir = "",
  [string]$PackageDir = "",
  # The last release's installer: the packages spec updates it to -PackageDir's.
  [string]$PreviousSetup = ""
)
$ErrorActionPreference = "Stop"
$desk = (Resolve-Path "$PSScriptRoot\..").Path
if (-not $Go) {
  $sdk = Join-Path $env:USERPROFILE "sdk\go1.27.5\go\bin\go.exe"
  $Go = if (Test-Path $sdk) { $sdk } else { "go" }
}
# A short folder: WebView2's data nests deep inside each throwaway home.
$run = Join-Path ([IO.Path]::GetTempPath()) ("kd-e2e-" + [guid]::NewGuid().ToString("N").Substring(0, 6))
New-Item -ItemType Directory $run | Out-Null
Write-Host "run folder: $run"
$failed = $true
try {
  if ($Project -ne "mock") {
    if (-not $AppDir) {
      $AppDir = Join-Path $run "bin"
      if ($SkipBuild) { $AppDir = Join-Path $desk "bin" }
      else {
        & pwsh -NoProfile -File (Join-Path $desk "scripts\build.ps1") -Out $AppDir -Go $Go
        if ($LASTEXITCODE) { throw "the build failed" }
      }
    }
    if (-not (Test-Path (Join-Path $AppDir "kyro-desktop.exe"))) { throw "no kyro-desktop.exe in $AppDir" }
    $fake = Join-Path $run "fakemodel.exe"
    Push-Location $desk
    try {
      & $Go build -o $fake ./test/fakemodel/cmd/fakemodel
      if ($LASTEXITCODE) { throw "the fake model server did not build" }
    } finally { Pop-Location }
    $env:KD_APP_DIR = $AppDir
    $env:KD_FAKEMODEL = $fake
  }
  $env:KD_RUN_DIR = $run
  $env:KD_GO = $Go
  if ($PackageDir) { $env:KD_PACKAGE_DIR = (Resolve-Path $PackageDir).Path }
  if ($PreviousSetup) { $env:KD_PREVIOUS_SETUP = (Resolve-Path $PreviousSetup).Path }
  Push-Location (Join-Path $desk "e2e")
  try {
    if (-not (Test-Path node_modules)) {
      $env:PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD = "1"
      npm ci --no-audit --no-fund
      if ($LASTEXITCODE) { throw "npm ci failed in desktop\e2e" }
    }
    $pwArgs = @("playwright", "test", "--project=$Project")
    if ($Grep) { $pwArgs += @("--grep", $Grep) }
    & npx @pwArgs
    $failed = [bool]$LASTEXITCODE
  } finally { Pop-Location }
} finally {
  foreach ($v in "KD_APP_DIR", "KD_FAKEMODEL", "KD_RUN_DIR", "KD_GO", "KD_PACKAGE_DIR", "KD_PREVIOUS_SETUP") { Remove-Item "Env:$v" -ErrorAction SilentlyContinue }
  if ($failed -or $Keep) {
    Write-Host "kept: $run (results\ has each failed test's screenshot, screen text, events and logs)"
  } else {
    for ($i = 0; $i -lt 20 -and (Test-Path $run); $i++) {
      Remove-Item -Recurse -Force $run -ErrorAction SilentlyContinue
      if (Test-Path $run) { Start-Sleep -Milliseconds 500 }
    }
  }
}
if ($failed) { exit 1 }
