"""Serialize host submissions to one pinned ci-macOS guest across checkouts."""
import argparse
from contextlib import contextmanager
import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import shlex
import subprocess
import sys
import tarfile
import time
import uuid
import zipfile

import native_macos_access as access
import native_macos_ready as ready
from native_macos_case import private_binary, save_json
from release_host_lease import HostValidationLease

ROOT = Path(__file__).resolve().parents[1]


@contextmanager
def reserve(vm_id, timeout):
    directory = Path.home() / ".zwai-native-leases"
    directory.mkdir(mode=0o700, exist_ok=True)
    if directory.is_symlink() or directory.stat().st_uid != os.getuid() or directory.stat().st_mode & 0o077:
        raise RuntimeError("insecure VM lease directory")
    path = directory / str(uuid.UUID(vm_id))
    with os.fdopen(os.open(path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600), "r+") as lock:
        start = time.monotonic()
        while True:
            try:
                fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
                break
            except BlockingIOError:
                if time.monotonic() - start >= timeout:
                    raise TimeoutError("VM queue wait expired")
                time.sleep(.5)
        yield time.monotonic() - start


def connect(profile, evidence):
    status = access.run(["utmctl", "status", profile["vm_id"]], 30)
    save_json(evidence / "utm.json", status)
    if status["exit_code"] != 0 or status["stdout"].strip() != "started":
        raise RuntimeError("UTM guest unavailable")
    for ip in access.candidate_ips(access.LEASES.read_text(), profile["mac"]):
        if access.route_kind(access.run(["/sbin/route", "-n", "get", ip])["stdout"]) != "vm":
            continue
        ssh = ["ssh", "-T", "-oBatchMode=yes", "-oStrictHostKeyChecking=yes", "-oUpdateHostKeys=no",
               "-oIdentitiesOnly=yes", "-oControlPath=none", "-oConnectTimeout=15",
               "-oUserKnownHostsFile=" + profile["known_hosts"], "-oHostKeyAlias=" + profile["host_key_alias"],
               "-i", profile["identity_file"], "-l", profile["user"], ip]
        script = ('hostname; id -u; /sbin/ifconfig ' + profile["interface"] +
                  " | awk '/ether /{print $2}'; /usr/sbin/sysctl -n kern.hv_vmm_present; df -k /tmp | tail -1")
        probe = access.run(ssh + [script], 30)
        lines = probe["stdout"].splitlines()
        if (probe["exit_code"] == 0 and len(lines) == 5
                and lines[0].lower().removesuffix(".local") == profile["vm_name"].lower()
                and lines[1:4] == [str(profile["uid"]), profile["mac"].lower(), "1"]):
            save_json(evidence / "guest.json", probe)
            if int(lines[4].split()[3]) < 3 * 1024**2:
                raise RuntimeError("insufficient guest staging space")
            return ssh
    raise RuntimeError("pinned ci-macOS identity unavailable")


def remote(ssh, script, data=None, timeout=60):
    result = subprocess.run(ssh + [script], input=data, capture_output=True, timeout=timeout)
    if result.returncode:
        raise RuntimeError(result.stderr.decode(errors="replace")[-1000:] or "remote command failed")
    return result.stdout.strip()


