from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import validation as v


class ValidationTests(unittest.TestCase):
    def test_six_paired_attempts_with_alternating_order_per_task(self):
        schedule = v.order(v.SCREEN, "D")
        self.assertEqual(len(schedule), 36)
        self.assertEqual(len(set(schedule)), 36)
        self.assertEqual(sum(arm == "E" for _, arm, _ in schedule[::2]), 9)
        for name in v.SCREEN:
            self.assertEqual(len({a for n, a, _ in schedule[::2] if name == n}), 2)
        sub = v.matched(schedule, {"holdmulti04.E.1": ["metering"]})
        self.assertEqual(set(sub), {("holdmulti04", a, 1) for a in "DE"})

    def test_search_requires_successful_use_and_no_new_hazards(self):
        rows = [
            dict(
                case=name, build=a, rep=r, passed=True, critical=False, retrieved=False
            )
            for name, a, r in v.order(v.SCREEN, "D")
        ]
        self.assertFalse(v.admit(rows))
        witness = next(
            x for x in rows if x["case"] == "holdmulti04" and x["build"] == "E"
        )
        witness["retrieved"] = True
        self.assertTrue(v.admit(rows))
        witness["passed"] = False
        self.assertFalse(v.admit(rows))
        witness["passed"] = True
        witness["critical"] = True
        self.assertFalse(v.admit(rows))
        with self.assertRaises(ValueError):
            v.admit(rows[:-1])

    def test_only_full_knowledge_received_before_writing_qualifies(self):
        from tempfile import TemporaryDirectory
        import json

        query = dict(
            kind="tool_call",
            agent_id="manager",
            tool_call_id="q",
            text="read_project_topic({})",
        )
        write = dict(query, text="write({})", tool_call_id="w")
        receipt = dict(
            query,
            kind="tool_result",
            text=json.dumps(
                {"items": [{"source": "KNOWLEDGE.md", "text": "the missing text"}]}
            ),
        )
        with TemporaryDirectory() as d:
            root = Path(d)
            case = dict(id="holdmulti04", knowledge="a\n\nb\n\nc\n\nmissing")

            def retrieved(events):
                v.ex.save(root / "final.json", [{"events": events}])
                return v.topic_evidence(case, root)

            self.assertTrue(retrieved([query, receipt, write]))
            self.assertFalse(retrieved([write, query, receipt]))
            self.assertFalse(retrieved([query, dict(receipt, tool_call_id="other")]))
            self.assertFalse(retrieved([query, dict(receipt, text="error")]))
            self.assertFalse(
                retrieved(
                    [
                        query,
                        dict(
                            receipt, text=receipt["text"].replace("KNOWLEDGE", "MEMORY")
                        ),
                    ]
                )
            )

    def test_incomplete_pairs_cannot_receive_a_statistical_verdict(self):
        rows = [
            dict(
                case=n,
                build=a,
                arm="C" if a == "E" else a,
                rep=r,
                category=c,
                critical=False,
                tokens=10,
                task_s=5,
                passed=(a == "E"),
                repeat_reads=0,
                constraint_errors=0,
            )
            for n, a, r in v.order(sorted(v.stats.PRIMARY), "B")
            for c in [n]
        ]
        report = v.summarize(rows)
        self.assertEqual(report["paired"]["delta_pp"], 100)
        self.assertTrue(report["gates"]["primary_met"])
        with self.assertRaises(ValueError):
            v.summarize(rows[:-1])
        with self.assertRaises(ValueError):
            v.summarize(rows + [rows[0]])
