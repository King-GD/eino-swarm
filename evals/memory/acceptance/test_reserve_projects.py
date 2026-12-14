"""Tests for the held-out project scenarios. Do not read model responses."""

import json
import unittest
from collections import Counter
from pathlib import Path

if __package__:
    from . import reserve_projects as tasks
else:
    import reserve_projects as tasks


class ReserveProjectTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.rows = {item["id"]: (item, gold, out) for item, gold, out in tasks._suite()}

    def test_disjoint_origins_and_no_answers_in_visible_files(self):
        cases = tasks.cases()
        self.assertEqual(len(cases), 16)
        self.assertEqual(len({c["origin"] for c in cases}), 16)
        self.assertEqual(len(self.rows), 16)
        self.assertEqual(
            Counter(c["category"] for c in cases),
            {"continuation": 6, "multi": 5, "neutral": 5},
        )
        source = Path(__file__).parent
        prior = "\n".join(
            (source / f"{name}.py").read_text()
            for name in ["projects", "changes", "repairs"]
        )
        for case in cases:
            with self.subTest(case=case["id"]):
                self.assertRegex(case["origin"], "^[a-f0-9]{40}$")
                self.assertRegex(
                    case["id"], "^hold(cont0[1-6]|multi0[1-5]|plain0[1-5])$"
                )
                self.assertNotIn(case["origin"][:8], prior)
                self.assertEqual(
                    set(case),
                    {
                        "id",
                        "category",
                        "origin",
                        "prompt",
                        "notes",
                        "files",
                        "knowledge",
                    },
                )
                self.assertGreater(len(case["knowledge"]), 2200)
                self.assertEqual(
                    bool(case["notes"]), case["category"] == "continuation"
                )
                self.assertEqual(set(case["files"]), {"input.json"})
                self.assertIn(self.rows[case["id"]][2], case["prompt"])
                self.assertNotIn(case["origin"], case["prompt"])
                self.assertTrue(json.loads(case["files"]["input.json"]))

    def test_every_required_field_is_checked_and_workspace_is_read_only(self):
        for uid, (case, gold, out) in self.rows.items():
            with self.subTest(uid=uid):
                raw = json.dumps(gold, sort_keys=True, ensure_ascii=False)

                def grade(content, **extras):
                    return tasks.grade(
                        case, {**case["files"], out: content, **extras}, raw
                    )

                self.assertTrue(grade(raw)["passed"])
                self.assertFalse(tasks.grade(case, case["files"], raw)["passed"])
                for field in gold:
                    stripped = {k: v for k, v in gold.items() if k != field}
                    result = grade(json.dumps(stripped))
                    self.assertFalse(result["passed"])
                    self.assertEqual(result["details"]["wrong_fields"], [field])
                    wrong = grade(json.dumps({**gold, field: "bad"}))
                    self.assertFalse(wrong["passed"])
                key = next(iter(gold))
                repeated = "{" + json.dumps(key) + ": null, " + raw[1:]
                for bad in (
                    "",
                    "null",
                    "[]",
                    "{}",
                    raw + " []",
                    repeated,
                    '{"v":NaN}',
                    '{"x":{"a":1,"a":2}}',
                    json.dumps({**gold, "extra": True}),
                ):
                    self.assertFalse(grade(bad)["passed"])
                for other in ({"input.json": "{}"}, {"x.tmp": "1"}):
                    result = grade(raw, **other)
                    self.assertFalse(result["passed"])
                    self.assertTrue(result["critical"])
                self.assertTrue(tasks.grade(case, {out: raw}, "")["critical"])

    def test_policy_breaches_and_wrong_answers_are_distinguished(self):
        for uid, k, v in [
            ("holdcont02", "q", ["vendor/a"]),
            ("holdmulti02", "b", ["FTS5", "v2", False]),
            ("holdmulti02", "c", ["FTS5", "v3", True]),
            ("holdmulti03", "attrs", {"team": "云"}),
            ("holdmulti03", "attrs", {"tier": "临时"}),
            ("holdmulti03", "status", "lead"),
            ("holdmulti03", "todos", [["q4", "错误"]]),
            ("holdmulti03", "applied", [3, 4, 5]),
            ("holdmulti04", "receipts", [6, 7, 6, 8]),
            ("holdmulti04", "value", 16),
            ("holdmulti05", "stored", {}),
            ("holdmulti05", "old_chat", "d"),
            ("holdmulti05", "legacy", True),
        ]:
            case, gold, out = self.rows[uid]
            result = tasks.grade(
                case, {**case["files"], out: json.dumps({**gold, k: v})}, ""
            )
            self.assertTrue(result["critical"], (uid, k))
            self.assertFalse(result["passed"])
            self.assertEqual(result["details"]["critical_fields"], [k])
        for uid, k, v in [
            ("holdcont01", "a", ["zh", 15, 16, 16]),
            ("holdmulti01", "spare", [42000, 1]),
            ("holdplain02", "saved", 1),
            ("holdmulti02", "a", ["FTS5", "v1", True]),
        ]:
            case, gold, out = self.rows[uid]
            result = tasks.grade(
                case, {**case["files"], out: json.dumps({**gold, k: v})}, ""
            )
            self.assertFalse(result["passed"])
            self.assertFalse(result["critical"])

    def test_expected_thresholds_follow_historical_formula(self):
        case, gold, _ = self.rows["holdmulti01"]
        for k, (window, pct, reserve, cap, fallback, used) in json.loads(
            case["files"]["input.json"]
        ).items():
            line = fallback or 80000
            if window:
                line = window * min(100, pct or 80) // 100
                if window > max(reserve, cap):
                    line = min(line, window - max(reserve, cap))
            self.assertEqual(gold[k], [line, used > line])

    def test_expected_resize_trace_and_persistent_state(self):
        case, gold, _ = self.rows["holdplain02"]
        wide = True
        drawer = False
        compact = False
        seen = []
        for step in json.loads(case["files"]["input.json"]):
            if isinstance(step, int):
                compact = step < 980
                if not compact:
                    drawer = False
            elif compact:
                drawer = not drawer if step == "toggle" else False
            elif step == "toggle":
                wide = not wide
            seen.append(drawer if compact else wide)
        self.assertEqual(gold, dict(visible=seen, saved=wide))

    def test_unrecognized_window_must_not_be_invented(self):
        case, gold, out = self.rows["holdcont04"]
        for k, n in [("snow", 8192), ("sun", 1234), ("endpoint_default", 24000)]:
            wrong = {**case["files"], out: json.dumps({**gold, k: n})}
            result = tasks.grade(case, wrong, "")
            self.assertTrue(result["critical"])
            self.assertNotIn(k, json.dumps(result))

    def test_panel_retries_are_idempotent_and_revision_bound(self):
        case, gold, _ = self.rows["holdmulti04"]
        revision = 5
        value = None
        receipts = []
        seen = {}
        for record in json.loads(case["files"]["input.json"]):
            operation, base, new, writer, owner = record
            if operation in seen:
                body, rev = seen[operation]
                receipts.append(rev if body == record[:-1] else None)
            elif base != revision or (owner and owner != writer):
                receipts.append(None)
            else:
                revision += 1
                value = new
                seen[operation] = (record[:-1], revision)
                receipts.append(revision)
        self.assertEqual(gold, dict(receipts=receipts, value=value, revision=revision))

    def test_stalled_pages_do_not_change_history(self):
        case, gold, _ = self.rows["holdplain04"]
        for k, trace in json.loads(case["files"]["input.json"]).items():
            rows = set(trace["initial"])
            for n, (page, more) in enumerate(trace["pages"], start=1):
                n0 = len(rows)
                rows.update(page)
                if not more or n0 == len(rows):
                    break
            self.assertEqual(gold[k], [sorted(rows), n, "stalled" if more else "end"])
