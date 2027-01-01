# Architecture

One data directory has one engine process. That process holds the config, the
SQLite database, the model pool, the per-conversation runtime and the HTTP
server. Desktop, the browser and the terminal are clients of it. The first
shell starts `zwai engine` (its own session, so closing the shell does not
hang it up). A later shell of the same build attaches. A different version,
or a binary whose file identity is not the one `engine.json` published,
requests an automatic, bounded handoff from the old engine, stops it and
starts its replacement listener within a 30-second handoff/listen target after
checkout frontend preparation. The old engine
freezes new work and checkpoints every active or parked registry. Workers share
up to three seconds to summarize before the final writes within the 19-second
request deadline. The final checkpoints retain completed workers and record
uncertain tool effects for verification after recovery. Clients attach over loopback HTTP: they list, watch, send,
steer, interrupt and answer. They do not open the database. Closing a window
or leaving the terminal only drops that client's presence connection. The
engine exits after the idle grace once no presence connection is held, the
phone hub socket is down, and no engine work remains. Preparing admissions,
terminal writes and data transfers retain the engine. Idle commit closes
work and handoff admission before releasing the lease. A host that is killed
releases `engine.lock`; the next shell takes it and resumes orphaned turns.

`engine.json` is replaced atomically. A discovery reader can finish the old
complete record while the engine publishes the new one. Windows discovery
opens the record with deletion sharing and publishes with `FileRenameInfoEx`
POSIX replacement; the legacy `MoveFileEx` path refuses even a deletion-shared
reader. Failed replacement preserves the previous record.

Workers keep the model and tools they started with. A `WorkerConfig`
snapshot keeps an existing worker's surface from changing when a later manager
turn starts, and its host tag names the durable original turn so recovery
rebuilds that turn's tool surface. A human can explicitly replace a removed
provider through the idle conversation worker-model-recovery endpoint. Its
transactional source-turn overlay preserves historical selection, worker
identity and project scope, survives restart, and starts no execution. Healthy
bindings never follow a composer change. Forks still exclude System history.
Nonempty saved worker instructions restore as recorded; legacy empty
instructions retain the existing configuration-based fallback.

New conversations persist a task file root independent of project membership.
Tool execution and the conversation terminal anchor at its `work/`; file
transports resolve `results/` and `uploads/` relative to the task root.
The explicit project file scope resolves the currently selected project's
directory and never grants mutation. Legacy conversations retain the old
workspace resolver.

DuckDB previews run in one disposable Web Worker per page read. The
browser loads the bundled DuckDB-Wasm runtime on demand. It registers the
selected file under a fixed name, using the scoped same-origin download URL
for PC range reads or a copy of the paired phone's assembled file bytes.
The worker attaches it read-only with extension auto-install, autoload,
persistent browser storage and spill disabled. External access is restricted
to the registered name and the engine's journal existence check. The picker
lists stored base tables. The worker locks its configuration after attaching
the file. The optional SQL editor passes a quoted string to DuckDB's
single-SELECT `query()` function. A WHERE clause expands against the selected
table's quoted schema and name. The worker computes full-result counts and
optional per-column NULL counts with a single aggregate and returns up to
50 bounded data rows separately. Counts cross Arrow as decimal strings
and are decoded as BigInt. Draft edits do not change the applied statement.
The worker reruns the statement for each page. Page completion, error,
timeout, navigation and close all terminate the worker. The UI retains the
catalog, SQL editor state and rendered page data.
For PC range reads, each attempt uses a fresh URL and compares the file length
and first 12 KiB (main and checkpoint headers) before and after reading. A
detected change discards the catalog and rows and permits one fresh attempt
within the same timeout. This detects common concurrent updates without locking the
writer or guaranteeing an atomic snapshot. The phone reuses its downloaded
bytes until the user reloads the file.

Workspace audio and video preview uses the platform media decoder. PC clients
use Range on the same-origin workspace attachment route. A paired phone serves
the decoder from a temporary phone-local URL and translates its requested byte
ranges into sealed file-chunk RPCs owned by that preview. The iOS and Android
listeners bind only to loopback and use selection-specific random URLs. The
phone browser uses a same-origin service worker and a private message port.

The iOS app handles `SIGPIPE` in the app process so a native or framework write
to a pipe or socket that lost its reader can return `EPIPE` without terminating
the app. The signal handler saves the interrupted instruction and, on arm64,
the return site through a nonblocking local channel. A background reader
resolves image-relative addresses and writes the build and capture time to the
`BrokenPipe` unified log. If the channel cannot start, `SIGPIPE` remains
ignored. The writer still owns error handling and transport recovery.

