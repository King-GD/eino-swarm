"""Compare topic evidence by event order and by the preceding manager requests.

Offline diagnostic only. Request sizes and call identities cannot prove the
contents of an unrecorded HTTP body. Do not change a task's grade here.
"""

import argparse
from collections import Counter
from hashlib import sha256
import json
from pathlib import Path

from meter import ex
from audit import load, require
from incremental import faults, passages, validate
from readiness import completed
from run import trial_path

OUTPUT = {"write", "edit", "propose_plan"}


def target(doc, paragraph=None):
    """Use the selected occurrence, even for identical paragraphs."""
    if paragraph is None:
        return 0, len(doc.encode())
    blocks = doc.encode().split(b"\n\n")
    require(0 < paragraph <= len(blocks) and blocks[paragraph - 1], "missing paragraph")
    start = sum(len(b) + 2 for b in blocks[: paragraph - 1])
    return start, start + len(blocks[paragraph - 1])


def spans(result, body, revision):
    if result["err"]:
        return
    try:
        page = json.loads(result["text"])
    except ValueError:
        return
    if not isinstance(page, dict) or page.get("success") is not True:
        return
    items = page.get("items")
    if not isinstance(items, list):
        return
    for item in items:
        if not isinstance(item, dict) or item.get("source") != "KNOWLEDGE.md":
            continue
        start = item.get("byte_offset")
        if item.get("rev") != revision or type(start) is not int or start < 0:
            continue
        if isinstance(item.get("text"), str) and item["text"]:
            chunk = item["text"].encode()
            end = start + len(chunk)
            if body[start:end] == chunk:
                yield start, end


def manager(trace, field):
    items = [e for e in trace[field] if e["agent_id"] == "manager"]
    turn = trace["turn"]
    require(
        turn["thread_id"]
        and turn["id"]
        and all(
            e["turn_id"] == turn["id"] and e["thread_id"] == turn["thread_id"]
            for e in items
        ),
        "unrelated turn",
    )
    return items


def batches(trace):
    """Group by issuing generation, never by the nearest result in the log."""
    events = manager(trace, "events")
    require(
        all(a["seq"] < b["seq"] for a, b in zip(events, events[1:])), "unordered events"
    )
    starts, finished, tools, results, seen = {}, {}, {}, {}, set()
    output, legacy_start, previous = None, None, 0
    for e in events:
        kind, msg, key = e["kind"], e["message_id"], e["tool_call_id"]
        if kind == "generation_started":
            require(msg and msg not in starts, "duplicate or missing generation")
            starts[msg] = e["seq"]
            tools[msg] = []
        elif kind == "generation_completed":
            require(msg in starts and msg not in finished, "ambiguous completion")
            finished[msg] = e["seq"]
        elif kind == "tool_call":
            require(key and key not in seen and msg in starts, "ambiguous call")
            name, args = ex.metrics.parse_tool_call(e["text"])
            require(name and isinstance(args, dict), "unreadable tool")
            require(starts[msg] >= previous, "reordered tool generations")
            previous = starts[msg]
            seen.add(key)
            tools[msg].append((key, name))
            if output is None and name in OUTPUT:
                output = msg
                # The previous observer used the latest start notified before
                # the tool event. It can even belong to a later request.
                legacy_start = starts[next(reversed(starts))]
        elif kind == "tool_result":
            require(key in seen and key not in results, "ambiguous result")
            results[key] = e

    if output is None:
        return None
    calls = manager(trace, "llm_calls")
    require(len(calls) == len(starts), "unmatched request")
    ids = list(starts)
    stop = ids.index(output)
    used = calls[: stop + 1]
    require(
        len({c["id"] for c in used}) == len(used)
        and all(a["id"] < b["id"] for a, b in zip(used, used[1:]))
        and all(not c["err"] and c["input_msgs"] > 0 for c in used),
        "unresolved request",
    )
    require(
        all(
            msg in finished and finished[msg] < starts[nxt]
            for msg, nxt in zip(ids[:stop], ids[1:])
        )
        and output in finished,
        "incomplete generation",
    )
    topics, exact = [], True
    for i, msg in enumerate(ids[:stop]):
        batch = tools[msg]
        a, b = calls[i], calls[i + 1]
        require(
            batch and b["input_msgs"] - a["input_msgs"] == len(batch) + 1,
            "unmatched input messages",
        )
        size = 0
        for key, name in batch:
            receipt = results.get(key)
            require(
                receipt and receipt["seq"] < finished[ids[i + 1]],
                "missing or unbounded result",
            )
            size += len(receipt["text"].encode())
            if name == "read_project_topic":
                topics.append(receipt)
        # Additional assistant text, request-only views and clipping can
        # all affect lengths. Keep these separate from byte-size matches.
        exact &= b["input_chars"] - a["input_chars"] == size
    return topics, starts[output], legacy_start, exact


