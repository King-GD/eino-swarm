from unittest import TestCase
from unittest.mock import patch

import batches


class BatchDiagnostics(TestCase):
    def test_interleaved_generation_notifications_cannot_group_separate_calls(self):
        def event(name, k="", text=""):
            return dict(agent_id="manager", kind=name, tool_call_id=k, text=text)

        def call(n, b):
            return dict(agent_id="manager", input_msgs=n, input_chars=b)

        events = [
            event("generation_started"),
            event("generation_started"),
            event("tool_call", "x", batches.TOPIC),
            event("tool_call", "y", "read"),
            event("tool_result", "y", "12"),
            event("tool_result", "x", "文"),
            event("tool_call", "z", "write"),
            event("tool_result", "z", "ok"),
        ]
        calls = [call(2, 20), call(5, 25), call(7, 27)]
        with patch.object(
            batches.ex.metrics, "parse_tool_call", side_effect=lambda name: (name, {})
        ):

            def count(rows=events, models=calls):
                return batches.combined([dict(events=rows, llm_calls=models)])

            self.assertEqual(count(), 0)
            self.assertEqual(count(models=[calls[0], call(6, 27)]), 1)
            self.assertIsNone(count(models=[calls[0], call(6, 26)]))
            self.assertIsNone(count(models=calls[:-1]))
            self.assertIsNone(
                count(models=[calls[0], dict(calls[1], err="failed"), calls[2]])
            )
            self.assertIsNone(count(rows=events[:-1]))
            self.assertIsNone(count(rows=events + [events[-1]]))
            self.assertIsNone(
                count(
                    rows=[
                        dict(e, tool_call_id="x") if e["tool_call_id"] == "z" else e
                        for e in events
                    ]
                )
            )
