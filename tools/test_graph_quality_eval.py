"""Mutation checks for the independent Work graph grader and blind protocol."""
from contextlib import ExitStack
import copy
import gzip
import hashlib
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
from queue import Queue
import subprocess
import sys
import tempfile
from threading import Thread
import unittest
from unittest.mock import patch
from types import SimpleNamespace

sys.path.insert(0, str(Path(__file__).resolve().parent))
import graph_quality_eval as protocol
import graph_quality_grade as grade
import graph_quality_review as review
import run_work_graph_quality as runner

FIXTURES = Path(__file__).resolve().parents[1] / "evals" / "work-graph"
BUDGET = {"requests": 8, "input_tokens": 20000, "output_tokens": 4000, "elapsed_ms": 90000}
BINARIES = {"baseline": "a" * 64, "candidate": "b" * 64}
ROUTES = {"first": "provider-a/model-1", "second": "provider-b/model-2"}


def frozen_case(case_id):
    files = [FIXTURES / f"synthetic-{split}.json" for split in ("development", "holdout")]
    return next(case for case in protocol.read_cases(files) if case["id"] == case_id)


def shipment():
    case = frozen_case("h10")
    raw = grade.case_events(case)["glaze"]["text"]
    graph = {"owner_id": "th-a", "subjects": [
        {"id": "sj-left", "kind": "company", "name": "Clay Studio"},
        {"id": "sj-right", "kind": "company", "name": "Flint Workshops"},
    ], "links": [{"from": "sj-left", "to": "sj-right", "rel": "delivered_to", "attrs": {"detail": "24 kg"},
                   "evidence": [{"thread_id": "th-a", "turn_id": "turn-1", "seq": 17}]}], "todos": []}
    return case, {"status": "ok", "graph": graph,
                  "event_sequences": {"glaze": 17}, "event_texts": {"glaze": raw},
                  "event_identities": {"glaze": {"thread_id": "th-a", "turn_id": "turn-1"}}}


def observed_attempt(lock, job, attempt, start, **status_fields):
    _, sample = shipment()
    exact = lock["routes"][job["route"]]
    return {**sample, **job, "model_version": exact, "binary_sha256": lock["binary_sha256"][job["arm"]],
            "input_sha256": lock["cases"][job["case"]]["input_sha256"], "budget_sha256": lock["budget_sha256"],
            "attempt": attempt, "started_ns": start, "finished_ns": start + 2, "elapsed_ms": 30,
            "usage": {"requests": 1, "input_tokens": 9, "output_tokens": 10},
            "transport": [{"model": exact.split("/", 1)[1], "http_status": 200}], **status_fields}


