import unittest
from native_macos_queue import verdict, validate


class QueueTest(unittest.TestCase):
    def test_no_false_success(self):
        cleanup = dict(case_id="a", cleanup_complete=True, remaining_owned_pids=[],
                       data_removed=True, scenario_exit=0, launched=True, budget_exceeded=False,
                       exit_code=0, timings_seconds={"total": 12})
        smoke = dict(case_id="a", passed=True, executable_sha256="hash")
        self.assertEqual(verdict(cleanup, smoke, 0, "hash"), "passed")
        for key, value in (("cleanup_complete", False), ("remaining_owned_pids", [3]),
                           ("data_removed", False), ("scenario_exit", 1), ("budget_exceeded", True),
                           ("timings_seconds", {"total": 61})):
            self.assertNotEqual(verdict({**cleanup, key: value}, smoke, 0, "hash"), "passed")
        for bad in ({}, dict(smoke, case_id="b"), dict(smoke, executable_sha256="other")):
            self.assertNotEqual(verdict(cleanup, bad, 0, "hash"), "passed")

    def test_binding(self):
        job = dict(generation="a", request="b", rounds=30, expires=125)
        validate(job, "a", "b", 100)
        for bad in (dict(job, rounds=True), dict(job, rounds=0), dict(job, command="ls"),
                    dict(job, expires=99), dict(job, request="x"), dict(job, generation="c")):
            with self.assertRaises(ValueError):
                validate(bad, "a", "b", 100)


class CapacityTest(unittest.TestCase):
    def test_sustained_pressure_and_cooldown(self):
        from native_macos_queue import capacity
        now = [0]
        def sleep(seconds):
            now[0] += seconds
        actual = iter([40, 32, 12])
        result = capacity(30, sample=lambda: next(actual), cores=12, clock=lambda: now[0], sleep=sleep)
        self.assertEqual(result["load"], [40, 32, 12])
        self.assertTrue(result["available"])
        result = capacity(30, sample=lambda: 80, cores=12, clock=lambda: now[0], sleep=sleep)
        self.assertFalse(result["available"])
        self.assertEqual(now[0], 30)

    def test_no_launch_at_overload(self):
        from unittest.mock import patch
        import tempfile
        from pathlib import Path
        import native_macos_queue as queue
        with tempfile.TemporaryDirectory() as root, patch.object(queue, "capacity", return_value={
                "available": False, "load": [98]}), patch.object(queue.subprocess, "run") as run:
            row = queue.run_round(Path(root) / "test", "hash")
            self.assertEqual(row["status"], "capacity")
            run.assert_not_called()


class BatchTest(unittest.TestCase):
    def execute(self, statuses):
        import tempfile
        from pathlib import Path
        from unittest.mock import patch
        import native_macos_queue as queue
        job = dict(rounds=3, generation="same", request="one")
        with tempfile.TemporaryDirectory() as root, patch.object(queue.subprocess, "Popen") as hold, \
                patch.object(queue, "run_round", side_effect=[dict(status=s) for s in statuses]) as run:
            hold.return_value.__enter__.return_value.poll.return_value = None
            result = queue.execute(job, Path(root), "fixed")
            self.assertEqual([call.args[0].name for call in run.call_args_list],
                             ["%03d" % (n+1) for n in range(len(statuses))])
            self.assertEqual(queue.read(Path(root) / "progress.json")["rows"], result["rows"])
            hold.return_value.__enter__.return_value.terminate.assert_called_once()
            return result["passed"]

    def test_failure_is_not_replaced(self):
        self.assertFalse(self.execute(["passed", "scenario", "passed"]))
        self.assertTrue(self.execute(["passed"] * 3))

    def test_uncertain_cleanup_stops_immediately(self):
        for blocker in ("cleanup", "admission", "capacity", "runner", "evidence"):
            self.assertFalse(self.execute(["passed", blocker]))
