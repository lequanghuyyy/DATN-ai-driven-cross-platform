[CmdletBinding()]
param(
    [string]$Run1 = '',
    [string]$Run2 = '',
    [string]$FailureRun = '',
    [string]$StaleRun = '',
    [string]$OutputDirectory = 'evidence/experiments/task2-reports',
    [switch]$ExportFixtures
)

$ErrorActionPreference = 'Stop'
$Root = Split-Path $PSScriptRoot -Parent
Push-Location $Root
try {
    function Test-CompleteRun([string]$Path) {
        if (-not $Path) { return $false }
        foreach ($Name in @('manifest.json', 'config.json', 'input.jsonl', 'orders.jsonl', 'summary.json')) {
            if (-not (Test-Path -LiteralPath (Join-Path $Path $Name))) { return $false }
        }
        return $true
    }
    if (-not $Run1 -and -not $Run2) {
        if ((Test-CompleteRun 'evidence/experiments/task2-seed42-run1') -and (Test-CompleteRun 'evidence/experiments/task2-seed42-run2')) {
            $Run1 = 'evidence/experiments/task2-seed42-run1'
            $Run2 = 'evidence/experiments/task2-seed42-run2'
        } else {
            $Run1 = 'evidence/experiments/traffic-seed42-run1'
            $Run2 = 'evidence/experiments/traffic-seed42-run2'
            Write-Host 'Task 2 run folders are incomplete; using the preserved committed traffic-seed42 pair.'
        }
    }
    if (-not $FailureRun) {
        $FailureRun = if (Test-CompleteRun 'evidence/experiments/task2-failure') { 'evidence/experiments/task2-failure' } else { 'evidence/experiments/failure-recovery' }
    }
    if (-not $StaleRun) {
        $StaleRun = if (Test-CompleteRun 'evidence/experiments/task2-stale') { 'evidence/experiments/task2-stale' } else { 'evidence/experiments/stale-channel' }
    }
    Write-Host "Comparing: $Run1 <> $Run2"
    node scripts/verify-experiment-runs.mjs $Run1 $Run2 --out $OutputDirectory
    if ($LASTEXITCODE -ne 0) { throw "Evidence verification failed with exit code $LASTEXITCODE" }
    if ($ExportFixtures) {
        node scripts/export-sync-health-fixtures.mjs --out evidence/experiments/task2-fixtures `
            $Run1 $Run2 $FailureRun $StaleRun
        if ($LASTEXITCODE -ne 0) { throw "Fixture export failed with exit code $LASTEXITCODE" }
    }
} finally {
    Pop-Location
}