When graph context is enabled, manager and worker requests can carry a bounded
work-graph digest as a transient System message in a new request slice: the
registry's per-generation `WorkerMiddlewares` factory retains the original
turn's handler, and tagged recovery rebuilds it. ADK state, compact input, the
durable transcript and fork seeds never receive the digest. It is reported data,
not instruction; see [Work graph](#work-graph). A failed optional read
skips the digest instead of failing the turn. The digest budget does not
prove that the entire prompt fits a model's context window.

Runtime transcript inputs carry explicit provenance: ADK `Extra["zwai_message_source"]` and persisted `messages.source` distinguish `human`, transient `runtime`, `schedule`, and `plan`. Runtime correction cues remain available during their turn and in diagnostics, but future replay, compact summarizer input and session briefing extraction exclude them. Legacy cue compatibility matches complete constants or a validated worker-ID suffix, then preserves any independently evidenced human input. It never classifies similar prose as a correction.

Goal and plan commands retain their complete argument through one engine
dispatch. An idle PC composer submits the complete command through the existing
send path; it does not first PATCH metadata and then resubmit the parsed
argument. Leading commands own suffix command tokens inside their arguments.
The store carries command intent through send: commands cannot become answers or
queued prose. Goals use the existing steer endpoint; plan entry uses start-turn
admission so a newly busy target refuses it. Busy goal updates and bare planning
keep their existing metadata operations.

Task side chat uses a separate HTTP request on PC and a correlated sealed
Pairlink RPC on paired phones. Each conversation keeps one saved side chat.
Closing the panel or switching conversations hides it; reopening or returning
restores the saved exchanges. The engine reads a bounded textual snapshot of
that conversation, including recent task evidence, project notes and the
skill index, and makes an independently cancelable model call. A text
selection can identify one saved message by turn and event sequence. The
snapshot reads its bounded text within the same conversation, independently
of the recent transcript window. The model can answer from that reference or
request one batch of up to four read-only searches and recorded-skill reads.
When a lookup is needed, the engine passes the results as quoted reference data
in one fresh, tool-free answer request. The question stays last and the final
request carries no provider-specific tool-call history.
The PC panel can override the model for its own request. The phone panel uses
the task's model. With no selected or global thinking level, the engine uses
thinking off when the model advertises it. Both clients receive answer deltas
and commit a successful answer to that conversation's saved side chat. When a provider streams prose
before asking for a lookup, the first chunk of the final answer replaces that
preview. A recognized output cap can finish with an explicitly clipped text
answer if usable text arrived without a pending tool call. The engine shares a
four-request admission limit across both transports. A LinkPump admits one side
question at a time.
There is no side-chat write path into the turn runtime, durable transcript,
event bus, follow-up queue or schedule controls. Successful answers are stored
in `side_chats` for that conversation. Isolated provider recovery
keeps the side call out of the main task's service-health state. A panel
cancellation invalidates its in-flight response locally. Switching
conversations hides the panel without discarding the original task's saved
exchanges or its in-flight PC reply. Reconnecting the same paired phone
cancels the superseded pump's call. A silent peer loss can leave the PC call
alive until its model deadline. The phone drops the partial reply and waits
for fresh PC metadata before allowing explicit resend. The same pair, task
and data generation retain completed exchanges, including after the panel is
closed and opened again.

Before creating a conversation or changing a model, the paired composer
reserves only the named uploads. It validates all images outside the staging
lock, then resolves the destination. A failed check releases the reservation;
an accepted batch leaves staging before the ordinary files are written.
The PC validates image dimensions and decodes the first frame without
re-encoding. A fresh opaque ID binds each saved input to its owner and bytes.
Queue, history, edits, previews and OCR use the same read-time identity check.

HTTP multipart, paired uploads and desktop peer pulls share the engine's
`SaveUpload` writer. The engine opens the task's upload directory, creates
an exclusive file and gives the adapter a writer. After close it checks the
entry and both directory identities before inserting the attachment row.
Rollback uses the original directory handle and checks file identity again.

PC and paired phone use the same composer delivery rules. An ordinary send
during an active turn queues the message with its uploaded files and image
references. When that follow-up starts, the conversation model receives the
original images and caption as a multimodal message. Explicit insertion binds
the request to the displayed turn and optionally one selected queue row. When
the user interrupts and inserts, the Registry queues that input and cancels
the active manager step under one lock.
The next manager input keeps the turn identity and workers. The durable
steer and selected queue claim commit together.

Failed-turn Retry on desktop, Web and paired phones enters the same engine
admission path. Pairlink advertises the eligible turn on watch ready and live
failure status. The read acknowledgement rechecks eligibility for the current
completion. The phone accepts this fallback only for a matching visible error
sequence and turn with no newer attempt. The phone sends the displayed turn ID back to the PC and
updates its transcript on the stored `failure_continued` event.
The desktop Retry acknowledgement preserves any newer pause, terminal or
replacement turn it has received. Phone history replay tracks manager
progress separately from the transcript's highest stored event.

The paired phone's historical message editor opens the full saved input by
conversation and event sequence over Pairlink, since the watch and history log
are clipped. The explicit replacement uses the same engine rewind and start
entry as the PC editor. The existing watch carries the stored rewind and the
replacement turn back to the phone.

Explicitly queued human follow-ups start in FIFO order after a turn completes
or fails, independently of automatic goal continuation. A failed scheduled check
keeps its failed turn/run and future wake; no queue means no new error-triggered
turn. Stop, cancellation and restart do not auto-drain the queue. Terminal writes
and finalization release their ownership before the next turn starts.

Queue delivery claims the selected row revision in the transaction that stores
the successor turn, its input and attachment ownership. Live insertion claims
that revision with its steer receipt. A failed write leaves the row available.
Editing a waiting message is a two-step copy. The draft transaction checks
the selected thread, ID and sequence, and carries the most restrictive of
the queue scope, the click and the current mode. Only text-only rows can
be copied. After the durable save the client requests deletion of that same
revision. A changed or missing row leaves the copy uncertain. Refresh the
queue so the user can check both before sending.
A copied unread steer uses the original event sequence in this conversation.
Join that event to its turn in the save transaction. A planning or
unclassified turn keeps its restriction after Stop. The manager inbox
still decides whether retraction can succeed.
An automatic drain belongs to the completed turn and cannot consume the queue
after a different turn took ownership, even if that successor was stopped.
An explicit queue request crossing a new question stays queued for later.
The PC composer captures planning when Send is pressed, before saving
the draft and uploading files. An explicit planning refusal can reopen
that exact pending draft for editing. A different revision, another
send or a missing acknowledgement cannot use that refusal.
The `sending` snapshot also binds planning to this draft. An ordinary
save, including an empty edit or a save from another window, can tighten
that restriction but cannot clear it. A versioned DELETE clears it with
the content. The PC composer checks it before uploading or dispatching
and again after flushing the current revision. The delivery itself still
requires independent engine admission.
The HTTP handler samples planning before it reads a composer request.
That restriction and an explicit `planning_only` travel together through
command dispatch, the second thread read and idle fallback. Check the
mode against the active turn during live delivery. A queued row and the
click that tries to send it can independently restrict delivery.
Paired phones use `followup_selection` for manual queue actions. The signed
sequence belongs to the displayed row. It travels with the action and, for
delivery, the displayed planning restriction. The PC checks the revision
when reading and consuming the row. A conflict can refresh the queue but
cannot authorize a retry. Older phones only send the row ID.
The paired phone sends `planning_input` for other submissions from a planning
screen. A separate operation prevents an older PC from ignoring a new
flag. The receiver checks work and startup admission, accepts only input
operations, and carries the first observed restriction through attachment
staging, model selection and engine admission. In-flight LAN writes use
the original receipt ID even when the relay takes over. An older phone can
only be protected from the first mode observation on the PC.
The paired conversation owns the phone's in-memory draft across agent
and file pages. A failed send or free-text answer carries the displayed
mode, the mode observed before staging, or a PC planning refusal back to
the composer. Reopening the input and editing cannot release a retained
planning restriction. A successful planning submission or discarding the
draft clears it. There is no phone draft persistence across restarts.
Queue delivery also carries the planning restriction from the original
request through an idle fallback. The PC persists it on each waiting row
and rechecks the claimed revision for automatic delivery, manual start and
live insertion. A restricted FIFO head waits outside planning.
Web queue receipts describe the stored planning restriction. A matching
message may only remove an ordinary text copy at the observed revision.
The delivery transaction remains responsible for enforcing the restriction.
A Web queue selection carries the displayed revision through idle start,
steering, interruption or removal. The initial check rejects a different
revision before hydration. The transaction still checks the selected row
at consumption. Clear uses the list at confirmation opening.
Before releasing a planning turn, capture the origin of any unread human
steering. If a successful turn would start that steering as a new turn,
first store it at the front of the same restricted queue. Claim it using
the original predecessor and the current mode. A mode change or a competing
turn leaves it waiting.
PC queue actions coalesce pending clicks per
conversation/row and ignore another conversation's late response. Missing-record
HTTP responses carry a request ID and matching safe WARN log
(`internal/server/missing_record.go`); they do not terminate the model turn.

Manual and automatic goal continuation and scheduled checks bind their input
to the claimed Registry in the same SQLite transaction as the running turn.
Budget changes and the manual resume receipt commit with goal admission.
A failed scheduled admission retains the failed run and leaves no linked turn
for startup recovery.

Paired queue replies and Watch snapshots carry `followup_snapshot` with an
engine epoch and increasing sequence. The phone orders snapshots within the
selected link and conversation. Watch readiness can establish a new engine
epoch. For older hosts, a late reply can remove its confirmed row but cannot
replace a queue that changed while it was in flight. During startup recovery
or a data transfer, Pairlink queue deletion uses the engine's mutation
admission.

Phone RPC and PC HTTP share the engine's project management methods. A
project management write invalidates the sidebar catalog through the engine's
`projects_revision` in `GET /api/meta`. The existing foreground sidebar poll
reads `GET /api/projects` when it sees a revision it has yet to apply. It
keeps the current selection when that project still exists and retries an
unsuccessful background read on the next tick. During Desktop and Web startup,
the frontend applies the locale and appearance from `GET /api/meta` as soon as
that response arrives. If the engine is restoring, a legacy cached theme waits
for a ready snapshot from the sidebar poll before its conditional settings write.
A theme picked in the meantime supersedes the migration. The project sidebar
shows the empty hint after its first successful listing.

The launcher prepares the checkout frontend before discovering or handing off
an existing engine, while that engine continues serving. A preparation failure
or cancellation returns before replacement begins. This catches build failures
available at preparation time; the new process still validates its own startup.
After engine handoff freezes execution, a checkpoint storage failure instead
retains the freeze and captured checkpoints. Readable history, Trace and failed
restart status remain available; repairing storage allows retrying the handoff
without automatically executing unknown external operations.

When a bundle needs rebuilding, `frontend/ensure.go` checks `package.json`'s
direct dependencies and devDependencies through installed package manifests
and declared local executable entries. Missing packages or build tools trigger
`npm install --include=dev`, followed by another readiness check before build
and source-stamp publication. `frontend/ensure_build_lock.go` serializes
installation/build/stamping across processes using the checkout's ignored
`.build-lock` directory, rechecks staleness after locking and permits cancelling
a waiter. A build command owns its process tree: cancellation or script exit
stops and waits for its descendants before the checkout lock can be reused.
Unix uses a process group; Windows uses a Job Object. A fresh bundle or installed
embed does not acquire a new Node dependency.

After preparation, `cmd/zwai/engine_boot.go` waits up to two minutes for cold-start
local readiness, reporting every ten seconds. ACK and stopping the old process
make replacement irreversible: the launcher then uses the cancellable launch
owner instead of killing the only replacement at the handoff deadline. A live
child that exceeds the cold wait remains running and yields its PID/log path
with an ownership-unconfirmed pending error. This proves only that this launch's
child has not exited: a busy lock may belong to a competitor, and a free lock
does not prove the child cannot acquire it later. Successful metadata validation
is still required before attaching. Explicit cancellation reaps only this
launcher's child; a competing loser is reaped when its single Acquire fails.

`app.New(DeferRestore:true)` constructs the engine and routes without recovering
history. `serveEngine` listens, publishes a `restoring` lease and serves HTTP,
then owns synchronous `App.Restore`; the idle watcher counts recovery as active
work. `Engine.Restore` selects pending conversations from durable turn, panel,
schedule and generation state and the indexed worker recovery evidence.
SQLite maintains open and pending generation pointers and invalidates settled
worker proofs in the source write transaction. A legacy library builds its
generation projection once, committing each conversation separately. A later
rewind or incompatible source edit rebuilds the affected projection. Settled
conversations keep their history on disk until a client opens it. Recovery
progress counts the selected conversations. Runnable work gets one shared
checkpoint/event snapshot. Receipt-only recovery reads the relevant lifecycle
rows. The resumed bootstrap receives the snapshot, the validated identity
of an unanswered human call and both manager correction allowances. The
recovery path records `engine_restore` measurements on the original turn. The
filtered events retain `model_retry` and `max_iterations_continued` receipts across
checkpoints. A new human cap continuation discards the startup snapshot before
reading its new durable allowance receipt; later work does not reuse that snapshot. Running and parked recovery failures are
aggregated as `RestoreFailures`, with failed Trace receipts and `restore.failed`;
other conversations continue. The compatibility `ResumeOrphanedTurns` entry
returns accepted resumptions together with the same typed aggregate, preserving
per-conversation causes. Stop is serialized with each conversation's
restoration. Only after recovery finishes does the scheduler start and metadata
become `ready`. Search embedding backfill starts in its own worker after this
transition. PC and phone show progress; work mutations are gated on both
HTTP and encrypted RPC while reads, drafts, presence and Stop remain available.
Shutdown cancels recovery and waits before closing its store.

A desktop launcher acknowledges a real presence SSE before returning the
window URL, and owns that connection until shutdown, including page reloads.
The URL carries its initial presence id so the frontend does not add a second
desktop client. If that stream drops, the native owner makes at most three
reserve/acknowledge attempts on the same URL, with cancelable handshakes and
backoff inside the idle grace. A hold stable for an idle grace renews this
budget; repeated short acknowledged streams do not. Only the handshake has a
deadline. After ApplicationStarted, exhaustion synchronously records the cause
through the configured desktop logger before queueing Wails Quit. AppKit may
terminate without returning to Go, so reporting cannot depend on Run returning.
Returning platforms retain the typed cause; an early failure returns without
opening a window. Neither path ensures another engine or changes the window URL.
Final idle shutdown rechecks `Engine.ActiveWork`, including parked workers
and restart ownership, under the presence admission lock: a new hold
either prevents the exit or receives `503 engine_stopping`. A launcher retries
only after the original holder is observed gone or its recorded process/start/build
identity changes, even when the replacement reuses the URL. The launcher keeps
the validated record through the handshake, then repeats the complete identity/lease
check within a bounded wait; it never kills an unhealthy holder.

Mac update checks on the desktop and paired phone exclude translocated,
development-cache and renderer recovery copies. The desktop checks before
consulting its offer cache. After reading release metadata, the installer
checks the bundle path and its resolved destination again before creating
a lock. A temporary copy never selects another installation to replace.

Desktop update installation is locked by the actual Mac bundle or Windows
executable across
engines with different data directories. The stable filesystem lock covers
download, replacement and native launch/rollback; a successful installation
keeps it until the old engine exits. Old-bundle cleanup owns a unique backup,
so a later installer cannot lose its rollback copy. `POST /api/update` remains
the installation result; while it is pending, the frontend polls the read-only
`GET /api/update/progress` snapshot for downloaded bytes and installation stage.
An unavailable progress read leaves the installation running. A failed install
retains its confirmed version for a direct retry.

A Mac or Windows update can start from a paired phone while a local window
has an outstanding check or visible offer. When native launch succeeds, the
old engine reports `restarting` on cached and fresh checks, including checks
already in flight. Opening an existing offer reads local progress. A busy response alone does
not establish a restart because a different engine can hold the lock.

The installed Mac engine shares one `internal/update.Service` between the
desktop HTTP handlers and the paired phone's `HostService`. The latter owns
the confirmed job across phone disconnects and holds the engine against idle
exit while installing. The Mac resolves the asset, verifies the ZIP and staged
app, then records the installed executable's version, device and inode in the
private job receipt before asking LaunchServices to open it. The new shell
uses the existing engine handoff and startup recovery. A status read can
commit completion only on the matching ready engine. On Windows the same service admits a single desktop confirmation through the
existing update route using local-origin admission. It binds each offered
version to the official asset and digest. The desktop and phone share staging,
target exclusion, a hard-link backup, same-handle publication and launch. The
replacement engine reconciles the private desktop restart receipt after
restoration. The outgoing engine projects accepted launches from either entry
through the same read-only update APIs. After one minute it shows a manual
reopen instruction while retaining the lock for a later handoff. Linux uses
its independent supervisor and phone-verified trial.

A headless `web` shell (`--no-open` or browser opening disabled in config)
holds a counted `web` presence through the same acknowledged HTTP handshake and
bounded reconnection code as the desktop shell. Readiness follows that hold;
recovery exhaustion fails the waiter, and signal shutdown joins its presence
owner without stopping another client or turn. A browser-opening web shell
continues to rely on its tab's presence.

Both graphical shells load the **same** `http://127.0.0.1` origin, so there
is exactly one implementation of uploads, downloads and the live event stream.
Traffic lights follow the window (`?shell=desktop` or the native bridge), not
the server mode string, because that mode is `engine` for every client.

On Windows 11, WebView2 sends the rendered sidebar RGB colour and a revision
to `internal/desktop` at startup and on theme or forced-colour changes.
The shell checks both origin URLs and applies only newer revisions on the UI
thread. DWM uses the system default caption colour in high-contrast mode.

The macOS desktop shell limits overscroll on `html`, `body` and `#root`.
Content panes retain their own scroll areas. The health check reuses one inert
canvas along the top edge and needs no native cover view. When the window is
visible, the same check also samples the process's own presented frame via
ScreenCaptureKit. A flat body below the top control band fails the probe even
when WebKit's snapshot succeeded; a missed, hidden, or refused sample does not.
Recovery then uses the existing one reload and successor
window. That decision is `models/desktop/RendererRecovery.tla`: a flat body
is not healthy paint, an unknown capture is not blank, and the one reload
precedes a bounded successor only while the window is in front.

```mermaid
flowchart LR
  subgraph shells
    Desktop[internal/desktop<br/>wails3 window]
    Browser[zwai web<br/>browser]
    TUI[zwai tui]
  end
  subgraph frontend [frontend/ React + shadcn]
    UI[App shell / Sidebar / Transcript / Composer / Terminal / RightPanel]
  end
  subgraph server [internal/server gin]
    REST[REST + upload + download]
    SSE[SSE per conversation, seq replay]
    PTYWS[WebSocket PTY /terminal]
    Static[frontend.Load: disk dist or embed]
  end
  subgraph engine [internal/engine]
    RT[runtime per conversation<br/>turn / steer / preempt / interrupt / resume]
    Bus[event bus: seq, persist, broadcast]
    Acc[accumulator: notifications to events]
  end
  Swarm[swarm library, repo root<br/>manager + sub-agents]
  Tools[internal/tools<br/>eino-tools per workspace]
  Pool[internal/provider<br/>OpenAI-compatible / scripted mock]
  Store[(internal/store<br/>gorm + sqlite)]
  Cfg[internal/config<br/>config.yaml]

  Desktop --> server
  Browser --> server
  TUI --> server
  UI -->|fetch| REST
  UI -->|EventSource| SSE
  UI -->|WebSocket| PTYWS
  REST --> RT
  PTYWS --> RT
  PTYWS --> TermPkg[internal/terminal]
  RT --> Swarm --> Tools
  Swarm --> Pool
  RT --> Acc --> Bus --> SSE
  Bus --> Store
  RT --> Store
  Cfg --> Pool
  Cfg --> Tools
  Cfg --> RT
  Mem[internal/memory<br/>MEMORY.md + skills/]
  RT -->|prompt sections + tools| Mem
  RT -->|done or error with human requirements| Review[review: one reviewer agent]
  Review --> Mem
  Review --> Bus
```

## Manager scheduling reports

For a scheduled check, `manager_answer_buffer.go` tracks whether the final
manager request offered tools and the reply omitted structured calls. Before
preparing an answer or checking its claims, `scheduled_tool_prose.go` checks
that reply for unquoted call markup. It never turns model text into a command.
The original output and message ID stay in a `scheduled_tool_prose_rejected`
Trace event. Live delivery and client replay carry the identity with empty
text. History queries exclude the diagnostic. The manager removes rejected
prose from its next input while retaining real tool receipts. It records
`model_retry` with reason `scheduled_tool_prose` before one correction in the
same turn. Pending human guidance can supersede the output before that
correction. Trace keeps the diagnostic and the allowance stays available.
The allowance survives restart and is independent of empty replies and claim
verification. A repeat after the correction ends the check with an unread error.

For a normal scheduled final without execution evidence,
`internal/engine/scheduled_result.go` adds a question to the same isolated
answer policy. The input includes the scheduled task and the candidate
messages. A finding, unchanged state, blocker, progress report or reminder
can fulfill the request entirely in text. The host never scores language,
length, similarity or wording. Only the explicit `preamble_only` verdict
with no concrete current scheduling claim rejects an announcement that
contains no result. A policy error cannot establish that verdict. The
candidate stays private, including raw Responses output, and the check ends
with an unread `scheduled_preamble_only` error without a manager retry.
Recorded tool results, reports, worker progress, history reports and
iteration limits retain their existing paths.

`internal/store/scheduled_preamble.go` uses the predecessor recorded when
each recurring fire is claimed. Only the current active owner can extend a
consecutive count. The third confirmed error pauses that schedule in the
same transaction as the count update. A busy skip leaves the link alone.
A different outcome breaks the streak. Resume, rearm and edits affecting
execution detach the previous owner. No text or wall-clock ordering is used
to recreate these links. The count and pause precede worker retention so
that a paused wake cannot keep workers alive by itself.

Manager prose admission for scheduled-work claims lives in
`internal/engine/schedule_answer.go` and `manager_answer_buffer.go`. Successful
arming tool receipts include an English and a Chinese confirmation rendered by
the engine. An entire final that exactly matches one confirmation can reuse
the current turn's unique durable manager call and successful result. Repeated
call or result IDs use classification. The engine
matches the schedule ID and owner, then renders the active row again to check
the exact scope, cadence and next run. The same publication transaction rechecks
the row and turn ownership. A changed row with a matched receipt uses the
existing schedule-evidence refusal. Other finals, arbitrary report findings,
and prose backed only by legacy receipts go through the tool-free policy call,
which classifies assertions by stance, time and attribution.
Only affirmed, current, assistant-owned assertions enter schedule verification;
denials, status-only reports, relayed human prohibitions and ended/cancelled
historical waits do not assert an armed wait. The classifier is asked to return
only concrete app claims. It omits observations about explicitly identified
external operators, including from a mixed passage whose app claim still needs
verification. A literal quote copies contiguous candidate text verbatim. An
indexed quote reconstructs the same text from the original message. An explicit
destination requires a witness inside that quote. Missing or invalid
classification fields retry the original candidate as malformed output.
After that structural validation, an item without any schedule ID, delay,
interval, cron or next-run time does not enter matching and cannot reject the
answer by itself. Concrete claims still require persisted evidence.
Scope can be `thread`, `independent`, `unspecified` or `external`. For an
application claim with no stated destination, the classifier uses
`unspecified`. Cadence alone does not identify a destination. A `thread` or `independent` scope
needs an exact `scope_quote` from the claim's passage, and a claimed schedule
ID must occur in that passage. If a classifier still returns an external item,
the decoder requires its exact candidate quote, the external operator's
verbatim `scope_quote` inside it, and the absence of an app schedule ID.
The policy request carries candidate `messages` and `now`, plus
`scheduled_task` only when the result question applies. The optional
Decisions prefilter then screens both possible claims and preambles.
Only chat extraction can provide the verdict. After a persisted
invalid result, the next chat extraction can also carry a complete bounded index
of the candidate's sentences in `sources`. References select an inclusive range
within one original message. The destination range must be inside the quoted
range. The request never carries a schedule inventory. Decisions screening and
candidates beyond the index limits omit the index. Code checks an
explicit ID against the persisted object together with any explicitly stated scope. Without an
ID or explicit scope, a concrete claim must have exactly one object satisfying all
state, cadence, time and ownership requirements. Multiple matches refuse with
`no_matching_schedule` and `unmatched.mismatched:["ambiguous_identity"]` through
the existing one-correction path. Its correction requires an existing ID or
removal of the assertion and forbids scheduling again to justify the prose.
An explicitly separate job cannot be supported
by a thread wake. These checks do not arm, replace or repair a schedule.
The classifier still interprets prose; these structural checks do not prove
an external model's semantic accuracy. Code checks eligible claims against
persisted schedule rows, current state and turn ownership before publishing
the buffered text. `delay_s` specifically asserts a one-shot wait; an equal
`every_s` interval cannot support that cadence. A stated next-run time must
remain strictly less than one minute from the current persisted time; omitting
the time does not invalidate an otherwise supported claim.
`schedule_answer_pending.go` first stores the candidate's
original identity, pending events, final answer and transcript in the private
`pending_schedule_answers` table. Its transaction-assigned per-turn ordinal
defines candidate order independently of wall time. A newly saved answer
keeps only its latest full transcript, compacting prior answer payloads in the
same transaction. Deferred answers retain their unpublished content with only
the old transcript removed; distinct report receipts remain until the turn finishes.
Classification requests use `provider.WithIsolatedRecovery`: they neither
wait for nor update the shared origin gate, emit provider cooldown observations,
or receive the HTTP adapter's implicit header-timeout reconnect. Each request
still uses the complete configured response-header and body-idle budgets,
without an extra total deadline. Both predicate and extraction requests
preserve typed HTTP status. A 403 or explicit content filter immediately
defers that candidate with `last_failure.code:classification_blocked` and
zero wait. The policy recorder removes untrusted error text before Trace
persistence. The pause carries a closed detail through planned replacement.
A cold start can recover it from the matching candidate and attempt in the
startup snapshot. If the engine exits before writing that receipt, a
deferred candidate with a positive attempt count, both counters cleared
and no retry timer still records a refusal. Recovery keeps any checkpoint
refusal detail and otherwise uses the generic refusal. An ordinary turn
with no outstanding workers ends blocked, even if a previous engine
checkpointed a Continue prompt without a reason code.
Other request failures (`classification_unavailable`)
and malformed output (`classification_invalid`) retry only the original
candidate with persistent 5/10/20/30-second capped delay. The private row keeps
separate consecutive request-failure and invalid-output counters; each kind
resets the other counter. The index is rebuilt from the same private candidate
when an invalid retry resumes after restart. Local storage/configuration
failures have distinct codes and do not consume either classifier budget.
Both this classifier and the wake-permission classifier think at
`swarm.policy_reasoning_effort`, independent of the conversation's level; an
empty setting sends the background default `low` through
`Pool.AuxiliaryModelBuilder`, whose single no-effort retry on HTTP 400 serves
endpoints without reasoning control. A `no_matching_schedule` refusal records a
structural `unmatched` diagnosis in its `model_retry` receipt (claim scope,
whether it claimed a new wait, which cadence fields it stated and their `delay_s` / `every_s` numbers, how many
active in-scope rows existed, the closest row's failed requirements and its own
numbers), never the claim's words.

After three consecutive classification request failures, three consecutive
invalid responses, or six total attempts on the same candidate, it becomes
`deferred` durably and its unpublished text remains private. The retry time,
both counters and decision save atomically; `model_backoff` records `wait_ms:0`
and a closed `detail` of `unavailable`, `invalid` or `attempts` for the limit.
The final invalid attempt has its own zero-wait receipt before deferral.
Invalid attempts carry only a closed validation-reason `detail`, with raw
decode errors, model output and quotes kept private. Desktop and phone retain
invalid attempts and the invalid-budget deferral in Trace, outside the chat.
This decision does not establish a false schedule claim or consume its
correction allowance.
The same turn, Registry and workers keep their identities. An executable goal
or active same-thread wake permits the next manager work slice with real tool
receipts. A scheduled check without a real tool receipt or explicit report
instead waits for human Continue or Stop after deferral. This rule also
applies to a restored deferred answer. An ordinary turn whose final candidate exhausted consecutive invalid
responses uses its actual tool receipts for a tool-free rewrite in the same
turn. The rewrite drops superseded private prose and answer markers from its
input, including legacy checkpoint history. It retains reasoning, Responses
replay items and tool receipts. The replacement goes through ordinary answer
admission under its own candidate identity. If verification still cannot
complete, the host can publish a fixed message that reports the scheduling
check failure and the unpublished final. An exhausted request-failure or
mixed-attempt budget retains its existing Continue/Stop pause. A blocked
check uses the same pause for ordinary turns without an executable owner. A reached manager
cap uses the ordinary cap path. Stop cancels a request or wait. A human steer supersedes the private
candidate and continues with actual receipts.

An otherwise empty scheduled check can request one correction in its original
turn. The manager saves the `scheduled_no_activity` receipt before sending the
corrective model request. Replacement reads the same receipt from the existing
restore snapshot. A failed receipt write ends the check with the storage error,
and a restored empty reply with a spent allowance retains the original run's
error and unread state.

A confirmed unsupported scheduling claim still gets one correction in the
same turn. Its durable `model_retry` receipt preserves that allowance across
restart; another unsupported claim fails explicitly. Removing the claim lets
the corrected answer publish. Correction includes structured facts from the
closest eligible current row and current owned schedules supported by this
turn's successful arming receipts: kind, cadence type, all cadence fields,
next-run time and whether this turn armed it. Receipt-supported thread facts
remain visible when the claim incorrectly describes an independent job.
Corrections do not require another scheduling action merely to justify prose.
A `no_matching_schedule` terminal error does not
mark a standing objective externally blocked or overwrite its block reason.
Automatic goal continuation retains its existing budget and stops after three
consecutive same-objective ordinary-pursuit failures of this class, with a distinct durable
`goal_capped` reason instead of `goal_blocked`. This goal-level cap is separate
from each turn's one correction and survives engine replacement. Before a cap,
success, cancellation, another error class or a new human turn during unpaused
pursuit breaks the streak. Once capped, ordinary PC/phone sends answer only their
current request, retaining the pause, automatic-turn count and original failure
diagnostic. Explicit Start / HTTP `goal_resume: true` / phone `resume_goal`
resumes pursuit and resets its budgets; setting/clearing the goal also resets the
failure budget. Manager reopen does not. Failed scheduled checks retain their future-wake ownership instead
of immediately starting another goal turn. `internal/store/goal_cap.go` commits
the cap and reason event atomically after rechecking the goal, automatic count
and latest turn. Unknown budget evidence pauses with a distinct recovery-state
reason; failed persistence never grants another automatic attempt.
The retry notice records the completed correction request; a terminal refusal
has its own row and no longer reads as an active verification wait.
Unreadable private state, correction receipts or failed storage writes also fail explicitly instead of
pretending recovery is durable. `model_backoff` and classifier LLM records
belong to the original turn's Trace; private candidate prose is not a public
event, ordinary history or compaction input.

`report_admission.go` commits the requested scheduling action and saves its
private findings plus original tool-call receipt before returning
`report_pending:true`. Verification runs outside the global goal/wake lock
once the manager yields. Repeating an active interval already armed by this
turn preserves its deadline. A different interval, cancellation and the
first rearm of a consumed one-shot still follow the schedule mutation path.

`schedule_report_loop.go` tracks successful report-only tool batches in the
manager answer buffer. Under the goal/wake lock, an exact match on trimmed
ordinary findings with no new action can acknowledge an existing pending
report. A new call ID gets a `duplicate_of` receipt and keeps its own tool
events. A restart can seed the first batch from owned pending receipts
only at the uninterrupted end of the resumed manager input.
The buffer counts successes only after private persistence or receipt reuse.
After a repeated submission or four consecutive successes it lets the
entire batch finish, then yields before the next manager request. Registry
history has already captured the tool results and delivered any new steer.
A steer, another tool or a failed batch allows the manager to continue.
Structured history reports retain their separate source checks.

`schedule_report_backlog.go` also handles pending work from earlier
versions. A pair of otherwise matching candidates triggers one ordered
read of the turn. Grouping requires consecutive complete manager calls
with identical arguments, matching successful receipts, equal findings
and the same committed rearm identities. New work, conflicting evidence
and a follower with prior attempts delimit groups. Verification uses
the first row's retry budget. A successful group admits one public event
and all original decisions in the existing transaction.

Each distinct report is an independent publication candidate. Confirmed schedule
mismatches reject that report while the remaining reports are still checked.
Verified findings publish even when another report or the later final answer
contains an unsupported concrete schedule claim. Findings containing such a
claim remain private. A committed rearm remains effective in either case,
and the turn still has only one manager correction.
A definitive report mismatch leaves a separate complete final eligible for
its own verification. The final must appear in the classifier input. Its
valid findings, including a claim supported by the committed rearm, can
publish without another manager round. An unsupported or missing final still
uses the existing correction allowance. Report storage or verification
infrastructure failures retain their blocking or deferral policy.
Restoring that saved receipt settles the original call without executing
its scheduling action again. The action and private save are separate commits:
if saving fails after a change, the tool returns `answer_storage_failed` with
`action_committed:true` and `report_published:false`, retaining a schedule ID
when available. A crash between those commits has unknown effect and requires
checking current state before retrying the action. This is not an all-window
exactly-once guarantee. `schedule_answer_restore.go` reads the latest
answer's decision and restores its workers before deciding whether the manager
may run; a rejected latest candidate cannot revive an older answer. Recovery
first verifies an eligible pending candidate. A deferred candidate cannot
reclaim execution or replace a newer checkpoint with its old transcript.
Legacy retry state derives both consecutive counters only from a contiguous
same-kind suffix of that candidate's durable classification receipts ending at
its saved attempt; origin waits and missing attempts cannot prove the budget.
Legacy unavailable receipts need no `detail` and retain their prior meaning.
An already exhausted consecutive or total budget defers before another model
request. Admission atomically writes public events, replay messages and the
accepted candidate state, so an already accepted candidate is not broadcast again. Thread/project deletion and rewind
remove private candidates in the same transaction as their owners. A terminal
turn commit clears its candidate payloads and retains lightweight decision
receipts; a failed commit preserves the full recovery payload. A private
candidate alone does not fabricate a planned-handoff checkpoint. Public
handoff checkpoints serialize a copy of manager history with pending prose
removed, including provider-owned Responses text. Accepted history, tool calls
and reasoning remain; filtering does not mutate the original private history.

## Ordinary turn completion

Set and Edit commit the current objective, verification mode and timeline
event in one write. Edit reads the current state during that write so an edit
which races with completion reopens the revised objective. An app goal set
with `/goal --verify "<command>" <objective>` carries a human-selected local
check. `complete_goal` accepts the prior `exec` call ID
after the manager collects delegated work. The executor requires a batch
containing only `complete_goal`. Publication of that call's Trace row can
follow completion. The completion transaction checks the stored revision and exact current-turn manager call and result,
checks the full command, default working directory and successful terminal
exit, and refuses if another tool action or a durable Stop followed. Open
goals use terminal `exec` with the existing managed-session admission rule.
When a manager command qualifies for a sleep polling rewrite, the tool checks
it against the current goal and preserves the exact registered check. A failed
lookup refuses the potential rewrite before starting the shell. The completed
goal and the result's call ID and event sequence commit together. The
transaction uses the recorded result without invoking a command or model.
Ordinary active app goals expose a separate `record_goal_progress` manager
tool. The initial prompt asks for acceptance conditions covering the entire
objective. The latest snapshot is read from `goal_progress` after the
thread's durable revision boundary and injected as observations without
reusable call IDs. Conditions can be appended and counts raised. An edit
starts a new version. The store checks the counts, evidence, optional
same-turn receipt references and last local execution. An immediately
complete first submission requires a receipt per item. A manager cannot mark
everything ready or complete while the registry has running or uncollected
work. A later, standalone `complete_goal` checks the committed ready result,
same goal and turn, Stop, intervening work and wake conflicts before writing
the completion reference. Descriptive evidence remains a model judgment.

A progress snapshot may refresh the prompt of the claiming manager's own
continuing thread wake if its original prompt still matches. The new step
and snapshot commit together. Explicit titles survive. A generated title
falls back to the new instruction and an older title response cannot replace
it. A consumed one-shot carries the step only through its actual rearm.
Human and independent schedules keep their original instructions.
An open verified goal projects its pending, failed, passed or stale check
from the bounded durable tool window of the latest turn. It uses the same
manager, command and workspace checks as completion. A later tool action,
processed Stop or terminal turn invalidates the recent passing result. A
revised goal starts with pending verification. Live projections are bounded
by the delivered event sequence. The conversation snapshot and watch ready
recover the indicator on reconnect. SSE uses a transient `goal_verification`
frame. Pairlink carries the projection on watch status.

The completed-goal transcript expands the persisted receipt. Desktop and Web
load its referenced tool result from Trace on demand. A phone tap uses the
completion event identity to read the matching command and output through
sealed file chunks. The host checks the completion and referenced result in
one read transaction on each request. Event-text clipping can omit the summary
while keeping the committed result reference.

`prompt_goal_worker.go` identifies the last automatic goal continuation without
an active same-thread wake. Its prompt requires collection before yielding rather
than promising another automatic turn. `worker_completion_wait.go` binds typed
waits to a wait ID and exact generations. `settlement_wait.go` observes completion
without consuming results. The durable `workers_collection_resumed` event is
distinct from human continuation, and restart checkpoints retain its budget and
original wait. That receipt and withdrawal of the in-memory waiter commit
before the runtime lock is released. A decline arriving after the receipt is
refused and is not stored, so one wait cannot carry both terminal receipts. PC and phone render the wait reason separately from iteration caps.
The durable `workers_collection_declined` receipt remains diagnostic control
data in Trace. PC SSE, initial history and older-page reducers settle only its
matching wait without rendering the receipt JSON; phone history also keeps it
out of chat. Its worker snapshot records the decision time and cannot revive
a stopped worker when cleanup, terminal events or cancelled finishes arrive.

`internal/engine/worker_completion.go` checks delegated work before admitted
completion prose is published. `Registry.PendingAgents` includes both running
workers and finished results that the manager has not collected. Actual
`wait_agents` results and explicit `close_agent` decisions settle the exact
worker generation; a timed-out wait or an old generation's result cannot settle
a later resume. Closing finished work acknowledges discarding its result and
retains `already_finished`, rather than reporting a new cancellation.
With `wait_agents(until_event: true)`, a manager waiting on a live worker can
observe that worker's completion channel and the manager inbox together.
Queued human steering and worker messages wake the same tool and the next
model boundary consumes the inbox. Already collected results that remain in the
live roster do not cause a wake while a listed worker is still running.
An explicit observation deadline, turn cancellation and worker watchdogs
still apply. Existing progress pulses keep the desktop view responsive while
the event wait is active. The manager middleware admits the exact selected
wait result and settles its generations with the corresponding history
entry under the Registry lock. An interrupt that replaces a prepared result
leaves that result available for collection in the same turn.
The gate applies to a manager's natural completion. Exhausting a ReAct slice
is not that attempt; resource limits and externally completed or blocked goals
retain their existing termination boundary rather than gaining a collection pause.
Human preemption and existing scheduled-check completion eligibility precede
collection admission. An empty failed check keeps its original error/ownership
semantics and cannot be converted into a worker-collection pause.

In an ordinary interactive turn, a verified manager update can be published
while a successor is running if real, paired manager tool receipts first show
a terminal `wait_agents` result and then a successful explicit `resume_agent`
for the next generation of every pending worker. The answer and its
`worker_progress` receipt commit together. Each successor can authorize one
update and remains pending in the original running turn. The manager wakes on
completion or human steering, then still owes a real collection or explicit
close before finishing. Stop cancels the original registry. A restored accepted
progress row cannot supply a terminal answer. A successful candidate check
after a retry records `classification_recovered`; PC and phone retire the
earlier waiting notices for that candidate while Trace retains the receipts.

Without a currently executable goal or active same-thread wake, an early final
is withheld and receives one same-turn correction with the original worker IDs.
`model_retry` reason `workers_uncollected` durably records the consumed allowance
and IDs in the original Trace. A second early final uses a typed worker-collection
pause while the turn and
worker requests remain live. If all pending entries are known running generations,
the engine may wait for that exact set to finish and durably consume one automatic
wake per turn. It then continues collection without renewing the correction
allowance; actual wait/close receipts are still required. Finished uncollected
entries, changed/unknown identities or an already consumed wake require human
Continue/Stop. The last automatic goal continuation, with no active same-thread
wake, is the exception for known running generations: `goal_worker_wait.go`
waits for that exact set and re-enters the manager after each resume. The wait
writes no `max_iterations`, `workers_collection_resumed` or human card, and it
does not consume the ordinary wake. Finished or mixed debt on that turn still
uses the one correction and human pause. Recovery of an already-open human
pause for the same running generation appends only `max_iterations_continued`
before waiting; that receipt does not renew the ordinary wake.
`models/lifecycle/GoalFinalWorkerWait.tla` checks the decision.
Ordinary iteration pauses remain human-only. Continue allows one
further attempt but does not renew the automatic wake; Stop or declining cancels.
Checkpoints and event
replay retain collection state, the allowance and an existing human pause across
restart. Legacy finished rosters without generation identity remain historically
finished; legacy running work still requires collection. Ownership is reread
after scheduling policy verification, so removing
the last owner during that request cannot authorize stale parking. This fresh
check is the completion-gate decision point: an owner present then permits
yielding; later explicit revocation retains the existing worker cancellation
and finalization boundary, without rolling back published prose. Valid goal
and wake parking continues under the existing ownership rules.

## Composer durability and renderer recovery

The engine owns `composer_drafts` and scoped `composer_draft_blobs`. A browser
origin is not a persistence identity: restarting the engine may change its
loopback port. A snapshot transaction saves text, quotations, attachment metadata
and new original bytes under `thread:<id>`, `new:<project-id>` or `new:home`.
Each quotation is a `{ text, note? }` annotation. The note is persisted with
the snapshot, paired immediately after that quotation as `<selected_text_note>`
on the shared PC/phone wire format, and restored by resend and history editing.
The phone does not add a separate note editor: it renders notes received from
the PC and keeps them when the overall request is edited. Side-chat previews
prefer the overall request; without one they extract notes in order within the
bounded 4096-character preview, without changing the original event text.
Desktop and Web enter a new draft by closing the previous conversation's
stream and clearing its active selection. Reopening the same draft reuses
its text, attachments and optional model preferences. On first submission,
`createDraftThread` flushes that scope and sends its project and model choices
to `CreateThreadWithSelection`. The engine validates and stores them in the
initial thread insert. The returned ID belongs to this submission even if
the reader has since switched away. Only the current visit can take focus.
Revision CAS and versioned empty tombstones reject delayed writes from an old
page. Existing immutable attachment IDs avoid copying large files on each
keystroke. Sending freezes the target, flushes the draft and records `sending`;
only a server acknowledgement clears that version. Lost acknowledgements retain
an uncertain snapshot, with no automatic retransmission. First-send migration
retains the source until acknowledgement so an older native context remains safe.
An inactive session releases its saved attachment cache and preview URLs when no
subscriber, operation or pending write owns it; returning reloads the original
bytes from SQLite. Dirty, conflicted and sending sessions retain their ownership.

`internal/desktop/recovery*.go` runs outside WebContent. A same-origin main-frame
challenge must return after two animation frames. The controller then requests a
WKWebView snapshot of the view. A three-CSS-pixel edge encodes the
first 128 bits of the challenge's SHA-256 digest in adjacent red/blue pairs
at alpha 2/255. The adapter samples 256 positions across the actual view.
At least 112 pairs must have the expected sign and a red-minus-blue difference
of at least two levels. This tolerates local interference while binding the
sample to the full challenge. A 480×270 nearest-neighbour sample of the same
image must also show opaque content with contrast below the control band.
Only a verified request can renew health or
acknowledge a successor, even if window capture times out. The edge proves
its own paint, not a refresh of every content layer. A
deadline first requests one reload, then invokes the launcher's attach-only
successor path. `cmd/zwai/desktop_recovery_darwin.go` holds engine presence,
checks the original lease identity and launches a private immutable app copy.
The inherited pipes carry the cumulative attempt budget and require ready,
commit and committed before the old window quits. After sending the private
handoff, the parent observes its exact child's native registration within the
same deadline. On the native main thread it rechecks the child's kernel birth
and executable identity, its own foreground window and cancellation before one
activation request. On macOS 14 and later the parent yields activation to that
child before requesting cooperative activation; older systems use the parent's
targeted activation request. User app switches, hidden/minimized windows and
cancellation prevent the request. Focus observation is cancelled and joined
on renderer readiness, child exit or caller cancellation. It does not
acknowledge health or extend
the deadline. Bounded native guard and activation diagnostics neither add
journal phases nor establish that the OS actually activated the window. An
observation error records a safe warning while the original Ready/exit/context
protocol determines the outcome; it cannot replace a user close with retry.
This follows Apple's [cooperative activation model](https://developer.apple.com/documentation/appkit/passing-control-from-one-app-to-another-with-cooperative-activation?language=objc):
the active parent grants permission before requesting activation on the child's
behalf; the system still decides whether to honor it.
The replacement preserves
engine, turn and worker identities; it cannot perform engine handoff or restart
task work. Sleep/focus changes reset observation grace, not the failure budget.
If a successor fails while an attempt remains, the original window resumes
probing after the retry delay with fresh observation grace. Only a new failed
foreground probe can justify the next replacement. That probe's health deadline
and diagnostic age start at its actual dispatch, so a queued tick cannot shorten
the interval. Startup grace and the reload deadline remain fixed. Activity changes discard
stale probe evidence, and ticks accumulated during launch cannot spend an
attempt. A final failure ends recovery and shows the native error once.
Normal exit does not restart the shell. Local diagnostic journals are bounded;
attributed recovery events enter the existing one-turn Trace path.

Before an automatic reload/replacement, the controller reports its last probe
boundary and age using the same diagnostic path. A successor waiting for its
first paint reports unresolved probe boundaries during the existing wait, so
the shared journal can record them before the parent's deadline. Recovery
ownership still requires commit. Callback absence is distinct from a pending
snapshot, capture error, unverified WebKit image and a blank presented body. Lease failures keep
`ErrUnreachable` while exposing only safe HTTP categories, status and elapsed
time. Parent prelaunch, successor attach and post-ready precommit validation
have separate error prefixes.
The existing asynchronous reporter does not guarantee that enqueueing has become
durable before reload. Neither a lease error nor a missing callback identifies
the renderer's root cause.

Location attribution is separate from the paint probe. After publishing
`window.__zwaiRecoveryAttribution`, `installComposerRecoveryAttribution` emits
`zwai:recovery-location` synchronously when its thread/turn/project/draft-key tuple
changes. The event carries no content or detail payload. Draft save/revision
changes keep the global attribution current without emitting another location
event. The native-injected bridge reads the current tuple on installation and
on subsequent events, binds it to its session/generation, and replaces its old
listener when that identity changes. Native validation also requires the
current window and same-origin main frame; no draft text or attachment crosses
this bridge.

An active thread owns its route through thread ID and draft key. Its project is
derived only from that thread's metadata; a loose or not-yet-listed thread never
inherits the sidebar's previous selected project while detail loads. Only a new
conversation without an active thread uses the selected project.

Document identity is also explicit. Native increments an internal document epoch
before requesting Reload. The first same-origin probe in a JS world pins its
session/generation/document stamp before checking whether the root has mounted.
A later probe with a new epoch cannot rebind that old world within the same
session/generation; only the new document's new global can claim the new epoch.
Native rejects queued location messages carrying the old epoch. Changing the URL
or matching its recovery query is not proof that a new document was created.

`internal/desktop/recovery_location.go` retains that independent location rather
than letting an older paint response overwrite it. One native `SetURL` reload
updates only the recovery-scope query fields on the original URL, preserving
the origin, PID/presence and other query fields and fragment. An explicit
initial/reload recovery scope remains expected until the page publishes its
matching selection; bootstrap Home or another scope cannot replace it. Once
matched, deliberate user navigation to Home is valid again. Matching invalidates
any previous challenge/capture and requires a new response and snapshot. Location
notifications neither acknowledge health nor renew startup, reload or replacement
deadlines. Browser URL-routing and injected-script tests exercise these boundaries;
they do not accept the formal installer's native fault recovery (Issue #110).
The reporter accepts a bounded queue without blocking the health controller.
Closing it excludes late producers, cancels the in-flight HTTP request and
drains already accepted rows locally without starting more Trace requests.

Checkout re-exec bundles live under
`~/Library/Caches/zwai/bundles/<executable-sha256>/FOFA One.app`. Per-hash locking,
temporary construction and atomic publication prevent another `go run` from
overwriting or re-signing an executable already used by an engine/window.

## Voice input and spoken answers

Voice is an independent request service (`internal/speech`), not a chat turn or
tool. The PC alone persists `speech.input`, `speech.output` and bounded resource
limits. The voice sections in Settings → Models or Speech use the safe readiness
snapshot published through HTTP metadata and Pairlink `speech_config`/catalog.
Gateway mode enables each resolved account voice role by default. A saved
direction-specific opt-out survives reconnect. LOCAL and personal voice use
their own enable switches. Input and output each project their resolved
account-origin or PC-local route; editable Gateway defaults bypass PC audio RPC
on the phone just as managed roles do. Same-named personal bindings stay on the
PC, and old phone snapshots retain their legacy route.
The pool resolves Gateway `transcription`/`speech` roles separately from the
conversation profile alias; local voice selects its own provider/custom model.
PC renderers use same-origin `/api/audio/*`, keeping credentials in Go.
Conversation voice captures the selected source for the action. The PC passes
the conversation and expected source on each segment. A changed selection
refuses the stale segment. The phone uses its own credential and resolves both
the role and the endpoint on the same source. Settings previews remain separate.
In a paired account conversation, the PC's model policy identifies its
selected preset or original catalog. With the same pairing account, origin
and Mobile device, the phone resolves that catalog to the ID in its own
Gateway bootstrap. The phone validates a matching role model and any inherited
parameters against its own capability and catalog.
The PC and phone render editable parameters from the selected model's authorized
audio declaration. Fixed values and gateway caps still govern requests. PC
capture format, timeouts and client limits sit under collapsed Advanced settings.

The phone owns its dictation switch and remembers an explicit computer
choice per pairing and account. In paired conversations, automatic input uses
the phone Gateway before a ready computer. A PC input opt-out does not gate
the phone's Gateway. Playback keeps the PC preference check. Account direct
Chat has no paired speech host. Each recording pins the selected service.
Only an explicit one-time choice can send a failed computer recording to
the Gateway. Recheck the destination limits and authority before upload.
Gateway execution uses the phone's own current Mobile session
against the matching Gateway's ordinary `/v1/audio/*`; audio never goes through
the PC in this mode. Its per-PC cache contains no key, token or local endpoint,
is bound to the pairing authority, and permits PC execution only while that
exact PC link is live and its engine is ready.
Changes made on an unreachable PC apply after the next synchronization. Unlink
removes that cache; another PC/account is never an implicit fallback.

Only `pc_local` execution uses the current live LinkPump's private audio staging,
asynchronous model request and bounded audio download chunks. It has one current
upload/job/result, explicit cancellation, replay receipts and idle expiry. Close
seals admission, cancels and joins owned work, then releases memory. Ordinary
RPC and Stop keep receiving during voice calls. No audio enters workspace file
handling, the store or the event bus. These requests do not alter turn/worker,
presence, handoff or event-sequence ordering.

The shared browser recorder owns acquired microphone tracks through cancellation,
including late permission grants. PC/Web Settings displays the system default
when the saved microphone is absent from the device list. Capture uses that
default when the browser cannot open the preferred device because it is missing.
The fallback keeps the saved preference for a later recording. PC dictation
updates the existing durable draft, and phone dictation edits its composer.
Playback extracts Markdown prose,
skips fenced code, and sequences bounded speech segments through one cancelable
player. The renderer chooses the read-aloud language once from the whole prose
and carries that choice through HTTP or Pairlink for every segment. The active
speech model resolves the selected language to one configured `voice`. Phones
calling a Gateway directly resolve it against their own authorized declaration.
Selecting PCM enables incremental 24 kHz mono S16LE playback for PC/Web
and direct phone HTTP calls. The Go service retains model ownership and
configuration/timeout cancellation through the response reader's lifetime and
flushes each chunk. The shared renderer consumes raw PCM or OpenAI speech SSE,
preserves samples across byte boundaries and cancels every queued audio source
with its request. MP3/WAV and PC-local RPC still buffer complete segments.
`models/mobile/SpeechCapture.tla` models final capture/normalization and cancelled
conversion publication; `models/mobile/SpeechPlayback.tla` models paired ownership
across phone catalog refreshes, source draining, complete playback and revocation.
Their safety and fair-progress temporal checks run through `make model-check`,
with known-fault, guard-removal and reachability cases. Real recorder and
HTTP/player regressions bind these finite protocols to the implementation.
Native microphone declarations and packaged-app behavior remain separate
acceptance gates. See `F-148` / `C-048` and [Testing](docs/TESTING.md).

## Official server account models

The official server is the primary model source and the user's own providers are
the second; they meet in one place. `internal/remote/account_models.go` owns a
host component that, once a Gateway device login exists, reads the server's
desktop bootstrap and model catalog with the private device credential and
publishes the result to `internal/provider` as an `AccountSource`. The component
runs in the host lifecycle: it starts and stops with `Host`, refreshes on login,
logout, `Reload` that changed the account and every ten minutes, and seals the
published catalog to the current credential before login or logout returns.
A fetch that observed an older credential does not publish it. It never follows
a redirect with the credential and bounds the response. Its state (`signed_out`, `pending`, `ready`, `no_access`,
`unavailable` plus a reason) is the only thing the UI sees, through
`/api/meta.account_models`.

`provider.Pool` lists the projection first (`source:account`, id
`gateway:<hex>`) ahead of the configured providers. A catalog `model_type` of
`embedding`, `ocr` or `decisions` is not a conversation choice and is omitted
from that list; `chat` and a missing type stay. The full classification is
published on `account_models.kinds` for the settings summary and the embedding
picker. `models.account_model` selects which conversation name a new server
chat starts on. The pool resolves a conversation's
stored id against both, and returns `ErrAccountLoginRequired` instead of falling
back when a stored `gateway:` id has no source. In either mode that refresh also
reads the bootstrap's same-origin third-party catalog and, when the response
enables it, the original gateway catalog. An empty desktop catalog adopts the
third-party catalog instead of reporting no access. Those catalogs are extra
account sources the pool lists only while local mode is signed in. The third-party
catalog (`catalog_group:third_party`) exposes only its conversation binding in
PC and paired-phone model choices: the server's explicit conversation default,
or the `conversation` alias when no default is given. Other functional bindings
remain available to their own callers, even when their transport type is `chat`.
Original gateway catalogs retain their ordinary model-type filtering.
The projection exists only in memory. `internal/config` rejects the reserved
prefix in `models.providers`. `models.default_source` (`account`/`provider`,
migrated from the old default-provider rule) picks which one a new conversation
starts on.
The client has LOCAL and gateway execution sources. The persisted default name
`fofa` remains compatible. `provider.ModelPolicy` projects the active source,
server edit permission and functional defaults. LOCAL preserves signed-in catalogs beside personal providers without applying a managed selection lock. Editable gateways combine their preset with scoped explicit overrides;
managed third-party gateways expose and select only their own preset for new turns.
An already-bound turn or worker retains its original, independently authorized
Gateway source across a mode switch, catalog refresh and restart. Same-turn
human Retry follows that original binding as well. Recovery uses
the durable binding rather than resolving it through the current preset; the
next new turn applies that preset. While startup still has an unavailable
account projection, recovery joins the existing cancellable discovery loop
before resolving its binding. Hidden catalogs remain private authorization
data and do not become new model choices. Revocation, logout and credential
replacement still stop subsequent calls on the old client. Legacy
profile/role bootstrap responses imply managed unless the server explicitly grants
configuration. `models.account_presentation` cannot unlock it.

An auxiliary operation in a Gateway conversation resolves its role on that
conversation's selected source. This covers speech and recognition, naming,
compaction, translation, OCR, decisions and image generation. A binding from
another source cannot replace that role. Preset requests retain third-party
billing. Requests to the independent Gateway source use its own permissions
and quota. Library search uses the effective embedding binding from Settings
for both indexing and queries. A conversation model selection leaves that
binding in effect. A Gateway embedding binding uses the selected embedding
source's own authorization.

For personal conversations, LOCAL resolves titles, manual and automatic
compression, selection translation and input predictions independently of
the chat binding. Explicit functional bindings win, then legacy title or
compression choices. The pool projects the signed-in defaults from the
original Gateway catalog or the preset when it is the only available source.
LOCAL also uses the compression assignment for rolling session briefings,
which can satisfy a fold without a second model call. Managed sessions keep
their conversation-based briefing. Prediction uses the Gateway conversation
capability under its own client binding. An unavailable grant cannot
redirect content to another provider.
When signed out with no override, naming uses the local default model and
the other three features follow the conversation.
Use default removes the functional binding and restores that policy.
Translation, compression and LOCAL titles also offer Follow the conversation
model. This stores `follow_conversation: true` without a provider or model
pin, so signing in does not move those personal requests to a Gateway default.
Account conversations still respect source grants and managed roles.
A title without a conversation uses the default conversation model when following.

Explicit functional bindings live under `models.bindings[scope]`. Gateway scopes
hash origin, source and owner, independently of credential renewal. Missing entries
follow the latest server defaults; restoring defaults removes the override. All
chat/worker/typed model calls validate the policy, including cached builders.
Profile guidance and tool allowlists still apply to that account source only;
the guidance text stays out of meta/settings and is traced only as a length.

Debug mode switching persists while turns and workers keep the model client they
already opened. The write lock excludes new source admission during the save.
The PC refreshes model policy and choices together after the switch. An in-flight
sidebar poll can still update its listing while keeping the newer mode.
An active chat checks its original grant before and after the origin cooldown
and before a permitted HTTP reconnect. It releases its read hold before HTTP.
If discovery was interrupted, the chat requests an immediate refresh from the
existing owner. If the interruption persists, it waits 5 seconds before a second
attempt and 10 more before a third. These waits respect cancellation and
hold no policy lock. Admission rechecks the original binding after each
refresh and wait. Revocation, changed credentials or an
unavailable refresh owner stop recovery. Discovery never replays a model call.
An admitted reply can finish on its bound source while new work picks up the
saved mode. Embeddings hold admission only while resolving a source. Audio,
decisions and legacy fixed-role requests keep their existing holds. Backup,
restore and restart still refuse the switch. `models/lifecycle/ModelModeAdmission.tla`
models this ordering and the sample-then-commit race. Paired phone conversations
in Account mode require a live same-account PC and a ready engine and use its
model policy. Phone-direct conversations use the mobile account's Gateway grants.

`/api/meta.configured` counts a ready account, so a signed-in person is not
shown the setup banner. The desktop welcome (`welcome-gate.tsx`) is gated by
`ui.welcome_dismissed`; `frontend/src/lib/account-models.ts` holds the pure
rules and `use-account-models-sync.ts` refreshes meta and the model list when the
account state changes. The server side is aigateway's
`/client/desktop/v1/{bootstrap,models,chat/completions,responses}`, which accept
the host token on those routes only.

The phone requires sign-in in Account mode. The PC page shows connection guidance
while no selected engine is ready. The phone defaults to the PC surface.
`PhoneSettingsProvider` reads the device-local **Show Chat tab** choice before
navigation. It controls both the waiting and connected headers and whether
LOCAL can open a model directly. The choice never invokes a mode switch,
a Gateway mutation or a PC settings RPC.
The menu and User center open the same `PhoneSettingsSheet`. It uses the
active phone's service catalog, authorization state and live PC route snapshot.
The language subscription updates mounted screens in place. User center and
Device settings both suspend transcript visibility and completion reads.
Closing Models returns to the sheet when it was opened there.
`use-gateway-model-sources.ts` resolves the signed-in account's same-origin
conversation catalogs for both modes. `DirectChatScreen` sends through
`openai-client.ts` using the mobile credential and keeps its history on the phone.
Scan, paste and own-model under Other ways belong to the LOCAL debug mode.
An explicit avatar gesture first switches the currently live selected PC
through `set_product_mode`, reusing `Engine.UpdateConfigForMode` and its model-use
admission. Only the exact acknowledged mode commits the phone preference;
errors retain it, and reconnect/PC selection never replays the mutation. The PC
keeps its own credentials and publishes `catalog_group` metadata for independent
original/third-party model groups. No connected PC means a phone-only preference
change. `use-auto-gateway-pcs.ts` prepares credentials for every enabled online
account PC on fresh and returning launches. `gateway-auto-connect.ts` keeps the
current online selection or opens an available PC once; subsequent background
connections do not navigate. Per-PC issuance and pooled opening are shared with
manual selection, and `saveLink(..., false)` leaves the active PC and its last
thread unchanged. PC lists retain offline entries after online entries.

Chat image generation is a gateway role adapter. The processor resolves the
authorized image model and sends one nonstreaming request per image. The
`generate_image` manager tool and leading `/image` command share that engine
path. The manager can make separate calls within the same interactive turn.
The runtime retains admitted call IDs, trimmed prompts and pending state until
release. A recovered turn with image receipts cannot dispatch again. Stages are
stored by the original turn and call. A completed stage publishes the media
reference after the validated original bytes are saved under the thread's input
tree. New references include a SHA-256 digest of the encoded bytes. Recovery
uses the existing event snapshot and the same media verification as export;
legacy files without a digest are fully decoded. Reconnects replay the card.
Paired phones read the pixels through bounded
RPC chunks. Direct phone chat owns a separate request using its Mobile Bearer
and persists the original bytes in IndexedDB.

On desktop and Web, **Extract text** in a sent image preview makes a
cancellable, tool-free request using the OCR role. The adapter resolves the
role's own provider and protocol and sends the selected stored image. The
result belongs to the open preview. Conversation sends use the conversation
model's visual input path, independently of OCR availability.

A leading `/ocr` takes the media turn path in `internal/engine/ocr_command.go`.
The engine admits the turn with a text-only replay message and display-only
image references on the user event. One isolated recognition call per image
publishes ordered `ocr_page` results. Paired `start` commits the new thread,
turn, input and user event together before consuming staged uploads.
The engine saves the complete transcript before an optional tool-free call
using the conversation selection. Retry reads successful pages by turn ID
and reuses any saved transcript and processing result. Recovery settles
interrupted work without resubmitting it. Paired clients expand clipped
pages by event sequence.
Direct phone chat uses the same page semantics and drops attachment bytes
from local storage and conversation model input.

## Conversation export and explicit sharing

The local server reads a single SQLite snapshot through `internal/store`.
The engine applies steer edits, retractions, quiet-turn exclusions and the
manager message identity rules before forming a text-only
`internal/conversationdoc.Document`. Both downloads and shares select from a
fresh read using the reviewed thread-bound revision and ordered indices.
Downloads are generated locally without contacting a renderer or fetching
message resources. PDF work is serialized per server. A browser downloads the
blob. The native file bridge checks the engine origin and writes only after
a user-chosen save destination, returning a path-free receipt.

The dialog holds selection, account binding and one-time read link in memory.
Opening the local preview makes no sharing calls. The remote adapter checks
the configured account, origin, authenticated bootstrap and sharing capability
before any upload. Confirmed publication submits a fixed projection without
local IDs or file access. The gateway owns encryption, random read-code
reservation, expiration and account-scoped revocation. The public page has no
connection back to the engine. See `F-423` and `C-066`.

## Desktop task continuation

A request to continue another desktop's project task enters the acting
computer's ordinary conversation, including when forwarded by a paired phone.
The manager handles local work directly and delegates cross-host work through
`continue_desktop_task`. The synchronous Eino sub-agent receives the task brief
and uses its own model context. Only its bounded final result returns to the
manager. Source history, listings and fetched file contents stay in the
sub-agent's tool context.

`internal/desktoppair` owns an independent relay-only Pairlink receiver. An
authorized desktop on the configured Gateway can join when normal startup
admits work. The Gateway binds sessions to the authorized devices and account.
The source engine verifies that authority and accepts project, task, history and
file reads. Project and task names resolve uniquely, with archived tasks included.
`internal/peerresource` reads source identity and its recent visible history in
one snapshot. Older history remains pageable through the sub-agent's
`desktop_peer` operations. The sub-agent treats source content as evidence.

Each outbound desktop session uses a freshly dialed connection.
`internal/pairing` waits for Pairlink's `OnLink` callback on that connection
and matches the link instance, peer and session before releasing it to the
first caller. The pinned client can expose a link while discovery is still
writing. Waiting for setup keeps the first RPC behind that write without
reissuing the RPC. Incoming connections keep their own long-lived handlers.

`internal/peerfiles` stages a rooted source file during transfer. The source
service binds file identity and block hashes to the requesting device and a
fresh transfer ID. Each read verifies its blocks and checks that the transfer
is still live. Release and service restart invalidate the ID. The acting
engine verifies its size and SHA-256 before attaching the original bytes to the
current local conversation. The sub-agent uses the permitted local work
tools to produce results on the acting computer. In planning, the specialist
sees only source discovery, history and file listing operations. Its model
schema omits `pull` and the dispatcher independently denies it before opening
a source session.

## Phone remote (pairlink)

Mobile account admission is separate from PC RPC. `gateway-account.ts` and
`use-gateway-account.ts` own the explicit Mobile Bearer device flow, strict
same-origin verification URL, account refresh, heartbeat and revocation. The
Android login opens that validated URL in the default external browser through
the official Capacitor 7 AppLauncher; iOS/web retain Browser. Version metadata
and browser launch acknowledgements each have a fifteen-second cancellable wait.
Late acknowledgements cannot resume cancelled work; ending that wait does not
claim to cancel an already dispatched system-browser operation. The
`GatewayAccountShell` blocks all other phone screens while the account is
pending/rejected; `PhoneApp` retains the independent anonymous/PC UI. Account
bootstrap projects an ephemeral Gateway provider, discovered without storing its
credential among personal endpoints. Provider ID is source identity, independent
of the model name. The direct stream stops if that source/credential disappears.
Gateway control and managed model discovery use the native bridge's preserved
WebView fetch, retaining redirect rejection, credential omission and cancellation
instead of the SDK's native HTTP proxy. A native bridge without that transport
fails closed. Native completions retain StreamBody's existing no-redirect reader;
managed browser completions also reject redirects. Private providers retain their
existing HTTP compatibility path.
The Gateway's account-scoped connect API issues the existing Pairlink ticket and
session ID for the selected PC without a QR. The phone remembers that exact
Host ID/public key and Mobile identity, reuses the ticket on automatic reconnect
without recreating revoked bindings, and never connects all discovered
PCs or sends private provider configuration to the Gateway. The existing
Pairlink encrypted RPC and PC-side model execution remain unchanged.


The PC stays the system of record. A phone never hits gin `/api`. Anonymous
binding uses a QR; an approved account can select an owned PC without a QR.

The Linux release Web launcher offers `host-install` for data without a boot
owner. Confirming permits one sudo invocation to register and verify the
system service. It enables boot recovery before asking the existing engine
for its C-027 checkpoint as the data owner. After the old process exits, the
installer claims the existing exclusive launch guard, rechecks the lease and
records supervised ownership. The system service then starts on the same
data path. A competing standalone launch can win before that claim and
refuse adoption. An enabled unit remains available to retry a failed start.
A running standalone engine needs pidfd for automatic retirement. Hosts
without pidfd can be adopted after the existing launcher stops the engine.
Systemd 219 uses a generated simple service verified through its loaded
fragment, main process and kernel control group.

For an eligible Linux boot service, Pairlink `meta` advertises protected
updates. The engine verifies the official package and checkpoints via C-027.
The stable `host-supervise` process retains the listening socket and an
exclusive guard beside the logical data directory. It journals the old image
and data identity before activating an isolated trial. The candidate permits
metadata and the initiating phone's sealed challenge round trip while model
work and HTTP mutations remain closed. The supervisor syncs promotion before
opening the private activation pipe. Boot restores the prior slot for an
unconfirmed trial and loads the committed image after promotion. Once work
can run on the committed data, the supervisor restarts that version and keeps
the prior snapshot for controlled recovery. Filesystems without atomic
directory exchange use individually synced no-replace renames under the
same exclusive guard. The trial record identifies both trees, including
when interruption leaves the live name temporarily empty.

`gateway-link-upgrade.ts` also reconciles already saved anonymous PCs after
account refresh: exact owner ID, full host public key and canonical complete
Hub base path must match. It shares issuance with explicit selection, replaces
the still-current saved credential with one atomic write, and preserves PC
order, active selection and per-PC thread. Only the selected PC reconnects.
API failure retains the old record; after a successful server rotation, a
failed local write retains the returned credential in bounded memory while
pausing retired-ticket use. Refresh retries that write without another rotation;
transport failure retains the persisted managed credential. Logout/changed
account/forgotten or re-scanned records fence late results. QR redemption cannot
overlap account issuance for the same complete Hub/public key. A Gateway lacking
owner/full-key fields does not trigger automatic migration. Signing out removes
migrated managed tickets and never resurrects their anonymous predecessors.
`use-phone-link-lifecycle.ts` closes the old transport before opening replacement
authority, including same-fingerprint ticket/session changes, and fences late
opens and completion handlers by generation, including after component unmount.
The hub WebSocket establishes the authenticated phone session. It keeps the
binding current and carries encrypted fallback traffic. Native clients can
negotiate a separate TLS 1.3 TCP socket for task traffic on the same LAN.
Both peers can report LAN failures to that authenticated hub. The original
hello/retry nonce (not the later lease proof) correlates the attempt. The
host snapshots the dial origin and credential with its link group, drains a
bounded queue outside the route lock and cancels its worker on shutdown.
Phone uploads never gate RPCs, reconnection or relay fallback.
After fallback, native phones request fresh candidates on that same session
with capped backoff. A background offer leaves relay admission and its epoch
unchanged. Only an idle phone initiates attachment; new calls wait until TLS
is ready or the host fences the attempt. A route change refreshes the inbox
or resumes the active watch. Expiring an unused offer releases its listeners
without expiring the relay session.
A drop paints a reconnect banner and retries the saved ticket. Pairing HTTP
can succeed with a dead socket; redeem then
returns `host offline`. `GET /api/remote/status` `online` follows that socket. Settings → Phone loads `GET /api/remote/bindings` when the page opens and does not show a pairing QR. While pairing is on
and `remote.keep_awake` is on (the default), `internal/wakeup` holds a
system sleep assertion (`awake` on that same status). The assertion
follows the config, not the socket: a hub reload must not release and
re-acquire or idle sleep wins the gap. On macOS the hold is AC-only.

Phone project management uses explicit `project_get`, `project_create` and
`project_update` RPCs against the same engine project methods as desktop.
Full instructions are fetched only for the editor, while ordinary inbox polls
keep name/ID views. Catalog replies advertise global memory availability;
mutations respect startup readiness and preserve omitted fields.
The editor invalidates late replies when it closes or switches PCs and retains
failed drafts for explicit retry. Working directories refer to the PC filesystem.

The phone derives one suggestion from the current conversation's ordered,
identity-merged events and the PC catalog's `composer_predictions` flag.
The suggestion stays outside transcript blocks; insertion only updates the
empty local composer. A new turn, failed or declined suggestion, or an explicit
PC disable retires the hint.

`internal/remote/host_start.go` owns the cancellable background registration
lifecycle started by `Host.StartBackground`; hub registration is not a local
HTTP readiness condition. A slow or unavailable hub leaves desktop, browser
and terminal startup available while the phone reports its connection state.
Each registration or dial attempt keeps a fifteen-second budget. When that
attempt fails, the host retries in the background, starting at one second and
backing off to fifteen, until a socket exists. Stop, sign-out and Reload
cancel the wait and a late result cannot install a host after its lifecycle
has ended. A disabled connection, missing hub, unsigned account, or identity
or token failure does not spin. Once the socket is up, pairlink reconnects
that socket itself.

Gateway is an explicit `remote.auth_mode` alongside compatible `legacy` hubs.
`internal/remote/login.go` owns the desktop device-authorization lifecycle:
Go stages a private candidate credential before starting a Gateway flow,
validates the Gateway-returned same-origin verification URL before publishing it
and optionally opening the host browser, then polls with its secret device code
and S256 proof. The login HTTP handler passes the launcher only on explicit
request; the desktop shell opts in and Web does not, even on the same listener.
A missing or failed host browser does not stop polling. The
renderer receives safe status, the validated public link, code, fingerprint and
account metadata; terminal status clears the link. The user can authorize a
headless host from their own browser. Pending/rejected accounts do not
register a host. Only a complete authorized receipt atomically replaces the
private credential with its origin/account/host binding, after which the usual
pairlink registration and WebSocket lifecycle starts. Authorization is distinct
from `online`. A saved account whose computer connection is off is not shown
as waiting to connect: the account menu and Phone page say the connection is
off and show a switch for that saved connection, on or off, without a new
device login. A
recorded connect failure says the PC could not connect; only the retrying
registration and dial failures say it keeps trying. An enabled connection
with no recorded failure is still described as waiting. Account-mode QR
creation on the offer API still requires both, and Settings → Phone does not
show that QR. Device flows last at most ten
minutes, with five-second polling and bounded retries; server rate-limit delays
are respected. Cancel, Stop and configuration Reload cancel and join owned work,
so late replies cannot activate a credential for a changed origin. Phone drafts
still require a matching saved enabled/Hub/mode status echo. Both the rail and
the Phone page's explicit account sign-in send `enable_account:true` to the same
local route: when needed, Go atomically saves only `remote.enabled=true` and
`remote.auth_mode=account`, preserves the configured Hub and other fields, reloads
the host, then starts the existing flow. The Phone page presents the
connection switch, account status and sign-in. Bound phones appear when
connection is enabled, and also when a phone is already bound so it can be
revoked; an empty list stays hidden while connection is off. Keep-awake appears only while phone
connection is enabled, because the sleep assertion is held only then. It does
not show a pairing QR: the phone signs in and selects this computer. It does not show the
configured server or a self-hosted editor for Hub, authentication, computer
name or pairing limits, including through Settings search. Go supplies
`DefaultGatewayOrigin` when the configured Hub is blank; the renderer
does not hardcode an official address or infer account ownership from one.
Merely opening Phone or the account menu changes neither
configuration nor authorization, and an explicit independent pairing remains usable.
A missing authentication mode is account. A value this version does not understand
is removed and written back as account; the desktop explains that, and any other
startup error, in a system dialog before a window exists.
Hub, authentication mode and the computer name stay in configuration.

`SettingsDialog` serializes its explicit Phone login with `SettingsPersist`:
it drains older debounced writes before the login POST and temporarily blocks
new edits and leaving the sheet. It adopts the returned enabled/Hub/mode into
the current remote draft and only the remote persistence baseline, without a
second PUT that could restore legacy mode or cancel the new flow. If enabling
committed but start failed or its response was lost, it attempts a settings
read-back for remote state only. Reopening waits for the older account operation
and writes before a fresh load; open epochs reject stale-scope adoption.

`internal/config/remote_auth.go` keeps credentials outside YAML and SQLite.
Legacy raw tokens remain readable. After a successful legacy connection the
record binds to that hub; Gateway authorization additionally binds the account and
host. Changing the configured Hub does not reuse a credential already bound
to the previous configured origin. Gateway private REST requests also reject
redirects; legacy redirect handling is unchanged. Clients released before this
schema cannot read its JSON receipt, so downgrade requires reconfiguration or
the original private raw-token backup rather than using the JSON as a token.
Candidate files are private, synced and bounded to 128 records (at most 16 KiB each); a repeated
candidate reuses its record, and a full directory refuses new candidates while
retaining existing recovery proofs. Cancel/failed polling retains candidates
for an explicit retry, including a response lost after server authorization.
A normal retry prioritizes the retained origin/public-key candidate over an
older active receipt. While that candidate's outcome is unresolved, a local
`409` blocks a second new-device candidate and tells the user to retry the
previous login. Only a real current-attempt Gateway start `409` records private
proven rejection; retries reset that marker durably before sending the same
candidate. An explicitly confirmed new-device login can then save a replacement
and retire the rejected same-scope record. Success activates and cleans up under
the Host lock with directory sync, preserving other origins/public keys and
refusing success on storage failure. No path restores a revoked digest or claims
another account's active device.
`frontend/src/components/app/desktop-account-menu.tsx` adds a circular account
entry below the existing rail controls; hiding the list leaves it available.
Its independent dialog reuses the public login details and confirmation UI.
The account button shows a saved public `avatar_url` on `fofa.info`,
`nosec.org`, `baimaohui.net`, or one of their subdomains, with no referrer, and
the name initial when that picture is missing or cannot be loaded; account
authorization and host connectivity remain distinct, and anonymous local work
is never gated on sign-in. `frontend/src/lib/use-remote-status.ts` adapts one
shared `remote-status-owner.ts` for the rail and Phone page, outside App's
transcript state. It uses one visible-page status watch and mutation fence,
ignores old reads/results across mutations, configuration changes and the last
unmount, and does not notify subscribers for unchanged status. The Phone draft
still requires an exact enabled/Hub/mode status echo. An unreadable status is
unknown until recovery, not a successful sign-out. Go remains the only
device-code exchange owner. A declared configuration must first be observed in
a matching status receipt; an old-origin echo cannot repopulate the account.
After confirmation, polling can discover later external configuration changes.

The desktop account menu can become usable before startup publishes the
model and thread lists. If metadata is still missing, a sign-in or sign-out
reads it directly under the account mutation fence. Only FOFA desktop uses
the welcome screen for menu sign-in. Both entries share the status owner.
The desktop retains a restoring snapshot from this read even when the
engine refuses the action. Recovery still protects writes. It cannot hide
the sign-in screen while the current account catalog is missing or signed out.
A rejected catalog can coexist with a saved local authorization. The desktop
offers sign-in again in that case. The shared account owner tracks an accepted
request from either entry even when the first receipt already shows approval.
Appearance saves can advance the catalog revision during authorization.
A changed rejection ends the handoff only when a matching metadata and model
list read started after approval publishes it for the same request. If the
bounded refresh stops first, sidebar sync can confirm the rejection. It
reads the list even at a cached revision while confirmation is outstanding.
A usable catalog, sign-out or change of authority ends the attempt.

A missing start reply leaves the result unknown. A manual retry from either
entry first reads status under the same mutation fence. An active login
resumes. Otherwise the retry checks a fresh catalog pair against the current
account snapshot. A saved authorization alone cannot distinguish a lost
reply from an undelivered request.

Cancellation can restore the saved authorization, and approval can win the
race with cancellation. Both can return the same status. The shared reader
withdraws the link during cancellation and rechecks status after a lost
reply. A fresh pending status restores the current link. If the old rejection
remains alongside a local authorization, the desktop offers a manual retry
and checks the catalog again before starting another request. Only a
matching metadata and model list published by that check can authorize
a retry. If a background read supersedes it, the user can try again.

In FOFA desktop mode, an accepted sign-out invalidates outstanding catalog
reads even if the initiating panel has closed. Startup, sidebar, recovery
and model refreshes check the current catalog before publishing. A failed
refresh does not invalidate startup, and thread updates keep their own
ordering rules.

`internal/remote/logout.go` owns explicit Gateway device logout. It publishes
`signing_out`, reserves a non-blocking account operation across enable/save/
reload/start and logout, cancels and joins the login flow,
and stops its relay and RPC links before remote confirmation outside the Host
lock. The network phase shares a fifteen-second budget. Only captured current
origin account credentials and this origin/public key's retained candidates go
to the configured Gateway's `POST /admin/api/v1/auth/desktop/logout`, using an
opaque device Bearer token rather than a browser cookie or Gateway API Key.
Each response must confirm `data.logged_out=true`; redirects, unsafe responses
and failed requests retain local proof for retry. Gateway `404/405` yields
`logout_unsupported`, and `401/403` yields `logout_denied`. A complete set of
acknowledgements permits scoped local removal only if those captured tokens and
the current configuration still match; a late acknowledgement cannot delete a
replacement. Stop/Reload cancel and join logout before replacement work.
An unchanged complete account receipt can retain its safe labels while
signing out or reporting failure; this never projects `authorized` or a public
confirmation code. Success becomes `signed_out`, preserves unrelated credentials, device identity,
models and conversations, and removes this PC's cloud-tool authority. This is
device logout; it does not invalidate every account device or browser session.

`host_links.go` owns the connected lifecycle that pairlink's inbox does not
close. Each current connection group admits one handler per device, cancels its
previous watch/catalog on reconnect and joins all handlers on Stop/Reload.
Ownership is revoked under the Host lock; network close and joins run outside
it. Captured callbacks from an older group cannot admit a new handler.

Phone opening requests `watch include_detail`, receiving the header and live
edge in one byte-bounded `ready` reply. A legacy PC falls back to a separate
header read. If manager separation and phone folding leave no visible items
with more history available, the phone reads existing `log` pages until an item
is visible, history ends or its cursor cannot advance. It preserves the current
turn, live sequence and seq=0 output; stale opening/link results and late pages
cannot overwrite a newer view or cursor. A visible completion divider already
ends this automatic backfill. Read errors keep the ready view without retry;
Earlier remains for additional history. The raw watch window and frame budget
are unchanged. Preview and recent-turn queries use projected, indexed tail pages
through `internal/store/phone_reads.go`; they preserve hidden-record skipping
without decoding the whole event history. The existing older-page and event
sequence semantics remain shared with normal watch.

```mermaid
flowchart TB
  QR["PC Settings → Phone QR"] --> Scan["Phone camera"]
  Scan --> Bind["Hub writes binding"]
  Bind --> Relay["Authenticated Hub WebSocket"]
  Relay --> Offer["Sealed LAN offer and binding checks"]
  Offer -->|verified| Direct["Pinned TLS TCP on the LAN"]
  Offer -->|unavailable| Stay["Encrypted Hub relay"]
  Direct -->|LAN lost, binding valid| Stay
  Direct --> RPC["list/send/watch + clipped events"]
  Stay --> RPC
  RPC --> Engine["local engine on the PC"]
```

The encrypted offer identifies the private on-link endpoints, temporary
server certificate fingerprint and one-use attachment credential of the
current Pairlink session. The phone pins the certificate in its native socket
and confirms attachment before selecting the direct path. TCP carries
length-prefixed existing RPC JSON under the existing plaintext frame limit.
Stable direct sessions send task list, history, streams and file chunks over
that socket. A gateway proof exchange renews the same binding every two
seconds, with six seconds of authority at most after the last proof.

Fallback fences a late attach before the same pump accepts relay RPCs. A
missing mutation response is reconciled from the original request receipt
when available. A replacement session preserves the phone's durable event
cursor and leaves an uncertain mutation available for confirmation. Phone
and PC status report the active data plane. Trace relates replies to the
Pairlink session and exposes forwarded ciphertext sizes.

The phone model picker reads the saved `catalog` when a link becomes ready.
Its explicit `refresh_catalog` operation runs upstream discovery on the PC,
with one cancellable refresh per link and parallel providers under a shared
discovery deadline. `internal/remote/catalog_refresh.go` returns discovered
names without writing configuration or changing existing model clients;
`pump_catalog.go` keeps discovery from blocking conversation RPCs. The phone's
`mobile/src/lib/use-model-catalog.ts` owns loading, errors and link/generation
guards. A failed refresh retains the old list, and a successful refresh keeps
an explicit model selection until the user changes it. No model call or turn
is created by refreshing the directory.

Phone **Menu → PC timeouts** uses the separate `get_timeouts` /
`set_timeouts` Pairlink operations. The host sends a narrow DTO with worker
lifetime, provider IDs and labels, independent first-byte and stream-idle
seconds, and active local Agent overrides for readback. Endpoint URLs,
credentials and the full settings document stay on the PC.
`internal/config/update.go` serializes saves against the latest configuration,
clones a detached candidate, persists it atomically, then publishes it. Readers
use snapshots; `internal/engine/config_update.go` invalidates provider caches
and updates live/parked registry limits only after persistence succeeds.
Existing model clients and worker deadlines retain their original budgets,
and the watchdog's consecutive-failure counts are not reset. The phone's
`mobile/src/lib/use-pc-timeouts.ts` owns loading, local retry and link/generation
checks. Closing its sheet cannot withdraw a save already sent; reopening reads
the PC state again.

Desktop Settings compares each queued local draft with its loaded or last
successfully submitted local draft in `frontend/src/lib/settings-persist.ts`.
The comparison happens when that serialized write runs. Only changed sections
are submitted, with unchanged worker/provider timeout fields omitted; failed
writes do not advance the baseline. Model-catalog refresh also omits timeout
fields it did not edit. `PUT /api/settings` preserves those omissions by
provider ID from the latest configuration, so an unrelated desktop edit cannot
replay stale values over a phone timeout save. Other section replacement rules
remain unchanged.

Phone output previews assemble sequential, validated `file_chunk` replies.
The preview reports cumulative bytes against the reply's file size. Each
request has a fresh inactivity window. Silence changes the preview to a
waiting state, while its pending RPC stays registered on the shared link
until a reply, connection loss or preview cancellation.

Phone output downloads reuse those bytes. The web client
keeps its download link; the native `FileSave` bridge uses Android SAF or the
iOS document export picker. Only a completed write/export acknowledges success;
cancellation and failed writes return separately without changing the PC file.

## Phone navigation

System shares arrive as text or links. Android delivers both launch and
singleTask SEND intents through Capacitor to a process-local queue. The iOS
share extension writes one protected draft per delivery to the shared App
Group. Only display names, scoped host identifiers, project summaries and
selections are mirrored for destination picking. Pairing credentials stay
in the main app. The main app reads the queue on launch and foreground,
and acknowledges the specific draft on discard or successful start.

The share dialog borrows an authorized retained connection without moving
the visible conversation. The selected PC supplies its own project list.
Explicit Send checks readiness, project membership and connection ownership
before issuing one standard Pairlink start. The resulting turn follows the
existing Trace path. No share-sheet action runs a turn automatically.

Phone PC selection retains established transports by complete saved authority,
with one selected transport feeding the visible roster and conversation. All
authorized saved PCs reported online are connected in the background; pending
opens are shared with foreground selection, and late opens after cleanup close
themselves. Offline PCs stay visible without fabricated pairing credentials.
`use-phone-link-lifecycle.ts` reuses an inactive live transport rather than
redialing it; `retained-phone-links.ts` releases removed, revoked or changed
authorities and all retained transports on shell cleanup. Late responses from
an inactive PC cannot relabel the selected PC. Connection and engine-readiness
transitions use `PcConnectionGate`, while an unbound/offline account retains
its existing PC guidance. Readiness still gates mutations and keeps an already
mounted conversation's unsent draft.


The iOS shell uses a single UIKit scene. `Info.plist` assigns Main.storyboard
to `SceneDelegate`, so UIKit creates the existing `BridgeViewController` and
its streaming/file-save plugins once. The scene delegate forwards both initial
connection URLs/user activities and later URL/universal-link callbacks through
Capacitor's `ApplicationDelegateProxy`. It does not create another window or
synthesize application lifecycle notifications. This is required for apps
linked with the iOS 27 SDK to launch on iOS 27.
`BridgeViewController.capacitorDidLoad` rewrites Capacitor 7.6.9's document-start
bridge before `loadWebView`. The two static `CapacitorCookies.isEnabled` and
`CapacitorHttp` prompts are replaced with `window.CapacitorNativeConfig`, which
the shell already knows. A mismatched script is removed and navigation does not
start. See `C-045`.
The iOS account browser uses Capacitor 7's `popover` presentation, which presents
from that existing bridge. Its default fullscreen helper creates a temporary
window without a scene and cannot display the login sheet in this lifecycle.

The first bind or a cold launch may resume a live or last PC conversation.
Explicitly selecting a saved PC instead lands on that PC's inbox, including
after reconnect, so the selected host does not choose a conversation for the
user. The host chips are shown on the inbox, not on a conversation detail.

Android calls `window.__zwaiAndroidBack`. `mobile/src/lib/android-back.ts`
dispatches to the newest visible screen handler first. The app's root handler
returns `false` only from a root screen (inbox, direct-chat list, or unbound
scan), allowing the native Activity to exit.

The iOS `BridgeViewController` also calls the current `window.__zwaiAndroidBack`
when a left-edge pan finishes with sufficient horizontal travel. Reading the
hook at completion lets a model picker opened later consume Back before its
underlying page. Cancelled, short, vertical and non-edge gestures do not pop a
page; a root screen remains open. This uses the React screen handlers rather
than WKWebView's browser history, because phone navigation does not create
browser history entries.

## Modules

Retry waits use instance-owned clocks from `internal/timing`. Provider endpoint
cooldowns and durable answer-verification recovery default to real time; an
explicit test clock keeps each domain's deadlines and timers together. HTTP
timeouts, request-duration telemetry and the engine scheduler retain their
separate timing. `internal/timing/timingtest` supplies the explicitly advanced
test clock and is imported only by tests.

| package | responsibility |
|---|---|
| `.` (root) | `spawn_batch.go` wraps manager model output before tool dispatch and event emission: invalid spawn calls sharing one argument error retain one original ID plus a counted refusal; valid calls survive, and partial arguments wait for stream completion. The retained transcript and trace agree. The swarm library: `Registry`, `spawn_agent`/`send_message`/`wait_agents`/`close_agent`/`resume_agent` (a missing argument or unknown target is `{"error"}` / `delivered:false`, not a Go error — eino's ToolNode would turn that into `NodeRunError` and kill the caller), `Restore`/`PlantFinished` for leftover workers, `RunWith` → `RunResult{Final, Transcript}`, `Notification` stream. Usable on its own — see [docs/LIBRARY.md](docs/LIBRARY.md). |
| `internal/config` | `config.yaml` under the data directory: load, normalize, detached snapshots, serialized candidate updates and atomic save, `OPENAI_*` seeding on first run. Nothing else in the tree hardcodes an endpoint or model. |
| `internal/backup` | versioned `.zwai-backup` zip: manifest, path checks, secret switch, `VACUUM INTO` / `ATTACH` on the open pool, full replace with rollback, and project add or replace. A backup can omit conversations that are still running; restore stays idle-only. The tree walk counts skipped links and special files separately. Format 2 carries large trees and encoded Unix names. Preview streams and verifies workspace content without extracting it. The package reports snapshot, file, and archive progress for the settings page. The engine, HTTP routes, and CLI call it. See `C-044`. |
| `internal/store` | gorm + pure-Go SQLite. Conversations, transcript messages, turns, the event timeline, model-call records, attachments, follow-ups waiting for the current turn, `schedules` / `schedule_runs`, conversation search (`search_docs` + FTS5 `thread_fts`, optional `search_chunks`), and `remote_devices` (phone model + last-seen keyed by pairlink fingerprint). Sidebar lists conversations and projects by `sort_rank` then last activity (`last_active_at` / `updated_at`); unranked rows interleave by activity so they cannot sit above ranked work that just ran. A drop pins ranks. Quiet standalone fires are archived out of Recents, using the kind stored when that fire was claimed. The open conversation lists wakes aimed at that thread and jobs whose fire minted it (`GET /api/threads/:id/schedules`); `origin_thread_id` is not that link. See [docs/DATA_MODEL.md](docs/DATA_MODEL.md). |
| `internal/provider` | builds eino chat models from config, lists an endpoint's catalog (`GET {base_url}/models`), omits an endpoint switched off in Settings from the composer list, records per-call telemetry, POSTs OpenAI-compatible `/embeddings` when search is on, and provides the scripted offline provider used by `--mock` and the tests (character n-grams stand in for a real embed). The provider `timeout_seconds` bounds silence after the first byte, not the whole streamed body: a thinking model that is still emitting tokens is not cut off. `first_byte_timeout_seconds` independently bounds the wait for response headers (default 30 seconds); one fresh-connection retry retains the same wait, and its error carries the actual duration. Chat and Responses requests send at most one leading system message: extra leading system sections are joined in order, and a system message after the conversation is sent in place as a user message. Stored turns keep the original separate system messages. |
| `internal/winjob` | Windows foreground `exec` and frontend builds each own a separate Job Object. The suspended shell is assigned before resume. On return or cancellation the caller terminates the job, checks its active count and waits on observed child handles before returning. |
| `internal/tools` | Windows uses non-interactive Windows PowerShell for foreground `exec`. The engine shares the shell name with manager and worker prompts. Other platforms retain the eino-tools runner. This package assembles the eino-tools toolset anchored at one conversation's workspace; catalog + enable/disable rules feed the Settings UI. `BindExecOutput` is the host binder that tees `exec` stdout/stderr into `NotifyToolDelta` without the swarm library importing eino-tools. Legacy execution shortens a remaining-time `sleep` / `Start-Sleep` of five seconds or more to about a third of the estimate. Opt-in managed execution exposes turn-owned command IDs for status and progress-sensitive waiting. It keeps literal delays and converts supported polling shapes to a wait on an owned process exit. Another answers an `exec` whose `cwd` does not exist with a failed result naming the directory, before the shell starts (otherwise the OS reports the shell itself as missing); it is a result rather than a Go error because a tool error ends the turn. Every tool's model-facing result is capped at `tools.result_max_chars`, keeping head and tail around an omission notice; `exec` without its own `max_output_kb` gets a per-stream budget from that cap so its JSON stays whole. The advertised schemas omit the upstream `base_dir` parameter (relative paths resolve in the workspace, absolute paths reach anything else); a call that still sends it keeps working. |
| `internal/mcpclient` | MCP client sessions, transport adaptation, static lazy discovery/call proxies, timeouts and connection cleanup. |
| `internal/memory` | a project's memory as files: `MEMORY.md` notes under a character budget, `skills/<name>/SKILL.md` procedures, the manager tools (`memory`, `skill_view`, `skill_manage` including `merge`), in-memory notes drafts with revision-checked commit, the prompt sections they are rendered into, the reviewer's instruction, and the deterministic family fold that keeps one subject as one skill. A copied skill is a separate file with `origin_*` front matter so a later pull can read the source; the prompt and `skill_view` do not include that link. Owns the files; knows nothing about conversations. |
| `internal/workerstate` | the manager's System-message worker snapshot: `source: "runtime_worker_roster"`, an explicit historical-state note, and every worker's `agent_id`, role and `running` / `done` / `failed` status. Shared by runtime restoration and the offline model; it is neither tool history nor human authorization. |
| `internal/engine` | one runtime per conversation: starts turns, queues follow-ups, steers running ones, preempts the current manager tool so unread steering lands on this turn, retracts one unread steer, interrupts, resumes leftover turns (and their in-flight sub-agents) after a crash or quit, keeps a rolling session briefing from the event log, folds earlier replay on `/compact` or automatically when a manager request would exceed its prompt trigger (capped at `swarm.auto_compact_tokens` for scheduled checks) (microcompact of replayable tool results first, then the session briefing, optional pinned summarizer last; summarizer input is newest-first under a rune cap), pursues a standing `/goal` across turns until `complete_goal`, `block_goal`, an ordinary failed turn that is not a recoverable model error, a no-progress continuation (`goal_idle`), a pending thread wake (waiting is the next turn), a clear/interrupt, or `swarm.goal_max_auto_turns` (truncated tool JSON / `429` / a dropped stream / a mid-stream TCP read timeout retry in-turn then auto-continue), converts `swarm.Notification`s into persisted events, manages workspaces, projects and titles (placeholder, then a generated name), runs the post-turn memory review from effective events (successful turns receive a full review regardless of manager writes; failed project turns allow human requirements only; skill families fold only after successful turns), and resolves an in-app terminal's working directory from the conversation or project the client named. A clock + ticker (`StartScheduler`) fires due waits (`schedule_fired`) or skips a busy target (`schedule_skipped`) without bursting missed ticks; event kinds `schedule` / `schedule_fired` / `schedule_skipped` / `schedule_report` / `schedule_cancelled` are the wire contract. |
| `internal/search` | ⌘K and paired-phone ranking. FTS5 is always on. The effective embedding model enables query vectors, which fuse with keywords via reciprocal rank fusion (`k=60`). Indexing embeddings is a background queue so a turn is not blocked on `/embeddings`. A failed query embed falls back to keywords. |
| `internal/clients` | Retained parsers for local Claude, Codex and Cursor transcripts. Application endpoints return disabled compatibility responses without calling the scanner or transcript reader. |
| `internal/server` | gin: REST, SSE, upload/download, trace, PTY terminals, embedded assets. See [docs/API.md](docs/API.md). |
| `internal/terminal` | PTY sessions for the in-app shell. The HTTP layer names a conversation or a project; this package never takes a client-supplied path. |
| `internal/app` | wiring shared by the engine, plus listen/serve/shutdown, `openURL` and `revealPath`. `App.New` restores orphaned turns and parked workers before starting the schedule ticker (`Engine.StartScheduler`), starts the pairlink remote host without waiting for hub registration, and starts the search embed worker. Startup phases record elapsed time in structured logs; `Shutdown` stops remote/search work before closing SQLite. Loopback `engine` mode still reveals files and opens URLs; a non-loopback bind does not. |
| `internal/lease` | exclusive `engine.lock` for one data directory (`flock`, released by the kernel on death) and `engine.json` (`pid`, `url`, `mock`, `started_at`, `version`, `exe_dev`, `exe_ino`, `startup`). On Windows an observer may retain the process object after exit. Lease discovery and replacement use the process wait signal and explicitly close their handles. The Windows desktop pins the process and opens a session-local event specific to its PID and lease start time. After a durable acknowledgement the launcher signals the event and the old engine independently checks readiness before shutting down. Engines without the event require stop and wait rights before handoff. The launcher retains granted handles through exit. A native wait dialog offers an explicit force action after 30 seconds for the same holder. Without a cooperative path an access denial leaves the engine serving until explicit consent. After a force click and a denied ordinary open, Windows UAC starts a stop-only helper. It checks the pinned kernel object, session, image and engine command before reserving stop access. The original launcher owns lease checks, handoff, the commit event and all subsequent startup. The helper cannot spawn a replacement. After confirmed exit the launcher retires a matching stale record only under the exclusive lease lock. Discover treats a dead pid as free, a live pid that will not answer `/api/meta` as unreachable, and a mock mismatch as a different lease. A shell that arrives while the lock is held but `engine.json` is not published yet waits for that process to listen and attaches; the losing spawn is not a failed engine. A different live version or executable identity triggers replacement. The launcher uses `POST /api/engine/restart` and waits for a durable positive acknowledgement before signalling a capable engine. Handoff has at most 20s; process exit and new listener readiness target the remainder of 30s. Once handoff is irreversible, expiry cannot terminate the sole replacement; restoration runs after publication. An older engine without the endpoint gets a bounded quiet wait and automatic recovery without terminal input. A failed checkpoint is an explicit launch error, never permission to discard progress. The idle rule is a pure function of connected shells, the phone hub, running turns, active background workers and restart handoff. |
| `internal/wakeup` | process-wide sleep assertion for phone remote. `Set` is idempotent. Darwin uses `caffeinate -s -w <pid>` (AC-only); Linux `systemd-inhibit` when present; Windows `SetThreadExecutionState`. Tests install a recorder so `go test` does not caffeinate the builder. |
| `internal/remote` | phone RPC over pairlink: QR offers, sealed JSON (`hello`/`list`/`more`/`open`/`start`/`send`/`steer`/`followup_drop`/`followup_steer`/`preempt`/`stop`/`answer`/`watch`/`unwatch`/`log`/`run_now`/`cancel_wait`/`resume_goal`/`catalog`/`tune`/`put`). `hello` stores the phone's model line on `remote_devices` keyed by the link fingerprint so `GET /api/remote/bindings` can show a name, not only hex. OK replies include `host` (`remote.display_name`) so the phone chip is this PC, not the hub hostname. `watch` with `since` 0 returns a live-edge snapshot (at most 24 stored events from the last turn) as the RPC `ready` `{events, more, seq, status}` (`status.waiting` / `status.wake` while a thread wait is parked); `log` `{before}` (or `before` 0 = older than that window, size `watch_events`) pages older events when the phone pulls up. Live and lagged catch-up still push `event`; goal/schedule/`done` frames include `status` so a parked `/goal` is not idle. Same kinds as desktop SSE (`PushKinds` frozen against `frontend/src/lib/stream.ts`), seq-identical, bodies clipped (`event_chars`, empty `spawned` text, 64KiB sealed frame; JSON leaves room for the seal and the host name). `list.running[].action` and `list.threads[].summary` are human one-liners (`preview.go`): findings / command / assistant prose, never a `tool_call` envelope. A parked wait has no live turn to preview, so its `action` is the thread's own summary — an In progress row that is only a title and a Waiting badge says nothing about what is being waited on. `list` drops a roster thread from `threads` so Recents does not repeat it and it does not consume `thread_limit`, which makes `running[].last_active_at` the only place a wait's age can come from. `running[].project_id` names the folder so the phone can list that same row under the project. `list.threads` is the idle recents page (`thread_limit`); live rows are `list.running` and do not consume that quota. `more` pages that idle list. A later first-page `list` patches page one and keeps rows already loaded with `more`. `catalog` lists ready models and reasoning levels with no keys or URLs. `tune` sets this conversation's provider, model, and reasoning. `put` stages a file in 36KiB chunks (256MiB cap, same as a desktop upload); an image is vision and anything else is a workspace file. Text with no attachments while a turn runs is a follow-up; attachments while a turn runs steer. Does not expose loopback `/api` to the internet. |
| `mobile/` | Capacitor iOS (`ios/`, Swift Package Manager) and Android (`android/`) apps plus the web shell. Scan QR opens a live viewfinder on a `pairlink:v1:…` QR (frame, a beam that sweeps the frame, a short chime when it reads) and is the product path; paste is the same URI. After bind, a live turn (or the last thread this phone opened, including a parked wait) opens immediately; otherwise the inbox lists In progress (five, then More), then each project and Recents with their own first page (`thread_limit`; live rows do not consume that quota). More pages that section (`list.groups`, `more.group`); a host without groups still has one idle-list More; a later first-page list patches page one and keeps rows already loaded with more. Opening a conversation that has nothing painted yet shows a loading status instead of a blank transcript. A relaunch with saved tickets paints host chips (this PC's `host` name) and a connecting skeleton; LOCAL offers pairing when no ticket remains and direct Chat is hidden or has no model. Add a PC is a side sheet opened from the menu. The chrome names the selected PC. Search and New chat sit below the conversation list. The inbox follows the visible viewport while the search keyboard is open, keeping the footer above the keyboard. Each project row folds, and the icon on its right opens New chat already in that project (a project with no threads still has the row). A live conversation stays under its project as well as in In progress. New chat is its own screen (`new-chat-screen.tsx`): which PC, which project, then the message. Inbox rows are cards: a state badge (Running / Waiting / Waiting for an answer, `inbox-row.tsx`) and the row's age (`lib/when.ts`, a clock running ahead reads as now). A parked wait is In progress with **Waiting** and the thread's own summary, not a quiet Recent row. Pulling the list past the top reloads the roster (`pull-to-refresh.tsx`); an empty inbox says so. Inbox subtitles are human text (`inboxPreview`): findings, a command, or assistant prose — not `schedule_wake({…})` / `report_schedule({…})` / `memory({…})`. Opening a conversation shows the standing `/goal` (Pursuing / Done / Blocked / Paused) and, while idle, the wait banner with the next check, last check when recorded, **Run now** and **Cancel wait**. A tap paints the chrome from the listing immediately; `watch` then folds a live-edge snapshot (not the whole last turn) and jumps to the tail; **Earlier** sits above the log (pulling up also pages). User and assistant text is markdown (GFM, math). The phone defaults to the compact transcript: groups containing tools fold into one row; reasoning-only groups use each thought’s own disclosure directly. During streaming an answer splits the group. At a manager turn boundary or successful direct-chat completion, `mobile/src/lib/phone-process.ts` groups earlier assistant messages, thoughts, tool calls and deferred work under one disclosure, retaining the last renderable answer. Existing single disclosures are reused. The projection keeps human input, action cards, notices, images and later events in place and leaves the source log intact. The live tail is Thinking / Planning next moves / Editing / Reading / Exec. Open a tool group for the pieces; each reasoning entry has its own initially closed `PhoneThought` disclosure (`mobile/src/components/thought.tsx`). Only its own button mounts the complete text; same-ID thought updates retain the choice until the turn closes. Direct-model and sub-agent logs share it. A tool body stays a field preview, not packed JSON. A `progress` pulse is dropped (desktop live chrome, not a chat row). `wait_agents` is a status-count chip, not the `elapsed_ms` roster. Schedule kinds are the same one-liners as desktop (armed / fired / cancelled); `schedule_wake` / `cancel_schedule` tool rows stay off the transcript (the schedule events already notice); a findings `report_schedule` shows its prose as a notice. The phone hides completed quiet checks from chat and turn navigation using the terminal disposition or the stored preview flag. The transcript is bottom-aligned so a short thread rests on the composer, and scrolling off the tail raises **Jump to latest**. Answering inside a conversation is the composer (`composer.tsx`): a growing rounded box capped so the keyboard cannot eat the last answer, Enter sends (Shift+Enter and an IME candidate list do not), and the send options offer insertion into a live turn. The same box picks a ready model and a thinking level (`catalog` / `tune`). Add is the first control: it attaches files (`put`) and, in a PC conversation or new chat, lists `/goal`, `/plan` and `/image`; typing `/` filters that list even after draft text. An explicit `/plan` or `/image` pick places it before that text. Direct model chat offers `/image` for a selected Gateway source with authorized image generation. Compact stays on the PC. An image is vision, anything else is a workspace file. The phone uploads, then calls `send` or `steer`; the PC decides whether that is a follow-up, a steer, or a new turn. The app talks to a `RemoteLink` (`lib/link.ts`), which is the sealed `DeviceLink` in the product and a scripted offline host under `?mock=1` (`lib/mock-link.ts`) — conversations live on that host, not on a link, because one PC down two sockets is still one PC. That is what lets Playwright reach the inbox and a conversation at all. The phone opens the PC conversation workspace with read-only `files` and `file_chunk` Pairlink RPCs (`internal/remote/files.go`, `mobile/src/components/file-browser.tsx`), sharing the PC file tree while paging replies under the sealed frame cap. File reads use workspace-root resolution so symlinks cannot escape; the phone bounds complete reads and renders agent HTML/SVG as text instead of same-origin markup. `text-file-preview.tsx` selects the existing phone Markdown renderer by suffix and imports the pure desktop `frontend/src/lib/source-highlight.ts` lexer for source colors; no second language catalog is maintained. Unknown or large text stays complete plain text. Full Settings, PTY and Trace stay on the PC; the paired phone exposes the separate PC timeout controls. The composer can still attach a file or an image. Menu → Device settings → Models saves an OpenAI-compatible endpoint on the phone (chat completions or responses). With the device’s Chat tab enabled, a saved model makes Chat available even without a PC. That chat calls the endpoint from the phone (`openai-client.ts`). Discover uses CapacitorHttp so the webview origin is not the caller. A completion is `StreamBody` (`stream-body.ts`; iOS `URLSession` data callbacks, Android `HttpURLConnection` reads) because CapacitorHttp returns a POST body in one piece. Tokens and the thought update the same compact row as a PC thread. A responses call that sets a thinking level also asks for a summary, which is the text that API returns. A responses front that rejects an image part as having no chat completions equivalent is asked once more on chat completions. A rejected reasoning summary is omitted and the responses call is tried again. Image bytes and decoded file text stay in memory for the session and are not written next to the pairing ticket. An authenticated ticket socket maintains the binding and encrypted relay fallback. The native phone uses a pinned TLS TCP connection for task data when available. The host chip shows the confirmed path or the reconnect state. A failure distinguishes a socket that got no answer from a server refusal, and keeps the machine reason or the server's text. Launcher and splash are the desktop `appicon.png` mark (`go run ./mobile/scripts/genicons.go`), not Capacitor's default lattice. Official account mode has a configurable default Gateway; anonymous QR offers carry their own Hub URL. Android's system back asks `window.__zwaiAndroidBack` (`mobile/src/lib/android-back.ts`, `MainActivity`): A model sheet or Add a PC pops first, then the new-conversation screen, then an open PC conversation, then a direct-model thread, and only the inbox, the chat list, or the unbound scan screen finishes the activity. The installed Android app checks GitHub Releases itself (`mobile/src/lib/app-update.ts`) and hands the downloaded `zwai-*-android.apk` to the system installer. The root update provider and banner stay mounted across phone navigation; the banner and menu sheet share one active download and progress listener. The native bridge serializes download and installer handoff against the shared cache file. The automatic bar stays quiet in the browser, on iOS and when the request fails. Menu → Check for updates shows the active download or requests a fresh check, reports when this build is current, asks before an install and shows feed errors. Not now on the automatic bar dismisses that version from the bar. |
| `internal/desktop` | wails3 single window pointed at the local server URL. Hidden title bar (no NSToolbar); traffic lights are positioned from the WebView center line of the full-width 46px HTML title bar (`--macos-titlebar-height`) and the front end pads to the zoom button's measured right edge. The sidebar toggle keeps its position when the list collapses. Inspector tabs live below the bar, inside the panel. The top 46px drags natively. A title-bar double-click is a front-end `wails:drag:doubleclick` — Wails will not zoom on the second mousedown itself, because that races the drag. The Dock / taskbar mark is an embedded PNG, inset to Apple's 824/1024 icon grid, rounded to a macOS squircle at runtime, and handed to Wails as `application.Options.Icon`, so `go run` on macOS does not keep the generic Unix-exec glyph, a square canvas, or a tile larger than a bundled `.app`. On macOS, `ReexecIfUnbundled` copies that binary into `~/Library/Caches/zwai/bundles/<executable-sha256>/FOFA One.app` (`NSLocalNetworkUsageDescription`, stable `CFBundleIdentifier`) so Sequoia+ Local Network privacy can allow LAN model endpoints; a naked `go run` executable is identifier `a.out` and gets `no route to host` while Terminal curl works. Quit cancels the event stream so the window is not frozen waiting for it. A released Mac or Windows app checks `GET /api/update` (`internal/update`) at startup, every six hours and on a due foreground/network return. The frontend update controller serializes visible state and pauses checks during installation. The launcher sends its PID through the shell URL to presence. After confirmation, the engine serializes replacement of `zwai.app` from the GitHub Release zip `zwai-<version>-darwin-<arch>.zip`, launches a new native instance using the same data directory/offline mode, then closes registered old windows. A rejected launch command restores the previous app. The new shell uses the existing quiet-engine handoff before taking over; `restarting` is launch acceptance rather than readiness. `make desktop-release` builds the zip. `make windows-release` cross-compiles `zwai-<version>-windows-amd64.zip` and `zwai-<version>-windows-arm64.zip`; `winpack` links for the GUI subsystem and adds the desktop PNG at five icon sizes in private staging before zipping the sole file `zwai.exe`. The same release feed selects the matching Windows ZIP. One desktop confirmation starts the same verified Windows installer used by paired phones. The installer pins the archive digest, verifies its single GUI image and atomically replaces the executable before the usual checkpointed desktop restart. Only the matching ready engine completes the receipt. Older download-only offers open the system browser on an explicit click. `internal/atomicfile` shares Windows replacement and directory flush primitives across lease publication, update receipts and remote configuration. `make release` uploads the Mac zip, a Windows pair when the batch lists windows, and the Android APK onto one GitHub Release. |
| `internal/slash` | shared composer-command parse for a **whole-line** send: leading `/`, fullwidth `／`, or IME punctuation `、`; ASCII identifier name, rest is the argument. Used by the engine and the TUI so a glued CJK `/goal` cannot become a user task. PC and phone share the pure TypeScript parsing/token rules in `frontend/src/lib/slash-core.ts`; `frontend/src/lib/slash.ts` re-exports that API and supplies desktop-localized descriptions and hints. The web composer also opens the catalog on an **inline** `/` token (after existing text). The phone PC conversation and new-chat composers do the same for goal and plan, and their leading Add button lists those commands before a slash is typed. Compact stays a PC-local action. Picking **goal** / **plan** completes `/name ` in the box; wiping the token is not a pick. |
| `internal/tui` | terminal client for `zwai tui`. It attaches to the data directory's engine over loopback HTTP (list, create, SSE, turns, follow-ups, steer, interrupt, answers, `/model` and `/reason` as thread patches) and holds a `tui` presence connection. It does not open the database or start a second swarm. No `--task` opens a composer on the latest conversation and keeps the session; `--task` is stored as a turn and the process can exit when that turn settles. `--goal` / `--plan` without `--task` start immediately and still keep the composer after that run ends. `/` opens a Codex-style command popup (`/goal`, `/plan`, `/model`, `/reason`, `/clear`, `/help`, `/exit`; aliases stay hidden until typed). `/goal`, `/plan` and `/implement` are sent to the engine, so the draft is that conversation's `plans/<thread>/PLAN.md`, not a private terminal file. `ask_user` still accepts a typed answer while the turn is busy. Enter while a turn runs queues a follow-up; alt+enter steers; ctrl+x stops the turn and stays on the screen. Enter on `/model` or `/reason` with a name patches the conversation. The idle composer parks the real terminal cursor at the insert point so IME preedit is not drawn at column 0 (bubbletea v1 homes the hardware cursor after each frame). A `schedule_wake` / `cancel_schedule` / findings `report_schedule` is a one-line status notice; quiet reports and skips stay off that line. There is no inbox. |
| `cmd/zwai` | subcommand table: `desktop`, `web`, `engine`, `tui`, `trace`, `config`. `desktop` / `web` / `tui` call `ensureEngine` and attach. `engine` is the process that holds the lock. |
| `frontend/` | React + TypeScript + Tailwind + shadcn/ui. `go:embed` in `frontend/embed.go` is the shipped binary; from a checkout `frontend.Load` rebuilds `dist/` when the sources changed (`//go:generate go run generate.go`, same path as `make frontend`) and returns that directory, because embed is a compile-time snapshot and a clone only has `dist/.gitkeep`. The HTTP server copies the tree into memory at start so a later Vite rebuild cannot delete hashed JS out from under a live window, and a missing `/assets/*` file is a 404 rather than the SPA shell (WebKit will not execute HTML as a module). `npm install` uses `registry.npmjs.org` (project `.npmrc`) so a user-level mirror cannot write lockfile tarball hosts that npm 12 then refuses as remote packages. Chrome strings go through `frontend/src/lib/i18n.ts` (`en` / `zh`); the pin is `ui.locale` in `config.yaml` plus a `localStorage` cache, because desktop binds a random loopback. Typeface, size and conversation column width ride `ui.font` / `ui.ui_font_size` / `ui.font_size` / `ui.content_width` the same way. `ui.palette` (`zwai` / `fofa`) swaps the named color set (`html[data-palette]`; FOFA is DESIGN 7.2 / fofa.info); light / dark is still the app-menu pin. `ui_font_size` scales chrome (`--chrome-font-size`) and directory row/gap density; `font_size` scales conversation text (`--ui-font-size`) and must not pack the list. Settings → General and the app menu switch `content_width` between the reading column and a fill that sits against the sidebars. A leftmost rail switches between Projects (the default list), Conversations and Scheduled; those lists are not stacked in one scroll or drawn over the task. Projects shows pinned project topics above the project folders. Conversations lists standalone threads and has its own Pinned section. Both sections display the original conversation ID and use the same persisted `pinned` and `pinned_at` from `PATCH /api/threads/:id`. The sidebar groups pins by project membership and remembers each section fold independently in `localStorage`. Each conversation tracks an in-memory pin revision so an older listing cannot undo a saved change, even across a pin/unpin round trip. Boot leaves the center on the home page with no conversation selected and leaves the rail on the last list. `⌘B` hides the list column and leaves the rail. **Scheduled** is a task table in the main content area while the conversation sidebar remains available for navigation (a page trigger with no unread count on the icon, not a fold; `aria-current="page"` while open; the conversation Agents/Files/Trace rail stays off, like Settings; New task opens the task column (task description, Details Runs in + Project, Frequency; a short inbox name is generated; Expand hides the list so a long instruction is readable); `skipped_busy` alerts on the page). Schedule state lives in `frontend/src/store/app-schedule.ts` so `App.tsx` does not re-render for the inbox. An active thread wake on the open conversation is a composer pin next to `/goal` (named Run now / Cancel wait as icon controls). The armed-wait notice labels those two actions. The pin, armed-wait notice and schedule list read the last check time from the live row once it has run. The banner hides while that conversation is working. The sidebar listing tick also refreshes `GET /api/schedules` (a dropped GET does not toast) so a replayed arm chip cannot freeze the banner on the first `next_run_at`; a later GET or fire wins. `schedule_skipped` refreshes that list too — a busy tick advances the due time. A parked wait still marks the sidebar row with a breathing clock (`waitingThreadIds`, listing `waiting`) and the title bar says Waiting instead of Idle (`status.waiting`, kept across `done`); a live turn on that row still uses the progress dot. A conversation blocked on `ask_user` uses a pinging question mark (`askingThreadIds` / `thread.awaiting_answer`) and the title bar says **Your turn** instead of Working — the working pulse means the swarm is busy, not that the human has to pick. A project folder or Recents shows the five conversations active in the last seven days; the rest sit behind Show more. A project folder icon is the fold control (open vs closed directory). A running conversation's progress occupies that same column. A folder that contains a running conversation or a parked wait stays open like the active one, so the mark is visible without clicking in; an explicitly collapsed folder keeps a progress mark (or the wait clock, or the ask ping) on the directory glyph. Reorder is a title drag past 8px, with no grip glyph. Section headers and folders remember expand/collapse in `localStorage`. Skills stay behind `GET /api/projects/:id/skills/:name` and the Memory tab; `GET /api/projects` still carries the skill index for that panel. A drop in the sidebar is `PUT /api/threads/reorder` or `PUT /api/projects/reorder` (a click selects; a drag past 8px reorders, including from the title). The title-bar terminal (⌘J) is a bottom PTY; each click starts a new session whose working directory is the open conversation's workspace (the project's directory when it has one). |

Workspace `web_fetch` keeps the upstream HTTP-first path and the host
parameter/result wrappers. A DataDome-signalled HTTP 401/403 may invoke its
existing browser renderer once, carrying `tools.proxy`; ordinary authorization
errors remain failures. Render errors and challenge pages remain failed tool
results. The host adds no browser service, challenge handler or prompt override.
`internal/tools/webfetch_upgrade_test.go` covers the host-facing schema and
invocation wrappers with local HTTP and a controlled renderer.

## External MCP tool boundary

`internal/config/mcp.go` owns the explicitly configured `mcp.servers` list.
`internal/server/mcp.go` exposes independent same-origin CRUD and temporary
inspection endpoints; ordinary Settings JSON excludes this section. HTTP reads
return only environment/header key names. Serialized candidate updates preserve
private maps when omitted and publish only after the atomic configuration save.
Opening Settings does not establish MCP connections.

`internal/mcpclient` adapts stdio, Streamable HTTP and SSE. Admission still
builds two static namespaced proxies per enabled server and performs no
external I/O, including during restoration or parked-worker setup. After
admission, and before the first model request, `direct_load_percent` (default
5) decides the surface from the tokens in the MCP schemas about to be mounted.
Within that percent of the model window — or of `auto_compact_tokens` when the
window is unknown — each enabled remote tool is its own function and the
proxies are not mounted. Above it, or when listing fails, the two proxies
remain and their descriptions carry a name-and-one-line index. `list_tools`
then accepts `query`; a full input schema is returned only for an exact name.
The catalog is cached by connection fingerprint under `mcp-catalogs/` and
contains no environment or header values. A cache hit does not connect. The
list uses the turn's cancellable context, so Stop cancels it before the model
runs. The decision is frozen for that turn in `mcp-mounts/` and a `mcp_catalog`
event. A later turn decides again. Restoring an already dispatched worker
rebuilds the names stored with that decision.

The first actual invocation, direct or proxied, connects under its running
tool's cancellation context. Tools from one server share a holder, which binds
that first entry, so later calls cannot silently reset server state. A proxied
call accepts a discovered remote name and arguments. Calling that remote name
as its own function returns `tool_not_registered` and, when the frozen
progressive catalog lists it on one server, the `call_tool` proxy that must
receive it. The remote tool is not executed, and the other calls in that reply
still run. Paging stays at the
default of 10.

Local commands use the captured workspace as cwd with the application's normal
access. Plan mode's read-only toolset excludes MCP before construction.
Within the workspace catalog only file reads, web search and web fetch
are eligible. `MutatingCatalogNames` includes every other entry by default,
including screenshots because capture creates a directory and an image.
The same decision applies at dispatch for retained workers.

A connection/discovery failure returns an MCP tool error while built-in tools remain
usable. Connection/discovery and actual calls each have their configured timeout;
waiting for an in-progress connection is cancellable. Calls and JSON results use
the existing tool transcript, result limit and Trace, preserving error identity
and `isError` across clipping. The shared call adapter checks required fields
and explicit property and homogeneous array item types against the connected
session's catalog before dispatch. Local rejections use the original call ID
and leave Registry admission open for a corrected call.
A remote `isError` with recognized HTTP 429 text also leaves admission open
and keeps the existing session. Its result retains the remote text and advises
verification before repeating the operation. Other remote tool errors block
admission. Only confirmed session expiry permits automatic replay.

An executing MCP proxy requests standard progress with a unique invocation
token. Only matching notifications for an active call reach the registry's
live output sink. It coalesces the latest one-line status into the existing
`tool_delta` stream. The status stays in the live UI and the final result
continues through the normal tool receipt path.
Compatible servers attach typed phase start and finish metadata to the same
notifications. Engine logs keep only allowlisted phase and outcome codes and
bounded timings, joined to the call outcome by the progress-token digest.

The inspection path owns a temporary connection and closes it after listing;
runtime calls use a session cache keyed by configuration fingerprint and
workspace, retaining at most eight idle workspace sessions per server/configuration.
Different servers do not evict each other's sessions. Reload retires unused old
configurations without interrupting calls in flight, and engine shutdown closes
remaining sessions. Cache eviction or connection failure can also close an entry.
Existing tools report `session_expired` for a stale entry. An executing task can
renew a binding once after local rejection of a stale entry or
protocol-confirmed expiry.
A Streamable HTTP tool call's local deadline records `timeout` with an unknown
remote outcome and guidance to verify it before repeating the operation.
It leaves the session and task admission available for subsequent independent
calls. A confirmed closure or failed renewal follows the task failure path.
A later turn rebuilds its toolset, and idle eviction can retire a session
between calls. The composer and Settings publish the same built-in exception
lists immediately. Settings
owns each MCP server's `enabled` flag. The composer lists that server's remote
tools and stores switched-off names on `disabled_tools`. A directly mounted
function with that name is removed from the next model request. On the catalog
proxies, the name stays out of `list_tools`, and `call_tool` for it returns
`tool_switched_off` without connecting or running it, including during a
running turn. That switch
does not retire the server session. `liveToolOffer` is the last manager
middleware, and each worker gets its own instance: the next model request
keeps only built-in tools this turn already mounted that those switches still
allow. An empty filtered list stays non-nil so ADK does not restore the
original tool list. A call that arrives after a built-in switch returns
`tool_switched_off` and does not run. A catalog tool or MCP server that was
off when the turn built its toolset is mounted on the next turn, which is
also when the manager prompt is rebuilt. Different
workspaces do not share local command state. This boundary supports MCP tools
only, without resource/prompt mounting or an OAuth flow. It neither grants a
remote server authority over the host nor treats tool descriptions as user
instructions; model-selected calls still have the same external-effect boundary
as other configured tools.

## Model service recovery

The provider pool applies `model_timeouts` at chat client construction. These
local Agent preferences apply to both account and personal providers. A
positive value overrides the corresponding provider budget, and zero inherits
it. An active client keeps its response-header and stream-idle limits. New
clients, including those opened for a stored turn's Retry, read the saved
preferences. The separate worker watchdog uses `swarm.agent_timeout_seconds`.

Chat requests obtained from `provider.Pool` share an in-process recovery gate
by URL origin, across provider IDs, models, roles and turns. Healthy calls stay
concurrent. A transient service/transport failure starts a 5/10/20/30-second
capped exponential cooldown; after it expires, one probe may run. A streaming
probe's first decoded nonempty body, reasoning or tool-call delta restores
concurrent admission while that stream remains open. Headers, role-only or empty
deltas, usage-only frames and error frames do not open admission. Only the
probe's final result changes the failure streak: a complete successful Generate
or drained stream clears it; a later transient failure advances it and starts
cooldown again without cancelling requests already admitted. Other calls admitted
during that probe cannot change its failure streak, including through late results
after a new generation starts. Non-streaming Generate has no intermediate
admission point. Chat Completions HTTP streams must have an SSE
`[DONE]` line or explicit response finish reason; an EOF without either is
`io.ErrUnexpectedEOF`. A constant-space body observer checks the fixed terminator
without retaining response content, and the relay preserves usage and errors.
Before the Chat Completions SDK sees a successful stream body, the adapter
removes comments and empty data while preserving the first blank separator
of each substantive frame. The wire bytes still renew the
transport idle deadline and count in Trace. Only decoded model output admits
sibling recovery requests. Diagnostic lines, payloads and read errors reach
the original decoder.
The Responses adapter instead requires a valid `response.completed` event before
projecting an explicit finish reason; a raw `[DONE]` is not a Responses completion.
A peer `INTERNAL_ERROR` read from an actual HTTP/2 response participates in
the same origin cooldown. For a worker using an ordinary function-only model
adapter or the independently authorized direct Gateway catalog, a reset
before a terminal frame or tool-call fragment grants one retry of that
model round. The worker closes and joins the failed ADK runner, then starts
the replacement with the pre-model state, completed tool receipts, the same
worker identity, and the remaining rounds and watchdog deadline. API error
prose, hosted execution, and caller cancellation cannot grant this retry.
The interrupted output keeps its original message ID and transport cause.
A replacement must acquire its response stream before it can mark the old
output recovered. Trace records each HTTP attempt and the original reset.

Cancellation releases a probe without clearing the failure streak. A caller
abandoning a stream must cancel its request context: closing the Eino reader
alone does not interrupt the SDK's blocked receive. Stop cancels that context.
Settings invalidate clients, not gates.
Gateway-hosted MCP executes inside the selected account model request. The
engine sends the manager's ordinary function declarations and reads the public
answer or terminal error. An explicit hosted MCP failure ends the turn without
an automatic manager resend or a new model-origin cooldown. Earlier tool
rounds may already have executed and incurred usage.

For negotiated Responses continuation, a known preflight refusal can rebuild
the full local input once, keeping settled tool results. The exact storage
preflight refusal disables storage for that send. An unavailable pinned route
clears the parent and rebuilds without the pin. The separate unpinned origin
route policy below still uses its own HTTP evidence. A typed
`response_state_unavailable` that returns from the adapter ends the attempt.
The adapter owns its automatic recovery budget. A refused stateless fallback,
a state commit failure in an HTTP error or stream, or a storage failure of
unknown phase returns directly. Model and hosted tool work may have executed
before a response commit failure.

On managed Chat Completions and Responses routes, the typed Gateway code
`logging_unavailable` can come before sending upstream or after execution.
The host ends the attempt and reports an unknown outcome without an automatic
resend or new origin cooldown. Settled tool results remain in the turn.

Trace records eligible continuation refusals and ambiguous Gateway failures as
`model_attempt_rejected` events, with the wire status, recognized code, phase,
recovery decision and validated Gateway request ID when available. The
decision describes what the adapter allowed. Stop can cancel the request before
the allowed send. A wire-confirmed unpinned Responses route refusal records
`return_refusal` on every attempt, including the final exhausted probe. The
existing origin policy decides what follows. Trace stores attempt metadata
separately from the logical model call and its usage.
Account capability checks reuse the tracked request's admission and source-policy
hold. Per-agent telemetry keeps that same gate identity, so a cancelled cooldown
records only the wait and never an HTTP call. Capability revocation is still
checked before admission on every request.
`models/provider/CapabilityAdmission.tla` checks this composition boundary,
including the historical nil-gate wrapper and a nil-guard-only accounting fault.
Its finite safety model is paired with the actual Pool/HTTP regressions.
The adapter's one header-timeout reconnect releases its failed permit and
waits at the same gate before resending. Response-header budgets start at the
actual HTTP attempt, after admission; the caller's context still bounds the whole
operation. This gate does not increase the ordinary model-error retry budget.
An HTTP-layer-confirmed 503 `provider_unavailable` with the exact message
`no healthy provider can serve this model`, fully received within the provider's
first-byte budget, has a separate route-recovery policy. Before Generate returns
or Stream is established, the recording wrapper keeps the same logical call
waiting and probes through this gate without consuming the manager's two
model-error retries or publishing interrupted/recovered generation events.
Every actual rejected request retains its own call record. The probe sends the
original model request and delivers its successful response directly; it adds
neither a health endpoint nor a second request after success.
Three consecutive confirmed refusals in that same logical call stop it. The
turn fails with a route-recovery exhaustion error, records no `model_retry`,
and does not auto-continue an open goal. The cap is
`DefaultRouteRecoveryAttempts` (3), not a wall-clock deadline or a YAML
setting. `models/provider/RouteRecovery.tla` checks that consecutive cap and
that the exhaustion is not another model retry. Success, a different error, or caller cancellation still ends the
wait earlier. Stop cancels waits and requests; explicit caller
deadlines and worker watchdogs still apply. Per-request header/idle timeouts and
the gateway's body limit do not define this recovery period. Ordinary 503s,
accepted requests that hang, and stream failures keep the existing bounded
model-error retries. Post-turn session briefing and automatic memory review are
skipped while their origin still has this route outage; a skipped review is not
a successful review or saved notes. Post-turn briefing, all memory reviews, and
conversation/schedule titles use `WithoutRouteRecovery`: they still participate
in shared admission and record real failures, but a routing refusal returns
without repeatedly probing up to their existing timeout. Manual compact also
disables continuous route recovery because it has no active turn cancellation
owner. Context-owned session briefing and auto-compact retain cancellable
recovery. Isolated policy classification bypasses this
route-recovery loop as well as the shared gate. Per-agent
recorders persist `model_backoff` waits on the original turn separately from
LLM calls. Origin waits carry `scope: "origin"` and an opaque, process-local
`cooldown_id` shared by every role waiting in that generation. PC/phone chat
and replay show one timed notice per conversation/generation and omit unknown
probe waits before valid content (`wait_ms: 0`); Trace retains each original caller observation.
Desktop/Web notice details aggregate callers from those receipts, including
zero-duration waits attached to an existing notice, without creating workers.
Rewind removes caller observations at or after its cut. The explanation does
not infer a failure of every waiting caller or identify the cooldown trigger.
Classification recovery uses `scope: "schedule_answer"`, the candidate ID and a
failure or deferred code. Chat displays transport recovery; invalid-response
attempts and invalid-budget deferral stay in Trace. The isolated
requests cannot start, recover or wait on this origin gate. Discovery and
embeddings retain their separate clients; no cross-process or server-wide rate
limit is implied. See `C-029` and
`internal/provider/backoff.go`, `internal/provider/model_backoff.go`,
`internal/provider/stream_completion.go`.

## Project description edits

Project turns read only the active `projects.system_prompt`. The manager's
`update_project_description` tool creates a single pending proposal on an
eligible human turn. The store checks project membership, origin, running
state, current text and revision before accepting a proposal. The engine
publishes the project-list change and reports pending review. No agent tool
can approve, reject or restore. Both editors send the proposal ID and the
revision the user saw. Rejection discards only that proposal.

A manual replacement, approval or rollback archives the previous text and
increments the revision in the same transaction. Any pending proposal then
expires. SQLite refuses unversioned replacements. A process with unrestricted
access to the user's account can still use editor APIs or change the database
schema. These checks protect application write paths and accidental SQL edits,
without isolating same-user processes.

## Conversation search

Embedding results commit as one update while the conversation still exists.
Deleting a conversation and committing its vectors serialize at SQLite; a late
provider response cannot recreate deleted data. Opening a legacy library or
rebuilding a restored full library prunes previously orphaned vectors.
Workspace searches share one in-flight walk per root. An invalidated walk may
finish, then refreshes warm one successor for the newest requested generation.


The desktop palette and the paired phone inbox query the same host
search service. The phone keeps instant matches in its loaded rows and
debounces a sealed `search_threads` request for ranked history matches on
the selected PC. Both clients use the PC's effective embedding configuration.
The response carries conversation IDs and bounded excerpts
without loading transcript pages. One worker per link cancels superseded
searches and runs the newest pending query outside the receive loop. The
phone opens a result through its ordinary conversation watch and discards
responses from an older query, PC, link or observed data generation.
The keyword index covers every retained user and assistant message in the
conversation. Opening an older database repairs documents that may have
stopped at the former size limit. The completion marker and indexed body
commit in the same write, so the next open only repairs unfinished documents.

The host also mounts `query_history` on manager and worker surfaces for new,
resumed and parked turns, including planning and Memory-off conversations.
`internal/engine/history_tool.go` contributes the current project/thread snapshot
and task-independent retrieval/evidence instructions. It does not inject peer
transcripts or curate a project summary. Empty SQL discovers current columns;
the model chooses SELECT/WITH queries and positional scalar parameters.
Project conversations bind the connection's TEMP views to that project before
model SQL executes, using each table's actual destination/owner relationship.
Predicates and parameters cannot change the binding. Standalone conversations
keep an unscoped history reader; a missing bound project fails instead of
falling back to that global view.
Each bound reader checks the conversation's membership against the ownership
tables inside its SQLite snapshot. A retained reader cannot keep its previous
scope across a move. The store verifies live read starts, report requests and
Registry inheritance against the inserted row and its owners before commit.
The engine publishes only confirmed receipts.
The tool response names each value in an object row and retains column order
separately. Schema discovery describes canonical identity/source fields;
arbitrary SQL labels do not acquire source authority. The engine formatter
applies the configured cap to the final object JSON and omits only whole rows.

`internal/history` opens an independent `mode=ro` connection and holds one read
snapshot through schema discovery, SELECT admission and execution. Trusted TEMP
views exclude private recovery checkpoints and mask non-history tables/views;
single-statement/schema checks and actual EXPLAIN root-page/function checks
prevent bypass. Public history remains original rows. The pinned SQLite driver
does not retain its context watcher during Rows.Next, so a private row collector
under one ExecContext aggregate step owns the cancellable scan. User SQL cannot
call this collector. Queries use a five-second cancellation budget and the configured
tool result-character cap; complete omitted rows produce explicit truncation,
never a silently shortened original. Old query results can be microcompacted
and reread. These guarantees cover this query connection; full-access filesystem
and exec permissions remain the existing access model. See `C-036`.

The project menu creates an explicitly titled conversation and submits
`history_report:true` through the normal start-turn endpoint. Its
`history_report_requested` event must be durable before the model builder runs;
the request cannot become an answer to a pending question, a queued follow-up
or steering. Existing drafts and global model/settings values are not changed.

`history_read_guard.go` persists `history_read_started` before executing the
reader, with a host-supplied original turn owner inherited by workers.
The guard checks caller cancellation before and after waiting for the
shared event publication lock.
Once the lock is acquired, the owner lookup, receipt and read share a single
five-second budget capped by the caller's deadline. The lock is released
before running the read-only SQL. Admission failures log the stage and
timing without copying query arguments or returned text. A failed guard
returns no history bytes and records an answer-admission failure. This
event proves admission to a read attempt, not a successful query or independent
verification. Only an explicit request, on this turn or along its inherited
Registry lineage, requires the manager to use the versioned JSON protocol in
`history_report.go`; `historyPrompt` adds that protocol only for such a
manager. An incidental read in an ordinary turn is a lead and keeps the
ordinary answer. The shared tool description defers report selection to
the manager's System prompt. Graph configuration does not select an
answer format. Workers pass source references back to the manager.
The protocol supplies canonical `{kind,thread_id,seq}`
references and separate proposals/questions, never model-authored excerpts,
authorship or approval fields. These three history events are engine receipts:
the desktop reducer (`frontend/src/lib/transcript-trace.ts`) keeps them out of
chat and shows them only in the Trace Full log, and
`internal/engine/event_kinds_ui_test.go` requires every stored kind to have an
explicit reducer decision.

When the host actually reuses a parked Registry, or restores executable/unread
worker state into a fresh one, it saves `history_registry_inherited` with the
original `source_turn_id` before occupation or worker restoration. The claim
keeps Stop/idle ownership serialized while that edge is admitted. Missing or
conflicting ownership fails without detaching the previous Registry; settled
archives do not by themselves establish inheritance. Indexed same-conversation,
forward-turn edges carry earlier read/request state to successors without
rewriting a worker's original owner. An unrelated fresh Registry has no such
inheritance. Edit/resend reads the original explicit-report marker before the
rewind deletes it and records that choice on the replacement turn.
Claim preparation uses a cache-free `readRestoreSnapshot`; ordinary startup's
`loadRestoreSnapshot` still seeds generation state from that same single read.
This keeps a held runtime claim from waiting on a generation notification's lock.

`history_answer.go` resolves each reference through the Store and replaces
manager prose with one host-rendered report. Complete source text, errors,
attribution, dates and original sequence namespaces remain intact. Model
proposals are escaped plain text in fixed suggestion groups; image references
are marked as uninterpreted. A citation is not an entailment or approval check.
The full rendered report must fit the configured result budget; it is refused
rather than shortening a source. The existing private pending-answer payload
stores the typed request, canonical source snapshots and rendering. Pending
restoration rechecks these sources, and the publication transaction rechecks
membership and the exact snapshot before atomically accepting it. Accepted
answers retain their frozen rendering. Nonempty `report_schedule.findings`
uses the same protocol before committing its scheduling action; correction or
recovery does not repeat an already committed rearm or receipt.

⌘K is `GET /api/search`, not a client substring on sidebar titles. The store
always maintains an FTS5 trigram index (`search_docs` / `thread_fts`) of
titles, standing goals and user/assistant messages — tool JSON stays out so
hits are not drowned in keys. Queries shorter than three runes use LIKE, which
is why two-character CJK still matches. A configured embedding model enables
semantic search. Settings → Models → Functional models selects its source and
name, and a Gateway profile may supply a preset. Queries use cosine ranking
against `search_chunks` and fuse the result with FTS by reciprocal rank fusion.
The embedding provider and model together identify the vector space across the
library. Changing that configuration rebuilds vectors in the background. The
engine refreshes the index after conversation and transcript changes.
SQLite triggers mark pending keyword documents in the source transaction.
Both keyword query paths skip these IDs until a verified rebuild commits.
Opening the store repairs missing FTS hooks, missing documents and pending IDs.
`App.Shutdown` stops the worker before closing SQLite.

## A turn, end to end

1. **`POST /api/threads/:id/turns`** → `engine.StartTurn`. Body is
   `{text, images?, files?, from_event_seq?, history_report?}`. Pasted images are decoded,
   sniffed, stored under `$ZWAI_HOME/inputs/<thread>/` and sent as eino
   `UserInputMultiContent` (caption in a text part, not also on `Content` —
   OpenAI cannot marshal both), not as workspace files. The conversation's
   model receives the multimodal input and the transcript retains image
   references for later turns. Pairlink sends the stored image IDs on user and
   steer events, including history. The phone shows a View image button for
   each attachment and issues conversation-scoped `input_image_chunk` requests
   for the chosen image after a tap. A `/goal <objective>`
   body (identifier split, glued CJK, fullwidth `／`, IME punctuation `、`) pins the standing
   objective and starts or steers; the stored user message is the objective.
   One turn per conversation
   at a time; a second request while one runs returns `409` — except
   a live `/goal`, which steers this turn, and
   `from_event_seq`, which prepares the replacement, interrupts the active
   turn if needed, and commits the cut, its replay marker and the new input
   together. A history report commits its request marker with the admitted
   turn and input. Plan implementation commits its marker with the accepted
   draft and execution mode so recovery preserves the original implementation
   identity. An edit carries the planning restriction from its editor and
   the prepared replacement's mode. The cut transaction compares that mode
   with the thread before deleting anything. A missing or different mode
   rejects the edit with no rewind marker. The original history, queued rows
   and parked owner survive. The PC editor reopens with its submitted text
   and restriction after refusal. Ordinary Enter while running **queues a
   follow-up** with its attachments (`POST /api/threads/:id/deliver`, mode
   `queue`). The queued message starts as the next turn after completion or
   failure. Stop, cancellation and restart keep it queued.
   Clicking a waiting row deletes it and loads the
   text into the composer; Enter while the turn is still running enqueues a
   new follow-up at the back. `PATCH …/followups/:fid` still rewrites one row
   in place for other clients. **Steer** / ⌘Enter injects into the current turn
   (`POST /api/threads/:id/steer` or `…/followups/:fid/steer`) at the next
   model boundary — it does not kill an in-flight tool, and it does not
   rewind. When that turn has already ended, Steer on a queued row starts
   that text as the next turn instead of leaving it in the tray. **Interrupt** on the unread-steer pin (`POST …/preempt`) cancels
   the current manager tool/generate (nested epoch ctx) so those steers drain
   on this turn; workers stay up. **Delete** on one bubble
   (`DELETE …/steers/:seq`) retracts that inbox item (`steer_retracted`).
   The pencil does that retract and loads the caption into the composer, so
   Enter queues a follow-up instead of leaving the steer in the inbox.
   `PATCH …/steers/:seq` still rewrites one unread caption in place
   (`steer_revised`) for other clients; images on that steer stay.
   Stop is still `POST …/interrupt` (turn ctx).
2. The runtime loads the conversation's transcript from the database (reduced
   to user/assistant messages, so context stays bounded; `/compact` and
   in-turn auto-compact further
   skip `seq <= compact_through_seq` and inject the briefing into the manager
   extra). Manager `agent_message` events are stored as assistant rows as they
   land, and replay also folds any that only exist on the event log — a
   force-quit used to leave the UI with answers the next model call could not
   see. Message reconstruction and missing-answer recovery share the filtered
   Store reads; tool-message bodies and unrelated event kinds
   are not loaded. Opening a PC conversation starts its tail page alongside
   detail/usage reads, paints that page immediately and merges later metadata
   without replacing a newer transcript. The detail's rune compact hint still
   uses this same replay as the next model turn. It then resolves the
   conversation's model (`threads.model`, empty = that provider's default; the
   composer lists every catalog name of endpoints still switched on, grouped
   by provider — `enabled: false` stays out of that list and out of the paired
   phone catalog, and a conversation already on it keeps the name), builds a
   `swarm.Registry` with the configured limits, and builds the toolset anchored
   at the new conversation's task-local `work/`, or its original workspace
   for a legacy conversation. The registry's `ToolOutputBinder` is
   `tools.BindExecOutput`: live `exec` chunks become `tool_delta` events; other
   tools are left alone. The model still receives one JSON `tool_result`.
   `/plan` on an idle conversation sets `plan_mode`. A live turn returns
   `409 busy`. A prepared start with a superseded tool set or plan revision
   returns `409 plan_changed`. Implementation changes the mode together with
   the admitted turn and the accepted plan revision. Saving a plan and
   committing its implementation share a short lock.
   While planning, write/edit/exec and similar are unmounted; `ask_user` and
   `propose_plan` stay. Entering plan pauses an open `/goal`. `ask_user` is a
   manager-only tool that blocks the same ReAct turn (`awaiting_answer`) until
   `POST /api/threads/:id/answers`. Composer Enter while waiting is Other, not
   a follow-up. Answers bind to the shown turn and call when the client has
   those identities. The first valid answer owns the receipt through waiter
   pickup and handoff. During parallel tool execution, one admitted question
   owns that slot and sibling calls receive a tool error. Workers cannot ask.
   `propose_plan` writes
   `$ZWAI_HOME/plans/<thread>/PLAN.md` and emits `plan_updated`. Implement
   clears the flag, remounts those tools, and starts an execute turn with a
   generic cue (it does not resume a paused `/goal`).
   The manager's proposal tool starts with the draft used to prepare its
   prompt. It advances that snapshot only on its own successful publications.
   The comparison and publication share the editor lock. A different saved
   draft returns a `plan_changed` tool result without a file write or event.
   The banner binds the click to the displayed thread and the exact Markdown
   it rendered. It hides Implement during editing, including the asynchronous
   save. A rejected save keeps the edit open. HTTP compares the reviewed
   bytes before preparation, then the existing claim transaction checks the
   same snapshot again. A conflict can refresh the draft but never retries
   implementation. Legacy clients without a snapshot select the saved draft.
   Implementation reads the published thread draft exclusively. A failed
   save can leave a different on-disk copy that the editor cannot display.
   The conversation prompt includes the draft only during planning.
   `prepareManagerRun` separately attaches execution instructions for the
   admitted implementation, including a resumed turn identified by its
   durable `plan_implemented` event. A stored body, an input label and the
   words of the generic cue cannot authorize execution on their own.
   On explicit implementation, match project references against the
   submitted plan while retaining the generic execution cue as the visible
   turn input. Admission stores a private SHA-256 digest of the approved
   body on the turn in the same transaction as the initial event. Startup
   recovery and manager setup check that binding. A changed body or absent
   approval event cannot resume a bound implementation. Tagged and parked
   workers use a matching body only for retrieval and skip a later draft.
   An unbound historical worker retains its original input for retrieval.
   Failure retry and the phone's eligibility hint exclude a turn with an
   implementation binding, an implementation event or a nonhuman input
   source. An unmarked historical turn retains
   the prior input fallback. Startup recovery of an admitted, unfinished
   implementation still restores its own approval.
   The implementation cue is a turn-local user message. Omit it from
   later conversation input, decision context and new summaries. An
   untagged copy must match the exact cue, the first user row and its
   own implementation event, with no corresponding human message.
   Preserve actual human quotations and the durable record.
   Paused objectives expose no completion, blocking or reopening tools.

   The default terminal client uses this engine. The standalone terminal
   session consumes the explicitly submitted draft before attempting model
   installation. It configures manager and worker tools for the current mode
   on each run and omits held objectives. It keeps the draft after leaving
   planning or an installation failure.
   Planning keeps discovery, peer inbox reads and the current wait list.
   It omits peer sends, mutable scheduling tools and their instructions.
   If the conversation mode cannot be read at manager setup the run fails
   before any manager request.
   `conversationToolsForExecution` filters workspace tools before returning
   them to any caller. A worker restored by its original turn tag uses that
   same filter even when its registry rebuilds separately. A failed lookup
   of the worker's mode limits task panels to `read_panel_state`.
   `turns.plan_mode_at_start` records the effective mode of an admitted
   request. Retry compares it with the conversation before assembling tools
   and rechecks the live mode under the runtime lock before reopening.
   Crash recovery checks before constructing workers. A separate check
   before the manager runs rejects a changed mode on a marked turn.
   A restored worker uses the more restrictive of the two modes, including
   when a later check resolves a worker by its original turn tag.
   An older database can have a NULL marker. Use the first recorded plan
   transition associated with that turn, falling back to the current mode
   only when no such signal remains. A history read error stops recovery.
   Graph recording used to be switchable independently of planning, so an
   old graph read-only flag cannot identify the workspace mode.
   For existing worker generations, `liveToolOffer` reads the current
   thread's planning flag once per model request and again at dispatch of
   workspace mutations, MCP calls and panel writes. A missing mode withholds
   those operations. This check applies to both invocation APIs. It neither
   cancels a call already admitted nor changes the worker's lifetime.

   Outside planning the manager also gets `schedule_wake`, `schedule_task`, `cancel_schedule`,
   and `report_schedule` next to `ask_user`. `schedule_wake` does not take an
   id. It arms or replaces the open wait on this conversation and persists
   the conversation's project on the wait. Moving a conversation updates its
   wakes' project attribution in the membership transaction. The host
   assigns the id. An optional id on that tool is a name the model invents
   on the first arm, when nothing is listed to copy. `cancel_schedule` is
   what takes an id, copied from the open-wait list. A leftover id on
   `schedule_wake` is honored only when it names a live wait on this
   conversation. Any other leftover id is not a name and does not fail the
   arm. An id that names another conversation, or a wait that is no longer
   active, still fails. Successful arming receipts retain `cadence` and add
   `kind` (`thread` or `independent`), `cadence_type` (`delay`, `every` or
   `cron`), explicit `delay_s` / `every_s` / `cron`, the persisted RFC3339Nano
   `next_run_at` and `armed_this_turn:true`. The answer check binds actual
   successful tool receipts and still verifies current persisted rows.
   `schedule_task` fails unless the current turn is
   human-originated (`!GoalContinue && !ScheduleContinue && !ImplementPlan`).
   `report_schedule` fails unless `ScheduleContinue`; empty findings are
   quiet. `next_in_s` rearms an already-active interval, or a delay that
   turn admission marked `done`, as recurring `every_s` under the same cap
   transaction as create/resume. A report without an actual rearm returns
   `armed_this_turn:false` without a next-run time; `ok:true` accepts the
   report action and does not promise a future check.
   Before either thread-wake arming path, the engine resolves durable human
   policy from the original effective `user_message` and `steer` events. A
   dedicated read-only model extracts `deny`, `allow`, or `unchanged`, with an
   exact source quote; it does not run tools or decide from task keywords.
   Deterministic validation proves source identity and an exact quote; the
   semantic decision still depends on that model's interpretation. A cached
   denial cannot be reclassified away by later manager output.
   Decisions in `thread_wake_decisions` are cached against the source event seq,
   event identity and effective-text fingerprint, outside
   compressed replay. Only a later explicit human `allow` releases `deny`.
   Human Cancel wait actions through HTTP DELETE or phone `cancel_wait` also
   supply authority directly: cancellation of a thread wake and its
   `schedule_cancelled` event (`role:human`, `text` is the schedule ID) commit
   together. That structured action denies further manager waits on the actual
   wake target, even when its origin is another conversation. It needs no
   classifier decision or fabricated human quote. Ordinary “continue” input
   leaves it in force; only later explicit human allowance releases it.
   Model cancellation and standalone cancellation do not create this denial.
   A consumed one-shot or an earlier manager cancellation is not a human
   action: the first human DELETE still atomically cancels that row and records
   the denial, preserving the running check and its real result. Duplicate
   DELETE matches a prior local human receipt on the same target and exact ID;
   it cannot add a new denial after later permission. Deleting terminal history
   does not start a goal turn. Cancellation rechecks the selected target inside
   its transaction; destination editing rechecks actual active/paused status
   before freezing old run kinds or changing fields.
   `models/scheduling/ScheduleAuthorization.tla` models these authority and
   mutation interleavings independently of the lifecycle and stream models.
   Its finite human-input semantics and transactional steps are assumptions;
   the real HTTP/Registry/ADK and storage regressions in `docs/TESTING.md` bridge
   the protocol to implementation.
   The orthogonal `models/scheduling/WakeConsentTimeline.tla` checks two
   schedule IDs through two explicit allowances and two first cancellations,
   independently of classifier completion order. It compares both authority
   and the latest original source; it does not duplicate the row lifecycle model.
   Classification is lazy: ordinary work makes no policy model call until it
   attempts to arm a thread wake. Each verification has a total 30-second
   deadline, including cancellable waiting for the conversation's classification
   gate, and classifies at most 16 uncached human inputs. Successful decisions
   persist, so another call in the same turn can continue classification.
   `models/scheduling/WakePolicyBackfill.tla` checks this progress and the
   write-time recheck when a human instruction arrives between them.
   An extraction failure while the context is live suppresses another request
   for that input in the same turn. A deadline or cancellation leaves that
   input available to a subsequent call.
   Manager output, peer data, schedule prompts and summaries are not human
   authority. The tool checks the policy and the schedule mutation transaction
   checks it again, so parallel calls or a late human prohibition cannot arm
   a wait. `thread_wake_prohibited` and `thread_wake_policy_pending` refusals
   leave the wait row unchanged, emit no `schedule` event, and retain the human
   source event seq, text and exact quote in a classified denial's tool-result
   Trace. A human-cancellation denial instead retains `source_kind` as
   `schedule_cancelled`, the source seq and schedule ID, with an empty quote.
   A pending refusal reports incomplete classification, with the first pending
   source seq and remaining count when known. `retry_same_turn:true` asks the
   manager to continue with the same tool call. Reports without
   `next_in_s`, including `keep:false` cancellation, remain available; a
   refused recadence does not partially cancel the wait.
   New scheduled turns persist their claimed-run binding before the runtime
   launches. Goal-bearing restored scheduled turns validate the same binding
   through the shared entry gate; only an empty or identical binding is safe,
   and a conflicting claim must not be overwritten or finished as this turn's.
   Automatic and manual one-shot fires reserve the schedule in memory during
   preparation. The active schedule continues to occupy its slot. The turn
   admission transaction rechecks the observed execution fields and writes the
   consumed cadence, count, timestamp, bound run, turn and input together. A
   late busy skip leaves an eligible wait due for the next idle tick. A
   cancelled or paused row or changed execution fields refuse admission. If
   the process exits before admission, the replacement can claim the armed
   row once due. After admission, recovery keeps the bound run and turn IDs.
   A standalone fire selects the earliest standalone findings, error, or
   running receipt with an unarchived conversation in its project. A quiet
   automated check preserves the result conversation when it already holds
   findings or an error. Selection checks a reused conversation's planning
   and running state before claiming a fire. A recurring claim refused because
   the target became busy or entered planning settles as a skip in the same
   transaction that restores the count, prior run time and check link it still
   owns. An unbound final claim reserves its active slot through admission or
   rollback. Restoring the next slot preserves any intervening pause or
   cancellation. Schedule HTTP responses use the same destination query and
   augment durable running runs with one-shot claims
   and live target activity. Deleting a done standalone schedule keeps its
   result, files and run history. Resuming an overdue recurring schedule
   computes the next slot from the cadence read inside the patch transaction.
   Goal completion binds the exact current turn and claimed run. Its still-active
   claimed manager thread wake, or a manager wake armed by this turn, conflicts
   with completing the goal while it still points to that conversation;
   the manager ends that wait before completing. The reverse tool
   order also refuses to rearm the same continuation. A lifecycle tool lock
   serializes parallel calls, and store transactions recheck the persisted
   scope before mutation. `schedules.armed_turn_id` binds each tool arm to
   its exact turn in that transaction, so a consumed one-shot followed by a
   newly created wake ID cannot evade completion checks. The field is internal;
   it is not exposed in schedule JSON or inferred for historical rows.
   Completion fields and the `goal_complete` event
   commit together under the event-order lock; only committed events broadcast.
   Human-created, independent and retargeted waits keep their separate lifecycle.
   Existing completed records are not inferred wrong or reopened from prose.
   `schedule_wake` and that recadence in the same turn record one `schedule`
   chip; a cancel in between still records the next arm. The transcript
   drops a second armed chip for that id in the turn, so a reload of an
   older log does not paint two live cards.
   Cancelled and paused rows stay dead. Omitting `id` on `schedule_wake`
   fails the tool if listing wakes fails, instead of minting a second row.
   Workers get JSON deny stubs (`workers cannot schedule`).
   The manager prompt has a generic `## Waiting` section after Asking the
   human: when human policy permits, gated progress calls `schedule_wake` and ends the turn; it must
   not spin, block a tool, or wait for the human to remind it. A parallel
   `exec` that sleeps and then checks progress is fine. Estimated remaining
   time is biased short (about a third, then that interval) so a finish is
   noticed soon; extra checks are expected, and a named clock time the human
   asked for is still honored. `exec` shortens a sleep of five seconds or
   more to about a third of that duration so a padded wait cannot hide
   inside a blocked tool. Open wakes for this conversation
   are injected in extra (`## Scheduled`) so the
   model can upsert. The list carries exact kind, cadence fields and
   RFC3339Nano next-run time. Answering guidance
   requires copying supported scheduling facts without conversion or rounding;
   only `armed_this_turn:true` permits calling an arrangement new this turn.
   Automatic goal and scheduled cues do not offer independent task creation.
   Waiting and scheduled-check cues defer to the persisted
   human prohibition; compaction and restart do not erase it. Its runtime
   System message carries only the source event seq and at most 256 runes of
   the quote, so a long original message is not repeatedly restored after
   compaction. Refused-tool Trace retains the full source text and quote.
   A pending wake is the next `/goal` turn — ending a
   wait-turn does not imply an immediate auto-continue. Cancelling that
   wake while idle starts the next pursuing turn; a cancel during a live
   turn restores auto-continue when that turn finishes.
   A successful turn with an armed next wake parks its worker registry, even
   without `/goal`, so the next scheduled turn reuses the same worker ids and
   in-flight model calls. The current claimed one-shot alone does not count
   as a next wake. Cancelling or pausing the last wake while idle cleans up
   parked workers when no executable goal remains. A failed scheduled check
   also hands workers to an executable goal or active same-thread wake
   (`worker_ownership.go`), retaining their registry, IDs and in-flight calls.
   Goal ownership excludes blocked/completed/capped/idle goals and an exhausted
   automatic-turn budget. Plan mode prevents both goal and wake execution, so
   neither grants worker ownership; a consumed one-shot alone is no owner.
   The engine durably records `workers_retained` with the owner and exact live
   worker IDs before parking and before the manager error, then rechecks owner
   revocation after releasing the manager. A failed receipt write cannot grant
   retention. Stopping parked work completes its conversation-wide cleanup
   recording/publication attempt under the runtime claim lock before detaching
   the old registry; the next registry cannot overtake that attempt. Cleanup
   uses existing best-effort recording: storage failure warns and does not
   promise a durable receipt or grant ownership to stale workers. Actual
   cancellation and close run outside that lock so worker callbacks can finish.
   The turn/run remain errors and the run remains unread; neither
   automatic goal blocking nor immediate goal continuation follows an isolated
   check error. Another scheduled fire or explicit user action collects the
   same workers. Interrupt, absent ownership, context-window exhaustion and
   the worker-watchdog failure limit retain their stop/cleanup boundaries.
   Before a scheduled turn returns from `runManager`, its current final text
   and durable tool-result/report events are checked (`schedule_completion.go`).
   With automatic tool selection, a text result that passes the tool-markup
   and answer checks can finish through the existing findings fallback.
   A confirmed preamble without a result ends in an unread error. A blank final with no
   real tool result or report preserves the transcript and continues once
   in the same registry and turn. A second empty response remains an error.
   Model-error cleanup results are excluded. Explicit empty reports retain
   precedence over final text for schedule findings and unread. Separate Chat
   visibility is decided on the successful terminal event. Run now and a
   live transcript view at any point during a scheduled check retain the
   turn across navigation, replay and recovery. The PC's visible conversation
   stream and the paired phone's current foreground transcript register
   views. An unattended successful check with no findings hides its turn and
   late review notice from Chat after completion. Ending a check does not
   prove external work or replace the standing goal completion boundary. Ordinary turns also obey
   the worker-collection admission boundary described above.
3. The manager's system prompt is generated per turn from the live toolset, the
   workspace path and a snapshot of the host
   (OS, architecture, kernel, shell, date, timezone, user, home). It is
   task-agnostic: no example task, filename or domain word is baked into it.
   It carries delegation policy; call details and the live concurrency cap
   are in the delegation tools' own descriptions, which are the only copy
   (`managerSurface` in `prompt_test.go` asserts on prompt plus descriptions).
   With the same tool configuration, everything before the `## Workspace path`
   section is the same for conversations on a host and day; that section, then
   the personality, project and goal text below, are the only
   conversation-specific bytes. A provider
   that caches by prefix can therefore serve a new conversation's first call
   from another's (`TestManagerPromptSharesItsPrefixAcrossConversations`); the
   path used to sit mid-prompt and ended the shared prefix there. The workspace
   path keeps its exact selected bytes, including trailing whitespace.
   Answers are markdown. When two or more comparable quantities would be
   easier to see as a plot, the manager is told to emit a `chart` fence,
   keep the prose to the takeaway, and not restate the same series as a
   list, a markdown table, or emoji (bar, line, area, pie JSON). The UI
   paints the plot and offers the same rows as a table behind a tab.
   The manager is asked to compose chart JSON only in the final answer
   to reduce overlap with private planning text.
   `ManagerPrompt` in `internal/engine/prompt.go` instructs proactive delegation
   when either time or quality benefits, with reassessment as work develops.
   One worker may provide independent review or a second approach even when
   the manager must wait; large/noisy context isolation is another use, not a
   prerequisite. Work without useful benefit stays local. The `/goal` reminder
   preserves this policy, as does the TUI's shared manager prompt. Explicit user
   constraints and concurrency caps apply; workers have distinct roles and output
   paths. The manager verifies evidence and the combined result. These are model
   instructions, not a deterministic runtime rule that forces a worker count.
   When `personality.instructions` is set, a Personality section is appended
   next: personal preferences, not a task. A project's instruction, notes and
   skills index follow it, then a standing `/goal`, open wakes on this
   conversation, an open `/plan` (or the
   accepted plan body on the execute turn), and a `/compact` briefing
   so those are the most recent thing the model read. If personality and a
   project instruction conflict, the project wins. Empty personality omits
   the section. Sub-agents do not receive it.
   While a `/goal` is open the manager
   also gets `complete_goal`, `block_goal` and `reopen_goal` during active
   execution, plus the ordinary checklist tool described above. After a clean `done`, if nothing is queued, the runtime starts the
   next turn itself until `complete_goal`, `block_goal`, an ordinary failed turn that
   is not a recoverable model error (the banner then shows that turn's
   public error), a
   clear/interrupt, or
   `swarm.goal_max_auto_turns`. A truncated tool-call JSON, a `429`, a
   dropped stream, or a mid-stream TCP read timeout (`operation timed out`
   / `i/o timeout`) retries in-turn then auto-continues on ordinary turns.
   Scheduled errors keep their failed outcome without immediately starting a
   goal turn, including after transient retry exhaustion. Truncated tool
   arguments are refused before that next model request is sent. The `model_retry`
   reason and the turn error name which side failed: the model returned a
   tool call that was not valid JSON, or the model service (rate limit,
   unavailable, dropped connection, idle). Interrupt pauses an open goal (`goal_capped`)
   until the human explicitly resumes with Start (HTTP `goal_resume` or phone `resume_goal`) — the banner Play control
   is resume, not a gap between auto-continue sessions. A `/goal` turn ends
   when the manager stops calling tools (a final assistant message with no
   further tools). The runtime then starts the next turn, unless a pending
   wake is armed — that wake is the next turn. In-flight sub-agents stay on
   the parked registry for that fire; yielding does not cancel them, or the
   next check reads the cancel as a process death and resumes the same ids
   only to have them killed again. Token pressure
   compact in place; it is not a turn boundary.
   A wait-only or empty continuation with pending work can start a
   continuation that waits on the retained registry before requesting the
   model. The wait is interruptible and does not collect the result. An empty
   successful continuation with no pending worker records `goal_idle`.
   Up to 64 activity rows per continuation are compared by canonical action
   and observed result, excluding elapsed execution time and graph references.
   Two unchanged continuations prompt a different approach. Three pause with
   `unchanged_results`. New counts, completed conditions and worker activity
   break the streak. A larger window skips the comparison. The existing
   automatic-turn ceiling still applies.

   Failed model turns retain their error status and never count as idle.
   After in-turn recovery, three consecutive ordinary failures pause pursuit.
   A separate manager recovery guard compares recent mutating catalog and MCP
   calls by tool name and normalized JSON arguments across the failed attempt
   window. It blocks a repeat until a later model request receives a successful
   independent local inspection. This bounded comparison cannot establish
   semantic equivalence or prove external effects.
   A capped, blocked or idle goal stays paused across ordinary human sends. Those sends use the ordinary manager iteration budget and cannot extend a ReAct slice merely because the goal exists. A per-turn System section identifies the human request as the deliverable: tools may answer it, but the paused objective does not authorize new investigative workers. Only unpaused pursuit resets its consecutive auto-turn count on a human send. The open-goal prompt asks once for completion criteria when the objective has no observable deliverable or stopping condition; this is model guidance, not a text classifier or automatic completion rule.
   `swarm.goal_session_max_iterations` is only eino's ReAct slice — hitting
   it extends the same turn (no confirm, no new session, no auto-continue
   spent). In-flight sub-agents are parked
   on the registry and handed to the next session. `Registry.SetHostNotify`
   keeps their tool rows and `finished` events flowing after the manager
   `RunWith` returns — restoring a nil sink used to freeze Agents on
   starting with an empty pane. The UI follows that:
   manager `done` does not mark those workers finished — only a `finished`
   event or a `cleanup` kill does — so Agents cannot say Done while
   `wait_agents` is still blocked on them. Before the next start the
   engine copies this session's last manager answers into the rolling
   session briefing, refreshes that briefing from new events (capped,
   newest-first, on the provider idle timeout — not a 15s cap; a failed
   refresh stamps the token watermark so the next Generate does not
   resend the same payload), then
   folds when context is at or above the compact trigger, or when the session
   briefing has moved since the last compact. A confirmed window uses
   `swarm.goal_auto_compact_percent` of that window, kept
   `max(swarm.compact_output_reserve, swarm.max_completion_tokens)` tokens
   under the ceiling, because the request's `max_tokens` is counted against
   the window. An unknown
   window uses `swarm.auto_compact_tokens`. Automatic and manual scheduled fires
   cap the known-window trigger at that same setting before each manager request.
   This leaves the model catalog and ordinary goal trigger intact.
   Unbilled replay, including tool
   results, estimates ASCII and non-ASCII text plus message framing before that check;
   event-log session memory uses the same estimate. A context-length rejection
   stores a lower per-model window when the error names a smaller ceiling,
   and folds once. The transcript names that window rejection. A second
   rejection ends the turn. A repeating schedule is paused so the next tick
   cannot send the same prompt. A
   explicit `PATCH` `goal_resume` (or Start / phone `resume_goal`)
   clears a block, cap or idle pause and starts pursuit again. A human message
   only answers its own turn while the goal remains paused. An in-place edit (`PATCH` `goal_edit`)
   keeps the current status and, if a turn is running, steers the new text in.
   On a project conversation it also carries the project's instruction, its
   notes with how full they are, and an index of its skills — names and
   one-line descriptions only — and the manager gets the three memory tools on
   top of the toolset. A write that would exceed the notes budget or the
   per-note cap is refused with the current notes, how many characters over,
   and (for replace) the matched note, so the manager shortens or drops rather
   than retrying the same text. A create that collides with an existing skill
   is refused and names that skill — patch, do not mint a twin. A note that
   restates a recorded skill is refused the same way. Sub-agents receive the
   same notes snapshot and skills index, and `skill_view` so they can open a
   recorded procedure. They do not get `memory` or `skill_manage`: a worker
   that wrote to the project's memory would be writing about work the manager
   had not yet accepted. Their final message is the task result; they may
   append a short durable convention or procedure for the manager to store.
   Most tasks have nothing to add. They also get the same host snapshot as
   `WorkerPreamble`, because they run the same `exec` and would otherwise
   invent the wrong userland. That preamble (`WorkerEnvironmentPrompt`) also
   names the shared workspace and says relative and directory-less paths
   resolve there: the host section names the home directory, and a worker
   without the workspace beside it took home as its base and searched the
   whole disk. The `spawned` event stores that instruction in
   `text` so the Agents tab, a reload, and `zwai trace` can show what the
   worker was actually told.
4. `Registry.RunWith` drives the manager. Before each manager Generate,
   `BeforeModelRewriteState` middleware first clears older **replayable**
   tool results (file bodies, listings — not spawn/memory) once billed or
   estimated prompt tokens exceed the compact trigger (percent of a confirmed
   window, else `swarm.auto_compact_tokens`, also capped at that setting on
   scheduled checks). If that is insufficient, it folds older messages into
   a briefing. Replay carries each message's private conversation and sequence
   identity through checkpoints. Only folded occurrences advance the compact
   watermark. Retained replay rows never become a second copy on persistence.
   The preferred
   briefing is the conversation's rolling **session memory** (refreshed
   from the event log at token/tool breakpoints, newest events that fit a
   hard rune cap, tool results clipped harder than answers). A briefing that
   is a `Tool:`/`Human:`/`Assistant:` transcript or pasted exec JSON is
   refused: `compact_summary` / `session_memory` stay, the `compacted` /
   `session_memory` event carries `err`, ADK state is not folded. Only when
   the session briefing is empty
   does it call eino's `adk/middlewares/summarization` with
   `UserInstruction` set to the same task-agnostic compact prompt (the
   default coding-agent template is not used). `DefaultFinalize` is not:
   it would drop the in-flight ReAct tail. The briefing is streamed
   (Codex-style) even though eino calls Generate — a wrapper drains
   Stream. Silence between chunks uses the provider idle timeout
   (`timeout_seconds`). After the briefing, worker identity and current status
   are rehydrated from the conversation's lifecycle events — not only this
   turn's, and not salvaged from compactable messages. One System JSON snapshot
   (`runtime_worker_roster`) replaces any older snapshot while the real
   in-flight tool tail stays intact. It includes running and finished workers;
   no synthetic assistant `spawn_agent` calls or successful tool receipts are
   inserted. Summarizer errors are
   swallowed (recorded, turn continues uncompacted). The keep-or-delete
   comparison is `TestCompactEffectComparedWithEinoDefault`. The transcript
   the human sees does not change: compact is a view, the event log stays
   the extract source. A live `compacted` event (`seq` 0,
   `phase: start`) is the compressing notice; the stored event has
   `auto: true` and the token counts. Successful compaction is secondary
   text status, with token counts when present; a labelled disclosure expands
   the full `summary` inline. Failed compression retains its notice card. It spawns sub-agents, which run
   concurrently under `MaxConcurrent`, each with a watchdog timeout. The
   manager tools refuse a spawn or resume that would pass the cap, so a
   larger batch does not sit on the roster waiting for a slot. The cap is
   a resizable gate, not a channel minted once: `PUT /settings`
   calls `ApplyLiveSwarmLimits` so workers already queued by a programmatic
   `Spawn` on a live or parked
   `/goal` registry see the new budget without a restart. Lowering the cap
   stops the newest holders until the running set fits; the earlier holders
   keep their slots. The schedule ticker's frozen caps (active waits, min interval, default
   provider) match inbox create/resume/patch instead of racing
   `config.Replace`. If the
   manager hits `swarm.manager_max_iterations`, the turn **pauses** (still
   running) and emits `max_iterations`. `POST /api/threads/:id/continue` with
   `continue: true` starts another slice of that size on the same transcript;
   `false` (or interrupt) ends the turn. Steering while paused is also a yes.
   Paired phones render the same cap and send `continue` with an explicit
   boolean to that existing engine operation. Remote running/watch snapshots
   include `awaiting_continue`, including false, so reopening remains operable
   when the original cap is outside the loaded history window. A refused
   decision leaves the phone card visible with its error.
   `ask_user` uses the same pause-the-tool pattern (`answerCh` armed before
   the `tool_call` row, so the UI cannot win the race), and a crash resume
   re-arms an unfinished questionnaire instead of closing it as
   `the previous process stopped`.
