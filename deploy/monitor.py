#!/usr/bin/env python3
"""Local watchdog. The worker only reads the status and the configured private ID."""
from collections import Counter
import json
import os
from pathlib import Path
import re
import shutil
import ssl
import subprocess
import time
import urllib.request
from datetime import datetime
from zoneinfo import ZoneInfo

BASE = Path("/opt/scheduler-monitor")
PUBLIC = BASE / "public"
APP = Path("/opt/home-scheduler")
STATE = BASE / "state.json"
CLOUD = Path("/var/lib/scheduler-backup")
POLL = "Опрос Telegram"
ERRORS = "Ошибки приложения или бота за 5 мин"
REMINDERS = "Ошибки отправки напоминаний за 5 мин"
SUMMARY = "Сбой отправки сводки за час"

OPERATIONS = {
    "poll Telegram": POLL,
    "send reminder": "Отправка напоминания",
    "publish schedule": "Отправка сводки",
    "initialize Telegram commands": "Запуск бота",
    "Telegram command failed": "Выполнение команды",
    "reply to Telegram command": "Ответ на команду",
    "save poll time": "Запись времени опроса",
    "save Telegram offset": "Сохранение позиции опроса",
    "read Telegram offset": "Чтение позиции опроса",
    "heartbeat": "Запись статуса планировщика",
    "request failed": "Обработка запроса к календарю",
    "HTTP panic": "Внутренняя ошибка HTTP-обработчика",
    "server stopped": "Остановка сервера",
    "worker stopped": "Остановка планировщика",
    "load reminder chats": "Загрузка чатов для напоминаний",
    "load reminders": "Загрузка напоминаний",
    "claim reminder": "Регистрация напоминания",
    "finish reminder": "Запись результата отправки напоминания",
    "list Telegram chats": "Загрузка чатов",
    "invalid chat timezone": "Некорректный часовой пояс чата",
    "create daily publication": "Создание дневной сводки",
    "create weekly publication": "Создание недельной сводки",
    "recover stale publications": "Возобновление отправки сводок",
    "list due publications": "Загрузка сводок",
}


def reason(error):
    """Return a safe description and whether a poll can be retried. Never forward raw logs."""
    match = re.match(r"telegram API error (\d{3}):", error)
    if match:
        code = int(match[1])
        label = {
            400: "некорректный запрос", 401: "ошибка авторизации",
            403: "доступ запрещён", 404: "ресурс не найден",
            409: "конфликт получения обновлений", 429: "лимит запросов",
            500: "внутренняя ошибка", 502: "ошибка шлюза",
            503: "сервис недоступен", 504: "тайм-аут шлюза",
        }.get(code, "ошибка API")
        return f"Telegram {code} · {label}", code == 429 or 500 <= code < 600
    if error == "Telegram request failed":
        return "не удалось установить соединение с Telegram", True
    if error == "Telegram request timed out":
        return "истекло время ожидания ответа Telegram", True
    if error == "read Telegram response":
        return "не удалось прочитать ответ Telegram", True
    if error == "invalid Telegram response":
        return "некорректный ответ Telegram", False
    if error.startswith(("pq:", "sql:", "driver: bad connection")):
        return "ошибка обращения к PostgreSQL", False
    if error == "context deadline exceeded":
        return "истекло время ожидания", False
    return "подробности в журнале сервера", False


def describe(counts):
    return "\n".join(f"• {name} × {count}" for name, count in counts.most_common(5))


def check_logs(issues, details, lines):
    errors, polls, reminders = Counter(), Counter(), Counter()
    for component, fallback in (("app", "Календарь"), ("worker", "Планировщик")):
        logs = run("docker", "logs", "--since", "5m", "--tail", "500",
                   f"home-scheduler-{component}-1")
        for line in logs.splitlines():
            try:
                event = json.loads(line)
            except ValueError:
                continue
            if not isinstance(event, dict) or event.get("level") != "ERROR":
                continue
            msg = str(event.get("msg"))
            cause, transient = reason(str(event.get("error")))
            if msg == "poll Telegram":
                polls[cause] += 1
                # Persistent poll failures are covered by the independent /healthz check.
                if transient:
                    continue
            errors[f"{OPERATIONS.get(msg, fallback)} · {cause}"] += 1
            if msg == "send reminder":
                reminders[cause] += 1
    total = sum(errors.values())
    lines.append(f"Ошибки приложения и бота за 5 мин · {total}")
    if total >= 3:
        issues[ERRORS] = 1
        details[ERRORS] = describe(errors)
    if reminders:
        issues[REMINDERS] = 1
        details[REMINDERS] = describe(reminders)
    if polls:
        lines.append("Ошибки опроса Telegram за 5 мин\n" + describe(polls))
        details[POLL] = describe(polls)


