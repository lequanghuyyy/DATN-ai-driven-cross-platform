param([switch]$SkipIntegration)
$ErrorActionPreference = 'Stop'
$Root = Split-Path $PSScriptRoot -Parent
function Check-Exit { if ($LASTEXITCODE -ne 0) { throw "Command failed: $LASTEXITCODE" } }
$Keys = @('APP_ENV','DB_HOST','DB_PORT','DB_NAME','DB_USER','DB_PASSWORD','DB_SSLMODE')
$Previous = @{}
foreach ($Key in $Keys) { $Previous[$Key] = [Environment]::GetEnvironmentVariable($Key, 'Process') }
try {
  Push-Location $Root
  try { node scripts/verify-contracts.mjs; Check-Exit } finally { Pop-Location }
  if (-not $SkipIntegration) {
    if (-not $env:GOOSE_BIN -and -not (Get-Command goose -ErrorAction SilentlyContinue)) {
      throw 'Install goose v3.27.3 or set GOOSE_BIN before database integration tests.'
    }
    $EnvPath = Join-Path $Root '.env'
    if (-not (Test-Path $EnvPath)) { throw 'Run node scripts/setup.mjs and start the Compose database first.' }
    $Local = @{}
    foreach ($Line in Get-Content $EnvPath) { if ($Line -match '^([A-Z_]+)=(.*)$') { $Local[$Matches[1]] = $Matches[2].Trim() } }
    $env:APP_ENV = 'test'
    $env:DB_HOST = '127.0.0.1'
    $env:DB_PORT = $Local['POSTGRES_PORT']
    $env:DB_NAME = $Local['POSTGRES_DB']
    $env:DB_USER = $Local['POSTGRES_USER']
    $env:DB_PASSWORD = $Local['POSTGRES_PASSWORD']
    $env:DB_SSLMODE = 'disable'
  }
  Push-Location "$Root/apps/api"
  try {
    go vet ./...; Check-Exit
    go test -count=1 ./...; Check-Exit
    if (-not $SkipIntegration) { go test -tags=integration -count=1 -timeout=5m ./...; Check-Exit }
  } finally { Pop-Location }
  Push-Location "$Root/apps/seller"
  try { npm ci; Check-Exit; npm test; Check-Exit; npm run build; Check-Exit } finally { Pop-Location }
  Push-Location $Root
  try { node scripts/verify-mobile.mjs; Check-Exit } finally { Pop-Location }
} finally {
  foreach ($Key in $Keys) { [Environment]::SetEnvironmentVariable($Key, $Previous[$Key], 'Process') }
}
Write-Host 'Requested checks passed. Reservation writes and native mobile tests are not part of this read-only milestone.'
