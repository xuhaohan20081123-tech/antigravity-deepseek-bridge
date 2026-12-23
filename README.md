# Antigravity DeepSeek Bridge

A DeepSeek-focused distribution of [agy-bridge](https://github.com/codewith-aditya/agy-bridge)
for Google Antigravity. It adds **DeepSeek V4 Pro** and **DeepSeek Flash** to the desktop model
picker while keeping native Gemini and Claude available through the user's Google account.

The goal is simple: use one Antigravity window, choose a model from its picker, and avoid manually
switching API routes with another proxy manager.

```text
Antigravity desktop
  |-- DeepSeek V4 Pro / DeepSeek Flash --> local agy-bridge --> DeepSeek API
  |-- Gemini / Claude                    --> Google Cloud Code passthrough
  `-- login, catalog, quota             --> Google Cloud Code passthrough
```

The bridge listens on `127.0.0.1:8198` by default. Native Google traffic continues to use the
caller's Google OAuth token. DeepSeek requests use the locally protected DeepSeek API key.

## What this project adds

- DeepSeek V4 Pro and DeepSeek Flash entries in the Antigravity model picker.
- Exact model mappings that take precedence over native `gemini-*` and `claude-*` prefixes.
- Deterministic catalog cloning with paid tags, disabled flags, and inherited quota metadata removed.
- Optional pinning of the internal enum placeholder sent by Antigravity.
- Recursive JSON Schema normalization for strict providers such as DeepSeek.
- Exact DeepSeek `reasoning_content` preservation across multi-step tool and Computer Use turns.
- Preservation of the `X-Aicode-Account-Track` header on Google passthrough requests.
- Windows installation with current-user DPAPI key protection, a logon scheduled task, automatic
  process restart, and a desktop launcher.

The focused implementation notes are in
[docs/deepseek-antigravity.md](docs/deepseek-antigravity.md).

## Quick start on Windows

Requirements:

- Go 1.21 or newer
- Google Antigravity installed
- A DeepSeek API key

Clone the repository and open PowerShell in its root:

```powershell
git clone https://github.com/xuhaohan20081123-tech/antigravity-deepseek-bridge.git
Set-Location .\antigravity-deepseek-bridge
```

Build:

```powershell
go build -trimpath -ldflags "-s -w -X main.version=v0.1.1" -o .\agy-bridge.exe .\cmd\agy-bridge
```

Install:

```powershell
powershell -ExecutionPolicy Bypass -File .\windows\install.ps1 `
  -InstallDir "D:\AI\agy-bridge" `
  -ExePath ".\agy-bridge.exe"
```

The installer prompts for the API key, encrypts it with the current Windows user's DPAPI
credential, registers `Antigravity DeepSeek Bridge`, and creates the desktop shortcut
`Antigravity + DeepSeek`.

See [windows/README.md](windows/README.md) for installed files, updates, and manual removal.

## Usage

1. Start Antigravity from the `Antigravity + DeepSeek` desktop shortcut. The shortcut starts the
   local bridge and opens Antigravity with the local endpoint already configured.
2. Open Antigravity's model picker and choose the model you want for the next prompt:
   - `DeepSeek V4 Pro` routes to the DeepSeek V4 Pro API.
   - `DeepSeek Flash` routes to the DeepSeek Flash API.
   - `Gemini` and `Claude` continue through the native Google Cloud Code passthrough.
3. Work in the normal Antigravity chat. Change models from the Antigravity picker whenever needed.
   You do not need to run CC Switch or manually edit an API route between providers.
4. Check the bridge at any time:

   ```powershell
   $health = Invoke-RestMethod http://127.0.0.1:8198/health
   $health | ConvertTo-Json -Depth 5
   ```

   The bridge is healthy when the response contains `ok: true`. If the request fails, run:

   ```powershell
   Start-ScheduledTask -TaskName "Antigravity DeepSeek Bridge"
   ```

5. To update, close Antigravity, rebuild `agy-bridge.exe`, and run the installer again. It replaces
   the local files and keeps the scheduled task and desktop shortcut current. Enter the API key
   again when the installer prompts for it.

   ```powershell
   go build -trimpath -ldflags "-s -w -X main.version=v0.1.1" -o .\agy-bridge.exe .\cmd\agy-bridge
   powershell -ExecutionPolicy Bypass -File .\windows\install.ps1 `
     -InstallDir "D:\AI\agy-bridge" `
     -ExePath ".\agy-bridge.exe"
   ```

6. To remove the installation, follow the commands in
   [windows/README.md](windows/README.md#manual-removal). The encrypted key and logs are stored
   only in the local install directory.

The DeepSeek API key is never stored in this Git repository. On Windows it is kept as the
current-user encrypted file `deepseek.dpapi` inside the install directory. Do not commit
`deepseek.dpapi`, `.env`, runtime logs, or any plaintext API key.

## Configuration

The tested Windows profile is:

```text
UPSTREAM_BASE=https://api.deepseek.com
CLOUD_CODE_PASSTHROUGH_BASE=https://cloudcode-pa.googleapis.com
NATIVE_MODELS=gemini-*,claude-*,gpt-oss-*

MODEL_MAP=deepseek-worker=deepseek-v4-pro,deepseek-worker-fast=deepseek-flash,gemini-4-hydrogen-sonar=deepseek-v4-pro,gemini-4-carbon-disabled=deepseek-flash,gemini-3.5-flash-lite=deepseek-flash,MODEL_PLACEHOLDER_M578=deepseek-v4-pro,MODEL_PLACEHOLDER_M670=deepseek-flash,MODEL_PLACEHOLDER_M427=deepseek-flash

CATALOG_EXTRA=deepseek-worker|DeepSeek V4 Pro|MODEL_PLACEHOLDER_M578,deepseek-worker-fast|DeepSeek Flash|MODEL_PLACEHOLDER_M670
```

`CATALOG_EXTRA` normally accepts `id|Display Name`. This project adds an optional third field,
`id|Display Name|MODEL_PLACEHOLDER_M...`, so the visible picker entry can be tied to the internal
enum that Antigravity sends in its generation request.

The environment template is [examples/deepseek.env.example](examples/deepseek.env.example).

## Tested routing

| Antigravity picker | Internal request | Upstream model |
| --- | --- | --- |
| DeepSeek V4 Pro | `gemini-4-hydrogen-sonar` / `MODEL_PLACEHOLDER_M578` | `deepseek-v4-pro` |
| DeepSeek Flash | `gemini-4-carbon-disabled` / `MODEL_PLACEHOLDER_M670` | `deepseek-flash` |
| Antigravity helper request | `gemini-3.5-flash-lite` | `deepseek-flash` |

Antigravity builds can change their internal placeholders. If a picker entry is unavailable or
routes incorrectly after an application update, inspect the catalog/request model and adjust
`CATALOG_EXTRA` and `MODEL_MAP`.

## Direct verification

Run the test suite:

```bash
go test ./...
```

Check a running bridge:

```powershell
Invoke-RestMethod http://127.0.0.1:8198/health | ConvertTo-Json -Depth 5
```

Send a direct DeepSeek Flash smoke request:

```powershell
$body = @{
  model = "gemini-4-carbon-disabled"
  requestId = "deepseek-flash-smoke"
  request = @{
    contents = @(@{
      role = "user"
      parts = @(@{ text = "Reply with: bridge OK" })
    })
  }
} | ConvertTo-Json -Depth 10

Invoke-RestMethod -Method Post `
  -Uri http://127.0.0.1:8198/v1internal:generateContent `
  -ContentType application/json `
  -Body $body
```

## Security

- Never commit a DeepSeek API key, `deepseek.dpapi`, `.env`, or runtime logs.
- The Windows installer keeps the key encrypted with the current user's DPAPI credential.
- Keep `LISTEN=127.0.0.1:8198`. This bridge is not an authentication service.
- Do not enable `DEBUG` on a shared or public endpoint. Debug output can include prompts, schemas,
  and attachments.
- DeepSeek receives translated prompt and tool data when a DeepSeek model is selected. Google
  passthrough requests keep using the caller's Google bearer token.

## Limitations

- Google sign-in is still required for Antigravity onboarding and the native model catalog.
- Antigravity application updates can change internal model placeholders.
- This project routes model generation; it does not add or replace Antigravity's own desktop tools.
- DeepSeek Computer Use should use `DeepSeek Flash` (`deepseek-flash`). DeepSeek does not
  recommend `DeepSeek V4 Pro` for Computer Use tasks.
- DeepSeek quota is not displayed in Antigravity's Google quota panel.
- Automatic model selection and cross-provider failover are not implemented.

## Relationship to agy-bridge

This repository is based on the MIT-licensed
[agy-bridge](https://github.com/codewith-aditya/agy-bridge) project by Aditya Wakharkar. The original
license and attribution are preserved in [LICENSE](LICENSE) and [NOTICE](NOTICE). Upstream protocol,
deployment, and reference documentation remains under [docs/](docs/README.md).
