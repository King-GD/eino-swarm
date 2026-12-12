"""Read-only evidence replay for automatic memory reviews. Emits only aggregate counts."""
import argparse
import hashlib
import json
import math
import sqlite3
from collections import Counter, defaultdict
from contextlib import closing
from datetime import datetime, timezone
from pathlib import Path


def utc(value):
    instant = datetime.fromisoformat(value)
    if instant.tzinfo is None:
        raise ValueError("supply a timezone offset")
    return instant.astimezone(timezone.utc).replace(tzinfo=None).isoformat(sep=" ")


def distribution(samples):
    ordered = sorted(samples)
    return {"count": len(samples), **{
        label: ordered[math.ceil(len(ordered) * quantile) - 1] if ordered else None
        for label, quantile in (("p50", .5), ("p95", .95))
    }}


def graph_backlog(db):
    count, age = db.execute("""
        SELECT COUNT(*), CAST((julianday('now')-julianday(MIN(t.ended_at))) * 86400 AS INTEGER)
        FROM turns t JOIN threads th ON th.id=t.thread_id
        WHERE t.graph_local_pending=1 AND t.status='done' AND t.work_ledger
            AND NOT t.work_ledger_read_only AND NOT t.graph_replay AND NOT th.plan_mode
            AND EXISTS (SELECT 1 FROM events e WHERE e.thread_id=t.thread_id
                AND e.turn_id=t.id AND e.kind='done' AND e.agent_id='manager'
                AND NOT e.work_record_payload)""").fetchone()
    return {"pending": count, "oldest_seconds": age}


def evidence_key(db, turn):
    digest = hashlib.sha256()
    digest.update(json.dumps([turn["user_text"], turn["final"]]).encode())
    count = 0
    for row in db.execute("""
        SELECT kind,agent_id,worker_generation,text,err,images,source_thread_id
        FROM events WHERE thread_id=? AND turn_id=?
        AND kind IN ('user_message','steer','steer_revised','steer_retracted','goal_continued',
                     'tool_call','tool_result','agent_message','spawned','finished','cleanup')
        ORDER BY seq""", (turn["thread_id"], turn["id"])):
        if (row["kind"].startswith("steer") or row["kind"] in ("goal_continued", "spawned", "cleanup")
                or row["err"] or row["source_thread_id"] or row["images"] not in (None, "", "null", "[]")):
            return None
        digest.update(json.dumps(list(row), ensure_ascii=False).encode())
        count += 1
    return digest.digest() if count else None


def report(db, start, end):
    db.row_factory = sqlite3.Row
    calls = defaultdict(Counter)
    durations = defaultdict(list)
    by_turn = Counter()
    for row in db.execute("""
        SELECT agent_id,turn_id,duration_ms,total_tokens,cached_tokens,err
        FROM llm_calls WHERE created_at>=? AND created_at<?
        AND agent_id IN ('memory-reviewer','session-memory')""", (start, end)):
        agent = row["agent_id"]
        usage = row["total_tokens"] or 0
        calls[agent].update(calls=1, tokens=usage, cached_tokens=row["cached_tokens"] or 0,
                            missing_usage=int(usage == 0), errors=int(bool(row["err"])))
        durations[agent].append(row["duration_ms"] or 0)
        if agent == "memory-reviewer":
            by_turn[row["turn_id"]] += usage
    metrics = Counter(would_skip=0, would_miss_change=0, unchanged_calls_tokens=0, inconclusive=0)
    queue, runtime, delay = [], [], []
    previous = {}
    for turn in db.execute("""
        SELECT t.id,t.project_id,t.thread_id,t.status,t.user_text,t.final,t.ended_at,
               t.provider_id,t.model,s.schedule_id
        FROM turns t LEFT JOIN schedule_runs s ON t.schedule_run_id=s.id
            AND s.turn_id=t.id AND s.thread_id=t.thread_id
        WHERE t.ended_at>=? AND t.ended_at<? ORDER BY t.ended_at,t.id""", (start, end)):
        scope = (turn["project_id"], turn["thread_id"], turn["schedule_id"], turn["provider_id"], turn["model"])
        prior = previous.pop(scope, None)
        if turn["id"] not in by_turn:
            continue
        reviews = list(db.execute("""
            SELECT text,created_at FROM events WHERE thread_id=? AND turn_id=?
            AND kind='memory_review' AND agent_id='memory-reviewer' ORDER BY seq""",
            (turn["thread_id"], turn["id"])))
        if len(reviews) != 1:
            metrics["ambiguous_or_missing"] += 1
            continue
        try:
            receipt = json.loads(reviews[0]["text"])
        except (ValueError, TypeError):
            metrics["malformed"] += 1
            continue
        if not isinstance(receipt, dict) or receipt.get("trigger") != "automatic":
            continue
        metrics["automatic"] += 1
        timing = receipt.get("timing")
        if isinstance(timing, dict) and all(type(timing.get(key)) is int and timing[key] >= 0
                                            for key in ("queue_us", "run_us")):
            queue.append(timing["queue_us"])
            runtime.append(timing["run_us"])
        elif timing is not None:
            metrics["invalid_timing"] += 1
        ended = datetime.fromisoformat(turn["ended_at"])
        recorded = datetime.fromisoformat(reviews[0]["created_at"])
        if recorded >= ended:
            delay.append(round((recorded - ended).total_seconds() * 1000))
        if (not turn["schedule_id"] or turn["status"] != "done" or not turn["project_id"]
                or receipt.get("library") or receipt.get("dream") or recorded < ended):
            continue
        key = evidence_key(db, turn)
        if not key:
            continue
        metrics["eligible"] += 1
        valid = receipt.get("stop_reason") == "completed" and not receipt.get("err")
        unchanged = valid and receipt.get("changed") is False
        if prior and prior[0] == key and prior[1] < ended:
            metrics["would_skip"] += 1
            if unchanged:
                metrics["unchanged_calls_tokens"] += by_turn[turn["id"]]
            else:
                metrics["would_miss_change" if valid else "inconclusive"] += 1
        if unchanged:
            previous[scope] = key, recorded
    return {
        "graph_at_read_time": graph_backlog(db),
        "calls_in_window": {agent: {**counts, "duration_ms": distribution(durations[agent])}
                            for agent, counts in calls.items()},
        "automatic_review_queue_us": distribution(queue),
        "automatic_review_run_us": distribution(runtime),
        "terminal_to_review_receipt_ms": distribution(delay),
        "shadow_only": dict(metrics),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("database", type=Path)
    parser.add_argument("--start", type=utc, required=True)
    parser.add_argument("--end", type=utc, required=True)
    args = parser.parse_args()
    if args.start >= args.end:
        parser.error("end must be later than start")
    with closing(sqlite3.connect(args.database.resolve().as_uri() + "?mode=ro", uri=True)) as db:
        db.execute("PRAGMA query_only = ON")
        db.execute("BEGIN")
        print(json.dumps(report(db, args.start, args.end), indent=2, sort_keys=True))


if __name__ == "__main__":
    main()