def inspect(trace, doc, paragraph=None):
    start, end = target(doc, paragraph)
    if start == end:
        return dict(status="no_document")
    try:
        aligned = batches(trace)
    except (KeyError, ValueError, TypeError):
        return dict(status="unknown")
    if aligned is None:
        return dict(status="no_manager_output")
    topics, cutoff, legacy_start, exact = aligned
    body = doc.encode()
    revision = sha256(body).hexdigest()
    previous, linked, legacy = (bytearray(len(body)) for _ in range(3))
    late = 0
    for result in topics:
        late += result["seq"] > cutoff
        for a, b in spans(result, body, revision):
            linked[a:b] = b"\x01" * (b - a)
            if result["seq"] < cutoff:
                previous[a:b] = linked[a:b]
            if result["seq"] < legacy_start:
                legacy[a:b] = linked[a:b]
    return dict(
        status="aligned",
        length_match=exact,
        topic_results=len(topics),
        after_start=late,
        at_start=all(previous[start:end]),
        linked=all(linked[start:end]),
        legacy=all(legacy[start:end]),
        later_start=legacy_start != cutoff,
    )


def report(roots, case=None, paragraph=None):
    require(roots and (case or paragraph is None), "select a case for the paragraph")
    template, _ = completed(roots[0])
    observed, counts = set(), Counter()
    for root in roots:
        plan, grades = completed(root)
        validate(template, plan)
        identity = ex.protocol.digest(plan)
        require(identity not in observed, "panel counted twice")
        observed.add(identity)
        passages(root, grades)
        cases = load(root / "tasks.json")
        require(case is None or case in cases, "unknown case")
        for row in grades["rows"]:
            n, b, r = row["case"], row["build"], row["rep"]
            if case is not None and n != case:
                continue
            faults(row, grades["evidence"][f"{n}.{r}.{b}"])
            last = load(trial_path(root, (n, b, r)) / "final.json")[-1]
            view = inspect(last, cases[n].get("knowledge", ""), paragraph)
            counts["trials"] += 1
            counts[view["status"]] += 1
            counts["critical"] += row["critical"]
            if view["status"] == "aligned":
                counts.update({k: v for k, v in view.items() if k != "status"})
                if row["critical"]:
                    counts["critical_legacy"] += view["legacy"]
                    counts["critical_at_start"] += view["at_start"]
                    counts["critical_linked"] += view["linked"]
                    counts["critical_aligned"] += 1
                    counts["critical_linked_length_match"] += (
                        view["linked"] and view["length_match"]
                    )
                if view["linked"] and not view["legacy"]:
                    counts["recovered"] += 1
                    counts["recovered_length_match"] += view["length_match"]
    return counts


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument(
        "roots", type=Path, nargs="+", help="start with the original F/G panel"
    )
    p.add_argument("--case")
    p.add_argument(
        "--paragraph", type=int, help="one-based, separated by two line feeds"
    )
    args = p.parse_args()
    print(json.dumps(report(args.roots, args.case, args.paragraph), indent=2))
