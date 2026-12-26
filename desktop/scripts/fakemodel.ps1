<#
.SYNOPSIS
  Runs the scripted fake model server of Kyro Desktop's tests by hand: an
  OpenAI-compatible server (and Anthropic's Messages API) on 127.0.0.1 that
  plays a script, for trying the app or a core without a real model.

.DESCRIPTION
  Builds desktop/test/fakemodel/cmd/fakemodel into a temporary folder and
  runs it; its first line is the base URL to give Kyro Desktop as a server
  (Settings › Servers › Any server by address, or settings.json's
  base_url). It never listens on a reserved port (8080, 8090-8092, 8888,
  18080); -Addr 127.0.0.1:0 takes a free one. Stop it with Ctrl+C.

  -Script takes a file, or the name of one in desktop/test/fakemodel/scripts
  (smoke, tools, kinds). A running server's script can be replaced with
  PUT /_fake/script; GET /_fake/requests lists what it was asked.

.EXAMPLE
  pwsh desktop\scripts\fakemodel.ps1 -Script tools
.EXAMPLE
  pwsh desktop\scripts\fakemodel.ps1 -Script C:\scripts\mine.json -Addr 127.0.0.1:47800 -Log
#>
param(
  [string]$Script = "smoke",
  [string]$Addr = "127.0.0.1:0",
  [switch]$Log,
  [string]$Go = ""
)
$ErrorActionPreference = "Stop"
$desk = (Resolve-Path "$PSScriptRoot\..").Path
if (-not $Go) {
  $sdk = Join-Path $env:USERPROFILE "sdk\go1.27.5\go\bin\go.exe"
  $Go = if (Test-Path $sdk) { $sdk } else { "go" }
}
if ($Script -and -not (Test-Path $Script)) {
  $named = Join-Path $desk "test\fakemodel\scripts\$Script.json"
  if (-not (Test-Path $named)) { throw "no script $Script (a file, or smoke, tools, kinds)" }
  $Script = $named
}
$tmp = Join-Path ([IO.Path]::GetTempPath()) ("kd-fake-" + [guid]::NewGuid().ToString("N").Substring(0, 6))
New-Item -ItemType Directory $tmp | Out-Null
try {
  $exe = Join-Path $tmp "fakemodel.exe"
  Push-Location $desk
  try {
    & $Go build -o $exe ./test/fakemodel/cmd/fakemodel
    if ($LASTEXITCODE) { throw "the fake model server did not build" }
  } finally { Pop-Location }
  $a = @("-addr", $Addr, "-stdin=false")
  if ($Script) { $a += @("-script", $Script) }
  if ($Log) { $a += "-log" }
  & $exe @a
} finally {
  Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
