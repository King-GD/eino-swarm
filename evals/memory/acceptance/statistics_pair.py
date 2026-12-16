"""Paired, case-clustered evaluation of the memory acceptance experiment.

Call summary(primary_rows, expected_cases={id: category, ...}) and separately
summary(longitudinal_rows, expected_cases=...). A row describes a whole task,
including its preparatory sessions. No missing-at-random assumption, retry
selection, token imputation or pooling of the two experiments is performed.
Only a frozen external manifest can detect the loss of *all* rows of a case.
Authenticating receipts and grading produced files are the caller's job.

For change, continuation and multi, constraint_errors is an optional count
of incorrect decision rows. Supply it on every such measurement or on none.
When the required artifact is absent or malformed, the grader must charge
*all* expected decision rows, including unsubmitted ones. Other categories
omit this field or use zero. These counts are independent of critical errors.
"""

import math
import random
import statistics
from collections import Counter

ARMS = ("A", "B", "C")
REPS = (1, 2, 3)
PRIMARY = frozenset({"change", "continuation", "multi", "neutral", "repair"})
DRAWS = 20_000
SEED = 20261214
FIELDS = frozenset({
    "case", "arm", "rep", "category", "passed", "critical",
    "tokens", "repeat_reads", "task_s",
})
CONSTRAINTS = frozenset({"change", "continuation", "multi"})
ERRORS = "constraint_errors"


def _check_row(row):
    if type(row) is not dict or row.keys() - {ERRORS} != FIELDS:
        raise ValueError("missing, unexpected or inconsistent measurement fields")
    case = row["case"]
    if type(case) is not str or not case or case.strip() != case or not case.isprintable():
        raise ValueError("invalid case")
    if type(row["category"]) is not str or row["category"] not in PRIMARY | {"longitudinal"}:
        raise ValueError("unknown category")
    if type(row["arm"]) is not str or row["arm"] not in ARMS:
        raise ValueError("unknown arm")
    if type(row["rep"]) is not int or row["rep"] not in REPS:
        raise ValueError("rep must be an integer from 1 through 3")
    for field in ("passed", "critical"):
        if type(row[field]) is not bool:
            raise ValueError(f"{field} must be boolean")
    if row["passed"] and row["critical"]:
        raise ValueError("critical error marked passed")
    for key in ("tokens", "repeat_reads"):
        if type(row[key]) is not int or not 0 <= row[key] < 2**63:
            raise ValueError(f"invalid {key}")
    if ERRORS in row:
        if type(row[ERRORS]) is not int or not 0 <= row[ERRORS] < 2**63:
            raise ValueError("invalid number of failed constraint decisions")
        if row[ERRORS] and (row["passed"] or row["category"] not in CONSTRAINTS):
            raise ValueError("unexpected failed decisions")
    if row["tokens"] == 0:
        raise ValueError("missing token usage")
    elapsed = row["task_s"]
    if type(elapsed) not in (int, float) or not 0 < elapsed < 2**63:
        raise ValueError("invalid elapsed time")


def _index(rows, expected_cases):
    if type(rows) is not list or not rows or type(rows[0]) is not dict:
        raise ValueError("expected a non-empty list of measurements")
    error_coverage = set()
    matrix = {}
    groups = {}
    for row in rows:
        _check_row(row)
        if row["category"] in CONSTRAINTS:
            error_coverage.add(ERRORS in row)
        case = row["case"]
        if groups.setdefault(case, row["category"]) != row["category"]:
            raise ValueError("category changed within a case")
        key = (row["arm"], row["rep"])
        group = matrix.setdefault(case, {})
        if key in group:
            raise ValueError("duplicate case/arm/repetition")
        group[key] = row
    if len(error_coverage) > 1:
        raise ValueError("missing decision error counts")
    if any(len(x) != len(ARMS) * len(REPS) for x in matrix.values()):
        raise ValueError("incomplete case/arm/repetition matrix")
    if expected_cases is not None and (type(expected_cases) is not dict or groups != expected_cases):
        raise ValueError("cases or categories do not match the frozen manifest")
    categories = set(groups.values())
    if "longitudinal" in categories and len(categories) != 1:
        raise ValueError("longitudinal must be analyzed separately")
    return matrix, groups


def _arm(rows):
    times = [r["task_s"] for r in rows]
    passed = sum(r["passed"] for r in rows)
    constrained = [r for r in rows if r["category"] in CONSTRAINTS]
    return {
        "n": len(rows),
        "passed": passed,
        "rate": passed / len(rows),
        "critical": sum(r["critical"] for r in rows),
        "tokens": sum(r["tokens"] for r in rows),
        "repeat_reads": sum(r["repeat_reads"] for r in rows),
        "constraint_errors": sum(r[ERRORS] for r in constrained)
        if constrained and ERRORS in constrained[0] else None,
        "task_s": math.fsum(times),
        "median_task_s": statistics.median(times),
    }


def _all_arms(matrix, cases):
    return {
        arm: _arm([matrix[case][arm, rep] for case in cases for rep in REPS])
        for arm in ARMS
    }


def _interval(deltas):
    # The resampling unit is a whole task with all paired repetitions intact.
    # Equal case weights because every task has exactly three repetitions.
    rng = random.Random(SEED)
    n = len(deltas)
    simulated = [sum(rng.choices(deltas, k=n)) for _ in range(DRAWS)]
    cuts = statistics.quantiles(simulated, n=40, method="inclusive")
    return [100 * v / (n * len(REPS)) for v in (cuts[0], cuts[-1])]


