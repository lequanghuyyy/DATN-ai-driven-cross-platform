# Runs the polling/allocation experiment runner against the local test database.
#
# It loads the same .env the integration suite uses, forces APP_ENV=test, and forwards every
# remaining argument to the Go command. It restores the environment on the way out, so a shell
# that ran this script does not keep APP_ENV=test afterwards.
#
#   scripts/run-polling-experiment.ps1 -Scenario traffic -seed 42
#   scripts/run-polling-experiment.ps1 -Scenario stale-channel
#   scripts/run-polling-experiment.ps1 -Scenario traffic -mode burst -duration 6s -burst-after 4s
#
# Any flag the Go command understands can be passed through: -seed, -mode, -rate, -burst-rate,
# -burst-after, -burst-duration, -duration, -max-events, -poll-interval, -allocation-weights,
# -output, -on-hand, -safety-buffer, -keep-schema. Go flags are lower case.
#
# The command refuses to run unless APP_ENV=test, so a mis-set environment fails loudly rather
# than migrating and seeding something that is not disposable.
[CmdletBinding()]
param(
    [string]$Scenario = 'traffic',
    [Parameter(ValueFromRemainingArguments = $true)]
    [string[]]$Rest
)
$ErrorActionPreference = 'Stop'
$Root = Split-Path $PSScriptRoot -Parent
function Check-Exit { if ($LASTEXITCODE -ne 0) { throw "Command failed: $LASTEXITCODE" } }
$Keys = @('APP_ENV','DB_HOST','DB_PORT','DB_NAME','DB_USER','DB_PASSWORD','DB_SSLMODE')
$Previous = @{}
foreach ($Key in $Keys) { $Previous[$Key] = [Environment]::GetEnvironmentVariable($Key, 'Process') }
try {
    if (-not $env:GOOSE_BIN -and -not (Get-Command goose -ErrorAction SilentlyContinue)) {
        throw 'Install goose v3.27.3 or set GOOSE_BIN before running experiments (the runner migrates an isolated schema).'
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

    Push-Location "$Root/apps/api"
    try {
        $Arguments = @('run', './cmd/experiment', '-scenario', $Scenario) + $Rest
        go @Arguments
        Check-Exit
    } finally { Pop-Location }
} finally {
    foreach ($Key in $Keys) { [Environment]::SetEnvironmentVariable($Key, $Previous[$Key], 'Process') }
}
