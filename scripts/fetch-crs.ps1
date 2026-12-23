# Download OWASP CRS into coraza/rules for Coraza WASM
$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $PSScriptRoot
$PinFile = Join-Path $Root "crs-version.txt"
$CrsVer = $env:CRS_VER
if (-not $CrsVer -and (Test-Path $PinFile)) {
  $CrsVer = (Get-Content $PinFile -Raw).Trim()
}
if (-not $CrsVer) { $CrsVer = "v4.25.3" }
$Tmp = Join-Path $env:TEMP ("the-gate-crs-" + [guid]::NewGuid().ToString())
New-Item -ItemType Directory -Path $Tmp | Out-Null

try {
  $Url = "https://github.com/coreruleset/coreruleset/archive/refs/tags/$CrsVer.tar.gz"
  $Tar = Join-Path $Tmp "crs.tar.gz"
  Write-Host "Fetching OWASP CRS $CrsVer..."
  Invoke-WebRequest -Uri $Url -OutFile $Tar
  tar -xz -C $Tmp -f $Tar
  $Src = Get-ChildItem -Directory $Tmp | Where-Object { $_.Name -like "coreruleset-*" } | Select-Object -First 1
  if (-not $Src) { throw "CRS extract failed" }

  $Dest = Join-Path $Root "coraza"
  $SetupExample = Join-Path $Src.FullName "crs-setup.conf.example"
  if (Test-Path $SetupExample) {
    Copy-Item $SetupExample (Join-Path $Dest "crs-setup.conf") -Force
  }

  $RulesDest = Join-Path $Dest "rules"
  if (Test-Path $RulesDest) { Remove-Item $RulesDest -Recurse -Force }
  New-Item -ItemType Directory -Path $RulesDest | Out-Null
  $RulesSrc = Join-Path $Src.FullName "rules"
  # .conf rules + .data / .map / supporting lists referenced by SecRule
  Get-ChildItem -Path $RulesSrc -Recurse -File | Where-Object {
    $_.Extension -in ".conf", ".data", ".map"
  } | ForEach-Object {
    $rel = $_.FullName.Substring($RulesSrc.Length).TrimStart("\", "/")
    $target = Join-Path $RulesDest $rel
    $parent = Split-Path -Parent $target
    if (-not (Test-Path $parent)) { New-Item -ItemType Directory -Path $parent | Out-Null }
    Copy-Item $_.FullName $target -Force
  }

  $Count = (Get-ChildItem $RulesDest -Recurse -File).Count
  Write-Host "CRS installed under coraza/rules ($Count files)"
}
finally {
  Remove-Item $Tmp -Recurse -Force -ErrorAction SilentlyContinue
}
