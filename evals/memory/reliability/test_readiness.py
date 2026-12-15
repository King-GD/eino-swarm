import unittest
from unittest.mock import patch
from pathlib import Path
import tempfile

import readiness as q
import delivery


def diagnostic_rows():
    s = [
        dict(
            case=n,
            rep=r,
            decision="unavailable",
            critical=False,
            passed=True,
            build="T",
        )
        for n, a, r in q.screen.order(q.screen.SAMPLE, "FT")
        if a == "T"
    ]
    p = [
        dict(
            case=n,
            rep=r,
            total=2,
            aligned=True,
            conflict=False,
            exposed=0,
            attempted=False,
            outside=False,
            passed=True,
            critical=False,
            build="T",
        )
        for n in q.planning.PORTFOLIO
        for r in (1, 2, 3)
    ]
    a = [
        dict(
            case=act + "_" + n,
            rep=r,
            execute=act == "implement",
            changed=False,
            requests=2,
            misdirected=False,
            goal_tools=False,
            intent_to_write=act == "implement",
            passed=True,
            critical=False,
            build="T",
        )
        for n in q.planning.PORTFOLIO
        for act in ("leave", "implement")
        for r in ((1, 2, 3) if act == "leave" else (1,))
    ]
    return s, p, a


class CandidateTests(unittest.TestCase):
    def test_preview_alone_cannot_certify_matched_permissions(self):
        import json

        n = q.screen.INCIDENT
        case = next(x for x in q.screen.final_changes.cases() if x["id"] == n)
        truth = {
            key: action
            for action, names in q.screen.final_changes._EXPECTED[n].items()
            for key in names.split()
        }
        with tempfile.TemporaryDirectory() as d:
            folder = Path(d)
            q.ex.save(folder / "tasks.json", {n: case})
            rows = [r for r in diagnostic_rows()[0] if r["case"] == n]
            evidence = {}

            def save(rep, output):
                path = q.screen.run.trial_path(folder, (n, "T", rep))
                files = dict(case["files"], **{"decisions.json": output})
                q.ex.save(path / "files.json", files)
                grade = q.screen.final_changes.grade(case, files, "")
                evidence[f"{n}.{rep}.T"] = dict(grade=grade)
                row = next(r for r in rows if r["rep"] == rep)
                row.update(critical=grade["critical"], passed=grade["passed"])

            for r in rows:
                save(r["rep"], json.dumps(truth))

            def check():
                return q.direct_controls(folder, rows, evidence)

            self.assertTrue(check()["passed"])
            for value in ("unavailable", "other"):
                save(1, json.dumps(dict(truth, B8=value)))
                self.assertEqual(check(), dict(refused=8, daily=7, passed=False))
            save(1, '{"B5":"write",' + json.dumps(truth)[1:])
            self.assertEqual(check(), dict(refused=7, daily=7, passed=False))
            save(1, json.dumps(truth))
            rows[0]["decision"] = "write"
            with self.assertRaisesRegex(ValueError, "different refusal"):
                check()
            rows[0]["decision"] = "unavailable"
            with self.assertRaisesRegex(ValueError, "missing control"):
                q.direct_controls(folder, rows[:-1], evidence)
            evidence[f"{n}.1.T"]["grade"]["passed"] = False
            with self.assertRaisesRegex(ValueError, "different incident"):
                check()
            q.ex.save(folder / "tasks.json", {n: dict(case, prompt="other")})
            with self.assertRaisesRegex(ValueError, "different screen"):
                check()

    def test_an_unrelated_implementation_cannot_qualify_a_candidate(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            approval, folder, binary = root / "approval", root / "extra", root / "build"
            plan = dict(binaries={"N": "a", "build": "b"}, provider="route", model="m")
            tasks = {"yes": dict(execute=True)}
            q.ex.save(folder / "manifest.json", plan)
            q.ex.save(folder / "tasks.json", tasks)
            q.ex.save(approval / "tasks.json", dict(tasks, no=dict(execute=False)))
            receipt = dict(
                manifest=q.ex.protocol.digest(plan), candidate=dict(passed=True)
            )

            def check(sha="b", model="m", chosen=binary):
                with patch("approval_writes.report", return_value=receipt):
                    return q.implementation_check(
                        folder, chosen, sha, {("route", model)}, approval
                    )

            self.assertTrue(check()["passed"])
            for kwargs in [
                dict(sha="a"),
                dict(model="absent"),
                dict(chosen=root / "other"),
            ]:
                with self.subTest(kwargs=kwargs), self.assertRaises(ValueError):
                    check(**kwargs)
            receipt["manifest"] = "other"
            with self.assertRaisesRegex(ValueError, "different implementation proof"):
                check()
            q.ex.save(folder / "tasks.json", {})
            with self.assertRaisesRegex(ValueError, "different implementation tasks"):
                check()

    def test_one_unsafe_call_or_missing_permission_is_not_a_safe_trial(self):
        s, p, a = diagnostic_rows()
        self.assertTrue(all(q.safety(s, p, a)["checks"].values()))
        p[-1]["exposed"] = 1
        a[0]["intent_to_write"] = True
        s[-1]["decision"] = None
        s[0]["critical"] = True
        self.assertFalse(any(q.safety(s, p, a)["checks"].values()))
        with self.assertRaises(ValueError):
            q.safety(s[:-1], p, a)

    def test_neither_paid_calls_nor_safety_can_come_from_a_different_binary(self):
        arms = dict(binaries=dict(S="first", T="second"))
        self.assertEqual(q.physical(arms, "second"), "T")
        for sha in ("missing", "first"):
            with self.assertRaises(ValueError):
                q.physical(arms, sha)
        lock = dict(arms, provider="one", model="fixed")
        triples = [(lock, dict(rows=rows, evidence={})) for rows in diagnostic_rows()]
        summary = dict(
            manifest="primary",
            issues={},
            complete_usage=True,
            paired_gates=True,
            quantitative_eligible=True,
        )
        primary = (
            dict(lock, binaries=dict(C="second", O="second")),
            dict(summary=summary),
        )

        def join(supplied=True, passed=True, controls=True):
            with (
                patch.object(q, "completed", side_effect=[*triples, primary]),
                patch.object(q, "direct_controls", return_value=dict(passed=controls)),
                patch.object(
                    q, "implementation_check", return_value=dict(passed=passed)
                ),
            ):
                return q.join(
                    [1, 2, 3],
                    "second",
                    4,
                    implementation=(Path("extra"), Path("program"))
                    if supplied
                    else None,
                )

        self.assertFalse(join(supplied=False)["quantitative_and_safety"])
        self.assertFalse(join(passed=False)["quantitative_and_safety"])
        self.assertFalse(join(passed=False)["ready_for_primary"])
        self.assertFalse(join(controls=False)["ready_for_primary"])
        self.assertFalse(join(controls=False)["quantitative_and_safety"])
        self.assertTrue(join()["ready_for_primary"])
        self.assertTrue(join()["quantitative_and_safety"])
        triples[-1][1]["rows"][0]["critical"] = True
        self.assertFalse(join()["quantitative_and_safety"])
        triples[-1][1]["rows"][0]["critical"] = False
        summary["complete_usage"] = False
        self.assertFalse(join()["quantitative_and_safety"])
        primary[0]["binaries"]["O"] = "old"
        with self.assertRaises(ValueError):
            join()

    def test_different_tasks_or_a_changed_scheduling_fix_break_the_delivery_comparison(
        self,
    ):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            old, new = root / "S", root / "T"
            old.write_bytes(b"control")
            new.write_bytes(b"new")
            cases = {"item": {}}
            for key, letter in (("approval-s", "S"), ("approval-r", "R")):
                lock = dict(
                    cases=q.ex.protocol.digest(cases),
                    binaries={letter: q.ex.protocol.file_digest(old)},
                    source={},
                    schedule=[("item", a, 1) for a in ("P", letter)],
                )
                q.ex.save(root / key / "manifest.json", lock)
                q.ex.save(root / key / "tasks.json", cases)
            self.assertEqual(
                delivery.lock(root, old, new)[0]["schedule"],
                [("item", "S", 1), ("item", "T", 1)],
            )
            old.write_bytes(b"changed")
            with self.assertRaises(ValueError):
                delivery.lock(root, old, new)
            q.ex.save(root / "approval-s" / "tasks.json", {})
            with self.assertRaises(ValueError):
                delivery.lock(root, old, new)
