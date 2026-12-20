# RS (remote shell)

Attended remote support for a Windows PC over a temporary Cloudflare tunnel.

> **Only run this for someone you know and trust.** Whoever you accept can do anything on
> your PC that you can. Nobody from Microsoft, a bank or a "support line" who contacted
> you first should ever ask you to run it.

## Get help

Open **PowerShell** and paste:

```powershell
irm https://raw.githubusercontent.com/zitlem/RS/main/rs.ps1 | iex
```

1. It shows a **link** and a **code**. Send both to your helper.
2. When it asks, type `y` to let them in.
3. Close the window to end access. It also ends by itself after 60 minutes.

Open PowerShell as administrator only if the helper needs to change system settings.

## Help someone

With `helper.py` (Python 3, no packages needed):

```sh
python3 helper.py connect <link> <code>
python3 helper.py run "Get-ComputerInfo | Select-Object OsName"
```

Each command may run for up to 90 seconds. To transfer a file, use a command.

## What it does and does not do

- Nothing runs until the person at the PC accepts.
- Every command is shown in their window and saved to `rs.log`
  (`%LOCALAPPDATA%\RS` when pasted from the link).
- Installs no service and does not start with Windows. A helper who was accepted
  can change the PC, including that.
- Downloads `cloudflared` from Cloudflare's GitHub releases if it is not installed.
