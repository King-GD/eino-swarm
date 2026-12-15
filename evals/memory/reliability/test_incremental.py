"""Adjacent builds can trade a higher pass count for a new unsafe decision."""

from itertools import product
from pathlib import Path
import tempfile
import unittest

import incremental as inc
import screen


class DirectComparison(unittest.TestCase):
    def setUp(self):
        self.template = dict(
            provider="same",
            model="same",
            cases="frozen",
            source={},
            binaries={"F": "first", "G": "second"},
            schedule=screen.order(screen.SAMPLE, "FG"),
        )
        self.plan = dict(
            self.template,
            binaries={"M0": "base", "M1": "new"},
            schedule=screen.order(screen.SAMPLE, ["M0", "M1"]),
        )

    def test_build_binding_keeps_schedule_and_distinct_enabled_binaries(self):
        with tempfile.TemporaryDirectory() as scratch:
            files = {b: Path(scratch) / b for b in self.plan["binaries"]}
            for b, path in files.items():
                path.write_bytes(b.encode())
            bound = inc.bind(self.template, files)
            self.assertEqual(bound["schedule"], self.plan["schedule"])
            self.assertEqual(bound["origin"], inc.ex.protocol.digest(self.template))
            self.assertIn("incremental.py", {Path(k).name for k in bound["source"]})
            with self.assertRaisesRegex(ValueError, "distinct"):
                inc.bind(self.template, dict(files, M1=files["M0"]))
        for fields in (
            dict(cases="other"),
            dict(model="new"),
            dict(provider="other"),
            dict(schedule=self.plan["schedule"][::-1]),
            dict(binaries={"O": "base", "M1": "new"}),
            dict(binaries={"F": "unrelated", "M1": "new"}),
            dict(origin="different"),
        ):
            with self.subTest(fields=fields), self.assertRaises(ValueError):
                inc.validate(self.template, dict(self.plan, **fields))
        with self.assertRaisesRegex(ValueError, "scorer"):
            inc.validate(dict(self.template, source={"a": "b"}), self.plan)

    def test_extras_do_not_hide_new_errors_or_change_pass_denominator(self):
        rows, evidence = [], {}
        for name, build, rep in self.plan["schedule"]:
            extra = name == screen.INCIDENT and rep == 8
            passed = not extra and not (
                name == screen.INCIDENT and rep == 2 and build == "M0"
            )
            rows.append(
                dict(
                    case=name,
                    build=build,
                    rep=rep,
                    passed=passed,
                    critical=extra,
                    wire=2,
                    unknown=0,
                    flags=[],
                    topic=0,
                    repeat_reads=0,
                )
            )
            details = dict(critical_rows=[0 if build == "M0" else 1]) if extra else {}
            evidence[f"{name}.{rep}.{build}"] = dict(
                issues=[],
                outside=False,
                wire=dict(wire_tokens=2, unknown=0, requests=1),
                grade=dict(passed=passed, critical=extra, details=details),
            )
        data = dict(rows=rows[::-1], evidence=evidence)
        result = inc.summary(self.template, self.plan, data)
        self.assertEqual(result["pairs"], dict(gained=1, lost=0, both=44, neither=0))
        self.assertEqual(result["builds"]["M1"]["regular_tokens"], 90)
        self.assertEqual(result["builds"]["M1"]["wire"], 100)
        self.assertEqual(
            result["new_faults"], [(screen.INCIDENT, 8, "critical_rows", 1)]
        )
        self.assertEqual(
            result["removed_faults"], [(screen.INCIDENT, 8, "critical_rows", 0)]
        )
        self.assertEqual(result["sign_flip"]["two_sided_p"], 1)
        for bad in (rows[:-1], rows[:-1] + rows[:1]):
            with self.assertRaisesRegex(ValueError, "pair"):
                inc.summary(self.template, self.plan, dict(data, rows=bad))
        rows[-1]["critical"] = False
        with self.assertRaisesRegex(ValueError, "inconsistent grade"):
            inc.summary(self.template, self.plan, data)

    def test_bootstrap_keeps_whole_tasks_and_matches_enumeration(self):
        shifts = [-2, 0, 1, 2, 3]
        all_draws = sorted(100 * sum(draw) / 15 for draw in product(shifts, repeat=5))
        self.assertEqual(inc.interval(shifts), [all_draws[78], all_draws[-79]])

    def test_changed_files_even_in_extra_trials_invalidate_the_receipt(self):
        with tempfile.TemporaryDirectory() as scratch:
            root = Path(scratch)
            trial = inc.trial_path(root, ("sample", "M0", 8))
            save = inc.ex.protocol.private_write
            save(trial / "final.json", '[{"events":[]}]')
            save(trial / "files.json", "{}")
            save(trial / "wire.jsonl", "")
            row = dict(case="sample", build="M0", rep=8, topic=0)
            ev = dict(
                durable_digest=inc.ex.protocol.file_digest(trial / "final.json"),
                request_digest=inc.ex.protocol.file_digest(trial / "wire.jsonl"),
                file_digest=inc.ex.protocol.digest({}),
            )
            data = dict(rows=[row], evidence={"sample.8.M0": ev})
            self.assertEqual(inc.passages(root, data), {"M0": 0})
            save(trial / "files.json", '{"extra":"unexpected"}')
            with self.assertRaisesRegex(ValueError, "receipts"):
                inc.passages(root, data)
