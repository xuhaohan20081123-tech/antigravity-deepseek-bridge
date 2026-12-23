#requires -Version 5.1
Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"

$root = Split-Path -Parent $MyInvocation.MyCommand.Path
$exeName = if ($env:AGY_BRIDGE_EXE) { $env:AGY_BRIDGE_EXE } else { "agy-bridge.exe" }
$exe = if ([IO.Path]::IsPathRooted($exeName)) { $exeName } else { Join-Path $root $exeName }
$secretPath = Join-Path $root "deepseek.dpapi"
$logDir = Join-Path $root "logs"
$runName = if ($env:AGY_BRIDGE_LOG_PREFIX) { $env:AGY_BRIDGE_LOG_PREFIX } else { "bridge" }
$logPath = Join-Path $logDir "$runName.log"
$stdoutLog = Join-Path $logDir "$runName.stdout.log"
$stderrLog = Join-Path $logDir "$runName.stderr.log"

if (!(Test-Path -LiteralPath $exe -PathType Leaf)) {
    throw "agy-bridge executable not found: $exe"
}
if (!(Test-Path -LiteralPath $secretPath -PathType Leaf)) {
    throw "DeepSeek credential not found: $secretPath"
}

New-Item -ItemType Directory -Path $logDir -Force | Out-Null
if ((Test-Path -LiteralPath $logPath) -and ((Get-Item -LiteralPath $logPath).Length -gt 10MB)) {
    Move-Item -LiteralPath $logPath -Destination "$logPath.1" -Force
}

Add-Type -AssemblyName System.Security
$protected = [IO.File]::ReadAllBytes($secretPath)
$plain = [Security.Cryptography.ProtectedData]::Unprotect(
    $protected,
    $null,
    [Security.Cryptography.DataProtectionScope]::CurrentUser
)
$deepSeekKey = [Text.Encoding]::UTF8.GetString($plain)
[Array]::Clear($plain, 0, $plain.Length)

$env:LISTEN = if ($env:AGY_BRIDGE_LISTEN) { $env:AGY_BRIDGE_LISTEN } else { "127.0.0.1:8198" }
$env:UPSTREAM_BASE = "https://api.deepseek.com"
$env:CLOUD_SERVER_KEY = $deepSeekKey
$env:CLOUD_CODE_PASSTHROUGH_BASE = "https://cloudcode-pa.googleapis.com"
$env:NATIVE_MODELS = "gemini-*,claude-*,gpt-oss-*"
$env:MODEL_MAP = @(
    "deepseek-worker=deepseek-v4-pro"
    "deepseek-worker-fast=deepseek-flash"
    "gemini-4-hydrogen-sonar=deepseek-v4-pro"
    "gemini-4-carbon-disabled=deepseek-flash"
    "gemini-3.5-flash-lite=deepseek-flash"
    "MODEL_PLACEHOLDER_M578=deepseek-v4-pro"
    "MODEL_PLACEHOLDER_M670=deepseek-flash"
    "MODEL_PLACEHOLDER_M427=deepseek-flash"
) -join ","
$env:CATALOG_EXTRA = @(
    "deepseek-worker|DeepSeek V4 Pro|MODEL_PLACEHOLDER_M578"
    "deepseek-worker-fast|DeepSeek Flash|MODEL_PLACEHOLDER_M670"
) -join ","
$env:MAX_OUTPUT_TOKENS = "8192"
$env:MAX_REQUEST_MB = "64"

Remove-Item Env:UPSTREAM_KEY -ErrorAction SilentlyContinue
Remove-Item Env:DEBUG -ErrorAction SilentlyContinue
Remove-Item Env:CAPTURE_CATALOG -ErrorAction SilentlyContinue
Remove-Item Env:DROP_THOUGHTS -ErrorAction SilentlyContinue
Remove-Item Env:AGY_DIAG_DIR -ErrorAction SilentlyContinue

while ($true) {
    $started = Get-Date -Format o
    Add-Content -LiteralPath $logPath -Value "[$started] starting agy-bridge"
    try {
        $process = Start-Process -FilePath $exe `
            -NoNewWindow `
            -PassThru `
            -RedirectStandardOutput $stdoutLog `
            -RedirectStandardError $stderrLog
        $process.WaitForExit()
        Add-Content -LiteralPath $logPath -Value "[$((Get-Date -Format o))] agy-bridge exited with code $($process.ExitCode)"
    }
    catch {
        Add-Content -LiteralPath $logPath -Value "[$((Get-Date -Format o))] launcher error: $($_.Exception.Message)"
    }
    Start-Sleep -Seconds 3
}
