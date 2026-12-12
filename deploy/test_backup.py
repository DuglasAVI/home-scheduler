import datetime as dt
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import scheduler_backup as job


class SafetyTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.path = self.root / "sample"
        self.path.write_bytes(b"example")
        for key in ["ROOT", "download", "test_restore", "output", "dump", "remote", "archives"]:
            mock = patch.object(job, key, self.root) if key == "ROOT" else patch.object(job, key)
            mock.start()
            self.addCleanup(mock.stop)
        job.dump.return_value = self.path
        job.download.side_effect = lambda name, path: path.write_bytes(b"example")

    def test_refuse_nonempty_or_running(self):
        with patch.object(job.sp, "run") as run:
            for replies, message in [(["8"], "not empty"), (["0", "home-scheduler-app-1"], "only the empty")]:
                job.output.side_effect = replies
                with self.assertRaisesRegex(RuntimeError, message):
                    job.recover("scheduler_2026-12-12.dump", True)
            run.assert_not_called()

    def test_no_cleanup_on_bad_checksum(self):
        job.archives.return_value = ["scheduler_2025-01-01.dump"]
        job.download.side_effect = lambda name, path: path.write_bytes(b"changed")
        with self.assertRaisesRegex(RuntimeError, "differs"):
            job.backup(dt.date(2026, 12, 12))
        self.assertEqual([call.args[0] for call in job.remote.call_args_list], ["copyto"])
        self.assertFalse((self.root / "upload.json").exists())

    def test_retention_and_repeat(self):
        job.archives.return_value = ["scheduler_2026-11-12.dump", "scheduler_2026-11-13.dump",
                                     "scheduler_2026-12-12.dump"]
        job.backup(dt.date(2026, 12, 12))
        job.remote.assert_called_once_with("deletefile", "encrypted:scheduler_2026-11-12.dump")
        job.test_restore.assert_called_once()


if __name__ == "__main__":
    unittest.main()
