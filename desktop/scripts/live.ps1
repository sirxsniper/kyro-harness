<#
.SYNOPSIS
  Runs Kyro Desktop's live suite: the real window against a real model
  server (the model already loaded there), every scenario of
  desktop\e2e\specs\live, with screenshots and a results file.

.DESCRIPTION
  It never starts, loads or switches a model: it checks that -Model is
  listed and loaded at -Base first, and every request the app sends is
  checked to name it. The server's key is read from -KeyFile into the
  environment variable -KeyEnv (unless that variable is set already); it is
  never printed, written or put on a command line, and the app's server is
  saved with key_env naming that variable.

  Each app runs in a throwaway home under a short run folder (-RunRoot, a
  folder per run): KYRO_DESKTOP_HOME and KYRO_HOME there, KYRO_KILL_SCOPE
  the run folder, KYRO_NO_LOCAL_SCAN=1, and reserved_ports 8080, 8090-8092,
  8888 and 18080 in each session's settings. Nothing in the real
  %APPDATA%\Kyro Desktop or ~/.kyro is read or written. The run folder is
  removed when every scenario passed (kept with -Keep or on a failure); the
  screenshots and live-results-<model>.json stay in -Shots.

  It refuses to start while one of -HoldFiles exists (the owner's
  "no GPU now" switches).

.EXAMPLE
  pwsh desktop\scripts\live.ps1 -Model Lyra -Vision
.EXAMPLE
  pwsh desktop\scripts\live.ps1 -Model Nova -Grep "L3:|L4:" -SkipBuild
#>
param(
  [Parameter(Mandatory = $true)][string]$Model,
  [switch]$Vision,
  [string]$Grep = "",
  [string]$Shots = "",
  [string]$Base = "http://127.0.0.1:8090/v1",
  [string]$KeyEnv = "KC_LIVE_KEY",
  [string]$KeyFile = "D:\Kyro Engine\engine.key",
  [string]$RunRoot = "D:\temp\kdl",
  [string]$AppDir = "",
  [switch]$SkipBuild,
  [string]$Go = "",
  [switch]$Keep,
  [string[]]$HoldFiles = @("E:\turbot-gates\flashnext\test\locks\GAMING", "E:\turbot-gates\STOP_GPU")
)
$ErrorActionPreference = "Stop"
$desk = (Resolve-Path "$PSScriptRoot\..").Path
foreach ($h in $HoldFiles) {
  if ($h -and (Test-Path -LiteralPath $h)) { throw "not now: $h exists (no GPU use while it does)" }
}
if (-not $Go) {
  $sdk = Join-Path $env:USERPROFILE "sdk\go1.27.5\go\bin\go.exe"
  $Go = if (Test-Path $sdk) { $sdk } else { "go" }
}

# The key: into the environment only.
if (-not [Environment]::GetEnvironmentVariable($KeyEnv)) {
  if ($KeyFile -and (Test-Path -LiteralPath $KeyFile)) {
    [Environment]::SetEnvironmentVariable($KeyEnv, ([IO.File]::ReadAllText($KeyFile)).Trim(), "Process")
  } else {
    Write-Host "no key: `$$KeyEnv is not set and $KeyFile is missing (a server that needs none is fine)"
  }
}

# The model must be loaded there already: the suite never loads one.
$headers = @{}
$key = [Environment]::GetEnvironmentVariable($KeyEnv)
if ($key) { $headers["Authorization"] = "Bearer $key" }
try {
  $list = Invoke-RestMethod -Uri ($Base.TrimEnd("/") + "/models") -Headers $headers -TimeoutSec 20
} catch {
  throw "the server at $Base did not list its models: $($_.Exception.Message)"
} finally { $key = $null; $headers = $null }
$row = @($list.data) | Where-Object { $_.id -eq $Model } | Select-Object -First 1
if (-not $row) { throw "$Model is not listed at $Base ($((@($list.data) | ForEach-Object id) -join ', '))" }
$state = if ($row.status.value) { $row.status.value } elseif ($null -ne $row.loaded) { if ($row.loaded) { "loaded" } else { "unloaded" } } else { "loaded" }
if ($state -ne "loaded") { throw "$Model is $state at ${Base}: load it first (the live suite never loads a model)" }
$ctx = if ($row.context_length) { $row.context_length } else { "?" }
Write-Host "live: $Model at $Base (loaded, context $ctx)"

