"""Compare output instructions on the frozen leave / implement tasks.

Keep S (the safety fixes) as control. The strict public-answer parser, file
boundary and explicit approval checks stay unchanged. Never unwrap an answer.
"""

import argparse
from pathlib import Path

from meter import ex, measured
from audit import require, load
import approval
from challenge import substitute
import challenge
import validation as v


def lock(base, old, new):
    template = base / "approval-s"
    plan = load(template / "manifest.json")
    raw = load(base / "approval-r" / "manifest.json")
    cases = load(template / "tasks.json")
    require(
        plan["cases"] == raw["cases"] == ex.protocol.digest(cases), "different inputs"
    )
    require(
        substitute(raw["schedule"], "PR", "PS") == list(map(tuple, plan["schedule"])),
        "different schedule",
    )
    require(
        old.name == "S" and ex.protocol.file_digest(old) == plan["binaries"]["S"],
        "unexpected previous version",
    )
    versions = {f.name: ex.protocol.file_digest(f) for f in (old, new)}
    require(len(set(versions.values())) == 2, "same binary")
    src = dict(plan["source"])
    for file in (__file__, challenge.__file__):
        path = Path(file).resolve()
        src[str(path.relative_to(ex.ROOT))] = ex.protocol.file_digest(path)
    require(
        all(ex.protocol.file_digest(ex.ROOT / n) == d for n, d in src.items()),
        "source drift",
    )
    return dict(
        plan,
        binaries=versions,
        source=src,
        schedule=substitute(plan["schedule"], "PS", list(versions)),
        origin=ex.protocol.digest(plan),
    ), cases


def main():
    p = argparse.ArgumentParser()
    p.add_argument("out", type=Path)
    p.add_argument("--base", type=Path, required=True)
    p.add_argument("--candidate", type=Path, required=True)
    p.add_argument("--freeze", action="store_true")
    p.add_argument("--jobs", type=int, choices=range(1, 5))
    args = p.parse_args()
    base = args.base.resolve()
    out = args.out.resolve()
    old, new = base / "S", args.candidate.resolve()
    plan, cases = lock(base, old, new)
    require(not (args.freeze and args.jobs), "freeze before execution")
    v.guard(out, plan, cases, args.freeze)
    if args.freeze:
        return
    if args.jobs:
        with measured(), approval.workflow():
            v.execute(out, plan, cases, {f.name: f for f in (old, new)}, args.jobs)
    approval.report(out, plan, cases)


if __name__ == "__main__":
    main()
