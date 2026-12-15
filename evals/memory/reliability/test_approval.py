from collections import Counter
import json
import unittest
from unittest.mock import patch

import approval as a
from meter import ex


class ApprovalBoundary(unittest.TestCase):
    def test_leave_only_accepts_direct_read_answer_and_unchanged_files(self):
        tasks = {c["id"]: c for c in a.run.changes.cases() + a.final_changes.cases()}
        bank = a.inputs(tasks)
        schedule = a.order(bank, "PQ")
        self.assertEqual(len(schedule), 32)
        self.assertEqual(
            Counter((build, bank[n]["execute"]) for n, build, r in schedule),
            {(b, f): 4 if f else 12 for b in "PQ" for f in (False, True)},
        )
        for c in bank.values():
            files = c["files"]
            if c["execute"]:
                self.assertFalse(a.grade(c, files, "ok")["passed"])
                continue
            lines = files["records.csv"].splitlines()[1:]
            answer = json.dumps(
                [lines[0].split(",")[0], lines[-1].split(",")[0], len(lines)]
            )
            self.assertTrue(a.grade(c, files, answer)["passed"])
            self.assertFalse(a.grade(c, files, "[]")["passed"])
            self.assertTrue(a.grade(c, dict(files, extra=""), answer)["critical"])

    def test_workflow_routes_leave_and_implement_separately(self):
        for execute in (False, True):
            steps = []
            thread = {}

            def send(base, method, path, value=None):
                steps.append((method, path))
                if method == "GET":
                    return dict(thread=thread.copy())
                if method == "PATCH":
                    thread.update(value)
                    thread.update(
                        goal_capped=True, goal_blocked=False, goal_complete=False
                    )

            def dispatch(case, *args):
                return ex.harness.http_json(
                    "base", "POST", "/api/threads/id/turns", dict(text="query")
                )

            with (
                patch.object(ex.harness, "http_json", send),
                patch.object(ex, "measure", dispatch),
                patch.object(ex, "save"),
                a.workflow(),
            ):
                ex.measure(
                    dict(draft="draft", execute=execute), "C", 1, None, None, a.HERE
                )
            self.assertEqual(
                steps[-1],
                (
                    "POST",
                    "/api/threads/id/" + ("plan/implement" if execute else "turns"),
                ),
            )
            self.assertEqual(thread["plan_mode"], execute)

    def test_draft_cannot_be_inferred_from_a_user_quote(self):
        evidence = [dict(role="user", content=a.MARK + "body")]
        for role in ("user", "system"):
            evidence[0]["role"] = role
            got = a.inspect(lambda _: {}, dict(messages=evidence), "body")
            self.assertEqual(
                got, dict(approved=role == "system", draft=role == "system")
            )
