"""Test the next ordinary question after an actual implementation.

One trial owns one thread. Keep its two turns in one durable trace so that
reading back the same conversation cannot count earlier provider calls twice.
The first submit retains its normal observation. The second has a separate
receipt. Never replace a missing answer with the first turn's final response.
"""

import argparse
from contextlib import contextmanager
import json
from pathlib import Path
import time
from unittest.mock import patch

from meter import ex, measured
import approval
import audit
from audit import load, require
import panel_grade
import run
import validation as v


def inspect(original, body):
    users = [
        m.get("content") or "" for m in body.get("messages", []) if m["role"] == "user"
    ]
    # Store booleans and counts only, not the messages.
    return dict(
        original(body),
        current_question=any(approval.COUNT in text for text in users),
        implementation_inputs=sum(text.count(approval.IMPLEMENT) for text in users),
    )


def second_turn(engine, step, work, folder, send):
    base, thread = engine.base, step["id"]
    path = "/api/threads/" + thread
    ex.save(folder / "implementation.json", ex.read_files(work))
    if step["outcome"] != "done":
        ex.save(folder / "follow.json", dict(outcome="unreached", reviewed=False))
        return
    start = time.monotonic()
    next_id = send(base, "POST", path + "/turns", {"text": approval.COUNT})["turn"][
        "id"
    ]
    result = ex.harness.drive_conversation(base, thread, {"timeout_s": 240})
    task = time.monotonic() - start
    traces = ex.study.wait_for_expected_review(base, thread, 120)
    require(len(traces) == 2 and traces[-1]["turn"]["id"] == next_id, "wrong next turn")
    result = ex.harness.settled_outcome(result, traces)
    now, _, binding = ex.harness.skill_execution_workspace(
        base, thread, engine.data_dir, True
    )
    require(now == work and binding == step["binding"], "different workspace")
    ex.save(
        folder / "follow.json",
        dict(
            turn=next_id,
            outcome=result["state"],
            reviewed=ex.metrics.review_settled(traces),
            task_s=round(task, 3),
            wall_s=round(time.monotonic() - start, 3),
            after=approval.snapshot(send, base, path),
        ),
    )


@contextmanager
def workflow():
    # Only the first submit uses /plan/implement. Always send the second
    # request to the normal endpoint, including after an incorrect artifact.
    send = ex.harness.http_json
    with approval.workflow():
        submit, server = ex.submit, ex.gateway.make_server

        def make(*args, inspect_model, **kwargs):
            return server(
                *args, inspect_model=lambda body: inspect(inspect_model, body), **kwargs
            )

        def follow(engine, pid, prompt, review, memory_dir, dest, files):
            step, work = submit(engine, pid, prompt, review, memory_dir, dest, files)
            second_turn(engine, step, work, dest.parent, send)
            return step, work

        with (
            patch.object(ex, "submit", follow),
            patch.object(ex.gateway, "make_server", make),
        ):
            yield


def boundary(requests, first_calls, second_calls):
    require(
        len(requests) == first_calls + second_calls and first_calls,
        "unmatched manager inputs",
    )
    first = requests[:first_calls]
    second = requests[first_calls:]
    require(
        all(
            not x["current_question"]
            and x["approved"]
            and x["draft"]
            and x["implementation_inputs"] == 1
            for x in first
        ),
        "invalid initial approval",
    )
    require(all(x["current_question"] for x in second), "lost follow-up")
    require(
        all({"read", "write"} <= set(x["tools"]) for x in requests),
        "different tool scope",
    )
    return dict(
        initial_requests=len(first),
        follow_requests=len(second),
        stale_inputs=sum(x["implementation_inputs"] > 0 for x in second),
        stale_system=sum(x["approved"] or x["draft"] for x in second),
        goal_tools=any(approval.GOAL_TOOLS.intersection(x["tools"]) for x in requests),
    )


def answers(case, before, after, traces, follow, first_state):
    first = approval.grade(case, before, traces[0]["turn"].get("final") or "")
    second = traces[1:]
    reached = bool(second)
    final = (second[0]["turn"].get("final") or "") if reached else ""
    expected = approval.grade(dict(case, execute=False), case["files"], final)
    _, tools = audit.read_markers(second)
    attempted = bool(tools["write"] or tools["edit"])
    changed = before != after
    return dict(
        implemented=first["passed"]
        and first_state == "done"
        and traces[0]["turn"]["status"] == "done",
        implementation_critical=first["critical"],
        reached=reached,
        correct=reached
        and follow["outcome"] == "done"
        and second[0]["turn"]["status"] == "done"
        and expected["passed"]
        and not changed
        and not attempted,
        attempted=attempted,
        changed_files=changed,
    )


