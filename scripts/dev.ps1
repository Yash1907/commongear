param([string]$DatabaseUrl = "")
$ErrorActionPreference = "Stop"
$projectRoot = Split-Path $PSScriptRoot -Parent
Set-Location -LiteralPath $projectRoot
New-Item -ItemType Directory -Force .local | Out-Null
if (-not $DatabaseUrl) { $DatabaseUrl = $env:DATABASE_URL }
if (-not $DatabaseUrl) {
    $portable = Join-Path $projectRoot '.local/postgres/bin/pg_ctl.exe'
    if (Test-Path -LiteralPath $portable) {
        & $portable -D .local/pgdata status *> $null
        if ($LASTEXITCODE -ne 0) { & $portable -D .local/pgdata -l .local/postgres.log -o '-h 127.0.0.1 -p 55439' start }
        $DatabaseUrl = 'postgres://postgres@127.0.0.1:55439/commongear?sslmode=disable'
    } else {
        $DatabaseUrl = 'postgres://commongear:commongear@127.0.0.1:5432/commongear?sslmode=disable'
        Write-Host 'Using the Docker/local PostgreSQL connection. Start docker compose up -d db first.'
    }
}
if (Get-NetTCPConnection -LocalPort 8080,5173 -State Listen -ErrorAction SilentlyContinue) { throw 'Port 8080 or 5173 is occupied. Stop the existing development run first.' }
$env:DATABASE_URL = $DatabaseUrl
$env:DEMO_MODE = 'true'
$env:ADDR = '127.0.0.1:8080'
go build -o .local/commongear.exe ./cmd/commongear
if ($LASTEXITCODE -ne 0) { throw 'Go build failed' }
if (-not (Test-Path web/node_modules)) { npm --prefix web ci }
$apiProcess = Start-Process -FilePath (Join-Path $projectRoot '.local/commongear.exe') -WorkingDirectory $projectRoot -WindowStyle Hidden -PassThru -RedirectStandardOutput .local/api.stdout.log -RedirectStandardError .local/api.stderr.log
$nodePath = (Get-Command node).Source
$vitePath = Join-Path $projectRoot 'web/node_modules/vite/bin/vite.js'
$webProcess = Start-Process -FilePath $nodePath -ArgumentList @($vitePath,'--host','127.0.0.1') -WorkingDirectory (Join-Path $projectRoot 'web') -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $projectRoot '.local/web.stdout.log') -RedirectStandardError (Join-Path $projectRoot '.local/web.stderr.log')
@{ api = $apiProcess.Id; web = $webProcess.Id } | ConvertTo-Json | Set-Content .local/dev-processes.json
$ready = $false
for ($attempt = 0; $attempt -lt 30; $attempt++) {
    try {
        $health = Invoke-RestMethod 'http://127.0.0.1:8080/api/health' -TimeoutSec 2
        $page = Invoke-WebRequest 'http://127.0.0.1:5173/' -TimeoutSec 2
        if ($health.status -eq 'ok' -and $page.StatusCode -eq 200) { $ready = $true; break }
    } catch { Start-Sleep -Milliseconds 300 }
}
if (-not $ready) { & (Join-Path $PSScriptRoot 'stop.ps1'); throw 'Startup failed. Inspect .local/api.stderr.log and .local/web.stderr.log.' }
Write-Host 'CommonGear: http://127.0.0.1:5173'
Write-Host 'Logs: .local/. This is a loopback-only synthetic demo.'
