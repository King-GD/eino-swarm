import copy
import json
import unittest
import foreground_notes as f


def pair(action, before, after, entries, offset=0, **fields):
    def event(index, kind, text):
        return dict(
            seq=offset + index,
            agent_id="manager",
            tool_call_id=str(offset + 1),
            turn_id="turn",
            thread_id="thread",
            kind=kind,
            text=text,
            err="",
        )

    args = dict(action=action, old_text=before, content=after)
    body = dict(success=True, changed=True, before=before, after=after, entries=entries)
    body.update(fields)
    return [
        event(1, "tool_call", f"memory({json.dumps(args)})"),
        event(2, "tool_result", json.dumps(body)),
    ]


class BeforeReviewTests(unittest.TestCase):
    def test_new_requirement_is_already_present_when_the_reviewer_decides(self):
        events = pair("replace", "limit 3", "limit 5", ["limit 5", "except offline"])
        initial = "limit 3\n\nexcept offline\n"
        self.assertEqual(
            f.before_review(initial, events), "limit 5\n\nexcept offline\n"
        )
        # The tool returns the entire resulting order. The replacement is not
        # permission to discard another entry or to sort entries again.
        events += pair(
            "add", "", "on hold", ["on hold", "limit 5", "except offline"], 2
        )
        self.assertEqual(
            f.before_review(initial, events), "on hold\n\nlimit 5\n\nexcept offline\n"
        )
        events += pair("remove", "on hold", "", ["limit 5", "except offline"], 4)
        self.assertEqual(
            f.before_review(initial, events), "limit 5\n\nexcept offline\n"
        )

    def test_explicit_refusal_or_duplicate_does_not_install_the_proposal(self):
        for reply in [
            dict(success=False, error="full"),
            dict(ok=False, code="wait"),
            dict(success=True, changed=False, entries=["old"]),
        ]:
            events = pair("add", "", "old", ["old"])
            events[1]["text"] = json.dumps(reply)
            self.assertEqual(f.before_review("old\n", events), "old\n")
        self.assertEqual(
            f.before_review("old\n", events + pair("remove", "old", "", [], 2)), ""
        )

    def test_late_or_changed_review_is_not_independent_confirmation(self):
        tool = pair("add", "", "one", ["one"])
        result = dict(
            trigger="automatic",
            changed=False,
            stop_reason="completed",
            attempt_count=1,
            attempts=[dict(status="accepted", number=1)],
        )
        item = dict(
            seq=3,
            thread_id="thread",
            turn_id="turn",
            agent_id="memory-reviewer",
            kind="memory_review",
            id=3,
            text=json.dumps(result),
            err="",
        )
        trace = dict(
            events=tool + [item],
            turn=dict(id="turn", thread_id="thread", status="done"),
        )
        step = dict(id="thread", notes="one\n", reviewed=True)
        counts = f.check_turn("", step, trace, trace)
        self.assertEqual((counts["stale_if_initial"], counts["mismatch"]), (1, 0))
        counts = f.check_turn("", dict(step, notes="other\n"), trace, trace)
        self.assertEqual(counts["mismatch"], 1)
        late = f.check_turn(
            "", dict(step, reviewed=False), trace, dict(trace, events=tool)
        )
        self.assertEqual(late["unchanged_reviews"], 0)
        self.assertEqual(late["late_unchanged_reviews"], 1)
        item["text"] = json.dumps(dict(result, changed=True))
        counts = f.check_turn("", step, trace, trace)
        self.assertEqual(counts["unchanged_reviews"], 0)
        with self.assertRaises(ValueError):
            f.check_turn("", dict(step, id="other"), trace, trace)

    def test_an_unrelated_tool_cannot_install_notes(self):
        events = pair("add", "", "new", ["new"])
        events[0]["text"] = "read({})"
        self.assertEqual(f.before_review("", events), "")

    def test_truncated_mixed_or_unconfirmed_snapshots_cannot_enter_the_fixture(self):
        events = pair("replace", "old", "new", ["new", "other"])
        initial = "old\n\nother\n"
        for patch in [
            dict(turn_id="another"),
            dict(thread_id="another"),
            dict(agent_id="worker"),
            dict(tool_call_id="not-the-call"),
            dict(seq=1),
            dict(err="timeout"),
            dict(text="error: failed"),
            dict(text='{"success":false,"success":true}'),
            dict(text='{"ok":false,"success":true}'),
            dict(text='{"success":false,"changed":true}'),
            dict(text='{"success":true}'),
            dict(text='{"success":true,"changed":false,"entries":[]}'),
        ]:
            with self.subTest(patch=patch), self.assertRaises(ValueError):
                f.before_review(initial, [events[0], dict(events[1], **patch)])
        for field, value in [
            ("before", "ol"),
            ("after", "other"),
            ("entries", ["new"]),
            ("entries", ["new", "changed"]),
            ("entries", ["new", "other", "other"]),
        ]:
            items = copy.deepcopy(events)
            receipt = json.loads(items[1]["text"])
            receipt[field] = value
            items[1]["text"] = json.dumps(receipt)
            with self.subTest(field=field, value=value), self.assertRaises(ValueError):
                f.before_review(initial, items)
        for items in [events[:1], events[1:], events + [dict(events[1], seq=3)]]:
            with self.assertRaises(ValueError):
                f.before_review(initial, items)

    def test_overlapping_calls_require_a_unique_chain_of_complete_snapshots(self):
        first = pair("add", "", "a", ["a"])
        second = pair("add", "", "b", ["a", "b"], 2)
        for earlier, later in [(first, second), (second, first)]:
            for left, right in [(first, second), (second, first)]:
                events = [
                    dict(earlier[0], seq=1),
                    dict(later[0], seq=2),
                    dict(left[1], seq=3),
                    dict(right[1], seq=4),
                ]
                self.assertEqual(f.before_review("", events), "a\n\nb\n")
        # Both claim an independent first insertion. Neither confirms both entries.
        second = pair("add", "", "b", ["b"], 2)
        overlap = [first[0], dict(second[0], seq=2), dict(first[1], seq=3), second[1]]
        with self.assertRaises(ValueError):
            f.before_review("", overlap)
        # A matching snapshot from a later, non-overlapping call cannot repair an earlier one.
        late = pair("add", "", "a", ["a"], 2)
        with self.assertRaises(ValueError):
            f.before_review("", pair("add", "", "b", ["a", "b"]) + late)


if __name__ == "__main__":
    unittest.main()
