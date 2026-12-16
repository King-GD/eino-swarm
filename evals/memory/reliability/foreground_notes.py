"""Recover the note text immediately before automatic review in isolated trials.

Use only paired manager memory receipts. The turn's initial notes and the
notes read after review are both potentially different inputs. This is not a
historical account of concurrent external edits, the ledger, skills or graphs.
"""

import argparse
from collections import Counter
import json
from pathlib import Path

from meter import ex
from audit import load, require
import history_reads
from review_receipts import classify, receipt


def unique(fields):
    require(len(fields) == len(dict(fields)), "duplicate fields")
    return dict(fields)


def markdown(entries):
    require(
        isinstance(entries, list)
        and all(
            isinstance(v, str)
            and v
            and v.strip() == v
            and "\n\n" not in v
            and "\r" not in v
            for v in entries
        ),
        "unsupported entries",
    )
    return "\n\n".join(entries) + ("\n" if entries else "")


def apply(initial, args, event):
    require(not event.get("err"), "uncertain result")
    body = json.loads(event["text"], object_pairs_hook=unique)
    require(isinstance(body, dict), "missing result")
    status = [body[k] for k in ("ok", "success") if k in body]
    require(len(status) == 1 and type(status[0]) is bool, "ambiguous status")
    if not status[0]:
        require(
            not body.get("changed") and "after" not in body, "possible partial change"
        )
        return initial
    require(
        body.get("success") is True
        and type(body.get("changed")) is bool
        and not body.get("error"),
        "missing confirmation",
    )
    entries = body.get("entries")
    text = markdown(entries)
    if not body["changed"]:
        require(initial == text, "divergent no-op")
        return initial

    prior = initial.removesuffix("\n").split("\n\n") if initial else []
    require(markdown(prior) == initial, "noncanonical input")
    action = args.get("action")
    require(action in ("add", "replace", "remove"), "unknown note action")
    before, after = body.get("before"), body.get("after")
    if action == "add":
        require(before == "", "unknown initial entry")
    else:
        selector = args.get("old_text")
        require(
            isinstance(selector, str)
            and selector
            and selector in str(before)
            and prior.count(before) == 1,
            "different source",
        )
        prior.remove(before)
    if action == "remove":
        require(after == "", "unexpected replacement")
    else:
        requested = args.get("content")
        require(
            isinstance(requested, str) and after == requested.strip(),
            "different content",
        )
        prior.append(after)
    require(Counter(prior) == Counter(entries), "different affected notes")
    return text


def resolve(notes, pending):
    # A later submission may finish first. Each confirmed change describes
    # all entries at its commit. Advance only on an unambiguous transition
    # consistent with both prior contents and non-overlapping call order.
    while pending:
        if len(pending) == 1:
            _, args, event = pending[0]
            return apply(notes, args, event)
        first_end = min(event["seq"] for _, _, event in pending)
        candidates = []
        for i, (start, args, event) in enumerate(pending):
            if start >= first_end:
                continue
            try:
                result = apply(notes, args, event)
            except ValueError:
                continue
            candidates.append((i, result))
        require(len(candidates) == 1, "ambiguous note receipts")
        index, notes = candidates[0]
        pending.pop(index)
    return notes


def before_review(initial, events):
    """Replay complete paired tool events of one isolated turn."""
    require(isinstance(initial, str) and events, "missing starting state")
    first = events[0]
    owner = first["thread_id"], first["turn_id"]
    require(all(owner), "missing turn")
    last, active, notes, batch = 0, 0, initial, []
    pending, seen = {}, set()
    for e in events:
        require(
            (e["thread_id"], e["turn_id"]) == owner and e["seq"] > last,
            "unrelated or unordered events",
        )
        last = e["seq"]
        if e["kind"] not in ("tool_call", "tool_result"):
            continue
        key = e["agent_id"], e["tool_call_id"]
        require(all(key), "unknown tool identity")
        if e["kind"] == "tool_call":
            require(key not in seen, "duplicate call")
            seen.add(key)
            name, args = ex.metrics.parse_tool_call(e["text"])
            require(name and isinstance(args, dict), "unreadable call")
            pending[key] = None
            if name == "memory":
                require(key[0] == "manager", "unresolved note writer")
                active += 1
                raw = e["text"].strip().removeprefix("memory(").removesuffix(")")
                pending[key] = last, json.loads(raw, object_pairs_hook=unique)
        else:
            require(key in pending, "unmatched receipt")
            call = pending.pop(key)
            if call:
                batch.append((*call, e))
                active -= 1
                if not active:
                    notes = resolve(notes, batch)
                    batch = []
    require(not pending, "incomplete tools")
    return notes


def check_turn(previous, step, trace, observed):
    turn = trace["turn"]
    require(
        turn["thread_id"] == step["id"] and trace["events"][0]["turn_id"] == turn["id"],
        "different turn",
    )
    current = before_review(previous, trace["events"])
    item = receipt(trace, persisted=True)
    counts = Counter(turns=1, different_start=int(current != previous))
    status = classify(observed, trace, step["reviewed"])
    if status in ("accepted", "late_accepted"):
        decision = json.loads(item[1], object_pairs_hook=unique)
        if decision.get("changed") is False:
            prefix = "late_" if status == "late_accepted" else ""
            counts[prefix + "unchanged_reviews"] += 1
            counts[prefix + "stale_if_initial"] += int(previous != step["notes"])
            counts[prefix + "mismatch"] += int(current != step["notes"])
    return counts


def audit(groups):
    tasks = load(groups[0] / "tasks.json")
    totals = Counter()
    panels = {}

    def collect(digest, row, path):
        case = tasks[row["case"]]
        if case["category"] != "longitudinal":
            return
        previous = markdown(case["notes"])
        steps = load(path / "result.json")["turns"]
        traces = load(path / "final.json")
        require(
            len(steps) == len(traces) == len(case["prelude"]) + 1, "incomplete series"
        )
        for index, (step, trace) in enumerate(zip(steps, traces)):
            snapshot = path / str(index)
            state = load(snapshot / "observation.json")
            require(
                all(
                    step[k] == state[k] for k in ("id", "notes", "reviewed", "outcome")
                ),
                "different project observation",
            )
            (observed,) = load(snapshot / "trace.json")
            counts = check_turn(previous, step, trace, observed)
            panels.setdefault(digest, Counter()).update(counts)
            totals.update(counts)
            previous = step["notes"]

    history_reads.audit(groups, on_verified=collect)
    require(totals["turns"] > 0, "missing longitudinal trials")
    return dict(total=totals, panels=panels)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("groups", type=Path, nargs="+")
    print(json.dumps(audit(parser.parse_args().groups), sort_keys=True))
