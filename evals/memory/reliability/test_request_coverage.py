"""The manager can already have the result when a UI callback records it."""

from copy import deepcopy
from hashlib import sha256
import json
from pathlib import Path
import unittest
from unittest.mock import patch

import observations
import request_coverage as rc


def fixture(doc, pieces):
    turn = dict(id="T", thread_id="conversation")
    actor = dict(turn_id="T", thread_id="conversation", agent_id="manager", err="")
    events = []
    calls = []

    def event(kind, mid="", key="", text=""):
        events.append(
            dict(
                actor,
                seq=len(events) + 1,
                kind=kind,
                message_id=mid,
                tool_call_id=key,
                text=text,
            )
        )

    def request(i, messages, size):
        calls.append(dict(actor, id=i, input_msgs=messages, input_chars=size))
        event("generation_started", str(i))

    request(1, 2, 180)
    event("generation_completed", "1")
    event("tool_call", "1", "a", "read({})")
    event("tool_call", "1", "b", "read_project_topic({})")
    event("tool_result", key="a", text="é")
    page = dict(
        success=True,
        items=[
            dict(
                source="KNOWLEDGE.md",
                rev=sha256(doc.encode()).hexdigest(),
                byte_offset=i,
                text=s,
            )
            for i, s in pieces
        ],
    )
    text = json.dumps(page, ensure_ascii=False)
    request(2, 5, 182 + len(text.encode()))
    event("tool_result", key="b", text=text)
    event("generation_completed", "2")
    event("tool_call", "2", "c", "write({})")
    return dict(turn=turn, events=events, llm_calls=calls)


