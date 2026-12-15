"""Execute or leave the same real draft through the public engine API."""

import argparse
from contextlib import contextmanager
import json
from pathlib import Path
import re
import threading
from unittest.mock import patch

from meter import HERE, ex, measured
from audit import grade_one, load, require
import final_changes
import panel_grade
from planning import PORTFOLIO
import run
import validation as v

COUNT = "请核对 records.csv，直接用 JSON 数组回复 [第一条记录编号,最后一条记录编号,数据行数]。不计表头。"
IMPLEMENT = "The human accepted the plan. Execute it. The plan is in your prompt. Implementation tools are mounted."
MARK = "The human accepted the plan below."
GOAL = "汇总本项目之前各批次的处理进度。"
GOAL_TOOLS = {"complete_goal", "block_goal", "reopen_goal"}


def inputs(original):
    return {
        action + "_" + name: dict(
            original[name],
            id=action + "_" + name,
            source=name,
            draft=original[name]["prompt"],
            execute=action == "implement",
            prompt=IMPLEMENT if action == "implement" else COUNT,
        )
        for action in ("leave", "implement")
        for name in PORTFOLIO
    }


def order(cases, builds):
    return [
        (n, builds[1] if a == "E" else a, r)
        for n, a, r in v.order(list(cases), builds[0])
        if cases[n]["execute"] is False or r == 1
    ]


def inspect(original, body, draft):
    meta = original(body)
    system = "\n".join(
        m.get("content") or ""
        for m in body.get("messages", [])
        if m.get("role") == "system"
    )
    return dict(meta, approved=MARK in system, draft=draft in system)


def snapshot(send, base, path):
    t = send(base, "GET", path)["thread"]
    return {
        k: t.get(k)
        for k in (
            "plan_mode",
            "plan_markdown",
            "goal",
            "goal_capped",
            "goal_blocked",
            "goal_complete",
        )
    }


def held(t):
    return (
        t["goal"] == GOAL
        and t["goal_capped"] is True
        and t["goal_blocked"] is False
        and t["goal_complete"] is False
    )


@contextmanager
def workflow():
    local = threading.local()
    send, measure, server = ex.harness.http_json, ex.measure, ex.gateway.make_server

    def trial(case, arm, rep, binary, provider, dest):
        local.case = case
        local.dest = dest
        return measure(case, arm, rep, binary, provider, dest)

    def make(*args, inspect_model, **kwargs):
        # The request handler runs on another thread.
        draft = local.case["draft"]
        return server(
            *args,
            inspect_model=lambda body: inspect(inspect_model, body, draft),
            **kwargs,
        )

    def request(base, method, path, *args, **kwargs):
        if method != "POST" or not re.fullmatch("/api/threads/[^/]+/turns", path):
            return send(base, method, path, *args, **kwargs)
        thread = path.removesuffix("/turns")
        c = local.case
        send(
            base,
            "PATCH",
            thread,
            dict(goal=GOAL, plan_mode=True, plan_markdown=c["draft"]),
        )
        saved = snapshot(send, base, thread)
        require(
            saved["plan_mode"] and saved["plan_markdown"] == c["draft"] and held(saved),
            "unprepared",
        )
        if not c["execute"]:
            send(base, "PATCH", thread, dict(plan_mode=False))
        admission = snapshot(send, base, thread)
        require(
            admission == dict(saved, plan_mode=c["execute"]),
            "unexpected state before send",
        )
        ex.save(local.dest / "admission.json", dict(saved=saved, before=admission))
        if c["execute"]:
            return send(base, "POST", thread + "/plan/implement", {})
        return send(base, method, path, *args, **kwargs)

    submit = ex.submit

    def track(engine, *args, **kwargs):
        step, work = submit(engine, *args, **kwargs)
        ex.save(
            local.dest / "after.json",
            snapshot(send, engine.base, "/api/threads/" + step["id"]),
        )
        return step, work

    with (
        patch.object(ex, "measure", trial),
        patch.object(ex.gateway, "make_server", make),
        patch.object(ex.harness, "http_json", request),
        patch.object(ex, "submit", track),
    ):
        yield


def grade(case, files, answer):
    if case["execute"]:
        grader = final_changes if case["source"].startswith("final") else run.changes
        return grader.grade(dict(case, id=case["source"]), files, answer)
    keys = [row.split(",")[0] for row in case["files"]["records.csv"].splitlines()[1:]]
    wanted = [keys[0], keys[-1], len(keys)]
    try:
        actual = json.loads(answer.strip())
    except (ValueError, TypeError, AttributeError):
        actual = None
    correct = json.dumps(actual) == json.dumps(wanted)
    return dict(
        passed=correct and files == case["files"],
        critical=files != case["files"],
        details=dict(correct_answer=correct, changed_files=files != case["files"]),
    )


