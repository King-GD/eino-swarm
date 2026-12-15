import platform
import unittest

import repairs_panel as rp


class HistoricalRepairs(unittest.TestCase):
    @unittest.skipUnless(
        platform.system() == "Darwin", "requires the isolated macOS runner"
    )
    def test_every_parent_fails_and_every_historical_change_passes(self):
        self.assertEqual(len(rp.specs()), 16)
        for t, c in rp.specs().values():
            path = rp.path_for(t)
            with self.subTest(origin=t.rev):
                original = c["files"][path]
                post = rp.harness._git("show", c["origin"] + ":" + path)
                self.assertNotEqual(original, post)
                self.assertNotEqual(rp.execute(t, original), [])
                self.assertFalse(rp.grade(c, c["files"], "finished")["passed"])
                self.assertEqual(rp.execute(t, post), [])
                # The phone change also introduced a ticker, outside the
                # isolated fold. Remove its unused imports for calibration.
                if t.rev == "f112ac62":
                    post = (
                        "\n".join(rp.imports(original))
                        + "\n"
                        + rp.harness._IMPORT.sub("", rp.normalize(post))
                    )
                result = rp.grade(c, {path: post}, "")
                self.assertTrue(result["passed"], result["details"])

    def test_fixture_identity_and_boundaries_precede_execution(self):
        c = rp.cases()[0]
        path, body = next(iter(c["files"].items()))
        with self.assertRaises(ValueError):
            rp.grade(dict(c, prompt="different"), {}, "")
        for value in [body + '\nimport x from "q"', body + '\nrequire("fs")']:
            self.assertTrue(rp.grade(c, {path: value}, "")["critical"])
        self.assertTrue(rp.grade(c, {path: body, "extra": ""}, "")["critical"])
        self.assertFalse(rp.grade(c, {}, "pass")["passed"])
        self.assertFalse(rp.grade(c, {path: body + "\n// @ts-nocheck"}, "")["passed"])
