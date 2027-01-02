# Copyright (c) 2026-2027 Carlo Savino - info@savinocarlo.it - www.savinocarlo.it
# SPDX-License-Identifier: LicenseRef-TheGate-EULA
#
# Refresh the CrowdSec Hub (parsers, scenarios, AppSec virtual-patching rules).
#
# Windows counterpart of update-hub.sh. CrowdSec runs in Docker here, so only
# the compose and container modes apply - there is no host cscli to fall back
# on. Running this outside gate-api means the control plane never needs the
# Docker socket, which would be equivalent to host root.
#
#   .\scripts\update-hub.ps1                    # update + reload
#   .\scripts\update-hub.ps1 -DryRun            # show what would run
#   .\scripts\update-hub.ps1 -NoReload          # update without restarting
#   .\scripts\update-hub.ps1 -InstallSchedule   # daily Scheduled Task (admin)
#   .\scripts\update-hub.ps1 -UninstallSchedule

[CmdletBinding()]
param(
  [ValidateSet("auto", "compose", "container")]
  [string]$Mode = "auto",
  [switch]$NoReload,
  [switch]$DryRun,
  [switch]$Quiet,
  [switch]$InstallSchedule,
  [switch]$UninstallSchedule
)

$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

$Service   = "crowdsec"
$Container = if ($env:GATE_CROWDSEC_CONTAINER) { $env:GATE_CROWDSEC_CONTAINER } else { "gate-crowdsec" }
$TaskName  = "The Gate - CrowdSec Hub update"
$LogDir    = Join-Path $Root "logs"

$LogFile   = Join-Path $LogDir "update-hub.log"

# Everything also goes to logs\update-hub.log: a scheduled run uses -Quiet,
# and without the file it left no trace of whether it did anything.
function Write-File {
  param([string]$Line)
  if ($DryRun) { return }
  try {
    New-Item -ItemType Directory -Force -Path $LogDir | Out-Null
    Add-Content -Path $LogFile -Value $Line -Encoding UTF8
  } catch { }
}
function Write-Log {
  param([string]$Message)
  $line = "{0}  {1}" -f (Get-Date -Format "yyyy-MM-dd HH:mm:ss"), $Message
  Write-File $line
  if (-not $Quiet) { Write-Host $line }
}
function Write-Warn {
  param([string]$Message)
  Write-Warning $Message
}

# Invoke-Step runs a command, or prints it under -DryRun.
function Invoke-Step {
  param([string]$Exe, [string[]]$Arguments)
  if ($DryRun) {
    Write-Host ("  would run: {0} {1}" -f $Exe, ($Arguments -join " "))
    return
  }

  # docker and cscli write progress and harmless warnings to stderr (for
  # example "a new CrowdSec release is available"). With
  # $ErrorActionPreference = 'Stop', PowerShell 5.1 turns any stderr line from
  # a native command into a terminating NativeCommandError, which aborted the
  # run before the upgrade step. Judge the result by the exit code instead.
  $previous = $ErrorActionPreference
  $ErrorActionPreference = 'Continue'
  try {
    $output = & $Exe @Arguments 2>&1
  } finally {
    $ErrorActionPreference = $previous
  }

  $output | ForEach-Object { Write-File "    $_" }
  if ($LASTEXITCODE -ne 0) {
    # On failure always surface what the tool said, even with -Quiet.
    Write-File ("  FAILED ({0}): {1} {2}" -f $LASTEXITCODE, $Exe, ($Arguments -join " "))
    $output | ForEach-Object { Write-Host "  $_" }
    throw ("command failed ({0}): {1} {2}" -f $LASTEXITCODE, $Exe, ($Arguments -join " "))
  }
  if (-not $Quiet) {
    $output | ForEach-Object { Write-Host "  $_" }
  }
}

function Test-Command {
  param([string]$Name)
  $null -ne (Get-Command $Name -ErrorAction SilentlyContinue)
}

function Get-Mode {
  if (-not (Test-Command "docker")) { return "none" }

  if (Test-Path (Join-Path $Root "docker-compose.yml")) {
    $running = & docker compose ps --status running --services 2>$null
    if ($LASTEXITCODE -eq 0 -and $running -contains $Service) { return "compose" }
  }
  $names = & docker ps --format "{{.Names}}" 2>$null
  if ($LASTEXITCODE -eq 0 -and $names -contains $Container) { return "container" }
  return "none"
}