def atomic(path, content, mode):
    tmp = path.with_suffix(".tmp")
    tmp.write_text(content)
    tmp.chmod(mode)
    tmp.replace(path)


def run(*args):
    return subprocess.check_output(args, timeout=6, text=True, stderr=subprocess.DEVNULL).strip()


def samples():
    fields = list(map(int, Path("/proc/stat").read_text().splitlines()[0].split()[1:9]))
    return sum(fields), fields[3] + fields[4]


def collect(state, ip):
    issues = {}
    details = {}
    lines = ["Календарь · " + datetime.now(ZoneInfo("Europe/Moscow")).strftime("%d.%m %H:%M МСК")]
    cpu = samples()
    before = state.get("cpu", cpu)
    if cpu[0] <= before[0]:
        before = cpu
        time.sleep(1)
        cpu = samples()
    state["cpu"] = cpu
    usage = 100 * (1 - (cpu[1] - before[1]) / max(cpu[0] - before[0], 1))
    mem = {s.split(":")[0]: int(s.split()[1]) for s in Path("/proc/meminfo").read_text().splitlines()}
    ram = 100 * (1 - mem["MemAvailable"] / mem["MemTotal"])
    disk = shutil.disk_usage("/")
    space = 100 * disk.used / disk.total
    for label, value, threshold in (("CPU", usage, 90), ("RAM", ram, 90), ("Диск", space, 85)):
        if value >= threshold:
            issues[label + " ≥ " + str(threshold) + "%"] = 5 if label != "Диск" else 2
    lines.append(f"CPU {usage:.0f}% · RAM {ram:.0f}% · Диск {space:.0f}%")
    lines.append(f"Свободно {disk.free / 2**30:.1f} ГБ")
    try:
        start = time.monotonic()
        payload = run("curl", "--max-time", "5", "--resolve", f"{ip}:443:127.0.0.1",
                      "-fsS", f"https://{ip}/healthz")
        status = json.loads(payload)
        lines.append(f"HTTPS · {1000*(time.monotonic()-start):.0f} мс")
        for field, name in (("ok", "API"), ("database", "PostgreSQL"),
                            ("worker", "Планировщик"), ("telegram", POLL)):
            if status.get(field) is not True:
                issues[name] = 2
        if POLL in issues:
            details[POLL] = "Нет подтверждения успешного опроса за последние 90 секунд"
    except Exception:
        issues["HTTPS или API"] = 2
    try:
        end = run("openssl", "x509", "-enddate", "-noout", "-in",
                  f"/etc/letsencrypt/live/{ip}/cert.pem").split("=", 1)[1]
        hours = (ssl.cert_time_to_seconds(end) - time.time()) / 3600
        lines.append(f"Сертификат · осталось {hours:.0f} ч")
        if hours < 36:
            issues["Сертификат истекает"] = 1
    except Exception:
        issues["Проверка сертификата"] = 2
    try:
        folder = Path(run("docker", "volume", "inspect", "home-scheduler_backups",
                          "--format", "{{.Mountpoint}}"))
        stamp = max(f.stat().st_mtime for f in folder.glob("home_scheduler_*.dump") if f.stat().st_size)
        age = (time.time() - stamp) / 3600
        lines.append(f"Копия базы · {age:.1f} ч назад")
        if age >= 25:
            issues["Копия старше 25 ч"] = 1
    except Exception:
        issues["Нет доступной копии"] = 2
    cloud = CLOUD
    if cloud.is_dir():
        for job, record, label, max_hours in (
            ("backup", "upload", "Яндекс Диск · шифрование", 25),
            ("verify", "verify", "Проверка восстановления", 7 * 24 + 2),
        ):
            try:
                marker = json.loads((cloud / (record + ".json")).read_text())
                age = (time.time() - marker["time"]) / 3600
                stamp = datetime.fromtimestamp(marker["time"], ZoneInfo("Europe/Moscow"))
                lines.append(f"{label} · {stamp:%d.%m %H:%M} МСК")
                if age > max_hours:
                    issues[label + " просрочено"] = 1
            except (OSError, KeyError, ValueError, TypeError):
                issues[label + " нет данных"] = 1
            if (cloud / (job + ".failed")).exists():
                issues[label + " ошибка"] = 1
            if subprocess.call(["systemctl", "is-active", "--quiet", f"scheduler-{job}.timer"],
                               timeout=4) != 0:
                issues[label + " таймер отключён"] = 2
    try:
        stats = run("docker", "ps", "--format", "{{.Names}} {{.Status}}").splitlines()
        for service in ("home-scheduler-backup-1", "scheduler-monitor-hub-1", "scheduler-monitor-agent-1"):
            if not any(row.startswith(service + " Up") and "unhealthy" not in row for row in stats):
                issues[service] = 2
        psql = ("docker", "exec", "home-scheduler-db-1", "psql", "-XAt", "-U", "scheduler",
                "-d", "home_scheduler", "-c")
        fresh = run(*psql,
                    "select (select count(*) from users),(select count(*) from families),"
                    "(select count(*) from entries where deleted_at is null),"
                    "(select count(*) from telegram_chats),"
                    "(select count(*) from publications where status='failed' and updated_at>now()-interval '1 hour')")
        users, families, notes, chats, failed = map(int, fresh.split("|"))
        lines.append(f"Пользователи {users} · семьи {families} · записи {notes} · чаты {chats}")
        if failed:
            issues[SUMMARY] = 1
            error = run(*psql, "select last_error from publications where status='failed' "
                        "and updated_at>now()-interval '1 hour' order by updated_at desc limit 1")
            details[SUMMARY] = "Последняя ошибка · " + reason(error)[0]
    except Exception:
        issues["Проверка Docker или PostgreSQL"] = 2
    try:
        check_logs(issues, details, lines)
    except Exception:
        issues["Чтение журналов"] = 2
    lines.insert(1, "⚠ " + ", ".join(sorted(issues)) if issues else "Все проверки пройдены")
    return issues, details, "\n".join(lines)


