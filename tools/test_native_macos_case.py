"""Native cases own only their copied bundle, data and scenario processes."""
from contextlib import redirect_stderr
import ctypes
import errno
import importlib.util
import io
import json
import os
from pathlib import Path
import plistlib
import runpy
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import unittest
from unittest import mock

SCRIPT = Path(__file__).with_name("native_macos_case.py")
spec = importlib.util.spec_from_file_location("native_macos_case", SCRIPT)
runner = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runner)


class NativeReceiptPrivacyTests(unittest.TestCase):
    def test_receipt_create_and_overwrite_are_private_without_changing_child_umask(self):
        script = r'''
import importlib.util, json, os, subprocess, sys
from pathlib import Path
root = Path(sys.argv[2])
spec = importlib.util.spec_from_file_location("native_case_receipt_fixture", sys.argv[1])
runner = importlib.util.module_from_spec(spec)
spec.loader.exec_module(runner)
os.umask(0o022)
def child(name):
    subprocess.run([sys.executable, "-c", "import os,sys; fd=os.open(sys.argv[1], os.O_WRONLY|os.O_CREAT, 0o666); os.close(fd)", str(root / name)], check=True)
child("before-normal-child")
created = root / "created.json"
runner.save_json(created, {"source": "original", "nested": {"sequence": 3}})
created_mode = created.stat().st_mode & 0o777
existing = root / "existing.json"
existing.write_text("previous contents")
existing.chmod(0o644)
runner.save_json(existing, {"source": "replacement", "unicode": "中文"})
child("after-normal-child")
print(json.dumps({"created_mode": created_mode, "existing_mode": existing.stat().st_mode & 0o777,
                 "child_modes": [(root / name).stat().st_mode & 0o777 for name in ("before-normal-child", "after-normal-child")],
                 "created": created.read_text(), "existing": existing.read_text()}))
'''
        with tempfile.TemporaryDirectory() as directory:
            result = subprocess.run([sys.executable, "-c", script, str(SCRIPT), directory], check=True, capture_output=True, text=True)
        row = json.loads(result.stdout)
        self.assertEqual(row["created_mode"], 0o600, row)
        self.assertEqual(row["existing_mode"], 0o600, row)
        self.assertEqual(row["child_modes"], [0o644, 0o644], row)
        self.assertEqual(row["created"], json.dumps({"source": "original", "nested": {"sequence": 3}}, indent=2) + "\n")
        self.assertEqual(row["existing"], json.dumps({"source": "replacement", "unicode": "中文"}, indent=2) + "\n")

    def test_receipt_serialization_and_filesystem_failures_keep_their_original_semantics(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "retained.json"
            path.write_text("retain previous bytes")
            with self.assertRaises(TypeError):
                runner.save_json(path, {"unsupported": object()})
            self.assertEqual(path.read_text(), "retain previous bytes")
            with self.assertRaises(FileNotFoundError):
                runner.save_json(Path(directory) / "missing-parent" / "receipt.json", {})


class NativeCaseTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="native-case-fixture-")
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.app = self.root / "Original.app"
        (self.app / "Contents/MacOS").mkdir(parents=True)
        with (self.app / "Contents/Info.plist").open("wb") as stream:
            plistlib.dump({"CFBundleExecutable": "fixture"}, stream)
        self.executable = self.app / "Contents/MacOS/fixture"
        self.executable.write_text("#!" + sys.executable + "\nimport time\ntime.sleep(120)\n")
        self.executable.chmod(0o755)
        self.lock = self.root / "guest.lock"
        self.addCleanup(mock.patch.stopall)
        mock.patch.object(runner, "LOCK_PATH", self.lock).start()
        mock.patch.object(runner, "require_guest", return_value=None).start()

    def tearDown(self):
        result = self._outcome.result
        if any(test is self or getattr(test, "test_case", None) is self
               for test, _ in result.failures + result.errors):
            durable = Path(tempfile.mkdtemp(prefix="native-case-failure-evidence-"))
            for evidence in self.root.glob("*evidence*"):
                if evidence.is_dir():
                    shutil.copytree(evidence, durable / evidence.name)
            print("native case failure evidence: " + str(durable), file=sys.stderr)

    def run_case(self, script="", timeout=10, budget=60):
        evidence = self.root / ("evidence-" + str(time.monotonic_ns()))
        code = runner.run_case(self.app, evidence, timeout, [sys.executable, "-c", script], budget=budget)
        receipt = json.loads((evidence / "cleanup.json").read_text())
        if "case_root" in receipt:
            self.addCleanup(lambda path=receipt["case_root"]: shutil.rmtree(path, ignore_errors=True))
        return code, evidence, receipt

    def test_outer_streams_and_engine_copy_are_private_without_changing_scenario_umask(self):
        baseline = self.root / "normal-baseline"
        subprocess.run([sys.executable, "-c", "import os,sys; os.close(os.open(sys.argv[1], os.O_WRONLY|os.O_CREAT, 0o666))", str(baseline)], check=True)
        self.executable.write_text("#!" + sys.executable + "\nimport os,sys,time\nfrom pathlib import Path\n"
                                   "print('native app output',flush=True)\nprint('native app diagnostic',file=sys.stderr,flush=True)\n"
                                   "Path(os.environ['ZWAI_HOME'],'started').write_text('ready')\ntime.sleep(120)\n")
        scenario = """import os,sys,time
from pathlib import Path
root=Path(os.environ['ZWAI_HOME'])
limit=time.monotonic()+5
while not (root/'started').exists() and time.monotonic()<limit:
 time.sleep(.01)
assert (root/'started').exists()
(root/'engine.log').write_text('retained engine log')
normal=Path(os.environ['ZWAI_NATIVE_EVIDENCE'])/'normal-scenario-output'
os.close(os.open(normal, os.O_WRONLY|os.O_CREAT, 0o666))
print('native scenario output',flush=True)
print('native scenario diagnostic',file=sys.stderr,flush=True)
"""
        code, evidence, receipt = self.run_case(scenario)
        self.assertEqual(code, 0)
        self.assertTrue(receipt["cleanup_complete"])
        self.assertTrue(receipt["data_removed"])
        self.assertEqual(receipt["remaining_owned_pids"], [])
        for name, contents in (("app.stdout.log", "native app output"), ("app.stderr.log", "native app diagnostic"),
                               ("scenario.stdout.log", "native scenario output"), ("scenario.stderr.log", "native scenario diagnostic"),
                               ("engine.log", "retained engine log")):
            path = evidence / name
            self.assertIn(contents, path.read_text())
            self.assertEqual(path.stat().st_mode & 0o777, 0o600, name)
        self.assertEqual((evidence / "normal-scenario-output").stat().st_mode & 0o777, baseline.stat().st_mode & 0o777)

    def test_cycle_budget_measures_each_phase_and_includes_receipt_write(self):
        clock = [100.0]
        original_copy, original_launch = runner.copy_app, runner.subprocess.Popen
        original_wait, original_stop = runner.wait_scenario, runner.stop_owned
        original_save = runner.save_json
        limits, saves = [], []
        def gate():
            clock[0] += .2
        def copy(*args):
            result = original_copy(*args)
            clock[0] += .5
            return result
        def launch(*args, **kwargs):
            result = original_launch(*args, **kwargs)
            if args[0][0] != "/bin/ps":
                clock[0] += .1
            return result
        def wait(process, timeout):
            limits.append(timeout)
            result = original_wait(process, timeout)
            clock[0] += .3
            return result
        def stop(*args, **kwargs):
            result = original_stop(*args, **kwargs)
            clock[0] += .4
            return result
        def save(*args):
            original_save(*args)
            saves.append(True)
            if len(saves) == 1:
                clock[0] += .6
        scenario = ("import os,json; from pathlib import Path; "
                    "Path(os.environ['ZWAI_NATIVE_EVIDENCE'],'budget-env.json').write_text("
                    "json.dumps(dict(pid=os.environ['ZWAI_NATIVE_APP_PID'],"
                    "timeout=os.environ['ZWAI_NATIVE_SCENARIO_TIMEOUT_SECONDS'])))")
        with mock.patch.object(runner.time, "monotonic", side_effect=lambda: clock[0]), \
                mock.patch.object(runner, "require_guest", side_effect=gate), \
                mock.patch.object(runner, "copy_app", side_effect=copy), \
                mock.patch.object(runner.subprocess, "Popen", side_effect=launch), \
                mock.patch.object(runner, "wait_scenario", side_effect=wait), \
                mock.patch.object(runner, "stop_owned", side_effect=stop), \
                mock.patch.object(runner, "save_json", side_effect=save):
            code, evidence, receipt = self.run_case(scenario, timeout=90)
        self.assertEqual(code, 0)
        self.assertEqual(receipt["budget_seconds"], 60)
        self.assertEqual(receipt["cleanup_reserve_seconds"], 5)
        self.assertFalse(receipt["budget_exceeded"])
        self.assertAlmostEqual(limits[0], 54.1)
        self.assertAlmostEqual(receipt["scenario_limit_seconds"], 54.2)
        timings = receipt["timings_seconds"]
        for phase, expected in (("guest_gate", .2), ("prepare", .5), ("launch", .1),
                                ("scenario", .4), ("cleanup", .4), ("total", 2.2)):
            self.assertAlmostEqual(timings[phase], expected, msg=phase)
        environment = json.loads((evidence / "budget-env.json").read_text())
        self.assertEqual(environment["pid"], str(receipt["app_pid"]))
        self.assertAlmostEqual(float(environment["timeout"]), receipt["scenario_limit_seconds"])

    def test_slow_guest_gate_or_copy_cannot_launch_after_work_budget(self):
        for phase, duration in (("require_guest", 61), ("copy_app", 56)):
            with self.subTest(phase=phase):
                clock = [100.0]
                original = getattr(runner, phase)
                def delayed(*args):
                    result = original(*args)
                    clock[0] += duration
                    return result
                with mock.patch.object(runner.time, "monotonic", side_effect=lambda: clock[0]), \
                        mock.patch.object(runner, phase, side_effect=delayed), \
                        mock.patch.object(runner.subprocess, "Popen") as launch, \
                        mock.patch.object(runner.ProcessScope, "sample", return_value=[]):
                    code, _, receipt = self.run_case()
                self.assertEqual(code, 124)
                self.assertFalse(receipt["launched"])
                self.assertTrue(receipt["cleanup_complete"])
                self.assertIn("budget", receipt["failure"])
                self.assertEqual(receipt["budget_exceeded"], duration > 60)
                self.assertEqual(receipt["timings_seconds"]["total"], duration)
                launch.assert_not_called()

    def test_slow_app_launch_cleans_app_without_starting_scenario(self):
        clock, launches = [100.0], []
        original = runner.subprocess.Popen
        def delayed(*args, **kwargs):
            process = original(*args, **kwargs)
            if args[0][0] != "/bin/ps":
                launches.append(process)
                if len(launches) == 1:
                    clock[0] += 56
            return process
        with mock.patch.object(runner.time, "monotonic", side_effect=lambda: clock[0]), \
                mock.patch.object(runner.subprocess, "Popen", side_effect=delayed):
            code, _, receipt = self.run_case()
        self.assertEqual(code, 124)
        self.assertEqual(len(launches), 1)
        self.assertTrue(receipt["launched"])
        self.assertTrue(receipt["cleanup_complete"])
        self.assertTrue(receipt["data_removed"])
        self.assertIsNotNone(launches[0].poll())
        self.assertEqual(receipt["timings_seconds"]["launch"], 56)
        self.assertEqual(receipt["timings_seconds"]["scenario"], 0)

    def test_slow_cleanup_or_receipt_cannot_report_success_over_budget(self):
        for phase, slow_call in (("stop_owned", 1), ("save_json", 1), ("save_json", 2)):
            with self.subTest(phase=phase, slow_call=slow_call):
                clock, calls = [100.0], []
                original = getattr(runner, phase)
                def delayed(*args, **kwargs):
                    result = original(*args, **kwargs)
                    calls.append(True)
                    if len(calls) == slow_call:
                        clock[0] += 61
                    return result
                with mock.patch.object(runner.time, "monotonic", side_effect=lambda: clock[0]), \
                        mock.patch.object(runner, phase, side_effect=delayed):
                    code, _, receipt = self.run_case()
                self.assertEqual(code, 124)
                self.assertEqual(receipt["exit_code"], 124)
                self.assertEqual(receipt["scenario_exit"], 0)
                self.assertTrue(receipt["budget_exceeded"])
                self.assertTrue(receipt["cleanup_complete"])
                self.assertTrue(receipt["data_removed"])
                self.assertEqual(receipt["timings_seconds"]["total"], 61)
                self.assertIn("budget", receipt["failure"])

    def test_slow_scenario_launch_counts_toward_scenario_timeout(self):
        clock, launches = [100.0], []
        original = runner.subprocess.Popen
        def delayed(*args, **kwargs):
            process = original(*args, **kwargs)
            if args[0][0] != "/bin/ps":
                launches.append(process)
                if len(launches) == 2:
                    clock[0] += .6
            return process
        with mock.patch.object(runner.time, "monotonic", side_effect=lambda: clock[0]), \
                mock.patch.object(runner.subprocess, "Popen", side_effect=delayed), \
                mock.patch.object(runner, "wait_scenario", return_value=0) as wait:
            code, _, receipt = self.run_case(timeout=.5)
        self.assertEqual(code, 124)
        self.assertEqual(receipt["failure"], "scenario timeout")
        self.assertFalse(receipt["budget_exceeded"])
        self.assertTrue(receipt["cleanup_complete"])
        self.assertAlmostEqual(receipt["timings_seconds"]["scenario"], .6)
        wait.assert_not_called()

    def test_over_budget_keeps_scenario_failure_cancel_and_cleanup_failure(self):
        for expected in (7, 124, 130, 3):
            with self.subTest(expected=expected):
                clock = [100.0]
                original = runner.stop_owned
                def delayed(*args, **kwargs):
                    result = original(*args, **kwargs)
                    clock[0] += 61
                    if expected == 3:
                        raise OSError("cleanup unavailable")
                    return result
                failure = (KeyboardInterrupt() if expected == 130 else
                           runner.ScenarioDeadlineExpired("scenario", .1) if expected == 124 else None)
                def wait(process, timeout):
                    if failure:
                        raise failure
                    return process.wait(timeout=1)
                with mock.patch.object(runner.time, "monotonic", side_effect=lambda: clock[0]), \
                        mock.patch.object(runner, "stop_owned", side_effect=delayed), \
                        mock.patch.object(runner, "wait_scenario", side_effect=wait):
                    code, _, receipt = self.run_case("raise SystemExit(7)" if expected == 7 else "")
                self.assertEqual(code, expected)
                self.assertTrue(receipt["budget_exceeded"])
                self.assertEqual(receipt["cleanup_complete"], expected != 3)
                if expected == 3:
                    self.lock.unlink()

    def test_cycle_budget_validates_finite_positive_input_and_cli_default(self):
        for budget in (0, -1, float("nan"), float("inf")):
            with self.subTest(budget=budget), mock.patch.object(runner.subprocess, "Popen") as launch:
                code, _, receipt = self.run_case(budget=budget)
                self.assertEqual(code, 2)
                self.assertIn("budget", receipt["failure"])
                launch.assert_not_called()
        for supplied, expected in (([], 60), (["--budget", "90"], 90)):
            with mock.patch.object(runner, "run_case", return_value=0) as run:
                self.assertEqual(runner.main(["--app", str(self.app), "--evidence", str(self.root / "cli"),
                                             "--timeout", "30", *supplied, "--", "true"]), 0)
                self.assertEqual(run.call_args.kwargs["budget"], expected)

    def test_cli_cancellation_ignores_repeat_signals_during_cleanup_and_restores_handlers(self):
        original = {sig: signal.getsignal(sig) for sig in (signal.SIGINT, signal.SIGTERM)}
        def interrupted_case(*args, **kwargs):
            handler = signal.getsignal(signal.SIGTERM)
            with self.assertRaises(KeyboardInterrupt):
                handler(signal.SIGTERM, None)
            for sig in original:
                self.assertEqual(signal.getsignal(sig), signal.SIG_IGN)
            return 130
        with mock.patch.object(runner, "run_case", side_effect=interrupted_case):
            code = runner.main(["--app", str(self.app), "--evidence", str(self.root / "cli"),
                                "--timeout", "30", "--", "true"])
        self.assertEqual(code, 130)
        for sig, handler in original.items():
            self.assertEqual(signal.getsignal(sig), handler)

    def test_success_has_unique_paths_preserved_logs_and_no_seed(self):
        # Scenario startup does not mean the separate fixture has initialized.
        # Keep a delayed fixture so the old one-second assumption stays covered.
        self.executable.write_text("#!" + sys.executable + "\nimport os,time\nfrom pathlib import Path\n"
                                   "time.sleep(1.25)\n"
                                   "Path(os.environ['ZWAI_HOME'],'started').write_text('yes')\n"
                                   "print('app started',flush=True)\ntime.sleep(120)\n")
        scenario = """import os,time,json
from pathlib import Path
p=Path(os.environ['ZWAI_HOME'])
deadline=time.monotonic()+5
while not (p/'started').exists() and time.monotonic()<deadline:
 time.sleep(.01)
assert (p/'started').exists()
assert not any(k.startswith('OPENAI_') for k in os.environ)
assert Path(os.environ['ZWAI_NATIVE_WORKSPACE']).is_dir()
assert Path(os.environ['ZWAI_NATIVE_APP']).is_dir()
Path(os.environ['ZWAI_NATIVE_EVIDENCE'],'paths.json').write_text(json.dumps(dict(data=str(p),app=os.environ['ZWAI_NATIVE_APP'])))
print('scenario output')
"""
        with mock.patch.dict(os.environ, {"OPENAI_API_KEY": "must-not-inherit"}):
            code, evidence, receipt = self.run_case(scenario)
        self.assertEqual(code, 0)
        self.assertTrue(receipt["virtualized"])
        self.assertTrue(receipt["cleanup_complete"])
        self.assertTrue(receipt["data_removed"])
        self.assertEqual(receipt["remaining_owned_pids"], [])
        paths = json.loads((evidence / "paths.json").read_text())
        self.assertFalse(Path(paths["data"]).exists())
        self.assertFalse(Path(paths["app"]).exists())
        self.assertIn("scenario output", (evidence / "scenario.stdout.log").read_text())
        self.assertIn("app started", (evidence / "app.stdout.log").read_text())
        self.assertTrue(self.executable.exists())

    def test_failure_timeout_and_interruption_cleanup(self):
        for script, timeout, expected in (("raise SystemExit(7)", 5, 7),
                                          ("import time; time.sleep(120)", .1, 124)):
            with self.subTest(expected=expected):
                code, _, receipt = self.run_case(script, timeout)
                self.assertEqual(code, expected)
                self.assertTrue(receipt["cleanup_complete"])
                self.assertTrue(receipt["data_removed"])
        with mock.patch.object(runner, "wait_scenario", side_effect=KeyboardInterrupt):
            code, _, receipt = self.run_case()
        self.assertEqual(code, 130)
        self.assertTrue(receipt["cleanup_complete"])

    def test_checkout_cache_uses_case_home_and_is_removed_without_touching_user_cache(self):
        user_home = self.root / "normal-home"
        user_cache = user_home / "Library/Caches/zwai/zwai.app"
        user_cache.mkdir(parents=True)
        sentinel = user_cache / "keep"
        sentinel.write_text("user bundle")
        self.executable.write_text("#!" + sys.executable + "\nfrom pathlib import Path\nimport time\n"
            "cache=Path.home()/'Library/Caches/zwai/zwai.app'\ncache.mkdir(parents=True,exist_ok=True)\n"
            "(cache/'case-bundle').write_text('temporary app')\ntime.sleep(120)\n")
        scenario = """import json,os,time
from pathlib import Path
cache=Path.home()/'Library/Caches/zwai/zwai.app'
deadline=time.monotonic()+5
while not (cache/'case-bundle').exists() and time.monotonic()<deadline:
 time.sleep(.01)
assert (cache/'case-bundle').read_text() == 'temporary app'
Path(os.environ['ZWAI_NATIVE_EVIDENCE'],'home.json').write_text(json.dumps(dict(home=str(Path.home()),cache=str(cache))))
"""
        with mock.patch.dict(os.environ, {"HOME": str(user_home)}):
            code, evidence, receipt = self.run_case(scenario)
            self.assertEqual(os.environ["HOME"], str(user_home))
        self.assertEqual(code, 0)
        paths = json.loads((evidence / "home.json").read_text())
        self.assertNotEqual(Path(paths["home"]), user_home)
        self.assertTrue(Path(paths["home"]).is_relative_to(Path(receipt["case_root"])))
        self.assertFalse(Path(paths["home"]).exists())
        self.assertFalse(Path(paths["cache"]).exists())
        self.assertEqual(list(user_cache.iterdir()), [sentinel])
        self.assertEqual(sentinel.read_text(), "user bundle")

    def test_completed_scenario_cannot_mask_failed_cleanup_receipt(self):
        real_save = runner.save_lock
        writes = []
        def fail_final_receipt(stream, row):
            writes.append(row["cleanup_complete"])
            if row["cleanup_complete"]:
                raise OSError("cleanup receipt could not be persisted")
            return real_save(stream, row)
        with mock.patch.object(runner, "save_lock", side_effect=fail_final_receipt):
            code, _, receipt = self.run_case()
        self.assertEqual(writes, [False, True])
        self.assertNotEqual(code, 0)
        self.assertEqual(receipt["scenario_exit"], 0)
        self.assertIn("could not be persisted", receipt["failure"])
        self.assertFalse(json.loads(self.lock.read_text())["cleanup_complete"])
        code, _, blocked = self.run_case()
        self.assertNotEqual(code, 0)
        self.assertFalse(blocked["launched"])

    def test_cancellation_before_launch_keeps_interrupted_result(self):
        with mock.patch.object(runner, "require_guest", side_effect=KeyboardInterrupt), \
                mock.patch.object(runner.subprocess, "Popen") as launch:
            code, _, receipt = self.run_case()
        self.assertEqual(code, 130)
        self.assertEqual(receipt["exit_code"], 130)
        self.assertEqual(receipt["failure"], "interrupted")
        self.assertFalse(receipt["launched"])
        launch.assert_not_called()

    def test_detached_engine_is_removed_but_unrelated_process_survives(self):
        unrelated_data = self.root / "unrelated-data"
        unrelated_data.mkdir()
        sentinel = unrelated_data / "keep"
        sentinel.write_text("untouched")
        unrelated = subprocess.Popen([sys.executable, "-c", "import time; time.sleep(120)",
                                      "--data-dir", str(unrelated_data)], start_new_session=True)
        self.addCleanup(unrelated.wait)
        self.addCleanup(lambda: unrelated.poll() is None and unrelated.kill())
        engine = """import os, signal, time
from pathlib import Path
signal.signal(signal.SIGTERM, signal.SIG_IGN)
pid_file = Path(os.environ['ZWAI_HOME'], 'engine-pid')
pending = pid_file.with_suffix('.tmp')
pending.write_text(str(os.getpid()), encoding='ascii')
pending.replace(pid_file)
time.sleep(120)
"""
        self.executable.write_text(f"#!{sys.executable}\nimport os, subprocess, sys, time\n"
            f"subprocess.Popen([sys.executable, '-c', {engine!r}, 'engine', "
            "'--data-dir=' + os.environ['ZWAI_HOME']], start_new_session=True)\ntime.sleep(120)\n")
        scenario = """import os, time
from pathlib import Path
pid_file = Path(os.environ['ZWAI_HOME'], 'engine-pid')
deadline = time.monotonic() + 5
while True:
    try:
        raw_pid = pid_file.read_text(encoding='ascii')
    except FileNotFoundError:
        if time.monotonic() >= deadline:
            raise AssertionError('detached engine did not publish its ready PID') from None
        time.sleep(.01)
        continue
    break
assert raw_pid.isdecimal() and int(raw_pid) > 0, f'invalid detached engine PID: {raw_pid!r}'
output = Path(os.environ['ZWAI_NATIVE_EVIDENCE'], 'engine-pid')
with os.fdopen(os.open(output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), 'w') as stream:
    stream.write(raw_pid)
"""
        code, evidence, receipt = self.run_case(scenario)
        self.assertEqual(code, 0, (receipt, (evidence / "scenario.stderr.log").read_text()))
        pid = int((evidence / "engine-pid").read_text())
        self.assertIsNone(runner.process_argv(pid))
        self.assertTrue(receipt["cleanup_complete"])
        self.assertIsNone(unrelated.poll())
        self.assertEqual(sentinel.read_text(), "untouched")

    def test_lock_conflict_refuses_before_launch_and_stale_cleanup_blocks_next(self):
        with runner.case_lock():
            code, _, receipt = self.run_case()
        self.assertNotEqual(code, 0)
        self.assertFalse(receipt["launched"])
        self.lock.write_text(json.dumps({"cleanup_complete": False, "case_id": "old"}))
        code, _, receipt = self.run_case()
        self.assertNotEqual(code, 0)
        self.assertFalse(receipt["launched"])

    def test_cleanup_failure_preserves_case_and_blocks_next_launch(self):
        captured = []
        def pretend_survivor(bundle, data, processes, **kwargs):
            captured.extend(processes)
            return [999999]
        real_save = runner.save_lock
        writes = []
        def save_once(stream, row):
            writes.append(row["cleanup_complete"])
            if len(writes) > 1:
                stream.seek(0)
                stream.truncate()
                raise OSError("failed lock rewrite")
            return real_save(stream, row)
        with mock.patch.object(runner, "stop_owned", side_effect=pretend_survivor), \
                mock.patch.object(runner, "save_lock", side_effect=save_once):
            code, _, receipt = self.run_case()
        self.assertEqual(writes, [False])
        self.assertFalse(json.loads(self.lock.read_text())["cleanup_complete"])
        self.assertNotEqual(code, 0)
        self.assertFalse(receipt["cleanup_complete"])
        self.assertFalse(receipt["data_removed"])
        self.assertEqual(receipt["remaining_owned_pids"], [999999])
        # The fixture subprocess must still be reaped, even when simulating a survivor.
        runner.stop_owned(Path(receipt["app_copy"]), Path(receipt["data_dir"]), captured, grace=.1)
        self.assertTrue(Path(receipt["data_dir"]).exists())
        code, _, next_receipt = self.run_case()
        self.assertNotEqual(code, 0)
        self.assertFalse(next_receipt["launched"])

    def test_exact_identity_does_not_match_siblings_or_embedded_argument_text(self):
        bundle, data = Path("/tmp/one.app"), Path("/tmp/data")
        for argv in (["/tmp/one.app/Contents/MacOS/app"], ["x", "--data-dir", str(data)],
                     ["x", "--data-dir=" + str(data)]):
            self.assertTrue(runner.owns_argv(argv, bundle, data))
        for argv in (["/tmp/one.app-other/app"], ["x", "--data-dir", str(data) + "-other"],
                     ["x", "--data-dir=" + str(data) + "-other"], ["x", "echo --data-dir /tmp/data"]):
            self.assertFalse(runner.owns_argv(argv, bundle, data))

    def test_completed_case_cannot_share_data_with_next_case(self):
        first = self.run_case()[2]
        second = self.run_case()[2]
        self.assertNotEqual(first["case_id"], second["case_id"])
        self.assertNotEqual(first["data_dir"], second["data_dir"])
        self.assertNotEqual(first["workspace"], second["workspace"])
        self.assertTrue(first["cleanup_complete"] and second["cleanup_complete"])

    def test_engine_and_scenario_helpers_survive_parent_exit_but_not_case_cleanup(self):
        # The engine's tool has neither bundle nor data argv markers. Its private
        # process group remains ours after the engine leader has already exited.
        engine_code = ("import subprocess,sys,os; from pathlib import Path; "
                       "p=subprocess.Popen([sys.executable,'-c','import time; time.sleep(120)']); "
                       "Path(os.environ['ZWAI_NATIVE_EVIDENCE'],'tool-pid').write_text(str(p.pid))")
        self.executable.write_text("#!" + sys.executable + "\nimport subprocess,sys,os,time\nfrom pathlib import Path\n"
            "engine=subprocess.Popen([sys.executable,'-c'," + repr(engine_code) + ", 'engine','--data-dir',os.environ['ZWAI_HOME']],start_new_session=True)\n"
            "engine.wait()\nPath(os.environ['ZWAI_NATIVE_EVIDENCE'],'engine-exited').write_text(str(engine.pid))\n"
            "time.sleep(120)\n")
        scenario = """import subprocess,sys,os,time
from pathlib import Path
child="import os,time; from pathlib import Path; os.setpgrp(); Path(os.environ['ZWAI_NATIVE_EVIDENCE'],'scenario-helper-pid').write_text(str(os.getpid())); time.sleep(120)"
subprocess.Popen([sys.executable,'-c',child])
evidence=Path(os.environ['ZWAI_NATIVE_EVIDENCE'])
deadline=time.monotonic()+5
while not all((evidence/name).is_file() for name in ('tool-pid','engine-exited','scenario-helper-pid')):
 assert time.monotonic()<deadline, 'fixture actors did not reach the ownership boundary'
 time.sleep(.01)
"""
        code, evidence, receipt = self.run_case(scenario)
        self.assertEqual(code, 0)
        self.assertTrue(receipt["cleanup_complete"])
        for name in ("tool-pid", "engine-exited", "scenario-helper-pid"):
            self.assertIsNone(runner.process_argv(int((evidence / name).read_text())))

    def test_immediate_detached_helper_is_owned_after_parent_disappears(self):
        code = ("import subprocess,sys,os; from pathlib import Path; "
                "p=subprocess.Popen([sys.executable,'-c','import time; time.sleep(120)'],start_new_session=True); "
                "Path(os.environ['ZWAI_NATIVE_EVIDENCE'],'escaped-pid').write_text(str(p.pid))")
        self.executable.write_text("#!" + sys.executable + "\n" + code + "\n")
        # Even without any lifecycle samples, inherited case identity attributes
        # the surviving detached helper after its root already disappeared.
        scenario = """import os,time
from pathlib import Path
p=Path(os.environ['ZWAI_NATIVE_EVIDENCE'],'escaped-pid')
deadline=time.monotonic()+5
while not p.exists() and time.monotonic()<deadline:
 time.sleep(.01)
assert p.exists()
time.sleep(.2)
"""
        def wait_without_sampling(process, timeout):
            return process.wait(timeout=timeout)
        original_sample = runner.ProcessScope.sample
        def skip_first_snapshot(scope):
            if not getattr(scope, "initial_skipped", False):
                scope.initial_skipped = True
                return []
            return original_sample(scope)
        with mock.patch.object(runner, "wait_scenario", side_effect=wait_without_sampling), \
                mock.patch.object(runner.ProcessScope, "sample", skip_first_snapshot):
            status, evidence, receipt = self.run_case(scenario)
        self.assertEqual(status, 0)
        self.assertTrue(receipt["cleanup_complete"])
        self.assertIsNone(runner.process_argv(int((evidence / "escaped-pid").read_text())))
        self.assertEqual(runner.case_marker([b"SECRET=never-return", b"ZWAI_NATIVE_CASE_ID=ours"]), "ours")

    def test_real_cli_sigterm_cleans_and_cross_process_lock_refuses(self):
        evidence = self.root / "cli-evidence"
        wrapper = ("import importlib.util,sys; "
                   "s=importlib.util.spec_from_file_location('runner',sys.argv[1]); "
                   "r=importlib.util.module_from_spec(s); s.loader.exec_module(r); "
                   "r.require_guest=lambda:None; r.LOCK_PATH=r.Path(sys.argv[2]); "
                   "raise SystemExit(r.main(sys.argv[3:]))")
        command = [sys.executable, "-c", wrapper, str(SCRIPT), str(self.lock),
                   "--app", str(self.app), "--evidence", str(evidence), "--timeout", "30", "--",
                   sys.executable, "-c", "import time; print('ready',flush=True); time.sleep(120)"]
        process = subprocess.Popen(command, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        self.addCleanup(lambda: process.poll() is None and process.kill())
        for _ in range(200):
            log = evidence / "scenario.stdout.log"
            if log.exists() and "ready" in log.read_text():
                break
            if process.poll() is not None:
                _, errors = process.communicate()
                receipt_path = evidence / "cleanup.json"
                self.fail("headless CLI exited before readiness: " + errors.decode()
                          + (receipt_path.read_text() if receipt_path.exists() else "no cleanup receipt"))
            time.sleep(.02)
        else:
            self.fail("headless CLI scenario did not start")
        with mock.patch.dict(os.environ, {"TMPDIR": "/different/tmp"}):
            code, _, rejected = self.run_case()
        self.assertNotEqual(code, 0)
        self.assertFalse(rejected["launched"])
        process.send_signal(signal.SIGTERM)
        _, errors = process.communicate(timeout=10)
        self.assertEqual(process.returncode, 130, errors.decode())
        receipt = json.loads((evidence / "cleanup.json").read_text())
        self.assertTrue(receipt["cleanup_complete"])
        self.assertFalse(Path(receipt["data_dir"]).exists())

    def test_invalid_app_inputs_and_cli_validation_leave_no_live_case(self):
        for invalid in ("missing", "../outside", ""):
            with self.subTest(executable=invalid):
                with (self.app / "Contents/Info.plist").open("wb") as stream:
                    plistlib.dump({"CFBundleExecutable": invalid}, stream)
                code, _, receipt = self.run_case()
                self.assertNotEqual(code, 0)
                self.assertTrue(receipt["cleanup_complete"])
                self.assertFalse(receipt["launched"])
        with self.assertRaises(ValueError):
            runner.run_case(self.app, self.app / "evidence", 1, ["true"])
        for timeout, command in ((0, ["true"]), (float("nan"), ["true"]), (1, [])):
            code = runner.run_case(self.app, self.root / str(time.monotonic_ns()), timeout, command)
            self.assertNotEqual(code, 0)
        with mock.patch.object(runner, "run_case", return_value=0) as run:
            self.assertEqual(runner.main(["--app", str(self.app), "--evidence", str(self.root / "main"),
                                          "--timeout", "1", "--", "true"]), 0)
            self.assertEqual(run.call_args.args[-1], ["true"])
        with mock.patch.object(runner, "run_case", side_effect=ValueError("invalid")), redirect_stderr(io.StringIO()):
            with self.assertRaises(SystemExit) as outcome:
                runner.main(["--app", str(self.app), "--evidence", str(self.root / "main"), "--timeout", "1"])
            self.assertEqual(outcome.exception.code, 2)

    def test_non_dictionary_bundle_metadata_is_reported_without_launch(self):
        with (self.app / "Contents/Info.plist").open("wb") as stream:
            plistlib.dump(["not bundle metadata"], stream)
        with mock.patch.object(runner.subprocess, "Popen") as launch, \
                mock.patch.object(runner.ProcessScope, "sample", return_value=[]):
            code, _, receipt = self.run_case()
        self.assertEqual(code, 2)
        self.assertIn("dictionary", receipt["failure"])
        self.assertTrue(receipt["cleanup_complete"])
        self.assertTrue(receipt["data_removed"])
        launch.assert_not_called()

    def test_engine_evidence_copy_failure_keeps_cleanup_refusal_latched(self):
        original = runner.shutil.copyfileobj
        def fail_engine_copy(source, destination, *args, **kwargs):
            if Path(source.name).name == "engine.log":
                raise OSError("engine evidence write refused")
            return original(source, destination, *args, **kwargs)
        script = "import os; from pathlib import Path; Path(os.environ['ZWAI_HOME'],'engine.log').write_text('engine trace')"
        with mock.patch.object(runner.shutil, "copyfileobj", side_effect=fail_engine_copy):
            code, evidence, receipt = self.run_case(script)
        self.assertEqual(code, 3)
        self.assertFalse(receipt["cleanup_complete"])
        self.assertFalse(receipt["data_removed"])
        self.assertIn("engine evidence write refused", receipt["cleanup_error"])
        self.assertTrue(Path(receipt["case_root"]).exists())
        self.assertFalse(json.loads(self.lock.read_text())["cleanup_complete"])
        self.assertEqual((evidence / "engine.log").stat().st_mode & 0o777, 0o600)

    def test_engine_log_persists_after_data_removal_and_io_failure_latches_lock(self):
        scenario = "import os; from pathlib import Path; Path(os.environ['ZWAI_HOME'],'engine.log').write_text('engine trace')"
        code, evidence, _ = self.run_case(scenario)
        self.assertEqual(code, 0)
        self.assertEqual((evidence / "engine.log").read_text(), "engine trace")
        with mock.patch.object(runner.shutil, "rmtree", side_effect=OSError("cannot remove")):
            code, _, receipt = self.run_case()
        self.assertEqual(code, 3)
        self.assertFalse(receipt["cleanup_complete"])
        self.assertIn("cannot remove", receipt["cleanup_error"])

    def test_default_lock_identity_is_independent_of_tmpdir(self):
        paths = []
        for directory in ("/tmp/first", "/tmp/second"):
            with mock.patch.dict(os.environ, {"TMPDIR": directory}), \
                    mock.patch.object(tempfile, "gettempdir", return_value=directory):
                paths.append(runpy.run_path(str(SCRIPT))["LOCK_PATH"])
        self.assertEqual(paths[0], paths[1])
        self.assertEqual(paths[0], Path("/tmp") / f"zwai-native-macos-{os.getuid()}.lock")

    def test_corrupt_lock_is_not_silently_reused(self):
        self.lock.write_text("invalid json")
        code, _, receipt = self.run_case()
        self.assertNotEqual(code, 0)
        self.assertFalse(receipt["launched"])

    def test_guest_gate_fails_closed_for_host_missing_sysctl_and_other_os(self):
        mock.patch.stopall()
        for system, result in (("Linux", b"1\n"), ("Darwin", b"0\n"), ("Darwin", b"")):
            with self.subTest(system=system, result=result), mock.patch.object(runner.platform, "system", return_value=system), \
                    mock.patch.object(runner.subprocess, "check_output", return_value=result):
                with self.assertRaises(RuntimeError):
                    runner.require_guest()
        with mock.patch.object(runner.platform, "system", return_value="Darwin"), \
                mock.patch.object(runner.subprocess, "check_output", return_value=b"1\n"):
            runner.require_guest()
        for error in (FileNotFoundError(), subprocess.TimeoutExpired("sysctl", 5)):
            with mock.patch.object(runner.platform, "system", return_value="Darwin"), \
                    mock.patch.object(runner.subprocess, "check_output", side_effect=error):
                with self.assertRaises(RuntimeError):
                    runner.require_guest()

    def test_host_refusal_never_launches_or_creates_case(self):
        with mock.patch.object(runner, "require_guest", side_effect=RuntimeError("physical host refused")), \
                mock.patch.object(runner.subprocess, "Popen") as launch:
            code, _, receipt = self.run_case()
        self.assertNotEqual(code, 0)
        launch.assert_not_called()
        self.assertFalse(receipt["virtualized"])
        self.assertFalse(receipt["launched"])

    def procargs_fixture(self, failures):
        raw = bytes(ctypes.c_int(2)) + b"/fixture\0\0fixture\0arg\0ZWAI_NATIVE_CASE_ID=fixture-id\0SECRET=never-export\0"
        phases = []
        def sysctl(mib, count, output, size, *unused):
            phase = "size" if output is None else "read"
            phases.append(phase)
            if failures and failures[0][0] == phase:
                _, error = failures.pop(0)
                ctypes.set_errno(error)
                return -1
            ctypes.cast(size, ctypes.POINTER(ctypes.c_size_t)).contents.value = len(raw)
            if output is not None:
                ctypes.memmove(output, raw, len(raw))
            return 0
        library = mock.Mock(sysctl=mock.Mock(side_effect=sysctl))
        return library, phases

    def test_process_arguments_retry_bounded_exec_and_exit_races(self):
        for phase in ("size", "read"):
            for error in (errno.EIO, errno.ENOMEM):
                with self.subTest(phase=phase, error=error):
                    library, phases = self.procargs_fixture([(phase, error)])
                    with mock.patch.object(runner.platform, "system", return_value="Darwin"), \
                            mock.patch.object(runner.ctypes, "CDLL", return_value=library), \
                            mock.patch.object(runner.time, "sleep") as pause:
                        self.assertEqual(runner.process_identity(123), (["fixture", "arg"], "fixture-id"))
                    self.assertEqual(pause.call_count, 1)
                    self.assertEqual(phases[-2:], ["size", "read"])
        library, phases = self.procargs_fixture([("read", errno.EIO), ("size", errno.ESRCH)])
        with mock.patch.object(runner.platform, "system", return_value="Darwin"), \
                mock.patch.object(runner.ctypes, "CDLL", return_value=library), \
                mock.patch.object(runner.time, "sleep"):
            self.assertEqual(runner.process_identity(123), (None, None))
        self.assertEqual(phases, ["size", "read", "size"])

    def test_unreadable_live_process_remains_failure_after_retry_limit(self):
        for phase in ("size", "read"):
            for error, attempts in ((errno.EIO, 3), (errno.ENOMEM, 3), (errno.ENOSYS, 1)):
                with self.subTest(phase=phase, error=error):
                    library, phases = self.procargs_fixture([(phase, error)] * attempts)
                    with mock.patch.object(runner.platform, "system", return_value="Darwin"), \
                            mock.patch.object(runner.ctypes, "CDLL", return_value=library), \
                            mock.patch.object(runner.time, "sleep") as pause:
                        with self.assertRaises(OSError) as raised:
                            runner.process_identity(123)
                    self.assertEqual(raised.exception.errno, error)
                    self.assertIn("123", str(raised.exception))
                    self.assertEqual(phases.count(phase), attempts)
                    self.assertEqual(pause.call_count, attempts - 1)

    def test_unreadable_held_child_is_reaped_before_complete_inventory_unlocks_next_case(self):
        original_launch, original_identity = runner.subprocess.Popen, runner.process_identity
        processes = []
        def launch(command, *args, **kwargs):
            process = original_launch(command, *args, **kwargs)
            if len(command) > 1 and command[1] == "desktop":
                processes.append(process)
            return process
        def identity(pid):
            if any(process.pid == pid for process in processes):
                raise OSError(errno.EIO, f"cannot inspect process arguments for pid {pid}")
            return original_identity(pid)
        try:
            with mock.patch.object(runner.subprocess, "Popen", side_effect=launch), \
                    mock.patch.object(runner, "process_identity", side_effect=identity):
                code, _, receipt = self.run_case()
            self.assertEqual(code, 2)
            self.assertIn(str(processes[0].pid), receipt["failure"])
            self.assertIn("cannot inspect process arguments", receipt["failure"])
            self.assertNotIn("cleanup_error", receipt)
            self.assertTrue(receipt["cleanup_complete"])
            self.assertTrue(receipt["data_removed"])
            self.assertEqual(receipt["remaining_owned_pids"], [])
            self.assertFalse(Path(receipt["data_dir"]).exists())
            self.assertEqual(receipt["direct_child_cleanup"], [dict(
                pid=processes[0].pid, signals=["TERM"], wait_errors=[],
                outcome="terminated", returncode=-signal.SIGTERM)])
            self.assertEqual(processes[0].poll(), -signal.SIGTERM)
            code, _, following = self.run_case()
            self.assertEqual(code, 0)
            self.assertTrue(following["launched"])
            self.assertTrue(following["cleanup_complete"])
        finally:
            for process in processes:
                if process.poll() is None:
                    process.kill()
                process.wait()


if __name__ == "__main__":
    unittest.main()
