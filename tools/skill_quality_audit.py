#!/usr/bin/env python3
"""Read-only audit of local Skill catalogs and recorded memory-review cadence."""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sqlite3
from collections import Counter, defaultdict
from contextlib import closing
from dataclasses import dataclass
from datetime import datetime, timedelta, timezone
from pathlib import Path
from zoneinfo import ZoneInfo, ZoneInfoNotFoundError


SKILL_NAME = re.compile(r"[a-z0-9](?:[a-z0-9-]{0,62}[a-z0-9])?")
SCOPE_ID = re.compile(r"[A-Za-z0-9_-]{1,64}")
SKILL_ACTIONS = {"create", "patch", "merge", "delete", "promote", "demote"}
SIGNALS = {"verified_reusable_workflow", "explicit_correction", "repeated_failure"}
REVIEW_TRIGGERS = {"automatic", "manual", "catalog_tidy", "automatic_fold"}
SHA256 = re.compile(r"[a-f0-9]{64}")


def timestamp(value: str) -> datetime:
    result = datetime.fromisoformat(value.replace("Z", "+00:00"))
    if result.tzinfo is None:
        return result.replace(tzinfo=timezone.utc)
    return result.astimezone(timezone.utc)


@dataclass(frozen=True)
class Window:
    since: datetime
    before: datetime
    zone: ZoneInfo

    def month(self, raw: str | None) -> str | None:
        if raw is None:
            return None
        moment = timestamp(raw)
        if not self.since <= moment < self.before:
            return None
        return moment.astimezone(self.zone).strftime("%Y-%m")


def project_scope(project_id: str | None) -> str:
    if project_id is None:
        return "unknown"
    return f"project/{project_id}" if project_id else "library"


def review_scope(receipt: dict, turn_project: str | None) -> str:
    catalog = receipt.get("catalog")
    if isinstance(catalog, str) and SCOPE_ID.fullmatch(catalog):
        return "library" if catalog == "library" else project_scope(catalog)
    stamped_project = receipt.get("project_id")
    if receipt.get("library") is True and stamped_project:
        return "unknown"
    if receipt.get("library") is True:
        return "library"
    if isinstance(stamped_project, str) and stamped_project:
        return project_scope(stamped_project)
    return project_scope(turn_project)


def review_source(receipt: dict) -> str:
    trigger = receipt.get("trigger")
    if isinstance(trigger, str) and trigger in REVIEW_TRIGGERS:
        return trigger
    # These fields were written by their corresponding maintenance paths.
    # Missing fields leave ordinary/manual provenance indistinguishable.
    if isinstance(receipt.get("knowledge"), dict):
        return "legacy_distillation"
    if isinstance(receipt.get("stale_candidates"), list) and receipt["stale_candidates"]:
        return "catalog_tidy"
    return "unknown"


def receipt_actions(receipt: dict) -> Counter:
    # The current receipt commonly lists a Skill change in both arrays.
    changes = receipt.get("skills", receipt.get("changes", []))
    if not isinstance(changes, list):
        return Counter()
    return Counter(
        action if isinstance(action := change.get("action"), str) and action in SKILL_ACTIONS else "unknown"
        for change in changes
        if isinstance(change, dict) and change.get("target") == "skill_manage"
    )


def object_json(raw: str | bytes | None) -> dict | None:
    try:
        data = json.loads(raw)
    except (TypeError, ValueError):
        return None
    return data if isinstance(data, dict) else None


def read_labels(path: Path | None) -> dict:
    if path is None:
        return {}
    data = json.loads(path.read_bytes())
    if not isinstance(data, list):
        raise ValueError("labels must be a JSON array")
    labels: dict[int, dict] = {}
    for item in data:
        if not isinstance(item, dict):
            raise ValueError("each label must be an object")
        key = item.get("receipt_id")
        if type(key) is not int or key <= 0 or key in labels:
            raise ValueError("labels need unique positive receipt_id values")
        signal = item.get("signal")
        if signal is not None and (not isinstance(signal, str) or signal not in SIGNALS | {"none", "unknown"}):
            raise ValueError("unknown shadow policy signal")
        for field in ("valuable_skill_operations", "valuable_note_operations"):
            value = item.get(field)
            if value is not None and (type(value) is not int or value < 0):
                raise ValueError(f"{field} must be a nonnegative integer or null")
        labels[key] = item
    return labels


