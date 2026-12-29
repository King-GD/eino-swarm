"""Exercise managed Mac admission without a VM or real account."""

from contextlib import nullcontext
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import uuid

import native_macos_pool as pool
import native_macos_ready as ready
import native_macos_special as special
import release_native


class ReadyTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.vm = str(uuid.uuid4())
        self.profile = dict(vm_id=self.vm, vm_name="ci-macOS", uid=501)

    def listing(self, state):
        return f"UUID Status Name\n{self.vm.upper()} {state} ci-macOS"

    def test_stopped_guest_uses_visible_start_and_rechecks_real_size(self):
        replies = [self.listing("stopped"), "", "", "", self.listing("started"), ""]

        def control(command, timeout):
            return dict(exit_code=0, stdout=replies.pop(0), stderr="", timed_out=False)

        with (
            patch.object(ready.access, "run", side_effect=control) as run,
            patch.object(
                pool,
                "connect",
                side_effect=[
                    RuntimeError("pinned ci-macOS identity unavailable"),
                    ["ssh"],
                ],
            ),
            patch.object(
                pool,
                "remote",
                side_effect=[
                    b"88 88 False unknown no",
                    b"501 501 True unknown no",
                    b"501 501 True True yes",
                    b"943 792",
                    b"1480 925",
                ],
            ),
            patch.object(ready.time, "sleep"),
        ):
            self.assertEqual(ready.prepare(pool, self.profile, self.root), ["ssh"])
        self.assertEqual(run.call_args_list[3].args[0], ["utmctl", "start", self.vm])
        self.assertIn("AXRaise", run.call_args_list[-1].args[0][-1])
        self.assertTrue((self.root / "connection-0/blocked.json").exists())
        self.assertEqual(
            json.loads((self.root / "display-1.json").read_bytes())["width"], 1480
        )

    def test_refuses_ambiguous_identity_and_utm_false_success(self):
        other = self.listing("started").replace(self.vm.upper(), str(uuid.uuid4()))
        for idx, (listing, err) in enumerate(
            ((other, ""), (self.listing("started"), "OSStatus -609"))
        ):
            with (
                patch.object(
                    ready.access,
                    "run",
                    return_value=dict(
                        exit_code=0, stdout=listing, stderr=err, timed_out=False
                    ),
                ),
                self.assertRaises((ValueError, RuntimeError)),
            ):
                ready.status(self.profile, self.root / str(idx))

    def test_running_vm_no_restart_and_no_narrow_submission(self):
        with (
            patch.object(ready, "status", return_value="started"),
            patch.object(ready, "checked") as control,
            patch.object(ready.time, "sleep"),
            patch.object(pool, "connect", return_value=["ssh"]),
            patch.object(
                pool,
                "remote",
                side_effect=[b"501 501 True True yes"] + [b"943 792"] * 12,
            ),
            self.assertRaisesRegex(RuntimeError, "too small"),
        ):
            ready.prepare(pool, self.profile, self.root)
        self.assertEqual(control.call_count, 1)
        self.assertIn("Fill", control.call_args.args[0][-1])

    def test_crashed_control_app_requires_fresh_stopped_state(self):
        failure = RuntimeError("control exited")
        for alive, status, retry in (
            ("true", "stopped", False),
            ("false", "started", False),
            ("false", "stopped", True),
        ):
            with (
                patch.object(
                    ready,
                    "checked",
                    side_effect=["", "", failure, alive, "", "", "", ""],
                ) as checked,
                patch.object(ready, "status", return_value=status),
            ):
                if retry:
                    ready.boot(self.profile, self.root)
                else:
                    with self.assertRaises(RuntimeError):
                        ready.boot(self.profile, self.root)
                starts = [
                    call
                    for call in checked.call_args_list
                    if call.args[0][:2] == ["utmctl", "start"]
                ]
                self.assertEqual(len(starts), 2 if retry else 1)

    def test_foreign_user_cannot_advance_to_display_or_input(self):
        with (
            patch.object(pool, "remote", return_value=b"502 502 True False yes"),
            patch.object(ready.time, "monotonic", side_effect=[0, 181]),
            self.assertRaises(TimeoutError),
        ):
            ready.wait_console(pool, [], self.profile, self.root)
        self.assertFalse(
            json.loads((self.root / "console-probe-0.json").read_bytes())["ready"]
        )

    def test_load_spike_restarts_quiet_interval(self):
        with (
            patch.object(pool, "remote", return_value=b"12 { 1 2 3 }"),
            patch.object(
                pool,
                "host_capacity",
                return_value=(8, 8, 16),
            ),
            patch.object(pool, "host_busy", side_effect=[0.3, 0.9] + [0.2] * 10),
            patch.object(
                pool.time,
                "monotonic",
                side_effect=[0, 1, 1, 6, 6]
                + [t for t in range(16, 106, 10) for _ in range(2)]
                + [106],
            ),
            patch.object(pool.time, "sleep"),
        ):
            self.assertTrue(pool.wait_capacity([], self.root, 200, stable=True))
        records = [
            json.loads(line)
            for line in (self.root / "capacity.jsonl").read_text().splitlines()
        ]
        self.assertEqual([r["ready"] for r in records], [False] * 11 + [True])

    def test_cpu_sampler_and_gap_reset(self):
        with patch.object(
            pool.subprocess, "check_output", return_value="100.0\n 50.0\n"
        ) as ps:
            self.assertEqual(pool.host_busy(2), 0.75)
            self.assertEqual(ps.call_args.args[0], ["/bin/ps", "-A", "-o", "%cpu="])
            ps.return_value = ""
            with self.assertRaises(RuntimeError):
                pool.host_busy(2)
        with (
            patch.object(pool, "remote", return_value=b"12 { 1 2 3 }"),
            patch.object(pool, "host_capacity", return_value=(1, 8, 16)),
            patch.object(pool, "host_busy", return_value=0.1),
            patch.object(
                pool.time,
                "monotonic",
                side_effect=[0, 1, 1, 31, 31, 41, 41, 51, 51, 61],
            ),
            patch.object(pool.time, "sleep"),
        ):
            self.assertTrue(
                pool.wait_capacity([], self.root, 120, stable=True, quiet=30)
            )
        rows = [
            json.loads(line)
            for line in (self.root / "capacity.jsonl").read_text().splitlines()
        ]
        self.assertEqual([r["ready"] for r in rows], [False] * 4 + [True])

    def test_session_is_private_and_bound_to_release(self):
        profile = self.root / "access.json"
        profile.write_text("{}")
        self.assertFalse(ready.managed_inputs(profile, None))
        adapter = self.root / "release-session"
        ref = self.root / "login-reference.png"
        for f in (adapter, ref):
            f.touch(mode=0o700)
        cfg = dict(
            profile=str(profile),
            rounds=1,
            assets={profile.name: release_native.digest(profile)},
            ax=str(adapter),
            writer=str(adapter),
            binding=str(adapter),
        )
        (self.root / "release-session.json").touch()

        def identity():
            return release_native.bind([profile], cfg, "1.2.3", "a" * 40, "macos")

        before = identity()
        ref.write_bytes(b"changed")
        self.assertNotEqual(identity(), before)
        adapter.chmod(0o755)
        with self.assertRaises(ValueError):
            identity()
        adapter.unlink()
        adapter.symlink_to(ref)
        with self.assertRaises(ValueError):
            identity()

    def test_special_refuses_relock_before_terminal_or_arm(self):
        cfg = dict(
            profile="profile",
            vm_id=self.vm,
            rounds=1,
            phases=["baseline", "renderer"],
            ax="ax",
            assets={"app.zip": "digest"},
            writer="writer",
            binding="binding",
        )
        with (
            patch.object(pool.access, "load_profile", return_value=self.profile),
            patch("native_macos_smoke.validate_helper"),
            patch("release_host_lease.HostValidationLease", return_value=nullcontext()),
            patch.object(
                ready, "managed_inputs", return_value=[Path("/private/adapter")]
            ),
            patch.object(ready, "prepare", return_value=["ssh"]),
            patch.object(pool, "wait_capacity", return_value=True),
            patch.object(pool, "stage", return_value="/tmp/stage"),
            patch.object(pool, "desktop", return_value=nullcontext()) as desktop,
            patch.object(
                pool, "remote", side_effect=[b"501 501 True True yes", b"1480 925"]
            ) as remote,
            self.assertRaisesRegex(RuntimeError, "before submission"),
        ):
            special.run(
                self.root, cfg, [Path("app.zip")], "1.2.3", "a" * 40, "id", self.fail
            )
        self.assertEqual(desktop.call_args.args[2], ["/private/adapter"])
        self.assertEqual(remote.call_count, 2)


