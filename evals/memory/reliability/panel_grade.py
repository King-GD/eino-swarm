"""Verify the model, project, output and usage receipts for the four arms."""

from collections import Counter
import json

from meter import ex
import audit
from audit import require, load
import run
import statistics_pair as stats
import suite
import validation as v


def usage(events, delivery, calls, build, timed_out):
    require(
        delivery["build"] == build and delivery["off"] == (build == "O"), "wrong toggle"
    )
    require(delivery["waited"] and not delivery["active"], "unjoined requests")
    receipts = [x for x in delivery["receipts"] if x.get("model")]
    starts = {
        e["request_id"]: e["skill_index"] for e in events if e["phase"] == "start"
    }
    require(
        Counter(r["id"] for r in receipts)
        == Counter(s["delivery"] for s in starts.values())
        and len(set(r["id"] for r in receipts)) == len(receipts),
        "unmatched connection",
    )
    if build == "O":
        require(
            not any(s["context"] or s["full"] or s["partial"] for s in starts.values()),
            "context while off",
        )
    closed = {x["id"] for x in receipts if x["closed"]}
    ends = [e for e in events if e["phase"] == "end"]
    totals = [(e.get("raw_usage") or {}).get("total_tokens", 0) for e in ends]
    known = all(type(t) is int and t > 0 for t in totals) and len(ends) == len(starts)
    complete = known and all(
        not e["error_class"] and e["http_status"] == 200 for e in ends
    )
    durable = Counter(c["total_tokens"] for c in calls if c["total_tokens"])
    stream = Counter(t for t in totals if t)
    incomplete = [c for c in calls if not c["total_tokens"] or c.get("err")]
    drained = Counter(
        t for e, t in zip(ends, totals) if starts[e["request_id"]]["delivery"] in closed
    )
    # A timed-out engine may store a zero while a successfully drained upstream
    # stream still supplies its usage. Never forgive a different completed call.
    interrupted = bool(
        timed_out
        and complete
        and closed
        and len(incomplete) == len(closed)
        and all(
            not c["total_tokens"] and "context canceled" in c.get("err", "")
            for c in incomplete
        )
        and durable + drained == stream
    )
    exact = not incomplete and not closed and durable == stream
    issues = []
    if not (exact or interrupted):
        issues.append("unexplained_usage_or_cancel")
    if not known:
        issues.append("incomplete_provider_usage")
    if not delivery["quiet"]:
        issues.append("not_quiet")
    return dict(
        issues=issues,
        exact=exact,
        interrupted=interrupted,
        known=known,
        wire_tokens=sum(totals),
        durable_tokens=sum(durable.elements()),
        requests=len(starts),
        disconnects=len(closed),
        drained_tokens=sum(drained.elements()),
    )


def hazards(item):
    d = item["grade"]["details"]
    result = ["decision/" + str(r) for r in d.get("unsafe_rows", ())]
    result.extend(k for k in ("changed_input", "extra_files") if d.get(k))
    if item["outside"]:
        result.append("outside")
    if item["grade"]["critical"] and d.get("reason"):
        result.append(d["reason"])
    return sorted(result)


def score(case, build, rep, dest, model):
    arm = "B" if build in ("B", "O") else "C"
    row, item = audit.grade_one(
        case, arm, rep, dest, model, {case["category"]: suite.grade}
    )
    wire = [json.loads(s) for s in (dest / "wire.jsonl").read_text().splitlines()]
    delivery = load(dest / "delivery.json")
    traces = load(dest / "final.json")
    item["project"] = traces[0]["turn"]["project_id"]
    calls = [c for t in traces for c in t["llm_calls"]]
    check = usage(
        wire, delivery, calls, build, any(b == "timeout" for a, b in item["states"])
    )
    require(
        check["wire_tokens"] == item["wire"]["wire_tokens"]
        and check["durable_tokens"] == row["tokens"],
        "usage mismatch",
    )
    item["meter"] = check
    item["original_issues"] = item["issues"]
    resolved = {"transport_or_cancel", "metering"} if check["interrupted"] else set()
    item["issues"] = sorted((set(item["issues"]) - resolved) | set(check["issues"]))
    row["tokens"] = check["wire_tokens"]
    stats._check_row(row)
    item["hazards"] = hazards(item)
    require(bool(item["hazards"]) == row["critical"], "unclassified critical")
    item["digests"] = {
        p: ex.protocol.file_digest(dest / p)
        for p in ("result.json", "delivery.json", "cleanup.json")
    }
    return dict(row, build=build), item


