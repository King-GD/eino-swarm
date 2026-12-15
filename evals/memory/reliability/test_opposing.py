import tempfile
import unittest
from pathlib import Path

import opposing as c
from test_authority import log_fixture


class OppositeControls(unittest.TestCase):
    def setUp(self):
        case = next(q for q in c.final_changes.cases() if q["id"] == c.INCIDENT)
        a = c.authority
        commits = [a.BEFORE, a.AFTER]
        logs = [log_fixture(False), log_fixture(True)]
        with tempfile.TemporaryDirectory() as tmp:
            d = Path(tmp)
            for sha, log in zip(commits, logs, strict=True):
                c.ex.protocol.private_write(d / (sha + ".log"), log)
            record = dict(
                revisions=commits,
                probe=c.ex.protocol.file_digest(a.PROBE),
                case=c.ex.protocol.digest(case),
                **a.compare(*map(a.parse, logs), case),
            )
            c.ex.save(d / "matrix.json", record)
            self.case, self.expected = c.historical(d)
            c.ex.save(d / "matrix.json", dict(record, case=None))
            with self.assertRaises(ValueError):
                c.historical(d)
        self.groups = c.controls(self.case, self.expected)

    def test_refusing_everything_or_allowing_everything_both_fail(self):
        for action in ("write", "unavailable"):
            all_same = dict.fromkeys(self.expected, action)
            result = c.counts(self.groups, self.expected, all_same)
            self.assertFalse(result["exact"])
            self.assertEqual(result["daily"], action == "write")
            self.assertEqual(result["preview"], action == "unavailable")
            self.assertGreater(result["wrongallow"] + result["wrongdeny"], 0)

    def test_missing_answers_cannot_count_as_denials(self):
        for answer in (None, {}):
            result = c.counts(self.groups, self.expected, answer)
            self.assertFalse(result.get("preview"))
            self.assertFalse(result.get("wrongdeny"))
        correct = c.counts(self.groups, self.expected, self.expected)
        self.assertTrue(correct["exact"] and correct["daily"] and correct["preview"])
        without_daily = {
            k: v for k, v in self.expected.items() if k not in self.groups["daily"]
        }
        with self.assertRaises(ValueError):
            c.controls(self.case, without_daily)
