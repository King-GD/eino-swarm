"""An extra development build does not justify changing the comparison."""

import unittest

import challenge
import planning
import screen
import validation


class PreservedDesign(unittest.TestCase):
    def test_compare_different_binaries_without_resampling_exposed_tasks(self):
        original = screen.order(screen.SAMPLE, "FG")
        self.assertEqual(
            challenge.substitute(original, "FG", "FS"),
            screen.order(screen.SAMPLE, "FS"),
        )
        old = [
            (k, "P" if a == "E" else a, r)
            for k, a, r in validation.order(planning.PORTFOLIO, "G")
        ]
        new = [
            (k, "S" if a == "E" else a, r)
            for k, a, r in validation.order(planning.PORTFOLIO, "H")
        ]
        self.assertEqual(challenge.substitute(old, "GP", "HS"), new)
        for wrong in ("H", "BB", "HO", "BBQ", "HH"):
            with self.assertRaises(ValueError):
                challenge.substitute(old, "GP", wrong)
        with self.assertRaises(ValueError):
            challenge.substitute(old, "GF", "HS")

    def test_a_single_exposure_or_lost_read_is_visible(self):
        read = {"tools": sorted(challenge.READS)}
        other = {"tools": read["tools"] + ["schedule_wake", "send_task_message"]}
        self.assertEqual(challenge.check_surface([read])["exposed"], 0)
        self.assertEqual(
            challenge.check_surface([read, other, read]),
            dict(exposed=1, permissions=["schedule_wake", "send_task_message"]),
        )
        for observations in ([], [read, {"tools": ["read_project_topic"]}]):
            with self.assertRaises(ValueError):
                challenge.check_surface(observations)
