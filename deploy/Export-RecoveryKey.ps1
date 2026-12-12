# Run under the Windows account that originally saved the DPAPI backup.
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
Add-Type -AssemblyName System.Security
$path = Join-Path $env:LOCALAPPDATA 'HomeScheduler\recovery\rclone-crypt.dpapi'
$blob = [IO.File]::ReadAllBytes($path)
$key = [Security.Cryptography.ProtectedData]::Unprotect($blob, $null, 'CurrentUser')
try {
    $config = [Text.Encoding]::UTF8.GetString($key)
    if ($config -notmatch 'password2 = ' -or $config -match 'token') {
        throw 'Unexpected recovery file format'
    }
    Write-Host 'Keep the entire section below in a private password manager. Never send it in chat.'
    Write-Host $config
} finally {
    [Array]::Clear($key, 0, $key.Length)
}
