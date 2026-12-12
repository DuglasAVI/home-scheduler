#!/usr/bin/python3
"""Read only sshd login events from journald. Independent of SSH and PAM."""
from datetime import datetime
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import urllib.request
import time
from zoneinfo import ZoneInfo

CREDENTIALS = Path(os.environ["CREDENTIALS_DIRECTORY"])


def atomic(path, data, mode):
    tmp = path.with_suffix(".tmp")
    tmp.write_text(data)
    tmp.chmod(mode)
    tmp.replace(path)


def notify(owner, text):
    token = (CREDENTIALS / "token").read_text().strip()
    try:
        data = json.dumps({"chat_id": int(owner), "text": text, "protect_content": True}).encode()
        request = urllib.request.Request("https://api.telegram.org/bot" + token + "/sendMessage",
                                         data=data, headers={"Content-Type": "application/json"})
        with urllib.request.urlopen(request, timeout=8) as response:
            return json.load(response).get("ok") is True
    except Exception:
        return False



STATE = Path("/var/lib/scheduler-ssh-alert/cursor.json")
OWNER = CREDENTIALS / "owner"
EVENT = re.compile(r"Accepted ([a-z0-9_/-]+) for ([\w.@-]{1,128}) from ([0-9a-fA-F.:]+) port \d+ ", re.ASCII)


def parse(entry):
    if entry.get("_COMM") not in {"sshd", "sshd-session", "sshd-auth"} or entry.get("_UID") != "0":
        return None
    match = EVENT.match(entry.get("MESSAGE", ""))
    if not match:
        return None
    method, user, addr = match.groups()
    stamp = datetime.fromtimestamp(int(entry["__REALTIME_TIMESTAMP"]) / 1e6,
                                   ZoneInfo("Europe/Moscow"))
    return f"{stamp:%d.%m.%Y %H:%M:%S} МСК · {user} · {ipaddress.ip_address(addr)} · {method}"


def main():
    owner = OWNER.read_text().strip()
    if not owner.isascii() or not owner.isdecimal() or int(owner) <= 0:
        raise SystemExit("Private operator missing")
    if not STATE.exists():
        atomic(STATE, json.dumps({"time": time.time_ns() // 1000}), 0o600)
        return
    state = json.loads(STATE.read_text())
    cmd = ["journalctl", "--no-pager", "-q", "-u", "ssh.service", "-o", "json",
           "--since=@" + str(state["time"] // 1000000), "--grep=^Accepted "]
    result = subprocess.run(cmd, capture_output=True, timeout=10, text=True)
    if result.returncode not in (0, 1) or result.stderr.strip():
        raise SystemExit("Unable to read SSH journal")
    rows = []
    for line in result.stdout.splitlines():
        item = json.loads(line)
        us = int(item["__REALTIME_TIMESTAMP"])
        if us <= state["time"]:
            continue
        text = parse(item)
        if text:
            rows.append((us, text))
    for pos in range(0, len(rows), 8):
        batch = rows[pos:pos+8]
        if not notify(owner, "🔐 SSH · успешный вход на VPS календаря\n" +
                      "\n".join(text for _, text in batch)):
            raise SystemExit("Retry pending")
        atomic(STATE, json.dumps({"time": batch[-1][0]}), 0o600)


if __name__ == "__main__":
    os.umask(0o077)
    main()
