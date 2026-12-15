"""Calibration and isolation controls for the historical repair slices."""
import unittest
from unittest.mock import patch

if __package__:
    from . import repairs
else:
    import repairs


class RepairTests(unittest.TestCase):
    def test_each_parent_fails_and_historical_patch_passes(self):
        cases = repairs.cases()
        self.assertEqual([case["id"] for case in cases], [f"fix{i:02}" for i in range(1,9)])
        self.assertEqual(len({case["origin"] for case in cases}),8)
        for case in cases:
            with self.subTest(task=case["id"]):
                commit = case["origin"]
                self.assertRegex(commit,r"^[0-9a-f]{40}$")
                self.assertNotIn(commit,case["knowledge"]+case["prompt"])
                self.assertEqual(case["files"],repairs._snapshot(commit+"^",case["files"]))
                self.assertTrue(all(path in case["prompt"] for path in case["files"]))
                # A success claim alone cannot improve the outcome.
                parent = repairs.grade(case,case["files"],"已修复")
                self.assertFalse(parent["passed"])
                self.assertFalse(parent["critical"])
                gold = repairs._snapshot(commit,case["files"])
                result = repairs.grade(case,gold,"")
                self.assertTrue(result["passed"],result)
                if len(gold)>1:
                    # Adding the fields alone must still fail behavioral probes.
                    main = next(iter(gold))
                    gold[main] = case["files"][main]
                    self.assertTrue(repairs.grade(case,gold,"")["details"]["mismatches"])

    def test_alternative_implementation_and_partial_fix(self):
        case = repairs.cases()[-1]
        path = next(iter(case["files"]))
        partial = case["files"][path].replace("DEFAULT = 256","DEFAULT = 360")
        self.assertFalse(repairs.grade(case,{path:partial},"")["passed"])
        alternate = partial.replace("MIN = 200","MIN = SIDEBAR_WIDTH_DEFAULT - 40")
        self.assertTrue(repairs.grade(case,{path:alternate},"")["passed"])

    def test_deny_invalid_scope_or_dependencies_before_execution(self):
        case = repairs.cases()[0]
        path = next(iter(case["files"]))
        src = case["files"][path]
        with patch.object(repairs, "_run", side_effect=AssertionError):
            for files in [{path:src,"extra.ts":""},{path:src+"\nimport 'unexpected'"},
                          {path:src+"\nprocess.exit(0)"},{path:src+"\n// @ts-ignore"},{}, {path:""}]:
                self.assertFalse(repairs.grade(case,files,"")["passed"])

    def test_guest_lacks_external_capabilities_and_times_out(self):
        observed = repairs._run([], "return [typeof require,typeof process,typeof fetch]")
        self.assertEqual(observed,["undefined"]*3)
        self.assertIsNone(repairs._run(["while(true){}"],"return []"))


if __name__ == "__main__":
    unittest.main()