class Frame:
    """Small grayscale fixture with the image methods used by the private adapter."""

    def __init__(self, width, height, background=80):
        self.size = width, height
        self.width, self.height = self.size
        self.data = bytearray([background]) * (width * height)

    def convert(self, mode):
        if mode != "L":
            raise ValueError(mode)
        return self

    def crop(self, box):
        x, y, right, bottom = box
        result = Frame(right - x, bottom - y)
        result.data = b"".join(
            self.data[row * self.width + x : row * self.width + right]
            for row in range(y, bottom)
        )
        return result

    def tobytes(self):
        return bytes(self.data)

    def getpixel(self, point):
        x, y = point
        return self.data[y * self.width + x]

    def mark(self, left, top, width, height, value=235):
        for y in range(top, top + height):
            start = y * self.width + left
            self.data[start : start + width] = bytes([value]) * width

    def paint_login(self, x, y):
        for i in range(30):
            self.mark(x - 15, y - 100 + i, 30, 1, 30 if i % 3 else 220)
        for i in (0, 2, 3, 7, 9):
            self.mark(x - 4, y - 43 + i, 9, 1)
            self.mark(x - 60, y - 5 + i, 28, 1, 180)


class GeometryTest(unittest.TestCase):
    def test_changed_resolution_wallpaper_and_duplicates(self):
        from native_macos_login import locate, empty_field

        ref = Frame(1920, 925)
        ref.paint_login(960, 835)
        current = Frame(1480, 900, 110)
        current.paint_login(740, 815)
        self.assertEqual(locate(current, ref), (740, 815))
        self.assertEqual(empty_field(current, ref, (740, 811)), (740, 815))
        current.mark(671, 805, 130, 22)
        with self.assertRaises(ValueError):
            empty_field(current, ref, (740, 815))
        current.paint_login(740, 742)
        with self.assertRaises(ValueError):
            locate(current, ref)
        for frame in (Frame(943, 792), Frame(1480, 900, 0)):
            with self.assertRaises(ValueError):
                locate(frame, ref)

    def test_caret_is_not_a_dot(self):
        from native_macos_login import masked_count

        for light in (65, 150):
            frame = Frame(160, 40, light)
            for x in (26, 37, 48):
                frame.mark(x, 18, 6, 5)
            self.assertEqual(masked_count(frame, (80, 20)), 3)
            frame.mark(56, 17, 2, 7)
            self.assertEqual(masked_count(frame, (80, 20)), 3)
            frame.mark(37, 18, 12, 5)
            with self.assertRaises(ValueError):
                masked_count(frame, (80, 20))


