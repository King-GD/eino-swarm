"""Select repository checks for the exact Git candidate under review."""

import argparse
from fnmatch import fnmatchcase
import json
from pathlib import PurePosixPath
import subprocess
import sys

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
SPEECH_PATHS = ("internal/speech/*", "internal/server/speech*.go", "internal/config/speech*.go",
                "internal/remote/*speech*.go", "frontend/src/lib/*speech*.ts*",
                "frontend/src/components/app/*speech*.tsx", "mobile/src/lib/*speech*.ts*",
                "mobile/src/lib/gateway-authority*.ts*", "mobile/src/components/*speech*.tsx")
GRAPH_STORE_PATHS = ("internal/store/graph*.go", "internal/graph/*")
GRAPH_VIEW_PATHS = ("frontend/src/lib/graph/*", "frontend/src/store/graph*.ts",
                    "frontend/src/components/app/graph/*", "mobile/src/*graph*.ts*")
DISTILL_PATHS = ("internal/engine/project_distill*.go", "internal/store/distillation*.go",
                 "internal/server/project_distill*.go", "frontend/src/*distill*.ts*")
SIDE_CHAT_PATHS = ("internal/engine/side_chat*.go", "internal/store/side_chat*.go")
LINUX_HOST_PATHS = ("internal/hostrecovery/*", "cmd/zwai/linux_host*.go")
FOLLOWUP_PATHS = ("internal/engine/followup*.go", "internal/store/followup*.go",
                  "internal/engine/start_turn*.go", "internal/store/turn_admission*.go")

