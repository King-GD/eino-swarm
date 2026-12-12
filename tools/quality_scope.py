"""Select repository checks for the exact Git candidate under review."""

import argparse
from fnmatch import fnmatchcase
from pathlib import PurePosixPath
import subprocess

from model_check import CASES, MODELS, ROOT


# Protocol-critical code paths select the models that describe their behavior.
WAKE_POLICY_PATHS = ("internal/engine/*wake_policy*.go", "internal/store/wake_policy*.go",
                     "internal/engine/schedule_human_cancel*.go", "internal/store/schedule_cancel_human*.go")
WAKE_ADMISSION_PATHS = (*WAKE_POLICY_PATHS, "internal/engine/schedule_wake*.go", "internal/engine/schedule_tool*.go",
                        "internal/store/schedule_bind*.go", "internal/store/goal_schedule*.go")
ASK_PUBLICATION_PATHS = ("internal/engine/ask*.go", "internal/engine/turn_registry*.go",
                         "internal/engine/turn_events*.go", "internal/engine/worker_model_wiring*.go",
                         "run*.go", "tools*.go", "tool_caller*.go", "manager_tool_result*.go")
TASK_PANEL_STORE_PATHS = ("internal/store/task_panel*.go", "internal/engine/task_panels*.go")

PROTOCOL_PATHS = {
    "ask-answer": ("internal/engine/*ask*.go", "internal/engine/turn_admission*.go",
                   "internal/server/ask*.go", "internal/remote/rpc*.go", "frontend/src/store/app-stream*.ts",
                   "frontend/src/lib/transcript-ask*.ts",
                   "frontend/src/components/app/ask-card*.tsx", "mobile/src/lib/ask*.ts",
                   "mobile/src/components/ask-card*.tsx"),
    "ask-batch": ("internal/engine/ask*.go", "internal/engine/turn_registry*.go",
                  "internal/engine/turn_events*.go"),
    "collection-admission": ("internal/engine/worker_completion*.go", "internal/engine/worker_collection*.go",
                             "internal/engine/manager_iteration_pause*.go",
                             "internal/engine/iterations*.go", "internal/engine/restart_stop*.go",
                             "settlement*.go", "wait_agents*.go"),
    "collection-view": ("internal/engine/worker_completion*.go", "internal/engine/worker_collection*.go",
                        "frontend/src/store/app-stream*.ts",
                        "frontend/src/store/app-turn-controls*.ts", "frontend/src/lib/transcript-worker-ownership*.ts",
                        "mobile/src/lib/*worker-collection*.ts", "mobile/src/lib/session*.ts"),
    "consent": (*WAKE_ADMISSION_PATHS, "internal/engine/ask*.go"),
    "backup": ("internal/engine/backup*.go", "internal/server/backup*.go", "internal/backup/*"),
    "client-turn-progress": ("frontend/src/store/app-retry*.ts", "frontend/src/store/app-stream*.ts",
                             "mobile/src/lib/session*.ts"),
    "continuation-admission": ("internal/engine/start_turn*.go", "internal/engine/goal*.go",
                               "internal/engine/schedule*.go", "internal/engine/turn_admission*.go",
                               "internal/store/*turn_admission*.go"),
    "gateway-completion": ("internal/provider/responses*.go", "internal/provider/stream_completion*.go",
                           "mobile/src/lib/openai*.ts"),
    "gateway-responses": ("internal/provider/responses*.go", "internal/provider/gateway*.go",
                          "internal/provider/stream_reset*.go", "internal/engine/model_retry*.go",
                          "mobile/src/lib/openai*.ts", "mobile/src/lib/gateway-tool-events*.ts"),
    "generation-recovery": ("internal/engine/*generation*.go", "internal/engine/resume_interrupted*.go",
                            "internal/engine/iterations*.go", "internal/engine/model_retry*.go",
                            "internal/engine/turn_events*.go", "internal/store/generation*.go",
                            "generation*.go", "run*.go", "worker*.go"),
    "goal-final-wait": ("internal/engine/goal_worker_wait*.go", "internal/engine/worker_completion*.go",
                        "internal/engine/goal*.go", "settlement*.go", "wait_agents*.go"),
    "inspector-registry": ("frontend/src/components/app/inspector-panels*.tsx",
                           "frontend/src/components/app/app-panel*.tsx", "frontend/src/lib/inspector-scopes*.ts",
                           "frontend/src/components/app/graph/graph-panel*.tsx"),
    "lifecycle": ("cmd/zwai/engine*go", "internal/engine/restart*.go", "internal/engine/restore*.go",
                  "internal/remote/startup*.go", "internal/engine/start_turn*.go",
                  "internal/server/presence*.go", "internal/engine/worker_restore*.go", "handoff*.go", "restore*.go"),
    "mobile-panel": ("internal/remote/task_panel*.go", "internal/store/task_panel_transfer*.go",
                     "mobile/src/lib/*task-panels*.ts*", "mobile/src/components/task-panels*.tsx"),
    "panel-close-delivery": ("internal/remote/task_panel*.go", "internal/server/task_panels*.go",
                              "mobile/src/lib/*task-panels*.ts*", "frontend/src/store/task-panels*.ts"),
    "panel-close-ordering": (*TASK_PANEL_STORE_PATHS, "internal/engine/task_panel_sources*.go",
                             "internal/server/task_panels*.go", "internal/remote/task_panels*.go"),
    "panel-frame": ("frontend/src/components/app/task-panel-frame*.tsx", "frontend/src/task-panels/*"),
    "panel-instance": (*TASK_PANEL_STORE_PATHS, "internal/engine/task_panel_sources*.go",
                        "frontend/src/store/task-panels*.ts"),
    "panel-ownership": (*TASK_PANEL_STORE_PATHS, "internal/engine/task_panel_sources*.go",
                         "internal/engine/restore*.go"),
    "panel-producer": ("internal/panelplugins/*", "internal/engine/task_panel_sources*.go"),
    "panel-projection": ("frontend/src/store/task-panels*.ts", "frontend/src/lib/task-panel-events*.ts",
                         "internal/server/task_panel_events*.go"),
    "human-continue-target": ("internal/engine/manager_iteration_pause*.go",
                              "internal/engine/worker_completion_wait*.go", "internal/server/threads*.go",
                              "internal/server/continue_admission*.go", "internal/remote/iteration_continue*.go",
                              "internal/remote/rpc.go", "frontend/src/store/app-turn-controls*.ts",
                              "mobile/src/lib/iteration-limit*.ts", "mobile/src/lib/phone-turn*.ts"),
    "idle-work-admission": ("cmd/zwai/engine*go", "internal/engine/idle_work*.go", "internal/engine/restart*.go",
                            "internal/engine/startup*.go", "internal/engine/backup*.go", "internal/engine/turn.go",
                            "internal/server/presence*.go", "internal/server/idle_work_admission*.go"),
    "one-shot-busy-boundary": ("internal/engine/schedule_tick*.go", "internal/engine/start_turn*.go",
                               "internal/store/schedule_bind.go", "internal/store/schedule_fire*.go"),
    "phone-watch-replay": ("internal/remote/*watch*.go", "internal/remote/*followup*.go",
                          "internal/remote/*snapshot*.go", "mobile/src/lib/session*.ts",
                          "mobile/src/lib/phone-turn*.ts"),
    "plan-mode-admission": ("frontend/src/store/*plan*.ts", "internal/engine/*plan*.go",
                            "internal/store/*admission*.go"),
    "rewind-parked": ("internal/engine/rewind*.go", "internal/engine/restart_stop*.go",
                      "internal/engine/worker_ownership*.go", "internal/store/rewind*.go"),
    "rewind-projection": ("internal/engine/rewind*.go", "internal/store/rewind*.go",
                          "internal/server/log_history*.go", "internal/remote/log*.go",
                          "frontend/src/lib/rewind-turns*.ts", "frontend/src/store/thread-history*.ts",
                          "frontend/src/store/app-stream*.ts",
                          "mobile/src/lib/phone-history*.ts", "mobile/src/lib/session*.ts"),
    "rewrite-admission": ("internal/engine/rewind*.go", "internal/store/rewind*.go",
                         "internal/remote/rpc*.go", "mobile/src/components/history-input-editor*.tsx"),
    "route": ("internal/provider/*route*.go", "internal/provider/*recovery*.go",
              "internal/provider/responses*.go", "internal/provider/http*.go", "internal/provider/model_backoff*.go",
              "internal/engine/model_retry*.go"),
    "schedule-answer": ("internal/engine/schedule_answer*.go", "internal/store/schedule_answer*.go",
                        "internal/engine/history_answer_restore_bridge*.go"),
    "schedule-report-final": ("internal/engine/schedule_completion*.go", "internal/engine/schedule_answer*.go",
                              "internal/store/schedule_findings*.go"),
    "scheduled-check-correction": ("internal/engine/schedule_tick*.go", "internal/engine/schedule_completion*.go",
                                   "internal/engine/schedule_answer*.go", "internal/store/schedule_transcript*.go"),
    "scheduling": (*WAKE_POLICY_PATHS, "internal/engine/*schedule*.go", "internal/store/*schedule*.go",
                   "internal/server/*schedule*.go", "internal/remote/rpc*.go", "frontend/src/store/*schedule*.ts",
                   "frontend/src/components/app/schedule*.tsx", "mobile/src/lib/schedule*.ts"),
    "schedule-fire-admission": ("internal/engine/schedule_tick*.go", "internal/engine/schedule_fire*.go",
                                "internal/store/schedule*.go", "internal/store/goal_schedule*.go"),
    "stream": ("internal/store/event*.go", "internal/engine/rewind*.go",
               "frontend/src/store/*replay*.ts", "mobile/src/lib/session*.ts", "internal/server/task_panel_events*.go"),
    "task-panel": (*TASK_PANEL_STORE_PATHS, "internal/server/task_panel*.go", "internal/engine/task_panel_patch*.go",
                   "frontend/src/store/task-panels*.ts"),
    "visible-history": ("internal/server/log_history*.go", "internal/store/replay*.go",
                        "frontend/src/store/thread-history*.ts", "frontend/src/lib/use-history-window*.ts"),
    "wake-backfill": WAKE_ADMISSION_PATHS,
    "worker-generation-receipts": ("internal/engine/*generation*.go", "internal/engine/worker_model_wiring*.go",
                                   "internal/provider/worker_model*.go", "internal/store/generation*.go",
                                   "generation*.go", "worker*.go"),
    "worker-progress": ("internal/engine/worker_progress*.go", "internal/engine/worker_completion*.go",
                        "settlement*.go", "wait_agents*.go"),
    "worker-stream-recovery": ("internal/engine/worker_restore*.go", "internal/engine/resume_workers*.go",
                               "internal/engine/restart*.go", "internal/provider/worker_model*.go",
                               "internal/provider/resume_model*.go", "worker*.go", "resume*.go"),
}
# Publication shares one specification across several registered case groups.
PROTOCOL_PATHS.update({
    name: ASK_PUBLICATION_PATHS for name, model in MODELS.items()
    if model.spec == MODELS["ask-publication"].spec
})

