"""Optional macOS process observation for a separately sealed memory panel.

The case manifest, runner, timers, billing, grading and stop/reap procedure
stay in place. A failed observation never triggers a second collector.
"""

import argparse
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import threading
import time
from unittest.mock import patch

from meter import ex
from audit import load, require
from run import trial_path

HERE = Path(__file__).resolve().parent
SOURCE = HERE / "procinventory/main_darwin.go"
LOCK = "inventory-lock.json"


def parse(raw, parent):
    report = json.loads(raw)
    rows = report["rows"]
    require(
        type(report["count"]) is int
        and len(rows) == report["count"]
        and type(report["pid"]) is int
        and report["pid"] > 0,
        "truncated process inventory",
    )
    result = {}
    for fields in rows:
        require(all(type(n) is int for n in fields), "invalid identity")
        pid, ppid, group, sec, usec = fields
        require(
            min(pid, ppid, group) >= 0
            and sec > 0
            and 0 <= usec < 1000000
            and pid not in result,
            "ambiguous process identity",
        )
        result[pid] = dict(pid=pid, parent=ppid, group=group, birth=f"{sec}.{usec:06}")
    # The collector and its caller are both live during the kernel read.
    require(
        0 in result
        and parent in result
        and result.get(report["pid"], {}).get("parent") == parent,
        "missing collector or parent",
    )
    return result


def snapshot(helper, digest):
    require(ex.protocol.file_digest(helper) == digest, "collector changed")
    start = time.monotonic_ns()
    raw = subprocess.run([helper], capture_output=True, check=True, timeout=5)
    require(not raw.stderr, "unexpected collector diagnostics")
    rows = parse(raw.stdout, os.getpid())
    return rows, dict(
        count=len(rows),
        sha256=hashlib.sha256(raw.stdout).hexdigest(),
        elapsed_ns=time.monotonic_ns() - start,
    )


def binding(root, helper):
    return dict(
        panel=ex.protocol.digest(load(root / "manifest.json")),
        collector=ex.protocol.file_digest(helper),
        adapter=ex.protocol.file_digest(Path(__file__)),
        source=ex.protocol.file_digest(SOURCE),
    )


def seal(root, helper):
    require(sys.platform == "darwin", "macOS only")
    require(
        not any((root / name).exists() for name in (LOCK, "runs", "grading.json")),
        "need a fresh, frozen panel",
    )
    identity = binding(root, helper)
    keys = load(root / "manifest.json")["schedule"]
    require(keys and len(set(map(tuple, keys))) == len(keys), "invalid schedule")
    with tempfile.TemporaryDirectory() as work:
        copy = Path(work) / "probe"
        subprocess.run(
            ["go", "build", "-trimpath", "-buildvcs=false", "-o", copy, "."],
            cwd=SOURCE.parent,
            check=True,
        )
        require(
            ex.protocol.file_digest(copy) == identity["collector"],
            "unverified collector",
        )
    snapshot(helper, identity["collector"])
    ex.save(root / LOCK, identity)
    return identity


def audit(root, helper, partial=False):
    lock = load(root / LOCK)
    require(lock == binding(root, helper), "inventory lock changed")
    manifest = load(root / "manifest.json")
    total = 0
    for key in manifest["schedule"]:
        folder = trial_path(root, key)
        if partial and not folder.exists():
            continue
        result = load(folder / "cleanup.json")
        require(
            result["complete"]
            and result["engine_exited"]
            and not result["survivors"]
            and not result.get("inventory_error")
            and not result.get("exit_inventory_error")
            and result["inventory_lock"] == ex.protocol.digest(lock),
            "unverified cleanup",
        )
        before, after = result["kernel_samples"]
        pid = result["engine_pid"]
        require(
            pid
            == result["owned_group"]
            == before["engine"]["pid"]
            == before["engine"]["group"]
            and pid > 0
            and before["phase"] == "before"
            and after["phase"] == "after"
            and before["engine"]["birth"]
            and after["engine"] is None
            and all(
                s["count"] >= 3 and len(s["sha256"]) == 64 and s["elapsed_ns"] > 0
                for s in (before, after)
            ),
            "incomplete kernel observations",
        )
        total += 1
    return total


@contextmanager
def kernel_inventory(helper, lock):
    """Only substitute the process table. The original cleanup owns the engine."""
    current = threading.local()
    original = ex.study.stop_owned

    def read():
        phase = current.attempts
        current.attempts += 1
        require(phase < 2, "unexpected inventory")
        rows, info = snapshot(helper, lock["collector"])
        pid = current.pid
        engine = rows.get(pid)
        if phase == 0:
            require(
                engine and engine["group"] == pid and engine["parent"] == os.getpid(),
                "missing owned engine",
            )
        current.samples.append(
            dict(info, engine=engine, phase=("before", "after")[phase])
        )
        return rows

    def stop(engine):
        current.pid = engine.proc.pid if engine.proc else None
        current.attempts = 0
        current.samples = []
        receipt = original(engine)
        samples = current.samples
        if not samples and receipt.get("inventory_lock") == ex.protocol.digest(lock):
            return receipt
        if receipt.get("complete") and current.pid is not None:
            if len(samples) != 2 or samples[1]["engine"] is not None:
                receipt.update(
                    complete=False, inventory_error="unconfirmed engine exit"
                )
        receipt.update(kernel_samples=samples, inventory_lock=ex.protocol.digest(lock))
        return receipt

    with (
        patch.object(ex.study, "process_inventory", read),
        patch.object(ex.study, "stop_owned", stop),
    ):
        yield


@contextmanager
def panel_inventory(root, helper):
    audit(root, helper, partial=True)
    lock = load(root / LOCK)
    schedule = load(root / "manifest.json")["schedule"]
    allowed = {trial_path(root, k).resolve(): k for k in schedule}
    measure = ex.measure

    def checked(case, arm, rep, binary, provider, dest):
        key = allowed.get(dest.resolve())
        require(
            key
            and key == [case["id"], dest.name, rep]
            and dest.resolve().parents[2] == root.resolve() / "runs",
            "different experiment",
        )
        return measure(case, arm, rep, binary, provider, dest)

    with patch.object(ex, "measure", checked), kernel_inventory(helper, lock):
        yield
    print("kernel observations verified", audit(root, helper))


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("root", type=Path)
    p.add_argument("helper", type=Path)
    p.add_argument(
        "action", choices=("seal", "audit", "challenge", "panel", "incremental")
    )
    p.add_argument("args", nargs=argparse.REMAINDER)
    a = p.parse_args()
    root, helper = a.root.resolve(), a.helper.resolve()
    if a.action in ("seal", "audit"):
        require(not a.args, "unexpected command")
        if a.action == "seal":
            print(ex.protocol.digest(seal(root, helper)))
        else:
            print("kernel observations verified", audit(root, helper))
        return
    import challenge
    import incremental
    import panel

    entry = {
        "challenge": challenge.main,
        "panel": panel.main,
        "incremental": incremental.main,
    }[a.action]
    with panel_inventory(root, helper), patch.object(sys, "argv", [a.action, *a.args]):
        entry()


if __name__ == "__main__":
    main()
