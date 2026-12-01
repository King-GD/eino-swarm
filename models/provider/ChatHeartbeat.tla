--------------------------- MODULE ChatHeartbeat ----------------------------
EXTENDS Naturals

(* One admitted Chat Completions recovery probe. Two empty SDK records stand in
   for the SDK's finite limit. A third comment demonstrates exhaustion. Only
   decoded model content admits sibling requests. Terminal and failure outcome
   are tracked separately from the transport's silent interval. *)
CONSTANTS SpendHeartbeatBudget, DecodeEmptyHeartbeat, HeartbeatAsProgress, DropErrorBoundary

VARIABLES phase, silence, comments, sinceContent, emptyDataSeen, hasContent, admitSiblings

vars == <<phase, silence, comments, sinceContent, emptyDataSeen, hasContent, admitSiblings>>
Phases == {"open", "completed", "truncated", "cancelled", "idle", "invalid",
           "heartbeat-limit", "heartbeat-json", "server-error", "await-error-boundary"}

Init ==
    /\ phase = "open"
    /\ silence = 0
    /\ comments = 0
    /\ sinceContent = 0
    /\ emptyDataSeen = FALSE
    /\ hasContent = FALSE
    /\ admitSiblings = FALSE

Comment ==
    /\ phase = "open" /\ comments < 3
    /\ comments' = comments + 1
    /\ sinceContent' = sinceContent + 1
    /\ silence' = 0
    /\ phase' = IF SpendHeartbeatBudget /\ sinceContent = 2 THEN "heartbeat-limit" ELSE phase
    /\ admitSiblings' = (admitSiblings \/ HeartbeatAsProgress)
    /\ UNCHANGED <<emptyDataSeen, hasContent>>

EmptyData ==
    /\ phase = "open"
    /\ emptyDataSeen' = TRUE
    /\ silence' = 0
    /\ phase' = IF DecodeEmptyHeartbeat THEN "heartbeat-json" ELSE phase
    /\ admitSiblings' = (admitSiblings \/ HeartbeatAsProgress)
    /\ UNCHANGED <<comments, sinceContent, hasContent>>

Content ==
    /\ phase = "open"
    /\ silence' = 0
    /\ hasContent' = TRUE
    /\ admitSiblings' = TRUE
    /\ sinceContent' = 0
    /\ UNCHANGED <<phase, comments, emptyDataSeen>>

Tick ==
    /\ phase = "open" /\ silence < 2
    /\ silence' = silence + 1
    /\ phase' = IF silence' = 2 THEN "idle" ELSE phase
    /\ UNCHANGED <<comments, sinceContent, emptyDataSeen, hasContent, admitSiblings>>

End(outcome) ==
    /\ phase = "open"
    /\ phase' = outcome
    /\ UNCHANGED <<silence, comments, sinceContent, emptyDataSeen, hasContent, admitSiblings>>

Next ==
    \/ Comment \/ EmptyData \/ Content \/ Tick
    \/ End(IF DropErrorBoundary THEN "await-error-boundary" ELSE "server-error")
    \/ \E outcome \in {"completed", "truncated", "cancelled", "invalid"} : End(outcome)
    \/ phase # "open" /\ UNCHANGED vars

Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ phase \in Phases
    /\ silence \in 0..2 /\ comments \in 0..3 /\ sinceContent \in 0..comments
    /\ emptyDataSeen \in BOOLEAN /\ hasContent \in BOOLEAN /\ admitSiblings \in BOOLEAN

HeartbeatDoesNotFail == phase \notin {"heartbeat-limit", "heartbeat-json"}
AdmissionNeedsModelContent == admitSiblings => hasContent
ErrorFrameSettlesWithoutClose == phase # "await-error-boundary"

NeverCompletedAfterComments == ~(phase = "completed" /\ comments = 3 /\ hasContent)
NeverCompletedAfterEmptyData == ~(phase = "completed" /\ emptyDataSeen /\ hasContent)
NeverIdleAfterHeartbeat == ~(phase = "idle" /\ comments > 0)
NeverCancelledAfterHeartbeat == ~(phase = "cancelled" /\ emptyDataSeen)
NeverTruncatedAfterHeartbeat == ~(phase = "truncated" /\ emptyDataSeen /\ hasContent)
NeverInvalidAfterHeartbeat == ~(phase = "invalid" /\ emptyDataSeen)
NeverServerErrorAfterHeartbeat == ~(phase = "server-error" /\ emptyDataSeen)
=============================================================================
