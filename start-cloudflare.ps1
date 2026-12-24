# Run .\start-cloudflare.ps1 to refresh tunnels and the API.
# Starts the existing local stack after reboot if it is not already running.
# Use -StartStack to ensure all services are up, or -Build to rebuild API/web too.
# Development stack only. Exposes the two restricted gateways, never port 8080.
[CmdletBinding()]
param([switch]$StartStack, [switch]$Build)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$composeArgs = @('compose','-p','datt','-f','compose.yaml','-f','compose.ai03.yaml')
$runtime = Join-Path $env:LOCALAPPDATA 'OctoFlow\quick-tunnels'
$envPath = Join-Path $PSScriptRoot '.env'

function Invoke-OctoCompose {
    & docker.exe @composeArgs @args
    if ($LASTEXITCODE -ne 0) { throw 'Docker Compose failed. Check Docker Desktop and the project .env.' }
}
function Test-OctoDocker {
    try {
        $os = & docker.exe info --format '{{.OSType}}' 2>$null
        return ($LASTEXITCODE -eq 0 -and $os -eq 'linux')
    } catch { return $false }
}
function Get-OctoStatus([string]$Url) {
    $status = & curl.exe --silent --max-time 5 --output NUL --write-out '%{http_code}' $Url
    if ($LASTEXITCODE -eq 0) { return $status }
    return '000'
}
function Start-OctoGateway([int]$Port, [string]$ScriptName) {
    $scriptPath = Join-Path $PSScriptRoot "scripts\$ScriptName"
    $listener = Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue
    if (@($listener).Count -gt 1) { throw "Multiple listeners on port $Port" }
    if ($listener) {
        $owner = Get-CimInstance Win32_Process -Filter "ProcessId=$($listener.OwningProcess)"
        if ($listener.LocalAddress -ne '127.0.0.1' -or $owner.Name -ne 'node.exe' -or
            !$owner.CommandLine.Replace('/','\').Contains($scriptPath)) {
            throw "Port $Port is busy. Check its owner before starting this gateway."
        }
    } else {
        $gateway = Start-Process -FilePath node.exe -ArgumentList ('"' + $scriptPath + '"') -WindowStyle Hidden -PassThru
    }
    for ($attempt = 0; $attempt -lt 15; $attempt++) {
        if (!$listener -and $gateway.HasExited) { throw "Could not start $ScriptName" }
        if ((Get-OctoStatus "http://127.0.0.1:$Port/health/ready") -eq '404') { return }
        Start-Sleep -Seconds 1
    }
    throw "Gateway $Port did not reject a private API path."
}
function Test-OctoLostTunnel([string]$Log) {
    # After standby cloudflared may keep retrying a deleted Quick Tunnel.
    # A transient timeout or an old error followed by a registration is not enough.
    if (!(Test-Path -LiteralPath $Log)) { return $false }
    $failures = 0
    foreach ($line in (Get-Content -LiteralPath $Log -Tail 60)) {
        if ($line -match ' INF Registered tunnel connection\b') { $failures = 0 }
        elseif ($line -match ' ERR Register tunnel error .*Unauthorized: Tunnel not found') { $failures++ }
    }
    return $failures -ge 2
}
function Get-OctoTunnel([int]$Port) {
    $origin = "http://127.0.0.1:$Port"
    $state = Join-Path $runtime "$Port.pid"
    $log = Join-Path $runtime "$Port.log"
    if (Test-Path -LiteralPath $state) {
        $saved = [int](Get-Content -LiteralPath $state -Raw)
        $proc = Get-CimInstance Win32_Process -Filter "ProcessId=$saved"
        if ($proc -and $proc.Name -eq 'cloudflared.exe' -and $proc.CommandLine.TrimEnd().EndsWith("tunnel --url $origin")) {
            if (!(Test-OctoLostTunnel $log)) { return $log }
            $entry = Get-Content -LiteralPath $log -TotalCount 80 | Select-String 'https://[a-z0-9-]+\.trycloudflare\.com\b' | Select-Object -First 1
            if ($entry -and (Get-OctoStatus "$($entry.Matches[0].Value)/health/ready") -eq '404') { return $log }
            $owned = Get-Process -Id $saved -ErrorAction SilentlyContinue
            if ($owned) {
                if ($owned.ProcessName -ne 'cloudflared' -or [Math]::Abs(($owned.StartTime - $proc.CreationDate).TotalSeconds) -gt 1) {
                    throw "Process identity changed on $Port. Run again."
                }
                Write-Host "Cloudflare lost Quick Tunnel $Port. Replacing the expired URL..."
                Stop-Process -InputObject $owned -ErrorAction Stop
                if (!$owned.WaitForExit(10000)) { throw "Tunnel on $Port did not stop." }
            }
            Move-Item -LiteralPath $log -Destination "$log.$saved.expired" -Force
        }
    }
    $proc = Start-Process -FilePath cloudflared.exe -ArgumentList "tunnel --url $origin" -WindowStyle Hidden -RedirectStandardError $log -PassThru
    Set-Content -LiteralPath $state -Value $proc.Id -Encoding ascii
    return $log
}
function Wait-OctoTunnels($Logs) {
    $urls = @{}
    $deadline = (Get-Date).AddMinutes(6)
    do {
        foreach ($port in $Logs.Keys) {
            if ($urls.ContainsKey($port)) { continue }
            $log = $Logs[$port]
            $processId = [int](Get-Content -LiteralPath (Join-Path $runtime "$port.pid") -Raw)
            if (!(Get-Process -Id $processId -ErrorAction SilentlyContinue)) {
                throw "cloudflared on port $port exited. Check $log before retrying."
            }
            if (!(Test-Path -LiteralPath $log)) { continue }
            $entry = Get-Content -LiteralPath $log -TotalCount 80 | Select-String 'https://[a-z0-9-]+\.trycloudflare\.com\b' | Select-Object -First 1
            if (!$entry) { continue }
            $url = $entry.Matches[0].Value
            if ((Get-OctoStatus "$url/health/ready") -eq '404') {
                $urls[$port] = $url
                Write-Host "Gateway $port ready: $url"
            }
        }
        if ($urls.Count -eq $Logs.Count) { return $urls }
        Start-Sleep -Seconds 5
    } while ((Get-Date) -lt $deadline)
    throw "Tunnel DNS/HTTPS timeout. Check the logs in $runtime. The .env file has not been changed."
}
function Get-OctoEnvPlan($Urls, [string]$old) {
    $values = @{
        TIKI_MEDIA_PUBLIC_URL = $Urls[5187]
        SHOPIFY_WEBHOOK_PUBLIC_URL = "$($Urls[5188])/api/v1/webhooks/shopify"
        WOOCOMMERCE_CALLBACK_URL = "$($Urls[5188])/api/v1/webhooks/woocommerce"
        LAZADA_CALLBACK_URL = "$($Urls[5188])/api/v1/integrations/lazada/oauth/callback"
    }
    $new = $old
    foreach ($key in $values.Keys) {
        $pattern = "(?m)^$key=([^\r\n]*)"
        $found = [regex]::Matches($old,$pattern)
        if ($found.Count -ne 1) { throw "Expected one $key in .env" }
        $previous = $found[0].Groups[1].Value
        if ($previous -and $previous -notmatch '^https://[a-z0-9-]+\.trycloudflare\.com(/.*)?$' -and
            !($key -eq 'WOOCOMMERCE_CALLBACK_URL' -and $previous -eq 'http://api:8080/api/v1/webhooks/woocommerce')) {
            throw "Preserving custom $key. This script is for Quick Tunnels only."
        }
        if (Test-Path "Env:$key") { throw "Remove the shell override for $key first." }
        $new = [regex]::Replace($new,$pattern,"$key=$($values[$key])")
    }
    # An expired Quick Tunnel must not stay on the browser CORS allowlist.
    # Neither gateway serves the web app. Compose keeps localhost origins.
    $oldMedia = [regex]::Match($old,'(?m)^TIKI_MEDIA_PUBLIC_URL=(https://[a-z0-9-]+\.trycloudflare\.com)/?(?=\r?$)').Groups[1].Value
    if ($oldMedia) {
        $new = [regex]::Replace($new,'(?m)^PUBLIC_WEB_ORIGIN=' + [regex]::Escape($oldMedia) + '/?(?=\r?$)','PUBLIC_WEB_ORIGIN=')
    }
    return @{ Values = $values; Content = $new }
}
function Write-OctoEnv([string]$Expected, [string]$Content) {
    if ($Content -ceq $Expected) { return }
    $tmp = "$envPath.$([guid]::NewGuid()).tmp"
    try {
        [IO.File]::WriteAllText($tmp,$Content,[Text.UTF8Encoding]::new($false))
        if ([IO.File]::ReadAllText($envPath) -cne $Expected) { throw '.env changed during startup. No edits were overwritten.' }
        [IO.File]::Replace($tmp,$envPath,[System.Management.Automation.Language.NullString]::Value)
    } finally {
        if (Test-Path -LiteralPath $tmp) { Remove-Item -LiteralPath $tmp }
    }
}
function Set-OctoApiEnvironment($Urls, [bool]$FullStack) {
    $old = [IO.File]::ReadAllText($envPath)
    $plan = Get-OctoEnvPlan $Urls $old
    $services = @('api')
    if ($FullStack) { $services += 'web' }
    Write-OctoEnv $old $plan.Content
    try {
        Invoke-OctoCompose config --quiet
        Invoke-OctoCompose up -d --no-build --pull never --no-deps --wait --wait-timeout 120 @services
        $active = docker.exe inspect datt-api-1 --format '{{json .Config.Env}}' | ConvertFrom-Json
        foreach ($key in $plan.Values.Keys) {
            if ($active -cnotcontains "$key=$($plan.Values[$key])") { throw "API did not load $key" }
        }
        $deadline = (Get-Date).AddMinutes(2)
        while ((Get-OctoStatus 'http://127.0.0.1:8080/health/ready') -ne '200' -or
               (Get-OctoStatus 'http://127.0.0.1:5173/health/ready') -ne '200') {
            if ((Get-Date) -gt $deadline) { throw 'OctoFlow readiness check failed.' }
            Start-Sleep -Seconds 2
        }
    } catch {
        if ($old -cne $plan.Content) {
            Write-OctoEnv $plan.Content $old
            Write-Warning 'Restored previous .env. Reapplying previous API settings.'
            Invoke-OctoCompose up -d --no-build --pull never --no-deps --wait --wait-timeout 120 @services
        }
        throw
    }
    foreach ($key in $plan.Values.Keys) { Write-Host "$key=$($plan.Values[$key])" }
    Write-Host "Lazada push: $($Urls[5188])/api/v1/webhooks/lazada"
    $query = "SELECT id FROM channels WHERE code='woocommerce' AND status='connected';"
    $channels = $query | docker.exe exec -i datt-db-1 sh -c 'psql -X -U "$POSTGRES_USER" -d "$POSTGRES_DB" -At'
    foreach ($channel in $channels) {
        if ($channel -match '^[0-9a-f-]{36}$') {
            Write-Host "WooCommerce delivery: $($plan.Values.WOOCOMMERCE_CALLBACK_URL)/$channel"
        }
    }
}

$lock = $null
Push-Location $PSScriptRoot
try {
    foreach ($command in 'docker.exe','node.exe','cloudflared.exe','curl.exe') { Get-Command $command | Out-Null }
    if (!(Test-Path -LiteralPath $envPath)) { throw 'Configure .env first.' }
    New-Item -Path $runtime -ItemType Directory -Force | Out-Null
    $lock = [IO.File]::Open((Join-Path $runtime 'startup.lock'),'OpenOrCreate','ReadWrite','None')
    if (!(Test-OctoDocker)) {
        if (!(Get-Process 'Docker Desktop' -ErrorAction SilentlyContinue)) {
            Start-Process -FilePath "$env:ProgramFiles\Docker\Docker\Docker Desktop.exe" -WindowStyle Hidden
        }
        $deadline = (Get-Date).AddMinutes(3)
        while (!(Test-OctoDocker)) {
            if ((Get-Date) -gt $deadline) { throw 'Docker Desktop did not start.' }
            Start-Sleep -Seconds 3
        }
    }
    $running = @(Invoke-OctoCompose ps --status running --services)
    $dependencies = @('db','woocommerce-db','wordpress','forecast','sync-health','sku-matcher')
    $missing = @($dependencies + @('api','web') | Where-Object { $_ -notin $running })
    $fullStack = $StartStack -or $Build -or $missing.Count -gt 0
    if ($fullStack) { Write-Host 'Starting OctoFlow and Quick Tunnels...' }
    else { Write-Host 'Refreshing Quick Tunnels and API configuration...' }
    Start-OctoGateway 5187 'tiki-media-gateway.mjs'
    Start-OctoGateway 5188 'channel-callback-gateway.mjs'
    $logs = @{5187=(Get-OctoTunnel 5187);5188=(Get-OctoTunnel 5188)}
    if ($Build) { Invoke-OctoCompose build api web }
    Write-Host 'Waiting for public HTTPS and DNS (up to six minutes)...'
    $urls = Wait-OctoTunnels $logs
    # Existing development DB only: do not rerun migrations or permission bootstrap.
    if ($fullStack) {
        Invoke-OctoCompose up -d --no-build --pull never --no-deps --no-recreate --wait --wait-timeout 150 @dependencies
    }
    # A newly allocated hostname can work on Windows while Docker still caches NXDOMAIN.
    $deadline = (Get-Date).AddMinutes(3)
    foreach ($url in $urls.Values) {
        do {
            docker.exe exec datt-wordpress-1 getent ahostsv4 ([uri]$url).Host > $null
            if ($LASTEXITCODE -eq 0) { break }
            if ((Get-Date) -ge $deadline) { throw "Docker DNS could not resolve $url. Run again after DNS propagation." }
            Start-Sleep -Seconds 5
        } while ($true)
    }
    Set-OctoApiEnvironment $urls $fullStack
    Write-Host 'OctoFlow ready: http://localhost:5173. Check remote webhook and OAuth registrations if URLs changed.'
} finally {
    if ($lock) { $lock.Dispose() }
    Pop-Location
}
