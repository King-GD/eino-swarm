"""Tests for tools/model_check.py.

The case table is the acceptance record of the protocol models: if a case
named an invariant or switch its module no longer declares, TLC would fail on
the config and the record would silently stop meaning anything. The TLC run
itself is exercised only when tla2tools.jar and Java are already present; it
never downloads.
"""

from __future__ import annotations

import os
import re
import shutil
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))

import model_check as mc  # noqa: E402


def declared_constants(model: mc.Model) -> set[str]:
    block = re.search(r"^CONSTANTS?\b([^\n]*(?:\n[ \t]+[^\n]*)*)", model.spec.read_text(), re.M).group(1)
    return set(re.findall(r"\b\w+\b", re.sub(r"\\\*[^\n]*", "", block)))


def defined_operators(model: mc.Model) -> set[str]:
    return set(re.findall(r"^(\w+)(?:\(.*?\))? ==", model.spec.read_text(), re.M))


def cases_of(model: mc.Model) -> list[mc.Case]:
    return [c for c in mc.CASES if c.model == model.name]


def family_cases(model: mc.Model) -> list[mc.Case]:
    return [c for c in mc.CASES if mc.MODELS[c.model].spec == model.spec]


class CaseTable(unittest.TestCase):
    def test_every_module_is_in_the_acceptance_registry(self):
        self.assertEqual(set((mc.ROOT / "models").rglob("*.tla")),
                         {model.spec for model in mc.MODELS.values()})

    def test_main_flow_composition_models_remain_in_the_full_suite(self):
        for name, filename in (
            ("schedule-fire-admission", "ScheduleFireAdmission.tla"),
            ("one-shot-busy-boundary", "OneShotBusyBoundary.tla"),
            ("human-continue-target", "HumanContinueTarget.tla"),
            ("idle-work-admission", "IdleWorkAdmission.tla"),
            ("client-turn-progress", "ClientTurnProgress.tla"),
        ):
            with self.subTest(model=name):
                self.assertEqual(mc.MODELS[name].spec.name, filename)

    def test_schedule_failure_models_remain_in_the_full_suite(self):
        for name, filename in (("schedule-report-final", "ScheduleReportFinal.tla"),
                               ("scheduled-check-correction", "ScheduledCheckCorrection.tla"),
                               ("scheduled-outcome", "ScheduledCheckOutcome.tla")):
            with self.subTest(model=name):
                self.assertEqual(mc.MODELS[name].spec.name, filename)

    def test_schedule_report_model_remains_in_the_full_suite(self):
        self.assertEqual(mc.MODELS["schedule-report-final"].spec.name, "ScheduleReportFinal.tla")

    def test_gateway_protocol_models_remain_in_the_full_suite(self):
        for name, filename in (("gateway-responses", "GatewayResponses.tla"),
                               ("gateway-completion", "GatewayCompletion.tla"),
                               ("dial-recovery", "DialRecovery.tla"),
                               ("chat-heartbeats", "ChatHeartbeat.tla"),
                               ("responses-transport", "ResponsesTransport.tla")):
            with self.subTest(model=name):
                self.assertEqual(mc.MODELS[name].spec.name, filename)

    def test_direct_responses_history_remains_in_the_full_suite(self):
        model = mc.MODELS["direct-responses-history"]
        self.assertEqual(model.spec.name, "DirectResponsesHistory.tla")
        cases = {c.name: c.expected() for c in cases_of(model)}
        self.assertEqual(cases["direct-responses-history-output-text"], "RequestsUseInputTypes")
        self.assertEqual(cases["direct-responses-history-dropped-reply"], "HistoryPreserved")

    def test_worker_generation_receipts_remain_in_the_full_suite(self):
        model = mc.MODELS["worker-generation-receipts"]
        self.assertEqual(model.spec.name, "WorkerGenerationReceipts.tla")

    def test_conversation_admission_and_replay_remain_in_the_full_suite(self):
        for name, filename in (("rewrite-admission", "RewriteAdmission.tla"),
                               ("rewind-projection", "RewindProjection.tla"),
                               ("rewind-parked", "RewindParkedOwnership.tla"),
                               ("phone-watch-replay", "PhoneWatchReplay.tla"),
                               ("queued-turn-admission", "QueuedTurnAdmission.tla"),
                               ("ask-answer", "AskAnswerAdmission.tla"),
                               ("ask-batch", "AskBatchAdmission.tla"),
                               ("continue-pause", "ContinuePauseAdmission.tla"),
                               ("plan-mode-admission", "PlanModeAdmission.tla")):
            with self.subTest(model=name):
                self.assertEqual(mc.MODELS[name].spec.name, filename)

    def test_graph_protocol_models_remain_in_the_full_suite(self):
        # Case coverage within a module cannot detect deletion of that module
        # and all its cases together.
        for name, filename in (("graph-store", "GraphStore.tla"),
                               ("graph-picture", "GraphPicture.tla"),
                               ("graph-record", "GraphRecord.tla"),
                               ("graph-revision", "GraphRevision.tla"),
                               ("graph-delivery", "GraphDelivery.tla"),
                               ("graph-replay", "GraphReplay.tla")):
            with self.subTest(model=name):
                self.assertIn(name, mc.MODELS)
                self.assertEqual(mc.MODELS[name].spec.name, filename)

    def test_panel_protocol_models_remain_in_the_full_suite(self):
        # Removing a whole family would evade checks which only iterate MODELS.
        for name, filename in (("panel-instance", "PanelInstance.tla"),
                               ("panel-close-ordering", "PanelCloseOrdering.tla"),
                               ("panel-close-delivery", "PanelCloseDelivery.tla")):
            with self.subTest(model=name):
                self.assertIn(name, mc.MODELS)
                self.assertEqual(mc.MODELS[name].spec.name, filename)

    def test_every_case_belongs_to_a_model(self):
        self.assertLessEqual({c.model for c in mc.CASES}, set(mc.MODELS))
        for model in mc.MODELS.values():
            self.assertTrue(cases_of(model), model.name)
            for variant in mc.MODELS.values():
                if variant.spec == model.spec:
                    self.assertEqual(variant.switches, model.switches, variant.name)
                    self.assertEqual(variant.safety, model.safety, variant.name)
                    self.assertEqual(variant.properties, model.properties, variant.name)
        self.assertLessEqual(set(mc.SEEDED_GUARD_OBLIGATIONS), {m.spec for m in mc.MODELS.values()})

    def test_every_switch_and_invariant_exists_in_the_model(self):
        for model in mc.MODELS.values():
            self.assertEqual(declared_constants(model),
                             set(model.switches) | {name for name, _ in model.constants}, model.name)
            ops = defined_operators(model)
            self.assertLessEqual(set(model.properties), ops, model.name)
            for case in cases_of(model):
                for inv in case.invariants():
                    self.assertIn(inv, ops, case.name)
                self.assertLessEqual(case.switches, set(model.switches), case.name)
            obligations = mc.SEEDED_GUARD_OBLIGATIONS.get(model.spec)
            if obligations is not None:
                self.assertEqual(set(obligations), set(model.switches), model.name)
                for targets in obligations.values():
                    self.assertTrue(targets, model.name)
                    self.assertLessEqual(set(targets), set(model.safety) - {"TypeOK"}, model.name)

    def test_every_switch_is_shown_to_break_an_invariant(self):
        # A switch no case turns on is an untested claim about the protocol.
        for model in mc.MODELS.values():
            exercised = set().union(*(c.switches for c in family_cases(model) if c.violates))
            self.assertEqual(exercised, set(model.switches), model.name)
            for guard, targets in mc.SEEDED_GUARD_OBLIGATIONS.get(model.spec, {}).items():
                for target in targets:
                    self.assertTrue(any(guard in c.switches and c.violates == target
                                        for c in family_cases(model)), (model.name, guard, target))

    def test_every_safety_invariant_is_shown_to_catch_something(self):
        for model in mc.MODELS.values():
            caught = {c.violates for c in family_cases(model) if c.violates}
            obligations = mc.SEEDED_GUARD_OBLIGATIONS.get(model.spec)
            required = (set().union(*map(set, obligations.values())) if obligations is not None
                        else set(model.safety) - {"TypeOK"})
            self.assertEqual(caught, required, model.name)

    def test_the_current_design_is_checked_against_every_safety_invariant(self):
        for model in mc.MODELS.values():
            current = [c for c in cases_of(model) if not c.switches and not c.witness]
            self.assertEqual(len(current), 1, model.name)
            self.assertIsNone(current[0].expected())
            self.assertEqual(current[0].invariants(), model.safety)

    def test_every_witness_is_checked_alone_on_the_current_design(self):
        for model in mc.MODELS.values():
            self.assertTrue([c for c in cases_of(model) if c.witness], model.name)
            witnesses = [c for c in family_cases(model) if c.witness]
            defined = {op for op in defined_operators(model) if op.startswith("Never")}
            self.assertEqual({c.witness for c in witnesses}, defined, model.name)
            for c in witnesses:
                self.assertFalse(c.switches, c.name)
                self.assertEqual(c.invariants(), (c.witness,))

    # A historical case is only checkable against code someone can still
    # check out: a published commit or release tag.
    def test_case_names_are_unique_and_historical_cases_name_their_source(self):
        names = [c.name for c in mc.CASES]
        self.assertEqual(len(names), len(set(names)))
        for c in mc.CASES:
            if c.source.startswith("historical"):
                self.assertRegex(c.source, r"\b[0-9a-f]{7}\b|\bv\d+\.\d+\.\d+\b", c.name)


