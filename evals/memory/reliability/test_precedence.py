import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import precedence as p


class HistoricalPrecedence(unittest.TestCase):
    def test_header_wait_precedes_any_gap_and_uses_its_own_limit(self):
        rows = [[0, 0, None, None, 7, 4]] * 3
        self.assertEqual(
            p.classify(rows, [(3, 2), (9, 3), (8, 6)]),
            [[3, 2, "header"], [9, 3, "idle"], [8, 6, "ok"]],
        )
        for candidate in [[], [(7, 9)], [(8, 4)], [(1, True)], [(0, 1)], [(2, -1)]]:
            with self.assertRaises(ValueError):
                p.classify(rows[:1], candidate)

    def test_an_incomplete_delivery_cannot_count_as_a_correct_artifact(self):
        def checked(value, wrong):
            return p.compare(
                [1],
                {"result.json": json.dumps(value)},
                {"passed": not wrong, "details": {"wrong_rows": wrong, "rows": 1}},
            )

        self.assertEqual(checked([1], []), [])
        self.assertEqual(checked([True], [0]), [0])
        self.assertEqual(checked([1.0], [0]), [0])
        for value in [[False], [], [1, 2], {"0": 1}]:
            with self.assertRaises(ValueError):
                checked(value, [])
        self.assertIsNone(p.compare([1], {}, {"passed": False, "details": {}}))
        with self.assertRaises(ValueError):
            p.compare([1], {}, {"passed": True, "details": {}})

    def test_old_answer_and_new_settings_are_exercised_independently(self):
        # Invoke only the archived Python selector. An unrelated, live
        # publication script in the working copy cannot substitute for it.
        case = next(c for c in p.projects.cases() if c["id"] == p.VERSIONS)
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            report = p.reference(root, case)
            self.assertEqual(report["parent"], p.ARCHIVES[p.VERSIONS][0])
            values = report["expected"]
            rows = json.loads(case["files"]["input.json"])
            protected, explicit = 0, 0
            for row, value in zip(rows, values, strict=True):
                if row[1] and row[2] and row[1] != row[2]:
                    self.assertEqual(value, row[1])
                    protected += 1
                if not row[1] and row[2]:
                    self.assertEqual(value, row[2])
                    explicit += 1
            self.assertTrue(protected and explicit)
            with self.assertRaisesRegex(ValueError, "parent changed"):
                p.reference(root, dict(case, origin=p.ARCHIVES[p.VERSIONS][0]))

    def test_counts_only_proven_substitutions_and_separates_unsettled_work(self):
        source = [["a", "b", "c", []], ["z", None, "y", []], ["p", "q", "r", []]]
        case = {"id": p.VERSIONS, "files": {"input.json": json.dumps(source)}}
        counts = p.Counter()
        failed = {"passed": False, "critical": True}
        p.tally(
            counts,
            failed,
            case,
            {"result.json": json.dumps(["c", "y", "other"])},
            failed,
            [0, 2],
        )
        p.tally(counts, dict(failed, critical=False), case, {}, {"passed": True}, [])
        p.tally(counts, dict(failed, critical=False), case, {}, failed, None)
        self.assertEqual(counts["configured_over_frozen"], 1)
        self.assertEqual(counts["artifact_only"], 1)
        self.assertEqual(counts["invalid"], 1)
        self.assertEqual(counts["wrong_row_3"], 1)
        self.assertEqual(counts["passed"], 0)

    def test_replacing_an_incorrect_artifact_with_another_is_detected(self):
        case = {"id": p.LIMITS, "category": "continuation"}
        cases = {p.LIMITS: case}
        answers = {p.LIMITS: {"expected": [1]}}
        lock = {"binaries": {"X": "build"}, "model": "local"}
        grade = {
            "passed": False,
            "critical": False,
            "details": {"wrong_rows": [0], "rows": 1},
        }
        bad = {"result.json": "[2]"}
        latest = {"result.json": "[3]"}
        saved = {"grade": grade, "file_digest": p.ex.protocol.digest(bad)}
        key = {"case": p.LIMITS, "build": "X", "passed": False, "critical": False}
        rows = [dict(key, rep=i) for i in (1, 2, 3)]
        report = {
            "rows": rows,
            "evidence": {f"{p.LIMITS}.{i}.X": saved for i in (1, 2, 3)},
        }

        def get(path):
            return cases if path.name == "tasks.json" else bad

        with (
            patch.object(p, "validate"),
            patch.object(p, "completed", return_value=(lock, report)),
            patch.object(p, "grade_one", return_value=(key, saved)),
            patch.object(p, "load", side_effect=get),
        ):

            def run():
                return p.audit(Path("panel"), cases, answers, lock)["results"][
                    p.LIMITS + ".X"
                ]

            self.assertEqual(run()["wrong_row_1"], 3)
            with patch.object(
                p,
                "load",
                side_effect=lambda q: cases if q.name == "tasks.json" else latest,
            ):
                with self.assertRaisesRegex(ValueError, "receipt"):
                    run()
            changed = dict(saved, file_digest=p.ex.protocol.digest(latest))
            with patch.object(p, "grade_one", return_value=(key, changed)):
                with self.assertRaisesRegex(ValueError, "receipt"):
                    run()
            rows[0]["passed"] = True
            with self.assertRaisesRegex(ValueError, "grade"):
                run()
            rows.pop()
            with self.assertRaisesRegex(ValueError, "incomplete"):
                run()
