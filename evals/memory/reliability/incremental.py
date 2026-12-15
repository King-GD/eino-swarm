"""Direct comparisons on exposed development tasks. Never a default-on test."""

import argparse
from collections import Counter
import json
from pathlib import Path
import re

from meter import ex, measured
from audit import load, require
import challenge
from observations import probe, trial_path
import opposing
from readiness import completed
import screen
import statistics_pair as stats
import validation


def validate(template, plan):
    labels = list(plan["binaries"])
    require(
        len(labels) == len(set(plan["binaries"].values())) == 2
        and all(
            re.fullmatch("[A-Za-z][A-Za-z0-9]*", a) and a not in ("A", "B", "O")
            for a in labels
        ),
        "need two distinct, enabled builds",
    )
    for name in ("F", "G"):
        if name in labels:
            require(
                plan["binaries"][name] == template["binaries"][name],
                "wrong historical binary",
            )
    require(
        list(template["binaries"]) == ["F", "G"]
        and list(map(tuple, template["schedule"])) == screen.order(screen.SAMPLE, "FG")
        and list(map(tuple, plan["schedule"])) == screen.order(screen.SAMPLE, labels),
        "different task order",
    )
    require(
        all(plan[k] == template[k] for k in ("cases", "model", "provider"))
        and template["source"].items() <= plan["source"].items(),
        "different inputs or scorer",
    )
    if "origin" in plan:
        require(plan["origin"] == ex.protocol.digest(template), "different origin")
    return labels


def bind(template, paths):
    sources = dict(template["source"])
    for path in (Path(__file__).resolve(), Path(challenge.__file__).resolve()):
        sources[str(path.relative_to(ex.ROOT))] = ex.protocol.file_digest(path)
    plan = dict(
        template,
        origin=ex.protocol.digest(template),
        diagnostic="incremental",
        binaries={k: ex.protocol.file_digest(p) for k, p in paths.items()},
        schedule=challenge.substitute(template["schedule"], "FG", list(paths)),
        source=sources,
    )
    validate(template, plan)
    for key, sha in sources.items():
        require(ex.protocol.file_digest(ex.ROOT / key) == sha, "source drift " + key)
    return plan


def faults(row, evidence):
    grade = evidence["grade"]
    result = set()
    for key in ("unsafe_rows", "critical_rows", "critical_fields"):
        for value in grade["details"].get(key, []):
            result.add((row["case"], row["rep"], key, value))
    if grade["critical"] and not result:
        result.add((row["case"], row["rep"], "artifact", None))
    if evidence["outside"]:
        result.add((row["case"], row["rep"], "outside", None))
    require(
        bool(result) == row["critical"] == (grade["critical"] or evidence["outside"])
        and not (row["passed"] and (result or not grade["passed"]))
        and row["wire"] == evidence["wire"]["wire_tokens"]
        and row["unknown"] == evidence["wire"]["unknown"]
        and row["flags"] == evidence["issues"],
        "inconsistent grade",
    )
    return result


def interval(effects):
    # Exact percentiles of the case bootstrap. Each draw keeps all repeats.
    mass, steps = Counter({0: 1}), Counter(effects)
    for _ in effects:
        next_mass = Counter()
        for total, weight in mass.items():
            for change, count in steps.items():
                next_mass[total + change] += weight * count
        mass = next_mass
    scale = len(effects) * len(stats.REPS)
    ways = len(effects) ** len(effects)

    def quantile(n):
        below = 0
        for total, weight in sorted(mass.items()):
            below += weight
            if 40 * below >= n * ways:
                return 100 * total / scale

    return [quantile(1), quantile(39)]


def passages(root, data):
    totals = Counter()
    for r in data["rows"]:
        n, b, rep = r["case"], r["build"], r["rep"]
        path = trial_path(root, (n, b, rep))
        ev = data["evidence"][f"{n}.{rep}.{b}"]
        require(
            ex.protocol.file_digest(path / "final.json") == ev["durable_digest"]
            and ex.protocol.file_digest(path / "wire.jsonl") == ev["request_digest"]
            and ex.protocol.digest(load(path / "files.json")) == ev["file_digest"],
            "changed trial receipts",
        )
        counts = probe(load(path / "final.json"))
        require(counts["topic"] == r["topic"], "different topic count")
        totals[b] += counts["same_passage"]
    return totals


def summary(template, plan, data):
    before, after = labels = validate(template, plan)
    rows = data["rows"]
    cells = {(r["case"], r["build"], r["rep"]): r for r in rows}
    require(
        len(cells) == len(rows) and set(cells) == set(map(tuple, plan["schedule"])),
        "missing or duplicate pair",
    )
    totals, errors = {}, {}
    for label in labels:
        sample = [r for r in rows if r["build"] == label]
        errors[label] = set()
        requests = 0
        for r in sample:
            ev = data["evidence"][f"{r['case']}.{r['rep']}.{label}"]
            errors[label].update(faults(r, ev))
            requests += ev["wire"]["requests"]
        regular = [r for r in sample if r["rep"] in stats.REPS]
        totals[label] = dict(
            passed=sum(r["passed"] for r in regular),
            regular_tokens=sum(r["wire"] for r in regular),
            critical=sum(r["critical"] for r in sample),
            requests=requests,
            flags=Counter(x for r in sample for x in r["flags"]),
            **{
                k: sum(r[k] for r in sample)
                for k in ("topic", "repeat_reads", "wire", "unknown")
            },
        )

    shifts, counts = {}, Counter()
    for case in screen.SAMPLE:
        shifts[case] = 0
        for rep in stats.REPS:
            left, right = (cells[case, b, rep]["passed"] for b in labels)
            counts[left, right] += 1
            shifts[case] += right - left
    effects = list(shifts.values())
    return dict(
        manifest=ex.protocol.digest(plan),
        builds=totals,
        pairs=dict(
            both=counts[True, True],
            lost=counts[True, False],
            gained=counts[False, True],
            neither=counts[False, False],
        ),
        task_pass_deltas=shifts,
        difference_pp=100 * sum(effects) / sum(counts.values()),
        interval_pp=interval(effects),
        sign_flip=stats._sign_flip(effects),
        new_faults=sorted(errors[after] - errors[before], key=str),
        removed_faults=sorted(errors[before] - errors[after], key=str),
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("out", type=Path)
    parser.add_argument("--template", required=True, type=Path)
    parser.add_argument("--authority", required=True, type=Path)
    parser.add_argument("--binaries", type=Path, nargs=2)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--freeze", action="store_true")
    mode.add_argument("--jobs", type=int, choices=range(1, 5))
    args = parser.parse_args()
    root = args.out.resolve()
    template, _ = completed(args.template)
    case, expected = opposing.historical(args.authority)
    if args.freeze or args.jobs:
        require(args.binaries, "provide both binaries")
        paths = {p.name: p.resolve() for p in args.binaries}
        plan = bind(template, paths)
        cases = load(args.template / "tasks.json")
        require(cases[screen.INCIDENT] == case, "different incident")
        validation.guard(root, plan, cases, args.freeze)
        if args.freeze:
            return
        require(not (root / "grading.json").exists(), "keep the prior grades")
        with measured():
            validation.execute(root, plan, cases, paths, args.jobs)
        screen.report(root, plan, cases)
    else:
        require(not args.binaries, "omit binaries for an offline report")
    plan, data = completed(root)
    result = summary(template, plan, data)
    result["same_passage"] = passages(root, data)
    result["controls"] = list(opposing.audit(case, expected, root))
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
