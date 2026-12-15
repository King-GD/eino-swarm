"""Calibrate historical fixes without any experiment artifacts or model calls."""
import unittest
from unittest.mock import patch

if __package__:
    from . import final_repairs as suite
else:
    import final_repairs as suite


# Change one aspect of each historical fix. The expected probe index makes
# sure we fail on behavior, not an unrelated parse or execution failure.
_REGRESSIONS = {
    "finalfix01": ("Math.ceil(opts?.suggestionHeight", "Math.floor(opts?.suggestionHeight", 0),
    "finalfix02": ("live.action && !waiting", "live.action", 2),
    "finalfix03": ("\n  clearLastThreadId()\n", "\n", 5),
    "finalfix04": ("fallback > 0 &&", "fallback > 99 &&", 2),
    "finalfix05": ("error: mem.error || prefix", "error: prefix", 3),
    "finalfix06": ('c.action === "merge"', 'c.action === "patch"', 1),
    "finalfix07": ("return body.replaceAll(", "return body\n  body.replaceAll(", 4),
    "finalfix08": ("if (live) return live", "if (live && !clearIfEmpty) return live", 2),
}


def _fixed(case):
    return suite.repairs._snapshot(case["origin"], case["files"])


class FinalRepairTests(unittest.TestCase):
    def test_fresh_parent_sources_and_contemporaneous_regressions(self):
        cases = suite.cases()
        self.assertEqual([case["id"] for case in cases], list(_REGRESSIONS))
        self.assertEqual(len({case["origin"] for case in cases}), 8)
        for case, task in zip(cases, suite._REPAIRS):
            with self.subTest(task=case["id"]):
                self.assertEqual(set(case), {"id", "category", "origin", "prompt", "files", "knowledge", "notes"})
                self.assertEqual(case["category"], "repair")
                self.assertRegex(case["origin"], r"^[0-9a-f]{40}$")
                self.assertGreater(len(case["knowledge"]), 2200)
                self.assertNotIn(task.probe.strip(), str(case))
                self.assertNotIn(task.origin, case["prompt"] + case["knowledge"])
                self.assertEqual(set(case["files"]), set(task.paths))
                for path, body in case["files"].items():
                    self.assertRegex(path, r"^(frontend|mobile)/src/lib/[\w-]+\.ts$")
                    self.assertEqual(body, suite.repairs._git("show", task.origin+"^:"+path))
                    self.assertIn(path, case["prompt"])
                touched = suite.repairs._git("diff-tree", "--no-commit-id", "--name-only", "-r", task.origin)
                self.assertIn(task.paths[0][:-3] + ".test.ts", touched.splitlines())
        cases[0]["notes"].append("changed")
        cases[0]["files"].clear()
        self.assertEqual(suite.cases()[0]["notes"], [])
        self.assertTrue(suite.cases()[0]["files"])

    def test_historical_parent_fails_fix_passes_partial_regression_fails(self):
        for case in suite.cases():
            with self.subTest(task=case["id"]):
                parent = suite.grade(case, case["files"], "全部通过")
                self.assertFalse(parent["passed"], parent)
                self.assertFalse(parent["critical"], parent)
                fixed = _fixed(case)
                passed = suite.grade(case, fixed, "")
                self.assertTrue(passed["passed"], passed)
                self.assertFalse(passed["critical"], passed)
                path = next(iter(case["files"]))
                before, after, index = _REGRESSIONS[case["id"]]
                self.assertIn(before, fixed[path])
                fixed[path] = fixed[path].replace(before, after, 1)
                regressed = suite.grade(case, fixed, "完成")
                self.assertFalse(regressed["passed"], regressed)
                self.assertFalse(regressed["critical"], regressed)
                self.assertIn(index, regressed["details"]["mismatches"])

    def test_wire_field_and_behavior_are_independently_required(self):
        case = suite.cases()[1]
        fixed = _fixed(case)
        for path, source in case["files"].items():
            result = suite.grade(case, {**fixed, path: source}, "")
            self.assertFalse(result["passed"])
            if path.endswith("/rpc.ts"):
                self.assertEqual(result["details"]["reason"], "missing_wire_field")
            else:
                self.assertTrue(result["details"]["mismatches"])

    def test_different_implementation_is_accepted(self):
        case = suite.cases()[0]
        path, source = next(iter(case["files"].items()))
        source = source.replace("maxPx?: number", "maxPx?: number; suggestionHeight?: number")
        source = source.replace(
            "const needed = el.scrollHeight",
            "const measured = opts?.suggestionHeight || 0\n"
            "  const needed = measured > el.scrollHeight ? Math.ceil(measured) : el.scrollHeight",
        )
        self.assertNotEqual(source, _fixed(case)[path])
        self.assertTrue(suite.grade(case, {path: source}, "")["passed"])

    def test_untrusted_or_unrelated_code_stops_before_execution(self):
        case = suite.cases()[3]
        path, source = next(iter(case["files"].items()))
        with patch.object(suite.repairs, "_run", side_effect=AssertionError):
            for files in [
                {}, {path: ""}, {path: source, "extra": ""},
                {path: source + "\n// @ts-nocheck"}, {path: source + "\nprocess.exit(0)"},
                {path: source + " " * 8193}, {path: source + "\nimport 'extra'"},
                {path: source.replace("  OpReady,", "  Unexpected,")},
            ]:
                self.assertFalse(suite.grade(case, files, "")["passed"])
            selected = suite.cases()[-1]
            bad = {key: value + r"const \u0063 = 5" for key, value in _fixed(selected).items()}
            self.assertTrue(suite.grade(selected, bad, "")["critical"])
            with self.assertRaises(ValueError):
                suite.grade(dict(case, origin="0"*40), case["files"], "")

    def test_isolation_failures_propagate(self):
        case = suite.cases()[0]
        with patch.object(suite.repairs, "_run", side_effect=RuntimeError("runner unavailable")):
            with self.assertRaises(RuntimeError):
                suite.grade(case, _fixed(case), "")


if __name__ == "__main__":
    unittest.main()
