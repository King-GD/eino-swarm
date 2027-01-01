# Testing

For send and copy controls, compare regular and reduced motion after the
animation settles. Type with an IME, clear the draft, then check the main
and side chat buttons in both palettes. Check the button rectangle and
hit-test the edges inside the message row. Deny both clipboard paths,
select the original text, then retry with the keyboard or touch. Confirm
one write per attempt and no stale feedback after switching messages.
Exercise the project name and instruction fields through a refused save
and retry. Phone direct and paired replies use the system theme.

For desktop release trials, follow the [UTM plan](RELEASE.md#utm-desktop-gate).
Run `python3 -B -m unittest test_release_native test_release_windows test_native_macos_pool test_native_macos_queue test_native_macos_resilience test_native_macos_input_evidence` in `tools`.
Check unknown requests, digest changes, missing or reused case evidence,
wrong foreground PID, incomplete cleanup and publisher arguments. Compare
identical archives and selected stages in order. Include every attempted
round, its cleanup and any refusal. Report guest elapsed time separately
from the batch wall time including staging, collection and verification.
A successful rerun cannot replace an earlier failure.


In `frontend/e2e/queue-selection.spec.ts`, replace a stopped row between
the click and HTTP admission. Sending, removing or clearing from the old
view must preserve it. The queue tray test covers an arrival behind the open
dialog. The Go selection tests include live steering, interruption and
delivery as well as an idle start. Inspect the stored events and the queue.

Run `TestPhoneQueueSelection` in `internal/remote` through the encrypted
relay. Edit a row after Watch and verify refusal and a new selection for
idle send, live steer, interrupt and removal. Change planning independently.
In both projects of `mobile/e2e/api-error.spec.ts`, check a replacement,
explicit reselection and a legacy host. The phone client tests cover a
newer Watch arriving first and an unacknowledged LAN write during fallback.

For phone retries run `mobile/e2e/planning-input.spec.ts` with both browser
projects. Deliver a cancellation before the refusal. Check Enter, editing,
an attachment, a roster round trip and explicit discard. The phone tests
`composer-planning.test.tsx` and `phone-planning.test.ts` check the actual
operation for a message and a free-text answer, with Watch ahead of the
display, late link failure, return to planning and the next ordinary send.

In `frontend/e2e/planning-unread.spec.ts`, wait for the first model request
before inserting a steer. Input posted earlier may already have been read.
While the manager waits for an answer, edit the unread bubble, stop the turn
and leave planning. Sending stays blocked until planning is restored.
Use `frontend/e2e/conversation.spec.ts` for ordinary steering and queue edits.

In `frontend/e2e/planning-queue-edit.spec.ts`, send an independent message
with the same text as a protected row. Check that no DELETE was issued.
Change the ordinary copy from a second client as cleanup starts and expect
a revision conflict with both rows preserved. Also move a stopped planning
request into the composer after exiting planning. Check the restored
draft, refusal outside planning and one send after reentry. Edit a waiting
row before PUT and again in a separate scenario before DELETE. Confirm
the latest row survives both and the latter leaves an uncertain copy.
Run the draft follow-up tests in store, engine and server with `-race`.

In `frontend/e2e/planning-suggestion.spec.ts`, submit a suggested message
and change mode during the marker PUT. Require one refusal, no execution
turn and a recoverable draft. Cover command suggestions, a storage failure
and a missing delivery acknowledgement in the chip and draft unit tests.

For a refused planning draft run `frontend/e2e/planning-draft.spec.ts`.
Reload, press Enter outside planning and check for zero new submissions.
Restore planning, then require one scoped request and a cleared snapshot.
The store and HTTP composer draft tests cover a stale revision, an omitted
field, an empty intermediate edit and a successful versioned clear.
The `draft-refusal`, `draft-empty-edit` and `draft-reopen-mode` model
counterexamples distinguish losing the restriction at these three stages.

For a history edit, change planning after the last thread read in
`internal/engine/rewind_mode_test.go` and `internal/server/rewind_mode_http_test.go`.
Check both directions, the original rows, absence of a durable or live
rewind, the parked owner, and a successful fresh edit. The store cases
also reject an unbound replacement. In `frontend/e2e/planning-edit.spec.ts`,
open the editor in planning, leave planning and submit twice. Both requests
must preserve the restriction and draft. Restore planning before resending.
Run `make model-check` to cover rejection and recovery in the stream models.

For paired input, run `internal/remote/plan_input_relay_test.go` with
the race detector. Exit planning after the first PC mode read and after
a planning snapshot but before delivery over the encrypted relay. Check
the stored turn count, attachment reuse, queued row and retry mode.
Cover the outer operation in restore, login and LAN fallback checks.
Run the mobile unit tests and `mobile/e2e/planning-input.spec.ts` in
Chromium and WebKit. A stale PC or an unsupported operation must keep
the draft editable without issuing a second unrestricted send. Check
an attachment and a historical edit separately.

For planning input, run the tests in `internal/server/plan_input_http_test.go`
and `internal/engine/plan_input_test.go` with the race detector. Change mode
at the first JSON read and inspect actual manager HTTP tools. Exercise
insertion, interruption, an existing queue row and an awaiting question,
including an explicit planning restriction when the server is already in
execution mode. The refused request must leave those targets untouched.
In `frontend/e2e/plan-followup.spec.ts` leave planning both after the
browser submits text and while its upload is pending. Check the outgoing
body, 409, unchanged turn count, editable draft and retry. Reopen the
conversation to verify attachment retention. Exercise an unknown response
and a late refusal against a newer send in the composer draft tests.

For planning and queue changes, run the Go tests matching
`PlanningFollowup|WaitingRequestsPreserve|QueuedTurn|Followup|Steer`
with the race detector in `internal/store`, `internal/engine`, `internal/server`
and `internal/remote`. The server fixture observes the manager's actual
tool list. A worker role may have narrower permissions. Run
`frontend/e2e/plan-followup.spec.ts` for Stop, a second client's queued
row, refusal and retry. `mobile/e2e/api-error.spec.ts` checks the refusal message
in Chromium and WebKit against the test host. The relay test covers the
actual PC decision and durable delivery.
For an unread insertion, `TestUnreadPlanningSteerCannotBecomeAnExecutionRequest`
holds finalization after the manager's answer, delivers the message, then
leaves planning after the terminal event. It inspects the next manager's
HTTP tool list. `TestUnreadPlanningSteerDoesNotLoseAnImageOrClaimTheOriginal`
decodes the saved image and checks its bytes before and after queue removal.

For streamed Responses function identity, run
`go test -race -count=1 ./internal/provider ./internal/engine -run 'Responses(Reissued|FunctionIdentity|TerminalCan|RejectedIdentity)'`.
The HTTP fixtures verify two simultaneous calls, exact argument bytes,
filtered replay, paired native continuation, and refusal before either write
when the second call conflicts. The opt-in `ZWAI_E2E_BUILTIN_TOOLS=1`
browser suite checks the real delivery, Trace and cold transcript.

Phone history and navigation are covered by `mobile/e2e/conversation-open.spec.ts`
in Chromium and iPhone WebKit. The compact fixture exercises three turns,
one-tap Earlier, deferred work expansion and shared Chat/PC scrolling.
`internal/remote/log_compact_test.go` checks the encrypted watch and expansion,
hundreds of work events between answers, ask receipts, and the frame budget.
For native back, `testRightSwipeReturnsThroughAgentPages` in
`mobile/e2e/ios-wait-layout.swift` checks both a swipe from the center to
near the right edge and a fast swipe starting 30 points from the left edge.

The inbox search regression in `mobile/e2e/composer-layout.spec.ts` checks the
search font and visual viewport layout on both phone browser profiles.
The packaged XCTest `mobile/e2e/ios-inbox-search.swift` checks header, matching
row, search and New chat bounds against the iOS keyboard, then confirms query
and layout recovery after dismissal. Use `history=compact` with the offline iOS fixture.

For paired inbox history search, `internal/remote/thread_search_test.go`
exercises real encrypted relay and direct links. It checks an older body-only
hit, archived and tool-only exclusions, the frame budget and superseded queries. The real-pair
case in `mobile/e2e/conversation-open.spec.ts` searches beyond the first page
and opens the matching transcript in Chromium and iPhone WebKit.
The packaged WebView tests in `mobile/e2e/ios-inbox-search.swift` select a
loaded result and an unloaded history result while the keyboard is visible.
Use `history=compact&inbox-search=history` on the offline fixture.

The follow-up regression in `mobile/e2e/conversation-open.spec.ts` queries the
same long conversation from Desktop HTTP and the paired phone, including a
keyword saved after the former index limit. It also deletes an expanded inbox
row over the real PC API, waits for phone refresh, and pages from the repaired
cursor. A separate case deletes a history-only result while the search text
stays in place. `internal/store/search_long_test.go` exercises an older database schema,
failed repair and retry, FTS and short Unicode queries.
For C-008 also run `go test -race ./internal/store ./internal/backup`.
Remove each FTS hook, leave a single document missing, interrupt a rebuild,
ignore or alter a write and race a separate writer. Check both MATCH and LIKE.
Inspect full and project exports for stale rows and local objects, verify
failed cleanup refuses the archive and rebuild from restored source rows.
Compare these cases with the bounded `keyword-repair` group.

`mobile/e2e/lan-direct.spec.ts` changes the filesystem after the first file
page travels over pinned TLS. It compares the loaded inventory with the real
directory after the phone reloads and checks a new nested matching path
without refreshing the root. `internal/remote/files_mutation_test.go` covers
the same restart protocol at the sealed host boundary.

Current phone regression fixtures declare negotiated source capabilities and paired
LOCAL policy explicitly. Cached PC audio alone does not authorize Gateway audio;
an unavailable cache may still leave a disabled Gateway snapshot. Connection tests
wait until a dial has started before unmount and account for retained sockets when
switching PCs; a reused valid ticket intentionally avoids another connect request.

## Conversation export and explicit sharing (F-423 / C-066)

Run the projection, file, origin, account and gateway adapter checks with

```sh
go test -race -cover -timeout 2m ./internal/store ./internal/engine ./internal/conversationdoc ./internal/server ./internal/remote ./internal/desktop -run 'Test(Conversation|PDF|SelectionBinds|FailureClassification)'
cd frontend
npm run lint
npm test -- conversation-export desktop-account-menu i18n
npm run e2e -- conversation-export.spec.ts --workers=1 --retries=0
```

The Quality workflow selects these Go checks, the `conversation-share` TLC
cases and the browser scenario for changes to the export and share modules.
The model includes the previously observed JSON null to index-zero conversion.
Use independent ports, data and output directories for concurrent browser
runs. The browser test checks saved messages, downloaded bytes, hidden title,
account refusal and stale selection. The component tests exercise explicit
consent, ambiguous creation, disabled controls and owner revocation.

For a cross-service check, use an isolated gateway with a temporary approved
desktop account. Select part of a synthetic conversation, hide its title,
create a link once, then open it in a fresh signed-out browser. Check the
actual read response, rendered inert markup and absence of requests to
message URLs. Delete the original thread, revoke in the account menu and
verify a fresh read returns 404. Keep codes and credentials out of reports.

Native save acceptance uses the isolated guest lifecycle in
[NATIVE_TESTING_FAST_PATH.md](NATIVE_TESTING_FAST_PATH.md). Check the real
save panel, chosen file bytes and cancellation independently of Web downloads.

## Desktop task continuation (F-136 / C-065)

Use `internal/pairing.OpenInitiator` for a fresh Go client connection with
one outgoing session, including the phone fixtures. Pairlink can return its
link before the initial discovery write finishes. The first request could
then be dropped despite a successful send. The helper waits for the matching
setup callback within the caller's context. A shared receiving socket keeps
its existing callback.

Run `go test -race -count=1 ./internal/pairing ./internal/desktoppair`.
The ordering tests hold setup open, release it on either side of the opener
return, reject a different link, peer or session and check cancellation.
`TestDesktopFirstCallAfterEncryptedOpen` runs two desktop services against a
loopback relay and scripted account replies. It requires one dispatch and
the matching response. Keep the first version refusal in
`TestHostUpdateRequiresReadyEngineAndCurrentPairedLink` as the first RPC.
Offline host tests register Stop before Start so even a failed registration
cannot continue dialing during later tests.

Run the affected race suites in `internal/engine`, `internal/desktoppair`,
`internal/peerfiles`, `internal/peerresource`, `internal/server`,
`internal/remote` and `internal/app`.
`frontend/e2e/paired-work-conversation.spec.ts` and
`mobile/e2e/paired-work-conversation.spec.ts` exercise ordinary conversation
input with no dedicated collaboration panel.

Run all `peer-snapshot-*` cases listed by `python3 -B tools/model_check.py --list` for source scope,
ownership, release, expiry and range checks. Pair it with the actual desktop
dispatcher in `internal/app/peer_tools_test.go` and the private filesystem
cases in `internal/peerfiles/download_test.go`. Include same-length changes
with the original mtime, two-block reads, foreign devices, concurrent release,
restart, expiry, capacity and replaced managed directories. Browser checks
alone do not exercise a two-device transfer.

`TestPlanningPeerCanListFilesWithoutBeingToldToImportThem` uses a local HTTP
model to verify the planning specialist's actual schema, force a denied
import and check that the conversation has no new attachment. The execution
case in `TestDesktopPeerChildKeepsItsToolSurfaceOutOfTheManager` checks that
file import remains visible outside planning.

`TestDesktopPeerThroughGateway` takes a private fixture path in
`ZWAI_TEST_PEER_GATEWAY_FILE`. `TestDesktopPeerPhoneModelThroughGateway` uses
`ZWAI_TEST_PEER_MOBILE_GATEWAY_FILE` with an additional approved mobile identity.
Run them serially when sharing device identities. Both start two real engines.
The phone test sends ordinary text over Pairlink and observes the manager
and sub-agent HTTP model requests. It checks that the manager delegates
through `continue_desktop_task` and receives the final result with an optional
graph source reference. The local delegation and phone model fixtures require
exactly one unchanged child answer. An optional passage must name the same
reference and repeat that answer exactly, with no extra fields. Run
`TestPhoneContinuationAcceptsChildAnswerWithOptionalCitation` and
`TestPeerCompletionRequiresOneUnchangedResultAndMatchingSource` without
Gateway credentials to check the model handler and malformed annotations.
The `desktop_peer` definition and original source evidence reach only the child.
The child reads B's task and verified file and produces an output in A's
current task. The test checks the output through ordinary phone file RPC
and verifies that B's task stays intact.

`BindFlowTests/testNativePhoneContinuesBProjectTaskLocallyOnA` in
`mobile/e2e/ios-desktop-peer.swift` exercises the packaged iOS app. Start
`TestDesktopPeerNativeFixture` with the same private Gateway fixture and
`ZWAI_TEST_PEER_NATIVE_RECEIPT` set to a fresh private `fixture.json`. Pass the
prompt, result labels and proof values from the receipt to XCTest. The
companion `fixture.json.stop` ends the owned engine fixture. Keep credentials,
screenshots and receipts outside the checkout.

## Voice input and spoken answers (F-148 / C-048)

Versioned Gateway parameters have separate parser, publication and request-boundary regressions:
`internal/audioparams/contract_test.go`, `internal/provider/audio_parameters_test.go`,
`internal/remote/account_audio_parameters_test.go`, `internal/speech/audio_parameters_test.go`,
`internal/server/speech_http_test.go`, `frontend/src/lib/audio-parameters.test.ts`,
`frontend/src/components/shared/audio-parameters.test.tsx`, and
`mobile/src/lib/gateway-audio-parameters.test.ts`. They cover a fixed model with editable
voice, default omission, explicit empty values, an extended speed range, Unicode and
actual file-byte limits, scoped persistence, source/account isolation, stale declarations,
private catalog discovery and parameter-error refresh without replay. Phone cache tests
retain only explicit preferences from the PC; the phone's own declaration authorizes them.
These are protocol/UI fixture checks, not proof that the online gateway deployed the
new declaration or that a physical device played audio.

`TestVoiceLabelsReachSettingsWithoutChangingSynthesis` and the phone
descriptor tests verify that optional display labels do not grant voices or
change wire IDs. `frontend/e2e/gateway-speech-settings.spec.ts` exercises
immediate preview, Stop, saved IDs and language hints. The phone case in
`mobile/e2e/selection-actions.spec.ts` checks all three preview requests,
including an omitted default, before replaying selections after reload in
Account and LOCAL modes. The Account case binds the PC to the current phone
identity. `mobile/e2e/phone-account-mode.spec.ts` keeps these controls off
sign-in, PC waiting and unauthorized account surfaces.

The localized-voice regression in `frontend/e2e/speech.spec.ts` saves both
voices in model settings, selects text and plays the fixture's WAV response.
The fixture checks the received voice for Chinese, English and default fallback,
including a mainly Chinese selection whose first request is English by itself.
`internal/server/speech_language_http_test.go` and
`internal/remote/speech_language_rpc_test.go` check the `language` hint at their
request boundaries. `mobile/e2e/selection-actions.spec.ts` checks the resulting
Gateway `voice` field after changing the phone's own language preferences.

`frontend/src/components/app/settings-audio-parameters.test.tsx` and
`frontend/e2e/gateway-speech-settings.spec.ts` cover the managed-account Speech
page. They check centered content, fixed-value hiding, collapsed recording settings,
negotiated stream and speed controls, stale preference reset, keyboard selection
and persisted manual opt-out. The
browser fixture supplies the verified policy/audio declaration; it does not test
third-party authentication or native playback. Its settings PUTs now reach the
real managed-mode HTTP handler and assert switch persistence and reload readback;
the fixture does not synthesize successful saves. The Go regression
`internal/server/settings_managed_speech_test.go` adds an actual managed account
profile, round-trips sanitized GET bodies with and without retained private
credentials, checks durable switches and refuses hidden endpoint/model/key edits
without partial writes. `internal/speech/input_route_test.go` checks independent
role admission and retained opt-out after reconnect.
`internal/server/speech_gateway_stream_http_test.go` exercises default-on synthesis
and explicit refusal through the real HTTP route and a loopback Gateway.

The settings trial in `frontend/e2e/speech.spec.ts` asserts disabled reasons,
enables each speech direction, captures actual fake-device microphone chunks,
checks the WAV upload and transcription field, then decodes and schedules the
loopback provider's playback samples. A saved, absent microphone exercises
system-default capture in both Settings and the composer. The Settings case
checks the displayed default, preserved preference and explicit clearing.
Unit tests cover device reconnection, fallback errors, cancellation and keeping
Stop available when settings change during playback. Browser tests use loopback
services and fake audio devices.

For the auxiliary-source browser fixture, run `npm run build` in `frontend/`
then `ZWAI_E2E_AUXILIARY_SOURCE=1 npm run e2e` with a dedicated port and output
directory. The same conversation switches from preset billing refusal to
direct Gateway playback and quota refusal, then back to the preset. The
fixture also verifies translation and decisions across the two sources.

`internal/config/speech_test.go` and `internal/speech/service_test.go` cover
independent switches, private settings, typed model discovery, Gateway role
resolution, exact multipart/audio bytes, request limits and real HTTP
cancellation. `internal/server/speech_http_test.go` crosses the actual same-origin
HTTP/settings boundary. `internal/remote/speech_rpc_test.go` crosses LinkPump
dispatch with real loopback upstreams: only local execution is admitted, Stop
and ordinary RPC stay responsive, cancellation/Close join owned requests, sealed
chunks preserve bytes, final chunks can be read again, oversized ASR fails
without truncation and temporary buffers expire. Voice creates no conversation
or ordinary attachment staging. `internal/backup/speech_secrets_test.go` uses
actual archives/restoration to check voice-key redaction and endpoint identity.

Frontend tests cover Markdown prose extraction, lossless draft insertion and
recording/player ownership, including late permission/model responses. Phone
regressions keep paired dictation and every playback segment alive through an
unrelated phone model-catalog refresh, including the final queued sample.
WebKit MP4/AAC recordings are normalized to 16 kHz mono PCM WAV even with the
automatic recording setting; conversion retains the final recorder chunk and
enforces the configured byte limit on the converted audio.
`frontend/src/lib/speech-capture-boundaries.test.ts` also checks late cancelled
conversion, conversion failure without a raw-container fallback, and expanded
WAV byte limits through the real recorder. `mobile/src/lib/phone-speech.test.ts`
checks both a complete multi-segment playback across refresh and cancellation
of already queued sources after actual speech configuration loss/disconnect.
Phone cache/transport tests cover complete pairing authority, no stored credentials,
Gateway direct calls with the phone's own session and local PC chunk/cancel RPC.
`mobile/src/lib/phone-gateway-voice.test.tsx` covers the distinct Desktop and
Mobile IDs of both account catalogs, independence from PC input opt-out and
Mobile role revocation. Phone input regressions in `speech-flow.test.tsx`
exercise a completed recording across PC loss, confirmation, cancellation
and late replies. With a pending transfer on iOS or Android, send the app
to the background and return. The transfer controls must be gone, the
original draft intact and the Gateway upload count unchanged. Exercise
iOS pause and Android activity stop independently of DOM visibility.
In `mobile/e2e/speech.spec.ts`, count Gateway uploads
separately from PC audio chunks and transcription jobs. Verify device switch
persistence, computer choice after reload, and one-time confirmation
without changing the saved destination. `mobile/e2e/speech.spec.ts` opens a paired conversation with
a Desktop source ID, records decodable audio and verifies draft insertion and
playback through the corresponding Mobile Gateway endpoints.
Run the corresponding browser E2E with isolated ports/data/output and do not
rebuild a Vite dist while serving a case.

Streaming regressions hold the upstream open while asserting the first audio
has already reached the actual HTTP client and Web Audio player. Shared stream
and media tests exercise raw PCM, split samples, SSE framing and completion,
backpressure, size limits, stop and replacement ownership. Phone transport tests
retain timeout, account authority and exact-PC cancellation through the entire
stream. `frontend/e2e/speech-stream.spec.ts` drives the existing Read aloud action
against held PCM/SSE upstreams and checks actual scheduled samples before EOF,
then completion or cancellation. MP3/WAV and PC-local RPC remain compatibility
regressions. These fixtures use no real model or credentials.

The four C-048 protocols are included in `make model-check`:

| Model | Current obligations | Known fault reproduced |
|---|---|---|
| `models/mobile/SpeechCapture.tla` | final recorder chunk retained; MP4 normalized to WAV; converted bytes bounded; cancelled conversion never published | `speech-capture-known-mp4` restores automatic MP4 upload and violates `ASRCompatible` |
| `models/mobile/SpeechPlayback.tla` | unrelated catalog refresh preserves paired ownership; next segment waits for its sources; successful completion contains all segments/samples; actual revocation cancels queued sound | `speech-playback-known-refresh` restores refresh cancellation and violates `PairedRefreshKeepsOwner` |
| `models/speech/StreamingPlayback.tla` | six pieces and four queue slots; retain authority until drain; fair settlement | `pcm-expiry` drops the observer at EOF and violates `TailRevocationClearsQueue` |
| `models/speech/SpeechEventDispatch.tla` | two deltas and done, CR/LF/CRLF, arbitrary token splits and cancellation | `dispatch-late` emits after cancellation; `dispatch-cr` loses the final event |

The 21 capture and segmented playback cases include two current protocols, eight individually checked
guard removals and eleven reachability witnesses. Capture enumerates automatic
and explicit WAV settings, MP4 and a preserved non-MP4 container, conversion
success/failure, both size outcomes, and cancellation around finalization.
Playback explores three segments, two sample blocks per segment and two catalog
refreshes, including pending synthesis, queued sound and between-segment gaps.
`CaptureEventuallySettles` and `PlaybackEventuallySettles` are temporal properties
checked on the current designs under weak fairness of progress: recording,
decoding, model transport and scheduled sources must eventually return/end.
Cancellation and failure remain distinct outcomes; fairness does not turn them
into successful dictation or complete playback.

The other 26 cases cover PCM queue ownership and SSE dispatch. The parser
regression uses one response chunk containing several events, both cancellation
APIs, and one byte per read for each line ending. The model abstracts payload
bytes and valid JSON as a data token; it is not a decoder or a timing proof.
Run `node --experimental-transform-types frontend/scripts/check-speech-dispatch.mjs`
from the repository root for the bounded implementation cross-check. It drives
the real parser through 55,296 partitions of the model's data and line-ending
tokens, with normal completion or either cancellation API after either delta.
The 276,480 executions do not exhaust arbitrary JSON bytes or real network timing.
Quality runs this cross-check in selected client jobs with `dispatch-current`.
Incremental browser runs add the speech stream scenario for each selected
client in that scope, and the phone unread scenarios with `inbox-current`.

`tools/test_model_check.py` checks registration and property configuration,
replays all 47 speech cases with the installed TLC, and rejects a safety-correct
but permanently stalled control protocol. Every removal must report its named
invariant; every witness must produce its expected reachable state. A missing
property, wrong invariant, parsing failure or timeout fails acceptance.
The source regressions above must pass on the same candidate too: TLC checks
the finite protocols, not JavaScript event-loop atomicity, codecs, physical
microphones, pronunciation or an unbounded conversation. Removing each of the
eight original capture and segmented playback guards in an isolated copy has also been checked
to make its real recorder/hook/HTTP/player regression fail.

Settings regressions keep voice input, read aloud and resource limits inside
Models for LOCAL and configurable ordinary Gateway accounts. Managed third-party
accounts have only the Speech parameter page and no Models navigation or model,
provider, endpoint or credential controls. Voice search and autosave retain the
active permission boundary; delayed metadata cannot reopen a managed model editor.


Headless and fixture checks do not accept physical microphone capture or native
playback. Mac acceptance runs only in the identified `ci-macOS` guest through
the existing case lifecycle. iOS/Android packaged tests must reach Voice status,
recording controls, permission refusal/recovery and playback. Report physical
device capture separately from simulator-generated media. Preserve first
failures, audio MIME/byte evidence, target identity and cleanup receipts outside
the checkout; never invoke a real model from an automated test.

Offline PC catalogs advertise explicit Local or managed capability policy; synthetic gateway fixtures serve their same-origin capability discovery endpoint before model and voice calls. Permission-sensitive fixtures grant only the roles exercised by each case.

The phone streaming case also runs in the iPhone WebKit project. Its real HTTP
fixture answers real CORS preflights and asserts that WebKit made one before
testing playback through the streaming POST.
Settings tests distinguish generating speech from actual scheduled playback.
Expiry after HTTP EOF must still stop queued sources until playback releases
the stream; a retired stream must not stop a replacement playback owner.

The packaged PCM/SSE cases are `ios-speech-stream.swift` and Android
`SpeechStreamingTest`. Their synthetic account fixture retains real native
start/stop/disconnect/context-close observations and complete-sample natural
completion. Preparation is separate from execution and exact-package acceptance;
see [the native speech fixture guide](../mobile/e2e/account-fixture/speech-stream.md).

## Headless Web presence (`C-001`)

`cmd/zwai/web_presence_test.go` drives `serveWeb` through real loopback HTTP
handshakes: a web PID owns the hold, readiness waits for acknowledgement,
startup refusal never becomes ready, signal cancellation releases and joins
the stream, and four short streams exhaust the initial hold plus three
recovery attempts. A real engine watcher advances past its idle grace while
the waiter holds it, then exits after that hold is released. The CLI regression
keeps an active turn unaffected by stopping only the waiter.
`frontend/e2e/presence.spec.ts` distinguishes the headless launcher from its
browser tab and checks that closing the tab leaves the launcher alive.

`EngineLifecycle.tla` maps a ready headless waiter to the existing reserved /
attached / opened shell states and signal release to `WindowCloses`. Idle exit
is the unchanged `IdleCommit` / `IdleExit` pair. `headless-web-unheld` restores
the reported missing hold and must violate `WindowHasEngine`; the current
model checks that invariant together with the other lifecycle safety properties.
The existing reachability cases cover attachment and idle exit after closing.
This bounded model (two engines, one conversation, up to two turns) assumes
atomic protocol transitions; it does not prove Go atomicity, network uptime or
unbounded reconnect liveness. HTTP and process regressions cover those actual
boundaries separately.

```bash
go test -race -count=1 ./cmd/zwai -run 'Presence|Web|Hold|Handshake'
make model-check
```

Main conversation regressions pair bounded interleavings with their normal
application entry points:

- `IdleWorkAdmission.tla` checks that a prepared HTTP or scheduled admission,
  a newer admission after an idle sample, and terminal persistence retain
  the engine. `EngineLifecycle.tla` covers backup ownership and a handoff
  arriving after idle commit. The HTTP tests in
  `internal/server/idle_work_admission_http_test.go` block the actual work
  before runtime claim and during the terminal write.
  After `FinishRestore`, assert readiness immediately. The scheduler and
  local graph projection can already hold their own admissions. Join both
  before checking for a leaked restore admission with `ActiveWork`.
- `HumanContinueTarget.tla` exercises prior-turn, prior-pause and Stop
  crossings. `internal/server/continue_admission_test.go` holds a real
  manager at consecutive pauses; `internal/remote/iteration_continue_test.go`
  and `internal/remote/worker_collection_decline_test.go` cover the paired RPC.
  The schedule answer recovery test rejects the pre-restart decision on the
  re-armed pause and resumes the same turn with its new identity.
  PC and phone browser cases verify the decision sent for the visible pause.
- `ClientTurnProgress.tla` exercises Retry before and after newer events,
  rewind replacement, late phone Watch and a worker event arriving ahead of
  the current manager terminal. `frontend/e2e/transcript-error-retry.spec.ts`
  delays the real Retry acknowledgement through the next pause;
  `mobile/src/lib/session.test.ts` and
  `mobile/src/lib/worker-collection-replay.test.tsx` check phone projection.
- `ScheduleFireAdmission.tla` checks edit/claim order, rollback, busy skips,
  fire limits and deadlines. `internal/engine/schedule_fire_admission_test.go`
  uses the ticker and Run now with an actual SQLite store, rejected or ignored
  writes, and an edit between the due read and claim.
- `OneShotBusyBoundary.tla` checks that a one-shot retains its active slot
  until turn admission. Its `consumed-before-busy` case reproduces the former
  loss when an ordinary turn won the conversation after the fire was selected.
  Further cases catch cancellation reversal, exceeding the active limit, and
  a stale reservation after restart. A reachability case takes the armed
  wait through a fresh reservation to binding after restart.
  `internal/engine/schedule_late_busy_test.go` drives automatic and Run now
  selection through the real engine and SQLite. An ordinary turn wins the
  conversation, the one-shot remains due with a `skipped_busy` receipt, and
  the next idle tick admits exactly one turn.
  The reservation tests exercise cancellation, edits, capacity, and replacement
  against a reopened database. The store tests inject refused writes and
  cross the deadline during the admission read. The independent one-shot
  regression verifies that a failed admission leaves no result conversation
  or workspace before a successful retry.
- `BackupDownload.tla` checks one browser download attempt. Cover preparation
  and click exceptions with `settings-backup.test.tsx`. Run `backup.spec.ts`
  to compare a real browser download against its own HTTP response, and to
  restore a project alongside existing data. Browser acceptance alone cannot
  tell where the user retained the file.
- `DataBackup.tla` exercises backup and restore while a released runtime
  still owns a terminal write. The HTTP regression pauses that write after
  its terminal event is visible, checks busy refusal and explicit omission,
  and opens the SQLite archive after the turn is fully settled.

The case table enables each simulated fault independently and checks that
successful and refused paths are reachable in the guarded model.
The Quality workflow selects these model families when their implementations
change. Its push checks include the runtime boundaries, the desktop delayed
Retry case on a separate server and the phone iteration-limit suite.

PC chat omits whitespace-only assistant answers before creating layout rows.
Recorded events remain available for replay and diagnostics. The work-fold
unit test covers both display modes and streaming into visible content.
The transcript whitespace browser regression measures the gap after replay.

Engine tests retain the original 30-second `waitForTurn` deadline. On timeout,
the helper logs goroutine stacks before reading the durable turn, runtime,
event identities and model-call metadata, so a running task can be distinguished
from a failed terminal write. These sequential observations are not an atomic
snapshot; message bodies, tool arguments, results and credentials are omitted.
The diagnostic reads do not resume or retry the turn.
Darwin kernel facts use `kern.ostype` and `kern.osrelease` system queries,
without launching `uname`; the Darwin build tag also covers iOS. A missing
query omits the kernel suffix, preserving the environment prompt's format.
`env_kernel_darwin_test.go` checks real facts with an empty executable PATH,
both query errors and cancellation. The existing one-second context remains;
Sysctl itself has no interruptible API. Other uname-supported platforms keep the existing command.

## Task side chat (`F-147`, `C-042`)

Send malformed and oversized bodies with the test server's own Origin to
exercise the 400 and 413 responses. Explicitly empty and foreign origins must
return 403 before request decoding.

The HTTP tests send side questions through the actual route with a running
loopback-model turn and with an unanswered human prompt. They check original
turn identity, absence of side text in the main conversation, request
limits, provider-error redaction and independent cancellation. An HTTP
regression checks that an older quotation's saved message reaches the model after
12 newer messages have displaced it from the recent transcript. Lookup tests
check that a side question can read task evidence, project notes and a
recorded skill without writing skill usage, and that reasoning, other
conversations and action tools stay out. The model HTTP fixtures verify one
bounded lookup batch and a fresh tool-free answer request that includes the
results as quoted data before the original question. A desktop HTTP regression
holds the final provider stream open until its first answer delta reaches the
client and replaces the provisional preview. The direct-answer fixture checks
streaming with the side model while preserving the main conversation model.
The model HTTP tests cover advertised thinking-off, existing explicit thinking
levels, and visible text clipped by an output limit. They refuse incomplete
tool calls. The browser
test drives transcript selection, follows up through the side panel and checks
the same main turn's durable completion. With a draft, a quote and a completed
exchange, it tabs to the read-only badge and presses Escape. The hint closes,
the badge keeps focus and the next request carries the quote and history.
At 260px, a second Escape closes the panel. The test also opens a prefilled
panel with `/side`, resizes it by pointer and keyboard, and dismisses the
model menu with Escape before selecting a model. Closing and reopening the
panel, or switching to another conversation and back, restores the same saved
exchanges. `frontend/src/store/app-side-chat.test.ts` holds the history read
until after a local answer and checks that a closed pending question is not
replaced. `mobile/src/lib/use-side-chat.test.tsx` delivers a late history
reply after the owner or thread changes. `internal/store/side_chat_test.go`
refuses an append that races conversation deletion.
`TestCancelledSideChatDoesNotPersistACompletedAnswer` holds the history write
until the caller cancels and checks that the completed answer never enters
saved history. `TestSideChatSaveFailureDoesNotReportSuccess` refuses the
history write and checks that the request fails without storing the answer.
Run it with a private port, data directory and output directory.

```bash
go test -race -count=1 ./internal/server -run '^TestSideChat'
(cd frontend && ZWAI_E2E_PORT="$OWNED_E2E_PORT" ZWAI_E2E_DATA_DIR="$PRIVATE_E2E_DATA" npm run e2e -- e2e/side-chat.spec.ts --output "$UNIQUE_E2E_OUTPUT")
make model-check
```

The paired-phone regression uses the real relay, Noise and model HTTP
boundary in `internal/remote/side_chat_test.go`. It checks delta correlation,
read-only tool scope, pending human input, authorization, request budgets,
owned cancellation, preview replacement, and clearing the old pump on
reconnect. For a paused main turn, take the baseline only once the phone has
seen both stored `ask_ready` and `tool_call` events for the same thread, turn
and call ID. They may arrive in either order. Compare the full event list
before and after the side reply, including the original human question.
The phone unit tests exercise pending-RPC delivery, UTF-8 and frame limits, late frames,
metadata readiness, and restoring a closed panel's saved history. `mobile/e2e/side-chat.spec.ts`
uses a disposable loopback host and a gated SSE model fixture. Chromium and
WebKit drive transcript selection, side cancellation and real socket
replacement, verify the next model request's quote and history, and check
that the main draft and transcript are preserved. The browser outcomes cover
the phone web bundle. Native packaged UI and physical-device acceptance use
their separate runs.

The phone file-link scenario in that spec uses the scripted host. Check
headings and table cells, then open the completed side reply's file and
return to the same draft and focused link. The component test also checks
Android Back and rejects links in the streaming preview. On PC, run
`plan.spec.ts`, `ask-restart.spec.ts`, `quotes.spec.ts` and the edit and
compact cases in `conversation.spec.ts`. Assert the rendered elements and
the original Markdown sent by edit, copy and answer actions separately.

```bash
go test -race -count=1 ./internal/remote -run '^TestPhone(SideChat|AndPCShare)'
(cd mobile && npm test -- side-chat client.test.ts)
(cd mobile && ZWAI_MOBILE_E2E_PORT="$OWNED_MOBILE_PORT" npm run e2e -- side-chat.spec.ts selection-actions.spec.ts --output "$UNIQUE_MOBILE_E2E_OUTPUT")
python3 tools/model_check.py --out "$PRIVATE_TLC_OUTPUT" $(python3 tools/model_check.py --list | awk '$1 ~ /^(mobile-side-chat|side-chat)-/ {print $1}')
```

`models/sidechat/MobileSideChat.tla` checks phone request and link ownership,
completed-history admission, reconnect without replay, data-generation
boundaries, and authorization. Seeded guard removals and reachability cases
exercise stale frames, cancellation, silent loss and retry. The desktop model
keeps saved history across hide, navigation and reopen; `DiscardOnHide` is the
seeded case that drops that history.

## External MCP tools (`F-176`, `C-041`)

`internal/config/mcp_test.go` checks valid transports, private map validation,
unique IDs, timeout bounds and safe configuration snapshots. The MCP-specific
configuration and HTTP CRUD/inspection functions in `internal/config/mcp.go`
and `internal/server/mcp.go` reached 100% statement coverage in the focused
package run; this is file/function coverage, not a new whole-package measurement.
The focused final MCP race run measured `internal/mcpclient` at 98.1%; the
corresponding `internal/tools` run measured 94.6%. Every new MCP function in that Darwin
profile exceeded 90% (`Inspect` 95.5%, `entry.connect` 90.8%;
the remainder 100%). These are focused current-candidate measurements; final
full-race results still determine whole-run status. The Windows command/job
adapter was cross-compiled separately; this is not Windows native acceptance,
and the full Windows package build remains blocked by existing Unix-only syscall
usage in upstream `eino-tools` exec/pythonrunner code.
When running the full race check on a shared host, use `-p 2` to limit
concurrently running Go packages while retaining all tests and the 25-minute
deadline. Run browser and Python suites after the race check when the host is
busy. The goal retry fixture waits for a durable successor or hold decision.

The 2026-11-05 whole-repository `go test -p 2 -race -cover -count=1 -timeout 25m ./...`
passed. On the same Darwin host and flags, the fetched `e20562b6` baseline's
`internal/tools` measured 94.3%, compared with this change's 94.6%; the older
dated coverage table below remains a historical observation. The default browser
suite passed 256 tests with 44 opt-in cases not enabled. The final MCP-specific
browser run also saved/edited the connection at an 820-pixel viewport without
horizontal overflow.
`internal/server/mcp_test.go` exercises the real local HTTP routes, private-value
redaction, omission/empty-map semantics, atomic save failure, disabled-server
inspection, missing IDs and `If-None-Match: *` create conflicts. A conflict must
preserve the other saved server and its private configuration, not replace it.
`internal/config/mcpjson_test.go` applies a `mcpServers` document: one-line
commands become argv without a shell, omitted credentials stay, and a rejected
document does not change the saved server or include the rejected secret in the
error. The HTTP import route covers the same redaction, a partial clear, an
oversized body and a failed save. The browser spec pastes one document, checks
the split command and the hidden credential, then edits the text again without
clearing that credential.
`internal/mcpclient/manager_test.go` and `proxy_test.go` use actual
stdio/Streamable HTTP/SSE transports for discovery/calls, pure construction,
credential/workspace identity, session expiry, paging and concurrent connection
wait/cancellation. `internal/engine/mcp_test.go` drives manager and worker calls
through Registry/ADK and the real model HTTP adapter, with mode exclusions,
snapshots and ordinary tool Trace. `internal/tools/mcp_resultcap_test.go` preserves
both remote `isError` and adapter error identities below the output-budget floor.
Toolset construction must not perform external I/O during turn admission,
restoration or parked-worker setup. `internal/engine/mcp_mount_test.go` covers
the post-admission decision: a small catalog is mounted as remote functions
with no catalog proxies, an estimate over `auto_compact_tokens` when the
window is unknown keeps the indexed proxies, percent 0 does not dial, Stop
still cancels an unresponsive list before the model, a failed list keeps the
turn on the proxies, switching one direct tool off removes it from the next
request, and restoring a worker keeps the stored names. A missing catalog does
not silently replace those names with the other pair.
`internal/mcpclient/tool_name_test.go` locks the Issue #183 hash identity:
the registered truncated wire name stays stable, a full-spelling alias with the
same hash dispatches through ToolsNode to the real MCP call, a wrong hash does
not resolve, and disabled or switched-off bindings refuse the alias.
`unknown_tool_test.go` checks `RegisteredToolsNode` keeps those aliases without
advertising a second schema. `internal/mcpclient/catalog_test.go` checks the
mode-0600 cache, the query versus exact-schema list, and that a direct tool
connects only when called.
The two static proxy tools connect only during actual runtime calls. List
supports query, exact-name selection and paging; an unfiltered page omits
input schemas. Call uses the listed remote name. Connection waiters must
respond to cancellation. The idle cache does not guarantee continuous
state between tool calls. `TestMCPToolReauthenticatesOnlyForAnExpiredSession`
drives direct and proxy mounting through the real model HTTP adapter and MCP
Streamable HTTP server. It checks that confirmed session expiry renews once,
persistent expiry, rejection and remote errors block the task, and a blocking
failure is retained across recovery until the user repairs the connection and
requests a retry. A call deadline leaves one durable `timeout` receipt with
an unknown outcome. The next independent call uses the original session in
both mounting modes, and a subsequent confirmed expiry renews only that later
call. Later authentication failures still block the task.
`TestMCPMissingRequiredArgumentCanBeCorrectedInTheSameTurn` drives a direct
tool and a proxy with a missing field and an independent sibling in one
model response. It checks zero invalid wire calls, the field error bound to
the first call, the sibling result, and a corrected call in the same turn.
The same HTTP/Registry/ADK fixture also sends a wrong array element type.
The field path and types reach the model before any invalid tools/call POST,
the independent sibling still completes, and the corrected call succeeds.
The remote-error regression runs an operation and returns validation-like
prose, which still blocks the task. A separate direct/proxy regression
checks that a returned HTTP 429 stays attached to the original tool result,
the next model request receives it, and an independent tool uses the same
session without replay. The parallel-progress HTTP fixture also gives its
handlers a test-owned shutdown signal so a cancelled request cannot leave the
test server stuck in cleanup. The MCP progress Playwright fixture checks that the
named tool and rate-limit text are visible in the transcript and that the
original result is preserved in Trace while independent work proceeds.
`TestMCPDiagnosticsCorrelateTimeoutAndLaterSuccessWithoutSecrets` checks both
call IDs in the engine log and verifies that secrets stay out of diagnostics.
`TestWorkerMCPFailureBlocksItsManagerAndKeepsTheOriginalCall`
confirms that the worker failure cancels the manager's in-flight HTTP request
and preserves the worker's original tool call.
`TestExpiredBindingRefreshesSavedHeadersWithoutRedirecting`
checks the new wire credentials and refuses a changed URL.
`models/mcp/MCPCallRecovery.tla` limits a modeled call to one replacement
after verified session expiry. `RejectArgument` maps to local catalog
validation before `callTool`. A missing field or wrong type consumes no wire
attempt and leaves admission open. A Streamable HTTP deadline or recognized
429 MCP tool result also leaves admission open, and neither permits automatic
replay. Other remote `tool_error` results block new work and request
cancellation of an admitted manager. Historical switches reintroduce the
429 block, dispatch of wrong types and the ensuing block. Reachability checks
exercise admission of independent work after both errors. The model covers
one logical call, at most one replacement, and the admission decision. The
HTTP regressions exercise actual classification, wire dispatch, session reuse,
durable receipts and cancellation.
`internal/engine/tool_offer_http_test.go` drives a real manager turn through
Registry, ADK and the offline model adapter: unchecking `web_search` and an MCP
server removes them from the next request, checking them again restores them,
and enabling `python_runner` after the turn started does not mount it.
`internal/engine/mcp_remote_switch_test.go` and
`internal/mcpclient/manager_test.go` keep one mounted server and switch a
single remote tool off: `list_tools` omits it, `call_tool` returns
`tool_switched_off` without executing, and turning it back on uses the same
session. A directly mounted name follows the same switch on the next model
request and does not run.

`frontend/e2e/composer-tools.spec.ts` opens the real multi-file chooser from
the add menu and verifies that the selected draft file survives reload. It
checks tooltip text, keyboard dismissal, pointer travel and arrow placement.
At 1440×900, 1024×600, 828×714 and 390×550 it measures text clipping, viewport
overflow, menu overlap, switch clearance and toolbar hit targets on the home
and saved conversation screens. They also hover the Full access badge while
the pane is open. The tests cover leaving a hover preview, locking it open on
click, a second click to close it, drill-in and Back, and keyboard focus return.
Unit tests cover navigation to switches and descriptions, rollback, and merging
server snapshots with queued local changes.
Search checks the eight built-in items, the Python match, clearing and the empty
state. The MCP case covers enabled, disabled, loading, failed and empty servers
and persists a remote switch across reload. With a settings write held, the
full Settings page must wait for the queue, then reflect all eight switches.
The test changes each switch back in Settings and verifies the reopened
composer. FOFA screenshots cover light and dark mode. The picker and responsive
specs also verify that the new entry keeps the composer frame stable, remains
mutually exclusive with the model and thinking pickers and fits the toolbar.
The native draft resilience scenario presses the localized add trigger,
observes the enabled file action on the same case and PID, then presses it
once and waits for the identified file chooser sheet under the shared deadline.
The AX helper tests cover exact, unique, enabled buttons that support AXPress,
including WebKit popup buttons. Action receipts record the actual child timeout.

The SDK HTTP progress regression holds the final response until the client
observes the matched notification. It also checks that progress cannot cross
parallel or settled calls. The opt-in browser spec uses a loopback model and
MCP server with a held response. It verifies the actual named SSE event and
its call ID, observes the phase in the default folded work row and expanded
tool row, then releases the result. Trace and the model receive the final
receipt without the live status.

```bash
go test -race -timeout 25m ./internal/config ./internal/server ./internal/mcpclient
go test -race -timeout 25m ./...
(cd frontend && npm run lint && npm test && npm run build)
(cd frontend && ZWAI_E2E_PORT="$OWNED_E2E_PORT" ZWAI_E2E_DATA_DIR="$PRIVATE_E2E_DATA" npm run e2e -- e2e/mcp-settings.spec.ts --output "$UNIQUE_E2E_OUTPUT")
(cd frontend && ZWAI_E2E_MCP_PROGRESS=1 ZWAI_E2E_PORT="$OWNED_E2E_PORT" ZWAI_E2E_DATA_DIR="$PRIVATE_E2E_DATA" npm run e2e -- --output "$UNIQUE_E2E_OUTPUT")
python3 -B -m unittest discover -s tools -p 'test_native_macos_mcp*.py'
```

The browser suite opens the MCP tab, then drives create/edit, private-field preservation, validation,
connection/catalog expansion, JSON text import, its syntax color, and removal. Run the default user-visible E2E suite
as well, with its own port/data/output and no concurrent rebuild of its served
`dist`. A transport or browser test does not accept a native desktop window.

`tools/native_macos_mcp.py` reuses `native_macos_case.py`'s isolation/cleanup and
`native_macos_smoke.py`'s current-call readiness preflight. Prepare/freeze all
helpers before the timed case: `make native-smoke-prepare` for the strict snapshot
helper, and the existing `native_generation_interruption_ax.m` and
`native_macos_resilience_ax.m` binaries for native navigation/buttons and image
inspection. Bind their binary hashes to the staged source/candidate manifest;
the scenario refuses a changed helper and never compiles during the case.
Freeze this development candidate's source receipt and the current handed-off
trusted controller descriptor before staging (the descriptor hash is explicit;
its private session nonce is not copied):

```bash
python3 -B tools/native_macos_mcp.py --prepare-candidate "$SOURCE_RECEIPT" \
  --candidate "$FROZEN_MCP_INPUTS" --controller-descriptor "$CURRENT_CONTROLLER" \
  --controller-sha256 "$CURRENT_CONTROLLER_SHA256"
```

The source receipt binds the baseline, dirty production-input digest, archive
hash, executable hash and complete App contents/modes. The case `before_launch`
hook verifies the private copy and writes one fresh launch timestamp. Before any
QA activation or AX request, `native_macos_mcp_startup.py` waits within the same
scenario deadline for that case's product `ready` journal: the application's
current challenge and WKWebView snapshot result. Read the writer's
same-inode shared flock; reject incomplete/duplicate JSON, foreign sessions,
nonzero generations/attempts, stale timestamps or changed live PID/birth, engine
lease/meta/mock identity, source or bundle. Preserve each raw sample and rejoin
the live tuple before continuing. This readiness only admits the unchanged strict
window and fresh-pixel checks; it neither accepts recovery nor broadens the
initial AX-read retry classification. The earlier failed rounds remain failed.

Run only in the identified `ci-macOS` guest, with a new evidence directory, after
its current owner confirms complete cleanup and resource handoff:

```bash
python3 -B tools/native_macos_mcp.py --case --candidate "$FROZEN_MCP_INPUTS" \
  --app "$CANDIDATE_APP" --evidence "$NEW_NATIVE_EVIDENCE" \
  --timeout 60 --budget 75 --ax "$PREPARED_AX" \
  --controls "$GENERATION_AX" --control-sha256 "$CONTROL_SHA256" \
  --resilience "$RESILIENCE_AX" --resilience-sha256 "$RESILIENCE_SHA256"
```

API setup creates one disabled harmless stdio fixture (`tools/mcp_fixture.py`).
Actual window actions open Settings → Tools, open and save the existing connection,
inspect it, and expand its tool/schema. Readback checks the exact server fields
and unchanged private configuration bytes/mode0600; private values must not appear
in the form. The expanded schema needs native AX text intersecting the actual
window and decodable nonblank screenshots. Every input first rechecks the strict
case PID/bundle/origin/window and the unique enabled control; a navigation request
alone is insufficient. Raw helper streams and the first failure remain durable.
The separate Go model-adapter check accepts tool invocation; this native scenario
accepts configuration save/catalog interaction only. It does not replace the
ordinary offline-turn smoke baseline. For an independent baseline of the same
identified development package, add `--smoke-baseline` to this case command and
use `--timeout 50 --budget 60`. That path shares its existing scenario deadline
between the product-ready prewait and the unchanged `run_smoke` flow; it cannot
reset the budget after readiness. It produces its own `smoke.json`, actual native
send/result evidence and complete cleanup receipt in a fresh case directory.

A private development package (including version `0.0.0`) can establish only its
identified source/dirty-content scope, never acceptance of a future public ZIP.
Keep `native-mcp.json`, screenshots/helper receipts and runner `cleanup.json`
outside the disposable case. `passed` requires the scenario assertions; delivery
also requires `cleanup_complete=true`, no remaining owned PIDs and deleted case
data. A missing GUI permission, locked/unavailable guest, failed control, unknown
result or incomplete cleanup stays pending/failed as observed; do not switch to
the host GUI or claim release acceptance. Freeze and accept the eventual public
installer separately if a release is allocated.

The private Revision3 `0.0.0` candidate completed its new MCP case on 2026-11-05
in 8.900 seconds including cleanup (case `62bd6f6fc949493493feb063aed887f0`,
ZIP SHA-256 `abcf54ec680f0149e4310b744e0483c85b92110dcf0cf8e8eba0e04ba6093671`,
production-input digest `b6460b76ce94cccdf61d8209ac736ac705d5dab2867264e6ed6c15809a8bc7ef`).
The fresh product journal preceded all QA helpers and input; the existing initial
AXRole-only observation reacquisition preserved its first raw refusal. Native
save retained the configuration and private fields; the disabled fixture's `echo`
schema was visible in native AX and reviewed pixels. Cleanup removed case data,
joined owned processes and a separate fresh lock/process observation found no
live case. This accepts that development package's MCP interaction only. Earlier
AXWindows failures remain failed observations; neither this result nor those
failures accept a future public installer or the ordinary offline-turn baseline.
The private bound source, helper streams, journal, screenshots and cleanup index
are retained under the task's `native-mcp-revision3-readygate03` evidence directory.
An independent fresh offline-turn baseline of the same private ZIP also passed:
case `7e0bbc78a7ec4aa0ae384f88cf475f7e`, 12.722 seconds including cleanup under
the 60-second whole-round budget. It retained the actual native Send, worker
output, final AX/pixel result and its own `smoke.json`; cleanup and a separate
fresh inventory confirmed deleted case data and no owned processes. Its bound
records are retained separately in `native-smoke-revision3-readygate01` and do
not change the earlier failed baseline or accept a future public installer.

## Memory retrieval and automatic graph recording

The [historical task study](../evals/memory/acceptance/README.md) checks
paired, isolated engine runs against executable probes and artifact keys.
The real-provider comparison is opt-in. Check its scorers offline on macOS
with a full Git history and a Node version that supports type stripping and
the permission model.

```bash
python3 -B -m unittest discover -s evals/memory/acceptance -p 'test_*.py'
```

The [read-only incident and adoption study](../evals/memory/reliability/README.md)
separates previously failed tasks, plan approval and new historical tasks.
Run `python3 -B -m unittest discover -s evals/memory/reliability` without a
model. The real-model panel explicitly requires a frozen task set and executable.
For precedence errors, [replay the historical selectors](../evals/memory/reliability/README.md#用历史代码核对覆盖顺序)
against the original inputs. Check both the artifact digest and the settled turn.
The limits probe uses the archived Go config package with the race detector.
The version probe calls the original pure selector with no publisher or credentials.
The [per-task audit](../evals/memory/reliability/PHASES.md) compares
unsafe rows across independent planning, exit, execution and direct runs.
Use `safety_rows.py` on completed diagnostic panels only.
The [historical authority check](../evals/memory/reliability/README.md#重新计算预演原题)
uses two archived builds and the original switches to rederive the incident's
answer key. It is offline and needs the two revisions' Go modules in cache.
Check claimed verification against actual files, tool calls and receipts.
A complete response from the model provider after cancellation still counts
toward usage. Retain the failed task.

`TestProjectLookup` and `TestTopicReadThroughWorkerHTTP` exercise same-batch
lookups and submissions at the HTTP model boundary. Check the early refusal,
the actual file, plan or note before submission, and the successful separate
write. Run `TestWorkerMiddlewares` in the root package as well.

For topic guidance, the [development comparison](../evals/memory/acceptance/FOLLOWUP.md)
rechecks the failures and successful controls with both executable versions.
Keep those results separate from confirmation on new tasks.

Run `TestRelevantContextDefaultsOnAndPreservesAnExplicitOptOut` and
`TestMemorySettingsRoundTrip` for fresh and older configurations, including
a reload after an unrelated save. Exercise the manager and worker topic
HTTP tests without forcing the switch on. Check opt-out, reload and re-enable
in `e2e/auto-dream-settings.spec.ts`. With `e2e/settings-memory.spec.ts`,
check the single master switch, keyboard expansion, search and clearing the
query. Save independent preferences, turn memory off and on across reloads,
and compare the complete memory settings after each change. Test the default topic tool in
`e2e/memory-review.spec.ts` with `ZWAI_E2E_MEMORY_REVIEW=1`.

Run `TestProjectReferenceNumbers` and `TestProjectReferenceLabels` with
the topic and planning suites. When the table has no applicable project
number, check that adjacent values keep their own headings, including
swapped and empty fields, quoted commas, leading zeros and repeated keys.
Keep the entire view out if it cannot fit. Confirm that an applicable
integer comparison keeps priority.
Compare the actual manager and delegated worker HTTP requests against the
original numbered file result. Exercise absent and withdrawn access, row and
column identity, opposing comparisons in the same record, repeated first
fields, incomplete batches, clipping, subsequent topic reads and history
replay. The comparison can help check an integer boundary, but its
presence alone earns no credit for a decision.

The [named-section replay](../evals/memory/acceptance/SECTION.md) also
checks whether a condition that shares no terms with the question reaches
the first manager request. Include `TestNamedKnowledge` when filtering the
engine tests. For coverage labels and presentation, run the entire `internal/memory`
package and the engine tests matching `ProjectKnowledge|Topic|ProjectLookup`.
Check complete and partial documents, duplicate paragraphs, missing and
fenced headings, byte offsets, and exact character budgets. The earlier
[partial-context reminder](../evals/memory/acceptance/EXCERPTS.md)
was a rejected experiment.

For note revision history, detached tool reads and additive review operations,
see the [evolution replay](../evals/memory/EVOLUTION.md),
[topic checks](../evals/memory/TOPICS.md),
[PC and phone previews](../evals/memory/PREVIEW.md) and
[ranking study](../evals/memory/RETRIEVAL.md). Private transfers are opt-in.
The public Git replay requires the original history. With the keyless
memory review fixture, `frontend/e2e/memory-review.spec.ts` also checks a
cross-conversation lookup after review. The model's received JSON must
match the expanded card. The phone browser case is
`mobile/e2e/active-unread.spec.ts`.

```bash
go test -race -timeout 2m -count=1 ./internal/memory
go test -race -timeout 6m -count=1 ./internal/engine -run 'Review|Distill|Topic|Note|Memory|ProjectKnowledge|ProjectRecall'
ZWAI_TOPIC_REPLAY=1 go test -race -timeout 2m -count=1 -v ./internal/memory -run '^TestHistoricalTopic'
```

Run the bounded local checks in a checkout with the frontend dependencies installed.

```bash
go test -race -timeout 4m ./internal/memory ./internal/store ./internal/engine ./internal/server -run 'GraphReadStamp|GraphDigest|GraphTraceSources|ProjectGraphTag|ProjectGraphPoll|Automatic(Local)?Graph|LocalGraphProjection|MergedGraph|Knowledge|Recall|MemorySettings|ReviewRunsAfterADoneTurn'
go test -race ./internal/backup -run 'FullBackupRoundTripKeepsUserData|ProjectBackupAddsAndReplace'
python3 -B -m unittest discover -s tools -p 'test_memory_shadow.py'
python3 -B tools/memory_shadow.py "$DB_COPY" --start "$START" --end "$END"
ZWAI_SKILL_STUDY_DIR="$PRIVATE_SNAPSHOT" ZWAI_SKILL_STUDY_START="$START" ZWAI_SKILL_STUDY_END="$END" go test -v -count=1 ./internal/memoryexperiment -run '^TestObservedSkillIndexCoverage$'
```

Supply absolute private paths and RFC3339 timestamps with offsets. Start is
inclusive, end exclusive. The skill study requires the database and project
files from the same snapshot. Both studies read SQLite in read-only mode
and report aggregates. The shadow study groups reviewer and session-memory
calls by call time and review receipts by the source turn's end time.
Missing usage stays counted separately. A candidate skip requires consecutive
scheduled successes in one project, thread, schedule and model with matching
inputs, outputs and ordered evidence after a completed unchanged review.
It never suppresses a real review. Check missed writes and unknown outcomes
before interpreting a potential saving.

For desktop browser coverage run `projects.spec.ts`, `graph-panel.spec.ts`
and `graph-correction.spec.ts` with a separate server, data directory and
output directory. Run the phone browser suite for the shared board. Verify
source identity, stale edit conflicts, blank notes after a knowledge save,
unchanged conditional reads and the graph with and without pending work.
See [the observations](../evals/memory/OBSERVATIONS.md#local-replay-2026-12-12)
for the limits of the historical comparisons.

## Work graph

One graph kernel replaced the work-record ledger, the project Knowledge base,
the Wiki build and the Nuwa planner/executor mode. [Work graph](GRAPH.md) is the
authoritative description; this section maps each layer of it to its tests.
Start with the model: `make model-check` runs `models/graph/GraphStore.tla`
(`graph-store-*`): additive merge, version-checked overwrite, receipt replay and
owner deletion, with one seeded fault per invariant (lost update, a replayed call
id with a changed body, a silent merge of two subjects, confirmation without
evidence, a rewritten identity key, a write after owner deletion, and an
additive write that replaces another worker's attributes) and reachability
cases for confirmation, replay, stale refusal, merge refusal and owner deletion.
`models/graph/GraphPicture.tla` (`graph-picture-*`) checks the rendered picture.
An eligible subject stays visible when it stands alone or its neighbor is
omitted. Disconnected groups keep their own subjects and recorded links.
Seeded failures drop an eligible subject, draw a prose node, add a scope node
or invent a relationship. Reachability checks cover a singleton, a hidden
bridge and a paged graph.
`models/graph/GraphRecord.tla` (`graph-record-*`) checks that an
ordinary manager may elect to write with a scoped receipt and can publish an
admissible answer with unrecorded results. Seeded faults bypass write scope
and evidence checks or restore the answer hold. `models/graph/GraphRevision.tla`
(`graph-revision-*`) is the committed revision: a commit and a clear of an
existing graph each advance it, a refusal and a preview do not, and the client
keeps a newer picture. `models/graph/GraphDelivery.tla` (`graph-delivery-*`)
checks owner changes on an open stream, including equal or lower revisions and
an old reply that finishes late. `models/graph/GraphReplay.tla` (`graph-replay-*`)
checks independent receipts for source rounds, immutable receipts on retry,
refusal during a pending question or planning, rejection of a stale clear
confirmation, and model calls only for explicit enrichment. The models check that the guarded behaviors are reachable and
that removing the guards produces the expected counterexamples.
`models/graph/GraphLocalProjection.tla` models the automatic local pass over
newly completed rounds. Its seeded failures admit old or ambiguous receipts,
resurrect cleared data, apply one receipt twice, or hold the answer. Its
reachability check exercises resumed recording after replacement.

`TestFirstSendWhileGraphProjectionReadsHistory` holds an automatic replay
anchor transaction across HTTP conversation creation and first delivery.
The acknowledgement must arrive before that read is released or expires.
`TestGraphProvenanceScansEachThreadOnce` counts receipt and human-reference
queries across same-named files with different histories. The graph reader
tests check read-only access, writer progress, in-memory stores and closure.
`TestProjectionTimeout` cases cover repeated notifications, bounded delays,
automatic retry, later work, store replacement and shutdown.

For a latency comparison, use identical private copies of the same pending
conversation and its original event IDs, turns and graph tables. Run the
offline provider and start timing after the first provenance query begins.
Time conversation creation through the HTTP delivery acknowledgement, then
check every returned turn ID against its saved message and terminal status.
Count unfinished source rows separately. In a headless browser measure Enter
through delivery and through the first visible user message. These timings
exclude upstream model latency. Keep personal fixtures out of the repository.

`TestOrdinaryWorkRecordsSettleOnlyTheVerifiedAction` exercises the actual
Registry and HTTP provider path through opening, starting and settling an
action, with incomplete proof, stale version and duplicate-row counterexamples.
`TestGraphTraceSourcesCommitOnTheFirstWrite` runs native and provider-encoded
arguments through the streaming Chat HTTP adapter, Registry and SQLite. It
checks the first write's revision, the directed edge, every saved evidence
span and the redacted Trace. One subject uses only the offered passage ID
to select evidence even with four later calls.
`TestGraphFirstWriteWaitsForOutstandingParallelReceipts` delays the final
receipt past the single-result budget and checks the first model request.
`TestGraphEarlierPassageReachesFirstWriteWithoutAnotherLookup` selects
the oldest of 16 short receipts directly from model input and commits it.
`TestGraphModelPassageBudget` checks newest-first allocation, duplicate and
ineligible IDs, unchanged selectors and the body, count and text limits.
The store also checks legacy selectors, wrong-scope
selectors, changed original bytes and directory observations. The graph
wire tests refuse conflicting explicit passage refs, duplicate collections,
conflicting aliases, incomplete arrays and unknown fields.
`TestGraphHistory` cases exercise the streaming manager, tool receipts
and SQLite together. They check exact batch identities, independent inline
subjects, misplaced to-do edits, rollback on stale versions, refusal choices,
redacted transcripts and original evidence spans. `TestGraphPassageAlias`
cases cover concurrent offers, clipped input, full tables and collisions.
`TestGraphPassageReceiptReplaysWithoutTheShortIDTable` uses a fresh
Registry for each HTTP request pair. It checks receipt reuse after loss
of the table, changed arguments, new calls and replaced source bytes.
`TestGraphCitationRepairReturnsOnlyTheVerifiedSourceAndRollsBack` compares
the offered excerpts with an explicit scoped read and rejects foreign
agents, generations, receipt scopes and the current call.
`TestGraphCitationRepairChecksOnlyBoundedVerifiedAlternatives` covers the
extra checks across all four collections, their limits and source isolation.
`TestGraphCitationRepairWarnsWhenTheOfferedSourcePredatesTheTodo` checks
the freshness hint on both refusal paths, refusal of a valid but stale
quote and a successful status change using a later receipt.
`TestGraphHistoryRepairsSubjectAndTodoInOneRetry` sends a missing quote and
a repeated quote in one batch. It verifies both choices in the next HTTP
request, one revision on retry and redaction in events and messages.
`TestGraphTodoWriteUsesTheModelContractAndExactToolEvidence` inspects required
citations in the actual Chat request and commits a to-do on the first write
with a provider-supplied description and a decoded JSON quote. It checks the
stored evidence byte range and hash against the original tool result.
`TestGraphOffersNeighboringRecordsWithinTheExistingTextBudget` verifies that
adjacent short passages remain selectable together while long results keep
their earlier selectors, final excerpt and text limit.
`TestGraphRefusalsSuspendOnlyWritesUntilFreshEvidence` checks the model's
actual tool list and the execution guard. Graph reads and ordinary work
continue, repeated evidence keeps the write paused, and fresh durable evidence
permits a checked commit. The refusal cap is also exercised with different
errors, distinct durable tool results between failed writes and the final
answer.
The `stream-work-revision` case rejects emitting a work revision as the
conversation's SSE cursor, and the Inspector cases cover the Work records tab's
availability and focus. The model checks the protocol, not Go's atomicity.

- `go test -race -cover ./internal/graph ./internal/store` runs `internal/graph`
  and `internal/store/graph_*_test.go`. They check the catalog, the normalizers,
  attribute and batch validation, and on real SQLite: identity merge, concurrent
  additive writers, version conflicts, evidence scope (including refusal to cite graph tool traffic
  and rewound events), atomic refusal, to-do ordering and settlement, call-id
  replay, per-owner revisions, owner and project deletion, paging/search and
  credential masking. The store package is large; add `-run` with a graph test
  name for a focused run.
- `go test -race ./internal/engine -run TestBasicGraph` checks subject and
  relationship extraction with an HTTP model fixture. It covers unique and
  ambiguous name references, unsupported identities, missing endpoint evidence,
  redacted Trace records, retries after malformed responses and completed
  stages with no accepted links.
- `internal/store/graph_evidence_window_test.go` fills a subject and link's
  evidence window before citing a new event, reopens a truncated database where
  a later turn reused the old sequence, and reads a page holding 32,800 distinct
  event references. `internal/store/graph_clear_test.go` fails the revision
  insert after transactional deletes and checks that the graph and previous
  receipt survive. The same clear entry refuses a planning or cancelled replay
  turn. `internal/store/graph_merge_test.go` checks task-to-project copy,
  matching identities, remapped links and to-dos, same-revision and concurrent
  retries, legacy project rows and rollback after failed writes. `internal/graph/types_test.go` covers the 32/33 evidence boundary.
- `internal/store/graph_curation_test.go` creates paired replay receipts and
  archived rows in SQLite. It checks that uncorroborated search lists and
  generated directories stay out of paged reads, digests and project merges.
  Independent evidence and to-dos preserve findings. A legacy IP alias keeps
  its incident links and the panel retains subjects formerly linked only to
  explanatory phrases.
- `go test -race ./internal/engine -run 'Test(OrdinaryAnswer|VoluntaryGraph|ManagerReadsTheExistingGraph|GraphSwitchOff|GraphGuidance|DelegatedWorkerReadsTheGraph|Digest|GraphSnapshotKeepsRepository|GraphWritesAreRefused|StartGraphReplayRefuses)'`
  exercises the real Registry, ADK and HTTP model boundary. It verifies that
  the manager can choose to write with the selected source receipt, the worker
  can read existing records, and the original chart
  answer is delivered immediately after its ordinary tool result, and the
  result stays available for local replay. It checks privacy of the read
  surface, recovery of old extraction turns, and refusal of synthetic replay
  credentials during ordinary writes.
- `go test -race ./internal/engine -run 'Test(GraphReplay|ExtractGraph)'` uses
  the loopback model adapter with independent replays of completed source rounds.
  It checks reuse of a raw tool ID across rounds, exact retry and changed-body
  refusal within one round, the current digest, and zero replay requests when
  clearing would consume a human answer or overwrite a read-only planning graph.
- `TestLocalGraphReplayOnlyAddsFreshPairedCompletedEvidence` checks the model-free
  entry point without a configured provider, stable evidence under a second run,
  and refusal to project failed or ambiguously paired results.
  `TestLocalGraphReplayFindsEvidenceAfterAFullPageOfUnusableReceipts`
  checks that an entire page with no writes cannot hide a later fetch result.
  `TestLocalGraphReplayResumesAfterClearWithoutLosingCommittedReceipts`
  exercises startup recovery after a clear and first commit. The store also
  checks that a different replay can still perform a new explicit clear.
  `TestGraphReplaySameHistoryLatencyAndEvidenceCoverage` drives the local and
  local-plus-enrichment paths with identical transcripts. It logs time to the
  first linked snapshot, wall time, actual loopback model request counts and
  coverage against the fixture's subjects and links. The loopback model has a
  fixed 40 ms response delay. Its answers exercise validation and provenance
  without estimating production model quality. Empty/legacy replay modes are
  refused (`TestStartGraphReplayRefusesEmptyOrUnknownMode`).
  The quality regression checks that new replay keeps the observed file and
  its full path in one row, retains task links, and skips search hit lists.
  Recovery tests exercise legacy URL-host and file-directory pair receipts,
  and whether a first standalone file remains the anchor after an interrupted
  web pair.
  `TestLocalReplayKeepsEarlierComponentAfterAnInterruptedPair` persists a
  direct URL/host pair without its task link, then replays it into the original
  connected file graph.
- `TestGraphSemanticReplayUsesSourceOrderWithAuthorizedDecisionModel`
  drives both replay modes through a Gateway fixture with a decision model.
  It checks zero model calls for local replay, no decision request during
  semantic generation, and thirteen excerpts submitted in original order
  with citations to their distinct answer events.
- `TestGraphSemanticReplayResubmitsOnlyAnswersWithoutAWriteReceipt` drives
  repeated enrichment over HTTP. It checks that previously omitted answers
  can still contribute, retains the previously committed graph, and verifies
  zero requests when every source has a write receipt.
- `TestGraphSemanticReplaySplitsExhaustedBatchAndKeepsLaterSources` sends
  truncated output over the generation HTTP adapter and checks bounded
  retries, split and budget trace reasons, no writes from the truncated
  attempt, and durable original citations from later excerpts. A separate
  case refuses foreign citations.
  `TestGraphSemanticReplayRepairsOnlyTheSourceWithAnInvalidLink` checks that
  equal endpoint identities roll back the original proposal and trigger one
  source-specific retry without reprocessing the other excerpts.
  `TestGraphSemanticReplayRetriesMalformedExcerptAfterBatchSplit` checks
  source order, preserved evidence and Trace when malformed JSON persists
  after splitting. `TestGraphSemanticReplayValidatesTheModelResponseBeforeWriting`
  also checks that malformed JSON, output exhaustion and foreign citations
  on retry terminate without writing.
  `TestGraphSemanticReplayStopCancelsRepairAndKeepsCommittedRecords` checks
  provider cancellation and the committed graph while a repair is in flight.
- `go test -race ./internal/server -run 'Test(GraphRoutes|ProjectMembership|GraphUpdatedFrame|GraphStream|ExtractGraph|ProjectMemberReplays)'`
  covers task and project reads, merge, extraction, the kind catalog,
  credential masking and `graph_updated` on the real listener. It checks that
  moving the task and committing a project merge do not redirect an open task
  stream. Replay refuses a project owner and clearing a task leaves its project
  copy available.
  `go test -race ./internal/remote -run 'TestPhoneGraph'` exercises the paired
  RPC dispatcher with owner/revision matching, explicit project scope, merge
  retries and stale destinations. A real sealed Pairlink test sends one subject
  and six long to-do results across multiple frames. It checks frame size,
  data generation, snapshot identity across a concurrent write, cancellation
  and credential masking. Phone component and browser cases check that the
  complete graph and the end of the last result reach the screen.
- Front-end unit tests: `cd frontend && npx vitest run src/lib/graph src/store/graph.test.ts src/components/app/graph`
  cover the ring derivation from to-dos (`analysis.test.ts`), the canvas drawing
  rules including kind icons, fold badges, hover emphasis and the opacity of
  links to retracted subjects (`graph-canvas.test.ts`), the shared kind catalog
  and revision frames,
  the store's revision/race handling and the read-only panel (to-do order,
  highlight and filter clicks, credential masks, failed read and retry).
  `view-model.test.ts` covers the spanning forest including a repeated
  relation, the folded set, descendant counts, what a switched-off kind hides,
  a merged kind's relation identity and group ids, and the hovered branch;
  `graph-board.test.tsx` checks that one fold and one kind filter reach both
  canvases, that a hidden selection moves to the node that still hides it, that
  parallel relations, scope, unverified and withdrawn marks and to-do or
  correction highlights survive a merge, and that an unverified link never
  folds a branch. Lines added by grouping or hiding a kind also inherit
  retraction from their drawn endpoints. The view model checks that a verified
  cross-branch relation wins over an unverified link for the same node pair in
  either order. The task anchor: `withAnchor` adds nothing to an empty
  picture, ties each component once at its most connected subject (lower ID on
  a tie), never joins components through an unverified replay link and never
  takes a subject's ID; the board makes the anchor the root in both task and
  project views, keeps it and the root through a revision that adds an
  unrelated group, opens no details for it, gives it no fold badge, hangs
  merged groups and reparented subjects from it and lets every subject kind be
  hidden or merged. `graph-panel.test.tsx` checks the anchor ties of a lone
  subject and across a revision, and `graph-view.test.tsx` checks its own
  colour token and icon slot after the catalog.
- `TestGraphTraceSourcesCommitOnTheFirstWrite` replays the shape of a support
  Trace through the real HTTP model adapter and Registry with offline results.
  It verifies a source read with a limit followed by one committed graph write
  whose two subjects cite exactly the selected durable tool results. The model
  receives the same refs on the original tool outputs before any graph call,
  and durable history retains the original output text. Model-boundary
  regressions for worker collection, schedule reports, image generation and
  handoff compare the original receipt bytes after checking the model-only
  source reference and its optional passage list.
  The batch includes a mislabeled IP literal to verify that the stored kind
  is `ip`.
  `TestGraphSourceRefsWaitForTheDurableResult` checks a model input that
  arrives before the matching receipt is visible in storage.
  `TestGraphResponsesSchemaRequiresLinksInTheWriteBatch` checks that the
  streaming Responses request marks the link array and its endpoints required.
- `TestWorkGraphKeepsMaterialsAndDeliverablesWithoutProcessFiles` runs an offline turn through the real tools and manager writer. It exercises
  automatic recording, manual replay and recovery in a reopened store, and
  checks unchanged file and search receipts. The store regression verifies
  curation of already recorded task and project graphs, a fresh project merge
  and preservation of unrelated relationships and to-dos.
- Desktop browser: `frontend/e2e/graph-panel.spec.ts` checks the collapsed
  `read_graph` summary and its expandable receipt. It draws the real force-graph
  canvas, reads the rings through the `__graphScene` test hook, clicks to-dos and
  nodes, and reads `graph_updated` over the real SSE listener. It holds replay
  admission across a tab switch, confirms both actions stay disabled, then
  runs semantic enrichment after replay completes. The explicitly selected
  offline fixture writes and rereads one process file and delivers two files.
  The canvas shows the deliveries, and Trace retains both process receipts.
  The HTTP regression pauses an admitted replay and verifies a second action returns `busy` while the
  original turn completes with no extra model-history input. One case holds
  the clear request while a separate HTTP request moves the conversation,
  verifies the server conflict, and observes the panel switching owners.
  One case hides a kind from the real legend, restores it with **Show all
  kinds**. It waits for the most connected subject to settle across
  consecutive frames, hovers it and clicks the settled badge position from
  `__graphScene`. It checks
  the `__graphHidden` set after both fold and unfold. It also checks that a
  wheel gesture can zoom after the legend changes links without changing the
  node count, and checks arrow-key focus and Escape in the full-screen menu.
  The panel checks that hovering shows the subject name on the canvas and
  that relationship names remain available in details.
  A two-revision case adds an unrelated group and a lone subject in the second
  round and reads `__graphAnchor`: the same task anchor stays the root, ties
  each group once, keeps its own colour on the canvas, and `__graphLinks` and
  the link count still list only recorded relationships. The disconnected
  records case also checks that every group hangs from the anchor.
  `frontend/e2e/graph-correction.spec.ts` selects the second occurrence of
  a saved excerpt, checks the exact UTF-8 source range on the saved
  relationship and the updated canvas, then undoes it. It delays a save across
  a real project restore and checks draft closure and server rejection against
  the restored data generation.
  The graph hover check dismisses the filename with Escape and leaves the
  canvas. It returns directly to the same node without crossing blank canvas
  and verifies that the full name reappears.
  The narrow graph hover check reads a tooltip that appears between probes
  before moving the pointer. The tooltip can cover the canvas corner. A new
  hover enters from outside the panel and checks the full filename, clipping
  and dismissal with the original five-second limit for visibility.
  Give a concurrent run its own port, data and output directories (the launcher
  removes the data directory), and keep the served `dist` stable for the run:

  ```bash
  cd frontend
  ZWAI_E2E_PORT=18868 ZWAI_E2E_DATA_DIR=/absolute/private/new-graph-case \
    npx playwright test e2e/graph-panel.spec.ts e2e/graph-correction.spec.ts \
      --output=/absolute/private/new-graph-results
  ```

- Phone: `cd mobile && npm test -- src/components/work-records.test.tsx src/lib/use-phone-graph-replay.test.ts`
  checks hiding after the PC setting turns off, polling with the held revision,
  keeping the picture when a poll fails, accepting a new owner at the same
  revision, refusing a too-large snapshot and serializing both action requests.
  A terminal event received ahead of its admission reply keeps the display idle.
  Run `cd mobile && ZWAI_MOBILE_E2E_PORT=4180 npx playwright test e2e/work-records.spec.ts --output=/absolute/private/phone-graph-results`
  for the real canvas, scope dropdown, replay confirmation, semantic enrichment,
  split transfers and graph setting using MockLink. In both phone layouts
  the small graph fits its task anchor and three subject names. Check all
  four names in one painted frame, independent of draw order. A blank canvas
  or additional relationship labels fail the case. The Back regression calls
  the Android bridge and checks that it dismisses the legend menu, full-screen
  graph and Work records in order. It also checks that finishing a relationship
  correction leaves the full-screen graph next in the Back stack. The preview
  server owns its built `dist`; never rebuild it during a case.
- Packaged iOS layout: run `BindFlowTests/testWorkRecordsScopeAndActions` in a
  private simulator using `mobile/scripts/ios-layout-fixture.py`.
  Set `IOS_LAYOUT_SCENARIO=ios-work-records.swift`, `IOS_LAYOUT_PHONE_MODE=local`,
  `IOS_LAYOUT_QUERY='/?mock=1&tick=0&graph=on'` and
  `IOS_LAYOUT_PRESERVE_PUBLIC=1` with `IOS_LAYOUT_PUBLIC` pointing to the frozen
  phone bundle. The test checks the WKWebView dropdown, replay confirmation and
  visible graph results from both action buttons.
- Backup and legacy data (`C-064`): run `legacy-omit-*` and `legacy-delete-*`
  cases from `tools/model_check.py`. `internal/backup/legacy_tables_test.go`
  checks snapshot bytes and restored rows for both archive kinds, including
  project-linked and unlinked records, ignored deletes and failed reads.
  `internal/store/legacy_rows_test.go` exercises conversation, populated project
  and empty project deletion, ignored writes, reinsertions by owner triggers,
  refusal and rollback. Retained legacy rows are not imported into the graph.
  `TestRestartEndsAnOrphanedNuwaTurnWithAClearCause` ends a turn that the upgrade
  finds still running in the removed Nuwa mode with an explicit cause instead of
  continuing it as an ordinary turn.


Native macOS and physical phone validation remain separate. The original
`tools/native_work_records.py` was removed with the earlier work-record panel.

## Project ownership and worker recovery (`C-037`)

A turn freezes its project owner, and a worker keeps the configuration tag it was
created under, so project moves and restarts must not hand a retained worker to a
different owner. `worker_config_test.go` and `worker_model_middleware_test.go`
check that a missing, unavailable or wrong tag cannot claim or resume a worker,
that a tagged restore rebuilds the original tool surface, and that per-generation
identity and nil behavior survive resume and restore.

`internal/store/turn_project_owner_test.go` opens an old SQLite schema,
exercises an old writer against the upgraded schema, and checks rollback and
retry after an interrupted backfill. `internal/engine/legacy_turn_project_recovery_test.go`
reopens the Store twice and drives the original worker through HTTP and a real
project file read before and after its checkpoint gains a tag, and refuses
before occupying the runtime after a recorded owner change.
`internal/engine/goal_worker_project_test.go` exercises repeated Continue
refusals, followed by recovery and collection of the same worker generation after
its project is corrected. `cold_finished_owner_test.go` and
`fresh_project_move_claim_test.go` place a real project move at the admission
boundary for a retained Registry, explicit goal continuation and a fresh turn,
and check model requests and durable receipts. `models/lifecycle/ProjectMoveAdmission.tla`
(`project-move-*`) checks both orderings and retains a counterexample for a stale
Registry claim. The model is a protocol check, not proof that all Go operations
are atomic.

```bash
go test -race -timeout 25m . -run 'Test(Tagged|WorkerConfiguration|WorkerMiddlewares|WorkerHostMiddleware|DelayedFinished)'
go test -race -timeout 25m ./internal/store -run 'TestTurnProjectOwnership'
go test -race -timeout 25m ./internal/engine -run 'Test(LegacyProjectWorker|GoalResume|ProjectMovesRefuse|RestartEndsAnOrphanedNuwaTurn|NuwaMoveBefore|NuwaColdRestore)'
```

## Eval harness contracts

Task evals retain provisional pre-cleanup evidence and a separate cleanup
receipt. A failed stop cannot erase the original request or grader error or
allow the batch to start another case. The real `run_once` HTTP regressions in
`test_agent_eval_limits.py` cover both failures together, evidence-write errors
and interrupted control flow; successful cleanup still removes credential data.

Task fingerprints exclude only generated `__pycache__/*.pyc`; the ordinary
fixture/workspace hashing remains unchanged. `test_agent_eval_models.py` verifies
that caches do not invalidate a task while other files still do. Its real
command-grader regression and `test_agent_eval_reconcile.py` accept a component
map or unique-component array, reject incorrect current-record semantics and
retain all four source-record byte guards.

`tools/agent_eval_pair.py` freezes source/binary/task identities, model choices,
limits and seeded interleaved repetitions in a version-1 protocol file. It rejects
fixture/budget mismatch, duplicate pair identity and unverified external-score
labels. Actual routing, no delegation, failed attempts and missing usage remain
observations; unknown usage cannot establish token savings. Fast failures do
not become successful speedups. Mock comparisons are explicitly marked
synthetic and do not export real token/time improvements. An arm may set
`graph` (a real boolean) to turn the work graph on or off for that arm.

The [Skill quality protocol](../evals/skills/README.md) freezes the target
variant separately from the task and checks actual model-input visibility.
With `ZWAI_SKILL_EVAL_TEST_BINARY` set to an identified build,
`test_agent_eval_skill.py` exercises both catalog scopes through real engine
HTTP and a scripted upstream. The Go race regressions in
`internal/engine/skill_receipt_http_test.go` cover task provenance through the
real adapter, including clipped results and maintenance reads.
`python3 -m unittest tools.test_agent_eval tools.test_agent_eval_limits tools.test_agent_eval_compare tools.test_agent_eval_prereview tools.test_agent_eval_models tools.test_agent_eval_pair tools.test_agent_eval_proxy tools.test_agent_eval_reconcile tools.test_agent_eval_graph`
runs the offline harness suites.

The ordinary development `--mock` smoke completes default project API
lifecycles without harness errors and with owned engines gone. The fixed offline
script is not a solver for the eval tasks, so its task checks are not capability
evidence: this is API/cleanup evidence only.

## Returning to the live edge (`F-120`)

`frontend/src/components/app/transcript-jump-latest.test.tsx` exercises the real
transcript hooks after rail navigation: Jump to latest, scrolling to the bottom
and a new human message each supersede the old target across later blocks and
history-loading changes. `frontend/src/lib/use-turn-jump.test.tsx` also checks
late page completion/mounting, a queued frame and leaving the live edge again,
while retaining the existing prepend-restoration cases.
`frontend/e2e/transcript-jump-latest.spec.ts` drives the actual rail and bottom
button with two separately gated SSE blocks, checking bottom distance, button
visibility and the active tick after the later delivery. The old implementation
was observed to return to the first turn on that second delivery.

Native WKWebView acceptance repeats that rail/button sequence inside an isolated
`ci-macOS` case, with a keyless loopback model gating independent tool/message
blocks before and after the button press. Retain the later event identities,
passive AX snapshots and fresh window screenshots through case cleanup. Review
the screenshots to establish that the later tail stays visible: an AX text
inventory includes offscreen content, and a snapshot with an expected-text
argument may scroll that text into view, invalidating this observation.

For the shortest repeatable native workflow, start with
[原生测试最短路径](NATIVE_TESTING_FAST_PATH.md). It selects the existing commands
and affected scenarios; the detailed requirements and evidence below remain authoritative.

## Account Web execution (`F-130`, `F-170`, `F-211`, `C-006`, `C-009`)

`internal/tools/cloud_web_fragment_test.go` exercises the registered cloud
page tool against a loopback server. Verify the requested text directive
stays out of the HTTP payload, the middle passage and its context survive
the rune limit, and ordinary, invalid and unmatched inputs retain the
standard result handling. Run `go test -race ./internal/tools -run 'Test(CloudFetchKeepsMiddle|CloudPageFocus|PageDirectives)'`.

`internal/tools/cloud_web*_test.go` drives actual HTTP fixtures to distinguish
anonymous/local, signed-in automatic/cloud and explicit local selection. It
asserts the original tool schemas, Search summary projection, render/browser
selection, configured result cap, current private receipt, zero local requests
after cloud denial, no redirect-target requests or token leakage, bounded
response reads, and cancellation before headers and during body reads.
`internal/server/settings_web_execution_test.go` preserves explicit local/cloud
choices across older Settings saves and proves conversation choices do not
change PC global settings. `internal/remote/web_execution_test.go` verifies
RPC capability advertisement, optional-field preservation and readback.
`internal/remote/web_execution_status_test.go` exercises actual RPC metadata and
catalog JSON through anonymous, signed-in, explicit local/cloud, changed-origin
and corrupt-receipt states. It checks live local configuration readback, private
data exclusion and that a phone-supplied token cannot establish PC authority.
Status is an offline receipt snapshot, not a successful server grant probe.

`internal/engine/web_execution_test.go` runs Registry → ADK → real model HTTP →
selected Web executor → durable tool Trace. Its orphaned-turn regression keeps
the original local execution snapshot after the conversation changes to cloud.
Real model-HTTP barriers also hold an active turn across anonymous-to-account
sign-in and a Gateway-origin change; the next tool call must read current
authority, never send the old server a credential, and never fall back locally
from an explicitly cloud turn.
`internal/store/web_execution_test.go` reopens a pre-column SQLite schema,
keeps legacy inherited policy and persists new conversation/turn snapshots.
`frontend/e2e/web-execution.spec.ts` changes the actual Tools setting, closes
and reloads the app, verifies API readback and captures the reached control.

Phone tests cover the independent account-scoped direct `auto/cloud/off` and
PC `inherit/local/cloud` preferences, their legacy migration, model-source
independence, complete Chat/Responses tool rounds, continuation, byte/call bounds
and authority/preference cancellation. Automatic without an eligible session
keeps ordinary chat, explicit cloud fails before a model call, and PC inheritance
sends an empty override even after phone sign-in. Explicit overrides on old PCs
must fail rather than appear effective. `gateway-authority-account.test.tsx`
and `openai-client-authority.test.ts` distinguish a matching Gateway 401, a 403
revalidation, a stale-session refusal and a personal model's unrelated 401.
They keep the current conversation mounted while 403 revalidation suspends new
calls, restore approved access and isolate confirmed pending/rejected or failed
verification. Refusal headers release unread bodies. `stream-body-cancel.test.ts`
covers cancellation during native listener/open preparation as well as active
reads, without claiming real-device transport acceptance. Tool/model failures
do not switch sources or retry the model
without tools. A recognized page-fetch timeout or proxy failure may retry that
same call once inside its original budget. A typed search or fetch failure
returns a bounded error to the same model and keeps streamed text and sibling
results. The direct cloud recovery tests cover those typed failures, Chat and
Responses continuation, and a browser fixture that shows the model's streamed
text before releasing the first Fetch timeout. Authentication, authorization,
cancellation, logging admission and unsafe input still stop the turn.
Settings summaries describe the next turn and treat local PC
receipt status as distinct from live server grants. Browser
fixtures do not establish native iOS/Android transport or Mac WebView acceptance;
record those separately when running the packaged clients.

## Phone-direct Responses history (`F-230` / `C-013`)

`mobile/src/lib/openai-client-authority.test.ts` sends explicit incomplete and
failed Responses terminals over the actual fetch transport, with and without
client Web functions. It checks the preserved public message or generic
failure, partial text, and one model request. The phone-account browser spec
verifies that a reasonless incomplete reply has a localized error and retains
its partial text after reload.

`mobile/e2e/phone-account-mode.spec.ts` uses a Gateway model in Account mode
without a PC, fails its Web call, and checks that Retry sends the same input
once. It checks the message actions, edits an earlier user input, and reopens
the rewound conversation. Unit cases cover saved failures, unavailable
attachments, retained image bytes and model safety refusals.

For packaged iOS use the loopback account fixture and select
`AppUITests/BindFlowTests/testNativeDirectChatRetryEditAndCopy` from
`mobile/e2e/ios-gateway-account.swift`. Use a private fresh simulator and the
packaged public bytes as documented in [Native account-flow fixture](../mobile/README.md#native-account-flow-fixture).
The case pastes into the native composer and compares it with the original
message. Collect that screen and the reached retry and edit screens before
deleting the simulator.

`make model-check` includes `models/mobile/DirectResponsesHistory.tla`. The
model checks the first request and a follow-up with symbolic text, image and
file parts, up to two parts per message. `RequestsUseInputTypes` catches the
v0.1.91 `output_text` regression. `HistoryPreserved` rejects dropping the
previous reply. Separate witnesses reach both string and multipart history in
the follow-up. The model abstracts text joining, attachment bytes and transport.
The documentation checks also run the current case and both seeded faults
when Java and TLC are already installed.

`mobile/src/lib/openai-wire.test.ts` checks actual serialization, including
ordered text, empty parts and existing multipart records.
`mobile/e2e/phone-account-mode.spec.ts` sends the first turn over the preset
Gateway Responses route, reloads the app, reopens the saved conversation and
checks the second HTTP body and streamed reply. The fixture rejects output-only
parts with the same SSE error seen in production. The browser regression
exercises the shipped web code against a fixture endpoint.

## Official server account models (`F-171`, `F-172`, `C-040`, `C-046`, `C-009`)

For C-046, `internal/remote/account_profile_refresh_test.go` sends original
bytes from a private HTTP server. Re-encoding the fixture would collapse
duplicate keys and normalize invalid UTF-8. Publish a valid restricted profile
first, refresh with bad bytes, and check withdrawal and zero catalog requests.
The `profile-admission` group includes explicit empty, omitted, revoked and
personal-source witnesses.

An official profile is checked without a real model. `internal/remote/account_profile_test.go`
rejects an over-limit profile before any catalog is published and checks that
a valid profile skips the catalog request. `internal/engine/account_profile_test.go`
sends the alias `account`, leaves a stored own provider in place, appends the
guidance only on that source, and drops a locally disabled tool even when the
allowlist names it. `internal/server/account_models_http_test.go` checks that
`/api/models`, meta and a later sign-out do not reveal the fixture's vendor
model id or the guidance text. `frontend/e2e/official-profile.spec.ts` shows
the locked name and the Settings switch. `mobile/src/lib/gateway-account.test.ts`
strips the guidance and does not request `/v1/models`.
`models/account/DefaultSourceChoice.tla` adds `OfficialStartsOnServer` and
`OfficialHidesOwnProviders`; `make model-check` includes the cases that break
each one.

Go tests prove the projection against a loopback server that speaks the desktop
model routes: `internal/remote/account_models_test.go` covers bootstrap identity
and foreign-origin refusal before any credential is sent, redirects, oversized
bodies, `no_access`/`unsupported`/`network` classification, a revoked device,
transient failure with and without working models, sign-out racing an
in-flight refresh and a cancelled refresh. `host_account_models_test.go` drives
login, logout, `Reload` and `Stop` through the real `Host`, including "reload
refetches only when the account changed". `internal/provider/account_source_test.go`
checks that no printable form or accessor exposes the credential and that a
stored `gateway:` id never falls back to a same-named private provider.
`internal/config/default_source_test.go` covers the legacy migration and the
reserved prefix; `internal/server/account_models_http_test.go` goes through HTTP
for `configured`, model order, credential absence, `default_source` and
`welcome_dismissed` surviving unrelated saves.

Third-party conversation choices (`F-171`, `C-040`) use functional binding
identity rather than the Chat Completions transport type.
`internal/provider/account_catalog_group_test.go` covers unclassified and typed
auxiliary aliases, explicit conversation defaults, absent conversations and
unchanged original/legacy catalogs. `internal/remote/account_conversation_catalog_test.go`
crosses real bootstrap/catalog HTTP, retained-cache refresh and the phone
projection while preserving auxiliary resolution.
`internal/server/account_conversation_catalog_test.go` checks the PC model
picker's actual `/api/models` response.

Frontend unit tests cover the pure rules (`account-models.test.ts`), the
welcome gate and banner (`welcome-gate.test.tsx`, `configured-banner.test.tsx`),
the Models card, the sync hook and the settings-persist omit-keeps behaviour.
`welcome-gate.test.tsx` checks that the FOFA desktop gate on both palettes
keeps one waiting screen from startup through authorization, including
administrator approval and rejection messages. Check that
cancel works during startup, reopening stays disabled until a link is ready,
and both controls are disabled during the handoff to the workspace. Tests
also cover reopening the same request, browser failure without a visible code
or URL, switching palettes mid-request and the original Web gate. On a status
read failure, verify that the last confirmed screen stays in place with all
actions disabled and no link. Only a fresh response can restore a link.
With a saved local authorization and a rejected device catalog, check that
both palettes offer sign-in. Cancel from the main screen or account details
and check that sign-in returns. A repeated rejection from the old revision
must not interrupt a new request, but a new rejection must allow retry.
In `account-sign-in.test.tsx`, approve directly from both entries without
rendering a pending state. Change appearance during sign-in and delay the
saved catalog across approval. Verify that a new rejection arriving before
the status read still allows retry after a matching post-approval read.
Exhaust the bounded refresh with list failures. Without changing focus,
check that sidebar sync retries a cached rejection until a matching pair
is accepted. Metadata alone, a mismatched list and a list from another
read must not enable retry. Confirm that only a click starts sign-in again.
Drop the initial sign-in reply and skip the pending state. Retry from either
entry before the next status read. Check that a pending login resumes and
that a delayed ready catalog prevents a second POST. Repeat with an
undelivered request. A fresh status and matching rejection must allow a
manual retry. Change configuration while the list is outstanding and verify
that the old pair cannot publish or start another request.
Drop the cancellation reply after the host restores the saved sign-in.
Check that a fresh pending read can restore
its link, a manual retry checks for approval first, and a new account
configuration cannot inherit the cancellation. Hold the manual model list
while a background refresh starts. Complete the reads in both orders and
fail the background read separately. Only a published, still-current
rejection may start another sign-in.
In light and dark modes, check the FOFA globe on both screens and the gradient
on the welcome title only. FOFA One should show neither effect.
`frontend/e2e/account-welcome.spec.ts` rewrites only `/api/meta` (and answers
the settings write by echoing stored settings) so the offline server shows a
first run without touching the shared data directory: "Not now" is remembered
across reload, "Use my own model service" lands on Settings → Models, and a
ready account never sees the welcome. It needs a private `ZWAI_E2E_PORT` and
`ZWAI_E2E_DATA_DIR` when another zwai already holds the default port.

Phone connection regressions (`gateway-auto-connect.test.ts`,
`use-auto-gateway-pcs.test.tsx`, `gateway-account-start.test.tsx`,
`phone-pcs.test.ts` and `mobile/e2e/gateway-account.spec.ts`) cover automatic
preparation for all enabled online PCs on fresh and returning launches,
retention of a manual selection while another PC completes, offline ordering,
no fabricated offline credentials, and account/bootstrap admission. The pooled
lifecycle shares foreground/background opens and releases stale late results.
`internal/speech/input_route_test.go` checks ordinary Gateway defaults and a
same-name personal override. Phone speech/cache fixtures check both direct
routes and allowlisted route persistence without credentials.

`models/account/AccountCatalog.tla` (`make model-check`) checks the publication
protocol: the published catalog belongs to the current credential.
`StaleObservation` is a fetch publishing the credential it saw after that
credential changed, and `UnsealedLogout` is logout leaving the previous catalog
in place; each violates `PublishedAgrees`. The Go reproduction is
`TestACredentialThatLeavesBeforePublishIsNotApplied` and
`TestSealDropsACatalogWhoseCredentialIsAlreadyGone`. Removing the recheck in
`publish` makes the first test publish a ready catalog after sign-out.

`models/account/DefaultSourceChoice.tla` checks the Settings badge against
`Pool.DefaultProviderID`. `BadgeMatchesStart` requires the marked row to be
the server when its catalog is ready and the source is not `provider`
(an omitted source included), and the configured provider otherwise.
`ServerChoiceVisible` requires that ready catalog to be a row in the list.
`BadgeIgnoresSource` is the old list, which marked `models.default` anyway,
and violates `BadgeMatchesStart`. `ServerChoiceHidden` omits the server row
and violates `ServerChoiceVisible`.

The real gateway side is covered in the
aigateway repository's own tests. These are offline/browser results; they do
not accept the packaged desktop app or the iOS/Android shells (see
`docs/NATIVE_TESTING_FAST_PATH.md` for the `ci-macOS` guest procedure).

## Mobile account login and model sources (`F-211`, `C-006`, `C-013`)

Mobile unit tests cover device-flow secrets/PKCE, URL and response validation,
pending/rejected request isolation, selected-PC ticket reuse and public-key identity,
logout/late-response races, bootstrap-denied recovery isolation and same-account
ticket cleanup. Source tests prove
that managed credentials cannot enter personal-provider storage, identical model
names retain distinct provider IDs, a missing account source cancels its active
stream, and a stored server thread cannot fall back to a private same-named
model. App tests cover the startup-PC → other-PC → account-selected startup-PC
path and Android Back closing account overlays. Anonymous-upgrade tests match
the complete Hub endpoint, public key and owner; preserve inactive PCs, labels,
selection and last thread; serialize refresh/Connect/QR issuance; and retain a
rotated ticket across local storage failure. App regressions assert close before
replacement, late-result isolation, first-list/watch disconnect recovery and
one `OpSend` across restoration of the same conversation.

`gateway-login-lifecycle.test.tsx` keeps the production native metadata/opener
promises unsettled: cancellation must end the local task, a fifteen-second wait
must release checking, late results cannot fetch for an old flow or overwrite
a retry, and **Cancel sign-in** remains usable. The account browser tests
hold a saved session's verification and check that **Sign out** appears only
after authorization. Cancelling a pending login sends no logout request.
In both FOFA desktop palettes, sign in from the account menu before and
after a completed sign-out. Verify one browser request, no automatic account
panel, and the same progress, retry, cancellation and reopen controls as on
the welcome screen. Try both buttons during one request. Delay startup
metadata separately from the model and thread lists. With the account
available first, check both actions, including a failed mode read and retry.
Keep Local and Web sign-in in the account dialog.

Hold the desktop readiness read after the engine resumes. Start sign-in or
sign out while the client still reports recovery, including when the menu
reads the product mode first. Release an earlier read and fail the next one.
Check every frame for the waiting or welcome screen and an inert composer.
Try focusing and typing without sending. Verify retry after a real recovery
refusal and editing once the new account catalog is ready.

In the FOFA desktop shell, check sign-out from both the menu and account
details. With both immediate and delayed replies, menu sign-out must never
open the panel, take focus into it or add a scrim. Verify failure feedback
and retry from the same entry. When starting from details, delay the reply
and leave the panel open, press Escape, or reopen it.
After success, fail metadata and model reads and try typing without sending.
Only the initiating panel should close. The welcome screen must stay visible
and the composer inert. Repeat with the initial thread list held back after
startup read the old catalog. Release it before and after the signed-out
catalog arrives. Check sidebar, capability, manual model and restoration
reads across the same boundary. Preserve thread and pin updates, a valid
initial load after a failed refresh, and the new catalog after signing in
again.
`desktop-account.spec.ts` exercises replacement cancellation and sign-out
through the engine and a loopback Gateway. The Go relay test checks that the
original device reconnects once and retains the pending proof. Phone tests
reject incomplete profiles during login and refresh, preserve a valid saved
session, and verify that a second sign-in succeeds without restarting.
`gateway-login-launcher.test.ts` verifies
the Android-only default external opener, completed-false/rejected failures,
pre-cancellation and strict URL validation; iOS/web retain Browser. These are
native-promise seams, not proof that an OS browser action was cancelled.

`mobile/src/lib/gateway-transport.test.ts` executes the installed iOS and Android
SDK fetch replacements to regress their dropped redirect/abort options. Gateway
control and managed discovery must use the preserved WebView fetch, reject
redirects, preserve the fifteen-second control deadline and refuse a missing
native raw transport. Managed browser streams reject redirects; independent
private-provider discovery/stream behavior remains unchanged. Native StreamBody
keeps its existing no-redirect, timeout and cancel implementations; native fixture
acceptance separately checks zero redirect-target requests and socket cancellation.

`mobile/scripts/ios-stream-body.test.ts` compiles and executes the production
Swift StreamBody plugin on macOS as part of `cd mobile && npm test`. It covers
consumed buffers with nonzero indices, successive short chunks and split UTF-8
characters, including real loopback HTTP and URLSession delegate callbacks;
source-pattern checks alone cannot catch a native bounds trap.
The packaged iOS account fixture's
`testNativeAccountCloudStreamSurvivesSplitUTF8AndSecondSend` signs in through the
loopback Gateway flow and receives deliberately flushed short, Chinese and emoji
fragments twice in the same conversation. Run it through the disposable
`ios-layout-fixture.py` project with `IOS_LAYOUT_SCENARIO=ios-gateway-account.swift`,
`IOS_LAYOUT_PRESERVE_PUBLIC=1`, packaged `IOS_LAYOUT_PUBLIC` and a loopback
`IOS_LAYOUT_GATEWAY_ORIGIN`; select that method with `-only-testing`.
Retain the complete reply, fixture counters, XCTest attachments and cleanup.

`mobile/e2e/gateway-account.spec.ts` uses bounded HTTP fixtures for default-origin
sign-in/review isolation, no-PC server inference, same-name source selection,
private-provider retention after logout and API-disabled account PC selection.
The PC picker and saved chip cover Gateway display names and a legacy
fingerprint-only PC record with a readable hostname fallback.
The Chromium safe-area case overrides CSS `env(safe-area-inset-*)` through CDP,
then checks signed-out and approved account-overlay title/Close bounds, center
hit testing and actual dismissal. WebKit retains the account-flow regression;
real iOS layout acceptance separately verifies its native safe-area values.
Those source-selection cases use the existing scripted MockLink. The separate
`real anonymous QR becomes one account connection and the replacement ticket
reaches PC RPC` case uses `mobile/e2e/account-fixture`: a real relay, Noise and
PC/Eino RPC behind a synthetic local CAS. It binds an anonymous QR on the same
Hub, logs in before the PC is visible, then refreshes discovery and verifies one
saved record, one live binding, new ticket/session identity and retired sockets.
Background discovery keeps the account center open until the user closes it;
the same selected PC then reads a newly created conversation over the replacement transport.
Repeated refresh must not rotate again; logout removes the managed connection
and leaves the PC online. The fixture's
`TestFixtureAnonymousUpgradeUsesSameIdentityAndRetiresOnlyThatPhone` also checks
another phone's binding survives. Gateway tests independently exercise the real
account/ownership mutation and selective HTTP/WebSocket revocation. These local
tests do not prove production Gateway, native browser or physical-device behavior.
Run the normal complete mobile unit/E2E suites and production build; isolate E2E
ports and output directories. Native iOS/Android acceptance and publication
remain separate required delivery stages.

## Gateway desktop device login (`F-210`, `C-006`)

The config tests cover legacy raw-token reads, origin-bound receipts, private
permissions, atomic activation, pending-candidate reuse and the 128/129 capacity
boundary. Remote tests use real HTTP Gateway-wire fixtures for pending/rejected
accounts, approval plus explicit confirmation, PKCE exchange, actual pairlink
registration/WebSocket connection, display-name readback after restarting with
a saved credential, origin changes, cancellation/late receipts,
redirect denial, bounded responses and explicit deleted-device recovery.
`internal/remote/login_recovery_test.go` covers retained-candidate priority over
an older active receipt, local refusal of a second uncertain candidate, 409 proof
reset before a retry, lost responses/restart, and cleanup concurrent with retry.
`internal/config/remote_auth_test.go` covers scoped cleanup and proven-rejection
persistence. Server
contracts cover strict start bodies, missing system-browser capability and
manual-token denial in Gateway mode. `internal/server/remote_account_test.go`
also covers explicit sidebar `enable_account` intent, preserving unrelated
configuration, strict logout bodies, live status during `signing_out`,
concurrent-owner refusal (including an enable-account login that would otherwise
Reload), retained safe identity on a failed logout, and cloud-authority removal. Config logout tests
capture only the current origin/device token set and refuse to delete
replacement proof. `internal/remote/logout_test.go` and
`internal/remote/logout_wire_test.go` drive real HTTP and relay barriers for
cancel/join, remote acknowledgement before local deletion, unsupported or
denied logout, redirects/unsafe replies, partial success/lost responses, late
receipts and Reload isolation. These tests use isolated local state and require
no real Gateway account or production writes.

```bash
go test -race ./internal/config ./internal/remote ./internal/server -run 'TestRemote|TestGateway|TestDesktopLogin'
cd frontend
npm run lint
npm test
ZWAI_E2E_PORT=18879 ZWAI_E2E_DATA_DIR=.e2e-account-login npm run e2e -- desktop-account.spec.ts remote-account.spec.ts remote.spec.ts --output=output/playwright/account-login
npm run build
```

The Phone component tests exercise explicit start/cancel, all review states,
authorization without an online PC, new-device confirmation, saved-config
matching, stale Hub/read/QR responses, failed-status recovery and unmount
cleanup. `remote-status-owner.test.ts` covers one shared poll/mutation owner,
unchanged-status notification suppression, first-configuration/read fences,
old-configuration receipts from a new read, subsequent external changes,
late results after changes/unmount, unknown-status recovery and failed logout.
`settings-remote-defaults.test.tsx` verifies the initial account entry without a
Hub/token/mode form, that a Go-supplied or self-hosted server address stays off
the page, that search does not reveal those fields, and that a legacy
configuration does not show a pairing QR or automatically claim an account.
`settings-dialog.test.tsx` and `settings-persist.test.ts` cover draining an older
write before account login, the short edit/leave guard, remote-only adoption
without a second PUT, failure read-back, and a fresh load after an older account
operation. These boundaries prevent a stale legacy draft from undoing Gateway
enablement or causing another Reload while authorization starts.
Recovery also drains pending and in-flight edits from other settings pages
before adopting the authoritative remote state; a failed independent save must
not block the read or discard its draft, and later saves must omit remote.
`frontend/e2e/phone-defaults.spec.ts` covers the primary account path without a
configuration form or a visible server address, explicit login intent, and
opening Phone without rewriting an existing self-hosted address. Its
pending-draft case asserts settings-save-before-login order and that a later
non-remote edit omits remote while the enabled Gateway account and custom
server stay in configuration. Both the normal and recovery paths wait for the
last settings PUT after closing the dialog and verify its exact preference text.
`settings-dialog.test.tsx` also checks the pending-write/login barrier,
remote-only adoption, reopening across a late reply, and explicit recovery when
both login acknowledgement and configuration read-back fail.
`desktop-account-menu.test.tsx` covers the anonymous entry, authorized initials,
review and offline states, explicit sign-in, public details/new-device confirmation,
signing-out admission, safe logout errors and keyboard focus. The Avatar/Phone
integration uses the real shared hook. `desktop-account.spec.ts` checks the
collapsed rail, independent dialog, local conversation preservation, shared
Phone status and logout failure/success. Browser cases drive the real built page
and isolated local web server; controlled local status/login responses exercise the UI, while saved-configuration
checks use the actual Go status route. Browserless capability refusal is covered
by component and server contract tests. They do not prove a native system-browser launch,
real Gateway service allowlisting, production deployment, or physical-phone
pairing. Those require candidate-specific integration/native acceptance.

The jsdom setup intercepts only the literal `Element.matches(":modal")` and
`Element.matches(":fullscreen")` probes, returning false because jsdom has no
native top layer. With locked nwsapi 2.2.27 these probes otherwise delegate back
to jsdom's selector matcher recursively, stalling both existing and new Radix
menu fixtures. `frontend/src/test/dom-top-layer.test.ts` bounds and detects that
re-entry, while preserving ordinary class/compound/disabled/dialog-attribute
matching and invalid-selector errors. This is test-environment adaptation;
browser/native layout, focus and top-layer behavior still require their real
acceptance paths. Product timeouts and dependency versions are unchanged.

## Mermaid Markdown (`F-120`, `F-140`, `C-005`, Issue #133)

The Mermaid unit regressions exercise fence recognition, incomplete streaming
input, source copying, syntax-error fallback, stable diagrams after later prose,
theme changes and stale asynchronous completions. The browser regression in
`frontend/e2e/mermaid.spec.ts` uses the real application and bundled renderer;
it checks decoded SVG dimensions and content, multiple diagrams, file previews,
source retention, theme changes and inert image presentation. Run the frontend
type check, unit suite and production build, followed by the E2E suite with its
own server port, data directory and output directory. Do not rebuild its served
`dist` during a run. Browser results do not substitute for candidate-specific
native macOS acceptance in `ci-macOS`.

## Unified project distillation (`F-420`, `C-054`)

Distillation writes two destinations, notes and Skills, in one reviewer batch.
The project Knowledge base and Wiki build were removed; the work graph replaced
them (see [Work graph](GRAPH.md)).
`go test -race ./internal/engine ./internal/server -run 'Test(Project)?Distill'`
exercises the provider and HTTP tool boundaries, distinct conversation sources
with the same event sequence, partial storage conflicts and interrupted
receipts. `TestProjectDistillOneReviewWritesNotesAndSkillWithRealTrace` drives one
review through the HTTP route and checks that its Trace receipt covers both
destinations. The browser test `Project distillation says when there is no
retained evidence` in `frontend/e2e/projects.spec.ts` covers the empty-evidence
status.
The long-history regression checks that every batch reaches the reviewer.
Full-text coverage reconstructs the admitted UTF-8 bytes from model inputs,
pauses inside a record, resumes after reopening the store and checks that a
quote from the tail can update notes and Skills with the original source
identity. The excerpt regression distinguishes excerpts, oversized skips and
other ineligible records.
`TestDistillationCannotTurnARefusedOperationIntoEvidenceOnResume` compares
first and resumed byte windows with the ordinary tool result checks. It
covers a negative field outside the window and nested fields in successful
data. `TestDistillationFullTextRejectsFailedEvidenceButKeepsAnIndependentObservation`
forces an invalid citation at the model HTTP boundary, then checks the actual
notes after the reviewer corrects its source.
The pause and restart regression saves both destinations, interrupts the next
batch, reopens the same SQLite store, and checks that resuming neither repeats
the committed batch nor admits history added after the snapshot. The pause
response stays pending until the reviewer exits.
`internal/engine/dream_http_test.go` asserts that the review tool no longer
offers a `knowledge` parameter.
`TestDistillationQueueExcludesWorkRecordPayloadsFromNewAndResumedReviews` keeps
events tagged as private work-record payloads out of new and resumed reviews.
Full and project backup tests also check that portable copies omit the derived
source acknowledgements and that an internal rollback restores them.
`distillation-progress-*` TLC cases cover completion only at the end of the
scope, acceptance before advancing, counting a record after its final segment,
and retaining both checkpoint positions across resume.
`distillation-*` TLC cases cover exclusive admission, scoped publication,
committed receipts, and a reachable run that saves both targets.

## Original project-history SQL and source reports (`F-410`, `C-036`)

`internal/history` uses real temporary WAL databases for single-statement
admission, scalar precision, complete-row budgets, private-state/schema/view
bypass refusal and cancellation. Project tests omit WHERE, alter parameters,
use aliases/CTEs/UNION and concurrently change membership; all nine raw tables
must retain actual ownership scope. Missing bound projects must fail rather
than expose global history. Standalone scope remains separately tested.
The pinned driver requires the internal ExecContext row collector to retain
cancellation during scanning, including an infinite recursive aggregate and
subsequent writer progress.

`history_tool_http_test.go` and `history_worker_http_test.go` inspect actual
Registry/ADK/HTTP model input and returned idle-peer records without injecting
expected peer text. With graph tools both enabled and disabled, check the
history tool description against the actual System message on every request
for ordinary answers, explicit reports and delegated reads. Verify the final
ordinary answer and continued rejection of unstructured reports.
Read-guard tests require the original trusted turn owner,
persist the start before reading, and verify storage/cancellation refusal
before any source bytes or follow-on model request.
`TestHistoryReadPublicationQueueDoesNotSpendQueryBudget` holds the engine's
publication lock longer than the query limit and checks one durable start,
one read and no answer failure. Cancellation while queued still prevents
the read. Owner lookup, receipt and reader use the same deadline after
acquisition, including a shorter caller deadline. Planning, Memory-off,
integer precision, repairable errors and microcompaction have targeted cases.

Source-report tests cover strict JSON/duplicate keys, message/event identity,
full empty/NUL/negative/conditional bodies, actual role/source, unexamined
images, plain-text escaping and the complete rendered budget. Store tests
revalidate exact sources and recipient project in real answer transactions,
including external WAL changes, rollback and accepted-receipt idempotence.
Actual HTTP manager/worker and Responses tests check that free prose and
unaccepted response content cannot leak into live output, Trace or replay.
Handoff, Stop/deletion, pending restore and schedule findings use the same
private answer admission; a correction must not repeat an already completed
action. Explicit-entry tests cover the durable flag before model input,
steer/ask/follow-up refusal, slash-command conflicts and report edit inheritance.
Registry claim/recovery tests require a durable ownership edge before detaching
or occupying state, retain the original worker read owner across real HTTP
checks/cold recovery, and contrast an unrelated fresh Registry. Restored running
and finished-uncollected generations need actual checkpoint/spawn ownership;
settled archives cannot manufacture inheritance. The corresponding lifecycle
model check remains separate from those real-boundary regressions.
Multiple recovered owners need proof through existing single-parent Registry
edges; missing, foreign, broken or unrelated chains fail before a model starts.
`TestHistoryRegistryLookupsSeekByTurnInLongConversation` captures the real
read-start, legacy tool-call and explicit-report lookups against a file-backed
store. It checks that SQLite seeks each linked turn by ID and each event by
thread, turn and kind, so unrelated turns cannot drive work on the engine's
shared SQLite connection.
`restore_snapshot_lock_test.go` interleaves the actual fresh Registry claim and
generation-interruption notification in a subprocess. The old lock cycle leaves
its Go timeout stack; the parent's private TMPDIR owns all child fixture data.
The cache test verifies that claim preparation is read-only while normal startup
still seeds generation state with one checkpoint lookup and one filtered scan.

```bash
go test -race -count=1 ./internal/history
go test -race ./internal/store -run 'TestCanonicalHistory|TestHistory|TestDurableHistory'
go test -race ./internal/engine -run 'TestHistory|TestProjectHistory|TestOldHistoryQueries|TestDelegatedWorkerQueries|TestExplicitHistory|TestEditingAReport|TestIncidentalHistory|TestLateExplicit|TestEveryStoredEventKind'
go test -race ./internal/server -run 'TestHTTPHistoryReport|TestHistoryMode'
cd frontend
npx vitest run src/components/app/transcript-engine-receipts.test.tsx
ZWAI_E2E_PROJECT_HISTORY=1 ZWAI_E2E_PORT=18828 \
ZWAI_E2E_DATA_DIR=/absolute/private/history-data \
npm run e2e -- --output=/absolute/private/history-output
```

The `history-admission` and `history-receipt` groups exercise bounded
authorization, report selection, receipts and result limits. Run
`go test -race ./internal/history` and the History cases in store, engine and
server. Exercise a real project move with a previously mounted tool, missing
ownership tables, changed markers, a rolled-back edit, invalid TEXT and the
actual broadcast lock between commit and cancellation. Check that the
original marker remains visible only in the committed cancellation case.
The Quality workflow runs the opt-in fixture separately with its own port,
data and output paths. Expand the completed turn's process disclosure before
selecting tool rows. The transient live panel can detach during collapse.

The opt-in Web cases own a loopback provider and exercise schema → actual SQL →
raw peer records → host evidence/proposals → tool rows/SSE/Trace/reload. The real
project-menu entry must create the correct titled conversation, send the flag,
preserve another composer draft and leave global settings unchanged. SQL write
refusal and correction remain covered. In `history_read_guard_test.go`, failed
owner lookups and receipt writes must cancel the query context without
masking storage errors. Successful reads release it after SQL. Both paths
leave the parent context live. Only the menu case is an explicit report;
the ordinary composer cases also read history and must publish the model's own
answer unchanged, with no report protocol, retry or chat card for the
`history_read_started` receipt. `TestEveryStoredEventKindHasAnExplicitDesktopTranscriptDecision`
parses the engine/store sources and fails when a stored event kind has no
explicit decision in `frontend/src/lib/transcript*.ts`; such a kind would
otherwise render its raw text as a chat notice. Each concurrent run needs its own port,
data and output directories. These cases use scripted offline model responses;
they establish integration rather than real-model summarization quality or
native desktop behavior.

For content effect, use the frozen independent synthetic raw sources and rubric
in [project-history evals](../evals/project-history/README.md). The actual model
chooses SQL from the same natural request in both original/candidate arms.
Freeze binary/source/harness/fixture hashes, provider/model and reasoning
condition before the fixed runs; preserve every failed round and cleanup result.
Do not retry unchanged runs until green, alter the rubric, or replace a default
condition's failure with a requested-high result. An application effort field
is not proof of upstream computation.

Audit source selection and every model-written proposal/title/priority against
the originals, including conflicting decisions, exclusions, attribution,
locators and foreign-project interference. Host quotation of a historical
assistant claim is a cited record, not current-state verification. Merely
showing all raw records or passing structured JSON checks cannot satisfy the
semantic task. Citation fidelity does not prove that advice follows from it.
Source coverage/tool receipts are structural observations; keep semantic verdicts
independent and leave them unreviewed until the saved answer/Trace is audited.
Neither offline tests nor a source renderer alone establishes that a configured
model passes this task. No real user history is seeded or read by the harness.

`binary_test.go` builds a normal non-race reader against empty TEXT/BLOB/NULL
and NUL-containing originals. The pinned driver's scalar callback has different
empty-BLOB behavior in that compiler mode; race tests alone did not reveal the
original panic. The collector transports nonempty prefixed bytes and removes
the prefix without recovering away a lost row. Web SQL also reads real empty
source/reasoning/goal fields. The ordinary-worker restart fixture distinguishes
the exact tool-free session briefing protocol from workers: legitimate prompt
growth may cross the existing token threshold without restarting a worker.

## Host verification admission (`F-430`, `C-010`)

`tools/release_host_lease.py` serializes cooperating local release verification
across independent copies using one persistent-inode host/UID/module flock.
Admission additionally samples actual same-user validation PID/birth, working
directory and module under the mutex. Saved owner JSON alone cannot accept an
idle state; active or unknown observations block with bounded queue evidence,
and the observer never terminates another task. This cannot serialize future
manual commands that bypass the protocol; `make test/check` remain unwrapped.
`tools/test_release_host_lease.py` uses unique temporary modules and lock roots,
real competing lock holders and one small owned unittest process. It checks
cross-copy exclusion, stale receipt versus live process, cancellation, PID reuse,
foreign-project exclusion and private evidence.
The waiting-CLI fixture holds the actual inode while a second real Python release
controller waits on it, then samples the current processes and confirms the
holder admits and releases normally; OS inventory selection is limited to the
owned fixture PIDs while identity/cwd/classification reads stay real. A controller
without a heavy worker is not an active-test conflict; manual workers remain
subject to the admission guard. `tools/test_release_verify.py` checks the actual
entry refuses before preflight/heavy commands on host conflict.
These lightweight fixtures do not require a VM, GUI or a full Go/Node suite.

## Release verification tooling (`F-430`, `C-010`, `C-031`)

`test_release_stages` uses a deterministic barrier inside the real pending-latch
publication path to prove a normal owned-stage setup does not falsely reject a
parallel ordinary stage. The actual StageRunner, subprocess, cache and durable
latch execute; only this no-detached-child fixture's OS inventory leaf is empty.
Independent detached-process tests retain their real inventory/cleanup checks.
Additional barriers cover a newly failed setup during input/cache reads;
write failures and `KeyboardInterrupt`/`Cancelled` after pending publication
retain sticky refusal and the original exception, including across a new runner.

The existing release entry exposes `--verify` / `make release-verify` for
candidate-bound, resumable local checks without publication. See
[RELEASE.md](RELEASE.md#local-verification-before-publication) for the commands,
exit statuses, dependency preparation and final-package/native boundaries.
Regression fixtures cover dependency self-links and outside module resolution,
bad core entries, source/lock/toolchain/config changes, changed output trees,
failed receipts, queue/cancellation cleanup and overlapping interval accounting:

```bash
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s tools -p 'test_release_*.py'
PYTHONDONTWRITEBYTECODE=1 PYTHONPATH=tools python3 -m unittest test_native_macos_prepare_login.FrameTargetTests test_native_macos_prepare_login.PrepareLoginTests
```

Ordinary native readiness uses `native_macos_smoke.wait_initial_ready` and the
existing shared deadline for engine identity, real AX window and nonblank pixels.
It does not read a recovery journal. Recovery successor readiness and cold-start
source/launch assertions remain separate scenario contracts. Only explicit
registration/window/content pending observations may be polled; unknown helper
outcomes, identity/permission refusal, failed pixels and business assertions stop
the round. Every native helper attempt retains complete original streams and
timing before parsing, including timeout output. These headless regressions do
not accept an actual guest window or recovery.

The one-shot login preparation accepts `login_target=None`: publish the fresh
before-frame first, then approve its exact SHA and `login_target` in the single
RAM envelope. The target contains `width`, `height`, `password_x`, `password_y`
and `known_us_empty_ci_field: true`; malformed/out-of-frame points refuse input.
An explicit frozen target is only a hint and must be confirmed by that envelope.
Older frame-only login senders now refuse. After-desktop approval carries neither
target nor credential. Credentials remain RAM-only, absent from argv and receipts.

The existing 1500ms offline worker hold is intentional: Steer/wait fixtures need
an observable running worker. This change does not shorten it, add E2E shards,
weaken coverage/race/GUI gates, or create a VM pool. Parallel-stage timing alone
cannot establish a speed gain or VM contention; measure comparable candidates
before changing those policies.

The default offline manager retains collected results across partial waits and
waits only for workers without a current terminal receipt. Known worker IDs
must all be covered before it answers; resumed numbered generations invalidate
older results when a newer numbered tool receipt is observed. Generationless
legacy receipts retain ID-level compatibility, not proof of the current
generation after restoration. A runtime roster supplies identities, never
collection or generation evidence; its System-prefix position is not time order.
Failed or unknown results are
reported as errors and cannot complete an open goal. A generationless unknown-ID
lookup remains an ID-level failure without lowering a known generation or
pretending to collect it. Provider policy tests cover the receipt rules;
`TestOfflineManagerCollectsRealRegistryPartialResults` also exercises the
actual Registry/ADK boundary with a delayed worker and a partial result set.

Create private evidence files with explicit mode `0600` while preserving and
recording the normal compiler/test subprocess umask; a restrictive logging-only
mask must not silently change executable-mode fixtures or be reported as a
product regression without a controlled comparison.
Initial and final smoke screenshots explicitly precreate mode `0600`, then reapply
and verify it after the tool returns (including replacement), without rewriting PNG bytes;
a mode failure is evidence failure and never replaces an earlier command failure.

## Plan scope and approval

`frontend/e2e/plan-approval.spec.ts` replaces the saved plan after a click
and before the HTTP request arrives. Require a conflict, no turn, a refreshed
draft, and one execution only after a new click. Hold and reject a save to
check the editor retains the change without offering execution. The server
test in `plan_saved_draft_test.go` compares the exact Markdown, malformed
requests and the admitted digest. The existing transactional test in
`plan_admission_http_test.go` still covers a save during preparation.

`TestExplicitDeliveryInstructionsReachActualManagersAndPlanningWorkers`
checks the upload path on the wire after switching to planning with a
real attachment. A plan includes no output location. The normal turn
retains the default result location, prioritizes specific paths and
distinguishes machine-readable responses from ordinary Markdown.

`internal/engine/project_plan_memory_test.go` observes the actual manager
and worker model requests, then the first request after Implement. The
planning context keeps project evidence while omitting requests for
unavailable mutations. With capture enabled, only the implementation
request may include it. `internal/tools/planning_catalog_test.go` checks
the complete optional catalog against independent read expectations.
A private-directory probe exercises capture path creation with platform
lookup and command execution disabled. It never captures the display.
`plan_approval_test.go` checks leaving, reopening,
implementation, a later question, a copied cue, a synthetic input label and
recovery on both sides of acceptance. A forced goal block on an offered tool
must never replace a human pause. The durable draft remains available.

`plan_side_effects_test.go` injects actual calls to create an independent
job, cancel a human wait and contact another task. Check the stored schedule
and recipient inbox in both modes. The planning manager must retain discovery
and inbox reads without instructions to send messages or mutate schedules.
A failed mode lookup after admission must stop before manager input.

`plan_worker_restore_test.go` interrupts a live manager and worker at
their HTTP requests, checkpoints them, closes the engine and reopens the
database. Check a forced workspace write after recovery in both modes.
A failed worker mode lookup must still permit panel inspection and leave
the panel list empty after a forced open.

`plan_retry_test.go` and `plan_restore_scope_test.go` compare actual HTTP
requests before and after leaving a failed plan, including a switch while
preparing Retry, the phone hint and a tagged or legacy worker recovered
after the original turn. Cover an independent graph setting in old versions
and a failed history lookup. `internal/store/turn_mode_test.go` checks mode
persistence and indexed transition selection. The opt-in
`transcript-error-retry.spec.ts` loopback suite checks a stale Retry refusal
and continues the same turn after reopening planning. It also checks a
failed implementation before and after changing the draft, then accepts
the new draft explicitly. Run `plan_implementation_retry_test.go` with
`retry_failed_turn_test.go` in the server and `retry_failed_test.go` in
the remote package. Include direct submissions of the old turn ID, even
if the interface would hide Retry. Check initial message identity, legacy
receipts, identical human text and lookup failures.

Run `plan_history_test.go`, `plan_approval_test.go` and `runtime_cues_test.go`
with the store's `plan_input_test.go` and the terminal's `plan_scope_test.go`.
Compare the actual user messages sent during implementation and on the next
question. Exercise explicit and untagged approvals, a verbatim human quote,
an installation failure, decision input, manual and automatic compaction
and the original turn's recovery. Verify the stored text is still present.

`plan_recall_test.go` compares each approved body with an unrelated draft
at manager HTTP, active recovery, and both parked and tagged worker
configuration boundaries. Check that losing the event or changing the
body prevents the first resumed request. Run `turn_mode_test.go` and
`plan_turn_admission_test.go` in the store package for migration, reopen,
atomic refusal, an exact digest and absence from API JSON. Include
`internal/backup` when changing the stored turn fields.

`plan_parked_permissions_test.go` retains a live registry across a human
wake. Check both a resumed worker and a write returned after the human
entered planning, each with a writable control. Inspect tool offers and the
actual file. `tool_offer_test.go` checks direct and streaming calls that
were wrapped before the mode switch and a failed mode read.

`internal/server/plan_tui_http_test.go` sends the terminal request through
the shared engine and observes worker tools. `internal/tui/plan_scope_test.go`
exercises both new and resumed standalone workers at model input and the
one-use approval even when switching models fails. Run both paths.

```bash
go test -race -count=1 -timeout=4m ./internal/engine ./internal/server ./internal/tui ./cmd/zwai -run 'Plan|Draft|Terminal|TUI'
```

## Paused goal replies and runtime provenance (`F-150`, `F-220`, `C-008`, `C-009`)

`internal/engine/goal_cap_receipt_test.go` holds the real `goal_capped` write
with a callback on its private Store. Runtime idle is already observable in
that window; the old quiet-period wait let a human follow-up renew an unpaused
goal's budget and create another automatic turn. Goal-cap fixtures now wait
for the persisted event before testing paused-message behavior. The regression
proves the wait remains blocked until the receipt exists, then checks actual
human admission retains the cap. The callback stays until Store.Close and the
fixture has an explicit title. This changes test synchronization, not the
product's existing distinction between an unpaused goal and a recorded pause.

`internal/engine/goal_paused_schedule_claim_test.go` crosses the real Registry/HTTP boundary for capped, blocked and idle human replies rejected by schedule verification, with and without a durable terminal error receipt. The original pause, reason and auto-turn count must survive with no new goal turn. `internal/store/goal_cap_test.go` also makes an idle pause win inside the cap transaction, after an older snapshot was read. Active pursuit and explicit resume retain the separate three-failure schedule-claim cap.

`goal_test.go` changes the old cap-reset expectation: cap 1 admits a human turn
and one automatic turn; another ordinary message adds only its answer turn.
`goal_paused_message_test.go` and `goal_idle_test.go` cover blocked/idle, explicit
resume, active-pursuit reset, failed replies, Stop and independent wake ownership.
The independent scheduling-claim failure cap follows the same paused-send rule:
ordinary replies retain its cap, automatic count and original failure diagnostic;
Start / HTTP `goal_resume` / phone `resume_goal` explicitly restores pursuit and
resets the budgets.
`prompt_goal_pause_test.go` inspects actual manager HTTP input for the source-bound
human deliverable and checks generic completion-criteria guidance. No incident
request, objective, title or conversation ID is a positive prompt expectation.

`goal_pause_integration_test.go` crosses both PC HTTP send/PATCH and phone RPC
send/resume_goal for capped, blocked and idle. Desktop Playwright keeps the
paused banner and Start after sending/reloading, then observes pursuit after
Start. The browser fixture observes the real read-only history result and
checks goal tool availability before, during and after the pause. Read the
human turn's answer from its own Trace. The turn opening list omits bodies.
Phone tests retain the same projection through send until resume_goal.
`mobile/src/components/goal-mode.test.tsx` checks the explicit localized Goal mode
label and visibility across worker navigation, including completion/clear.
`mobile/e2e/goal-mode.spec.ts` checks the strip in chat, Agents, worker logs and
Outputs in Chinese/English on Chromium and iPhone WebKit, with viewport assertions
and screenshots.
`ordinary_worker_completion_test.go` uses the actual worker/manager boundary:
the same-turn correction is consumed and collection completes, then the real
next StartTurn excludes it and older GoalContinueText. `runtime_cues_test.go`
also captures compact input, retains human quotations and filters session
briefing input; legacy compatibility matches complete known cues only.

```bash
go test -race ./internal/engine ./internal/store ./internal/server ./internal/remote
ZWAI_E2E_GOAL_PAUSE=1 ZWAI_E2E_PORT=18964 ZWAI_E2E_DATA_DIR=/absolute/unique-pause-data \
  npm --prefix frontend run e2e -- goal-pause.spec.ts --output /absolute/unique-pause-output
(cd mobile && ZWAI_MOBILE_E2E_PORT=14196 npm run e2e -- goal-pause.spec.ts --output /absolute/unique-phone-pause-output)
```

Each concurrent run needs its own port, data/output directories and built dist.
The fixtures use loopback HTTP without provider credentials and disposable test
workspaces. They do not read or modify an active user's data directory.

## Phone nested reasoning disclosure (Issue #118, `F-220` / `F-222` / `F-230`, `C-006`)

`mobile/src/components/thread-blocks-reasoning.test.tsx` first reproduces the missing
second disclosure through the real log renderer. It checks live/replay and single
or multiple thoughts, independent block identities, full original text after an
explicit click, retained open/closed choices through deltas and completion, and
answers and tool controls remaining independent. Direct-model and Clients tests
keep their original text assertions after explicitly opening the thought.

`mobile/e2e/reasoning-fold.spec.ts` exercises the packaged phone flow in Chromium
and the iPhone WebKit project. The existing direct-chat wire/reload and generation
interruption cases retain their original reasoning, request-count and recovery
assertions. Reasoning-only groups have no `work-fold`; their one Thought control
starts closed in live and reopened history. Groups containing tools retain the
outer summary and independent thought controls. A live mixed-group ticker may
contain the last reasoning line: inspect the `phone-thought` body and its button
state, rather than asserting that no matching text exists anywhere on screen.

`mobile/e2e/phone-account-mode.spec.ts` waits at two actual streamed Gateway
reasoning frames. It checks shimmer on a short line, horizontal movement on a
long one, reduced motion, and the single disclosure through answer completion.
Packaged iOS uses the loopback [native account fixture](../mobile/README.md#native-account-flow-fixture)
and selects `AppUITests/BindFlowTests/testNativeDirectChatShowsLiveReasoningMarquee`
from `mobile/e2e/ios-gateway-account.swift`. Inspect the short, scrolling, and
finished screenshots with the fixture counters and packaged asset hashes.

Native entry points are `ReasoningFoldTest` in the Android instrumentation tree
and `mobile/e2e/ios-reasoning-fold.swift` with `scripts/ios-layout-fixture.py`.
Use one source-identified public-resource bundle for both private native builds,
real taps to open the thought directly for `history=reasoning-only`, and to open
the process row then the thought for the mixed walkthrough, with actual images plus
read-only DOM/AX evidence for closed/open/closed states. Preserve package hashes,
command exit status and cleanup of only the owned device. Derived Simulator UI
acceptance is not installation of a signed TestFlight IPA or future release-package
acceptance; no new version/build/upload is implied by this source QA.

Run Android with `-e reasoningLocale en` and `-e reasoningLocale zh` separately,
clearing only the owned test app's data between cases. Its screenshots and JSON
are mode `0600` in the target app's internal files; collect them with debug
`run-as` and verify the archive and image bytes rather than relying on `adb`'s
exit status. The bounded passive frame samples retain original images and state:
pixel stability alone can still select an old frame, so review each phase.
For the reasoning-only active-turn fixture, the header running indicator may
animate independently of the transcript. Its Android sampler retains at least
four natural full-screen frames over one second within the original three-second
budget and records whether whole-frame stability was observed. Those samples
require explicit visual acceptance alongside the actual closed/open/closed
interaction and DOM/AX evidence; collecting them never accepts the method by
itself. The mixed completed-work fixture keeps its full-frame stability gate.
For iOS, preserve the common web resources with `IOS_LAYOUT_PRESERVE_PUBLIC=1`,
set `IOS_LAYOUT_LOCALE=en|zh`, and select only the matching
`testEnglishReasoningRequiresItsOwnToggle` or
`testChineseReasoningRequiresItsOwnToggle` method. A fixed-locale fixture cannot
run both methods. Record any native warmup separately; it is not cold-start QA.

## Chat image generation (`F-182` / `C-051`)

Run the `image-recover-*` TLC cases for receipt identity, media substitution,
legacy reads, no replay and reachability. `internal/engine/image_recovery_media_test.go`
exercises orphaned commands and outstanding manager calls with missing, truncated,
replaced and mismatched media. `internal/server/generated_images_test.go` checks
the saved digest and refuses a same-size PNG substitution over HTTP and paired RPC.

`internal/engine/image_generation_http_test.go` exercises an actual Registry
tool call and the direct command. `internal/engine/image_batch_test.go` checks
multiple calls in one response and across responses, verifies the original
bytes per call and covers interrupted batches with mixed outcomes. The restart fixture routes the post-turn
session briefing separately and verifies that the resumed manager receives the
original unknown image receipt without another generation request.
`internal/server/generated_images_test.go`
compares decoded pixel dimensions and original bytes through HTTP and multiple
paired chunks. For the Web UI, build the production frontend first, then run
`ZWAI_E2E_IMAGE_GENERATION=1 npx playwright test` in `frontend/` with an isolated
`ZWAI_E2E_PORT` and output directory. That worker starts an isolated Go engine
and a loopback image gateway. The phone cases are `paired-image-generation.spec.ts`
and `direct-image-generation.spec.ts`; the paired path uses walkthrough RPC
events, and the direct path uses intercepted gateway HTTP. Use native packaged
acceptance for platform window, storage and export integration.

## Chat Completions reasoning fields (`F-170`, `F-230`, `C-009`)

In the manager commentary case a disclosure opened during generation can
stay open after the turn completes. Inspect its actual expanded state and
verify the second thought's text when reopened, including after pagination.

`internal/provider/reasoning_fields_test.go` runs both Generate and Stream through
the configured Eino/SDK HTTP adapter against a keyless loopback fixture. It covers
`reasoning_content`, newer vLLM `reasoning`, absent/empty/null fields and legacy
precedence without duplication. A stream gate withholds the answer until the
consumer receives the reasoning-only delta. Tool arguments, finish reason,
reasoning usage and one original call record must survive unchanged.
These cases pass on the existing adapter; they guard dependency upgrades rather
than introduce another parser. PC E2E checks live thought, original-turn Trace
and reload; phone E2E checks direct chat thought and reload for both fields.
The PC fixture also serves the existing separate `schedule-answer-policy`
classification: only its exact tool-free, non-streaming protocol and the known
scripted assistant candidate receive an empty claim list. Unknown or malformed
requests fail closed. Manager and policy requests each occur once in the
original-turn Trace; full fixture requests and policy results are retained,
and reloading must not add either request.
No real model, provider credentials or native desktop launch is involved.
The native resilience fixture keeps its copied `SCHEDULE_ANSWER_PROMPT` identical
to the Go constant; `test_native_macos_schedule_answer.py` catches protocol drift
over actual loopback HTTP while retaining strict request and candidate validation.

```bash
go test -race ./internal/provider -run TestChatReasoningFieldsSurviveGenerateAndLiveStream -count=1
ZWAI_E2E_REASONING_FIELDS=1 ZWAI_E2E_PORT=14879 ZWAI_E2E_DATA_DIR=.e2e-data-reasoning \
  npm --prefix frontend run e2e -- reasoning-fields.spec.ts --output /absolute/unique-pc-reasoning-output
(cd mobile && ZWAI_MOBILE_E2E_PORT=14874 npm run e2e -- direct-chat-reasoning.spec.ts --output /absolute/unique-phone-reasoning-output)
```

The PC Playwright suite holds one acknowledged, suite-owned TUI presence through
`frontend/e2e/engine-presence.ts`, across browser and failed-worker replacement.
Its handshake is bounded and teardown releases the stream; this does not alter
production idle shutdown or replace its dedicated lifecycle tests. Startup
schedule fixtures declare `kind: "standalone"` explicitly. A refused fixture
request and later idle process exit are separate failures with separate evidence.

## Model-specific thinking controls (#218)

The Go tests exercise the authorized catalog and real model HTTP boundary.
The desktop browser uses a keyless loopback provider with a same-name route
change. The phone covers the paired composer and direct Chat. The cases
verify that a removed choice leaves the draft and saved level intact, and
that an actual response with reasoning text or positive reasoning-token usage
fails after explicit off even when the catalog declared support.

```bash
go test -race -timeout 2m ./internal/config ./internal/provider ./internal/server ./internal/remote \
  -run 'ThinkingOff|Reasoning|Catalog|OfficialProfile'
ZWAI_E2E_MODEL_REASONING=1 ZWAI_E2E_PORT=14879 ZWAI_E2E_DATA_DIR=.e2e-data-model-reasoning \
  npm --prefix frontend run e2e -- model-reasoning.spec.ts --output /absolute/unique-pc-model-reasoning
(cd mobile && ZWAI_MOBILE_E2E_PORT=14874 npm run e2e -- model-refresh.spec.ts direct-chat-reasoning.spec.ts \
  --output /absolute/unique-phone-model-reasoning)
```

The packaged iOS picker case uses the [mobile layout runner](../mobile/README.md#simulators).

## Queued human work after errors (`F-130`, `C-002`, `C-009`)

`internal/engine/followup_after_error_test.go` exercises the actual Engine,
Registry and offline HTTP model boundary. Queue while the first request is
running, exhaust the real first-byte reconnect for a scheduled check, and assert
independent human turns consume FIFO once while the original error, schedule run,
unread result and future wake stay intact. Cover ordinary errors, an empty queue,
Stop, restart and competing manual delivery. Do not broaden automatic goal retry
to make an explicit queue pass, or initialize a fixture as already failed.
`frontend/e2e/api-error.spec.ts` exercises the real composer, loopback model,
queue and reload path with `ZWAI_E2E_MODEL_API_ERROR=1`; each execution owns a
separate port, data directory and output directory.

The encrypted loopback relay fixture in `internal/remote/followup_relay_test.go`
waits for the relay's actual host presence before consuming its one-use offer.
A successful WebSocket upgrade alone does not establish that presence; the wait
is bounded by the fixture context. Repeated real RPC cases cover this setup.

`internal/engine/restore_failures_test.go` drives `Engine.Restore` and the
compatibility `ResumeOrphanedTurns` through a real missing-provider failure
before a healthy offline conversation. Both must return typed failure causes,
retain the original turn error, and continue healthy recovery; the startup
entry also records `engine_restore.phase=failed` rather than a success receipt.

## Long-conversation opening (`F-120`, `F-130`, `C-003`, `C-008`)

Phone opening has its own adapter and must be checked separately from the PC
HTTP path (`F-210`, `F-220`, `C-006`). `snapshot_reads_test.go` checks actual SQL
projection, row counts, current-turn selection and paging past hidden records;
`phone_reads_test.go` checks legacy NULL values, index migration and query plans.
The pending-question test measures the preview after the manager has armed
the real question. It counts actual event reads and checks the observer with
a real preview query. Turn-start replay uses the same event index and runs
before the preview observation.
`watch_open_test.go` checks one encrypted relay request carrying detail and
tail, legacy response shape, combined frame budget and refusal cleanup.
`mobile/src/lib/open-thread.test.ts` checks the single initial watch, legacy-host
fallback and automatic `log` reads when manager separation and phone folding
leave no visible items. Cover filtered empty pages with a descending cursor,
exhaustion, an empty ready's `seq+1` cursor, non-progress termination, live and
seq=0 output during a read, and stale success/error after Back, another thread or
a new opening of the same thread. A turn-end divider, blank bubble or filtered
roster-only answer is not conversation content: waiting tasks must backfill
past these to an actual visible item. Image-only human messages remain content.
Existing visible content must not trigger extra reads. History errors keep ready and are not
retried. `open-thread.test.ts` and `mobile/src/app.test.tsx` cover both orders of
automatic/manual pagination; the App case exercises a manual reply arriving
after automatic advancement, so a late page cannot clear a newer cursor's
`hasMore`. The App tests also cover link ownership. The Chromium/WebKit `mobile/e2e/conversation-open.spec.ts`
must show history without an Earlier tap on initial entry and on Back/reopen.
The backend's raw latest-turn window, event identities and frame-budget tests
remain separate; this client policy does not change them.

Reconnect regression must use production Host admission with a real encrypted
relay, then count outbound frames for a subsequent real engine event. Closing
a fixture's own pumps cannot prove production cleanup. `host_links_test.go`
reconnects one device twice and requires one sender, keeps a second device
independent, verifies old connection callbacks cannot replace new owners and
joins actual watch/catalog work through Stop/Reload. A network write already
entered into pairlink still uses that dependency's existing write deadline;
the test does not claim a total shutdown deadline.

Replay regressions use the real Store with tool bodies much larger than retained
user/assistant text. Assert the query results exclude tool roles and unrelated
event kinds, compare output and `context_chars` with the previous replay, and
measure allocation/time while increasing only tool-body volume. Cover the active
compact watermark, seq-based and legacy-caption steer retraction, already-stored
answers below the watermark, tool-only/empty-message turns, missing manager
answers and mixed ASCII/CJK text. A second replay must not insert another answer.
Keep `ContextUsage` and the next model turn on the same replay entry point.
The differential and decoded-row checks are in
`internal/engine/replay_history_test.go`; Store migration, query-plan, Unicode
whitespace and repair-search regressions are in `internal/store/replay_test.go`.
`internal/engine/replay_history_benchmark_test.go` keeps row counts and retained
text fixed while increasing only tool-body bytes, and compares the filtered
replay with the frozen legacy-semantics reference, including the former two
whole-message and two whole-event reads. The benchmark's answers are already
stored, so missing-answer repair does not change either side during measurement.

Replay indexes are installed by the existing `store.Open` migration for both new
and existing SQLite databases; the migration test must reopen an existing store
with the indexes absent and inspect the resulting query plans. No columns or
manual conversation repair are needed. Frontend regressions hold detail usage,
turns and follow-ups while releasing the tail, then exercise late responses,
navigation and rewind. The UI E2E must show visible tail content with the usage
response still pending, then the unchanged compact meter after it arrives.
The independently delayed open responses are covered by
`frontend/src/store/app-open.test.ts`; `frontend/e2e/thread-open-tail.spec.ts`
checks visible tail content while the detail response remains held.
Opening and terminal turn-list reads share the request generation in
`frontend/src/store/turns-sync.ts`. Regress both response orders: an older
opening response must neither replace nor prevent the newer terminal snapshot.

```bash
go test -race -timeout 25m ./internal/store ./internal/engine
go test ./internal/engine -run '^$' -bench '^BenchmarkReplayHistoryToolBodies$' -benchmem
go test -race -timeout 25m ./...
go vet ./...
(cd frontend && npm run lint && npm test && npm run build)
ZWAI_E2E_PORT=18996 ZWAI_E2E_DATA_DIR=.e2e-data-open-tail \
  npm --prefix frontend run e2e -- thread-open-tail.spec.ts --output /absolute/unique-open-tail-output
make docs-check
```

## Ordinary completion collects delegated work (F-130 / C-019 / C-012)

Phone manager-cap regressions (`F-220`, `C-006`) cross the actual RPC pump and
engine in `internal/remote/iteration_continue_test.go`: Continue starts another
manager generation on the original turn, Stop cancels it, malformed decisions
and non-paused targets refuse, and snapshots preserve explicit false status.
`mobile/src/lib/iteration-limit.test.ts` covers live/history settlement and
snapshot-only pauses. `mobile/e2e/iteration-limit.spec.ts` checks Android-sized
Chromium and iPhone-sized WebKit for English/Chinese controls, reopening,
Continue/Stop and a rejected action followed by retry. A cap event names the
PC setting; continuing removes that sentence, stopping keeps it, and a
snapshot-only pause does not show it. `classification_deferred` stays visible
and actionable. Its recorded reason survives reopening and Stop without
showing either round count or the setting. `frontend/e2e/conversation.spec.ts`
opens Settings → Swarm from the desktop pause and focuses Manager tool
rounds before Stop. These browser fixtures
do not accept an installed native phone package.

Native phone acceptance uses `account-fixture`'s opt-in `/api/cap/start` input
and `/api/cap/state` observer. The actual Eino engine creates the cap; these
controls cannot continue or stop it. Android
`AccountLoginTest/managerCapContinueAndStopUseTheOriginalPCTurn` and iOS
`testNativeManagerCapContinueAndStopUseTheOriginalPCTurn` open and reopen that
PC conversation and press the native Continue/Stop controls through the existing
paired relay. The read-only fixture observer then verifies the original turn's
durable continuation, subsequent manager generation and terminal status.
Each independent cap starts one turn;
any repeated pause after Continue is stopped through the UI before the next
case. The Android account runner adds a separate 120-second cap scope and keeps
the existing scope budgets, with an 840-second complete round default. Final
APK/IPA public-asset identity and each platform's existing cleanup remain
separate requirements.
The iOS fixture preserves the signed IPA's public assets in a private simulator
wrapper; it does not establish installation of that distribution IPA on a
physical iPhone.

PC transcript/store and Worker completion E2E regress the persisted decline,
cleanup, terminal error and late cancelled-finish sequence through live events,
Reload and older pages. The decline JSON must remain available in Trace while
adding no chat card or reviving stopped work. Phone collection regressions inject
the complete lifecycle sequence through its shared live/cold/paged reducer and
MockLink. The real host watcher also forwards the original decline event and
sequence through the shared desktop/phone kind list. The phone reducer already
ignores this internal event, so forwarding it adds no chat card or new fallback;
the terminal status and real worker lifecycle events remain authoritative.
`internal/remote/worker_collection_decline_test.go` crosses the actual engine,
HTTP worker and encrypted phone watcher, then checks ready/log replay and
cursor progress across receipt-only pages without dropping mixed visible pages.

普通回合的续派进度由 `worker_progress_http_test.go` 经真实 Registry、ADK
和 loopback HTTP 验证。上一代真实收取后续派，进度发布时同一回合与下一代
仍在运行。测试覆盖实际收取、Stop、人工插话和重启后同 ID 同代恢复。
`ZWAI_E2E_WORKER_COMPLETION=1` 的 PC 用例禁用历史回填并观察具名
`worker_progress` SSE，确认核对等待出现后消失，随后恢复历史并重开。
手机浏览器用 `api-error.spec.ts` 回放相同候选的等待和成功回执。
`models/lifecycle/WorkerProgress.tla` 检查进度发布与终态收取的边界。

`internal/engine/ordinary_worker_completion_test.go` 使用真实 Registry／ADK／
loopback HTTP：原 worker 请求保持运行，主管提前给出 final，候选正文必须在
live、保存回答和下次模型输入中缺席；纠正后真实 `wait_agents` 收到同一 worker
当前 generation 的结果，才允许正常完成，不能靠取消 worker 或新建替代者通过。
`settlement_http_test.go` 验证查询／Stats 归档之后仍能真实收取已完成结果。
`worker_event_wait_http_test.go` 在真实 Registry／ADK／loopback HTTP 路径
上保持同一个慢 worker 和同一最终结果，比较定时观察与事件等待的实际主管
模型请求数。另验证运行中插话唤醒原回合，下一次模型输入同时收到插话和
仍在运行的原 worker 回执。`wait_agents_test.go` 覆盖已收取结果、消息先到
或后到、显式观察截止以及抢占取消。结果在定时器到期后、读取回执前到达
时，真实收取与回执的 `timed_out` 标志一致。`wait_receipt_http_test.go` 在真实
wait 工具返回后、主管 ADK 接收前安排抢占。下一次真实模型输入收到原插话和
中断回执。即使经过 Stats 清理，之后的 wait 仍能收取同一 worker generation。
`worker-completion.spec.ts` 的事件等待用例检查 Web 页面保持运行，原结果抵达后
进入空闲，重开仍可读。
`internal/engine/worker_completion_replay_test.go` 验证配对调用、worker ID 与 generation，
旧 generation、wait 超时、unknown、错误调用者及孤立回执均不能消耗当前结果。

`internal/engine/worker_completion_budget_test.go` 验证原 turn 的持久化纠正额度及存储失败边界。
首次 `model_retry` reason 为 `workers_uncollected`，携带 `worker_ids`；再次
提前 final 进入带原因的收取暂停，保持同一 running turn 和 worker 请求。
同文件与 `final_answer_only_test.go` 还覆盖 `reasoning_only_final`：人类续额
不清除该收据，且 `FinalAnswerOnly` 在库层对空正文返回 `ErrEmptyFinalAnswer`、
不执行 manager 工具。`visible_final_test.go` 覆盖 Stop／重复收据／已删除 turn
的 claim 拒绝；`visible_final_restore_test.go` 验证已保存可见候选在带
`reasoning_only_final` 收据时恢复后只继续核对、不再请求 manager。
`worker_completion_wake_test.go` 与 `settlement_wait_test.go` 覆盖绑定所有运行
generation 完成后每 turn 至多一次自动唤醒，仍须真实 wait 收取；自动回执不
重置纠正额度，历史 finished 未收取与普通 cap 保持人工暂停，Stop／拒绝和
身份变化不授予自动请求。恢复保留原等待、wait_id 与已消费额度。
Continue 只增加一次尝试；Stop／拒绝取消，重启保持原收取状态、额度和人工暂停。

`worker_accounting_test.go` 使用真实 HTTP 检查跨轮下一请求、停泊空窗、跨轮
单次流、错误／取消和退避，辅助摘要／复核继续归原轮。`worker_lifecycle_identity_test.go`
在实际 session-memory／reviewer 模型输入断言长尾以外的完成身份，独立收取
状态、同 ID 新 generation、checkpoint、cleanup、legacy unknown 及整条预算省略。
`internal/server/model_call_generation_test.go` 将两代请求及旧未知／显式 0、
manager／辅助记录实际落库，再经 `GET /api/trace/:turn` 断言正代次保留、未知
字段省略，且最新 roster 代次不能回填旧请求；同时覆盖 ordinary 轮次与带旧 `nuwa_enabled` 标记的历史轮次。
该 HTTP 契约测试不替代 provider／engine 对真实请求身份来源、退避准入和
流结束归属的验证，也不接受按时间推断缺失代次。
PC `worker-completion.spec.ts` 验证真实 SSE 完成唤醒、候选正文被扣留及刷新重放。
刷新已完成回合后，展开过程可看到自动继续的记录，且不会恢复等待操作。
冷启动分页用例在真实 Stop 收据之后放置一组可见消息，再向上读取，核对收据出现在旧页。
手机 `worker-collection.spec.ts` 验证 EN／ZH 等待、暂停、恢复、停止收取的文案及
重开／Reload；`history=worker-collection` 的 `collection=paused`／`stopped` 只扩展
既有历史夹具，不模拟 live push 或新增手机 Continue 操作。停止使用真实终态形状
`error.err="stopped before collecting worker results"`，必须保持普通提示而非失败／重试
banner。`mock-worker-collection.test.tsx` 通过 MockLink watch 历史及实际 ThreadLog
断言事件、运行状态和本地化呈现；这些 Web／夹具证据不替代签名手机包或真实
Pairlink 全链路验收。remote `OpLog` 回归
保证 Earlier 页不会跳过新的可见暂停原因。
门禁针对主管自然完成；`goal_session_test.go` 的外部 Complete／Block 中途终止与
ReAct 切片耗尽沿原边界收尾，不能因为这类结束新增收取确认卡。
有当前有效 goal／wake 时保留原停泊行为，policy 请求期间撤销最后 owner 后必须
重新执行收取门禁。显式关闭已结束的 worker 可以放弃结果，但回执仍须是
`already_finished:true,cancelled:false`；未知 ID 不得结清任何 worker。
`settlement_test.go` 覆盖旧 finished 无 generation 身份的兼容、旧 running 的
收取义务，以及新 generation 的精确状态、resume、显式 close 与归档淘汰。

```bash
go test -race -timeout 5m . -run 'TestActualWaitCollectsACompletedWorkerAfterStatsPrunesIt'
go test -race -timeout 5m ./internal/engine -run 'TestOrdinaryTurn|TestWorkerCollection'
# 独立端口、数据及输出目录；真实 named SSE、worker HTTP、Trace 和刷新历史。
cd frontend
ZWAI_E2E_WORKER_COMPLETION=1 ZWAI_E2E_PORT=8990 ZWAI_E2E_DATA_DIR=/tmp/zwai-collection-e2e npx playwright test --output=/tmp/zwai-collection-output
```

真实桌面验收继续使用 `ci-macOS` 独立 case 和当前源码／包哈希；普通请求须在
没有 goal／wake 的会话完成真实 spawn／wait／最终答复，保留原 worker 身份、
Trace、窗口截图及完整 cleanup。正常离线脚本的窗口验收不能替代提前 final 的
故障分支回归；生产源码变化后须重新绑定候选，不能复用旧包证据。

## Ordinary goal acceptance and automatic recovery

Run these tests with a local, isolated provider fixture.

```bash
go test -race -count=1 -timeout 8m ./internal/engine -run 'Goal|ModelRetry|WorkerCollection'
go test -race -count=1 -timeout 5m . ./internal/store ./internal/provider ./internal/remote -run 'Goal|PendingChange|ScheduleTitle'
```

- `goal_progress_http_test.go` covers a partial target, discarded conditions,
  local verification failures, a lost progress tool result and a live edit.
  Compare the completion's `progress_seq` with the ready snapshot in its turn.
  `goal_progress_wake_test.go` and the store suite check claimed prompt
  refresh, recadence, manual edits, title ownership and rollback.
- `goal_final_worker_http_test.go` attempts closure with running and finished
  uncollected workers. It checks collection of the same worker, zero polling
  during a wait, steering and Stop at the real manager and worker boundary.
- `goal_outage_http_test.go` and `goal_repetition_http_test.go` exercise
  provider recovery, local side effects, persistent failure and repeated
  results. Count manager requests and inspect the saved reason after pause.
- `TestOrdinaryGoalProgressAndCompletionReachEncryptedWatchAndReopen`
  checks encrypted phone delivery and paged history. Run
  `mobile/e2e/goal-completion.spec.ts` for expandable evidence and completion.
  The PC pause and scheduled suites below also check persistence on reload.

## Trailing goals and verified scheduling reports (F-150 / C-009 / C-012)

Verified `/goal` completion is covered by
`go test -race ./internal/engine -run '^TestGoalVerification'`.
The real Registry and HTTP adapter reproduce early completion with no receipt
and verify refusals for earlier turns, failed commands, workspace overrides,
intervening tool actions and speculative completion in the exec batch.
The completion executor verifies that its own assistant batch contains only
`complete_goal`. A storage fault on that call's asynchronous Trace insert
preserves valid completion when the earlier exec receipt is durable.
A new sibling tool in the completion batch still refuses the proof.
The ordinary goal control uses four manager requests including its evidence
submission. The verified case uses three. Each runs one local command. The keyless
`ZWAI_E2E_GOAL_SCHEDULE=1` browser suite checks the open goal after refusal
and the persisted completion reference after a successful check.
`TestConcurrentGoalModeChangeKeepsPlainGoalCompletable` and
`TestGoalEditReopensObjectiveThatCompletedAfterItsRead` pause a real goal edit
after its original store read, commit a second goal operation, then check
the resulting objective, verification mode and timeline.
`TestGoalVerificationExecRunsTheDeclaredCommandExactly` records the operand
received by a local shell fixture. The ordinary call uses the established
polling rewrite, and the verified check runs the declared command once. Managed
exec coverage also checks that an exact command starts while an unrelated
owned command remains running.

Issue #103 starts from a completed objective and no active thread wake.
Shared fixtures in `internal/slash/testdata/trailing-goal.json` cover ASCII,
CJK/IME slash, whitespace, multiline objectives and literal paths, quotations
and code, including CJK paths ending in `/goal`. Go, PC and phone command
admission use the same cases. `frontend/src/components/app/composer-trailing-goal.test.tsx` checks
Send/Enter, idle/running admission, menu completion and literal drafts. Leading
commands retain their whole argument even when it ends with `/goal`; UI/HTTP
regressions check that a second interpretation cannot rewrite the objective.
`frontend/src/store/app-goal.test.ts` and `app-plan.test.ts` check one complete
command send, acknowledged failure and fixed conversation ownership, including
a running turn or pending ask arriving after the initial idle observation.
Explicit command intent bypasses ordinary question answers and queues; plan
start-turn admission must refuse a newly busy target while a goal update may
retain its pending ask. Bare plan and busy
metadata operations keep their existing behavior.
`frontend/e2e/command-admission.spec.ts` controls actual durable draft and HTTP
admission across idle-to-ask/busy transitions, preserves the original question
and turn, and checks that a rejected plan survives reload. For a goal sent
after switching conversations, verify both target reads and require
`planning_only` on the steer if the target entered planning between reads.
Late send ACK tests in
`frontend/src/store/app-send.test.ts` use only the target conversation's event
sequence across navigation and live/history terminal delivery.
`frontend/e2e/plan.spec.ts`
checks that a literal goal suffix remains the plan argument at the real UI/API
boundary. `internal/engine/slash_command_once_http_test.go` checks the real
Engine/Registry/loopback model input for leading command ownership, internal
continuations and a busy raw steer without resetting its original goal.
Engine and paired-phone tests
exercise actual sends and steering so a successful parse alone cannot accept
goal activation, and program-generated goal updates are not parsed recursively.

`internal/engine/schedule_answer_http_test.go` uses the real Registry and
loopback model adapter to check missing, denied, failed, historical and
cancelled scheduling evidence. It checks both live events and persisted
replay: unsupported scheduling prose must not become an answer. Correction
is bounded to the original turn, and its policy calls remain attributed there.
The classifier extracts claims only; deterministic schedule checks must reject
unsupported scope, current state, cadence or new-arrangement attribution.
`internal/engine/schedule_answer_receipt_http_test.go` drives the actual
Registry and loopback model adapter from `report_schedule(next_in_s)` through
final publication. It copies the real receipt's repeating interval and exact
next-run time, also accepts an omitted time, and checks one-shot, independent
job and wrong-time counterexamples get exactly one correction with structured
`kind:thread` / `cadence_type:every` facts. The correction changes prose without
repeating the rearm. An otherwise valid extracted item without any concrete
schedule ID, cadence or next-run time does not require a plan; nonexistent ID
and cron claims still end with an unpublished final after one correction,
without setting `goal_blocked`.
`internal/engine/schedule_answer_cadence_type_test.go` checks optional
`cadence_type` decoding and matching without inventing a numeric duration:
a concrete reference must match the stated delay/every/cron type even when
seconds are omitted; a type alone is not a concrete schedule reference, and
an invalid type retains malformed-classification handling.
`internal/engine/schedule_receipt_test.go` checks actual manager tool receipts
for thread and independent delay/every/cron plans against their durable rows,
including zero or empty unused fields. Report-only and cancellation receipts
explicitly return `armed_this_turn:false` without arming facts; actual report
rearm returns `cadence_type:every` and the persisted timestamp.
`internal/engine/schedule_answer_confirmation_http_test.go` drives the real
Registry and provider adapter. A quiet rearm followed by an exact receipt
confirmation issues zero schedule-policy requests, while independent report
findings still issue one. Legacy receipts, altered scope and mixed prose go
through classification. A hosted-tool result with a copied receipt body also
needs classification. The test checks that a changed next-run instant
withholds the exact old confirmation and preserves the real rearm and the
original turn's correction budget. HTTP counts agree with the persisted Trace.
`internal/engine/schedule_answer_confirmation_test.go` covers repeated call
IDs with unrelated, malformed and valid invocations, plus repeated result IDs
before and after a successful result. Those receipts retain their legacy
semantic evidence. The HTTP fixture confirms a repeated ID goes through
ordinary classification.
`internal/engine/prompt_schedule_facts_test.go` checks the Waiting/Answering
guidance, exact Scheduled facts and automatic-turn tool restrictions. It also
preserves the previous runtime continuation cue's provenance compatibility.
`internal/engine/schedule_answer_meaning_test.go` exercises nonclaim publication
through Registry/HTTP, including the app-only extraction request, a mixed
answer requiring app-schedule verification and strict decoding of external
items from a classifier that still emits them. Structured classification
requires stance, time and attribution. Nonaffirmative, noncurrent and reported
items cannot require a matching armed plan. In the PC schedule-answer spec,
repeated malformed quotes on both candidates leave a single tool result and
six Trace diagnostics. The fixed publication-failure message appears live and
after reload. The fixtures exercise the protocol and runtime boundary with an
offline provider.

`internal/engine/schedule_answer_model_http_test.go` exercises actual chat
and Gateway Decisions requests for all three Settings choices, disabled
verification, a supported route that fails, malformed probabilities, and
withholding a concrete unsupported claim after decision screening. It checks
the associated calls in the original turn's Trace. Settings API and browser
tests check persisted choices, old-client omission, and retaining the chosen
model when the switch is off. These fixtures verify routing and failure
semantics. Decision-model precision, recall and latency require real-model data.

The [schedule answer admission model](../models/scheduling/ScheduleAnswerAdmission.tla)
runs with `make model-check`. It checks one private candidate and at most one
same-turn correction. The historical switch sends a grounded external polling
observation to local schedule matching. TLC finds both an unnecessary correction
and a second refusal ending in `no_matching_schedule`. Separate switches check
that a mixed answer cannot exempt its local claim, a malformed external item
cannot publish, and changed scheduling evidence cannot be used at commit.
The current model reaches publication for external-only and verified mixed
answers and can publish a corrected mixed answer that drops its unsupported
local claim. With a live owner, healthy storage and fair verification and
commit, an external-only observation eventually publishes.

The model starts at structured extraction. The external item needs a verbatim
witness and passage and may carry no app schedule ID. Only a concrete
current app claim needs the arming flag `new`. TLC checks guard removal on
both sides, and the Go tests exercise this distinction through Registry and
the real model transport. Identifying the operator in prose remains a
semantic model assumption. The Registry/HTTP
tests above cover valid external items, both kinds of mixed answer, and refusal
after one correction. `internal/store/schedule_answer_test.go` covers the
recheck of the selected row under actual SQLite cancellation.

`models/scheduling/ScheduleReportFinal.tla` checks a rejected private report
against a separate final. It reproduces requesting a correction before
checking a valid final and rejects publishing a final without checking it.
The reachability cases cover a verified final after report rejection, a
correction for an unsupported or empty final, a blocking infrastructure
failure and Stop after checking. The model abstracts the final's
classification and schedule evidence to its verdict.
`TestScheduledReportsAreAdmittedIndependentlyOfOtherClaims` exercises the
actual Registry and loopback HTTP boundary, including a final backed by the
report's committed rearm. It checks manager and classifier requests, actual
rearm count, live and stored output, replay and private candidate cleanup.

`internal/engine/schedule_answer_identity_test.go` and
`internal/engine/schedule_answer_identity_boundary_test.go` cover application
scope and the real Registry/HTTP answer boundary (Issue #132). A recurring
thread wake can support an assertion that does not specify a destination;
recurrence alone must not fabricate an independent job. Application scopes
`thread` and `independent` require an exact `scope_quote` within the claim's
passage, and an extracted app ID must occur in that passage.
`schedule_answer_meaning_test.go` and `schedule_answer_http_test.go` exercise
missing and misplaced external scope quotes, including a real HTTP classifier
whose operator witness is elsewhere in the candidate or absent altogether. The HTTP regression refuses a local success claim marked external without a witness. Mixed answers
still validate the local claim's exact quote and match its persisted schedule
and current-turn receipt. An exact ID resolves to its persisted object while an
explicitly incompatible scope still refuses. A concrete claim without an ID or
scope must match exactly one eligible object: multiple matches retain
`no_matching_schedule`, the structural `ambiguous_identity` diagnosis and the
existing single correction. The actual next manager input must ask for an
existing ID or removal of the assertion and forbid scheduling to justify it.
Counterexamples retain unknown IDs, another
conversation's objects, inactive rows, mismatched cadence/time and missing
current-turn receipts as refusals. Decisions screening uses `messages` plus
`now`. `schedule_answer_references_http_test.go` checks that the initial chat
extraction describes only literal evidence and refuses a response that mixes
`quote` with an invented `quote_ref`. The next request indexes the same private
candidate and describes only references, which must resolve against the
original mixed-language Markdown. The real scheduled receipt must still match.
The process fixtures
exercise persisted retry counters across replacement. `schedule_answer_references_test.go`
checks exact text, index limits, cross-message and out-of-range refusals and
legacy responses. Private quotes and source references stay out of public Trace
and correction text.
`internal/engine/goal_schedule_claim_test.go` checks the real Registry/HTTP
path for failed and corrected scheduling claims, automatic goal continuation
and a durable three-failure cap. It keeps `goal_blocked` false, the original
terminal error and empty final intact, and the existing automatic budget.
Before a cap, successful/cancelled/different-error turns and human input during
unpaused pursuit break the streak. Once capped, ordinary human replies retain
the cap, automatic-turn count and original failure diagnostic without granting
more pursuit budget. Explicit Start / HTTP `goal_resume` / phone `resume_goal`
restores pursuit and resets the budgets; goal changes reset the failure budget,
manager reopen does not. Scheduled errors retain future-wake ownership without immediate retry.
`internal/store/goal_cap_test.go` checks atomic cap/reason rollback on failed
reads and writes, deleted owners, changed goals, budget resets and newer turns;
a stale decision cannot pause new human work. Unreadable retry evidence has a
distinct recovery-state cap reason, and failed persistence never grants another
automatic request.
`internal/engine/schedule_answer_timeout_test.go` holds a real loopback
classification response beyond 30 seconds while the configured provider budget
allows it, then checks the original turn completes without a repeated manager
request. It also checks parent cancellation and the configured first-byte
and body-idle timeouts, retaining each failure in the original turn's Trace;
candidate prose stays withheld until classification succeeds.
`internal/engine/schedule_answer_recovery_http_test.go` exercises classifier
service failures through the real loopback adapter, preserving one manager
request, the original candidate/turn, recovery backoff and a single published
answer. A legal HTTP 200 with invalid classification JSON retains
`model_backoff.code:classification_invalid` and the original `candidate_id`,
even though its LLM transport call succeeded. Transient request failures retain
`classification_unavailable`; local storage/configuration failures have distinct
codes. A retry does not repeat the manager/tools or consume the single
same-turn correction for a confirmed unsupported claim. HTTP budget regressions
use the offline loopback provider and temporary persistent stores, never the
reported live conversation, its credentials or its successful schedule.

`internal/engine/schedule_answer_forbidden_http_test.go` checks chat and
Responses refusals, including empty and HTML 403 bodies, explicit filtering,
a 503 that echoes private input, retry timers, cold recovery and Continue.
`internal/engine/schedule_answer_blocked_crash_test.go` drops the backoff
receipt after the deferred row is saved, including a handoff checkpoint whose
pause label is empty. It covers a refusal on the last attempt and verifies
that collected or closed workers allow a blocked turn to end. A pending
worker, an exhausted request budget or a checkpointed scheduled check
with execution evidence still permits Continue.
`schedule_answer_model_http_test.go` checks that a decision HTTP 403 ends an
ordinary turn without pending workers, a public answer or Retry. A 503
still uses the transport retry budget and pauses for Continue.
`frontend/e2e/schedule-answer.spec.ts` checks the live pause, Trace,
reload and Stop against the offline engine and HTTP provider.

`internal/engine/schedule_answer_invalid_budget_http_test.go` drives the real
Registry, HTTP adapter and persistent store. Three malformed HTTP 200 responses
defer once with `detail:"invalid"` and lead to a bounded same-turn rewrite;
alternating unavailable/invalid responses still stop at the sixth attempt with
`detail:"attempts"`. A legal third response after
two invalid ones publishes the original answer once. Both switch directions
reset only the opposite consecutive count. The tests retain the original
manager/tool invocation counts, unchanged committed schedule row and untouched
claim-correction allowance, and check public events, broadcasts, Trace and replay
for withheld prose or decoder fragments. Every invalid structural category is
also exercised through a real HTTP response, rather than only the decoder.

`internal/engine/schedule_answer_scope_recovery_http_test.go` returns a
valid JSON claim with an invalid external scope witness three times after a
real tool call. It checks the unpublished candidate and nested final reason,
the three individual Trace attempts, the tool-free reply's actual receipt,
one live and durable publication, and the original correction allowance.
Stop and steer cancel the live retry timer. The genuine manager cap keeps its
own reason through handoff. `schedule_answer_delivery_test.go` reopens
exhausted ordinary and already-rewritten candidates from the durable store.
It also checks the fixed fallback and refuses model prose marked as a trusted
fallback. This test scope leaves the original quote and scope validation intact.

`internal/provider/isolated_recovery_test.go` crosses the real HTTP adapter:
classification header timeouts use one full request budget with no implicit
reconnect; another model on the same origin remains responsive with no origin
backoff. Classification failure cannot start a cooldown, and success cannot
clear an existing ordinary-request cooldown. Stop cancels the real header wait.
Ordinary request failures retain the existing single-probe gate tests in
`internal/provider/backoff_http_test.go`, `backoff_integration_test.go` and
`backoff_responses_test.go`.

`internal/engine/schedule_answer_deferred_http_test.go` holds an actual worker
HTTP stream while the classifier repeatedly withholds response headers. After
three consecutive failures, the same turn/Registry continues manager work with
that worker and its original tool receipt; the private candidate stays withheld.
A second conversation using another model at the same origin remains usable
before, between and after failures with no model-backoff event. The continued
manager makes a new tool call, and a real handoff preserves that newer checkpoint.
Cold database reopen keeps the durable deferral and resumes user work instead
of classifying the old candidate or replacing new work with its transcript. These are
in-process engine/HTTP regressions, not native-window acceptance.
`internal/store/schedule_answer_deferred_test.go` checks atomic failure-count
and deferred-state persistence, stale/invalid/unowned writes, legacy consumed
budget restoration, private prose retention with only one full transcript,
compaction rollback, and terminal/deletion cleanup. The two persisted
consecutive counts are independently bounded by `attempts`: three unavailable
request failures, three invalid responses, or six total attempts defer the
same candidate. Each kind resets only the other consecutive count, so alternating
failures cannot evade the total limit. These policy constants remain separate
from claim correction and worker watchdogs; no Settings field is added.
`internal/store/schedule_answer_invalid_test.go` covers independent invalid-count
persistence, negative/excess/stale writes, preservation through legacy retry
writes and restoration of already exhausted pending rows without another attempt.
Its `TestLegacyPendingAnswerMigrationPreservesItsUnavailableBudget` removes the
new `classification_invalids` column from a real file-backed database, then
reopens it through normal migration. Existing attempts, unavailable count,
private payload and retry time remain unchanged; the new invalid count reads as
zero and can subsequently be saved independently.
`internal/engine/schedule_answer_deferred_test.go` checks legacy exhausted and
broken-streak budgets for both kinds, backward compatibility with unavailable
receipts without `detail`, storage-read/write refusal, and ordinary turns without
an executable owner: Continue, an already approved pause, queued human steer,
decline and Stop retain their existing semantics without duplicate continuation
or losing an input arriving before pause installation.
Desktop `frontend/src/components/app/backoff-notice.test.tsx` and phone
`mobile/src/lib/transcript-backoff.test.tsx` cover suppression of invalid waits
and invalid-budget deferral in chat and replay. Request-failure and total-attempt
notices remain visible. The event kind and text JSON remain compatible with old
events. `frontend/e2e/schedule-answer.spec.ts` runs the real engine through
three invalid witnesses, checks the delivered reply after reopening history,
and compares the four expanded desktop Trace rows with the Trace API.
The iOS `testCompletedAnswerKeepsInvalidScopeQuoteRetriesOutOfChat` and Android
`completedAnswerKeepsInvalidScopeQuoteRetriesOutOfChat` packaged fixture cases
repeat the mobile transcript check on initial open and reopen.
`internal/engine/schedule_answer_deferred_restore_test.go` crosses real engine
and HTTP boundaries: a restored ordinary pause needs only one human Continue,
and a deferred report retains its actual tool receipt while rejecting an
unexamined manager answer before further authorized work. Old prose stays out
of the next model input, and exhausted candidates do not regain execution.
`internal/engine/schedule_answer_restart_test.go` holds the real corrective
model request across PrepareRestart and cold resume of the same turn. The
persisted correction allowance stays consumed; event writes and budget reads
that fail prevent another model attempt instead of resetting the allowance.

`internal/store/schedule_answer_pending_test.go` checks immutable private
candidate identity, retry-state preservation, stable ordering across all
decisions, running-owner/Stop guards and single admission under concurrent
calls. Event insertion, replay insertion or candidate-decision failure must
roll back all public rows and leave the candidate pending. Empty public prose
still commits acceptance, and a repeated accepted identity returns the explicit
already-admitted error. Thread/project deletion and rewind remove the correct
private candidates transactionally; injected deletion failure rolls back the
owner and private rows, and late writes cannot recreate deleted state.
The same suite injects failures into both terminal turn writes and private
payload clearing: only a successful transaction may discard the full recovery
payload, preserving lightweight accepted/rejected receipts and other turns.
Long-turn storage tests retain only the newest answer transcript, leaving
distinct report receipts intact. New insertion and previous-answer compaction
must roll back together on refusal or an ignored write. Per-turn ordinals
preserve latest-candidate recovery through clock rollback, equal timestamps,
caller-supplied ordinal values and re-saving an existing identity.
The report-recovery query includes the pending/deferred/accepted/rejected states,
another thread and terminal empty-payload receipts; it must not load the
current answer's full transcript while discovering original report calls.

`internal/engine/schedule_answer_restore_test.go` checks latest-candidate
selection, malformed private state, original report-call receipts and worker
restoration without a manager request. Restoring a report result cannot publish
unverified findings or manufacture a result for an unrelated call.
`internal/engine/schedule_answer_recovery_restart_test.go` crosses the actual
PrepareRestart, shutdown, database-close/reopen and orphaned-turn recovery
paths. It checks original turn/candidate/output IDs and retry allowance, a live
worker restored under its original identity, and accepted publication followed
by a failed terminal write. Recovery cannot generate another manager request
or duplicate a saved answer. The actual handoff checkpoint must not contain
the withheld candidate before the replacement resumes.
`internal/engine/schedule_answer_checkpoint_test.go` checks the stored and live
checkpoint omit normal and raw Responses prose while preserving accepted
history, tools and reasoning without mutating the private original.
These cases rebuild engines inside the Go test
process; they do not by themselves establish executable-process or native UI
acceptance.
`cmd/zwai/schedule_answer_process_test.go` adds the OS-process boundary: the
real headless engine entry point records a private candidate and classifier
failure, the test verifies its owned lease/PID and SIGKILLs that child, then a
different engine PID reopens the same private data. It checks actual SSE and
Trace retain the original turn/candidate/output identity, with no repeated
manager call or duplicate answer after the local classifier recovers.
`TestClassifierBudgetsSurviveRealEngineCrashFromOnlyBackoffEvents` records two
unavailable or invalid failures, kills and joins the owned engine, clears both
private counters and verifies they read back as zero before replacement. The
new process restores the consecutive count only from durable `model_backoff`
receipts and defers on the third failure, once, with the matching closed limit
`detail`. The unavailable case removes event `detail` to exercise old receipts.
No manager replay, extra claim correction or private-prose publication is
permitted. These are headless engine acceptance cases, separate from a native
desktop-window case.
`TestUpgradeDeferredScheduleAnswerPublishesItsFirstReplacement` in
`cmd/zwai/schedule_answer_upgrade_process_test.go` uses two real engine
processes and a loopback Responses endpoint. It takes the original pause from
a pre-rewrite build (`bb153596`), after three invalid scope quotes, and verifies
that handoff records its old candidate marker alongside reasoning and raw
Responses output. The replacement must run once without tools, retain that
reasoning, and publish its verified answer once on the original turn.
For this API-only case, `go build -trimpath` keeps the historical binary from
discovering its checkout and rebuilding its frontend. Run with the absolute
paths of the two built engine binaries:

```sh
ZWAI_DEFERRED_SCHEDULE_OLD_BINARY=/absolute/historical-zwai \
ZWAI_DEFERRED_SCHEDULE_NEW_BINARY=/absolute/candidate-zwai \
go test -race -timeout 2m ./cmd/zwai -run '^TestUpgradeDeferredScheduleAnswerPublishesItsFirstReplacement$' -count=1
```

`internal/engine/report_admission_test.go` checks actual manager tools retain
their original receipt/candidate IDs, defer findings verification until the
manager boundary and avoid repeating committed rearms. A blocked model request
does not hold the global goal/wake lock.
Its report-save fault cases distinguish an already committed rearm/cancel from
findings-only or unchanged actions: storage refusal cannot publish findings or
invite repeating a change that already committed. This receipt does not accept
the unobserved crash window before the private save.
`internal/engine/schedule_report_isolation_http_test.go` checks separate report
candidate decisions through the real Registry/HTTP boundary. Valid findings
appear in both live events and durable replay even if the final answer fails.
Two earlier reports with concrete false claims cannot hide a later valid
report; the false findings stay private. Durable schedule state and an update
audit prove that multiple findings with the same interval commit a single
rearm. Repeating an unsupported claim still uses the existing correction
allowance and cannot publish it.

`models/scheduling/ScheduledReportLoop.tla` covers one successful sequence
of single-report batches at one interval. Faults restore call-ID-only
admission, sliding deadlines and unbounded manager requests. The witnesses
reach verification with a duplicate and with four distinct findings.
`internal/engine/schedule_report_loop_http_test.go` and
`internal/engine/schedule_report_loop_boundary_test.go` exercise the real
Registry, ADK and HTTP provider adapter. They count manager requests,
private decisions, verification calls, public reports and SQL cadence
updates. The tests cover Chat Completions and Responses (including raw
reasoning and function output), independent jobs, thread wakes, fresh and
replayed call IDs, quiet and varying findings, parallel calls, the iteration
limit, a ticker just before and at the acknowledged instant, a new check,
handoff, malformed receipts, steering, mixed tools, refusal and cancellation.
Stop during a blocked report verification must cancel the HTTP request
without publishing the private finding or requesting the manager again.
`ZWAI_E2E_SCHEDULE_QUIET_TRANSCRIPT=1` also runs the repeated-report case
in `frontend/e2e/schedule-quiet-transcript.spec.ts`. A real read precedes
two report calls. The test checks both receipts, one verified finding, the
original deadline, live display and the expanded cold-history tool groups.

`models/scheduling/ScheduledReportBacklog.tla` checks the two-call upgrade
boundary, including fault cases for a lost receipt, repeated publication
and combining different actions or separate inspections.
`internal/engine/schedule_report_backlog_test.go` adds real store and
classifier cases for rollback, steering, evidence loss, rejection, exhausted
retry budgets and independently retried rows. The restart test repeats a
finding both immediately and after a new observation.

For cross-version verification set `ZWAI_REPORT_LOOP_OLD_BINARY` to an
engine built before the guard (tested with `c6c6c79c`) and
`ZWAI_REPORT_LOOP_NEW_BINARY` to the replacement, then run
`go test -race -count=1 -timeout 3m ./cmd/zwai -run '^TestReportLoopAcrossUpgrade$'`.
The local provider holds the original manager after 256 identical reports.
The new process must retain the check, every receipt and the acknowledged
deadline, accept a repeated call under a new ID and verify and publish once.
The test covers reports with and without a requested cadence, using a
private data directory and distinct executables for each handoff.

`internal/engine/schedule_answer_steer_test.go` injects human steering after
classification at the final ownership read. The superseded answer stays out
of subsequent model input, and steering does not consume a previously used
claim-correction allowance. Its HTTP case also steers during the actual pending
classifier request: that request is cancelled, identical later answer text has
a distinct output/candidate identity, and only the new verified output publishes.
`internal/engine/schedule_answer_steer_ownership_test.go` blocks real attachment
hydration across a turn/Registry replacement and verifies the stale steer is
refused without delivering to either owner; empty busy-turn input is also refused.

`frontend/e2e/schedule-answer.spec.ts` uses its isolated loopback fixture to
exercise unsupported claims through the three-failure goal cap, separate
correction-request and terminal-error rows, reload, and 503/429 classification
failures followed by a response delayed beyond 30 seconds, named live backoff
events, the original manager/tool request
counts, actual scheduling facts and replay after reload. Candidate waits carry
`scope:schedule_answer` and appear with answer-verification copy, without an
origin cooldown notice; the normal API-error suite checks `scope:origin` and
opaque cooldown IDs through actual HTTP and Trace. Its Stop case keeps
the fixture alive past the pending retry time and checks no delayed request
escapes cancellation. The case retains screenshots and original-turn Trace;
its offline HTTP model does not call an external provider.

`frontend/src/components/app/transcript-schedule-claim.test.tsx`,
`frontend/src/lib/schedule-claim-notice.test.ts` and
`mobile/src/lib/transcript-schedule-claim.test.ts` check the correction notice
and Chinese display without exposing internal JSON or claiming a wait exists.
`frontend/src/components/app/backoff-notice.test.tsx` checks the desktop/Web
expand/collapse control, language switching, immutable caller aggregation,
zero-duration callers on an existing notice, cold replay and rewind. Unknown
and private payloads stay out of the explanation. `frontend/e2e/api-error.spec.ts`
opens live real HTTP cooldown details with the keyboard and verifies manager
attribution live and after reload. After a turn ends, the API error and
schedule-answer cases open the elapsed-time row before checking earlier waits.

`frontend/src/lib/transcript-backoff.test.ts` and
`mobile/src/lib/transcript-backoff.test.tsx` check one origin notice across roles
and turns per cooldown ID, separate candidates/deferral, zero-delay probe
suppression and replay without inventing classifier workers. The phone's
`mobile/e2e/api-error.spec.ts` drives Chinese/English history and reload on
Chrome and iPhone WebKit using `mobile/src/lib/mock-backoff.ts`; it checks the
actual rendered notices without candidate IDs/JSON. This MockLink case verifies
phone projection, not an engine/database outage or a packaged native app.
Packaged native projection uses Android `BackoffNoticeTest` in
`mobile/android/app/src/androidTest/java/com/lubyruffy/zwai/BackoffNoticeTest.java`
and `mobile/e2e/ios-backoff-notice.swift` through the isolated iOS layout
fixture. Set `IOS_LAYOUT_PHONE_MODE=local` and select the `answer-backoff`
history for the paired transcript. Both inspect distinct invalid-response and
request-failure notices, one row per cooldown, hidden
zero-duration probe waits, absence of classifier workers, and Back/reopen.
Retain screenshots and accessibility observations. Android records the installed
APK and public asset hashes; iOS release acceptance compares the simulator's
public assets with the final signed IPA and records the architecture and test
bootstrap differences separately. These fixtures do not replace real engine
HTTP, cancellation or process-replacement tests.
The desktop component checks distinct notice/error rows in live and history
projections; the terminal error says the final was withheld and does not imply
verification is still running.
`internal/remote/schedule_answer_paging_test.go` exercises actual phone
Earlier requests for all visible retry reasons and invisible/invalid envelopes,
so a correction-only page is retained without trapping paging on an empty row.
`internal/engine/schedule_answer_responses_test.go` checks the real Responses
adapter: rejected prose is absent from raw `responses_output` replay while
function calls and encrypted reasoning survive. Stop admission tests hold the
actual lock ordering after `user_stop_requested` commits; the answer cannot
publish during that gap. Store tests check the same-turn stop receipt, exact
schedule snapshots and rollback of answer events plus replay messages.

Goal commands are text-only. `internal/remote/slash_goal_attachment_test.go`
and `internal/engine/slash_attachment_test.go` reject mixed image/file inputs
before goal mutation, including busy sends and steering.
`mobile/src/components/composer-goal-refusal.test.tsx` checks that a refused
send preserves the original draft and decodable PNG/file bytes for correction
and resubmission through the actual phone client.

Issue #111 checks quotations before command wrapping. The phone imports the
pure `frontend/src/lib/slash-core.ts` parser; `frontend/src/lib/slash.ts` keeps
the existing desktop exports and localization. The actual Composer tests in
`mobile/src/components/composer-quoted-command.test.tsx` cover Send/Steer/form
submission, prefix/trailing and CJK commands, the shared Go corpus, local alert,
unchanged text/quotes/File selection and no submit/steer callback. They also
cover ordinary quoted requests, unknown names, paths, URLs and literal markers
so a quotation does not become a blanket command ban.
`mobile/e2e/quoted-goal.spec.ts` selects real transcript text, attempts a quoted
goal, verifies the visible refusal and preserved draft, then removes the quote
and explicitly submits the original command. It runs in both the phone and
`iphone-layout` WebKit projects. This offline host E2E accepts that UI boundary,
not a newly configured engine goal or packaged native iOS/Android behavior;
existing real Engine/Pairlink command tests remain the goal-semantic evidence.
Never unwrap `<user_request>` or drop selected context to turn the refusal into
an apparent success. Attachment-only goal refusal retains its existing path.

Packaged native entry points for the same quoted-command boundary are
`mobile/e2e/ios-quoted-command.swift` and
`mobile/android/app/src/androidTest/java/com/lubyruffy/zwai/QuotedCommandTest.java`.
For iOS, first build/copy the current phone assets through the existing offline
fixture flow. From `mobile`, select an explicitly owned simulator UDID in
`IOS_LAYOUT_SIMULATOR`, create the disposable layout fixture, and replace only
that fixture's test file:

```bash
ios_quoted_fixture="$(IOS_LAYOUT_QUERY='/?mock=1&tick=0' python3 scripts/ios-layout-fixture.py)"
cp e2e/ios-quoted-command.swift "$ios_quoted_fixture/mobile/ios/App/AppUITests/BindFlowTests.swift"
xcodebuild -project "$ios_quoted_fixture/mobile/ios/App/App.xcodeproj" \
  -scheme App -configuration Debug \
  -destination "platform=iOS Simulator,id=$IOS_LAYOUT_SIMULATOR" \
  -derivedDataPath "$ios_quoted_fixture/DerivedData" CODE_SIGNING_ALLOWED=NO \
  -only-testing:AppUITests/BindFlowTests -parallel-testing-enabled NO \
  -resultBundlePath "$ios_quoted_fixture/quoted-command.xcresult" test
```

Do not replace the checkout's `AppUITests/BindFlowTests.swift`. Android reuses
the disposable offline APK/test-APK flow below, with an owned headless emulator
and explicit `android_test_device`. Run each method separately, stopping only
the owned fixture app between methods so WebView/AX state cannot leak:

```bash
for quoted_method in quotedGoalKeepsDraftUntilQuoteIsRemoved ordinaryQuotedMessageStillSends; do
  adb -s "$android_test_device" shell am force-stop com.lubyruffy.zwai
  adb -s "$android_test_device" shell am instrument -w \
    -e class "com.lubyruffy.zwai.QuotedCommandTest#$quoted_method" \
    com.lubyruffy.zwai.test/androidx.test.runner.AndroidJUnitRunner
done
```

Both cases must reach the actual packaged screen, use the system long-press
selection and Add to chat action, and verify the quoted-goal refusal with the
original text/quotation retained and no new message bubble. After removing the
quotation, submit the complete original command once; also verify an ordinary
quoted message still sends with its quotation. Count only actual transcript
messages: a textarea's nested accessibility StaticText is not a sent bubble.
Retain exact source/target and test-package hashes, action/DOM/accessibility
evidence, screenshots, result/exit status and owned-device cleanup. MockLink
does not prove an engine goal was stored in SQLite.

A DOM alert or native action acknowledgement does not prove visible rendering.
Synchronize the WebView's presented frame with a bounded wait inside the same
case deadline before capturing the refusal; inspect the actual screenshot for
the visible message. Preserve the original stale-frame screenshot and failure
separately. Do not repeat Send or other product input to repair capture evidence,
and do not claim native visual acceptance from DOM/AX state alone.

The PC and phone trailing-goal E2E specs exercise a completed objective followed
by a new suffix command. The scheduling admission browser regression runs with:

```bash
cd frontend
ZWAI_E2E_SCHEDULE_ANSWER=1 ZWAI_E2E_PORT=19306 ZWAI_E2E_DATA_DIR=.e2e-data-answer npm run e2e -- --output=/tmp/zwai-answer-e2e
```

`frontend/e2e/schedule-answer.spec.ts` blocks history reads until the actual
named `model_retry` SSE subscription paints the notice, then releases a real
successful `schedule_wake` call. It verifies the saved schedule, paired tool
receipt, Trace and reload without the rejected prose. Each concurrent run
must choose its own port, data directory and output directory. The normal
origin-wait and phone-projection cases can run separately with:

```bash
ZWAI_E2E_MODEL_API_ERROR=1 ZWAI_E2E_PORT=19307 ZWAI_E2E_DATA_DIR=/tmp/zwai-api-isolated \
  npm --prefix frontend run e2e -- --output=/tmp/zwai-api-evidence
ZWAI_MOBILE_E2E_PORT=14307 npm --prefix mobile run e2e -- api-error.spec.ts \
  --output=/tmp/zwai-phone-api-evidence
```

Each Vite preview owns its built dist until exit; do not rebuild that directory
while serving a case. Native acceptance uses an identified candidate in an isolated `ci-macOS`
case; Web E2E or successful SSH access does not accept the native window.

## Generation interruption and recovery (Issue #95 / C-035)

`TestInterruptCancelsButKeepsWork` uses the real loopback HTTP adapter with
a first chunk delayed beyond the former 120ms test assumption. It waits for
this turn's nonempty live reasoning delta while that generation remains open,
checks that the same thought is not yet stored, then interrupts it. The stored
thought must retain the live `message_id` and exact text, and a later turn must
still complete. A fixed startup sleep or an already-persisted event cannot
establish this partial-output retention boundary.

The generation and worker lifetimes are independent. `generation_test.go`
checks per-output identity for cancellation, deadline, transport failure and
output limits, with normal empty completion as a negative control.
`generation_source_completion_test.go` delays a UI copy after the actual source
has ended. A clean EOF belongs only to that generation; later cancellation
cannot erase its call, while source errors, truncated calls and cancellation
before EOF retain their original failure semantics. The next generation cannot
reuse the preceding generation's completion fact.
`internal/engine/restart_ask_publication_test.go` holds only the identified UI
callback while the actual ADK Ask waiter is armed. It checks the real tool
context ID before durable call publication, then checkpoints, cancels, releases
publication and reopens the Store. The original Ask must remain unanswered until
its original ID is answered. Empty-ID producer previews are forwarded, and the
final-call gate is a control for the earlier preview gate.
`internal/engine/generation_test.go` checks original-turn attribution across
manager checks, cold recovery and already-completed output exclusion.
Deletion regressions hold a real worker callback across conversation/project
deletion, then release it: no cache or orphaned lifecycle event may reappear.
Test both callback/delete orders and preserve cache state when deletion fails.
Inject an events-query failure while the owner read still succeeds: the old
output must not be recorded in the current manager turn. Once reads recover,
the original-turn attribution must be reconstructed from durable events.
`internal/engine/generation_http_test.go` crosses the real keyless loopback
HTTP adapter, including shutdown versus planned handoff and a late Stop that
must retain the original failure cause. Partial-tool coverage must assert the
actual executor is never called with truncated invalid arguments; observing
only UI notifications misses ADK's independently consumed stream.
`internal/remote/generation_test.go` checks the real paired push/watch path,
including tiny text budgets that retain structured cause/recovery.
Inspect the original turn with `zwai trace <turn>` or
`GET /api/trace/:turn`; lifecycle rows must not become worker completion,
spawn receipts, human input or completion attention.

`TestResumedWorkerHTTPRejectionRetainsItsInvocationIdentity` completes a real
loopback HTTP worker and resumes it under the same ID. The second provider
request rejects before stream admission. Its stored start and interruption
retain generation 2 alongside the provider call record, while the first
successful output retains generation 1 and a distinct output ID.
The Generation adapter tests cover non-streaming completion and pre-drain
cancellation. `WorkerGenerationReceipts.tla` models both worker invocations
and the adapter, pending and drained terminals. Its fault switches restore the
omitted start or terminal identity. The model tracks receipt attribution within
one admitted invocation.

Opt-in reasoning-only output recovery is tested through the actual Registry,
ADK and loopback model HTTP path. `output_recovery_run_join_http_test.go` pauses
this Registry's original AfterModel writer before SetHistory: the NoJoin RED is
an injected scheduling interleaving, not a claimed natural occurrence. The
per-Registry observer defaults to nil and tests clear it after joining the
writer, so the ordinary package suite needs no private overlay.
`generation_recovery_system_http_test.go` preserves additional system messages,
including equal text and prepended constraints in their exact order.
`internal/engine/output_limit_midturn_http_test.go` and
`internal/engine/output_limit_midturn_boundary_http_test.go` cover a committed
non-idempotent tool effect, original background PID/session and worker identity,
second cap, zero quota, partial tools, storage refusal, Stop, actual cold
Engine/Store reopen and the unchanged effort of a resumed turn. Initial worker
generation events whose old metadata omitted the worker generation remain
unknown; real snapshots and identified spawn/finish receipts prove retention.
`generation_recovery_test.go` checks independent tool/multimodal/Extra copies,
large integer types, unavailable opaque/cyclic input and no JSON/YAML snapshot
serialization. The existing first-generation/default-off cases remain.

`generation_recovery_late_aftermodel_http_test.go` additionally exercises a real
ADK AfterModel callback that returns a distinct error after the UI has observed
the capped output. Registry must join that callback and retain the original
typed output-limit cause, generation identity and recovery input. This is an
additional targeted execution with unchanged production bytes, rather than a
claim that every test ran in one invocation.


The generation recovery protocol is registered in `tools/model_check.py` and
`make model-check` alongside the existing models. Run its current safety case,
NoJoin counterexample and recovery/cancellation/second-cap witnesses with:

```bash
python3 tools/model_check.py generation-recovery-current generation-recovery-no-join generation-recovery-reach-recovery generation-recovery-reach-cancel-after-claim generation-recovery-reach-second-cap
```

A targeted loopback/race run is useful while iterating; it does not replace the
required final whole-repository race check or measured model evaluation. Tests
must assert the actual recovery request's model, effort, output limit, original
call IDs and request budget; synthetic helper calls alone do not prove them.

The PC manager recovery case reloads with the normal message view. That view
can keep the entire answer and its tool results on the first page even for
a small event limit. The fresh client requests raw two-event pages and
checks the original tool receipt is absent from the first page, appears on
an older page, and still represents a single effect in the workspace.

PC and phone generation reducer/component tests cover closure of old thinking,
reason/recovery retention, an independent new stream, late deltas, reversed
history/live arrival and unknown legacy causes. Replaying a stored event must
not reapply its state or notification side effects. Closing a partial
`tool_call_delta` must not complete a tool already executing.

```bash
go test -race -timeout 25m ./...
go vet ./...
(cd frontend && npm run lint && npm test && npm run build)
(cd mobile && npm run lint && npm test && npm run build)
ZWAI_E2E_GENERATION_INTERRUPTION=1 ZWAI_E2E_PORT=18995 ZWAI_E2E_DATA_DIR=.e2e-data-generation \
  npm --prefix frontend run e2e -- generation-interruption.spec.ts --output /absolute/unique-generation-output
(cd mobile && ZWAI_MOBILE_E2E_PORT=14195 npm run e2e -- generation-interruption.spec.ts --output /absolute/unique-phone-output)
make docs-check
```

On a busy machine the complete frontend unit suite can use
`npm test -- --maxWorkers=4 --minWorkers=1`. Sidebar drag fixtures use one fixed
timestamp for every item; creating each timestamp from the wall clock can
change the initial sort before the drag assertion. Keep the first failed
output when diagnosing scheduling-sensitive loader tests; a later green run
alone does not establish the original cause.

The desktop opt-in fixture controls real HTTP streams: partial thought,
output-limit interruption, same-worker resume, a distinct new thought and
reload. Assert the visible cause/recovery, closed old thought and absence of a
false worker failure. Keep the business-red trace separately from build or
artifact failures. Each browser run owns its server port, data and output.

The same opt-in file also covers manager mid-turn output recovery. Its keyless
HTTP fixture performs one real exec append/read effect, caps a later
reasoning-only generation, then permits one recovery in the original turn with
unchanged high effort and a 16,384-token output limit. It checks the interrupted
output's cause, a distinct later generation, the final answer and the original
tool evidence through live, reloaded and fresh-client paginated history. The
fresh client uses actual server pages and does not restart the engine. Auxiliary
memory is disabled for this UI fixture; the case restores its models, swarm,
memory and UI settings, server locale and browser storage before closing its
provider.

Phone native acceptance uses the disposable iOS fixture below with
`IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=generation-interruption'`, copies
`mobile/e2e/ios-generation-interruption.swift` into its private test target and
selects `AppUITests/BindFlowTests/testInterruptedGenerationRetainsReasonAndRunningWorkerAfterReopen`.
Android packages the same offline query into a disposable native tree and runs
`com.lubyruffy.zwai.GenerationInterruptionTest#interruptedGenerationRetainsReasonAndRunningWorkerAfterReopen`.
Both navigate the actual Agents controls, inspect the retained cause and
recovery, check the worker remains active and reopen its detail. Android also
reads the reached WebView DOM to assert the old thought has no animation.
Retain screenshots/accessibility, build/test exit status, source/asset hashes
and exact simulator/emulator cleanup. Desktop native checks still run only
inside `ci-macOS` through the isolated case lifecycle below.
The generation scenario is `tools/native_generation_interruption.py`, using
the keyless HTTP fixture and the VM-only accessibility helper in
`tools/native_generation_interruption_fixture.py` and
`tools/native_generation_interruption_ax.m`. Compile the helper in the guest
and pass it as `--ax` within a fresh `native_macos_case.py` case. Assertions
cover the actual window, same-worker recovery and absence of a false failure;
the runner's process success by itself is insufficient.

## Paired-phone project sidebar sync (`F-225`, `C-006`)

`TestPhoneProjectSaveChangesDesktopSidebarRevision` runs the phone project RPC
and the PC meta and listing endpoints against the same engine. The project
browser spec starts with an open sidebar and checks that an empty project
created through the shared HTTP write path appears without page navigation.
Project store tests cover a failed fetch, an unchanged revision and both
arrival orders for a sidebar read racing a local create.

## PC timeout settings from a phone (`F-170`, `F-220`, `C-006`, `C-009`)

`internal/config/timeouts_test.go` checks the one-hour new worker default,
retained positive legacy values, detached snapshots, concurrent latest-state
patches and failed-save isolation. `internal/remote/timeouts_test.go` checks
narrow RPC serialization, secret exclusion, strict validation, atomic rejection,
frame budgeting and a reply bound to the saved candidate. The desktop settings
round trips in `internal/server/timeout_settings_test.go` must preserve omitted
worker/first-byte/idle fields and unrelated provider options.
`internal/config/timeout_contract_test.go` regresses a 120-second first-byte
value alongside a two-second idle value, including the phone compatibility
field. It also mutates nested cloud-tool maps and typed lists in snapshots and
aborted updates, asserting unchanged live values and preserved integer precision
under the existing `C-030` tool-options contract.

`internal/remote/timeout_adapter_test.go` crosses the real phone RPC handler,
atomic save and provider-cache invalidation into both loopback Chat Completions
and Responses adapters. With idle set to one second and first-byte raised from
one to three seconds, a response delayed 1.1 seconds must succeed in exactly one
HTTP request. The Responses case must retain its configured cloud tool and
protocol; checking the DTO alone cannot accept runtime application.

`internal/engine/timeout_settings_test.go` checks real loopback first-byte
failure through stored turn/Trace text, runtime application only after a saved
candidate, current context budgets during saves, and reviewer-anchor fallbacks.
`timeout_settings_test.go` checks real context deadlines for current and future
worker lifetimes. Keep the three-failure watchdog and restart regressions;
saving a timeout cannot reset those counts or resume a paused task. Provider
adapter tests must include a first-byte wait longer than stream idle, since
matching values cannot prove the two budgets remain independent.
`internal/engine/timeout_worker_ownership_test.go` reads the actual worker owner
while timeout saves replace the swarm settings, asserting the same goal owner
under `-race`. Run it with the existing ownership, parked-worker and handoff
regressions after changing snapshot reads in `worker_ownership.go` or
`restart_parked.go`; a timeout-only setter test cannot cover those readers.

`frontend/src/lib/settings-persist-delta.test.ts` covers provider-ID matching,
stale local drafts after phone edits, explicit timeout edits, failed writes and
queued reverts. `frontend/e2e/settings-timeout-concurrency.spec.ts` changes PC
timeouts through the real API while Settings stays open, edits an unrelated
field and verifies both saved values survive. The real HTTP regression in
`internal/server/model_catalog_refresh_test.go` also blocks upstream discovery
while another request saves timeouts or disables the provider, then verifies
the final configuration. `TestCatalogRefreshRefusesPartialApplyOnDiscoveryFailure`
probes two enabled providers where one returns a catalog and the other fails,
and asserts neither catalog is written.

The real LOCAL account browser fixture covers disabling the only personal
provider, model refresh with zero upstream requests while it is disabled,
reloading the historical selection and re-enabling the provider. Use a private
port and output directory.

```bash
make frontend
cd frontend
ZWAI_E2E_PROVIDER_VISIBILITY=1 ZWAI_E2E_PORT=8926 npx playwright test provider-visibility.spec.ts --output /tmp/zwai-provider-visibility
```

Phone hook/sheet tests cover loading, edited-field patches, invalid seconds,
retry, old-host feedback and stale link/generation callbacks.
`mobile/e2e/pc-timeouts.spec.ts` exercises save/reopen, read/write failures,
Back during a pending save and empty provider lists in Chromium/WebKit. Closing
a pending save cannot claim cancellation; reopening must reload the PC. The
phone-direct provider configuration stays separate. Run from the repository root:

```bash
go test -race ./internal/config ./internal/provider ./internal/remote ./internal/server ./internal/engine
go test -race -timeout 25m ./...
(cd frontend && npm test -- settings-persist.test.ts settings-persist-delta.test.ts settings-dialog.test.tsx)
(cd frontend && npm run lint && npm run build)
(cd frontend && npm run e2e -- settings-timeout-concurrency.spec.ts --output /absolute/unique-frontend-output)
(cd mobile && npm test)
(cd mobile && npm run lint && npm run build)
(cd mobile && npm run e2e -- pc-timeouts.spec.ts --output /absolute/unique-mobile-output)
```

Each concurrent browser run also needs its own server port and private data
where applicable; use the existing runner options below. These are validation
commands and expected assertions, not a statement that this candidate passed.
Native phone acceptance must focus numeric inputs in the packaged app, save,
dismiss the keyboard, reopen and inspect the displayed PC values and local
old-host feedback. Retain screenshots/accessibility evidence bound to source
and web asset hashes. Android Back must close the sheet before root navigation,
and its affected native bundle must compile. Desktop native behavior uses only
the isolated `ci-macOS` lifecycle below, with process/data cleanup before the
next case; browser E2E does not accept that native result.

Remote login and pairing HTTP tests change the Gateway URL, auth mode and
enabled flag together through `Config.Update`. The desktop pairing service can
read the same configuration immediately after the test harness starts.

## Native desktop isolation (F-430 / C-031)

Run `python3 -B -m unittest discover -s tools -p 'test_native_macos_ready.py'`
for managed boot, login geometry, launch permissions, host pressure and
smoke ordering. For real acceptance use the [managed session](NATIVE_TESTING_FAST_PATH.md#managed-mac-session)
and a fresh native plan. Check the boot and connection observations, console
and display readbacks, both capacity logs, smoke cleanup and the requested
campaign receipts. Repeat with the identical plan to test offline replay.
A changed adapter, reference image or archive needs a fresh evidence path.

The headless recovery handshake allows three seconds for a real child to
launch and send a ready frame. A mismatched PID must fail identity validation.
Only the silent child should hit the 600 ms deadline. Both rejected children
must be reaped. Focus and quit fixtures publish each child PID by renaming
a complete file in the private case directory. A polling parent must never
interpret a newly created empty file as a different PID. Production recovery
deadlines are unchanged.

The headless process fixtures wait for their readiness marker within a bounded
five-second interval, inside a ten-second test scenario budget. They do not
assume a separately launched process is ready in one second. The success fixture
deliberately delays initialization to regress that race; native case deadlines
and cleanup assertions remain separate.

Recorded guest acceptance: [2026-10-21 native isolation evidence](diagnostics/native-isolation-20261021.md). It binds a frozen candidate, precise legacy cleanup, serial real-window cases and host foreground observations; it is not latest-main or release acceptance.

The first-byte budget regression counts attempts at the real client transport
boundary, not the server handler's scheduling. Its handler is deliberately held
until the client finishes both 30 ms waits; the original transport error and
configured budget must survive. This prevents a delayed handler from reporting
fewer attempts than the client actually made. See
`internal/provider/first_byte_test.go`; no provider runtime budget is changed.

A native case reports `scenario timeout` only for its actual scenario deadline.
A process-inventory command timeout retains its own command, limit and original
streams before cleanup. Inventory failure still cancels and waits for directly held
child processes; it cannot declare unknown descendants gone.
The incomplete-cleanup latch and private data remain until a fresh complete
inventory and fault cleanup prove exit. A failed runner's surviving scenario
may write later evidence; those files do not make the failed round pass.

The SIGKILL fault-cleanup regression owns a private process namespace. Its
listing seam queries the real held PIDs with `ps -p`; the actual parser, process
identities, durable fault receipt, STOP/KILL/CONT and exit checks still run.
An unrelated full-machine inventory failure cannot prevent this cleanup test
from reaching its injection. Assertion failures retain the runner's complete
receipt and evidence before temporary state is removed. This test accepts
cleanup behavior, not the production collector's completeness: production keeps
its full inventory, five-second command deadline and unknown-process refusal.
See `tools/test_native_macos_fault_cleanup.py` and the separate collector tests
in `tools/test_native_macos_resilience_fault.py`.

Saved-input acceptance reads the persisted draft twice, including unchanged
attachment bytes and the current native composer value. Healthy-save copy is
optional; changed text/state/files/native values on the later read still refuse.
A binary-stream timeout fixture first witnesses its child's completed writes,
then starts the short communicate deadline. Slow process startup cannot stand
in for lost output; the original failing run remains separate evidence.

The actual parent launcher sends the private handoff before coordinating focus
for its owned successor within the same deadline. Registration observations do
not activate; the final native main-thread action rechecks the parent window,
foreground, child kernel birth/executable/native identity and cancellation. On
macOS 14 and later it yields permission then requests cooperative activation;
older systems make one targeted request from the parent. App switches, hidden or
minimized windows, a separate native modal window and late queued work refuse
activation. Genuine pixel readiness, child exit or caller cancellation cancels
and joins the observation owner without blocking the original Ready receipt.
`internal/desktop/recovery_focus_test.go` tests the actual coordinator and
`tools/test_native_macos_recovery_focus.py` compiles its Objective-C entry with
SDK seams. `cmd/zwai/desktop_recovery_focus_test.go` preserves spec-before-focus ordering,
cancellation and the real ready/commit/committed protocol. Neither opens a host
window. Bounded native diagnostics retain refusal/request results and sampled
identities; unsampled facts remain unknown. A request result cannot accept
recovery: native fault acceptance still requires fresh product readiness and
commit evidence before QA may activate the successor. No focus phase is added
to the recovery journal/API or used to extend the deadline. Focus observation
errors retain a safe warning and leave the original Ready/exit/context outcome
in control. The exit regression reaps a real child, delays publication of its
actual Wait/EOF results, then exercises the real kernel identity refusal before
releasing those results; observation failure cannot turn user close into retry.

`go test -race ./internal/desktop` runs the injected JavaScript in Node to
check double-frame timing, location notifications and document epochs. Separate
controller tests exercise repeated successful captures, `snapshot_error`,
`snapshot_mismatch` and `presentation_blank` through the existing recovery budget.
The Darwin tests pass synthetic images through the CoreGraphics adapter at
five backing widths, replay a prior image and check a fresh edge above flat
and transparent bodies with no window sample.
`frontend/e2e/root-overscroll.spec.ts` runs fresh challenges with CSS zoom and
dialogs, reads challenge pairs from page screenshots, checks focus and the
absence of a corner block, and verifies root overscroll and
Settings scrolling in a simulated Mac desktop shell. Browser tests cannot
verify native trackpad elasticity, WebKit capture or successor activation.

Native macOS acceptance runs in the UTM **ci-macOS** guest. The user's host
desktop may already be running zwai; do not launch or focus another desktop
app there, replace its cache bundle, change its engine/data, or bring UTM,
Finder, a browser or a simulator to the foreground for a test. Builds and
headless unit/browser tests may run on the host. Use background guest control
(SSH when available) and guest-side screenshots/accessibility. An unavailable
guest is a pending native check, never permission to test on the host.

### Case-owned preparation and finite power handoff (Issue #94)

The Python API `main(argv=None, *, prepare=None)` supports an internal callback,
not an extra CLI mode. The runner first holds its real case lock, saves an
incomplete cleanup receipt, creates private directories and a `ProcessScope`,
then calls `prepare(lock, receipt, environment, processes, scope, work_deadline)`.
Return `None` or `CasePreparation(before_launch, handoff)`. `before_launch()`
runs immediately before App Popen; `handoff(scenario, deadline)` runs after the
actual scenario starts. Neither callback may allocate a fresh work budget.
A process-local monotonic value is not a portable deadline: the guest Python
3.9 producer and child were measured with different monotonic origins. Shared
work expiry is a single conservative projection of the original local budget
onto system `CLOCK_MONOTONIC_RAW`; frames also retain their wall expiry. A
receiver maps the original remaining time once to its local monotonic clock. Later checks read the same expiry, never allocate another TTL.

`native_macos_case_power.make_prepare` registers its finite setup bridge in the
original process list before invoking the login/admission callback. The scenario
calls `start_setup_hold` at entry and publishes its actual birth and assertion
owner. The driver independently checks that owner's PID, birth, executable,
direct parent and three IOPM assertions, reaps its bridge, then publishes the
handoff commit. No ACK, malformed/partial ACK, a changed identity or cancellation
fails the case and follows the original cleanup. For an idle observation, start
the measured `-d -i` owner, prove its two assertions with no `UserIsActive`, and
call `release_setup_hold` before recording t0. Power is never login evidence.

`native_macos_prepare_login.make_before_app` creates a callback which returns
a final admission closure after Root approves the desktop. Power retains that
closure for `CasePreparation.before_launch`; preliminary approval cannot replace
this final check. The callback binds the original runner/case,
source/package, exact helper/client bytes and current session. The caller must
also verify the complete candidate inputs. The actor publishes current PNG and
ready receipts under `prepare-login/`. Root must inspect each current image:
only a strict locked result plus a ci/US/empty-password frame permits the one
input; a missing SDK flag stays unknown and does not load a credential. The
actor checks the sender's exact kernel/argv, case marker and birth. The pinned
client checks the case-root inode, actor/server identity, source and relative
socket, prints READY, then accepts one memory stdin payload within the original
eight seconds. A new desktop frame and approval are mandatory after input;
raw locked=true always refuses. Both approvals expire at the original capture
plus 60 seconds, checked again at final App publication. No password is written,
hashed, logged or put in argv/environment. Login source is read by explicit
interpreters; a LaunchServices executable entry still needs its own mode check.

HOST regressions exercise the actual runner main, real flock, real headless
children and sockets, cancellation/partial input/ACK and preparation cleanup.
The preparation fixture publishes complete readiness JSON by atomically renaming
a temporary file from the same directory.
The typed-hook shape test alone injects an inventory of its registered real
children and a failing ambient inventory; hook validation cannot depend on an
unrelated host PID. Actor, detached-child and unknown-inventory cleanup tests
retain their real process-discovery and fail-closed boundaries.
OS leaves are replaced only for headless tests. Run:

```bash
python3 -B -m unittest discover -s tools -p 'test_native_macos_case*.py'
python3 -B -m unittest discover -s tools -p 'test_native_macos_prepare_login.py'
swiftc -typecheck tools/native_macos_prepare_login.swift
```

These checks do not demonstrate a guest login, window, fault recovery or release.

### Access evidence and maintenance exclusion (Issue #97)

Run the host preflight with the provisioned private profile and a new evidence
directory; it needs no repeated address or credential entry:

```bash
python3 tools/native_macos_access.py --profile /absolute/private/access.json --evidence /absolute/private/new-access-check
python3 tools/native_macos_access.py --profile /absolute/private/access.json --evidence /absolute/private/new-dhcp-check --repair-network
```

The profile must belong to the current user and exclude group/other permissions
(normally mode `0600`). It contains references, not passwords:

| Fields | Meaning |
|---|---|
| `vm_id`, `vm_name`, `mac`, `user`, `uid`, `interface` | Selected VM/account and exact Ethernet identity |
| `identity_file`, `known_hosts`, `host_key_alias` | Existing SSH key path and pinned host-key identity |
| `shared_host_root`, `shared_guest_root` | Absolute host/guest views of the same shared directory |

The default preflight freezes the guest probe source and writes diagnostics,
without changing network/service/VM state. It discovers candidate addresses
from DHCP leases for the selected MAC, checks their actual routes, and avoids
SSH to an old address routed through a proxy. SSH uses batch mode, the explicit
key and strict pinned host checking. A failed SSH probe falls back to newly
identified shared-queue requests, including nested queue roots. Replies must
match request/session, frozen source and guest identity; local monotonic waits
bound the attempt without treating guest/host clock differences as expiry.
The probe sends the complete, ordered peer-root inventory as one JSON
argument. The guest bootstrap validates and expands it before inspection or
DHCP renewal. The queue still refuses requests beyond 64 arguments or
65,536 bytes as written, without dropping peers to fit.

Exit `0` means a target control channel was verified; shared control can be
available while guest networking remains down. Exit `3` means control is
unverified or requested repair did not converge; exit `2` is a profile, protocol
or probe failure. `--repair-network` requires a fresh queue and verified current
peer inventory, then requests one guarded guest DHCP renewal. SSH-only access
does not fabricate a queue claim for maintenance. Repair succeeds only after a
new pinned SSH/identity probe also succeeds; `guest_renewed_host_unverified`
retains exit `3`. The CLI never reboots the VM. A suggested rebuild still needs
actual exclusive maintenance ownership covering that separately authorized action.

Host evidence includes `source.json`, `host.json`, `queue.json`, `guest.json`,
`observation.json` and `decision.json`. Before publishing each request, a
`request-<id>.json` stores its queue/ID/timeout without the nonce. `repair.json`
retains the real request identity and outcome; a successful guest renewal also
creates an `after/` preflight. Deadline expiry leaves `outcome_unknown` and
`cancellation=unconfirmed`; removing this caller's pending request cannot prove
it never ran and does not authorize an automatic retry.

`tools/native_macos_access_state.py` classifies a strict current-probe observation;
it does not run commands. Host VM-interface presence and an old IP's route are
separate from the selected guest's identity, carrier, IPv4, default route and
sshd loaded/disabled state. A loaded on-demand sshd without a current listener
is not a disabled service. An unsupported `utmctl exec` result is retained as a
reason rather than retried as progress. A shared queue needs a newly identified
read-only request and matching response; old `ready.json` and cross-host wall
clock subtraction cannot prove that channel current or expired. Classification
always retains `native_acceptance=pending`.

An already enabled guest Screen Sharing service can provide a separate operator
recovery path through a pinned SSH tunnel when host desktop automation is
unavailable. Use normal existing-account authentication, recheck the expected
console user, VM identity and current unlocked state, and reap only the owned
tunnel afterward. This does not authorize enabling a service or changing TCC
or lock policy. It is not implemented by the access CLI; SSH or authentication
success alone still cannot accept guest unlock or native-window behavior.

`tools/native_macos_access_guest.py` exposes `inspect`, `renew-dhcp` and
`hold-maintenance`. Each checks Darwin, the ci-macOS hostname, expected UID,
hypervisor and the explicitly selected Ethernet MAC before use. `inspect` reads
the selected service, carrier/IP/default route, SSH socket and service state;
its `host_connectivity=unverified` is deliberate.
Its fresh process inventory supplies `current_peer_roots` and controller/child
PIDs without argv or nonces. Historical roots remain diagnostic candidates;
they leave the current maintenance inventory only after controller death and
their recorded effects/children are verified. Missing or ambiguous inventory is
`null` and blocks repair. A normal historical stop acknowledgement does not
weaken the current guard's strict completed-command check.

```text
python3 tools/native_macos_access_guest.py inspect --expected-uid <uid> --expected-mac <mac> --interface <interface> --evidence <new-directory>
```

Maintenance additionally requires `--own-queue-root`, `--request-id` and each
current `--peer-queue-root` (repeatable). The exact own claim must exist and its
root must be among those checked. Only that claim is exempt; another claim needs
a matching id/nonce, `status=exited` and integer exit code before it is considered
finished. Both maintenance modes take the existing native-case lock inode with
nonblocking exclusive flock and require a complete previous cleanup with no
remaining owned PIDs; they leave its receipt unchanged.

`renew-dhcp` only operates on one matching enabled service already using DHCP.
It runs `sudo -n ipconfig set <interface> DHCP` once under that lock, then rechecks
bounded network snapshots. It does not cycle interfaces or reboot.
`needs_host_recovery` exits 3 and preserves that the guest network remains down;
a successful renewal still leaves host connectivity to a separate SSH probe.
Evidence includes `identity.json`, `network-before.json`, `dhcp-command.json`,
`network-after.json` and `result.json`; refusals use `failure.json`. An existing
evidence directory is refused without writing into it.

`hold-maintenance` additionally needs an own `--token` and a positive `--ttl` up
to 180 seconds. It keeps the same flock, checks peer claims while holding it,
and writes `maintenance-ready.json` with actual ownership, identity, heartbeat
and guest monotonic timing. Only a matching private release token or bounded
expiry ends the hold; `maintenance-finished.json` records lock release. A host
performing an already authorized VM action must keep actual ownership through
that action. A classifier's `restart_admitted=true`, or a lock acquired and
released during a probe, cannot substitute for this hold. Neither helper
reboots the VM or accepts application-window behavior.

The state tests cover stale probes, unsupported backend fallback, separate
network/service/authentication failures, strict input and privacy boundaries.
The guest tests include actual two-process contention between maintenance and
the native runner's `case_lock`, wrong and correct release tokens, TTL release,
peer refusal and a single targeted DHCP attempt.

```bash
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s tools -p 'test_native_macos_access*.py'
```

#### Host NetworkSharing/PF stall

Issue #97 observed the correct guest MAC with inactive Ethernet, no IPv4 or
default route, working local SSH service, and no host `bridge100`/`vmenet`
interface. VM and UTM restarts did not repair it. Repeated samples of the
identified `/usr/libexec/InternetSharing` process showed `PFUserDeleteRules`
waiting on synchronous XPC. These combined observations located the current
failure in host sharing; an old address routed through a VPN alone cannot do
so. Do not blindly disable the VPN, repeat restarts or reinstall the guest.

For the same evidenced failure, an authorized operator/Agent can use this
bounded maintenance procedure while preserving the peer exclusion above:

1. Retain fresh interface/route/guest identity evidence, the exact sharing
   daemon's process identity and repeated bounded samples. Inspect PF status,
   complete filter/NAT/anchor policy and reference owners before any change;
   an empty state table is insufficient. A pfd exit status of 3 is not proof
   of a signal crash or a documented Apple exit-code contract.
2. If that daemon needs replacement, recheck its exact PID and executable,
   attempt graceful termination with a bounded wait, and escalate only for
   that still-identified process. Never kill by process name, change SIP or
   alter another VM's ownership. In this recovery, replacing the stalled
   daemon alone still left the new process waiting.
3. Only after checking the policy impact, `sudo pfctl -E` can acquire a private
   temporary enable reference. It enables existing PF policy even without
   changing rules. Retain the returned reference privately; recheck sharing
   interfaces, the target MAC/address/route and strict pinned SSH.
4. Inspect `sudo pfctl -s References` for independent system ownership, then
   release only this maintenance reference with `sudo pfctl -X <own-reference>`.
   Recheck owners, network and pinned SSH after release; releasing the last
   reference can stop PF. Never use `-d`, `-F` or `-f` for this cleanup, release
   another owner's reference, or manually start pfd.

This recovery produced `bridge100`/`vmenet` and verified pinned SSH after the
temporary reference was acquired; pfd retained its own reference after the
maintenance reference was released. It needed no further VM cold restart,
rule changes or persistent host service. The actual access CLI returned
`access_available`, `control_channel=ssh`, and `native_acceptance=pending`.
That result proves this access recovery, not future zero-reference startup
or native-window behavior. The CLI collects evidence and supports only the
guarded guest DHCP operation; it does not automate this host procedure.

[Apple container #2275](https://github.com/apple/container/issues/2275) and
[UTM #7951](https://github.com/utmapp/UTM/issues/7951) contain related user
reproductions in the official repositories, not an Apple-confirmed fix.
Check the installed `pfctl(8)`/`pfd(8)` manuals for the current host; `-E`,
`-X` and `-s References` respectively acquire, release and inspect enable
references. Preserve local stacks, maintenance and release receipts, then
run the access preflight again before resuming the separate native case.

Inside the guest, run one scenario at a time:

```bash
python3 tools/native_macos_case.py \
  --app /absolute/candidate/zwai.app \
  --evidence /absolute/private/new-case-evidence \
  --timeout 50 --budget 60 -- /absolute/scenarios/check-native-window.sh
```

### Daily native round: 60 seconds including cleanup

For one or more rounds on the same frozen ZIP, prefer the
[host batch workflow](NATIVE_TESTING_FAST_PATH.md#mac-日常冒烟批量入口).
The guest service runs the same case command serially. Count only separate
case IDs with matching executable, screenshot, Trace, successful assertion
and cleanup receipts. Count admission failures and time spent waiting for
resources separately. A failed batch cannot accept a release.

Measured acceptance: [2026-10-22 three serial native rounds](diagnostics/native-minute-20261022.md),
14.50 / 12.30 / 12.06 seconds including cleanup and independent checks, bound to
the recorded application and harness inputs.

With the identified candidate, prepare the direct Accessibility helper once on
macOS (host builds are safe; this command opens no window):

```bash
make native-smoke-prepare
```

Transfer the helper and its adjacent JSON receipt with the tracked harness
sources, retaining the same `tools/` and `bin/` layout. With `ci-macOS` already
running and those prepared inputs present, run the offline smoke scenario in
the guest:

```bash
make native-smoke APP=/absolute/candidate/zwai.app EVIDENCE=/absolute/private/new-round
```

The Make entry uses `native_macos_smoke.py --case` and checks the prepared
helper's identity and the current invocation's control prerequisites under the
existing case lock, before allocating state, copying or launching the app.
The noninteractive probe reads Accessibility/screen-capture permission and the
current console user/login/lock observations; it never requests permission or
performs input. `native-preflight.json` retains the helper identity, case,
command, deadline, raw streams and classified blockers. Its maximum five seconds
come from the same round budget. A timeout retains its original streams in the
runner timeout receipt and cannot become a scenario timeout. A blocked probe
leaves the previous cleanup latch unchanged and launches nothing.
An absent lock flag remains unknown; `ready_for_attempt` still requires the
existing real window, pixels and behavior checks. This result describes only
the actual invocation: an SSH denial does not reject an authorized Terminal
route. Each invocation probes afresh; a failure should first resolve its
recorded prerequisite or use the existing authorized route rather than repeat
the same expensive case. `tools/test_native_macos_smoke_preflight.py` exercises
the actual CLI/runner wiring, refusal before copy/launch, budgets, failure
evidence and the compiled helper preflight with headless OS seams. These offline
tests do not accept a real guest or installer.

The typed smoke fixture is one complete sentence containing the current case
nonce. An unfinished trailing label can create macOS's
`NSAutocorrectionSuggestion` windows and leave the exact draft behind the
existing multiple-window refusal. Keep the strict window and draft checks;
do not dismiss unknown windows, change input settings or relax the round budget
to accept that state. The run-level regression preserves one fill, exact draft
readback and one Send, and refuses both honest and incorrectly ready AX-one /
CG-three snapshots. A corrected fixture still needs a fresh native round.

This single command replaces separate manual preparation, API polling, window
inspection and cleanup steps. It uses fresh case state, waits for actual
readiness and completion rather than fixed startup sleeps, verifies a real
offline worker/tool run and Trace, inspects the native window through direct
Accessibility calls, and saves its PID-owned window screenshot. The helper
binds the WebView to this case's origin, desktop shell and PID; input must read
back exactly and the unique Send control must be enabled before it is pressed.
This avoids one System Events request per AX attribute. Missing accessibility/screenshot access
is a failed native check. HTTP success alone does not accept the window.
The scenario verifies the helper's source, build arguments and binary hash from
its preparation receipt; missing or stale inputs fail without cold compilation.
Bundle identity compares existing paths with `Path.resolve(strict=True)`: Darwin
aliases such as `/var` and `/private/var` are accepted only when they resolve to
the same directory. Missing or different bundles fail; origin, case and PID
checks remain exact. Before checking a helper's exit code, JSON or identity,
`smoke-native-last.json` saves its raw stdout, stderr and return code alongside
the requested bundle, origin, PID and action, including failed responses.
AX children are traversed as a graph using `CFEqual` identity: revisiting one
element does not create another composer or Send control. The helper counts all
visits, including empty nodes and repeated edges, toward its 5000-visit bound;
new nodes beyond depth 45 still fail. A genuine limit stops traversal and fails
the case rather than accepting an incomplete set of controls.

Smoke snapshot/fill/Send and resilience snapshot/fill/press/select-thread
validate a nonempty candidate's actual AX element type, `AXWindow` role and
owner PID before raising or traversing that window or requesting input. Its
strong lifetime covers the entire action. A proxy,
unknown read/type or wrong PID is a refusal, including during snapshot; no
window mutation is permitted before this boundary. The smoke helper's empty
window snapshot still reports not ready and cannot permit fill or Send.
Engine/API presence can precede `NSRunningApplication` registration. After the
kernel case guard, only `snapshot` may return `registration_pending:true` and
`ready:false` for a missing native application or unavailable same-PID bundle
URL/path. This returns before activation or AX access. `bundle` and
`requested_bundle` then echo the requested target; `case_verified:false` and
`bundle_verified:false` explicitly withhold native identity acceptance.
The existing `wait_window` polls within its original shared deadline and runs
the strict window assertions only when ready. Fill/Send, a wrong NS PID or a
nonempty wrong bundle remain immediate nonzero refusals. Regress these branches
through the actual C main, plus pending-to-window, deadline exhaustion and
identity-error/cancellation propagation through the actual Python caller.
Registration pending is distinct from a registered app whose AX window list is
still empty. The formal smoke snapshot requests one guarded application
activation even for that empty list, while keeping `ready:false` and performing
no raise, fill or Send. Reuse `tools/native_macos_smoke.py`'s `wait_window`;
do not prepend a read-only AX-nonempty polling gate that prevents the formal
activation path from running. The existing shared deadline includes each helper
call and poll; a successful fresh window observation remains mandatory.
`tools/test_native_macos_activation.py` checks the actual C zero-window caller's
single activation and absence of window input. `tools/test_native_macos_smoke.py`
checks registered empty-window responses followed by a valid ready response through
the actual `wait_window`/`native_snapshot` boundary without resetting that deadline.
These protect existing formal behavior; they do not establish why a particular
guest returned an empty AX list or accept its native window.

The resilience helper must serialize `button_ready` as a JSON boolean. The
attachment menu waits for an explicit `true` before pressing Add files. Check
both `true` and `false` by identity on the compiled helper's snapshot output.
Python equality also accepts the numbers 1 and 0, which can hide a stalled wait.

Initial readiness additionally exercises `wait_initial_ready` → `wait_window` →
`native_snapshot` → `observed_command` through the real Python caller. Only an
empty initial snapshot with a completed, fully recorded `api_error` for
`AXRole` or `AXWindows` at `-25204`, or an invalid `AXTitle` reference at
`-25202`, may be reacquired in the same deadline. Any scroll evidence
refuses reacquisition. Discard the entire incomplete tree before reading a
new one. Never reuse a stale title or a partial graph.
The pending reason and retained incomplete-observation receipt identify the
failed attribute; neither the helper's activation policy nor the deadline changes.
A failed partial graph is never
passed to window/input checks. Regress continuous failures, exact current-call
evidence mismatch, duplicate controls in the fresh graph, identity/permission/
inventory/evidence failures, noninitial/result snapshots and input failures in
`tools/test_native_macos_initial_observation.py`. These Python caller tests use OS
and clock seams and do not compile helpers or accept native UI. The new module
uses an independent `unittest.TestCase`; importing the old TestCase class or
inheriting its tests would duplicate SDK executions during discovery.

After the durable offline Trace and workspace checks, the ordinary smoke
samples the original case window before its first result AX traversal. Compare
validated PNG image chunks across at most five samples, separated by 450 ms
within the existing scenario deadline. This only paces observation during
repaint. Matching frames cannot prove the answer, and a continuously animated
window still requires the normal AX, geometry, content and final screenshot
checks. An AX failure during the result check remains terminal. See
`tools/test_native_macos_result_frames.py`.

The actual Objective-C helper retains Role/Children read errors instead of
treating an unknown subtree as an empty leaf. Explicit Children NoValue or
Unsupported remains a known leaf. The same helper-process SystemWide two-second
message default covers descendant references without changing other processes,
TCC or the original whole-case budget. Actual SDK/activation/graph regressions
in `tools/test_native_macos_activation.py` and the three SDK methods in
`tools/test_native_macos_smoke.py` require a real host-validation window; the
whole smoke module is not a Python-only command. SDK compilation, these seams
and later real guest/package acceptance remain separate evidence.
`tools/test_native_macos_ax_read_main.py` additionally includes the complete
helper main with OS seams: process-default timeout setup/check/release precedes
remote reads, a failed setup stops, and descendant Role/Children read failures
retain their key/status and refuse before focus, keyboard events or Press.
Known-leaf NoValue/Unsupported remains accepted. Its old-source RED must compile
and fail behavior assertions; compilation errors are setup failures, not RED.

Every resilience helper invocation saves a unique
`native-actions/<id>/receipt.json` before JSON parsing or raising a shortened
terminal error. The receipt retains the original command, case/PID, execution
timing, requested deadline and actual exit/exception, with independent base64
streams and explicit missing/empty types. Failed receipt storage cannot replace
an existing command error; a successful command without its required receipt
refuses acceptance. `tools/test_native_macos_native_evidence.py` runs the actual
caller across success, long refusal output, malformed JSON, timeout and storage
failure; legacy choose-file receipt paths remain compatible.

Automatic replacement acceptance reads the successor's current session,
generation, engine and fresh renderer-ready event before QA activation. Activating
an unready successor could unpause its health controller and manufacture the
evidence being tested. `tools/test_native_macos_resilience_phases.py` regresses a
helper that would create ready only when the test activates it; that helper must
never be called until the product has supplied its own ready event.

An extra same-PID window must be identified before changing a QA setup or window
selection. Size, empty title and floating layer alone cannot identify an input
accessory. Preserve its actual AX role/subrole, identifier, children and native
pixels. A confirmed Caps Lock indicator can be corrected in the isolated guest
under the case exclusion lock; verify actual modifier readback and fresh pixels.
Per-event CG flags and a successful asynchronous setter alone do not establish
that Caps Lock is off. Navigation also needs page-specific arrival controls:
main-page tabs can themselves be radio buttons. Use the actual Settings/Search
and Back/Close controls when keyboard delivery is not independently established.
Window resizing requires stable AX/CG size readback and matching screenshot
dimensions at the screen's backing scale; a successful AX setter only confirms
the request. An unreachable requested size remains a failed assertion until the
screen constraints and a new attainable target are explicitly established.

The resilience helper's application-only `activate` command uses only
`NSRunningApplication`, without AX window lookup or raise. Its activation-only
result is not a window receipt: subsequent snapshot/input still requires a
fresh positively identified window and actual pixels. The file-panel path has
its own independent scan and acceptance rules below.

Recovery activation keeps the original `ZWAI_NATIVE_APP` case anchor rather
than replacing it with a caller-supplied successor path. The helper derives the
bundle from the kernel executable, accepts the original or the same case's
home/Library/Caches/zwai/desktop-recovery-*/zwai.app with its 16-hex session
file, and hashes both actual core files before requesting activation. With no
proof, their full SHA-256 values must match. Product `WriteMacApp` rewrites
Info/icon and re-signs its copy, so equal raw core bytes are not a general
recovery invariant. Never replace the original anchor or learn an expected
digest from the target being accepted. Prepare a proof through the actual
writer and signing system before the timed round:

```bash
python3 tools/native_macos_recovery_identity.py build --checkout "$CLEAN_SOURCE" --source "$SOURCE_SHA" --output "$NEW_BUILD_DIR"
python3 tools/native_macos_recovery_identity.py prepare --writer "$NEW_BUILD_DIR/recovery-identity-writer.test" --binding "$NEW_BUILD_DIR/writer-binding.json" --original "$ORIGINAL_CORE" --original-sha256 "$ORIGINAL_SHA256" --source "$SOURCE_SHA" --version "$VERSION" --output "$NEW_PROOF_DIR"
```

The build checks tracked and untracked desktop-package/module inputs before
and after compilation, disables external Go overlays/workspaces and requires a
new output outside the checkout. It sets the Go subprocess's `PWD` to the same
resolved checkout path used by the overlay, including when invoked through a
symlink. Its Go overlay calls actual `WriteMacApp`
with the real embedded icon; it does not copy the writer implementation or
launch an App. Prepare on the target signing system: strict/all-architecture
verify the frozen original, retain the writer's actual codesign argv/exit/raw
output (its production best-effort error is insufficient), verify two derived
copies and require identical full bytes. Compare every pre-signature code/data
and load-command byte, normalizing only the measured signature datasize and
linkedit virtual/file size fields, with strict tail/segment constraints.

Proof preparation attempts each available raw stream and exit/timeout receipt
even if another receipt write fails. A failed command retains its real exit
and raw streams as a `CalledProcessError` cause; a timeout propagates the
original `TimeoutExpired` object, partial streams and any existing cause. Secondary storage errors
are retained in an `evidence_errors` exception attribute and stderr JSON with
only artifact filename, operation, error type and errno. This works on the
guest's Python 3.9; a broken stderr cannot replace the primary failure.
Missing timeout streams remain missing. A successful command with unavailable
mandatory evidence still refuses preparation. If the writer exits successfully
without its result file, preparation reports the missing result and points to
the captured writer streams. The
recovery-identity tests exercise real child exit 7 and timeout paths while
controlling only receipt I/O, including independent stdout/stderr/status
failures and partial retention. A real CLI subprocess checks that safe
secondary details reach parent-captured stderr without losing the actual Git
failure; system-Python 3.9 and current-Python regressions remain separate from
App or guest UI acceptance.

The prepare command prints a binding object. Freeze its absolute `path`, full
`sha256`, `source_sha` and `version` as the JSON environment value
`ZWAI_NATIVE_RECOVERY_IDENTITY` in the isolated case capsule. Schema 1 proof
binds the original and derived full core hashes, derived Info/icon hashes and
the preparation receipt hash. The helper reads and hashes the actual proof;
unknown/extra schema fields, missing bytes, wrong pin/origin/source/version,
metadata changes and a different full target hash refuse. A present bad proof
also refuses when core hashes happen to match; no fallback or subprocess is
added to activation. Only proof path/hash/stage and sampled identity are logged.
The inherited case marker, NS PID/resolved bundle,
and kernel birth/executable before and after the request must agree; unknown
registration and nonempty wrong identities refuse. Layout/hash checks share
the original two-second deadline, with no new loop or fallback. Structured
`activation_identity` diagnostics retain actual/expected paths, hashes and the
sampled reason without reading the recovery spec or its handshake token.
`tools/test_native_macos_successor_identity.py` runs the entire real helper main
with kernel/NS/clock seams and real temporary files. Its actual product-writer
regression builds through a symlinked checkout and tests real signed Mach-O
page-size and Info-version variants, broken original signatures, and
code/data/signature/metadata mutations. The companion
`tools/test_native_macos_recovery_identity.py` checks full-payload normalization,
dirty/untracked build inputs, raw failures and timeout streams, deterministic
writer/signature validation and CLI binding. Original/same-core success,
cross-case/layout/core/NS refusal, malformed process arguments and PID reuse
remain covered. The existing activation tests
still exercise one-request/runloop/deadline and AX-free behavior. These tests
accept QA targeting only: an earlier uncaptured NS refusal stays unknown, and
a separately observed 30-second product replacement failure remains pending
until its own real window and timing evidence passes (`C-034`, Issue #108).
The earlier raw-equality review missed the actual writer's signing side effect;
retain its software-green/native-red history rather than describing it as a
product failure or accepted native recovery.

When an action requests activation, it does so at most once; the guarded window
actions raise only the validated case window. Activation waits refresh
`NSRunningApplication.active` through short main-runloop slices. A single
two-second monotonic deadline starts before activation; each slice is at most
10 ms and no longer than the remaining budget. At least one refresh precedes
the `active` check, including cached true; a refresh crossing the deadline fails.
There is no fixed activation sleep, repeated activation within the invocation or automatic Send retry.
The resilience caller still verifies its actual frontmost PID independently.
Its existing polling and shared 30-second replacement deadline are unchanged;
the helper's activation wait cannot reset that deadline.

The smoke helper retains the same collected window/draft/Send predicates on
activation or fill/Send guard failure, with `activation_requested`,
`activation_ready`, `activation_elapsed_seconds` and `press_attempted`.
An attempted AXPress that returns an error stays `press_attempted=true`; it is
not retried. The resilience activate action retains requested/active/frontmost
PID/activation-only status/elapsed in stdout and, on failure, stderr because its
caller uses stderr for nonzero exits. Those fields reuse one sample; no AX raise
success is inferred from application activation.

On macOS, run the headless helper regression with:

```bash
python3 -m unittest discover -s tools -p 'test_native_macos_activation.py'
```

It compiles actual Objective-C wait and caller/action logic with OS/clock seams,
covering delayed cached false, stale true, deadline expiry, one activation and
zero/one Press. It also compiles both complete helpers against the real SDK and
runs their no-target refusal before window/input calls. These checks do not
exercise the real collector or accept a guest window. The separate native
diagnostic observed cached false becoming true after a main-runloop iteration;
the reverse transition is a seam regression inferred from the API's caching
semantics, not a claimed native reproduction. Neither result establishes the
cause of an earlier failed Send. Record QA helper source/build hashes separately
from the unchanged application ZIP/source; fresh native acceptance remains
required for the changed harness.

The runner's default `--budget 60` counts guest checks, isolated copy/preparation,
launch, scenario, cleanup and receipt writing. `--timeout` remains the scenario's
upper limit, further capped by the remaining round budget after reserving cleanup
time. Preparation that exhausts that allowance cannot start the next process.
`cleanup.json` records each phase, total time and whether the budget was exceeded.
A successful scenario whose complete round exceeds the budget returns `124`.
Cancellation and cleanup failures retain their own nonzero results. Cleanup
always runs to completion or reports failure, even after the deadline; the
budget is a success gate, not permission to leave running processes behind.

App/helper build and first transfer are preparation costs outside this daily-round target;
retain their source SHA, candidate executable/ZIP SHA-256 and elapsed time
separately, then bind the smoke receipt's executed binary hash to that candidate.
An app path or a version label alone is not build provenance. Reuse the same
prepared candidate for repeat rounds, never the previous case's app copy or data.
Run cold checkout/build acceptance and deliberately long recovery scenarios
separately, with an explicit larger `--budget` and corresponding `--timeout`.
They do not establish the daily round's latency. For a performance receipt,
retain at least three serial guest rounds, each with real window/behavior evidence,
`cleanup_complete: true`, no owned PIDs, data removed and total time at most 60s.
Offline runner tests cannot establish that measurement.

The runner refuses physical macOS hosts before launching anything; its VM guard
does not verify the UTM inventory name, so the operator must select `ci-macOS`.
It holds a guest-user lock, makes a disposable app copy and fresh home/cache,
data and workspace, starts
the copied executable with `desktop --mock --data-dir`, and removes inherited
OpenAI seed variables. Child processes receive a private `HOME` and `ZWAI_HOME`;
macOS checkout re-exec bundles under `HOME/Library/Caches` are removed with the
case rather than replacing the guest user's normal cache. The runner's own
environment is unchanged. The scenario receives the paths in environment variables
documented by `python3 tools/native_macos_case.py --help`. Readiness and native
window/behavior assertions belong to that scenario; a process launch or a zero
exit status is not by itself UI acceptance. Use the scripted offline provider
or a keyless loopback fixture, never a production model/account.

For an HTTP-adapter scenario, stop the initial mock client and engine inside
that same case, write only the case's isolated fixture configuration, and
relaunch the copied app without `--mock` against a keyless loopback fixture.
Keep that transition and all helper processes inside the scenario's owned
lifecycle; the final process/data cleanup still belongs to the runner. This
does not enable a production-provider test or change the candidate bundle.

Each case must finish before another starts. This includes **success, failure,
timeout and cancellation**: retain assertions, stdout/stderr, screenshots, source
and package identity outside the disposable directory; stop the app, its engine
and case-owned children; wait for exit; then remove the app copy, home/cache, database,
configuration, uploads and managed workspace. Merely closing a window leaves
the engine alive. `cleanup.json` records the case ID, remaining owned PIDs and
data removal; incomplete cleanup fails the case and blocks the next case.
Only case-owned paths/processes may be removed. Never run `killall zwai`,
`pkill zwai`, or clear the normal `~/.zwai-swarm` directory. A deliberate
restart/reopen recovery scenario keeps its state between its own steps; a
different scenario always starts with new data.

Scenario helpers must inherit the runner's `ZWAI_NATIVE_CASE_ID` marker, even
when they create a new session or outlive a short-lived parent. The marker
lets cleanup find those detached helpers without killing unrelated processes.
Do not deliberately clear it and create an untracked daemon: this runner owns
cooperating test processes, not an OS process container. System services shared
with other applications are not test-owned processes.

Darwin process-argument inspection retries the complete size/read sequence only
for `EIO` or `ENOMEM`, at most three attempts with 10 ms between attempts.
Persistent errors and unknown error categories still fail the case; diagnostics
include the PID and numeric errno without recording process arguments or
environment values. `tools/test_native_macos_case.py` injects transient,
persistent and unknown sysctl failures to verify those boundaries. A failed
headless regression preserves its evidence directories and prints their retained
location, including `cleanup.json` and app/scenario logs. These checks do not
establish the cause of an earlier failure whose evidence was not retained.

For a reported checkout defect, preserve that checkout and record HEAD plus
dirty-file hashes before/after. Transfer the exact identified source snapshot
or candidate to the guest. Host-side provenance/asset checks remain read-only;
report guest native behavior and actual host delivery separately. Never use an
exact-checkout requirement as permission to open the user's host UI.

When the defect concerns `go run ./cmd/zwai desktop` or checkout frontend
preparation, the scenario stops the initial copied app and engine, places the
identified source snapshot in the case's private workspace, then runs the
reported command there with the inherited isolated `ZWAI_HOME` and case marker.
Use a case-local keyless loopback fixture, or the reported command's mock option,
for that launch; do not inherit a production provider configuration.
Retain its build/startup output, served asset identity, native window and completed
offline turn. Starting the runner's prebuilt `.app` alone cannot accept this
checkout command. The scenario's command and descendants remain case-owned.

`make docs-check` runs the runner's offline regressions for physical-host
refusal, serial ownership, success/error/timeout cleanup and unrelated process
preservation. These use headless child fixtures; they do not accept a native
window. A real guest window and cleanup receipt are separate evidence.
`tools/test_native_macos_smoke.py` checks helper preparation/identity, the shared
deadline, case/loopback identity, worker-specific tool receipts, unchanged
workspace bytes, draft/Send checks, visible-result requirements and PNG pixel
completeness. Offline checks and helper compilation do not prove guest
Accessibility access or native rendering.

A native helper's `submitted=true` or successful `AXPress` confirms only that
its action was posted; its returned AX tree may precede that action. For queued
messages, send once, await the exact durable follow-up ID/thread/text prefix
and an empty composer, then send the next message. Keep those acknowledgement
observations inside the existing case deadline; reject duplicate or foreign
rows and never resend an unacknowledged message. Preserve the initial failure.
The real HTTP queue checks in `frontend/e2e/api-error.spec.ts` show the durable
boundary; a helper return or immediate single GET cannot replace it.

## Desktop renderer resilience (F-115 / C-034)

Incident evidence and the upstream-cause uncertainty are recorded in
[the white-screen investigation](diagnostics/desktop-white-screen-20261022.md).
`internal/desktop/recovery*_test.go` exercises the actual controller with injected
clock/probe/snapshot effects, including stale challenges, blank pixels, source
origin, inactivity, sleep-sized tick gaps, retry exhaustion and cancellation.
A flat presented frame is `presentation_blank` and still takes the one existing
reload; a missing capture is not blank. The decision is the sampled image, not
a downscaled average. `models/desktop/RendererRecovery.tla` checks that
acknowledgement and its foreground budget; see "Renderer recovery decision"
below.
The retry regressions check that a timed-out successor leaves the second
attempt available until a new foreground probe fails. Exercise both focus
changes and ticks queued during the blocked launch, and require the next
replacement to report its own probe boundary. `recovery_dispatch_clock_test.go`
delivers retry ticks one and three seconds before their actual probe dispatch.
It refuses another replacement both at the old tick-based deadline and one
nanosecond before the actual dispatch-based deadline, then permits it at the
full 20-second boundary. Same-value tick barriers stabilize observation without
removing the controlled dispatch delay. The blocked-launch test uses a
launcher fixture that waits for a real 30-second context deadline. The final
failed attempt shows one native error. Before its first paint, a successor
reports unresolved probe boundaries during the wait while the original shell
keeps recovery ownership. Run the targeted source suite without opening a
native window.

```bash
go test -race -count=1 -timeout 120s ./internal/desktop/ ./cmd/zwai/ -run 'Recovery|DesktopRecovery'
```

`recovery_diagnostic_runtime_test.go` requires the observed probe boundary before
reload, preserving its policy reason and lineage without leaking native error
content. `internal/lease/discover_diagnostics_test.go` uses real offline HTTP for
transport/status/read/decode failures and preserves the unreachable record/error
identity. `cmd/zwai/desktop_recovery_phase_diagnostics_test.go` exercises the real
parent, attach and pipe-handshake validation phases and child cleanup.

A reported unattended stall also needs an explicitly input-free observation.
Periodic composer edits, restore navigation or send actions cannot accept that
scope. Preserve images and diagnostics before automatic recovery where available;
a white image after reload does not prove that the document was white beforehand.
`cmd/zwai/desktop_recovery_test.go` uses real child processes and private pipes
to regress readiness/commit ownership and exact-child cleanup. Cache tests keep
an executable alive while preparing its immutable bundle again.
`desktop_recovery_entry_test.go` also exercises real inherited descriptors and
the OS-path preparation errors without opening a host window. Reporter tests
hold an actual HTTP request, close a full bounded queue with concurrent late
producers, and require cancellation plus local draining before return. The
original shutdown-delay failure and corrected repeated race runs are retained.

Issue #110 separates selected-location attribution from paint health.
`frontend/src/lib/composer-recovery.test.ts` checks synchronous publication before
the next paint tick, no content payload, tuple-only notifications, real
`openThread` transitions and subscription cleanup. The emitted native script is
executed by `internal/desktop/recovery_location_script_test.go` in Node against
the Wails/WebKit/WebView message bridges: initial attribution, event delivery,
same-session listener reuse and changed-session/generation listener replacement
are asserted without running animation frames to manufacture health.
`recovery_location_test.go` rejects wrong origin metadata, frame,
session/generation, type and size, and verifies that Reload preserves the original
URL's non-recovery fields. `recovery_location_runtime_test.go` drives the actual
controller through selection before the next paint, bootstrap Home, stale
challenge/capture, background selection and unchanged outer deadlines. A restored
thread's project is derived metadata; thread ID and draft key determine its route,
so a project field cannot block restoration of that same thread.

The document-epoch regressions also cover the same session/generation across
Reload: native increments the epoch before navigation, and the emitted probe
pins the first same-origin document stamp even before root mount. A later probe
cannot relabel the old JS world with the new epoch. Exercise a new global for
the new document, reject an old queued location after Reload, and verify that
neither a changed URL nor a matching query releases the expected-scope guard.
Fresh matching-document pixels remain necessary; this internal stamp introduces
no public diagnostic phase or additional recovery deadline.

`frontend/e2e/desktop-recovery.spec.ts` switches real conversations and opens an
explicit recovery URL, checking the selected conversation and retained draft
without selecting it manually after navigation. This covers the browser boot
route, not native `SetURL`, WebContent fault injection or real WKWebView pixels.
Software results do not accept or publish the frozen formal installer. Native
acceptance must fault after a recently acknowledged selection, then verify
automatic original-scope restoration, native draft/attachment values, original
HTTP input bytes and task identities, with no manual selection or Send replay.
Keep the original failed case and its exact package identity (Issue #110).

`internal/store/composer_draft_test.go` and the HTTP tests in
`internal/server/composer_draft*_test.go` verify original bytes and decoded image
dimensions after reload, CAS conflicts/tombstones, owner deletion, upload failure
and transactional rollback. Missing, truncated or extended stored blobs reject
later metadata saves without a new revision or partial new files; zero-byte
attachments remain valid. `internal/engine/desktop_recovery_test.go` checks
durable/live Trace ordering without model calls or changing task state. Run:

```bash
go test -race -count=1 -timeout 25m ./...
cd frontend && npm run lint && npm test && npm run build
```

The `composer-draft` TLC group checks marker failure, stale retry, premature
clear and automatic resend against a single saved draft. The browser tests
reject the marker PUT before storage and drop its response after commit. Check
the saved revision and editable state after retry or explicit conflict choice;
neither action can dispatch a turn. `composer-draft.test.ts` injects a new
quotation during the initial PUT, marker PUT and acknowledged-send DELETE;
both the live and persisted versions must keep the edit and unlock input.

`frontend/e2e/new-conversation.spec.ts` counts thread POSTs and compares
persisted IDs before and after New, reload, keyboard and palette navigation,
project selection and the first Send. It checks an existing empty row, a
delayed creation across navigation, original attachment bytes, image dimensions
and the persisted model. When the last save restores a planning restriction,
the project draft keeps its text and choice without creating a thread or
offering to resume a nonexistent plan. The store regression changes the
selection under that restriction, rejects a stale revision and verifies
that an acknowledged deletion clears both fields.
Run the loopback `model-reasoning.spec.ts` with
`ZWAI_E2E_MODEL_REASONING=1` to inspect the first model request. Tests needing
an already saved row use `freshConversation` or `openSavedConversation`.
In particular, schedule tests bind waits to the selected row instead of
guessing the newest conversation, and process folding loads that row's log.
Home appearance tests wait for the acknowledged deletion of the submitted
`new:home` revision before closing the page. A visible thread title can
precede that acknowledgement. Clear unsent suggestions through the editor
and wait for the saved revision before the next case uses the same scope.
When checking the active turn after two sends, wheel up in the transcript
gutter and verify the scroll position as well as the highlighted turn.
Assigning `scrollTop` alone can race the final follow-to-bottom layout.
Run the quiet schedule case separately with `ZWAI_MOCK_SCHEDULE_QUIET=1`
and `-g 'unattended quiet checks'`. The other cases require findings.
For the Go boundaries run the store, engine and server packages with
`-race -run 'FirstSend|ComposerDraft|NewDraftModel|ThreadReasoning'`.

`frontend/e2e/composer-draft.spec.ts` drives text, quotes, real File/JPEG bytes,
page reload, per-conversation drafts, first-send migration, navigation while
uploading, rejected/lost send acknowledgment and failed queue edits. Each browser
run needs separate port/data/output paths. Keep the first failed run and its
cause; corrected selectors or teardown do not erase that evidence.

`frontend/src/components/app/composer-draft-status.test.tsx` covers the draft
guidance boundary: normal loading, saving, saved and sending states render no
status region or Delete draft control. Save/restore failures, conflicts and
uncertain sends retain their guidance and recovery controls, then hide when
resolved. `frontend/src/components/app/composer-draft.test.tsx` checks that a
disabled input does not disable draft recovery actions through ancestor ARIA,
while read-only views retain that boundary. The composer-draft E2E must check the same visible behavior while
automatic saving and reload restoration continue. Wait for acknowledged
persistence when a case needs a saved draft; an absent status region alone
cannot prove that the latest input reached SQLite.

`frontend/src/lib/transcript-recovery.ts` retains recovery diagnostics separately
from conversation blocks. Reducer and Trace UI tests require original event
identity, deduplication/rewind, no invented worker or state transition, and no raw
diagnostic JSON in the main transcript. The Trace Full log renders that evidence.
Conversation-creation tests also hold the real create request: the old composer
is disabled until the new scope opens, preserving the old scope's draft.

`tools/native_macos_resilience_worker.py` is a keyless loopback fixture for the
native campaign. Explicit model identities select its scenarios; user wording
does not. A real worker calls exec, the fixture checks the actual file side
effect, and its next HTTP stream stays open with heartbeats until a driver
handshake. Per-kind requests, the actual spawn receipt, cancellation and release
are retained separately from engine Trace. A fixture request is not proof of a
worker identity or task completion: the campaign must independently compare the
engine's turn/worker events before and after recovery. Worker-fixture tests use real HTTP.
The native future wake has an explicit purpose/case title: the background-start
regression checks the actual API request and frozen row against controlled I/O;
the validator requires the API row's `title_auto` to be boolean `false` before
freezing it, rejecting missing or coerced values. Those test rows are validator
inputs; the server's explicit-title → `TitleAuto=false` semantics are covered by
`internal/engine/schedule_title_test.go`, not inferred from a fake response.
Final native acceptance must retain the actual schedule receipt as well.
The identified development baseline retained both workers through native
Quit/reopen, as recorded in the investigation; formal-installer integration
remains pending until observed for its exact package.
The pinned compact provider uses the checkpoint fixture; rolling session memory
still calls the thread's model, so the fixture separately recognizes that fixed
tool-free System/User protocol without consuming another worker request. A real
headless engine test forced a briefing and persisted automatic compaction while
the original worker kept its second HTTP stream; release completed the same
worker with one spawn. This is adapter evidence, not native acceptance.
Multimodal manager messages read the fixed scheduled-check wrapper from text
parts only; image parts cannot select that protocol. Real HTTP regressions cover
both ordinary and scheduled multimodal input without a second spawn.

Schedule-answer admission calls the same thread model separately from the
manager and worker streams. The fixture recognizes the exact System protocol
from `internal/engine/schedule_answer.go`, with two System/User string messages,
non-streaming Generate, no tools and `tool_choice: "none"`. Its User JSON must
contain nonempty `messages`, RFC3339 `now` and the exact `quote_protocol` for
the request. Any `sources` index must match those known messages and use the
indexed protocol. Only the fixture's three
fixed manager answers (checkpoint complete, independently owned operation
active, existing operation complete) receive `{"claims":[]}`. Unknown or mixed
candidates and malformed protocol requests return HTTP 400. Human text and
quoted protocol text do not select this branch; it neither consumes a worker
request nor changes a spawn receipt or held stream.
`tools/test_native_macos_schedule_answer.py` constructs requests from the actual
Go prompt and tests this boundary over real loopback HTTP, including a held
worker. Run it with
`PYTHONPATH=tools python3 -m unittest tools/test_native_macos_schedule_answer.py tools/test_native_macos_resilience_worker.py`.
These protocol tests do not accept the native application or erase a prior
case's classification failure (Issue #106).

The final Issue #94 combined-source browser run passed 164 default cases (15
existing opt-in skips), plus ten related opt-in cases: interrupted generations,
live/parked worker ownership, roster replay, watchdog limits, model-API error/Trace
and goal/schedule completion. Frontend unit tests passed 2,127 cases; phone
compatibility tests passed 700 cases without changing phone production code. The five
unrelated opt-in cases were not run and are not counted as passed. The extra
goal fixture initially treated the tool-free wake-policy classifier request as
a manager call, returning a tool call instead of policy JSON; its fixed system
protocol handling was regressed separately. Earlier create-scope business
failures and synthetic-paste readiness errors retain their original evidence in
`/tmp/issue94-frontend-evidence/`; the final helper waits for an enabled composer.
These browser checks are separate from native installer acceptance.
The first final unit run encountered worker-RPC timeouts while other worktrees
also ran Vitest; it had no failed business assertion. Its missing file passed
all 24 tests in isolation, and a fresh full run with four workers passed all
210 files without unhandled errors. Keep the original failure and limit this
run's concurrency rather than changing assertions or timeouts.

`composer-draft-cache.test.ts` covers idle saved-session eviction, preview URL
release, durable reload and explicit ownership across pending save, conflict,
migration and send acknowledgement. The browser regression verifies actual URL
revocation and renewed byte downloads with a decodable image. Recovery streaming
also needs the actual named EventSource listener: the live E2E posts a persisted
diagnostic while blocking history/Trace reads, so a cold reload cannot hide a
missing subscription. `internal/remote/desktop_recovery_test.go` and
`mobile/src/lib/session-desktop-recovery.test.ts` keep those metadata frames from
changing phone work state or trapping Earlier on an invisible history page.

The private desktop recovery journal records the last observed WebView navigation
stage with each failed probe. An independent, local-only `timeout_sample` row
is requested at the original shell's first health-triggered reload and at
each successor shell's first reported failed probe, before its parent timeout.
It records a bounded engine metadata GET result and a short host CPU sample;
neither collection nor Trace delivery gates reload or takeover. Collection
starts with a 1.5-second deadline before dispatch. The remaining half second
of the two-second shutdown wait allows a timed-out CPU sampler to exit and
the journal to record the engine result with CPU marked unavailable. A missing
navigation observation is not proof of a load failure. A finished navigation
with no callback narrows the failure to the post-navigation path but does not
separate page execution from bridge delivery. Host-wide idle CPU does not rule
out a single busy thread, and a responding metadata route does not certify
every engine operation.

Formal native acceptance uses `tools/native_macos_resilience.py` inside ci-macOS
and the unchanged versioned ZIP from the clean pushed source:

```bash
python3 tools/native_macos_resilience.py launch \
  --zip /absolute/zwai-X.Y.Z-darwin-arm64.zip --source FULL_40_CHARACTER_SHA \
  --evidence /absolute/new-campaign --sleep-cycles 3 \
  --interval 60 --stage-timeout 180 \
  --phases baseline renderer gpu exhaustion sleepwake
python3 tools/native_macos_resilience.py status --evidence /absolute/new-campaign
```

The driver supports baseline, renderer stall, GPU stall, exhaustion, sleep/wake
and an optional long-run profile. The fixed-duration soak agreement for Issue #94
has been withdrawn, and that task is stopped. The example selects only the five
listed stages; it does not authorize resuming that task. The legacy optional
soak profile retains its tool-defined input limits. `selection_complete` and an
exit status of zero mean only the selected stages passed; the driver's full-profile
`passed` still requires real evidence for all six.
Selection and the full plan are immutable within one evidence directory;
removing pending stages cannot produce acceptance. Exhaustion's case budget is
at least 360 seconds. Each stage runs via
`native_macos_case.py` and cannot advance without complete cleanup. The driver
checks ZIP/plist/API version and clean embedded Git revision; a claimed or unknown
stage is not passed and cannot be blindly repeated. Use the driver's detached
launch/cancel commands for a campaign longer than its control-channel lifetime;
retain campaign PID/birth identity and wait for cancellation cleanup.
The detached-child regression forces a Python re-exec after `launch.json`.
The new image retains the PID and birth time. Once `control.execute` writes
`owner.json`, the live command digest must match that owner. The test checks
the actual cancellation and exit receipt, and separately requires signal
refusal for a changed command with the same PID and birth time. Before owner
registration, the launch receipt has the same strict identity requirement.
The internal `control.execute(args, action, *, admission=None)` API can run an
explicit admission check while holding that campaign’s actual `driver.lock`,
before replacing owner/exit receipts. The callback must raise an exception to
refuse; its return value is ignored. Only callers supplying the callback gain
its refusal policy; default full6 launch/resume behavior is unchanged.
`tools/test_native_macos_driver_admission.py` synchronizes two real owned
processes at the victim’s execute call frame: an older driver completes before
lock acquisition, and the callback must preserve its exact owner/terminal or
broken links without publishing a case. Independent file descriptors prove
lock ownership during admission and release after refusal; default returns,
interrupts, busy locks and real owner/terminal EISDIR failures are also checked.
These are HOST metadata/ownership tests, not native behavior acceptance.
`control.launch(args, script, *, admission=None)` also offers a single raising
check after both driver log files open and immediately before `Popen`.
`main(*, launch_admission=None)` passes it only to launch; the default CLI and
existing run/resume paths gain no new gate. Rejection retains the exclusive
claim/logs, launches no driver and creates no fake owner/terminal. Tests use the
actual main/parser/control, real log I/O and bounded owned inert Python children;
late log opens must refuse before publication and all test children are reaped.
The caller keeps its original absolute visual/local deadline; return values do
not authorize a launch and earlier outer checks do not cover the final I/O gap.
These hooks add no CLI flags or automatic retry.

`sleepwake(..., *, after_wake=None)` offers a separate raising hook after the
original wake log is saved. It receives `(context, cycle, deadline)`, with a
zero-based cycle and the same Deadline used by that wake wait and subsequent
draft verification. Log/progress I/O and the callback consume that original
budget; slow I/O cannot start a new timeout. The snapshot adapter still has its
fixed 8-second leaf limit, with the cycle deadline checked around it. Default
pmset commands, three-cycle policy, whole-case budgets and the owned wake-event
cleanup stay unchanged. `test_native_macos_sleepwake.py` exercises the actual
scenario/sleepwake path through explicit OS and business-I/O seams. This hook
does not establish that an actor is connected or accept native sleep/wake.

Snapshots without an evidence label preserve the original request/size/hash
checks and primary-error order; only an explicit label enables the added MIME
and raw-body capture. Both before/after revisions must be exact integers,
not JSON booleans or floats.

Campaign input bodies are recorded by `native_macos_input_evidence.py` beneath
`http-inputs/{before,after,sent-<turn>}/{index}.body`, with separate `receipt.json`
containing the original HTTP Content-Type, parsed MIME, metadata and body
hash/size/path. Ordinary file metadata MIME need not equal ServeContent's HTTP
sniff result. Image bodies must exactly match the decodable fixture and be
decompressed to verify dimensions. `accepted_stage` reopens these original
bodies, checks before/after/sent equality, scope/revision and HTTP/path identity,
and refuses missing, altered, cross-case or redirected evidence. Draft image
IDs are not required to equal permanent turn-image IDs. The module is part of
the runtime fingerprint; old manifests lacking it refuse rather than silently
upgrading old evidence. `test_native_macos_input_evidence.py` uses actual
loopback HTTP and offline revalidation; this is not a native package acceptance.
The frozen manifest includes the package, source, executable, runner, native
helper and all scenario/input-evidence module hashes. Stages recheck these inputs and their
whole-case budgets, including cleanup; a zero scenario exit with an exceeded
budget or missing cleanup receipt is not accepted. The long soak explicitly
receives a longer budget rather than extending the runner's one-minute default.

`test_native_macos_fault_cleanup.py` also kills a real private scenario child
after it records and stops its private target. The runner must resume that exact
PID/birth/executable, stop the case, verify the target exited and retain the
scenario's failed exit status. Recovery runs before and after owned-process
shutdown, including permission-only receipts. Missing confirmation or a corrupt
receipt retains private data and the refusal latch. This host-side child test
does not signal WebKit or accept a native fault stage. Read-only private Go module
cache directories are made removable without following links into other caches.
Lifecycle adapter regressions pass the actual main harness into both
`background.prepare` and `background.stop_awake`; a fake adapter had hidden the
missing identity-checked termination function. Private app/engine teardown and
the display assertion have different ownership boundaries: discovered app/engine
processes require the private case marker, path and fresh birth identity; the
display assertion is an unreaped `Popen` child and requires that held child plus
a fresh public birth/executable match before `terminate`/`wait`. Both use only
`SIGTERM`. A real guest observation returned no readable case marker for
`caffeinate`; that does not establish whether its environment was inherited.
Attachment setup waits for the same case/PID's actual AX sheet/dialog before
issuing one file-selection action.
The eight-second `choose-file` adapter saves completed argv, exit status and
captured text streams to `native-result.json` before parsing. A timeout saves
the original binary stdout/stderr as base64, including absent-versus-empty
stream flags, in `native-timeout.json`, then rethrows the same exception.
Final cleanup snapshots cannot overwrite this choose-only receipt. Evidence
I/O preserves an existing action failure and rejects an otherwise successful
result; it never retries the native input. Run
`python3 -m unittest discover -s tools -p 'test_native_macos_choose_evidence.py'`
for actual adapter and final-retain boundary regressions, including a real
owned child producing binary streams before timeout. These headless tests do
not accept an attachment panel or explain a historical unobserved AX stall.
The final panel scan requests a fixed Role/Title/Description/Value/Children array
with options zero in one `AXUIElementCopyMultipleAttributeValues` call per
distinct scanned node. Outer root enumeration keeps its independent complete
reads. A top-level error, non-array or array length other than five refuses;
there is no individual-read fallback. Successful batches can still contain
attribute errors: only typed AXValue AXError wrappers that decode a nonzero error
are interpreted as errors. Negative NSNumber values remain ordinary values;
malformed error wrappers and a wrapped success code refuse, including in unused
prefetched auxiliary slots. CFNull is a separate
`batch_missing`, never a fabricated NoValue/Unsupported error. Missing Role
refuses; missing Children is a leaf; missing Button Title creates no Open
candidate, preserving the existing explicit Unsupported/NoValue boundaries.

Closing the path sheet can precede the new selection appearing in the panel.
After a complete scan finds no filename and at most one Open, the helper may
start up to two fresh observations within one second of starting the scan.
It enumerates roots again and discards all previous button and graph identities.
It never retries the pathname, confirmation or Press. The same 5000 visits,
diagnostic cap and eight-second adapter deadline apply across all observations.
A malformed graph or duplicate button stops immediately. Regress a delayed
filename followed by a fresh unique, missing or duplicate Open.

The scanner consumes auxiliary title/description/value text until it obtains a
successful string containing the generated fixture basename. After that it
still requests the fixed batch but stops consuming unrelated text. Role,
children and every button title remain required to exclude a second distinct
Open; the first match alone cannot authorize Press. Roots and traversal share
5000 visits, count repeated edges and use `CFEqual` graph identity; a new node
beyond depth 45, an incomplete required read or a malformed required value fails.
Consumed auxiliary attribute errors and non-string values remain unknowns with
their original state, never a filename witness or an absence conclusion. Another
successful witness may satisfy filename presence while the complete graph still
proves one distinct Open. Missing witnesses, later second Open and required
failures forbid Press. The witness does not bind the selected row: actual
original bytes, MIME/dimensions and saved draft ACK remain separate acceptance
checks. No filename-with-newline matching contract is claimed for this fixture.
Fixed auxiliary prefetch and CFNull representation are Changed QA semantics,
not the same query sequence or an atomic snapshot.
`test_native_macos_attachment_scan.py` and `test_native_macos_panel_batch.py`
compile actual decoder/scanner functions and their actual caller with OS seams.
Run the batch suite with
`python3 -m unittest discover -s tools -p 'test_native_macos_panel_batch.py'`.
They cover top-level and per-slot batch errors,
CFNull and malformed wrappers, unknowns before/after a successful witness,
non-string-only failure, button-title/children failures, late duplicates, cycles
and the unchanged visit/depth limits. The first64 auxiliary unknown records
retain cached role/path/depth/visits and witness/Open count; one summary retains
the total, and a later required failure is always recorded. No attribute-name
discovery query, error reread, input retry or eight-second extension is added.
Client API call counts and instrumented actual-function coverage are headless
evidence, not provider-internal IPC counts or guest elapsed time. The graph stays
O(N), and no arbitrary 5000-node eight-second performance guarantee is implied.
Private 91f5 retained 7733 short completed reads approaching its eight-second
deadline; this supports cumulative traversal cost for that case, not permanent
deadlock or historical timeout causes. Private 016618 returned NoValue for both
panel and host DefaultButton, so that observation did not authorize a shortcut.
Private b2e17a diagnosed an AXOutline Value Failure; b837's unrecorded node and
historical5008 timeout remain unknown. Original failure receipts remain unchanged.
Run it with the same unittest command pattern. The complete helper still needs
SDK compilation and a fresh guest attachment path. At most 64 choose-only
stderr JSON stages retain public helper identity and monotonic boundaries,
including the region containing both sheet lookup and recursive inspection;
that region timing does not identify an individual blocked AX call.
Draft collection keeps its last existing API/native observations in memory and
writes a fixed diagnostic file on success, failure or handled cancellation.
It retains individual predicates, attachment byte hashes/metadata and text/value
lengths/hashes, without copying draft prose or the native transcript. Diagnostic
retention itself adds no reads. Save acknowledgement independently re-reads the
persisted snapshot, attachment bytes and native value because healthy-save copy
is intentionally hidden. There are no added input retries, polling file writes
or sleeps; the deadline and exact text/attachment-byte assertions stay unchanged. Evidence
write failure cannot replace an existing exception and prevents an otherwise
successful check from passing. SIGKILL or VM loss may prevent the final write.
A later successful case cannot explain an earlier timeout whose final observation
was not captured; retain both results and mark the earlier cause unknown. These
diagnostics belong to the isolated case's generated fixture, outside disposable
state; they never inspect a user's real draft.

Verify native control in its actual guest responsibility chain. In the Issue 94
recovery, pinned SSH worked but the helper launched through SSH lacked guest
Accessibility access; the same helper launched through the existing guest
Terminal session could observe and operate the private window. The isolated
Terminal bootstrap used the shared native-case lock and changed no TCC policy.
SSH success alone does not establish native UI control, and host lock state does
not determine guest availability. For already authorized acceptance, try that
evidenced existing Terminal responsibility chain before asking the user to
change settings; retain the case lock, exact guest/candidate and current helper
result. Guest administrator membership does not prove native privacy trust.

All stages use the unchanged installer. `native_macos_resilience_fault.py` admits
a renderer/GPU stall only after fresh before-Quit, after-Quit, before-reopen and
after-reopen observations: the complete WebKit cohort must disappear, then one
new signed system cohort must appear with this private shell. Additional name
variants and incomplete process observations refuse admission. Public PID/birth,
executable and signature checks bind each target; the bounded stall records its
identity durably before stopping it and resumes only that identity. These
lifecycle observations support case attribution, not proof of every possible
IPC relationship. They do not reproduce the host's exact vendor defect.

Selected system services use `codesign --verify --strict --ignore-resources
--all-architectures -R '=anchor apple and identifier "<exact service identifier>"'
<selected-executable>`, still within the original two-second timeout. The leading
`=` selects requirement source; its absence means a requirement filename.
`anchor apple` is Apple's own code, not `anchor apple generic`. Only the existing
system path/name allowlist and unchanged complete-cohort proof can select this
command. It verifies executable code and the exact Apple identity; resource
contents and the whole bundle are explicitly **not** validated. This is the
defined system-code gate, not a retry that ignores an earlier verification
failure. The selected guest's obsolete resource envelope error, also seen
without strict mode, is retained separately and does not prove system damage.
Formal App packages retain their existing `codesign --verify --deep --strict`.
See the local `codesign(1)` requirements and `--ignore-resources` sections and
[Apple's requirement language](https://developer.apple.com/library/archive/documentation/Security/Conceptual/CodeSigningGuide/RequirementLang/RequirementLang.html).

`renderer-fault-signatures.jsonl` preserves each attempted command, case, exact
PID/birth/executable, shell, return code or timeout, elapsed time and raw stdout /
stderr as base64. JSON null distinguishes an absent stream from empty bytes.
It records `resources_validated:false` and `whole_bundle_validated:false`.
No command failure, timeout or missing receipt can append an admitted target or
reach `_pause` / SIGSTOP. A write failure preserves the original command error
as the raised exception, with the write error as its cause; a successful command
without durable evidence fails closed. Fresh cohort and kernel identity checks
still follow verification, and the target receipt must be durable before STOP.
`tools/test_native_macos_signature_admission.py` crosses the actual stall caller
for these refusals and runs the real read-only macOS CLI on `/usr/bin/true`, a
private code-page-corrupted copy and own linker-signed headless code. None of
those binaries is executed and no system file is changed. Existing actual
owned-child resume and scenario-SIGKILL cleanup tests remain required. These
tests prove QA admission boundaries, not native renderer recovery (Issue #107).

Each `verify_draft` invocation writes its own `draft-restore-<sequence>-<id>.json`
at normal, error or handled-cancellation exit. It keeps only the first unmet
observation and the last observation: existing engine/lease/candidate/native
and API predicates distinguish false, error and not-read. A first-false poll
does not itself fail a case. Types, lengths, hashes and equality flags retain
the observed boundary without copying draft text, quotes or filenames; native
text-mode stream summaries are explicitly decoded text, not original bytes.
No extra API/AX call, navigation, retry or deadline is added. Malformed summary
fields cannot pre-empt the original business checks. Receipt or WARN failures
preserve an existing primary exception/cause; success without its mandatory
receipt refuses. Hard kill or guest loss may prevent the final in-memory
observation from being written. `tools/test_native_macos_restore_observation.py`
crosses the real module wrappers, loopback API and native adapter seams,
including malformed API fields, unchanged call order and cancellation/write
failures. These are QA evidence tests, not native recovery acceptance.

The exhaustion stage removes execute permission only from this ready session's
unused private recovery copy, then stalls its attributed renderer. It requires
two actual permission-denied launch failures, the native exhausted dialog and
no third attempt during a further fifteen-second observation. It restores the
copy's mode and never modifies/re-signs the installer or a live executable.
This accepts bounded failure handling; it is not three successful native
replacement generations followed by a fourth stall. Cross-generation retry
accounting has separate controller/real-child tests.

`native_macos_resilience_phases.py` verifies the actual new ready event, parent
commit receipt and old-shell exit within the replacement deadline. Offline
acceptance rechecks the raw journal's session, engine, generation and attempt
order against those receipts. The unexecuted experimental private-API/dynamic
probe has been removed. A safety/signature/control failure leaves the stage
pending; do not bypass that check, re-sign the release or weaken runtime protections. Verify the
actual restored native pixels/actions, text/quotes and original file/image bytes,
the same engine PID and task/worker identities, no duplicate send, finite retry
behavior and the visible exhausted error. Real sleep/wake requires actual power
transition evidence, not only a posted application event or a successful `pmset`
command. A successful process launch, helper compile or headless suite cannot
substitute for these observations. Current formal native result: **pending**.
The baseline uses a real native Quit, verifies no shell revival, then reopens the
same package and selects the original conversation through native controls.
Running and parked workers retain their original engine/turn/worker identities
and must produce their actual completion/collection receipts. A binary file uses
the native file picker; a PNG uses one native **Edit → Paste** menu action.
The guest helper checks the clipboard write result, original PNG readback bytes
and unchanged ownership counter, focuses the exact composer, then requires
unique enabled Edit/Paste menu items with the expected roles, same PID and
foreground app before each public AXPress. It rechecks the clipboard before
Paste and retains `paste-transport-observation.json` on success or refusal.
No keyboard fallback, fixed paste delay or second Paste is attempted. A helper
success acknowledges the menu request, not DOM delivery or durable storage:
the existing full API snapshot, original bytes, native values and saved-label
conditions still decide whether draft collection passed. The earlier keyboard
transport timeouts remain failures of unknown cause; a later menu success does
not establish a product keyboard or WebKit fix. Reloaded original
bytes and the decoded 3-by-2 image dimensions are checked independently of the
visible attachment chips.

`python3 -m unittest tools/test_native_macos_paste.py -v` compiles a temporary
Objective-C translation unit that renames `main` and includes the real helper.
Its headless entry calls only the actual pure clipboard/menu predicates using
in-memory Foundation values (27 positive/negative checks); it never calls the
helper entry, NSApplication, NSWorkspace, AX or a pasteboard. Linking AppKit is
not native acceptance. The thin AX/clipboard wrappers require fresh isolated
ci-macOS evidence bound to the changed helper hash; no host GUI/clipboard test
or earlier private helper result substitutes for that run.
The guest may lock independently of the host. During this incident, guest AX
reported no secure input field, while the user's subsequently authorized direct
UTM control could wake the existing guest window and complete its normal login.
Record the current guest state and actual input attempt; a failed individual
channel does not prove all guest input unavailable. This login recovery is not
application acceptance. Baseline and soak hold a finite, case-owned display/idle
assertion; sleep/wake releases it before actual sleep and restores it afterward.
Cleanup must also reap that exact assertion process without changing the guest's
lock-screen security policy.

A ready observation is a point in time. If an already authorized guest relocks
while control returns to the model, keep the guest input actor's exit/cleanup,
a fresh session check and guarded launch in one bounded invocation. Distinguish
that actor from the finite power owner: waiting for the short wake assertion to
expire before the scenario owns its assertions leaves a handoff gap. Retained
WindowServer timer UUIDs were armed before the new case's power child existed
and later fired during that case despite its valid assertions. A nearby event
or an old unbound child PID alone does not establish that event's owner.

A recovery bridge must be registered in the actual runner's original process
list under its held case lock and incomplete-cleanup latch before recovery.
Keep it alive until a fresh same-birth, direct scenario child acknowledges all
three power assertions; a file's existence, partial JSON or one assertion is
insufficient. Terminate and reap the bridge on takeover; original cleanup owns
all failure, timeout and cancellation paths. A surviving bridge retains the
refusal latch. Regress this through actual `run_case`, `ProcessScope`, its
three-argument preparation-failure fallback, `stop_owned` and lock publication,
including malformed/wrong-owner ACKs and interruption. These are recovery
controls, not a new standalone runner mode or an application acceptance result.
They must share the existing whole-round/work/cleanup deadlines and may not add
a pulse loop or change lock-screen settings.

A direct `Popen` child can retain its PID/birth while its executable changes
from the spawning interpreter to the requested image. Wait for that owned
transition within the existing deadline before freezing full identity; unknown,
wrong birth, unexpected image, early exit and expiry remain refusals. Exercise
the actual kernel identity reader through a headless exec boundary. Keep helper
executable modes through the whole launch chain, including the actual
LaunchServices/Terminal `.command` entry, and check them before triggering it.
A source file passed to an explicit interpreter need not be executable. Regress
the same entry bytes at 0644 refusing before any trigger/claim and at the
intended executable mode passing preflight. Helper-only checks and matching
hashes cannot rule out a transfer-created PermissionError or a never-started
entry; inspect that boundary before waiting for a native-case timeout.

Preserve the new observation frame without another approval delay for the same
identified target and action. A wake image or a power handoff does not establish
lasting unlock. Credential input still requires the actual guest login state;
a refused preflight that never launched is distinct from a failed native case.

An owned `caffeinate` process or even current `UserIsActive`, display-idle and
system-idle assertions do not establish continued guest unlock. A real case
recorded those three assertions with 49 seconds remaining while WindowServer's
dim timer led to a loginwindow DisplayDim lock. Retain the case's PID/birth/poll,
exact owned assertion block and bounded session-event timeline; do not infer a
five-second default when `-t` is present, or attribute the lock to a nearby
capture without causal evidence. Missing lock flags remain unknown. Programmatic
events remain synthetic input; neither posting them nor an activity counter
replaces the original window/action and cleanup checks.

`native_macos_resilience_soak.py` persists an initial identity, fsynced per-tick
results and a final summary. Each tick checks the original engine and running/
parked workers, edits the native composer, waits for the complete saved snapshot,
then restores and independently reads the original text/quotes/file hashes.
Editing, saving and restoration share one action deadline; immediate UI input
does not imply the debounced durable save has finished. Both wall and monotonic
clocks must remain ordered and within `interval + stage-timeout` between ticks;
a tick itself must finish within the action timeout. The interval cannot exceed
that timeout. A separately selected long-run observation retains its actual
duration, checks every gap and hashes the tick ledger. It is not a fixed-duration
obligation for Issue #94. A long wall-clock gap, missing ticks or an elapsed
summary alone cannot establish successful observations.

## Local startup readiness (F-110 / C-001 / C-027)

`cmd/zwai/engine_frontend_test.go` injects preparation failure and actual
startup cancellation before a real serving holder can receive any handoff or
new launch. Its delayed successful preparation checks that the subsequent
replacement still receives its 30-second budget. These are preparation-order
regressions, not proof that every later build/startup must succeed.

`cmd/zwai/engine_boot_test.go` launches an actual offline child that acquires
the data-directory lease and publishes its HTTP metadata after 16 seconds.
It reproduces startup beyond the former 15-second cutoff and verifies the
ready URL belongs to that child. Additional cases check current-attempt log
isolation, the actual exit status, and cancellation that reaps the launched
child. `cmd/zwai/engine_restart_budget_test.go` retains the independent caller
deadline and competing-holder checks before irreversible handoff. After ACK
and stopping the old engine, `engine_startup_forward_test.go` verifies that the
launcher preserves its sole replacement beyond the handoff deadline, attaches
after an actual 31-second delayed lease publication, and retains a live child
with its PID/log ownership-unconfirmed pending result after the cold wait.
`TestForwardReplacementExpiryPreservesChildWhoseOwnershipIsNotYetKnown`
delays the actual child before Acquire until after that wait, then requires
that same PID to acquire and publish a discoverable URL. The competing-holder
case delays that same acquisition, keeps the competitor intact, and requires
the losing child to exit naturally and its Wait goroutine to finish. Neither
busy nor free lock state establishes this child's ownership or authorizes a
forward-only deadline kill. Explicit cancellation still reaps only its child
and retains the cancellation cause.

`TestSpawnEngineRetriesItsOwnFirstReadinessProbeTimeout` delays the real
child's first metadata response by 750ms, beyond the individual 500ms probe,
then requires a later successful probe and a surviving validated child.
`TestSpawnEngineStopsItsOwnUnreachableChildAtTheStartupDeadline` keeps every
probe slow and checks the caller's deadline and child cleanup. The lease
regression retains the unverified recorded identity on connection, status,
body-read and JSON failures; it does not treat that record as readiness.
Competing-holder regressions keep unreachable/mock-mismatch errors immediate
and preserve the independent process.
`engine_startup_cancel_test.go` cancels during real synchronous metadata probes,
including healthy, unavailable and mode-mismatched responses. The launcher's
actual SIGINT path must return a recognizable cancellation, never a late ready
URL or a discovery error, and must preserve the independent lease holder.

```bash
go test -race -count=1 ./cmd/zwai -run 'TestSpawnEngine|TestSpawnStartup|TestInProcessStartup'
go test -race -count=1 ./cmd/zwai -run 'TestForwardReplacement|TestAcknowledgedReplacement'
go test -race -count=1 ./internal/lease -run 'TestDiscover'
```

### Reachable recovery and cancellation

`frontend/e2e/engine-startup.spec.ts` reloads the actual page during restoration,
reopens the original conversation under the existing home-on-reload contract,
and checks its identity, saved draft, disabled Send, continuing progress and
automatic banner removal at readiness. `frontend/e2e/goal-restoring.spec.ts`
starts with a focused goal edit: Enter/blur during restoration cannot submit;
an actual intercepted `409 restoring` keeps its text and original conversation,
with no automatic retry before an explicitly acknowledged save. Component and
store tests cover a pending/rejected ACK, empty clear, duplicate blur/Enter and
navigation while an old acknowledgement is pending. Run those browser cases
with an independent port, data directory and output directory. These headless
UI cases do not replace real-process recovery or ci-macOS native acceptance.

`internal/app/startup_restore_test.go` verifies that a deferred-restoration app
serves metadata before recovery and becomes ready afterwards. Engine, HTTP and
phone startup tests check progress, mutation refusal and durable Stop before
runtime occupation. `cmd/zwai/engine_restore_process_test.go` exercises two real
engine processes and the offline loopback model adapter: the replacement serves
`restoring` immediately while its owned restoration exceeds 30 seconds; reads,
presence and `409 restoring` remain observable, then the original task/worker
continues without another spawn or side effect. This is headless process
acceptance; native window behavior uses the ci-macOS case runner separately.

On 2026-10-24, the isolated ci-macOS runner passed the actual
`go run ./cmd/zwai desktop --mock` command from an exact source copy of
`75ccd839a303b66f796e3c25d9f377b07fbef030` plus all 33 original dirty entries.
Native text entry and one Send produced an offline two-worker turn with matching
tool-output bytes and Trace; all 65 served assets matched the freshly built
bundle, and a PID-bound screenshot showed the final result. Source/index/status
remained unchanged. The cold-source round took **159.069 seconds**, including
**11.398 seconds** of complete process/data cleanup; first source transfer and
admission brought the measured total to **161.316 seconds** within its separate
900-second budget. This accepts the normal checkout launch path. Recovery beyond
30 seconds remains headless evidence above; this is neither a formal ZIP release
nor renderer-fault acceptance. Earlier CG multi-window refusals remain retained
without an established product cause.

```bash
go test -race -count=1 ./internal/app ./internal/server ./internal/remote ./internal/engine -run 'TestDeferredRestore|TestRestoringEngine|TestStopBeforeRestore|TestRecoveryServes|TestPhoneRecovery'
go test -race -count=1 ./cmd/zwai -run 'TestReplacementListensWhileRecoveryExceedsThirtySeconds|TestAcknowledgedReplacement|TestForwardReplacement'
```

### Mixed worker roster and human-pause replacement (Issue #102)

`cmd/zwai/engine_large_roster_process_test.go` and its fixture exercise actual
old and replacement processes, SQLite, the Registry and a keyless loopback model.
349 historical finished workers are explicitly seeded as historical events;
two live/parked workers and the human question are created through real tools.
The old engine's actual `PrepareRestart` must checkpoint all 351 identities.
The tests retain task/call identities, historical results and the future wake,
verify an uncertain write by a real read before completion, and reject duplicate
answers. The second case explicitly stops its identified restoring child after
model work is observed, then cold-recovers the same data without reseeding.
This is explicit cancellation, not a post-ACK deadline kill or a product crash.

The test-only helper records real indexed-checkpoint, filtered and full-body
query counts and stage timings. Counters remain active through the resumed
bootstrap; the parent requires fresh live/parked worker requests beyond that
attempt's baseline and waits for the actual ask waiter via the read-only thread
list, then receives the counter-freeze acknowledgement before requesting Trace.
`engine_large_roster_probe_checks_test.go` challenges the observer with real
full-thread/turn queries and failed generation writes. Restored ask lookup and
Stop separately regress zero repeated body reads in
`internal/engine/restore_ask_reads_test.go`. Early accepted answers and successive
questions retain the existing restart-answer replay regressions.

Handoff/listener readiness keeps its shared 30-second target; restoration and
total work are measured separately. This mixed-roster cardinality case does not
reproduce the large payload benchmark below and does not accept a native window
or installer. Keep each failed attempt, model inputs, original/new process logs,
Trace, probe and cleanup receipts separately from a later successful run.
`ZWAI_LARGE_ROSTER_EVIDENCE` optionally retains those private files; omit it for
ordinary disposable test data. No real model or host GUI is used.

```bash
go test -race -count=1 -timeout 8m ./cmd/zwai -run 'TestReplacementRestoresLargeRosterWithLiveParkedAndHumanPause|TestCancelledLargeRestoreReapsOwnedChildAndColdRecoversSameWork|TestLargeRestoreProbeCounts'
go test -race -count=1 ./internal/engine -run 'TestRestoreBindsTheOriginalQuestion|TestRestartReplaysAnAnswerAccepted|TestRestartReplaysAnAcceptedAnswer|TestRestartDoesNotApplyAnEarlierAcceptedAnswer|TestLateAskAnswer'
```

### Large-history restoration measurement

`TestIndexedEngineStartupScalesWithPendingConversations` starts real engine
children against an isolated SQLite library of 317 conversations and
1,207,770 historical events. The first process builds the legacy generation
projection. Later processes observe actual queries from listener publication
through the ready lease. This timing test uses a non-race process. It asserts
zero history reads for settled conversations, ready within one second with zero
pending and within ten seconds with ten pending, and completion of all twelve
original turns in another round.
The probe counts the bounded graph pending lookup separately because it reads
only identifiers and sequence positions. A real Store fixture verifies that
a full history read and a graph lookup augmented with a body column both
still count against the history budget.
The offline mock avoids network wait and native UI. The 2026-11-25 macOS run
measured 2.011 s for first upgrade after listening, then 0.011 s, 1.247 s and
1.155 s for zero, ten and twelve pending conversations, respectively.

The targeted race tests cover trigger rollback, per-conversation migration
retry, rewind invalidation, parked worker selection, backup import and search
backfill starting after readiness. The app tests inject a scan failure in a
pending recovery candidate and verify WAL release. Parked-worker failures
retain their checkpoint and future wake, with a warning, failed Trace receipt
and a ready engine.

```bash
go test ./cmd/zwai -run '^(TestIndexedEngineStartupScalesWithPendingConversations|TestIndexedStartupProbeMeasuresHistoryAndGraphMetadataSeparately)$' -timeout 4m -count=1 -v
go test -race ./internal/store ./internal/engine ./internal/app ./internal/backup -run 'TestStartup|TestSettledParkedCheckpoint|TestSemanticStartupBackfill|TestPortableBackupRecreatesRecoveryPointers|TestNew(ReportsParkedRecoveryFailure|RejectsFatalRecovery)' -timeout 2m -count=1
```

`BenchmarkRestoreSnapshotLargeHistory` uses 100,001 historical tool-result rows
(each 1,080 bytes) and two checkpoint bodies of 2,240,246 bytes each. On the
2026-10-24 Apple M3 Max run, three repetitions measured **125.695 ms/op**,
**9,018,429 B/op**, **325 allocs/op** (fixture creation excluded). This measures
snapshot construction.

`BenchmarkRestoreToGenerationLargeHistory` in
`internal/engine/restore_bench_test.go` reuses that fixture and times actual
`Engine.Restore` through both its return and receipt of the restored worker's
unchanged 1,120,000-byte history by the offline loopback HTTP model adapter.
On the 2026-10-24 integrated-source run with `GOMAXPROCS=4`, one repetition
measured **203.468 ms/op**, **51,397,968 B/op**, **9,706 allocs/op**; the
corresponding race run measured **3.075371 s/op**, **55,968,792 B/op**,
**10,337 allocs/op**. Both met the unchanged 10-second model-input budget.
The earlier 485.068 ms observation used the separate startup branch, before
integration exposed two full-turn budget reads; it does not describe this source.
The assertions retain thread `large`, turn `original-turn`, worker
`original-worker` and role `inspector`, observe its durable `generation_started`
and actual HTTP input, and reject another worker identity or tool-call replay.
Both recovery query counters must be one (latest checkpoint and filtered event
scan), with zero unfiltered full-event reads through the model-input boundary.
Count unfiltered `turn_id` reads as well as `seq` scans: ignoring the former
hid two reads of roughly 108 MB of tool history each.
The process observer counts the resumed manager's bounded graph receipt lookups
separately from recovery snapshots. Its regression issues both real queries while
the observer is active and still requires a single recovery snapshot.

`restore_budget_snapshot_test.go` and `internal/store/recovery_test.go` preserve
both correction allowances, checkpoint ordering and turn/manager identity; an
actual HTTP model request follows the new durable human Continue receipt. The
startup snapshot cannot substitute for that later receipt.

The actual-recovery fixture disables auto-title and memory, never starts the
scheduler, and blocks model responses. Setup and cleanup are outside the timer:
registry `Cleanup` followed by `Wait` confirms worker exit before engine shutdown
joins the manager. These are local observations, not native startup, whole-task
latency or a guarantee for arbitrary user histories.

```bash
go test ./internal/engine -run '^$' -bench BenchmarkRestoreSnapshotLargeHistory -benchtime=3x -benchmem
go test ./internal/engine -run '^$' -bench '^BenchmarkRestoreToGenerationLargeHistory$' -benchtime=3x -benchmem
go test -race ./internal/engine -run '^$' -bench '^BenchmarkRestoreToGenerationLargeHistory$' -benchtime=1x -benchmem
```

## Phone hub startup independence (F-210 / C-006)

`internal/remote/host_start_test.go` holds a loopback registration request
open while exercising local lifecycle operations. `internal/app/startup_remote_test.go`
starts the real app against that blocked hub and checks a successful local
`/api/meta` response before registration completes. Remote lifecycle tests
must also preserve cancellation and reject late results after Stop/Reload.
These offline checks do not replace opening the actual native window.

```bash
go test -race -count=1 ./internal/remote -run 'TestHost'
go test -race -count=1 ./internal/app -run 'TestNewDoesNotWaitForRemoteRegistration'
```

## Scheduled-check failure and worker ownership (F-130 / F-150 / C-009 / C-027)

`ScheduledCheckCorrection.tla` checks one original scheduled turn, one
replacement and the empty-reply correction receipt. The fault switches
restore the lost allowance at replacement and a corrective dispatch after
storage refusal. The current model reaches a successful correction, a second
empty reply after replacement, storage refusal, and Stop after admission.
`TestScheduledEmptyReplyCorrectionSurvivesEngineReplacement` keeps the original
turn and run while replacing the engine with a fresh store connection during a
real loopback model request. `TestScheduledEmptyReplyCorrectionRequiresDurableReceipt`
uses a SQLite insert refusal and asserts the model received only the initial
request. The snapshot regression checks recovery uses the filtered events
already loaded for this turn.

`internal/engine/schedule_worker_ownership_test.go` runs the real Engine,
Registry, ADK graph and OpenAI HTTP adapter against a keyless loopback SSE
fixture. A first successful check spawns and parks a worker whose real model
request remains open. A later check exhausts its single no-activity
continuation; the turn/run must remain error/unread while the worker remains
running. The next wake must reuse its registry, ID and original HTTP request,
and the retained worker must finish naturally without a cancellation error.
The goal-only case consumes a one-shot and checks that its valid standing goal
is neither blocked nor immediately retried. HTTP 400 and exhausted 429 tests
prove isolation does not depend on an error-text match or bypass the existing
bounded retry/shared-backoff path. Other cases require actual HTTP cancellation
after Stop, final-wake cancellation/pause, consumed one-shot without an owner,
or an inactive goal. Receipt assertions bind exact owner/worker IDs to a
persisted event before the manager's terminal error.

Lifecycle fixtures must recognize the exact tool-free classifier protocol
and disable unrelated memory review. For a known answer with no scheduling
claims, the ordinary request uses `{"claims":[]}`. The scheduled-result
request also requires `"scheduled_result":"answer"`. A confirmed preamble
uses `"scheduled_result":"preamble_only"`. Keep claims-only output examples
out of the extended policy prompt so both instructions agree.
Terminal-failure cases use the real scheduled no-activity limit or an explicit
manager HTTP refusal. A plain-text fallback is invalid classification output;
it exercises pending service recovery rather than terminal ownership. The first
2026-10-25 full race run exposed this fixture defect: three ownership tests
stalled in their initial successful-check setup, before their intended failed
check. Retain that first failure when validating the repaired fixture.
Direct manager fixtures must execute the exact Registry and turn registered in
the runtime. `TestIndependentManagersDiscoverAndNegotiate` queues peer notices
into its actual receiver Registry before that manager starts; a dummy owner
would retain an undrainable inbox and repeatedly supersede accepted answers.
The later full-race timeout exposed this separate fixture defect, with valid
classifier JSON throughout. `TestManagerFixtureRejectsAnExistingDifferentOwnerBeforeModel`
requires the test helper to return an identifiable ownership error before any
model call and preserve the existing owner for both Registry and turn mismatch.
`TestScheduledClassifierOutageKeepsTheOriginalWorkerUntilRecovery` separately
returns a real classifier HTTP 503, verifies the original turn, registry, worker
ID and worker HTTP request remain active without terminal/cleanup events, then
restores the service. Only classification repeats; the manager and worker are
not restarted, and a later human Stop still cancels the worker request.

`internal/engine/worker_ownership_test.go` covers executable-goal and wake
selection (including plan mode with an active but non-executable wake),
receipt write failure, resource/watchdog exclusions, owner/Stop
revocation around finalization, and restart from failed scheduled turns. A
valid recovery needs a checkpoint, current ownership and a valid explicit
receipt; absent/malformed/other-agent receipts and revoked owners do not revive
workers. Recovery executes the original worker without rerunning or rewriting
the failed manager turn.
The actual `PrepareRestart` → new engine → `ResumeParkedWorkers` boundary also
runs through the loopback HTTP fixture, preserving the error/unread run and
future wake. A receipt arriving after the manager's terminal event cannot
authorize recovery; a later Stop still revokes an earlier valid receipt.

`internal/engine/worker_ownership_order_test.go` blocks the real cleanup
event's storage callback while another goroutine tries to take/occupy the
next registry and start its worker. Stop, final-wake cancellation and
finalization must all keep that new claim behind the old global cleanup's
durable publication. After release the old worker stops and the new worker
remains running. This prevents live/replayed cleanup from stopping an unrelated
replacement worker even though cancellation only targeted the old registry.

`frontend/src/lib/transcript-worker-ownership.test.ts` covers live/full/roster
replay, current output and pending tools, actual completion, human interruption,
cleanup, unrelated turns, malformed receipts and rewind. Ordinary parent
errors retain their prior behavior. `frontend/e2e/schedule-worker-ownership.spec.ts`
uses the actual engine and model HTTP adapter: the failed check remains visible
and unread, Agents stays running before and after reload, and the next check
collects that same worker's real completion with no replacement model request.
The fixture sets an explicit schedule title and verifies that composer
predictions are off. A prediction is a separate tool-free model call and
would otherwise increment the fixture's worker count.
The JSON receipt belongs in Trace, never the visible conversation. This browser
test does not substitute for a native application-window walkthrough.
`internal/tui/client_worker_ownership_test.go` keeps the same receipt out of
terminal notices while preserving ordinary notice compatibility.

```bash
go test -race ./internal/engine -run 'WorkerOwner|ScheduledFailure|FailedCheckOwnership|FinalizationRechecks|RetainedWorkerRecovery|FailedScheduledCheck|FailedOneShotCheck|ScheduledManagerModelError|ParkedWorkerCleanup'
cd frontend && npm test -- src/lib/transcript-worker-ownership.test.ts
cd frontend && ZWAI_E2E_SCHEDULE_WORKER_OWNERSHIP=1 npm run e2e -- e2e/schedule-worker-ownership.spec.ts
```

## Worker output identity and history overlap (F-130 / C-003)

`signal_identity_test.go` and `internal/engine/accumulator_identity_test.go`
exercise a controlled Registry/ADK worker stream across manager returns and
notification-sink changes. Reasoning, answers and checkpoints retain one
`message_id`; a new model round, resumed stream and another worker do not share
it. Tool calls and results retain their original pairing. Store reopen and
legacy-schema migration, remote projection and event-to-notification adapters
must preserve the optional field without fabricating it for old events.

`frontend/src/lib/transcript-message.test.ts` covers live/replay checkpoint
replacement, distinct outputs with identical text, stale snapshots and
per-output burst coalescing. `frontend/src/store/app-stream-history.test.ts`
controls both historical/live arrival orders, exact stored identities below
the current cursor, side effects, paging, rewind and conversation changes.
History requests freeze a local generation so a response begun before rewind
cannot restore deleted events beyond the client's cursor. A delayed history
snapshot preserves newer explicitly identified live output, including before
its first durable checkpoint, without reviving stopped workers or an older
model output.
`frontend/e2e/agent-history-overlap.spec.ts` verifies the visible Agents flow,
tool details and reload through controlled offline event responses.

```bash
go test -race -timeout 25m ./...
cd frontend && npm test -- src/lib/transcript-message.test.ts src/store/app-stream-history.test.ts
cd frontend && npm run e2e -- e2e/agent-history-overlap.spec.ts
```

The [cancellation evidence](diagnostics/issue88-cancellation-evidence.md)
records what was verified from existing Trace and read-only storage. A model
call's `context canceled` string alone cannot distinguish handoff, parent-turn
cleanup, human interruption or an upstream failure.

## UI message catalogs

Worker failure translations live in `frontend/src/lib/messages-agent-failure-en.ts`
and `messages-agent-failure-zh.ts`; the main `messages-en.ts` and `messages-zh.ts`
catalogs compose them without changing message keys or values. `i18n.test.ts`
checks catalog key parity, while `agent-failure.test.tsx` checks translated
failure details and their recovery-settings links. Run them with
`cd frontend && npm test -- src/lib/i18n.test.ts src/components/app/agent-failure.test.tsx`.

## Automatic restart handoff (F-110 / C-027)

`internal/engine/retry_restart_test.go` runs a command before a model
failure and interrupts a second command during the retry. The replacement
must send the original input, the first command's result and the unknown
outcome of the second command exactly once to the manager over HTTP. A cold
start also covers repeated retries, an older checkpoint, later terminal
events and explicit Stop. An old error cannot authorize handoff after a
retry loses its terminal writes. Store and engine tests reject a skipped
or failed retry write before any broadcast or new request.

The `retried` subtest of `TestRestartReplacesTheRealProcessAndResumesTheSameTaskWithin30Seconds`
uses the HTTP retry endpoint and two real engine processes. Check the
same turn and worker IDs, one external write, a fresh manager generation
after `restart_resumed` and the verified final answer. The conversation
diagnostic `engine_restore` alone cannot establish continued execution.

`TestRestartBlockedWorkerLeavesTimeForDurableCheckpoints` runs a real worker
tool through Registry and ADK. The tool stays blocked through acknowledgement,
while the final SQLite checkpoint takes over one second to write. The test
checks that `ready` arrives before the parent deadline and the checkpoint
contains the original unknown call and the other worker's confirmed result.
`TestRestartSummaryDeadlineCapsWaitAndReservesTimeForWrites` checks the exact
three-second cap and the shorter wait when the parent has less time left.
`TestRestartExpiredFinalWriteDoesNotAuthorizeReplacement` expires the actual
final write and verifies that retry can save the retained checkpoint.
The `EngineLifecycle` model checks the budget allocation with the historical
summary-wait fault and reaches acknowledgement after saving an unknown call.

`internal/engine/recovery_context_test.go` crosses durable parked-worker
`Engine.Restore`, Registry/ADK and a local HTTP model adapter. It checks that a
structured checkpoint's later observation and tool receipt reach the first
worker request once, while two distinct same-text events remain two. Independent
summary, unread inbox, unknown-effect warning, tool-call identity, model binding,
generation and uncollected state remain intact; legacy seed-only recovery is a
separate control. The original bug produced two copies of each unique tail item
and four of the two same-text events. A cropped-call case also requires its
orphan receipt exactly once as historical data, with no fabricated call or
unpaired Tool message. `handoff_orphan_test.go` checks lossless body/identity
projection, runtime provenance, current-task fallback, same-text distinct
receipts, valid pending tool groups and control-cue text inside tool output.
This is recovery correctness evidence,
not an explanation of the AppWorld cohort, which had no restart checkpoint.

Issue #101 regressions must use the real manager Registry middleware: directly
calling `AskUserTool` does not run the handoff unknown-result conversion.
`internal/server/restart_ask_http_test.go` drives a loopback provider, HTTP
restart, a new engine on the same persisted data, named SSE recovery, the
original human answer and duplicate refusal. The replacement cannot call its
manager before that answer. `cmd/zwai/engine_restart_ask_acceptance_test.go`
also replaces actual executable processes. It records and checks the 30-second
handoff/listen target as soon as the replacement lease appears, then separately
waits at most 10 seconds for metadata `startup=ready` and the same running turn's
human pause before answering. Original turn/call identity, manager call counts
and the single confirmed result remain required. Legacy tests retain
both result/checkpoint orderings and accepted-answer precedence; ordinary
external-tool unknown outcomes remain unknown. PC/phone reducers and their
actual history/live adapters must retain confirmed answers and only re-open
an uncertain ask on the explicit recovery event. Checkpoint content stays on
the host; `ask_recovered` carries only the original public questions.

```bash
go test -race -count=1 -timeout 8m ./cmd/zwai -run '^TestRestartRealProcessPreservesTheOriginalUnansweredAsk$'
```

`handoff_test.go` and `internal/engine/restart_test.go` cover shared deadlines,
worker/tool admission, structured histories and unread inboxes, real completion
versus handoff, watchdog budgets, active/parked workers, human pauses and
checkpoint failures. `internal/engine/restart_parked_test.go` proves actual
worker execution after restart while the manager remains completed and its
future wake stays unchanged. Lifecycle helpers `mustCreateWake` and `armDueWake`,
and the parked-restart fault fixture, create explicitly titled waits. Fixtures
that replace the provider pool, register/remove database callbacks or close
storage must not also start unrelated asynchronous title work. Helper assertions
keep `TitleAuto=false`; automatic schedule-title tests use `CreateSchedule`
directly. This isolates fault injection without changing runtime title generation
or weakening race checks.
`internal/remote/restart_test.go` prevents private
checkpoint bodies leaving the PC. `internal/server/restart_http_test.go` covers idempotent
HTTP acknowledgement, readable status, same-origin refusal and admission errors.
`internal/server/restart_answered_ask_http_test.go` sends an invalid question
through the real model/Registry boundary, answers a subsequent valid question
over HTTP, then checkpoints after the successful result reaches manager history.
The replacement uses the indexed, filtered `App.Restore` path: the original turn
continues with exactly one copy of its answer and the earlier failure receipt,
without another human wait. `internal/engine/restart_answered_ask_test.go` also
checks earlier invalid, unknown and cancelled calls, missing/conflicting current
identities and invalid accepted answers. The existing ambiguous legacy-wait
tests still refuse recovery when the pending question cannot be identified.

`TestHTTPRestartContinuesAnsweredAskAfterAnEarlierInvalidQuestion` covers a
real replacement server with an answered tool call. Checkpoint tool calls and
reasoning survive, while a prior draft’s private answer marker is cleared from
the next generation input. The original private answer receipt keeps its identity.

`TestRestartStorageFailureKeepsDiagnosticsAndCanRetry` registers its private
checkpoint-write failure callback before starting any runtime or HTTP goroutine.
The actual offline worker reaches checkpointing; failed storage returns a
non-success HTTP response, leaves `failed` readable with the original turn's
Trace and rejects new work with `409 restarting`. Clearing only the atomic
failure switch allows the same handoff to return `ready` with one original-turn
checkpoint and no additional turn. This verifies retained diagnostics/retry,
not continued worker execution after a failed handoff. The launcher test
`TestReplacementStopsOnlyAfterTheCheckpointAcknowledgement` separately proves
that a failed acknowledgement does not authorize killing the old lease holder.
`TestNewRejectsFatalRecoveryAndClosesItsDatabase` retains a valid SQLite schema
with an invalid integer in a thread row: migration succeeds, actual recovery
fails decoding `ListThreads`, and `App.New` returns the fatal error and no app.
Changing the database out of WAL mode then proves its failed app closed the SQL
connection. Isolated source-overlay negative controls omit that cleanup and
hide the failed restart stage; both assertions fail before testing the unchanged
production behavior.

```bash
go test -race ./internal/app ./internal/server -run 'TestNewRejectsFatalRecoveryAndClosesItsDatabase|TestRestartStorageFailureKeepsDiagnosticsAndCanRetry' -count=1
```

`TestRestartLateWorkerToolResultStaysUnknownAfterRegistryClose` keeps late
cancelled tool results unknown even after the registry has closed;
`TestRestartLateUnknownReceiptKeepsItsCallIdentity` replays both unknown and
confirmed late receipts for managers and workers without losing call pairing.
`TestRestartCannotCancelATurnBetweenItsFinishChecks` gates the real manager's
outcome read while `PrepareRestart` takes ownership; it prevents restart from
turning completed work into a human cancellation.
`internal/engine/restart_finish_ownership_test.go` exercises restart at the
normal completion/worker parking boundary and while terminal persistence is
blocked after idle closes. It also checks deadline failure and retry without
partial runtime abandonment; readiness cannot precede durable finalization.
`TestRestartRejectsAnUnstoredNormalCompletion` injects terminal-event and turn
status write failures into a real completed run. Replacement must report the
missing durable completion instead of accepting an idle runtime as ready.
`internal/engine/restart_answer_replay_test.go` sends real answers before the
waiter arms and across a new question, then checks cold-replayed tool results
and model input. `TestRestartCheckpointRetainsAnAcceptedAnswerBeforeTheWaiterReadsIt`
also holds the real loopback model response after receiving the recovered
call/result pair. While that turn remains running, it checks the accepted
answer's checkpoint, matching durable tool result and exact adapter input;
waiting for the whole turn to finish would test a different boundary. The
barrier in `internal/engine/restart_answer_barrier_test.go` releases on cleanup
or request cancellation. Run this target with
`go test -race -count=1 ./internal/engine -run '^TestRestartCheckpointRetainsAnAcceptedAnswerBeforeTheWaiterReadsIt$'`.
`internal/engine/restart_inbox_replay_test.go` checks unread
messages, distinct steering sequences and peer roles survive exactly once.
`internal/app/restart_parked_failure_test.go` opens real saved checkpoints with
a missing provider or exhausted watchdog; startup must report failure without
inventing work, changing the completed manager or advancing its future wake.
`frontend/src/lib/transcript-stop.test.ts`,
`frontend/src/components/app/panel-stop.test.tsx` and the restart UI E2E cover
cleanup/interruption, stopped grouping, terminal ordering and persisted replay.
The stop reducer regressions deliver cancellation and successful `finished`
events after `cleanup` or `interrupted`, including late `agent_message`,
`delta`, `reasoning_delta`, `tool_call` and `tool_call_delta` immediately before
completion. Stopped status, activity and stop time remain unchanged in live,
full-history and roster replay. Explicit `spawned` resume then allows new output
and `finished` to complete normally; existing parked-worker live-output recovery
is retained. `transcript-goal.test.ts` models that legacy derived `done` state
directly: a real `cleanup` cancels execution and is never a stale roster tick.
The replay UI fixture also places late messages and tool calls
between Stop and completion. The real Stop E2E in
`frontend/e2e/restart.spec.ts` waits for both worker `finished` events to be
persisted before checking the stopped roster and reloading, so a fast UI check
cannot miss the late-completion race. Those original events remain in Trace;
these checks only constrain the frontend's derived worker state.

`cmd/zwai/engine_restart_acceptance_test.go` builds real race-enabled binaries,
starts an old engine and a new shell on one temporary data directory, and
measures process replacement and original task/worker restoration against 30s.
Its keyless loopback model drives a real shell tool with a single filesystem
side effect; recovery must retain the unknown call identity, inspect the effect
and finish without repeating the write. It rejects replacement user turns,
worker twins, false completion and terminal confirmation prompts. Binary build
time precedes the measured restart. `go test -short` skips this expensive real
process gate; a short run cannot substitute for the full acceptance.
The ordinary process tests copy the same build into old/new executable paths;
they do not establish historical-version compatibility.
`cmd/zwai/engine_upgrade_acceptance_test.go` is a separate opt-in old→new gate.
It skips unless both `ZWAI_UPGRADE_OLD_BINARY` and `ZWAI_UPGRADE_NEW_BINARY` are
explicit absolute executable paths, rejects equal bytes, and records both hashes.
All engines use fresh private data/workspaces and a keyless loopback model.
`-race` instruments the test harness; supplied executable bytes retain their
original build modes and are not silently rebuilt with instrumentation.
It verifies the old database lacks `pending_schedule_answers`, the replacement
creates it, the same turn/worker/generation is restored and collected, and one
real persisted shell effect is inspected without repeating its write. Separate
private cases preserve the original unanswered ask and iteration-cap permission
wait; only the actual answer/Continue permits the next manager request. Manager
continuation is counted separately from tool execution. These cases cover an
active worker; they do not claim historical-version finished-worker or native
window acceptance. Private replacement leases are stopped before the next case.
The historical gate requests the old engine's real restart API, requires its
durable `ready` acknowledgement, joins that owned child, then starts and joins
the candidate as a directly owned engine child. It does not claim coverage of
the complete historical automatic launcher; the ordinary same-build process
gate exercises that separate shell path. A historical development binary may
retain its original frontend source path even with private data. Record that
checkout's tracked state and built-asset hashes before/after the opt-in run.

The 2026-10-25 private cross-version run passed all three cases under `-race`
(30.602s): old SHA-256
`357f79ed3f27219faffbfddcdcc9dc1f01ee1491a8ed319d11350b1c1b78c224`, candidate
`28ea3bc0da239611f6f9ac6e483c9c4bcf7c2830071597047a67944cf85cdeb4`.
The active worker retained ID `verifier-1` and generation 1, its persisted write
and verification each occurred once, and the original turn resumed within
18.835s. All six owned engine children exited normally. The original checkout
remained at `224864e` with no tracked changes; all 66 existing built assets
retained their hashes. The old child rebuilt the same asset bytes once and
added the missing ignored `frontend/dist/.source-stamp`; this is recorded as an
observed preparation effect, not an unchanged-directory claim.

```bash
ZWAI_UPGRADE_OLD_BINARY=/absolute/historical-zwai \
ZWAI_UPGRADE_NEW_BINARY=/absolute/candidate-zwai \
go test -race -count=1 -timeout 3m -v ./cmd/zwai \
  -run '^TestUpgradeOlderEnginePreservesPrivateWorkAndHumanPause$'
```

`cmd/zwai/engine_restart_budget_test.go` checks caller deadlines against real
blocked startup and lease competition, including cleanup of owned resources.
Native acceptance must use private data even when LaunchServices reopens the
bundle without arguments. A default-directory launch invalidates that scenario;
application startup or a backend script alone is not native-window acceptance.

```bash
go test -race -timeout 5m ./cmd/zwai -run TestRestartReplacesTheRealProcess -count=1 -v
go test -race ./internal/engine ./internal/server -run Restart -count=1
cd frontend && npm test -- --run src/lib/transcript-restart.test.ts
```


## Phone model catalog refresh (F-220 / C-006)

`internal/remote/catalog_refresh_test.go` uses `provider.New` and loopback
HTTP model endpoints so the test exercises the real discovery adapter, not
the provider mock's saved catalog. It distinguishes the network-free `catalog`
from explicit `refresh_catalog`, including newly available and removed default
models, all-or-error results, bounded discovery, frame limits and secret/config
isolation. `internal/remote/pump_catalog_test.go` checks that refresh cannot
stall conversation RPCs or outlive its link.

`mobile/src/lib/use-model-catalog.test.ts` covers current-link/generation
ownership, loading, retry and old-host errors; picker/composer tests retain an
explicit selection when refreshed choices change. `mobile/e2e/model-refresh.spec.ts`
drives the offline phone UI from both a PC conversation and New chat. It proves
the web shell interaction, not packaged native-device acceptance.

The disposable iOS layout fixture also runs
`BindFlowTests/testModelRefreshReplacesNamesAndKeepsExplicitSelection`,
`testModelRefreshFailureKeepsChoicesAndCanRetryLocally` and
`testModelRefreshLegacyHostFeedbackDoesNotBlockConversation` from
`mobile/e2e/ios-wait-layout.swift`. Use the matching `IOS_LAYOUT_QUERY` in
`mobile/README.md`, retain the packaged app's screenshots and accessibility
attachments, and inspect the reached model picker. A private development
package retains its source fingerprint separately from any public batch SHA;
these checks neither upload a build nor accept another release's installer.

```bash
go test -race -count=1 -run 'TestRefreshCatalog|TestCatalogRefresh' ./internal/remote
cd mobile && npm test
npm run lint && npm run build
npx playwright test e2e/model-refresh.spec.ts
```

## Historical worker state (F-130 / F-150 / C-019)

`internal/workerstate/snapshot_test.go` keeps runtime snapshots separate from
human messages and real tool pairs. `internal/engine/worker_roster_test.go`
regresses a large finished roster without fabricating new spawn calls.
Goal/schedule continuation, auto-compaction, retries and restart must retain
IDs, roles and current states through the same System JSON snapshot; an old
snapshot is replaced rather than accumulated.

`frontend/e2e/worker-roster-history.spec.ts` drives the real engine, model HTTP
adapter and desktop Web UI against `frontend/e2e/worker-roster-fixture.ts`, a
keyless loopback-only model fixture. It
finishes a worker, sends a later message, checks the existing worker with
`wait_agents`, and verifies zero creation events/calls on that later turn.
It also reloads the visible result and opens its Trace. This proves the
offline path and recorded evidence; it does not promise a real model will
never choose to delegate.
The same fixture exercises Run now and an automatic scheduled fire: each
queries the original finished worker and records no new spawn.

`internal/engine/worker_lifecycle_facts_test.go` supplies a false creation
claim with zero lifecycle events, then checks summary input, stored summary,
goal wrap-up and memory review against the real turn-attributed zero. It also
distinguishes first creation from repeated/restored IDs and paired refused
calls, and retains evidence before long prose under the input cap. The
deterministic rows survive even if the summarizer repeats a false count;
existing prose is labelled as claims rather than cleaned by business keywords.

`internal/engine/compact_evidence_test.go` and
`internal/server/compact_evidence_test.go` keep generated facts in persisted
briefings and model input while manual/automatic `compacted.summary` contains
only the prose shown in the compressed-context preview. Thread API views do
not expose the raw internal summary fields. The offline reviewer tests in
`internal/provider/mock_briefing_test.go` derive a task from framed human/user
source text after `Conversation to review` and submit the batch protocol.
A lifecycle preamble, even one containing source-looking seq text, cannot become
a quoted write source or make distinct tasks create the same scripted memory.
The shared source parser is `internal/provider/mock_review_source.go`.
The mock helper is not an authorization boundary: the engine still checks its
proposed seq and exact quote against the admitted effective source events.

```bash
go test -race ./internal/workerstate ./internal/engine -run 'WorkerRoster|FinishedRoster|Snapshot|WorkerFacts|WorkerClaims'
go test -race -count=1 ./internal/provider -run 'TestMock(Reviewer|ReviewSource|LibraryReviewer|SessionBriefing)'
cd frontend && ZWAI_E2E_WORKER_ROSTER=1 npm run e2e
```

Concurrent runs follow the [E2E isolation rules](#end-to-end-tests).

## Memory review provenance and commit (F-420 / C-025 / C-012)

`internal/engine/task_memory_read_test.go` holds the first manager or
worker request and changes a memory switch. Check subsequent tool schemas,
exact returned content and skill usage, including planning and shared
skills. Withdraw access while a topic source is being resolved and check
that the full result is withheld. Keep the original catalog and revision
test in `skill_receipt_http_test.go` green across a conversation move.

`internal/engine/task_memory_scope_test.go` changes memory settings or
moves a conversation while the manager's HTTP response is pending. Compare
both tool results, the next provider offer and both projects' stored state.
Repeat with unchanged settings, with restored access and with a cancelled
scope check. Run these with the manager, planning and review suites.

`internal/engine/review_scope_test.go` pauses the HTTP reviewer and queues
work behind a busy project. Cover current project membership, deleted sources,
settings changes, automatic versus manual admission, skill folding and the
shared catalog. Change policy between proposal validation and publication.
The browser scenario in `frontend/e2e/memory-review.spec.ts` disables automatic
review during a response, checks the refusal live and on reload, and compares
the stored note text and revision. Exercise these with the review suite below.

`TestAutomaticMemoryReviewRecoversAfterAccountDiscoveryOutage` interrupts the
actual account bootstrap before a turn finishes. It observes a streamed
reviewer request and a committed note after fresh authorization. Outage and
revocation cases retain their failure in the same turn with zero model requests
and no note write. `TestOpenedAccountChatRechecksDiscoveryBeforeAnyModelRequest`
covers the same preflight on an already-open account model, including
cancellation and withdrawal of its role, model or wire adapter.

The 2026-10-29 Issue #130 local candidate passed the full Go race suite with
94.9% engine and 98.6% memory package coverage. The new proposal preflight and
aggregate refusal functions measured 95.2% and 100%; the new capacity preview
and changed memory receipt functions measured 100%. These are execution
coverage measurements, separate from the frozen-fact repair assertions below.

Memory-review details retain committed content in the event instead of reading
the current file. `internal/engine/review_change_details_test.go` covers complete
add/replace/remove text beyond the preview cap and a later human edit;
`internal/memory/change_test.go` checks real note/skill tool snapshots.
`frontend/src/components/app/review-status.test.tsx` checks collapsed/open/close,
addition/deletion marks, partial success, preview-only records and localization.
`frontend/e2e/memory-review.spec.ts` exercises the real reviewer, named SSE
notice, full deleted text, persisted snapshots and replay after reload. Run it
with `ZWAI_E2E_MEMORY_REVIEW=1`, a private `ZWAI_E2E_PORT` and
`ZWAI_E2E_DATA_DIR`, and a separate Playwright `--output` directory.

`memory-move-*` checks preservation, independent copies, partial receipts
and reuse of a saved destination. `internal/memory/reclassify_identity_test.go`
exercises actual links from the notes file to a skill, linked skill path
components and occupied legacy temporaries (file, symbolic and hard links).

`internal/memory/reclassify_test.go` checks source-preserving moves, negation /
numeric / condition changes, complete-text demotion, destination conflicts,
capacity, failure after saving the target, partial deletion receipts and
idempotent/concurrent retry. `internal/engine/review_reclassify_test.go` runs
the actual offline reviewer/tool graph and checks post-turn tool isolation;
`internal/server/memory_reclassify_test.go` checks HTTP report and original-turn
Trace. `cmd/zwai/cli_trace_memory_test.go` runs the real CLI over stored
review outcomes, preserving partial writes and candidates alongside errors.
The offline script uses explicit step markers, not a semantic classifier.
`frontend/e2e/memory-boundary.spec.ts` checks both languages, usage / thresholds
and the requested tidy UI. Each test pins and restores server-side locale as
well as its private browser storage; localStorage alone cannot override config.
`frontend/src/lib/review-diagnostics.test.ts` distinguishes committed note and
completed move receipts from a skill-only partial promotion while retaining
post-turn note summaries. `frontend/e2e/memory-tidy-partial.spec.ts` makes only
its owned skill parent read-only under an ordinary POSIX user, then runs the
real offline model/tool/SSE path: the note survives source cleanup failure,
Memory lists the saved write without a completed demotion, and the original
turn's English/Chinese Trace does not claim that note was unsaved. The fixture
restores permissions before deleting its project; Windows/root runs skip it.

`internal/memory/note_activity_test.go` and `note_retention_test.go` cover
concurrent counts, unchanged note revisions, draft commits, legacy notes and
archive-before-removal failures. `internal/engine/note_usage_test.go` follows
the actual manager request, and `internal/engine/note_retention_test.go` covers
startup, policy changes and periodic checks. `frontend/e2e/memory-activity.spec.ts`
exercises generated notes, sorting, explicit views and saved retention settings.

`internal/memory/skill_usage_test.go` checks concurrent successful views under
`-race`, worker tool usage, immutable content identity, corrupt sidecars, merge
counts, deletion/copy and exact stale boundaries.
`internal/memory/skill_copy_collision_test.go` preserves the distinction between
a filesystem file collision and an occupied skill directory.
`internal/server/skill_usage_copy_test.go` exercises real copy HTTP routes;
`internal/engine/review_stale_test.go` checks advisory candidates in model input,
streamed scan, report and original-turn Trace.

Boundary regressions in `internal/memory/prompt_test.go` cover manager, worker,
reviewer, tidy and library instructions, including generic wording and negative
assertions. `internal/memory/review_repair_prompt_test.go` checks source-byte
copying, JSON escapes, operation-scoped numeric support and complete-batch repair
within the existing cap; instruction checks do not establish model reliability.
Store tests distinguish an existing-name pointer from copied steps
and ensure an unknown name cannot bypass overlap checks. Frontend i18n tests
check the extracted memory catalogs and both panel descriptions. Run
`go test -race ./internal/memory` and `cd frontend && npm run lint && npm test`.

The scripted offline reviewer submits one complete batch. Tests assert real
memory files and stored outcomes, not agreement with the old reviewer's answer:

- `internal/engine/review_quality_test.go`: current notes in the review input,
  partial/refused manager writes do not skip the rest, failed turns retain only
  human requirements, and a successful batch needs no billed closing call.
- `internal/engine/review_history_test.go`: automatic/manual paths use full
  thread history to distinguish restored IDs from new workers, reserve lifecycle
  facts inside the source budget without losing late human input, and keep
  generated/history text outside writable event references. Failed-turn review
  does not read or include lifecycle history; compatibility wrappers accept only
  the canonical admitted transcript as source authority.
- `internal/engine/review_terminal_test.go`: reproduce the real storage boundary
  by creating a `running` turn and calling `FinishTurn(error)` on the database
  while the caller's pointer still says `running`. Review captures a terminal
  snapshot before waiting for the project gate, without mutating shared state.
  A failed snapshot permits human notes only, refuses skills and does not fold
  skill families; cancellation starts neither review nor fold. While a successful
  review waits at the gate, changing the caller's turn ID/status cannot change
  its captured permissions, deterministic fold or original Trace attribution.
- `internal/engine/review_source_select_test.go`: late human input, revision and
  retraction, recent interleaved tool pairs, chronological rendering, CJK/rune
  budgets including all framing, visible omission markers, and whole-group
  omission when identity metadata alone exceeds the per-source cap. Other
  visible source bytes and evidence authority remain unchanged.
- `internal/memory/prompt_test.go`: task-agnostic delta instructions and separate,
  self-contained normal/recovery paths with supported entry and return/completion
  conditions. Failed probes remain context; these structure assertions do not
  prove a model will produce a correct procedure.
- `internal/engine/review_batch_test.go` and `review_evidence_test.go`: exact
  source quotes, refused/unpaired receipts, failed-turn boundaries, unsupported
  new numeric details, whole JSON parsing, repair within the existing cap,
  no partial notes on failure, actual skills surviving later refusal, and
  duplicate completion. Numeric checks explicitly do not prove entailment.
- `internal/engine/review_refusal_test.go` uses a rejected history query
  and an independent success through the actual reviewer HTTP endpoint.
  Verify the first request labels the rejected source for diagnosis only,
  only the successful source is cited and only the corrected note reaches
  disk. Check the label counts toward both budgets, stays outside raw
  quotes and survives clipping a late refusal. Test project distillation
  with a refusal outside the visible excerpt too. Store tests
  cover nested data and conflicting top-level status fields, including
  the actual graph writer refusing completion.
- `internal/engine/review_diagnostics_test.go`: full-capacity review input and
  structured refusal receipts (`usage`, `over_by`, `current_entries`, `matched`),
  supported repair within the existing cap, iteration exhaustion without pending
  notes, missing proposal versus successful empty batch, model/runtime errors,
  terminal conflict/storage categories and bounded safe attempt/refusal metadata.
  Raw proposed note/skill text, old
  entries, exact quotes and arbitrary target/action values must not leak into the
  diagnostic outcome. Capacity and provenance checks retain their existing gates.
- `internal/engine/review_repair_protocol_test.go`: a request-aware loopback
  model repairs references and numeric details from the actual rejected tool
  receipt carried through the reviewer/ADK/HTTP adapter. The next proposal uses
  the returned operation index and repair metadata, not a preselected round
  number. Successful repair preserves exact source authority, the iteration cap
  and committed notes; repair-only text stays outside persisted diagnostics.
- `TestReviewFeedbackDedupOpenSSLReplay`: uses the archived OpenSSL attempt
  categories and source excerpts with synthetic proposals where the original
  requests were unavailable. The loopback reviewer compares the default and
  opt-in feedback through the real adapter and checks exact quote, numeric and
  repair fields, refusal behavior and the committed result. This is an offline
  protocol regression, separate from model or benchmark evaluation.
- `internal/engine/review_finalize_test.go`: an actual accepted batch followed
  by a real skill-fold write failure retains committed notes/skills and records
  `stop_reason: error` without the storage path. A separate real `NotesDraft`
  CAS conflict checks refusal metadata and the next actual batch's fixed-revision
  termination; its manually supplied refusal receipt does not claim to reproduce
  the entire final-commit race inside `InvokableRun` deterministically.
- `internal/engine/review_validation_all_test.go`: one receipt aggregates same-
  and cross-operation evidence, numeric and capacity problems before any note or
  skill write. Forged/unquoted sources and ambiguous old-note matches cannot
  authorize numbers; source text is deduplicated across issues. A request-aware
  offline HTTP model repairs all problems in its second proposal, shortening a
  related note and merging the new supported fact while preserving frozen scope,
  conditions, negation, numeric spelling and the unrelated entry verbatim. This
  verifies the repair protocol, not an external model's semantic performance.
  A separate HTTP case proves that a simultaneous per-note and total overflow
  carries both limits and the full content budget through the real adapter.
- `internal/memory/capacity_feedback_test.go`: actual normalized Unicode writes
  prove `proposed_usage`, `available_chars`, separator-aware `max_content_chars`
  and additional-savings wording for add/replace, empty/full stores and entry
  limits. The advertised content allowance fits; one extra character refuses.
  Per-note refusals include the total budget when the candidate can be uniquely
  resolved; unreadable or ambiguous state cannot invent a candidate allowance.
  Duplicate additions do not inflate the proposed total.
- `internal/server/review_diagnostics_test.go`: the real settings → project
  memory → turn → automatic offline review → `GET /api/trace/:turn` path.
  Full-capacity failure retains usage, excess, attempt/refusal metadata and the
  original turn id; the main turn stays done, official notes remain unchanged,
  and repair-only entries/quotes do not appear in the stored review outcome.
- `frontend/src/lib/review-diagnostics.test.ts` and
  `frontend/src/lib/transcript-review.test.ts`: optional-field/legacy replay,
  malformed diagnostic fields, distinct stopping/refusal categories, capacity
  usage/excess, submitted proposal count, and truthful unsaved-notes versus
  already-saved-skills wording. UI display must not reflect raw legacy refusal
  text into the chat.
- `frontend/src/components/app/review-status.test.tsx`,
  `frontend/src/components/app/trace-tab.test.tsx` and
  `frontend/src/store/projects.test.ts`: both languages, original-turn Trace
  navigation while newer work exists, loading/failed source reads, safe expanded
  attempt/source metadata, and historical focus that hides the latest live usage.
  Project/conversation ownership and late acknowledgements/errors cannot replace
  another review's result. A pending result outside the initial transcript tail
  is recovered by one known-turn Trace read; generation/thread/turn and starting
  seq guards reject stale responses, and missing/failed reads do not start polling.
- `frontend/e2e/memory-review.spec.ts` with `memory-review-fixture.ts`: a
  keyless loopback model and the real UI/engine adapters produce evidence,
  numeric and full-capacity refusals over the original eight-round budget.
  The browser checks unchanged notes, both transcript and Memory failure
  details, late-result ownership after conversation navigation, original-turn
  Trace details while newer work exists, opening Trace with the right panel
  closed, reload replay and a repaired commit.
  This suite uses the opt-in loopback mode, not a real provider or model.
- `internal/engine/review_cas_test.go`: real offline HTTP requests paused during model work; human/manager edits survive both the first proposal and a repair, conflicts stop without another request, queued reviews read notes after the project gate, and unreadable notes stop before a model call.
- `internal/memory/notes_draft_test.go`: existing write validation, real skill
  overlap, no intermediate notes file writes, net-zero drafts, CAS conflicts,
  legacy notes, storage failure and concurrent drafts against a real store.

```bash
go test -race -count=1 -timeout 25m ./internal/memory ./internal/engine
go test -race -run '^(TestReviewBatch|TestReviewEvidence|TestValidateReview|TestReviewNoteDiff|TestInvokeReviewOperation)' ./internal/engine
go test -race -count=1 ./internal/engine -run 'ReviewHistory|FullThreadWorkerHistory|LifecycleHistory|CompatibilityWrapper|TerminalStatus'
go test -race -count=1 ./internal/engine -run 'Review.*(Capacity|Proposal|Diagnostics|ReceiptFeedback|Bounded|Refusal|ModelError|TerminalFailure)'
go test -race -count=1 ./internal/engine -run 'ReviewRepair|ReviewProtocolRepairsQuotesAndNumbers'
go test -race -count=1 ./internal/server -run TestReviewCapacityFailureIsExplainedByTheOriginalTurnTrace
cd frontend && npm test -- src/lib/review-diagnostics.test.ts src/lib/transcript-review.test.ts src/components/app/review-status.test.tsx src/components/app/trace-tab.test.tsx src/store/projects.test.ts
ZWAI_E2E_MEMORY_REVIEW=1 ZWAI_E2E_PORT=18849 ZWAI_E2E_DATA_DIR=.e2e-data-memory-review npm run e2e
```

The merged lifecycle/provenance path must also keep full-history worker facts
before model-written claims without admitting the generated preamble to the
source-event quote map. Reserve its complete bounded block inside the 24,000-rune
source total before selecting human/tool/claim events; the 2,000-rune item cap
still applies to event sources and includes identity framing. Regress
historical/restored IDs, zero-creation claims, refused calls and a failed
full-history read together with source selection and
batch evidence checks. A failed read of the current turn or the full history
skips the reviewer and retains the successful turn's deterministic catalog fold.
Disabling automatic review leaves the fold independent of turn and history reads.
Failed-turn human-only review must receive
neither the lifecycle preamble nor derived/task-tool context. The lifecycle regressions in
`internal/engine/worker_lifecycle_facts_test.go` and the source/evidence tests
above cover these distinct boundaries; a valid exact quote is not a proof that
its surrounding model conclusion is true.

The 2026-10-20 Issue #84 targeted offline race run
(`go test -race ./internal/engine -run 'TestReview|TestInvokeReview' -count=1 -coverprofile=/tmp/memory-review-engine-final.cover`)
covered all new diagnostic functions at 100%. Diff-intersected executable blocks
measured 146/155 statements (94.19%); `runReviewInput` was 100%,
`reviewUserMessageWithNotes` 95.7%, batch `InvokableRun` 95.5%,
`invokeReviewOperation` 92.9%, `completed` and `finishReview` 100%, and
`applySkillFold` 92.9%. The shared `driveReviewer`
function measured 89.8% overall: its remaining blocks are existing ADK
constructor rejection and a nil iterator event, neither produced by the current
fixed constructor/iterator path. No production test hook was added to fabricate
those states. This is targeted change coverage, not a repository-wide baseline
or a measurement of model memory quality.

Real-file notes microbenchmarks (macOS/Linux) apply the same three edits and
compare immediate writes with one draft commit. File identities count actual
atomic replacements; process user+system CPU time, allocations and elapsed time
are measured, with fixture reset outside the measured section. Both modes
include the same file-stat probes. This measures storage work, not end-to-end
model latency. Source-render benchmarks use offline synthetic events and verify
that the old late-input loss is actually present in the comparison fixture.

```bash
go test -run '^$' -bench '^BenchmarkNotesReviewWrites$' -benchtime=100x -count=5 -benchmem ./internal/memory
go test -run '^$' -bench '^BenchmarkReviewSourceRender$' -count=5 -benchmem ./internal/engine
```

Online gateway studies are separate experiments, not CI tests or proof of
production benefit. Freeze source evidence and follow-up checks before scoring;
compare final supported facts, explicit corrections, conflicts and later task
behavior. Neither prior memory, old reviewer outputs nor model consensus is a
truth label. Keep paired/shared-output samples distinct from independent runs.

## Agent edits to the project description (F-120 / C-038)

`description-*` in `tools/model_check.py` checks argument, origin, owner,
compare-and-set and revision guards, with success and conflict witnesses.
The manager HTTP regression also sends an undeclared target and checks the
actual refusal and unchanged row/revision. Store tests exercise each rejected
origin separately, including a schedule run without the continuation bit.

`internal/engine/project_description_http_test.go` drives a gateway migration
through the manager's real model adapter and tool runner. Memory and Skills
already describe the new setup while the project description still names the
retired gateway. Check the pending receipt, unchanged active text, explicit approval,
the unrelated project, and the actual system prompts of both the next turn in
the existing conversation and a fresh conversation.
The model endpoint is scripted and the addresses are test fixtures.
`internal/store/projects_test.go` exercises concurrent replacements and
loss of write ownership. `frontend/e2e/projects.spec.ts` checks that Edit
shows the latest description and that a name-only save preserves a later
concurrent description change.

Run `description-*` including the missing approval and missing archive
counterexamples. `TestProjectInstruction*` covers unversioned SQL, upgrade,
restart, duplicate decisions, manual edits, archive failure and rollback.
With `ZWAI_E2E_PROJECT_HISTORY=1`, the instruction review case in
`project-history.spec.ts` drives a real proposal through the editor and
rolls back after reload. Phone project-management cases use a mock transport.
Go RPC tests verify the same decisions against the real store.

## Project working-directory selection (F-120 / C-026)

`project-edit-*` checks exact selection, preparation before mutation, omitted
fields and obsolete replies. `project_workdir_identity_test.go` blocks the
managed directory with a real file and compares all settings, timestamp and
revision. `project-dialog.test.tsx` delays success and failure across reopen
and project switches. `projects.spec.ts` changes the directory, instruction
and memory concurrently with a rename and verifies the persisted fields.
The browser bridge fixture does not verify an OS dialog.

`frontend/src/lib/workdir.test.ts` verifies the native bridge boundary and
request/result pairing. `frontend/src/components/app/workdir-input.test.tsx`
covers selection, cancellation, inline errors, preserved manual entry, and late
results after the form closes. `project-dialog.test.tsx` covers filling the form
without saving it, waiting for the picker before save, and clearing a refused
workdir after another selection.
`frontend/e2e/workdir.spec.ts` drives project create/edit and saved paths with a
controlled native bridge, and checks that the browser does not offer a folder
picker. `internal/desktop/directory_test.go` tests origin and existing absolute
directory validation; `internal/engine/project_test.go` retains the save-time
workdir contract.

```bash
go test -race -count=1 -cover -timeout 25m ./internal/desktop ./internal/engine
cd frontend && npm test -- src/lib/workdir.test.ts src/components/app/workdir-input.test.tsx src/components/app/project-dialog.test.tsx
cd frontend && npm run e2e -- e2e/workdir.spec.ts
```

The controlled browser bridge proves the form flow, not the system picker.
Native acceptance opens New project and Edit project in the actual desktop
window, chooses a folder, cancels without losing the path, then saves and
reopens the project. Closing the form while the picker is open must leave a
subsequently opened form unchanged.
With no extension filters, Go regressions require `AllowsOtherFileTypes=true`
and `CanChooseFiles=false`; native acceptance must also confirm that the folder
confirmation button is enabled and fills the path. Option assertions alone do
not replace that native check.

## Goal resume notices (F-150 / C-003 / C-012)

`frontend/src/lib/goal-notice.test.ts` checks the display projection for an
idle human resume followed by its new continuation turn, including hidden
metadata, typed memory-review feedback between them and a resume still waiting
for that turn. It preserves
later automatic continuations, independent resumes, manager reopen actions and
the original blocks; equal wording is not event identity. Input, substantive
manager activity, ordinary notices and ordinary errors prevent unrelated notices
from being paired. Typed review feedback, including a review failure, keeps its
original visibility and ordering without splitting the resume pair.
`frontend/src/components/app/transcript-goal-notice.test.tsx` renders the real
transcript and retains both original events for Trace.
`frontend/src/store/goal-notice-history.test.ts` covers both history/live arrival
orders, repeated replay, page and agent-log overlap, rewind and reconstruction,
and actual worker/quiet-metadata or typed review events between the two manager
notices.
Do not assume the persisted resume and continuation events are contiguous:
`internal/engine/goal.go` records the human resume before starting the turn,
`internal/engine/turn.go` records continuation in the asynchronous runtime, and
the previous turn's review goroutine in `internal/engine/review.go` can publish
its result between them. Regress changed/error and `notify=on` payloads through
the real reducer, component display, history/SSE overlap and pagination; assert
one restore notice while the feedback, raw blocks and both Trace receipts remain.
An ordinary notice with similar text is still a pairing boundary. The fix does
not reorder stored events or add wire correlation fields.
The primary case in `frontend/e2e/goal-resume-notice.spec.ts` exercises the explicit goal-resume API with
the offline provider after completion hides the goal strip, checks one new turn
and one visible notice per restore,
and reads both original turns' Trace events. Reload and a history-page split
between a stored resume/continuation pair retain the same notice count and
unchanged stored events; the visible Full log retains its continuation notice.
Additional changed/failed-review cases use controlled `/log` responses to check
browser replay, reload and pagination with the feedback still visible. These
are history-response fixtures, not claims of server execution or newly persisted
Trace; the primary case separately verifies the real restore and stored events.

```bash
cd frontend && npm test -- src/lib/goal-notice.test.ts src/components/app/transcript-goal-notice.test.tsx src/store/goal-notice-history.test.ts
cd frontend && ZWAI_E2E_PORT=18996 ZWAI_E2E_DATA_DIR=.e2e-data-goal-resume npm run e2e -- e2e/goal-resume-notice.spec.ts --output /absolute/unique-goal-resume-output
```

These browser checks do not replace acceptance in the actual desktop window.
`tools/native_goal_resume_notice.py` runs through `tools/native_macos_case.py`
with an identified candidate and prepared AX helpers in `ci-macOS`. It checks
two real goal turns, default-visible answers, one visible continuation notice,
collapsed process details, inline briefing and both original turns' Trace events
through reload and close/reopen without another turn, retaining window evidence and cleanup
receipts outside the isolated case data. Its assertion regressions are in
`tools/test_native_goal_resume_notice.py`.
The actual Objective-C entry-point regressions live in
`tools/test_native_goal_resume_notice_ax.py`. A refused complete traversal
retains its first predicate, path, attribute status and type without recording
text content; it does not reveal a target or post input.
Text extraction follows the actual AX role: `AXStaticText` requires a string
`AXValue` with the existing title fallback. A WebKit `AXHeading` exposes its
numeric heading level in `AXValue`, so the helper reads only its string title
and continues through its actual `AXChildren` for rendered static text. A
heading level never becomes a text witness. Real-entry regressions retain
numeric-heading child text and textual titles while rejecting unknown/malformed
consumed titles or Children and non-string StaticText values without input.
The unique root remains a real `AXWindow` owned by the private app PID.
Its complete bounded `AXChildren` graph may include remote-process WebKit
elements; each must have a real AX type and a successfully sampled positive
owner PID. Every reveal/input target must be identity-reachable in that graph
and have a fresh, bounded, cycle-free `AXParent` chain ending at that exact root.
Canonical parents may use another branch, including a parent absent from the
Children graph; individual Children edges need not be reciprocal. The helper
records actual target/ancestor owner PIDs and explicit root-binding metadata.
Regressions exercise remote bridges, duplicate DAG children and canonical
parents through the real entry point, plus zero-action refusal for unknown
child owners, detached/cyclic/foreign-root parents and changed root identity.
Reveals and the native refresh require fresh binding readback before wheel
input. The hit must equal the exact notice with its actual sampled owner;
a wrong hit receives no wheel, and the one wheel still targets the original
private app PID.
Before the one reveal, known finite offscreen target/ancestor frames may have
an empty clipped viewport. The helper still validates every ancestor's geometry
and exact root binding. After reveal, inspection and wheel admission require
the nonempty native scroller viewport and a target contained by it; unknown frames
or a detached root never qualify as offscreen content. Real-entry regressions
start both the target and its local section outside the window, move both into
view only on the one reveal, and retain refusals for unknown outer geometry,
detached parents and real scrollers that remain outside after reveal.
`viewport_basis: native_window_scrollarea_webarea` limits that geometry to the
root `AXWindow` intersected with actual `AXScrollArea` and `AXWebArea` ancestors.
Every ancestor still needs a real type, known positive owner and finite geometry
and remains in the diagnostic ancestry. Ordinary `AXGroup` frames are layout
bounds and do not establish clipping: text may extend beyond them. Ancestor
`used_for_native_clip` flags record which frames participate. These native bounds do
not prove CSS clipping or final rendered visibility; acceptance also requires
reviewing the actual target-window PNG. Real-entry regressions allow a text
target extending 7px past a layout Group while rejecting the same geometry when
that ancestor is an actual ScrollArea, with unknown viewport geometry refused.
The initial completed objective is fixture setup through normal local
`POST /api/threads` and `POST /api/threads/:id/turns` with `/goal` text, inside
that case's private conversation workspace. It waits for the accepted first
turn's real offline model calls, paired `complete_goal` result, goal completion
and manager finish; `goal-notice-fixture.json` and
`goal-notice-fixture-trace.json` retain those identities and receipts. After
reload, the native window opens Conversations and selects that conversation.
A normal `PATCH /api/threads/:id` with `goal_resume: true` supplies the second
real turn as fixture setup; a completed goal intentionally has no native Start
button. After reopen it selects the title from the restored conversation list.
Each control is observed as uniquely available and enabled before one press;
missing controls wait within the same deadline, ambiguous controls or failed
presses fail without retry. `goal-notice-availability-last.json` retains the
requested label, match count and raw snapshot. Fixture restoration uses the normal goal-resume API and never inserts
lifecycle events or fabricates model output.
Native acceptance covers default-visible answers and
continuation notice, collapsed process details, inline briefing controls,
Trace retention, reload and close/reopen. Initial slash typing is covered by the browser
E2E above, so this case does not depend on unrelated system input candidates.
Prepare its narrow `tools/native_goal_resume_notice_ax.m` helper before the case
with `python3 tools/native_goal_resume_notice.py --prepare-session-ax /absolute/private/native-goal-session-ax`.
The helper reads actual process-disclosure `AXExpanded` state and checks answer
and briefing text against the private fixture's real Trace and compact receipts.
Answers require no session-disclosure click. An older visible resume notice
cannot stand in for the matching continuation check. The helper's
source and binary hashes must match its preparation receipt.
Each live, reloaded and reopened answer capture first reveals the unique
continuation notice once, verifies its actual AX type, PID, native scroller
viewport and hit target, then posts one upward wheel in the guest to leave
automatic following. It does not change product follow state through script.
For each text witness, the narrow `reveal-text` action completes enumeration
before selecting one recorded AX child-index path and requesting one reveal.
Opening witnesses must be unique. Repeated closing prose is common tail
evidence only; it does not identify either turn. `inspect-text` checks the
same path, complete witness and match count before and after the screenshot,
without another reveal or input. The generic snapshot receives no expected
text and performs no target scrolling.
Every native and screenshot command retains independent
`goal-notice-helper-NNN.json` evidence with complete stdout/stderr, command,
return status and monotonic start/end times; image receipts retain their
capture interval and command-receipt identity. This case writes its own JSON
and precreated PNG evidence with mode `0600`. Only the screenshot child uses
umask `077` to keep replacement files private; the parent's normal umask and
helper/compiler subprocess permissions are unchanged. Evidence-write failures
retain the original action failure and streams through the final scenario
receipt, including stdout fallback when that receipt cannot be saved.
On initial launch and reopen, a read-only `startup` observation distinguishes
an unregistered application from a registered wrong bundle. Only a null bundle
with `registered=false` may wait within the original case deadline; each attempt
rechecks the actual executable/case PID and keeps `goal-notice-startup-NNN.json`.
A wrong nonempty bundle or helper failure is fatal. This wait neither opens a
window nor relaxes the later Accessibility, session and screenshot assertions.
The generic helper's single-window, exact-draft and Send safety checks are
unchanged; this dedicated case has no composer/Escape workaround. Its
feature scenario has an explicit 150-second action deadline and 180-second
whole-case success budget, including cleanup. Its measured scope is two real
offline goal turns, default-visible answer observations, collapsed process
details, a normal compact request, native inline briefing expansion/collapse,
reload and close/reopen. The daily smoke round retains its separate 60-second
whole-round budget.
Before each continuation-notice screenshot, `reveal-notice` selects the unique localized UI receipt,
uses `AXScrollToVisible` when needed, and checks its whole frame against the
window and ancestor scroll viewports. The scenario independently rejects
missing, nonfinite, empty or offscreen geometry before taking a screenshot;
`01-resumed.viewport.json`, `02-reloaded.viewport.json` and
`03-reopened.viewport.json` retain that evidence. Answer and briefing captures
use their expected text, actual native scroll-to-visible geometry and decoded
PNG evidence; inspect those images before accepting visible content.
An AX node count alone cannot accept a notice outside the captured viewport.

## Late review turn boundaries (F-120 / F-130 / C-003)

`frontend/src/lib/turn-boundary.test.ts` covers consecutive slices without
reordering events, the single footer owned by the last visible slice before
the actual terminal sequence (with legacy end-time fallback), hidden
title/session-memory metadata, quiet turns,
and late notices for a turn that has already ended.
`frontend/src/components/app/transcript-boundary.test.tsx` renders the real
transcript to retain the original answers while preventing
duplicate or metadata-only footers; late review notices remain visible outside
completed goal-session process disclosures. A finished tool followed by an answer establishes
the current turn's live planning status before an older review arrives; that
status must remain visible without adding a footer for the running turn.
`frontend/e2e/late-review-footer.spec.ts` exercises
the browser transcript with delayed review events, paged history and reload,
including default-visible original goal-session answers and opening their stored tool result. These are
regression scopes; a browser check does not replace native-window acceptance.

```bash
cd frontend && npm test -- src/lib/turn-boundary.test.ts src/components/app/transcript-boundary.test.tsx
cd frontend && npm run e2e -- e2e/late-review-footer.spec.ts
```

## Desktop reopen at engine idle exit (F-110 / C-001)

`cmd/zwai/desktop_attach_test.go` starts the real offline engine with a controlled
idle clock, returns native options before any frontend loads, then advances the
clock past the idle boundary. The pre-fix failure was the engine exiting before
frontend presence. Closing the native hold twice must release it and permit idle
exit. `desktop_attach_errors_test.go` exercises real HTTP POST/GET stopping and
disconnect paths against a real lease holder, then verifies a fresh engine's
identity only after that holder departs. A still-held unhealthy, forbidden or
mock-mismatched owner must remain untouched; handshake timeouts differ from the
unbounded lifetime of an acknowledged stream.
`desktop_attach_identity_test.go` replaces a real lease-holding child before the
failed reservation returns and republishes a different PID at the same loopback
URL. It first failed with one POST and `engine_stopping`; the repaired launcher
must validate that replacement and obtain a second acknowledged handshake.
The preserved record includes PID, start time and build identity, rather than
using the address as the owner.

`desktop_attach_stream_recovery_test.go` drops an acknowledged real HTTP stream
while its native process and the real offline engine remain alive. The old
implementation lost the counted slot and allowed idle shutdown; the fixed
owner must reserve and acknowledge another slot on the same engine and PID
before the grace expires. `desktop_presence_test.go` checks consecutive short
streams exhaust three attempts, a stable hold renews the next recovery episode,
typed stopping causes survive, and release interrupts HTTP and backoff.
`internal/desktop/lifecycle_test.go` tests terminal failure before and during
startup, Quit after ApplicationStarted, normal shutdown and racing Run exit.
It also ends Run while Quit is in flight, ensuring the cause returns without
waiting for a native-loop callback. `lifecycle_terminal_test.go` runs a real
subprocess whose fake native Quit calls `os.Exit`: the configured structured
logger must write the terminal cause once before that non-returning boundary.
The observed pre-fix RED reached Quit with only its marker and no cause. The
production callback synchronously logs before queueing Wails Quit. Early, nil,
closed and normal release paths remain silent; returning platforms retain the
typed cause. These tests do not open Wails; changed native code still needs the
same candidate's real window and exhaustion acceptance.

The 2026-10-22 full five-package race profile measures `holdDesktopPresence`
at 100%, `maintainDesktopPresence` at 96.7%, `openDesktopPresence` at 93.5%,
and `reserveDesktopPresence` / `checkDesktopPresenceResponse` /
`nativeFatalQuit` / `runWithFatal` at 100%. Unit coverage of these coordinators
does not accept the new package's native Wails event-loop behavior.

`internal/server/presence_shutdown_test.go` races attachment and final idle
commit under the real registry lock. Exactly one wins. The HTTP counterpart
checks typed `503 engine_stopping` for new and reserved ids, and rechecks an
actual running turn. `TestIdleCommitRetainsRestartOwnership` prepares a real
engine handoff to ready with no running manager, then requires the final idle
check to retain `ActiveWork` and keep presence admission open. It first failed
by committing shutdown with active work still owned. The final check uses the
same count as the watcher, including parked worker and handoff ownership.
The desktop frontend recognizes only `pc_` plus sixteen
lowercase hex digits as native-owned presence. It does not take over that
socket: reload and frontend closure leave the native slot counted. Web and
legacy desktop URLs keep their own reservation path.

`internal/server/presence_stream_error_test.go` lets the real heartbeat timer
reach a failed socket write, then asserts that the handler returns and releases
the lost native client's slot. It does not shorten the timer or inject a
production callback. The native Wails wrapper still requires real window
acceptance; unit coverage of its server/options is not GUI acceptance.

The same profile measures `ensureDesktopEngine` at 95.5%,
`ensureEngine` / `ensureEngineRecord` / `waitDesktopEngineDeparture` at 100%,
`startDesktopServer` at 92.3%, `serveEngine` at 90.2%, `reserve` at 90%,
`attach` / `isStopping` / `TryIdleShutdown` / `Watcher.Run` / `fail` at 100%,
and presence POST/GET handlers at 94.1%/96.3%. The reserve's original random-ID
failure branch remains outside this profile; the new stopping-admission path
is exercised. The actual Wails `Run` wrapper and `runDesktop` remain outside
offline unit execution. The same candidate's real native window, immediate
reopen and terminal recovery-exhaustion path remain separate acceptance gates.

```bash
go test -race -count=1 -coverprofile=/tmp/presence.cover -timeout 20m ./cmd/zwai ./internal/desktop ./internal/server ./internal/lease ./internal/remote
go tool cover -func=/tmp/presence.cover
(cd frontend && npm run lint && npm test && npm run build)
(cd frontend && npm run e2e -- e2e/presence.spec.ts)
```

The Playwright fixture holds the launcher's real HTTP socket separately from
the app page and checks reload, closure and the single client id. This proves
frontend lifecycle behavior; actual Mac window close/reopen, the candidate
binary and the engine lease still require native acceptance. Waiting until an
old engine is gone before a successful manual reopen does not accept the
immediate-reopen race.

The mainline Pairlink follow-up fixture retains its explicit close/join
regression and cancelled dispatcher/watch cleanup before engine/store cleanup.
Closing a Pairlink connection alone does not close `Link.Recv`; the leaked
watch previously raced a later test's scoped `watchLagged` replacement. The
reconnect-status fixture drops only its first
real WebSocket and holds the replacement handshake, rather than repeatedly
expiring it during the subsequent pairing/QR request. Both preserve actual
relay, offline and reconnection assertions without production test hooks.

## Single PC work disclosures (F-130 / C-022)

Run the `work-disclosure` TLC group. Check per-row behavior separately from
the elapsed-time control for a completed turn. `frontend/e2e/work-fold.spec.ts`
replays a hidden successful image call before a matching thought and a refused
call. Verify a single visible Find hit, the marked failure and its expanded
result after animation, then close Find and check the original process state.
`frontend/src/lib/work-fold.test.ts` checks pending activity, typed refusals
and nested payloads. A settled failure is not the next live planning ticker.

`frontend/src/components/app/transcript-fold.test.tsx` verifies that one finished
thought or tool result opens with one click, a lone live thought can be toggled
closed, failed tools retain their error state, Find reveals a lone thought, and
standalone incomplete multi-row work still aggregates when another row arrives.
`transcript-reasoning.test.tsx` covers WAAPI smooth collapse, reduced motion,
scroll-up and hover reading holds (including hover → finish → scroll-up →
pointer-leave and scrolling back to bottom after finish). `work-fold.test.tsx`
covers the inline live timeline without an outer running header, single-to-multi
reading-hold preservation, superseded-thought collapse across split slices,
pending hidden registry activity, and cloud-tool handoff. `frontend/e2e/work-fold.spec.ts`
walks the inline live timeline, single-thought and single-exec controls through
replayed log events, and the completed elapsed-time fold. `transcript-boundary.test.tsx` opens a
failed turn's process, continues the same turn, and checks that completion
folds it again while leaving the final answer visible. The offline-provider conversation
suite also verifies the live chrome on directly rendered work rows.
`frontend/e2e/schedules.spec.ts` opens the lone `report_schedule` row directly
when checking completion evidence, without expecting a one-tool aggregate.

```bash
cd frontend && npm test -- src/components/app/transcript-fold.test.tsx src/components/app/work-fold.test.tsx
cd frontend && npm run e2e -- e2e/work-fold.spec.ts
```

## Worker Stop receipts and replay (Issue #85, F-130 / F-222, C-002 / C-003)

Cleanup cancels workers without joining their goroutines. A cancellation
`finished` receipt may precede cleanup, follow cleanup, or follow the manager's
`interrupted` terminal. The earlier Stop fixtures omitted these real finish
receipts, so their green cleanup/replay checks did not cover the later failure.
This is a derived-state classification defect, not evidence of a stored versus
streamed sequence violation.

`frontend/src/lib/transcript-cancelled-finish.test.ts` exercises all three
orders through live reduction, cold replay and the paged roster sidecar.
`mobile/src/lib/transcript-stop.test.ts` checks the phone's independent reducer
through live events, rewatch and earlier-history paging; cleanup alone remains
stopped. `mobile/src/components/thread-stop-roster.test.tsx` checks English and
Chinese Stopped groups and worker detail styling.

Both reducers recognize only the existing engine envelope
`swarm: agent ${agentID} cancelled: ` with the current event's exact agent ID
and a nonempty cause. Regress ordinary `context canceled`, cancellation words
inside provider errors, another ID, an ID-prefix collision, an empty cause and
watchdog failure as genuine failures. Already successful or failed workers
retain their results through cleanup; an explicit same-ID resume starts a new
running lifetime and its later result remains authoritative. Retain diagnostic
causes in Trace while settling pending tools/streams without worker-failure
styling for a stop; the PC's derived worker error field is not its Trace record.

`frontend/e2e/restart.spec.ts` includes late cancellation finish receipts and a
genuine provider failure in the persisted replay/reload path.
`mobile/e2e/worker-stop-replay.spec.ts` clicks Stop in the offline phone fixture,
then inspects both locales, all three finish orders and worker details, returns
Home and reopens the same host conversation through a new watch. It does not
reset the mock host by reloading the browser.
These fixtures use generic worker identities and the engine's receipt envelope,
not words from a user's task.

```bash
(cd frontend && npm test -- src/lib/transcript-cancelled-finish.test.ts src/lib/transcript-stop.test.ts)
(cd mobile && npm test -- src/lib/transcript-stop.test.ts src/components/thread-stop-roster.test.tsx)
(cd frontend && npm run e2e -- e2e/restart.spec.ts)
(cd mobile && npm run e2e -- e2e/worker-stop-replay.spec.ts)
```

For native acceptance, use the exact new candidate's real window: observe
workers running, press Stop before they finish, retain the same worker IDs and
turn Trace, then Reload/reopen and inspect Stopped separately from genuine
success/failure. Bind screenshots and runtime/package identity to that run.
Synthetic reducer histories, an offline Web fixture or an old package's failure
screenshots do not accept the new native package. A filename saying “live” or
“Stop” is not proof that the captured turn was still running or stopped.

Continue a pending native check by executing the current audit's `next_action`.
If one control channel fails, try another available isolated native control
path in the same recovery and retain its real outcome. An SSH failure or a
rejected UI action is evidence about that channel, not a completed acceptance
attempt or a need for renewed authorization. Keep each passed source/package
receipt when main advances; compare the changed inputs and repeat the affected
checks on the combined candidate. Development-window evidence remains separate
from the final versioned ZIP's installation and native behavior acceptance.
`tools/test_audit_macos_acceptance.py` exercises the recovery decisions and exact
package matching; its green result cannot execute the returned action for the
operator.

Packaged phone drivers are `mobile/e2e/ios-worker-stop-replay.swift` method
`BindFlowTests/testNativeWorkerStopReplayRetainsStoppedAndFinishedOutcomes` and
`mobile/android/app/src/androidTest/java/com/lubyruffy/zwai/WorkerStopReplayTest.java`
method `nativeWorkerStopReplayRetainsStoppedAndFinishedOutcomes`. Use disposable
offline native fixtures with `history=stopped-workers&stop_order=after_terminal`.
Both tap Stop, check stopped versus genuine done/failed workers, inspect details,
then return Home and reopen the same host conversation for a new watch. Android
may read the actual WebView DOM to locate visible, unoccluded targets; input
remains native touch. Keep each attempt's screenshots/results in a new directory
or xcresult bundle so retries cannot overwrite a failure. These are execution
entry points, not a claim that the current package has passed native acceptance.

## Phone queue steering after Stop (F-220 / C-003)

The phone does not decide whether a queued row is a live steer or a new turn;
the host does. `internal/remote/followup_relay_test.go` sends real encrypted
Pairlink requests through the production LinkPump and engine, verifies the
new user event against the persisted Trace, and retains the unselected row
after a second Stop. `TestFollowupRelayCleanupJoinsItsActiveWatch` verifies
that fixture cleanup joins the LinkPump and its watch before another test
can replace watch hooks; closing the Pairlink socket alone does not do this.
`internal/engine/followup_failure_test.go` uses SQLite
triggers to prove deletion, event-persistence and restoration error behavior;
`internal/server/followup_failure_test.go` covers the HTTP missing/storage paths.

`internal/engine/followup_claim_test.go` registers the query callback before
starting a titled turn and arms it only after enqueue. This avoids changing
GORM's callback list while background queries are running and keeps the edit
between selection and claim for start, steer and restore.
`internal/store/followups_claim_test.go` pauses a real GORM selection to let
another consumer claim or edit the row, then verifies unique delivery, FIFO
reselection, conversation isolation and storage/busy failures. The old
implementation returned the already claimed row in controlled interleavings.
`internal/server/missing_record_test.go` uses the actual HTTP handlers to check
a repeated queued Steer creates one turn, distinguishes missing conversations,
and binds response/header/default-level log to one request ID without bodies,
query strings or authorization values.
`frontend/src/store/app-followup.test.ts` covers pending-click coalescing,
stale-row refresh outcomes and cross-conversation late responses;
`frontend/e2e/followup-error.spec.ts` drives those controls through the browser.
Queue actions live in `frontend/src/store/app-followup.ts`.

For a native queue check, the app bundle must retain a private data-directory
fallback before an app-selection tool can launch it: such tools may reopen a
bundle without the CLI arguments of an earlier process. Keep the explicit
`desktop --mock --data-dir <temporary-directory>` process alive, and verify
that the native window URL matches that directory's `engine.json` with
`mock: true` before any fixture action. A launch icon or a running process does
not establish this identity. Never use the main data directory for queue fixtures.
The accepted native path removes only a private waiting row, clicks its stale
Steer button, verifies the explanatory banner and refreshed queue while the
turn stays running, then opens a new conversation and verifies the banner clears.


The offline phone fixture now matches the existing host's idle-Steer rule. Its
RED was a missing fixture `user_message`, not a new Go product failure.
`mobile/e2e/composer-layout.spec.ts`,
`BindFlowTests/testQueueSteerAfterStopStartsNewTurn`, and
`ComposerStopTest#steeringQueuedMessageAfterStopStartsANewTurn` exercise
Stop, idle waiting rows, explicit Steer, the restarted live composer and a
second Stop. They assert the other row while the selected turn is live or
cancelled; they do not invent a rule that clean completion leaves the FIFO
waiting forever. Native screenshots and accessibility must reach that state
in the packaged app; an offline Web screenshot is separate evidence.

## Desktop update lifecycle (F-190 / C-024)

For paired Mac and Windows hosts, run the installer and encrypted relay regressions
with the race detector. The Darwin tests also exercise a signed app, an
installed engine process and the actual command-line version probe.

```bash
go test -race -count=1 -timeout 2m ./internal/update ./internal/remote ./internal/app -run 'Test(PairedMac|PairedWindows|Windows|PairedHostUpdate|HostUpdate)'
go test -race -count=1 -timeout 2m ./internal/atomicfile ./internal/lease ./internal/config
cd mobile
npm test -- src/lib/use-host-update.test.tsx
npm run e2e -- e2e/host-update.spec.ts
```

Keep concurrent E2E runs isolated as above. The phone fixtures use
`/?mock=1&tick=0&host-update=windows` or `host-update=mac` for a manual
refresh, confirmation, reconnect, restore and completion. Use `host-update=1`
for the Linux trial.
Use the English locale in disposable packaged tests
`HostUpdateTest.pairedWindowsHostUpdateFromMenu` and
`BindFlowTests.testPairedWindowsHostUpdateFromMenu` (replace `Windows`
with `Mac` for the Mac fixture). Never ship a fixture URL.
Those tests exercise the phone UI with offline replies.

On Windows exercise real mapped-file replacement and rollback, private
receipt ACLs, reader sharing and directory flushes on a writable NTFS volume.
Run the engine admission test twice, once with the default console test
binary and once with the same GUI subsystem as a release.

```powershell
go test -count=1 -run '^TestPairedWindowsUpdateIsAvailableOnlyOnTheInstalledEngine$' ./internal/app
go test -count=1 -ldflags=-H=windowsgui -run '^TestPairedWindowsUpdateIsAvailableOnlyOnTheInstalledEngine$' ./internal/app
```

For each x64 and ARM64 packaged case, record the OS and process architectures,
including emulation. Start an isolated older release and pair a fresh phone
through a private relay. Confirm once, observe the old engine exit, then use
the original pairing and operation ID to verify the new ready PID, version,
installed executable digest and existing conversation. A replay must cause
no second download. Repeat with an unanswered planning question. Verify the
same turn and tool call after reconnect, then answer it from the phone and
check that the original turn finishes and rejects duplicate input.
Corrupt a separate download and verify failure with the
original PID and file intact. Record interactive window observations separately.
The local Windows desktop update menu must still offer a manual download.

For full Mac acceptance, use an isolated `ci-macOS` case for each outcome.
Pair through an isolated relay, request a fresh check and confirm once.
Verify the original desktop and engine exit, same data directory and task
history, the exact installed file and matching ready version on reconnect.
Observe the new native window and check the original operation again.
In a separate launch-refusal case verify that the old app, engine and data
remain usable. Retain the archive digest, case evidence and cleanup receipts.
A launch acknowledgement or a phone fixture alone cannot prove replacement.

`internal/update/mac_host_test.go` checks that an accepted phone-initiated
restart supersedes fresh and cached desktop offers. A delayed desktop
feed response spans an actual paired installer job in
`internal/update/mac_location_test.go`, with a stubbed native launcher.
The desktop UI tests check progress on opening a previously visible offer,
including a delayed observation and a busy lock without a local restart.

The update controller tests use fake time and delayed responses. They prove that
six hours is measured after a successful check, foreground/network events are
throttled, background failures stay quiet, an older response cannot restore an
install button while installation is running, and a later automatic unsupported
result clears a stale manual-check error without hiding an offered version.
A definite `temporary_mac_app` response also withdraws an existing offer.
`internal/update/mac_location_test.go` checks direct paths, aliases, cached
offers and a bundle redirected during the feed request. No temporary
installation may acquire a lock or start a download. The API and desktop
E2E tests cover a stale confirmation and the manual reopening instructions.
Windows restart instructions survive the composer restoring focus on reload.
Clicking outside or pressing Escape still dismisses them without another install.
The UI
tests also retain the confirmed version after install failure so Retry installs
it directly, keep a progress-query failure separate from the pending install
result, ignore stale progress, and render actual byte counts with a percentage
only when the total is known. Component and E2E checks assert red alert styling,
the distinct check/install retry actions, and download/install/restart stages.
The UI E2E uses an offline update feed; it does not install a public Release. ZIP
replacement, launch arguments and old-app recovery run against a local launcher
stub in `internal/update/apply_recovery_test.go`. That stub does not open a
signed Mac window. Release acceptance still follows [RELEASE.md](RELEASE.md).

`internal/update/progress_test.go` reads a pipe-backed response while Apply is
still pending. It verifies received body bytes, known and unknown lengths,
retained failure, busy-request isolation and clean same-version retry.
It also checks the separate 30-minute download total / 30-second header deadlines,
the metadata request's 30-second total deadline, caller cancellation and redirect
host restrictions. `internal/server/update_test.go` reads progress through real
loopback HTTP while the installation POST remains blocked; the default response
without a progress reporter is idle with zero bytes.
`frontend/src/lib/desktop-update-progress.test.ts` covers progress polling,
direct retry and disposal without using a public update feed. A stalled poll is
aborted after five seconds and the next observation continues while the
installation result remains pending.

`internal/update/bundle_lock_test.go` covers two services and real helper
processes with different data directories targeting one bundle. The losing
install must be busy and the first launch failure must restore the original
bytes. It also covers separate app targets, stable lock identity through
replacement, failure/exit release, and cleanup ownership across later installs.
The original two-service failure was observed before the fix; a same-service
mutex test cannot establish this application-wide boundary.
Whole-bundle and parent-directory symlink aliases must resolve to that same
target even while replacement temporarily removes it. Cleanup tests execute
the generated script against temporary paths containing quotes, dollar command
substitution and backticks; they prove no marker command runs and a later
installation's backup remains. These alias and shell-path counterexamples were
also observed failing before the repair. Filesystem rename/write failures retain
the old bundle for recovery.

```bash
go test -race -count=1 -cover -timeout 20m ./internal/update ./internal/app ./internal/server ./cmd/zwai
cd frontend && npm test -- src/lib/desktop-update.test.ts src/lib/desktop-update-progress.test.ts src/components/app/desktop-update.test.tsx src/lib/desktop-presence.test.ts
cd frontend && npm run e2e -- e2e/desktop-update.spec.ts
```

`make test-mobile` runs the phone TypeScript check before Vitest. A successful
transpile-only unit suite does not prove the production bundle can compile.
The mobile production build and UI E2E remain separate required evidence.

## Issue closure and pending release accounting (C-010)

`make docs-check` also runs `tools/test_audit_pending_batch.py`. The regressions
cover closed fixes still waiting for a platform, three new commits before
24 hours not allocating a version, a fourth commit or more than 24 hours
qualifying even one accepted fix,
resuming a locked batch without another version, fully delivered fixes not
counting again, and missing/non-integrated fix evidence failing the audit. Accepted Mac-only
fixes absent from both the current batch and iOS ledger still count. The
output separates `allocated_pending_issues` from `unallocated_issues`; only
newly unallocated changes contribute to the next version's commit count and
oldest waiting timestamp. Alias reports
and unfinished code do not qualify.
`tools/test_release.py` also checks that a new public batch cannot start while
an Issue remains active or without a finalized workset matching the audited
source, full Issue set and affected platforms. Public-tag recovery keeps its
previously frozen source and does not require a new workset receipt.

Run a read-only real-ledger reconciliation with:

```bash
python3 tools/audit_pending_batch.py
```

Without `--state`, the tool uses `ZWAI_HOME` or the normal `~/.zwai-swarm`
directory. Its sibling `ios-signing/testflight-releases.json` records outstanding
iOS delivery. GitHub is queried with pagination for both open and closed Issues;
closure does not filter the pending ledger or mark a platform as published.
Fix SHAs must be ancestors of the integration checkout's main candidate. These
accounting checks do not replace application tests or platform acceptance.

```bash
make test        # go test -p=2 -race -cover -timeout 25m ./...  +  front-end unit tests + mobile unit tests
make e2e         # Playwright, on the scripted offline provider
make check       # go vet + both of the above
```

The default suites use the scripted offline provider for calls that would
otherwise require a model endpoint or API key.

### Quality workflow

GitHub's `Quality` workflow checks the PR's merge candidate and the landed
`main` SHA. The stable check to require in GitHub branch protection is
`Quality gate`. It aggregates the selected jobs, and the scope job reports
which checks were selected. A repo administrator enables the required check
after GitHub has observed its first run and requires the branch to be current
with `main` before merging.

Go source changes run format, vet, and focused race cases. Client changes
use both lockfiles and run affected type/build, unit and browser checks.
The desktop Retry step enables the loopback model with
`ZWAI_E2E_MODEL_API_ERROR=1` on its own port and data directory. It checks
the Playwright JSON report for a completed case and fails on a skip,
unexpected result or flake. A disabled fixture can otherwise exit successfully
without exercising the late reply while a newer pause is on screen.
`tools/quality_scope.py` maps protocol paths across Go, desktop/Web and phone
to the relevant TLC groups, including scheduling, consent, asks, generation
and worker recovery, collection, routing, Gateway responses, rewind and task
panels. Each selected group runs its current design, fault cases and witnesses.
A change to a registered specification or its companion config selects that
specification's groups. Changes to shared model tooling or scope wiring run
the whole registry, even when the same diff touches a specification.
Embedded icons and Go test data also select the icon, slash and cron seed
regressions. Changes under `evals` or to native helper sources select offline
evaluation and native adapter tests, never a live provider or guest acceptance.
The tools job installs the same pinned Go toolchain as the Go job before
the native tests or the full manual suite. The Python recovery test compiles
the actual desktop writer with `go test -c` on the tools job's own runner.
Every TLA+ module must be registered, including new files changed alone.
Every contract lists at least one group in the
[contract coverage index](FORMAL_COVERAGE.md). Each group requires an
implementation match. The unconditional Quality scope step runs
`python3 -B tools/quality_scope.py --audit-paths` and fails on an unmatched
group or a file with no checks. The Windows guest drivers under
`tools/native_windows_*` select the publisher harness tests. The `test_quality_scope` suite
also checks the tracked files in the current checkout. A file match schedules checks and cannot
establish coverage of all of its branches. A counterexample
requires the named invariant and the pinned TLC invariant exit status (12);
termination by signal or a zero exit cannot satisfy a negative case.

For C-007/C-023, run the `inbox-` cases and `mobile/src/lib/inbox-refresh.test.tsx`.
The model explores one pending page, three ordered completion identities, a read
receipt and a generation reset. `inbox-stale` restores the blind merge. The
implementation regression holds a real More promise across a read receipt in
the global, grouped and attention windows and checks List projections separately.

Startup or admission changes also run the real non-race million-event startup
test. Browser checks keep first-failure output and use their own data and
trace directories. Run the workflow manually for the full offline profile.
The first publication of a batch also runs the full TLC suite on its frozen
source. Native install and window acceptance use their platform procedures.

`PYTHONPATH=tools python3 -B -m unittest test_quality_scope test_model_check.CaseTable`
checks scope selection and the formal case registry. Use [Releases](RELEASE.md)
for the exact package and original-device acceptance requirements.

### Repository lint

Run `make lint` at the root with dev dependencies installed in frontend
and mobile. It runs `go run ./tools/lintguard` before both existing
`npm run lint` type checks. The line check reads tracked and non-ignored
new regular .go, .ts and .tsx files, including tests. It excludes dependency
and output directories (vendor, node_modules, Pods, build, dist, coverage,
playwright-report and test-results). Blank lines, comments and a final line
without a newline count. Files with 900–1000 lines warn. Over 1000 fails.

### Choosing checks for a local change

- For a localized Go change, run its regression with `-race` in the owning
  package and test affected callers through their normal entry points. Select
  specific tests in large packages when the affected behavior is well bounded.
  Use a short package timeout suited to the selected tests. Two minutes is a
  starting point for a focused run with typical fixtures.
- For PC/Web and phone changes, type-check the affected frontend and run the
  relevant unit tests and browser flows. Use the specialized native cases
  when their acceptance rules apply.
  Local test targets check the installed direct and dev dependencies before
  relying on the checkout's `node_modules` directory.
- For documentation-only changes, run `python3 tools/docs_check.py` when
  checking links and contract references. `make docs-check` also runs the
  Python tools test suite.
- For a small change with a clear scope, run only the relevant checks above.
  Once they pass, commit, integrate into local `main` and push `main`. Rerun
  affected checks before pushing if integration changes what was tested.
- Run the full suite if the impact cannot be bounded. Before every release,
  run the [full release checks](../AGENTS.md#small-changes-and-release-checks)
  on the final candidate. Keep the full suite's 25-minute Go package timeout.
  A timed-out run remains incomplete. Base a retry on the failing test,
  timing evidence or a confirmed environment change, and report which
  checks passed.
- On macOS ARM64, an old Go 1.26 patch release can crash or stall its race
  child before the requested shell starts. Preserve the first tool receipt,
  the child identity and its crash or sample stack. For the confirmed Go
  fork regression, keep `-race` and select a patched Go 1.26 toolchain for the
  retry, for example `GOTOOLCHAIN=go1.26.10 make test`.
  [Go 1.26 backport](https://github.com/golang/go/issues/79806)

### Admission, queue ordering, and search cleanup regressions

- The continuation admission regression injects a SQLite input-write refusal
  through real goal and schedule entrypoints. Verify no model call or startup
  candidate is created, the failed schedule has a terminal receipt, and retry
  can start normally. The continuation model covers both success and refusal.
- PC tests hold plan acknowledgements across terminal events and conversation
  switches. Phone tests order follow-up snapshots across RPC and Watch in both
  directions, including responses from older hosts. The paired server tests
  verify actual queue contents during startup recovery and an active backup.
  The contiguous phone event path reuses its existing roster. Tests cover
  sparse arrival, history pages, duplicate receipts and rewind.
- Search tests hold the actual background embedding call across deletion and
  inspect durable rows, including orphan cleanup on reopen. The workspace
  regression holds the first real scan and requires one successor after two
  further root refreshes.
- The visible-final recovery fixture verifies the classifier's literal
  `quote_protocol` as part of its strict decode. Native cleanup fixtures write
  their PID via atomic replacement and require a valid PID before continuing.

## Layers

| layer | what it covers | command |
|---|---|---|
| Go unit tests | config, store, memory, provider, tools, engine, search, server, CLI, TUI, and the swarm library | `go test -p=2 -race -cover -timeout 25m ./...` |
| HTTP tests | every endpoint, SSE replay and resume, the tail log page (`GET /log`, including the live-edge roster sidecar), one worker's log (`GET /agents/:agent/log`), upload path traversal, restart recovery (leftover turns, in-flight sub-agents, and the follow-up queue continue; in-flight tools are closed), PTY terminals (`GET /terminal`, same-origin / loopback Origin, DNS-rebind Host refused, project cwd), phone pairing status/token/offer (`/api/remote/*`, token never echoed), conversation search (`GET /api/search` finds a body the title does not contain; embeddings stay off until a model is pinned), SPA freeze (a Vite rebuild of `dist/` cannot steal hashed JS from a live window; a missing `/assets/*` file is 404 text, not the HTML shell) | `go test ./internal/server/` |
| Front-end unit tests | the event reducer that turns the stream into blocks, the store's conversation targeting, quoting selected transcript text into the composer (inline quotation nodes, orphaned questions and undo; tagged `<selected_text>` / `<user_request>` on send; Copy message without the wire tags; the Add to chat snapshot surviving a live stream), clipboard image paste, copying transcript text when the Clipboard API refuses (copy event plant, not a silent execCommand true), file drop onto the composer, find-in-conversation matching (count vs a paint window so a live turn does not freeze), http(s) links leaving the window, sidebar drag order (title drag after 8px, first click still opens), the search control's screen-reader name and the build number staying out of the list column, Scheduled inbox / wake banner / notice Run now and cancel / live waits sort first and show prompt / Swarm schedule caps, chrome i18n (`en`/`zh` key parity, locale persist through settings), appearance tokens (`font` / `ui_font_size` / `font_size` / `content_width` / `transcript_mode` / `palette`, directory density), tail-first history pages (`thread-log` / `thread-history` / `use-history-window` / `use-turn-jump`), dismissible settings toasts, ⌘K palette body search (`thread-search` / `palette.test`, stale hits cleared while the next query is in flight), semantic-search settings (off until a model is named) | `cd frontend && npm test` |
| End-to-end | a real browser against a real server: conversation, streaming, sub-agents, files, settings (including the per-note memory cap), theme, chrome language, font and conversation width, directory rows tracking UI size, scheduled inbox / wake banner, Phone settings without a pairing QR (Bound phones paints a reported model) | `cd frontend && npm run e2e` |
| Phone unit tests | Capacitor iOS/Android apps exist with camera permission and no native override of the configurable Gateway or QR-selected Hub; offer URI parse, Noise session, scan/paste screen, live viewfinder (frame, sweeping beam, chime on a pairlink QR), saved-ticket host chips + connecting skeleton (not the scan form), multiple tickets, computer name from `hello`/`list` `host` (not the hub hostname), slim list, resume picker (live turn / last thread / parked wait), compact transcript / watch session (goal flags + waiting), ticket-socket keepalive and reconnect banner, goal/wait banners, device model line from platform+UA (`hello`), launcher is the zwai mark not Capacitor's default; Android system back pops Add a PC, then the new-conversation screen, then a conversation, and finishes only from the inbox or the unbound scan screen; inbox search combines loaded rows with history from the paired PC; a project row starts a conversation in that project; Android release Gradle reads version/signing from env (no password in git); `android-release` refuses a store upload without a keystore, skips JDK 17, copies the APK to `bin/` | `cd mobile && npm test` |
| Phone E2E | scan screen opens a live viewfinder (frame, sweeping beam, fake-camera preview) and paste of the same `pairlink:v1` URI; a saved ticket shows host chips and Connecting, not Scan QR; Add a PC is a menu sheet; New chat and a project row open the start screen, and on a 320px-wide viewport the project row and the message box stay inside it; sub-agent header counts running workers only, finished history stays grouped and opens a separate activity log without painting worker answers as manager answers; Check for updates shows fetching, then current, an install question, or the stubbed feed error | `cd mobile && npm run e2e` |
| Work graph | `internal/graph` and `internal/store/graph_*` (catalog, merge, evidence, to-dos), `update_graph`/`read_graph` and the voluntary write and independent answer regressions in `internal/engine`, graph HTTP/SSE and phone RPC, the desktop and phone panels, `models/graph/GraphStore.tla`, and the graph evals | see [Work graph](#work-graph) and [Graph evals](#graph-evals) |
| Phone simulators | packaged iOS/Android apps bind via paste of that URI, list the seed thread, New chat, Start; native iOS Menu shows the version without Android's update action | see `mobile/README.md` (not in `make check`) |

In Settings → Tools, filter the built-in list to two and then 80 matching
tools in an isolated fixture. With persistent and overlay scrollbars, check
that only overflowing content scrolls. Tab to the page, use End and Home,
then wheel to the last switch. Check the inset focus indicator, selection,
and the conversation position after Escape. Repeat in both palettes, light
and dark, with UI and content sizes set independently.

Run `cd frontend && npm test -- src/styles/workbench-selectors.test.ts` to check
the workbench interaction foreground mapping. In both light and dark modes,
override `--accent-text` on FOFA’s `html` element. Answer copy hover and the
model picker focus outline should follow it while `--brand-to` stays unchanged.
Remove the override and check that both colors return. On zwai, the outline
uses `--foreground` and copy hover keeps its `--accent-foreground` fallback.

PC palette verification (`F-410`): `cd frontend && npm test -- src/components/app/palette.test.tsx`
covers command filtering by aliases and visible localized labels, Enter,
pending/empty/error states, filtered local
fallback, semantic server ranking (including blank titles and query whitespace),
and stale responses after editing or closing. `npx playwright test palette-search.spec.ts shell.spec.ts`
also checks real keyword-body indexing and browser interaction; pending/error
and semantic responses are controlled fixtures, without a real model.

Phone output verification (`F-224`, `C-020`): `go test -race ./internal/remote`
checks bounded listing and content frames, traversal and symlink escape;
`cd mobile && npm test -- --run src/lib/remote-files.test.ts src/lib/client.test.ts`
checks pagination, chunk assembly, preview limits and safe HTML/SVG
classification. The sealed `DeviceLink` tests cover progress across successive
inactivity windows, the original reply arriving after a silent window, and
cancellation discarding a late reply while the shared link stays open.
`cd mobile && npx playwright test e2e/walkthrough.spec.ts -g 'a phone lists PC outputs'`
opens the offline PC conversation, checks that Outputs starts at the first
workspace level, opens one folder on tap and then previews its file.
`mobile/src/components/file-browser.test.tsx`
also covers nested folders staying collapsed, search through collapsed paths
and refresh returning to the default fold. The disposable
native fixture `mobile/e2e/ios-wait-layout.swift` also opens the same file
in a packaged iOS simulator app; the fixture does not alter a release build.

Observed Go coverage on the 2026-09-27 integrated candidate, from
`go test -race -cover -timeout 20m ./...` (background paths can vary between runs):

| package | coverage |
|---|---|
| `frontend` | 92.9% |
| `internal/memory` | 96.9% |
| `internal/provider` | 91.2% |
| `.` (swarm library) | 95.0% |
| `internal/tools` | 98.3% |
| `internal/store` | 90.7% |
| `internal/search` | 90.6% |
| `internal/engine` | 90.1% |
| `internal/config` | 88.7% |
| `internal/terminal` | 97.8% |
| `internal/server` | 89.9% |
| `internal/slash` | 92.9% |
| `internal/lease` | 92.9% |
| `internal/tui` | 87.8% |
| `internal/app` | 88.8% |
| `cmd/zwai` | 85.9% |
| `internal/remote` | 92.7% |
| `internal/wakeup` | 95.7% |

The table above predates the graph kernel and is not a fresh whole-repository
run. A later partial measurement of the current tree, `go test -cover` without
`-race` on only these packages, read `internal/graph` 82.4% (below the 90%
target for new code; it has not been raised yet), `internal/store` 91.3%,
`internal/remote` 93.9% and `internal/server` 90.8%. Re-measure with the
whole-repository command before quoting any of them as a baseline.

`internal/wakeup` is the phone-host sleep assertion. `TestSetDoesNotBounceTheAssertion`
is why a settings reload cannot release and re-acquire (idle sleep wins that
gap). `TestDarwinCaffeinateUsesSystemSleepAndParentPID` freezes `caffeinate -s
-w <pid>`. `TestHostKeepAwakeFollowsPairingAndSurvivesReload` is the host
wiring: pairing on holds, the switch off releases, Reload does not drop.
`TestHelloStoresThePhoneLabelOnThisFingerprint` plus
`TestDecorateBindingsJoinsHubRowsOntoLocalLabels` are why Bound phones
can show a model: `hello` is keyed by the pairlink fingerprint, a quiet
reconnect does not wipe the label, and a phone that has not said hello
stays a fingerprint. `TestHelloAndListNameThisComputer` plus
`mobile/src/lib/store.test.ts` are why the phone chip is this PC's
`display_name`, not the hub hostname, and why a second scan of the same
fingerprint replaces the ticket.
`TestBlankRemoteDisplayNameSeedsTheMachineHostname` is why a blank Settings
name becomes the hostname instead of a compiled label. `TestHostOfferAndServeLinkOverRelay` sends `hello`
and asserts the bindings list carries that label. `mobile/src/lib/device.test.ts`
builds the one-line label from platform + UA.

`internal/remote` is the phone RPC. `TestListDefaultsToFiveAndOmitsProjectSecrets`
is why the phone never sees a project prompt. `TestListRecentPageDoesNotCountLiveRows`
is why In progress does not eat the Recents quota: four parked waits plus
six idle conversations still return five project rows, and More stays on
that idle list. `TestRunningRosterCarriesTheProjectSoTheFolderStillListsIt`
is why a live row still names its project: the phone lists it under that
folder without putting it back on the idle page. `TestCatalogListsReadyModelsAndHidesEndpointSecrets` is why
the phone's model list has a second provider and no endpoint secret.
`TestCatalogOmitsAProviderThatWasSwitchedOff` is why that list also drops
an endpoint the desktop switched off.
`TestPngBytesNamedAsTextStayAFile` is why a png named like a text file is
still a file, and `TestABadSelectionDoesNotLeaveAnEmptyConversation` is
why a refused model does not leave an empty thread.
`TestSlimListPayloadStaysBounded`
caps the default list. `TestUDPBlockedListAndSendStayOnRelay` is the
UDP-blocked path: QR pixels round-trip to the same URI, then list and send
stay on `path=relay`. `TestWatchLiveSendAndUnwatch` plus the kinds freeze
in `watch_test.go` keep phone `watch` on the same seq/kind bus as desktop
SSE, clip `spawned` bodies, and stay under the 64KiB pairlink frame.
`TestWatchOpensAtTheLiveEdgeNotTheOldestEvent` is why a long conversation
on the phone does not start at seq 1 — and why that tail arrives on
the `watch` RPC `ready`, not a trickle of `event` frames.
`TestWatchFirstSnapshotFitsAPhoneScreen` is why first `watch` is a
live-edge page (24), not the whole last turn of a pursuing `/goal`.
`TestWatchOpensOnTheLastTurnNotEarlierOnes`
plus `TestLogPagesOlderEventsBeforeTheViewport` are why first paint is the
live edge of the last turn and pulling up loads earlier events. `TestWatchEmptyLastTurnReadyStillPages`
is why an empty live turn still carries a log cursor, and
`TestLogZeroBeforePagesOlderThanLastTurn` is why `log` with `before` 0
pages older than that window.
`TestLogFindsEarlierAnswerPastHiddenSubagentBookkeeping` covers a long run of
phone-hidden subagent calls and results: one `log` RPC must reach the prior
answer instead of returning another empty-looking page. The phone screen unit
test retains its hidden-tail explanation as a fallback; opening-entry unit tests,
`conversation-open.spec.ts` and `walkthrough.spec.ts` cover automatic first-visible
history before the user requests more. Do not count a visible completion divider
as an empty window merely to force older answer text onto the screen.
`TestPhoneListAndOpenSurfaceGoalAndParkedWait` is why a parked `/goal` wait
is on the phone roster (`waiting`) even when it is not on the recent page,
and why `open` carries the objective flags plus the wake snapshot.
`TestHumanLineDropsScheduleAndMemoryJargon` plus
`TestListActionOmitsAWakeEnvelope` are why `list.running[].action` is
findings / a command / assistant prose, not `schedule_wake({…})` or
`memory({…})`, and why a quiet scheduled check does not become the Recents
subtitle.
`TestRunNowCancelWaitAndResumeGoalMapOntoTheEngine` is Run now / Cancel wait /
Start goal over pairlink. `TestWatchReadyAndArmPushCarryWaitingStatus` is why
`watch` `ready` and a live `schedule` frame carry `status.waiting` / `wake`.
`mobile/src/lib/session.test.ts` queues `event` until `ready` so an old
host that still streams catch-up still paints once, a later empty
`ready` must not walk the log cursor forward, and a listing stub stays
on screen until that `ready` (a tap is not a freeze).
`TestStatusGoesOfflineWhenHubCloses` is why a dead hub socket cannot keep
minting a QR the phone will redeem as `host offline`: status follows idle-drop
and reconnect of that WebSocket.
`mobile/src/lib/client.test.ts` is why a phone ticket socket keepalives
with a punch-ping data frame, rejects in-flight RPC on `onclose`, maps an
abnormal close to the can't-reach copy and a close reason to a server
refusal (not one reconnect sentence), and sends `hello` with the model
line once the session is up. `mobile/src/components/host-chrome.test.tsx`
is why that chip is green while the socket is up and gray while it is not.
The Capacitor shell in `mobile/` has its own unit tests
and a Playwright paste/scan screen; `mobile/native-project.test.ts` asserts the
iOS and Android trees ship with camera permission, no native override of the
configurable Gateway or QR-selected Hub, and
the zwai launcher (not Capacitor's default icon), and that Android release
Gradle takes version/signing from the environment (no password in git).
`mobile/src/components/thread-screen.test.tsx` and the phone walkthrough also
verify that Android system Back and the header button return from a sub-agent
log through its list and conversation, including a history refresh that omits
the selected agent before Back.
`mobile/scripts/android-release.test.ts` is why `make mobile-android-release`
refuses a store upload without a keystore, skips JAVA_HOME 17, and copies
the APK into `bin/`. `internal/update` is why a Mac desktop install only
accepts this repo's `zwai-<version>-darwin-<arch>.zip`, skips drafts, searches
past a phone-only latest Release for the newest Mac package, and
swaps `zwai.app` before reopening. `windows_feed_test.go` covers paged search,
architecture and tag selection, ambiguous URLs, cache bypass and refusal of
in-place installation. `TestWindowsUpdateAPIOffersADownloadButNoInPlaceInstall`
checks the HTTP result. With `ZWAI_E2E_FOFA=1`, `product-mode.spec.ts` starts
from the signed-out gateway screen. A pointer click on **Check for updates**
must reach the app menu with either sidebar width, issue a fresh check and show
an actionable ZIP link while chat stays inert. A visibility check alone misses
an overlapping sign-in screen. The Windows cases in `desktop-update.spec.ts` check the
exact URL passed to the browser opener and that no install request is sent. `internal/update/apply_recovery_test.go` proves install exclusion, retry after failure, old-file recovery after launch rejection, and native launch arguments. `internal/app/update_test.go` verifies the absolute data directory is retained; `cmd/zwai/engine_cli_test.go` and `frontend/src/lib/desktop-presence.test.ts` verify the window PID reaches presence. `frontend/src/lib/desktop-update.test.ts` and `frontend/src/components/app/desktop-update.test.tsx` cover long-running checks, stale responses, quiet background failures and manual recovery. `frontend/e2e/desktop-update.spec.ts` drives those interactions with an offline update feed; its clock and API interception prove the UI flow, not an installed native upgrade. `internal/release` is why `make release` refuses a dirty version, uploads
only the required platform assets, and fails when a required asset is absent
after upload. `internal/desktop/pack` refuses a
non-release version so `make desktop-release` cannot stamp a dirty describe.
`internal/desktop/winpack` refuses the same kind of version and writes both
`zwai-<version>-windows-amd64.zip` and `zwai-<version>-windows-arm64.zip`; a
failed second architecture removes the first zip from that attempt.
`TestWindowsZipsRequireAGUIProgramWithAnExplorerIcon` checks both PE machines
and the GUI subsystem. The compiler test reloads the embedded icon and checks
16, 32, 48, 64 and 256 px. `tools/test_release_windows.py` checks the single
`zwai.exe`, CPU and GUI headers and the file extent of its resource directory.
A previously published digest can still identify a historical console build.
A ledger row without Windows does not become a required platform. The cross-compile itself is checked by
`GOOS=windows GOARCH=amd64` and `GOARCH=arm64` with `CGO_ENABLED=0`; those
commands do not open a Windows desktop.
`TestMacReleaseZipContainsFinderIcon` checks the installable ZIP's icon
resource and plist reference; `TestFinderIconMatchesTheRuntimeDockMark` asks
macOS to decode the ICNS and compares it with the runtime mark, so changing
the source PNG without regenerating the Finder asset fails. `MacInstallerIconTests` makes the release driver
reject a new Mac ZIP lacking either before upload. Native acceptance must still
inspect the extracted `.app` in Finder and launch that same package because the
runtime Dock icon is independent. `TestPhoneLauncherSlotsMatchTheDesktopMark`
is why those PNGs are `internal/desktop/appicon.png` painted into the iOS/Android
slots (`go run ./mobile/scripts/genicons.go`).
`mobile/src/lib/resume.test.ts` is why bind opens a live turn (or the last
thread, including a parked wait) instead of parking on New conversation,
and why a tap paints a listing stub instead of freezing on the inbox.
`mobile/src/app.test.tsx` and `mobile/e2e/walkthrough.spec.ts` also assert that
explicitly selecting a saved PC stays on its inbox rather than applying this
startup resume rule to that PC's live or last conversation.
`mobile/src/lib/phone-shell.test.ts` and `mobile/src/app.test.tsx` are why a
saved ticket paints host chips and a connecting skeleton on the first frame
instead of the scan form, and why Add a PC is a sheet. A saved model alone
keeps pairing available until the user enables the Chat tab on this phone.
Then LOCAL opens Chat first when no PC is paired
(`direct-chat-screen.test.tsx`, `provider-sheet.test.tsx`,
`openai-wire.test.ts`, `openai-client.test.ts`). `mobile/e2e/direct-chat.spec.ts`
drives discover and a reply against a routed endpoint, and opens the thought
row after the answer. A multi-event body paints one token per turn
(`openai-client.test.ts`), including a device chunk source that delivers
bytes before the call returns. A responses rejection of an image part is
sent once more as chat completions, and that retry uses `image_url`
(`openai-client.test.ts`). A rejected reasoning summary is omitted and the
responses call is tried again. A different responses 400 is not retried.
`rosterFingerprint` is why a 2s inbox poll that repeats the same roster
does not remount the row mid-tap. `mobile/src/components/markdown.test.tsx` renders `$n$` as KaTeX and copies a
fenced body (including when the Clipboard API refuses), paints `**bold**` and GFM tables, keeps a filesystem path
from becoming a webview navigation, paints a `chart` fence as a plot with a table of the same rows, holds a truncated chart, and leaves a `json` fence and a finished invalid chart as code. `mobile/src/lib/chart-spec.test.ts` is the same parser as the desktop, including an `x`/`y` caption whose row uses other keys. `mobile/src/components/phone-chart.test.tsx` covers line, area, bar, stacked bar, and pie marks. `mobile/src/lib/copy-text.test.ts` is why
that copy plants on the `copy` event instead of trusting WebKit's boolean. `mobile/src/components/thread-blocks.test.tsx`
is why a user bubble uses that same markdown, not the source markers.
`mobile/src/components/home-screen.test.tsx` is why a parked wait sits in
In progress as Waiting, not a quiet Recents row, why a live conversation
is also listed under its project, why that project folds (and stays folded
across a remount) while the new-conversation control is an icon, and why a live
`schedule_wake` / `report_schedule` envelope is not the subtitle.
`mobile/src/lib/inbox-groups.test.ts` is why a roster row with a project
lands in that folder even when `threads` omitted it, and why a live row
with no project stays out of Recents.
`mobile/src/lib/inbox-preview.test.ts` pulls findings and drops the tool name.
`mobile/src/components/host-chrome.test.tsx` is why the menu prints the package version.
`mobile/src/components/thread-screen.test.tsx` is why an empty earlier page does not immediately ask again, why a queued action targets the selected message, and why a standing `/goal` is
Pursuing / Blocked / Paused with Start only while unfinished, a completed goal
hides its strip without clearing stored state. `mobile/src/lib/transcript-goal.test.ts`
retains a localized completion notice from the JSON `goal_complete` payload.
A parked wait is Waiting
with Run now / Cancel wait rather than a silent Send box, a long
objective stays one truncated line so that chrome cannot cover the composer,
and Earlier sits outside the scroller so a live-edge tail can still page.
A scroll that is already at the top does not itself ask for another page.
After the bounded opening backfill, further requests use Earlier or a pull.
The send menu and each live queue row offer insertion into the next manager
request and immediate interruption. `mobile/src/lib/phone-turn.test.ts`
checks the single RPC with selected row and expected turn IDs.
`mobile/e2e/walkthrough.spec.ts` drives all three choices in the paired phone
composer. `mobile/e2e/ios-followup-delivery.swift` drives the same packaged
web assets in iOS with its native keyboard and scripted PC. The real HTTP
model boundary, selected-row rollback, HTTP and encrypted Pairlink admission
are covered by `internal/engine/followup_delivery_test.go`,
`internal/server/followup_failure_test.go` and
`internal/remote/followup_relay_test.go`. The old split RPC is the fault
switch in `models/lifecycle/FollowupDelivery.tla`.
The same walkthrough selects answer text and checks that Add to chat stays near
the highlight: below the native menu's reserved space when there is room, or
in its own row below a selection at the transcript bottom. The docked-row
check measures the action against the transcript viewport's bottom, including
its copy controls and durable completion timestamp, and still requires it to
follow the selection without overlapping the transcript. The floating panel
must leave eight pixels inside the content area. The transcript's bottom
padding cannot supply that clearance. The component regression covers a
single-line toolbar that would otherwise cover the copy control and timestamp,
as well as wrapped labels. A fixed text-to-button
maximum would incorrectly count that metadata as blank space. On the old fixed-corner layout
the gap was 300.5 CSS px on a 375px phone; the position regression failed
before the fix. Android's isolated debug package was long-pressed in the real
WebView: Copy/Share/Select all and Add to chat were visible without overlap
for both a top and bottom selection, and tapping Add to chat created the quote
draft in both cases. The disposable iPhone 17
simulator fixture likewise showed the native Copy menu with a hittable Add to
chat button; tapping created the quote draft. WebKit's phone layout test also
checks the quote action and draft. Browser E2E alone cannot render either
operating system's selection toolbar.
`TestLogPageStillSealsAfterTheHostNameIsStamped` is why an earlier page
still fits after the display name and the seal, instead of vanishing and
dropping the link.
A long tool path must not stretch the column (`min-w-0` / `break-words`).
`mobile/src/lib/transcript.test.ts` is why a `schedule` payload is **A wait is armed.**, not the JSON, a `progress` pulse is not a notice, a findings `report_schedule` is that prose as a notice rather than a tool chip, adjacent thoughts and tools fold while an answer stays visible and splits the group, and Planning sits under a closed answer instead of on the fold above it.
`mobile/src/lib/tool-preview.test.ts` pulls `findings` (not `prompt`) for the collapsed chip, and a wait roster is counts rather than `elapsed_ms`.
`mobile/src/components/thread-blocks.test.tsx` keeps that roster off the user bubble and the expanded tool body.

`mobile/src/lib/app-update.test.ts` is why the phone asks GitHub Releases
itself, searches past a desktop-only latest Release for the newest Android
APK, ignores a draft, a prerelease, the version already installed, and
any artefact that is not this repo's `zwai-*-android.apk` on a GitHub host.
A menu check always requests: a fresh cache and Not now do not answer it,
and a failed response is that response's error rather than silence. The
quiet bar still stays silent on failure.
`mobile/src/components/update-notice.test.tsx` checks starting an install
and retaining dismissal across screen changes. `mobile/src/components/version-check.test.tsx`
is why the menu shows fetching, the current build, the install question, and
the feed error. The browser walkthrough does not check on its own, so
`mobile/src/app.test.tsx` still sees no Update button.
`mobile/e2e/version-check.spec.ts` drives the menu against a fixture feed.
Its Android bridge fixture holds an install open while navigating through
the inbox, User center and New chat, then opens and closes the manual
update sheet using its enabled Close button while Update remains disabled.
It requires the same byte progress on each screen, one install
call and one progress listener that is removed after completion.
For packaged Android verification, use a disposable offline emulator and
a throttled fixture APK. Drive the same navigation in the WebView, verify
that a duplicate native bridge call receives `install_in_progress`, and
check that Android reaches the system installer once for the fixture APK.

`mobile/src/lib/mock-link.test.ts` is why the walkthrough host answers the
same ops with the same shapes, streams a turn to whoever is watching, says
the turn is over on the frame that ends it, and is one PC seen down two
sockets rather than two PCs (React strict mode opens two). Without it the
inbox and a conversation had no end-to-end coverage, because Playwright
could not get past the scan form. `mobile/e2e/walkthrough.spec.ts` drives
those screens on it: live rows separate from recents with an age on each,
a turn that folds its work behind the answer, a short conversation resting
on the composer rather than under blank space, New chat (and a project row's
icon) opening what it started, a project folder folding while its live row
stays under In progress, inbox search narrowing the rows, a page loaded
with More still there after the inbox refreshes, a loading status while
open is held (`?pause=open`), and the composer's model, thinking level,
and attach control.
`mobile/src/lib/inbox-window.test.ts` is why a later first page does not
drop rows More already loaded, and why a page-one row that left that page
does not stay.

`mobile/src/components/composer.test.tsx` is why Enter sends but Shift+Enter
and an IME candidate list do not, why send stays off until there is
something to send, and why the box grows with the text but stops before the
transcript loses its last answer. `mobile/src/components/inbox-row.test.tsx`
is why a pending question is filled rather than tinted like a wait, and
`mobile/src/lib/when.test.ts` is why a PC whose clock runs ahead reads as
`just now` instead of a negative age.
`TestAParkedWaitCarriesItsSummarySoTheRowIsNotJustABadge` is why that row
has a line and a date at all: `list` keeps a roster thread out of
`threads`, so reading either off the Recents list would have read nothing.
`mobile/src/components/home-screen.test.tsx` is why Running has no date
(it is happening now) and a wait does, and `mobile/src/lib/resume.test.ts`
is why a host that flags the wait on the thread and sends an empty roster
still gets both, without a stale thread line overwriting a roster row the
host did send. `detailFromListing` is why that line does not then read as a
turn: the stub a tap paints would swap the Waiting header and the schedule
banner for Stop for the one frame before `open` answers, which no
Playwright assertion is fast enough to see.
`mobile/src/components/pull-to-refresh.test.tsx` is why a short tug scrolls
and a long one reloads, and why a drag that starts mid-list is never a
reload, and why only the release springs: a finger still dragging gets no
height transition. `mobile/src/lib/motion.ts` is why a reader whose system
asks for reduced motion gets an instant jump instead of a smooth scroll; the
transcript tail and the turn-navigation chip share that decision. Camera on a real device is the product path (`make mobile-ios` /
`make mobile-android`).

`frontend` is the embed plus the incremental Vite rebuild (`Ensure` /
`Load`). The fingerprint and `npm` runner are tested against a fake tree;
`Load` returns the embed under `go test` so `go test ./...` does not
require Node. `TestCommittedLockfilesMatchThePublicNpmRegistry` refuses a
lockfile whose `resolved` hosts are not `registry.npmjs.org` — npm 12
treats those tarballs as remote packages (`EALLOWREMOTE`) on a fresh clone.
`frontend/ensure_dependencies_test.go` regresses empty/partial installs newer
than the manifests, missing production/development packages, missing compiler
entries and broken executable links. Install must include development packages
and pass revalidation before build/stamping; a current bundle does not require
Node. `frontend/ensure_build_lock_test.go` uses separate processes to prove
one shared checkout builds once and that a waiting preparation can be cancelled.
`frontend/ensure_process_test.go` runs the real offline npm → shell → Node
chain and cancels after the descendant starts writing. It requires the original
context cancellation error, then lets another builder acquire the lock and
asserts the old writer cannot change the output. Separate cases let npm exit
successfully or with an error while a background child remains. The Unix helper
and Windows Job Object fixtures exercise their own process ownership paths;
Windows cross-compilation is build evidence and does not certify those runtime
tests or native Windows behavior.
These fixtures do not replace the original-checkout native command check below.
`assembleApp` in `cmd/zwai` is the two-line call that
production `desktop` / `web` go through.

What is deliberately not unit-tested: `main`, `runDesktop`/`runWeb`/`runTUI` (thin
wrappers around functions that *are* tested), `desktop.Run` (opens a native
window) and `tui.RunClient` (drives a real terminal). The rest of `internal/desktop`
is tested: traffic-light geometry, hopping AppKit geometry onto the main
thread (Wails delivers window events off-thread), the quit-time
`Window #1 not found` filter, that the Dock icon is a real PNG with
transparent rounded corners on Apple's 824/1024 icon grid, wired into
`application.Options`, that `WritePhoneIcons` paints the same mark into the
iOS App Icon and Android mipmaps (not Capacitor's default lattice), and that
`prepareBundle` writes a Local Network
Info.plist under the cache dir (the `syscall.Exec` re-exec itself cannot
run in a unit test). The window itself still cannot be opened in a unit
test. Each untestable shell was
split so that everything which can fail is testable: `startDesktopServer`
returns the window options without opening a window, and closing that
window does not stop the engine. `serveWeb` takes an injected stop signal
and leaves the engine up. `runTUI` attaches with `ensureEngine` and
`tui.RunClient`. `TestEnsureEngineReplacesAnOlderBuild` checks why a newer
binary replaces the process it would otherwise attach to.
`TestReplacementStopsOnlyAfterTheCheckpointAcknowledgement` requires a durable
handoff acknowledgement before stopping a capable engine.
`TestEnsureEngineWaitsUntilTheTurnIsNotExecuting` covers the older engine's
quiet wait, which does not wait on a human question or a parked schedule.
`TestLegacyRestartUsesOneDeadlineWithoutAConfirmation` and
`TestEnsureEngineAutomaticallyReplacesAnOlderBusyEngine` bound that legacy
wait without terminal input. The launcher reports progress every 5s and shares
one 30s budget across handoff, process exit and replacement readiness.
`TestEnsureEngineStartsWhenTheOldProcessDiesWhileWaiting` is why a process
that exits during that wait does not fail the launch.
`TestKillEndsAProcessThatIgnoresStop` is why that kill follows a ignored
SIGTERM with SIGKILL. `TestSameEngineIsTheBinaryThatWasStarted`
is the match (version plus executable identity). `assembleTUI` / `buildTUISwarm` still build an in-process
swarm for renderer tests. The window itself is verified by hand — see below.

## Model first

Most serious bugs here have been ordering bugs, and example tests only cover
the orders someone thought of. For a protocol with a model under `models/`,
or a new one built from the same kind of locks, channels and cursors, the
model comes first:

1. State the change in the model. To test a suspicion, add a Boolean switch
   that restores the suspect behaviour, plus a case in `tools/model_check.py`
   that names its source (commit or guard) and the invariant it must break.
2. Run `make model-check`. The current design must pass and each switch must
   fail on its named invariant. Add a `Never*` witness for any scenario an
   invariant depends on, so it cannot pass only because the scenario is
   unreachable.
3. Treat each counterexample as a hypothesis. Write a test on the real code
   that follows the trace (Go for the engine, the store or HTTP; Vitest for a
   client) and watch it fail before the fix. A trace the real code cannot
   reproduce shows that the model is wrong.
4. Fix the code and keep the test and the case.

Every input variant's current case checks its complete safety list. The two
generation protocols explicitly declare which real guard-removal obligations
need failure seeds; their other safety properties remain checked. Unlisted
models retain the original requirement to seed every non-TypeOK invariant.
Variants sharing one TLA specification share switch/witness coverage, while
each still requires its own full current case. `tools/test_model_check.py`
checks this registration separately from TLC, including removal regressions.
The accepted-answer witness proves model reachability, not an observed ACK bug.

Accept a new model only after it re-finds a historical or current fault. The
lifecycle model re-found two shipped handoff faults; the stream model found
the shipped rewind faults before their fix. The scheduling-authorization model
re-found the original manual-cancellation gap and exposed three further faults
that were then reproduced on the real HTTP/engine/store boundaries before
their fixes. Parsers and
reducers whose input space is large but whose rule can be stated get a
property, fuzz or differential test instead (see "Fuzz and property tests").
To close the gap between a model and the code, replay the code's own
interleavings against the stated rule, as the history replay property does.

## Installed skill publication model

`models/skills/InstalledSkills.tla` checks one skill name in two projects
with two independently staged installers per project. Installation stages
and validates the archive before `Publish` checks the external namespace
and renames the complete directory under the project skill store lock.
`List` and `Load` map to the metadata catalog and the on-demand body
read used by the project HTTP handlers and the agent `load_skill` tool.
Removal detaches the visible package before cleaning up the hidden tree.
Project deletion invalidates retained catalog handles before filesystem cleanup.
The model keeps private stages to exercise publication attempts after deletion.
`Learn` and `Review` represent operations in the distinct learned-memory
namespace, even when it contains the same skill name.

The current case checks validated publication, preservation of an existing
package against a competing installer, immediate removal from lookup,
project-scoped reads, metadata-only list results, and separation from learned
lookup and review writes. Seeded violations check each guard. Separate witnesses
exercise metadata listing, body loading, invalid staging, competing
installers, the same installed name in two projects, the same name in
learned and external skills, a learned-only load miss, and a fresh read miss
after detachment. A reinstall can publish while old detached files await cleanup.
A separate witness reaches project deletion with an upload already staged.

The model abstracts archive and YAML validation to a Boolean outcome and
treats the filesystem rename under the project skill store lock as atomic.
Failure or cancellation before publish is stage abandonment. Hidden cleanup
can stall. The model represents one or more hidden trees with a single flag.
It assumes cooperating engine writers and makes no
fairness or eventual-success claim. Real Go tests cover archive and path
validation, filesystem publication, concurrent installers, and the agent
model-call boundary. The server test pauses the ZIP request body while its
project is deleted, then checks the response and the removed directory.

```bash
make model-check
python3 tools/model_check.py --fetch installed-skills-current --out /tmp/installed-skills-model
```

## Sub-agent concurrency cap (opt-in, `C-009`)

`models/swarm/ConcurrencyCap.tla` checks one task. Holders are the sub-agents
inside a model call, oldest first. A programmatic spawn waits until
`Len(holders) < cap`. Lowering the cap keeps that oldest prefix and stops the
rest. `ShrinkKeepsHolders` is the v0.1.77 gate, which left those holders
running and must break `HoldersWithinCap`. `NeverPreempted` is a witness that
a lower cap can stop a holder. The model does not prove Go locking, or that a
tool which ignores cancel releases its slot before it returns.
`TestLoweringMaxConcurrentStopsNewestHoldersAndKeepsTheEarliest` covers a
model call that honors cancellation: the newest holder stops, the earliest
keeps the slot, and a queued worker stays out until that slot is released.

```bash
python3 tools/model_check.py --fetch concurrency-cap-current concurrency-cap-shrink-keeps-holders concurrency-cap-reach-preempt
```

## Phone running roster (C-006, C-019)

`models/mobile/PhoneRoster.tla` checks the phone projection after a sub-agent
watchdog finish. That run stays failed. A parent error does not remove a peer
that is still running, and a retain receipt does not revive the finished run.
The running count is one row per worker. Applying the ready snapshot does not
move the history cursor to a sidecar spawn. `IgnoreTimeout` is the projection
that treats the watchdog finish as an error and leaves the worker running.
The model does not represent the timer or the three-failure manager stop.

```bash
python3 tools/model_check.py --fetch phone-roster-current phone-roster-ignore-timeout phone-roster-reach-timeout
```

## Renderer recovery decision (C-034)

`models/desktop/RendererRecovery.tla` checks the paint acknowledgement, not
pixel thresholds, ScreenCaptureKit or the wall-clock grace. A current WebKit
snapshot requires challenge pixels and body contrast. A flat presented frame
can still veto it. A missed, hidden or refused
capture stays with the WebKit result. The first foreground failure reloads
once; a later failure opens a successor on the same engine, and the second
successor exhausts the budget. Leaving the foreground starts a new grace and
does not spend it. The five-minute stable reset is outside this model.

`renderer-recovery-unverified-paint` accepts an unverified WebKit image
and must break `HealthRequiresCurrentPaint`, including when window capture
is unavailable. `renderer-recovery-ignore-presented` restores the decision shipped through
v0.1.77 and must break `VisibleFlatIsNotHealthy`.
`renderer-recovery-unknown-as-flat` counts an unknown capture as a blank body
and must break `UnknownPreservesSnapshot`. `renderer-recovery-skip-reload`
opens a successor without the one reload and must break
`ReplacementFollowsReload`. `renderer-recovery-background-spends` spends the
budget while the window is away and must break `RecoveryStaysInForeground`.
The reach witnesses keep a readable body, a flat body, the reload, the
successor and a healthy unknown capture reachable. `make model-check` includes
these cases. The Go tests still own the sampled image and the real controller.

```bash
python3 tools/model_check.py --fetch renderer-recovery-current renderer-recovery-unverified-paint renderer-recovery-ignore-presented renderer-recovery-unknown-as-flat renderer-recovery-skip-reload renderer-recovery-background-spends
```

## Diagram paint admission (`C-005`)

`models/desktop/DiagramPaint.tla` checks the decision in `mermaidSVGDataURL`,
not WebKit's SVG painter or the product pixel caps. A diagram is mounted only
when its edge, area, element count, text length and byte count are all inside
the budget. Dropping any one check must be caught by that axis alone: a legal
edge with too much area breaks `MountedPixels` and does not need to break
`MountedEdge`. `diagram-paint-reach-mount` and `diagram-paint-reach-source`
keep both outcomes reachable. The Vitest cases own the real caps, including a
value that is legal on every other axis.

```bash
python3 tools/model_check.py --fetch diagram-paint-current diagram-paint-ignore-edge diagram-paint-ignore-pixels diagram-paint-ignore-elements diagram-paint-ignore-text diagram-paint-ignore-bytes diagram-paint-reach-mount diagram-paint-reach-source
```

## iOS startup prompt model (opt-in, `C-045`)

`models/mobile/IOSStartupPrompt.tla` checks the shell's document-start decision,
not WebKit IPC. The current case binds static Capacitor cookie and HTTP flags
before the page runs and never waits on a startup prompt. `SyncConfigPrompt`
restores the 7.6.9 query and must reach an unanswered prompt.
`InstallAfterNavigation` lets the script run before those flags are bound.
`NeverReady` is a witness that a normal launch can finish. The phone test
executes the installed 7.6.11 `native-bridge.js` and the Swift registrar.
The headless Swift compile has its own two-minute budget for cold SDK modules.
The registration cases retain their per-process deadline. A failed spawn
reports its error code or signal and elapsed time. Quality uploads the private
fixture receipts with `browser-quality-evidence` when the client job fails.
The installed script retains the verified 7.6.9 SHA-256:

```bash
cd mobile && npm test -- scripts/ios-bootstrap.test.ts
python3 tools/model_check.py --fetch ios-startup-current ios-startup-sync-prompt ios-startup-install-after-navigation ios-startup-reach-ready
```

## Backup protocol model (opt-in, `C-044`)

Run `go test -race -count=1 -timeout 5m ./internal/backup` and filter the
engine, server, desktop bridge and command tests by `Backup|RestoreWithoutReplace|PreviewCannotApplyAnApprovedRestore`.
Run the backup settings and file-picker unit tests and `frontend/e2e/backup.spec.ts`.
Verify separate omission counts on download, save and preview, plus
regular-file bytes on restore. `large_archive_test.go` lowers the v1 limits
to exercise v2, checks encoded paths, checksum failures, the absolute caps
and a highly compressible file. Keep raw traversal and ZIP bomb refusal
checks for untrusted input. Check a mode-000 workspace file with and
without `skip_unreadable`, including the preview warning, an untouched
previous backup and refusal to skip project memory.
Run `go test -count=1 -timeout 8m ./internal/backup -run TestCallersReturnAnInjectedFailure`
separately. It injects failures at every step of each operation until a
successful run leaves the counter untriggered.

`internal/server/backup_preview_permission_test.go` checks full and
project previews through both JSON paths and streamed uploads. Even
with all replacement flags they must leave the project and data
generation unchanged. A separate insufficiently confirmed restore
also leaves them unchanged. Only the approved restore replaces the
record and advances the generation once.

`models/backup/DataBackup.tla` checks the backup and restore state machine, not
SQLite and not the rest of the engine. The current case keeps three properties:
a restore cannot start while work is active, and a backup can start then only
by recording that work as omitted from the snapshot; a failed full restore
leaves the generation unchanged and the snapshot restored; a project restore
cannot write an identity another project holds. `AllowWhileBusy`,
`SkipRollback`, and `AllowForeignIdentity` each remove one of those guards,
and TLC must find that case. `NeverCommitted` is a witness that a successful
restore is reachable. `NeverOmitted` is a witness that a backup can leave
running work out of the snapshot. `make model-check` includes the cases.

## Lifecycle protocol model (opt-in, `C-001` / `C-027`)

The Go tests reproduce the interleavings someone thought of. The protocol
behind the restart handoff, Stop, parked workers, idle exit and shell presence
is small enough to check every interleaving with TLC instead.
`models/lifecycle/EngineLifecycle.tla` models one data directory, one
conversation and one launching shell: the old engine (same or other build),
the C-027 handoff, the replacement's publish and restoration, Stop on a live
runtime or before restoration, normal finalization and worker parking, and
each engine's idle watcher.

```bash
make model-check                              # every case; first run fetches TLC
python3 tools/model_check.py --list           # cases, expected outcome, source
python3 tools/model_check.py pre-d77e8d4 --out /tmp/model   # one case, kept output
```

It needs Java. `tools/model_check.py` uses `--jar`, `$TLA2TOOLS_JAR` or
`~/.cache/tlaplus/v1.7.4/tla2tools.jar`; `--fetch` (which `make model-check`
passes) downloads that pinned release once and checks its SHA-256, and nothing
is downloaded without it. Each case runs in its own directory under `--out` (a
fresh temporary directory by default) with its config, TLC output and any
counterexample trace. It is not part of `make check`.

Four safety invariants are checked: in-memory work never outlives its engine
(`WorkHasLiveOwner`); an unstopped checkpoint always has an engine that will
restore it, outside the shell's spawn step and a human cancel
(`CheckpointHasOwner`); an acknowledged Stop is never undone by restoration
(`StopIsFinal`); an opened window has an engine until it closes
(`WindowHasEngine`). Each Boolean constant restores one earlier or removed
behaviour, and the case table states which invariant it must break:

| case | source | breaks |
|---|---|---|
| `current` | every switch off | nothing (574 distinct states) |
| `pre-d77e8d4` | shipped code: the restart deadline bounded the replacement child, which restored before publishing | `CheckpointHasOwner` |
| `pre-f341e05` | shipped code: the window opened before holding presence; idle exit acted on an earlier sample | `WindowHasEngine` |
| `hold-without-atomic-idle`, `window-before-presence` | each half of f341e05 alone | `WindowHasEngine` |
| `stop-races-restore` | `restoreMu` removed (added with d77e8d4) | `StopIsFinal` |
| `finish-ungated` | `lockFinish` removed | `WorkHasLiveOwner` |
| `parked-not-checkpointed` | parked registries left out of the checkpoint | `WorkHasLiveOwner` |
| `idle-counts-only-managers` | idle load without parked workers, restoration and handoff | `WorkHasLiveOwner` |

The two historical cases are the pilot's acceptance: TLC finds both again in
about a second each (the full table takes about 15 seconds), and the counterexamples are the failures those commits
describe. Before d77e8d4: handoff, freeze and checkpoint, ACK, old engine
exits, replacement spawned, deadline, replacement killed — the checkpoint has
no engine. Before f341e05: the shell finds the engine and opens the window,
the engine samples idle and exits before the frontend attaches. The
f341e05 halves show that holding presence first and committing idle exit
atomically are each necessary. Seven `reach-*` witnesses are checked against
the current design and must be violated: a restored task in an opened window,
a parked checkpoint, a Stop before restoration, an opened window after the
deadline, an idle exit after the window closed, a relaunch after an idle
commit, a finalization the handoff waits for. Without them a passing
invariant could mean only that its scenario is unreachable.

What this does not show: an action is one locked step of the Go code, and
nothing checks that the code keeps that atomicity — the Go tests named in
`C-001` / `C-027` still do. The model has no clock: the deadline is an event
that can fire at any point, so `deadline-kills-child` alone is a violation
even though publishing before restoration made a slow boot much less likely.
It has one conversation, one shell and safety only (no liveness), and leaves
out storage failure (`ErrRestartUnpersistedTurn`), Stop while frozen, phones,
schedules and asks. Scheduling authorization has its own model below; this
does not extend the lifecycle model's scope. `tools/test_model_check.py` keeps the case table honest
(every switch and invariant exists in the module, every switch breaks an
invariant, every witness is checked) and, when Java and the jar are already
present, runs the current design and both historical cases; it never
downloads.

## Event stream protocol model (opt-in, `C-003`)

`models/stream/EventStream.tla` models one conversation and one live reader:
`Engine.record` storing and broadcasting rows, the non-blocking subscriber
channel, the SSE handler's dedupe, lag catch-up and `Last-Event-ID`
reconnect, an edit-and-resend rewind, and an engine restart that reseeds
the sequence counter from the database. `make model-check` runs its cases with
the lifecycle and scheduling cases; `python3 tools/model_check.py --list` names the model of
each.

Two safety invariants: once everything sent has arrived, the reader shows
exactly the stored rows (`ConvergedView`); the counter never falls below a seq
it already issued, since a seq is the reader's dedupe key and resume cursor
(`SeqIdentity`).

| case | source | breaks |
|---|---|---|
| `stream-current` | every switch off | no safety violation |
| `stream-v0.1.45-lost-marker` | shipped through v0.1.45: the rewind marker was broadcast with seq 0 after the record lock and never stored | `ConvergedView` |
| `stream-v0.1.45-seq-reuse` | the same shipped code across a restart | `SeqIdentity` |
| `stream-marker-unstored`, `stream-marker-unstored-reuse` | an unstored marker alone | `ConvergedView`, `SeqIdentity` |
| `stream-marker-after-unlock` | a stored marker broadcast after the lock | `ConvergedView` |
| `stream-marker-write-failure` | the cut commits before storage rejects its marker | `ConvergedView` |
| `stream-cut-after-mode-change` | a stale replacement removes messages despite a change in planning | `StaleEditPreservesHistory` |
| `rewrite-admission-stale-mode` | the edit commits under a different mode from the one used to prepare it | `ReplacementMatchesMode` |
| `stream-skipped-insert` | a zero-row insert publishes a sequence the database cannot replay | `ConvergedView` |
| `stream-broadcast-after-unlock` | `Engine.record` broadcasting after `recordMu` | `ConvergedView` |
| `stream-drop-when-slow` | a full subscriber dropping a stored row without the lag flag | `ConvergedView` |

This model was written before its fix. TLC reproduced the shipped rewind
faults in under a second, and the Go tests then confirmed each one against the
real engine (`internal/engine/rewind_marker_test.go`, red on the v0.1.45 code):
`Replay(since)` after a cut returned nothing, so a lagged or reconnecting
reader kept the removed rows; a reopened store numbered the next row 3 while a
reader's cursor was 4, so its `since` skipped the replacement turn; and the
marker reached a subscriber after rows recorded later. The fix stores the
marker in the same transaction as the truncation. `recordMu` keeps
publication ordered. The `stream-reach-*` witnesses cover catch-up across a
stored rewind, recording after restart and reconnecting after marker refusal.

What this does not show: one reader, one rewind, one restart and one
disconnect; the reader's own cut bookkeeping is a set, not the desktop's
`cutFrom` / `cutThrough` range. That range is covered by the history replay
property below, which found the one fault the model could not: a replayed
copy of an older stored marker cut again after a newer rewind moved the range.

## Conversation admission and replay models

`make model-check` includes these bounded protocols. The case table exercises
the design, an expected counterexample for each removed guard and successful
paths reached through storage refusal, restart or crossing delivery orders.

| Model | Failure cases covered | Runtime regression boundary |
|---|---|---|
| `RewriteAdmission` | Configuration or input-write refusal leaves a destructive edit without its replacement. A command submitted as an edit changes task settings. | Engine start and SQLite rollback, cold recovery replay, browser edit and retry with a refused marker insert. |
| `RewindProjection` | A cut misses rows owned by a removed turn before the user message, restores them from a late page, or removes unrelated interleaved history. A buffered transient frame or sparse turn rail restores a deleted turn. | SQLite marker ownership and turn range, PC and phone reducers, real SSE and sealed Pairlink watch during actual model output. |
| `RewindParkedOwnership` | A failed cut drops a parked registry, a committed cut keeps a removed owner, or a project move crosses replacement admission. | Engine edit admission, retained worker registry and project ownership. |
| `PhoneWatchReplay` | A ready snapshot overwrites newer status. Reconnecting from the tail or merging a truncated page preserves deleted rows. Moving transient fragments behind a rewind revives the removed turn. | Phone watch controller and projection, Relay resume after a rewind outside the live edge, mobile browser flow. |
| `FollowupDelivery`, `QueuedTurnAdmission` | An explicit queue request answers a successor question. A split dequeue loses the request or creates an empty recoverable turn. A delayed drain consumes the queue after a successor stops. Report admission can leave a visible rejected draft or separate the request marker from its input. | Registry model requests, Queue/Steer delivery, successor admission, concurrent report sends and refused SQLite writes. |
| `AskAnswerAdmission`, `AskBatchAdmission` | Duplicate answers overwrite a pending receipt, a reused call ID accepts a stale turn's answer, or a delayed acknowledgement clears a newer question. A parallel sibling takes the waiter slot. | HTTP and sealed Pairlink answer requests, parallel Registry tools, actual handoff and PC/phone question views. |
| `ContinuePauseAdmission` | A second decision after waiter pickup changes the decision held by the checkpoint. | HTTP Continue with the original continuation write delayed. |
| `PlanModeAdmission` | A stale tool surface starts after a plan mode change. Implementation clears planning eagerly, rolls an obsolete draft back over a newer one, or loses its acceptance marker on restart. | Concurrent HTTP changes and planned implementation with task panels observed at the real worker model boundary, refused marker writes, and engine restoration immediately after admission. |

The TLA+ state spaces abstract attachment bytes, SQL execution and UI rendering.
The Go race tests and browser flows exercise those boundaries separately.

## Scheduling authorization protocol model (opt-in, `F-150` / `C-009` / `C-012`)

`models/scheduling/ScheduleAuthorization.tla` fills the scheduling scope that
the lifecycle and event-stream models intentionally leave out. It separates
selection/authorization reads from mutation commits: human cancellation,
destination PATCH, and manager create, replace or report rearm. Original human
event order is independent of classification completion. Pending classification
refuses arming; ordinary Continue does not grant authority. Restart and
compaction retain durable authority, and human-created waits remain available
under a manager-wait denial.

Run `make model-check` for all four models, or
`python3 tools/model_check.py --fetch schedule-current` for the scheduling
design alone. `python3 tools/model_check.py --list` lists its cases; pass the
listed names to replay individual counterexamples. The runner preserves each
config, complete TLC output and counterexample under `--out`, outside the
repository. Its output parser uses the final state total, including grouped
numbers; progress samples are not final exploration counts.

There are seven safety properties in addition to `TypeOK`:

| invariant | required boundary |
|---|---|
| `EveryArmAuthorized` | every committed manager arm has permission at its commit |
| `CancellationIsDurable` | an acknowledged target cancellation has a human receipt |
| `CancellationIsAtomic` | cancellation cannot expose a row without its authority receipt |
| `TerminalDestinationStable` | a claimed, done or cancelled row cannot be moved by a stale PATCH |
| `CancellationKeepsSelectedTarget` | cancellation applies only to the selected destination |
| `ClaimedCancellationStopsReport` | cancelling a consumed one-shot prevents report rearm |
| `DuplicateDeleteKeepsLaterAllowance` | repeating the old DELETE preserves a later explicit allowance |

The case table has one current design, thirteen negative cases using twelve
fault switches, and thirteen reachability witnesses. Each negative checks its
named invariant independently with `TypeOK`; a different invariant or an
unexpected pass fails the runner. The mappings below name actual boundaries,
not proofs that TLC executes Go:

| negative case | counterexample / guard | real regression |
|---|---|---|
| `schedule-pre-cancel-authority` | original d0a6d83 deletion changes a row without withdrawing authority | `internal/engine/schedule_human_cancel_test.go`: `TestHumanCancelledWaitCannotReturnOnContinue` |
| `schedule-cancel-receipt-required` | acknowledging the first human cancellation without its receipt | `internal/store/schedule_cancel_human_test.go`: `TestHumanCancelStoresOneDurableDenial` |
| `schedule-claimed-cancel-ignored` | one-shot claim already stored done, so DELETE is ignored and report rearms it | `internal/server/schedule_cancel_authority_http_test.go`: `TestHumanCancellationRevokesClaimedAndManagerCancelledWaitsOverHTTP` (`claimed-one-shot-report` and `claimed-one-shot-new-id`) |
| `schedule-manager-cancel-masks-human` | manager cancelled first, so the first human DELETE is mistaken for a duplicate | same HTTP test (`manager-cancel-before-human`); store `TestTerminalHumanCancellationDoesNotTrustOtherCancellationActors` |
| `schedule-continue-grants` | ordinary Continue releases a denial | engine `TestHumanCancelledWaitCannotReturnOnContinue`; store `TestHumanCancellationSurvivesRestartAndOrdinaryContinue` |
| `schedule-late-allow` | late classification overrides a newer human cancellation | `internal/engine/thread_wake_policy_test.go`: `TestWakeClassificationCannotOutrunANewHumanInstruction`; store `TestHumanCancellationSurvivesRestartAndOrdinaryContinue` |
| `schedule-stale-policy-read` | create/replace/report commit trusts a pre-cancellation read | `internal/store/wake_policy_guard_test.go`: `TestHumanWakePolicyRejectsEveryToolMutationWithoutChangingWait`, `TestPendingHumanInputClosesTheClassificationAndArmingRace`; engine `TestHumanSteeringAtTheWriteBoundaryCannotBeBypassed` |
| `schedule-restart-forgets` | restart forgets the durable denial | `internal/engine/thread_wake_policy_test.go`: `TestHumanWakeAuthoritySurvivesRealCompactAndEngineRestart`; store `TestHumanCancellationSurvivesRestartAndOrdinaryContinue` |
| `schedule-compact-forgets` | a compressed summary replaces original authority | same real compaction/restart test; `internal/store/wake_policy_test.go`: `TestWakePolicyPersistsAcrossCompactionRestartAndHumanRelease` |
| `schedule-split-cancellation` | cancellation row and receipt are separate observable commits | `internal/store/schedule_cancel_human_test.go`: `TestHumanCancelRollsBackWithoutItsReceipt`; engine `TestFailedHumanCancellationDoesNotPublishOrCancelTheWait` |
| `schedule-cancel-moved-target` | a destination changed after selection | `internal/store/schedule_cancel_destination_test.go`: both changed-target directions; engine `TestHumanCancelRefusesAWaitRetargetedAfterSelection` |
| `schedule-retarget-after-terminal` | PATCH selected active, but commits after cancellation or a one-shot claim | `internal/engine/schedule_retarget_cancel_race_test.go`: `TestRetargetRefusesAWaitThatEndedAfterSelection`; `internal/store/schedule_retarget_terminal_test.go`: `TestRetargetChecksActualTerminalStateBeforeFreezingHistory` |
| `schedule-repeat-delete-revokes` | duplicate old DELETE creates a denial newer than explicit permission | `internal/store/schedule_cancel_human_test.go`: `TestRepeatedHumanDeletionKeepsLaterExplicitAllowance` |

The claimed-one-shot, manager-cancelled and terminal-retarget counterexamples
were reproduced red against the pre-fix implementation. The HTTP regression
holds a real keyless model request across DELETE, then attempts both
`report_schedule(next_in_s)` and `schedule_wake` through Registry/ADK. It checks
the precise human source in the tool result and later model input, with the
original turn/run result and unread state intact. The retarget regressions
force a terminal transition after the engine's selection and before the store
transaction, asserting no destination, status or historical run-kind mutation.

The `schedule-reach-*` witnesses must fail their `Never*` property: consumed
one-shot cancellation; manager-then-human cancellation; fresh manager creation
after later allowance; a repeated DELETE after allowance; denied arm refusal;
moved-target cancellation refusal; terminal-edit refusal; claimed/done-edit
refusal; storage refusal;
authority retained across restart and compaction; direct human creation while
manager waits are denied; replacement; and report rearm. These witnesses keep
the safety checks from passing because those paths are unreachable.

Scope and assumptions: one conversation, one existing schedule, one fresh ID,
and at most two manager arm attempts with one successful arm. There is one
explicit human allowance, one ordinary continuation, one cancellation and its
duplicate, one destination edit and at most one fire. Both one-shot and periodic
cadence are represented; `claimed` abstracts a one-shot row stored as done while its run
is still running. A report requires an actual fired, unfinished check. Human
input meaning is supplied explicitly: the model does not prove language
classification or quote interpretation. Event ordering and the local receipt's
validated identity are trusted inputs. Each modeled commit is one atomic
locked/transactional action; TLC does not establish Go locking or SQLite
atomicity. An explicit storage refusal leaves business state, authority and
acknowledgement unchanged; actual write/read failures and rollback remain the
store tests' responsibility. Restart/compact model authority retention only,
not the complete handoff or stream protocol. This finite safety exploration
does not prove arbitrary conversations/IDs, unbounded histories, scheduling
liveness, timing, or whole-application correctness.

## Repeated human consent timeline model (opt-in, `C-009` / `C-012`)

`models/scheduling/WakeConsentTimeline.tla` checks a separate, broader human
timeline without multiplying the schedule-lifecycle state space. Two schedule
IDs share one fixed destination. At most five original human events can arrive
in any order: two explicit allowances, each ID's first cancellation, and one
ordinary continuation. The three prose inputs may complete classification in
any order. One exact-ID duplicate DELETE and one manager-arm observation,
including storage refusal, may interleave with them.
Run `python3 tools/model_check.py --fetch consent-current` for this model's
current design; `make model-check` includes all its registered cases.

Its independent human-intent oracle does not read the implementation's cached
decisions. Four safety properties augment `TypeOK`.
`EveryArmAuthorized` requires permission and no pending prose input
at the arm. `SettledPolicyMatchesLatestIntent` compares both the permission and
the original source identity whenever classification is settled: an
implementation that always denies also fails. `ExactIDReceiptUniqueness`
requires at most one typed cancellation receipt for each ID.
`LaterAllowanceSurvivesDuplicate` separately requires
that a duplicate old DELETE preserve a later settled allowance.

The fault controls distinguish original human order from classifier completion
order, per-ID receipts from conversation-wide deduplication, an idempotent old
DELETE from a new denial, and pending classification from permission. Seeded
controls are guard tests, not evidence of an additional production bug. The
historical `HumanCancelDoesNotWithdraw` control independently re-finds the
original d0a6d83 cancellation without human-authority withdrawal, violating
`EveryArmAuthorized`. The timeline suite has one current design, eight negative
cases across five switches, and ten reachability witnesses. Its
`Never*` witnesses require a complete five-event timeline, out-of-order
classification, a late older allowance that preserves a newer cancellation,
two reauthorization rounds, a second ID revoking an intervening allowance,
a duplicate preserving later allowance, pending refusal, storage refusal,
ordinary Continue preserving denial, and the second allowance remaining
effective after an older result completes last.

| fault switch | source / required implementation evidence |
|---|---|
| `HumanCancelDoesNotWithdraw` | historical cancellation-authority gap; `internal/engine/schedule_human_cancel_test.go`: `TestHumanCancelledWaitCannotReturnOnContinue` |
| `ClassificationCompletionOverridesSequence` | seeded guard: decisions stay keyed by original human-event seq, not completion order |
| `CancelDeduplicatesByThread` | seeded guard: the first cancellation of a second ID cannot inherit the first ID's receipt |
| `DuplicateDeleteAppendsDeny` | seeded guard: an old DELETE stays the original action after later allowance |
| `PendingInputDoesNotBlock` | seeded guard: unresolved prose blocks manager arming |

`internal/store/wake_policy_timeline_test.go`'s
`TestWakeConsentTimelineKeepsOriginalOrderAndSeparateCancellationIDs` bridges
the multi-event protocol to actual storage transactions. It classifies the
newer allowance before the older one, refuses creation while the older input
is pending, replays the first ID's DELETE, then permits a real new wait once
settled. Cancelling the second ID withdraws that authority; ordinary Continue
does not release it. Actual create, replace and rearm all refuse while the
previously active wait remains unchanged. Storage refusal is paired with
`TestHumanCancelRollsBackWithoutItsReceipt` and
`TestWakePolicyStorageFailuresAreNeverConsent` in the store tests, rather than
inferred from the abstract no-mutation branch.

The schedule model above covers row mutations and stale reads; this timeline
model has no rows, cadence, retargeting or running-check lifecycle. It does not
prove multiple successful manager arms: there is one arm observation of the
policy after any modeled prefix. Correct classification labels, original
event identity and atomic storage actions remain assumptions. Quote/digest
validation, source revision, Go locks, SQLite rollback and liveness still need
their real implementation tests.

## Same-turn wake classification model (`C-009` / `C-012`)

`models/scheduling/WakePolicyBackfill.tla` models one turn with 20 uncached
neutral inputs, a 16-input call budget and one optional prohibition that may
arrive between verification and the schedule write. `StartCall` and
`Classify` represent `verifyThreadWakePolicy` resuming from the durable
classification prefix. `FinishCheck` returns a pending count or checks the
settled policy. `Commit` represents the transactional `checkThreadWakePolicy`
recheck before a write.

With a live caller, continued retries and responsive classification, TLC
checks that the request eventually settles. The safety checks require that
every batch with pending inputs advances classification, the refused calls
report the exact pending count, and a wait is written only when the effective
inputs are fully classified and no denial applies. `PerTurnBudget` reproduces
the observed second pending receipt with no progress. `SkipWritePolicyRecheck`
admits a write after a new human instruction and fails authorization. Four
witnesses reach a batch refusal, a same-turn arm, a write-time pending refusal
and a settled denial.

Run `python3 tools/model_check.py --fetch wake-backfill-current wake-backfill-pre-fix wake-backfill-stale-write wake-backfill-reach-pending wake-backfill-reach-arm wake-backfill-reach-late-input wake-backfill-reach-denial`.
`TestScheduleWakeFinishesHumanBackfillAcrossCallsInTheSameTurn` and
`TestHumanSteeringAtTheWriteBoundaryCannotBeBypassed` exercise those boundaries
in the real Registry, classifier adapter and store. The finite model assumes
correct classifier labels, atomic cache and write transitions, and a live
caller that continues retrying. It excludes wall-clock limits, provider
failures and SQLite locking. Cancellation and classifier failures have Go
regressions.

## Fuzz and property tests

Example tests pin the inputs someone thought of. Where the input space is
large — a path a client sends, a cron expression in any time zone — these
tests state the property and let the tool search for a counterexample. Go
targets use native fuzzing: the seed corpus and every committed failing input
under `testdata/fuzz/<target>/` run in plain `go test`, so a finding stays a
regression test. A longer search is opt-in and not part of `make check`:

```bash
go test ./internal/engine -run '^$' -fuzz '^FuzzResolveWorkspacePathStaysInside$' -fuzztime 60s
```

| target (`internal/engine`) | property | found |
|---|---|---|
| `FuzzWorkspaceRelNameKeepsTheNamedFile` | a client path is refused exactly when it is blank, has a `..` segment or names the root; an accepted path keeps its identity (`path.Clean("/"+p)`), surrounding whitespace included | Delete of `notes.md ` removed `notes.md`, Download served it, and an attached name attached the trimmed sibling (`C-004`) |
| `FuzzResolveWorkspacePathStaysInside` | in a workspace holding links to outside, links inside and `..` chains, every accepted path resolves beneath the root, and download/delete never reach the outside file | HTTP download and delete followed an agent-made symlink out of the workspace (`C-004`) |
| `FuzzCronNextAfterIsTheFirstMatchingMinute` | in UTC, New York, London, Lord Howe (a 30-minute shift) and Shanghai, the next cron fire is the first absolute minute whose wall clock matches, by brute-force scan over eight days | a daily wait at the first hour after a spring-forward gap skipped the daylight-saving start day (`C-009`); `TestDailyCronFiresOnTheDaylightSavingStartDay` keeps the example |

Each finding was reproduced failing before its fix, and each target was run
again with its fix reverted to confirm it fails (a mutation check, so a green
target is evidence rather than a property too weak to notice).
`internal/server/workspace_identity_test.go` keeps the HTTP-level examples.
After the fixes the two path targets ran 60 seconds each (about 1.05 million
executions) and the cron target 120 seconds (about 2.58 million) without a
failure.

### Composer and engine command parse (`C-009`)

The desktop acts on its own slash parse (`frontend/src/lib/slash-core.ts`)
while the phone and HTTP send raw text that the engine reads with
`internal/slash`. `internal/slash/testdata/submit-commands.json` holds the
cases both sides must agree on: `TestSubmittedCommandsMatchTheComposer` reads
them through the engine's order (leading `/plan`, then `/goal`) and
`slash.test.ts` through `parseSlashSubmit`. A differential run searches for new
disagreements with seeded random texts built from structural tokens (slash
variants, whitespace the two languages classify differently, quotes, code
fences, escapes, paths, astral letters and non-decimal numbers):

```bash
cd frontend && SLASH_DIFF_OUT=/tmp/slash-diff.jsonl SLASH_DIFF_SEED=1 npx vitest run src/lib/slash-differential.test.ts
cd .. && SLASH_DIFF_IN=/tmp/slash-diff.jsonl go test -count=1 ./internal/slash -run TestComposerParsesMatchTheEngine
```

Both steps skip unless their variable is set (`SLASH_DIFF_RUNS` defaults to
300,000). A leading `/compact` is skipped because the desktop handles it
locally and never sends it. The first runs found about 7,000 disagreements in
300,000 texts. The desktop took a command token after other text as the
command, keeping only the words after it: `/plan` and `/goal` replaced the
message, and `/compact` cleared the draft and compacted the conversation.
The engine reads those lines as prose. Go and JavaScript also disagreed on
U+FEFF and U+0085 as whitespace, on the character before an apostrophe after
an escape, on non-decimal numbers and on astral letters. Each class is now in
the shared cases, and each fix was checked by reverting it. After the fixes
six seeds (1.8 million texts) agree.

### History replay property (`C-003`)

`frontend/src/store/history-replay-property.test.ts` is a conformance check
between the desktop history code and the server's stored log. A seeded
generator scripts plausible turns: manager talk, tool calls with results,
workers that spawn, think in cumulative checkpoints under one `message_id`,
finish, are swept by cleanup or are resumed under the same id, and optionally
another client's rewind from a user message. A fake api answers `threadLog`
with a random-size contiguous tail and `agentLog` with that worker's rows, both
read from whatever the scripted server holds at that moment. A random schedule
then interleaves storing rows, SSE delivery (each stored row preceded by its
live-only `delta` / `reasoning_delta` / `tool_call_delta` / `tool_delta`
broadcasts, plus stored `rewound` markers), dropped frames with catch-up,
duplicate SSE frames, `loadOlderHistory`
and `loadAgentHistory`, all through the real `applyTail`, `queueEvent` and
history functions. The final screen must equal a fresh open of the server's
final log, `reduceEvents(emptyTranscript(), rows)`.

The comparison is a projection of what the user sees: whether the
conversation is running, worker order and status, each block's kind, text,
seq, turn, streaming flag and tool arguments/result/state, and each turn's
status, workers and completion seq. Internal bookkeeping such as cursors is
excluded, so a refactor of it does not fail the property. The generator only
produces reachable orders: worker logs are fetched for workers already
visible, and duplicate SSE frames come only from rows already delivered or in
the tail, never from older rows the reader has not loaded.

```bash
cd frontend
HISTORY_PROPERTY_RUNS=30000 HISTORY_PROPERTY_SEED=7 npx vitest run src/store/history-replay-property.test.ts
```

`npm test` runs 300 seeds per case (`HISTORY_PROPERTY_RUNS`, starting at
`HISTORY_PROPERTY_SEED`, default 1); a failure prints its seed. It found six
divergences, each now fixed and kept as an example test in
`transcript-late-broadcast.test.ts` or `thread-history.test.ts`:

- a live answer or thinking snapshot arriving after its worker log already
  delivered the stored checkpoint revived a finished worker;
- a live tool snapshot after the stored result reopened the completed call;
- a tool row first seen as a live snapshot kept seq 0 after its stored row
  arrived, so editing a later message removed it;
- a rewind at or below the oldest loaded row left nothing loaded, and the
  empty page read as the start of the log, so earlier rows never loaded;
- a worker log holding rows stored after another client's truncation
  stretched the rewind over the replacement turn;
- a worker resumed inside the loaded page was folded as roster-only and left
  out of its turn.

After the fixes each case passed 30,000 seeds. The property also exposed a
gap the client could not close while `rewound` was an unstored seq-0
broadcast: a reader that lagged or reconnected never saw the cut. The event
stream model above reproduced it, and the marker is now a stored row. The
property stores each rewind as a marker row with its own seq, and its
schedule also drops SSE frames and then catches up from the reader's highest
seq, as `streamEvents` does. With seq-0 markers that schedule fails within the
first 13 seeds. With stored markers it found one more fault, now fixed and kept
in `app-stream-history.test.ts`: a repeated older marker cut again once a
newer rewind had moved the remembered range.

The phone uses the same marker live, in `ready` snapshots and in older pages
(`mobile/src/lib/session-rewind.test.ts`). One phone gap remains: it never
sends a cursor, and `watch` returns a last-turn window. That window starts at
the latest turn, after the marker. If another device rewinds while the phone
is disconnected, the phone keeps the removed rows already loaded until the
conversation is reopened. Closing that needs a resume cursor on `watch` with a
bounded replay, which is a protocol change.

### Engine event log audit (`C-003`, `C-008`)

Every engine test is one real interleaving of turns, workers, rewinds,
restarts and deletions. `internal/engine/event_audit_test.go` checks the log
each one leaves behind against the rules the stream model states, from the
cleanup `newTestEngineAt` registers (after `Shutdown`, before the store
closes):

- each `(thread_id, seq)` names one row, and every seq is positive;
- a stored `rewound` marker's cut is below its own seq, and no row remains
  between the cut and the marker;
- no event, message or model-call row names an engine-generated turn (`tn_`
  and 16 hex digits) that its conversation does not have;
- a deleted conversation owns no `events`, `messages`, `turns`, `llm_calls`,
  `attachments` or `followups` rows.

Its first run found that deleting a running conversation left its late rows on
disk: the worker's reasoning and `finished` receipt with seq restarting at 1,
the turn's answer and transcript in `messages`, its `llm_calls` row and the
post-turn review's `memory_review`. The store now refuses those writes with
per-table insert triggers (`internal/store/live_thread_test.go`, which also
keeps conversation-less model calls, reopen, raw inserts and a `threads`
rebuild migration working). A first version checked existence in an explicit
transaction around each insert; the full suite showed it held the store's
only connection across a slow insert, so a Stop write blocked an unrelated
model-call record (`TestActualStopPreventsAnswerPublicationAfterItsDurableIntent`),
and that design was dropped. Extending the turn rule to model calls found a
second late writer: after an edit-and-resend, the post-turn memory review's
model call finished after the rewind and stored its `llm_calls` row under the
removed turn, about one run in eight of `TestRewindReusesTheOriginalImages`.
`TestAModelCallFinishingAfterARewindLeavesNoRow` reproduces it every time.
Checking `droppedTurns` under `recordMu` in the model-call recorder fixed it
but failed the same Stop admission test (a slow event write then stalled
model-call recording), so `llm_calls_require_turn` refuses the row instead.
A test that removes or rewrites rows behind the
engine to inject a fault calls `exemptFromEventAudit`; fixtures that write
under an invented readable turn id are outside the turn rule by its id
pattern, not by exemption. Store fixtures name their conversations with
`withThreads`; a test that rebuilds a legacy schema calls `legacySchema`.

## Managed execution (`F-130`, `C-009`)

`internal/engine/exec_session_http_test.go` exercises the real manager and
loopback model HTTP requests. The original `exec` starts a real shell,
yields while it is still running, and allows the manager to make independent
progress. The engine waits for the terminal receipt before accepting a final
answer. A workspace marker proves one launch, and the model request ledger
checks that a quiet wait causes no repeated model requests. A command that
exits during independent work must supply its original terminal receipt in
the next request. A later command that finishes first wakes the waiting
manager while the earlier command remains owned. Stop and tool
interruption exercise process cleanup.
`internal/engine/exec_observation_http_test.go` verifies that the model can
observe the same session ID over the actual HTTP path. It checks the
default-off tool list, output and terminal receipts, and a running process
that survives observation expiry. `internal/engine/model_request_closeout_http_test.go`
checks that a loopback provider's low request budget reaches the opted-in
manager and that correction, verification and destination readback run
through the normal tools. The HTTP observation fixture also verifies
output references on the model wire and full durable receipts.
`internal/tools/managed_exec_observe_test.go`
exercises output renewing a wait, bounded latest output after truncation,
command deadlines, and readback after the original result is collected.
`internal/engine/exec_poll_http_test.go` sends a wait-shaped shell call over
the same HTTP boundary. The next request waits for the first original exit,
keeps its call ID and exit status, and receives the probe output once.
`internal/engine/exec_retry_http_test.go` verifies that identical failures
stop launching shells, the model gets the original error, a corrected
working directory can run, and a persistent retry cannot spend another
model request.
`internal/tools/exec_session_process_test.go` exercises native process-group
ownership, sustained kernel stops, and cleanup on exit or cancellation. `internal/tools/managed_exec_test.go` verifies
that an omitted command timeout inherits the owner's lifetime, accepts an
explicit long timeout, and respects an earlier owner deadline.

## Agent task evals (opt-in, real model)

The [Super-agent decision trial](../evals/superagent/README.md) compares the
existing monitoring instructions with an additional low-interruption triage
reminder. Its observations are constructed from the requirements of two
previously executed monitoring tasks; they are not recordings of successful
operations. It uses the same engine and frozen evidence in both arms, hidden
decision checks, owned private processes and a frozen execution plan. Decision
quality does not establish actual scheduler notification behavior. Product
adoption requires measured improvement and the corresponding runtime checks.

The [worker-result context-reference experiment](../evals/superagent/CONTEXT_REFERENCES.md)
uses actual Registry/ADK/provider calls over fixed historical worker receipts.
Its baseline forwards native full wait results; the candidate references only
exact duplicate successful bodies whose first full copy remains in the same
outgoing request. Both arms use the same minimal experimental catalog. Private
source mapping, hidden semantic checks, complete model usage and task-level
pairing remain separate from production engine/notification acceptance.
`go test -race ./tools/workercontext_eval` and the `test_worker_context*.py`
tests are offline integrity checks; opt-in execution calls a real model.

The layers above prove the code is correct; they cannot say whether a prompt,
delegation or harness change makes a real model finish tasks better, faster or
cheaper. `make eval` answers that, and only that. It calls a real model, so it
is never part of `make test`, `make check`, CI or the before-finishing checks.
Its results are measurements. `--gate` below is a person's check before adopting
an orchestration change; it is not a CI pass/fail gate.

```bash
make eval EVAL_PROVIDER=default                 # every task, 2 runs each
make eval EVAL_PROVIDER=default EVAL_RUNS=3 EVAL_TASKS=direct-lookup,noisy-log
make eval EVAL_PROVIDER=default EVAL_MODEL=<another model on that provider>
python3 tools/agent_eval.py --mock --runs 1     # harness smoke test, no model
python3 tools/agent_eval_compare.py --arm a=<out dir> --arm b=<out dir> --out compare.md
python3 tools/agent_eval_compare.py --gate --arm baseline=<out dir> --arm candidate=<out dir>
python3 tools/agent_eval_prereview.py <out dir> ...  # what a worker's report changed
python3 tools/trace_to_eval.py --trace <run>/traces.json --id <new id>   # replay task
python3 tools/agent_eval.py --provider default --task-root output/replays --tasks <new id>
```

- **Tasks** live in `evals/tasks/<id>/`: `prompt.md` (the human message),
  `task.json` (checks, `expect_delegation`, timeouts, optional seeded skills
  and wait permission), a static `fixture/` and/or a seeded `generate.py`
  that writes large inputs into the workspace. Fixtures are synthetic; task
  wording never enters a product prompt, default or test expectation.
  Some tasks exist as a pair so a delegation change can be read against
  scale: `multi-dir-survey` (four small services, everything fits one
  context) and `multi-dir-survey-large` (twelve services of about fifty
  kilobytes, the same question). `multi-module-bugfix` is the parallelism
  case: six unrelated packages, each its own read-fix-verify loop with
  nothing shared.
  `spec-modules`, `spec-modules-selfreview` and `spec-modules-review` are the
  review triple: the same three modules to write from a README of numbered
  rules, graded by rule tests the agent never sees (only plain-case tests are
  in the workspace). The arms differ only in one closing sentence: nothing,
  re-check your own work against the rules, or have an independent worker
  that gets only the README and the code review it. Reading them together
  says whether a fresh context finds what the author's own second pass does
  not, which is the evidence for or against requiring independent review.
  `spec-edges`, `spec-edges-selfreview` and `spec-edges-review` are the
  second triple, with the same closing sentences: three modules (amounts,
  slugs, CSV header names) whose README rules go against the usual library
  call or habit, such as half-away rounding where `round(float)` rounds to
  even, separators only from five digits, letters NFKD does not decompose,
  a prefix that counts toward a length limit and collision precedence. Each
  rule is stated in the README; the triple exists so that an unreviewed run
  has something to miss. `spec-conventions` / `-selfreview` / `-review` add a
  repository-wide `CONVENTIONS.md` (exported names, docstrings, keyword-only
  options, exception messages, suppressed exception context) that each README
  points to in one line, and run spec-edges' rule tests plus convention
  tests. `spec-dense` is one module, a duration parser and formatter, with
  thirteen interacting rules (unit order, a zero exception, a fraction only on
  the last component and only on whole seconds, a whole-text sign, an ISO 8601
  form that inherits the number rules, ASCII-only digits and a magnitude
  limit).
- **Two models.** `--model` (`EVAL_MODEL`) runs another model of the same
  provider: endpoint, key and the provider's per-model context window are
  kept, only the model changes. The engine's default output cap (16384
  tokens per request) applies unless `--max-completion-tokens N` sets one;
  the source config's `swarm` section is not copied, and the report states
  the cap. `tools/agent_eval_compare.py` reads several
  evidence directories as arms (`--arm LABEL=DIR`, the first is the
  reference; repeat a label to add another directory, and only the harness's
  own `report.json` files count, not task outputs in workspace copies) and writes a
  Markdown table of passes, median tokens and seconds, manager calls,
  spawns, system-prompt size and first-call cache share per arm, the
  per-task cells, the tasks whose pass rate differs from the reference and
  every failed check. Harness errors are listed but not graded as model
  failures. A task row shows median tokens and seconds only when every arm
  graded that task. Incomplete usage is `incomparable`, not zero, and a lower
  time or token count never offsets a pass-rate drop. `--gate` exits 2 when a
  later arm lowers the pass rate of a task the reference graded, omits that
  task, or records a harness error on it. A higher pass rate stays in the
  difference list and is not a significance claim. For a spec task, a failed
  hidden rule is `self_attested` when that run's
  `runs/<task>/run-N/traces.json` shows a successful execution of one of the
  task's visible `test_basic.py` files, and `unknown` when the Trace is
  missing or unreadable. A Trace that does not show that success is neither.
  The first regression reference is the three spec review triples plus
  `spec-dense`, two runs each, with the same default output cap on both
  binaries. The full task directory uses the same `make eval` command without
  `EVAL_TASKS`. Neither run is part of `make check`.
- **Replayed human input.** A task's optional `replay` list holds the human
  messages that follow the prompt: `{"kind": "steer" | "answer" | "turn",
  "text": "…", "after_s": seconds}`. A steer is sent once the turn has run
  `after_s` seconds since the prompt; an answer is sent only when the run
  asks (`ask_user`), and only then is a question not an interruption; a
  pending turn, or a steer whose turn already ended, is sent when the
  conversation settles. Unsent entries are reported as `replay_unused`, not
  forced in. `csv-aggregate-steer` is `csv-aggregate` with one steer asking
  for an extra field. `tools/trace_to_eval.py` turns a run's Trace timelines
  (`traces.json` from an eval run, or `GET /api/trace/:turn` responses) into
  such a task: the first manager message becomes `prompt.md`, later human
  messages, steers and the human's `ask_user` answers become `replay`
  entries timed from the first message, runtime-started turns and worker
  questions are skipped. It writes structural checks only (no error event,
  a nonempty answer), the recorded call/token/spawn counts in
  `recorded.json` and, with `--workspace`, a copy of the starting files.
  `--redact REGEX` replaces matches in every written text. The default
  output is `output/replays/` (ignored by git). Convert eval runs or
  synthetic traces; a real conversation is exported only after its owner
  has redacted it, and the tool never reads a data directory itself.
- **Isolation**: every run gets a new temporary data directory and its own
  `zwai engine` child (`bin/zwai-eval`, built by the target). The harness reads
  one provider from `~/.zwai-swarm/config.yaml` (or `--config`) without writing
  it, scrubs inherited `ZWAI_*` / `OPENAI_*` variables, writes a one-provider
  `config.yaml` (mode `0600`) into the temporary directory, holds a presence
  connection, stops only its own child and deletes that directory, key
  included, also when the harness is stopped with SIGTERM or SIGHUP. The
  user's engine and data directory are not touched.
- **Grading** is deterministic: files, JSON values, unchanged test files,
  commands run in the workspace (a checker kept beside the task is named with
  the `{task_dir}` placeholder in `argv`, so hidden tests never enter the
  workspace), answer patterns, chart values, tool and event counts. A conversation that asks a question (`ask_user`), hits the tool-round
  cap or times out is interrupted and recorded as that outcome. A task with
  `allow_wait` follows one parked `schedule_wake` until it fires.
- **Metrics** come from `GET /api/trace/:turn` for every turn: duration, calls
  and tokens split into manager, workers and each host-side caller
  (`title-namer`, `memory-reviewer`, `schedule-answer-policy`,
  `thread-wake-policy`, `session-memory`, `compact-summarizer`,
  `composer-prediction`), cached
  prompt tokens per caller, the first manager request's `input_chars` (system
  prompt size), spawns, `fork_context`, the manager's own tool calls made
  while a spawned worker had not yet finished, tool counts, `skill_view`,
  `model_retry` reasons and errors. The harness waits
  up to `--review-wait` seconds (default 240) for the post-turn memory review so
  its cost is attributed; a review the engine reports as still running at
  shutdown is counted as cut off, and its tokens are only a lower bound.
- **Reading the report.** *Delegated vs solo* splits each task's runs by
  whether the manager spawned workers and gives medians for time and tokens
  on each side. The model chooses, so the groups are not randomized and a
  side with one or two runs is an anecdote; its `own calls` column is the
  duplicate-investigation signal (manager tool calls while a worker was
  still running). *Tokens by caller* adds cached tokens and the hit rate, so
  a cheap-looking run with a cold prefix is not mistaken for a cheap one. The
  line under it gives the cached share of each run's first manager call: that
  call has no earlier call of its own to reuse, so it shows what the prompt
  layout shares with other conversations.
- **Evidence** goes to `output/agent-eval/<timestamp>/` (ignored by git):
  `report.md`, `report.json` and, per run, `result.json`, `answer.md`,
  `traces.json`, `engine.log` and a workspace copy. Every file is redacted for
  the provider key before it is written. A harness failure keeps the first
  error; nothing is retried to turn a run green.
- **What a review changed.** Grading the final workspace cannot show what a
  worker's review fixed. `tools/agent_eval_prereview.py` replays the files a
  run's trace wrote (`write`, and `edit` in its search/replace or patch form)
  up to the manager's first `wait_agents` after a spawn, grades them with the
  task's `command` checks in a temporary copy, and prints them beside the
  final grade, with the roles spawned. Files changed through `exec` are
  invisible to the replay, so a run whose replay does not reproduce a file
  still in its workspace is marked and its first-report column is not
  evidence.

Compare architectures by task, not only by the total: look at which runs
flipped, and run each task more than once. `tools/test_agent_eval.py` (part of
`make docs-check`) covers the harness offline: provider extraction, key
redaction through the actual run path, every check type, the poll loop's
question/cap/wait/timeout handling, each generated task's answer key
recomputed from its data, the large survey's filler never stating a port or
a current team, and every `multi-module-bugfix` defect being fixable (the
working sources pass) and caught by its own tests. The review triple is
checked the same way: the reference solutions pass every hidden rule, a
plain-case solution that satisfies the visible tests fails at least four rules
per module, a missing module reports an import failure instead of crashing,
and the three prompts differ only in the review request.
`tools/test_spec_edges.py` does the same for spec-edges, spec-conventions and
spec-dense: a habit-driven solution that passes the visible tests misses at
least three rules per module (six for the duration module), a solution that
meets every README rule still misses at least three conventions per module,
and the spec-conventions arms reuse spec-edges' prompts.
`tools/test_agent_eval_prereview.py` covers the replay (patch hunks, the
first-report boundary, a failed edit, a worker's own wait) and the
marking of a run changed through `exec`. `tools/test_trace_to_eval.py` converts synthetic
traces only; `tools/test_agent_eval_compare.py` covers arm merging, flips,
harness-error exclusion, a pass-rate drop that preserves the total, missing
usage, hidden-rule `self_attested` / `unknown` classification, and the
unchanged exit when `--gate` is absent; `tools/test_agent_eval_limits.py` covers the
output-cap flag and that a SIGTERM unwinds through a run's cleanup.

### Cost measurements and what they decided

Read from 225 runs of the 13 tasks on one provider (`glm-5.3-flash`); the model
chose whether to delegate, so these are descriptions, not controlled
comparisons. Each line says what was measured and what it decided.

- **Fixed prefix.** The manager's first request is about 7.1K prompt tokens:
  a 12.0K-character system prompt (Delegating 4.8K, Waiting 2.4K, Answering
  2.4K, Working files 1.3K) and 23 tool schemas totalling 16.0K characters, no
  tool larger than 1.5K. Across runs the prefix is 63% of manager prompt tokens
  (98% on one-shot tasks) and 66% of manager prompt tokens were cached. Decision:
  put everything conversation-specific after the generic text, so the first
  call of a new conversation shares the prefix (first-call cache 65% to 83%).
  Moving Waiting/Answering into skills: see the two-model prompt audit
  below; their "Do not" rules change behaviour on both models, so they stay
  always loaded.
- **Tool deferral.** Eight tools were never called by the manager in the 150
  runs that recorded tool counts (`resume_agent`, `close_agent`, `ask_user`,
  `schedule_task`, `send_task_message`, `read_task_messages`, `web_fetch`,
  `web_search`), 5.3K of the 16.0K schema characters. The tasks never create the
  situations those tools serve, so absence of calls is not evidence they are
  unneeded, and the schemas are cached after the first call. Not done: this ADK
  has no tool-search step, so a deferred tool would be one the model cannot ask
  for. Revisit when the toolset grows well past 30.
- **Memory review.** 215 post-turn reviews changed something 9 times (4%). The
  206 that changed nothing cost a median 3.4K tokens and 67% of all reviewer
  tokens; the 9 that changed something cost a median 25.8K, and eight of them
  saved a skill. Five of the nine came from scheduled-check turns. Not done: a
  gate on turn structure (no tool calls, scheduled turn) would also drop those
  procedures and the notes the review exists for, and the eval cannot measure
  what a saved note is later worth. The reviewer's cache hit is 3.8% although its own
  requests are byte-stable from one call to the next, so the miss is not the
  prompt layout.
- **Polling.** A 90-second background job (`deferred-check`) took a median 17
  manager calls and 143K manager tokens; 66% was scheduled turns of about three
  calls and 25K tokens each, and five `exec` probes. The interval (a third of
  the remaining estimate, with the configured floor) trades latency for that
  cost and is policy, not a defect. Not done: a blocking wait tool, which the
  Waiting section forbids.

### Prompt audit on two models

Sections of the manager prompt were removed one arm at a time and the 13
cost tasks (all except the review triples) run twice per arm on
`dsv41-flash-1017` and `glm-5.3-flash`, from the same commit. Pass/fail
totals were not enough: two of the three findings below only show in the
traces.

| arm (prompt chars) | dsv41 passed · total tokens | glm passed · total tokens |
|---|---|---|
| base (11.1K) | 26/26 · 4169K | 25/26 · 3644K |
| delegation call details and cap paragraph removed, Waiting gate removed (8.5K) | 26/26 · 3687K | 25/26 · 3727K |
| Delegating, cap and Waiting sections removed (3.9K) | 26/26 · 2791K | 25/26 · 2094K |

Each glm arm's one failure is a different task with an unrelated cause
(an output-budget error at the 16384 default, `code=E205` keys, a missed
checkbox format).

- **Delegation call details were duplicated.** The bullet list of what
  `spawn_agent` / `resume_agent` / `send_message` / `wait_agents` /
  `close_agent` do, and the concurrency-cap paragraph, repeat the tools' own
  descriptions, which already carry the live cap. Without them both models
  spawned the same way (first batches of four to six workers, no cap
  refusals, the same wait loop). Decision: removed from the prompt; the one
  sentence no description had (continue a particular id among leftover
  workers sharing a role) moved into `resume_agent`'s description.
- **The Waiting gate is load-bearing.** "Call schedule_wake and end the turn
  … do not block a tool to wait" looks like a rule for a weaker model, and
  `deferred-check` still passed without it. But without it glm blocked in
  `exec` with `sleep 30` / `sleep 10` in both runs (one never armed a wake),
  and with the whole Waiting section gone dsv41 slept 40–60 s too; with it
  neither model slept longer than 5 s. Decision: kept, and not moved into
  a skill, since the model would have to know it needs the rule to load it.
- **The Delegating section is what makes the manager delegate.** Without it
  neither model spawned a worker on any task, and every task still passed,
  with 33% (dsv41) and 43% (glm) fewer tokens and no slower. These tasks fit
  one context and have no step that needs a fresh one, so they cannot show
  what delegation is for; the policy is a product decision, not a redundant
  rule. Decision: kept.
- **Answering guardrails.** Removing "do not narrate", "do not duplicate the
  plotted values", "do not invent numbers / chart a single value" kept
  `chart-compare`, `direct-lookup`, `two-deliverables` and
  `multi-dir-survey` at 12/12 on each model (three runs per arm) and made
  answers about 25% longer (median 752 to 975 characters on dsv41, 617 to
  747 on glm). Decision: kept. Both models already restate the plotted
  values outside the chart in most runs with the rule present, so that one
  sentence has little effect on either.

The prompt as landed (call details removed, Waiting gate kept) was run again
on `deferred-check`, `multi-dir-survey-large`, `multi-module-bugfix` and
`multi-module-bugfix-slow`, twice per model: 8/8 on each. On
`deferred-check` every run armed a wake and the executed sleeps stayed at
1–2 s, except one dsv41 scheduled check that slept 20 s then 15 s to cover
the job's last ~14 s.

The `--max-completion-tokens` flag exists because of this audit: the harness
writes only the provider into its config, so runs used the engine default
of 16384 output tokens, and glm spent it reasoning before writing a file on
the review fixtures. Reports now state the cap they ran under.

### Independent review: measured on two models, left to the manager

The first review triple, four runs per arm on `glm-5.3-flash` (12 runs, binary built
from the commit before the prompt-layout change; a first attempt whose prompt
asked for all three modules at once was discarded, its runs mostly ending in
the output-budget error below). The prompts now ask for one directory at a time.

| arm | turns that finished | passed every hidden rule | output-budget `turn_error` | median tokens of passed runs |
|---|---|---|---|---|
| no review | 4 of 4 | 4 | 0 | 419K |
| re-check against the rules | 2 of 4 | 2 | 2 | 702K (two runs: 421K, 983K) |
| independent worker review | 1 of 4 | 1 | 3 | 981K (one run) |

- **No review run had a mistake to catch.** Every turn that finished passed all
  of the hidden rule tests, including the arm that had no review at all. The
  one run where the independent reviewer finished reported nothing to fix.
  So this fixture and model measure the cost of review, not its benefit:
  roughly 2.3 times the tokens of the median unreviewed run, for no change in
  the result. It cannot show that review never helps; it shows it did not
  here.
- **The failures are not rule misses.** All five failed runs ended with
  `the model used its whole output budget before it produced an answer`: one
  generation exhausted the 16384-token output cap before any module file
  existed (the rule checks fail with `ModuleNotFoundError`, not a wrong
  behaviour). They are split 0, 2 and 3 across arms that share the same
  opening, so with four runs each the split is not evidence about review.
- **The reviewer's own run hit the same cap** once and was resumed one
  directory at a time by the manager.
- The traces never opened the hidden tests (no read of the task directory or
  of `test_*.py` names outside the workspace); the words "hidden test" in the
  transcripts are the model guessing what would be checked.

#### Three more fixtures on both models

`spec-edges` (all three arms), the unrequested-review arm of
`spec-conventions` and `spec-dense`, three runs each on `dsv41-flash-1017`
and `glm-5.3-flash` (output cap 64000, except dsv41's spec-edges runs at the
16384 default), graded with the final hidden tests and read with
`tools/agent_eval_prereview.py`.

- **Graded only at the end, nothing looked missed.** Every run met every
  hidden rule as the tests first stood. The traces said otherwise: workers
  reported real violations and the manager fixed them before finishing.
- **The "no review" arm is not unreviewed.** The Delegating section names
  independent review as a reason to spawn. dsv41 started reviewer or auditor
  workers in all 9 of its unrequested-review runs, glm in 5 of 9 (none on
  spec-edges, all on spec-dense).
- **What the reviewers found.** Three findings follow from a README's
  wording and became hidden cases: amounts of any number of digits (Python's
  4300-digit `int`/`str` limit escaped as `ValueError`), a repeated header
  that took a later column's generated `col_<n>` name, and a 5000-digit
  duration that must raise `OverflowError`. A fourth (whether slug's `n-`
  prefix is a word when truncating) is a reading of the README, not a
  violation, and was left out. These cases exist because a reviewer found
  them, so they show what a review can catch, not a miss rate.

| fixture | arm | dsv41 met every rule at the end | glm met every rule at the end |
|---|---|---|---|
| spec-edges | each of the three arms | 0 of 3 | 0 of 3 |
| spec-conventions | no review requested | 3 of 3, each fixed after a reviewer's report | 0 of 3 (the digit count only) |
| spec-dense | no review requested | 2 of 3 | 3 of 3, each fixed after a reviewer's report |
| spec-dense | prompt without the Delegating section | 2 of 3 | 1 of 3 |

- **The digit-count case is a judgement call.** dsv41's workers or manager
  noticed the 4300-digit limit in five spec-edges runs, across all three
  arms, and the manager declined it each time as something the README does
  not ask about ("silent on size"); glm never noticed it on spec-edges.
  Leaving that case out, every spec-edges run met every rule at the end
  except one glm run with a requested independent review, which kept the
  header collision; one unrequested dsv41 review fixed that collision.
- **Explicitly requesting review did not add catches.** No requested review
  (re-check or independent worker) on spec-edges led to a fix that the
  unrequested arm did not also make.
- **Unrequested review paid on the dense fixture.** Without the Delegating
  section glm spawned nothing and two of three runs kept the overflow miss;
  with it all three glm runs started a reviewer and fixed it. dsv41 met
  every rule in two of three runs either way, and started a tester in one
  run even without the section. The cost: median tokens per
  run 1.43M with the section against 0.37M without on dsv41, 1.46M against
  0.36M on glm. On spec-edges glm's medians were 448K without review, 1.07M
  re-checking itself and 1.53M with an independent reviewer.
- The catches came from workers that tested against a reference they wrote
  from the README alone, with fuzzing and size probes; glm's spec-conventions
  reviewers fuzzed against their own reference without probing input size
  and reported nothing.

Decision: keep independent review as the manager's choice, as the
Delegating section states it, and add no automatic review step. A forced
review would cost two to four times the tokens on every task, and on these
fixtures the requested reviews caught nothing the manager's own choice of
review did not. The policy is re-measured with `tools/agent_eval_prereview.py`
on any change to the Delegating section.

The visible-history projection also runs six bounded TLC cases in `models/stream/VisibleHistory.tla`. The idle tail scans two deferred work rows, reads the preceding visible message and gives SSE a distinct watermark. Seeded cursors and a stale rewind range break the modeled invariants. The model abstracts the SQL and React rendering, which the real HTTP and Playwright tests exercise.

## Graph evals

The graph kernel ([Work graph](GRAPH.md)) has two opt-in task evals under
`evals/tasks/`. Like every eval they call a real model, never run in `make test`,
`make check` or CI, and report a measurement, not a pass/fail gate.

- `graph-exposure-analysis` gives an offline export of an organisation's
  addresses. The answer key (`report.json`: address count, addresses by country
  and by cloud, products) is computed from the seeded `generate.py` export, so a
  wrong number fails regardless of how the graph looks. The graph checks then ask
  that the graph holds the company, all 30 addresses and the four products, is
  connected, has at least one `done` to-do and no `open` or `doing` to-do left.
- `graph-fofa-query` seeds a wrong query draft that several corrections must
  fix against a fixture simulator. `check_query.py` requires the final query to
  be exact and the simulator and corpus to be unchanged; the graph checks
  require exactly one current (`lead`/`confirmed`) `fofa_query`, at least one
  `retracted` draft, a link between revisions and no `open` or `doing` to-do.

The `graph_count` check type (`tools/agent_eval_grade.py`) counts the rows of
`GET /api/threads/:id/graph` that the runner fetches once after the run, only for
tasks that declare such a check. For `subjects`, `links` or `todos`, `kind`,
`status` (one value or a list), `rel` and `attrs` (attribute name to regex)
narrow the rows, and `min`/`max` bound the count. A run without a fetched graph
fails, an unknown `of` is refused when the task loads, and it nests in `any_of`.
`of: "components"` counts the weakly connected components of a complete
snapshot, including isolated subjects. The exposure fixture requires exactly
one component and rejects two disconnected groups even when they contain more
than 30 links in total.

Graph runs save the inspected snapshot as `graph.json`. Their progress samples
show committed states and are observational. A verified action can settle
directly and polling can miss intervening revisions.

```bash
python3 -m unittest tools.test_agent_eval_graph   # offline: the check type and both tasks' fixtures
make eval EVAL_PROVIDER=<id> EVAL_RUNS=3 EVAL_TASKS=graph-exposure-analysis,graph-fofa-query
python3 tools/agent_eval_pair.py --protocol <protocol.json> --dry-run   # freeze the arms, no engine or model
```

`tools/test_agent_eval_graph.py` runs without a model or network: the check's
filters, a missed bound reporting its count, the no-graph failure, the refused
unknown collection, nesting, both tasks loading with a graph check, the exposure
answer key matching the generated export, and the query grader rejecting the
draft and a loose rewrite while accepting the exact query.

To compare the graph against the baseline, give `tools/agent_eval_pair.py` a
version-1 protocol with two arms that differ only in `graph: true` and
`graph: false`; each arm owns fresh engine, data and workspace state, repetitions
are interleaved, and the report keeps unknown usage unknown. The acceptance
target for the graph is that its token use stays within 120% of the
baseline arm on these tasks, with the answer-key checks still passing.

The latest real-model measurement is the 2026-11-27 paired run
`20261127-133145-201328` against `fofa-ai` / `glm-5.3-flash` with reasoning
`low`, two replicates, each task allowed 20 minutes, with the graph-count
checks reading the task `results/` deliverable. The harness exited 0 in about
eight minutes; all eight runs finished `done`, review settled, none cut off.
The graph arm passed 4 / 4 with every check (answer key, graph shape, visible
progress, no open or doing to-do). The baseline arm failed only the graph-count
checks, as expected, and passed the answer keys. Per pair, graph over baseline
total tokens: exposure replicate 1 12% (95,542 / 808,473; that baseline run
wandered, so the pair passes on an outlier and says little), exposure
replicate 2 93% (63,698 / 68,772), query replicate 1 107% (136,790 / 127,304),
query replicate 2 119% (98,282 / 82,440). Every pair is within 120%, but query
replicate 2 only just. Earlier runs with the same build family were mixed: the
two runs before it passed 3 of 4 pairs, the missed pair being a 124-134% ratio
or a 180% one where the graph arm spent extra calls looking for its inputs.
Baseline cost varies from about 70k to 800k tokens for one task, so a pair
ratio at two replicates is noisy; treat a single passing run as evidence, not
as a guarantee. The graph arm's fixed cost is the tool definitions and guidance
on every manager call (about 1.2k tokens) plus one write of the batch.

## The scripted offline provider

`--mock` (or `provider.NewMock`) replaces the model with a script that behaves
like a real swarm run: it thinks, spawns two sub-agents (one with
`fork_context`), has a worker call `write` to produce a file in the workspace,
waits for both, then streams a markdown answer that includes a `chart`
fence whose values are the report lengths (so the UI's plot renderer is
on the same path, without a sample domain baked in), a language-tagged
`go` fence, and inline `$n$` math so highlighting and KaTeX ride the
same offline path. Under `go test` those last two extras are omitted:
each extra word is another `mockChunkDelay`, and streaming them on every
manager answer blew the engine package's 10m budget. `zwai --mock` and
Playwright (`go run`) still emit them. The answer's request line follows
the latest user input, including a steer or an image caption. Runtime-tagged
instructions such as the working graph reminder do not replace it.
`TestOfflineManagerKeepsRequestAfterRuntimeCue` also checks that a user can
submit the same text as a cue and still have it attributed to them.

It answers as a **memory reviewer** too: the post-turn script submits a complete
`apply_memory_review` batch derived from effective source events, with exact
seq/quote citations. A normal project review can store a note and a skill. Failed-turn requirements-only input stores notes without skills. Shared-library
review submits skills only. The batch exits the agent and the program supplies
the result line, rather than billing a closing model call. A manager write does
not skip this path. Explicit Review now selects the latest successful turn.
`frontend/src/components/app/memory-settings.test.tsx` and the settings E2E
cover an older settings payload without a review effort, saving each supported
generic level, persistence of Low, and restoring empty inheritance without
changing other settings. `internal/engine/review_profile_test.go` captures real
loopback HTTP requests to verify the review-only override and unchanged output
cap; manager and catalog tidy retain their own effort. Low is optional and
must be accepted by the configured model.
The offline tests and E2E therefore exercise the actual tools, draft commit,
files, outcome event and panel without requiring a real model.

It also answers as a **conversation namer** (`title-namer`): a short label
derived from the request, shorter than the placeholder, so `--mock` and the
tests can tell a generated name from a quoted first message.
`internal/engine/title_test.go` is why that namer runs from the opening
message, a later turn does not get a second name, and an interrupted
opening turn still keeps the landed name.
`internal/engine/schedule_title_test.go` is why an untitled wait plants the
truncated prompt then the same namer replaces it, an explicit or PATCH
title wins, `AutoTitle` off leaves the placeholder, and naming a wait
does not emit a conversation `title` event.

It also answers as the **next-step** model (`composer-prediction`): one
sendable line, `Continue from the latest reply`, recorded as a one-item JSON
array, so the PC end-to-end test can see both the chip row and the
placeholder. During `go test` that call stays off unless the engine opts in;
otherwise every turn would gain a model call and existing call counts would
flake. `go run --mock` and Playwright still generate it.
`internal/engine/composer_prediction_test.go` is why a finished visible reply
records up to three suggestions without putting them in the message history,
why `NONE` and errors stay in Trace, and why a new turn drops a stale line.
`internal/engine/composer_prediction_choices_test.go` sends a long answer
through the loopback model adapter, checks the closing choices in the actual
prediction request and verifies their order in the stored event even when
the prediction model returns unrelated suggestions.
The `composer-prediction` TLC group checks draft admission and stale offers.
Both `composer-prediction.spec.ts` suites exercise whitespace followed by Tab;
the PC also checks chip availability. Phone reducer tests replay compaction
and failure continuation on the same turn in non-arrival order.

It answers as a **compact summarizer** (`compact-summarizer`) and as a
**session-memory** writer (`session-memory`) with a short briefing derived
from the messages or events it was handed. A manager Generate whose
billed or estimated prompt tokens exceed the compact trigger (80% of a
confirmed window, else `swarm.auto_compact_tokens`, default 80 000) is rewritten
in `BeforeModelRewriteState` before the call: older
replayable tool results are cleared first, then older messages become that
briefing (preferring the rolling session memory), the recent tail stays, and
the human transcript is untouched. The briefing is streamed; silence uses the
provider idle timeout. `internal/config/compact_trigger_test.go` verifies that a confirmed 262144-token window
with 198145 input tokens and a 64000-token output cap must compact before the
request, even though input alone is under 80% of the window;
`internal/engine/autocompact_test.go` verifies that the model middleware
actually clears older replay at that boundary. A terminal context
overflow produces recovery advice (`internal/engine/runerr_test.go`) and pauses
only its failing recurring schedule (`internal/engine/schedule_context_overflow_test.go`).
The same middleware test covers mixed ASCII/CJK replay with no billed usage;
an estimator regression reserves framing for the 1848-message live replay,
and `internal/engine/session_memory_test.go` checks the event-log estimate.

For hosted results, `internal/engine/session_gateway_http_test.go` streams
public answer fragments through a loopback Responses endpoint. Both the
first manager and the briefing model omit the result. Verify the original
Trace text, briefing input, stored session memory, compact disclosure,
second manager request and final answer. `session_gateway_test.go` also
covers interleaving, incomplete calls, bounded quotations, failed refreshes,
cached and manual folds, goal progress and project-review isolation.
Include both the start and terminal lifecycle receipts. Verify that the
same stream before completion contributes no partial value. Use distinct
markers for ordinary citable tool results and public agent answers, and
check that an answer crossing a failed refresh reaches the next prompt once.
The Gateway browser fixture in `e2e/gateway-tool-events.spec.ts` checks
two separate answers in the expanded briefing before and after reopening.
Its immediate reply can finish before a status poll observes Working, so
wait for the actual answers and idle state.

For a live regression, restart the desktop from the fixed build, run the
affected scheduled check once, inspect its Trace and the reached desktop
screen, and confirm compaction precedes any provider context rejection.
Additional tests live in `internal/engine/compact_test.go`
(streamed briefing, no compact deadline, session-memory preference, a
transcript dump not persisted),
`internal/engine/compact_briefing_test.go` (refuse `Tool:`/`Human:`/`Assistant:`
and exec JSON, refuse a source-tail clip, keep dense prose, `/compact` and
auto-compact summarizer input newest-first under a rune cap, no task words in
the prompt),
`internal/engine/session_memory_test.go` (token/tool gate, event-log extract,
a force refresh that is already caught up, a short extract still storing a
briefing, cancel while another refresh holds
the gate),
`internal/engine/session_memory_builtin_test.go` (citable Gateway
`builtin_tool` bodies and assembled `agent_output.v2` fragments reach forced
session-memory input and fold into auto-compact; status-only completions and
agent reasoning stay out),
`internal/store/session_memory_builtin_test.go` (briefing projection reuses
graph citation bodies, admits agent analysis fragments including join spaces,
and the session-memory scan visits `builtin_tool` rows),
`internal/engine/session_memory_incremental_test.go` (large recovery bodies
stay out of the refresh gate and model input, worker state still reaches the
model, and appends or rewinds during the model call respect its read boundary),
`internal/store/session_memory_test.go` (multiple read pages skip checkpoint
bodies, and rewind preserves older accepted memory while retiring a removed
attempt),
`internal/engine/followup_test.go` (a queued follow-up starts as soon as the
turn is `done`, even while a session briefing is still blocked on the
summarizer; Steer on a leftover row after Stop starts that text, and a lost
slot puts the row back),
`internal/engine/followup_failure_test.go` (real SQLite failures during queued
row deletion, steering-event persistence and row restoration retain observable
errors and the unclaimed queue),
`internal/engine/session_memory_bound_test.go` (newest-first rune cap, a
multi-thousand-event log staying under the cap, tool results clipped harder than
answers, dump not stamped, a failed refresh stamping the token watermark
so force does not resend, refresh wait is the provider idle timeout),
`internal/engine/microcompact_test.go` (replayable results only),
`internal/engine/goal_session_test.go` (historical wrap leftover stays
generic and is dropped from leftover steers, heat vs
80% of a confirmed window rather than the fixed token budget, wrap-up copied into
session memory when the meter is still cold), and
`internal/engine/autocompact_test.go` (under-budget
skip, in-turn fire, summarizer errors swallowed, a canceled turn stopping compact, a rejected dump leaving ADK state and `compact_summary` alone, roster rehydrated from
the lifecycle events as a current runtime snapshot, default budget leaving a mock turn alone). `internal/engine/autocompact_vs_eino_test.go` is the keep-or-delete
gate against eino's `adk/middlewares/summarization`: same fixture, same stub
briefing, score runtime roster states / in-flight `wait_agents` / last human as a user
message / swallowed summarizer errors / a task-agnostic summarizer prompt. The
Generate is eino's; Finalize keeps the tail and restores one state snapshot from events. It
does not score briefing prose. `internal/engine/autocompact_invariants_test.go`
locks the wiring and the regressions that would silently come back: default
Finalize, fishing spawn pairs from folded text, dropping `wait_agents`,
losing the current user message, stale billed usage, missing finished-worker
states (including leftovers from an earlier `/goal` session). `TestLiveCompactBriefingQualityVsEino` does
that against the configured endpoint when `ZWAI_LIVE_COMPACT=1`; default
`go test` / `make test` skip it. If the custom Finalize does not beat eino's
`DefaultFinalize` on the structural checks, it should be deleted.
And when the manager prompt
still has an open standing objective, it calls `complete_goal` so a `--mock`
run does not auto-continue until the cap. Tests that need to observe
auto-continue call `provider.SetCompleteOpenGoal(false)`.
`internal/slash` and `internal/engine/slash_test.go` are why a `/goal`
send (glued CJK, fullwidth `／`, IME punctuation `、`) is the command at `StartTurn`, not a
user task; `/goals` still is. `/plan` is the same parse; a live turn is
`ErrBusy`. `internal/engine/ask_test.go` is why `ask_user` blocks this
turn until an answer, idle answers are `ErrIdle`, a wrong `call_id` is
`ErrAskMismatch`, interrupt cancels the wait, resume re-arms an orphaned
questionnaire instead of swallowing it, a worker call fails in JSON, and
`AwaitingAnswer()` lists only the blocked conversation (a working turn is
not an ask; answering clears the list). Steering acceptance waits within the
existing two-second readiness budget for this turn's real waiter/channel and
matching durable call ID, then checks that Steer retains that same question,
Registry and pending inbox. `internal/engine/ask_steer_order_test.go` holds the
actual AskUserTool callback just before entering runtime.waitAsk: after call
publication there is no waiter until release, then the real runtime waiter arms.
This distinguishes notification readiness from question readiness without
extending the budget or changing production behavior. `internal/server/ask_test.go` is why
the thread listing marks `awaiting_answer` while the questionnaire is open.
`internal/engine/schedule_tool_test.go` is why `schedule_wake` upserts on
this conversation (including when the model omits `id`), and
`internal/engine/schedule_wake_id_test.go` is why that tool's schema has no
`id` — a leftover id that matches no stored wait still arms instead of
returning `store: not found`, it still replaces the open wake, while another
conversation's id or a finished id does not arm a new one. `schedule_task` refuses a `GoalContinue` /
`ScheduleContinue` / plan-implement turn, empty `report_schedule` findings
are quiet, `next_in_s` rearms a delay that claim already marked `done`,
garbage arguments come back as JSON `ok:false`. The manager uses the tool
declarations on the current request. `internal/engine/mcp_mount_test.go`
verifies direct MCP exposure, execution and restore without duplicating its
name in the system prompt. The worker's model request
omits the ask and schedule tools. `internal/engine/history_worker_http_test.go`
checks their absence on successive HTTP requests and their refusal receipts when
the model guesses those names. The scheduler remains empty.
`internal/engine/project_description_http_test.go` checks that planning prompts
and panel tools agree, and `cmd/zwai/tui_prompt_test.go` checks that the independent
terminal prompt only offers capabilities mounted by the terminal.
`internal/engine/schedule_tool_info_test.go` is why the tool names stay
stable, Info text stays generic, a remaining-time estimate is biased to
about a third, and `report_schedule` must not stretch the interval.
`internal/engine/thread_wake_policy_test.go` sends the original human event to
a keyless loopback OpenAI-compatible classifier, then drives the actual
manager/ADK tool graph with a manager that attempts to wait and claims success.
Assertions use the refusal code, exact source event and persisted schedule
state; assistant prose cannot pass as an arm. Scripted classifier decisions
test program enforcement and provenance, not the accuracy of arbitrary model
interpretations.
`TestReportRecadenceCannotCancelOrChangeAHumanProhibitedWake` refuses the whole
rearm call before cancellation or findings are persisted, while reports
without `next_in_s` remain usable.
`TestHumanWakeAuthoritySurvivesRealCompactAndEngineRestart` removes the original
human sentence from actual compacted replay, reopens the database in a new
engine, rejects generated User-role/peer cues and then accepts a later human
allowance. `TestUnverifiedWakePermissionFailsClosedWithoutRetryingThisTurn`
keeps malformed or unsupported classifier answers pending without repeat
requests in that turn. `TestWakeClassificationCannotOutrunANewHumanInstruction`
and `TestParallelWakeAttemptsShareOneHumanClassification` cover late human input
and concurrent attempts. `TestHumanSteeringAtTheWriteBoundaryCannotBeBypassed`
injects new human input at the first schedule query after verification, proving
the write transaction must recheck authority.
`TestScheduleWakeFinishesHumanBackfillAcrossCallsInTheSameTurn` drives two real
manager tool calls in one turn. The first classifies 16 of 20 inputs, reports the
remaining four and writes no wait or armed event. The second classifies the
rest and arms exactly one wait. A subsequent explicit human prohibition keeps
that row intact and retains the denial source. `TestWakeClassificationGateIsCancellable`
covers cancellation while waiting for the classification gate.
`TestCancelledWakeClassificationCanResumeInTheSameTurn` cancels a real policy
request and verifies that a fresh call in the same turn can finish.
`internal/store/wake_policy_test.go` covers effective human-only sources,
exact quotes, immutable classification, unread-steer edits/retractions,
compaction, restart and a later explicit human allowance.
`internal/store/wake_policy_guard_test.go` covers the actual schedule write
transactions: create/replace/recadence leave the entire row unchanged when
denied or pending; a newly arrived human input closes the classification/write
race; rewinds, deletion, stale cache rows and storage failures cannot grant
consent. Human inbox operations and independent jobs retain their boundaries.
`internal/engine/schedule_human_cancel_test.go` covers a human cancellation
followed by an ordinary continuation: the real manager tool graph must refuse
a new wait ID, retain the cancellation source in its policy and allow a later
explicit human permission. `internal/store/schedule_cancel_human_test.go`
covers atomic cancellation/authority persistence, idempotency, target ownership
and policy event ordering; a failed receipt write cannot leave a partially
cancelled wait. Structured actions do not depend on language classification.
Its terminal-state cases distinguish the first human action from manager or
relayed cancellation notices, and repeat the original DELETE after a later
explicit allowance without revoking that allowance. Terminal history deletion
must not start a standing-goal turn. The real HTTP/Registry/ADK test in
`internal/server/schedule_cancel_authority_http_test.go` and the stale-destination
engine/store regressions are mapped to their formal counterexamples in
"Scheduling authorization protocol model" above.
`internal/store/schedule_cancel_destination_test.go` and the engine's
`TestHumanCancelRefusesAWaitRetargetedAfterSelection` cover concurrent destination
edits, including an actual inbox edit from an independent job to a thread wake.
The stale cancellation refuses before changing that newly selected target.
`internal/provider/mock_wake_policy_test.go` keeps offline policy extraction
neutral and tool-free rather than routing it to the worker script.
`frontend/e2e/human-wake-policy.spec.ts` runs the keyless scripted fixture with
`cd frontend && ZWAI_E2E_HUMAN_WAKE_POLICY=1 ZWAI_E2E_PORT=8814 ZWAI_E2E_DATA_DIR=.e2e-data-human-wake-policy npm run e2e -- human-wake-policy.spec.ts --workers=1 --retries=0`.
In a fresh worktree, first run `go generate ./frontend` from the repository
root so the engine startup budget does not include the first Vite build.
It verifies no new armed card/banner/Waiting status despite a false manager
claim, source-attributed Trace, reload, later human permission producing one
real wait, and a scheduled report refusing recadence after a one-shot fire.
It also clicks Cancel wait on an armed banner, sends an ordinary continuation,
checks that no replacement wait appears through live UI and reload, and then
permits waiting explicitly before another wait can be armed.
An existing wait is compared unchanged on rejection; prior arm/fire notices
remain valid history. The fixture's source text is generic and its decisions
are scripted; no production endpoint, credential or real model is used.
The separate native scenario `tools/native_macos_schedule_cancel.py` runs only
inside the `ci-macOS` case lifecycle. A keyless loopback fixture prepares a
cross-origin wait through REST so the target has one unambiguous composer X;
initial wait creation is setup, not a native creation claim. The real native X
must persist the target's exact human receipt. One native Continue must produce
an actual `schedule_wake` refusal with that source and no new waiting UI or row.
The scenario observes absence for five seconds, closes and reopens the same
private desktop/engine to check persistence, then sends an explicit native
allowance and verifies one fresh ID with visible Waiting. Headless fixture tests
check the real HTTP/SSE classifier wire and rejection of forged receipts; they
are not native acceptance.

Prepare the regular smoke helper and the existing generation controls before
entering the guest. Record their hashes, the exact source and final package,
then run this reviewed scenario through `native_macos_case.py` with a 120-second
scenario timeout and 135-second whole-case budget, passing `--ax`, `--controls`
and `--control-sha256` to the scenario. This functional case has a separate budget
from the daily 60-second smoke. Preserve the initial preflight, AX/input streams,
window pixels, Trace, fixture journal and `native-schedule-cancel.json`; acceptance
also requires the outer runner's complete process exit and data cleanup receipt.
The claimed-one-shot and stale-retarget interleavings remain real HTTP/storage
regressions; this native case does not claim to exercise those interleavings.

`internal/engine/schedule_rearm_test.go` is why that recadence refuses
cancelled and paused rows, respects `schedule_max_active`, and why
`schedule_wake` plus `next_in_s` in one turn record one armed chip
(a cancel in that turn still records the next one).
`internal/store/schedule_activate_test.go` is why `done` → `active` shares
the cap transaction with create/resume.
`internal/engine/schedule_goal_test.go` is why a pending thread wake
pauses `/goal` auto-continue without cancelling in-flight sub-agents
(`TestPendingWakeLeavesParkedWorkersRunning`: reaping them left a bare
`context canceled`, the next fire resumed those ids, and the following
wake killed them again), why cancelling it while idle starts the next
pursuing turn immediately (`goal_continued`), why a cancel without a
standing objective stays idle, and why paused, cancelled, and
standalone origin-only rows do not suppress. A delay that has already bound
its turn (`status=done` with a `running` run) still suppresses auto-continue
until the check settles. `TestClaimedOneShotStillSuppressesGoalAutoContinue`
supplies a legacy run row with an empty turn ID and checks the same suppression.
`internal/engine/schedule_report_test.go` is why a scheduled check with
nothing to surface archives (`quiet`, unread cleared, `turn.quiet`; a
standalone fire leaves Recents) while an omitted report after actual tool
execution with an answer is `findings` and stays in the sidebar, and why a crashed or cancelled
scheduled turn marks the run `error` so `HasRunningRun` cannot stick.
`internal/engine/schedule_completion_test.go` covers text-only scheduled results
without forced tools or retries, two genuinely empty responses failing visibly,
ordinary chat remaining unchanged, and explicit reports/actual tool results.
Synthetic model-retry cleanup is not tool work.
`internal/engine/schedule_completion_http_test.go` crosses the real Registry,
ADK and loopback HTTP adapter: Run now and automatic fires accept text-only
results in one request, blank recovery can end with text in the same run,
requests keep automatic tool selection, explicit quiet reports keep precedence,
and wholly empty output and Stop retain their bounded failure/cancellation.
No external model is called.

`internal/engine/scheduled_result_http_test.go` and
`scheduled_result_boundaries_test.go` exercise automatic and manual fires
through loopback Chat and Responses. Inspect the isolated policy request,
tool choice, status, error, unread run, replay and subsequent model input.
The tests supply explicit verdicts, including opposite decisions for
identical candidate text. They cover restart, resume, a one-shot, a failed
count write, superseding input, Stop and exhausted invalid checks.
One account advertises both protocols and a large context window. The
test inspects negotiated Responses requests and the first manager call's
own transport fields, then checks a second run for withheld input or a
reused response cursor.
`internal/store/scheduled_preamble_test.go` verifies claim links, rollback
and migration from a database without outcome fields.
`models/scheduling/ScheduledCheckOutcome.tla` checks publication, consecutive
counts, stale ownership, pause and resume with four fault switches and three
reachability witnesses. It assumes the policy verdict as an input. Neither
a mock verdict nor a model check measures a remote model's accuracy.

`internal/engine/schedule_context_budget_test.go` inspects the actual first
HTTP input with an account window above the configured trigger, repeated
scheduled pairs and unbilled history. The ordinary-turn control keeps the
account window. The repeated-row test checks the stored watermark, retained
tail and next persistence. `internal/provider/call_outcome_test.go` checks
the wire fields and adapter output independently, including ignored or
malformed calls, incomplete streams, concurrent close and bounded inspection.
`internal/engine/schedule_trace_http_test.go` checks the resulting Trace.

The XML regression in `schedule_completion_http_test.go` checks that two
unexecuted calls never reach answer admission. `internal/engine/scheduled_tool_prose_test.go` also
splits tags across stream chunks, checks on-disk effects and actual tool
results before and after correction, and covers quotes, storage refusal and
independent empty-reply recovery. A human steer during the original HTTP
request must reach the next request once and preserve the diagnostic.
`schedule_completion_restart_test.go` replaces the engine while the correction
is in flight and checks recovery of pre-upgrade private candidates. The
replacement must retain the original turn, run and spent allowance.
If storage refuses both rejection and terminal cleanup, the failed run and
terminal error must survive. After storage recovers, a fresh engine must clear
the private candidate without another model request or any tool execution.
`schedule_answer_responses_test.go` inspects the actual Responses input for
replayed text, a stale continuation ID and retained reasoning.
`ZWAI_E2E_SCHEDULE_QUIET_TRANSCRIPT=1` selects the offline Web suite
which checks Chat and full Trace before and after reload.
`mobile/e2e/api-error.spec.ts` covers paired-phone retry and failure replay.
The desktop notice reducer and localization tests distinguish this continuation
from a genuine model error while preserving older retry envelopes.
`frontend/src/lib/schedule-view.test.ts` and
`frontend/src/components/app/conversation-schedules.test.tsx` verify that
completed/cancelled bound wakes leave the right rail, including active-to-done
updates, while creating jobs keep their source link.
`frontend/src/components/app/schedule-page.test.tsx` verifies table ordering,
paused and completed labels, and the exclusion of cancelled rows.
`frontend/e2e/schedules.spec.ts` runs a one-shot through the real offline server,
checks its paused label and removal from the conversation rail after completion,
reloads the conversation, and opens the completed task in the table
(`F-150` / `C-009`).

`frontend/e2e/schedules.spec.ts` drives Run now and automatic fires through the
real UI and Trace with text-only offline responses. Both
`ZWAI_MOCK_SCHEDULE_ACK=once` (the E2E server default) and `always` now finish
without tools or retry; these knobs only affect the offline scheduled provider.
Use separate ports, data and output directories for concurrent runs. The
worker-ownership E2E failure fixture returns a genuinely empty response so it
continues testing failed-check retention without rejecting valid text.
`ZWAI_MOCK_SCHEDULE_QUIET=1` selects empty reports for the quiet-check case in
that spec. It checks the banner and armed notice against the stored timestamps,
keeps an unattended automatic check quiet after switching
back, and keeps the manual check's answer after switching and reloading.
`ZWAI_E2E_SCHEDULE_QUIET_TRANSCRIPT=1` runs
`frontend/e2e/schedule-quiet-transcript.spec.ts`, which holds actual
final-answer verification after the empty report is broadcast. It checks that
the thought, answer and Working status survive the report and a round trip to
another conversation, then checks the answer and thought after completion and
reload. Use a dedicated port, data directory and Playwright output directory.
`internal/remote/schedule_snapshot_test.go`
exercises both triggers through the encrypted phone link and reopen.
`internal/remote/watch_visibility_test.go` covers expiry, renewal and
watch teardown. `mobile/src/lib/use-transcript-visibility.test.tsx`
checks that a hidden app releases its view and stops renewing it.
`mobile/e2e/unread-completion.spec.ts` checks the phone's live and reopened
wait alongside an earlier finding in Chromium and iPhone WebKit. The phone
action regression checks a terminal watch frame arriving before the Run now
reply. For the packaged iOS path, use `IOS_LAYOUT_SCENARIO=ios-quiet-wait.swift`
and `IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=quiet-wait'` with the private
layout fixture below and run `BindFlowTests/testManualQuietReportKeepsResultAfterReopen`.

`TestCreateScheduleUsesFrozenCapWhenTickerIsLive` is why inbox create
(and resume/patch, and a standalone claim's default provider) reads the
same snapshot the ticker froze, not a later `e.cfg.Swarm` write;
`ApplyLiveSwarmLimits` is what Settings uses to refresh it.
`TestResumeCannotRestartClosesTheScheduleRun` and
`TestResumeDropsASupersededScheduledRun` are why a leftover
`ScheduleContinue` that resume cannot continue — empty user text, or
superseded by a later unfinished row — closes that bound fire as
`error` instead of leaving `running`. The surviving run is polled until
`FinishRun` (turn close lands first).
Tests opt into `provider.SetMockScheduleQuiet` / `SetMockScheduleSilent` /
`SetMockScheduleFindings`. The default mock sniffs a scheduled check
(`This turn is a scheduled check.`) and calls `report_schedule` with
generic findings (`ZWAI_MOCK_SCHEDULE_QUIET=1` empties them).
`SetMockScheduleSpawn` restores the old fan-out so omitted-report-with-answer
stays testable. `ZWAI_MOCK_SCHEDULE_WAKE=1` is off unless a test arms a
min-interval wait on the first manager step.
`internal/server/schedules_test.go` is why the inbox HTTP API creates
human waits, lists `{schedules, unread}`, pauses/cancels, run-now on
idle starts a `ScheduleContinue` turn, run-now while the conversation is
busy is `409 skipped_busy`, and reading a findings run clears unread.
An omitted `title` plants a placeholder and the namer replaces it
(`TestUntitledScheduleCreateGetsAGeneratedTitle`).
`TestRunScheduleNowConsumesAFutureCronSlot` is why an early cron run-now
advances past the pending slot instead of leaving `next_run_at` on that
same due time.
`internal/store/schedule_test.go` is why `HasPendingThreadWake` treats
an active `kind=thread` row and a running thread fire as pending, and
why paused/cancelled/done-with-no-run, standalone origin-only, an empty
thread id, and a missing table do not (the last returns the error;
the engine fail-opens). `TestActiveThreadWakeReturnsTheSoonestArmedRow`
is the one parked row the phone banner and Run now / Cancel wait target
(soonest `next_run_at`, not a paused or alien conversation).
`PendingWakeThreadIDs` is the listing batch of
those same conversations so the sidebar does not query per row.
`internal/store/schedule_title_test.go` is why `ApplyAutoScheduleTitle`
is a compare-and-swap: a PATCH in between wins.
`internal/engine/schedule_test.go` is why `Status.Waiting` and `Waiting()`
follow an armed thread wake without starting a turn.
`internal/server/schedules_test.go` is why GET `/api/threads/:id` and the
listing carry `waiting` while a thread wake is parked.
`TestManagerPromptPrefersProactiveDelegation`,
`TestOpenGoalPrefersProactiveDelegation`, and `TestTUIManagerMatchesTheApp`
guard `C-019`: runtime prompts reassess delegation and allow a single worker
for independent review, including when the manager must wait. Negative
assertions reject the old large/noisy-only and blanket waiting restrictions.
`TestFullTurnRunsTheWholeSwarm` and `frontend/e2e/conversation.spec.ts` exercise
the offline spawn/result/Trace path. Scripted calls do not measure a real
model's delegation decisions or prove an increased invocation rate.

`internal/engine/prompt_test.go` is why the manager prompt has `## Waiting`
(`schedule_wake`, do not wait for the human to remind, `report_schedule`,
a parallel `exec` progress-poll sleep is allowed, do not sleep the full
remaining time, estimated waits about a third, extra checks, do not pad)
without CI / deploy / pull-request / cron-job samples or a sample duration,
why an open `/goal` names a pending wake as the next turn, and why extra
lists this conversation's active wakes from a real `CreateSchedule` row.
`internal/server/plan_saved_draft_test.go` rejects a file-only draft at
the HTTP implementation boundary after the first database save fails.
It checks normal worker write access and the admitted draft digest again
after a successful save with a mismatched file.
`internal/engine/plan_test.go` is why planning unmounts write/exec,
`propose_plan` writes the file, Implement remounts those tools,
deleting a conversation takes `PLAN.md` with it, and
`/goal` auto-continue does not fire while planning. The mock asks first
during planning (`explore → ask → propose`); default non-plan runs do
not, unless a test calls `provider.SetMockAskUser`.
`internal/server/plan_delayed_proposal_test.go` saves a human edit between
the manager request and the response, including after successive proposals.
Check both tool receipts, the HTTP draft, the file and the update history.
`frontend/e2e/plan-approval.spec.ts` saves an edit on the live question card
path and checks that the refused proposal cannot replace it after reload.
`internal/tui/ask_test.go` is why a missing TTY fails `ask_user` instead of
hanging, and why digits pick an option. `internal/tui/plan_test.go` is why
planning drops write/exec and a paused `/goal` stays held after Implement.
`internal/engine/project_test.go` and `internal/memory/prompt_test.go`
are why a project worker gets `skill_view` and the notes/skills snapshot,
not `memory` / `skill_manage`, and why that worker prompt stays generic.
`internal/memory/families_test.go`, `internal/engine/review_test.go` and
`internal/engine/review_tidy_test.go` are why
a shared name stem is one skill, leftover families fold after a successful turn
without a reviewer call when auto-review is off, the fold is still on the
turn id as `memory_review`, `FoldProjectSkills` still folds stems then asks
the reviewer to curate the live catalog (and refuses after shutdown), a
tidy report names what was created, deleted, patched, and left unchanged, and
catalog-tidy model calls hang on the project's latest finished turn rather
than the first sidebar conversation that happens to have one. The reviewer's
model call streams (`TestReviewGenerateStreamsSoTheFirstByteIsNotTheWholeBody`):
a one-shot body would hold headers until it finished, and the default 30s
first-byte wait would fail the review. `TestACompleteReviewBatchDoesNotSpendAClosingIteration`
verifies that a successful post-turn batch finishes within its write iteration.
An incomplete batch at the cap now records an error rather than announcing
uncommitted notes; already-persisted skills remain reported. Catalog tidy keeps
its separate direct skill-tool cap behavior. The reviewer prompt does not tell
it to open every skill.
`internal/engine/library_test.go` and `internal/server/library_test.go` are
why a conversation in no project records one skill in the shared library,
lists that skill in the next such conversation's prompt, leaves the library
alone when auto-review or memory is off, can copy that skill into a
project whose origin is `library`, folds a stem family there without writing
notes, hangs that tidy on the loose conversation's turn, and refuses a
missing name or an empty copy.

```bash
go run ./cmd/zwai web --mock --no-open --data-dir /tmp/zwai-demo
```

Its output is derived from the input, so tests can assert on what they sent
without hardcoding a script. **It must stay generic**: no example task, filename
or domain word from a user request belongs in the script, the manager prompt, or
any test expectation. The host snapshot in the prompt is live (`runtime.GOOS`,
today's date); tests assert those values, never a sample OS or a sample command.

## Go tests

The full Go package deadline is 25 minutes, including real HTTP timeouts,
recovery and cancellation regressions. In the measured expanded engine suite,
the prefix before task coordination took about 19m10s and its corrected
112-test tail took another 90.6s. This package deadline does not extend any
individual test, provider timeout, worker budget or native acceptance budget.
An indefinitely waiting fixture must still be diagnosed and fixed; extending
the package deadline cannot accept it.

The scripted provider keeps each asynchronous reasoning, text, tool and usage
chunk, but Go test fixtures pace chat chunks at 1ms instead of the executable's
18ms demonstration speed. `go run`, packaged applications and Playwright retain
18ms pacing. A test whose assertion depends on visible streaming across the
engine's coalescing interval uses `provider.NewMockWithStreamDelay` to retain
the original 18ms interval; `TestFullTurnRunsTheWholeSwarm` keeps its live-delta
assertions this way. Explicit worker fixture delays, real HTTP timeout tests,
provider retry budgets and race detection remain unchanged.
`internal/provider/mock_pacing_test.go` checks both modes, unchanged ordered
chunks, real pacing/cancellation and independent per-pool overrides. Run the
same test selection with `-race -count=1 -json` before and after a change;
compare package/test elapsed times and retain failures as well as successes.
Historical full-suite measurements above are not a current before/after pair.

```bash
go test -p=2 -race -cover -timeout 25m ./...       # everything
go test -race ./internal/engine/              # one package
go test -race -run TestSteer ./internal/engine/
go test ./internal/server/ -coverprofile=/tmp/c.out && go tool cover -html=/tmp/c.out
```

`internal/terminal/pty_unix_test.go` keeps its working-directory fixture's shell
waiting on stdin after `/bin/pwd`. The PTY slave therefore stays open through
the directory-output and resize assertions; a short-lived command can instead
leave an empty EOF on Darwin after exiting successfully. This fixture retains
the existing three-second output assertion. Its timer closes its own session
at that budget so a blocking Darwin PTY read cannot wait indefinitely for
missing output; cleanup stops or joins that timer, then closes and waits for
only its own child. No terminal runtime behavior changes.

```bash
go test -race -count=100 -run '^TestStartRunsInTheGivenDirectory$' -timeout 2m ./internal/terminal
go test -race -count=1 -timeout 2m ./internal/terminal
```

`-race` is not optional here. The engine runs a swarm, an event bus and an HTTP
server concurrently, and the interesting bugs in it have all been ordering bugs:
a subscriber that misses the "done" event, a runtime that is still marked busy
when the next turn starts, a listener read while another goroutine binds it.
`TestShutdownDoesNotWaitForTheEventStream` is why ⌘Q does not freeze the
window: the EventSource is cancelled instead of waited out for five seconds.
`TestTruncateDoesNotBusyAgainstAWriter` is why editing a sent message does
not fail with `SQLITE_BUSY` while the previous turn is still flushing events
(all writes share one connection).
`TestListFilesReturnsEveryDirectChild` is why opening one directory shows
every child there, even when a sibling directory is large.
`TestMissedHandoffReachesTheWaitingManager` is why a worker that
`send_message`s an invented id still finishes as done and the manager's next
model call sees the handoff text: the miss notifies the host
(`notified: manager`) instead of a `NodeRunError` or a retry roster.
`TestSpawnWithoutATaskDoesNotKillTheManager` /
`TestSpawnAgentRequiresATask` are why a `spawn_agent` that omits `task`
returns `{"error"}` so the manager retries, instead of a `NodeRunError` that
blocks a pursuing `/goal`.
`TestInvalidSpawnBatchIsBoundedAndCanBeRepaired` verifies that a reply with many task-less spawns produces bounded counted refusals, no workers from refused calls, and a corrected spawn in the same run. `spawn_batch_test.go` also checks fragmented arguments, original-message immutability, valid/other calls, generated and streamed output, and cancellation/error propagation. This accepts host recovery, not a promise that any real model never emits invalid calls.
`TestPathShapedRolesBecomeDistinctJobNames` is why a slash-shaped role is
stored as the job word, and a second path of the same job is `-2` rather
than one resumed id or the path itself.
`TestKeepHumanSteersDropsTheSessionWrap` is why an unread `/goal` wrap-up
leftover cannot become a human turn that resets the auto-continue cap.
The front-end reducer also hides the same historical text on older sessions.
`TestRetractUnreadSteerDropsItFromReplay` /
`TestPreemptKeepsTheTurnRunning` are why Delete drops one unread `[steer]`
by event seq (the `steer` row stays; replay does not) and Interrupt does not
cancel the turn. The library side is
`TestPreemptAbortsInFlightToolAndDeliversSteer` /
`TestRetractPendingSteerDropsItFromTheInbox` /
`TestPreemptDoesNotCancelWorkers`.
`TestGoalSessionExtendsTheSameTurnAtTheIterationCap` is why a `/goal`
ReAct slice keeps the same turn instead of asking to extend or cutting a
session; `TestAGoalTurnFinishesAcrossOneRoundSlices` is why `complete_goal` still
lands when each ReAct slice is one round;
`TestStitchManagerToolResultsFillsDroppedWaitResults` /
`TestStitchManagerToolResultsRefreshesAStaleWait` /
`TestManagerToolResultsIgnoresWorkersAndEmptyTurns` are why a slice that
lost its ADK tool results still reads the event-log `wait_agents` report
(including a later wait that reused the same call id);
`TestMockWaitCallIDsStayUniqueAfterAContinuedRun` is why the scripted
manager does not reuse `mock-wait-1` on the next ReAct slice;
`TestSetHistoryKeepsDroppedToolResults` /
`TestRunWithMaxIterationsKeepsToolResultsInTranscript` are why that slice's
tool results are in the transcript the next slice reads;
`TestClosingAGoalAtTheReActSliceDoesNotAskToExtend` /
`TestBlockingAGoalAtTheReActSliceDoesNotAskToExtend` are why
`complete_goal` / `block_goal` mid-slice must not pop the non-goal
confirm card;
`internal/engine/goal_reopen_test.go` is why a mistaken `complete_goal`
can be undone in-turn (`reopen_goal`, which also resets `goal_auto_turns` so
a complete at the cap does not immediately recap) and later through the explicit
resume API (`ResumeThreadGoal` accepts a completed objective). Completed goal
strips no longer offer Start; this engine recovery contract remains available;
`internal/engine/goal_schedule_completion_test.go` covers the narrower scheduled
tool conflict: a manager-owned current wake cannot both continue and complete
the goal, either tool order must agree, the last check can finish, and independent
waits remain valid. Database failure checks must leave completion state and its
Trace event together. The keyless loopback HTTP fixture in
`frontend/e2e/goal-schedule.spec.ts` exercises Run now and automatic fires through
the real tool graph, checks the recoverable `goal_schedule_conflict` and
the new instruction on the original wake, then ends the wait, submits
the final checklist and completes the goal. It verifies Waiting/Open, then Idle with the
completed goal strip hidden and the completion notice retained after reload,
preserving screenshots and Trace JSON. The verified local command case follows
failure, retry, a stale pass and eventual completion through the actual HTTP
adapter, compares the live indicator with the thread snapshot, and opens the
exact command and output after reload. Run separately with
`cd frontend && ZWAI_E2E_GOAL_SCHEDULE=1 npm run e2e`; this is Web behavior evidence,
not a substitute for required native-window acceptance.
`internal/store/goal_verification_progress_test.go` checks the delivered
sequence boundary, goal renegotiation, later tools, Stop, active turn ownership
and invalid receipts. `internal/remote/active_goal_verification_watch_test.go`
observes ready and live status over the encrypted phone watch and injects a
result storage failure. An uncommitted successful execution has no passing
projection. Large queued drafts cannot stall the watch or crowd out the
verification result. The paired-phone receipt regression reads a stored completion
through the same encrypted path, including chunked output and incorrect scope.
`internal/engine/goal_schedule_start_test.go` controls the actual binding/write
boundary without sleeps: a runtime must not start before its claimed fire is
persisted, binding failure must not launch a model, and a second schedule lookup
failure must not report a successful mutation. Restored goal-bearing fires use
the same checked ownership boundary; independent legacy no-goal reports retain
their compatibility path.
The scheduled-start fixture leaves its update callback registered for its
private database's lifetime and only releases the gate during cleanup. A
terminal turn status or idle runtime does not join its final `TouchThread`
write; unregistering a Gorm callback then can race an active update. Repeat
the regression with `go test -race ./internal/engine -run '^TestScheduledRuntimeBindsItsClaimBeforeTheFirstModelTool$' -count=20`.
`TestCatchUpStopsWhenTheWatchIsCancelled` /
`TestWatchCancelSkipsReady` /
`TestWatchReplaysAfterALaggedSubscriber` are why a phone `unwatch` / second
`watch` must not keep pushing the old thread, and a slow phone replays
from the store instead of dropping stored events;
`TestGoalContinuesWhenTheManagerStopsCallingTools` is why the manager
stopping tools starts the next turn with no `goal_session`;
`TestAContinuationWithoutToolsStopsAutoContinue` /
`TestAContinuationWithToolsKeepsAutoContinue` are why an empty
continuation records `goal_idle` instead of looping, and a live
`wait_agents` does not;
`TestHoldGoalIdleIsIdempotentAndSkipsMissingThreads` /
`TestAHumanMessagePreservesAHeldGoal` / `TestResumeClearsAHeldGoal` are why
the hold survives ordinary messages and only explicit Start resumes pursuit;
`TestParkedWorkersStayVisibleBetweenGoalSessions` is why Agents still
sees in-flight sub-agents after the manager yields.
`TestHostNotifyKeepsWorkerEventsAfterRunReturns` /
`TestAttachHostNotifyIgnoresNil` are why a parked worker still records
`finished` after the manager `RunWith` returns, instead of freezing
Agents on starting with an empty pane.
`TestRaisingMaxConcurrentUnblocksQueuedWorkers` /
`TestLoweringMaxConcurrentStopsNewestHoldersAndKeepsTheEarliest` /
`TestApplyLiveSwarmLimitsResizesParkedAndRunningRegistries` are why
Settings → Swarm → sub-agents at once takes effect on the live and
parked registry: a higher cap starts waiters immediately, and a lower cap
stops the newest holders until the task is back within the number.
`TestSettingsRejectsInvalidSubagentCapWithoutSaving` checks the real HTTP
adapter, live config and saved file. The Settings browser case checks that
the invalid draft is never sent and a correction survives closing the sheet.
TLC `concurrency-cap-current` checks the live cap and rejection of invalid
writes for up to three workers, `concurrency-cap-normalize-invalid-save`
recreates the old silent default, and `concurrency-cap-reach-refusal` proves
that refusal is reachable. The model abstracts the PUT as one decision and
does not verify persistence or Go locking.
`TestSpawnToolRefusesPastTheConcurrencyCap` /
`TestParallelSpawnsAdmitOnlyTheCap` /
`TestSameRoleSteerDoesNotNeedAFreeSlot` /
`TestResumeToolWaitsForAFreeSlot` /
`TestForkedSpawnRefusesPastTheCap` /
`TestSameRoleResumeRefusesWhileAnotherWorkerHoldsTheCap` are why
`spawn_agent` and `resume_agent` do not park a worker past the cap,
while `Registry.Spawn` still queues.
`TestNextGoalSessionAfterRestartResolvesLeftoverWorkers` /
`TestNextGoalSessionAfterRestartRestoresRunningWorkers` are why a process
death between `/goal` sessions does not turn `wait_agents` into
`unknown agent`: leftovers are planted or restored from the conversation
event log, and one runtime-state snapshot preserves IDs and terminal states
after later turns drop previous tool results.
`TestResumeConversationCompletesADanglingWaitOnTheLiveIds` /
`TestResumeConversationDoesNotPinFinishedLeftoversAsNakedSpawns` /
`TestCloseOrphanedWaitAgentsRecordsATimedOutSnapshot` are why a kill
mid-`wait_agents` completes that wait as a timed-out snapshot of the live
ids without replaying finished leftovers as new `spawn_agent` calls.
`TestOrphanedWorkersTreatsCleanupAsFinished` is why a
killed leftover is planted as stopped instead of restarted.
`TestStartupPullsAWakeWhenTheLatestDispatchWasStopped` is why a restart does
not leave a future wake polling sub-agents the previous process already
stopped; `TestScheduleWakeRefusesUntilAReplacementDispatchStarts` and
`TestReportScheduleRefusesToRearmWhileThoseSubAgentsStayStopped` are why
that wait cannot be re-armed until those exact ids are resumed or a newer
spawn has started.
`TestCloseAlreadyFinishedIsNotCancelled` is why `close_agent` on a planted
finished worker returns `already_finished` instead of `cancelled: true`
(that lie made a long `/goal` walk the leftover roster).
`TestManagerPromptDoesNotTreatLeftoverWorkersAsSomethingToClose` /
`TestLeftoverWorkerCuesDoNotInviteARosterClose` are why the manager is told
leftover ids stay for `resume_agent`.
`TestAutoCompactRehydratesFinishedWorkersFromEarlierTurn` is why a fold
on the next session still pins those ids.
`TestANormalMockTurnDoesNotAutoCompact` is why the default token budget
leaves a scripted turn alone; `TestAutoCompactFiresDuringATurnWhenOverBudget`
is the in-turn fold.
`TestBuildUserMessagePutsImagesOnUserInputMultiContent` is why a pasted
screenshot with a caption does not send `Content` and `UserInputMultiContent`
together (OpenAI's marshaler rejects that pair);
`TestExclusiveContentDropsCaptionAlreadyInParts` is the client-side strip
so a later concat cannot revive the same error.

`TestAFailedTurnBlocksAnOpenGoalAndDoesNotAutoContinue` is why a crashed
`/goal` turn that is a real refusal shows Blocked with the public turn error on the banner (not a
generic sentinel) and an idle composer instead of auto-continuing into the
same failure; `TestARetryableModelErrorRetriesInsteadOfBlockingTheGoal` is
why truncated tool JSON / a `429` / a dropped stream / a mid-stream TCP read timeout re-enters the same
turn (`model_retry`) instead; `TestModelFailureClassSeparatesABadToolCallFromTheModelService` is
why that row's `reason` says the model returned invalid tool JSON or the model service failed
(rate limit, unavailable, dropped connection, idle); `TestARetryableModelErrorContinuesTheGoalAfterRetriesAreExhausted`
is why exhausting those retries still auto-continues (or `goal_idle`) instead of pinning the banner;
`TestARetryableModelErrorWithoutAGoalDoesNotAutoStart` is why that auto-continue is `/goal` only;
`TestFailedTurnBlockReasonPrefersThePublicError` is the
fallback when the turn row has no error text;
`TestTurnOutcomePrefersAModelFailureOverInterruptNoise`
is why a `NodeRunError` is still an error;
`TestTurnOutcomeTreatsABareCancelAsAnError` is why a cancelled model
call without Interrupt is not a clean `done`.
`TestAnInterruptedTurnDoesNotBlockTheGoal` is why Stop pauses (`goal_capped`)
instead of blocking; `TestPauseOpenGoalOnInterruptMarksAPursuingGoal` is the
direct pause path.

The TUI package also covers the same tool-display rule as the desktop UI: an
`exec` notification whose args are JSON is shown as the command, a non-zero
exit becomes a failed block (not a JSON dump), and `web_search` lists hits.
`TestPanesShowTheConversationAndHideTheBookkeeping` is why TUI drops
`wait_agents` / `close_agent`. Desktop `transcript.test.tsx` and the phone
`thread-blocks.test.tsx` hide `close_agent` the same way (`spawn_agent`
already has a SpawnRow).
A missing `--task` opens the composer instead of failing; typed turns continue
the transcript, and a `--task` run still exits when that swarm finishes.
`--goal` without `--task` is the first user message and starts immediately
(`TestTUIGoalWithoutATaskStartsTheObjective`); leftover words still win as the
task. An empty auto-continue returns the composer
(`TestAGoalContinuationWithoutToolsReturnsTheComposer`) instead of looping
until `goal_max_auto_turns`. Typing `/` opens a command popup (`TestSlashMenuAppearsAboveTheComposer`) with
prefix filter, a `/model` / `/reason` picker, and `/help` / `/clear` / `/exit`.
`shift+tab` still cycles thinking level for the next turn, same choice the
desktop composer makes. The idle composer parks
the real terminal cursor after committed text (`TestComposerIMECursorSitsAfterCommittedText`)
and idle ticks must not rewrite the view (`TestIdleTicksDoNotRepaintTheComposer`),
or CJK IME preedit jumps to the start of the line.

Conventions in these tests:

- Every test gets its own data directory (`t.TempDir()`) and clears the
  `OPENAI_*` variables, so a developer's environment cannot change the outcome.
- Test names say what would break for the user, not which function they call:
  `TestStartTurnIsAcceptedNotAwaited`, `TestSlowSubscriberDoesNotBlockTheRun`.
- Comments in tests explain *why the behaviour matters*, because that is what a
  later reader needs to decide whether a failing assertion is a regression or an
  obsolete expectation.

`cmd/zwai/cli_trace_test.go` is split from `cli_test.go` so neither file
crosses 1000 lines: a memory review on the same turn id shows in `zwai trace`.
`internal/provider/provider_wait_test.go` is wait_agents progress parsing.
`internal/tools/pin_test.go` is why a UTF-8 `read` whose first 4096 bytes
cut a rune stays `encoding=utf-8`, why an empty `edit` `replace_block`
deletes instead of the old catch-all missing-payload error, and why
`write` refuses a missing/`contents` body instead of claiming `Updated file`
while emptying the disk.
`internal/tools/execwait_test.go` verifies the legacy progress-poll bias.
It shortens a sleep of five seconds or more to about a third and leaves a
sub-second pause as written. `internal/tools/managed_exec_poll_test.go`
verifies that opted-in managed execution preserves actual delays, delegates
eligible polls to existing completion notifications, and applies a polling
call's timeout without canceling the original command. The first-exit case
uses a test-local `sleep` executable to detect an accidental poll launch and
waits separately for the real follow-up pipeline to finish and be reaped.
`TestManagedWorkspaceExecDeadlineBeforeSpawn` expires the caller before
foreground and session launch. Both refusals must retain the configured
`timeout_ms`, report no process output or session, and leave the workspace
untouched. The configured budget does not imply the command ran that long.

## Front-end unit tests

```bash
cd frontend
npm test          # vitest, once
npm run test:watch
```

The PC and phone suites use Vitest 4.1. Its Node.js ranges are 20.x, 22.x
and 24 or later.

`src/test/setup.ts` replaces `localStorage` with a Map. Node 25's global
`localStorage` is not Web Storage and it shadows jsdom's; chrome preferences
(theme, conversation-list width) would otherwise silently no-op in unit
tests. The Map is cleared after every test.

Several things are tested here, some as pure logic and some in jsdom:

- **`src/lib/transcript.ts`**, where the stream becomes UI: streamed text
  replaces rather than appends, a completed block folds into the streamed one
  instead of duplicating it, a tool call pairs with its result by
  `tool_call_id`, a `tool_delta` fills the pending row without closing it,
  `collapseLiveEvents` keeps the latest snapshot per live tool call (two
  parallel `exec`s do not mix), a progress pulse updates the live summary without leaving
  a row in the timeline or reviving an agent that has already finished, a
  `usage` pulse is ignored by the reducer (the composer meter owns it) and
  `collapseLiveEvents` keeps only the latest usage snapshot in a burst, a
  `max_iterations` event becomes a confirm card (and `max_iterations_continued`
  resolves it) rather than an unknown notice. A `model_retry` notice follows
  `reason` (invalid tool JSON, rate limit, unavailable model service, dropped
  connection, idle). The `{attempt,cap}` JSON stays in Trace. An envelope
  with no known reason stays the generic retry line. An interrupt, a `cleanup`, a
  worker `finished`, or a manager `error` closes tools left pending so they
  stop spinning. A clean manager `done` does not: leftover workers are parked
  for the next `/goal` session or armed thread wake. `TestScheduledChecksReuseTheWorkerRegistryAcrossWakes`
  holds two worker requests open at the loopback HTTP adapter across both
  checks. It verifies the same registry and worker IDs, then releases the
  requests and waits for both successful completion events. A delay alone
  cannot distinguish a cancelled worker from one already finished.
  `TestCancelLastWakeStopsParkedWorkers` and `TestPauseLastWakeStopsParkedWorkers`
  cover the terminal wait boundary. `goal_continued` must not paint them done
  or `wait_agents` sits next to a Done roster while the worker is still in
  `exec`. `cleanup` is the kill signal.
  `collapseLiveEvents` keeps only the latest snapshot per agent and kind from
  a burst of deltas — lossless, because a delta carries the accumulated string.
  Live tool output uses the same rule keyed by `tool_call_id`. Carriage return
  in an expanded tool body is overwrite (`src/lib/carriage.ts`). A pending `exec`
  row starts open and the output box follows the tail (`src/lib/output-scroll.ts`).
  `splitQueuedSteers` pulls unread steering out of the turn body while a turn
  is running (a later model round on the same turn consumes it; a previous
  turn's steer stays put). `steer_retracted` hides that bubble by seq (a
  duplicate caption stays); `steer_preempted` is silent. A retract that
  arrives before its `steer` (history paging) still hides the later row.
  `steer_revised` replaces that bubble's caption (the latest revision wins,
  including when it arrives before the `steer`). A rewind drops revisions at
  or after the cut. A `resumed` event keeps leftover sub-agents running
  — a second `spawned` for the same id is the roster coming back, not a twin —
  closes tools left pending so a killed `exec` does not keep spinning, and
  dismisses a leftover tool-round confirm so a crash does not look like
  the turn is still waiting for a click. Engine tests assert the matching
  `tool_result` (`err`: the previous process stopped) is stored before `resumed`.
  A live `rewound` event (and `rewindTranscript`) drops
  that `user_message` seq and everything after it without lowering `lastSeq`;
  a stored marker folded from a history page only advances `lastSeq`.
  `placePendingEdit` keeps that cut. A later stored row inside the cut, and a
  seq-0 delta before the replacement `user_message`, are ignored so the old
  editor cannot reappear. The replacement message and deltas after it stay.
  Both are pure functions,
  Standing-objective notices (`goal`, `goal_continued`,
  `goal_idle`, `goal_session`, `goal_resumed`, compact) live in `transcript-goal.test.ts`: auto-continue
  starts the next turn's clock, a parked worker stays running across manager
  `done` and `goal_continued` so Agents cannot say Done while `wait_agents`
  is still blocked, a forced session end does not paste its JSON,
  a session wrap-up `steer` is omitted so it cannot look like human guidance,
  a `goal_capped` interrupt payload notices as paused without pasting `interrupted`
  and both cap and idle notices name Start so a budget pause is not a crash,
  the briefing JSON never becomes a chat row (`detail` holds `summary` so an
  icon can open it), and auto-compact shows compressing then the token counts
  instead of the payload. Scheduled-task kinds live in `transcript-schedule.test.ts`:
  `schedule` / `schedule_fired` / `schedule_cancelled` are manager notices (not
  `user`, not the JSON payload or raw id), `schedule_skipped` is a no-op,
  an empty `schedule_report` leaves the active transcript visible. A successful
  terminal carrying `schedule_quiet: true` hides the matching turn, including
  a late memory review. An explicit false retains the answer across replay.
  Legacy terminals fall back to the report or the empty final of a fired
  check. A failed or stopped check, a findings report followed by an empty
  final, an armed `schedule` plus empty `done`, and an ordinary empty `done` stay
  visible. `compact-notice.test.tsx` clicks that icon.   `schedule-notice.test.tsx` clicks Run now and Cancel wait on an armed wait when `detail` is a `sch_` id (including a padded id matching the store row) and does not treat a
  cancelled notice as a briefing. `schedule-view.test.ts` checks the title
  fallback to the prompt and live waits sorting ahead of completed ones. An
  armed chip paints before GET, replay cannot rewind a newer next run, a fire
  marks that conversation's wait done and a stale empty GET keeps its live wait.
  `schedule-page.test.tsx`, `schedule-form-dialog.test.tsx` and
  `schedule-plan.test.ts` exercise the shared form, cadence conversion, custom
  Cron, engine time zone, dirty-only PATCH and save acknowledgement.
  A prompt-only edit omits the name and cadence. `schedule-dest.test.ts` covers
  standalone and thread destinations. Conversation links open the task's
  editor, including read-only details for historical jobs.
  `sidebar.test.tsx` verifies the same Recents markup and actions in both
  destinations without selecting a conversation in Scheduled. The Playwright
  spec compares scroll position, row geometry and title ellipsis at the same
  viewport. It checks the 4+1 table in Chinese, both themes and a narrow
  viewport with the wide sidebar expanded, then records screenshots in each
  Playwright case’s `schedule-page-evidence/` output directory.
  `schedule-page.test.tsx` covers direct and legacy conversation lookup,
  acknowledgement-based Run now navigation, PR 1 and legacy unread receipts,
  loading, running and restoring states, and deletion verification. It checks
  that a confirmed pause survives a dropped refresh and that a one-shot
  completing during confirmation remains visible if the engine retains it. Playwright runs two independent tasks and
  checks their exact conversation IDs, no conversation or execution on
  clicking an unrun task, pause and resume, edit and next run, and deletion
  across reload with preserved history and file bytes.
  `schedule-banner.test.tsx` / `app-schedule.test.ts` cover the composer wake
  banner actions, instant Working for the open wake, busy feedback,
  `schedule_skipped` refresh and silent list failures. Repeated standalone
  findings keep one project row, both turn and run IDs, separate Trace links,
  and links to the exact task and origin (`frontend/e2e/schedules.spec.ts`).
  Paired-phone provenance uses `mobile/e2e/schedule-findings-source.spec.ts`.
  A `session_memory` event is
  quiet on the manager like a generated title — no chat row, no extra worker.
  Finished `goal_session` / `goal_continued` turns keep every answer visible
  in `transcript-session.test.tsx`, including the live-to-finished transition
  and multiple answer/process groups. Finished reasoning and tool contents remain
  collapsed by default in the main user view while live thoughts stream open
  with smooth collapse and reading protection; developer/Agents inspection and
  Find expansion retain their behavior. Armed waits, goal completion, budget
  holds and errors remain visible, with one completion footer and the hover
  clock on only the last finished answer. `MemoMarkdown` reuses unchanged
  completed answer text when another turn streams. Paged history and late
  review feedback keep their original ordering in `e2e/late-review-footer.spec.ts`.
- **`src/lib/turn-nav.ts`**, **`src/lib/use-turn-jump.ts`** and **`src/components/app/turn-nav.tsx`**: human
  `user_message` rows become jump targets (steering does not; `goal_continue`
  and `schedule_continue` share the last human tick even when `user_text` is
  the protocol prompt). Ticks pack into a compact
  cluster in the middle of the pane rather than stretching it, and a long
  conversation shares a fixed height instead of overflowing a second
  scrollbar. The hover list is a wider two-line preview of those sends, not a
  shadowed popover of fake bubbles. The active tick
  is the last human turn whose top has reached a 48px band under the top
  of the pane (a later input that is only visible lower down does not take
  the tick — at scrollTop 0 that used to light the second send while the
  scrollbar was still on the first), or the
  latest turn when the scroller is at the bottom or still following the live
  edge (opening a conversation used to measure at scrollTop 0 and keep the
  first tick current). A click sticks until the reader wheels again, and
  the pending jump is re-applied after a lazy prepend (clearing it on the
  first scrollIntoView used to swallow the click).   A click pins the user
  send at the top of the pane (`scrollTop` on the transcript scroller —
  `scrollIntoView` on the turn group left earlier work peeking above the
  first tick, and `scroll-margin` on the user row kept that gap). The
  earliest tick is the exception: it opens the top of the log
  (`scrollTop` 0) so a prefix above that bubble stays on screen. Pinning
  it left the thumb off zero and the prefix looked unloaded. The pin
  runs again after paint so a history prepend that skipped compensation
  near the top cannot leave the previous turn on screen; the earliest
  jump stays at the top instead, so that same prepend stays visible. Turns not yet mounted are skipped rather than treated
  as offset 0, and a
  missing id after a conversation switch is a no-op. The rail stays hidden until
  there are two user turns; hover opens the list; a click (or arrow keys) jumps.
  A click whose row is not mounted yet pages then scrolls after commit — not
  in the fetch callback.
- **`src/lib/thread-log.ts`**, **`src/lib/use-history-window.ts`**, **`src/store/thread-history.ts`**, **`src/lib/welcome.ts`**: opening a
  conversation paints one viewport of the live edge (`GET /log`) and resumes
  SSE after that seq; scrolling up prepends older pages without jumping the
  viewport. The top sentinel pages even when IntersectionObserver fires in
  its 80px lead (`scrollTop` still 80), and a later scroll to 0 pages even
  if that first intersection already happened — IO does not re-fire while
  the sentinel stays on screen. A scroll also pages once the reader has left
  the live edge and the oldest loaded turn-nav row is inside one viewport
  (or the scroller is already inside that top viewport). `scrollTop < 48`
  alone left that row on screen with older history still above it. An older
  page that does not move the seq cursor clears `has_more`. Prepend keeps the same row on screen unless
  the reader already reached the top, in which case they stay on the newly
  loaded rows. A jump to an unloaded turn keeps paging until that user row exists
  (`use-turn-jump`: the scroll waits for the row to mount — scrolling in the
  fetch callback missed; a click that already found its row stays pending
  across a lazy prepend, because a sentinel page started at the top used
  to land after the jump, skip restore, and swallow the click; `loadUntilTurn`
  joins an in-flight sentinel page
  instead of treating `historyLoading` as the end of the log, and fetches max
  pages rather than the 24-row viewport).
  A worker-only tail keeps paging until a non-quiet, non-spawn manager row exists so the
  empty-state idea cards cannot cover a running conversation. The live-edge
  page also folds a `roster` sidecar (`spawned` / `finished` / `cleanup`
  outside the viewport, plus `workers_retained` / `error`) so a manager-only tail does not empty the Agents tab.
  The sidecar omits `spawned` and `finished` bodies; `err` and the smaller
  lifecycle texts stay. Roster sidecar rows do not become manager "Started" lines.
  Opening that worker fetches `GET /api/threads/:id/agents/:agent/log`,
  and that log's copy of the same seq replaces the blank sidecar.
  `isWelcomePane`
  stays false while a turn is running, workers are on the roster, or older
  history is still above the tail.
- **`src/store/app.ts`**, against a fake API: boot loads the catalogs and leaves the center on the home page with no conversation selected (the rail stays on the last list); which conversation an action lands
  in when New conversation is clicked twice, when a send races a slow create,
  and when a file is dropped on the empty state; sending while a conversation is
  still being created must wait for it, or the turn runs in the conversation the
  user just left; Enter while a turn is running queues a follow-up instead of
  steering, except the live turn's own user text (a leftover Enter / IME echo
  must not enqueue the request that just started); ⌘Enter / `{steer:true}` injects now
  and drops a queued copy of that text; `{fromEventSeq}` starts a turn
  (never a follow-up) after clearing everything below that bubble and leaving
  the edited text in place, an edited follow-up is moved to the back of the
  queue, and an idle enqueue falls
  through to starting a turn; a title event renaming the open conversation (and a failed
  namer leaving the placeholder, and a `done` `refreshThreads` whose GET
  is still `title_auto` — or omits the field — not stomping that name — `src/lib/thread-title.ts`); `refreshCatalogs` re-reading the published
  directory after refresh without rebooting the open conversation; a live
  `usage` event filling the composer snapshot (reload reads it from GET);
  and opening a conversation whose live-edge page is only worker tools pages
  older events until a manager row exists before painting as loaded.
  Switching away from a live turn keeps `thread.running` on that row so the
  sidebar progress does not wait for you to click back in. `setThreadRunning`
  lives in `src/lib/thread-title.ts` and also stamps `awaiting_answer` so a
  blocked question is not a working pulse after you leave. A listing refresh
  is the source of truth for every other row: `mergeThreadList` takes
  `running` / `awaiting_answer` / `waiting` from `GET /api/threads`, and only the open
  conversation keeps a live overlay so an Enter/`done`/arm race cannot flicker.
  That is how a `/goal` auto-continue or a schedule fire on a conversation
  you are not looking at still lights the folder without a click — and how
  a finished background turn goes dark. `startSidebarSync` re-reads the
  listing every 2s while the window is visible (`src/lib/sidebar-sync.ts`);
  a hidden tab skips the tick, becoming visible is an immediate catch-up,
  and a dropped packet does not toast (`syncThreads`). A parked thread wake is not `running`:
  `waitingThreadIds` from the schedule list plus listing `waiting` paints the breathing clock,
  and `status.waiting` from GET/SSE (kept across `done`) is why the title bar says Waiting
  instead of Idle while `/goal` is parked on that wait. A live `schedule` event sets
  `waiting` even before GET returns; a stale GET cannot wipe a newer arm
  (`scheduleFetch` generation plus `keepArmedWakes` in `app-schedule.ts`). The goal banner repeats that this is
  parked, not an error. An armed-wait notice is pinned after the work of a finished
  turn so it does not sit above a long report.
  `askingThreadIds` unions listing `awaiting_answer` with the open
  conversation's live status.
  Live SSE folding lives in `src/store/app-stream.ts` so `app.ts` stays under
  1000 lines. `title` flushes immediately like `done`. A live `compacted`
  `phase: "start"` pulse sets `status.compressing` (title bar Compressing,
  composer banner) and does not mark the thread compacted; `done` clears it.
  `app-steer.test.ts` is why Interrupt-inject and per-bubble retract hit the
  open conversation and swallow `no_steer` / `404` races.
  `app-followup.test.ts` is why a duplicate send of the live turn does not sit
  in the tray, why Steer on a row / ⌘Enter of the same words empties that copy,
  and why a stale follow-up GET cannot resurrect a steered row.
  `followup-sync.ts` holds the generation token and the text match so
  `app.ts` stays under 1000 lines.
  A roster sidecar of `spawned` rows must not stop that paging or paint a
  wall of "Started" lines. Opening a worker off the live edge fetches
  `GET /agents/:agent/log` even when paging already claimed the log was
  complete but that worker's pane is still empty
  (`src/store/app-history.test.ts`). Opening paints the tail and resumes
  the stream after that seq (also here, split from `app.test.ts`). A jump
  to a turn still above the tail pages until that user row exists, and
  joins an in-flight sentinel page instead of bailing.
- **`src/store/app-goal.test.ts`**: `/goal` pursuing until `complete_goal` or
  `block_goal` (edit and resume actions, including explicit API resume after a
  mistaken complete; completed banner visibility is tested separately); setting a standing
  objective while idle starts that turn; setting one during a run does not
  queue a second turn; `/compact` landing on the
  open conversation, with the hint hidden at 0% (and a compact with nothing
  open being a no-op); a live compressing pulse (`seq` 0) not marking the
  conversation compacted. A `done` then `goal_continued` (or `goal_resumed`)
  keeps `status.started_at` so the title-bar Working clock is the current
  turn, not a frozen 1s. An `error` then `goal_blocked` idles the composer
  and marks the objective blocked, so a crashed `/goal` turn is not still
  Working — a real refusal, not truncated tool JSON / `429` / a dropped
  stream (those `model_retry` then auto-continue). A `goal_idle` event holds the banner across ordinary sends until explicit Start.
  Split from `app.test.ts` so neither file crosses 1000 lines.
- **`src/store/app-plan.ts`**: `/plan` enters planning and starts a turn with
  an argument (not during a run, not when the argument is empty); a human
  edit PATCHes the body; Leave does not start a turn; Implement starts one;
  ask_user answers POST the open conversation; nothing open is a no-op. A
  live `plan_updated` folds into the banner thread. Split from `app.test.ts`
  so neither file crosses 1000 lines.
- **`src/store/plan-events.ts`**: thread flags for `/plan` events live here so
  `app.ts` is not the owner of that protocol.
- **`src/lib/transcript-review.test.ts`**: memory review notices, title and
  session-memory rows, rewind, `ask_user` cards, and plan notices. A merged
  skill is named in the transcript the same way a recorded one is. Split
  from `transcript.test.ts` so neither file crosses 1000 lines.
- **`src/lib/transcript-ask.ts`** and **`src/components/app/ask-card.tsx`**: a
  durable `ask_ready` receipt confirms the waiter and shows the card. The host
  replaces a model-provided reserved Other with its free-text choice. Rejected
  calls stay out of chat during live delivery and replay. A confirmed answer
  settles the card; a numbered choice plus Submit POSTs answers. The
  parser uses the host's normalized question ID (`test-window` → `test_window`);
  `internal/engine/ask_test.go` verifies that the PC rejects the raw key and
  accepts the normalized key;
  `src/lib/transcript-ask.test.ts` guards that wire compatibility. The paired
  phone's `src/lib/ask.test.ts`, `src/lib/phone-turn.test.ts` and
  `src/components/ask-card.test.tsx` guard the same ID plus explicit RPC
  rejection, retained Other draft and retry. `mobile/e2e/ask-answer.spec.ts`
  drives the visible rejection and retry against the scripted PC.
  The desktop
  card is `w-full` in the conversation column (no `max-w-*` dialog cap).
  A pending card says **Your answer needed**, carries a still `ask-mark`
  and `border-ask` (no ring or ping on the dialog); a settled card drops
  both. Sidebar and title-bar `ask-mark` still ping.
  `transcript-history-find.test.tsx` checks that each confirmed answer
  stays with its question while work is collapsed, including during Find.
  `e2e/plan.spec.ts` checks the live card after closing Find and verifies
  both selected and typed answers after reload.
- **`src/components/app/plan-banner.tsx`**: Planning, editable markdown,
  Implement, Leave. Same one-line composer pin as the goal banner. Split
  from the goal banner so neither file grows past 1000 lines.
- **`src/store/goal-events.ts`**: thread flags for `/goal` events live here so
  `app.ts` stays under 1000 lines. `goal-events.test.ts` covers the idle hold.
- **`src/lib/usage.ts`** and **`src/components/app/context-meter.tsx`**: compact
  Cursor counts (`71.3K`), a percentage that is undefined without a window
  rather than a fake 0%, a saturating arc so an unknown window is not a dead
  empty circle, Discover merging per-name windows, selecting a listed name
  without stealing a sibling's window, and the ring's accessible name.
- **`src/lib/api.ts`**, against a stubbed `fetch`: the server's error message and
  code reach the UI instead of a bare status line, a tool list that arrives
  as `null` is read as an empty list rather than crashing the settings dialog,
  and `POST /compact` / `PATCH goal` hit the right paths.
- **`src/lib/marquee.ts`** and **`src/components/app/marquee.tsx`**: overflow is
  a width comparison (jsdom cannot layout a real line), a longer line gets a
  longer loop, and a live `MarqueeText` is marked `data-marquee="shimmer"` while
  idle text stays `"off"`.
- **`src/lib/work-fold.ts`**, **`src/components/app/work-fold.tsx`**, **`src/components/app/transcript-reasoning.tsx`**, and
  **`src/components/app/swap-line.tsx`**: while a user-mode turn is running,
  thoughts, local/cloud tools, sub-agent rows, and progress notices render
  inline on one timeline without an outer collapsible activity header. Live
  thoughts stream open with a static `Brain` icon and shimmer and smoothly
  collapse when finished or superseded unless the reader is scrolling up or
  hovering inside the thought body (preserving the hold across a lone-thought
  to first-local-tool transition). Pending human actions stay available. A
  single-line `live-activity` `SwapLine` appears at the tail only during
  planning gaps (**Planning next moves**), pending hidden registry tools, or
  continued unsegmented same-stream thinking after cloud tools. On completion
  the elapsed-time `turn-process` toggle starts closed, with the final answer
  visible. Transcript boundary tests keep its file list and start control when
  an earlier review interleaves with the completed turn. The work-fold browser
  cases cover tool-name find and searching fetched historical thoughts without
  another read. Developer mode shows every thought and tool row ungrouped.
  `SwapLine` always wraps `MarqueeText` so a long line still scrolls
  left-to-right; changing the activity key slides the previous line up.
- **`src/lib/chart-spec.ts`**: a `chart` fence body is JSON for bar / line /
  area / pie. Parallel `labels`+`values`, a values object, missing x/y,
  and x/y written as captions while the row uses other keys (including the
  literal keys `x` and `y`) still parse; a single row, an unknown type, and
  junk do not; a truncated
  object is incomplete so a live fence can wait; rows and series are capped.
  The phone reuses this parser. A redacted prefix can yield labeled bars
  from complete visible rows. Test incomplete streams, further redactions,
  ambiguous axes, mismatched rows and both size limits. A recovered view
  differs from an otherwise identical chart with an intact header.
  Two parses of the same fence compare equal so a live answer does not treat
  a new object as a new chart.
- **`src/components/app/transcript-chart.tsx`**: a valid spec is a figure with
  Chart / Table tabs (plot first; the table is the same rows, not a
  screen-reader-only dump); a live incomplete fence is a
  placeholder; fills and axes use `var(--chart-*)` / muted / border tokens
  so a theme switch restyles the same plot. Line and area fills fade toward
  the baseline with chart-local SVG IDs. The phone plot shares those stops.
  The EASM browser hover test checks the area fill and FOFA tooltip styles
  in dark and light modes. Re-rendering with a new but equal
  spec object keeps the same SVG; the plot only redraws when the spec or the
  measured box size changes.
- **`src/lib/stream-markdown.ts`**: trailing `**` / `` ` `` / `~~` in the
  current prose region are closed so a streaming answer can render; an open
  fence is left alone (it is already a code block), a marker with no
  content yet is not turned into `****`, and an unclosed `$$` with a body
  is closed so KaTeX can paint live (`$HOME` is not treated as math).
- **`src/components/app/markdown.tsx`**, rendered in jsdom: a streaming
  `## heading` is a heading, trailing bold renders as `<strong>`, a
  finished answer is not rewritten, a `chart` fence paints, a `json` fence
  does not, a live truncated chart fence is a placeholder, a finished
  invalid chart fence stays code, and a closed chart keeps the same instance
  while later tokens append prose after it. A `go` fence paints Shiki
  tokens and copies the original body; `cpp` uses its own grammar; an
  unlabeled fence stays plain and still copies; `$n$` /
  `$$…$$` and a `math` fence render as KaTeX.
- **`src/components/app/transcript.tsx`**, rendered in jsdom: while `wait_agents`
  is pending the transcript shows the sub-agents it is waiting on, each one's
  live activity and the age the latest pulse gave it — the roll-up that keeps a
  running swarm from looking frozen — and clicking a row opens that agent. The
  heartbeat line is tested separately: it reports the turn's age and the number
  of sub-agents still working, keeps ticking on fake timers between pulses, and
  shows an animated pending line before the first pulse and renders nothing
  after the turn ends. The id parser
  behind the roll-up is also unit tested for half-streamed and malformed
  arguments. A streaming answer (manager transcript and a worker's panel) is a
  heading, not raw hashes. A live thought is a 10-line scrolling box that
  follows new tokens and fades at the top once earlier lines have left; the
  **Thinking** label sweeps (`MarqueeText`) with a static `Brain` icon until it
  smoothly collapses to **Thought**. Clicking the row hides it while tokens
  still arrive; later deltas do not force it back open. User mode
  (`transcript.test.tsx`, `transcript-fold.test.tsx`,
  `transcript-reasoning.test.tsx`, `work-fold.test.tsx`) renders running process
  rows inline on one timeline (with `live-activity` `SwapLine` only for planning
  gaps, hidden tools, or continued unsegmented thinking) and folds completed
  turns under the elapsed-time `turn-process` control while keeping the final
  answer visible.
  Developer mode is the previous every-row log. Opening an `exec` row wraps the full command with shell
  highlighting instead of leaving it truncated (`transcript-exec.test.tsx`).
  A pending `exec` does not paint stdout until that click
  (`tool-row.test.tsx`); the latest line stays on the summary. A finished
  non-exec tool that was watched live folds unless the reader opened it.
  A refused `memory` write shows the refusal on the collapsed row, not only
  inside the disclosure. An exec still open when the turn is interrupted loses its spinner rather
  than running forever.   Hovering a user bubble or the last finished answer fades in
  the event clock without changing the row height (`transcript-message-time.test.tsx`); copy and a pencil sit
  under each user bubble (copy is hidden when there is no text); a denied
  Clipboard API still copies via `execCommand` planting `text/plain` on the
  `copy` event (`copy-text.test.ts`); a silent `true` is not Copied; edit opens
  the bubble in place and Send restarts from that `user_message` seq, clearing
  everything below (`transcript-user.test.tsx`).
  Successful compact notices use secondary text status; `compact-notice.test.tsx`
  covers labelled inline briefing expansion/collapse, complete whitespace-preserved
  content, token counts, Chinese/English labels and unchanged error/other notice
  cards. `transcript-goal.test.ts` verifies compaction identity survives replay;
  `e2e/conversation.spec.ts` covers the real compact API and inline disclosure.
  Each user send carries `data-turn-nav` so the rail can jump (the thought
  fold is not inside that target); one turn
  keeps the rail hidden, two turns show it. A live thought's top fade is
  trapped in its own stacking context so it cannot cover the rail.   Unread steering is pinned below
  the heartbeat (`queued-steers`), not above the working line; a steer the
  manager has already read stays in the turn body. That pin has Interrupt
  (all unread), a pencil that hands one caption to the composer, and
  per-bubble Delete (`queued-steers.test.tsx`). An image-only steer has no
  pencil. Auto-follow unpins on
  wheel-up even inside the old 80px slack; new tokens then show a jump-to-latest
  control, and a skeleton→loaded remount still attaches the listener. Switching
  conversations re-pins even if the previous one was scrolled up; a layout
  scroll at 0 while the scroller is opening does not unpin.
- **`src/lib/follow-scroll.ts`**: whether the reader is at the live edge, whether
  a jump control should show (only after content arrived while unpinned), and
  whether a wheel started in a nested scroller (a thought, a tool payload)
  should leave the transcript pinned. `reset` restores the initial pin when the
  open conversation (or the open sub-agent) changes.
- **`src/lib/thought-scroll.ts`**: whether the top fade should show, whether
  new tokens should pin the box to the bottom — the same "do not yank a reader
  who scrolled up" contract as the transcript scroller — and whether a live
  thought stays open (`thoughtExpanded`: the reader's click wins over streaming).
- **`src/lib/ime.ts`**: Enter sends only when composition is settled. An IME
  Process key (`keyCode` 229), a live `isComposing` flag, or composition that
  ended in this frame (WebKit fires compositionend *before* the confirming
  Enter) must not send; leftover Latin staying as typed is the point.
- **`src/components/app/composer.tsx`**, rendered in jsdom: the thinking-level
  menu labels the empty default as "Default" and a set level by name, and it is
  absent when the server offers no levels, so an older server never draws a
  control that would send a meaningless choice.   The input is owned by the
  composer, not the app shell, so typing cannot re-render the transcript.
  A live `usage` pulse is read by the ring child (`ComposerContextMeter`),
  not by the textarea's parent, so an in-flight turn cannot rewrite the
  field while a CJK IME is composing. Auto-resize skips `height: auto`
  during composition (`resizeComposerArea`); the confirming
  `compositionend` measures once.
  Enter while composition is live, or on the key that just confirmed it, leaves
  the draft in the box; the next settled Enter sends. A CJK IME writing the
  committed string back after send is swallowed so a leftover Enter cannot
  queue the live turn; a different draft still sends.   The chrome is a fade over
  the transcript, not a top border, so a docked toolbar cannot regress in.
  Goal / plan / wait pins sit in the dock with the input; a slab behind
  that plate hides chip gaps, and the fade is only the join above it.
  The draft uses `--ui-font-size` (content type), not Textarea `text-sm`.
  The model control is always a switcher, even with one ready name.
  ⌘Enter marks the send as steer; Enter while running queues. The Queued tray
  (`queue-tray.tsx`) names the count, pulls a clicked row into the composer
  (the row leaves the tray; Enter while the turn runs queues it at the back),
  steers or drops a row after a confirm, and Clear queue asks first.
  A prefill also drops pasted images and pending files, so that Enter stays
  a follow-up.
  Dragging files over the box leaves it unchanged. Drop (`composer-drop.ts`)
  splits images into vision thumbs and other files into workspace chips
  (`composer-attachments.tsx`). A png/jpeg/gif/webp whose drop type is empty,
  a generic binary, or a UTI is still a thumb; the vision body claims
  `image/jpeg` (or the matching type), not `application/octet-stream`. An
  explicit non-image MIME stays a chip. A disabled composer ignores the drop.
  Send names the uploaded paths on the turn (`files` on `POST /turns`); a
  failed upload keeps the chip and does not start a turn.
  `/plan` waits for the work after picking the command (the box shows
  `/plan ` plus a hint); `/plan <task>` submits in one go. Picking **goal**
  writes `/goal ` the same way — wiping the token looked like a missed
  click. While a turn is running the corner button is Stop until the draft
  is submittable (`composerCornerActions`): text, a quote, a file, or an
  image replaces Stop with Send, and clearing the draft brings Stop back.
  Whitespace stays Stop. A `/goal` or `/plan` prompt that still needs its
  argument keeps Send disabled beside Stop; once the argument is there,
  Stop leaves. While `awaiting_answer` the placeholder is the Other prompt.
- **`src/components/app/transcript-session.test.tsx`**: a completed goal notice
  stays outside the collapsed goal session whether it arrives before or after
  the final answer, so hiding the composer strip leaves completion visible.
- **`src/components/app/goal-banner.tsx`**: Pursuing / Blocked / Paused,
  no strip once complete, including a live transition from an open goal, Start
  when Paused or Blocked (not while Pursuing between sessions),
  a Paused/idle reason line that this is not an error and Start resumes,
  icon Start with an accessible name (Codex-density pin above the composer),
  inline edit that saves on blur and cancels on Escape, and
  elapsed time from `goal_started_at`. A failed-turn sentinel is localized
  and yields to the turn's public error when that is on the transcript.
  A parked wait does not reprint the wait essay — the schedule chip owns that.
- **`src/lib/models.ts`**: choice ids round-trip through a tab separator,
  `groupModels` keeps server order, and auxiliary choices skip blanks.
- **`src/components/app/model-settings.tsx`**, rendered in jsdom: providers
  start as a collapsed list (name, model, default badge) so a second
  endpoint is not a wall of fields; opening a row reveals Provider / URL /
  key / default; Add a provider appends a row with an unused id and opens it; a deleted
  id is not reused before that deletion is saved; a settings
  search that matches a field opens the matching rows. Discover fills the
  default-model dropdown from the catalog. A catalog of two names gets two
  window fields — typing one must not write the provider fallback.
  Removing a provider asks first. A failed listing toasts over the sheet
  (× dismisses it) instead of a red line under the Models heading.
  The switch on a row takes that endpoint out of the composer; the last
  one cannot be switched off. The model button keeps a conversation's
  name when that provider has left the list.
- **`src/lib/composer-chrome.ts`**: the composer writes `--composer-pad` onto the
  conversation stage from its own height; a zero height (jsdom) leaves the CSS
  fallback so a unit test cannot collapse the transcript into the box.
  `composerPadPx` is dock height plus join air so goal / plan / wait pins
  stay in the dock (the slab behind it hides chip gaps) and the last answer
  is not under a % opaque hang. Fade overhang is px on the same stage so
  content font-size cannot grow a rem wash. `resizeComposerArea` skips the
  `height: auto` measure while `composing` is set, so an IME candidate
  window is not laid out on every preedit key. Overflow stays `auto`
  (`resizeComposerArea` returns whether the draft passed the cap). While it
  fits, the box uses `composer-scroll-fit` so the thumb stays hidden;
  `overflow: hidden` on an empty box is what made WKWebView drop paste until
  the field already had text. A paste of the draft just sent is not the IME
  echo that clears the box. A paste event that leaves the value unchanged is
  inserted on the next task (`recoverDroppedPaste`), not in the paste
  microtask — that ran before the browser inserted and wrote the text twice.
- **`src/lib/tool-view.ts`**: a built-in tool's JSON args collapse to the
  command / query / path the user needs to see, `execCommand` keeps newlines
  so an expanded row can show a heredoc, `exec` payloads become stdout
  plus a failed flag when the exit code is not 0, and `web_search` payloads
  become a list of hits. An `edit` or `write` summary is the path;
  `+N −M` lives on `ToolView.diff` (that hunk, parsed once) and the row
  paints it as a sibling of the path. An empty write is the path with
  no `+0`. A refused memory write puts the refusal on the collapsed
  row (`toolRowSummary`), not only inside the disclosure. Assertions
  check structure, not any particular query. `e2e/exec-preview.spec.ts`
  uses real task and project roots with a scripted log to verify that the
  shortened command and edit path fit the row, switching file scope keeps
  the same shortcuts, and expanding and copying preserve original paths.
- **`src/lib/edit-diff.ts`**: an `edit` call's `search_block` / `replace_block`
  (or apply_patch `patch`) becomes line hunks. Shared prefix/suffix stay
  context; the middle is an LCS (capped so a huge replace cannot freeze
  the transcript). An empty `replace_block` is a deletion hunk (`−N`, no
  `+0`). A `write` call's `content` is all additions; empty
  content is still a hunk (zero lines). `clipDiff` keeps the first 400
  painted lines and reports the rest as hidden. The tool result is ignored
  — it is only a status sentence. CRLF matches LF. A path-only call has no
  hunk. `parseFileChange` also reconstructs `skill_manage patch` from the
  original `old_text` / `new_text`, preserving indentation and accepting empty
  or omitted replacement text as deletion. Other actions and malformed text
  fields do not invent a diff.
- **`src/lib/memory-diff.ts`**: successful memory writes use both recorded
  entry images, not the substring selector or today's entries. Add/remove
  preserve the known empty side; duplicate add has no false additions. Legacy
  results label the request-fragment preview; pending/refused calls label the
  attempted change and retain the original error. Malformed args cannot invent
  a hunk. `internal/memory/tool_result_test.go` checks real tool writes,
  normalization, full substring-matched notes and snapshot-free duplicates and
  refusals. `e2e/memory-diff.spec.ts` checks default collapse, counts, add/delete
  rows, re-collapse, named SSE/history and reload without dumping all notes.
- **`src/lib/shell-highlight.ts`**: an `exec` command tokenizes into
  keywords / strings / flags / variables without dropping characters; a
  too-long line falls back to plain text.
- **`src/lib/math-fence.ts`**: `math` / `latex` / `tex` / `katex` fences are
  formulas; `go` / `chart` / empty are not.
- **`src/lib/source-highlight.ts`** / **`src/lib/source-lang.ts`**: a `read`
  body tokenizes from the path suffix into the same token kinds; concatenating
  tokens reproduces the file; markdown and unknown suffixes are left alone.
  The same dialect map still recognises a fence info-string (`cpp`,
  `javascript`, `python`) and leaves `chart` / `math` / unknown tags
  undefined. Rendered Markdown fences use Shiki instead of this lexer.
  A C `#include` line is a keyword, not an operator.
- **`src/lib/read-result.ts`**, a `read` tool payload becomes a file listing:
  newline-separated bodies, and the older flattened one-liners, both recover
  the path and the lines; other tool output is left alone.
- **`src/components/app/tool-row.tsx`**, rendered in jsdom: a pending `exec`
  does not paint `tool-output` until the row is opened (latest line on the
  summary); a finished exec stays collapsed unless the reader clicked; a
  pending `web_search` still opens and folds when the result lands; a
  finished `edit` or `write` stays collapsed (`+N −M` beside the path,
  muted until hover/focus) until the reader opens it, including while
  the call is still pending.
  Skill patches use the same counts and disclosure, keep a reader-opened diff
  after completion, and retain a refusal beside the attempted change.
- **`e2e/skill-patch.spec.ts`**: real browser controls show skill patch counts,
  expand/collapse the original additions/deletions, and retain them after
  reload. Named live tool events and stored-history fixtures share the same
  display, including deletion-only patches and failed-call errors.
- **`src/components/app/tool-result.tsx`**, rendered in jsdom: a markdown `read`
  renders headings, a `*.go` `read` paints keywords onto tokens and keeps line
  numbers, an unknown suffix stays uncoloured, `exec` shows
  the full wrapped command plus stdout (and a role=alert error when it failed),
  `web_search` lists hits instead of dumping JSON, and an `edit` / `write`
  paints the reconstructed hunk (not `ok: replaced block` / `Updated file`)
  with add/delete rows. A failed call keeps the error above that hunk. An
  empty write shows the empty-file line and not `+0`. A 401-line write
  paints 400 rows plus the leftover count.
- **`src/components/app/source-code.tsx`**, rendered in jsdom: a numbered
  listing maps token kinds onto the syntax CSS variables.
- **`src/components/app/edit-diff.tsx`**, rendered in jsdom (via `tool-result`
  and `edit-diff.test.tsx`): add/delete rows carry `data-diff`, a `*.go`
  hunk still paints keywords, an empty write shows the empty-file copy,
  and `EditCountMarks` inherit the row until `group-hover` /
  `group-focus-within` split add from delete. Tokenizing is per painted
  hunk, not per table row.
- **`src/components/app/shell-command.tsx`**, rendered in jsdom: the expanded
  command wraps instead of truncating, and the collapsed preview stays one
  line.
- **`src/components/app/sidebar.tsx`**,
  **`src/components/app/sidebar-section.tsx`**,
  **`src/components/app/sidebar-slots.tsx`**,
  **`src/components/app/sidebar-thread-row.tsx`**, and
  **`src/components/app/sidebar-thread-group.tsx`**, rendered in jsdom
  (`sidebar-slots.test.ts` checks chrome-relative density in the processed
  `index.css`, including its imports): a leftmost
  rail (`dest-rail`) switches Projects (default), Conversations, Scheduled, and Clients so those lists are
  not stacked in one scroll or drawn over the task. The project list
  does not offer New conversation (that button is on Conversations) and does not show an unread count on the rail; there is no title-bar chrome row and no hide
  control — those live on the window title bar. Settings and the app menu
  (conversation width, developer view, theme, language, which other shells are open, build version)
  are icon buttons near the bottom of that rail, above the circular Account
  entry; all stay when the list column hides. A long build version stays
  on one line inside the menu. Hover to check the full value wraps beside
  the menu without covering actions or leaving the viewport. Select the
  row to check the full text is preserved.
  Projects and Conversations are separate rail pages; each section still uses
  `sidebar-section-label`. Wrapping the project
  section in a second `px-2` is rejected. The list starts at
  360px, the arrow keys change that width (CSS variable, not a React `width`
  style), a remembered width is restored, and the resize strip sits on the
  right edge (`z-20`) with the aside stacked above the transcript (`z-10`) so
  the 4px overlap is not painted over by the main column. Dropping one Conversations
  row on another reports the new id order; a drag that starts on the row menu
  is ignored. A title click still opens when a dragstart races it; dragging
  the title past 8px reorders. There is no grip glyph. A pinned project
  topic sits in Pinned and still under its folder. The folder itself is
  not pressed; the open topic is `aria-current`. The folder icon is the
  fold control: open directory vs closed directory. A running
  conversation's progress sits in that same icon column, including after
  switching away and when a turn starts on a conversation you have not
  opened (`GET /api/threads` `running`, re-read while the window is
  visible), and an explicitly collapsed folder that still has a live
  turn keeps the progress on the directory glyph, clipped so the breathe
  animation cannot smear the icon. A blocked `ask_user` replaces that
  progress with a pinging question mark (`ask-mark`; the ping is allowed to
  overflow). Conversations,
  Pinned and nested titles keep a `sidebar-kind` spacer so they share a
  column with the project name. A section chevron is hover-only
  while that section is open. Folder and topic rows are `sidebar-row`
  (`--sidebar-row-height` from UI chrome size, not rem) with a 2px stack gap so the
  selected pill floats; row menus stay `icon-xs` so they cannot pad the
  list out. Content font size must not shrink that directory; UI size grows it
  (12px chrome → 26px row, 14 → 30, 16 → 34). Conversation small / medium /
  large are 16 / 18 / 20px. The document root stays 14px,
  so conversation size cannot rescale rem chrome. Clicking Pinned, Projects,
  or Conversations folds that section (`aria-expanded`);
  a reload keeps the fold. A project folder and Conversations show at most
  five conversations from the last seven days; **Show more** reveals
  the rest and **Show less** folds them. The open or running
  conversation stays in the preview. Deleting a conversation asks first.
- **`src/lib/sortable.ts`**: the row is never HTML5-`draggable`. A title
  click still opens; a pointer move of 8px from the title reports the move;
  a twitch under that threshold is still a click. Synthetic row `dragstart`
  (jsdom / Playwright) still reorders. A dragstart with no `dataTransfer`
  is ignored. A disabled bind does not arm.
- **`src/lib/reorder.ts`**, **`src/lib/sidebar-groups.ts`**,
  **`src/lib/sidebar-preview.ts`**,
  **`src/lib/sidebar-collapse.ts`**,
  **`src/lib/thread-title.ts`**, **`src/lib/sidebar-sync.ts`**: moving a row is a splice; Conversations and a
  project sort their own ranks, then unranked rows interleave by last
  activity so a stale global cannot sit above a ranked topic that just ran.
  Pinned order is `pinned_at`. A folder without an override follows
  the open conversation (or a selected empty project, or a folder that
  has a running conversation); an explicit collapse still wins. Garbage storage is
  an empty map. Pinned / Projects / Conversations default open; a remembered
  fold is the three booleans in `zwai.sidebar.section-expanded`. A
  sidebar group preview keeps the first five conversations active in
  the last seven days; older or extra rows sit behind Show more unless
  they are the open or running conversation. `mergeThreadList` takes
  listing `running` for background rows and only overlays the open
  conversation; `startSidebarSync` re-reads the listing while visible.
- **`src/lib/sidebar-width.ts`**: missing or garbage storage is the default
  column, out-of-range values are clamped, a live drag paints
  `--zwai-sidebar-width` without writing storage, and a commit (pointer up
  or arrow key) is what remembers the width.
- **`src/components/app/resize-handle.tsx`**, rendered in jsdom: a right-edge
  strip widens on ArrowRight; a left-edge strip widens when the separator
  moves left (the right panel). A pointer drag does not start a text
  selection. Width stops at the min and max. Keyboard (and pointer up) fire
  an optional commit so the parent can skip React state until the gesture
  ends.
- **`src/components/app/header.tsx`**, rendered in jsdom: the title bar always
  has a Hide/Show conversations control, pads for traffic lights on desktop,
  keeps the toggle next to the traffic lights when the list closes, sizes the
  leading cluster from `--zwai-sidebar-width` while the list is open, keeps
  the named list actions within that cluster, is marked as window chrome so
  a double-click can zoom, and a conversation in a project prefixes the title
  with the project name on the same line — which directory the tools are
  pointed at is otherwise invisible. The model name is not repeated here; it
  lives on the composer. A running turn counts from `status.started_at`
  (hours included); a missing start time is `Working` with no invented 1s.
  `awaiting_answer` is **Your turn** with `ask-mark`, not Waiting / Working;
  `awaiting_continue` stays Waiting. Conversation width, developer view, who
  else is connected, theme and language live in the sidebar app menu, not on
  this bar.
  Shell browser tests check the full-width title bar, title inset, stable
  toggle positions and panel tabs below the bar. The macOS desktop branch
  stays at 46px, with the title and controls centered across the full height.
  The browser and Windows branches follow UI font size.
- **`src/lib/settings-persist.ts`**: edits coalesce into one `PUT` after
  400ms; `flush` writes immediately; a failed write does not block the next.
  Only changed sections are submitted; a changed `ui` section carries normalized
  locale, font, size, column width and palette. Swarm/provider edits omit
  unchanged timeout fields. Each serialized write computes its delta when it
  runs, so queued edits and reverts survive. Failure keeps the previous baseline;
  success records the submitted local draft rather than unrelated phone values
  returned by the server.
- **`src/lib/appearance.ts`**: chrome tokens (`system`/`serif`/`mono`,
  `small`/`medium`/`large`, `comfortable`/`full`, `zwai`/`fofa`) map to CSS variables and
  `data-*` attributes. Junk becomes the current defaults. A `localStorage`
  cache paints the first frame; `GET /api/meta` is the source of truth.
  `toggleContentWidth` is the app-menu / ⌘K flip. `--content-gutter`
  shrinks in `full` so the column sits against the sidebars. UI size
  writes `--chrome-font-size` and the directory density tokens
  (`src/lib/chrome-density.ts`); content size writes `--ui-font-size`
  (`ui` follows chrome) and must not change row height. Code size writes `--code-font-size`.
  `palette` writes `data-palette` so `styles/palettes.css` can swap the FOFA token sheet
  (DESIGN 7.2 / fofa.info: page matches the list, cyan `--primary`, blue
  `--brand-from`, composer `[data-composer-box]` gets the official search rim).
  `beginThemeRepaint` holds colour transitions off for the two frames a
  theme or light/dark switch repaints in, so the sheet never paints half
  old tokens and half new; a test environment without `requestAnimationFrame`
  clears the flag immediately instead of leaving transitions off.
- **`src/components/app/theme-cards.tsx`**, rendered in jsdom: Settings →
  General paints System / Light / Dark preview cards and a Color theme
  menu (ZWAI / FOFA). The cards restyle with the named set.
- **`src/lib/chrome-type.ts`**: the shared chrome-size regular class for window
  chrome (sidebar, Settings, title bar, composer controls), plus the
  muted opaque chip (`composerPinClass`) for goal / plan / wait above
  the composer so transcript lines cannot show through. Content type includes `--ui-font-size` so it beats
  Textarea `text-sm`.
- **`src/components/app/settings-dialog.tsx`**, rendered in jsdom: Settings
  is a full-page sheet (`h-dvh`) with **Back to app**, a labelled search
  box, and a left rail of tabs. Opening the sheet lands on **General**
  unless the caller passed `initialSection` (the model picker uses Models).
  The dialog title is screen-reader only —
  the visible page heading is the section name (General, Models, …). There
  is no Save/Cancel: edits debounce into
  `PUT /api/settings` and **Back to app** flushes. Reopening waits for previous
  writes before loading and seeding a fresh draft; a stale earlier-open response
  cannot replace that draft.
  Searching a Swarm-only word jumps to that
  section and hides Models. The Personality tab writes personal preferences
  into `personality.instructions`. The Swarm tab exposes compact keep-messages
  and the auto-compact token budget. It does not show the progress pulse,
  stream coalesce, context-character budget, output reserve, goal compact
  percent or schedule ticker, and search for those names does not open Swarm. The selected page is a `tabpanel` switch
  (not Radix `TabsContent`, which hid every pane after settings loaded).
  Every page scrolls with `overflow-auto` and
  bottom padding, so an outline at the
  end of the tab (Add a provider) is not clipped. `overflow-y-auto` is
  rejected because it would leave the shared `overflow-hidden` in place.
  With `trafficInset`, an `h-12` `data-drag-region` strip sits above the
  rail so **Back to app** is not a descendant of that chrome (macOS
  traffic lights live there); a browser sheet has no strip. The sheet is
  `modal={false}` so Radix does not `aria-hide` the conversation underneath.
  A failed write toasts and keeps the sheet open.
- **`src/components/app/settings-remote.tsx`**, rendered in jsdom: Phone
  settings do not show a pairing QR or call the offer API; a stored host
  token is never echoed. **Keep this computer awake** stays hidden while
  phone connection is off, and defaults on and toggles `remote.keep_awake`
  once connection is enabled. An empty bound-phone list stays hidden while
  connection is off; a saved binding stays listed and can be revoked. A binding with a reported model paints that line, not
  a bare fingerprint.
  `src/lib/remote-binding.ts` is the title / last-seen join.
- **`src/store/settings-sheet.ts`**: sidebar / ⌘, / ⌘K open General;
  a provider shortcut opens Models.
- **`src/store/toasts.ts`**: same-id replace, a cap of 4, `toastError` as
  the settings failure helper.
- **`src/components/app/settings-field.tsx`**, rendered in jsdom: a row
  puts the label left of the control; a query hides non-matching rows;
  a section with no remaining rows is omitted. Title and hint share
  chrome type (`--chrome-font-size` / `font-normal`; color is the hierarchy).
  Menus hug their value (`w-auto`, `bg-background`, same chrome type). The
  page column is centered (`max-w-3xl mx-auto`, `gap-8`).
- **`src/lib/file-tree.ts`**: a flat workspace listing becomes a nested tree
  (missing parents are synthesised), filtering keeps ancestors, collapse hides
  children unless a query is forcing matches open, and a unique directory
  chain starts expanded while a repository-shaped root stays collapsed.
  Keyboard actions are pure: arrows move, Right expands, Left collapses or
  walks to the parent, Enter opens a file.
- **`src/components/app/files-tab.tsx`**, rendered in jsdom: the filter is
  labelled, a repository listing starts collapsed, clicking a folder asks for
  that directory and shows every child once the complete listing arrives, a
  server search stays empty until its result arrives, download/delete
  stay off directory rows, deleting a file asks first, and the tree takes
  arrow keys.
- **`src/lib/agent-failure.test.ts`** checks exact worker watchdog identity and
  duration, known worker iteration and provider stream-idle limits, the exact
  output-budget error, and absence of speculative settings
  links for generic deadlines, cancellation, another worker's timeout or unknown
  errors. **`src/components/app/agent-failure.test.tsx`** checks the visible cause
  entry, the error card outside the log scroller, bounded scrolling for a long
  error, localized missing-reason text, and opening the exact Swarm input without
  arming a manager retry, plus the Models entry without a guessed provider.
  **`src/lib/transcript-failure.test.ts`** checks live and
  replayed parent-failure origin, preservation of an independent worker error,
  clearing stale causes on resume, and existing cleanup/human-stop semantics.
- **`src/components/app/panel.tsx`**, rendered in jsdom: opening a sub-agent
  puts the back row *beside* the scroller, not sticky on top of it — dragging
  the transcript must not paint through the back button. The worker log
  lands at the latest line, re-pins when switching workers, follows tokens
  at the live edge, and a wheel-up leaves the viewport put until Jump to
  latest. A prompt control opens the worker's recorded instruction and is
  absent when the event only stored the role name. The roster shows the
  `agent_id` `resume_agent` takes, not a `#n` badge. Two workers that share a
  role still show an id that is not that role plus a number. The list opens
  newest-activity first. Created, last update, and the name on the row each
  reverse; a worker with no timestamp stays last; running and finished stay
  in their sections (`src/lib/agent-roster-sort.ts`). The resize strip sits above that chrome (`z-20`) and the arrow
  keys still change the width. A pointer drag on the strip must not start a
  text selection. The Files pane is a flex column (`overflow-hidden`) so the
  filter stays put while the tree scrolls. Inactive Files/Agents panes are
  `hidden` when Memory is selected, and the active pane is an opaque
  `bg-card` so a leaked flex sibling cannot paint through the skill list.
- **`src/lib/selection.ts`**: while a gesture holds the pointer, existing
  ranges are cleared and `selectstart` is cancelled, then the previous
  `user-select` is restored. Dragging a panel over a transcript is a selection
  as far as the browser is concerned.
- **Terminal quoting (`F-180` / `C-011`)**: `src/lib/terminal.test.ts`
  checks source-context formatting without inventing commands, exit status or
  a later working directory. `src/components/app/terminal-session.test.tsx`
  exercises xterm selections and ready metadata through the rendered component;
  `selection-menu.test.tsx` covers the shared Add to chat menu, reading a
  selection only when spoken output is ready, and translating an English
  selection while the interface is Chinese. `src/lib/selection-language.test.ts`
  separates that English check from other writing systems. Terminal quotes
  retain their client tab/source target and initial-directory/shell context
  inside the existing quote text, including across draft save and refresh.
  Browser E2E evidence does not establish native WebView acceptance.
- **Terminal appearance (`F-110` / `F-170`)**:
  `src/components/app/terminal-session.test.tsx` checks live light/dark and
  named-palette updates, hidden tabs, observer disposal and unchanged terminal
  and socket identities. `src/lib/system-theme.test.tsx` covers OS theme
  subscriptions, fixed preferences and cleanup. `e2e/terminal-theme.spec.ts`
  checks actual xterm colours and retained shell output through theme changes,
  including runtime OS colour-scheme changes in System mode.
- **`src/lib/titlebar.ts`**: a double-click on the desktop title bar (not on a
  button in it) sends `wails:drag:doubleclick` so the native window zooms; a
  browser has no bridge and the click is left alone. Dragging is native and is
  not this module.
- **`src/lib/slash.ts`** and **`src/components/app/slash-menu.tsx`**: `/` as a
  token (start of the box, after whitespace, or after CJK — no space yet)
  is a menu; a space after the name makes it a submit. `foo/bar` and
  `https://` are not a menu. A known command name followed by a non-ASCII
  token is a submit too, so a CJK objective glued to `/goal` is not a user
  message, and a fullwidth `／` or IME punctuation `、` is still a slash
  (the composer rewrites those to `/`). `/plan` is in the same catalog.
  Picking a command that needs an argument completes `/name ` in the box
  and keeps the textarea focused (menu `mousedown` is cancelled so the
  click cannot steal the caret); wiping the token is not a pick.
  Filtering is
  prefix-or-contains, compact's hint is a percentage (hidden when used is 0),
  and unknown names are not commands. The menu is a listbox; the textarea
  owns the keys. A paired phone composer lists goal, plan and image from Add
  and from a typed slash, including after draft text. A leading command pick
  preserves the draft as its argument. Direct chat lists image for an authorized
  source and tests its request and result through a real menu pick. See
  `mobile/src/lib/composer-commands.test.ts`, `mobile/src/components/composer-slash.test.tsx`,
  `mobile/e2e/composer-commands.spec.ts`, `mobile/e2e/direct-image-generation.spec.ts`
  and `mobile/e2e/ios-composer-commands.swift`.
- **`src/lib/stream.ts`**, against a fake `EventSource`: every kind the server
  sends is subscribed to (including `goal_session`), a review that lands after
  `done` is delivered, the event name wins over a disagreeing payload, and a
  connection that dropped on its own is not reported as a failure. The first of
  those is a regression test: a kind missing from the list is stored, traceable,
  and invisible until the page is reloaded. Live session fold depends on this —
  a `goal_session` that only exists in the database looks like a TurnFooter
  until refresh.
- **`src/store/projects.ts`**, against a fake API: a project deleted elsewhere
  stops being selected, a slow memory response for a project that is
  no longer open is ignored (one project's notes under another's name is worse
  than none), a refused create or edit reaches the dialog so it can show the
  message against the field that caused it, and a memory reload copies the skill
  index onto the project so the Memory tab updates without a second listing. A
  tidy click folds overlapping skills, copies the new index onto the project,
  and keeps the tidy card when the same project's memory is re-read (a catalog
  tidy records `memory_review`, which would otherwise wipe the result). The
  card is per project: a slow tidy does not paint onto the project now open,
  opening the project that was tidied shows the in-flight progress or the
  finished report, a failed tidy stays on the project that asked, a memory
  read that started during the tidy does not put the pre-tidy list back, and
  dismissing the card or deleting the project does not bring it back.
- **`src/components/app/project-dialog.tsx`**, rendered in jsdom: a rejected
  working directory is shown under that field and the dialog stays open, a
  generic save failure toasts (× dismisses it), a
  nameless project cannot be created, the instruction textarea uses the same
  `border-input` chrome as a one-line field, and the memory switch is disabled
  when the install has memory off.
- **`src/components/app/project-list.tsx`** and
  **`src/components/app/delete-project-dialog.tsx`**: the folder is not
  pressed (the open topic is `aria-current`), each row's menu is named after
  its project, a hover control on the row starts a conversation in that
  project (named after it, so it cannot collide with the list's New
  conversation), conversations nest under an expanded folder whose glyph
  is an open directory (closed when collapsed), a running topic's progress
  sits in that icon column (and stays there after switching away; a
  collapsed folder that still has a live turn keeps the progress on the
  directory glyph, clipped so the breathe animation cannot smear the
  icon), skills are opened from the row menu rather than
  listed under the name, the section does not add a second horizontal gutter
  on top of the sidebar scrollport, a sixth topic (or one idle longer than
  a week) sits behind **Show more**, dropping a project row on another reports
  the new id order (title drag, no grip), a name click still selects when a
  dragstart races it, and the delete dialog says that the conversations and
  the memory go too while the user's own directory does not.
- **`src/components/app/confirm-delete-dialog.tsx`**, rendered in jsdom: Cancel
  leaves the thing in place; the destructive button is the only path that
  fires onConfirm; a closed dialog is not in the document.
- **`src/components/app/memory-panel.tsx`**, rendered in jsdom: notes and their
  budget are shown, **Save notes** is absent until the draft differs from what
  is stored and leaves again after a save or a revert, a failed save stays on
  screen, a skill's body is fetched only when it is opened, a skill named by
  the sidebar is opened and fetched on arrival, an opened body stays inside
  its card (overflow clipped, the next skill still follows it in the list)
  rather than overlaying Files, notes that arrive from a
  review are adopted unless the user is mid-edit — in which case a conflict
  banner keeps what they typed and offers Reload — and a write that landed
  while the tab was closed is a badge, not a silent panel. Deleting a skill
  asks first. **Copy** writes that skill into another project (a new name is
  optional); **Copy all skills** appears when there is more than one. With
  nowhere else to put it, the dialog says to create a project. A copy shows
  where it came from. **Update** pulls when the source moved and this copy
  did not; when both changed it asks before replacing the local text.
  **Tidy skills** sits on the Skills heading. While the model
  runs, the bar is an estimate that stays under full and the assistant prose
  scrolls in a short box; then a report of merged / deleted / created /
  patched names plus counts. A model that kept the catalog still shows the zeros.
- **`src/components/app/skill-tidy-card.tsx`** and **`src/lib/skill-tidy.ts`**:
  the bar is `tidyEstimateRatio` (capped until the POST returns) and the
  stream box is height-capped; the finished card lists what was merged,
  deleted, created and patched; dismiss clears it.

## End-to-end tests

```bash
cd frontend
npx playwright install chromium   # once
npm run e2e
npx playwright test --headed      # watch it happen
npx playwright test e2e/shell.spec.ts -g "settings"
```

The message-history spec seeds a private conversation in that server's
SQLite database with a gap of more than 200 tool and reasoning events.
It checks one visible message per upward page in both transcript modes,
lazy expansion with retry, and independent worker-log requests.

Playwright starts the real server itself (`go run ./cmd/zwai web --mock --no-open`),
so a run exercises the whole stack: gin, the engine, SQLite, SSE and the built
front end. The launcher writes `product.mode: local` into that run's data
directory before start, because a fresh file is FOFA and would hide the Models
tab the existing specs open. `ZWAI_E2E_FOFA=1` skips that seed and runs
`e2e/product-mode.spec.ts` only. Go harnesses that edit models set the same
local value in memory; `config.Default` stays FOFA.

Concurrent Playwright commands must isolate all three resources: server port
(`ZWAI_E2E_PORT`), application data (`ZWAI_E2E_DATA_DIR`) and artifacts
(`--output`). Separate ports and databases still leave shared output cleanup
able to delete another run's trace, network or ZIP files. For two independent
runs, use distinct paths and ports, for example in separate terminals:

```bash
cd frontend
ZWAI_E2E_PORT=18860 ZWAI_E2E_DATA_DIR=.e2e-data-default npm run e2e -- --output=test-results/default --retries=0
ZWAI_E2E_PORT=18861 ZWAI_E2E_DATA_DIR=.e2e-data-ownership ZWAI_E2E_SCHEDULE_WORKER_OWNERSHIP=1 npm run e2e -- --output=test-results/ownership --retries=0
```

Vite preview serves its build directory directly. Do not run `npm run build`
against that directory during a phone E2E run: Vite removes `dist/index.html`
before writing the new bundle, so navigation can reach an empty document before
the application mounts. Separate concurrent source/build copies as well, or run
the build and browser suite serially. Preserve startup evidence before blaming
an absent UI element on its business logic.

Keep the first failure log and its available artifacts. Inspect whether a
failure is a business assertion or an artifact/teardown error such as `ENOENT`
for a trace, network file or ZIP; do not relabel an assertion failure as an
environment problem. After correcting shared resources, rerun the complete
affected suite with isolated output and retain that separate result. A retry
turning green alone neither explains the first failure nor accepts that run.

**The data directory is deleted before the server starts**, so every run is a
first install. This matters: a config file written by an earlier run has already
been normalized, which once hid a crash that only happened on a fresh one. The
wipe is part of the `webServer.command` rather than a `globalSetup` hook, because
Playwright starts the web server first and a hook would delete the directory the
server had already opened. For the same reason the suite does not reuse a server
that is already listening on the port. `ZWAI_MOCK_WORKER_DELAY_MS=1500` holds
each mock worker before its first tool call so `wait_agents` stays pending
long enough for Steer; unit tests leave it unset.

| spec | covers |
|---|---|
| `e2e/agent-failure.spec.ts` | replayed failure details remain visible outside a long worker log; the exact watchdog setting receives focus, saves and survives reload; an ambiguous provider deadline has no guessed repair link, and a parent-turn failure keeps its origin and cause after replay |
| `e2e/agent-roster.spec.ts` | Agents opens on last update, newest first; Name flips between Z to A and A to Z and the rows follow the label; Created flips between oldest and newest |
| `e2e/worker-roster-history.spec.ts` | opt-in loopback model adapter: a later turn queries an existing finished worker, emits no new spawn call/event, survives reload and exposes its Trace |
| `e2e/work-fold.spec.ts` | live work renders inline on one timeline without an outer activity header, streaming thoughts open and collapsing smoothly when superseded; completed process details open from the elapsed-time row |
| `e2e/conversation.spec.ts` | a full swarm turn, user-mode live work rendered inline on one timeline (`MarqueeText` shimmer on live thoughts and `live-activity` gaps, then folded under elapsed time on completion), a live status line marked as sweeping while the turn runs, opening a sub-agent (back control beside the scroller, not sticky on it; system prompt from the chrome; log at the live edge; a collapsed `write` opens to the file body, not `Updated file`), a generated sidebar title from the opening message (not the raw request, not a transcript row), a chart in the scripted answer with Chart/Table tabs (reload returns to the home page with nothing selected; reopening the row replays the chart), scrolling up mid-stream leaving the viewport put and a jump-to-latest control returning to the live edge (developer view, so spawn rows exist to overflow), switching conversations landing at the latest turn rather than the top of the history (latest jump-rail tick current), context carried across turns, jumping to an earlier user message from the left rail (latest tick current while idle at the live edge), Enter while `wait_agents` is pending queuing a follow-up until the turn finishes, the corner button swapping from Stop to Send once that draft is typed and the click queueing without leaving Working, **Steer** on that queued row injecting and emptying the tray, **Steer** after Stop starting that leftover row as the next user turn, pulling a queued row into the composer and Enter queueing that edit at the back of the FIFO, a pencil on unread steering doing the same, **Steer** (⌘Enter while `wait_agents` is pending) pinning unread steering under the working line with Interrupt and Delete, retracting an unread steer so the turn stays Working, Interrupt aborting the current tool without cancelling the turn, **Stop** while a tool is in flight leaving no spinner next to the interrupted banner, hovering a user request or the last finished answer fading in the reserved event clock without a layout jump, copying or editing a sent message in place so Send restarts from that bubble and clears everything below, file upload appearing in the Files panel with the user bubble naming `uploads/brief.txt`, collapsing a workspace directory in Files and filtering to a nested file, dropping a file and an image onto the composer (unchanged composer during drag, then a workspace chip vs a vision thumb), the turn id on the Trace summary with the event log folded until Full log, an IME-confirming Enter leaving the draft in the box, the manager tool-round cap pausing for Continue/Stop instead of dumping eino's iteration error, and that pause opening Settings → Swarm focused on Manager tool rounds, and switching the catalog model from a grouped searchable picker (Refresh models / Edit providers) so a reload still sends that name, and the composer context ring plus Trace usage after a turn (reload keeps the ring; the snapshot never lands as a transcript row), `/` listing goal, plan and compact without a 0% hint on an empty chat, pinning a standing objective, starting it from the banner without a human message, editing it in place, compacting without rewriting user bubbles (a labelled disclosure expands the briefing inline), auto-compacting at a low token budget with a secondary compressed status and the same briefing control, a scripted run hiding its completed goal strip while preserving the completion notice, and a one-round ReAct slice leaving a standing objective running until completion instead of pausing it as two Worked-for sessions, `/plan` (`e2e/plan.spec.ts`) showing a Planning banner and an `ask_user` form above the composer, with retry and draft preservation, then a read-only question and answer outside the process disclosure (**Your answer needed**, still `border-ask`, no ring or ping on the card; **Your turn** on the title bar with a pinging `ask-mark`; a numbered choice then Submit continues the same turn), then Implement remounting work and leaving planning |
| `e2e/quotes.spec.ts` | Editable annotations, Add to chat during streaming, and literal tags in the quote and request after reload. The `quoted-payload` TLC cases cover cross-role nesting, partial framing and escape collisions. Both clients exercise the shared codec; `TestTitleKeepsLiteralTagsInTheirOwnBlock` and `TestSideChatPreviewStartsAtTheRequestWithoutAnOrphanedCloser` check Go extraction and bounded SQL projection. |
| `e2e/terminal-quotes.spec.ts` | selecting real integrated-terminal text, using the shared Add to chat action, preserving its source context in the current composer draft across refresh, and submitting that reference separately from the user request |
| `e2e/skill-copy.spec.ts` | a skill copied from one project into another stays on its own file: the copy names where it came from, **Update** brings a later source change across, **Cancel** keeps a local edit when both sides changed, **Replace with source** then takes the source text, and the source file does not gain the local edit |
| `e2e/library-skills.spec.ts` | a conversation outside a project adds a skill under Shared skills (no Notes); the test identifies that skill from this turn's `memory_review` trace even when other reviews write at the same time, then Copy puts it into a project whose origin says it came from the shared skill library |
| `e2e/projects.spec.ts` | a project created from the sidebar, a conversation started from the project row that says so with the project name following the conversation title on one line, the review named in the transcript without opening a tab, **View skills** on the project menu opening the Memory tab with that skill expanded and in view (body inside its card, not over Files), the notes in the panel without a reload, the review in the same Full log as the turn, a second conversation starting with the first one's memory, a hand-edited note surviving a reload (Save notes absent until the draft changes), a deleted project taking its conversations with it after a confirm, the Memory tab not leaving a blank Agents pane above the notes or clipping Skills off the window or painting inactive Files beside Memory, Review now saying when there is nothing to review, Tidy skills saying when the catalog is empty (counts, no fake model review) and asking the model when a skill is already there (scan/review, then a reviewed report with a non-zero scanned count), hovering a project row revealing a new-conversation control that starts one in that project rather than Conversations (the folder is not pressed; the open topic is `aria-current`; the folder glyph is open when expanded and closed when collapsed; a running conversation's progress sits in that same icon column; topic names sit under the project name; there is no drag-grip glyph), pinning a project topic to the top across reload, dragging a project pinning that order across reload, a sixth topic in the folder sitting behind **Show more** until it is opened, and a running conversation keeping its sidebar progress after switching to a new conversation (an explicit folder collapse keeps a clipped breathe-dot on the glyph, not a smear) |
| `e2e/markdown.spec.ts` | the scripted answer paints a tagged `go` fence (Copy code + syntax colour), `$n$` as KaTeX, a GFM table that stays inside the conversation column (not under the side panel), and a heading rendered as a heading while the turn is still Working |
| `e2e/goal-resume.spec.ts` | `/goal` on the mock provider completes, hides its composer strip and retains the history completion notice without clearing persisted goal/completion fields; reload and reopening keep that state, and setting a new goal displays the strip again |
| `e2e/schedules.spec.ts` | Scheduled reuses the Conversations sidebar and shows the task table. The offline engine verifies task creation, title and run identity, immediate navigation, pause and resume, editing and confirmed deletion with preserved history and files. Also covers legacy result lookup, destination edits, read-only completed tasks, engine time zone, keyboard behavior, light/dark and narrow layouts. |
| `e2e/remote.spec.ts` | Settings → Phone hides the configured server, self-hosted editor, Hub URL, Host Token, connection sign-in, computer name, config-path footer, pairing QR, and keep-awake while phone connection is off. An empty bound-phone list stays hidden then too. A stubbed binding paints the reported model and last-connected, not a bare fingerprint, and can still be revoked. |
| `mobile/e2e/goal-completion.spec.ts` | English/Chinese phone path hides the goal strip and shows one completion notice. Verified completion exposes the stored result reference live and after reopening. Ordinary completions retain the one-line notice |
| `mobile/e2e/scan.spec.ts` | Capacitor shell Scan QR opens a live viewfinder (four corners, a beam whose `scan-beam` animation is running, a fake-camera preview); junk paste errors; a syntactically valid URI uses the same bind path; a saved ticket shows host chips and Connecting, then a muted offline path icon with a disconnected title and Retry when the host is unreachable; Add a PC is a sheet |
| `e2e/clients.spec.ts` | a legacy enable request and saved Clients tab leave the app on Projects without surfacing local task data |
| `e2e/output-budget.spec.ts` | an output-budget error links to Settings → Swarm and focuses Max completion tokens. Retry is visible on the failed turn, disabled while Settings is open, and posts that turn id to `/retry` when Settings closes. A refused retry leaves the error card |
| `e2e/composer-paste.spec.ts` | a trusted paste into an empty composer lands once, and a second paste appends instead of doubling each insert |
| `e2e/settings.spec.ts` | Settings sheet: tool catalogue on a never-saved config, round-trip through the config file, per-note memory cap, personality, pinning a title-generation model, discovering models into the default dropdown, a failed listing toasting over the open provider, switching a provider off so it leaves the composer list while the open conversation keeps that name (switching it back lists it again), **Back to app** on a short window when Swarm is long, the Add-a-provider outline inside the Models scrollport, semantic search off by default, no Clients tab or config-path footer, Color theme / font / conversation width, directory rows tracking UI size not conversation size, chrome language switching (restored to English) |
| `e2e/shell.spec.ts` | launch with an existing conversation stays on the home page (no row selected, no transcript), keyboard shortcuts (including hiding the conversation list, `⌘F` find in the conversation, and `⌘J` / the title-bar terminal opening a PTY in the conversation workspace — and in a project's working directory when the conversation belongs to one), dragging the conversation list and the side panel without selecting transcript text (the list width is remembered across reload and the title-bar leading cluster tracks it), the composer sitting on the transcript with a fade instead of a dock hairline (pins and the box share one slab; the join sits on that plate), Projects and Conversations sharing one left gutter (conversation titles in the icon column), collapsing Conversations so its rows stay hidden across reload, the Conversations header icon starting a conversation outside a project, an external link opening a new window instead of replacing the app, ⌘K finding a conversation by words in its body, theme switching persisted, the app-menu width control filling the pane in wide mode and restoring the reading column (also persisted), renaming a conversation and deleting it after a confirm, and dragging a Conversations row pinning that order across reload |

E2E tests run against `frontend/dist`. Playwright starts
`go run ./cmd/zwai web --mock --no-open`, which rebuilds that bundle when the
TypeScript sources changed; `make e2e` still runs `go generate ./frontend`
first so the server is not stuck on a cold Vite build inside the 180s
webServer timeout. If you invoke `npx playwright test` directly, a stale
`dist/` is rebuilt on server start.

The progress pulse has no positive E2E assertion on purpose: even with the
worker pause, a scripted turn usually finishes near the 5-second default
interval, so a test that waited for a pulse would pass or fail on timing. The
suite checks that a submitted turn immediately has a spinning response line and
that a finished turn leaves no pulse behind — the
regression that actually bites is an unhandled event kind landing in the
timeline as a raw row, or the heartbeat outliving the answer. That pulses reach
a client at all is verified in the engine and reducer tests.

## Manual checks that no automated test replaces

- **The desktop window**: run the isolated native case above in `ci-macOS`.
  Check that the window
  opens, the UI loads, a turn runs, an upload opens a native file dialog, and
  "Show in Finder" works. A link in the transcript must open the system
  browser, not replace the window. The Dock / taskbar should show the rounded
  app mark at the same size as a bundled `.app`, not a square canvas, not a
  full-bleed tile, and not the generic Unix-exec glyph.
  For a reported checkout startup failure, run the reported command from the
  exact source/dirty-content-identified guest copy under the isolated lifecycle
  above. Retain its startup/build output and observe the window plus a completed
  offline turn from that launch; a different snapshot or separately launched
  `.app` is not acceptance of the reported command. Keep the original host
  checkout's source and served-asset checks read-only.
  Double-click the title bar: the window should zoom,
  then restore on the next double-click. On macOS the traffic lights and the
  sidebar toggle must share one center line in the compact title bar. The
  toggle stays beside the lights when the list closes, and inspector tabs
  start below the title bar. Opening Settings, **Back to app** must sit on the
  row under the lights, not in the drag strip. On macOS, the first desktop
  launch may prompt for Local Network access (LAN model endpoints); denying
  it looks like `no route to host` while Terminal curl still works. ⌘Q should return the shell promptly without
  `Window #1 not found` warnings. Wails cannot be driven by these tests.
- **Windows caption colour**: in a Windows 11 guest, hold the OS theme fixed,
  open the desktop client and switch the application between light and dark via
  its menu. Compare a flat part of the native caption with the conversation
  sidebar in each screenshot. Check that the native title, minimize,
  maximize and close controls remain legible and in place. The caption follows
  the rendered sidebar colour, including palette changes. Windows high
  contrast uses the system caption colour.
- **CJK IME**: leftover Latin confirmed with Enter must stay in the composer;
  the next Enter sends. The desktop window is WebKit, which fires
  `compositionend` before that key — Chromium unit tests cannot replace a real
  input method.
- **A real model**: the offline provider proves the plumbing, not that a prompt
  works. Run one real conversation before shipping a change to the manager
  prompt or the toolset.
- **A UI change**: look at it, in both light and dark, before and while a turn
  runs. The panel, the transcript and the composer all change shape mid-turn.
- **Turn boundaries**: `frontend/src/components/app/transcript-session.test.tsx`
  and `frontend/e2e/schedules.spec.ts` check finished desktop sessions;
  `mobile/src/lib/transcript.test.ts`, `mobile/src/lib/session.test.ts`,
  `mobile/src/components/thread-blocks.test.tsx`, and
  `mobile/e2e/walkthrough.spec.ts` check host completion timestamps across
  hidden scheduled input and history paging (Issue #59).
- **The phone apps**: `make mobile-ios` / `make mobile-android`. Scan QR opens
  a live viewfinder (frame, sweeping beam, chime) on the pairing QR from
  Settings → Phone. Paste is the same URI when the camera is missing. After bind, a live turn (or the last thread this phone opened)
  opens; a later launch with saved tickets shows host chips and a connecting
  skeleton, not the scan form. Selecting another host chip stays on that PC's
  inbox even when it has a live or last conversation. Otherwise the inbox is the compact screen on the same conversation
  bus (send / follow-up / steer / stop / ask); the paired conversation's file
  tree and previews use read-only Pairlink RPC, while full Settings, PTY and Trace
  stay on the PC. Paired phones also expose separate PC timeout controls. Official
  clients default to the Gateway for account login; an anonymous pairing URI
  carries its Hub address, and another server remains an optional override.
  Simulators: iOS can use a loopback hub; Android needs `adb reverse` onto
  that same hub port. `mobile/ios/App/AppUITests/BindFlowTests.swift` pastes
  the offer from `simctl pbcopy`, taps Back if a thread already opened, asserts
  `path=` plus the seed conversation, and Starts a thread. Its separate native
  menu test opens local chat through a saved or dummy loopback model, taps Menu,
  and verifies that iOS shows a version without Android's Check for updates.
  The command is in `mobile/README.md`; this closes the native acceptance gap
  that browser E2E and a successful simulator launch alone cannot cover.
  Android is the debug
  APK plus `adb reverse`, or `make mobile-android-release` for the release
  APK/AAB in `bin/`. Neither is in `make check`.

## When a turn misbehaves

Reproduce it, then read it:

```bash
zwai trace <turn-id>          # the timeline plus every model call
zwai trace <turn-id> --full    # untruncated text
zwai tui                       # interactive client of the same engine
zwai tui --goal "..."          # standing objective; starts immediately
zwai tui --task "..."          # one stored turn; this process can exit when it settles
```

Raise `log.level` to `debug` in the config for one line per HTTP request and per
event-stream decision. If a turn is slow, the model-call table at the end of
`zwai trace` usually shows why: `input_msgs` growing, billed tokens climbing,
or one call eating the wall clock.

## Adding tests

- New Go code needs unit tests with it, in the same package, above 90% of the new
  statements. If a function cannot be tested, split it until the untestable part
  is a two-line wrapper.
- A new endpoint needs a test for its success path **and** its refusals — a `404`
  for an unknown conversation, a `409` when busy, a rejected path traversal.
- A new event kind needs a reducer test, and usually an assertion in
  `TestNotifyKindsAreStableAcrossTheWire`: the names travel over the network and
  are stored in the database, so renaming one breaks replay of old conversations.
  Scheduled-task kinds (`schedule`, `schedule_fired`, `schedule_skipped`,
  `schedule_report`, `schedule_cancelled`) live in that table and in
  `frontend/src/lib/stream.test.ts` `wireKinds`.
- A new user-visible flow needs an E2E test. If it cannot be driven in the
  browser, it probably cannot be driven by a user either.
# Documentation structure

`make docs-check` checks required documents, feature and contract IDs,
cross-references, evidence paths, and links in the current snapshots. It is
part of `make check`; semantic correctness still requires review against
current entry points and tests. The README is the entry. Day-to-day use is
in [docs/USAGE.md](USAGE.md).

### iOS scene startup regression

Apps linked with the iOS 27 SDK require UIKit scene lifecycle adoption on
iOS 27. `mobile/ios-scene-lifecycle.test.ts` checks the single-scene manifest,
the existing storyboard's custom bridge, and registration in the actual App
target. These source checks do not accept native startup.

Scene adoption also needs the actual sign-in browser. Capacitor 7's default
fullscreen presenter creates a temporary window without a scene; iOS account
login selects its `popover` presenter to use the existing bridge instead.
`mobile/src/lib/gateway-login-launcher.test.ts` checks that SDK boundary and
retains the independent web and Android paths. Run
`mobile/e2e/ios-gateway-account.swift`'s
`testNativeAccountReviewModelAndOwnedPCFlow` in the existing loopback account
fixture with the final IPA public bytes. It must display and operate the real
Browser sheet, including sign-in, review isolation, authorization and return;
launching the app or receiving a successful browser-open acknowledgement alone
does not verify presentation.

In a fresh LOCAL app container,
`testNativeLocalWelcomeStartsAuthorizationWithOneTap` checks that one welcome
tap opens the actual Browser sheet, then verifies the review status is visible
on the welcome page after closing the sheet.

Use `mobile/scripts/ios-layout-fixture.py` with
`IOS_LAYOUT_SCENARIO=ios-scene-lifecycle.swift`,
`IOS_LAYOUT_PRESERVE_PUBLIC=1`, `IOS_LAYOUT_PUBLIC=<identified public directory>`,
`IOS_LAYOUT_QUERY='/?mock=1&tick=0'`, and `IOS_LAYOUT_LOCALE=en`.
Run the packaged `AppUITests/BindFlowTests/testNativeSceneColdStartBackgroundReturnAndRelaunch`
on an owned iOS 27.2 simulator. It verifies visible PC controls and a real menu
action after cold launch, Home/background/activate, and terminate/relaunch,
retaining screenshots and accessibility trees. The same case can run on an
older supported iOS runtime. For the current fresh account homepage, create a
separate fixture with `IOS_LAYOUT_QUERY=/` and select
`testNativeSceneFreshAccountPageSurvivesBackgroundReturnAndRelaunch`.

For a native red/green comparison, freeze the same packaged public bytes and
XCTest source for both rounds; only the scene adoption changes. Retain the
original UIKit crash, build SDK, command, exit status, and result bundles.
Stop the owned app before the next round and shut down/delete only the owned
simulator on completion. These cases do not prove physical-device or TestFlight
delivery, or native URL/universal-link dispatch.

### iOS broken-pipe regression

Use the [phone simulator fixture](../mobile/README.md#simulators) to run
`testForegroundSurvivesBrokenPipe`. Verify that the original WebView displays
the `EPIPE` result after foregrounding and the `BrokenPipe` unified log
identifies the real `write` and the test caller on arm64.

### Phone composer bounds and iOS focus regression (C-017)

`mobile/e2e/walkthrough.spec.ts` checks the actual message/quote font size and
wait controls at 320, 375, and 402 CSS px. `mobile/e2e/composer-layout.spec.ts`
checks the actual submit/steer bounds and sends long input from PC follow-up,
New chat, and direct model chat with long model names. It runs on Chromium
and iPhone WebKit; install both with `cd mobile && npx playwright install chromium webkit`
before `npm run e2e`. JSDOM cannot prove WebKit focus zoom.
The compact composer case verifies the Add-to-field and microphone-to-Stop
gaps, the lower Agents and Outputs entrances, and the model and thinking
sheets on a 320 CSS px viewport. The expanded composer shows the current
model name and a thinking icon with an accessible description, keeps the
model and thinking controls on the same row as the microphone, Send and Stop,
and restores focus, draft and caret after closing or choosing an
option. `testComposerFocusRevealsSettingsAndMovesThreadLinks` and
`testThinkingPickerReturnsToEditing` check that the software keyboard
returns without tapping the editor again, with the editor and actions above
it. Browser coverage also drives a viewport resize and pan so a keyboard
that shrinks the visual viewport without resizing the layout viewport still
keeps the composer visible. The `composer-focus` TLC group covers both
editors, including a cancelled foreign pointer and a release on a different
target. Run `mobile/e2e/composer-layout.spec.ts` on both browser profiles
and verify insertion at a saved quote caret after closing the Model sheet.
The live-stop case verifies one Stop and
retention of an unsent follow-up draft. The packaged XCTest
`testComposerFocusRevealsSettingsAndMovesThreadLinks` uses
`IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=streamed-agents&speech=local'` and
`IOS_LAYOUT_PHONE_MODE=local`. It drives the software keyboard, both settings
sheets, lower links and Stop with a draft.
`testModelPickerOpensFromKeyboardAfterFailedTurn` uses
`IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=model-response-error'` in Local mode.
It taps Model with the software keyboard open after a failed turn, chooses
another model, and checks that typing resumes and the choice stays selected.
Add `&pc-models=managed` to that fixture query for
`testManagedModelDetailsOpenFromKeyboard`. It taps the lock control, verifies
the model name and management message, and resumes typing after closing it.
The browser test also drives editor blur between the touch press and click,
then checks that canceled touches and outside taps dismiss the expanded editor.
`mobile/e2e/ask-answer.spec.ts` also checks the actual Other textarea font size
before typing and retaining a rejected answer. The Issue #104 regression first
observed 14 CSS px against the existing 16px focus boundary. Use
`IOS_LAYOUT_QUERY='/?mock=1&ask=1&askfail=1&tick=0'` and
`mobile/e2e/ios-ask-viewport.swift` in an isolated English native fixture for
`testAskChoicesRetainAnswerAndNativeViewportAcrossFocusAndRetry`. It records
actual App/main/Back bounds and PNG/AX evidence while focused, after keyboard
Done, after rejection and after successful retry; functional assertions alone
cannot accept layout. Keep the original cropped screenshots. Main-composer
acceptance does not cover a separate Ask editor, and browser CSS checks do not
replace this packaged native case. User pinch zoom remains enabled.
`mobile/e2e/ios-wait-layout.swift` drives the packaged Capacitor app: open a
parked wait, type, dismiss the keyboard, then check that Back is hittable at
its original vertical position and Run now remains inside the screen.
A second test checks the submission button after typing and actually submits
the draft without horizontal scrolling.
`testOlderPCClientTasksStayHidden` opens the packaged inbox against a host
that supplies a legacy Clients catalog. It checks that the ordinary inbox
conversation still opens and records the reached inbox screen. The matching
`mobile/e2e/composer-layout.spec.ts` case runs on Chromium and WebKit.

Use an isolated iPhone 17 / iOS 26 simulator; set `IOS_LAYOUT_SIMULATOR` to its
UDID (`xcrun simctl list devices`). The fixture script copies the current
native app into a new temporary directory and enables the existing offline
walkthrough there. It does not alter shipping assets, sign, or upload anything.
The keyboard accessory fallback coordinate is specific to that simulator.
The formal `mobile/ios/App/AppUITests/BindFlowTests.swift`
`testNativeIOSMenuHidesAndroidUpdateCheck` taps the last keyboard accessory
button and asserts that the keyboard disappears before opening the menu.
iOS 26 exposes its checkmark as `selected`, so looking for a literal `Done`
fails before the menu assertions; those version/update-entry assertions remain.
Run `inbox-intent` and `mobile/src/app.test.tsx` for phone reconnects. On an
initially idle PC, manually open a thread, verify its saved ID and return.
The replacement link must list the inbox without a watch or open request.
For phone Back, run the `back-dispatch` TLC cases, the phone hook and overlay
tests, `native-project.test.ts` and Android `:app:testDebugUnitTest`. Exercise
`FilePreviewControlsTest#transcriptFileLinkOpensTaskPreview` on the packaged
Android app: system Back returns preview → conversation → inbox, then exits.
For iOS set `IOS_LAYOUT_QUERY='/?mock=1&tick=150&history=streamed-agents'`
when creating the fixture and select these three native XCTests from
`mobile/e2e/ios-wait-layout.swift`: `testRightSwipeReturnsThroughAgentPages`,
`testCenterSwipeDismissesModelPickerBeforeThread` and
`testRightSwipeIgnoresShortVerticalAndUncommittedMotion` (each with
`-only-testing:AppUITests/BindFlowTests/<test-name>`).
The packaged app must return worker → Agents → conversation → inbox using both
swipe paths, keep the root open, and dismiss the model picker before its
conversation. Short, vertical, diagonal, opposite-direction and center swipes
ending early must not return. `testLegacyTurnPreviewsStayBrowsableBeforeJumping`
uses the compact legacy fixture below and verifies that the same long right
swipe moves the navigation strip instead of leaving the conversation. Browser
tests of the return hook do not prove recognition of a real iOS touch sequence.
With the same streamed-agents fixture, `testWorkerQuoteActionReturnsToParentDraft`
long-presses a child agent reply and taps the native-screen **Add to chat**
button, then checks the selected text in the parent draft.
`mobile/e2e/selection-actions.spec.ts` also exercises read-aloud and translation
in the worker log without leaving it or creating a quote until **Add to chat**.
For the hidden-history opening regression, use the dedicated
`mobile/e2e/ios-conversation-open.swift` case and disposable fixture described
under Phone conversation loading below. The opening must reach a visible
main-conversation item without an Earlier tap, including after Back/reopen.
For Issue #59, use `IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=turns'` and select
`AppUITests/BindFlowTests/testScheduledTurnBoundariesShowCompletionDates`.
It opens the seeded conversation inside the packaged app and checks both dated
results. The same fixture was installed in an isolated Android emulator as a
debug APK; its screen showed both dated dividers. These are native behavior
checks, not signed publication. On desktop, two turns against the offline mock
provider showed separate completion times in the native Wails window.

```bash
cd mobile
npm run build
npx cap copy ios
ios_layout_fixture="$(python3 scripts/ios-layout-fixture.py)"
xcodebuild -project "$ios_layout_fixture/mobile/ios/App/App.xcodeproj" \
  -scheme App -configuration Debug \
  -destination "platform=iOS Simulator,id=$IOS_LAYOUT_SIMULATOR" \
  -derivedDataPath "$ios_layout_fixture/DerivedData" CODE_SIGNING_ALLOWED=NO \
  -only-testing:AppUITests/BindFlowTests/testPhoneOutputPreview \
  -only-testing:AppUITests/BindFlowTests/testOlderPCClientTasksStayHidden \
  -only-testing:AppUITests/BindFlowTests/testQuoteActionBesideNativeSelectionMenu \
  -only-testing:AppUITests/BindFlowTests/testComposerStopsLiveTurn \
  -only-testing:AppUITests/BindFlowTests/testComposerSubmissionAfterTyping \
  -only-testing:AppUITests/BindFlowTests/testWaitLayoutAfterTyping \
  -parallel-testing-enabled NO -resultBundlePath "$ios_layout_fixture/layout.xcresult" test
```

Issue #40 was reproduced on the original 14px message editor after keyboard
dismissal: Run now ended at x=441 on a 402pt screen, and Back moved to y=-50.
The repair uses the existing `text-base` token for both message and quote editors;
manual pinch zoom is left available.

Issue #41's screenshot uses the older native model select. Replaying the
archived 0.1.15/build115 web assets in the disposable iOS fixture fails the
submission test: Send ends at x=434, and Follow-up at x=411, on a 402pt screen; tapping does
not clear the draft. This is the same focus zoom repaired by Issue #40, not a
second unreleased fix. Current source requires no additional layout changes;
the added tests preserve that evidence without changing the frozen v0.1.20 bundle.

## Unified release regression checks

`python3 -m unittest discover -s tools -p 'test_release_android_retained.py' -v`
runs the actual `github_platform` with temporary installer/ledger files and
substituted external commands. It first reproduces an accepted Android APK
being rebuilt, then verifies exact-byte reuse, every receipt identity/status,
missing/changed/non-file installers, malformed or missing ready receipts,
historical batch recovery, source drift and unchanged public-asset digest
retries. `tools/test_release_public_recovery.py` also runs actual `execute`
and `source_preflight` against a temporary bare Git remote and public tag:
a conflicting same-version batch must not fall back to a new APK build even
when the tag matches. The ordinary unaccepted pending build path remains covered. No test
builds an APK, installs it, contacts GitHub or uploads; actual device acceptance
and signature/upgrade checks remain separate.

The same suite regresses assigned-but-unpublished ancestor recovery with real
private Git repositories and a later pushed main, without precreating a tag.
It checks unchanged ledgers/State, complete direct and inherited scope evidence,
coordinated platform-list shrinking, deleted additional-scope records, invalid
allocations, retained native/State refusals and the actual `main` CLI's
existing `--source-dir --check` path with the Go command replaced by a recorder.
The first run must fail on the original latest-main gate before the fix.

`python3 -m unittest discover -s tools -p 'test_release_public_recovery.py'`
uses real temporary local Git remotes and an offline Apple adapter to reproduce
TestFlight-first publication without a GitHub tag. It checks frozen recovery
after main advances and from historical batches, exact source/build/train/IPA
receipts, both directions of group membership, review/expiry states, conflicting
tags, unchanged new-batch and native gates, and a second real release process
refused by the held publication lock. Retained first-public evidence permits
other platforms after iOS expiry or loss of the Apple client; malformed proof
never falls back to fresh queries. Legacy preflight is read-only, actual recovery
saves proof before even a failing upload, and iOS itself still checks current
installability. No test contacts Apple or publishes.

`python3 -m unittest discover -s tools -p 'test_release_ios_groups.py' -v`
uses a strict offline adapter that rejects both unsupported build-to-group GET
routes and combined app/build relationship filters. It checks the supported
single-build-filter collection, its later pages, all four configured groups in
both query directions, read-only checks versus actual success recording, and a
failed group read without a partial success/proof write. The first-public proof
stays schema 1; the existing recovery suite continues to reject incomplete old
proof and accepts retained evidence without an Apple client. A successful
preflight is not evidence of current installability or publication.

`tools/test_release_ios_compliance.py` verifies the authorized app declaration is retained in source, a new source/build passes read-only preflight without borrowing an old answer, both boolean classifications are accepted, and invalid values, missing/mismatched IPA declarations or conflicting exact receipts prevent publication. The preflight regression asserts no archive, upload or private receipt write occurs.

`make docs-check` includes `python3 -m unittest discover -s tools -p "test_*.py"`. `tools/test_release.py` uses temporary source/ledger/IPA fixtures and injected Apple/command adapters to verify independent platform failures, source/version/tag gates, daily availability counting and retained signed candidates, remote reviews absent from local ledgers, import caches not dirtying release source, no duplicate upload, compliance refusal and retained exact-build confirmations after config switches (including wrong-source and conflicting-record rejection), signature/profile/version validation, archive/export settings, review waits, extra batch platforms, and old iOS completion after a newer batch is public. `tools/test_audit_pending_batch.py` verifies that an extra platform needs an integrated main commit and does not rewrite phone Issue scope. `internal/release/safety_test.go` verifies immutable attachment digests and independent platform assets; run `go test -race -cover ./internal/release/...`. `tools/test_release_ios_versions.py` checks marketing-version reuse across batches, explicit new-version overrides, frozen legacy/source/IPA recovery, separate batch/train receipts, IPA and remote train validation, review-free external availability, and no resubmission while review is pending. No test contacts Apple or publishes. Actual `release-check` checks the real source and private configuration without uploading; actual publication remains subject to native acceptance and batch gates.

`TestStatusGoesOfflineWhenHubCloses` holds the replacement WebSocket handshake with a channel after the real relay idle disconnect, then observes offline and releases the handshake to test Offer reconnect. A 10ms status poll can miss an entire fast reconnect; this fixture controls the handshake instead of changing production retry behavior or increasing timeouts. The prior fixture failed 1/10 isolated race runs; the synchronized fixture passed 20/20 and the remote package race suite (Issue #74).

The packaged `testNativeIOSMenuHidesAndroidUpdateCheck` scrolls the provider form
before tapping Save: provider visibility fields may move Save below a small
iPhone viewport. For a fresh simulator, seed Local mode with the private layout
fixture and keep the candidate's web bytes using `IOS_LAYOUT_PRESERVE_PUBLIC=1`.
The test must reach the menu after configuring the endpoint.

## Phone fenced source highlighting (Issue #91, F-220 / F-230 / C-032)

Run the `fence-source` TLC group with both Markdown component suites. Exercise
real ANSI token loss, inherited object keys as unknown tags, reversed clipboard
acknowledgements and expired timers. These UI checks do not read the OS clipboard.

`cd mobile && npm test -- --run src/components/markdown-highlight.test.tsx src/components/markdown.test.tsx`
checks C++ aliases, untagged/unknown plain text, exact whitespace/HTML literal
copying, open-to-closed streamed fences and stable block/copy state. Existing
Markdown tests keep chart, formula and safe-link behaviour covered. Fences load
Shiki on demand. The phone stylesheet scans the shared highlighter class string
so both theme colours are emitted, and its `dark` variant follows the `.dark`
class painted from the system theme. File listings keep the separate lexer.

`cd mobile && npm run e2e -- markdown-highlight.spec.ts` reaches paired and
direct conversations on Chromium and iPhone WebKit. It checks computed token
colours in light/dark themes, narrow-screen bounds, source preservation and
copying through the actual message renderer. Each concurrent run needs its own
server port and output directory, as described above.

Native acceptance uses the packaged app in a private iOS simulator and Android
headless emulator with offline input. Keep the source/dirty manifest, production
web-asset hashes, reached-screen screenshots, assertions, actual exit status and
cleanup receipt. App launch, DOM token classes or a browser pass alone do not
accept either native platform. Local QA does not increment release versions or
build numbers and does not upload anything.

In a disposable phone checkout, run `npm run build` and `npx cap copy ios` from
`mobile/`, then run this with an installed runtime and a fresh output directory:

```sh
python3 -B scripts/ios-fence-appearance.py --runtime com.apple.CoreSimulator.SimRuntime.iOS-18-6 \
  --device-type com.apple.CoreSimulator.SimDeviceType.iPhone-16-Pro --output "$EVIDENCE/fence"
```

The collector switches only its new simulator via `simctl ui` after the light
copy attachment. A dark XCTest getter alone can leave the app in light mode.
Inspect both exported screenshots for readable, colored source. The four
synthetic screenshot tests check the detector, not the rendered app.
The iOS fixture substitutes `mobile/e2e/ios-code-highlight.swift` as its private
`BindFlowTests.swift` and selects
`AppUITests/BindFlowTests/testNativeCppFenceRetainsSourceAndCopyAcrossThemes`.
Android selects
`com.lubyruffy.zwai.CodeHighlightTest#nativeCodeHighlightPreservesSourceCopyAndSystemThemes`
through `AndroidJUnitRunner`. Both enter and send a generic fence using native
controls and retain light/dark screenshots. Android compares the actual native
clipboard with the source inside the selected test. The iOS XCTest taps Copy;
its outer collector must then run `xcrun simctl pbpaste <owned-UDID>` with a
five-second deadline before deleting that simulator, and compare the exact code
bytes with the expected source, distinct from the initially pasted fence.
Both a passing XCTest and this clipboard postcondition are required; a
cross-app `UIPasteboard.string` read in the UI test runner can block and is not
a reliable collector. Android additionally reads the reached WebView's
computed colours and panel/viewport bounds without changing its DOM.

The iOS screenshot guard runs on the actual captured frame after the C++ panel
and Copy control are visible. It requires a mostly opaque dark background and
visible foreground contrast, rejecting light, empty black and transparent
frames. `AppUITests/DarkScreenshotTests` checks synthetic light/dark text and
blank images without launching the target app. This guard catches an
appearance getter reporting dark while the captured app remains light; it does
not identify the UIKit mechanism or replace syntax-colour inspection, real
Send/Copy, the exact clipboard postcondition or actual image review.

For a focused cold-dark check, establish dark appearance on a new owned
simulator before launching the app and select
`AppUITests/BindFlowTests/testNativeCppFenceRetainsSourceAndCopyInEstablishedDark`.
Keep earlier light evidence separate, and retain the original two-theme test
and its failures. Build only a private Runner when reusing an accepted target:
use a Runner-only test target, then a standard V1 `xctestrun` with `TestHostPath`
pointing to that Runner, `TestBundlePath` to its test plug-in and
`UITargetAppPath` to the preserved original app. Execute `test-without-building`
and compare the installed target's full file/resource hashes before and after;
reinstalling exactly the same app is permitted. `UseDestinationArtifacts` is
not supported for an iOS Simulator destination by the current Xcode; its
exit-70/zero-test rejection is a test-start failure, not a UI assertion or a
permission problem. Never substitute another app or rebuild a frozen target to
make the test pass.

Keep the actual `xcodebuild` exit status as well as the selected XCTest result.
If finalization stalls, capture its stack before acting: optional
`collectSimulatorDiagnostics` / `simctl diagnose` can wait after the case ends.
Cancel only a diagnostic child whose parent, owned simulator UDID and private
result path have all been verified, then observe the parent's real exit.
For subsequent isolated runs, the supported `-collect-test-diagnostics never`
option avoids verbose system-diagnostic collection; test logs, screenshots, AX,
clipboard assertions and cleanup receipts remain mandatory. A passing case
line alone does not accept a hung or cancelled parent command.

## Phone output rendering (Issue #63)

`mobile/src/components/image-file-preview.test.tsx` checks fitted/manual image
sizes, loading and decode failures, zoom limits, resize and reopening.
It also checks the default width fit and top position for a long image.
The pinch test checks the image anchor, touch cancellation and one-finger input.
Text-preview and file-browser unit tests cover text-size limits/reset, complete
large text and unchanged native save bytes after zoom. The Chromium and iPhone
WebKit cases in `mobile/e2e/file-preview-controls.spec.ts` measure real paragraph,
heading, table and code sizes, keep controls reachable after long-content
scrolling, decode a 1200×800 PNG, scroll both image axes and compare downloaded
source/image bytes. The long PNG case measures the default width fit, scrolls
from top to bottom and switches between width and window fit. Pinch coverage
uses browser touch input in Chromium and dispatched TouchEvents in WebKit.
The packaged iOS and Android cases drive two native touch points and verify
image scaling and stable controls. The large PNG
case observes byte progress before decoding,
queues the download before decoding, then verifies decoded dimensions, MIME
and the original downloaded bytes for a file larger than 8 MiB. Packaged native acceptance is separate.
For packaged iOS coverage, `mobile/e2e/ios-wait-layout.swift` uses
`BindFlowTests/testPhoneOutputPreviewControls` for preview controls and
`BindFlowTests/testPhoneLargeImageShowsProgressThenDecodes` for the large PNG.
The latter observes two increasing byte checkpoints, taps Download during
the read and verifies the system export picker opens when the file completes.
Cancelling the picker returns to the decoded image with zoom and Download
available. Both use the preserved fresh bundle in the private layout fixture. For the large PNG, prepare the
fixture with `IOS_LAYOUT_QUERY='/?mock=1&tick=0&file-preview=large-image&file-preview-delay=8000'`.
Android uses `FilePreviewControlsTest#nativeFilePreviewControlsResizeTextAndImages` on an
isolated emulator; native taps/swipes drive the page and read-only DOM samples
record real font sizes, image dimensions and scroll positions. Retain screenshots,
AX trees, exact web/app/test-package identity and owned-device cleanup receipts.

`mobile/src/components/file-browser.test.tsx` exercises the real read/preview path, including an HTML artifact whose sandbox excludes same-origin access. `document-preview.test.tsx` renders CSV, TSV, DOCX, XLSX, PPTX and EPUB. `text-file-preview.test.tsx` checks suffix selection, unknown/large/empty text, exact source preservation and inert SVG/MDX source. `mobile/e2e/walkthrough.spec.ts` checks Markdown structure and syntax colors in light/dark; the packaged `mobile/e2e/ios-wait-layout.swift` `testPhoneOutputPreview` reaches both documents through Outputs. Reuse `scripts/ios-layout-fixture.py` and select only that XCTest. Android uses a disposable offline package and isolated emulator, inspecting the same reached screens; a browser pass or native launch alone does not accept the changed flow.

Transcript file links use `e2e/file-preview-controls.spec.ts -g 'paired file links'`
on Chromium and iPhone WebKit. The case opens an exact task path, downloads its
bytes, chooses between same-name files and returns after a missing-file error.
`thread-file-links.test.tsx` also checks the original draft, focus, RPC file root
and discarded responses after a PC switch. For packaged iOS, use
`IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=file-links&file-preview=task-workspaces'`
and select `AppUITests/BindFlowTests/testTranscriptFileLinkOpensTaskPreview`.
Android selects `com.lubyruffy.zwai.FilePreviewControlsTest#transcriptFileLinkOpensTaskPreview`.
The Android driver selects Local mode in the test WebView before loading
offline input, including on a fresh install. The native cases retain the
opened preview and returned transcript screens. Read Android attachments
from the reported app-private directory with `adb shell run-as` on the
disposable debug installation.

PC input images use `TestPCInputImagesReachPairedPhoneLiveAndInHistory` to
send two images and an image-only steer through the engine and verify the
encrypted Pairlink watch, reopen and paged history. The test reassembles a
decodable multi-chunk PNG and verifies its dimensions, MIME and exact bytes.
`mobile/src/components/transcript-image.test.tsx` observes zero chunk requests
before a click and checks cancellation on PC switch. On Chromium and iPhone WebKit,
`mobile/e2e/transcript-images.spec.ts` opens, scrolls and reopens the transcript,
then taps each attachment separately and verifies decoded dimensions and byte hashes.
The packaged iOS case uses `ios-transcript-images.swift`,
`IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=input-images'`, Local mode and
`AppUITests/BindFlowTests/testPCAttachedImagesLoadOnlyAfterTappingView`.

Workspace media regressions use the real desktop HTTP download handler and
decodable AAC M4A, H.264 MP4 and PCM WAV fixtures.
Both Playwright suites use Chromium's silent output sink so the host audio
device cannot stall the playback clock. M4A playback must advance past
half a second. Decoding one buffer alone cannot pass this check. The phone Range reader tests
the two-byte probe, bounded chunks, seeks above 32 MiB, file replacement and
cancellation. Paired browser cases open the same fixtures through Outputs and
observe playback time and decoded video frames. The packaged mobile scenarios
use `IOS_LAYOUT_SCENARIO=ios-wait-layout.swift` and
`IOS_LAYOUT_QUERY='/?mock=1&tick=0&file-preview=streaming'` in Local mode for
`AppUITests/BindFlowTests/testPhoneOutputMediaStreamsInThePackagedApp`.
Verify Pause and positive elapsed time. Where iOS exposes only a single video
accessibility element, require that exact clip's value to progress from zero
through an intermediate second to its duration. A final frame alone fails.
Android uses `com.lubyruffy.zwai.FilePreviewControlsTest#nativeMediaStreamsFromOutputs`.

The EPUB cases in `mobile/e2e/file-preview-controls.spec.ts` open a packaged
book through Outputs and turn pages within and across chapters using taps.
They check that showing the controls keeps the page in place and compare the
downloaded file with the original EPUB bytes. The pinch regression scales an
authored fixed font, keeps a visible text anchor through reflow, leaves the
controls hidden and carries the chosen size across chapters. The Markdown case
uses the same gesture and checks the actual paragraph size and fixed controls.
In the private
iOS layout fixture, set `IOS_LAYOUT_QUERY='/?mock=1&tick=0&file-preview=epub'`
and `IOS_LAYOUT_SCENARIO=ios-epub-preview.swift`, then select
`AppUITests/BindFlowTests/testPhoneEpubUsesReadingSpaceAndTapNavigation`.
Set `IOS_LAYOUT_PRESERVE_PUBLIC=1` and point `IOS_LAYOUT_PUBLIC` at the frozen
production build to preserve the web assets. Inspect the XCTest screenshots
and accessibility trees. XCTest measures EPUB text in the screenshots with
Vision and uses accessibility elements for the phone controls and touch surface.
On a private Android emulator, select
`FilePreviewControlsTest#nativeEpubPreviewUsesFullReadingAreaAndTapNavigation`.
The packaged cases use native two-finger input, taps and read-only layout
observations. Keep screenshots, accessibility trees and installed app and test
package identities. Android also exercises Markdown pinch through the
preview-control case.

### Phone file saving (Issue #122)

`mobile/e2e/file-download.spec.ts` receives the browser's actual download and
compares its bytes on Chromium and iPhone WebKit. Native exports instead use
`FileSave`: Android `FileSavePluginTest` checks input and stream failures, and
`FileSaveBytesTest` decodes the same production payload on the runtime.
`FileSaveUiTest#outputDownloadCanCancelThenSaveExactBytesToDownloads` navigates
Outputs, cancels the real SAF dialog, saves to a unique Downloads filename and
reads that document back. Retain its screenshots, accessibility tree and byte
receipt before disposing of the isolated emulator.

The disposable iOS `testPhoneOutputPreview` also checks the real Files export:
on iOS 18 the picker exposes a Browse button label and a single unnamed text
field inside `Browse View (Picker)`. On iOS 26 and later use `BackButton` and
`DOCPicker.filenameTextField`. Require a unique match and the exact filename;
never substitute a background text field or an arbitrary navigation button. Then
cancel the picker, reopen it and save the original `report.md` to On My iPhone.
Use a fresh, identified Simulator and verify no earlier target exists. Locate
that device's actual `group.com.apple.FileProvider.LocalStorage` container from
its metadata and read the single exported `report.md` under File Provider
Storage. Compare the actual target bytes, retaining the XCTest screenshots,
accessibility trees and host readback; the App's staging file is not the target.
No new folder or rename is required to accept a download. Run
`FileSavePayloadTests` for the same production decoder's size, basename and
raw-byte boundaries. A bridge mock, staging file or successful picker launch
cannot accept the saved document. These debug packaged-app checks do not
sign, upload or accept a future formal release package.

## Independent task coordination (`F-135`, `C-021`)

- Run the `task-inbox` and `task-notice` groups in `tools/model_check.py`. Pair them with `go test -race ./internal/store ./internal/engine -run 'Test(TaskInbox|TaskMessage|PeerMessage|IndependentManager)'`. Check failed and altered inserts, removed senders, retired recipient notices, a second SQLite writer committing a rewind between page selection and advancement, ignored updates and exact cursor readback.
- Include `frontend/src/components/app/work-fold.test.tsx` and `mobile/e2e/walkthrough.spec.ts` with the peer fixtures. Check closed work after reload, ordinary lookalike text and a quiet check containing one external message. Inspect the recorded log pages before attributing an absent notice to delivery.
- `go test -race ./internal/engine ./internal/store ./internal/remote ./internal/provider -run 'Test(IndependentManagers|TaskMessage|TaskDiscovery|InboxCursor|PeerMessage|OfflineTaskCoordination)'` runs two managers through the actual Eino tool graph, bidirectional messages, provenance, cursors, idle/late delivery, no human-turn conversion and database failure.
- `cd frontend && npm test -- --run src/lib/task-message.test.ts src/lib/stream.test.ts src/lib/i18n.test.ts`; `cd mobile && npm test -- --run src/lib/task-message.test.ts src/lib/transcript.test.ts` check notices stay outside user steering and worker rosters.
- `cd frontend && ZWAI_MOCK_TASK_COORDINATION=1 ZWAI_E2E_PORT=8817 npm run e2e -- task-coordination.spec.ts` uses an opt-in offline model script, simultaneous real HTTP turns, live SSE and reload. Normal `--mock` behavior is unchanged and the opt-in spec skips without this flag.
- A send receipt proves storage only. Native packaged-window / paired-phone inspection remains required before recording UI acceptance; browser E2E is not native acceptance.
- `TestStandaloneManagerDoesNotAdvertiseHostInboxTools` keeps unmounted host tools out of the standalone manager prompt. `TestExistingConversationMigrationCreatesAWorkingInboxCursor` checks upgrade from the old schema. `TestRewindThenRestartDoesNotHideNewPeerMessages` proves the durable inbox remains readable after explicit history rewriting and restart; reading alone must not change conversation activity.
- Phone native provenance uses `IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=peers'` with the disposable iOS fixture and `AppUITests/BindFlowTests/testIndependentTaskMessageHasPeerProvenance`. It checks the visible source notice and absence of Stop in the idle conversation. The matching phone E2E uses the same fixture; Android packages it into an isolated debug app and inspects the reached screen. These are behavior checks, separate from signing/upload and the desktop native window gate. The opt-in offline manager scenario is in `internal/provider/mock_task_coordination.go`; the existing manager control flow lives in `internal/provider/mock_manager.go` to keep production files below 1000 lines.

## Worker recovery after an HTTP/2 peer reset

`internal/engine/worker_stream_recovery_http_test.go` runs the real model pool,
Registry and ADK against a TLS loopback server that aborts HTTP/2 after sending
partial output. The previous tool executes once. Its call and result remain in
the replacement input, while the partial output keeps its own interrupted
identity and the replacement generates a new one under the same worker
generation. A second reset ends the worker. The provider tests cover the wire
error and hosted-route exclusions. `WorkerStreamRecovery.tla` checks the
boundary for joining, settled tools and the recovery event.

## Bounded worker watchdog recovery

Issue #65 first reproduced a fourth start after three real short watchdog
expirations, before and after `Stats` pruned the handle. `worker_timeout_test.go`
drives real manager resume/same-role spawn, streaming expiry, cancellation,
provider deadlines, concurrent resumes, archive/restore, success reset and human
retry. `internal/engine/worker_timeout_test.go` checks Run now, automatic fires,
real offline worker expiry, goal blocking, exact-plan pause, failed pause writes
and persisted legacy receipts across restart. `frontend/e2e/worker-timeout.spec.ts`
uses `ZWAI_MOCK_WORKER_TIMEOUT=1` and a one-second watchdog to observe three actual
starts of one ID, terminal error, no model retry, schedule pause, reload and Trace.
It also opens that worker's recorded failure, focuses and saves the watchdog
setting, and verifies the failed task remains idle with its original cause.
The separate `frontend/e2e/agent-failure.spec.ts` replay fixture tests long-log
visibility and failure-entry navigation without claiming to trigger a watchdog;
the real-watchdog script above provides that independent lifecycle evidence.
Default demo scripts are unchanged. Phone `history=timeout` checks existing error
rendering and absence of Stop; packaged iOS uses
`BindFlowTests/testWorkerTimeoutShowsPausedErrorInsteadOfRunning`, with the same
isolated fixture inspected on Android. Native desktop window acceptance and
public installer delivery remain separate gates; browser/launch is not proof.

The timeout desktop path also verifies that the authoritative paused schedule clears Waiting. `frontend/src/store/app-schedule.test.ts` retains the armed-wake/stale-GET guard and another active wake while rejecting a paused-only wait.

## Disabled local agent tasks

`internal/server/clients_test.go` exercises Settings and both legacy HTTP
endpoints with a real session fixture. `internal/remote/clients_test.go`
checks serialized inbox, pagination and legacy RPC replies, including an
in-memory enabled value. `frontend/e2e/clients.spec.ts` covers a saved Clients
tab and an enable attempt through Settings. `mobile/src/app.test.tsx` checks
that a legacy catalog does not render or cause local-task RPCs.

## Native Mac acceptance recovery (`F-430`, `C-010`, `C-031`)

```bash
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest tools.test_audit_macos_acceptance -v
make docs-check
```

The offline tests first observed the missing recovery CLI fail, then verify that
a ready guest remains actionable with the host locked, unlocked or unobserved.
A locked guest with an existing authorized account yields a login action;
successful evidenced unlock leads to window inspection. Only an actual failed
target-guest unlock with evidence yields a blocker. Without completed exact-package
acceptance, unknown session state requires fresh guest observation even when
historical successful or failed login evidence remains, regardless of the host lock.
The regression covers that decision through the CLI and a recovery sequence from
an old failure through re-observation to exact-package acceptance; a later unknown
session or host lock does not invalidate that completed acceptance.
Missing evidence, SSH/process success and mismatched candidate/window receipts stay
unaccepted. Passed observations require real window/behavior references and exact
version/source SHA/ZIP/hash/guest identity. Invalid JSON, unsupported credential
fields and non-boolean flags are rejected without printing private input values.
`make docs-check` discovers this regression with the existing Python tests.

The optional `native_window.ssh_helper_permission_denied` and
`native_window.trusted_guest_terminal_available` booleans describe this
recovery's observed control paths, not requested permissions. A ready guest,
nonempty evidence and matching guest/four-field candidate are all required
before both true flags yield pending /
`inspect_native_window_via_guest_terminal`. The regression first observed the
old CLI reject these flags, then covers the action through the CLI and pure
decision function, all false/missing combinations, every mismatched identity
field, absent evidence, strict boolean types, unchanged input and precedence
of unknown state and already completed exact-package acceptance. Existing
observations without these optional fields retain their behavior.

These tests exercise a pure JSON decision function and CLI with temporary files;
they do not operate UTM, SSH, UI, login or an app. The caller must inspect the
actual window and behavior before writing the private observation. The audit
does not create that evidence, and its successful exit is not native acceptance.
When resuming pending acceptance after a user unlock, session change or
VM/control-channel change, the caller starts with `guest.state=unknown` and
rechecks the actual guest. Prior transport/login failures remain historical;
replace the active state and login result with observations from this recovery
before declaring a blocker. A host that locks again does not revive an old failure.

### Desktop and paired phone failure Retry (F-120, C-003)

`frontend/e2e/transcript-error-retry.spec.ts` holds the HTTP Retry response
until the resumed turn completes through SSE. Releasing the response must
keep the composer idle and preserve the continuation, the recovered answer,
and the earlier failure. `frontend/src/store/app-failure-retry.test.ts` covers
both successful and failed terminal events arriving before the acknowledgement.

`internal/remote/retry_failed_test.go` drives an encrypted Pairlink watch and
a real local HTTP model failure. The retry resumes the same turn and the
reopened watch no longer offers Retry after success.
`mobile/e2e/failed-turn-retry.spec.ts` checks the action in Chromium and iPhone
WebKit, including historical errors and reopening the conversation. It locates
Retry in the row that owns the failed turn so nested error markup does not
change which action the test exercises.

For the packaged iOS check, use the disposable simulator layout fixture with
`IOS_LAYOUT_SCENARIO=ios-failed-turn-retry.swift`, `IOS_LAYOUT_PHONE_MODE=local`,
and `IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=failed-turn-retry'`. Run
`AppUITests/BindFlowTests/testRetryContinuesTheFailedPairedTurn`.

### Paired phone edit and resend (F-220, C-003)

`internal/remote/edit_input_test.go` uses a real encrypted loopback Pairlink
watch. It reads full text behind a clipped preview, then checks the named
rewind arrives before the replacement, queued follow-ups are removed, original
image bytes decode at their original dimensions, and a stale source is refused.
`mobile/e2e/edit-input.spec.ts` exercises cancel, refusal with the typed edit
intact, successful resend, unchanged image references, and reopen on Chromium
and iPhone WebKit.

The packaged iOS fixture uses `IOS_LAYOUT_SCENARIO=ios-edit-input.swift`,
`IOS_LAYOUT_PHONE_MODE=local` and
`IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=input-images'`. Select only
`AppUITests/BindFlowTests/testEditAndResendPairedInput` in the disposable
simulator workflow in [the phone README](../mobile/README.md#simulators).
The test types into the original prompt and captures the resulting transcript.

### Phone live-turn Stop action (Issue #69, C-002)

`mobile/src/components/thread-stop.test.tsx` checks that the composer itself can stop an empty live turn, whitespace still offers Stop, a typed follow-up and steer keep their send behavior, and asking/parked waits never become Stop. `composer.test.tsx` covers attachment-only and quote-only drafts and pending-request cancellation. The direct chat test holds a live stream, cancels it through the composer, and verifies the abort signal, retained partial text, no error, and restored Send.

`mobile/e2e/composer-layout.spec.ts` runs the same primary-action path on Chromium and iPhone WebKit, verifies the square icon, sends drafts through the existing layout flow, and stops the offline live turn. `mobile/e2e/ios-wait-layout.swift` adds `testComposerStopsLiveTurn`; the existing disposable packaged-app fixture checks the bottom native Stop is hittable, stops the turn and restores Send. `testComposerSubmissionAfterTyping` checks the typed follow-up separately. Use the fixture and isolated simulator commands above; app launch alone is insufficient.

Android uses the same existing offline walkthrough in a disposable packaged
app. `mobile/android/app/src/androidTest/java/com/lubyruffy/zwai/ComposerStopTest.java`
runs through AndroidJUnitRunner without added dependencies: launch the actual
Activity, find the bottom accessible Stop, perform its native accessibility
click, require disabled Send and no remaining Stop, and save screenshots plus
accessibility nodes under the target app's external files `composer-stop`.
For the focused controls case, use
`/?mock=1&tick=0&history=streamed-agents&speech=local` and run
`ComposerStopTest#focusedComposerKeepsModelThinkingMicrophoneAndStopOnOneRow`.
Do not use the stock `ExampleInstrumentedTest` as this acceptance evidence.

Build and copy Android assets with `cd mobile && npm run build && npx cap copy android`.
Copy that native tree to a temporary `mobile/android`, with its sibling
`mobile/node_modules` linked to the same checkout's dependencies; exclude
`.gradle` and `build`. In this disposable copy only, inject the same
`/?mock=1&tick=0` and English locale initialization used by `ios-layout-fixture.py`
into `app/src/main/assets/public/index.html`. Shipping assets are unchanged.
On an isolated emulator, with JDK 21 and the existing Android SDK configured:

```bash
cd "$android_fixture/mobile/android"
./gradlew :app:assembleDebug :app:assembleDebugAndroidTest
adb -s "$android_test_device" install -r app/build/outputs/apk/debug/app-debug.apk
adb -s "$android_test_device" install -r app/build/outputs/apk/androidTest/debug/app-debug-androidTest.apk
adb -s "$android_test_device" shell am instrument -w \
  -e class com.lubyruffy.zwai.ComposerStopTest \
  com.lubyruffy.zwai.test/androidx.test.runner.AndroidJUnitRunner
```

Inspect the retained before/after screenshots as well as the test result. This
checks a local packaged-app behavior; it does not sign or publish a release.

### Live phone transcript identities and worker navigation

`mobile/src/components/agent-page.test.tsx` reproduces the live sequence-zero
answer → stored answer → tool boundary path repeatedly, then loads earlier
history through `prependOlder` and switches to the worker roster. It asserts
against the entire transcript, so detached manager nodes above the roster
cannot pass a check limited to the roster itself. `transcript.test.ts` checks
unique identities for manager/worker answers and thoughts, stable updates and
completion, consecutive replies without tools, and retained identities after
history rebuild. `session.test.ts` covers simultaneous live text during paging
and stored catch-up on reconnect.

`mobile/e2e/agent-roster.spec.ts` also opens a 42-worker roster and checks that
the running group is in the viewport on entry, when returning from a finished
worker's log, and when reopening from chat. Scrolling through the list must
not surface the transcript's jump-to-latest control.

The native and browser fixtures use generic streamed paragraphs, real
sequence-zero deltas, stored completion events, tool boundaries and an earlier
page; a static history fixture alone cannot reproduce this reconciliation bug.
Run `cd mobile && npm test` and `npm run e2e`. Native runs use the packaged app's
XCTest/AndroidJUnitRunner, load Earlier before entering Agents, inspect the
whole screen for manager text/work folds, and verify worker → roster → manager
return paths with screenshots.

Use `IOS_LAYOUT_QUERY='/?mock=1&tick=150&history=streamed-agents'` with the
disposable iOS fixture above and select only
`AppUITests/BindFlowTests/testAgentPagesExcludeStreamedManagerHistoryAfterEarlier`.
The native fixture spaces updates across frames. Start in its live thread and wait for `Agents (3)` before paging;
opening a completed static snapshot would miss the live identity regression.
For Android, inject the same query into the disposable native copy described
above, then select `com.lubyruffy.zwai.AgentRosterTest` through
AndroidJUnitRunner. Both tests inspect the reached roster and worker detail,
then return to the original manager transcript. Retain screenshots and the
accessibility tree alongside the test result and packaged asset hashes.
## Model API failure evidence (#71)

`TestStreamReadDiagnosticsOverHTTP2` streams through a loopback HTTP/2 server
and imposes a real TCP read deadline after Chat Completions and Responses have
both delivered content. It verifies trace attribution, premature EOF, idle
timeout, cancellation and valid completion. The partial-frame test ensures
Responses carries the transport error through an unfinished SSE line.
`TestTruncatedModelStreamKeepsPerRequestDiagnosticsInTrace` checks three real
HTTP attempts against the saved turn and its model-call rows.
`frontend/e2e/model-read-timeout.spec.ts` exercises the named SSE event and
reload rendering. Phone `history=model-read-timeout` covers the same notices
through paired history playback on Chromium and iPhone WebKit.

`go test -race ./internal/engine -run 'TestPublic|TestEmptyGatewayResponse|TestAPIAuthenticationFailure'` covers wrapped SDK/Eino errors, HTTP 502 empty-body decode failure, 400/401/403/429/5xx causes, bounded credential-masked public text and preserved context/first-byte advice. The integration test uses a local `httptest` HTTP server through the real SDK and engine: 502 yields three HTTP/model calls and two retries on the same failed turn; 401/403 yield one call and no retry. Stored turn/error text, original LLM errors, retry events and no-goal turn count are asserted independently. No network or real model is used.

`cd frontend && ZWAI_E2E_MODEL_API_ERROR=1 npm run e2e -- api-error.spec.ts` runs the desktop Web path against a local empty-502 HTTP endpoint through the real SDK. The flag selects the API-error test group and starts the app without `--mock`. The regular offline-provider suite skips these tests. Check Chat, the same-turn Trace and Full log, return/reload persistence, three HTTP calls and two retries, and the retained screenshots/Trace JSON.

The same Web suite checks a gateway safety 403, an in-stream filtering
error and an incomplete response with `content_filter` through the SDK and chat.
`TestResponsesIncompleteTurnKeepsUpstreamCauseAndDoesNotExecuteTools` also
covers a standalone failed terminal, a pending local tool and the Trace ID.
It verifies one notice and no Retry before and after reload, direct retry
refusal and one model request. `TestGatewaySafetyRefusalStopsTheTurnWithoutResending`
checks durable receipts and original model call Trace. The paired phone
`api-error.spec.ts` exercises both current and legacy receipts on reload.

`cd frontend && ZWAI_E2E_MODEL_API_ERROR=1 npm run e2e -- transcript-error-retry.spec.ts`
uses a keyless loopback model to fail the original turn, then verifies
`POST /api/threads/:id/retry` with `{turn_id}`, the same turn id, no rewind,
and the original user text still present in the next model request. The suite
covers English and Chinese after reload, repeated clicks while submission
is pending, a retained composer draft, a refused submission, a later failed
turn that continues without deleting the earlier one, and the absence of
Retry after human Stop. `TestRetryFailedTurnContinuesFromTheStoredToolResult`
is the proof that a committed tool result is in the next manager request and
the workspace effect runs once.
Concurrent runs require independent `ZWAI_E2E_PORT`, `ZWAI_E2E_DATA_DIR` and
`--output` paths.

Phone `mobile/e2e/api-error.spec.ts` uses `history=api-error` to regress existing error-text passthrough on Chromium and iPhone WebKit, including return/reopen and reload. Native packaged XCTest entry is `AppUITests/BindFlowTests/testModelAPIErrorShowsHTTPStatusAndDecodeCause`, with `IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=api-error'`; Android entry is `com.lubyruffy.zwai.APIErrorTest`. Check the reached screen and exact production-bundle hashes; fixture/replay tests supplement the real engine HTTP test, not replace it. A system ANR before the page is reached is an environment failure, never behavior acceptance.

Mac native verification runs the current packaged candidate in `ci-macOS`
through the isolated case lifecycle above. Its HTTP-adapter scenario replaces
the initial mock client/engine within that case and uses a local keyless
empty-502 model fixture without `--mock`: verify terminal error, Idle state,
same-turn Trace status and Full log, three LLM calls and two retry events, and
save window/Trace evidence before final cleanup.


## First-byte timeout configuration and guidance

### Actual checkout delivery

For a reported `go run ./cmd/zwai desktop` failure, record the absolute checkout,
HEAD, index and dirty-file hashes before integration. Preserve unrelated edits
and verify the fix reached that checkout. Do not launch the command on the
user's host desktop. Transfer the exact source/dirty-content-identified snapshot
to `ci-macOS` for the corresponding native scenario. A different source snapshot
does not accept the defect; a guest run does not prove the host's already-running
binary changed. Verify host source and currently served assets read-only with:

```bash
python3 tools/check_checkout_delivery.py --checkout /absolute/checkout --required-commit <fix-sha> --url http://127.0.0.1:<actual-port>
python3 -m unittest discover -s tools -p 'test_check_checkout_delivery.py'
```

The checker allows dirty trees, rejects missing fix ancestry, compares every
module script and refuses redirects, external origins and escaping paths. Its
`native_behavior_verified=false` requires a separate real-window observation
inside `ci-macOS`: bind the guest launch PID, source snapshot and origin,
trigger the loopback timeout, open its field, save a longer wait and verify a
successful new turn in that same window. Finish the case's process/data cleanup
before starting another scenario.

### Configuration and recovery

`internal/config/provider_timeout_test.go` covers the 30-second default,
missing/invalid legacy values, save/reload and a first-byte wait longer than the
independent stream idle timeout. `internal/server/settings_timeout_test.go`
checks actual PUT/GET settings round trips, including an older client's omitted
field preserving the saved value and an explicit nonpositive value resetting it.
`internal/provider/first_byte_test.go` exercises the real Eino HTTP adapter,
independent initial/idle waits, actual timeout duration, cancellation and the
single fresh-connection retry. `internal/provider/http_test.go` retains the
moving-stream idle and connection recovery regressions.
`internal/provider/responses_timeout_test.go` covers the same independent budgets
through both Generate and Stream on the real loopback Responses adapter.
`internal/provider/dial_recovery_test.go` holds an actual loopback DNS query
until the Go dialer's budget elapses while the caller is live. It checks that
two dials result in one POST, the origin reconnect admission hook is called
once, Stop during admission prevents another dial, and isolated callers keep
their own budget. A second failed dial preserves its typed cause. A separate
fixture injects a later dial failure after a real HTTP connection is assigned
and the original POST reaches its handler. The client preserves that failure.
`models/provider/DialRecovery.tla` checks this admission boundary, one
reconnect, cancellation and ambiguous managed header loss.
`internal/engine/runerr_timeout_test.go` checks the configured duration through
the public error wrapper without adding another model retry loop. Run
`go test -race ./internal/config ./internal/provider ./internal/server ./internal/engine`.

`internal/config/model_timeouts_test.go` and
`internal/server/model_timeouts_settings_test.go` check defaults, independent
patches, input validation and persistence. `internal/provider/model_timeouts_http_test.go`
uses real loopback Chat Completions and managed Responses endpoints to separate
header waits from idle waits and verify client construction after a save.

`frontend/src/components/app/transcript-error.test.tsx` checks that each timeout
error opens the matching local field in Swarm settings regardless of model
source. It covers a missing historical turn, older idle error text and the
narrow autosave payload. `frontend/src/lib/model-timeouts.test.ts` checks
duration parsing. `frontend/src/components/app/model-settings.test.tsx` checks
editing the provider fallback.

`frontend/e2e/api-error.spec.ts` sends real loopback Chat Completions requests.
A one-second provider wait fails against a delayed response. The error survives
reload and opens the local first-byte field. A three-second local override
survives reopening, while readback keeps the provider's original fields and
the next request succeeds. Run it with `ZWAI_E2E_MODEL_API_ERROR=1`.
`frontend/e2e/gateway-tool-events.spec.ts` checks the same Swarm controls on
a managed account. One Responses case delays headers and another sends headers
before going silent. Each error focuses its own setting, and after a save,
Retry succeeds on the original turn. Build the frontend and run this spec with
`ZWAI_E2E_GATEWAY_TOOL_EVENTS=1` and `ZWAI_TOOL_EVENTS_ASSETS` set to its built
`dist` directory. Use a private port and Playwright output directory.

Native macOS acceptance for the timeout flow uses the same loopback endpoint
in `ci-macOS` and the isolated case lifecycle above. Send in the desktop window,
trigger the timeout, follow the button to the local field, increase the wait
and submit another request. Observe the result and Idle state in that window.
Read settings and turn rows back to verify persistence and terminal status.

## Issue #74 complete-main release review regressions

`cmd/zwai/engine_startup_test.go` uses real holder subprocesses and delayed lease publication to distinguish same/different version and dev binary identity, wait for active work, and preserve holders on unreadable state or refused graceful stop. Modified `ensureEngine`/startup discovery statement coverage is 93.1%/100% in the target race run.

`internal/store/schedule_retarget_test.go` and `internal/engine/schedule_retarget_test.go` cover old empty/NULL kind in both directions, quiet archive, claimed wake Waiting identity, transactional failure rollback, combined target/status and resume cap, parked-worker and goal handoff. Run `go test -race ./internal/store ./internal/engine -run 'Retarget|PendingWake|PatchScheduleFields'`. Schedule contract regressions and repeated concurrent cap checks supplement these targets.

`internal/engine/context_overflow_flow_test.go` goes through the real keyless loopback HTTP adapter and scheduled manager graph: forced compaction below the normal trigger, two actual HTTP 400 rejections on one turn, persisted error/Trace, recurring-only pause, and successful recovery followed by three real report tool rounds without a second compaction. These are additional existing-behavior evidence, not an invented pre-fix failure.

`internal/engine/api_error_integration_test.go` reproduces empty/HTML HTTP 400, invalid JSON HTTP 200 chunks and a legal JSON chunk with the wrong field type. All retain one turn, two retries/three model requests, no invented tool call, original LLM Trace causes and the appropriate terminal public error. Modified classification, public error and provider marker functions have 100% target statement coverage; streamed provider forwarding has 94.6%.

The opt-in desktop `ZWAI_E2E_MODEL_API_ERROR=1 npm run e2e -- api-error.spec.ts` checks empty 502, empty 400 and a malformed successful stream through the real SDK, Chat and Trace, then replays after reload. Mobile `history=model-response-error` complements `history=api-error` with response-decoding notices/error, correct localization and no active Stop or tool blame. Packaged native acceptance must run `BindFlowTests/testModelResponseErrorIsLocalizedWithoutToolBlame` and `APIErrorTest#testModelResponseErrorRetriesRemainLocalizedWhenReopened` and inspect the reached screen; old published package receipts do not accept a new source.

`frontend/src/store/app-send.test.ts` defers the API fixture acknowledgement while event payloads pass through the production stream/store reducer and finish the turn, then resolves it. Fast success/error, live steering, new-turn identity, follow-up and navigation regressions keep terminal state authoritative; the real loopback HTTP E2E reproduces the same former Working-after-error race. The first full Go race run also exposed an old string-only mock of a decoded API rejection: the fixture now uses the SDK API error type, and `TestParsedToolAPIRejectionKeepsToolReasonThroughRealSDK` verifies actual HTTP JSON rejection and its distinct retry category. The original failure logs remain private evidence.

## Unread completion attention (Issue #76, F-125, C-023)

`internal/store/completion_test.go` checks persisted completion/read cursors,
old-data migration, quiet/cancel filtering, late reads, rewind and restart.
HTTP and paired RPC tests check exact ACK validation and an attention roster
independent of live work/ordinary pagination. Large attention collections are
serialized within the existing encrypted-message byte budget; keyset continuation
survives a read/deletion of its boundary, and phone polling keeps expanded pages.
`mobile/src/unread-completion.test.tsx` checks the PC badge count separately
from pagination. With an empty first page, More must send exactly one page
request with the original opaque cursor.
An offline engine run checks real primary
success/error and cancellation/quiet paths.

Desktop `sidebar-unread.test.tsx` and `completion-reader.test.tsx` distinguish
static completion from live pulse, aggregate collapsed projects on the right,
and preserve newer results on late replies. Read confirmation requires the exact
primary terminal event in the rendered main history: worker/roster-only cursors,
rewound terminals and quiet turns retain attention. In-flight first-page responses
must not undo a newer local completion or read. Two delayed read responses returned
in reverse order must not relight the same already-read completion.
`frontend/e2e/unread-completion.spec.ts`
runs a real offline host task, reloads a folded project and opens its result.
Phone `mobile/src/lib/completion-read.test.tsx` and
`mobile/e2e/unread-completion.spec.ts` cover automatic recovery, explicit reads,
visibility, failed ACK retries and English/Chinese layouts.
`mobile/src/components/home-screen-unread.test.tsx` (Issue #83) covers live,
waiting and asking rosters, running/waiting listing and attention-only flags,
different IDs with one title, search matching only an old completion, idle
reappearance without watermark mutation, and More with every loaded result hidden.
`mobile/src/lib/resume.test.ts` covers attention-only running/waiting fingerprint
transitions in both directions and stable repeated input.
`mobile/src/active-unread-refresh.test.tsx` sends those transitions through the
real App inbox poll and quiet-poll guard, retaining the unread watermark and
checking that hiding/reappearance sends neither `open` nor `read`.
Run `cd mobile && npm run e2e -- active-unread.spec.ts` for Chromium phone and
iPhone WebKit. The `history=active-unread` fixture exercises running, waiting and
asking IDs alongside a different completed ID with the same title, expanded pages,
polls and an idle transition without opening a result or acknowledging it.
For the disposable native fixture described above, use
`IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=active-unread'`, place the current bundle
in the private native project, and copy `mobile/e2e/ios-active-unread.swift` to its
`AppUITests/BindFlowTests.swift`. Select
`-only-testing:AppUITests/BindFlowTests/testNativeActiveUnreadHomeProjectionKeepsOldWatermarks`
in the existing `xcodebuild test` command. Android uses the same query and locale
in a disposable native copy; build with the app-scoped Gradle tasks
`./gradlew --offline --no-daemon :app:assembleDebug :app:assembleDebugAndroidTest`,
install as above and run AndroidJUnitRunner
with `-e class com.lubyruffy.zwai.ActiveUnreadTest#nativeActiveUnreadHomeProjectionKeepsOldWatermarks`, implemented in
`mobile/android/app/src/androidTest/java/com/lubyruffy/zwai/ActiveUnreadTest.java`.
Both drivers retain reached-screen screenshots and accessibility output; Android
also reads the installed APK's WebView DOM. More uses native accessibility clicks;
DOM inspection never invokes clicks, mutates state or injects RPCs. Confirm one
actually executed test and its exact method, runner and test APK identity; a script
exit of zero alone does not prove acceptance. These entries require actual
candidate runs and package/source receipts; their presence does not claim native
acceptance or publication.
Native iOS uses
`BindFlowTests/testUnreadCompletionPersistsUntilExplicitVisit` with the packaged
`history=unread-completion` offline fixture. Phone read tests distinguish the
request's authoritative completion baseline from the rendered terminal event:
late replies cannot revive a rewound result, while the first live result remains
readable when the initial server watermark is zero. Quiet/cancel events do not
manufacture an authoritative completion watermark.
`mobile/src/lib/completion-read-compatibility.test.tsx` regresses repeated
legacy `done`/`error` checks with missing completion fields, a modern host's
first zero-watermark result, switching between those hosts and real read
refusals without a false clear. Existing read tests retain delayed/reversed
ACK, visibility, rewind and newer-completion guards. The two host variants in
`mobile/e2e/unread-completion.spec.ts` stream separate scheduled completions,
then send in the same conversation and return to the inbox. They run in both
Chromium phone and WebKit iPhone layouts. The offline
`history=completion-compatibility&completion=legacy` fixture omits completion
fields and rejects `read` exactly as a pre-completion host does;
`completion=modern` retains the initial numeric zero. The fixture has unit
coverage in `mobile/src/lib/mock-link.test.ts`. These browser receipts do not
identify the exact RPC from an uninstrumented user screenshot or prove a
native package was accepted.
`mobile/src/lib/inbox-refresh.test.tsx` checks the actual loaded attention window:
a desktop read removes a phone tail row even when the head is unchanged; new
head rows do not shrink its old boundary; failed continuation preserves the
window. Tests also cover reads and More during a refresh, host switches,
non-overlapping polls and sub-millisecond timestamp ordering. A confirmed read
must not be undone by an older list response for the same completion. A newer
completion verified before or during refresh remains reachable whether it is in
attention, the ordinary head, or an expanded tail. A successful explicit read
retry also clears the previous read error. Whole cursor pages are retained,
including rows beyond the old boundary, so consuming a cursor never loses rows.
`BindFlowTests/testUnreadCompletionPagesContinueAfterReadingTheCursorAnchor`
uses `history=unread-completion-pages` to expand independent pages, retain them
through polling, read the cursor's boundary row and continue without duplicates.
These source tests do not themselves
claim native acceptance or Release/TestFlight delivery; current receipts must
include the tested package/source identity and reached screens.

Android native completion uses `UnreadCompletionTest` in the existing
`mobile/android/app/src/androidTest` harness: automatic recovery retains the
completed row, entering its result clears it, and Back returns to the inbox
without that attention row. Screenshots validate the static badge because an
InboxRow button groups its label in native accessibility output.
`UnreadCompletionTest#completionPagesContinueAfterReadingTheCursorAnchor`
exercises the same independent pagination and read-boundary continuation in the
packaged Android WebView.

## Truncated tool arguments before HTTP (F-130 / C-012)

`internal/engine/model_retry_http_test.go` exercises Registry, ADK and the actual OpenAI HTTP adapter on a keyless loopback server. Invalid trailing parameters and trailing parameters followed by steer make zero HTTP requests; valid parameters keep one. The compaction test uses the returned middleware state, and runtime recovery checks bounded attempts, error classification, steer and historical worker identity. Manual hook calls alone do not prove that HTTP was prevented.

```bash
go test -race ./internal/engine -run 'TestToolJSONGuard|TestInvalidTrailingToolCall'
```

Directory identity regressions in `internal/engine/project_workdir_identity_test.go`, `project-dialog.test.tsx` and `frontend/e2e/workdir.spec.ts` cover a selected trailing-space folder with and without its trimmed sibling, create/edit/readback/runtime resolution, and deletion after a real selection before Save. Manual non-empty paths are literal; all-whitespace remains managed. Native acceptance must repeat create/edit through the actual system picker against the same candidate binary; browser bridge fixtures alone are insufficient.

## Local HTTP admission (C-005)

Run the `local-origin` group alongside
`go test -race ./internal/app ./internal/server ./internal/config -run 'Test(DesktopHooks|RevealIsWired|OriginAdmission|SameOrigin|TerminalSameOrigin|MutatingAPIRefuses|LoadCreatesDefaults|CandidateUsesTheInherited)'`.
Verify both capabilities in actual metadata for omitted addresses, explicit
wildcards and inherited listeners. Compare the four mutation verbs with the
upgrade predicate for plain and TLS requests. Keep the real loopback PTY
upgrade and the browser terminal scenarios as separate integration checks.

## PC workspace file preview (F-140 / C-005)

Task-workspace acceptance (`C-052`): run the `task-binding` TLC group alongside
`go test -race ./internal/engine -run 'Test(RedirectedManagedParents|DeletingProjectCannotRemove|LegacyManagedWorkspace|ManagedDirectoryRejects|TaskBinding)'`.
Replace the managed parent with a link to an independent directory. Check the
actual files and database after refused creation, reads, terminal resolution
and project cleanup, including a matching project name in the replacement.
The loopback model test runs the real
manager and write tool in two tasks with the same filenames. Backup tests
exercise source paths retained after membership changes and exclusion of live
tasks. `frontend/e2e/task-workspace.spec.ts` drives the production file API;
the paired-phone scope case in `mobile/e2e/file-preview-controls.spec.ts`
checks the UI's root-bound file requests and original download bytes.

`frontend/src/lib/file-preview.test.ts` checks actual streamed-byte limits,
UTF-8/binary classification, safe image MIME selection, cancellation and failed
HTTP reads. The file-preview hook/component and Files-tab unit tests cover
loading, refresh, conversation ownership, closing and safe text rendering.
Selecting a directory keeps a file-manager button visible for that folder
when reveal is available. Other directories carry the same button hidden
until the row is hovered. Activating it does not expand or collapse the row,
and the button stays absent when reveal is unavailable.
plus image zoom limits, actual-size/fit switching, disabled loading/error
controls and reset on refresh or changing images.
`frontend/src/lib/documents/html-artifact.test.ts` drops SVG `href` and
`xlink:href` targets that point at the app, another loopback port, or a path
outside the workspace, and keeps a remote `https` image.
`frontend/src/lib/documents/zip.test.ts` rejects stored and deflate entries
whose output is larger than the declared uncompressed size, including a
declared size of zero.
`frontend/src/components/app/workspace-file-preview.test.tsx` lists every
matching path when a finished answer names a file that exists in more than
one place, and opens only the path you choose.
The Windows case in `frontend/e2e/task-workspace.spec.ts` uses Chromium
with the desktop shell flag and a Windows platform value. It leaves
`results/` empty and follows the backslash path in the request paragraph of
the completed answer. The worker reports repeat that path. The case opens
the CSV under `work/results/`, checks the table, and compares the downloaded filename
and bytes with the fixture. Verify the native download UI separately on Windows.
`frontend/e2e/conversation.spec.ts` clicks a workspace path in a finished
scripted answer and checks that the file preview shows that file.
`frontend/e2e/file-preview.spec.ts` creates conversations and uploads fixture
bytes through the real loopback API without a model turn. It opens Markdown
from the file tree by click and Enter, checks rendered/source switching, syntax
highlighting and Escape focus return, renders HTML in a sandboxed artifact
without same-origin access, keeps SVG files as source, renders CSV as a table and a
DOCX heading, verifies a
PNG's decoded dimensions, saved MIME and unchanged download bytes. The image
case measures actual rendered dimensions after zooming, switches between 100%
and fit, scrolls enlarged images to their edges and checks that controls stay
reachable in a narrow window and fit reset on refresh/reopening. The suite also
tests refresh after deletion/replacement and after equal-size writes with the same
Last-Modified time. A short-window case waits for the entrance animation to
finish, checks that long GFM tables stay inside the preview, and captures the
reached screen.

For C-020 run the `file-transfer` TLC group alongside `internal/remote` file
tests and phone `remote-files`, `media-range` and `file-browser` suites. Force a
same-size rewrite with a distinct modification time, a missing revision, root
drift, abort during final progress, and unmount between listing pages. Check
both the returned bytes and whether any further RPC was sent.

The DuckDB cases in `frontend/e2e/file-preview.spec.ts` and
`mobile/e2e/file-preview-controls.spec.ts` exercise the bundled worker against
real database bytes. The fixtures can be regenerated in an empty directory
using `frontend/e2e/fixtures/preview-duckdb.sql` with DuckDB 2.0.1. Cover both
storage formats, scoped byte ranges, table and page changes, quoted identifiers,
exact large integers, NULL, empty tables, excluded views, refresh, malformed
input and unchanged downloads. The component tests also check delayed pages,
failed queries, timeout, retry and disposal. Replace a database while it is
open with a same-size fixture retaining its modification time, change catalog
order and check the next page by schema and table name. Cover replacement
with an empty catalog, shortened tables, concurrent checkpoint changes,
bounded retries and worker termination while the grid is still displayed.
Hold the post-read header check and confirm a rewritten catalog is not shown.
Verify table totals and query totals across pages, including empty results,
a quoted identifier, a CTE and WHERE shorthand. Put the sole NULL on the
second page and check the full-result percentage on both pages. Reject
writes, multiple statements and external reads in the actual WebAssembly
worker, then run a valid query and compare the downloaded bytes. Check
draft vs applied SQL, missing tables, counts beyond the JavaScript safe
integer range and percentage rounding in the focused unit tests.

The audio cases in `frontend/e2e/file-preview.spec.ts` and
`mobile/e2e/file-preview-controls.spec.ts` open a four-second PCM WAV from
the file list and verify metadata, actual playback, close while playing, and
unchanged downloaded bytes. The phone fixture spans multiple file chunks and
returns generic binary MIME for the WAV. A malformed recording checks the
playback error and download fallback. The desktop suite also opens a real
AAC M4A with both audio and generic MP4 container MIME labels and
verifies decoding and playback on browsers with AAC support.

The table-layout case measures actual rendered Latin and Chinese short labels
beside long prose at two window widths, keeps long code tokens inside the
preview, and scrolls a multi-column table to its final cell while retaining GFM
alignment. `mobile/e2e/markdown-table.spec.ts` exercises the same behavior in
submitted phone messages at 320px and 430px. These are layout assertions, not
just checks that the table has an overflow wrapper.

Run with an exclusive port, data directory and evidence output, as described
in the concurrent Playwright section above. These browser checks exercise the
shared desktop/Web React flow; they do not establish native Wails acceptance.

## Trace snapshots and protected event text (F-160 / C-012 / C-061)

`trace-projection-*` models one concurrent update, the record owner, known
and unknown generations, and the three event display paths. Run the race
tests matching `Trace` in `./cmd/zwai`, `./internal/server`, and
`./internal/store` plus `TestPhoneDoesNotExposePrivateGraphTextBeforeClippingOrOnReplay`
in `./internal/remote`. The CLI test commits through a second connection
between reads. The phone test covers the actual encrypted watch, log and
expanded work, together with live frame encoding. A synthetic marker must
stay available to recovery without entering diagnostic text.

## Workspace uploads (F-140 / C-004)

`upload-publication-*` checks exclusive creation, exact name selection,
publication and cleanup in a bounded model. Run the race tests for
`internal/engine`, `internal/server`, `internal/remote` and `internal/app`.
`TestFailedUploadDoesNotLeaveBytesOrClaimAnotherFile` changes the workspace,
directory or entry during a real write. HTTP tests include a truncated
multipart spool and metadata failure. The phone test uses two names and a
dangling link. The desktop pull test exercises a local peer file service
and a multi-chunk transfer. It does not contact a live gateway.

## OCR command

Run `go test -race ./internal/{engine,provider,remote,server,store} -run 'OCR|TestQueuedImageReaches|TestGatewayFunctionalCatalog'`.
Inspect actual OCR and conversation HTTP bodies, including later questions.
Check ordered multi-page output, blank pages, failed-page and processing-only
retry, Stop, missing authorization, recovery, and clipped Unicode RPC reads.
Reject missing or truncated completions and verify no partial batch reaches
processing. Check that a refused first phone request preserves uploads and
an event insert failure rolls back the new thread. The adjacent ordinary-image
case must retain the selected image bytes.

Build the frontend and run `ZWAI_E2E_IMAGE_GENERATION=1 npm run e2e -- generated-image.spec.ts`
from `frontend` with an isolated port, data directory and output directory.
Run `npm run e2e -- image-generation.spec.ts` in `mobile` for paired and direct chat.
Check the slash menu, missing input, draft preservation, page copy, reload and
a follow-up without image parts. Use `npm test -- ocr` in each frontend for
page replay, retry and text expansion cases. Direct phone tests pass repeated
deltas, final snapshots, premature EOF, and denied requests through the stream
decoder. Verify the exact transcript once, without image parts, on a follow-up
after processing fails and the conversation reloads.

## Decodable image input and sent-image preview (F-140 / C-028)

`vision-labels-*` distinguishes the type used at send time from the kind
retained on reload. The direct phone Playwright suite in
`mobile/e2e/direct-image-generation.spec.ts` checks the actual chat and
Responses request bodies against a decodable JPEG and verifies that reload
keeps only the input attachment metadata. The provider is a local fixture.

The `vision-*` and `staged-input-*` TLC cases exercise refusal, replay,
exclusive claims and retry. `internal/engine/input_integrity_test.go` checks
same-dimension substitution at real model HTTP, OCR, preview, queue and edit
boundaries, plus linked directories and partial write cleanup. The paired
tests in `internal/remote/put_vision_test.go`, `internal/remote/composer_test.go`
and `internal/remote/input_images_test.go` include competing claims, mixed
uploads, deletion before send without a model change, invalid delivery
parameters, failed attachment storage and a changed file on a later chunk.
Run `TestRejectedPhoneDestinationAndDeliveryKeepUploads` alongside
`TestInvalidDeliveryCannotReachAdmission` for the shared validation rules.
The HTTP draft and turn tests
reject a truncated PNG before replacing the saved text or admitting a turn.

`internal/engine/image_input_http_test.go` holds a conversation request open,
queues a PNG with OCR configured, and observes the actual model HTTP requests
when the queued turn runs and when a later turn reads the history. It verifies
model names, caption, MIME, original bytes and decoded dimensions. A separate
case sends a normal image on a Gateway that grants conversation only.
`internal/engine/image_ocr_test.go` checks that an explicit extraction sends
only the selected stored bytes to the authorized OCR model over HTTP, keeps
the result out of conversation history and refuses an unavailable role.
`frontend/e2e/image-input.spec.ts` exercises explicit selection, an unavailable
OCR response and result display. `input-thumbs.test.tsx` checks that closing
the preview cancels its own request.

`frontend/e2e/fixtures/vision-photo.jpg` is a valid JPEG (684 bytes, 16x12), not a three-byte magic marker. `frontend/e2e/image-input.spec.ts` checks MIME and unchanged base64 through submission, exact stored bytes, Trace references, natural dimensions and reload. `composer-image-drop.test.tsx` owns the corresponding component behavior; the large conversation/composer suites keep their other responsibilities. A visible img element or src alone does not prove decoding. The default offline provider does not prove image semantics; independent keyless loopback acceptance can inspect actual OpenAI image_url transport without using a real model.

`frontend/src/components/app/input-thumbs.test.tsx` covers selected-image identity, mouse/keyboard opening, loading/error states and closing with focus returned to the thumbnail. The sent-image browser path in `frontend/e2e/image-input.spec.ts` uses decoded stored images, checks proportional viewport fitting and verifies that the selected image opens again after reload. `frontend/src/App.test.tsx` exercises the actual window capture handler with a mounted Radix dialog: Escape closes the preview before a Find bar underneath it, and repeated Escape after either closes never calls interrupt. It also covers a focused composer, closed dialog remnants, the explicit Stop button and unchanged unrelated shortcuts. `frontend/e2e/shell.spec.ts` verifies Find dismissal during a running turn, repeated Escape keeping that turn active and the Stop button ending it (`F-130` / `C-002`). Desktop and Web share this component; a browser run does not by itself claim a native-window acceptance result.

`frontend/e2e/fixtures/preview-landscape.png` is a deterministic 1200x800 PNG used to prove enlargement beyond the thumbnail, proportional fitting at several viewport sizes and unchanged stored bytes. Geometry checks wait for the dialog's entry animation to finish after a resize. Backdrop dismissal also waits for a visible, entered dialog before clicking outside; an immediate raw coordinate click can race Radix's deferred outside-pointer listener.

```bash
cd frontend && npm test -- src/lib/paste-image.test.ts src/lib/composer-drop.test.ts src/components/app/composer-image-drop.test.tsx src/components/app/input-thumbs.test.tsx src/App.test.tsx
cd frontend && npm run e2e -- image-input.spec.ts
cd frontend && npm run e2e -- shell.spec.ts
```

## Forked worker role boundary

`go test -race -run 'TestForkedWorkerDoesNotReceiveManagerSystemInstructions|TestForkContextOmitsSystemOnlyAndEmptyConversations' .`

The regression observes actual model input through Registry and ADK for both
`SpawnForked` and the manager lifecycle tool. A `spawned` event only carries the
worker instruction and cannot prove that the separately injected conversation
seed excludes manager System/personality. Check retained user/assistant/tool
evidence, empty/System-only history, manager input immutability and unchanged
same-role resume formatting. Do not infer actual model behavior or memory
quality improvement from this deterministic payload test.

## Shared model recovery backoff (`C-029`)

`TestChatStreamHeartbeatsDoNotExhaustTheDecoder` uses the real Pool, Chat
adapter and HTTP server. The server sends a long sequence of ordinary comments,
a comment split across internal read buffers, or empty and whitespace-only
`data:` lines before valid output and `[DONE]`. The original request completes
once. `TestChatHeartbeatsRetainRealStreamFailures` asserts that malformed JSON
and missing completion still fail. The held-socket error test requires the
structured error to arrive before the request is closed. `TestModelBackoffRecoveryReopensAfterUsefulProbeContent`
keeps a sibling blocked after heartbeat traffic until the probe decodes model
output. The existing body-idle test holds a heartbeat-fed sibling open while a
silent probe times out.

`models/provider/ChatHeartbeat.tla` models this separation between wire
activity and model progress. The finite case table restores the Chat SDK's
empty-message exhaustion and empty-data decoder errors. It also checks loss
of an explicit error frame's separator, premature admission and seven
reachability probes. See
[the Chat heartbeat model scope](../models/provider/README.md#chat-completions-heartbeats).

The 2026-10-26 local content-admission candidate passed the complete provider
package with `-race -count=1` at 96.5% statement coverage. The gate, admission,
content predicate and Generate/Stream wrappers reached 100%; the Responses
event handler reached 97.7%. These are local checks, not a release or native
desktop acceptance. The previous completion-only probe test failed at the
new early-admission assertion before the implementation change. An overlay
of the old Responses completion handler also reproduced tool output escaping
before a contradictory error/completed event was rejected.

Before this integration, the local provider race audit reported 96.0% package
coverage and Pool.Get at 93.3%; the 2026-10-21 remote audit reported 95.3% package
coverage. Its shared gate, admission/classification, HTTP reconnect adapter,
Generate/Stream wrappers, stream-completion observer, engine wait recording
and call-recorder dispatch reached 100% target statement coverage in focused
race runs. These are separate pre-integration observations, not coverage of
the merged candidate, which requires a fresh run. The 2026-10-19 loopback 502
browser run observed HTTP arrival gaps of 5002ms and 10003ms for the ordinary
model-error three-call budget; rerun that fixture for the merged candidate.
The immediate, confirmed gateway routing refusal below has a separate recovery
policy and does not consume this ordinary budget.

`internal/provider/route_rejection_test.go` checks the actual HTTP adapter's
recognition of a routing refusal: status 503, a completely read JSON body of at
most 4096 bytes, exact `error.code: provider_unavailable` and
`error.message: no healthy provider can serve this model`, received within the
configured first-byte budget. Other statuses, malformed/oversized bodies,
different or missing error fields and delayed bodies retain ordinary failure
handling. `internal/provider/route_recovery_test.go` verifies that repeated
confirmed refusals wait through the shared origin gate in
one logical Generate/Stream call; each HTTP attempt retains its own call record,
and a successful probe response is consumed without another send.
`internal/provider/route_recovery_protocol_test.go` checks the same behavior
through Responses, origin aliases/cache invalidation, and isolated policy calls
that neither wait nor mutate origin health. A refusal fully observed before
Stop remains outage evidence for optional post-turn admission.

`internal/engine/gateway_mcp_http_test.go` runs the real desktop account model
adapter, Registry and ADK against a Gateway wire fixture. Chat and Responses
keep the managed preset route and standard answer format. A structured hosted
MCP failure ends the original turn after one manager request, including a Chat
502 that previously caused two replays. The test counts requests, correlates
each failure with its Gateway request ID in Trace, and checks that the turn
emits no local tool, retry or backoff events. The fixture verifies the client
boundary. Gateway execution and settlement need independent evidence.

`internal/engine/gateway_responses_continuation_test.go` drives the PC manager
through the real Registry, ADK, and HTTP adapter with a Responses Gateway
fixture. It checks request bytes and full-history rebuild after an expired ID,
continuation after rebuild, and upstream cached-token usage in the call trace.
`internal/provider/responses_continuation_test.go` covers opaque replay and
paired tool results, changed model or tool policy, unavailable state storage,
native-mode negotiation, reasoning-content terminal verification and SSE
failures after admission. `internal/engine/gateway_responses_recovery_http_test.go`
uses the real Registry, ADK and Responses HTTP adapter to settle a file write
before each refusal. It checks a successful bounded replay of a proven
preflight store or pin refusal, no third send after an unsuccessful stateless
fallback, and no replay for an HTTP or SSE state commit failure. The same-turn
wire counts include the original tool-producing request. Each rejection keeps
its own validated request ID, HTTP status, phase and decision in Trace, and
the completed write and reported model usage are recorded once. With a pinned
route refusal followed by exhausted unpinned probes, the regression matches
the four individual rejected request IDs to the actual HTTP sends and keeps
the original route budget. The worker transport fixture checks rejection
attribution after resuming the same worker ID into a new generation.
`internal/provider/responses_recovery_test.go` cancels at the actual preflight
receipt after one HTTP request and verifies that the fallback is never sent.
The existing Gateway Responses model includes the post-execution 503 that
previously allowed a model retry and a witness for safe preflight recovery.
`internal/engine/gateway_logging_refusal_http_test.go` settles a file write
through Registry, ADK and loopback HTTP before a managed Chat Completions or
Responses `logging_unavailable` refusal. It checks two model work requests,
one write receipt, separate call accounting and one Trace diagnostic. The
Responses stream case keeps its HTTP 200 status. The provider classification
test covers untrusted correlation headers, private endpoints and identical
prose without the matching error code. The Gateway Responses model checks the
stop decision, restoration of the replay bug and reachability of the refusal.
Run `gateway-tool-events.spec.ts` with the opt-in managed browser fixture and
filter `desktop traces an ambiguous Gateway logging refusal once without replay`
to check the live named event and persisted Trace after reload.
Production first-text latency and actual
upstream KV hits require paired requests against the same live model with
equivalent history and a measured `cached_tokens` response.
On 2026-11-19, the local PC adapter and Gateway candidate were connected to
`qwen3.8-27b` through native Responses. Three alternating paired requests
measured median PC request sizes of 16,916 B for full replay and 263 B for
continuation. The corresponding Gateway outbound request sizes were 16,869 B
and 396 B. The first nonempty reasoning or text delta arrived at median 132 ms
and 96 ms, and the first visible text at 633 ms and 557 ms. The Provider
reported 9,696 cached input tokens in every follow-up and returned the expected
value defined by the inherited fixed instruction. The latency measurements
cover these three pairs on one model and route.
`internal/engine/route_recovery_http_test.go` drives StartTurn, Registry, ADK and
HTTP across more than two routing refusals, recovery, and Stop during cooldown
or an active probe. It checks the original turn/generation identity, actual
request count and absence of spurious model retries, generation interruptions
or post-turn model work while waiting. No additional recovery total deadline is
introduced; existing caller deadlines and worker watchdogs still apply.
`internal/engine/route_unavailable_test.go` checks that unavailable-origin
post-turn briefing/review do not send more probes or fabricate results, queued
work rechecks the origin, healthy alternate providers still run, and explicit
session-memory synchronization with a caller-owned context retains cancellable recovery. Manual `CompactThread` is exercised separately against a real 503 and retains its single-request failure policy. Local deterministic
skill folding with automatic model review disabled is not suppressed. These loopback fixtures
do not contact a real gateway or establish native acceptance.
Post-turn briefing, memory reviews and title calls explicitly disable continuous
route recovery while retaining shared gate admission, failure recording and
their existing deadlines. Their first routing rejection must return without
using those deadlines for repeated probes. Manual compact also disables route
recovery because its background context has no active turn cancellation owner.
`frontend/e2e/route-recovery.spec.ts` checks two rejected requests then
recovery in the original working turn, reload during cooldown, retained call
errors without model retry/generation recovery events, a third consecutive
refusal ending the turn with no later probe, and Stop with no later request
after the original cooldown. It uses a keyless loopback fixture and does not
establish recovery against a live gateway. Provider and engine tests cover the
same three-refusal cap on Generate and Stream.
The fixture disables composer predictions so auxiliary calls cannot change its
attempt counts, and binds the terminal error assertion to the generation notice.
`models/lifecycle/WorkerCollectionView.tla` (`make model-check`) checks the
desktop collection card against the server running flag. A pending pause stays
waiting or paused while that flag is set, even when the folded transcript flag
is idle. A decline is closing until the turn is idle, and only then uses the
stopped sentence. A peer notice does not settle either state.
`collection-view-transcript-gate` restores gating the pause on the transcript
flag and must break `RunningPauseStaysActionable`.
`collection-view-decline-idle` and `collection-view-decline-closing` restore
the idle sentence on a stored decline and must break `StoppedViewIsIdle` and
`DeclineWhileRunningIsClosing`. The reach witnesses keep a divergent live
pause, a closing decline with a later peer notice, and the idle stopped
sentence reachable. The model does not check worker cancellation time or that
the React card reads the same store field.
`models/lifecycle/WorkerCollectionAdmission.tla` checks the same wait's
admission. The resume receipt withdraws the in-memory waiter before the
runtime lock is released, a later decline is not stored, and a durable Stop
still blocks the resume. `collection-admission-release-later` restores the
post-unlock window and must break `AdmissionClosedAfterResume`.
`collection-admission-decline-skips-log` restores appending the decline
without reading the stored resume and must break `NoDeclineAfterResume`.
`collection-admission-stop-ignored` must break `StopPrecedesResume`. The
reach witnesses keep a committed resume, a decline that wins first, a refused
late decline, and a Stop that blocks the resume. The model does not check
worker execution time.
`models/lifecycle/GoalFinalWorkerWait.tla` checks the last automatic goal
continuation separately from that one ordinary wake. A known running generation
may be waited again after resume, without a human card, and finishing during
that wait does not stick. An ordinary turn still gets one automatic wait; its
next running yield is a human pause. `goal-final-wait-freeze-human` spends the
goal wait on the first completion and must break `RunningGoalDoesNotAskHuman`.
`goal-final-wait-freeze-stuck` must break `GoalFinishDoesNotStick`. The reach
witnesses keep two goal waits, the ordinary human pause, a stop before
collection, and a collected goal reachable. The model does not check worker
execution time or the Go registry's generation identity.


`models/provider/RouteRecovery.tla` (`make model-check`) checks one logical
call: three confirmed refusals end it, a success or Stop or a different error
ends it earlier, and the capped refusal does not start a model retry.
`route-unbounded` restores the pre-cap loop and must break `RouteRefusalStops`.
`route-exhaustion-retries` restores treating that capped refusal as another
model retry and must break `NoRetryAfterExhaustion`. The `route-reach-*`
witnesses keep those outcomes reachable. The model does not check cooldown
timing, shared-origin admission or that Go keeps each action atomic.

`internal/provider/backoff_test.go` uses `testing/synctest` to assert the actual
5/10/20/30-second sequence without wall-clock sleeps. It covers one recovery
probe, healthy concurrency, stale in-flight replies, cancellation, renewed
cooldown notifications and idempotent release. `model_backoff_test.go` exercises
classification and recorder/context wiring; authentication/parameter errors
cannot add failures or prove recovery. `backoff_progress_test.go` checks content
admission without settling probe health, parallel and stale results, cancellation
after progress, and the current reconnect ticket under `testing/synctest`.
`backoff_integration_test.go` uses the
real Pool/SDK boundary with keyless loopback HTTP fixtures to verify
cross-role/model/provider and cache-invalidated calls, independent origins,
malformed successful streams and delayed/cancelled header reconnects. Cancelled
account-model waits exercise negotiated capability checks through the same
factory and must record no extra HTTP call. `internal/provider/capability_backoff_test.go`
checks account recovery through Chat Completions and Responses, both Generate
and Stream, preserving gate/caller identity, source-policy checks and revocation.
`models/provider/CapabilityAdmission.tla` retrospectively captures the nil-gate
composition fault and the incomplete nil-guard-only repair. Its 15 registered
checks cover five safety invariants, the known fault, seeded guard removals and
eight reachability witnesses. Real HTTP regressions allow switching during
an already-admitted stream and refuse a removed role while the source remains healthy.
See [the provider model mapping and bounds](../models/provider/README.md).
After an
initial 503 and cooldown, a probe remains open: before its first decoded nonempty
body, reasoning or tool-call delta, a sibling role/model request must not reach
the server; after that delta, it must arrive before the probe finishes. Headers,
role-only/empty deltas, usage-only frames and error frames cannot release it.
Parallel successes and failures during the open probe cannot reset or advance
the failure streak, and late results cannot rewrite a newer generation.
`internal/provider/backoff_progress_http_test.go` also drives a real configured
body-idle timeout after content has opened admission: the failed probe renews
cooldown while an already admitted, heartbeat-fed sibling stream stays alive.
An actual Chat Completions HTTP probe ending after valid deltas but without
`[DONE]` or finish reason must fail with `io.ErrUnexpectedEOF`, retain received
usage and renew cooldown for the next request without cancelling already
admitted siblings. Complete `[DONE]`, `stop`, `length` and `tool_calls` responses
preserve usage and clear failures only at the final result; non-streaming
Generate also waits for its complete result. `stream_completion_test.go` verifies exact unchanged
bytes, fragmented/large frames and false terminator matches. Closing an Eino
reader alone retains a silent probe; canceling its request context releases it
without clearing failures. A header reconnect following a cooldown longer than
the header budget still gets a fresh response-header budget. These are service-
failure fixtures, not scripted success claimed as retry evidence.

`internal/provider/stream_terminal_order_test.go` blocks the real recording
wrapper's callback and uses `testing/synctest` to prove receive errors,
truncation, caller cancellation and normal EOF cannot reach the consumer before
that callback completes. It asserts one attributed record with all received
usage, and retains one record if the consumer closes while persistence waits.
The receive-error, cancellation and truncation cases failed before the ordering
fix; the actual HTTP truncation/completion fixtures above retain the adapter
and shared-gate coverage.

`internal/engine/model_backoff_test.go` asserts actual agent/turn provenance and
that waiting creates no LLM call or usage pulse, while actual and auxiliary calls
retain their accounting and storage failures cannot emit usage.
`frontend/src/lib/transcript-backoff.test.ts`
checks SSE subscription, replay, localized human text and no invented workers.
Late waits after a scheduled check finishes quietly remain hidden from Chat while their
raw Trace events are retained. `internal/provider/backoff_responses_test.go`
exercises the actual Pool/Responses boundary, including reasoning, output caps,
cloud-tool receipts and cancelled admission producing no invented model call.
`internal/provider/backoff_progress_responses_test.go` checks Responses probe
content and the non-streaming Generate boundary through both protocols.
Responses probe content may release concurrent admission, but only a legal
`response.completed` accepts its final success; a raw `[DONE]` does not. The
isolated classification HTTP fixtures retain timeout coverage with no origin
`model_backoff` observation or change to the origin failure streak.
The opt-in `frontend/e2e/api-error.spec.ts` measures actual HTTP arrival gaps on
502 (at least 5s then 10s), and checks the original turn, Chat, Full log and reload.

`TestGatewayTurnRenewsDiscoveryAfterSettledTool` interrupts bootstrap twice
during a real engine turn against a loopback Responses server. After advancing
the discovery clock, verify a single stored write result, one continuation
carrying that result, no model retry and a completed original turn. A 403
on renewal or Stop during the wait must preserve the receipt and send no
continuation.
`internal/provider/discovery_retry_test.go` covers the 5s and 10s waits,
recovery by a concurrent refresh, exhaustion, cancellation, revocation during
renewal or a wait, and discovery interrupted before an HTTP reconnect.

`internal/remote/account_scheduled_retry_test.go` truncates a real account
catalog response during a scheduled check's origin cooldown. The manual clock
releases the wait after the failed refresh is published. The test checks that
the retry renews its grant, sends both remaining Responses requests, and keeps
the original transport reason in the failed turn, schedule run and call trace.
The provider tests also cover a refused or canceled discovery recheck and
verify that it releases the probe while retaining the origin's failure streak.

`internal/engine/responses_incomplete_http_test.go` drives the Registry, ADK
and Responses adapter over HTTP. It checks the public error, generation cause,
and Trace request ID, and verifies a streamed write does not reach the workspace
when the terminal status is incomplete. `internal/provider/responses_stream_test.go`
also covers non-streaming incomplete results and cancellation after the terminal
frame was decoded.

```bash
go test -race ./internal/provider -count=1 -coverprofile=/tmp/provider-backoff.cover
go test -race ./internal/engine -run 'TestModelBackoff|TestEmptyGatewayResponse'
cd frontend && ZWAI_E2E_MODEL_API_ERROR=1 npm run e2e
```

This preserves the original manager retry count and worker watchdog budget;
no real model or external service is used. It does not certify another client's
retry behavior or impose a server-wide request limit.

## Provider Responses and cloud tools (`F-175` / `C-030`)

`TestGatewayToolLifecycleWhileModelStreamWaits` holds open a negotiated Gateway
Responses stream. It expects two named starts and one success before releasing
the deadline failure. It checks the remaining tool failure, the parent model
terminal and single-call accounting. The desktop web regression checks the
visible lifecycle while the request is held and after the transcript reloads.
It checks localized FOFA titles and query templates, preserved failure details,
title-and-status-only account/audit cards without parameters, and expandable public input on an unmapped tool.
Unit and component tests (`frontend/src/lib/cloud-tool-arguments.test.ts` and `frontend/src/components/app/cloud-tool-notice.test.tsx`) cover raw parameter fallback, missing parameters, and title-only aliases. The
paired and direct phone cases in `mobile/e2e/reasoning-fold.spec.ts` and
`mobile/e2e/phone-account-mode.spec.ts` check
inline progress, mapped public parameters, failure details and folded inputs.
`mobile/src/lib/gateway-tool-events.test.ts` checks exact digits and boundaries
of the opted-in input object in a direct stream.
The desktop case toggles both live delegation trees with one click and reopens their
records from elapsed time after completion and reload.
The parallel delegation cases in these desktop and phone specs check separate
thoughts, child tool rows and Markdown answers for the same display name,
including after conversation reload. The failure cases keep the tool's public
error detail on its own row while the sibling and parent finish. The paired
mobile reducer test in `mobile/src/lib/transcript.test.ts` replays the durable receipt shape and
checks that a repeated fragment is ignored and a failed tool stays with its parent.
Run it from `frontend` with separate assets and a free loopback port.

`TestGatewayStreamLossDoesNotReplayObservedHostedWork` drives a negotiated
third-party account through Registry, ADK and loopback Responses. An EOF, a
malformed frame or a reported failure with transport-like wording after a
matching hosted call leaves exactly one manager POST. Foreign or absent
receipts retain a normal recovery path. Provider text that describes remote
context or iteration limits keeps the original failure and request identity.
The desktop browser test checks the
completed receipt, parent interruption and request count after a page reload.
`TestResponsesHostedFailureKeepsItsCauseWhenObserverCancels` delivers Stop
from an observer after decoding the failure.

Phone-direct Vitest covers fetch and native stream ports with Web tools off,
ambiguous POST loss, explicit fallback refusals and successful terminal
release. The account browser cases preserve a partial answer and a settled
hosted-tool receipt across reopen. The `GatewayResponses` and
`GatewayCompletion` model families document the modeled bounds and failing
variants in [the provider model notes](../models/provider/README.md).

```bash
evidence_dir=$(mktemp -d)
npm run build -- --outDir "$evidence_dir/dist"
ZWAI_E2E_GATEWAY_TOOL_EVENTS=1 ZWAI_TOOL_EVENTS_ASSETS="$evidence_dir/dist" \
  ZWAI_E2E_PORT=8820 npm run e2e -- gateway-tool-events.spec.ts --retries=0 \
  --output "$evidence_dir/playwright"
```

Use keyless loopback fixtures, never a real model or network service:

```bash
go test -race -timeout 25m ./internal/config ./internal/provider ./internal/server ./internal/engine
cd frontend && npm run lint && npm test && npm run build
ZWAI_E2E_BUILTIN_TOOLS=1 ZWAI_E2E_PORT=8819 npm run e2e -- builtin-tools.spec.ts
```

`internal/provider/responses_continuation_test.go` covers capability negotiation,
response acknowledgement and replay fallback. The PC engine test
`internal/engine/gateway_responses_continuation_test.go` exercises actual
manager turns through the Responses HTTP adapter. It checks the first
`developer` message, incremental bytes and cached usage, stale-ID rebuild,
and a fixed instruction edit that starts a new chain.

`internal/config/provider_tools_test.go` and
`internal/server/settings_provider_tools_test.go` verify old configuration,
protocol/type errors, nested parameter round trips, omission/clearing, API key
masking and refused writes. `internal/engine/responses_spawn_replay_test.go` verifies the actual Registry/ADK
boundary keeps merged refused-spawn calls paired without resurrecting discarded
calls from raw Responses metadata. `internal/engine/builtin_tools_test.go` drives the
actual Responses HTTP adapter and Eino manager: cloud and local declarations
coexist; hosted calls never execute locally; usage, sources and attributed
receipts persist once in the original turn. `internal/engine/gateway_reasoning_segments_test.go`
drives a multi-batch hosted-tool Responses fixture and requires incremental
`reasoning` rows with a shared `message_id` and distinct `reasoning_segment`
values in causal order, including a late cumulative delta after the tool
boundary, a provider snapshot that ran ahead of the notification consumer,
and a retained worker whose segmented output continues across a replaced
manager accumulator, including a later hosted-tool batch on that continuing
output. A later checkpoint of that same segment replaces the
growing paragraph on PC and phone without rewriting the first thought.
Deleting the conversation must release that cursor. `frontend/src/lib/transcript-gateway-reasoning.test.ts` and
`mobile/src/lib/transcript-gateway-reasoning.test.ts` replay live, collapsed
and stored history on PC and phone, and keep unsegmented legacy rows merged.
`frontend/e2e/work-fold.spec.ts` expands a completed hosted-tool process and
reloads it, requiring each thinking paragraph to stay between the cloud-tool
batches that produced it.
`internal/provider/gateway_tool_events_test.go`
keeps `tool_result.v2` off the live chat projection until completion, admits
result frames up to the 32 KiB payload limit, and
`internal/store/graph_evidence_builtin_test.go` /
`graph_evidence_builtin_residual_test.go` with
`internal/engine/graph_gateway_sources_http_test.go` require that a completed
citable Gateway/`mcp_call`/hosted-output body appears in `read_graph` sources
and can settle the first `update_graph`, while status-only or query-only
completion stays out of sources. Semantic clipped windows keep the full-event
digest available after write.
The opt-in browser test checks
clickable sources, Trace Full log and reload through the real server with a
keyless local Responses endpoint. Default `make e2e` remains offline scripted.

Responses streams retain ordinary text deltas, function argument pairing,
non-strict optional function parameters, encrypted reasoning, HTTP/stream error
origin and context cancellation. The framework's plain StreamReader.Close does
not expose a transport-close hook: it is observed at the next publication;
request context cancellation or the configured silence timeout bounds a quiet
upstream. User Stop uses context cancellation. Quiet scheduled checks hide cloud
notices in Chat while retaining their full metadata in Trace.

`internal/provider/responses_transport_test.go` exercises a Responses request
over real HTTP. Gateway-forwarded comment, empty-data and name-only heartbeats
allow the next response to complete. A delayed idle callback injected at its
entry after fresh bytes cannot close the live response. A genuinely silent body
after a completed hosted-tool receipt retains both the receipt and the typed
idle error. When the server consumes the entire negotiated POST and withholds
headers, the typed first-byte timeout retains its configured duration and the
server observes exactly one request. The ordinary provider test still exercises
the legacy one-reconnect path.
`models/provider/ResponsesTransport.tla` covers the old callback and frame
handling, with separate counterexamples and completion, expiry and cancellation
witnesses in `make model-check`. `GatewayResponses.tla` checks the ambiguous
header-timeout replay.

`internal/engine/responses_budget_test.go` regresses replay without billed usage:
ASCII/CJK/emoji hosted output and encrypted reasoning are included using the
larger of the visible estimate and actual filtered Responses replay JSON. Shared
text is not counted twice and removed calls do not inflate the request. The
Registry/ADK loopback test observes compaction before the HTTP request, preserving
the current human request and briefing. Existing billed-usage precedence remains
unchanged; this test does not establish its accuracy for arbitrary providers.

## Question option IDs and recommendations (`F-130`, `F-220`, `C-002`)

`frontend/src/lib/transcript-ask.test.ts` and `mobile/src/lib/ask.test.ts`
regress label-only, blank/invalid and normalized explicit option IDs.
`mobile/src/components/ask-card.test.tsx` checks that a label-only choice submits
its original label. `frontend/e2e/plan.spec.ts` uses the real offline manager
and host tool with an omitted option ID, verifies the live form and pending
form after reload, submits that option into the same turn, then reloads the
settled answer. The trace retains the raw call and matching result. The same
flow verifies that the recommended choice appears first with its rationale,
requires an explicit selection, and keeps its original label when submitted.
`mobile/e2e/ask-restart.spec.ts` checks recommendation order, rationale and
submission in a recovered phone question. The HTTP and process restart
regressions check that the recommendation and its description travel with
the original call.

```bash
(cd frontend && npm test -- src/lib/transcript-ask.test.ts)
(cd mobile && npm test -- src/lib/ask.test.ts src/components/ask-card.test.tsx)
(cd frontend && ZWAI_E2E_PORT=8936 ZWAI_E2E_DATA_DIR=.e2e-ask-options npm run e2e -- plan.spec.ts --output=test-results/ask-options)
(cd mobile && ZWAI_MOBILE_E2E_PORT=43188 npm run e2e -- ask-answer.spec.ts ask-restart.spec.ts --output=test-results/ask-options)
```

Browser checks validate the shared Web UI and do not establish native-window
acceptance or update an already running engine.

### Urgent publication authorization (F-430 / C-010)

`tools/test_release_urgent.py` and `tools/test_release_ios_urgent.py` verify that
only a nonempty current `--urgent-reason` relaxes aggregation or the local
TestFlight daily limit. Source/workset/native/signing/remote gates remain in
force, saved reasons do not authorize later runs, and check-only runs do not
write publication receipts.

### Phone conversation loading (F-220 / C-006)

The running-tail case serves only live thinking and tools in the watch
window, with the running turn omitted from the completed summaries.
Opening or reopening must highlight the running turn, recover its prompt
preview without inserting history into the transcript, and still let a reader
jump to an earlier prompt. Both current and legacy summary shapes are tested.

The Chat and PC tab-strip browser case uses reduced motion so the selected PC
is brought into view before the test scrolls the strip in both directions.

The legacy turn-navigation case strips the prompt previews from the PC
snapshot. Its phone must populate earlier labels through compact history
without loading those messages into the transcript. At 320 CSS px with
seven turns, the preceding button must fit and accept a coordinate tap
after jumping from turn seven to turn six. The corresponding packaged iOS
case uses `history=compact&many-turns=1&split-history=1` with
`testPreviousTurnRemainsFullyTappable`. The fifth turn's reply arrives on the
first page and its prompt on the next. Browser coverage checks both tapping
the turn directly and tapping after **Earlier** has already shown the reply.
Another case moves
the strip horizontally, changes composer settings while reading the same
turn, and verifies that a subsequent transcript scroll resumes following.
Use `IOS_LAYOUT_QUERY='/?mock=1&tick=0&history=compact&legacy-turn-previews=1'`
with `ios-conversation-open.swift` for
`testLegacyTurnPreviewsStayBrowsableBeforeJumping`. It swipes the actual
navigation strip and taps an older preview in the packaged iOS app.

Packaged native conversation-loading entry points are
`mobile/e2e/ios-conversation-open.swift` and
`mobile/android/app/src/androidTest/java/com/lubyruffy/zwai/ConversationOpenTest.java`.
Use a disposable fixture with `/?mock=1&tick=0&history=hidden&pause=open`.
Require the history answer to appear automatically on initial entry, then Back
and a fresh opening of the same conversation; no Earlier input may establish
that opening result. Keep the original live-turn identity and collect PNG and
accessibility observations for both visits. Test manual Earlier separately when
more history remains. Android API 33 text polling reads the actual rendered WebView
DOM because its cached accessibility tree can omit a painted paragraph;
navigation and any manual Earlier action still use native accessibility clicks.
An unloaded body or null callback remains pending within the original poll.
Native fixture behavior supplements bounded-query/RPC and
Chromium/WebKit regression tests; it does not measure a real paired network,
prove cold-start performance or accept a future formal release package.

### Authenticated LAN transport (F-210 / C-006)

`internal/remote` Pairlink direct Go tests bind a hermetic `127.0.0.1/8`
listener through `useHermeticLAN`. They exercise real TLS frames, attach,
fallback and revocation without a host LAN peer or macOS Local Network
permission. Production still discovers private on-link addresses; a peer on
any advertised candidate subnet is admitted so same-host multi-homed hairpin
does not reset the socket.

`pairlink-lan-*` checks the finite handover protocol in TLC. It reaches
direct use and fallback after an uncertain write, and rejects late TLS
attachment, simultaneous task admission, use after authority expires, and
automatic write replay.

`mobile/e2e/lan-direct.spec.ts` opens the real PC host through the account
fixture's authenticated WebSocket and a pinned TLS TCP socket. The browser
bridge fixture replaces the OS socket adapter. It verifies large and near-cap
responses and reconstructs a multi-chunk file byte for byte while the relay
sees no large task replies. It then suppresses incoming TLS frames to exercise
silent loss without closing the gateway connection. The relay resumes the
same conversation with one copy of its history. Restore delivery and verify
the cable glyph and a new TLS watch. Separately deny the first socket open,
verify a usable relay list, restore connectivity and check that no new
gateway WebSocket was opened. The phone console reports `Pairlink LAN`
stage and bounded reason codes, never raw socket errors or credentials.
In the denied-open case require a phone socket failure and desktop
no-connection observation with the same nonempty attempt before restoring
the bridge. TestLANReportsExpiredOfferAndDirectLoss also exercises actual
TCP, TLS, attachment and post-attachment failures.
Use the browser case for
protocol integration and packaged iOS and Android for platform permissions,
socket ownership and network transitions.

On the same Wi-Fi and fixed fixture data, use the exact Mac and phone
candidates for 30 cold opens and 30 warm reads per path. Measure first
visible task list and transcript separately and record P50/P95 and payload
sizes for each pairing. Verify direct delivery of a 13 KB conversation,
an 18 KB list, a response near the plaintext frame cap, and a file with
multiple chunks and matching bytes. The relay must observe no task frames
while a confirmed LAN path is active. Exercise local-network permission
refusal, Wi-Fi isolation, a direct-only packet blackhole, route change,
binding revocation and account logout. Measure the time to restore reads on
relay and verify that a lost write response resolves to its original
receipt or an uncertain delivery, with one PC-side mutation.

### Engine fixture timing and Store ownership

Measure a complete engine run with `go test -race -cover -count=1 -json
./internal/engine`. Keep the package and command wall times, the complete test
set, coverage and host admission evidence. Per-test elapsed totals omit some
process work and must not replace package time. A timed subset is not a complete
engine result, and `-count=1` prevents a cached test result from becoming a speed
sample.

Engine fixtures use at most four concurrent preparation workers and a bounded
ready queue of independent disk Stores.
Every Store still runs the real constructor, migrations, search setup and WAL
configuration. It belongs to one test, is never recycled, and has its own
callbacks and directory. Explicit-directory fixtures keep their ordinary open
and reopen path. `TestMain` stops and joins preparation and closes unused Stores
before the process exits, so this work remains inside package timing. A failed
close retains its directory. Stop prevents new preparation admissions; an already
admitted `Store.Open` is joined rather than abandoned.

For a single-factor comparison, run the same selection and repetition count with
`-args -engine.store-prefetch=false` and then with
`-args -engine.store-prefetch=true`. This flag belongs only to the engine test
binary; do not pass it to `./...`. Include startup and final pool cleanup in both
samples, and retain all samples rather than selecting the fastest one.

`internal/timing` lets a fixture supply an instance clock to endpoint backoff or
durable answer recovery. Normal constructors retain real clocks. HTTP timeouts,
request duration telemetry and the scheduler clock remain separate. A manual
clock advances only registered timers; cancellation, probe generations, persisted
RetryAt and the original 5/10-second waits remain assertions. The real HTTP test
that waits beyond thirty seconds and checks its recorded duration stays in the
complete suite. No fixture changes the Go mock's default 1ms chunk pacing or the
explicit 18ms live-stream test.

A 2026-10-28 same-host sample with Go 1.26.1, `-race -cover -count=1`
measured 781.192s before these fixture changes and 348.830s afterwards for the
complete engine package. All 1,382 original top-level tests and 710 original
subtests ran with their original outcomes; the candidate added 21 top-level tests
and nine subtests. This is a measured 55.3% package-time reduction, not a stable
one-minute result. Command wall time was 784.78s and 359.20s respectively; host
queueing and source preparation are separate. Peak RSS rose from about 666MB to
1,016MB, so prefetch trades memory and extra preparation CPU for lower latency.
The largest three remaining serial test times alone totalled 68.80s, including
the unchanged real HTTP boundary. Further parallelization must first isolate
process environment and global state, rather than mechanically adding
`t.Parallel` or moving real-duration tests outside the measured suite.
The subsequent complete-repository race/coverage run passed with engine package
time 344.493s and 94.9% coverage. All changed production coverage blocks were
executed, and the new clock module was covered completely. The earlier baseline
printed 95.0% but did not retain a block profile; its 0.1 percentage-point
difference cannot be attributed to a particular pre-existing branch from those
rounded totals alone.

### Workspace web-fetch dependency regression

`internal/tools/webfetch_upgrade_test.go` runs the registered `web_fetch`
through `Build`, its advertised parameter schema and invocation/result wrappers.
Local HTTP and a counted renderer cover DataDome routing, ordinary authorization
errors and one-attempt failure boundaries without a browser or external site.
The controlled renderer verifies host context/option propagation; it does not
accept the real Rod browser path or establish protected-site access.

`TestAccountWebFetchTimeoutContinuesTheDesktopAgent` crosses the Desktop
registry and Gateway HTTP fixture and requires a sanitized `504 fetch_timeout`
under the original model call ID, a persisted tool trace and a completed turn.
The phone Chat and Responses tests in `mobile/src/lib/openai-client-web-tools.test.ts`
hold the first Fetch before headers until its own deadline and require
`web_tool_timeout` under the original call ID, one Fetch and a final model
answer. `mobile/src/lib/cloud-web-tools.test.ts` also exercises Stop,
an unreadable Gateway failure and the existing retry budget and refusal paths.
`mobile/e2e/cloud-web-tools.spec.ts` exercises both the Gateway 504 and
the client deadline in Chromium and WebKit, with failed tool activity
alongside the final answer and no turn error.
The same browser suite exercises a standalone Search `402 insufficient_balance`
and reopens the conversation to verify the persisted failure reason alongside
the answer. `openai-client-web-tools.test.ts` checks the original tool ID and
same-model continuation for Responses Search and Chat Fetch. The packaged
iOS case `testNativeDirectChatContinuesAfterWebBalanceRefusal` uses the account
fixture in Account mode and asserts one failed Search, the final answer and
zero PC connections.
The model-source E2E switches one signed-in account from its third-party
preset to the Gateway model and back, using identical visible model names.
The public Search receives a simulated third-party balance refusal, while
the Gateway source uses private Search and Fetch and passes both results to
its selected model. Phone unit tests cover missing capability negotiation in
automatic and explicit cloud modes.

### Android packaged account acceptance

`mobile/android/app/src/androidTest/java/com/lubyruffy/zwai/AccountLoginTest.java`
uses native accessibility actions against the packaged app and the system Browser.
API33 can retain a stale virtual accessibility subtree after a form expands;
the test reads the actual packaged DOM's labels, geometry and field values as
an observation fallback, then uses native touch and keyboard events. It never
changes application storage, injects a session or invokes business JavaScript.
`mobile/e2e/account-fixture` supplies a loopback-only synthetic CAS with actual
HTTP, PKCE, Browser consent, a real Pairlink relay and an Eino PC host. It never
uses a production Gateway identity or model. Its default PC is hidden so the test
must first complete a server-model answer without a PC connection. The same case
then selects the account PC without QR, checks an encrypted conversation-list RPC,
logs out and redeems an anonymous QR on a distinct loopback origin backed by
the same relay and PC. Host-scoped counters require one anonymous-origin
redemption, zero primary-origin redemptions and an anonymous-origin WebSocket.

Build the fixture with `go build -o /absolute/private/account-fixture
./mobile/e2e/account-fixture`, and build the release APK and an instrumentation APK
with a compatible signer. `mobile/scripts/android-account-native.py --help`
documents the runner inputs. It acquires the host validation lease, creates a
private headless API33 arm64 AVD and ADB server, installs the previous public APK,
upgrades to the exact candidate, and retains private command streams, screenshots,
accessibility trees, package/signature identities and cleanup receipts. Formal
acceptance requires a clean exact source SHA, `--version`, `--previous-apk`, a
non-debuggable candidate and packaged web assets matching the release build's
`mobile/dist`. `--development` permits harness debugging but always records
`formal_acceptance: false`. No shipping assets are patched by the runner.
The owned emulator has airplane mode enabled and WiFi/mobile data disabled;
the native case proves reversed loopback HTTP and a WebSocket upgrade still
work before opening the account UI. Its optional server form then selects the
fixture origin through real native input. The fresh default-screen assertion
proves no URL/Key is required; the later fixture flow uses that explicit QA
override and does not establish production Gateway connectivity.
On failure the runner retains final fixture counters and only allowlisted
native bridge metadata, never raw plugin options/results. The app may also
record the pending-login entry's existence as one Boolean; its content is never
returned or parsed for diagnostics. Run the log-filter regression with
`python3 -m unittest discover -s mobile/scripts -p test_android_account_native.py`.
`mobile/scripts/android-account-native.test.ts` runs the same real Python suite
through the regular Mobile Vitest entry, including a nonzero-discovery check.
Cleanup retains owned-child exits before process-group probes. Unknown probe
errors keep cleanup unaccepted within the original five-second deadline; even
already-absent private data cannot replace joined children, closed ports and
confirmed absent groups.
A child-stop failure still attempts the remaining owned children and retains the
first scenario error; formal acceptance also requires a successfully released
host lease. Cleanup errors and the final result remain separate receipts.

The case proves pending/rejected isolation with zero business requests, then
approved account bootstrap, server inference and owned-PC connection. Counted
307 targets and delayed responses also exercise the actual native transport:
account POST and model discovery refuse redirects, the account deadline aborts
the server request, and native model streaming refuses redirects and disconnects
on Stop. These assertions complement the installed-SDK fetch-patch unit tests;
neither fixture evidence nor a successful local APK build proves production
Gateway reachability or a public installer upload.

The Android runner also prepares an anonymous PC pairing and a personal model
through the previous public app's UI before upgrading it in place. The original
account case retains its 150-second budget; previous-data preparation and the
new `independentWebRoutesAndPermissionRecovery` case have separate 120- and
240-second budgets within the complete 720-second round. The Web case checks
independent phone/PC preferences, Gateway and personal-model Search/Fetch
continuations, credential/cookie isolation, a visible 403 followed by ordinary
chat with Web off, Stop cancellation, and the PC's persisted inherited route.
The browser and packaged-app Web cases verify that the chat surface has no
persistent Web settings strip and that users can change the preferences in
Device settings and return to the same conversation.
Counted loopback HTTP and encrypted RPC prove the execution paths in addition
to native screenshots. Gateway-stage receipts require zero personal-provider
calls and exactly one Search/Fetch. Direct-chat screenshots retain their initial
fold position and prove that real native scrolling exposes the answer above the
composer; this does not assert a new automatic-follow behavior.
`web_tools_test.go` verifies the fixture's own authority,
model-round, refusal and cancellation behavior.

On iOS, run the account-flow, split-stream and Web-routing methods in
`mobile/e2e/ios-gateway-account.swift` in separate fresh app containers.
`testNativeIndependentWebRoutesAndPermissionRecovery`
uses the same counted fixture contract and shipping controls. The existing
`mobile/scripts/ios-layout-fixture.py` supports `IOS_LAYOUT_PRESERVE_PUBLIC=1`
and `IOS_LAYOUT_PUBLIC` so the signed IPA's public web resources can remain
byte-for-byte unchanged while a private native wrapper selects only loopback
origin and locale before the first page. Record the IPA/source/resource hashes,
the simulator identity, actual UI actions/results and cleanup. Simulator
acceptance does not establish physical-device installation or TestFlight
availability; those remain separate delivery observations.


The opt-in adaptive exec experiment uses the actual Registry, ADK and HTTP
adapter in `internal/engine/exec_adaptive_observation_http_test.go`. A
standalone dependent wait supplies a same-ID witness. The next short command
can send its original terminal receipt in one fewer request. The fixture also
covers the default, explicit fast handoff, a concurrent tool batch and a
steer that reaches the next request while the same process stays alive.
Tool tests cover observation cancellation and deadline ownership.

### Phone project management

System sharing uses the same paired project list. In `mobile`, run
`npm test -- src/lib/incoming-share.test.ts src/lib/use-phone-link-lifecycle.test.tsx`
and `npm run e2e -- incoming-share.spec.ts project-management.spec.ts` with
a dedicated port and output path. For native tests use disposable English
simulators with the walkthrough package (Local mode, `?mock=1&tick=0`).
Run Android instrumentation `com.lubyruffy.zwai.IncomingShareTest` for
SEND resolution, cold and warm intents and remembered project. On iOS,
open a local HTTP fixture in Safari and run
`AppUITests/BindFlowTests/testShareFromSafari`. Inspect both attachments.
The case selects the extension twice and checks the URL in the opened
conversation and the next share's selected project. These packages exercise
native intake with a scripted PC. Keep the fixture out of distribution builds.

`internal/remote/project_settings_test.go` covers actual LinkPump dispatch,
project create/read/partial update, an older phone's removed Nuwa fields being
ignored, startup write refusal, working-directory identity and frame limits. The phone editor regressions are
`mobile/src/components/project-manager.test.tsx`; browser acceptance is
`mobile/e2e/project-management.spec.ts` on Chromium and WebKit. Tests create
projects only on private engines or the offline MockLink. Browser screenshots do
not establish a packaged iOS/Android acceptance or installer publication.

`mobile/e2e/markdown-mermaid.spec.ts` verifies actual rendered image dimensions,
local scrolling at 100% and zoom, copyable source, rewatch and refusal of remote
resources. `mobile/e2e/composer-prediction.spec.ts` verifies tap/Tab insertion,
explicit Send, dismissal and the PC setting. The quote selection case in
`mobile/e2e/composer-layout.spec.ts` verifies dismissal and subsequent re-selection.

### Phone Account admission and hidden Local controls

`mobile/src/components/gateway-account-shell.test.tsx` covers default sign-in
admission, logout, saved-PC account/device filtering, model/menu visibility,
avatars and the timed three-click mode switch. `phone-mode.test.ts` covers
persistence and unreadable/unknown storage. Legacy anonymous unit fixtures set
Local explicitly. Playwright's default storage fixture likewise selects Local
for existing pairing scenarios; `phone-account-mode.spec.ts` clears that fixture
and checks the real default gate and signed-in mode switch on both phone layouts.
The LOCAL settings case in `cloud-web-tools.spec.ts` opens Device settings
from a conversation, returns from Models, switches language with an unsent
draft and verifies personal voice and Web preferences after reload.
`src/unread-completion.test.tsx` checks the watch and read RPCs while these
overlays cover the transcript.
The Chat tab test opens Device settings and checks reloads in two independent
browser contexts with the same Gateway login. Direct-model tests opt in
explicitly. The packaged iOS menu test saves a model, verifies Chat is hidden,
then enables it through Device settings before checking the menu.
On a fresh, isolated English Android install, run
`AccountLoginTest#deviceSettingsBackKeepsTheLocalChoice` to check the
language selector, default switch, Back from Models to Device settings and
Back to the start page, then reopen the sheet without a Gateway login.
Screenshots remain in each run's private `--output` directory. Browser checks do
not establish installed iOS/Android acceptance.

The phone account-mode regression in `mobile/e2e/phone-account-mode.spec.ts` also uses an intentionally hidden Gateway catalog: three portrait taps must enter LOCAL without model-discovery requests or a false loading error, retain the account, and permit personal model settings. `mobile/src/components/gateway-account-shell.test.tsx` covers touch release plus synthesized clicks with detail 0/1 and closing the open User center after switching modes.

`mobile/e2e/ios-phone-account-mode.swift` supplies the packaged-app XCTest
`BindFlowTests/testNativePhoneAccountGateAndPortraitModeSwitch`. Use
`ios-layout-fixture.py` with `IOS_LAYOUT_PRESERVE_PUBLIC=1` and the candidate's
built public directory in a fresh private simulator. It verifies the default
login gate, the actual portrait three-tap gesture, restored Local menus and
return to Account across relaunch, retaining screenshots and AX trees. This
case uses the offline PC fixture and does not accept a production account,
Android installation or TestFlight distribution.

### Windows foreground commands

Run `go test -race ./internal/winjob` and the `TestWindowsBuild` cases in
`./frontend` on Windows amd64. The tests use real Job Objects, wait for child
processes on both return and cancellation, and exercise failed assignment,
resume and termination. Cross-compilation alone does not exercise these paths.
In `./internal/tools`, run `TestWindowsWorkspace`, `TestBindExecOutput` and
`TestExecNamesAMissingWorkingDirectoryInsteadOfTheShell` on both Windows
architectures. They check the workspace tool without Bash on PATH, UTF-8 text,
console visibility, timeouts, output limits and live delivery before the
command can continue. Check omitted and zero timeouts against the advertised
30-second default, the 300-second cap and explicit short deadlines. Measure
the shell separately from process creation and job assignment when comparing
native ARM64 and emulated x64. `TestWindowsManagerAndWorkerUseTheWorkspacePowerShellEvenWithComSpec`
in `./internal/engine` checks both prompts. On both Windows architectures, run
`TestWindowsManagerAndWorkerExecuteTheAdvertisedShellOverHTTP` with
`TestMissingExecWorkDirReachesTheModelAsFeedbackNotATurnError`. The first
checks the actual model requests, tool schemas, Unicode results and worker
collection without Bash. The second checks the decoded error and verifies
that a missing directory prevented execution. Keep a separate packaged-app
check for the window, Explorer icon and manual update offer.

For the Windows desktop, run `GOOS=windows GOARCH=arm64 CGO_ENABLED=0 go vet ./...`
and repeat with `GOARCH=amd64`. The startup polling helper is shared across
platforms. Managed-session wake fixtures run where sessions are supported.
On Unix, `TestBackupOmitsOnlySpecialEntries` and
`TestRollbackAndBackupRootsRejectNamedPipes` separate export omissions
from strict root and rollback checks. Also cover a file replaced by a pipe
between enumeration and copy.

### Windows lease replacement

Run `TestWindowsInteractiveStopConsent` with `ZWAI_TEST_WINDOWS_UAC=1`
on a fresh interactive Windows CI desktop with a filtered administrator
token and normal secure-desktop UAC. Decline once, then approve. Verify
the old engine still serves before approval, a different ready engine
holds the lease and neither the launcher nor successor is elevated.
`TestWindowsStopHelper` covers refusal and the commit/abort handshake
without requiring interactive prompts. Run the private ACL cases with
debug privilege disabled. Only in the isolated Windows CI service session,
set `ZWAI_TEST_WINDOWS_STOP_SERVICE=1` for the already-elevated helper's
wrong-handle, changed-lease and previously confirmed checkpoint cases.
For an actual in-place update
retain the installed executable's hard link, replace the image while a
desktop presence holds the old engine, and check the new desktop. Running
two copies without replacing a mapped image misses the NTFS deleted path.

Run the Windows tests below in an isolated guest. Set
`ZWAI_TEST_WINDOWS_RESTART_DIALOG=1` only for the native dialog test.
`TestWindowsDesktopUpgradeDialog` stalls a private engine after checkpoint,
sends an early command, waits a real 30 seconds, checks the native button,
clicks it and verifies the successor lease and desktop presence. Session
zero can check control styles, text and actions. Pixel visibility requires
an interactive desktop. `TestWindowsDesktopUpgradeCooperative` denies
termination and checks clean exit through the per-engine event. Run the
other `TestWindowsDesktopUpgrade` cases for the failure and identity guards.

Run `TestWindowsHandoffReservesStopBeforeFreezingWork` in `cmd/zwai` on
Windows with debug privilege disabled so the private child's process ACL
applies. Grant only terminate and synchronize, then separately deny termination
and verify no restart request reaches the holder. Change access during the
checkpoint and verify the originally held handle still works. Failed
acknowledgement and cancellation must leave the holder running. The
`windows-late-stop-access` model case shows how opening after acknowledgement
can strand a frozen engine.

A loopback health failure may fit within one Windows clock tick. Its measured
duration must be nonnegative and bounded by the enclosing call. The delayed
header and body tests still enforce the 500 ms budget and a positive duration.

`internal/lease/lease_windows_test.go` holds a real process handle while a
private engine fixture exits. Both Stop and the acknowledged handoff must
observe exit and lock release. A child that returns 259 must also be considered
exited. The `windows-exited-handle` fault in `EngineLifecycle.tla` violates
`CheckpointHasOwner` when the launcher mistakes an open process object for a
live engine after ACK. Verify the launcher through
`TestAcknowledgedReplacementDoesNotGiveTheNewEngineAHandoffDeadline` and
`TestAcknowledgedReplacementKeepsItsStartingChildAtColdWaitLimit`. For a
packaged check, start a private older engine, retain its handle and observe
the next version take over the same directory on a new PID.

`internal/lease/record_file_windows_test.go` runs on Windows and holds the actual
discovery handle while `Publish` replaces `engine.json`. It verifies complete old
and new records and retains the legacy `os.Rename` counterexample.
`internal/atomicfile/file_windows_test.go` checks file errors, preservation of
the old bytes on failure, handle release and long/UNC path identities.
The publisher uses `FileRenameInfoEx` with POSIX replacement.
Deletion sharing alone does not make legacy `MoveFileEx` accept an open target.
`internal/atomicfile/read_test.go` verifies complete bytes, replacement and
directory sync. Cross-compilation does not replace these Windows kernel checks or the
packaged desktop window acceptance.

## Execution source and model policy regression

`go test -race ./internal/config ./internal/provider ./internal/remote ./internal/server`
covers scoped bindings, account renewal/isolation, managed catalog/settings
projection and direct mutation refusal. `internal/engine/model_policy_test.go`
covers a running turn leaving the source switch free, a source admission
holding the save, embedding backfill, backup, restart and managed project
choices. The provider regression checks that the write lock still refuses a
new call while an old HTTP stream drains. The paired-phone RPC regression
holds the old upstream reply, switches the PC, and verifies the next lookup
uses the Gateway before releasing the reply on its original source.

`make model-check` includes `ModelModeAdmission`: the current protocol is safe,
`SampleThenCommit` must violate `SwitchIsIdle` by overlapping the source check.
A witness reaches a switch while an already-bound request is running. This proves the abstract ordering, not Go concurrency or storage atomicity.
Mode-switch recovery regressions: `internal/remote/account_local_sources_test.go`
refreshes both catalogs after LOCAL → Gateway and rebuilds a cold pool before
calling the original source over HTTP. `internal/provider/resume_model_test.go`
checks Generate/Stream, missing sources, removed models, discovery failure and
revoked cached clients. `internal/engine/model_mode_recovery_test.go` asserts the
resumed manager's actual request identity and the next turn's preset.
`cmd/zwai/engine_mode_restart_test.go` kills an isolated real engine after the
switch and starts a new process with delayed catalog discovery; the same turn
must recover on its original source before a new turn adopts the preset.
`models/lifecycle/ModelModeAdmission.tla` retains the catalog and model-binding
invariants, with counterexamples for dropping a bound catalog, rewriting a
recovered binding, recovering before discovery and ignoring real revocation.
These checks do not constitute native window acceptance.

Browser tests include `frontend/e2e/model-policy.spec.ts`, the dedicated FOFA
`product-mode.spec.ts`, and phone account/waiting/voice regressions. Use separate
source/build copies, ports, data directories and output directories concurrently.
Native acceptance and gateway producer deployment are separate from these checks.

手机 LOCAL 登录后的双目录授权回归：`mobile/src/lib/use-gateway-model-sources.test.tsx` 覆盖分组聚合、同名模型 HTTP 选路、单来源撤权、短暂故障缓存和账号隔离；`mobile/src/lib/gateway-account.test.ts` 拒绝非同源目录与畸形元数据。`mobile/e2e/local-model-sources.spec.ts` 在 Chromium 与 WebKit 上验证三个分组、真实发送对应接口、刷新撤权及凭据不写入个人设置。`phone-account-mode.spec.ts` 验证 PC 等待期间仍可进入直聊，并确认手机用自己的授权向网关发送及接收流式回复。


### Phone PC connection retention

`mobile/src/lib/use-phone-link-lifecycle.test.tsx` covers switching between two
PCs without closing either live transport, returning without a new open, full
cleanup, credential replacement and account revocation. The connection-gate
regression keeps User center absent while a selected PC connects, awaits its
engine, fails or retries. The phone Account E2E holds a Pairlink handshake
after switching PCs, then checks the error, automatic retry, switch back before
the old attempt finishes and explicit retry. The readiness case checks draft
retention. For packaged iOS, run the [native account-flow fixture](../mobile/README.md#native-account-flow-fixture)
with `testNativePCHandshakeTimeoutOffersConnectionRetry`. It withholds the
phone's handshake reply, then releases the next dial to the real relay and
checks that retry reaches the PC inbox with the original pairing.

### Phone debug mode switches the selected PC

`internal/remote/product_mode_test.go` exercises real Pairlink dispatch, PC
persistence, idempotence, restoration/model-use refusal, malformed intent and
sanitized save failure. `account_local_sources_test.go` reads both independent
catalog endpoints with the PC token, verifies `catalog_group`, and tunes the
conversation through the real pump while preserving duplicate names/routes.
`internal/provider/account_catalog_group_test.go` checks metadata publication.
Phone hook/shell tests require the exact ACK before committing the preference,
reject duplicate pending gestures, unsupported/busy/failed responses and old-link
ACKs, and prove no phone credential is sent. Browser cases in
`mobile/e2e/phone-account-mode.spec.ts` cover the actual avatar gesture, grouped
picker, selection, refresh, return to Account and explicit retry on Android-size
Chromium and iPhone-size WebKit. Browser observations do not accept a packaged
native installer or claim that an already-running phone/PC was updated.
### Headless Gateway device sign-in

`internal/remote/login_manual_test.go` exercises actual HTTP start/poll with
missing, failed and working host launchers, pending network/review states and
credential activation only after approval. `internal/server/remote_manual_login_test.go`
crosses the real local HTTP adapter: explicit enable, validated public URL,
unsafe-response refusal, cancellation and manual-token refusal.
`frontend/e2e/headless-login.spec.ts` runs an offline loopback Gateway and opens
its confirmation page in the user's browser. It asserts the Web request omits
`open_browser`, even on the loopback engine that can serve desktop windows.
`TestSharedEngineLoginLaunchesHostBrowserOnlyOnExplicitRequest` uses a real local
HTTP handler with an instrumented launcher: default and explicit false requests
leave authorization in the initiating browser, while explicit true with a
launcher opens exactly the validated link. Opt-in with no launcher still polls.
It does not establish physical NAS support or live Gateway availability.

`models/account/DeviceLogin.tla` maps Start to `startAccountLogin`/`startLogin`,
Response to `verifyLoginResponse` then `publishLogin`, OpenHostBrowser to the
explicit launch intent at the HTTP boundary and the optional Host callback,
HumanApproves/Activate to
the Gateway's authorized poll plus private receipt activation, and CancelOrExpire
to replacement of local terminal status. One attempt ranges over safe/unsafe
responses and missing/failed/working launchers. TLC checks manual admission,
validated-only URL publication, terminal link clearing and approval before
activation and explicit launcher opt-in; the old browser gate and
unconditional-launch behavior plus the seeded missing guards must fail.
Manual authorization, explicit launch, unsafe refusal and cancellation witnesses establish
reachability. No fairness or eventual remote approval is assumed. This bounded
protocol does not prove URL parser correctness, Go/storage atomicity, cross-attempt
ownership or unbounded network liveness; the HTTP/race regressions cover those
implementation boundaries. Run the `device-login-*` cases through `tools/model_check.py`.

### Linux archive architecture and publication

`tools/test_release_linux.py` checks both named ELF machines, class/endian,
archive entry/mode/link boundaries, requested GOARCH and failed-build preservation.
`tools/test_release_linux_publication.py` exercises `github_platform` itself with
both accepted archives, partial/full public retries, downloads and missing/wrong
architecture, source, version, hash, file and receipt. It asserts no rebuild or
upload on refusal. `internal/release/linux_test.go` requires both archives at the
actual Go publisher boundary; `internal/update/linux_asset_test.go` checks names.

`models/release/LinuxRelease.tla` maps Prepare to artifact selection/public-byte
reuse, Validate to ELF name/machine validation plus per-arch runtime receipts,
and Upload to the subsequent source preflight and Go publisher. One selected
artifact ranges over two architectures, matching/missing/wrong arch/source/hash
receipts and public/new state. TLC checks support for both, name/machine agreement,
receipt equality for new uploads and immutable public bytes. The original
arm64-only behavior and three seeded missing guards fail the corresponding
invariants; both new architectures and public retry are reachable. No eventual
network/upload success is assumed. This finite equality model does not prove
ELF parsing, Go/Python filesystem atomicity, real execution or GitHub behavior;
real package/runtime and publisher regression evidence remains required.

### Linux NAS recovery during a paired update

First-install coverage starts with an ordinary engine on a booting systemd
guest. Save a real paired ticket and conversation, then confirm `host-install`
from the candidate Linux build. Verify the original process exits after its
checkpoint, the enabled unit starts as the original data owner, and the same
ticket receives `host_update_supported` with the original conversation still
readable. Exercise paths containing spaces, percent signs and dollar signs
through actual systemd. A repeated install must leave the running supervisor
in place. `LinuxHostInstall.tla` checks consent, boot registration before
retirement, exclusion of a competing launcher and reachability after a crash.

Use a disposable Linux VM with a durable disk and an enabled systemd service
as documented in [Unattended Linux host updates](RELEASE.md#unattended-linux-host-updates).
Build the exact candidate archive and compare both its outside and inside VM
SHA-256. Use a persistent local Pairlink relay and a saved phone binding.
Freeze an original data witness and record the old and target version, data
identity and service PID. Keep a private hypervisor console receipt. Remove
the guest's management port-forward before starting each update.

- Cut power during a substantial data copy after the preparation record is
  durable and before a trial record exists. Verify the original binding and
  data return. Wait for the exact owned sibling to disappear and confirm space
  is reclaimed. An unrelated similar-looking path must survive recovery.
- Interrupt actual VM power while the candidate awaits the initiating phone's
  challenge echo. Boot the same disk and use the original saved binding to
  observe the old version, original data and failed operation. Reboot after
  a confirmed promotion and observe the new version and post-promotion work.
- Kill the exact stable supervisor during the trial and require the enabled
  service to relaunch and restore. Remove relay availability while retaining
  local metadata readiness, then restore relay access to verify the original
  binding and bounded rollback. Check that another paired phone cannot accept.
- Exercise the real TCP listener across normal, trial and failed child lifetimes.
  A competing bind must fail before the original socket is released. Verify
  no tools or scheduler effects were enabled during the isolated trial.

`internal/hostrecovery` exercises isolated storage, filesystem boundaries,
the durable journal and shared/exclusive admission. `cmd/zwai/linux_supervisor_linux_test.go`
covers boot reconciliation, listener passing, activation and owned-child exit.
The snapshot regression models Synology Btrfs reporting a nonzero attribute
list size and returning no visible names. It runs the attribute copy path
against real directory descriptors and verifies the destination's attributes.
`LinuxHostRecovery.tla` checks the independent boot owner, ownership recorded
before copying, prior data preservation, paired proof, durable activation,
forward-only recovery, single writer and listener ownership. TLC reproduces
omitted guards and reaches a boot with snapshot cleanup still pending. The
progress property assumes boot can run and the trial watchdog can access
durable storage. `LinuxHostDataExchange.tla` covers old Btrfs directory
placement across power loss and requires a synced full layout before
engine startup. Exercise the guarded access and data suites on a private
ext4 or Btrfs filesystem with `openat2` returning `ENOSYS` and
`renameat2(RENAME_EXCHANGE)` returning `EINVAL`. Include a same-filesystem
bind mount inside an isolated mount namespace. For systemd 219 run the
real installer in a booted VM and confirm it adopts idle data, reaches the
eligible phone state, restarts its own supervisor and rejects a loaded
override. Real VM runs check kernel and storage crash behavior
for the filesystems exercised in those runs. Mobile browser
coverage is in `mobile/e2e/host-update.spec.ts`.

### Native access inventory and test configuration ownership

`test_native_macos_access_guest.py` crosses `current_peers` with a historical
controller PID now owned by a different kernel UID and with that unrelated
process's children. Completed matching claims can be quiet without rewriting
any queue receipt. Missing receipts, live interrupted effects, active controllers
and same-UID ambiguous children still refuse. The actual guest observation bound
two October queue PIDs to November root login processes; numeric PID reuse alone
must not assign those login shells to the old CI queue.

`models/native/PeerInventory.tla` maps one finite inventory observation to
`current_peers`/`dead_peer_is_quiet`. It checks foreign-UID separation, mandatory
terminal claims and refusal of same-UID children and active controllers. The old
numeric-PID guard and missing-claim/owned-child guard variants must fail; quiet
and unresolved witnesses remain reachable. No fairness or later-process claim is
made; OS snapshot completeness, UID authenticity and process lifetime atomicity
remain outside this model and require fresh real guest observations.

`TestZeroDirectLoadDoesNotConnectBeforeTheModel` changes its post-turn MCP
configuration through `Config.Update`: a terminal turn does not join background
review, which may still take a locked configuration snapshot. The original direct
field write was observed racing that snapshot and is retained in private red-run
evidence, not accepted by a later green retry.

0.1.80 的原生 Account／LOCAL 验收：iOS `testNativeSignedInAccountWaitsForPCThenLocalKeepsLogin` 和 Android `accountWaitsForPCAndDebugLocalRetainsLogin` 从真实合成 CAS／PKCE 登录进入 Account 等待页，确认不会发现直连目录；通过实际头像三击进入 LOCAL 保留登录和授权来源，再切回 Account 并连接同账号 PC，检查真实加密 RPC。直接模型的重定向、取消及分块流用例显式在 LOCAL 执行；用户中心关闭后进入聊天，不依赖已移除的 Chat history 按钮。

桌面 LOCAL 的授权双目录由 `internal/remote/account_local_sources_test.go` 覆盖：个人、预置和额外网关模型可并列，实际模型请求保持来源身份；撤权、空列表和退出不改用其他接口。


### Embedding configuration and visible model availability

`internal/config/search_test.go` covers model-derived enablement, including old
`embedding: false` values with a saved model. `internal/provider/embedding_configuration_test.go`
checks editable gateway defaults and explicit empty overrides.
`internal/server/search_model_configuration_test.go` crosses Settings PUT, durable
configuration reload and the actual search endpoint for enable/disable behavior.
`internal/server/search_embedding_routing_http_test.go` switches the composer to
a personal model and verifies that the chat request reaches that provider while
both indexing and search send embeddings to the Gateway selected in Settings.
`internal/search/search_test.go` checks that changing the embedding provider
rebuilds the index even when both providers use the same model name.
`frontend/e2e/model-policy.spec.ts` configures and clears the model through the UI,
checks real semantic-search responses and verifies the disabled state after reload.
Functional-model unit tests retain translation/image availability explanations.

`unknown_tool_test.go` and `internal/engine/mcp_mount_test.go` cover detached
route copies, one-turn consumption, explicit clearing, missing server/catalog
data and legacy remote names, alongside real manager/worker/reviewer requests.
Capability-dependent UI fixtures provide explicit local policies or verified
Gateway grants. Speech regressions keep legacy LOCAL settings editable while
refusing missing Gateway grants; stale-catalog polling tests count discovery
separately from the independent capability refresh.

Personal/offline engine fixtures select LOCAL explicitly; account-routing
fixtures select Gateway explicitly. Source-switch tests retain an already-opened
client's endpoint while requiring new lookups to use the new source. Planning
and scoped-worker HTTP regressions inspect the explicit `tool_not_registered`
receipt on the next real model request and continue to assert no workspace, MCP
or shared-state write occurred.
Selection-translation regressions exercise the dedicated offline translator and
legacy role-off fallback. `internal/provider/translation_policy_test.go` keeps
negotiated denial separate. `internal/engine/selection_context_test.go` checks
the contextual reading order, guidance on distinct senses and idiom usage,
bounded context and tool-free loopback model requests.
HTTP and Pairlink tests check the exact selection and mode-specific prompt
at the model boundary, including legacy requests and rejection of unknown
modes. Both menu suites check language changes during a pending request.
The phone also checks a PC response missing the requested mode.
`frontend/e2e/selection-translation.spec.ts` checks the offline echo before
substituting multiline output to check layout. It covers Chinese UI and
English UI with Chinese, English word, phrase and sentence selections.
The English test turns Translation on in Settings and double-clicks an
answer heading with Read aloud enabled, without reloading the page. It
also checks that a multiline bilingual note uses the full toolbar width and
shows the example at the desktop test size. Both PC cases verify SSE
deltas and a terminal result. `TestSelectionTranslationStreamsChineseBeforeExplanation`
blocks the model after its first preview. The paired phone test
`TestPhoneSelectionTranslationSealedStream` does the same over the sealed link.
The narrow phone browser case holds the English section until the Chinese
preview is visible. Engine regressions cover malformed order, a single
correction and early termination across the supported provider routes.
The paired phone tests in
`mobile/src/components/thread-screen-translation.test.tsx` and
`mobile/e2e/selection-actions.spec.ts` change occurrences of the same word
and verify that previous results disappear. At 320 px the phone also checks
that a wrapped English toolbar stays above the composer for a visible
selection near the bottom. These fixtures verify transport
and presentation. They do not measure a live model's translation quality.
The `selection-translation` TLC cases check matching cancellation, link closure
and panel rebind. `TestPhoneCancelBeforePublicationSuppressesAnAlreadyComputedTranslation`
holds an actual handler response until the cancel RPC is acknowledged.
`mobile/src/components/selection-actions.test.tsx` replaces a link or provider
while loading and after success, then delivers the old response.

`frontend/e2e/legacy-local-settings.spec.ts` removes
policy fields from both real HTTP snapshots, edits voice settings through the
browser and verifies persistence after reload.

Host validation inventory requests `lsof -b -nP` for cwd lookup, avoiding blocking
kernel probes and hostname/service resolution inside its unchanged deadline.
`tools/test_release_host_lease.py` retains the real cross-copy unittest-process
identity check and rejects failed, absent, relative or ambiguous cwd results.

## Task panels and the FOFA example

Inspector coverage in `frontend/src/components/app/inspector-panels.test.tsx`
checks that an automatic-open signal opens the task-panel tab only for a present
instance owned by the selected conversation, and that the host-only Work records
tab stays out of the embedded plugin catalog. The task-panel browser spec runs
in the default suite and checks frame and zoom retention across tabs and scope
changes to a conversation without a panel. These are browser checks, separate
from native acceptance.

`InspectorRegistry.tla` checks finite render combinations and delayed
automatic-open signals. `frontend/src/store/graph.test.ts` drops a read that
finishes after the panel moved to another conversation, so one owner's graph
never renders under the next. See the [panel model bounds](../models/panels/README.md).

Protocol and source tests use versioned state plus actual Registry/model HTTP, CLI and local HTTP boundaries. `internal/panelplugins/fofaworld` hermetic fixtures cover dump argv, two-batch overlap, loader-noise stderr and completeness receipts without a host FOFA CLI. Set `FOFA_WORLD_REAL_CLI=1` to optionally exercise an installed compatible CLI against a loopback fake API with fictional credentials and no public targets.
Both test paths clear `GODEBUG` for the CLI with `t.Setenv`. A Go child can
otherwise write its startup trace to stderr alongside the progress receipt.
`TestCollectorFixtureKeepsGoStartupTraceOutOfProgress` enables
`inittrace=1` in the parent before launching the fixture. The warning case
still requires `unknown` when the CLI emits an unexplained diagnostic with a
full count. The application keeps its usual environment and warning policy.

Counters and accepted receipts distinguish errors/unknown/cancellation from completion. `frontend/e2e/task-panels.spec.ts` verifies the actual bundled iframe and map without reloading on data updates. See [Task panels](TASK_PANELS.md) for the protocol and remaining native acceptance gate.

EASM retirement checks cover the model's available-plugin list, refusal to open
or collect a portrait, refusal to publish a new update, and identical replay of
an accepted operation. The historical panel remains available through its
saved identity.

EASM upgrade regressions start with the released v1 definition and cover app startup, full and project backup restore, transaction rollback, historical operation receipts and rewind. The browser store test verifies that reconnecting replaces the definition on the same instance. The sealed Pairlink tests exercise the original v1 snapshot for an older phone and v2 transfer for a newer phone. The phone tests verify a fresh snapshot read after a manifest version change.

The desktop and phone E2E specs exercise the same saved graph with detached clues and duplicate historical certificate serials. They check the first discovery's card, hide detached and duplicate observations, then replay an update and reopen the panel. `mobile/src/components/task-panels.test.tsx` uses the real conversation, EASM sheet and supply-chain detail and calls the JavaScript entry used by Android Back. It checks detail → sheet after initial open and reopening, including a refreshed sheet over Outputs. After triggering the real lazy EASM import, the test waits for `vi.dynamicImportSettled()` inside `act` before querying the detail button. The outer sheet alone is not a readiness signal. A controlled 2400ms module-evaluation delay in an isolated source copy reproduces the old 8/10 result and passes 10/10 with this wait; each of the three entries also passes in its own cold test process. This calibrates the test waiting gap, without establishing the cause of every historical failure or accepting native phone behavior.

The task-panel [formal model map](../models/panels/README.md) states finite bounds and the exact implementation boundaries. Current cases and guard-removal counterexamples cover operation digests/CAS, running source ownership, recovery failure isolation, overlapping GET/SSE per-panel revisions/deletions, hidden iframe resynchronization and observed HTTP result delivery before join. Every model has reachable witness cases. The independent audit regressions preserve the original failing order; protocol model success is not a SQLite atomicity, cancelled final-flush durability, wall-clock or native presentation proof.

Paired mobile coverage adds `internal/remote/task_panels_test.go` and the Store transfer tests for actual sealed frames, frozen multi-chunk data during updates, exact patches, invalid scope/old cleanup, deletion and oversize refusal. `mobile/src/lib/remote-task-panels.test.ts` and `use-task-panels.test.tsx` verify complete body checks, cancellation, hidden reads, repair and PC/visit fencing. `mobile/e2e/task-panels.spec.ts` uses the same bundled plugin on Chromium/WebKit phone profiles with touch zoom, snapshot/patch identity, hidden/reopen, rotation, multiple panels and failure/version states. Tests use synthetic data; native packaged-app and physical-device acceptance remain separate. An isolated only-mobile dependency build checks that the shared plugin does not secretly need frontend node_modules. `MobileTaskPanel.tla` plus isolated client guard mutations cover the transport refinement; they do not prove arbitrary multi-panel memory or network timing.

`internal/provider/leading_system_test.go` exercises real Chat and Responses
Generate/Stream HTTP adapters. Accepted requests retain System boundaries; exact
input refusals admit one lossless text-System compatibility retry. Authorization,
server/unknown errors, cancellation, non-text System messages and repeated
refusal cannot expand that budget. Engine model-JSON, midturn-output recovery and
restart-inbox tests retain their original independent-role/roster assertions.

## Live calls (F-183 / C-067)

Run `go test -race ./internal/provider -run TestRealtimeCatalog`. The two Realtime browser suites exercise withdrawn models at call open. On the phone, retain a stale bootstrap default, remove that model from the catalog, then return an empty list and restore it. Verify that only the surviving model appears and the call button hides and returns without a new login. Check a rejected ticket in `mobile/src/lib/gateway-realtime.test.ts`.

In `mobile`, run `npm test -- realtime gateway-account openai-client-web-tools`
and `npm run e2e -- realtime.spec.ts`. Check preset allowlists, native Gateway
Web permission, disabled Web, revocation during execution, bounded UTF-8
results, stale sockets and matching IDs. The waiting-page case verifies
approval after minimization, refusal and continuation without a chat request.
The Swift protocol test runs on macOS. Run `./gradlew :app:testDebugUnitTest
--tests '*RealtimeProtocolTest'` under `mobile/android`. Build both native
clients after syncing Capacitor. On physical devices test microphone audio,
one approval, one refusal, background sharing and hangup while waiting.
A browser fixture or a socket probe alone cannot verify device audio.

Use `internal/server/realtime_test.go` for ordered guidance, source restrictions,
a real file read and write, plan mode, revocation, replay and teardown. Run
`go test -race ./internal/engine -run TestVoiceTool` for schema projection.
In `frontend/src/lib/realtime-functions.test.ts` check malformed requests,
declined calls, cancellation and late results. In `frontend/e2e/realtime.spec.ts`
verify the on-screen arguments, single approval, matching result ID and resume,
no tool session handle on the socket and no agent turn. Also exercise a model
without function negotiation. Browser fixtures simulate the model and tool
endpoint. Confirm native support separately on the live model.

Run `go test -race ./internal/{remote,provider,server,desktop} -run 'TestRealtime|TestDiscoveryFailure'` and `python3 -B tools/model_check.py --fetch live-call-current live-call-scope live-call-late-grant live-call-consent live-call-retain live-call-barge live-call-reach-both live-call-reach-ended`. Verify denial after a source change, the legacy projection and refusal of stale captures. Run `npx vitest run realtime` and `npm run e2e -- realtime.spec.ts` in frontend and mobile against the offline fixture. The browser tests exercise simultaneous capture and playback, video composition, interruption, mute, minimization and teardown with synthetic media.

Verify the desktop view is a region within the composer stage without a dialog.
Enable voice input and show text. Speech detection alone must create no row
and trigger zero transcription uploads. Verify late input captions keep their
place, final output corrects the streamed reply in place, and typed input
survives a palette change. Compare the caller bubble to a chat message and
the orb in both palettes and modes. Switch the phone theme before dialing.
Hide and restore text, then confirm hangup clears the transcript.
Run `npx vitest run realtime speech-media` in the frontend.

Run `npx vitest run realtime-echo realtime-speech-detector` in the frontend.
Replay a caption followed by a one-second delay before the first audio
buffer. Inject a broadband noise burst after the caption. Expect clocked
silence, no cancellation, and audio playback. Repeat with sustained speech
and expect interruption. Verify an interrupted row has a label, no extra
caption is invented, and a late completion cannot disable the next reply's
protection. Report first audio separately from a reply with no audio.
Cover real local classification of broadband noise, delayed speaker return,
a click spanning two packets, quiet speech with its onset intact, the fallback
while loading, mute, manual interruption and detector cleanup on hangup.
Check that the device panel has no interruption switch before or during a call.
Feed a delayed and attenuated copy of playback into a synthetic microphone.
Delay UI delivery by 900 ms and confirm each packet uses its capture clock.
Repeat with independent noise mixed in, including a burst with two high speech scores. Check for complete playback without a
second speech start. Then speak a separate question during playback and check
for cancellation followed by an answer to the new question, even without
input transcript events. Verify zero additional transcription requests.

Simulate a browser that hides microphone IDs until an audio track is live.
Check that opening the panel never captures media, **Show microphones** uses
only local audio and releases it before dialing, and a missing input blocks
dialing until reselected. Verify explicit permission retry, device changes,
and a late permission grant after closing and reopening the call panel.

The desktop call test also supplies a preferred audio input through the speech
snapshot, simulates digital silence and a busy device, and switches inputs
during one ticket. Check that the muted replacement remains muted, audio
resumes on unmute, six seconds of silence after speech raise no warning,
the camera stays off until enabled, old tracks stop, and
reopening restores the saved preference. On a Mac with an external microphone,
check the selected input with the lid closed and confirm speech and playback.

On isolated native test targets, verify a fresh microphone decision, declined camera, OS display selection, switching cameras, both inputs at once and cancellation of a pending system prompt. Confirm the platform status indicator disappears on stop. On phones, check an app switch with sharing on and off, interruption during audio output, the Android notification end action, Back, and the iOS broadcast picker. Build both the app and its extension. Native builds and mocks alone do not establish physical microphone quality, echo cancellation or system capture behavior. Keep evidence free of private media and credentials.
