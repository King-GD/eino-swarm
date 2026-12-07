"""Independent assertion grading for paired Work graph evaluations.

No production graph normalizers, source selectors, prompts or thresholds are
imported. Gold belongs to the grader. The runner receives only case inputs.
"""
from __future__ import annotations

import hashlib
import json
import posixpath
import re
import unicodedata


SCOPE_RELATIONS = {"recorded_with", "scope_member", "belongs_to_scope"}
HISTORY_STATES = {"retracted", "superseded"}
UNITS = re.compile(r"kg|lb|g|mg|ms|s|sec|secs|m|km|hours?|days?|weeks?|months?|years?|percent|%|tonnes?|liters?|litres?|l")


def canonical_bytes(value):
    return json.dumps(value, sort_keys=True, ensure_ascii=False, separators=(",", ":")).encode()


def digest(value):
    return hashlib.sha256(canonical_bytes(value)).hexdigest()


def words(text):
    return " ".join(unicodedata.normalize("NFKC", str(text)).casefold().split())


def name_key(kind, name):
    if kind == "file":
        # Apply only spelling normalization. Never infer the base of a relative
        # path or merge differently cased or same-basename absolute paths.
        return posixpath.normpath(str(name).replace("\\", "/"))
    if kind == "other":
        return words(str(name).replace("_", " "))
    return words(name)


def input_case(case):
    return {key: case[key] for key in ("id", "family", "lane", "source", "split", "turns")}


def case_events(case):
    return {event["id"]: event for turn in case["turns"] for event in turn.get("events", ())}


def validate_case(case):
    for key in ("id", "family", "lane", "source", "split", "turns", "gold", "forbidden"):
        if key not in case:
            raise ValueError(f"case missing {key}")
    if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_-]{0,79}", case["id"]):
        raise ValueError("case ID must be filename-safe")
    if case["lane"] not in {"ordinary", "semantic"} or case["source"] not in {"synthetic", "real"}:
        raise ValueError("unsupported case lane or source")
    if case["split"] not in {"holdout", "development"} or not case["turns"] or not case["gold"]:
        raise ValueError("case must have a known split, inputs and nonempty gold")
    events = case_events(case)
    turn_events = [event for turn in case["turns"] for event in turn.get("events", ())]
    if len(events) != len(turn_events) or len({event["seq"] for event in turn_events}) != len(turn_events):
        raise ValueError("event IDs and sequences must be unique within a case")
    ids = set()
    for claim in case["gold"] + case["forbidden"]:
        if claim["kind"] not in {"subject", "link", "todo"} or claim["id"] in ids or not claim["match"]:
            raise ValueError("claims must identify distinct, nonempty assertions")
        match = claim["match"]
        inverse = match.get("inverse_relations", ())
        if inverse and (claim["kind"] != "link" or not all(key in match for key in ("from", "to", "relations"))
                        or set(inverse).intersection(match["relations"])):
            raise ValueError("inverse predicates need distinct declared directions")
        ids.add(claim["id"])
        if claim in case["gold"] and not claim.get("supports"):
            raise ValueError("gold claim needs independently chosen supporting text")
        for proof in claim.get("supports", ()):
            body = events.get(proof["event"], {}).get("text", "")
            quote = proof["quote"]
            if not quote or body.count(quote) != 1:
                raise ValueError("gold support must identify an unambiguous literal passage")


def entity_matches(expected, actual):
    if actual is None or (expected.get("kind") and expected["kind"] != actual.get("kind")):
        return False
    kind = actual.get("kind", "")
    attrs = actual.get("attrs") or {}
    names = [actual.get("name"), attrs.get("name"), attrs.get("path"), attrs.get("url"),
             attrs.get("domain"), attrs.get("ip")]
    existing = {name_key(kind, name) for name in names if name}
    return not expected.get("names") or bool(existing.intersection(name_key(kind, n) for n in expected["names"]))


def row_state(row):
    state = row.get("status") or row.get("state") or "active"
    if state in {"current", "active", "confirmed", "lead"}:
        return "active"
    return state


def all_terms(text, terms):
    folded = words(text)
    return all(words(term) in folded for term in terms)