class RegistrationGuards(unittest.TestCase):
    def test_panel_counterexamples_and_reachability_cannot_be_dropped(self):
        for name in ("task-panel-stale-base", "task-panel-changed-body",
                     "panel-frame-hidden-resync", "panel-projection-stale-cursor",
                     "panel-projection-omitted",
                     "panel-ownership-steal", "panel-ownership-recovery",
                     "panel-producer-stop", "panel-producer-early-return",
                     "panel-producer-origin-identity",
                     "panel-close-ordering-rollback", "panel-close-ordering-publication",
                     "panel-close-delivery-stale-payload", "panel-close-delivery-stale-ack"):
            remaining = [c for c in mc.CASES if c.name != name]
            with self.subTest(case=name):
                self.assert_case_table_fails("test_every_switch_is_shown_to_break_an_invariant", remaining)
        for name in ("mobile-panel-mixed-revision", "mobile-panel-late-visit", "mobile-panel-partial", "mobile-panel-unvalidated", "mobile-panel-old-close", "mobile-panel-chat-seq", "mobile-panel-refresh"):
            with self.subTest(case=name):
                self.assert_case_table_fails("test_every_safety_invariant_is_shown_to_catch_something", [c for c in mc.CASES if c.name != name])
        for name in ("task-panel-reach-competing-writer", "panel-frame-reach-hidden-recovery",
                     "panel-projection-reach-new-panel", "panel-ownership-reach-recovery",
                     "panel-projection-reach-omitted",
                     "panel-producer-reach-stop", "reach-refused-panel-recovery",
                     "panel-close-ordering-reach-crash", "panel-close-delivery-reach-ack-crossing",
                     "mobile-panel-reach-snapshot", "mobile-panel-reach-patch", "mobile-panel-reach-visit", "mobile-panel-reach-refresh"):
            remaining = [c for c in mc.CASES if c.name != name]
            with self.subTest(case=name):
                self.assert_case_table_fails("test_every_witness_is_checked_alone_on_the_current_design", remaining)

    def test_capability_composition_keeps_crash_and_partial_fix_counterexamples(self):
        for name in ("known-nil-gate", "nil-guard-only"):
            remaining = [c for c in mc.CASES if c.name != "capability-admission-" + name]
            with self.subTest(case=name):
                self.assert_case_table_fails("test_every_safety_invariant_is_shown_to_catch_something", remaining)

    def test_device_login_keeps_launch_boundary_and_manual_paths(self):
        remaining = [c for c in mc.CASES if c.name != "device-login-unrequested-launch"]
        self.assert_case_table_fails("test_every_safety_invariant_is_shown_to_catch_something", remaining)
        for name in ("default-with-launcher", "opted-in-launch", "opted-in-fallback"):
            with self.subTest(witness=name):
                remaining = [c for c in mc.CASES if c.name != "device-login-reach-" + name]
                self.assert_case_table_fails("test_every_witness_is_checked_alone_on_the_current_design", remaining)

    def test_inspector_registry_keeps_observed_faults_and_focus_witnesses(self):
        for name in ("fallback", "project-status", "foreign-row", "signal-owner", "signal-replaced", "signal-deleted", "signal-replayed",
                     "work-focus"):
            with self.subTest(case=name):
                remaining = [c for c in mc.CASES if c.name != "inspector-registry-" + name]
                self.assert_case_table_fails("test_every_safety_invariant_is_shown_to_catch_something", remaining)
        for name in ("filtered", "open", "stale-owner", "superseded", "deleted", "replay", "standalone-work"):
            with self.subTest(witness=name):
                remaining = [c for c in mc.CASES if c.name != "inspector-registry-reach-" + name]
                self.assert_case_table_fails("test_every_witness_is_checked_alone_on_the_current_design", remaining)

    def test_graph_store_keeps_every_seeded_fault_and_reach_witness(self):
        for name in ("lost-update", "replay-changed-body", "silent-merge", "confirm-without-evidence",
                     "rewrite-identity", "late-write", "additive-overwrite"):
            with self.subTest(case=name):
                remaining = [c for c in mc.CASES if c.name != "graph-store-fault-" + name]
                self.assert_case_table_fails("test_every_switch_is_shown_to_break_an_invariant", remaining)
        for name in ("confirmed", "replay", "stale-refusal", "merge-refusal"):
            with self.subTest(witness=name):
                remaining = [c for c in mc.CASES if c.name != "graph-store-reach-" + name]
                self.assert_case_table_fails("test_every_witness_is_checked_alone_on_the_current_design", remaining)

    def assert_case_table_fails(self, method, cases):
        result = unittest.TestResult()
        with mock.patch.object(mc, "CASES", tuple(cases)):
            CaseTable(method).run(result)
        self.assertTrue(result.failures or result.errors, "the case-table guard accepted missing coverage")

    def test_removing_real_guard_seeds_still_fails_for_new_and_legacy_models(self):
        for name in ("generation-recovery", "ask-publication", "lifecycle"):
            model = mc.MODELS[name]
            seeded = next(c for c in cases_of(model) if c.violates)
            remaining = [c for c in mc.CASES
                         if not (mc.MODELS[c.model].spec == model.spec and c.violates == seeded.violates)]
            with self.subTest(model=name):
                self.assert_case_table_fails("test_every_switch_is_shown_to_break_an_invariant", remaining)
                self.assert_case_table_fails("test_every_safety_invariant_is_shown_to_catch_something", remaining)

    def test_every_variant_still_requires_its_own_full_current_case(self):
        for name in ("ask-publication-finish", "ask-publication-error", "generation-recovery", "stream"):
            remaining = [c for c in mc.CASES if not (c.model == name and not c.switches and not c.witness)]
            with self.subTest(model=name):
                self.assert_case_table_fails("test_the_current_design_is_checked_against_every_safety_invariant", remaining)

    def test_a_shared_spec_cannot_hide_a_removed_witness(self):
        for witness in ("NeverAcceptedBeforePublication", "NeverExternalUnknown", "NeverParkedCheckpoint"):
            remaining = [c for c in mc.CASES if c.witness != witness]
            with self.subTest(witness=witness):
                self.assert_case_table_fails("test_every_witness_is_checked_alone_on_the_current_design", remaining)