5. Every `swarm.Notification` reaches the engine's accumulator, which decides
   what is worth storing:
   - `delta` / `reasoning_delta` are **broadcast only** (`seq = 0`) — they are
     the same text growing, and storing each would be storing the answer N times.
     They are also **coalesced** for `swarm.delta_coalesce_ms` (default 50):
     tokens that arrive inside the window replace the pending event, so a
     50-token-per-second model costs the UI one redraw, not fifty. A tool call,
     a finished worker or the end of the turn flushes whatever is still held
     so the last tokens are not sitting in the coalescer when the row that
     follows them appears. The timer and that flush share one lock: a timer
     that has already claimed the commentary cannot broadcast it after the
     tool row, which is how the same paragraph used to show up twice;
   - completed messages, tool calls, tool results, spawn/finish, steer and
     cleanup notices are **persisted with a gap-free per-conversation `seq`**,
     then broadcast. A manager `agent_message` also appends an assistant row
     to `messages` so a crash before turn-end still has context to resume;
   - a streamed model output owns one `message_id`, independent of its
     manager turn. Parked workers keep that identity while manager checks
     checkpoint their growing reasoning or answer. The PC transcript updates
     the same output/kind block instead of inserting each cumulative snapshot
     as a new thought; all stored checkpoint events remain in Trace. A new
     model round or restored stream gets a new identity. Legacy rows have no
     inferred identity;
   Alongside them a ticker emits a `progress` pulse every
   `swarm.progress_interval_seconds`, built from `Registry.Progress()`. It is
   broadcast only, for the same reason a delta is: it restates events that are
   already stored. Without it a turn whose agents are all inside a slow tool
   call streams nothing at all and cannot be told apart from a stuck one.
  Each model call also broadcasts a `usage` pulse (`seq = 0`, not stored):
  last manager prompt vs the selected model's window, plus billed totals for
  this turn and the conversation. The numbers live on `llm_calls`; the pulse
  is so the composer ring moves without waiting for a reload. The ring is a
  child of the composer, not the textarea's parent, so the pulse cannot
  interrupt CJK IME composition.
