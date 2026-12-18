"""Offline admission, replay and real publisher wiring for native-only validation."""

import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch
import uuid
import zipfile

sys.path.insert(0, str(Path(__file__).parent))
import native_macos_special as mac
import native_macos_resilience as harness
import native_windows_pool as win
import release
import release_native as native
from test_release_windows import write_windows_zip


class NativeGate(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.version, self.source = "1.2.3", "f" * 40
        (self.root / "bin").mkdir()
        self.files = release.windows_release_files(self.root, self.version)
        for path, machine in zip(self.files, (0x8664, 0xAA64)):
            write_windows_zip(path, machine)
        self.evidence = self.root / "evidence"
        self.cfg = dict(
            vm_id=str(uuid.uuid4()),
            rounds=1,
            bridge=str(self.files[0]),
            bridge_sha256=native.digest(self.files[0]),
            assets={path.name: native.digest(path) for path in self.files},
        )
        self.plan = dict(
            version=self.version,
            source_sha=self.source,
            windows=self.cfg,
            evidence=str(self.evidence),
        )
        self.path = self.root / "plan.json"
        native.save_json(self.path, self.plan)
        env = patch.dict(
            os.environ,
            HOME=str(self.root),
            NATIVE_PLAN=str(self.path),
            DELIVERY_STATE=str(self.root / "state"),
        )
        env.start()
        self.addCleanup(env.stop)

    def gate(self):
        return native.gate(self.plan, self.files, "windows", self.version, self.source)

    def test_unsettled_never_replays_and_other_vm_remains_independent(self):
        def fail(*args):
            args[-1]()
            raise TimeoutError("lost acknowledgment")

        with (
            patch.object(native, "check_archives"),
            patch.object(win, "run", side_effect=fail) as worker,
        ):
            with self.assertRaises(TimeoutError):
                self.gate()
            with self.assertRaisesRegex(RuntimeError, "unsettled"):
                self.gate()
            self.assertEqual(worker.call_count, 1)
            self.cfg["vm_id"] = str(uuid.uuid4())
            self.plan["evidence"] = str(self.root / "other")
            with self.assertRaises(TimeoutError):
                self.gate()
            self.assertEqual(worker.call_count, 2)

    def test_cache_must_match_raw_evidence_identity_and_be_reaudited(self):
        def new(*args):
            args[-1]()
            native.save_json(args[0] / "request.json", {"request": args[-2]})
            return [2]

        with (
            patch.object(native, "check_archives"),
            patch.object(win, "run", side_effect=new) as worker,
        ):
            self.assertEqual(self.gate(), self.cfg["assets"])
            with patch.object(native, "replay", return_value=[2]) as check:
                self.assertEqual(self.gate(), self.cfg["assets"])
                check.assert_called_once()
            with (
                patch.object(native, "replay", return_value=[]),
                self.assertRaises(ValueError),
            ):
                self.gate()
            self.cfg["rounds"] = 2
            with self.assertRaises(ValueError):
                self.gate()
            self.cfg["rounds"] = 1
            (self.evidence / "windows/coordinator.json").unlink()
            with self.assertRaises(ValueError):
                self.gate()
            worker.assert_called_once()

    def test_bad_zip_or_version_rejected_before_submission(self):
        with patch.object(win, "run") as worker:
            self.plan["version"] = "1.2.4"
            with self.assertRaises(ValueError):
                self.gate()
            self.plan["version"] = self.version
            self.files[-1].write_bytes(b"changed")
            with self.assertRaises(ValueError):
                self.gate()
            worker.assert_not_called()

    def test_actual_publication_binds_both_arches_and_never_rebuilds(self):
        calls = []

        def command(argv, **kwargs):
            calls.append(argv)
            if argv[0] == "gh":
                return "[]"
            self.assertEqual(argv[0], "go")

        batch = dict(
            version=self.version,
            source_sha=self.source,
            windows="ready_for_publication",
        )

        def publish():
            native.save_json(self.root / "state", dict(pending_new_batch=batch))
            return release.github_platform(
                self.root, self.version, self.source, "windows", {}
            )

        with (
            patch.object(release, "run", side_effect=command),
            patch.object(release, "source_preflight", return_value=self.source),
        ):
            with patch.object(native, "gate", return_value=self.cfg["assets"]):
                publish()
                argv = calls[-1]
                self.assertEqual(
                    json.loads(argv[argv.index("-expected-sha256") + 1]),
                    self.cfg["assets"],
                )
                batch["release_windows_validation"] = {}
                with self.assertRaises(ValueError):
                    publish()
            with (
                patch.object(
                    native, "gate", side_effect=RuntimeError("missing evidence")
                ),
                self.assertRaises(RuntimeError),
            ):
                publish()
            self.assertEqual(sum(c[0] == "go" for c in calls), 1)

    def test_fault_admission_waits_for_peer_exit_and_refuses_failed_inventory(self):
        import native_macos_resilience_case as case
        from subprocess import CompletedProcess
        import time

        def check():
            case.preflight(
                None, {"case_id": "current"}, self.root, time.monotonic() + 30
            )

        busy = CompletedProcess([], 0, "2 /system/com.apple.WebKit.GPU.extra\n", "")
        clean = CompletedProcess([], 0, "1 /sbin/launchd\n", "")
        with (
            patch.dict(os.environ, ZWAI_RESILIENCE_PHASE="renderer"),
            patch.object(
                case.subprocess,
                "run",
                side_effect=[busy, clean, CompletedProcess([], 1, "", "failed")],
            ),
            patch.object(time, "sleep") as pause,
        ):
            check()
            pause.assert_called_once()
            samples = json.loads((self.root / "webkit-preflight.json").read_bytes())[
                "samples"
            ]
            self.assertEqual(samples[0]["peers"][0]["pid"], 2)
            self.assertEqual(samples[1]["peers"], [])
            with self.assertRaises(RuntimeError):
                check()

    def test_observer_detects_real_actor_lock_release_without_replay(self):
        import fcntl
        import subprocess
        from unittest.mock import Mock

        stage = self.root / "stage"
        result = stage / "results/one"
        result.mkdir(parents=True)
        job = dict(rounds=1, request="one", generation="first")
        pool = Mock()

        def read(_ssh, command):
            return subprocess.check_output(
                ["/bin/sh", "-c", command], text=False
            ).strip()

        pool.remote.side_effect = read
        with (stage / "actor.lock").open("w") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            native.save_json(
                result / "progress.json", dict(job, rows=[dict(status="passed")])
            )
            with patch.object(
                mac.time,
                "sleep",
                side_effect=lambda _: fcntl.flock(lock, fcntl.LOCK_UN),
            ):
                with self.assertRaisesRegex(RuntimeError, "actor exited"):
                    mac.observe(pool, [], stage, self.root, job, 30)
            pool.collect.assert_called_once()
            pool.submit.assert_not_called()
            self.assertTrue((self.root / "actor-lost.json").exists())
            native.save_json(result / "done.json", dict(job, passed=True))
            mac.observe(pool, [], stage, self.root, job, 30)
            self.assertTrue((self.root / "done.json").exists())

    def test_mac_rounds_use_home_for_cocoa_and_never_inherit_success(self):
        from subprocess import CompletedProcess

        home = self.root / "guest"
        home.mkdir()
        stage = self.root / "private/tmp/stage"
        batch = stage / "results" / ("a" * 32)
        batch.mkdir(parents=True)
        (stage / "idproof").mkdir()
        native.save_json(stage / "proof.json", {})
        spec = dict(asset="app.zip", source=self.source, phases=["renderer"], rounds=2)

        def execute(argv, **options):
            if argv[0] == "/usr/bin/codesign":
                return CompletedProcess(argv, 0)
            folder = Path(argv[argv.index("--evidence") + 1])
            self.assertTrue(folder.is_relative_to(home))
            manifest = folder / "campaign.json"
            if folder.name == "002":
                value = json.loads(manifest.read_bytes())
                self.assertFalse(value["passed"])
                self.assertNotIn("selection_complete", value)
                self.assertFalse((folder / "driver-exit.json").exists())
            native.save_json(
                manifest,
                dict(package=dict(app="private"), passed=True, selection_complete=True),
            )
            native.save_json(
                folder / "driver-exit.json", dict(cleanup_complete=True, exit_code=0)
            )
            return CompletedProcess(argv, 0)

        with (
            patch.object(mac, "ROOT", stage),
            patch.object(mac.runner, "case_lock"),
            patch("native_macos_resilience_case.wait_for_quiet") as quiet,
            patch.object(Path, "home", return_value=home),
            patch.object(mac.harness, "require_guest"),
            patch.object(mac, "admission", return_value={"ready": True}),
            patch.object(mac.harness, "verify_inputs") as verify,
            patch.object(mac.subprocess, "run", side_effect=execute),
        ):
            for index in ("001", "002"):
                self.assertEqual(mac.run_round(batch / index, spec)["status"], "passed")
                self.assertTrue((batch / index / "driver-exit.json").is_file())
            verify.assert_called_once()
            quiet.assert_called_once()
            self.assertEqual(list(home.iterdir()), [])

    def test_mac_scope_cannot_be_inferred_from_exit_zero(self):
        job = dict(request="a", rounds=1)
        spec = dict(
            phases=["baseline", "renderer"], version=self.version, source=self.source
        )
        native.save_json(
            self.root / "done.json",
            dict(job, passed=True, rows=[dict(status="passed", code=0, elapsed=50)]),
        )
        (self.root / "identity").mkdir()
        native.save_json(
            self.root / "identity/recovery-identity.json",
            dict(version=self.version, source_sha=self.source),
        )
        case = self.root / "001"
        case.mkdir()
        native.save_json(
            case / "driver-exit.json", dict(exit_code=0, cleanup_complete=True)
        )
        native.save_json(
            case / "campaign.json", dict(selection=["baseline"], package={})
        )
        with self.assertRaises(ValueError):
            mac.audit(self.root, job, spec, "a" * 64)


class WindowsEvidence(unittest.TestCase):
    def test_raw_windows_actions_and_cleanup_are_required(self):
        row = dict(
            name="asset",
            version="1.0.0",
            source_sha="a" * 40,
            arch="arm64",
            sha256="b" * 64,
            exe_sha256="c" * 64,
        )
        prompt = "Run the offline release validation task on Windows arm64."
        objects = {
            "candidate": dict(
                version=row["version"],
                source_sha=row["source_sha"],
                asset_name="asset",
                asset_sha256=row["sha256"],
                executable_sha256=row["exe_sha256"],
            ),
            "launched": dict(case_id="fresh", job_kill_on_close=True, native_pid=3),
            "trace": dict(
                turn=dict(user_text=prompt, status="done"),
                events=[dict(kind="finished")],
            ),
            "cleanup": dict(
                case_id="fresh",
                native_pid=3,
                passed=True,
                job_closed=True,
                remaining=[],
                scenario_error=None,
                elapsed_seconds=12,
            ),
        }
        for i, action in enumerate(
            ["activate", "fill", "send", "snapshot", "close"], 1
        ):
            objects[f"result-{i}-receipt"] = dict(
                case_id="fresh",
                passed=True,
                sequence=i,
                action=action,
                observation=dict(
                    native_pid=3, foreground_pid=3, foreground_matches=True
                ),
                value_readback=prompt,
                invoke_attempted=True,
                invoked=True,
            )
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "evidence.zip"

            def validate(changes):
                with zipfile.ZipFile(path, "w") as z:
                    for name, obj in objects.items():
                        z.writestr(
                            name + ".json",
                            json.dumps(dict(obj, **changes.get(name, {}))),
                        )
                    for i in range(1, 5):
                        z.writestr(f"result-{i}.png", harness.fixture_png())
                return win.validate_case(path, row, "fresh")

            self.assertEqual(validate({}), 12)
            for mutation in [
                {"cleanup": dict(remaining=[42])},
                {"candidate": dict(version="other")},
                {"result-3-receipt": dict(invoked=False)},
                {"result-1-receipt": dict(case_id="stale")},
                {"trace": dict(events=[])},
            ]:
                with self.subTest(mutation=mutation), self.assertRaises(ValueError):
                    validate(mutation)