def matches(claim, actual, subjects):
    kind, row = actual
    if claim["kind"] != kind:
        return False
    selector = claim["match"]
    if "state" in selector and selector["state"] != row_state(row):
        return False
    if "status" in selector and selector["status"] != row.get("status"):
        return False
    if kind == "subject":
        return entity_matches(selector, row)
    if kind == "todo":
        return all_terms(row.get("title", ""), selector.get("title_contains", ())) and all_terms(
            row.get("result", ""), selector.get("result_contains", ())
        )
    inverse = row.get("rel") in selector.get("inverse_relations", ())
    if not inverse and selector.get("relations") and row.get("rel") not in selector["relations"]:
        return False
    endpoints = ("to", "from") if inverse else ("from", "to")
    for role, endpoint in zip(("from", "to"), endpoints):
        if role in selector and not entity_matches(selector[role], subjects.get(row.get(endpoint))):
            return False
    detail = (row.get("attrs") or {}).get("detail") or row.get("detail", "")
    if not all_terms(detail, selector.get("detail_contains", ())):
        return False
    if any(words(term) in words(detail) for term in selector.get("detail_excludes", ())):
        return False
    terms = [words(term) for term in selector.get("detail_contains", ())]
    for number, unit in zip(terms, terms[1:]):
        if re.fullmatch(r"\d+(?:\.\d+)?", number) and UNITS.fullmatch(unit) and not re.search(
                r"(?<![\d.])" + re.escape(number) + r"\s*" + re.escape(unit) + r"(?!\w)", words(detail)):
            return False
    # Numeric and other qualifiers cannot be credited when they occur only
    # as a direct negation. Remaining semantic ambiguity needs blind review.
    return all(not re.search(r"\b(?:not|never|no)\s+" + re.escape(words(term)) + r"\b", words(detail))
               for term in terms)


def evidence_items(actual):
    kind, row = actual
    if kind == "todo" and row_state(row) in {"open", "doing"}:
        return row.get("origin_evidence") or row.get("evidence") or ()
    return row.get("evidence") or ()


def supported(claim, actual, events, run):
    sequences = run.get("event_sequences") or {}
    bodies = run.get("event_texts") or {}
    # If the runner knows an event's task/turn identity, also verify it. The
    # gold manifest never refers to a provider-supplied, self-reported ID.
    identities = run.get("event_identities") or {}
    for proof in claim["supports"]:
        source = proof["event"]
        event = events[source]
        body = bodies.get(source, event["text"])
        quote = proof["quote"]
        if not isinstance(body, str) or body.count(quote) != 1:
            continue
        # Ordinary evaluated turns are generated live. Their event sequences
        # must come from runner observations and cannot default to seed values.
        if run.get("lane") == "ordinary" and source not in sequences:
            continue
        expected_seq = sequences.get(source, event["seq"])
        if not isinstance(expected_seq, int) or expected_seq <= 0:
            continue
        identity = identities.get(source, {})
        for evidence in evidence_items(actual):
            if evidence.get("unavailable") or evidence.get("seq") != expected_seq:
                continue
            if run.get("graph_owner") and evidence.get("thread_id") != run["graph_owner"]:
                continue
            if any(evidence.get(k) != identity[k] for k in ("thread_id", "turn_id") if k in identity):
                continue
            span = evidence.get("span")
            if span is None:
                # Legacy event citations can receive the same score when the
                # cited event really contains the independently chosen passage.
                return True
            if not isinstance(span, dict):
                continue
            start, end = span.get("start"), span.get("end")
            raw = body.encode()
            if type(start) is not int or type(end) is not int or not 0 <= start < end <= len(raw):
                continue
            chunk = raw[start:end]
            try:
                chunk.decode()
            except UnicodeDecodeError:
                continue
            if (span.get("sha256") == hashlib.sha256(chunk).hexdigest()
                    and span.get("event_sha256") == hashlib.sha256(raw).hexdigest()
                    and quote.encode() in chunk):
                return True
    return False


def maximum_match(edges):
    """One output can match one gold claim, with augmenting paths for ties."""
    used = {}

    def augment(gold_index, seen):
        for output_index in edges[gold_index]:
            if output_index in seen:
                continue
            seen.add(output_index)
            if output_index not in used or augment(used[output_index], seen):
                used[output_index] = gold_index
                return True
        return False

    for gold_index in sorted(edges, key=lambda i: (len(edges[i]), i)):
        augment(gold_index, set())
    return used


