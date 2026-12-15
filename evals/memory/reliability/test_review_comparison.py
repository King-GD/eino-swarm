"""Paired historical review corrections cannot select convenient retries."""

from copy import deepcopy
from pathlib import Path
from tempfile import TemporaryDirectory
import json
import unittest

import review_comparison as q


class PairedReviewTest(unittest.TestCase):
    def setUp(self):
        private = TemporaryDirectory()
        self.addCleanup(private.cleanup)
        self.base = Path(private.name)
        self.first = self.base / "initial"
        self.second = self.base / "correction"
        self.arms = ("prior", "current")
        for name in self.arms:
            (self.base / name).write_text(name)
        src = dict(thread_id="h", turn_id="t", agent_id="manager", tool_call_id="")
        user = dict(src, seq=1, kind="user_message", text="condition")
        call = dict(
            src,
            seq=2,
            kind="tool_call",
            tool_call_id="r",
            text='memory({"action":"add","content":"condition"})',
        )
        response = dict(
            src,
            seq=3,
            kind="tool_result",
            tool_call_id="r",
            err="",
            text=json.dumps(
                dict(
                    success=True,
                    changed=True,
                    before="",
                    after="condition",
                    entries=["condition"],
                )
            ),
        )
        self.source = user
        self.cases = {
            str(i): dict(
                positive=True,
                sample=dict(
                    notes="", bad=[], badrefs=[], events=[dict(event=e) for e in items]
                ),
            )
            for i, items in enumerate(([user], [user, call, response]))
        }
        self.inputs = self.base / "cases.json"
        self.fixed_inputs = self.base / "fixed.json"
        self.corrected = deepcopy({"1": self.cases["1"]})
        self.corrected["1"]["sample"]["notes"] = "condition\n"
        self.fixture(self.first, self.inputs, self.cases)
        self.fixture(self.second, self.fixed_inputs, self.corrected)
        self.dest = self.second / "runs" / "1" / "current"

    def fixture(self, root, inputs, cases):
        schedule = [[i, a] for i in cases for a in self.arms]
        q.ex.save(inputs, cases)
        q.ex.save(
            root / "manifest.json",
            dict(
                schedule=schedule,
                model="test",
                provider="route",
                inputs=q.ex.protocol.digest(cases),
                files={a: q.ex.protocol.file_digest(self.base / a) for a in self.arms},
            ),
        )
        for i, a in schedule:
            path = root / "runs" / i / a
            row = dict(request_id="one", provider_id="eval", model="test")
            start = dict(
                row,
                phase="start",
                monotonic_ns=1,
                skill_index=dict(tools=["apply_memory_review"]),
            )
            end = dict(
                row,
                phase="end",
                monotonic_ns=2,
                http_status=200,
                error_class="",
                stream_completed=True,
                raw_usage=dict(total_tokens=8 if root == self.first else 3),
            )
            q.ex.save(path / "cleanup.json", dict(complete=True))
            q.ex.protocol.private_write(
                path / "wire.jsonl", "\n".join(map(json.dumps, [start, end]))
            )
            if root == self.second:
                q.ex.save(path / "state.json", dict(code=0, timeout=False))
                q.ex.save(
                    path / "delivery.json", [dict(id="one", closed="", undelivered=0)]
                )
            q.ex.save(
                path / "result.json",
                dict(
                    citable={"1": self.source},
                    digest="a" * 64,
                    labels=0,
                    notes=["condition"] if root == self.second else None,
                    reviews=[dict(changed=False, stop_reason="completed")],
                ),
            )

    def compare(self):
        return q.compare(
            self.inputs,
            self.first,
            self.fixed_inputs,
            self.second,
            *self.arms,
            legacy=True,
        )

    def test_use_exactly_the_pairs_with_confirmed_foreground_writes(self):
        counts = self.compare()
        self.assertEqual(counts["original"]["prior"]["tokens"], 16)
        self.assertEqual(counts["affected"]["current"]["tokens"], 8)
        self.assertEqual(counts["correction"]["current"]["tokens"], 3)
        self.assertEqual(counts["aligned"]["prior"]["tokens"], 11)
        self.assertEqual(counts["aligned"]["prior"]["runs"], 2)
        for cases in ({}, self.cases, dict(self.corrected, other=self.cases["0"])):
            q.ex.save(self.fixed_inputs, cases)
            with self.assertRaisesRegex(ValueError, "correction inputs"):
                self.compare()

    def test_reject_selected_arm_changed_context_or_unverified_notes(self):
        for path, field, value in [
            (self.second / "manifest.json", "schedule", [["1", "current"]]),
            (self.second / "manifest.json", "provider", "other"),
            (self.dest / "result.json", "notes", []),
            (self.dest / "result.json", "digest", "d" * 64),
            (self.dest / "result.json", "citable", {"8": self.source}),
            (
                self.dest / "result.json",
                "reviews",
                [
                    dict(
                        changed=True,
                        stop_reason="completed",
                        evidence=[dict(sources=[7])],
                    )
                ],
            ),
            (self.dest / "state.json", "timeout", True),
            (self.dest / "cleanup.json", "complete", False),
        ]:
            saved = q.read(path)
            q.ex.save(path, dict(saved, **{field: value}))
            with self.subTest(field=field), self.assertRaises(ValueError):
                self.compare()
            q.ex.save(path, saved)
        (self.base / "prior").write_text("different")
        with self.assertRaisesRegex(ValueError, "changed file"):
            self.compare()

    def test_missing_end_or_delivery_is_not_a_token_saving(self):
        p = self.dest / "wire.jsonl"
        body = p.read_text()
        for s in (
            body.splitlines()[0],
            body.replace('"total_tokens": 3', '"total_tokens": -1'),
            body.replace("true", "false"),
        ):
            q.ex.protocol.private_write(p, s)
            with self.assertRaises(ValueError):
                self.compare()
        q.ex.protocol.private_write(p, body)
        (self.dest / "delivery.json").unlink()
        with self.assertRaises((ValueError, FileNotFoundError)):
            self.compare()

    def test_unavailable_attempt_and_saved_evidence_are_different_outcomes(self):
        case = dict(
            positive=False,
            sample=dict(
                notes="", bad=[2], badrefs=[2], events=[dict(event=self.source)]
            ),
        )
        review = dict(
            changed=True,
            stop_reason="completed",
            evidence=[dict(sources=[1])],
            attempts=[
                dict(operations=[dict(sources=[2])]),
                dict(operations=[dict(sources=[1])]),
            ],
        )
        result = dict(citable={"1": self.source}, notes=["condition"], reviews=[review])
        self.assertEqual(q.assess(result, case)["attempted"], 1)
        result["citable"]["1"] = dict(self.source, text="other")
        with self.assertRaisesRegex(ValueError, "unrelated source"):
            q.assess(result, case)
        result["citable"]["1"] = self.source
        case["sample"]["bad"] = [1]
        with self.assertRaisesRegex(ValueError, "failed source admitted"):
            q.assess(result, case)
