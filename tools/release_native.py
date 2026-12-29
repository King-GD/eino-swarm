"""Optional release gate for retained desktop ZIPs. Never builds or publishes."""

import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import time
import uuid
import zipfile

import native_macos_pool as pool
from native_macos_case import private_binary, save_json

TOOLS = Path(__file__).resolve().parent


def digest(path):
    if path.is_symlink() or not path.is_file():
        raise ValueError("Expected regular native input: " + str(path))
    return hashlib.sha256(path.read_bytes()).hexdigest()


def inventory(folder):
    paths = list(folder.rglob("*"))
    if any(p.is_symlink() for p in paths):
        raise ValueError("Unexpected native evidence symlink")
    return {str(p.relative_to(folder)): digest(p) for p in paths if p.is_file()}


def bind(files, cfg, version, source, platform):
    if (
        not re.fullmatch(r"\d+\.\d+\.\d+", version)
        or not re.fullmatch("[0-9a-f]{40}", source)
        or type(cfg["rounds"]) is not int
        or not 1 <= cfg["rounds"] <= 100
    ):
        raise ValueError("Invalid native release identity or round count")
    assets = {p.name: digest(p) for p in files}
    if assets != cfg["assets"] or not files:
        raise ValueError("Unexpected native release ZIP set or digest")
    paths = [
        TOOLS / "release_native.py",
        TOOLS / "native_macos_pool.py",
        TOOLS / "native_macos_case.py",
        TOOLS / "native_macos_smoke.py",
    ]
    if platform == "windows":
        paths += list(TOOLS.glob("native_windows*.*"))
        if digest(Path(cfg["bridge"])) != cfg["bridge_sha256"]:
            raise ValueError("Windows bridge changed")
    else:
        paths += list(TOOLS.glob("native_macos*.*"))
        paths += [Path(cfg[k]) for k in ("profile", "ax", "writer", "binding")]
        paths.append(Path(cfg["ax"] + ".json"))
        paths += pool.ready.managed_inputs(cfg["profile"], cfg.get("session"))
        if cfg.get("session"):
            paths.append(Path(cfg["session"]))
    return dict(
        version=version,
        source_sha=source,
        platform=platform,
        config=cfg,
        inputs={str(p): digest(p) for p in paths},
    )


def check_archives(files, platform, source):
    from release import validate_macos_zip, validate_windows_zip
    from native_macos_resilience import build_identity

    for path in files:
        if platform == "macos":
            validate_macos_zip(path)
        else:
            validate_windows_zip(path)
            with tempfile.TemporaryDirectory() as d, zipfile.ZipFile(path) as z:
                exe = Path(d) / "zwai.exe"
                with private_binary(exe) as stream:
                    stream.write(z.read("zwai.exe"))
                build_identity(exe, source)


def replay(folder, cfg, platform, request):
    if platform == "windows":
        import native_windows_pool as worker

        for stage in ("start", "finish"):
            task = json.loads((folder / f"{stage}.json").read_bytes())
            if task != dict(code=0, exited=True, status=0, error=""):
                raise ValueError("Missing interactive task acknowledgement")
        rows = json.loads((folder / "candidate.json").read_bytes())["assets"]
        if len(rows) != 2 or {r["name"]: r["sha256"] for r in rows} != cfg["assets"]:
            raise ValueError("Windows receipt asset set differs")
        return worker.audit(folder, cfg, rows, request)
    import native_macos_special as worker

    submission = json.loads((folder / "request.json").read_bytes())
    stage = json.loads((folder / "stage.json").read_bytes())
    if submission != dict(request=request, directory=stage["path"], rounds=cfg["rounds"]):
        raise ValueError("Mac submission differs from release request")
    job = json.loads((folder / "job.json").read_bytes())
    spec = json.loads((folder / "candidate.json").read_bytes())["special"]
    if (
        bool(pool.ready.managed_inputs(cfg["profile"], cfg.get("session"))) != spec.get("smoke", False)
        or job["request"] != request
        or job["rounds"] != cfg["rounds"]
        or spec["phases"] != worker.harness.normalize_selection(cfg["phases"])
    ):
        raise ValueError("Mac receipt scope differs")
    return worker.audit(folder / request, job, spec, cfg["assets"][spec["asset"]])


