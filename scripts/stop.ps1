param([switch]$StopDatabase)
$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path $PSScriptRoot -Parent
$statePath = Join-Path $projectRoot '.local/dev-processes.json'
if (Test-Path -LiteralPath $statePath) {
    $state = Get-Content -LiteralPath $statePath -Raw | ConvertFrom-Json
    $expectedApi = Join-Path $projectRoot '.local/commongear.exe'
    $apiProcess = Get-Process -Id $state.api -ErrorAction SilentlyContinue
    if ($apiProcess -and $apiProcess.Path -eq $expectedApi) { Stop-Process -Id $state.api }
    $webProcess = Get-CimInstance Win32_Process -Filter "ProcessId=$($state.web)" -ErrorAction SilentlyContinue
    if ($webProcess -and $webProcess.Name -eq 'node.exe' -and $webProcess.CommandLine.Contains($projectRoot) -and $webProcess.CommandLine.Contains('vite')) { Stop-Process -Id $state.web }
}
if ($StopDatabase) {
    $pgControl = Join-Path $projectRoot '.local/postgres/bin/pg_ctl.exe'
    if (Test-Path -LiteralPath $pgControl) { & $pgControl -D (Join-Path $projectRoot '.local/pgdata') -m fast stop }
}
Write-Host 'CommonGear development processes stopped.'
