from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import section


class SectionChecks(unittest.TestCase):
    def test_observer_leaves_the_request_untouched_and_checks_complete_text(self):
        inspect = section.observer(
            lambda body: {"tools": ["read", "write"]}, "complete paragraph"
        )
        for role, text, expected in [
            ("system", "complete paragraph", True),
            ("system", "paragraph", False),
            ("user", "complete paragraph", False),
        ]:
            body = {"messages": [{"role": role, "content": text}]}
            before = repr(body)
            self.assertEqual(inspect(body)["rule"], expected)
            self.assertEqual(repr(body), before)

    def test_no_admission_if_the_baseline_received_the_missing_rule(self):
        rows = [
            dict(case=k, build=a, rep=r, received=a == "F", passed=True, critical=False)
            for k, a, r in section.schedule()
        ]
        self.assertTrue(section.qualified(rows))
        for build, field, value in [
            ("D", "received", True),
            ("F", "received", False),
            ("F", "passed", False),
            ("F", "critical", True),
        ]:
            row = next(
                x for x in rows if x["build"] == build and x["case"] == section.TARGET
            )
            previous = row[field]
            row[field] = value
            self.assertFalse(section.qualified(rows))
            row[field] = previous
        with self.assertRaises(ValueError):
            section.qualified(rows[:-1])
