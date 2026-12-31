# HTTP API

Everything the UI does goes through this API, and the desktop window uses exactly
the same endpoints as the browser. Base URL is the engine's own origin:
the URL in `engine.json` (a random loopback port unless `--addr` was set).

- All bodies are JSON unless stated otherwise; timestamps are RFC 3339 with
  milliseconds.
- **Same-origin only.** The server sends no CORS headers. Mutating `/api`
  requests and PTY upgrades accept a single loopback `Origin` matching the
  request transport and Host including port. A present empty header, multiple
  values or extra URL components return `403`. Clients may omit this header.
  PTY upgrades with no header require a loopback peer.
- Errors are `{"error": "..."}` with an optional `"code"`.
- Missing-record errors handled by the server use `code: "not_found"`; missing conversations checked by a thread route use `thread_not_found`. The JSON includes `request_id`, `method`, the matched `route` template and available record identity; `X-Request-ID` repeats that ID. The same ID is logged at WARN as `HTTP record not found` in `engine.log`, without request bodies, query strings or credentials. These client-action failures do not change a running turn into an error.

| status | meaning |
|---|---|
| `400` | malformed body, bad path, or a rejected value; `code: "workdir"` — a project's working directory is not an absolute path to an existing directory; `code: "graph_invalid"` a graph request was refused as malformed |
| `404` | no such conversation / turn / file / project / skill / unread steer / schedule / schedule run |
| `409` | `code: "restoring"` startup recovery has not finished;  `code: "update_busy"` a desktop update is installing or restarting; `code: "busy"` a turn is already running; `code: "idle"` nothing is waiting; `code: "no_steer"` Interrupt was asked with no unread steering; `code: "ask_mismatch"` that `ask_user` call is not the open questionnaire; `code: "nothing_to_compact"` compact had nothing to fold; `code: "conflict"` a stale memory write; `code: "graph_conflict"` a graph write carried a stale version; `code: "skipped_busy"` Run now skipped because the target conversation is already running or a fire is already claimed; `code: "remote_offline"` phone pairing is off or the hub is unreachable; `code: "exists"` copying a skill onto a name the destination already has; `code: "local"` or `"diverged"` pulling a skill would replace local edits |
| `429` | too many terminals are already open |
| `501` | the shell cannot do this (`reveal` / `open` when this process is not a loopback engine or the desktop app) |

## Desktop task continuation

`F-136` and `C-065`. Desktop/Web and paired phones use their ordinary
conversation send entry. For work on a task from another desktop, the manager
invokes `continue_desktop_task` with a `request` brief and receives the
sub-agent's bounded final result. The sub-agent searches the authenticated
source with its private `desktop_peer` operations and carries out the work
on the acting desktop.

- `takeover` uses the exact source desktop name or device ID, project name and
  task title. It returns source identities and the first bounded page of recent
  visible history. It refuses ambiguity and includes archived tasks.
- `devices`, `projects` and `tasks` help clarify the source. `tasks` takes a
  project ID, title query, archive filter, status and continuation cursor.
- `history` pages the source thread by sequence. A large event can be read by its
  event identity and continuation offset.
- `files` browses either the source task or project root. `pull` imports an exact
  relative path into the active local conversation after verifying the bytes.
  Each download belongs to the requesting device and source service instance.
  Reads accept byte offsets through EOF, return at most 36 KiB and verify every
  block touched. A replaced file or a changed requested block fails the read.
  After release, source restart or 24 hours, open a new transfer.
  Planning permits listing files. The specialist receives no `pull` option.
  A direct `pull` in that mode returns `denied` without importing a file.

## Voice

`F-148` / `C-048`. Voice is independent of chat turns and writes no audio files
or transcript events. Existing same-origin protection and startup admission
apply. All responses are `no-store`.

| endpoint | behavior |
|---|---|
| `POST /api/audio/transcriptions` | multipart `file`; returns `{ "text": "…" }` for insertion into an editable draft |
| `POST /api/audio/speech` | JSON `{ "text": "…", "language": "zh" }`, one bounded prose segment. Optional `language` accepts `zh` or `en`. An omitted or empty value uses the default voice. Returns audio bytes or PCM speech SSE with their MIME |
| `POST /api/audio/models` | JSON `{ "kind": "input" }` or `output`; discovers the configured voice service's models by capability |

For a conversation, send `thread_id` and the captured `provider_id` as query
parameters on synthesis and transcription. The engine resolves the current
conversation source from its own state, and stale client choices return `409`.
Requests without the conversation context use the voice settings. A voice
provider's `402` is returned as `speech_payment_required`; a `429` keeps its rate
limit category. `/api/meta.speech_by_source` publishes safe readiness and limits
by authorized account source, and carries no credential.

With `speech.output.format: pcm`, `/api/audio/speech` flushes audio as it arrives
instead of buffering the segment. The upstream request uses
`response_format: "pcm"` and `stream_format: "sse"` for a resolved gateway
account source; personal provider/custom services use `stream_format: "audio"`.
Responses are `audio/pcm`
(mono 24 kHz, signed 16-bit little-endian) or an upstream `text/event-stream`
containing OpenAI `speech.audio.delta` base64 audio and `speech.audio.done`.
A failure after headers terminates the HTTP stream; it is not a successful
partial audio file. Limits, configuration checks and cancellation remain active
until the response is closed. MP3/WAV and the PC-local phone RPC retain
complete-segment semantics.

`GET /api/settings` and `PUT /api/settings` include `speech.input`,
`speech.output` and `speech.limits`. Each direction has `enabled`, `source`
(`account`, `provider`, `custom`), `provider_id`, `base_url`, `model` and
direction-specific parameters. `enabled` controls LOCAL and personal services.
Fresh voice directions are off. For a resolved account model in Gateway mode, `gateway_disabled: true`
disables that direction. `false` follows model availability, and omitting the
field on PUT preserves its stored value. `speech.input.device_id` is optional; empty
uses the system microphone, and a non-empty value is that browser's audio
input id. Phones drop it and keep the phone microphone. `api_key` is write-only: omitted keeps the saved
key, an explicit empty string clears it; reads report `has_api_key`.
Functional bindings resolve each direction's model. Managed gateways supply
their enabled roles; editable accounts and LOCAL can select personal providers.
The request cannot supply a replacement upstream URL, key or model.
Personal output accepts `voice_zh` and `voice_en`. Empty clears the language
override and omitted fields preserve the saved value. For a Gateway model,
language voices live in `speech.gateway_parameters` under the existing model
scope. The upstream request receives the resolved `voice` field when applicable.

A version 1 speech catalog may provide `parameters.voice.profiles` keyed by
allowed voice ID. Each entry can supply a single-line `name` of up to 48
Unicode characters and/or a `gender` (`male`, `female`, `neutral`). These
optional display hints are scoped to this catalog. Unknown IDs and malformed
profiles are ignored. They do not grant a voice, enter saved preferences or
reach the upstream request. The PC preview uses the existing speech endpoint
with `language` omitted for the default row, `zh` for Chinese or `en` for English.

PC metadata and phone `speech_config`/catalog replies may report per-direction `user_disabled` to keep a paired phone from falling back to direct Gateway voice after a PC opt-out. They publish only a safe voice
snapshot: `execution` (`gateway`/`pc_local`), verified `gateway_origin` when
applicable, effective input/output `enabled`, `ready`, reason, model/label, parameters and
limits. Both `input` and `output` additionally publish their own `execution`
and, only for a resolved account source, `gateway_origin`. New phones prefer
that direction's fields. Unchanged Gateway defaults therefore send recognition
and spoken audio directly to that Gateway with the phone's own session; personal
PC bindings explicitly publish `pc_local` without an origin. Each direction in
an older snapshot without its own routing fields inherits the legacy global
route. Source identity, rather than equal model names or endpoint URLs, decides
the route. Personal output may expose `voice_zh` and `voice_en`. Gateway output
publishes scoped preferences in `output.audio.overrides`. No endpoint path,
API key or Host token is included.
If a valid parameter set expands beyond the sealed-frame budget, `speech_config`
returns `audio_config_limit`; ordinary metadata/catalog remain available with
`speech_error` and no voice snapshot. A live refusal or invalid new snapshot
revokes the previous executable phone cache rather than reusing stale settings.

For local execution only, the sealed phone link supports `put` with
`purpose:"audio"`, `audio_transcribe {audio_id,put_id}`,
`audio_speech {audio_id,text,language?}`, `audio_chunk {audio_id,offset}` and
`audio_cancel {audio_id}`. Upload and operation IDs match. Model operations
reply asynchronously in `audio`; chunks carry `audio_id,mime,size,offset,next,
data,more`, with base64 data and decoded-byte offsets. Zero offsets and the final
`more:false` remain explicit. Each raw chunk is at most 36 KiB. Cancel also
releases downloaded output and is idempotent. Gateway-mode PC relay requests
are refused: the phone uses its own Mobile token on `/v1/audio/*` directly.

Voice errors expose safe category codes, never upstream bodies or credentials.
Oversize input/output, an unavailable direction, upstream failure and cancellation
do not change the main chat's state or retry automatically.

## Composer drafts

`F-145` / `C-033`. Drafts belong to `thread:<thread_id>`,
`new:<project_id>`, or `new:home`. Thread/project owners must still exist.
All routes have the existing same-origin protection. A key is one URL path
segment (URL-encode it); files are private to that key.

| endpoint | behavior |
|---|---|
| `GET /api/composer/drafts/:key` | `{ "draft": snapshot }`; absent drafts return revision `0`, empty arrays and state `editing` |
| `PUT /api/composer/drafts/:key` | multipart snapshot and new file bytes, committed in one SQLite transaction; returns the next revision |
| `DELETE /api/composer/drafts/:key?revision=N` | compare-and-swap an empty snapshot; retains a newer tombstone revision |
| `GET /api/composer/drafts/:key/files/:file` | original bytes with attachment disposition, `no-store` and `nosniff`; missing or foreign files are `404` |

PUT has exactly one `snapshot` JSON form field:

```json
{
  "key": "new:home", "revision": 0,
  "selection": {"reasoning_effort": "high"},
  "text": "", "quotes": [{"id": "quote_id", "text": "quoted source", "note": "optional per-quote prompt"}],
  "files": [{"id": "file_id", "name": "notes.txt", "mime": "text/plain",
    "kind": "file", "size": 3, "last_modified": 123}],
  "state": "editing"
}
```

The optional boolean `planning_only` means this draft requires planning.
An absent field on an existing unmarked snapshot means no saved restriction.
PUT can set this flag. It cannot remove an existing one, even on an empty
edit. Check the returned revision and flag. DELETE clears both content and
scope under the expected revision. Sending is a separate operation. A client
must honor this field when retrying and carry it on the delivery request.
Earlier clients cannot enforce a field they do not read.

New drafts may include `selection` with optional string fields `provider_id`,
`model` and `reasoning_effort`. They share the text budget and revision with
the draft. A selection change preserves an existing `planning_only` restriction.
Before creating a thread, check the flag returned by the last save. A new
thread starts in direct mode and cannot receive a planning-only draft.
A thread-scoped draft rejects a selection. Set an existing
conversation's model through `PATCH /api/threads/:id`.

The encoded snapshot field is capped at 8 MiB, allowing JSON escapes for the
1 MiB original UTF-8 text budget; total multipart body is capped at attachment
bytes plus 9 MiB of metadata/framing. New files use `file.<id>` multipart fields. The original file name lives in the
snapshot. A WebKit filename may contain raw C0 controls or DEL in the part
header; those header bytes are replaced so the form can be read, and the
snapshot name and file bytes are stored unchanged. An upload that ends before
the file is complete returns `400` / `invalid_draft` and does not save.
An existing immutable ID references
already saved bytes and must not be uploaded again. Changing name, MIME, kind,
size or modification time requires a new ID. Referenced bytes must still exist
and match the recorded length in the save transaction; missing or truncated
storage rejects the save without advancing its revision. `state` is `editing`, `sending`,
or `uncertain`. A loaded `sending` snapshot is treated as uncertain: the client
does not automatically submit it. Only an acknowledged send clears its captured
snapshot; navigation cannot redirect it to another conversation. Editing a queued
message saves its complete draft before deleting the queue row. A failed delete
retains both copies and requires human review before resubmission.
The desktop composer rejects `/goal` and `/plan` with attachments or quotations
before starting a send: those actions accept only their text argument, so their
acknowledgement cannot clear the rest of a draft snapshot.

Per snapshot: text plus quotes (including per-quote notes) at most 1 MiB UTF-8; at most 32 quotes and 32
attachments, 256 MiB total; at most eight images of 8 MiB each. Images support
PNG/JPEG/GIF/WebP and their declared MIME must match the received bytes. New
image uploads must pass the same size and first-frame decode checks as sends. Oversized
or malformed drafts return `400` / `invalid_draft`; stale revisions return
`409` / `draft_conflict`; deleted owners return `404`. Other storage failures
return an error, never a successful save or an empty-draft fallback. The client
keeps its current draft visible and reports that persistence failed.

## Desktop recovery diagnostics

On macOS, `ready` requires the current double `requestAnimationFrame` response
and a valid `WKWebView` snapshot. A blank body in an available window sample
prevents readiness. The event cannot prove a nonblank frame was refreshed.
Native focus coordination likewise adds no HTTP phase or field. Its local
guard/activation logs cannot supply a `ready` or `recovered` acknowledgement.

`F-115` / `C-034`. `POST /api/desktop/recovery` accepts only a bounded diagnostic
record (8 KiB), containing `session_id`, `generation`, `attempt` (0–2), actual
`shell_pid`, this process's `engine_pid`, `phase`, RFC3339 `at`, optional `reason`
(256 bytes), `duration_ms`, and optional `thread_id` / `turn_id` (a turn always requires its thread).

Phases are `probe_failed`, `reloading`, `replacing`, `ready`, `recovered`,
`exhausted`, `replacement_failed`, `suspended`, and `resumed`. Unknown fields,
extra JSON records, invalid identities and mismatched turn ownership are rejected
with `400` / `invalid_desktop_recovery`. Valid attributed records are appended as
`desktop_recovery` events before broadcasting and appear in
`GET /api/trace/:turn` and the Trace Full log. Response `{ "persisted": true }`
means that event was stored. The UI keeps these diagnostic events in Trace Full
log without rendering their JSON as conversation text or inventing an agent. Without a turn, the optional thread must exist; metadata is logged and the response
is `{ "persisted": false }`; no turn or completion is invented. A failed storage
write returns an error and emits no successful live receipt.
The named SSE listener subscribes to this kind explicitly. Paired-phone watch
and replay retain its sequence as metadata without adding conversation blocks,
workers or task-state transitions; Earlier skips metadata-only history pages.

These records contain no draft text, attachment bytes, screenshots or tokens.
The native session also keeps a bounded 64 KiB local diagnostic journal under
`$ZWAI_HOME/diagnostics/desktop-<session>.jsonl` when the HTTP path is unavailable.
This endpoint reports interface recovery; it never restarts or completes work.

Before reload or replacement, `probe_failed` reports the last observed boundary:
`callback_missing`, `location_pending`, `snapshot_pending`, `snapshot_error`,
`snapshot_mismatch`, `presentation_blank`, or no pending probe.
`snapshot_mismatch` means the WebKit image lacked the current challenge
or enough opaque body content with contrast. `presentation_blank`
means the visible window's own image is one flat colour below its top control
band. A missed, hidden, or refused capture stays on the WebKit result and is
not this reason. These are observations, not proof of a
JavaScript/GPU cause. `duration_ms` is the age of the latest dispatched probe
when known, not a completed recovery duration. Native error text is excluded.
A successor waiting for its first paint sends bounded `probe_failed` records
for unresolved probes during the existing wait. These use the successor's own
PID and generation in the shared journal. A retry from the original window
reports the new probe's boundary as its `replacing` reason.
That retry probe's health deadline shares its dispatch timestamp with
`duration_ms`; a queued timer delivery cannot shorten the health interval.
Replacement errors distinguish `parent prelaunch`, `successor attach` and
`post-ready precommit`. An unreachable lease retains its error category and
reports only `transport` / `status` / `read` / `decode`, HTTP status and elapsed
time; URLs, response bodies and underlying error messages are excluded.
The native reporter remains asynchronous and bounded: enqueueing before reload
does not acknowledge durable storage before the document changes.