class Config(unittest.TestCase):
    def test_streaming_safety_matches_the_standalone_config_and_progress_requires_fairness(self):
        model = mc.MODELS["streaming-playback"]
        case = next(case for case in cases_of(model) if case.expected() is None)
        config = mc.render_config(case)
        self.assertTrue(config.startswith("SPECIFICATION ProgressSpec\n"))
        self.assertTrue(config.endswith("PROPERTIES EventuallySettled\n"))
        standalone = model.spec.with_suffix(".cfg").read_text().splitlines()
        self.assertEqual(sorted(line.strip() for line in standalone[1:]),
                         sorted(line.strip() for line in config.splitlines()[1:-1]))

    def test_speech_progress_cannot_be_dropped_from_the_acceptance_config(self):
        for name, property_name in (("speech-capture", "CaptureEventuallySettles"),
                                    ("speech-playback", "PlaybackEventuallySettles")):
            case = next(c for c in mc.CASES if c.name == name + "-current")
            self.assertIn("PROPERTIES " + property_name + "\n", mc.render_config(case))

    def test_progress_properties_are_checked_only_with_the_current_design(self):
        # A passing safety-only run cannot prove that queued audio finishes.
        # Fault and reachability checks still isolate their named invariant.
        model = mc.Model("progress", Path("Progress.tla"), ("Fault",),
                         ("TypeOK", "Complete"), (), properties=("EventuallySettles",))
        with mock.patch.dict(mc.MODELS, {model.name: model}):
            current = mc.Case("current", "current", model=model.name)
            self.assertIn("PROPERTIES EventuallySettles\n", mc.render_config(current))
            for case in (mc.Case("fault", "seeded", frozenset({"Fault"}), "Complete", model=model.name),
                         mc.Case("reach", "witness", witness="NeverComplete", model=model.name)):
                self.assertNotIn("PROPERTIES", mc.render_config(case))

    def test_config_sets_every_switch_and_only_the_case_invariants(self):
        model = mc.MODELS["lifecycle"]
        case = mc.Case("x", "s", frozenset({"FinishUngated"}), "WorkHasLiveOwner")
        cfg = mc.render_config(case)
        self.assertIn("  FinishUngated = TRUE\n", cfg)
        for name in set(model.switches) - {"FinishUngated"}:
            self.assertIn(f"  {name} = FALSE\n", cfg)
        self.assertIn("  MaxTurns = 2\n", cfg)
        # A seeded case checks its finding alone, so the run is not decided by
        # which counterexample a TLC worker happens to reach first.
        self.assertTrue(cfg.endswith("INVARIANTS TypeOK WorkHasLiveOwner\n"))
        current = mc.render_config(mc.Case("c", "s"))
        self.assertTrue(current.endswith("INVARIANTS " + " ".join(model.safety) + "\n"))
        witness = mc.render_config(mc.Case("w", "s", witness="NeverParkedCheckpoint"))
        self.assertTrue(witness.endswith("INVARIANTS NeverParkedCheckpoint\n"))

    def test_config_uses_the_case_model(self):
        cfg = mc.render_config(mc.Case("s", "s", frozenset({"MarkerUnstored"}), "ConvergedView", model="stream"))
        self.assertIn("  MarkerUnstored = TRUE\n", cfg)
        self.assertIn("  MarkerAfterUnlock = FALSE\n", cfg)
        self.assertIn("  MaxSeq = 5\n", cfg)
        self.assertNotIn("MaxTurns", cfg)

    def test_refused_planning_draft_cannot_resume_as_execution(self):
        cases = {case.name: case for case in mc.CASES}
        cfg = mc.render_config(cases["draft-current"])
        self.assertIn("NoWiderRetry", cfg)
        for key, switch in (("draft-refusal", "DropRefusedScope"), ("draft-reopen-mode", "IgnoreStoredScope"),
                            ("draft-empty-edit", "ResetOnEdit")):
            self.assertIn(switch + " = FALSE", cfg)
            self.assertEqual(cases[key].switches, {switch})
            self.assertEqual(cases[key].violates, "NoWiderRetry")
        self.assertEqual(cases["draft-reach-saved-edit"].witness, "NeverResavedScope")
        self.assertEqual(cases["draft-reach-block"].witness, "NeverProtectedRetry")
        self.assertEqual(cases["draft-reach-return"].witness, "NeverReturnToPlan")

    def test_mode_change_during_edit_keeps_both_history_guards(self):
        cases = {case.name: case for case in mc.CASES}
        for model, switch, failure, invariant, reach, witness in (
            ("rewrite-admission", "ReplaceDespiteModeChange", "rewrite-admission-stale-mode",
             "ReplacementMatchesMode", "rewrite-admission-reach-mode-refusal", "NeverRejectChangedMode"),
            ("stream", "CutDespiteModeChange", "stream-cut-after-mode-change",
             "StaleEditPreservesHistory", "stream-reach-restored-stale-edit", "NeverRecoverAfterStaleEdit"),
        ):
            current = mc.render_config(cases[model + "-current"])
            self.assertIn(switch + " = FALSE", current)
            self.assertIn(invariant, current)
            self.assertEqual(cases[failure].switches, {switch})
            self.assertEqual(cases[failure].violates, invariant)
            self.assertEqual(cases[reach].witness, witness)

    def test_scheduling_config_freezes_all_authority_guards(self):
        cases = {case.name: case for case in mc.CASES}
        cfg = mc.render_config(cases["schedule-claimed-cancel-ignored"])
        self.assertIn("  ClaimedCancelIgnored = TRUE\n", cfg)
        self.assertIn("  CancelDoesNotRevoke = FALSE\n", cfg)
        self.assertIn("  RetargetIgnoresStatus = FALSE\n", cfg)
        self.assertIn("  MaxAttempts = 2\n", cfg)
        self.assertNotIn("MaxSeq", cfg)
        self.assertTrue(cfg.endswith("INVARIANTS TypeOK ClaimedCancellationStopsReport\n"))

    def test_consent_timeline_config_is_independent_of_schedule_lifecycle(self):
        cases = {case.name: case for case in mc.CASES}
        cfg = mc.render_config(cases["consent-duplicate-delete-policy"])
        self.assertIn("  DuplicateDeleteAppendsDeny = TRUE\n", cfg)
        self.assertIn("  HumanCancelDoesNotWithdraw = FALSE\n", cfg)
        self.assertIn("  MaxHumanEvents = 5\n", cfg)
        self.assertNotIn("MaxAttempts", cfg)
        self.assertTrue(cfg.endswith("INVARIANTS TypeOK LaterAllowanceSurvivesDuplicate\n"))