def graph_rows(graph, gold):
    if not isinstance(graph, dict) or not all(isinstance(graph.get(key), list) for key in ("subjects", "links", "todos")):
        raise ValueError("graph response missing its collections")
    if graph.get("more"):
        raise ValueError("partial graph cannot certify graph quality")
    subjects = {s["id"]: s for s in graph["subjects"] if s.get("kind") != "scope"}
    if len(subjects) != sum(s.get("kind") != "scope" for s in graph["subjects"]):
        raise ValueError("duplicate subject ID")
    links = [row for row in graph["links"] if row.get("rel") not in SCOPE_RELATIONS and not row.get("scope")]
    if any(row.get("from") not in subjects or row.get("to") not in subjects for row in links):
        raise ValueError("dangling graph relation")
    endpoints = {row[end] for row in links for end in ("from", "to") if row_state(row) not in HISTORY_STATES}
    standalone = [("subject", row) for id_, row in subjects.items()
                  if id_ not in endpoints or any(g["kind"] == "subject" and entity_matches(g["match"], row) for g in gold)]
    all_rows = ([("subject", row) for row in subjects.values()]
                + [("link", row) for row in links] + [("todo", row) for row in graph["todos"]])
    hypotheses = standalone + [("link", row) for row in links] + [("todo", row) for row in graph["todos"]]
    return subjects, all_rows, [actual for actual in hypotheses if row_state(actual[1]) not in HISTORY_STATES
                                 or any(matches(g, actual, subjects) for g in gold)]


def grade(case, run, review=None):
    gold = case["gold"]
    run = {**run, "lane": case["lane"]}
    if run["status"] == "quality_failure" and run.get("graph") is None:
        graph = {"subjects": [], "links": [], "todos": []}
    else:
        graph = run["graph"]
    run["graph_owner"] = graph.get("owner_id") if isinstance(graph, dict) else None
    subjects, all_rows, hypotheses = graph_rows(graph, gold)
    events = case_events(case)
    if review is None:
        edges = {i: [j for j, actual in enumerate(hypotheses)
                     if matches(claim, actual, subjects) and supported(claim, actual, events, run)]
                 for i, claim in enumerate(gold)}
    else:
        by_id = {claim["id"]: i for i, claim in enumerate(gold)}
        edges = {i: [] for i in range(len(gold))}
        for claim_id, j in sorted(review):
            if claim_id not in by_id or not 0 <= j < len(hypotheses):
                raise ValueError("review cites an unknown assertion")
            i = by_id[claim_id]
            claim, actual = gold[i], hypotheses[j]
            selector = claim["match"]
            if (claim["kind"] != actual[0] or
                    ("state" in selector and selector["state"] != row_state(actual[1])) or
                    ("status" in selector and selector["status"] != actual[1].get("status")) or
                    not supported(claim, actual, events, run)):
                raise ValueError("review tried to accept an incompatible state or an unsupported claim")
            edges[i].append(j)
    matched = maximum_match(edges)
    tp = len(matched)
    fp = len(hypotheses) - tp
    fn = len(gold) - tp
    critical = {f"forbidden:{rule['id']}" for rule in case["forbidden"]
                if rule.get("critical") and any(matches(rule, row, subjects) for row in all_rows)}
    for i in set(range(len(gold))) - set(matched.values()):
        if gold[i].get("critical"):
            critical.add(f"missing:{gold[i]['id']}")
    for j, actual in enumerate(hypotheses):
        if j not in matched and actual[0] == "todo" and row_state(actual[1]) == "done":
            critical.add("unverified_completion:" + words(actual[1].get("title", "")))
    return {"tp": tp, "fp": fp, "fn": fn, "f1": 2 * tp / (2 * tp + fp + fn),
            "precision": tp / (tp + fp) if tp + fp else 0.0, "recall": tp / len(gold),
            "matched": sorted(gold[i]["id"] for i in matched.values()), "critical": sorted(critical),
            "quality_failure": run["status"] == "quality_failure", "reviewed": review is not None}