def stage(ssh, profile, evidence, asset, expected, ax, *, special=None):
    def digest(data):
        return hashlib.sha256(data).hexdigest()

    if digest(asset.read_bytes()) != expected:
        raise ValueError("ZIP digest differs from frozen candidate")
    with zipfile.ZipFile(asset) as archive:
        binary = digest(archive.read("zwai.app/Contents/MacOS/zwai"))
    config = {key: profile[key] for key in ("uid", "interface", "mac", "vm_id")}
    config.update(binary=binary, asset_sha256=expected)
    if special:
        config["special"] = special["plan"]
    save_json(evidence / "candidate.json", config)
    path = evidence / "input.tar"
    with private_binary(path) as stream, tarfile.open(fileobj=stream, mode="w", dereference=True) as archive:
        for name in ("case.py", "queue.py", "access_guest.py", "smoke.py", "readiness.py", "ax.m"):
            relative = "tools/native_macos_" + name
            archive.add(ROOT / relative, relative)
        if special:
            for name in ("writer", "binding"):
                archive.add(special[name], name)
            for pattern in ("native_macos_resilience*", "native_macos_input_evidence.py",
                            "native_macos_recovery*", "native_macos_special.py"):
                for dependency in sorted((ROOT / "tools").glob(pattern)):
                    if dependency.is_file():
                        archive.add(dependency, "tools/" + dependency.name)
        archive.add(ax, "bin/native-macos-ax")
        archive.add(str(ax) + ".json", "bin/native-macos-ax.json")
        archive.add(asset, "candidate.zip")
        archive.add(evidence / "candidate.json", "candidate.json")
    stage_dir = remote(ssh, "/usr/bin/mktemp -d /tmp/zwai-smoke.XXXXXXXX").decode()
    if not re.fullmatch(r"/tmp/zwai-smoke\.[a-zA-Z0-9]{8}", stage_dir):
        raise ValueError("invalid staging path")
    data = path.read_bytes()
    save_json(evidence / "stage.json", dict(path=stage_dir, sha256=digest(data)))
    remote(ssh, f"""set -e
cd {stage_dir}
(umask 077; cat > input.tar)
test "$(shasum -a 256 input.tar | cut -d' ' -f1)" = {digest(data)}
tar -xf input.tar
test "$(shasum -a 256 candidate.zip | cut -d' ' -f1)" = {expected}
ditto -x -k candidate.zip package
codesign --verify --deep --strict package/zwai.app
(umask 077; printf '%s\\n' '#!/bin/zsh' 'cd {stage_dir} || exit 1' 'exec /usr/bin/python3 -B tools/native_macos_queue.py > actor.log 2>&1' > start.command
touch actor.log
chmod 700 start.command)
""", data, 240)
    if special:
        proof = remote(ssh, f"cd {stage_dir} && chmod 700 writer && "
                       "/usr/bin/python3 -B tools/native_macos_special.py", timeout=240)
        save_json(evidence / "proof.json", json.loads(proof))
    return stage_dir


def open_terminal(ssh, directory):
    if not re.fullmatch(r"/tmp/zwai-smoke\.[a-zA-Z0-9]{8}", directory):
        raise ValueError("unexpected guest stage")
    remote(ssh, f"""set -e
cd {directory}
for f in start.command bin/native-macos-ax package/zwai.app/Contents/MacOS/zwai; do
    test -f "$f" && test ! -L "$f" && test -x "$f" || {{ echo "not executable: $f" >&2; exit 1; }}
done
/usr/bin/open -a /System/Applications/Utilities/Terminal.app {directory}/start.command""")


def submit(ssh, directory, evidence, rounds, request=None):
    request = request or uuid.uuid4().hex
    save_json(evidence / "request.json", dict(request=request, directory=directory, rounds=rounds))
    script = """import json, os, time, sys
from pathlib import Path
request, count = sys.argv[1:]
for i in range(120):
    if Path("service.json").exists():
        state = json.loads(Path("service.json").read_bytes())
        if state["status"] == "idle" and 0 <= time.time() - state["heartbeat"] < 5:
            break
    time.sleep(.5)
else:
    raise RuntimeError("no idle guest actor")
job = dict(generation=state["generation"], request=request, expires=int(time.time())+90, rounds=int(count))
path = Path("inbox") / request
with os.fdopen(os.open(path, os.O_CREAT|os.O_EXCL|os.O_WRONLY, 0o600), "w") as stream:
    json.dump(job, stream)
path.rename(path.with_suffix(".json"))
print(json.dumps(job))
"""
    job = json.loads(remote(ssh, f"cd {directory} && /usr/bin/python3 -c " + shlex.quote(script)
                            + f" {request} {rounds}", timeout=110))
    save_json(evidence / "job.json", job)
    return job


@contextmanager
def desktop(ssh, directory, adapter, evidence=None):
    if not adapter:
        yield
        return
    # Ownership spans the handoff. Only the existing case lock protects login input.
    import select
    guard = """import sys
import native_macos_case as runner
runner.require_guest()
with runner.case_lock():
    print('held', flush=True)
    sys.stdin.readline()
"""
    with subprocess.Popen(adapter, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                          env=dict(os.environ, ZWAI_GUEST_STAGE=directory, ZWAI_SESSION_TOOLS=str(ROOT / "tools"),
                                   ZWAI_SESSION_EVIDENCE=str(evidence or ""),
                                   ZWAI_SESSION_SSH=json.dumps(ssh))) as session:
        try:
            with subprocess.Popen(ssh + [f"cd {directory}/tools && /usr/bin/python3 -B -c " + shlex.quote(guard)],
                                  stdin=subprocess.PIPE, stdout=subprocess.PIPE) as child:
                try:
                    if not select.select([child.stdout], [], [], 60)[0] or child.stdout.readline() != b"held\n":
                        raise RuntimeError("guest recovery lock unavailable")
                    session.stdin.write(b"begin\n")
                    session.stdin.flush()
                    if not select.select([session.stdout], [], [], 240)[0] or session.stdout.readline() != b"ready\n":
                        raise RuntimeError("desktop session unavailable")
                    if child.poll() is not None:
                        raise RuntimeError("lost recovery lease")
                finally:
                    child.stdin.close()
            yield
            if session.poll() is not None:
                raise RuntimeError("desktop session exited before release")
        finally:
            session.stdin.close()
            try:
                session.wait(timeout=30)
            except subprocess.TimeoutExpired:
                session.terminate()
                raise


