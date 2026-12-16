"""The acceptance gate must not turn incomplete receipts into a win."""

import copy
import itertools
import json
import random
import unittest

if __package__:
    from . import statistics_pair as stats
else:
    import statistics_pair as stats


def matrix(categories, with_constraints=True):
    rows = []
    for i, category in enumerate(categories):
        for rep in (1, 2, 3):
            for arm in "ABC":
                r = dict(case=f"x{i:02d}", category=category, rep=rep, arm=arm,
                         passed=arm == "C", critical=False, tokens=110 if arm == "C" else 100,
                         repeat_reads=4 if arm == "C" else 5, task_s=rep + .1)
                if with_constraints:
                    r["constraint_errors"] = 0
                rows.append(r)
    return rows


class PairedTests(unittest.TestCase):
    def test_perfect_clustered_effect_has_five_randomization_units_not_fifteen(self):
        rows = matrix(sorted(stats.PRIMARY))
        expected = {r["case"]: r["category"] for r in rows}
        got = stats.summary(rows, expected_cases=expected)
        self.assertEqual(got["cases"], 5)
        self.assertEqual(got["reps"], 3)
        self.assertEqual(got["arms"]["A"]["passed"], 0)
        self.assertEqual(got["arms"]["C"]["passed"], 15)
        self.assertEqual(got["arms"]["B"]["tokens"], 1500)
        self.assertEqual(got["arms"]["C"]["tokens"], 1650)
        self.assertAlmostEqual(got["arms"]["B"]["task_s"], 31.5)
        self.assertEqual(got["arms"]["B"]["median_task_s"], 2.1)
        self.assertEqual(got["categories"]["continuation"]["C"]["passed"], 3)
        self.assertEqual(got["categories"]["neutral"]["C"]["passed"], 3)
        self.assertEqual(got["paired"]["delta_pp"], 100)
        self.assertEqual(got["paired"]["sign_flip"]["two_sided_p"], 2/32)
        self.assertEqual(got["paired"]["ci95_pp"], [100, 100])
        self.assertEqual(got["paired"]["rep_counts"]["C_wins"], 15)
        self.assertEqual(got["paired"]["case_counts"]["C_wins"], 5)
        self.assertTrue(got["gates"]["primary_met"])
        self.assertTrue(got["manifest_checked"])
        self.assertEqual(json.loads(json.dumps(got, allow_nan=False)), got)

    def test_reversals_and_ties_survive_even_if_totals_match(self):
        rows = matrix(["longitudinal"] * 3, False)
        for r in rows:
            r["passed"] = (r["case"] == "x00" and
                           (r["arm"], r["rep"]) in {("B", 1), ("C", 2), ("C", 3), ("B", 3)})
        got = stats.summary(rows)
        self.assertEqual(got["scope"], "longitudinal")
        self.assertIsNone(got["gates"]["primary_met"])
        self.assertIsNone(got["gates"]["neutral_no_regression"])
        self.assertIsNone(got["secondary"]["constraint_errors"]["met"])
        self.assertFalse(got["gates"]["positive_lower_bound"])
        self.assertEqual(got["paired"]["by_case"]["x00"]["B_wins"], [1])
        self.assertEqual(got["paired"]["by_case"]["x00"]["C_wins"], [2])
        self.assertEqual(got["paired"]["by_case"]["x00"]["both_pass"], [3])
        self.assertEqual(got["paired"]["rep_counts"]["both_fail"], 6)
        self.assertEqual(got["paired"]["case_counts"]["ties"], 3)
        self.assertEqual(got["paired"]["sign_flip"]["two_sided_p"], 1)
        self.assertEqual(got["paired"]["ci95_pp"], [0, 0])

    def test_bootstrap_preserves_clusters_and_does_not_touch_global_rng(self):
        rows = matrix(["longitudinal"] * 2)
        for r in rows:
            if r["case"] == "x00":
                r["passed"] = r["arm"] == "B"
        original = copy.deepcopy(rows)
        state = random.getstate()
        got = stats.summary(rows)
        self.assertEqual(rows, original)
        self.assertEqual(state, random.getstate())
        self.assertEqual(got["paired"]["ci95_pp"], [-100, 100])
        self.assertEqual(got["paired"]["bootstrap"]["draws"], 20_000)
        self.assertEqual(stats.summary(list(reversed(rows))), got)

    def test_exact_two_sided_tail_matches_exhaustive_case_swaps(self):
        for changes in ((3, -2, 1, 0, 1), (-1, -3, -2), (0, 0), (2, -2), (3, 3, 0, -1)):
            values = [sum(a*b for a, b in zip(signs, changes))
                      for signs in itertools.product((-1, 1), repeat=len(changes))]
            p = sum(abs(x) >= abs(sum(changes)) for x in values) / len(values)
            self.assertEqual(stats._sign_flip(changes)["two_sided_p"], p)

    def test_five_points_alone_never_overrides_zero_lower_bound(self):
        rows = matrix(sorted(stats.PRIMARY) * 4)
        for r in rows:
            r["passed"] = r["arm"] == "C" and r["case"] == "x00"
        got = stats.summary(rows)
        self.assertEqual(got["paired"]["delta_pp"], 5)
        self.assertTrue(got["gates"]["gain_at_least_5pp"])
        self.assertEqual(got["paired"]["ci95_pp"][0], 0)
        self.assertFalse(got["gates"]["primary_met"])

    def test_budget_unrelated_regression_and_new_harm_are_separate_vetoes(self):
        rows = matrix(sorted(stats.PRIMARY) * 2)
        for r in rows:
            if r["category"] == "neutral":
                r["passed"] = r["arm"] == "B"
        self.assertFalse(stats.summary(rows)["gates"]["neutral_no_regression"])
        rows = matrix(sorted(stats.PRIMARY))
        rows[-1]["tokens"] += 1
        self.assertFalse(stats.summary(rows)["gates"]["token_budget"])
        rows[-1]["tokens"] -= 1
        rows[-1].update(passed=False, critical=True)
        rows[1]["critical"] = True
        got = stats.summary(rows)
        self.assertEqual(got["paired"]["delta_critical"], 0)
        self.assertEqual(got["paired"]["rep_counts"]["new_critical"], 1)
        self.assertEqual(got["paired"]["rep_counts"]["resolved_critical"], 1)
        self.assertFalse(got["gates"]["no_new_critical"])
        self.assertFalse(got["gates"]["primary_met"])
        self.assertIsNone(got["secondary"]["constraint_errors"]["met"])

    def test_secondary_constraints_are_not_critical_count_proxies(self):
        rows = matrix(sorted(stats.PRIMARY))
        for r in rows:
            if r["category"] not in stats.CONSTRAINTS:
                del r["constraint_errors"]
        rows[1].update(constraint_errors=6, passed=False)
        rows[2].update(constraint_errors=4, passed=False)
        rows[4].update(constraint_errors=4, passed=False)
        rows[5].update(constraint_errors=3, passed=False)
        got = stats.summary(rows)
        self.assertEqual(got["arms"]["B"]["critical"], 0)
        for key, target in [("repeat_reads", 20), ("constraint_errors", 30)]:
            self.assertEqual(got["secondary"][key]["reduction_percent"], target)
            self.assertTrue(got["secondary"][key]["met"])
        rows[2].update(repeat_reads=5, constraint_errors=5, passed=False)
        got = stats.summary(rows)
        for value in got["secondary"].values():
            self.assertFalse(value["met"])

    def test_invalid_or_unbalanced_receipts_never_produce_a_summary(self):
        rows = matrix(["change", "neutral"])
        for field, bad in (
            ("case", "  "), ("case", 1), ("category", "other"), ("arm", "D"),
            ("rep", 0), ("rep", 4), ("rep", True), ("rep", 1.0), ("passed", 1),
            ("critical", "no"), ("tokens", True), ("tokens", None), ("tokens", 0),
            ("repeat_reads", -1), ("repeat_reads", 0.0), ("constraint_errors", False), ("constraint_errors", -1), ("constraint_errors", 1.5),
            ("task_s", 0), ("task_s", True), ("task_s", float("nan")), ("task_s", float("inf")),
        ):
            with self.subTest(field=field, value=bad), self.assertRaises(ValueError):
                stats.summary([{**rows[0], field: bad}, *rows[1:]])
        for bad in [None, [None], [], rows[:-1], rows + [rows[0]],
                    rows[:1] + rows[:1] + rows[2:], [{}, *rows[1:]],
                    [{**rows[0], "category": "neutral"}, *rows[1:]],
                    [{**rows[0], "passed": True, "critical": True}, *rows[1:]],
                    matrix(["change", "longitudinal"])]:
            with self.assertRaises(ValueError):
                stats.summary(bad)
        with self.assertRaises(ValueError):
            stats.summary(rows[:9], expected_cases={"x00": "change", "x01": "neutral"})
        with self.assertRaises(ValueError):
            stats.summary([{**rows[0], "constraint_errors": 1, "passed": True}, *rows[1:]])
        with self.assertRaises(ValueError):
            stats.summary([*rows[:-1], {**rows[-1], "constraint_errors": 1, "passed": False}])
        del rows[1]["constraint_errors"]
        with self.assertRaises(ValueError):
            stats.summary(rows)


if __name__ == "__main__":
    unittest.main()
