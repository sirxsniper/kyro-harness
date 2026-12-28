<#
.SYNOPSIS
  Measures what Kyro Desktop uses against its budget (ARCHITECTURE.md
  section 9): idle CPU and memory of the app as the user runs it (no
  debugger attached; window in front and minimised), start time, idle
  CPU and memory of the driven app, a reply streamed at 1,000 tokens a
  second, the memory and start of each more session, idle sessions ended,
  and the sizes. Each WebView2 process shows by its kind (browser, GPU,
  renderer, utility) and the GPU engines' use beside the CPU. Prints the
  table (with an earlier run's figures beside it, -Baseline) and writes it
  as JSON.

.DESCRIPTION
  Builds the production app (unless -SkipBuild or -AppDir) and the fake
  model server into a throwaway run folder, then runs the E2E library's
  measure project: the real window, a throwaway home, the fake server; no
  live model, no GPU, no reserved port. The run folder is removed after;
  the JSON is kept (-Json, default %TEMP%\kd-measure-<time>.json).
  A full run takes about 5 minutes; -Quick about 1.

.EXAMPLE
  pwsh desktop\scripts\measure.ps1
.EXAMPLE
  pwsh desktop\scripts\measure.ps1 -Quick -SkipBuild
.EXAMPLE
  pwsh desktop\scripts\measure.ps1 -Quick -IdleSeconds 30 -AppDir C:\old\bin -Json old.json
  pwsh desktop\scripts\measure.ps1 -Quick -IdleSeconds 30 -Baseline old.json
.EXAMPLE
  pwsh desktop\scripts\measure.ps1 -Quick -Media
  (also idle with a reopened conversation that holds a picture, an animation and two songs Kyro Cloud made)
#>
param(
  [switch]$Quick,
  [int]$IdleSeconds = 0,
  [switch]$SkipBuild,
  [string]$AppDir = "",
  [string]$PackageDir = "",
  [string]$Json = "",
  [string]$Go = "",
  [string]$Baseline = "",
  # Also idle with a conversation that holds a picture, an animation and two songs (Kyro Cloud's).
  [switch]$Media,
  [switch]$Keep
)
$ErrorActionPreference = "Stop"
$desk = (Resolve-Path "$PSScriptRoot\..").Path
if (-not $Go) {
  $sdk = Join-Path $env:USERPROFILE "sdk\go1.27.5\go\bin\go.exe"
  $Go = if (Test-Path $sdk) { $sdk } else { "go" }
}
if (-not $Json) { $Json = Join-Path ([IO.Path]::GetTempPath()) ("kd-measure-" + (Get-Date -Format "yyyyMMdd-HHmmss") + ".json") }
$run = Join-Path ([IO.Path]::GetTempPath()) ("kd-msr-" + [guid]::NewGuid().ToString("N").Substring(0, 6))
New-Item -ItemType Directory $run | Out-Null
$failed = $true
try {
  if (-not $AppDir) {
    if ($SkipBuild) { $AppDir = Join-Path $desk "bin" }
    else {
      $AppDir = Join-Path $run "bin"
      & pwsh -NoProfile -File (Join-Path $desk "scripts\build.ps1") -Out $AppDir -Go $Go
      if ($LASTEXITCODE) { throw "the build failed" }
    }
  }
  $fake = Join-Path $run "fakemodel.exe"
  Push-Location $desk
  try {
    & $Go build -o $fake ./test/fakemodel/cmd/fakemodel
    if ($LASTEXITCODE) { throw "the fake model server did not build" }
  } finally { Pop-Location }
  $env:KD_APP_DIR = $AppDir
  $env:KD_FAKEMODEL = $fake
  $env:KD_RUN_DIR = $run
  $env:KD_MEASURE_JSON = $Json
  if ($Quick) { $env:KD_MEASURE_QUICK = "1" }
  if ($Media) { $env:KD_MEASURE_MEDIA = "1" }
  if ($IdleSeconds -gt 0) { $env:KD_MEASURE_IDLE = "$IdleSeconds" }
  if ($PackageDir) { $env:KD_PACKAGE_DIR = $PackageDir }
  if ($Baseline) { $env:KD_MEASURE_BASELINE = (Resolve-Path $Baseline).Path }
  Push-Location (Join-Path $desk "e2e")
  try {
    if (-not (Test-Path node_modules)) {
      $env:PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD = "1"
      npm ci --no-audit --no-fund
      if ($LASTEXITCODE) { throw "npm ci failed in desktop\e2e" }
    }
    & npx playwright test --project=measure --reporter=list
    $failed = [bool]$LASTEXITCODE
  } finally { Pop-Location }
} finally {
  foreach ($v in "KD_APP_DIR", "KD_FAKEMODEL", "KD_RUN_DIR", "KD_MEASURE_JSON", "KD_MEASURE_QUICK", "KD_MEASURE_MEDIA", "KD_MEASURE_IDLE", "KD_PACKAGE_DIR", "KD_MEASURE_BASELINE") { Remove-Item "Env:$v" -ErrorAction SilentlyContinue }
  if ($failed -or $Keep) { Write-Host "kept: $run" }
  else {
    for ($i = 0; $i -lt 20 -and (Test-Path $run); $i++) {
      Remove-Item -Recurse -Force $run -ErrorAction SilentlyContinue
      if (Test-Path $run) { Start-Sleep -Milliseconds 500 }
    }
  }
}
if (Test-Path $Json) { Write-Host "measurements: $Json" }
if ($failed) { exit 1 }
