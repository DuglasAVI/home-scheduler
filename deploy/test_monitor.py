import json
import os
from pathlib import Path
import tempfile
import time
from types import SimpleNamespace
import unittest
from unittest.mock import patch

import monitor


def event(message, error):
    return json.dumps({"level": "ERROR", "msg": message, "error": error})


class AlertTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        (self.root / "owner").write_text("123")
        (self.root / "home_scheduler_test.dump").write_bytes(b"test")
        self.telegram = True
        self.logs = []
        self.failed = 0
        self.last_error = ""
        self.sent = []
        read_text = Path.read_text

        def read(path, *args, **kwargs):
            if path == Path("/proc/meminfo"):
                return "MemAvailable: 80 kB\nMemTotal: 100 kB"
            return read_text(path, *args, **kwargs)

        for mock in (
            patch.object(Path, "read_text", read),
            patch.object(monitor.shutil, "disk_usage", return_value=SimpleNamespace(used=1, total=3, free=2)),
            patch.object(monitor, "STATE", self.root / "state.json"),
            patch.object(monitor, "CLOUD", self.root / "cloud"),
            patch.object(monitor, "PUBLIC", self.root),
            patch.object(monitor, "run", self.run_command),
            patch.object(monitor, "samples", side_effect=[(n*100, n*90) for n in range(1, 30)]),
            patch.object(monitor.time, "sleep"),
            patch.object(monitor, "notify", side_effect=self.notify),
            patch.dict(os.environ, {"MONITOR_IP": "127.0.0.1"}),
        ):
            mock.start()
            self.addCleanup(mock.stop)

    def notify(self, owner, text):
        self.assertEqual(owner, "123")
        self.sent.append(text)
        return True

    def run_command(self, *args):
        if args[0] == "curl":
            return json.dumps(dict(ok=True, worker=True, database=True, telegram=self.telegram))
        if args[0] == "openssl":
            return "notAfter=" + time.strftime("%b %d %H:%M:%S %Y GMT", time.gmtime(time.time()+604800))
        if args[1] == "volume":
            return str(self.root)
        if args[1] == "ps":
            return "\n".join(name + " Up" for name in (
                "home-scheduler-backup-1", "scheduler-monitor-hub-1", "scheduler-monitor-agent-1"))
        if args[1] == "exec":
            if "last_error" in args[-1]:
                return self.last_error
            return f"1|1|1|1|{self.failed}"
        if args[1] == "logs":
            return "\n".join(self.logs) if "worker" in args[-1] else ""
        raise AssertionError(args)

    def test_short_poll_interruption_then_sustained_failure(self):
        self.logs = [event("poll Telegram", msg) for msg in (
            "telegram API error 429: Too Many Requests: retry after 5",
            "telegram API error 502: Bad Gateway", "Telegram request failed", "Telegram request failed")]
        self.telegram = False
        monitor.main()
        self.telegram = True
        monitor.main()
        self.assertEqual(self.sent, [])
        self.assertIn("429", (self.root / "status").read_text())
        self.telegram = False
        monitor.main()
        self.assertEqual(self.sent, [])
        monitor.main()
        self.assertEqual(len(self.sent), 1)
        for detail in ("Опрос Telegram", "429", "502", "соединение"):
            self.assertIn(detail, self.sent[0])
        self.logs = [event("poll Telegram", "telegram API error 503: unavailable")]
        monitor.main()
        self.assertEqual(len(self.sent), 1)
        self.telegram = True
        monitor.main()
        self.assertEqual(len(self.sent), 2)
        self.assertIn("Восстановлено · Опрос Telegram", self.sent[-1])

    def test_reminder_and_other_errors_are_actionable_and_private(self):
        self.logs = [event("send reminder", "telegram API error 403: SECRET")]
        monitor.main()
        self.assertEqual(len(self.sent), 1)
        self.assertIn("403", self.sent[0])
        self.assertIn("напоминани", self.sent[0])
        self.logs += [event("Telegram command failed", "pq: SECRET"),
                      event("poll Telegram", "telegram API error 401: SECRET")]
        monitor.main()
        self.assertEqual(len(self.sent), 2)
        self.assertIn("401", self.sent[1])
        self.assertIn("PostgreSQL", self.sent[1])
        self.assertNotIn("SECRET", "".join(self.sent) + (self.root / "status").read_text())

    def test_failed_summary_outlives_log_window(self):
        self.failed = 1
        self.last_error = "telegram API error 403: SECRET"
        monitor.main()
        self.assertIn("403", self.sent[0])
        self.assertNotIn("SECRET", self.sent[0])

    def test_only_transient_poll_errors_are_exempt(self):
        self.logs = [event("poll Telegram", "Telegram request timed out")] * 3
        self.logs += [event("Telegram command failed", "telegram API error 502: SECRET")] * 2
        monitor.main()
        self.assertEqual(self.sent, [])
        self.logs.append(event("Telegram command failed", "telegram API error 502: SECRET"))
        monitor.main()
        self.assertEqual(len(self.sent), 1)
        self.assertIn("Выполнение команды · Telegram 502 · ошибка шлюза × 3", self.sent[0])
        self.assertNotIn("SECRET", self.sent[0])

    def test_no_logs_during_stalled_poll(self):
        self.telegram = False
        monitor.main()
        monitor.main()
        self.assertIn("90 секунд", self.sent[0])