PROTOCOL_PATHS = {
    "profile-admission": ("internal/remote/account*.go", "internal/provider/account*.go",
                          "internal/engine/account*.go", "internal/engine/history_tool*.go",
                          "internal/engine/manager_run_setup.go", "internal/engine/mcp_mount*.go",
                          "internal/tools/explore*.go", "internal/tools/tools.go", "internal/server/account*.go",
                          "frontend/e2e/official-profile.spec.ts", "mobile/src/lib/gateway-account*.ts"),
    "history-admission": ("internal/history/*.go", "internal/engine/history*.go", "internal/engine/registry_claim*.go",
                          "internal/store/history*.go", "internal/store/schedule_answer*.go",
                          "internal/store/completion.go", "internal/store/store.go", "internal/server/history*.go",
                          "internal/engine/project.go", "internal/store/projects.go", "frontend/e2e/project-history*.ts"),
    "history-receipt": ("internal/engine/history*.go", "internal/engine/start_turn.go",
                        "internal/engine/turn_admission*.go", "internal/store/history*.go",
                        "internal/store/turn_admission*.go", "internal/store/rewind*.go",
                        "internal/store/completion.go", "internal/store/store.go"),
    "backup-download": ("frontend/src/components/app/settings-backup*.tsx", "frontend/src/lib/backup*.ts",
                        "frontend/e2e/backup.spec.ts", "internal/server/backup*.go", "internal/backup/create.go"),
    "keyword-repair": ("internal/store/search*.go", "internal/store/store.go", "internal/store/replay*.go",
                       "internal/store/rewind*.go", "internal/search/*.go", "internal/engine/backup*.go",
                       "internal/backup/*.go", "internal/server/*search*.go", "internal/remote/thread_search*.go"),
    "live-call": ("internal/provider/realtime*.go", "internal/server/realtime*.go",
                  "internal/remote/account_models*.go", "internal/desktop/realtime_screen*",
                  "frontend/src/components/app/*realtime*.tsx", "frontend/src/lib/realtime*.ts",
                  "frontend/e2e/realtime*.ts", "mobile/src/lib/*realtime*.ts", "mobile/src/lib/gateway-account.ts",
                  "mobile/src/components/*realtime*.tsx", "mobile/e2e/realtime*.ts",
                  "mobile/android/app/src/main/java/com/lubyruffy/zwai/Realtime*.java",
                  "mobile/ios/App/App/Realtime*.swift", "mobile/ios/App/BroadcastExtension/*.swift"),
    "conversation-share": ("internal/conversationdoc/*", "internal/desktop/conversation_file*.go",
                           "internal/store/conversation_export*.go", "internal/engine/conversation_export*.go",
                           "internal/server/conversation_*.go", "internal/remote/conversation_share*.go",
                           "frontend/src/components/app/conversation-*.tsx", "frontend/src/lib/*conversation-*.ts",
                           "frontend/src/store/conversation-export.ts", "frontend/e2e/conversation-export.spec.ts"),
    "local-origin": ("internal/app/app*.go", "internal/app/host_update*.go", "cmd/zwai/engine.go",
                     "internal/server/server.go", "internal/server/terminal*.go", "internal/server/origin*.go",
                     "internal/server/steers_test.go", "internal/server/conversation_export*.go", "internal/server/settings.go", "internal/config/config*.go"),
    "composer-focus": ("mobile/src/components/composer*.tsx", "mobile/src/components/model-picker*.tsx",
                       "mobile/e2e/composer-layout.spec.ts", "mobile/e2e/quoted-goal.spec.ts",
                       "mobile/src/lib/composer-focus*.ts"),
    "task-notice": ("frontend/src/components/app/work-fold*.tsx", "frontend/src/lib/task-message*.ts",
                    "frontend/src/lib/transcript*.ts", "frontend/src/store/thread-history*.ts",
                    "frontend/e2e/task-coordination.spec.ts", "mobile/src/lib/task-message*.ts",
                    "mobile/src/lib/transcript*.ts", "mobile/src/lib/schedule*.ts", "mobile/e2e/walkthrough.spec.ts",
                    "internal/remote/task_message*.go", "internal/remote/log_compact*.go", "internal/server/log_history*.go"),
    "task-inbox": ("internal/engine/task_coordination*.go", "internal/engine/rewind*.go",
                   "internal/store/event_kind*.go", "internal/store/store.go", "internal/store/rewind*.go",
                   "internal/store/task_inbox*.go", "internal/store/completion.go", "internal/remote/task_message*.go",
                   "frontend/src/lib/task-message*.ts", "mobile/src/lib/task-message*.ts"),
    "peer-snapshot": ("internal/peerfiles/*.go", "internal/app/peer_source*.go", "internal/app/peer_tools*.go",
                      "internal/app/desktop_peer*.go", "internal/engine/task_workspace*.go", "internal/engine/desktop_peer*.go"),
    "trace-projection": ("internal/store/trace*.go", "internal/store/store.go", "internal/store/models.go",
                         "internal/store/open_list.go", "internal/store/graph_digest.go", "internal/graph/redact_tool*.go",
                         "internal/remote/clip*.go", "internal/remote/log*.go", "internal/remote/pump*.go",
                         "internal/server/settings.go", "internal/server/*trace*.go", "internal/server/graph_http_test.go",
                         "cmd/zwai/trace.go", "cmd/zwai/cli*test.go"),
    "vision-labels": ("mobile/src/lib/put-chunks*.ts", "mobile/src/lib/stage-files*.ts",
                      "mobile/src/lib/attachments*.ts", "mobile/src/lib/openai-wire*.ts", "mobile/src/components/composer*.tsx",
                      "mobile/src/lib/direct-threads*.ts", "mobile/e2e/direct-image-generation.spec.ts", "frontend/src/lib/paste-image*.ts",
                      "internal/remote/put*.go", "internal/remote/composer*.go"),
    "upload-publication": ("internal/engine/workspace_files*.go", "internal/engine/task_workspace*.go",
                           "internal/engine/engine_files*.go", "internal/engine/upload*.go", "internal/store/store.go",
                           "internal/remote/put*.go", "internal/remote/composer*.go", "internal/server/files*.go",
                           "internal/server/workspace*.go", "internal/app/peer_tools*.go", "internal/peerfiles/*.go",
                           "mobile/src/lib/put-chunks*.ts", "mobile/src/lib/stage-files*.ts"),
    "staged-input": ("internal/remote/put*.go", "internal/remote/composer*.go", "internal/remote/speech*.go",
                     "internal/remote/rpc.go", "internal/remote/pump.go", "internal/engine/followup_delivery*.go"),
    "vision-input": (*FOLLOWUP_PATHS, "internal/engine/input*.go", "internal/engine/image_input*.go",
                     "internal/engine/image_ocr*.go", "internal/engine/turn.go", "internal/engine/rewind*.go",
                     "internal/engine/task_workspace.go", "internal/engine/generated_images*.go",
                     "internal/server/images*.go", "internal/server/threads*.go", "internal/server/composer_draft*.go",
                     "internal/remote/composer*.go", "internal/remote/put.go", "frontend/src/lib/paste-image*.ts",
                     "internal/remote/input_images*.go", "internal/remote/image_chunks.go", "internal/remote/rpc.go",
                     "frontend/e2e/image-input.spec.ts", "frontend/src/components/app/input-thumbs*.tsx"),
    "image-recovery": ("internal/engine/image_generation*.go", "internal/engine/generated_images*.go", "internal/engine/image_recovery*.go",
                       "internal/engine/image_command.go", "internal/engine/resume.go", "internal/store/models.go",
                       "internal/store/image_generation*.go", "internal/provider/image_generation*.go",
                       "internal/server/generated_images*.go", "internal/remote/rpc.go", "internal/remote/image_chunks.go"),
    "legacy-deletion": ("internal/store/legacy_rows*.go", "internal/store/store.go", "internal/store/projects.go"),
    "legacy-omission": ("internal/backup/*", "internal/engine/backup*.go", "internal/server/backup*.go",
                        "internal/store/legacy_rows*.go"),
    "work-disclosure": ("frontend/src/lib/work-fold*.ts", "frontend/src/lib/find*.ts", "frontend/src/lib/tool-view*.ts",
                        "frontend/src/lib/turn-boundary*.ts", "frontend/src/components/app/work-fold*.tsx",
                        "frontend/src/components/app/transcript*.tsx", "frontend/src/components/app/tool-row*.tsx",
                        "frontend/e2e/work-fold.spec.ts"),
    "inbox-intent": ("mobile/src/components/phone-app.tsx", "mobile/src/app*.tsx", "mobile/src/lib/resume*.ts",
                     "mobile/src/lib/use-phone-link-lifecycle*.ts*", "mobile/src/lib/open-thread*.ts",
                     "mobile/src/lib/inbox-refresh*.ts*", "mobile/e2e/walkthrough.spec.ts"),
    "back-dispatch": ("mobile/src/lib/*back*.ts", "mobile/src/app*.tsx", "mobile/src/components/*.tsx",
                      "mobile/android/app/src/*/java/com/lubyruffy/zwai/*Back*.java",
                      "mobile/android/app/src/main/java/com/lubyruffy/zwai/MainActivity.java",
                      "mobile/ios/App/App/BridgeViewController.swift", "mobile/e2e/ios-wait-layout.swift",
                      "mobile/e2e/walkthrough.spec.ts", "mobile/native-project.test.ts",
                      "mobile/android/app/src/androidTest/java/com/lubyruffy/zwai/FilePreviewControlsTest.java",
                      "mobile/e2e/agent-roster.spec.ts", "mobile/e2e/model-refresh.spec.ts"),
    "task-binding": ("internal/config/paths*.go", "internal/engine/task_workspace*.go", "internal/engine/engine.go",
                     "internal/engine/project*.go", "internal/engine/terminal*.go", "internal/backup/task_workspaces*.go", "internal/remote/files*.go",
                     "internal/server/workspace*.go", "frontend/e2e/task-workspace.spec.ts"),
    "fence-source": ("mobile/src/components/markdown*.tsx", "frontend/src/components/app/markdown*.tsx",
                     "frontend/src/components/app/copy-button.tsx", "frontend/src/lib/highlight*.tsx",
                     "frontend/src/lib/use-highlighted-code.ts", "frontend/src/lib/use-copy-feedback.ts",
                     "*/src/lib/copy-text.ts", "*/e2e/markdown*.spec.ts", "mobile/e2e/ios-code-highlight.swift",
                     "mobile/scripts/ios-fence-appearance.*", "mobile/src/lib/theme*.ts"),
    "file-transfer": ("internal/remote/files*.go", "mobile/src/lib/remote-files*.ts", "mobile/src/lib/media-range*.ts",
                      "mobile/src/lib/media-proxy*.ts", "mobile/src/components/file-browser*.tsx",
                      "mobile/src/components/thread-file-links*.tsx", "mobile/e2e/file-*.spec.ts"),
    "memory-move": ("internal/memory/*.go", "internal/engine/review*.go", "internal/server/memory_reclassify*.go",
                    "frontend/src/lib/review-diagnostics*.ts", "frontend/e2e/memory-tidy-partial.spec.ts"),
    "project-edit": ("internal/engine/project*.go", "internal/engine/task_workspace*.go", "internal/store/projects*.go",
                     "frontend/src/App.tsx", "frontend/src/components/app/project-dialog*.tsx",
                     "frontend/src/components/app/workdir-input*.tsx", "frontend/src/lib/workdir*.ts",
                     "frontend/e2e/projects.spec.ts", "frontend/e2e/workdir.spec.ts", "internal/desktop/directory*.go"),
    "project-description": ("internal/engine/project*.go", "internal/engine/manager_run_setup.go",
                            "internal/store/projects*.go", "internal/store/models.go", "internal/server/settings.go",
                            "frontend/src/store/app.ts", "frontend/e2e/projects.spec.ts"),
    "selection-translation": ("internal/remote/selection_translation*.go", "internal/remote/pump*.go",
                              "internal/engine/selection_translation*.go", "mobile/src/components/selection-actions*.tsx",
                              "mobile/src/components/thread-screen*.tsx", "mobile/e2e/selection-actions*.ts"),
    "quoted-payload": ("frontend/src/lib/quote*.ts", "mobile/src/lib/quote*.ts", "internal/engine/title*.go",
                       "internal/store/side_chat*.go", "internal/engine/side_chat*.go", "internal/engine/composer_prediction*.go",
                       "frontend/src/components/app/*quote*.tsx", "frontend/src/components/app/composer.tsx",
                       "mobile/src/components/composer.tsx", "mobile/src/components/thread-blocks.tsx",
                       "frontend/e2e/*quote*.ts", "mobile/e2e/*quote*.ts"),
    "composer-prediction": ("frontend/src/*composer-prediction*.ts*", "frontend/src/components/app/composer.tsx",
                            "frontend/src/components/app/next-step-chips*.tsx", "frontend/src/lib/composer-draft*.ts",
                            "mobile/src/*composer-prediction*.ts*", "mobile/src/components/composer.tsx",
                            "frontend/e2e/composer-prediction*.ts", "mobile/e2e/composer-prediction*.ts",
                            "internal/engine/composer_prediction*.go", "internal/remote/composer_prediction*.go",
                            "internal/remote/clip.go", "internal/remote/kinds.go"),
    "composer-draft": ("frontend/src/lib/*composer-draft*.ts*", "frontend/src/components/app/composer*.tsx",
                       "frontend/src/components/app/next-step-chips*.tsx", "frontend/e2e/composer-draft*.ts",
                       "internal/server/composer_draft*.go", "internal/server/draft_multipart*.go",
                       "internal/store/composer_draft*.go"),
    "inbox-completion": ("mobile/src/lib/inbox*.ts*", "mobile/src/lib/completion-read*.ts*",
                         "mobile/src/components/phone-app.tsx", "internal/remote/inbox*.go",
                         "internal/remote/rpc*.go", "internal/remote/attention*.go"),
    "account": ("internal/remote/account*.go", "internal/server/remote_account*.go",
                "internal/server/model_catalog*.go", "frontend/src/lib/*account-models*.ts*"),
    "capability-admission": ("internal/provider/capabilities*.go", "internal/provider/provider.go",
                             "internal/provider/backoff*.go", "internal/provider/model_policy*.go",
                             "internal/provider/role_chat*.go", "internal/provider/resume_model*.go",
                             "internal/provider/image_ocr*.go", "internal/provider/http*.go"),
    "chat-heartbeats": ("internal/provider/chat*.go", "internal/provider/http*.go"),
    "concurrency-cap": ("gate*.go", "spawn*.go", "worker.go", "swarm.go", "internal/config/config.go",
                        "internal/engine/swarm_limits*.go",
                        "internal/engine/turn_registry*.go", "internal/server/settings*.go"),
    "continue-pause": ("internal/engine/manager_iteration_pause*.go", "internal/engine/iterations*.go",
                       "internal/engine/restart*.go", "internal/server/threads*.go", "internal/remote/rpc*.go"),
    "default-source": ("internal/config/default_source*.go", "internal/config/config.go",
                       "internal/engine/model_roles*.go", "frontend/src/components/app/model-settings*.tsx",
                       "frontend/src/components/app/settings*.tsx"),
    "device-login": ("internal/remote/*login*.go", "internal/server/remote_account*.go",
                     "frontend/src/components/app/settings-remote-login*.tsx"),
    "diagram-paint": ("frontend/src/*mermaid*.ts*", "frontend/src/*markdown*.tsx"),
    "dial-recovery": ("internal/provider/http*.go",),
    "direct-responses-history": ("mobile/src/lib/openai*.ts", "mobile/src/lib/session*.ts"),
    "distillation-progress": DISTILL_PATHS,
    "followup-delivery": (*FOLLOWUP_PATHS, "internal/server/followups*.go", "internal/remote/rpc*.go",
                          "frontend/src/store/*followup*.ts", "mobile/src/lib/phone-turn*.ts"),
    "graph-delivery": (*GRAPH_VIEW_PATHS, "internal/remote/graph*.go", "internal/server/graph*.go",
                       "internal/engine/graph_http*.go", "internal/engine/project.go"),
    "graph-local-projection": (*GRAPH_STORE_PATHS, "internal/engine/graph_local*.go",
                               "internal/engine/graph_replay_local*.go", "internal/engine/turn_events*.go"),
    "graph-picture": GRAPH_VIEW_PATHS,
    "graph-record": (*GRAPH_STORE_PATHS, "internal/engine/graph*.go"),
    "graph-replay": (*GRAPH_STORE_PATHS, "internal/engine/graph*.go"),
    "graph-revision": (*GRAPH_STORE_PATHS, *GRAPH_VIEW_PATHS, "internal/remote/graph*.go"),
    "graph-store": (*GRAPH_STORE_PATHS, "internal/engine/graph_write*.go"),
    "installed-skills": ("internal/skills/*", "internal/engine/external_skills*.go", "internal/server/*skill*.go"),
    "ios-startup": ("mobile/ios/App/App/*", "mobile/ios/App/CapApp-SPM/*", "mobile/package*.json"),
    "linux-host-data-exchange": LINUX_HOST_PATHS,
    "linux-host-install": LINUX_HOST_PATHS,
    "linux-host-recovery": LINUX_HOST_PATHS,
    "linux-release": ("tools/release*.py", "internal/release/*"),
    "manager-commentary": ("internal/engine/manager_answer*.go", "internal/engine/accumulator*.go",
                           "internal/engine/iterations*.go", "frontend/src/lib/transcript*.ts"),
    "mcp-call-recovery": ("internal/mcpclient/*",),
    "mobile-side-chat": (*SIDE_CHAT_PATHS, "internal/remote/side_chat*.go", "mobile/src/*side-chat*.ts*"),
    "model-mode": ("internal/remote/product_mode*.go", "internal/server/product_mode*.go",
                   "internal/engine/turn_admission*.go", "internal/provider/model_policy*.go",
                   "mobile/src/lib/*mode*.ts"),
    "pairlink-lan": ("internal/remote/lan*.go", "internal/remote/host_links*.go",
                     "internal/remote/pairlink*.go", "mobile/src/lib/lan*.ts", "mobile/src/lib/client*.ts"),
    "peer-inventory": ("tools/native_macos_access*.py", "tools/native_macos_resilience_worker*.py"),
    "phone-roster": ("internal/remote/phone_roster*.go", "mobile/src/lib/*roster*.ts", "mobile/src/lib/session*.ts"),
    "project-distillation": DISTILL_PATHS,
    "project-move": ("internal/engine/project.go", "internal/engine/start_turn*.go", "internal/engine/goal*.go",
                     "internal/engine/turn_admission*.go", "internal/store/project*.go"),
    "queued-turn-admission": (*FOLLOWUP_PATHS, "internal/engine/report_admission*.go"),
    "renderer-recovery": ("internal/desktop/recovery*", "internal/engine/desktop_recovery*.go",
                          "cmd/zwai/desktop*.go", "frontend/src/*recovery*.ts*"),
    "responses-transport": ("internal/provider/responses*.go", "internal/provider/http*.go"),
    "side-chat": (*SIDE_CHAT_PATHS, "internal/server/side_chat*.go", "frontend/src/*side-chat*.ts*"),
    "speech-capture": SPEECH_PATHS,
    "speech-dispatch": (*SPEECH_PATHS, "frontend/scripts/check-speech-dispatch.mjs"),
    "speech-playback": SPEECH_PATHS,
    "streaming-playback": SPEECH_PATHS,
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
                            "internal/server/presence*.go", "internal/server/host_update*.go",
                            "internal/server/idle_work_admission*.go"),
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
    "scheduled-report-backlog": ("internal/engine/schedule_report*.go", "internal/engine/schedule_answer*.go",
                                 "internal/store/schedule_answer*.go", "cmd/zwai/schedule_report*.go"),
    "scheduled-report-loop": ("internal/engine/schedule_report*.go", "internal/engine/report_admission*.go",
                              "internal/engine/manager_answer_buffer*.go", "internal/engine/iterations*.go",
                              "internal/engine/schedule_answer*.go", "internal/engine/schedule_tool*.go",
                              "internal/store/schedule_answer*.go", "internal/store/goal_schedule*.go"),
    "scheduled-outcome": ("internal/engine/scheduled_result*.go", "internal/engine/schedule_answer*.go",
                          "internal/engine/schedule_tick*.go", "internal/engine/schedule_completion*.go",
                          "internal/engine/iterations*.go", "internal/engine/turn.go",
                          "internal/store/scheduled_preamble*.go", "internal/store/schedule.go",
                          "internal/store/schedule_fire*.go", "internal/store/goal_schedule*.go",
                          "internal/store/goal_progress*.go"),
    "scheduled-check-correction": ("internal/engine/schedule_tick*.go", "internal/engine/schedule_completion*.go",
                                   "internal/engine/schedule_answer*.go", "internal/store/schedule_transcript*.go"),
    "scheduling": (*WAKE_POLICY_PATHS, "internal/engine/*schedule*.go", "internal/store/*schedule*.go",
                   "internal/server/*schedule*.go", "internal/remote/rpc*.go", "frontend/src/store/*schedule*.ts",
                   "frontend/src/components/app/schedule*.tsx", "mobile/src/lib/schedule*.ts"),
    "schedule-fire-admission": ("internal/engine/schedule_tick*.go", "internal/engine/schedule_fire*.go",
                                "internal/store/schedule*.go", "internal/store/goal_schedule*.go"),
    "stream": ("internal/store/event*.go", "internal/engine/rewind*.go",
               "frontend/src/store/app-stream*.ts", "frontend/src/store/thread-history*.ts",
               "mobile/src/lib/session*.ts", "internal/server/task_panel_events*.go"),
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