def _sign_flip(deltas):
    # Independent B/C swaps *by case*. Zero case effects duplicate both the
    # numerator and denominator and hence can be dropped. No mid-p adjustment.
    observed = abs(sum(deltas))
    counts = Counter({0: 1})
    for d in deltas:
        if not d:
            continue
        updated = Counter()
        for value, count in counts.items():
            updated[value + d] += count
            updated[value - d] += count
        counts = updated
    tail = sum(count for value, count in counts.items() if abs(value) >= observed)
    total = sum(counts.values())
    return {"two_sided_p": tail / total, "tail": tail, "assignments_nonzero": total}


def _paired(matrix, cases):
    details = {}
    for case in cases:
        cell = matrix[case]
        c_wins, b_wins, both_pass, both_fail = [], [], [], []
        new_errors, removed_errors = [], []
        for rep in REPS:
            b, c = cell["B", rep], cell["C", rep]
            if b["passed"] == c["passed"]:
                (both_pass if c["passed"] else both_fail).append(rep)
            else:
                (c_wins if c["passed"] else b_wins).append(rep)
            if b["critical"] != c["critical"]:
                (new_errors if c["critical"] else removed_errors).append(rep)
        details[case] = {
            "C_wins": c_wins, "B_wins": b_wins,
            "both_pass": both_pass, "both_fail": both_fail,
            "new_critical": new_errors, "resolved_critical": removed_errors,
            "delta_passed": len(c_wins) - len(b_wins),
            "delta_critical": len(new_errors) - len(removed_errors),
        }
    deltas = [v["delta_passed"] for v in details.values()]
    counts = {
        key: sum(len(v[key]) for v in details.values())
        for key in ("C_wins", "B_wins", "both_pass", "both_fail", "new_critical", "resolved_critical")
    }
    return {
        "comparison": "C-B",
        "n_pairs": len(cases) * len(REPS),
        "delta_pp": 100 * sum(deltas) / (len(cases) * len(REPS)),
        "delta_critical": counts["new_critical"] - counts["resolved_critical"],
        "rep_counts": counts,
        "case_counts": {
            "C_wins": sum(d > 0 for d in deltas),
            "B_wins": sum(d < 0 for d in deltas),
            "ties": deltas.count(0),
            "new_critical": sum(bool(v["new_critical"]) for v in details.values()),
            "resolved_critical": sum(bool(v["resolved_critical"]) for v in details.values()),
            "net_more_critical": sum(v["delta_critical"] > 0 for v in details.values()),
        },
        "by_case": details,
        "ci95_pp": _interval(deltas),
        "bootstrap": {"unit": "case", "draws": DRAWS, "seed": SEED, "method": "percentile"},
        "sign_flip": _sign_flip(deltas),
    }


def _reduction(b, c, percent):
    # A zero denominator is not a 100% improvement, even for zero vs zero.
    measurable = b is not None and b > 0
    return {
        "B": b, "C": c,
        "required_percent": percent,
        "reduction_percent": 100 * (b - c) / b if measurable else None,
        "met": 100 * (b - c) >= percent * b if measurable else None,
    }


def summary(rows, *, expected_cases=None):
    """Return JSON primitives. Positive delta_pp favors C, in percentage points.

    Rows have exactly the fields in FIELDS plus, optionally, a separately
    graded constraint_errors count for the three decision categories. An incomplete suite
    cannot satisfy the primary gate. A new paired critical error cannot be
    offset by fixing another one. The two reduction targets are descriptive
    secondary checks and never override the primary outcome.
    """
    matrix, groups = _index(rows, expected_cases)
    cases = sorted(matrix)
    arms = _all_arms(matrix, cases)
    categories = {
        name: _all_arms(matrix, [case for case in cases if groups[case] == name])
        for name in sorted(set(groups.values()))
    }
    b, c = arms["B"], arms["C"]
    paired = _paired(matrix, cases)
    neutral = categories.get("neutral")
    checks = {
        "gain_at_least_5pp": 100 * (c["passed"] - b["passed"]) >= 5 * b["n"],
        "positive_lower_bound": paired["ci95_pp"][0] > 0,
        "no_new_critical": paired["rep_counts"]["new_critical"] == 0,
        "neutral_no_regression": neutral["C"]["passed"] >= neutral["B"]["passed"] if neutral else None,
        "token_budget": 10 * c["tokens"] <= 11 * b["tokens"],
    }
    return {
        "scope": "longitudinal" if "longitudinal" in categories else "primary",
        "cases": len(cases),
        "reps": len(REPS),
        "manifest_checked": expected_cases is not None,
        "arms": arms,
        "categories": categories,
        "paired": paired,
        "token_ratio_C_B": c["tokens"] / b["tokens"],
        "gates": {
            **checks,
            "primary_met": all(checks.values()) if categories.keys() == PRIMARY else None,
        },
        "secondary": {
            "repeat_reads": _reduction(b["repeat_reads"], c["repeat_reads"], 20),
            "constraint_errors": _reduction(
                b["constraint_errors"], c["constraint_errors"], 30
            ),
        },
    }
