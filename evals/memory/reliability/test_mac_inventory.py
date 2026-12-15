"""The macOS inventory observes the same owners, including detached helpers."""

import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time
from types import SimpleNamespace
import unittest
from unittest.mock import patch

import mac_inventory as mac
from meter import ex


class ProcessIdentity(unittest.TestCase):
    def test_partial_or_ambiguous_tables_are_not_an_empty_process_list(self):
        rows = [[0, 0, 0, 5, 7], [10, 1, 10, 9, 0], [11, 10, 11, 10, 15]]

        def parse(data, count=3):
            return mac.parse(json.dumps(dict(pid=11, count=count, rows=data)), 10)

        result = parse(rows)
        self.assertEqual(
            result[11], dict(pid=11, parent=10, group=11, birth="10.000015")
        )
        for data in (
            rows[:-1],
            [*rows[:2], rows[1]],
            rows[1:],
            [rows[0], rows[2]],
            [rows[0], rows[1], [11, 1, 11, 10, 15]],
            *[
                [*rows[:2], last]
                for last in (
                    [False, 0, 0, 5, 7],
                    [11, 10, 11, 0, 0],
                    [11, 10, 11, 3, 1000000],
                    [11, 10, -1, 9, 6],
                    [11, 10, 11, 10],
                )
            ],
        ):
            with self.subTest(data=data), self.assertRaises(ValueError):
                parse(data, len(data))
        with self.assertRaisesRegex(ValueError, "truncated"):
            parse(rows, 4)


