-------------------------- MODULE GatewayResponses ---------------------------
EXTENDS Naturals

CONSTANTS ReplayAfterHostedWork, ReplayReportedFailure, ForgetSettledWork, TrustForeignReceipt,
          EOFIsSuccess, WaitAfterCompleted, FallbackAfterAmbiguousPost,
          ReconnectAfterHeaderTimeout, RetryAfterStop, ReplaceTerminalWithStop, ReplayStateCommitFailure,
          ReplayLoggingRefusal

(* One logical client turn, at most one replay in this abstraction. A matching
   v2 lifecycle is evidence of hosted work, including an already settled call.
   A malformed body or interrupted stream has no authoritative final result.
   An explicit incompatible endpoint rejection occurs before stream admission. *)
VARIABLES s

Init ==
    \E client \in {"desktop", "phone"} :
        s = [client |-> client, phase |-> "headers", request |-> 1,
             protocol |-> "responses", receipt |-> "none", fence |-> FALSE,
             stopped |-> FALSE, terminal |-> FALSE, cause |-> "none",
             unsafeReplay |-> FALSE, falseFence |-> FALSE,
             rejected |-> FALSE, foreign |-> FALSE, headerReplay |-> FALSE,
             stopWhileRetry |-> FALSE]

Open ==
    /\ s.phase = "headers"
    /\ s' = [s EXCEPT !.phase = "body"]

HostedStart ==
    /\ s.phase = "body" /\ s.protocol = "responses" /\ s.receipt = "none"
    /\ s' = [s EXCEPT !.receipt = "running", !.fence = TRUE]

HostedSettle ==
    /\ s.phase = "body" /\ s.receipt = "running"
    /\ s' = [s EXCEPT !.receipt = "settled", !.fence = ~ForgetSettledWork]

ForeignReceipt ==
    /\ s.phase = "body" /\ s.protocol = "responses" /\ ~s.foreign
    /\ s' = [s EXCEPT !.foreign = TRUE,
                      !.falseFence = TrustForeignReceipt /\ s.receipt = "none"]

Complete ==
    /\ s.phase = "body"
    /\ s' = [s EXCEPT !.terminal = TRUE, !.cause = "completed",
                      !.phase = IF s.client = "phone" /\ WaitAfterCompleted
                                 THEN "linger" ELSE "success"]

ExplicitFailure ==
    /\ s.phase = "body"
    /\ \E cause \in {"hosted-failure", "incomplete"} :
        s' = [s EXCEPT !.terminal = TRUE, !.cause = cause,
              !.phase = IF ReplayReportedFailure /\ cause = "hosted-failure"
                             /\ s.client = "desktop" /\ s.request = 1 /\ s.fence
                        THEN "retry" ELSE "failed"]

BodyFailure ==
    /\ s.phase = "body"
    /\ \E cause \in {"eof", "read-timeout", "malformed"} :
        s' = [s EXCEPT !.cause = cause,
           !.phase = IF s.client = "phone" /\ cause = "eof" /\ EOFIsSuccess
                     THEN "success"
                     ELSE IF s.client = "desktop" /\ s.request = 1 /\ ~s.falseFence
                                /\ (~s.fence \/ ReplayAfterHostedWork)
                          THEN "retry" ELSE "failed"]

CompatibleRejection ==
    /\ s.client = "phone" /\ s.phase = "headers" /\ s.request = 1
    /\ s' = [s EXCEPT !.phase = "retry", !.rejected = TRUE, !.cause = "rejected"]

ContinuationRefusal ==
    /\ s.client = "desktop" /\ s.phase = "headers" /\ s.protocol = "responses"
    /\ s' = [s EXCEPT !.cause = "continuation-refused",
                      !.phase = IF s.request = 1 THEN "retry" ELSE "failed"]

StateCommitFailure ==
    /\ s.client = "desktop" /\ s.phase \in {"headers", "body"} /\ s.protocol = "responses"
    /\ s' = [s EXCEPT !.terminal = TRUE, !.cause = "state-commit",
                      !.phase = IF ReplayStateCommitFailure /\ s.request = 1
                                THEN "retry" ELSE "failed"]

LoggingRefusal ==
    /\ s.client = "desktop" /\ s.phase \in {"headers", "body"}
    /\ s' = [s EXCEPT !.terminal = TRUE, !.cause = "logging-refusal",
                      !.phase = IF ReplayLoggingRefusal /\ s.request = 1
                                THEN "retry" ELSE "failed"]

LostHeaders ==
    /\ s.phase = "headers"
    /\ s' = [s EXCEPT !.cause = "no-headers",
          !.phase = IF s.request = 1 /\
                       ((s.client = "phone" /\ FallbackAfterAmbiguousPost)
                        \/ (s.client = "desktop" /\ ReconnectAfterHeaderTimeout))
                    THEN "retry" ELSE "failed"]