PASS_OUT = """Model checking completed. No error has been found.
852 states generated, 504 distinct states found, 0 states left on queue.
"""
VIOLATION_OUT = """Error: Invariant CheckpointHasOwner is violated.
Error: The behavior up to this point is:
State 1: <Initial predicate>
21 states generated, 19 distinct states found, 3 states left on queue.
"""
PARSE_ERROR_OUT = """Error: TLC threw an unexpected exception.
The exception was a tlc2.tool.ConfigFileException
"""


class Judging(unittest.TestCase):
    def test_parse_output_reads_pass_violation_and_failure(self):
        self.assertEqual(mc.parse_output(PASS_OUT), mc.Outcome(True, None, 504, None))
        self.assertEqual(mc.parse_output(VIOLATION_OUT), mc.Outcome(False, "CheckpointHasOwner", 19, None))
        broken = mc.parse_output(PARSE_ERROR_OUT)
        self.assertEqual(broken.error, "Error: TLC threw an unexpected exception.")
        self.assertEqual(mc.parse_output("").error, "TLC did not finish")

    def test_completed_state_count_does_not_report_a_progress_suffix(self):
        output = ("Progress(9): 585,489 states generated, 150,365 distinct states found, 82,601 states left on queue.\n"
                  "Model checking completed. No error has been found.\n"
                  "10114342 states generated, 1893136 distinct states found, 0 states left on queue.\n")
        self.assertEqual(mc.parse_output(output), mc.Outcome(True, None, 1893136, None))
        self.assertEqual(mc.parse_output(output.split("Model checking")[0]).distinct, 150365)

    def test_judge_requires_the_exact_expected_outcome(self):
        current = mc.Case("c", "s")
        bug = mc.Case("b", "s", frozenset({"FinishUngated"}), "WorkHasLiveOwner")
        passed = mc.Outcome(True, None, 1, None)
        self.assertIsNone(mc.judge(current, passed))
        self.assertIn("expected no violation", mc.judge(current, mc.Outcome(False, "StopIsFinal", 1, None)))
        self.assertIsNone(mc.judge(bug, mc.Outcome(False, "WorkHasLiveOwner", 1, None)))
        # Breaking a different invariant is not the recorded finding.
        self.assertIn("reported StopIsFinal", mc.judge(bug, mc.Outcome(False, "StopIsFinal", 1, None)))
        self.assertIn("found no error", mc.judge(bug, passed))
        self.assertEqual(mc.judge(bug, mc.Outcome(False, None, None, "Error: x")), "Error: x")


