# Account capability and backoff admission

`CapabilityAdmission.tla` retrospectively captures the account-model panic
observed on 2026-11-17 in `f6e9a9a5`. It models two requests sharing one origin,
one possible origin outage, one source-change operation, and a changing role
grant. TLC explores all reachable states within these bounds. It is a safety
model, with no fairness or eventual-service-recovery claim.

The current composition checks five invariants:

| Invariant | Boundary protected |
|---|---|
| `NoPanic` | A wait observer cannot dereference a missing gate. |
| `ObserverOwnsGate` | The observer uses the gate that admits its request. |
| `CallsRequireHTTP` | A terminal call record requires an admitted upstream attempt; cancelling a wait alone is not a call. |
| `CapabilityRequired` | A request needs the role grant sampled at capability admission. |
| `SourcePolicyRespected` | Frozen source policy refuses new bindings. Bound HTTP requests and streams can coexist with a save. |

`TypeOK` is checked alongside these invariants. Eight independent `Never*`
witnesses demonstrate reachable waits, cancelled waits, completed calls, source saves during live
streams, capability refusals, source-policy refusals, concurrent calls and a
source change after completion. A witness must fail, rather than quietly pass
because its scenario is unreachable.

## Connection to the Go code

| Model action | Implementation boundary | Real regression |
|---|---|---|
| `CheckCapability` | `Pool.guardCapability` preserves `trackedModel.policyUse`; `recordingModel.admit` checks the source under a short hold before and after waiting. | `TestRoleUsesPublicResponsesAndRefusesAfterGrantRemoval` removes one role while the conversation source remains healthy. |
| `WaitNotice` | `recordingModel.admitBackoff` passes the recorder to `backoffGate.acquire`. | `TestModelBackoffCanceledBeforeHTTPRecordsOnlyTheWait/account` crosses `ModelBuilder` and the real HTTP adapter. |
| `SendHTTP`, `Complete`, `Cancel` | `generateOnce` / `streamOnce` begin accounting after admission and settle the actual request. | `TestAccountModelRecoversThroughOneAdmissionAndRecorder` covers Chat Completions and Responses, Generate and Stream. |
| `OpenStream` | `streamOnce` owns the admitted stream until completion or cancel. | `TestOpenModelStreamLeavesSourceSwitchFree/account` admits a source save during an open HTTP stream. |
| `AcquireSourceChange` | `Pool.TryHoldModelPolicy` uses the writer side of the shared policy lock. | The stream and paired RPC regressions verify a bounded admission hold and an independent response lifetime. |

The historical `NestedCapabilityWrapper` switch restores the outer recorder's
missing gate. It must violate both `NoPanic` and `ObserverOwnsGate` in separate
cases. Adding `GuardNilObserverOnly` suppresses that callback but leaves early
outer accounting: cancellation must still violate `CallsRequireHTTP`. The real
Go cancellation regression rejects both variants, for the original nil-pointer
stack and for the extra call record respectively.

The other seeded switches remove the role check, drop the inherited source
policy callback, or skip the second check after the cooldown. Each must violate its named
invariant and is mapped to the real HTTP regression in the table. These are
seeded guard removals, not additional reported production incidents.

## Checks

```bash
make model-check
python3 -m unittest tools.test_model_check
python3 -m unittest tools.test_model_check.WithTLC.test_capability_composition_finds_known_crash_and_guard_removals
go test -race -timeout 5m ./internal/provider
```

`make model-check` includes all 15 capability-admission cases. The Python
registration tests reject missing crash/partial-fix cases or unreachable witness
coverage. The TLC test runs the whole family when the pinned JAR and Java are
installed. The checker retains complete per-case configurations, model copies,
TLC output and counterexample traces outside the repository.

The gate clock, exponential delay, recovery-probe health/generation, SDK parsing,
Go memory safety and lock implementation are abstracted, not established by this
model. A `sent` request is an upstream attempt after admission, not a guarantee
that a network packet reached a remote server. Role grants are sampled at the
existing admission boundary; later revocation does not retroactively cancel an
already admitted request. HTTP regressions and race tests remain required.
The other provider model, `RouteRecovery.tla`, checks consecutive route-refusal
caps and their separation from ordinary model retries.

## Gateway Responses completion and replay

