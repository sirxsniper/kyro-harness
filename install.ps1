# Kyro Harness installer for Windows.
#   irm <install.ps1 address> | iex
# While the repository is private this needs a GitHub sign-in: the GitHub CLI
# (gh auth login) or a token in KYRO_GITHUB_TOKEN.
$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
$ProgressPreference = "SilentlyContinue"   # the progress bar makes downloads very slow in Windows PowerShell
$Repo = "sirxsniper/kyro-harness"
$KyroDir = if ($env:KYRO_HOME) { $env:KYRO_HOME } else { Join-Path $HOME ".kyro" }
$BinDir = Join-Path $KyroDir "bin"

Write-Host ""
Write-Host "  Kyro Harness installer" -ForegroundColor Blue
Write-Host ""

if (-not [Environment]::Is64BitOperatingSystem) { throw "Kyro needs 64-bit Windows." }
$arch = if ([System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture -eq "Arm64") { "arm64" } else { "amd64" }
$asset = "kyro-windows-$arch.exe"
Write-Host "  OK System      windows $arch"

$token = $env:KYRO_GITHUB_TOKEN
if (-not $token) { $token = $env:GITHUB_TOKEN }
if (-not $token) { $token = $env:GH_TOKEN }
if (-not $token -and (Get-Command gh -ErrorAction SilentlyContinue)) {
  try { $token = (& gh auth token 2>$null | Out-String).Trim() } catch { $token = $null }
}
$headers = @{ "X-GitHub-Api-Version" = "2022-11-28" }
if ($token) { $headers["Authorization"] = "Bearer $token" }

try {
  $rel = Invoke-RestMethod -UseBasicParsing -Headers $headers -Uri "https://api.github.com/repos/$Repo/releases/latest"
} catch {
  throw "Cannot read the latest release. The repository is private: run 'gh auth login' first, or set KYRO_GITHUB_TOKEN."
}
$bin = $rel.assets | Where-Object { $_.name -eq $asset }
if (-not $bin) { throw "release $($rel.tag_name) has no build for windows $arch" }
$sums = $rel.assets | Where-Object { $_.name -eq "checksums.txt" }

New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
$tmp = Join-Path $env:TEMP "kyro-download.exe"
$dl = $headers.Clone(); $dl["Accept"] = "application/octet-stream"
Invoke-WebRequest -UseBasicParsing -Headers $dl -Uri "https://api.github.com/repos/$Repo/releases/assets/$($bin.id)" -OutFile $tmp
Write-Host "  OK Download    kyro $($rel.tag_name)"

if ($sums) {
  $text = (Invoke-WebRequest -UseBasicParsing -Headers $dl -Uri "https://api.github.com/repos/$Repo/releases/assets/$($sums.id)").Content
  if ($text -is [byte[]]) { $text = [System.Text.Encoding]::UTF8.GetString($text) }
  $want = ($text -split "`n" | Where-Object { $_ -match " \*?$([regex]::Escape($asset))$" }) -replace "\s.*", ""
  $got = (Get-FileHash -Algorithm SHA256 $tmp).Hash.ToLower()
  if ($want -ne $got) { Remove-Item $tmp; throw "checksum does not match; nothing was installed" }
  Write-Host "  OK Verified    checksum"
}

try {
  Move-Item -Force $tmp (Join-Path $BinDir "kyro.exe")
} catch {
  Remove-Item $tmp -ErrorAction SilentlyContinue
  throw "Cannot replace kyro.exe: close every running Kyro and try again (or use kyro update)."
}
Write-Host "  OK Installed   $BinDir\kyro.exe"

$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($userPath -notlike "*$BinDir*") {
  $newPath = if ($userPath) { "$BinDir;$userPath" } else { $BinDir }
  [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
  Write-Host "  OK PATH        added for your user"
}
Write-Host ""
Write-Host "  Done. Open a new terminal and type kyro."
Write-Host ""
