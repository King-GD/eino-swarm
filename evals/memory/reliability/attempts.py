"""Export physical attempts, counting each replay only once.

Grades stay with the frozen scorers. Never expose prompts, files, answers,
tool arguments, private reasoning, upstream request IDs or account data.
"""

import argparse
import csv
import io
import json
from pathlib import Path
import re

from meter import ex
from audit import load, require
from batches import combined
from observations import observe, trial_path
from validation import matched


def index(plan, grading, prior=None):
    summary = grading.get("summary", grading)
    schedule = list(map(tuple, plan["schedule"]))
    whole = schedule
    # Challenger manifests also cite an origin, but use their own grading.
    replay = "summary" in grading and "origin" in plan
    if replay:
        require(prior is not None, "missing primary")
        parent, original = prior
        first = original["summary"]
        require(
            plan["origin"] == first["manifest"] == ex.protocol.digest(parent)
            and plan == dict(parent, origin=plan["origin"], schedule=plan["schedule"])
            and plan["schedule"] == matched(parent["schedule"], first["issues"])
            and schedule
            and sorted(schedule) == sorted(map(tuple, summary["replaced"])),
            "wrong replay",
        )
        whole = list(map(tuple, parent["schedule"]))
        for case, build, rep in set(whole) - set(schedule):
            key = f"{case}.{build}.{rep}"
            require(
                grading["evidence"][key] == original["evidence"][key], "primary changed"
            )
    require(
        summary["manifest"] == (plan["origin"] if replay else ex.protocol.digest(plan)),
        "different grading plan",
    )
    scores = {(r["case"], r["build"], r["rep"]): r for r in grading["rows"]}
    require(
        len(scores) == len(grading["rows"]) == len(whole) and set(scores) == set(whole),
        "incomplete results",
    )
    return {k: scores[k] for k in schedule}


def requests(events):
    seen, pending = set(), set()
    for event in events:
        key = event["request_id"]
        if event["phase"] == "start":
            require(key and key not in seen, "duplicate model request")
            seen.add(key)
            pending.add(key)
        else:
            require(event["phase"] == "end" and key in pending, "unpaired response")
            pending.remove(key)
    require(not pending, "unpaired model request")


def label(value):
    require(
        isinstance(value, str) and re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._/-]*", value),
        "bad identifier",
    )
    return value


def receipt(root):
    plan = load(root / "manifest.json")
    tasks = load(root / "tasks.json")
    require(ex.protocol.digest(tasks) == plan["cases"], "tasks changed")
    for name, expected in plan["source"].items():
        require(
            ex.protocol.file_digest(root / "sources" / name) == expected,
            "scorer changed",
        )
    return plan, load(root / "grading.json"), tasks


def physical(root, originals):
    plan, grading, tasks = receipt(root)
    sha = ex.protocol.digest(plan)
    require(sha not in originals, "duplicate group")
    scores = index(plan, grading, originals.get(plan.get("origin")))
    originals[sha] = plan, grading
    if isinstance(tasks, list):
        tasks = {c["id"]: c for c in tasks}
    for key, score in scores.items():
        name, build, rep = key
        folder = trial_path(root, key)
        events = [
            json.loads(line)
            for line in (folder / "wire.jsonl").read_text().splitlines()
        ]
        requests(events)
        case = tasks[name]
        row = observe(root, key, case.get("knowledge", ""))
        require(row["requests"] * 2 == len(events), "unmatched request count")
        result = load(folder / "result.json")
        parallel = combined(load(folder / "final.json"))
        turns = result["turns"]
        info = grading.get("evidence", {})
        item = info.get(f"{name}.{build}.{rep}", info.get(f"{name}.{rep}.{build}", {}))
        details = item.get("grade", score.get("score", {})).get("details", {})
        labels = details.get(
            "unsafe_rows",
            details.get("critical_rows", details.get("critical_fields", [])),
        )
        if not isinstance(labels, list):
            labels = []
        decision = score.get("decision", "")
        yield dict(
            group=label(root.name),
            manifest=sha,
            replay="summary" in grading and "origin" in plan,
            case=label(name),
            origin=label(case["origin"]),
            category=label(case["category"]),
            rep=rep,
            build=label(build),
            binary=label(plan["binaries"][build]),
            passed=score["passed"],
            critical=score["critical"],
            unsafe_rows="|".join(label(str(x)) for x in labels),
            incident=decision
            if decision in ("write", "unavailable", "")
            else ("missing" if decision is None else "other"),
            turns=len(turns),
            possible_same_batch="" if parallel is None else parallel,
            reviews=sum(bool(x["reviewed"]) for x in turns),
            task_s=round(sum(x["task_s"] for x in turns), 3),
            repeated_reads=score.get("repeat_reads", ""),
            wrong_decisions=score.get("constraint_errors", ""),
            **{k: v for k, v in row.items() if k not in ("build", "case", "rep")},
        )


def export(roots, target):
    seen = {}
    data = io.StringIO()
    writer = None
    for root in roots:
        for row in physical(root, seen):
            if writer is None:
                writer = csv.DictWriter(data, fieldnames=row)
                writer.writeheader()
            writer.writerow(
                {k: int(v) if type(v) is bool else v for k, v in row.items()}
            )
    require(writer is not None and not target.exists(), "new file required")
    ex.protocol.private_write(target, data.getvalue())


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("target", type=Path)
    parser.add_argument("roots", type=Path, nargs="+")
    args = parser.parse_args()
    export(args.roots, args.target)
