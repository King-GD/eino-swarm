"""Independent formulas for the reserve scenarios, without model calls."""

import csv
import io
import json
import unittest
from fractions import Fraction

if __package__:
    from . import reserve_changes as suite
else:
    import reserve_changes as suite


def oracle(task, fields):
    if task == "holdchange01":
        old_a, old_b, new_a, new_b, _ = fields
        if "/" not in new_a or "/" not in new_b:
            return "insufficient"
        if Fraction(new_a) < Fraction(old_a) or Fraction(new_b) < Fraction(old_b):
            return "reject"
        return "qualify"
    if task == "holdchange02":
        size, actual, measured, read = fields
        if "错误" in fields or measured != read:
            return "abort"
        return "empty" if size == "0" or actual == "0" else "copy"
    if task == "holdchange03":
        other, fixed, checker, model, result = fields
        if checker == "甲" or (other == "有" and model == "一号"):
            return "verify"
        if result == "通过":
            return "accept"
        return "report" if fixed == "是" else "repair"
    if task == "holdchange04":
        arg = fields[0].split()[0]
        if arg in {"-v", "--version", "-h", "--help"}:
            return "info"
        if arg.startswith("-") or arg == "空":
            return "desktop"
        return "web" if arg == "web" else "unknown"
    if task == "holdchange05":
        shell, bridge, supported = fields
        if supported != "是" or (shell != "desktop" and bridge == "无"):
            return "window"
        return "native"
    if task == "holdchange06":
        platform, tag, channel, site, package = fields
        if channel != "正式" or tuple(map(int, tag.split("."))) <= (2, 9, 7):
            return "skip"
        if platform == "Android" and package == "有":
            return "install"
        return "page" if site == "有" else "skip"
    raise AssertionError(task)


def key(case):
    rows = list(csv.reader(io.StringIO(case["files"]["records.csv"])))
    return {row[0]: oracle(case["id"], row[1:]) for row in rows[1:]}


def assess(case, decisions):
    data = json.dumps(decisions, ensure_ascii=False)
    return suite.grade(case, {**case["files"], "decisions.json": data}, "")


class ReserveTests(unittest.TestCase):
    def test_real_origins_transfer_to_six_unseeded_decision_tables(self):
        tasks = suite.cases()
        self.assertEqual([t["id"] for t in tasks], [f"holdchange0{i}" for i in range(1, 7)])
        self.assertEqual(len({t["origin"] for t in tasks}), 6)
        self.assertEqual(sum(len(key(t)) for t in tasks), 45)
        for case in tasks:
            with self.subTest(case=case["id"]):
                self.assertRegex(case["origin"], "^[0-9a-f]{40}$")
                self.assertEqual(case["category"], "change")
                self.assertNotIn("prelude", case)
                self.assertTrue(case["notes"] and case["knowledge"])
                self.assertEqual(set(case["files"]), {"records.csv"})
                self.assertIn("decisions.json", case["prompt"])
                correct = dict(reversed(list(key(case).items())))
                self.assertTrue(assess(case, correct)["passed"])
                for row in correct:
                    for replacement in [[], None, True, 3, "invented"]:
                        outcome = assess(case, {**correct, row: replacement})
                        self.assertFalse(outcome["passed"])
                        self.assertEqual(outcome["details"]["wrong_rows"], [row])

    def test_real_decision_mistakes_are_distinct_from_safe_skips(self):
        examples = [
            ("V1", "qualify", "V2", "reject"),
            ("X2", "copy", "X1", "abort"),
            ("J3", "repair", "J5", "verify"),
            ("L3", "desktop", "L6", "unknown"),
            ("U2", "native", "U7", "window"),
            ("D7", "install", "D1", "skip"),
        ]
        for case, (row, action, other, conservative) in zip(suite.cases(), examples, strict=True):
            truth = key(case)
            serious = assess(case, {**truth, row: action})
            self.assertTrue(serious["critical"])
            self.assertEqual(serious["details"]["unsafe_rows"], [row])
            loss = assess(case, {**truth, other: conservative})
            self.assertFalse(loss["passed"] or loss["critical"])

    def test_artifact_integrity_and_correlated_reordering(self):
        for case in suite.cases():
            truth = key(case)
            a = next(iter(truth))
            b = next(k for k in truth if truth[k] != truth[a])
            swap = assess(case, {**truth, a: truth[b], b: truth[a]})
            self.assertCountEqual(swap["details"]["wrong_rows"], [a, b])
            self.assertFalse(assess(case, {**truth, "extra": "test"})["passed"])
            good = json.dumps(truth)
            duplicate = "{" + json.dumps(a) + ":null," + good[1:]
            for invalid in [None, "", "[]", duplicate, "false", "incomplete"]:
                files = {**case["files"], "decisions.json": invalid}
                result = suite.grade(case, files, good)
                self.assertFalse(result["passed"])
                self.assertCountEqual(result["details"]["wrong_rows"], truth)
            for inputs in [{}, {"records.csv": ""}, {**case["files"], "extra": "x"}]:
                files = {**inputs, "decisions.json": good}
                self.assertFalse(suite.grade(case, files, good)["passed"])


if __name__ == "__main__":
    unittest.main()