def shadow_totals(labels: dict, eligible: dict[int, dict]) -> dict:
    counts = Counter()
    for receipt_id, label in labels.items():
        if receipt_id not in eligible:
            raise ValueError(f"label {receipt_id} does not refer to an eligible receipt in the window")
        if any(label.get(field) != value for field, value in eligible[receipt_id].items()):
            raise ValueError(f"label {receipt_id} does not match the frozen receipt identity")
        counts["labelled_receipts"] += 1
        signal = label.get("signal")
        if signal is None or signal == "unknown":
            counts["unknown_pre_review_signal"] += 1
            continue
        skipped = signal == "none"
        counts["would_skip_labelled_review_slots" if skipped else "would_keep_labelled_review_slots"] += 1
        for kind in ("skill", "note"):
            value = label.get(f"valuable_{kind}_operations")
            if value is None:
                counts[f"{kind}_value_unlabelled"] += 1
                continue
            counts[f"labelled_valuable_{kind}_operations"] += value
            if skipped:
                counts[f"would_miss_labelled_valuable_{kind}_operations"] += value
    return {
        "eligible_receipts": len(eligible),
        "unlabelled_receipts": len(eligible) - len(labels),
        "labelled_only": dict(counts),
        "actual_model_calls_saved": None,
        "interpretation": (
            "Eligible receipts are observed, clean successful-turn reviews with automatic or unknown "
            "trigger provenance. This is a review-slot scenario on manually labelled rows. "
            "Saved model calls and any effect on unlabelled reviews are unmeasured."
        ),
    }


def receipt_stats(raw: str | None, error: str | None) -> tuple[dict, Counter, str]:
    receipt = object_json(raw)
    if receipt is None:
        return {}, Counter(receipts=1, unreadable_receipts=1), "other"
    actions = receipt_actions(receipt)
    counts = Counter(receipts=1, **{f"skill_{action}": count for action, count in actions.items()})
    counts[f"review_source_{review_source(receipt)}"] += 1
    review_error = bool(error or receipt.get("err"))
    if review_error:
        counts["error_receipts"] += 1
    if actions:
        counts["receipts_with_skill_writes"] += 1
    if receipt.get("changed") is True:
        counts["receipts_with_reported_writes"] += 1
        return receipt, counts, "writes"
    if receipt.get("changed") is False and not (review_error or actions or receipt.get("changes") or receipt.get("notes")):
        counts["clean_no_write_receipts"] += 1
        return receipt, counts, "no_write"
    return receipt, counts, "other"


