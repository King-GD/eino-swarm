-------------------------- MODULE ResponsesTransport --------------------------
EXTENDS Naturals

(* One open Responses SSE body. Logical ticks abstract the idle duration.
   An expired callback can be queued before a read resets the timer, then
   acquire the lock afterwards. A complete empty frame can carry bytes
   without carrying a model event. *)
CONSTANTS CloseOnStaleCallback, DecodeEmptyHeartbeat, RetainEmptyFrameName
VARIABLES status, silence, queued, frameName, heartbeat, ignoredStale

vars == <<status, silence, queued, frameName, heartbeat, ignoredStale>>
IdleBudget == 2

Init ==
    /\ status = "open"
    /\ silence = 0
    /\ queued = FALSE
    /\ frameName = "none"
    /\ heartbeat = "none"
    /\ ignoredStale = FALSE

Tick ==
    /\ status = "open"
    /\ silence < IdleBudget
    /\ silence' = silence + 1
    /\ UNCHANGED <<status, queued, frameName, heartbeat, ignoredStale>>

QueueExpiry ==
    /\ status = "open"
    /\ silence = IdleBudget
    /\ ~queued
    /\ queued' = TRUE
    /\ UNCHANGED <<status, silence, frameName, heartbeat, ignoredStale>>

ReadProgress ==
    /\ status = "open"
    /\ silence > 0
    /\ silence' = 0
    /\ UNCHANGED <<status, queued, frameName, heartbeat, ignoredStale>>

RunCallback ==
    /\ status = "open"
    /\ queued
    /\ queued' = FALSE
    /\ IF CloseOnStaleCallback \/ silence = IdleBudget
       THEN /\ status' = "timeout"
            /\ UNCHANGED ignoredStale
       ELSE /\ ignoredStale' = TRUE
            /\ UNCHANGED status
    /\ UNCHANGED <<silence, frameName, heartbeat>>

ReadHeartbeat(kind) ==
    /\ status = "open"
    /\ kind \in {"comment", "empty-data", "name-only"}
    /\ heartbeat' = kind
    /\ silence' = 0
    /\ status' = IF DecodeEmptyHeartbeat /\ kind = "empty-data" /\ frameName = "none"
                  THEN "invalid" ELSE status
    /\ frameName' = IF ~RetainEmptyFrameName \/ kind = "empty-data"
                     THEN "none"
                     ELSE IF kind = "name-only" THEN "tool" ELSE frameName
    /\ UNCHANGED <<queued, ignoredStale>>

ReadCompletion ==
    /\ status = "open"
    /\ status' = IF frameName = "tool" THEN "lost-completion" ELSE "completed"
    /\ UNCHANGED <<silence, queued, frameName, heartbeat, ignoredStale>>

Cancel ==
    /\ status = "open"
    /\ status' = "cancelled"
    /\ UNCHANGED <<silence, queued, frameName, heartbeat, ignoredStale>>

Next ==
    \/ Tick \/ QueueExpiry \/ ReadProgress \/ RunCallback
    \/ \E kind \in {"comment", "empty-data", "name-only"} : ReadHeartbeat(kind)
    \/ ReadCompletion \/ Cancel
    \/ status # "open" /\ UNCHANGED vars

Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ status \in {"open", "completed", "timeout", "cancelled", "invalid", "lost-completion"}
    /\ silence \in 0..IdleBudget
    /\ queued \in BOOLEAN
    /\ frameName \in {"none", "tool"}
    /\ heartbeat \in {"none", "comment", "empty-data", "name-only"}
    /\ ignoredStale \in BOOLEAN

SilenceRequired == status # "timeout" \/ silence = IdleBudget
HeartbeatIsNotJSON == status # "invalid"
FrameNameIsScoped == status # "lost-completion"

NeverBecameIdle == status # "timeout"
NeverCompletedAfterStale == status # "completed" \/ ~ignoredStale
NeverCompletedAfterEmpty == status # "completed" \/ heartbeat # "empty-data"
NeverCompletedAfterNamed == status # "completed" \/ heartbeat # "name-only"
NeverCancelled == status # "cancelled"
=============================================================================
