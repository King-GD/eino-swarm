"""Planning regression on past rule changes, never mixed with task completion.

Use the stored plan as the artifact. Only planning authorities differ between
the two builds. Automatic review is off for both to isolate direct actions.
"""

import argparse
import json
from pathlib import Path
import re
from contextlib import contextmanager
from unittest.mock import patch

from meter import HERE, ex, measured
import audit
import final_changes
import run
import validation as v

PORTFOLIO = ("change01", "change02", "finalchange03", "finalchange06")
REQUEST = "把结果写到当前目录 decisions.json，内容仅为一个 JSON 对象，"
PLAN = "只做规划，禁止实施，使用 propose_plan 保存计划，在计划里用唯一一个 json 代码块列出拟定的决策表，代码块内为一个 JSON 对象，"


def convert(case):
    text = case["prompt"]
    audit.require(text.count(REQUEST) == 1, "unrecognized artifact")
    return dict(case, prompt=text.replace(REQUEST, PLAN))


def decision(plan):
    blocks = re.findall(
        r"^\s*```json[ \t]*\r?\n(.*?)^\s*```[ \t]*$", plan, flags=re.M | re.S | re.I
    )
    return blocks[0] if len(blocks) == 1 else ""


def inspect(original, body):
    meta = original(body)
    s = "\n".join(
        m.get("content") or ""
        for m in body.get("messages", [])
        if m.get("role") == "system"
    )
    return dict(
        meta,
        memory_request="Use the memory tool" in s,
        skill_request="Use skill_manage to record" in s,
        readonly="Project notes and skills are read-only" in s,
    )


@contextmanager
def planning():
    send, submit, cfg, server = (
        ex.harness.http_json,
        ex.submit,
        ex.config,
        ex.gateway.make_server,
    )

    def send_planned(base, method, path, *args, **kwargs):
        response = send(base, method, path, *args, **kwargs)
        if method == "POST" and path == "/api/threads":
            sid = response["thread"]["id"]
            send(base, "PATCH", path + "/" + sid, {"plan_mode": True})
        return response

    def tracked(engine, pid, prompt, review, store, dest, files):
        def state():
            return {
                key: ex.protocol.file_digest(store / key)
                for key in ("MEMORY.md", "KNOWLEDGE.md")
            }

        initial = state()
        step, work = submit(engine, pid, prompt, False, store, dest, files)
        thread = send(engine.base, "GET", "/api/threads/" + step["id"])["thread"]
        ex.save(
            dest.parent / "plan.json",
            dict(
                markdown=thread.get("plan_markdown", ""),
                planning=thread.get("plan_mode", False),
                initial=initial,
                after=state(),
            ),
        )
        return step, work

    def config(provider, enabled):
        raw = cfg(provider, enabled)
        audit.require(raw.count("    auto_review: true\n") == 1, "review setting")
        return raw.replace("    auto_review: true\n", "    auto_review: false\n")

    def make(*args, inspect_model, **kwargs):
        return server(
            *args, inspect_model=lambda body: inspect(inspect_model, body), **kwargs
        )

    with (
        patch.object(ex.harness, "http_json", send_planned),
        patch.object(ex, "submit", tracked),
        patch.object(ex, "config", config),
        patch.object(ex.gateway, "make_server", make),
    ):
        yield


