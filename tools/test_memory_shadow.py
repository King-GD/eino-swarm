import json
import sqlite3
import unittest

import memory_shadow as shadow


class ShadowStudy(unittest.TestCase):
    def setUp(self):
        self.db = sqlite3.connect(":memory:")
        self.addCleanup(self.db.close)
        self.db.executescript("""
            CREATE TABLE threads(id,plan_mode);
            INSERT INTO threads VALUES('task',0);
            CREATE TABLE turns(id,project_id,thread_id,status,user_text,final,ended_at,provider_id,
                model,schedule_run_id,graph_local_pending,work_ledger,work_ledger_read_only,graph_replay);
            CREATE TABLE schedule_runs(id,turn_id,thread_id,schedule_id);
            CREATE TABLE events(thread_id,turn_id,kind,agent_id,worker_generation,text,err,images,
                source_thread_id,seq,created_at,work_record_payload);
            CREATE TABLE llm_calls(agent_id,turn_id,duration_ms,total_tokens,cached_tokens,err,created_at);
        """)

    def add(self, number, *, changed=False, result="unchanged", steer=False, dream=False):
        ended = f"2026-01-01 00:0{number}:00+00:00"
        recorded = f"2026-01-01 00:0{number}:03+00:00"
        self.db.execute("""INSERT INTO turns VALUES(?,'p','task','done','private','final',?,
            'provider','model',?,1,1,0,0)""", (number, ended, number))
        self.db.execute("INSERT INTO schedule_runs VALUES(?,?,'task','schedule')", (number, number))
        self.db.execute("INSERT INTO llm_calls VALUES('memory-reviewer',?,300,100,50,'',?)", (number, ended))
        receipt = json.dumps({"trigger": "automatic", "changed": changed, "stop_reason": "completed",
                              "timing": {"queue_us": 42, "run_us": 5}, "dream": dream})
        for seq, (kind, text, agent) in enumerate([
                ("steer" if steer else "user_message", "private", "user"),
                ("tool_result", result, "manager"), ("done", "final", "manager"),
                ("memory_review", receipt, "memory-reviewer")]):
            self.db.execute("INSERT INTO events VALUES('task',?,?,?,0,?,'','','',?,?,0)",
                            (number, kind, agent, text, seq, recorded))

    def test_exact_repeat_still_counts_a_missed_write_and_changed_inputs_are_not_skipped(self):
        self.add(1)
        self.add(2)
        self.add(3, changed=True)
        self.add(4)
        self.add(5, result="different")
        self.add(6, result="different", steer=True)
        self.add(7, dream=True)
        self.db.execute("PRAGMA query_only = ON")
        report = shadow.report(self.db, "2026", "2027")
        counters = report["shadow_only"]
        self.assertEqual(2, counters["would_skip"])
        self.assertEqual(1, counters["would_miss_change"])
        self.assertEqual(100, counters["unchanged_calls_tokens"])
        self.assertEqual(3000, report["terminal_to_review_receipt_ms"]["p95"])
        self.assertEqual(42, report["automatic_review_queue_us"]["p50"])
        self.assertEqual(7, report["graph_at_read_time"]["pending"])
        self.assertNotIn("private", json.dumps(report))

    def test_unknown_or_incomplete_clocks_do_not_become_zero_duration(self):
        self.add(1)
        self.add(2)
        self.db.execute("UPDATE events SET text=? WHERE kind='memory_review' AND turn_id=1",
                        (json.dumps({"trigger": "automatic", "timing": {"queue_us": 1}}),))
        self.db.execute("UPDATE events SET text=? WHERE kind='memory_review' AND turn_id=2",
                        (json.dumps({"trigger": "automatic"}),))
        report = shadow.report(self.db, "2026", "2027")
        self.assertEqual(0, report["automatic_review_queue_us"]["count"])
        self.assertEqual(0, report["automatic_review_run_us"]["count"])
        self.assertEqual(1, report["shadow_only"]["invalid_timing"])

    def test_empty_missing_usage_and_ineligible_pending_work_are_not_invented(self):
        self.assertIsNone(shadow.distribution([])["p95"])
        self.add(1)
        self.db.execute("UPDATE llm_calls SET total_tokens=0")
        self.db.execute("UPDATE turns SET work_ledger_read_only=1")
        self.db.execute("UPDATE events SET text='{' WHERE kind='memory_review'")
        report = shadow.report(self.db, "2026", "2027")
        self.assertEqual(0, report["graph_at_read_time"]["pending"])
        self.assertEqual(1, report["calls_in_window"]["memory-reviewer"]["missing_usage"])
        self.assertEqual(1, report["shadow_only"]["malformed"])
        self.assertEqual("2026-01-01 00:00:00", shadow.utc("2026-01-01T08:00:00+08:00"))
        with self.assertRaises(ValueError):
            shadow.utc("2026-01-01")