`GatewayResponses.tla` explores one request owner and at most one automatic
follow-up POST. It models a desktop host or a phone-direct client using the
Gateway Responses route. The desktop can retry without an accepted hosted
start. A matching start remains execution evidence after the tool settles
and after a malformed, interrupted or explicitly failed model stream.
The phone can fall back to Chat after an explicit protocol refusal. Losing
headers leaves the original POST ambiguous, including a desktop first-byte
timeout on the negotiated route. A completed phone stream releases its body,
and a decoded terminal keeps its cause when Stop arrives later.

The seeded cases reproduce observed behaviors and simulate guard removals.
Reachability cases include an active or settled tool followed by a stream
failure, an ordinary desktop retry, rejecting a foreign receipt, a standalone
phone completion, a phone fallback after explicit rejection, and Stop before
and after a terminal. Desktop continuation can rebuild after a preflight
refusal. A second preflight refusal or a state commit failure ends the modeled
call. The latter can arrive before the response's successful HTTP headers.
`ReplayStateCommitFailure` restores the observed generic retry after an HTTP
503 state commit error. An ambiguous `logging_unavailable` refusal also stops
the desktop request. `ReplayLoggingRefusal` restores generic retry for that
outcome, and `NeverLoggingRefusal` supplies a reachability check. The model
covers the managed desktop Responses path. The Chat and Responses adapters
are both covered by their real HTTP regressions.
Hosted work is represented by one accepted invocation
with sticky evidence. Sibling tools, the production retry cap, price, wire
parsing and backend effects are outside this model.

`GatewayCompletion.tla` explores all bounded pairs of answer and reasoning
prefixes and final snapshots. A valid snapshot can extend only its own
channel. Incompatible snapshots leave already visible material intact. Fault
switches restore ignoring both snapshots after any delta, or overwriting a
conflicting streamed value. Witnesses reach a terminal-only answer following
reasoning, an answer suffix, and a safely ignored conflict.

Use `make model-check` for both families. Go HTTP, phone transport and browser
tests exercise the actual parser and POST boundaries. The models establish
safety within the finite bounds above.

## Responses transport

`ResponsesTransport.tla` explores one open HTTP body. A timer callback can
queue at the previous deadline, and body bytes can renew the deadline before
the callback takes the lock. `CloseOnStaleCallback` restores the premature
close. `DecodeEmptyHeartbeat` restores the failure on empty data frames.
`RetainEmptyFrameName` restores the leaked name that hides an unnamed
completion after a name-only frame.

Five witnesses reach a genuine idle timeout, successful completion after a
delayed callback, successful completion after each of the two empty-frame
formats and cancellation. Logical ticks model eligibility to close. The Go
loopback tests exercise the real callback, body and parser, with the delayed
callback injected at its entry to make the race order deterministic.

## Dial recovery

`DialRecovery.tla` checks one model request and its single pre-dispatch
reconnect. The caller still owns a request whose dialer reaches its own
deadline. A connection assignment makes dispatch uncertain. The faults
restore losing the live caller's recovery, replay after dispatch, reconnect
after Stop and spending a second reconnect. Witnesses cover successful
completion, sustained timeout, isolated policy calls, cancellation before the
replacement dial, and the negotiated Gateway header timeout.

The model abstracts exact deadline duration and socket scheduling. Real Go
loopback DNS and HTTP drive the provider adapter's dial timeout, original
request count, shared admission hook and Stop. The after-connection case
uses actual connection assignment and a controlled failure at the transport
boundary.

## Chat Completions heartbeats

`ChatHeartbeat.tla` explores one recovery probe with body activity and
decoded model output tracked independently. The model bounds the comment
counter at three and uses two abstract silence ticks. Its fault switches
restore the SDK's finite empty-message count and JSON decoding of an empty
`data:` line. Both failed on real loopback HTTP before adaptation. Removing
an error frame's separator also delays a real structured error until a held
socket closes. A separate switch admits siblings after wire activity alone
and violates the requirement for decoded content.

Seven witnesses reach completion after a run of comments or after an empty data
frame, genuine silence despite earlier heartbeats, cancellation, truncation
and malformed payload, plus a structured failure while the socket stays open.
Real HTTP and fragmented-reader tests exercise the
Chat SDK, configured timeout and preserved bytes. TLC abstracts line sizes,
the wall-clock budget and upstream provider behavior.
