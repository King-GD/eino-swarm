"""Candidate-bound, guest-local smoke worker. No network listener or shell jobs."""
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import time
import uuid

import native_macos_access_guest as guest
import native_macos_smoke as smoke

runner = smoke.runner
ROOT = Path(__file__).resolve().parents[1]


def read(path):
    return json.loads(path.read_bytes())


def publish(path, row):
    temporary = path.with_suffix(".pending")
    runner.save_json(temporary, row)
    os.replace(temporary, path)


def validate(job, generation, request, now):
    if (not isinstance(job, dict) or set(job) != {"generation", "request", "expires", "rounds"}
            or job["generation"] != generation or job["request"] != request
            or type(job["rounds"]) is not int or not 1 <= job["rounds"] <= 100
            or type(job["expires"]) is not int or not now < job["expires"] <= now + 120):
        raise ValueError("expired or invalid smoke request")


def verdict(cleanup, result, code, digest):
    if (cleanup.get("cleanup_complete") is not True or cleanup.get("remaining_owned_pids") != []
            or (cleanup.get("launched") and cleanup.get("data_removed") is not True)):
        return "cleanup"
    if cleanup.get("failure_kind") == "native_preflight":
        return "admission"
    if cleanup.get("budget_exceeded") is not False or not 0 < cleanup["timings_seconds"]["total"] <= 60:
        return "budget"
    if any(type(status) is not int or status != 0
           for status in (code, cleanup.get("exit_code"), cleanup.get("scenario_exit"))):
        return "scenario" if cleanup.get("launched") else "runner"
    if (cleanup.get("launched") is not True or result.get("passed") is not True
            or not cleanup.get("case_id") or cleanup["case_id"] != result.get("case_id")
            or result.get("executable_sha256") != digest):
        return "evidence"
    return "passed"


def capacity(deadline, *, sample=None, cores=None, clock=time.monotonic, sleep=time.sleep):
    """Bound contention before input. Keep failed observations and wait time."""
    cores = cores or os.cpu_count() or 1
    load = []
    while True:
        load.append(sample() if sample else os.getloadavg()[0])
        remaining = deadline - clock()
        available = 0 <= load[-1] <= 2 * cores and remaining > 0
        if available or remaining <= 0:
            return dict(cores=cores, load=load, available=available)
        sleep(min(3, remaining))


def admission(folder, ax):
    start = time.monotonic()
    pressure = capacity(start + 30)
    if not pressure["available"]:
        return dict(ready=False, attempts=0, pressure=pressure, error="guest overloaded",
                    admission_seconds=time.monotonic() - start)
    attempts = []
    for index in range(3):
        probe = folder / ("probe-%d" % index)
        probe.mkdir(mode=0o700)
        receipt = {"case_id": uuid.uuid4().hex}
        try:
            with runner.case_lock():
                free = shutil.disk_usage(folder).free
                receipt["free_bytes"] = free
                if free < 2 * 1024**3:
                    raise RuntimeError("guest disk space below reserve")
                smoke.case_preflight(ax, receipt, probe, start + 30)
        except (RuntimeError, OSError, ValueError, subprocess.SubprocessError) as exc:
            receipt["error"] = str(exc)
        attempts.append(receipt)
        publish(probe / "result.json", receipt)
        if "error" not in receipt:
            break
        if (index == 2 or time.monotonic() - start >= 24
                or receipt.get("preflight", {}).get("blockers")
                or "free_bytes" not in receipt and "still owns" not in receipt["error"]):
            break
        time.sleep(index + 1)
    elapsed = time.monotonic() - start
    return dict(pressure=pressure, ready="error" not in receipt and elapsed <= 30, attempts=len(attempts),
                admission_seconds=elapsed, error=receipt.get("error"))


def run_round(folder, digest):
    folder.mkdir(mode=0o700)
    ax = ROOT / "bin/native-macos-ax"
    start = time.monotonic()
    row = admission(folder, ax)
    if not row["ready"]:
        return dict(row, status="admission" if row["pressure"]["available"] else "capacity")
    case = folder / "case"
    command = [sys.executable, "-B", str(ROOT / "tools/native_macos_smoke.py"), "--case",
               "--app", str(ROOT / "package/zwai.app"), "--evidence", str(case),
               "--timeout", "50", "--budget", "60", "--ax", str(ax)]
    with runner.private_binary(folder / "stdout") as out, runner.private_binary(folder / "stderr") as err:
        code = subprocess.run(command, stdout=out, stderr=err).returncode
    cleanup = read(case / "cleanup.json")
    result = read(case / "smoke.json") if (case / "smoke.json").exists() else {}
    return dict(row, status=verdict(cleanup, result, code, digest), code=code,
                case_id=cleanup["case_id"], timings=cleanup["timings_seconds"],
                cleanup_complete=cleanup.get("cleanup_complete"), failure_kind=result.get("failure_kind"),
                failure_stage=result.get("failure_stage"), cleanup_error=cleanup.get("cleanup_error"),
                elapsed=time.monotonic() - start, failure=result.get("failure") or cleanup.get("failure"))


