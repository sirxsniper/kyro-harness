# A/B run of two Kyro Code checkouts against one local OpenAI-compatible
# server: builds both, measures their prompt sizes (kyro bench speed), runs
# the same bench set with each in one copy of bench/ (so the second run's
# report is compared with the first), and prints the comparison.
#
#   pwsh bench/ab.ps1                                  # main vs this checkout, basic set, Lyra on 127.0.0.1:8091
#   pwsh bench/ab.ps1 -Model Kyro -Parallel 1          # another model the server lists
#   pwsh bench/ab.ps1 -Set hard -Repeat 3              # the hard set, three runs of each task
#   pwsh bench/ab.ps1 -Tasks go-counter,py-slugify     # a few tasks only
#
# Everything goes under -Work (default %TEMP%\kyro-ab): the two binaries, a
# throwaway KYRO_HOME with the server as its one provider (your ~/.kyro is
# never read or written), the copy of bench/ with both results, and the task
# copies. Time: the basic set is 29 tasks with limits of 3 to 7 minutes each,
# 111 minutes at most one after the other, divided by -Parallel; a fast
# local model takes 7 to 15 minutes a side at -Parallel 2, a slow one up to
# an hour. Nothing else should use the server while it runs.
#
# What to compare in the report (the new run's .md, and the "Before" line):
#   Passed (X of 29) must not drop; Timed out first when it does.
#   Ended verified, Tool errors, Bad JSON: not worse.
#   Prompt tokens: lower with the shorter tool definitions and prompt.
#   Completion tokens and time: about the same.
param(
    [string]$Base = "http://127.0.0.1:8091/v1",
    [string]$Model = "Lyra",
    [string]$Set = "basic",
    [string]$Tasks = "",
    [int]$Parallel = 2,
    [int]$Repeat = 1,
    [string]$Effort = "",
    [string]$KeyEnv = "",   # the server's key is read from this environment variable (a server started with a key file)
    [string]$Work = (Join-Path $env:TEMP "kyro-ab"),
    [string]$OldRepo = "D:\Projects\kyro-harness",
    [string]$NewRepo = (Split-Path -Parent $PSScriptRoot),
    [string]$Go = "C:\Users\xSniper\sdk\go1.27.5\go\bin\go.exe",
    [switch]$SkipBuild,
    [switch]$SpeedOnly
)
$ErrorActionPreference = "Stop"

$bin = Join-Path $Work "bin"
$home_ = Join-Path $Work "home"
$benchDir = Join-Path $Work "bench"
$old = Join-Path $bin "kyro-old.exe"
$new = Join-Path $bin "kyro-new.exe"
New-Item -ItemType Directory -Force $bin, $home_, $benchDir, (Join-Path $Work "work") | Out-Null

if (-not $SkipBuild) {
    Write-Host "Building $OldRepo -> $old"
    & $Go -C $OldRepo build -o $old ./cmd/kyro
    if ($LASTEXITCODE -ne 0) { throw "build of $OldRepo failed" }
    Write-Host "Building $NewRepo -> $new"
    & $Go -C $NewRepo build -o $new ./cmd/kyro
    if ($LASTEXITCODE -ne 0) { throw "build of $NewRepo failed" }
}

# The throwaway home: one provider, the server, and its model. mode is
# not needed: each task runs in the mode its meta.json says.
$settings = [ordered]@{
    providers = @([ordered]@{ name = "local"; kind = "openai"; base_url = $Base })
    model     = [ordered]@{ provider = "local"; model = $Model }
}
if ($KeyEnv -ne "") { $settings.providers[0].key_env = $KeyEnv }
if ($Effort -ne "") { $settings.effort = $Effort; $settings.effort_picked = $true }
$settings | ConvertTo-Json -Depth 5 | Set-Content -Encoding utf8 (Join-Path $home_ "settings.json")
$env:KYRO_HOME = $home_
$env:KYRO_KILL_SCOPE = "kyro-ab"
$env:KYRO_BENCH_WORK = Join-Path $Work "work"

# One copy of bench/ for both runs: tasks, lib.sh (the hard set's checks
# source it), and a results folder they share.
$tasksSrc = Join-Path $NewRepo "bench\tasks"
if (Test-Path (Join-Path $benchDir "tasks")) { Remove-Item -Recurse -Force (Join-Path $benchDir "tasks") }
Copy-Item -Recurse $tasksSrc (Join-Path $benchDir "tasks")
Copy-Item (Join-Path $NewRepo "bench\lib.sh") $benchDir
New-Item -ItemType Directory -Force (Join-Path $benchDir "results") | Out-Null

function Speed($exe, $label) {
    $j = & $exe bench speed --no-model --runs 3 --json 2>$null | ConvertFrom-Json
    "{0,-6} {1,-12} tools {2}  tool defs {3} chars, about {4} tokens  system prompt {5} chars" -f $label, $j.version, $j.tool_count, $j.tool_chars, $j.tool_tokens_est, $j.system_chars
}
Write-Host ""
Write-Host "Prompt sizes (estimate, 3.5 characters a token):"
Write-Host (Speed $old "old")
Write-Host (Speed $new "new")
if ($SpeedOnly) { exit 0 }

$runArgs = @("bench", "run", "--set", $Set, "--dir", $benchDir, "--parallel", $Parallel, "--repeat", $Repeat)
if ($Tasks -ne "") { $runArgs += @("--tasks", $Tasks) }
if ($Effort -ne "") { $runArgs += @("--effort", $Effort) }

function Newest { Get-ChildItem (Join-Path $benchDir "results") -Filter *.json | Sort-Object Name | Select-Object -Last 1 }

Write-Host ""
Write-Host "A: $old on $Model at $Base"
$startA = Get-Date
& $old @runArgs
Write-Host ("A took {0:n0} s" -f ((Get-Date) - $startA).TotalSeconds)
$resA = Newest

Write-Host ""
Write-Host "B: $new on $Model at $Base"
$startB = Get-Date
& $new @runArgs
$codeB = $LASTEXITCODE
Write-Host ("B took {0:n0} s" -f ((Get-Date) - $startB).TotalSeconds)
$resB = Newest

Write-Host ""
Write-Host "Comparison (B against A):"
& $new bench report $resB.FullName --against $resA.FullName
Write-Host ""
Write-Host "Reports: $($resA.FullName -replace '\.json$','.md') (A), $($resB.FullName -replace '\.json$','.md') (B)"
if ($codeB -ne 0) { Write-Host "B's pass rate dropped against A (exit $codeB): read the Timed out column first." }
