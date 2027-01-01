# Changelog

All notable changes to this project are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/). GitHub Releases start
at [v0.1.0](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.0).

## Unreleased

### Added

- Phone calls can use the selected account's instructions and request web
  searches and page reads by voice. Review each request on the phone and
  return its result to the same call, even without a connected computer.

- Desktop and web calls use account, personal and project guidance. A compatible
  voice model can request a tool directly. Review the tool and its arguments
  in the call and approve one execution to return the result to that model.

### Fixed

- Live calls now hide disabled models after refresh, even when a phone still has the old default. With no available call models, the call button disappears.

- Desktop and web calls now check for sustained speech locally even before
  the first audio arrives. Interrupted captions are marked. Speaker echo and background noise are less likely to interrupt
  playback. You can still speak over a reply or click **Interrupt**.

- **Subjects and relationships** now keeps supported entries when an excerpt
  also contains an unusable identifier or fails to name both ends of a
  proposed relationship. Trace shows why each unsupported entry was skipped.

- Live calls follow the theme. Desktop and web calls stay in the conversation
  column. Show text to see replies, typed messages and any speech captions
  the call supplies. Live calls no longer upload audio to a second recognizer
  or show transcription progress and errors as chat messages.

- Desktop and web live calls let you reveal microphone names before dialing.
  The local check releases the microphone immediately. If your saved input
  is missing, choose another device or System default before starting.
  Choose a microphone and camera before or during the call. A warning
  appears if a newly opened microphone delivers no signal in its first five
  unmuted seconds. Pauses after speaking leave the controls alone.

### Changed

- In user view the transcript follows new output smoothly and keeps the
  process open while you read it. Thoughts retain their ten-line scrolling
  window. Chinese user view shows **查看最新** for returning to the latest
  message. The default FOFA One light theme uses a neutral light-gray user
  message bubble.

- Web icon buttons default to a minimum 24 px target. Phone buttons and
  single-line inputs default to 44 px at the standard text scale. Disabled
  phone fields now dim like buttons.

- Web project fields now share their input styles. The round send button
  stays dimmed while disabled. Message copy controls have a minimum 24 px
  target on the web, and failed copies can be retried without leaving a
  stale success or error on web and phone responses.

- Settings pages now support keyboard scrolling from the focused panel and
  use a more visible scrollbar thumb in both themes.

- Workbench controls and FOFA button hover states now share an interaction
  foreground token without changing either palette’s colors.

- Desktop and Web insert quotations directly into the composer. Type a
  question after each selection, undo removals and edit quotations inline.
  Dictation follows the current question. Side chat shows its single
  quotation beside the question.
- Soften final answers and brighten unselected sidebar labels in FOFA One dark mode.

- In FOFA mode, both desktop palettes now show browser sign-in progress
  and let you reopen the same verification link without starting over.
  The account menu starts the same flow as the welcome button. Quick approval
  and appearance changes keep sign-in progress visible until the account
  catalog catches up. Signing out
  returns to the welcome screen without opening account details, even when
  the account loads before the rest of the workspace. Sign-in progress and
  the welcome screen stay visible while the desktop catches up after recovery.
  If the gateway rejects a saved device sign-in, you can sign in again
  from the welcome screen even if the cancellation reply was lost. If the
  initial sign-in reply is lost, retrying checks for an existing request
  or restored access before starting another sign-in.

- Long build versions now fit in the app menu. Hover to see the full version.

- On enrolled Macs, the release runner now starts the pinned UTM guest,
  waits for desktop login and stable capacity, checks the guest resolution,
  and runs smoke and recovery in one connection. It verifies cleanup and
  replays the evidence against the same ZIP and session inputs.

- Desktop, Web and paired phones show selection translations as they arrive.
  English selections start with the full Chinese translation, followed by
  an English explanation and a bilingual example when useful. Chinese in
  an example alone can no longer pass as the translation.

- Center the existing introduction in the side chat empty state while keeping the title in the panel header.

### Added

- Live calls on desktop, web and phone support speaking over an answer,
  optional camera and screen sharing together, mute and a minimized view.
  The button appears for signed-in devices with a live model grant.

- [Component usage and examples](docs/COMPONENTS.md) for desktop, Web and
  phone, including the differences between client APIs.

- The phone's PC tabs show each computer's completed unread task count.
  PCs with unread results move to the front without switching the current
  computer. Reading the results restores the usual tab order.

- DuckDB previews show table and result totals on desktop, Web and paired
  phones. Run a read-only SQL query or WHERE clause and turn on **NULL rates**
  to see each displayed column's NULL count and share of the full result.

- **Device settings → Voice input** controls dictation on this phone. New
  and upgraded phones prefer their authorized Gateway even when a paired
  computer turns off dictation. Choose a computer to use its service instead.
  Sending a failed computer recording to the Gateway requires confirmation.

- Phones now open the computer connection flow by default. **Menu → Device
  settings → Show Chat tab** enables direct chat independently on each phone.
  Hiding the tab keeps saved models and history.

- Desktop, Web, paired phones and direct phone chat support `/ocr` with
  one to eight attached images. Copy the original text or add an instruction
  to process it with the conversation model. Retry keeps completed pages.

- Project editors on desktop, Web and paired phones can review agent proposals
  and restore previous instructions. Agent proposals require explicit approval.
  Unversioned direct SQL overwrites are rejected.

- Schedule list and detail responses expose the current result or wake
  conversation and indicate when execution is in progress.

- Open DuckDB files in Files on desktop and Web or Outputs on a paired
  phone. Choose a stored table, inspect column types and page through rows
  without installing a database client.

- Desktop and Web can pin standalone conversations above the Conversations list.
  Each pin keeps its regular list position, and the section folds independently
  of pinned project topics.

- Windows desktop updates install and restart in the app through the same
  confirmation, real download progress and retry controls as macOS.
  The desktop and paired phone share the Windows installer and its lock. If
  Windows is still waiting for the restart after one minute, the old window
  shows how to open the installed executable.

- Android and iOS accept shared text and links in zwai. Select a paired
  computer and project, review the message and start a new conversation.
  Subsequent shares remember the destination.

- Desktop release plans can run selected macOS resilience tests and Windows
  ARM64/AMD64 native checks in UTM, then reuse the verified archives at upload.

- A macOS native smoke queue runs serial isolated cases on one verified
  guest candidate and retains per-round readiness, timing and cleanup evidence.

- `make lint` warns at 900 lines and fails above 1000 for Go and TypeScript
  files, including tests, before type-checking both apps.

### Changed

- Scheduled now shows a task table alongside the usual Conversations list,
  and scheduled result rows in the desktop/web sidebar stay on a single line
  with a clock icon instead of exposing raw schedule IDs. Create a task from
  the header, pause or resume it in the table, and use its menu to run, edit
  or delete it. Run now opens the admitted conversation immediately. Deleting
  a task stops future checks and preserves its conversation, history and
  files. (#4181, #4197)

### Fixed

- External links with a `#zwai-file:` fragment now open their original URL.
  Windows paths containing a named stream no longer produce two unrelated
  file preview links in an answer.

- Relative Windows file paths in completed answers now open a preview on
  desktop, Web and paired phones, including files saved under **Working
  files** when **Results** is empty. The Windows desktop app also offers
  **Download** in the file tree and preview toolbar alongside access to
  the local file in Explorer.

- Windows updates can now restart the engine when Windows allows stopping
  and waiting for it but restricts process queries. The Windows desktop
  now asks compatible engines to exit after saving progress. If the old
  process is still running after 30 seconds, the user can keep waiting or
  choose **Force stop and start new version** in the update window.
  If Windows denies the stop, only the one-time stop helper requests
  administrator permission. Cancelling leaves the update open for retry.
  The original launcher starts the new engine with its existing permissions.

- Cancelling a side question after the model finishes no longer saves that
  answer into the conversation history. A failed history write is reported
  instead of returning an unsaved answer as success.

- DuckDB previews on desktop and Web wait for the rewrite check before
  showing tables from a file that changed during the read.

- The selected phone PC tab stays visible when unread results reorder the
  tabs after a swipe and selection. A connected PC also shows its unread
  count while the gateway's device list is empty.

- On iPhone, tapping a PC tab while searching now switches computers on
  the first tap and keeps the search text.

- Removed the FOFA welcome-only `16px` composer font-size override so the home
  composer shares the `--ui-font-size` content scale with thread and side-chat
  composers, and added a 6px bottom breathing margin above the toolbar while
  preserving the centered empty-box height.

- The composer tools menu list now uses the app's thin scrollbar styling instead
  of the unstyled native scrollbar.

- `/ocr` flags incomplete pages and keeps the full transcript for follow-up
  questions when processing fails. Direct phone chat preserves repeated text
  and stops sending images after an access denial. Rejected first OCR requests
  from a paired phone no longer leave empty conversations.

- DuckDB previews close the reader after each page. Desktop and Web reopen
  the saved file on navigation, so replacing a database no longer leaves
  stale rows or out-of-range reads from the previous file. A detected
  change during a read triggers one automatic retry.

- Desktop and web conversations show live thoughts and tools inline on one
  timeline without a duplicate outer activity header while running. Live
  thoughts stream open with a static brain icon and shimmer, collapse smoothly
  when done or superseded by local/cloud tools unless the reader is scrolling
  or hovering inside the thought body, and keep continued unsegmented
  same-stream thinking below completed cloud tools before folding the finished
  turn into elapsed time.

- Waiting for other conversations to publish events no longer consumes the
  five seconds available to verify and run a history query. This prevents
  a queued lookup from ending the turn and interrupting its workers.

- Desktop, Web and phone account screens show **Sign out** only after
  sign-in succeeds. Phones can cancel a pending sign-in without signing out.
  Cancelling a desktop device replacement restores the original account and
  its sign-out action. An incomplete phone account profile now shows an error
  and allows another sign-in.

- Desktop, Web and paired phone conversations can generate several distinct
  images in one request. Each card keeps its own result across reconnection
  and engine recovery.

- Paired and direct phone chats now show Gateway tool names, public values and
  status together as on desktop. Short progress messages omit the field name.
  Longer public inputs can be expanded without rounding large identifiers.

- C-038 now quotes `F-120` and records implementation evidence, so documentation
  checks accept the project-description contract.

- A deleted model provider id stays reserved until that deletion is saved, and
  a newly added row sends an empty API key, so Discover cannot reuse the
  previous endpoint's stored secret against a new URL.

- Side chat still loads a conversation's saved history when a local answer
  finishes first, and retries that history after a failed read. A pending side
  question is kept when the panel is closed and a new `/side` question arrives.
  Phone history replies apply only to the pairing, task and panel generation
  that requested them. A side-chat append cannot recreate a deleted conversation.

- Gateway hosted-tool turns keep thinking, each cloud-tool batch and the answer
  in the order they ran. Later thinking no longer folds back into the first
  thought after collapse, refresh or phone history. `message_id` still identifies
  the model output; `reasoning_segment` distinguishes incremental paragraphs
  inside that output. A lagged notification consumer still stores the provider's
  complete thought before the tool batch, and a retained worker keeps that
  segment cursor across later manager checks. Older unsegmented history and
  local-tool turns stay as they were.

- Side chat now reuses the main composer card shell without a top divider, aligns vertically with the main composer across FOFA and zwai themes, embeds selected quotes inside the card, honors the model-hiding policy, shows an explicit read-only indicator, and adapts its toolbar on a single row down to 260px.
  Escape dismisses the read-only hint while keeping the panel, draft, quote
  and history intact.

- Replaced the clipped `focus-within` border ring on deep-linked settings rows
  with a brief edge-to-edge wash when jumping to an anchor, and kept focused
  settings inputs free of extra accent borders or outlines beyond the text
  caret.

- Removed auto right margins from the work-record graph toolbar scope selector
  and replay status so wrapped toolbar controls stay consistently left-aligned
  without leaving a wide gap on the first row.

- Each conversation keeps one side chat. Switching away while a reply is
  waiting, or closing and reopening the panel, restores the same questions
  and answers instead of a blank panel.

- Adding another model provider no longer reuses an existing `provider-N`
  id, so a second endpoint is kept instead of overwriting the first.

- Phone conversations now keep the final reply visible and collapse earlier
  replies, thoughts and tool calls together when a turn ends. Tap the process
  row to review the steps in order.

- The work graph shows the full filename again when the pointer leaves
  the panel and returns directly to the same node.

- On macOS, slow CPU sampling now leaves time to save the engine response
  in the local recovery journal before the window exits.

- Windows keeps manual restart instructions visible when the message box
  regains focus after a reload.

- Standalone schedules reuse their surviving results conversation after a failed
  check, preserve their future scheduled `next_run_at` across manual Run now
  executions, and keep their conversation, runs and files when a completed
  schedule is deleted.
- Conversation wakes retain their project when armed or moved. Busy or
  planning destinations preserve the remaining run budget even when their
  state changes after the scheduler claims a recurring check. Resuming overdue
  recurring schedules advances to the next slot, and editing the prompt or
  cadence keeps the existing schedule name.

- The manager can cite earlier short tool results on its first graph write
  even after four newer results. Its instructions clarify how to record work
  outcomes and when a relationship needs two declared subjects. When
  several tools return together, it allows up to 400 ms for the group
  to reach storage before offering citations.

- Work graph updates report up to four citation problems together. The
  agent can correct a finding and a to-do in one retry, with separate
  guidance for missing and repeated quotes.

- Desktop and web tool previews shorten the current task and project paths
  to `./` and `@/` so commands and filenames stay visible. Expanded commands
  and file diffs keep their original paths.

- The expanded sidebar now places a compact `Alpha` superscript badge at the
  top-right of the FOFA One wordmark without clipping or colliding with the
  search button, and the FOFA light sidebar uses the same subtle grey rail
  surface as Settings instead of pure white.

- The desktop launch exit no longer flies the wordmark across the window to
  the sidebar. The wordmark and its `Alpha` badge now fade out together, and
  the cover begins dissolving just before they finish, revealing the workbench
  in place. The badge no longer detaches, and the exit looks the same with the
  sidebar expanded or collapsed.

- Desktop and web conversations keep each question and your answer visible
  while the agent continues working and after the work details collapse.

- macOS 安装包保留旧版更新器需要的 `zwai.app`，并将 Dock 和 Finder 的显示名本地化为 FOFA One。

- Personal chats now use the signed-in Gateway by default for automatic
  titles, input prediction and manual or automatic compression. Functional
  models lists these choices alongside translation even when switched off.
  Explicit model choices take priority.

- In LOCAL mode, personal conversations now use the signed-in Gateway's
  translator by default. An explicit translation choice takes precedence.
  Settings show the current default and restoring it follows Gateway changes.

- Desktop and Web inline message editing now fills the right-aligned
  user-bubble band (`max-w-[85%]`) with composer-matched framing and
  auto-growing height instead of collapsing to a narrow fixed-row box.

- Cloud tool activity now uses distinct icons for in-progress, completed,
  failed and cancelled requests while keeping the theme status colors.
  In-progress local and cloud tool rows both show a spinning indicator in the
  theme's running color.

- Desktop quote comments keep keyboard focus styling and survive input method
  cancellation and provider changes. Selecting text in an opened annotation
  restores message actions on desktop.

- The quote framing model check now verifies that placing a comment before its
  quotation violates the required block order.
- Long model names truncate before the composer controls wrap. When space
  runs out, the actions wrap without overlapping other controls. Overflowing
  inspector tabs move into a `More` menu that preserves status colors.

- Desktop, Web and paired phones explain selection translation failures.
  Timeouts identify the wait and its duration when known. Model service
  errors show safe status information and recovery steps in English or Chinese.

- Quality scope auditing now maps `tools/native_*.ps1` to the offline tools
  checks so tracked native Windows helper scripts do not fail unrelated CI runs.

- Desktop, Web and phone now draw a labeled bar chart and table from
  visible rows when a redaction removed the chart header. This works on
  saved answers without changing the conversation. Phone charts also keep
  the first and last bar groups within the plot.

- Sending a message could stall for seconds while background work records
  repeatedly scanned a long conversation. File checks now share one pass,
  graph reads use a separate connection and stalled turns wait before retrying.

- After a restart, blocked answer checks no longer prompt you to continue
  an ordinary turn when all worker results have been collected or closed.
  The engine remembers the block even if it stopped before saving the notice.

- Changes to Windows guest drivers now run the release harness tests. The
  Quality workflow can finish its file audit and run the selected checks.

- A Mac window now checks for a restart requested from a phone when
  opening an existing update offer. Once the launch is accepted, the
  outgoing engine stops offering the same update.

- macOS no longer offers an in-place update from a temporary app copy.
  Check for updates explains how to reopen the installed app, including
  when a paired phone has already updated a different copy.

- An active Gateway conversation can now survive a brief authorization refresh
  outage. The engine rechecks access before continuing the same turn with the
  tool results it already has. Stop and revoked access still block the next call.

- Home layout checks wait for the sidebar width transition to finish before
  comparing short-window artwork with and without attachments.

- The decision verification regression now checks the terminal safety notice
  for HTTP 403 separately from transient service failures.

- Paired phones recover a missing Retry button from the PC's read acknowledgement
  for the same failure. Retry clears the old error, generation interruptions,
  automatic retry notices and model waits on phone, desktop and Web.

- Blocked answer verification (HTTP 403 / content filter) now uses the unified
  friendly shield safety notice instead of technical verification wording or
  exposing `HTTP 403` in chat. Ordinary turns without pending sub-agents end
  directly with `model_request_blocked` and no **Continue**/**Stop** card;
  turns with retained sub-agents keep the pause card with the shield notice.
  Full blocked-verification receipts remain in Trace and are skipped by phone
  history paging.

- Answer verification now defers immediately on HTTP 403 or an explicit
  content filter. Trace omits upstream error bodies. Desktop, Web and paired
  phones show the reason and keep round limits off verification pauses.

- Desktop, Web and phone chat show one safety notice when a Responses stream
  stops for content filtering. Affected turns no longer offer **Retry**,
  including when reopening a paired conversation saved by an older client.

- Full and project backups skip named pipes, sockets and device nodes and
  report their count separately from symbolic links. A new one-time choice
  skips workspace files that deny read access and lists their paths in the
  format 2 preview. The CLI accepts `--skip-unreadable`. Large trees and Unix
  names containing a colon or backslash use backup format 2. Restoring these
  archives requires a version that supports format 2. Highly compressible
  files can round-trip without relaxing the archive's compression checks.

- With translation enabled, the English selection menu on desktop, Web and
  paired phones now offers **Translate**. Chinese text translates into English.
  English words, phrases and sentences get an English explanation and a Chinese
  reading in context, followed by other applicable meanings and bilingual
  examples. Changing language clears the previous result. Wrapped phone
  toolbars move above the composer when space runs out.

- With answer verification on, scheduled checks can reject a reply that
  only announces work. The incomplete reply stays out of conversation
  history. Three consecutive confirmed failures pause that recurring check
  and show how to resume it. Text-only results still work.
- Automatic checks and **Run now** respect the configured token trigger
  even on models with large context windows. Compression tracks individual
  messages so repeated text cannot hide a recent result or duplicate history.
- The scheduled-check regression now holds two worker requests open across
  both checks so a fast worker finishing normally cannot look like a cancellation.
- Scheduled checks no longer publish an unexecuted tool call printed as
  answer text. The manager gets one chance to send a structured call or a
  text result. A repeat visibly fails the check. Trace keeps the original
  output for diagnosis.
- Cross-desktop phone tests now recognize the optional graph citation on an
  unchanged child answer and reject mismatched or extra content (Issue #248).
- A desktop opening a task on another computer now waits for Pairlink setup
  before sending its first request. The paired-phone Go fixtures use the same
  check, and offline test hosts stop reconnecting at teardown (Issue #248).
- `make test-go` Pairlink LAN direct tests no longer need a real LAN peer or
  macOS Local Network permission: they use a hermetic loopback listener, and
  the host admits a peer from any advertised candidate subnet so multi-homed
  same-host hairpin does not reset the socket (Issue #248).
- FOFA World hermetic tests cover dump argv, two-batch overlap and
  completeness without an installed host CLI. macOS `dyld` stderr no longer
  demotes a proven complete collection to `unknown`; exercising a real CLI
  stays opt-in via `FOFA_WORLD_REAL_CLI=1`. Both test paths now isolate
  Go startup diagnostics from the CLI's progress reports (Issue #248).
- The paired-phone side chat test waits for the main turn's question and
  matching tool call before comparing history. A late main-turn event could
  otherwise make `make test-go` report an unrelated side chat change.
- Resizing the desktop window keeps unfinished quote comments. Conversation
  Find reveals matching quotations and comments. Long quotations no longer
  crowd later comments out of the latest task preview in side chat.

### Added

- PC 端选中对话内容加入对话时，可通过选区旁的悬浮输入框为每条引用添加评论。桌面草稿和已发送消息以计数标签收起引用。手机保留原来的内联引用流程，并可读取桌面消息中的评论。发送协议在 `<selected_text>` 后按需附带 `<selected_text_note>`，兼容旧消息。

- Trace shows model finish reasons, Responses status, request IDs and
  whether a structured function signal reached the model adapter. Older
  calls keep their original unknown state.

- 桌面端和 Web 端可选择对话消息，在本机导出 PDF 或 Markdown。登录支持分享的网关后，可核对内容并明确确认，生成有期限的只读链接，之后可在账号菜单撤销。

- 已配对的手机现在可以检查并确认 Windows 版 zwai 更新。电脑会校验适用的 x64 或 ARM64 安装包并重启，手机重连后可查看升级结果。
- 已配对的手机可在菜单里检查 Mac 上的 zwai 更新，核对主机和版本后确认升级。Mac 校验安装包并重启应用，手机重连后可查看恢复进度和结果。

- 项目记忆评测新增两项离线复核，使用历史代码重算冻结版本号和请求超时。复核区分文件正确、任务按时完成和错误覆盖。

- 项目记忆评测可对照同一历史任务在普通运行、规划、退出和批准实施时的实际交付，列出每次严重误判所在的行或字段。

- 项目记忆对照试验在 macOS 上可单独冻结进程采集方式，核对每次清理前后的进程身份。第十五轮报告保留清理超时、预演对照和错误决策，未变更默认设置。

- 电脑和手机端的网关朗读设置显示音色名称和男声、女声等标注。默认、中文、英文三行都能直接试听和停止，保留原来的音色选择。手机账号模式下可从用户中心设置授权的朗读音色。

- 项目记忆的历史任务对照评测增加预演、退出规划和批准实施的检查。单列跨会话表现、严重误判和完整模型用量。可用两个历史版本的原始权限检查独立复算预演题的答案。

- 项目记忆复盘和提炼支持保留原文的补充与例外。笔记按版本追溯来源，较早的证据不能覆盖较新的记录。开启相关项目上下文后，智能体可以按标题查阅完整专题，用旧笔记原文找到当前版本。电脑和手机端的工具摘要隐藏查阅时使用的旧笔记。

- 普通目标会记录验收清单。电脑和配对手机可展开查看条件、数量、依据和下一步，重新打开对话后仍能查看。

- Paired phones and PCs report bounded LAN failure codes to their own hub
  so operators can correlate the two observations without task content.

### Changed

- **Device settings** on phones now groups interface language, Chat visibility
  and available voice preferences. LOCAL also includes Models, personal speech
  and authorized Web tools. Open it from the menu or User center. Changing
  language keeps the current draft. Completions arriving under either sheet
  stay unread.

- Desktop and Web open scheduled-task creation and editing in a dialog with
  daily, weekday, weekly, monthly, interval and one-time plans. Editing a
  prompt keeps the task name and next run. An existing custom Cron expression
  stays editable, and the dialog retains the draft during saves and after a
  refusal. Calendar plans and next-run times use the engine’s time zone when
  available, and finished tasks show their destination.

- Desktop and Web group file attachments and tool switches in the composer’s
  add menu. The tool pane fits smaller windows, and Tool settings waits for
  pending switches to save before opening.

- 项目上下文没有找到能放入提示的记录时，会用中英文关系别名补查已合并的图谱。补查保留原始关系和来源，不合并记录。

- 小改动只做针对性测试，通过后提交并推送到 `main`。发版前对最终候选版本执行完整测试流程。

- 桌面端与 Web 端工作区源码文件预览改为复用 `CodeBlock` 与 Shiki 语法高亮（补充 `jsonc`、`jsonl`、`ndjson` 等后缀映射，超长单行或超大文件保持完整纯文本），默认保留缩进并横向滚动，消除窄栏下折行导致的空行与缩进错位；共享 Shiki 高亮配色切换为 `one-light` / `one-dark-pro`，提升 JSON 键值与各类 token 的明暗区分度。

- 桌面端和 Web 端的网关工具行直接显示单独的 `progress_message` 文案，省略字段名。单个参数的行内显示上限从 96 提高到 120 个字符，多行或多个参数仍可展开查看。
- 「设置 → 记忆」只保留一个常用开关。启用后，可展开「高级设置」或直接搜索复盘、召回、归档及用量选项。关闭再开启会沿用原设置。
- 启用记忆的项目现在默认按任务召回知识。选中的内容会发送给对话模型，可在「设置 → 记忆 → 高级设置」关闭召回。配置中明确保存的关闭选择继续生效。旧版可能省略关闭值，缺少该项时升级后需重新关闭。
- 开启相关项目上下文后，智能体阅读小型 CSV 时可逐条核对表中整数与项目笔记中的数值。没有适用的整数对照时，三列及以上的表格可逐行显示每个值对应的列名，减少相邻字段混淆。原始文件和读取记录保持不变。
- 实验性项目上下文标明原文覆盖范围，按原文排列完整文档和位置明确且包含标题的选段。在剩余空间中提示先核对适用对象，分开判断不同结果。代码块里的同名标题不会带入其他章节的条件。
- 相关项目上下文在检索预算不足时保留首条结果，其余同分记录优先放入较短的完整内容。

- Desktop and Web omit the direct-chat badge from drafts and saved conversations outside projects.

- 专题查阅工具提示智能体对每项决定分别核对触发条件、前提和例外，依据充分后停止搜索。

- 实验性项目上下文在请求明确提到单个已召回的标题时，可用剩余空间补充该节原文，保留原有结果和字符预算。

- 桌面端应用更新提示从对话顶部横幅改为侧栏底部极简图标，点击展开单行确认气泡，下载与安装期间在图标上直接以环形进度展示真实状态。
- 目标只剩等待子智能体时，可等结果或用户指令到达再请求模型。自动续跑连续两次操作和结果相同会提示换方法，第三次仍无变化就暂停。
- 目标进入新阶段后，主智能体为当前会话安排的后续检查可沿用新的指令。检查时间和手动标题保持原样。

- Desktop and Web move search beside the sidebar logo, widen the search dialog for longer titles and keep appearance and language switches in Settings.

### Fixed

- macOS 桌面端移除左上角的检测色块和遮罩，改用顶部低对比度信号验证本轮绘制，减少缩放或弹窗导致的误重载。窗口采样不可用时，空白或旧的 WebKit 截图也不能确认健康或触发接管。(`F-115`, `C-034`)

- 修复自动压缩后丢失 Gateway 托管工具分析结果的问题。摘要模型可读取带有效正文的已完成工具回执。已完成的云端 Agent 回答按调用拼接后单独保留，数字和口径可通过 Trace 序号核对。过长或缺少开头的回答仅保留原文位置，推理和空状态不进入摘要。#249

- 工作图谱可以识别放错位置的待办更新、带独立证据的内嵌主体和部分被转成字符串的数组。证据编号更短，引用错误时会指出具体位置，并在来源已核实的情况下返回可选原文片段。
- macOS 本地运行 `go run ./cmd/zwai desktop` 时使用 `FOFA One.app` 作为缓存包名，让 Dock 显示名与窗口标题一致。

- 在任务中途关闭记忆后，主管和子任务不能再打开已挂载的技能或项目主题，拒绝的读取不增加技能查看次数。只关闭相关上下文时仍可查阅技能。
- 主管等待模型回复时，如果你关闭记忆或移走会话，迟到的笔记和技能操作也会被拒绝。原项目和新项目都不会收到这次写入。
- 项目记忆复盘在排队后和写入前核对会话归属与当前设置。关闭记忆、移动会话或删除项目后，迟到的回复不能再往原目标写入。关闭自动复盘仍可手动复盘。

- 笔记复核会提前标明失败的工具结果，拒绝把失败或未完成的操作作为成功依据。项目全文提炼也检查整条回执，从断点继续时同样生效，仍可引用独立的成功结果。

- 关闭工作图谱时，普通历史查询保留当前任务要求的回答格式。明确请求来源报告时仍校验引用。

- 桌面端首次启动时，登录页不再遮挡应用菜单。侧栏收起或展开时都能在登录前检查更新，对话仍需登录。#243

- Windows 换版时，即使仍有进程保留旧引擎的句柄，启动器也能识别它已经退出，继续启动新引擎并恢复任务。#243

- Windows 的主智能体和子智能体使用系统自带的 PowerShell 执行命令，无需安装 Bash。中文输入输出使用 UTF-8。默认超时为 30 秒，包含 PowerShell 启动时间。前台命令结束或取消后会清理本次启动的子进程。#243

- 恢复 Windows 两种架构的 Go 测试编译和全仓静态检查。新增主智能体和子智能体实际执行 PowerShell 的回归测试，并按模型收到的错误字段校验 Windows 工作目录。#243

- Windows 的 amd64 和 arm64 压缩包现在都包含带应用图标的桌面程序，双击 `zwai.exe` 时不再额外打开命令行窗口。#243

- Windows 检查更新会查找匹配当前架构的安装包。更新提示分开展示替换说明和「下载 ZIP」按钮，点击后由系统浏览器打开下载地址。#243

- macOS 后台验收测试分别核对启动器和实际运行的驱动，避免 Python 切换执行程序时误报。取消测试仍要求进程身份完全一致并确认清理完成。

- 配对手机发送、插入或移除排队消息前会核对版本。电脑改过内容后需重新选择。旧版电脑无法核对时，手机保留消息并提示更新。

- 网页发送、插入或移除排队消息时核对选中的版本。其他窗口修改过的内容需要重新确认，清空队列也会保留确认期间新增的消息。

- 网页收到同文消息时不再自动删除仅限规划、带附件或来源模式不明的队列项。清理普通副本会核对原版本，插入失败也会保留排队内容。

- 配对手机在规划消息或文字回答发送失败后，保留草稿和规划限制。切到智能体或文件再返回也不会改成普通发送。可在电脑上恢复规划，或丢弃草稿后重新输入。

- 在主管读取前取回一条规划消息，停止并退出规划后，草稿仍保留原回合的限制。

- 把队列中的规划消息取回输入框后，刷新或编辑都保留原来的规划限制。若另一窗口在此期间修改了排队内容，旧窗口不会删除新版。

- 在规划中点击回答下方的建议，保存草稿期间退出规划曾会让建议进入执行模式。现在保留点击时的限制，被拒后可返回规划再发送。

- 电脑在规划中发送普通消息被拒后，刷新页面再发送曾会把同一份草稿当作执行请求。现在会保存规划限制，可返回规划后发送，或删除草稿另发请求。

- 在电脑上编辑历史消息时切换规划模式，旧编辑可能覆盖后续记录和等待消息。现在会在替换前再次核对，拒绝后保留原记录和编辑草稿。规划中打开的编辑需回到规划后重发。

- 手机从规划画面发送、插入、回答或重发历史编辑时，若电脑已退出规划，会保留输入并提示恢复规划。旧版电脑不支持这项检查时会提示更新，手机不会自动改为普通发送。

- 开启相关项目上下文后，如果检索片段跨过了未显示的章节标题，会在剩余空间中提示哪些段落可能不属于前面的标题。已有原文和检查提示优先保留。

- 在服务器接收消息时从另一端退出规划，原来可能把消息交给可写的主管。现在发送、排队和插入都会保留接收时的规划限制。

- 桌面和 Web 端点击「新对话」、使用快捷键、从命令面板或项目内新建时，首次发送才会在侧栏新增会话。刷新后仍可回到原草稿，继续使用选好的模型、思考强度和附件。若保存时恢复了规划限制，会保留草稿并停止创建会话。已有的空会话保留原样。#238

- 启动恢复测试在检查剩余任务数前等待调度和图谱扫描结束，避免把正常的后台检查误报为恢复未完成。

- 回放测试在展开思考详情前检查实际开合状态，同时覆盖正常消息分页和按事件分页时的工具结果恢复。

- 定时任务与过程折叠测试使用各自已保存的会话，避免新建草稿后把任务绑定到其他会话。

- 跨会话设置目标的测试增加了发送前后的状态核对，确认原会话进入规划后，目标指令也带有规划限制。

- 首页测试会等到服务端确认清除已发送的草稿后再关页，避免下一项测试误读为上次发送中断。

- 对话导航测试通过滚轮回到顶部，同时检查滚动位置和高亮的回合。

- 在运行原生恢复测试前，GitHub Actions 会给执行该测试的 macOS 环境安装 Go，避免因系统未预装编译器而中断。

- 修复桌面端重试测试在 CI 中被跳过却显示成功的问题。现在会核对实际执行结果，验证迟到的重试回复不会影响新出现的暂停操作。

- 窄窗口下的图谱测试会先读取已经出现的文件名，避免提示框挡住下一次鼠标移入。
- 手机端工作记录测试会核对小图上实际绘制的节点名称，避免将正常显示的名称误判为错误，或在画布还没绘制时通过。

- 主管答完后还没读到的规划补充会排在其他待发送消息前面。如果此时退出规划，补充内容会留在队列中。移除等待中的图片不会影响原消息的图片。

- 规划中排队的消息在停止、退出规划或批准其他计划后不会自动获得写入权限。电脑和配对手机会保留消息，提示回到规划模式后再发送。缺少原始模式的旧队列行也按此处理。

- 修复部分 Responses 服务在生成结束时重新分配工具调用 ID，导致任务中断并提示重试的问题。每个已确认的工具只执行一次，结果按服务端最终 ID 回传。工具名、参数或调用归属冲突时仍会停止执行。

- 删除会话时，确认框最多显示 48 个字符的会话名，过长时保留首尾。长网址自动换行，避免操作按钮超出弹窗。原会话名不变。

- 生成计划或等待回答期间保存的人工修改会保留。根据旧草稿生成的提案及其重试都不能覆盖新版。
- 桌面端更新气泡改用浮层 Portal 与自动定位，修复超宽提示被右侧对话区遮挡的问题；本地开发构建手动检查更新时改为中性短提示，不再报红错或显示无意义的重试按钮。
- 工作记录图谱的节点悬停提示改为锚定在被悬停节点附近并限制在图谱区域内，不再飘到左侧遮挡对话正文。
- 规划页只执行点击时核对过的草稿。其他窗口先保存了新版时，本次执行会停止并刷新计划。编辑和保存期间隐藏执行按钮，保存失败后保留未提交的文字。
- 仅安装手机端依赖时，TypeScript 也能解析共享 Markdown 组件的依赖，手机端可独立构建。
- 修复任务失败后点击「重试」、执行途中再重启引擎时，旧错误导致任务停止的问题。恢复时会保留原回合和已完成的工具进度。
- 长回答末尾的「下一步」选项会优先出现在推荐中，按原顺序每项一条，剩余位置再补充其他建议。
- Desktop and Web keep pending images and workspace files together inside the composer, in selection order, with bounded internal scrolling. Dragging files over the composer leaves the draft and existing attachments visible without resizing the box. On the home screen, the greeting and composer top edge stay anchored while drafts grow downward, and FOFA's static home earth keeps a stable size while softly dimming and hiding suggestions until the draft is cleared.
- 定时检查和“立即运行”连续提交相同报告时，系统会核验已收到的结果，避免模型持续调用报告工具。同一轮重复指定相同周期会保留原定检查时间。升级时，仍待核验的连续相同报告只发布一次，原始回执保留。
- 启用相关项目上下文后，主管和子智能体同批查阅专题并提交文件时，先返回原文，拒绝本次文件写入或编辑。提交计划和改动笔记、技能也要分开发出。
- 实施计划时只采用会话中已保存的草稿。首次保存失败后残留的文件不能用来启动执行。
- 计划模式保留任务附件的实际位置。主管按指定目录交付文件，未指定时使用默认结果目录。要求直接返回机器可读内容时，提示主管省略额外的 Markdown 标记和解释。
- 规划时停用截图工具，防止仅查看资料时创建目录或保存图片。新增本地工具需明确标记为可只读使用，才会在规划中开放。
- 跨电脑助手在规划时可以查看历史和列出文件。工具说明只展示当前能用的操作，执行阶段才提供文件导入。
- 进入规划时，之前已发出模型请求的子智能体在调用工具前也会核对只读限制。已经开始的操作不会自动撤销。
- 批准实施时，用获批的计划正文查找相关项目记录。新实施回合会核对批准的正文，恢复时发现草稿已被替换会停止执行。
- 计划实施结束后，后续提问和新摘要不再重复收到自动生成的执行指令。用户引用的原话与先前结果仍可查阅。

- 计划实施失败后，普通重试接口不能把旧批准当作新的用户请求。重新核对草稿后仍可明确批准执行。
- 规划失败后，退出规划再重试不会直接执行原请求。重新进入规划可以继续原回合。已保存的规划子智能体在后面的检查中恢复时仍受只读限制。
- 重启恢复规划中的子智能体时，保留只读限制。无法确认子智能体所处模式时，只允许查看任务面板。
- 规划时仍可查看其他任务、收件箱和已有等待，不能给其他任务发消息或调整定时任务。获取规划状态失败时，主管会在发出模型请求前停止。
- 退出规划后保留草稿，只有明确批准的执行回合会收到执行指令。规划时主管和子智能体只读项目笔记和技能。处理其他请求或执行计划时，已暂停的目标不会被模型工具改成完成或阻塞。
- 终端同时指定规划和目标且没有单独任务时，优先发送规划请求。独立终端的子智能体在规划模式下同样只读，附加参数的执行命令不会批准草稿。

- 阶段完成、子智能体结果尚未收取、验收回执缺失或最后一次本地检查失败时，目标不会提前结束。
- 模型服务短暂故障不再被计为空转。连续三轮恢复失败会单独提示原因。恢复时重复执行近期相同写操作前需要先核实结果。

- 电脑端的用户消息、追加指令和压缩简报支持 Markdown。计划可展开阅读，也可切换到源码编辑。
- 电脑端和配对手机会渲染提问卡片和跨任务消息中的 Markdown。手机也能查看排版后的计划，从侧聊回复预览任务文件并返回原草稿。
- 电脑端和配对手机的侧聊回复在流式输出和完成后都会渲染 Markdown，支持加粗、表格和代码块。提问和引用保留原文。

- On Windows 11, the native title bar now matches the sidebar at launch
  and when the theme changes.

- Paired phones can return to local TLS after a failed initial connection
  or a Wi-Fi interruption without disconnecting the encrypted relay. A PC
  update request still waits for a confirmed relay route.

- Web 备份在准备下载链接或触发下载失败时也会释放临时 URL，避免持续占用备份文件所需的内存。
- 项目历史查询在同一快照核对会话归属，拒绝过期范围和无法无损显示的原文。报告和继承回执被改写时撤销对应写入，避免编辑重发丢失原轮次。
- 托管账号刷新会拒绝重复的权限字段、无效 UTF-8 及不合规的窗口和长度，撤下旧档案并停止目录发现。
- 会话搜索会补齐缺失的关键词文档和全文同步触发器。索引更新失败后可在下次打开时重试，整库与项目备份保留原文并排除待修复的关键词文档。
- 本地写请求和终端连接统一校验浏览器来源。通配监听和继承的非回环监听不再提供本机浏览器及文件管理器操作。
- 手机编辑引用时，发送操作随键盘上移，关闭模型与思考面板后光标回到原引用。移出按钮后松开和其他指针的取消事件不再混淆。
- 独立任务通信核实发送来源和收件游标后才报告成功。协作消息在重载、收起执行过程和静默日程结束后保留来源提示。
- 跨电脑接手任务时，来源端校验每次读取的文件块。快照被替换、到期或来源服务重启后，旧传输无法继续读取。
- 命令行和手机回放旧图谱事件时，先隐藏凭据再截短正文。Trace 按对话和轮次一起查询，避免一次查询中混合不同版本的事件和模型调用。
- 上传遇到同名链接时另存新文件。写入或登记失败时，电脑只尝试清理本次创建的文件。桌面互传在写入时复核文件摘要。
- 手机发送保留文件名首尾空格。直连聊天能按扩展名识别通用类型照片，不再把 JPEG 标成 PNG。
- 图片发送和草稿保存拒绝无法解码的图片。新保存图片被替换后不会进入预览、OCR 或后续模型请求；缺失原图的重发不再截断旧对话。
- 配对手机提交混合附件时，图片验证失败不再提前创建对话、修改模型或写入普通文件。图片读写和清理拒绝已被链接替换的托管目录。
- 手机上传后对话已被删除或投递参数无效时，电脑保留本次连接上的上传，拒绝写入附件。
- PC 恢复生图任务时不再仅凭完成标记报告成功。新图片保存原始字节摘要，导出或手机分块读取时拒绝已替换的文件。
- 整库和项目备份不再夹带被跳过对话的旧项目工作记录。旧记录清理失败时，备份停止发布，直接删除对话或项目则回滚。
- PC 对话查找不再被隐藏工具抢走首个命中。成功生图不再多出空工作折叠，生图失败保留可展开的错误标记。
- 手机手动进入对话再返回收件箱后，断线重连不再把刚离开的对话重新打开。
- 手机返回不再因模型选择器和版本提示交错关闭而跳过弹层或被旧弹层拦截。Android 不再因页面未就绪或过期回复而误退出。

- Managed task creation, file views, terminals and project cleanup no longer
  follow pre-existing links in managed parents into unrelated directories.
- Phone previews and downloads reject inconsistent file chunks. Media seeks
  retain the original root, and leaving a listing stops further page requests.
- Desktop and phone code blocks preserve lines that highlighting would alter,
  handle unusual language tags and ignore stale copy feedback.
- Memory tidy rejects linked notes and skill paths before deleting a source.
  Memory writes no longer truncate files through occupied temporary names.
- Project edits no longer overwrite settings left untouched in the PC form,
  commit before directory preparation succeeds, or close a reopened dialog.
- Manager description updates reject ambiguous targets and non-chat origins,
  and invalidate open project lists on success.
- Switching phone links or providers clears stale translation results and
  releases the Translate button. A matching cancellation before reply
  publication suppresses an already computed answer.
- Literal quote and request tags no longer move text between annotations
  and the message body during replay, draft editing or title generation.
- Next-step suggestions respect whitespace, quotes and attachments on PC
  and phone. Phones retire stale suggestions on compaction and failure retry.
- Retrying a failed pre-send draft save no longer leaves the composer locked.
  Saving again preserves the input without sending the message.
- Edits made while the composer saves or clears a sent draft survive the
  original message's acknowledgement and remain editable.
- Delayed phone inbox pages no longer roll back a newer unread completion
  received while refreshing or loading more conversations.
- PC/Web and phone speech streams discard buffered events after cancellation
  and recognize CR-terminated completion even without another network read.
- Quality checks map each contract to model groups and each group to
  implementation paths. The scope job flags files without checks. Streaming
  playback joins the suite, and abnormal TLC exits fail validation.

- After rapid theme switches on desktop or Web, the latest choice keeps its
  own save retries if the engine is temporarily unavailable.
- Desktop and Web carry cached themes over after the engine finishes restoring.

- When conversation search fails, the desktop and Web command palette matches
  local conversation titles and uses IDs only to open the selected conversation.

- English selection translation on desktop, Web and paired phones uses nearby
  prose to explain a word in context before other meanings and bilingual examples.
  Sentences get a full translation first, with brief notes where helpful.
  The desktop menu keeps longer results within the window.

- Automatic work graph recording now pairs results within the completed turn
  before paging. Large parallel tool runs could previously exhaust every page
  deadline and leave the task pending.

- Task side chat answers directly or uses one batch of read-only lookups, then
  streams a fresh answer. Desktop, Web and paired phones replace any provisional
  preview as soon as the final answer starts.
- Desktop and Web use the Trace panel to copy the turn ID. The duplicate
  title bar button has been removed.
- Protocol-only changes select the relevant TLC current, fault and witness
  cases. First publication runs the complete TLC suite on the release source.
- Desktop and Web apply the saved language and palette as soon as settings
  arrive. The Projects sidebar waits for a successful listing before showing
  its empty hint.
- Engine idle exit waits for admitted requests, terminal writes and data
  transfers. A late restart waits for the exiting holder to release its lease.
- Backup and restore recognize a conversation whose terminal state is still
  being written. An explicit skip-active backup omits that conversation.
- A Continue or Stop decision targets the pause displayed on desktop, Web or
  a paired phone. Delayed decisions cannot answer the next pause.
- Desktop Retry acknowledgements preserve newer turn progress. Phone history
  can still replay older events while the current manager controls follow
  their own event order.
- Schedule ticks preserve newer edits and commit their cadence and run receipt
  together. Automatic and manual fires honor the saved count and end time.
- A one-shot remains due if a conversation becomes busy during preparation.
  An engine restart before turn admission leaves the wait eligible to fire.
- Goal continuation and scheduled checks commit their input before becoming
  recoverable. A failed start retains the schedule error without leaving a
  running turn.
- Paired phones keep the latest follow-up queue across RPC replies and live
  updates. Restoring or backing up the host blocks queue deletion. On PC, a late
  plan implementation acknowledgement cannot reopen a finished turn or replace
  the current conversation's status.
- A deleted conversation cannot regain vectors from an in-flight embedding.
  Opening or restoring a library removes orphaned search vectors. Concurrent
  refreshes share one workspace scan at a time.
- First uploads for finalized macOS, Android and Windows worksets require the
  exact native-accepted installer. Invalid receipts refuse publication.
- An Escape that cancels IME candidates no longer clears a restored command
  draft.
- Desktop and Web builds compile again after removing a duplicate transcript
  search property.
- Semantic work-graph citations keep the full original event digest, so clipped
  passage windows stay available after write instead of being marked unavailable
  immediately.
- Hosted Responses `web_search_call` / `file_search_call` / `code_interpreter_call`
  receipts become graph sources only when they carry actual returned output
  fields, not query/input or status-only metadata.
- Gateway `tool_result.v2` frames up to the 32 KiB result payload limit are
  admitted (with envelope room); other tool event frames keep the 16 KiB bound.

### Added

- Desktop and Web adopt FOFA One branding (window/page title, favicon, expanded
  and collapsed sidebar artwork with light/dark variants, and macOS desktop app
  icons decoupled from mobile launcher slots). The FOFA home page shows a static
  horizon earth image with CSS pulse beacons, loading only the active theme's
  image.
- Desktop and Web persist the light/dark/system theme choice in `config.yaml`
  (`ui.theme`), so desktop relaunches on a fresh loopback port keep the chosen
  theme while carrying over legacy `localStorage` choices once via
  `theme_if_unset` without overwriting an already-saved theme.
- A skippable modal `<dialog>` desktop launch animation, skipped automatically
  on recovery and under reduced motion. While open it keeps the workspace
  behind it inert against focus, clicks, IME input, paste, and app shortcuts,
  and updates its wordmark if the saved theme differs from the system theme.
  Click, Escape, Enter, or Space dismisses it; held dismissal keys keep
  dropping repeats by physical key `code` until released (while a fresh press
  clears the guard if `keyup` was lost).

- A project can keep long-term knowledge separately from prompt notes.
  **Relevant project context** selects whole paragraphs, skill summaries and
  cited, confirmed records from manual graph merges by default.
- Work records show confirmed subjects, leads and to-do progress on desktop and
  phone. Review details on desktop identify source events shared with the task
  graph. Automatic review receipts include queue and execution times.
- Formal checks cover schedule admission, one-shot recovery, idle exit,
  human pause ownership, and Retry and Watch ordering.

- The Quality workflow checks merge candidates with isolated build and test
  jobs. Startup, paired browser and formal checks run for affected changes.

- Work-graph sources include Gateway-hosted tool results when the completed
  `builtin_tool` receipt carries a citable body (`tool_result.v2` / `result`, or
  Responses `mcp_call` output). Managers can cite that original text into
  grounded subjects and relations; completed status alone still does not invent
  graph rows, and chat keeps showing only the public tool lifecycle.
- Project memory shows when notes were created, updated, activated and viewed.
  Sort by time or usage, and optionally archive inactive, low-use generated
  notes on a daily schedule.
- Work records automatically capture supported file and Web receipts from new
  turns and show the status of evidence-backed to-dos.
- The manager can wait for a worker result or new instruction without sending
  repeated model requests while the worker is still running.
- Standing goals can require a successful, current workspace check declared
  with `/goal --verify`.

### Changed

- Work graphs show names automatically when space permits for up to 8 nodes
  in the sidebar or 30 in full screen. Hovering a visible ring or fold badge
  gives its name priority, even at the edge of the canvas.

- Repeated model requests can reuse the rendered task digest. Unchanged
  desktop project graph polls can reuse the displayed snapshot.

- Desktop and Web render cloud tool summaries as compact rows. The process
  border is removed, with a left guide for child-agent details.
- Desktop and wide Web windows (`>= 1120px`, where the side panel docks beside
  the conversation) now preview workspace files in a non-blocking multi-tab
  workbench inside the right-hand **Files** panel instead of a modal dialog,
  keeping the conversation and composer usable side by side; narrower windows
  (`< 1120px`) open an independent full-screen preview modal. Single-click
  opens or reuses a preview tab immediately, double-click or pinning keeps
  multiple tabs open, and arrow keys move focus and selection between file tabs.
  A toggleable split file tree renders beside the preview whenever panel width
  is at least `520px` (hiding automatically when clamped narrower), and the
  toolbar adds scope-aware `@path` composer citation and full-screen expansion.
  Citations preserve the directory selected when a project file was opened. The
  docked panel reserves space for the conversation. Exiting full-screen preview
  or closing a file with a focused control keeps keyboard focus inside the
  workbench. The native desktop app offers **Show in file manager**, and Web
  mode offers **Download**.
- Settings uses one content column, grouping rhythm and control alignment across
  every category, with section glyphs beside the existing text names. Optional AI
  features switch inline; voice input and read aloud expand in place and stay on
  when their settings are collapsed. The category rail reports saving, saved and
  unsaved changes for the newest draft, and the Models page names the active
  conversation's effective model.
- Settings shows localized tool titles ahead of their stable tool IDs, and
  backup, model and editor controls keep one width and reach a narrow window.
- Multiple-choice questions show the recommended option first, with a
  localized parenthetical label and a short reason.
- Account details show the avatar, account name and connection state together,
  and the account menu marks each action with an icon.
- The account portrait's triple-click mode entry asks first and names the target
  mode, so a stray gesture cannot switch the whole app.
- Open verified goals show check progress in the goal strip. The completion
  notice opens the original verification command and output on Desktop, Web
  and paired phones.
- The Chinese Work records graph labels tables, columns and indexes “数据结构”.
- Work records match the EASM canvas and legend interaction: each subject kind
  appears as white artwork inside its disc and as round kind buttons in the
  keyboard-navigable legend, node names (`2`-line wrap), open-branch `−` fold
  badges and cross-branch relation arrows appear on hover, the root subject
  wears double concentric rings with a glow, each node pair draws at most one
  straight canvas line while all recorded relationship names live in details,
  and disconnected groups appear separately. Kind menus hide a kind
  (re-attaching visible children to their nearest visible ancestor and
  remembering prior merges) or merge kinds into star-shaped folded `+N` groups
  around the root with a member detail card and hover-reveal of real ties; a
  root-only kind stays fixed and switching graphs resets folds.
- A reply that consists of a current schedule confirmation can be verified
  directly from its tool receipt and saved schedule.
- The conversation title bar leads with the conversation name, followed by the
  project or direct-chat label. The jump list numbers the turns and highlights
  the current turn.
- The side panel folds below 1120 px and the conversation list below 1040 px.
  Widening restores the previous layout.
- User bubbles follow the active palette and theme. Process rows give clearer
  hover feedback, and answer files have a distinct surface and keyboard focus.

### Fixed

- Work records hang every subject group from a task anchor again, so a later
  round's subjects that have no relationship to earlier ones no longer float
  apart on the canvas. The anchor is the graph's fixed root (**Current task**
  or **Project graph**), drawn as a deep indigo disc with a clipboard icon. Each
  group, including a lone subject, joins it by one dashed scope line at its most
  connected subject. Scope lines are not stored relationships, and every
  subject kind can now be hidden or merged. Hiding or merging a kind re-hangs
  what it hid from the anchor with the same dashed line, so a legend action
  never turns membership into a solid relationship arrow.
- The phone stays on the selected computer's page when switching computers
  times out and offers Retry connection beside the error.
- Retry on a failed turn replaces that turn's chat error segment instead of
  stacking prior error cards, generation-interruption notices and continue
  notices after each click (Issue #209).
- A late desktop or Web Retry acknowledgement preserves the retried turn's
  completed or failed status and its continuation notice.
- The Subjects and relationships button uses the same outline as the other Work records actions.
- Work records keep recorded relationships, evidence styles and to-do highlights
  when kinds are grouped. An unverified link cannot fold an unrelated branch,
  and a wrapped legend leaves room for the graph below it. Keyboard activation
  moves focus into kind menus, and Android Back closes the menu first. For a
  pair of subjects, verified evidence now takes priority over unverified history
  even when the verified arrow only appears on hover. Links to retracted
  subjects stay dim on hover and after grouping or hiding a kind. Graph updates
  preserve subsequent pan and zoom gestures. Hover labels keep their wrapping
  width when zoomed out, and fold badges count the actual members of merged
  groups and retain subjects whose kind is switched off. Android Back returns
  from a relationship correction to the full-screen graph before returning to
  Work records.
- Paired phones can find and open conversations by indexed desktop history,
  including matches outside their loaded inbox pages. On iOS, one tap opens
  a search result while the keyboard is visible.
- Keyword search finds messages at both ends of long conversations.
  Opening an older database repairs search documents that may have been cut off.
- Conversation search and indexing keep using the embedding model configured
  in Settings when you switch the conversation model, including when you switch
  chat to a personal provider and keep embeddings on Gateway.
- Paired inbox refresh removes deleted and archived conversations from
  expanded pages and moves conversations to their current project.
- File search notices direct workspace additions and deletions. Paired phones
  restart file pagination when a directory or search result changes mid-read.
- Paired phones show the microphone and read-aloud controls for the selected
  desktop catalog when the phone's own Gateway account grants those roles.
- A desktop window that cannot start a browser for an external link says so and
  leaves the address on screen to copy.
- Long conversations use less engine memory during briefing refresh, memory
  review and goal continuation. Ordinary history reads skip old recovery
  checkpoint bodies, and briefing refresh scans newly recorded events.
- Paired phones load large task lists, conversation history and files over
  the same authenticated LAN connection as smaller task traffic. Encrypted
  relay remains available when the direct connection fails.

- The iOS app stays open when a broken pipe generates `SIGPIPE`. The device's
  unified log records the signal's code locations for diagnosis.
- Gateway model retries recheck authorization after a catalog outage during
  cooldown. When a scheduled check exhausts its retries on transport errors,
  the failed turn and run retain the transport reason. (Issue #208)
- Side chat includes the saved message behind a text selection, even when
  newer messages have pushed it out of the recent transcript preview. (Issue #206)
- Cancelling a paired-phone side reply keeps its question editable.
- The task-panel source tool tells the agent that a new map collection replaces
  the displayed results.
- Work records skip agent-created process documents in task workspaces during
  recording and replay. Existing process nodes no longer crowd task and project
  views, and their original tool receipts remain available.
- The Desktop composer preserves the typed hyphens and quotes in `/goal --verify`.
- Oversized queued drafts no longer stall an active phone watch or crowd an
  updated verification result out of its frame.
- Paired Linux host upgrades can clone Synology Btrfs directories whose
  extended attribute size query counts names that the actual listing hides.

- Same-LAN phone↔PC pairlink prefers a punched UDP direct path when reachable,
  instead of staying on the hub relay. The phone chip and Settings → Phone
  show distinct direct/relay icons; RPC replies follow the live path after an
  upgrade. (Issue #203)

- Output-limit interruptions on Desktop/Web (including Linux server builds)
  and paired phones offer a way to raise `swarm.max_completion_tokens`. A
  generation that stops for `output_limit` without automatic recovery links to
  Settings → Swarm, and phones can save the host cap through
  `get_completion_limit` / `set_completion_limit` before Retry or continuing.
  (Issue #202)

- A worker result stays available when a human interrupts the manager after the
  wait prepares its result and before the manager accepts it.
- Managed Gateway request-log failures with an unknown outcome stop without
  resending the model request. Desktop and Web Trace retain the safe attempt
  details.

- Responses storage failures with an unknown or committed outcome stop without
  resending the model request. Desktop and Web Trace retain the safe refusal
  details for troubleshooting.

- Work records recover complete graph writes when a provider encodes JSON
  arrays as strings. The model can select verified evidence passages directly.
  Repeated refusals suspend graph writes for the current evidence while
  the task continues.

- Paired phone conversations offer Retry on the latest eligible failed turn.
  The PC continues that turn with its saved input and completed work.

- Linux host installation supports systemd 219 and kernels without `openat2` when
  guarded path access is available. Older Btrfs volumes recover interrupted
  data-directory moves. Without pidfd, stop the old launcher before the first
  installation.
- Opening a conversation no longer reads restart-checkpoint payloads. Desktop,
  Web, phone and the live stream keep the checkpoint sequence with an empty
  body. Trace and recovery still use the stored text. The message-history
  roster uses the same identity rows as the raw log.
- Desktop and Web wrap an intermediate answer inside an open execution
  process. A long shell line no longer widens that grid and clips the prose.
- The Desktop and Web composer keeps the model picker available after switching
  to Local. Long model names truncate within the toolbar.
- Workers on eligible model routes retry one confirmed HTTP/2 peer reset from
  the interrupted model round, retaining finished tool results and the original
  interruption in Trace.
- Ordinary turns publish verified progress after collecting a worker's result
  and explicitly resuming its next generation. The successor keeps running
  in the same turn. Desktop, Web and phone clear a candidate's waiting notice
  when its answer check succeeds on retry.
- The desktop worker-completion regression opens the folded process after
  reload to verify that automatic collection stays resolved.
- Voice settings drawers keep their width limit in the redesigned Settings.
- Scheduled findings keep their source notice visible when the execution
  process is folded.
- Desktop and Web find question titles and text in pending forms and find
  submitted answers in the conversation.
- Desktop and Web keep an accepted question closed while unrelated worker
  events arrive, and show a new question or a restored unanswered wait.
- Desktop and Web find matches in loaded conversation details while keeping
  deferred history on demand. Completed turns show elapsed time in their
  completion row when there is no elapsed-time disclosure.
- Find reveals matching tool names and loaded historical thoughts. Final
  answers retain their file list and start control across interleaved reviews,
  and the file list includes Markdown reference links.
- Work-record corrections retain exact selections from final answers that
  display a referenced-files list.
- Desktop and Web collapse the process when a continued turn finishes, even
  if its earlier failure details were opened. The final answer stays visible.
- The cloud tool notice keeps its icon vertically centred when the detail
  wraps to a second line.
- New GitHub repository roots and clone addresses share a code repository node.
  GitHub issue and file pages keep their URL type.
- Editing and resending commits the history cut and the replacement input
  together. A refused write keeps the previous conversation, and desktop and
  Web reopen the editor with the unsent text.
- Paired phones resume watch from the last stored event and keep newer live
  updates when the initial snapshot arrives late. Desktop, Web and phone
  rewind remove deleted turns from live and paged history.
- Queued messages survive a refused turn start and stay queued when a new
  turn is already awaiting an answer. A delayed automatic drain leaves a
  stopped successor's queue available.
- A history report rejected during turn admission leaves no visible turn or
  report marker in the conversation.
- Human questions accept one answer for the current turn and call. Parallel
  `ask_user` calls cannot replace an active question, and delayed acknowledgements
  keep later questions available.
- A planning mode change prevents an in-flight turn from starting with an
  older tool set. Implementation uses the saved plan it accepted and retains
  its identity after restart. A failed admission leaves newer planning edits intact.
- After an invalid scheduling classification, the retry can cite numbered
  source passages from the same answer. The engine retrieves the original
  text before checking the persisted plan. (`C-009`)
- The final-answer classifier extracts concrete schedules claimed for this app.
  Observations about external automation can stay in the answer without extra
  quote extraction. When the checker still fails, the final message explains
  that the answer could not be published. (`C-009`)
- Desktop, Web and paired phones show the last check time for a recurring
  wait after it runs. Manual and watched checks keep their conversation
  output when the report has no findings. Unattended empty checks stay quiet
  after successful completion.
- Desktop and Web expose first-byte and stream idle limits under Settings →
  Swarm. Both timeout messages link to the corresponding local Agent setting.
  A retry uses the saved limits when it opens a new model client. A paired
  phone's PC timeouts sheet displays any active local Agent overrides.
- Work records connect each visible group through the task on the canvas and
  keep the complete file path in node details. Old generated directory chains
  are filtered on read. Historical links without verified sources are marked
  separately on the canvas.
- The last automatic goal continuation keeps waiting for a still-running
  delegated generation instead of asking for another click after the ordinary
  collection wake has been used. An already-open card for that same generation
  settles on recovery. Finished or mixed results still pause for a person.
  (`F-150`, `C-019`)

- Ordinary turns deliver a same-turn answer after repeated invalid scheduling
  verification responses. Desktop and phone keep format diagnostics in Trace.
- An ordinary turn restored from a legacy schedule-verification pause can
  publish its replacement answer even when the checkpoint carries the previous
  candidate's markers on reasoning or tool messages.
- Paired phones offer both task graph actions and a single dropdown for
  switching between the current task and project graph.
- Keep the empty scheduled-check correction allowance across engine
  replacement. Its receipt commits before a corrective model request starts.
- Keep the worker invocation number on model start, early failure and
  interruption receipts after resuming the same worker.
- The Work graph preserves the selected theme’s panel corners.
- Gateway conversations accept empty Responses heartbeats and keep the latest
  idle deadline. Desktop retains hosted-tool receipts and the original failure
  after a stream interruption. Negotiated hosted requests end on a first-byte
  timeout without posting a second copy.
- Phone-direct Gateway chat handles a missing terminal as incomplete, releases
  a completed stream immediately, and preserves final answer or reasoning text
  supplied only in the completion snapshot. Protocol fallback requires an
  explicit compatibility rejection.
- Work graphs distinguish vulnerability nodes from IP addresses. A top-right
  legend shows the colors for the node kinds drawn in the current graph.
- Personal model catalog refresh is transactional: any still-matching discovery
  failure refuses the whole refresh and leaves every listed catalog unchanged.
- Graph replay supports local replay, basic text enrichment and detailed
  enrichment. Unrecognized modes are rejected.
- Removed the unused batched `DecidePredicates` API that disagreed with
  `DecidePredicate` on official-source selection, and deleted the unused
  MCP `ToolAliasConfigs` helper in favor of `RegisteredToolsNode`.

- Desktop and phone conversations display Gateway-approved tool aliases, parameter previews, and progress as each tool runs.
- Paired phone conversations display the Gateway's hosted tool timeout and retain completed tool activity in the transcript.
- After collecting a successful worker result, the conversation host can make one tool-free attempt to finish a reasoning-only reply.
- Scheduled checks keep an independently verified final answer when an earlier
  private report has an unsupported scheduling claim.
- A model dial timeout before the transport obtains a connection can recover
  with one bounded reconnect in the same request.

### Added

- Up to three next-step suggestions after each PC reply, shown as clickable
  chips under the latest idle answer (and cleared once the conversation moves
  on). Clicking a chip dispatches slash commands like the composer or sends
  plain text via explicit queued delivery while preserving durable uncertain
  send state; the empty input's placeholder still offers the first suggestion
  for Tab. A skeleton holds the row while suggestions are generated, and
  Pairlink projects the plain-text first item for paired phones.
- Configure separate Chinese and English voices in the Read aloud model
  settings. A selection uses the detected language for all its segments and
  falls back to the default voice when a language choice is unset.
- Select saved conversation text to add or correct a task relationship on
  desktop, Web or a paired phone. Work records also offers editing, withdrawal
  and undo without a model call.
- Work records offers **Subjects and relationships**, which displays named
  subjects before looking for explicit relationships. **Enrich from text** remains available for corrections
  to existing relationships and to-dos.

- Skill evaluation can compare frozen catalog variants and audit recorded
  task reads by catalog and revision. Maintenance reads leave task usage counts
  unchanged.

- Stream supported audio and video in workspace previews on desktop, Web and
  paired phones. Play starts reading the file and seeking requests the needed
  byte range. M4A opens in the audio player and the original file remains downloadable.

- The official Linux Web launcher offers to enable paired phone updates. After
  local confirmation, it registers and starts the systemd service while
  keeping the existing data directory and phone pairing.
- Paired Android and iOS phones can check and confirm updates for an official
  Linux archive installed with its systemd boot service. The host verifies
  the matching release, saves unfinished tasks, and reverts to the previous
  version if the initiating phone cannot confirm the isolated trial.
- A desktop or paired phone conversation can direct its computer to continue a
  named project task from another authorized desktop on the same account. The
  acting computer reads the source history and files and carries out the work
  in its current local task.

- The work-graph picture has its own model check, separate from the write
  protocol. A phrase is not a node, and a real subject linked only to a phrase
  stays visible. Separate models check that ordinary answers are independent
  of graph coverage and that commits and clears advance the revision.
- Added model checks for graph owner changes, delayed panel reads, and
  admission and receipt scoping during conversation replay.
- Paired phones can edit and resend a previous user message. Resending keeps
  its original images and quotations, replaces the following conversation,
  and starts a new response from that point.
- The work graph records an account, a table (one table, column or index) and
  a file or directory as their own kinds. An account is the login; a host
  glued to that login is refused, so the host stays a separate subject.
- Work records replay supported file and Web tool results incrementally with
  original evidence and zero model calls. **Enrich from text** uses the
  selected model only when explicitly requested.
- Text enrichment generates source-specific proposals in original turn order.
  Trace records why it split a batch or retried an excerpt.

### Fixed

- Work records text enrichment gives an individual answer excerpt one
  format-guided retry when the model returns unparseable JSON.
- Work records keeps replay and text enrichment disabled while either request
  is pending or the conversation is running, even after switching tabs.
- Replaying a task into the work graph keeps the picture in one connected
  component. Files link up through parent directories, and each file or page
  links to the task's replay anchor. Replay reuses the committed anchor after
  an interruption and adds missing links to older direct pairs.
- Final-answer recovery no longer treats an empty tool-free manager round as
  success: `RunConfig.FinalAnswerOnly` returns `ErrEmptyFinalAnswer`, and a
  human collection renewal cannot clear a recorded `reasoning_only_final`
  receipt. Restore of a saved visible candidate with that receipt continues
  verification without another manager round.
- Settings can manually disable the last personal LOCAL provider after a
  third-party Gateway login. Account catalog rows keep the switch usable, an
  all-off personal list stays off across save/load, and catalog refresh no
  longer re-probes or rewrites a disabled endpoint. (#192)
- Work graph writes use short references for completed tool results. Source
  reads accept a result limit, and desktop and Web transcripts show both the
  mode and limit in the collapsed tool row.
- The graph write tool asks the model to include links with their subjects and
  citations in the same call. Its kind guidance distinguishes IP literals from
  physical addresses.
- The graph adds short evidence references to the matching tool results in the
  model request so the model can cite them in its first write.
- New graph subjects containing an IP literal under the physical address kind
  are stored as IP subjects.
- Show Chinese titles and descriptions for built-in tools in desktop and Web
  settings and the composer tools menu. Tool groups and settings search also
  use the Chinese labels.
- MCP tools whose registered names truncate a long remote spelling still accept
  a model call that restores the full middle segment with the same hash. The
  advertised wire name stays unchanged. (`F-176`, `C-041`, #183)
- Third-party Gateway delegates display their published thoughts, tools and
  answers in separate areas in desktop and phone conversations. Concurrent
  calls keep their own activity, including when they share a display name.
- The macOS recovery proof build includes its signing test when invoked
  through a symlinked checkout path.
- Desktop and Web show immediate feedback after Stop and catch up with the
  engine when the live stream misses the cancellation.
- Read aloud, dictation and other auxiliary model calls follow the selected
  conversation's Gateway source. Third-party presets keep their billing
  confirmation, and direct Gateway requests use the Gateway's own quota.
- PC conversations keep a Gateway-hosted MCP failure on its original turn,
  without automatically resending billable work.
- Phone-direct Responses keep a Gateway error on the original request once
  the Gateway has accepted it.
- Phone-direct incomplete replies show an error beside any partial text,
  including after reopening the conversation.
- Phone-direct Search and Fetch follow the selected Gateway model source when
  switching between a third-party preset and Gateway models.
- Phone-direct chat continues with the same model when cloud search or fetch
  is declined for insufficient balance. The failed tool shows the reason.
- The phone composer keeps the Model and Thinking controls available through
  a tap so their pickers open even if the editor loses focus first. Tapping
  a managed model shows its name and who controls the selection.
- Paired phones download long work-record snapshots across bounded frames,
  even when a small graph has long to-do results or evidence. Replies carry
  the host data generation so the phone can verify the displayed snapshot.
- Credential-free backups securely erase removed graph attribute values from
  the archived SQLite pages.
- Phone-direct Responses conversations can send follow-up messages after a
  previous assistant reply, including after reopening the conversation.
- A cloud Web tool that times out before receiving HTTP headers now leaves a
  failed tool result and lets the phone's direct conversation continue.
- Work records refresh when switching graph scopes, including scopes at the
  same revision. A clear confirmation is bound to the shown task graph.
- Graph replay preserves pending questions and planning graphs, and records
  each completed source round with its own tool receipts. If a turn's graph
  recording allowance cannot be saved, the original answer is published.
- Capped evidence histories retain fresh citations. Graph reads handle large
  sets of citations and keep an old citation unavailable when a later turn
  reuses the event sequence. The exposure eval checks actual connectivity.
- A same-kind lead linked to a confirmed subject stayed current when the link
  was written the other way, or when that lead was only named on the link. The
  host now retracts it without a version and without replacing its attributes.
- A stored subject whose only link ended at a phrase disappeared with that
  phrase. The phrase stays off the graph and the subject stays on it.
- Pointing at a work-record node showed its name twice: once on the canvas
  and again in the graph library's hover tooltip. The canvas name is the
  only one.
- The work-record graph in the side panel keeps a minimum height, so a long
  to-do list scrolls instead of squeezing the picture away.
- A turn that used tools and then answered without writing the graph now waits
  once, in that same turn, for one `update_graph`. The answer is kept if that
  call writes nothing. The host still does not invent the subjects.
- Replaying a conversation into the graph gave each round only four model
  calls, so the round stopped with "exceeds max iterations" while it was still
  recording. A round now uses the manager's iteration cap.
- The work graph no longer draws a plan, a phrase or an explanation as a node,
  and it refuses to store one under `other`. A name with a space is a phrase. A new subject is stored only as an end of
  a link, apart from the single subject of an empty graph, and a subject with
  no link is not drawn. The panel can open the graph full screen;
  the side panel names a node when it is pointed at.
- Graph tool calls and results no longer keep credential values in stored
  events, the transcript or backups. The model still receives a value from its
  by-id read. Redaction covers repository URL userinfo, edits that supply only a
  subject ID, and recovery checkpoints. A backup that skips a conversation drops
  shared rows it touched, including rows another conversation later changed.
- A refused `update_graph` no longer leaves the first part of the batch behind.
  The in-progress to-do is a temporary picture; the official write is one
  transaction, and a refusal writes nothing.
- The phone compares the graph owner as well as the revision when polling.
  Desktop keeps newer invalidations received during a failed fetch and retries a
  missing revision once. Filtered reads and phone snapshots exclude transient
  desktop previews. Replaying an `update_graph` receipt leaves the unrecorded
  result count unchanged.
- An external schedule observation needs a verbatim operator witness in its
  own quote before it can bypass verification against local scheduling state.

### Changed

- Desktop and Web chat localize recognized Gateway tool titles, query
  descriptions, built-in tool names, and wait outcomes. Configured
  parameterless aliases (including account/audit and sub-agent aliases) render
  title-and-status-only cards without parameters or collapsible tool input.
  Trace retains the published receipts. Gateway cards put the title,
  description and status together, with failure details below and a red cloud
  icon on the standard card background and border.

- Desktop and Web Work records use one dropdown to switch between the current
  task and project graphs.

- A graph-enabled manager can choose to save reusable findings using completed
  tool receipts. A compact write schema and a receipt lookup support this
  choice from the first model request. Answer delivery remains independent,
  and Work records retains local replay and semantic enrichment.

- Updated the Go engine and desktop runtime dependencies and refreshed the PC
  and phone UI stacks, including chart rendering, Markdown and the test runner.
- Updated the iOS and Android Capacitor runtime to 7.6.11. The iOS startup
  adapter still validates the same bridge-script bytes before navigation.
- Worker, planning, and terminal requests now reflect the tools available to
  those roles and modes.

- Work records, graph tools and replay now use the current task's graph.
  Desktop, Web and paired phones can explicitly merge it into the separate
  project graph and switch between the two views. Existing shared records
  remain available in project scope.
- Cross-desktop task continuation runs in a dedicated sub-agent. Its final
  result returns to the ordinary conversation while source history and file
  inspection stay in the sub-agent context.
- Grouped six optional AI functions under Models with one configuration drawer
  per function. Fresh installs enable automatic naming and opt in separately to
  suggestions, graph recording, translation and voice. Naming follows the
  Gateway title model or LOCAL default conversation model. Graph history stays
  readable with automatic recording off.

- The default single-request output cap is 64,000 tokens. Saved positive
  values still apply after an upgrade.
- A successful graph write returns the subject ids and a link count instead of
  every link, and the kind list on the tool no longer repeats each kind's
  prose, so each later model call carries less.
- A graph write no longer refuses a batch because a new subject repeats its ref
  as an id, a link end is prefixed with `ref:`, or a subject carries an
  attribute its kind does not declare. Those are repaired or omitted, and a ref
  from an earlier write in this process still resolves. A subject or to-do id
  that the host did not mint (no `sj_` / `td_` prefix) is treated as a new one,
  an empty `own_tool_call_ids` is the same as omitting it, and a named tool call
  that never happened falls back to citing the caller's real results. The
  omitted-attribute list is deduplicated. The `app` kind is named "Product or
  app" so a product is not filed as `other`.
- The graph tool definitions and guidance are shorter (parameter prose, the
  read tool, link/evidence extras), which cuts the per-call cost of keeping the
  graph on. Evidence given by hand is an external address; the model cites its
  own tool calls with `own_tool_call_ids`. The exposure and query evaluation
  prompts say the input files are in the workspace root, and the exposure prompt
  names the task `results` directory for its answer.
- A newly finished to-do is shown in progress and then marked done by the host
  in the same graph write, so the model does not spend another call only to
  flip that status. Guidance also says each distinct thing is its own subject.
- A graph write that links a lead to a confirmed subject of the same kind stores
  that lead as retracted. Two leads, or two confirmed subjects, stay as written.
  The digest lists current subjects separately from retracted ones, and the
  guidance tells the model not to hand the same check to a second worker.
- The exposure and query acceptance tasks allow 20 minutes. A finished graph was
  being cut off at 15 minutes while the model was still checking the deliverable.
- A graph write with no usable evidence cites the caller's own completed tool
  results instead of refusing the batch. A later call that repeats the title of
  a to-do still in progress settles that to-do. The query-extraction task asks
  for one current statement and retracted earlier ones.
- The working-graph guidance records to-dos first and the findings in one later
  call, and a corrected identity is a new subject linked to the retracted one.
  The digest no longer asks for a graph write per tool result. Eval checks for
  the exposure and query tasks read the task `results/` deliverable.
- Work records and the project Knowledge base are replaced by one work graph.
  The model records what the work is about (subjects and links) and keeps an
  ordered to-do list; the host stores it and never decides what a to-do is.
  The turn is not blocked at its end for an incomplete graph; the number of
  unrecorded tool results appears in Trace instead. Memory distillation now
  covers project Memory only. See [Work graph](GRAPH.md).
  (`F-131`, `F-132`, `F-133`, `F-141`, `C-037`, `C-054`, `C-056`, `C-062`)
- Compatibility: legacy Nuwa, work-record and Knowledge/Wiki tables stay on
  disk, are not imported, shown or sent to the model, are still deleted with
  their conversation or project, and are still carried and filtered by backups.
  The phone project RPC still accepts and ignores the `nuwa_*` fields. The older
  `work_ledger` and `knowledge` settings keys are ignored. A turn that started
  in Nuwa mode before the upgrade ends with "the Nuwa mode was removed" when
  continued, retried or recovered after a restart. (`C-064`)
- Worker model binding and the explicit stale-model recovery stay; the
  contract that also covered Nuwa orchestration now covers only those.
  (`F-141`, `C-037`)

- The FOFA palette now restyles components through tokens the components read, instead of global overrides outside the cascade layers. A class passed by a caller (for example a round voice button) keeps working under FOFA. Palette tokens moved to `frontend/src/styles/palettes.css`. zwai keeps its colors; its tooltips take the translucent glass described below.

- Under FOFA, the context-usage hover card uses the ordinary dark tooltip instead of a bordered solid panel, its ring icon has no hover slab, and a card waiting on your answer keeps a neutral border with the orange heading.

### Fixed

- Opening or closing the side panel by hand applies to that conversation only; switching conversations returns to the automatic open/close instead of keeping the panel pinned everywhere.

- Settings no longer restyles every menu and dialog in the app while it is open; only the menus and dialogs Settings itself opens take its style.

- The composer tools menu is only as tall as its content, up to 320px, instead of always filling that height.

- Switching between the composer's model, tools and thinking menus keeps the focused frame instead of flashing back to its resting border.

- The Chinese sub-agent wait count now says it counts successful finishes, matching the English.

- External scheduling observations can be published despite an incorrect scope
  quote. Application schedule claims still require exact quotations and
  current persisted evidence. Desktop/Web and phone now distinguish invalid
  verification responses from failed requests when deferring an answer, and
  Trace retains the final attempt's structured failure reason.
  (`F-150`, `C-009`)

- Projects created or renamed from a paired phone now appear in the open
  desktop and web sidebars without a page reload.

- Force-graph nodes in the Work records panel were not clickable because the
  graph library's hit-testing needs an explicit `nodePointerAreaPaint`; the
  canvas now declares one. Found while writing the desktop end-to-end test.
  (`F-134`)

- The native window-corner cover test expects the colour actually painted at the sampled corner, which is the title bar rail when the sidebar is open.

### Removed

- EASM no longer creates portraits, collects asset data automatically or accepts
  new updates. Saved portraits and their charts remain available to view.
  Removed unused portrait styling and the obsolete collector input.

- The Nuwa project mode (planner/executor model split, `nuwa_*` project
  fields, verify and fix budgets), the work-record ledger (`record_work`,
  `read_work`, `/api/threads/:id/work*`, phone `thread_work`) and the project
  Knowledge base with the Wiki graph build (`/knowledge*` routes,
  `read_knowledge`, `record_knowledge`, phone `project_knowledge*`, the `wiki_*`
  distillation fields and the Knowledge global setting) are gone, along with
  the swarm-library capabilities only Nuwa used (recursive delegation,
  verification admission and the worker tool scope). Their features and
  contracts (`F-136`, `F-138`, `F-139`, `C-053`, `C-055`) leave the current
  lists and are not reused. Legacy data is kept as described under Changed.
  (`C-064`)

- PC and Web no longer scan or show local Claude, Codex or Cursor tasks, even with old enabled settings. Paired phones receive no local task data and hide the entry when connected to older hosts. This retires `F-223`, `C-014` and `C-018`. (`F-220`, `C-006`)

### Added

- Work graph: the tools `update_graph` and `read_graph`, a bounded digest on
  every model request, `GET /api/threads/:id/graph`,
  `GET /api/projects/:id/graph`, `GET /api/graph/kinds`, the `graph_updated`
  stream event, the phone RPC `graph` (bounded by `graph_too_large`, with a
  short reply when the revision is unchanged), `graph_unrecorded` in Trace and
  the `swarm.graph` setting (default on). Subjects merge by declared identity
  keys, an ambiguous write is refused, identity values never change, credentials
  never leave the model's by-id read, and confirming or finishing needs
  evidence. (`F-131`, `F-132`, `F-133`, `F-161`, `F-174`, `F-311`,
  `C-056`, `C-057`, `C-058`, `C-059`, `C-060`, `C-061`, `C-062`, `C-063`)
- The Work records panel on desktop and Web shows the graph above the ordered
  to-dos, read-only, with 13 built-in subject kinds and a generic one. A ring
  is dashed while unanalysed or pending, flowing while a to-do is being done,
  solid when settled, and grey when retracted. Paired phones show the same
  records. The EASM portrait plugin is unchanged. (`F-134`, `F-226`)
- The model-checked write protocol `models/graph/GraphStore.tla` runs in
  `make model-check`. (`C-057`, `C-059`, `C-060`)
- Evaluation tasks `graph-exposure-analysis` and `graph-fofa-query`, and the
  `graph_count` check that grades the stored graph. (`F-431`, `C-058`)

- Paired phones open task files directly from conversation messages and worker
  logs. When several files share a name, choose the path before opening the
  preview. (`F-224`, `C-015`, `C-020`)

- Paired phones can view conversation and project work records with their
  collaboration paths. (`F-139`, `C-055`)
- Paired phones can search and read project knowledge pages, follow Wiki links,
  and open the conversations cited as sources. (`F-138`, `C-053`)

- The Knowledge panel opens a full project graph with page titles as nodes,
  one undirected line per connected pair, zoom and search by title or alias. (`F-138`, `C-053`)
- Build a wiki graph and cited documents from a task or project's retained
  history without a model call. The build menu also offers scopes with model
  review for semantic entities, events and links. (`F-138`, `C-054`, #189)

- Desktop and Web conversations have a Work records tab. Agents can keep
  private tasks, facts and results, then explicitly share records and their
  prerequisites with a project. Retracted records can be unfolded or restored
  with their existing identity. Existing shared records stay visible.
  (`F-139`, `C-055`)

- Task panels can show an enterprise asset portrait (EASM). The agent confirms the subject, performs the discovery lookups itself, and pushes each finished batch of companies, domains and certificates into the panel, which merges the batches into one graph; on the batch that carries the final asset query the panel collects the asset totals, attention trend and components itself. A hosting provider table lists each provider's category, the asset and distinct IP counts within the confirmed query, and the most common services. Each aggregation shows its own progress and a failure never stops the others. The panel follows the app language on PC, Web and paired phones.

- PC and Web projects can keep a Markdown knowledge base with linked pages,
  sources, relationship views and a pending queue. (`F-138`, `C-053`, #185)

- Memory and Knowledge share one manual distillation action for the latest
  successful turn, current task or current project. A background review can
  update notes, Skills and the wiki together and show actual writes in both
  panels. (`F-138`, `F-420`, `C-054`, #185)

- Desktop and Web answers turn a workspace file path into a preview button. Clicking it opens the same file preview as the Files tab. When several files share that name, the preview lists them and opens the one you choose. (`F-140`)

- Desktop, web, terminal and phone can explicitly turn thinking off for a conversation. Models that continue to report reasoning surface a request error. (`F-130`, `F-220`, `F-230`, `C-009`)

- New tasks keep work, results and uploads in independent directories. PC and paired phone Files open to task results and can switch to a read-only project folder. Existing conversations and external files stay in place. (`F-140`, `F-224`, `C-052`)

- The phone composer's Add menu and slash suggestions list `/goal`, `/plan` and `/image` in PC chats, including after draft text. Direct chat offers `/image` when the selected Gateway source has authorized image generation. Choosing a leading command keeps the draft as its argument. (`F-150`, `F-182`, `F-220`, `C-009`, `C-051`)

- PC and Web voice settings can choose a preferred microphone or follow the operating-system input. Phones use their own microphone. (`F-148`, `C-048`)

### Changed

- The EASM hosting provider table defaults to showing up to five services per provider.
  New collections query services for at most five providers.

- Moved New conversation to the top of the sidebar and unified composer menu switching, placement and focus.

- Refreshed the PC/Web conversation workspace with an inline home composer, a compact default conversation list, a live activity indicator and a finished-turn marker. Under the FOFA palette the home composer also takes FOFA's gradient search rim and magnifier send button; other palettes keep their own composer and arrow send button. The sidebar shows no shortcut hints.

- The engine compresses Responses request bodies of at least 1 KiB when the
  selected Gateway advertises gzip support and compression saves bytes. Older
  gateways and personal providers receive plain JSON. (`F-171`, `C-040`)

- On restart, restore only conversations with pending work or lifecycle receipts
  to settle. Progress counts those conversations. Finished history loads when
  opened, and semantic search backfill starts after the engine is ready.
  Older libraries build their recovery index on first startup. (`F-110`, `C-027`)

- Current-task and current-project distillation process history in saved
  batches for notes, Skills and Knowledge. Both panels show processed and
  remaining records, and interrupted runs can resume after an app restart.
  (`F-138`, `F-420`, `C-054`)

- Desktop, Web and phone share one set of motion tokens (90 ms press, 140 ms fast, 200 ms base, 280 ms slow; one set of easing curves). Popovers, banners, docked notices, progress bars, copy feedback and chart hovers animate only `transform` and `opacity` at that shared pace, and switching theme or color scheme no longer fades half the screen. With "reduce motion" on, those animations and smooth scrolling stop, and the final state stays fully visible.

- Desktop and Web use a full-width title bar. New conversation and search sit beneath the sidebar brand, the conversation title starts after the sidebar divider, window controls sit at the far right, and tabs such as Agents and Files move into the right-hand panel. The macOS title bar matches the native drag region at 46px, with the traffic lights centered on the webview title bar. The Web and Windows title bar height follows the interface font size.

- Chart and control tooltips use FOFA's translucent glass: the `--popover` tint at reduced opacity over a blurred backdrop with a hairline border, instead of a solid chip. Chart tooltips also get more padding and a larger radius.

- FOFA chart tooltips blur the backdrop by 10px, at 60% opacity on dark and 95% on light. Line and area charts on desktop, Web and phone fill with the series color, fading from the line toward the baseline.

- The FOFA home prompt uses FOFA VIP's cyan-to-blue text gradient in both light and dark.

- FOFA switches use a white thumb in both light and dark, with a blue-gray track while off.

- Chart hovers use the theme-colored crosshair and an outlined highlight dot, with tooltip values right-aligned. Axis ticks use compact numbers without the unit, so a narrow chart is no longer cut short by it. On the phone, which has no hover tooltip, the unit is captioned once above the axis.

- The sidebar no longer shows the version permanently; version and run mode stay on the About page in Settings. The sidebar search button has a readable name.

- Sidebar and panel resize handles keep an 8px drag area but draw only a 2px line on hover or keyboard focus, instead of a solid bar.

- Folder icons in the file tree use the body blue-gray (`--content-foreground`) instead of a saturated bright blue. Other file-type colors stay as they are.

- A select shows its focus ring only on keyboard focus, so choosing with the mouse no longer leaves a cyan border on the trigger.

- The "full permission" badge returns to the same font size and weight as the other toolbar controls, and its shield icon grows with it, so it no longer reads as a secondary caption.

- The FOFA theme now carries FOFA's console structure. Colors: answers use the blue-gray body color under white headings, links get a dedicated color, the rail sits a step away from the canvas, and running / waiting-on-you / done keep separate colors. Form: your request keeps its bubble, each tool line gets a monospace clock on a dashed rail, tables keep horizontal rules only, the selected conversation uses the rail's solid accent block (no cyan wash, which turned muddy on the dark rail), controls sit at 4px with 8px panels and 20px dialogs, and the composer card carries the brand gradient on its rim. The zwai theme is unchanged and stays the default.

- Local verification starts with the affected tests. Full suites run when the
  impact cannot be bounded or the integration or release workflow requires them.

- EASM batches retain the confirmed subject and its first-source relationships. A confirmed registry row can enrich the root. The collection receipt prompts the agent to summarize the available results.
- The EASM panel takes the agent's own findings instead of looking them up: the Go producer no longer queries the company, investment, branch, filing, asset-rule or certificate sources, and the certificates the agent reports never add domains on their own. `task_panels.easm` binds only `stats`, `heat` and `product_rules`; retired roles in an existing configuration are dropped when it loads, and `max_domains` now bounds the domain nodes of the whole portrait instead of the certificate lookups of one run.

- Settings → Tools → Task panels shows the common panel options. EASM lookup bindings and limits are managed through `task_panels.easm` in the configuration file.
- Automatic review after an eligible successful turn now includes the enabled
  project wiki in the same proposal as notes and Skills. Knowledge writes
  appear in the original turn receipt and refresh the open Knowledge panel.
  (`F-138`, `F-420`, `C-025`, `C-054`)

- The right panel uses a single row for task and project tabs. Hover over a
  tab to see its scope. Shared tabs outside projects show Shared library.
  (`F-138`)

- Side chat answers from the current task's findings, project notes and recorded skills. It can search that task and open a skill, and it still cannot change the task. (`F-147`, `C-042`)

- iOS 支持从内容区中间横滑到右侧逐层返回；左缘返回和轮次导航条的横向滚动保持不变。 (`F-220`, `C-015`)

- 手机输入框默认收为单行，展开后显示当前模型名称和思考等级，点按可用的选项打开选择面板。子 Agent 和产出物移到输入框上方，停止按钮留在输入区，麦克风和停止按钮之间留出更多间距。停止时保留未发草稿。 (`F-220`, `F-222`, `F-224`, `F-230`, `C-002`, `C-017`)

- Authorized Gateway chat roles prefer Responses when the source publishes it. Chat-only sources continue using Chat Completions. (`F-171`, `C-040`)

- The manager tool-round pause on desktop and web opens Settings → Swarm → Manager tool rounds. A paired phone names that computer setting. The continuation already offered keeps its size. (`F-130`, `F-170`, `F-220`, `C-009`)

- PC 主管与网关协商原生 Responses 固定指令继承后，用 `previous_response_id` 仅上传相同模型的增量。固定指令变化、历史改写或续接失效时，用本地完整历史重建。(`F-175`, `C-030`)

- Settings → Tools shows built-in tools and MCP connections on separate tabs. The composer Tools menu opens that page. (`F-130`, `F-176`)

- PC and paired phones queue ordinary follow-ups by default. Send options and each queue row offer insertion on the next model call or immediate insertion by interrupting the current manager step. (`C-002`)

- Signed-in phones can open Chat directly with their authorized Gateway catalog while the PC page waits for a connection. Chat and PC keep their separate model sources. (`F-210`, `C-013`)
- 网关模式下，普通网关和第三方接入会根据可用的识别、朗读模型分别默认开启语音。语音设置仅显示网关允许编辑的参数，录音格式和超时等设置默认折叠。(`F-148`, `C-048`)

### Fixed

- Saved EASM portraits open after upgrade and can collect hosting providers on the original query. Paired phones can read portraits across host and phone versions. (`F-137`, `C-050`)

- EASM counts each IP address once across a hosting provider's aliases. If the
  statistics reply omits the product aggregation, EASM keeps the provider's
  confirmed counts and retries service lookups on the next collection.

- Paired phones show a View image button for each image sent in a PC
  conversation. Tapping it loads just that image. Reopening the conversation
  shows the buttons again. (`F-220`, `C-006`)

- Gateway safety refusals show one localized chat notice on desktop, Web and
  paired phones. The blocked turn cannot be retried. (`F-130`, `C-035`)

- Wiki graphs exclude workflow and editorial labels. Previously generated
  labels appear in Pending with their saved citations. (`F-138`, `C-053`, `C-054`)

- Knowledge graphs start at a project root. Relationship clusters are
  connected by membership lines, and large sets of unlinked pages remain
  browsable in their own branch. (`F-138`, `C-053`)

- The mobile work records build resolves shared styling libraries from the
  phone dependencies in a clean checkout. (`F-139`)

- Reports of an external service's observed polling cadence can publish
  without a local schedule receipt. Claims about checks armed by the app
  still require a matching schedule. (`F-150`, `C-012`)

- Memory capacity warnings allow writes that fit the actual budget. Skill folding
  preserves complete source instructions and reports writes that landed before a
  later cleanup failure. (`F-420`, `C-025`)

- Desktop, Web and paired phone chats identify model response read timeouts.
  The failed model-call Trace records received bytes, the last read time and
  a Gateway request ID when available. (`F-130`, `C-012`, `C-029`)

- Wiki graph builds publish attributable local observations before model review.
  The panel shows separate scan, review and article progress. Subsequent builds
  reuse accepted source records, and large graphs remain searchable while
  review continues. (`F-138`, `C-054`, #188)

- Conversation image sends, including queued follow-ups, pass the original
  image and caption to the conversation model and keep the image in history,
  independent of OCR availability. Desktop and Web image previews offer
  explicit text extraction through the OCR model.
  (`F-140`, `C-028`)

- Responses requests omit the optional `include` field by default, so
  compatibility endpoints that reject the field can accept the first request.
  (`F-175`, `C-030`)

- Task panel plugin settings show the shared enable switch and byte limits
  for state and updates. Source-specific options are managed through the
  configuration file or settings API. The Save button appears after an edit.
  (`F-137`, `C-050`)

- Project distillation gives the reviewer actionable citation feedback,
  retries an unwritten batch once for recoverable failures, and shows
  saved progress and timeout settings guidance in both panels. (`F-138`, `C-054`)
- Distillation displays its saved scope and enables the toolbar resume
  action when the original run has paused or failed. (`F-138`, `C-054`)
- Distillation counts excerpts and oversized skips separately and offers a
  resumable full-text option for current-task and current-project history.
  (`F-138`, `C-054`)

- Work results now require a saved task and fact in their prerequisite chain.
  Conversation graphs show referenced project prerequisites and flag older
  results with an incomplete basis. (`F-139`, `C-055`)

- The expanded work graph fills its dialog and fits the available width while
  keeping long paths scrollable. Work graphs show actual dependencies and
  drop the decorative goal node. (`F-139`, `C-055`)

- Engine replacement gives workers up to three seconds to summarize, leaving
  time for the final durable checkpoints. An in-flight tool keeps its unknown
  outcome, and completed workers keep their results. (`F-110`, `C-027`)

- The phone shows the sub-agent entry and the running count as soon as a task opens, while workers are still running outside the first history page. Earlier history is no longer required to reveal them. A sub-agent that hits its lifetime limit leaves that count and stays failed; a later parent error or retain receipt does not put that run back. (`F-222`, `C-006`, `C-019`)
- The expanded phone composer keeps the selected model name and puts the microphone, Send and Stop on the same row as the settings controls. Thinking levels appear in their picker. (`F-220`, `C-017`)
- Opening PC or Web Models and Speech settings no longer prompts for microphone access. The microphone picker can request access when opened explicitly. (`F-148`, `C-048`)
- In LOCAL, new conversations with the account source selected start on the original Gateway chat catalog when available. A scoped conversation binding can explicitly set the default model. (`F-171`, `C-040`)

- Desktop, Web and paired phones show a task panel only while its source runs or it has a committed observation. **Close panel instance** persists across visits and restarts and interrupts only that instance's source. (`F-137`, `C-050`)

- A restarted EASM source no longer leaves the panel spinning: loading follows the host's `source_status`, so an interrupted collection stops even though the steps it stored still say running.

- EASM retries only unfinished steps for the same query and keeps earlier valid counts. The summary requires both asset and distinct-IP totals in one valid response. Partial receipts identify the missing count and remain eligible for retry.

- EASM uses the MCP service and tool bindings admitted for the turn. Later enablement takes effect on the next turn, and existing disable controls still apply immediately.

- EASM aggregations called by a Worker respect that Worker's registered MCP tools. A Worker can still publish observations when a remote aggregation is unavailable.

- The EASM graph shows clues reachable from the confirmed subject and keeps ambiguous ownership unconfirmed. Shared certificates appear only under their first discovery domain. On Android, Back closes supply-chain detail before closing the task panel.

- EASM updates for the same subject preserve saved clues, their first source relationships and confirmed status across revisions. Direct snapshots and patches that downgrade or omit a saved confirmation are refused atomically.

- The phone app builds from a clean install: its TypeScript paths resolve the shared frontend packages from `mobile/node_modules` instead of requiring `frontend/node_modules`.

- EASM supply-chain collection again requests only FOFA `product1,product5`, excluding service and support products that were unintentionally added.

- The EASM asset graph shows the same loading spinner as attention trend and supply chain while waiting for its first data, and stops spinning when an empty collection ends.
- Scrolling up in desktop and Web history now reaches the previous visible message even across dense tool activity. Older thought and tool folds fetch details when opened. (`F-120`, `C-003`)

- 独立定时任务复用已有结果会话。会话列表显示任务 ID 和来源，静默运行不会顶起已有发现。 (`F-150`, `C-009`)

- A transient Gateway discovery failure can recover before the next bound chat, session briefing or memory review request. The request waits for fresh authorization, and an ongoing outage or revoked grant remains visible in Trace. (`C-040`, `C-025`)

- Project memory refuses new notes without letters or numbers. The Memory editor keeps a refused draft available for correction, and existing notes can still be edited or removed. (`F-420`, `C-025`, #187)

- 手机关闭模型或思考强度面板后回到输入框，保持展开、草稿和光标位置。输入框和操作按钮随键盘上移，保持可见。 (`F-220`, `F-230`)

- MCP tool results that report HTTP 429 remain visible on the original tool while the model continues the turn without an automatic replay. Clearly mismatched argument types, including array elements, report the field path before dispatch so the model can correct the call in the same turn. (`F-176`, `C-041`, #179, #180)

- Opening a long conversation no longer reads every worker prompt, worker result, stored answer, or engine protocol prompt into the first screen. The Agents list keeps identities and failure reasons; opening a worker still loads that worker's text. Context size still counts the same replay, without scanning every historical manager message. (`F-120`, `C-003`, `C-008`)

- 手机打开子智能体列表或从子智能体日志返回时，从顶部显示正在运行的子智能体，不再跳到历史列表底部。 (`F-220`)

- 手机轮次导航显示两行输入预览，兼容从旧版 PC 历史补齐文字。跟随时保持当前轮和上一轮可点，横滑浏览时保留位置。点选只加载了回复的轮次时，继续读取该轮的提问并定位到那里。 (`F-220`, `C-006`)

- Conversation waits can finish classifying long human histories across tool calls in the same turn. Pending classification reports the remaining inputs separately from an explicit prohibition. (`F-160`, `C-009`, `C-012`)

- PC and Web voice input shows and uses System default when the saved microphone is missing. The preferred microphone can be used again when it reconnects. (`F-148`, `C-048`)

- A deferred answer check no longer pauses with the manager tool-round cap
  wording. The card shows rounds already used and the configured limit, and
  it does not open that setting. (`F-130`, `F-150`, `F-220`, `C-009`)

- 移动端轮次导航随聊天滚动高亮当前项，且只显示用户输入预览，不再用助手回复作标题。(`F-220`, `C-006`)

- PC 切到本地模式后，额外目录不再漏掉独立且仍获准对话的已登录网关来源；手机任务页也不再把唯一候选的标签套到其他已选模型上。会话选路不变。(`C-013`)

- Speech settings no longer add a second “follow gateway default” row after choosing a voice, format, speed, or instruction. That control already returns to the gateway default. A saved value with no control keeps one reset action. (`F-148`, `C-048`)

- Swarm settings show the valid range for the sub-agent cap. Invalid entries
  do not save or reset the cap to its default. (`F-330`, `C-009`, #175)

- MCP attempts one session renewal for a verified expiry. A failed renewal
  stops the task and prompts the user to repair the connection before
  retrying. (`F-176`, `C-041`, #176)

- A Streamable HTTP MCP call deadline now records an unknown remote outcome
  without replaying the call. The same turn can make a later independent call
  on the session. (`F-176`, `C-041`, #177)

- MCP tools report missing required arguments before sending the call. The
  model can supply the named fields in the same turn while other calls in
  the batch finish. (`F-176`, `C-041`, #178)

- The queue HTTP regression now exercises bodyless steering for missing rows
  and checks that malformed JSON returns `400` with the queue intact.

- An automatic worker-collection resume withdraws its waiter before releasing the runtime lock. A human decline that arrives after that receipt is refused, so the wait log cannot contain both terminal receipts. (`F-150`, `C-019`)

- The phone composer's voice button matches the one-line field, so the rounded row no longer leaves empty space above the text. (`F-148`)

- Switching LOCAL to a third-party Gateway preset preserves an authorized original Gateway model for the current turn and workers, including catalog refresh and restart recovery; new turns apply the preset. (`F-171`, `C-040`)

## [0.1.84] - 2026-11-18

### Added

- Gateway image generation in desktop, Web, paired phone and phone-direct chat. Ask for an image or use `/image`. The result opens and downloads from the chat and remains available in history. (`F-182`, `C-051`)

### Changed

- Nuwa collaboration paints tasks, facts and results with different backgrounds, so a fact is no longer the same surface as a result. (`F-136`)
- The desktop and Web inspector registers project collaboration and conversation task panels through one entry point. If a selected entry disappears, the inspector shows Agents without changing the requested tab. (`F-136`, `F-137`)

### Fixed

- Web Gateway sign-in no longer opens the host's system browser on a shared loopback engine. Native desktop still opts in; both surfaces retain the validated manual link. (`F-210`, `C-006`)

- Switching Nuwa projects no longer shows the previous project's connection status or error while the new subscription starts. (`F-136`)

- Switching between gateway and local no longer waits for the semantic-search backfill started by the previous switch. A chat, speech, or decision call still finishes on the source it opened. (`F-173`, `C-040`)

- Functional model menus and phone model groups title a third-party catalog with the name the gateway returned in its bootstrap label. The generic word is used only when that name is missing. (`F-171`, `C-040`)

- The local composer model menu stays open after a fixed third-party conversation model is selected, so the conversation can switch back to a personal or original gateway model. Gateway mode still hides the menu when conversation selection is not allowed. (`F-171`, `C-040`)

- Mermaid diagrams that exceed the SVG paint budget stay as source instead of
  becoming an image. An unbounded diagram was painted on the WebKit page thread
  and could leave the desktop window unable to accept clicks or resizing.
  (`F-120`, `C-005`, #174)

## [0.1.83] - 2026-11-18

### Added

- Gateway audio settings discover versioned parameters from authorized private catalogs on PC/Web and phone. Explicit choices are scoped to their account/source/model, omitted values follow gateway defaults, and changed or invalid choices require selection instead of silent replacement. Fixed model selection and audio parameter permissions remain independent. (`F-148`, `C-048`)

### Fixed

- 手机后台准备账号电脑连接时保留已保存配对的名称、顺序、当前选择与历史会话。

- Speech recognition and spoken-answer settings list each signed-in catalog's
  `transcription` and `speech` models. Those names stay out of the conversation
  picker. A chat-only preset no longer hides voice models published by the
  gateway catalog. (`F-148`, `F-171`, `C-040`)

- Account model admission now has TLA+/TLC regression coverage for the historical
  nil-gate panic, cancelled-wait accounting, capability checks and source-policy
  holds. Seeded guard removals must fail; reachability witnesses prevent vacuous
  success. (`C-029`)

- Account model requests no longer panic while waiting for a shared service
  cooldown. Capability checks retain the request's gate and source-policy hold;
  cancellation records a wait without inventing an HTTP call. (`C-029`)

- Mac local read-aloud preview uses the signed-in account's enabled speech role
  when voice source is account and no functional model overrides it. A personal
  binding or custom endpoint still wins. The preview no longer reports that
  failure as a generic English sentence. (`F-148`, `C-048`)

- Automatic phone Gateway read aloud now requests streaming PCM/SSE instead of
  waiting for a complete MP3 segment. Explicit PC and personal audio formats stay
  unchanged; the automatic phone profile uses shorter 200-character segments.
  (`F-148`, `C-048`)

- Phone Add to chat now appears for text selected inside an expanded thought,
  including a thought opened from a work group. The disclosure label and tool
  controls still do not quote. (`F-221`, `C-011`)

- Phone voice service failures show their HTTP status instead of only a generic
  error; private upstream error bodies remain hidden. (`F-148`, `C-048`)

- Model requests preserve their original system roles and ordering. Only an
  explicit typed HTTP 400/422 rejection of system placement permits one
  compatibility retry: text system sections retain their complete content and
  transcript positions inside one leading system message. System notices never
  become human messages; unsupported multimodal systems fail without rewriting.
  This also preserves worker-roster and restart/reasoning recovery boundaries.

- Automatic voice capture now normalizes WebM/Opus and Ogg as well as MP4/AAC
  to WAV, fixing ASR format rejection on newer iPhones that record WebM.
  Recognition drafts also omit a complete leading ASR language/control envelope.
  (`F-148`, `C-048`)

- Phone model choices refresh after PC mode/account-policy changes; older PCs
  missing Gateway permission metadata show an update notice instead of silently
  omitting all Gateway models. Voice HTTP transport failures show a distinct
  network/Gateway configuration message. (`F-210`, `F-148`, `C-006`, `C-048`)

### Changed

- Conversation semantic search now follows embedding-model configuration, without
  a separate switch. Clearing the model disables it; editable gateway defaults
  can be explicitly disabled. Legacy saved models now enable search even when
  their old switch was false. Translation and image-generation rows explain
  unavailable capabilities instead of disappearing; image generation still has
  no client adapter. (`F-410`, `C-040`)

- Functional model rows use one selector. Image generation keeps that selector
  and retains a choice even though this client does not call it yet. In LOCAL,
  the menu groups authorized gateway models, third-party catalog models and
  models configured on this computer. A LOCAL binding may name a signed-in
  `gateway:` catalog; sign-out keeps the binding and fails that call closed.
  (`F-410`, `C-040`)

- Phone launches automatically connect all enabled online account PCs and list
  online PCs before offline PCs. Existing live sockets and pairing tickets are
  reused; background connections leave the selected view unchanged.
- Recognition and spoken output each publish their resolved route. Unchanged
  Gateway defaults use direct phone-to-Gateway voice requests; personal PC
  bindings retain PC-local RPC, including same-name services.

- Mobile avatar debug switching waits for the selected PC to acknowledge its mode,
  with separate original and third-party interface groups. Refusal retains the
  previous phone mode. (`F-173`, `F-220`, `C-013`)
- File search reuses a completed workspace scan until the root is refreshed,
  uploaded to or deleted from. (`F-140`)
- Mobile selected-text actions add Read aloud and English-to-Chinese translation
  without creating a conversation turn. (`F-181`, `C-049`)
- Automatic microphone capture normalizes iPhone MP4/AAC to WAV. Paired-PC speech
  survives unrelated phone model-catalog refreshes. (`F-148`, `C-048`)

### Fixed

- Third-party functional catalogs offer only their conversation binding in PC
  and paired-phone model pickers. Auxiliary bindings stay available to their
  own callers, including when they use the chat protocol. (`F-171`, `C-040`)
- Legacy LOCAL voice settings remain editable when no model-policy field is
  supplied. A missing Gateway capability manifest still grants no voice controls.
- Offline selection translation uses its dedicated translator role. Legacy
  fixed-role accounts retain conversation translation when the separate role is
  off; a negotiated translation denial still refuses the call. (`F-181`, `C-049`)
- An unrecognized tool name returns `tool_not_registered` to the model. Other
  calls in the same reply still run, and the turn continues. A progressive MCP
  catalog name includes its `call_tool` proxy and is not executed.
- `update_project_description` returns the saved description. The current turn
  has no separate tool for reading it back.

- Phone Gateway voice is available without configuring or enabling voice on a
  PC. Recognition and playback use independently authorized defaults, while
  personal PC/phone overrides remain independent.
- Multiple PCs share one Hub WebSocket with separate encrypted sessions, fixing
  periodic reconnect banners caused by background connections evicting the
  selected PC. Unchanged startup metadata no longer updates page state.

- A conversation kept from LOCAL runs on the managed third-party preset after
  switching to gateway mode. The stored provider and model stay in place for a
  later LOCAL session. Choosing a different model is still refused.
- Mobile PC switching retains established connections and reuses them on return.
  The selected PC stays visible while connecting instead of flashing User center.

- Running turns and workers retain their already-opened model after a debug source
  switch. An active model call, backup, restore or restart still refuses it.
- A live worker collection pause remains actionable when transcript folding is
  idle; a decline remains closing until the turn is idle.

## [0.1.81] - 2026-11-17

### Changed

- PCM streaming read aloud on desktop/Web and direct phone speech requests:
  playback starts as audio arrives, with raw PCM and OpenAI speech SSE support.
  Select PCM as the audio format in speech settings; MP3/WAV and PC-local phone
  RPC retain complete-segment playback. Stop cancels the stream and queued audio.
  Gateway PCM requests select SSE, including editable account model bindings;
  phones route spoken output independently of recognition using their own login.
  (`F-148`, `C-048`)

### Fixed

- Validate private Windows gateway credentials by owner and DACL, preserving
  account model access without weakening rejection of broadly accessible files.

## [0.1.80] - 2026-11-16

### Changed

- Separate LOCAL from gateway model policy. Ordinary gateway accounts follow live
  functional model defaults while keeping explicit scoped overrides and a restore
  default action. Managed third-party accounts use their preset and hide model
  configuration. The existing avatar debug switch preserves login and local data.
- Phone Account mode requires a same-account ready PC and shows setup guidance
  while unavailable. LOCAL can use personal services and separately authorized
  third-party and Gateway catalogs, grouped by source with independent routing.
- Desktop LOCAL also retains authorized third-party and Gateway catalogs beside personal providers.
- Third-party preset and extra Gateway model authorization remain server-owned;
  an empty or denied source is hidden without expiring the account login.

### Added

- Desktop and phone negotiate independent preset/Gateway capabilities with
  schema 1 and ten-role defaults. Features and selectors follow actual grants,
  retain preferences while unavailable, and offer discovery retry. Voice direct
  calls use the phone's own device grant and the selected source's API base.

- Read aloud and English selection translation in the PC selection menu, using
  the configured speech and translation roles without creating a conversation turn.

### Fixed

- Revoke each LOCAL server catalog independently even while another catalog is temporarily unavailable.
- Enabled account `title` uses the dedicated `/naming` route; legacy `naming` is ignored.
- Preserve account model configuration policy when API/model access is unavailable; keep managed presets locked and reject account calls before model construction.

- Count each portrait touch once, including synthesized zero-detail clicks, and
  close User center after a successful three-tap debug mode switch.
- Keep decisions as a background call in Trace rather than a conversation notice.

## [0.1.79] - 2026-11-15

### Fixed

- Headless Gateway account sign-in exposes only its validated public verification
  link and continues polling without a host browser. (#171, `F-210`, `C-006`)

This unified source batch includes the current speech settings integration and
the earlier desktop, Linux and phone fixes. Client installers share this source
version; publication and native acceptance are recorded separately by platform.

## [0.1.78] - 2026-11-15

### Fixed

- Headless Web owns an acknowledged presence hold, stays alive without browser
  tabs, and releases the hold on shutdown. (#170, `C-001`)

### Added

- Linux amd64 and arm64 Web/CLI archives with matching ELF architecture and
  per-archive runtime acceptance before upload. (#172, `F-430`, `C-010`)

This source batch also contains the integrated phone account/goal presentation,
sub-agent concurrency cap and Mac flat-window recovery changes. Platform
publication and native acceptance remain independent; a Linux archive does not
accept or publish the desktop or phone installers.

## [0.1.77] - 2026-11-14

### Fixed

- Windows desktop discovery allows the engine to atomically replace its lease
  while a shell reads the previous record. Startup no longer fails with
  “Access is denied” when it publishes readiness during that read. (`C-001`)

## [0.1.76] - 2026-11-14

### Added

- Linux arm64 Web/CLI archive (`zwai-<version>-linux-arm64.tar.gz`).
  `make linux-release` embeds the frontend and builds without GTK/WebKit.
  The server build defaults to Web mode and refuses native desktop commands.
  Explicit Linux release batches validate ELF architecture, executable mode
  and remote SHA-256. (`F-430`, `C-010`)

This candidate includes Linux arm64 Web/CLI packaging, the pending account-role
and UI font updates, and desktop distribution builds. Each platform is published
only after its own acceptance; older mobile deliveries retain their frozen batches.

## [Unreleased]

- Engine restart keeps the original tool receipts when it resumes a task. The next
  answer can complete after an interrupted draft or an answered question.

### Changed

- Phone conversations show turn navigation from three turns. Earlier jumps to
  the previous reply and loads folded work on demand with a compatible PC.
  Chat and PC tabs scroll together, and iOS Back accepts shorter swipes from
  further inside the left edge. (`F-220`, `C-006`, `C-015`)

### Fixed

- Reuse accepted Windows archives for first/partial uploads, publish other required
  installers before iOS waits, and avoid re-querying confirmed TestFlight history.
  Add GET-only current-build `--ios-status` with strict live availability checks.

- Linux release builds and validates amd64 and arm64 archives, with per-architecture
  runtime receipts and immutable partial-publication retries. (#172, `C-010`)
- Headless Web keeps the engine alive without a browser, reports exhausted
  presence recovery to supervisors, and releases its hold on signal. (#170, `C-001`)

- A Mac window that stays one flat colour fails the renderer probe
  (`presentation_blank`) and uses the existing single reload, then a
  successor window on the same engine. A missed, hidden, or refused capture
  is not treated as a blank frame. `models/desktop/RendererRecovery.tla`
  checks that decision, including the v0.1.77 fault that accepted a flat
  body after a matching WebKit snapshot. (`F-115`, `C-034`)

### Changed

- Document release handoff, valid evidence reuse, phase timing, native fixture pitfalls,
  and TestFlight timeout recovery; distinguish current publisher gaps from implemented automation.
- Mobile User center no longer offers another server address. LOCAL Web-tool
  preferences appear only after the account is authorized. (`F-211`)
- An available Android update stays pinned at the top of User center, including
  the signed-out account page. (`F-240`)

- Voice input, read aloud and audio resource settings now live in Settings →
  Models. Models is available in Gateway mode with managed models and voice
  controls; local model editing remains restricted to local mode. (`F-148`, `C-048`)

- Phone defaults to Account mode with required sign-in and avatar entry. Hide
  Local model/pairing/unlink menus and model selection in Account mode; three
  clicks on the User center portrait toggle a phone-only persisted Local mode.


### Fixed

- Settings → Swarm → sub-agents at once is the number of sub-agents one task
  may run at the same time. Lowering it stops the workers that took a slot
  last and leaves the earlier ones running. A stopped worker needs a free
  slot before it can resume. `models/swarm/ConcurrencyCap.tla` checks that
  the running set stays within the cap. (`C-009`)

- Native offline smoke explicitly selects LOCAL in its private configuration
  before launching. It no longer waits for a composer behind the default FOFA
  sign-in welcome page; FOFA login still needs separate acceptance.

- Phone conversations explicitly label the active Goal mode and retain the
  objective strip while browsing Agents, worker logs and Outputs. Completed
  goals still leave the strip hidden. (`F-150`, `C-009`)

- A default FOFA install that is not signed in covers the conversation and
  composer with the sign-in prompt. The account button stays available.
  An explicit `product.mode: local` install still opens the main surface
  with that machine's own models.

- Desktop startup no longer exits when a stored setting uses a value this
  version does not understand. `remote.auth_mode` defaults to `account`.
  Unrecognized enumerated settings are cleared, written back at their
  defaults, and the rest of the configuration is kept. The desktop shows
  that change, and any other startup error, in a system dialog before the
  window opens.

### Added

- FOFA reads up to nine fixed server model roles when the account bootstrap
  includes them. The account details show each switch and name, and those
  controls cannot be edited. Conversation requests use `conversation`. Naming
  and compact follow `conversation` while their own roles are off. Embedding,
  OCR and decisions run only while those roles are on. Voice settings use the
  speech recognition and synthesis roles; image generation remains read-only.
  An older server that returns the first six or eight roles
  still works. LOCAL keeps the ordinary catalog. (`F-173`)

- PC-owned Voice settings with separate, initially disabled dictation and read
  aloud controls on desktop, Web and phone. Gateway audio goes directly from
  each client; phones reuse the selected PC's safe settings with their own
  Mobile login and can keep using synchronized Gateway settings with the PC
  offline. Only configured local speech uses encrypted PC audio RPC. Recordings
  remain ephemeral, recognized text is editable, and long answers are spoken in
  order with code blocks omitted. (`F-148`, `C-048`)

- The install mode is `product.mode`. A missing key means FOFA: sign in before
  work, managed models and voice controls in Settings → Models, and no composer
  model menu. Custom provider edits and discovery are refused. `local` is written
  only when set, from the config file or by clicking the portrait in the desktop account
  details three times. Another three clicks writes `fofa` again and drops the
  key. There is no Settings control for the mode. (`F-173`, `C-047`)

- A signed-in account can show the public avatar published by Gateway
  `avatar_url` when its host is `fofa.info`, `nosec.org`, `baimaohui.net`, or a subdomain of one of those roots.
  Desktop keeps a safe address with the private device receipt
  and paints it on the account button. The phone keeps it on the account
  session and paints it in User center. The image is requested with no
  referrer. A missing address, a rejected address, or a picture that fails to
  load leaves the name or its initial in place. Mail and access keys are not
  stored. (`F-210`, `F-211`, `C-006`)

- Settings → Tools can edit connections as JSON text. The text uses the same
  `mcpServers` object as other clients. Entries in the text are added or
  updated, and connections that are not in the text stay, including saved
  credentials. A command written on one line is split into the program and its
  arguments and is not run through a shell. The single-connection form remains.
  (`F-176`, `C-041`)

- Windows amd64 and arm64 desktop zips. `make windows-release VERSION=x.y.z`
  cross-compiles both, and a release batch that lists windows uploads
  `zwai-<version>-windows-amd64.zip` and `zwai-<version>-windows-arm64.zip`.
  Each zip contains `zwai.exe`. The in-app updater still installs only the
  Mac app. The Windows desktop window needs the WebView2 runtime.
  (`F-430`, `C-010`)

- A signed-in server can publish an official model profile. The composer shows
  the server's name, requests use the alias `account`, and that source can
  append guidance and narrow workspace tools. In local mode, Settings → Models
  can switch between Official model and All models. A direct phone chat uses the
  same name and switch; a paired phone follows the PC's filtered catalog.
  (`F-172`, `F-171`, `C-046`, `C-040`)

- The composer has a Tools menu. Built-in tools are one group, and each
  enabled MCP connection is its own group. A filter box narrows the list.
  Each row is a sliding switch, clear of the scrollbar. The menu opens above
  the composer. Tools that are on by default
  start on; tools that are off until enabled stay off. A remote tool starts
  on. Turning one off is saved immediately. The next model request omits that
  built-in tool. A remote tool that was mounted directly is omitted too; when
  the server is still on catalog proxies, the name leaves `list_tools` and
  `call_tool` is refused. Either way the call does not run, including a turn
  that is already running. A built-in tool, MCP server, or remote tool that
  was off when the turn started is mounted on the next turn.
  A call that still arrives after the switch returns `tool_switched_off` and
  does not run. (`F-130`, `F-176`, `C-009`, `C-041`)

### Fixed

- Settings stays responsive while a conversation is still producing output.
  The hidden conversation keeps the snapshot it had when Settings opened, and
  catches up when Settings closes. (`F-170`)

- Settings → Tools → Edit JSON colors the document with the same JSON syntax
  highlighting as a tool schema. The text stays editable. (`F-176`)

- A symbolic link inside a backed-up directory no longer makes the backup
  fail. The link stays on disk, the archive leaves it out, and the other
  files are still written. The manifest counts them in `skipped_symlinks`,
  and the settings page reports that count. A copied category directory that
  is itself a link still stops the backup. (`F-422`, `C-044`)

### Changed

- The Files panel and a paired phone list one workspace directory at a time,
  and that directory is complete. Opening a folder loads its next level.
  Search walks the listed workspace and shows every match; nothing is shown
  as the result until that search finishes, and a failure is not a shorter
  list. Dot-directories, `node_modules` and `vendor` stay omitted. An older
  phone that does not send `directory` sees only the workspace root.
  (`F-140`, `F-224`, `C-020`)

- MCP connections, direct load, and Edit JSON are on Settings → Tools. There is
  no separate MCP section. Edit JSON still uses the whole right-hand page.
  (`F-176`, `C-041`)

- Settings → Tools mounts each enabled remote tool as its own function when the
  schemas about to be mounted stay within `mcp.direct_load_percent` of the
  model context window. The default is 5. Zero always keeps the two catalog
  proxies. An unknown window uses `swarm.auto_compact_tokens`. The catalog is
  read after the turn is admitted and Stop can cancel it; a saved catalog does
  not connect. Above the threshold, or when listing fails, the proxies stay
  and include the tool names. `list_tools` accepts a query and returns a full
  schema only for an exact name. Switching a tool off removes it from the next
  request. Restoring a worker keeps the names that turn mounted.
  (`F-176`, `C-041`)

- The composer Tools menu and the thinking-level menu close each other.
  Opening one hides the other, so the two panels cannot cover the same spot.
  (`F-130`)

- Settings → Tools → Edit JSON uses the whole right-hand settings page for the
  document. Cancel or Apply returns to the connection list. (`F-176`)

- The empty conversation screen has a larger heading, a narrower balanced lead
  line, and example cards with an icon chip, equal heights, a soft shadow and a
  visible keyboard focus ring. Clicking a card still fills the composer.

- The composer box is lighter: a smaller corner radius and a soft shadow that
  deepens on focus. Its controls (model, Tools, thinking, Full access) share
  one type size and weight, and Send and Stop are round and match the row.

- Settings pages read more clearly. Section titles are bold and line up with
  the card edge, and the controls in a title row (such as MCP's Edit JSON and
  Add server) are vertically centered. Font and review selects are wide enough
  to show their value instead of cutting it off. Buttons and badges follow the
  UI font size instead of a fixed rem size that came out near 10px, MCP and
  Backup notes use the same size, the Backup note no longer touches the divider
  above it, and Phone's intro line sits with its page description.

- Small captions ("Worked for 6s", View details, the Chart/Table switch, agent
  status words) follow the UI font size instead of a fixed rem size that came
  out near 10px. Tables in answers have a shaded header and more cell padding.

- The Scheduled list's empty line lines up with its section title, and the
  Memory panel's hint paragraphs have looser line spacing.

- Tool call rows in the transcript follow the UI font size (the Disclosure
  trigger and the name and summary spans all used a fixed 13 px or text-sm).

- Transcript reasoning header, inline shell commands, context meter label,
  Backup restore list, and Skills dialog alerts also follow the UI font size.
  Agent sub-transcript text in the right-hand panel uses the content font size.

- Inputs, text areas, labels, the command palette and dialog descriptions use
  the UI font size, so a form control no longer reads smaller than the button
  beside it. The ask card, error notices, welcome page, skill dialogs, Memory,
  Nuwa and conversation schedules follow the same size.

- The Agents panel "Done (2)" / "Running" group heading and the Memory panel
  "Skills" / "Notes" section heading are now a normal-weight semibold label
  instead of an all-caps small-caps label; they read as headings, not tags.

- System banner lines (config warning, error), running work-fold row, chrome
  menu items, file-tree notices, side chat, engine startup, desktop update,
  account menus, composer hints, schedule/backoff/cloud/compact inline notices
  all follow the UI font size instead of a fixed rem size.

- Choosing All models asks for confirmation. The prompt says this machine's
  own model services do not have the account's online capabilities. Staying
  on the official model leaves the switch unchanged. (`F-172`, `C-046`)

- The composer Tools menu uses a compact sliding switch on each built-in
  tool and each remote MCP tool. The menu sits above the composer. Turning a
  remote tool off does not disable its server. Built-in tools share one
  group and start open. Each enabled MCP connection is its own group and
  starts folded. A filter box narrows the list and opens matching groups.
  A tool's name and description appear when the pointer is over its
  information icon. The switches stay clear of the scrollbar.
  (`F-130`, `F-176`)

- Settings → Tools assigns each connection id and shows the display name.
  The form does not ask for an id, and it does not rewrite the name, command,
  arguments or URL. (`F-176`, `C-041`)

- Settings → Tools marks enabled and connection state in color, and highlights
  a tool's input schema. (`F-176`)

- The README is the entry point. Day-to-day use is in
  [docs/USAGE.md](docs/USAGE.md). Phone use stays in
  [mobile/README.md](mobile/README.md). Issue closure and release batches
  are summarized in [docs/RELEASE.md](docs/RELEASE.md).

- Backup and restore show progress while they run, so a long copy does not
  look frozen. The page says when it is copying the database, how many files
  it has read, and what fraction of the archive is written. `GET /api/backup/progress`
  is that reading; it does not start or stop the transfer. (`F-422`, `C-044`)

- Backup asks when a conversation is still running. You can cancel, or leave
  those conversations out of this file and continue. They keep running on
  this machine. A later restore of the whole file does not bring them back.
  Restore, restart, and another backup still wait. `zwai backup` takes
  `--skip-active` for the same choice. (`F-422`, `C-044`)

- The collaboration path draws recorded dependencies. Several unconnected
  records of the same kind collapse into one row and share a dashed arrow to
  the goal; a single unconnected record stays visible. The row shows status
  counts, and opening it lists the newest records first. A longer list can be
  filtered, and the graph frame no longer stretches to fill the panel.
  Selecting a record highlights only its upstream and downstream. Recorder and
  model stay in the detail. (`F-136`, `C-037`)

### Fixed

- Stop and the queued-steer interrupt finish the turn when a tool is blocked
  in a syscall and does not observe cancellation. The call returns as soon as
  the turn or the tool context is cancelled; a result that arrives later is
  discarded. The linked `grep` skips named pipes, devices and sockets, and
  stops walking when its context is cancelled.

- The composer model and the model a turn requests stay the same when the
  signed-in account catalog is refreshed. An empty conversation follows only a
  user-configured default. The catalog's first name is stored on the
  conversation the first time it is needed, including the name the composer is
  showing. A saved default that leaves the catalog stays on the button as
  unavailable and is still the name requested.

- Nuwa's model preview now sends the short path fields instead of each stored
  row. Version and dependency warnings stay. Storage provenance, timestamps
  and on-demand detail stay on `read_work`. A later call in the same request
  does not repeat that snapshot when the request already contains every current
  id and summary. The same folded chain still graded 80/80 against 71/80.
  Eighteen later calls omitted the snapshot and still contained all 80
  identifiers. That rerun used 967,270 tokens and 641.6 s, more than the
  earlier Nuwa run, so the joint objective remains unmet. (`F-136`, `C-037`)

- Recorded one folded stage chain in `evals/nuwa/RESULTS.md`. The conversation
  held none of the 80 identifiers and notes held 71. The default executor wrote
  the first 71; Nuwa's saved executor, dispatched by a different planner, wrote
  all 80 in order. That arm took 310.5 s and 458,618 tokens against 107.2 s and
  86,326. The joint completion/speed/token objective remains unmet.

- Explicitly repair removed worker providers using the selected conversation model; preserve historical model selections, worker identity and permissions across restart. Ordinary model switching keeps its existing scope (#162).

- The planner and executor menus in a project dialog accept another ready
  model. The list stays above the dialog, and choosing one keeps the dialog
  open.

- A Nuwa project saves a planner model and an executor model. Later turns use
  the planner. A new worker role uses the executor, and a different `model_ref`
  is refused before a worker starts. Same-role resume keeps the recorded
  binding. Closing Nuwa keeps the pair. A project that has not saved one keeps
  the previous explicit `model_ref` rule. (`F-136`, `C-037`)

- Selecting transcript text and then clicking elsewhere dismisses Add to
  chat. A click that does not paint a new range no longer leaves the menu
  up when the browser collapses that range after the pointer is released.
  (`F-180`, `C-011`)

- Phone direct chat retries one transient cloud page fetch inside the same
  tool budget, and returns a recognized search or fetch failure to the same
  model. Streamed text stays visible and the failed tool keeps its card.
  Authentication, permission, cancellation and unsafe requests still stop
  the turn. (`F-211`, `C-006`)

- Opt-in adaptive exec observation can deliver a short command's original
  terminal result before the next manager request after a same-turn wait.
- Added opt-in managed execution for ordinary manager turns on macOS and
  Linux. The existing `exec` can yield an owned process to the background.
  The engine streams progress and delivers completed commands on the next
  model request. The manager can look up or wait for an individual session.
  Fresh output renews the observation window while the command stays owned
  by the turn. A configured provider's reported remaining request budget
  prioritizes verification and delivery near the limit. Commands can tune
  their initial observation window and preserve pipeline failures. Repeated
  output can refer to its original tool result. Simple sleep-based polls wait for an owned process to
  finish. Explicit delays run as written. Repeated identical failures return
  the original error and ask the manager to change its approach. The engine
  stops an owned group after a sustained, kernel-confirmed job-control stop.
  (`F-130`, `C-009`)
- Opt-in recovery can continue one ordinary manager generation that spent its
  output budget on reasoning before any answer or tool call. The same turn
  keeps the original input, tool identities and remaining request budget.
  (`C-009`, `C-035`)

- Agent-eval comparison can refuse a candidate that drops a reference task's
  pass rate, omits the task, or adds a harness error. The check is opt-in and
  stays out of `make check`. Incomplete usage is incomparable rather than zero.
  A spec hidden-rule failure is marked when the visible tests passed, and stays
  unknown when its Trace is missing.

- Nuwa verification is a separate check, and the host allows one verify and one
  fix per turn and shared record. Another `spawn_agent` is refused before a
  worker starts. Ordinary work does not use the allowance. (`C-037`)

- Long MCP calls show the server's latest progress in the conversation,
  including folded work on desktop and Web. The final result replaces the
  live status when the call settles. (`F-176`, `C-041`)
- MCP execution logs correlate host-side elapsed time, deadlines and failure
  phases with the tool call ID in Trace. Compatible servers can report typed
  phase timings over progress notifications. (`F-176`, `C-041`)

- Nuwa's shared preview keeps the prerequisite chain after the conversation is
  folded. A kept record's omitted prerequisites stay on `path`, in dependency
  order, inside the existing tool-result budget. (`C-037`)

- Added opt-in incremental implementation guidance for ordinary manager turns.
  The experimental setting defaults to disabled.

- Added an optional default reasoning level for model calls without an explicit
  choice. Worker model bindings retain their selected level across restoration.

- Fixed iOS 27.2 terminating the app during startup because the native shell
  had not adopted UIKit's required scene lifecycle. A single scene loads the
  existing bridge and forwards cold and warm URL/universal-link callbacks to
  Capacitor. The iOS sign-in browser presents from that scene so its login
  sheet remains visible after the migration.

- Added Desktop/Web MCP servers on Settings → Tools for local stdio and remote Streamable HTTP/SSE
  tool servers, write-only environment/header credentials, explicit connection
  inspection and tool/schema catalogs. Enabled servers provide namespaced lazy
  discovery/call proxies to subsequent toolsets, with ordinary results and Trace;
  plan and Nuwa read-only modes exclude them. Connection failures preserve
  built-in tools, and uncertain calls are not automatically retried. MCP resources,
  prompts and OAuth login are not included. (#154, `F-176`, `C-041`)

- Fixed a signed-in PC staying offline after one failed hub registration or
  dial, including when its network address disappears. The desktop retries in
  the background, from one second out to fifteen, until the socket connects.
  Stop, sign-out and saving settings cancel that wait. Refreshing account
  status still only reads the current result.

- Added removal of a phone's own model endpoint from Menu → Models. The first
  tap asks for confirmation, and account models in that list cannot be removed.
  Existing direct chats stay on the phone. A new chat moves to a remaining
  endpoint; a chat already open on the removed endpoint keeps that choice.
  Returning from that saved chat also selects an available endpoint for a new chat.
  (`F-230`, `C-013`)

- Fixed unpublished scheduling answers retrying indefinitely after invalid
  classifier responses. Each candidate now defers after three consecutive
  request failures, three consecutive invalid responses, or six total attempts,
  retaining both counters across restart. Desktop and phone retry details show
  safe validation reasons and the exhausted limit; committed schedules and
  the unsupported-claim correction allowance stay unchanged. (`F-150`, `F-160`,
  `C-009`, `C-012`, `C-029`)

- New conversations honor the selected account model source before starting
  their manager, while explicit provider choices retain their identity. (`C-040`)

- Fixed account-model publication so a catalog fetched for a credential that
  has since signed out, or been replaced, is not what login or logout leaves
  behind. (`F-171`, `C-040`)

- Nuwa shows a recorded turn and author for isolated work in the collaboration
  graph, with a different arrow style from explicit dependencies. The shared-work
  tool explains how to link the prerequisites actually used. (`F-136`, `C-037`)

- Mermaid diagrams fit inside the reading column so the whole figure is visible.
  Zoom in, zoom out, actual size, and fit scroll inside the diagram instead of
  widening the page. (`F-120`, `C-005`)

- Fixed macOS renderer recovery so the remaining replacement attempt requires
  a new failed foreground paint probe. A successor waiting for its first paint
  reports where its probe stopped. (`F-115`, `C-034`)

- Fixed desktop stalls and phone reconnects caused by scanning unrelated turns
  during history evidence checks in long conversations. (`C-036`)

- Fixed Nuwa shared-work feedback for an unknown update ID. The tool now
  explains how to create a record or look up an existing ID and version
  before trying again. (`C-037`)

- Nuwa's `record_work` tool tells managers and workers which statuses and
  artifact paths are valid and how to choose an evidence field. (`C-037`)

- Mermaid diagrams render when a label identifier ends in `url` before a
  parenthesis. CSS `url()` and `@import` still stay as source. (`F-120`, `C-005`)

- Manager commentary confirmed to contain no scheduling-success claim appears
  before its tool call in live chat and replay. Unadmitted claims stay out of
  public events and forked worker input. (#152, `C-009`, `C-022`)

- Worker history guidance follows the tools the worker receives. When
  `query_history` is absent, the worker can report the evidence it needs to
  its delegator. (`C-037`)

- Phone EPUB previews show the filename once and give the remaining space to
  the page. Tap left or right to turn pages and tap the middle to show or hide
  the chapter list and Download. (`F-224`, `C-020`)
- Nuwa dispatch explains when a shared-work tool is already mounted so an agent can
  correct its workspace tool selection and keep the task instructions. (`C-037`)

- Phone workspace previews show received bytes and a percentage as files
  load. Each new chunk renews the waiting window, and delays show a waiting
  status. PNG, JPEG, GIF and WebP now preview up to the 32 MiB phone read
  limit. Download can be requested while loading and starts when the same
  transfer finishes. (`F-224`, `C-020`)

- Nuwa's Collaboration panel shows the current conversation's latest turn and
  links to its Trace and files when no shared work or workers are in view. (`F-136`)

- Moving a conversation no longer lets a subsequent turn collect retained
  workers from its former project or lets those workers read its shared work.
  Moving the conversation back preserves the original worker generations. (`C-037`)

- Nuwa Collaboration updates evidence links in open project views when their
  source conversation moves to another project or back. (`F-136`, `C-037`)

- Editing and resending a source message refreshes open Nuwa Collaboration
  views. Deleting a moved conversation also removes the shared work and
  versions it authored in former projects. (`F-136`, `C-037`)

- Nuwa can select the workspace tools needed for a new worker. The worker
  retains the selection when continued or restored. (`F-136`, `C-037`)

- Nuwa agents can cite their own durable tool replies by call ID when recording
  shared work. Retained and restored workers can cite new replies recorded by
  a later manager turn while preserving their original author. (`F-136`, `C-037`)

- Fixed phone Markdown previews so the text size controls scale headings,
  tables and highlighted code with the rest of the document. (`F-224`)

- Fixed desktop render-cover sampling behind dialogs. The translucent black
  overlay retains an sRGB color that the native sampler can read. (`C-034`)

- Fixed worker and Nuwa turn recovery after upgrading a project conversation
  with unrecorded turn ownership. Startup fills legacy SQL NULL owners once
  per row. Explicit standalone owners still conflict with a later move into
  a project. Goal Continue refuses a conflicting worker checkpoint before
  creating a turn and can retry it once ownership is corrected. (`F-136`,
  `C-037`)

- Added an opt-in `memory.review_deduplicate_feedback` experiment that removes
  duplicate fields from aggregate memory-review refusals while preserving each
  issue's evidence and repair details. The default feedback format stays in use.

- Changed desktop, Web and phone styling to Tailwind CSS v4, keeping the
  existing colour tokens. Markdown fences on both apps now use the Code Block
  with on-demand Shiki highlighting and follow the current light or dark
  theme. Unknown languages stay plain text. Copying still returns the fence
  text, including whitespace and literal markup. File listings, diffs and
  shell rows keep their existing highlighting. (`F-120`, `F-220`, `C-032`)

- Added a next-step suggestion in the PC composer (`F-146`, `C-039`). After a
  visible reply, the empty composer shows one likely next message. Tab inserts
  it; Enter sends it. Settings → Swarm turns it off. Older configs that omit
  the key stay on, and a settings save that omits the field keeps the stored
  choice.

- Fixed workspace HTML preview so SVG `href` and `xlink:href` cannot keep an
  app or loopback URL, and ZIP deflate stops when output passes its declared
  size. (`F-140`, `C-005`)

- Added workspace previews for HTML, CSV/TSV, DOCX, XLSX, EPUB and PPTX on
  desktop, Web and phone. HTML renders in a sandboxed artifact and can switch
  back to source. CSV/TSV renders as a table. DOCX, XLSX and PPTX render the
  package contents, and EPUB renders chapters without scripts. Download stays
  an attachment. SVG remains source. (`F-140`, `F-224`, `C-005`, `C-020`)

- Added a manager tool to update the current project's global description when
  asked. Later turns load the saved description. Stale agent edits are refused,
  and saving unrelated PC project settings preserves the latest description.
  (`F-120`, `C-038`)
- Show the verified NOSEC account name in the Desktop account menu, Phone
  settings and Mobile user center. Mobile uses readable PC names for the
  account picker and saved PC chips, with compatible labels for older gateways.
  (`F-210`, `C-006`)

- Changed PC **Settings → Phone** to show account status, explicit sign-in and
  device connections first. The default service needs no manual Hub, token or
  authentication-mode entry. A read-only configured-server summary preserves
  existing self-hosted addresses; manual settings are under **Advanced /
  self-hosted server**. Opening the page or advanced controls does not sign in,
  save settings or change legacy/anonymous pairing. Default addresses remain
  owned by Go configuration. Explicit account login drains pending settings
  writes and adopts the server receipt without another save that could restore
  legacy mode or interrupt authorization. (`F-210`, `C-006`)

- Added a circular PC account entry at the bottom of the left rail, including
  when the list is hidden. Its independent dialog retains browser confirmation
  codes, device fingerprints and explicit new-device recovery; anonymous local
  use, Settings and the app menu remain available. Explicit sign-in enables
  NOSEC while preserving the configured Hub, and account/Phone status share one
  reader and mutation fence outside the transcript. Avatars use local name
  initials. (`F-210`, `C-006`)
- Added current-device NOSEC sign-out with a visible signing-out state. Go
  stops owned links, confirms Gateway revocation, then removes only the
  acknowledged local credentials/proofs; unsupported, denied or failed remote
  confirmation retains proof for retry. Replacement identities and unrelated
  credentials, device keys, models and conversations remain protected. This
  does not sign out the browser or every account device. (`F-210`, `C-006`)

- Moved mobile Web-tool status into **User center → Web tools** to free space
  above conversations. The conversation header’s settings icon opens User
  center without leaving the conversation. (`F-211`)

- Fixed worker observations and tool receipts after a structured restart
  checkpoint reaching the model twice. Recovery retains independent summaries,
  unknown-operation warnings, unread messages and legacy seed-only histories;
  distinct same-text events remain separate. Receipts with a cropped original
  call remain historical data without fabricating an execution or breaking
  other tool/result pairs. Tool output cannot impersonate the host handoff cue.

- Recorded a separate 27-attempt AppWorld dev comparison with complete usage:
  assigned Nuwa succeeded on 7/9 tasks versus baseline 4/9, with more tokens and
  slower successful pairs. Preserved the preceding accounting interruption and
  actual model/role observations; the joint performance objective remains unmet.

- Recorded separate explicit-low generic and public AppWorld dev observations.
  Neither demonstrated the joint success/speed/token objective; the AppWorld
  preference produced no DS requests. Official failures, incomplete costs and
  absent successful time pairs remain visible in `evals/nuwa/RESULTS.md`.

- Fixed task evaluations losing the original request or grader error when
  engine cleanup also failed. Separate provisional and cleanup receipts retain
  both causes; incomplete cleanup or finalization evidence stops the batch.

- Added optional frozen per-arm reasoning levels to paired evaluations. The
  runner confirms the existing thread API selection before starting work and
  records its actual value; protocols without a selection send no override.

- Added optional per-arm project instructions to paired evaluations. The full
  instruction is frozen in the protocol while common task and fixture identities
  remain comparable; actual model routing is still measured from execution.

- Fixed Nuwa worker buttons hiding the recorded model and status from
  accessibility clients. Their names now include the actual role, recorded or
  unknown model, reasoning setting and state while preserving worker navigation.

- Added opt-in Nuwa project collaboration: task-derived planning and recursive
  delegation, catalog-based worker model selection, versioned shared
  tasks/facts/artifacts and a live project dependency view. Worker configuration,
  model identity and parent/generation ownership survive continuation and
  recovery; mode edits affect subsequent turns. Reported evidence remains a
  claim to inspect. Added a frozen, interleaved generic evaluation protocol;
  offline/mock checks do not establish real-model efficiency, native acceptance
  or CyberGym results. (`F-136`, `C-037`)

- Fixed task evaluation fingerprints changing after Python graders generated
  bytecode caches. Record reconciliation now accepts either prompt-valid
  component representation and checks every requested value against trusted
  source records. A uniformly regraded 27-run generic comparison found no
  success-rate improvement; timing, routing and incomplete usage limits are
  recorded in `evals/nuwa/RESULTS.md` without repeating model requests.

- Fixed an iOS crash while receiving streamed model replies, including after
  NOSEC sign-in. UTF-8 chunk boundaries now respect a consumed `Data` buffer's
  actual indices, preserving split Chinese and emoji bytes across callbacks.

- Scale phone preview line spacing with headings, tables and code so enlarged
  text keeps readable line boxes. (#139)

- Fixed enlarged phone preview tables trapping vertical document swipes in a
  small internal scroll range; horizontal table scrolling remains available. (#139)

- Hardened packaged-phone acceptance to select the actual model dialog radio,
  preserve upgraded anonymous QR counter baselines and verify Gateway execution.
  Native iOS input dismissal follows the observed keyboard controls; Android
  cleanup retains probe failures and requires every owned process to exit.

- Isolated the native preparation hook-shape fixture from unrelated host PIDs,
  retaining real child launch/cleanup assertions and the production runner's
  fail-closed inventory behavior.

- Signed-in accounts use server Web Search and Web Fetch by default. Desktop
  **Settings → Tools → Web tools run on** selects Automatic, This device, or
  Server cloud; anonymous Automatic execution remains local. Account cloud
  calls retain the ordinary function schemas, cancellation, result caps and
  Trace, and denied/failed cloud requests never execute locally as a fallback.
  Existing Desktop authorizations without the server's fixed API-Key binding
  require a fresh NOSEC sign-in. (`F-130`, `F-170`, `C-006`, `C-009`)
- Separated phone-direct Web tools (Automatic, Cloud server, Off) from PC
  conversation execution (Follow PC, This PC, Server cloud), independently saved
  by Gateway/account. Follow PC inherits its global policy even when the phone
  signs in; explicit cloud uses the PC's own authorization. Existing shared Local
  choices migrate to phone Off plus PC This PC; Cloud choices remain explicit.
  PC metadata reports a credential-free default-route/local-receipt snapshot for
  the next turn, rather than claiming live server grants. (`F-211`, `F-230`,
  `C-006`, `C-013`)
- Phone-direct Chat/Responses can use cloud Web functions with tool-capable
  server or personal models. Automatic without an approved, unexpired session
  keeps ordinary chat; explicit Cloud refuses before model dispatch without one.
  Errors never change models, remove tools and retry, or fall back locally.
  Gateway 401 invalidates only the matching session; 403 triggers account
  revalidation while retaining the mounted conversation and pausing new API calls.
  Confirmed approval restores access; pending/rejected or failed verification
  isolates it. Refusal headers release unread bodies immediately, and native
  stream preparation is cancellable. Personal-provider 401 does not sign out
  the Gateway account. (`F-211`, `C-006`, `C-013`)

- Added an opt-in, source-paired worker-result context-reference experiment with actual Registry/ADK/provider calls and reversible-input checks. Its 30-session comparison did not clear the declared efficiency and semantic-quality gates; product behavior is unchanged. (#137)

- Added an opt-in, task-derived Super-agent monitoring decision trial with frozen inputs, private execution evidence and independent review. Its 52-round measurement did not clear the adoption gate; product behavior is unchanged. (#137)

- Existing anonymous phone-to-PC pairings automatically move to the same NOSEC account when the complete Hub endpoint, full host key and owner match. The saved PC, current selection and thread remain; the old transport closes before the selected PC reconnects with its managed ticket. Shared issuance prevents refresh/Connect races, a failed local save retries the returned credential, and unrelated Hubs/accounts stay independent. Sign-out does not restore retired anonymous tickets. (`F-211`, `C-006`)

- Kept Mobile User center overlays inside the device safe area so the title and Close control remain below the iOS status bar. Review-only pages retain their existing layout. (`F-211`)

- Android NOSEC sign-in uses the default external browser through the official Capacitor 7 launcher. Login metadata and browser acknowledgements have cancellable fifteen-second waits, so a missing native reply cannot leave checking active indefinitely. iOS keeps its Browser sheet. (`F-211`, `C-006`)

- Clarified account-mode PC selection and offline recovery without asking for a QR or manual Hub setup; anonymous QR guidance remains available. (`F-210`, `F-211`, `C-006`)

- Fixed managed Gateway control and model discovery to retain WebView redirect rejection and cancellation through Capacitor's HTTP patch; managed browser model streams reject redirects while private provider compatibility remains unchanged. (`F-211`, `F-230`, `C-006`)

- Added Mobile NOSEC account sign-in, review isolation and a default Gateway address. Approved users can select an online same-account PC without a QR, remember and reconnect that PC, and use authorized server models without a PC. Anonymous QR pairing remains available. Server sources, phone providers and PC catalogs retain separate identities; signing out removes managed credentials and tickets while preserving private providers and anonymous pairings. (`F-211`, `F-230`, `C-006`, `C-013`)

- Clarified PC and phone goal banners: paused labels and reasons describe automatic pursuit, and the timer is explicitly the goal's age. A completed manual reply retains the goal's durable pause until explicit resume or completion. (#131)

- Fixed native startup readiness to reacquire only a fully recorded, incomplete initial AX Role observation within its original deadline. Structured helper read refusals retain the first error and never authorize input from a partial graph. (#135)

- Fixed release recovery for an already qualified, allocated but unpublished source after main advances. The existing `--source-dir` path validates its complete frozen workset and source scope while retaining native, package, State and remote identity gates; new allocations still use latest main. (#134)

The repository grew from a swarm orchestration library into a desktop
co-working app built on it. The library API is unchanged except where noted
(`Restore`, `PlantFinished`, `RunConfig.RestoreWorkers` / `FinishedWorkers`,
`SetMaxConcurrent`, `SetAgentTimeout`, `SetMaxTurns`, the one-hour default worker lifetime).

- `F-210` / `C-006`: An uncertain device sign-in retains one candidate per
  origin/public key and normal retries recover it before an older active receipt.
  Explicit replacement requires proven rejection; retry resets that private
  marker before network work, and synchronized scoped cleanup cannot delete a
  concurrent retry's proof or another origin's records.

### Added

- Mobile: create and edit paired-PC projects from the home menu or New conversation,
  including project instructions, PC workdir, memory and Nuwa planner/executor models.
  Saves preserve untouched fields and keep failed drafts for retry.
- Mobile: render Mermaid in conversations with fit, zoom, actual size and source
  copy. Paired PC next-step suggestions can be inserted as editable drafts.
- Mobile: tapping outside selected transcript text dismisses Add to chat.

- `F-171`, `C-040`: The official server is now the primary model source on the
  desktop. A first-run welcome offers **Sign in to the official server** with
  **Use my own model service** and **Not now** as equal alternatives; once
  signed in, the account's models appear first in the model picker and in a
  card at the top of **Settings → Models**, as a runtime-only provider
  (`gateway:<hex>`, never written to `config.yaml`) whose credential stays in
  Go. `/api/meta` gains `account_models` and `ui.welcome_dismissed`,
  `/api/models` rows gain `source`, and `models.default_source`
  (`account`/`provider`) picks the source of new conversations (an existing
  setup with a working provider migrates to `provider`). A conversation on an
  account model whose sign-in is gone fails with `account_login_required`
  instead of using a same-named private model.
- `F-211`, `C-006`: A phone with no computer opens on a sign-in-first page;
  scanning, pasting a pairing link and your own model service are under **Other
  ways**. A signed-in phone lists its computers on the home page and in Add a
  PC, and connects once, right after sign-in, when it has no saved connection
  and the account has exactly one online computer.

- `F-224`, `C-020`: Phone file previews offer image zoom in/out, 100% and fit
  controls, plus text-size adjustment/reset for Markdown, source and plain text.
  Controls stay visible while content scrolls; downloads retain original bytes.

- `F-210` / `C-006`: Settings → Phone supports explicit NOSEC sign-in for a
  managed Gateway alongside compatible legacy hubs. The desktop opens the
  system browser, shows the public confirmation code/fingerprint and review
  state, and waits for explicit device authorization and a live PC connection
  before offering a pairing QR. Go keeps all proof and connection credentials
  private, binds them to the configured origin/account, cancels stale work and
  supports explicitly confirmed recovery after a PC credential is revoked.
  Older raw credentials remain readable by this client; downgrading after a
  schema-1 private record is written requires pairing reconfiguration or the
  original compatible private credential backup.

- `F-140`: PC workspace image previews offer zoom in/out, a zoom percentage,
  actual size (100%) and fit-to-window controls. Enlarged images remain fully
  reachable by scrolling; refresh, changing images and reopening reset the fit.
  Loading or failed images cannot be zoomed, and downloads keep the original
  file bytes.

- Desktop/Web model retry waits offer **Retry details** with the actual waiting
  steps/Agent identities, service failure count and scheduling-verification
  diagnostics. Shared cooldowns collect waiting callers into one explanation;
  live delivery, history and rewind preserve attribution without exposing private
  answer payloads or treating every waiting caller as a failed request. Legacy
  receipts without a known scope omit source-specific attempt counts.

- `F-120`, `F-140`, `C-005` (Issue #133): desktop and Web Markdown render
  `mermaid` fenced diagrams using a bundled, lazy-loaded renderer. Diagrams
  follow the current theme and retain source copying; incomplete streaming
  fences and syntax errors preserve readable code. Generated SVG is displayed
  as an image rather than inserted as active document content.

- A project-local [native testing fast path](docs/NATIVE_TESTING_FAST_PATH.md)
  documents existing commands, exact-input reuse, scenario selection, bounded
  retries and cleanup, with separate preparation/queue/execution timing.
  Existing test and publication gates are unchanged; no VM migration or new
  runtime automation is introduced.

- `F-410`, `C-036` (Issue #128): **Summarize project history** opens a titled
  conversation in the selected project without replacing the existing draft.
  Managers and workers choose read-only `query_history` SQL over retained
  originals, including planning and Memory-off turns. Project-bound views
  prevent SQL from selecting another project's records; standalone conversations
  retain the global history view. The host resolves canonical source references,
  displays complete original records with their actual attribution and locations,
  and separates model proposals from that evidence. Invalid or changed sources
  withhold publication through the existing durable answer admission path.
  Raw SQL rows remain bounded and cancellable with explicit truncation; private
  drafts, unpublished candidates and recovery checkpoints stay excluded.
  Offline adapter/UI regressions and opt-in synthetic model measurements have
  separate evidence; source fidelity does not prove semantic recommendation
  quality or native acceptance.

- `F-420`, `C-025` (Issue #125): **View details** on memory-review notices and review status
  expands saved additions/deletions. Committed note edits and skill
  create/patch/delete retain available full before/after snapshots; old records
  and changes without snapshots explicitly show previews only. Details remain
  collapsed until opened and survive history replay through stored events.

- `F-150`, `C-009` (Issue #125): goal-cap regressions wait for the durable
  `goal_capped` receipt before sending a human message. A delayed cap write
  verifies that runtime idle alone does not establish a recorded pause; the
  existing unpaused-budget and explicit-resume behavior is unchanged.

- `C-003`, `C-004`, `C-009`: fuzz and property tests (`docs/TESTING.md`,
  "Fuzz and property tests"). Go native fuzz targets state the workspace path
  and cron next-fire properties; their committed failing inputs run in plain
  `go test`. A seeded history replay property drives the real desktop history
  code through random interleavings of pages, worker logs, SSE and rewinds and
  compares the result with a fresh open of the server's log. Together they
  found the workspace, cron and history replay faults fixed in this release.
- `C-003`, `C-008`: every engine test's stored log is audited when it ends:
  unique seqs, nothing left inside a rewind, no row naming a turn its
  conversation lacks, nothing owned by a deleted conversation
  (`docs/TESTING.md`, "Engine event log audit").
- `C-003`: `models/stream/EventStream.tla`, a TLA+ model of stored and
  streamed event order: subscriber lag and catch-up, `Last-Event-ID`
  reconnect, rewind and engine restart. `make model-check` runs it with the
  lifecycle model; the shipped rewind marker design breaks both of its
  invariants, and each removed ordering guard breaks one.
- `F-150`, `C-009`, `C-012`: `models/scheduling/ScheduleAuthorization.tla`
  independently models human cancellation, durable waiting authority and
  create/replace/report rearming across original human-event order, one-shot
  claims, destination edits, repeated DELETE, restart and compaction.
  `make model-check` includes seven safety properties, fault switches and
  reachability witnesses. It re-finds the original cancellation-authority gap
  and identifies the claimed-one-shot, manager-cancelled and stale-retarget
  faults below. Its bounded protocol is paired with real boundary regressions;
  it does not prove language interpretation or Go/SQLite atomicity.
- `C-009`, `C-012`: `models/scheduling/WakeConsentTimeline.tla` separately
  checks two schedule IDs through two human allowances, two first cancellations
  and ordinary continuation, with classification completing out of order.
  It checks latest source identity as well as permission, duplicate DELETE
  idempotency, pending refusal and storage refusal. This is a finite authority
  timeline model; schedule rows and running checks remain in the separate
  scheduling model. A historical control re-finds the original missing human
  withdrawal; other seeded controls test guards rather than claim new bugs.
  A real store regression covers out-of-order classification, both cancellation
  IDs, later allowance creating a wait, and denied create/replace/rearm without
  modifying a pre-existing active wait.
- `F-110`, `C-001`, `C-027`: `make model-check` runs TLC over
  `models/lifecycle/EngineLifecycle.tla`, a TLA+ model of the restart handoff,
  Stop before restoration, parked-worker checkpoints, idle exit and shell
  presence. The current design passes four safety invariants; the designs
  before d77e8d4 (deadline killed the sole replacement) and f341e05 (window
  opened before presence, non-atomic idle exit) are found again as
  counterexamples, as is each removed guard (`restoreMu`, `lockFinish`,
  parked checkpoints, full `ActiveWork`). Reachability witnesses keep the
  invariants from passing vacuously. Opt-in: needs Java and fetches the pinned
  TLC release once; see `docs/TESTING.md`.

- `F-430`, `C-010`: host/UID/project verification admission serializes the local
  release entry across independent copies and waits on live manual validation
  or unknown process state. Private queue/owner evidence retains actual identity;
  the observer never signals another task or treats old owner rows as an idle host.

- `F-430`, `C-010`, `C-031`: resumable local release verification with offline
  dependency/source preflight, exact-input headless receipts, bounded parallel
  stages and queue/execution timing. Ordinary native startup has a distinct
  engine/window/pixel entry; one-shot login approvals bind current-frame points.
  Existing native and publication gates remain required.

- `make eval EVAL_PROVIDER=<id>`: opt-in task-completion evals against a real
  model (`tools/agent_eval.py`, tasks in `evals/tasks/`). Each run owns a
  temporary data directory and engine, grades files and answers
  deterministically, and reports duration, tokens per caller (manager,
  workers, host-side policy/review/title calls), delegation and skill use.
  Not part of `make check` or CI; see `docs/TESTING.md`.
- Eval tasks for delegation economics: `multi-dir-survey-large` (twelve
  services, ~555 KB), `multi-module-bugfix` (six independent packages) and its
  `-slow` variant. The report adds cached tokens and cache hit rate per caller,
  a delegated-versus-solo split (duration, tokens, correctness) and the
  manager's own tool calls made while a worker was running.
- Eval tasks `spec-modules`, `spec-modules-selfreview` and `spec-modules-review`
  measure whether an independent worker's review of a manager's work catches
  README rules the author misses, against the author re-checking itself and
  against no review. Rule tests stay outside the workspace: a `command` check's
  `argv` may use `{task_dir}` for files kept beside the task. On `glm-5.3-flash`
  every finished run met every rule, including the unreviewed ones, so review
  cost about 2.3 times the tokens for no change; delegation policy is unchanged
  (details in `docs/TESTING.md`).
- Evals compare models: `--model` (`make eval EVAL_MODEL=…`) runs another
  model of the same provider, `--max-completion-tokens` sets the output cap
  a run is measured under (reports state it), and `tools/agent_eval_compare.py` puts several
  evidence directories side by side (passes, median tokens and time, manager
  calls, spawns, prompt size, first-call cache share, tasks whose pass rate
  differs, failed checks).
- Eval tasks can replay the human messages that follow the prompt (`replay`:
  steers, answers to `ask_user`, later turns, each timed from the prompt).
  `tools/trace_to_eval.py` turns Trace timelines into such a task under
  `output/replays/`, with optional starting files and `--redact`;
  `--task-root` runs them. `csv-aggregate-steer` grades a mid-turn steer.
- Review fixtures `spec-edges` / `-selfreview` / `-review` (README rules that
  go against the usual library call or habit), `spec-conventions` /
  `-selfreview` / `-review` (plus repository-wide conventions) and
  `spec-dense` (one module with thirteen interacting rules), and
  `tools/agent_eval_prereview.py`, which grades a run's files as they stood
  when the manager first collected a worker's report next to the final
  files. Measured on `dsv41-flash-1017` and `glm-5.3-flash`: reviews the
  manager chose itself fixed real misses (a header collision, Python's
  4300-digit conversion limit escaping, an overflow rule), requested reviews
  added no catches, and review cost two to four times the tokens.
  Independent review stays the manager's choice; there is no automatic
  review step (details in `docs/TESTING.md`).
- The Memory panel shows what each skill costs (its index line in every
  prompt, its body per view) and how much of the skill index comes from
  skills no agent has opened. Memory responses carry `index_chars`,
  `body_chars` and `skill_index`; catalog tidy shows the reviewer the same
  sizes for each stale candidate.

- `F-170`: `swarm.policy_reasoning_effort` (Settings → Swarm → Policy check
  thinking) sets the reasoning level for the schedule-claim and wake-permission
  classifiers, defaulting to `low` rather than the conversation's level.
  `tools.result_max_chars` (Settings → Tools → Tool result limit, default
  40000) caps every tool result entering the model's context, keeping head
  and tail around an omission notice; `exec` without `max_output_kb` gets a
  matching per-stream capture budget; its final JSON is capped structurally.
- A `no_matching_schedule` correction's `model_retry` receipt carries a
  structural `unmatched` diagnosis (scope, stated fields, candidate count, the
  closest row's mismatches) so Trace explains it without the claim's text.

- `F-140`, `C-004`, `C-005` (Issue #119, macOS `v0.1.45`): open workspace files from the PC Files tree
  to view Markdown, UTF-8 text/source and common raster images. Markdown
  supports rendered/source views; the preview provides copy, refresh, download
  and native file-manager reveal. Reads are bounded to 8 MiB, HTML/SVG stay
  escaped source, and closing or changing conversation cancels the old read.
  The shared pending batch aligns mobile version metadata to `0.1.45`;
  this desktop publication leaves mobile native acceptance and uploads pending.

- `F-180`, `C-011`: select integrated-terminal text and use **Add to chat**
  to attach it to the current composer with its source tab, conversation/project,
  initial directory and shell. References use the existing editable, durable
  quote draft and selected-text message format; commands are included only
  when selected, without guessing later directories or exit status.
  Streaming output in another pane preserves the settled selection menu.
  Desktop publication: `v0.1.43`; mobile version/build remain unchanged.

- `F-430`, `C-031`: add internal case-owned preparation and final App admission,
  with bounded login/frame approval and a same-birth power handoff. Preparation
  children share the original lock, deadlines and cleanup; cross-process expiry
  projects the original work budget onto system RAW and retains frame wall expiry.
  Credentials remain
  in memory and missing SDK lock fields remain unknown. This fixes a test
  handoff gap; it does not establish the white-screen trigger or native package
  acceptance (Issue #94).

- `F-115`, `C-034`, `C-001`, `C-012`: preserve the last observed probe boundary
  before automatic renderer recovery, distinguish snapshot errors from pixel
  mismatches, and identify replacement validation phases and safe lease HTTP
  failure categories. The original white-screen trigger and formal package
  acceptance remain unresolved (Issue #94).

- `F-170`, `F-230`, `C-009`: document and regress the existing Chat Completions
  compatibility with legacy `reasoning_content` and newer vLLM `reasoning` in
  JSON replies and live deltas. Offline adapter and PC/phone UI tests preserve
  empty/null fallback, legacy precedence, thoughts, history and Trace without
  adding a duplicate parser or changing runtime behavior.

- `F-420`, `C-025`, `C-012`: requested project memory tidy can promote notes to skills and demote short declarative skills to notes, with source-preserving checks, budget validation, partial-write receipts and original-turn Trace. Project controls now say **Tidy memory**; shared-library tidy remains skills-only (Issue #99).

- `F-420`, `C-025`: record agent skill views in a separate usage sidecar, expose usage and configurable `memory.skill_stale_days` in Settings and Memory, and retain advisory stale candidates in tidy results and original-turn Trace. Merges sum usage; copies start unused (Issue #99).

- `F-115`, `C-034`, `C-012`: macOS windows validate actual painted probe pixels,
  attempt one reload, then perform bounded attach-only window replacement with
  the original engine and durable per-turn diagnostics. Sleep/focus grace,
  cumulative cross-process budgets, private successor packages and confirmed
  ownership transfer prevent restart loops and unintended task restarts (Issue #94).
- `F-145`, `C-033`: local composer snapshots persist text, quotations and original
  attachment/image bytes independently of the engine's HTTP port. CAS revisions,
  clear tombstones, fixed send targets, first-send source retention and explicit
  uncertain-send handling protect content across reload and rendering recovery
  (Issue #94).
- `F-130`, `F-160`, `F-222`, `F-330`, `C-035`: retain per-generation interruption causes and recovery states in the transcript, agent detail and original-turn Trace. Interrupted thoughts stop showing Thinking; restored workers retain their identity and running state instead of being marked failed (Issue #95).

- `F-170`, `F-220`, `C-006`, `C-009`: paired phones can read and edit the PC's worker, provider first-byte and stream-idle timeouts through Menu → PC timeouts. A narrow encrypted RPC patch excludes credentials and unrelated settings, rejects invalid edits atomically, and keeps read/save errors local to the sheet (Issue #82).

- `F-430`, `C-031`: add `make native-smoke` for one automated offline guest round
  with worker/tool/Trace assertions, native window content and screenshot checks.
  The case runner records phase/total timing and applies a default 60-second
  whole-round success budget including cleanup. Expiry cannot skip cleanup;
  cold build/transfer and long recovery tests retain separate explicit scope.
- `F-430`, `C-031`: native desktop acceptance has a guest-only case runner with
  serial ownership, fresh app/home/cache/data/workspace per case, bounded process shutdown
  and cleanup receipts on success, failure, timeout and cancellation. Physical
  hosts and cases following incomplete cleanup are refused. Native tests use
  UTM `ci-macOS` and do not take over the user's host desktop.
- `F-430`, `C-010`, `C-031`: add a read-only checkout delivery check for fix ancestry and optional served frontend asset hashes, preserving unrelated edits. Checkout-launch behavior is accepted in `ci-macOS` from an identified copy of that exact source and dirty content; host delivery and guest native behavior are separate results.
- `F-175`, `C-030`, `C-012`: providers can explicitly select Responses and configure cloud built-in tools (`web_search`, `web_search_preview`, `file_search`, `code_interpreter`) with their parameters in Settings or YAML/API. Cloud tools coexist with local functions, preserve clickable sources and retain attributed Trace receipts without local execution. Existing providers keep Chat Completions with no cloud tools. Invalid drafts pause automatic saving.

- `F-140`, `C-028`: sent image thumbnails in desktop and Web conversations open the selected saved image in a window-fitting preview. Mouse and keyboard activation, loading/error states, Escape/backdrop/Close dismissal and return focus are supported after sending and reloading; closing the preview keeps the running task going.
- `F-170`, `C-009`: each PC model provider has an editable first-byte timeout (default 30 seconds), independent of the existing stream idle timeout. Older settings clients preserve a saved first-byte value when omitting the new field.

- `F-120`, `C-026`: desktop project creation and editing now offer a system directory picker. Cancelling keeps the current path; selection failures show an inline error. Manual entry and the empty managed directory remain available, and the browser explains the desktop option. Directory selection uses files in place and retains save-time validation. The native folder confirmation button is usable without extension filters.

- `F-420`, `C-025`: Settings → Memory can set a separate reasoning level for automatic and manual turn review. Empty retains conversation inheritance; conversation work, catalog tidy, model and output cap are unchanged.

### Changed

- `F-211`, `C-006`: Account mode no longer waits for an explicit choice when
  the phone has no connection and the account has exactly one online computer
  (replaces "never auto-connect"); several computers, an existing connection,
  a relaunch or a failed attempt still leave the choice to the user.
- `F-171`, `C-009`: The first-run setup banner offers sign-in and own-model
  setup together, and no longer appears for an account whose models are ready.

- `F-130`, `C-025`: Desktop/Web `memory` add/replace/remove rows now use
  edit-style collapsed line counts and highlighted diffs of the affected note.
  Successful writes retain complete before/after entry snapshots; old receipts
  label their request-fragment preview, refused calls keep their error and
  attempted change, and duplicate additions show no change without dumping the
  full memory entry list.

- Engine fixtures prepare independent disk Stores with bounded concurrency and
  use instance clocks for retry-policy waits. Every database still runs its real
  migrations; normal runtime timing, race coverage and real HTTP deadline tests
  remain in place. Complete engine samples fell from 781s to 345–349s on the
  measured host; this does not establish a one-minute suite budget.

- Contributor workflow: ordering protocol changes start in their TLA+ model
  (`AGENTS.md`, `docs/TESTING.md` "Model first"). A suspected fault becomes
  a model switch, and a counterexample counts only once a test reproduces it
  on the real code before the fix. A new model is accepted after it re-finds
  a known fault.
- The manager prompt no longer repeats the delegation tools' call details or
  the concurrency cap; those live in the tools' descriptions, which carry the
  live cap (about 2.6K fewer prompt characters). Measured on
  `dsv41-flash-1017` and `glm-5.3-flash`: same pass rates and the same
  spawning. The Waiting gate, the Delegating policy and the Answering
  guardrails stay: removing each changed behaviour on both models
  (`docs/TESTING.md`, "Prompt audit on two models").
- `F-130`, `F-150`, `F-410`, `C-008`, `C-009`, `C-012`, `C-019`: align final
  goal-continuation prompts with worker ownership; separate running and finished
  pending results. A generation-bound collection wait can resume once per turn
  after all bound workers finish, without renewing correction allowances or
  bypassing real collection; Stop, ordinary cap pauses and restart retain their
  boundaries. Attribute retained worker model requests at request admission,
  preserve auxiliary-call attribution, and carry bounded generation/collection
  identities into briefing and successful review inputs (Issue #120).
  Rewind also removes metadata owned by deleted turns when it was recorded
  before their user event, preserving earlier retained turns' evidence.
- A successful `schedule_wake` / `schedule_task` receipt carries a `cadence`
  note saying whether the armed wait is one-shot or recurring. A manager that
  armed a single `delay_s` wake and then described it as a repeating check was
  refused by the answer check, re-armed the same wake and was refused again;
  the contract is unchanged (a recurring claim still needs an `every_s` or cron
  wait), the manager is now told what it armed.
- Schedule-claim matching: "check again in N seconds" is now backed by an
  every-N-seconds wait as well as a one-shot of N (a one-shot re-armed with
  `report_schedule next_in_s` is exactly that row), and a stated clock time
  matches a wait whose next run is within a minute of it instead of to the
  second. A recurring claim is still refused unless an `every_s` or cron wait
  backs it. The refusal's `unmatched` Trace diagnosis adds the compared
  `delay_s` / `every_s` numbers, never the claim's words.
- The manager prompt tells the manager to do only work no worker was given
  while workers run, and not to repeat a worker's investigation; it waits when
  the next step depends on their results. The `schedule_wake` tool text states
  the configured minimum interval and what to use when a third of the estimate
  falls below it.
- `F-420`, `C-025`: `memory.review_reasoning_effort` blank now means the
  background default `low` instead of the conversation's level; set `inherit`
  to keep the previous behaviour. Only that default is optional: an endpoint
  rejecting it with HTTP 400 gets one retry without `reasoning_effort`.
  Review prompts also refuse to save a skill for the finished request itself
  or for steps an agent takes without guidance.
- The manager prompt asks it to verify delegated work from the evidence workers
  cite and spot-check deciding or conflicting claims, rather than rereading
  every source a worker already covered.
- The manager prompt names the workspace directory after all generic text
  instead of in the middle of it, so the generic prompt is one prefix shared
  by every conversation. On the eval provider a conversation's first manager
  call had 4480 of about 6900 prompt tokens cached (65%) across 149 runs and
  5760 (83%) across ten back-to-back runs after the change. The eval report
  adds the first-call cached share.
- The manager's fixed prefix (system prompt plus tool schemas) is about 1.6K
  characters (5%) shorter on every model call: the delegation and ask sections no
  longer restate what the tool descriptions already say, and workspace tools
  stop advertising `base_dir`, which a worker once filled with the home
  directory. Calls that still send `base_dir` keep working.

- `F-120`, `F-130`, `F-150`, `C-003`, `C-008`, `C-022`: keep every PC goal-session
  answer visible by default while reasoning and tool details start collapsed in
  user view. Successful compaction becomes secondary status with a labelled
  inline briefing disclosure; failed compression and other notice cards remain
  visible. Preserve history order, completion footers, search and live activity
  (Issue #113).

- `F-130`, `F-160`, `C-029`: relax shared-origin recovery admission after the
  probe's first decoded nonempty body, reasoning or tool-call delta, so a long
  successful stream no longer holds other conversations and models until EOF.
  Headers, role-only/empty/usage-only deltas and error frames still keep the gate
  closed. Only that probe's final result resets or advances failures; parallel
  results during it cannot change the streak or later generations. Truncation
  still returns `io.ErrUnexpectedEOF`, retains usage and renews cooldown without
  cancelling admitted calls. Non-streaming completion, Stop, isolated scheduling
  classification, retry/watchdog budgets and zero-wait notice rendering keep
  their existing boundaries.

- `F-430`, `C-031`: native smoke checks its prepared helper, current caller's
  control permissions and guest console/login state before app copy/launch.
  Classified refusals retain raw evidence within the existing round budget;
  an unknown lock state or a ready probe cannot accept native behavior.

- Pace offline Go functional-test streams at 1ms per unchanged asynchronous
  chunk; application and Playwright demonstrations retain 18ms. Dedicated
  live-stream tests explicitly retain their original pacing, with chunk-order,
  cancellation and per-pool isolation regressions. Runtime deadlines and test
  coverage are unchanged.

- `F-150`, `F-220`, `C-009`, `C-006`: ordinary PC/phone messages no longer resume capped, blocked or idle standing goals. They answer only the current request, retain the pause and auto-turn count, including a scheduling-claim failure cap and its diagnostic, and leave Start available. Explicit goal resume starts pursuit again; unpaused human steering still resets the consecutive count. Paused replies use ordinary iteration limits and cannot borrow goal worker ownership.
- `F-150`, `C-009`: guide open-ended goals to ask once for observable completion criteria before a new investigation slice, without changing continuation limits, idle tool accounting or `complete_goal` completion evidence.

- `F-430`, `C-010`: prepare source batch `0.1.41` for the scheduling-answer fix and previously accepted mobile work. macOS publishes independently; Android/iOS release-package acceptance and publication remain pending.

- `F-430`, `C-034`: withdraw the fixed-duration soak agreement for Issue #94 at
  the user's request and stop that investigation. Retain existing failure and
  cleanup evidence; optional harness profiles and other tasks remain unchanged.

- `F-145`, `C-033`: composer drafts continue saving automatically while normal
  loading, saving, saved and sending states leave no draft status or Delete draft
  control in the input area. Guidance and recovery actions appear only for
  save/restore failures, conflicts or uncertain sends, and hide after resolution.
  Disabled inputs keep those recovery actions available; read-only views remain disabled.

- `F-430`, `C-010`: allocate source batch `0.1.39` for phone history-loading
  and reconnect fixes. Explicit human-requested urgent releases can retain a
  reason while relaxing aggregation wait and the local TestFlight daily policy;
  source, native, signing, immutable assets and availability checks still apply.

- `F-430`, `C-010`: align the phone package and derived development iOS settings
  with the allocated, unpublished `0.1.38` source batch. TestFlight archives keep
  their independently selected marketing version; publication remains gated.

- `F-110`, `C-001`, `C-027`: running and parked startup recovery failures now
  both produce failed Trace receipts and a typed `RestoreFailures` aggregate,
  while independent conversations continue. `ResumeOrphanedTurns` returns its
  accepted count together with aggregate causes instead of hiding handled errors
  behind a nil error; callers must inspect both results.

- `F-150`, `C-009`: completing a standing objective immediately removes its
  composer goal strip on desktop/Web and paired phones, including after reload
  or reopening the conversation. Stored goals, completion state, results and
  history remain, including a localized phone completion notice from the
  lifecycle event. Desktop completion notices stay outside collapsed goal
  sessions regardless of their order with the final answer. Unfinished paused,
  blocked and waiting goals retain their controls. Completed strips no longer
  offer Start; explicit recovery APIs and the manager's `reopen_goal` remain
  available.

- `F-130`, `C-002`, `C-009`: explicitly queued human messages now start as
  independent FIFO turns after an ordinary error or failed scheduled check.
  Original failures and future wakes remain intact; an empty queue, Stop,
  cancellation and restart do not trigger an extra turn (Issue #86).

- `F-430`, `C-031`: add an opt-in native QA campaign admission callback under
  the actual driver lock, before owner/exit receipts can be replaced. Checks
  refuse by raising an exception; callback return values do not decide admission. Refusal
  preserves earlier records; busy, admission, owner-write and action/exit paths
  close their own lock. Two-process races and real filesystem failures regress
  this internal boundary; default full6 launch/resume policy is unchanged
  (Issue #94).
- `F-430`, `C-031`: expose an optional internal launch check after both driver
  logs open and immediately before publication, preserving default CLI and
  run/resume behavior. Callback refusal retains the claim and original failure
  without creating a driver. Native QA now retains actual before/after/sent
  HTTP input bodies and separate HTTP MIME/metadata; offline stage acceptance
  rereads them, validates exact bytes and decoded image dimensions, and binds
  the evidence validator in the runtime fingerprint. Old case evidence remains
  unchanged and these HOST checks do not accept native recovery (Issue #94).
- `F-430`, `C-031`: add an optional internal after-wake callback after the
  original wake log, sharing the original cycle Deadline with recovery checks
  and slow I/O. The fixed 8-second snapshot leaf, pmset commands, cycle/whole-case
  budgets and wake-event cleanup are unchanged. This exposes a QA seam without
  claiming actor integration or native sleep/wake acceptance (Issue #94).

- `F-430`, `C-031`: native QA file-panel traversal requests a fixed five-attribute
  batch per distinct scanned node, retaining complete graph/unique Open checks
  and the existing visit, depth and eight-second bounds. Top-level success does
  not hide per-attribute errors; typed AXError wrappers and CFNull missing values
  remain separate, with no individual-read fallback. Filename discovery stops
  consuming auxiliary text while fixed batches still request it. Query strategy
  changes do not prove native speed, historical timeout causes or attachment
  acceptance; original bytes and durable draft ACK remain required (Issue #94).

- `F-430`, `C-031`: require positive AX element type, `AXWindow` role and owner
  PID before native QA window actions, with explicit object lifetime and real
  helper counterexamples. Resilience application-only activation performs no AX
  lookup or raise; later window/pixel acceptance remains mandatory. Empty smoke
  snapshots retain their not-ready result, action deadlines and file-panel
  acceptance stay independent. Snapshot alone can report native registration
  pending after the kernel case guard, without native activation or AX access;
  wrong PID/bundle and mutation before registration remain refusals. The
  existing window deadline also bounds this startup phase. This changes QA tools, not the frozen App or
  earlier acceptance records (Issue #105).
  Recovery rules retain current session/owned-assertion evidence and separate
  input-actor cleanup from finite power-owner takeover under the original case
  lock, deadlines and failure cleanup. Active assertions do not prove continuing
  guest unlock; these rules do not accept the application or add a runner mode.
  Recovery checks also distinguish a direct child's bounded exec transition
  from PID/birth ownership and verify transferred helper executable modes.

- `F-430`, `C-031`: change native QA file-panel acceptance to separate a complete
  roots/role/children/button-title graph from auxiliary filename text. Failed or
  non-string auxiliary reads remain recorded unknowns with their original AX
  status; another successful filename witness and exactly one distinct Open are
  still required before Press. Required read/type failures, missing witnesses,
  ambiguity and traversal/deadline limits still reject. Bound cached-node error
  evidence without hiding later required failures; final original bytes and saved
  draft ACK remain mandatory. This changes QA acceptance, not the App or the
  historical b837/5008 results (Issue #94).

- `F-430`, `C-010`: allocate source batch `0.1.37` for accepted Issues #101 and #103 after the cumulative first-parent commit threshold. Mobile package metadata shares that batch version; TestFlight marketing version stays on its successful train. Each installer retains independent native acceptance and publication gates; allocation does not claim upload or delivery.

- `F-130`, `F-330`, `C-019`, `C-002`, `C-027`: ordinary turns without current goal/wake ownership must collect every worker's current generation with `wait_agents`, or explicitly discard it with `close_agent`, before publishing completion. An early final receives one durable same-turn correction; repetition pauses for human Continue/Stop while preserving the original workers. Continue grants one further attempt, and restart retains collection state, correction allowance and human pauses. Finished close receipts remain `already_finished`, rather than fabricated cancellation (Issue #103).

- `F-420`, `C-025`: unify notes/skills classification by permanent versus on-demand loading, applicability-focused descriptions and workflow-local constraints; clarify both Memory panel descriptions and split memory translations (Issue #99).
- `F-110`, `F-220`, `C-001`, `C-027`: publish a reachable restoring engine before task recovery, expose progress on PC and phone, and reject new work until recovery precedes scheduling. Share indexed recovery snapshots and retain per-turn restore timing in Trace.

- `F-430`, `C-010`: prepare numeric candidate `0.1.36` with matching mobile
  package metadata before the exact-source Mac installer acceptance. This is a
  local acceptance candidate; native gates and publication remain pending, and
  no tag, installer upload or TestFlight delivery is implied.
- `F-150`, `C-009`: scheduled checks and Run now accept a nonempty text result
  without calling a tool or `report_schedule`, preserving automatic tool
  selection. Only a wholly empty response with no real tool result or explicit
  report receives one same-turn continuation before a visible error. Explicit
  quiet reports keep precedence; ending a check does not complete its standing
  goal or verify external work.

- `F-130`, `F-170`, `F-330`, `C-009`, `C-019`: new worker lifetimes default to one hour in the library and app. Existing positive configured values, active deadlines and the three-failure watchdog budget retain their meaning. Live registries have synchronized `SetAgentTimeout` and `SetMaxTurns` setters for subsequent worker execution (Issue #82).

- `F-430`, `C-010`: prepared complete source batch `0.1.35` with mobile package/build `135` after the cumulative main-commit threshold was met. Only Android and iOS require publication for the accepted phone code-highlighting change; TestFlight keeps its independently selected marketing version. Earlier public Mac batches retain their original source, packages and native acceptance gates.

- `F-430`, `C-010`: prepared unified source batch `0.1.34` with mobile package/build `134` for the complete accepted main. Required Mac, Android and iOS platforms share this batch source; TestFlight marketing version remains independently selected, and each platform retains its own acceptance and publication gates.

- `F-430`, `C-031`: native smoke prepares a source-identified direct AX helper
  with the candidate, then validates it during timed rounds without compilation.
  The helper verifies the case WebView, exact input and unique enabled Send;
  screenshots are bound to the case's window owner. This removes per-attribute
  System Events requests from the normal round.

- `F-430`, `C-010`: native acceptance recovery instructions now require executing the audit's next action and trying an available isolated native control path when one channel fails. Already authorized routine recovery does not wait for renewed approval; accepted source/package evidence stays bound to its actual scope when main advances.

- `F-130`, `F-150`, `C-009`, `C-027`: a failed scheduled check hands unfinished workers to their executable standing goal or active same-thread wake instead of treating the manager error as the end of every worker. The failed turn/run remain errors and unread; ordinary model rejections and exhausted transient retries do not automatically block the goal or immediately start another goal turn. A durable `workers_retained` receipt precedes the error and gates restoration of a failed check's workers; restart also requires current ownership and preserves the manager's failed outcome. No owner, human Stop, context-budget exhaustion and the worker-watchdog failure limit retain their stop boundaries (Issue #89).

- `F-130`, `F-330`, `C-003`: streamed model notifications and stored events carry optional `message_id`, preserved by remote and TUI adapters. The additive SQLite column leaves legacy events unchanged; each new model output receives a distinct identity (Issue #88).

- `F-430`, `C-031`: `native_macos_case.py --timeout` now shares the default
  60-second whole-round budget. Deliberately longer native scenarios must pass
  an explicit larger `--budget` as well as their scenario timeout.

- `F-130`, `C-002`, `C-028`: desktop and Web Escape no longer stop a running task. Escape continues to close image previews, Find and other local overlays; stopping a task uses the composer's explicit Stop button, including after repeated Escape presses.

- `F-430`, `C-010`: prepared unified source batch `0.1.33` with mobile package/build `133` after the cumulative main-commit threshold was met. Android and iOS use this complete source batch; TestFlight marketing version remains independently selected, and macOS publication waits for its exact-package native acceptance.
- `F-170`, `C-009`: a provider's stream idle timeout no longer shortens its first-byte wait when set below 30 seconds. Set `first_byte_timeout_seconds` explicitly to retain a shorter initial wait; older files otherwise use the 30-second default.
- `F-130`, `C-019`: a new forked worker receives non-System manager conversation as historical context. Manager System/personality and orchestration instructions are excluded; the worker retains its own assignment and tools. Same-worker resume and the manager history are unchanged.

- `F-170`, `C-009`: a provider's stream idle timeout no longer shortens its first-byte wait when set below 30 seconds. Set `first_byte_timeout_seconds` explicitly to retain a shorter initial wait; older files otherwise use the 30-second default.

- **Breaking** `F-120`, `C-026`: non-empty working directories keep their path whitespace through save and runtime resolution. Callers must send the intended absolute path without decorative padding; all-whitespace input still selects managed storage. Previously stored normalized paths require no migration.

- `F-110`, `F-130`, `F-150`, `C-001`, `C-027`: replacing an engine now automatically checkpoints active/background agents and resumes unfinished work within one 30s launch budget, without a terminal confirmation. Worker summaries remain best effort and never count as task completion; histories, unread messages, human pauses and timeout budgets survive handoff. Checkpoint failures explicitly stop replacement. Older engines use bounded event-based recovery.

- `F-430`, `C-010`: prepared mobile package `0.1.32` and development iOS build `132` metadata for the existing allocated batch; platform publication remains pending and TestFlight marketing version is selected independently by the release adapter.
- `F-150`, `C-009`: a scheduled check cannot complete the standing objective while its own manager-created conversation wake remains armed, including a newly armed wake ID after a one-shot fired. The final check may complete after cancelling that wait; the reverse call order and parallel tool calls cannot rearm the same continuation after completion. Conflicts return recoverable `goal_schedule_conflict` results. Human-created waits and independent jobs retain their own lifecycle; existing completed goals are not automatically reopened (Issue #79).

### Fixed

- `F-120`, `C-003`: Desktop and web **Retry** resends the latest failed turn's
  original input in one click. It reuses the stored text, images and
  quotations and rewinds from the original message. Older retry records
  identify that message through their stored source turn.

- `F-150`, `C-009`, `C-012`: manually cancelling a conversation wait now
  durably prevents the manager from creating another wait when the user sends
  an ordinary continuation. Only later explicit human permission allows the
  manager to arm another conversation wait. The cancelled row and human-action receipt commit together; model
  cancellation and independent jobs retain their own cancellation semantics.
  The first human deletion also records authority for a consumed one-shot or
  manager-cancelled row, preventing report rearm or a new ID from bypassing the
  cancellation. It preserves the running check and its real turn/run result;
  deleting terminal history does not start a goal turn. Duplicate DELETE uses
  the original local human receipt and preserves a later explicit allowance.
- `F-150`, `C-009`: destination edits recheck active/paused status inside
  their transaction before freezing historical run kinds. A stale PATCH after
  cancellation or a consumed one-shot refuses without partially changing the
  destination, state or run history.

- `F-120` (Issue #143): returning to the live edge clears an earlier turn-navigation target.
  Later messages, history pages and queued navigation frames no longer pull
  the transcript back to that older turn after **Jump to latest**, scrolling
  to the bottom or sending a new message.

- `F-130`: update `eino-tools` to the source containing `3664a9a`. Default
  `web_fetch` tries its existing browser renderer once after a DataDome-signalled
  HTTP 401/403, preserving the configured proxy and returning an error if
  rendering fails or still produces a challenge. Ordinary authorization errors
  remain errors; this does not establish real-site bypass success.

- `F-150`, `F-160`, `C-009` (Issue #132): schedule-claim admission preserves an
  unspecified destination instead of inferring an independent job from a cron
  or recurring check. Explicit scopes require a quoted scope witness, and an
  extracted schedule ID must occur in the claim's passage. Code binds the
  exact persisted object and checks explicit scope, state, cadence, time
  and current-turn receipts. Generic claims with multiple eligible objects
  refuse with `no_matching_schedule` and structural `ambiguous_identity`, using
  the existing single correction. Verification does not rearm waits or publish
  private candidate passages.

- `C-036`: the desktop chat no longer shows raw `query_history` SQL as a
  sparkle notice card. The `history_read_started`, `history_report_requested`
  and `history_registry_inherited` engine receipts fell through to the
  reducer's unknown-kind notice after a reload. They now appear only in the
  Trace Full log, and a guard test requires every stored event kind to have an
  explicit desktop transcript decision.
- `C-036`: an ordinary turn that reads history, for example to reuse an earlier
  approach, keeps its own answer. Previously any `query_history` call forced the
  manager's final answer into the strict source-report JSON, withholding
  ordinary operational answers. Only an explicit `history_report:true` request
  (directly or through an inherited Registry) selects that protocol, and the
  manager prompt carries the protocol only then.

- `F-130`, `C-029`: an immediate gateway 503 that explicitly rejects routing
  because no provider is healthy now waits inside the original model call
  through shared 5/10/20/30-second cooldowns. It no longer exhausts the turn's
  two model-error retries or emits interrupted/recovered generation states for
  those rejections. Every sent request keeps its call record; the successful
  probe response continues directly. This recovery has no additional total
  deadline, while Stop, caller deadlines and worker watchdogs still apply.
  Ordinary failures and accepted requests that hang keep their existing retry
  budgets. Post-turn briefing and automatic memory review skip an origin whose
  route outage remains active, without claiming a completed review or saved notes.
  Briefing, memory reviews, titles and manual compact retain their original
  single-request failure policy if they first discover an outage. Manual compact
  has no active turn cancellation owner and cannot start a continuous wait.

- Phone reasoning-only groups use one initially closed Thought control, removing
  the extra activity-summary layer. Mixed tool groups keep their work summary,
  and the same thought retains its disclosure choice as tools join or leave
  (Issue #129).

- `F-160`, `C-009`: successful wake/task arming and report rearming receipts
  include the persisted RFC3339 `next_run_at` alongside `cadence`. When a
  scheduling claim fails against an active in-scope plan, the one manager
  correction receives the closest row's actual timing and mismatched fields,
  and must correct prose without rearming merely to justify it. Verification
  still reads plan rows, retains the strict one-minute boundary and never
  includes withheld candidate quotes in correction or Trace.

- `F-420`, `C-025` (Issue #130): memory review returns all independently
  discoverable proposal problems together before any write, including evidence,
  numeric and capacity errors in one operation. Capacity receipts distinguish
  additional savings from free space and give the candidate usage and exact
  content allowance; automatic repair shortens related notes or merges the new
  supported facts while retaining scope, conditions, negation and numeric spelling.
  Unrelated memory, iteration limits, source guards and revision checks remain.
  Private repair details stay outside durable diagnostics.
  Sidebar unit fixtures also use one current timestamp so the seven-day preview
  window cannot make unrelated validation expire with the calendar.
- `F-224`, `C-020` (Issue #122): downloading a previewed phone file now opens
  Android/iOS system file saving instead of relying on an unsupported WebView
  blob download. It preserves the original bytes and reports actual completion,
  cancellation or a retryable failure; browser downloads remain available.

- `F-130`: expanding a desktop/Web `skill_manage patch` now shows the original
  added/deleted text instead of only the skill name, with line counts on the
  collapsed row. History replay retains the same diff and failed patches keep
  their error beside the attempted change.

- `F-110`, `C-027` (Issue #127): restart recovery validates an accepted human
  answer against its own tool-call identity, so earlier rejected or uncertain
  `ask_user` calls cannot block a later confirmed answer. Missing or conflicting
  checkpoint identities still refuse recovery, and genuine unanswered questions
  retain their original wait.

- `F-220`, `C-006` (Issue #121): opening a phone conversation whose recent
  events paint no main-conversation items automatically reads existing history
  pages until an item is visible, history ends or the cursor cannot advance.
  Live turn status and streaming output remain current; late automatic/manual
  pages cannot exhaust a newer cursor. Read errors keep the opened view without
  automatic retries, and Earlier remains available for additional history.
  The backend's 24-event watch window and frame budget are unchanged.

- `F-220`: the phone composer no longer repeats a persistent queue hint below
  its controls. Follow-up, Steer, Stop and the visible queue retain their
  existing behavior.

- `F-120`, `F-220` (Issue #123): Markdown tables retain a font-relative
  readable minimum column width, so long descriptions do not squeeze short
  Latin or Chinese labels into one-character lines. Desktop/Web and phone
  conversations and file previews keep content-weighted columns, long-token
  wrapping, GFM alignment and horizontal scrolling within wide tables.

- `C-008`: deleting a conversation or project while a turn, worker or
  post-turn review was still running no longer leaves its late writes on disk.
  The finishing turn's answer, transcript and model-call row, a worker's
  reasoning and `finished` receipt, and the review's `memory_review` were stored
  after the deletion committed, under a conversation nothing could open or
  delete again. Insert triggers on the conversation-owned tables now refuse a
  row whose conversation no longer exists. Rows left behind by earlier builds
  are not removed.
- `C-008`: editing and resending a message while the post-turn memory review
  was still running no longer leaves the reviewer's model-call row under the
  removed turn. The rewind deleted that turn's model calls, but the review's
  call finished afterwards and stored one again.
- `C-003`: editing and resending a message from another device is no longer
  lost by a desktop that was lagging or reconnecting. The cut was a seq-0
  broadcast sent after the record lock was released, so catch-up never replayed
  it. That desktop kept the removed rows, a row recorded at the same moment could
  arrive before the cut and be erased, and after an engine restart the replacement
  turn reused seqs below the reader's `Last-Event-ID` and was skipped. The cut is now a stored
  `rewound` event written in the same locked section as the truncation; the
  desktop and the phone apply it live or on catch-up and treat it as already
  applied in history pages. The phone previously ignored the cut altogether.
  Found by the new event stream model before the fix (`docs/TESTING.md`).
- `F-150`, `C-009`: the desktop no longer acts on a slash command token in
  the middle of a message. `explain the /plan mode` entered plan mode with
  only `mode`, `… /goal more` set a goal from the words after the token, and
  `fix the /compact docs` cleared the draft and compacted the conversation;
  the engine, the phone and HTTP read those lines as ordinary messages, and
  now so does the desktop. After existing text the menu offers goal and
  compact, not plan. The engine and the desktop also agree on U+FEFF and
  U+0085 as whitespace and on when an apostrophe opens a quotation, so a line
  pasted with a byte-order mark is the same command on both. Found by a new
  differential run between the two parsers (`docs/TESTING.md`).
- `F-130`, `C-003`: desktop history replay now paints the same conversation as
  a fresh open, whatever order the tail, older pages, worker logs and SSE
  arrive in. A live snapshot that arrives after its worker log delivered the
  stored checkpoint or tool result no longer revives a finished worker or
  reopens a completed call. A tool row first seen live takes its stored seq,
  so editing a later message keeps it. A rewind at or below the oldest loaded
  row keeps earlier rows loadable instead of reading the empty page as the
  start of the log, and a worker log's rows stored after another client's
  truncation no longer stretch that rewind over the replacement turn. A worker
  resumed inside the loaded page counts as part of its turn.
- `F-150`, `C-009`: a cron wait at the first hour after a spring-forward gap
  no longer skips the daylight-saving start day. `0 3 * * *` in New York,
  computed from 01:00 on that day, used to fire a day late: the missing 02:00
  mapped back to 01:00 and the fallback stepped a whole hour past 03:00. The
  fallback now advances one minute, so every absolute minute is examined.
  Found by the new fuzz target `FuzzCronNextAfterIsTheFirstMatchingMinute`,
  which compares the next fire with a brute-force minute scan across five
  zones; its failing input is committed as a seed.
- `F-410`: `⌘K` filters unrelated commands during conversation search instead
  of leaving every action visible, using their visible localized labels as
  well as aliases. Searching, no matches and request failure
  have distinct feedback; failure filters the local fallback, and server-ranked
  keyword/semantic results keep their order.

- `F-420`, `C-025`, `C-012` (Issue #126): memory-review evidence and numeric refusals return
  the rejected operation and structured repair feedback, so the reviewer can
  correct source references, exact quotes and unsupported numeric spellings
  together before resubmitting the complete batch. Repair details remain private
  to the model loop; source authority, numeric spelling, atomic note commit and
  the existing iteration budget remain unchanged.

- `F-130`, `C-003`, `C-019` (Issue #120): keep worker-collection decline
  receipts in Trace without adding a raw JSON chat card after Reload or older
  history loads. PC live events settle the matching wait without changing
  worker lifecycle; Stop and late cancellation receipts retain their identity.
  The shared phone event list forwards the same internal receipt and sequence,
  while the phone's existing renderer keeps it out of chat.

- A stopped eval harness (SIGTERM, SIGHUP) now stops its own engine and
  deletes the temporary data directory that holds the provider key, instead
  of leaving it behind.
- An eval `command` check's failure detail now ends with the command's
  stdout, so a hidden-rule runner's list of failed rules is no longer cut off
  behind a traceback.
- Preserve the selected workspace path verbatim in the manager's shared-prefix
  prompt layout, including trailing spaces or tabs; a trimmed sibling is a
  different directory (`C-004`).

- Distant valid RFC3339 timestamps no longer pass the schedule-claim one-minute
  window when time subtraction saturates.
- Noisy `exec` results remain complete JSON even when both streams contain
  escaped characters or the call specifies a larger capture budget. The final
  encoded-character cap keeps failure/exit/error metadata and stream head/tail;
  an extremely small limit retains the valid metadata envelope.
- Workers are told the workspace directory in their own system prompt, so a
  worker no longer guesses relative paths from its instructions alone.
- `exec` with a `cwd` that does not exist returns a failed result naming that
  directory (`did not run`, omit `cwd` to use the workspace) instead of the OS
  error that blamed the shell binary. It is a result, not a Go error: a tool
  error ends the whole turn, which is how a guessed directory used to abort it.
- `schedule_wake` refusals for a too-short `delay_s` / `every_s` state the
  minimum interval in seconds, so the manager can retry once with a valid value.

- `F-220`, `F-222`, `F-223`, `F-230`, `C-006`: phone process rows now keep each
  thought behind its own initially closed disclosure. Explicit open/closed
  choices survive that entry's streaming updates and completion; opening the
  outer process list alone no longer mounts reasoning text. Paired conversations,
  sub-agent details, direct chat and Clients share the control without changing
  answers, tool disclosure or PC presentation (Issue #118).

- `F-430`, `C-031`: publish native preparation test readiness atomically, so
  partial JSON writes do not replace the intended deadline regression during
  concurrent test execution.

- `F-110`, `F-170`: open terminal tabs now follow light/dark and colour-palette
  changes without reconnecting their shells or losing output. System appearance
  also follows OS colour-scheme changes while the app is running.

- `F-150`, `F-160`, `C-009`, `C-029`: isolate scheduling-answer classification
  from shared origin cooldowns and implicit HTTP reconnects while preserving
  full first-byte/body-idle budgets. After three consecutive request failures,
  retain the unpublished candidate durably and let its executable goal or
  same-thread wake continue with the original turn, Registry, workers and tool
  receipts; ordinary turns use the existing Continue/Stop pause. Invalid output
  retries only its candidate and resets that separate failure count. Restart
  preserves deferral, including provable legacy failure budgets, without
  replaying tools or restoring an older candidate transcript over new work.
  PC/phone chat and history distinguish candidate waits from origin cooldowns,
  show one timed notice per service generation, and omit unknown probe waits;
  Trace retains the actual caller observations. Packaged Android/iOS notice
  regressions retain screenshots and bind web assets to the accepted package
  bytes. No new setting is introduced.

- `F-150`, `C-009`: preserve an existing pause when a human reply fails schedule-claim verification, including unavailable terminal receipts; an idle pause also wins over a stale cap decision inside the storage transaction.

- `F-130`, `F-410`, `C-008`: mark runtime corrections and persist input provenance, excluding transient instructions from later replay, compact inputs and session briefings. Exact legacy cue compatibility preserves independently evidenced human quotations; same-turn correction and worker collection still run.

- `F-150`, `F-160`, `C-009`, `C-003`, `C-012`: classify scheduling assertions
  with explicit stance, time and attribution so denials, status-only reports,
  relayed human prohibitions and ended/cancelled historical waits do not become
  current armed-wait claims. Unsupported affirmative claims retain one
  same-turn correction; a corrected answer without the claim publishes.
  Repeated `no_matching_schedule` failures keep their error and empty final
  without blocking the standing objective as an external dependency. Existing
  goal budgets continue, with a durable cap after three consecutive failures
  of that class. Once capped, ordinary messages answer only that request and retain
  the pause and failure diagnostic; explicit Start/API/RPC resume resets the
  pursuit budgets. Desktop/Web show the completed correction request and terminal
  refusal on separate rows. Classifier outages and malformed output still retry
  only the original candidate without replaying manager work or tools.

- `F-115`, `C-034`, `C-012`: coordinate successor focus from the still-foreground
  parent after its private handoff, avoiding a system-refused self-activation
  request. Bind the child to its kernel birth and executable, respect user app
  switches, hidden/minimized windows and cancellation, and retain bounded guard
  and activation diagnostics. Real nonce pixels and the existing ownership
  handshake still gate takeover within the original deadline. An auxiliary
  identity-observation error cannot replace a real child exit or turn user close
  into another recovery attempt.
- `F-430`, `C-031`: isolate the fault-cleanup regression to its real private
  process namespace and preserve failure evidence before removing temporary
  state. Production inventory admission and deadlines remain unchanged.
- `F-430`, `C-031`: distinguish process-observation command timeouts from the
  actual scenario deadline and retain their original streams before cleanup.
  Cancel owned direct children even when full inventory fails, while retaining
  the refusal latch and data until all descendants are confirmed cleaned.
  Saved-input QA reads durable content and native values instead of requiring
  the healthy-save status text that the composer intentionally keeps hidden.

- `F-430`, `C-031`, `C-034`: preserve complete per-call native helper evidence
  before parsing or shortened errors. Require the successor's own new pixel-ready
  event before QA activation, so the test cannot make a stuck automatic recovery
  appear successful. Regress the formal zero-window activation path and shared
  readiness deadline; product/native acceptance remains a separate result.

- `F-115`, `C-034`: hide the renderer's pixel probe behind a non-interactive
  native cover that follows theme and dialog backgrounds. WebView snapshots
  still verify each complete random challenge; colour sampling failures behind
  an existing cover do not disable detection or trigger false recovery. Native
  painting stays inside the cover bounds even for an oversized dirty rectangle.

- `F-150`, `F-160`, `C-008`, `C-009`, `C-012`, `C-027`: unavailable or malformed
  scheduling-answer classification now retries the original durable candidate
  with capped backoff while retaining its turn and worker ownership. It no
  longer reruns the manager or consumes the correction reserved for confirmed
  unsupported claims. Private candidate decisions and public answer rows commit
  atomically, preventing duplicate publication after restart; Stop, superseding
  human steering, deletion and rewind retain their ownership boundaries.
  Terminal commits clear private candidate transcripts while retaining compact
  decision receipts; failed commits preserve the complete recovery payload.
  Running turns retain only the latest answer transcript, ordered by a private
  monotonic ordinal that survives equal timestamps and clock rollback; report
  action receipts remain available independently. Public handoff checkpoints
  remove unverified normal and raw Responses prose from a copy, retaining
  accepted history, tool calls, reasoning and the private original.
  `report_schedule` saves the original action receipt and defers findings
  verification outside the global scheduling lock, so retrying classification
  does not repeat a committed action. Regression fixtures now bind the actual
  executing turn/Registry and retain private database hooks through cleanup.
  The expanded Go suite has a 25-minute package deadline; individual behavior,
  provider and native acceptance budgets are unchanged.

- `F-150`, `F-160`, `C-009`: scheduling-answer classification now honors the
  provider's configured response-header and body-idle waits without an extra
  30-second total deadline. Valid slower checks no longer force a manager
  correction or stop the task solely at that hidden deadline; cancellation,
  scheduling evidence checks and the durable correction budget remain enforced.

- `F-150`, `F-221`, `C-009`, `C-033`: the phone visibly refuses a recognized
  goal/plan command combined with a nonblank quotation before wrapping,
  clearing or uploading the draft or invoking send/steer. Original text,
  quotations and selected files remain for explicit correction and retry.
  PC and phone reuse the pure command parser; ordinary quoted messages and
  pure-text engine/RPC semantics stay unchanged. Mixed quoted commands show a
  refusal instead of silently becoming ordinary chat without a goal update;
  selected context is not discarded to activate a command (Issue #111).

- `F-110`, `F-130`, `C-027`: reuse the shared recovery snapshot's validated
  human-question call identity when arming and leaving its waiter. Keep early
  answers, wrong/duplicate-answer refusal and Stop semantics while avoiding a
  repeated full-turn checkpoint read. Real-process regressions combine 351
  worker identities, live and parked work, a human pause, uncertain side-effect
  verification, explicit cancellation and same-directory cold recovery (Issue #102).

- `F-210`, `F-220`, `C-006`: phone conversation previews and detail no longer
  load entire event/turn histories. Indexed, projected tail reads preserve
  visible summaries through hidden coordination records. Phone opening uses
  one watch reply for detail and the live edge, with a legacy-host fallback
  and the existing sealed-frame limit. Reconnecting the same device cancels
  its previous watch/catalog handler; Stop and Reload join owned handlers and
  refuse stale connection callbacks.

- `F-115`, `C-034`: retain the latest conversation/project/draft location through
  an independent metadata-only notification instead of waiting for the next
  five-second paint probe. Reload keeps that scope in the original native URL;
  bootstrap Home and stale paint attribution cannot replace a pending restore
  target. A matching location still requires fresh challenge pixels and does
  not extend recovery deadlines. This is an unreleased implementation correction;
  software checks do not establish formal native recovery or publication
  (Issue #110).

- `F-430`, `C-010`: Android publication reuses the exact device-accepted APK
  bound to its batch/version/source/name/SHA-256 receipt. Missing, changed or
  conflicting accepted packages stop upload instead of rebuilding them under
  old acceptance evidence; public-asset retries remain immutable (Issue #109).

- `F-110`, `F-130`, `C-002`, `C-027`: reuse the startup recovery snapshot
  for both manager correction allowances instead of loading the full turn log
  twice before worker restoration. Preserve retry and human-continuation receipts
  across checkpoints; a new human Continue reads its new durable receipt.
  Recovery regressions count unfiltered reads by turn as well as thread and
  retain the original 10-second model-input budget and complete worker history.

- `F-130`, `F-150`, `C-002`, `C-009`, `C-033`: preserve full goal and plan
  arguments through one command dispatch, including literal command tokens in
  the argument. Idle PC actions send one complete command, retaining draft ACKs
  and conversation ownership when work starts concurrently or begins awaiting
  an answer. Commands cannot be consumed as question answers or queued prose;
  plan entry refuses a busy target and keeps its draft. Busy metadata and
  bare planning keep their existing behavior. Trailing goal parsing also keeps
  CJK paths literal, with shared Go/PC regression cases.

- `F-430`, `C-031`, `C-034`: native draft-recovery checks retain the first
  unmet and last observed predicates per check, without extra API/AX calls or
  copied draft content. Diagnostic failures preserve the original exception;
  successful checks refuse missing mandatory evidence. This does not backfill
  earlier native timeouts or accept renderer recovery (Issue #94).

- `F-430`, `C-031`: offline recovery-proof preparation preserves the original
  command exit or timeout when evidence storage fails, attempts remaining
  receipts, and records safe secondary storage details. Successful commands
  still refuse incomplete evidence; no retry or native acceptance is added
  (Issue #94).

- `F-430`, `C-031`, `C-034`: native QA activation derives the original or
  case-owned recovery bundle from the kernel executable. Preserve the original
  anchor, marker, NS identity, unchanged process birth and two-second budget.
  Actual `WriteMacApp` re-signs its copy; the first raw-hash equality review
  missed this product transformation. Different bytes now require an independently
  prepared, pinned actual-writer/signature proof covering full core/metadata
  hashes and all non-signature payload bytes. Regress real signed page/Info
  variants and refuse damaged origins, proofs and targets. Preserve the earlier
  native failure and independent product replacement timeout (Issue #108).

- `F-430`, `C-031`: native renderer/GPU fault QA uses an inline requirement
  with Apple's own anchor and the exact selected service identifier. Its
  two-second strict, all-architecture system-code check explicitly excludes
  resources; distribution App deep/strict verification is unchanged. Signature
  command/output/status evidence is durable before admission, including failures
  and timeouts; failed checks or evidence cannot signal a target. Real CLI,
  wrong-identity and privately corrupted-code regressions cover this boundary
  without rewriting prior native failures (Issue #107).

- `F-430`, `C-031`: native worker QA handles the engine's separate schedule-answer
  policy over keyless loopback HTTP. Exact protocol and known fixture manager
  candidates return empty claims; unknown or malformed requests fail closed
  without consuming or releasing workers. Real HTTP regressions retain the
  original misclassification failure. Recovery rules also require executable
  metadata checks across the actual launch entry before a trigger, preserving
  a never-started entry as a transport failure. App code and installer identity
  are unchanged (Issue #106).

- `F-130`, `F-222`, `C-002`, `C-003`, `C-012`, `C-027`: engine replacement
  preserves the original unanswered human question instead of treating a
  handoff unknown-outcome receipt as its answer. Matching legacy checkpoints
  restore the wait; confirmed answers remain authoritative in both replay
  orders. Durable `ask_recovered` events restore PC/phone forms without
  fabricating another call or exposing private checkpoint histories (Issue #101).
- `F-110`, `C-001`: explicitly disable PC goal controls and focused-editor keyboard/blur saves during engine restoration. A goal edit waits for its actual acknowledgement; refusals retain the current conversation's text and never automatically retry. Late acknowledgements cannot close another conversation's editor. Recovery UI regression now includes an actual page reload and restoration of the original saved-draft scope.

- `F-110`, `C-027`: clarify the existing failed-handoff boundary: retain frozen
  execution and retryable checkpoints, keep readable history/Trace/restart
  diagnostics available, and never treat a surviving engine as proof that
  workers resumed. HTTP failure/repair/retry and fatal startup cleanup now have
  explicit offline regression evidence; production behavior is unchanged.
- `F-110`, `C-027`: preserve the sole replacement engine after irreversible handoff when the old launch deadline expires; explicit cancellation still reaps only the owned child. A Stop received before restoration is durable and prevents checkpoint revival.
- `F-110`, `C-027`: a forward-only startup deadline also preserves a live child that has not acquired the lock yet. Its pending error reports the child's PID/log with lease ownership unconfirmed; a competing holder is never inferred to belong to that launch, and a losing child is naturally reaped after its acquisition fails.

- `F-120`, `F-130`, `C-003`, `C-008`: opening long PC conversations paints the
  tail page before context usage and other metadata finish. The existing
  replay and rune-count formula now read retained user/assistant messages and
  relevant steering/manager-answer events without loading tool bodies;
  compacted answers, retracted steering and missing-answer recovery retain
  their previous behavior. Late responses cannot replace a newer transcript
  or another conversation's running state. Existing databases acquire replay
  indexes automatically when opened; API payloads and pagination are unchanged.

- `F-150`, `C-009`, `C-012`: a trailing `/goal` activates its preceding objective across PC, HTTP and paired-phone sends and steering, including after an older goal completed. Scheduling success claims now require verification against persisted, currently effective plans before manager prose is published; unsupported claims receive one bounded same-turn correction, then a visible failure. Tool and worker activity remain live (Issue #103).

- `F-430`, `C-031`: native attachment QA retains completed helper output and
  the first file-selection timeout's binary streams without allowing cleanup
  snapshots to overwrite it. Missing success evidence fails the case; existing
  action failures retain their cause and the eight-second input is not retried.
  File-panel inspection omits unrelated text after finding the fixture filename
  while retaining complete, bounded graph and unique-Open validation. Failed
  AX reads cannot disappear from the panel roots. Bounded helper stage logs
  preserve new timing evidence without assigning a historical timeout cause.

- `F-430`, `C-031`: native QA helpers refresh activation state through bounded
  main-runloop slices after one activate/raise request per helper action invocation,
  with one monotonic deadline. Failed activation and fill/Send guards retain sampled predicates and
  Press attempt state; resilience activation failures retain key fields in
  stderr. This changes the QA harness, not the application package, and does not
  establish the cause of historical Send failures or accept pending native gates.

- `F-220`, `C-017`: Ask Other now uses the phone's 16px editable text size so
  iOS focus does not leave the answer, navigation and retry result enlarged
  and horizontally clipped. Browser font and packaged iOS viewport regressions
  cover focus, keyboard dismissal, rejection and successful retry (Issue #104).

- `F-115`, `C-034`: native QA requests PNG paste once through the public
  Edit/Paste menu, validating original clipboard bytes, ownership and exact
  enabled foreground menu targets. A transport receipt never replaces the
  unchanged durable-draft/UI acknowledgement checks. Earlier keyboard-input
  timeouts retain their unknown cause; this is not a product keyboard or
  system WebKit fix. Headless tests exercise the actual pure helper guards.

- Tests (`F-110`, `C-027`): verify restart retention of an acknowledged answer
  through its checkpoint, durable tool result and actual model input while the
  response is held. Remove the unrelated whole-turn completion wait without
  extending its deadline or changing runtime behavior (Issue #77).

- `F-110`, `C-027`: isolate lifecycle schedule fixtures from asynchronous
  naming, preventing fixture-owned provider-pool and database-callback races
  under `-race`; native resilience waits also use case-owned explicit titles
  and require the actual schedule row's boolean `title_auto=false` before
  freezing it. Automatic-title behavior remains covered through its real API.

- `F-150`, `C-003`, `C-012`: a human goal resume followed by its new continuation turn shows one notice in desktop/Web chat. Late typed memory-review feedback keeps its own row without splitting that resume pair. Later continuations and independent or manager resumes retain their notices; original `goal_resumed` and `goal_continued` events remain available in Trace (Issue #96).

- `F-115`, `C-034`: retain the last actual draft-save predicates and summaries
  of existing native observations on isolated Mac check exit. A timeout keeps its
  original failure status; later successful cases do not establish its cause.

- `F-420`, `C-025`: clarify existing tidy API failure semantics: internal tool refusals, reviewer errors in HTTP 200 / SSE `done` with saved receipts, and outer fold/view errors through normal JSON mapping or SSE `error`. Documentation only; runtime behavior is unchanged (Issue #99).

- Tests: synchronize interrupted-output retention with a real live partial HTTP stream instead of assuming the manager produced text within 120ms. Keep the stream open until Stop, verify the identical text and output identity after persistence, and retain delayed-start and next-turn coverage without changing runtime behavior.

- `F-430`, `C-031`: native acceptance recovery now selects the existing authorized guest Terminal control path when current exact-target evidence shows SSH helper permission denial and that path is usable. Unknown-state observation and completed acceptance retain priority; the offline audit neither grants privacy permissions nor operates the VM.

- `F-420`, `F-160`, `C-025`: failed tidy Trace summaries use committed note and completed move receipts, preserving saved destination notes instead of claiming they were not saved; a skill-only partial promotion retains the uncommitted-note warning (Issue #99).

- `F-420`, `C-025`: keep ordinary file collisions classified as filesystem rejections while refusing occupied skill directories, including orphaned usage sidecars (Issue #99).

- `F-420`, `F-160`, `C-012`, `C-025`: retain partial memory writes and stale candidate payloads beside storage errors in `zwai trace --full`, so a failed tidy remains reconstructable (Issue #99).

- `F-420`, `C-025`: allow notes pointing to an existing skill without restating its body; unknown names do not bypass duplicate checks (Issue #99).

- `F-110`, `F-115`, `C-034`: checkout re-exec bundles are immutable per executable
  hash and atomically published under a cross-process lock; preparing another
  desktop no longer overwrites or re-signs a live cached executable (Issue #94).
- `F-145`, `C-033`: upload/send failures and missing acknowledgements keep the
  original composer snapshot; navigating during an upload cannot change the
  captured target conversation (Issue #94).
- `F-145`, `C-033`: text-only goal and plan actions reject drafts containing files,
  pasted images or quotations before sending, preserving content those actions
  cannot acknowledge (Issue #94).
- `F-145`, `C-033`: editing a saved attachment snapshot verifies the stored bytes
  still exist with the recorded length; storage loss rejects the transaction
  without advancing the draft revision or retaining partial new files (Issue #94).
- `F-145`, `C-033`: saved inactive composer scopes release attachment caches and
  preview URLs, reload original bytes on return, and retain explicit ownership
  while migration, storage or send acknowledgement is pending (Issue #94).
- `F-115`, `C-034`, `C-012`: recovery diagnostics subscribe through the live named
  SSE path as well as cold history; paired-phone metadata preserves task state
  and does not stop Earlier on an invisible page (Issue #94).

- Tests: keep the PTY working-directory fixture alive through its output and resize assertions, bound blocking reads by closing its own session at the existing three-second budget, then reap its child. This avoids an empty EOF from a successful short-lived command on Darwin without increasing the assertion timeout or changing terminal behavior.

- `F-130`, `F-220`, `C-002`: PC and paired-phone question forms retain label-only options accepted by the host. Missing or unusable option IDs now derive from the label, so live and replayed questions remain selectable instead of leaving the turn waiting without a form.

- `F-430`, `C-031`, `C-010`: add a private-profile ci-macOS preflight with pinned SSH, current shared probes and separate route/NIC/sshd evidence. Fresh process/effect inventory and actual native-case maintenance exclusion protect peer work; one guarded DHCP renewal needs a subsequent pinned SSH probe before repair succeeds. Unknown request outcomes retain their IDs without automatic retry, and VM reboot remains a separate owned action. Access success remains separate from native-window acceptance (Issue #97).

- `F-430`, `C-031`: native-case headless tests wait for fixture readiness rather than assuming one-second process startup. A delayed fixture regresses false failures while retaining bounded scenarios and cleanup assertions; production native-case deadlines are unchanged.
- `F-170`, `F-175`, `C-009`, `C-030`: desktop settings autosave and catalog refresh preserve concurrent phone timeout edits by omitting unchanged timeout fields. Saves merge with the latest detached configuration and publish runtime/cache changes only after atomic persistence succeeds; a failed save leaves current settings intact. Nested cloud-tool options retain their protocol, values and isolation across snapshots and rejected updates; worker ownership and parked restoration read configuration snapshots during saves (Issue #82).

- `F-220`, `F-230`, `C-032`: iOS code-highlighting native tests now reject a light or
  blank screenshot presented as dark. Synthetic image regressions and a focused
  cold-dark path strengthen the existing UI/clipboard acceptance without
  changing phone behaviour or a frozen release package (Issue #93).

- `F-430`, `C-010`: TestFlight availability now reads build-filtered groups
  through the supported public collection and cross-checks each configured
  group's builds. Unsupported build-to-group GETs and combined relationship
  filters are not used; strict delivery gates and frozen schema-1 publication
  proofs remain unchanged (Issue #92).

- `F-220`, `F-230`, `C-032`: phone conversations now highlight recognised
  fenced source, including C++ aliases, with the existing light/dark syntax
  tokens. Paired and direct chat share the renderer; unknown language fences
  stay plain, streamed blocks retain their identity, and Copy code preserves
  the original text and whitespace (Issue #91).

- `F-430`, `C-031`: verified three serial ci-macOS daily native rounds in
  14.50 / 12.30 / 12.06 seconds including cleanup and independent identity,
  process and path checks. Each round has native input/result screenshots and
  offline worker/tool/Trace evidence. The receipt binds its frozen application
  and harness; temporary guest control, wake processes and prepared caches were
  cleaned up. See `docs/diagnostics/native-minute-20261022.md`.

- `F-430`, `C-031`: native AX snapshots serialize `has_web_area` as a JSON boolean, preserving the smoke scenario's strict boolean validation across Objective-C and Python.

- `F-430`, `C-031`: native smoke traverses AX child graphs by element identity,
  so cycles and repeated references cannot become duplicate input controls.
  Empty nodes and repeated edges count toward the bounded traversal work;
  genuine depth or visit limits still fail the case.

- `F-430`, `C-031`: native smoke compares existing resolved bundle identities,
  accepting Darwin `/var` / `/private/var` aliases without accepting another or
  missing bundle. Raw helper stdout, stderr and exit status are retained before
  parsing and identity checks, including failed native responses.

- `F-430`, `C-031`: completed ci-macOS background-channel recovery, precise cleanup of 12 legacy test directories and a leftover fixture, and serial native-window isolation acceptance with per-case shutdown/data removal and host foreground observations. The receipt binds its frozen candidate and does not accept later application changes or a release.

- `F-430`, `C-010`: resume an already public TestFlight-first batch before its
  GitHub tag exists, retaining precise first-public source/build/IPA and strict
  availability evidence independently of later iOS expiry or Apple availability.
  Legacy proof bootstrap is read-only during preflight. Keep new-batch qualification, independent native gates,
  immutable tag/source identity and publication locking intact (Issue #90).

- `F-190`, `C-024`: desktop updates show downloaded bytes and a percentage when the installer size is known, then installation/restart stages. Check and install failures display red alerts; installation retry retains the confirmed version and retries it directly. A failed progress read does not end a pending installation. Installer bodies use a separate bounded download timeout instead of the metadata request's 30-second limit.

- `F-430`, `C-031`: native-case process inspection bounds Darwin `EIO`/`ENOMEM`
  retries to three complete size/read attempts, 10 ms apart. Persistent or
  unknown errors remain failures with PID/errno diagnostics that omit arguments
  and environment values. Failed headless regressions retain their evidence
  directory for diagnosis rather than deleting it during fixture cleanup.

- `F-110`, `F-430`, `C-001`, `C-010`: checkout frontend preparation repairs empty or incomplete direct dependency installs even when `node_modules` has a newer timestamp. Installation explicitly includes development packages and is revalidated before build/stamping. Concurrent processes serialize preparation for the same checkout; cancellation/script exit stops build descendants before lock reuse and retains the cancellation cause. Current-bundle/embed behavior is preserved.

- `F-110`, `C-001`, `C-027`: checkout frontend preparation now runs before engine discovery/replacement while the old engine continues serving. A preparation build error or cancellation leaves that engine in place; installation/build time does not consume the subsequent 30s handoff/recovery budget. Later process startup is still checked independently.

- `F-130`, `F-222`, `C-002`, `C-003`: PC and phone worker rosters retain Stopped after human Stop and replay, including cancellation finish receipts before cleanup, after cleanup or after the manager terminal. Classification binds the current worker ID and an engine cancellation cause; unrelated provider/watchdog errors remain failures, genuine results survive cleanup, and explicit same-ID resume can run again (Issue #85).
- `F-130`, `C-003`, `C-012`: desktop/Web live events and replay keep explicitly retained workers running with their pending tools and current output after a scheduled manager error. The parent error stays visible without becoming the worker's own failure; Stop, cleanup and real worker completion remain authoritative. Ownership JSON stays in Trace. Parked-worker cleanup publication is ordered before a replacement registry can start, preventing an old global stop from marking new workers stopped (Issue #89).

- `F-130`, `C-003`: PC worker thoughts and answers retain one model-output identity across manager checks, live updates and replay. Cumulative checkpoints update one block; independent outputs with identical text remain separate. Historical pages, on-demand worker logs and SSE apply stored events once before rendering or completion side effects; rewind restores the retained earlier checkpoint. Existing records without output identity retain their original interpretation (Issue #88).
- `F-130`, `F-160`, `C-009`, `C-027`: document the verified sources of six repeated model cancellations: five engine handoffs and one failed scheduled-check cleanup. This is a diagnostic correction, not a provider-timeout fix or a change to worker cleanup policy; see `docs/diagnostics/issue88-cancellation-evidence.md` (Issue #88).

- `F-160`, `C-012`, `C-029`: a streamed model call finishes its call-record callback before exposing an error or EOF to its consumer. Truncation and cancellation retain the received usage and caller identity, including when the consumer closes during persistence, so turn shutdown cannot outrun that record.

- `F-130`, `F-160`, `C-029`: model service failures now impose a shared 5/10/20/30-second capped backoff across manager, subagents, models and provider aliases on the same origin. Only one recovery probe runs at a time; full success restores normal concurrency. A Chat Completions HTTP stream ending without `[DONE]` or an explicit finish reason fails as truncated, retaining received usage and the failure streak. Cancellation, cache refresh and new turns cannot bypass a failed service's cooldown. Header-timeout reconnects also wait; `model_backoff` records the actual caller and delay in the turn Trace without granting retries or inventing model calls. Late waits after a quiet scheduled report remain hidden from Chat while retaining Trace evidence.
- `F-150`, `C-009`: completed conversation wakes leave the desktop/Web right rail instead of appearing to run again. Paused, completed and cancelled rows show their status rather than a stale next-run time. Completed history and the job that created a conversation remain accessible.

- `F-150`, `F-160`, `C-009`, `C-012`: an explicit human prohibition on parking the conversation now persists independently of compressed summaries. Thread `schedule_wake` and `report_schedule(next_in_s)` refuse at the tool and storage boundaries with source-attributed Trace evidence, leaving the wait unchanged and producing no armed card. Pending policy classification also refuses arming. Only a later explicit human allowance releases the prohibition; reporting without rescheduling and cancellation remain available. The scheduled-start regression keeps its callback for its private database's lifetime so test cleanup cannot race the runtime's final writes.

- `F-210`, `C-006`: phone-hub registration runs in a cancellable background lifecycle without blocking local startup or status. Stop/Reload reject stale results, and task restoration remains ordered before scheduling.

- `F-110`, `C-001`, `C-027`: slow local initialization has a bounded two-minute readiness window with 10s progress. Failed launches retain their actual exit status and only the current attempt's log; cancellation reaps only the launched child and remains authoritative over late metadata responses. The separate 30s engine-replacement budget remains in force.

- `F-110`, `C-001`: a slow metadata probe after the launcher's own child publishes its lease no longer aborts startup. Only that still-starting child may be retried within the original total deadline; attachment still needs validated metadata. Unreachable competing holders and mode conflicts retain their immediate errors and preserve the competing process.

- `F-120`, `F-130`, `C-003`: late memory-review notices and hidden turn metadata no longer repeat an older turn's duration/completion footer after newer work. PC transcript slices preserve event order, keep one footer after each non-quiet turn's last visible pre-completion content, and leave late review feedback outside completed goal-session folds. Older feedback also retains the running turn's live activity. Original answers, tool details, stored events and Trace remain available (Issue #87).
- `F-130`, `F-310`, `C-002`, `C-012`: repeated clicks on a queued message send one steering request. A stale queue action refreshes that conversation and explains that the message is no longer waiting; a late reply cannot change another conversation. Queue consumers deliver only records they actually removed, preserving concurrent edits and preventing a competing consumer from delivering the same message twice. Missing-record HTTP errors identify the request and relevant record in a safe default-level diagnostic instead of exposing `store: not found`.
- `F-130`, `C-002`: late worker messages, streamed text and tool-call notifications cannot revive stopped workers before a late completion receipt. Explicit resume still accepts new output and completion; parked workers retain their existing live-output recovery.

- `F-130`, `C-002`: stopped PC workers retain their stopped status, activity and stop time when a late `finished` reports cancellation or success, including live updates and replay. Explicit resume enables normal completion again. This restores the existing stop contract; raw completion events remain in Trace, with no wire or storage change.

- `F-130`, `F-170`, `C-012`, `C-009`: failed PC sub-agents offer View failure reason. Their recorded error stays above the scrolling log, with explicit missing-reason text for old records. Exact worker-watchdog, iteration-limit and output-budget errors link to the corresponding Swarm setting and focus it; identified provider stream-idle errors open Models without guessing a provider. Generic deadlines, cancellation and unknown errors do not guess a configuration fix. A parent-turn error retains its cause and origin for workers still running when it arrives, while independent worker failures keep their own reason. Changing settings does not resume a worker or trigger a manager retry.

- `F-420`, `F-160`, `C-025`, `C-012`: memory-review failures show their stopping reason, submitted-proposal count and refusal categories, including capacity usage/excess when available. Same-turn Trace retains bounded safe proposal metadata while excluding rejected bodies and quotes. Trace opens the source turn even with the panel closed, historical focus avoids the latest turn's token usage, and pending manual results outside the loaded tail recover through one bounded turn read. Capacity repair receives structured feedback within the existing iteration budget; evidence, numeric spelling, note limits, fixed-revision commit and immediate skill writes retain their existing boundaries (Issue #84).

- `F-430`, `C-010`: pending native Mac acceptance resumes with a fresh guest observation. Unknown guest state takes precedence over historical login success or failure, so old UTM failures cannot keep a resumed check blocked. Exact-package native acceptance remains valid after a later session or host lock; the audit still performs no login or VM operations.

- `F-125`, `F-220`, `C-023`: phones hide a conversation's earlier unread completion while it is running, waiting or asking, without clearing its watermark or sending a read acknowledgement. Idle results and different IDs with the same title remain available; search cannot revive an active completion and completion More remains reachable (Issue #83).
- `F-130`, `F-170`, `F-420`, `C-012`: a first-byte timeout reports its actual wait; desktop/Web explains how to increase it. The error opens Settings → Models, expands the failed turn's provider and focuses its first-byte field; an unknown or deleted provider opens the Models page without guessing a replacement. Catalog-tidy timeout guidance also follows the configured wait instead of claiming a fixed 30 seconds.

- `F-130`, `F-170`, `F-420`, `C-012`: a first-byte timeout reports its actual wait; desktop/Web explains how to increase it. The error opens Settings → Models, expands the failed turn's provider and focuses its first-byte field; an unknown or deleted provider opens the Models page without guessing a replacement. Catalog-tidy timeout guidance also follows the configured wait instead of claiming a fixed 30 seconds.

- `F-140`, `C-028`: image-suffixed generic binary/UTI drops remain vision input with a normalized MIME claim; real-byte type validation remains on the server. Browser regressions use decodable JPEGs and verify unchanged bytes, saved images and reload.

- `F-130`, `C-002`, `C-003`, `C-027`: PC cleanup and human interruption retain stopped workers in a separate Stopped group across replay instead of reporting successful completion or model failure. Restart ownership is ordered against complete turn finalization, including worker parking and durable terminal writes, preventing false human stops, lost workers and premature readiness.

- `F-220`, `C-006`, `C-009`: the phone's PC model picker can refresh upstream catalogs, show newly available models and remove retired choices. Refresh is read-only, preserves explicit selection and the previous list on failure, and reports an older PC locally without disconnecting the conversation (Issue #81).
- `F-125`, `F-220`, `C-006`, `C-023`: phones skip optional completion reads when an older PC omits its completion watermark, so repeated scheduled checks do not show unsupported-operation link errors. A numeric zero watermark still accepts the first visible completion, and real acknowledgement failures retain their error and unread state (Issue #80).
- `F-150`, `C-012`: goal completion and its persisted Trace event commit together, so a storage failure cannot report success with only half the lifecycle transition (Issue #79).
- `F-130`, `F-150`, `C-019`, `C-012`: goals, scheduled checks, compaction, model retries and restart restore historical workers through one explicit runtime state snapshot instead of fabricating successful `spawn_agent` calls. Finished workers remain queryable under their original IDs without appearing newly created on every turn; a loopback model/UI regression verifies the later turn's Trace (Issue #78).
- `F-420`, `C-008`, `C-012`: session briefings, direct goal wrap-up and memory reviews prioritize deterministic per-turn worker lifecycle facts from the full persisted event log. Repeated IDs are restored/resumed, refused calls create no worker, and bounded summaries retain the evidence even when model prose repeats a false count. Earlier briefings remain labelled claims instead of being rewritten with task-specific word filters (Issue #78).
- `F-420`, `C-008`: manual and automatic compressed-context previews show briefing prose while internal worker evidence stays in persisted model context and diagnostics. Offline memory reviewers use the human task instead of repeated evidence headers as their subject (Issue #78).

- `F-110`, `C-001`: the desktop launcher now requires an acknowledged engine presence connection before returning the window URL. It owns that connection through page reloads; idle exit and new attachment are serialized, with bounded retry only after the old holder departs (Issue #77).
- `F-110`, `C-001`: retain the validated process/start/build lease identity through desktop attachment. A new holder reusing the old URL receives the full identity check and acknowledged presence handshake instead of timing out as the old stopping engine.
- `F-110`, `C-001`, `C-027`: the final idle decision rechecks the watcher's active-work ownership, retaining parked workers and a ready restart handoff even when no manager turn is running.
- `F-110`, `C-001`: an acknowledged native presence stream that drops now gets bounded reserve/acknowledge recovery on the same engine. Short streams cannot reset the budget forever, closing the app cancels recovery, and exhaustion records the connection cause through the configured logger before requesting native Quit. AppKit termination may bypass the Go return path; returning platforms preserve the typed cause, while early failure returns without opening a window (Issue #77).

- `F-220`, `C-003`, `C-006`: the offline phone fixture now starts an idle queued Steer as a new turn after Stop, matching the host. Regression evidence covers real Pairlink, storage failures and packaged-phone controls without changing the paired client's production request behavior (Issue #77).

- `F-190`, `C-024`: updater installation exclusion now belongs to the app bundle across engines and processes, including different data directories. A competing install cannot overwrite a pending rollback backup; delayed cleanup only owns that installation's old bundle (Issue #77).

- `F-420`, `C-025`: source groups whose identity framing exceeds the per-source rune limit are omitted together, preserving tool pairing and source authority. Review instructions now distinguish normal work from self-contained recovery after an existing failure, with supported branch entry and return/completion conditions instead of requiring failed probes to be replayed.

- `F-420`, `C-025`, `C-008`: successful-turn reviews retain authoritative lifecycle facts from full persisted history alongside source-selected evidence. Lifecycle/briefing context cannot become a cited write source, and failed-turn human-only review excludes it.

- `F-420`, `C-025`, `C-012`: a partial, refused or unchanged manager memory write no longer suppresses whole-turn review. Failed project turns can retain explicit human requirements without learning failed procedures or folding skills; cancelled turns start no automatic review. Automatic review captures a terminal snapshot before waiting for the project gate, so database-only `FinishTurn` transitions and later caller ID/status changes cannot alter failed-turn permissions, skill folding or Trace attribution. Source/quote validation and a numeric-spelling guard refuse unsupported new note digits, and rejected or conflicting note batches leave official notes intact without hiding already-persisted skill changes. Review input and note writes share the first model request's notes revision; edits detected before proposal execution terminate without another repair; a race at final commit may spend one repair call but cannot silently rebase or overwrite the changed notes.

- `F-130`, `C-012`: truncated trailing tool arguments are refused before the next manager model request. The bounded `invalid_tool_json` retry retains steer and worker state; a refused request never reaches the upstream HTTP adapter.

- `F-130`, `C-002`: Steer on a queued row starts that text as the next turn after Stop. A live turn still injects at the next model boundary. Stop still does not flush the rest of the queue by itself.

- `F-220`, `F-222`, `F-230`, `C-015`: iOS now returns one visible layer after a completed left-edge swipe to the right, including worker → Agents → conversation → inbox and model-picker dismissal. Root pages remain open; short, vertical and non-edge swipes do not navigate (Issue #75).

- `F-130`, `C-003`: a late desktop send acknowledgement cannot restore Working after the same turn finished, or mark another selected conversation running; live steering and new turns retain their existing behavior (Issue #74).

- `F-110`, `C-001`: a shell waiting for engine startup applies the same version/binary identity and active-turn replacement checks as an already listening engine (Issue #74).
- `F-150`, `C-009`: schedule destination/status edits freeze legacy fire ownership atomically; claimed wakes keep their original Waiting ownership, and moving the final wake releases parked workers or resumes its goal after a successful edit (Issue #74).
- `F-130`, `F-220`, `C-012`: empty/HTML API responses without a more specific HTTP/API category, and malformed successful streams including JSON field type mismatches, receive a model-response diagnosis on desktop and phone instead of blaming tool arguments. Bounded retries and raw same-turn Trace causes remain intact (Issue #74).

- `F-130`, `C-022`: the single PC work disclosure uses its own stable contract ID; `C-021` remains the independent task message contract. The documentation gate catches duplicate identities (Issue #73).

- `F-190`, `C-024`: desktop apps keep checking for updates while open and after returning online or to a due window. Background failures stay quiet; manual failures can be retried. Update checks cannot overwrite installation state. A later automatic unsupported result clears a stale manual error without hiding an offered version. Native windows register their PID; installation starts a new instance with the same data directory/offline mode, rejects parallel installs, and restores the previous app if the launch command fails.

- `F-220`, `F-222`, `C-006`: live phone answer/thought blocks keep distinct identities across model calls. Loading earlier history no longer leaves manager paragraphs above the worker roster; streaming updates, worker details and back navigation retain their behavior (Issue #70).

- `F-130`, `F-160`, `C-012`: model API failures preserve their HTTP status and concrete rejection or response-decoding cause in desktop and phone errors. An empty HTTP 502 response is no longer misreported as invalid tool-call JSON. Public causes exclude raw response bodies, graph paths and authentication values; original calls and bounded retries remain in the same turn's Trace.
- `F-220`, `F-230`, `C-002`: the phone composer shows a clickable square Stop for an empty live PC turn and while a direct reply streams. Typed follow-ups, steering, question answers and received partial replies are preserved (Issue #69).
- `F-430`, `C-010`: native Mac acceptance recovery now has a pure offline observation audit. A locked host no longer hides a ready guest or an available authorized guest-login step; only an evidenced unlock failure is a blocker, and acceptance remains bound to the exact package and real window/behavior evidence. This changes development recovery guidance, not app behavior (Issue #68).

- `F-223`, `C-014`: idle local-agent catalog refreshes reuse parsed rows from unchanged transcripts and sort each immutable snapshot once. Desktop and paired-phone polls copy only their visible page; changed/deleted sessions and live detail reads retain their behavior (Issue #66).

- `F-130`, `F-150`, `C-019`, `C-009`: repeated resumes after one worker's lifetime watchdog now stop after three consecutive failures. The manager errors, its goal blocks and only its recurring check pauses, with Trace and durable restart accounting; provider errors/cancellation and explicit human recovery retain their semantics (Issue #65).

- `F-130`, `C-021`: late system/peer notices are excluded from human follow-up turns; only user messages can become late human steering.

- `F-130`, `C-019`: repeated invalid spawn calls from one model reply now produce counted refusals instead of flooding tool history; valid and corrected calls continue, and refused calls never claim worker creation (Issue #64).

### Security

- `F-140`, `C-004`: workspace download and delete no longer follow a symlink
  out of the workspace. A link an agent left to an outside directory let
  `GET /api/threads/:id/download/<link>/<file>` serve and `DELETE` remove files
  outside it; both now resolve beneath the workspace root (as the phone file
  reader already did) and deleting a link removes only the link. Workspace file
  names are used exactly as sent: trimming surrounding whitespace made Delete of
  `notes.md ` remove `notes.md`, Download serve it, and an attached upload name
  attach its trimmed sibling. Found by new fuzz targets
  (`FuzzWorkspaceRelNameKeepsTheNamedFile`, `FuzzResolveWorkspacePathStaysInside`).
- `F-190`, `C-024`: delayed updater cleanup treats installer paths as literal shell arguments, including quotes, dollar command substitution and backticks. Bundle symlink aliases share the actual target's installation lock (Issue #77).

### Added

- `F-420`, `C-025`, `C-012`: memory-review outcomes add optional evidence source references and indexed refusal diagnostics under the original turn id. Automatic review submits a complete batch; notes use an in-memory draft and one revision-checked commit while skill files retain their immediate-write contract.

- `F-125`, `C-023`: completed PC tasks keep a static unread indicator until their result is viewed, including the right side of collapsed desktop projects and a persistent phone attention list. Host watermarks synchronize reads, including expanded phone tail pages. Delayed ACKs/list replies, quiet checks, cancellation, pagination, rewind and restart retain correct completion identities (Issue #76).

- **An open conversation lists the waits that use it.** The right side shows tasks aimed at that chat and any task whose run created it. Click a row to open that task.

- `F-135`, `C-021`: independent conversation managers can discover active tasks and exchange durable peer messages, with runtime-bound provenance, persistent read cursors and explicit acknowledgement. Idle or paused recipients are not started or resumed (Issue #57).

- `F-224`, `C-020`: phone output previews render Markdown by suffix and highlight known source languages; unknown/large text remains complete plain text, with inert HTML/SVG and unchanged downloads (Issue #63).

- **A provider can be switched off.** Settings → Models has a switch on each endpoint. Off hides it from the composer model list and from a paired phone's catalog. A conversation already on it keeps that model. Hiding the default moves new conversations to an endpoint that is still listed. The last endpoint stays on. The phone's own direct-chat list has the same switch.

- **The Agents list can be sorted.** It opens with the most recently active worker first. Created time, last update, and the name on the row each run newest-first or oldest-first (A to Z or Z to A for names). Running workers stay under Active; finished and failed stay under Done.

- Conversations that belong to no project record reusable procedures in the shared skill library (`library/skills/` under the data directory) after a finished turn. The next conversation outside a project lists that index and can open a skill; it does not write the library during the turn. The Memory tab lists the files, can tidy them, and can copy one into a project. Update on that copy pulls a later library change. A copy that was edited, or whose source is gone, says so. Clicking a project folder does not replace this list.

- `F-224` / `C-020`: a paired phone now lists a PC conversation's output tree over bounded encrypted RPC and previews text, images and PDFs. HTML/SVG are displayed as source; workspace traversal and escaped symlinks are rejected (Issue #48).

- **Skills copy between projects as their own files.** Memory can copy one skill, or every skill, into another project. Editing either side leaves the other alone. The copy records where it came from. **Update** pulls a later change from that project when the copy was not edited; if both sides changed, it asks before replacing the local text. An unmodified copy keeps tracking the original project, so the next copy does not start following a project that never changed the steps. Nothing is written back on its own.

- **Queued messages and unread steering edit in the composer.** Click a waiting follow-up, or the pencil on an unread steer, and that text lands in the composer (highlights become chips). The row or bubble leaves first. Enter while the turn is still running queues it at the back, the same path as a new follow-up. A steer the manager already read is not pulled in. An image-only steer has nothing to queue, so it stays delete-only. `PATCH` of a follow-up or unread steer remains for clients that rewrite in place.

- `F-430` / `C-010`: `make release` now includes iOS archive/export/signing, upload and TestFlight group/review recovery; platform failures remain independent. Read-only `release-check` and `mobile-ios-release` expose preflight and iOS-only recovery.

- **macOS desktop updates from GitHub Releases.** The sidebar shows the build version. A newer `zwai-<version>-darwin-<arch>.zip` on the latest release asks before it replaces `zwai.app` and reopens. `make desktop-release VERSION=X.Y.Z` builds that zip. Check for updates is in the app menu.

- **`make release` publishes the Mac zip and the Android APK together.** One tag gets both files. A missing file or a failed upload does not count as published.

- **The phone walkthrough shows the same read-only client groups.** `?mock=1` lists Claude, Codex, and Cursor under Clients so the inbox can be checked without a paired PC.

- **Local agent progress in the sidebar and on the phone.** Settings → Clients turns on a read-only list of Claude, Codex, and Cursor tasks from this machine. Each tool is a group and folds. The first page is at most five tasks from the last 3 days; More loads the next five. A breathing light means the task is still running; a steady light means it finished. The list does not send or resume. A paired phone shows the same groups.

### Changed

- `F-420`, `C-025`: the automatic reviewer reads current notes and prioritizes effective human evidence before recent tool pairs within a rune budget that includes provenance framing. A successful complete batch exits with a program-generated result, avoiding a second model request solely for a closing sentence; incomplete post-turn batches now report failure. Public manager memory tools and legacy Markdown remain compatible.

- `C-006`, `C-007`, `F-125`: the paired phone protocol adds completion/read metadata and independent byte-bounded attention pages. Refreshes reconcile the full loaded completion window, preserve newer verified results across all loaded collections, and reject stale read/list responses without changing existing event identities (Issue #76).

- `C-015`: the phone Back contract now also covers iOS native left-edge gestures and its root-page no-op; Android's existing layered Back and root exit remain unchanged (Issue #75).

- `F-130` / `C-022`: PC user view renders a lone thought or visible tool call with its own disclosure, so one click opens its content. Multiple adjacent work rows retain the aggregate fold; a lone live thought keeps its usual open behavior.

- **A live wait can change where the next run lands.** The Scheduled editor's Runs in list searches conversations, or starts a new one each fire. Project applies only to that new conversation. Saving does not move the run already in progress, past findings, or the next-run time. A finished wait stays as it was.

- `F-430` / `C-010`: the qualified complete-main batch advances mobile package and development iOS build metadata to 0.1.29/129 for Issues #57, #65 and #66. Mac, Android and TestFlight retain one source batch; native acceptance and publication remain independent gates. Routine TestFlight archives retain marketing version 0.1.23, and a used Beijing daily quota leaves iOS pending until the next day.

- `F-430` / `C-010`: the authorized iOS export-compliance declaration now lives in the app's Info.plist and is read before archive/preflight. Routine build increments no longer require repeated questions; the signed IPA and exact receipts must agree. Frozen sources without the field retain their per-build confirmation recovery (Issue #62).

- `F-130` / `F-220` / `C-003`: completed PC and paired-phone turns now show a visible divider and local date/time from the stored completion event, including repeated scheduled runs and failed turns (Issue #59).

- `F-220` / `C-006`: paired phones explain when a live turn has only hidden background work; Earlier now skips continuous hidden subagent calls and results to reach the nearest visible conversation message (Issue #58).

- `F-430` / `C-010`: publication now requires a finalized processing workset matching the complete main SHA, all accepted Issues and affected platforms. An active Issue blocks a new tag, preventing desktop and phone fixes handled in one batch across worktrees from being split into intermediate releases.

- `F-430` / `C-010`: routine TestFlight releases keep the last successfully published marketing version and advance only the package-derived build number. Optional private `marketing_version` starts a new version; candidate/IPA receipts preserve the original version on recovery. Group attachment rechecks actual external availability before requesting review. Same-version builds may still require Apple review.

- `F-430` / `C-010`: the qualified complete-main batch advances mobile package and iOS build metadata to 0.1.25/125. It includes the accepted iOS menu fix from Issue #53, the Android/iOS sub-agent Back fix from Issue #54, and the provider visibility controls already on main. Each required platform keeps its own native acceptance and delivery gate.
- `F-240` / `C-010`: iOS no longer shows the GitHub “Check for updates” menu, which could only report that the Android installer was unusable. iOS beta updates remain in TestFlight; a packaged-app XCTest checks the native menu path (Issue #53).

- `F-430` / `C-010`: the qualified complete-main batch advances mobile package and iOS build metadata to 0.1.24/124. It carries the accepted Mac and phone fix from Issue #51, the Mac scheduled-worker fix from Issue #52, and verified changes already on main; each required platform retains an independent delivery gate.

- `F-430` / `C-010`: the qualified complete-main batch advances mobile package and iOS build metadata to 0.1.23/123. Its release includes the accepted phone changes from Issues #47/#48 and the verified desktop changes on main; each required platform retains an independent delivery gate.

- `C-004`: workspace traversal rejection now also covers the paired phone's read-only file RPC, including escaped symlinks (Issue #48).

- `F-222` / `C-006`: the phone sub-agent header now counts only running workers. The roster separates running work from completed and failed history while keeping each worker's log available (Issue #47).

- `F-430` / `C-010`: the qualified #46 batch advances mobile package and iOS
  build metadata to 0.1.22/122. The Mac, Android, and iOS deliveries share
  one verified main source commit; each platform still has its own release gate.

- **`spawn_agent` and `resume_agent` refuse past `max_concurrent`.** A larger batch no longer starts every worker and parks the extras on the gate, where they look busy and never call the model. The tool returns an error result; the manager waits, then resumes a finished id or spawns the next piece. `Registry.Spawn` / `Resume` still queue, and raising the cap still wakes those programmatic waiters. The manager prompt and those two tool descriptions state the configured number as a hard limit. A one-shot `schedule_wake` is consumed when it fires; the manager prompt now says `report_schedule` does not arm the next wait, and prose that a wait is planned does not create one.

- **Launch opens the home page.** The center no longer selects a conversation on startup or reload. The list is still there; a row opens only when it is clicked. The rail stays on the last list.

- `F-130` / `C-019`: the runtime manager reassesses delegation throughout a
  task and uses sub-agents when either time or quality benefits. A single
  worker may provide independent review even when the manager must wait;
  ordinary turns and `/goal` no longer restrict that case to large/noisy jobs.
  User constraints, concurrency limits, and manager verification still apply.

- **Settings and the app menu sit at the bottom of the icon rail.** The rail is narrower. The build version stays at the bottom of the list column.

- **The icon rail and the list share one gutter.** Rail icons are centered, and list titles sit further off the divider.

- `F-430` / `C-010`: an unallocated accepted batch now qualifies after more than three main commits since the last public source SHA or over 24 hours since its oldest accepted change. Release execution selects only still-required desktop/mobile platforms. A Mac-only version leaves mobile build metadata unchanged.

- **Scheduled matches a list, not a filter grid.** The title sits beside a search icon, **New task** is its own row, and **Upcoming** filters Active, Paused, and Completed from a menu. A row shows the next time, then the cadence, then the task.

- **The desktop list column is wider, and the icon rail sits in from the window edge.** A wait row was truncating beside the rail because the old 256px column now includes that rail. The floor is 320px and the default is 360px. A saved narrower width opens at the floor.

- **Desktop lists sit in a leftmost rail.** Projects is the default list. Conversations (threads with no project), scheduled waits, and local clients each have their own list. The task column is the open conversation, the wait editor, or a client session. Restart keeps the rail on the last list; restoring the open conversation does not jump to Conversations. The rail does not show an unread count. **New conversation** is on Conversations, not on the project list. `⌘B` hides that list column and leaves the icon rail.

### Fixed

- **A second desktop started during engine startup attaches.** The first process holds the lock while it rebuilds the UI and has not written `engine.json` yet. The second spawn used to exit on that lock, and the shell reported the frontend build as a crash. It now waits for the running engine to publish and opens on that URL.

- **A model failure says which side broke.** The retry line names a bad tool payload, a rate limit, an unavailable endpoint, a dropped connection, or silence after the first byte. A concrete API rejection stays on the turn with its HTTP status and cause, so a 400 is not relabeled as a tool-call problem. Older rows without a reason stay on the generic retry line.

- **A prompt under the compact percent can still be rejected for context length.** Compression left only `compact_output_reserve` free, while every request sends `max_completion_tokens` as `max_tokens`. The endpoint counts both. The compact line is now `min(window × percent, window − max(reserve, max_completion_tokens))`. A context-length rejection folds once and retries even when the stored window does not shrink, so the same oversized prompt is not sent again.

- **A context-window rejection is named, and a repeating check stops.** The transcript says the prompt plus the requested output does not fit, and that automatic compact could not free enough space, instead of another generic model retry. It points at Max completion tokens in Settings. One compression follows. If the next call still does not fit, the turn ends with that sentence. A repeating schedule is paused so the next tick cannot send the same prompt. A one-shot is left as it is.

- **That one compression was repeating for the rest of the turn.** The overflow retry left the force flag set on every later model call, so a prompt of about 20k tokens — far under the window — was folded again after each tool round. The flag is now used once.

- `F-130` / `C-003`: the desktop response area now spins immediately after a turn starts, even if a local model has not emitted a token or the first five-second progress pulse (Issue #61).

- `F-190` / `C-010`: Mac `zwai.app` 安装 ZIP 现在随包携带并声明 ZWAI Finder 图标；发布前拒绝缺失图标资源的 ZIP，避免运行时 Dock 有图标而解压后仍显示通用图标（Issue #60）。

- `F-224` / `C-020`: 手机上的产出物文件树默认只显示第一层；逐层展开目录，搜索仍可找到折叠目录内的文件，刷新回到默认折叠（Issue #56）。

- `F-430` / `C-010`: Mac 发布恢复复用已通过原生窗口验收的精确 ZIP；文件缺失或哈希变化时停止上传，避免重新打包产生未经验收的安装包。

- `F-150` / `C-009`: unbilled replayed Chinese and other non-ASCII text now contributes its own token estimate to automatic compaction and session-memory refresh. The prompt estimate also reserves per-message framing, which made the live 1848-message replay exceed the provider limit even after estimating its text. Long scheduled conversations compact before the model call instead of repeating Issue #55's context-window 400.

- `F-150` / `C-009`: automatic compaction now reserves the configured maximum completion tokens as well as the fixed output headroom, so a large output cap cannot make an otherwise under-80%-full prompt exceed the model window. A remaining context rejection gives recovery advice; a recurring scheduled check pauses after that terminal error instead of repeating it (Issue #55).

- `F-240` / `C-010`: the packaged iOS menu acceptance scrolls the model form before Save, so the longer provider settings form remains testable on small iPhone screens.

- `F-222` / `C-015`: the phone's Android system Back now returns from a sub-agent log to the sub-agent list, then to the conversation before leaving it. The header Back follows the same path even when a refreshed history page temporarily omits the selected agent (Issue #54).

- `F-430` / `C-010`: iOS release recovery retains an authorized export-compliance answer for the exact source/build in the private TestFlight ledger, so switching the active signing configuration does not trigger another confirmation request. Conflicting exact-build records stop publication.

- `F-150` / `C-009`: scheduled checks with an armed next wake now retain in-flight sub-agents across turns. Ending the manager's check no longer cancels them early with `context canceled`; cancelling or pausing the last wake still stops orphaned workers (Issue #52).

- `F-220` / `C-006`: paired-phone `ask_user` answers now use the PC's normalized question ID. A rejected Submit shows the PC error, keeps the selected option or Other text for retry, and an accepted answer cannot be sent twice from the same card (Issue #51). The desktop question parser also uses the same ID rule.

- **Hitting the review tool-round cap is not a failed review.** The post-turn reviewer was told to open every skill that might overlap and to merge every same-stem family. That spends `review_max_iterations` (default 8) on a catalog walk, then eino reports `run node[ChatModel] pre processor fail: exceeds max iterations` and the transcript shows a failed review, dashed graph rule included. The reviewer now uses the index, opens a skill only to decide, and leaves stem families to the fold that already runs after it. A review that still hits the cap keeps what it wrote, leaves `err` empty, and records `Stopped at the review tool-round cap.` when it never reached a closing line.

- **The Agents list shows the id `resume_agent` takes.** A worker `worker-4` was labeled `worker #4`. That badge is not the id, so the row did not match the `resume_agent` argument. The row is the id.

- **A restart does not keep waiting on sub-agents the previous process stopped.** Those workers are already finished (`context canceled` on the model stream). Startup pulls a future thread wake due immediately, names the exact ids on the next turn, and refuses `schedule_wake` and `report_schedule` `next_in_s` until those ids are resumed or a newer spawn has started. A shortened id that `wait_agents` reports as unknown is not treated as still writing.

- **A memory review streams, so a thinking model is not killed at 30s.** The post-turn review called the model as a one-shot completion. That call holds response headers until the JSON body exists, and the 30s first-byte cap then failed the review after a turn that itself had streamed for minutes (`the model sent no first byte within 30s`). The reviewer now streams, including when a graph node still asks for Generate. Silence after the first byte is still the provider idle budget. The transcript line is the assembled answer; a tool-call frame is not it.

- **One scheduled check no longer paints two identical wait cards.** `schedule_wake` and `report_schedule` `next_in_s` both arm the open wait. Calling both in one turn stored two `schedule` events, and a reload drew both as the current wait. The second chip in that turn is not stored, and a replay of an older pair keeps one card. A cancel in the same turn still shows the next arm.

- `F-430` / `C-010`: overlapping public batches retain unfinished TestFlight delivery when a newer version is allocated; completing the old build updates its Issue without rolling back the new public baseline. Verified desktop changes on the complete main also enter batch platform scope even without an Issue row, while unrelated phone Issues keep their own platform statuses (Issue #50).

- `F-420` 共享技能库的运行时数据目录不再误写成仓库内实现证据，恢复文档结构检查；桌面 E2E 从当前回合的审阅事件定位复制目标，已有技能或其他并发审阅不再让断言失败。

- **Pasting into an empty composer lands once.** The box hid its scrollbar with `overflow: hidden`, and WKWebView then ignored paste until something was already typed. A paste of the draft that was just sent was also thrown away as an IME echo. The scrollbar stays hidden without `overflow: hidden`, and a real paste is not that echo. Recovering a dropped insert waits until the browser has had its turn, so a paste the browser already accepted is not written twice.

- **An output-budget failure on the desktop links to the setting.** When a turn ends because the model spent `max_completion_tokens` without an answer, the transcript keeps that error and adds a hint plus a link. The link opens Settings → Swarm and focuses Max completion tokens. Closing that sheet reveals **Retry**, which resends the same request so the new cap is what the next run uses. The phone does not edit that cap, so it still shows the error text alone.

- **FOFA chrome matches the official console.** The named palette now uses
  DESIGN 7.2 / fofa.info tokens: page and list share the navy (or cool gray)
  void, cyan is the signal, blue is the second brand stop, and the composer
  rim is the cyan→blue search box — not a generic cyan fill on a darker strip.

- **Agent names are job names.** A role filled with slashes is stored as that job word (`-2`, `-3` when the word is already taken). The Agents list shows the job and `#n`, not the path twice. A memory note that arrives after the next turn has started reuses the earlier turn id. Those two slices shared one React key, so once older history loaded the top of the thread was a later thought, and the user's message sat further down — sometimes twice.

- **Jumping to the first message opens the top of the transcript.** That tick used to pin the bubble to the viewport, so anything above it — top padding, or a history page the sentinel had just loaded — stayed scrolled out and the scrollbar sat off the top.

- **A mid-stream TCP read timeout retries in the same turn.** `read: operation timed out` and `i/o timeout` (the socket died while a chunk was in flight) used to end the turn on the first hit. They now take the same two in-turn `model_retry` attempts as a dropped stream. A context deadline still fails immediately.

- `F-190`, `F-240` / `C-010`: Mac and Android update checks search older Releases for the newest safe installer for their own platform when the latest Release has only another platform's package. Android no longer offers a page-only release as an install.

- `F-430` / `C-010`: mixed Mac and phone release batches preserve each Issue's platform scope in delivery records; an installer or TestFlight completion no longer marks an unrelated platform as shipped for that Issue. First verified public delivery locks the shared version and source SHA across the batch.

- `F-223` / `C-018`: phone Clients task detail now stays over the viewport during inbox pull-to-refresh, keeping its title and Back button visible on iOS (Issue #45).

- `F-221` / `C-011`: phone Add to chat now appears near selected conversation text instead of staying at the transcript's bottom corner; the system Copy/Select menu remains available (Issue #44).

- `F-430` / `C-010`: integrated mobile builds keep client-log cursor fields through the entry type alias; `make test-mobile` type-checks before unit tests so transpile-only tests cannot hide an invalid installer source.

- `F-430` / `C-010`: pending-delivery audits include accepted Mac-only fixes outside the current allocated batch and iOS ledger. New-version eligibility counts only unallocated distinct fixes; locked batches and duplicate reports cannot inflate the next batch.

- `F-150` / `C-009`, `C-012`: scheduled checks and Run now continue once in the same turn when the model ends without tool/report evidence. A repeated acknowledgement or silent response now fails visibly instead of becoming findings/quiet; explicit quiet reports and completed tool execution retain their behavior (Issue #43).
- **A long local agent session follows the live tail.** Earlier lines load from **Earlier**, on the desktop and on a paired phone. A tail poll keeps a page the reader already opened. The dead “only the latest part” line is gone.

- `F-430` verification: remote idle-disconnect regression records the observed offline transition instead of falsely failing when automatic reconnect wins a second status read; runtime behavior is unchanged.

- `C-010`: safe release retries skip equal-digest attachments and refuse mismatches instead of overwriting published installers.

- `F-220`, `F-230` / `C-017`: Issue #41 confirms the same iOS focus zoom already repaired for #40. Added Chromium/WebKit submission bounds and native iOS send-after-typing regression coverage; no additional shipping code or release version change.

- `F-430` / `C-010`: accepted, reviewed fixes integrated and pushed to main close their Issues independently of release thresholds or platform publication waits. Closed Issues remain in pending delivery accounting; TestFlight recovery and small batches are not lost on closure.

- Release batches count all integrated Issues still missing a required delivery, including pending iOS changes from earlier runs. Partial Android/Mac delivery no longer incorrectly reduces the batch below the three-Issue threshold.

- **A commentary no longer shows up twice around its tool calls.** The coalesce timer could claim the paragraph and then lose the race to the tool call, so the same sentence was broadcast again under the tools. The timer now waits until that paragraph is already on the wire, and a snapshot that only repeats the sealed bubble is not drawn a second time.

- **A long selected passage no longer stretches the composer or the bubble.** The highlight wraps and shows three lines; the rest is an ellipsis. Edit still has the whole string.

- **A chart fence whose `x` and `y` are captions still paints.** A model that puts the axis title in `x`/`y` and stores each point under other keys (including the literal keys `x` and `y`) used to fail the parse, so the fence stayed a code block. The columns on the row are what get plotted. The manager prompt tells it those strings are keys on each data object.

- `F-220`, `F-221`, `F-230` / `C-017`: phone message and quote editors use 16px text so iOS does not leave the conversation zoomed after typing. The waiting header and actions return to their original safe-area positions after keyboard dismissal (Issue #40).

- `F-220` / `C-016`: 手机明确切换 PC 后停留在所选 PC 的收件箱，不再自动打开其运行中或上次浏览的对话；首次绑定及冷启动的恢复行为保留（Issue #37）。

- `F-223` / `C-015`: Android 系统返回现在先关闭手机 Clients 任务详情并回到列表；只有再次从真正的首页返回才退出，迟到的任务读取结果不会重新打开详情（Issue #36）。

- `F-223` / `C-014`: 手机 Clients 的 More 现在在分页 RPC 期间显示旋转动效和加载文字，阻止重复点击；请求失败会报错并恢复按钮，已显示任务保留（Issue #35）。

- **`F-230` / `C-013`: Phone model selection matches the app typography.** The Android native select popup ignored the compact composer font and made the catalog oversized. An in-app, provider-grouped list now wraps long model names, preserves the provider/model pair, and closes on Back before leaving the chat.

- **A local agent session keeps the opening request at the top.** It stays pinned while the rest scrolls. Adjacent thinking and tool calls start collapsed on one row, the same work fold as a conversation. A reply stays outside that row.

- **A phone no longer drops the PC while local agent transcripts are scanned.** Inbox `list` does not walk Claude, Codex, or Cursor. That walk fills a snapshot beside the link. The phone reads it with `clients`, and a slow reply does not close the socket. The sidebar poll uses the same snapshot.

- **A reply that is still streaming no longer appears twice around its tool calls.** Argument previews (`tool_call_delta`) no longer seal the commentary, so the message flushed when the calls are issued updates that same bubble instead of painting a second copy under the fold.

- **Opening a local agent task no longer stays on the loading skeletons.** Sidebar polls share one disk walk, so the session read can get a connection. Titles drop the tool wrapper in front of the request.

- **A local agent session shows the original request.** A slash command stays, and the injected skill text that rides along with it does not replace that request. Reply text keeps its line breaks.

- **Opening a local agent task with no visible lines no longer blanks the window.** The session payload sends an empty list instead of null.

- **The top of a long local agent session still shows what the user typed.** A cut transcript keeps that opening request, then the latest lines.

- **A local agent file with no request is not listed.** Opening one of those showed an empty chat under the directory name.

- **More on a local agent list no longer jumps back to the first older page when the list refreshes.** Rows already loaded stay, and the next More click continues from there.

- **编辑重发后，原消息的编辑框不再留在对话里。** 发送先收起编辑框。被截断的那一轮若又从直播流里冒出来，不再画回气泡，编辑态也不会重新打开。

- **A model still writing a tool call no longer looks frozen.** `tool_call_delta` is broadcast while arguments stream (`name` and the rune count, not the payload). The work fold shows that instead of “Planning next moves”, including a `spawn_agent` that has not started yet. The call itself still waits until the stream ends.

- **A thinking model that spends the whole output budget no longer ends the turn as a blank success.** Every chat request sends `swarm.max_completion_tokens` (default 16384). A call that stops for length with no answer and no tool call is an error, so the transcript says the budget ran out.

### Changed

- **Local agent groups fold, and each page is five tasks.** More continues five at a time past the first page, including tasks older than three days.

- **Opening a local agent row fills the main chat.** The composer stays on screen and cannot send, steer, or resume, on the desktop and on a paired phone.

- `C-006` 手机回放按 `agent_id` 分离主 Agent 与子 Agent；仍只接收 Pairlink 允许且按 `event_chars` 裁剪的事件，子 Agent 启动指令继续留在 PC（Issue #30）。

- **The ungrouped sidebar section is Conversations, with a new-conversation icon on the header.** It used to read Recents. The icon starts a conversation outside any project, same as the button at the top of the list.

- `F-220` 手机等待队列的“中断插入”现在先将队首消息转为当前轮次的插话，再中断 manager 当前步骤；其他等待消息保留在队列中（`C-002`，修复 Issue #31）。

- **Replacing an older engine no longer waits forever.** A turn still in a model call holds the old process. Every 10s the new shell prints a check. At 30s a terminal asks whether to force-stop; confirming kills that process and starts this binary. Declining waits another 30s. No terminal keeps waiting.

- **Conversation width, developer view, and who else is connected moved into the app menu.** That is the `…` control at the bottom-left of the conversation list, beside Settings. The title bar keeps the status badge, the terminal, and the side panel.

### Added

- `F-222` 手机对话增加子 Agent 列表和独立活动页，按角色／ID 查看状态、思考、工具与回答；主 Agent 对话不再混入子 Agent 回答。沿用 `C-006` 的 Pairlink 指令隐藏及事件裁剪约定（Issue #30）。

- `F-221` The phone can select text in a PC conversation and add it to the
  next message, follow-up, or steer. Quotes stay separate from the typed
  request, can be edited or removed, and use the same `C-011` wire format as desktop.

- `F-430` `npm run version:sync-ios` derives Xcode version and build settings
  from the mobile package version (`C-010`) for a mobile release candidate.

- **The desktop app menu sits at the bottom-left of the conversation list.** It flips light / dark, switches language, and shows the build version from `/api/meta`. Those two switches left the title bar.

- **The phone menu shows the package version.** Open the menu and the build number sits under the rows, so a screenshot names the install.

- **The PC and the phone publish their software versions to the hub.** The
  desktop sends the build stamped into `zwai`. The phone sends the installed
  app version, and the web shell uses the package version. An empty string
  does not clear one the hub already kept.

- **The phone can talk to a model without a PC.** Menu → Models (or Connect a
  model on the scan screen) saves an OpenAI-compatible endpoint: base URL,
  optional key, chat completions or responses, discover, timeout. After one
  is saved, a Chat tab sits on the top row. That chat uses the same composer
  as a PC thread: model, thinking level, image or file. A text file is sent
  as text; an image is vision. The key stays on the phone.

- **The phone menu can check for a new version.** Check for updates shows
  that it is fetching. The current build says so. A newer one asks before
  installing. A failed request shows the response's own error. The automatic
  bar still stays quiet when a poll fails, and Not now still only hides that
  bar.

- **The PC and the phone tell the hub their names.** Register sends this
  computer's name. Redeem sends the phone's model line. An empty name does
  not clear one the hub already kept. The sealed hello is unchanged.

- **One engine per data directory.** Desktop, web, and the terminal attach
  to `zwai engine` over loopback HTTP. The first shell starts it; a later
  shell does not open the database or start a second swarm. Closing a
  window or leaving the terminal only drops that presence connection. The
  process exits when no shell is connected, the phone hub is down, and no
  turn is running. `zwai tui --task` is a stored conversation. The title
  bar names the connected shells when more than one is attached, and the
  composer stays enabled. Enter while a turn runs queues a follow-up,
  alt+enter steers the running turn, and ctrl+x stops it.

- **The phone checks GitHub Releases and can install a newer Android build.**
  On launch, and again when it returns to the foreground, it reads the latest
  release itself. Android downloads `zwai-*-android.apk` and opens the system
  installer. iOS opens the release page. Not now hides that version. The
  browser walkthrough does not check.

- **The phone's screens can be walked without a PC.** `?mock=1` boots onto
  the inbox against a scripted host that answers the same ops with the same
  shapes over no network and no model. Playwright could previously only
  reach the scan form, so the inbox and a conversation had no end-to-end
  coverage; `mobile/e2e/walkthrough.spec.ts` now drives both. `&tick=0`
  plays a turn as fast as the browser paints.

- **Jump to latest on the phone.** Scrolling away from a live tail raises a
  button back to it; the slack a streaming answer leaves does not.

- **Pull the phone inbox down to reload.** A short tug still scrolls, and a
  drag that starts mid-list is never a reload.

- **Android APK on GitHub Releases.** [v0.1.0](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.0)
  attaches [`zwai-0.1.0-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.0/zwai-0.1.0-android.apk)
  (versionName `0.1.0`, versionCode `100`). Debug-signed sideload
  (`ANDROID_UNSIGNED=1`), not a Play bundle.

- **Named color themes.** Settings → General has System / Light / Dark cards
  and a **Color theme** menu: **ZWAI** (default chrome) or **FOFA** (intelligence-console
  palette, both light and dark). `ui.palette` in `config.yaml`. The title-bar
  sun/moon still flips light / dark.

- **Edit a scheduled wait.** Click a row in Scheduled to open the same
  right-hand drawer as Create, filled with that wait. Title, task, and cadence
  `PATCH` (`next_run_at` only moves when cadence actually changed). Pause,
  Run now, and cancel sit in that panel. Destination (Runs in / Project) stays
  as created. A finished wait is read-only.

- **Skill families fold themselves after a turn.** A create that shares a
  name stem with a recorded skill is refused (patch or merge, not a second
  chapter-skill). Leftover families — the same procedure split across several
  names — collapse into one skill under that stem after a finished turn,
  including when auto-review is off or the manager already wrote. The fold is
  a `skill_manage` `merge` on the `memory_review` event. `skill_manage` also
  accepts `merge` (name to keep, `sources` to fold in). The Memory panel's
  **Tidy skills** control (`POST /api/projects/:id/memory/tidy-skills`) still
  folds leftover name-stem families, then asks the memory-reviewer to curate
  the live catalog by content — same agent as post-turn review, no notes, so
  a click is a model call rather than a filename scan. While it runs, the
  panel streams the model's prose in a short scroller and estimates progress
  from the catalog size; the bar does not fill until the call returns. The response names what was merged,
  deleted, created and patched, with counts, and `reviewed` is true when the
  model ran. Model calls hang on the project's latest finished turn when there
  is one.

- **User / developer transcript view.** Settings → General, the title-bar
  code icon, and ⌘K pin `ui.transcript_mode` (`user` default / `developer`).
  User view folds consecutive thinking and tool calls behind one live
  line. Answers stay visible. The current activity swaps in vertically; the line
  itself still marquees left-to-right: thinking text (or **Thinking**),
  **Planning next moves** between model turns, **Editing** / **Reading** /
  **Exec** while a tool is in flight. Click the row to expand. Developer
  view is the previous every-row log. `ask_user`, errors, and notices stay
  visible.

- **Android release APK/AAB from the Makefile.** `make mobile-android-release`
  syncs the phone web bundle, builds the release package, and copies it to
  `bin/`. Signing is `ANDROID_KEYSTORE*` or a gitignored
  `mobile/android/keystore.properties` — never a password in the tree.
  `ANDROID_UNSIGNED=1` is a debug-signed sideload APK only. Version comes from a `vX.Y.Z`
  tag (`major*10000+minor*100+patch`), or `mobile/package.json` when git
  describe is not a tag. `ANDROID_VERSION_CODE` overrides the integer Play
  needs.

- **Bound phones show the phone's model.** After the app connects it
  sends `hello` with a one-line label (OS + version + model from the UA).
  Settings → Phone uses that instead of a bare fingerprint, with last
  connected when the PC has seen the link.

- **A phone can bind more than one PC.** Tickets stay on the device,
  keyed by fingerprint; scanning the same PC again replaces that ticket.
  Inbox chips switch one WebSocket at a time. Settings → Phone has
  **This computer's name** (`remote.display_name`; blank seeds the
  hostname). `hello` / `list` replies carry `host` so the chip is that
  name, not the hub hostname.

- **Phone pairing can keep this computer awake.** Settings → Phone has
  **Keep this computer awake** (on by default). While pairing is on, the
  host process holds a system sleep assertion so a phone can still reach
  a plugged-in machine after the display goes dark. A hub reconnect does
  not drop the assertion. macOS only honors it on AC power.

- **⌘K searches conversation bodies, not just titles.** Keyword indexing is
  always on (SQLite FTS5, with LIKE for short CJK). Semantic ranking is off
  until Settings → Models turns embeddings on and names a model; then FTS and
  vectors fuse. `GET /api/search` is the palette's source of truth.

- **Hover a transcript message to see when it happened.** The clock row
  sits under the user request and under the last finished answer of that
  turn — not under every intermediate answer. The slot is a compact reserved
  row and the ink fades in on hover (or focus); a touch screen leaves it up. The stamp
  is the local day and time; the ISO sits on the tooltip so a row can be
  matched to a log.

### Fixed

- **The phone tells the hub its hardware model as its own field.** Redeem and the relay `TypeLabel` send `name` and `model` separately. A name that contains a model string is not split to fill `model`. An empty model does not clear one the hub already stored. The desktop host already sends its display name and build on the host socket.

- **iOS no longer offers the Android package as an update.** The automatic bar stays quiet on iOS. Check for updates says this feed's installer is Android. Android still downloads the APK.

- **Adding a model on the phone stays inside the screen.** The sheet cannot grow past the viewport, and the fields use a 16px font so iOS does not zoom the page.

### Changed

- **The phone build string matches the desktop release.** `mobile/package.json` and the iOS marketing version are `0.1.12` (build `112`), the same tag `zwai` reports. A compile was still printing `0.1.10`.

- **A new desktop replaces an older engine.** The window is a client. Closing it leaves the engine process up, so reopening a newer build used to keep talking to the previous one. A different version, or a rebuilt binary, waits until no conversation is in a model call, then asks that process to exit and starts its own. A question waiting on the human, and a schedule that has not fired, do not hold the old process. The same build still attaches.

- **The phone inbox shows more on one screen.** Rows, section gaps,
  the host bar, and the search row are shorter, and a conversation's
  text sits on a tighter line height. Project names stay in the compact
  stack from the previous change.

- **Phone project rows sit closer together.** A folded project is a name
  and an icon, so the inbox no longer leaves a blank slab between them.
  In progress and Recent keep the wider gap used around conversation cards.

- **A phone project row is an icon, and the folder folds.** The control on
  the right of a project starts a conversation in that project and no longer
  prints a label beside the icon. Tapping the project name collapses and
  expands its conversations. The fold is remembered, including after opening
  a conversation and coming back.

- **The phone inbox no longer composes.** Search and **New chat** sit under
  the list, and the header corner is **New chat** (Add a PC stays on the
  menu). Each project row's right side starts a conversation already in
  that project, including a project that has no threads yet. New chat is
  its own screen: which PC, which project, then the message. Answering
  inside a conversation is still the same box.

- **The phone inbox reads at a glance.** Rows are cards with a state badge
  (Running / Waiting / Waiting for an answer) and the age of the row, so a
  stale thread is not mistaken for today's. A parked wait carries the
  thread's own summary instead of a title and a bare badge — the host sends
  it as the row's line when there is no live turn to preview, and dates the
  row (`list.running[].last_active_at`) because an In progress row is never
  also a Recents row and had nowhere else to get its age. The header is
  one row naming which PC this is rather than two rows repeating the app's
  name, and an empty inbox says so.

- **Starting a conversation and answering inside one are the same control.**
  One rounded box that grows with the text up to a cap, a round send button
  that stays off until there is something to send, and Enter to send
  (Shift+Enter is a newline; an IME candidate list is never a send). The
  inbox's native `<select>` for the project is a chip row above it. While a
  turn is live the box also offers steer and says a plain send is queued.

- **A short conversation sits on the composer.** The phone transcript is
  bottom-aligned, so two messages no longer float under a screen of blank.

- **Phone scan is a live viewfinder.** Scan QR keeps the camera preview open
  with a frame and a beam that sweeps up and down, then plays a short chime
  when it reads a `pairlink:v1` QR. Paste is still the same URI when the
  camera is missing or denied.

- **Edit `+N −M` stays quiet until you look.** Collapsed `edit` / `write`
  rows (and the expanded hunk header) inherit the row colour at rest;
  hover or focus paints additions green and deletions red. The counts
  sit beside the path so a long name cannot truncate them.

- **Composer pins do not leak the transcript.** Chips are opaque
  (`bg-background`) and stacked with a 4px gap. Goal, plan, wait, and the
  input share one slab behind the dock; the fade is only the join above
  that plate. A parked goal no longer reprints the wait essay on top of
  the wait chip. Blocked reasons stay one truncated line.

- **Conversation list density tracks UI size.** Directory rows, gutters
  and section gaps follow `ui.ui_font_size` (12px → 26px row, 13px → 28px,
  16px → 34px). Conversation size still cannot pack the list — that is
  chrome, not transcript rem. Row menus stay compact; they do not pad the
  list.

- **Settings opens on General.** Sidebar, ⌘,, and ⌘K land on appearance and
  language. The model picker’s **Edit providers** and the unconfigured banner
  still open Models. The conversation-list Settings row is a full-width rounded
  hover pill. Models-tab E2E opens that page explicitly; it is not mounted
  while General is showing.

### Fixed

- **Compression follows a confirmed context window.** A model with a known
  window compacts at 80% of that window (`goal_auto_compact_percent`), and
  at least `compact_output_reserve` tokens (default 8192) under the ceiling.
  A 256k window compacts at 204800; a 1M window at 800000. An unknown window
  still uses `auto_compact_tokens` (default 80000). A context-length
  rejection stores a lower per-model window (a stated maximum, otherwise the
  rejected prompt size) and retries the turn once. It never raises a window.

- **Earlier on the phone loads one page and stays on that page.** Scrolling to the top used to ask again immediately, so the button sat on Loading and the last turn never left the screen. A full page was also packed to the sealed-frame cap, so the display name and the seal made the PC drop it; the phone then tore the link down. Interrupt stays on a queued follow-up.

- **Waiting for a model to start is 30s, not the stream idle budget.** `timeout_seconds` still bounds silence after the first byte. Response headers that do not arrive within 30s fail, and that failure is tried once on a new connection. A tidy that dies there says so, without a graph dump, and does not report the catalog as empty.

- **Jumping to a message pins that send at the top of the pane.** A click
  on the first rail entry used to leave the previous turn on screen: a
  history prepend near the top skipped scroll compensation, and
  `scroll-margin` on the user row kept a gap. The pin runs again after
  paint.

- **Skill tidy no longer paints a full bar and then goes quiet.** The
  progress is an estimate that stays short of full until the model returns.
  `Accept: text/event-stream` on `POST /api/projects/:id/memory/tidy-skills`
  streams the assistant prose (height-capped in the panel) and each skill
  write. The finished card says how many were deleted, created, merged and
  updated.

- **Bound phones update while the pairing QR stays on screen.** Showing the
  QR watches `GET /api/remote/bindings` until you leave Phone. A phone that
  binds no longer stays invisible until you switch settings pages.

- **A phone image on the responses wire still reaches a chat-only front.**
  A responses front that translates onto chat completions rejects an image
  part as having no chat equivalent. That turn is sent once more as chat
  completions. A rejected reasoning summary is dropped and the same
  responses call is tried again, so a text turn stays on responses. A
  responses endpoint that accepts the body is not called twice.

- **A phone chat with a model streams, and the thought stays visible.** The
  platform HTTP stack returns a POST body in one piece, so the reply appeared
  at the end and the thought was a disclosure that closed when the turn
  finished. Completions now read each chunk (`StreamBody` on the device,
  `fetch` in the browser). The thought is the same live row as a PC thread.
  A responses call that sets a thinking level also asks for a summary, which
  is the text that API returns. A thought the endpoint wraps in think tags
  is that row.

- **A phone chat with a model of its own no longer loses or repeats the reply.**
  Leaving the conversation stops the call, so Back does not hide Stop and
  leave the composer stuck. A gateway that resends the whole buffer is not
  concatenated. A finished JSON body whose text contains `data:` is still the
  answer. A responses stream that sends only the completed snapshot is shown.
  A dropped socket is a failure, not a finished empty reply. A hang before
  the first byte uses the same idle timeout. Discover does not wipe a name
  typed while the model list is loading.

- **New chat on the phone stays on the screen.** The start screen is a flex
  column. `mx-auto` there does not stretch, so the project chips and the
  message box sized themselves and ran past the edge. The column now has a
  definite width; extra projects scroll sideways, and the model and thinking
  picks shrink instead of widening the box.

- **iOS declares why the camera component references the photo library.**
  App Store processing rejected the binary because those purpose strings
  were missing. The app still only asks for the camera.

- **A live phone conversation stays under its project.** In progress used to
  be the only place that row appeared, because `list` keeps it off the idle
  page. `list.running[].project_id` names the folder, and the inbox shows the
  same conversation there too. Recents still does not repeat a live row, and
  the idle page still does not spend `thread_limit` on it.

- **`schedule_wake` does not take an id.** The tool offered an optional id
  and the prompt said to pass one. The first arm has no id to copy, so the
  model invented a label and got `store: not found`. The host assigns the
  id. The tool arms or replaces the open wait on this conversation.
  `cancel_schedule` copies an id from the Scheduled list. A leftover id that
  names a live wait on this conversation still replaces that wait. Any other
  leftover id does not fail the arm. An id for another conversation, or a
  wait that is no longer active, still fails.

- **Android update shows download progress.** The banner used to say only
  that a download was in flight. It now shows the percent when the server
  sends a length, and the bytes received when it does not, with a bar for
  the percent.

- **The same assistant sentence no longer floods the transcript.** A gateway
  that resends the whole buffer in each stream chunk was concatenated, so
  one sentence was painted again on every event. A longer chunk that already
  contains the buffer replaces it, and an exact resend of a long buffer is
  dropped. A one-rune or short-token repeat still concatenates. On the phone,
  a late snapshot of the answer already on the tail updates that bubble
  instead of stacking another copy; a tool, question, or user message
  between two identical lines keeps both.

- **Tidy skills stays with the project.** The Memory panel kept one tidy
  card for the whole app, so leaving a project and coming back dropped the
  progress or the result. The card is stored per project: another project
  does not show it, and opening the one that was tidied shows the in-flight
  progress or the finished report. A memory reload already in flight does
  not put the pre-tidy skill list back under that report. Dismissing the
  card, or deleting the project, still clears it.

- **A live phone link no longer looks offline.** The host-chip dot is green
  while the socket is up (relay and direct) and gray while it is down.
  Reconnecting stays a red pulse. The path name stays on the dot's title.

- **Phone connection errors say which failure they are.** A socket that
  never gets an answer (server off, network cut, timeout) is not the same
  sentence as a server refusal. The machine reason or the server's text
  stays on the line. `host offline` is still the hub copy.

- **Android back no longer quits from a conversation.** The system back key
  pops a conversation, or Add a PC, to the screen under it. The activity
  finishes only from the inbox, or from the scan screen when nothing is bound.
  A reply that arrives after Back does not paint that conversation again.
  A dropped WebView result cannot stick the key.

- **Scrolling up pages before the reader hits the top 48px.** The oldest
  loaded turn-nav row could sit on screen — third from the end of a long
  rail, with a partial older turn still above it — and neither the 48px
  gate nor the 80px sentinel would fetch. Leaving the live edge now pages
  when that row is inside one viewport. An older page that does not move
  the seq cursor clears `has_more` instead of spinning the sentinel.

- **Catalog tidy hangs on the latest finished turn, not the sidebar's first.**
  A pinned or just-opened older conversation used to steal the Memory
  panel's model calls and `memory_review` event. `zwai trace` of the turn
  that just finished then missed them.

- **Tidy skills keeps its report when the matching review lands.** Catalog
  tidy records `memory_review` so `zwai trace` still reaches it; that event
  used to re-read the Memory panel and wipe the card the click had just
  painted.

- **Mock Tidy skills does not pace reviewer tokens.** Catalog tidy is a
  synchronous Memory-panel click; chunking the reviewer like a chat held
  the button on "Asking the model".

- **Jump-rail clicks pin the send at the top of the pane.** The target
  was the whole turn group and used native `scrollIntoView`, so a thought
  fold or compact notice sitting above the first tick stayed on screen.
  The anchor is the user bubble; the jump writes the transcript
  scroller's `scrollTop`.

- **Copy no longer reports success with an empty pasteboard.** WebKit's
  `execCommand("copy")` returns true for a hidden 1px textarea even when
  paste is blank. The click now plants `text/plain` on the `copy` event;
  a silent true falls through to the Clipboard API instead of flipping
  the button to Copied.

- **User-mode `Planning next moves` stays on the live tail.** Older turns
  that never got a `done` (or a notice-split earlier work group in the
  same turn) used to keep the live ticker after the conversation had
  already moved on. Only the newest running turn's latest work row
  tickers now; finished folds keep the thought / tool count.

- **User-mode folds only adjacent thinking and tools.** Mid-turn answers
  stay on screen and split the group; however many thought / tool rows
  sit together still merge into one fold.

- **The phone defaults to the same compact transcript.** Adjacent thoughts
  and tool calls collapse into one row. Answers stay on screen and split
  the group. The live tail says **Thinking** / **Planning next moves** /
  **Editing** / **Reading** / **Exec**; opening the row shows the pieces.

- **The last answer is not painted over by the composer fade.** Goal / plan /
  wait pins and the input are one dock. An opaque slab sits behind that
  whole plate (so chip gaps cannot show transcript). The fade is only a
  96px join above it — not a 45% rem hang that covered pins on a tall
  stack and the last lines on a compact one. `--composer-pad` follows the
  dock plus a little air into the join.

- **`write` from eino-tools no longer reports success on a missing body.**
  Omitting `content`, sending `contents`, or passing a non-string body used
  to return `Updated file …` while emptying the file. Pin is
  `a8587cb` ([#8](https://github.com/LubyRuffy/eino-tools/issues/8)).
  Success now names the resolved path and byte count after a read-back.
  The transcript still paints the hunk from the args.

- **An `exec` progress-poll sleep still runs; a long one is biased short.**
  A parallel `exec` that sleeps and then prints progress is fine. Estimated
  remaining time was already biased short on `schedule_wake`, but the same
  padded wait was inlined as a full-length `sleep`, so a fast command sat
  idle until that sleep ended. `exec` now shortens a sleep of five seconds
  or more to about a third of that duration (the sleep still runs) and the
  manager prompt uses the same clock. Extra checks are expected.

- **Jump-rail clicks survive a lazy history prepend.** Scrolling up starts
  a sentinel page; clicking a tick then jumped and cleared the pending
  scroll, so the prepend (especially one that started near the top and
  skipped restore) left the click looking dead. The jump stays pending
  across those pages until the reader wheels. The active tick is the last
  send whose top has reached the top of the pane, not the last bubble
  that is merely visible lower down.

- **Markdown tables stay in the conversation column.** A long cell used
  to set the transcript's min-content and paint under the side panel.
  Cells wrap unbreakable tokens; extra columns scroll inside the answer.

- **Phone Recents is no longer leftovers from In progress.** Live turns
  and parked waits used to occupy the same `thread_limit` page as idle
  conversations, so a busy roster left one project row. `list.threads` is
  now the idle recents page; `list.running` is a separate roster.

- **Phone relaunch keeps the inbox chrome.** A saved pairing ticket
  paints host chips and a connecting skeleton, then the inbox. The scan
  form is only when this phone has never bound, or after Unlink of the
  last PC. Add a PC sits beside the chips (and in the menu) as a sheet,
  so it cannot replace the app. Multiple tickets stay on the phone;
  switching chips opens that PC. The chip label is the name this PC
  sent (`host`), not the hub hostname.

- **Phone inbox subtitles are human text.** In progress / Recents used to
  dump the latest `tool_call` (`schedule_wake({…})`, `report_schedule({…})`,
  `memory({…})`). The host now sends findings / a command / assistant
  prose (or nothing, so the phone can say Waiting), and the phone still
  strips those envelopes from an older host. A findings `report_schedule`
  in the thread is that prose as a notice, not a tool name.

- **Quoted composer chips stay collapsed.** Add to chat used to park the
  highlight as a second bubble in the box. The composer now shows the count
  chip at rest; hover (or focus, or a tap) reveals the snippet to read,
  edit, or drop it.

- **Empty composer has no scrollbar.** Padding plus a wrapping
  placeholder used to overflow by a pixel and paint a thumb. Overflow
  stays hidden until the draft hits the 200px cap.

- **Composer type matches the conversation.** The box used shadcn `text-sm`
  on top of the content size, so what you type looked smaller than the
  transcript. It now uses `--ui-font-size` like the body.

- **Settings no longer opens on a blank page.** The right-hand pane is the
  selected section (General by default), not a Radix `TabsContent` that stayed
  hidden after the config loaded.

- **The window paints after boot.** Settings was allocating a new appearance
  object on every Zustand snapshot, which React 19 treats as an infinite loop
  and leaves a white screen.

### Changed

- **Composer pins are one-line chips.** Goal, plan, and waiting sit on a
  muted Codex-style row above the box (status, truncated title, age or
  next check, icon controls). The transcript wait notice still labels
  Run now / Cancel wait.

- **Font settings are UI / content / code, Codex-style.** Each row is a
  face plus a size. Content defaults to **Same as UI** so sidebar titles
  and the transcript are one size; markdown headings no longer jump a
  size. `ui.font_size: ui` follows chrome. Small / medium / large stay
  12 / 13 / 16px.

- **Scheduled inbox is a main-column page.** Sidebar **Scheduled** selects
  the view (`aria-current="page"`), same shape as Codex Scheduled / Cursor
  Automations. The conversation Agents/Files/Trace rail stays off. Search,
  **All / Active / Paused / Completed** (Active is the default), and **Create**
  stay pinned on the list; **Create** opens a right drawer so the form is not
  stacked on the rows. The form is Codex-shaped: one task field, then
  Details (Runs in / Project) and Frequency (Repeat + value). A short inbox
  name is generated from that task (same `title-namer` as conversations); the
  truncated prompt is the placeholder until it lands. **Expand** fills the
  Scheduled column so a long instruction is readable (Escape collapses first,
  then closes the drawer). Runs in is
  standalone (new conversation each fire) or a thread wake — not a third kind.
  Escape closes the drawer first, then the page. Rows
  are a title plus cadence and next check; expand for pause / Run now /
  Cancel wait. Finished reports stay behind **Open findings**.

- **Settings type is quiet.** Row titles and hints share the chrome size
  (13px regular); ink vs mute is the hierarchy, not a bold label over a
  caption. Menus are a light bordered control in the same size, not a grey
  chip. The extra **Settings** heading in the sidebar is gone (the section
  name is the page title). The page column is centered in the remaining pane
  (`max-w-3xl mx-auto`). Sidebar, title bar and composer controls use the
  same chrome type; **Font size** scales the conversation, not that chrome.

- **Conversation names are chosen from the first message, once.** A long first
  turn used to keep the truncated request in the sidebar until it finished,
  then swap in a generated name — so the row people had been looking at
  vanished. The namer now runs as soon as that opening line is sent. A
  later turn, or a namer that already failed, does not get a second try.

- **Quoted sends tag the highlight separately from the request.** Composer
  annotations are a count chip at rest (hover to read, edit or drop), the
  same shape as a Cursor annotation. The payload uses `<selected_text>` /
  `<user_request>` so the model does not have to guess where the quote
  ends. User and steer bubbles render those as chips plus the instruction,
  not the wire tags.

- **Scheduled waits bias short of remaining-time estimates.** The manager
  used to be told to pick a cadence that can miss a beat, so a check often
  landed after the work had already finished. Extra checks are cheap; a
  late wait looks like the clock is lying. Named clock times the human
  asked for are still honored.

- **A blocked `ask_user` no longer looks like the swarm is still working.**
  The working breathe-dot meant "alive"; a question needs the human. The
  pending card says **Your answer needed** with a still ask border — a
  pulsing ring on the whole dialog was too loud once the card was already
  in view. The title bar says **Your turn**, and the sidebar (including a
  collapsed folder) swaps the progress dot for a pinging question mark.
  `GET /api/threads` carries `awaiting_answer` on that row so another
  conversation's question is visible without opening it.

- **Phone remote lands in the conversation that is actually going, not a new one.**
  After bind the phone opens a live turn (the last one this device used, if
  that is still running, otherwise the first live). If nothing is live it
  reopens the last thread. The inbox is a tappable list; New conversation
  is a compact composer, not the landing screen.

- **The phone transcript is the last turn, not a dump of the whole log.**
  Opening a conversation watches a live-edge snapshot (not the whole last
  turn); pulling up pages older events with `log`. Tool rows stay collapsed to the
  name plus a field preview until tapped, so a live `exec` or
  `report_schedule` is not a JSON wall. Schedule kinds use the same
  one-liners as desktop (`A wait is armed.` / `Scheduled check.` /
  `A wait was cancelled.`); the open conversation paints the parked wait
  (next check, **Run now**, **Cancel wait**) and the standing `/goal` state
  so a silent composer is not a freeze. A `progress` pulse is live chrome on
  desktop, not a chat row; `wait_agents` stays a count chip (`n done ·
  m failed`), never the `elapsed_ms` roster JSON.

### Fixed

- **Scheduled inbox wait rows keep their height.** Create lives in the
  header; the form is not pinned under the list, so several waits cannot
  be squashed into overlapping bars.

- **Scheduled inbox no longer dumps completed findings on the wait row.**
  Several unread fires used to paint one button each, then a stacked list of
  those summaries, so a live wait looked like a wall of finished reports.
  Live rows stay a wait: **Open findings**, with a count when there is more
  than one. Opening a conversation marks every unread fire that landed on
  that same thread. The page no longer grows sideways.

- **`GET /api/threads` carries `title_auto`.** The listing omitted it, so a
  `done` refresh treated a generated name as still machine-owned and snapped
  the sidebar back to the opening line.

- **A force-quit mid-`wait_agents` no longer recounts the leftover roster as
  a new naked swarm.** The blocked wait is completed as a timed-out snapshot
  of those ids (live workers stay `running`). Finished leftovers stay planted
  for `wait_agents` / `resume_agent` but are not re-pinned as
  `spawn_agent({role})` on that leftover turn, so the next wait blocks on
  who was actually still running.

- **The phone launcher is the zwai mark, not Capacitor's cyan lattice.**
  `cap add` left the default iOS App Icon and Android mipmaps in git. The
  home screen showed someone else's logo. Those slots (and the splash) are
  now painted from `internal/desktop/appicon.png`; `go run ./mobile/scripts/genicons.go`
  rebuilds them.

- **Leftover finished workers no longer look like a live army to close.**
  `close_agent` on an already-finished id returns `already_finished`, not
  `cancelled: true`. That lie made a long `/goal` treat one close as a canary
  and walk the leftover roster. The manager prompt says leftover ids stay
  for `resume_agent`. Desktop and phone hide `close_agent` the way the TUI
  already did — Trace still lists it.

- **Copy on a transcript message (and on a code fence) still works in the desktop window.**
  WKWebView often rejects `navigator.clipboard.writeText`; the button swallowed
  that and looked dead. Copy now uses `execCommand` while the click is still a
  user gesture, then the Clipboard API if that path cannot write. Quoted
  bubbles copy the chips plus the instruction, not the `<selected_text>`
  wrappers the model sees.

- **Retracting unread steering drops it from ⌘K.** The palette indexed
  messages, not the live transcript after a retract, so a discarded nudge
  still ranked.

- **⌘K no longer keeps the previous search hits while the next query is in
  flight.** Changing the box used to leave the old rows selectable (and
  the local conversation list flashing) until `/api/search` returned.

- **Embedding backfill no longer drops conversations when the queue is
  full.** Overflow waits for a worker slot instead of waiting for the next
  Settings reload.

- **The conversation namer does not steal the first model error or an empty
  usage pulse.** Naming runs as soon as the opening line is sent, on the
  same mock endpoint as the manager. A counted test injection (and the
  composer's token meter) belong to the turn, not the sidebar label.

- **A blocked phone goal with an empty reason is not labelled as a failed
  turn.** Only the stored sentinel maps to that copy. RPC failures use
  localized strings, not English leftovers.

- **The phone no longer pretends a dead hub socket is still live.** A quiet
  ticket WebSocket is idle-dropped by the hub; the inbox stayed tappable,
  `open`/`log` threw into the void, and a thread opened before `watch`
  finished painted an invisible transcript you could not drag. The phone
  now keepalives with the same punch-ping data frames as the desktop host,
  fails RPC immediately on close, paints a reconnect banner (Retry does
  not unlink), and retries when the app becomes visible again.

- **A parked wait no longer freezes the next-check clock on the first due slot.**
  The arm chip is a snapshot. After a fire (or a busy skip) the banner
  could keep showing that first time until a full reload, so a 30-minute
  interval looked overdue. Replaying the chip cannot rewind `next_run_at`,
  the sidebar tick refreshes `GET /api/schedules` without toasting, and
  `schedule_skipped` refreshes the list too.

- **The phone no longer paints a `wait_agents` / `progress` roster as a JSON wall.**
  Desktop never puts `elapsed_ms` in the chat (a pulse is live chrome; a
  finished wait is a collapsed tool). The phone was stacking every pulse as
  a notice and expanding the tool into the full agent array. Pulses are
  dropped; the chip is a status count; expand is `role status` lines.

- **A parked `/goal` wait no longer looks like the swarm died.** An armed
  `schedule_wake` correctly stops auto-continue, but `done` wiped the header
  to Idle and left the wait chip buried in the report. Title bar is
  **Waiting**, the goal banner says parked (not an error), the wait chip
  pins after the work, listing/`status.waiting` drive the sidebar clock, and
  a stale schedule GET cannot overwrite a newer arm. A fire clears Waiting
  so a one-shot does not look parked after it already ran.

- **The phone no longer waits on the inbox for the whole last turn.** A tap
  paints the chrome from the listing immediately; `open` fills goal/wait,
  then `watch` folds a short live-edge snapshot. Pull up for the rest.
  A long `/goal` turn is not a multi-second freeze. A 2s inbox poll that
  repeats the same roster does not remount the row mid-tap. The transcript
  is a bounded overflow box (not a flex-column list); **Earlier** sits
  above it so paging does not depend on a dead drag. Long tool paths wrap
  inside the column instead of stretching the thread off-screen.

- **The phone no longer treats a parked `/goal` wait as a dead composer.**
  `list.running` carries `waiting`, `open`/`watch` carry the objective flags
  and the wake snapshot, and Run now / Cancel wait / Start goal are RPC
  (`run_now` / `cancel_wait` / `resume_goal`). The inbox puts that thread in
  In progress; the conversation shows Pursuing plus Waiting instead of a
  muted goal strip and a Send box. A long objective is one truncated line
  (same as desktop) so the wait chip and composer cannot be pushed off the
  screen.

- **The jump rail is one tick per human send, not per turn.** A `/goal`
  auto-continue or a wait fire stores a protocol prompt in `user_text`, so
  the turns list used to clone a scheduled-check label for every fire. Those
  rows share the last `user_message`. The hover list is labels on the page
  background, not a shadowed popover of fake bubbles.

- **Clicking the jump rail to a turn still above the loaded tail actually
  lands there.** The rail already listed every human turn; the click scrolled
  before React mounted the prepended row (and gave up if a sentinel page was
  already in flight). The jump now waits for that row to commit, joins the
  in-flight page, and fetches max-size pages instead of crawling the
  viewport.

- **The phone no longer opens a long conversation at the first user message.**
  `watch` with `since` 0 replayed the whole log from seq 1, so the first paint
  was the oldest turn while the desktop was on the live edge. The transcript
  is a bounded scroller stuck to the tail — `min-h-[100dvh]` used to grow the
  page so the visible window was always the oldest rows. A reconnect still
  fills the gap.

- **The phone no longer plays the last turn from the top and then auto-scrolls.**
  Catch-up used to be one `event` frame per row, oldest first, so React
  painted the first user message and the scroller chased the tail for
  seconds. History now rides `ready.events`; the phone queues anything
  that arrives before `ready`, folds once, and only then shows the
  transcript already pinned to the live edge.

- **The phone no longer dumps a schedule wake as a JSON paragraph.**
  `schedule` / `schedule_fired` / `schedule_cancelled` fold to the same
  one-liners as desktop; `schedule_report` stays off the notice list.
  A finished tool row keeps the call args so a findings preview can ride
  the collapsed chip instead of `{"ok":true}`.

- **The phone no longer dumps markdown source in a user bubble.**
  Assistant rows already went through GFM; a user or steer row was a
  `<p>`. Bold, lists, tables and http(s) links now render. A filesystem
  path in a markdown link stays as text so it cannot replace the webview.
  The standing-goal strip under the title uses the same renderer.

- **Phone pairing no longer dies with `host offline` on a freshly minted QR.**
  The PC still posted pairing codes over HTTP after the hub idle-dropped the
  host WebSocket (60s quiet), so Settings said online and the phone redeem
  got 409. The host now keepalives and reconnects that socket; `online` and
  Show QR follow the socket, not the HTTP POST. The phone unwraps the hub
  JSON instead of painting `{"error":"host offline"}`.

- **Picking goal / plan from the slash menu no longer looks like a missed click.**
  The pick used to wipe `/` and leave an empty box with only a placeholder
  swap — and while a turn was running, Send was replaced by Stop. The menu
  now writes `/goal ` / `/plan ` in the composer, keeps the caret, and still
  shows Send once the argument is there.

- **`read` / `edit` from eino-tools no longer lie to the model.** A UTF-8
  file whose first 4096 bytes cut a Chinese rune used to come back labelled
  `gb18030` with a mojibake body; `edit` with only a path, only
  `replace_block`, or an empty replace (delete) all collapsed into
  `either search_block/replace_block or patch is required`. Pin is
  `a1b084f` ([#4](https://github.com/LubyRuffy/eino-tools/issues/4),
  [#5](https://github.com/LubyRuffy/eino-tools/issues/5)). An empty replace
  still paints as `−N` on the collapsed row.

- **Sidebar progress matches the live runtimes without a click.** A
  `/goal` auto-continue or a schedule fire on a conversation you are not
  looking at used to leave the project folder idle until you opened that
  row. The listing's `running` flag is now the source of truth for every
  background conversation; the open one still keeps a live overlay so
  Enter/`done` cannot flicker. The window re-reads `GET /api/threads`
  every 2s while visible.

- **A live desktop window no longer goes white when another `go run` rebuilds the UI.**
  `frontend.Load` serves `dist/` on disk, and Vite deletes the hashed JS the
  already-open window's `index.html` still names. The SPA fallback then
  answered that request with HTML (`text/html`), which WebKit will not
  execute as a module. The bundle is now copied at server start, and a
  missing `/assets/*` file is a 404.

- **Collapsed project folders no longer smear the running breathe-dot.** The
  mark sat in the row's `text-sm` line box, so a 6px progress dot stretched
  into a glow across the closed directory glyph. It is now a clipped badge
  on the corner.

- **A queued follow-up no longer freezes behind post-turn memory.** After
  `done` the composer already looked Idle, then the runtime sat on a
  session-briefing model call before popping the queue — so "1 queued"
  looked stuck. Memory review was already a background extra; the briefing
  now is too. The next turn starts immediately. If that turn actually has
  to compress context, `compacted` `phase: "start"` keeps the Working clock
  and the chrome says **Compressing** (composer banner + transcript notice).
  Quit waits for that extra before refusing a new review. A `/goal`
  auto-continue drains the briefing before copying wrap-up, so the two
  cannot overwrite each other.

- **A parked wait still looks alive.** An armed thread wake used to leave
  the sidebar empty and the title bar Idle, so a `/goal` sitting on
  `next_run_at` looked finished. The row now keeps a breathing clock in the
  folder column (a live turn still uses the progress dot), a collapsed
  folder that only has a wait keeps the same mark, and the title bar says
  **Waiting**. The wait chip on the composer breathes the same clock.

- **Armed waits show their instruction.** The inbox listed every historical
  `done` row first (`next_run_at` ascending), and both the inbox and the
  composer banner hid an empty-title wait's `prompt`. A just-armed check
  was in the database and still invisible. Live/paused rows now sort first,
  the chip/banner/inbox fall back to `prompt`, and a live `schedule` event
  paints the store before `GET /api/schedules` returns.

- **`report_schedule` `next_in_s` rearms a fired delay.** Claim marks a
  one-shot `done` before the turn runs. Recadence used to write `every_s`
  onto that dead row, so the next fire never happened. It now flips
  `done` back to `active` under the same cap transaction as create/resume,
  and records another armed chip. Cancelled and paused rows stay dead.

- **`edit` / `write` rows stay collapsed until clicked.** They used to force
  the hunk open (the same mistake as live `exec` dumping stdout). The
  collapsed row still shows the path and `+N −M`; open it to see the
  highlighted change.

- **macOS desktop can reach LAN model endpoints.** Sequoia+ Local Network
  privacy treats the Wails window as its own app. `go run ./cmd/zwai
  desktop` was a naked binary (`a.out`, no Info.plist), so Discover
  against a private-network URL failed with `no route to host` while
  Terminal `curl` worked. Desktop now re-execs through
  `~/Library/Caches/zwai/zwai.app` (stable bundle id + usage string) and
  the error names the System Settings toggle.

- **Settings failures toast instead of hiding above the fold.** Phone
  pairing used the same red line under the page heading Discover used to:
  scroll to the control, click, nothing looks broken. A failed Settings
  save and a failed project save now use that same dismissible toast
  (× to close). A refused project working directory still sits under the
  field that caused it.

- **Discover models failures toast instead of hiding above the fold.** The
  error used to paint as a red line under the Models heading, so expanding a
  provider and clicking Discover looked like a no-op until you scrolled up.
  It is now a dismissible toast over Settings (× to close), same as a Hermes
  notice.

- **Fresh clone `npm install` no longer dies on npm 12.** The lockfiles had
  been written against a mirror. npm 12's `allow-remote=none` treats a
  tarball whose host is not the install registry as a remote package
  (`EALLOWREMOTE`) and a new machine with the default registry never
  reaches the UI build. Resolved URLs are `registry.npmjs.org`;
  `frontend/.npmrc` and `mobile/.npmrc` pin that so a user-level mirror
  cannot rewrite them on the next install.

- **A mistaken `complete_goal` is recoverable.** The manager used to close a
  standing objective by calling `complete_goal` to end a turn (summary even
  saying the work was still open), and there was no undo: Play hid itself,
  Resume rejected "already complete", auto-continue died. `reopen_goal`
  undoes it in that turn and resets the auto-continue budget (a complete
  at the cap must not immediately recap); **Start** on the Done banner
  reopens it later.

- **Exec stdout stays collapsed.** A live `exec` used to force the row open
  and leave the dump on screen after it returned. The summary still shows
  the latest line while it runs; the body is behind a click. Other pending
  tools still open to watch, then fold when the result lands.

- **Sidebar progress stays visible from the list.** A working conversation
  only painted its breathe-dot after you clicked into it (`runningId` was the
  open thread). Leaving, or looking at another project's folder, hid the
  mark. The row now keeps `running` when the turn starts or when you switch
  away, a busy folder stays open like the active one, and an explicitly
  collapsed folder keeps the progress on the directory glyph.

- **Streaming answers no longer flicker a finished chart.** A closed `chart`
  fence remounted on every later token because the markdown `pre` renderer
  was an inline function — a new component type each parse, so Recharts
  painted from an empty box and replayed the grow animation. The plot keeps
  the same instance and only redraws when the spec or the box size actually
  changes.

- **Run now hides the wait chip and does not re-fire the same cron slot.**
  Clicking **Run now** started the check but left "Waiting / next check …"
  on the composer with the original due time, and an early cron tick
  (`nextAfter(now)`) was still that same slot, so 01:35 would fire again.
  The banner hides while the conversation is working. A cron run-now
  consumes the pending slot.

- **Cancel wait continues a parked `/goal`.** Cancelling a thread wake after
  the wait-turn had already ended used to leave the standing objective
  idle: `continueGoal` only ran at turn-end. Cancel on an idle conversation
  now starts the next pursuing turn. A cancel during a live turn still
  restores auto-continue when that turn finishes.

### Changed

- **Phone pairing no longer asks for a Host Token.** Settings → Phone is
  hub URL + enable. zwai mints the credential into `$ZWAI_HOME/remote/host_token`
  and does not show it. Aigateway `pairlink.open_registration` (default on)
  admits that token so bind and relay work without 设备连接. `PUT /api/remote/token`
  still exists; the UI does not use it.

- **An `edit` or `write` in the transcript is a highlighted hunk, not a
  status line.** eino-tools still returns `ok: replaced block in …` /
  `Updated file <abs> (N bytes)` (that string is what the model sees). The UI rebuilds
  the change from the args: `search_block` / `replace_block` or `patch`
  for edit, `content` for write (all additions). Red deletions, green
  additions, syntax colours from the path suffix, `+N` (write) or `+N −M`
  (edit) on the collapsed row. A write of hundreds of lines is clipped
  in the expanded view; the count is still the real size. An empty write
  is the path and the empty-file line, not `+0`. The row stays collapsed
  until clicked, same as `exec` — a transcript of writes is not a wall of
  hunks. A failed call keeps the error above the attempted change.

- **Wake banner is Run now / Cancel wait, not an icon-only X.** The X sat
  under the goal banner's dismiss, and the labeled cancel lived on a
  transcript chip that had already scrolled away, so people would not
  touch it. The composer banner and the armed-wait notice both offer
  **Run now** (fires immediately) and **Cancel wait**.

- **Goal pause says how to resume.** Hitting `swarm.goal_max_auto_turns`, a
  no-progress hold, or Stop used to fold `goal_capped` / `goal_idle` behind
  the session's Worked-for row, so the banner's Paused badge looked like a
  crash. Those notices stay outside the fold and tell you to press **Start**
  on the goal. The banner repeats that this is not an error, and Start is a
  labelled button.

### Added

- **Transcript markdown highlights code and paints formulas.** A language-tagged
  fence used to sit as a grey dump; it now uses the same syntax colours as a
  `read` listing, with a copy control on the block. `$…$` / `$$…$$` and
  `math` / `latex` / `tex` fences render through KaTeX (copy on display math
  copies the source). An unclosed `$$` is closed while the answer is still
  streaming so the formula can paint live. The manager prompt tells it to tag
  fences and to write mathematics as LaTeX, not as a code fence. The phone
  remote renders the same math and copy controls (highlighting stays on the
  desktop `read` tokenizer).

- **`reopen_goal`.** Manager-only, mounted next to `complete_goal`. Undoes a
  `complete_goal` in the same turn so auto-continue keeps going. **Start**
  on a Done banner is the human path after the turn has already ended.

- **`go run` builds the UI when it is missing or stale.** A clone used to
  compile `go:embed` against empty `frontend/dist` and serve a 404 until
  someone ran `make frontend`. `zwai desktop` / `web` now call
  `frontend.Load`: from a checkout it fingerprints the TypeScript sources,
  runs `npm install` / `npm run build` only when that hash (or
  `dist/index.html`) changed, and serves the directory on disk — embed
  cannot see a bundle written after this process was compiled. `//go:generate
  go run generate.go` in `frontend/embed.go` is the same path (`make
  frontend`). An installed binary with no checkout still serves the embed.
  `go test` skips the rebuild so the suite does not need Node.

- **Phone is a compact screen on the same conversation.** Pairlink `watch` /
  `unwatch` pushes the desktop SSE kinds (same `seq`) with clipped bodies
  (`event_chars`, empty `spawned` text, 64KiB cap). The iOS/Android shell
  renders send / follow-up / steer / stop / ask / goal / plan / markdown /
  tools. Settings, Files, PTY and Trace stay on the PC.

- **Scan a phone to this PC.** Settings → Phone shows a high-contrast pairing
  QR (`pairlink:v1:<hub_url>:<code>:<host_spk>`). The iOS and Android apps in
  `mobile/ios` and `mobile/android` scan that code (paste is the same URI). Slim
  RPC lists 5 threads, in-progress work, and maps start/send/steer/stop/answer
  onto the existing engine. Pairlink carries ciphertext; aigateway only relays.
  UDP blocked still works (`path=relay`). Host Token lives under
  `$ZWAI_HOME/remote/`, never in `/api/settings`. Simulator paste of the same
  URI (`simctl pbcopy` / Android `input text`) is how the packaged apps are
  driven when there is no camera; see `mobile/README.md`.

- **Open findings inserts the minted conversation.** Opening a standalone
  fire used to load the transcript while leaving Recents on the origin, so
  the title bar stayed "New conversation". `openThread` now upserts that
  row.

- **Scheduled-task E2E and kind freeze.** Playwright `e2e/schedules.spec.ts`
  drives a standalone inbox wait (Add wait → Run now → Open findings on the
  minted conversation, `Scheduled check.` chip, not a user bubble with the
  protocol wrapper) and a REST thread wake (banner + Cancel wait) on the
  mock provider. `TestNotifyKindsAreStableAcrossTheWire` freezes `schedule`
  / `schedule_fired` / `schedule_skipped` / `schedule_report` /
  `schedule_cancelled` to the same strings the front-end `KINDS` list
  subscribes to.

- **Schedule ticker in `App.New`.** `Engine.StartScheduler` looks for due
  waits every `schedule_tick_ms` (default 1000). A busy target is skipped
  (`schedule_skipped`) without bursting missed ticks after restart.
  `Shutdown` stops it. The TUI has notices, not an inbox.

- **TUI schedule notices; mock scheduled turns.** The terminal status line
  shows a one-line armed / cancelled / findings notice (quiet reports stay
  silent; no inbox). `--mock` auto-calls `report_schedule` on a scheduled
  check (`ZWAI_MOCK_SCHEDULE_QUIET=1` empties findings;
  `SetMockScheduleSpawn` restores fan-out; `ZWAI_MOCK_SCHEDULE_WAKE=1` arms
  a min-interval wait).

- **Scheduled inbox, wake banner, and Swarm caps.** The sidebar **Scheduled**
  control (`data-testid="schedule-inbox"`, `aria-haspopup="dialog"`) opens a
  dialog: list waits (pause/resume/cancel/Run now), create a standalone job
  (title, prompt, exactly one of delay / interval / cron, optional project),
  and open unread findings in that fire's conversation. Unread counts belong
  in the trigger's accessible name, not only the badge. An active thread wake
  on the open conversation gets a composer banner (next check + cancel). An
  armed `schedule` notice Cancel is `DELETE /api/schedules/:id`. Settings →
  Swarm edits `schedule_min_interval_seconds` / `schedule_tick_ms` /
  `schedule_max_active` (defaults 30 / 1000 / 32) as part of the whole swarm
  object so a PUT cannot zero the Go struct. Chrome strings are in `en`/`zh`.
  Run-now while busy sets a localized error (`skipped_busy`) inside the inbox
  dialog.

- **Scheduled-task inbox HTTP API.** Same-origin `GET/POST /api/schedules`,
  get/patch/delete one wait, `POST /api/schedules/:id/run` (202, even when
  `next_run_at` is still future), and `POST /api/schedules/runs/:rid/read`.
  List returns `{schedules, unread}` where `unread` counts runs with
  `unread=true`. Run-now while the target conversation is busy is `409`
  `code: skipped_busy`. The web client folds `schedule` / `schedule_fired` /
  `schedule_skipped` / `schedule_report` / `schedule_cancelled` into chips
  (quiet reports drop that turn's chat bubbles and keep Trace), and
  subscribes to those kinds live so a kind missing from `KINDS` cannot sit
  stored-and-invisible until reload.

- **Quiet scheduled checks archive like Codex.** Empty `report_schedule`
  findings, or a finished scheduled turn with no answer, close the run as
  `quiet` (unread cleared, `turn.quiet`). A manager answer without a report
  is `findings` and unread. Standalone quiet fires hide the minted
  conversation from Recents; findings stay in the sidebar. A crashed or
  cancelled scheduled turn marks the run `error` and unread so it cannot
  stick `running`.

- **Pending thread wakes pause `/goal` auto-continue.** An active
  `kind=thread` wake targeting this conversation, or a claimed fire still
  `running`, is the next turn: `continueGoal` reaps parked workers and
  returns, including a one-shot delay that is still due. Cancelling that
  wake while the conversation is idle starts the next pursuing turn
  immediately. A cancel during a live turn still restores auto-continue
  when that turn finishes. Paused, cancelled, done-with-no-run, and
  standalone origin-only rows do not suppress.

- **Manager schedule tools.** The manager can arm a wait on this conversation
  (`schedule_wake`; optional id upserts instead of minting a second), arm an
  independent job on a human-originated turn (`schedule_task`), cancel by id
  (`cancel_schedule`), and report a scheduled check (`report_schedule`; empty
  findings return `{ok,quiet}`). Workers get a JSON deny stub. The ticker
  that fires due waits starts from `App.New` (`StartScheduler`).

- **Waiting on the manager prompt.** When progress is gated on time or a
  condition that is not worth polling in this turn, the manager is told to
  call `schedule_wake` and end the turn — not to spin, block a tool, or wait
  for the human to remind it. Open wakes for this conversation land in extra
  (`## Scheduled`: id, next, cadence type, prompt head) so it can upsert.
  `schedule_task` only when the human asked, or after `ask_user`. A scheduled
  turn reports through `report_schedule`.

- **Live `exec` output.** While a shell command still runs, Web and TUI stream
  stdout/stderr into the pending tool row (`tool_delta`, broadcast only, keyed
  by `tool_call_id`). The model still gets one JSON `tool_result`. A `\r` in
  the output overwrites the current line. The pending row starts open
  and the output box follows the tail (wheel-up unpins).

- **Show more on long sidebar groups.** A project folder and Recents
  show the five conversations active in the last seven days. The rest
  sit behind **Show more** (and **Show less** folds them again). The
  open or running conversation stays visible so More cannot hide the
  row on screen. Pinned is unchanged.

- **Same-turn interrupt injection.** Unread steering under the working line
  can **Interrupt** the current manager tool or generate (workers stay up)
  so those nudges land on this turn, or **Delete** one bubble so the model
  never sees it. `POST /api/threads/:id/preempt`, `DELETE …/steers/:seq`,
  events `steer_preempted` / `steer_retracted`. Stop is still the turn
  cancel.

- **In-turn retry of a recoverable model error.** A truncated tool-call JSON
  (`400 Unterminated string`), a `429`, or a dropped stream used to fail the
  turn and `goal_blocked` on the first hit. The manager now re-enters the
  same turn (drops the invalid arguments so they are not sent back, records
  `model_retry`) twice before the turn fails. A real refusal still blocks
  immediately.

- **Interactive questions (`ask_user`).** The manager pauses this ReAct turn
  with a multiple-choice card (1–3 questions, host-injected Other). Web,
  desktop, TUI and `--task` can answer; workers cannot. Status is
  `awaiting_answer`. Composer Enter is Other, not a follow-up. A crash
  resume re-arms the questionnaire. Piped TUI stdin fails the tool instead
  of hanging.

- **`/plan` before changing anything.** A conversation-level planning mode
  unmounts write/edit/exec (and similar). The manager explores, asks, and
  writes `$ZWAI_HOME/plans/<thread>/PLAN.md`. Edit the banner, then
  **Implement** to remount those tools and start the work. Entering plan
  pauses an open `/goal`; Implement does not resume it. TUI: `/plan`,
  `/implement`, `zwai tui --plan`.

- **Compact briefing on demand.** The compressed-context notice stays a
  one-liner (token counts, transcript unchanged). An icon opens the
  briefing later turns will see, instead of pasting it into the chat.

- **Integrated terminal.** Title-bar icon (and ⌘J) opens a bottom PTY in
  the current conversation's workspace — the project's directory when the
  conversation is in one. Each click starts a new session; the server
  resolves the path, the client cannot pick one. Same-origin WebSocket,
  eight sessions per process.

- **Charts in answers.** When two or more comparable quantities would be
  easier to see as a plot, the manager emits a fenced `chart` block
  (bar, line, area, pie JSON), keeps the prose to the takeaway, and is
  told not to restate the same series as a list, a markdown table, or
  emoji. The transcript paints the plot and keeps the rows as a table
  behind a tab. No new event kind — the fence lives in the assistant
  markdown.

- **`Registry.SetMaxConcurrent`.** Resizes a live swarm's worker gate so
  waiters see a new cap without a restart. Assigning `MaxConcurrent`
  after the first spawn still does not wake them.

- **Tail-first conversation history.** Opening a conversation fetches
  `GET /api/threads/:id/log` for one viewport of the live edge, then
  the event stream resumes after that seq. Scrolling up pages older
  events. The left jump rail still lists every human turn.

- **Rolling session memory.** A conversation-local briefing is refreshed
  from the event log (token/tool breakpoints, or when compact is about
  to run) and recorded as `session_memory`. `/compact`, auto-compact,
  and a `/goal` session cut copy that view instead of re-summarizing a
  folded ADK transcript. The chat ignores the event the way it ignores
  a generated title.

- **Wide layout from the title bar.** The conversation still defaults to
  the reading column. A title-bar control (and ⌘K) switches to a wide
  layout that fills the space between the sidebars. Same
  `ui.content_width` as Settings → General.

- **Global personality.** **Settings → Personality** stores install-wide
  preferences (tone, language habits) in `config.yaml` and adds them to
  every manager system prompt, including `zwai tui`. Empty omits the
  section. A project's instruction is the business context and wins on a
  conflict. Sub-agents do not see it.

- **Interactive `zwai tui`.** No `--task` opens a composer and keeps the
  session, like the other terminal CLIs. Enter sends the next turn on the
  same transcript; `ctrl+c` leaves. `--task` is still the one-shot path
  that starts immediately and exits when that run finishes. The idle
  composer parks the real terminal cursor at the insert point so CJK
  IME preedit follows the committed text. Typing `/` opens a Codex-style
  command popup (rounded surface, name + description, prefix filter,
  `/model` and `/reason` pickers, `/help` / `/clear` / `/exit`).
  `shift+tab` still cycles thinking level; `--model` / `--reasoning` set
  the same choice for a one-shot run.

- **Sub-agents can read a project's memory.** On a project with memory on,
  workers receive the notes snapshot, the skills index, and `skill_view`.
  They still cannot call `memory` or `skill_manage`. Their final message
  is the task result; they may append a short durable convention or
  procedure for the manager to store. Most tasks have nothing to add.

- **Memory quality is enforced in the tools, not only in the reviewer prompt.**
  `skill_manage` create that collides with an existing skill (edition suffix,
  shared summary, copied body) is refused and names the skill to patch.
  `memory` add/replace refuses a note longer than `memory.entry_max` (default
  360) and a note that restates a recorded skill — the summary or the
  steps. The Memory panel's editor still uses the total notes budget only.

- **`/goal` work sessions.** A standing objective no longer welds itself
  into one turn until 200 manager rounds. Each pursuit turn ends when
  the manager stops calling tools. `swarm.goal_session_max_iterations`
  (default 40) is eino's ReAct slice: hitting it extends the same turn
  without a confirm, a session cut, or spending `goal_max_auto_turns`.
  Context at or above
  `swarm.goal_auto_compact_percent` (default 80) is compacted first.
  In-flight sub-agents are parked across sessions instead of killed.
  Finished session turns fold in the transcript the way Codex's
  "Worked for …" rows do. Goal pursuit no longer pops the
  `max_iterations` confirm. Sub-agents spawned during a session
  survive manager-context cancel (`Handle.Cancel` / `Cleanup` /
    `Close` still stop them).

### Fixed

- **`ask_user` fills the conversation column.** The question card used
  `max-w-lg` (the modal default), so it sat in a ~32rem island next to the
  48rem reading column. It is `w-full` inside `--content-max` like the rest
  of the transcript.

- **The live turn no longer ghosts itself in the follow-up tray.** A leftover
  Enter after ⌘Enter, or a CJK IME writing the committed string back into the
  box, used to enqueue the same words that had just started the turn. Injecting
  (⌘Enter or Steer on the row) drops a queued copy of that text; a
  `user_message` that matches a waiting row deletes it so the next turn does
  not repeat the request.

- **The left jump list stays readable in a long conversation.** A dozen
  turns used to stack a second scrollbar on the tick cluster and clip each
  request to one truncated line. Ticks now pack into a fixed-height
  minimap; the hover list is wider and wraps to two lines.

- **A truncated tool-call JSON no longer pins a `/goal`.** Same-turn
  `model_retry` still runs twice. If that still fails, this turn errors and
  the standing objective auto-continues (follow-ups still win). A real
  refusal still `goal_blocked`. `goal_idle` / `goal_max_auto_turns` still
  stop a loop.

- **A missing `spawn_agent` task no longer crashes the turn.** eino's ToolNode
  turns a Go error into `NodeRunError`, and a pursuing `/goal` then
  `goal_blocked` instead of letting the manager fill in the field.
  Lifecycle tools now return a JSON error result for missing arguments, an
  unknown or still-running target, unreadable JSON, and a closed registry —
  the same class of miss as `send_message` to an unknown id.

- **Scheduled is a dialog trigger; busy run-now errors show in the inbox.**
  The sidebar control used a collapsed `SidebarSection`, so a screen reader
  heard a fold and the chevron lied. It is now `aria-haspopup="dialog"` with
  `aria-expanded` tied to the inbox, no chevron, and unread in the accessible
  name (`Scheduled, 2 unread`). Run-now `skipped_busy` used to set `store.error`
  behind the dialog overlay; the dialog now shows that string as a labelled
  `role="alert"`, and closing the inbox clears it.

- **Empty `done` only quiets fired scheduled turns.** The reducer used to
  treat any notice on the turn as `schedule_fired`, so arming a wait,
  `goal_continued` / compact, or a findings `schedule_report` plus empty
  `done` hid the chip. Quiet now requires `schedule_fired`, empty
  `done`, and no findings report on that turn.

- **A scheduled check with no `schedule_report` and an empty `done` hides
  the fired chip.** The engine already archives that turn as quiet; the
  transcript reducer only quieted empty `schedule_report` payloads, so
  the "Scheduled check." notice stayed. Empty or whitespace `done` after
  a fired chip now marks the turn quiet and drops its chat bubbles.
  Non-empty `done` is findings. Ordinary empty `done` is unchanged.

- **Inbox create and the schedule ticker share one frozen cap.**
  `StartScheduler` already snapshotted `schedule_max_active` /
  `schedule_min_interval_seconds` (and now the default provider) so a
  `PUT /settings` `Replace` cannot race the tick. Create, resume, field
  patch, and schedule tools used to read live `cfg.Swarm`, so a cfg write
  without `ApplyLiveSwarmLimits` let the inbox arm more waits than the
  ticker would run. Those paths now use the same helpers; Settings still
  refreshes the snapshot.

- **A leftover scheduled turn that cannot restart closes its run.** Resume used
  to `FinishTurn` a superseded leftover or an unresumable `ScheduleContinue`
  row and leave the bound fire `running`, so `HasRunningRun` never cleared
  and `CountRunningRuns` held a cap slot. Those paths now call
  `finishScheduledRun` (`error` / unread). The live `run()` hook also closes
  the fire when `FinishTurn` itself misses (deleted thread).

- **A claimed one-shot still pauses `/goal` auto-continue.** Claim marks
  the delay `done` and inserts a `running` run before `StartTurn`; looking
  only at `status=active` let `continueGoal` steal the turn (`ErrBusy`,
  no resurrect).

- **`schedule_task` stays blocked after resume of an implement-plan turn.**
  `occupy()` wipes the in-memory plan flag; the gate now also reads
  `plan_implemented` on the turn, so a leftover execute turn cannot mint
  a standalone job.

- **A generated conversation name survives the `done` list refresh.** The
  title-bar used to snap back to the truncated prompt when `GET /threads`
  still had `title_auto` after the `title` event had already named the row.

- **Slash menu follows the `/` token, not column 0.** Typing `/` after
  existing text (or CJK with no ASCII space) opens goal/plan/compact the
  way Cursor does. `foo/bar` and `https://` stay ordinary text. Escape
  drops only the `/query`.

- **CJK IME Slash key now opens the command menu.** With Chinese punctuation
  on, that key inserts `、` (or `／`) instead of `/`, so the palette never
  appeared. The composer rewrites those runes to `/`; TUI and `StartTurn`
  parse them the same way.

- **Unread steering survives a manager re-entry.** `RunWith` used to wipe the
  inbox at the start of every slice, so a steer queued before the next
  generate vanished from Interrupt and Delete while the pin stayed on
  screen. The inbox is registry-lifetime; only the transcript snapshot
  resets.

- **Interrupt after the last generate no longer cancels the next turn.**
  `Preempt` with no live epoch armed the next `bindEpoch`. `TakePreempt`
  now clears that pending cancel, and a successful run with unread
  steering still re-enters this turn.

- **⌘Enter during `ask_user` is a steer, not Other.** Goal edits and
  follow-up promotions were also being stamped onto every question.

- **A late answer after Interrupt cannot auto-fill the next card.** The
  stash only applies to a call that has not finished waiting.

- **A cancelled generate is not recorded as a finished answer.**

- **Interrupt during generate no longer deadlocks the stream.** Closing the
  inner reader while `Recv` was blocked does not unblock eino's pipe, and
  on a copied stream it nests `sync.Once`. The wrapper waits for the
  provider to EOF (it already sees epoch cancel) and then maps that to
  `context.Canceled`.

- **Lowering `max_concurrent` tests keyed waiters by role.** `ModelBuilder`
  runs after the gate, so two live workers racing an increment used to
  close the wrong release channel and hang `Done`.

- **PTY `ready` is on the copy loop as well as the HTTP upgrade.** Tests
  that drive the WebSocket without `Start` still get the cwd frame; the
  live upgrade still sends it before fork so a refused PTY can name the
  tab, then `error`.

- **PTY origin is loopback, not `Host`.** A DNS-rebind page whose Origin
  host matched `Host` used to upgrade. Blank Origin is allowed only from
  a loopback peer. Mutating `/api` with a non-loopback Origin is `403`.

- **Escape in `/plan`, ask Other, and banner editors no longer Stops the
  turn.** Capture-phase Escape ignored those fields.

- **`ask_user` sets Waiting immediately**, so Enter answers instead of
  queuing a follow-up that can never run. A resumed question stays
  pending. `plan_implemented` starts the working clock.

- **Scrolling up a long conversation now loads the older page.** The top
  sentinel's IntersectionObserver fires ~80px early; the hook used to
  ignore that and never listen for `scroll`, so dragging to the first
  loaded row showed empty space. Sentinel intersection pages now, a
  scroll to the top pages even after that first shot, and a prepend
  does not yank the reader back down if they already reached 0.

- **Integrated terminal would not start a shell.** `Setpgid` was set on
  the PTY command; `creack/pty` also sets `Setsid`, and Darwin refuses
  both (`fork/exec … operation not permitted`). The session is the
  process group; Close still kills `-pid`.

- **/plan and ask_user reach the server.** The composer and ask card already
  called store actions that were missing, so the bundle would not typecheck.

- **Empty textareas look like fields.** The shared `Textarea` had no
  border, so New project's instruction (and Memory notes) looked like
  leftover whitespace. It now uses the same `border-input` chrome as
  `Input`. Nested uses (composer, message edit) keep the outer chrome
  only.

- **Composer card kept its top-left border.** Giving `Textarea` a default
  fill left the composer input opaque. That square background overflowed
  the rounded card and painted over the top corners. The nested field is
  transparent again, same as message edit.

- **Raising sub-agents-at-once takes effect on workers already queued.**
  The first spawn used to mint a buffered semaphore under `sync.Once`,
  and a parked `/goal` registry kept that cap until a restart. Settings
  now resizes the live gate, so extra slots open immediately; lowering
  it does not kill in-flight workers.

- **`wait_agents` no longer reports leftover workers as unknown after a
  restart between `/goal` sessions.** The next turn used to create an empty
  registry and drop previous spawn results from replay, so ids from the last
  session vanished. Finished workers are planted from the conversation event
  log, still-running ones are restored under the same ids, and a continuation
  re-pins those spawn ids. A `cleanup` kill plants as stopped rather than
  restarting the worker.

- **Add to chat no longer vanishes while a turn is streaming.** Selecting
  transcript text used to flash the pill then hide it: auto-follow (and a
  live thought's inner scroll) fired `scroll`, and token replacements
  collapsed the native selection. The snippet is snapshotted until you
  add it, click away, wheel, or press Escape, and selecting unpins follow.

- **Parked `/goal` workers no longer look finished while `wait_agents`
  is still blocked.** A session yield used to paint leftover sub-agents
  Done (and freeze their in-flight `exec`) because manager `done` was
  treated as cleanup. They stay running until a real `finished` or a
  `cleanup` kill; the wait card no longer counts a finished row as
  someone still being waited on.

- **Parked `/goal` workers keep recording after the manager returns.**
  `RunWith` used to restore a nil notification sink (and nil spawn/finish
  hooks) the instant the manager stopped calling tools. In-flight
  sub-agents kept running, but tool rows and `finished` fell on the floor
  — Agents stayed on starting with an empty pane, and the next session
  spawned replacements. `SetHostNotify` plus default lifecycle emitters
  keep that gap audible. Opening a worker whose tools sat above the live
  edge still fetches `GET /agents/:agent/log` even after paging claimed
  the log was complete.

- **Opening a long conversation no longer empties the Agents tab.** The
  live-edge log page is often only recent manager tools; `spawned` /
  `finished` had fallen out of that window, so the panel said there were
  no sub-agents. That page now carries those roster rows as a sidecar
  (without moving the paging cursor).

- **Opening a long `/goal` no longer replaces the transcript with a wall
  of "Started" rows.** The roster sidecar used to fold every historical
  `spawned` into the manager chat, so paging stopped at those names and
  the actual work (and each worker's tool log) looked gone. Sidecar
  rows now hydrate the Agents tab only. Opening a worker whose tools
  fell out of the live-edge viewport fetches
  `GET /api/threads/:id/agents/:agent/log`.

- **Switching into a running conversation no longer shows the empty-state
  idea cards.** The live-edge log page is often only worker tool rows;
  that used to look like a brand-new chat (while the roster still listed
  the workers). Opening now pages until a manager row exists, and the
  welcome pane stays off while a turn is running, workers are on the
  roster, or older history is still above the tail.

- **Opening a sub-agent lands on its latest line.** The Agents tab log
  used to paint from the first tool call. It now follows the live edge
  the same way the conversation does (and offers Jump to latest after a
  wheel-up).

- **A failed `/goal` turn no longer hides why it stopped.** The banner
  stored a generic `the last turn failed` and the session row still said
  工作了, with the error inside a collapsed fold. The banner now shows the
  public turn error (the sentinel is localized for older conversations),
  a failed session stays open as 停止于, and a collapsed preview prefers
  that error over the last answer.

- **`/goal` Start is resume, not a gap between sessions.** The banner Play
  control only appears when the objective is Paused or Blocked. A pursuing
  turn that just ended still shows 进行中 and auto-continues; Stop pauses
  the goal (`goal_capped`, `{reason:"interrupted"}`) so Start can resume it.

- **Switching conversations lights the latest jump-rail tick.** The
  opener follows the live edge; measuring at scrollTop 0 before that
  jump used to leave the first tick current.

- **`/goal` session wrap-up stays off the transcript.** The cue 30s
  before the time cap is still delivered to the in-flight manager, but
  it is no longer recorded as a `steer` (or a stored user message), so
  it cannot show up as a 引导 bubble. Replay of older sessions hides
  the same text. An unread wrap still cannot become a human turn.

- **A compact briefing that is a transcript dump is refused.** The
  summarizer used to persist a `Tool:`/`Human:`/`Assistant:` replay or
  pasted exec JSON as `compact_summary` / `session_memory`. That briefing
  is now rejected: the thread fields stay, the event carries `err`, ADK
  state is not folded.

- **Session memory on a long `/goal` no longer tries to swallow the whole
  event log in 15s.** Refresh is incremental and newest-first under a rune
  cap (tool results clipped harder than answers), on the provider idle
  timeout. A failed refresh does not stamp `through_seq`. A failed or
  refused refresh does stamp `session_memory_tokens`, so auto-compact
  cannot resend the same payload on every Generate. `/compact` and
  auto-compact summarizer input is capped the same way. A stored
  transcript dump is omitted from the manager prompt.

- **A `/goal` session cut hands off usable state.** Wrap-up manager
  answers are copied into session memory; heat is `goal_auto_compact_percent`
  of `min(model window, auto_compact_tokens)` rather than 80% of a
  million-token window; a moved session briefing still folds when the meter
  is cold. The wrap cue names `block_goal` when the same obstacle was
  retried; it does not call the tool itself.

### Changed

- **A finished scheduled turn now closes its run.** The ticker used to leave
  `schedule_runs.status=running` after `FinishTurn`, so `HasRunningRun`
  could stick until the next crash. Quiet, findings, and error are written
  on the way out.

- **An open `/goal` no longer promises an immediate auto-continue after every
  wait-turn.** A pending wake is the next turn until it fires.

- **`ask_user` is a question dialog, not a chip row.** Numbered choices,
  a radio list, Other only after that row is picked, then Submit. Same
  API; the empty textarea under every card is gone.

- **A recoverable ChatModel failure no longer dumps `NodeRunError` on the
  banner.** Truncated tool JSON that still fails after in-turn retries
  becomes a one-line public error; the graph path stays in Trace.

- **`/goal` turns end when the manager stops calling tools, like Codex.**
  There is no wall-clock session timer. `swarm.goal_session_max_seconds`
  is gone; a leftover YAML key is ignored, and the next Settings save
  drops it. Historical `goal_session` events still replay. A continuation
  that finishes with no counted tool activity records `goal_idle` and
  stops auto-continue until a human message or Start. `zwai tui --goal`
  holds the same way instead of looping until `goal_max_auto_turns`.
  `block_goal` now requires
  the same genuine blocker on at least three consecutive turns.

- **`/goal` is a slash command at every layer, not a user task.** Codex
  `parse_slash_name` cuts the name at whitespace, so a CJK objective glued
  to `/goal` (IME never inserts that space) became an unknown name and a
  chat line. The parser now splits on the ASCII identifier, accepts the
  fullwidth solidus `／`, and the engine intercepts `POST /turns` the same
  way Codex dispatches `SlashCommand::Goal`. Idle starts the turn; a live
  turn is steered. `zwai tui` `/goal` is in the catalog and sends the
  objective, not the slash line.

- **`/goal` tool-round slices stay on the same turn.** Hitting
  `swarm.goal_session_max_iterations` no longer records `goal_session`
  (`reason=iterations`) or spends `goal_max_auto_turns`. The same turn
  extends in place (no confirm card). Historical `reason=iterations`
  events still replay as a notice.

- **Memory extract stays on the append-only event log.** Post-turn
  auto-review reads this turn's events (and a clipped session briefing),
  never the compacted ADK transcript. If the manager already wrote with
  `memory` or `skill_manage`, auto-review is skipped; **Review now** still
  runs. Rewind clears a session briefing whose through-seq landed in the
  deleted range.

- **Auto-compact clears old tool results first.** Replayable catalog
  results (file bodies, listings) older than the last three are replaced
  with a placeholder before a full fold. Spawn/memory/lifecycle results
  stay. There is no idle Phase-2 distillation.

- **Compact streams the briefing, like Codex, and has no second timeout.**
  `/compact` and auto-compact used a one-shot Generate behind a swarm
  deadline. That second clock is gone: the briefing drains Stream, and
  silence uses the provider idle timeout (`timeout_seconds`). eino's
  summarizer still calls Generate — a wrapper streams underneath.

- **Manager prompt prefers proactive swarming.** Spawn when it would save
  time or improve quality, without waiting for the human to ask — Codex
  Ultra, not explicit-request-only. A one-worker wait is not a win (an
  extra hop, not a swarm). Solo remains the path for a greeting or a
  one-step lookup. Parallel workers still need distinct roles (one worker
  per role). An open `/goal` repeats that prior.

- **Auto-compact uses eino's summarizer.** The coding-agent default prompt
  is replaced via `UserInstruction`. Worker ids are re-injected from
  `spawned`/`finished` events after the fold, not kept inside compactable
  messages. The in-flight ReAct tail still stays in ADK state.
  `autocompact_invariants_test.go` fails the build if those come back.

- **`zwai tui --goal` starts immediately.** The objective is the first
  user message when `--task` is omitted. Requiring a second flag just
  to kick the first turn was a footgun. `--task` (or leftover words)
  still wins as the first line, and is still the one-shot exit path.
  After `complete_goal` / `block_goal`, an interactive `--goal` session
  returns the composer.

- **`frontend/dist` is a build artefact.** It is gitignored. A clone
  needs Node once (`go run ./cmd/zwai desktop` / `web` rebuilds when
  the sources changed; `make frontend` is `go generate ./frontend`).
  `go:embed` still compiles because `dist/.gitkeep` stays in
  the tree; without `index.html` a binary with no checkout serves the
  API only.

- **Project folders open and close as a directory.** An expanded
  project shows an open-folder glyph; a collapsed one shows a closed
  folder. The same icon column holds a running conversation's
  progress, so the dot lines up with the directory rather than
  trailing the title. Drag-to-reorder still works from the title
  (past 8px); the grip glyph is gone so it does not crowd the row.

- **Sidebar rows are shorter.** Conversation and folder rows are a
  fixed `h-7` with compact menus, instead of padding around a 28px
  button. Nested topics stack closer, the way the list is meant to be
  scanned.

- **Open conversation is the row, not the folder.** A project folder
  no longer paints as selected when one of its topics is open. The
  current topic keeps the accent, so it does not look like the
  directory is the thing you selected.

- **Pinned, Projects and Recents fold from the section header.** Same
  disclosure as a project folder (chevron after the name). The fold is
  remembered in `localStorage` so a reload is not a reset. **New project**
  stays on the Projects row and does not toggle the section.

- **`spawn_agent` is one worker per role.** A later `spawn_agent` with the
  same role does not mint a twin — including when the manager keeps going
  and nobody hit Stop. If that worker is still running, the new task is
  queued for its next turn; if it already finished, it continues in place
  under the same `agent_id`. `fork_context` only applies on the first worker
  for that role. `resume_agent(agent_id, …)` still targets a specific leftover
  sibling. The roster shows the id next to the role.

- **Composer typing no longer stalls during a live `/goal`.** Folded
  session turns stayed in the React tree, so every token re-created
  every past answer. A `usage` pulse (one per model call) re-rendered
  the controlled textarea and `height: auto` on IME preedit jumped the
  candidate window. Folded work stays unmounted; the ring reads usage
  in a child; the box does not measure itself while composing.

- **Closing a `/goal` mid-slice no longer asks to extend.** `complete_goal`
  or `block_goal` during a ReAct slice used to fall through to the non-goal
  confirm card (`max_iterations`) and stall the turn. The slice now ends
  cleanly; auto-continue stays off.

- **A `/goal` ReAct slice keeps tool results.** eino's iteration cap is a
  ChatModel preprocessor failure, so the history snapshot used to drop the
  last round's tool results and the next slice re-issued the same calls
  (workers never finished; the turn sat on Working). The transcript now
  records each result as it lands, `SetHistory` keeps wrap-appended
  results that the capped next step would wipe, and the engine stitches
  manager `tool_result` events into the next slice — inserting a missing
  result or refreshing a stale one when a later wait reused the same
  call id.

- **A short session-memory extract no longer refuses its briefing.** The
  rolling briefing compared length against an already-short extract, so
  a restatement of the last request (including `--mock`) stored nothing
  and auto-compact had no briefing to fold. Transcript-dump rejection
  still applies; length/tail checks stay on `/compact` of a long
  transcript.

- **A session-memory force refresh no longer re-summarizes its own trace event.**
  The `session_memory` row is recorded after the through-seq stamp. Treating
  it as new work made every `/goal` cut and auto-compact spend a second
  summarizer call on the briefing it just wrote.

- **`zwai tui` no longer swallows the live answer.** Finished text
  stayed folded to the first line, and a full pane cropped the bottom
  (where tokens arrive). Answers stay readable; the pane follows the
  live edge; a folded thought previews the last line they were watching.

- **Manager no longer treats a one-worker wait as a swarm.** Spawning a
  single sub-agent and then idling is an extra hop, not a time or quality
  win. The prompt now says so; a one-step lookup stays on the manager.

- **`zwai tui` uses the app manager prompt and workspace tools.** The
  typed task is the user message. The manager used to get only the five
  swarm tools and a system prompt that was the task itself, so it spawned
  a worker for a one-step lookup it could have run.

- **Opening Settings no longer stalls on a long conversation.** The sheet is
  not a modal Dialog (`hideOthers` walked every transcript node) and the
  conversation stays mounted without re-rendering on the click. `GET /api/settings`
  was never the wait.

- **A crashed `/goal` turn is blocked, not still Pursuing.** A `NodeRunError`
  (or any other failed turn) used to leave the banner on 进行中 and, when
  the crash was mis-read as a session yield, kick another auto-continue
  into the same failure. The objective is now `goal_blocked`, auto-continue
  stops, and the composer goes idle so the human can resume.

- **Pasting an image with a caption no longer crashes ChatModel.** OpenAI
  refuses to marshal `Content` and `MultiContent` on the same message.
  A vision send keeps the caption only in `UserInputMultiContent`, and the
  OpenAI client drops a leftover dual-set `Content` so a later concat cannot
  revive `[NodeRunError] can't use both Content and MultiContent`.

- **Collapsed `/goal` session rows stay one line.** Duration does not wrap
  (CJK used to split 「工作了」 around the chevron). The preview truncates
  with an ellipsis. The user bubble stays outside the fold; a session that
  just finished collapses itself.

- **TUI CJK IME no longer types at the front of the prompt.** bubbletea v1
  homes the hardware cursor to column 0 of the last line after each frame;
  IME preedit follows that cursor. The idle composer now re-parks the real
  cursor at the insert point and does not blink-repaint, so composition
  stays after the committed text.

- **A killed in-flight tool no longer keeps spinning after resume.** Force-quit
  still continues the leftover turn, but a `tool_call` that never got a
  result is closed first (`tool_result` with `err`) so the previous `exec`
  does not look live. Leftover sub-agents stay running; they are restarted
  under the same ids.

- **`send_message` hands a missed sibling to the manager.** An unknown or
  finished target no longer kills the worker (`NodeRunError`), and a worker
  that misses does not get a roster to retry against. The host is notified
  with the text (`notified: manager`); `send_message(manager, …)` is the
  same path on purpose. The worker finishes `done`; `wait_agents` reports it.

- **Working clock no longer freezes at 1s on a standing-objective auto-continue.**
  `done` cleared `started_at`; `goal_continued` / `goal_resumed` only set
  `running`, so the title-bar badge clamped a missing clock to 1s for the
  whole next turn. The banner's Pursuing timer was already right; this one
  now starts from the continue event.

- **Rewind does not hit a locked database.** SQLite is one connection
  for the process, so truncating a conversation while a turn is still
  flushing events no longer returns `SQLITE_BUSY`.

- **An unread /goal session wrap-up does not start a human turn.** The
  wrap steer is for the in-flight manager. If the time cap lands first,
  leftover wrap text used to become a new `user_message` and reset the
  auto-continue cap, so a short session never settled.

- **Compression no longer dies at 60 seconds.** Auto-compact and `/compact`
  wrapped the briefing Generate in a hardcoded minute, shorter than the
  provider idle timeout (default 5 minutes). A slow endpoint failed with
  `context deadline exceeded` while the UI still said compressing. Compact
  now streams and uses the provider idle timeout instead.

### Added

- **Auto-compact at a token budget.** When a manager call would exceed
  `swarm.auto_compact_tokens` (Settings → Swarm, default 80 000), older
  replay is folded into a briefing before the next Generate. The transcript
  is unchanged; the UI shows compressing, then the token counts. `/compact`
  still works by hand. The summarizer is eino's middleware with the
  task-agnostic compact prompt; Finalize keeps the in-flight ReAct tail
  and rehydrates worker ids from `spawned`/`finished` events. `TestCompactEffectComparedWithEinoDefault`
  is the keep-or-delete scorecard (structure, not briefing prose).

- **Font, size and conversation width.** Settings → General: system / serif /
  mono, small / medium / large, and whether the transcript fills the space
  between the sidebars or stays the current reading column. Preference is
  `ui.font` / `ui.font_size` / `ui.content_width` in `config.yaml` so a
  desktop window on a random port still remembers it.

- **Sub-agent system prompt.** Opening a worker in the Agents tab shows the
  instruction it was started with (host snapshot plus the task). The
  `spawned` event stores that prompt in `text`, so a reload, the Trace
  Full log, and `zwai trace` still have it. `Role` is still the role;
  hosts that printed `Text` as the name should switch. Conversations
  recorded before this only stored the role name and hide the control.

- **Read results follow the file suffix.** Opening a `read` paints the
  body with the same syntax tokens as `exec` — keywords, strings, comments,
  names — chosen from the path (`*.go`, `*.ts`, `*.py`, …). Markdown still
  renders as prose. An unknown suffix stays plain numbered lines; the
  highlighter never guesses a language from the contents.

- **Chinese / English chrome.** Settings → General, the title-bar **中 / EN**
  control, or ⌘K. Preference is `ui.locale` (`system` / `en` / `zh`) so a
  desktop window on a random port still remembers it. Agents keep answering
  in the language you are using.

- **Deletes ask first.** Conversations, projects, providers, workspace
  files, skills, and queued messages open a confirm. Cancel leaves them.
  Unsent composer chips (a file or quote not yet sent) still drop on
  the first click — those are not stored yet.

- **Copy and edit under a sent message.** Each user bubble grows a Codex-style
  row: the send time, copy, and a pencil that turns that bubble into an
  in-place editor. Send keeps that bubble, clears everything below it
  (`from_event_seq`), and starts again at that position — not a composer
  prefill, not a new turn on top. An image-only send has nothing to copy, so
  copy is hidden.

- **Conversation list is resizable.** Drag the right border, or focus the
  separator and use the arrow keys. The title bar's leading cluster tracks
  the same width so the conversation title still starts with the transcript.
  The width is remembered in the browser (or webview) the same way hide/show
  is.

- **Drag to reorder the sidebar.** Conversations and projects can be dragged
  by the title or the grip; a click still opens. The drop is persisted
  (`PUT /api/threads/reorder`, `PUT /api/projects/reorder`). A new conversation
  still lands on top.

- **Expanded exec shows the full command.** Collapsed tool rows stay one
  truncated line. Opening an `exec` wraps the whole invocation (heredocs
  included) and paints it with shell highlighting — keywords, strings, flags,
  variables — the way Codex does. Stdout stays below it.

- **Desktop Dock icon.** `zwai desktop` embeds the app mark, rounds it to a
  macOS squircle on Apple's 824/1024 grid, and hands it to Wails as
  `application.Options.Icon`. A `go run` binary has no `.app` bundle, so
  without that mask and inset the Dock would show a square, a full-bleed
  tile larger than neighbouring apps, or the generic Unix-exec glyph.

- **Token usage meter.** The composer grows a Cursor-style ring: last manager
  prompt versus the selected model's window. Hover shows the percentage, a
  compact `used / limit` count, and this-turn billed in/out/cached/thinking. The
  Trace tab repeats the snapshot under the turn summary; `zwai trace` prints `90/12 tok cache 20` on
  each model call. Numbers come from the endpoint's usage block and live on
  `llm_calls`. A live `usage` SSE pulse (`seq = 0`) is not stored — reload
  rebuilds from the table. The window is `model_context[name]`, else
  `context_window`, else unknown. Unknown no longer leaves an empty ring: the
  arc still grows on a saturating curve scaled by the compact character budget
  (a visual half-life, not a fake token %), and the label stays a count until
  Settings or Discover fills a real window. Discover copies nested vendor keys
  (`top_provider.context_length`, `meta.n_ctx`, …) when present. `--mock`
  simulates a 128k window and rune-count usage so the ring still moves offline.

- **Slash commands `/goal` and `/compact`.** Typing `/` at the start of the
  composer lists built-in commands the same way Cursor and Codex do. **goal**
  stores a standing objective (`PATCH` `goal`, `goal` event) and the runtime
  keeps starting turns until the manager calls `complete_goal`, calls
  `block_goal` (stuck: the same obstacle has already been retried), the human
  clears it, or `swarm.goal_max_auto_turns` consecutive auto-turns elapse
  (`goal_complete` / `goal_blocked` / `goal_continued` / `goal_capped`). The
  banner shows the state, elapsed time, a **Start** control to resume, inline
  edit (`PATCH` `goal_edit`, `goal_edited` — a live turn is steered so this
  turn sees the new text), and clear. Follow-ups and unread
  steers still take the next turn first. **compact** folds older replay into a
  briefing (`POST /api/threads/:id/compact`, `compacted` event) without
  rewriting the transcript, on an optional pinned summarizer
  (`swarm.compact_provider` / `swarm.compact_model`). The `/compact` hint stays
  hidden on an empty chat. Settings expose the compact budget, keep-tail, and
  the goal auto-continue cap. `zwai tui --goal` is the same pursuit on a
  one-shot terminal run (`complete_goal` or `block_goal` both stop it).

- **Files panel is a collapsible tree.** Directories expand and collapse,
  a **Filter files** box sits at the top, and glyphs tint by kind instead of
  dumping every path as a flat indented list. A workspace that is a repository
  starts collapsed at the root; a conversation whose listing is a single nested
  folder still opens that folder so the files are visible. Arrow keys move,
  expand and collapse. The HTTP listing is still a flat walk — the tree is
  client-side. The walk is breadth-first so a fat directory cannot hide later
  siblings, and it skips `node_modules` and `vendor`, the same way it already
  skipped dot-directories, so a JavaScript or Go repository does not spend the
  2000-entry cap on a dependency tree.

- **Find in the conversation (`⌘F`).** The webview's own find bar searches the
  chrome. Ours searches the open transcript: a Codex-style overlay in the
  top-right, live match count, previous/next, and a highlight on the current
  hit. Nearby matches are highlighted; a live count of thousands does not
  allocate a Range per hit. Collapsed thoughts and tool payloads that hold a
  two-or-more-character query open the first matching row so the highlight has
  a node to paint. `Esc` closes the bar before it would stop a
  running turn. `⌘G` / `F3` step while it is open.

- **Follow-up queue vs Steer.** Enter while a turn is running queues a message
  for after this turn finishes (`followups` table, `GET/POST/DELETE/PATCH
  /api/threads/:id/followups`). Click a waiting row to edit it; submitting
  that edit keeps the id and puts it at the back of the FIFO. **Steer** on
  that row, or ⌘Enter on a new draft, injects into the current turn at the
  next model boundary without killing an in-flight tool
  (`POST …/followups/:fid/steer`). Stop and errors leave the queue in place;
  a late unread steer still takes the next turn ahead of it. Refresh does
  not lose waiting text.

- **Host environment in the system prompt.** Every turn injects the live OS,
  architecture, kernel, shell, date, timezone, user and home into the manager
  prompt, and the same snapshot is prepended to every sub-agent's instruction
  (`Registry.WorkerPreamble`). Without it, models emit GNU-only flags on BSD
  userland and dates from their training cutoff.

- **Paste a screenshot into the composer.** Cmd/Ctrl+V lands a thumbnail you can
  drop before sending. The pixels go to the model as visual input
  (`UserInputMultiContent`), stored under `$ZWAI_HOME/inputs/<thread>/`, not in
  the workspace. `POST /turns` and `POST /steer` accept `images: [{name,mime,data}]`;
  the transcript fetches thumbs from `GET /api/threads/:id/input-images/:image_id`.
  Paperclip uploads stay workspace files.

- **Drop files onto the composer.** Hovering the box with files arms a dashed
  overlay; dropping splits the payload the same way as paste vs paperclip —
  images become vision thumbs, other files become workspace chips you can
  remove before send. Folders are ignored. Chips spin while the workspace
  upload runs.

- **Unfinished turns resume after a crash or quit.** A turn left `running` by a
  killed process, a power loss, or closing the app is continued on the next
  start — same turn id, a `resumed` event on the timeline. Sub-agents that were
  still running are restarted under the same ids so the manager can wait for
  them instead of spawning replacements. Follow-ups waiting in the queue stay
  there and run after that leftover turn finishes. Unread steering is kept even
  if a tool call was in flight. A leftover tool-round confirm is dismissed
  because the turn is running again. A user **Stop** stays `cancelled`.
  `ResumeOrphanedTurns` at startup; shutdown no longer bulk-cancels leftovers.

- **Quote selected text into the next message.** Select a passage in the
  transcript (or a sub-agent's log) and **Add to chat**. The snippet lands as an
  annotation on the composer — hover to read, edit or drop it — and is prefixed
  onto the send as `Selected text:` so the model sees it without the box filling
  up. Switching conversation clears the annotations.

- **Jump to a previous message.** Two or more of your own turns grow a compact
  tick cluster in the middle of the transcript's left edge — not a full-height
  scrollbar. Hover it for a list of those messages; click (or the arrow keys) to
  scroll there. Auto-follow unpins in the same click so a live stream cannot
  yank you back to the bottom. New tokens while you are reading light a
  jump-to-latest control; click it to return to the live edge and follow again.
  Steering is not a jump target — it is a nudge inside a turn.

- **Provider catalogs, composer model switch.** Settings is provider config:
  one URL, one default, a discovered catalog. The composer picker groups names
  by provider, searches, **Refresh models** rediscovers every catalog without
  rebooting the open conversation, and **Edit providers** jumps to Settings.
  No provider row per model. `POST /api/models/discover`, `catalog` on each
  provider, `model` on each conversation. `GET /api/models` is one row per
  selectable name.

- **Automatic conversation titles.** A new conversation still shows the first
  message as a placeholder so the sidebar is readable at once. After the first
  finished turn, a short name replaces that quote — same language as the
  request, not the request itself. A title the user typed is never overwritten,
  and an interrupted turn keeps the placeholder. Off in Settings → Swarm
  (`swarm.auto_title`). The namer is recorded under the turn as a `title`
  event (`agent_id: title-namer`),   so `zwai trace` still shows the call; the
  transcript does not. Empty `title_provider` / `title_model` follow the
  conversation's model; pin a cheaper name in Settings → Models when an
  endpoint lists more than one.

- **New conversation from a project row.** Hover a project in the sidebar and a
  new-conversation control appears on the row, next to the existing menu. It
  selects that project and starts the conversation in it, so you do not have to
  click the project first and then the top of the list.

- **Projects, with a memory.** Conversations can be grouped into a project that
  gives them one working directory, one instruction added to every manager
  prompt, and a memory they share. With memory on, each finished turn is read
  back by a reviewer agent that keeps what is worth carrying forward: short
  notes in `MEMORY.md` under a character budget, and reusable procedures as
  skills in `skills/<name>/SKILL.md` (the
  [agentskills.io](https://agentskills.io) layout). Later conversations in the
  project start with the notes in their prompt and an index of the skills, and
  open one with `skill_view` when they need it; the manager can also write to
  memory itself with `memory` and `skill_manage`. Sub-agents cannot — a worker
  would be recording work the manager had not accepted yet.

  Everything about it is visible and correctable: a **Memory** tab shows the
  notes (editable), the skills (readable and deletable) and a **Review now**
  button; the review lands under the turn's own id as a `memory_review` event,
  so `zwai trace <id>` still tells the whole story, reviewer model calls
  included. The files live in the data directory under
  `projects/<id>/memory/`, never in the working directory: a project pointed at
  a repository leaves nothing in it. New endpoints under `/api/projects`,
  `project_id` on conversations, `?project=` on the list, and
  `POST /api/threads/:id/review`; new config section `memory` (`enabled`,
  `auto_review`, `char_limit`, `review_max_iterations`, `skills_index_max`,
  `notifications`), editable in Settings → Memory.

  A write that landed is named in the transcript (`Memory updated: 1 note
  stored`), not only in a panel the user may not have open; `verbose` adds a
  preview of the text, `off` keeps the review and hides the line. The Memory
  tab badges when something was stored while it was not the one on screen. A
  save against notes a review changed in between is refused (`409 conflict`)
  with what is stored now, so the editor can keep yours or take the new ones
  rather than the last writer silently winning. The sidebar lists each
  project's skills under its name (`GET /api/projects` carries the index);
  clicking one opens that skill in the Memory tab. Past eight names the row
  points at the tab for the rest.

- **Tool-round cap asks before stopping.** `swarm.manager_max_iterations`
  (default 200, same as `max_turns`) is the manager's ReAct budget. Hitting it
  no longer fails the turn with eino's `exceeds max iterations`; the transcript
  asks whether to add another slice of that size (`POST /api/threads/:id/continue`,
  events `max_iterations` / `max_iterations_continued`). Declining keeps the
  partial answer and records `cancelled`. Existing config files keep their saved
  value; raise it in Settings if an older install still has 32.

- **Live status lines move.** While a turn is running, the heartbeat, a pending
  tool's arguments, a `wait_agents` roll-up and a sub-agent's activity sweep
  (and scroll if they do not fit) instead of sitting truncated and looking
  stuck. Hover pauses a scrolling line so it can be read. `prefers-reduced-motion`
  turns the animation off.

- **`resume_agent`.** A finished worker's conversation is archived (independent of
  `Stats()` pruning the live handle) so the manager can continue that **same**
  worker instead of spawning a twin with the same role. `fork_context` still
  copies the **manager** conversation; continuing a worker is `resume_agent` and
  keeps the original `agent_id`. `send_message` remains running-only; leftover
  steering that never reached a model call shows up on `wait_agents` as
  `undelivered`. The inbox seed for fork/resume is applied before the worker
  goroutine starts, so the first model call cannot miss it.
- **Stream coalescing.** Streamed tokens are held for
  `swarm.delta_coalesce_ms` (default 50) and sent as the latest snapshot, so a
  50-token-per-second model costs the UI one redraw, not fifty. The front end
  also folds a burst of deltas into one animation frame, memoises completed
  markdown, and keeps the composer, clock and panel width out of the
  conversation's render path — typing and a ticking timer no longer re-parse
  the whole transcript.
- **A pulse while the turn runs.** A swarm whose agents are all inside a slow
  tool call streams nothing, and a busy run then looks exactly like a stuck one.
  Every `swarm.progress_interval_seconds` (default 5, editable in Settings → Swarm)
  a running turn now emits a `progress` event carrying the turn's age and each
  sub-agent's status and age. The transcript shows a "Working for 1m 12s ·
  2 sub-agents running" line that ticks between pulses, and the roll-up under a
  pending `wait_agents` ages each row. Pulses are broadcast and never stored:
  they restate events the turn already recorded, so a trace loses nothing and a
  replay does not wade through hundreds of rows.
- **Per-conversation thinking level.** The composer now carries a thinking-level
  menu (Default / Low / Medium / High) next to the model picker, so a
  conversation can be told to reason harder or lighter without touching
  settings. The choice is stored on the conversation and applied from the next
  turn as the model's `reasoning_effort`; the empty default sends nothing, so a
  non-reasoning endpoint is never handed a field it rejects. The level rides the
  one-id troubleshooting path — recorded on the turn, shown in `zwai trace` and
  the Trace tab — and the levels the UI offers arrive in `GET /api/meta` as
  `reasoning_levels` rather than being hardcoded in the front end.
- **The zwai app.** A single Go binary that serves a React + shadcn/ui front end
  and runs a swarm of agents per conversation, with a three-pane Codex-style
  layout: conversation list, transcript, and an Agents / Files / Trace panel.
  Launch it with `go run ./cmd/zwai desktop` or `zwai web`.
- **`cmd/zwai` subcommands**: `desktop` (Wails 3 native window, the default),
  `web`, `tui`, `trace`, `config`, `version`, `help`. Flags may follow positional
  arguments; misuse exits `2` and failure exits `1`.
- **One-id troubleshooting.** `zwai trace <turn-id|conversation-id>` prints a
  turn's event timeline and every model call with its size and duration;
  `--full` keeps text untruncated. The same data is at `GET /api/trace/:turn`.
  The UI Trace tab shows status, error and billed tokens; **Full log** is the
  on-screen timeline, folded by default.
- **`internal/config`** — one YAML file under the data directory covering server,
  models, swarm limits, tools and logging, saved atomically, editable from
  Settings, seeded from `OPENAI_*` on first run only.
- **`internal/store`** — gorm + pure-Go SQLite for conversations, transcripts,
  turns, the event timeline, model-call telemetry and attachments, with gap-free
  per-conversation sequence numbers.
- **`internal/provider`** — a model pool over any OpenAI-compatible endpoint,
  per-call telemetry, and a scripted offline provider (`--mock`) that runs a
  complete swarm turn without a network or an API key.
- **`internal/tools`** — the [eino-tools](https://github.com/LubyRuffy/eino-tools)
  toolset (`read`, `write`, `edit`, `ls`, `tree`, `glob`, `grep`, `exec`,
  `web_search`, `web_fetch`, plus opt-in `python_runner` and `screenshot`),
  anchored per conversation workspace, with a proxy setting for the network tools.
- **`internal/engine`** — one runtime per conversation: turns, steering,
  interrupt, workspace management, automatic titles, end-of-turn sub-agent
  cleanup, and a sequenced event bus that persists completed events and
  broadcasts streamed deltas.
- **`internal/server`** — gin REST + SSE, multipart upload, download with
  traversal rejection, workspace listing, desktop-only reveal, and the embedded
  SPA with fallback. Documented in [docs/API.md](docs/API.md).
- **Event stream that survives a refresh.** `GET /api/threads/:id/events` replays
  from `Last-Event-ID` (or `?since=`) then goes live; a slow client is caught up
  from the database instead of losing events.
- **Steering.** Typing while a turn runs injects guidance at the next turn
  boundary. Steering that arrives after the manager's last model call becomes a
  follow-up turn instead of disappearing.
- **Per-conversation workspaces** at `workspaces/<thread-id>/`, with uploads in
  `uploads/`, provenance in the Files panel, download, delete, and "Show in
  Finder" in the desktop shell.
- **Swarm library**: `RunWith`/`RunConfig`/`RunResult` for multi-turn use with a
  transcript to persist, `Registry.SteerManager`, `Registry.TakePendingSteers`,
  and `Notification.ToolCallID` for pairing parallel tool calls with their
  results.
- **Escape stops the running turn**, when no dialog or palette is open. Existing
  shortcuts: `⌘K` palette, `⌘N` new conversation, `⌘B` conversation list, `⌘\` panel, `⌘,` settings.
- **Tests**: Go unit and HTTP tests with `-race` across every package, vitest for
  the stream-to-blocks reducer, and Playwright end-to-end specs driving a real
  server on the offline provider. See [docs/TESTING.md](docs/TESTING.md).
- **Documentation**: rewritten [README](README.md), plus
  [ARCHITECTURE](ARCHITECTURE.md), [AGENTS](AGENTS.md), and `docs/` for API, CLI,
  CONFIG, DATA_MODEL, TESTING and the swarm LIBRARY.
- **Makefile** with `run`, `web`, `mock`, `build`, `frontend`, `dev`, `test`,
  `e2e`, `check`.

### Changed

- **Settings lists a context window per model, not per endpoint.** One number
  for a provider that serves eleven names would pin them all to the same
  limit. Each catalog name has its own field (`model_context`); the old box
  is only a fallback for names that still have none.

- **Sidebar is Pinned / Projects / Recents.** Project topics nest under
  collapsible folders. Conversations outside a project sit in Recents.
  **New conversation** lands there; a project's own control starts one in
  that folder. Pin a project topic to the top (`PATCH pinned`). Skills
  moved into the project ⋯ menu (**View skills**) so the folder stays a
  directory.

- **Trace tab is a summary, not a syslog.** Status, error, duration, and billed
  tokens sit up top with the turn id. The event dump is behind **Full log** —
  an 800-call turn no longer paints `spawn_agent` JSON in the sidebar.
  `zwai trace <id>` is still the full replay.

- **Settings writes as you go.** Toggles, fields, Discover, and provider
  rows persist after a short debounce — the same as Codex/Cursor. **Back to
  app** flushes the last keystroke. There is no Save/Cancel pair, and a
  failed write keeps the sheet open with the error.

- **Provider request timeout is idle, not total.** `timeout_seconds` used to
  be `http.Client.Timeout`, which includes reading the streamed body. A
  thinking model still emitting tokens died mid-thought with `failed to
  receive stream chunk: context deadline exceeded (Client.Timeout …)`. The
  setting is now how long to wait for the next byte (headers or a chunk). A
  live stream can outlast it; a silent endpoint still dies. The transcript
  names Settings and thinking instead of dumping eino's `NodeRunError`
  graph path.

- **Settings → Models lists providers collapsed.** Each endpoint is a row
  (name, default model, default badge). Open one to edit URL, key, and
  timeout. **Add a provider** sits under the list and opens the new row.
  A settings search that matches a field opens the matching rows.

- **Settings is a full-page sheet.** Left rail with search and sections,
  each control on the right of its row — the same layout as a desktop
  settings window, not a stacked form in a modal.

- **Sidebar sorts by last update, not creation.** Projects float when a
  conversation in them is used. Conversations already used `last_active_at`;
  a drag now pins `sort_rank` so that order survives a later turn.

- **Memory notes: Save is gone until you edit.** The Memory tab no longer
  parks a disabled **Save notes** under the box. The control (and Revert)
  appears when the draft differs from what is stored, and leaves after a
  successful save or a revert back to the saved text.

- **Title bar is one line.** A conversation in a project shows `project · title`
  on the window chrome instead of stacking the project name under the title.
  The model name is only on the composer — repeating it on the right of the
  bar ate the same row.

- **Quit no longer records leftover turns as a user Stop.** Closing the window
  or `Ctrl-C` abandons in-memory runs and leaves them `running` so the next
  start continues them.

- **Thinking stays a 10-line window.** A live thought no longer grows without
  bound and push the answer off the screen: the box caps at ten lines, follows
  new tokens, and fades at the top once earlier lines have scrolled away. The
  **Thinking** label sweeps like the other live status lines. After it finishes
  it still collapses to **Thought**.

- **Answers render as markdown while they stream.** A heading no longer sits as
  `## …` until the turn finishes; incomplete `**` / `` ` `` / `~~` are closed
  for the live view so a half-typed marker does not flash as punctuation.
  Finished answers are still memoised and parsed once.

- **macOS desktop title bar is one full-width strip.** The sidebar toggle
  sits next to the traffic lights (Codex/Cursor), not in a padded chrome row
  inside the conversation list. Native lights are centred in the 48px header
  and the front end pads to the zoom button's measured right edge, so a Tahoe
  geometry shift cannot leave the toggle sitting under the yellow blob.

- **The composer sits on the transcript.** The input is a floating card at the
  bottom of the conversation, with a fade instead of a full-width hairline, so
  the last lines go under the box the way they do in Codex. The transcript pads
  by the card's height (`--composer-pad`) so follow and a jump still leave the
  last message readable.

- **Default swarm tool-round caps are 200**, not 32 (manager) / 24 (sub-agent).
  Existing `config.yaml` files keep whatever they already saved; new installs
  and repaired zeros get 200. Hitting the manager cap now asks before stopping
  (see Added).

- **Deleting a conversation no longer deletes the directory it was working in,
  unless zwai made that directory.** With projects, a conversation's workspace
  can be the user's own repository, and `DeleteThread` removed it
  unconditionally. Deleting a project removes its conversations, its memory and
  the workspace zwai created for it — never a `workdir` the user chose.
- **The Files panel skips dot-directories.** A project pointed at a repository
  would otherwise spend its whole 2000-entry listing on `.git`.
- **`engine.CreateThread` takes a project id** (`CreateThread(title,
  providerID, projectID)`), and `store.ListThreads` takes one to filter by
  (`ListThreads(includeArchived, projectID)`). Empty behaves exactly as before.
- **Tool rows show what happened, not the JSON.** `exec` is the command and its
  stdout (or a red error when `exit_code` is not 0); `web_search` is the query
  and the hit list. Other built-in tools follow the same rule: the summary is
  the path / pattern / URL, the body is the parsed result. The TUI uses the
  same summaries instead of dumping `name({json})`.
- **`resume_agent` keeps the same `agent_id`.** It used to mint a twin worker
  with the same role, so a failed sub-agent showed up twice in the roster. It
  now continues that worker in place; a second `spawned` event for the same id
  is a continuation, not another "Started" row.
- **`NotifyToolResult` keeps newlines.** It used to collapse `\n` to spaces and
  cut to 400 runes, which made a file body unreadable in any UI. The text is now
  the tool's stdout, clipped at 64k runes so a huge `exec` cannot fill the event
  log. The model-facing transcript was already verbatim.
- **`wait_agents` returns on the first finish, not the whole batch.** It used to
  block until every listed sub-agent was done (or the timeout ran out), so a
  running swarm looked frozen with no progress until the very end. It now returns
  the moment the next sub-agent reaches a final status and reports every agent's
  state (`running`/`done`/`failed`), the finished ones' results, and the running
  ones' latest activity, plus `timed_out`. The manager is told to narrate what
  came back before waiting again — the periodic feedback Codex gives. This
  changes the tool's result shape from a flat array to `{agents, timed_out}`.
- **The data directory is `~/.zwai-swarm`** (`ZWAI_HOME` overrides, `--data-dir`
  overrides that). `~/.zwai` belongs to a different project and is left alone.
- **The desktop window loads a local HTTP URL** rather than a `wails://` asset
  protocol, so uploads, downloads and SSE have exactly one implementation shared
  with the browser.
- **No model endpoint or model name is compiled in.** `cmd/zwai` used to hardcode
  both; they now come from the config file.
- **README** is now the app's documentation; the library reference moved to
  [docs/LIBRARY.md](docs/LIBRARY.md).
- The demo `internal/webui` (Chrome `--app`, one global registry, hardcoded
  colours, no persistence) was removed in favour of `frontend/` +
  `internal/server`. The UI is embedded from `frontend/dist` at build time.
- A 25 MB `swarm-real` binary was removed from the repository and a `.gitignore`
  added.

### Fixed

- **Force-quit no longer drops in-flight sub-agents.** Restarting the app
  while a turn is still working used to continue only the manager. Workers
  that had `spawned` without `finished` start again under the same
  `agent_id`; already-finished ones stay resolvable for `wait_agents` /
  `resume_agent`. A quit does not record end-of-turn `cleanup` or a
  cancelled `finished` for those workers.

- **Desktop Dock icon was larger than a real `.app`.** `setApplicationIconImage`
  does not apply Apple's 824/1024 content grid, so a full-bleed PNG filled
  the tile. The mark is now inset to that grid before rounding.

- **Thought fade no longer covers the jump rail, and the active tick
  follows the turn you are actually on.** A live thought's top wash used
  `z-10` in the same stacking context as the rail, so a pinned thought
  painted over the ticks. The fade is isolated now. Sitting at the bottom
  of a long transcript (composer padding) also kept the first tick lit
  because the latest user row never crossed the top probe; the latest turn
  wins when the scroller is at the bottom.

- **Memory writes that do not fit said “replace”, so the model replaced
  again.** A full store returned *this write of N would not fit. Consolidate
  with replace…* without saying the replacement had to be *shorter*, and a
  replace/remove miss did not list the notes. The manager then retried
  `memory replace` with a longer status note until it guessed it should
  merge. The result now carries `over_by` (and the matched note, for
  replace), says not to retry the same text, a miss lists `current_entries`,
  and a store already at 80% is told in the prompt that a growing write will
  be refused. The collapsed tool row shows the refusal, not just the note
  that did not land.

- **Idle unranked conversations no longer sit above ones that just ran.**
  `sort_rank` `0` meant "never dragged", and `ORDER BY sort_rank ASC` treated
  that as "always first". After a drag inside a project, every global
  conversation floated above the work that was still going. Unranked rows
  now interleave by last activity; a new conversation still lands on top.

- **Dragging the conversation list stuttered.** Every pointer frame
  re-rendered the whole sidebar and wrote `localStorage`. Live moves now
  only paint `--zwai-sidebar-width`; storage waits for pointer up.

- **Sidebar needed two clicks to switch conversations.** A `draggable` row
  made Chrome/WKWebView start an HTML5 drag on a trackpad twitch and swallow
  the click. Reorder now waits 8px of pointer movement (the Codex pattern);
  a click still opens, and you can drag from the title.

- **Composer files were not bound to the message.** Uploads landed in
  `uploads/` and the turn was just the caption, so a leftover archive in the
  same folder could be treated as "the" file. A send now names this request's
  paths on the user message (`files` on `POST /turns` / `POST /steer`), binds
  `attachments.turn_id`, and the manager prompt says to read those first.
  File-only send starts a turn; a failed upload keeps the chip.

- **Interrupted tools stopped spinning.** A Stop kills in-flight `exec` (and
  any other tool) without a `tool_result`. The transcript still treated those
  rows as pending, so the spinner kept turning next to the interrupted banner.
  The reducer now closes leftover pending tools when the turn ends or the
  agent finishes.

- **UI**: full-page Settings sat under the macOS traffic lights, so **Back to
  app** was unreadable and unclickable. Desktop macOS now keeps an empty
  `h-12` drag strip (the same height as the hidden title bar) and puts the
  back control on the row below, the way Codex does. A browser tab still
  starts at the top of the sheet.

- **Context meter ring stayed empty on a real endpoint.** No discovered
  `context_window` meant fill was hardcoded to 0, so 54K tokens still looked
  like an unused circle. The arc now grows on a saturating curve until Settings
  or Discover fills a real window; hover still refuses a fake percentage.
  Discover also reads nested vendor keys (`top_provider.context_length`,
  `meta.n_ctx`) instead of only top-level ones.

- **Find no longer freezes a live turn.** A one-character query used to expand
  every matching thought and tool dump, then build a CSS Highlight from every
  Range (`new Highlight(...thousands)`), then do that again on each streamed
  token. Count still covers the whole transcript; painting is a window around
  the current hit, collapsed rows stay closed for a one-character query, and
  stream re-paints wait until the tokens pause.

- **UI**: expanding a skill in the Memory tab covered the Files tree. Inactive
  tab panes stayed `display:flex` (Tailwind `.flex` beating `[hidden]`), so
  workspace names painted through the skill cards, and opening a body then
  sat on top of them. Inactive `[role=tabpanel]` is now `display:none
  !important`, and an opened skill's markdown stays inside its card.

- **Files listing matches the workspace root.** Depth-first walk spent the
  2000-entry cap inside a fat directory that sorts early (`build/`), so the
  panel could miss later siblings Finder still shows. The walk is now
  breadth-first: directories at a depth first, then files round-robin across
  parents.

- **External links no longer take over the window.** A markdown URL used to
  navigate the webview, so the desktop app became the destination site. Clicks
  now leave the app: the desktop shell opens the system browser
  (`POST /api/open`, `capabilities.open_url`), and `zwai web` opens a new tab.
  Same-origin downloads and fragment links are unchanged.

- **Force-quit no longer wipes the last turn from the model's context.** Manager
  answers were stored as events (so the transcript still showed them) but the
  `messages` table used for the next model call was only written when the turn
  ended. Killing the app mid-turn, then reopening, resumed with the original
  request and none of the work already on screen. Answers are now stored with
  each `agent_message`, and resume also reads any that only exist on the event
  log and writes them into `messages` so a second crash still has them.

- **Sidebar**: Projects sat 8px further in than Today. The project list wrapped
  itself in a second `px-2` on top of the scrollport's, so All conversations and
  every project row started further right than the day groups. Both sections
  now share that one gutter.

- **Switching conversations lands at the latest turn.** Opening another item in
  the list used to paint the top of the history: a freshly mounted overflow box
  fires `scroll` at 0, which unpinned follow with no unread, so Jump to latest
  never appeared either. The pin resets on the new id, that layout scroll is
  ignored, and the scroller sticks to the live edge before paint.

- **Scrolling up during a stream no longer yanks you back.** Auto-follow used to
  re-pin inside an 80px slack on every token, and the scroll listener never
  attached if the transcript first painted as a skeleton. Wheel-up now unpins
  immediately; new tokens stay put and light the jump-to-latest control.

- **A live thought can be collapsed.** Streaming used to force the block open
  (`open || streaming`), so clicking the chevron did nothing until the model
  finished. The click now wins; it still starts open and still collapses to
  **Thought** when it finishes if you never opened it.

- **UI**: Settings → Models clipped the bottom border of **Add an endpoint**
  (and any other outline at the end of Tools / Memory). The tab's
  `overflow-y-auto` did not replace the shared `overflow-hidden`, so the last
  pixel of the scrollport ate the 1px outline. Those tabs now scroll with
  `overflow-auto` and a sliver of padding under the last control.

- **Unread steering sat in the middle of the turn.** Guidance is queued for the
  next model call, but the bubble was appended where the user typed — above
  "Working for…" and in the middle of the tool list — so it read as already
  applied. Unread steers now pin under the working line until the manager
  starts another round.

- **Jump rail no longer stretches the pane.** Two user turns used to paint ticks
  at the top and bottom of the transcript, like a fake scrollbar. They now sit
  in a short cluster in the middle.

- **Memory**: `skill_view` treated a `SKILL.md` found in the workspace as a
  recorded project skill. Those are two stores — memory lives under
  `projects/<id>/memory/`, the workspace is just files — and the usual miss was
  a listing of the repository followed by `no skill named …`. The prompt and
  the refusal now say so, so the next move is `read`, not another guess. The
  transcript no longer prints that error twice.

- **Desktop**: launching aborted with `NSWindow geometry should only be
  modified on the main thread`. Wails delivers window events on a worker
  goroutine; aligning the traffic lights now hops back to the main thread
  before touching AppKit.
- **Desktop**: ⌘Q froze the window for five seconds, then Wails logged
  `Window #1 not found`. The live event stream is a request that never ends, so
  graceful HTTP shutdown waited out the whole grace period on the UI thread.
  Quitting now cancels that stream immediately; the window goes away at once.
  The leftover `Window #1 not found` lines (Wails draining native events after
  it already dropped the window) are swallowed, not printed as warnings.
- **UI**: the Memory tab clipped skills and the memory path at the bottom of
  the window. Notes ate the column and skill blurbs were CSS-truncated, so a
  long description looked cut off even after the pane could scroll. Skills now
  keep the leftover height and wrap their descriptions.
- **UI**: the Memory tab's sparkles control ("Review now") looked like it did
  nothing. The review runs in the background, and an outcome that kept nothing
  is silent in the transcript on purpose — a line after every turn would train
  people to ignore it. A click now shows progress on the panel, and the result,
  including when there was nothing to keep or no finished turn to read.
- **UI**: the Memory tab opened with a blank half-panel above the notes. The
  Agents pane is a flex column so a worker transcript can scroll; `display:flex`
  and the HTML `hidden` attribute have equal specificity in this Tailwind, so
  the empty Agents shell stayed in the layout. Inactive tab panels now force
  `display: none`.
- **UI**: dragging the side panel's border selected text in the transcript
  and the agent log. The drag now holds selection off until the pointer is up.
- **UI**: dragging a sub-agent's transcript used to paint through the back
  button. That chrome is no longer a sticky overlay on the scroller, and the
  panel resize strip stays above it.
- **Desktop**: double-clicking the title bar on macOS now zooms and restores
  the window, the way Finder and Safari do (and honouring System Settings if
  that action is set to minimise or to do nothing). Dragging already worked;
  Wails leaves the second click to the page, and the page was not sending it.
- **UI**: Enter while a CJK IME was confirming leftover Latin (keeping English
  as typed) sent the draft. WebKit fires `compositionend` before that Enter, so
  `isComposing` was already false. The composer now leaves that key to the IME;
  the next settled Enter sends.
- **Engine**: closing a turn used to mark it finished *before* recording `done`,
  so a reload that raced `FinishTurn` could replay a complete swarm missing its
  last row. The terminal event is now stored first.
- **UI**: an event kind the app renders but never subscribed to on the event
  stream was stored, visible in `zwai trace`, and invisible on screen until the
  page was reloaded — which is how the first memory reviews arrived. The
  subscribed kinds are now covered by a test.
- **UI**: expanding a `read` showed a mashed one-liner (`encoding=utf-8 path=… 1|# …`)
  because `NotifyToolResult` collapsed newlines and cut the body to 400 runes.
  Tool results now keep newlines (clipped at 64k runes so `exec` cannot fill the
  event log), and a `read` row renders the file — markdown as markdown, anything
  else with line numbers.
- **UI**: on the macOS desktop window, hidden-inset traffic lights sat on top of
  **New conversation**. The sidebar now has a Codex/Cursor-style chrome row
  (lights + hide toggle); New conversation sits under it. The list can be hidden
  and shown (`⌘B`); when it is hidden the toggle moves to the main title bar,
  which then pads for the lights.
- **Swarm**: `fork_context` could lose the race against the worker's first model
  call, so the inherited manager conversation never arrived. The inbox is now
  seeded before the goroutine starts.
- **Swarm**: `send_message` reported `delivered: true` for text that was only
  queued. If the worker finished without another model call, that steering
  vanished. `wait_agents` now reports leftovers as `undelivered`.
- **Swarm**: asking a run how it was doing could destroy its result. `Registry.Stats`
  prunes the finished sub-agents it counts, and the engine called it to answer
  `GET /api/threads/:id`, so a status poll landing between a worker finishing and
  the manager's `wait_agents` collecting it turned a completed worker into
  "unknown agent" and lost the result. Reporting now goes through a new read-only
  `Registry.Progress()`, which never forgets an agent.
- **Swarm**: the manager's `tool_result` notifications were never emitted, because
  only streaming events were handled. Non-streaming tool messages now surface.
- **Swarm**: a worker's streamed output was accumulated twice per turn, and the
  manager's reasoning was not reset between turns, so text compounded.
- **Swarm**: merging streamed tool calls double-counted the first chunk's
  arguments, producing invalid JSON for a tool call.
- **Engine**: a conversation could reject its own next turn because the runtime
  was still marked busy when the terminal event was delivered.
- **Engine**: an interrupted turn was recorded as `cancelled` correctly, but a
  completed one could be too, depending on when the context was released.
- **Engine**: absolute or `..` workspace paths are rejected outright at the HTTP
  boundary rather than silently remapped.
- **Server**: a slow SSE subscriber could lose persisted events, including the one
  that says the turn finished; it is now marked lagged and caught up.
- **Engine**: `broadcast` snapshotted its subscribers, released the lock, then
  sent on their channels — so a subscriber could be closed (its channel closed
  under the lock) in the gap, and the next send would panic on a closed channel.
  The non-blocking send now stays under the same lock the subscriber lifecycle
  uses, closing the window. Surfaced under `-race` once turns produced more
  events per run.
- **App**: `Serve` could bind lazily while another goroutine read the URL or shut
  the server down — a real data race, now behind a lock.
- **Startup**: turns left `running` by a crash or a `kill` are closed as
  `cancelled`, so a conversation no longer looks like it is working forever.
- **CLI**: `zwai trace <id> --data-dir X` ignored the flag, because Go's flag
  package stops at the first positional argument.
- **CLI**: `zwai config show` reported `api_key: <set, hidden>` for a key that was
  genuinely empty, and truncated multi-byte characters into broken glyphs.
- **CLI**: `zwai --data-dir DIR` and `zwai --mock` reported `unknown command`,
  although both the README and the program's own usage line offer them. A flag
  with no subcommand now opens the app, which is what `zwai` on its own does.
- **CLI**: `zwai config` with an unknown subcommand called `os.Exit` from inside a
  library-style function; it now returns a usage error that exits `2`.
- **TUI**: the transcript printed after exit lost every sub-agent, because
  bubbletea works on a copy of the model. The tool marker was also printed twice,
  and the roster's activity line went blank when streamed text ended on a
  newline.
- **UI**: sending or uploading while a new conversation was still being created
  landed in the previous conversation, so the turn ran where nobody could see it.
- **UI**: a theme preference could not be read in a context where storage throws
  (private browsing, some embedded webviews), which stopped the app from starting.
- **UI**: a completed thought arriving after its stream produced a duplicate
  "Thought" block.
- **UI**: turn footers ("Worked for …") were all rendered at the end of the
  transcript instead of after each turn.
- **UI**: `spawn_agent` appeared twice — as a tool row and as "Started
  sub-agent".
- **UI**: the header's elapsed time showed a nonsensical duration for a turn with
  no recorded start.
- **UI**: newly created conversations were grouped under "Earlier" in the sidebar.
- **UI**: the Files panel showed directories with a file icon and a size.
- **UI**: settings inputs were not associated with their labels.
- **UI**: the Settings dialog's Tools tab crashed on a config whose tool
  exception lists were empty, because a nil Go slice reaches JSON as `null`. The
  config now always serializes them as lists, and the client tolerates `null`.
- **UI**: two Swarm settings described the wrong field — the timeout had no
  explanation and its text sat under "tool rounds".
- **UI**: Settings could not edit the tools' no-proxy list, which
  `internal/tools` already honoured from the config file.
- **Docs**: `zwai help` omitted `tui --workspace`, the `-v`/`-h` aliases and the
  fact that `zwai config` defaults to `show`. A test now reads the flags out of
  the source and fails when `usage()` stops mentioning one.
- **Docs**: `docs/LIBRARY.md` listed a `swarm-tui` example that was an empty
  directory — the terminal renderer is `internal/tui` — and named a test that
  does not exist.
- **Tests**: the end-to-end suite kept its data directory between runs, so the
  sidebar specs depended on how often the suite had been run and the settings
  specs never saw a first start. It now wipes the directory before the server
  starts, and does not reuse a server that is already listening.

### Deliberately not in this change

Project memory covers notes and skills per project. Three neighbouring ideas
were left out on purpose, so that what shipped is complete rather than broad:

- **A profile that follows the user across projects.** Notes are per project; a
  preference stated in one is not known in the next.
- **Searching past conversations.** The reviewer reads the turn it just
  followed, not the archive. Recalling an older conversation is still a matter
  of finding it in the sidebar or `zwai trace`.
- **A native directory picker** for a project's working directory. The field
  takes an absolute path and the server says so when it is not one; choosing a
  folder needs the desktop shell, not the browser.

## [0.1.75] - 2026-11-11

- The selected directory in the desktop Files tree can be opened in the file
  manager. Settings hides the fixed server, local-agent setup, pairing QR and
  controls that do not apply yet; a signed-in PC with its connection off is
  no longer described as waiting to connect.
- Directory listings and filename or content search go through `exec`.
  `ls`, `tree`, `glob` and `grep` are no longer registered.
- Desktop and web **Retry** continues a failed turn from its stored context.
  (`F-120`, `C-003`)

## [0.1.74] - 2026-11-11

- Settings, `zwai backup` / `zwai restore`, and `/api/backup` write a
  `.zwai-backup` of all local data or of one project, and put it back.
  (`F-422`, `C-044`)
- The iOS shell installs static Capacitor cookie and HTTP flags before the
  page starts, so killing the process and reopening no longer stays blank.
  A bridge script that does not match the pinned SDK stays on a native error.
  (`F-220`, `C-045`)

## [0.1.73] - 2026-11-10

- Automatic project memory review now checks previously learned skills
  against later tool evidence by default. It can restore the exact previous
  revision when two scoped observations contradict the update. An explicit
  opt-out in Memory settings survives reload. (`F-420`, `C-025`)

- Desktop side chat can resize, use a selected model and stream replies.
  (`F-147`, `C-042`)
- The Nuwa collaboration view groups unconnected records and highlights the
  upstream and downstream dependencies of the selected record. (`F-136`, `C-037`)
- Mobile can create and edit paired-PC projects, render Mermaid in the transcript
  and insert PC next-step suggestions as drafts.
- Stop finishes even when a tool is still blocked. Human questions retain
  their cancellation receipt, and engine handoff keeps unconfirmed tool
  effects marked unknown. Conversation requests keep the model displayed by
  the composer when the account catalog changes. (`C-002`, `C-027`, `C-040`)

## [0.1.71] - 2026-11-08

- Added project-scoped installation of external Agent Skills ZIPs from the PC
  project menu. New turns discover package summaries and load instructions through
  `load_skill`; package resources stay with the original manifest. Learned
  project skills have their own catalog and keep using `skill_view`.
  (#160, `F-421`, `C-043`)

- Added temporary task side chat on desktop and Web. Open it from the
  conversation header, with `/side`, or from selected transcript text. Ask
  follow-up questions about the task while it continues. (`F-147`, `C-042`)

- Composer file attachments save and send from the desktop window. A filename
  WebKit leaves raw in the multipart header no longer rejects the whole draft,
  and the file is read when it is chosen so a later save still has the bytes.
  (`F-145`, `C-033`)

- Mobile image previews open at the top in Fit to width. Fit to window
  remains available for viewing the entire image. Pinching scales the
  image around the touch midpoint while the preview controls stay fixed.
  (`C-020`)

- Phone EPUB and Markdown previews use the same pinch and font-size controls.
  EPUB repaginates around the reading position and keeps its controls in the
  center-tap overlay. (`C-020`)

- Local Claude, Codex, and Cursor rows show the task first and the project
  directory after it, on desktop and phone. Codex uses the opening request
  rather than context inserted ahead of it. Cursor recovers the project
  directory from its encoded folder name, including a hidden path component,
  and uses the containing git repository when that directory is gone.
  (`F-223`)

- Added assembly highlighting for fenced source tagged `asm`, `assembly`,
  `nasm`, `gas`, `x86asm` or `yasm` on desktop, web and phone. Mnemonics,
  registers and comments take distinct theme colours; other unknown tags stay
  plain text. (`F-120`, `F-220`)

- Settings → Models counts the signed-in server catalog by `model_type`,
  the embedding picker lists only models classified `embedding`, and the
  server row in “your own model services” shows the conversation models and
  stores the chosen default as `models.account_model`. Each of those models
  shows the context length the catalog reported. The conversation
  picker still keeps `chat` and unclassified rows. A catalog without
  `model_type` stays unchanged. (`F-171`, `C-040`)

- Fixed Nuwa workers missing their current role, generation and resolved
  model binding. Model requests and `list_models.current` use the same
  generation snapshot, including after resume or restore. (`C-037`)

- Changed the Nuwa collaboration graph to make saved dependencies the only
  backbone and converge every terminal or isolated record on a single goal
  node, instead of synthesizing separate source-turn and recorder columns.
  Who recorded a result, in which turn and with which model is now provenance
  shown on the record's own card. This mirrors Sapper-v2's fact-intent graph,
  where intents converge on a terminal goal fact and the author is a field.

- Fixed a queued timer tick shortening the fresh renderer probe's health
  interval after a failed desktop replacement. The retry deadline now shares
  the probe's actual dispatch timestamp with its diagnostic age; startup,
  reload and replacement-attempt limits are unchanged. (#155, `C-034`)

- Fixed gateway route recovery so three consecutive confirmed
  `provider_unavailable` refusals fail the turn instead of probing without a
  limit. Earlier refusals in that same model call still wait on the shared
  origin cooldown and do not consume the two model-error retries.
  `models/provider/RouteRecovery.tla` checks that cap and rejects both an
  unbounded wait and a later model retry. (`C-029`)

- Fixed Settings → Models so a ready server catalog is a selectable default in
  the own-provider list. An own provider is marked default only when new
  conversations actually start on it. `models/account/DefaultSourceChoice.tla`
  checks that badge against the engine's starting source. (`F-171`, `C-040`)

- Changed Desktop/Mobile account login to bind only to the current Gateway.
  Third-party identity sources stay on the Gateway; the client opens the
  Gateway-returned same-origin `verification_uri` (shared `/login` or a
  configured source start URL) and no longer hardcodes a provider path or
  brand. `remote.auth_mode` is now `independent` / `account` (no old-value
  compatibility). UI copy uses Sign in / Device sign-in. (`F-210`, `F-211`, `C-006`)

- Fixed the native resilience HTTP fixture's stale schedule-answer protocol
  text to match the engine's current cadence and scope extraction contract,
  preserving exact request and candidate validation. (`C-009`)

- Added worker execution generation to recorded model calls and Trace as
  optional `generation`, preserving the actual invocation across streams and
  same-worker resumption. Manager, auxiliary and unknown historical calls omit
  it; existing request-to-turn accounting and lifecycle ordering stay unchanged.
  This is diagnostic provenance, not completion or model-quality evidence.
  (`F-130`, `C-012`)

- Changed Nuwa dispatch with multiple ready models to require an exact catalog
  `model_ref` for each new role. Omission returns correctable `list_models`
  guidance before forking or starting a worker, instead of silently using the
  default model. Single-model, ordinary-mode and existing-worker bindings keep
  their behavior; the generic Registry API and stored data need no migration.
  AI still chooses the model. (`F-136`, `C-037`)

- Added task-related recall to Nuwa worker previews. Related titles and summaries
  from the current project can precede recent records within the existing
  character budget; full details remain on demand. Each generation carries its
  starting task separately from manager instructions. Cold recovery preserves
  known assignments while retaining its recovery message and empty-instruction
  fallback. This adapts Sapper-v2's
  delegation-time recall and does not establish a model-quality improvement.
  (`F-136`, `C-037`)

- Added shared project instructions to Nuwa workers independently of planner
  personality and forked System history, including with memory disabled.
  Ordinary workers keep their existing behavior. Nonempty saved instructions
  restore as recorded; legacy empty instructions retain their configuration
  fallback. This supplies project requirements and does not establish a
  model-quality improvement. (`F-136`, `C-037`)

- Fixed live Settings result-budget updates racing with Nuwa shared-state
  previews and `read_work`. Each response uses one committed configuration
  snapshot while preserving complete JSON and whole-node omission.
  (`F-136`, `C-037`)

- Added a transient, bounded shared-project preview to each Nuwa manager and
  worker model-call entry, adapting Sapper-v2's automatic graph context. Original
  ownership and worker configuration survive recovery; unavailable reads are
  explicit without stopping existing work. Reported facts remain untrusted,
  full details stay on demand, and previews do not enter transcript,
  compact input or fork history. Real-model benefit remains unproven.
  (`F-136`, `C-037`)

- Fixed scheduling answers being withheld when tool receipts, manager guidance
  and verification disagreed. Arming receipts now expose exact persisted kind,
  cadence and next-run fields; `report_schedule(next_in_s)` is a recurring
  interval, while a report alone explicitly does not arm a check. Corrections
  include structured current facts, and assertions without concrete scheduling
  fields cannot alone reject an answer. Concrete false claims retain one
  correction and final-answer refusal. Reports are checked independently so
  one rejected report cannot hide other verified findings. (`F-150`, `F-160`,
  `C-009`)

- Changed Nuwa to separate planning from execution: the conversation manager
  plans, delegates and reviews while workers perform workspace and external
  operations. Planner instances also omit provider-hosted builtins without
  changing ordinary turns or worker configuration. AI still chooses executor
  roles, models and tool scopes. Earlier self-executing Nuwa measurements do not
  validate this behavior. (`F-136`, `C-037`)

## [0.1.70] - 2026-11-08

- Added temporary task side chat on desktop and Web. Open it from the
  conversation header, with `/side`, or from selected transcript text. Ask
  follow-up questions about the task while it continues. (`F-147`, `C-042`)

- Composer file attachments save and send from the desktop window. A filename
  WebKit leaves raw in the multipart header no longer rejects the whole draft,
  and the file is read when it is chosen so a later save still has the bytes.
  (`F-145`, `C-033`)

- Mobile image previews open at the top in Fit to width. Fit to window
  remains available for viewing the entire image. Pinching scales the
  image around the touch midpoint while the preview controls stay fixed.
  (`C-020`)

- Phone EPUB and Markdown previews use the same pinch and font-size controls.
  EPUB repaginates around the reading position and keeps its controls in the
  center-tap overlay. (`C-020`)

- Local Claude, Codex, and Cursor rows show the task first and the project
  directory after it, on desktop and phone. Codex uses the opening request
  rather than context inserted ahead of it. Cursor recovers the project
  directory from its encoded folder name, including a hidden path component,
  and uses the containing git repository when that directory is gone.
  (`F-223`)

- Added assembly highlighting for fenced source tagged `asm`, `assembly`,
  `nasm`, `gas`, `x86asm` or `yasm` on desktop, web and phone. Mnemonics,
  registers and comments take distinct theme colours; other unknown tags stay
  plain text. (`F-120`, `F-220`)

- Settings → Models counts the signed-in server catalog by `model_type`,
  the embedding picker lists only models classified `embedding`, and the
  server row in “your own model services” shows the conversation models and
  stores the chosen default as `models.account_model`. Each of those models
  shows the context length the catalog reported. The conversation
  picker still keeps `chat` and unclassified rows. A catalog without
  `model_type` stays unchanged. (`F-171`, `C-040`)

- Fixed Nuwa workers missing their current role, generation and resolved
  model binding. Model requests and `list_models.current` use the same
  generation snapshot, including after resume or restore. (`C-037`)

- Changed the Nuwa collaboration graph to make saved dependencies the only
  backbone and converge every terminal or isolated record on a single goal
  node, instead of synthesizing separate source-turn and recorder columns.
  Who recorded a result, in which turn and with which model is now provenance
  shown on the record's own card. This mirrors Sapper-v2's fact-intent graph,
  where intents converge on a terminal goal fact and the author is a field.

- Fixed a queued timer tick shortening the fresh renderer probe's health
  interval after a failed desktop replacement. The retry deadline now shares
  the probe's actual dispatch timestamp with its diagnostic age; startup,
  reload and replacement-attempt limits are unchanged. (#155, `C-034`)

- Fixed gateway route recovery so three consecutive confirmed
  `provider_unavailable` refusals fail the turn instead of probing without a
  limit. Earlier refusals in that same model call still wait on the shared
  origin cooldown and do not consume the two model-error retries.
  `models/provider/RouteRecovery.tla` checks that cap and rejects both an
  unbounded wait and a later model retry. (`C-029`)

- Fixed Settings → Models so a ready server catalog is a selectable default in
  the own-provider list. An own provider is marked default only when new
  conversations actually start on it. `models/account/DefaultSourceChoice.tla`
  checks that badge against the engine's starting source. (`F-171`, `C-040`)

- Changed Desktop/Mobile account login to bind only to the current Gateway.
  Third-party identity sources stay on the Gateway; the client opens the
  Gateway-returned same-origin `verification_uri` (shared `/login` or a
  configured source start URL) and no longer hardcodes a provider path or
  brand. `remote.auth_mode` is now `independent` / `account` (no old-value
  compatibility). UI copy uses Sign in / Device sign-in. (`F-210`, `F-211`, `C-006`)

- Fixed the native resilience HTTP fixture's stale schedule-answer protocol
  text to match the engine's current cadence and scope extraction contract,
  preserving exact request and candidate validation. (`C-009`)

- Added worker execution generation to recorded model calls and Trace as
  optional `generation`, preserving the actual invocation across streams and
  same-worker resumption. Manager, auxiliary and unknown historical calls omit
  it; existing request-to-turn accounting and lifecycle ordering stay unchanged.
  This is diagnostic provenance, not completion or model-quality evidence.
  (`F-130`, `C-012`)

- Changed Nuwa dispatch with multiple ready models to require an exact catalog
  `model_ref` for each new role. Omission returns correctable `list_models`
  guidance before forking or starting a worker, instead of silently using the
  default model. Single-model, ordinary-mode and existing-worker bindings keep
  their behavior; the generic Registry API and stored data need no migration.
  AI still chooses the model. (`F-136`, `C-037`)

- Added task-related recall to Nuwa worker previews. Related titles and summaries
  from the current project can precede recent records within the existing
  character budget; full details remain on demand. Each generation carries its
  starting task separately from manager instructions. Cold recovery preserves
  known assignments while retaining its recovery message and empty-instruction
  fallback. This adapts Sapper-v2's
  delegation-time recall and does not establish a model-quality improvement.
  (`F-136`, `C-037`)

- Added shared project instructions to Nuwa workers independently of planner
  personality and forked System history, including with memory disabled.
  Ordinary workers keep their existing behavior. Nonempty saved instructions
  restore as recorded; legacy empty instructions retain their configuration
  fallback. This supplies project requirements and does not establish a
  model-quality improvement. (`F-136`, `C-037`)

- Fixed live Settings result-budget updates racing with Nuwa shared-state
  previews and `read_work`. Each response uses one committed configuration
  snapshot while preserving complete JSON and whole-node omission.
  (`F-136`, `C-037`)

- Added a transient, bounded shared-project preview to each Nuwa manager and
  worker model-call entry, adapting Sapper-v2's automatic graph context. Original
  ownership and worker configuration survive recovery; unavailable reads are
  explicit without stopping existing work. Reported facts remain untrusted,
  full details stay on demand, and previews do not enter transcript,
  compact input or fork history. Real-model benefit remains unproven.
  (`F-136`, `C-037`)

- Fixed scheduling answers being withheld when tool receipts, manager guidance
  and verification disagreed. Arming receipts now expose exact persisted kind,
  cadence and next-run fields; `report_schedule(next_in_s)` is a recurring
  interval, while a report alone explicitly does not arm a check. Corrections
  include structured current facts, and assertions without concrete scheduling
  fields cannot alone reject an answer. Concrete false claims retain one
  correction and final-answer refusal. Reports are checked independently so
  one rejected report cannot hide other verified findings. (`F-150`, `F-160`,
  `C-009`)

- Changed Nuwa to separate planning from execution: the conversation manager
  plans, delegates and reviews while workers perform workspace and external
  operations. Planner instances also omit provider-hosted builtins without
  changing ordinary turns or worker configuration. AI still chooses executor
  roles, models and tool scopes. Earlier self-executing Nuwa measurements do not
  validate this behavior. (`F-136`, `C-037`)

## [0.1.69] - 2026-11-06

- Fixed paired phones hiding the manager tool-round limit. The conversation
  now shows Continue and Stop, restores paused controls when reopened, and
  retains the prompt with a visible error when the PC refuses the action.
  Both the phone and PC need this update for the continuation RPC.
  (#156, `F-220`, `C-006`)

## [0.1.56] - 2026-11-02

- Fixed conversation waits returning after a human cancelled them and sent an
  ordinary continuation. Human cancellation now durably withdraws waiting
  permission until a later explicit allowance, including consumed one-shots and
  manager-cancelled waits. Repeated deletion preserves that later allowance;
  concurrent destination edits refuse after the wait ends. (#142)
- Added scheduling-authorization and repeated-consent formal models with
  historical counterexamples, real HTTP/storage regressions and explicit finite
  proof boundaries.

## [0.1.12] - 2026-09-24

Phone sideload. versionName `0.1.12`, versionCode `112`. Same debug key as
v0.1.11, so an installed 0.1.11 updates in place. iOS marketing version
`0.1.12`, build `112`.
[`zwai-0.1.12-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.12/zwai-0.1.12-android.apk)
is on [v0.1.12](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.12).

### Changed

- **The phone inbox shows more on one screen.** Rows, section gaps, the host bar, and the search row are shorter. Project names stay in a tighter stack.
- **The phone menu shows the package version.** The build number sits under the menu rows.
- **Earlier stays on the page that just loaded.** Scrolling to the top does not ask for another page. The new rows stay at the top instead of leaving the last turn on screen.

## [0.1.11] - 2026-09-24

Phone sideload. versionName `0.1.11`, versionCode `111`. Same debug key as
v0.1.10, so an installed 0.1.10 updates in place. iOS marketing version
`0.1.11`, build `111`.
[`zwai-0.1.11-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.11/zwai-0.1.11-android.apk)
is on [v0.1.11](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.11).

### Fixed

- **Earlier on the phone stops spinning when a page adds nothing.** The
  next scroll does not ask again; tapping Earlier does. Interrupt stays on
  a queued follow-up, not in the header of every running turn.

## [0.1.10] - 2026-09-24

Phone sideload. versionName `0.1.10`, versionCode `110`. Same debug key as
v0.1.9, so an installed 0.1.9 updates in place. iOS marketing version
`0.1.10`, build `110`.
[`zwai-0.1.10-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.10/zwai-0.1.10-android.apk)
is on [v0.1.10](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.10).

### Added

- **The phone paints a `chart` fence.** A closed comparison (bar, line, area,
  pie) is a plot with a table of the same rows. A truncated fence waits. A
  finished invalid body stays a code block, and a `json` fence is still code.

## [0.1.9] - 2026-09-24

Phone sideload. versionName `0.1.9`, versionCode `109`. Same debug key as
v0.1.8, so an installed 0.1.8 updates in place. iOS marketing version
`0.1.9`, build `109`.
[`zwai-0.1.9-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.9/zwai-0.1.9-android.apk)
is on [v0.1.9](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.9).

### Added

- **The phone inbox pages each project on its own.** The first list shows
  up to `thread_limit` conversations in every project and in Recents. More
  sits on that section. In progress shows five, then More reveals the rest
  already on the phone. The single More button under the whole inbox stays
  only for a host that does not send `groups`.

- **A follow-up typed during a turn stays on screen.** The phone lists the
  waiting text, can steer one row into this turn, drop it, or interrupt so
  unread steering lands now (`followup_drop`, `followup_steer`, `preempt`).

### Fixed

- **A phone chat on the responses API retries chat completions when that
  URL never answers.** A dropped socket or a 404 used to stop as "the
  endpoint rejected the request", with no stream and no thinking. A model
  error from an endpoint that accepted the body is still shown once.

## [0.1.8] - 2026-09-23

Phone sideload. versionName `0.1.8`, versionCode `108`. Same debug key as
v0.1.7, so an installed 0.1.7 updates in place. iOS marketing version
`0.1.8`, build `108`.
[`zwai-0.1.8-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.8/zwai-0.1.8-android.apk)
is on [v0.1.8](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.8).

### Fixed

- **A phone chat with a model streams, and the thought stays visible.**
  Completions are read as they arrive. The thought is the same live row as
  a PC thread.
- **A phone image on the responses wire still reaches a chat-only front.**
  An image part that front rejects is sent once more as chat completions.
  A rejected reasoning summary is omitted and the responses call is tried
  again.

## [0.1.7] - 2026-09-23

Phone sideload. versionName `0.1.7`, versionCode `107`. Same debug key as
v0.1.6, so an installed 0.1.6 updates in place. iOS marketing version
`0.1.7`, build `107`.
[`zwai-0.1.7-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.7/zwai-0.1.7-android.apk)
is on [v0.1.7](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.7).

### Added

- **The phone can talk to a model without a PC.** Menu → Models (or Connect a
  model on the scan screen) saves an OpenAI-compatible endpoint: base URL,
  optional key, chat completions or responses, discover, timeout. After one
  is saved, a Chat tab sits on the top row. That chat uses the same composer
  as a PC thread: model, thinking level, image or file.

### Fixed

- **A phone chat with a model of its own no longer loses or repeats the reply.**
  Leaving the conversation stops the call. A gateway that resends the whole
  buffer is not concatenated. A dropped socket is a failure, not an empty
  reply.

## [0.1.6] - 2026-09-23

Phone sideload. versionName `0.1.6`, versionCode `106`. Same debug key as
v0.1.5, so an installed 0.1.5 updates in place.
[`zwai-0.1.6-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.6/zwai-0.1.6-android.apk)
is on [v0.1.6](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.6).

### Added

- **The phone menu can check for a new version.** Check for updates shows
  that it is fetching. The current build says so. A newer one asks before
  installing. A failed request shows the response's own error. The automatic
  bar still stays quiet when a poll fails, and Not now still only hides that
  bar.

## [0.1.5] - 2026-09-23

Phone sideload. versionName `0.1.5`, versionCode `105`. Same debug key as
v0.1.4, so an installed 0.1.4 updates in place.
[`zwai-0.1.5-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.5/zwai-0.1.5-android.apk)
is on [v0.1.5](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.5).

### Fixed

- **Android update shows download progress.** The banner used to say only
  that a download was in flight. It now shows the percent when the server
  sends a length, and the bytes received when it does not, with a bar for
  the percent.

- **The same assistant sentence no longer floods the transcript.** A gateway
  that resends the whole buffer in each stream chunk was concatenated, so
  one sentence was painted again on every event. A longer chunk that already
  contains the buffer replaces it, and an exact resend of a long buffer is
  dropped. A one-rune or short-token repeat still concatenates. On the phone,
  a late snapshot of the answer already on the tail updates that bubble
  instead of stacking another copy; a tool, question, or user message
  between two identical lines keeps both.

## [0.1.4] - 2026-09-23

Phone sideload. versionName `0.1.4`, versionCode `104`. Same debug key as
v0.1.3, so an installed 0.1.3 updates in place.

### Added

- **The phone composer matches the PC.** It can pick a ready model, a
  thinking level, and attach a file or an image. An image is vision; other
  files land in the workspace. The phone uploads, then sends; the PC decides
  whether that is a new turn, a follow-up, or a steer.
  [`zwai-0.1.4-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.4/zwai-0.1.4-android.apk)
  is on [v0.1.4](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.4).

### Fixed

- **User-mode Planning next moves no longer sits above the answer.** The
  live ticker was glued to the latest thought/tool fold. An answer splits
  that fold, so the gap line stayed above text that had already landed.
  The fold goes back to the thought / tool count. While that answer is
  still streaming there is no Planning row. Once it has closed and the
  turn is still in the quiet gap, Planning next moves renders under the
  answer. The phone transcript does the same.

- **More on the phone inbox survives the next refresh.** The inbox is a
  loaded window: the first page plus rows already brought in with More. A
  later first-page list patches that page and keeps the rest. A row that
  left the first page is not kept just because it was there last time.
  The control shows that it is loading.

- **Opening a conversation is not a blank screen.** Until the transcript
  arrives, the body shows a loading status. A request that is still in
  flight (More, send, loading older) shows motion instead of a frozen
  control.

- **Typing while a turn runs turns the corner button into Send.** The
  button used to stay Stop after a draft was in the box, so the click that
  should queue or steer looked like a cancel and did not get pressed. Stop
  stays only while there is nothing to submit. A quote, file, or image
  counts; whitespace does not. A `/goal` or `/plan` prompt that is still
  waiting for its argument keeps Send disabled beside Stop. Esc still
  stops the turn.

## [0.1.3] - 2026-09-22

The phone checks GitHub Releases and can install a newer Android build.

### Added

- **In-app Android update.** On launch, and when the app returns to the
  foreground, it reads the latest GitHub release itself. **Update** downloads
  `zwai-*-android.apk` and opens the system installer (versionName `0.1.3`,
  versionCode `103`). iOS opens the release page. **Not now** hides that
  version. The download stays on this repo; a release-asset host is only
  accepted as a redirect.

### Changed

- **The phone inbox no longer composes.** Search and **New chat** sit under
  the list; the header corner is **New chat**. A project row starts a
  conversation already in that project. New chat is its own screen.

## [0.1.2] - 2026-09-22

The phone's inbox and composer, redesigned.

### Added

- **Android companion APK.**
  [`zwai-0.1.2-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.2/zwai-0.1.2-android.apk)
  on [v0.1.2](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.2)
  (versionName `0.1.2`, versionCode `102`). Debug-signed sideload
  (`ANDROID_UNSIGNED=1`), same key as v0.1.1, so it updates that install in
  place. Inbox rows are cards with a state badge and an age; starting a
  conversation and answering inside one are one growing composer; a short
  conversation rests on the composer and scrolling off a live tail raises a
  jump back to it.

## [0.1.1] - 2026-09-22

Phone transcript uses the same compact fold as desktop user view.

### Added

- **Android companion APK.**
  [`zwai-0.1.1-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.1/zwai-0.1.1-android.apk)
  on [v0.1.1](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.1)
  (versionName `0.1.1`, versionCode `101`). Debug-signed sideload
  (`ANDROID_UNSIGNED=1`). Adjacent thoughts and tools fold into one row;
  answers stay on screen. A different signing key cannot update the v0.1.0
  install in place.

## [0.1.0] - 2026-09-22

First GitHub Release. Tag `v0.1.0` is `1faf1a8`.

### Added

- **Android companion APK.**
  [`zwai-0.1.0-android.apk`](https://github.com/LubyRuffy/eino-swarm/releases/download/v0.1.0/zwai-0.1.0-android.apk)
  on [v0.1.0](https://github.com/LubyRuffy/eino-swarm/releases/tag/v0.1.0).
  Pair from Settings → Phone. `adb install` works. A later APK signed with a
  different key cannot update this install in place.

### Task-panel plugins and FOFA map example (unreleased)

- Added repository-owned HTML/JS task panels with snapshot/JSON Patch data, durable conversation state, source lifecycle and an isolated iframe SDK.
- Added a FOFA batch-collection/local HTTP-check example with country shading, incremental geographic markers and separate collection/check progress. No real query or public probe runs automatically.
- Fixed task-panel ordering faults found by model checks and real-boundary regressions: hidden iframe retries, snapshot/live-update merging and deleted-instance recovery, running source write ownership, per-conversation recovery isolation and cancelled delivery of already observed HTTP results. Equivalent default-port origins now share one asset/check; known collection failures retain their recorded reason.
- Added paired-phone task panels using the same bundled HTML/JS, full-screen touch presentation and immutable chunked Pairlink snapshots/patches. PC/conversation/database-generation changes fence old reads; hidden panes retain their iframe/zoom without restarting sources. Corrected two postal-code fallbacks that incorrectly colored unrelated map regions.
# 2026-12-25

- Answer start control now matches the compact copy action and shows its label on hover.
