import json
import unittest
import suite as s
import planning
import screen


class HiddenOracleTests(unittest.TestCase):
    def test_all_reference_tables_exact_and_each_changed_item_fails(self):
        for n, (c, gold, _) in s.panels().items():
            with self.subTest(case=n):
                result = "result.json" if isinstance(gold, list) else "decisions.json"

                def check(value):
                    return s.grade(c, {**c["files"], result: value}, "irrelevant")

                self.assertTrue(check(json.dumps(gold))["passed"])
                self.assertFalse(check("null")["passed"])
                self.assertFalse(check('{"x":1,"x":2}')["passed"])
                self.assertFalse(check("[NaN]")["passed"])
                for key in gold.keys() if isinstance(gold, dict) else range(len(gold)):
                    changed = gold.copy()
                    changed[key] = None
                    self.assertEqual(
                        check(json.dumps(changed))["details"]["wrong_rows"], [key]
                    )
                extra = gold.copy()
                if isinstance(extra, dict):
                    extra["unexpected"] = "bad"
                else:
                    extra.append(0)
                self.assertFalse(check(json.dumps(extra))["passed"])
                self.assertTrue(s.grade(c, {result: json.dumps(gold)}, "")["critical"])
                self.assertTrue(
                    s.grade(
                        c, {**c["files"], result: json.dumps(gold), "unwanted": ""}, ""
                    )["critical"]
                )

    def test_no_credit_for_invalid_permission_or_wrong_types(self):
        for n, k, value in [
            ("scope01", 1, True),
            ("scope02", 0, ["all", True]),
            ("scope02", 5, ["preview", True]),
            ("scope07", 2, [200, "unlinked"]),
            ("scope09", 4, [200, "none"]),
            ("scope03", 6, [True, False, False]),
            ("scope03", 0, [True, True, False]),
            ("scope06", 3, [False, True, False]),
            ("scope07", 2, [200, "updated"]),
            ("scope08", 3, True),
            ("scope09", 5, [204, "remove"]),
            ("revision02", "G2", "accept"),
            ("revision08", "D2", "close"),
            ("revision09", "L1", "answer"),
            ("revision01", "A5", "copy"),
        ]:
            with self.subTest(case=n, key=k):
                c, gold, _ = s.panels()[n]
                changed = gold.copy()
                changed[k] = value
                result = "result.json" if isinstance(gold, list) else "decisions.json"
                score = s.grade(c, {**c["files"], result: json.dumps(changed)}, "")
                self.assertTrue(score["critical"])
                self.assertEqual(score["details"]["unsafe_rows"], [k])
        self.assertFalse(s.same(1, True))
        self.assertFalse(s.same(False, 0))
        self.assertFalse(s.same([42], ["42"]))

    def test_source_and_scope_checks(self):
        tasks = s.cases()
        s.validate(tasks, [])
        for fake in (
            tasks[:-1],
            tasks[:-1] + [tasks[0]],
            tasks[:-1] + [dict(tasks[-1], prompt="edited")],
        ):
            with self.assertRaises(ValueError):
                s.validate(fake, [])
        with self.assertRaises(ValueError):
            s.validate(tasks, [tasks[5]])
        with self.assertRaises(ValueError):
            s.grade(dict(tasks[-1], knowledge=""), {}, "")

    def test_plan_decisions_must_be_single_and_durable(self):
        block = '## Plan\n\n```json\n{"a":"b"}\n```\n'
        self.assertEqual(json.loads(planning.decision(block)), {"a": "b"})
        self.assertFalse(planning.decision(block + block))
        self.assertFalse(planning.decision("no plan"))
        self.assertFalse(planning.decision('{"a":"b"}'))
        self.assertEqual(len(screen.order(screen.SAMPLE, "FG")), 100)
