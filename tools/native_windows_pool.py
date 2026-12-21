"""Run a pinned Windows UTM release batch on an isolated interactive CI guest."""

import base64
import hashlib
from http.server import HTTPServer, BaseHTTPRequestHandler
import ipaddress
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import subprocess
import time
import zipfile

from native_macos_case import save_json, private_binary
from native_macos_smoke import png_dimensions

TOOLS = Path(__file__).resolve().parent


def require(condition, label):
    if not condition:
        raise ValueError("Windows native validation failed: " + label)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def validate_case(bundle, row, case):
    with zipfile.ZipFile(bundle) as z:
        require(
            len(z.namelist()) == len(set(z.namelist()))
            and sum(i.file_size for i in z.infolist()) < 128 * 1024**2,
            "evidence size/duplicates",
        )

        def obj(name):
            return json.loads(z.read(name))

        require(
            obj("candidate.json")
            == dict(
                version=row["version"],
                source_sha=row["source_sha"],
                asset_sha256=row["sha256"],
                asset_name=row["name"],
                executable_sha256=row["exe_sha256"],
            ),
            "candidate",
        )
        launch = obj("launched.json")
        pid = launch["native_pid"]
        require(
            launch["case_id"] == case
            and launch["job_kill_on_close"] is True
            and pid > 0,
            "job",
        )
        for i, action in enumerate(
            ["activate", "fill", "send", "snapshot", "close"], 1
        ):
            s = obj(f"result-{i}-receipt.json")
            require(
                s["action"] == action
                and s["sequence"] == i
                and s["passed"] is True
                and s["case_id"] == case,
                action,
            )
            if i < 5:
                observation = s["observation"]
                require(
                    observation["native_pid"] == observation["foreground_pid"] == pid
                    and observation["foreground_matches"] is True,
                    "foreground",
                )
                png_dimensions(zipfile.Path(z, f"result-{i}.png"))
            if action == "fill":
                prompt = (
                    f"Run the offline release validation task on Windows {row['arch']}."
                )
                require(s["value_readback"] == prompt, "UIA readback")
            if action == "send":
                require(s["invoke_attempted"] is True and s["invoked"] is True, "send")
        trace = obj("trace.json")
        require(
            trace["turn"]["status"] == "done"
            and trace["turn"]["user_text"] == prompt
            and any(e["kind"] == "finished" for e in trace["events"]),
            "offline trace",
        )
        clean = obj("cleanup.json")
        require(
            clean["case_id"] == case
            and clean["native_pid"] == pid
            and clean["passed"] is True
            and clean["job_closed"] is True
            and clean["remaining"] == []
            and clean["scenario_error"] is None,
            "cleanup",
        )
        return clean["elapsed_seconds"]


def audit(folder, cfg, rows, run_id):
    summary = json.loads((folder / "summary.json").read_bytes())
    require(
        summary["vm"] == cfg["vm_id"]
        and summary["id"] == run_id
        and summary["computer"] == cfg["computer"]
        and summary["account"] == cfg["user"]
        and summary["passed"] is True
        and summary["remaining"] == 0
        and summary["case_count"] == 2 * cfg["rounds"]
        and len(summary["rounds"]) == cfg["rounds"],
        "batch",
    )
    for i in range(1, cfg["rounds"] + 1):
        for row in rows:
            arch = row["arch"]
            validate_case(folder / f"{arch}-{i}.zip", row, f"qa-{run_id}-{arch}-r{i}")
    return summary["rounds"]


def render(name, fields):
    return re.sub(
        r"@([A-Z]+)@", lambda m: str(fields[m[1]]), (TOOLS / name).read_text()
    )


def task(cfg, values, mode, folder):
    bridge = Path(cfg["bridge"])
    require(digest(bridge) == cfg["bridge_sha256"], "bridge identity")
    ps = render("native_windows_task.ps1", dict(values, MODE=mode))
    request = dict(
        action="exec",
        vm_id=cfg["vm_id"],
        path=r"C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe",
        args=[
            "-NoProfile",
            "-NonInteractive",
            "-EncodedCommand",
            base64.b64encode(ps.encode("utf-16le")).decode(),
        ],
    )
    proc = subprocess.run(
        [bridge], input=json.dumps(request).encode(), capture_output=True, timeout=180
    )
    response = json.loads(proc.stdout)
    result = response["result"]
    save_json(
        folder / f"{mode}.json",
        dict(
            code=proc.returncode,
            exited=result.get("exited"),
            status=result.get("exitCode"),
            error=base64.b64decode(result.get("errorData") or "")
            .decode("utf-8", "replace")
            .replace(values["ORIGIN"], "<private>"),
        ),
    )
    require(
        not proc.returncode
        and not proc.stderr
        and not response["errors"]
        and not response.get("error")
        and result["exited"]
        and result["exitCode"] == 0
        and not result.get("errorData")
        and base64.b64decode(result["outputData"]).strip() == values["RUN"].encode(),
        mode,
    )


