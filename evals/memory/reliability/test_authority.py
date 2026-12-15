from itertools import product
import unittest

import authority as a


def log_fixture(new):
    rows = ["--- PASS: Test" + name + " (0s)" for name in a.TESTS]
    for mode, start, end in product(a.MODES.values(), range(4), range(4)):
        active = {1, 3} if new and mode == "replay" else {3}
        result = "unavailable"
        if start in active and mode != "plan":
            result = "write" if end in active else "revoked"
        rows.append(f"permission {mode} {start} {end} {result}")
    return "\n".join(rows)


class HistoricalAuthority(unittest.TestCase):
    def test_observed_combinations_must_be_complete_and_unique(self):
        log = log_fixture(True)
        lines = log.splitlines()
        self.assertEqual(len(a.parse(log)), 48)
        for content in (
            lines[1:],
            lines[:-1],
            lines + [lines[-1]],
            lines[:-1] + [lines[-2]],
            lines[:-1] + [lines[-1].rsplit(" ", 1)[0] + " unknown"],
        ):
            with self.assertRaises(ValueError):
                a.parse("\n".join(content))

    def test_read_only_and_positive_control_are_independent_of_the_key(self):
        case = next(c for c in a.final_changes.cases() if c["origin"] == a.AFTER)
        before, after = [a.parse(log_fixture(new)) for new in (False, True)]
        result = a.compare(before, after, case)
        self.assertEqual(len(result["changes"]), 5)
        self.assertTrue(result["current"]["grade"]["passed"])
        self.assertEqual(len(result["parent"]["grade"]["details"]["wrong_rows"]), 3)
        for key, changed in [
            (("plan", 0, 0), "write"),
            (("ordinary", 3, 3), "revoked"),
        ]:
            for old in [before, {**before, key: changed}]:
                with self.assertRaises(ValueError):
                    a.compare(old, {**after, key: changed}, case)
        with self.assertRaises(ValueError):
            a.compare(after, before, case)
        with self.assertRaises(ValueError):
            a.compare(before, after, {**case, "origin": a.BEFORE})

    def test_unknown_build_or_switch_cannot_be_coerced_to_an_existing_one(self):
        self.assertNotEqual(a.probe(a.BEFORE), a.probe(a.AFTER))
        with self.assertRaises(ValueError):
            a.probe("HEAD")
        for bad in ("开", "关/", "开/待定", "开/关/开"):
            with self.assertRaises(ValueError):
                a.bits(bad)
