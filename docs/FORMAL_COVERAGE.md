# Contract and protocol coverage

Each [contract](CONTRACTS.md) links to at least one registered group in
`tools/model_check.py`. TLC checks the state space and assumptions of those
models. The last column names boundaries that still need implementation
evidence. A successful model run alone cannot establish production behavior.

| Contract | TLC groups | Boundary outside the model |
|---|---|---|
| C-001 | lifecycle, idle-work-admission | OS lease and process identity |
| C-002 | continuation-admission, continue-pause, human-continue-target, queued-turn-admission, followup-delivery, plan-mode-admission, project-move, ask-answer, ask-batch, ask-publication, ask-publication-error, ask-publication-external, ask-publication-finish, ask-publication-incomplete | SQL transactions, actual waiter and client transport |
| C-003 | stream, visible-history, rewind-parked, rewind-projection, rewrite-admission, client-turn-progress, manager-commentary | Database and SSE order under real concurrency |
| C-004 | upload-publication | Descriptor identity, path resolution, cleanup and traversal refusal |
| C-005 | local-origin | OS listener, transport, serialized headers, file previews and browser enforcement |
| C-006 | pairlink-lan, phone-watch-replay, phone-roster | Pairing, encrypted frames and real network loss |
| C-007 | inbox-completion | Multi-row membership, page boundaries and cursor advancement |
| C-008 | keyword-repair, stream, task-inbox, legacy-deletion | SQLite migrations, index contents, worker replay and actual crash recovery |
| C-009 | scheduling, consent, wake-backfill, schedule-answer, schedule-fire-admission, one-shot-busy-boundary, schedule-report-final, scheduled-report-loop, scheduled-report-backlog, scheduled-check-correction, scheduled-outcome | Clock, durable writes, parallel tool receipts, model requests and scheduler callbacks |
| C-010 | linux-release | Actual artifacts, signatures and platform distribution |
| C-011 | quoted-payload | Full Unicode strings, ambiguous legacy text and rendered references |
| C-012 | trace-projection | SQLite read consistency, CLI formatting, Trace UI and actual request identity |
| C-013 | direct-responses-history | Picker authorization and actual provider request |
| C-015 | back-dispatch | Real gesture recognition, React mount order and Activity/WebView lifecycle |
| C-016 | inbox-intent | Actual link ownership, RPC timing, saved thread and page focus |
| C-017 | composer-focus | Native keyboard, caret, actual layout, inbox search and accessibility |
| C-019 | concurrency-cap, collection-admission, collection-view, goal-final-wait, worker-progress | Real worker execution and collection receipts |
| C-020 | file-transfer | Filesystem timestamps, actual range bytes, paired RPC and decoder behavior |
| C-021 | task-inbox, task-notice, stream | Database transactions, runtime identity and replay on each client |
| C-022 | work-disclosure | React identity, actual tool payloads, rendered disclosure and DOM Find |
| C-023 | inbox-completion | Visibility and durable read acknowledgements |
| C-024 | linux-host-install, linux-host-recovery, linux-host-data-exchange | Installer, filesystem durability and service restart |
| C-025 | memory-move | Real filesystem aliases, text equality, review evidence and Trace receipts |
| C-026 | project-edit | Native chooser, actual filesystem and React dialog lifetime |
| C-027 | lifecycle, project-move, rewind-parked | Process replacement, checkpoint I/O and elapsed budgets |
| C-028 | vision-input, staged-input, vision-labels | Image codecs, filesystem identity, model transport, preview and OCR |
| C-029 | route, dial-recovery, chat-heartbeats, responses-transport | Provider SDK, timers and transport effects |
| C-030 | gateway-completion, gateway-responses | Real tool execution and wire payloads |
| C-031 | peer-inventory | Guest process enumeration, input and cleanup |
| C-032 | fence-source | Actual grammar tokens, DOM identity and operating-system clipboard |
| C-033 | composer-draft | Multiple scopes, attachment bytes, native value readback and overlapping storage writes |
| C-034 | renderer-recovery, diagram-paint | WebKit process behavior and pixel readiness |
| C-035 | generation-recovery, worker-generation-receipts, worker-stream-recovery | Model middleware and durable event identities |
| C-036 | history-admission, history-receipt | Actual SQLite plans, binding and admission receipts, typed JSON, byte fidelity and publication after recovery |
| C-037 | model-mode | Worker binding and actual resumed request |
| C-038 | project-description | JSON parsing, actual SQL guards and sidebar refresh |
| C-039 | composer-prediction | Model requests, item count, same-turn resets, rendering and actual delivery |
| C-040 | account, device-login, model-mode, capability-admission | Credential storage, host launch and HTTP dispatch |
| C-041 | mcp-call-recovery | Transport sessions and external effects |
| C-042 | side-chat, mobile-side-chat | Real requests and transcript isolation |
| C-043 | installed-skills | Package extraction, content and filesystem ownership |
| C-044 | backup, idle-work-admission, backup-download | Actual browser download bytes, user save location, archive and database rollback |
| C-045 | ios-startup | Packaged script hash and real application boot |
| C-046 | profile-admission | Gateway response bytes, actual model requests, concurrent refresh, tool execution and paired UI |
| C-047 | default-source | First-run config and rendered picker |
| C-048 | speech-capture, speech-playback, streaming-playback, speech-dispatch | Codecs, malformed bytes, real timing and audio devices |
| C-049 | selection-translation | HTTP admission, actual encrypted frames, language and transcript isolation |
| C-050 | task-panel, inspector-registry, panel-instance, panel-ownership, panel-producer, panel-projection, panel-frame, panel-close-ordering, panel-close-delivery, mobile-panel | Renderer isolation and actual patch delivery |
| C-051 | image-recovery | Provider calls, on-disk bytes, decoding, phone storage and rendering |
| C-052 | task-binding | Stable managed ancestors, move and cleanup; filesystem races and real transports require integration tests |
| C-054 | project-distillation, distillation-progress | Model output and committed memory text |
| C-056 | graph-store | Entity normalization and semantic identity |
| C-057 | graph-store, graph-replay | SQL atomicity and replayed payloads |
| C-058 | graph-record | Evidence semantics and actual tool receipts |
| C-059 | graph-delivery, graph-revision | Project merge and store ownership |
| C-060 | graph-revision, graph-picture | Client rendering and database revisions |
| C-061 | trace-projection | Catalog parsing, credential redaction on other outputs, logging and backup |
| C-062 | graph-local-projection, graph-record | Optional writes and real answer latency |
| C-063 | graph-delivery | Frame sizes, offsets and snapshot assembly |
| C-064 | legacy-omission, legacy-deletion | SQLite snapshots, archive bytes, transaction rollback, legacy turn recovery and UI exclusion |
| C-065 | peer-snapshot, upload-publication | Device authorization, source selection, file identity, digest and transfer transport |
| C-067 | live-call, local-origin | Device permissions, WebSocket validation, media timing, native playback and gateway revocation |
| C-066 | conversation-share, local-origin | Durable projection, JSON validation, native file picker, token entropy, cryptography and gateway transactions |

`tools/quality_scope.py` selects groups by changed path, independently of
this index. A path match schedules checks. Refinement needs separate evidence.
Run `python3 -B tools/quality_scope.py --audit-paths` to enumerate tracked and
non-ignored untracked checkout files, excluding deleted files. Each JSON entry
shows the checks and groups selected by a change to that file alone. Empty
groups expose paths without incremental TLC selection. A group with no direct
implementation match returns a nonzero exit. Specs, tests and a full-suite
trigger alone cannot satisfy that check. The unconditional Quality scope
job also rejects a file with neither checks nor selected groups. The JSON
lists both `groups_without_source` and `paths_without_checks`. The source filter is a filename
heuristic. It cannot prove call graph coverage or branch execution.
Use `python3 -B tools/model_check.py --list` for the expected result of each
case. Run `make model-check` for the whole registry. Model bounds and fairness
assumptions live in the registered constants and corresponding specifications.
