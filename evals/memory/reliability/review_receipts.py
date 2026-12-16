"""Distinguish a visible memory review event from an accepted proposal.

Preserve the screen's grading and measurement deadlines. This diagnostic
only reads saved inputs. It exports aggregates, never notes or arguments.
"""

import argparse
import json
from collections import Counter
from pathlib import Path

import history_reads
from audit import load, require


def receipt(trace, *, persisted):
    events = [e for e in trace["events"] if e["kind"] == "memory_review"]
    require(len(events) <= 1, "multiple review receipts")
    if not events:
        return None
    e = events[0]
    turn = trace["turn"]
    require(
        e["turn_id"] == turn["id"]
        and e["thread_id"] == turn["thread_id"]
        and e["agent_id"] == "memory-reviewer"
        and (not persisted or e.get("id", 0) > 0)
        and e["seq"] > 0,
        "unbound review event",
    )
    # The live trace has no database row ID and omits empty errors. Match
    # the event by thread and sequence after checking turn ownership.
    return e["seq"], e["text"], e.get("err", "")


def classify(observed, durable, seen):
    for field in ("id", "thread_id", "status"):
        require(
            observed["turn"][field] == durable["turn"][field], "wrong observed turn"
        )
    before = receipt(observed, persisted=False)
    after = receipt(durable, persisted=True)
    require(
        seen is bool(before) and (not before or before == after),
        "changed review observation",
    )
    if not after:
        return "absent"
    result = json.loads(after[1])
    require(result["trigger"] == "automatic", "unexpected review trigger")
    prefix = "" if before else "late_"
    if result["stop_reason"] != "completed":
        return prefix + "failed"
    attempts = result.get("attempts") or []
    require(
        not result.get("err")
        and not after[2]
        and attempts
        and len(attempts) == result["attempt_count"]
        and all(a["number"] == i for i, a in enumerate(attempts, 1))
        and all(a["status"] == "refused" for a in attempts[:-1])
        and attempts[-1]["status"] == "accepted",
        "inconsistent review completion",
    )
    # A deliberately empty batch is valid. The number of memory changes
    # measures neither the quality of the task nor that of the reviewer.
    return prefix + "accepted"


def trial(path, passed):
    steps = load(path / "result.json")["turns"]
    traces = load(path / "final.json")
    require(steps and len(steps) == len(traces), "missing turn")
    counts = Counter(tasks=1, passed=int(passed))
    for i, (step, trace) in enumerate(zip(steps, traces, strict=True)):
        if step["outcome"] != "done":
            counts["other"] += 1
            continue
        counts["done"] += 1
        folder = path / str(i)
        observation = load(folder / "observation.json")
        require(
            step["id"] == trace["turn"]["thread_id"]
            and all(observation[k] == step[k] for k in ("id", "outcome", "reviewed")),
            "changed observation",
        )
        snapshot = load(folder / "trace.json")
        require(len(snapshot) == 1, "ambiguous turn snapshot")
        counts[classify(snapshot[0], trace, step["reviewed"])] += 1
    counts["passed_with_timely_review"] = int(
        passed and counts["accepted"] == len(steps)
    )
    counts["passed_with_final_review"] = int(
        passed and counts["accepted"] + counts["late_accepted"] == len(steps)
    )
    return counts


def audit(groups):
    totals, panels = Counter(), {}

    def collect(digest, row, path):
        counts = trial(path, row["passed"])
        panels.setdefault(digest, {}).setdefault(row["build"], Counter()).update(counts)
        totals.update(counts)

    history_reads.audit(groups, on_verified=collect)
    return {"total": totals, "panels": panels}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "groups",
        type=Path,
        nargs="+",
        help="original F/G screen followed by candidate screens",
    )
    print(json.dumps(audit(parser.parse_args().groups), indent=2, sort_keys=True))