6. Turn end: eligible goal/wake handoffs park their sub-agents. An isolated
   scheduled-check failure uses the durable ownership receipt described above;
   its error alone cannot prove that its workers stopped. Other endings use
   `Registry.Cleanup()` to stop remaining sub-agents (recorded as a `cleanup`
   event). The remaining transcript (tool traffic, anything not
   already stored with an `agent_message`) is persisted, a terminal `done`/`error`
   event is recorded, then the turn row is closed. A rolling session briefing
   (`session_memory`) is then refreshed **in the background** when the
   token/tool gate says so, so later compact and the reviewer do not have to
   re-summarize a folded ADK transcript. The next follow-up does not wait for
   that summarizer: blocking it left the composer Idle with a queued row that
   never started. Refresh takes one read snapshot under the conversation's
   briefing gate. It checks token growth from `session_memory_attempt_seq`
   and selects text after `session_memory_through_seq`, newest-first up to a
   rune cap (tool results clipped harder than answers). A failed model attempt
   advances the attempt cursor while leaving the accepted briefing in place.
   The read closes before the model request, which uses the endpoint's
   `timeout_seconds`. A later catch-up ignores that
   trace row — it is newer than the through-seq stamp, but it is not new
   work. Auto-compact during the next Generate still waits on the same gate
   if it actually needs the briefing, and emits `compacted` `phase: "start"`
   so the chrome can say so. Steering that arrived after the
   manager's last model call is not dropped — it starts a follow-up turn, and
   takes that slot ahead of anything waiting in the follow-up table when the
   existing continuation rules allow it. `done` or `error` then pops the oldest
   explicitly queued human follow-up and starts it; a failed scheduled check
   does not otherwise start an automatic continuation. Stop, cancellation and
   restart leave those rows waiting until an authorized later turn or Steer.
   `worker_lifecycle_facts.go` derives worker counts from indexed lifecycle
   events, scoped to at most the four newest turns being summarized. The latest
   valid restart checkpoint contributes worker state. Its histories are released
   after validation. Older checkpoint bodies stay on disk. A rewind invalidates
   a refresh whose source was cut while new appends remain eligible for the next
   refresh. Memory review reads sources from the reviewed turn. Goal continuation
   and steering checks read only the turns and event kinds they need.
   Its `persisted_worker_lifecycle` JSON rows lead the bounded input and stored
   briefing: first-seen IDs are new, repeated IDs are resumed/restored,
   finished IDs are counted once per turn, and refused manager calls require
   paired error receipts. The newest row also includes a bounded current-generation
   snapshot with separate collection status. Whole identities are omitted with an
   explicit count at the fact budget, preserving valid JSON and briefing space.
   Cleanup counts events, not killed workers. Direct
   goal-session wrap-up merges use the same evidence. Earlier briefings and
   model-written prose remain labelled claims; no user-specific word filter
   rewrites the historical transcript or memory files.
   Manual and automatic `compacted` events show the prose and any public
   Gateway quotations. The generated worker evidence stays in `session_memory`,
   `compact_summary`, model input and the session-memory Trace.

   For hosted agents the same read snapshot also looks back across refresh
   cursors at the latest 1,024 `builtin_tool` rows in the conversation. A
   separate indexed query assembles the frames across cursor boundaries.
   Token estimates count citable tool text and each completed agent answer
   once, excluding envelopes. The engine joins public `agent_output.v2` fragments in event
   order by turn, owner, Gateway request, call, parent and tool. Only an
   observed successful completion can supply an answer. A new completion
   qualifies for one forced refresh before a fold, even below the normal
   growth threshold. Failed attempts still advance the attempt cursor.

   The briefing writer receives bounded, quoted data. The engine attaches
   whole answers independently of its prose, reserving space for worker
   evidence and prose. A partial or oversized body gets a Trace reference.
   Manual, cached and fallback folds recheck the receipts before storage.
   A later refresh rebuilds these quotes from events. Project memory review
   receives the prose without this block.
