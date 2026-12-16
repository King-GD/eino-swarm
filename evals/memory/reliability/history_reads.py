"""Count original-history calls in private memory experiments.

Validate bindings and completion using the saved artifact judgments. Do
not run the archived SQL, compile model output or publish transcript text.
"""

import argparse
import json
from collections import Counter
from pathlib import Path
from statistics import median

from meter import ex  # also locates the sibling acceptance modules

from audit import grade_one, load, require
from incremental import validate
from readiness import completed
from run import trial_path


def classify(args, raw, turn):
    reply = json.loads(raw)
    ctx = reply.get("context", {})
    require(
        all(turn[k] and ctx.get(k) == turn[k] for k in ("thread_id", "project_id")),
        "different history scope",
    )
    if reply.get("ok") is False:
        error = reply["error"]
        require("rows" not in reply and error["code"], "ambiguous refusal")
        text = error.get("message", "")
        if text == "query reads unavailable history data":
            return "unavailable"
        for kind in ("column", "table"):
            if text.startswith(
                "prepare history SELECT: SQL logic error: no such " + kind + ": "
            ):
                return "missing_" + kind
        return "other_error"
    require(
        reply.get("ok") is True
        and isinstance(reply["rows"], list)
        and reply["row_count"] == len(reply["rows"]),
        "invalid result",
    )
    if reply.get("truncated") is not False:
        return "partial"
    if args.get("sql", "").strip():
        return "select"
    require(
        not reply["rows"] and isinstance(reply.get("schema"), list) and reply["schema"],
        "missing schema",
    )
    return "schema"


def inspect(trace):
    # A schema request in the same generation cannot respond to a refusal.
    # Match by agent and tool-call ID, regardless of the result arrival order.
    turn = trace["turn"]
    calls, replies, order = {}, {}, {}
    previous = 0
    latest, failures, discoveries = {}, {}, {}
    for e in trace["events"]:
        require(e["seq"] > previous, "unordered events")
        previous = e["seq"]
        if e["kind"] not in ("tool_call", "tool_result"):
            continue
        require(
            e["thread_id"] == turn["thread_id"] and e["turn_id"] == turn["id"],
            "wrong turn",
        )
        agent = e["agent_id"]
        key = (agent, e["tool_call_id"])
        if e["kind"] == "tool_result":
            require(key in calls and key not in replies, "unmatched response")
            request = calls[key]
            replies[key] = None
            if request is None:
                continue
            require(not e["err"], "missing history response")
            generation, args, _, _ = request
            kind = classify(args, e["text"], turn)
            replies[key] = (kind, e)
            # Only receipts already observed can precede a later request.
            # Different batches may return out of order.
            if kind == "schema":
                discoveries[agent] = min(discoveries.get(agent, generation), generation)
            elif kind not in ("select", "partial"):
                failures[agent] = min(failures.get(agent, generation), generation)
            continue
        require(all(key) and key not in calls, "ambiguous tool identity")
        name, args = ex.metrics.parse_tool_call(e["text"])
        require(name, "unknown tool")
        calls[key] = None
        if name == "query_history":
            msg = e["message_id"]
            require(msg and isinstance(args, dict), "unbound history read")
            generation = order.setdefault((agent, msg), len(order))
            require(generation >= latest.get(agent, -1), "generation reordered")
            latest[agent] = generation
            calls[key] = (
                generation,
                args,
                failures.get(agent, generation) < generation,
                discoveries.get(agent, generation) < generation,
            )
    subsequent, counts = set(), Counter()
    for key, request in calls.items():
        if request is None:
            continue
        _, args, after_failure, after_schema = request
        agent = key[0]
        require(key in replies, "missing history response")
        kind, result = replies[key]
        counts["calls"] += 1
        counts[kind] += 1
        sql = args.get("sql")
        if after_schema and isinstance(sql, str) and sql.strip():
            counts["after_schema_calls"] += 1
            counts["after_schema_" + kind] += 1
        if kind == "schema" and after_failure and agent not in subsequent:
            subsequent.add(agent)
            counts["later_schemas"] += 1
            counts["later_schema_bytes"] += len(result["text"].encode())
    counts["turns_with_refusal"] = int(bool(failures))
    return counts


def verify(case, key, path, model, saved, row):
    n, _, i = key
    require(case["id"] == n, "case mismatch")
    checked, evidence = grade_one(
        case, "C", i, path, model, {case["category"]: lambda *_: saved["grade"]}
    )
    require(
        ex.protocol.digest(evidence) == ex.protocol.digest(saved)
        and all(row[k] == checked[k] for k in ("passed", "critical", "task_s"))
        and row["outcome"] == evidence["states"][-1][1]
        and row["wire"] == evidence["wire"]["wire_tokens"],
        "changed output, usage or outcome",
    )
    counts = Counter()
    for trace in load(path / "final.json"):
        counts.update(inspect(trace))
    require(
        counts["calls"] == row["history"] == evidence["tools"].get("query_history", 0),
        "history count mismatch",
    )
    return counts


def summarize(pairs):
    totals = Counter()
    result = {}
    for _, counts in pairs:
        totals.update(counts)
    for flag, label in ((True, "with_history"), (False, "without_history")):
        rows = [r for r, c in pairs if bool(c["calls"]) == flag]
        if rows:
            result[label] = dict(
                tasks=len(rows),
                passed=sum(r["passed"] for r in rows),
                critical=sum(r["critical"] for r in rows),
                timed_out=sum(r["outcome"] == "timeout" for r in rows),
                median_seconds=median(r["task_s"] for r in rows),
                median_wire_tokens=median(r["wire"] for r in rows),
            )
    return dict(counts=totals, **result)


def audit(groups, *, on_verified=None):
    template, _ = completed(groups[0])
    seen, all_rows, panels = set(), [], {}
    for folder in groups:
        lock, data = completed(folder)
        builds = validate(template, lock)
        digest = ex.protocol.digest(lock)
        require(digest not in panels, "duplicate panel")
        tasks = load(folder / "tasks.json")
        current = {b: [] for b in builds}
        for row in data["rows"]:
            n, b, i = key = row["case"], row["build"], row["rep"]
            saved = data["evidence"][f"{n}.{i}.{b}"]
            require(seen.isdisjoint(saved["turns"]), "reused conversation")
            seen.update(saved["turns"])
            path = trial_path(folder, key)
            counts = verify(tasks[n], key, path, lock["model"], saved, row)
            if on_verified is not None:
                on_verified(digest, row, path)
            current[b].append((row, counts))
            all_rows.append((row, counts))
        panels[digest] = {b: summarize(rows) for b, rows in current.items()}
    return dict(total=summarize(all_rows), panels=panels)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "groups", type=Path, nargs="+", help="original F/G screen first"
    )
    print(json.dumps(audit(parser.parse_args().groups), indent=2, sort_keys=True))
