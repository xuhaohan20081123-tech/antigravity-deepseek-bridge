# DeepSeek on Google Antigravity

This profile exposes DeepSeek V4 Pro and DeepSeek Flash in the Antigravity
desktop model picker while keeping native Gemini and Claude available through
the signed-in Google account.

## Request routing

```text
Antigravity desktop
  |-- DeepSeek V4 Pro/Flash marker --> local agy-bridge --> DeepSeek API
  |-- native Gemini/Claude model   --> Google Cloud Code passthrough
  `-- login, catalog, quota RPCs   --> Google Cloud Code passthrough
```

The bridge listens on loopback only. DeepSeek receives the translated prompt
and tool schema when a DeepSeek model is selected. Google receives native model
generation and the account/catalog calls used by Antigravity.

## Tested model mapping

Antigravity translates picker choices into internal enum placeholders before
it calls the endpoint. This project adds an optional third field to
`CATALOG_EXTRA`:

```text
deepseek-worker|DeepSeek V4 Pro|MODEL_PLACEHOLDER_M578
```

The tested profile uses:

| Picker entry | Internal request model | DeepSeek model |
| --- | --- | --- |
| DeepSeek V4 Pro | `gemini-4-hydrogen-sonar` / `MODEL_PLACEHOLDER_M578` | `deepseek-v4-pro` |
| DeepSeek Flash | `gemini-4-carbon-disabled` / `MODEL_PLACEHOLDER_M670` | `deepseek-flash` |
| Antigravity helper call | `gemini-3.5-flash-lite` | `deepseek-flash` |

Antigravity is a moving target. If a future build changes its enum placeholder,
inspect the model catalog or request logs and update both `CATALOG_EXTRA` and
`MODEL_MAP`.

## Why the protocol changes are needed

The DeepSeek profile includes five fixes beyond a basic model map:

1. Exact model-map entries are checked before native prefixes. This allows
   internal IDs such as `gemini-4-carbon-disabled` to be intentionally routed
   to DeepSeek.
2. Catalog clones select a deterministic free, active template and strip
   `disabled`, paid tags, and quota metadata. This prevents DeepSeek from
   appearing as a paid or quota-limited Gemini model.
3. The Google passthrough preserves `X-Aicode-Account-Track`, which is needed
   for the Antigravity sign-in and eligibility flow.
4. Tool schemas are recursively normalized: uppercase Gemini types become
   lowercase JSON Schema types, and numeric constraints such as `"maxItems":
   "12"` become numbers. DeepSeek rejects the original Gemini schema form.
5. DeepSeek `reasoning_content` is stored inside Antigravity's opaque
   `thoughtSignature` and restored on the next tool-enabled request. DeepSeek
   requires all prior reasoning to be returned whenever `tools` is present;
   dropping it breaks the second Computer Use or agent-tool step with HTTP 400.
   An explicitly empty `reasoning_content` is also retained because DeepSeek
   sometimes emits a tool call with no reasoning text. `DROP_THOUGHTS` only
   hides the visible thinking panel and does not disable this protocol
   preservation.

## Manual Windows setup

Prerequisites:

- Go 1.21 or newer
- Google Antigravity installed at its default Windows location
- A DeepSeek API key

Build the executable:

```powershell
go build -trimpath -ldflags "-s -w -X main.version=v0.1.1" -o .\agy-bridge.exe .\cmd\agy-bridge
```

Install into a permanent directory:

```powershell
powershell -ExecutionPolicy Bypass -File .\windows\install.ps1 `
  -InstallDir "D:\AI\agy-bridge" `
  -ExePath ".\agy-bridge.exe"
```

The installer:

- prompts for the DeepSeek API key without echoing it;
- encrypts the key with current-user Windows DPAPI into `deepseek.dpapi`;
- installs the bridge restarter and Antigravity launcher;
- registers the logon scheduled task `Antigravity DeepSeek Bridge`;
- creates `Antigravity + DeepSeek.lnk` on the current user's desktop.

Use that desktop shortcut from then on. The model picker can switch between
Gemini, Claude, DeepSeek V4 Pro, and DeepSeek Flash without CC Switch.

## Manual start and verification

If the scheduled task is not running:

```powershell
Start-ScheduledTask -TaskName "Antigravity DeepSeek Bridge"
Invoke-RestMethod http://127.0.0.1:8198/health | ConvertTo-Json -Depth 5
```

A healthy response contains:

```json
{
  "ok": true,
  "upstream": "https://api.deepseek.com",
  "model_map": {
    "gemini-4-hydrogen-sonar": "deepseek-v4-pro",
    "gemini-4-carbon-disabled": "deepseek-flash"
  }
}
```

For a direct, non-UI smoke test:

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

## Troubleshooting

**Only native Gemini/Claude models appear**

Restart Antigravity through the generated shortcut, then check the bridge log
for `[catalog] ... added 2`.

**A DeepSeek model returns HTTP 400**

Check the bridge's truncated upstream error in `logs\bridge.stderr.log`. A
schema error usually means a new Antigravity tool schema needs another
normalization rule and a regression test.

`The reasoning_content in the thinking mode must be passed back to the API`
means a tool-enabled follow-up lost the prior model turn's reasoning. Version
`v0.1.1` fixes this by preserving exact `reasoning_content` through
`thoughtSignature`; update the installed binary before retrying the turn.

**Computer Use does not work reliably**

Select `DeepSeek Flash` (`deepseek-flash`) for Computer Use. DeepSeek documents
DeepSeek-V4.1-Flash-1214 and later as its Computer Use models; `DeepSeek V4 Pro`
is not recommended for Computer Use tasks.

**A picker entry returns the wrong model**

Check the `[cloud] ... model=...` line. Update `CATALOG_EXTRA` and `MODEL_MAP`
for the placeholder sent by the installed Antigravity build.

**The bridge stops**

The scheduled-task script restarts it every three seconds. Inspect
`logs\bridge.log` and `logs\bridge.stderr.log`.

## Security notes

- Keep `LISTEN` on `127.0.0.1`. The bridge is not an authentication service.
- Do not commit `deepseek.dpapi`, `.env`, logs, or copied request diagnostics.
- Leave `DEBUG` unset. Debug bodies can include prompts, tool schemas, and
  attachments.
- Native Google OAuth tokens stay on the passthrough route and are not used as
  DeepSeek credentials.
