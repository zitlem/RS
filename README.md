# RSD (remote shell desktop)

Attended remote support over a temporary Cloudflare tunnel. The person who needs help
pastes one line, sends you a link and a code, and types `y`. You help from a web browser.

> **Only run this for someone you know and trust.** Whoever you accept can do anything on
> your computer that you can. Nobody from Microsoft, Apple, a bank or a "support line" who
> contacted you first should ever ask you to run it.

| Their system | Commands | See the screen | Mouse and keyboard |
|---|---|---|---|
| Windows | PowerShell | yes | yes |
| Mac | bash | yes | yes |
| Linux with X11 | bash | yes | yes |
| Linux with Wayland | bash | not yet | not yet |

## Get help

**Windows:** open **PowerShell** and paste:

```powershell
irm https://github.com/zitlem/RSD/releases/latest/download/rsd.ps1 | iex
```

**Mac or Linux:** open **Terminal** and paste:

```sh
curl -fsSL https://github.com/zitlem/RSD/releases/latest/download/rsd.sh | bash
```

1. It says it is preparing your link, which can take a few minutes while the new name
   spreads. Then it shows a **link** and a **code** and copies them. Paste that into a message to your
   helper.
2. When it asks, type `y` to let them in.
3. Close the window to end access. It also ends by itself after 60 minutes. On Mac and Linux you can set another
   length, up to 240 minutes: end the line with `| bash -s -- -minutes 120`.
   For 30 more minutes while it runs, type `+` and press Enter, up to 4 hours in all. The
   window warns you 10 and 5 minutes before the end, and so does your helper's page.

On a Mac the first time, allow Terminal under **Screen & System Audio Recording** and
**Accessibility** in System Settings > Privacy & Security, then quit Terminal and paste the
line again.

Only if the helper needs to change system settings: open PowerShell as administrator, or
on Mac and Linux end the line with `| sudo bash`.

## Local mode, without Cloudflare

When you are on the same network, or you both use [Tailscale](https://tailscale.com), RSD can
be reached directly. The link is ready at once.

```powershell
$env:RSD_LAN=1; irm https://github.com/zitlem/RSD/releases/latest/download/rsd.ps1 | iex
```

```sh
curl -fsSL https://github.com/zitlem/RSD/releases/latest/download/rsd.sh | bash -s -- -lan
```

Local mode can also run with no time limit, until they close the window or you end the
session. On Windows add `$env:RSD_MINUTES=0;` to the front of the line; on Mac and Linux add
`-minutes 0` after `-lan`.

- A Tailscale address gets an `http://` link; Tailscale already encrypts the connection.
- A local network address gets an `https://` link with a certificate made for that run.
  A browser warns about it; before going on, compare the certificate's SHA-256 with the one
  in their window. `rsd connect` checks it itself, from the `#pin=` end of the link.
- Windows or macOS may ask them to let RSD accept connections. On Windows that usually
  needs an administrator.

## Help someone

### In a browser

Open the link, enter the code and wait for them to accept. There is nothing to install,
so a borrowed computer or a phone works. On one you do not trust, use a private window
and close it when you are done.

- **Screen** (Windows, Mac and X11 Linux): see and control their computer. Untick **Control** to only
  watch. Between a Mac and a PC keyboard, Command and Ctrl swap, so shortcuts feel the same.
- **Commands:** run one command at a time. The folder you change to is remembered;
  variables are not. Each has 90 seconds.
- **Files:** look through their folders, click a file to download it, or send files to
  the folder shown (up to 90 MB each). Nothing is written over.
- **Send text** types whatever you paste, such as a link or a password, where their cursor is.
- **Monitor** picks one screen when they have several.
- **+30 min** asks them for more time, up to 4 hours in all. **End** closes the session.

Closed the tab? Open the link and enter the same code. They are asked to let you in again,
and the earlier connection is closed.

On a phone the screen works as a touchpad:

| To do this | Do this |
|---|---|
| Move the pointer | Drag |
| Click | Tap |
| Right click | Long-press, or tap with two fingers |
| Drag something | Tap, then touch again and drag |
| Scroll | Drag with two fingers |
| Zoom | Pinch |

The bar below has the keyboard, Ctrl, Alt, Shift, Win and other keys, and a switch to
touching exactly where you mean.

### In a terminal

Download the program for your computer (`darwin` is Mac):

```sh
# Others: rsd-darwin-amd64, rsd-linux-amd64, rsd-linux-arm64, rsd-linux-arm
curl -fsSLo rsd https://github.com/zitlem/RSD/releases/latest/download/rsd-darwin-arm64
chmod +x rsd
./rsd connect <link> <code>
./rsd run "uname -a"
```

The terminal runs commands only.

On Windows, download `rsd-windows-amd64.exe` from the
[latest release](https://github.com/zitlem/RSD/releases/latest). Send PowerShell to
Windows and shell commands to Mac and Linux; `connect` says which.

`./rsd shell` gives a prompt that works much like SSH: type commands, and the folder you
change to is remembered. Variables are not, and nothing can ask you for input. `./rsd gui`
(or typing `gui` at that prompt) opens their screen, mouse and keyboard in a window of its
own, using Chrome or Edge, on the same session.

`./rsd get <their file>` takes a copy of a file, `./rsd put <your file>` sends one to their
Downloads folder and `./rsd end` finishes the session.

There is one helper at a time: the browser, the terminal or an AI assistant.

## Let an AI assistant help

Give the assistant the link and code. The link explains itself at `<link>/agent.md`, so an
assistant that can make web requests needs nothing installed.

For tools it can use directly, add `rsd mcp` (Model Context Protocol). With Claude Code:

```sh
claude mcp add rsd -- /full/path/to/rsd mcp
```

The person is not told whether a helper is an AI: they see the same question either way.
Watch what an assistant does: text on their screen could try to steer it.

## What it does and does not do

- Nothing runs, and the screen is not looked at, until the person accepts.
- Every command is shown in their window and saved to `rsd.log`, in `%LOCALAPPDATA%\RSD`
  on Windows and `~/.rsd` on Mac and Linux (`~/.rsd-root` with `sudo`).
- Every file sent or taken is shown in their window. What is typed and clicked on the
  screen is not logged.
- Commands cannot ask for typing, so `sudo` fails unless RSD was started with it.
- Windows blocks the screen and input on permission prompts and the lock screen, and
  input to programs running as administrator.
- On a Mac, the screen and control work only once Terminal is allowed them, and stay
  allowed for Terminal afterwards until you turn that off in System Settings.
- Installs no service and does not start with the system. A helper who was accepted can
  change the computer, including that.
- Downloads RSD from this repository's releases, and `cloudflared` from Cloudflare's
  GitHub releases if it is not installed.

## Build and release

The program is Go. Its dependencies are `purego`, which calls the macOS functions, `xgb`, which talks to X11, and
`golang.org/x/term`, for line editing. `go test ./...` tests it and `./build.sh` builds
every system into `dist/`, with `rsd.sh` and `rsd.ps1`, which the paste lines fetch from
the latest release. Pushing a tag such as `v1.0.0` makes GitHub Actions test on Windows,
Mac and Linux and publish the release, even if a test fails; the release notes then say so. To check that a downloaded binary was built from
this source:

```sh
gh attestation verify <file> --repo zitlem/RSD
```