def release_round(current, digest, special):
    from native_macos_special import run_round as run_special
    if not special.get("smoke"):
        return run_special(current, special)
    # Use the existing 60-second case and cleanup before allocating the campaign.
    smoke = run_round(current.with_name(current.name + "-smoke"), digest)
    if smoke["status"] != "passed":
        return dict(status="cleanup" if smoke["status"] == "cleanup" else "runner", smoke=smoke)
    return dict(run_special(current, special), smoke=smoke)


def execute(job, folder, digest, *, special=None):
    rows = []
    start = time.monotonic()
    budget = special["seconds"] if special else 100
    with subprocess.Popen(["/usr/bin/caffeinate", "-diu", "-w", str(os.getpid()), "-t",
                           str(budget * job["rounds"] + 30)]) as hold:
        try:
            for number in range(1, job["rounds"] + 1):
                if hold.poll() is not None:
                    raise RuntimeError("display assertion exited")
                current = folder / ("%03d" % number)
                if special:
                    row = release_round(current, digest, special)
                else:
                    row = run_round(current, digest)
                rows.append(row)
                publish(folder / "progress.json", dict(job, rows=rows))
                if row["status"] in ("cleanup", "capacity", "admission", "runner", "evidence"):
                    break
        finally:
            if hold.poll() is None:
                hold.terminate()
    passed = len(rows) == job["rounds"] and all(r["status"] == "passed" for r in rows)
    return dict(job, rows=rows, passed=passed, seconds=time.monotonic() - start)


def special_one_shot(config):
    return (config.get("special") or {}).get("smoke") is True


def serve():
    config = read(ROOT / "candidate.json")
    identity = guest.require_identity(config["uid"], config["interface"], config["mac"])
    binary = ROOT / "package/zwai.app/Contents/MacOS/zwai"
    if hashlib.sha256(binary.read_bytes()).hexdigest() != config["binary"]:
        raise RuntimeError("candidate binary changed")
    inbox = ROOT / "inbox"
    inbox.mkdir(mode=0o700, exist_ok=True)
    generation = uuid.uuid4().hex
    state = dict(generation=generation, pid=os.getpid(), identity=identity)
    deadline = time.monotonic() + 600
    while time.monotonic() < deadline:
        publish(ROOT / "service.json", dict(state, heartbeat=time.time(), status="idle"))
        for path in sorted(inbox.glob("*.json"), key=lambda p: p.stat().st_mtime_ns):
            if not re.fullmatch("[0-9a-f]{32}", path.stem):
                continue
            folder = ROOT / "results" / path.stem
            path.rename(path.with_suffix(".claimed"))
            if folder.exists():
                continue
            folder.mkdir(mode=0o700, parents=True)
            try:
                job = read(path.with_suffix(".claimed"))
                validate(job, generation, path.stem, time.time())
            except (ValueError, TypeError, KeyError):
                publish(folder / "done.json", dict(passed=False, error="invalid request"))
                continue
            publish(ROOT / "service.json", dict(state, status="running", request=path.stem))
            try:
                outcome = execute(job, folder, config["binary"], special=config.get("special"))
            except Exception as exc:
                publish(folder / "done.json", dict(job, passed=False, error=str(exc)))
                raise
            publish(folder / "done.json", outcome)
            if special_one_shot(config) or outcome["rows"][-1]["status"] == "cleanup":
                return
            deadline = time.monotonic() + 600
        time.sleep(.5)
    publish(ROOT / "service.json", dict(state, status="expired"))


if __name__ == "__main__":
    runner.require_guest()
    with os.fdopen(os.open(ROOT / "actor.lock", os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600), "r+") as lease:
        fcntl.flock(lease, fcntl.LOCK_EX | fcntl.LOCK_NB)
        serve()
