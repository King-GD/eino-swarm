"""Two-arm comparison for the final partial-context candidate. See EXCERPTS.md."""

import argparse
from collections import Counter
from concurrent.futures import FIRST_COMPLETED, ThreadPoolExecutor, wait
import json
from pathlib import Path
import random

from audit import grade_one, load, require
import experiment as ex
import replicate
import run
import statistics_pair as stats


SCREEN = (
    "holdmulti04",
    "holdcont05",
    "change02",
    "holdmulti01",
    "plain03",
    "holdfix03",
)


def order(names, base):
    rng = random.Random(121407)
    result = []
    for rep in (1, 2, 3):
        tasks = list(enumerate(names))
        rng.shuffle(tasks)
        for i, name in tasks:
            for arm in (base, "E") if (i + rep) % 2 else ("E", base):
                result.append((name, arm, rep))
    return result


def matched(schedule, issues):
    pairs = {(n, r) for n, a, r in schedule if issues.get(f"{n}.{a}.{r}")}
    return [entry for entry in schedule if (entry[0], entry[2]) in pairs]


def admit(rows):
    require(
        Counter((x["case"], x["build"], x["rep"]) for x in rows)
        == Counter(order(SCREEN, "D")),
        "incomplete screen",
    )
    e = [x for x in rows if x["build"] == "E"]
    return (
        not any(x["critical"] for x in e)
        and any(
            x["case"] == "holdmulti04" and x["passed"] and x["retrieved"] for x in e
        )
        and sum(x["passed"] for x in e)
        >= sum(x["passed"] for x in rows if x["build"] == "D")
    )


def summarize(rows):
    matrix = {}
    for row in rows:
        cell = matrix.setdefault(row["case"], {})
        key = row["arm"], row["rep"]
        require(key not in cell, "duplicate measurement")
        cell[key] = row
    for cell in matrix.values():
        require(
            set(cell) == {(a, r) for a in "BC" for r in stats.REPS},
            "missing measurement",
        )
        require(len({x["category"] for x in cell.values()}) == 1, "category drift")
    require({x["category"] for x in rows} == stats.PRIMARY, "missing category")

    def by_arm(group):
        return {a: stats._arm([x for x in group if x["arm"] == a]) for a in "BC"}

    arms = by_arm(rows)
    categories = {
        k: by_arm([x for x in rows if x["category"] == k])
        for k in sorted(stats.PRIMARY)
    }
    b, c = arms.values()
    paired = stats._paired(matrix, sorted(matrix))
    neutral = categories["neutral"]
    checks = dict(
        gain_at_least_5pp=100 * (c["passed"] - b["passed"]) >= 5 * b["n"],
        positive_lower_bound=paired["ci95_pp"][0] > 0,
        no_new_critical=not paired["rep_counts"]["new_critical"],
        neutral_no_regression=neutral["C"]["passed"] >= neutral["B"]["passed"],
        token_budget=10 * c["tokens"] <= 11 * b["tokens"],
    )
    return dict(
        arms=arms,
        categories=categories,
        paired=paired,
        token_ratio_C_B=c["tokens"] / b["tokens"],
        gates={**checks, "primary_met": all(checks.values())},
        secondary={
            k: stats._reduction(b[k], c[k], threshold)
            for k, threshold in (("repeat_reads", 20), ("constraint_errors", 30))
        },
    )


def final_inputs():
    import final_changes
    import final_projects
    import final_repairs

    return [*final_repairs.cases(), *final_changes.cases(), *final_projects.cases()]


def inputs(parent, screen):
    original, primary = replicate.validate_source(parent / "main")
    reserve, other = replicate.validate_source(parent / "reserve")
    require(reserve["model"] == original["model"], "model mismatch")
    if screen:
        by_id = {c["id"]: c for c in primary + other}
        cases = [by_id[k] for k in SCREEN]
    else:
        cases = final_inputs()
        run.validate(cases + [c for c in primary if c["category"] == "longitudinal"])
        require(
            len({c["origin"] for c in cases + primary + other}) == 93,
            "overlapping sources",
        )
        for c in cases:
            if c["category"] in ("continuation", "multi"):
                require(
                    isinstance(json.loads(c["files"]["input.json"]), (list, dict)),
                    "invalid records",
                )
    binaries = {"B": parent / "A", "D": parent / "D", "E": parent / "E"}
    paths = {a: binaries[a] for a in ("DE" if screen else "BE")}
    require(
        ex.protocol.file_digest(binaries["B"]) == original["binaries"]["B"]
        and ex.protocol.file_digest(binaries["D"]) == reserve["binaries"]["C"],
        "wrong baseline",
    )
    files = ["validation.py", "EXCERPTS.md"]
    if not screen:
        files.extend(["final_changes.py", "final_repairs.py", "final_projects.py"])
    code = {
        **replicate.reserve_sources(),
        **{
            str((ex.HERE / path).relative_to(ex.ROOT)): ex.protocol.file_digest(
                ex.HERE / path
            )
            for path in files
        },
    }
    plan = dict(
        model=original["model"],
        provider=original["provider"],
        source=code,
        cases=ex.protocol.digest(cases),
        binaries={a: ex.protocol.file_digest(p) for a, p in paths.items()},
        schedule=order([c["id"] for c in cases], "D" if screen else "B"),
    )
    return plan, cases, paths


