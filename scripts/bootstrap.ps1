$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $PSScriptRoot
Set-Location $Root

function New-Hex([int]$Bytes) {
  $buf = New-Object byte[] $Bytes
  [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($buf)
  -join ($buf | ForEach-Object { $_.ToString("x2") })
}

if (-not (Test-Path .env)) {
  Copy-Item .env.example .env
  # Distinct secret per purpose: reusing one value meant the admin UI login
  # and the database shared a password.
  $key = New-Hex 32
  $secret = New-Hex 32
  $adminPass = New-Hex 16
  $dbPass = New-Hex 16
  (Get-Content .env) `
    -replace "GATE_ADMIN_PASSWORD=.*", "GATE_ADMIN_PASSWORD=$adminPass" `
    -replace "GATE_SESSION_SECRET=.*", "GATE_SESSION_SECRET=$secret" `
    -replace "BOUNCER_KEY_TRAEFIK=.*", "BOUNCER_KEY_TRAEFIK=$key" `
    -replace "POSTGRES_PASSWORD=.*", "POSTGRES_PASSWORD=$dbPass" |
    Set-Content .env -Encoding UTF8
  Write-Host "Created .env with generated secrets. Edit ACME_EMAIL / DOMAIN before going live."
}

New-Item -ItemType Directory -Force -Path logs\traefik | Out-Null

if (-not (Test-Path "coraza\rules\REQUEST-920-PROTOCOL-ENFORCEMENT.conf")) {
  Write-Host "Fetching OWASP CRS (recommended)..."
  try { & "$PSScriptRoot\fetch-crs.ps1" } catch { Write-Warning "CRS fetch skipped - starter rules only." }
}

docker compose pull
docker compose build
docker compose up -d

# --- CrowdSec Hub: first refresh and daily schedule --------------------------
#
# The Hub carries the AppSec virtual-patching rules, so it has to keep moving
# after install. gate-api cannot do it without the Docker socket (host root),
# so the job lives here instead. Set GATE_SKIP_HUB_SCHEDULE=1 to opt out.

function Wait-CrowdSec {
  Write-Host "Waiting for CrowdSec to become healthy..."
  for ($i = 0; $i -lt 60; $i++) {
    & docker compose exec -T crowdsec cscli version *>$null
    if ($LASTEXITCODE -eq 0) { return $true }
    Start-Sleep -Seconds 5
  }
  return $false
}

function Test-Administrator {
  $id = [Security.Principal.WindowsIdentity]::GetCurrent()
  (New-Object Security.Principal.WindowsPrincipal($id)).IsInRole(
    [Security.Principal.WindowsBuiltInRole]::Administrator)
}

if ($env:GATE_SKIP_HUB_SCHEDULE -ne "1") {
  if (Wait-CrowdSec) {
    Write-Host "Running the first CrowdSec Hub update..."
    try {
      # Already freshly started by `up -d`, so skip the extra restart here.
      & "$PSScriptRoot\update-hub.ps1" -NoReload
    } catch {
      Write-Warning "Hub update skipped - run .\scripts\update-hub.ps1 later."
    }

    if (Test-Administrator) {
      try { & "$PSScriptRoot\update-hub.ps1" -InstallSchedule }
      catch { Write-Warning "Could not register the scheduled task: $_" }
    } else {
      Write-Host ""
      Write-Host "To keep the CrowdSec Hub updated daily, run once as Administrator:"
      Write-Host "  .\scripts\update-hub.ps1 -InstallSchedule"
    }
  } else {
    Write-Warning "CrowdSec did not become ready in time - run .\scripts\update-hub.ps1 once it is up."
  }
}

Write-Host ""
Write-Host "The Gate UI: https://localhost:9444"
Write-Host "Login: see GATE_ADMIN_USER / GATE_ADMIN_PASSWORD in .env"
Write-Host "Add an Application pointing at http://whoami:80 for a smoke test."