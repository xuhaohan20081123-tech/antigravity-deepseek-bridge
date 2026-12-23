#requires -Version 5.1
[CmdletBinding()]
param(
    [string]$InstallDir = "D:\AI\agy-bridge",
    [string]$ExePath = "",
    [string]$AntigravityExe = "$env:LOCALAPPDATA\Programs\antigravity\Antigravity.exe",
    [string]$TaskName = "Antigravity DeepSeek Bridge",
    [string]$ShortcutName = "Antigravity + DeepSeek.lnk",
    [SecureString]$DeepSeekApiKey
)

Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($ExePath)) {
    $ExePath = Join-Path (Split-Path -Parent $PSScriptRoot) "agy-bridge.exe"
}
if (!(Test-Path -LiteralPath $ExePath -PathType Leaf)) {
    throw "Bridge executable not found: $ExePath"
}
if (!(Test-Path -LiteralPath $AntigravityExe -PathType Leaf)) {
    throw "Antigravity executable not found: $AntigravityExe"
}
if ($null -eq $DeepSeekApiKey) {
    $DeepSeekApiKey = Read-Host -Prompt "DeepSeek API key" -AsSecureString
}

$resolvedExe = (Resolve-Path -LiteralPath $ExePath).Path
$resolvedAntigravity = (Resolve-Path -LiteralPath $AntigravityExe).Path
$installRoot = [IO.Path]::GetFullPath($InstallDir)
New-Item -ItemType Directory -Path $installRoot -Force | Out-Null

$installedExe = Join-Path $installRoot "agy-bridge.exe"
$startScript = Join-Path $installRoot "start-bridge.ps1"
$launcher = Join-Path $installRoot "launch-antigravity.vbs"
$secretPath = Join-Path $installRoot "deepseek.dpapi"

$existingTask = Get-ScheduledTask -TaskName $TaskName -ErrorAction SilentlyContinue
if ($existingTask -and $existingTask.State -eq "Running") {
    Stop-ScheduledTask -TaskName $TaskName
    Start-Sleep -Seconds 2
}

if (![string]::Equals(
    $resolvedExe,
    [IO.Path]::GetFullPath($installedExe),
    [StringComparison]::OrdinalIgnoreCase
)) {
    Copy-Item -LiteralPath $resolvedExe -Destination $installedExe -Force
}
Copy-Item -LiteralPath (Join-Path $PSScriptRoot "start-bridge.ps1") -Destination $startScript -Force
Copy-Item -LiteralPath (Join-Path $PSScriptRoot "launch-antigravity.vbs") -Destination $launcher -Force

Add-Type -AssemblyName System.Security
$bstr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($DeepSeekApiKey)
$keyBytes = $null
try {
    $plainKey = [Runtime.InteropServices.Marshal]::PtrToStringBSTR($bstr)
    if ([string]::IsNullOrWhiteSpace($plainKey)) {
        throw "DeepSeek API key cannot be empty"
    }
    $keyBytes = [Text.Encoding]::UTF8.GetBytes($plainKey)
    $protected = [Security.Cryptography.ProtectedData]::Protect(
        $keyBytes,
        $null,
        [Security.Cryptography.DataProtectionScope]::CurrentUser
    )
    [IO.File]::WriteAllBytes($secretPath, $protected)
}
finally {
    [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($bstr)
    if ($null -ne $keyBytes) {
        [Array]::Clear($keyBytes, 0, $keyBytes.Length)
    }
}

$taskUser = "$env:USERDOMAIN\$env:USERNAME"
$powershell = Join-Path $env:SystemRoot "System32\WindowsPowerShell\v1.0\powershell.exe"
$action = New-ScheduledTaskAction `
    -Execute $powershell `
    -Argument "-NoProfile -NonInteractive -WindowStyle Hidden -ExecutionPolicy Bypass -File `"$startScript`""
$trigger = New-ScheduledTaskTrigger -AtLogOn -User $taskUser
$principal = New-ScheduledTaskPrincipal -UserId $taskUser -LogonType Interactive -RunLevel Limited
$settings = New-ScheduledTaskSettingsSet `
    -AllowStartIfOnBatteries `
    -DontStopIfGoingOnBatteries `
    -StartWhenAvailable `
    -ExecutionTimeLimit ([TimeSpan]::Zero) `
    -RestartCount 3 `
    -RestartInterval (New-TimeSpan -Minutes 1)

Register-ScheduledTask `
    -TaskName $TaskName `
    -Action $action `
    -Trigger $trigger `
    -Principal $principal `
    -Settings $settings `
    -Description "Run the local DeepSeek bridge for Google Antigravity" `
    -Force | Out-Null

$desktop = [Environment]::GetFolderPath("Desktop")
$linkPath = Join-Path $desktop $ShortcutName
$shell = New-Object -ComObject WScript.Shell
$shortcut = $shell.CreateShortcut($linkPath)
$shortcut.TargetPath = Join-Path $env:SystemRoot "System32\wscript.exe"
$shortcut.Arguments = "`"$launcher`" `"$resolvedAntigravity`""
$shortcut.WorkingDirectory = $installRoot
$shortcut.IconLocation = "$resolvedAntigravity,0"
$shortcut.Description = "Launch Antigravity with the local DeepSeek bridge"
$shortcut.Save()

Start-ScheduledTask -TaskName $TaskName
Start-Sleep -Seconds 4

try {
    $health = Invoke-RestMethod -Uri "http://127.0.0.1:8198/health" -TimeoutSec 5
    if (!$health.ok) {
        throw "Bridge health response did not contain ok=true"
    }
    Write-Host "Bridge is healthy: $($health.upstream)"
}
catch {
    Write-Warning "Bridge task was registered but health check failed: $($_.Exception.Message)"
}

Write-Host "Installed to: $installRoot"
Write-Host "Desktop shortcut: $linkPath"
Write-Host "DeepSeek key: protected with current-user DPAPI at $secretPath"
