"""Conservative diagnostics for read/write ordering, independent of grading.

The event consumer can publish tool rows after the next generation has
started. Match every manager request transition to one assistant message
and its tool receipts. This length check is corroboration only. It cannot
identify text or prove that the model understood a result.
"""

from collections import Counter
import csv

from meter import ex
from audit import load, require


TOPIC = "read_project_topic"
PUBLISH = frozenset(("write", "edit", "memory", "skill_manage", "propose_plan"))


def reconcile(trace):
    calls = [x for x in trace["llm_calls"] if x["agent_id"] == "manager"]
    if not calls or any(x.get("err") for x in calls):
        return None
    events = [x for x in trace["events"] if x["agent_id"] == "manager"]
    tools = [
        (e["tool_call_id"], ex.metrics.parse_tool_call(e["text"])[0])
        for e in events
        if e["kind"] == "tool_call"
    ]
    results = [
        (e["tool_call_id"], len(e["text"].encode()))
        for e in events
        if e["kind"] == "tool_result"
    ]
    sizes = dict(results)
    if (
        not all(sizes)
        or len(sizes) != len(results)
        or len(sizes) != len(tools)
        or set(sizes) != {k for k, _ in tools}
    ):
        return None
    offset = 0
    groups = []
    for a, b in zip(calls, calls[1:]):
        count = b["input_msgs"] - a["input_msgs"] - 1
        group = tools[offset : offset + count]
        # The provider counts UTF-8 bytes of Content, excluding arguments
        # and reasoning. Extra prose or a rewritten prompt makes this unknown.
        if (
            count <= 0
            or len(group) != count
            or b["input_chars"] - a["input_chars"] != sum(sizes[k] for k, _ in group)
        ):
            return None
        groups.append([name for _, name in group])
        offset += count
    return groups if offset == len(tools) else None


def combined(traces):
    groups = [reconcile(t) for t in traces]
    if not groups or any(g is None for g in groups):
        return None
    return sum(
        TOPIC in batch and bool(PUBLISH.intersection(batch))
        for g in groups
        for batch in g
    )


def earlier(base):
    with (base / "task-comparison.csv").open() as f:
        records = {r["wire_log_sha256"]: r for r in csv.DictReader(f)}
    stats = Counter()
    for path in base.glob("*/runs/*/*/*/final.json"):
        sha = ex.protocol.file_digest(path.with_name("wire.jsonl"))
        require(sha in records, "duplicate or unknown trial")
        sample = records.pop(sha)
        both = combined(load(path))
        stats[("critical" if int(sample["critical"]) else "other", both)] += 1
    require(not records, "missing earlier trials")
    return stats
