"""Lock the task bank first, and bind the candidate before any trial."""

import argparse
from pathlib import Path
import random

from meter import HERE, ex, measured
from audit import load, require
import replicate
import validation as v
import panel_grade
import suite


ARMS = "BOFC"
SOURCES = (
    "PROTOCOL.md",
    "meter.py",
    "panel.py",
    "panel_grade.py",
    "suite.py",
    "repair_cases.py",
    "repairs_panel.py",
    "constraints.py",
    "controls.py",
    "handbooks.py",
    "revisions.py",
)


def schedule(names):
    rng = random.Random(121502)
    order = list(ARMS)
    rng.shuffle(order)
    tokens = list(enumerate(names))
    rng.shuffle(tokens)
    records = []
    for rep in range(1, 4):
        group = list(enumerate(tokens))
        rng.shuffle(group)
        for index, (_, name) in group:
            i = (index + rep) % len(order)
            records.extend((name, a, rep) for a in order[i:] + order[:i])
    return records


def freeze_bank(out, base, create):
    previous = []
    origins = {}
    route = None
    paths = dict(B=base / "A", F=base / "F")
    for key in ("main", "reserve", "section-final"):
        lock, tasks = replicate.validate_source(base / key)
        origins[key] = ex.protocol.digest(lock)
        if route:
            require((lock["provider"], lock["model"]) == route, "different route")
        route = (lock["provider"], lock["model"])
        previous.extend(tasks)
    require(len(previous) == len({c["origin"] for c in previous}) == 93, "old bank")
    cases = suite.cases()
    suite.validate(cases, previous)
    require(len({c["id"] for c in cases + previous}) == 153, "case id reused")
    binaries = {a: ex.protocol.file_digest(p) for a, p in paths.items()}
    require(binaries == lock["binaries"], "unexpected comparator")
    source = dict(lock["source"])
    for name in SOURCES:
        path = HERE / name
        source[str(path.relative_to(ex.ROOT))] = ex.protocol.file_digest(path)
    bank = dict(
        model=lock["model"],
        provider=lock["provider"],
        previous=origins,
        cases=ex.protocol.digest(cases),
        source=source,
        binaries=binaries,
        schedule=schedule([x["id"] for x in cases]),
    )
    v.guard(out, bank, cases, create)
    return bank, cases, paths


def freeze_build(out, bank, cases, paths, candidate, create):
    sha = ex.protocol.file_digest(candidate)
    require(sha not in bank["binaries"].values(), "candidate must be distinct")
    plan = dict(
        bank,
        bank=ex.protocol.digest(bank),
        binaries=dict(bank["binaries"], O=sha, C=sha),
    )
    v.guard(out, plan, cases, create)
    return plan, dict(paths, O=candidate, C=candidate)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("bank", type=Path)
    parser.add_argument("--base", required=True, type=Path)
    parser.add_argument(
        "--lock",
        action="store_true",
        help="freeze cases and protocol without a candidate",
    )
    parser.add_argument("--out", type=Path)
    parser.add_argument("--candidate", type=Path)
    parser.add_argument(
        "--freeze", action="store_true", help="bind a candidate to the bank"
    )
    parser.add_argument(
        "--jobs",
        type=int,
        choices=range(1, 5),
        help="execute missing runs before grading",
    )
    parser.add_argument(
        "--replay", type=Path, help="one full arm group per flagged pair"
    )
    args = parser.parse_args()
    bank_dir = args.bank.resolve()
    if args.lock:
        require(
            not any((args.out, args.candidate, args.freeze, args.jobs, args.replay)),
            "freeze the task bank first",
        )
    bank, cases, paths = freeze_bank(bank_dir, args.base.resolve(), args.lock)
    if args.lock:
        return
    require(args.out and args.candidate, "specify out and candidate")
    out = args.out.resolve()
    plan, paths = freeze_build(
        out, bank, cases, paths, args.candidate.resolve(), args.freeze
    )
    if args.freeze:
        require(not args.jobs and not args.replay, "no requests while freezing")
        return
    target, study = out, plan
    replaced = None
    if args.replay:
        replaced = args.replay.resolve()
        primary = load(out / "grading.json")["summary"]
        require(
            primary["manifest"] == ex.protocol.digest(plan) and primary["issues"],
            "missing flags",
        )
        chosen = v.matched(plan["schedule"], primary["issues"])
        study = dict(plan, schedule=chosen, origin=primary["manifest"])
        target = replaced
        v.guard(target, study, cases, not target.exists())
    index = {c["id"]: c for c in cases}
    if args.jobs:
        with measured():
            v.execute(target, study, index, paths, args.jobs)
    panel_grade.report(out, plan, index, replaced)


if __name__ == "__main__":
    main()
