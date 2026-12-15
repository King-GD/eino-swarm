"""Confirm a deterministic retrieval fix at the first manager request and on independent tasks."""

import argparse
from collections import Counter
from contextlib import nullcontext
import json
from pathlib import Path
from unittest.mock import patch

import audit
import experiment as ex
import replicate
import run
import validation as v
from audit import load, require


TARGET = "holdmulti04"
CONTROL = "multi03"


def schedule():
    return [
        (n, "F" if a == "E" else a, r) for n, a, r in v.order([TARGET, CONTROL], "D")
    ]


def observer(inspect, paragraph):
    def observe(body):
        info = inspect(body)
        info["rule"] = any(
            paragraph in m["content"]
            for m in body.get("messages", [])
            if m["role"] == "system"
        )
        return info

    return observe


def instrument(paragraph):
    # Record only a boolean. The real proxy still forwards the original request.
    original = ex.gateway.make_server

    def listen(*args, inspect_model, **kwargs):
        return original(
            *args, inspect_model=observer(inspect_model, paragraph), **kwargs
        )

    return patch.object(ex.gateway, "make_server", listen)


def qualified(rows):
    require(
        Counter((r["case"], r["build"], r["rep"]) for r in rows) == Counter(schedule()),
        "incomplete screen",
    )
    for r in rows:
        if r["case"] == TARGET and r["received"] != (r["build"] == "F"):
            return False
        if r["build"] == "F" and (
            r["critical"] or (r["case"] == TARGET and not r["passed"])
        ):
            return False

    def passed(build):
        return sum(
            r["passed"] for r in rows if r["case"] == CONTROL and r["build"] == build
        )

    return passed("F") >= passed("D")


def inspect_check(out, plan, cases):
    rows = []
    receipts = {}
    for key in plan["schedule"]:
        n, a, r = key
        root = run.trial_path(out, key)
        grader = replicate.reserve_projects.grade if n == TARGET else run.projects.grade
        row, details = audit.grade_one(
            cases[n], "C", r, root, plan["model"], {cases[n]["category"]: grader}
        )
        wire = [json.loads(l) for l in (root / "wire.jsonl").read_text().splitlines()]
        first = next(
            x["skill_index"]
            for x in wire
            if x["phase"] == "start"
            and {"read", "write"} <= set(x["skill_index"]["tools"])
        )
        rows.append(dict(row, build=a, received=first["rule"]))
        receipts[f"{n}.{a}.{r}"] = details
    accepted = qualified(rows)
    ex.save(
        out / "grading.json",
        dict(
            summary=dict(manifest=ex.protocol.digest(plan), admit=accepted),
            rows=rows,
            evidence=receipts,
        ),
    )
    print("qualified", accepted)


def freeze_plan(parent, check):
    original, first = replicate.validate_source(parent / "main")
    reserve, second = replicate.validate_source(parent / "reserve")
    require(original["model"] == reserve["model"], "route changed")
    sources = replicate.reserve_sources()
    extra = ["section.py", "SECTION.md", "validation.py", "EXCERPTS.md"]
    if check:
        cases = [c for c in first + second if c["id"] in {TARGET, CONTROL}]
        order = schedule()
        bins = {"D": parent / "D", "F": parent / "F"}
        require(
            ex.protocol.file_digest(bins["D"]) == reserve["binaries"]["C"],
            "changed control",
        )
    else:
        cases = v.final_inputs()
        run.validate(cases + [c for c in first if c["category"] == "longitudinal"])
        require(
            len({c["origin"] for c in first + second + cases}) == 93, "duplicate origin"
        )
        order = [
            (n, "F" if a == "E" else a, r)
            for n, a, r in v.order([c["id"] for c in cases], "B")
        ]
        bins = {"B": parent / "A", "F": parent / "F"}
        require(
            ex.protocol.file_digest(bins["B"]) == original["binaries"]["B"],
            "changed baseline",
        )
        extra.extend(["final_projects.py", "final_changes.py", "final_repairs.py"])
    for name in extra:
        file = ex.HERE / name
        sources[str(file.relative_to(ex.ROOT))] = ex.protocol.file_digest(file)
    plan = dict(
        schedule=order,
        source=sources,
        provider=original["provider"],
        model=original["model"],
        binaries={a: ex.protocol.file_digest(file) for a, file in bins.items()},
        cases=ex.protocol.digest(cases),
    )
    if not check and (parent / "final" / "manifest.json").exists():
        previous = load(parent / "final" / "manifest.json")
        require(
            plan["cases"] == previous["cases"]
            and all(
                plan["source"][k] == value for k, value in previous["source"].items()
            )
            and plan["schedule"]
            == [(n, "F" if a == "E" else a, r) for n, a, r in previous["schedule"]],
            "independent panel changed",
        )
    return plan, cases, bins


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("directory", type=Path)
    parser.add_argument("--check", action="store_true")
    parser.add_argument("--freeze", action="store_true")
    parser.add_argument("--replacement", type=Path)
    parser.add_argument("--jobs", type=int, default=0)
    args = parser.parse_args()
    out = args.directory.resolve()
    plan, cases, paths = freeze_plan(out.parent, args.check)
    v.guard(out, plan, cases, args.freeze)
    if args.freeze:
        raise SystemExit(0)
    by_id = {c["id"]: c for c in cases}
    batch = plan
    if args.replacement:
        require(not args.check, "no diagnostic retries")
        flags = load(out / "grading.json")["summary"]
        require(flags["manifest"] == ex.protocol.digest(plan), "wrong panel")
        batch = dict(
            plan,
            schedule=v.matched(plan["schedule"], flags["issues"]),
            origin=flags["manifest"],
        )
        v.guard(args.replacement, batch, cases, not args.replacement.exists())
    if args.jobs:
        if not args.check:
            control = out.parent / "section-check"
            locked = load(control / "manifest.json")
            status = load(control / "grading.json")["summary"]
            require(
                status["admit"]
                and status["manifest"] == ex.protocol.digest(locked)
                and locked["binaries"]["F"] == plan["binaries"]["F"],
                "unqualified candidate",
            )
        with (
            instrument(by_id[TARGET]["knowledge"].split("\n\n")[3])
            if args.check
            else nullcontext()
        ):
            v.execute(args.replacement or out, batch, by_id, paths, args.jobs)
    if args.check:
        inspect_check(out, plan, by_id)
    else:
        v.score(out, plan, by_id, False, args.replacement)
