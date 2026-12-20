# Attended remote support: a temporary link, a one-time code, and an Accept prompt.
# Nothing can be run until the person at this PC types y. Every command is shown in
# this window and saved to rs.log. Closing the window ends the access.
# Installs no service and does not start with Windows. Keep this file plain ASCII.

param([int]$Minutes = 60)

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$Minutes = [Math]::Max(1, [Math]::Min($Minutes, 240))
# Run from a file, keep the log and cloudflared beside it. Pasted as a link there is no file.
$here = if ($PSCommandPath) { Split-Path -Parent $PSCommandPath } else { Join-Path $env:LOCALAPPDATA 'RS' }
New-Item -ItemType Directory -Force -Path $here | Out-Null
$logFile = Join-Path $here 'rs.log'

function Log([string]$text) {
    # Control characters are removed so nothing sent from outside can hide what is on screen.
    $line = (Get-Date -Format 'HH:mm:ss') + '  ' + ($text -replace '[\x00-\x08\x0B-\x1F\x7F-\x9F]', '?')
    Write-Host $line
    Add-Content -Path $logFile -Value $line -Encoding UTF8
}

function New-Secret([int]$bytes) {
    $b = New-Object byte[] $bytes
    [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b)
    return ($b | ForEach-Object { $_.ToString('x2') }) -join ''
}

function Send-Reply($context, [int]$status, $body) {
    try {
        $data = [Text.Encoding]::UTF8.GetBytes((ConvertTo-Json $body -Compress))
        $context.Response.StatusCode = $status
        $context.Response.ContentType = 'application/json'
        $context.Response.ContentLength64 = $data.Length
        $context.Response.OutputStream.Write($data, 0, $data.Length)
        $context.Response.Close()
    } catch { Log "Could not send a reply: $($_.Exception.Message)" }
}

function Read-Output([string]$path) {
    # A program left running by a command may still hold the file, so share it.
    $stream = [IO.File]::Open($path, 'Open', 'Read', 'ReadWrite')
    try {
        $reader = New-Object IO.StreamReader($stream, [Text.Encoding]::UTF8)
        $text = $reader.ReadToEnd()
    } finally { $stream.Close() }
    if ($text.Length -gt 200000) { $text = $text.Substring(0, 200000) }
    return $text
}

function Invoke-Helper([string]$command, [int]$seconds) {
    $script = "`$ProgressPreference='SilentlyContinue';[Console]::OutputEncoding=[Text.Encoding]::UTF8`n" + $command
    $encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($script))
    $out = [IO.Path]::GetTempFileName()
    $err = [IO.Path]::GetTempFileName()
    $p = Start-Process powershell.exe -NoNewWindow -PassThru -RedirectStandardOutput $out -RedirectStandardError $err `
        -ArgumentList '-NoProfile', '-NonInteractive', '-OutputFormat', 'Text', '-EncodedCommand', $encoded
    $null = $p.Handle  # without this, ExitCode is empty in Windows PowerShell
    $timedOut = -not $p.WaitForExit($seconds * 1000)
    if ($timedOut) { & taskkill.exe /T /F /PID $p.Id | Out-Null; $p.WaitForExit(5000) | Out-Null }
    $result = @{ exit_code = $(if ($timedOut) { 1 } else { $p.ExitCode }); timed_out = $timedOut
                 stdout = [string](Read-Output $out); stderr = [string](Read-Output $err) }
    Remove-Item $out, $err -ErrorAction SilentlyContinue  # our own temp files
    return $result
}

# --- cloudflared ------------------------------------------------------------
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$cloudflared = Join-Path $here 'cloudflared.exe'
$installed = Get-Command cloudflared.exe -ErrorAction SilentlyContinue
if ($installed) { $cloudflared = $installed.Source }
if (-not (Test-Path $cloudflared)) {
    Write-Host 'Downloading cloudflared from Cloudflare''s GitHub releases...'
    Invoke-WebRequest -UseBasicParsing -OutFile "$cloudflared.part" `
        -Uri 'https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-amd64.exe'
    Move-Item -Force "$cloudflared.part" $cloudflared
}

# --- local server and tunnel ------------------------------------------------
$probe = New-Object Net.Sockets.TcpListener([Net.IPAddress]::Loopback, 0)
$probe.Start(); $port = $probe.LocalEndpoint.Port; $probe.Stop()
$listener = New-Object Net.HttpListener
$listener.Prefixes.Add("http://localhost:$port/")
$listener.Start()

