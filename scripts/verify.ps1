$ErrorActionPreference = 'Stop'
$Root = Split-Path $PSScriptRoot -Parent
function Check-Exit { if ($LASTEXITCODE -ne 0) { throw "Command failed: $LASTEXITCODE" } }
Push-Location "$Root/apps/api"
try {
  go vet ./...; Check-Exit
  go test -count=1 ./...; Check-Exit
} finally { Pop-Location }
Push-Location "$Root/apps/seller"
try {
  npm ci; Check-Exit
  npm run typecheck; Check-Exit
  npm test; Check-Exit
  npm run build; Check-Exit
} finally { Pop-Location }
Write-Host 'Unit checks passed. Run PostgreSQL integration / Playwright separately; this does not prove inventory is implemented.'
