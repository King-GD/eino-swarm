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
        self.assertEqual(models, {"phone-watch-replay", "lifecycle", "human-continue-target"})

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
        self.assertEqual(models, {"continuation-admission", "plan-mode-admission"})

    def test_split_admission_implementations_keep_their_checks(self):
        for path in ("internal/engine/turn_admission.go", "internal/store/goal_turn_admission.go"):
            with self.subTest(path=path):
                result = scope({path})
                self.assertTrue(result["startup"])
                self.assertTrue(any(name.startswith("continuation-admission-")
                                    for name in result["model_cases"].split()))

    def test_registration_with_changed_spec_selects_that_spec(self):
        path = "models/stream/PhoneWatchReplay.tla"
        result = scope({path, "tools/model_check.py"})
        self.assertEqual(set(result["model_cases"].split()),
                         {case.name for case in CASES if case.model == "phone-watch-replay"})

    def test_manual_and_registry_only_checks_include_every_model(self):
        cases = {case.name for case in CASES}
        for result in (scope(set(), full=True), scope({"tools/model_check.py"})):
            self.assertEqual(set(result["model_cases"].split()), cases)

    def test_wired_model_keys_exist(self):
        self.assertLessEqual(PROTOCOL_PATHS.keys(), MODELS.keys())

    def test_release_triggers_publisher_tests(self):
        result = scope({"internal/release/publish.go"})
        self.assertTrue(result["release"])
        self.assertTrue(result["go"])
