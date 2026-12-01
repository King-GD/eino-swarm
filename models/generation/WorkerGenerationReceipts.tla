---------------------- MODULE WorkerGenerationReceipts ----------------------
EXTENDS Naturals

(* One request by a known worker invocation. Both a first invocation and a
   same-ID resumed invocation can use the adapter. The model isolates the
   identity carried by the receipts, including routes that never expose a body
   to the ordinary stream accumulator. It does not model transport or resume
   authorization. *)
CONSTANTS LoseStartGeneration, LoseAdapterTerminalGeneration, LosePendingGeneration

VARIABLES owner, phase, startGeneration, terminalGeneration, outcome
vars == <<owner, phase, startGeneration, terminalGeneration, outcome>>

Outcomes == {"none", "rejected-before-body", "generate-completed",
             "generate-failed", "pending-cancelled", "stream-completed", "stream-failed"}

Init ==
    /\ owner \in 1..2
    /\ phase = "new"
    /\ startGeneration = 0
    /\ terminalGeneration = 0
    /\ outcome = "none"

AdapterStart ==
    /\ phase = "new"
    /\ phase' = "adapter"
    /\ startGeneration' = IF LoseStartGeneration THEN 0 ELSE owner
    /\ UNCHANGED <<owner, terminalGeneration, outcome>>

Terminal(result, generation) ==
    /\ phase' = "terminal"
    /\ outcome' = result
    /\ terminalGeneration' = generation
    /\ UNCHANGED <<owner, startGeneration>>

AdapterTerminal ==
    /\ phase = "adapter"
    /\ \E result \in {"rejected-before-body", "generate-completed", "generate-failed"} :
        Terminal(result, IF LoseAdapterTerminalGeneration THEN 0 ELSE owner)

QueueStream ==
    /\ phase = "adapter"
    /\ phase' = "pending"
    /\ UNCHANGED <<owner, startGeneration, terminalGeneration, outcome>>

CancelPending ==
    /\ phase = "pending"
    /\ Terminal("pending-cancelled", IF LosePendingGeneration THEN 0 ELSE owner)

TakeStream ==
    /\ phase = "pending"
    /\ phase' = "draining"
    /\ UNCHANGED <<owner, startGeneration, terminalGeneration, outcome>>

StreamTerminal ==
    /\ phase = "draining"
    /\ \E result \in {"stream-completed", "stream-failed"} :
        Terminal(result, owner)

Next ==
    \/ AdapterStart \/ AdapterTerminal \/ QueueStream \/ CancelPending
    \/ TakeStream \/ StreamTerminal
    \/ phase = "terminal" /\ UNCHANGED vars

Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ owner \in 1..2
    /\ phase \in {"new", "adapter", "pending", "draining", "terminal"}
    /\ startGeneration \in 0..2
    /\ terminalGeneration \in 0..2
    /\ outcome \in Outcomes

StartBelongsToWorker == phase # "new" => startGeneration = owner
TerminalBelongsToWorker == phase = "terminal" => terminalGeneration = owner

NeverResumedRejection == ~(owner = 2 /\ outcome = "rejected-before-body" /\ terminalGeneration = 2)
NeverPendingCancellation == ~(outcome = "pending-cancelled" /\ terminalGeneration = owner)
NeverGenerateSuccess == ~(outcome = "generate-completed" /\ terminalGeneration = owner)
NeverStreamSuccess == ~(outcome = "stream-completed" /\ terminalGeneration = owner)
=============================================================================