def audit_paths(*, tracked_only: bool = False) -> dict[str, object]:
    extra = [] if tracked_only else ["--others", "--exclude-standard"]
    output = subprocess.check_output(["git", "ls-files", "--cached", *extra, "-z"], cwd=ROOT)
    paths = {name.decode("utf-8", errors="surrogateescape") for name in output.split(b"\0") if name}
    cases = {case.name: case.model for case in CASES}
    inventory = {}
    implementation_groups = set()
    for path in sorted(paths):
        if not (ROOT / path).is_file():
            continue
        checks = scope({path})
        groups = sorted({cases[name] for name in str(checks.pop("model_cases")).split()})
        inventory[path] = {"groups": groups, "checks": [key for key, enabled in checks.items() if enabled]}
        source = PurePosixPath(path)
        if (source.suffix in {".go", ".ts", ".tsx", ".py", ".swift", ".kt", ".m", ".js", ".cjs", ".sh"}
                and not source.name.startswith("test_") and not source.name.endswith("_test.go")
                and ".test." not in source.name and ".spec." not in source.name
                and not {"tests", "test", "e2e", "fixtures"}.intersection(source.parts)):
            implementation_groups.update(name for name in groups
                                         if any(fnmatchcase(path, pattern) for pattern in PROTOCOL_PATHS.get(name, ())))
    return {
        "paths": inventory,
        "groups_without_source": sorted(set(MODELS) - implementation_groups),
        "paths_without_checks": [path for path, jobs in inventory.items()
                                 if not jobs["checks"] and not jobs["groups"]],
    }


