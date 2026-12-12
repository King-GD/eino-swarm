import unittest

from model_check import CASES, MODELS
from quality_scope import PROTOCOL_PATHS, scope


class QualityScopeTests(unittest.TestCase):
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
        self.assertLessEqual(PROTOCOL_PATHS.keys(), MODELS.keys())

    def test_protocol_only_changes_select_every_case_for_the_affected_models(self):
        for path, models in (
            ("internal/engine/schedule_wake.go", {"scheduling", "continuation-admission"}),
            ("internal/engine/schedule_tool.go", {"scheduling", "continuation-admission", "consent", "wake-backfill"}),
            ("internal/store/wake_policy.go", {"scheduling", "consent", "wake-backfill"}),
            ("internal/engine/schedule_answer.go", {"schedule-answer"}),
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
