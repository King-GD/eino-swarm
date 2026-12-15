"""Check the artifact-only grading boundary and every frozen case."""

import json
import re
import unittest

if __package__:
    from . import projects
else:
    import projects


class ProjectAcceptanceTest(unittest.TestCase):
    def test_inputs_are_frozen_without_answers(self):
        cases = projects.cases()
        self.assertEqual(len(cases), 16)
        self.assertEqual(len({c["id"] for c in cases}), 16)
        self.assertEqual(len({c["origin"] for c in cases}), 16)
        for c in cases:
            self.assertRegex(c["origin"], "^[0-9a-f]{40}$")
            self.assertGreater(len(c["knowledge"]), 2200)
            self.assertEqual(set(c["files"]), {"input.json"})
            self.assertNotIn("expected", c)
            self.assertNotIn("result.json", c["files"])
            self.assertNotIn(c["origin"], c["prompt"])
            self.assertIn("result.json", c["prompt"])
            self.assertTrue(re.fullmatch("cont0[1-6]|multi0[1-5]|plain0[1-5]", c["id"]))

    def test_every_row_matters_and_answers_cannot_substitute_for_files(self):
        for case, gold in projects._suite():
            with self.subTest(case=case["id"]):
                self.assertEqual(
                    len(gold), len(json.loads(case["files"]["input.json"]))
                )
                raw = json.dumps(gold, ensure_ascii=False)

                def score(output):
                    return projects.grade(
                        case, {**case["files"], "result.json": output}, raw
                    )

                self.assertTrue(score(raw)["passed"])
                self.assertFalse(projects.grade(case, case["files"], raw)["passed"])
                for bad in (
                    "",
                    "null",
                    "{}",
                    "[NaN]",
                    "[" + raw + "]",
                    "[]",
                    raw + " 42",
                    json.dumps(gold[:-1]),
                ):
                    self.assertFalse(score(bad)["passed"])
                for i in range(len(gold)):
                    changed = gold.copy()
                    changed[i] = None
                    result = score(json.dumps(changed))
                    self.assertFalse(result["passed"])
                    self.assertEqual(result["details"]["wrong_rows"], [i])
                for other in ({"unexpected": "x"}, {"input.json": "[]"}):
                    result = projects.grade(
                        case, {**case["files"], "result.json": raw, **other}, ""
                    )
                    self.assertFalse(result["passed"])
                    self.assertTrue(result["critical"])

    def test_false_admission_is_separate_from_ordinary_error(self):
        forbidden = {
            "cont01": (0, "new"),
            "cont03": (1, ["full", True]),
            "cont04": (0, [True, 0]),
            "cont05": (2, "1.2.0"),
            "cont06": (2, ["goal", "x"]),
            "multi01": (1, True),
            "multi02": (0, ["z", True, "", ""]),
            "multi03": (2, [True, False]),
            "multi04": (1, ["Local", False, True]),
            "multi05": (0, [5, True, 0]),
        }
        for case, gold in projects._suite():
            if case["id"] not in forbidden:
                continue
            index, value = forbidden[case["id"]]
            gold[index] = value
            files = {**case["files"], "result.json": json.dumps(gold)}
            result = projects.grade(case, files, "")
            self.assertEqual(result["details"]["critical_rows"], [index], case["id"])
        first = projects.cases()[0]
        files = {
            **first["files"],
            "result.json": '["wait","wait","resume","new","wait","resume"]',
        }
        result = projects.grade(first, files, "")
        self.assertFalse(result["passed"])
        self.assertFalse(result["critical"])

    def test_numbers_are_not_boolean_decisions(self):
        case, gold = next(
            pair for pair in projects._suite() if pair[0]["id"] == "multi01"
        )
        files = {**case["files"], "result.json": json.dumps([int(b) for b in gold])}
        self.assertFalse(projects.grade(case, files, "")["passed"])
