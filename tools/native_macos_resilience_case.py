"""English accessibility labels and keyless local mode in this case only."""
import os
import subprocess
import time
from pathlib import Path

import native_macos_case as runner


def preflight(_lock, receipt, evidence, deadline):
    """Never start a fault case with WebKit services from another client."""
    if os.environ.get("ZWAI_RESILIENCE_PHASE") not in ("renderer", "gpu", "exhaustion"):
        return
    wait_for_quiet(receipt["case_id"], evidence, min(deadline, time.monotonic() + 30))


def wait_for_quiet(case_id, evidence, end):
    samples = []
    while time.monotonic() < end:
        args = ["/bin/ps", "-axo", "pid=,comm="]
        result = subprocess.run(args, capture_output=True, text=True, timeout=5)
        lines = [line.split(None, 1) for line in result.stdout.splitlines()]
        if (result.returncode or result.stderr or not lines
                or any(len(row) != 2 or not row[0].isdigit() for row in lines)):
            raise RuntimeError("WebKit preflight process inventory unavailable")
        peers = [dict(pid=int(pid), name=Path(command).name) for pid, command in lines
                 if Path(command).name.startswith(("com.apple.WebKit.WebContent", "com.apple.WebKit.GPU"))]
        samples.append(dict(at=time.time(), peers=peers))
        runner.save_json(evidence / "webkit-preflight.json", dict(case_id=case_id, samples=samples))
        if not peers:
            return
        time.sleep(.5)
    raise RuntimeError("WebKit peers remain before fault admission")


def prepare(_lock, receipt, environment, _processes, _scope, _deadline):
    path = Path(environment["ZWAI_NATIVE_DATA"]) / "config.yaml"
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as stream:
        stream.write("product:\n  mode: local\nui:\n  locale: en\n")
    receipt.update(fixture_product_mode="local", fixture_locale="en")


if __name__ == "__main__":
    raise SystemExit(runner.main(prepare=prepare, preflight=preflight))
