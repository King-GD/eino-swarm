"""Exercise the archived pure selector without constructing a publisher."""

import json
from pathlib import Path
import sys
from types import SimpleNamespace

sys.path.insert(0, str(Path("tools").resolve()))
from release_ios import IOSRelease


def select(row):
    version, frozen, override, builds = row
    ios = {} if frozen is None else {"marketing_version": frozen}
    settings = {} if override is None else {"marketing_version": override}
    published = [
        dict(
            app_id="local",
            build_number=str(b),
            successfully_published=ok,
            marketing_version=v,
        )
        for b, ok, v in builds
    ]
    args = SimpleNamespace(
        state=dict(ios=ios),
        config=settings,
        version=version,
        module=SimpleNamespace(APP_ID="local"),
        ledger=dict(releases=published),
        number="unassigned",
        source_sha="unassigned",
    )
    return IOSRelease.select_marketing_version(args)


if __name__ == "__main__":
    print(json.dumps([select(row) for row in json.load(sys.stdin)]))