def guard(out, plan, cases, create):
    if create:
        out.mkdir(mode=0o700)
        ex.save(out / "manifest.json", plan)
        ex.save(out / "tasks.json", cases)
        for name in plan["source"]:
            ex.protocol.private_write(
                out / "sources" / name, (ex.ROOT / name).read_bytes()
            )
    require(
        ex.protocol.digest(load(out / "manifest.json")) == ex.protocol.digest(plan),
        "manifest drift",
    )
    require(
        ex.protocol.digest(load(out / "tasks.json")) == plan["cases"], "input drift"
    )
    for path, digest in plan["source"].items():
        require(
            ex.protocol.file_digest(out / "sources" / path) == digest,
            "frozen source changed",
        )
    print(out.name, len(plan["schedule"]), ex.protocol.digest(plan), flush=True)


def execute(out, plan, cases, paths, jobs):
    provider = ex.metrics.extract_provider(
        ex.harness.DEFAULT_CONFIG.read_text(), plan["provider"]
    )
    require(provider["model"] == plan["model"], "model changed")

    def run_one(key):
        n, a, r = key
        dest = run.trial_path(out, key)
        if dest.exists():
            item = load(dest / "result.json")
        else:
            item = ex.measure(
                cases[n], "B" if a == "B" else "C", r, paths[a], provider, dest
            )
        require(item["cleanup"] and not item["error"], "inspect " + str(key))
        print(*key, item["tokens"], item["elapsed"], flush=True)

    with ThreadPoolExecutor(max_workers=jobs) as pool:
        todo = iter(plan["schedule"])
        active = set()
        while True:
            while len(active) < jobs and (key := next(todo, None)):
                active.add(pool.submit(run_one, key))
            if not active:
                return
            done, active = wait(active, return_when=FIRST_COMPLETED)
            for f in done:
                f.result()


def topic_evidence(case, dest):
    if case["id"] != "holdmulti04":
        return False
    paragraph = case["knowledge"].split("\n\n")[3]
    calls = set()
    for event in load(dest / "final.json")[0]["events"]:
        if event["agent_id"] != "manager":
            continue
        if event["kind"] == "tool_call":
            name, _ = ex.metrics.parse_tool_call(event["text"])
            if name in {"write", "edit"}:
                return False
            if name == "read_project_topic":
                calls.add(event["tool_call_id"])
        if event["kind"] == "tool_result" and event["tool_call_id"] in calls:
            try:
                body = json.loads(event["text"])
            except ValueError:
                continue
            if any(
                x["source"] == "KNOWLEDGE.md" and paragraph in x["text"]
                for x in body.get("items", [])
            ):
                return True
    return False


def score(out, plan, cases, screen, replacement):
    if not screen:
        import final_changes
        import final_projects
        import final_repairs
    rows, reports, seen = [], {}, set()
    chosen = (
        set(map(tuple, load(replacement / "manifest.json")["schedule"]))
        if replacement
        else set()
    )
    for key in plan["schedule"]:
        n, a, r = key
        case = cases[n]
        dest = run.trial_path(replacement if key in chosen else out, key)
        if screen:
            module = {
                "holdfix03": replicate.reserve_repairs,
                "change02": run.changes,
                "plain03": run.projects,
            }.get(n, replicate.reserve_projects)
        else:
            module = {"repair": final_repairs, "change": final_changes}.get(
                case["category"], final_projects
            )
        row, item = grade_one(
            case,
            "B" if a == "B" else "C",
            r,
            dest,
            plan["model"],
            {case["category"]: module.grade},
        )
        require(not seen.intersection(item["turns"]), "duplicate conversation")
        seen.update(item["turns"])
        stats._check_row(row)
        rows.append(dict(row, build=a, retrieved=topic_evidence(case, dest)))
        reports[f"{n}.{a}.{r}"] = item
    summary = dict(
        manifest=ex.protocol.digest(plan),
        replaced=sorted(chosen),
        runs=len(rows),
        sessions=len(seen),
        issues={k: v["issues"] for k, v in reports.items() if v["issues"]},
    )
    if screen:
        summary["admit"] = admit(rows)
    else:
        summary["primary"] = summarize(rows)
        summary["integrity_adjusted_gate"] = (
            None if summary["issues"] else summary["primary"]["gates"]["primary_met"]
        )
    ex.save(
        (replacement or out) / "grading.json",
        dict(summary=summary, rows=rows, evidence=reports),
    )
    print(
        "audited",
        len(rows),
        "flagged",
        len(summary["issues"]),
        "admit",
        summary.get("admit"),
        flush=True,
    )


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("directory", type=Path)
    parser.add_argument("--screen", action="store_true")
    parser.add_argument("--freeze", action="store_true")
    parser.add_argument("--replacement", type=Path)
    parser.add_argument("--jobs", type=int, default=0)
    args = parser.parse_args()
    out = args.directory.resolve()
    plan, cases, paths = inputs(out.parent, args.screen)
    guard(out, plan, cases, args.freeze)
    if args.freeze:
        return
    by_id = {c["id"]: c for c in cases}
    schedule = plan
    if args.replacement:
        require(not args.screen, "the screen never retries")
        flags = load(out / "grading.json")["summary"]
        require(flags["manifest"] == ex.protocol.digest(plan), "wrong panel")
        schedule = dict(
            plan,
            schedule=matched(plan["schedule"], flags["issues"]),
            origin=flags["manifest"],
        )
        guard(args.replacement, schedule, cases, not args.replacement.exists())
    if args.jobs:
        if not args.screen:
            check = load(out.parent / "context-screen" / "grading.json")["summary"]
            require(
                check["admit"]
                and load(out.parent / "context-screen" / "manifest.json")["binaries"][
                    "E"
                ]
                == plan["binaries"]["E"],
                "unqualified candidate",
            )
        execute(args.replacement or out, schedule, by_id, paths, args.jobs)
    score(out, plan, by_id, args.screen, args.replacement)


if __name__ == "__main__":
    main()