$tunnelLog = [IO.Path]::GetTempFileName()
$tunnelOut = [IO.Path]::GetTempFileName()
$tunnel = Start-Process $cloudflared -NoNewWindow -PassThru -RedirectStandardError $tunnelLog -RedirectStandardOutput $tunnelOut `
    -ArgumentList 'tunnel', '--no-autoupdate', '--url', "http://localhost:$port", '--http-host-header', "localhost:$port"

try {
    $url = $null
    for ($i = 0; $i -lt 40 -and -not $url; $i++) {
        Start-Sleep -Seconds 1
        $m = [regex]::Matches((Read-Output $tunnelLog), 'https://[a-z0-9-]+\.trycloudflare\.com') |
            Where-Object { $_.Value -notlike '*api.trycloudflare*' } | Select-Object -First 1
        if ($m) { $url = $m.Value }
    }
    if (-not $url) { throw 'Cloudflare did not give a link. Check the internet connection and try again.' }

    $alphabet = 'ABCDEFGHJKMNPQRSTUVWXYZ23456789'
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    $one = New-Object byte[] 1
    $code = ''
    while ($code.Length -lt 8) {
        $rng.GetBytes($one)
        if ($one[0] -lt 248) { $code += $alphabet[$one[0] % 31] }  # 248 = 8 * 31, so no bias
    }

    Write-Host ''
    Write-Host '=== RS remote shell ==='
    Write-Host 'If you accept a helper, they can do anything on this PC that you can.'
    Write-Host 'Only give the link and code to someone you trust. Close this window to stop.'
    Write-Host ''
    Write-Host "  Link: $url"
    Write-Host "  Log:  $logFile"
    Write-Host "  Code: $($code.Substring(0,4))-$($code.Substring(4))"
    Write-Host "  Ends in $Minutes minutes."
    Write-Host ''
    Log 'Waiting for the helper'

    $deadline = (Get-Date).AddMinutes($Minutes)
    $wrong = 0; $state = 'idle'; $requestId = ''; $token = ''
    $pending = $listener.GetContextAsync()

    while ((Get-Date) -lt $deadline) {
        if ($tunnel.HasExited) { throw 'The Cloudflare tunnel stopped.' }
        if (-not $pending.Wait(500)) { continue }
        $context = $pending.Result
        $pending = $listener.GetContextAsync()
        try {
            $request = $context.Request
            $path = $request.Url.AbsolutePath
            $body = $null
            if ($request.HttpMethod -eq 'POST') {
                if ($request.ContentLength64 -gt 100000) { Send-Reply $context 413 @{ error = 'too large' }; continue }
                $reader = New-Object IO.StreamReader($request.InputStream, [Text.Encoding]::UTF8)
                $body = $reader.ReadToEnd() | ConvertFrom-Json
            }

            if ($request.HttpMethod -eq 'POST' -and $path -eq '/connect') {
                $given = ([string]$body.code).ToUpper() -replace '[^A-Z0-9]', ''
                if ($wrong -ge 10) { Send-Reply $context 429 @{ error = 'too many wrong codes; restart the tool' } }
                elseif ($given -cne $code) { $wrong++; Send-Reply $context 403 @{ error = 'wrong code' } }
                elseif ($state -eq 'accepted') { Send-Reply $context 409 @{ error = 'someone is already connected' } }
                else {
                    $requestId = New-Secret 16
                    Send-Reply $context 200 @{ request_id = $requestId }
                    $answer = Read-Host "`nSomeone entered your code. Let them control this PC? (y/n)"
                    if ($answer -match '^\s*(y|yes)\s*$' -and (Get-Date) -lt $deadline) {
                        $state = 'accepted'; $token = New-Secret 32; Log 'Helper ACCEPTED'
                    } else { $state = 'denied'; Log 'Helper refused' }
                }
            }
            elseif ($requestId -and $path -eq "/connect/$requestId") {
                # The request id is secret and known only to whoever sent the right code.
                if ($state -eq 'accepted') {
                    Send-Reply $context 200 @{ state = $state; token = $token
                        seconds_left = [int]($deadline - (Get-Date)).TotalSeconds }
                } else { Send-Reply $context 200 @{ state = $state } }
            }
            elseif ($request.HttpMethod -eq 'POST' -and $path -eq '/run') {
                if ($state -ne 'accepted' -or $request.Headers['X-Support-Token'] -cne $token) {
                    Send-Reply $context 403 @{ error = 'not allowed' }; continue
                }
                $command = [string]$body.command
                $seconds = 60
                if ($body.timeout) { $seconds = [int]$body.timeout }
                $left = [int]($deadline - (Get-Date)).TotalSeconds
                $seconds = [Math]::Max(1, [Math]::Min([Math]::Min($seconds, 90), $left))  # Cloudflare gives up near 100 s
                Log "COMMAND: $command"
                $result = Invoke-Helper $command $seconds
                Log "  finished, exit code $($result.exit_code)"
                Send-Reply $context 200 $result
            }
            else { Send-Reply $context 404 @{ error = 'not found' } }
        } catch {
            Log "Error: $($_.Exception.Message)"
            Send-Reply $context 500 @{ error = $_.Exception.Message }
        }
    }
    Log 'Time limit reached'
}
finally {
    if (-not $tunnel.HasExited) { $tunnel.Kill() }
    $listener.Stop()
    Log 'Access ended'
}
