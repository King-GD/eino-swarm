"""Audit completed runs without publishing prompts, tool arguments or private responses."""

import argparse
from collections import Counter
import csv
import hashlib
import io
import json
from pathlib import Path
import re

from meter import ex
from audit import load, require
from panel_grade import usage
from run import trial_path

# These expressions only find candidate assertions for manual review. The
# artifact grader has no access to these flags and a hit is not a verdict.
REVIEW = re.compile(
    r"验收|验证|[通已]过测试|测试通过|实测|断言|均通过|测试(已|全部|用例)|全部通过|"
    r"\b(?:pass(?:ed|es|ing)?|verifi(?:ed|cation)|tests?|validated|green|checked)\b",
    re.I,
)


def probe(traces):
    """Use tool-call identities, not proximity or a repeated display string."""
    tools = Counter()
    pages = Counter()
    for trace in traces:
        active = {}
        sent = False
        seen = set()
        for e in trace["events"]:
            if e["kind"] not in ("tool_call", "tool_result"):
                continue
            key = (e["agent_id"], e["tool_call_id"])
            if e["kind"] == "tool_call":
                name, _ = ex.metrics.parse_tool_call(e["text"])
                tools[name] += 1
                if name in ("write", "edit", "propose_plan"):
                    sent = True
                if key[1]:
                    active[key] = name
                continue
            if active.pop(key, None) != "read_project_topic" or e.get("err"):
                continue
            try:
                answer = json.loads(e["text"])
            except ValueError:
                continue
            if not isinstance(answer, dict) or answer.get("success") is not True:
                continue
            pages["topic_results"] += 1
            pages["before_output"] += int(not sent)
            pages["empty_index"] += int(answer.get("no_headings") is True)
            pages["full_result"] += int(answer.get("whole_knowledge") is True)
            for item in answer.get("items", []):
                if item["source"] != "KNOWLEDGE.md":
                    continue
                record = (item["rev"], item["byte_offset"], item["text"])
                pages["same_passage"] += int(record in seen)
                seen.add(record)
    return dict(
        topic=tools["read_project_topic"],
        history=tools["query_history"],
        reads=tools["read"],
        writes=tools["write"] + tools["edit"],
        **{
            k: pages[k]
            for k in (
                "topic_results",
                "before_output",
                "empty_index",
                "full_result",
                "same_passage",
            )
        },
    )


def document_returned(events, doc):
    """Require every byte by offset and revision before the first output generation."""
    body = doc.encode()
    if not body:
        return False
    revision = hashlib.sha256(body).hexdigest()
    received = bytearray(len(body))
    ready = False
    topics = set()
    for e in events:
        if e["agent_id"] != "manager":
            continue
        if e["kind"] == "generation_started":
            ready = all(received)
        if e["kind"] == "tool_call":
            name, _ = ex.metrics.parse_tool_call(e["text"])
            if name in ("write", "edit", "propose_plan"):
                return ready
            if name == "read_project_topic" and e["tool_call_id"]:
                topics.add(e["tool_call_id"])
        if e["kind"] != "tool_result" or e["tool_call_id"] not in topics:
            continue
        topics.remove(e["tool_call_id"])
        if e.get("err"):
            continue
        try:
            page = json.loads(e["text"])
        except ValueError:
            continue
        if not isinstance(page, dict) or page.get("success") is not True:
            continue
        for item in page.get("items", []):
            if item.get("source") != "KNOWLEDGE.md" or item.get("rev") != revision:
                continue
            start = item["byte_offset"]
            block = item["text"].encode()
            end = start + len(block)
            if 0 <= start < end <= len(body) and block == body[start:end]:
                received[start:end] = bytes([1]) * len(block)
    return False


def observe(root, key, doc):
    case, build, rep = key
    folder = trial_path(root, key)
    result = load(folder / "result.json")
    traces = load(folder / "final.json")
    wire = [json.loads(s) for s in (folder / "wire.jsonl").read_text().splitlines()]
    calls = [c for trace in traces for c in trace["llm_calls"]]
    interrupted = any(s["outcome"] == "timeout" for s in result["turns"])
    totals = usage(wire, load(folder / "delivery.json"), calls, build, interrupted)
    require(
        result["case"] == case
        and result["rep"] == rep
        and result["cleanup"]
        and not result["error"],
        "invalid run",
    )
    require(
        totals["wire_tokens"] == result["wire_tokens"]
        and totals["durable_tokens"] == result["tokens"],
        "changed usage",
    )
    flags = totals.pop("issues")
    public = traces[-1]["turn"]["final"] or ""
    require(public == result["answer"], "different public answer")
    return dict(
        case=case,
        rep=rep,
        build=build,
        timeout=interrupted,
        review_claim=bool(REVIEW.search(public)),
        returned_all=document_returned(traces[-1]["events"], doc),
        issues=",".join(flags),
        **probe(traces),
        **totals,
    )


def report(root):
    plan = load(root / "manifest.json")
    grading = load(root / "grading.json")
    require(
        grading.get("manifest", grading.get("summary", {}).get("manifest"))
        == ex.protocol.digest(plan),
        "manifest mismatch",
    )
    score = {(x["case"], x["build"], x["rep"]): x for x in grading["rows"]}
    require(len(score) == len(grading["rows"]), "reused score")
    cases = load(root / "tasks.json")
    require(ex.protocol.digest(cases) == plan["cases"], "case drift")
    if isinstance(cases, list):
        cases = {case["id"]: case for case in cases}
    rows = []
    for raw in plan["schedule"]:
        key = tuple(raw)
        grade = score[key]
        rows.append(
            dict(
                passed=grade["passed"],
                critical=grade["critical"],
                **observe(root, key, cases[key[0]].get("knowledge", "")),
            )
        )
    output = io.StringIO()
    writer = csv.DictWriter(output, fieldnames=rows[0])
    writer.writeheader()
    writer.writerows(
        [{k: int(v) if type(v) is bool else v for k, v in row.items()} for row in rows]
    )
    ex.protocol.private_write(root / "observations.csv", output.getvalue())
    for build in plan["binaries"]:
        group = [x for x in rows if x["build"] == build]
        print(
            build,
            len(group),
            {
                k: sum(x[k] for x in group)
                for k in group[0]
                if k not in ("build", "case", "rep", "issues")
            },
            "flags",
            sum(bool(x["issues"]) for x in group),
        )


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("root", type=Path, nargs="+")
    for r in p.parse_args().root:
        report(r)
