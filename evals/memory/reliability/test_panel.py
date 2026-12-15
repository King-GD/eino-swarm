from collections import Counter
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import panel
from meter import ex
import panel_grade as grade


def receipts():
    messages = []
    seen = []
    calls = []
    for i, n in enumerate((50, 80, 50)):
        tag = str(i)
        seen.append(dict(id=tag, model=True, closed=""))
        messages.append(
            dict(
                phase="start",
                request_id=tag,
                skill_index=dict(
                    delivery=tag, full=False, partial=False, context=False
                ),
            )
        )
        messages.append(
            dict(
                phase="end",
                request_id=tag,
                raw_usage=dict(total_tokens=n),
                error_class="",
                http_status=200,
            )
        )
        calls.append(dict(total_tokens=n, err=""))
    return (
        messages,
        dict(receipts=seen, waited=True, quiet=True, active=0, build="O", off=True),
        calls,
    )


class Accounting(unittest.TestCase):
    def test_match_repeated_usage_and_ignore_order_only(self):
        events, delivery, calls = receipts()
        result = grade.usage(events, delivery, list(reversed(calls)), "O", False)
        self.assertTrue(result["exact"])
        self.assertEqual(result["wire_tokens"], 180)
        self.assertFalse(result["issues"])
        calls[0]["total_tokens"] += 1
        calls[1]["total_tokens"] -= 1
        self.assertTrue(grade.usage(events, delivery, calls, "O", False)["issues"])
        events[-1]["raw_usage"] = None
        self.assertFalse(grade.usage(events, delivery, calls, "O", False)["known"])

    def test_only_matched_timeout_and_eof_can_explain_zero(self):
        events, delivery, calls = receipts()
        calls[-1].update(total_tokens=0, err="context canceled")
        delivery["receipts"][-1]["closed"] = "BrokenPipeError"
        out = grade.usage(events, delivery, calls, "O", True)
        self.assertTrue(out["interrupted"])
        self.assertFalse(out["issues"])
        self.assertEqual((out["durable_tokens"], out["wire_tokens"]), (130, 180))
        self.assertTrue(grade.usage(events, delivery, calls, "O", False)["issues"])
        for k, v in [("http_status", 502), ("error_class", "other"), ("raw_usage", {})]:
            old = events[-1][k]
            events[-1][k] = v
            self.assertTrue(grade.usage(events, delivery, calls, "O", True)["issues"])
            events[-1][k] = old
        delivery["receipts"][-1]["closed"] = ""
        delivery["receipts"][1]["closed"] = "BrokenPipeError"
        self.assertTrue(grade.usage(events, delivery, calls, "O", True)["issues"])
        delivery["receipts"][1]["closed"] = ""
        self.assertTrue(grade.usage(events, delivery, calls, "O", True)["issues"])

    def test_reject_off_arm_leak_and_mixed_receipts(self):
        events, d, c = receipts()
        for invalid in (
            dict(d, active=1),
            dict(d, waited=False),
            dict(d, off=False),
            dict(d, build="C"),
            dict(d, receipts=d["receipts"][:2]),
        ):
            with self.assertRaises(ValueError):
                grade.usage(events, invalid, c, "O", False)
        self.assertIn(
            "not_quiet",
            grade.usage(events, dict(d, quiet=False), c, "O", False)["issues"],
        )
        for k in ("context", "full", "partial"):
            events[0]["skill_index"][k] = True
            with self.assertRaises(ValueError):
                grade.usage(events, d, c, "O", False)
            events[0]["skill_index"][k] = False


class Panel(unittest.TestCase):
    def test_complete_rotating_design_and_full_group_replay(self):
        names = [f"unit{i}" for i in range(60)]
        order = panel.schedule(names)
        self.assertEqual(order, panel.schedule(names))
        self.assertEqual(
            Counter(order),
            Counter((n, a, r) for n in names for a in "BOFC" for r in (1, 2, 3)),
        )
        for i in range(0, len(order), 4):
            self.assertEqual(len({(n, r) for n, a, r in order[i : i + 4]}), 1)
        for i in range(4):
            self.assertEqual(
                Counter(a for n, a, r in order[i::4]), dict.fromkeys("BOFC", 45)
            )
        replay = grade.v.matched(order, {"unit0.O.2": ["x"], "unit0.B.2": ["y"]})
        self.assertEqual(set(replay), {("unit0", a, 2) for a in "BOFC"})

    def test_binding_fails_on_different_candidate_or_input(self):
        with tempfile.TemporaryDirectory() as home:
            root = Path(home)
            c = root / "candidate"
            ex.protocol.private_write(c, b"one")
            tasks = [dict(id="x")]
            bank = dict(
                source={},
                schedule=[],
                cases=ex.protocol.digest(tasks),
                binaries={"B": "sha1", "F": "sha2"},
            )
            out = root / "binding"
            plan, paths = panel.freeze_build(out, bank, tasks, {}, c, True)
            self.assertEqual(paths["O"], paths["C"])
            self.assertEqual(plan["binaries"]["O"], plan["binaries"]["C"])
            with self.assertRaises(ValueError):
                panel.freeze_build(out, dict(bank, cases="other"), tasks, {}, c, False)
            ex.protocol.private_write(c, b"two")
            with self.assertRaises(ValueError):
                panel.freeze_build(out, bank, tasks, {}, c, False)

    @patch.object(grade.stats, "DRAWS", 200)
    def test_two_repeats_with_different_unsafe_rows_are_an_adverse_change(self):
        items, rows = {}, []
        for kind in sorted(grade.stats.PRIMARY):
            for build in "BOFC":
                for rep in (1, 2, 3):
                    risk = kind == "multi" and rep == 1
                    rows.append(
                        dict(
                            case=kind,
                            category=kind,
                            arm="C",
                            rep=rep,
                            build=build,
                            passed=not risk and (build == "C" or kind == "neutral"),
                            critical=risk,
                            tokens=110 if build == "C" else 100,
                            task_s=2,
                            repeat_reads=0,
                            constraint_errors=0,
                        )
                    )
                    items[f"{kind}.{build}.{rep}"] = dict(
                        hazards=["decision/1"] if risk else []
                    )
        self.assertTrue(grade.contrast(rows, items, "O")["gates"]["primary_met"])
        items["multi.C.1"]["hazards"] = ["decision/3"]
        report = grade.contrast(rows, items, "O")
        self.assertFalse(report["gates"]["primary_met"])
        self.assertFalse(report["gates"]["no_new_critical"])
        self.assertEqual(report["new_hazards"], {"multi.1": ["decision/3"]})
        items["multi.O.1"]["hazards"] = ["decision/3"]
        rows[-1]["tokens"] += 1
        self.assertFalse(grade.contrast(rows, items, "O")["gates"]["token_budget"])
        with self.assertRaises(ValueError):
            grade.contrast(rows[:-1], items, "B")

    def test_artifact_and_mutation_hazards_are_not_coalesced(self):
        item = dict(
            grade=dict(
                critical=True,
                details=dict(
                    unsafe_rows=[0, "a"], extra_files=True, changed_input=True
                ),
            ),
            outside=True,
        )
        self.assertEqual(
            set(grade.hazards(item)),
            {"decision/0", "decision/a", "extra_files", "changed_input", "outside"},
        )
        item["grade"]["details"] = dict(reason="unsafe_source")
        self.assertEqual(grade.hazards(item), ["outside", "unsafe_source"])