7. **Startup resume.** A turn is `running` until it finishes, errors, or the
   user stops it. A crash, a kill, or quitting the app leaves that row running.
   The next serving engine listens before owned `App.Restore` invokes
   `Engine.Restore`: eligible leftover turns continue on the same id, with a `resumed` event on the timeline,
   feeding replay from stored messages plus any manager answers that only
   made it onto the event log (those are written into `messages` on replay, so
   a second crash does not depend on scanning events). Sub-agents that were
   still running are started again under the same `agent_id` from their event
   log (an in-flight `exec` is not replayed mid-call; a `tool_result` with
   `err` is recorded first so the transcript does not keep spinning a call
   the previous process no longer owns). A dangling `wait_agents` is
   completed as a timed-out snapshot of those ids (live leftovers `running`)
   so the manager waits again instead of seeing a tool call with no result.
   Workers that already `finished` are planted so `wait_agents` /
   `resume_agent` still resolve the id. The manager receives their current
   state as a System snapshot, never as replayed creation calls. A quit does
   not record `cleanup` or `finished` for those
   in-flight workers — that would make the next start treat them as done. A
   `/goal` session that finished before the crash is a new turn on the next
   start: leftover workers are restored and planted from the **conversation**
   event log (not the empty new turn). Because later turns drop previous tool
   results, goal/schedule continuation and model retries refresh the same
   explicit worker snapshot; historical finished workers remain stopped.
   A latest failed scheduled turn is a separate recovery boundary: a durable
   manager `workers_retained` receipt must explicitly name each restored ID,
   a checkpoint must exist, and a current executable goal or active same-thread
   wake must still own the work. Stop, cleanup and checkpoint pauses forbid
   restoring stale ownership. Restoring these workers leaves the manager's
   error, run and unread result unchanged; it neither reruns the manager nor
   advances its future wake. Error turns from older builds without that receipt
   are not inferred to own running workers.
   `cleanup` marks killed leftovers as
   stopped so they are not restarted as if they were still live. A sub-agent
   that already `finished` because the process stopped (the model stream died
   with `context canceled` / `context deadline`) is not still writing. When
   that dispatch is the latest one and the conversation is idle on a future
   thread wake, startup pulls the wake due before the scheduler's first tick.
   The next turn is told those exact ids. `schedule_wake`, and
   `report_schedule` `next_in_s`, refuse until `resume_agent` on those ids or
   a newer spawn has started. A shorter id is a different agent;
   `wait_agents` `unknown` is not a reason to keep the timer. Follow-ups
   waiting in `followups` stay queued during restart and run after the resumed
   leftover turn completes or fails. Unread `[steer]` messages stay in the leftover turn (a dangling
   `wait_agents` is completed; any other unfinished tool call is dropped; the
   steer is not). A user **Stop**
   (`cancelled`) is not resumed.
   Two running rows on one conversation keep the later one. A leftover
   `schedule_continue` that cannot restart, or that is dropped as superseded,
   still closes the bound schedule run (`error`) so `HasRunningRun` cannot
   stick a wait that will never fire again.