@unittest.skipUnless(sys.platform == "darwin", "uses the Darwin kernel table")
class KernelTable(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        work = tempfile.TemporaryDirectory()
        cls.addClassCleanup(work.cleanup)
        cls.helper = Path(work.name) / "collector"
        subprocess.run(
            ["go", "build", "-trimpath", "-buildvcs=false", "-o", cls.helper, "."],
            cwd=mac.SOURCE.parent,
            check=True,
        )
        cls.digest = ex.protocol.file_digest(cls.helper)

    def setUp(self):
        work = tempfile.TemporaryDirectory()
        self.addCleanup(work.cleanup)
        self.root = Path(work.name).resolve()
        self.key = ["input", "X", 1]
        self.folder = mac.trial_path(self.root, self.key)
        ex.save(self.root / "manifest.json", dict(schedule=[self.key]))

    def engine(self, script="import time; time.sleep(30)", **kw):
        child = subprocess.Popen(
            [sys.executable, "-c", script], start_new_session=True, **kw
        )

        def stop():
            if child.poll() is None:
                child.terminate()
            child.wait(timeout=5)

        self.addCleanup(stop)
        return SimpleNamespace(proc=child, stop=stop)

    def test_live_engine_pid_and_exit_are_bound_to_the_frozen_panel(self):
        lock = mac.seal(self.root, self.helper)
        child = self.engine()
        with mac.panel_inventory(self.root, self.helper):
            with self.assertRaisesRegex(ValueError, "different experiment"):
                ex.measure({"id": "different"}, "C", 1, None, None, self.folder)
            result = ex.study.stop_owned(child)
            self.assertTrue(result["complete"], result)
            self.assertEqual(result["inventory_lock"], ex.protocol.digest(lock))
            self.assertEqual(result, ex.study.stop_owned(child))
            ex.save(self.folder / "cleanup.json", result)
        self.assertIsNotNone(child.proc.poll())
        self.assertEqual(mac.audit(self.root, self.helper), 1)
        with self.assertRaisesRegex(ValueError, "fresh"):
            mac.seal(self.root, self.helper)
        for update in (
            {"complete": False},
            {"inventory_lock": ""},
            {"kernel_samples": []},
            {"owned_group": 0},
            {"survivors": [1]},
        ):
            ex.save(self.folder / "cleanup.json", dict(result, **update))
            with self.assertRaises(ValueError):
                mac.audit(self.root, self.helper)
        ex.save(self.root / "manifest.json", dict(schedule=[]))
        with self.assertRaisesRegex(ValueError, "lock changed"):
            mac.audit(self.root, self.helper)

    def test_failed_or_wrong_collector_still_reaps_the_child_without_a_retry(self):
        with self.assertRaisesRegex(ValueError, "unverified collector"):
            mac.seal(self.root, Path(sys.executable))
        lock = mac.seal(self.root, self.helper)
        with self.assertRaisesRegex(ValueError, "collector changed"):
            mac.snapshot(Path(sys.executable), lock["collector"])
        for step in (1, 2):
            child = self.engine()
            read = mac.snapshot

            def failing(helper, digest):
                if read_mock.call_count == step:
                    raise subprocess.TimeoutExpired(["collector"], 5)
                return read(helper, digest)

            with (
                patch.object(mac, "snapshot", side_effect=failing) as read_mock,
                mac.kernel_inventory(self.helper, lock),
            ):
                result = ex.study.stop_owned(child)
            self.assertFalse(result["complete"])
            self.assertIn(
                "inventory_error" if step == 1 else "exit_inventory_error", result
            )
            self.assertIsNotNone(child.proc.poll())
            self.assertEqual(read_mock.call_count, 2)
            self.assertEqual(
                [s["phase"] for s in result["kernel_samples"]],
                ["after" if step == 1 else "before"],
            )
            if step == 1:
                self.assertTrue(result["engine_exited"])
                self.assertEqual(result["survivors"], [])

    def test_orphan_in_an_independent_session_blocks_removal(self):
        # The inherited pipe lets the test release its own detached child
        # without sending any signals by process name or by a stale PID.
        r, w = os.pipe()
        try:
            script = f"""import subprocess,sys
p=subprocess.Popen([sys.executable,'-c','import sys;sys.stdin.buffer.read(1)'],stdin={r},stdout=subprocess.DEVNULL,start_new_session=True)
print(p.pid,flush=True)
sys.stdin.buffer.read(1)
"""
            child = self.engine(
                script, stdin=subprocess.PIPE, stdout=subprocess.PIPE, pass_fds=(r,)
            )
            self.addCleanup(child.proc.stdin.close)
            self.addCleanup(child.proc.stdout.close)
            pid = int(child.proc.stdout.readline())
            with mac.kernel_inventory(self.helper, dict(collector=self.digest)):
                result = ex.study.stop_owned(child)
            self.assertFalse(result["complete"])
            self.assertTrue(result["engine_exited"])
            self.assertEqual([p["pid"] for p in result["survivors"]], [pid])
            observed = result["survivors"][0]
            self.assertEqual(observed["group"], pid)
            self.assertEqual(
                observed["birth"], result["sampled_descendants"][0]["birth"]
            )
        finally:
            os.close(r)
            os.close(w)
        deadline = time.monotonic() + 10
        while time.monotonic() < deadline:
            table, _ = mac.snapshot(self.helper, self.digest)
            if table.get(pid, {}).get("birth") != observed["birth"]:
                return
            time.sleep(0.05)
        self.fail("isolated test child did not exit")

    def test_command_line_verifies_the_adapter_before_starting(self):
        with (
            patch.object(
                sys, "argv", ["obs", str(self.root), str(self.helper), "seal"]
            ),
            patch.object(sys, "stdout", io.StringIO()),
        ):
            mac.main()
        with patch.object(
            sys, "argv", ["obs", str(self.root), str(self.helper), "audit"]
        ):
            with self.assertRaises(FileNotFoundError):
                mac.main()
        with (
            patch.object(
                sys,
                "argv",
                ["obs", str(self.root), str(self.helper), "challenge", "screen"],
            ),
            patch("challenge.main", side_effect=ValueError("original stop")) as called,
        ):
            with self.assertRaisesRegex(ValueError, "original stop"):
                mac.main()
            called.assert_called_once()
