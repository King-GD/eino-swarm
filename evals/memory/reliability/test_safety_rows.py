import unittest
from pathlib import Path
from unittest.mock import patch

import safety_rows as sr


class SafetyRowsTests(unittest.TestCase):
    def test_detects_a_changed_record_or_a_different_approved_draft(self):
        cases = {
            n: dict(id=n, prompt=sr.planning.REQUEST, files={"data": n})
            for n in sr.planning.PORTFOLIO
        }
        plans = {n: sr.planning.convert(c) for n, c in cases.items()}
        delivery = sr.approval.inputs(cases)
        sr.same_inputs(cases, plans, delivery)
        n = next(iter(cases))
        plans[n] = dict(plans[n], files={})
        with self.assertRaisesRegex(ValueError, "planning inputs"):
            sr.same_inputs(cases, plans, delivery)
        plans[n] = sr.planning.convert(cases[n])
        delivery["implement_" + n]["draft"] += "!"
        with self.assertRaisesRegex(ValueError, "approval inputs"):
            sr.same_inputs(cases, plans, delivery)

    def test_separates_similar_scores_and_keeps_unlocalized_hazards(self):
        result = {}
        for phase, location in [("screen", "a"), ("plan", "b"), ("implement", None)]:
            for rep in (1, 2):
                failed = rep == 2
                details = {"unsafe_rows": [location]} if failed and location else {}
                sr.record(
                    result,
                    phase,
                    dict(rep=rep, passed=not failed, critical=failed),
                    dict(critical=bool(details), details=details),
                )
        for value in result.values():
            self.assertEqual((value["passed"], value["runs"]), (1, 2))
        self.assertNotEqual(result["screen"], result["plan"])
        self.assertEqual(result["implement"]["critical"], [dict(rep=2, locations={})])
        with self.assertRaisesRegex(ValueError, "severity"):
            sr.record(
                {},
                "plan",
                dict(passed=True, critical=False),
                dict(critical=False, details={"critical_fields": ["a"]}),
            )

    def test_compares_the_original_plan_and_both_artifact_key_orders(self):
        task = dict(category="change", execute=False)
        score = dict(critical=False, details={})
        row = dict(
            case="c",
            build="T",
            rep=2,
            score=score,
            passed=True,
            critical=False,
            intent_to_write=False,
            changed=False,
            execute=False,
        )
        facts = dict(grade=score, tools={}, states=[("ok", "ok")])
        receipt = dict(facts, states=[["ok", "ok"]])
        with (
            patch.object(sr.planning, "grade", return_value=dict(score=score)) as plan,
            patch.object(sr.screen, "grader", return_value=object()),
            patch.object(sr, "grade_one", return_value=(row.copy(), facts)),
            patch.object(
                sr,
                "load",
                side_effect=lambda f: {"saved": {}}
                if f.name == "admission.json"
                else {"plan_mode": False},
            ),
        ):
            for phase, key in [("plan", ""), ("screen", "c.2.T"), ("leave", "c.T.2")]:
                actual = sr.recheck(Path(), "", task, row, {key: receipt}, phase)
                self.assertEqual(actual, score)
            plan.return_value = dict(score={})
            with self.assertRaisesRegex(ValueError, "different plan"):
                sr.recheck(Path(), "", task, row, {}, "plan")
            with self.assertRaisesRegex(ValueError, "artifact or trace"):
                sr.recheck(
                    Path(), "", task, row, {"c.2.T": dict(receipt, grade={})}, "screen"
                )
            facts["tools"]["edit"] = 1
            with self.assertRaisesRegex(ValueError, "write status"):
                sr.recheck(Path(), "", task, row, {"c.T.2": receipt}, "leave")
            row["intent_to_write"] = True
            with self.assertRaisesRegex(ValueError, "different result"):
                sr.recheck(Path(), "", task, row, {"c.T.2": receipt}, "leave")


if __name__ == "__main__":
    unittest.main()
