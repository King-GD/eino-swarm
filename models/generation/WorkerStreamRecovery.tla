------------------------- MODULE WorkerStreamRecovery -------------------------
EXTENDS Naturals

CONSTANTS EndOnFirstReset, ReplayFromStart, RecoverBeforeResponse
VARIABLES phase, tools, retries, hasReceipt, stopped, recovered
vars == <<phase, tools, retries, hasReceipt, stopped, recovered>>

Init ==
    /\ phase = "streaming"
    /\ tools = 1
    /\ retries = 0
    /\ hasReceipt = TRUE
    /\ stopped = FALSE
    /\ recovered = FALSE

Reset ==
    /\ phase \in {"streaming", "replacement"}
    /\ phase' = IF EndOnFirstReset \/ retries = 1 THEN "failed" ELSE "joining"
    /\ UNCHANGED <<tools, retries, hasReceipt, stopped, recovered>>

Join ==
    /\ phase = "joining" /\ ~stopped
    /\ phase' = "ready"
    /\ UNCHANGED <<tools, retries, hasReceipt, stopped, recovered>>

Retry ==
    /\ phase = "ready" /\ ~stopped /\ retries = 0
    /\ phase' = "admitting" /\ retries' = 1
    /\ hasReceipt' = ~ReplayFromStart
    /\ tools' = IF ReplayFromStart THEN 2 ELSE tools
    /\ recovered' = RecoverBeforeResponse
    /\ UNCHANGED stopped

ReceiveReplacement ==
    /\ phase = "admitting" /\ ~stopped
    /\ phase' = "replacement" /\ recovered' = TRUE
    /\ UNCHANGED <<tools, retries, hasReceipt, stopped>>

Stop ==
    /\ phase \in {"streaming", "joining", "ready", "admitting", "replacement"}
    /\ phase' = "stopped" /\ stopped' = TRUE
    /\ UNCHANGED <<tools, retries, hasReceipt, recovered>>

Next == Reset \/ Join \/ Retry \/ ReceiveReplacement \/ Stop
Spec == Init /\ [][Next]_vars
TypeOK ==
    /\ phase \in {"streaming", "joining", "ready", "admitting", "replacement", "failed", "stopped"}
    /\ tools \in 1..2 /\ retries \in 0..1 /\ hasReceipt \in BOOLEAN
    /\ stopped \in BOOLEAN /\ recovered \in BOOLEAN
FirstResetDoesNotFinish == phase = "failed" => retries = 1
PreviousToolStaysSettled == tools = 1 /\ hasReceipt
ReplacementResponsePrecedesRecovery == phase = "admitting" => ~recovered
NeverReplacement == phase # "replacement"
=============================================================================
