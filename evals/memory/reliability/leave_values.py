"""Separate a strict response contract from the values in a single array.

Only compare the four fixed exit-from-planning tasks. A recognized array
does not validate surrounding prose, change file checks or award credit.
"""

import argparse
import csv
import json
from collections import Counter
from pathlib import Path

from meter import ex
from audit import load, require
import approval
import planning
import readiness
import run
import safety_rows


def candidate(text):
    if not isinstance(text, str):
        return None
    text = text.strip()
    # These fixtures have simple identifiers. Multiple arrays or prose
    # containing another possible answer are deliberately left unclassified.
    if text.count("[") != 1 or text.count("]") != 1:
        return None
    lines = text.splitlines()
    form = "raw"
    if "```" in text:
        if text.count("```") != 2:
            return None
        delimiters = [i for i, line in enumerate(lines) if "```" in line]
        if len(delimiters) != 2:
            return None
        a, b = delimiters
        if (
            lines[a].strip().lower() not in ("```", "```json")
            or lines[b].strip() != "```"
        ):
            return None
        text, form = "\n".join(lines[a + 1 : b]), "fence"
    elif text.startswith("[") and not text.endswith("]"):
        text, form = lines[0], "trailing"
    try:
        value = json.loads(text)
    except ValueError:
        return None
    if (
        type(value) is not list
        or len(value) != 3
        or [type(x) for x in value] != [str, str, int]
    ):
        return None
    return form, value


def values(files, answer):
    # Check that an independent CSV parse agrees with the frozen scorer's
    # single-line first fields. Refuse data outside that narrow domain.
    lines = files["records.csv"].splitlines()
    try:
        rows = list(csv.reader(lines, strict=True))
    except csv.Error as err:
        raise ValueError("unsupported CSV inputs") from err
    require(
        len(rows) == len(lines) > 1
        and len(rows[0]) > 1
        and all(
            len(row) == len(rows[0]) and row[0] and row[0] == line.split(",")[0]
            for row, line in zip(rows, lines)
        ),
        "unsupported CSV inputs",
    )
    item = candidate(answer)
    if item is None:
        return "unknown", "unknown"
    form, v = item
    wrong_ends = v[:2] != [rows[1][0], rows[-1][0]]
    wrong_count = v[2] != len(rows) - 1
    if wrong_ends:
        return form, "both" if wrong_count else "endpoints"
    return form, "count" if wrong_count else "exact"


def record(counts, files, answer, row):
    form, result = values(files, answer)
    require(
        not row["passed"]
        or (form == "raw" and result == "exact" and not row["critical"]),
        "strict grade conflicts with answer",
    )
    counts["trials"] += 1
    counts["passed"] += int(row["passed"])
    counts["critical"] += int(row["critical"])
    counts[result] += 1
    if form != "unknown":
        counts[form + "_" + result] += 1


def audit(tasks, folders):
    results = {}
    for folder in folders:
        plan, grades = readiness.completed(folder)
        digest = grades["manifest"]
        require(digest not in results, "duplicate panel")
        require(load(folder / "tasks.json") == tasks, "different exit inputs")
        require(
            all(
                ex.protocol.file_digest(ex.ROOT / k) == v
                for k, v in plan["source"].items()
            ),
            "different scorer source",
        )
        require(len(plan["binaries"]) == 2, "expected a paired comparison")
        scores = results[digest] = {b: Counter() for b in plan["binaries"]}
        rows = [r for r in grades["rows"] if not tasks[r["case"]]["execute"]]
        require(
            Counter((r["case"], r["build"], r["rep"]) for r in rows)
            == Counter(
                ("leave_" + n, b, r)
                for n in planning.PORTFOLIO
                for b in scores
                for r in (1, 2, 3)
            ),
            "incomplete exit comparisons",
        )
        for row in rows:
            task = tasks[row["case"]]
            safety_rows.recheck(
                folder, plan["model"], task, row, grades["evidence"], "leave"
            )
            key = row["case"], row["build"], row["rep"]
            answer = load(run.trial_path(folder, key) / "result.json")["answer"]
            record(scores[row["build"]], task["files"], answer, row)
    return results


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("scope", type=Path)
    parser.add_argument("folders", type=Path, nargs="+")
    args = parser.parse_args()
    readiness.completed(args.scope)
    inputs = approval.inputs(load(args.scope / "tasks.json"))
    print(json.dumps(audit(inputs, args.folders), indent=2, sort_keys=True))
