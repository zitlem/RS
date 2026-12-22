"""The helper's side of RS.

    python3 helper.py connect <link> <code>
    python3 helper.py run "<command>" [timeout seconds]

Send PowerShell to Windows and shell commands to Mac and Linux. "connect" says which.
"""

import json
import os
import sys
import time
import urllib.error
import urllib.request

STATE = os.path.join(os.path.dirname(os.path.abspath(__file__)), ".session.json")


def call(url, body=None, token=""):
    headers = {"User-Agent": "rs-helper", "Content-Type": "application/json", "X-Support-Token": token}
    data = None if body is None else json.dumps(body).encode()
    with urllib.request.urlopen(urllib.request.Request(url, data=data, headers=headers), timeout=100) as reply:
        return json.load(reply)


def connect(url, code):
    request_id = call(url + "/connect", {"code": code})["request_id"]
    print("Waiting for them to accept...", flush=True)
    deadline = time.time() + 300
    while time.time() < deadline:
        try:
            reply = call(f"{url}/connect/{request_id}")
        except urllib.error.HTTPError as e:
            if e.code != 524:  # Cloudflare's "still waiting": the prompt is unanswered
                raise
            continue
        except TimeoutError:
            continue
        if reply["state"] == "accepted":
            fd = os.open(STATE, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
            with os.fdopen(fd, "w") as fh:
                json.dump({"url": url, "token": reply["token"]}, fh)
            print(f"Accepted. {reply['seconds_left']} seconds left.")
            print(f"Their system: {reply['system']}. Send {reply['shell']} commands.")
            return 0
        if reply["state"] == "denied":
            print("Refused.")
            return 1
        time.sleep(2)
    print("No answer within five minutes.")
    return 1


def run(command, timeout):
    with open(STATE) as fh:
        session = json.load(fh)
    reply = call(session["url"] + "/run", {"command": command, "timeout": timeout}, session["token"])
    sys.stdout.write(reply["stdout"])
    sys.stderr.write(reply["stderr"])
    return 124 if reply["timed_out"] else reply["exit_code"]


def main():
    try:
        if len(sys.argv) == 4 and sys.argv[1] == "connect":
            return connect(sys.argv[2].rstrip("/"), sys.argv[3])
        if len(sys.argv) in (3, 4) and sys.argv[1] == "run":
            return run(sys.argv[2], int(sys.argv[3]) if len(sys.argv) == 4 else 60)
    except urllib.error.HTTPError as e:
        print(f"HTTP {e.code}: {e.read()[:300].decode('utf-8', 'replace')}")
        return 1
    except urllib.error.URLError as e:
        print(f"Could not reach the PC: {e.reason}")
        return 1
    print(__doc__)
    return 2


if __name__ == "__main__":
    sys.exit(main())
