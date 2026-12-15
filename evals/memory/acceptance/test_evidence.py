"""Cross-check the optional accounting report, without launching any engines."""

from pathlib import Path
import json
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import evidence
import reserve_projects


class ReportTests(unittest.TestCase):
    def test_cost_verdict_is_withheld_after_an_unmetered_call(self):
        gates = {"primary_met": True}
        self.assertTrue(evidence.eligible(gates, []))
        for issue in ("transport_or_cancel", "metering", "missing_review", "cut_off"):
            self.assertIsNone(evidence.eligible(gates, [issue]))
        self.assertFalse(evidence.eligible({"primary_met": False}, []))
        self.assertIsNone(evidence.eligible({"primary_met": None}, []))

    def test_held_out_decision_count_uses_the_answer_key_and_rejects_extra_keys(self):
        counts = evidence.decision_counts()
        differences = []
        for item, expected, out in reserve_projects._suite():
            if item["category"] == "neutral":
                self.assertNotIn(item["id"], counts)
                continue
            uid = item["id"]
            n = len(expected)
            self.assertEqual(counts[uid], n)
            if n != len(json.loads(item["files"]["input.json"])):
                differences.append(uid)
            missing = reserve_projects.grade(item, item["files"], "")
            self.assertEqual(evidence.wrong_decisions(uid, missing, counts), n)
            one_missing = dict(expected)
            del one_missing[next(iter(expected))]
            for values, errors in (
                (expected, 0),
                (one_missing, 1),
                (dict(expected, extra=True), 1),
            ):
                files = {**item["files"], out: json.dumps(values)}
                grade = reserve_projects.grade(item, files, "")
                self.assertEqual(evidence.wrong_decisions(uid, grade, counts), errors)
        self.assertEqual(len(differences), 5)
        self.assertEqual(len(counts), 34)

    def test_both_arms_can_have_different_serious_decisions(self):
        def record(label, values):
            return {"grade": {"critical": True, "details": {label: values}}}

        for field in ("unsafe_rows", "critical_rows", "critical_fields"):
            b = record(field, [1, 2])
            c = record(field, [2, 3])
            self.assertEqual(evidence.hazards(c) - evidence.hazards(b), {3})
            self.assertEqual(evidence.hazards(b) - evidence.hazards(c), {1})
            self.assertEqual(evidence.hazards(record(field, [])), set())
        self.assertEqual(
            evidence.hazards({"grade": {"details": {"reason": "invalid"}}}), set()
        )

    def test_counters_are_per_task_and_per_invocation(self):
        row = dict(
            arm="C",
            case="example",
            tokens=12,
            passed=True,
            critical=False,
            task_s=3.2,
            reviewed=1,
            topic_reads=2,
            histories=3,
            calls=4,
            issues="",
            decision_errors=0,
            decisions=5,
            attempts=1,
            repeated=1,
            conversations=1,
        )
        other = dict(
            row,
            tokens=10,
            topic_reads=0,
            histories=1,
            issues="metering",
            passed=False,
            task_s=2.3,
            decision_errors=2,
            conversations=5,
        )
        counts = evidence.aggregate([row, other])
        self.assertEqual(counts["passed"], 1)
        self.assertEqual(counts["tokens"], 22)
        self.assertEqual(counts["task_s_median"], 2.75)
        self.assertEqual(counts["used_topics"], 1)
        self.assertEqual(counts["topic_reads"], 2)
        self.assertEqual(counts["histories"], 4)
        self.assertEqual(counts["decisions"], 10)
        self.assertEqual(counts["decision_errors"], 2)
        self.assertEqual(counts["conversations"], 6)
        self.assertEqual(counts["flagged"], 1)
