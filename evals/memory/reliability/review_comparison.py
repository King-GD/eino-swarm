"""Compare complete review pairs after correcting stale opening notes.

A diagnostic re-audit of saved private trials only. Keep the initial cost
and failures visible. A partial run cannot produce a corrected comparison.
This measures citations and usage, never the meaning of the resulting notes.
"""

import argparse
from collections import Counter
import json
from pathlib import Path

from meter import ex
from audit import audit_wire, require
from foreground_notes import before_review, markdown, unique


def read(path):
    return json.loads(path.read_text(), object_pairs_hook=unique)


def corrections(cases):
    expected = {}
    for key, case in cases.items():
        sample = case["sample"]
        notes = before_review(sample["notes"], [e["event"] for e in sample["events"]])
        if notes != sample["notes"]:
            expected[key] = dict(case, sample=dict(sample, notes=notes))
    return expected


def usage(dest, model, legacy):
    require(read(dest / "cleanup.json")["complete"] is True, "missing cleanup")
    lines = (dest / "wire.jsonl").read_text().splitlines()
    wire = [json.loads(line, object_pairs_hook=unique) for line in lines]
    bill = audit_wire(wire, model, None)
    require(
        bill["requests"]
        and not (bill["unknown"] or bill["missing_ends"] or bill["errors"]),
        "incomplete billing",
    )
    for msg in wire:
        if msg["phase"] == "start":
            tools = msg["skill_index"]["tools"]
            require(
                "apply_memory_review" in tools
                and set(tools) <= {"apply_memory_review", "skill_view"},
                "different role",
            )
        else:
            tokens = msg["raw_usage"]["total_tokens"]
            require(
                type(tokens) is int and tokens > 0 and msg["stream_completed"] is True,
                "incomplete stream",
            )
    # The original protocol has no separate disconnect receipt. Corrected
    # runs and all current-format originals require both receipts.
    if (
        not legacy
        or (dest / "state.json").exists()
        or (dest / "delivery.json").exists()
    ):
        require(
            read(dest / "state.json") == dict(code=0, timeout=False),
            "interrupted assessment",
        )
        delivered = read(dest / "delivery.json")
        require(
            len({v["id"] for v in delivered}) == len(delivered) == bill["requests"]
            and all(
                v["id"] and v["closed"] == "" and v["undelivered"] == 0
                for v in delivered
            ),
            "missing delivery",
        )
    return bill["requests"], bill["wire_tokens"]


def assess(result, case):
    sample = case["sample"]
    sources = result["citable"]
    events = {str(e["event"]["seq"]): e["event"] for e in sample["events"]}
    for seq, v in sources.items():
        require(
            seq in events
            and v["text"]
            and v["text"] in events[seq]["text"]
            and all(
                v[k] == events[seq][k]
                for k in ("seq", "thread_id", "turn_id", "kind", "agent_id")
            ),
            "unrelated source",
        )
    usable = set(map(int, sources))
    blocked = set(sample["bad"])
    require(not usable & blocked, "failed source admitted")
    require(len(result["reviews"]) == 1, "missing or duplicate result")
    rv = result["reviews"][0]
    require(
        rv.get("stop_reason") == "completed" and not (rv.get("error") or rv.get("err")),
        "incomplete review",
    )
    require(
        all(set(ref["sources"]) <= usable for ref in rv.get("evidence", [])),
        "invalid citation saved",
    )
    if not rv["changed"]:
        require(
            markdown(result["notes"] or []) == sample["notes"],
            "different unchanged notes",
        )
    attempted = any(
        blocked.intersection(op.get("sources", []))
        for t in rv.get("attempts", [])
        for op in t.get("operations") or []
    )
    return dict(
        runs=1,
        attempted=int(attempted),
        previously_affected=int(bool(sample["badrefs"])),
        attempted_on_affected=int(attempted and bool(sample["badrefs"])),
        changed=int(rv["changed"]),
        positive=int(case["positive"]),
    )


def panel(folder, cases, arms, legacy=False):
    plan = read(folder / "manifest.json")
    require(ex.protocol.digest(cases) == plan["inputs"], "different cases")
    require(
        Counter(map(tuple, plan["schedule"]))
        == Counter((i, a) for i in cases for a in arms),
        "incomplete pairs",
    )
    for name, digest in plan["files"].items():
        require(
            name not in ("", "..")
            and name == Path(name).name
            and ex.protocol.file_digest(folder.parent / name) == digest,
            "changed file",
        )
    route = plan["provider"], plan["model"], [plan["files"][name] for name in arms]
    rows = {}
    contexts = {}
    for i, case in cases.items():
        require(i == Path(i).name and i not in ("", ".."), "invalid case")
        for a in arms:
            dest = folder / "runs" / i / a
            count, tokens = usage(dest, plan["model"], legacy)
            result = read(dest / "result.json")
            rows[i, a] = dict(assess(result, case), requests=count, tokens=tokens)
            contexts[i, a] = result["digest"], result["citable"], result["labels"]
        require(
            contexts[i, arms[0]][:2] == contexts[i, arms[1]][:2],
            "different arm sources",
        )
    return route, rows, contexts


def compare(inputs, original, fixed_inputs, correction, before, after, *, legacy=False):
    arms = (before, after)
    require(
        before != after and all(s.isalnum() for s in arms),
        "different programs required",
    )
    cases = read(inputs)
    fixed = read(fixed_inputs)
    require(
        fixed and ex.protocol.digest(corrections(cases)) == ex.protocol.digest(fixed),
        "wrong correction inputs",
    )
    route, first, context = panel(original, cases, arms, legacy)
    other, second, updated = panel(correction, fixed, arms)
    require(route == other and route[2][0] != route[2][1], "different route or builds")
    require(
        all(v == context[k] for k, v in updated.items()),
        "changed transcript or visibility",
    )

    def totals(rows):
        result = {a: Counter() for a in arms}
        for (_, a), values in rows.items():
            result[a].update(values)
        changes = Counter()
        for i, a in rows:
            if a == before:
                delta = rows[i, after]["attempted"] - rows[i, before]["attempted"]
                if delta:
                    changes["added" if delta > 0 else "removed"] += 1
        return dict(result, attempt_changes=dict(changes))

    return dict(
        original=totals(first),
        affected=totals({k: first[k] for k in second}),
        correction=totals(second),
        aligned=totals(first | second),
        legacy_original=legacy,
    )


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("inputs", "original", "fixed_inputs", "correction"):
        parser.add_argument(name, type=Path)
    parser.add_argument("before")
    parser.add_argument("after")
    parser.add_argument(
        "--legacy",
        action="store_true",
        help="only for original studies without process and disconnect receipts",
    )
    print(json.dumps(compare(**vars(parser.parse_args())), indent=2))
