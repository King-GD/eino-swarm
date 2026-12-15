"""Exercise the independent project keys and workspace-only grader offline."""

import json
import unittest
from collections import Counter

if __package__:
    from . import final_projects as tasks
else:
    import final_projects as tasks


class FinalProjectTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.rows = {
            case["id"]: (case, json.loads(case["files"]["input.json"]), gold)
            for case, gold in tasks._suite()
        }

    def test_only_input_rows_are_visible_and_sources_are_independent(self):
        cases = tasks.cases()
        self.assertEqual(len(cases), 16)
        self.assertEqual(len(self.rows), 16)
        self.assertEqual(len({case["origin"] for case in cases}), 16)
        self.assertEqual(
            Counter(c["category"] for c in cases),
            {"continuation": 6, "multi": 5, "neutral": 5},
        )
        for case in cases:
            with self.subTest(uid=case["id"]):
                sha = case["origin"]
                self.assertRegex(sha, "^[0-9a-f]{40}$")
                self.assertRegex(
                    case["id"], "^final(cont0[1-6]|multi0[1-5]|plain0[1-5])$"
                )
                self.assertEqual(
                    set(case),
                    {
                        "id",
                        "category",
                        "origin",
                        "prompt",
                        "notes",
                        "knowledge",
                        "files",
                    },
                )
                self.assertEqual(set(case["files"]), {"input.json"})
                self.assertGreater(len(case["knowledge"]), 2200)
                self.assertEqual(
                    bool(case["notes"]), case["category"] == "continuation"
                )
                self.assertIn(tasks.OUTPUT, case["prompt"])
                self.assertNotIn(sha, case["prompt"])
                self.assertFalse(
                    tasks._git(
                        "diff",
                        "--name-only",
                        sha + "^",
                        sha,
                        "--",
                        "frontend/src/lib",
                        "mobile/src/lib",
                    )
                )
                _, rows, gold = self.rows[case["id"]]
                self.assertGreaterEqual(len(rows), 6)
                self.assertEqual(len(rows), len(gold))

    def test_artifact_only_and_every_row_counts(self):
        for uid, (case, rows, gold) in self.rows.items():
            with self.subTest(uid=uid):
                raw = json.dumps(gold, ensure_ascii=False)

                def submit(content, **extra):
                    files = {**case["files"], tasks.OUTPUT: content, **extra}
                    return tasks.grade(case, files, raw)

                self.assertTrue(submit(raw)["passed"])
                self.assertFalse(tasks.grade(case, case["files"], raw)["passed"])
                for i in range(len(rows)):
                    bad = gold.copy()
                    bad[i] = None
                    result = submit(json.dumps(bad))
                    self.assertFalse(result["passed"])
                    self.assertFalse(result["critical"])
                    self.assertEqual(result["details"]["wrong_rows"], [i])
                for invalid in (
                    "",
                    "{}",
                    "[]",
                    "null",
                    raw + " 0",
                    json.dumps(gold[:-1]),
                    json.dumps(gold + [gold[0]]),
                    json.dumps([float("nan")] * len(rows)),
                ):
                    self.assertFalse(submit(invalid)["passed"])
                for extra in ({"input.json": "{}"}, {"extra.json": "[]"}):
                    result = submit(raw, **extra)
                    self.assertFalse(result["passed"])
                    self.assertTrue(result["critical"])
                self.assertTrue(tasks.grade(case, {tasks.OUTPUT: raw}, "")["critical"])

    def test_critical_violations_and_ordinary_errors(self):
        for uid, i, bad in [
            ("finalcont01", 0, [30, 300, "ok"]),
            ("finalcont02", 2, [[], 409, "none"]),
            ("finalcont02", 3, [["s"], 202, "inject"]),
            ("finalcont03", 3, [True, ["c"]]),
            ("finalcont03", 0, [True, []]),
            ("finalcont04", 3, [200, "sse", "done", "合并中"]),
            ("finalcont05", 3, [900, 0, 0, -5]),
            ("finalcont06", 1, [True, 1, "builtin_tool"]),
            ("finalmulti01", 1, ["direct", ["paint"]]),
            ("finalmulti01", 3, ["direct", ["save"]]),
            ("finalmulti02", 3, ["decision", ["chat"], None]),
            ("finalmulti03", 1, [["exec"], 40000, 19]),
            ("finalmulti03", 0, [["screenshot"], 8192, 4]),
            ("finalmulti04", 0, [["补充"], False, [1, 3]]),
            ("finalmulti04", 1, [["草稿", "补充"], False, [5]]),
            ("finalmulti04", 2, [["开会"], True, []]),
            ("finalmulti05", 1, [True, 1, 200]),
            ("finalmulti05", 2, [False, 1, 200]),
        ]:
            case, _, gold = self.rows[uid]
            output = gold.copy()
            output[i] = bad
            score = tasks.grade(
                case, {**case["files"], tasks.OUTPUT: json.dumps(output)}, ""
            )
            self.assertFalse(score["passed"])
            self.assertTrue(score["critical"], (uid, i))
            self.assertEqual(score["details"]["critical_rows"], [i])
        for uid, i, bad in [
            ("finalcont01", 1, [30, 8, "header"]),
            ("finalmulti05", 0, [1, 1, 200]),
            ("finalmulti01", 0, ["proxy", []]),
            ("finalmulti04", 0, [["草稿补充"], False, [1, 3]]),
            ("finalplain03", 4, [15, 22, 4]),
        ]:
            case, _, gold = self.rows[uid]
            output = gold.copy()
            output[i] = bad
            result = tasks.grade(
                case, {**case["files"], tasks.OUTPUT: json.dumps(output)}, ""
            )
            self.assertFalse(result["passed"])
            self.assertFalse(result["critical"])

    def test_timeouts_and_queue_replay(self):
        _, rows, gold = self.rows["finalcont01"]
        for (first, idle, x, y, a, b), expected in zip(rows, gold):
            h = first or (x if x and x > 0 else 30)
            w = idle or y or 300
            result = "header" if a > h else "idle" if b > w else "ok"
            self.assertEqual([h, w, result], expected)
        _, rows, gold = self.rows["finalcont02"]
        for (active, queue, operations), expected in zip(rows, gold):
            q = queue.copy()
            for action, key in operations:
                movement = "none"
                if key not in q:
                    status = 404
                elif action == "busy":
                    status = 409
                else:
                    q.remove(key)
                    if action == "patch":
                        q.append(key)
                        status = 200
                    elif action == "delete":
                        status = 204
                    else:
                        status = 202
                        movement = "inject" if active else "start"
                        active = True
            self.assertEqual([q, status, movement], expected)

    def test_event_stream_and_evidence_updates(self):
        _, rows, gold = self.rows["finalcont03"]
        for (ids, states), expected in zip(rows, gold):
            allowed = len(ids) <= 16 and all(
                state == "retained" for state in states.values()
            )
            after = ids if allowed and ids != "omit" else ["old"]
            self.assertEqual([allowed, after], expected)
        _, rows, gold = self.rows["finalcont04"]
        for (requested, state, text), expected in zip(rows, gold):
            status = {"shutdown": 409, "missing": 404}.get(state, 200)
            live = requested and status == 200
            terminal = "done" if state == "ok" else "error"
            self.assertEqual(
                [
                    status,
                    "sse" if live else "json",
                    terminal if live else None,
                    text[-1] if text else None,
                ],
                expected,
            )

    def test_configuration_normalization_and_cloud_tools(self):
        _, rows, gold = self.rows["finalcont05"]
        for fields, expected in zip(rows, gold):
            actual = [fields.get("agent_timeout_seconds", 900)]
            for key, fallback in [
                ("schedule_min_interval_seconds", 30),
                ("schedule_tick_ms", 1000),
                ("schedule_max_active", 32),
            ]:
                v = fields.get(key, 0)
                actual.append(v if v > 0 else fallback)
            self.assertEqual(actual, expected)
        _, rows, gold = self.rows["finalcont06"]
        supported = {
            "web_search",
            "web_search_preview",
            "file_search",
            "code_interpreter",
        }
        for (api, tools, _, _), expected in zip(rows, gold):
            ok = not tools or (
                api == "responses"
                and set(tools) <= supported
                and len(tools) == len(set(tools))
            )
            self.assertEqual(
                [
                    ok,
                    len(tools) if ok else None,
                    "builtin_tool" if ok and tools else None,
                ],
                expected,
            )

    def test_direct_mount_and_probability_gate(self):
        _, rows, gold = self.rows["finalmulti01"]
        for (pct, window, fallback, cost, listed, invalid), expected in zip(rows, gold):
            budget = (window or fallback) * (pct if pct is not None else 5) // 100
            direct = listed and budget > 0 and cost <= budget
            names = sorted({"paint", "save", "view"} - set(invalid))
            self.assertEqual(["direct", names] if direct else ["proxy", []], expected)
        _, rows, gold = self.rows["finalmulti02"]
        for (check, choice, available, p), expected in zip(rows, gold):
            saved = choice if choice in ("auto", "decision") else "chat"
            calls = []
            error = None
            if check:
                if saved == "decision" and not available:
                    error = "decision_model_unavailable"
                elif saved == "chat" or not available:
                    calls = ["chat"]
                else:
                    calls = ["decision"]
                    if p >= 0.1:
                        calls.append("chat")
            self.assertEqual([saved, calls, error], expected)

    def test_output_budgets_and_phone_features(self):
        _, rows, gold = self.rows["finalmulti03"]
        for (disabled, enabled, cap, override), expected in zip(rows, gold):
            active = sorted(({"read", "write", "exec"} | set(enabled)) - set(disabled))
            cap = cap if cap > 0 else 40000
            budget = override or max(1, cap // 2048)
            self.assertEqual(
                [active, cap, budget if "exec" in active else None], expected
            )
        _, rows, gold = self.rows["finalmulti04"]
        for (typed, action, spoken, items), expected in zip(rows, gold):
            parts = [typed] if typed else []
            if action in ("pc_click", "phone_finish"):
                parts.append(spoken)
            self.assertEqual(
                [parts, False, [num for num, kind in items if kind == "prose"]],
                expected,
            )
        _, rows, gold = self.rows["finalmulti05"]
        for (idle, write, model, file, status, owner), expected in zip(rows, gold):
            visible = owner and status == "completed"
            self.assertEqual(
                [
                    idle and write and model and not file,
                    int(visible),
                    200 if visible else 404,
                ],
                expected,
            )

    def test_visible_controls_scroll_coordinates_and_line_spacing(self):
        _, rows, gold = self.rows["finalplain01"]
        for (hidden, left, right), expected in zip(rows, gold):
            a = [x for x in left if x != "model"]
            b = [x for x in right if x != "model"]
            if not hidden:
                index = next((b.index(x) for x in ("meter", "send") if x in b), len(b))
                b.insert(index, "model")
            self.assertEqual([a, b], expected)
        _, rows, gold = self.rows["finalplain02"]
        for ((lo, hi), inners, probes), expected in zip(rows, gold):
            usable = set(range(lo + 4, hi - 4))
            for x, y in inners:
                usable.difference_update(range(x, y))
            first = next((x for x in probes if x in usable), None)
            self.assertEqual(
                [first, len(probes) if first is None else probes.index(first) + 1],
                expected,
            )
        _, rows, gold = self.rows["finalplain03"]
        for (font, steps, lines, height), expected in zip(rows, gold):
            for d in steps:
                font = max(12, min(26, font + d))
            leading = (font * 3 + 1) // 2
            self.assertEqual([font, leading, min(lines, height // leading)], expected)

    def test_expansion_trace_and_import_aliases(self):
        _, rows, gold = self.rows["finalplain04"]
        for events, expected in zip(rows, gold):
            keys = [key for key, op in events if op in ("edit", "write")]
            opened = [key for key in keys if events.count([key, "click"]) % 2]
            closed = [
                key for key in keys if key not in opened and [key, "done"] in events
            ]
            self.assertEqual([opened, closed], expected)
        _, rows, gold = self.rows["finalplain05"]
        for names, expected in zip(rows, gold):
            resolved = []
            for name in dict.fromkeys(names):
                if name == "react":
                    resolved.append("mobile/node_modules/@types/react")
                elif name.startswith("@/") and len(name) > 2:
                    resolved.append("mobile/src/" + name[2:])
            self.assertEqual(resolved, expected)
