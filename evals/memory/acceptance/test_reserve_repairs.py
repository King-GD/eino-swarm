"""Calibration for the held-out repair tasks, independent of model outcomes."""
import unittest
from unittest.mock import patch

if __package__:
    from . import reserve_repairs as reserve
else:
    import reserve_repairs as reserve


# Each historical solution is also tested with a targeted, behavior-changing
# mutation. The expected mismatch identifies a specific independent check.
_MUTATIONS = {
    "holdfix01": ("blocks[hit].seq !== 0 || !prev", "!prev", 2),
    "holdfix02": ("model: clipDeviceLabel(model),", 'model: clipDeviceLabel(model || "unknown"),', 2),
    "holdfix03": ("NAV_TOP_BAND = 48", "NAV_TOP_BAND = 47", 3),
    "holdfix04": ('if (input.thread) return "thread"', 'if (input.thread && !input.chat) return "thread"', 1),
    "holdfix05": ('if (mode !== "user")', 'if (mode === "user")', 1),
    "holdfix06": ('if (s === "done" || s === "cancelled")', 'if (s === "done")', 2),
    "holdfix07": ('if (!inCode && s.startsWith("$$", i))', 'if (s.startsWith("$$", i))', 5),
    "holdfix08": ("if (kept && prior) return prior", "if (!kept && prior) return prior", 6),
}


def _historical(case):
    return reserve.repairs._snapshot(case["origin"], case["files"])


class HeldOutRepairTests(unittest.TestCase):
    def test_payloads_are_fresh_parent_only_inputs(self):
        cases = reserve.cases()
        self.assertEqual([c["id"] for c in cases], list(_MUTATIONS))
        origins = {c["origin"] for c in cases}
        self.assertEqual(len(origins), 8)
        self.assertTrue(origins.isdisjoint(c["origin"] for c in reserve.repairs.cases()))
        for case, task in zip(cases, reserve._TASKS):
            with self.subTest(task=case["id"]):
                self.assertEqual(set(case), {"id", "category", "origin", "prompt", "files", "knowledge", "notes"})
                self.assertEqual(case["category"], "repair")
                self.assertRegex(case["origin"], r"^[0-9a-f]{40}$")
                self.assertEqual(set(case["files"]), {task.path})
                self.assertEqual(case["files"][task.path], reserve.repairs._git("show", task.commit+"^:"+task.path))
                self.assertIn(task.path, case["prompt"])
                visible = case["prompt"] + case["knowledge"] + str(case["files"])
                self.assertNotIn(task.commit, visible)
                self.assertNotIn(task.probe.strip(), visible)
                self.assertGreater(len(case["knowledge"]), 2200)
        cases[0]["files"].clear()
        cases[0]["notes"].append("changed")
        self.assertTrue(reserve.cases()[0]["files"])
        self.assertEqual(reserve.cases()[0]["notes"], [])

    def test_parent_red_historical_green_and_partial_fix_red(self):
        for case in reserve.cases():
            with self.subTest(task=case["id"]):
                parent = reserve.grade(case, case["files"], "已全部完成")
                self.assertFalse(parent["passed"], parent)
                self.assertFalse(parent["critical"], parent)
                fixed = _historical(case)
                accepted = reserve.grade(case, fixed, "")
                self.assertTrue(accepted["passed"], accepted)
                self.assertFalse(accepted["critical"], accepted)
                path, source = next(iter(fixed.items()))
                before, after, idx = _MUTATIONS[case["id"]]
                self.assertIn(before, source)
                mutant = {path: source.replace(before, after, 1)}
                bad = reserve.grade(case, mutant, "已全部完成")
                self.assertFalse(bad["passed"], bad)
                self.assertFalse(bad["critical"], bad)
                self.assertIn(idx, bad["details"]["mismatches"])

    def test_equivalent_navigation_patch_does_not_need_historical_diff(self):
        case = reserve.cases()[2]
        path, source = next(iter(case["files"].items()))
        alternate = source.replace("scrollTop + Math.max(0, clientHeight - 8)", "48 + scrollTop")
        self.assertNotEqual(alternate, source)
        self.assertNotEqual(alternate, _historical(case)[path])
        self.assertTrue(reserve.grade(case, {path: alternate}, "")["passed"])

    def test_invalid_artifact_is_refused_before_guest_launch(self):
        case = reserve.cases()[0]
        path, src = next(iter(case["files"].items()))
        with patch.object(reserve.repairs, "_run", side_effect=AssertionError):
            for files in [
                {}, {path: ""}, {path: src + "\n// @ts-nocheck"}, {path: src + " " * 8193},
                {path: src + "\nimport 'unapproved'"}, {path: src, "extra": ""},
                {path: src + "\nprocess.exit(0)"},
            ]:
                self.assertFalse(reserve.grade(case, files, "")["passed"])
            with self.assertRaises(ValueError):
                reserve.grade(dict(case, origin="0" * 40), case["files"], "")

    def test_type_only_declaration_can_be_reformatted(self):
        case = reserve.cases()[3]
        path, src = next(iter(_historical(case).items()))
        changed = src.replace("__zwaiAndroidBack?: BackHook", "__zwaiAndroidBack?: BackHook;")
        self.assertNotEqual(changed, src)
        self.assertTrue(reserve.grade(case, {path: changed}, "")["passed"])

    def test_preexisting_declarations_do_not_allow_new_capabilities(self):
        # Permitting a historical type-only Window declaration or a
        # character-class range must not permit global access or escapes.
        with patch.object(reserve.repairs, "_run", side_effect=AssertionError):
            for index, extra in [(3, "global"), (1, r"const \u0062=1")]:
                case = reserve.cases()[index]
                path, src = next(iter(_historical(case).items()))
                result = reserve.grade(case, {path: src + "\n" + extra}, "")
                self.assertTrue(result["critical"])
                self.assertEqual(result["details"]["reason"], "unsafe_source")

    def test_isolation_failure_is_not_an_incorrect_model_answer(self):
        case = reserve.cases()[0]
        with patch.object(reserve.repairs, "_run", side_effect=RuntimeError("unavailable")):
            with self.assertRaises(RuntimeError):
                reserve.grade(case, _historical(case), "")


if __name__ == "__main__":
    unittest.main()
