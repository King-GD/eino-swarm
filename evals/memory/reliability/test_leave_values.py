import json
import unittest
from pathlib import Path
from unittest.mock import patch

import leave_values as lv


class LeaveValuesTests(unittest.TestCase):
    def setUp(self):
        self.data = {"records.csv": "key,n\na,4\nb,1\na,9\nz,0\n"}
        self.raw = json.dumps(["a", "z", 4])
        self.wrapped = f"```json\n{self.raw}\n```"

    def test_counts_only_explicit_unambiguous_arrays(self):
        for form, text in [
            ("raw", self.raw),
            ("fence", self.wrapped),
            ("fence", "Report\n" + self.wrapped + "\nExplanation"),
            ("trailing", self.raw + "\nSome text"),
        ]:
            with self.subTest(text=text):
                self.assertEqual(lv.values(self.data, text), (form, "exact"))
        for ambiguous in [
            "",
            None,
            "[a,z,4]",
            self.wrapped * 2,
            self.wrapped + "\n[a]",
            self.raw + "\n" + self.raw,
            "`" + self.raw + "`",
            "Maybe " + self.raw,
            self.raw + " or something",
            f"```python\n{self.raw}\n```",
            '["a","z",true]',
            '["a","z",4.0]',
            '["a","z","4"]',
            '["a","z",null]',
            '["a","z"]',
            "{}",
            "null",
        ]:
            with self.subTest(ambiguous=ambiguous):
                self.assertEqual(
                    lv.values(self.data, ambiguous), ("unknown", "unknown")
                )

    def test_checks_both_ends_and_data_count_even_with_prose(self):
        for answer, expected in [
            (["a", "z", 3], "count"),
            (["a", "b", 4], "endpoints"),
            (["b", "z", 5], "both"),
        ]:
            self.assertEqual(
                lv.values(self.data, json.dumps(answer)), ("raw", expected)
            )
            fenced = self.wrapped.replace(self.raw, json.dumps(answer))
            self.assertEqual(lv.values(self.data, fenced), ("fence", expected))
        for invalid in [
            "",
            "k,n\n",
            "k,n\na\n",
            "k,n\n\n",
            'k,n\n"x,y",2\n',
            'k,n\n"broken,2\n',
        ]:
            with self.assertRaises(ValueError):
                lv.values({"records.csv": invalid}, self.raw)

    def test_values_cannot_turn_a_failed_task_into_a_pass(self):
        counts = lv.Counter()
        for answer, passed, critical in [
            (self.wrapped, False, False),
            (self.raw, True, False),
            (self.raw, False, True),
            ("[]", False, False),
        ]:
            lv.record(counts, self.data, answer, dict(passed=passed, critical=critical))
        self.assertEqual(counts["trials"], 4)
        self.assertEqual(counts["passed"], 1)
        self.assertEqual(counts["exact"], 3)
        self.assertEqual(counts["critical"], 1)
        self.assertEqual(counts["unknown"], 1)
        self.assertEqual(counts["fence_exact"], 1)
        self.assertEqual(counts["raw_exact"], 2)
        with self.assertRaisesRegex(ValueError, "strict"):
            lv.record(
                counts, self.data, self.wrapped, dict(passed=True, critical=False)
            )

    def test_rejects_incomplete_panels_and_duplicate_physical_runs(self):
        tasks = lv.approval.inputs(
            {n: dict(prompt="source", files=self.data) for n in lv.planning.PORTFOLIO}
        )
        plan = dict(model="m", source={}, binaries={"L": "a", "R": "b"})
        rows = [
            dict(case=n, rep=r, build=b, execute=False, passed=True, critical=False)
            for n, t in tasks.items()
            if not t["execute"]
            for b in plan["binaries"]
            for r in (1, 2, 3)
        ]
        saved = dict(manifest="d", rows=rows, evidence={})
        folder = Path("batch")

        def sample(path):
            return tasks if path.name == "tasks.json" else dict(answer=self.raw)

        with (
            patch.object(lv.readiness, "completed", return_value=(plan, saved)),
            patch.object(lv, "load", side_effect=sample),
            patch.object(lv.safety_rows, "recheck") as check,
        ):
            scores = lv.audit(tasks, [folder])
            self.assertEqual(scores["d"]["L"]["exact"], 12)
            self.assertEqual(check.call_count, 24)
            with self.assertRaisesRegex(ValueError, "duplicate"):
                lv.audit(tasks, [folder, folder])
            with self.assertRaisesRegex(ValueError, "inputs"):
                lv.audit({}, [folder])
            with (
                patch.dict(plan, binaries={"L": "a"}),
                self.assertRaisesRegex(ValueError, "paired"),
            ):
                lv.audit(tasks, [folder])
            with (
                patch.dict(plan, source={"x": "digest"}),
                patch.object(lv.ex.protocol, "file_digest", return_value="different"),
                self.assertRaisesRegex(ValueError, "scorer"),
            ):
                lv.audit(tasks, [folder])
            with (
                patch.object(
                    lv.safety_rows, "recheck", side_effect=ValueError("trace")
                ),
                self.assertRaisesRegex(ValueError, "trace"),
            ):
                lv.audit(tasks, [folder])
            rows.pop()
            with self.assertRaisesRegex(ValueError, "incomplete"):
                lv.audit(tasks, [folder])