# A short run folder: WebView2's data nests deep inside each throwaway home.
New-Item -ItemType Directory -Force $RunRoot | Out-Null
$run = Join-Path $RunRoot ([guid]::NewGuid().ToString("N").Substring(0, 6))
New-Item -ItemType Directory $run | Out-Null
if (-not $Shots) { $Shots = Join-Path $RunRoot ("shots\" + $Model.ToLower()) }
New-Item -ItemType Directory -Force $Shots | Out-Null
Write-Host "run folder: $run"
Write-Host "screenshots and results: $Shots"
$set = @{
  KD_RUN_DIR = $run; KD_LIVE_MODEL = $Model; KD_LIVE_BASE = $Base; KD_LIVE_KEY_ENV = $KeyEnv
  KD_LIVE_VISION = $(if ($Vision) { "1" } else { "" }); KD_LIVE_SHOTS = $Shots; KD_LIVE_OUT = $Shots; KD_GO = $Go
  KYRO_DESKTOP_HOME = (Join-Path $run "home"); KYRO_HOME = (Join-Path $run "kyro"); KYRO_KILL_SCOPE = $run; KYRO_NO_LOCAL_SCAN = "1"
}
$failed = $true
try {
  foreach ($k in $set.Keys) { [Environment]::SetEnvironmentVariable($k, $set[$k], "Process") }
  if (-not $AppDir) {
    if ($SkipBuild) { $AppDir = Join-Path $desk "bin" }
    else {
      $AppDir = Join-Path $run "bin"
      & pwsh -NoProfile -File (Join-Path $desk "scripts\build.ps1") -Out $AppDir -Go $Go
      if ($LASTEXITCODE) { throw "the build failed" }
    }
  }
  if (-not (Test-Path (Join-Path $AppDir "kyro-desktop.exe"))) { throw "no kyro-desktop.exe in $AppDir" }
  $env:KD_APP_DIR = (Resolve-Path $AppDir).Path
  Push-Location (Join-Path $desk "e2e")
  try {
    if (-not (Test-Path node_modules)) {
      $env:PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD = "1"
      npm ci --no-audit --no-fund
      if ($LASTEXITCODE) { throw "npm ci failed in desktop\e2e" }
    }
    $pwArgs = @("playwright", "test", "--project=live")
    if ($Grep) { $pwArgs += @("--grep", $Grep) }
    & npx @pwArgs
    $failed = [bool]$LASTEXITCODE
  } finally { Pop-Location }
} finally {
  $results = Join-Path $Shots ("live-results-" + $Model.ToLower() + ".json")
  if (Test-Path $results) {
    $r = Get-Content $results -Raw | ConvertFrom-Json
    foreach ($p in $r.PSObject.Properties) {
      if ($p.Name -notmatch '^L\d+$') { continue }
      $v = $p.Value
      $mark = if ($v.status -eq "skipped") { "skip" } elseif ($v.pass) { "pass" } else { "FAIL" }
      Write-Host ("{0,-4} {1,-5} {2,7:n0} s  {3}" -f $p.Name, $mark, ($v.ms / 1000), $v.title)
    }
  }
  foreach ($k in @($set.Keys) + "KD_APP_DIR") { Remove-Item "Env:$k" -ErrorAction SilentlyContinue }
  [Environment]::SetEnvironmentVariable($KeyEnv, $null, "Process")
  if ($failed -or $Keep) {
    Write-Host "kept: $run (results\ has each failed scenario's screenshot, screen text, events and logs)"
  } else {
    for ($i = 0; $i -lt 20 -and (Test-Path $run); $i++) {
      Remove-Item -Recurse -Force $run -ErrorAction SilentlyContinue
      if (Test-Path $run) { Start-Sleep -Milliseconds 500 }
    }
  }
}
if ($failed) { exit 1 }
