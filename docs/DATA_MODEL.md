# Data model

Conversation data lives in one SQLite file; settings, phone-pairing keys and
private release receipts are separate files:

```
$ZWAI_HOME (default ~/.zwai-swarm)/zwai.db
```

Phone pairing keys are not in this database. `$ZWAI_HOME/remote/host_token` and
`$ZWAI_HOME/remote/identity` are 0600 files under the private remote directory.
`host_token` accepts a legacy raw token or a schema-1 JSON record containing
`token`, `origin`, `authorized`, optional `host_id`, `user_id`, `username`,
`display_name` and `avatar_url`. `avatar_url` is a public image address on
`fofa.info`, `nosec.org`, `baimaohui.net`, or a subdomain of one of those roots, not
an identity or a credential. An omitted or rejected address does not clear a
previously accepted one for the same account.
Account mode requires a complete origin/account/host-bound authorized receipt; mode
selection itself is not authorization. The X25519 identity remains stable.
Reading legacy raw files is backward compatible in this client; downgrading to
an older client that only reads raw text cannot consume an activated schema-1
JSON receipt. Reconfigure with the older client or use the original private
raw-token backup for that Hub; the JSON document is not a raw token. See
[remote configuration](CONFIG.md#remote) for downgrade handling.
`pending-host-token-*` files contain private candidate token, origin, public key,
creation time and optional `proven_rejected` boolean (default false). They are synced before starting a login and retained after
cancel/uncertain failure so a successful server activation with a lost response
can be reconciled. An existing candidate reuses its file; at most 128 records of
16 KiB each are retained, and overflow refuses new candidates without removing
recovery proofs. A scope may have only one unresolved candidate. Normal retry
uses it before an older active receipt. Only a real current-attempt start `409`
marks it proven rejected; normal retry durably resets the flag before sending
it again, while explicit new-device recovery may stage a replacement first and
retire only proven-rejected records in that same scope. A network/cancel/lost
poll result remains unresolved. Successful activation and cleanup are serialized
under the Host lock and synced; foreign origin/public-key records are untouched.
A storage failure reports `credential_unavailable`. Device code and PKCE verifier live only in the
bounded Go login attempt, never SQLite, YAML, browser URL or renderer status.
Bindings (id, fingerprint,
session) live on the pairlink hub. The phone-reported model and last-seen
time live here in `remote_devices`, keyed by that fingerprint, so Settings
can name a bound phone after it has connected once.
A watched phone reads the same `EVENT` rows the desktop SSE does (clipped
bodies, same `kind`/`seq`); first paint is the last turn on one `ready`
snapshot (the `watch` RPC reply), older rows come from `log` paging. It does not get a second copy
of the timeline.

gorm owns the schema (`AutoMigrate` on every start) and
[`glebarez/sqlite`](https://github.com/glebarez/sqlite) is the driver, so there is
no cgo and no system SQLite to install. The file is opened with
`journal_mode=WAL`, `busy_timeout=5000` and `foreign_keys=1`: WAL is what keeps
the UI's reads from blocking behind a write-heavy streaming turn.

`startup_recovery_generations` points to original open generation events and
pending interruption events by conversation and message ID. The two pointers
settle independently. `startup_recovery_threads` tracks generation backfill
and ties negative parked-worker and interrupted-wake proofs to the worker
evidence revision that was read. A persistent interruption hint lets an
ordinary future wake skip worker history on startup. Recovery can also query unresolved turn,
panel source and schedule report state directly from the original tables.
SQLite triggers maintain or invalidate the projections with source writes.
An old database builds its projection once per conversation. Rewind, editing
or inserting out-of-order generation receipts invalidates the affected
conversation. Backup archives carry source rows. The destination derives its
own pointers from the imported event IDs.

`task_panel_rows.closed` records a human close for the conversation and instance.
It defaults to false for existing rows and survives restart, rewind and backup.
A close atomically persists the marker, interrupts any durable running source,
and appends a deletion to `task_panel_change_rows`. Presentation uses the
running source marker or a retained observation in `task_panel_mutations`.
The indexed `task_panel_mutations.observation` marker lets manifests and transfer
continuations check visibility without decoding publication bodies. Migration
classifies existing receipts from their update envelopes. Opening mutations
have an empty operation ID. Empty patches, including legacy source claims, do
not count as observations.

Phone preview and live-edge reads use `idx_turn_thread_seq` on
`turns(thread_id, seq)`, `idx_evt_thread_turn_seq` on
`events(thread_id, turn_id, seq)` and `idx_evt_thread_turn_kind_seq` on
`events(thread_id, turn_id, kind, seq)`. `store.Open` adds these indexes to
existing databases through the normal migration. No conversation fields or
stored event identities change. `internal/store/phone_reads_test.go` regresses
index recreation on reopen and actual query plans; previews project only the
fields they consume and paginate before decoding history.

One process owns the file — this is a desktop app — which is why sequence numbers
come from an in-memory counter per conversation, seeded from the table on first
use, instead of a `MAX(seq)` query per row. Events arrive once per streamed token;
a query each would be absurd.

```mermaid
erDiagram
  PROJECT ||--o{ THREAD : groups
  PROJECT ||--o{ SCHEDULE : pins
  THREAD ||--o{ TURN : has
  THREAD ||--o{ MESSAGE : has
  THREAD ||--o{ EVENT : has
  THREAD ||--o{ THREAD_WAKE_DECISION : classifies
  THREAD ||--o{ ATTACHMENT : has
  THREAD ||--o{ FOLLOWUP : queues
  THREAD ||--o{ SCHEDULE : originates
  THREAD ||--o{ SCHEDULE : wakes
  THREAD ||--o{ SCHEDULERUN : ran
  THREAD ||--o| SEARCH_DOC : indexed
  THREAD ||--o{ SEARCH_CHUNK : embedded
  TURN ||--o{ EVENT : produced
  TURN ||--o{ MESSAGE : produced
  TURN ||--o{ LLMCALL : made
  THREAD ||--o{ PENDING_SCHEDULE_ANSWER : owns
  THREAD ||--o| SIDE_CHAT : keeps
  TURN ||--o{ PENDING_SCHEDULE_ANSWER : verifies
  SCHEDULE ||--o{ SCHEDULERUN : fires
```

## Paired host update receipts

The engine writes each operation ID, version, stage, byte counts and optional
phone-safe error to a private JSON file under `host-updates/`. Intermediate
download counts are in memory until the next durable stage. A Mac replacement
adds `mac_restart` with the target executable's version, device, inode and the
time of the swap. A Windows replacement adds `windows_restart` with the
installation path, previous and target versions, volume serial numbers, file
indices and swap time. Windows restricts new receipts to the current user
before writing them. The two optional records are mutually exclusive and stay
on disk. Linux supervisor receipts remain readable without either. A launch
acknowledgement leaves the operation unfinished until the matching ready
engine commits completion.

## Read-only history SQL

`query_history` reads retained originals without a maintained summary table.
Its query connection does not migrate or write the source database. Call it
with `{}` to obtain current `schema: [{name, columns: [{name, type}]}]`,
canonical `field_semantics`, and
`context: {project_id, project_name, thread_id}`. Then pass one unqualified
SQLite SELECT/WITH in `sql`, with optional positional scalar `params`.
Success returns `ok`, ordered `columns`, complete object `rows` keyed by SQL
output labels, returned `row_count`, `truncated` and optional `reason`, plus
context. Errors return `ok:false` and `error:{code,message}` for correction.
The final JSON envelope is budgeted. Oversized rows are omitted whole, never
silently shortened; explicit substring paging is a caller-selected projection,
not a complete source. BLOB values retain JSON's base64 encoding.

A project conversation binds every available raw table to its actual project
before executing model SQL. `projects.id = threads.project_id`, then
`threads.id = messages/turns/events/attachments/llm_calls.thread_id`. A schedule
with a destination thread follows that thread; one without a destination uses
its own `project_id`. A run with its own thread follows that thread, otherwise
it inherits the job's destination. Origin/creation references do not confer
visibility. Predicates cannot escape this binding; missing bound projects fail.
Standalone conversations retain the global history view. For each bound
reader the same snapshot must contain its conversation with the original
project membership, including the empty standalone membership. Missing or
view-backed ownership tables invalidate the binding even for schema discovery.
Invalid UTF-8 in a query label or TEXT value refuses the result before JSON
encoding can substitute replacement characters. BLOBs retain byte fidelity.

The owner and the exact persisted fields of a history read start, explicit
report choice or Registry edge are checked before its write commits. A
failed check rolls back the encompassing admission or edit. Cancellation
after commit preserves a start receipt even when SQL never begins.

`messages` is the attributed transcript; `events` is the overlapping UI/runtime
timeline with worker/tool observations. `turns.status` is a recorded outcome,
not proof of every assistant assertion. `source=runtime` is not human input.
Retained compact/session-summary metadata is derived content, not independent
corroboration; report sources still resolve original message/event records.
Schema semantics distinguish table-wide `messages.id`, per-thread
`messages.seq`, the separate per-thread `events.seq`, and `events.message_id`
for a model output stream. They are not interchangeable. SQL aliases remain
caller labels, not base-table provenance or approval. SQLite's outer projection
disambiguates labels; unexpected duplicate metadata is refused without loss.
Archived threads remain readable; deleted/rewound rows do not reappear.

TEMP views exclude private restart checkpoints and mask non-history tables and
views, including admission payloads and unsent drafts. Reads use native
read-only, WAL-aware snapshots, never immutable mode or an incomplete copy of
the main file. The binding protects this SQL connection; it does not restrict
full-access filesystem or exec tools. See `C-036` in [CONTRACTS.md](CONTRACTS.md).

### Source-bound reports

The explicit turn input `history_report:true` is stored as an owned
`history_report_requested` event before model execution. A trusted manager or
worker read records `history_read_started` before SQL executes; its original
turn owner is supplied by the host, not arguments. This is a read-attempt
marker, not a successful query result or completion receipt, and it never by
itself selects the report protocol; only `history_report_requested` (directly
or through inherited Registry lineage) does.

`history_registry_inherited` reuses `events.source_turn_id` to record a
host-observed Registry/worker-state transfer within one conversation. The source
turn must precede its successor, and repeated identical edges are idempotent;
conflicting parents are refused. Indexed recursive lookup follows these edges
for read/request state. The worker retains its original turn owner, and a fresh
unrelated Registry does not inherit merely because an older turn read history.
Multiple restored worker owners are accepted only when the existing single-parent
lineage proves they belong to the same inherited Registry; an unrelated latest
turn is not an ownership fallback.
The edge is saved before runtime claim or restored worker installation; failure
cannot silently switch to an untracked owner. Edit/resend reads the old explicit
request marker before deletion and saves it on the replacement turn.

The model report is versioned JSON with only `version`, `language`, `sources`,
`proposals`, and `questions`. Each source binds a unique local key to
`{kind: message|event, thread_id, seq}`. Proposals carry plain-text title,
priority, disposition (`include|exclude|candidate`), proposal and local source
keys. There is no model-provided fact summary, quote, author, approval/status
or locator field. Empty source arrays are permitted for explicitly ungrounded
new suggestions.

The Store resolves those references to complete `HistorySource` records:
canonical reference, table row ID, thread title/project, actual role/source,
agent, full text, event kind/error, date and image references. Events have no
message-source column; their recorded role and event/agent identity are kept
separate from message authorship. The host displays full source bodies and
fixed suggestion groups, escapes model text, and states only the cited date
range/record count. Images are references, not a claim of image interpretation.
The final rendered output is rejected if it cannot fit without truncating a
source. Citation identity and fidelity do not prove semantic entailment,
current implementation or approval.

The existing private `pending_schedule_answers.payload` adds an optional typed
`history_report` containing request, `HistoryEvidence{project_id,sources}` and
rendered text; no curated summary is written. Pending recovery revalidates
canonical originals; the publication transaction compares recipient project
membership, full source identity/metadata/text/images and errors before
committing the public answer and accepted receipt. Missing, changed or moved
sources reject stale publication. Accepted reports keep their frozen rendered
bytes and original publication identity. Private payloads remain unavailable
to history SQL, SSE and ordinary replay.

## Conversation export projection (`F-423` / `C-066`)

Export adds no local table. A read transaction fetches the saved thread title
and ordered eligible events joined to turns owned by that thread. It reads no
attachment bodies, tool receipts, model prompts or worker history. Edits and
retractions are resolved before assigning preview positions. Repeated
checkpoints with the same turn and manager message ID occupy one position.
Identical prose with distinct IDs stays distinct. A terminal answer is a
fallback for old turns with no saved manager answer.

The revision hashes the thread ID and complete projected document. The
selection, account binding and newly returned URL are transient. The gateway
stores a separately encrypted snapshot under its own account-scoped grant.
A local rewind, thread deletion or backup restore does not change that grant.

## Saved side chat (`F-147` / `C-042`)

`side_chats` stores one row per conversation: `thread_id` (primary key), JSON
`exchanges` of `{question, answer}` pairs, and `updated_at`. Only a successful
side-chat answer is appended. The table is independent of the main transcript.
Closing the panel, switching conversations or reloading does not delete the
row. Thread or project deletion removes it with the conversation. A late
append after that deletion is refused, including a write that started while
the conversation still existed. Backup archives written before this table
omit it and still restore.

## Durable composer snapshots (`F-145` / `C-033`)

`composer_drafts` stores one current snapshot per `draft_key` (primary key):
`revision`, `text`, JSON `quotes` and `files`, nullable JSON `selection`, `state`,
and `updated_at`. Only new drafts use `selection` for the optional
`provider_id`, `model` and `reasoning_effort`. Older rows default to NULL.
The setting shares the draft revision and clears with the acknowledged draft.
Saved conversations keep their own model fields on the thread.
`composer_draft_blobs` stores original binary `data`, with composite primary key
`(draft_key, file_id)`. File metadata retains its name, MIME, kind, byte count and
modification time. Browser object URLs and temporary upload paths are not stored.

A save compares the caller's revision inside the write transaction, verifies that
the owning thread/project still exists, inserts new immutable blobs, replaces
the manifest and removes unreferenced blobs. Any failure rolls back the whole
snapshot. Text-only edits reference existing bytes. Explicit clear and accepted
send use a new empty revision rather than deleting the row, so delayed writes
cannot resurrect a sent draft. Thread/project deletion removes its snapshots
and blobs in the same transaction as the owner. `new:home` is independent.

Snapshots are separate from sent `messages`, `attachments` and queued `followups`.
An unresolved `sending` state does not attest whether an HTTP request reached
the engine; reloading exposes it as uncertain and never automatically resends.
The first-send transition may temporarily retain identical source and target
snapshots until acknowledgment. That duplication protects against interruption
between creating a conversation and selecting it in the native window.

Implementation: `internal/store/composer_draft.go`; persistence, concurrent-page,
tombstone and rollback tests: `internal/store/composer_draft_test.go`.

## `projects` — a directory, an instruction and a memory

A project is the thing several conversations have in common. Its memory is not
in this database: notes and skills are files, so a person can read and fix them
(see [on disk](#on-disk)).

| column | type | notes |
|---|---|---|
| `id` | text, PK | `pj_` + 8 random bytes hex. **Also a directory name**, so it stays free of separators |
| `name` | text | what the sidebar shows |
| `system_prompt` | text | global description added to the manager's prompt on each project turn. Only editor saves change it. |
| `instruction_revision` | integer | increases with each actual text change, starting at zero |
| `instruction_proposal` | nullable JSON text | one pending, project-bound draft with a random ID, source turn, timestamp and proposed text |
| `workdir` | text | the directory the user chose; empty means zwai manages one |
| `memory_enabled` | bool | whether this project remembers anything. `memory.enabled` in the config can override it off, never on |
| `sort_rank` | int | sidebar drag order. `0` means never dragged: those rows interleave by `updated_at` with ranked rows |
| `created_at`, `updated_at` | time | gorm-managed. `updated_at` is also bumped when a conversation in the project is used, so the default project list is last used, not created |

`instruction_versions` stores the exact previous text under the composite key
`(project_id, revision)` with `archived_at` and `replaced_by` (edit, approve,
restore). The project instruction trigger checks the previous text's archive
and a single revision step. Rollback writes a new revision. Project deletion
removes the history. Project and full backups include the instruction history
and pending draft, which can contain private text. Existing instructions are
revision zero on upgrade. Older transcript content is never auto-promoted.

Projects written before the Nuwa mode was removed may still carry its `nuwa_*` columns. The application neither reads nor writes them. See [Legacy tables and columns](#legacy-tables-and-columns).

## `project_distillations` — latest manual project review receipt (`C-054`)

`project_id` is the primary key. The row stores one run ID, state and JSON
receipt. Receipt data covers the scope, Trace anchor and actual saved changes.
Each admission replaces the previous receipt. Completion compares the same
run ID and running state. The running owner lives in the engine. A saved
running row without that owner indicates possible interruption. Deleting a
project removes the row. Full database backups include the receipt unless a conversation in that project
is omitted. Portable project bundles carry notes and Skills.
Their restore resets the latest receipt for the replaced project.

## The work graph (`graph_*`)

Tasks and projects are independent graph owners. `owner_id` holds the
task or project ID. Turns use their task ID, and an explicit task-to-project
merge writes a separate snapshot to the project's graph. Five tables hold the
graphs. The behavior (merge, identity keys, statuses,
evidence, limits) is in [Work graph](GRAPH.md); this is the schema. Models:
`internal/store/graph_models.go`; writes: `internal/store/graph_write.go`,
`graph_todo.go`, `graph_merge.go`; reads: `graph_read.go`, `graph_digest.go`.
`graph_curation.go` and `graph_aliases.go` resolve legacy search, directory,
prose and duplicate IP entries at read time using the recorded provenance.
The curation keeps the original rows and does not need a schema migration.

Every row except `graph_subject_keys` records the conversation (`thread_id`),
turn (`turn_id`), agent (`agent_id`) and worker generation that wrote it.
Identity and origin stay fixed. Subjects and to-dos also carry
`updated_thread_id`, `updated_turn_id`, `updated_by`, `updated_generation` for
the last writer.

### `graph_subjects`

| column | type | notes |
|---|---|---|
| `id` | text, PK | `sj_` + random hex |
| `owner_id` | text, not null | project or conversation. Index `idx_graph_subject_owner` (`owner_id`, `updated_at`) |
| `kind` | text, not null | a catalog kind (`frontend/src/graph/kinds.json`), up to 32 characters |
| `name` | text | display name derived from the kind's `display` attributes |
| `attrs` | JSON object | the subject's attributes. A kind's `secret` attributes are stored here but returned only to the model's by-id read; backups can strip them |
| `status` | text, not null | `lead`, `confirmed` or `retracted` |
| `evidence` | JSON array | event references (`thread_id`, `turn_id`, `seq`) or `http(s)` URLs; `confirmed` requires it |
| `found_by_todo` | text, indexed | the to-do whose settlement first brought the subject in |
| `version` | int64, not null | starts at 1; changing an attribute or status needs the current value |
| `hidden_by_correction_undo` | bool | an unchanged subject created by an undone manual correction is hidden while it has no active relationship or to-do |
| `thread_id`, `turn_id`, `agent_id`, `generation` | | original author; never change |
| `updated_*` | | last writer, see above |
| `created_at`, `updated_at` | time | |

`credentials` on the Go struct is computed on read from the catalog and never
stored.

### `graph_subject_keys`

One row per identity key of a subject (`id` is an integer, PK). Unique index
`idx_graph_key_identity` on (`owner_id`, `kind`, `key_name`, `value`) is what
turns two writes about the same thing into one subject: `value` is the
normalizer's output (up to 2200 bytes). `subject_id` points at the subject and
is indexed. A key's value never changes; a different value is a different
subject.

### `graph_links`

| column | type | notes |
|---|---|---|
| `id` | text, PK | `lk_` + random hex |
| `owner_id`, `from_id`, `to_id`, `rel` | text, not null | unique index `idx_graph_link_identity` over all four, so repeating a link merges. `to_id` is also indexed. `rel` is at most 64 characters |
| `attrs` | JSON object | optional, at most 16 entries of 2048 bytes |
| `evidence` | JSON array | as for subjects |
| `found_by_todo` | text, indexed | |
| `version`, `status` | int64, text | stable link ID with `current` or `superseded` status |
| `history` | JSON array | earlier version, status, attributes, evidence and manual-correction metadata saved atomically with a correction |
| `human_recorded`, `human_through_seq` | bool, int64 | manual correction and the highest conversation sequence existing at that edit; an automatic write needs newer evidence to change it |
| `thread_id`, `turn_id`, `agent_id`, `generation`, `created_at` | | original author |

### `graph_todos`

An ordered list; not nodes of the graph.

| column | type | notes |
|---|---|---|
| `id` | text, PK | `td_` + random hex |
| `owner_id` | text, not null | index `idx_graph_todo_owner` (`owner_id`, `position`) |
| `title` | text, not null | at most 300 characters (column 1200 bytes) |
| `about` | text, indexed | optional subject ID the to-do is about |
| `status` | text, not null | `open`, `doing`, `done`, `failed`, `superseded` |
| `result` | text | required for `failed`; at most 4000 characters |
| `evidence` | JSON array | settlement evidence |
| `origin_evidence` | JSON array | evidence of the original proposal |
| `position` | int, not null | priority: dense, zero-based, owned by the list; a write places an item with `before` |
| `version` | int64, not null | |
| `settled_at` | time, nullable | set when the to-do became `done` or `failed` |
| `thread_id`, `turn_id`, `agent_id`, `generation`, `updated_*`, `created_at`, `updated_at` | | as above |

A subject's analysis state (unanalysed, pending, running, settled) is not
stored; the front end derives it from these to-dos.

### `graph_revisions`

One row per committed batch. `revision` counts batches per owner, so a client
asks whether anything changed with one integer. Unique index `idx_graph_revision`
on (`owner_id`, `revision`).

| column | type | notes |
|---|---|---|
| `id` | integer, PK | |
| `owner_id`, `revision` | | see above |
| `request_key` | text, nullable, unique | the trusted tool-call identity, merge receipt keyed by source task, source revision and destination, or manual correction keyed by task and request ID |
| `request_hash` | text | binds the call to its exact body; the same call id with a different body is refused, the same body returns the original receipt |
| `payload` | text | the committed result (frozen receipt) as JSON; manual corrections include affected link versions and digests used to verify undo |
| `thread_id` | text, indexed | the conversation that committed the batch, so omitting it from a backup can drop its batches from a shared graph |
| `created_at` | time | |

### Lifecycle

- **Atomicity.** A batch is one transaction; a refused batch writes nothing and
  advances no revision. A task merge validates current project membership and
  reads the full committed task snapshot in the same transaction as the
  project write.
- **Delete a conversation** removes the graph that conversation owns (rows with
  `owner_id` = its ID). Rows already merged into a project graph stay. Their
  event evidence reads as unavailable when the original event is removed.
- **Delete a project** removes the project's graph and the graphs owned by its
  conversations.
- **Backup.** A full or project backup carries the graph tables. A backup that
  omits conversations checks their batch receipts as well as row ownership and
  last writer. A subject, link or to-do that an omitted conversation touched
  is left out even when a later writer changed it. Merged attributes share the
  row. Dependent keys and links are removed, and receipts referring to omitted
  rows are dropped. A credential-free backup, and every project bundle, strips
  `secret` attributes using the catalog. Every backup also redacts credential
  values copied into graph tool events and transcript rows. Archives written
  before the graph have none of these tables and still restore.
- **Evidence** is validated for identity at write time, never for truth. An
  event that later disappears (a rewind, for example) reads as unavailable.
- **Turn flags.** `turns.work_ledger` and `turns.work_ledger_read_only` are the
  frozen switches (see [`turns`](#turns--one-request-and-everything-done-to-answer-it)).
  `turns.graph_replay` marks a turn that walks completed rounds into the graph
  from stored evidence. `turns.graph_replay_mode` distinguishes local replay,
  basic enrichment and detailed enrichment. Basic enrichment records separate
  subject and relationship receipts for an original source event. Local writes use the source tool-result
  event as the receipt identity. A local clear records its replay-turn identity
  with the new empty revision so recovery can keep already committed batches.

## Legacy tables and columns

The Nuwa mode, the work-record ledger and the project knowledge base were
replaced by the work graph. Their data is not imported or shown, and nothing
creates their tables. Existing databases keep them on disk:

| legacy | what it held |
|---|---|
| tables `nuwa_nodes`, `nuwa_revisions`, `nuwa_verify_slots` | work records, their audit history and the verify/fix allowance |
| tables `project_wiki_builds`, `wiki_source_scans` | the wiki graph build receipt and its scan cache (the triggers on `events` that fed the scan cache are dropped when the database opens) |
| columns `projects.nuwa_*`, `threads.work_revision`, `turns.nuwa_executor_*`, `turns.nuwa_read_only` | mode, model pair and revision counters; unmodeled and never read |
| column `turns.nuwa_enabled` | still read, only to recognise a turn started in Nuwa mode before the upgrade. Such a turn ends with "the Nuwa mode was removed; this turn cannot be continued or retried" instead of resuming as an ordinary turn (`internal/engine/nuwa_removed.go`) |

Rows in the legacy tables are deleted with their conversation or project
(`internal/store/legacy_rows.go`, tolerating a missing table). Backups carry
them when present, and omitting a conversation removes its rows from the
thread-keyed tables. `thread_id` takes precedence over a project scope or a
nonempty project ID when filtering a snapshot. Live project deletion matches
either project ownership or membership in the project's conversation list.
Both paths check for residual legacy rows before publication or commit.

Project knowledge files under `projects/<id>/knowledge/` are no longer read.
They stay in the project directory, so a backup of that directory still carries
them and deleting the project removes them with it.

## `threads` — one conversation

| column | type | notes |
|---|---|---|
| `id` | text, PK | `th_` + 8 random bytes hex. **Also the workspace directory name**, so it must stay free of separators and shell metacharacters. |
| `title` | text | placeholder from the first message, then a generated name from that opening line when the user did not supply one |
| `title_auto` | bool | true while the engine still owns the title. A user rename or a landed generated name clears it so a later namer cannot overwrite the sidebar |
| `project_id` | text, indexed | current project membership for shared context, memory and project browsing. Empty lists the shared skill library (`library/skills/`); only legacy threads use membership to choose their task work directory |
| `task_workspace` | text, default empty | immutable task file root; data-relative for managed directories and absolute for externally selected ones. A nonempty binding separates `work/`, `results/` and `uploads/`; the empty legacy value keeps the old directory and relative file URLs |
| `provider_id` | text | which configured provider this conversation uses. Official presentation does not rewrite a stored own provider |
| `model` | text | the name this conversation sends; empty follows the provider's default so a Settings change applies until someone picks in the composer. While official presentation is on, a stored own name stays here and the turn sends the alias `account` instead |
| `reasoning_effort` | text | this conversation's thinking level (``, `low`, `medium`, `high`); empty means the model's own default. Switchable in the composer, applied from the next turn |
| `web_execution` | text | optional conversation Web-tool location: empty inherits PC global Tools; `auto`, `local`, `cloud` apply from the next turn. Phone changes never edit the PC global setting |
| `goal` | text | standing objective from `/goal`. Empty means none. Injected into later turns until changed or cleared |
| `goal_complete` | bool | true after successful `complete_goal`. Completion fields and the `goal_complete` event commit atomically. Ordinary manager completion links `progress_seq` to a ready `goal_progress` event in the same turn. These snapshots carry `goal_seq`, conditions, observed evidence, the next step and derived `ready` and `advanced` flags. A rewind removes snapshots with their owning turns. A scheduled tool call whose own manager-created thread wake remains active returns `goal_schedule_conflict` without changing either. The text and completion state stay stored while PC/phone hide the completed goal strip; auto-continue stops and history remains. `reopen_goal`, `goal_resume: true`, or the `resume_goal` RPC clears completion, resets `goal_auto_turns`, and pursuit continues |
| `goal_blocked` | bool | true after `block_goal`, or after a pursuing turn has a non-recoverable failure outside the isolated scheduled-check boundary. Ordinary scheduled model/evidence failures do not set this field. Auto-continue stops until an explicit human resume; ordinary sends answer only that message and retain the pause |
| `goal_block_reason` | text | optional one-line reason from `block_goal`, or the public turn error when a pursuing turn dies before the manager can call it |
| `goal_started_at` | time | when the current objective was set (not edited). Nil when there is no goal |
| `goal_revision_seq` | int | sequence of the last committed goal change, including edits and clears. Defaults to zero on existing threads. The thread retains this version across timeline rewinds, so a removed edit cannot revive evidence for an earlier objective |
| `goal_verification_seq` | int | the thread event sequence of the current explicitly verified goal. Every Set and Edit commits the mode with the goal and its timeline event. Ordinary and legacy goals use zero. Completion requires a later tool call in the active turn and cites its result in `goal_complete` |
| `goal_auto_turns` | int | consecutive runtime-started turns that kept pursuing an open goal. A human message resets it only while the goal is pursuing and not paused. Paused human sends retain it; explicit **Start** / resume or a valid `reopen_goal` resets it |
| `goal_pause_reason` | text | optional diagnostic for the current cap or idle hold. A new goal, completion, block or explicit resume clears it. The event holds attempt counts and failure class. Empty or absent values use the legacy label |
| `goal_capped` | bool | true after `goal_auto_turns` hit `swarm.goal_max_auto_turns`, after repeated model or schedule verification failures, on unavailable recovery evidence, or after the human interrupts a pursuing turn. Only an explicit goal resume clears this pause and resets its budget; ordinary sends retain both |
| `goal_idle` | bool | true after an empty successful continuation without pending workers or three identical checks with no measured progress. Auto-continue stops until an explicit goal resume; ordinary sends retain the hold |
| `plan_mode` | bool | true while `/plan` is open. Write/edit/exec and similar are unmounted; `ask_user` and `propose_plan` stay |
| `plan_markdown` | text | current plan body. The file `$ZWAI_HOME/plans/<thread_id>/PLAN.md` is the on-disk copy; this column is what GET returns |
| `compact_summary` | text | briefing that replaces earlier replay in the next turn's prompt. Empty means no fold yet. Uses accepted `session_memory` with public Gateway answers refreshed from receipts. A transcript dump is not stored, and a previously stored dump is omitted from the next manager prompt |
| `compact_through_seq` | int64 | last **message** seq included in that briefing. Replay skips `seq <=` this when a summary is set |
| `session_memory` | text | rolling briefing of this conversation, updated from the event log at token/tool breakpoints (newest events that fit a rune cap). The scan includes local tool results and citable cloud `builtin_tool` bodies: completed Gateway/Responses hosted results reuse the work-graph citation rule, and each completed Gateway agent answer joins its public `agent_output.v2` fragments in increasing `event_index` order. A whole quote or Trace locator is retained separately from model prose. Status-only completions and agent reasoning stay out. Compact refreshes the quotations. Successful-turn review may read the prose, while failed-turn requirements-only review excludes it. Empty until the first accepted refresh. Post-turn refresh is background work and does not block the next follow-up |
| `session_memory_through_seq` | int64 | event boundary of the last accepted briefing. A rewind that deletes that event clears the briefing and its cursors |
| `session_memory_attempt_seq` | int64, default 0 | captured event boundary of the last model attempt. A rewind that deletes this event clears the attempt cursor. Earlier databases start from the accepted briefing boundary |
| `session_memory_tokens` | int | estimated transcript tokens at the last refresh attempt. Later attempts add the estimate for newly appended transcript events. Recovery snapshots and trace payloads stay outside this count |
| `completed_seq` | int64, default 0 | latest eligible primary terminal event; quiet, cancelled and worker terminals do not add completion attention |
| `read_completed_seq` | int64, default 0 | observed completion acknowledged by a visible client; never advances beyond the supplied event |
| `terminal_seq_high_water` | int64, default 0 | persisted primary-terminal identity floor; retained across rewind so restart cannot reuse an old ACK's event number |
| `task_message_through_seq` (not null, default 0 for existing conversations) | int64 | Default inbox cursor. Page selection and verified advancement commit together. Rereads never regress it. Rewind clamps it to retained history. |
| `archived` | bool | hidden from the sidebar's default list |
| `pinned` | bool | tracked in the sidebar Pinned section |
| `pinned_at` | time | when it was pinned; nil when it is not. Newest pin sits at the top |
| `sort_rank` | int | drag order inside Recents or one project. `0` means never dragged: those rows interleave by `last_active_at` with ranked rows |
| `created_at` | time | |
| `updated_at` | time | gorm-managed |
| `last_active_at` | time, indexed | bumped when a turn starts and when it ends. Unranked rows in a group sort by this |

## `messages` — the transcript the model sees

Replay attaches the stored conversation and message sequence to each input
occurrence, including repaired manager answers. This private position can
survive a checkpoint. Compaction advances `compact_through_seq` only through
identified occurrences in the folded prefix. Identical text in the retained
tail keeps its own position. Saving the new turn skips retained replay rows.
Unmarked live messages and older checkpoints cannot advance the position by
text matching.

The conversation as the **model** reads it, replayed into the next turn. Tool
calls and tool results are kept verbatim rather than summarized, because a model
that sees a truncated tool result will re-run the tool.

| column | notes |
|---|---|
| `id` | auto increment |
| `thread_id`, `turn_id` | which conversation and which turn produced it |
| `seq` | per-conversation, increasing, `(thread_id, seq)` indexed; the read order. Refused or rolled-back admission may leave unused numbers |
| `role` | `user`, `assistant`, `tool`, `system` |
| `agent_id` | `manager` or a sub-agent id |
| `content` | the text |
| `source` | input provenance: `human`, `runtime`, `schedule`, or `plan`; empty on legacy rows and roles without input provenance. Runtime corrections stay in same-turn execution/diagnostics but are excluded from future replay and compact inputs |
| `reasoning` | the model's thinking, when the endpoint returns it separately |
| `tool_calls` | JSON array, exactly as received |
| `tool_call_id` | set on a tool result, matching the call |
| `images` | JSON array of `{id,name,mime}` for pasted vision input. The pixels live under `$ZWAI_HOME/inputs/<thread_id>/<id>`, not in this row |
| `event_seq` | timeline seq of the `steer` that minted this `[steer]` user row. Retract (`DELETE …/steers/:seq`) deletes by this column so two identical captions do not collide. Empty on every other role |

Legacy unmarked user rows equal to known runtime cue constants (including the exact worker-ID suffix) are excluded unless a matching durable human `user_message` / `steer`, or a nonautomatic turn input, proves human origin. Initial-input proof binds only the first user row of its turn, not later runtime duplicates with the same text. A marked human quotation is always preserved. This is read-time compatibility; historical rows and Trace are not deleted. The in-flight ADK message carries the same provenance in `Extra["zwai_message_source"]`. Goal continuation events are omitted from session briefing extraction; genuine human quotes remain input.

Replay into a later turn is **reduced** to user and assistant messages: the full
tool trace is here for troubleshooting, but feeding all of it back would blow up
the context on a long conversation. Manager answers are written here **as each
`agent_message` lands**, not only when the turn ends — otherwise a force-quit
leaves the UI with a conversation the next model call cannot see. Replay also
folds manager `agent_message` events that never got a row (older crashes) and
writes them into this table so the next force-quit does not depend on the
event scan. An answer already stored for that turn — including below
`compact_through_seq` — is not rewritten; that would mint a new seq and
undo `/compact`.
A complete manager tool-round commentary is admitted before its associated
tool call when the chronological prose prefix has no scheduling-success claim.
Its public event and replay row
are committed together using the original output identity. Prose with a claim
or an unknown classification stays private until the final check, including
when a worker forks the conversation in the same round. Admission rechecks the matched schedules and the running turn in one
transaction, then writes its `agent_message` events and assistant replay rows
together before broadcasting. A cancelled/retargeted schedule or ended turn
cannot admit a late success answer. `schedule_report` findings pass the same
fact check; admitting a report does not create an assistant replay message.
Unadmitted prose is excluded from compaction inputs. The interpretation call
is attributed to `schedule-answer-policy`; a bounded correction uses the
existing `model_retry` event with `reason: "schedule_claim_unverified"`.
Classifier service failures instead use the private candidate and backoff
state below; they do not consume that correction (`C-009`, `C-012`).


普通回合的 worker 收取状态也不新增表或列。生命周期工具的成功回执在既有
`tool_result.text` 中保存精确 `agent_id` 与 worker 执行 `generation`；manager
的配对 `wait_agents` 终态条目及成功 `close_agent` 决定该 generation 已收取或
明确放弃，wait 超时、unknown、孤立／异 caller／旧 generation 回执不结清。
提前完成的主管候选正文同样不能进入保存回答、压缩输入或后续模型输入。
原 turn 的 manager `model_retry` 事件保存
`{attempt:1,cap:1,reason:"workers_uncollected",worker_ids:[...]}`；消费一次纠正后
再提前结束，保留 running turn 和原 worker，写入 `max_iterations` 的
`reason:workers_uncollected`、`wait_id`、`workers` generation 集合与
`automatic_resume`。仅全为已知运行代、且本 turn 未消费自动唤醒时，等全部真实
终态后先写 `workers_collection_resumed` 再继续收取，每 turn 至多一次；该回执
不证明结果已收取、不重置纠正额度。身份变化或不可验证时保留人工等待。
最后一轮自动目标续跑对已知运行代的重复等待不写这些收取事件。恢复时结清同一运行代上已经打开的人工暂停，只追加 plain `max_iterations_continued`，不写配对的 `model_retry` 或 `workers_collection_resumed`，因此不续发普通自动唤醒。
重启 checkpoint 的 `pause:worker_collection` 保留原等待；恢复查询保留暂停与
自动唤醒回执，不能因进程更换重复授予。 人工拒绝在 ACK 前写入
`workers_collection_declined` 的精确等待身份；自动唤醒回执写入后先撤回内存等待入口，再释放 runtime 锁，此后的拒绝不再追加第二条回执。Stop 的持久意图优先于自动许可，
checkpoint 之后的新继续／唤醒／拒绝回执优先于旧暂停快照。 typed Continue 的
plain `max_iterations_continued` 与已消费的 `model_retry` 在同一非终态事件事务
提交后才 ACK、广播；第二条写失败不得留下只有续额的半个决定。live 与 cold
恢复使用相同已消费额度，不在下一模型请求前另留消费窗口。
`max_iterations_continued` 是授予一次新尝试的人类继续依据；重启读取相同事件
恢复额度，读写失败不得重置额度或授予新的请求（`C-019`、`C-027`）。
`/compact` is a second, optional fold: older
of those replay messages become a briefing on the thread (`compact_summary`),
based on `session_memory` when that briefing exists. The engine refreshes the
public Gateway quotations independently of the generated text. Original
events stay, so the transcript the human sees does not change. The same
columns are written mid-turn when a manager call would exceed
the compact trigger (after older replayable tool results are cleared). Compacted
answers are not unfolded from the event log, even when later messages of
the same turn are still live. Worker identity is **not** in this table: it
lives on `spawned` / `finished` events and their paired lifecycle tool receipts.
After a fold, a System runtime-worker roster supplies their IDs and current
states; historical workers are not fabricated assistant `spawn_agent` calls or
new creation receipts. The in-flight ReAct tail stays in ADK state; that is
not roster data.

Model generation lifecycle uses existing `events` rows, without another table.
`generation_started`, `generation_completed`, `generation_interrupted` and
`generation_recovered` retain `agent_id`, `message_id` and the original
`turn_id`. Interruption/recovery payloads retain `{reason,detail,recovery}`;
recovery updates are additional events, preserving the historical cause.
These are generation facts, not worker `finished` receipts or completion
attention. Legacy rows need no output-ID or cause migration.

### Worker model recovery overrides

`turns.worker_model_recovery` is an optional JSON map from original provider ID to
an explicitly chosen, concrete `ModelBinding` (provider/model/reasoning; no keys or
endpoints). Original turn provider/model columns remain historical facts. One
human recovery transaction updates every affected source turn only while it still
belongs to the same conversation/project. Repeated repairs flatten aliases, so
old events and newer checkpoints select the same model at actual Restore/Resume
after reopening storage. Completed results keep their original historical binding. Deleting or
rewinding the source turn removes its override with it. Ordinary model switching
never writes this field. See `C-037` and `internal/store/worker_model_recovery.go`.

## `pending_schedule_answers` — private admission and recovery state

A scheduled preamble identified by the tool-free policy follows ordinary
private rejection. No answer is added to `messages`. The terminal error
carries the reason `scheduled_preamble_only` and, when applicable, the
consecutive count or pause outcome. Raw policy output is never a receipt.

| column | type | notes |
|---|---|---|
| `id` | text, PK | immutable candidate identity; report candidates bind the original turn and actual tool-call ID |
| `thread_id`, `turn_id` | text, separately indexed | owning conversation and running turn |
| `ordinal` | int64, unique with `turn_id` | assigned as that turn's `MAX(ordinal)+1` inside the save transaction. Determines insertion/recovery order; caller values, clock rollback and equal timestamps cannot change it |
| `kind` | text | `answer` or `report` |
| `payload` | text | latest answer's private versioned JSON while the turn is running; contains original answer ID, candidate text/events, Final/Transcript and max-iteration state. Reports retain their distinct committed-rearm IDs and original tool-call/result receipt. Cleared by the successful terminal transaction |
| `state` | text | `pending`, `deferred`, `accepted` or `rejected`; deferred releases candidate execution on HTTP 403, explicit content filtering or an exhausted verification budget while retaining unpublished bytes. Terminal turns retain lightweight receipts, with pending/deferred changed to rejected |
| `created_at` | time | immutable wall-clock diagnostic; does not decide candidate order |
| `attempts` | int | persisted classifier recovery count, never decreased by a stale retry write |
| `classification_failures` | int | consecutive `classification_unavailable` request failures; invalid output resets it. Saved atomically with the other count, retry time and deferred decision; local storage/configuration failures do not consume it |
| `classification_invalids` | int | consecutive `classification_invalid` responses; a request failure resets it. Defaults to zero for existing rows; separate from the transport-failure budget |
| `retry_at` | time | next pending-candidate retry time; restart waits out the remaining delay. A deferred candidate is not retried |

A blocked check counts one attempt, resets both consecutive counts and clears
`retry_at` atomically with deferral. The original turn's `model_backoff`
receipt identifies the reason without copying the rejected request. That
receipt is written after the row. If it is missing, a deferred row with a positive
attempt count, zero consecutive counts and no retry timer still identifies
a blocked check, even at the attempt limit. Recovery preserves the refusal
detail in a handoff checkpoint or uses the generic `forbidden` detail.
An ordinary turn with no pending workers ends blocked.

Saving checks the owning thread, running turn and durable Stop receipt in the
same transaction. Reusing an ID cannot replace its owner, kind or payload and
does not reset its ordinal, decision or retry state. Reads include every state
ordered by the private ordinal, separate from public event sequence numbers.
An acknowledged duplicate with no new action keeps its own public tool
result pointing to the original call via `duplicate_of`. It creates no
additional report candidate. Recovery limits this lookup to the current
turn's uninterrupted reporting sequence at the end of the manager input.
Older engines can leave multiple original rows for the same repeated
submission. Recovery keeps each row and its original tool result. A
verified group commits every member's decision with one public event.
Already published history is unchanged. No schema migration is required.

Saving a new `answer` retains only its full transcript. Prior pending answers
become rejected lightweight receipts; prior deferred answers retain their text,
events and final while only the growing transcript is removed. Report payloads
and other turns remain unchanged. Insertion and this cleanup share
one transaction, so failure preserves the previously recoverable transcript.
This bounds retained full transcripts during a long turn instead of storing
every growing prefix; deferred private prose remains until terminal cleanup.
Private payloads are not events, Trace, SSE, search/replay messages or compaction inputs. Failed persistence
cannot be treated as a recoverable durable wait.

Admission checks current scheduling evidence and ownership again, then commits
public events, assistant replay messages and `accepted` in one transaction.
An empty public answer still commits its candidate decision. Repeating an
accepted ID returns `ErrScheduleAnswerAlreadyAdmitted` without another write
or broadcast; a batch mixing accepted and pending IDs is refused.
`FinishTurn` writes the terminal turn fields and clears every candidate payload
of that turn in the same transaction. Pending and deferred decisions become
rejected; accepted/rejected identity, creation time and retry diagnostics remain. A
failed terminal or cleanup write rolls back both changes and retains complete
payloads for recovery. This avoids retaining another full transcript for every
finished candidate; other turns' private data is untouched. Thread and
project deletion remove all candidate states transactionally. Rewind removes
the candidates of every deleted turn, including private payloads created
before the cut event in that same turn; late writes cannot recreate a deleted
owner. This table is independent of planned engine-handoff checkpoints. Three
consecutive unavailable request failures, three consecutive invalid responses,
or six total attempts atomically move a pending candidate to deferred; ordinary retry
writes cannot revive it. `SetScheduleAnswerRecovery` and
`RestoreScheduleAnswerRecovery` save both nonnegative consecutive counts, each
no greater than `attempts`, together with retry time and the deferred decision.
Recovery does not use a deferred candidate's older transcript in place of a
newer checkpoint. Legacy budgets derive both counters only from a contiguous
same-kind suffix of candidate-bound classification receipts ending at `attempts`.
Gaps and origin waits cannot establish more failures; old unavailable receipts
without `detail` keep their existing meaning. The recovered counts/deferral
commit before further classification; an already exhausted budget causes no
new model request.
For reports, the schedule action commits before the separate private save.
An existing original-call receipt prevents repeating that action during
classification recovery. If the process dies before the private save, this
table cannot prove the action's outcome; recovery must verify current state.
The thread-level recovery read selects only nonempty report payloads, including
rejected decisions needed to identify original calls. It excludes full answer
transcripts and terminal receipts whose payload has already been cleared.

Implementation and transaction regressions: `internal/store/schedule_answer_pending.go`,
`internal/store/schedule_answer.go`, `internal/store/schedule_answer_pending_test.go`,
`internal/store/schedule_answer_deferred_test.go`.
Engine payload and recovery: `internal/engine/schedule_answer_pending.go`,
`internal/engine/schedule_answer_restore.go`.

## `turns` — one request and everything done to answer it

The `id` is the handle the whole troubleshooting story hangs off: the UI shows it,
`zwai trace <id>` replays it, `GET /api/trace/:turn` returns it.

`ReadTurnTrace` reads the turn and its related records in one transaction.
Both the conversation and turn must match. The CLI and JSON encoder filter
graph credentials from diagnostic copies. This operation does not update
stored events or the inputs used by recovery.

| column | notes |
|---|---|
| `id` | `tn_` + hex |
| `thread_id` | |
| `project_id` | project/workspace owner captured at turn creation for tagged worker restoration. An explicit empty string records a standalone conversation |
| `seq` | per-conversation turn number |
| `status` | `running`, `done`, `error`, `cancelled` |
| `user_text` | what was asked. On `goal_continue` / `schedule_continue` this is the protocol prompt the model saw, not a human send |
| `final` | the manager's final answer |
| `error` | why it failed, when it did |
| `image_command` | whether this is a direct `/image` turn. Legacy rows default to false. Recovery uses its durable image events to settle the turn |
| `ocr_command` | dedicated `/ocr` turn, false for older turns. The user event owns display image references. The replay message contains text only. Only `ocr_page` events with no error are reusable. Assistant messages with source `ocr_text` hold the complete transcript before processing. Source `ocr_result` holds the optional answer. Retry checks both sources within the same thread and turn. |
| `provider_id`, `model` | what actually ran, not what is configured now — settings change. An official-source turn stores the alias `account` here even when the conversation row still names an own provider |
| `reasoning_effort` | the thinking level this turn ran with, so a trace shows what produced the answer |
| `web_execution` | captured Web-tool preference at turn start; restoration and parked workers use it before later conversation/global settings. Old rows remain empty and use the current inherited policy |
| `plan_mode_at_start` | internal nullable flag recording whether the admitted turn started in planning. Implement starts in execution mode. Used by failure retry and worker recovery. A NULL from an older version uses the first plan transition associated with the turn, then the current mode if no transition is recorded |
| `nuwa_enabled` | legacy: set only by turns the removed Nuwa mode started. Nothing writes it now; recovery reads it to end such a turn with "the Nuwa mode was removed" instead of resuming it |
| `work_ledger`, `work_ledger_read_only` | whether this turn had the graph tools (`swarm.graph` on when it started) and whether planning or disabled automatic recording limited them to reading, frozen for recovery. The columns keep the names they had when the same flags froze the removed work tools; the Go fields are `GraphTools` / `GraphReadOnly` and the JSON is `graph_tools` / `graph_read_only`. An interrupted turn with the flag recovers with the graph tools |
| `graph_local_pending` | new writable turns start with this internal flag. A successful durable completion makes its paired local tool receipts eligible. The automatic pass clears the flag after processing, and a graph clear retires pending work for that task. Older rows default to false |
| `graph_replay` | this turn records findings from the conversation's completed rounds |
| `graph_replay_mode` | `local` uses persisted tool results, `semantic_basic` writes subjects and then relationships, and `semantic` runs detailed enrichment |
| `graph_clear` | explicitly clear the task graph before replay. A local clear's receipt prevents a second clear after restart of the same turn |
| `goal_continue` | true when the runtime started this turn to keep pursuing an open `/goal`. The timeline records `goal_continued`, not `user_message` |
| `schedule_run_id` | set when this turn is a scheduled fire; empty for every other origin. Trace joins the run through it |
| `schedule_result_visible` | durably set for Run now or an in-flight scheduled check viewed in Chat |
| `quiet` | true when a successful scheduled turn is hidden in Chat. The turn and original report remain in Trace |
| `schedule_continue` | true when the engine started this turn because a schedule fired. The timeline records `schedule_fired`, not `user_message` |
| `started_at`, `ended_at`, `duration_ms` | `ended_at` is null while running |

On database open, the ownership migration fills only SQL `NULL` turn owners
from the owning conversation's current project, or with an empty string for
standalone conversations. This includes rows inserted by an older engine that
omitted the column. The write is atomic and runs once per affected row. Existing
non-NULL values are preserved, including explicit empty strings. A move before
the backfill cannot be detected for a turn whose original owner was never
recorded. The migration freezes the membership visible when it runs.

A turn stays `running` until it finishes, errors, or the user stops it. A
  crash, a kill, or quitting the app leaves the row running; the next start
calls `ResumeOrphanedTurns` and continues every leftover on the same turn id
(`resumed` on the timeline), replaying manager answers already stored on
`messages` or still only on the event log, and restarting sub-agents that
had `spawned` without `finished` under the same `agent_id`. An in-flight
`exec` (or any non-wait tool) with no `tool_result` is closed on that
timeline before `resumed` (`err` is `the previous process stopped`) so a
killed process does not leave the call looking live. A dangling
`wait_agents` is closed as a timed-out wait snapshot of those ids, not as a
stopped exec, so the manager can wait again on the live workers. Follow-ups in
`followups` stay queued during restart until that resumed leftover turn completes
or fails. Unread
`[steer]` rows stay on the leftover turn unless they were retracted
(`steer_retracted` plus `DeleteMessageByEventSeq`). An edit before the
manager reads one rewrites that message's `content` and appends
`steer_revised` (`{"seq","text"}`); the original `steer` event stays.
A user **Stop** is
`cancelled` and is not resumed. Two running leftovers on one conversation
keep the later one; a leftover `schedule_continue` that resume cannot
restart (no request, missing provider, gone conversation) or that is
dropped as superseded closes the bound `schedule_runs` row as `error`
so `HasRunningRun` cannot stick. `MarkStaleTurnsCancelled` still exists as a bulk
wipe; startup does not call it.

## `events` — the UI timeline

What the front end renders and replays. One row per durable event, including
cumulative checkpoints of a worker output that outlives a manager turn.
`GET /api/threads/:id/log` reads this table from the newest seq backward so
opening a conversation does not replay the whole log; `?since=` on the event
stream still walks forward.

| column | notes |
|---|---|
| `id` | auto increment |
| `thread_id` | |
| `turn_id` | groups a turn's events for the trace view and the turn footers |
| `completion` | bool, default false, internal only | eligible primary terminal whose event and thread watermark commit atomically; not exposed as a new wire event kind. quiet removes only that turn's eligibility |
| `seq` | per-conversation, assigned upward even after a rewind, `(thread_id, seq)` indexed. The SSE `id`, and what `?since=`/`Last-Event-ID` resume from. Editing a `user_message` deletes that row and everything after it, so this column can have a gap; the next event is still larger than the previous high-water mark |
| `kind` | see the [event table in the API docs](API.md#event-stream) |
| `source_thread_id`, `source_turn_id` | optional runtime-bound origin of a `task_message`; old events omit these columns |
| `agent_id` | `manager` or a sub-agent |
| `role` | for `spawned`, the sub-agent's role |
| `text` | the payload. For `spawned` this is the worker's system prompt (host snapshot plus the task). Older rows stored the role name here; `role` is the reliable role field. For `tool_result` this is the tool's stdout with newlines kept (clipped at 64k runes), not a one-line summary. Graph tool calls and results stored here name a credential attribute and omit its value. For `account_profile` it is JSON with the official name, alias, tool allowlist and guidance length, never the guidance text. For `mcp_catalog` it is the frozen MCP mount decision: mode, percent, window, budget, schema token count and per-server id/mode/error/remotes/skipped, never an endpoint, credential or schema body |
| `graph_write` | bool, default false, internal only. Set on the tool result of an `update_graph` that committed. The unrecorded-result count moves only at this mark; a `read_graph` result, a refused write, and a replay stay work-record traffic and do not count as caught up |
| `tool_call_id` | pairs `tool_call` with `tool_result` (and live `tool_delta`); agents issue several at once and they finish out of order |
| `schedule_quiet` | nullable bool on a successful scheduled terminal. The stored Chat decision travels with live and paged events. Legacy rows omit it |
| `message_id` | optional identity of one streamed model output. Worker checkpoints across manager turns retain it; a new model round or restored stream gets another identity. Legacy rows remain empty. It does not replace event seq or tool-call identity |
| `reasoning_segment` | optional index of one incremental thinking paragraph inside that output. Hosted-tool batches flush the current paragraph and start the next index. Zero is the first paragraph and every legacy row, so older history still merges by `message_id` alone |
| `err` | set on `error` and on a failed `finished` |
| `images` | JSON array of pasted input references on `user_message` / `steer`. A completed `image_generation` event stores the one generated reference with dimensions and uses its image ID as `message_id`. New PC-generated references include the original encoded bytes' hex `sha256`; legacy rows are not backfilled. |
| `created_at` | UTC; the timeline offsets are computed against the turn's `started_at` |

New pasted image IDs contain a random nonce and a SHA-256 binding of the
thread, nonce and original bytes. The ID remains an opaque `img_` handle and
the filename inside the thread's input directory. Old random-only IDs remain
readable with first-frame decoding, without a retroactive checksum. This is
separate from the optional `sha256` field on generated media.

`model_backoff` remains an event-text JSON envelope, with no new event column.
Origin observations contain `{scope:"origin",cooldown_id,attempt,wait_ms}` on
the actual turn/caller. The opaque process-local cooldown ID is shared by all
roles in that service generation and contains no endpoint. `wait_ms` is the
observed remaining delay, or `0` for an active probe with unknown remaining
time; a later failure can extend it. Chat and replay show one timed notice per
conversation/generation and omit zero-delay probe notices; Trace keeps each
caller record. This event grants no retry allowance and is not an LLM request.

Candidate recovery remains text JSON containing
`{scope:"schedule_answer",attempt,wait_ms,code,candidate_id,detail?,last_failure?}`. Codes are
`classification_unavailable`, `classification_invalid`,
`classification_deferred` and `classification_recovered`. Deferral and
successful recovery both use `wait_ms:0`. A recovery receipt identifies the
same candidate as its earlier waits and does not carry candidate prose. Invalid retry `detail`
is one of `missing_message`, `json`, `trailing`, `claim_list`, `claim_meaning`,
`claim_shape`, `unspecified_scope_quote`, `scope_quote`, `schedule_id`,
`quote_not_in_candidate`, `next_run_at`, `scheduled_result` or `decision_response`. Deferred
`detail` identifies either the exhausted budget (`unavailable`, `invalid` or
`attempts`) or the refusal (`security_guard`, `forbidden` or `content_filter`).
`last_failure` carries the final attempt's code and optional allowlisted
invalid detail on deferral. A refusal records `classification_blocked` and
includes `http_status:403` only for an actual HTTP 403. Older recovery records
may lack evidence for that attempt and omit `last_failure`. Candidate attempts are independent
of origin generations. Classifier calls bypass the origin gate and implicit
HTTP reconnect entirely. These events contain identity/decision metadata, never
raw decoder errors, model response text, quotes or the private candidate payload.
Older events may omit `detail` and retain generic diagnostics; events may also
omit scope or cooldown_id, and a candidate_id still identifies legacy recovery.

`workers_retained` is an additive event kind using the existing `events.text`
JSON payload, without a schema migration or new column:

```json
{"reason":"scheduled_check_failed","owner_kind":"thread_wake","owner_id":"sch_example","worker_ids":["worker-1"]}
```

`owner_kind` is `goal` (thread ID) or `thread_wake` (schedule ID). The manager
records the exact still-running worker IDs durably before the scheduled
turn's terminal `error`. The turn/run retain their errors and unread result;
this receipt is neither successful execution evidence nor a spawn. A failed
receipt write cannot grant retention. Restoring a latest failed scheduled turn
requires this explicit receipt, a checkpoint and currently valid task
ownership; Stop/cleanup and checkpoint pauses revoke restoration. Legacy error
rows without a receipt are not rewritten or inferred to own live workers.
See `C-009`, `C-027` and the [event stream](API.md#event-stream).

`spawned`, `finished` and `cleanup` establish worker creation and terminal
state. `workers_retained` records explicit task ownership across a failed
scheduled check, while manager `error` completes the corresponding lifecycle
projection. Auto-compact re-injects the worker IDs and current states into the
next Generate after a fold. Do not treat
`messages` as the source of truth for who is alive. The live-edge log
page (`GET /api/threads/:id/log`) sends those rows as `roster` when they
are no longer in the viewport, so the Agents tab can be rebuilt without
walking the whole tool log. The client applies sidecar rows only to lifecycle state, without inserting
"Started" rows, historical error bubbles or turn dividers into the manager
transcript. Clicking a worker loads
`GET /api/threads/:id/agents/:agent/log` (that `agent_id` only).

**Streaming deltas are deliberately not stored.** `delta`, `reasoning_delta` and
`tool_delta` carry the full text so far, so storing each would store the answer
(or the command output) once per chunk. They are broadcast live with `seq = 0`;
the engine stores the completed block when it settles. `tool_delta` is keyed by
`tool_call_id` so two parallel `exec` calls keep their own snapshots. That is
why a refresh mid-turn shows completed thoughts and the answer so far, without a
hundred rows per paragraph — and why a reconnect never resumes mid-`exec` output.

**Progress pulses are not stored either.** A `progress` event restates what the
`spawned`, `tool_call` and `finished` rows already record, so a trace loses
nothing by their absence — while storing one every few seconds would add
hundreds of rows per turn that no replay needs. They too are broadcast with
`seq = 0`.

**Usage pulses are not stored either.** A `usage` event is the composer meter
restating `llm_calls`. The numbers already live on that table; storing a copy
per call would double it. Broadcast with `seq = 0`. Reload rebuilds the snapshot
from the table. The ring is the last **manager** prompt versus the selected
model's window — counting workers would make the meter jump to a number that is
not this conversation.

**`rewound` is stored.** After an edit-and-resend truncates the tables
(`events`, `messages`, `turns`, `llm_calls`, `followups`), the engine appends
one `rewound` row (`turn_id` empty, agent `manager`, `text` = the first removed
seq) under the same record lock, then broadcasts it. Its seq is above every
removed row, so a reader that lagged or reconnected receives it on catch-up,
and a reopened store seeds its counter above the seqs readers may still hold
as their cursor. A row a later rewind removes goes with it. Folding a history
page treats it as already applied. If that append fails, the marker is still
broadcast with `seq = 0`.

## `llm_calls` — where the time went

One row per model request. Sizes and durations, **not** prompts: enough to explain
a slow or failed turn without turning the database into a transcript archive.
Admission waits and cancellation before sending create no row. Request duration
starts after admission; the adapter's internal reconnect remains inside that
same call, including its separately traced backoff. A truncated streamed response
records a model error and keeps any usage already received; its EOF cannot clear
the shared service failure. See `C-029`.

| column | notes |
|---|---|
| `thread_id`, `turn_id`, `agent_id` | who made the call |
| `worker_generation` | positive worker execution identity, exposed as optional JSON `generation`; manager, auxiliary and unknown legacy calls keep `0` and omit the JSON field |
| `provider_id`, `model` | against what |
| `input_msgs` | how many messages were sent — the number that grows on a long conversation |
| `input_chars`, `output_chars` | request and response size |
| `prompt_tokens`, `completion_tokens`, `total_tokens` | billed usage from the endpoint. Zero means it did not say; the UI must not invent a tokenizer |
| `cached_tokens`, `reasoning_tokens` | prompt-cache hits and thinking tokens, when the endpoint reports them |
| `finish_reason` | bounded protocol reason for the model output. Unknown free-form reasons become `other` |
| `response_status` | native Responses terminal status, separate from the normalized reason |
| `tool_call_signal` | local function signal at the adapter boundary, one of `none`, `decoded`, `unparsed`, `unknown` when observed |
| `request_id` | a single 32-hex-digit Gateway request identifier, when supplied |
| `duration_ms` | wall clock |
| `err` | the endpoint's error, when there was one |

The four model outcome columns are optional. Existing rows retain no value.
No response body or tool arguments are stored in them. A decoded fragment
can precede a stream error. See [Trace](API.md) for the evidence limits.

The worker generation comes from the fixed invocation identity in model-call
context, only when its agent ID matches the model's actual caller. The request
keeps that generation while its accounting turn is selected at the existing
post-admission boundary. A later resume cannot rewrite an older request's
generation or bill. Existing rows remain unknown; no migration infers a value
from time, lifecycle event order or a current worker snapshot. Worker execution
generation is distinct from the `message_id` of one model output.

## `attachments` — what the human uploaded

| column | notes |
|---|---|
| `thread_id`, `turn_id` | `turn_id` is empty for files uploaded between turns (the Files panel). A composer send that attaches those files to the message writes the turn id so a later request can tell this send's files from leftovers |
| `name` | the saved basename, including any suffix allocated to avoid a collision |
| `rel_path` | workspace-relative, always under `uploads/` |
| `size` | bytes |

This table exists so the Files panel can separate "what I gave it" from "what it
produced". Each row is inserted after the upload closes and the server checks
its directory and file identity. On insertion failure the server tries to
remove the corresponding new file if it still occupies that name. A crash
can leave bytes without a row.

## `followups` — messages waiting for the current turn

An ordinary message sent while a turn runs is stored here, with any uploaded
files and image references. The oldest row starts the next turn after the
current turn completes or fails. Submitting an edit of a text-only row
assigns a new `seq` at the back of that FIFO.

The internal `execution_allowed` bit records whether a request may be
delivered outside planning. It starts true only when both the original
queue request and storage observe normal mode. An edit clears it if either
the initial read or the update observes planning. It defaults to false
for pre-upgrade rows. The storage field stays internal. Web queue replies
expose its inverse as `planning_only` so duplicate cleanup can preserve
restricted requests. Both delivery transactions check the row returned by DELETE
and roll back if a restricted row would leave planning. A newer plan's
approval does not include earlier queued requests.
Unread planning input carried to a new turn is stored with
`execution_allowed=false` before earlier queued work. Any attached image
gets a new private copy. Dropping the row cannot delete the original
steer event's image. A queue storage error does not grant an ordinary start.

Insertion of a selected row admits the displayed turn and commits deletion
of the selected ID and revision, the attachment bindings, the `steer` event,
and the linked `messages` row in one transaction. Immediate insertion also
cancels the active manager step. A `steer_consumed` event records the original
steer seq when the manager includes it in model input.

Cancelled turns leave the queue alone; an error starts the next queued human
message without changing the failed turn or schedule run. A crash, a kill, or quitting
the app also leaves the rows: they are not in-memory, so the next start still
lists them and flushes them after the resumed leftover turn completes or fails.
Deleting the conversation
deletes leftover rows. A consumer owns delivery only after its DELETE affects one row.
Automatic dequeue reselects the FIFO head after losing that claim to another
consumer or a concurrent edit; reading a row alone does not authorize delivery.
No consumed-row tombstone is stored, so a missing row does not prove whether it
was sent or removed by a person.

| column | notes |
|---|---|
| `id` | `fu_` + hex |
| `thread_id` | indexed |
| `seq` | per-conversation FIFO; an unshift after a lost `StartTurn` race uses a value in front of whatever is still waiting; submitting an edit assigns a new seq at the back |
| `text` | message caption |
| `files` | JSON array of workspace upload paths |
| `images` | JSON array of conversation-local input image references |
| `created_at` | |

## `thread_wake_decisions` — human conversation-wait policy

The original effective human `user_message` and `steer` events supply authority
for a conversation's thread-wake policy. Unread-steer edits replace the text
being classified; retracted steers, peer messages and generated continuations
are excluded. The engine's read-only policy model caches `deny`, `allow` or
`unchanged` for each source. This is separate from `messages`,
`compact_summary` and `session_memory`: a source older than
`compact_through_seq` still governs the next arm after compaction or restart.

An explicit human cancellation is another policy source: the existing
`schedule_cancelled` event with `role: "human"` on a thread wake's target
conversation directly supplies `deny`. Its `text` remains the schedule ID.
The cancellation and this event commit in one transaction; no generated human
message, quoted instruction, classifier cache row or schema column is needed.
Model cancellations, standalone cancellations and origin-only notices do not
supply this authority.

Schedule status alone does not identify a human action: a one-shot is already
`done` while its claimed run is running, and a manager may have set `cancelled`.
The first human DELETE still sets that thread wake to `cancelled` and writes
the receipt, preserving its existing turn/run results. Idempotency queries the
target's exact schedule ID, `kind=schedule_cancelled`, `role=human`, and empty
`source_thread_id` / `source_turn_id` (including legacy NULL). Only that local
human receipt suppresses a duplicate; its later replay cannot add a new denial
after an explicit allowance. A destination edit rechecks active/paused status
inside its write transaction before freezing historical run kinds, so a stale
edit cannot move a row that became done/cancelled after selection.

| column | notes |
|---|---|
| `thread_id`, `event_seq` | composite primary key. `event_seq` is the human timeline `events.seq`, **not** the model transcript's `messages.seq` |
| `event_id` | exact `events.id` that supplied the human message; prevents a rewound/reused sequence from inheriting another input's decision |
| `input_digest` | SHA-256 of the event kind, a NUL separator and effective human text. A revised source invalidates its old classification |
| `decision` | `deny`, `allow` or `unchanged`; callers cannot rewrite a cached decision for the same event identity and digest |
| `quote` | exact, nonempty substring of the effective human text for `deny` or `allow`; empty for `unchanged` |
| `created_at`, `updated_at` | gorm-managed |

The current policy is read from valid decisions in human-event order. The
latest explicit `deny` or `allow` decides; `unchanged` leaves it intact. Missing,
stale or invalid classifications are pending and refuse a manager thread-wake
write until classified. Stale rows are not authority. A later explicit human
`allow` releases a prohibition; a summary, manager, tool, skill or peer cannot.
Structured human cancellations participate in that same event order and cannot
be reclassified. A later ordinary “continue” classified as `unchanged` therefore
keeps the cancellation in force. Policy diagnostics identify it with
`source_kind: "schedule_cancelled"`, its source seq and schedule ID as
`source_text`, leaving `source_quote` empty.
Source text is read from the effective event, rather than copied into this
table. Classification runs lazily on a manager's thread-wake attempt, with at
most 16 uncached inputs per call and a total 30-second verification deadline
including cancellable gate waiting. Successful cached decisions let the next
call continue in the same turn. A classifier failure while the context is live
leaves the input pending and suppresses another request for it in that turn.
Refused `schedule_wake` and thread `report_schedule(next_in_s)` leave the
entire schedule row unchanged and emit no armed event. Reports without
recadence, including `keep:false` cancellation, remain available; a refused
recadence does not partially cancel the wait.

Implementation: `internal/store/wake_policy.go`. Existing human schedule-inbox
operations and `schedule_task` restrictions retain their behavior; there is no
new HTTP policy mutation endpoint.

## `schedules` — a wall-clock wait

A schedule is either a **thread wake** (lands on an existing conversation) or a
**standalone** job with its own results conversation. The earliest standalone
run with status `findings`, `error`, or `running` linked to an unarchived
conversation in the selected project identifies the conversation to reuse.
The source is derived from persisted run and schedule IDs. The schedule list
and detail project `target_thread_id` and `running` at read time from stored
rows and live engine state. `next_run_at`
is stored UTC. Cadence columns (`delay_s`, `every_s`, `cron`) are persisted as given; the
engine enforces that exactly one is set.

| column | notes |
|---|---|
| `id` | `sch_` + 8 random bytes hex. Filesystem-safe, same family as thread ids |
| `kind` | `thread` or `standalone`. An inbox PATCH on an active or paused row may change it; `origin_thread_id` stays |
| `origin_thread_id` | conversation that created it. Standalone fires do **not** reuse it. A destination edit does not rewrite it |
| `thread_id` | wakes only: the conversation to wake. Empty on standalone rows. Later fires use the value after a destination edit |
| `project_id` | Workspace for a standalone schedule. Empty uses a projectless conversation. Manager tool arms record the target project's ID on a thread wake. When a conversation moves projects, its wakes follow in the same transaction. Inbox retargeting to a thread takes that conversation's current project |
| `provider_id`, `model`, `reasoning_effort` | standalone; wakes use the target conversation's model |
| `title`, `prompt` | display name + durable per-run instruction (user text). `title` may start as a truncated prompt |
| `title_auto` | true while the engine still owns the inbox label. A title, prompt or cadence PATCH, a tool title or a generated name clears it. A namer can only commit against its original prompt |
| `title_generated` | internal provenance for an automatically generated name after `title_auto` clears. A PATCH or tool title clears this marker. A goal next-step refresh removes a provisional or generated name so the list shows the current prompt. Older names without provenance are preserved |
| `delay_s`, `every_s`, `cron` | one-shot delay, interval, or 5-field cron. Engine layer |
| `status` | `active`, `paused`, `done`, `cancelled`. Claim marks a delay `done`. `report_schedule` `next_in_s` may flip `done` → `active` under the same cap as create/resume; cancelled and paused stay dead |
| `next_run_at`, `last_run_at` | UTC. Due = `status=active` AND `next_run_at <= now` |
| `run_count`, `max_runs`, `until_at` | `0` / null means until cancelled |
| `created_by` | `human` or `manager` |
| `last_check_id` | Internal ID of the latest claimed recurring run for this task. Busy skips leave it unchanged. Resume, rearm and edits affecting the task, cadence, model or destination clear the link |
| `armed_turn_id` | exact manager tool turn that last armed this thread wake, written in the same transaction as its create/replace/recadence. Initially empty for untouched legacy rows and public/human creates; a later manager tool arm records its turn without changing `created_by`. Goal completion filters manager-created thread wakes and uses this identity as well as the claimed run, so consuming a one-shot and creating a new wake ID cannot evade the same-turn conflict. Internal lifecycle metadata (`json:"-"`), not a client-supplied goal association; legacy rows are not heuristically backfilled |
| `created_at`, `updated_at` | |

Deleting a conversation **cancels** wakes whose `thread_id` is that
conversation. Standalone rows that only have `origin_thread_id` stay `active`.

`GET /api/threads/:id/schedules` does not add a column. It lists non-cancelled
`kind=thread` rows whose `thread_id` is that conversation, plus any schedule
with a `schedule_runs` row on that conversation whose run `kind` is
`standalone` (or empty while the schedule is still `standalone`). That second
set is what minted the conversation. `origin_thread_id` is not that link.
Deleting a project cancels those same targeted wakes **and** standalone rows
pinned to that `project_id`.

## `schedule_runs` — one fire (or a skipped tick)

| column | notes |
|---|---|
| `id` | `srun_` + hex |
| `schedule_id` | which schedule fired |
| `thread_id` | the conversation that ran: the wake target, or the results conversation for a standalone fire. A later destination edit does not move it |
| `turn_id` | the turn that ran, when one started. Empty on a skip |
| `previous_check_id` | Internal predecessor captured in the same transaction that claims the run and updates the schedule link |
| `preamble_streak` | Count of consecutive confirmed preambles on this schedule through this run. Defaults to zero and omitted from JSON at zero |
| `kind` | `thread` or `standalone` at claim time. Quiet archive uses this, not the schedule row after a destination edit. Empty on fires claimed before the column: those still follow the schedule row |
| `status` | `skipped_busy`, `running`, `findings`, `quiet`, `error` |
| `summary` | short findings text from a fire. Click the task name in the Scheduled tasks table to open its available conversation. Empty on quiet |
| `unread` | true for `findings` and `error`. Quiet runs are not unread |
| `created_at`, `updated_at`, `ended_at` | `ended_at` is null while `running` |

Only an active repeating schedule that still owns this running fire, turn
and destination can record a preamble. The immediately preceding run must
be an error on the same schedule with a stored count to extend the streak.
The count and the pause at three commit together before ordinary terminal
processing. A failed write rolls both back. Old rows start unlinked with zero
count. The engine never infers a count from an existing error or message.

## On disk

```
$ZWAI_HOME (default ~/.zwai-swarm)/
├── config.yaml                ui.locale / ui.font / ui.ui_font_size / ui.content_font / ui.font_size / ui.code_font / ui.code_font_size / ui.content_width / ui.transcript_mode / ui.palette
├── engine.lock                exclusive lease; the kernel drops it when the process dies
├── engine.json                pid, url, mock, started_at, version, exe_dev, exe_ino of the live engine
├── host-updates/              private paired-host update receipts, one <operation UUID>.json per attempt
├── engine.log                 stderr of an engine a shell spawned
├── data-generation            monotonic restore count; not part of a backup
├── zwai.db
├── remote/                    private connection state (0700)
│   ├── identity               long-term X25519 identity (0600)
│   ├── host_token             legacy token or bound authorized receipt (0600)
│   └── pending-host-token-*   bounded retry candidates (0600)
├── inputs/
│   └── th_ab12…/              pasted images, named by `img_` id
│       └── generated/        validated output images, referenced by completed events
├── workspaces/
│   └── th_ab12…/              a standalone conversation's own directory
├── plans/
│   └── th_ab12…/
│       └── PLAN.md            `/plan` draft; not in the workspace
├── library/                   procedures from conversations in no project
│   └── skills/
│       └── <skill-name>/
│           └── SKILL.md       same layout; MEMORY.md is unused
└── projects/
    └── pj_cd34…/
        ├── workspace/         only when the project has no workdir of its own
        ├── installed-skills/  external packages, by manifest name
        │   └── <skill-name>/  original SKILL.md and package resources
        └── memory/
            ├── MEMORY.md      notes, one per blank-line-separated paragraph
            ├── KNOWLEDGE.md   optional human-edited project knowledge, up to 1 MiB
            ├── notes-activity.json  private note identity and usage metadata
            ├── notes-archive/       complete auto-archived notes as private JSON
            └── skills/
                └── <skill-name>/   lowercase, digits and dashes only
                    └── SKILL.md
```

`data-generation` is a decimal integer, mode `0600`. It starts absent, which
clients read as `0`. Each committed restore writes the next value by renaming
a temporary file. The file is not copied into a `.zwai-backup` archive, so
restoring an older backup cannot move the count backwards. A backup taken
while conversations are still running can omit those conversations and their
`inputs/`, `plans/` and `workspaces/` directories; the manifest lists them in
`omitted_threads`. The live rows and files stay. A symbolic link inside a
copied tree is left out of the archive and is not followed; the manifest
counts those links in `skipped_symlinks`. It counts named pipes, sockets and
device nodes separately in `skipped_special_files`. Both counts are omitted
when zero. See [Backup archive](#backup-archive) and `C-044`.

`engine.lock` is an `flock` held by the one process that may open
`zwai.db`. `engine.json` is rewritten atomically when that process starts
listening (`pid`, `url`, `mock`, `started_at`, `version`, `exe_dev`, `exe_ino`).
`version` is what `/api/meta` reports. `exe_dev` and `exe_ino` are the
executable file at start, so a rebuilt binary is not the process still
running. A dead pid or a missing
file means the next shell may take the lock. A live pid whose
`GET /api/meta` fails, or whose `data_dir` is not this directory, is left
alone. `mock` is part of the lease: a `--mock` client will not attach to a
non-mock engine.

The lock's busy/free state does not identify its holder. A launcher pending
error identifies its own still-running child only, with lease ownership
unconfirmed; that child may not have attempted acquisition yet. It is not an
additional persisted lease record or permission to attach without validated
metadata.

Each skill directory may also contain `usage.json` with `views` (int64) and
`last_viewed_at` (UTC RFC3339 timestamp; zero time means never viewed). Only a
successful task `skill_view` increments it, under the Store lock with atomic
replacement. Missing or corrupt optional usage reads as zero; the next view
repairs it. Older counts can include maintenance reads. Review, distillation,
tidy, listing, HTTP reading and copying do not count as task views. Merges
sum usage and preserve the latest view, deletion removes the directory, and
copies start at zero; updating a copy retains its own usage. If a source
deletion fails, the keeper retains usage no longer held by readable sources,
including a source whose files were partially removed, allowing an ordinary
failed merge to retry without double counting. Copy refuses an occupied
destination directory even when it contains only an orphaned usage sidecar. A simultaneous
restoration failure is returned with the deletion error; process interruption
is not a cross-directory transaction. This sidecar is
excluded from SKILL.md modification time and content-digest comparisons.

The optional `events.skill_read` JSON column is carried by a durable learned
Skill `tool_result`. `catalog` is the bound project ID or shared library ID,
`name` is the recorded Skill name, and `revision` is the canonical
description-and-body digest. The owning event supplies its turn, actor,
generation, and tool-call identity. Full-document hashing in the quality
inspector also covers front matter and byte formatting. Legacy or missing
receipt coverage is unknown.

`KNOWLEDGE.md` has its own SHA-256 revision over the exact UTF-8 bytes,
including whitespace. The editor checks that revision and replaces the file
through a private temporary file in the same directory. A missing document
has the empty-text revision. Automatic review, note pruning and skill folding
leave this document alone. Existing notes stay in place. The retrieval path
uses existing graph revisions and events and adds no database tables.

`MEMORY.md` and `SKILL.md` are plain files. A pre-existing legacy `.tmp`
sibling blocks replacement and is never overwritten. The writer uses a fresh
private temporary file and a rename, so a crash mid-write leaves the old version rather
than half of the new one. `PLAN.md` is the `/plan` draft for that conversation:
app data, never a file in the user's workspace. `SKILL.md` follows the
[agentskills.io](https://agentskills.io) layout: YAML frontmatter with `name`
and `description`, then the procedure as markdown. A copy from another
project also stores `origin_project`, `origin_name`, and `origin_digest`
(the project, the skill name there, and the digest of the text at copy
time). `origin_project` may be `library`: that file came from the shared
skill library, which is a directory, not a `projects` row. Those three are not part of the procedure. The copy is its own file:
editing it does not change the source, and a later edit of the source does
not change the copy until `POST /api/projects/:id/skills/:name/pull`. A
rewrite or patch keeps the link. An unmodified copy keeps tracking the
original project, so copying that copy does not start following a project
that never changed the text. Agent writes to `MEMORY.md`
are also capped per paragraph (`memory.entry_max`); a create that collides with
an existing skill (same subject, shared name stem, or a copied procedure) is
refused; a note that restates a skill's summary or steps is refused. A pointer
that names an existing skill exactly without restating its body can remain in
notes; an unknown name does not grant this exception. The plain paragraph
format of `MEMORY.md` is unchanged. After a
successful turn, leftover families are folded into one `SKILL.md` under the
shared stem. A hand edit of those files does not fold until the next turn, or
until `POST /api/projects/:id/memory/tidy-skills` (stems fold first, then the
reviewer curates the live catalog; the response names what was merged, deleted,
created and patched). Hand-edits of notes and the
Memory panel still use the total `char_limit` only.

`notes-activity.json` records note identity, provenance, timestamps and usage
outside the Markdown. It associates records with content fingerprints and
preserves the published and prepared revisions during a Markdown replacement.
A reviewed entry can have an optional `history.versions` list, newest first.
Each of up to eight versions holds a SHA-256 content digest, optional review
action and up to eight unique source locators (thread, turn, event sequence,
row ID, kind and event time). More sources keep the latest eight and set
`truncated`. Repeated references to an event within an edit count once.
No old wording or quote is copied into this ledger. An unreferenced edit
retires the prior references. Direct Markdown edits preserve only entries
that can still be matched by content. Removing a note removes its active
lineage. Existing entries require no backfill. The archive keeps complete
note text and its private metadata in `notes-archive/`.
Review compares the content revision, ordered note identities, generated
flags, last edit timestamps and private histories again before publication.
A concurrent edit followed by a revert can invalidate a draft even when
the Markdown matches. Viewing or activating a note cannot invalidate it.
The engine writes that private receipt before it removes an eligible note
from the active file. Project and full backups include both paths.

Automatic review notes use a private in-memory snapshot, not a second persisted
memory format. `NotesDraft` reuses agent Add/Replace/Remove checks, then compares
the baseline content revision under the shared store lock before one atomic
`MEMORY.md` replacement. A net-zero draft writes nothing; conflicts and storage
failures leave the official notes unchanged. Existing Markdown paragraphs and
human-authored notes remain readable without a migration or mandatory provenance
backfill. Direct external file writers do not participate in that in-process
lock.

Requested project tidy additionally moves existing content between notes and
skills. Promote requires body and source-note text to be equivalent after whitespace
normalization, with no extra steps or assertions; demote requires a short body without Markdown step markers and
a whitespace-equivalent note under both budgets. Text overlap alone cannot
authorize deleting source content. The destination is saved first, then the
source is removed; partial failure may leave duplicates. Actual partial writes
are create/add/delete changes; a completed move is promote/demote. A retry
reporting no change establishes the already-present final state, not historical
source provenance. Shared-library tidy and post-turn review do not move notes.

Skills keep immediate file writes, including merge/delete; they are not part of
the notes commit. A later refusal must not hide an earlier actual skill write.
The `events.text` JSON payload for `memory_review` has optional `evidence`
(target/action, optional skill name and source seqs), `refused`, `stop_reason`,
`attempt_count` and bounded `attempts`. Stopping reasons distinguish completion,
iteration exhaustion, missing successful proposal and runtime error. Attempts
retain only number, accepted/refused/error status and operation target/action/
source seqs (at most 32 attempts, 32 operations each and 16 seqs per operation).
Refusals retain a controlled reason/category, operation index, attempt number,
source seqs and safe capacity usage/excess fields. Full proposal counts may exceed
the retained metadata list. Rejected bodies, exact quotes, old note/skill names
and model-only `current_entries`/`matched` feedback are not added to these fields;
existing accepted evidence and committed-change previews keep their meaning.
Committed `changes` can additionally include `before`/`after` strings, with both
present for a complete snapshot and an empty side for creation/deletion. Net note
edits preserve full entry text, while skill create/patch/delete preserve available
raw `SKILL.md` text. Historical and merge/move changes may have previews only.
The snapshot belongs to that stored event and is not reconstructed from the
current file; rejected proposals still do not enter these committed-change fields.
Batch tool arguments are not recorded as a proposal transcript. Existing events
may omit the new fields and remain valid. No new SQLite columns, Markdown front
matter or event kind are introduced. See [Memory reviews](API.md#memory-reviews) and
[C-025](CONTRACTS.md#c-025-memory-review-evidence-and-commit).

**Memory lives here, never in your working directory.** A project pointed at a
repository must not leave files in it, and a memory that was in the repository
would arrive in a commit, a diff and a code review. `skill_view` reads this
tree only — the manager and sub-agents both have it. The manager and
post-turn reviewer can write under their tool boundaries; a user-requested
project tidy can additionally reclassify existing content. Workers cannot write. A `SKILL.md` already in the workspace is a
file; the agent `read`s it rather than opening it as a recorded skill.

## `search_docs` / `thread_fts` — keyword index

One row per conversation. Rebuilt from the title, standing goal and all
retained user/assistant message text. Tool dumps stay out so JSON keys
cannot drown hits.
`thread_fts` is an FTS5 trigram virtual table synced by triggers.
If the table or any insert, update or delete hook is missing, opening the
store installs the missing objects and rebuilds FTS in one transaction.
`search_pending(thread_id PRIMARY KEY)` records title, goal and message
changes within each source transaction. MATCH and LIKE exclude pending IDs.
An index transaction reads the source, writes the document, verifies its
title, full body, completion flag and marker removal together. Startup retries
pending and missing documents. Full and project exports omit this local queue,
its hooks and outdated keyword documents. Restore can regenerate them from
portable source rows.
Creating it rebuilds from whatever `search_docs` already holds, so an upgrade
does not sit on an empty MATCH until the next title edit.
Queries shorter than three runes skip MATCH and use LIKE, so two-character CJK
still hits. Archived conversations are filtered at query time.
When opening an older database, the store repairs existing keyword documents
that could have crossed the former 200,000-character limit. A successful repair
marks the document complete in the same write as the updated FTS content.

| column | notes |
|---|---|
| `id` | integer PK; FTS `content_rowid` |
| `thread_id` | unique, the conversation |
| `title` | sidebar name at index time |
| `body` | concatenated goal and retained message text |
| `body_complete` | true after indexing the complete body |

## `search_chunks` — optional embedding passages

Only filled when an embedding model is configured (a functional binding, gateway
default or legacy `search.embedding_model`). An explicit empty binding disables
semantic search. The legacy `search.embedding` field reflects whether a model
name is saved in the legacy configuration. There is one row per passage and
embedding provider/model pair. Vectors are little-endian float32. When the
selection changes, the background worker builds vectors for the new pair.
Queries read the current pair's vectors.

| column | notes |
|---|---|
| `id` | integer PK |
| `thread_id`, `chunk_key`, `model` | unique together. `chunk_key` is `title`, `goal`, or `msg:<id>`. `model` stores the embedding provider/model key. |
| `text_hash` | sha256 of the passage; unchanged text is not re-embedded |
| `dim` | vector length |
| `vector` | packed float32 |

## `remote_devices` — bound phone labels

The hub list is fingerprints. After a phone links, this PC stores the
model line it sent (`hello`) so Settings → Phone can show that instead
of hex. A quiet reconnect (no `hello` yet) updates `seen_at` and must
not wipe `label`.

| column | notes |
|---|---|
| `device_fp` | text, PK. pairlink fingerprint (16 hex chars) |
| `label` | the phone-reported one-line model, clipped to 80 runes |
| `seen_at` | last time this fingerprint opened a link |

## Desktop task continuation records (`F-136` / `C-065`)

Source reads use the original project, thread and event rows. The acting
computer stores imported files as ordinary attachments of the current
conversation and writes results to its own task workspace. File transfers
stage temporary source snapshots under `peer-files/downloads/`. Each private
name combines the requesting device and a random transfer ID. File identity,
expiry and SHA-256 hashes of 36 KiB blocks live only in the source service.
Restart leaves residual files unreadable through the transfer API. They count
toward the 16-file limit until a later open sweeps recognized regular files
older than 24 hours, including legacy staging names.

Databases created by the earlier collaboration workflow can contain
`peer_records`, `peer_drafts` and an inbox. The stored data stays on disk,
follows its existing task deletion and backup rules, and is not used to start
new work. Device identity and Gateway credentials remain in private remote
storage.

## Lifecycle and retention

- **Delete a conversation** (`DELETE /api/threads/:id`): its messages, turns,
  events, model calls, attachments, follow-ups and search index (keyword doc
  plus embedding chunks) are removed in one transaction, then the
  row, then its workspace directory — **only when zwai created that directory** —
  and its `inputs/` folder and `$ZWAI_HOME/plans/<id>/`. Wakes whose `thread_id`
  is that conversation are cancelled in the same transaction; standalone
  schedules that only originated there stay. A conversation in a project shares the project's
  directory, which may be the user's own repository, so the workspace is left
  alone; pasted images still go because they never lived there. A turn,
  worker or post-turn review still running when the deletion commits cannot
  write rows back. `turns`, `events`, `messages`, `llm_calls`, `attachments`,
  `followups` and `side_chats` each carry a `<table>_require_thread` `BEFORE INSERT`
  trigger that aborts a row whose nonempty `thread_id` names no conversation;
  the store reports it as `store.ErrNotFound`. An empty `thread_id` (a
  standalone schedule's namer call in `llm_calls`) is allowed.
  `llm_calls_require_turn` also refuses a model call whose nonempty `turn_id`
  is not a turn of that conversation, so a post-turn review finishing after
  an edit-and-resend cannot store a row under the removed turn. `store.Open`
  drops the triggers before `AutoMigrate` and creates them again after it,
  because SQLite validates triggers when a migration renames a rebuilt
  `threads` table into place.
- **Delete a project** (`DELETE /api/projects/:id`): its conversations' messages,
  turns, events, model calls, attachments and follow-ups are removed. Wakes
  whose `thread_id` is one of those conversations, and standalone schedules
  pinned to that `project_id`, are cancelled in the same transaction. Then the
  project row, then the directories zwai created for it — its managed workspace
  and its memory files. A `workdir` the user supplied is never touched.
- **Nothing is pruned automatically.** Events are the only table that grows fast;
  if a database ever gets uncomfortable, delete old conversations.
- **Backup** is copying `~/.zwai-swarm` while the app is not running. The
  workspaces and the projects' memory are files, so a backup that skips them
  loses agent output and everything the projects learned.

## Reading it directly

```bash
sqlite3 ~/.zwai-swarm/zwai.db \
  "select id, status, duration_ms, substr(user_text,1,40) from turns order by started_at desc limit 5"
```

Prefer `zwai trace <turn-id>` — it joins the three tables you actually want and
formats the timeline. Reach for SQL when you need to look across conversations.

## Private TestFlight receipts (F-430 / C-010)

`$ZWAI_HOME/releases/<batch-version>.json` stores the frozen batch `version` and
`source_sha`; its `ios` object additionally records `marketing_version` and
`build_number`. The upload/publication rows in
`$ZWAI_HOME/ios-signing/testflight-releases.json` likewise keep iOS marketing
version separate from source batch version. Pending change rows receive
`delivered_marketing_version` alongside `delivered_version` (the source batch)
and `delivered_build_number` when testing availability is verified.

Legacy recovery state without `marketing_version` reads the retained IPA's
version first, then the matching source receipt's version (the batch version
for old receipts). A new candidate uses this app's highest-build successful
publication; old publication rows use `version` when no separate marketing
field exists. Observed public builds without a local version receipt obtain
their marketing version from Apple's `preReleaseVersion`. No SQLite migration
is required. Exact-build export-compliance records still use source SHA and
build number, with an optional source batch `version`; an iOS marketing-version
change does not authorize reusing another build's declaration. See
[release version and recovery rules](RELEASE.md#testflight-version-and-build-number).

Completion columns migrate as zero/false, so existing conversation history does
not suddenly appear unread. Rewind deletes events and recomputes the surviving
completion/read watermarks in the same transaction; the terminal identity floor
is retained when the event counter is reseeded after restart (`C-023`).

## Restart checkpoints (`C-027`)

The latest manager `failure_continued` sequence separates attempts within
one `turn_id`. Only later manager `done` or `error` events can settle that
retry during startup. Earlier manager checkpoints, pauses and open tool
calls cannot resume it. Original input, stored results, worker history and
explicit Stop evidence remain available. The `running` transition and the
retry event commit together without changing the schema.

No new table is needed. A version-1 `engine_restart_checkpoint` event belongs
to the original conversation/turn and stores `pause`, iteration-cap state and `cap_decision`, an accepted question
`answer`, `human_stopped`,
`manager_history`, `manager_inbox` and `workers`. Each worker records its
original `id` and `role`, current invocation `task`, original-task
`instruction`, structured `history`, unread
`inbox`, `timeout_failures`, actual `finished`/`result`/`err`, optional handoff
`summary`, and `in_flight` tools (`name`, `call_id`, `arguments`). After recovery,
`task` can be a resumption cue; the original assignment remains in `instruction`
and its retained conversation history. Before serialization, a copy of
`manager_history` removes prose marked as an unverified scheduling answer,
including raw Responses output text. Accepted history, tool calls and reasoning
remain. The original in-memory checkpoint is unchanged; candidate recovery
uses `pending_schedule_answers` instead of public checkpoint prose.

worker 还保留可选 `generation`、`collected` 与 `close_requested`，对应公开
checkpoint／restore 结构的 `Generation`、`Collected`、`CloseRequested`。
`generation` 绑定一次 worker 执行，resume 开始新值，区别于一次模型输出的
`message_id`。`collected` 表示真实终态结果已交给 manager，或 manager 明确
关闭已结束任务而放弃结果；`close_requested` 表示对该 generation 请求取消。
二者不伪造 worker 成功，不覆盖已观察的失败。运行与已完成未收取的结果均保留
到结清，Stats／历史归档淘汰不能丢弃它们。缺 generation 身份的旧 finished
checkpoint／roster 按 legacy 已结束兼容，不追加追溯收取义务；旧 running 仍待
收取，新 `generation>0` 保留精确状态。冷回放只从同 manager 配对工具回执恢复，
不能凭旧 ID 或正文推断收取；人工 Continue 暂停仍由同一 checkpoint 保存。

Tagged workers additionally preserve `config_tag` and `model_binding` in
running and finished checkpoints. The binding stores concrete
provider/model/reasoning and an optional source ref, never credentials. The host
configuration tag identifies the original turn; restoration validates
conversation/project ownership and rebuilds its saved tool surface.
Missing/invalid tagged configuration or concrete binding refuses before a new
generation is claimed. Legacy absent tags/bindings retain the explicit old
compatibility path. Checkpoints written by an earlier version may still hold
`parent_id`, `delegation_enabled` and `worker_tool_names` (worker delegation and
tool selection were removed); restoration ignores those fields. Tool
implementations and private credentials are not serialized.

The latest valid checkpoint supplies recovery state; confirmed lifecycle
events remain authoritative for subsequent completed work. Summaries are
separate from results. In-flight calls receive an explicit unconfirmed outcome
and retain their call identity rather than being automatically executed again.
Checkpoints do not create completion attention. The event stays in the normal
Trace and follows the existing data-directory permissions; streamed deltas
remain broadcast-only. See `internal/engine/restart.go`,
`internal/engine/resume_workers.go` and `handoff.go`.

`user_stop_requested` is a durable human stop intent, separate from a turn's
terminal event. Startup settles an unfinished turn that already has an
acknowledged Stop or authoritative terminal event without executing it again.
A completed manager turn can still own parked worker checkpoints;
`ResumeParkedWorkers` restores those workers directly without minting another
manager turn or moving its future wake. Active parked workers keep the engine
alive while a future wake with no execution does not.

### Cloud built-in tool receipts

Provider `api_mode` and `builtin_tools` live in `config.yaml`; no new database
schema is needed. Existing events store `kind=builtin_tool` and a JSON `text`
receipt with cloud ID/type/status/action/details, provider/model and `llm_call_id`.
`details` retains the actual cloud output item returned by the provider.
Event turn/agent identity remains the one-ID troubleshooting key. These rows do
not create local tool results or worker lifecycle events (`C-030`).

Managed Gateway receipts can also store `agent` and `parent_call_id`. Public
child text is stored as one `schema`, `event_index` and `text` fragment per
receipt. An ordinary hosted tool may also store `result` on the completed
receipt when Gateway sent `tool_result.v2`; that body is for work-graph
citations and session-memory/auto-compact briefing input, and is omitted from
chat projections. Graph citations still reject `agent:true` receipts.
Status-only completions and private reasoning supply no briefing text.
The existing thread and turn scope each receipt alongside the Gateway request
and call IDs. Historical rows without these fields remain readable.

The rolling briefing reconstructs successful delegated answers from public
`agent_output.v2` text and retains their event sequence references. It reads
the latest 1,024 tool receipts across the attempt boundary. Only a completed
call with its start and ordered fragments can supply a whole quote. A body
that exceeds the quote budget or lacks its start has a Trace locator. This
does not add replay messages, change the event sequence or promote ordinary
`result` bodies to chat.

### Startup restoration diagnostics (`F-110`, `C-027`)

The existing event table stores `engine_restore` on the original thread and turn.
Its JSON records recovery phase, `duration_ms`, `scanned_events` and
`checkpoint_reads`; it is diagnostic metadata, not a worker completion or spawn.
Recovery queries reuse `idx_evt_thread_kind_seq` and read the latest valid v1
checkpoint plus the selected lifecycle and pending-tool evidence once per
conversation. No new table, migration, archive or event-body compression is added.

### Mobile Gateway account state (`F-211`)

Account sign-in itself requires no new PC table. Web execution adds nullable
`web_execution` columns to existing `threads` and `turns` through the ordinary
SQLite migration; old rows retain empty inherited policy. Phone storage keeps the configured Gateway
origin, one Mobile session (`origin`, opaque credential, user/device IDs and
expiry) and at most one pending device authorization proof, separate from
personal providers. Pairlink saved links may carry `gatewayOrigin`,
`gatewayOwnerID`, `gatewayMobileID` and `gatewayHostID`; automatic reconnect
validates the exact current account/Mobile identity and reuses the saved ticket,
without issuing a new binding or undoing revocation. An explicit PC selection
issues a fresh ticket. Logout/revocation removes managed links while
preserving anonymous ones. The original private device identity stays local.
The existing bounded direct-thread store retains the exact `providerId`; Gateway
source IDs are account-qualified and transient provider projections never enter
`zwai.phone.providers`. Removing a saved personal provider deletes only that
row from `zwai.phone.providers`; direct-thread rows stay, including their
`providerId`. Server conversation history is visible only for the
current validated bootstrap source ID; sign-out/another account hides it without
deleting it, and an approved same-account API-disabled session can still read
its own history. No private provider configuration is synchronized to the
Gateway. Local credentials retain the existing phone storage security boundary;
this change does not claim hardware-backed secure storage.

The phone stores two Web execution preferences under normalized Gateway
origin/user scope, with a separate anonymous scope. Direct-model preferences
are `auto`, `off`, or `cloud` in `zwai.phone.directWebExecution:`; PC-conversation
preferences are `inherit`, `local`, or `cloud` in `zwai.phone.pcWebExecution:`.
Each key appends the same scope and contains no credential. The original
`zwai.phone.webExecution:` key remains a read-only migration source until a
new scoped value exists: shared `local` reads as direct `off` and PC `local`,
shared `cloud` remains explicit in both, and shared `auto` reads as direct
`auto` plus PC `inherit`. Saving either new preference never changes the other
or personal provider rows. PC inheritance sends an empty conversation override.

RPC `web_execution_status` is an ephemeral offline projection of PC global
preference/default route and its local receipt state; it is neither persisted
account authority nor proof of live server grants. Direct tool transcripts keep
bounded previews rather than complete fetched pages; model continuation retains
its bounded working tool output in memory.

## Backup archive

The ZIP contains `manifest.json`, `database.db`, optional `config.yaml` and
the managed trees under `files/`. The manifest maps each non-directory ZIP
entry except itself to its SHA-256. The writer selects format 1 for up to
100,000 entries and 64 GiB uncompressed including the manifest, unless
a path requires encoding or an unreadable file was explicitly omitted.
The optional `skipped_unreadable` list stores those relative paths. It does
not create placeholders or authorize any restore writes. Format 2 permits up to 4,000,000 entries and
512 GiB uncompressed. Both formats cap the manifest at 1 GiB and the
configuration at 64 MiB. The writer checks the completed ZIP headers before
replacing the destination. Highly compressible files that would exceed the
reader's ratio limit are stored uncompressed.

In format 2, a relative path containing a literal colon or backslash uses
`encoded-files/` followed by the unpadded URL-safe Base64 encoding of the
whole slash-delimited relative path. Only that canonical representation is
accepted for such paths. Raw ZIP names still reject colons, backslashes and
traversal. The decoded path must be local and representable on the target
system. Unsupported systems refuse the archive before replacing any data.