def wait_job(ssh, directory, evidence, job, *, seconds=110):
    deadline = time.monotonic() + seconds * job["rounds"] + 120
    path = directory + "/results/" + job["request"]
    index = 0
    while time.monotonic() < deadline:
        try:
            raw = remote(ssh, f"if test -f {path}/done.json; then cat {path}/done.json; "
                         f"elif test -f {path}/progress.json; then cat {path}/progress.json; fi")
        except (RuntimeError, subprocess.TimeoutExpired) as exc:
            save_json(evidence / ("poll-%d.json" % time.time_ns()), dict(error=str(exc)))
            time.sleep(3)
            continue
        if raw:
            row = json.loads(raw)
            if any(row.get(key) != value for key, value in job.items()):
                raise RuntimeError("wrong actor generation or request")
            if len(row.get("rows", [])) > index:
                index = len(row["rows"])
                save_json(evidence / ("progress-%03d.json" % index), row)
                print(index, row["rows"][-1], flush=True)
            if "passed" in row:
                save_json(evidence / "done.json", row)
                return row
        time.sleep(5)
    raise TimeoutError("outcome unknown; inspect original request, do not resubmit")


def collect(ssh, directory, evidence, job):
    request = job["request"]
    archive = evidence / "results.tar"
    with private_binary(archive) as stream:
        subprocess.run(ssh + [f"cd {directory}/results && COPYFILE_DISABLE=1 tar -cf - {request}"],
                       check=True, stdout=stream, timeout=300)
    with tarfile.open(archive) as bundle:
        for item in bundle:
            relative = Path(item.name)
            if (not relative.parts or relative.parts[0] != request or ".." in relative.parts
                    or not (item.isfile() or item.isdir())):
                raise ValueError("invalid evidence archive member")
            target = evidence / relative
            if item.isdir():
                target.mkdir(mode=0o700, exist_ok=True)
            else:
                with bundle.extractfile(item) as source, private_binary(target) as dest:
                    dest.write(source.read())
    return evidence / request


def audit(folder, job, digest):
    from native_macos_queue import read
    done = read(folder / "done.json")
    if any(done.get(k) != v for k, v in job.items()):
        raise ValueError("wrong terminal identity")
    return audit_smoke_rows(folder, job["rounds"], done, digest)


def audit_smoke_rows(folder, rounds, done, digest, *, suffix=""):
    from native_macos_queue import read, verdict
    from native_macos_smoke import png_dimensions
    seen, turns, threads = set(), set(), set()
    rows = done.get("rows", [])
    for index, row in enumerate(rows, 1):
        if row["status"] != "passed":
            continue
        case = folder / ("%03d" % index + suffix) / "case"
        cleanup, smoke = read(case / "cleanup.json"), read(case / "smoke.json")
        trace = read(case / "smoke-trace.json")["turn"]
        workspace = read(case / "smoke-workspace.json")
        window = read(case / "smoke-window-final.json")
        if (verdict(cleanup, smoke, row["code"], digest) != "passed"
                or cleanup["case_id"] != row["case_id"] or row["case_id"] in seen
                or cleanup["timings_seconds"] != row["timings"]
                or read(case / "native-preflight.json")["status"] != "ready_for_attempt"
                or png_dimensions(case / "smoke-window.png") != smoke["screenshot_dimensions"]
                or cleanup["virtualized"] is not True or cleanup["budget_seconds"] != 60
                or cleanup["app_pid"] != smoke["app_pid"] or smoke["app_pid"] != smoke["screenshot_owner_pid"]
                or window["expected_visible"] is not True or window["window_owner_pid"] != smoke["app_pid"]
                or trace["id"] in turns or trace["thread_id"] in threads or trace["status"] != "done"
                or trace["id"] != smoke["turn_id"] or trace["thread_id"] != smoke["thread_id"]
                or smoke["case_id"] not in trace["user_text"] or len(smoke["worker_outputs"]) != 2
                or workspace["outputs"] != smoke["worker_outputs"]):
            raise ValueError("missing, inconsistent or duplicate native evidence")
        seen.add(row["case_id"])
        turns.add(trace["id"])
        threads.add(trace["thread_id"])
    return dict(accepted=len(seen), requested=rounds, completed=len(rows),
                first_ready=sum(r["ready"] and r["attempts"] == 1
                                and len(r.get("pressure", {}).get("load", [])) <= 1 for r in rows),
                passed=done["passed"] is True and len(rows) == len(seen) == rounds)


