"""Selection needs the whole development sample, including successful controls."""

from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import diagnose


class DiagnosticTests(unittest.TestCase):
    def test_matched_repetitions(self):
        schedule = diagnose.order()
        self.assertEqual(len(schedule), 36)
        self.assertEqual(len(set(schedule)), 36)
        for c, a, r in schedule:
            self.assertIn((c, "C" if a == "D" else "D", r), schedule)
        self.assertEqual(sum(arm == "D" for _, arm, _ in schedule[::2]), 9)

    def test_adverse_case_and_loss_of_controls_veto_selection(self):
        def score(failed=(), severe=()):
            return diagnose.choice(
                {
                    (c, a, n): {
                        "passed": (c, a, n) not in failed,
                        "critical": (c, a, n) in severe,
                    }
                    for c, a, n in diagnose.order()
                }
            )

        self.assertEqual(score(), "D")
        shared = [("change02", a, 1) for a in "CD"]
        self.assertEqual(score(shared), "C")
        self.assertEqual(score([("cont04", "D", 2)]), "C")
        self.assertEqual(score([("change02", "C", 2), ("plain04", "D", 1)]), "C")
        self.assertEqual(score([("change02", "C", 3)]), "D")
        loss = ("plain02", "D", 1)
        self.assertEqual(score([("plain02", "C", 2), loss], [loss]), "C")
        with self.assertRaises(ValueError):
            diagnose.choice({})