class ReleaseRoundTest(unittest.TestCase):
    def test_failed_smoke_never_launches_campaign(self):
        from native_macos_queue import release_round

        for failure in ("cleanup", "budget", "admission", "scenario"):
            with (
                patch("native_macos_queue.run_round", return_value={"status": failure}),
                patch.object(special, "run_round") as run,
            ):
                row = release_round(Path("/case/001"), "digest", {"smoke": True})
                self.assertEqual(
                    row["status"], "cleanup" if failure == "cleanup" else "runner"
                )
                self.assertEqual(row["smoke"]["status"], failure)
                run.assert_not_called()

    def test_campaign_waits_for_smoke_and_keeps_both_receipts(self):
        from native_macos_queue import release_round

        calls = []

        def smoke(folder, digest):
            calls.append((folder, digest))
            return dict(status="passed", case_id="smoke")

        def campaign(folder, spec):
            calls.append((folder, spec))
            return dict(status="passed", case_id="campaign")

        with (
            patch("native_macos_queue.run_round", side_effect=smoke),
            patch.object(special, "run_round", side_effect=campaign),
        ):
            row = release_round(Path("/case/001"), "digest", {"smoke": True})
        self.assertEqual(
            calls,
            [(Path("/case/001-smoke"), "digest"), (Path("/case/001"), {"smoke": True})],
        )
        self.assertEqual(
            (row["case_id"], row["smoke"]["case_id"]), ("campaign", "smoke")
        )