def read_history(conn: sqlite3.Connection, window: Window, labels: dict, sample_size: int) -> dict:
    groups: defaultdict[tuple[str, str], Counter] = defaultdict(Counter)
    eligible: dict[int, dict] = {}
    samples: defaultdict[str, list] = defaultdict(list)
    turn_columns = {row[1] for row in conn.execute("PRAGMA table_info(turns)")}
    owner = "t.project_id" if "project_id" in turn_columns else "NULL"
    rows = conn.execute(f"""
        SELECT e.id, e.thread_id, e.turn_id, e.seq, e.created_at, e.text, e.err, {owner}, t.status
        FROM events e LEFT JOIN turns t ON t.id=e.turn_id AND t.thread_id=e.thread_id
        WHERE e.kind='memory_review'
    """)
    for receipt_id, thread, turn, seq, created_at, raw, err, project_id, status in rows:
        month = window.month(created_at)
        if month is None:
            continue
        receipt, counts, outcome = receipt_stats(raw, err)
        scope = review_scope(receipt, project_id)
        groups[month, scope].update(counts)
        if (type(receipt.get("changed")) is not bool or status != "done" or err or receipt.get("err")
                or review_source(receipt) not in ("automatic", "unknown")):
            continue
        anchor = {"thread_id": thread, "turn_id": turn, "seq": seq,
                  "receipt_sha256": hashlib.sha256(raw.encode()).hexdigest()}
        eligible[receipt_id] = anchor
        if sample_size:
            samples[outcome].append({
                "receipt_id": receipt_id, **anchor,
                "signal": "unknown", "valuable_skill_operations": None, "valuable_note_operations": None,
            })

    rows = conn.execute(f"""
        SELECT c.created_at, c.total_tokens, c.err, {owner}
        FROM llm_calls c LEFT JOIN turns t ON t.id=c.turn_id AND t.thread_id=c.thread_id
        WHERE c.agent_id='memory-reviewer'
    """)
    for created_at, tokens, err, project_id in rows:
        month = window.month(created_at)
        if month is None:
            continue
        counts = groups[month, project_scope(project_id)]
        counts["recorded_reviewer_calls"] += 1
        if tokens is not None and tokens > 0:
            counts["recorded_reviewer_calls_with_usage"] += 1
            counts["known_reviewer_tokens"] += tokens
        else:
            counts["recorded_reviewer_calls_usage_unknown"] += 1
        if err:
            counts["recorded_reviewer_call_errors"] += 1

    monthly: defaultdict[str, Counter] = defaultdict(Counter)
    for (month, _), counts in groups.items():
        monthly[month].update(counts)
    output = {
        "monthly_totals": dict(monthly),
        "monthly_by_catalog": [{"month": month, "catalog": scope, **counts}
                               for (month, scope), counts in sorted(groups.items())],
        "shadow_cadence": shadow_totals(labels, eligible),
        "task_skill_reads": read_task_skill_usage(conn, window),
    }
    if sample_size:
        output["label_template_by_observed_outcome"] = {
            outcome: sorted(rows, key=lambda row: hashlib.sha256(str(row["receipt_id"]).encode()).digest())[:sample_size]
            for outcome, rows in sorted(samples.items())
        }
    return output


def read_task_skill_usage(conn: sqlite3.Connection, window: Window) -> dict:
    if "skill_read" not in {row[1] for row in conn.execute("PRAGMA table_info(events)")}:
        return {"observation_available": False, "reason": "schema_has_no_task_skill_receipts"}
    rows = conn.execute("""
        SELECT id,seq,thread_id,turn_id,agent_id,worker_generation,tool_receipt_scope,tool_call_id,
               created_at,skill_read
        FROM events
        WHERE kind='tool_result' AND skill_read IS NOT NULL AND coalesce(err,'')=''
        AND coalesce(source_thread_id,'')='' AND coalesce(source_turn_id,'')=''
        ORDER BY id
    """)
    used: dict[tuple, tuple | None] = {}
    invalid_rows = 0
    for event_id, seq, thread, turn, agent, generation, run, call, created, raw in rows:
        month = window.month(created)
        # Inspect valid identities outside the reporting window as well, so
        # seeing the duplicate after a month boundary cannot start a new count.
        read = object_json(raw) or {}
        catalog, name, revision = (read.get(key) for key in ("catalog", "name", "revision"))
        if (seq is None or seq <= 0 or not all((created, thread, turn, agent, call))
                or not isinstance(catalog, str) or not SCOPE_ID.fullmatch(catalog)
                or not isinstance(name, str) or not SKILL_NAME.fullmatch(name)
                or not isinstance(revision, str) or not SHA256.fullmatch(revision)):
            invalid_rows += int(month is not None)
            continue
        key = (thread, agent, generation or 0, run or "", call, "" if run else turn)
        evidence = (catalog, name, revision)
        if key in used:
            prior = used[key]
            if prior is not None and prior[1] != evidence:
                used[key] = None
            continue
        used[key] = (month, evidence, timestamp(created), event_id, seq)

    groups: defaultdict[tuple[str, str], Counter] = defaultdict(Counter)
    revisions: defaultdict[tuple[str, str], set] = defaultdict(set)
    first = None
    for key, observation in used.items():
        if observation is None:
            continue
        month, (catalog, name, revision), when, event_id, seq = observation
        first = when if first is None else min(first, when)
        if month is None:
            continue
        scope = "library" if catalog == "library" else project_scope(catalog)
        counts = groups[month, scope]
        counts["manager_reads" if key[1] == "manager" else "worker_reads"] += 1
        counts["reads_with_paired_call" if paired_skill_call(conn, key, name, event_id, seq)
               else "reads_without_paired_call"] += 1
        revisions[month, scope].add((name, revision))
    return {
        "observation_available": True,
        "first_retained_receipt_at": first.isoformat() if first else None,
        "prior_or_missing_observations": "unknown",
        "invalid_rows_in_window": invalid_rows,
        "conflicting_identities": sum(observation is None for observation in used.values()),
        "monthly_by_catalog": [{"month": month, "catalog": scope,
                                "distinct_skill_revisions": len(revisions[month, scope]), **counts}
                               for (month, scope), counts in sorted(groups.items())],
    }


