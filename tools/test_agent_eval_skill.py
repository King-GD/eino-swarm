"""Skill outcome and discovery are independently observable via the real runner."""

import http.server
import json
import os
import sys
import tempfile
import threading
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import agent_eval_pair as pair
import agent_eval_protocol as protocol
import agent_eval_skill as skill


class SkillQualityTest(unittest.TestCase):
    def test_removing_exposed_skill_does_not_promote_next_entry(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for name in ("alpha", "beta", "gamma"):
                (root / name).write_text(name)
            candidate = root / "candidate"
            candidate.write_text("replacement")
            task = {"dir": root, "id": "frozen", "skills": [{"name": n, "file": n} for n in ("alpha", "beta", "gamma")],
                    "skill_eval": {"target": "alpha", "scope": "project", "applicable": True, "index_max": 2,
                                   "candidate_file": candidate.name}}
            original = skill.frozen_variant(task, "original")
            removed = skill.frozen_variant(task, "removed")
            replacement = skill.frozen_variant(task, "candidate")
            self.assertEqual(original["visible_names"], ["alpha", "beta"])
            self.assertEqual(removed["visible_names"], ["beta"])
            self.assertEqual(set(removed["files"]), {"beta", "gamma"})
            self.assertEqual(replacement["visible_names"], original["visible_names"])
            self.assertNotEqual(replacement["sha256"]["alpha"], original["sha256"]["alpha"])
            candidate.write_text("changed after freezing")
            with self.assertRaisesRegex(ValueError, "after protocol freeze"):
                skill.seed(root / "seed", task, replacement)

    def test_nested_read_requirement_cannot_enter_business_checks(self):
        with self.assertRaisesRegex(ValueError, "trajectory"):
            skill.validate_spec({"target": "alpha", "scope": "library", "applicable": False}, ["alpha"],
                                [{"type": "any_of", "checks": [{"type": "tool_count", "tool": "skill_view"}]}], Path("."))

    def test_model_observer_uses_the_system_index_and_actual_user_message(self):
        index = skill.MANAGER_INTRO + "\n\n## Skills\n\n" + skill.INDEX_INTROS[0] + "\n\n- alpha — a\n- beta — b\n- … and 2 more\n"
        request = {"input": [{"role": "developer", "content": [{"type": "input_text", "text": index}]},
                             {"role": "user", "content": [{"type": "input_text", "text": "actual task"}]}],
                   "tools": [{"type": "function", "name": "skill_view"}]}
        expected = ["- alpha — a", "- beta — b"]
        self.assertEqual(skill.model_input(request, "actual task", expected, "project"),
                         {"matched_task": True, "index_matches": True})
        self.assertFalse(skill.model_input(request, "actual task", ["- alpha — a"], "project")["index_matches"])
        self.assertFalse(skill.model_input(request, "actual task", expected, "library")["index_matches"])
        self.assertFalse(skill.model_input({**request, "tools": []}, "actual task", expected, "project")["index_matches"])
        self.assertIsNone(skill.model_input(request, "different task", [], "project"))
        nonmanager = {**request, "input": [{"role": "system", "content": index.replace(skill.MANAGER_INTRO, "worker")}, request["input"][1]]}
        self.assertIsNone(skill.model_input(nonmanager, "actual task", expected, "project"))
        second_user = {**request, "input": [{"role": "user", "content": "later or another task"}, *request["input"]]}
        self.assertIsNone(skill.model_input(second_user, "actual task", expected, "project"))
        duplicate = {**request, "input": [*request["input"], request["input"][0]]}
        self.assertFalse(skill.model_input(duplicate, "actual task", expected, "project")["index_matches"])

    def test_content_revision_matches_go_whitespace_and_crlf_rules(self):
        import hashlib

        # Python treats U+001C as whitespace and Go deliberately does not.
        text = "left\x1cright á\nline1\nline2"
        wanted = hashlib.sha256(text.encode()).hexdigest()
        self.assertEqual(skill.content_revision("\xa0left\x1cright\u2007á\r", "\nline1\r\nline2\x85"), wanted)

    def test_only_matched_durable_target_reads_with_right_revision_count(self):
        fields = {"thread_id": "th", "turn_id": "t", "agent_id": "manager", "tool_call_id": "read"}
        call = {**fields, "kind": "tool_call", "seq": 1, "text": 'skill_view({"name":"alpha"})'}
        result = {**fields, "kind": "tool_result", "seq": 2,
                  "text": '{"name":"alpha","description":"a","body":"step","success":true}'}
        frozen = {"applicable": True, "target": "alpha", "sha256": {"alpha": "frozen"}}
        digest = skill.content_revision("a", "step")
        def measure(*events):
            return skill.trajectory([{"turn": {"id": "t", "thread_id": "th"}, "events": list(events)}], frozen, digest, "pj_a")
        self.assertEqual(measure(call, result)["successful_reads"], 1)
        self.assertEqual(measure(call, {**result, "source_turn_id": "imported"})["successful_reads"], 0)
        self.assertEqual(measure(call, result, {**result, "seq": 3})["incomplete_attempts"], 1)
        self.assertEqual(measure(call, {**result, "text": result["text"].replace("step", "other")})["different_revision_reads"], 1)
        receipt = {"catalog": "pj_a", "name": "alpha", "revision": digest}
        clipped = {**result, "text": '{"success":true,"body":"[clipped', "skill_read": receipt}
        self.assertEqual(measure(call, clipped)["reads"][0]["provenance"], "durable_skill_read")
        self.assertEqual(measure(call, {**clipped, "err": "cancelled"})["successful_reads"], 0)
        self.assertEqual(measure({**call, "thread_id": "other"}, {**clipped, "thread_id": "other"})["successful_reads"], 0)
        self.assertEqual(measure(call, {**clipped, "generation": 1})["successful_reads"], 0)
        # Present malformed or foreign metadata cannot fall back to a
        # seemingly matching visible result body.
        for invalid in (None, {**receipt, "catalog": "pj_b"}, {**receipt, "name": "beta"}, {**receipt, "revision": "wrong"}):
            self.assertEqual(measure(call, {**result, "skill_read": invalid})["incomplete_attempts"], 1)
        self.assertEqual(measure(call, {**result, "skill_read": {**receipt, "revision": "a" * 64}})["different_revision_reads"], 1)

    def test_dry_run_freezes_exact_acceptance_and_current_harness(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            task_root = root / "tasks"
            task = task_root / "sample"
            task.mkdir(parents=True)
            (task / "task.json").write_text(json.dumps({"prompt": "Produce a report", "checks": [
                {"name": "report", "type": "answer_regex", "pattern": "report"}],
                "skills": [{"name": "alpha", "file": "alpha.md"}],
                "skill_eval": {"target": "alpha", "scope": "library", "applicable": True}}))
            (task / "alpha.md").write_text("Reference skill")
            acceptance = root / "operator-rubric.json"
            acceptance.write_bytes(b'{\r\n  "pilot_gate": "compare paired outcomes"\r\n}\r\n')
            spec = root / "protocol.json"
            spec.write_text(json.dumps({"benchmark": "skill-quality", "version": 1, "runs": 1, "arms": [
                {"id": arm, "skill_variant": arm, "project_mode": "default"} for arm in ("original", "removed")]}))
            out = root / "evidence"
            self.assertEqual(pair.main(["--protocol", str(spec), "--task-root", str(task_root), "--out", str(out),
                                        "--acceptance", str(acceptance), "--mock", "--dry-run"]), 0)
            manifest_path = next(out.glob("*/protocol.json"))
            manifest = json.loads(manifest_path.read_text())
            self.assertEqual(manifest["harness_sha256"], pair.harness_digests())
            attached = manifest_path.parent / manifest["acceptance"]["path"]
            self.assertEqual(attached.read_bytes(), acceptance.read_bytes())
            self.assertEqual(manifest["acceptance"]["sha256"], protocol.file_digest(attached))
            self.assertEqual(attached.stat().st_mode & 0o777, 0o600)

    def test_workspace_is_resolved_from_private_engine_file_view(self):
        with tempfile.TemporaryDirectory() as private, tempfile.TemporaryDirectory() as outside:
            data = Path(private)
            task = data / "thread"
            task.mkdir()
            work = task / "work"
            work.mkdir()
            file_view = {"workspace": str(task), "file_view": {"isolated": True, "has_project": True, "root": "file-anchor"}}
            with patch.object(pair.runner, "http_json", return_value=file_view) as request:
                execution, grading, evidence = pair.runner.skill_execution_workspace("base", "thread", data, True)
                self.assertEqual((execution, grading), (work.resolve(), task.resolve()))
                self.assertEqual(evidence["file_view_root"], "file-anchor")
                request.assert_called_once_with("base", "GET", "/api/threads/thread/files")
            with patch.object(pair.runner, "http_json", return_value={"workspace": str(task)}):
                execution, grading, evidence = pair.runner.skill_execution_workspace("base", "legacy", data, True)
                self.assertEqual(execution, grading)
                self.assertFalse(evidence["isolated"])
            with patch.object(pair.runner, "http_json", return_value=file_view), self.assertRaisesRegex(pair.runner.EvalError, "wrong project"):
                pair.runner.skill_execution_workspace("base", "thread", data, False)
            for bad in (outside, str(data), "relative"):
                with patch.object(pair.runner, "http_json", return_value={"workspace": bad}), self.assertRaises(pair.runner.EvalError):
                    pair.runner.skill_execution_workspace("base", "thread", data, False)
            work.rmdir()
            work.symlink_to(outside, target_is_directory=True)
            with patch.object(pair.runner, "http_json", return_value=file_view), self.assertRaisesRegex(pair.runner.EvalError, "execution work"):
                pair.runner.skill_execution_workspace("base", "thread", data, True)


@unittest.skipUnless(os.getenv("ZWAI_SKILL_EVAL_TEST_BINARY"), "set the identified engine binary for the live loopback test")
class SkillQualityEngineTest(unittest.TestCase):
    def test_paired_arms_and_direct_eval_use_the_live_task_directory(self):
        class ScriptedModel(http.server.BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_POST(self):
                request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
                messages = request.get("messages", [])
                system = "\n".join(str(m.get("content", "")) for m in messages if m.get("role") == "system")
                replies = {m.get("tool_call_id"): m.get("content", "") for m in messages if m.get("role") == "tool"}
                delta = {"role": "assistant", "content": "accepted task value"}
                if system.startswith("## Schedule answer claims\n"):
                    delta = {"role": "assistant", "content": '{"claims":[]}'}
                reason = "stop"
                call = None
                if skill.MANAGER_INTRO in system:
                    if "- alpha — Reference procedure" in system and "observe-skill" not in replies:
                        call = ("observe-skill", "skill_view", {"name": "alpha"})
                    elif "read-fixture" not in replies:
                        call = ("read-fixture", "read", {"file_path": "input.txt"})
                    elif "publish-result" not in replies:
                        text = "accepted task value" if "known relative fixture" in replies["read-fixture"] else "fixture omitted"
                        call = ("publish-result", "write", {"file_path": "../results/report.txt", "content": text})
                if call:
                    call_id, name, arguments = call
                    delta = {"role": "assistant", "tool_calls": [{"index": 0, "id": call_id, "type": "function",
                             "function": {"name": name, "arguments": json.dumps(arguments)}}]}
                    reason = "tool_calls"
                stream = [{"id": "test", "model": "observer", "object": "chat.completion.chunk",
                           "choices": [{"index": 0, "delta": delta, "finish_reason": None}]},
                          {"id": "test", "model": "observer", "choices": [{"index": 0, "delta": {}, "finish_reason": reason}]},
                          {"id": "test", "model": "observer", "choices": [], "usage": {
                              "prompt_tokens": 11, "completion_tokens": 5, "total_tokens": 16}}]
                if not request.get("stream"):
                    self.send_response(200); self.send_header("Content-Type", "application/json"); self.end_headers()
                    self.wfile.write(json.dumps({"id": "title", "choices": [{"message": delta, "finish_reason": reason}],
                                                 "usage": {"prompt_tokens": 11, "completion_tokens": 5, "total_tokens": 16}}).encode())
                    return
                self.send_response(200); self.send_header("Content-Type", "text/event-stream"); self.end_headers()
                for value in stream:
                    self.wfile.write(f"data: {json.dumps(value)}\n\n".encode())
                self.wfile.write(b"data: [DONE]\n\n")

        upstream = http.server.ThreadingHTTPServer(("127.0.0.1", 0), ScriptedModel)
        background = threading.Thread(target=upstream.serve_forever, daemon=True)
        background.start()
        self.addCleanup(upstream.server_close)
        self.addCleanup(upstream.shutdown)
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            for scope in ("project", "library"):
                task = root / "tasks" / scope
                task.mkdir(parents=True)
                (task / "alpha.md").write_text("---\nname: alpha\ndescription: Reference procedure\n---\n\nReference steps.\n" + "测" * 65000)
                (task / "fixture").mkdir()
                (task / "fixture" / "input.txt").write_text("known relative fixture\n")
                (task / "task.json").write_text(json.dumps({"prompt": "Produce an independently verifiable result.",
                    "checks": [{"name": "input kept", "type": "file_unchanged", "path": "work/input.txt"},
                               {"name": "business result", "type": "file_regex", "path": "results/report.txt", "pattern": "^accepted task value$"}],
                    "skills": [{"name": "alpha", "file": "alpha.md"}],
                    "skill_eval": {"target": "alpha", "scope": scope, "applicable": True}}))
            config = root / "config.yaml"
            config.write_text(f"models:\n    providers:\n        - id: observed\n          base_url: http://127.0.0.1:{upstream.server_port}/v1\n"
                              "          model: observer\n          api_mode: chat_completions\n")
            spec = root / "protocol.json"
            spec.write_text(json.dumps({"benchmark": "skill-quality", "version": 1, "runs": 1, "budget": {"timeout_s": 20},
                "arms": [{"id": arm, "skill_variant": arm, "project_mode": "default", "planner": {"provider_id": "observed", "model": "observer"}}
                         for arm in ("original", "removed")]}))
            out = root / "out"
            self.assertEqual(pair.main(["--protocol", str(spec), "--task-root", str(root / "tasks"), "--config", str(config),
                                        "--zwai", os.environ["ZWAI_SKILL_EVAL_TEST_BINARY"], "--out", str(out)]), 0)
            result = json.loads(next(out.glob("*/report.json")).read_text())
            self.assertEqual(len(result["results"]), 4)
            for row in result["results"]:
                with self.subTest(task=row["task"], arm=row["skill_seed"]["variant"]):
                    self.assertTrue(row["passed"], row)
                    self.assertEqual(row["skill_seed"]["input_observation"], "verified")
                    self.assertTrue(row["workspace_binding"]["isolated"])
                    result_path = next(out.glob(f"*/arms/{row['skill_seed']['variant']}/runs/{row['task']}/*/workspace/results/report.txt"))
                    self.assertEqual(result_path.read_text(), "accepted task value")
                    self.assertEqual(row["skill_trajectory"]["successful_reads"], int(row["skill_seed"]["variant"] == "original"))
                    self.assertEqual(row["model_transport"]["requests"], row["model_transport"]["completed"])
                    if row["skill_seed"]["variant"] == "original":
                        self.assertEqual(row["skill_trajectory"]["reads"][0]["provenance"], "durable_skill_read")
                        trace_path = next(out.glob(f"*/arms/original/runs/{row['task']}/*/traces.json"))
                        events = [event for trace in json.loads(trace_path.read_text()) for event in trace["events"]]
                        clipped = next(e for e in events if e.get("skill_read"))
                        with self.assertRaises(json.JSONDecodeError):
                            json.loads(clipped["text"])

            direct_out = root / "direct-out"
            self.assertEqual(pair.runner.main(["--provider", "observed", "--config", str(config),
                "--task-root", str(root / "tasks"), "--runs", "1", "--review-wait", "0",
                "--zwai", os.environ["ZWAI_SKILL_EVAL_TEST_BINARY"], "--out", str(direct_out)]), 0)
            direct = json.loads(next(direct_out.glob("*/report.json")).read_text())
            self.assertEqual(len(direct["results"]), 2)
            for row in direct["results"]:
                with self.subTest(task=row["task"], entry="direct eval"):
                    self.assertTrue(row["passed"], row["checks"])
                    self.assertTrue(row["workspace_binding"]["isolated"])
                    result_path = next(direct_out.glob(f"*/runs/{row['task']}/*/workspace/results/report.txt"))
                    self.assertEqual(result_path.read_text(), "accepted task value")


if __name__ == "__main__":
    unittest.main()