class Jar(unittest.TestCase):
    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)

    def test_explicit_and_environment_paths_must_exist(self):
        jar = self.tmp / "t.jar"
        jar.write_bytes(b"x")
        self.assertEqual(mc.find_jar(str(jar), False), jar)
        with mock.patch.dict(os.environ, {"TLA2TOOLS_JAR": str(jar)}):
            self.assertEqual(mc.find_jar(None, False), jar)
        with self.assertRaises(SystemExit):
            mc.find_jar(str(self.tmp / "missing.jar"), False)

    def test_cache_is_never_fetched_without_consent_and_must_match_the_pin(self):
        cache = self.tmp / "cache" / "tla2tools.jar"
        with mock.patch.object(mc, "CACHE_JAR", cache), mock.patch.dict(os.environ, {}, clear=True), \
                mock.patch.object(mc.urllib.request, "urlopen") as urlopen:
            with self.assertRaisesRegex(SystemExit, "--fetch"):
                mc.find_jar(None, False)
            urlopen.assert_not_called()
            cache.parent.mkdir(parents=True)
            cache.write_bytes(b"tampered")
            with self.assertRaisesRegex(SystemExit, "SHA-256"):
                mc.find_jar(None, False)
            with mock.patch.object(mc, "TLA_SHA256", mc.sha256(cache)):
                self.assertEqual(mc.find_jar(None, False), cache)

    def test_fetch_keeps_only_a_download_that_matches_the_pin(self):
        import io

        cache = self.tmp / "cache" / "tla2tools.jar"
        body = b"jar bytes"
        with mock.patch.object(mc, "CACHE_JAR", cache), mock.patch.dict(os.environ, {}, clear=True), \
                mock.patch.object(mc.urllib.request, "urlopen", side_effect=lambda *a, **k: io.BytesIO(body)):
            with self.assertRaisesRegex(SystemExit, "does not match"):
                mc.find_jar(None, True)
            self.assertFalse(cache.exists())
            self.assertFalse(cache.with_suffix(".part").exists())
            import hashlib

            with mock.patch.object(mc, "TLA_SHA256", hashlib.sha256(body).hexdigest()):
                self.assertEqual(mc.find_jar(None, True), cache)
            self.assertEqual(cache.read_bytes(), body)