STARTUP_PATHS = ("cmd/zwai/engine*go", "internal/app/*startup*.go", "internal/engine/restart*.go",
                 "internal/engine/restore*.go", "internal/engine/start_turn*.go",
                 "internal/store/startup_recovery*.go", "internal/store/*turn_admission*.go",
                 "internal/engine/turn_admission*.go")


def changed_paths(base: str) -> set[str]:
    if not base or base == "0" * 40:
        base = "HEAD^1"
    # Treat renamed paths as a deletion and an addition. The old path may
    # still determine which contract needs to be checked.
    base_sha = subprocess.check_output(["git", "rev-parse", "--verify", "--end-of-options",
                                        f"{base}^{{commit}}"], cwd=ROOT, text=True).strip()
    output = subprocess.check_output(["git", "diff", "--name-only", "--no-renames", "-z",
                                      base_sha, "HEAD", "--"], cwd=ROOT)
    return {path.decode("utf-8", errors="surrogateescape") for path in output.split(b"\0") if path}


def scope(paths: set[str], *, full: bool = False) -> dict[str, bool | str]:
    def matches(*patterns: str) -> bool:
        return any(fnmatchcase(path, pattern) for path in paths for pattern in patterns)

    infra = matches(".github/workflows/quality.yml", "tools/quality_scope.py", "tools/test_quality_scope.py", "Makefile")
    release = full or matches("tools/release*.py", "tools/test_release*.py", "internal/release/*",
                              "tools/native_macos_case.py", "tools/test_native_macos_case.py")
    go = full or infra or release or matches("*.go", "go.mod", "go.sum", "Makefile")
    pc = full or infra or matches("frontend/*", "internal/server/*", "internal/engine/*plan*.go",
                                  "internal/engine/start_turn*.go")
    phone = full or infra or matches("mobile/*", "frontend/src/*", "internal/remote/*",
                                     "internal/engine/followup*.go")
    direct_models = {name for name, model in MODELS.items()
                     if model.spec.relative_to(ROOT).as_posix() in paths}
    # A changed shared model config can affect its accompanying specification.
    config_stems = {PurePosixPath(path).with_suffix("").as_posix() for path in paths
                    if path.startswith("models/") and path.endswith(".cfg")}
    direct_models.update(name for name, model in MODELS.items()
                         if model.spec.relative_to(ROOT).with_suffix("").as_posix() in config_stems)
    selected = direct_models | {name for name, patterns in PROTOCOL_PATHS.items() if matches(*patterns)}
    model_infra = matches("tools/model_check*.py", "tools/quality_scope.py", ".github/workflows/quality.yml", "Makefile")
    all_models = full or model_infra
    return {
        "go": go,
        "pc": pc,
        "phone": phone,
        "startup": full or matches(*STARTUP_PATHS),
        "tools": full or infra or bool(direct_models) or matches("tools/*.py", "docs/*", "*.md"),
        "release": release,
        "model_cases": " ".join(case.name for case in CASES if all_models or case.model in selected),
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base", default="")
    parser.add_argument("--full", action="store_true")
    args = parser.parse_args()
    checks = scope(set() if args.full else changed_paths(args.base), full=args.full)
    for key, value in checks.items():
        print(f"{key}={str(value).lower() if isinstance(value, bool) else value}")


if __name__ == "__main__":
    main()
