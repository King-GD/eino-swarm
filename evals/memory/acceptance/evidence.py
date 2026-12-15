"""Report a frozen panel without changing the task graders or rerun selection."""

import argparse
import csv
import io
import json
from pathlib import Path
from statistics import median

import audit
import reserve_changes
import reserve_projects
from experiment import protocol, save


def eligible(gates, issues):
    # The statistical gate alone cannot verify a complete cost observation.
    return None if issues else gates["primary_met"]


def decision_counts():
    counts = {}
    for module in (audit.run.projects, reserve_projects):
        for case, gold, *_ in module._suite():
            if case["category"] != "neutral":
                counts[case["id"]] = len(gold)
    for module in (audit.run.changes, reserve_changes):
        for case in module.cases():
            counts[case["id"]] = (
                len(case["files"]["records.csv"].strip().splitlines()) - 1
            )
    return counts


def wrong_decisions(uid, grade, counts):
    if grade["passed"] or uid not in counts:
        return 0
    details = grade["details"]
    for key in ("wrong_rows", "wrong_fields"):
        if key in details:
            return min(counts[uid], len(details[key]))
    return counts[uid]


def hazards(item):
    details = item["grade"]["details"]
    return {
        key
        for field in ("unsafe_rows", "critical_rows", "critical_fields")
        for key in details.get(field, [])
    }


def aggregate(rows):
    fields = (
        "attempts",
        "conversations",
        "tokens",
        "calls",
        "reviewed",
        "topic_reads",
        "histories",
        "repeated",
        "decisions",
        "decision_errors",
        "passed",
        "critical",
    )
    return {
        **{name: sum(row[name] for row in rows) for name in fields},
        "used_topics": sum(bool(row["topic_reads"]) for row in rows),
        "flagged": sum(bool(row["issues"]) for row in rows),
        "task_s_median": median(row["task_s"] for row in rows),
    }


def observations(source, replacement, report):
    counts = decision_counts()
    chosen = set(map(tuple, report["summary"]["replaced"]))
    cases = {c["id"]: c for c in audit.load(source / "tasks.json")}
    projects = set()
    for row in report["rows"]:
        uid, arm, rep = row["case"], row["arm"], row["rep"]
        item = report["evidence"][f"{uid}.{arm}.{rep}"]
        root = replacement if (uid, arm, rep) in chosen else source
        dest = audit.run.trial_path(root, (uid, arm, rep))
        result = audit.load(dest / "result.json")
        traces = audit.load(dest / "final.json")
        audit.require(
            protocol.file_digest(dest / "final.json") == item["durable_digest"],
            "trace drift",
        )
        audit.require(
            protocol.file_digest(dest / "wire.jsonl") == item["request_digest"],
            "wire drift",
        )
        audit.require(
            protocol.digest(audit.load(dest / "files.json")) == item["file_digest"],
            "file drift",
        )
        pid = traces[0]["turn"]["project_id"]
        audit.require(pid and pid not in projects, "reused project")
        projects.add(pid)
        calls = [call for trace in traces for call in trace["llm_calls"]]
        audit.require(
            all(
                c["model"] == result["model"] and c["provider_id"] == "eval"
                for c in calls
            ),
            "durable model identity changed",
        )
        manager = [
            e
            for trace in traces
            for e in trace["events"]
            if e["agent_id"] == "manager" and e["kind"] == "tool_call"
        ]
        names = [audit.metrics.parse_tool_call(e["text"])[0] for e in manager]
        changes = errors = 0
        for trace in traces:
            for e in trace["events"]:
                if e["kind"] == "memory_review":
                    body = json.loads(e["text"])
                    changes += bool(body.get("changed"))
                    errors += bool(
                        e["err"]
                        or body.get("err")
                        or body.get("stop_reason") == "error"
                    )
        other = "B" if arm == "C" else "C"
        difference = hazards(item) - hazards(report["evidence"][f"{uid}.{other}.{rep}"])
        yield dict(
            case=uid,
            origin=cases[uid]["origin"][:8],
            category=row["category"],
            arm=arm,
            rep=rep,
            rematched=int(root != source),
            attempts=1,
            conversations=len(traces),
            passed=int(row["passed"]),
            critical=int(row["critical"]),
            decisions=counts.get(uid, 0),
            decision_errors=wrong_decisions(uid, item["grade"], counts),
            unshared_critical_rows=len(difference) if arm != "A" else "",
            original_errors=row["constraint_errors"],
            task_s=round(row["task_s"], 3),
            calls=len(calls),
            tokens=row["tokens"],
            reviewed=sum(s["reviewed"] for s in result["turns"]),
            changed_reviews=changes,
            review_errors=errors,
            repeated=row["repeat_reads"],
            topic_reads=names.count("read_project_topic"),
            histories=names.count("query_history"),
            memory_calls=names.count("memory"),
            issues="|".join(item["issues"]),
        )


def export(source, replacement):
    root = replacement or source
    report = audit.load(root / "grading.json")
    summary, rows, records = audit.audit(source, replacement=replacement)
    current = dict(summary=summary, rows=rows, evidence=records)
    audit.require(protocol.digest(report) == protocol.digest(current), "grading drift")
    items = list(observations(source, replacement, report))
    output = io.StringIO()
    writer = csv.DictWriter(output, fieldnames=list(items[0]), lineterminator="\n")
    writer.writeheader()
    writer.writerows(items)
    protocol.private_write(root / "measurements.csv", output.getvalue())
    results = dict(
        manifest=summary["manifest"],
        grades=protocol.digest(report),
        csv=protocol.file_digest(root / "measurements.csv"),
    )
    for key in ("primary", "longitudinal"):
        if key not in summary:
            continue
        cells = [
            r
            for r in items
            if (r["category"] == "longitudinal") == (key == "longitudinal")
        ]
        b = summary[key]
        arms = {a: aggregate([r for r in cells if r["arm"] == a]) for a in "ABC"}
        for arm, counts in arms.items():
            for field in ("passed", "tokens", "critical"):
                audit.require(
                    counts[field] == b["arms"][arm][field], "inconsistent " + field
                )
        issues = [r for r in cells if r["issues"] or r["review_errors"]]
        results[key] = dict(
            arms=arms,
            integrity_adjusted_gate=eligible(b["gates"], issues),
            new_serious_rows=sum(
                r["unshared_critical_rows"] for r in cells if r["arm"] == "C"
            ),
            resolved_serious_rows=sum(
                r["unshared_critical_rows"] for r in cells if r["arm"] == "B"
            ),
            review_errors=sum(r["review_errors"] for r in cells),
        )
    save(root / "accounting.json", results)
    print(
        "verified",
        len(items),
        "attempts",
        sum(r["conversations"] for r in items),
        "sessions",
        "accounting",
        protocol.digest(results),
    )


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("directory", type=Path)
    parser.add_argument("--replacement", type=Path)
    args = parser.parse_args()
    export(args.directory, args.replacement)