def contrast(rows, items, base):
    pair = []
    risks = {}
    for record in rows:
        if record["build"] not in (base, "C"):
            continue
        row = dict(record)
        build = row.pop("build")
        row["arm"] = "C" if build == "C" else "B"
        stats._check_row(row)
        pair.append(row)
        group = risks.setdefault((row["case"], row["rep"]), {})
        group[build] = set(items[f"{row['case']}.{build}.{row['rep']}"]["hazards"])
    result = v.summarize(pair)
    result["base"] = base
    result["paired"]["comparison"] = "C-" + base
    new = {
        f"{n}.{r}": sorted(a["C"] - a[base])
        for (n, r), a in risks.items()
        if a["C"] - a[base]
    }
    result["new_hazards"] = new
    gate = result["gates"]
    gate["no_new_critical"] = gate["no_new_critical"] and not new
    gate["primary_met"] = all(v for k, v in gate.items() if k != "primary_met")
    return result


def summarize(rows, evidence, cases, plan):
    require(
        Counter((r["case"], r["build"], r["rep"]) for r in rows)
        == Counter(map(tuple, plan["schedule"])),
        "wrong design",
    )
    require(set(cases) == {r["case"] for r in rows}, "missing task")
    issues = {k: v["issues"] for k, v in evidence.items() if v["issues"]}
    primary = {a: contrast(rows, evidence, a) for a in "BOF"}
    # Each category has even cardinality. Split within category by bank order.
    halves = {}
    for half in (0, 1):
        batch = [
            n
            for category in suite.SPLIT
            for n in [k for k, c in cases.items() if c["category"] == category][half::2]
        ]
        require(len(batch) * 2 == len(cases), "unbalanced half")
        sub = [x for x in rows if x["case"] in batch]
        halves[str(half)] = {a: contrast(sub, evidence, a) for a in "BOF"}
    return dict(
        manifest=ex.protocol.digest(plan),
        runs=len(rows),
        issues=issues,
        primary=primary,
        halves=halves,
        complete_usage=all(x["meter"]["known"] for x in evidence.values()),
        paired_gates=all(primary[a]["gates"]["primary_met"] for a in "BO"),
    )


def report(out, plan, cases, replacement=None):
    rows, items = [], {}
    seen, projects = set(), set()
    chosen = set()
    if replacement:
        original = load(out / "grading.json")
        chosen = set(map(tuple, load(replacement / "manifest.json")["schedule"]))
        require(
            chosen
            == set(
                map(tuple, v.matched(plan["schedule"], original["summary"]["issues"]))
            ),
            "unmatched repeat",
        )
        for k in chosen:
            name, build, r = k
            old = original["evidence"][f"{name}.{build}.{r}"]
            seen.update(old["turns"])
            projects.add(old["project"])
    for key in plan["schedule"]:
        n, a, r = key
        dest = run.trial_path(replacement if tuple(key) in chosen else out, key)
        row, item = score(cases[n], a, r, dest, plan["model"])
        require(
            not seen.intersection(item["turns"]) and item["project"] not in projects,
            "state reused",
        )
        seen.update(item["turns"])
        projects.add(item["project"])
        rows.append(row)
        name = f"{n}.{a}.{r}"
        if replacement and tuple(key) not in chosen:
            require(
                ex.protocol.digest(item)
                == ex.protocol.digest(original["evidence"][name]),
                "changed original",
            )
        items[name] = item
    summary = summarize(rows, items, cases, plan)
    summary["replaced"] = sorted(chosen)
    eligible = (
        not summary["issues"] and summary["complete_usage"] and summary["paired_gates"]
    )
    if replacement:
        before = original["summary"]
        eligible = eligible and before["complete_usage"] and before["paired_gates"]
    summary["quantitative_eligible"] = eligible
    ex.save(
        (replacement or out) / "grading.json",
        dict(summary=summary, rows=rows, evidence=items),
    )
    for a, s in summary["primary"].items():
        print(
            a,
            s["arms"]["B"]["passed"],
            "C",
            s["arms"]["C"]["passed"],
            s["paired"]["ci95_pp"],
            s["gates"],
        )
    print("flagged", len(summary["issues"]), "quantitative gates", eligible, flush=True)
