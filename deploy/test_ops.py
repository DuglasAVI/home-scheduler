import os
from pathlib import Path
import runpy
import unittest
from unittest.mock import patch

HERE = Path(__file__).parent
metrics = runpy.run_path(str(HERE / "docker-metrics.py"))["metrics"]
with patch.dict(os.environ, {"CREDENTIALS_DIRECTORY": "/nonexistent"}):
    parse = runpy.run_path(str(HERE / "ssh-alert.py"))["parse"]


class OpsTests(unittest.TestCase):
    def test_stats_only(self):
        cid = "a" * 64
        self.assertEqual(metrics("/v1.52/containers/json?all=1"), "/containers/json")
        self.assertEqual(metrics("/containers/" + cid + "/stats?stream=true"),
                         "/containers/" + cid + "/stats?stream=false&one-shot=true")
        for path in ("/info", "/events", "/images/json", "/volumes", "/secrets",
                     "/containers/" + cid + "/json", "/containers/" + cid + "/logs",
                     "/containers/" + cid + "/archive", "/containers/json/../json"):
            self.assertIsNone(metrics(path))

    def test_login(self):
        login = {"_COMM": "sshd", "_UID": "0", "__REALTIME_TIMESTAMP": "1700000000000000",
                 "MESSAGE": "Accepted publickey for root from 2001:db8::1 port 50000 ssh2: ED25519 SHA256:sample"}
        self.assertIn("root · 2001:db8::1 · publickey", parse(login))
        self.assertNotIn("SHA256", parse(login))
        for change in ({"_COMM": "logger"}, {"_UID": "1000"},
                       {"MESSAGE": login["MESSAGE"].replace("Accepted", "Failed")}):
            self.assertIsNone(parse({**login, **change}))


if __name__ == "__main__":
    unittest.main()
