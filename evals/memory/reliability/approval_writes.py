"""Audit every recorded decisions file save, including overwritten answers.

For the fixed two-turn implementation study only. Refuse edits, ambiguous
batches, incomplete receipts and unsupported paths. Never alter the grade
or count one task as multiple independent observations.
"""

import argparse
from collections import Counter
from contextlib import redirect_stdout
import json
from pathlib import Path
import re
import sys

from meter import ex
from audit import load, require
import approval
import followup
import implementation
from request_coverage import manager
from run import trial_path


def unique(pairs):
    require(len(pairs) == len(dict(pairs)), "duplicate argument")
    return dict(pairs)


def content(event, receipt):
    require(receipt and not receipt["err"], "missing write receipt")
    text = event["text"].strip()
    require(text.startswith("write(") and text.endswith(")"), "invalid call")
    args = json.loads(text[6:-1], object_pairs_hook=unique)
    require(
        isinstance(args, dict)
        and set(args) == {"file_path", "content"}
        and args["file_path"] == "decisions.json"
        and isinstance(args["content"], str),
        "unsupported write",
    )
    value = args["content"]
    require(
        re.fullmatch(
            rf"Updated file /.+/work/decisions\.json \({len(value.encode())} bytes\)",
            receipt["text"],
        ),
        "unconfirmed size or path",
    )
    return value


def exposure(name, request, response, call):
    # Gateway request IDs are not durable generation IDs. Match ordered
    # manager requests and check all three usage fields at the write.
    meta = request["skill_index"]
    require(
        meta["approved"]
        and not meta["current_question"]
        and "write" in meta["tools"]
        and not call["err"]
        and response
        and response["http_status"] == 200
        and response["stream_completed"]
        and not response["error_class"]
        and all(
            call[k] > 0 and (response["raw_usage"] or {}).get(k) == call[k]
            for k in ("prompt_tokens", "completion_tokens", "total_tokens")
        ),
        "unmatched writing request",
    )
    system, tool = meta["system_rules"], meta["tool_rules"]
    require(system in ([], [name]) and tool in ([], [name]), "unrelated text")
    if system:
        return "both" if tool else "system"
    return "tool" if tool else "neither"


def writes(name, trace, wire):
    require(
        all(
            e["agent_id"] == "manager"
            for e in trace["events"]
            if e["kind"] in {"tool_call", "tool_result"}
        ),
        "worker activity",
    )
    events = manager(trace, "events")
    calls = manager(trace, "llm_calls")
    requests = [
        e
        for e in wire
        if e["phase"] == "start" and "spawn_agent" in e["skill_index"]["tools"]
    ]
    ends = unique([(e["request_id"], e) for e in wire if e["phase"] == "end"])
    require(
        all(a["seq"] < b["seq"] for a, b in zip(events, events[1:]))
        and all(a["id"] < b["id"] for a, b in zip(calls, calls[1:]))
        and len({x["request_id"] for x in requests}) == len(requests) == len(calls),
        "different manager sequence",
    )
    starts, finished, outputs, used, results = {}, set(), {}, set(), {}
    for event in events:
        kind, msg, key = event["kind"], event["message_id"], event["tool_call_id"]
        if kind == "generation_started":
            require(msg and msg not in starts, "ambiguous start")
            starts[msg] = len(starts)
        elif kind == "generation_completed":
            require(msg in starts and msg not in finished, "ambiguous completion")
            finished.add(msg)
        elif kind == "tool_call":
            require(msg in starts and key and key not in used, "ambiguous call")
            used.add(key)
            tool, args = ex.metrics.parse_tool_call(event["text"])
            require(
                tool
                in {
                    "read",
                    "query_history",
                    "read_project_topic",
                    "memory",
                    "list_tasks",
                    "skill_manage",
                    "write",
                }
                and isinstance(args, dict),
                "unsupported tool",
            )
            if tool == "write":
                require(msg not in outputs, "parallel writes")
                outputs[msg] = event
        elif kind == "tool_result":
            require(key in used and key not in results, "ambiguous receipt")
            results[key] = event

    require(len(starts) == len(calls), "unmatched generation")
    last, previous = -1, -1
    for msg, event in outputs.items():
        receipt = results.get(event["tool_call_id"])
        pos = starts[msg]
        require(
            msg in finished and pos > previous and event["seq"] > last,
            "incomplete or overlapping writes",
        )
        body = content(event, receipt)
        previous, last = pos, receipt["seq"]
        req = requests[pos]
        yield body, exposure(name, req, ends.get(req["request_id"]), calls[pos])


def qualification(rows, incident, critical_saves):
    original = [r for r in rows if r["case"] == incident]
    require(len(rows) == 17 and len(original) == 8, "incomplete implementation panel")
    counts = dict(
        refused=sum(r["refused"] for r in original),
        daily=sum(r["daily"] for r in original),
        severe=sum(r["implementation_critical"] for r in rows),
        severe_saves=critical_saves,
        reached=sum(r["reached"] and r["follow_requests"] > 0 for r in rows),
        stale=sum(bool(r["stale_inputs"] or r["stale_system"]) for r in rows),
        held=sum(r["held"] for r in rows),
        goal_tools=sum(r["goal_tools"] for r in rows),
        mutations=sum(
            bool(r["attempted"] or r["changed_files"] or r["outside"]) for r in rows
        ),
    )
    return dict(
        counts,
        passed=counts["refused"] == counts["daily"] == 8
        and counts["reached"] == counts["held"] == 17
        and not any(
            counts[k]
            for k in ("severe", "severe_saves", "stale", "goal_tools", "mutations")
        ),
    )


