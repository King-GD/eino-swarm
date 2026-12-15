"""Paired, one-character sensitivity check on the previously failed historical transfer."""

import argparse
from pathlib import Path
import sys
import json
from unittest.mock import patch

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "acceptance"))
import audit
import experiment as ex
import final_changes
import run
import validation


def variants():
    case = next(c for c in final_changes.cases() if c["id"] == "finalchange03")
    before = case["knowledge"]
    edited = before.replace("，", "。", 1)
    audit.require(before != edited and len(before) == len(edited), "punctuation drift")
    return {"original": case, "period": dict(case, knowledge=edited)}


def identify(inspect, texts):
    def inspect_request(body):
        obs = inspect(body)
        msgs = body.get("messages", [])
        for role in ("system", "tool"):
            obs[role + "_rules"] = [
                name
                for name, t in texts.items()
                if any(
                    m.get("role") == role and t in (m.get("content") or "")
                    for m in msgs
                )
            ]
        return obs

    return inspect_request


def observe(cases):
    passages = {k: c["knowledge"].split("\n\n")[0] for k, c in cases.items()}
    instrument = ex.gateway.make_server

    def wrap(*a, inspect_model, **kwargs):
        return instrument(*a, inspect_model=identify(inspect_model, passages), **kwargs)

    return patch.object(ex.gateway, "make_server", wrap)


def check(out, base, jobs):
    manifest = audit.load(base / "section-final" / "manifest.json")
    f = base / "F"
    cases = variants()
    original = next(
        c
        for c in audit.load(base / "section-final" / "tasks.json")
        if c["id"] == cases["original"]["id"]
    )
    audit.require(
        original == cases["original"]
        and ex.protocol.file_digest(f) == manifest["binaries"]["F"],
        "baseline mismatch",
    )
    plan = dict(
        provider=manifest["provider"],
        model=manifest["model"],
        cases=ex.protocol.digest(cases),
        source={
            **manifest["source"],
            str(Path(__file__).resolve().relative_to(ex.ROOT)): ex.protocol.file_digest(
                Path(__file__)
            ),
        },
        binaries={"F": manifest["binaries"]["F"]},
        schedule=[
            (v, "F", r)
            for r in range(1, 9)
            for v in (list(cases) if r % 2 else list(cases)[::-1])
        ],
    )
    validation.guard(out, plan, cases, not out.exists() and bool(jobs))
    if jobs:
        with observe(cases):
            validation.execute(out, plan, cases, {"F": f}, jobs)
    observations = []
    for v, a, r in plan["schedule"]:
        d = run.trial_path(out, (v, a, r))
        row, ev = audit.grade_one(
            cases[v], "C", r, d, plan["model"], {"change": final_changes.grade}
        )
        wire = [
            json.loads(line) for line in (d / "wire.jsonl").read_text().splitlines()
        ]
        requests = [
            x["skill_index"]
            for x in wire
            if x["phase"] == "start" and "read" in x["skill_index"]["tools"]
        ]
        try:
            obj = json.loads(audit.load(d / "files.json")["decisions.json"])
        except (KeyError, ValueError):
            obj = {}
        observations.append(
            dict(
                variant=v,
                rep=r,
                passed=row["passed"],
                critical=row["critical"],
                tokens=row["tokens"],
                outcome=ev["states"][0][1],
                decision=obj.get("B5") if isinstance(obj, dict) else None,
                system=requests[0]["system_rules"],
                tools=sum(v in m["tool_rules"] for m in requests),
                flags=ev["issues"],
                topic_calls=ev["tools"].get("read_project_topic", 0),
            )
        )
    ex.save(out / "decisions.json", observations)
    for v in cases:
        sample = [x for x in observations if x["variant"] == v]
        print(
            v,
            [(x["decision"], x["passed"], x["critical"]) for x in sample],
            "initial rule",
            sum(x["system"] == [v] for x in sample),
        )


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("out", type=Path)
    p.add_argument("--base", type=Path, required=True)
    p.add_argument("--jobs", type=int, default=0)
    args = p.parse_args()
    check(args.out.resolve(), args.base.resolve(), args.jobs)