def transitions(state, issues):
    counts = state.get("counts", {})
    counts = {k: counts.get(k, 0) + 1 for k in issues}
    state["counts"] = counts
    sent = set(state.get("sent", []))
    active = {name for name, limit in issues.items() if counts[name] >= limit}
    return active - sent, sent - set(issues)


def notify(owner, text):
    token = (APP / "secrets/telegram_bot_token").read_text().strip()
    data = json.dumps({"chat_id": int(owner), "text": text, "protect_content": True}).encode()
    request = urllib.request.Request("https://api.telegram.org/bot" + token + "/sendMessage",
                                     data=data, headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(request, timeout=8) as response:
            return json.load(response).get("ok") is True
    except Exception:
        print("Telegram notification failed. Will retry.")
        return False


def main():
    os.umask(0o077)
    state = json.loads(STATE.read_text()) if STATE.exists() else {}
    issues, details, text = collect(state, os.environ["MONITOR_IP"])
    atomic(PUBLIC / "status", text, 0o644)
    owner = (PUBLIC / "owner").read_text().strip() if (PUBLIC / "owner").exists() else ""
    if state.get("owner") != owner:
        state.update(owner=owner, sent=[])
    added, cleared = transitions(state, issues)
    if owner.isascii() and owner.isdecimal() and int(owner) > 0 and (added or cleared):
        lines = ["Домашний календарь"]
        for name in sorted(added):
            lines.append("⚠ Сбой · " + name)
            if name in details:
                lines.append(details[name])
        if cleared:
            lines.append("✅ Восстановлено · " + ", ".join(sorted(cleared)))
        if notify(owner, "\n".join(lines)):
            state["sent"] = sorted((set(state["sent"]) | added) - cleared)
    atomic(STATE, json.dumps(state), 0o600)


if __name__ == "__main__":
    main()
