# RSD (remote shell desktop)

Attended remote support for a Windows, Mac or Linux computer over a temporary Cloudflare tunnel.

> **Only run this for someone you know and trust.** Whoever you accept can do anything on
> your computer that you can. Nobody from Microsoft, Apple, a bank or a "support line" who
> contacted you first should ever ask you to run it.

## Get help

**Windows:** open **PowerShell** and paste:

```powershell
irm https://github.com/zitlem/RSD/releases/latest/download/rsd.ps1 | iex
```

**Mac or Linux:** open **Terminal** and paste:

```sh
curl -fsSL https://github.com/zitlem/RSD/releases/latest/download/rsd.sh | bash
```

1. It shows a **link** and a **code**. Send both to your helper.
2. When it asks, type `y` to let them in.
3. Close the window to end access. It also ends by itself after 60 minutes.

Only if the helper needs to change system settings: open PowerShell as administrator, or
on Mac and Linux end the line with `| sudo bash`.

## Help someone

Open the link they sent in any browser, enter the code, and type commands once they
accept. On Windows you can also see their screen and use their mouse and keyboard
(Mac and Linux are commands only so far). Nothing to install, so it works from a borrowed computer. On one you don't
trust, use a private window and close it when you're done.

Or use a terminal. The same program is the helper's side. Download the one for your computer:

```sh
# Mac with Apple silicon. Others: rsd-darwin-amd64, rsd-linux-amd64, rsd-linux-arm64, rsd-linux-arm
curl -fsSLo rsd https://github.com/zitlem/RSD/releases/latest/download/rsd-darwin-arm64
chmod +x rsd
```

On Windows, download `rsd-windows-amd64.exe` from the
[latest release](https://github.com/zitlem/RSD/releases/latest). Then, with the link and
code they sent you:

```sh
./rsd connect <link> <code>
./rsd run "uname -a"
```

On a phone, the screen works as a touchpad: drag to move the pointer, tap to click,
long-press or two-finger tap to right click, tap then drag to drag, two fingers to scroll
and pinch to zoom. The bar below has the keyboard and special keys.

Send PowerShell to Windows and shell commands to Mac and Linux; `connect` says which.
Each command may run for up to 90 seconds. To transfer a file, use a command.

## Let an AI assistant help

`rsd mcp` offers the helper's side to an AI assistant through the Model Context Protocol.
With Claude Code:

```sh
claude mcp add rsd -- /full/path/to/rsd mcp
```

Then give the assistant the link and code. It can run commands, and on Windows see the
screen and use the mouse and keyboard. The person is told an AI assistant is asking (a
label sent by the helper's program, not proof), and its clicks and keys show in their
window. Watch what it does: text on their screen could try to steer it.

## What it does and does not do

- Nothing runs until the person at the computer accepts.
- On Windows an accepted helper can see the screen and use the mouse and keyboard. Their
  window says so before they accept. Clicks and typing are not logged. Windows blocks
  them on permission prompts, the lock screen and programs running as administrator.
- Every command is shown in their window and saved to `rsd.log`, in `%LOCALAPPDATA%\RSD`
  on Windows and `~/.rsd` on Mac and Linux (`~/.rsd-root` with `sudo`).
- Commands run in PowerShell on Windows and in bash on Mac and Linux. They cannot ask
  the person for typing, so `sudo` fails unless RSD was started with it.
- Installs no service and does not start with the system. A helper who was accepted
  can change the computer, including that.
- Downloads RSD from this repository's releases, and `cloudflared` from Cloudflare's
  GitHub releases if it is not installed.

## Build and release

The program is Go with no dependencies. `go test ./...` tests it and `./build.sh` builds
every system into `dist/`, with `rsd.sh` and `rsd.ps1`, which the paste lines fetch from
the latest release. Pushing a tag such as `v1.0.0` makes GitHub Actions test on
Windows, Mac and Linux and publish the release. To check that a downloaded binary was
built from this source:

```sh
gh attestation verify <file> --repo zitlem/RSD
```
