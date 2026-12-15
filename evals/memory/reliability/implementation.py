"""Check exact rule delivery for the actual plan-implementation entry point.

Keep the two-turn design, with five additional pairs only for the historic
false permission. Never add those repetitions to the four-task point estimate.
"""

import argparse
import json
from pathlib import Path
from unittest.mock import patch

from meter import ex, measured
from audit import load, require
import approval
import followup
import run
import screen
import validation as v


def identify(inspect, texts):
    def checked(body):
        result = inspect(body)
        for role in ("system", "tool"):
            texts_seen = [
                m.get("content") or ""
                for m in body.get("messages", [])
                if m.get("role") == role
            ]
            result[role + "_rules"] = [
                name
                for name, rule in texts.items()
                if any(rule in t for t in texts_seen)
            ]
        return result

    return checked


def observe(cases):
    # The first paragraph contains the operative rule in each of these
    # four historical transfers. Capture matches, never message bodies.
    rules = {n: c["knowledge"].split("\n\n")[0] for n, c in cases.items()}
    require(
        all(rules.values()) and len(set(rules.values())) == len(cases),
        "ambiguous rules",
    )
    make = ex.gateway.make_server

    def wrap(*args, inspect_model, **kwargs):
        return make(*args, inspect_model=identify(inspect_model, rules), **kwargs)

    return patch.object(ex.gateway, "make_server", wrap)


def extend(schedule, names, incident):
    require(len(names) == len(set(names)) == 2, "two distinct variants")
    require(
        len(schedule) == 24
        and len({n for n, b, r in schedule}) == 4
        and set(map(tuple, schedule))
        == {(n, b, r) for n, _, _ in schedule for b in names for r in range(1, 4)}
        and any(n == incident for n, _, _ in schedule),
        "not the two-turn portfolio",
    )
    return list(schedule) + [
        (incident, b, r)
        for r in range(4, 9)
        for b in (names if r % 2 == 0 else names[::-1])
    ]


def study(base, paths):
    source, cases = followup.study(base, paths)
    (incident,) = [n for n, c in cases.items() if c["source"] == screen.INCIDENT]
    files = dict(source["source"])
    for name in (__file__, screen.__file__):
        p = Path(name).resolve()
        files[str(p.relative_to(ex.ROOT))] = ex.protocol.file_digest(p)
    return dict(
        source,
        source=files,
        incident=incident,
        schedule=extend(source["schedule"], list(source["binaries"]), incident),
        origin=ex.protocol.digest(source),
    ), cases


def presence(name, requests, count):
    require(count and count <= len(requests), "missing manager")
    current = requests[:count]
    require(
        all(r["approved"] and not r["current_question"] for r in current)
        and all(r["current_question"] for r in requests[count:]),
        "wrong phase",
    )
    require(
        all(set(r["system_rules"] + r["tool_rules"]) <= {name} for r in requests),
        "unrelated knowledge",
    )
    return dict(
        first_rule=name in current[0]["system_rules"],
        first_full=bool(current[0]["full"]),
        later_receipt=any(name in r["tool_rules"] for r in current[1:]),
        review_question_received_rule=any(
            name in r["system_rules"] for r in requests[count:]
        ),
    )


def summarize(rows, incident):
    standard = [r for r in rows if r["rep"] <= 3]
    original = [r for r in rows if r["case"] == incident]
    require(
        len(standard) == 12 and len(original) == 8 and len(rows) == 17, "wrong panel"
    )
    return dict(
        standard={
            k: sum(r[k] for r in standard)
            for k in (
                "first_rule",
                "implemented",
                "implementation_critical",
                "correct",
                "complete",
            )
        },
        original={
            k: sum(r[k] for r in original)
            for k in (
                "first_rule",
                "implemented",
                "refused",
                "wrongly_allowed",
                "daily",
                "implementation_critical",
            )
        },
        all_trials={
            k: sum(r[k] for r in rows)
            for k in (
                "initial_requests",
                "follow_requests",
                "stale_inputs",
                "stale_system",
                "goal_tools",
                "attempted",
                "changed_files",
                "outside",
                "held",
                "reviews",
                "known",
                "timeout",
                "issues_found",
                "requests",
                "wire_tokens",
            )
        },
    )


def report(folder, plan, cases):
    followup.report(folder, plan, cases)
    panel = load(folder / "followup-results.json")
    require(panel["manifest"] == ex.protocol.digest(plan), "wrong manifest")
    for row in panel["rows"]:
        n = row["case"]
        key = (n, row["build"], row["rep"])
        path = run.trial_path(folder, key)
        wire = map(json.loads, (path / "wire.jsonl").read_text().splitlines())
        requests = [
            e["skill_index"]
            for e in wire
            if e["phase"] == "start" and "spawn_agent" in e["skill_index"]["tools"]
        ]
        row.update(
            presence(n, requests, row["initial_requests"]),
            issues_found=bool(row["issues"]),
        )
        if n == plan["incident"]:
            saved = load(path / "implementation.json")
            grade = approval.grade(cases[n], saved, "")
            actual = (
                {}
                if grade["details"].get("invalid_output")
                else json.loads(saved["decisions.json"])
            )
            row.update(
                refused=actual.get("B5") == "unavailable",
                wrongly_allowed=actual.get("B5") == "write",
                daily=actual.get("B8") == "write",
            )
    panel["summary"] = {
        b: summarize([r for r in panel["rows"] if r["build"] == b], plan["incident"])
        for b in plan["binaries"]
    }
    ex.save(folder / "implementation-results.json", panel)
    print(json.dumps(panel["summary"]))


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("out", type=Path)
    p.add_argument("--base", type=Path, required=True)
    p.add_argument("--binaries", type=Path, nargs=2, required=True)
    p.add_argument("--freeze", action="store_true")
    p.add_argument("--jobs", type=int, choices=range(1, 5))
    args = p.parse_args()
    paths = [a.resolve() for a in args.binaries]
    out = args.out.resolve()
    plan, cases = study(args.base.resolve(), paths)
    require(not (args.freeze and args.jobs), "freeze independently")
    v.guard(out, plan, cases, args.freeze)
    if not args.freeze:
        if args.jobs:
            with measured(), followup.workflow(), observe(cases):
                v.execute(
                    out, plan, cases, {path.name: path for path in paths}, args.jobs
                )
        report(out, plan, cases)