class Exchange(BaseHTTPRequestHandler):
    """Single client, fixed names, one write per receipt. Never log bearer paths."""

    def log_message(self, *args):
        pass

    def setup(self):
        self.request.settimeout(45)
        super().setup()

    def name(self):
        if self.client_address[0] == self.server.guest and self.path.startswith(
            self.server.prefix
        ):
            return self.path[len(self.server.prefix) :]

    def do_GET(self):
        path = self.server.download.get(self.name())
        if not path:
            return self.send_error(404)
        with path.open("rb") as src:
            self.send_response(200)
            self.send_header("Content-Length", str(path.stat().st_size))
            self.end_headers()
            shutil.copyfileobj(src, self.wfile)

    def do_POST(self):
        name = self.name()
        count = self.headers.get("Content-Length", "")
        if (
            name not in self.server.allowed
            or not count.isdecimal()
            or not 0 < int(count) < 20 * 1024**2
        ):
            return self.send_error(404)
        path = self.server.folder / name
        temp = path.with_suffix(".partial")
        with os.fdopen(
            os.open(temp, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "wb"
        ) as out:
            remaining = int(count)
            while remaining:
                block = self.rfile.read(min(65536, remaining))
                if not block:
                    raise OSError("short receipt")
                out.write(block)
                remaining -= len(block)
            out.flush()
            os.fsync(out.fileno())
        os.link(temp, path)
        temp.unlink()
        self.server.allowed.remove(name)
        self.send_response(201)
        self.send_header("Content-Length", "0")
        self.end_headers()


def run(folder, cfg, files, version, source, run_id, arm):
    vm, host, guest = cfg["vm_id"], cfg["host_ip"], cfg["guest_ip"]
    require(
        re.fullmatch(r"[A-Za-z0-9-]+", cfg["computer"])
        and re.fullmatch(
            re.escape(cfg["computer"]) + r"\\[\w.-]+", cfg["user"], re.ASCII
        ),
        "interactive user",
    )
    require(
        cfg["computer"].upper() == "CI-WINDOWS"
        and re.fullmatch(r"(?:[0-9A-F]{2}-){5}[0-9A-F]{2}", cfg["mac"]),
        "CI identity",
    )
    for ip in (host, guest):
        address = ipaddress.IPv4Address(ip)
        require(
            address.is_private
            and not address.is_loopback
            and not address.is_unspecified,
            "private network",
        )

    def output(*args):
        return subprocess.check_output(args, text=True, timeout=25)

    iface = re.search(
        r"interface:\s+(bridge\d+)", output("/sbin/route", "-n", "get", guest)
    )
    require(
        iface
        and host in output("/sbin/ifconfig", iface[1]).split()
        and guest in output("utmctl", "ip-address", vm).split()
        and host != guest,
        "VM route",
    )
    rows = []
    for path in files:
        with zipfile.ZipFile(path) as archive:
            require(archive.namelist() == ["zwai.exe"], "archive layout")
            exe = hashlib.sha256(archive.read("zwai.exe")).hexdigest()
        rows.append(
            dict(
                name=path.name,
                sha256=digest(path),
                arch=path.stem.split("-")[-1],
                version=version,
                source_sha=source,
                exe_sha256=exe,
            )
        )
    manifest = folder / "candidate.json"
    save_json(manifest, dict(assets=rows))
    driver = TOOLS / "native_windows_case.ps1"
    values = dict(
        VM=vm,
        MAC=cfg["mac"],
        HOST=cfg["computer"],
        USER=cfg["user"],
        RUN=run_id,
        ROUNDS=cfg["rounds"],
        SOURCE=source,
        VERSION=version,
        MANIFEST=digest(manifest),
        DRIVER=digest(driver),
    )
    batch = folder / "native_windows_batch.ps1"
    with private_binary(batch) as f:
        f.write(render(batch.name, values).encode())
    with HTTPServer((host, 0), Exchange) as server:
        server.folder, server.guest = folder, guest
        server.download = {p.name: p for p in [*files, driver, batch, manifest]}
        server.prefix = "/" + secrets.token_urlsafe(24) + "/"
        server.allowed = {
            f"{arch}-{i}.zip"
            for arch in ("arm64", "amd64")
            for i in range(1, cfg["rounds"] + 1)
        }
        server.allowed.add("summary.json")
        server.timeout = 1
        values.update(
            ORIGIN=f"http://{host}:{server.server_port}{server.prefix[:-1]}",
            DIGEST=digest(batch),
        )
        # The agent downloads the batch before starting the interactive task.
        from concurrent.futures import ThreadPoolExecutor

        with ThreadPoolExecutor(1) as pool:
            arm()
            started = pool.submit(task, cfg, values, "start", folder)
            deadline = time.monotonic() + 1100
            while "summary.json" in server.allowed:
                if started.done():
                    started.result()
                if time.monotonic() > deadline:
                    raise TimeoutError("Windows batch missing terminal evidence")
                count = len(server.allowed)
                server.handle_request()
                if count != len(server.allowed):
                    deadline = time.monotonic() + 1100
                    print(
                        "Windows captured", count - 1, "receipts remaining", flush=True
                    )
            started.result()
    require(
        json.loads((folder / "summary.json").read_bytes())["passed"] is True, "scenario"
    )
    task(cfg, values, "finish", folder)
    return audit(folder, cfg, rows, run_id)