Retry ==
    /\ s.phase = "retry" /\ s.request = 1
    /\ (~s.stopped \/ RetryAfterStop)
    /\ s' = [s EXCEPT !.request = 2, !.phase = "headers",
                      !.protocol = IF s.client = "phone" THEN "chat" ELSE "responses",
                      !.unsafeReplay = s.receipt # "none",
                      !.headerReplay = s.client = "desktop" /\ s.cause = "no-headers",
                      !.receipt = "none", !.fence = FALSE, !.foreign = FALSE,
                      !.cause = "none", !.terminal = FALSE]

Stop ==
    /\ s.phase \in {"headers", "body", "retry"} /\ ~s.stopped
    /\ s' = [s EXCEPT !.stopped = TRUE,
                      !.stopWhileRetry = s.phase = "retry",
                      !.phase = IF s.phase = "retry" /\ RetryAfterStop
                                 THEN "retry" ELSE "stopped",
                      !.cause = "stop"]

LateStop ==
    /\ s.terminal /\ s.phase \in {"success", "failed"} /\ ~s.stopped
    /\ s' = [s EXCEPT !.stopped = TRUE,
                      !.cause = IF ReplaceTerminalWithStop THEN "stop" ELSE s.cause]

Idle ==
    /\ s.phase \in {"linger", "success", "failed", "stopped"}
    /\ UNCHANGED s

Next == Open \/ HostedStart \/ HostedSettle \/ ForeignReceipt \/ Complete
        \/ ExplicitFailure \/ BodyFailure \/ CompatibleRejection \/ LostHeaders
        \/ ContinuationRefusal \/ StateCommitFailure \/ LoggingRefusal \/ Retry \/ Stop \/ LateStop \/ Idle
Spec == Init /\ [][Next]_s

TypeOK ==
    s \in [client : {"desktop", "phone"},
          phase : {"headers", "body", "retry", "linger", "success", "failed", "stopped"},
          request : 1..2, protocol : {"responses", "chat"},
          receipt : {"none", "running", "settled"}, fence : BOOLEAN,
          stopped : BOOLEAN, terminal : BOOLEAN,
          cause : {"none", "completed", "hosted-failure", "incomplete",
                   "eof", "read-timeout", "malformed", "rejected", "continuation-refused", "state-commit", "logging-refusal", "no-headers", "stop"},
          unsafeReplay : BOOLEAN, falseFence : BOOLEAN, rejected : BOOLEAN, foreign : BOOLEAN,
          headerReplay : BOOLEAN, stopWhileRetry : BOOLEAN]

ObservedWorkIsNotReplayed == ~s.unsafeReplay
ForeignReceiptCannotFence == ~s.falseFence
SuccessRequiresTerminal == s.phase = "success" => s.terminal /\ s.cause = "completed"
CompletedReleasesBody == s.cause = "completed" => s.phase = "success"
FallbackRequiresRejection == s.protocol = "chat" => s.rejected
HeaderTimeoutDoesNotReplay == ~s.headerReplay
StopPreventsDispatch == s.stopped => s.phase \notin {"headers", "body"}
ObservedTerminalKeepsCause == s.terminal => s.cause \in {"completed", "hosted-failure", "incomplete", "state-commit", "logging-refusal"}
StateCommitStopsReplay == s.cause = "state-commit" => s.phase = "failed"
LoggingRefusalStopsReplay == s.cause = "logging-refusal" => s.phase = "failed"

NeverInterruptedRunning == ~(s.phase = "failed" /\ s.receipt = "running" /\ s.cause = "eof")
NeverInterruptedSettled == ~(s.phase = "failed" /\ s.receipt = "settled" /\ s.cause = "read-timeout")
NeverOrdinaryReplay == ~(s.client = "desktop" /\ s.request = 2 /\ s.phase = "success")
NeverForeignAndRetry == ~(s.foreign /\ s.phase = "retry" /\ s.cause = "malformed")
NeverHostedFailure == ~(s.cause = "hosted-failure" /\ s.receipt # "none")
NeverPhoneCompleted == ~(s.client = "phone" /\ s.phase = "success" /\ s.protocol = "responses")
NeverPhoneFallback == ~(s.protocol = "chat" /\ s.phase = "success")
NeverLostHeaders == ~(s.client = "phone" /\ s.phase = "failed" /\ s.cause = "no-headers")
NeverDesktopHeaderTimeout == ~(s.client = "desktop" /\ s.phase = "failed" /\ s.cause = "no-headers")
NeverStopAfterRetry == ~(s.stopped /\ s.request = 2)
NeverStopBeforeRetry == ~(s.stopWhileRetry /\ s.phase = "stopped" /\ s.request = 1)
NeverLateStopAfterFailure == ~(s.stopped /\ s.cause = "hosted-failure")
NeverContinuationRefusal == ~(s.phase = "retry" /\ s.cause = "continuation-refused")
NeverLoggingRefusal == ~(s.phase = "failed" /\ s.cause = "logging-refusal")
=============================================================================
