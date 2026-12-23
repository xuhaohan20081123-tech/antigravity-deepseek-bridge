# Windows setup

Build the bridge from the repository root:

```powershell
go build -trimpath -ldflags "-s -w -X main.version=v0.1.0" -o .\agy-bridge.exe .\cmd\agy-bridge
```

Install it for the current Windows user:

```powershell
powershell -ExecutionPolicy Bypass -File .\windows\install.ps1 `
  -InstallDir "D:\AI\agy-bridge" `
  -ExePath ".\agy-bridge.exe"
```

The installer prompts for the DeepSeek API key. It does not write the plaintext
key to disk. The key is encrypted with the current Windows user's DPAPI
credential and stored as `deepseek.dpapi`.

After installation, start Antigravity from the new desktop shortcut:

```text
Antigravity + DeepSeek
```

The shortcut asks Task Scheduler to start the bridge and launches Antigravity
with `CLOUD_CODE_URL=http://127.0.0.1:8198`.

## Files installed

| File | Purpose |
| --- | --- |
| `agy-bridge.exe` | Local translation proxy. |
| `start-bridge.ps1` | Reads the DPAPI key, configures the model map, and restarts the process if it exits. |
| `launch-antigravity.vbs` | Starts the scheduled task and launches Antigravity with the local endpoint. |
| `deepseek.dpapi` | Current-user encrypted DeepSeek API key. |
| `logs\bridge*.log` | Runtime and error logs. |

## Update

Close Antigravity, rebuild `agy-bridge.exe`, and run the installer again. The
installer replaces the executable and scripts, keeps the task name, and creates
or updates the shortcut.

## Manual removal

Run these commands after closing Antigravity:

```powershell
Stop-ScheduledTask -TaskName "Antigravity DeepSeek Bridge" -ErrorAction SilentlyContinue
Unregister-ScheduledTask -TaskName "Antigravity DeepSeek Bridge" -Confirm:$false
Remove-Item -LiteralPath "$([Environment]::GetFolderPath('Desktop'))\Antigravity + DeepSeek.lnk" -ErrorAction SilentlyContinue
```

Remove the install directory separately if you also want to delete the
encrypted API key and logs.