def available_jar() -> Path | None:
    if not shutil.which("java"):
        return None
    for candidate in (os.environ.get("TLA2TOOLS_JAR"), str(mc.CACHE_JAR)):
        if candidate and Path(candidate).is_file():
            return Path(candidate)
    return None


class RunningCase(unittest.TestCase):
    def test_failed_jvm_cannot_supply_a_counterexample(self):
        for status in (0, -9, 66, 12):
            case = mc.Case(f"counterexample-{status}", "test", violates="CheckpointHasOwner")
            with self.subTest(status=status), mock.patch.object(mc.subprocess, "run", return_value=mock.Mock(
                    returncode=status, stdout=VIOLATION_OUT, stderr="")):
                outcome, log = mc.run_case(case, Path("jar"), self.tmp)
                self.assertEqual(mc.judge(case, outcome) is None, status == 12)
                self.assertIn(VIOLATION_OUT, log.read_text())

    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tmp)
        self.case = mc.Case("case", "test receipt")

    def test_independent_checks_do_not_share_java_standard_module_scratch_files(self):
        seen = set()

        def run(command, **kwargs):
            roots = [arg.split("=", 1)[1] for arg in command if arg.startswith("-Djava.io.tmpdir=")]
            self.assertEqual(len(roots), 1, "each JVM needs its own standard-module extraction directory")
            scratch = Path(roots[0])
            self.assertTrue(scratch.is_absolute())
            self.assertTrue(scratch.is_dir())
            self.assertEqual(scratch.parent, kwargs["cwd"].resolve())
            self.assertNotIn(scratch, seen)
            seen.add(scratch)
            return mock.Mock(returncode=0, stdout=PASS_OUT, stderr="")

        with mock.patch.object(mc.subprocess, "run", side_effect=run):
            for name in ("first-check", "second-check"):
                outcome, _ = mc.run_case(mc.Case(name, "independent JVM"), Path("jar"), self.tmp)
                self.assertTrue(outcome.passed)
        self.assertEqual(len(seen), 2)

    def test_complete_streams_are_private_and_saved_before_interpretation(self):
        def run(*args, **kwargs):
            self.assertNotIn("umask", kwargs)
            self.assertNotIn("env", kwargs)
            (kwargs["cwd"] / "states").mkdir()
            return mock.Mock(returncode=0, stdout=PASS_OUT, stderr="complete stderr\n")

        parse = mc.parse_output
        def verify_saved(text):
            self.assertEqual((self.tmp / "case" / "tlc.out").read_text(), text)
            return parse(text)

        with mock.patch.object(mc.subprocess, "run", side_effect=run), \
                mock.patch.object(mc, "parse_output", side_effect=verify_saved):
            outcome, log = mc.run_case(self.case, Path("jar"), self.tmp)
        self.assertTrue(outcome.passed)
        self.assertEqual(log.read_text(), PASS_OUT + "complete stderr\n")
        self.assertFalse((log.parent / "states").exists())
        for path in (log, log.parent / "case.cfg"):
            self.assertEqual(path.stat().st_mode & 0o777, 0o600)

    def test_timeout_retains_both_original_streams_without_accepting_partial_output(self):
        failure = mc.subprocess.TimeoutExpired("java", 2, output=PASS_OUT.encode(), stderr=b"original stderr\xff\n")
        with mock.patch.object(mc.subprocess, "run", side_effect=failure):
            outcome, log = mc.run_case(self.case, Path("jar"), self.tmp, timeout=2)
        self.assertFalse(outcome.passed)
        self.assertIn("timed out after 2s", outcome.error)
        self.assertTrue(log.read_text().startswith(PASS_OUT + "original stderr\ufffd\n"))
        self.assertEqual(log.stat().st_mode & 0o777, 0o600)
        self.assertIsNotNone(mc.judge(self.case, outcome))

    def test_nonzero_process_exit_cannot_be_accepted_from_completion_prose(self):
        with mock.patch.object(mc.subprocess, "run", return_value=mock.Mock(returncode=66, stdout=PASS_OUT, stderr="fatal JVM error")):
            outcome, log = mc.run_case(self.case, Path("jar"), self.tmp)
        self.assertFalse(outcome.passed)
        self.assertIn("status 66", outcome.error)
        self.assertIn("fatal JVM error", log.read_text())

    def test_captured_stream_shapes(self):
        self.assertEqual(mc.captured_text(None), "")
        self.assertEqual(mc.captured_text("text"), "text")
        self.assertEqual(mc.captured_text(b"bytes"), "bytes")


