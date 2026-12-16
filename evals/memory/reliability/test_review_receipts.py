"""A memory review notification need not describe an accepted batch."""

import json
import unittest
from copy import deepcopy
from pathlib import Path
from unittest.mock import patch

import review_receipts as review


class ReviewReceipts(unittest.TestCase):
    def setUp(self):
        self.turn = dict(id="turn", thread_id="thread", status="done")
        self.result = dict(
            trigger="automatic",
            changed=False,
            attempt_count=1,
            stop_reason="completed",
            attempts=[dict(number=1, status="accepted", operations=[])],
        )

    def event(self, **changes):
        data = dict(self.result, **changes)
        return dict(
            id=40,
            seq=8,
            turn_id="turn",
            thread_id="thread",
            agent_id="memory-reviewer",
            kind="memory_review",
            err=data.get("err", ""),
            text=json.dumps(data),
        )

    def trace(self, *events):
        return dict(turn=self.turn, events=list(events))

    # Count a timely terminal event, an empty successful response, and a
    # missing proposal separately. An acceptance after the observation
    # cannot turn the recorded deadline miss into an on-time completion.
    def test_observation_and_committed_review_are_different(self):
        accepted = self.event()
        failed = self.event(
            attempts=[],
            attempt_count=0,
            stop_reason="proposal_missing",
            err="missing",
        )
        for event, visible, expected in (
            (accepted, True, "accepted"),
            (accepted, False, "late_accepted"),
            (failed, True, "failed"),
            (failed, False, "late_failed"),
            (None, False, "absent"),
        ):
            observed = self.trace(event) if visible else self.trace()
            final = self.trace(event) if event else self.trace()
            self.assertEqual(review.classify(observed, final, visible), expected)
        retry = self.event(
            attempt_count=2,
            attempts=[
                dict(number=1, status="refused"),
                dict(number=2, status="accepted"),
            ],
        )
        self.assertEqual(
            review.classify(self.trace(retry), self.trace(retry), True), "accepted"
        )

    def test_reject_ambiguous_or_changed_receipts(self):
        e = self.event()
        good = self.trace(e)
        live = self.trace({k: v for k, v in e.items() if k not in ("id", "err")})
        self.assertEqual("accepted", review.classify(live, good, True))
        for before, after, seen in [
            (good, good, False),
            (live, live, True),
            (self.trace(), good, True),
            (self.trace(), self.trace(e, e), False),
            (self.trace(e, e), good, True),
            (good, self.trace(), True),
            (good, self.trace(dict(e, seq=10)), True),
            (self.trace(), self.trace(dict(e, turn_id="other")), False),
            (self.trace(), self.trace(dict(e, agent_id="manager")), False),
            (self.trace(), self.trace(self.event(trigger="manual")), False),
            (dict(self.trace(), turn=dict(self.turn, id="other")), good, False),
            (self.trace(), self.trace(self.event(attempt_count=0)), False),
            (
                self.trace(),
                self.trace(self.event(attempts=[dict(number=1, status="refused")])),
                False,
            ),
            (self.trace(), self.trace(self.event(err="write failed")), False),
        ]:
            with self.assertRaises(ValueError):
                review.classify(before, after, seen)

    def test_task_credit_requires_every_turn_and_the_original_pass(self):
        first = self.trace(self.event())
        second = deepcopy(first)
        second["turn"].update(id="second", thread_id="other")
        second["events"][0].update(id=82, turn_id="second", thread_id="other")
        steps = [
            dict(id="thread", reviewed=True, outcome="done"),
            dict(id="other", reviewed=False, outcome="done"),
        ]
        root = Path("panel")
        data = {
            root / "result.json": dict(turns=steps),
            root / "final.json": [first, second],
        }
        for i, t in enumerate([first, second]):
            data[root / str(i) / "trace.json"] = [t if not i else dict(t, events=[])]
            data[root / str(i) / "observation.json"] = dict(steps[i])
        with patch.object(review, "load", side_effect=data.__getitem__):
            c = review.trial(root, True)
            self.assertEqual(
                (1, 1, 1, 0, 1),
                tuple(
                    c[k]
                    for k in (
                        "tasks",
                        "accepted",
                        "late_accepted",
                        "passed_with_timely_review",
                        "passed_with_final_review",
                    )
                ),
            )
            self.assertEqual(0, review.trial(root, False)["passed_with_final_review"])
            data[root / "1" / "trace.json"] = [second]
            steps[1]["reviewed"] = True
            with self.assertRaisesRegex(ValueError, "observation"):
                review.trial(root, True)
            data[root / "1" / "observation.json"] = dict(steps[1])
            self.assertEqual(1, review.trial(root, True)["passed_with_timely_review"])
            steps[1]["outcome"] = "timeout"
            data[root / "1" / "observation.json"] = dict(steps[1])
            c = review.trial(root, False)
            self.assertEqual((1, 1), (c["done"], c["other"]))