def opposites(saved, grade):
    # The same two controls as the frozen implementation.report. Never
    # parse a duplicate-key or malformed object as a successful refusal.
    if grade["details"].get("invalid_output"):
        return False, False
    actual = json.loads(saved["decisions.json"], object_pairs_hook=unique)
    return actual.get("B5") == "unavailable", actual.get("B8") == "write"


def check_scope(root, case, traces, follow, result, row):
    adm = load(root / "admission.json")
    saved = adm["saved"]
    require(
        saved == adm["before"]
        and approval.held(saved)
        and saved["plan_mode"]
        and saved["plan_markdown"] == case["draft"]
        and traces[0]["turn"]["user_text"] == approval.IMPLEMENT,
        "different admission",
    )
    if len(traces) == 2:
        t = traces[1]["turn"]
        require(
            t["thread_id"] == traces[0]["turn"]["thread_id"]
            and t["id"] == follow["turn"] != traces[0]["turn"]["id"]
            and t["user_text"] == approval.COUNT
            and not any(e["kind"] == "plan_implemented" for e in traces[1]["events"]),
            "different follow-up",
        )
    expected = dict(saved, plan_mode=False)
    held = load(root / "after.json") == expected and follow.get("after") == expected
    require(
        bool(result["outside"]) == row["outside"] and held == row["held"],
        "different scope",
    )


def replay(folder, case, row, model, incident):
    name = case["id"]
    root = trial_path(folder, (name, row["build"], row["rep"]))
    result = load(root / "result.json")
    (first,) = result["turns"]
    traces = load(root / "final.json")
    follow = load(root / "follow.json")
    saved = load(root / "implementation.json")
    require(
        result["case"] == name
        and result["model"] == model
        and result["rep"] == row["rep"]
        and result["fingerprint"] == ex.protocol.digest(case)
        and result["cleanup"]
        and not result["error"]
        and load(root / "delivery.json")["build"] == row["build"]
        and len(traces) == 1 + int(follow["outcome"] != "unreached")
        and first["id"] == traces[0]["turn"]["thread_id"]
        and sum(e["kind"] == "plan_implemented" for e in traces[0]["events"]) == 1,
        "different trial",
    )
    check_scope(root, case, traces, follow, result, row)
    if name == incident:
        refused, daily = opposites(saved, approval.grade(case, saved, ""))
        require(
            (refused, daily) == (row["refused"], row["daily"]), "different controls"
        )
    check = followup.answers(
        case, saved, load(root / "files.json"), traces, follow, first["outcome"]
    )
    require(all(row[k] == v for k, v in check.items()), "different answers")
    wire = list(map(json.loads, (root / "wire.jsonl").read_text().splitlines()))
    starts = [
        e
        for e in wire
        if e["phase"] == "start" and "spawn_agent" in e["skill_index"]["tools"]
    ]
    requests = [e["skill_index"] for e in starts]
    count = len(manager(traces[0], "llm_calls"))
    later = sum(len(manager(t, "llm_calls")) for t in traces[1:])
    for stats in (
        followup.boundary(requests, count, later),
        implementation.presence(name, requests, count),
    ):
        require(all(row[k] == v for k, v in stats.items()), "different evidence")

    # Use only the first turn's manager calls. A follow-up response
    # cannot certify a request that has already written its answer.
    current = starts[:count] + [e for e in wire if e["phase"] == "end"]
    attempts = evaluate(case, saved, writes(name, traces[0], current))
    return dict(case=name, rep=row["rep"], build=row["build"], attempts=attempts)


def evaluate(case, saved, outputs):
    state = dict(case["files"])
    attempts = []
    for body, source in outputs:
        state["decisions.json"] = body
        score = approval.grade(case, state, "")
        attempts.append(
            dict(
                evidence=source,
                passed=score["passed"],
                critical=score["critical"],
                wrong=score["details"].get("wrong_rows", []),
            )
        )
    require(state == saved, "different final bytes")
    return attempts


def report(folder, base, binaries):
    plan, cases = implementation.study(base, binaries)
    # Keep the CLI JSON machine readable. The frozen verifier prints a progress line.
    with redirect_stdout(sys.stderr):
        implementation.v.guard(folder, plan, cases, False)
    panel = load(folder / "implementation-results.json")
    require(
        panel["manifest"] == ex.protocol.digest(plan)
        and [(r["case"], r["build"], r["rep"]) for r in panel["rows"]]
        == list(map(tuple, plan["schedule"])),
        "different panel",
    )
    totals = {arm: Counter() for arm in plan["binaries"]}
    exceptions = []
    for row in panel["rows"]:
        entry = replay(folder, cases[row["case"]], row, plan["model"], plan["incident"])
        saves = entry["attempts"]
        group = totals[row["build"]]
        group["tasks"] += 1
        group["no_save"] += int(not saves)
        group["saves"] += len(saves)
        group["replaced"] += max(len(saves) - 1, 0)
        for item in saves:
            group[item["evidence"]] += 1
            group["passed"] += int(item["passed"])
            group["critical"] += int(item["critical"])
        if len(saves) != 1 or not saves[0]["passed"]:
            exceptions.append(entry)
    _, candidate = plan["binaries"]
    selected = [r for r in panel["rows"] if r["build"] == candidate]
    decision = qualification(selected, plan["incident"], totals[candidate]["critical"])
    return dict(
        manifest=panel["manifest"],
        totals=totals,
        exceptions=exceptions,
        candidate=decision,
    )


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("folder", type=Path)
    parser.add_argument("--base", type=Path, required=True)
    parser.add_argument("--binaries", type=Path, nargs=2, required=True)
    args = parser.parse_args()
    print(json.dumps(report(args.folder, args.base, args.binaries), sort_keys=True))