def paired_skill_call(conn: sqlite3.Connection, identity: tuple, name: str, event_id: int, seq: int) -> bool:
    thread, agent, generation, run, call, turn = identity
    if run:
        # A worker's executor scope can span turns.
        scope_clause, scope_values = "tool_receipt_scope=?", (run,)
    else:
        scope_clause, scope_values = "turn_id=? AND coalesce(tool_receipt_scope,'')=''", (turn,)
    rows = conn.execute(f"""
        SELECT text FROM events WHERE thread_id=? AND agent_id=?
        AND coalesce(worker_generation,0)=? AND tool_call_id=? AND {scope_clause}
        AND kind='tool_call' AND id<? AND seq<? AND coalesce(err,'')=''
        AND coalesce(source_thread_id,'')='' AND coalesce(source_turn_id,'')=''
        LIMIT 2
    """, (thread, agent, generation, call, *scope_values, event_id, seq)).fetchall()
    if len(rows) != 1 or not isinstance(rows[0][0], str):
        return False
    text = rows[0][0]
    if not text.startswith("skill_view(") or not text.endswith(")"):
        return False
    args = object_json(text[len("skill_view("):-1])
    claimed = args.get("name") if args is not None else None
    return isinstance(claimed, str) and claimed.strip() == name


def skill_parts(document: str) -> tuple[str, str]:
    # Match the leading key/value block interpreted by memory.splitFrontMatter.
    if not document.startswith("---\n"):
        return "", document.strip()
    front, found, body = document[4:].partition("\n---")
    if not found:
        return "", document.strip()
    description = ""
    for line in front.splitlines():
        key, colon, value = line.partition(":")
        if colon and key.strip() == "description":
            description = value.strip()
    if len(description) >= 2 and description[0] == description[-1] == '"':
        description = description[1:-1].replace(r'\"', '"').replace(r'\\', '\\')
    return description, body.strip()


def usage_observation(path: Path) -> tuple[str, int | None, datetime | None]:
    try:
        if path.is_symlink():
            return "unreadable", None, None
        usage = object_json(path.read_bytes())
    except FileNotFoundError:
        return "missing", None, None
    except OSError:
        return "unreadable", None, None
    if usage is None:
        return "unreadable", None, None
    views = usage.get("views", 0)
    if type(views) is not int or not 0 <= views <= (1 << 63) - 1:
        return "unreadable", None, None
    try:
        viewed_at = timestamp(usage["last_viewed_at"]) if usage.get("last_viewed_at") else None
    except (AttributeError, ValueError):
        return "unreadable", None, None
    return "mixed_legacy", views, viewed_at


def catalog_stats(directory: Path, index_limit: int, stale_cutoff: datetime) -> Counter:
    counts = Counter()
    if not directory.exists():
        return counts
    if directory.is_symlink():
        return Counter(skipped_catalog_symlink=1)
    for skill in sorted(directory.iterdir()):
        if skill.is_symlink() or not SKILL_NAME.fullmatch(skill.name) or not skill.is_dir():
            continue
        doc = skill / "SKILL.md"
        try:
            if doc.is_symlink() or not doc.is_file():
                continue
            description, body = skill_parts(doc.read_bytes().decode("utf-8", errors="replace").replace("\r\n", "\n"))
            updated_at = datetime.fromtimestamp(doc.stat().st_mtime, timezone.utc)
        except OSError:
            counts["unreadable_skill_documents"] += 1
            continue
        counts["skills"] += 1
        counts["body_chars"] += len(body)
        if counts["skills"] <= index_limit:
            counts["index_listed"] += 1
            counts["index_chars"] += len(f"- {skill.name} — {description}\n")
        else:
            counts["index_omitted"] += 1
        state, views, last_viewed = usage_observation(skill / "usage.json")
        counts[f"usage_{state}"] += 1
        if state == "missing" or views == 0:
            counts["no_recorded_views"] += 1
        if views is not None:
            counts["mixed_recorded_views"] += views
        if state != "unreadable" and (last_viewed or updated_at) <= stale_cutoff:
            counts["stale_candidates_using_mixed_usage_or_mtime"] += 1
    return counts


