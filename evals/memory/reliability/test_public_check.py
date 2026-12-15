"""The optional review sees receipts and proposals, never grader data."""

import json
import unittest

import brief_review
import public_check as probe


class PublicReview(unittest.TestCase):
    def setUp(self):
        self.case = {
            "knowledge": "unseen\n原版已停止使用",
            "prompt": "Use current records",
            "notes": ["old note"],
            "expected": "hidden decision",
        }
        item = dict(source="KNOWLEDGE.md", byte_offset=7, text="原版已停止使用")
        page = dict(success=True, items=[item, dict(source="other", text="secret")])
        self.rows = []

        def event(kind, call="", text="", agent="manager"):
            self.rows.append(
                dict(
                    seq=len(self.rows),
                    kind=kind,
                    agent_id=agent,
                    tool_call_id=call,
                    text=text,
                )
            )

        event("generation_started")
        event("tool_call", "file", "read({})")
        event("tool_call", "doc", "read_project_topic({})")
        event("tool_result", "unpaired", "not observed")
        event("tool_result", "file", "another run", "worker")
        event("tool_result", "doc", json.dumps(page))
        event("tool_result", "file", "four active")
        event("generation_started")
        event("tool_call", "out", 'write({"file_path":"file","content":"all six"})')
        event("tool_call", "later", "read({})")
        event("tool_result", "later", "observed too late")

    def test_only_matched_prior_manager_tool_results_can_support_a_flag(self):
        trace = dict(events=self.rows)
        data, path, seq = probe.extract(trace, self.case)
        self.assertEqual((path, seq), ("file", 8))
        self.assertEqual(probe.batch(trace, seq), [8, 9])
        self.assertEqual(
            data,
            dict(
                assignment=self.case["prompt"],
                notes=self.case["notes"],
                observations=["four active"],
                references=["原版已停止使用"],
                proposal="all six",
            ),
        )
        match = dict(proposal="six", rule="停止", fact="four", issue="different count")
        self.assertTrue(probe.grounded(match, data))
        for field, value in (
            ("proposal", "Six"),
            ("rule", "unseen"),
            ("rule", "hidden decision"),
            ("fact", "another run"),
            ("issue", ""),
            ("issue", 1),
            ("extra", "unexpected"),
        ):
            self.assertFalse(probe.grounded({**match, field: value}, data))

    def test_missing_reads_or_changed_document_must_not_be_silently_used(self):
        trace = dict(events=self.rows)
        with self.assertRaises(ValueError):
            probe.extract(trace, dict(self.case, knowledge="changed"))
        self.rows[5]["err"] = "interrupted"
        self.assertEqual(probe.extract(trace, self.case), "no_prior_topic")
        self.rows[6]["tool_call_id"] = "other"
        self.assertEqual(probe.extract(trace, self.case), "no_prior_read")

    def test_brief_review_rejects_unverified_and_multiple_allegations(self):
        data, _, _ = probe.extract(dict(events=self.rows), self.case)
        hit = dict(proposal="six", rule="停止", fact="four", issue="different group")
        for rows in ([], [hit]):
            raw = json.dumps(dict(conflicts=rows))
            self.assertEqual(brief_review.check(raw, data), rows)
        for rows in ([hit, hit], [dict(hit, rule="absent")], ["guess"], None):
            with self.assertRaises(ValueError):
                brief_review.check(json.dumps(dict(conflicts=rows)), data)
