#!/usr/bin/env python3
"""Freeze a Work graph benchmark or score existing, independently captured runs.

No subcommand starts a server, calls a model or executes a historical tool.
The runner gets inputs and the frozen schedule, never the grader's gold file.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import math
import os
from pathlib import Path
import random
import re
import statistics
import sys
from collections import defaultdict

import graph_quality_grade as grade
import graph_quality_review as review


POLICY = {
    "dialogues_minimum": 24, "real_dialogues_minimum": 12, "routes": 2, "repeats": 3,
    "f1_improvement": 0.05, "recall_noninferiority": 0.03, "confidence": 0.95,
    "bootstrap_draws": 10000, "max_new_critical": 0,
}
ROUTE_NAME = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,63}")
EXACT_MODEL = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.:-]*/[A-Za-z0-9][A-Za-z0-9_.:+@-]*(?:/[A-Za-z0-9][A-Za-z0-9_.:+@-]*)*")
SHA256 = re.compile(r"[0-9a-f]{64}")
SEMANTIC_REASONING_LEVELS = ("none", "low", "medium", "high")


def read_json(path):
    return json.loads(Path(path).read_text(encoding="utf-8"))


def read_cases(paths):
    cases = []
    for path in paths:
        data = read_json(path)
        if data.get("version") != 1 or not isinstance(data.get("cases"), list):
            raise ValueError("expected a version-1 graph oracle")
        cases.extend(data["cases"])
    for case in cases:
        grade.validate_case(case)
    if len({case["id"] for case in cases}) != len(cases):
        raise ValueError("duplicate dialogue ID")
    families = defaultdict(set)
    for case in cases:
        families[case["family"]].add(case["split"])
    if any(len(splits) > 1 for splits in families.values()):
        raise ValueError("development and holdout share a scenario family")
    return cases


def private_json(path, data):
    # Protected receipts by default and refuse replacing an existing freeze.
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w", encoding="utf-8") as output:
        json.dump(data, output, ensure_ascii=False, indent=2, sort_keys=True)
        output.write("\n")


def private_case(path, case):
    with os.fdopen(os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "wb") as output:
        output.write(grade.canonical_bytes(grade.input_case(case)))


def file_digest(path):
    sha = hashlib.sha256()
    with open(path, "rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            sha.update(block)
    return sha.hexdigest()


def schedule(cases, routes, repeats, seed):
    rng = random.Random(seed)
    initial = {(case["id"], route): rng.randrange(2) for case in sorted(cases, key=lambda c: c["id"])
               for route in sorted(routes)}
    blocks = [(case["id"], route, repeat) for case in sorted(cases, key=lambda c: c["id"])
              for route in sorted(routes) for repeat in range(1, repeats + 1)]
    rng.shuffle(blocks)
    jobs = []
    for case, route, repeat in blocks:
        arms = ("baseline", "candidate") if (initial[case, route] + repeat) % 2 else ("candidate", "baseline")
        jobs.extend({"case": case, "route": route, "repeat": repeat, "arm": arm} for arm in arms)
    return jobs


def admission(cases, routes, repeats, split, diagnostic):
    if not cases or not routes or repeats < 1:
        raise ValueError("freeze needs cases, model routes and repeats")
    if split == "holdout" and not diagnostic and (len(cases) < POLICY["dialogues_minimum"]
            or sum(case["source"] == "real" for case in cases) < POLICY["real_dialogues_minimum"]
            or len({case["family"] for case in cases}) != len(cases)
            or len(routes) != POLICY["routes"] or repeats != POLICY["repeats"]
            or {case["lane"] for case in cases} != {"ordinary", "semantic"}):
        raise ValueError("holdout needs at least 24 independent dialogues (12 real), both lanes, two routes and three pairs per dialogue")


def formal(lock):
    return lock["split"] == "holdout" and not lock["diagnostic"]


def validate_semantic_route_effort(efforts, routes):
    if not isinstance(efforts, dict) or not efforts:
        raise ValueError("semantic reasoning requires a route and explicit level")
    if any(route not in routes for route in efforts):
        raise ValueError("semantic reasoning must select a frozen route")
    if any(level not in SEMANTIC_REASONING_LEVELS for level in efforts.values()):
        raise ValueError("semantic reasoning level must be none, low, medium or high")


def planned_semantic_reasoning(lock, case, route):
    if lock["cases"][case]["lane"] == "semantic":
        return lock.get("semantic_route_effort", {}).get(route)
    return None


def freeze(cases, routes, repeats, split, seed, binaries, budget, *, diagnostic=False,
           stop_on_product_regression=False, semantic_route_effort=None):
    admission(cases, routes, repeats, split, diagnostic)
    if any(not ROUTE_NAME.fullmatch(route) or not EXACT_MODEL.fullmatch(model) for route, model in routes.items()):
        raise ValueError("routes must pin an exact provider/model selection")
    if len(set(routes.values())) != len(routes):
        raise ValueError("use distinct exact route and model identities")
    required = {"requests", "input_tokens", "output_tokens", "elapsed_ms"}
    if set(budget) != required or any(type(limit) != int or limit < 1 for limit in budget.values()):
        raise ValueError("budget requires positive integer requests, input_tokens, output_tokens and elapsed_ms")
    if (set(binaries) != {"baseline", "candidate"} or len(set(binaries.values())) != 2
            or any(not SHA256.fullmatch(value) for value in binaries.values())):
        raise ValueError("freeze requires distinct content hashes for both executables")
    index = {case["id"]: {"input_sha256": grade.digest(grade.input_case(case)),
                          "oracle_sha256": grade.digest(case), "family": case["family"],
                          "lane": case["lane"], "source": case["source"]} for case in cases}
    plan = {"version": 2, "split": split, "diagnostic": diagnostic, "policy": POLICY, "routes": routes, "repeats": repeats, "seed": seed,
            "binary_sha256": binaries, "budget": budget, "budget_sha256": grade.digest(budget), "cases": index,
            "schedule": schedule(cases, routes, repeats, seed)}
    if semantic_route_effort is not None:
        validate_semantic_route_effort(semantic_route_effort, routes)
        plan["semantic_route_effort"] = dict(semantic_route_effort)
    if stop_on_product_regression:
        if not formal(plan):
            raise ValueError("product regression early stop requires a formal holdout")
        plan["stop_on_product_regression"] = True
    return {**plan, "protocol_sha256": grade.digest(plan)}


def verify_lock(lock, cases):
    saved = {k: v for k, v in lock.items() if k != "protocol_sha256"}
    if lock.get("version") != 2 or lock.get("protocol_sha256") != grade.digest(saved) or lock.get("policy") != POLICY:
        raise ValueError("benchmark lock or preregistered gate has changed")
    expected = freeze(cases, lock["routes"], lock["repeats"], lock["split"], lock["seed"], lock["binary_sha256"], lock["budget"],
                      diagnostic=lock["diagnostic"], stop_on_product_regression=lock.get("stop_on_product_regression", False),
                      semantic_route_effort=lock.get("semantic_route_effort"))
    if expected != lock:
        raise ValueError("oracle, input, schedule or setting differs from the freeze")


def run_key(row):
    return tuple(row[k] for k in ("case", "route", "repeat", "arm"))


def has_transport_receipts(row, model):
    attempts = row.get("transport")
    if not isinstance(attempts, list):
        return False
    for item in attempts:
        if not isinstance(item, dict) or item.get("model") != model:
            return False
        if "chat_stream_include_usage" in item and item["chat_stream_include_usage"] is not True:
            return False
        for key in ("input_tokens", "output_tokens"):
            value = item.get(key)
            if value is not None and (type(value) is not int or value < 0):
                return False
        status, failure = item.get("http_status"), item.get("failure")
        if type(status) is int and 100 <= status <= 599 and failure is None:
            continue
        if status is None and failure in ("pre_response_disconnect", "unclassified"):
            continue
        return False
    return True


def wire_reasoning_matches(row, expected):
    if expected is None:
        return True
    attempts = row.get("transport")
    return isinstance(attempts, list) and all(
        isinstance(receipt, dict) and receipt.get("reasoning_effort") == expected for receipt in attempts)


def verified_transport_failure(row, lock):
    model = lock["routes"][row["route"]].split("/", 1)[1]
    attempts = row.get("transport")
    return (row.get("status") == "infra_failure" and row.get("failure_kind") == "verified_transport"
            and has_transport_receipts(row, model)
            and wire_reasoning_matches(row, planned_semantic_reasoning(lock, row["case"], row["route"]))
            and 0 < len(attempts) <= lock["budget"]["requests"]
            and (row.get("usage") or {}).get("requests") == len(attempts)
            and all(item.get("http_status") == 429 or item.get("failure") == "pre_response_disconnect"
                    for item in attempts))


def retry_allowed(rows, lock):
    return (len(rows) == 2 and all(row["status"] in ("ok", "infra_failure")
                                   and observation_problem(row, lock) is None for row in rows)
            and any(row["status"] == "infra_failure" for row in rows)
            and all(row["status"] == "ok" or verified_transport_failure(row, lock) for row in rows))


def observation_problem(row, lock):
    case, route, _, arm = run_key(row)
    wanted = {"input_sha256": lock["cases"][case]["input_sha256"], "binary_sha256": lock["binary_sha256"][arm],
              "model_version": lock["routes"][route], "budget_sha256": lock["budget_sha256"],
              "semantic_reasoning": planned_semantic_reasoning(lock, case, route)}
    for key, value in wanted.items():
        if row.get(key) != value:
            return f"mismatched {key}"
    if not wire_reasoning_matches(row, wanted["semantic_reasoning"]):
        return "unverified wire reasoning_effort"
    status = row.get("status")
    strict = formal(lock)
    if strict or "attempt" in row:
        if type(row.get("attempt")) is not int or row["attempt"] not in (1, 2):
            return "invalid attempt number"
    if strict or "started_ns" in row or "finished_ns" in row:
        start, finish = row.get("started_ns"), row.get("finished_ns")
        if type(start) is not int or type(finish) is not int or not 0 <= start <= finish:
            return "invalid runner timing"
    if row.get("failure_kind") == "verified_transport" and not verified_transport_failure(row, lock):
        return "unproven transport failure"
    if status != "infra_failure" and (strict or "transport" in row):
        if not has_transport_receipts(row, wanted["model_version"].split("/", 1)[1]):
            return "invalid model transport receipt"
        usage = row.get("usage") or {}
        requests = row["transport"]
        if usage.get("requests") != len(requests):
            return "model request count differs from transport receipts"
        for component in ("input_tokens", "output_tokens"):
            reported = [request.get(component) for request in requests]
            if reported and all(value is not None for value in reported) and usage.get(component) != sum(reported):
                return f"{component} differs from transport receipts"
    if status == "infra_failure":
        return None  # First failure has no comparable usage by definition.
    if status not in {"ok", "quality_failure"}:
        return "unrecognized run status"
    usage = row.get("usage") or {}
    for key in ("requests", "input_tokens", "output_tokens"):
        value = usage.get(key)
        if type(value) is not int or value < 0:
            return f"unknown {key}"
        # Product exhaustion is an observed bad run, not an exclusion. An
        # over-budget 'success' violates the common transport boundary.
        if status == "ok" and value > lock["budget"][key]:
            return f"success exceeded {key} budget"
    if usage["requests"] == 0 and status == "ok":
        return "zero model requests cannot certify a model route"
    elapsed = row.get("elapsed_ms")
    if type(elapsed) not in {int, float} or not math.isfinite(elapsed) or elapsed < 0:
        return "unrecorded elapsed time"
    if status == "ok" and elapsed > lock["budget"]["elapsed_ms"]:
        return "success exceeded time budget"
    first = row.get("first_fact_ms")
    if first is not None and (type(first) not in {int, float} or not math.isfinite(first) or not 0 <= first <= elapsed):
        return "invalid first fact observation"
    return None


def missing_usage(problem):
    return problem in {"unknown requests", "unknown input_tokens", "unknown output_tokens", "unrecorded elapsed time"}


def paired_summary(pairs, seed):
    # Repeated requests are not independent dialogues. Average them inside
    # each case before macro scoring or sampling uncertainty.
    by_case = defaultdict(list)
    for case, a, b in pairs:
        by_case[case].append((a, b))
    clusters = [by_case[key] for key in sorted(by_case)]
    if not clusters:
        return None
    average = statistics.fmean
    delta = [average(b["f1"] - a["f1"] for a, b in rows) for rows in clusters]
    rng = random.Random(seed)
    draws = sorted(average(rng.choice(delta) for _ in delta) for _ in range(POLICY["bootstrap_draws"]))
    alpha = (1 - POLICY["confidence"]) / 2
    lower, upper = draws[int(alpha * len(draws))], draws[int((1 - alpha) * len(draws))]
    base = average(average(a["f1"] for a, _ in rows) for rows in clusters)
    candidate = average(average(b["f1"] for _, b in rows) for rows in clusters)
    recall_delta = average(average(b["recall"] - a["recall"] for a, b in rows) for rows in clusters)
    new_critical = sum(len(set(b["critical"]) - set(a["critical"])) for _, a, b in pairs)
    new_quality_failures = sum(b["quality_failure"] and not a["quality_failure"] for _, a, b in pairs)
    return {"dialogues": len(clusters), "pairs": len(pairs), "baseline_f1": base, "candidate_f1": candidate,
            "f1_delta": average(delta), "paired_cluster_ci": [lower, upper], "recall_delta": recall_delta,
            "new_critical": new_critical, "new_quality_failures": new_quality_failures}


def usage_summary(observations):
    result = {}
    for arm in ("baseline", "candidate"):
        rows = [row for row in observations if row["arm"] == arm]
        stats = {"runs": len(rows), "quality_failures": sum(row["quality_failure"] for row in rows)}
        for key in ("requests", "input_tokens", "output_tokens"):
            values = [row["usage"][key] for row in rows if row["usage"].get(key) is not None]
            stats[key] = sum(values) if rows and len(values) == len(rows) else None
            stats[f"known_{key}_runs"] = len(values)
        for key in ("elapsed_ms", "first_fact_ms"):
            values = [row[key] for row in rows if row[key] is not None]
            stats[f"median_{key}"] = statistics.median(values) if values else None
            stats[f"observed_{key}_runs"] = len(values)
        result[arm] = stats
    return result


def overlaps(rows):
    return any(left.get("finished_ns") is not None and right.get("started_ns") is not None
               and left["finished_ns"] > right["started_ns"] for left, right in zip(rows, rows[1:]))


def select_attempts(order, observations, lock):
    first = [row for row in observations if row.get("attempt", 1) == 1]
    later = [row for row in observations if row.get("attempt", 1) == 2]
    problems = []
    if len(first) == 2 and [row["arm"] for row in first] != order:
        problems.append("pair arm order differs from the frozen schedule")
    if overlaps(first):
        problems.append("pair arms overlapped or ran out of order")
    if len(first) > 2 or (later and (len(observations) != 4 or not retry_allowed(first, lock)
            or [row.get("attempt") for row in observations] != [1, 1, 2, 2]
            or [row["arm"] for row in later] != order or overlaps(observations)
            or any(row.get("started_ns") is None or row.get("finished_ns") is None for row in observations))):
        problems.append("selective, repeated or unordered retry")
    return later if later and not problems else first, problems


def collect_observations(rows, lock):
    expected = defaultdict(list)
    for job in lock["schedule"]:
        expected[run_key(job)[:3]].append(job["arm"])
    grouped = defaultdict(list)
    admitted = []
    errors = []
    for row in rows:
        try:
            key = run_key(row)
            problem = observation_problem(row, lock) if key[-1] in expected.get(key[:3], ()) else "unplanned run"
        except (KeyError, TypeError, AttributeError):
            key, problem = (), "malformed run"
        if problem:
            errors.append({"run": key, "reason": problem})
        if problem is None or missing_usage(problem):
            grouped[key[:3]].append(row)
            admitted.append(row)
    if formal(lock):
        positions = {key: index for index, key in enumerate(expected)}
        order = [positions[run_key(row)[:3]] for row in admitted]
        if order != sorted(order) or overlaps(admitted):
            errors.append({"run": (), "reason": "formal schedule overlapped or ran out of order"})
    return expected, grouped, errors


def summarize_attempts(expected, grouped, routes):
    rows = [row for observations in grouped.values() for row in observations]
    timed = [row for row in rows if row.get("started_ns") is not None]
    wall_ms = (max(row["finished_ns"] for row in timed) - min(row["started_ns"] for row in timed)) / 1e6 if timed else None
    costs = {route: usage_summary([
        {**row, "usage": row.get("usage") or {}, "elapsed_ms": row.get("elapsed_ms"),
         "first_fact_ms": row.get("first_fact_ms"), "quality_failure": row["status"] == "quality_failure"}
        for row in rows if row["route"] == route]) for route in routes}
    return {"planned_pairs": len(expected), "observed_arms": len(rows), "wall_ms": wall_ms,
            "pairs_with_extra_attempt": sum(any(row.get("attempt") == 2 for row in observations)
                                            for observations in grouped.values()),
            "usage_including_all_attempts": costs}


def assess(lock, cases, rows, *, reviews=None, review_issues=()):
    verify_lock(lock, cases)
    lookup = {case["id"]: case for case in cases}
    expected, grouped, errors = collect_observations(rows, lock)
    errors.extend(review_issues)
    selected = {}
    for pair, order in expected.items():
        chosen, problems = select_attempts(order, grouped[pair], lock)
        errors.extend({"run": pair, "reason": reason} for reason in problems)
        for row in chosen:
            selected.setdefault(run_key(row), row)
    grades, attempts = {}, []
    for key in sorted(run_key(job) for job in lock["schedule"]):
        history = [row for row in grouped[key[:3]] if row["arm"] == key[-1]]
        if history:
            attempts.append({"run": key, "statuses": [row["status"] for row in history],
                             "receipts": [{k: row.get(k) for k in (
                                 "attempt", "status", "failure_kind", "started_ns", "finished_ns",
                                 "transport", "usage", "elapsed_ms")} for row in history]})
        row = selected.get(key)
        if row is None:
            errors.append({"run": key, "reason": "missing run"})
            continue
        if row["status"] == "infra_failure":
            errors.append({"run": key, "reason": "unresolved infrastructure failure"})
            continue
        try:
            agreed = (reviews or {}).get(review.observation_identity(row))
            if (lock["split"] == "holdout" and not lock["diagnostic"] and
                    lock["cases"][key[0]]["source"] == "real" and agreed is None):
                errors.append({"run": key, "reason": "missing blind agreement for real dialogue"})
            scored = grade.grade(lookup[key[0]], row, agreed)
        except (ValueError, KeyError, TypeError):
            errors.append({"run": key, "reason": "invalid graph or evidence receipt"})
            continue
        grades[key] = {**scored, "usage": row.get("usage") or {}, "elapsed_ms": row.get("elapsed_ms"),
                       "first_fact_ms": row.get("first_fact_ms")}
    routes, paths = {}, {}
    for route in sorted(lock["routes"]):
        complete = [(case, a, grades[(case, r, repeat, "candidate")])
                    for (case, r, repeat, arm), a in grades.items() if r == route and arm == "baseline"
                    and (case, r, repeat, "candidate") in grades]
        routes[route] = paired_summary(complete, lock["seed"])
        paths[route] = {lane: paired_summary([pair for pair in complete if lookup[pair[0]]["lane"] == lane], lock["seed"])
                        for lane in ("ordinary", "semantic")}
    replies = [{**dict(zip(("case", "route", "repeat", "arm"), key)), **value} for key, value in sorted(grades.items())]
    resources = {route: usage_summary([row for row in replies if row["route"] == route]) for route in routes}
    verified = not errors and formal(lock) and all(
        stats and stats["f1_delta"] >= POLICY["f1_improvement"]
        and stats["paired_cluster_ci"][0] > 0
        and stats["recall_delta"] >= -POLICY["recall_noninferiority"]
        and stats["new_critical"] <= POLICY["max_new_critical"]
        and stats["new_quality_failures"] == 0
        for stats in routes.values()) and all(
            stats and stats["f1_delta"] >= 0 and stats["recall_delta"] >= -POLICY["recall_noninferiority"]
            for lanes in paths.values() for stats in lanes.values())
    report = {"protocol_sha256": lock["protocol_sha256"], "split": lock["split"], "diagnostic": lock["diagnostic"],
              "verdict": "pass" if verified else "not_proven", "errors": errors,
              "routes": routes, "lanes": paths, "resources": resources, "runs": replies, "attempts": attempts,
              "runtime": summarize_attempts(expected, grouped, routes)}
    if "semantic_route_effort" in lock:
        report["semantic_route_effort"] = lock["semantic_route_effort"]
    return report


def read_runs(path):
    text = Path(path).read_text(encoding="utf-8")
    if text.lstrip().startswith("["):
        return json.loads(text)
    return [json.loads(line) for line in text.splitlines() if line.strip()]


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    phases = parser.add_subparsers(dest="command", required=True)
    locked = phases.add_parser("freeze", help="write an immutable schedule and runner-safe inputs without model calls")
    locked.add_argument("--oracle", action="append", required=True)
    locked.add_argument("--route", action="append", metavar="ROUTE=EXACT_MODEL_ID", required=True)
    locked.add_argument("--semantic-route-effort", action="append", default=[], metavar="ROUTE=LEVEL",
                        help="explicit conversation thinking level for semantic cases on a frozen route, on both arms")
    locked.add_argument("--split", choices=("development", "holdout"), default="holdout")
    locked.add_argument("--diagnostic", action="store_true", help="allow reduced coverage without ever passing the quality gate")
    locked.add_argument("--stop-on-product-regression", action="store_true",
                        help="freeze a stop at the first complete pair with a newly failed candidate")
    locked.add_argument("--repeats", type=int, default=3)
    locked.add_argument("--seed", type=int, default=17421)
    locked.add_argument("--baseline-binary", required=True)
    locked.add_argument("--candidate-binary", required=True)
    locked.add_argument("--budget", required=True, help="JSON file with common request, token and time ceilings")
    locked.add_argument("--out", type=Path, required=True)
    evaluate = phases.add_parser("evaluate", help="grade a private run ledger against the frozen independent oracle")
    evaluate.add_argument("--oracle", action="append", required=True)
    evaluate.add_argument("--lock", required=True)
    evaluate.add_argument("--runs", required=True)
    evaluate.add_argument("--out", type=Path, required=True)
    evaluate.add_argument("--review-map", help="private mapping produced by review-packet")
    evaluate.add_argument("--review", action="append", default=[], help="one blind review submission; pass twice")
    packet = phases.add_parser("review-packet", help="prepare version-blind assertions and separate private mapping")
    packet.add_argument("--oracle", action="append", required=True)
    packet.add_argument("--lock", required=True)
    packet.add_argument("--runs", required=True)
    packet.add_argument("--out", type=Path, required=True)
    args = parser.parse_args(argv)
    try:
        cases = read_cases(args.oracle)
        if args.command == "freeze":
            selected = [case for case in cases if case["split"] == args.split]
            routes = dict(item.split("=", 1) for item in args.route)
            if len(routes) != len(args.route):
                raise ValueError("duplicate route")
            efforts = {}
            for item in args.semantic_route_effort:
                route, separator, level = item.partition("=")
                if not separator:
                    raise ValueError("semantic reasoning must use ROUTE=LEVEL")
                if route in efforts:
                    raise ValueError("duplicate semantic reasoning route")
                efforts[route] = level
            binaries = {"baseline": file_digest(args.baseline_binary), "candidate": file_digest(args.candidate_binary)}
            plan = freeze(selected, routes, args.repeats, args.split, args.seed, binaries, read_json(args.budget),
                          diagnostic=args.diagnostic, stop_on_product_regression=args.stop_on_product_regression,
                          semantic_route_effort=efforts or None)
            args.out.mkdir(mode=0o700, parents=True, exist_ok=False)
            private_json(args.out / "lock.json", plan)
            private_json(args.out / "inputs.json", {"version": 1, "cases": [grade.input_case(case) for case in selected]})
            (args.out / "cases").mkdir(mode=0o700)
            for case in selected:
                private_case(args.out / "cases" / (case["id"] + ".json"), case)
            print(plan["protocol_sha256"])
            return 0
        plan = read_json(args.lock)
        selected = [case for case in cases if case["split"] == plan["split"]]
        rows = read_runs(args.runs)
        if args.command == "review-packet":
            verify_lock(plan, selected)
            mapping, blinded = review.prepare(plan["protocol_sha256"], {case["id"]: case for case in selected}, rows)
            args.out.mkdir(mode=0o700, parents=True, exist_ok=False)
            private_json(args.out / "reviewer-packet.json", blinded)
            private_json(args.out / "private-map.json", mapping)
            return 0
        if bool(args.review) != bool(args.review_map):
            raise ValueError("blind reviews and their private map must be supplied together")
        agreement, issues = (review.adjudicate(plan["protocol_sha256"], read_json(args.review_map),
                                                [read_json(path) for path in args.review]) if args.review else ({}, []))
        report = assess(plan, selected, rows, reviews=agreement, review_issues=issues)
        private_json(args.out, report)
        print(report["verdict"])
        return 0 if report["verdict"] == "pass" else 2
    except (ValueError, KeyError, OSError, TypeError) as exc:
        print(f"graph quality: {exc}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    sys.exit(main())
