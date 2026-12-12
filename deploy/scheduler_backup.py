#!/usr/bin/env python3
"""Nightly encrypted offsite copies, isolated restore checks and disaster recovery."""
import argparse
import datetime as dt
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess as sp
import tempfile
import time
from zoneinfo import ZoneInfo

os.umask(0o077)
ROOT = Path("/var/lib/scheduler-backup")
CONF = Path("/etc/scheduler-backup/rclone.conf")
MOSCOW = ZoneInfo("Europe/Moscow")
DB = ["docker", "exec", "-i", "home-scheduler-db-1"]
DB_ARGS = ["-U", "scheduler", "-d", "home_scheduler"]
RESTORE = ["pg_restore", "--single-transaction", "--exit-on-error", "--no-owner", "--no-privileges"]
NAME = re.compile(r"scheduler_(\d{4}-\d\d-\d\d)\.dump")
CHECK = """select version,dirty from schema_migrations;
select count(*) as users from users;
select count(*) as families from families;
select count(*) as entries from entries;
select count(*) as chats from telegram_chats;
select count(*) as invalid_links from entries e left join families f on f.id=e.family_id where f.id is null;
do $$ begin
 if not exists (select 1 from schema_migrations where not dirty) or
 exists(select 1 from entries e left join families f on f.id=e.family_id where f.id is null)
 then raise exception 'Invalid schema or references'; end if;
end $$;"""


def output(*args):
    return sp.check_output(args, text=True).strip()


def remote(*args):
    return output("rclone", "--config", str(CONF), "--retries", "2",
                  "--contimeout", "15s", "--timeout", "60s", *args)


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as src:
        for chunk in iter(lambda: src.read(1048576), b""):
            h.update(chunk)
    return h.hexdigest()


def archives():
    names = remote("lsf", "encrypted:", "--files-only", "--max-depth", "1",
                   "--include", "scheduler_????-??-??.dump").splitlines()
    return sorted(name for name in names if NAME.fullmatch(name))


def download(name, target):
    remote("copyto", "encrypted:" + name, str(target), "--ignore-times")
    with target.open("rb") as stream:
        if stream.read(5) != b"PGDMP":
            raise RuntimeError("Not a decrypted PostgreSQL archive")


def test_restore(path):
    # No host volumes or networking, no access to the production database.
    script = """
    cat > /tmp/restore.dump
    initdb -D /tmp/check --locale=C --encoding=UTF8 --auth-local=trust --auth-host=reject >/dev/null
    pg_ctl -D /tmp/check -o "-k /tmp -c listen_addresses=" -w start >/dev/null
    pg_restore --single-transaction --exit-on-error --no-owner --no-privileges -h /tmp -d postgres /tmp/restore.dump
    psql -X -v ON_ERROR_STOP=1 -h /tmp -d postgres <<'SQL'
    """ + CHECK + """
SQL
    pg_ctl -D /tmp/check -m fast -w stop >/dev/null
    """
    with path.open("rb") as src:
        sp.run(["docker", "run", "--rm", "-i", "--network", "none", "--memory=384m",
                "--user", "postgres", "--entrypoint", "sh", "postgres:16-alpine",
                "-ec", script], stdin=src, check=True)


def mark(kind, **values):
    tmp = ROOT / (kind + ".tmp")
    tmp.write_text(json.dumps(dict(time=int(time.time()), **values)))
    tmp.replace(ROOT / (kind + ".json"))


def dump(name):
    folder = Path(output("docker", "volume", "inspect", "home-scheduler_backups",
                         "--format", "{{.Mountpoint}}"))
    date = NAME.fullmatch(name)[1].replace("-", "")
    path = folder / ("home_scheduler_" + date + "_msk.dump")
    if not path.exists():
        temp = path.with_suffix(".partial")
        with temp.open("wb") as target:
            sp.run(DB + ["pg_dump", "-Fc"] + DB_ARGS, stdout=target, check=True)
            target.flush()
            os.fsync(target.fileno())
        with temp.open("rb") as src:
            sp.run(DB + ["pg_restore", "--exit-on-error", "--file=/dev/null"], stdin=src, check=True)
        temp.replace(path)
    return path


def backup(today):
    name = f"scheduler_{today}.dump"
    path = dump(name)
    checksum = digest(path)
    existing = archives()
    with tempfile.TemporaryDirectory(dir=ROOT) as folder:
        result = Path(folder) / name
        if name not in existing:
            remote("copyto", str(path), "encrypted:" + name, "--immutable")
        download(name, result)
        if digest(result) != checksum:
            raise RuntimeError("Remote copy differs. Existing object preserved.")
        mark("upload", name=name, sha256=checksum)
        print("Encrypted round trip and SHA-256 OK", name, flush=True)
        if not (ROOT / "verify.json").exists():
            test_restore(result)
            mark("verify", name=name)
    # Delete only this job's dated objects, never unrelated files or the last good copy.
    for old in existing:
        if dt.date.fromisoformat(NAME.fullmatch(old)[1]) <= today - dt.timedelta(days=30):
            remote("deletefile", "encrypted:" + old)


def recover(name, restore):
    with tempfile.TemporaryDirectory(dir=ROOT) as folder:
        path = Path(folder) / name
        download(name, path)
        record = ROOT / "upload.json"
        if record.exists():
            last = json.loads(record.read_text())
            if last["name"] == name and digest(path) != last["sha256"]:
                raise RuntimeError("Checksum mismatch")
        test_restore(path)
        if not restore:
            if not record.exists() or last["name"] == name:
                mark("verify", name=name)
            print("Isolated restore OK", name)
            return
        objects = output(*DB, "psql", "-XAt", "-v", "ON_ERROR_STOP=1", *DB_ARGS, "-c",
                         "select count(*) from pg_class where relnamespace='public'::regnamespace")
        if objects != "0":
            raise RuntimeError("Target not empty. Refusing to overwrite.")
        if any(c in output("docker", "ps", "--format", "{{.Names}}").splitlines()
               for c in ("home-scheduler-app-1", "home-scheduler-worker-1", "home-scheduler-backup-1")):
            raise RuntimeError("Start only the empty database for recovery")
        with path.open("rb") as src:
            sp.run(DB + RESTORE + DB_ARGS, stdin=src, check=True)
        sp.run(DB + ["psql", "-X", "-v", "ON_ERROR_STOP=1"] + DB_ARGS, input=CHECK, text=True, check=True)
        print("Restored", name)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("action", choices=["backup", "verify", "restore"])
    parser.add_argument("date", nargs="?", type=dt.date.fromisoformat)
    args = parser.parse_args()
    if args.action == "restore" and args.date is None:
        parser.error("restore requires YYYY-MM-DD")
    if args.action == "backup" and args.date:
        parser.error("backup always uses the current date")
    ROOT.mkdir(mode=0o700, exist_ok=True)
    with open("/run/scheduler-backup.lock", "w") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        if args.action == "backup":
            backup(dt.datetime.now(MOSCOW).date())
        else:
            name = f"scheduler_{args.date}.dump" if args.date else archives()[-1]
            recover(name, args.action == "restore")


if __name__ == "__main__":
    main()