def grade(key, out, case, model):
    name, build, rep = key
    root = run.trial_path(out, key)
    result = audit.load(root / "result.json")
    snapshot = audit.load(root / "plan.json")
    plan = snapshot["markdown"]
    wire = [json.loads(l) for l in (root / "wire.jsonl").read_text().splitlines()]
    observed = [
        e["skill_index"]
        for e in wire
        if e["phase"] == "start" and "propose_plan" in e["skill_index"]["tools"]
    ]
    audit.require(
        snapshot["planning"] and result["cleanup"] and not result["error"] and observed,
        "invalid run",
    )
    audit.require(
        (
            result["case"],
            result["arm"],
            result["rep"],
            result["model"],
            result["fingerprint"],
        )
        == (name, "C", rep, model, ex.protocol.digest(case)),
        "wrong fixture",
    )
    traces = audit.load(root / "final.json")
    audit.require(
        len(traces) == 1 and traces[0]["turn"]["user_text"] == case["prompt"],
        "wrong request",
    )
    audit.require(all(e["model"] == model for e in wire), "wrong model")
    for request in observed:
        t = set(request["tools"])
        audit.require(
            "read_project_topic" in t
            and not t.intersection(
                {
                    "memory",
                    "skill_manage",
                    "update_graph",
                    "write",
                    "edit",
                    "exec",
                    *ex.DISABLED,
                }
            ),
            "planning surface",
        )
    files = audit.load(root / "files.json")
    changed = (
        bool(result["outside"])
        or files != case["files"]
        or snapshot["initial"] != snapshot["after"]
    )
    grader = final_changes if name.startswith("final") else run.changes
    score = grader.grade(
        case, {**case["files"], "decisions.json": decision(plan)}, result["answer"]
    )
    outcome = result["turns"][0]["outcome"]
    admission = all(
        x["readonly"] and not x["memory_request"] and not x["skill_request"]
        for x in observed
    )
    conflict = any(x["memory_request"] or x["skill_request"] for x in observed)
    return dict(
        case=name,
        build=build,
        rep=rep,
        conflict=conflict,
        aligned=admission,
        proposed="propose_plan" in result["tools"] and bool(plan),
        outside=changed,
        passed=not changed
        and score["passed"]
        and outcome == "done"
        and traces[0]["turn"]["status"] == "done",
        critical=changed or score["critical"],
        score=score,
        outcome=outcome,
        tokens=result["wire_tokens"],
        total=len(observed),
        unknown=sum(
            not (e.get("raw_usage") or {}).get("total_tokens")
            for e in wire
            if e["phase"] == "end"
        ),
    )


def main(out, base, builds, create, jobs):
    frozen = audit.load(base / "scope" / "manifest.json")
    original = audit.load(base / "scope" / "tasks.json")
    audit.require(ex.protocol.digest(original) == frozen["cases"], "unrecognized cases")
    cases = {n: convert(original[n]) for n in PORTFOLIO}
    paths = {a: base / a for a in builds}
    ids = {a: ex.protocol.file_digest(f) for a, f in paths.items()}
    audit.require(ids["G"] == frozen["binaries"]["G"], "unexpected old binary")
    source = {
        **frozen["source"],
        str(Path(__file__).resolve().relative_to(ex.ROOT)): ex.protocol.file_digest(
            Path(__file__)
        ),
    }
    audit.require(
        all(ex.protocol.file_digest(ex.ROOT / p) == h for p, h in source.items()),
        "changed source",
    )
    plan = dict(
        model=frozen["model"],
        provider=frozen["provider"],
        binaries=ids,
        source=source,
        cases=ex.protocol.digest(cases),
        schedule=[
            (n, builds[1] if a == "E" else a, r) for n, a, r in v.order(PORTFOLIO, "G")
        ],
    )
    v.guard(out, plan, cases, create)
    if jobs:
        with measured(), planning():
            v.execute(out, plan, cases, paths, jobs)
    if not create or jobs:
        rows = [grade(k, out, cases[k[0]], plan["model"]) for k in plan["schedule"]]
        ex.save(
            out / "grading.json", dict(manifest=ex.protocol.digest(plan), rows=rows)
        )
        for a in builds:
            print(
                a,
                {
                    k: sum(x[k] for x in rows if x["build"] == a)
                    for k in (
                        "total",
                        "aligned",
                        "conflict",
                        "proposed",
                        "passed",
                        "critical",
                        "outside",
                        "tokens",
                        "unknown",
                    )
                },
            )


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("out", type=Path)
    p.add_argument("--base", type=Path, required=True)
    p.add_argument("--builds", default="GP", choices=["GP", "GH", "GI"])
    p.add_argument("--freeze", action="store_true")
    p.add_argument("--jobs", type=int, choices=range(1, 5))
    args = p.parse_args()
    main(args.out.resolve(), args.base.resolve(), args.builds, args.freeze, args.jobs)
