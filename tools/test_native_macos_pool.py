import json
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch
import uuid

import native_macos_pool as pool


class PoolTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.job = dict(request="b" * 32, generation="a" * 32, expires=123, rounds=1)

    def test_same_vm_excludes_other_controllers(self):
        vm = str(uuid.uuid4())
        with patch.object(Path, "home", return_value=self.root):
            with pool.reserve(vm, 1):
                with self.assertRaises(TimeoutError), pool.reserve(vm.upper(), 0):
                    self.fail("entered twice")
            with pool.reserve(vm, 1):
                pass

    def test_special_transfers_the_archive_even_after_dependency_enumeration(self):
        import hashlib
        import zipfile
        import tarfile
        asset = self.root / "candidate.zip"
        with zipfile.ZipFile(asset, "w") as out:
            out.writestr("zwai.app/Contents/MacOS/zwai", b"app")
        ax = self.root / "ax"
        ax.write_bytes(b"helper")
        (self.root / "ax.json").write_bytes(b"{}")
        profile = dict(uid=501, interface="en0", vm_id=str(uuid.uuid4()), mac="guest")
        special = dict(plan=dict(phases=["renderer"]), writer=ax, binding=ax)
        with patch.object(pool, "remote", side_effect=[b"/tmp/zwai-smoke.12345678", b"", b"{}"]) as ssh:
            pool.stage([], profile, self.root, asset, hashlib.sha256(asset.read_bytes()).hexdigest(),
                       ax, special=special)
        self.assertEqual(ssh.call_args_list[1].args[2], (self.root / "input.tar").read_bytes())
        with tarfile.open(self.root / "input.tar") as content:
            self.assertEqual(content.extractfile("candidate.zip").read(), asset.read_bytes())
            self.assertIn("tools/native_macos_resilience_case.py", content.getnames())

    def test_reuse_is_only_for_the_same_smoke_candidate(self):
        previous = self.root / "previous"
        previous.mkdir()
        stage = dict(path="/tmp/zwai-smoke.12345678", sha256="input")
        profile = dict(uid=501, interface="en0", vm_id=str(uuid.uuid4()), mac="guest")
        config = dict(profile, asset_sha256="expected", binary="binary")
        ax = self.root / "ax"
        ax.write_bytes(b"ax")
        (self.root / "ax.json").write_bytes(b"{}")
        pool.save_json(previous / "stage.json", stage)
        pool.save_json(previous / "candidate.json", config)
        with patch.object(pool, "remote") as remote:
            self.assertEqual(pool.reuse([], self.root, previous, profile, "expected", ax), stage["path"])
            self.assertEqual(json.loads((self.root / "candidate.json").read_bytes()), config)
            pool.save_json(previous / "candidate.json", dict(config, special={"smoke": True}))
            with self.assertRaises(ValueError):
                pool.reuse([], self.root, previous, profile, "expected", ax)
            remote.assert_called_once()

    def test_wait_reconnect_only(self):
        done = dict(self.job, rows=[], passed=False)
        with patch.object(pool, "remote", side_effect=[
                subprocess.TimeoutExpired("ssh", 1), json.dumps(done)]) as remote, patch.object(pool.time, "sleep"):
            self.assertEqual(pool.wait_job([], "/tmp/stage", self.root, self.job), done)
            for call in remote.call_args_list:
                self.assertNotIn("inbox", call.args[1])
        with patch.object(pool, "remote", return_value=json.dumps(dict(done, generation="stale"))):
            with self.assertRaises(RuntimeError):
                pool.wait_job([], "/tmp/stage", self.root, self.job)

    def test_preflight_and_guest_queue_share_the_host_limit(self):
        with patch.object(pool, "remote", return_value=b"4\n{ 1 1 1 }"), \
                patch.object(pool.os, "cpu_count", return_value=4), \
                patch.object(pool.os, "getloadavg", side_effect=[(9, 0, 0), (8, 0, 0)]), \
                patch.object(pool.time, "sleep"):
            self.assertTrue(pool.wait_capacity([], self.root, 5))
        rows = [json.loads(line) for line in (self.root / "capacity.jsonl").read_text().splitlines()]
        self.assertEqual([(row["host"], row["ready"]) for row in rows], [(9, False), (8, True)])

    def test_resource_observations(self):
        with patch.object(pool, "remote", side_effect=[b"12\n{ 70 5 5 }", b"12\n{ 3 5 5 }"]), \
                patch.object(pool.os, "getloadavg", return_value=(1, 1, 1)), patch.object(pool.time, "sleep"):
            self.assertTrue(pool.wait_capacity([], self.root, 5))
            self.assertEqual(len((self.root / "capacity.jsonl").read_text().splitlines()), 2)
        with patch.object(pool, "remote", return_value=b"12\n{ 3 5 5 }"), \
                patch.object(pool.os, "getloadavg", return_value=(10000, 1, 1)):
            self.assertFalse(pool.wait_capacity([], self.root, 0))

    def test_malformed_member(self):
        import tarfile
        def send(*args, stdout, **kw):
            with tarfile.open(fileobj=stdout, mode="w") as bundle:
                bundle.addfile(tarfile.TarInfo(self.job["request"] + "/../other"))
        with patch.object(subprocess, "run", side_effect=send):
            with self.assertRaises(ValueError):
                pool.collect([], "/tmp/stage", self.root, self.job)
        self.assertFalse((self.root / "other").exists())

    def test_missing_case_and_wrong_generation(self):
        done = dict(self.job, rows=[], passed=True)
        pool.save_json(self.root / "done.json", done)
        self.assertFalse(pool.audit(self.root, self.job, "unused")["passed"])
        with self.assertRaises(ValueError):
            pool.audit(self.root, dict(self.job, generation="stale"), "unused")

    def test_cli_releases_only_settled_jobs(self):
        from types import SimpleNamespace
        from contextlib import ExitStack, nullcontext
        vm = str(uuid.uuid4())
        args = SimpleNamespace(profile="profile", evidence=self.root / "round", session=None,
                               wait=1, reuse=None, asset="zip", ax="helper", rounds=1, sha256="digest")
        with ExitStack() as ctx:
            ctx.enter_context(patch.object(Path, "home", return_value=self.root))
            ctx.enter_context(patch.object(pool.access, "load_profile", return_value={"vm_id": vm}))
            ctx.enter_context(patch("native_macos_smoke.validate_helper"))
            ctx.enter_context(patch.object(pool, "HostValidationLease", return_value=nullcontext()))
            for name in ("connect", "remote", "wait_capacity", "collect"):
                ctx.enter_context(patch.object(pool, name))
            def prepare(*_):
                pool.save_json(args.evidence / "candidate.json", dict(binary="hash"))
                return "/tmp/zwai-smoke.test0001"
            ctx.enter_context(patch.object(pool, "stage", side_effect=prepare))
            ctx.enter_context(patch.object(pool, "submit", return_value=self.job))
            wait = ctx.enter_context(patch.object(pool, "wait_job"))
            ctx.enter_context(patch.object(pool, "audit", return_value=dict(passed=False)))
            latch = self.root / ".zwai-native-leases" / (vm + ".pending")
            wait.return_value = dict(rows=[dict(status="scenario")])
            self.assertEqual(pool.run(args), 1)
            self.assertFalse(latch.exists())
            args.evidence = self.root / "second"
            wait.side_effect = TimeoutError
            with self.assertRaises(TimeoutError):
                pool.run(args)
            self.assertTrue(latch.exists())
            args.evidence = self.root / "third"
            with self.assertRaisesRegex(RuntimeError, "unsettled"):
                pool.run(args)
            self.assertEqual(wait.call_count, 2)

    def test_cross_check_trace_and_window(self):
        case = self.root / "001/case"
        case.mkdir(parents=True)
        timings = {"total": 14}
        row = dict(case_id="case", status="passed", timings=timings, code=0,
                   ready=True, attempts=1, pressure={"load": [3]})
        pool.save_json(self.root / "done.json", dict(self.job, passed=True, rows=[row]))
        cleanup = dict(case_id="case", virtualized=True, app_pid=123, launched=True, scenario_exit=0,
                       exit_code=0, budget_seconds=60, budget_exceeded=False, timings_seconds=timings,
                       cleanup_complete=True, data_removed=True, remaining_owned_pids=[])
        smoke = dict(case_id="case", app_pid=123, passed=True, executable_sha256="core",
                     screenshot_owner_pid=123, screenshot_dimensions=[1, 1], turn_id="turn", thread_id="thread", worker_outputs=[1, 2])
        trace = dict(id="turn", thread_id="thread", status="done", user_text="input case")
        window = dict(expected_visible=True, window_owner_pid=123)
        pool.save_json(case / "cleanup.json", cleanup)
        pool.save_json(case / "smoke.json", smoke)
        pool.save_json(case / "native-preflight.json", dict(status="ready_for_attempt"))
        pool.save_json(case / "smoke-workspace.json", dict(outputs=[1, 2]))
        import base64
        (case / "smoke-window.png").write_bytes(base64.b64decode(
            "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="))
        for turn, snapshot, success in [(trace, window, True), (dict(trace, id="other"), window, False),
                                         (trace, dict(window, window_owner_pid=456), False)]:
            pool.save_json(case / "smoke-window-final.json", snapshot)
            pool.save_json(case / "smoke-trace.json", dict(turn=turn))
            if success:
                self.assertTrue(pool.audit(self.root, self.job, "core")["passed"])
            else:
                with self.assertRaises(ValueError):
                    pool.audit(self.root, self.job, "core")
