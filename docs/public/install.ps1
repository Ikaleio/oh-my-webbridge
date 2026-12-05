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

    $claudeDir = if ($env:CLAUDE_CONFIG_DIR) { $env:CLAUDE_CONFIG_DIR } else { Join-Path $HOME ".claude" }

    function Test-ClaudeCode {
      if (Get-Command claude -ErrorAction SilentlyContinue) { return $true }
      $candidates = @(
        (Join-Path $HOME ".local\bin\claude.exe"),
        (Join-Path $claudeDir "local\claude.exe"),
        (Join-Path $HOME ".claude\local\claude.exe"),
        (Join-Path $HOME ".bun\bin\claude.exe")
      )
      if ($env:LOCALAPPDATA) { $candidates += (Join-Path $env:LOCALAPPDATA "Programs\claude\claude.exe") }
      if ($env:APPDATA) { $candidates += (Join-Path $env:APPDATA "npm\claude.cmd") }
      foreach ($candidate in $candidates) {
        if (Test-Path -LiteralPath $candidate -PathType Leaf) { return $true }
      }
      if ((Test-Path -LiteralPath $claudeDir -PathType Container) -and
        ((Test-Path -LiteralPath (Join-Path $HOME ".claude.json") -PathType Leaf) -or
         (Test-Path -LiteralPath (Join-Path $claudeDir ".claude.json") -PathType Leaf))) {
        return $true
      }
      foreach ($extRoot in @(".vscode\extensions", ".vscode-insiders\extensions", ".cursor\extensions", ".windsurf\extensions")) {
        $extDir = Join-Path $HOME $extRoot
        if ((Test-Path -LiteralPath $extDir -PathType Container) -and
          (@(Get-ChildItem -LiteralPath $extDir -Filter "anthropic.claude-code-*" -ErrorAction SilentlyContinue).Count -gt 0)) {
          return $true
        }
      }
      return $false
    }

    function Resolve-SkillTarget([string]$Path) {
      $item = Get-Item -LiteralPath $Path -Force -ErrorAction SilentlyContinue
      if ($null -eq $item) { return $null }
      if (($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -and $item.PSObject.Properties["Target"] -and $item.Target) {
        $linkTarget = @($item.Target)[0]
        if (-not [IO.Path]::IsPathRooted($linkTarget)) {
          $linkTarget = Join-Path (Split-Path -Parent $Path) $linkTarget
        }
        return [IO.Path]::GetFullPath($linkTarget).TrimEnd('\', '/')
      }
      return [IO.Path]::GetFullPath($item.FullName).TrimEnd('\', '/')
    }

    function Remove-LegacyCodexSkill([string]$CodexSkills) {
      $codexSkill = Join-Path $CodexSkills "oh-my-webbridge"
      $item = Get-Item -LiteralPath $codexSkill -Force -ErrorAction SilentlyContinue
      if ($null -eq $item) { return $false }
      $lockFile = Join-Path $CodexSkills ".oh-my-webbridge.lock"
      if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) {
        if ($item.PSIsContainer) { [IO.Directory]::Delete($codexSkill) } else { [IO.File]::Delete($codexSkill) }
        Remove-Item -LiteralPath $lockFile -Force -ErrorAction SilentlyContinue
        Ok "removed duplicate agent skill link in $codexSkill (Codex reads $HOME\.agents\skills)"
        return $true
      }
      if (-not $item.PSIsContainer) { return $false }
      $guidePath = Join-Path $codexSkill "SKILL.md"
      $hasGuide = (Test-Path -LiteralPath $guidePath -PathType Leaf) -and (Select-String -LiteralPath $guidePath -SimpleMatch -Pattern "oh-my-webbridge" -Quiet)
      $prefixLen = $codexSkill.TrimEnd('\', '/').Length + 1
      $extra = @(Get-ChildItem -LiteralPath $codexSkill -Recurse -Force -ErrorAction SilentlyContinue | Where-Object {
          $rel = $_.FullName.Substring($prefixLen) -replace '\\', '/'
          if ($_.Attributes -band [IO.FileAttributes]::ReparsePoint) { return $true }
          if ($_.PSIsContainer) { return ($rel -ne "references" -and $rel -notmatch '^references/') }
          $rel -ne "SKILL.md" -and $rel -notmatch '^references/.*\.mdx$' -and $_.Name -notin @(".DS_Store", "Thumbs.db")
        })
      if ($hasGuide -and $extra.Count -eq 0) {
        Remove-Item -LiteralPath $codexSkill -Recurse -Force
        Remove-Item -LiteralPath $lockFile -Force -ErrorAction SilentlyContinue
        Ok "removed duplicate agent skill in $codexSkill (Codex reads $HOME\.agents\skills)"
        return $true
      }
      Warn "kept $codexSkill because it has custom files; remove it so Codex does not list oh-my-webbridge twice"
      return $false
    }

    if (-not $NoSkill) {
      $canonicalDir = Join-Path $HOME ".agents\skills"
      $skillDirs = @($canonicalDir)
      if (Test-ClaudeCode) {
        $skillDirs += (Join-Path $claudeDir "skills")
      }
      $canonicalOk = $false
      $canonicalResolved = $null
      foreach ($skills in $skillDirs) {
        $skillTarget = Join-Path $skills "oh-my-webbridge"
        if ($skills -ne $canonicalDir -and $canonicalResolved) {
          $resolved = Resolve-SkillTarget $skillTarget
          if ($resolved -and $resolved.Equals($canonicalResolved, [StringComparison]::OrdinalIgnoreCase)) { continue }
        }
        $existingItem = Get-Item -LiteralPath $skillTarget -Force -ErrorAction SilentlyContinue
        if ($existingItem -and ($existingItem.Attributes -band [IO.FileAttributes]::ReparsePoint) -and -not (Test-Path -LiteralPath $skillTarget)) {
          if ($existingItem.PSIsContainer) { [IO.Directory]::Delete($skillTarget) } else { [IO.File]::Delete($skillTarget) }
        }
        $arguments = @("install-skill")
        if (Test-Path -LiteralPath $skillTarget) { $arguments += "--refresh" }
        if ((Invoke-Quiet $exe ($arguments + $skills)) -eq 0) {
          Ok "agent skill in $skillTarget"
          if ($skills -eq $canonicalDir) {
            $canonicalOk = $true
            $canonicalResolved = Resolve-SkillTarget $skillTarget
          }
        } else {
          Warn "could not install the agent skill into $skills"
        }
      }
      if ($canonicalOk) {
        $pruned = $false
        $codexHomes = @((Join-Path $HOME ".codex"))
        if ($env:CODEX_HOME) { $codexHomes += $env:CODEX_HOME }
        foreach ($codexHome in $codexHomes) {
          $codexSkills = Join-Path $codexHome "skills"
          $codexSkill = Join-Path $codexSkills "oh-my-webbridge"
          if (Get-Item -LiteralPath $codexSkill -Force -ErrorAction SilentlyContinue) {
            $resolvedSkills = Resolve-SkillTarget $codexSkills
            $resolvedCanonical = Resolve-SkillTarget $canonicalDir
            if (-not ($resolvedSkills -and $resolvedCanonical -and $resolvedSkills.Equals($resolvedCanonical, [StringComparison]::OrdinalIgnoreCase))) {
              if (Remove-LegacyCodexSkill $codexSkills) { $pruned = $true }
            }
          }
        }
        if ($pruned) { Invoke-Quiet $exe @("install-skill", "--refresh") | Out-Null }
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