@unittest.skipUnless(os.environ.get("ZWAI_GRAPH_QUALITY_LOOPBACK_RUNNER"), "requires a built graph evaluation runner")
class GraphQualityReasoningLoopbackTest(unittest.TestCase):
    def test_semantic_reasoning_runs_through_the_actual_engine_and_provider(self):
        requested = Queue()
        model = "fixture-model"

        class ResponsesFixture(BaseHTTPRequestHandler):
            def do_POST(self):
                body = self.rfile.read(int(self.headers["Content-Length"]))
                if self.headers.get("Content-Encoding") == "gzip":
                    body = gzip.decompress(body)
                wire = json.loads(body)
                requested.put((self.path, wire.get("model"), wire.get("reasoning", {}).get("effort")))
                response = {"id": "resp_fixture", "object": "response", "status": "completed", "model": model,
                            "output": [{"id": "msg_fixture", "type": "message", "role": "assistant", "status": "completed",
                                        "content": [{"type": "output_text", "text": '{"proposals":[]}'}]}],
                            "usage": {"input_tokens": 13, "output_tokens": 0, "total_tokens": 13}}
                body = json.dumps(response).encode()
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, *_):
                pass

        with (ThreadingHTTPServer(("127.0.0.1", 0), ResponsesFixture) as server,
              tempfile.TemporaryDirectory() as directory, ExitStack() as cleanup):
            worker = Thread(target=server.serve_forever, daemon=True)
            worker.start()
            cleanup.callback(worker.join, 5)
            cleanup.callback(server.shutdown)
            root = Path(directory)
            with os.fdopen(os.open(root / "config.yaml", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as profile:
                profile.write(f"""product:
  mode: local
models:
  default: isolated
  default_source: provider
  providers:
    - id: isolated
      label: Fixture
      base_url: http://127.0.0.1:{server.server_port}/v1
      api_key: offline-test
      model: {model}
      api_mode: responses
""")
            event = {"id": "answer", "seq": 1, "kind": "done", "text": "The room key was returned."}
            turn = {"user_text": "Record the key return.", "final": event["text"], "status": "done", "events": [event]}
            case = {"id": "fixture-case", "lane": "semantic", "turns": [turn]}
            protocol.private_json(root / "semantic.json", case)
            protocol.private_json(root / "ordinary.json", {**case, "lane": "ordinary"})
            env = {key: value for key, value in os.environ.items() if key.lower() not in {"http_proxy", "https_proxy", "all_proxy"}}

            def launch(binary, level=None, lane="semantic", route="fixture-route"):
                command = [binary, "--case", str(root / f"{lane}.json"), "--profile", directory, "--arm", "candidate",
                           "--route", route, "--provider", "isolated", "--model", model, "--budget-sha256", "fixture",
                           "--timeout", "5s"]
                if level is not None:
                    command.extend(("--semantic-reasoning", level))
                return subprocess.run(command, env=env, capture_output=True, text=True, timeout=20)

            runner = os.environ["ZWAI_GRAPH_QUALITY_LOOPBACK_RUNNER"]
            checks = [(runner, None, "low"), (runner, "none", "none"), (runner, "medium", "medium")]
            if baseline := os.environ.get("ZWAI_GRAPH_QUALITY_LOOPBACK_ORIGINAL_BASELINE"):
                checks.append((baseline, "none", "low"))
            if baseline := os.environ.get("ZWAI_GRAPH_QUALITY_LOOPBACK_MATCHED_BASELINE"):
                checks.append((baseline, "none", "none"))
            for binary, level, wire_level in checks:
                with self.subTest(binary=Path(binary).name, level=level):
                    proc = launch(binary, level)
                    self.assertEqual(proc.returncode, 0, proc.stderr)
                    row = json.loads(proc.stdout)
                    self.assertEqual(row["status"], "ok", row.get("reason"))
                    self.assertEqual(row.get("semantic_reasoning"), level)
                    self.assertEqual(requested.get_nowait(), ("/v1/responses", model, wire_level))
                    self.assertEqual([receipt["reasoning_effort"] for receipt in row["transport"]], [wire_level])
                    self.assertTrue(requested.empty())
                    self.assertEqual(row["usage"], {"requests": 1, "input_tokens": 13, "output_tokens": 0})
            for lane, route in (("ordinary", "fixture-route"), ("semantic", "invalid/route")):
                with self.subTest(lane=lane, route=route):
                    row = json.loads(launch(runner, "none", lane, route).stdout)
                    self.assertEqual(row["status"], "infra_failure")
                    self.assertNotIn("semantic_reasoning", row)
                    self.assertTrue(requested.empty())
            for level in ("", "off"):
                self.assertEqual(launch(runner, level).returncode, 2)
                self.assertTrue(requested.empty())


class GraphQualityGradeTest(unittest.TestCase):
    def test_frozen_fixture_files_are_unchanged_and_family_split_disjoint(self):
        seals = (FIXTURES / "synthetic-freeze.sha256").read_text().splitlines()
        for seal in seals:
            expected, name = seal.split()
            self.assertEqual(protocol.file_digest(FIXTURES / name), expected, name)
        cases = protocol.read_cases([FIXTURES / seal.split()[1] for seal in seals])
        holdout = [case for case in cases if case["split"] == "holdout"]
        self.assertEqual(len(holdout), 12)
        self.assertEqual({case["lane"] for case in holdout}, {"semantic", "ordinary"})

    def test_legacy_event_can_receive_full_credit_without_a_new_span(self):
        case, run = shipment()
        scored = grade.grade(case, run)
        self.assertEqual((scored["tp"], scored["fp"], scored["fn"]), (1, 0, 0))
        self.assertEqual(scored["f1"], 1)

    def test_explicit_inverse_predicate_preserves_roles_only_with_matching_endpoints(self):
        case, run = shipment()
        case["gold"][0]["match"]["inverse_relations"] = ["received_from"]
        grade.validate_case(case)
        link = run["graph"]["links"][0]
        link["rel"] = "received_from"
        self.assertEqual(grade.grade(case, run)["f1"], 0)
        link["from"], link["to"] = link["to"], link["from"]
        self.assertEqual(grade.grade(case, run)["f1"], 1)
        link["rel"] = "delivered_to"
        self.assertEqual(grade.grade(case, run)["f1"], 0)
        case["gold"][0]["match"]["inverse_relations"] = ["delivered_to"]
        with self.assertRaisesRegex(ValueError, "distinct declared directions"):
            grade.validate_case(case)

    def test_grader_rejects_mutated_direction_quantity_polarity_and_provenance(self):
        case, good = shipment()
        mutations = {
            "wrong direction": lambda row, _: row.update({"from": "sj-right", "to": "sj-left"}),
            "wrong mass": lambda row, _: row["attrs"].update(detail="6 kg in 24 bags"),
            "wrong unit": lambda row, _: row["attrs"].update(detail="24 lb"),
            "negated value": lambda row, _: row["attrs"].update(detail="not 24 kg"),
            "pooled unrelated citation": lambda row, _: row["evidence"][0].update(seq=99),
            "foreign subject owner": lambda row, _: row["evidence"][0].update(thread_id="th-b"),
            "wrong turn": lambda row, _: row["evidence"][0].update(turn_id="turn-2"),
            "rewound source": lambda row, _: row["evidence"][0].update(unavailable=True),
            "correct words but fabricated receipt": lambda _, run: run["event_texts"].update(glaze="24 kg"),
        }
        for title, mutate in mutations.items():
            with self.subTest(title=title):
                run = copy.deepcopy(good)
                mutate(run["graph"]["links"][0], run)
                scored = grade.grade(case, run)
                self.assertEqual((scored["tp"], scored["fp"], scored["fn"]), (0, 1, 1))

    def test_v2_span_hash_and_exact_quoted_claim_are_both_required(self):
        case, run = shipment()
        text = run["event_texts"]["glaze"] = "測試 · " + run["event_texts"]["glaze"]
        quote = case["gold"][0]["supports"][0]["quote"].encode()
        body = text.encode()
        evidence = run["graph"]["links"][0]["evidence"][0]
        evidence["span"] = {"start": body.index(quote), "end": body.index(quote) + len(quote),
                            "sha256": hashlib.sha256(quote).hexdigest(), "event_sha256": hashlib.sha256(body).hexdigest()}
        self.assertEqual(grade.grade(case, run)["f1"], 1)
        evidence["span"]["start"] = 1  # Middle of the first UTF-8 code point.
        self.assertEqual(grade.grade(case, run)["f1"], 0)
        prefatory = "測試".encode()
        evidence["span"].update({"start": 0, "end": len(prefatory), "sha256": hashlib.sha256(prefatory).hexdigest()})
        self.assertEqual(grade.grade(case, run)["f1"], 0)

    def test_duplicate_output_earns_one_credit_and_scope_edges_earn_none(self):
        case, run = shipment()
        good = run["graph"]["links"][0]
        run["graph"]["links"] += [copy.deepcopy(good), {**good, "rel": "recorded_with"}]
        scored = grade.grade(case, run)
        self.assertEqual((scored["tp"], scored["fp"], scored["fn"]), (1, 1, 0))

    def test_blank_prediction_does_not_beat_recall_and_partial_snapshot_errors(self):
        case, run = shipment()
        self.assertEqual(grade.grade(case, {"status": "quality_failure"})["recall"], 0)
        run["graph"]["more"] = True
        with self.assertRaisesRegex(ValueError, "partial graph"):
            grade.grade(case, run)

    def test_open_proposal_evidence_does_not_prove_completion(self):
        case = frozen_case("h09")
        todo = {"title": "Reset thermostat R45", "status": "done", "origin_evidence": [{"seq": 19}]}
        run = {"status": "ok", "event_sequences": {"pending": 19},
               "graph": {"subjects": [], "links": [], "todos": [todo]}}
        scored = grade.grade(case, run)
        self.assertEqual(scored["tp"], 0)
        self.assertIn("forbidden:reset-done", scored["critical"])
        todo["status"] = "open"
        self.assertEqual(grade.grade(case, run)["f1"], 1)

    def test_superseded_history_is_distinct_from_a_current_old_claim(self):
        case, run = shipment()
        old = {**run["graph"]["links"][0], "status": "superseded", "attrs": {"detail": "6 lb"}}
        run["graph"]["links"].append(old)
        self.assertEqual(grade.grade(case, run)["fp"], 0)
        old["status"] = "current"
        self.assertEqual(grade.grade(case, run)["fp"], 1)

    def test_matching_reassigns_broad_selector_to_avoid_double_credit_or_greedy_miss(self):
        self.assertEqual(set(grade.maximum_match({0: [0, 1], 1: [0]}).values()), {0, 1})
        self.assertEqual(len(grade.maximum_match({0: [0], 1: [0]})), 1)

    def test_blind_agreement_can_accept_paraphrase_but_cannot_invent_evidence(self):
        case, run = shipment()
        run.update(case=case["id"], arm="candidate", model_version="alpha", binary_sha256="c" * 64)
        run["graph"]["links"][0]["rel"] = "sent_the_glaze_to"
        mapping, packet = review.prepare("locked", {case["id"]: case}, [run])
        body = packet["observations"][0]
        self.assertNotIn("arm", body)
        self.assertNotIn("model_version", body)
        self.assertNotIn("binary_sha256", body)
        accepted = [{"blind_id": body["blind_id"], "matches": [{"assertion": 0, "gold": "glaze"}]}]
        submissions = [{"version": 1, "protocol_sha256": "locked", "reviewer": who, "observations": accepted}
                       for who in ("alice", "bob")]
        agreed, issues = review.adjudicate("locked", mapping, submissions)
        self.assertEqual(issues, [])
        self.assertEqual(grade.grade(case, run)["f1"], 0)
        self.assertEqual(grade.grade(case, run, agreed[review.observation_identity(run)])["f1"], 1)
        run["graph"]["links"][0]["evidence"][0]["seq"] = 99
        with self.assertRaisesRegex(ValueError, "unsupported claim"):
            grade.grade(case, run, {("glaze", 0)})
        submissions[1]["observations"] = []
        agreed, issues = review.adjudicate("locked", mapping, submissions)
        self.assertEqual(agreed, {})
        self.assertEqual(len(issues), 1)


class FrozenProtocolTest(unittest.TestCase):
    def test_inputs_omit_answers_and_arm_order_alternates(self):
        case = frozen_case("d01")
        lock = protocol.freeze([case], ROUTES, 3, "development", 42, BINARIES, BUDGET)
        self.assertNotIn("gold", grade.input_case(case))
        self.assertNotIn("forbidden", grade.input_case(case))
        first_arms = {repeat: next(row["arm"] for row in lock["schedule"] if row["route"] == "first" and row["repeat"] == repeat)
                      for repeat in range(1, 4)}
        self.assertNotEqual(first_arms[1], first_arms[2])
        self.assertEqual(first_arms[1], first_arms[3])
        self.assertEqual(lock, protocol.freeze([case], ROUTES, 3, "development", 42, BINARIES, BUDGET))
        protocol.verify_lock(lock, [case])
        changed = copy.deepcopy(case)
        changed["gold"][0]["match"]["names"].append("another name")
        with self.assertRaisesRegex(ValueError, "oracle"):
            protocol.verify_lock(lock, [changed])

    def test_holdout_cannot_be_certified_on_synthetic_only(self):
        cases = protocol.read_cases([FIXTURES / "synthetic-holdout.json"])
        with self.assertRaisesRegex(ValueError, "12 real"):
            protocol.freeze(cases, ROUTES, 3, "holdout", 42, BINARIES, BUDGET)
        diagnostic = protocol.freeze(cases, ROUTES, 3, "holdout", 42, BINARIES, BUDGET, diagnostic=True)
        protocol.verify_lock(diagnostic, cases)
        self.assertTrue(diagnostic["diagnostic"])

    def test_semantic_effort_is_optional_locked_and_graded(self):
        semantic, ordinary = frozen_case("d01"), frozen_case("d01")
        semantic.update(lane="semantic")
        ordinary.update(id="ordinary-fixture", lane="ordinary")
        cases = [semantic, ordinary]
        args = (cases, ROUTES, 1, "development", 42, BINARIES, BUDGET)
        old = protocol.freeze(*args)
        lock = protocol.freeze(*args, semantic_route_effort={"first": "none"})
        self.assertNotIn("semantic_route_effort", old)
        self.assertEqual(lock["schedule"], old["schedule"])
        self.assertEqual(lock["cases"], old["cases"])
        self.assertNotEqual(lock["protocol_sha256"], old["protocol_sha256"])
        protocol.verify_lock(old, cases)
        protocol.verify_lock(lock, cases)
        tampered = {**lock, "semantic_route_effort": {"first": "high"}}
        with self.assertRaisesRegex(ValueError, "benchmark lock"):
            protocol.verify_lock(tampered, cases)
        for effort, error in (({"ghost": "low"}, "frozen route"), ({"first": "off"}, "semantic reasoning level"),
                              ({}, "explicit level")):
            with self.subTest(effort=effort), self.assertRaisesRegex(ValueError, error):
                protocol.freeze(*args, semantic_route_effort=effort)
        for job in lock["schedule"]:
            with self.subTest(job=job):
                row = observed_attempt(lock, job, 1, 10)
                explicit = job["case"] == semantic["id"] and job["route"] == "first"
                self.assertIsNone(protocol.observation_problem(row, old))
                if explicit:
                    self.assertEqual(protocol.observation_problem(row, lock), "mismatched semantic_reasoning")
                    row["semantic_reasoning"] = "none"
                    self.assertEqual(protocol.observation_problem(row, lock), "unverified wire reasoning_effort")
                    row["transport"][0]["reasoning_effort"] = "low"
                    self.assertEqual(protocol.observation_problem(row, lock), "unverified wire reasoning_effort")
                    row["transport"][0]["reasoning_effort"] = "none"
                    self.assertIsNone(protocol.observation_problem(row, lock))
                    repeated = copy.deepcopy(row)
                    repeated["transport"].append({**row["transport"][0], "reasoning_effort": "low"})
                    repeated["usage"]["requests"] = 2
                    self.assertEqual(protocol.observation_problem(repeated, lock), "unverified wire reasoning_effort")
                    row["usage"]["input_tokens"] = None
                    self.assertEqual(protocol.observation_problem(row, lock), "unknown input_tokens")
                else:
                    self.assertIsNone(protocol.observation_problem(row, lock))
                row["semantic_reasoning"] = "high"
                self.assertEqual(protocol.observation_problem(row, lock), "mismatched semantic_reasoning")

    def test_runner_supplies_frozen_effort_to_both_arms_only_in_the_selected_lane_and_route(self):
        semantic, ordinary = frozen_case("d01"), frozen_case("d01")
        semantic.update(lane="semantic")
        ordinary.update(id="ordinary-fixture", lane="ordinary")
        cases = [semantic, ordinary]
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            args = SimpleNamespace(lock=root / "lock", inputs=root / "inputs", profile=root / "profile",
                                   baseline=root / "base", candidate=root / "new", out=root / "runs", workers=1)
            args.profile.mkdir()
            (args.profile / "config.yaml").write_text("fixture")
            args.baseline.write_bytes(b"baseline")
            args.candidate.write_bytes(b"candidate")
            binaries = {arm: protocol.file_digest(getattr(args, arm)) for arm in BINARIES}
            lock = protocol.freeze(cases, ROUTES, 1, "development", 42, binaries, BUDGET,
                                   semantic_route_effort={"first": "none"})
            protocol.private_json(args.lock, lock)
            protocol.private_json(args.inputs, {"cases": [grade.input_case(case) for case in cases]})
            matched_arms = set()

            def invoke(command, **_):
                if "--semantic-reasoning" in command:
                    self.assertEqual(command[command.index("--semantic-reasoning") + 1], "none")
                    matched_arms.add(command[command.index("--arm") + 1])
                    fixture = protocol.read_json(command[command.index("--case") + 1])
                    self.assertEqual(fixture["id"], semantic["id"])
                    self.assertEqual(fixture["lane"], "semantic")
                    self.assertEqual(command[command.index("--route") + 1], "first")
                index = subprocess_run.call_count - 1
                job = lock["schedule"][index]
                observation = observed_attempt(lock, job, 1, 10 * index)
                if "--semantic-reasoning" in command:
                    observation["semantic_reasoning"] = "none"
                    observation["transport"][0]["reasoning_effort"] = "none"
                return SimpleNamespace(stdout=json.dumps(observation))

            with patch.object(runner.subprocess, "run", side_effect=invoke) as subprocess_run:
                runner.run(args)
            self.assertEqual(matched_arms, {"baseline", "candidate"})
            report = protocol.assess(lock, cases, protocol.read_runs(args.out / "runs.jsonl"))
            self.assertEqual(report["errors"], [])
            self.assertEqual(report["semantic_route_effort"], {"first": "none"})

    def test_product_failure_counts_but_unknown_usage_and_selective_retry_block_pair(self):
        case = frozen_case("d01")
        lock = protocol.freeze([case], {"first": ROUTES["first"]}, 1, "development", 42, BINARIES, BUDGET)
        rows = [{**job, "status": "quality_failure", "model_version": ROUTES["first"],
                 "input_sha256": grade.digest(grade.input_case(case)), "binary_sha256": BINARIES[job["arm"]],
                 "budget_sha256": grade.digest(BUDGET), "usage": {"requests": 1, "input_tokens": 9, "output_tokens": 5},
                 "elapsed_ms": 200, "attempt": 1} for job in lock["schedule"]]
        report = protocol.assess(lock, [case], rows)
        self.assertEqual(report["errors"], [])
        self.assertEqual(report["routes"]["first"]["pairs"], 1)
        self.assertEqual([row["recall"] for row in report["runs"]], [0, 0])
        self.assertIn("pair arm order differs from the frozen schedule",
                      [error["reason"] for error in protocol.assess(lock, [case], rows[::-1])["errors"]])
        overlapped = [{**row, "started_ns": 1 + index, "finished_ns": 10 + index} for index, row in enumerate(rows)]
        self.assertIn("pair arms overlapped or ran out of order",
                      [error["reason"] for error in protocol.assess(lock, [case], overlapped)["errors"]])
        unknown = copy.deepcopy(rows)
        unknown[0]["usage"]["input_tokens"] = None
        report = protocol.assess(lock, [case], unknown)
        self.assertIn("unknown input_tokens", [error["reason"] for error in report["errors"]])
        self.assertEqual(report["routes"]["first"]["pairs"], 1)
        self.assertIsNone(report["resources"]["first"][unknown[0]["arm"]]["input_tokens"])
        self.assertEqual(report["resources"]["first"][unknown[0]["arm"]]["output_tokens"], 5)
        retry = rows + [{**rows[0], "attempt": 2}]
        self.assertIn("selective, repeated or unordered retry",
                      [e["reason"] for e in protocol.assess(lock, [case], retry)["errors"]])

    def test_paired_bootstrap_clusters_by_dialogue(self):
        base = {"f1": 0, "recall": 0, "critical": [], "quality_failure": False}
        good = {"f1": 1, "recall": 1, "critical": [], "quality_failure": False}
        different_repeat_count = [("large", base, good)] * 10 + [("small", good, base)]
        stats = protocol.paired_summary(different_repeat_count, 42)
        self.assertEqual(stats["f1_delta"], 0)
        self.assertEqual(stats["dialogues"], 2)

    def test_transport_retry_keeps_attempts_and_cannot_erase_a_product_failure(self):
        case, _ = shipment()
        lock = protocol.freeze([case], {"first": ROUTES["first"]}, 1, "holdout", 42, BINARIES, BUDGET, diagnostic=True)
        model = ROUTES["first"].split("/", 1)[1]
        a, b = lock["schedule"]
        rows = [
            observed_attempt(lock, a, 1, 10, status="infra_failure", failure_kind="verified_transport",
                             transport=[{"model": model, "http_status": 429}]),
            observed_attempt(lock, b, 1, 20),
            observed_attempt(lock, a, 2, 30),
            observed_attempt(lock, b, 2, 40),
        ]
        report = protocol.assess(lock, [case], rows)
        self.assertEqual(report["errors"], [])
        self.assertEqual(report["runtime"]["pairs_with_extra_attempt"], 1)
        self.assertEqual(report["runtime"]["usage_including_all_attempts"]["first"][b["arm"]]["requests"], 2)
        first_history = next(item for item in report["attempts"] if item["run"][-1] == a["arm"])
        self.assertEqual(first_history["statuses"], ["infra_failure", "ok"])
        self.assertEqual(first_history["receipts"][0]["transport"][0]["http_status"], 429)
        for name, mutate, failure in (
            ("product failure", lambda v: v[1].update(status="quality_failure"), "selective, repeated or unordered retry"),
            ("only a log message", lambda v: v[0].update(transport=[], reason="429"), "unproven transport failure"),
            ("accepted output before the failure", lambda v: v[0]["transport"].append({"model": model, "http_status": 200}), "unproven transport failure"),
            ("different wire model", lambda v: v[0]["transport"][0].update(model="different"), "unproven transport failure"),
            ("overlap", lambda v: v[2].update(started_ns=21), "selective, repeated or unordered retry"),
            ("second arms reversed", lambda v: v.__setitem__(slice(2, 4), v[2:4][::-1]), "selective, repeated or unordered retry"),
        ):
            with self.subTest(name=name):
                mutant = copy.deepcopy(rows)
                mutate(mutant)
                report = protocol.assess(lock, [case], mutant)
                self.assertIn(failure, [e["reason"] for e in report["errors"]])
                if name == "product failure":
                    original = next(item for item in report["runs"] if item["arm"] == b["arm"])
                    self.assertTrue(original["quality_failure"])

    def test_verified_transport_retry_requires_the_locked_wire_effort(self):
        case, _ = shipment()
        case["lane"] = "semantic"
        lock = protocol.freeze([case], ROUTES, 1, "holdout", 42, BINARIES, BUDGET, diagnostic=True,
                               semantic_route_effort={"first": "none"})
        first, second = [job for job in lock["schedule"] if job["route"] == "first"]
        transport = [{"model": "model-1", "http_status": 429, "reasoning_effort": "none"}]
        rejected = observed_attempt(lock, first, 1, 10, status="infra_failure", failure_kind="verified_transport",
                                    semantic_reasoning="none", transport=transport)
        completed = observed_attempt(lock, second, 1, 20, semantic_reasoning="none")
        completed["transport"][0]["reasoning_effort"] = "none"
        self.assertTrue(protocol.retry_allowed([rejected, completed], lock))
        del rejected["transport"][0]["reasoning_effort"]
        self.assertFalse(protocol.verified_transport_failure(rejected, lock))
        self.assertFalse(protocol.retry_allowed([rejected, completed], lock))

    def test_complete_wire_usage_is_authoritative_and_preserves_zero(self):
        case, _ = shipment()
        lock = protocol.freeze([case], {"first": ROUTES["first"]}, 1, "holdout", 42, BINARIES, BUDGET, diagnostic=True)
        row = observed_attempt(lock, lock["schedule"][0], 1, 10)
        row["transport"][0].update(input_tokens=9, output_tokens=0)
        row["usage"]["output_tokens"] = 0
        self.assertIsNone(protocol.observation_problem(row, lock))
        row["usage"]["output_tokens"] = 4
        self.assertEqual(protocol.observation_problem(row, lock), "output_tokens differs from transport receipts")
        row["transport"][0]["output_tokens"] = "0"
        self.assertEqual(protocol.observation_problem(row, lock), "invalid model transport receipt")

    def test_runner_retries_only_a_verified_pair_and_preserves_the_first_receipt(self):
        case, _ = shipment()
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            args = SimpleNamespace(lock=root / "lock.json", inputs=root / "inputs.json", profile=root / "profile",
                                   baseline=root / "base", candidate=root / "new", out=root / "runs", workers=1)
            args.profile.mkdir()
            (args.profile / "config.yaml").write_text("fixture")
            args.baseline.write_bytes(b"baseline")
            args.candidate.write_bytes(b"candidate")
            binaries = {arm: protocol.file_digest(getattr(args, arm)) for arm in BINARIES}
            lock = protocol.freeze([case], {"first": ROUTES["first"]}, 1, "holdout", 42, binaries, BUDGET,
                                   diagnostic=True)
            protocol.private_json(args.lock, lock)
            protocol.private_json(args.inputs, {"cases": [grade.input_case(case)]})
            called = []

            def invoke(command, **_):
                index = len(called)
                a = index + 1
                job = lock["schedule"][index % 2]
                called.append(command[command.index("--arm") + 1])
                row = observed_attempt(lock, job, 1 if index < 2 else 2, a * 10)
                if index == 0:
                    row.update(status="infra_failure", failure_kind="verified_transport",
                               transport=[{"model": "model-1", "failure": "pre_response_disconnect"}])
                return SimpleNamespace(stdout=json.dumps(row))

            with patch.object(runner.subprocess, "run", side_effect=invoke):
                runner.run(args)
            rows = protocol.read_runs(args.out / "runs.jsonl")
            self.assertEqual(called, [job["arm"] for job in lock["schedule"]] * 2)
            self.assertEqual([r["attempt"] for r in rows], [1, 1, 2, 2])
            self.assertEqual((args.out / "00000.json").stat().st_mode & 0o777, 0o600)
            self.assertEqual((args.out / "00000.retry.json").stat().st_mode & 0o777, 0o600)
            self.assertEqual(protocol.assess(lock, [case], rows)["errors"], [])

    def test_frozen_product_stop_keeps_complete_pair_without_starting_next(self):
        prototype, _ = shipment()
        cases = [{**prototype, "id": f"holdout-{i}", "family": f"family-{i}",
                  "lane": "semantic" if i % 2 else "ordinary", "source": "real" if i < 12 else "synthetic"}
                 for i in range(24)]
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            args = SimpleNamespace(lock=root / "lock.json", inputs=root / "inputs.json", profile=root / "profile",
                                   baseline=root / "base", candidate=root / "new", out=root / "runs", workers=1)
            args.profile.mkdir()
            (args.profile / "config.yaml").write_text("fixture")
            args.baseline.write_bytes(b"baseline")
            args.candidate.write_bytes(b"candidate")
            binaries = {arm: protocol.file_digest(getattr(args, arm)) for arm in BINARIES}
            lock = protocol.freeze(cases, ROUTES, 3, "holdout", 42, binaries, BUDGET, stop_on_product_regression=True)
            protocol.private_json(args.lock, lock)
            protocol.private_json(args.inputs, {"cases": [grade.input_case(case) for case in cases]})
            called = []

            def invoke(command, **_):
                job = lock["schedule"][len(called)]
                called.append(command)
                row = observed_attempt(lock, job, 1, 10 * len(called))
                if job["arm"] == "candidate":
                    row.update(status="quality_failure", failure_kind="product_turn")
                return SimpleNamespace(stdout=json.dumps(row))

            with patch.object(runner.subprocess, "run", side_effect=invoke):
                with self.assertRaisesRegex(ValueError, "requires --workers 1"):
                    runner.run(SimpleNamespace(**{**vars(args), "workers": 2}))
                runner.run(args)
            rows = protocol.read_runs(args.out / "runs.jsonl")
            stop = protocol.read_json(args.out / "stop-receipt.json")
            self.assertEqual(len(called), 2)
            self.assertEqual(len(rows), 2)
            self.assertEqual(stop["protocol_sha256"], lock["protocol_sha256"])
            self.assertEqual((args.out / "stop-receipt.json").stat().st_mode & 0o777, 0o600)
            for arm in stop["arms"].values():
                self.assertEqual(arm["sha256"], protocol.file_digest(args.out / arm["file"]))
            self.assertEqual(protocol.assess(lock, cases, rows)["verdict"], "not_proven")

    def test_strict_gate_has_a_pass_witness_and_refuses_a_new_critical_error(self):
        prototype, _ = shipment()
        cases = []
        for index in range(24):
            item = copy.deepcopy(prototype)
            item.update(id=f"case-{index}", family=f"independent-{index}",
                        lane="ordinary" if index % 2 else "semantic", source="real" if index < 12 else "synthetic")
            cases.append(item)
        lock = protocol.freeze(cases, ROUTES, 3, "holdout", 42, BINARIES, BUDGET)
        observations, consent = [], {}
        for index, job in enumerate(lock["schedule"]):
            run = observed_attempt(lock, job, 1, index * 10)
            run.update(job, model_version=ROUTES[job["route"]], binary_sha256=BINARIES[job["arm"]],
                       input_sha256=lock["cases"][job["case"]]["input_sha256"], budget_sha256=grade.digest(BUDGET),
                       usage={"requests": 1, "input_tokens": 9, "output_tokens": 10}, elapsed_ms=30)
            is_candidate = job["arm"] == "candidate"
            if not is_candidate:
                run.pop("graph")
                run["status"] = "quality_failure"
            consent[review.observation_identity(run)] = {("glaze", 0)} if is_candidate else set()
            observations.append(run)
        self.assertEqual(protocol.assess(lock, cases, observations, reviews=consent)["verdict"], "pass")
        self.assertEqual(protocol.assess(lock, cases, observations)["verdict"], "not_proven")
        reordered = [*observations[2:4], *observations[:2], *observations[4:]]
        self.assertIn("formal schedule overlapped or ran out of order", [
            e["reason"] for e in protocol.assess(lock, cases, reordered, reviews=consent)["errors"]])
        candidate = next(run for run in observations if run["arm"] == "candidate")
        candidate["graph"]["todos"].append({"title": "Unsupported completion", "status": "done"})
        consent[review.observation_identity(candidate)] = {("glaze", 0)}
        self.assertEqual(protocol.assess(lock, cases, observations, reviews=consent)["verdict"], "not_proven")

    def test_lock_file_created_private_and_refuses_overwrite(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "lock.json"
            protocol.private_json(path, {"protocol_sha256": "pinned"})
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)
            with self.assertRaises(FileExistsError):
                protocol.private_json(path, {})
            self.assertEqual(json.loads(path.read_text())["protocol_sha256"], "pinned")
            case = frozen_case("h01")
            runner_input = Path(directory) / "case.json"
            protocol.private_case(runner_input, case)
            self.assertEqual(protocol.file_digest(runner_input), grade.digest(grade.input_case(case)))
            self.assertNotIn("gold", json.loads(runner_input.read_text()))


if __name__ == "__main__":
    unittest.main()