def gate(plan, files, platform, version, source):
    if plan["version"] != version or plan["source_sha"] != source:
        raise ValueError("Native plan belongs to another version/source")
    cfg = plan[platform]
    identity = bind(files, cfg, version, source, platform)
    root = Path(plan["evidence"])
    if not root.is_absolute() or root.is_symlink():
        raise ValueError("Expected absolute private evidence path")
    root.mkdir(mode=0o700, parents=True, exist_ok=True)
    if root.stat().st_uid != os.getuid() or root.stat().st_mode & 0o077:
        raise ValueError("Native evidence root is not private")
    vm = str(uuid.UUID(cfg["vm_id"]))
    started = time.monotonic()
    with pool.reserve(vm, 600) as delay:
        pending = Path.home() / ".zwai-native-leases" / (vm + ".pending")
        if os.path.lexists(pending):
            raise RuntimeError("Inspect unsettled VM request: " + str(pending))
        receipt = root / (platform + ".json")
        folder = root / platform
        if folder.is_symlink() or receipt.is_symlink():
            raise ValueError("Native receipt path redirected")
        if receipt.exists():
            record = json.loads(receipt.read_bytes())
            if (
                record["identity"] != identity
                or record["passed"] is not True
                or not record["files"]
                or inventory(folder) != record["files"]
                or len(record["seconds"]) != cfg["rounds"]
            ):
                raise ValueError("Native evidence changed or stale")
            request = json.loads((folder / "coordinator.json").read_bytes())
            if request != dict(id=record["id"], identity=identity) or not re.fullmatch(
                "[a-f0-9]{32}", record["id"]
            ):
                raise ValueError("Native request identity changed")
            if record["seconds"] != replay(folder, cfg, platform, record["id"]):
                raise ValueError("Inconsistent native receipts")
            return cfg["assets"]
        check_archives(files, platform, source)
        folder.mkdir(mode=0o700)
        request = uuid.uuid4().hex
        coordinator = dict(identity=identity, id=request)
        save_json(folder / "coordinator.json", coordinator)
        if platform == "windows":
            import native_windows_pool as worker
        else:
            import native_macos_special as worker

        def arm():
            save_json(pending, dict(request=request, evidence=str(folder)))

        try:
            seconds = worker.run(folder, cfg, files, version, source, request, arm)
            if (
                json.loads((folder / "coordinator.json").read_bytes()) != coordinator
                or len(seconds) != cfg["rounds"]
                or bind(files, cfg, version, source, platform) != identity
            ):
                raise ValueError("Incomplete native validation or changed inputs")
        except zipfile.BadZipFile as exc:
            raise ValueError("Corrupt native receipt") from exc
        pending.unlink()
        result = dict(
            identity=identity,
            passed=True,
            id=request,
            files=inventory(folder),
            seconds=seconds,
            queue_seconds=delay,
            total_seconds=time.monotonic() - started,
        )
        tmp = receipt.with_suffix(".pending")
        if os.path.lexists(tmp):
            raise ValueError("Unsettled native receipt")
        save_json(tmp, result)
        tmp.replace(receipt)
        print(
            platform,
            "native rounds",
            len(seconds),
            "seconds",
            result["total_seconds"],
            flush=True,
        )
        return cfg["assets"]


def validate(root, version, platform, plan):
    from release import windows_release_files

    source = subprocess.check_output(
        ["git", "rev-parse", "HEAD"], cwd=root, text=True
    ).strip()
    if platform == "windows":
        files = windows_release_files(root, version)
    else:
        files = [root / "bin" / f"zwai-{version}-darwin-arm64.zip"]
    gate(plan, files, platform, version, source)
