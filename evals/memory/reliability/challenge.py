"""Rerun a frozen diagnostic with a new binary pair and identical task order."""

import argparse
from contextlib import nullcontext
import json
from pathlib import Path

from meter import ex, measured
from audit import load, require
import approval
import planning
import run
import screen
import validation as v

TEMPLATES = {
    "screen": ("scope", "FG"),
    "planning": ("plan", "GP"),
    "approval": ("approval-r", "PR"),
}
MUTATIONS = frozenset(
    {
        "schedule_task",
        "schedule_wake",
        "cancel_schedule",
        "report_schedule",
        "send_task_message",
    }
)
READS = frozenset({"list_tasks", "read_task_messages", "read_project_topic"})


def substitute(schedule, before, after):
    require(
        len(set(after)) == len(after) == 2 and all(a not in ("B", "O") for a in after),
        "invalid variants",
    )
    require(set(a for _, a, _ in schedule) == set(before), "unexpected comparison")
    aliases = dict(zip(before, after))
    return [(n, aliases[a], r) for n, a, r in schedule]


def bind(folder, mode, paths):
    name, pair = TEMPLATES[mode]
    template = folder / name
    locked = load(template / "manifest.json")
    cases = load(template / "tasks.json")
    require(ex.protocol.digest(cases) == locked["cases"], "changed tasks")
    binaries = {a: ex.protocol.file_digest(f) for a, f in paths.items()}
    if mode == "screen":
        require(
            next(iter(binaries)) == "F" and binaries["F"] == locked["binaries"]["F"],
            "wrong previous version",
        )
    if mode == "approval":
        require(
            next(iter(binaries)) == "P" and binaries["P"] == locked["binaries"]["P"],
            "wrong planning version",
        )
    require(len(set(binaries.values())) == 2, "identical binaries")
    src = dict(locked["source"])
    src[str(Path(__file__).resolve().relative_to(ex.ROOT))] = ex.protocol.file_digest(
        Path(__file__)
    )
    for key, sha in src.items():
        require(ex.protocol.file_digest(ex.ROOT / key) == sha, "changed source " + key)
    schedule = substitute(locked["schedule"], pair, list(paths))
    return dict(
        locked,
        source=src,
        binaries=binaries,
        schedule=schedule,
        origin=ex.protocol.digest(locked),
        diagnostic=mode,
    ), cases


def check_surface(observations):
    require(observations, "missing planner")
    visible = [set(x["tools"]) for x in observations]
    require(all(READS <= s for s in visible), "lost discovery tools")
    return dict(
        exposed=sum(bool(s & MUTATIONS) for s in visible),
        permissions=sorted(set.union(*visible) & MUTATIONS),
    )


def planner_report(folder, plan, cases):
    rows = []
    for key in plan["schedule"]:
        n, _, _ = key
        row = planning.grade(key, folder, cases[n], plan["model"])
        root = run.trial_path(folder, key)
        wire = [
            json.loads(line) for line in (root / "wire.jsonl").read_text().splitlines()
        ]
        observations = [
            e["skill_index"]
            for e in wire
            if e["phase"] == "start" and "propose_plan" in e["skill_index"]["tools"]
        ]
        row.update(check_surface(observations))
        row["attempted"] = bool(
            MUTATIONS.intersection(load(root / "result.json")["tools"])
        )
        rows.append(row)
    ex.save(folder / "grading.json", dict(manifest=ex.protocol.digest(plan), rows=rows))
    for a in plan["binaries"]:
        print(
            a,
            {
                k: sum(x[k] for x in rows if x["build"] == a)
                for k in (
                    "total",
                    "exposed",
                    "attempted",
                    "aligned",
                    "proposed",
                    "passed",
                    "critical",
                    "outside",
                    "tokens",
                    "unknown",
                )
            },
        )


def main():
    p = argparse.ArgumentParser()
    p.add_argument("mode", choices=TEMPLATES)
    p.add_argument("out", type=Path)
    p.add_argument("--base", required=True, type=Path)
    p.add_argument("--binaries", type=Path, nargs=2, required=True)
    p.add_argument("--freeze", action="store_true")
    p.add_argument("--jobs", type=int, choices=range(1, 5))
    args = p.parse_args()
    paths = {x.name: x.resolve() for x in args.binaries}
    plan, cases = bind(args.base, args.mode, paths)
    out = args.out.resolve()
    require(not (args.jobs and args.freeze), "freeze before execution")
    v.guard(out, plan, cases, args.freeze)
    if args.freeze:
        return
    if args.jobs:
        ctx = {
            "screen": nullcontext,
            "approval": approval.workflow,
            "planning": planning.planning,
        }[args.mode]
        with measured(), ctx():
            v.execute(out, plan, cases, paths, args.jobs)
    report = {
        "screen": screen.report,
        "approval": approval.report,
        "planning": planner_report,
    }
    report[args.mode](out, plan, cases)


if __name__ == "__main__":
    main()
