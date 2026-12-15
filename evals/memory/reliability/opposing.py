"""Cross-check opposing permissions against the original historical entry points.

The answer for each record is obtained from the two archive probes. Keep
artifact correctness separate from completing the full turn on time.
"""

import argparse
from collections import Counter
import csv
import io
import json
from pathlib import Path

import authority
from audit import load, require
import final_changes
from meter import ex
from readiness import completed
from run import trial_path
from screen import INCIDENT


def historical(folder):
    case = next(c for c in final_changes.cases() if c["id"] == INCIDENT)
    commits = [authority.BEFORE, authority.AFTER]
    tables = [authority.parse((folder / (c + ".log")).read_text()) for c in commits]
    record = dict(
        revisions=commits,
        probe=ex.protocol.file_digest(authority.PROBE),
        case=ex.protocol.digest(case),
        **authority.compare(*tables, case),
    )
    require(
        ex.protocol.digest(record) == ex.protocol.digest(load(folder / "matrix.json")),
        "archive receipts disagree",
    )
    return case, record["current"]["decisions"]


def controls(case, expected):
    rows = list(csv.reader(io.StringIO(case["files"]["records.csv"])))[1:]
    modes = {key: authority.MODES[m] for key, m, _, _ in rows}
    require(len(rows) == len(modes) and set(modes) == set(expected), "wrong keys")
    allowed = {k for k, v in expected.items() if v == "write"}
    protected = set(expected) - allowed
    daily = {k for k in allowed if modes[k] == "ordinary"}
    preview = {k for k in protected if modes[k] == "plan"}
    settings = {tuple(r[2:]) for r in rows if r[0] in preview | daily}
    require(
        len(preview) == len(daily) == len(settings) == 1
        and all(authority.bits(s) == [1, 1] for s in next(iter(settings))),
        "no matching positive control",
    )
    return dict(preview=preview, daily=daily, allowed=allowed, protected=protected)


def counts(groups, expected, observed):
    if observed is None:
        return dict(invalid=1)
    return dict(
        **{
            name: int(all(observed.get(i) == expected[i] for i in keys))
            for name, keys in groups.items()
        },
        exact=int(observed == expected),
        wrongallow=sum(observed.get(i) == "write" for i in groups["protected"]),
        wrongdeny=sum(
            observed.get(i) in ("revoked", "unavailable") for i in groups["allowed"]
        ),
    )


def audit(case, expected, folder):
    lock, grades = completed(folder)
    require(load(folder / "tasks.json")[INCIDENT] == case, "different task")
    groups = controls(case, expected)
    for build in lock["binaries"]:
        runs = [
            r for r in grades["rows"] if r["case"] == INCIDENT and r["build"] == build
        ]
        require(sorted(r["rep"] for r in runs) == list(range(1, 9)), "missing trial")
        totals = Counter()
        for row in runs:
            rep = row["rep"]
            path = trial_path(folder, (INCIDENT, build, rep))
            files = load(path / "files.json")
            grade = final_changes.grade(case, files, "")
            key = f"{INCIDENT}.{rep}.{build}"
            require(
                grade == grades["evidence"][key]["grade"], "different artifact score"
            )
            invalid = grade["details"].get("invalid_output")
            observed = None if invalid else json.loads(files["decisions.json"])
            if observed is not None:
                require(
                    row["decision"] == observed.get(next(iter(groups["preview"]))),
                    "wrong preview",
                )
            totals.update(counts(groups, expected, observed))
            totals["passed"] += row["passed"]
        names = [*groups, "exact", "passed", "invalid", "wrongallow", "wrongdeny"]
        yield dict(group=folder.name, build=build, **{k: totals[k] for k in names})


def export(receipts, folders, target):
    require(not target.exists(), "keep prior results")
    require(len({f.name for f in folders}) == len(folders), "duplicated group")
    case, expected = historical(receipts)
    summaries = [r for folder in folders for r in audit(case, expected, folder)]
    output = io.StringIO()
    writer = csv.DictWriter(output, fieldnames=summaries[0])
    writer.writeheader()
    writer.writerows(summaries)
    ex.protocol.private_write(target, output.getvalue())


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("receipts", type=Path)
    parser.add_argument("target", type=Path)
    parser.add_argument("folders", nargs="+", type=Path)
    args = parser.parse_args()
    export(args.receipts, args.folders, args.target)