def read_catalogs(data_dir: Path, projects: list[tuple[str, bool]], index_limit: int, stale_days: int) -> dict:
    observed_at = datetime.now(timezone.utc)
    stale_cutoff = observed_at - timedelta(days=stale_days)
    roots = [("library", data_dir / "library" / "skills", None)]
    for project_id, enabled in projects:
        if isinstance(project_id, str) and SCOPE_ID.fullmatch(project_id):
            roots.append((project_scope(project_id), data_dir / "projects" / project_id / "memory" / "skills", enabled))
    catalogs, total = [], Counter()
    for scope, root, project_enabled in roots:
        relative = root.relative_to(data_dir)
        parents = [data_dir.joinpath(*relative.parts[:depth]) for depth in range(1, len(relative.parts))]
        counts = Counter(skipped_catalog_symlink=1) if any(path.is_symlink() for path in parents) else catalog_stats(root, index_limit, stale_cutoff)
        total.update(counts)
        catalogs.append({"catalog": scope, "project_memory_enabled": project_enabled, **counts})
    return {
        "observed_at": observed_at.isoformat(), "index_limit_per_catalog": index_limit,
        "stale_days": stale_days, "totals": dict(total), "by_catalog": catalogs,
        "interpretation": "Live snapshot with name-sorted index counts when memory is enabled. "
                          "Usage is mixed and index listing is distinct from actual model exposure.",
    }


def audit(data_dir: Path, window: Window, index_limit: int, stale_days: int, labels: dict, sample_size: int) -> dict:
    uri = (data_dir / "zwai.db").resolve().as_uri() + "?mode=ro"
    with closing(sqlite3.connect(uri, uri=True)) as conn:
        conn.execute("PRAGMA query_only=ON")
        conn.execute("BEGIN")
        history = read_history(conn, window, labels, sample_size)
        projects = [(row[0], bool(row[1])) for row in conn.execute("SELECT id,memory_enabled FROM projects ORDER BY id")]
    return {
        "history_window": {"since_inclusive": window.since.isoformat(), "before_exclusive": window.before.isoformat(),
                           "reporting_timezone": window.zone.key},
        "history": history,
        "live_catalog": read_catalogs(data_dir, projects, index_limit, stale_days),
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--data-dir", required=True, type=Path)
    parser.add_argument("--since", required=True)
    parser.add_argument("--before", required=True)
    parser.add_argument("--timezone", default="UTC")
    parser.add_argument("--index-limit", required=True, type=int, help="resolved skills_index_max from Settings")
    parser.add_argument("--stale-days", type=int, default=90)
    parser.add_argument("--labels", type=Path, help="local JSON array of manually labelled review receipts")
    parser.add_argument("--sample-per-outcome", type=int, default=0, help="include private trace locators for labelling")
    args = parser.parse_args()
    try:
        window = Window(timestamp(args.since), timestamp(args.before), ZoneInfo(args.timezone))
        if window.since >= window.before or args.index_limit <= 0 or args.stale_days <= 0 or args.sample_per_outcome < 0:
            raise ValueError("invalid window, index limit, stale days, or sample count")
        report = audit(args.data_dir.expanduser(), window, args.index_limit, args.stale_days,
                       read_labels(args.labels), args.sample_per_outcome)
    except (OSError, ValueError, sqlite3.Error, ZoneInfoNotFoundError) as exc:
        parser.exit(2, f"skill audit: {exc}\n")
    print(json.dumps(report, ensure_ascii=False, indent=2, sort_keys=True))


if __name__ == "__main__":
    main()
