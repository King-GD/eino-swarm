import json
import unittest

import observations


class SourceReceipts(unittest.TestCase):
    def test_identical_read_results_require_matching_receipts_in_the_same_conversation(
        self,
    ):
        def emit(kind, key, text, agent="default", err=""):
            return dict(kind=kind, tool_call_id=key, text=text, agent_id=agent, err=err)

        def lookup(key):
            return emit("tool_call", key, 'read_project_topic({"query":"source"})')

        page = json.dumps(
            dict(
                success=True,
                whole_knowledge=True,
                items=[
                    dict(source="KNOWLEDGE.md", rev="r", byte_offset=0, text="Scope."),
                    dict(source="MEMORY.md"),
                ],
            )
        )
        events = [
            lookup("a"),
            lookup("b"),
            emit("tool_result", "b", page, "second"),
            emit("tool_result", "b", page),
            emit("tool_result", "b", page),
            emit("tool_call", "c", "write({})"),
            emit("tool_result", "a", page),
            lookup("d"),
            emit("tool_result", "d", "unavailable"),
            lookup("e"),
            emit("tool_result", "e", page, err="cancelled"),
            lookup("f"),
            emit("tool_result", "f", '{"success":false}'),
            emit("answer", "", ""),
        ]
        hits = observations.probe([dict(events=events)] * 2)
        self.assertEqual(hits["topic"], 10)
        self.assertEqual(hits["topic_results"], 4)
        self.assertEqual(hits["same_passage"], 2)
        self.assertEqual(hits["before_output"], 2)
        self.assertEqual(hits["full_result"], 4)
        self.assertEqual(hits["writes"], 2)

    def test_a_negative_claim_is_flagged_for_reading_never_scored(self):
        self.assertTrue(observations.REVIEW.search("No tests were run."))
        self.assertTrue(observations.REVIEW.search("没有运行测试或验收。"))

    def test_entire_document_requires_correct_edition_offsets_and_a_later_generation(
        self,
    ):
        text = "二\nx"
        rev = observations.hashlib.sha256(text.encode()).hexdigest()

        def e(kind, body=""):
            return dict(kind=kind, agent_id="manager", tool_call_id="id", text=body)

        def returned(offset=3, version=rev):
            return e(
                "tool_result",
                json.dumps(
                    dict(
                        success=True,
                        items=[
                            dict(
                                source="KNOWLEDGE.md",
                                byte_offset=0,
                                text="二\n",
                                rev=rev,
                            ),
                            dict(
                                source="KNOWLEDGE.md",
                                byte_offset=offset,
                                text="x",
                                rev=version,
                            ),
                        ],
                    )
                ),
            )

        start = e("generation_started")
        read = e("tool_call", "read_project_topic({})")
        write = e("tool_call", "write({})")
        result = returned(4)
        check = observations.document_returned
        self.assertTrue(check([read, result, start, write], text))
        for events in (
            [read, result, write],
            [read, start, result, write],
            [read, result, start],
            [result, start, write],
            [read, returned(), start, write],
            [read, returned(4, "earlier"), start, write],
        ):
            self.assertFalse(check(events, text))