def reuse(ssh, evidence, previous, profile, expected, ax):
    """Only reuse the live actor for identical inputs; never auto-restart a stale owner."""
    from native_macos_queue import read
    record = read(previous / "stage.json")
    config = read(previous / "candidate.json")
    directory = record["path"]
    if (not re.fullmatch(r"/tmp/zwai-smoke\.[a-zA-Z0-9]{8}", directory)
            or "special" in config or config["asset_sha256"] != expected
            or any(config[key] != profile[key] for key in ("vm_id", "uid", "mac", "interface"))):
        raise ValueError("candidate or guest changed")
    files = {"tools/native_macos_" + name: ROOT / ("tools/native_macos_" + name)
             for name in ("queue.py", "smoke.py", "case.py", "readiness.py", "access_guest.py", "ax.m")}
    files.update({"bin/native-macos-ax": ax, "bin/native-macos-ax.json": Path(str(ax) + ".json"),
                  "candidate.json": previous / "candidate.json"})
    checks = [hashlib.sha256(path.read_bytes()).hexdigest() + "  " + name for name, path in files.items()]
    checks.append(expected + "  candidate.zip")
    checks.append(config["binary"] + "  package/zwai.app/Contents/MacOS/zwai")
    remote(ssh, f"cd {directory} && shasum -a 256 -c - && codesign --verify --deep --strict package/zwai.app",
           ("\n".join(checks) + "\n").encode())
    save_json(evidence / "stage.json", record)
    save_json(evidence / "candidate.json", config)
    return directory


def host_capacity():
    """One advisory sample for preflight, sampled again at actual admission."""
    cores = os.cpu_count() or 1
    return os.getloadavg()[0], cores, 2 * cores


def host_busy(cores):
    # A new parallel build may saturate the host before its load average rises.
    # Only read percentages. Keep command lines and other projects out of logs.
    data = subprocess.check_output(["/bin/ps", "-A", "-o", "%cpu="], timeout=5,
                                   env=dict(os.environ, LC_ALL="C"), text=True)
    samples = [float(value) for value in data.split()]
    if not samples or any(not 0 <= value <= 100 * cores for value in samples):
        raise RuntimeError("Invalid host CPU inventory")
    return sum(samples) / (100 * cores)


def wait_capacity(ssh, evidence, timeout, *, stable=False, filename="capacity.jsonl", quiet=10):
    """Queue before desktop login; do not consume a case budget while overloaded."""
    deadline = time.monotonic() + timeout
    since = None
    window = quiet if stable else 0
    previous = None
    with private_binary(evidence / filename) as stream:
        while True:
            values = remote(ssh, "/usr/sbin/sysctl -n hw.ncpu vm.loadavg").decode().split()
            host, cores, limit = host_capacity()
            count, guest = int(values[0]), float(values[2])
            adequate = 0 <= host <= limit and 0 <= guest <= 2 * count and count > 0
            busy = host_busy(cores) if stable else None
            now = time.monotonic()
            if stable:
                adequate = adequate and busy <= 2 / 3
                if previous is not None and now - previous > 15:
                    since = None
                previous = now
            if not adequate:
                since = None
                if stable:
                    window = 90
            elif since is None:
                since = now
            ready = adequate and now - since >= window
            stream.write((json.dumps(dict(time=time.time(), host=host, cores=cores,
                                         guest=guest, vcpus=count, busy=busy, ready=ready, window=window)) + "\n").encode())
            stream.flush()
            if ready:
                return True
            remaining = deadline - time.monotonic()
            if remaining <= 0:
                return False
            time.sleep(min(5 if adequate else 10, remaining))


