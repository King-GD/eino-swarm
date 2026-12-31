import io
from pathlib import Path
import re
import subprocess
import unittest
from unittest import mock

from model_check import CASES, MODELS, ROOT
from quality_scope import PROTOCOL_PATHS, audit_paths, main, scope


class QualityScopeTests(unittest.TestCase):
    def test_non_code_inputs_start_the_job_that_consumes_them(self):
        for path in ("internal/desktop/AppIcon.icns", "internal/desktop/appicon.png",
                     "internal/conversationdoc/fonts/ExportSans.ttf.gz", "internal/conversationdoc/fonts/OFL.txt",
                     "internal/slash/testdata/submit-commands.json", "internal/engine/testdata/fuzz/example/seed"):
            selected = scope({path})
            self.assertTrue(selected["go"] and selected["go_inputs"], path)
        for path in ("evals/tasks/example/task.json", "tools/native_macos_ax.m",
                     "tools/native_macos_prepare_login.swift", "tools/native_macos_recovery_writer_test.go.txt",
                     "tools/native_windows_batch.ps1", "tools/native_windows_case.ps1", "tools/native_windows_task.ps1"):
            selected = scope({path})
            self.assertTrue(selected["tools"] and selected["offline_inputs"], path)
        self.assertFalse(scope({"docs/TESTING.md"})["offline_inputs"])

    def test_tracked_repository_paths_all_map_to_checks(self):
        tracked = subprocess.check_output(["git", "ls-files", "--cached", "-z"], cwd=ROOT)
        with mock.patch("quality_scope.subprocess.check_output", return_value=tracked):
            report = audit_paths()
        self.assertEqual(report["paths_without_checks"], [])
        self.assertEqual(report["groups_without_source"], [])

    def test_audit_distinguishes_implementation_from_tests_specs_and_infrastructure(self):
        files = b"tools/model_check.py\0models/speech/SpeechEventDispatch.tla\0frontend/src/lib/speech-stream.test.ts\0"
        with mock.patch("quality_scope.subprocess.check_output", return_value=files):
            report = audit_paths()
            self.assertIn("speech-dispatch", report["groups_without_source"])
            self.assertEqual(report["paths"]["models/speech/SpeechEventDispatch.tla"]["groups"], ["speech-dispatch"])
        with mock.patch("quality_scope.subprocess.check_output", return_value=files + b"frontend/src/lib/speech-stream.ts\0"):
            self.assertNotIn("speech-dispatch", audit_paths()["groups_without_source"])

    def test_paths_without_checks_are_identified_and_fail_the_audit(self):
        files = b"new/module.asset\0docs/TESTING.md\0models/knowledge/HistoryReceipt.tla\0"
        with mock.patch("quality_scope.subprocess.check_output", return_value=files), \
             mock.patch.object(Path, "is_file", return_value=True):
            report = audit_paths()
        self.assertEqual(report["paths_without_checks"], ["new/module.asset"])
        # A complete model mapping cannot hide a file with no checks at all.
        report["groups_without_source"] = []
        with mock.patch("quality_scope.audit_paths", return_value=report), \
             mock.patch("sys.argv", ["quality_scope.py", "--audit-paths"]), \
             mock.patch("sys.stdout", new_callable=io.StringIO) as output, \
             mock.patch("sys.stderr", new_callable=io.StringIO) as diagnostic, \
             self.assertRaises(SystemExit) as failed:
            main()
        self.assertEqual(failed.exception.code, 1)
        self.assertIn("new/module.asset", output.getvalue())
        self.assertIn("new/module.asset", diagnostic.getvalue())

    def test_every_tracked_file_selects_a_check_or_model_group(self):
        report = audit_paths(tracked_only=True)
        self.assertEqual(report["paths_without_checks"], [])
        self.assertEqual(report["groups_without_source"], [])

    def test_windows_guest_drivers_start_the_publisher_harness_tests(self):
        # test_release_native.py renders and validates these drivers; no other
        # job exercises them.
        for path in ("tools/native_windows_batch.ps1", "tools/native_windows_case.ps1",
                     "tools/native_windows_task.ps1", "tools/native_windows_pool.py",
                     "tools/native_windows_bridge.m"):
            with self.subTest(path=path):
                self.assertTrue(scope({path})["release"])

    def test_quality_checks_the_inventory_even_if_no_other_job_was_selected(self):
        workflow = (ROOT / ".github/workflows/quality.yml").read_text()
        scope_job = workflow.split("\n  scope:\n", 1)[1].split("\n  go:\n", 1)[0]
        self.assertIn("tools/quality_scope.py --audit-paths", scope_job)

    def test_native_writer_can_compile_in_the_tools_job_without_a_preinstalled_go(self):
        # Each runner has its own PATH. The signed recovery test invokes
        # go test -c even though its entry point is a Python unittest.
        workflow = (ROOT / ".github/workflows/quality.yml").read_text()
        tools = workflow.split("\n  tools:\n", 1)[1].split("\n  quality:\n", 1)[0]
        setup = re.search(r"uses: actions/setup-go@[a-f0-9]{40}[^\n]*\n +with:\n +go-version: '[^']+'", workflow)
        self.assertIsNotNone(setup)
        for step in ("test_native*.py", "make docs-check"):
            self.assertIn(step, tools)
            self.assertIn(setup.group(), tools.split(step, 1)[0])

    def test_retry_check_enables_the_endpoint_required_by_its_browser_case(self):
        # With the wrong flag Playwright exits successfully after skipping
        # the only case selected by this step.
        workflow = (ROOT / ".github/workflows/quality.yml").read_text()
        step = workflow.split("- name: Desktop Retry and new pause\n", 1)[1].split("\n      - ", 1)[0]
        spec = (ROOT / "frontend/e2e/transcript-error-retry.spec.ts").read_text()
        gate = re.search(r'test\.skip\(process\.env\.(\w+) !== "1"', spec)
        self.assertIsNotNone(gate)
        self.assertIn(f"{gate[1]}: '1'", step)
        self.assertIn("transcript-error-retry.spec.ts", step)
        self.assertIn("PLAYWRIGHT_JSON_OUTPUT_FILE", step)
        self.assertIn('--reporter=list,json', step)

    def test_coverage_index_accounts_for_every_contract_and_model_group(self):
        contracts = (ROOT / "docs/CONTRACTS.md").read_text()
        index = (ROOT / "docs/FORMAL_COVERAGE.md").read_text()
        rows = re.findall(r"^\| (C-\d+) \| ([^|]+) \| [^|\n]+ \|$", index, re.M)
        self.assertCountEqual([contract for contract, _ in rows], re.findall(r"^## (C-\d+) ", contracts, re.M))
        for contract, groups in rows:
            self.assertNotIn("—", groups, contract)
            self.assertEqual(len(groups.split(", ")), len(set(groups.split(", "))), contract)
        self.assertEqual({name for _, groups in rows for name in groups.split(", ")}, set(MODELS))

    def test_realtime_authority_and_native_capture_have_live_coverage(self):
        cases = {c.name for c in CASES if c.model == "live-call"}
        self.assertIn("live-call-current", cases)
        self.assertIn("live-call-late-grant", cases)
        self.assertIn("live-call-barge", cases)
        for path in ("internal/provider/realtime.go", "internal/server/realtime.go",
                     "internal/remote/account_models.go", "internal/desktop/realtime_screen_darwin.m",
                     "frontend/src/lib/realtime-audio.ts", "frontend/src/components/app/realtime-panel.tsx",
                     "mobile/src/lib/gateway-realtime.ts", "mobile/src/lib/realtime-native.ts",
                     "mobile/android/app/src/main/java/com/lubyruffy/zwai/RealtimeAudio.java",
                     "mobile/ios/App/App/RealtimePlugin.swift", "mobile/ios/App/BroadcastExtension/SampleHandler.swift"):
            selected = scope({path})
            self.assertLessEqual(cases, set(selected["model_cases"].split()), path)

    def test_conversation_publication_checks_consent_and_the_browser_flow(self):
        cases = {c.name for c in CASES if c.model == "conversation-share"}
        self.assertIn("conversation-share-current", cases)
        for path in ("internal/conversationdoc/document.go", "internal/engine/conversation_export.go",
                     "internal/store/conversation_export.go", "internal/server/conversation_share.go",
                     "internal/desktop/conversation_file.go", "internal/remote/conversation_share.go",
                     "frontend/src/components/app/conversation-share.tsx", "frontend/src/lib/use-conversation-share.ts",
                     "frontend/src/lib/conversation-export.ts", "frontend/e2e/conversation-export.spec.ts"):
            selected = scope({path})
            self.assertTrue(selected["pc"], path)
            self.assertLessEqual(cases, set(selected["model_cases"].split()), path)
        workflow = (ROOT / ".github/workflows/quality.yml").read_text()
        self.assertIn("conversation-share-current", workflow)
        self.assertIn("./internal/conversationdoc ./internal/desktop", workflow)
        self.assertIn("Test(Conversation|PDF|SelectionBinds", workflow)
        self.assertIn("specs+=(conversation-export.spec.ts)", workflow)

    def test_backup_download_runs_the_browser_and_lifetime_checks(self):
        for path in ("internal/backup/create.go", "internal/server/backup.go",
                     "frontend/src/components/app/settings-backup.tsx", "frontend/e2e/backup.spec.ts"):
            checks = scope({path})
            self.assertTrue(checks["pc"], path)
            self.assertLessEqual({c.name for c in CASES if c.model == "backup-download"},
                                 set(checks["model_cases"].split()), path)
        workflow = (ROOT / ".github/workflows/quality.yml").read_text()
        self.assertIn("backup-download-current", workflow)
        self.assertIn("specs+=(backup.spec.ts)", workflow)

    def test_history_changes_run_the_opt_in_browser_fixture(self):
        for path in ("internal/history/query.go", "internal/store/history_receipt.go",
                     "internal/engine/history_read_guard.go", "frontend/e2e/project-history-fixture.ts"):
            checks = scope({path})
            self.assertTrue(checks["pc"], path)
            self.assertIn("history-admission-current", checks["model_cases"].split(), path)
        workflow = (ROOT / ".github/workflows/quality.yml").read_text()
        self.assertIn("history-admission-current", workflow)
        self.assertIn("ZWAI_E2E_PROJECT_HISTORY", workflow)
        self.assertIn("e2e/project-history.spec.ts", workflow)

    def test_docs_only_runs_project_checks_without_building_clients(self):
        result = scope({"docs/TESTING.md"})
        self.assertTrue(result["tools"])
        self.assertFalse(result["go"])
        self.assertFalse(result["pc"])
        self.assertFalse(result["phone"])
        self.assertEqual(result["model_cases"], "")

    def test_pairlink_checks_phone_and_startup_guard_models(self):
        result = scope({"internal/remote/startup.go", "mobile/src/lib/phone-turn.ts"})
        self.assertTrue(result["go"])
        self.assertTrue(result["phone"])
        self.assertFalse(result["pc"])
        models = {case.model for case in CASES if case.name in result["model_cases"].split()}
        self.assertLessEqual({"phone-watch-replay", "lifecycle", "human-continue-target"}, models)

    def test_main_flow_implementation_alone_selects_its_protocol_models(self):
        for path, required in (
            ("internal/engine/schedule_tick.go", {"schedule-fire-admission", "one-shot-busy-boundary"}),
            ("internal/store/schedule_fire.go", {"schedule-fire-admission", "one-shot-busy-boundary"}),
            ("internal/engine/backup.go", {"idle-work-admission", "backup"}),
            ("internal/engine/manager_iteration_pause.go", {"human-continue-target"}),
            ("frontend/src/store/app-retry.ts", {"client-turn-progress"}),
            ("mobile/src/lib/session.ts", {"client-turn-progress", "phone-watch-replay"}),
        ):
            with self.subTest(path=path):
                names = set(scope({path})["model_cases"].split())
                self.assertLessEqual(required, {case.model for case in CASES if case.name in names})

    def test_engine_admission_checks_cli_startup_and_its_critical_models(self):
        result = scope({"internal/store/turn_admission.go"})
        self.assertTrue(result["startup"])
        models = {case.model for case in CASES if case.name in result["model_cases"].split()}
        self.assertLessEqual({"continuation-admission", "plan-mode-admission"}, models)

    def test_split_admission_implementations_keep_their_checks(self):
        for path in ("internal/engine/turn_admission.go", "internal/store/goal_turn_admission.go"):
            with self.subTest(path=path):
                result = scope({path})
                self.assertTrue(result["startup"])
                self.assertTrue(any(name.startswith("continuation-admission-")
                                    for name in result["model_cases"].split()))

    def test_changed_spec_selects_its_cases_and_registry_validation(self):
        path = "models/stream/PhoneWatchReplay.tla"
        result = scope({path})
        self.assertTrue(result["tools"])
        self.assertEqual(set(result["model_cases"].split()),
                         {case.name for case in CASES if case.model == "phone-watch-replay"})

    def test_shared_spec_selects_all_variants(self):
        path = "models/generation/AskPublicationBoundary.tla"
        self.assertEqual(set(scope({path})["model_cases"].split()),
                         {case.name for case in CASES if case.model.startswith("ask-publication")})

    def test_manual_and_registry_only_checks_include_every_model(self):
        cases = {case.name for case in CASES}
        for result in (scope(set(), full=True), scope({"tools/model_check.py"})):
            self.assertEqual(set(result["model_cases"].split()), cases)

    def test_wired_model_keys_exist(self):
        self.assertEqual(set(PROTOCOL_PATHS), set(MODELS))

    def test_new_unregistered_module_cannot_skip_registry_validation(self):
        self.assertTrue(scope({"models/example/New.tla"})["tools"])

    def test_each_spec_or_config_alone_selects_every_variant(self):
        for spec in {model.spec for model in MODELS.values()}:
            expected = {case.name for case in CASES if MODELS[case.model].spec == spec}
            for path in (spec, spec.with_suffix(".cfg")):
                with self.subTest(path=path):
                    checks = scope({path.relative_to(ROOT).as_posix()})
                    self.assertTrue(checks["tools"])
                    self.assertEqual(set(checks["model_cases"].split()), expected)

    def test_shared_speech_implementations_select_all_playback_checks(self):
        for path in ("frontend/src/lib/speech-stream.ts", "mobile/src/lib/speech-transport.ts",
                     "mobile/src/lib/gateway-authority.ts", "internal/speech/stream.go"):
            selected = set(scope({path})["model_cases"].split())
            self.assertLessEqual({case.name for case in CASES if case.model in
                                  {"speech-playback", "speech-dispatch", "streaming-playback"}}, selected)

    def test_protocol_only_changes_select_every_case_for_the_affected_models(self):
        for path, models in (
            ("internal/store/history_receipt.go", {"history-admission", "history-receipt"}),
            ("internal/store/rewind.go", {"history-receipt", "keyword-repair"}),
            ("internal/remote/account_profile.go", {"profile-admission"}),
            ("internal/backup/local_indexes.go", {"keyword-repair"}),
            ("internal/engine/schedule_wake.go", {"scheduling", "continuation-admission"}),
            ("internal/engine/schedule_tool.go", {"scheduling", "continuation-admission", "consent", "wake-backfill"}),
            ("internal/store/wake_policy.go", {"scheduling", "consent", "wake-backfill"}),
            ("internal/engine/schedule_answer.go", {"schedule-answer", "scheduled-outcome"}),
            ("internal/engine/scheduled_result.go", {"scheduled-outcome"}),
            ("internal/engine/turn.go", {"scheduled-outcome"}),
            ("internal/store/schedule_fire.go", {"schedule-fire-admission", "scheduled-outcome"}),
            ("internal/store/scheduled_preamble.go", {"scheduled-outcome"}),
            ("internal/engine/schedule_report_loop.go", {"scheduled-report-loop"}),
            ("internal/engine/schedule_report_backlog.go", {"scheduled-report-loop", "scheduled-report-backlog"}),
            ("internal/engine/report_admission.go", {"scheduled-report-loop"}),
            ("internal/engine/manager_answer_buffer.go", {"scheduled-report-loop"}),
            ("internal/engine/ask_tool.go", {"ask-answer", "ask-batch", "ask-publication", "ask-publication-error",
                                            "ask-publication-external", "ask-publication-finish", "ask-publication-incomplete"}),
            ("internal/engine/restart_ask.go", {"ask-answer", "lifecycle"}),
            ("internal/engine/generation.go", {"generation-recovery", "worker-generation-receipts"}),
            ("worker_stream_recovery.go", {"worker-stream-recovery"}),
            ("internal/engine/worker_completion_wait.go", {"collection-admission", "goal-final-wait"}),
            ("internal/engine/worker_collection.go", {"collection-admission", "collection-view"}),
            ("settlement.go", {"collection-admission", "goal-final-wait"}),
            ("mobile/src/lib/mock-worker-collection.ts", {"collection-view"}),
            ("internal/provider/route_recovery.go", {"route"}),
            ("internal/provider/responses_recovery.go", {"gateway-responses", "route"}),
            ("internal/engine/rewind.go", {"stream", "rewind-parked", "rewind-projection"}),
            ("frontend/src/lib/rewind-turns.ts", {"rewind-projection"}),
            ("internal/store/task_panel_publish.go", {"task-panel", "panel-ownership"}),
            ("mobile/src/lib/remote-task-panels.ts", {"mobile-panel", "panel-close-delivery"}),
        ):
            with self.subTest(path=path):
                selected = set(scope({path})["model_cases"].split())
                self.assertLessEqual({case.name for case in CASES if case.model in models}, selected)
                self.assertLess(len(selected), len(CASES))

    def test_shared_case_registry_and_selector_changes_include_every_model(self):
        for paths in ({"tools/model_check_provider_admission.py"}, {"tools/quality_scope.py"},
                      {"tools/model_check.py", "models/stream/PhoneWatchReplay.tla"}):
            with self.subTest(paths=paths):
                self.assertEqual(set(scope(paths)["model_cases"].split()), {case.name for case in CASES})

    def test_release_triggers_publisher_tests(self):
        result = scope({"internal/release/publish.go"})
        self.assertTrue(result["release"])
        self.assertTrue(result["go"])
