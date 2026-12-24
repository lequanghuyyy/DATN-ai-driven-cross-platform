# Start the full local stack. The shared launcher also supports a tunnel-only refresh.
[CmdletBinding()]
param([switch]$Build)
$ErrorActionPreference = 'Stop'
& (Join-Path $PSScriptRoot 'start-cloudflare.ps1') -StartStack -Build:$Build
