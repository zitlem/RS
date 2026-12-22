# RS (remote shell)

Attended remote support for a Windows, Mac or Linux computer over a temporary Cloudflare tunnel.

> **Only run this for someone you know and trust.** Whoever you accept can do anything on
> your computer that you can. Nobody from Microsoft, Apple, a bank or a "support line" who
> contacted you first should ever ask you to run it.

## Get help

**Windows:** open **PowerShell** and paste:

```powershell
irm https://github.com/zitlem/RS/releases/latest/download/rs.ps1 | iex
```

**Mac or Linux:** open **Terminal** and paste:

```sh
curl -fsSL https://github.com/zitlem/RS/releases/latest/download/rs.sh | bash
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
# Mac with Apple silicon. Others: rs-darwin-amd64, rs-linux-amd64, rs-linux-arm64, rs-linux-arm
curl -fsSLo rs https://github.com/zitlem/RS/releases/latest/download/rs-darwin-arm64
chmod +x rs
```

On Windows, download `rs-windows-amd64.exe` from the
[latest release](https://github.com/zitlem/RS/releases/latest). Then, with the link and
code they sent you:

```sh
./rs connect <link> <code>
./rs run "uname -a"
```

On a phone, the screen works as a touchpad: drag to move the pointer, tap to click,
long-press or two-finger tap to right click, tap then drag to drag, two fingers to scroll
and pinch to zoom. The bar below has the keyboard and special keys.

Send PowerShell to Windows and shell commands to Mac and Linux; `connect` says which.
Each command may run for up to 90 seconds. To transfer a file, use a command.

## Let an AI assistant help

`rs mcp` offers the helper's side to an AI assistant through the Model Context Protocol.
With Claude Code:

```sh
claude mcp add rs -- /full/path/to/rs mcp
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
- Every command is shown in their window and saved to `rs.log`, in `%LOCALAPPDATA%\RS`
  on Windows and `~/.rs` on Mac and Linux (`~/.rs-root` with `sudo`).
- Commands run in PowerShell on Windows and in bash on Mac and Linux. They cannot ask
  the person for typing, so `sudo` fails unless RS was started with it.
- Installs no service and does not start with the system. A helper who was accepted
  can change the computer, including that.
- Downloads RS from this repository's releases, and `cloudflared` from Cloudflare's
  GitHub releases if it is not installed.

## Build and release

The program is Go with no dependencies. `go test ./...` tests it and `./build.sh` builds
every system into `dist/`, with `rs.sh` and `rs.ps1`, which the paste lines fetch from
the latest release. Pushing a tag such as `v1.0.0` makes GitHub Actions test on
Windows, Mac and Linux and publish the release. To check that a downloaded binary was
built from this source:

```sh
gh attestation verify <file> --repo zitlem/RS
```