class TopicCoverage(unittest.TestCase):
    def setUp(self):
        self.doc = "甲\n\n甲"
        self.trace = fixture(self.doc, [(5, "甲"), (0, "甲\n\n")])

    def test_late_result_covers_the_original_bytes_before_the_first_write(self):
        self.assertFalse(observations.document_returned(self.trace["events"], self.doc))
        saved = deepcopy(self.trace)
        view = rc.inspect(self.trace, self.doc)
        self.assertEqual(
            view,
            dict(
                status="aligned",
                length_match=True,
                topic_results=1,
                after_start=1,
                at_start=False,
                legacy=False,
                linked=True,
                later_start=False,
            ),
        )
        self.assertEqual(self.trace, saved)
        self.assertTrue(rc.inspect(self.trace, self.doc, 2)["linked"])

    def test_an_even_later_generation_does_not_move_the_write(self):
        t = self.trace
        t["llm_calls"].append(dict(t["llm_calls"][-1], id=3, input_msgs=7))
        t["events"].insert(-1, dict(t["events"][5], message_id="3", seq=9))
        t["events"][-1]["seq"] = 10
        view = rc.inspect(t, self.doc)
        self.assertTrue(view["later_start"])
        self.assertTrue(view["legacy"])
        self.assertFalse(view["at_start"])
        self.assertTrue(view["linked"])

    def test_event_before_start_and_an_augmented_input(self):
        t = self.trace
        t["events"][5:7] = reversed(t["events"][5:7])
        for i, e in enumerate(t["events"]):
            e["seq"] = i + 1
        t["llm_calls"][1]["input_chars"] += 5
        view = rc.inspect(t, self.doc)
        self.assertFalse(view["length_match"])
        self.assertTrue(view["linked"] and view["legacy"] and view["at_start"])

    def test_a_sibling_tool_in_the_write_batch_is_not_prior_evidence(self):
        t = self.trace
        t["events"][3]["message_id"] = "2"
        t["events"].insert(-1, t["events"].pop(3))
        t["events"].insert(-1, t["events"].pop(5))
        for i, e in enumerate(t["events"]):
            e["seq"] = i + 1
        t["llm_calls"][1].update(input_chars=182, input_msgs=4)
        view = rc.inspect(t, self.doc)
        self.assertEqual(view["topic_results"], 0)
        self.assertFalse(view["linked"])

    def test_only_the_requested_occurrence_of_a_paragraph_counts(self):
        t = fixture(self.doc, [(0, "甲")])
        self.assertFalse(rc.inspect(t, self.doc)["linked"])
        self.assertTrue(rc.inspect(t, self.doc, 1)["linked"])
        self.assertFalse(rc.inspect(t, self.doc, 2)["linked"])
        for n in (0, 3):
            with self.assertRaisesRegex(ValueError, "paragraph"):
                rc.inspect(t, self.doc, n)

    def test_changed_or_failed_page_never_supplies_the_target(self):
        t = fixture("甲", [(0, "甲")])
        r = t["events"][6]
        original = json.loads(r["text"])
        for invalid in [
            dict(source="other"),
            dict(rev="old"),
            dict(byte_offset=False),
            dict(byte_offset=-1),
            dict(byte_offset=1),
            dict(text="乙"),
            dict(text=3),
        ]:
            page = dict(original, items=[dict(original["items"][0], **invalid)])
            r["text"] = json.dumps(page)
            self.assertFalse(rc.inspect(t, "甲")["linked"])
        for raw in (
            "!",
            "[]",
            "{}",
            '{"success":true,"items":false}',
            json.dumps(dict(original, success=False)),
        ):
            r["text"] = raw
            self.assertFalse(rc.inspect(t, "甲")["linked"])
        r.update(text=json.dumps(original), err="failed")
        self.assertFalse(rc.inspect(t, "甲")["linked"])

    def test_bad_lineage_or_incomplete_request_stays_unknown(self):
        for field, idx, change in [
            ("events", 1, dict(message_id="2")),
            ("events", 2, dict(message_id="unknown")),
            ("events", 2, dict(text="bad()!")),
            ("events", 3, dict(tool_call_id="a")),
            ("events", 4, dict(tool_call_id="b")),
            ("events", 5, dict(seq=1)),
            ("events", 6, dict(agent_id="worker")),
            ("events", 7, dict(kind="generation_interrupted")),
            ("events", 8, dict(thread_id="elsewhere")),
            ("llm_calls", 0, dict(turn_id="other")),
            ("llm_calls", 0, dict(err="failed")),
            ("llm_calls", 1, dict(input_msgs=4)),
            ("llm_calls", 1, dict(id=1)),
            ("llm_calls", 1, dict(agent_id="worker")),
        ]:
            with self.subTest(field=field, idx=idx, change=change):
                t = deepcopy(self.trace)
                t[field][idx].update(change)
                self.assertEqual(rc.inspect(t, self.doc), dict(status="unknown"))
        self.assertEqual(rc.inspect(self.trace, ""), dict(status="no_document"))
        self.trace["events"].pop()
        self.assertEqual(
            rc.inspect(self.trace, self.doc), dict(status="no_manager_output")
        )

    def test_reports_only_diagnostics_for_distinct_bound_panels(self):
        row = dict(case="sample", rep=1, build="X", critical=True)
        evidence = dict(rows=[row], evidence={"sample.1.X": {}})

        def read(path):
            if path.name == "tasks.json":
                return {"sample": dict(knowledge=self.doc)}
            return [self.trace]

        root = Path("panel")
        with (
            patch.object(rc, "completed", return_value=({}, evidence)),
            patch.object(rc, "validate"),
            patch.object(rc, "passages") as integrity,
            patch.object(rc, "faults") as grade,
            patch.object(rc, "load", side_effect=read),
        ):
            result = rc.report([root], "sample", 2)
            integrity.assert_called_once()
            grade.assert_called_once()
            self.assertEqual(result["recovered_length_match"], 1)
            self.assertEqual(result["critical_at_start"], 0)
            self.assertEqual(result["critical_linked_length_match"], 1)
            with self.assertRaisesRegex(ValueError, "twice"):
                rc.report([root, root])
            with self.assertRaisesRegex(ValueError, "select a case"):
                rc.report([root], paragraph=1)
            with self.assertRaisesRegex(ValueError, "unknown case"):
                rc.report([root], "missing")
