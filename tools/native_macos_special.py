"""Pinned Mac resilience selections for the existing guest queue."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time

import native_macos_case as runner
import native_macos_resilience as harness
from native_macos_queue import ROOT, admission, read


def prepare():
    import native_macos_recovery_identity as recovery
    harness.require_guest()
    config = read(ROOT / "candidate.json")
    spec = config["special"]
    os.link(ROOT / "candidate.zip", ROOT / spec["asset"])
    proof = recovery.prepare(ROOT / "writer", ROOT / "binding",
        ROOT / "package/zwai.app/Contents/MacOS/zwai", spec["version"], spec["source"],
        ROOT / "idproof", original_sha256=config["binary"])
    runner.save_json(ROOT / "proof.json", proof)
    print(json.dumps(proof))


def run_round(folder, spec):
    harness.require_guest()
    folder.mkdir(mode=0o700)
    start = time.monotonic()
    row = admission(folder, ROOT / "bin/native-macos-ax")
    if not row["ready"]:
        return dict(row, status="admission")
    if folder.name == "001":
        # Keep the writer proof and diagnostic streams with the batch, without
        # duplicating the two full executable copies on every round.
        shutil.copytree(ROOT / "idproof", folder.parent / "identity",
                        ignore=shutil.ignore_patterns("actual-writer"))
    if folder.name == "001" and set(spec["phases"]) & {"renderer", "gpu", "exhaustion"}:
        # Login agents can still have live WebKit services after the desktop
        # appears. Wait before allocating a case, retaining every observation.
        from native_macos_resilience_case import wait_for_quiet
        with runner.case_lock():
            wait_for_quiet(folder.parent.name, folder, time.monotonic() + 120)
    # The first campaign freezes the verified package and compiled probe.
    # Later campaigns inherit only those immutable inputs, never claims.
    # Cocoa standardizes /private/tmp to /tmp while pathlib resolves it
    # in the other direction. Use one canonical private path for both.
    work = Path.home() / ("zwaiQA." + folder.parent.name)
    if folder.name == "001":
        work.mkdir(mode=0o700)
    if work.is_symlink() or not work.is_dir() or work.stat().st_mode & 0o077:
        raise RuntimeError("unsafe campaign workspace")
    case = work / folder.name
    case.mkdir(mode=0o700)
    if folder.name != "001":
        frozen = read(work / "001/campaign.json")
        harness.verify_inputs(frozen)
        subprocess.run(["/usr/bin/codesign", "--verify", "--deep", "--strict",
                        frozen["package"]["app"]], check=True, timeout=20)
        for key in ("selection_complete", "selection_finished_at"):
            frozen.pop(key, None)
        frozen.update(passed=False, created_at=time.time())
        runner.save_json(case / "campaign.json", frozen)
    tmp = Path(tempfile.mkdtemp(dir=Path.home(), prefix="zwaiQA."))
    runner.save_json(folder / "workspace.json", dict(tmp=str(tmp), campaign=str(case)))
    env = dict(os.environ, TMPDIR=str(tmp), ZWAI_NATIVE_RECOVERY_IDENTITY=json.dumps(read(ROOT / "proof.json")))
    if shutil.which("go", path=env.get("PATH")) is None:
        env["PATH"] = env.get("PATH", "") + os.pathsep + "/usr/local/go/bin"
    command = [sys.executable, "-B", str(ROOT / "tools/native_macos_resilience.py"), "run",
               "--zip", str(ROOT / spec["asset"]), "--source", spec["source"],
               "--evidence", str(case), "--phases", *spec["phases"]]
    with runner.private_binary(folder / "stdout") as out, runner.private_binary(folder / "stderr") as err:
        code = subprocess.run(command, stdout=out, stderr=err, env=env).returncode
    for child in case.iterdir():
        if child.name not in ("prepared", "helpers", "campaign.json"):
            shutil.move(str(child), folder / child.name)
    if (case / "campaign.json").exists():
        runner.save_json(folder / "campaign.json", read(case / "campaign.json"))
    exit_path = folder / "driver-exit.json"
    exit_row = read(exit_path) if exit_path.exists() else {}
    status = "cleanup"
    if exit_row.get("cleanup_complete") is True:
        tmp.rmdir()
        status = "passed" if code == exit_row["exit_code"] == 0 else "runner"
        if status == "passed" and int(folder.name) == spec["rounds"]:
            shutil.rmtree(work)
    return dict(row, elapsed=time.monotonic()-start, code=code, status=status)


def audit(folder, job, spec, digest):
    done = read(folder / "done.json")
    if (any(done.get(k) != v for k, v in job.items()) or done["passed"] is not True
            or len(done["rows"]) != job["rounds"]):
        raise ValueError("Mac selection incomplete")
    seen = set()
    expected = None
    proof = read(folder / "identity/recovery-identity.json")
    if proof["source_sha"] != spec["source"] or proof["version"] != spec["version"]:
        raise ValueError("Mac recovery proof identity differs")
    if spec.get("smoke"):
        from native_macos_pool import audit_smoke_rows
        rows = [row["smoke"] for row in done["rows"]]
        summary = audit_smoke_rows(folder, job["rounds"], dict(done, rows=rows),
                                   proof["original_core_sha256"], suffix="-smoke")
        if not summary["passed"]:
            raise ValueError("Mac smoke incomplete")
        seen.update(row["case_id"] for row in rows)
    for i, row in enumerate(done["rows"], 1):
        directory = folder / ("%03d" % i)
        manifest = read(directory / "campaign.json")
        package = manifest["package"]
        driver = read(directory / "driver-exit.json")
        if (row["status"] != "passed" or row["code"] != 0 or driver["exit_code"] != 0
                or driver["cleanup_complete"] is not True or manifest["selection"] != spec["phases"]
                or package["source_sha"] != spec["source"] or package["version"] != spec["version"]
                or package["zip_sha256"] != digest):
            raise ValueError("Mac native candidate or driver mismatch")
        if (package["executable_sha256"] != proof["original_core_sha256"]
                or manifest["selection_complete"] is not True
                or (expected is not None and expected != manifest["input_fingerprint"])):
            raise ValueError("Mac selection or frozen inputs differ")
        expected = manifest["input_fingerprint"]
        for phase in spec["phases"]:
            harness.accepted_stage(directory / phase, phase, manifest)
            case = read(directory / phase / "cleanup.json")["case_id"]
            if not case or case in seen:
                raise ValueError("Reused Mac native case")
            seen.add(case)
    return [r["elapsed"] for r in done["rows"]]


def observe(pool, ssh, stage, folder, job, seconds):
    """A desktop logout can kill Terminal and its actor without a terminal row."""
    request = job["request"]
    deadline = time.monotonic() + seconds * job["rounds"] + 120
    script = f"""cd {stage} || exit 1
