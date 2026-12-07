"""Blinded entailment review for real Work graph observations."""
from __future__ import annotations

import secrets

import graph_quality_grade as grade


def observation_identity(row):
    return grade.digest(row)


def assertion_text(kind, row, subjects):
    def subject(id_):
        observed = subjects.get(id_, {})
        return {"kind": observed.get("kind"), "name": observed.get("name")}
    if kind == "link":
        return {"from": subject(row.get("from")), "to": subject(row.get("to")), "rel": row.get("rel"),
                "attributes": row.get("attrs", {})}
    if kind == "todo":
        return {"title": row.get("title"), "result": row.get("result"), "about": subject(row.get("about"))}
    return {"name": row.get("name"), "kind": row.get("kind"), "attributes": row.get("attrs", {})}


def excerpts(actual, row, events):
    sequences = row.get("event_sequences") or {}
    bodies = row.get("event_texts") or {}
    results = []
    for proof in grade.evidence_items(actual):
        if proof.get("unavailable"):
            continue
        matches = [name for name, event in events.items()
                   if proof.get("seq") == sequences.get(name, event["seq"])]
        for name in matches:
            text = bodies.get(name, events[name]["text"])
            span = proof.get("span")
            if span:
                start, end = span.get("start"), span.get("end")
                raw = text.encode()
                if type(start) is not int or type(end) is not int or not 0 <= start < end <= len(raw):
                    continue
                text = raw[start:end].decode(errors="replace")
            results.append({"source": name, "passage": text})
    return results


def prepare(protocol_hash, cases, observations):
    manifest = {"version": 1, "protocol_sha256": protocol_hash, "observations": {}}
    packet = {"version": 1, "protocol_sha256": protocol_hash, "observations": []}
    seen = set()
    for row in observations:
        if row.get("status") not in {"ok", "quality_failure"}:
            continue
        case = cases[row["case"]]
        identity = observation_identity(row)
        if identity in seen:
            raise ValueError("duplicate observation in review packet")
        seen.add(identity)
        graph = row.get("graph")
        if graph is None and row["status"] == "quality_failure":
            graph = {"subjects": [], "links": [], "todos": []}
        subjects, _, hypotheses = grade.graph_rows(graph, case["gold"])
        blind_id = secrets.token_hex(12)
        manifest["observations"][blind_id] = identity
        events = grade.case_events(case)
        assertions = [{"id": i, "type": actual[0], "state": grade.row_state(actual[1]),
                       "claim": assertion_text(*actual, subjects), "excerpts": excerpts(actual, row, events)}
                      for i, actual in enumerate(hypotheses)]
        packet["observations"].append({"blind_id": blind_id, "case": case["id"], "gold": case["gold"],
                                       "assertions": assertions, "events": events})
    packet["observations"].sort(key=lambda record: record["blind_id"])
    return manifest, packet


def adjudicate(protocol_hash, manifest, submissions):
    if manifest.get("version") != 1 or manifest.get("protocol_sha256") != protocol_hash:
        raise ValueError("review map does not belong to this freeze")
    if len(submissions) != 2 or len({s.get("reviewer") for s in submissions}) != 2 or any(not s.get("reviewer") for s in submissions):
        raise ValueError("two distinct reviewer identities are required")
    reviewed = []
    for s in submissions:
        if s.get("version") != 1 or s.get("protocol_sha256") != protocol_hash:
            raise ValueError("review submission does not belong to this freeze")
        entries = {}
        for entry in s["observations"]:
            id_ = entry["blind_id"]
            if id_ not in manifest["observations"] or id_ in entries:
                raise ValueError("unknown or repeated blinded observation")
            edges = set()
            for accepted in entry["matches"]:
                if type(accepted["assertion"]) is not int or accepted["assertion"] < 0 or not isinstance(accepted["gold"], str):
                    raise ValueError("invalid reviewed assertion reference")
                edges.add((accepted["gold"], accepted["assertion"]))
            entries[id_] = edges
        reviewed.append(entries)
    agreed, issues = {}, []
    for id_ in set(reviewed[0]) | set(reviewed[1]):
        if reviewed[0].get(id_) != reviewed[1].get(id_):
            issues.append({"blind_id": id_, "reason": "review disagreement or missing second submission"})
        else:
            agreed[manifest["observations"][id_]] = reviewed[0][id_]
    return agreed, issues