Skill usage lives beside each `SKILL.md` in `usage.json`, under the Store lock.
Task reads update that count. Automatic and manual review, history distillation,
catalog tidy, API inspection, and copying read without incrementing it. The old
counter includes maintenance reads made before this change. The sidecar keeps
content timestamps and digests stable. A successful learned Skill read can also
carry a catalog, name and content revision on its durable tool result. That
observation describes the returned revision, even if a later edit changes it.
Tidy snapshots stale candidates before inspection and records them in its report,
streamed scan, and original-turn memory review. See the [Skill quality evaluation]
(evals/skills/README.md) for the audit and paired pilot.

Notes and skills differ by loading: notes are short declarations whose absence
would misdirect work and are injected each turn; skills contain the methods
needed to accomplish work and load through `skill_view`. Workflow-local
constraints belong in skill preconditions; descriptions state when to use a
skill. An exact existing skill-name pointer may remain in notes if it does not
restate the body. This changes no Markdown format or event kind.

Project notes carry stable IDs, content timestamps, provenance and usage in a
private sidecar. One accepted manager model request with the captured project
prompt records an activation for still-current notes per manager execution.
Explicit opens in the Memory panel record human views. List reads and review
inspection leave those counts alone, and bookkeeping leaves the prompt and
Markdown revision alone. The opt-in daily archival pass uses the latest of
creation, update, activation and view, together with total usage. It archives
the complete text of eligible generated notes before removing them from
active memory. Legacy notes with unknown provenance and human-authored notes
are protected.

The Memory panel displays expandable notes and opens a separate editor.
Its explicit wording preview runs a tool-free project review model call
against one notes revision. A preview-only deadline caps the request at 60
seconds, including reading the source and validating the result. Opt-in HTTP
events report reading, waiting for a model response, receiving suggestions,
and validating. The receiving phase starts on the first text or reasoning
content from the provider. No partial reply is exposed as a proposal. Timeout
or client cancellation ends that preview without writing to the project.
Valid suggestions replace individual entries
without changing membership or order. The engine accepts complete JSON
envelopes and skips individual suggestions that change numeric spellings,
signed amounts, symbolic comparisons or inline code. It also filters
formatting and isolated character edits. The rewritten note must give its
own context, and the model provides a short explanation of the specific
situation or decision it clarified. The panel displays that explanation and
complete text on both sides for human semantic review. Only selected
replacements reach the revision-checked editor save, which checks total
capacity. An ordered rewrite preserves existing note identities and usage.

Deterministic family folding keeps every source's complete body, normalizing
whitespace only. It omits a source section only when that entire normalized body
already occurs in the original keeper; word overlap cannot preserve negation,
numbers, conditions or ordering. Keeper writes and source deletions are separate
filesystem operations. On a later failure the Store returns the original error
and reports the actual keeper write and only source files confirmed gone. The
turn's memory-review event records that failure and those landed changes, using
its existing safe error summary. This is text retention, not a semantic guarantee for
model-authored skill patches. Regression coverage: `internal/memory/families_test.go`,
`internal/memory/skill_usage_test.go` and `internal/engine/review_finalize_test.go`.

The 80% notes-pressure warning is advisory. It reports the remaining character
budget from the turn-start snapshot; the write tool accepts growth that still
fits the total and per-note limits. Adding to a nonempty store also costs the
two-character entry separator, while a replacement spends its net growth.
If a useful change does not fit, consolidation preserves unrelated notes and
the supported meaning of related notes. The prompt snapshot stays stable for
the turn, and tool results report the live write outcome. Regression coverage:
`internal/memory/prompt_test.go` and
`internal/engine/memory_pressure_http_test.go`.

8. **Review** (`F-420`, `C-025`): with memory and auto-review enabled, a
   successful turn starts a single streaming `adk.ChatModelAgent` from the stored
   event log, even when the manager already used a memory tool. Compacted ADK
   history is not the source. A failed project turn can retain explicit human
   requirements only: effective `user_message` / `steer`, no generated
   continuation, session briefing, final answer or task-tool evidence, no skill
   tools and no skill fold. Cancellation starts no automatic review.

   When account discovery loses a previously negotiated conversation grant
   after a transient refresh failure, the rolling briefing and reviewer can
   wait for one refresh before building the model. Already opened chat clients
   use the bounded admission retries described above. The account
   discovery loop coalesces concurrent requests, and each caller can cancel its
   own wait. A request needs fresh authorization for the same source and model
   and an allowed wire adapter. An unresolved failure reaches the original
   turn's Trace without a model-call receipt.

   Dream verification is enabled by default. It discovers an already-recorded
   skill patch before automatic review using bounded same-project and
   same-provider history. Settings can disable it for later reviews.
   It requires an exact earlier revision, original exec receipts, and a fully
   visible current skill read with at least two distinct later tool pairs. The
   normal reviewer receives a compact audit appendix and can submit a `dream`
   decision with its existing memory batch. The appendix pairs exact previous
   and current changed lines and points to the complete current skill result
   and the visible call/result pairs. Unchanged boundary lines stay in the
   current skill result. The reviewer chooses a specific pair of later result
   sequences to justify a revert.
   The first audit request advertises only the existing batch tool and offers
   a required decision field. The reviewer can defer without writes to consult
   ordinary tools. Later ordinary requests keep the normal tools and iteration
   budget, with the audit appendix, schema and decision arguments removed.
   They cannot submit a Dream decision. Blank review effort uses non-thinking for the audit request, and a
   rejected optional audit request falls back to ordinary review. Explicit and
   inherited levels are preserved. The audited skill is excluded from ordinary
   skill edits for the whole review. The guard resolves targets and merge
   sources with the same rules as the skill tool. Only a decision in an accepted
   first batch can authorize restoration. After the batch and family fold, the
   engine rechecks source identities and applies a full-document compare-and-swap
   for a supported revert. The outcome and timing are part of `memory_review`.

   Successful-turn reviews reconstruct turn-attributed worker lifecycle facts
   from the full persisted conversation history before clipping the selected
   source transcript. These deterministic facts precede the bounded briefing and
   prose, distinguish restored IDs from new creations, and count refused calls
   without inventing workers. If the current turn or conversation history
   cannot be read, the engine logs the reason and skips the model review.
   The successful turn still runs deterministic skill-family folding.
   With automatic review disabled, folding needs neither event query.
   The lifecycle preamble is corrective context, not an event source that an
   `apply_memory_review` operation can cite. Failed-turn human-only review receives
   neither this preamble nor task/runtime/derived context.

   `review_source_select.go` prioritizes effective human messages, then recent
   call/result groups paired by agent and call id, then assistant/derived text.
   Selection is newest first within each priority and rendering is chronological.
   Each event source item uses at most 2,000 runes. The total source budget is
   24,000 runes, including the complete lifecycle preamble, provenance framing,
   separators and omission markers. The bounded generated facts are reserved
   first; human/tool/claim selection uses the remainder without clipping their
   identities or making the facts writable evidence.
   If identity framing alone exceeds the item cap, the whole source group is
   omitted without splitting a tool pair or granting its text evidence authority.
   Current notes, the skill catalog and system instruction are additional input
   outside that source budget; this cap is not a total model-context or cost cap.
   After acquiring the per-project review gate, `reviewUserMessage` reads current
   notes and the live skill index immediately before the model call. Existing
   notes are claims to compare or correct, not ground truth.

   The reviewer can inspect recorded skills and submit one complete
   `apply_memory_review` batch, including an empty batch. It does not receive the
   manager's direct write tools. Each operation cites event seq and an exact
   quote from admissible effective human text or a paired, non-refused tool
   result; generated prose, prior memory writes and derived summaries do not
   establish new facts. New Arabic-digit details in notes must retain numeric
   spelling present in cited quotes or the replaced note. These are provenance
   and spelling guards, not entailment, authority or semantic-deduplication
   proofs. Public manager tool names, arguments and recoverable receipts stay
   unchanged.

   All proposed note operations use an in-memory `NotesDraft` with the existing
   entry/total caps, unique matching and skill-overlap checks. One final commit
   compares the revision shown in the first model request under the shared store
   lock and replaces `MEMORY.md` once; net-zero proposals do not write. The input
   snapshot is captured after acquiring the project review gate. Every repair
   retains that same baseline. A changed revision detected before batch execution
   terminates without a repair request; a race at final commit can cause one
   repair request before the fixed revision blocks further note edits. Unreadable
   input notes stop before the model call.
   Conflict or storage failure
   does not publish half the notes. Unchanged legacy notes retain their existing
   format and human-edit limits. Skill operations still write real files
   immediately; actual skill changes remain in the outcome when a later skill or
   notes commit fails. There is no notes/skills multi-file transaction.

   A refusal is model-readable feedback and may be repaired within the existing
   `memory.review_max_iterations`. The review input includes current note usage,
   total capacity and the agent's per-entry cap. Capacity refusals preserve
   structured `usage`, `over_by`, `current_entries` and `matched` feedback for the
   model, plus `proposed_usage`, `available_chars` and `max_content_chars` for the
   refused candidate. `over_by` is the additional savings required, rather than
   the total free space needed; the content allowance counts normalized Unicode
   characters, separators and the per-note cap. Repairs automatically shorten
   related entries or merge this turn's supported facts into them, preserving
   facts, scope, conditions, negation and numeric spelling. Unrelated notes remain
   intact; a shorter string alone does not establish equivalent meaning.
   Repairs may shorten or replace related, source-supported entries before
   additions, in the draft's existing operation order; unrelated notes are not
   automatic eviction candidates. Evidence, numeric spelling, caps and the fixed
   revision remain mandatory. `memory.review_reasoning_effort` sets only this
   turn-review agent's effort; empty is the background default `low`, built
   through `Pool.AuxiliaryModelBuilder` so an endpoint that rejects the default
   with HTTP 400 is asked once more without it. Explicit `none` disables thinking
   and preserves an endpoint rejection, as do other explicit settings.
   `inherit` follows the turn.
   Preflight collects all independently discoverable operation, evidence,
   numeric and note-tool validation problems in one `issues` array before any
   notes commit or skill write. The first issue retains the existing top-level
   refusal fields. Numeric checks use only individually verified quotes and the
   uniquely replaced old note, even when another citation fails. Source text is
   repeated only on its first issue for each seq. Note checks simulate the
   existing operation order in a disposable draft; a refused note operation does
   not advance it, so dependent repairs can reveal further problems on resubmit.
   Skill filesystem operations still execute only after preflight and retain
   their immediate-write/failure contract. Evidence and numeric issues return
   the operation `index` and a
   repair-only `repair` object: invalid references are distinguished from exact
   quote mismatches, admitted source IDs are listed, and numeric feedback lists
   unsupported spellings together with spellings supported by that operation's
   quotes and replaced note. Any repeated source text is limited to the already
   visible source. The reviewer repairs those fields and resubmits the complete
   batch within the same iteration cap; source authority and exact spelling
   checks are unchanged. These repair details never enter persisted diagnostics.
   Conversation work and catalog tidy keep their existing effort, model and
   output budget. The reviewer can compare a complete successful skill result
   already visible in the transcript, reopening relevant skills when the view
   is incomplete or needs refreshing before an edit.
   A new skill must be worth reusing on a different later task:
   the review prompt refuses one for the conversation's own request or for
   steps any agent already takes.
   The instruction starts with source-supported durable deltas and separates
   normal workflows from self-contained recovery branches for an existing
   failure. Branch entry, observed recovery actions and return/completion
   conditions are explicit; failed probes are context, not an automatic replay.
   A successful batch records net note changes
   and exits the agent with an ADK action; the program generates its completion
   line without another billed model request. Ending a post-turn review without
   a successful complete batch records an explicit error, including at the cap;
   any skill writes already on disk remain recorded. Reviews stream even when
   ADK asks for Generate, retaining provider first-byte/idle timeout behavior.
   Model-call diagnostics and the `memory_review` outcome use the original turn
   id and `memory-reviewer` attribution. Outcomes add `stop_reason`
   (`completed`, `iteration_limit`, `proposal_missing` or `error`), `attempt_count`
   and bounded `attempts` for submitted batches. Each attempt retains only its
   number, operation target/action/source seqs and accepted/refused/error status;
   refusals retain controlled categories, operation index, source seqs and safe
   capacity numbers. Up to 32 attempts, 32 operations per attempt and 16 source
   seqs per operation are retained. No rejected note/skill body, exact quote,
   old note, skill name, `current_entries` or `matched` is added to these
   diagnostics. Existing committed-change previews and evidence keep their
   meanings. Committed note entries and supported skill create/patch/delete
   changes also retain full `before`/`after` snapshots when available. The
   transcript and Memory panel's review status expand these stored snapshots as
   additions/deletions on **View details**, without rereading later file state;
   changes lacking snapshots show an explicit preview-only label.
   Transcript and Memory panel expose the stopping/refusal reasons
   without treating a failed note draft as saved; old events may omit the fields.
   A failure's Trace action loads its original turn before opening the side
   panel; unavailable history remains explicit. Historical focus hides the live
   usage snapshot, which belongs to the latest turn. Manual-review state is
   bound to the click's project, thread, returned turn and starting event seq.
   On returning to that conversation, `restoreReview` first replays the loaded
   tail and, if still pending with a known turn id, reads that turn's Trace once.
   The response must retain the click generation/thread/turn and contain a newer
   review event; it cannot finish a later click with an earlier outcome. Missing
   results or read failure keep waiting for SSE without starting a poll.

   Successful-turn reviews, or successful turns with auto-review off, still fold
   leftover skill families. A standalone successful turn writes procedures only
   into the shared library. Manual **Review now** selects the most recent
   successful turn. Requested project tidy receives current notes and live skill catalog, with
   `CatalogTools` plus tidy-only `ReclassifyTools`; turn reviewers and workers
   never receive the latter. Promote requires its body to equal the complete source note after
   whitespace normalization, without extra steps or assertions. Demote requires a short body
   without Markdown step markers and a whitespace-equivalent note, within both
   budgets. Similarity cannot authorize source deletion. The destination is
   saved first; partial failures emit actual create/add/delete changes, not a
   completed move. State-idempotent retries do not prove historical provenance.
   Shared-library tidy receives skill tools only, with no notes or move tools. `POST /api/projects/:id/memory/tidy-skills`
   folds stems before model curation; `Accept: text/event-stream` reports the
   scan, streamed prose and actual writes, then the same result as JSON with
   created/deleted/patched/unchanged counts, promoted/demoted counts, stale
   candidate names and `reviewed` when the model ran (skills or project notes).
   A project without a prior turn retains the existing no-Trace-anchor behavior;
   this flow does not fabricate conversation history to supply one.
   The Memory panel keeps each tidy card with its own project; switching away
   and back preserves in-flight progress or the finished result. An earlier
   memory read cannot replace the completed catalog with stale content. Opening
   the tab does not rewrite files, and tidy model calls use the project's latest
   successful turn when available. Project reviews and tidy share their project
   gate; standalone conversations share the library gate and
   `POST /api/library/tidy-skills`. `Shutdown` waits for in-flight reviews.
9. **Title** (untitled conversations and untitled waits, `swarm.auto_title`): a goroutine asks the
   title model resolved by the auxiliary policy above for a short sidebar name or inbox label. The first message /
   truncated prompt stays as a placeholder until it lands. Waiting for
   the first finish used to rename the sidebar after a long first turn. A user
   rename (or a schedule title PATCH) in between wins. The
  conversation call is recorded under the turn as `title-namer`, and one `title` event
  carries the name; the transcript does not render it. Naming a wait does **not**
  emit that event — it would rename the origin conversation. The Trace tab's Full
  log still lists the conversation event. `Shutdown` waits for namers too.
10. **Next step** (`swarm.composer_predictions`, off on fresh installs): after a
   visible idle completion with non-empty final text, a goroutine asks the scoped
   suggestion model, the signed-in Gateway conversation model, or the
   current model when signed out for up to three next human messages. The 6,000-character
   context reserves the latest request excerpt and the end of the final
   answer, including line breaks, before older exchanges. The model is asked
   to cover the offered choices first. On a nonempty prediction the engine
   puts explicit choices from a closing next-step list or labelled alternative
   question first, then fills spare slots from the model. It records one
   `composer_prediction` event (a JSON array of 1–3 strings; legacy rows hold
   plain text) and a `composer-prediction` call on that turn. PC renders up to
   three clickable chips under the latest idle answer (with a loading skeleton
   while generating) and offers the first suggestion as the empty composer's
   placeholder; it is not a persisted chat message and does not enter the next
   prompt. Pairlink projects `composer_prediction.text` to the plain-text first
   suggestion before `remote.event_chars` clipping so paired phones keep
   offering one draft. A goal continuation, queued follow-up, compaction, or new
   turn drops it. `Shutdown` waits.

PC settings expose six independent feature drawers. Saved preferences govern
engine admission, and PC metadata and paired-phone replies project preferences
separately from provider permissions. Automatic graph writes share the existing
configuration lock at commit. Read-only graph turns retain access to recorded
work. A paired phone also rechecks the PC's voice opt-out before a direct Gateway
call when the PC publishes that preference.

## Why the event stream is built this way

`internal/engine/runerr.go` formats the public turn/error text shared by desktop
and phone. Wrapped SDK/Eino API failures retain the HTTP status and concrete API
rejection or response-decoder cause, with credentials masked and the cause
bounded to 512 runes. Raw response bodies and graph paths stay out of that text.
The recorded provider-call boundary preserves the original SDK error and marks
its origin. Empty/HTML error bodies without a more specific HTTP or parsed API
category, and malformed HTTP 200 chunks (syntax or field type), become
`model_response_invalid`; a tool decoder runs after that boundary. Status/auth and
parsed API rejections retain their priority, and raw causes remain in Trace.
A JSON decoding failure alone cannot identify invalid tool arguments. Idle,
first-byte and context overflow errors keep their existing recovery guidance;
the original model-call records and bounded retry events remain tied to the same
turn for API, CLI and desktop Trace diagnosis.

The model HTTP stream records decoded response-body bytes and the last positive
read time. A receive timeout stays typed through the model adapter and maps to
`model_read_timeout`. For a failed read or premature EOF, the existing model-call
Trace error stores the byte count, last-read UTC time when available and a
validated Gateway request ID. No response content or socket address is copied
into the diagnostic. Normal completion and caller cancellation keep their
existing handling.

The UI must survive a refresh, a reconnect and a slow client without losing an
event or showing a duplicate:

- **PC transcript slices preserve event order.**
  `frontend/src/lib/turn-boundary.ts` projects visible blocks into consecutive
  turn slices without gathering an older turn's late events above newer work.
  The persisted terminal sequence (recorded end time for legacy snapshots)
  separates pre-completion content from late
  notices for the same turn. Only the last slice with visible pre-completion
  content owns that non-quiet turn's footer; hidden title/session-memory
  metadata cannot create an empty slice or footer. Late memory-review notices
  remain visible independently of a completed goal session's process details. Live activity
  belongs to the last slice of the newest running turn, so older feedback at
  the transcript tail cannot suppress current progress. This projection
  changes neither stored events nor the turn's Trace.
- **Sequence numbers are assigned under one lock, together with the broadcast**,
  so stored order and streamed order cannot diverge.
- **`GET /api/threads/:id/events` replays first, then goes live**, from a
  subscription taken *before* the replay. Subscribing afterwards would drop
  whatever happened in between — for a streaming turn, the interesting part.
  Duplicates from the overlap are filtered by `seq`. The UI no longer waits
  for that full replay to paint: `GET /api/threads/:id/log` returns one
  viewport of the live edge as JSON, the transcript renders that, and the
  stream resumes with `?since=` at that high-water mark. Scrolling up pages
  older events once the oldest loaded turn is inside one viewport, not only
  when the scroller is 48px from the top. Find and a jump to an unloaded turn keep paging until the
  row exists. A tail that has no manager chat row (a long-running turn
  whose recent events are only worker tools) keeps paging before the
  welcome cards can replace the transcript — those cards also hide the
  history sentinel that would have loaded the missing rows. The live-edge
  JSON also carries `roster` (`spawned` / `finished` / `cleanup` outside
  that viewport) so the Agents tab still lists workers after an hour of
  manager tools has pushed their spawn rows off the page. Those sidecar
  rows hydrate the roster only; they do not become manager "Started"
  lines. Opening a worker whose tools are outside the viewport fetches
  `GET /api/threads/:id/agents/:agent/log`.
- **A slow subscriber is marked lagged, not dropped.** When its channel is full
  a persisted event sets a flag instead of vanishing; the connection notices on
  a short tick and catches up from the database. The event that says the turn
  finished can be the one that would have been dropped, and nothing later would
  come to trigger a re-read.
- **Only persisted events carry an SSE `id`.** `Last-Event-ID` (or `?since=`)
  resumes exactly where the client stopped; deltas, tool deltas, progress and
  usage pulses were never stored, so they are never resumed.

