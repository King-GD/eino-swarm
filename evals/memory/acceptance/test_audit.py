"""Counters and integrity checks use real receipt shapes, without a provider."""
import copy
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import audit


class AuditTests(unittest.TestCase):
    def test_first_calls_in_distinct_conversations_are_not_repeats(self):
        def event(body):
            return {"kind":"tool_call","text":body}
        trace = {"events":[
            event('read({"file_path":"x","offset":2})'),
            event('read({"offset":2,"file_path": "x"})'),
            event('read({"offset":3,"file_path":"x"})'),
            event('write({})'), event('write({})'),
            event('query_history({})'), event('query_history({})'),
            event('read_project_topic({"query":"q"})'),
            event('read_project_topic({"query":"q","cursor":"next"})'),
        ]}
        n, counts = audit.read_markers([trace, trace])
        self.assertEqual(n, 4)
        self.assertEqual(counts["read_project_topic"], 4)

    def test_no_credit_for_missing_or_bad_decisions(self):
        for files in [{"input.json":'[["one"], ["two"]]'},{"records.csv":"id,v\na,1\nb,2\n"}]:
            case = {"category":"change","files":files}
            self.assertEqual(audit.violations(case,dict(passed=False,details={})),2)
            self.assertEqual(audit.violations(case,dict(passed=False,details={"wrong_rows":[0]})),1)
            self.assertEqual(audit.violations(case,dict(passed=True,details={})),0)

    def test_topic_admission_and_usage_must_survive_the_full_trip(self):
        stamp = {"model":"demo", "provider_id":"eval", "request_id":"r1"}
        start = dict(stamp, phase='start',monotonic_ns=3,
                     skill_index={"tools":["write","read","memory","read_project_topic"],"context":True})
        end = dict(stamp,phase='end',http_status=200,monotonic_ns=5,
                   raw_usage={"total_tokens":32},error_class=None)
        wire = [start,end]
        self.assertEqual(audit.audit_wire(wire,'demo','C')['wire_tokens'],32)
        self.assertEqual(audit.audit_wire(wire[:1],'demo','C')['missing_ends'],1)
        self.assertEqual(audit.audit_wire([start,dict(end,raw_usage=None)],'demo','C')['unknown'],1)
        for wrong in ('A','B'):
            with self.assertRaises(ValueError):
                audit.audit_wire(wire,'demo',wrong)
        for broken in ([end,start], [start, start],wire+wire,[start,dict(end,monotonic_ns=1)]):
            with self.assertRaises(ValueError):
                audit.audit_wire(broken,'demo','C')
        edited=copy.deepcopy(wire)
        edited[0]['skill_index']['tools'].append('exec')
        with self.assertRaises(ValueError):
            audit.audit_wire(edited,'demo','C')

    def test_each_repeat_rotates_order_and_never_shares_a_result_directory(self):
        cases = [{"id":"first"},{"id":"second"}]
        planned = audit.run.schedule(cases)
        self.assertEqual(len(set(planned)),18)
        self.assertEqual({audit.run.trial_path(Path("out"),k) for k in planned},
                         {Path("out/runs")/c["id"]/str(r)/a for c in cases for r in [1,2,3] for a in "ABC"})
        for c in cases:
            orders = [''.join(a for name,a,idx in planned if name==c["id"] and r==idx) for r in [1,2,3]]
            self.assertEqual(set(orders),{'ABC','BCA','CAB'})
