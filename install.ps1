# Kyro Harness installer for Windows.
#   irm <install.ps1 address> | iex
# While the repository is private this needs a GitHub sign-in: the GitHub CLI
# (gh auth login) or a token in KYRO_GITHUB_TOKEN.
$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
$ProgressPreference = "SilentlyContinue"   # the progress bar makes downloads very slow in Windows PowerShell
$Repo = "sirxsniper/kyro-harness"
# The same folder Kyro uses: USERPROFILE, which $HOME can differ from in Windows PowerShell.
$KyroDir = if ($env:KYRO_HOME) { $env:KYRO_HOME } else { Join-Path $env:USERPROFILE ".kyro" }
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
if (-not $token) {
  # While the repository is private GitHub answers "not found" without one.
  if (Get-Command gh -ErrorAction SilentlyContinue) {
    Write-Host "  ! No GitHub sign-in: the GitHub CLI is not signed in. Run gh auth login, or set KYRO_GITHUB_TOKEN." -ForegroundColor Yellow
  } else {
    Write-Host "  ! No GitHub sign-in: install the GitHub CLI (winget install GitHub.cli) and run gh auth login, or set KYRO_GITHUB_TOKEN." -ForegroundColor Yellow
  }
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
if (-not $sums) { throw "release $($rel.tag_name) has no checksums.txt, so the download cannot be checked; nothing was installed" }

New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
$tmp = Join-Path $env:TEMP "kyro-download.exe"
$dl = $headers.Clone(); $dl["Accept"] = "application/octet-stream"
Invoke-WebRequest -UseBasicParsing -Headers $dl -Uri "https://api.github.com/repos/$Repo/releases/assets/$($bin.id)" -OutFile $tmp
$size = (Get-Item $tmp).Length
if ($bin.size -and $size -ne $bin.size) {
  Remove-Item $tmp
  throw "the download is incomplete ($size of $($bin.size) bytes); nothing was installed"
}
Write-Host "  OK Download    kyro $($rel.tag_name)"

$text = (Invoke-WebRequest -UseBasicParsing -Headers $dl -Uri "https://api.github.com/repos/$Repo/releases/assets/$($sums.id)").Content
if ($text -is [byte[]]) { $text = [System.Text.Encoding]::UTF8.GetString($text) }
$want = $null
foreach ($line in ($text -split "`n")) {
  $f = @($line.Trim() -split "\s+")
  if ($f.Count -eq 2 -and $f[1].TrimStart("*") -eq $asset) { $want = $f[0].ToLower() }
}
if (-not $want) { Remove-Item $tmp; throw "checksums.txt has no checksum for $asset; nothing was installed" }
$got = (Get-FileHash -Algorithm SHA256 $tmp).Hash.ToLower()
if ($want -ne $got) { Remove-Item $tmp; throw "checksum does not match; nothing was installed" }
Write-Host "  OK Verified    checksum"

try {
  Move-Item -Force $tmp (Join-Path $BinDir "kyro.exe")
} catch {
  Remove-Item $tmp -ErrorAction SilentlyContinue
  throw "Cannot replace kyro.exe: close every running Kyro and try again (or use kyro update)."
}
Write-Host "  OK Installed   $BinDir\kyro.exe"

$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if (-not (@($userPath -split ";") -contains $BinDir)) {
  $newPath = if ($userPath) { "$BinDir;$userPath" } else { $BinDir }
  [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
  Write-Host "  OK PATH        added for your user"
}
# This window too, so kyro works here at once.
if (-not (@($env:Path -split ";") -contains $BinDir)) { $env:Path = "$BinDir;$env:Path" }
if (-not (Get-Command git -ErrorAction SilentlyContinue)) {
  Write-Host "  ! Git for Windows is not installed: Kyro needs it to undo changes and to run bash commands." -ForegroundColor Yellow
  Write-Host "    Get it from https://git-scm.com/download/win (or winget install Git.Git)."
}
Write-Host ""
Write-Host "  Done. Type kyro to start (terminals that were already open need to be opened again)."
Write-Host ""
