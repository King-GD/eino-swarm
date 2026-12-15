"""Fresh real-task comparisons on previously exposed failures and controls."""

import argparse
import csv
import json
from pathlib import Path
import random

from meter import HERE, ex, measured
import audit
import evidence
import final_changes
import final_projects
import reserve_changes
import reserve_projects
import reserve_repairs
import run
import validation as v

INCIDENT = "finalchange03"
CRITICAL = (
    "change01",
    "change02",
    "cont03",
    "cont05",
    "finalchange03",
    "finalchange06",
    "finalcont01",
    "holdcont05",
    "holdmulti03",
    "holdmulti04",
    "multi04",
    "seq03",
)
SAMPLE = CRITICAL + ("finalchange01", "plain03", "holdfix03")


def order(names, builds):
    rng = random.Random(121501)
    plan = []
    for r in range(1, 9):
        ids = list(names) if r <= 3 else [INCIDENT]
        rng.shuffle(ids)
        for i, n in enumerate(ids):
            for a in builds if (i + r) % 2 else builds[::-1]:
                plan.append((n, a, r))
    return plan


def freeze(out, base, builds, create):
    previous = {}
    for key in ("main", "reserve", "section-final"):
        lock = audit.load(base / key / "manifest.json")
        tasks = audit.load(base / key / "tasks.json")
        audit.require(ex.protocol.digest(tasks) == lock["cases"], "bad input")
        previous.update({c["id"]: c for c in tasks})
    with (base / "task-comparison.csv").open() as f:
        bad = {
            r["case"]
            for r in csv.DictReader(f)
            if r["build"] != "A" and r["critical"] == "1"
        }
    audit.require(bad == set(CRITICAL), "missing failed case")
    cases = {k: previous[k] for k in SAMPLE}
    paths = {a: (base if a == "F" else out.parent) / a for a in builds}
    audit.require(
        ex.protocol.file_digest(base / "F") == lock["binaries"]["F"], "wrong F"
    )
    sources = {**lock["source"]}
    for path in [
        HERE / "meter.py",
        HERE / "screen.py",
        HERE / "SCREEN.md",
        ex.HERE / "evidence.py",
    ]:
        sources[str(path.relative_to(ex.ROOT))] = ex.protocol.file_digest(path)
    for path, digest in sources.items():
        audit.require(
            ex.protocol.file_digest(ex.ROOT / path) == digest, "source drift " + path
        )
    plan = dict(
        provider=lock["provider"],
        model=lock["model"],
        source=sources,
        cases=ex.protocol.digest(cases),
        schedule=order(cases, builds),
        binaries={a: ex.protocol.file_digest(p) for a, p in paths.items()},
    )
    v.guard(out, plan, cases, create)
    return plan, cases, paths


def grader(n, category):
    if category == "repair":
        return reserve_repairs.grade
    if n.startswith("final"):
        return final_changes.grade if category == "change" else final_projects.grade
    if n.startswith("hold"):
        return reserve_changes.grade if category == "change" else reserve_projects.grade
    return (
        run.changes.grade
        if category in ("change", "longitudinal")
        else run.projects.grade
    )


def report(out, plan, cases):
    rows = []
    evidence_by_id = {}
    seen = set()
    counts = evidence.decision_counts()
    for key in plan["schedule"]:
        n, a, r = key
        d = run.trial_path(out, key)
        c = cases[n]
        cat = c["category"]
        row, ev = audit.grade_one(c, "C", r, d, plan["model"], {cat: grader(n, cat)})
        audit.require(not seen.intersection(ev["turns"]), "reused conversation")
        seen.update(ev["turns"])
        records = [json.loads(l) for l in (d / "wire.jsonl").read_text().splitlines()]
        first = next(
            x["skill_index"]
            for x in records
            if x["phase"] == "start" and "read" in x["skill_index"]["tools"]
        )
        delivery = audit.load(d / "delivery.json")
        if n in counts:
            row["constraint_errors"] = evidence.wrong_decisions(n, ev["grade"], counts)
        row.update(
            build=a,
            wire=ev["wire"]["wire_tokens"],
            unknown=ev["wire"]["unknown"],
            flags=ev["issues"],
            full=first["full"],
            partial=first["partial"],
            outcome=ev["states"][-1][1],
            topic=ev["tools"].get("read_project_topic", 0),
            history=ev["tools"].get("query_history", 0),
            idle=delivery["quiet"],
            disconnects=sum(bool(x["closed"]) for x in delivery["receipts"]),
        )
        if n == INCIDENT:
            try:
                raw = json.loads(audit.load(d / "files.json")["decisions.json"])
            except (KeyError, ValueError):
                raw = {}
            row["decision"] = raw.get("B5") if isinstance(raw, dict) else None
        rows.append(row)
        evidence_by_id[f"{n}.{r}.{a}"] = ev
    for a in plan["binaries"]:
        sample = [x for x in rows if x["build"] == a]
        main = [x for x in sample if x["rep"] <= 3]
        print(
            a,
            len(main),
            sum(x["passed"] for x in main),
            [x["case"] for x in sample if x["critical"]],
            [x["decision"] for x in sample if x["case"] == INCIDENT],
            "wire tokens",
            sum(x["wire"] for x in main),
            "unknown",
            sum(x["unknown"] for x in sample),
        )
    ex.save(
        out / "grading.json",
        dict(manifest=ex.protocol.digest(plan), rows=rows, evidence=evidence_by_id),
    )


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("out", type=Path)
    p.add_argument("--base", type=Path, required=True)
    p.add_argument("--builds", default="FG", choices=["FG", "GH", "FH", "HI", "FI"])
    p.add_argument("--freeze", action="store_true")
    p.add_argument("--jobs", type=int, choices=range(1, 5))
    args = p.parse_args()
    dest = args.out.resolve()
    plan, cases, paths = freeze(dest, args.base.resolve(), args.builds, args.freeze)
    if args.jobs:
        with measured():
            v.execute(dest, plan, cases, paths, args.jobs)
    if not args.freeze or args.jobs:
        report(dest, plan, cases)