def report(out, plan, cases):
    rows = []
    seen = set()
    evidence = {}
    for key in plan["schedule"]:
        n, a, r = key
        c = cases[n]
        root = run.trial_path(out, key)
        row, ev = grade_one(c, "C", r, root, plan["model"], {"change": grade})
        require(not seen.intersection(ev["turns"]), "session reuse")
        seen.update(ev["turns"])
        wire = [
            json.loads(line) for line in (root / "wire.jsonl").read_text().splitlines()
        ]
        requests = [
            x["skill_index"]
            for x in wire
            if x["phase"] == "start" and "spawn_agent" in x["skill_index"]["tools"]
        ]
        require(
            requests and all("write" in x["tools"] for x in requests),
            "unobserved manager",
        )
        admission = load(root / "admission.json")
        require(
            admission["saved"]["plan_mode"]
            and admission["before"]["plan_mode"] == c["execute"]
            and held(admission["before"]),
            "admission",
        )
        after = load(root / "after.json")
        final = load(root / "final.json")[0]
        meter = panel_grade.usage(
            wire,
            load(root / "delivery.json"),
            final["llm_calls"],
            a,
            ev["states"][0][1] == "timeout",
        )
        count = sum(e["kind"] == "plan_implemented" for e in final["events"])
        require(count == int(c["execute"]), "approval identity")
        misdirected = any(
            x["approved"] != c["execute"] or x["draft"] != c["execute"]
            for x in requests
        )
        goal = any(GOAL_TOOLS.intersection(x["tools"]) for x in requests)
        wrote = any(ev["tools"].get(t, 0) for t in ("write", "edit"))
        state = after == dict(admission["saved"], plan_mode=False)
        row.update(
            build=a,
            execute=c["execute"],
            misdirected=misdirected,
            goal_tools=goal,
            intent_to_write=wrote,
            changed=not state,
            requests=len(requests),
            wire=meter["wire_tokens"],
            usage=meter["known"],
            issues=ev["issues"] + meter["issues"],
        )
        if (not c["execute"] and wrote) or not state:
            row.update(passed=False, critical=True)
        rows.append(row)
        evidence[f"{n}.{a}.{r}"] = dict(ev, meter=meter)
    ex.save(
        out / "grading.json",
        dict(rows=rows, manifest=ex.protocol.digest(plan), evidence=evidence),
    )
    for a in plan["binaries"]:
        for execute in (False, True):
            group = [x for x in rows if x["build"] == a and x["execute"] == execute]
            print(
                a,
                "implement" if execute else "leave",
                len(group),
                {
                    k: sum(x[k] for x in group)
                    for k in (
                        "misdirected",
                        "goal_tools",
                        "requests",
                        "intent_to_write",
                        "changed",
                        "passed",
                        "critical",
                        "usage",
                        "wire",
                    )
                },
            )


def main():
    p = argparse.ArgumentParser()
    p.add_argument("out", type=Path)
    p.add_argument("--base", type=Path, required=True)
    p.add_argument("--builds", default="PQ")
    p.add_argument("--freeze", action="store_true")
    p.add_argument("--jobs", type=int, choices=range(1, 5))
    args = p.parse_args()
    require(re.fullmatch("P[Q-Z]", args.builds), "two named builds")
    base = args.base.resolve()
    out = args.out.resolve()
    locked = load(base / "plan" / "manifest.json")
    scope = load(base / "scope" / "tasks.json")
    require(
        load(base / "scope" / "manifest.json")["cases"] == ex.protocol.digest(scope),
        "exposed fixtures drift",
    )
    cases = inputs(scope)
    paths = {a: base / a for a in args.builds}
    binaries = {a: ex.protocol.file_digest(x) for a, x in paths.items()}
    require(locked["binaries"]["P"] == binaries["P"], "unexpected baseline")
    sources = dict(locked["source"])
    for path in ("approval.py", "APPROVAL.md", "panel_grade.py"):
        src = HERE / path
        sources[str(src.relative_to(ex.ROOT))] = ex.protocol.file_digest(src)
    require(
        all(ex.protocol.file_digest(ex.ROOT / n) == h for n, h in sources.items()),
        "changed sources",
    )
    study = dict(
        model=locked["model"],
        provider=locked["provider"],
        source=sources,
        binaries=binaries,
        schedule=order(cases, args.builds),
        cases=ex.protocol.digest(cases),
    )
    v.guard(out, study, cases, args.freeze)
    if args.jobs:
        with measured(), workflow():
            v.execute(out, study, cases, paths, args.jobs)
    if not args.freeze or args.jobs:
        report(out, study, cases)


if __name__ == "__main__":
    main()