if test -f results/{request}/done.json; then
    cat results/{request}/done.json
elif /usr/bin/python3 -c 'import fcntl; f=open("actor.lock"); fcntl.flock(f, fcntl.LOCK_EX|fcntl.LOCK_NB)' 2>/dev/null; then
    echo lost
elif test -f results/{request}/progress.json; then
    cat results/{request}/progress.json
fi"""
    index = 0
    while time.monotonic() < deadline:
        stamp = time.time_ns()
        runner.save_json(folder / ("host-load-%d.json" % stamp),
                         dict(request=request, time_ns=stamp, load=os.getloadavg(), cores=os.cpu_count()))
        try:
            raw = pool.remote(ssh, script)
        except (RuntimeError, subprocess.TimeoutExpired) as exc:
            runner.save_json(folder / ("poll-%d.json" % time.time_ns()), dict(error=str(exc)))
        else:
            if raw == b"lost":
                runner.save_json(folder / "actor-lost.json", dict(job, completed=index))
                pool.collect(ssh, stage, folder, job)
                raise RuntimeError("Guest actor exited without a result. Inspect the pending case before resubmission")
            if raw:
                result = json.loads(raw)
                if any(result.get(key) != value for key, value in job.items()):
                    raise ValueError("Mac job identity changed")
                if len(result.get("rows", [])) > index:
                    index = len(result["rows"])
                    runner.save_json(folder / ("progress-%03d.json" % index), result)
                    print(index, result["rows"][-1], flush=True)
                if "passed" in result:
                    runner.save_json(folder / "done.json", result)
                    return
        time.sleep(5)
    raise TimeoutError("Mac outcome unknown. Inspect the pending request")


def run(folder, cfg, files, version, source, run_id, arm):
    import native_macos_pool as pool
    from native_macos_smoke import validate_helper
    from release_host_lease import HostValidationLease
    profile = pool.access.load_profile(Path(cfg["profile"]))
    if profile["vm_id"] != cfg["vm_id"]:
        raise ValueError("Mac guest UUID differs from profile")
    phases = harness.normalize_selection(cfg["phases"])
    if not set(phases) <= {"baseline", "renderer", "gpu", "exhaustion"}:
        raise ValueError("Use the dedicated long-duration campaign for sleep/wake and soak")
    ax = Path(cfg["ax"])
    validate_helper(ax)
    asset, = files
    digest = cfg["assets"][asset.name]
    spec = dict(asset=asset.name, source=source, version=version, phases=phases, rounds=cfg["rounds"],
                seconds=240+sum(420 if p=="exhaustion" else 240 for p in phases))
    special = dict(plan=spec, writer=Path(cfg["writer"]), binding=Path(cfg["binding"]))
    managed = pool.ready.managed_inputs(cfg["profile"], cfg.get("session"))
    if managed:
        spec.update(smoke=True, seconds=spec["seconds"] + 100)
    wait = 3600 if managed else 600
    with HostValidationLease(pool.ROOT, folder, timeout=wait):
        ssh = pool.ready.prepare(pool, profile, folder) if managed else pool.connect(profile, folder)
        if not pool.wait_capacity(ssh, folder, wait, stable=bool(managed)):
            raise TimeoutError("Host or guest overloaded")
        stage = pool.stage(ssh, profile, folder, asset, digest, ax, special=special)
        adapter = managed[0] if managed else cfg.get("session")
        session = [str(adapter)] if adapter else None
        with pool.desktop(ssh, stage, session, folder):
            if managed:
                pool.ready.admit(pool, ssh, profile, folder, wait)
            if pool.remote(ssh, "stat -f %u /dev/console") != str(profile["uid"]).encode():
                raise RuntimeError("No matching interactive Mac session")
            pool.open_terminal(ssh, stage)
            arm()
            job = pool.submit(ssh, stage, folder, cfg["rounds"], run_id)
            observe(pool, ssh, stage, folder, job, spec["seconds"])
        received = pool.collect(ssh, stage, folder, job)
        result = audit(received, job, spec, digest)
        if managed:
            pool.ready.retire(pool, ssh, folder, stage, job)
        return result


if __name__ == "__main__":
    prepare()
