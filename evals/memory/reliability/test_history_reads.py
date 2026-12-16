"""A schema reply identifies available fields. A refusal remains a failure."""

import json
import unittest
from copy import deepcopy
from unittest.mock import patch

import history_reads as reads


class HistoryReadAudit(unittest.TestCase):
    def setUp(self):
        self.turn = dict(id="turn", thread_id="thread", project_id="project")
        self.schema = dict(
            ok=True, rows=[], row_count=0, truncated=False, schema=[{"name": "example"}]
        )
        self.refused = dict(
            ok=False,
            error=dict(
                code="query_failed", message="query reads unavailable history data"
            ),
        )

    def event(self, n, key, value, gen="g", agent="manager"):
        request = isinstance(value, str)
        raw = (
            value
            if request
            else json.dumps(dict(value, context=self.turn), ensure_ascii=False)
        )
        return dict(
            seq=n,
            kind="tool_call" if request else "tool_result",
            agent_id=agent,
            thread_id=self.turn["thread_id"],
            turn_id=self.turn["id"],
            message_id=gen,
            tool_call_id=key,
            err="",
            text=raw,
        )

    def check(self, events):
        return reads.inspect(dict(events=events, turn=self.turn))

    def test_only_a_later_generation_by_the_same_agent_counts(self):
        e = self.event
        events = [
            e(1, "A", 'query_history({"sql":"SELECT missing"})'),
            e(2, "B", "query_history({})"),
            e(3, "B", self.schema),
            e(4, "A", self.refused),
            e(5, "C", "query_history({})", "another", "peer"),
            e(6, "C", self.schema, agent="peer"),
        ]
        self.assertEqual(0, self.check(events)["later_schemas"])
        events += [
            e(7, "D", "query_history({})", "next"),
            e(8, "D", self.schema),
            e(9, "E", "query_history({})", "last"),
            e(10, "E", self.schema),
        ]
        counts = self.check(events)
        self.assertEqual(1, counts["later_schemas"])
        self.assertEqual(5, counts["calls"])
        self.assertEqual(1, counts["unavailable"])
        self.assertEqual(len(events[7]["text"].encode()), counts["later_schema_bytes"])
        for mutation in (
            "call",
            "missing",
            "duplicate",
            "thread",
            "generation",
            "orphan",
            "binding",
            "unreadable",
        ):
            copy = deepcopy(events)
            if mutation == "call":
                copy[1]["tool_call_id"] = "A"
            if mutation == "missing":
                copy.pop(3)
            if mutation == "duplicate":
                copy.append(e(11, "A", self.refused))
            if mutation == "thread":
                copy[3]["turn_id"] = "elsewhere"
            if mutation == "generation":
                copy[-2]["message_id"] = "g"
            if mutation == "orphan":
                copy.pop(0)
            if mutation == "binding":
                copy[3]["text"] = copy[3]["text"].replace('"project"', '"other"')
            if mutation == "unreadable":
                copy[3]["err"] = "unknown"
            with self.subTest(mutation=mutation), self.assertRaises(ValueError):
                self.check(copy)

    def test_a_refusal_arriving_after_the_next_call_cannot_explain_it(self):
        e = self.event
        events = [
            e(1, "a", 'query_history({"sql":"SELECT missing"})'),
            e(2, "b", "query_history({})", "next"),
            e(3, "a", self.refused),
            e(4, "b", self.schema),
        ]
        self.assertEqual(0, self.check(events)["later_schemas"])
        later = dict(self.schema, size_hint=1)
        events += [e(5, "c", "query_history({})", "last"), e(6, "c", later)]
        counts = self.check(events)
        self.assertEqual(1, counts["later_schemas"])
        self.assertEqual(len(events[5]["text"].encode()), counts["later_schema_bytes"])

    def test_count_only_queries_after_the_agents_own_complete_discovery(self):
        e = self.event
        sql = 'query_history({"sql":"SELECT missing"})'
        missing = dict(
            ok=False,
            error=dict(
                code="query_failed",
                message="prepare history SELECT: SQL logic error: no such column: x",
            ),
        )
        rows = dict(ok=True, rows=[], row_count=0, truncated=False)
        events = [
            e(1, "a", "query_history({})"),
            e(2, "b", sql, "next"),
            e(3, "a", self.schema),
            e(4, "b", missing),
            e(5, "c", sql, "peer", "worker"),
            e(6, "c", missing, agent="worker"),
            e(7, "d", sql, "last"),
            e(8, "e", sql, "last"),
            e(9, "e", rows),
            e(10, "d", missing),
        ]
        counts = self.check(events)
        self.assertEqual(3, counts["missing_column"])
        self.assertEqual(2, counts["after_schema_calls"])
        self.assertEqual(1, counts["after_schema_missing_column"])
        self.assertEqual(1, counts["after_schema_select"])
        self.assertEqual(0, counts["after_schema_partial"])
        changed = deepcopy(events)
        changed[1]["message_id"] = "g"
        changed[1], changed[2] = changed[2], changed[1]
        changed[1]["seq"], changed[2]["seq"] = 2, 3
        self.assertEqual(counts, self.check(changed))
        changed[1] = e(2, "a", dict(self.schema, truncated=True))
        self.assertEqual(0, self.check(changed)["after_schema_calls"])
        events += [e(11, "f", "query_history({})", "more"), e(12, "f", self.schema)]
        self.assertEqual(2, self.check(events)["after_schema_calls"])

    def test_partial_results_and_syntax_errors_are_separate(self):
        e = self.event
        names = ["no such column: a", "no such table: t", "syntax error"]
        events = []
        for i, name in enumerate(names):
            body = deepcopy(self.refused)
            body["error"]["message"] = (
                "prepare history SELECT: SQL logic error: " + name
            )
            events += [
                e(2 * i + 1, str(i), 'query_history({"sql":"SELECT missing"})'),
                e(2 * i + 2, str(i), body),
            ]
        events += [
            e(7, "T", "query_history({})", "next"),
            e(8, "T", dict(self.schema, truncated=True)),
        ]
        counts = self.check(events)
        for k in (
            "missing_column",
            "missing_table",
            "other_error",
            "partial",
            "turns_with_refusal",
        ):
            self.assertEqual(counts[k], 1)
        self.assertEqual(0, counts["later_schemas"])

    def test_saved_outcome_and_usage_must_still_match_the_trace(self):
        row = dict(
            passed=False, critical=True, task_s=53, outcome="done", history=0, wire=60
        )
        ev = dict(
            grade={}, states=[["done", "done"]], wire={"wire_tokens": 60}, tools={}
        )

        def verify(saved, record):
            return reads.verify(
                dict(id="n", category="test"),
                ("n", "b", 1),
                reads.Path("."),
                "model",
                saved,
                record,
            )

        with (
            patch.object(reads, "grade_one", return_value=(row, ev)),
            patch.object(reads, "load", return_value=[]),
        ):
            self.assertEqual(0, verify(ev, row)["calls"])
            for change in (
                dict(passed=True),
                dict(critical=False),
                dict(wire=59),
                dict(history=1),
                dict(outcome="timeout"),
            ):
                with self.assertRaises(ValueError):
                    verify(ev, dict(row, **change))
            with self.assertRaises(ValueError):
                verify(dict(ev, grade={"passed": True}), row)


if __name__ == "__main__":
    unittest.main()
