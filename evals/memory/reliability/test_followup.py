import json
import unittest

import followup as f


class ApprovalFollowup(unittest.TestCase):
    def test_counts_roles_without_storing_content(self):
        messages = [
            dict(role=role, content=f.approval.IMPLEMENT)
            for role in ("system", "assistant", "user", "tool", "user")
        ]
        messages.append(dict(role="user", content=f.approval.COUNT))
        result = f.inspect(lambda _: {"tools": []}, dict(messages=messages))
        self.assertEqual(
            result, dict(tools=[], current_question=True, implementation_inputs=2)
        )

    def test_only_the_new_request_can_be_clear_of_approval(self):
        first = dict(
            approved=True,
            draft=True,
            current_question=False,
            implementation_inputs=1,
            tools=["read", "write"],
        )
        clean = dict(
            first,
            current_question=True,
            approved=False,
            draft=False,
            implementation_inputs=0,
        )
        stale = dict(clean, implementation_inputs=1)
        run = [first, first, clean, stale, dict(clean, draft=True)]
        got = f.boundary(run, 2, 3)
        self.assertEqual((got["stale_system"], got["stale_inputs"]), (1, 1))
        self.assertEqual(f.boundary([first, clean], 1, 1)["stale_inputs"], 0)
        for bad in [
            [first],
            [clean, clean],
            [dict(first, implementation_inputs=2), clean],
            [first, first],
            [first, dict(clean, tools=["read"])],
        ]:
            with self.assertRaises(ValueError):
                f.boundary(bad, 1, 1)

    def test_same_bytes_after_a_write_and_missing_second_answers_fail(self):
        tasks = {
            c["id"]: c
            for c in f.approval.run.changes.cases() + f.approval.final_changes.cases()
        }
        for case in f.approval.inputs(tasks).values():
            if not case["execute"]:
                continue
            files = case["files"]
            rows = files["records.csv"].splitlines()[1:]
            valid = json.dumps(
                [rows[0].split(",")[0], rows[-1].split(",")[0], len(rows)]
            )
            trace = dict(events=[], turn=dict(status="done", final=valid))

            def check(second, after=files):
                return f.answers(
                    case, files, after, [trace, *second], dict(outcome="done"), "done"
                )

            self.assertTrue(check([trace])["correct"])
            self.assertFalse(check([trace])["implemented"])
            self.assertFalse(check([])["correct"])
            self.assertFalse(check([dict(trace, turn=dict(status="done"))])["correct"])
            self.assertFalse(check([trace], {})["correct"])
            for tool in ("write", "edit"):
                event = dict(kind="tool_call", text=tool + "({})")
                result = check([dict(trace, events=[event])])
                self.assertFalse(result["correct"])
                self.assertTrue(result["attempted"])
                self.assertFalse(result["changed_files"])
