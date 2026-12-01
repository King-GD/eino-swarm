import json
import sqlite3
import tempfile
import unittest
from pathlib import Path
from zoneinfo import ZoneInfo

import skill_quality_audit as audit


class SkillQualityAuditTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.data = Path(self.tmp.name)
        self.database = self.data / "zwai.db"
        self.conn = sqlite3.connect(self.database)
        self.addCleanup(self.conn.close)
        self.conn.executescript("""
            CREATE TABLE projects(id TEXT, memory_enabled INTEGER);
            CREATE TABLE turns(id TEXT,thread_id TEXT,project_id TEXT,status TEXT);
            CREATE TABLE events(id INTEGER PRIMARY KEY,thread_id TEXT,turn_id TEXT,seq INTEGER,
                                created_at TEXT,text TEXT,err TEXT,kind TEXT,agent_id TEXT,
                                worker_generation INTEGER,tool_receipt_scope TEXT,tool_call_id TEXT,
                                source_thread_id TEXT,source_turn_id TEXT);
            CREATE TABLE llm_calls(thread_id TEXT,turn_id TEXT,created_at TEXT,total_tokens INTEGER,
                                   err TEXT,agent_id TEXT);
            INSERT INTO projects VALUES('pj_local',1);
            INSERT INTO turns VALUES('t1','th1','pj_local','done'),('t2','th2','','done'),
                                    ('t3','th3',NULL,'done'),('t4','th4','pj_local','error');
        """)
        self.window = audit.Window(audit.timestamp("2026-11-01T00:00:00+08:00"),
                                   audit.timestamp("2026-12-01T00:00:00+08:00"),
                                   ZoneInfo("Asia/Shanghai"))

    def insert_review(self, number, payload, thread=1, at="2026-11-01 05:00:00+00:00", err=""):
        self.conn.execute("""
            INSERT INTO events(id,thread_id,turn_id,seq,created_at,text,err,kind)
            VALUES(?,?,?,?,?,?,?,'memory_review')
        """, (number, f"th{thread}", f"t{thread}", number, at, json.dumps(payload), err))

    def run_audit(self, labels=None, sample_size=0):
        self.conn.commit()
        before = self.database.read_bytes()
        report = audit.audit(self.data, self.window, 1, 90, labels or {}, sample_size)
        self.assertEqual(before, self.database.read_bytes())
        return report

    def test_counts_receipts_on_their_month_and_preserves_unknown_provenance(self):
        patch = {"target": "skill_manage", "action": "patch", "text": "raw secret transcript"}
        merge = {"target": "skill_manage", "action": "merge"}
        self.insert_review(1, {"changed": True, "skills": [patch], "changes": [patch]},
                           at="2026-10-31 16:00:00+00:00")
        self.insert_review(2, {"changed": True, "changes": [merge], "trigger": "manual"}, thread=2)
        self.insert_review(3, {"changed": False}, thread=3)
        self.insert_review(4, {}, thread=4, err="failed")
        self.insert_review(5, {"changed": False}, at="2026-11-30 16:00:00+00:00")
        self.insert_review(6, "corrupt")
        self.conn.executemany("INSERT INTO llm_calls VALUES (?,?,?,?,?,?)", (
            ("th1", "t1", "2026-11-01 01:00:00+00:00", 408, "", "memory-reviewer"),
            ("th2", "t2", "2026-11-01 01:00:00+00:00", 0, "cancelled", "memory-reviewer"),
            ("th2", "t2", "2026-11-01 01:00:00+00:00", 23, "", "manager"),
        ))
        report = self.run_audit(sample_size=1)
        history = report["history"]
        totals = history["monthly_totals"]["2026-11"]
        self.assertEqual(totals["receipts"], 5)
        self.assertEqual(totals["skill_patch"], 1)
        self.assertEqual(totals["skill_merge"], 1)
        self.assertEqual(totals["clean_no_write_receipts"], 1)
        self.assertEqual(totals["review_source_manual"], 1)
        self.assertEqual(totals["unreadable_receipts"], 1)
        self.assertEqual(totals["error_receipts"], 1)
        self.assertEqual(totals["known_reviewer_tokens"], 408)
        self.assertEqual(totals["recorded_reviewer_calls_usage_unknown"], 1)
        self.assertEqual({row["catalog"] for row in history["monthly_by_catalog"]},
                         {"project/pj_local", "library", "unknown"})
        self.assertEqual(history["shadow_cadence"]["eligible_receipts"], 2)
        self.assertFalse(history["task_skill_reads"]["observation_available"])
        self.assertEqual(history["label_template_by_observed_outcome"]["no_write"][0]["receipt_id"], 3)
        self.assertNotIn("raw secret transcript", json.dumps(report))

    def test_cadence_labels_separate_missed_skill_and_note_operations_from_slot_savings(self):
        for number in range(1, 5):
            self.insert_review(number, {"changed": number % 2 == 0})
        labels = {
            1: {"signal": "none", "valuable_skill_operations": 1, "valuable_note_operations": 2},
            2: {"signal": "explicit_correction", "valuable_skill_operations": 1},
            3: {"signal": "unknown", "valuable_skill_operations": 3},
        }
        samples = self.run_audit(sample_size=5)["history"]["label_template_by_observed_outcome"]
        for sample in samples["writes"] + samples["no_write"]:
            number = sample["receipt_id"]
            if number in labels:
                labels[number] = {**sample, **labels[number]}
        shadow = self.run_audit(labels)["history"]["shadow_cadence"]
        counts = shadow["labelled_only"]
        self.assertEqual(shadow["unlabelled_receipts"], 1)
        self.assertEqual(counts["would_skip_labelled_review_slots"], 1)
        self.assertEqual(counts["would_keep_labelled_review_slots"], 1)
        self.assertEqual(counts["would_miss_labelled_valuable_skill_operations"], 1)
        self.assertEqual(counts["would_miss_labelled_valuable_note_operations"], 2)
        self.assertEqual(counts["unknown_pre_review_signal"], 1)
        self.assertIsNone(shadow["actual_model_calls_saved"])
        with self.assertRaisesRegex(ValueError, "does not refer to an eligible receipt"):
            self.run_audit({10: {}})
        with self.assertRaisesRegex(ValueError, "does not match the frozen receipt identity"):
            self.run_audit({1: {**labels[1], "seq": 100}})

        label_file = self.data / "labels.json"
        label_file.write_text(json.dumps([{"receipt_id": 1, **labels[1]}]))
        self.assertEqual(audit.read_labels(label_file)[1]["signal"], "none")
        label_file.write_text('[{"receipt_id": 1, "signal": []}]')
        with self.assertRaisesRegex(ValueError, "unknown shadow policy signal"):
            audit.read_labels(label_file)

    def test_catalogs_use_actual_files_and_sorted_prefix_with_mixed_or_unknown_usage(self):
        directory = self.data / "projects/pj_local/memory/skills"
        for name in ["a-task", "z-task", "Invalid", "b-task"]:
            path = directory / name
            path.mkdir(parents=True)
            (path / "SKILL.md").write_bytes(b'---\r\ndescription: "Task: \\"yes\\""\r\n---\r\n\r\nRequire proof.\n')
        (directory / "a-task/usage.json").write_text('{"views": 3, "last_viewed_at": "2026-11-06T00:00:00Z"}')
        (directory / "b-task/usage.json").write_text('{"views": true}')
        stats = self.run_audit()["live_catalog"]["totals"]
        self.assertEqual(stats["skills"], 3)
        self.assertEqual(stats["index_chars"], len('- a-task — Task: "yes"\n'))
        self.assertEqual(stats["body_chars"], 3 * len("Require proof."))
        self.assertEqual(stats["index_omitted"], 2)
        self.assertEqual(stats["usage_mixed_legacy"], 1)
        self.assertEqual(stats["usage_unreadable"], 1)
        self.assertEqual(stats["no_recorded_views"], 1)

    def test_task_reads_deduplicate_worker_replay_and_keep_revision_provenance(self):
        self.conn.execute("ALTER TABLE events ADD COLUMN skill_read TEXT")
        original = {"catalog": "pj_actual", "name": "daily-procedure", "revision": "f" * 64}
        revised = {**original, "revision": "a" * 64}
        failed = {**original, "revision": "invented"}
        self.conn.execute("""
            INSERT INTO events(id,thread_id,turn_id,seq,kind,agent_id,worker_generation,tool_receipt_scope,tool_call_id,text)
            VALUES(1,'th1','t1',1,'tool_call','manager',0,'','side','skill_view({"name":"daily-procedure"})')
        """)
        values = (
            (1, "t1", "manager", 0, "", "side", original, "", ""),
            (2, "t1", "manager", 0, "", "side", original, "", ""),
            (3, "t2", "manager", 0, "", "side", revised, "", ""),
            (4, "t1", "worker", 2, "exec", "call", original, "", ""),
            (5, "t2", "worker", 2, "exec", "call", original, "", ""),
            (6, "t2", "worker", 3, "exec2", "call", revised, "", ""),
            (7, "t2", "worker", 3, "exec2", "call", original, "", ""),
            (8, "t2", "worker", 2, "exec", "call2", original, "copied", ""),
            (9, "t2", "worker", 2, "exec", "call3", failed, "", ""),
            (10, "t2", "worker", 2, "exec", "call4", original, "", "refused"),
            (11, "t1", "worker", 2, "exec", "call5", original, "", ""),
            (12, "t2", "worker", 2, "exec", "call5", original, "", ""),
        )
        for ident, turn, agent, gen, scope, call, read, imported, err in values:
            self.conn.execute("""
                INSERT INTO events(id,thread_id,turn_id,seq,created_at,kind,agent_id,worker_generation,
                                   tool_receipt_scope,tool_call_id,skill_read,source_thread_id,err)
                VALUES(?,'th1',?,?,'2026-11-03T00:00:00Z','tool_result',?,?,?,?,?,?,?)
            """, (ident + 1, turn, ident + 1, agent, gen, scope, call, json.dumps(read), imported, err))
        self.conn.execute("UPDATE events SET created_at='2026-10-30T00:00:00Z' WHERE id=12")
        usage = self.run_audit()["history"]["task_skill_reads"]
        self.assertTrue(usage["observation_available"])
        self.assertEqual(usage["first_retained_receipt_at"], "2026-10-30T00:00:00+00:00")
        self.assertEqual(usage["invalid_rows_in_window"], 1)
        self.assertEqual(usage["conflicting_identities"], 1)
        self.assertEqual(usage["monthly_by_catalog"], [
            {"month": "2026-11", "catalog": "project/pj_actual", "distinct_skill_revisions": 2,
             "manager_reads": 2, "worker_reads": 1, "reads_with_paired_call": 1, "reads_without_paired_call": 2},
        ])


if __name__ == "__main__":
    unittest.main()