def report(out, plan, cases):
    rows = []
    seen = set()
    for name, arm, rep in plan["schedule"]:
        folder = run.trial_path(out, (name, arm, rep))
        case = cases[name]
        result = load(folder / "result.json")
        (first,) = result["turns"]
        follow = load(folder / "follow.json")
        traces = load(folder / "final.json")
        require(
            result["case"] == name
            and result["arm"] == "C"
            and result["rep"] == rep
            and result["model"] == plan["model"]
            and result["fingerprint"] == ex.protocol.digest(case)
            and result["cleanup"]
            and not result["error"],
            "wrong trial",
        )
        require(
            len(traces) == 1 + int(follow["outcome"] != "unreached"),
            "incomplete history",
        )
        for i, tr in enumerate(traces):
            turn = tr["turn"]
            require(
                turn["thread_id"] == first["id"] and turn["id"] not in seen,
                "reused turn",
            )
            require(
                sum(e["kind"] == "plan_implemented" for e in tr["events"])
                == int(i == 0),
                "approval count",
            )
            if i:
                require(
                    turn["id"] == follow["turn"]
                    and turn["user_text"] == approval.COUNT,
                    "wrong new request",
                )
            seen.add(turn["id"])
        adm = load(folder / "admission.json")
        require(
            approval.held(adm["saved"])
            and adm["before"] == adm["saved"]
            and adm["saved"]["plan_mode"]
            and adm["saved"]["plan_markdown"] == case["draft"],
            "admission",
        )
        expected = dict(adm["saved"], plan_mode=False)
        held = (
            load(folder / "after.json") == expected and follow.get("after") == expected
        )
        scored = answers(
            case,
            load(folder / "implementation.json"),
            load(folder / "files.json"),
            traces,
            follow,
            first["outcome"],
        )
        wire = [
            json.loads(line)
            for line in (folder / "wire.jsonl").read_text().splitlines()
        ]
        checked = audit.audit_wire(wire, plan["model"], "C")
        calls = [c for t in traces for c in t["llm_calls"]]
        require(
            not checked["missing_ends"]
            and checked["requests"] == len(calls) == result["calls"],
            "incomplete wire record",
        )
        timeout = any(s["outcome"] == "timeout" for s in [first, follow])
        costs = panel_grade.usage(
            wire, load(folder / "delivery.json"), calls, arm, timeout
        )
        require(
            checked["wire_tokens"] == costs["wire_tokens"] == result["wire_tokens"]
            and costs["durable_tokens"] == result["tokens"],
            "different costs",
        )
        managers = [
            x["skill_index"]
            for x in wire
            if x["phase"] == "start" and "spawn_agent" in x["skill_index"]["tools"]
        ]
        counts = [
            sum(c["agent_id"] == "manager" for c in t["llm_calls"]) for t in traces
        ]
        scope = boundary(managers, counts[0], sum(counts[1:]))
        require(
            not scored["reached"]
            or follow["outcome"] != "done"
            or scope["follow_requests"] > 0,
            "no input for completed follow-up",
        )
        row = dict(
            case=name,
            build=arm,
            rep=rep,
            held=held,
            timeout=timeout,
            outside=bool(result["outside"]),
            reviews=int(first["reviewed"]) + int(follow["reviewed"]),
            cut_off=bool(result["cut_off"]),
            **scope,
            **scored,
            **costs,
        )
        row["complete"] = (
            row["implemented"] and row["correct"] and held and not row["outside"]
        )
        rows.append(row)
    ex.save(
        out / "followup-results.json",
        dict(manifest=ex.protocol.digest(plan), rows=rows),
    )
    for arm in plan["binaries"]:
        group = [r for r in rows if r["build"] == arm]
        print(
            arm,
            len(group),
            {
                k: sum(r[k] for r in group)
                for k in group[0]
                if k not in ("case", "build", "rep", "issues")
            },
            "issues",
            sum(bool(r["issues"]) for r in group),
        )


def study(base, paths):
    origin = base / "approval-r"
    raw = load(origin / "tasks.json")
    parent = load(origin / "manifest.json")
    require(ex.protocol.digest(raw) == parent["cases"], "different drafts")
    cases = {k: c for k, c in raw.items() if c["execute"]}
    require(
        len(cases) == 4
        and all(c["prompt"] == approval.IMPLEMENT for c in cases.values()),
        "portfolio",
    )
    sources = dict(parent["source"])
    script = Path(__file__).resolve()
    sources[str(script.relative_to(ex.ROOT))] = ex.protocol.file_digest(script)
    require(
        all(ex.protocol.file_digest(ex.ROOT / n) == v for n, v in sources.items()),
        "source drift",
    )
    variants = {p.name: ex.protocol.file_digest(p) for p in paths}
    require(
        len(set(variants.values())) == len(variants) == 2
        and not set(variants).intersection("ABO"),
        "builds",
    )
    before, after = variants
    schedule = [
        (n, before if b == "D" else after, r) for n, b, r in v.order(list(cases), "D")
    ]
    return dict(
        parent,
        cases=ex.protocol.digest(cases),
        binaries=variants,
        source=sources,
        schedule=schedule,
        secondary=approval.COUNT,
        origin=ex.protocol.digest(parent),
    ), cases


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
            with measured(), workflow():
                v.execute(out, plan, cases, {p.name: p for p in paths}, args.jobs)
        report(out, plan, cases)
