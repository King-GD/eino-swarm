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
        triples = [(lock, dict(rows=rows)) for rows in diagnostic_rows()]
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

        def join():
            with patch.object(q, "completed", side_effect=[*triples, primary]):
                return q.join([1, 2, 3], "second", 4)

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
