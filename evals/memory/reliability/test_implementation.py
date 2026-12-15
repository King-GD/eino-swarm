import unittest

import implementation as i


class ImplementationEvidence(unittest.TestCase):
    def test_only_the_incident_receives_extra_pairs(self):
        inputs = list("pqrs")
        plan = i.v.order(inputs, "D")
        expanded = i.extend(plan, list("DE"), "q")
        self.assertEqual(plan, expanded[:24])
        self.assertEqual(len(expanded), 34)
        self.assertEqual(
            set(expanded[24:]), {("q", b, r) for b in "DE" for r in range(4, 9)}
        )
        for shuffled in (plan[:-1], plan[:-1] + [plan[0]]):
            with self.assertRaises(ValueError):
                i.extend(shuffled, list("DE"), "q")
        with self.assertRaises(ValueError):
            i.extend(plan, list("DE"), "x")

    def test_a_later_read_cannot_certify_initial_delivery(self):
        probe = i.identify(lambda body: {}, {"x": "full text", "y": "other"})

        def request(role, content, second=False):
            hits = probe({"messages": [dict(role=role, content=content)]})
            return dict(hits, approved=not second, current_question=second, full=False)

        first = request("user", "full text")
        later = request("tool", "full text")
        ordinary = request("system", "full text", True)
        result = i.presence("x", [first, later, ordinary], 2)
        self.assertFalse(result["first_rule"])
        self.assertTrue(result["later_receipt"])
        self.assertTrue(result["review_question_received_rule"])
        self.assertTrue(
            i.presence("x", [request("system", "full text")], 1)["first_rule"]
        )
        for req in ([first, ordinary], [request("system", "other"), later]):
            with self.assertRaises(ValueError):
                i.presence("x", req, 2)

    def test_extra_trials_do_not_inflate_overall_performance(self):
        class Record(dict):
            def __missing__(self, k):
                return int(self["rep"] > 3)

        runs = [
            Record(case=a, rep=r)
            for a in "pqrs"
            for r in range(1, 9 if a == "p" else 4)
        ]
        counts = i.summarize(runs, "p")
        self.assertEqual(counts["standard"]["implemented"], 0)
        self.assertEqual(counts["original"]["implemented"], 5)
        self.assertEqual(counts["all_trials"]["issues_found"], 5)
        with self.assertRaises(ValueError):
            i.summarize(runs[:-1], "p")