class LaunchTest(unittest.TestCase):
    def test_actual_launch_script_refuses_nonexecutable_entry(self):
        import subprocess

        with (
            tempfile.TemporaryDirectory() as tmp,
            patch.object(pool, "remote") as remote,
        ):
            stage = Path(tmp)
            for relative in (
                "start.command",
                "bin/native-macos-ax",
                "package/zwai.app/Contents/MacOS/zwai",
            ):
                path = stage / relative
                path.parent.mkdir(exist_ok=True, parents=True)
                path.touch(mode=0o700)
            directory = "/tmp/zwai-smoke.test0001"
            pool.open_terminal([], directory)
            script = remote.call_args.args[1].replace(directory, tmp)
            self.assertIn("/usr/bin/open -a", script)
            script = script.split("/usr/bin/open -a")[0] + "echo launched"

            def execute():
                return subprocess.run(
                    ["/bin/sh", "-c", script], capture_output=True, text=True
                )

            for f in stage.rglob("*"):
                if f.is_file():
                    f.chmod(0o644)
                    result = execute()
                    self.assertNotEqual(result.returncode, 0)
                    self.assertNotIn("launched", result.stdout)
                    f.chmod(0o700)
            self.assertEqual(execute().stdout, "launched\n")


class RetirementTest(unittest.TestCase):
    def test_real_stage_cleanup_checks_live_actor_and_receipts(self):
        import fcntl
        import hashlib
        import subprocess
        import sys

        with (
            tempfile.TemporaryDirectory() as owned,
            tempfile.TemporaryDirectory() as receipts,
        ):
            tmp = "/tmp/zwai-smoke.testA123"
            stage = Path(owned)
            root = Path(receipts)
            job = dict(request="f" * 32, generation="a" * 32, rounds=1)
            done = dict(job, passed=True)
            inbox = stage / "inbox"
            inbox.mkdir()
            (inbox / (job["request"] + ".claimed")).touch()
            result = stage / "results" / job["request"]
            result.mkdir(parents=True)
            for path in (stage, root):
                (path / "input.tar").write_bytes(b"immutable")
            pool.save_json(
                root / "stage.json",
                dict(path=tmp, sha256=hashlib.sha256(b"immutable").hexdigest()),
            )
            pool.save_json(root / "done.json", done)
            pool.save_json(result / "done.json", done)
            pool.save_json(stage / "service.json", dict(generation="different"))
            lock = stage / "actor.lock"
            lock.touch()

            def remote(ssh, script, data):
                # Run only the owned temporary fixture through the exact guest code.
                import shlex

                args = shlex.split(script)
                self.assertEqual(args[:3], ["/usr/bin/python3", "-B", "-c"])
                payload = json.loads(data)
                self.assertEqual(payload[0], tmp)
                payload[0] = owned
                data = json.dumps(payload).encode()
                return subprocess.run(
                    [sys.executable, *args[1:]],
                    input=data,
                    capture_output=True,
                    check=True,
                ).stdout.strip()

            with patch.object(pool, "remote", side_effect=remote):

                def refused():
                    with self.assertRaises(subprocess.CalledProcessError):
                        ready.retire(pool, [], root, tmp, job)
                    self.assertTrue(stage.exists())
                    self.assertFalse((root / "retired.json").exists())

                refused()
                pool.save_json(stage / "service.json", job)
                with lock.open("rb") as stream:
                    fcntl.flock(stream, fcntl.LOCK_EX)
                    refused()
                peer = inbox / "other.json"
                peer.touch()
                refused()
                peer.unlink()
                pool.save_json(result / "done.json", dict(done, passed=False))
                refused()
                pool.save_json(result / "done.json", done)
                ready.retire(pool, [], root, tmp, job)
                self.assertFalse(stage.exists())
                self.assertTrue((root / "retired.json").is_file())