def scope(paths: set[str], *, full: bool = False) -> dict[str, bool | str]:
    def matches(*patterns: str) -> bool:
        return any(fnmatchcase(path, pattern) for path in paths for pattern in patterns)

    infra = matches(".github/workflows/quality.yml", "tools/quality_scope.py", "tools/test_quality_scope.py", "Makefile")
    # The Windows guest drivers are rendered and validated only by the
    # publisher's native harness tests.
    release = full or matches("tools/release*.py", "tools/test_release*.py", "internal/release/*",
                              "tools/native_macos_case.py", "tools/test_native_macos_case.py",
                              "tools/native_windows_*")
    go_inputs = full or infra or matches("internal/*/testdata/*", "internal/desktop/*.icns", "internal/desktop/*.png",
                                               "internal/conversationdoc/fonts/*")
    offline_inputs = full or infra or matches("evals/*", "tools/native_*.m", "tools/native_*.swift",
                                              "tools/native_*.go.txt", "tools/native_*.ps1")
    go = full or infra or release or go_inputs or matches("*.go", "go.mod", "go.sum", "Makefile")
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
        "go_inputs": go_inputs,
        "offline_inputs": offline_inputs,
        "pc": pc or bool(selected & {"history-admission", "history-receipt", "backup-download", "conversation-share"}),
        "phone": phone,
        "startup": full or matches(*STARTUP_PATHS),
        "tools": full or infra or offline_inputs or matches("models/*.tla", "models/*.cfg", "tools/*.py", "docs/*", "*.md", ".gitignore"),
        "release": release,
        "model_cases": " ".join(case.name for case in CASES if all_models or case.model in selected),
    }


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base", default="")
    parser.add_argument("--full", action="store_true")
    parser.add_argument("--audit-paths", action="store_true", help="report checks and model groups for each checkout file as JSON")
    args = parser.parse_args()
    if args.audit_paths:
        report = audit_paths()
        print(json.dumps(report, indent=2))
        for key in ("groups_without_source", "paths_without_checks"):
            if report[key]:
                print(f"{key}: {json.dumps(report[key])}", file=sys.stderr)
        if report["groups_without_source"] or report["paths_without_checks"]:
            raise SystemExit(1)
        return
    checks = scope(set() if args.full else changed_paths(args.base), full=args.full)
    for key, value in checks.items():
        print(f"{key}={str(value).lower() if isinstance(value, bool) else value}")


if __name__ == "__main__":
    main()
