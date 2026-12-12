param([ValidateSet('start','stop','build','bot','stop-bot','status')][string]$Action='start')
$ErrorActionPreference = 'Stop'
Set-Location $PSScriptRoot
$base = Join-Path $env:LOCALAPPDATA 'HomeScheduler'
$tools = "$base\tools"
$env:Path = "$tools\go\bin;$tools\node;$tools\postgres\bin;$env:Path"
$env:PGDATA = "$base\data"
$env:APP_HOST = '127.0.0.1'
$env:PORT = '8080'
$env:APP_SECURE_COOKIE = 'false'
$env:APP_PUBLIC_URL = ''
$env:DATABASE_PASSWORD_FILE = "$base\pw"
$env:TELEGRAM_BOT_TOKEN_FILE = Join-Path $PSScriptRoot 'secrets\telegram_bot_token'
$env:TELEGRAM_API_BASE_URL = 'https://api.telegram.org'
if (Test-Path "$tools\go\lib\time\zoneinfo.zip") { $env:ZONEINFO = "$tools\go\lib\time\zoneinfo.zip" }
New-Item -ItemType Directory -Force $base | Out-Null

function Get-SchedulerProcess([string]$name) {
    Get-Process -Name $name -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq "$base\$name.exe" }
}
function Stop-SchedulerProcess([string]$name) {
    foreach ($process in (Get-SchedulerProcess $name)) {
        Stop-Process -InputObject $process
        $process.WaitForExit()
    }
}
function Test-SchedulerDatabase {
    if (!(Test-Path "$env:PGDATA\PG_VERSION")) { return $false }
    pg_ctl.exe status | Out-Null
    return ($LASTEXITCODE -eq 0)
}
function Build-Scheduler {
    Push-Location web
    try {
        npm.cmd ci --no-audit --no-fund
        if ($LASTEXITCODE) { throw 'npm ci failed' }
        npm.cmd run build
        if ($LASTEXITCODE) { throw 'Web build failed' }
    } finally { Pop-Location }
    foreach ($name in 'server','worker') {
        go.exe build -o "$base\$name.next.exe" "./cmd/$name"
        if ($LASTEXITCODE) { throw "Build failed for $name" }
    }
    Stop-SchedulerProcess worker
    Stop-SchedulerProcess server
    foreach ($name in 'server','worker') {
        Move-Item -LiteralPath "$base\$name.next.exe" -Destination "$base\$name.exe" -Force
    }
}
if ($Action -eq 'status') {
    Get-SchedulerProcess server
    Get-SchedulerProcess worker
    Write-Output "PostgreSQL running: $(Test-SchedulerDatabase)"
    return
}
if ($Action -in 'stop','stop-bot') {
    Stop-SchedulerProcess worker
    if ($Action -eq 'stop-bot') { return }
    Stop-SchedulerProcess server
    if (Test-SchedulerDatabase) {
        pg_ctl.exe -w stop -m fast
        if ($LASTEXITCODE) { throw 'PostgreSQL stop failed' }
    }
    return
}
if ($Action -eq 'bot' -and !(Test-Path $env:TELEGRAM_BOT_TOKEN_FILE)) {
    throw 'Create secrets\telegram_bot_token first'
}
if ($Action -eq 'build' -or !(Test-Path "$base\server.exe") -or !(Test-Path "$base\worker.exe")) {
    Build-Scheduler
}
if (!(Test-Path "$env:PGDATA\PG_VERSION")) {
    if (Test-Path $env:DATABASE_PASSWORD_FILE) { throw 'Database missing, check the data directory' }
    [guid]::NewGuid().ToString('N') | Set-Content -Encoding ascii $env:DATABASE_PASSWORD_FILE
    initdb.exe -U postgres --auth=scram-sha-256 "--pwfile=$env:DATABASE_PASSWORD_FILE" -E UTF8 --locale=C
    if ($LASTEXITCODE) { throw 'PostgreSQL initialization failed' }
}
$dbName = 'postgres'
if (Test-Path "$base\database-name") { $dbName = (Get-Content "$base\database-name" -Raw).Trim() }
$env:DATABASE_URL = "postgres://postgres@127.0.0.1:55439/$($dbName)?sslmode=disable"
if (!(Test-SchedulerDatabase)) {
    pg_ctl.exe -l "$base\pg.log" -o "-h 127.0.0.1 -p 55439" -w start
    if ($LASTEXITCODE) { throw 'PostgreSQL start failed, see pg.log' }
}
$name = if ($Action -eq 'bot') { 'worker' } else { 'server' }
if (!(Get-SchedulerProcess $name)) {
    $proc = Start-Process "$base\$name.exe" -WindowStyle Hidden -PassThru -RedirectStandardOutput "$base\$name.log" -RedirectStandardError "$base\$name.err.log"
    if ($proc.WaitForExit(1200)) { throw "$name exited, see $base\$name.log" }
}
if ($name -eq 'server') {
    # A cold start may include a schema migration and take several seconds.
    $deadline = (Get-Date).AddSeconds(60)
    do {
        if (!(Get-SchedulerProcess server)) { throw "Server exited, see $base\server.log" }
        try {
            $health = Invoke-RestMethod http://127.0.0.1:8080/healthz -TimeoutSec 3
            if ($health.ok) {
                Write-Output 'http://127.0.0.1:8080'
                return
            }
        } catch {
            if ((Get-Date) -ge $deadline) { throw }
        }
        Start-Sleep -Milliseconds 500
    } while ((Get-Date) -lt $deadline)
    throw "Server did not become ready, see $base\server.log"
} else { Write-Output "Worker running. See $base\worker.log" }