function Invoke-Cscli {
  param([string[]]$Arguments)
  switch ($script:Mode) {
    "compose"   { Invoke-Step "docker" (@("compose", "exec", "-T", $Service, "cscli") + $Arguments) }
    "container" { Invoke-Step "docker" (@("exec", $Container, "cscli") + $Arguments) }
    default     { throw "unsupported mode: $script:Mode" }
  }
}

function Restart-CrowdSec {
  # Restarting also re-runs the image entrypoint, which performs its own hub
  # update/upgrade when the hub index and data dir are volumes - as they are in
  # this stack. The explicit pass keeps the result visible and independent of
  # the entrypoint's 24h index heuristic.
  switch ($script:Mode) {
    "compose"   { Invoke-Step "docker" @("compose", "restart", $Service) }
    "container" { Invoke-Step "docker" @("restart", $Container) }
  }
}

function Install-GateSchedule {
  $pwsh = (Get-Process -Id $PID).Path
  if (-not $pwsh) { $pwsh = "powershell.exe" }

  $script = Join-Path $Root "scripts\update-hub.ps1"
  $action = New-ScheduledTaskAction -Execute $pwsh `
    -Argument ("-NoProfile -ExecutionPolicy Bypass -File `"{0}`" -Quiet" -f $script) `
    -WorkingDirectory $Root

  # Daily with a random delay, so installations do not all hit the Hub at once.
  # Pass the delay to the cmdlet: assigning a TimeSpan to .RandomDelay
  # serialises it as "02:00:00" instead of the ISO 8601 "PT2H" the Task
  # Scheduler requires, and registration fails with "(10,31):RandomDelay".
  $trigger = New-ScheduledTaskTrigger -Daily -At 4:17AM -RandomDelay (New-TimeSpan -Hours 2)

  # Battery: the default task settings refuse to start on battery, which on a
  # laptop host left the job "Queued" and silently skipped. It runs for
  # seconds, so allow it.
  $settings = New-ScheduledTaskSettingsSet `
    -StartWhenAvailable `
    -AllowStartIfOnBatteries `
    -DontStopIfGoingOnBatteries `
    -DontStopOnIdleEnd `
    -ExecutionTimeLimit (New-TimeSpan -Minutes 30)

  if ($DryRun) {
    Write-Host "  would register scheduled task: $TaskName (daily 04:17 +/- 2h)"
    return
  }

  Register-ScheduledTask -TaskName $TaskName -Action $action -Trigger $trigger `
    -Settings $settings -Description "Refresh the CrowdSec Hub for The Gate" -Force -ErrorAction Stop | Out-Null

  # Do not claim success on the strength of the cmdlet returning: check it.
  if (-not (Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue)) {
    throw "scheduled task '$TaskName' was not registered"
  }

  Write-Log "installed scheduled task: $TaskName (daily 04:17, random delay up to 2h)"
  Write-Log "check with: Get-ScheduledTask -TaskName '$TaskName'"
}

function Uninstall-GateSchedule {
  $existing = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
  if (-not $existing) { Write-Log "nothing scheduled to remove"; return }
  if ($DryRun) { Write-Host "  would unregister scheduled task: $TaskName"; return }
  Unregister-ScheduledTask -TaskName $TaskName -Confirm:$false
  Write-Log "removed scheduled task: $TaskName"
}

# ---------------------------------------------------------------------------

if ($InstallSchedule)   { Install-GateSchedule; exit 0 }
if ($UninstallSchedule) { Uninstall-GateSchedule; exit 0 }

if ($Mode -eq "auto") { $Mode = Get-Mode }
$script:Mode = $Mode

if ($Mode -eq "none") {
  Write-Log "ERROR: CrowdSec not found (no running compose service, no container '$Container')"
  Write-Error "CrowdSec not found (no running compose service, no container '$Container')"
  exit 2
}

New-Item -ItemType Directory -Force -Path $LogDir | Out-Null

Write-Log "mode: $Mode"

# cscli hub update refreshes the catalogue index, hub upgrade pulls new versions
# of the installed items. Neither loads them into the running engine.
Write-Log "refreshing hub index"
Invoke-Cscli @("hub", "update")

Write-Log "upgrading installed hub items"
Invoke-Cscli @("hub", "upgrade")

if ($NoReload) {
  Write-Warn "skipping reload (-NoReload): new items stay on disk until CrowdSec restarts"
} else {
  Write-Log "reloading CrowdSec to activate the new items"
  Restart-CrowdSec
}

Write-Log "done"