@unittest.skipUnless(available_jar(), "tla2tools.jar and java are not installed; run make model-check")
class WithTLC(unittest.TestCase):
    def test_capability_composition_finds_known_crash_and_guard_removals(self):
        jar = available_jar()
        out = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, out)
        for case in mc.CASES:
            if case.model != "capability-admission":
                continue
            outcome, log = mc.run_case(case, jar, out)
            self.assertIsNone(mc.judge(case, outcome), log.read_text()[-3000:])

    def test_speech_models_find_known_faults_guard_removals_and_reachable_scenarios(self):
        jar = available_jar()
        out = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, out)
        for case in mc.CASES:
            if not case.model.startswith("speech-") and case.model != "streaming-playback":
                continue
            outcome, log = mc.run_case(case, jar, out)
            self.assertIsNone(mc.judge(case, outcome), log.read_text()[-3000:])

    def test_a_stalled_protocol_cannot_pass_from_safety_alone(self):
        out = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, out)
        spec = out / "StalledProgress.tla"
        spec.write_text('''---------------- MODULE StalledProgress ----------------
VARIABLE phase
Init == phase = "waiting"
Next == UNCHANGED phase
Spec == Init /\\ [][Next]_phase
TypeOK == phase = "waiting"
EventuallyDone == <>(phase = "done")
========================================================
''')
        model = mc.Model("stalled", spec, (), ("TypeOK",), (), ("EventuallyDone",))
        case = mc.Case("stalled-current", "safety-only counterexample", model=model.name)
        with mock.patch.dict(mc.MODELS, {model.name: model}):
            outcome, log = mc.run_case(case, available_jar(), out)
            self.assertFalse(outcome.passed, log.read_text())
            self.assertIn("Temporal properties were violated", log.read_text())
            self.assertIsNotNone(mc.judge(case, outcome))

    def test_parallel_checks_extract_standard_modules_into_their_own_directories(self):
        from concurrent.futures import ThreadPoolExecutor

        jar = available_jar()
        out = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, out)
        cases = [mc.Case("parallel-lifecycle", "private standard modules", model="lifecycle"),
                 mc.Case("parallel-stream", "private standard modules", model="stream")]
        with ThreadPoolExecutor(max_workers=2) as executor:
            outcomes = list(executor.map(lambda case: mc.run_case(case, jar, out), cases))
        for outcome, log in outcomes:
            self.assertTrue(outcome.passed, log.read_text()[-2000:])
            # SANY removes its extracted files on JVM exit; the completed
            # parser's durable path proves which private copy it consumed.
            scratch = (log.parent / "java-tmp").resolve()
            self.assertIn("Parsing file " + str(scratch / "Naturals.tla"), log.read_text())

    # Each model's current design and its historical reproductions; the full
    # table runs through `make model-check`.
    def test_current_design_passes_and_history_is_found_again(self):
        jar = available_jar()
        out = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, out)
        by_name = {c.name: c for c in mc.CASES}
        for name in ("current", "pre-d77e8d4", "pre-f341e05", "stream-current",
                     "direct-responses-history-current", "direct-responses-history-output-text",
                     "direct-responses-history-dropped-reply",
                     "route-current", "route-unbounded", "route-exhaustion-retries",
                     "stream-v0.1.45-lost-marker", "stream-v0.1.45-seq-reuse",
                     "schedule-current", "schedule-pre-cancel-authority",
                     "schedule-claimed-cancel-ignored", "schedule-manager-cancel-masks-human",
                     "schedule-retarget-after-terminal", "schedule-reach-cancel-storage-refusal",
                     "schedule-answer-current", "schedule-answer-external-mislabelled-twice",
                     "schedule-answer-mixed-bypass", "schedule-answer-external-new-required",
                     "consent-current", "consent-pre-cancel-authority"):
            outcome, log = mc.run_case(by_name[name], jar, out)
            self.assertIsNone(mc.judge(by_name[name], outcome), log.read_text()[-2000:])
            self.assertTrue((out / name / "case.cfg").is_file())
            self.assertFalse((out / name / "states").exists())