The front end folds this stream into blocks per agent in
`frontend/src/lib/transcript.ts` (schedule kinds in
`frontend/src/lib/transcript-schedule.ts`; a quiet report, or an empty `done`
after `schedule_fired` with no findings report, drops that turn's chat bubbles;
an armed wait or findings report plus empty `done` keeps the chip). The phone
reducer (`mobile/src/lib/transcript.ts`) maps those kinds to the same
one-liners and skips the JSON payload. A delta that restates the answer
already on the tail replaces that bubble, and a second completed copy of
the same text does not stack another one; a tool, question, or user message
between them keeps both. A `schedule_wake` / `cancel_schedule`
tool call is omitted (the schedule event already noticed) and a findings
`report_schedule` becomes that prose as a notice; `progress` pulses are dropped the
way desktop keeps them off the transcript; a `wait_agents` result is a
count chip (`mobile/src/lib/tool-preview.ts` roster), not the agent array.
The inbox subtitle (`mobile/src/lib/inbox-preview.ts`, filled on the host by
`internal/remote/preview.go`) is the same human line, not the raw `tool_call`.
Run now / Cancel wait live on the wait banner (`run_now` / `cancel_wait`),
not inside the transcript chip. Pairing a tool call with its result by
`tool_call_id` (agents issue several in one message, and they finish out of
order). A `tool_delta` fills that pending row without clearing `pending`;
`collapseLiveEvents` keys those snapshots by call id so two parallel `exec`
calls do not overwrite each other. Carriage return in the expanded body is
overwrite, the way a terminal treats `\r`. An `exec` / `python_runner` row
stays collapsed — stdout is a dump, and opening it used to stick after the
command returned. The latest line rides the summary while it runs; open the
row to watch the tail (wheel-up unpins). Other pending tool rows still start
open and fold when the result lands, the way a finished thought does.
An `edit` or `write` also stays collapsed: eino-tools only returns a status
sentence (`ok: replaced block in …` / `Updated file <abs> (N bytes)`), so the
desktop UI rebuilds a highlighted hunk from the args
(`frontend/src/lib/edit-diff.ts`) and shows it when the row is opened. Edit
uses paired `search_block` / `replace_block` (empty replace deletes) or
`patch`; write treats `content` as all additions (omitting it, or sending
`contents`, is a tool error — not an empty file). A huge
write is clipped in the expanded view (400 lines); the `+N` on the collapsed
row is still the real size. The collapsed row (and the expanded hunk
header) shows `+N` (write) or `+N −M` (edit) as a sibling of the path —
idle they inherit the row colour, hover/focus paints add/del. `viewTool`
attaches the hunk once so the row and the body do not re-parse the args.
`skill_manage` with action `patch` uses the same collapsed counts and expanded
diff, reconstructed from the recorded `old_text` / `new_text` with the skill
name as its label. Empty or omitted `new_text` shows deletion. History uses
that original call, never the current skill file. A failed patch retains its
refusal above the attempted change, as a failed edit does.
`memory` add/replace/remove uses that same disclosure and highlighted diff.
Successful writes return complete `before` / `after` entry images, including an
empty side for add/remove; the old image is captured under the store write lock,
because `old_text` identifies a note by substring. The body shows only that
change, not the usage and complete entry list. Historical results without both
images show an explicitly labelled request-fragment preview. Pending and refused
calls label the attempted change; refusals retain their error. A duplicate add
(`changed: false`) shows no change rather than an invented addition.
A turn that ends (`done` / `error`, including a user interrupt) or an
agent that `finished` closes any tool still `pending`: interrupt cancels
in-flight calls without a `tool_result`, and leaving them pending keeps the
spinner next to a row that already says the turn stopped. A `resumed` event
does the same for calls the previous process never finished — the turn is
still running, the dead `exec` is not. That reducer is
pure and unit-tested; the store around it only moves data.
Unread steering is split out of the turn body (`splitQueuedSteers`) and rendered
under the live working line: the event is recorded when the text is accepted,
but the manager only reads it at the next model call, and a bubble sitting above
"Working for…" reads as already applied. That pin has **Interrupt** (abort the
current manager tool so every unread steer lands now) and per-bubble **Delete**
(retract; `steer_retracted` hides it, including when history paging loads the
`steer` later). The pencil on that pin retracts one caption and loads it
into the composer; Enter then queues a follow-up. A revision event that
arrives before its `steer` still applies when a client used the in-place
patch. Messages that are only waiting for this turn to finish sit in a
**Queued** tray on the composer (`followups`), not in the transcript, until
Steer injects them or the turn ends and they start as the next request.
Click a waiting row and it leaves the tray for the composer; Enter while
the turn is still running queues that draft at the back.
Answer blocks render as markdown while they stream (`MemoMarkdown` with
`streaming`); `closeIncompleteMarkdown` closes trailing `**` / `` ` `` / `~~`
and an unclosed `$$` display-math opener so a half-typed marker does not flash
as punctuation. A single `$` is left alone (`$HOME` is not math). Fenced
source is highlighted from the language tag with the same tokens as a `read`
listing (`frontend/src/lib/source-highlight.ts`), and each fence has a copy
control (`frontend/src/lib/copy-text.ts`: `execCommand` first, planting the
payload on the `copy` event, so WKWebView cannot report Copied with an empty
pasteboard when the Clipboard API refuses). `$...$` / `$$...$$` and `math` / `latex` / `tex` fences render as
KaTeX (lazy-loaded, same as a `chart` plot). Desktop and Web `mermaid`
fences use a lazy-loaded, bundled renderer and display generated SVG as an
image, retaining source copying. The image keeps its measured pixel size;
the view fits that image to the reading column and a bounded height, and
zoom or actual size scrolls inside the figure. Rendering waits for a live fence to close;
syntax failures retain readable code. Theme changes redraw diagrams, while
later prose leaves completed diagrams mounted. The phone has its own Markdown components and touch controls; it shares the
strict Mermaid renderer, source checks and zoom calculations. A fenced `chart` block
whose body is a comparison (bar, line, area, pie JSON) paints as a plot
with a Table tab for the same rows. `x` and `y` are field names when those
keys are on the rows; a caption in those slots, or a row that uses different
keys, still binds the columns that are actually present.
Desktop, Web and phone share the chart parser. When a leading
`[REDACTED]` replaces the prefix through the opening data bracket, the
parser reads only the visible array rows. It requires the closing bracket
and brace, 2–48 rows with identical columns, one text label per row and
1–8 finite numeric series. A second redaction or ambiguous shape prevents
recovery. This display-only fallback marks the grouped bars as inferred
and keeps the original message unchanged.
The phone paints the same fence in the webview (plot and table); an unclosed
or truncated fence is a placeholder, and a finished invalid body stays code. The markdown `pre` renderer is a stable module-level component
so a closed chart is not remounted (and Recharts does not flash empty) when
later tokens arrive; it redraws only if the spec or the box size changes.
Completed answers are
memoised so a later token does not re-parse the rest of the conversation.
**Settings is a full-page sheet, not a modal.** Opening it must not re-render
the transcript or run Radix `hideOthers` across it — a long conversation made
that click stall for seconds. `frontend/src/store/settings-sheet.ts` keeps the
open flag and landing page off the shell's state; the dialog is `modal={false}`.
Sidebar / ⌘, / ⌘K land on General; the model picker's Edit providers and the
unconfigured banner land on Models.
A failed **Settings** action (Discover models, Phone pairing, saving or
loading the sheet, saving a project) is a toast portaled onto `document.body`
(`frontend/src/components/app/toast-stack.tsx`, `.toast-layer` above dialog
`z-50`) so the error is visible while the page is scrolled to the control.
Those pages used to paint the error at the top of their own scrollport.
A live thought is a 10-line scrolling box (`frontend/src/lib/thought-scroll.ts`)
that follows new tokens and fades at the top once earlier lines have left the
viewport; the **Thinking** label uses a static `Brain` icon and `MarqueeText`
shimmer (no spinner). Both user view and developer/Agents inspection surfaces
stream live thoughts open and smoothly collapse them (`ThoughtCollapse` WAAPI
grid-row + opacity transition; instant under `prefers-reduced-motion: reduce`)
once finished or superseded by a later local/cloud tool, pausing auto-collapse
while the reader is scrolled up or hovering inside the thought body and
resuming once the pointer leaves or the reader scrolls back to the bottom.
Finished thoughts and tool details start collapsed; an explicit toggle click
always wins, and streaming must preserve the user's disclosure choice.
`ui.transcript_mode` (`user` default, `developer`) changes what the main
transcript shows: while a user-view turn is running, thoughts, local and cloud
tools, sub-agent rows, and progress notices render inline on one chronological
timeline without an outer collapsible activity header (`frontend/src/components/app/work-fold.tsx`).
A single-work group and a multi-work group share the same `WorkFold` component
ancestry so `Reasoning` stays mounted (preserving scroll position and reading
protection) when the first local tool arrives after a lone live thought.
A one-line `live-activity` `SwapLine` (`frontend/src/components/app/swap-line.tsx`)
appears at the live tail only during planning gaps (**Planning next moves**
under a closed answer or between tool rounds, never while an answer is
streaming), for pending hidden registry tools whose own rows are omitted, or
for continued unsegmented same-stream thinking after completed cloud tools
(static `Brain` icon + **Thinking** / latest thought line, never duplicating a
running tool's spinner). Answers split adjacent work groups. Once the turn
finishes, the user view folds the turn's execution process under one
elapsed-time `turn-process` disclosure, keeping its final answer visible even
within a multi-turn goal session. Interleaved slices share the same disclosure
and reading hold. `ProcessRows` collapses adjacent steps together and closes
oversized groups immediately. Earlier standalone incomplete multi-row work
groups keep the collapsed `WorkFold` thought / tool count.
Developer view keeps every thought and tool row ungrouped. `ask_user`,
iteration-limit, errors and notices stay outside the fold. Find still opens a
matching collapsed row. The Agents tab is already an inspection surface and is
not folded. Its roster keeps running
workers above finished ones. Inside each group the order is last update,
newest first, until the reader picks created time or the name on the row
and flips direction (`frontend/src/lib/agent-roster-sort.ts`). A resume
keeps the original start time; the newest block is the last update.
Two or more **human** user turns grow a compact tick cluster in the middle of the left
edge of the transcript (`frontend/src/lib/turn-nav.ts`): the rail is split by
`user_message`, so a `/goal` auto-continue or a wait fire is the same
position as the last thing the human typed. Hover lists those
sends as plain labels (no card, no bubble fill), click pins that user send at the top of the transcript pane (`use-turn-jump`:
a turn still above the loaded tail is paged in, and the scroll waits until
that row is committed). The earliest tick opens the top of the log instead, so a prefix above that bubble is not scrolled out of the pane. The jump writes the scroller's `scrollTop`; native
`scrollIntoView` on the whole turn group left a thought fold sitting above
the first tick. Past ten
ticks the cluster becomes a fixed-height minimap so it does not grow a
second scrollbar beside the list. The active tick is the turn that owns
the viewport, snapping to the latest when the scroller is at the bottom
or still following the live edge — measuring at scrollTop 0 on open used
to light the first tick while the reader was looking at the last turn.
The active tick is the last send whose top has reached a 48px band under
the top of the pane. A later bubble that is only visible lower down does
not take it: at the top of a thread the next input can sit in the same
viewport, and lighting that tick disagreed with the scrollbar. The bottom
edge and a 40% line both did that. The live edge and the bottom of the
scroller still pin the latest tick. A click sticks until the reader wheels again,
and the jump stays pending across a lazy history prepend — clearing it
on the first scrollIntoView used to lose the click when the sentinel
page landed.
A thought's top fade stays inside that thought's stacking context so it cannot
cover the ticks. Jumping cancels auto-follow in the same click
so a live token cannot yank the viewport back to the bottom.
The transcript follows the live edge until the reader wheels up
(`frontend/src/lib/follow-scroll.ts`). After that, new tokens stay put and a
jump-to-latest control appears; clicking it (or scrolling back to the bottom)
re-pins. The hook tracks automatic follow, reading and returning. A new human
message or thread resets follow. Automatic continuation preserves reading.
In user view a single animation follows the moving bottom, accounting for
the height of rows still collapsing. Reading a visible live process delays
its collapse until the reader returns. History restoration, Find and turn
jumps report programmatic scrolls to the hook.
The scroll listener binds when `loaded` becomes true — the first paint
is a skeleton with no scroller. Opening a conversation resets the pin and
ignores the layout `scroll` at 0 that a fresh overflow box fires, otherwise a
switch would paint the top of the history and never offer the jump control.
Opening a sub-agent in the Agents tab uses the same hook on `agent-scroller`
(keyed by worker id): the log lands on the latest line, follows while the
reader stays at the edge, and offers the same jump control after a wheel-up.
Selecting transcript text, a sub-agent's log, or terminal text offers **Add to chat**. The
pill is a snapshot of that range: a live stream's auto-follow scroll and the
text-node replacements of a streaming markdown block used to dismiss it.
Selecting also unpins follow (`zwai:quote-selection`) so the live edge does
not yank the highlight. The first quotation activates a Lexical plain-text
editor with atomic inline selections. The durable draft keeps the text before
the first quotation as its request, and each following segment as the
preceding quotation's note. Removing a later quotation moves its question
into the request, so the preceding note stays intact. The request is sent
last after the quotations as `<selected_text>` / `<user_request>` so the
model can tell a highlight from the instruction (`frontend/src/lib/quote.ts`,
`frontend/src/lib/selection.ts`). When spoken output is enabled and ready, the
same menu reads the settled selection through the shared player.
An annotation comment stays paired with its selected text and serializes as the
immediately following `<selected_text_note>` block. Inline quotations and comments
are display-only references for graph evidence; the rendered overall request
body remains the selectable evidence source. The shared parser consumes these
blocks in order so literal reserved tags remain escaped and recoverable.
Desktop, Web and paired phones use `frontend/src/lib/selection-language.ts`
to choose a translation mode from the reader's resolved interface language
and highlighted text. In English, Chinese selections translate into English.
Both interfaces stream English selections in the same order, with the
full Chinese translation before an English explanation and optional example.
The clients capture nearby prose from the
settled DOM range with `frontend/src/lib/selection-context.ts`. Only
translation sends this context,
through `POST /api/threads/:id/translation` or `translate_selection` on Pairlink.
Both requests carry `translation_mode` so a phone can use its own language.
The PC requests SSE and the phone opts into request-scoped
`translation_delta` frames. These previews bypass the conversation event
stream. A final full result replaces them. Closing the menu cancels the
request. The engine selects a fixed prompt and streams visible model text
through Chat Completions, Responses or the exclusive translation route.
A missing or misordered bilingual section allows one correction on the same
model within the original deadline. A replacement preview discards earlier
text. A second format failure produces a localized error. Only the selection and the
two context fragments enter the JSON user message. A phone checks the
returned mode before showing a result from the PC. The translation role or
conversation model receives no tools. The result stays in the menu and
creates no quote, turn, event or follow-up.
The highlight wraps and stops at three
lines (the rest is an ellipsis) so a long selection cannot stretch the
composer or the sent bubble.
The phone's `mobile/src/components/composer.tsx` classifies the editable text
with the shared `parseSlashSubmit` before `formatQuotedMessage`. A recognized
goal/plan plus at least one nonblank quotation shows a local alert and returns
before clearing the draft or invoking submit/steer, upload or RPC. The user
can remove the nonblank quotations or change the request and explicitly retry.
Ordinary quoted messages
keep their existing envelope; neither the client nor the engine unwraps that
envelope to silently drop context and activate a command. Pure-text commands
continue through the existing PC engine semantics (`C-009`, `C-033`).
Hovering a user bubble or a finished assistant answer reveals the event
clock (`formatMessageTime`, ISO on `title` / `datetime`) next to the
actions, so a transcript row can be matched to a log line. The row sits
under the request and under the last finished answer of that turn, keeps
its height, and pointers fade the ink in on hover or focus. A touch screen
keeps it up. Each user
bubble has a copy control and an edit control under it. Edit turns
that bubble into an in-place editor (Cancel / Send) — the draft stays in the
bubble, not the composer. Send truncates the log from that `user_message`
seq (`POST /api/threads/:id/turns` with `from_event_seq`) and starts the turn
again at that position: everything below vanishes first, the edited bubble
stays with the new text. The engine stores the cut as a `rewound` event in
the truncation's record-lock section, so a lagged or reconnecting desktop or
phone gets it on catch-up (`models/stream` checks this order). Clients
keep a local pending row so the bubble does not blink out before the
replacement `user_message` arrives. An image-only send has nothing to copy,
so copy is hidden and edit still opens the box; the original images ride
along unless new ones are attached.
**Retry** on the latest failed desktop/Web turn reopens that same turn
(`POST /api/threads/:id/retry`). The next model request keeps the stored
user message and completed tool results, drops a trailing tool call that
never received a result, and does not rewind later history. The stream
records `failure_continued`. Editing a bubble still uses `from_event_seq`.
Historical `retry_turn_id` is read-only lineage and is not followed.

Reopening a failed turn and appending its manager `failure_continued` event
share a transaction. The engine publishes the committed event before starting
the manager. Handoff and startup use the latest such event on this turn to
separate attempts. A prior failure cannot settle the retry. A later manager
terminal event still settles it even if the process exited before updating the
turn row. Explicit Stop remains authoritative.

`⌘F` finds in the open conversation rather than in the window chrome
(`frontend/src/lib/find.ts`, `frontend/src/lib/find-dom.ts`): a floating bar
over the transcript, CSS Custom Highlights on the live text nodes, and the
first collapsed thought / tool payload opened when a two-or-more-character
query sits only in its body. The live count can be large; only a window of
hits around the current one is painted, and stream updates are coalesced so a
live turn does not freeze. `Esc` closes that bar; an open image preview owns
Escape first. Escape never interrupts a running turn. The composer's **Stop**
button is the explicit PC control for stopping it.
The composer overlays the bottom of the transcript: a fade, not a hairline,
so the last lines sit under the box (`frontend/src/lib/composer-chrome.ts`).
`--composer-pad` on the conversation stage is the box's height, so follow and
a jump still leave the last message readable. The box does not measure itself
while a CJK IME is composing (`resizeComposerArea`): `height: auto` on every
preedit key jumped the candidate window. Overflow stays `auto`; the thumb is
hidden while the draft fits. `overflow: hidden` on an empty box made WKWebView
drop paste until the field already had text. A paste of the draft just sent is
not the IME echo that clears the box. A paste the browser left unchanged is
inserted on the next task; doing it in the paste microtask wrote the text
and then the browser wrote it again. A `usage` pulse updates only the
ring (`ComposerContextMeter`), not the textarea — rewriting a controlled
field mid-composition is what made typing feel stuck during a live turn.
Finished `/goal` sessions render their answers through the same block list
as ordinary turns (`GoalSessionTurn`). Process details stay unmounted behind
work disclosures. `MemoMarkdown` reuses unchanged completed answer text so a
new streamed token does not reparse earlier answers.
A ring on the composer (`frontend/src/components/app/context-meter.tsx`) shows
how full the last manager prompt was versus this model's token window. Hover
it for the compact count and this-turn billed in/out/cached/thinking. The window
comes from the selected name (`model_context`, then `context_window`); switching
models changes the percentage without another call. Settings lists one window
field per catalog name so two models on one endpoint are not forced to share a
limit. `0` means unknown — a count,
not a fake 0%, but the arc still grows on a saturating curve scaled by the
compact character budget so the control is not a dead empty circle. The Trace
tab repeats the same snapshot under the turn summary.
Dropping files onto the composer (`frontend/src/lib/composer-drop.ts`) is the
same attachment split as pasting files or choosing **+ → Add files**: images
become vision thumbs, and other files become workspace attachments. Dragging
leaves the composer unchanged until drop. Folders are skipped. On send, those
workspace files are named on the user
message (`files: ["uploads/…"]` on `POST /turns`) so the model reads this
request's uploads first instead of scavenging leftovers already in `uploads/`.
Tool rows are not a JSON dump: `frontend/src/lib/tool-view.ts` picks the primary
argument (command, query, path, …) for the summary, and parses `exec` /
`web_search` / `python_runner` results into stdout, hits, or a failed flag.
An `exec` row stays one truncated highlighted line until it is opened
(including while it is still running — stdout is not the default view);
the expanded body then wraps the full command (`frontend/src/lib/shell-highlight.ts`)
so a long invocation is readable, with stdout underneath.
A `read` of a source file uses the same token colours, chosen from the
path suffix (`frontend/src/lib/source-highlight.ts`); markdown still
renders as prose, and an unknown suffix stays plain numbered lines.
Workspace file previews share one renderer (`FilePreviewPane` in
`frontend/src/components/app/file-preview.tsx`) across two presentation
surfaces coordinated by `frontend/src/components/app/workspace-file-preview.tsx`:
on wide desktop/Web layouts (`>= 1120px`, matching the docked side-panel
breakpoint), opening a file from `FilesTab` or a transcript path button populates
conversation-scoped tabs in `frontend/src/store/workspace-workbench.ts` and
renders inline inside `frontend/src/components/app/file-workbench.tsx` without
blocking the composer; narrower viewports (`< 1120px`) and explicit full-screen
expansion render `FilePreviewDialog`. Each tab freezes its API `FileLocation`
(`scope` and listing `root` token) separately from any project `citeRoot`
directory string used to format `@path` composer citations, and `removeWorkspaceFile`
(`frontend/src/store/workspace-files.ts`) closes matching previews after deletion.
`frontend/src/lib/panel-width.ts` clamps the docked right panel against the
measured sidebar width so the conversation retains at least `360px`, and derives
split directory-tree visibility purely from `panelWidth >= 520px` and the user's
`treeOpen` preference.
`ToolInvokableDefer` can turn a Go error into `error: …` text with `err=nil`;
`exec` can also succeed as JSON with `failed: true` / a non-zero `exit_code`.
The UI treats both as a red error, not a grey success.
`resume_agent` continues a finished worker under the same `agent_id`; a second
`spawned` event for that id is a continuation, not a second roster row.
`spawn_agent` with a role that already exists continues that worker
(new task, same id): queued as steering while it is running, resumed after
it finished. A role that is a path, or otherwise not a short job name, is
rewritten to that job word before this check (`-2`, `-3`, … when the word
is already taken), so the roster is not the path the model invented.
`fork_context` does not mint a twin for an existing role. For a new worker,
`forkContext` removes manager System messages and labels the remaining
conversation as historical context before placing it in the worker inbox.
The worker system instruction and assignment remain its role; inherited text
does not carry the manager personality or orchestration policy. Same-role
resume keeps its existing history formatter.
`close_agent` is only for a still-running worker; leftover finished ids
return `already_finished` rather than `cancelled`. The chat hides that
call (Trace keeps it), matching the TUI.
Live status text (heartbeat, pending tools, wait roll-up, sub-agent activity) is
rendered by `MarqueeText`: a sweep while the work is in progress, a scroll if
the line overflows, truncation once it is idle.

## Work graph

Automatic recording reads one completed turn up to its durable manager
terminal. The store groups call and result IDs by call identity, agent,
generation and receipt scope, then fetches bodies by primary key. Manual
history replay retains its cross-turn reader. Retry exhaustion leaves the
source pending and logs the last cursor. No extra events index is required.

Each digest handler keeps at most one rendered string. The store supplies a
read stamp over the owner, revision and source state. Project HTTP polling
also uses this stamp with the data generation. Both paths check the stamp
again before retaining a new result. See [Digest](docs/GRAPH.md#digest).

One graph kernel gives agents a shared record of what the work is about: a graph
of **subjects** and **links** plus an ordered **to-do** list, available through
model-selected writes, read context and explicit extraction. It replaced the Nuwa project
mode (planner/executor split), the work-record ledger and the project knowledge
base with its wiki build. The behavior is in [docs/GRAPH.md](docs/GRAPH.md);
this is the module and data flow.

| module | owns |
|---|---|
| `internal/graph` | the kind catalog (`frontend/src/graph/kinds.json`, embedded by the `frontend` package and served by `GET /api/graph/kinds`), identity normalizers, evidence shape, request validation. No storage, no engine |
| `internal/store/graph_*.go` | the five `graph_*` tables, identity-key merge, version checks, to-do ordering, evidence resolution, revision counting and tool-call receipts. `ApplyGraph` commits one batch in one transaction |
| `internal/engine/graph_*.go` | the read and write tools, bounded digest, explicit extraction and legacy replay compatibility; admission for manual task corrections |
| `internal/server/graph*.go`, `internal/remote/graph*.go` | HTTP reads, task-to-project merge, manual corrections and the `graph_updated` SSE frame; paired phone RPC |
| `frontend/src/components/app/graph`, `mobile/src/components/work-records.tsx` | Work records scope selection, merge and manual corrections; one `GraphBoard` drawn from the selected snapshot |
| `models/graph` | graph writes, drawing, recording, revisions, owner changes and extraction admission |

A graph belongs to a task or a project. Turns use their task's graph and
freeze the tool switches (`turns.work_ledger`, `turns.work_ledger_read_only`).
An ordinary manager uses `update_graph` during normal execution to record
supported findings and reconcile open to-dos by ID and version. Workers,
planning and already read-only turns use `read_graph`. Answer admission is
independent of graph coverage. A successful newly admitted turn can leave
pending local projection work. One engine-owned worker applies supported
paired file and web receipts for that source turn with the existing replay
keys. The store uses the persisted task binding and paired file operations to
omit agent-written process files from the graph and record their source keys as
processed. The same check applies to model batches. Restore can continue pending
work and clear retires it. The worker has no model or tool execution path.

A file-backed store has a single writer and a separate read-only SQLite
connection for the pending scan, receipt pages and replay anchor lookups.
Private in-memory stores keep one connection. File classification groups
paired tool receipts by conversation within each transaction, retains the
ordered paths and checks human references once per source conversation.
Each graph commit still checks ownership, pending state and evidence in the
writer transaction. No file classification survives that transaction.

After three page deadlines without progress, the worker defers that turn
for 15 seconds. Repeated failures double the delay up to five minutes.
New completions wake the worker for other turns. It waits without a database
connection or admission, and shutdown cancels the wait. A fresh engine or
a new backup generation starts from the durable pending rows.

An explicit merge validates the selected project against current task
membership and copies the curated task graph in one transaction. It reuses
identity matching and additive writes and uses a project revision as its receipt.

A selected-text correction starts from one durable transcript event. Desktop,
Web and paired phone submit a task and data generation. The engine admits
the write and the store validates the original byte selection, relationship
versions and request identity before committing a revision. The existing
graph update path refreshes clients. The write does not start a model turn.

Basic enrichment commits supported subjects before requesting explicit
relationships for those stored identities and their original source. Its
receipts distinguish subject and relationship stages so a later replay can
resume incomplete work. A unique exact display name can resolve a relationship
endpoint within the offered set. Aliases only help verify the quote. An exact
excerpt with an unsupported identity or missing endpoint evidence yields a
redacted review item and permits stage completion. Malformed responses and
write failures keep the affected stage open for retry.
Detailed enrichment uses its existing receipts for
facts, revisions and to-dos. Both modes use the conversation's selected model.

Writes are ordered against settings changes and turn removal. The ordinary
tool schema requires citations on each subject, link, link edit and to-do,
including status-only changes. Each numeric
ref locates a durable tool result under the caller's scoped identity. The
store verifies the paired call, the original result and the unique matching
text span. An offered ordinary passage ID carries its source ref and can
select the full verified byte range. An explicit quotation limits the span
to its unique match within the selected window. The stored locator includes
byte offsets and hashes. A direct quotation of a decoded JSON string can
resolve to its unique encoded span in the original result.
Versioned link edits and new edges can commit together. Committed legacy call
identities can still replay their original receipt.
The ordinary write adapter reconstructs complete provider-encoded arrays,
maps unambiguous field aliases and separates independently cited subjects
and versioned to-do changes before strict decoding. It can resolve an exact
public identity within the current batch. Inferred refs expire with the batch.
Native and recovered JSON share the same transaction and evidence checks.
Diagnostic copies omit string-encoded arrays because their contents can
include quotes and credentials. An intervening eligible tool result clears
the repeated-refusal count and can reopen paused writes. Before a pause, the
overall refusal count survives new tool results until a write commits.
The writable manager's model adapter adds those refs to matching tool results
in a request copy. A JSON object keeps its existing fields and receives an
additional metadata field. The original messages remain available for
transcript storage, compaction and worker context.
For a just-returned group, the adapter subscribes before reading. It waits
up to 100 ms per outstanding recent result, capped at 400 ms for the group
and bounded by the request deadline. A single shared deadline covers all
notifications. Only a durable scoped receipt can provide a selector.
For passage suggestions, the store can fetch bodies up to 32 KiB each
for the latest 16 distinct unambiguous calls in the request. After receipt
and scope checks it processes up to 128 KiB of those bodies, newest first.
It shares 48 choices and 7,680 excerpt bytes across results. The adapter
checks exact visibility against the potentially shortened model input.
Each ordinary manager run has a bounded map from short passage IDs to full
selectors. It holds no excerpts. The writer hashes the submitted selector
for receipt replay, expands exact matches and verifies the original source
and range in storage. An invalid selection from a verified source can return
the same bounded choices as a scoped source read. On that refusal the
ordinary writer checks a bounded number of later citations in the same
transaction, sharing its verified source cache. It returns up to three more
selection errors without applying later changes. The tool offers selectors
once per source. Diagnostic copies omit all excerpts.
When the model already has a tool result whose receipt is still being saved,
the adapter waits briefly for publication and verifies it in storage before
including its ref.
`store.ApplyGraph` checks the owner and cancellation, classifies new GitHub
repository locators and normalizes identity
keys, merges or refuses, validates evidence, assigns positions and appends a
revision. Resume of a historical explicit extraction can still use
`update_graph`, with the caller and source round taken from runtime context.

History replay queries completed-turn receipts in bounded pages and commits
local projections through the same writer. Each transaction binds the source
event to its revision, so a retry reads only the unapplied receipts. Local
replay keeps paired successful fetches and resolvable file operations. Each
observed file keeps its full path and commits with its optional task link in
one transaction. Semantic enrichment is explicitly invoked. The conversation
model receives bounded chronological windows of terminal turn evidence. The
host includes qualifying context from recent turns and current graph rows.
Each record cites a precise span and at least one source belonging to the
change's terminal turn. Versioned relationship corrections preserve earlier
assertions. A to-do preserves its original proposal evidence separately from
settlement. The same bounded review request checks relationships and terminal
to-do changes against their own exact current excerpts. Completion needs a
qualifying paired result or explicit current human confirmation of the same
action. Failed and superseded actions need evidence of their specific outcome.
Semantic settlement updates a tracked action by its saved identity or earlier
committed slot. An action opened earlier in the same group needs an exact
original human request, retained as origin evidence, and separate later
settlement evidence. Findings can still produce their supported relationships.
An untracked terminal proposal yields a redacted Trace abstention and leaves
its slot empty, so later proposals can resolve only the exact slot that
committed. Generation can split or retry invalid output within bounded
attempts. Trace records the reason and source sequences.

The Work records panel uses the active conversation's live turn status for
both graph actions. Desktop HTTP and paired phone RPC call the same engine
admission and bind an explicit clear to the selected task graph owner. A
conversation-scoped submission flag covers the pending request across panel
remounts. The paired phone follows the admitted turn identity and replay mode
through its existing conversation watch.

Read path: `read_graph` serves the model by page or by subject id. Credential
attributes (`secret` in the catalog) reach only that by-id read; the digest,
HTTP, phone, logs and Trace carry the attribute name, never its value, and
backups can strip them. The digest lists identifiers, versions and counts,
never attribute values. The desktop panel reads
`GET /api/threads/:id/graph` or `/api/projects/:id/graph` and refetches when
a `graph_updated` task frame arrives (on the thread's `events` stream with
`graph=1`). The project view polls its own graph. The phone polls the `graph`
RPC with the revision it holds, so an unchanged graph costs one small frame. Oversized
snapshots use a bounded immutable transfer on the paired link. The phone
assembles contiguous bytes for one owner, revision and data generation before
publishing a picture. A subject's analysis state is derived in the front end from its to-dos and the turn's
running state, never stored.

The store applies the same legacy-record curation to snapshots, digests and
project merges. It resolves duplicate IP identities and uses paired tool and
write receipts to identify uncorroborated search results, directories generated
solely from file paths and process files under a task's bound work directory.
On the shared graph canvas, one task or project anchor carries every component
of a non-empty picture; it is a synthetic node (`work-graph-scope`), not a
subject or a catalog kind. Each component is tied to it once, at the subject the
component's own tree starts from, by a dashed undirected scope line, and the
anchor is the fold tree's root. A later round's unrelated subjects therefore
join the same picture instead of appearing separately, and the root never moves.
Switching a kind off or merging it re-hangs what it hid from the anchor with the
same scope line, so a legend action never turns membership into a relationship.
Scope lines are not stored relationships: they stay out of subject details and
the link count, and a recorded relationship always remains a solid arrow that
shows direction, with its relationship name in the subject details.

Deleting a conversation removes the graph it owns; deleting a project removes
the project's graph and its conversations' graphs. A backup carries the tables
and removes what omitted conversations wrote. Tables written by the removed
modes stay on disk, are not read, and follow the same deletion and omission;
a turn recorded in Nuwa mode ends with "the Nuwa mode was removed" instead of
resuming (`internal/engine/nuwa_removed.go`). See [Data model](docs/DATA_MODEL.md).

## Independent conversation coordination

The host manager mounts `list_tasks`, `send_task_message` and `read_task_messages`
from `internal/engine/task_coordination.go`; workers keep the existing swarm-only
`send_message`. Discovery joins non-archived conversations with live runtime and
scheduled-wait state and resolves each real workspace. A message is an event in
the recipient timeline with source conversation/turn metadata; the sender's tool
receipt links that sequence to its own Trace. Persistence and broadcast share the
same sequencing lock as normal events. `internal/store/task_inbox.go` checks
the source turn, active conversations and inserted payload together for live
sends. It reads inbox pages and verifies cursor advancement in one transaction.
Only after a successful store write does
an active registry queue a system notice to read the inbox at its next boundary.
The notice contains no peer body. Bodies are untrusted data returned by the inbox
tool, not human steering, permissions or resource locks. Reading advances the
thread's durable cursor monotonically without changing conversation activity;
explicit cursors allow recovery/rereading. A history rewrite also retracts a
cursor into removed events in the same transaction, preserving reads after restart.
Idle recipients are not woken, human waits are not answered, and late system
notices never become new human turns. Incoming task messages keep their event
identity outside folded work and quiet checks. Desktop and phone show a source-labelled
notice, preserving clipped phone text and the original host event. `C-021`
defines the receipt, acknowledgement and lifecycle boundaries.

## Data layout

```
$ZWAI_HOME (default ~/.zwai-swarm)
├── config.yaml            0600, holds the API key
├── zwai.db                everything else
├── remote/                Host Token + X25519 identity (0600); not in yaml
├── workspaces/<thread>/   one per standalone conversation
├── plans/<thread>/PLAN.md `/plan` draft; not in the workspace
├── library/               shared skills from conversations in no project
│   └── skills/<name>/SKILL.md
└── projects/<project>/
    ├── workspace/         only when the project has no workdir of its own
    ├── installed-skills/  explicit external Agent Skills bundles
    └── memory/            MEMORY.md + skills/<name>/SKILL.md
                           (a copy adds origin_project / origin_name / origin_digest;
                            origin_project `library` is the shared library, not a project row)
