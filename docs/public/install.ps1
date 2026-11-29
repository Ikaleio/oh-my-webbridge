# Installs the oh-my-webbridge daemon (omw.exe) on Windows from a GitHub release.
#
#   irm https://oh-my-webbridge.github.io/install.ps1 | iex
#   & ([scriptblock]::Create((irm https://oh-my-webbridge.github.io/install.ps1))) -Service
#
# The archive is checked against the release's SHA256SUMS. omw.exe goes to
# %LOCALAPPDATA%\Programs\oh-my-webbridge, which is added to the user Path.
# Errors are thrown rather than ending the session, because "irm | iex" runs
# the script inside the caller's PowerShell window.
[CmdletBinding()]
param(
  [string]$Version = $env:OMW_VERSION,
  [string]$InstallDir = $env:OMW_INSTALL_DIR,
  [string]$From = $env:OMW_INSTALL_FROM,
  [switch]$Service,
  [switch]$NoStart,
  [switch]$NoSkill,
  [switch]$Help
)

function Install-OhMyWebbridge {
  Set-StrictMode -Version 3.0
  $ErrorActionPreference = "Stop"
  $ProgressPreference = "SilentlyContinue"
  $repo = "oh-my-webbridge/oh-my-webbridge"

  function Step([string]$Message) { Write-Host "==> $Message" }
  function Ok([string]$Message) { Write-Host "ok  $Message" -ForegroundColor Green }
  function Warn([string]$Message) { Write-Host "warning: $Message" -ForegroundColor Yellow }
  # Runs omw.exe without output and returns its exit code. Windows PowerShell
  # 5.1 turns redirected stderr lines into errors, which "Stop" would throw.
  function Invoke-Quiet([string]$Exe, [string[]]$Arguments) {
    $ErrorActionPreference = "Continue"
    & $Exe @Arguments *> $null
    return $LASTEXITCODE
  }

  if ($Help) {
    @"
Install the oh-my-webbridge daemon (omw.exe).

  irm https://oh-my-webbridge.github.io/install.ps1 | iex
  & ([scriptblock]::Create((irm https://oh-my-webbridge.github.io/install.ps1))) [options]

Options:
  -Version X.Y.Z   Install this release instead of the latest one (OMW_VERSION).
  -InstallDir DIR  Install omw.exe into DIR (OMW_INSTALL_DIR). Default:
                   %LOCALAPPDATA%\Programs\oh-my-webbridge
  -Service         Start the daemon at login with "omw service install".
  -NoStart         Do not start the daemon.
  -NoSkill         Do not install the agent skill.
  -From DIR|URL    Read release files from a directory or base URL (OMW_INSTALL_FROM).
  -Help            Show this help.
"@ | Write-Host
    return
  }

  # Windows PowerShell 5.1 can default to TLS 1.0, which GitHub refuses.
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

  # An x64 PowerShell on Windows on Arm reports AMD64 in PROCESSOR_ARCHITECTURE
  # and ARM64 in PROCESSOR_ARCHITEW6432.
  $machine = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
  $arch = switch ($machine) {
    "ARM64" { "arm64" }
    "AMD64" { "amd64" }
    default { throw "unsupported CPU architecture: $machine" }
  }
  Ok "platform: windows/$arch"

  $work = Join-Path ([IO.Path]::GetTempPath()) ("omw-install-" + [Guid]::NewGuid().ToString("N"))
  New-Item -ItemType Directory -Path $work | Out-Null
  try {
    function Get-ReleaseFile([string]$Name) {
      $target = Join-Path $work $Name
      if ($From -and (Test-Path -LiteralPath $From -PathType Container)) {
        Copy-Item -LiteralPath (Join-Path $From $Name) -Destination $target
        return $target
      }
      $base = if ($From) { $From.TrimEnd("/") } else { "https://github.com/$repo/releases/download/v$resolved" }
      for ($attempt = 1; ; $attempt++) {
        try {
          Invoke-WebRequest -Uri "$base/$Name" -OutFile $target -UseBasicParsing -TimeoutSec 120
          return $target
        } catch {
          if ($attempt -ge 3) { throw "download failed: $base/$Name ($($_.Exception.Message))" }
          Start-Sleep -Seconds (2 * $attempt)
        }
      }
    }

    # Get-ReleaseFile reads $resolved from this scope.
    $resolved = if ($Version) { $Version.TrimStart("v") } else { "" }
    if (-not $resolved -and -not $From) {
      Step "finding the latest release"
      $latest = Invoke-RestMethod -Uri "https://api.github.com/repos/$repo/releases/latest" -UseBasicParsing -Headers @{ "User-Agent" = "oh-my-webbridge-installer" }
      $resolved = $latest.tag_name.TrimStart("v")
    }
    $sums = $null
    if (-not $resolved) {
      $sums = Get-Content -LiteralPath (Get-ReleaseFile "SHA256SUMS")
      $pattern = "^[0-9a-f]{64}  omw-(\d+\.\d+\.\d+)-windows-$arch\.zip$"
      $line = $sums | Where-Object { $_ -match $pattern } | Select-Object -First 1
      if (-not $line -or $line -notmatch $pattern) { throw "no windows/$arch archive is listed in SHA256SUMS" }
      $resolved = $Matches[1]
    }
    if ($resolved -notmatch '^\d+\.\d+\.\d+$') { throw "unexpected release version: $resolved" }
    $asset = "omw-$resolved-windows-$arch.zip"
    Step "downloading oh-my-webbridge $resolved ($asset)"
    if (-not $sums) { $sums = Get-Content -LiteralPath (Get-ReleaseFile "SHA256SUMS") }
    $archive = Get-ReleaseFile $asset
    $pattern = "^([0-9a-f]{64})  $([regex]::Escape($asset))$"
    $entry = $sums | Where-Object { $_ -match $pattern } | Select-Object -First 1
    if (-not $entry -or $entry -notmatch $pattern) { throw "$asset is not listed in SHA256SUMS" }
    $expected = $Matches[1]
    $actual = (Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -ne $expected) { throw "checksum mismatch for $asset" }
    Ok "checksum verified"

    $unpacked = Join-Path $work "unpacked"
    Expand-Archive -LiteralPath $archive -DestinationPath $unpacked
    $binary = Join-Path $unpacked "bin\omw.exe"
    if (-not (Test-Path -LiteralPath $binary)) { throw "$asset has no bin\omw.exe" }

    $dir = if ($InstallDir) { $InstallDir } else { Join-Path $env:LOCALAPPDATA "Programs\oh-my-webbridge" }
    New-Item -ItemType Directory -Path $dir -Force | Out-Null
    $exe = Join-Path $dir "omw.exe"
    # Windows cannot replace a running executable, so a running daemon stops
    # first; it starts again from the new release below.
    if ((Test-Path -LiteralPath $exe) -and (Invoke-Quiet $exe @("status")) -eq 0) {
      Step "stopping the running daemon"
      Invoke-Quiet $exe @("stop") | Out-Null
    }
    for ($attempt = 1; ; $attempt++) {
      try {
        Copy-Item -LiteralPath $binary -Destination $exe -Force
        break
      } catch {
        if ($attempt -ge 20) { throw "cannot replace $exe; stop the program that uses it and run the installer again" }
        Start-Sleep -Milliseconds 500
      }
    }
    $installed = (& $exe version | Out-String).Trim()
    if ($LASTEXITCODE -ne 0) { throw "$exe does not run on this system" }
    Ok "installed $exe ($installed)"

    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $parts = @(if ($userPath) { $userPath -split ";" | Where-Object { $_ } })
    if ($parts -notcontains $dir) {
      [Environment]::SetEnvironmentVariable("Path", (($parts + $dir) -join ";"), "User")
      Ok "added $dir to the user Path"
    }
    if (($env:Path -split ";") -notcontains $dir) { $env:Path = "$env:Path;$dir" }

    $runKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run"
    $hasEntry = $null -ne (Get-ItemProperty -LiteralPath $runKey -Name "oh-my-webbridge" -ErrorAction SilentlyContinue)
    if ($Service -or (-not $NoStart -and $hasEntry)) {
      Step "registering the login entry"
      & $exe service install
      if ($LASTEXITCODE -ne 0) { throw "omw service install failed" }
    } elseif (-not $NoStart) {
      Step "starting the daemon"
      & $exe start
      if ($LASTEXITCODE -ne 0) { throw "omw start failed" }
    }

    if (-not $NoSkill) {
      $skillDirs = @(foreach ($agent in ".agents", ".claude", ".codex") {
          if (Test-Path -LiteralPath (Join-Path $HOME $agent) -PathType Container) { Join-Path $HOME "$agent\skills" }
        })
      if (-not $skillDirs) { $skillDirs = @(Join-Path $HOME ".agents\skills") }
      foreach ($skills in $skillDirs) {
        $arguments = @("install-skill")
        if (Test-Path -LiteralPath (Join-Path $skills "oh-my-webbridge")) { $arguments += "--refresh" }
        if ((Invoke-Quiet $exe ($arguments + $skills)) -eq 0) { Ok "agent skill in $skills\oh-my-webbridge" } else { Warn "could not install the agent skill into $skills" }
      }
    }
  } finally {
    Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
  }

  @"

oh-my-webbridge $resolved is installed.

Next:
  1. Add the extension: https://chromewebstore.google.com/detail/gfhmonnkmdapbocacedanaplhgkofebi
     or https://addons.mozilla.org/firefox/addon/oh-my-webbridge/
  2. Run "omw pair" and type the code into the extension's setup page.
  3. Check with "omw doctor".

Agents on Windows: run omw from WSL2 or Git Bash, or call it from a Python
script with the JSON arguments on stdin ("omw call SESSION ACTION -").
Do not pass JSON through PowerShell arguments. Guide:
https://oh-my-webbridge.github.io/en/windows/
"@ | Write-Host
}

Install-OhMyWebbridge
