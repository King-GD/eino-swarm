------------------------ MODULE GraphLocalProjection ------------------------
EXTENDS Naturals

CONSTANTS ScanLegacy, TrustUnpairedResult, IgnoreClear, ReplayTwice, HoldAnswer
VARIABLES eligible, paired, terminal, answered, pending, cleared, ready, restarted, writes

vars == <<eligible, paired, terminal, answered, pending, cleared, ready, restarted, writes>>

Init ==
    /\ eligible \in BOOLEAN /\ paired \in BOOLEAN
    /\ terminal = FALSE /\ answered = FALSE /\ pending = FALSE
    /\ cleared = FALSE /\ ready = TRUE /\ restarted = FALSE /\ writes = 0

Finish ==
    /\ ready /\ ~terminal
    /\ terminal' = TRUE /\ pending' = (eligible \/ ScanLegacy)
    /\ answered' = ~(HoldAnswer /\ eligible /\ paired)
    /\ UNCHANGED <<eligible, paired, cleared, ready, restarted, writes>>

Commit ==
    /\ ready /\ terminal
    /\ (pending \/ (cleared /\ IgnoreClear) \/ (writes = 1 /\ ReplayTwice))
    /\ (paired \/ TrustUnpairedResult)
    /\ writes < 2
    /\ writes' = writes + 1
    /\ UNCHANGED <<eligible, paired, terminal, answered, pending, cleared, ready, restarted>>
    /\ (writes = 0 \/ ReplayTwice)

Retire ==
    /\ ready /\ pending /\ (writes > 0 \/ ~paired)
    /\ pending' = FALSE
    /\ UNCHANGED <<eligible, paired, terminal, answered, cleared, ready, restarted, writes>>

Clear ==
    /\ ready /\ terminal /\ eligible /\ ~cleared
    /\ cleared' = TRUE /\ pending' = FALSE /\ writes' = 0
    /\ UNCHANGED <<eligible, paired, terminal, answered, ready, restarted>>

Restart ==
    /\ ready /\ terminal /\ ~restarted
    /\ ready' = FALSE /\ restarted' = TRUE
    /\ UNCHANGED <<eligible, paired, terminal, answered, pending, cleared, writes>>

Restore ==
    /\ ~ready /\ ready' = TRUE
    /\ UNCHANGED <<eligible, paired, terminal, answered, pending, cleared, restarted, writes>>

Spec == Init /\ [][Finish \/ Commit \/ Retire \/ Clear \/ Restart \/ Restore]_vars

TypeOK ==
    /\ \A v \in {eligible, paired, terminal, answered, pending, cleared, ready, restarted}: v \in BOOLEAN
    /\ writes \in 0..2
NewTurnsOnly == writes > 0 => eligible
PairedResultsOnly == writes > 0 => paired
ClearCancelsPending == cleared => writes = 0
ReceiptCommitsOnce == writes < 2
AnswerPublishes == terminal => answered
NeverRestoredRecording == ~(restarted /\ ready /\ writes = 1 /\ ~pending)

=============================================================================
