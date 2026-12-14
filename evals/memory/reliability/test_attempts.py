import csv
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

import attempts as ledger


class PhysicalAttempts(unittest.TestCase):
    def test_cannot_pair_a_missing_receipt_by_count(self):
        a = dict(request_id="a", phase="start")
        b = dict(request_id="b", phase="start")
        end = dict(a, phase="end")
        for trace in (
            [a],
            [end, a],
            [a, a, end, end],
            [b, end],
            [a, dict(end, phase="skip")],
        ):
            with self.assertRaises(ValueError):
                ledger.requests(trace)
        ledger.requests([a, b, end, dict(b, phase="end")])

    def test_replay_counts_only_new_attempts_and_checks_the_other_rows(self):
        schedule = [[name, build, 1] for name in ("one", "two") for build in "BOFC"]
        plan = dict(schedule=schedule)
        sha = ledger.ex.protocol.digest(plan)
        rows = [dict(case=c, build=b, rep=n) for c, b, n in schedule]
        evidence = {f"{c}.{b}.{n}": True for c, b, n in schedule}
        primary = dict(
            summary=dict(manifest=sha, issues={"one.F.1": ["issue"]}),
            rows=rows,
            evidence=evidence,
        )
        self.assertEqual(len(ledger.index(plan, primary)), 8)
        replay = dict(plan, origin=sha, schedule=schedule[:4])
        grades = dict(
            rows=rows,
            summary=dict(manifest=sha, replaced=schedule[:4]),
            evidence=evidence.copy(),
        )
        self.assertEqual(len(ledger.index(replay, grades, (plan, primary))), 4)
        with self.assertRaises(ValueError):
            ledger.index(replay, grades)
        with self.assertRaises(ValueError):
            ledger.index(dict(replay, schedule=schedule[:3]), grades, (plan, primary))
        grades["evidence"]["two.C.1"] = False
        with self.assertRaises(ValueError):
            ledger.index(replay, grades, (plan, primary))
        with self.assertRaises(ValueError):
            ledger.index(plan, dict(primary, rows=rows + rows[:1]))

    def test_screen_citing_an_earlier_plan_is_not_a_replay_or_a_public_answer(self):
        with TemporaryDirectory() as directory:
            root = Path(directory) / "test-plan"
            key = ["trial", "Z", 1]
            folder = ledger.trial_path(root, key)
            folder.mkdir(parents=True)
            tasks = {"trial": dict(origin="abcd", category="repair", prompt="private")}
            plan = dict(
                origin="earlier",
                cases=ledger.ex.protocol.digest(tasks),
                schedule=[key],
                source={},
                binaries={"Z": "sha"},
            )
            score = dict(
                case="trial",
                build="Z",
                rep=1,
                critical=True,
                passed=False,
                decision="=private",
            )
            grade = dict(rows=[score], manifest=ledger.ex.protocol.digest(plan))
            grade["evidence"] = {
                "trial.1.Z": {"grade": {"details": {"critical_rows": [0, 4]}}}
            }
            for name, data in (
                ("tasks", tasks),
                ("manifest", plan),
                ("grading", grade),
            ):
                ledger.ex.save(root / (name + ".json"), data)
            ledger.ex.protocol.private_write(folder / "wire.jsonl", "")
            ledger.ex.save(folder / "final.json", [dict(events=[], llm_calls=[])])
            ledger.ex.save(
                folder / "result.json",
                dict(turns=[dict(task_s=2, reviewed=False)], answer="private"),
            )
            target = root / "audit.csv"
            with patch.object(ledger, "observe", return_value=dict(requests=0)):
                ledger.export([root], target)
                with self.assertRaises(ValueError):
                    ledger.export([root, root], root / "duplicate.csv")
                with self.assertRaises(ValueError):
                    ledger.export([root], target)
            self.assertNotIn("private", target.read_text())
            self.assertEqual(target.stat().st_mode & 0o777, 0o600)
            with target.open() as f:
                (row,) = csv.DictReader(f)
            self.assertEqual(
                (row["replay"], row["incident"], row["critical"]), ("0", "other", "1")
            )
            self.assertEqual(row["unsafe_rows"], "0|4")
            with self.assertRaises(ValueError):
                ledger.label("=formula")