class Cli(unittest.TestCase):
    def test_full_run_overlaps_isolated_cases_and_retains_every_verdict_in_order(self):
        import threading
        cases = [mc.Case("sample-" + str(i), "test") for i in range(6)]
        gate = threading.Barrier(2, timeout=4)
        seen = []
        def run(command, **kwargs):
            name = kwargs["cwd"].name
            seen.append(name)
            self.assertIn("-XX:ActiveProcessorCount=2", command)
            if name in ("sample-0", "sample-1"):
                gate.wait()
            return mock.Mock(returncode=1 if name == "sample-1" else 0, stdout=PASS_OUT, stderr="")

        with tempfile.TemporaryDirectory() as directory, mock.patch.object(mc, "CASES", cases), \
                mock.patch.object(mc, "find_jar", return_value=Path("jar")), \
                mock.patch.object(mc.subprocess, "run", side_effect=run), \
                mock.patch("builtins.print") as printed:
            self.assertEqual(mc.main(["--jobs", "2", "--out", directory]), 1)
            self.assertCountEqual(seen, [c.name for c in cases])
            verdicts = [c.args[0].split()[:2] for c in printed.call_args_list
                        if c.args[0].startswith(("ok ", "FAIL"))]
            self.assertEqual(verdicts, [["FAIL" if i == 1 else "ok", c.name] for i, c in enumerate(cases)])
            for case in cases:
                self.assertIn(PASS_OUT, (Path(directory) / case.name / "tlc.out").read_text())

    def test_small_hosts_single_cases_and_explicit_serial_use_original_jvm(self):
        with mock.patch.object(mc, "find_jar", return_value=Path("jar")), \
                mock.patch.object(mc.subprocess, "run", return_value=mock.Mock(
                    returncode=0, stdout=PASS_OUT, stderr="")) as run, mock.patch("builtins.print"):
            for cpu, args in [(2, ["current", "stream-current"]), (16, ["current"]),
                              (16, ["--jobs", "1", "current", "stream-current"])]:
                with self.subTest(args=args), tempfile.TemporaryDirectory() as out, \
                        mock.patch.object(mc.os, "cpu_count", return_value=cpu):
                    self.assertEqual(mc.main(["--out", out, *args]), 0)
            self.assertEqual(run.call_count, 5)
            for call in run.call_args_list:
                self.assertNotIn("-XX:ActiveProcessorCount=2", call.args[0])

    def test_rejects_duplicate_workdirs_and_unbounded_parallelism_before_java(self):
        with mock.patch("sys.stderr"), mock.patch.object(mc, "find_jar") as lookup:
            for args in (["current", "current"], ["--jobs", "3"], ["--jobs", "0"]):
                with self.subTest(args=args), self.assertRaises(SystemExit):
                    mc.main(args)
            lookup.assert_not_called()

    def test_list_and_unknown_cases(self):
        with mock.patch("builtins.print") as printed:
            self.assertEqual(mc.main(["--list"]), 0)
        self.assertEqual(printed.call_count, len(mc.CASES))
        with mock.patch("sys.stderr"), self.assertRaises(SystemExit):
            mc.main(["no-such-case"])

    def test_a_case_with_the_wrong_outcome_fails_the_run_and_keeps_its_output(self):
        out = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, out)

        def fake_run(case, jar, out_dir, timeout=600, *, parallel=False):
            log = out_dir / case.name / "tlc.out"
            log.parent.mkdir(parents=True)
            log.write_text(PASS_OUT)
            return mc.parse_output(PASS_OUT), log

        with mock.patch.object(mc, "find_jar", return_value=Path("jar")), \
                mock.patch.object(mc, "run_case", side_effect=fake_run), \
                mock.patch("builtins.print") as printed:
            self.assertEqual(mc.main(["current", "pre-d77e8d4", "--out", str(out)]), 1)
        text = "\n".join(str(c.args[0]) for c in printed.call_args_list)
        self.assertIn("ok   current", text)
        self.assertIn("FAIL pre-d77e8d4", text)
        self.assertIn("1/2 cases as expected", text)
        self.assertTrue((out / "pre-d77e8d4" / "tlc.out").is_file())


if __name__ == "__main__":
    unittest.main()