def run(args):
    from native_macos_queue import read
    from native_macos_smoke import validate_helper
    evidence = args.evidence.absolute()
    evidence.mkdir(mode=0o700, parents=True)
    profile = access.load_profile(args.profile)
    start = time.monotonic()
    phases = {}
    phase = "queue"
    try:
        vm_id = str(uuid.UUID(profile["vm_id"]))
        with reserve(vm_id, args.wait) as delay, HostValidationLease(
                ROOT, evidence, timeout=max(1, args.wait - delay)):
            phases["queue"] = time.monotonic() - start
            latch = Path.home() / ".zwai-native-leases" / (vm_id + ".pending")
            if os.path.lexists(latch):
                raise RuntimeError("unsettled native request; inspect " + str(latch))
            phase = "identity"
            managed = ready.managed_inputs(args.profile, args.session)
            if managed and not args.reuse:
                ssh = ready.prepare(sys.modules[__name__], profile, evidence)
            else:
                for attempt in range(3):
                    probe = evidence / ("identity-%d" % attempt)
                    probe.mkdir(mode=0o700)
                    try:
                        ssh = connect(profile, probe)
                        break
                    except RuntimeError as exc:
                        save_json(probe / "blocked.json", dict(error=str(exc)))
                        if attempt == 2:
                            raise
                        time.sleep(2 ** attempt)
            phases["identity"] = time.monotonic() - start - phases["queue"]
            phase = "capacity"
            if not wait_capacity(ssh, evidence, args.wait, stable=bool(managed)):
                raise TimeoutError("overloaded host or guest; no GUI launched")
            phases["capacity_at"] = time.monotonic() - start
            phase = "candidate"
            validate_helper(args.ax)
            if args.reuse:
                directory = reuse(ssh, evidence, args.reuse, profile, args.sha256, args.ax)
            else:
                directory = stage(ssh, profile, evidence, args.asset, args.sha256, args.ax)
            phases["prepared_at"] = time.monotonic() - start
            phase = "desktop"
            adapter = managed[0] if managed else args.session
            with desktop(ssh, directory, [str(adapter.resolve())] if adapter else None, evidence):
                if managed:
                    ready.admit(sys.modules[__name__], ssh, profile, evidence, args.wait)
                if not args.reuse:
                    open_terminal(ssh, directory)
                phase = "submit"
                request = uuid.uuid4().hex
                save_json(latch, dict(directory=directory, request=request, evidence=str(evidence)))
                job = submit(ssh, directory, evidence, args.rounds, request)
                phases["submitted_at"] = time.monotonic() - start
                phase = "observe"
                done = wait_job(ssh, directory, evidence, job)
                phases["completed_at"] = time.monotonic() - start
            phase = "collect"
            folder = collect(ssh, directory, evidence, job)
            phase = "audit"
            summary = audit(folder, job, read(evidence / "candidate.json")["binary"])
            save_json(evidence / "summary.json", summary)
            if "error" not in done and all(row["status"] != "cleanup" for row in done["rows"]):
                latch.unlink()
            print(json.dumps(summary))
            phase = "passed" if summary["passed"] else "failed"
            return 0 if summary["passed"] else 1
    finally:
        save_json(evidence / "timing.json", dict(phase=phase, seconds=time.monotonic() - start, **phases))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--profile", type=Path, required=True)
    parser.add_argument("--evidence", type=Path, required=True)
    candidate = parser.add_mutually_exclusive_group(required=True)
    candidate.add_argument("--asset", type=Path)
    candidate.add_argument("--reuse", type=Path, help="previous live candidate evidence directory")
    parser.add_argument("--sha256", required=True)
    parser.add_argument("--ax", type=Path, default=ROOT / "bin/native-macos-ax")
    parser.add_argument("--rounds", type=int, default=1)
    parser.add_argument("--wait", type=int, default=3600)
    parser.add_argument("--session", type=Path, help="private desktop adapter, begin/ready handshake")
    args = parser.parse_args()
    if args.session:
        info = args.session.stat()
        if info.st_uid != os.getuid() or info.st_mode & 0o077 or not os.access(args.session, os.X_OK):
            parser.error("desktop adapter must be a private executable owned by this user")
    if not 1 <= args.rounds <= 100 or args.wait < 0 or not re.fullmatch("[0-9a-f]{64}", args.sha256):
        parser.error("need 1..100 rounds, nonnegative queue wait and lowercase SHA-256")
    return run(args)


if __name__ == "__main__":
    raise SystemExit(main())