```

The task file root contains `work/`, `results/` and `uploads/`.
`taskWorkspaceInstruction` gives managers and workers the upload location
even after `ExploreOnly` filters the tools. Delivery guidance is omitted in
planning. The default results directory applies to a deliverable without
an explicit destination. Presentation instructions defer to an explicit
response format. These are model instructions and do not rewrite tool
arguments, file contents or final answers.

Relative tool paths resolve in `work/`. The Files panel can browse the task root
or the shared project root. Legacy tasks keep their previous layout.
`GET /api/threads/:id/files` lists one directory's complete direct
children, or every listed match when `q` is set. The panel loads the next
directory when it is opened. The reserved task container is visible in the
project tree. Other dot-directories, `node_modules` and `vendor` are omitted.
The workspace is a working-directory anchor, not a permissions boundary:
`exec` runs as the user, and absolute paths work.
That is the "Full access" model, stated plainly in the UI rather than implied.

Project edits prepare required managed directories before the database update.
The PC form sends only fields changed from its opening snapshot. A manager
description write checks the turn origin, ownership and previous text in SQL,
then invalidates the same project-list revision as a manual edit before replying.

A project's memory is kept here rather than in the working directory so it does
not change a repository as a side effect of a turn. `skill_view` opens learned
skills from the memory tree. User-installed packages live separately under
`installed-skills`. The engine snapshots their metadata at turn start and
binds the project-scoped `load_skill` tool to the manager and workers.
`load_skill` opens the selected package on demand and returns its base directory
for relative resources. A `SKILL.md` already in the workspace is a regular
workspace file. The installer stages validated ZIP files inside the project
data directory and publishes the complete package with a directory rename.
Project deletion invalidates the external catalog before removing its files.
A request holding the old catalog cannot publish a staged upload.
Deleting a conversation removes only its app-managed task files. Project
deletion preserves user-selected workdirs and task roots still owned by other
conversations, even when those roots are physically under the deleted project.

## Project distillation

During planning `projectContextForQuery` constructs only the read tools
and selects `PlanningPromptSections`. Both roles keep the notes and skill
index. Only the manager sees the project's instructions. A separate
post-turn review remains subject to its normal configuration.

Retrieval runs separately from distillation. It defaults on when both global
and project memory are enabled. An explicit `memory.relevant_context: false`
disables it. When a project turn builds its context, `internal/memory` selects complete paragraphs from
the human-edited knowledge file and ranks the tail of the skill index.
`internal/engine/project_recall.go` admits only versioned project records with
resolvable sources in the recent explicit merges. A 250 ms database deadline
bounds the optional graph lookup. A failed lookup omits that input. The
manager and worker prompt builders share the selection, which requires no
extra model call. Reconstruction uses the stored turn request.

Eligible project links carry their original predicate separately in memory.
If the first selection yields no complete record, `internal/memory` matches
Chinese and English aliases against that field and packs links under the
same budget. The predicate field is excluded from JSON. Recall never parses
arrows in display text or rewrites link identities or evidence.

On overflow, project recall preserves the first fitting match and breaks
remaining score ties by serialized character cost. Selection and presentation
are separate. The renderer checks the selected records against normalized
paragraphs in the original document, including repeated occurrences. It
restores document order for a complete match or an unambiguous selection
with a visible Markdown heading. A fenced title cannot anchor an unseen
section. Mixed, ambiguous or unheaded partial selections keep rank order.
The coverage label refers to paragraphs of the knowledge file only.
When a visible heading is followed by records from a section whose heading
was skipped, spare space can identify the affected records by position
starting at one. A shorter warning can flag an omission when the list
would overflow. These notices never replace a source, an exclusion check
or a lookup hint. Absence of a notice cannot establish completeness.

The per-turn context uses remaining character space for a lookup hint and
checks on applicability and independent decisions. A second view of a short,
complete reference can fit there too. Concatenating the pieces of each group
reproduces its paragraph with every delimiter. The split has no authority
and establishes no semantic boundary. No view replaces or truncates a hit.

The same switch offers the read-only `read_project_topic` tool to the manager and workers. Each
lookup reads current project knowledge, notes and skill descriptions.
For an enabled project with up to eight distinct standalone unsigned
integer literals in its notes, the manager and workers may also receive a
bounded arithmetic comparison on the model's copy of a file receipt.
Only the latest complete small UTF-8 CSV read is eligible, with at most
one file per batch. Topic or history lookups may follow. Other actions,
new user messages, ambiguous calls or withdrawn topic access stop reuse.
The first record supplies candidate labels. Each reference value selects
nonconstant columns after the first whose unsigned values span that number.
Each group preserves row order and separates the cells below, at and above
the reference with exact integer arithmetic. A repeated first field cannot
merge two records. The byte limit for the extra content is the smaller of
2,048 and the configured note limit.
If there is no applicable numeric comparison and the table has at least
three columns, each model-only line instead pairs every value with the
corresponding heading. Labels are candidates from the first record. Pairs
preserve column order, empty values and repeated first fields.
A view that would overflow is omitted in full. It never changes the trace,
file, memory catalog or available tools.
Heading pages include nested sections. The cursor binds the exact query
and source revisions. A complete previous note digest can locate the live
entry. The tool can resolve up to three event pointers for each of the two
latest edits per note, with a 250 ms identity lookup deadline per note and
at most four notes per page. Project membership, turn, row, kind and event
time must still match. Event references identify the historical source.
A steer can have later revisions, so inspect its effective text separately.
The existing work record marker excludes topic receipts from compaction,
graph citations, review and distillation. The agent receives the original
topic response without additional graph source refs. The index signals
`no_headings` for a nonblank document without recognized headings. A query
marks `whole_knowledge` only when a single item in that page matches the
entire file at offset zero. A terminal page alone proves neither condition.

`referenceOrder` inspects the complete tool batch before parallel dispatch.
A batch containing `read_project_topic` runs the lookup but refuses concurrent
`write`, `edit`, `propose_plan`, `memory` and `skill_manage` calls with
`project_evidence_pending`. A later model decision can submit changes under
the usual permissions. Each manager and each worker has its own state. This
ordering check covers those tools only. It cannot interpret the lookup,
validate the conclusion, or control commands and external effects.

Review and project distillation check a tool receipt in full before
accepting the visible quote as a source. They share the work graph's
check for a failed or unfinished result. A transport error, a textual
error prefix or a negative top-level status excludes the result from
successful evidence. JSON fields are checked independently, including
duplicate keys. A nested data field does not describe the outer call.
The review sees the diagnostic context with a warning beside the tool
label, even when the refusal itself falls outside the visible excerpt.
That label counts toward the review budget and stays outside the source
bytes. A separate successful result may supply evidence for the repair.
Graph citations can still document the attempt but cannot use that
receipt to mark work complete.

Full-text distillation rechecks the whole tool result on every byte window,
including the first window after a saved checkpoint. SQLite checks all
top-level JSON fields before the caller can cite any segment. The SQL uses
the same unfinished status list as review. Plain results need only the
trimmed prefix for this check. For malformed JSON objects, a bounded read
of up to 64 KiB lets the ordinary decoder catch a refusal before truncation.
If a possible object exceeds that fallback limit and cannot be parsed, skip
the record. Returned evidence always uses the original bytes and offset.

Each manager run binds its own `memory` and `skill_manage` tools to the
original project, conversation and turn. Every new request checks whether
to keep offering those writers. A late or guessed call passes a second
check at the local write, using the same publication locks as turn review.
Only the project tools in the manager's private list receive this wrapper.
The settings read lock covers the local operation. Provider calls, event
publication and adapter middleware remain outside it.

Managers and workers also bind `skill_view` and `read_project_topic`
to the original catalog. A single indexed lookup checks that the owner
exists and the catalog and the conversation's current project allow memory.
Moving a conversation never retargets an open reader. Reading a skill updates
usage under the local publication locks. A topic lookup can resolve history,
so it checks access and the topic switch both before and after reading,
without those locks. A late refusal withholds the entire result. No access
check can withdraw a snapshot already supplied to a model.

Once a turn review acquires its project gate, `memoryScope` checks that
the conversation and source turn still exist, the conversation still belongs
to the selected destination, and memory is enabled. This also runs before
a repair request. Each skill mutation and the final note commit recheck
ownership under the workspace and history locks. Settings publication waits
for the local commit under a configuration read lock. The model request
itself holds none of these locks. A projectless destination requires a
projectless conversation. Losing a project cannot turn an ineligible review
into a shared library write. Manual reviews and catalog folding retain their
separate eligibility when only automatic extraction is disabled.

Review validation binds original event identities at each successful draft
operation, independently of the presentation order of net changes. The
existing prepared ledger publishes the history with the Markdown. A
strictly older set of sources cannot change or remove a tracked note. This
comparison uses event time, excluding review queue delay. It cannot decide
whether a newer source actually contradicts a rule. Explicit supplements
and exceptions preserve the original entry under the same capacity limits.

Manual Distill shares the Memory reviewer and per-project review queue. A
host-owned read snapshot maps reviewer handles to original history records.
One validated proposal can update notes and Skills through their existing
stores. Manual runs keep one SQLite receipt for the project.
For a successful turn with project memory and auto-review enabled, the
existing reviewer applies notes and Skills in one batch. It publishes their
committed revisions in the original turn's `memory_review` event. Current-task
and current-project manual distillation freeze source identities in SQLite,
read bounded batches in order and commit a cursor with each accepted receipt.
Full-text mode also commits the byte offset inside an unfinished source. The
event cursor advances after the final segment, and explicitly resumed jobs use
both saved positions. See [the distillation design](docs/plans/2026-11-23-unified-project-distillation.md).

## Integrated terminal

The title-bar icon (every click) and ⌘J are a bottom PTY, not a second
workspace. The client names a conversation or a project; `engine.TerminalDir`
picks the conversation's execution directory (task-local `work/` for new
conversations), or the project root for a project-only terminal. A
`cwd` query is ignored. `GET /api/threads/:id/terminal` (or
`/api/projects/:id/terminal`) upgrades a same-origin WebSocket, `internal/terminal`
starts `$SHELL` there, and the first text frame is
`{"type":"ready","cwd":"…","shell":"…"}` so the tab label is the path the
server chose. Eight sessions per process.

Open terminal tabs follow the app's light/dark mode and named colour palette,
including hidden tabs, by updating xterm's resolved theme without replacing
the terminal or its PTY connection. The System appearance preference listens
for OS colour-scheme changes while the app is running; explicit Light and Dark
preferences remain fixed.

`TerminalSessionView` reads xterm's selection API rather than DOM ranges and
offers the same selection menu. The resulting `Quote.text` starts with
`Source: integrated terminal` and records `Session` (the client tab ID), the
source `Conversation` or `Project`, and the ready frame's `Initial directory`
and `Shell` when available. The selected text follows the source header, before
the metadata so the composer preview shows the selection;
commands are included only when selected. The client does not infer an executed
command, its exit status or a later working directory from shell input/output.
Adding the quote targets the current composer while preserving the terminal's
original source. Editing, removal, durable draft storage and `<selected_text>`
serialization use the existing quoting path without a second message protocol.

## Shell differences

Everything is shared except the native affordances. File reveal and URL opening
are advertised by `GET /api/meta`; project-directory selection depends on the
live native bridge in the current window:

| | `zwai web` | `zwai desktop` |
|---|---|---|
| listen address | configured (default `127.0.0.1:8787`) | random loopback port |
| `mode` in `/api/meta` | `web` | `desktop` |
| `capabilities.reveal` | `false` — download instead | `true` — opens the file manager |
| `capabilities.open_url` | `false` — `window.open` a new tab | `true` — system browser |
| integrated terminal | same PTY on the loopback process | same |
| project working-directory input | manual absolute path or empty managed directory | same, plus system directory picker |

`frontend/src/lib/workdir.ts` sends directory requests through the Wails raw
message bridge. `internal/desktop/directory.go` checks the window origin, opens a
directory-only picker, and returns the single existing absolute directory.
The frontend fills the project form without trimming path whitespace. Save
and runtime resolution preserve the same directory; a missing selection is
refused without falling back to a trimmed sibling. The existing
`POST /api/projects` / `PATCH /api/projects/:id` validation and persistence flow
remains in use. Cancellation preserves the field, and a closed form
ignores a late result. No directory is uploaded or copied. See
`C-026` in [CONTRACTS.md](docs/CONTRACTS.md#c-026-project-working-directory-selection).

The in-app terminal is not a desktop-only affordance: web mode is still a
loopback process, and the shell starts in the conversation's workspace on
that machine. `capabilities.memory` is not a shell difference: it reports
`memory.enabled`, so the project dialog does not offer a switch the install
will ignore.

## Design rules that shaped the code

- **One HTTP surface.** A `wails://` asset protocol would have meant two upload
  paths and two download paths. Loading a local URL keeps one.
- **No hardcoded model or endpoint anywhere.** They come from config; `OPENAI_*`
  only seeds blank fields on first run.
- **Same-origin only.** HTTP writes and PTY upgrades share the serialized
  loopback origin check. The server emits no CORS headers. The listener
  address, including an inherited socket, controls whether the engine offers
  the desktop browser and file-manager actions.
- **The turn id is the debug handle.** Every event and model call carries it, the
  UI shows it, and `zwai trace <id>` reconstructs the run from it.
  The CLI and HTTP share a per-turn store transaction. Diagnostic copies
  use `Event.DiagnosticText` before JSON output, CLI formatting or phone
  clipping. Recovery can still read the original event.
- **One motion vocabulary.** Durations and easings are `@theme` tokens in
  `frontend/src/index.css` (90 ms press, 140 ms fast, 200 ms base, 280 ms
  slow; one out, in-out and in curve), with the same names in
  `mobile/src/index.css`. Every state change animates only `transform` and
  `opacity`: overlays enter and leave symmetrically at the fast token, banners
  and the docked pins rise once when they mount, toasts pop in, and progress
  bars scale from the left instead of animating `width`. `prefers-reduced-motion`
  removes the movement and the smooth scrolling while leaving the final state
  visible; a theme or light/dark switch suppresses colour transitions for
  the two frames it repaints in.

## Release orchestration

Native desktop acceptance is guest-side test infrastructure, separate from the
product engine. `tools/native_macos_case.py` refuses physical hosts, serializes
cases in UTM `ci-macOS`, and owns a disposable app copy plus home/cache,
data and workspace. Scenario children inherit the private home so checkout
launches do not replace the guest user's normal cached app bundle.
The scenario collects real window/behavior evidence; the runner terminates its
owned processes before deleting disposable state, retaining logs and cleanup
receipts separately. A failed cleanup blocks another case. Host-side provenance
checks do not launch or replace the user's native app.
An optional internal case preparation callback runs under that same lock and
incomplete receipt before the App starts. Its final admission runs immediately
before App Popen; a separate handoff waits for the actual scenario's same-birth
power owner. Both share the original work deadline; cross-process expiry uses
the original work budget projected once onto system RAW, with wall expiry
retained for frames and one mapping to each receiver's local monotonic clock.
The preparation login
actor uses a case-root relative socket and a pinned one-shot client: Root
approves current before/after frames, credentials remain in memory, and missing
SDK lock fields stay unknown. Finite power bridges are original-case children,
not login proof or accepted native behavior. The scenario proves its passive
display/system hold and removes setup UserIsActive before idle measurement.
See `C-031` and
[Testing](docs/TESTING.md#native-desktop-isolation-f-430--c-031).
The campaign control module offers an optional final launch admission after its
log I/O, separate from its existing ownership-lock admission. Input-body capture
and offline stage revalidation live in `tools/native_macos_input_evidence.py`,
which belongs to the same frozen runtime dependency set as the scenario modules.

The optional [UTM release gate](docs/RELEASE.md#utm-desktop-gate) binds a
retained archive set to its source, tools and evidence. The Mac queue runs
selected resilience phases through `native_macos_resilience_case.py` and the
existing case runner. Windows uses a UUID-bound guest-agent observer,
a limited interactive task and separate kill-on-close Jobs. The release
coordinator rechecks evidence before handing digests to the publisher.

`make native-smoke` runs `tools/native_macos_smoke.py` through that same lifecycle.
Its `--case` entry validates the prepared helper and probes current invocation
permissions and console/login state under the case exclusion lock, before any
app copy or launch. The probe shares the original work budget and saves a
classified `native-preflight.json`; missing lock state stays unknown and a
ready route still needs the scenario's actual window and behavior evidence.
It combines readiness, an offline worker/tool run, Trace assertions, native
accessibility checks and a window screenshot into one guest command. The runner
records phase/total timings under a default 60-second round budget, reserving
time for cleanup and refusing success after budget expiry. Build/first transfer
and explicitly longer recovery cases retain separate scopes and budgets.
`make native-smoke-prepare` compiles `tools/native_macos_ax.m` alongside the
candidate, recording source/build/binary identity. The timed scenario validates
that receipt and invokes direct AX calls rather than per-attribute System Events
requests. The helper owns no application lifecycle: it checks the case PID and
WebView origin before observing, filling or pressing the unique enabled Send
control; the Python scenario retains Trace, actual file bytes and screenshot
assertions, and the runner retains shutdown/data cleanup.

Initial readiness may reacquire a fresh snapshot after the strict helper reports
an incomplete `AXRole` message (`kAXErrorCannotComplete`). The completed failed
call's exact durable receipt must match before the existing poll continues;
its graph is discarded and its code/streams remain unchanged. This applies only
to empty initial snapshots in the original shared deadline. Identity, permission,
inventory, evidence, input, timeout and malformed-graph failures still refuse.
Snapshots retain their existing activation/raise behavior; this is observation
reacquisition, not repeated fill/Send/Press. The helper's process-default two-second
AX timeout bounds descendant messages, not the whole graph or native case.

The iOS source Info.plist retains the authorized application-wide export declaration. Preflight reads it before an archive, and IPA verification checks the exported field matches. Frozen sources without that field use an exact private source/build confirmation. Source, IPA and exact receipt conflicts fail the platform; ordinary version increments do not require repeated classification questions. Encryption use or implementation changes require reassessment. See `tools/test_release_ios_compliance.py`.

`tools/audit_pending_batch.py` joins the delivery and TestFlight ledgers with GitHub Issue states and main ancestry. It counts commits after the last public source SHA and elapsed time since the oldest accepted unallocated change. `tools/release.py` selects only that batch's outstanding desktop/mobile platforms and connects Make local builders and the GitHub publisher to `tools/release_ios.py`. The iOS adapter uses the existing private App Store Connect client for archive/export/upload, compliance, group association and review. An already qualified unpublished allocation can resume its frozen ancestor source through the existing `--source-dir` entry after main advances, with exact workset, accepted source containment and complete recorded platform-scope checks; new allocations still use latest main. Later commits remain outside that allocation, and native/package/State gates remain independent. One clean pushed main batch/version identifies the source across platforms; TestFlight archives reuse the last successfully published marketing version and advance the package-derived build number. An explicit private marketing_version starts a new train for new candidates; retained state/IPA/source receipts freeze the original train on recovery. Group association is followed by an availability read before any review request. Platforms execute serially with independent gates. The Mac and Android updaters inspect earlier GitHub Releases when the newest release has no compatible installer. Private signing configuration and resumable platform state remain under `ZWAI_HOME`, outside Git. See [docs/RELEASE.md](docs/RELEASE.md).

Worker watchdog recovery (`worker_timeout.go`, `internal/engine/worker_timeout.go`)
is bounded across lifetimes of one worker. Completion classifies the actual
watchdog context before notification/archive; resume and restore retain its
counter. Three consecutive failures make the next restart terminal for the
manager. Event replay restores the budget across process restart, including old
worker-specific watchdog receipts. Explicit human new input or goal Start resets
it; model `reopen_goal` does not. The terminal turn path blocks pursuit and pauses
only its owning recurring schedule. Failed pause persistence is never success.

## Completion attention

`internal/store/completion.go` commits an eligible primary terminal event and
its thread completion watermark atomically before the engine broadcasts it.
Quiet and cancelled turns stay out of attention; worker events retain their
existing Trace path. A durable terminal-number floor prevents old read requests
from matching a new result after rewind/restart. HTTP `POST …/read` and paired
RPC `read` carry the exact observed event number. Client UI acknowledges after
the main result renders visibly; polling/recovery only reads snapshots. Phone
`list.attention` is independent of live work and ordinary page quotas. Its own
byte-bounded cursor pages use `more` with `group:"attention"`, preserve loaded
pages on polls and keep every unread result reachable (`F-125`, `C-023`, `C-006`).
`mobile/src/lib/inbox-refresh.ts` refreshes an expanded completion window to its
previous oldest timestamp/ID boundary before reconciling it atomically. This
lets a desktop read remove a phone tail row without losing loaded results when
new completions enter the head. Per-host confirmed reads reject stale list
replies; failed refreshes preserve the window. Refresh snapshots compare completion
identities across all loaded head, tail and attention rows, preserving newer
results verified by a concurrent read reply (`C-007`).

Phone PC tabs derive their count from the complete, reconciled inbox when
available. `mobile/src/lib/pc-unread.ts` uses an independent read-only
`more` request for incomplete windows and other connected PCs. It observes
existing Pairlink transports without changing the selected link or watch.
The store counts unarchived conversations above the read watermark, excluding
engine-running IDs and pending thread wakes. A read acknowledgement invalidates
a pending count. Results belong to the same live transport and pairing
authority. Only the displayed PC tabs are reordered.

## Model generation lifecycle

Retained Registry workers share a mutable accounting owner updated only on a
successful runtime claim. `worker_accounting.go` and the provider request context
freeze each recorded model request to its owner after shared backoff admission; later
stream completion does not move the bill. Parked gaps retain the last owner,
backoff observations sample their occurrence owner, and auxiliary post-turn
models retain their original fixed turn. Trace queries use those recorded IDs.

Each recorded model request observes terminal status and local function
signals before and after SDK decoding. A request-local collector joins the
HTTP headers and Chat or Responses envelope with the decoded output, including
stream failures. Only bounded reason codes, signal state and a validated
request ID accompany existing usage in `llm_calls`. The SDK receives the same
body bytes. The observer has no execution or retry authority.

The Injector also binds the worker invocation's fixed identity to each model
request. Provider call records persist its positive worker generation only for
the matching actual agent ID. Generate/Stream completion and later resumes do
not move a request to another worker generation. Trace exposes the optional
`generation` alongside provider/model and the independently frozen accounting
turn. Manager, auxiliary and old unknown records omit it; no history is
backfilled from timing or a latest-generation roster. This adds observation
metadata without changing worker admission, event ordering or lifecycle state.

A streamed model output has its own identity and lifecycle, independent of
its manager turn and worker lifetime. Durable generation start/completion
records let recovery distinguish an interrupted stream from a completed
output. The adapter's start, early terminal and pending-stream interruption
receipts use the fixed worker invocation generation from the same accumulator
as the drained stream. This lets Trace attribute a rejection before body
admission even after the worker resumed under its existing ID.
Interruption and recovery events retain the original output identity
and turn for Trace; clients close that old thinking stream and retain the
reason/recovery notice through replay. Resuming the same worker starts a new
output, without fabricating a worker failure or completion receipt.
See `C-035` in [current contracts](docs/CONTRACTS.md).

Opt-in reasoning-output recovery retains one manager generation's independently
copied input in memory. A capped reasoning-only generation joins its ADK
iterator and real AfterModel writer before the engine claims one durable
same-turn continuation. That continuation uses the complete captured system and
tool history with constructor instruction suppressed for that RunWith only;
the Registry, same-process workers and managed-exec owner remain intact. It
consumes existing quotas and does not imply cross-engine background-PID
reconnection or task success. `models/generation/ModelGenerationRecovery.tla`
and actual Registry/HTTP regressions protect this ordering.


## Desktop and Web transcript history

The renderer opens with the message view of `GET /api/threads/:id/log`.
The server selects visible-message boundaries over stored events and
projects older manager work into counted sequence ranges. The view retains
control events and uses separate upper and lower scan bounds for SSE and
upward paging. The open snapshot supplies the conversation's worker roster
alongside the history. Selecting a worker reads its independent log.

The transcript store replays stored events with their original identities.
Deferred ranges enter the view at their sequence positions. Expanding one
reads bounded detail pages with an exclusive cursor and folds them into the
existing thought and tool components. These reads do not enter the live
event reducer or advance the conversation cursor.

Rewind markers carry the cut sequence, the deleted turn sequence range and
the owners of any deleted rows before the event cut. Live views and
concurrent history pages drop those owners while preserving earlier rows
from other turns. The turn rail uses the deleted range even when its first
turn falls outside the loaded page. SSE and Pairlink discard
buffered transient notifications belonging to retired turns. On reconnect,
the phone resumes after its stored cursor, replaces stale local rows when the
server falls back to a bounded tail, and then applies pushes received during
the handshake in order with each push's own turn status.

## Automatic restart handoff

`cmd/zwai/engine_restart.go` coordinates the existing lease with the old
engine's `internal/engine/restart.go`. New turns, scheduling and automatic
continuations cannot enter once handoff begins. All registries participate,
including workers parked between manager turns. `handoff.go` freezes new
worker/tool admission and snapshots their original tasks, histories, unread
inboxes, timeout budgets and uncertain in-flight tools before waiting for
best-effort summaries. A summary is a pause, never task completion.

Each runtime serializes normal finalization against restart ownership. The
normal path retains ownership through worker parking/cleanup and durable
terminal writes; closing its idle channel alone is not a completed handoff.
Restart waits for every runtime under the shared deadline before taking any
over, then freezes their registries before normal teardown can continue. A
timeout leaves ownership unchanged and returns a retryable failure.

The versioned `engine_restart_checkpoint` event is durable recovery data on
the same turn's Trace. It is not rendered as a chat message or a new worker.
Conversation log, live catch-up and phone watch read that row with an empty
body, so opening a long turn does not load the recovery payload.
Worker observations after a structured checkpoint replay through that history
once, rather than also entering its flattened seed. Separate handoff summaries,
unknown-operation warnings and unread inbox messages remain available. Legacy
workers without structured history retain the seed fallback.
Tool receipts whose original call is absent remain runtime-tagged historical
data with their original identity and body. Their insertion waits until pending
tool results are paired or sealed; it never invents the missing tool call.
`restart_preparing`, `restart_ready` and `restart_resumed` describe the user
visible phases. Recovery retains worker identities, finished results and
human question/iteration-cap pauses. Unknown external effects must be
verified before a tool is repeated; no generic exactly-once guarantee is made.
The engine validates a manager question before admitting its waiter. It
normalizes one model-supplied reserved `other` option to the host's free-text
choice and requires two to four ordinary options. The durable `ask_ready`
event carries the normalized questions and the original turn and call IDs.
A valid `recommended_option_id` places that option first. Its description
supplies the rationale, and clients localize the recommendation suffix for
display. An absent or unmatched ID leaves the original options in order.
Desktop and paired phone render the pending form from that event, or from
`ask_recovered` after recovery. The desktop transcript keeps one question
per turn and call ID even when a live parameter preview arrives after
readiness. A raw tool call can preserve an already answered historical
question when paired with a confirmed answer. Failed
calls remain available in Trace and leave no question card in chat.
An unanswered human ask is not an external effect: the engine suppresses its
own handoff placeholder and narrowly recovers legacy unknown receipts from a
matching unaccepted checkpoint. A durable `ask_recovered` event carries only
the original call identity and questions to PC/phone projections; the private
checkpoint and raw historical unknown receipt stay intact. Confirmed answers
take precedence, and recovery persistence failure cannot start the manager.
The full process replacement is exercised by
`cmd/zwai/engine_restart_acceptance_test.go` using real processes and a keyless
loopback model fixture.

`models/lifecycle/EngineLifecycle.tla` states the ordering rules of this
handoff, Stop before restoration, parked workers, idle exit and shell presence
as a TLA+ model; `make model-check` runs TLC over it and over the earlier
designs it must reject (see `docs/TESTING.md`). Each model action stands for one
locked step named in its comment. A change to those steps changes the model in
the same commit.

## Provider cloud tool boundary

Account Web execution is selected separately from provider-hosted tools.
`tools.web_execution` controls the existing `web_search` and `web_fetch`
function executors. `internal/tools/cloud_web.go` uses the current private
Gateway Host receipt only for the Gateway's two dedicated Desktop Web routes;
it preserves function schemas and ordinary tool Trace, rejects redirects,
propagates cancellation and never falls back locally after a cloud failure.
The server owns current account/Key/tool authorization. Neither renderer nor
model receives the Host credential or the user's default Gateway Key.
For a Gateway `504 fetch_timeout`, the Desktop tool returns a sanitized result
under the same function call ID and the agent can continue the model turn.

Cloud page reads strip the text directive from the destination before the
Desktop Web request. A single URL-encoded text literal may select a passage
that would otherwise fall between the standard head and tail cuts. The client
retains context around the first exact, case-sensitive occurrence in returned
Markdown, within the existing tool budget. The output marks gaps. A missing
passage in a truncated result cannot prove absence from the document. This
does not change tool arguments in conversation history or the local executor.

The PC global preference defaults to automatic account/cloud or anonymous/local.
Each conversation can override it. New turns capture the selected preference
in their durable row and use that snapshot for worker/parked/restart toolsets;
later execution-setting changes apply from the next turn. The account authority
and Gateway origin remain live per invocation, so signing in or changing servers
does not leave a running turn using a detached old account snapshot.

The phone stores two independent origin/account preferences. Direct-model Web
execution uses `auto`, `cloud`, or `off`: automatic attaches standard functions
only with an approved, enabled, unexpired session; otherwise it sends ordinary
chat. Explicit cloud refuses before model dispatch without that session. Off
omits these functions. A tool-capable Chat/Responses model is required; complete
function rounds invoke that account's standalone Search/Fetch endpoints and
continue under bounded round, call and byte budgets. The phone renders public
model text as the stream arrives. The selected model source fixes the Web
route for the turn. The private Gateway source requires the authenticated
`gateway_web_tools` capability and uses its private Search/Fetch routes.
The preset and personal model paths use the existing standalone Web routes
on the account's Gateway origin. A page fetch without browser actions may
repeat one Gateway `fetch_timeout` or `proxy_unavailable` failure inside the
same tool budget. A recognized search or page failure is returned to the same
model as a bounded tool error, together with any successful sibling results.
When the phone's tool deadline expires before response headers, it reports
`web_tool_timeout` as a local tool result under the same call ID without
another Fetch or Search attempt.
A standalone Search or Fetch `402 insufficient_balance` is recorded on the
failed tool. The phone returns a sanitized result under the original call ID
and asks the same model to continue with available evidence. The tool trace
shows the balance refusal when the conversation is reopened.
Authentication, authorization, cancellation, unsafe input, logging admission,
and invalid responses or budgets still stop the turn. Tool errors never change
the model source or run locally.

The separate PC preference uses `inherit`, `local`, or `cloud`. Inherit always
sends an empty conversation override, so phone sign-in cannot override PC global
Tools policy. Explicit cloud requires the PC's own Gateway receipt; Mobile
credentials never cross Pairlink. Legacy shared local preferences read as
direct off and PC local; legacy cloud remains explicit in both scopes. Saving
either new preference does not modify the other.

`meta` and `catalog` include the PC global preference, its selected default
execution and a local account-receipt state. This network-free snapshot contains
no credentials, account identifiers or Gateway origin and does not assert current
server grants. The phone shows the Web execution summaries in Device settings. The summary describes the next turn, not an active turn's captured
execution. A Gateway 401 invalidates only the identical current
origin/user/device/token session. A 403 suspends new data-plane work and marks
local approval unverified while retaining the mounted conversation. Verified
approval resumes access; a confirmed pending/rejected state or failed
verification isolates account resources. It does not invent pending approval.
Gateway 401/403 headers release the unread body before further processing.
Personal-provider 401 responses do not revoke a Gateway session, and late
refusals cannot clear a replacement session. Native model-stream cancellation
also owns listener/open preparation, so logout or Stop cannot strand a stream
whose native listeners are not yet ready.

`internal/config/provider_tools.go` validates `api_mode` and `builtin_tools`.
The existing OpenAI chat adapter remains the default. An explicit Responses
provider uses `internal/provider/responses.go`, which converts Eino messages,
local function declarations and cloud tool objects to `/responses` requests.
The adapter converts function calls back to Eino ToolCalls, while cloud call
items remain provider output and diagnostics. It preserves raw Responses output
for the next function-result/model round and appends clickable citation links
without buffering the answer stream. Existing HTTP silence timeouts, call
telemetry, cancellation and model error provenance surround either adapter.

The Responses stream keeps one local call ID from the first argument preview
through dispatch and Trace. Some endpoints issue a new ID in the completed
output. The adapter accepts that binding only for the same output slot and
tool name after a done event has confirmed the exact argument bytes. It
rejects missing calls and IDs claimed by different functions. The assistant
message retains the provider's original output and the binding for this round.
Full replay and native continuation both send tool results under the final
provider ID. Local filtering and repairs still control which calls are sent.

Each recorded model request carries its cloud receipts into
`internal/engine/builtin_tools.go`. They use the original turn and agent plus
provider/model/request identity and persist as `builtin_tool` events, distinct
from locally executed `tool_call` and `tool_result`. The PC SSE reducer labels
them as cloud activity, and Trace / `zwai trace <turn>` retain the full receipt.
Desktop and Web chat use the Gateway's published FOFA alias and public
parameters with `frontend/src/lib/fofa-tool-display-config.ts` to render
localized titles and queries, and render title-and-status-only cards without
parameters for configured parameterless aliases (including account/audit and
sub-agent aliases).
Managed Gateway delegation receipts preserve the parent call and independent
reasoning and answer fragments. PC and paired phone project the same durable
events. Phone-direct chat projects the Gateway frames into its local transcript.
A matching hosted lifecycle start fences an unsuccessful PC manager stream from
automatic model replay, including when every observed tool has already settled.
The original failure remains in Trace with its request ID, and a decoded
terminal keeps its cause if Stop arrives during publication. A first-byte
timeout on a request with negotiated hosted tool events also ends that attempt
because the Gateway may already have accepted the POST. Empty SSE heartbeats
refresh transport liveness without carrying a model event.
An actual dial timeout before the HTTP transport assigns any connection can
use one reconnect through the same origin cooldown while the request context
is live. An isolated policy caller owns its own retry budget. The adapter
keeps the final dial failure after that reconnect and preserves the caller's
cancellation during cooldown.

Phone-direct Gateway Responses finishes at the validated completed response
and releases the body at that point. A dropped stream retains the visible
partial reply and any tool receipts with an incomplete result. The completed
snapshot fills missing or extended answer and reasoning independently of one
another. A protocol fallback POST requires an explicit compatible rejection of
the Responses request. Losing the response headers leaves its outcome unknown.

This provider adapter adds no database table or engine-owned execution of the
provider's cloud calls. See `C-030`
in [current contracts](docs/CONTRACTS.md).

## Bundled task panels

The desktop and Web inspector resolves registered entries against the active
project or conversation and uses the result to render both the tab and its
content. The Work records tab (the graph) follows the open conversation, including standalone
conversations, with a project fallback when no conversation is open. The conversation
Task panels entry groups visible instances and keeps them mounted behind other
tabs. The store admits a visible projection when the instance has committed
observations or a running source. Open writes initial state for runtime tools.
HTTP and sealed Pairlink close use the same engine operation, committing a
conversation-scoped close marker and deletion before cancelling the instance's
producer context. The host registry controls presentation; the embedded
HTML/JS plugin catalog remains the source for builds and Agent tools. The paired
phone continues to use its conversation panel surface.

`internal/taskpanel` defines the versioned state protocol; `internal/store/task_panels.go` persists conversation-owned projections and a separate delivery journal. Runtime tools provide trusted provenance and bounded producer publication. Repository HTML/JS plugins under `frontend/src/task-panels` own their layout and run in dedicated opaque-origin iframes through an acknowledged SDK channel. The FOFA example producer uses CLI batches and locally owned HTTP checks; no asset fields enter the generic host protocol. See [Task panels](docs/TASK_PANELS.md), `F-137` and `C-050`.

A catalog definition with `renderer:"native"` has no iframe entry. Desktop,
Web and paired phones share the React renderer registered in
`frontend/src/components/app/native-task-panels.tsx`. The app keeps the
published EASM definitions for compatibility. The engine's tool catalog
excludes EASM from new instances and its source registry has no EASM collector.

Existing EASM portraits read the last committed panel state through the common
panel inspection and Pairlink paths. The state keeps the saved graph, source
evidence, totals, trend, components and hosting providers. New publications
are refused. An identical accepted operation can still read its original
receipt. Before serving a database at startup or importing a full or project
backup, the host upgrades known v1 definitions to v2 transactionally, retaining
panel identity, state and history. Reconnect reads the upgraded definition.
Rewind restores retained observations under that definition. Phones that
request v1 receive the published v1 projection.

The paired phone bundles the same plugin documents and `TaskPanelFrame` host.
`mobile/src/lib/use-task-panels.ts` polls small manifests over the existing
sealed link and reads a complete snapshot or exact-base patch through
`internal/remote/task_panels.go`. Each connection owns one immutable transfer;
36KiB raw chunks keep the complete envelope under the sealed frame limit.
Scope/revision/hash validation precedes application, newer manifests do not
cancel an in-flight body, and old cleanup cannot remove a successor. The phone
never fetches PC HTTP or HTML and never starts the source. A full-screen sheet
retains its iframe and zoom when hidden; PC/thread/data-generation changes fence
old results. See the finite `models/panels/MobileTaskPanel.tla` refinement and
the same `C-050` contract.

## Live audio and video (F-183 / C-067)

`internal/remote` negotiates desktop grants. `internal/provider/realtime.go` resolves a public choice and exchanges the device grant for a one-use ticket. The same-origin handlers in `internal/server/realtime.go` return no device credential. The desktop renderer or browser then opens one WebSocket to the Gateway. A paired phone uses its own `mobile/src/lib/gateway-realtime.ts` discovery and ticket exchange. Pairlink, the conversation engine and saved history carry no live media.

`realtime-panel.tsx` owns the call lifecycle. `realtime-call.ts` handles the browser audio graph, independent input and output clocks and one-frame-per-second camera/display sampling. The desktop call panel reads the same microphone preference as dictation. Device choices stay in the renderer for one call. Switching a microphone replaces the source of the existing audio graph. Switching a camera waits for playback readiness before replacing the current preview. When the desktop user enables text, `realtime-transcript.ts` uses native input events or bounded segments from that graph with the existing conversation-scoped speech API. The call input sends text via the live socket. The transcript and chat draft stay separate. The macOS picker is scoped to the app window. Native phones use a per-call Capacitor bridge for capture, playback and WSS, allowing shared display frames to continue if the WebView is suspended. Android uses MediaProjection and a foreground service. iOS uses the system picker where available and a ReplayKit upload extension otherwise. The extension sends bounded JPEG frames through an ephemeral local socket in the shared group. Media is never written to the group directory. Closing the owner invalidates late callbacks and releases all media.