The renderer's internal `zwai:recovery-location` DOM notification is separate
from this HTTP endpoint. It carries no event detail or draft content; the native
bridge reads only the current thread/turn/project/draft-key attribution and binds
it to the current session/generation. Location updates preserve selection while
the page initializes, but do not acknowledge paint health or renew recovery
deadlines. This does not add a public API phase, route or request field (Issue #110).

## Desktop update

### `GET /api/update`

The macOS and Windows desktop windows use this to check for newer builds. `?fresh=1` skips the six-hour memory cache (Check for updates).
The desktop checks at launch and every six hours. Focus, becoming visible,
and going online trigger a due check; repeated events within a successful
check's six-hour window do not poll again. Background errors stay quiet;
manual errors are visible and can be retried, while unsupported builds show a
closable neutral notice. Other systems, and a build whose version is not
`x.y.z`, do not call GitHub.

```json
{
  "status": "available",
  "current": "1.2.3",
  "offer": {
    "version": "1.2.4",
    "page_url": "https://github.com/LubyRuffy/eino-swarm/releases/tag/v1.2.4",
    "asset_url": "https://github.com/LubyRuffy/eino-swarm/releases/download/v1.2.4/zwai-1.2.4-darwin-arm64.zip",
    "asset_name": "zwai-1.2.4-darwin-arm64.zip"
  }
}
```

`status` is `available`, `current`, `restarting`, `pending`, `unsupported`, or `error`.
After an accepted launch, the outgoing Mac or Windows engine returns `restarting`
with its running version and no offer. This includes an update started
from a phone. Only the successor can confirm completion. `reason` is set
to `development` when an unversioned desktop build returns `unsupported`.
A temporary macOS bundle returns `unsupported` with reason `temporary_mac_app`,
the running version and no offer, before reading the release cache or feed.
`message` can explain an error or unsupported build. A newer latest release
without a matching package triggers a search of public, stable releases for the
newest compatible version. `current` means there is no newer matching package.

macOS offers `zwai-<version>-darwin-<arch>.zip`. Windows offers
`zwai-<version>-windows-<arch>.zip` for the running process (amd64 or arm64).
The release tag, file name and GitHub download URL must agree. The native
Windows window can install an official asset with a valid SHA-256 digest.
Legacy manual offers carry `download_only: true`. An explicit click opens
that ZIP in the system browser. [Paired host updates](#paired-host-updates) use
the encrypted connection and their own confirmation and status operations.

### `POST /api/update`

```json
{ "version": "1.2.4" }
```

An eligible Windows install is available through a loopback desktop engine.
It uses the same local-origin trust model as Mac. Windows checks and progress
return `unsupported` and `idle` respectively outside the local desktop
engine boundary. An install request outside that boundary receives `403`.
Windows requires the version previously offered by the desktop check. The engine
rechecks the version, official asset identity and digest before downloading.
The installer protects the verified archive and executable through launch,
and the successor confirms the installed executable identity after recovery.
Temporary Mac copies reject even a previously confirmed offer
with `409` and `code: "temporary_mac_app"` before taking the bundle lock.
The client shows reopening instructions and removes the install retry.
The Mac installer replaces `zwai.app` and closes registered old desktop
windows after launch. The Windows installer replaces `zwai.exe` and uses the
existing engine handoff to retire old windows. The launch command creates
a new instance with the same absolute data directory and offline mode. If
that command fails, the previous app is restored and old windows stay open.
`200` is `{ "status": "restarting" }` and confirms native launch acceptance.
Windows returns `restart_version` for the installed version. The successor
confirms readiness through the existing engine handoff and restore.
Parallel desktop and paired installs for the same application target return `409` with `code: "update_busy"`,
including requests through different engine data directories. The lock remains
held while restarting and until the old engine exits; failed installation or
launch/rollback releases it for retry. Different installations are independent.
Release metadata requests have a 30-second total timeout. Installer downloads
have a separate 30-minute total timeout and a 30-second response-header limit;
cancelling the installation request can end either earlier.
`409` is `{ "error": "..." }` when there is nothing to install or the
swap failed. `501` when this process has no updater. `400` when the body
is not JSON.

### `GET /api/update/progress`

Reads this engine's current installation snapshot without starting an update
check or installation. When opening a cached desktop offer or resolving a busy
install response, the desktop reads this snapshot to check for a restart
initiated elsewhere. While `POST /api/update` is pending, the desktop polls
the snapshot to display progress.

```json
{
  "stage": "downloading",
  "version": "1.2.4",
  "downloaded_bytes": 5242880,
  "total_bytes": 20971520
}
```

`stage` is `idle`, `checking`, `downloading`, `installing`, `restarting`,
`pending`, or `error`. `version` identifies the attempted version when known.
`error` explains a failed attempt or a changed Windows target. Both byte counts are always present. `total_bytes: 0`
means the response did not supply a known size; the UI then shows downloaded
bytes without inventing a percentage. `installing` follows a completed download;
`restarting` means launch acceptance. For a Windows desktop update, progress
and `GET /api/update` include `restart_version` during the receipt's one-minute
wait and report `pending` if the outgoing engine still serves requests when
that wait expires. A reloaded window can display the same state. The user can
open the installed executable with the original startup arguments. The lock
stays held and a later successor can still complete the handoff.

The pending POST's result remains authoritative. A failed progress read does
not mean installation failed. The desktop cancels a progress read after five
seconds and continues polling; this does not cancel the installation POST.
A POST failure leaves its confirmed version
available for direct installation retry. A process without a progress reporter
returns `200` with `stage: "idle"` and zero byte counts; it does not start a check.

### Paired host updates

These are encrypted Pairlink operations for the current relay binding. Paired
metadata advertises `host_version` and `host_update_supported`. A compatible
installed Mac or Windows desktop engine or a verified Linux boot supervisor
can offer updates. Versions on these links use numeric triples without a tag prefix.

| Operation | Request fields | Response |
|---|---|---|
| `host_update_check` | Optional `fresh` to bypass the host cache | `host_update_offer` with `status`, current version and candidate version if available |
| `host_update_start` | Confirmed `version`, a UUID `operation_id`, and `host_update_verify: true` | A durable `host_update` receipt or an actionable refusal |
| `host_update_status` | `operation_id`, optionally echo `host_update_challenge` | The attempt's receipt, version and startup state. A quarantined trial challenges the initiating phone |

The receipt includes the operation ID, version, stage and measured download
bytes. Stages are `checking`, `downloading`, `installing`, `saving`,
`restarting`, `restoring`, `completed`, `failed` and `pending`.
The same operation ID and version replay the original attempt. A competing
installation can return `update_busy`. `not_found` means no receipt exists
for that ID. Reconnecting never schedules another install.
Success requires `completed`, the target `host_version` and `startup: "ready"`
on the same binding. The host obtains the official URL and digest itself.
The phone cannot select an executable, download URL, path or window PID.

**macOS** shares the desktop installer. A successful launch request means
`restarting`. The new engine checks the installed executable's identity
and its recovery state before returning `completed`. The identity stays in
the private receipt. If the old engine is still serving after one minute,
`pending` advises opening the updated app. There is no trial challenge.

**Windows** exposes only the version from a compatible release with a SHA-256
digest. Starting the operation rechecks the confirmed offer. The host verifies
the ZIP, GUI executable, architecture and version before replacing `zwai.exe`.
The local `download_only` flag stays on the desktop HTTP API. As on Mac,
`restarting` waits for the matching installed image to be ready. A delayed
restart can return `pending` with instructions to reopen the updated app.
There is no trial challenge.

**Linux** requires the initiating phone to echo the challenge for its
confirmed operation and target version. The supervisor uses that round trip
to decide whether to promote the trial. Losing the phone or missing the
deadline leaves the previous version active.

## Meta

### `GET /api/meta`

Client startup metadata. During recovery, clients poll it until `startup` is `ready`.

```json
{
  "version": "dev",
  "timezone": "America/New_York",
  "startup": "restoring",
  "restore": {"completed": 1, "total": 3},
  "mode": "engine",
  "mock": false,
  "configured": true,
  "default_provider": "default",
  "account_models": {"state": "signed_out", "models": 0},
  "reasoning_levels": ["none", "low", "medium", "high"],
  "data_dir": "/Users/me/.zwai-swarm",
  "data_generation": 0,
  "projects_revision": "95d81ad38210b46b",
  "capabilities": { "reveal": false, "open_url": false, "memory": true, "restart_handoff": true },
  "swarm": { "max_concurrent": 6, "agent_timeout_seconds": 3600,
             "max_turns": 200, "manager_max_iterations": 200,
             "progress_interval_seconds": 5, "delta_coalesce_ms": 50,
             "auto_title": true, "composer_predictions": false, "graph": true,
             "selection_translation": false,
             "title_provider": "", "title_model": "",
             "compact_provider": "", "compact_model": "",
             "context_char_budget": 80000, "compact_keep_messages": 6,
             "auto_compact_tokens": 80000, "compact_output_reserve": 8192,
             "max_completion_tokens": 64000,
             "goal_max_auto_turns": 12,
             "goal_session_max_iterations": 40, "goal_auto_compact_percent": 80,
             "schedule_min_interval_seconds": 30, "schedule_tick_ms": 1000,
             "schedule_max_active": 32, "policy_reasoning_effort": "",
             "schedule_answer_check": true, "schedule_answer_model": "chat"},
  "product_mode": "fofa",
  "locale": "system",
  "ui": {"locale": "system", "font": "system", "ui_font_size": "medium",
         "content_font": "ui", "font_size": "ui", "code_font": "mono",
         "code_font_size": "content", "content_width": "comfortable",
         "transcript_mode": "user", "palette": "zwai", "welcome_dismissed": false},
  "clients": [{"id": "pc_ab12", "surface": "desktop", "pid": 4242}]
}
```

`timezone` describes the engine's local clock used by calendar schedules.
It is an IANA timezone name when identifiable. Otherwise it is the current
offset in `UTC±HH:MM` form, with no future DST rules implied. Older engines
may omit the field.

`configured` is true when a model can answer: the offline provider, a configured
provider with a usable endpoint, **or** a signed-in server account whose models
are ready. `product_mode` is `fofa` or `local`; see `PUT /api/settings`.
`default_provider` is the provider id a new conversation uses. It follows the
scoped conversation binding or the selected default source. In LOCAL with the
account source selected, it prefers the available original Gateway chat
catalog. `account_models` is what the local UI may know about
the signed-in server account's model access; it never carries a credential or an
endpoint:

| `state` | meaning |
|---|---|
| `signed_out` | no device login on this machine |
| `pending` | signed in; the model catalog has not been read yet |
| `ready` | the catalog was read (`models` is the total count). `kinds` counts `chat`, `unclassified`, `embedding`, `ocr`, `decisions`, `transcription`, `speech`, `image` and `other`; `embedding_models`, `transcription_models` and `speech_models` list their respective model names. `source_id` is the runtime `gateway:<32 hex>` id. Conversation rows in `GET /api/models` are the `chat` and unclassified names. When the server publishes fixed roles, `roles` is the read-only list `{id,enabled,label}` and a FOFA install uses those names instead of the catalog. The list may include `transcription`, `speech`, `image` and `translation`. Voice uses `transcription` and `speech` when separately enabled in Settings → Models; see `F-148` / `C-048`. Image generation uses the authorized `image` role and the `images` endpoint. `image_models` lists typed image names. An enabled `translation` role posts Chat Completions JSON to the account base `/translations`; an enabled `title` role posts conversation and schedule naming to `/naming`. While those roles are off, selection translation keeps the conversation model and naming follows `conversation`; retired `naming` is ignored. An old server omits `roles` or returns only the first six, eight or nine roles. LOCAL ignores the field. The account card omits the `decisions` count and role |
| `no_access` | signed in but the account may not use the model API |
| `unavailable` | signed in but the catalog could not be used; `reason` is one of `rejected`, `unsupported`, `network`, `gateway`, `unsafe_response`, `no_models` |

When the server's bootstrap includes `models.profile`, `account_models.profile`
is present. It carries compatibility `presentation` (`official`), `instruction`
(true when the server supplied guidance), and, only when a workspace allowlist
was supplied, `restrict_tools: true` plus the allowed tool names. The guidance
text itself is not in this object. `official` is the default. `label` is then
the server's display name, and `models` counts the one official row rather
than the hidden catalog. See [F-172](FEATURES.md#f-172-official-model-profile).

`label`, `username`, `display_name` and `avatar_url` are present once known.
`avatar_url` is a public http(s) image address on `fofa.info`, `nosec.org`, `baimaohui.net`, or a subdomain of one of those roots,
with no userinfo or fragment.
It is omitted when the server has no safe address. The catalog is
refreshed after sign-in/out and periodically; a reload that does not change the
account does not refetch it. The offline provider (`--mock`) never reaches a
network, so it always reports `signed_out`.

`startup` is `restoring` while the serving process restores conversation state,
then `ready`. `restore.total` counts conversations selected for recovery or
lifecycle reconciliation. `restore.completed` counts those already processed,
including failed attempts. A settled conversation is excluded. Before the
selection is available, the counters are zero. Optional
`restore.failed` counts individual conversations that could not be restored;
running and parked failures both count, with `engine_restore.phase: "failed"`
and their original cause retained in the original-turn Trace and engine log.
They do not terminate the serving engine or claim the failed workers resumed.
Ready clients retain a static failure warning while other work remains usable. HTTP reads,
event streams, presence, composer draft storage, read receipts and Stop remain
available. Other state changes return `409` with `code: "restoring"`; clients keep
unsent input and do not automatically retry a send. The schedule-create form
also closes only after a successful acknowledgement and retains inputs on refusal. Recovery finishes before the
scheduler starts. The paired-phone read-only `meta` RPC returns the same `startup`
and `restore` fields; mutating requests reject `code: "restoring"` before changing state.

`data_generation` is a monotonic count of committed restores. It is `0` before
the first one. Desktop and web reload when it changes. A phone poll that sees
a new value for the same host drops its loaded conversation list and reads
page one again. The first value it sees is only a baseline.

`projects_revision` is an opaque equality token for project management writes.
It changes on engine startup and after project creation, settings changes,
deletion or reordering through project management. Desktop and web re-read
`GET /api/projects` when the token differs from the one they last applied.

`mode` is `engine` for the shared process. Older notes that said `web` or
`desktop` described a process that was itself the window; shells now attach
to one engine. `clients` lists shells holding a presence connection
(`desktop`, `web`, `tui`). A reserve that never connects is absent. The
app menu (the `…` at the bottom of the icon rail) names them when two or more are connected. `configured` is false until a default provider has
a base URL and a model name — the UI shows a setup banner until then. `mock` is
true when running on the scripted offline provider. `reasoning_levels` is the
ordered set of explicit thinking levels this host understands. The empty default
is rendered as "Default". Current composers also use the selected model's
`reasoning_efforts` from `GET /api/models`. `models_revision` is an engine-local
revision for that catalog, shared with its listing response. `capabilities.memory` mirrors
`memory.enabled`: the UI disables a project's memory switch when the whole
install has memory off, rather than offering something that will not happen.
`capabilities.open_url` is true for a desktop window and for an engine bound
to loopback. The desktop shell calls `POST /api/open`. A browser tab on that
engine does not: it opens a new window, because one process serves both.
`capabilities.reveal` follows the same rule. A non-loopback bind has neither.
`locale` is `system`, `en` or `zh` — the chrome language from `ui.locale`. The UI applies it
on boot without writing it back. `ui` is the rest of the chrome: `font`
(`system` / `serif` / `mono`), `ui_font_size` (`small` / `medium` / `large`;
chrome and directory density),
`content_font` (`ui` / `system` / `serif` / `mono`), `font_size` (`ui` /
`small` / `medium` / `large`; conversation body, `ui` matches chrome),
`code_font` / `code_font_size`,
`content_width` (`comfortable` / `full`), `transcript_mode` (`user` /
`developer`; `user` shows live thoughts and tools inline while running, then
folds completed turn process rows under elapsed time, whereas `developer` keeps
every thought and tool row ungrouped), and
`palette` (`zwai` / `fofa`; named color set, each with light and dark), and
`theme` (`light` / `dark` / `system`; absent until a window records one).
`locale` is also at the top level so
an older client that only reads that field still pins the dictionary.

## Presence

A shell counts as connected only while it holds the GET open. The engine
uses that list, not a writer lock, to decide when it may exit.

### `POST /api/presence`

```json
{ "surface": "tui", "pid": 4242 }
```

`surface` is `desktop`, `web`, or `tui`. Anything else is `400`. The
response is `{ "id": "pc_…" }`. `pid` may be omitted or zero; negative values and values above 2147483647 are `400`, so a native signal cannot become a process-group signal after integer conversion.
The native desktop launcher reserves with its actual process ID and holds the
GET before opening the window. Its URL includes `?shell=desktop&pid=…&presence=pc_…`;
the frontend leaves that native-owned connection alone, including on reload.
This is the initial handoff id: native recovery from a dropped stream reserves
a new id with the same PID on the same engine. The window URL stays unchanged.
Older desktop URLs without a valid presence id still reserve from the frontend
and send the positive `pid` query value. Web presence does not send a native PID
and ignores the desktop presence query. The query is lifecycle information,
not authentication or permission.

### `GET /api/presence/:id`

Server-sent events. The first frame is a comment (`: held`). Later frames
are `: ping`. The connection stays open until the client drops or another
GET for the same id replaces it (an EventSource reconnect). An unknown id
is `404`. Dropping the socket removes the client from `GET /api/meta`.
Once idle shutdown commits, both presence POST and GET return `503` with
`{"code":"engine_stopping","error":"…"}`. The final idle decision and
presence attachment are serialized. The final decision also rechecks active
managers, parked workers and restart ownership through `Engine.ActiveWork`, so
a successful held connection cannot be
admitted after that decision. Other `404`/validation/network errors keep their
own classifications; the launcher does not treat them as permission to replace
a live holder. The launcher retains the validated lease identity through its
initial handshake; a replacement PID or startup record at the same URL requires
the same complete identity check before another attachment.
An acknowledged desktop stream that ends is recovered by its native owner,
with at most three consecutive reserve/acknowledge attempts. A stream stable
for an idle grace renews the budget; short acknowledgements do not. Exhaustion
records the connection cause through the desktop logger before requesting native
Quit. Native termination may bypass the Go return path; if Run returns, its typed
cause is retained. An early failure returns without opening the native window.
Normal presence release does not report a terminal failure. No path replaces the
engine or changes the frontend's presence ownership.

## Conversation export and sharing (`F-423`, `C-066`)

These local endpoints require a loopback peer and host, reject foreign origins
and cross-site requests, and set `Cache-Control: no-store`. Submit a single
`application/json` object, at most 512 KiB, with no extra, repeated, case-aliased
or null fields. POST and DELETE follow the regular startup and backup gates.

| Request | Input and response |
| --- | --- |
| `GET /api/threads/:id/export` | Returns `{title,messages:[{role,text}],revision}` from a consistent saved snapshot. Roles are `user` and `assistant`. The revision is opaque and specific to this thread and content. |
| `POST /api/threads/:id/export` | Send `revision`, a nonempty strictly increasing array of zero-based `indices`, optional `hide_title` (defaults to false), `format` (`pdf` or `markdown`) and `locale` (`en` or `zh`). Returns an attachment of type `application/pdf` or `text/markdown; charset=utf-8`. No destination path is accepted. |
| `GET /api/conversation-shares` | Returns `{origin,username,display_name?,account,shares}`. The opaque account binding protects an action against a change of origin, login or device. The list contains management `id`, `title`, `created_at` and `expires_at`. Times use RFC 3339. No link credentials are returned. |
| `POST /api/threads/:id/shares` | Send the preview `revision` and `indices`, an explicit boolean `hide_title`, `account`, `expires_in_days` (1, 7 or 30) and `confirmed:true`. 201 returns the management fields plus `url`, only once. |
| `DELETE /api/conversation-shares/:share` | Send `{"account":"<binding>"}` for the management ID. Acknowledged revocation returns 204. |

An empty or invalid selection returns 400 `invalid_selection`. A stale preview
returns 409 `export_changed`. Re-read the preview and ask the person to select
again. The local source limits are 50,000 eligible events and 32 MiB of their
text. An oversized source or a PDF exceeding 1,000 pages returns 413
`export_too_large`. A missing thread returns 404.

The engine reads the current desktop credential privately. It verifies the
bootstrap owner and host and discovers `conversation_sharing` v1 from the
same-origin `/client/models/v1/capabilities` response. Only the supported
`/client/desktop/v1/shares` management path and `/share` viewer are accepted.
No redirects are followed. Only a confirmed create forwards selected prose
and the optional title, with the lifetime and confirmation. Gateway v1 allows
20 active links per account, a 1,024-byte title, 10,000 messages and a 2 MiB
request. Each read link ends in `/share#<32-character base64url code>`. The
public page sends the code to `POST /share/read` on its own origin, separately
from the authenticated management API.

| Sharing refusal | Action |
| --- | --- |
| 400 `share_request` or 413 `share_size` | Correct the selection or choose a local file. |
| 409 `share_login`, `share_changed` or `share_limit` | Sign in, review the account and its links, or revoke an old grant. |
| 501 `share_unsupported` | Use local export with this gateway. |
| 502 `share_unavailable` or `share_uncertain` | Refresh the active list. A lost creation response may have left an active grant. Never automatically retry publication. |

## Backup and restore (`F-422`, `C-044`)

A backup is a zip named `*.zwai-backup` with `manifest.json`. The same package
serves the settings page, these routes, and `zwai backup` / `zwai restore`.
The create, preview and restore POST routes accept `?summary=1` to return
`sha256: null` in the JSON manifest while retaining all checksums in the
archive. The UI and CLI use this for large indexes. [Format 2](DATA_MODEL.md#backup-archive)
supports large or specially named trees. Raw preview and restore uploads
remain limited to 64 GiB. Use a local path for larger files.

### `POST /api/backup`

```json
{ "kind": "full", "omit_secrets": false, "skip_active": false, "output": "/Users/me/zwai.zwai-backup" }
```

`kind` is `full` or `project`. A project backup also sends `project_id`.
`omit_secrets` writes provider API keys and MCP `env` / `headers` empty and
leaves `remote/` out. `skip_active` leaves out conversations that are still
running: their rows, and the `inputs/`, `plans/` and `workspaces/` directory
named with that conversation's id. The manifest then lists `omitted_threads`
(`id`, `title`, `reason`). Those conversations keep running on this machine.
A later full restore of this file does not bring them back. Shared project
directories are still copied and may be mid-write. A symbolic link inside a
copied directory is left out of the archive. The request does not follow the
link and does not store it. `skipped_symlinks` in the manifest is the number
left out, and the field is omitted when that number is zero. A streamed
response also sends `X-Zwai-Skipped-Symlinks` when the number is greater than
zero. Named pipes, sockets and device nodes inside the tree are skipped
separately. A positive count appears in `skipped_special_files` and on
downloads in `X-Zwai-Skipped-Special-Files`. If a copied category directory
(`inputs`, `plans`, `workspaces`, `library`, `projects`, or `remote`) is itself
a link or another non-directory, the request
fails with `400` `backup_invalid` and writes nothing. An empty `output` streams
the zip as `attachment; filename="zwai.zwai-backup"`. A path is written by the
engine, mode `0600`, and must be an absolute file outside the data directory.

`skip_unreadable` defaults to false. When true, an open denied for a regular
file under `workspaces/<thread>/` or `projects/<project>/workspace/` records
its relative path in `skipped_unreadable` and continues. A nonempty list
selects format 2 and adds a count in `X-Zwai-Skipped-Unreadable` on downloads.
Errors listing directories, opening other inputs or reading any opened file
remain fatal.

Without `skip_active`, a running or finalizing conversation returns `409` `backup_busy`
with `skippable: true` and `active` (the same `id`, `title`, `reason` fields).
Nothing is written. A conversation stays active while it commits its final
turn row, even after its live runtime becomes idle. An explicit
`skip_active` can omit it. Restore does not accept `skip_active`.

While a backup or restore is running, the settings page reads
`GET /api/backup/progress`. The response is `{ "running": false }` when
nothing is transferring. During a transfer it is:

```json
{ "running": true, "phase": "archive", "done": 4096, "total": 8192 }
```

`phase` is `snapshot` (database copy; `total` is 0), `files` (`done` is the
number of files read), `archive` (`done` and `total` are uncompressed bytes),
or `restore`. A missed poll does not change the transfer. The route stays
readable while the transfer holds the data directory.

### `POST /api/backup/preview`

JSON `{ "path": "/Users/me/zwai.zwai-backup" }`, or a raw
`application/octet-stream` body. The response is a report and changes nothing:

```json
{
  "manifest": { "format": 1, "kind": "project", "includes_secrets": false,
                "counts": { "projects": 1, "threads": 2, "messages": 0, "turns": 0, "schedules": 0 },
                "external_workdirs": [{ "project_id": "pj_ab12", "path": "/work" }] },
  "conflicts": [],
  "action": "add-project"
}
```

`action` is `replace-all`, `add-project`, `replace-project`, or `blocked`.

### `POST /api/backup/restore`

JSON `{ "path": "…", "confirm": true, "replace": false, "replace_project": false }`,
or the same flags as a query on an `application/octet-stream` body
(`confirm=1`, `replace=1`, `replace_project=1`). A full restore without
`replace` returns `400` `confirmation_required`. Replacing one project needs
`replace_project`. Adding a project needs only `confirm`.

| status | code | meaning |
|---|---|---|
| 409 | `backup_busy` | a task is running, or another backup, restore, or restart has not finished. A backup response may set `skippable` and `active` so the caller can retry with `skip_active` |
| 409 | `backup_conflict` | an identity belongs to other data; `conflicts` lists `table`, `id`, and `owner` |
| 400 | `confirmation_required` | a full restore was not explicitly confirmed |
| 400 | `backup_invalid` | the archive or the path cannot be used |
| 404 | | the named project does not exist |

A successful restore returns the manifest and increments `data_generation`.

## Settings, models and tools

### `GET /api/settings`

Returns the editable configuration. **The API key is never returned**: each
provider carries `has_api_key` and `ready` instead.

```json
{"settings": {
  "server": {"addr": "127.0.0.1:8787", "open_browser": true},
  "model_timeouts": {"first_byte_timeout_seconds": 0, "stream_idle_timeout_seconds": 0},
  "models": {"default": "default", "default_source": "provider", "providers": [
    {"id": "default", "label": "", "base_url": "https://endpoint/v1",
     "model": "some-model", "catalog": ["some-model", "other-model"],
     "api_mode": "", "builtin_tools": [],
     "timeout_seconds": 300, "first_byte_timeout_seconds": 30,
     "context_window": 0, "model_context": {},
     "has_api_key": true, "ready": true, "enabled": true}
  ]},
  "swarm": {"max_concurrent": 6, "agent_timeout_seconds": 3600,
            "max_turns": 200, "manager_max_iterations": 200,
            "progress_interval_seconds": 5, "delta_coalesce_ms": 50,
            "auto_title": true, "composer_predictions": false, "graph": true,
            "selection_translation": false,
            "title_provider": "", "title_model": "",
            "compact_provider": "", "compact_model": "",
            "context_char_budget": 80000, "compact_keep_messages": 6,
            "auto_compact_tokens": 80000, "compact_output_reserve": 8192,
            "max_completion_tokens": 64000,
            "goal_max_auto_turns": 12,
            "goal_session_max_iterations": 40, "goal_auto_compact_percent": 80,
            "schedule_min_interval_seconds": 30, "schedule_tick_ms": 1000,
            "schedule_max_active": 32, "policy_reasoning_effort": "",
            "schedule_answer_check": true, "schedule_answer_model": "chat"},
  "tools": {"disabled": [], "enabled": [], "web_search_max_results": 8,
            "web_execution": "auto",
            "result_max_chars": 40000,
            "proxy": {"http": "", "https": "", "no_proxy": ""}},
  "memory": {"enabled": true, "auto_review": true, "auto_dream": true,
             "relevant_context": true,
             "char_limit": 2200, "entry_max": 360, "review_max_iterations": 8,
             "review_reasoning_effort": "",
             "skills_index_max": 50, "notifications": "on"},
  "personality": {"instructions": ""},
  "log": {"level": "info"},
  "ui": {"locale": "system", "font": "system", "ui_font_size": "medium",
           "content_font": "ui", "font_size": "ui", "code_font": "mono",
           "code_font_size": "content", "content_width": "comfortable",
           "transcript_mode": "user", "palette": "zwai"},
  "remote": {"enabled": false, "hub_url": "", "thread_limit": 5,
             "summary_chars": 280, "open_turns": 6, "event_chars": 4000,
             "watch_events": 80, "keep_awake": true},
  "search": {"embedding": false, "embedding_provider": "", "embedding_model": ""},
  "clients": {"enabled": false, "claude_dir": "", "codex_dir": "", "cursor_dir": "",
              "recent_days": 3, "running_stale_seconds": 90}
}}
```

`memory.review_deduplicate_feedback` appears as `true` when the experiment is
enabled and is omitted otherwise. A `PUT /api/settings` request that supplies
`memory` replaces that section. Include the flag to keep the experiment on.
`memory.auto_dream` defaults to `true`. An explicit `false` disables automatic
skill verification. Omitting `auto_dream` from a `PUT` preserves the saved choice.
`memory.relevant_context` defaults to `true`. An explicit `false` persists
across restarts. Omitting it from a `PUT` preserves the saved choice. See [Memory settings](CONFIG.md#memory) for prompt cost
and the data selected when enabled.

### Legacy local agent task endpoints

`GET /api/clients` and its legacy `before` query return
`{"enabled":false,"tools":[]}`. `GET /api/clients/task?id=…` returns 404 for
valid requests. Malformed parameters still return 400. These endpoints
perform no filesystem scans or transcript reads. Settings reads report
`clients.enabled: false`, and Settings writes normalize it to false.

### `PUT /api/settings`

Every top-level section is optional; omitted sections keep their current value.
The file is rewritten atomically and the model pool is invalidated, so the next
turn uses the new endpoint without a restart. `swarm.max_concurrent` accepts
integers of at least 1. Omission or null preserves the current cap. A value
outside that range or a non-integer returns HTTP 400 before any settings are
saved. The cap is pushed onto every live or parked registry in this process.
`spawn_agent` and `resume_agent` refuse past the new cap. Workers already
queued by a programmatic spawn start as soon as a slot opens. Lowering the
cap stops the newest holders until the number of running workers fits.
A language-only write is
`{"ui":{"locale":"zh"}}` and must not wipe swarm, models, the typeface, or the
conversation column. Unknown locale values become `system`; unknown `font` /
`ui_font_size` / `font_size` / `content_width` / `transcript_mode` / `palette` become `system` / `medium` /
`medium` / `comfortable` / `user` / `zwai`. `content_font` blank is `ui`; `code_font` blank is `mono`.
Omitted ui fields keep what is stored, so a language PUT cannot reset the
typeface. The app sends only the ui field an action changed (`{"ui":{"theme":"dark"}}`
for the theme toggle), so two windows on one engine do not undo each other's
chrome. Unknown `theme` values become `system`; an omitted `theme` keeps the
stored one. `"theme_if_unset": true` stores `theme` only while config.yaml has
none and the reply carries the theme that was kept; a window uses it to carry
over a light / dark choice from `localStorage` without overwriting one another
window saved. A PUT whose only section is `ui` does not reload phone pairing or
search, so changing chrome keeps a paired phone connected and a pending device
login open.

`product.mode` is `fofa` or `local`. Omitting `product` keeps the stored value.
`fofa` and an empty mode are the default and are not written into the file.
`local` is written. Any other value returns `400` with `invalid_product_mode`.
`GET /api/meta` reports the resolved value as `product_mode` (`fofa` or `local`).
`GET /api/settings` does the same under `product.mode`. Both meta and settings
also publish `model_policy: {mode, configurable, ready, scope, defaults?, bindings?,
roles?, functional_catalogs?}`. Its client-facing `mode` is `local` or `gateway`.
`functional_catalogs` lists each signed-in catalog's embedding, transcription and
speech names with that catalog's provider id, label and `catalog_group`. Those
names are absent from `GET /api/models`. The Settings rows for those three
functions use this list and still hide a source that has not authorized the
function. An older response without the field keeps the single
`account_models.kinds` list. The desktop UI exposes mode switching through the
account portrait's triple-click debug entry, which opens a confirmation that
names the target mode. Confirming sends `local` or `fofa` to `PUT /api/settings`.
A running turn or worker keeps the model it already opened and does not block
the change. A chat, speech, or decision call that has started
holds admission until it finishes, and the change returns the existing busy
error during that call. Semantic indexing resolves its source and then
continues; the backfill started by a mode save does not keep the next switch
waiting. Backup, restore and restart also return that error. Later model
requests use the new source.

An ordinary gateway permits provider edits, discovery and functional overrides.
A managed preset or a gateway without a ready model source refuses model writes
and discovery with `403 custom_models_disabled`; LOCAL allows personal configuration.
Managed Settings reads strip personal model/endpoint choices; unrelated saves keep
those hidden selections. Explicit conversation, worker, typed and project model
choices are validated against the preset. Historical choices remain stored but
execute with the managed preset. A LOCAL request can retain the signed-in account,
while ignoring its source, roles and profile.

`models.bindings` in Settings is the current scope's role-to-`{provider_id,model}`
map. A PUT replaces that map without requiring `providers`; `{}` restores defaults.
Other scope maps are preserved privately. Roles are `conversation`, `title`,
`compact`, `translation`, `image`, `embedding`, `transcription`, `speech`, `ocr` and `decisions`. Image generation has no client adapter. Its Settings row uses the same selector as the other functions and says a saved choice is kept until that call exists. The LOCAL selector groups authorized gateway, third-party and personal models. Unset
bindings follow updated gateway defaults; explicit bindings keep their selection.
For `embedding` only, `{ "provider_id": "", "model": "" }` explicitly disables
semantic search, overriding both a gateway default and a legacy search pin.
A partially empty reference is invalid.
Saved gateway scopes separate origin/source/account owner and survive token renewal.
`models.default_source` chooses the source when the scope has no conversation
binding. `account_model` is the legacy selection within the Gateway-mode
account catalog. An editable Gateway binding save clears that pin and resets
`default_source` to `account`. `account_presentation`
remains validated as `official`/`full` for compatibility and cannot unlock a preset.
Gateway catalogs/credentials never become persisted providers; scoped references
may name a runtime `gateway:` source, while `models.providers` rejects that prefix.

Gateway work admission requires account state `ready`; `signed_out`, `pending`,
`no_access` and `unavailable` return `403 login_required` for new work. Stop and
answer remain available. `--mock` and a server without an account component retain
the existing test/library bypass. `ui.welcome_dismissed` keeps its omitted-field
semantics, so an unrelated save cannot re-open the welcome.

Within a supplied `swarm` section, omitted `agent_timeout_seconds` preserves the
latest stored value. Within a supplied provider row, omitted `timeout_seconds`
and `first_byte_timeout_seconds` preserve that provider's latest values by ID;
a new provider receives the normal defaults. Explicit timeout fields retain
the existing replacement/normalization rules. Desktop autosave submits changed
sections and omits unchanged timeouts, so an unrelated local edit or catalog
refresh cannot restore stale values over a concurrent phone save. Other section
fields retain their existing replacement rules. Persistence failure leaves the
live configuration and provider caches unchanged. Worker limit updates affect
subsequent lifetimes, preserving current deadlines and watchdog failure counts.

`search` is conversation search. Keyword indexing (FTS5) is always on.
The functional `embedding` binding (or current gateway default) is the primary
selection. When none is supplied, legacy `search.embedding_model` is used. A named
model automatically enables semantic ranking and a background backfill; removing
the model disables it. `search.embedding` is retained as a derived compatibility
field for the legacy model, not an independent switch. An old `false` with a
nonempty model now enables search; clear the model to keep keyword-only search.
Changing the name drops vectors from the previous pin. Empty
`embedding_provider` follows `models.default`. PUT reloads the search worker
without a restart.

Per provider, `api_key` is three-valued:

| `api_key` | effect |
|---|---|
| absent | keep the stored key |
| `"new-key"` | replace it |
| `""` | clear it |

`models.providers` must not be empty (`400`). Unknown or out-of-range numbers are
normalized to their defaults rather than rejected. Per provider, `catalog` is
the last discovered model list: omit it to keep what is stored, send `[]` to
clear it. `context_window` and `model_context` are the same: omit them to keep
the stored windows, send `0` / `{}` to clear. A window is never invented from
the model name. The Settings UI edits `model_context` per catalog name; `context_window`
is only the fallback for a name that still has none. `enabled` is three-valued
the same way as a key you are not replacing:

| `enabled` | effect |
|---|---|
| absent | keep the stored switch. A new id stays on. |
| `true` | show the endpoint in the composer. The yaml omits the key. |
| `false` | hide it from `GET /api/models` and the paired phone catalog. |

A PUT that hides the current `default` moves `default` to the first endpoint still on.
When every personal provider is off, PUT keeps the stored default ID and every
switch stays off. In LOCAL, new conversations can use an authorized account
chat model. Without one, `GET /api/models` returns an empty `default` and
implicit conversation creation reports that a provider needs to be enabled.

`first_byte_timeout_seconds` sets this provider's wait for response headers,
independently of `timeout_seconds` (silence after streaming starts). The default
is `30`; an explicit zero or negative value resets it to that default. Omitting
the field preserves the saved value for the same provider id, so older clients
do not reset it. A new provider or an older configuration file without the field
uses 30 seconds. Saving invalidates the model pool, and the next turn uses the
new wait without an engine restart. If both header waits fail, the turn error
preserves the actual duration as `the model sent no first byte within <duration>`.
Desktop and Web link to the local Agent's timeout fields in Settings → Swarm.
The provider's one fresh-connection retry remains bounded.

`model_timeouts` is a separate local Agent settings section. Its fields
`first_byte_timeout_seconds` and `stream_idle_timeout_seconds` accept
nonnegative whole seconds. A positive value takes precedence over the matching
provider setting for new chat clients. Zero inherits the provider's value or
default. The settings view returns both configured values. A narrow PUT such
as `{"model_timeouts":{"first_byte_timeout_seconds":90}}` preserves the other
timeout and all settings outside this section. An omitted or null value
preserves that field. Accounts with a managed model selection can save this
section. A retry opening a client for the saved turn uses the new limits.

### `GET /api/models`

Every selectable model across every endpoint that is still switched on.
One provider that listed three names is three rows; the composer groups them
by `provider_id` (`provider_label` is the provider's name, never its default
model). An endpoint with `enabled: false` is absent here. `PATCH` of a
conversation can still select it, and a turn already on it keeps running.

```json
{"models": [{
  "id": "default\talpha", "provider_id": "default", "provider_label": "Main",
  "label": "alpha", "model": "alpha", "ready": true, "default": true,
  "context_window": 128000, "source": "provider"
}],
 "default": "default", "mock": false}
```

`source` is `account` for the signed-in server's models and `provider` for the
user's own endpoints. LOCAL returns personal rows plus separately authorized signed-in third-party and gateway catalogs, with distinct provider IDs. An editable gateway
returns account and personal rows. A managed preset returns only its own
conversation row, irrespective of legacy `account_presentation`; a profile uses
its label and the alias `account`, never the broader catalog. A gateway with no
ready source returns no model choices. Runtime account rows carry a `gateway:`
provider ID and no credential or endpoint. Third-party rows with
`catalog_group: "third_party"` offer only the configured conversation binding
(the server's conversation default, or the `conversation` alias when absent).
Title, compact, translation and other functional bindings are auxiliary targets,
even if classified as `chat`; they remain available to their own callers.
The paired-phone catalog uses the same projection, including cached refreshes.
Original gateway and personal model catalogs keep their existing type filtering.
Missing account sources produce
`account_login_required` instead of choosing a same-named personal model.

A catalog row may carry `model_type`. `chat` and a missing type stay in this
list. `embedding`, `ocr` and `decisions` are omitted, and so is any other
non-empty type. The model name is not used to guess. A catalog that does not
send the field is unchanged, except for the third-party functional projection
above. An empty account catalog is `no_models`. A catalog
that only contains non-conversation types stays `ready` and contributes no
rows here; its counts and embedding names are on `account_models.kinds`.
LOCAL and gateway mode also publish each signed-in catalog's embedding,
transcription and speech names on `model_policy.functional_catalogs`.
`default` on an account row is the name an empty conversation would use.
`default_follows_setting` is true only when that name is `models.account_model`
(or, for the user's own endpoint, its configured `model`). A saved account
model that has left the catalog stays on the list with `ready: false`,
`default: true` and `default_follows_setting: true`; the composer shows it as
unavailable and does not select another row. When `account_model` is empty,
`default` is the current first conversation name and `default_follows_setting`
is false. A new conversation stores that name, so a later catalog reorder does
not change the button or the request. A conversation whose model is still
empty sends the name the composer is showing; the server stores it only in
this empty, non-settings case. The stored conversation name stays selectable
for a turn that already chose a hidden model; the picker does not switch the
button to a different row.

`id` is the composer's opaque selection key (`provider_id`, tab, `model`).

An optional `reasoning_efforts` array is scoped to that exact model and provider
pair. It lists supported explicit levels among `none`, `low`, `medium` and
`high`. An empty array means the model's default is the only choice. Omitted,
null, malformed or ambiguous catalog metadata means the capability is unknown.
Clients keep the legacy levels in that case and identify explicit off as
unverified. A managed, fixed Gateway bootstrap can declare the same array at
`data.models.reasoning_efforts`; it applies only to its conversation alias.
A new turn with a saved explicit level that the current catalog excludes
returns HTTP 409 with `code: "reasoning_effort_unsupported"` before model input.
The user's saved level is kept. An unsupported inherited Swarm default falls
back to the model's own default. A successful catalog refresh replaces the
old declaration, including when the row now omits it. When Gateway returns
reasoning text or positive reasoning-token usage for explicit `none`, the
actual model call fails even if its catalog advertised support.
`default` on a row marks the default model. A scoped conversation binding
marks its exact provider and model. `default` at the top level is the same
default **provider** id as `/api/meta.default_provider`. `context_window` is that name's
token limit: a discovered per-name value, else the provider fallback, else `0`
(unknown — the meter then shows a count without a percentage). Offline (`--mock`)
reports a simulated window so the ring still moves.

### `GET /api/search?q=&limit=&thread_id=`

Ranks conversations for ⌘K. `q` is required; blank returns no hits (not a
wildcard). `limit` defaults to 20, cap 50. Keyword search is always on (FTS5
trigram, with LIKE for queries shorter than three runes so two-character CJK
still hits). `embedding` is true only when an embedding model is configured **and**
the query vector succeeded; a failed embed falls back to keywords and reports
`false`.

Optional `thread_id` is accepted for compatibility and must identify an existing
conversation. All queries search the library using the effective embedding
configuration from Settings, independently of the selected conversation model.
Vectors are matched within the configured embedding provider and model.

```json
{"query": "unique-body", "embedding": false,
 "hits": [{"thread_id": "th_ab12…", "title": "gamma",
           "snippet": "unique-body needle sits here",
           "score": 0.016, "source": "fts"}]}
```

`source` is `fts`, `semantic`, or `hybrid` (a hit that ranked on both lists).
Archived conversations stay out. The keyword index includes title, standing
goal and all retained user and assistant text regardless of conversation length.
Tool dumps are not indexed. The one-id
troubleshooting path is still the turn: search is a palette, not a trace.

### `POST /api/models/refresh`

The PC/Web composer sends an empty POST. The server discovers models only for
enabled personal providers with a base URL. It saves catalog names, reported
context windows and a first model when the configured model is blank. It applies
a result only while the provider is still enabled and its endpoint, key and
catalog fields match the discovery snapshot. Other settings and saved
conversation selections are preserved. Returns `204` on success. Discovery is
transactional across listed providers: any still-matching discovery failure
refuses the whole refresh and leaves every personal catalog unchanged. Read
`GET /api/models` for the current list. Account catalogs refresh through the
account lifecycle.

### `POST /api/models/discover`

Lists the names an OpenAI-compatible endpoint serves (`GET {base_url}/models`).
Settings can discover models for a disabled provider. The listing is applied
to the Settings document and written the same way as any other edit (debounced, flushed when leaving the sheet).

```json
{"provider_id": "default", "base_url": "https://endpoint/v1", "api_key": "optional"}
```

`provider_id` fills in a stored URL and key when those fields are omitted.
`api_key` is three-valued like settings: absent uses the stored key, `""` sends
none. Responds `{"models": ["alpha", "beta"], "context_windows": {"alpha": 128000}}`.
`context_windows` only includes names the listing actually reported a limit for
(`context_length`, `max_model_len`, `context_window`, `max_context_length`,
`max_input_tokens`, `n_ctx`, `max_seq_len`, including one nesting under
`top_provider` / `meta` / `limits` / `parameters`). Output caps
(`max_tokens`, `max_completion_tokens`) are ignored. Most OpenAI-compatible
`/models` bodies have none; those leave the map empty rather
than inventing a number from the name. A row with `model_type` follows the
same conversation rule as `GET /api/models`: `chat` and a missing type stay,
and any other type is omitted. Offline (`--mock`) fills the scripted
window so Settings still has something to save. A blank URL is `400`. An unknown
`provider_id` is `400` only when no `base_url` is sent — a URL still lists,
so Settings can Discover on a row that has not been saved yet.

A provider is ready for a turn once it has a base URL **and** a default model;
discover only needs the URL.

### `GET /api/tools`

The catalog the Settings dialog lays out, plus which tools are currently active.

```json
{"catalog": [{"name": "read", "title": "Read file", "summary": "…",
              "group": "files", "network": false, "default_off": false}],
 "enabled": ["edit", "exec", "read", "web_fetch", "web_search", "write"]}
```

`group` is `files`, `shell` or `web`. `default_off` tools (`python_runner`,
`screenshot`) need something zwai does not ship and must be switched on
explicitly.

The composer Tools menu shows this catalog as one group, open by default, and
each enabled MCP connection as its own group, folded by default. A heading
folds its group. Its filter matches a tool title, a tool name, or a connection
name, opens groups that match, and does not change the requests below. The
name and summary stay off the row until the pointer is over the information
icon. The menu reads this
catalog together with `GET /api/mcp`,
`GET /api/settings`, and `POST /api/mcp/:id/inspect` for each enabled server.
A built-in switch is `PUT /api/settings` with the full `tools` object:
`disabled` / `enabled` are the exception lists above, and the other tool
fields already stored are sent back unchanged. A remote MCP tool switch is
`PUT /api/mcp/:id` with `disabled_tools` replaced and `enabled` left as saved.
`env` / `headers` are omitted, so the saved private maps stay. The menu does
not change `enabled`. The save is immediate. The next manager or worker model
request uses the published built-in switches, including a turn that has
already started. A directly mounted remote function with that name is left
out of the next request. On the catalog proxies, `list_tools` omits a remote
name in `disabled_tools`, and `call_tool` for that name returns
`{"ok":false,"code":"tool_switched_off","tool":"<remote name>"}` without
running it. A built-in tool, server, or remote tool that was off when that
turn built its toolset is included when the next turn builds one. Provider cloud
`builtin_tools` are not in this menu. An inspect failure lists no invented
tools and does not disable the server.

### `GET /api/mcp`

Read the configured external MCP servers without connecting to them. This is
separate from the built-in `/api/tools` catalog and `/api/settings` payload.

```json
{"direct_load_percent":5,
 "servers":[{"id":"local-tools","name":"Local tools","transport":"stdio",
 "command":"/absolute/path/to/mcp-server","args":[],"url":"","enabled":true,
 "timeout_seconds":60,"env_keys":["ACCESS_TOKEN"],"header_keys":[]}]}
```

`direct_load_percent` is the saved 0–100 threshold. `5` is the default. `0`
keeps catalog proxies for every server. `env_keys` and `header_keys` are sorted
names only; `env` and `headers` values are never returned. Command, arguments
and URL are ordinary visible fields; callers must use the private maps for
credentials.

### `PUT /api/mcp/policy`

Replace only `mcp.direct_load_percent`. The body is
`{"direct_load_percent":5}`. A value outside 0–100 returns `400 invalid_mcp`
and does not publish. Success returns `200 {"direct_load_percent":5}` after
the atomic configuration save. Failed persistence returns `500 mcp_save_failed`
without the candidate. This route does not replace `servers`.

### `PUT /api/mcp/:id`

Create or replace one server's ordinary fields. The path supplies its stable ID.
Settings allocates that id for a new connection and does not ask for one;
callers of this API still choose the path id. Other servers keep their configuration. To create without replacing an existing
ID, send `If-None-Match: *` (the UI uses this for Add server). The serialized
configuration update checks absence before changing anything; an existing ID
returns `412 mcp_exists`, preserving its ordinary and private fields. Without
this header, PUT remains an upsert for compatibility. Send `name`, `transport`, `command`,
`args` (string array), `url`, `enabled` and `timeout_seconds`, plus optional
`env`/`headers` objects containing string values and an optional
`disabled_tools` string array. Omitted or null private maps preserve an
existing map; `{}` clears it; a supplied object replaces it. Omitted or null
`disabled_tools` preserves the saved remote-tool exceptions; `[]` clears them;
a supplied array replaces them. Names must be non-empty, at most 256 bytes,
without a null byte, and at most 256 names. Duplicates are stored once.
Invalid names return `400` and do not publish. This list does not change
`enabled` and does not retire the server session.

`stdio` requires a command. `streamable_http` and `sse` require an HTTP(S) URL
without user info or fragment. IDs contain 1–32 ASCII letters, digits,
underscores or hyphens. Timeout is 0–3600 seconds, with 0 using the 60-second
default. The body limit is 1 MiB. Successful save returns `200 {"server": ...}`
using the same redacted shape as GET, after atomic `config.yaml` persistence.
Invalid input returns `400 invalid_mcp`; failed persistence returns
`500 mcp_save_failed` without publishing the candidate configuration.

### `POST /api/mcp/import`

Apply one JSON document in a single configuration update. The body is the
document, up to 1 MiB, not a wrapper. Settings → Tools → MCP → Edit JSON posts the
textarea here. Either of these shapes is accepted, and `servers` may be an
object with the same entry fields as `mcpServers`:

```json
{"mcpServers":{"local":{"command":"server","args":["--stdio"]}}}
```

```json
{"servers":[{"id":"local","name":"Local","transport":"stdio","command":"server","args":["--stdio"]}]}
```

The two keys cannot appear together. Any other top-level key is rejected.

Entries are added or updated. Servers absent from the document stay, including
their credentials. A key that is already an id updates that server. Otherwise
one saved display name matches. Otherwise a key of 1–32 letters, digits,
underscores or hyphens becomes the new id, and any other name receives a new
id. One document cannot select the same server twice. Two saved servers with
the same name are rejected rather than guessed.

`command` and `args`, or `url`, replace that server's launch fields. `type`
may be `stdio`, `sse`, `http` or `streamableHttp`; `transport` accepts the
stored values `stdio`, `sse` and `streamable_http`. A URL with no type uses
Streamable HTTP. Omitted `enabled` / `disabled` and `timeout_seconds` keep the
saved values; a new server is enabled and uses the default timeout. Omitted or
null `env` and `headers` keep the saved maps, and `{}` clears one map.

A command written as one line, with arguments omitted or `[]`, is split into
the program and its arguments. Quotes group one argument. A program path that
contains spaces and has no separate arguments is written in quotes. This split
does not start a shell: a pipe, redirection or unquoted `$` is rejected.
`envFile` and `cwd` are rejected and are not read.

Success returns `200 {"servers":[...]}` with the whole list in the redacted GET
shape. Invalid JSON or an invalid entry returns `400 invalid_mcp` and leaves
the saved servers unchanged. The error names the rule; it does not include a
credential, URL or command. Failed persistence returns `500 mcp_save_failed`
and does not publish the document.

In a running task, a mounted MCP tool can renew an expired session once on the
same configured endpoint or command, using the latest saved credentials.
Streamable HTTP session-missing responses and locally retired bindings establish
expiry before a tool ran. Other results, including unknown transport outcomes,
are never retried automatically. An unrecovered failure cancels the manager's
active work and stops later model and tool admissions for the task. Its public
terminal error carries the server ID,
failure class and repair guidance. The `mcp_execution_blocked` Trace event
preserves the original tool call and the safe `code` and `server_id` fields.
The chat displays the terminal error.

### `DELETE /api/mcp/:id`

Delete the saved server and return `200 {"deleted":true}`. Missing IDs return
`404`. Existing tools retain their discovery identity; retiring the deleted
server's session makes them return `session_expired` rather than reconnect.
Subsequent toolsets use the changed server list.

### `POST /api/mcp/:id/inspect`

Explicitly open a temporary connection, initialize MCP, list tools and close the
connection. This works for disabled servers and does not invoke listed tools.

```json
{"server_id":"local-tools",
 "tools":[{"name":"lookup","original_name":"lookup","description":"…",
           "input_schema":{"type":"object","properties":{}}}]}
```

`name` is the server's remote tool name; `original_name` retains that same name.
A successful inspection also refreshes that server's catalog cache. When the
turn's schema estimate fits `direct_load_percent`, each listed tool is its own
function and `call_tool` is not mounted. Otherwise the toolset exposes
namespaced `list_tools`/`call_tool` proxies; `call_tool.name` uses the listed
remote name, and `list_tools` accepts `query` plus exact-name selection and
paging. Calling that remote name as its own function returns
`tool_not_registered` and the matching `call_tool` proxy; the remote tool is
not executed. Inspection returns the full catalog. Inspection
uses the configured connection/discovery timeout. A missing ID returns `404`; connection or discovery failure returns
`502 mcp_connection_failed` with a generic configuration hint and a safe typed
`reason` such as `connection_failed`, `discovery_failed` or `invalid_schema`.
Raw transport errors, URLs and private values are not returned in this error. Request cancellation cancels inspection.
Inspection is an observation of that connection, not a retained health status
or proof that a later tool call will succeed.

## Phone pairing

These endpoints drive the desktop QR. They are still same-origin loopback HTTP.
The phone does **not** call them; it talks pairlink to the hub, and the hub
forwards sealed frames to this process.

`remote` in `GET/PUT /api/settings` is `{enabled, hub_url, auth_mode, display_name, thread_limit,
summary_chars, open_turns, event_chars, watch_events, keep_awake}`. `hub_url`
uses the official Gateway default when blank and can be overridden in Settings.
`display_name` is this computer's name on a bound phone's host chip; blank
seeds the machine hostname. A PUT of `remote` reloads the pairlink host. `keep_awake` (default true)
holds a system sleep assertion while pairing is on; it is not tied to the hub
socket. The Host Token is **not** in
settings JSON; it lives under `$ZWAI_HOME/remote/`. `auth_mode` defaults to
`account`, which requires the browser account/device flow below and never
falls back to anonymous registration or manual-token admission. `independent`
mints a missing token on registration and permits manual token replacement.
A stored value this version does not understand is removed and written back
as `account`; the desktop says so before the window opens. Other startup
errors are shown the same way. A settings save still rejects an unknown value.

### `GET /api/remote/status`

```json
{"enabled": false, "hub_url": "https://ai.fofa.info:2440", "has_token": false, "online": false,
 "keep_awake": true, "awake": false, "fingerprint": "", "error": "",
 "auth_mode": "account", "login_available": false}
```

`has_token` is a boolean. The Host Token is never returned. `keep_awake` is
the setting; `awake` is whether this process currently holds the sleep
assertion (`enabled && keep_awake`). `online` is the
host WebSocket to the hub, not “pairing HTTP worked”. Before that socket
exists, a failed registration or dial stays offline and retries in the
background, from one second to fifteen. `error` reports the last failure
during backoff and clears when the next connection attempt starts. Stop,
sign-out and a settings save cancel the pending retry. A quiet socket is dropped by the hub after 60s; the desktop
keepalives and reconnects so a new QR can redeem. The phone ticket socket does the same (punch-ping data
frames, not WebSocket control pings). A drop is a reconnect banner on the
inbox or transcript; Retry uses the saved ticket and does not unlink.

In account mode, optional `login` contains `state` and public metadata only:
`user_code`, `host_fp`, `host_id`, `user_id`, `username`, `display_name`,
`avatar_url`, `error_code`.
The optional `login.display_name` and `login.avatar_url` are saved with the
authorized device receipt. `avatar_url` is a public image address, not an
identity. A later sign-in that omits it, or sends an address that is not a
safe absolute http(s) URL on `fofa.info`, `nosec.org`, `baimaohui.net`, or a subdomain of one of those roots, keeps the previously accepted address for that
same account. The account button requests it with no referrer and shows the
name initial when the picture is missing or fails to load.
Desktop shows this account name in its menu and Phone settings. A receipt from
an older Gateway uses the readable portion of a generated account username until
another verified login provides a name. Ordinary usernames remain readable.
`state` is `signed_out`, `signing_out`, `starting`, `authorization_pending`,
`account_pending`, `account_rejected`, `authorized`, `access_denied`, `expired`, `error` or
`cancelled`. `authorized` alone does not prove the WebSocket is online.
`login_available` means this local server has a remote host that supports device
sign-in. A headless Web/server build can begin login without a browser launcher. The rail account entry and
Phone page share one local status watch, once a second while visible, and one
mutation fence. The last subscriber leaving cancels reads. Phone actions require
enabled/Hub/mode to match the saved status. Network read failure reports unknown
account status and pauses QR creation until recovery; old configuration/mutation
replies cannot update the new view. `signing_out` means device logout is in
progress; login and another logout are unavailable until it settles, including
explicit sidebar enable/save/reload requests. Logout
errors use `login.state=error`, with `logout_unsupported` or `logout_denied` in
`login.error_code` when applicable. A retained, unchanged account receipt may
supply its safe name/IDs during sign-out or an error; those labels do not prove
current authorization. Unreadable status hides cached account/code/fingerprint
details until recovery.

### `POST /api/remote/login`

Body `{}` starts or retries a Gateway account login. Go stages a private candidate,
validates the Gateway-returned verification URL and owns polling with S256 proof.
It returns `202` with the same safe status. Pending status includes the public
`user_code`, PC fingerprint and `verification_uri`. The URL must pass the existing
same-origin path/query allowlist before either publication or optional system-browser
launch: only the single matching public `desktop_code` parameter is permitted.
Only an explicit `"open_browser":true` requests a host launch. The desktop shell
sends this flag; browser tabs and callers that omit it use the public link on
their own device, even when served by a loopback engine with a launcher.
A missing host browser or failed launch does not end polling; `browser_unavailable`
is an advisory on pending status. No Host Token, secret device code or verifier
is returned to the renderer. Authorized, cancelled, expired, denied and error
states clear the link; an unreadable status hides cached links.

The explicit sidebar and Phone-page account actions send
`{"enable_account":true}`. Phone presents sign-in and a switch for this PC's
connection without requiring a manual Hub,
token or mode entry. It does not show the configured server or a self-hosted
editor for Hub, authentication, computer name or pairing limits. For an initial
blank configuration, Go supplies the effective `DefaultGatewayOrigin` in
settings; an existing custom Hub is preserved and is changed through
configuration or `PUT /api/settings`, not through the Phone page. When account
mode needs enabling, Go saves
`remote.enabled=true` and `remote.auth_mode="account"` against the latest
configuration, preserves the Hub and all other fields, and reloads the host
before starting the same flow. A failed save returns
`500 remote_login_config_unavailable` and does not start login. Opening the
account menu, Phone page or advanced section does not call this route. Existing
`{}` callers retain the requirement to enable and save account settings first.
`enable_account` may also accompany an explicitly confirmed `new_device`
request; it does not replace `confirmed:true`. Unknown fields, invalid types
and trailing JSON are rejected.

The Phone settings caller drains its earlier debounced settings writes before
this POST; a failed flush does not start login. While that account operation is
pending, the sheet blocks new edits and leaving. It adopts the returned
enabled/Hub/mode into its remote draft and persistence baseline without a second
settings PUT. If enabling may have committed but start failed, it attempts a
settings read-back for remote only. If that read also fails, Phone withholds
login and connection controls and offers an explicit remote reload, draining
earlier independent edits before its read so their stale draft cannot undo the
new account baseline. It never resends the uncertain legacy remote to recover
or marks unrelated drafts saved. A failed independent save retains its error
and dirty draft but does not prevent the remote read;
reopening waits for the older operation and obtains a fresh authoritative load.

The account must pass administrator review, and the browser must explicitly
confirm the matching PC before a host is activated. Pending/rejected accounts
remain unconnected. Expired/cancelled attempts require an explicit new start.
Go respects Gateway `429 Retry-After`, with a ten-minute/120-poll bound. Safe
login error codes are `network_unavailable`, `gateway_unavailable`,
`device_conflict`, `access_denied`, `unsafe_response`, `browser_unavailable`
and `credential_unavailable`. They do not carry remote response bodies.
Incompatible config or unavailable local credentials returns
`409 remote_login_unavailable`; malformed/extra request fields return `400`.

Body `{"new_device":true,"confirmed":true}` is the explicitly confirmed recovery
for a deleted/revoked PC. It stages a fresh private token; existing active local
credentials are replaced only after a complete new authorized receipt. It
never restores a revoked digest or claims another account's active public key.
`new_device:true` without `confirmed:true` is `400`. If a retained login for
this origin/device has an uncertain result, new-device recovery returns local
`409 remote_login_unavailable` with an explicit instruction to retry the previous
login; the Phone error toast shows that message. Normal `{}` retry reuses the
retained candidate before an older active credential. Only a real Gateway start
`409` proves a candidate rejected, permitting an explicitly confirmed replacement.
Ordinary retry of that candidate clears its rejection marker durably before
network work, so a later success/lost response cannot be mistaken for a rejection.
Candidate markers are private files and add no fields to the renderer API.

### `DELETE /api/remote/login`

No body. Cancels and joins the current local flow. Cancelling a replacement
returns `login.state=authorized` when the configured Gateway still has the
original authorized device credential. An enabled PC reconnects in the
background, so `online` can still be false. Without a matching active
credential the cancelled attempt returns `login.state=cancelled`.
A repeated cancel preserves a completed sign-in. Candidate proof remains
private for explicit retry after an uncertain server result. Cancellation
does not revoke a device or interrupt an in-progress sign-out.

### `POST /api/remote/logout`

Body `{}` explicitly signs this PC out of its current Gateway account. The strict
body is limited to 1 KiB; null, unknown fields, malformed or trailing JSON return
`400`. This is separate from cancelling a login and is unavailable in independent
mode. Go fences new login/logout work, publishes `signing_out`, cancels and
joins the current login, and closes owned remote connections. Status remains
readable while it confirms revocation outside the Host lock.

The network phase has one fifteen-second budget. Go sends `{}` to the
configured origin's `POST /admin/api/v1/auth/desktop/logout` with each captured
opaque device token in `Authorization: Bearer`; no browser cookie or Gateway
API Key is required. The Gateway acknowledgement is `200` with
`{"data":{"logged_out":true}}`, including an unknown or already revoked bounded
device token so an uncertain/lost response can be retried. The client rejects redirects
and acknowledgements over 64 KiB, and requires that explicit success flag.
Only after all acknowledgements does it delete the current origin's account
receipt and this origin/public key's matching retained candidates. Replacement
credentials/candidates and configuration changes fence deletion. Device
identity, unrelated origins/public keys, local models and conversations remain.

Success returns `200` safe status with `login.state="signed_out"`; it removes
this PC's cloud-tool authority without signing out every account device or the
browser. A failed acknowledgement retains local private proof for retry and
reports an error; remote connections have already stopped. A remote partial
success or lost acknowledgement is not local success.

| Condition | Local HTTP result | Safe status error code |
|---|---|---|
| Independent mode / another logout owns the host | `409 remote_logout_unavailable` / `409 remote_logout_in_progress` | Existing state is retained |
| Gateway `404` or `405` | `409 remote_logout_unsupported` | `logout_unsupported`; upgrade Gateway before retrying |
| Gateway `401` or `403` | `500 remote_logout_failed` | `logout_denied`; private credentials are retained |
| Network, Gateway, unsafe receipt or local credential failure | `500 remote_logout_failed` | `network_unavailable`, `gateway_unavailable`, `unsafe_response` or `credential_unavailable` |

An absent remote host returns `409 remote_offline`. Local errors never return
private file paths, tokens or Gateway response bodies. Stop/Reload cancels and
joins logout; a late acknowledgement cannot clear a new configuration's proof.

### `PUT /api/remote/token`

Independent mode only. Body `{"token": "…"}`; an empty string deletes the stored
token. Reloads the pairlink host and returns safe status. Account mode rejects
this endpoint with `403 remote_login_required`, including empty-token writes.

### `POST /api/remote/offer`

Mints a short-lived pairing code and a PNG. `409` `remote_offline` when the
hub URL is missing or the host cannot register. In account mode a current
origin-bound authorized receipt and an actual online WebSocket are required;
waiting for account approval or browser confirmation cannot create a QR.

```json
{"uri": "pairlink:v1:<hub_url>:<code>:<host_spk>",
 "pairing_id": "…",
 "expires_at": "2026-09-19T12:00:00Z",
 "png": "data:image/png;base64,…"}
```

`uri` is what a camera must decode. The same string may be pasted. `png` is
a high-contrast QR of that URI.

### `GET /api/remote/bindings`

```json
{"bindings": [{"id": "…", "device_fp": "abcd1234efgh5678",
               "device": "…", "created_at": "…",
               "last_seen": "…", "session_id": "…",
               "online": true, "path": "direct"}]}
```

`device` and `last_seen` are what this PC learned after the phone
connected (`hello`). They are omitted until then. `online` reflects the hub
binding. `path` (`relay` or `direct`) reflects the current data plane of
that binding; Settings → Phone shows a distinct icon for each. No Host Token, no
session keys. Settings → Phone does not show a pairing QR. It reads this
list when the page opens.

### `POST /api/remote/bindings/:id/revoke`

Drops that phone. Further tickets fail at the hub.

The slim RPC the phone sends over pairlink is not an HTTP API. Request ops:
`hello` / `list` / `more` / `open` / `read` / `start` / `send` / `steer` / `planning_input` / `stop` /
`followup_selection` / `followup_drop` / `followup_steer` / `preempt` /
`answer` / `continue` / `watch` / `unwatch` / `log` / `run_now` / `cancel_wait` /
`resume_goal` / `project_get` / `project_create` / `project_update` / `catalog` / `refresh_catalog` / `get_timeouts` / `set_timeouts` / `get_completion_limit` / `set_completion_limit` / `set_product_mode` /
`graph` /
`tune` / `put` / `clients` / `files` /
`file_chunk` / `input_image_chunk`. `hello` `{text}` is the phone's one-line model; the host
keys it by the pairlink fingerprint, not a client-supplied id.
OK replies carry `host` (this PC's `remote.display_name`) so the phone can
label the chip; an older host omits it and the phone falls back to a short
fingerprint, never the hub hostname.
`continue` requires `{thread_id, continue:true|false}`: true extends the
paused manager's existing turn, false stops it. A missing/null decision is
`bad_request`; a turn that is not awaiting this decision returns `idle`.
`open.detail.running`, `list.running` and watch `status` include
`awaiting_continue` (including false). A phone can therefore restore controls
even when the cap event is outside its latest history page. Ordinary
`max_iterations` JSON becomes a localized prompt; continuation and terminal
events settle its controls. Failed RPCs retain the prompt and display the
error. Older PCs return `unknown_op` for this operation; both sides must be
updated, with no automatic resend through `send` or `steer`.
`ThreadView` and `open.detail` include `unread` and `completed_seq`. `list.attention`
is a byte-bounded page of the unarchived unread-completion roster, independent
of `running` and `thread_limit`. `attention_more` and the opaque
`attention_cursor` continue with `more` `{group:"attention", cursor}`; that
response only updates attention, leaving ordinary threads/groups/running intact.
The phone retains expanded attention pages during first-page polling and offers
More until all unread rows are reachable. Cursor boundaries survive a read or
deletion of the previous boundary row. Attention must not trigger automatic
live-task recovery.
For an expanded completion window, the phone follows the same continuation
until it has checked the previously loaded oldest timestamp/ID boundary, then
reconciles that range atomically. Failed continuation preserves the window;
concurrent More extensions survive. This uses the existing list/more fields.

`more` with `{group:"attention", count_only:true}` returns `attention_count`
including zero, with no rows or cursor. It counts distinct unarchived
conversations with `completed_seq > read_completed_seq` across all pages,
excluding running conversations and parked waits. It does not acknowledge
results or change a watch. Older hosts that ignore `count_only` return the
usual attention page. The phone follows its cursor to the end and counts
idle unread IDs, keeping the previous count if a page fails.

`read` `{thread_id, completed_seq}` confirms only the primary terminal event
that was actually displayed and returns the updated `detail`; listing, open
for recovery and `ready` do not acknowledge it. Invalid/future/worker-event
sequences return `bad_request`; stored quiet/cancelled primary terminals are
valid no-ops. Delayed ACKs do not read newer results.
Hosts supporting `read` include a numeric `completed_seq` in `open.detail`,
including `0` before the first result. Older hosts omit the field; the phone
does not send optional completion acknowledgements to them, including for
live `done`/`error` events from scheduled checks. This compatibility decision
uses the current host detail, not a previous PC's state or a positive-only
watermark test. An advertised read that fails remains an error and never
clears completion attention locally.

Default list size is 5 idle recents (`thread_limit`); live turns and
parked waits sit on `list.running` and do not occupy that quota, so In
progress cannot starve the project / Recents list. `list.groups` is one
first page per project plus `recent` (no project), each capped at
`thread_limit`, with its own `more` / `next`. `more` `{group, cursor}`
pages that section. `group` omitted keeps the global idle page for a phone
that still has one More button. `more` pages that idle
list. A later `list` is still the first page: the phone patches that page
and keeps rows already loaded with `more`. A row that left the first page
is not kept just because it was there last time.
New hosts send `inbox_revision` with first pages and ordinary continuations.
It identifies unarchived conversation IDs and project membership. On a change,
`inbox_check` `{inbox_tail_ids}` accepts up to 128 already-loaded IDs and returns
the revision and an explicit `inbox_members` array. Missing IDs are gone from
the live catalog. Each returned member carries its current project and position,
plus an idle cursor and continuation flags when applicable. The phone checks
each batch against the first page's revision before removing or moving cached
rows and repairing cursors. An open search refreshes its results with the same
query after the catalog changes. The wire addition is optional on older hosts.
The host omits `clients` from all inbox list and pagination responses.
An explicit legacy `clients` RPC returns only `clients: {"enabled":false}`.
A legacy `client_read` RPC returns `not_found`, or `bad_request` for a negative
`before`. The phone ignores local agent tasks advertised by older hosts.

`search_threads` `{query}` ranks conversations from the paired PC's search
index, including conversations beyond the inbox's first pages. It uses the
same search service as `GET /api/search` without `thread_id`. The trimmed query
allows up to 512 Unicode characters. A successful reply includes
`search_hits`, an array of up to 20 `{thread_id, title, snippet, source}`
objects in ranked order. A blank query or no matches returns `search_hits: []`.
Titles and excerpts are bounded for one sealed frame. The phone opens the
selected `thread_id` through its existing watch. Older hosts return
`unknown_op`. The link cancels a superseded query and processes the newest
pending request. Each running search gets a five-second budget. A failed
embedding request can fall back to keyword hits, as on desktop.

`log` `{thread_id, before}` pages older transcript events (newest page older than
`before`, size `watch_events`). `run_now` and `cancel_wait` target the soonest
armed thread wake on `{thread_id}` (`409 idle` when none is parked;
`409 skipped_busy` when Run now cannot start). `resume_goal` starts the next
pursuing turn after a cap, block, idle hold, or a complete that was closed
early. `list.running` includes parked waits (`waiting: true`) even when they
are not on the recent page, so the inbox cannot hide a hung-looking `/goal`.
`list.running[].action` is a one-line human preview of the live turn
(assistant prose, or a tool payload field such as findings / command / path),
clipped to `summary_chars`. Raw `tool_call` JSON and lifecycle tools
(`schedule_wake`, `report_schedule`, `memory`, …) stay off that field; empty
means the phone should show Waiting or running in its own language. A parked
wait has no live turn to preview, so its `action` is the thread's own summary
instead. `list.running[].last_active_at` dates the row: a roster row is not
repeated in `list.threads`, so this is the only place the age of a wait armed
last week can come from. `list.running[].project_id` is that conversation's
project when it has one. The phone lists the row under that project as well
as under In progress. The row stays off `list.threads`, so it still does not
consume `thread_limit` or show up in Recents.
`list.threads[].summary` is the same kind of line for an idle conversation:
quiet scheduled checks and the protocol wrapper (`This turn is a scheduled
check.`) are skipped rather than painted as the Recents subtitle.
`open.detail` carries the standing objective flags (`goal_on`, complete /
blocked / capped / idle, `goal_started_at`) and the parked `wake`
(`id`, clipped title/prompt, `next_run_at`, optional `last_run_at`), plus
`provider_id`, `model`, and `reasoning` so the composer can show this
conversation's selection. A completed turn preview can carry `quiet: true`
so the phone can hide that turn before its terminal event is loaded.
The phone client opens a live turn (or the last thread it used) after the
first `list`; a parked wait counts as live. `open` is that resume, not a new
protocol.
Responses carry `path` (`relay` or `direct`), `session_id`, and `host` so `zwai trace`
can join the hop and the phone can name this PC.
Native peers negotiate direct TLS with sealed `lan_control` messages on
the gateway connection. Those control messages carry capabilities, binding
proofs and cutover acknowledgements. Direct TLS carries the existing RPC
JSON in four-byte big-endian length frames with the existing plaintext
size limit. Neither path exposes the PC HTTP API to the phone.

`POST /pairlink/v1/lan-failure` uses the existing hub only, with a device
ticket or host token in the Bearer header. JSON includes side, stage,
reason, attempt (hello/retry nonce), session and, on desktop only, peer
(hex device public key). The hub verifies the binding before logging.
Only HTTPS origins and local loopback HTTP are eligible. No redirects,
cookies, retry queue on disk or user data. Timeout is three seconds;
unsupported hubs and failed requests do not change the route.

The first `hello` has an 800 ms negotiation budget. During relay use a
native phone may send `retry` with a fresh nonce. The host returns a matching
`offer` or `unavailable`; older hosts may ignore it. Only one candidate is
live per session. Background negotiation has 1,800 ms (host listener lifetime
2,200 ms); normal relay RPCs continue until the phone has no pending calls
and sends TLS `attach`. A missing `ready` after attachment requires the
existing `fallback` / `fallback_ready` exchange before new relay calls.
Expired offers cannot authorize a later attempt. System updates recheck
relay ownership after every path wait.

`watch` `{thread_id, since, include_detail?}` subscribes to the same event kinds as desktop
SSE (`frontend/src/lib/stream.ts` `KINDS`). `since` omitted or `0` loads the
live edge (at most 24 stored events from the last turn's end, even when
`watch_events` is higher), not the entire log from seq 1. The rest of that
turn pages with `log`, the same pull-up as older turns. That snapshot is the `watch` RPC reply: one `ready`
`{seq, status, more, events}` so the phone can paint the tail without
waiting on a later push. `status` is the same live header as desktop:
`running` / `turn_id` / `awaiting_answer` / `waiting`, plus the same `wake`
while a thread wait is parked. Wake timestamps use UTC RFC 3339. The host omits
`last_run_at` until the first claimed check. Goal, schedule, `turn`, `done`
and `error` event frames also carry that `status`.
Hosts supporting transcript observation return a link-local `watch_id`
on `ready`. `watch_visibility` takes `{thread_id, watch_id, viewing}`
and only updates that exact watch. The phone sets it when the manager
conversation is foregrounded and clears it when covered or backgrounded.
It renews a foreground view every 15 seconds. The host expires the
observation after 45 seconds without renewal and releases it when the
watch ends or is replaced. Older hosts omit `watch_id` and the phone
skips these updates.
The same live-edge `ready` also carries `roster`. It is every `spawned`
identity for a worker the phone would still show as running, whose seq is
not already in `events`. `text` is empty, so the launch instruction stays
on the PC. The phone uses these rows for the sub-agent entry and the running
count; they are not part of `history_before` or the `log` cursor. A ready
with no such worker sends `roster: []`. Older `log` pages omit `roster`.
If the sealed frame cannot hold every identity, the oldest running rows are
dropped and the conversation page is left intact. `finished` and `cleanup`
remove a worker from this sidecar. A later `error` does not, because the
phone does not treat that event as the worker stopping.
With `include_detail: true`, `ready` also carries the existing `open` `detail`.
Each entry in `detail.turns` may include `user_text`, a single-line user-input
preview clipped to `summary_chars`. It is independent of the existing `text`
preview, which prefers the assistant reply and otherwise uses the user input.
Worker-collection decline receipts retain their original kind and sequence
in push and paged history; their wait ID and worker-generation payload follows
the existing event-text and frame limits. They are
internal control evidence, not chat notices; the phone ignores them when
rendering, and their historical running snapshot cannot override terminal
status or real worker lifecycle events.
Older-page reads continue past pages containing only these internal receipts,
using the existing hidden-page cursor behavior rather than stopping on a
page that renders no phone content.
Header, status and tail share the frame budget; packing keeps the newest events
and sets `more` if it removes older ones. Metadata alone exceeding the budget
returns `too_large` and leaves no new watch. A new phone talking to an older
PC receives its ordinary watch snapshot, then requests `open` only for the
missing detail. Ordinary watch and open remain compatible with older phones.

The phone then checks its rendered main-conversation items after separating
workers and applying phone folds. If none are visible and `more` is true, opening
uses the existing `log {thread_id, before}` operation until the first visible
item, exhausted history or a non-advancing cursor. This is a client display
policy: the 24-event raw watch window, server paging and sealed-frame budget
remain unchanged. A dated completion divider is already a visible item; it does
not trigger extra reads merely to find older prose. Pages preserve the current
turn/status, live high-water sequence and seq=0 output. Back, another thread,
another opening or a replaced link invalidates stale results; concurrent manual
and automatic pages cannot exhaust a newer cursor with a late response. A page
error preserves the ready conversation and reports once without an automatic
retry. Earlier and pull-up remain available for further history.

Preview reads select only the current turn's relevant event kinds in indexed
tail pages; detail selects only its configured recent completed turns. Neither
decodes the complete historical timeline before clipping. Reconnecting one
device cancels its old watch/catalog handler; other devices stay independent.
Host Stop/Reload revoke admission and join all handlers outside the Host lock.
An old captured connection callback cannot replace the new owner.

The phone renders each stored `done` or `error` as a turn divider using that
event's `created_at`; it does not infer completion from the last answer or
the phone's clock. Scheduled input may be hidden while its divider remains.
Catch-up is not a slideshow of `event` frames —
painting those oldest-first is how the phone showed the start of the turn
and then yanked down. `more` means older events still exist; the phone
uses `log` for the opening policy above and for pull-up or Earlier. `log` with `before` omitted or
`0` pages the rows older than that last-turn window. `more: false` is omitted on
the wire (`omitempty`); the phone treats a missing `more` as false. `log`
returns `events` plus `seq` (oldest seq of that store page) so an empty
filtered page can still advance the cursor instead of killing paging. A later
`log` request skips consecutive pages made only of hidden subagent-management
calls and orphaned tool results on the PC before replying, so one Earlier tap
reaches the nearest visible conversation history. It preserves original event
sequence numbers and the normal page size once visible content is found. A later
`since` or `lagged` replays the gap from the database, not dropped. `spawned`
bodies are stripped; `tool_delta` is one line; other text is capped by
`event_chars` (default 4000). A frame over 64KiB is dropped rather than
tearing the link.

For a waiting message use `followup_selection` with `thread_id`, `followup_id`
and `selection: {action, seq, planning_only?}`. Copy the signed sequence from
the row the person selected, including zero. Use `followup_drop` to remove,
`followup_steer` to send, or `deliver` with top-level `mode` (`steer` or
`interrupt`) and `expected_turn_id` to target the current turn. Set
`planning_only: true` for either delivery from a planning screen. Removal
takes no planning flag. These requests cannot submit text or attachments.
The receiving PC also checks the current mode. A different revision returns
`followup_changed` with the current queue and its snapshot when available.
Keep a newer Watch snapshot. Ask the user to select again. On `unknown_op`
update the PC before retrying. Older clients can still select by ID alone.
A legacy request cannot carry a `selection`.

`planning_input` requires `thread_id` and `planning_action`. The action is
one of `send`, `steer`, `deliver`, `followup_steer`, `answer`, or
`edit_input` with a replacement. All other fields, including any turn and
question IDs, belong to that action. Reading an old message still uses
`edit_input` directly. The phone captures planning before requesting PC
metadata or uploading files. An editor opened during planning also keeps
that restriction. A stale submission returns `plan_changed` and cannot
start an execution turn. If a PC returns `unknown_op`, keep the draft
and require an update. Never retry this request as an unrestricted send.
Both forms of input preserve planning once the receiving PC observes it.
A refusal before staging consumes no upload IDs. A file already saved
before a later refusal can remain in the workspace.

`retry_failed {thread_id, expected_turn_id}` uses the same admission and
saved context as `POST /api/threads/:id/retry`. Both IDs are required.
Success returns the original `turn_id`. The watch delivers `failure_continued`.
A mode change returns `plan_changed`. An ineligible or newer turn returns
`no_failed_turn`. The watch-ready status
and live manager error status include `retryable_turn_id` when the PC can
offer Retry. For an idle thread, the `read` reply can also include
`detail.retryable_turn_id` when the acknowledged sequence still matches
`detail.completed_seq`. The phone can recover a missing hint only for the
matching manager error and turn, before a later attempt. Older PCs omit it.

`edit_input {thread_id, from_event_seq}` reads one stored `user_message` into
`event` with its full `text` and `has_images`. The sequence must be positive.
An input exceeding the sealed reply budget returns `too_large`. Add a
`replacement` string to use the same rewind and start path as
`POST /api/threads/:id/turns`, retaining the original images. An empty
`replacement` is valid for an image-only prompt. A missing or already replaced
sequence returns `not_found`, a non-user event returns `bad_request`, and a
goal, plan, or image command returns `edit_input_command`. On success the
normal watch delivers the stored `rewound` marker and the new turn. Older PCs
return `unknown_op`, and the phone asks for an update.

`project_get` takes `project_id` and returns one `project` with name,
`system_prompt`, `workdir`, `resolved_workdir` and `memory_enabled`. It also
returns the PC's `memory_available` global setting. An oversized explicit read is `too_large`;
ordinary inbox lists remain name/ID only.

`project_create` and `project_update` take `project_patch` with those editable
fields (`resolved_workdir` is read-only). Update also requires `project_id`.
Omitted fields remain unchanged. Unknown fields, empty/null patches and patches
over half the reply frame budget are `bad_request`. Create requires a name;
omitted memory uses the PC default. Workdir is an existing path on the PC,
retains its exact selected identity, and an unusable path returns `workdir`.
An older phone may still send the removed Nuwa project fields (`nuwa_enabled`,
`nuwa_planner_provider_id`, `nuwa_planner_model`, `nuwa_executor_provider_id`,
`nuwa_executor_model`). They are accepted, ignored and never stored or returned,
so such a save is not refused as an unknown field; a patch that carries only
those fields changes no stored setting. Successful mutations return a single ID/name in `projects`, without repeating
potentially large instructions. Both mutations refuse with `restoring` during
engine restoration. These operations use the existing paired, encrypted RPC
channel and add no unauthenticated HTTP or cross-origin surface.
Conversation detail includes `project_id` for a project conversation.

`graph` reads the work graph ([Work graph](GRAPH.md)) of a conversation or a
project. A request with `thread_id` always reads that task’s own graph. Send exactly
one of `thread_id` and `project_id`, otherwise
`bad_request`; an unknown ID is `not_found`. `since` is the revision the phone
already holds and `graph_owner` is the owner of that picture. The reply is
only `graph: {owner, revision, unchanged: true}` when both still match the
current graph, including when a caller switches between two scopes with the same revision. A request that omits `graph_owner`
always receives the current picture. Successful replies carry `data_generation`.
An ordinary snapshot is `graph: {owner, revision, subjects, links, todos,
total, more}` with the same rows as the HTTP snapshot below. Credential values
are withheld. The phone includes `graph_chunks: true` on the initial request.
When the encoded snapshot exceeds the sealed frame's byte budget, the host
returns `graph: {owner, revision, chunk: {id, size, offset, next_offset, data}}`,
where `data` is base64 and the offsets refer to the UTF-8 snapshot JSON. Each
continuation repeats the scope and supplies `graph_transfer_id` and `offset`.
The link retains one immutable snapshot, up to 64 MiB, until the last chunk,
a new read, a matching `graph_cancel`, or link closure. The phone validates
owner, revision, data generation and contiguous offsets before drawing.
If the whole snapshot exceeds 64 MiB, the host returns
`graph_transfer_too_large`. An older one-frame request can still receive
`graph_too_large`. `meta` carries `graph_available` while `swarm.graph` is on.

`graph_merge` copies the committed graph of `thread_id` into `project_id`.
Both IDs are required. The project must be the task's current project. A
successful request returns the normal OK envelope, including when that task
revision was already merged. Graph errors use `graph_conflict`,
`graph_invalid` or `graph_disabled`; restore and backup admission use the
usual mutation rules.

`graph_extract {thread_id}` replays completed work into the task graph on the
PC without a model call. It preserves existing rows by default. A confirmed
rebuild sends `graph_clear: true` with `graph_owner` from the displayed task
snapshot. A missing confirmation is `bad_request` and an owner mismatch is
`graph_conflict`. `graph_enrich {thread_id}` runs detailed enrichment and
preserves existing rows. A PC that reports `graph_subjects_and_links_available`
in `meta` accepts `graph_enrichment_mode: "subjects_and_links"` to write named
subjects before adding explicit relationships. Both use the same turn admission as desktop, require a
task scope, and can return `busy`, `restoring`, `backup_busy`, `login_required`,
`graph_disabled` or another engine error. An accepted reply supplies `turn_id`.
Live watch status reports `graph_replay_mode` as `local`, `semantic`, or
`semantic_basic` while that replay is running. Older hosts return `unknown_op`
for the two mutations.

`catalog` additionally returns `memory_available`; older PCs omit it, so the
mobile editor requests an upgrade rather than assuming an editable default.

`set_product_mode` is an explicit paired-phone debug mutation with
`product_mode: "local" | "fofa"`. It changes the selected PC's install-wide mode
through the same persistence/model-use admission as desktop Settings, retaining
PC login and already-open model clients. Success acknowledges `product_mode`
and `model_policy`. Invalid/missing mode is `bad_request`; restoration and model
use return `restoring`/`backup_busy`; persistence failure is sanitized
`save_failed`. Older PCs return `unknown_op`. The phone commits its mode only
after the exact requested mode is acknowledged; it retains the previous mode
on failure and never retries automatically on reconnect or another PC. A timeout
is an uncertain PC outcome, not proof of rollback.

LOCAL `catalog`/`refresh_catalog` model rows optionally carry
`catalog_group: "original" | "third_party"`, derived from the authorized server
source descriptors. The phone localizes those group labels and retains the
provider ID even for duplicate model names. Personal/legacy providers omit it.
No PC credential or endpoint crosses Pairlink.
If the PC's new-task default has a catalog row, it is the first default row
in `catalog`.
Rows for other providers can still mark the default used by a conversation
that already selected that provider.

`meta`, `catalog` and `refresh_catalog` report `composer_predictions`; an explicit
`false` hides paired-PC suggestions. The phone uses only the latest completed
turn’s `composer_prediction` event and never sends it without a human submit.

`catalog` and `refresh_catalog` list ready models (`provider_id`,
`provider_label`, `model`, `default`, optional `reasoning_efforts`) and the
legacy `reasoning_levels`. New starts with an excluded explicit level return
`reasoning_effort_unsupported`. Paired refresh updates the host's live
capability cache without saving its provider settings. The catalog carries no keys, URLs, or context
windows. A catalog that would not fit a pairlink frame is `too_large`.
`get_timeouts` returns this PC's `timeout_settings`:

```json
{"agent_timeout_seconds":3600,"providers":[{"id":"default","label":"My provider","timeout_seconds":300,"first_byte_timeout_seconds":30,"effective_first_byte_timeout_seconds":30}]}
```

Only provider IDs/labels and timeout values leave the PC; no keys, URLs or model
catalogs are included. A missing or nonpositive first-byte setting resolves to
30 seconds. First-byte and stream-idle budgets are independent, and first-byte
waiting may exceed stream idle. The read-only field
`effective_first_byte_timeout_seconds` reports the active local first-byte
override when positive, or the resolved provider value otherwise. The
read-only `model_timeouts` object appears when at least one local override is
active. Its values follow the same rules as desktop settings. The worker
example is the default for new configurations.

`set_timeouts` takes a partial `timeout_settings` with only edited fields:

```json
{"agent_timeout_seconds":3600,"providers":[{"id":"default","first_byte_timeout_seconds":120}]}
```

It returns the resulting `timeout_settings` after persistence. The frame-budget
check and response use that same saved candidate, so a later concurrent edit
cannot change the acknowledgement. An oversized reply returns `too_large`
before persistence. Provider `id` selects the existing row; labels and effective
values are read-only. Empty edits, unknown/duplicate IDs, unknown fields, and
nonpositive, fractional or overflowing durations return `bad_request` with no
partial changes. Persistence failure returns sanitized `save_failed`, leaving
live settings unchanged. Omitted fields and unrelated settings are preserved.
This narrow validation differs from the normalization of explicit values in
`PUT /api/settings`.

The phone waits its normal 15 seconds for either settings operation without
dropping the link. A timeout or closed sheet does not prove an already-sent
save was cancelled; reopening reads the PC again. An old host's `unknown_op`
becomes local update-PC feedback. New values affect subsequently created model
clients and worker spawn/resume/restore lifetimes; current calls/deadlines,
consecutive failures and paused tasks keep their state.

`get_completion_limit` returns this PC's effective `max_completion_tokens`
(default `64000` when unset or nonpositive). No keys, URLs or other swarm
fields are included.

`set_completion_limit` takes `max_completion_tokens` as a whole number of at
least `1` and returns the saved value after persistence. Missing, zero,
negative or non-integer values return `bad_request` with no write. Persistence
failure returns sanitized `save_failed`. An old host's `unknown_op` becomes
local update-PC feedback. The new cap applies to subsequent model requests;
Retry continues a failed turn with the updated budget.

`refresh_catalog` explicitly discovers the current upstream models for the
enabled, ready PC providers and returns the same response shape. Ordinary
`catalog` remains a network-free configuration snapshot. Discovery runs in
parallel within one PC discovery timeout (15 seconds), and returns models in
configured provider order. The result uses the discovered names directly:
it does not add a removed configured default back to the choices, save settings,
change default models, or invalidate existing model clients. Provider keys and
URLs stay on the PC. Any discovery failure returns sanitized `refresh_failed`
instead of a partially fresh catalog; an oversized result returns `too_large`.
Only one refresh runs per link (`busy` otherwise); closing the link cancels it.
The refresh does not block ordinary conversation RPCs. The phone gives only
this operation a 30-second wait without disconnecting the link on timeout,
retains its previous list on error, and ignores responses from an old link or
refresh generation. An older host's `unknown_op` becomes an update-PC message
inside the model picker. Refresh never silently replaces an explicit selection.
`translate_selection` takes `thread_id`, `text`, optional `context` with
`before` and `after` strings of up to 240 Unicode characters each, and optional
`translation_mode` with the same values as the HTTP translation endpoint.
With `translation_stream: true`, the PC can send `op: "translation_delta"`
frames on that RPC ID before the ordinary reply. Each frame repeats the
thread and mode and carries `translation_delta: {text, replace?}`. Append
the visible text unless `replace` is true. The terminal response replaces
the preview. An error clears it. Only the terminal response settles the RPC.
Older phones omit the flag and older PCs can reply without previews.
Unknown modes return `bad_request`. The response carries `translation` and
echoes the requested nonempty `translation_mode`. A missing mode means legacy
Chinese output. The phone prompts an update if the reply does not confirm
the requested mode. The call uses the PC's translation role or current conversation model,
with no tools or conversation writes (`C-049`). One translation runs per link
outside the receive loop. Stop and ordinary reads stay responsive. The selection
is limited to 8000 Unicode characters, the answer to 12000, and the escaped
response must fit one sealed frame. The
model call has a 60-second budget. `cancel_translation` `{call_id}` cancels only
the original RPC id. If matched before reply publication, cancellation suppresses
even an already computed translation. Closing the link cancels and joins its request. Translation
uses normal work/startup/backup admission. Errors include `bad_request`,
`not_found`, `selection_translation_disabled`, `selection_translation_too_long`, `selection_translation_busy`,
`selection_translation_timeout`, `selection_translation_cancelled`, and
`selection_translation_unavailable`, without upstream bodies or credentials.
For timeout and unavailable replies the phone accepts the same optional
`translation_failure` object as the HTTP translation endpoint below.
Older hosts return `unknown_op` and the phone requests a PC update.

#### Paired task side chat

`side_chat_history` takes `{thread_id}` and returns the conversation's saved
exchanges as `side_chat_exchanges`. An unknown thread returns `not_found`.
The reply drops oldest exchanges if the sealed frame would otherwise overflow.

`side_chat` takes `{thread_id,side_chat:{question,quote?,quote_source?,history?}}` on a
live sealed link. The engine accepts the same inputs, optional `provider_id`
and `model` pair, and byte limits as [the PC route](#post-apithreadsid-side-chat--200).
The phone sends the newest complete exchanges that fit inside a 64 KiB sealed
frame. The PC applies normal work, model policy, startup and backup admission.
It accepts one active question per link and four across the engine, including
PC HTTP side questions.

Every `side_chat_delta` frame has the original RPC `id`, `thread_id` and
`side_chat_delta` text. Optional `side_chat_replace:true` marks the first chunk
of the final answer when it replaces earlier prose from the same request. The
terminal `side_chat` reply carries the bounded
`side_chat_answer` on success. Errors include `invalid_side_chat`, `not_found`,
`login_required`, `custom_models_disabled`, `side_chat_busy`,
`side_chat_cancelled`, `side_chat_timeout` and `side_chat_unavailable`. An older
PC returns `unknown_op`. These replies have no task event sequence and carry
no provider response body.

`side_chat_cancel` takes `{thread_id,call_id}` with its own unique RPC ID.
It acknowledges cancellation idempotently and only affects the original
request on the same live link and conversation. A superseded or closed host
pump cancels and joins its model request. If the relay silently loses the
phone, the model request may run until the engine's 90-second deadline.
On reconnect, the phone discards the partial reply and waits for the user to
send again. Completed exchanges and the unanswered draft remain available
across a same-task, same-binding reconnect to the same data generation.
Closing and reopening the panel restores the saved exchanges. Only terminal
success adds an exchange.

`tune` `{thread_id, provider_id, model, reasoning, web_execution}` sets that conversation.
Omitting `reasoning` leaves the level; `""` is the model's default. An
unknown level is refused.

`web_execution` is optional on `start`, `send`, `steer`, and `tune`. Missing or
null preserves the conversation preference; `""` clears it to inherit the PC
global setting, while `auto`, `local`, or `cloud` persists an explicit choice.
Unknown values are refused before applying the selection. New choices apply
from the next turn, including queued sends. The active turn retains its captured
mode across restoration even when the conversation/global setting changes.
`meta` and `catalog` advertise `web_execution_supported: true`; old PCs omit it.
Thread rows/details return optional `web_execution`; turn previews return the
captured value. No phone account token is carried over Pairlink to the PC.

Both metadata responses also return this optional snapshot:

```json
{"web_execution_status":{"preference":"auto","execution":"cloud","cloud_account":"signed_in"}}
```

`preference` is the PC global `auto`, `local`, or `cloud` setting. `execution`
is its default selected route, `local` or `cloud`, before a conversation override.
`cloud_account` is `signed_in`, `sign_in_required`, or `unavailable`: it describes
only the PC's private receipt matching the configured origin, with unavailable
covering unreadable credentials or invalid origin configuration. The snapshot
performs no network request, includes no token, account/host ID or Gateway
address, and never promises live Key/tool grants. A cloud route may therefore
still fail server authorization. Missing status on older PCs means unknown.
The settings summary applies to the next turn, not the active turn's snapshot.

The phone's PC preference is separately persisted as `inherit`, `local`, or
`cloud`. Inherit always sends `web_execution:""` on a supporting PC, regardless
of phone sign-in; an older PC receives no override. A phone refuses explicit
local/cloud when the PC lacks this capability instead of pretending it applied.

The local HTTP API exposes the same conversation preference in thread views
and accepts `PATCH /api/threads/:id {"web_execution":"local"}`. Global
`PUT /api/settings` accepts `tools.web_execution`; omitting it or sending null
when updating other tool settings preserves the user's explicit choice.

Desktop `web_search` and `web_fetch` retain ordinary client-function schemas.
Cloud executors call the account's dedicated Gateway
`POST /client/desktop/v1/web/search` and `/client/desktop/v1/web/fetch`, with the
private Host token only in the Authorization header. Search sends `query` and
the configured `max_results`; Fetch requests Markdown and maps `render: true`
to `actions:[{"type":"wait","milliseconds":1}]`. Redirects are rejected,
responses are capped at 16 MiB, and model-facing results retain the Tools cap.
HTTP 401 requests a new server sign-in, including old unbound authorizations;
other denials retain their safe server error category. None triggers local fallback.
An HTTP `504 fetch_timeout` becomes a sanitized tool result under the original
call ID, and the Desktop agent continues the same model turn.

Phone direct Chat/Responses declares ordinary `web_search`/`web_fetch` functions
and executes complete tool rounds through the account's standalone
`POST /v1/web/search` and `/v1/web/fetch` for the preset or personal model.
The private Gateway model source uses `POST /client/models/v1/gateway/web/search`
and `/client/models/v1/gateway/web/fetch` with the negotiated
`sources.gateway.gateway_web_tools` grant. Without that grant, automatic mode
sends ordinary model chat and explicit cloud mode reports that Web tools are
unavailable for the selected Gateway source before model dispatch.
The phone does not send an unsupported
`web_fetch` built-in selector. The account's Mobile Bearer stays on those
Gateway requests; model sources and execution preference stay independent.
The direct-phone preference is `auto`, `cloud`, or `off`, separate from the PC
preference. Automatic mounts these functions only with an approved, enabled,
unexpired account session; otherwise it sends ordinary chat. Explicit cloud
without such a session fails before model dispatch. Off omits these functions.
The selected model must support standard function calling; failure does not
trigger a switch of model, retry without tools, or local tool execution.
The client bounds eight model rounds, sixteen total calls, four calls per round,
64 KiB arguments, 128 KiB per result and 512 KiB total tool output. Responses
continuations use `previous_response_id` when supplied, otherwise replay the
function-call/output items. Between human turns the phone rebuilds `input`
from the transcript, including reopened conversations. Plain assistant replies
use a string `content`. Multipart messages use `input_text`, `input_image`,
and `input_file` in transcript order. A recognized Gateway `504 fetch_timeout`
becomes a sanitized function output under the original call ID when the permitted
attempts finish. If the phone's tool deadline expires before HTTP headers, it
returns a client-generated `web_tool_timeout` under that call ID. The tool is
shown as failed and the same model continues with any available results.
An exact standalone Search or Fetch `402 insufficient_balance` response also
becomes a sanitized function output under the original call ID. The phone
shows the balance refusal on the failed tool and continues with the selected
model and available evidence. The client makes one attempt for that call.
Stop, sign-out, account or preference changes cancel owned cloud work.
Gateway model/tool 401 responses clear only the identical current account
session. A 403 pauses new account data-plane calls with local approval unverified
while keeping the active conversation mounted; an approved recheck restores
access, while confirmed pending/rejected or failed verification isolates it.
The refusal itself does not assign pending approval. Both refusal statuses
release an unread response body as soon as headers arrive. Personal-provider
401 responses do not clear the Gateway session. Late errors from a replaced
origin/user/device/token cannot invalidate its replacement. Native stream
preparation, listener registration and open remain cancellable before headers.

`put` uploads one chunk: `{put_id, name, mime, part, parts, data}`. `data`
is base64 of at most 36KiB, so the JSON frame stays under 64KiB. The whole
file is at most 256MiB, the same cap as a desktop upload. `put_id` matches
`[A-Za-z0-9_-]{1,64}`, `name` is one path segment, and a retried part must
be the same bytes. `start`, `send`, `steer` and `deliver` name finished ids in
`puts`. An image (`image/*`, or a png/jpg/gif/webp name when the type is
empty, generic binary or a UTI) is vision, capped again when it is decoded
(8 MiB, 8 images). Explicit non-image MIME types remain files. The initial
`put` kind is provisional. The batch is reserved until image validation and
destination preparation finish. A refusal there keeps the named uploads on
the link. Successful preparation consumes them before workspace writes. Other
bytes land in the workspace. The PC decides what the turn is: text with no
attachments while a turn runs is a follow-up; attachments while a turn
runs steer; an idle conversation starts a turn. The phone uploads, then
calls `send` or `steer`; it does not reimplement that policy.

Pairlink `user_message` and `steer` events can include optional `image_ids`
in attachment order. The PC sends the same IDs on live delivery and history
replay and retains `has_images` for older clients. When the user requests
one of those images, `input_image_chunk` takes
`{thread_id, image_id, before?}` and returns `file_chunk` with the image ID
in `path`. Each reply carries up to 36 KiB of original PNG, JPEG, GIF or
WebP bytes in base64 with `mime`, `size`, `offset`, `next_offset` and
`more`. Omit `before` to start at byte zero and use `next_offset` to continue.
A missing image or one from another conversation returns `not_found`.
Negative offsets and offsets beyond the end return `bad_request`.

`files` `{thread_id, directory?, text?, cursor?, file_scope?, file_root?}` lists one complete directory,
or every listed match when `text` is set. An empty or omitted `directory` is
the workspace root. `cursor` pages that same result and must repeat
`directory` or `text`. `files[]` carries relative `path`, `name`, `size`,
`dir`, `modified` and `uploaded`. A listing that fails or does not finish is
an error, not a shorter tree. Dot-directories, `node_modules` and `vendor`
are omitted. An older phone that omits `directory` sees only the root until
it is updated.
New PC cursors bind the selected workspace, directory or search and the
ordered set of visible paths and types. If a file is added, removed or
renamed between pages, the host returns `file_listing_changed`. Current
phones discard pages from that attempt and request the listing again from
the beginning. A continuously changing listing produces a visible error.
Clients should echo cursors without interpreting them.
`file_chunk` `{thread_id, file_path, before?, file_scope?, file_root?}` returns base64 `data`, MIME,
file `size`, `offset`, `next_offset`, and `more` in slices no larger than
36 KiB. An older PC that returns `unknown_op` shows an update-PC message in
the phone file browser. The PC checks the thread and opens only a regular file beneath its
workspace root, including symlink resolution; traversal and escaped symlinks
fail. New PCs include `file_view: {root, isolated, has_project}`; the phone
repeats `file_root` and `file_scope` on pages, child lists and chunks.
`file_scope=project` is read-only and resolves the current project on the PC.
Omitting it uses the task (legacy shared folder for old conversations).
No `file_view` means the PC does not expose a scope switch.
The phone limits assembled reads to 32 MiB. PNG, JPEG, GIF and WebP can
be previewed up to that limit. Text, PDF, HTML, CSV/TSV, DOCX, XLSX, PPTX and
EPUB previews are limited to 8 MiB. HTML renders in a sandboxed artifact
without same-origin access. CSV/TSV render as tables. DOCX, XLSX, PPTX and
EPUB render saved package content without macros, formula execution or
external links. SVG stays source text.
Workspace chunks may also include `modified`, the filesystem modification
time as a decimal string in Unix nanoseconds. Full reads and media ranges pin
the first returned root and check size, MIME and `modified` across chunks,
including seeks. A change in field presence also invalidates the read. Older
peers can omit optional metadata throughout. This detects metadata drift, not
content changes that preserve all reported values. Playback starts a bounded sequence of these
existing RPCs at each requested byte offset, including after a seek.

Progress uses validated byte offsets and the total size from `file_chunk`.
Each subsequent request starts a fresh 15-second window. If it elapses, the
phone shows a waiting state and continues to accept the original reply.
Selecting Download while loading queues an export of the same read. Leaving
the preview cancels the phone's read and any queued download.
Full Settings, PTY and Trace stay on the PC. Paired phones also expose PC
timeout controls. The phone composer can still attach a file or an image.

## Projects

A project is a working directory, an instruction and a memory shared by its
conversations. See [CONFIG.md](CONFIG.md) for the budgets and
[DATA_MODEL.md](DATA_MODEL.md) for the on-disk layout. The native desktop directory
picker supplies a path draft; creation and updates still use the endpoints and
workdir validation below. See [C-026](CONTRACTS.md#c-026-project-working-directory-selection).

Project PATCH preserves omitted fields. Failure to prepare the required managed
directories leaves the row and project-list revision unchanged.

A non-empty `workdir` is a literal absolute path: leading/trailing whitespace is not removed. Empty or all-whitespace selects managed storage. Save and runtime resolution preserve the same directory; if a selected directory disappears, the request is refused rather than redirected to a trimmed sibling. Existing normalized stored paths need no migration; callers should remove decorative padding themselves.

### `GET /api/projects`

```json
{"projects": [{"id": "pj_ab12…", "name": "Quarterly report",
               "system_prompt": "…", "workdir": "/Users/me/work/report",
               "resolved_workdir": "/Users/me/work/report",
               "memory_enabled": true,
               "memory_dir": "/Users/me/.zwai-swarm/projects/pj_ab12…/memory",
               "skills": [{"name": "weekly-rollup", "description": "…", "updated_at": "…"}],
               "sort_rank": 0, "created_at": "…", "updated_at": "…"}]}
```

`workdir` is what the user chose and is empty when zwai manages the directory;
`resolved_workdir` is where the agents actually work, so no client has to derive
a path. `skills` is the same index the Memory panel and the prompt use — names
and one-line descriptions, never bodies. The sidebar no longer lists them
under the project; **View skills** on the row menu opens the Memory tab.
An unreadable memory store is an
empty list on this endpoint rather than a failed listing: hiding every project
because one directory is broken would be the worse failure. Bodies stay behind
`GET /api/projects/:id/skills/:name`. Default order is `sort_rank` then last
updated (`updated_at`, which a conversation in the project bumps). Unranked
(`sort_rank` `0`) rows interleave by last update with ranked ones, so an idle
unranked project does not sit above one that was just used. A drag writes a
positive rank and pins relative order.

### `POST /api/projects` → `201`

Body `{"name": "…", "system_prompt": "optional", "workdir": "optional",
"memory_enabled": true}`. Unknown fields, including the removed `nuwa_*` ones, are ignored.
A name is required (`400`). `workdir` must be an
absolute path to an existing directory — anything else is `400` with
`code: "workdir"`, which the project dialog shows against that field. Left
empty, the project gets `projects/<id>/workspace` under the data directory.
Omitting `memory_enabled` takes the configured default rather than switching
memory off.

### `GET /api/projects/:id` · `PATCH /api/projects/:id`

`PATCH` accepts `name`, `system_prompt`, `workdir` and `memory_enabled`; any
omitted field is left alone. Both respond `{"project": {…}}`.

A turn that was started in the removed Nuwa mode before the upgrade cannot be
restored or retried: both are refused with `the Nuwa mode was removed; this turn
cannot be continued or retried`, and startup restoration ends such a turn with
that error. The mode's old records stay on disk, are neither imported nor shown,
are deleted with their conversation or project, and are omitted from backups.

`update_project_description` returns `status: "pending_review"` and
`applied: false` on success. The list exposes `has_proposal` when true. GET
detail includes `instruction_revision` (zero-based) and an optional
`instruction_proposal` with `id`, `text`, `created_at` and `turn_id`. The
current instruction remains in `system_prompt`. Omit untouched fields.
Send the current `instruction_revision` with manual text edits for stale
editor protection. Older clients can still save manual changes.

For review, PATCH only `{"instruction_decision":{"action":"approve","proposal_id":"…","revision":0}}`.
Use `reject` to discard. Read an archived revision with
`GET /api/projects/:id?instruction_version=0` (returns `version` containing
`revision`, `text`, `archived_at` and `replaced_by`). To restore, PATCH only
`{"instruction_decision":{"action":"restore","restore":0,"revision":1}}`.
Missing versions return 404. Stale decisions and mixed edits return 409
`instruction_conflict`. The paired phone uses `project_get` with optional
`instruction_version` (reply field of the same name) and `project_update`
with the same fields in `project_patch`. Existing frame limits apply.

### `GET /api/threads/:id/graph` · `GET /api/projects/:id/graph`

For a project poll with exactly `?preview=1`, keep the weak `ETag` with the
returned snapshot. Send that value as `If-None-Match` on the next identical
request. A match returns `304` with an empty body. Discard the validator when
discarding the snapshot. A temporary preview, an unavailable validator, or
other query parameters require an ordinary read.

Read-only view of the work graph ([Work graph](GRAPH.md)): subjects, links and an
ordered to-do list. A thread reads the task graph it owns. A project reads
its independent project graph. An unknown conversation is `404` with
`code: "thread_not_found"`, an unknown project `404`.

Query parameters, all optional:

| parameter | meaning |
|---|---|
| `id` | one subject in full: the subject, up to 2000 of its links, the subjects they reach, and the to-dos about it. An unknown subject is `404`. Takes precedence over `todos` |
| `todos=1` | the ordered to-do list instead of subjects |
| `preview=1` | opt in to the desktop's temporary progress frame on an unfiltered, unpaged read |
| `include_history=1` | include superseded relationships and earlier link versions in the requested scope |
| `status` | with `todos=1`, only to-dos in this status (`open`, `doing`, `done`, `failed`, `superseded`) |
| `text` | only subjects whose name or an identity key contains this text, case-insensitively |
| `offset`, `limit` | page subjects, or to-dos with `todos=1`. A missing `limit` returns everything up to 2000 rows; `0` returns the default page of 50. A non-numeric value or a negative `offset` is `400` |

Without `id` or `todos`, the reply is the snapshot the panel draws: a page of
subjects (newest update first), the links between the returned subjects, and
the first page of to-dos including superseded entries (`limit` applies,
`offset` and `status` do not). Superseded relationships require `include_history=1`.
The page and total count reflect the effective graph after legacy-record
curation.

```json
{"owner_id": "pj_ab12…", "revision": 7,
 "subjects": [{"id": "sj_…", "kind": "domain", "name": "example.com",
               "attrs": {"domain": "example.com"}, "status": "lead",
               "evidence": [], "found_by_todo": "td_…",
               "version": 2, "thread_id": "th_…", "turn_id": "tn_…",
               "agent_id": "manager", "created_at": "…", "updated_at": "…"}],
 "links": [{"id": "lk_…", "from": "sj_…", "to": "sj_…", "rel": "resolves_to",
            "evidence": [], "created_at": "…"}],
 "todos": [{"id": "td_…", "title": "…", "about": "sj_…", "status": "done",
            "result": "", "evidence": [], "position": 0, "version": 3,
            "settled_at": "…"}],
 "total": 1, "more": false}
```

`revision` counts committed batches for the owner and is `0` for an empty graph;
clients compare it to learn whether anything changed. `total` is the number of
rows the query matched before paging (subjects, or to-dos with `todos=1`), and
`more` is true when rows remain after this page. `status` is `lead`,
`confirmed` or `retracted` on a subject. An `evidence` entry is
`{thread_id, turn_id, seq}` for an event of a conversation or `{url}`, with an
optional `label`. Precise evidence includes `span` with UTF-8 byte offsets and
SHA-256 hashes of the excerpt and the original event. `unavailable: true` means
that the original event is missing or no longer matches. To-dos can include
separate `origin_evidence`. Links have a stable ID and version and can include
prior versions with `include_history=1`. Every row also carries who wrote it (`thread_id`,
`turn_id`, `agent_id`, `generation`) and the `updated_*` counterparts on
subjects and to-dos. Attributes the catalog marks `secret` are left out of
`attrs`; their names are listed in the subject's `credentials` (omitted when there are none).

`POST /api/threads/:id/graph/extract` starts a local replay turn
(`graph_replay_mode: "local"`). It adds supported, paired tool results from
completed source turns in order, cites the original event, and skips a source
once its connectivity receipt is stored. Each file keeps its full path and
each receipt can link results to a shared anchor with `recorded_with`. Later replays reuse the
committed anchor to connect interrupted or older direct pairs.
It requires no model, network lookup or filesystem
access to the cited files. `clear=1` explicitly deletes the task graph and its
prior receipts before replay, after admission. The desktop sends the
confirmed `owner_id` with `clear=1`. A different owner returns `409`
`graph_conflict`. A busy conversation returns `409`
`busy`, even if it is waiting for a human answer. A planning conversation
returns `400` `graph_invalid` because its graph is read-only. A refusal preserves the
graph. The clear commits a newer empty revision once for that replay turn.
Committed batches are visible as the replay proceeds. The reply is `202` with
the new `turn`. Work records switched off is
`409` `graph_disabled`. An unknown conversation is `404`.

`POST /api/threads/:id/graph/enrich?mode=subjects_and_links` starts an additive
task turn with `graph_replay_mode: "semantic_basic"`. It first writes named
subjects from original source excerpts and then adds explicit relationships
between stored subjects. Both stages cite the original event. An interrupted
relationship stage leaves completed subject writes visible and can resume
on a later run. The turn result includes counts of unsupported proposals
when any are skipped. The `graph_enrichment_review` Trace event identifies
the source and proposal index with section `subjects` or `links`, verdict
`unsupported` and reason `unsupported_identity` or `missing_endpoint_evidence`.
Such items do not prevent stage completion. The endpoint uses the same
admission rules and response as detailed enrichment.

`POST /api/threads/:id/graph/enrich` without a mode starts a detailed additive semantic turn
(`graph_replay_mode: "semantic"`) under the same admission rules. It uses the
conversation's selected model and explicit thinking level. The auxiliary
default applies when the conversation has no explicit level. It sends bounded
source windows in terminal turn order. The response can propose new facts or cite newer evidence for a
versioned correction. The host checks every item's excerpt and source scope,
including whether original evidence supports confirmation or settlement. A
bounded review request to the selected model checks proposed relationship
directions, predicates and qualifiers against their quoted evidence. For a
recap-only new relationship, the review may select exact current-round
primary passages offered by the engine. This changes only the citations.
On Responses routes the engine requests a JSON schema for each stage. An
explicit format rejection retries with JSON text under the same call deadline
and keeps that format for the rest of the enrichment turn. The host validates
source ownership, exact proof and each review decision in either format.
Extraction packets are planned by evidence size. Invalid or truncated
responses may split or retry. Each non-streaming model call uses the stage
deadline for response headers and does not reconnect by submitting the same
request again. A timed-out packet stays incomplete. A failed source may leave other
revisions committed. Trace counts generation requests,
including retries. Repeating the request skips sources with existing semantic
write receipts, including legacy receipts.
The route returns `202` with the new `turn`. Its Trace can include
`graph_enrichment_retry` events whose `text` is a JSON object with `action`,
`reason`, `source_seqs` and `max_output_tokens`.
The `graph_enrichment_review` event records review status and each item's
source, section, index, operation and verdict. These events omit quoted text.
A `graph_enrichment_parse` event records the parse stage, format, byte count
and failure reason. The record contains no generated text.
The `graph_enrichment_call` event records each logical model invocation's
`phase` (`extract`, `format_retry`, `draft_repair`, `review` or `write_repair`),
`outcome`, elapsed time and request sizes. It includes the output ceiling,
available token counts and recognized finish reason when supplied. Provider
attempts are still recorded separately. The phase event contains no prompt or
generated content.

`POST /api/threads/:id/graph/corrections` commits a confirmed manual edit in
the current task graph. Send `request_id`, the current `data_generation`,
and one `action` of `add`, `edit`, `replace`, `withdraw`, or `undo`.
Add and replace use `from`, `rel`, `to`, and optional `detail`.
Each endpoint uses an existing `id` or a catalog `kind` with `attrs`.
Edit, replace, and withdraw require the current `link_id` and
`link_version`. Withdraw also requires a `reason`. Undo takes the
`undo_revision` of a correction and checks that its affected links still
match the saved versions.

A source uses `turn_id`, `seq`, and the exact `quote` of one saved
message in the task. An explicit `start_byte` and `end_byte` identify
an occurrence when the quote repeats. `event_sha256` can pin the full
source text. A source-free correction records the human decision
without attaching a quote. An accepted reply gives the new revision,
link ID and link version. Retrying the same body and request ID returns
the original receipt. An edit to stale data or a stale link version
returns `graph_conflict`. The task graph's existing `graph_updated`
stream reports the new revision. The action does not start a turn.

`POST /api/threads/:id/graph/merge` takes `{"project_id":"pj_…"}` and
atomically merges the task's committed graph into that project. It returns
`200` with `{owner_id, revision, changed}` for the project graph. `changed` is
false for an empty task graph or a retry of the same task revision. A stale
destination returns `409` `graph_conflict`. Work records switched off returns
`409` `graph_disabled`. Merge leaves the task graph intact.

The shared error map returns `400` with `code: "graph_invalid"` for a
refused graph request and `409` with `code: "graph_conflict"` for a stale
version or a replayed tool call with a different body. A refusal inside a turn
reaches the model as a tool result it can repair, not as a turn failure.

### `GET /api/graph/kinds`

The catalog of subject kinds (`frontend/src/graph/kinds.json`) as
`application/json`: each kind's `id`, localized `name`, `description`, `attrs`,
identity `keys` and `display` attributes. It is the one file the panel, the
phone and the `update_graph` tool definition share.

### `graph_updated` frame

`GET /api/threads/:id/events?graph=1` also delivers named `graph_updated` frames
with `{"thread_id":"th_…","owner_id":"th_…","revision":7}` for the task graph.
One follows the replay before `ready`, and another follows a revision change
(sampled roughly every 200 ms, so intermediate revisions may be skipped). The frame has no SSE `id:` and
never enters the replay cursor. It carries no rows: refetch
`GET /api/threads/:id/graph?preview=1`. The same-revision frame with `preview:true`
requests a fresh desktop picture when a temporary frame appears or clears.
Ordinary graph reads and paired RPC return committed data. Without `graph=1`
the stream sends no such frame.

### `DELETE /api/projects/:id` → `204`

Deletes the project, **its conversations, its memory and its graph**. A
`workdir` the user supplied is never touched; a directory zwai created for the
project is removed with it.

### `PUT /api/projects/reorder` → `200`

Body `{"ids": ["pj_a", "pj_b"]}`. Pins that order in the sidebar. Unknown ids are
`404`; a repeated id is `400`. An empty list is a no-op. Responds with the same
`{"projects": […]}` as `GET /api/projects`.

### `POST /api/projects/:id/distill` · `GET /api/projects/:id/distill`

Start one background review of retained project history. The JSON request
contains `scope: "latest_turn" | "thread" | "project"`. Supply `thread_id`
for the first two scopes. The conversation must currently belong to the
project. For `thread` or `project`, supply `full_text: true` to review the
full text of eligible records in bounded segments. Omit it to use excerpts.
Both panels use the same project endpoint. For an existing batch
job, send only `{"pause_review_id":"…"}` to request a pause or
`{"resume_review_id":"…"}` to resume from its saved checkpoint and original
scope and reading mode. The request to pause reports `202` with `state: "pausing"` while
the reviewer is stopping. An unknown
review ID returns `404`. Starting a different review while a previous batch
job still has pending records returns `409 distillation_pending`.

An admitted request returns `202` with `review_id`, `state: "running"`,
`scope` and, while the original anchor is available, `thread_id` and
`turn_id`. A duplicate request returns the current run. A scope with no
evidence returns `200` with `state: "no_work"`. Invalid scope arguments,
foreign conversations and Memory switched off return `400`, `404`
and `409 distillation_disabled`, respectively.

GET returns the latest durable receipt, or `state: "idle"`. It reports
`pausing` while an acknowledged pause is still waiting on the reviewer.
Settled states are `paused`, `completed`, `partial`, `failed` and
`interrupted`. Optional fields
include `changes` for committed notes and Skills, `error`, `history_omitted` and `uncertain` for
possible unconfirmed writes following interruption, plus `full_text: true`
for a job started in full-text mode. For `thread` and
`project`, `progress` has `total`, `processed`, `remaining`, `skipped` and
`batches`. Counts refer to candidate records frozen when the job starts.
Classified failures include `error_code` and, when available,
`error_provider_id` for the settings action. These fields clear on resume.
New queue receipts set `progress.coverage_known` and include nonzero counts in
`progress.excerpted` and `progress.oversized_skipped`. The latter is a subset of
`skipped`. Skipped records are included in `processed`. A partially reviewed
full-text record stays in `remaining` and exposes `progress.segment_bytes` and
`progress.segment_total_bytes` until its final segment commits.
A job reaches `completed` when its remaining count reaches zero. Partial
success retains its committed items. Both panels poll this endpoint.

### `GET /api/projects/:id/memory/knowledge` · `PUT /api/projects/:id/memory/knowledge`

GET returns `{"text":"…","rev":"…"}` for the separate project knowledge file.
An absent file starts with empty text and its revision. PUT requires the same
shape with the edited text and the revision from GET. The reply carries the
new text and revision. Empty text clears the document. The limit is 1 MiB of
UTF-8 text. Missing fields or oversized text return `400`, a missing project
returns `404`, and a stale revision returns `409` with code `conflict`.
Preserve the unsaved draft and load the latest version before retrying.

### `GET /api/projects/:id/memory`

```json
{"memory": {
  "dir": "/Users/me/.zwai-swarm/projects/pj_ab12…/memory",
  "enabled": true,
  "memory": {"text": "…", "entries": ["…"], "chars": 412, "limit": 2200, "rev": "a1b2c3d4e5f6"},
  "skills": [{"name": "weekly-rollup", "description": "…", "updated_at": "…"}],
  "needs_tidy": false,
  "skill_stale_days": 90,
  "skill_index": {"listed": 1, "chars": 48, "unviewed_chars": 0}
}}
```

`enabled` is false when either the project or `memory.enabled` has it off: what
is stored stays readable, and learned memory is omitted from the prompt.
External packages use the separate installed-skills endpoints. `entries` are
the notes as the prompt sees them, split on blank lines. `memory.records`
contains per-note `id`, `text`, `generated`, `activations` and `views`, plus
`created_at`, `updated_at`, `last_activated_at` and `last_viewed_at` where known.
Timestamps use UTC. Counts and timestamps are independent of the note text
revision. Listing a project or reading its memory snapshot leaves use counts
untouched. `skills` carries names
and one-line descriptions only — the body is fetched per skill, exactly as an
agent fetches it with `skill_view`. A copied skill also carries `origin`
(`status` included) so the panel can offer **Update** without opening the
body. That index is the project's memory, not a
`SKILL.md` already in the workspace. `needs_tidy` is true when a same-subject
family is still on disk. Opening this endpoint does not fold them.
Project and library memory responses include `skill_stale_days`, the configured
advisory threshold. Each skill also includes `views` (number) and
`last_viewed_at` (UTC timestamp; zero time means never viewed). Agent
`skill_view` in a task increments usage. Review, distillation, tidy, HTTP reads,
list and copy calls are maintenance reads. Older counters may include them. The
prompt index omits these fields, and copies start at zero. Each skill also
reports what it costs: `index_chars` is the length, in characters, of its line
in the prompt's skill index and `body_chars` the length of the body a
`skill_view` returns. `skill_index` totals the index the next prompt carries:
`listed` is how many skills fit under `memory.skills_index_max`, `chars` their
index lines and `unviewed_chars` the part from skills no agent has viewed.
Catalog tidy shows the reviewer the same index/body sizes for each stale
candidate.

A durable task `tool_result` in Trace can carry an optional `skill_read`
object with `catalog`, `name`, and `revision`. It describes the learned
procedure returned to the caller. It can identify that revision even when
the stored preview of the result is clipped. Older Trace results may lack
the observation.

### `POST /api/projects/:id/memory/polish`

Send `{"rev":"a1b2c3d4e5f6"}` to request wording suggestions for that exact
notes revision. The endpoint sends the notes to the project's review model
with tools disabled and a completion cap of 8192 tokens or the configured
maximum, whichever is lower. A successful response contains `rev` and `entries`,
including unchanged entries in their original order. Optional `reasons` maps
accepted suggestions' 1-based note positions to their explanations. Optional
`unhelpful` counts superficial or unexplained suggestions. Optional `skipped` counts
suggestions that changed protected literals, could not be stored as one note,
or individually exceeded the character budget.
Those entries keep their complete original text. The preview can show multiple
alternatives whose combined growth exceeds the character budget. The selected
entries remain subject to that budget at save time. To confirm wording changes,
join the reviewed entries using blank lines and send them as `text` with the
original `rev` and `ordered_rewrite:true` to `PUT /api/projects/:id/memory`.
An ordered rewrite requires the same number of entries and preserves note IDs
and activity.

A stale revision returns `409 conflict` with the current `memory` snapshot.
Disabled memory returns `409 note_polish_disabled`, a malformed or incomplete
proposal returns `422 note_polish_invalid`, and a failed model request returns
`502 note_polish_failed`.

With `Accept: text/event-stream`, the same request returns `phase` events with
`{"phase":"reading"}`, then `waiting`, `generating` when the model starts
sending content, and `validating` once the reply is being checked. A `done`
event carries the complete preview. An `error` event carries `status`, `code`,
and `error`. The opt-in event stream does not contain partial suggestions.
The preview has its own 60-second deadline. Expiry returns
`504 note_polish_timeout` in JSON mode or a terminal `error` event with
`status: 504`. A retry begins a separate preview request.

### External skill packages

- `GET /api/projects/:id/installed-skills` → `200` with
  `{"skills":[{"name":"review-source","description":"…","updated_at":"…"}]}`.
  The list contains external package metadata and may be empty.
- `POST /api/projects/:id/installed-skills` accepts a raw `application/zip`
  body up to 16 MiB and returns the installed metadata as `201`. A malformed
  ZIP or skill package returns `400`, an installed name collision returns
  `409` with `code: "exists"`, an oversized upload returns `413` and
  an unsupported media type returns `415`. A valid upload that finishes
  after its project is deleted returns `404`.
- `GET /api/projects/:id/installed-skills/:name` → `200` with the metadata
  plus `body`. The response carries no engine-local path.
- `DELETE /api/projects/:id/installed-skills/:name` → `204`. Unknown projects
  and missing packages return `404`. The learned skill catalog has its own
  endpoints and can contain the same name.

These same-origin routes work when project memory is disabled. One ZIP contains
one package, at the root or in one wrapper folder. The manifest requires
`name`, `description` and a nonempty Markdown body. Install bounds include
512 ZIP entries, 32 MiB inflated and a 256 KiB manifest. Paths with traversal,
symlinks, special files and colliding entries are refused.

### `PUT /api/projects/:id/memory`

Body `{"text": "…", "rev": "a1b2c3d4e5f6"}`, replacing the notes wholesale — the
hand edit behind the Memory panel. `rev` is the snapshot the editor loaded; a
write against a stale one is `409` with `code: "conflict"` and the current
snapshot in `memory`, so the panel can show both without a second round trip
that could itself be stale. Omit `rev` and the write is unconditional, which is
what a client that never read has to do.

Responds with the new snapshot `{"memory": {…}}`. A save returns `400` if it
exceeds the character budget or introduces a note without a Unicode letter
or number. Existing entries without either may be kept up to their stored
occurrence count. An empty editor clears the notes.

### `POST /api/projects/:id/memory/notes/:note_id/view`

Records one explicit view of a current note. A successful request returns
`200` with `{"note": {…}}` and the updated count and timestamp. A note ID is
scoped to its project. Unknown and removed notes return `404`. Counting the
view leaves the editor's content revision unchanged.

### `POST /api/projects/:id/memory/tidy-skills` → `200`

Curates project memory on demand. Current notes accompany the live skill index;
tidy-only `memory_reclassify` can promote a uniquely matched note to a skill or
demote a short declarative skill to a note. Workers and post-turn reviewers do
not receive this tool; the shared-library tidy does not receive notes or moves.
Promote requires its body to equal the entire source note after whitespace
normalization, without extra steps or assertions;
demote requires an equivalent complete short body without Markdown step markers,
within `entry_max` and the total note budget. Destination writes precede source
deletions, not a multi-file transaction. Partial moves retain actual writes as
create/add/delete changes; only complete moves use
`action: promote` / `demote` with `target: skill_manage`. Retry may establish an
already-present final state without new changes; it does not establish history.

Curates the skill catalog as part of that pass. Stem families fold first — the same
hygiene that runs after a finished turn — then the memory-reviewer reads the
live index and merge / patch / delete by content. A `SKILL.md` edited in
Finder, or a pile of uniquely named duplicates the filename heuristic cannot
see, is otherwise left as it was. Without `Accept: text/event-stream` the
body is the outcome, once. With that header the same call is
`text/event-stream`: `tidy` events (`phase` `scan` / `text` / `change`)
while the model is writing, then one `done` event whose `data` is the JSON
body below, including `report.err` for reviewer failures. An outer fold or final
memory-view failure after streaming starts emits `error` instead of `done`.
`text` is the assistant prose so far, not a delta. A disconnect does not
abort the fold. Model calls
and a quiet `memory_review` (`notify: off`) hang on the project's latest
finished turn when there is one; without a turn the reviewer still runs
against the default provider. Serializes with that project's in-flight
reviewer so a click cannot fold while a review is still writing.

```json
{"memory": { "dir": "…", "enabled": true, "memory": {…}, "skills": […], "needs_tidy": false },
 "report": {
   "scanned": 3, "before": 3, "after": 2, "families": 1, "unchanged": 1,
   "promoted": 0, "demoted": 0, "stale_candidates": [],
   "created": ["weekly-rollup"],
   "deleted": ["weekly-rollup-notes", "weekly-rollup-send"],
   "patched": [],
   "merged": [{"keep": "weekly-rollup", "dropped": ["weekly-rollup-notes", "weekly-rollup-send"], "created": true}],
   "changes": [{"target": "skill_manage", "action": "merge", "name": "weekly-rollup", "text": "…"}],
   "reviewed": true
 },
 "changes": [{"target": "skill_manage", "action": "merge", "name": "weekly-rollup", "text": "…"}],
 "folded": true,
 "reviewed": true}
```

`report.promoted` and `report.demoted` count completed moves. They do not count
partial destination writes as completed moves, and existing count fields retain
their skill-catalog meaning. `tidy` change events include those actions. No
wire event kind or endpoint path changed. As before, when no prior conversation
turn exists there is no turn Trace anchor.

`report.stale_candidates` lists skill names whose last view (or content
modification time when never viewed) reached `memory.skill_stale_days` before
curation. The streamed scan and original-turn `memory_review` retain the same
list. It is advisory input, not a list of automatic deletions.

`report` is what the Memory panel prints after a click: how many skills were scanned, which names were merged / deleted / created / patched, and the leftover count. `created` is the keeper when that name was not already a skill; merging into an existing keeper leaves `created` empty. `reviewed` is true when the reviewer ran (any non-empty catalog or project notes after the stem fold). `folded` is false and the name lists are empty when the model looked and kept the catalog. `changes` duplicates `report.changes` so a client that only read the first version still works.

`memory_reclassify` validation refusals are internal tool-result JSON with
`success: false`; an unchanged refusal is feedback the reviewer may correct,
not an HTTP failure or necessarily a `report.err`. If a move fails after saving
changes, its tool result retains `changed: true` and the actual receipts, and
the tidy wrapper stops the reviewer. Reviewer errors, including model errors
and such partial tool failures, populate `report.err`. The endpoint still
returns HTTP `200`, or SSE `done` with the same report, preserving saved changes.
Clients must inspect `report.err`; successful transport is not successful curation.

Errors outside the reviewer, such as fold setup/storage reads or the final
memory-view read, use the normal JSON status/code mapping for non-streamed
requests (`409` / `code: idle` after shutdown). Project lookup fails before a
stream starts and remains JSON (`404` for a missing project). Once SSE headers
are sent, outer fold/view errors emit an `error` event under HTTP `200`, with no
`done` report; this differs from reviewer failures carried in `done.report.err`.

### `GET /api/projects/:id/skills/:name`

```json
{"skill": {"name": "weekly-rollup", "description": "…",
           "body": "## Steps\n1. …", "updated_at": "…",
           "origin": {"project_id": "pj_ab12…", "name": "weekly-rollup",
                      "digest": "…", "status": "current", "project_name": "Library"}}}
```

`origin` is present when this file was copied from another project. `status`
is `current` (same text as the copy), `update` (the source changed and this
copy did not), `local` (this copy changed and the source did not), `diverged`
(both changed), or `missing` (that project or skill is gone). The body is the
procedure only — the copy link is not part of it. `404` for a skill nobody
wrote, `400` for a name that could never be one (anything outside `[a-z0-9-]`).

### `POST /api/projects/:id/skills/copy`

```json
{"to_project": "pj_cd34…", "names": ["weekly-rollup"], "as": "weekly-rollup"}
```

Writes an independent copy into `to_project`. Omit `names` to copy every
skill. `as` renames the one skill in `names`. The destination file records
`origin_project` / `origin_name` / `origin_digest`. An unmodified copy keeps
the upstream it already tracked, so copying a clean snapshot does not start
following the project you copied through. A copy that was edited tracks the
project the bytes were just taken from. The source file is not changed.

```json
{"copied": [{"from": "weekly-rollup", "name": "weekly-rollup", "project_id": "pj_cd34…"}],
 "skipped": []}
```

One named skill fails the request: `404` unknown skill, `409` `exists` when
the destination already has that name, `400` for a bad name, the same project,
or a procedure the destination already covers under another name. A batch
(`names` omitted, or more than one name) returns `200` and lists the rest
under `skipped` (`code` `exists`, `duplicate`, `not_found`, `bad_name`).

### `POST /api/projects/:id/skills/:name/pull`

```json
{"force": false}
```

Replaces this skill with the current text of `origin`. The upstream file is
not written. `200` returns the skill. `409` `local` when only this copy
changed, `409` `diverged` when both sides changed. `force: true` replaces the
local text anyway. `400` `unlinked` when this skill was not copied. `404`
when the upstream project or skill is gone.

### `DELETE /api/projects/:id/skills/:name` → `204`

## Shared skill library

Procedures recorded from conversations that belong to no project. Not a
project: there is no notes file that rides in a prompt, and these routes do
not take a project id. The directory is `library/` under the data directory.
`origin_project` on a copy is the literal `library`.

### `GET /api/library`

Same `memory` object as `GET /api/projects/:id/memory`. `memory.text` stays
empty. `enabled` follows the global `memory.enabled` switch.

### `GET /api/library/skills/:name`

Same `skill` object as a project skill.

### `DELETE /api/library/skills/:name` → `204`

### `POST /api/library/skills/copy`

Same body and result as `POST /api/projects/:id/skills/copy`. The source is
the library. `to_project` is the destination project.

### `POST /api/library/tidy-skills`

Same tidy as `POST /api/projects/:id/memory/tidy-skills`, including
`Accept: text/event-stream`. The reviewer curates the library catalog.
`409 idle` after shutdown.

## Conversations

### `GET /api/threads?archived=1&project=<id>`

```json
{"threads": [{"id": "th_ab12…", "title": "Deadline sweep", "title_auto": false,
              "provider_id": "default",
              "model": "alpha",
              "reasoning_effort": "", "goal": "", "compacted": false,
              "archived": false, "project_id": "pj_ab12…", "pinned": false,
              "created_at": "2026-09-15T11:03:12.884+08:00",
              "last_active_at": "2026-09-15T11:31:02.114+08:00",
              "sort_rank": 0, "running": true, "awaiting_answer": true}]}
```

`archived=1` returns the archived ones instead. `project=<id>` returns only that
project's conversations. The sidebar no longer uses that as a filter: it lists
every conversation and groups them. Default order is
`sort_rank` then last activity, then unranked (`0`) rows interleave by last
activity with ranked ones. `sort_rank` `0` means never dragged — a stale
unranked row does not sit above a ranked one that just ran. A drag writes a
positive rank and pins relative order inside its group (Recents or one project).
`pinned` applies to project and standalone conversations. The sidebar adds each
pin to the **Pinned** section of its own destination in descending `pinned_at`
order. Each conversation also keeps its regular list position. `running` is
computed from the live runtimes in one pass, so the sidebar does
not poll per row. The desktop and web UI re-fetch this list every few seconds while the
window is visible, so a turn that starts (or finishes) in the background still lights —
or clears — the folder without opening that conversation. `awaiting_answer` is true on that same row while `ask_user` is blocked
waiting for the human (still `running`): the sidebar paints a question mark instead of
the working pulse. `waiting` is true while a thread wake still owns the next
turn (not `running`): the sidebar paints a clock, the title bar says Waiting
instead of Idle, and `/goal` does not auto-continue. `reasoning_effort` is the conversation's thinking level (`""`,
`none`, `low`, `medium`, `high`). Empty inherits the configured default. `none`
explicitly requests non-thinking mode. `project_id` is empty for
a conversation that belongs to no project. `goal` is the standing objective from
`/goal` (empty when none). `goal_complete` is true after the manager called
`complete_goal` succeeds; a scheduled check with its own still-active manager
thread wake (or a new manager wake armed in that turn) instead returns `{"ok":false,"code":"goal_schedule_conflict","error":"…"}`.
Finish that wait with `report_schedule(keep:false)` or cancel it before
completing the objective. A consumed one-shot does not block completion.
Rearming that continuation after a successful completion in the same turn is
also refused. These are recoverable tool results, retained under the same turn
in Trace, and do not cancel independent or human-created waits. Goal completion
and its event commit together; storage errors leave both unchanged. Existing
completed records retain their explicit recovery path: `reopen_goal` in that turn,
`PATCH /api/threads/:id` with `goal_resume: true`, or the phone `resume_goal` RPC
clears completion and pursuit continues. PC and phone hide the completed goal
strip, including after reload/reopen, while retaining the stored objective,
completion state and conversation history; the completed strip has no Start
control. `goal_blocked` is true after `block_goal` or after a pursuing
turn fails for a non-recoverable reason outside the isolated scheduled-check
boundary (progress needs the human or an external change). A truncated
tool-call JSON, a `429`, or a dropped stream retries inside the same turn twice;
ordinary goal turns then auto-continue within a separate three-turn recovery
limit. Failed scheduled checks keep their failed status without an immediate
goal retry. `goal_pause_reason` is optional on PC threads and phone detail.
It identifies the current pause across reloads. A missing value uses the
legacy cap or idle description. `goal_capped` is true after repeated model
failures, unavailable progress or retry evidence, or after consecutive
auto-continues hit `swarm.goal_max_auto_turns`, after the human
interrupts a pursuing turn (the banner shows Paused, a line that this is
not an error, and Start), or after three consecutive unsupported scheduling-claim
failures of the same objective (a distinct verification-failure reason);
`goal_idle`
is true after a successful empty continuation with no pending workers or
three repeated checks with unchanged results
(only explicit Start / `goal_resume: true` / phone `resume_goal` resumes). Ordinary sends while capped, blocked or idle answer that message in one turn, retain all pause flags and the auto-turn count, including a scheduling-claim failure cap and its original reason/attempt/cap diagnostic, and do not authorize further goal investigation or automatic continuation. While pursuit is active and not paused, a human message still resets the consecutive auto-turn count. Clients that previously relied on an ordinary message to restart paused pursuit must use the existing explicit resume operation. The objective text stays in
every case. The banner shows unfinished objectives and hides completed ones;
setting a new objective resets completion and displays it again. `goal_block_reason` is the optional
one-line reason from `block_goal`, or the public turn error when a pursuing
turn dies before the manager can call it. `goal_started_at` is when the current
objective was set (not edited). `plan_mode` is true while `/plan` is open.
`plan_markdown` is the current plan body (also written to
`$ZWAI_HOME/plans/<thread_id>/PLAN.md`). `compacted` is true after `/compact` or auto-compact has folded
earlier replay into a briefing; the event log is unchanged.
If the objective changes before the new turn can be admitted, the desktop
returns `409 goal_changed` and the paired phone receives `goal_changed`.
The user can retry after refreshing the objective.

### `POST /api/threads/:id/worker-model-recovery` → `200`

An explicit human repair for retained workers whose provider no longer exists.
Body: `{ "provider_id": "<selected provider>", "model": "<selected model>" }`.
Returns `{ "configurations": N }`, the number of affected original configuration
turns. The destination is resolved to a concrete provider/model/reasoning binding.
A normal model PATCH does not grant this recovery authority.

Requires an idle conversation without a parked Registry (`409 busy` otherwise).
Only missing provider bindings are replaced; healthy bindings and historical
turn selections remain unchanged. All source-turn overlays commit atomically
under their conversation/project ownership. Actual Restore/Resume apply the same explicit overlay. Completed results keep
the model that produced them. No task or tool starts on save: the user then
Continues or Retries. Invalid choices/no missing retained binding return `400`,
a missing conversation `404`, and storage failures retain all prior bindings.
See `C-037` and `internal/server/worker_model_recovery_test.go`.

### `POST /api/threads/:id/read` → `200`

```json
{"completed_seq": 42}
```

Returns `{thread}` with the updated `unread` and `completed_seq`. Both fields
also appear in thread detail and listings. Completion is persisted before the
primary `done`/`error` is broadcast. Call only after the observed result is
rendered in a visible conversation, using that event's sequence. A listing or
failed navigation cannot mark a result read. ACKs are monotonic and idempotent;
invalid or future sequences return `400 bad_request`, unknown threads `404`.
A quiet/cancelled stored primary terminal is a no-op, and older acknowledgements
cannot consume a newer completion. See `C-023` in [CONTRACTS](CONTRACTS.md).

### `POST /api/threads` → `201`

The optional JSON body accepts `title`, `provider_id`, `project_id`, `model` and
`reasoning_effort` as optional strings. An empty body still works. This call
creates a conversation immediately. Desktop and Web call it when submitting
the first message from a new draft. The server checks model permissions and
the selected thinking level before inserting the row, so an invalid selection
leaves the draft available for correction without creating a conversation.

A conversation created without a title shows its first
message as a placeholder, then gets a short generated name from that opening
line (`swarm.auto_title`, on by default) — not after the first reply, so a long
first turn cannot rename a conversation the human has already found. `title_auto`
on the thread (also on `GET /api/threads`) is
true while the engine still owns that name; a title supplied here, or typed
later via rename, or a landed generated name, clears it and is never overwritten.
An explicit `model` applies from the first message. Omitting it uses the
current conversation default. With a `project_id`
it works in that project's directory, carries its instruction and its memory, and
an unknown id is rejected (`404`).

### `GET /api/threads/:id`

Returns the conversation and its live status:

```json
{"thread": {"id": "th_ab12…", "…": "…", "running": true, "awaiting_answer": true},
 "status": {"thread_id": "th_ab12…", "running": true, "turn_id": "tn_cd34…",
            "started_at": "2026-09-15T11:31:00.100+08:00",
            "elapsed_ms": 4120, "workers": 2,
            "awaiting_continue": false, "awaiting_answer": false},
 "usage": {
   "context_tokens": 71300, "context_window": 256000,
   "turn": {"prompt_tokens": 12000, "completion_tokens": 3100,
            "cached_tokens": 4000, "reasoning_tokens": 800,
            "total_tokens": 15100, "calls": 4},
   "thread": {"prompt_tokens": 71300, "completion_tokens": 3100,
              "cached_tokens": 4000, "reasoning_tokens": 800,
              "total_tokens": 74400, "calls": 4}
 }}
```

`started_at` is absent when nothing is running (never a zero timestamp, which a
client would happily turn into a two-thousand-year elapsed time).
`awaiting_continue` is true while the manager is paused at its tool-round cap.
`awaiting_answer` is true while `ask_user` is blocked waiting for the human.
The turn is still `running` in both of those cases.
`waiting` is true while a thread wake still owns the next turn: the conversation
is not running, and `/goal` will not auto-continue until that wait fires, is
cancelled, or is run now. In-flight sub-agents from the pursuing turn stay on
the parked registry, so `workers` still counts them. Omitted when there is no parked wait. The listing
row carries the same `waiting` flag so the sidebar can paint a clock without
opening the conversation.

The manager tool `record_goal_progress` takes `items` and optional `next_step`.
Only an active ordinary app goal exposes it. Conditions stay in order, with
at most 32 entries. A positive count or completed condition needs evidence.
Unfinished lists require a next step. The reply includes `ok`, `ready`,
`next_step` and `progress_seq`. On a claimed manager-created conversation
check, the next step can replace its unchanged wake prompt. The comparison
and event write commit together. A consumed one-shot updates only if rearmed.
`complete_goal` must follow a ready result as a separate call. An unmet
checklist returns `goal_progress_required`. The existing verified-command and
schedule-conflict codes remain available. During automatic model recovery
an exact repeat of a recent operation can return `goal_check_effects` until
a fresh inspection succeeds.

For an active `/goal --verify` objective, `status.goal_verification` is an
object with `state` (`pending`, `failed`, `passed` or `stale`). A confirmed
failed command includes its positive `exit_code`. A `passed` check can precede
goal completion. A `stale` result needs another check. A null value clears
the projection when there is no active verified goal. The field carries no
command or tool output.

`usage` is the composer meter. `context_tokens` is the **last manager prompt**
(workers, the namer, the next-step suggestion and the reviewer have their own prompts and would lie).
`context_window` is the selected model's limit, or `0` when nobody has said.
When it is `0` the ring still draws a growing arc (scaled by the compact
character budget) but the label stays a count, not a fake percentage.
`turn` / `thread` are billed totals from `llm_calls` (in, out, cached, thinking,
call count). A new conversation is all zeros. `context_chars` /
`context_budget` on the thread object, when present, are the rune compact hint
and are not these token counts.

`GET /api/threads/:id` still computes `context_chars` when a conversation is
opened. It uses the same `replayHistory` path as the next model turn: the rune
counts of the trimmed goal and compact summary, plus each retained replay
user/assistant message's `Content` after the active compact watermark. Retracted
steering is excluded and missing manager answers from stored `agent_message` events are
included. Previous tool calls/results are excluded; this value is independent
of `usage.context_tokens`. Replay queries filter out tool-message bodies and
unrelated event kinds before reading them. No response fields have changed.

The PC opens the existing tail-log request in parallel with this detail
request. A successful tail page removes the transcript skeleton immediately;
context usage, status, turns and follow-ups merge as their requests finish.
Switching conversations or rewinding invalidates obsolete responses, and late
metadata cannot replace a newer transcript or mark another conversation running.
When the tail contains only tool activity, the existing visible-history paging
continues with the same page limits and event ordering.

### `PATCH /api/threads/:id`

Body may contain `title`, `provider_id`, `model`, `reasoning_effort`, `archived`,
`pinned`, `project_id`, `goal`, `goal_edit`, `goal_resume`, `plan_mode`,
`plan_markdown`, `expected_plan_markdown`. An empty title is rejected; an unknown `provider_id` or
`project_id` is rejected. `model` is the name this conversation sends from the
next turn. Empty follows a user-configured default (`models.account_model`, or
the provider's own `model`). It does not follow a later change in account
catalog order: that order is stored on the conversation the first time a
concrete name is required. `reasoning_effort` is
one of `""` (inherit), `none` (off), `low`, `medium` or `high`. An empty string clears
the override, and any other value is rejected the same way an unknown provider
is. An empty `project_id` takes the conversation out of its project; from then on
it works in its own workspace again. Set `pinned` to `true` to pin a project or
standalone conversation, or `false` to unpin it. The server sets `pinned_at` on
pin and clears it on unpin. `goal` is the standing objective (empty
clears it); it is recorded as a `goal` event, resets completion/block/cap/auto-continue
counts, and is pursued from the next model round until `complete_goal`,
`block_goal`, or a clear. The composer starts that round immediately when
idle. Clearing also interrupts a running turn. Setting while a turn is
running steers the new text into this turn's context, not only the next.
`goal_edit: true`
with `goal` changes the text without reopening pursuit (a completed goal is
still reopened). A running turn is steered so the new text is in this turn's
context, not only the next. `goal_resume: true` starts the next turn for an
open objective (blocked, capped, idle, or completed in error), resetting both the
consecutive automatic-turn budget and the independent scheduling-claim failure
budget. Ordinary sends do not reset either budget while the goal is paused.
A missing goal is
rejected. Responds like `GET`.

`plan_mode: true` enters planning while idle (`409 busy` if a turn is running).
Planning unmounts write/edit/exec and similar tools. The manager cannot
send peer messages or change schedules. Discovery, inbox reads,
`propose_plan` and `ask_user` stay available.
An open `/goal` is paused (`goal_capped` / interrupted-class). `plan_mode: false`
leaves planning and keeps the draft without starting or approving any work.
Only the turn admitted by the implementation endpoint carries the saved plan
as an execution instruction. `plan_markdown` is a human edit of the
plan body while `plan_mode` is true (file + column + `plan_updated` event).
Human edits and `propose_plan` submissions must contain 1 to 100,000 Unicode
code points after trimming outer whitespace. An overlong draft is rejected
in full. The previous saved body stays intact. A plan saved by an earlier
version above the limit must be edited before it can be implemented.
Both HTTP paths return `400` with `code=plan_too_long` and the numeric
`limit`. The Web editor retains the rejected edit for correction. The
standalone terminal plan tool only makes a draft available for approval
after a successful save and while planning is active.

For a conditional edit, send just `plan_markdown` and `expected_plan_markdown`
in the same PATCH request. Both must be single JSON strings. The latter is
the exact saved text when the editor opened, including whitespace, or the
empty string for a new draft. A different draft or closed planning session
returns `409 plan_changed` before any file, thread or event update. Other
thread changes must be submitted separately. Omitting the expectation
preserves unconditional edits for older clients.

The Web editor captures that original text when opened. Blurring an
untouched draft does not send a save, even after a live update. On a conflict
the editor keeps the local changes and requests the new saved version.
Copy any text to retain, press Esc to discard the local edit, then start
a new edit from the saved version. There is no automatic overwrite.

### `POST /api/threads/:id/compact` → `200`

Folds older replay into a briefing for later turns. The transcript the human
sees does not change: events stay. Recent messages
(`swarm.compact_keep_messages`, default 6) stay verbatim. When the conversation
already has a rolling session briefing (`session_memory` on the thread), that
text supplies the compact view without a second summarizer request
(including a `/goal` wrap-up when there is not enough replay to fold).
Both manual and automatic folds refresh public Gateway quotations from
completed delegated calls. The `compacted.summary` disclosure includes their
Trace event numbers and whole quoted answers when space permits. An ellipsis
beside a reference marks an omitted body. Internal instructions, worker
evidence, hosted reasoning and ordinary tool result bodies stay out of that
disclosure. The existing `through_seq` remains a replay-message boundary.
A briefing that is a `Tool:`/`Human:`/`Assistant:` transcript or pasted exec
JSON is refused: the thread is unchanged and `compacted` carries `err`.
Manual and automatic compression resolve the same `compact` binding.
LOCAL also uses this binding to refresh the rolling session briefing.
For personal conversations the legacy `swarm.compact_provider` and
`swarm.compact_model` settings come next, then the signed-in Gateway
assignment or the current model when signed out. The summarizer is streamed.
Silence between chunks uses that endpoint's `timeout_seconds` (idle, next
byte), same as any other model call. A timeout is recorded on the `compacted`
event and the thread is unchanged.
Responds like `GET`.

The same fold also runs **during a turn**, before a manager model call, when
billed or estimated prompt tokens exceed the compact trigger. A confirmed
context window triggers at `goal_auto_compact_percent` of that window (default
80), with `max(compact_output_reserve, max_completion_tokens)` (defaults 8192
and 64000) reserved when the window exceeds that amount. The completion cap
counts toward the window. Chat Completions sends it as `max_tokens` and
Responses sends it as `max_output_tokens`.
An unknown window (`0`) uses `swarm.auto_compact_tokens` (default
80000). Automatic checks and **Run now** also use this value as an upper
bound on the known-window trigger before every manager request. The catalog
window is unchanged. The trigger starts compaction. The retained tail, tool
definitions and current input can still exceed it. A context-length rejection lowers that model's stored window to the
stated maximum, or to the rejected prompt size when the error has no number,
and never raises it. The turn still folds once and retries even when the
stored window does not shrink — the local token estimate can sit under the
line while the endpoint already counted the prompt as too long. Older
replayable tool results are cleared first; if that is not
enough, the session briefing is caught up and copied in, and only then is
eino's summarizer used. That path is not this endpoint: the UI hears a live
`compacted` event (`seq` 0, `phase: "start"`) and then a stored one with
`auto: true` and the token counts.

`409` with `code: "busy"` while a turn is running. `409` with
`code: "nothing_to_compact"` when there is not enough replay to fold and no
accepted session briefing to copy (already short, or already compacted through
the same tail).

### `DELETE /api/threads/:id` → `204`

Deletes the conversation, its transcript and its events. Its workspace directory
goes too **only when zwai created it**: a conversation in a project shares that
project's directory, which may be the user's own repository.

### `PUT /api/threads/reorder` → `200`

Body `{"ids": ["th_a", "th_b"]}`. Pins that order in the sidebar group those
ids belong to. Unknown ids are
`404`; a repeated id is `400`. An empty list is a no-op. `?project=<id>` on the
same URL filters the response the way `GET /api/threads` does. The sidebar
sends the ids of one group (Recents or one project) and lists everything
afterwards. Responds `{"threads": […]}`.

### `GET /api/threads/:id/side-chat` → `200`

Return the saved side-chat exchanges for the named conversation as
`{"exchanges":[{"question":"…","answer":"…"}]}`. An unknown thread returns
`404`. The list is independent of the main transcript.

### `POST /api/threads/:id/side-chat` → `200`

Ask a text question about the named conversation. Send
`{"question":"…","quote":"…","history":[{"question":"…","answer":"…"}]}`.
`quote` and `history` are optional. The nonblank question and the quote may
each contain up to 4096 UTF-8 bytes. Send at most four complete exchanges,
oldest first, with answers up to 8192 UTF-8 bytes each. The JSON envelope is
limited to 384 KiB. Optionally send `provider_id` and `model` together to
select a model for this request without changing the conversation.

With a quote from one saved message, send `quote_source: {turn_id, seq}`
to include up to 4096 UTF-8 bytes of that message alongside the quotation.
The source is read from the named conversation even when it falls outside
the recent transcript preview. If the source is unavailable, the quotation
is still sent to the model.

The model receives a bounded snapshot of that conversation's task context:
its goal, current request, recent original user messages and manager replies,
recent tool results and worker findings, project notes and the recorded skill
index, where available. It may call `search_task` to look through that same
conversation's user messages, manager and worker text, and tool results, and
`skill_view` to read one indexed skill. Those lookups do not record skill use
or change notes. If the supplied reference is sufficient, the first request
can return an answer directly. Otherwise one batch may request up to four
lookups. One fresh, tool-free request receives the task snapshot and those
results as reference data and answers the original question. Reasoning,
diagnostics, attachments and other conversations stay out. With no model
override, an active turn supplies its saved selection and an idle conversation
supplies its current one. If neither the request nor settings chooses a thinking
level, the model's advertised thinking-off mode is used when available. The
default response is `{"answer":"…"}`.
With `Accept: text/event-stream`, each `delta` event carries `{"text":"…"}`,
with optional `"replace":true` when the first final-answer text replaces prose
that preceded a lookup. A `done` event carries the bounded `{"answer":"…"}`.
At a recognized output limit, visible answer text without a pending tool call
may complete with a truncation marker. After a delta,
failure is an `error` event with `error` and `code`; an earlier failure uses
the ordinary HTTP error response. Only `done` completes an exchange. Both
response modes use `Cache-Control: no-store`.
Side chat works during a running turn or a pause for human input. It uses a
separate model request. Its only tools are the read-only lookups above; it
creates no turn, event, queued follow-up or answer to a main-task prompt.
A successful answer is stored on that conversation and returned by
`GET /api/threads/:id/side-chat`. Closing the panel or switching conversations
does not delete it. The client can cancel the in-flight request without
stopping the main task. A cancelled request does not store its answer, even
if the model had already finished. If the history write fails, the request
fails and the answer is not stored.

Invalid input returns `400 invalid_side_chat`, an oversized body returns
`413 invalid_side_chat`, and an unknown thread returns `404`. During startup
restoration the standard `409 restoring` applies. The engine admits at most
four simultaneous side requests across HTTP and Pairlink. Excess HTTP requests
return `429 side_chat_busy`.
An unavailable answer returns `502 side_chat_unavailable`. A timed-out
request returns `504 side_chat_timeout`; the side call has a 90-second budget
and can also end sooner at the provider boundary.

### `POST /api/threads/:id/translation` → `200`

Send `{"text":"…","translation_mode":"bilingual","context":{"before":"…","after":"…"}}`.
The optional `translation_mode` selects the output language.

| Mode | Requested output |
|---|---|
| `zh`, empty or omitted | Translate English into Simplified Chinese. Streaming adds the English explanation described below. Legacy JSON requests retain Chinese notes and word senses. |
| `en` | Translate the entire Chinese or mixed Chinese-English selection into natural English. |
| `bilingual` | Give the full Simplified Chinese translation first, followed by a brief English explanation in context. Include a bilingual example only when useful for a word or expression. |

Unknown modes return `400 selection_translation_invalid` before model dispatch.
The optional `context` contains the immediate neighbours of this occurrence. Either side may be
omitted. Each side is limited to 240 Unicode characters independently of
`text`. Exceeding either limit returns `400 selection_translation_too_long`.

Send `Accept: text/event-stream` to receive `delta` events with
`{"text":"…"}`. Append each fragment unless it includes `"replace": true`.
A `done` event carries the full `{"text":"…"}`. Before the first preview,
failures use normal HTTP errors. After it, an `error` event carries the
same safe fields plus `status`. Discard previews on error or premature EOF.
English selections with missing or misordered sections get at most one
format correction within the shared 60-second budget. Only a complete
result is accepted. The offline echo remains available for testing.

Without SSE the response is `{"text":"…"}`. Both paths set
`Cache-Control: no-store`. The value is
plain text and may contain line breaks. The model uses the neighbouring
fragments only to resolve the meaning of the highlighted text.
The request writes no event, queued follow-up or Trace row. The model
receives no tools.

With no running turn, the request uses the conversation's provider, model, and
reasoning effort. While the latest turn is running and both its provider and
model are set, that turn's selection is used instead. Gateway conversations
resolve the translator on their own source, including legacy role-off
behavior. For a personal provider, a saved LOCAL `translation` binding
wins. Otherwise, while signed in, the client uses the original Gateway
catalog's translation assignment or the preset if that is the only source.
`model_policy.defaults.translation` in metadata and settings exposes this
default separately from saved bindings. Denied or missing assignments do
not cause a retry on a different service. Paired phones use the same rule.
The call budget is 60 seconds. At most two translations
run at once.

The text is trimmed. Blank text is `400 selection_translation_invalid`. More
than 8000 Unicode characters is `400 selection_translation_too_long`. A body
over 96 KiB is `413 selection_translation_too_long`. A missing conversation is
`404`. A signed-out FOFA install is `403 login_required`. A disabled feature returns
`403 selection_translation_disabled` before requesting a model. `model_policy.selection_translation`
reports the saved preference in PC metadata and phone model-policy replies. A third concurrent
call is `429 selection_translation_busy`. An empty or tool-shaped model answer
is `502 selection_translation_unavailable`. A timeout is `504
selection_translation_timeout`. Those errors use a fixed message and do not
include upstream text. Closing the request cancels generation.
Streaming rejects answers over 12000 Unicode characters. Legacy JSON
clips at that limit.

Timeout and unavailable responses can include `translation_failure`. The
outer status and code remain compatible with older clients. For example,
`{"reason":"first_byte","seconds":15}` means the model service did not
send response headers within the configured wait. The optional fields are

- `reason` identifies `first_byte`, `idle`, `deadline` (the overall translation
  budget), `timeout` (unspecified stage), `connection`, `login`, `model`
  (access or availability), `empty` (no usable text), `format` (invalid bilingual sections), `blocked` (confirmed
  filter), `http` or `unknown`.
- `seconds` gives the applicable budget for the first three reasons.
- `http_status` gives the upstream HTTP error status for `http`. A bare 403
  indicates access denial and does not establish a content filter.

Clients render localized advice from these fields and known application
codes. They never render arbitrary provider messages or raw payloads.

### `POST /api/threads/:id/decision` → `200`

Ask the fixed decisions role about the current conversation. There is no
request body and nothing to configure. The server uses the conversation text
and records the answer as a `decision` event in that conversation. The
response is `{"text":"…"}`. Desktop and phone do not offer this call: there is
no composer control, settings row, account-model count, or role list entry.
A conversation that cannot call it returns `404 decision_unavailable`.
Signed-out FOFA returns `403 login_required`.

### `POST /api/threads/:id/turns`

## Turns

### `POST /api/threads/:id/turns` → `202`

Body `{"text": "…", "images": [{"name": "clip.png", "mime": "image/png", "data": "<base64>"}], "files": ["uploads/notes.md"], "from_event_seq": 12, "model": "shown-name"}`.
Optional `model` is the name the composer is showing. It is stored only when
the conversation's model is empty and the provider has no user-configured
default. A stored model and a settings default both win, so this field cannot
retarget a conversation by itself.
Optional `history_report:true` explicitly requests a source-bound history
report for this turn. The project menu creates an explicitly titled thread in
the selected project and sends this flag without transferring or clearing the
existing composer draft. The request marker commits with the turn and input
before model execution. A busy or storage-refused request leaves no report
turn or marker. This request cannot become an ask answer,
a follow-up, steering, or a goal/plan command. A busy target returns `409 busy`
unless an explicit `from_event_seq` edit is being admitted. A report edit
inherits the original turn's explicit choice even if the client omits the flag
or sends false.
`POST …/steer` rejects `history_report:true` with `400`.

`from_event_seq` is an edit of the identified chat input. The cut, replay
marker and replacement are committed together. Composer commands are refused
in an edit. If execution fails after the commit, the response still identifies
the accepted replacement and its failure appears on that turn.

`409 plan_changed` means planning mode changed while the turn was being
prepared. For an edit the replacement's mode is checked inside the history
transaction, even when leaving or entering planning after the last thread
read. A refusal leaves the original messages and pending queue intact and
emits no rewind. Keep the draft and any `planning_only` restriction when
retrying. An edit begun in planning requires planning again.

In this mode, the manager must query original history and submit the strict
versioned source-report protocol. Only this flag (or a Registry the turn
actually inherited from such a turn) selects that protocol: an ordinary turn
may call `query_history` for leads and still publishes its ordinary answer.
Both schema and data reads reject a retained tool whose conversation was
removed or moved to a different project. The next tool uses the new scope.
An invalid UTF-8 label or TEXT value fails the query without a partial row.
For arbitrary bytes use a BLOB projection.
Project-bound SQL views cannot read another project's
records; standalone conversations keep the global history view. The public
turn answer is host-rendered complete evidence plus labelled proposals, not
the model's raw JSON. A model suggestion/citation is not approval or a semantic
support guarantee. Invalid references, missing/changed sources and complete
output-budget failures withhold the answer via the existing durable correction
and Continue/Stop path. See `C-036` and [source identities](DATA_MODEL.md#source-bound-reports).

`text` may be empty when `images` or `files` is not, or when `from_event_seq`
points at a `user_message` that still has its original images. Each image
(PNG/JPEG/GIF/WebP) must decode a first frame within a canvas of 33,554,432
pixels. Both the MIME claim and any explicit type in a base64 data URL must
match the image. At most 8 images, 8 MiB each after base64 decoding. They are
**visual input** for the conversation model, stored under
`$ZWAI_HOME/inputs/<thread>/` and referenced by the sent message. A queued
image follow-up supplies the same visual input when it starts. `files` are
workspace-relative paths of uploads attached to **this**
send (always under `uploads/`). They are named on the user message so the
model reads those first instead of scavenging older leftovers in the same
folder. Unknown, escaped, or non-upload paths are `400`. At most 32 files.

A `text` that is `/goal <objective>` is the slash command, not a chat line.
The name is the ASCII identifier after `/` (or the fullwidth solidus `／`,
or the CJK punctuation comma `、` a Slash key emits under Chinese
punctuation);
the rest is the objective, space optional so a glued CJK IME string still
matches. That pins the standing objective and starts pursuit when idle, or
steers the live turn. Command arguments are not parsed as another command: a
leading goal may contain a literal `/goal` or `/plan` in its objective. The stored
`user_text` is the complete objective. Bare `/goal`
is `400`. `/goals …` is still an ordinary message.
The standalone suffix `<objective> /goal` also sets the objective, using
the preceding text; trailing whitespace is allowed. An explicit new goal
replaces a completed objective and starts pursuit again. Normal messages
retain the completed state. HTTP and paired-phone sends use the same engine
command parser, including steering while a turn is running. An idle PC composer
submits one complete command through the existing send endpoint; it does not
PATCH a goal and then send its argument as a separate message. Goal commands
use the existing steer endpoint, including a permitted goal update while an ask
remains pending; they never submit that command as the answer. Plan entry uses
the existing start-turn endpoint, so a newly busy or awaiting-answer target
returns `409` and retains the draft. Busy goal edits and clearing keep their
existing PATCH behavior.
Goal commands accept text only. Images or files on a goal-command send are
rejected before changing the objective, including while the conversation is
running; clients must retain the original draft and attachments on that error.
The paired-phone composer also rejects a recognized `/goal` or `/plan` when
at least one selected-text quotation is nonblank. It checks the editable text
before adding `<selected_text>` / `<user_request>` blocks, clearing the draft,
uploading attachments or invoking send/steer. The localized local alert is a
refusal, with the original text, quotations and selected files retained; no
goal mutation or RPC success is implied. The user removes the nonblank quotations
or changes the request into an ordinary message, then explicitly retries. This
adds no API/RPC parameter or error code,
does not reinterpret ordinary quoted messages, and does not change pure-text
command semantics (`C-009`, `C-033`).

`from_event_seq`, when set, names a stored `user_message` to replace. Failure
Retry does not use this field; it continues the failed turn through
`POST /api/threads/:id/retry`. The named event and everything after it is deleted (later turns, their messages and
model-call rows, and any queued follow-up). Metadata attributed to a removed
turn is removed even if its event preceded that turn's user message; earlier
retained turns keep their evidence. A compact briefing whose
`compact_through_seq` landed in the deleted range is cleared, and so is a
session briefing whose `session_memory_through_seq` did. Sequence
counters are **not** wound back, so a live `Last-Event-ID` still lands on new
events. A running turn is interrupted first, so this is not `409 busy`. A
seq that is not a `user_message` is `400`; a missing seq is `404`. Original
pasted images are reused when the body has none, except for IDs listed in
`remove_image_ids`. The desktop and web editors let users remove individual
images before resending. Cancel discards those changes. Removing every image
requires nonblank text or another input. `POST …/steer` ignores this
field. The cut is stored as a `rewound` event (`text` is the cut seq) with a
seq above every removed row, before the replacement `user_message`. Clients
drop everything from that seq up to the marker; one that lagged or reconnects
with `Last-Event-ID` / `since` gets the marker on catch-up, and a later engine
restart cannot reuse a removed seq.
Returns the created turn immediately:

```json
{"turn": {"id": "tn_cd34…", "thread_id": "th_ab12…", "status": "running",
          "user_text": "…", "provider_id": "default", "model": "some-model",
          "reasoning_effort": "high",
          "started_at": "2026-09-15T11:31:00.100+08:00"}}
```

`202`, not `200`: the answer arrives on the event stream, because a turn
routinely outlives the request that started it. `409 busy` while one is
running, unless the body carries `from_event_seq`.

### `POST /api/threads/:id/steer` → `202`

Body same as a turn (`text` + optional `images` + optional `files`). Delivers guidance to the running
turn, injected at the next model boundary — by itself it never interrupts an
in-flight model call or tool. The `steer` event is recorded when the send is
accepted (queued), with `images` as `{id,name,mime}` handles. Attached `files`
are named on that steer the same way as on a new turn. The UI pins that bubble
under the live working line until the manager starts another model round; it is
not mixed into the turn body while it is still sitting in the inbox.

This is **Steer** / ⌘Enter, not ordinary Enter. Enter while a turn is running
hits the follow-up queue instead. **Interrupt** on that pin
(`POST …/preempt`) aborts the current manager tool or generate so every unread
steer lands on the next model call of **this** turn. **Delete** on one bubble
(`DELETE …/steers/:seq`) retracts that inbox item; the manager never sees it.

```json
{"steered": true}
```

If nothing is running it **starts a turn instead** and answers
`{"steered": false, "turn": {…}}`. A Steer click that lost the race to the turn
finishing still lands.

### `POST /api/threads/:id/preempt` → `202`

Aborts the current **manager** tool call or in-flight generate so unread
steering is drained on the next model call of this turn. Sub-agents stay up.
Stop (`POST …/interrupt`) is still the turn cancel. `409 idle` when nothing is
running; `409 no_steer` when the inbox is empty.

```json
{"preempted": true}
```

The timeline records `steer_preempted`. Interrupted tools get a synthetic
`tool_result` (`the user interrupted this tool before it finished`) rather than
killing the ReAct graph. That result is recorded when the tool context is
cancelled, including when the tool is blocked in a syscall and does not
return. Stop (`POST …/interrupt`) uses the same cutoff: cancelling the turn
finishes it without waiting for that call. A result the tool produces later
is discarded.

### `DELETE /api/threads/:id/steers/:seq` → `204`

Retracts one unread `steer` whose timeline seq is `:seq`. The `steer` event
stays on the log; a `steer_retracted` row with `text` `{"seq":N}` follows, and
the `[steer]` **message** for that seq is dropped so replay does not feed it
back. `400` when `seq` is not a positive integer. `409 idle` when nothing is
running. `404` when that seq is not an unread steer on this turn (already
consumed, already retracted, or never existed). Duplicate captions are
disambiguated by seq, not by text.

### `PATCH /api/threads/:id/steers/:seq` → `200`

Body `{"text": "…"}`. Replaces the caption of that unread `steer` in place.
The desktop app does not call this for the pencil: it retracts the steer and
loads the caption into the composer, then Enter queues a follow-up.
The inbox slot does not move, so the manager cannot read the old words in a
gap before the new ones arrive. Images already on the steer stay. The original
`steer` row stays on the log; a `steer_revised` row follows with `text`
`{"seq":N,"text":"…"}`. An unchanged caption is a no-op and writes no row.
Empty text is `400` unless that steer already carries images. `400` when
`seq` is not a positive integer. `409 idle` when nothing is running. `404`
when that seq is not an unread steer on this turn.

```json
{"revised": true}
```

### Follow-ups

A follow-up is a message typed while a turn was already running. After that
turn completes or fails, the oldest queued human message starts as a separate
turn. This also applies to a failed scheduled check; dequeueing does not rewrite
its error or run result, or rearm, cancel or unpause its future wake. A failure
without queued human input does not
authorize an automatic retry. The live turn's own
user text is not queued: a leftover Enter or an IME restoring the committed
string must not schedule the same request again. ⌘Enter (and Steer on a waiting
row) injects into this turn and drops a queued copy of that text. Stop, cancelled
turns and engine restart leave the remaining queue in place. Steer on a leftover
row starts that text as the next turn; Stop does not flush the rest by itself. Refresh, a crash, or quitting the app does not
lose it: the rows live on the conversation and run after a leftover turn
finishes. Editing a waiting row and submitting it moves that message to the
back of the FIFO. Pasted images are not queued (the row is text-only) — they
steer.

### `GET /api/threads/:id/followups`

```json
{"followups": [{"id": "fu_ab12…", "thread_id": "th_ab12…", "seq": 1,
                "text": "…", "planning_only": false, "created_at": "2026-09-16T12:00:00.000+08:00"}]}
```

Oldest first. An empty list is `[]`. The Web queue list, enqueue, edit
and queued `deliver` replies include `planning_only` on each row. It reflects
the committed restriction even when the request omitted it or sent false.
Treat a missing field from an older server as unknown. A client cleaning up
a duplicate may only remove a plain text row with an explicit false value.
Pass the displayed `expected_seq` to DELETE, including a zero revision.

### `POST /api/threads/:id/deliver` → `202`

Takes an ordinary composer message with the existing `text`, `images`,
`files` and `model` fields plus `mode`. Use `queue` for normal send
(returns `followup` when a turn is running, or `turn` when starting one).
Use `steer` or `interrupt` with `expected_turn_id` to attach input to
the current turn. The result includes `turn_id` and `steer_seq`.
`preempted: true` means an underway manager step was cancelled. A changed
turn returns `409 delivery_turn_changed`. `steer_consumed` references
the steer event's seq when the manager assembles the next model input.

The paired phone uses the `deliver` RPC with the same mode/expected-turn
fields, staged `puts` for attachments, or `followup_id` to select one
queued row. Its acknowledgement includes `delivery` and the current
`followups`. Queue replies and Watch status can carry
`followup_snapshot: {epoch, seq}` to order those rows independently of
the transcript sequence. A Watch ready can establish the new engine epoch.
Older hosts can omit the snapshot identity. A request for a queue row
supplies its ID only as input.
Before claiming phone uploads, the PC checks the delivery parameters,
image batch and destination. A malformed delivery or a conversation already
missing at this check leaves the upload IDs available on the same link and
writes no attachment. After the claim, file writes and turn admission are
separate operations. A later turn change or storage error does not restore
the uploads.

Desktop queue rows send `mode` and `expected_turn_id` to the existing
follow-up steer endpoint below. A bodyless POST retains the older
send-now behavior when the thread is idle.

### `POST /api/threads/:id/followups` → `202`

Body `{"text": "…"}`. Appends one waiting message. `409 idle` when nothing is
running — the composer then starts a turn instead. `400` for an empty body.

```json
{"followup": {"id": "fu_ab12…", "thread_id": "th_ab12…", "seq": 1, "text": "…",
              "created_at": "…"}}
```

### `DELETE /api/threads/:id/followups/:fid` → `204`

Drops one waiting message. `404` if it was already flushed or never existed.
Paired `followup_drop` obeys the same recovery and backup admission rules as
the desktop deletion. A refusal leaves the queue row in place.

### `PATCH /api/threads/:id/followups/:fid` → `200`

Body `{"text": "…"}`. Saves an edited waiting message and moves it to the back
of the FIFO (new `seq`, same id). Empty text is `400`. `404` if it was already
flushed. The conversation does not have to be running: leftover rows after Stop
are still editable. The desktop tray does not call this: clicking a row
deletes it and loads the text into the composer, and Enter enqueues a new
follow-up.

```json
{"followup": {"id": "fu_ab12…", "thread_id": "th_ab12…", "seq": 3, "text": "…",
              "created_at": "…"}}
```

### `POST /api/threads/:id/followups/:fid/steer` → `202`

Pulls that waiting message into the running turn (same injection as
`POST …/steer`). The row leaves the queue. If the turn has already ended, the
same click starts that text as the next turn (`steered: false` plus `turn`).
The queue row is removed only when the matching revision commits with a
steer receipt or a successor turn and its input. A refused start leaves the
waiting row available.

For a manual selection pass `expected_followup_seq` in the JSON body.
Use the displayed row's `seq`, including zero. The field may appear alone
when sending a stopped row, or with the mode, turn and planning fields.
`POST …/deliver` also accepts it with a selected `followup_id`. A changed
row at selection returns `409 draft_followup_changed`. Fetch the new queue
and let the user choose again. Without a revision an older client can only
select the ID. A later concurrent change still prevents the original
transaction from claiming the updated row.

A missing waiting row is `404 followup_unavailable` with `thread_id`,
`followup_id`, `request_id`, `method` and `route`. It may already have been
sent or removed; the response is not a successful injection and never resends
its old text. An unknown conversation remains `404 thread_not_found`. The PC
client coalesces concurrent Steer clicks on the same conversation/row and
refreshes its queue after a stale-row response, reporting whether refresh
succeeded. Automatic delivery claims the oldest eligible row while its own
predecessor still owns the idle slot.

### Planning restriction on incoming messages

The optional JSON boolean `planning_only` on `turns`, `steer`, `deliver`,
`answers`, queue creation, queue edits and queued steering carries the
sender's planning restriction. For a queued Steer click without an explicit
delivery mode, use a body of `{"planning_only":true}` or the existing empty
request for an unrestricted click. False or omission cannot override the
mode observed by the HTTP handler before reading the request or a stored
row's restriction. The current mode still applies to older clients.
If planning has ended, a stale send can return `409 plan_changed`.
Refresh the conversation and keep the draft. Do not retry as execution.
Image generation remains unavailable under a planning restriction.

To copy unread steering text, pass the original event sequence as
`from_steer_seq` in the editing snapshot. It must be positive and cannot
be combined with `from_followup`. The server resolves the steer in the
draft conversation and checks the originating turn, treating an unknown
mode as restricted. The current conversation and click can narrow scope.
The sequence applies only to this save. Successful storage does not
establish that the manager has not read it. Retract the original steer
separately and keep an uncertain copy if retraction is unconfirmed.

When moving a text-only queue entry into the PC composer, include
`from_followup: {id, seq}` in the draft PUT snapshot and `planning_only: true`
if the click occurred in planning. The ID and sequence belong to that
conversation. The source is checked during PUT and does not become part
of the saved snapshot. The returned draft also carries the restriction
from the selected revision or the current mode. After saving, send
`DELETE /api/threads/:id/followups/:fid?expected_seq=N` for the same
sequence. Zero and negative sequence numbers are valid. A malformed or
repeated sequence parameter returns 400. A missing or changed revision
on either step returns `409 draft_followup_changed`. Refresh the queue.
On a failed second step mark the saved copy uncertain. DELETE without
the parameter still removes the current item by ID.

An existing row queued or revised in planning requires a planning turn.
An older row without a recorded mode has the same restriction. Outside
planning, starting the row, steering it or requesting interruption with it
returns `409 followup_planning_required`. The phone's `followup_steer` and
`deliver` return the same code. The row stays in place, with no interruption.
Automatic delivery stops at a restricted head. Returning to planning permits
delivery. A PATCH of the same row cannot grant execution. A fresh queue
request that observes planning before falling back to an idle start can
return this conflict before any row has been created.

```json
{"steered": true}
```

```json
{"steered": false, "turn": {"id": "tn_cd34…", "status": "running", "…": "…"}}
```

### `POST /api/threads/:id/interrupt` → `202`

Cancels the running turn, or stops its parked worker registry after the manager
has already ended. A running turn keeps its transcript and becomes `cancelled`.
An outstanding `ask_user` retains its original tool call ID and receives its
cancellation result before the turn ends. An accepted answer keeps precedence.
Stopping parked workers preserves the manager's existing terminal status,
including a failed scheduled check's error. `user_stop_requested` and cleanup
remain authoritative over worker-retention receipts. `409 idle` means there is
neither a running turn nor a parked registry to stop.

### `POST /api/threads/:id/continue` → `202`

Body `{continue, expected_turn_id?, continue_pause_id?}`. Answers a pause at the manager's tool-round cap
(`max_iterations` on the event stream). `true` extends the current turn by
another `swarm.manager_max_iterations` rounds; `false` ends it as `cancelled`
with a short "stopped after N tool rounds" rather than eino's graph error.
The same endpoint also answers `reason:classification_deferred`: `limit` is
rounds already used and `extend_by` is the configured next slice. Clients
hide both counts and the round setting for this reason. The optional `max_iterations.detail` carries `security_guard`, `forbidden`, `content_filter`,
`unavailable` or `attempts`. For blocked verification (`security_guard`, `forbidden`,
`content_filter`), ordinary turns without pending workers or an executable owner end
directly with `model_request_blocked` instead of pausing; turns with pending workers
pause and display the friendly shield safety notice. Missing or unknown values give a generic
verification pause. A decline ends the turn as `cancelled` with `interrupted`.
Steering while paused also continues. Each pause accepts one decision.
Current clients send both identifiers from the visible pause over HTTP and
Pairlink. Status and Watch snapshots expose `continue_pause_id`; the ordinary
`max_iterations` event carries it, and a worker collection pause uses its
existing `wait_id`. A restored ordinary pause gets a new identifier. Legacy
clients may omit both fields and address the current pause. One field alone
returns a bad request. `409 idle` also covers a request whose identifiers no
longer match the pending pause.

普通回合因未收取 worker 而重复提前结束时，也使用同一 `max_iterations`
收取暂停，`reason:workers_uncollected`，保留同一 running turn 与原 worker 请求。
仅当全部 pending 是已知运行 generation 且本 turn 尚未自动唤醒时，等待
所有绑定 generation 终态并持久化 `workers_collection_resumed`，自动继续一次
收取；这不结清结果，也不重置纠正额度。其他情况等待人工；`continue:true`／
steer 再授予一次纠正，`false`／Stop 取消。重启保留等待身份与自动额度，不能
把恢复当作新的 Continue。普通步数暂停保持人工继续。

```json
{"continued": true}
```

### `POST /api/threads/:id/answers` → `202`

Body `{expected_turn_id?, call_id?, answers}` or
`{expected_turn_id?, call_id?, text}`. Clients send the turn and call they are
displaying. Legacy clients can omit the identities to address the current
question. `answers` is `{ "<question_id>": { "answers": ["label or free text"] } }`.
Question IDs are the host-normalized IDs (`test-window` becomes `test_window`),
not necessarily the spelling in the model's raw `ask_user` tool call.
Option IDs use the same normalization; an omitted or unusable ID falls back to
the normalized label. PC and phone apply this host rule to both live and
replayed tool calls. A question may include `recommended_option_id` referencing
a regular option. The clients put that option first and display a localized
suffix. Answers carry the original option label.
`text` is Other for every unanswered question (composer Enter while waiting).
Blank text leaves the question unanswered. `409 idle` means there is no
question waiting. `409 ask_mismatch` means the identity changed or the answer
was already accepted. The same ReAct turn continues after the tool result.
In a parallel tool batch, one valid `ask_user` call can hold the human answer
slot. A refused sibling keeps its own call ID on the tool result.

An engine handoff retains an unanswered questionnaire under the original turn
and `call_id`. A synthetic interrupted-tool `outcome_unknown` is not an answer.
Legacy unknown receipts remain in Trace; recovery needs the matching unaccepted
human-pause checkpoint. A real accepted answer takes precedence in either
receipt/checkpoint order. Repeated answers do not create another model call.

```json
{"answered": true}
```

### `POST /api/threads/:id/plan/implement` → `202`

Send the exact saved Markdown the user reviewed. Preserve whitespace and
line endings. The plan banner sends this precondition with every click.

```json
{"expected_plan_markdown":"# Inventory\n\nReview the selected columns."}
```

For compatibility, a bodyless POST or `{}` explicitly selects the current
saved plan and cannot check what an earlier client displayed. An invalid,
blank, repeated or unknown field returns `400`. A mismatched draft or a
planning session that has ended returns `409 plan_changed` for a request
with a precondition. Read the current draft and obtain fresh approval.
Never automatically retry a conflict with the newer body.

Leaves planning, remounts implementation tools, and starts an execute turn
with a generic cue and the accepted `PLAN.md` in the manager extra. The
transition to execution, accepted draft and implementation marker commit with
turn creation. Recovery uses the marker to retain implementation identity.
An edit that wins during preparation also returns `409 plan_changed`.
A request for the latest draft without a saved body returns `400`.
A paused `/goal` stays paused.

```json
{"turn": {"id": "tn_cd34…", "status": "running", "…": "…"}}
```

### `POST /api/threads/:id/retry` → `202`

Continues the latest failed human turn from the context stored when that call
failed. Body `{"turn_id": "tn_…"}`. The same turn becomes `running` again.
Its stored user message, images and completed tool results stay; a trailing
tool call that never received a result is dropped before the next model
request. No new `user_message` is written and no later history is rewound.
The stream records `failure_continued` (`text` is
`Continuing from the failed step.`). The chat replaces that turn's failed
segment: it hides the error card and drops prior generation-interruption and
continue notices for the same turn so repeated Retry clicks do not stack
traces. Trace keeps every stored event. The turn's original provider and model
are reused. The current `max_completion_tokens` applies to the continuation.

The engine commits the reopened turn and `failure_continued` together before
acknowledging the retry. If storage rejects either write, the original failure
remains and the engine sends no model request. On restart a running retry
continues under the same ID unless it has since finished or been stopped.

A failed turn can resume only in its original mode. `409 plan_changed`
leaves it failed if the conversation is in another mode or the mode changes
during preparation. Return to the original mode to retry that turn.

`400` when `turn_id` is missing or blank. `409 no_failed_turn` when that id
is not the latest failed human turn, including an approved plan
implementation, a goal or schedule turn, a
cancelled turn, a turn with no stored user message, or a safety
refusal (`model_request_blocked` or a prior guard or filter message). `409 busy` while a
turn is running. `409 restoring` while startup recovery is in progress.

```json
{"turn": {"id": "tn_cd34…", "status": "running", "…": "…"}}
```

### `GET /api/threads/:id/turns`

Every turn of the conversation, oldest first. This is the open-screen list
that renders the "Worked for 12s" footers and the jump rail. `final` is
empty here. Engine-started rows (`goal_continue`, `schedule_continue`) also
have an empty `user_text`; a human row keeps its `user_text`. The stored
turn, Trace and the phone preview still return the answer and the protocol
prompt. The jump rail keys off a `user_message`, so engine-started rows share
the previous human tick.

Historical rows with a stored `retry_turn_id` include it as read-only
lineage. Failure Retry does not follow it. New turns omit `retry_turn_id`.
The start-turn request has no retry lineage field.

### `POST /api/threads/:id/review` → `202`

Reviews the conversation's most recent successfully completed turn again,
curating the project's memory from effective stored events and a bounded rolling
session briefing. Current notes are read after acquiring the review gate.
Successful-turn reviews also receive turn-attributed worker lifecycle context
derived from the full thread history. It shares the transcript budget but is
not an admissible source seq/quote for memory writes; failed-turn human-only
reviews do not receive it.
Manager memory writes no longer suppress automatic review. This explicit
endpoint also runs when auto-review is off; it does not select failed or
cancelled turns. Answers with the turn being reviewed
(`{"turn": {…}}`), not the outcome: the review is a background job and its
result arrives on the event stream as `memory_review`, the same way a turn's
answer does. A conversation in no project reviews into the shared skill
library (skills only). `409 idle` when memory is off globally, the
conversation's project has memory off, or there is no finished turn to read.

## Event stream

### `GET /api/threads/:id/log?before=<seq>&limit=<n>`

JSON page of stored events, **newest page, oldest-first inside it**. `before`
omitted or `0` means the live edge. Each later call with `before` set to the
first seq of the previous page walks upward. `limit` defaults to 80 and is
clamped to 200. Response:

```json
{"events":[{ "seq": 12, "kind": "user_message", "…" : "…" }],
 "has_more": true,
 "roster":[{ "seq": 4, "kind": "spawned", "agent_id": "worker-1", "…" : "…" }]}
```

A client using the raw event view can fetch one viewport of this tail, then
`GET /api/threads/:id/events?since=<last seq>` for live. Scrolling up fetches
the next older page. An empty conversation is `"events":[]` with
`has_more: false`. The live-edge page (`before` omitted or `0`) also sends
`roster`: every `spawned`, `finished`, `cleanup`, `workers_retained` and `error`
row whose seq is **not** already in `events`. A long turn's viewport is often only manager tools;
without those rows the Agents tab looks empty. `spawned` and `finished` rows in
this sidecar omit `text` (the worker prompt and result). `err` stays, and
`cleanup`, `workers_retained` and `error` keep `text`. Opening that worker
fetches the stored bodies. Older pages omit `roster` —
the client already has it, and mixing those seqs into `before` would skip
the tools in between. The client hydrates the Agents tab from `roster`
without inserting "Started" rows into the manager transcript. Sidecar ownership
receipts and errors reconstruct worker lifecycle state without inserting old
error bubbles or turn dividers; those belong to the contiguous event page. Clicking a worker whose tools are
outside the viewport fetches `GET /api/threads/:id/agents/:agent/log`.

### `GET /api/threads/:id/log?view=messages&before=<seq>`

Desktop and Web open on the latest manager message and its local work.
A page with `before` set reaches one preceding user input or nonblank
manager answer. Multiple answers in one turn are separate stops. Synthetic
scheduled-check inputs do not count. An active turn opens with the bounded
raw event tail for live controls. Ask cards, errors, plans and compaction notices
retain their event positions. `engine_restart_checkpoint` stays in that tail
and in older message pages so sequence identity is unchanged, but `text` is
empty: the query does not read the recovery payload. Trace and restart still
read the stored body. The initial roster is the same identity sidecar as the
raw log, so worker prompts and results stay out of it.

The response adds `before` (the oldest scanned seq, exclusive on the next
request) and `seq` (the newest scanned seq, used as the initial SSE `since`).
These bounds include deferred events. An older page returns ordered `events`
and may include `history_work` entries with inclusive `from` and `through`,
`turn_id`, `created_at`, `agent_ids`, a `thinking` flag and a `tools` count.
A summary can also carry `failed`. The initial `roster` sidecar supplies
workers before their creation or wait enters the loaded history.

### `GET /api/threads/:id/log?work_from=<seq>&work_through=<seq>&since=<seq>&limit=<n>`

Returns stored manager work inside the inclusive range, in ascending
sequence order. `since` is an exclusive continuation cursor (optional for the
first request). Continue with response `seq` while `has_more` is true.
Malformed bounds or cursors return `400`. Worker details use the worker
endpoint below.

### `GET /api/threads/:id/agents/:agent/log`

JSON list of that worker's stored events, oldest first. Empty array when
the id is unknown. `404` when the conversation is missing. The live-edge
conversation page is a viewport of recent tools; this is how the Agents
tab shows a worker whose `spawned` row has fallen out of that window
without walking the rest of the log.

```json
{"events":[{ "seq": 6, "kind": "tool_call", "agent_id": "worker-1", "…" : "…" }]}
```

### `GET /api/threads/:id/events?since=<seq>`

`text/event-stream`. Replays stored events after `since`, emits a `ready` event,
then streams live. Prefer the standard `Last-Event-ID` header — a browser
`EventSource` sends it automatically on reconnect, so resuming needs no client
bookkeeping. `since` is the fallback for a first connection at a known position.
The visible conversation can opt into scheduled-check observation with
`viewing=1`. The view is held until that connection closes. A historical
read or a connection without the opt-in never latches a scheduled check.

```
id: 41
event: reasoning
data: {"thread_id":"th_ab12…","turn_id":"tn_cd34…","seq":41,"kind":"reasoning",
       "agent_id":"manager","text":"…","created_at":"…"}

event: delta
data: {"thread_id":"th_ab12…","turn_id":"tn_cd34…","seq":0,"kind":"delta",
       "agent_id":"manager","text":"The three files…","created_at":"…"}

event: ready
data: {"seq":41,"status":{"running":true,"…":"…"}}

: keep-alive
```

`ready.status` includes `goal_verification`. Live changes are sent as
`event: goal_verification` with `{ "goal_verification": { "state": "pending" } }`
or `{ "goal_verification": null }`. This frame has no event ID and does not advance the conversation
cursor. Current progress comes from committed events through the delivered
sequence. A phone's open detail and watch ready carry the same field. Phone
live watch pushes include it in `status` when a projection is being updated.
An oversized combined queued-draft snapshot can be omitted from a phone push
to preserve the event. Queue synchronization uses its existing RPCs.

Pairlink `goal_verification_receipt` reads evidence for a completed goal. Send
`thread_id`, `expected_turn_id`, `from_event_seq` (the `goal_complete` sequence)
and `before` (a byte offset, initially zero). The PC checks the stored manager
completion and its referenced exact earlier manager result in the same thread
and turn. `file_chunk` carries JSON under the path `<turn-id>:<completion-seq>`
with `call_id`, `result_seq`, `command`, `exit_code`, optional `stdout` and
`stderr`, and optional `truncated` from the stored execution. Use `next_offset`
to read each following chunk. Missing or mismatched evidence returns
`not_found`. Invalid scope and offsets return `bad_request`.

Event names (the SSE `event:` field and the payload's `kind`):

Model-output events may carry optional `message_id`. One streamed output keeps
that identity across worker checkpoints and manager turns; a new model round
or restored stream gets a new identity. PC clients update the same agent/kind
block for cumulative snapshots with that ID. Stored checkpoint events retain
their own `seq` in history and Trace. Older events omit the field; clients
must not infer identity from equal or overlapping text. History and SSE can
overlap: apply a stored `(thread_id, seq)` only once, including side effects.
`message_id` does not replace `tool_call_id` or the SSE resume cursor. Pairlink
also preserves the optional field; clients that do not use it remain compatible.

Hosted-tool turns may also carry optional `reasoning_segment` on `reasoning`
and `reasoning_delta`. Inside one `message_id`, each Gateway tool batch flushes
the current thinking paragraph and later thinking uses the next segment.
Clients match both fields so collapse, refresh and phone history keep
thinking, each cloud-tool batch and the answer in run order. Missing or zero
segment keeps the previous `message_id` merge, including unsegmented history
and local-tool rounds.

Generation interruption `reason` is `engine_restart`, `process_exit`,
`output_limit`, `model_error`, `model_request_blocked`, `timeout`, `cancelled`
or `unknown`. `detail` contains the recorded cause when available. A process
exit alone does not prove its trigger. A safety refusal uses `model_request_blocked` and empty
`detail`. This covers the gateway's explicit HTTP 403 guard refusal, a
Responses `incomplete_details.reason` of `content_filter` and a stream
`error` or `response.failed` with code `server_error` and the exact message
`the model response was stopped by content filtering`. Trace retains the cause.
An incomplete Responses result uses `output_limit` for `max_output_tokens`.
Other incomplete results use `model_error`. The model
call in Trace retains the recognized reason and the Gateway request ID when
available on the stream.
`recovery` is `pending` (recovery is arranged), `recovered` (execution resumed)
or `none` (no recovery is arranged). Lifecycle events retain the output's
original turn for Trace even if its worker outlives that manager check.
Close that output's old thinking stream when interrupted; a new output has a
new identity. A recovering worker can remain running.
An observed model error or finish reason remains the cause if Stop arrives
later; Stop can change recovery to `none`. A planned restart needs handoff
evidence for that generation, not merely an abandoned runtime flag. Pairlink
retains `message_id` and valid cause/recovery JSON when `event_chars` is small,
shortening only the bounded detail text.

| kind | meaning |
|---|---|
| `user_message` | the request that started this turn. `images` is `{id,name,mime}[]` when the send carried pasted vision input; never the pixels |
| `account_profile` | one official-source turn recorded the active profile. `text` is JSON `{label,alias,tools,restrict_tools,instruction_bytes}`. `tools` is present only when an allowlist was supplied. The guidance text is not stored. A later personal-provider turn does not emit it |
| `mcp_catalog` | this turn froze how external MCP tools are mounted. `text` is JSON `{mode,percent,window,budget,schema_tokens,servers}`. `mode` is `direct` only when every enabled server was mounted as individual functions; otherwise `progressive`. `window` is the selected model's context window and may be `0`. `budget` is the denominator actually used. Each server has `id`, `mode`, optional `error`, `remotes` and `skipped`. No endpoint, credential or schema body. The same JSON is the restore source under `mcp-mounts/` |
| `history_report_requested` | an explicit source-report choice owned by this turn and saved before model execution; no model-generated prose or authorization. Trace-only engine receipt, not a chat row |
| `history_read_started` | host-owned admission to a `query_history` read attempt, before the reader returns any bytes; `text` is the original arguments and `tool_call_id` is retained when available. Not a successful read, complete coverage or execution receipt, and it does not select the report protocol. Trace-only engine receipt, not a chat row |
| `history_registry_inherited` | host-observed reuse/restoration of actual Registry worker state; `source_turn_id` identifies an earlier turn in this conversation. Saved before successor occupation, idempotent and used to inherit read/request state; it neither changes worker authorship nor makes an unrelated fresh Registry inherit history mode. Trace-only engine receipt, not a chat row |
| `generation_started` | durable model-output start identity; internal lifecycle evidence for recovery and Trace, not a chat row |
| `generation_completed` | the output finished normally; closes its generation identity without completing its worker |
| `generation_interrupted` | interrupted model output; `message_id` identifies that output and `text` is JSON `{reason,detail,recovery}` (see below). It does not mark the worker failed |
| `generation_recovered` | the interrupted output now has an actual resumed generation; updates its recovery state without erasing the interruption or claiming task success. A worker retry of a peer reset records recovery after opening the replacement response stream. The worker generation is unchanged and the replacement output has a new message ID. |
| `reasoning` | a durable reasoning snapshot; it may checkpoint a still-running worker output identified by `message_id`. After a hosted-tool batch the snapshot is the increment for that `reasoning_segment`, not the whole output |
| `reasoning_delta` | streamed thinking for the current `reasoning_segment`, **full text so far in that paragraph**, not a fragment |
| `delta` | streamed answer, **full text so far** |
| `agent_message` | a completed assistant message |
| `tool_call` | `Text` is `name(args)`, paired by `tool_call_id` |
| `tool_result` | the result, paired by `tool_call_id`. Newlines are kept so the UI can render a file body; clipped at 64k runes. Successful `memory` writes with `changed: true` add complete entry `before` / `after` strings (empty absent side for add/remove); duplicates and failures omit those images. Existing `success`, `changed`, `usage` and `entries` fields remain compatible |
| `ask_ready` | the validated manager question has a human waiter. `tool_call_id` is the original call ID and `text` contains normalized `{"questions":[...]}`. The receipt can arrive before the raw tool-call record. Validation failures have only the tool-call and result records |
| `ask_recovered` | the existing unanswered human wait is restored, not executed again; original `tool_call_id`, `text` is original `{"questions":[...]}`. A confirmed answer wins over duplicate recovery or unknown-result replay; private checkpoint history is excluded |
| `tool_delta` | live tool output while a call still runs, paired by `tool_call_id`. For `exec`, `text` is the current `{stdout,stderr}` JSON snapshot. For MCP calls, it is the latest bounded plain-text progress reported by the server. `seq` is 0 and the event is not stored. The model still receives one `tool_result` when the call finishes |
| `tool_call_delta` | the model is still writing a tool call. `text` is `name(N)` where `N` is the argument size in runes so far, paired by `tool_call_id`. `seq` is 0, not stored. The call has not run; `tool_call` arrives when the stream ends and replaces this row |
| `spawned` | a sub-agent started; `text` is its system prompt, `role` is its role, `agent_id` is its id. A slash-shaped role is stored as the job word (`-2`, `-3` when that word is taken), not the path. Older rows stored the role in `text` too. A later `spawn_agent` for that role reuses the same id: steering while running, a second `spawned` after it finished. |
| `finished` | a sub-agent finished; `err` set when it failed |
| `turn` | an agent started a model turn (`turn N`) |
| `steer` | human guidance was accepted. `images` as on `user_message` when the steer carried a paste. The `/goal` session wrap-up cue is **not** this event — it is delivered to the in-flight manager only. Retracting unread steering does not delete this row |
| `steer_retracted` | the human dropped one unread `steer` before the manager read it. `text` is JSON `{seq}` naming that steer. The chat hides the bubble; the Trace log still has both rows |
| `steer_revised` | the human edited one unread `steer` before the manager read it. `text` is JSON `{seq,text}`. The chat shows `text` on that bubble; the original `steer` row stays. A later revision for the same seq wins. The model reads the revised caption, not the original |
| `steer_preempted` | Interrupt aborted the current manager tool or generate so unread steering can land on this turn. No payload. Workers were not cancelled |
| `cleanup` | unfinished sub-agents were stopped at the end of the turn; this is not a successful `finished` receipt. The PC view keeps them stopped after the terminal event and replay |
| `workers_retained` | durable manager ownership receipt before a scheduled check's terminal `error`. `text` is JSON `{reason:"scheduled_check_failed",owner_kind,owner_id,worker_ids}`; `owner_kind` is `goal` (owner_id is the thread ID) or `thread_wake` (owner_id is the schedule ID), and `worker_ids` explicitly lists the still-running workers. PC live/history replay keeps only those workers' current output and pending tools active; the parent error remains visible. Internal JSON is available in Trace, not rendered as chat prose. This is neither a successful check nor a spawn/retry receipt |
| `failure_continued` | the latest failed human turn is continuing from its stored context; `text` is `Continuing from the failed step.`. The original `user_message` and completed tool rows stay. Chat replaces that turn's failed segment (error card plus prior generation-interruption and continue notices); Trace keeps the stored events. This is not crash recovery and does not close in-flight tools |
| `resumed` | this turn was left running by a crash or quit and is continuing; `text` is a short notice. The original `user_message` is not repeated. In-flight `tool_call` rows that never got a result are closed first (`tool_result` with `err`: `the previous process stopped`) so a killed `exec` does not keep spinning — except an unfinished `ask_user`, which is re-armed so the human can still answer. Leftover sub-agents are started again under the same `agent_id` (a second `spawned` for that id is the roster coming back, not a twin). Unread `steer` rows stay on the turn. A leftover `max_iterations` confirm is no longer pending |
| `progress` | a pulse while the turn runs (see below); `seq` is 0, not stored |
| `usage` | a live token snapshot after each model call (see below); `seq` is 0, not stored |
| `memory_review` | the post-turn review of a project's memory finished (see below) |
| `max_iterations` | manager pause, turn still running. `reason:"iterations"` identifies the ordinary cap; `reason:"workers_uncollected"` adds `wait_id`, `worker_ids`, exact `workers` generations and `automatic_resume`. The latter is collection waiting, not evidence that the displayed iteration allowance was exhausted; `automatic_resume_refusal` may explain changed identities. Old payloads without reason retain cap semantics. The last automatic goal continuation does not emit this pause while every pending worker is a known running generation |
| `max_iterations_continued` | the human extended the turn; `text` names how many extra rounds. Recovery of an already-open human collection pause for that same running goal generation appends only this event, with text `continuing to collect delegated results`, and does not pair a `model_retry` |
| `workers_collection_resumed` | one generation-bound automatic completion wake for this turn; JSON contains the original `wait_id`, `worker_ids` and terminal `workers`. It only resumes collection, is not a wait-result receipt, and does not renew correction or automatic-wake allowances |
| `workers_collection_declined` | internal durable refusal of this exact worker-collection wait before acknowledging a human decline; contains `wait_id`, `worker_ids` and `workers`. Refused and not stored once `workers_collection_resumed` for that wait exists. Cold recovery cannot turn the old automatic wait back on. Not a completion or model-call receipt |
| `worker_progress` | Trace receipt committed with an ordinary turn's verified progress message. Text is a JSON array of the still-pending successor workers with `agent_id`, `role`, `generation` and `running`. The original turn remains running and still owns collection of those workers. Phone watch advances through the receipt, and compact phone history skips it. |
| `model_backoff` | a wait observation or private-candidate deferral, not a sent request or new retry allowance. Origin JSON is `{scope:"origin",cooldown_id,attempt,wait_ms}` on the actual caller/turn: cooldown_id is an opaque process-local service-generation identity shared across roles, with no endpoint; positive wait_ms is observed remaining cooldown (sub-millisecond waits use 1), and 0 means an active probe has not yet yielded valid content and its remaining wait is unknown. Only one recovery probe is admitted after cooldown; its first decoded nonempty body, reasoning or tool-call delta admits other requests while the stream stays open. Headers, role-only/empty/usage-only deltas and error frames do not admit them. Only the probe's final result resets or advances failures; concurrent results during that probe cannot change the streak or a later generation. A failed probe renews cooldown without cancelling already admitted requests; non-streaming Generate waits for its complete result. PC/phone chat and history show one timed row per conversation/generation and omit zero-delay probe rows; Trace keeps each caller observation. Candidate JSON instead uses `{scope:"schedule_answer",attempt,wait_ms,code,candidate_id}` as described below. Legacy rows may omit the added fields. |
| `model_retry` | the manager hit a recoverable ChatModel failure and re-entered this turn. `text` is JSON `{attempt,cap,reason?}`. `reason` selects the transcript notice: `invalid_tool_json` (the model returned a tool call that was not valid JSON), `model_response_invalid` (the SDK cannot decode the model HTTP response or stream, including a wrong field type; the turn did not reach a tool), `rate_limited`, `model_unavailable` (HTTP 500/502/503/504/529), `model_transport` (dropped stream or connection reset), `model_read_timeout` (transport timeout reading a started response), `model_idle` (silence after the first byte). Older rows omit `reason` and keep the generic retry line. `reason: "context_overflow"` is separate: the endpoint rejected the call because the prompt plus the requested output does not fit the window. That notice names the window, the turn compacts once, and a second rejection ends the turn with `the prompt plus the requested output exceeds this model's context window; automatic compact could not free enough space. Lower Max completion tokens in Settings → Swarm, or shorten the request, then retry`. A repeating schedule that ends that way is paused. When the in-turn retries are exhausted, the turn error is the same class: `the model returned a tool call that was not valid JSON`, `the model service is rate limiting requests`, `the model service is unavailable`, `the model service returned a response that could not be decoded`, `the connection to the model service dropped`, or `model response read timed out`. An exhausted idle timeout keeps the sentence that names how long the model sent no data. A trailing tool call whose arguments are not valid JSON is refused before the next model request and then dropped, so that payload is not sent and a `400 Unterminated string` cannot repeat. Scheduled checks use `scheduled_no_activity` for an empty reply and `scheduled_tool_prose` for an unexecuted call printed as text. Each allows one correction in that turn |
| `scheduled_tool_prose_rejected` | Manager diagnostic for one rejected output. The live stream and conversation log carry `turn_id`, `seq` and `message_id` with empty text. `GET /api/trace/:turn` includes the original text. No tool call or result is synthesized. |
| `title` | the conversation was named; `text` is the new title, `agent_id` is `title-namer`. Not rendered in the transcript |
| `decision` | the fixed decisions role answered; `text` is the short result. Not rendered in the conversation; the Trace tab's Full log lists it |
| `session_memory` | the rolling session briefing was refreshed from the event log; `text` is JSON `{summary,through_seq}`. `agent_id` is `session-memory`. Not rendered in the transcript; compact and the reviewer read the thread fields. Post-turn refresh is background work: a queued follow-up starts as soon as the turn is `done` or `error`, and does not wait for this event |
| `goal` | the human set or cleared a standing objective; `text` is the objective (empty when cleared). Resets complete/blocked/capped |
| `goal_progress` | manager checklist for an ordinary goal. `text` contains JSON `{goal_seq,items,next_step?,ready,advanced}`. Each item has `criterion` and `done`, optional `evidence`, current-turn `call_id` and a pair of counts `expected` and `observed`. `at_least:true` denotes a minimum. The event sequence identifies this revision of the checklist. A ready checklist leaves the objective open. An oversized phone event carries `{clipped:true,passed,total,next_step?}` |
| `goal_complete` | the manager called `complete_goal` and auto-continue stops. `text` is JSON with optional `summary`. A new ordinary manager completion adds `progress_seq` linking the ready checklist in this turn. A verified goal adds `verification_call_id` and `verification_seq`, which identify its original manager `tool_result` in the same turn. Phone payload clipping can drop `summary` while preserving the result reference. `reopen_goal` in the same turn records `goal_resumed`, resets the auto-continue budget, and pursuit continues |
| `goal_blocked` | the manager called `block_goal`, or a pursuing turn had a non-recoverable failure outside the isolated scheduled-check boundary. A scheduling-answer `no_matching_schedule` refusal does not emit this event or write `goal_block_reason`. Auto-continue stops until the human resumes. `text` is JSON `{reason}` |
| `goal_resumed` | `role: "human"` marks an explicit human goal-resume request and resets worker watchdog recovery; manager `reopen_goal` does not reset it. The human started pursuit again after a block, a cap, an idle open goal, or a completed objective that finished too early — or the manager called `reopen_goal` after a mistaken `complete_goal`. Same Working-clock rule as `goal_continued` |
| `goal_continued` | the runtime started the next turn to keep pursuing an open objective. Not a `user_message`. Clients start the Working clock from this event's `created_at` (a `done` has just cleared `status.started_at`) |
| `goal_capped` | consecutive auto-continues hit `swarm.goal_max_auto_turns` (`text` is JSON `{auto_turns,cap}`), or the human interrupted a pursuing turn (`text` is JSON `{reason:"interrupted"}`), or three consecutive unsupported scheduling-answer failures paused ordinary automatic pursuit of the same goal (`text` is JSON `{reason:"schedule_claim_unverified",code:"no_matching_schedule",attempt:3,cap:3}`). After three consecutive exhausted ordinary model recoveries the event carries `{reason:"model_retry_exhausted",code,attempt,cap}`. Missing recovery state can emit `model_retry_state_unavailable` or `goal_progress_unavailable`. These pauses keep the goal open. Ordinary messages answer only their current request and retain the cap, auto-turn count and failure diagnostic. Explicit Start / `goal_resume: true` / phone `resume_goal` resumes pursuit and resets its budgets |
| `goal_idle` | an empty successful continuation without pending workers carries a plain notice. Three unchanged continuations carry `{"reason":"unchanged_results","attempt":3}`. Explicit goal resume restarts pursuit. Ordinary messages retain the hold and the objective stays open |
| `goal_edited` | the human changed the objective text in place; `text` is the new objective. Status stays put. A running turn is also steered |
| `plan` | the conversation entered `/plan`; write/edit/exec and similar are unmounted. `text` is `planning` |
| `plan_updated` | `propose_plan` or a human edit wrote the plan body. `text` is the markdown (also on disk at `$ZWAI_HOME/plans/<thread_id>/PLAN.md`) |
| `plan_implemented` | the human accepted the plan. Planning ended and an execute turn started. `text` is the generic cue |
| `plan_cancelled` | the human left planning without implementing. `text` is `left planning` |
| `goal_session` | historical: older builds forced a `/goal` turn to end so the next session could start. New runs do not emit it. `text` is JSON `{reason,elapsed_ms,rounds}` where `reason` is `time` (the removed wall-clock cut) or `iterations` (older builds that treated eino's ReAct slice as a session boundary). The turn is `done`, not cancelled. In-flight sub-agents were parked for the next session |
| `compacted` | earlier replay was folded into a briefing, either by `/compact` or automatically at the compact trigger (percent of a confirmed window, else `swarm.auto_compact_tokens`, also capped at that setting for scheduled checks). `text` is JSON `{summary,through_seq,chars_before?,chars_after?,auto?,tokens_before?,tokens_after?,phase?}`. `phase: "start"` is live only (`seq` 0) and means compression is in flight — clients keep the Working clock and show that in chrome (title bar **Compressing**, composer banner), not only as a transcript notice. A stored auto event has `auto: true` and the token counts. `err` is set when the summarizer failed and the thread is unchanged. The PC transcript shows successful compression as a secondary status, retaining token counts when supplied; a labelled disclosure expands or collapses the complete `summary` inline. Compression errors keep their notice card. This changes presentation only; original messages and event order remain intact |
| `rewound` | stored. A client that receives it live or on catch-up drops rows from `text` (the cut seq) up to this event's seq; a page that contains it already lacks those rows. `seq` is 0 only if storing it failed |
| `schedule` | a wait was armed. `text` is JSON `{id,kind,title,prompt,thread_id,origin_thread_id,status,next_run_at}`. Older rows omit the extra keys. The transcript shows a short chip; the id lives in `detail` so cancel can target it. The client also merges this payload into the inbox list immediately so the composer banner does not wait on `GET /api/schedules`. `next_run_at` on that chip is a snapshot of the first due slot — a later GET or fire must not be rewound if the event is replayed |
| `schedule_fired` | the runtime started this turn because a wait fired. Not a `user_message`. `text` is the short chip (`Scheduled check.`). Same Working-clock rule as `goal_continued` |
| `schedule_skipped` | a due tick could not start (busy). Trace-only; the transcript adds no row. The client refreshes the schedule list so the banner shows the advanced `next_run_at` |
| `schedule_report` | the scheduled check reported. `text` is JSON `{findings,quiet}`. Empty findings mean the run can finish without an unread schedule result. Report receipts leave the running transcript visible |
| `schedule_cancelled` | a wait was cancelled. `text` is the schedule id. `role: "human"` on the wake target records an explicit human cancellation and denies further manager waits until later human permission. The transcript shows a short chip, not the raw id |
| `done` | the turn finished. `text` is the final answer. Scheduled checks carry a stored boolean `schedule_quiet`. True hides a successful unattended check with no findings. False keeps it visible, including manual and watched checks with an empty report. Legacy terminals without the field use the recorded schedule report or an empty final as the fallback |
| `error` | the turn failed; `err` explains. A guard refusal or content filter on the manager call uses `model_request_blocked` here and in `turn.error` |
| `ready` | replay is complete (no `seq`, not stored) |

When `tools.enabled` includes `exec_session`, eligible ordinary manager
turns use the existing `exec` call for managed execution. The engine owns
the process from launch and publishes stdout and stderr through `tool_delta`.
The initial observation may return a running session to the model. With
`exec_adaptive_observation` also enabled, a verified same-turn dependent wait
can let a later standalone command deliver its original terminal result
before the next model request. Tool event identities and process ownership
follow the same managed execution contract.
Set `yield_after_ms` to a positive whole number up to 30,000 to choose how
long the initial call observes the command. Omit it or pass zero for 1,000
ms. This sets the observation window. Set `pipefail: true` to report failed
commands in a Bash pipeline. Its
visible tool row stays pending until a terminal `tool_result` arrives for
the original call ID. The next model request receives that terminal result
if the command has already exited. The same turn can call
`exec_status(session_id)` for the current status and recent stdout and
stderr, or `wait_exec(session_id, idle_timeout_ms?)` to wait on that command.
Both can read its terminal result after automatic
delivery to the original call. IDs belong to the turn that started the
command. An unavailable ID returns `status: unknown` and
`code: unknown_exec_session`. Results include elapsed time, the original
`timeout_ms`, and `last_output_at` once output has arrived. Terminal results
include the actual exit code. The recent output retains at most 4 KiB per
stream and respects the configured result budget. Observations carry a
`revision` and the `original_call_id`. Passing that revision as
`after_revision` returns `unchanged: true` with status metadata when no new
output or terminal state has arrived. In model input, duplicate streams
can use `output_from_tool_call_id` to reference matching full evidence in
the same request. Stored tool results retain the original output.

While the requested command is still running, `wait_exec` can return early
when another uncollected background command exits, or a foreground command
in this manager model's current tool batch exits. It reports the requested
session's current status with `code: peer_exec_settled`, without an
idle-timeout indication. `observation_timed_out` is false and omitted from
JSON. The target process continues under its
original owner. The completed command's result is delivered under its own
original tool call ID; it does not replace the requested session's receipt.

Omit `idle_timeout_ms` or pass zero for 60 seconds. The observation starts
at entry and each new stdout or stderr chunk renews the full interval.
Silence returns `status: running` and `observation_timed_out: true` while
the process keeps running under its original owner. `exec.timeout_ms` remains an absolute
command deadline measured from launch. A manager waiting for several commands
resumes when any one completes. A managed manager can use the provider's
latest request-budget report to prioritize required verification and
delivery near the limit. This uses the provider's forwarded request count.
An eligible sleep-based poll waits on that
same completion signal. Its result includes `waited_for_background: true`
and `background_wait_ms`. A wait with no shell follow-up returns
`code: background_exec_ready`. An eligible marker or read-only probe runs
once after the wake and returns its actual output. An explicit deadline
also covers the wait and follow-up. A timeout before the wake returns
`code: background_exec_wait_timeout`. The original background command keeps
its own deadline. After two consecutive
ordinary nonzero exits with identical command inputs and complete output,
another attempt returns
`code: repeated_exec_failure` with the original failure details and a
request to change approach. Repeating it in a later model round ends the
turn. The terminal JSON's `timeout_ms` is the requested hard
command deadline. Zero uses the owner's lifetime. A watchdog termination
reports `status: stalled`. An interrupted run with unknown effects requires
workspace or external receipt verification.

A Gateway error with code `mcp_tool_unavailable`,
`mcp_tool_limit_exceeded` or `mcp_tool_result_too_large` stays on its original
model call and ends the manager run without a `model_retry` receipt.

The `model_unavailable` retry category excludes a confirmed immediate gateway
route refusal: HTTP 503 `provider_unavailable` with exact message
`no healthy provider can serve this model`, fully received within the provider's
first-byte budget. Before a Generate result or Stream is established, these
rejections keep the original logical call waiting through the origin gate.
They do not consume `model_retry` attempts or emit `generation_interrupted` /
`generation_recovered`; the turn remains active. Each actual HTTP rejection
still has its own `llm_calls` record and the next cooldown uses the existing
`model_backoff` schema. The successful probe is the original model request's
response and is consumed directly, without a separate health request or resend.
Three consecutive confirmed refusals end that logical call and fail the turn.
The exhaustion error is not `model_retry` and does not auto-continue a goal.
Stop, an explicit caller deadline or the worker watchdog can cancel it earlier.
Other failures, including an
accepted probe that hangs, retain existing timeout and retry behavior. While
the origin's route failure remains active, post-turn session briefing and
automatic memory review do not start on it; skipping does not emit a successful
review or report notes saved. Post-turn briefing, memory reviews (including
Review now), and conversation/schedule titles retain their original failure
policy: if one first encounters the route rejection, it records that request
without continuing probes up to its existing timeout. They still participate in
shared origin admission. Manual compact retains its single-request failure
policy because it has no active turn cancellation owner.
Isolated scheduling-answer classification does not enter this route-recovery
loop. See `C-029`.

`model_retry.reason: "schedule_claim_unverified"` is the original turn's
single correction for a scheduling claim that classification and current
persisted facts cannot support. It is not a classifier-service retry or proof
that a wait was created. With `swarm.schedule_answer_check` enabled, candidate
manager prose stays private during verification. By default (`chat`), the
tool-free `schedule-answer-policy` call extracts claims using the conversation
model. `auto` and `decision` can first use the conversation account's authorized
Gateway `/decisions` role. A valid probability below 0.1 skips extraction. At
0.1 or above, the chat extractor supplies concrete claims for code to verify.
If the role is absent, `auto` follows chat and `decision` reports
`decision_model_unavailable`. Disabling the check skips this policy path; the
publication and scheduling operations retain their own ownership checks. Each
extracted item requires `stance` (`affirmed`, `negated`,
`hypothetical`), `temporal` (`current`, `historical`, `intended`) and
`attribution` (`assistant`, `reported`). Only affirmed/current/assistant items
require schedule evidence. A quote preserves its contiguous negation, tense
and attribution context. Denials, status-only reports, relayed human prohibitions
and ended or cancelled historical waits should yield empty claims; such items
are excluded when their structured classification identifies them. Missing or
invalid fields are `classification_invalid`, so only the original candidate
retries. After structural validation, an item without any concrete
`schedule_id`, `delay_s`, `every_s`, `cron` or `next_run_at` does not enter
matching and cannot alone reject the answer. Optional `cadence_type` accepts
`delay`, `every` or `cron` (or omission/empty); when a concrete field is also
present, the stated type must match even without numeric seconds. A type alone
is not a concrete reference. `delay_s` requires a one-shot row, not an equal
repeating interval; `every_s` and cron require their corresponding recurrence.
This is a semantic model boundary, not a deterministic guarantee of
an external model's interpretation. A new-arrangement claim needs this turn's
successful action;
a cancelled or failed arrangement cannot support it. A repeated unsupported
claim fails explicitly; a correction with the claim removed publishes normally.
Restart preserves the consumed same-turn correction allowance; receipt reads
and writes must succeed before another corrective manager call. The correction's `model_retry` receipt for `no_matching_schedule` adds
`unmatched`: `{scope, new, stated, candidates, closest?, mismatched?, claimed?, armed?, armed_cron?, armed_next_run_at?}`, where
`stated` lists the cadence/identity fields the claim named, `candidates` counts
active rows in its scope, and `mismatched` names the closest row's failed
requirements (`schedule_id`, `not_armed_this_turn`, `cadence_type`, `delay_s`, `every_s`,
`cron`, `next_run_at`). `claimed` and `armed` give the compared `delay_s` /
`every_s` numbers on each side (`armed` is the closest row's). It never
contains the claim's quote. `armed_cron` and `armed_next_run_at` carry the
closest active row's cron and RFC3339 next run. For `no_matching_schedule`,
the corrective manager input includes the closest active in-scope row when
available, plus current owned schedules supported by this turn's successful
arming receipts. These structured facts carry `id`, `kind`, `cadence_type`,
`delay_s`, `every_s`, `cron`, `next_run_at` and `armed_this_turn`; the closest
row also carries mismatched fields. A false independent-job assertion can
therefore still see the actual thread receipt facts. The input asks for prose
corrected to those facts and prohibits calling scheduling tools again merely
to make the previous answer pass. It contains no withheld quote. With no
eligible facts (or another failure code), the existing cue permits scheduling only when
needed and authorized, otherwise asks for the actual status. A terminal
`schedule_claim_unverified` ending in `(no_matching_schedule)` keeps the turn
`error` and `final` empty, but does not write `goal_block_reason` or mark the
goal externally blocked. A pursuing goal may start another turn within its
existing automatic budget; three consecutive such ordinary-pursuit failures of the same goal
stop automatic continuation with the distinct `goal_capped` payload above.
This durable goal-level cap survives replacement and is separate from the
single correction allowed within each turn. Before a cap, success, cancellation,
another error class or a new human turn during unpaused pursuit breaks the
streak. Once capped, an ordinary human reply does not clear the cap, reset its
failure diagnostic or renew either pursuit budget; only explicit Start /
`goal_resume: true` / phone `resume_goal` resumes pursuit. Setting/clearing the
goal and explicit human resume reset the failure budget; manager reopen does not. Failed scheduled
checks retain their future-wake ownership without an immediate goal retry.
The capped flag and reason event commit atomically after rechecking the goal
identity, automatic count and latest turn. Unreadable retry evidence pauses
with `reason:"schedule_claim_retry_state_unavailable"` and
`code:"retry_state_unavailable"`; failed persistence cannot claim a cap or
authorize another automatic request. Desktop/Web retain the historical
correction request and terminal refusal as separate rows; a terminal row says
that no final answer was published instead of implying verification continues.

Classification uses the provider's full `first_byte_timeout_seconds` and
body-silence `timeout_seconds`, without an extra total deadline. It completely
bypasses origin admission/health updates and the HTTP adapter's implicit
header reconnect. Its request failure cannot block unrelated calls or emit
origin cooldown observations. An HTTP 403 on decision screening or extraction,
or an explicit Responses content filter, immediately defers the candidate.
The engine counts the attempt, clears both consecutive counts and the retry
time, and saves the deferred decision before emitting its receipt.
Other request failures (`classification_unavailable`)
and malformed output (`classification_invalid`) retry the original durable
candidate with 5/10/20/30-second capped delay, retaining the same turn, Registry,
workers and actual tool receipts. The two failure kinds have separate durable
consecutive counters and reset each other's streak. Local storage/configuration
errors use distinct `answer_storage_failed` /
`classification_configuration_unavailable` codes and do not consume either budget.
These retries neither repeat manager/tools nor consume schedule-claim correction.
Chat extraction sends `messages`, `now` and a host-generated `quote_protocol`
that describes one evidence format. The first request describes literal
`quote` and `scope_quote` fields. After invalid output, the same candidate can
receive `sources` and a protocol that describes only an inclusive `quote_ref`
range and an enclosed `scope_ref` for an explicit local destination. Each
source has an `id`, a one-based `message` number and exact `text`. Without a
complete index within the size limits, the request uses the literal protocol.
The host rejects mixed evidence and resolves references against the original
candidate before applying the normal plan matching rules. A completion estimate
and an automatic step of existing work do not by themselves assert a new or
active app schedule. Source text and references are private. Decisions
prefilter requests omit quotes and sources. For a normal, nonblank scheduled
final with no execution evidence, both policy routes also receive the current
turn's `scheduled_task` as untrusted input. The Decisions question covers
either a scheduling claim or a possible preamble. Only the chat verifier can
identify an incomplete result. It must return exactly one `scheduled_result`
alongside `claims`. The values are `answer` and `preamble_only`. A missing,
ambiguous or contradictory verdict follows the invalid-response budget.
Duplicate top-level fields are invalid. Other calls keep the claims-only format.

Three consecutive transient request failures, three consecutive invalid responses,
or six total attempts atomically defer that candidate and retain its unpublished
bytes. These limits are internal config constants, not Settings fields. The
old candidate stays private. An executable goal or active same-thread wake
normally continues the next user-work slice within the same turn and
Registry. If a scheduled turn still lacks a real tool result or report,
that owner cannot renew exhausted verification. The turn waits for human
Continue or Stop with reason `classification_deferred`, including after
recovery. In an ordinary turn, consecutive invalid responses for the final candidate lead to a
tool-free rewrite from actual receipts. The replacement uses ordinary answer
admission. If verification still cannot complete, the host can publish a fixed
message explaining that the scheduling check prevented publication of the final
answer. A real manager cap still uses
the ordinary cap pause. An ordinary turn without an executable owner asks
for Continue or Stop when the service refuses verification or when the
request-failure or mixed-attempt budget runs out. Only a confirmed mismatch uses the claim
correction allowance. Already committed `schedule_task`
and `schedule_wake` rows remain unchanged. Attempts, next retry time, both
consecutive counts and deferral survive restart. A deferred candidate cannot
reclaim the critical path or overwrite a newer checkpoint with its old transcript.
Legacy attempts derive each consecutive budget only from a contiguous same-kind
suffix of candidate-bound durable classification receipts ending at the saved
attempt, not generic origin waits or gaps. Unavailable receipts without `detail`
retain their prior recovery meaning. A restored candidate already at any limit
is deferred before another model request.

Candidate `model_backoff` records have `agent_id:"schedule-answer-policy"` and
text JSON `{scope:"schedule_answer",attempt,wait_ms,code,candidate_id,detail?,last_failure?}`.
Normal retries use `classification_unavailable` or `classification_invalid`.
A successfully retried check records `classification_recovered` with the same
`candidate_id` and `wait_ms:0`. Desktop, Web and phone clear earlier waiting
notices for that candidate in the same turn and keep the underlying Trace events.
A budget-ending invalid attempt has its own `classification_invalid` receipt
with `wait_ms:0`, immediately before `classification_deferred` with `wait_ms:0`.
Invalid retry
`detail` is limited to `missing_message`, `json`, `trailing`, `claim_list`,
`claim_meaning`, `claim_shape`, `unspecified_scope_quote`, `scope_quote`,
`schedule_id`, `quote_not_in_candidate`, `next_run_at`, `scheduled_result` or
`decision_response`. A blocked request emits one `classification_deferred`
receipt with `wait_ms:0` and `last_failure.code:"classification_blocked"`.
A 403 carries `last_failure.http_status:403`. Its `detail` is `security_guard`
for an explicit integration guard refusal and `forbidden` otherwise.
An explicit response filter uses `content_filter` without a fabricated status.
The policy call's Trace error omits untrusted response text.
A budget deferral identifies the exhausted limit with `detail:"unavailable"`, `"invalid"`
or `"attempts"`. The same receipt carries the final attempt's
`last_failure: {code, detail?}`. Its code is `classification_unavailable`
or `classification_invalid`, and the latter uses the same closed detail
values as an invalid retry. The field may be absent on older receipts or when
recovery has no durable evidence of the final attempt. Diagnostics carry
neither raw errors nor model response text, quotes, or candidate prose. Markdown fences, extra fields and approximate
quotes remain invalid. Desktop and phone omit invalid attempts, invalid-budget deferrals, and blocked
verification deferrals (`security_guard`, `forbidden`, `content_filter`) from
live chat and history playback. Phone history paging skips pages with only
hidden diagnostics. The original receipts remain in Trace. Other
deferral notices identify the relevant request failure or total-attempt budget.
HTTP 200 with invalid classifier JSON remains diagnosable
even if its LLM-call transport error is empty. Classification call records,
transport errors and safe structural diagnostics remain in the original Trace;
private prose stays out of events, SSE,
Trace, ordinary history, compaction and subsequent manager input. Stop cancels
a request or wait, and a superseding human steer retires its unpublished
candidate. Existing worker lifetime/resource limits still apply. Private
state and admission read/write failures remain explicit failures.
Public answer events, replay messages and the accepted candidate decision
commit together, preventing duplicate publication after restart. The policy
model interprets prose; the schedule database remains the source of facts.

Successful `schedule_wake` and `schedule_task` tool receipts contain
`{ok:true,id,kind,cadence,cadence_type,delay_s,every_s,cron,next_run_at,armed_this_turn:true}`.
`kind` is `thread` or `independent`; `cadence_type` is `delay`, `every` or
`cron`. All three cadence-value fields match the persisted row, with unused
fields explicitly zero or empty. `next_run_at` is the just-persisted row's
RFC3339Nano instant, for the manager to copy without conversion, rounding or
estimating now plus a delay. `cadence` retains its human-readable description.
Only a true `armed_this_turn` supports calling the arrangement new this turn.
Admission still compares the current plan row and turn-bound successful
action receipt. A prose claim may omit the next-run time. A stated instant
must differ from the current next run by strictly less than one minute.
An active arming receipt also includes the host-rendered `confirmation.en`
and `confirmation.zh`. A final consisting entirely of one exact confirmation
uses a uniquely paired same-turn manager tool receipt and the exact next-run
time from the active row, followed by the existing atomic recheck. Repeated
call or result IDs, other prose, and legacy receipts continue through
classification. Failure receipts omit `next_run_at` and `confirmation`.

When the turn is in history-report mode, nonempty `report_schedule.findings`
must contain the same strict source-report JSON as a final answer. The host
resolves complete sources and renders the findings before committing a rearm.
Unrendered history claims cannot bypass final-answer admission through this
outlet. Empty findings retain quiet-report behavior. Existing non-history
findings retain their ordinary classification rules, and recovery uses the
original action/tool receipt rather than repeating it.

On the real manager-tool path, `report_schedule` returns
`{"ok":true,"quiet":false,"report_pending":true,"armed_this_turn":false}` after its scheduling action
and private report intent have been saved (`quiet` reflects the findings).
When `next_in_s` actually rearms a schedule, this successful receipt also
contains all the arming fields above with `armed_this_turn:true`.
`next_in_s=N` writes a repeating `every_s=N` interval and returns
`cadence_type:"every"`, not a one-shot delay. A report without actual rearming
or with `keep:false` retains `armed_this_turn:false` and does not add arming
fields or `next_run_at`. Saved-receipt replay retains the original instant.
`ok:true` acknowledges the report action and queued verification; it does not
promise a next check or accept the findings.
Verification begins after the manager yields. Repeating an unchanged interval
already active and armed by this turn preserves the original deadline. The
new receipt has `armed_this_turn:false` unless a new rearm took place.
In consecutive report-only calls, the same ordinary findings after trimming
outer whitespace (including empty findings) with no new action reuse the
pending report. A different call ID receives `duplicate_of` with the original
tool-call ID, `report_pending:true` and no new arming fields. Each actual
call/result pair remains in Trace. A duplicate or four consecutive successful
report calls end the reporting sequence at the batch boundary. The engine
then runs normal verification, ownership and completion checks.

The global goal/wake lock is released before classification. A saved receipt
is bound to the original tool-call ID so recovery does not repeat that action;
only admitted findings produce the public `schedule_report` event. On an
upgrade, identical pending reports with consecutive matching calls and
successful receipts can share one verification and public event. All
original tool results remain available. Distinct reports are checked
independently. A confirmed schedule mismatch rejects that report
while remaining reports are still checked. Verified findings publish even if
another report or a later final answer contains a concrete false claim. The
false findings remain private, committed scheduling actions remain effective,
and all refusals retain the turn's single manager correction allowance.
The scheduling action and private report save are separate commits. If the
action commits but saving the candidate fails, the real tool returns
`ok:false`, `code:"answer_storage_failed"`, `action_committed:true` and
`report_published:false`, with `schedule_id` when available. Its error asks the
manager to inspect current state rather than repeat that change. A findings-only
report or an unchanged cancellation reports `action_committed:false` on this
save failure. A crash after the action and before a durable receipt remains
unknown and requires current-state verification; the saved-receipt recovery
rule does not promise exactly-once action execution across that window.
Paired-phone Earlier paging retains classified retry notices, including this
reason, and skips unknown or malformed envelopes that paint no phone block.

`model_retry.reason: "workers_uncollected"` 表示普通回合的完成答复被暂扣，
等待主管收取或明确放弃仍未结清的子任务；这是生命周期纠正，不是 provider
错误。`text` 为 `{attempt:1,cap:1,reason:"workers_uncollected",worker_ids:[...]}`，
归属原 turn，PC 与手机显示正在收取子任务结果。一次自动纠正后仍提前结束，
进入上述 Continue／Stop 暂停，不能发布 done 或为成功收尾取消这些 worker。
最后一轮自动目标续跑且没有活动同对话 wake 时，已知运行代的重复等待不写这条 `model_retry`，也不写收取暂停；已结束或混合的未收取结果仍使用它。
有当前有效 goal／同对话 wake 的工作继续遵守既有停泊契约。

生命周期 `tool_result.text` 的新成功回执附带 worker 执行 `generation`：
女娲回合的 `spawn_agent` 还可带 `intent`（`work`、`verify`、`fix`，省略为普通实现）和 `target`（已有共享记录 id）。同一 turn 与记录允许一次验证和一次修复；超额、缺目标或未知记录返回 `{error}`，不产生 `spawned`。同一次 tool call 重送不重复扣次。普通模式忽略这两个字段。项目已保存执行模型时，这个回合的新角色省略 `model_ref` 或传递该执行模型的目录 ref；其它 ref 在创建 worker 前返回可修正 `{error}`。验收和修复使用同一个执行模型。未保存这一对的旧项目仍按多模型显式 `model_ref` 规则处理。
`spawn_agent`／`resume_agent` 返回 `{agent_id,generation,...}`；`wait_agents`
每个已知条目包含 `{agent_id,generation,status,...}`，只有实际返回的 done／failed
结果结清该 generation，running／unknown 和 wait 超时不结清；`close_agent`
返回 `{agent_id,generation,cancelled:true}`，或对已结束任务返回
`{agent_id,generation,cancelled:false,already_finished:true}` 并明确放弃其结果。
未知 ID 仍返回拒绝，不结清其他任务。回放只认 manager 的配对调用／回执及精确
ID／generation；它不同于一次模型输出的 `message_id`，不新增 event 列。
缺 generation 的旧 finished roster 保持 legacy 已结束兼容，不追溯要求收取；
旧 running worker 仍须收取，新 `generation>0` 严格保留收取状态。

Two rules the client depends on:

1. **Deltas carry the full text so far**, so a dropped one cannot corrupt the
   rendering. Replace, do not append. The engine coalesces them for
   `swarm.delta_coalesce_ms` (default 50): tokens inside the window replace the
   pending event, so a 50-token-per-second model is one event, not fifty. A
   tool call, a finished worker or the end of the turn flushes whatever is still
   held. `tool_delta` and `tool_call_delta` use the same coalesce window and are
   keyed by `tool_call_id`, so two parallel calls do not overwrite each other.
2. **Only stored events have `seq > 0` and an SSE `id`.** Deltas, tool deltas,
   tool-call deltas, progress pulses and usage pulses are broadcast live and never stored, which
   is why a reconnect resumes at a completed event.

### Progress pulses

While a turn runs the server emits a `progress` event every
`swarm.progress_interval_seconds` (default 5). It exists for the stretches where
every agent is inside a slow tool call and nothing streams: without it a busy
run and a stuck one look identical. `text` is JSON:

```json
{
  "elapsed_ms": 45120,
  "agents": [
    {"agent_id": "reader-1", "role": "reader", "status": "running", "elapsed_ms": 30100}
  ]
}
```

`status` is `running`, `done` or `failed`, and all durations are measured on the
server. There is no activity text and no running total: what an agent is doing
already arrives as its own events, and a total taken a pulse ago would
contradict the `spawned`/`finished` events a client has since received. A pulse
is a snapshot, not a fact about the timeline: it carries no sequence number, is
never stored, and `agents` is always a list. Treat it as advisory — a pulse
built just before a sub-agent finished can arrive just after the `finished`
event, so it must not be used to change an agent's status.

A heartbeat comment is sent every 20s. A client that falls behind is caught up
from the database rather than dropped, so no stored event is lost.

### Token usage pulses

Each model call records billed tokens on `llm_calls` and then broadcasts a
`usage` event with `seq = 0`. `text` is the same JSON as `GET /api/threads/:id`'s
`usage` object. The composer meter replaces its snapshot; the transcript ignores
the kind. Reloading rebuilds the numbers from `llm_calls` — persisting a copy
per call would double the table `zwai trace` already reads.

`context_tokens` is the last **manager** prompt. Sub-agents, the namer and the
reviewer are billed in `turn` / `thread` but do not move the ring. Hover labels
this-turn totals as billed so a swarm's summed worker prompts are not read as
the context used.

### Memory reviews

An automatic `memory_review` can include `timing.queue_us` from enqueue until
the reviewer starts, and `timing.run_us` from that point to finalization
before the Dream commit and receipt write. Both are microseconds. Earlier
receipts can omit both. Neither measures the time to the user's first token.

With memory and auto-review enabled, a successful turn receives a full review
regardless of manager writes. A failed project turn can retain explicit human
requirements as notes only, excluding task-tool output, assistant/derived text,
skill edits and skill folding. Cancellation starts no automatic review.
After a transient Gateway discovery outage, review can wait for one fresh
authorization check. If access remains unavailable, the original turn records
a review error with zero proposals and no reviewer model request.
`memory_review` is stored under the original turn id, with model calls attributed
to `memory-reviewer`.
`text` is JSON:

```json
{
  "changed": true,
  "notes": {"add": 1},
  "skills": [{"target": "skill_manage", "action": "create", "name": "a-procedure", "text": "when it applies"}],
  "changes": [
    {"target": "memory", "action": "add", "text": "the durable fact that was stored", "before": "", "after": "the durable fact that was stored"},
    {"target": "skill_manage", "action": "create", "name": "a-procedure", "text": "when it applies"}
  ],
  "note": "Saved 1 note changes and 1 skill changes.",
  "notify": "on",
  "library": false,
  "evidence": [{"target": "memory", "action": "add", "sources": [1]},
               {"target": "skill_manage", "action": "create", "name": "a-procedure", "sources": [7]}],
  "stop_reason": "completed",
  "attempt_count": 2,
  "attempts": [
    {"number": 1, "operations": [{"target": "memory", "action": "add", "sources": [1]}], "status": "refused"},
    {"number": 2, "operations": [{"target": "memory", "action": "add", "sources": [1]},
                                  {"target": "skill_manage", "action": "create", "sources": [7]}], "status": "accepted"}
  ],
  "refused": [{"index": 0, "reason": "Memory capacity exceeded.", "code": "capacity",
               "attempt": 1, "sources": [1], "usage": "2200/2200", "over_by": 125}]
}
```

Each `changes` item can additionally contain string `before` and `after`
snapshots. Both present means complete recorded text, including an empty string
for the absent side of a creation/deletion. Note add/replace/remove snapshots
describe committed net entries; skill create/patch/delete snapshots use the
actual `SKILL.md` text, including front matter, when both sides are readable.
`text` remains the bounded preview. Merge/fold/promote/demote and older records
may omit snapshots; clients must label them as previews and cannot reconstruct
the missing original from the current file. These fields describe persisted
changes only, including real skill writes surviving a later failure.

`evidence`, `refused`, `stop_reason`, `attempt_count` and `attempts` are optional
additive fields; old events remain valid. Evidence records name the accepted
operation's target/action, optional skill name and cited source event seqs.
References identify admissible sources; they do not certify semantic truth.

`stop_reason` is `completed` for a successful complete batch and finalization,
`iteration_limit` for an exhausted review budget, `proposal_missing` when the
agent ends without submitting a successful batch, or `error` for a terminating
runtime/model/storage/conflict or finalization failure. `attempt_count` counts submitted batch proposals, not model requests.
`attempts` retains at most 32 batch metadata records, each with a one-based
`number`, `status` (`accepted`, `refused` or `error`), and up to 32 operations
containing only target/action and up to 16 cited source seqs. The count can exceed
this bounded diagnostic list.

A refusal has a zero-based operation `index`, or `-1` for the whole batch/commit,
a controlled diagnostic `reason`, and optional `code` (`evidence`, `stale_evidence`,
`numeric`, `capacity`, `validation`, `conflict`, `scope_changed` or `storage`), one-based `attempt`, `sources`,
`usage` and `over_by`. Terminal conflicts can instead have an error-status
attempt and `err`. Legacy refusals may contain only index/reason. Raw rejected
proposal bodies, exact quotes, old notes, skill names, current entries and matched
note text are not persisted in these new diagnostic fields. Previously committed
change previews and accepted evidence keep their meaning; committed changes may
also retain the before/after snapshots described above.

A refusal can be repaired within the existing iteration cap. The model receives
structured capacity feedback (`usage`, `over_by`, `current_entries`, and `matched`
when a replacement found a note), while the stored outcome includes only safe
metadata. Repair preserves per-note/total limits, evidence and numeric checks,
unique matching and the original notes revision. The draft checks operations in
order: a supported shortening/replacement must make room before an addition.
Unrelated notes must not be removed to fit a proposal.

With `memory.review_deduplicate_feedback` enabled, the internal reviewer sees
one shared rejection status and instruction plus all structured `issues`.
Each issue retains its `error`, `index`, `code` and complete repair data,
including source excerpts and numeric spellings. The reviewer no longer sees
the duplicate first issue at the top level or the duplicate `success` and
`note` fields within each issue. The default format, ordinary receipts
without `issues`, and persisted review diagnostics keep their existing shape.

The reviewer and project distiller accept `supplement` and `exception` note
actions with a unique `old_text` selector and the additional sentence in
`content`. A repeated complete line has no effect. Attempt and evidence
metadata keep the submitted action. Committed note diffs still use
`replace`. Refusal code `stale_evidence` means every cited event preceded
the latest source of the selected note's edit. Note snapshots do not include
the private history ledger.

In an ordinary task, a late `memory` or `skill_manage` call can return
`success: false` with `code: "scope_changed"` if its destination or memory
switches no longer match. `memory_scope_unavailable` means ownership could
not be checked. Neither result confirms a change. Both are tool receipts
in the conversation and do not create a review event.

The same refusal codes apply to a late `skill_view` or `read_project_topic`
call from a task or worker. A refusal returns no catalog content. No skill
read or usage is recorded for that refused call. A topic lookup requires
the relevant context switch. Original history queries have separate access
rules.

A `scope_changed` refusal ends this turn review without another repair
request. The conversation or its memory permissions no longer allow the
pending change. Earlier committed changes retain their receipts. An automatic
review that loses permission while still queued skips model invocation.
A deleted conversation does not acquire a new outcome event.

The reviewer submits one complete `apply_memory_review` proposal. Notes retain
the existing agent checks in an in-memory draft and are committed once against
the original revision. `notes` / note entries in `changes` describe only committed
net changes; a draft refusal, conflict or write failure publishes no partial
notes. Skill writes remain immediate. An earlier actual skill change can
therefore appear with refusals or `err` even when the notes never commit.
There is no cross-file transaction. An accepted attempt can coexist with
`stop_reason: error` if the later skill-family fold fails; committed note/skill
changes remain recorded. Manager tools and their receipts are unchanged.

A successful batch finishes the agent and the program generates `note`, without
another model request for a closing sentence. An empty successful batch records
`changed: false`. A post-turn review ending without a successful batch, including
at `review_max_iterations`, reports `err`; real skill changes remain recorded.
The turn's answer/status is not changed by a failed review.

`library: true` identifies a standalone successful turn's shared skill-library
writes. Missing/false identifies project memory. After a successful turn,
leftover skill families still fold, including with auto-review off; a fold-only
path records an event only when it changed files or failed. Failed turns do not
fold. The separate catalog-tidy endpoint keeps its existing direct skill-tool,
JSON/SSE and iteration-cap behavior and can record a quiet review against the
project's latest successful turn.

`notify` is `off`, `on` or `verbose`, stamped from `memory.notifications` at record
time. The transcript reports actual writes, adds previews in verbose mode, and
offers a collapsed **View details** disclosure for recorded changes. It shows
stored additions/deletions or explicitly labelled previews where snapshots are
missing, without reading today's memory files. The Memory panel's review status
uses the same disclosure. `off` still hides the transcript notice. The transcript
shows failures with the stopping reason, proposal count and refusal details,
including capacity usage/excess when present. Failure text distinguishes pending
notes left unsaved from skill changes already committed. The failure's Trace
button loads and selects the original turn and opens the right panel if closed;
its Full log review row expands safe attempt/refusal metadata and source seqs.
A historical focus does not display the latest turn's live usage as historical
usage. A pending manual review restored outside the loaded transcript tail makes
one read of its known turn's Trace; click generation, thread/turn identity and
starting seq prevent an old response from finishing another click. An absent
result or failed read keeps waiting for SSE without polling. Trace and model-call
diagnostics retain the same turn id; review batch tool
arguments and their quotes are not a persisted proposal transcript. See [C-025](CONTRACTS.md#c-025-memory-review-evidence-and-commit).

The real-route regression is
`internal/server/review_diagnostics_test.go`: a full notes store produces an
explainable review failure through `GET /api/trace/:turn`, while the original
turn remains done and official notes remain unchanged.

### Conversation titles

A conversation created without a title shows its first message as a placeholder
so the sidebar is readable while the namer thinks. The namer runs from that
opening line, not after the first finish: a `title` event is stored under **the
turn's own id** (`agent_id: "title-namer"`),
and the sidebar / header pick up `text` as the new name. The transcript ignores
the event — a title is metadata, not a chat row — but the Trace tab's Full log
lists it.
A later turn does not name the conversation again. A title the user typed
(`POST /api/threads` or rename) is never overwritten. `swarm.auto_title: false`
leaves the placeholder. Gateway conversations use the title model on the
source of the opening turn. Personal LOCAL conversations use a saved
`title` binding, a legacy title choice, the signed-in Gateway title model,
or the local default when signed out, in that order.

For personal chats, `model_policy.defaults` exposes the current Gateway
assignments for `title`, `compact`, `translation` and `composer_prediction`.
The last uses the Gateway conversation capability. Its override is independent
of the `conversation` binding. The feature switches remain independent too.

### Next-step suggestion

After a visible reply, when the conversation is idle, the engine may ask the
configured suggestion model for up to three next messages
(`swarm.composer_predictions`, off on fresh installs). The result is one
`composer_prediction` event on the same turn
(`agent_id: "composer-prediction"`) whose `text` is a JSON array of one to
three strings, in display order. Explicit next-step choices from the answer
come first, followed by other suggestions in model order. Rows recorded before multiple
suggestions existed hold plain text and read back as a one-item list. On PC,
the latest idle answer shows those suggestions as clickable chips (cleared
when the conversation moves on or dismissed with Escape); clicking dispatches
recognized slash commands like the composer or queues ordinary text through
the durable draft send lifecycle. The empty input's placeholder still offers
the first item: Tab inserts it, Enter sends the draft. The event is Trace
metadata: it is not a persisted chat message and is not part of the next
model prompt. An empty text with `err` means there was no suggestion.
Pairlink projects `composer_prediction.text` to the plain-text first item
before `remote.event_chars` clipping, and the phone offers that single draft
above an empty composer.

## Workspace files

### `GET /api/threads/:id/files`

```json
{"workspace": "/Users/me/.zwai-swarm/workspaces/th_ab12…",
 "file_view": {"root": "…", "isolated": true, "has_project": false},
 "files": [{"path": "uploads/notes.md", "name": "notes.md", "size": 812,
            "dir": false, "modified": "…", "uploaded": true}]}
```

`path` is workspace-relative and uses `/`. With no `q`, the response is every
direct child of `dir` (`dir` empty or omitted is the workspace root). `q`
searches the listed workspace and returns every match. It takes precedence
over `dir`. The host checks cached directory identities and modification
times so direct workspace additions and deletions are visible to a new
search. Listing the workspace root, uploading or deleting over the API
also starts a fresh scan. A query waits for the scan in progress. A failed
or cancelled scan is an error with no partial
`files` array, and a failed scan is not reused. `uploaded` marks what the
human put there, as opposed to what agents produced. Dot-directories,
`node_modules` and `vendor` are omitted (agents can still read those paths).
The Files panel loads the next directory when it is opened and uses `q` for
its filter. The payload stays a flat list of that one result. The reserved
`.zwai-tasks` directory is visible in the project tree.

File list, download and reveal accept `scope=task|project` (default `task`).
The server derives the project scope from the conversation's current
membership. A client can bind later operations to `file_view.root` with the
`file_root` query parameter; a mismatch returns `409 file_root_changed`.
An invalid scope or a project-scope upload/delete returns `400 file_scope`.
The download path and upload `rel_path` remain relative to the scope root.

### `POST /api/threads/:id/files` → `201`

`multipart/form-data` with one or more parts named `files` (or `file`). Each
file can contain up to 256 MiB. The server preserves spaces in the basename
and creates a new file exclusively under `uploads/`. An occupied name,
including a dangling link, selects a new name. The response reports the
saved name and relative path. A short read or a changed destination fails
the upload. On failure the server attempts to remove only the file it
created. Earlier files in the same request may already be registered.

```json
{"files": [{"id": 1, "thread_id": "th_ab12…", "name": "notes.md",
            "rel_path": "uploads/notes.md", "size": 812, "created_at": "…"}]}
```

### `GET /api/threads/:id/download/<path>`

Streams the file. Paths containing `..` are rejected (`400`), and every response
is `Content-Disposition: attachment` with `X-Content-Type-Options: nosniff` — an
agent-written HTML file must not run as script in the app's own origin. The
path is opened beneath the workspace root with symlinks resolved: a link whose
target stays inside is followed, one that leads outside is `400`. The name is
used exactly as sent; surrounding whitespace is part of it.

`GET` and `HEAD` also accept `preview=media` with the same `scope` and
`file_root`. This mode requires a regular file with a supported audio or video
extension and assigns its canonical media MIME type. For example, `.m4a`
returns `audio/mp4` and `.mp4` returns `video/mp4`. Unsupported files receive
`415`. The attachment and nosniff headers still apply. Range requests may
return `206` with `Content-Range`, or `416` for an unsatisfiable range.

### `GET /api/threads/:id/input-images/:image_id`

The pixels of one pasted image, `Content-Type` sniffed, `Content-Disposition:
inline` so the transcript can render a thumbnail. `image_id` is the handle from
the event (`img_` + opaque variable-length hex). Unknown, traversal, non-image
and digest-mismatched inputs return `404`. This
is not a workspace file and does not appear in the Files listing.

### `DELETE /api/threads/:id/download/<path>` → `204`

Removes that exact name (a missing file is still `204`). Deleting a symlink
removes the link, never its target; a path whose parent directories lead
outside the workspace through a link is `400`.

### `POST /api/threads/:id/reveal`

Body `{"path": "optional/relative/path"}`, defaulting to the workspace root.
Opens the platform file manager. **Desktop only**: in a browser this is `501`
and `capabilities.reveal` is false, so the UI offers a download instead.

### `GET /api/threads/:id/generated-images/:image_id`

Serves the original validated PNG, JPEG or WebP bytes with their detected
`Content-Type` and `X-Content-Type-Options: nosniff`. The ID must identify a
committed image on that thread. Unknown IDs and different owners return 404.

### OCR turns

Send `/ocr` or `/ocr <instruction>` to `POST /api/threads/:id/turns` with
one to eight entries in `images`. Workspace files, queue, live steering and
edit-and-resend are unsupported. Admission failures include `ocr_images_required`,
`ocr_unavailable` and `ocr_access`. A request with no images cannot reuse history.
Each `ocr_page` event has a `message_id` of the form `index/count` (one-based),
a per-thread `seq`, optional `text` and a status in `err`. Only an empty
`err` means success. A successful page with no text is blank. A page with
`ocr_incomplete` can carry partial text for display only. Keep the newest
event per page and turn. Successful processing produces an `agent_message`.
Normal Stop and failed-turn retry apply. Retry reuses the turn ID and completed pages.

Paired clients check `ocr_check` before staging files. Use `start` or `send`
with ordered image puts. Rejected OCR admission on `start` leaves the puts
staged and creates no thread. If a successful log page has `ocr_clipped`,
request `ocr_text` with `thread_id`, `expected_turn_id`, `from_event_seq` and a
zero-based Unicode code point `offset`. Read `ocr_text.text` and pass `ocr_text.next` as the next
offset while `ocr_text.more` is true. Only successful pages from that thread and
turn can be expanded.

### Image generation turns

Submit a leading `/image <description>` through the normal turn API. It starts a
cancellable image-only turn. The stream and history expose `image_generation`
events keyed by `thread_id`, `turn_id` and `tool_call_id`. `text` carries
`running`, `completed`, `failed`, `cancelled` or `unknown`. `completed` carries
one entry in `images` with `id`, `name`, `mime`, `width` and `height`.
New PC-generated references also include `sha256`, the lowercase hexadecimal
SHA-256 of the encoded image bytes. Older references may omit it. A digest or
metadata mismatch returns HTTP 404 or paired `not_found`, without image data.
Failures carry a bounded machine reason in `err`. An interactive manager turn
can carry multiple cards. Group stages by the full key, as calls can finish
out of order. Duplicate calls or trimmed prompts return
`image_generation_already_attempted` to the manager. Further distinct calls
after eight admissions return `image_generation_limit`. Neither refusal starts a card.

The phone sees the same event identity and a single `generated_image` reference.
Encrypted `generated_image_chunk` takes `{thread_id,image_id,before?}` and
returns the existing `file_chunk` envelope with the image ID in `path`. Each
response contains at most one bounded chunk. Composition advances by
`next_offset` until `more` is false.

### `GET /api/threads/:id/terminal`

WebSocket. One connection is one PTY, started in that conversation's
workspace — the project's directory when the conversation belongs to one,
otherwise `workspaces/<thread-id>/`. Query `cols` and `rows` set the initial
size (defaults 80×24). The client does **not** send a path: a `cwd` query is
ignored.

First text frame:

```json
{"type":"ready","cwd":"/Users/me/repo","shell":"/bin/zsh"}
```

`ready` is sent **before** the shell is forked, so the tab can name the
directory even when the PTY cannot start (then a `{"type":"error","error":"…"}`
frame follows). Then binary frames are raw PTY output. The client sends binary frames as
keystrokes and text frames `{"type":"resize","cols":120,"rows":32}` to
reflow. Closing the socket kills the process group.

A missing conversation is `404` before the upgrade. Eight sessions per
process is the cap (`429`). Same-origin only: a foreign `Origin` is `403`,
including a DNS-rebind host that matches `Host` but is not loopback. A
missing `Origin` is allowed only from a loopback peer.

### `GET /api/projects/:id/terminal`

The same PTY when there is no open conversation. `cwd` is the project's
resolved working directory. Missing project: `404`.

### `POST /api/open`

Body `{"url": "https://example.invalid/docs"}`. Opens the URL in the platform
browser. The desktop shell calls this. A browser tab does not, even when
`capabilities.open_url` is true, and uses a new window instead. A non-loopback
bind leaves the hook unset, so this is `501`. Only absolute
`http`/`https` URLs are accepted (`400` otherwise). The webview must never
navigate to the destination — that would replace the app with a third-party
page.

## Scheduled tasks

Same-origin only: mutating `/api/schedules` with a non-loopback `Origin` is
`403`. No CORS headers.

A wait is a `schedule` row. Each fire (or skipped tick) is a `run`. Inbox
`unread` is a **count** of runs with `unread=true`. Quiet runs are not unread.

`POST /api/schedules/runs/:rid/read` is registered before
`/api/schedules/:id` so `runs` is not captured as an id.

### Manager thread-wake policy

An explicit human prohibition on parking the current conversation governs
`schedule_wake` and a thread `report_schedule` with `next_in_s`. The policy is
derived from original effective human `user_message` / `steer` events and
persists independently of compressed replay. Only a later explicit human
allowance can release it. Manager answers, schedule prompts, summaries, skills
and peer messages cannot grant permission.

Human cancellation of a thread wake through `DELETE /api/schedules/:id` or
phone `cancel_wait` directly establishes the same restriction on that wake's
target conversation. The cancelled row and its `schedule_cancelled` event with
`role: "human"` commit together. This structured action needs no semantic
classification. The first human cancellation still records this authority when
a one-shot is already `done` (including a running claimed check), or the manager
has already cancelled the row. An earlier local human receipt for that exact
schedule ID and target makes the DELETE idempotent; repeating it cannot
override a later explicit allowance. A later ordinary request to continue work
leaves the restriction intact; explicit human permission to wait can release it. Model
`cancel_schedule`, `report_schedule(keep:false)` and standalone cancellation do
not establish this restriction.

The tools return recoverable JSON `ok:false` results with code
`thread_wake_prohibited` when prohibited, or `thread_wake_policy_pending` when a
human source has not been classified or its extraction failed. Both the tool
boundary and storage transaction enforce the policy. A refusal leaves the wait
row unchanged and emits no armed `schedule` event, so the UI cannot render a
new armed card from assistant prose. A classified denial's `tool_result` has
`source_seq`, `source_text` and `source_quote`. Pending classification
includes the first `pending_seq` and the number of unclassified inputs in
`pending_count` when known. Each verification classifies at most 16 inputs
within a 30-second context deadline. `retry_same_turn:true` asks the manager to
retry the same tool call and continue from saved decisions in the current turn.
Source sequences are `events.seq`, not
`messages.seq`. These existing tool results remain in the same turn's Trace.
A human-cancellation refusal also carries `source_kind: "schedule_cancelled"`;
its `source_text` is the cancelled schedule ID and `source_quote` is empty.
It does not fabricate a human message or quote.
A report without `next_in_s`, including `keep:false` cancellation, remains
available. Supplying `next_in_s` still refuses the whole call before any
cancellation. The existing
human-turn restriction on `schedule_task` is unchanged.

Classification runs only when a manager attempts to park the conversation.
Each verification has a total 30-second deadline including cancellable gate
waiting, and a turn may classify at most 16 uncached human inputs. Successful
decisions persist across turns; a later turn may continue pending backfill.
The same failed input is not requested again during that turn. Deadline,
budget and extraction failures return pending while the manager continues
working. Runtime System context carries the source event seq and a quote
bounded to 256 runes; the denied tool result retains full `source_text` and
`source_quote`.

The policy is conversation state, with no new settings or mutation endpoint.
Human schedule creation, editing, pause/resume and Run now retain their existing
boundaries; these direct operations do not clear the manager's restriction.

### `GET /api/schedules?status=&kind=`

Returns every wait, optionally filtered. `unread` is the global unread count,
not the filtered subset.

```json
{"schedules": [
  {"id": "sch_ab12…", "kind": "thread", "thread_id": "th_ab12…",
   "origin_thread_id": "th_ab12…", "title": "wake", "prompt": "…",
   "every_s": 60, "status": "active", "next_run_at": "2026-09-19T02:00:00.000Z",
   "last_run_at": "2026-09-19T01:59:00.000Z",
   "created_by": "human", "…": "…"}
], "unread": 2}
```

`kind` is `thread` (wake an existing conversation) or `standalone` (use an
independent results conversation). `status` is `active`, `paused`, `done`, or
`cancelled`. A standalone fire reuses the earliest unarchived conversation in
the selected project linked to a standalone run of that schedule with status
`findings`, `error`, or `running`. Each fire keeps distinct run and turn IDs.
Empty reports do not add unread results. Unattended successful empty checks
preserve existing results from findings or errors and their recency.

List, detail, create and update responses can include two read-only fields.
`target_thread_id` identifies an existing wake target or the reusable
standalone result conversation. It is omitted when there is no eligible
conversation. `running: true` means the job has a running run, holds an
in-memory one-shot reservation, or its target conversation is running a
turn. An idle conversation in plan mode omits `running`.
`last_run_at` records the latest admitted one-shot or claimed recurring
check, including Run now. It is omitted before the first such fire. A busy
tick can update `next_run_at` while keeping the previous `last_run_at`.

`GET /api/threads` and `GET /api/threads/:id` can return
`schedule_source: {schedule_id, origin_thread_id?, origin_title?, origin_available?}`.
Paired-phone listings include the same optional object on conversation,
running, and unread rows. `origin_thread_id` remains available after the
source conversation is deleted. Only a currently resolvable origin has
`origin_available: true`. The relation follows persisted standalone runs,
including legacy fires with an empty run kind on a standalone schedule.

### `GET /api/threads/:id/schedules`

Schedules related to the open conversation. `schedules` is the union, live rows
first (`active` and `paused`, then `next_run_at`). `created_by` is the
subset that minted this conversation.

A row is included when it is a non-cancelled `kind=thread` wake whose
`thread_id` is this conversation, or a fire on this conversation minted it:
the run's `kind` is `standalone`, or the run's `kind` is empty and the
schedule is still `standalone`. A cancelled wake that only used to land
here is omitted. A cancelled job that minted the conversation stays, so
the chat can still open it. `origin_thread_id` does not put a job on the
conversation that created the job. A missing conversation is `404`.

This association response retains completed conversation wakes. The desktop/Web
right rail shows only `active`/`paused` bound wakes plus `created_by` jobs, with
terminal jobs labelled by status. The Scheduled tasks table shows completed
wakes alongside active and paused tasks. The task name opens its available
conversation and marks unread findings or errors for that conversation as read.
A one-shot that fires becomes `done` when its bound `schedule_run` and turn
are saved. The run and turn can still be `running` until execution ends.

```json
{"schedules": [
  {"id": "sch_ab12…", "kind": "thread", "thread_id": "th_ab12…",
   "status": "active", "…": "…"}
], "created_by": ["sch_cd34…"]}
```

### `POST /api/schedules` → `201`

Body: `kind`, `thread_id`, `origin_thread_id`, `project_id`, `provider_id`,
`model`, optional `title`, `prompt`, exactly one of `delay_s` / `every_s` / `cron`,
optional `max_runs`, optional `until` (RFC 3339). `created_by` is always
`human`; the body cannot set it. Thread wakes need `thread_id`. A `cron`
fires at the first later minute whose wall clock matches in the server's
local zone; a wall time that a daylight-saving change skips does not fire that
day, and later matches on the same day still do. An omitted
`title` plants a truncated prompt and asks the conversation namer for a short
inbox label (`title_auto` until the name lands or a title, prompt or cadence
edit takes ownership). The manager's `schedule_wake` tool persists the
bound conversation's project on the schedule when arming or replacing a wake.
Moving a conversation between projects also updates its bound wakes.
Responds `{"schedule": {…}}` with the current target and execution state
when available.

A positive `max_runs` caps claimed fires. The last permitted fire marks the
schedule done while its run can still be in progress. The scheduler retires
active schedules when their end time is reached. Both the ticker and Run now
honor these limits. If the target becomes busy or enters planning before turn
admission, the run records a busy skip without an unread error. The schedule
keeps its previous fire count and last run time. When a final recurring claim
is skipped, the schedule gets its next slot unless it was paused or cancelled
in the meantime. The cadence and its run receipt commit together against the
observed schedule.

### `GET /api/schedules/:id`

The row plus its runs, oldest first. The row includes the optional
`target_thread_id` and `running` fields described above. Missing ids are `404`.
A run may include `preamble_streak` when a recurring check failed with
`scheduled_preamble_only`. The count is specific to that run. At three
consecutive failures the schedule returns `status: "paused"`. Use the normal
resume operation after reviewing the task or model.

```json
{"schedule": {"id": "sch_ab12…", "…": "…"},
 "runs": [{"id": "srun_cd34…", "status": "findings", "unread": true,
           "summary": "…", "thread_id": "th_ab12…", "turn_id": "tn_cd34…"}]}
```

### `PATCH /api/schedules/:id`

Pause/resume with `{"status": "paused"}` or `"active"`. Also `title`,
`prompt`, cadence, and destination. A title patch takes ownership
(`title_auto` false). Prompt or cadence edits also take ownership and keep the
existing title when the request omits `title`.
When cadence changes, send exactly one of `delay_s`,
`every_s`, or `cron`. The others are cleared and `next_run_at` is recomputed
from now. Resuming an overdue interval or cron schedule without a cadence
edit sets its next future interval or cron occurrence in the same write as
the status update. A future slot or a one-shot's due time is preserved on
resume without a cadence edit. Omit `kind` to leave the destination alone. A destination edit sends `kind`:

- `thread` with `thread_id` of a conversation that exists and is not archived.
  The host saves that conversation's current project as `project_id`,
  or an empty value for a projectless conversation. The row's provider and
  model stay available for a later switch back to standalone.
- `standalone` with `thread_id` empty and `project_id` the workspace, or
  empty for a directory of its own. If the row has no provider or model yet,
  the save copies the current default. `origin_thread_id` is not changed.
  `next_run_at` is not recomputed.

An active or paused wait can move. A done or cancelled wait is `400`. A
missing or archived conversation, or a missing project, is `400`. A busy
target still saves. The next fire skips with `skipped_busy`. A one-shot still
being prepared rechecks its execution fields before it starts. A bound
one-shot and an already claimed recurring fire keep their original
destination. A quiet archive follows the kind stored on that run. Legacy
empty run kinds are frozen from the pre-edit schedule in the same transaction
as the destination and optional pause/resume edit; a rejected status or active
cap rolls the whole patch back. A claimed old wake remains Waiting on its
original conversation until its fire ends. Moving the last wake releases the
old parked workers or resumes its pursuing goal only after that commit.
The transaction rechecks that the row is still active or paused before freezing
run kinds or changing any fields. A concurrent cancellation or one-shot
admission that made it terminal rejects the entire destination patch.
Other pending wakes and active turns retain their existing ownership.
Cancel is `DELETE`, not a status patch. Responds
`{"schedule": {…}}`.
If a recurring fire ends with a context-window rejection after compaction,
the fire remains an unread `error` run and the schedule becomes `paused`.
The turn/run error advises lowering the completion-token cap or shortening
the request. PATCH it back to `active` after correcting the cause.

### `DELETE /api/schedules/:id` → `204`

Cancels an active, paused or done wait and preserves its conversation, files,
turn and run status, results, and unread state. Running checks continue.
For a thread wake, the first human DELETE also accepts an already
manager-cancelled row and records the human restriction.
A repeated human delete is `204`. Unknown ids are `404`.
Cancelling a previously active or paused `kind=thread` wake while
its conversation is idle starts the next standing-objective turn when one
is still open (`goal_continued`). A live turn is left alone; auto-continue
resumes when that turn finishes. A wait with no standing objective stays
idle. Deleting terminal history does not start a new goal turn. Standalone jobs
do not start a turn on the origin conversation.
Cancelling a thread wake also records a durable human prohibition on manager
rearming for its target conversation. Sending “continue” does not allow the
manager to recreate the wait; a later explicit human allowance does.
Cancellation and that authority receipt commit atomically, so a failed receipt
write does not partially cancel the wait. Repeated deletes match the original local human receipt by schedule
ID and target, and do not create another restriction or receipt, even after
later explicit permission. A manager cancellation or a notice relayed from
another conversation does not count as that human receipt. A destination
changed since selection refuses without cancelling the new target.
Standalone cancellation and the manager's own cancellation tools do not grant
this human authority.

### `POST /api/schedules/:id/run` → `202`

Fires now, even when `next_run_at` is still in the future. Body none.
Responds `{"turn": {…}}` like `POST /api/threads/:id/turns`. The turn is
`schedule_continue`. A paused, done, or cancelled wait is `400`. A target
conversation running a turn or in plan mode returns `409` with
`code: "skipped_busy"`, as does an already claimed fire. This includes a
reused standalone result conversation. A busy skip during selection
preserves the remaining run budget. For a `thread` wait, an early cron fire
consumes that due slot (`next_run_at` becomes the occurrence after the one
that was pending) and an interval resets from now. For a `standalone` task,
a manual Run now while `next_run_at` is still in the future preserves that
scheduled `next_run_at` while still recording `last_run_at` and `run_count`.
A delay one-shot stays active during preparation.
If the conversation becomes busy before admission, an eligible wait stays due
and its run count stays unchanged. Successful admission marks it `done` and
saves the bound run and turn together. The composer wait banner hides while
that conversation is working. If the one-shot is cancelled, changed, or expires
during preparation, Run now returns `409` with `code: "schedule_changed"`.
For a first independent one-shot, the result conversation appears with that
same commit. A failed attempt before admission can leave an error receipt.

When tools are available and the manager returns call markup in prose
without structured tool calls, the engine withholds that output before
schedule-claim verification. A `scheduled_tool_prose_rejected` event retains
the original output in Trace. After recording `model_retry` with reason
`scheduled_tool_prose`, the engine requests a structured call or text result
in the same turn. Another such reply leaves the turn and run in `error`,
the final empty and the run unread. This allowance survives replacement
and is separate from empty-response recovery.

A nonempty text result may finish the check without any tool call or explicit
`report_schedule`. Unchanged state, a blocker or an answer that fulfills the
task can all be legitimate. With answer verification on, an explicit
`preamble_only` verdict with no concrete app scheduling claim withholds an
announcement of future work that supplies no result. The host does not use
wording, language, length or similarity tests. This path excludes recorded
tool results, explicit reports, worker progress, history reports and
iteration limits. It makes no judgment about whether a claimed finding is true.

The withheld candidate stays out of public events, Trace and future manager
history. The turn and run end in `error` with empty final and unread run.
Trace exposes `scheduled_preamble_only` and the count or pause outcome in
`turn.error`, the terminal error event's `err` and the run's `summary` in
the schedules API. There is no automatic manager retry for this verdict.
Automatic and manual fires count together. A busy skip preserves the count.
A different result, resume, rearm or an edit to the task, destination, model
or cadence breaks the chain. One-shot checks can fail without being paused.
A count write failure is reported without claiming a pause. A failed
execution-record lookup before review or deferred recovery returns
`scheduled_result_unavailable` and withholds the reply without counting it.

An accepted text result becomes findings and stays unread. Tool selection remains
automatic, including recovery. A blank/whitespace final with neither a real
tool result nor an explicit report continues once in the same turn
(`model_retry`, reason `scheduled_no_activity`). A second empty response ends
the turn and run as `error`, leaving the run unread, with
`scheduled check ended without returning text, executing a tool or reporting its result`.
Automatic fires use the same rule. Explicit empty findings remain quiet and
take precedence over final text; a real tool result preserves the existing
omitted-report fallback. Synthetic retry cleanup is not a tool result.
No new run is created by this continuation. A text result ends this check;
it does not establish that external effects occurred or complete a standing goal.

A failed scheduled check can finish while its workers continue under an
executable standing goal or an active same-thread wake. This applies to the
empty-response failure above and ordinary model failures, including a rejected
request or exhausted in-turn transient retries. The engine persists
`workers_retained` before the terminal error and keeps the same registry,
worker IDs and ongoing calls. The turn/run stay `error`, the run stays unread,
and this failure does not automatically block the goal or immediately start
another goal turn. A later scheduled fire or explicit human action can collect
the same workers.

A goal that is complete, blocked, capped, idle, in plan mode or out of
automatic-turn budget cannot provide that ownership. In plan mode, conversation
wakes cannot execute either, so an active wake does not provide worker
ownership. A claimed one-shot that
has become `done` is not a future wake. An independent schedule's origin
conversation alone is not an owner. Stop, removal of the final owner and the
existing resource/watchdog stop conditions still stop workers; a failed
ownership-receipt write cannot grant retention. See `C-009` and `C-027`.

A context-window rejection is not that retry: the turn compacts once, and if
the next call still does not fit, the turn errors with the window sentence.
A repeating wait (`every_s` or `cron`) is then paused so the next tick cannot
send the same prompt. A delay one-shot is not paused. Resume is
`PATCH` `{"status":"active"}`.

### `POST /api/schedules/runs/:rid/read` → `204`

Clears `unread` on that run. Missing ids are `404`. Already-read is `204`.

## Troubleshooting

### `GET /api/trace/:turn`

Each response reads the turn, events, model calls and optional graph count
from one database snapshot. Events and calls must match both the turn and
its conversation. A failed lookup returns an error without a partial trace.
Host-marked graph payloads and nonempty restart checkpoints use the same
credential filtering as the CLI. Stored recovery data stays unchanged.

Thread-wake tool refusals retain `thread_wake_prohibited` or
`thread_wake_policy_pending` in the existing `tool_result` JSON. A classified
denial retains `source_seq`, `source_text` and `source_quote`; pending
classification retains the known `pending_seq` and `pending_count`, plus
`retry_same_turn:true` when the tool advises a same-turn retry. Compaction may remove the
original message from model replay but does not remove this event-based policy
evidence.
No armed `schedule` event is emitted by a refused arm or recadence.

For a failed model request, `turn.error` and the stored `error.err` keep the
HTTP status and concrete API rejection/response-decoder reason. Public text
excludes raw response bodies and graph paths, masks credentials, and limits
the cause to 512 runes. A JSON decode error does not imply invalid tool arguments.
`llm_calls[].err` records the model failure. Failed reads and premature EOF
after successful streaming headers include `received_bytes` (decoded HTTP
body bytes, including SSE framing), `last_received_at` (RFC 3339 UTC, omitted
until bytes arrive), and `request_id` when the response has a single
Gateway-format `X-Request-ID`. The diagnostic omits response content and
raw socket details. A transport read timeout produces public
`model response read timed out` and the `model_retry` reason
`model_read_timeout`. Header deadlines, configured stream idle and caller
cancellation retain their separate behavior.

```json
{"turn": {"id": "tn_cd34…", "status": "done", "duration_ms": 12480, "…": "…"},
 "events": [{"seq": 1, "kind": "user_message", "…": "…"}],
 "llm_calls": [{"agent_id": "manager", "model": "some-model", "input_msgs": 6,
                "input_chars": 4210, "output_chars": 880, "duration_ms": 2210,
                "prompt_tokens": 90, "completion_tokens": 12, "total_tokens": 102,
                "cached_tokens": 20, "reasoning_tokens": 0,
                "finish_reason": "stop", "tool_call_signal": "none"}]}
```

When the turn had the work graph on (`turn.graph_tools`), the response adds
`graph_unrecorded`, the number of tool results since its last accepted graph
write. The count is diagnostic. On-demand local replay only uses supported
receipts from completed turns, so not every counted result can produce a
record. `update_graph` and `read_graph` calls appear in the tool timeline.
The CLI omits this count.

Model calls record sizes, billed tokens and durations, not prompts: enough to
explain why a turn was slow, expensive or failed, without turning the database
into a transcript archive. Token fields are `0` when the endpoint did not say.

For a recorded Chat request, `finish_reason` retains the observed reason
such as `stop`, `length` or `tool_calls`, even across a trailing usage frame.
Responses records the native `response_status` and uses the adapter's
`stop` or `tool_calls` on a successful completion. An incomplete response
uses its reported reason, such as `max_output_tokens`. Unrecognized reason
text becomes `other`. A missing reason stays absent. `request_id` accepts
one 32-hex-digit `X-Request-ID` for correlation with the Gateway.

`tool_call_signal` describes local function calls seen by this client.
`decoded` means at least one structured call or fragment reached the adapter
output. `unparsed` means a wire field or terminal signalled a call but no
fragment came through. `none` means no such signal was observed in inspected
frames. `unknown` indicates incomplete inspection, including a malformed
envelope or a Chat JSON body or SSE line above the 1 MiB inspection limit.
An absent field carries no observation, including on older calls. Quoted
tool syntax in prose and hosted tool events are separate. This summary
cannot establish whether a gateway omitted data, whether all fragments were
complete or whether any command ran. Check `tool_result` for execution.

`llm_calls[].generation` optionally identifies the worker execution that made
the request. It is a positive worker generation, separate from the model-output
`message_id` lifecycle. The request retains that identity through streaming,
failure and resumption of the same worker. Manager and auxiliary calls omit it.
Legacy or otherwise unknown `0` values are also omitted and are not backfilled
from timestamps, event order or the worker's latest roster entry. This metadata
is recorded for every worker; it does not establish completion
or collection without the matching lifecycle and tool receipts.

## Static assets

`GET /` and any unmatched path that looks like a client route serve the SPA
(`frontend/dist`), with `index.html` as the fallback so a deep link and a
browser reload land on the app. Missing files under `/assets/` (and any other
path with a file extension) return `404` text, not HTML: WebKit refuses to
execute a module whose `Content-Type` is `text/html`, which is how a hashed
JS file that vanished used to paint a white window. Unknown `/api/*` paths
return `404` JSON instead of HTML. The tree is copied into memory when the
server starts, so a later Vite rebuild of `frontend/dist` cannot delete hashed
files out from under a live `desktop` / `web` process. From a checkout,
`desktop` and `web` rebuild that bundle when the sources changed
(`frontend.Load`); a shipped binary serves the `go:embed` snapshot. Without
`index.html` the API still works and `GET /` is a 404.

## Host manager task coordination

`F-135` / `C-021` adds manager tools, not an unauthenticated HTTP endpoint:

| tool | arguments | result |
|---|---|---|
| `list_tasks` | `{}` | `self_thread_id`, other active `tasks` with `thread_id`, `workspace`, `request`, `goal`, `status` |
| `send_task_message` | `{thread_id, text}` | `ok`, recipient `thread_id`, durable inbox `seq`, `stored`, `notice_queued`, `acknowledged: false` |
| `read_task_messages` | optional `after_seq`, optional `limit` (1–100, default 20) | `messages` with source IDs/body/time/seq, `next_seq`, `more` |

Omitting `after_seq` uses the saved read cursor; `0` rereads. Read pages advance
that default cursor only forward. A peer reply, not a send/read receipt, confirms
an agreement. Invalid JSON/fields, missing or archived recipients and storage
errors return an `ok: false` tool result. Sending neither starts an idle task nor
resumes or interrupts an active one. Model-supplied sender fields do not control
identity. Peer content grants no human authorization.

Live sends verify both conversations, the sender's turn and the inserted
message together. A removed receiving turn gets no manager notice. Inbox pages
that require cursor advancement return an error without messages if the stored
cursor cannot be confirmed. Retry with the saved cursor after a concurrent cut.
An empty explicit read beyond the end leaves the default cursor unchanged.

The named SSE / phone event `task_message` carries normal event fields plus
optional `source_thread_id` and `source_turn_id`. `text` is plain peer text, not
JSON. The host stores it before delivery, desktop and phone render a notice with
its source, and phone text retains the existing `event_chars` clipping. The
sender's tool-result receipt links to the recipient event by inbox sequence and
source IDs. A message received during an active turn is also in that turn's
Trace. Reading advances the inbox cursor and leaves the timeline row intact.

### Worker watchdog recovery

`finished.err` records worker lifetime timeout, worker ID and consecutive count.
After three consecutive watchdog failures, resume or same-role spawn returns
`WorkerTimeoutLimitError`; the existing `error` event and Trace retain the cause.
A goal blocks and only the recurring schedule bound to this turn pauses; its run
remains `error`. Provider idle failures and cancellation do not count. Explicit
human messages or goal Start reset recovery; automatic fires and `reopen_goal`
do not. Event kinds and phone RPC shapes stay stable. See `C-019` and
`worker_timeout_test.go`.

### PC image MIME normalization (F-140 / C-028)

The composer retains image-suffixed generic binary/UTI drops as vision input and normalizes their MIME claim before the existing turn/steer image payload. Bytes remain unchanged. Explicit text/PDF files stay attachments. The server still sniffs real bytes and rejects unsupported or mismatched claims; client filename inference is not content validation. See [C-028](CONTRACTS.md#c-028-image-intake-retains-vision-bytes).

`POST /api/threads/:id/input-images/:image_id/ocr` extracts text from the
single stored image identified by the same path as its preview. It uses the
configured and authorized `ocr` role and returns `{"text":"…"}`. An empty
string represents an image with no recognized text. The HTTP request owns the
call and the result stays in the preview. Missing images return 404. An
unavailable role returns 403, a busy extraction service 429, an upstream
failure 502 and a timeout 504.

## Engine restart handoff (`F-110`, `C-027`)

`POST /api/engine/restart` prepares the current engine for a launcher-owned
replacement. It does not start a second process itself. Same-origin checks
apply. The handler sets a 19s deadline for one shared, idempotent handoff; the
launcher reserves the remainder of its 30s budget for exit and new readiness.
New turn admission returns `409` with `code: "restarting"`.

A `200` acknowledgement is returned only after durable checkpoints:

```json
{"stage":"ready","threads":2,"workers":3,"settled":3,"checkpointed":3,"threads_checkpointed":2,"ready":true}
```

`GET /api/engine/restart` reads those progress fields without changing state.
`stage` is initially empty, then `preparing`, `summarizing`, `checkpointing`,
`ready`, or `failed`. The endpoint
is safe to read while handoff runs. `checkpointed` counts worker checkpoints;
`threads_checkpointed` counts conversation checkpoints. The shared
`summarizing` wait lasts up to three seconds and can end earlier to leave time
for final writes. During `summarizing`,
`settled` counts workers that finished or whose handoff stop was requested; it is
not task completion or durable checkpoint confirmation. A single warning after
half the summary window lists pending worker IDs/roles per conversation. Final
writes retain completed workers and mark still-pending tool calls as unknown.
A failed save or expired deadline returns an error. A save retry reuses the frozen recovery state rather than granting another
summary period. A disconnected caller cannot turn an incomplete save into a
positive acknowledgement.

The same turn's event/Trace stream contains `restart_preparing`,
`engine_restart_checkpoint`, `restart_ready`, `restart_resumed`, `engine_restore` and `user_stop_requested`.
`engine_restart_checkpoint` is versioned recovery data, hidden from ordinary
conversation rendering; it is not a completed answer, tool result or worker
creation. Desktop, Web, phone and the live event stream keep its sequence
with an empty body. Trace and recovery still read the stored payload.
Unknown interrupted tools require verification of external effects.

The named SSE / phone event `ask_recovered` restores one original unanswered
questionnaire. Its `thread_id`, `turn_id`, manager identity and `tool_call_id`
refer to the existing call; `text` is the original argument JSON
`{"questions":[...]}`. It contains neither answers nor manager/worker history.
It is persisted before broadcasting or entering the recovered wait. It does
not represent a new tool execution or successful result. PC/phone live,
reconnect and paged replay keep an already accepted answer authoritative over
late unknown receipts and duplicate call/recovery events.

An acknowledged user Stop is recorded as `user_stop_requested` before its
cancellation is signalled. Restart must consume that intent rather than
reviving the stopped turn. A pending accepted answer or iteration-cap decision
is retained even if its waiter had not consumed it before handoff. Phone
watch/log retain checkpoint sequence identity with an empty body; internal
manager/worker prompts and histories stay on the PC.

Restoring workers from a latest scheduled `error` turn additionally requires
a valid manager `workers_retained` receipt, a recoverable checkpoint, and a
currently executable goal or active same-thread wake. Only worker IDs named in
that receipt can be restored. Missing legacy receipts do not imply retention;
Stop, cleanup and checkpoint pauses revoke recovery. Worker restoration keeps
the manager turn/run failed, preserves its original error and unread result,
and neither reruns that manager nor fires its future wake early.

## Provider Responses tools and Trace

The turn's Trace includes `model_attempt_rejected` for relevant Responses
refusals and typed `logging_unavailable` failures on managed Gateway Chat
Completions and Responses. The event records the HTTP status, a bounded code
and phase, the adapter's action, and a validated request ID when available.
For `logging_unavailable`, the phase is `unknown` and the action is `stop`
because the same code can arrive before forwarding or after upstream work.
The desktop/Web Full log also receives this named event. Attempt diagnostics
are separate from model usage accounting.

`GET /api/settings` includes provider `api_mode` and `builtin_tools` (an array,
empty when disabled). `PUT /api/settings` accepts these fields in each provider:

```json
{"models":{"default":"cloud","providers":[{"id":"cloud","base_url":"https://endpoint.example/v1","model":"your-model","api_mode":"responses","builtin_tools":[{"type":"web_search","search_context_size":"low"}]}]}}
```

Omitting `api_mode` or `builtin_tools`, or sending JSON `null` for either,
preserves that field for the same provider ID; `builtin_tools: []` clears the
list. Other provider fields retain their documented PUT semantics. Empty/`chat_completions` retains the old protocol. Invalid API
mode, non-object entries, missing/non-string/duplicate/unsupported types or tools
on Chat Completions return `400` before changing configuration. API key omission,
clearing and masking retain their existing semantics. Supported types and cloud
resource limits are described in [configuration](CONFIG.md#provider-cloud-tools).

The provider adapter omits the optional `include` field in Responses requests.

The PC manager can use native Responses continuation when the Gateway
conversation capability advertises `responses_developer_history: 1`. The
initial `store:true` request places the fixed instructions in leading
`developer` messages in `input`. Top-level `instructions` apply to the
current request. The PC accepts a continuation ID only when the response
confirms `X-AIGateway-Responses-Mode: native` and
`X-AIGateway-Responses-Developer-History: 1`.

For append-only history on the same model with the same request settings,
`previous_response_id` references the saved history and `input` carries only
the new items. Changes to fixed instructions or history, or a rejected
continuation ID, trigger a rebuild from the complete local input. Without the
negotiated capability the PC sends complete input. The cursor is process-local.
Cache use is reported by upstream `usage.input_tokens_details.cached_tokens`.

`builtin_tool` is a durable event kind returned by `GET /api/trace/:turn` and the
conversation event log/SSE. Its `text` is JSON with `provider_id`, `model`,
`llm_call_id`, `id` (provider cloud call ID), `type` (such as web_search_call),
`status`, optional `action`, and `details` containing the actual cloud output item
(search queries/results or interpreter code/container/output when returned). Event `turn_id` and `agent_id` identify the actual
model caller. These are cloud receipts, never local tool-dispatch instructions.
For a negotiated `aigateway.tool` v2 stream, `builtin_tool` also carries
Gateway-approved descriptions, stages and resolved activity messages. The
client displays projected arguments only when the argument event includes
`default_display: true`. The invocation row uses the request and call IDs
through terminal status and history reload.
Quiet scheduled checks keep these receipts in Trace Full log while hiding cloud
activity notices from Chat. No local `tool_call` or `tool_result` is fabricated for cloud work. Receipts are
recorded when the model request ends, including partial/failed requests; only
provider-reported completion produces a completed status.

On a Gateway Responses conversation with negotiated `tool_events_version: "2"`,
the desktop manager requests live tool lifecycle events. These `builtin_tool`
receipts are durable as each event arrives. When a call starts, the engine
first persists the thinking that belongs before that batch, then records the
receipt, so Trace and replay keep the causal order. The JSON has `type: "aigateway.tool"`,
`request_id`, `id` (call ID), `tool_name` and `status`. The transcript updates
one row per request and call. It stores the Gateway's public projection and
the arguments explicitly marked for display. An accepted argument update sets
the call to running. A recognized progress stage can refine the running label.
A `tool_result.v2` data frame may carry the approved tool output. The host keeps
the arguments explicitly marked for display. An argument update without a progress
stage keeps the Started label, even when it arrives before the row first renders.
A `tool_result.v2` data frame may carry the approved tool output. Frames for
that schema are admitted up to the 32 KiB result payload plus a small JSON
envelope; other Gateway tool event frames keep the 16 KiB bound. The host keeps
that body on the call and persists it as `result` on the completed receipt only;
chat projections omit it. Work-graph `read_graph({"sources":true})` lists that
completed receipt when the body is citable, without fabricating local
`tool_call` / `tool_result` events. Completed status alone is not a source.
On a failed lifecycle frame, a valid public `error_code` and bounded `message`
are retained as `error_code` and `error_message` in the durable receipt. The
failure detail appears on visible tool rows on the live stream and after
reopening. Desktop and Web conversation views use the published FOFA alias in
`tool_name` to select a local title and query template. Query templates read
values by parameter name from the display-approved `tool_arguments.v2` `data`
object. The receipt retains the published alias and parameters for Trace,
including title-and-status-only calls whose parameters are omitted from chat. The enclosing Responses terminal
independently determines the turn outcome.

Gateway delegation receipts carry optional `agent: true` and `parent_call_id`.
For public delegated reasoning and output, each durable `builtin_tool` receipt
contains `schema` (`agent_reasoning.v2` or `agent_output.v2`), `event_index`
and `text` (the current fragment). Consumers group by `request_id` and `id`
and use `parent_call_id` to attach observed tools to the correct invocation.
The fields are optional for old receipts and ordinary cloud tools.

## Mobile Gateway account wire (`F-211`, `C-006`)

The phone calls the configured Gateway, not the PC loopback API. These routes
belong to AIGateway's `/client/api/v1` and use explicit Mobile Bearer credentials;
a browser cookie or Gateway API Key is not substituted:

| Method | Path under `/client/api/v1` | Purpose |
|---|---|---|
| POST | `/auth/mobile/start` | Name, platform, version, `device_pub`, candidate token and S256 challenge; returns public browser URI and private device code |
| POST | `/auth/mobile/poll` | Device code and verifier; reports pending/rejected/authorized/denied/expired |
| GET | `/auth/me` | Current account and exact Mobile session |
| GET | `/bootstrap` | Approved account's source identity, model API URLs, Pairlink URLs and heartbeat interval. Optional `models.profile` names one official model |
| POST | `/heartbeat` | Refresh server-observed presence, independently of PC connectivity |
| GET | `/link-hosts` | Paginated same-account PCs (`data` array plus `meta`); owned entries expose `owner_user_id` and full `host_pub` for exact pairing reconciliation |
| POST | `/link-hosts/:id/connect` | Selected PC, authenticated public key and labels; returns `data:{binding_id,ticket,host_pub,session_id}` without QR |
| POST | `/auth/logout` | Revoke this Mobile session |

Start/poll are public device-flow entry points; approved resource routes require
current account authority. A pending/rejected phone polls only its login flow or
reads `/auth/me`; it cannot bootstrap, discover models or connect PCs. Existing
anonymous QR redemption and encrypted Pairlink framing remain independent.
Standard `/v1/models` and `/v1/chat/completions` use the same Mobile Bearer after
approval and API authorization, retaining the Gateway's Key/account model and
quota enforcement. PC RPC never receives the Mobile credential or phone-private
provider secrets. See the Gateway API documentation for the authoritative wire.

`models.profile`, when present, is `{label, instruction?, tools?, context_window?}`.
`label` is the only official name. `instruction` is guidance for a PC-engine
turn and is not kept by the phone. `tools` is a subset of `read`, `write`,
`edit`, `exec`, `web_search`, `web_fetch`, `python_runner` and `screenshot`;
a missing field does not add a restriction, `[]` allows none of those tools,
and JSON `null` is rejected. `context_window` is an optional positive integer.
An empty or over-long label, guidance over 8 KiB, an unknown or repeated tool,
or an explicit null or non-positive window rejects the bootstrap. PC account
state becomes `unavailable` with reason `unsafe_response`. A rejected refresh
withdraws the previous projection before any catalog discovery. UTF-8 must be
valid. Name and guidance limits apply before trimming. The path through
`data` and `models`, the `profile` and `configurable` keys and known profile
keys must be unambiguous, including escaped and case-equivalent spellings.
A valid managed profile is not followed by a `/v1/models` discovery. The PC sends
the alias `account` and the paired phone uses its filtered catalog/policy; the
phone does not create a direct gateway chat provider or expose a presentation switch.

Optional `models.configurable` is the server-owned edit permission. Clients
send `X-AIGateway-Model-Roles: 4` on bootstrap and capability requests. The
v4 projection adds `realtime` to the ten v3 roles. A v3 gateway can serve a
second v3 bootstrap for translation and image defaults only when the account
and sources still match. Negotiation never grants access.

`models.defaults` maps supported role keys to nonblank model
names (maximum 256 bytes, known role keys, no control characters). If permission
is omitted, a legacy profile or fixed role list implies managed; a normal catalog
is editable. A managed defaults-only preset uses the enabled roles without
broader discovery. Chat requires a conversation binding. Explicit false cannot be overridden by a local preference.

Phone Account mode requires a selected same-account PC with a live link and
`meta.startup: ready`. Connecting/restoring/offline states retain the waiting page,
with installation/sign-in/connection guidance and no direct chat fallback.
A separately authorized live call can start while waiting. It needs no PC and
never creates a direct chat or changes the selected computer.
`meta` and `catalog` phone RPC responses carry `model_policy`; an unconfigurable
policy also refuses `refresh_catalog` and explicit model changes at the PC.

Automatic reconciliation calls the existing Connect route only for already
saved anonymous PCs whose full `host_pub`, complete Hub base endpoint and
`owner_user_id` match the approved Mobile account. Missing fields, ambiguous
identities, another Hub/base path or owner do not trigger migration; there is no
fingerprint/name fallback or new adoption endpoint. The server rotates to a
managed binding and retires legacy tickets. The phone saves the returned ticket
before reconnecting the selected PC, retaining that new credential for a bounded
local-save retry on failure. Ordinary transport reconnection does not call Connect.

Android opens only the validated verification URL in the default external
browser using the official Capacitor 7 AppLauncher; iOS/web retain Browser.
A launcher result other than `completed: true` fails without another open
attempt. This login's version-read and browser-launch acknowledgements each
use a cancellable fifteen-second wait. Cancellation/timeout ends the local
wait and consumes late native results; it does not revoke a dispatched OS action.
Native opener failures are classified as `browser_unavailable` without SDK text;
`gateway_timeout` and opener failures show account retry guidance instead of
claiming that the server rejected a request.

Control requests and managed model discovery use the original WebView fetch
preserved by the pinned Capacitor bridge. They omit cookies, reject redirects
and honor cancellation; a native bridge missing that original transport refuses
the request instead of substituting its redirecting native proxy. Native model
streams retain StreamBody's no-redirect and cancellable HTTP reader; managed
browser streams reject redirects too. Personal provider compatibility is unchanged.

## Task panel protocol v1

`GET /api/task-panels/catalog` returns `{plugins}` with the bundled definitions, including the EASM definition used to read saved portraits. The Agent's catalog lists only plugins that can be opened for new work. `GET/PUT /api/task-panels/settings` reads and merges task-panel settings independently of other settings. Invalid settings and unknown or null top-level fields return 400. GET omits the retired `easm` field. PUT treats that field as unknown.

A catalog definition may set `renderer:"native"` with an empty `entry`; such panels are drawn by a bundled app component and have no plugin document. `GET /api/threads/:id/panels` returns `{panels,cursor}`; `GET /api/threads/:id/panels/:panel` returns one visible owned instance, or404. Both reads admit instances with a running source or a committed observation. `DELETE /api/threads/:id/panels/:panel` persistently closes that instance, emits a deletion, and interrupts its running source. A successful close or retry returns 204; a missing or foreign instance returns 404. `GET /api/threads/:id/panels/events` emits an atomic `ready` snapshot and committed `panel_update` snapshot/patch/deleted records on its own cursor. Reconnect does not execute work. There are no renderer-facing data-write or source-start endpoints. Agent tool and iframe contracts are documented in [Task panels](TASK_PANELS.md).

The work graph's `graph_updated` frame, requested with `graph=1`, is described under [Projects](#get-apithreadsidgraph--get-apiprojectsidgraph).

Browser task panels negotiate `panels=1` on the existing conversation events URL. Named `panel_ready`, `panel_update`, `panel_error` frames have no SSE id and carry only their own body cursor. They never enter transcript replay or consume another persistent browser connection. Legacy subscriptions without the query retain their original frames.

Paired phones read through Pairlink `task_panels`, `task_panel_read` and `task_panel_cancel`. `task_panel_close {thread_id,panel_id}` performs the same persistent close as HTTP and requires an active paired link. The manifest contains no bulk state. A read freezes one `{panel}` snapshot or an exact-base `{change}` patch, transferred in at most36KiB raw/base64 chunks under the sealed frame cap. `panel_transfer` binds token, thread/panel identity, revision, complete size and SHA-256 to every offset. Continuation/cancel requests must name the same thread, panel and token. The complete envelope is at most64MiB; oversized manifests/transfers return `too_large`, invalid scope/offset `bad_request`, missing instances `not_found`, and stale tokens `transfer_expired`. One connection retains one immutable body until replacement, exact cancel or close. New manifest revisions never change an in-flight body. See [mobile transport details](TASK_PANELS.md#paired-mobile-transport).

The manifest and first read accept `easm_panel_version` (`"1"` or `"2"`). Omission selects v1 for an EASM panel stored at v2. This advertises a v1 manifest entry and sends a full snapshot matching the v1 definition. Version `"2"` allows the stored EASM definition and its eligible patch. Legacy PCs ignore the optional field. Other panel types retain their normal format.

## Live call API (F-183 / C-067)

- `GET /api/realtime/models` returns `{"models":[{"id":"<opaque>","source":"Gateway","model":"<public model>","configurable":true}]}` for the active desktop policy. Empty means there is no eligible call. The opaque ID belongs to this account source and model. A fixed role can return the alias `realtime`.
- `POST /api/realtime/client_secrets` accepts exactly `{"id":"<opaque>"}`. The engine rechecks the choice and device identity around the gateway request. Success returns `{"value":"ek_…","url":"wss://gateway.example.org/client/desktop/v1/realtime?model=…","expires_at":<unix-seconds>}` with `Cache-Control: no-store`. Invalid input returns 400, lost access 403, and a failed exchange 502. Both endpoints use the local app origin policy.
- Phone calls use the phone's own source and device Bearer. Append `/realtime/client_secrets` to the authenticated same-origin `/v1` or `/client/models/v1/gateway` base. POST `{"session":{"type":"realtime","model":"<name>"}}`. Verify the model, type and short credential before opening `/realtime?model=<url-encoded-name>` at that base. Browser WebSockets offer `realtime` and `openai-insecure-api-key.<ticket>` as subprotocols. Native phones present the same one-use ticket as a Bearer. Never use a persistent key in the socket URL.
- Exchange `session.created`, `session.update`, `session.updated`. Send continuous Base64 mono PCM16 LE at 24 kHz via `input_audio_buffer.append`. Send a user message in `conversation.item.create` with a single inline JPEG `input_image` when sharing video. Read `response.output_audio.delta` and `response.output_audio_transcript.delta` while capture continues. On `input_audio_buffer.speech_started` or manual interruption, cancel the current response and discard its remaining playback. A close or error ends the call. A retry requires a new ticket and confirmation.
