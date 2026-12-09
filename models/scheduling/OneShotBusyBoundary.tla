---- MODULE OneShotBusyBoundary ----
EXTENDS TLC
\* The checked design retains a one-shot's active slot until its fire actually
\* binds. The existing split claim/start can instead reach the ConsumeOnClaim
\* counterexample. The other controls show why an unconditional rearm is unsafe.
CONSTANTS ConsumeOnClaim, RearmAfterCancel, RearmOverCapacity
VARIABLES s
vars == <<s>>
Phases == {"armed", "claimed", "bound", "cancelled", "done"}
Init ==
    s = [phase |-> "armed", slot |-> TRUE, otherSlot |-> FALSE,
         ordinary |-> FALSE, busy |-> FALSE, cancelled |-> FALSE, admitted |-> FALSE]

ObserveClaim ==
    /\ s.phase = "armed" /\ ~s.ordinary
    /\ s' = [s EXCEPT !.phase = "claimed",
                      !.slot = ~(ConsumeOnClaim \/ RearmOverCapacity)]
OrdinaryStarts ==
    /\ s.phase = "claimed" /\ ~s.ordinary
    /\ s' = [s EXCEPT !.ordinary = TRUE]
OrdinaryEnds ==
    /\ s.ordinary
    /\ s' = [s EXCEPT !.ordinary = FALSE]
CompetingSchedule ==
    /\ ~s.slot /\ ~s.otherSlot
    /\ s' = [s EXCEPT !.otherSlot = TRUE]
HumanCancels ==
    /\ s.phase \in {"claimed", "armed"} /\ ~s.cancelled
    /\ s' = [s EXCEPT !.cancelled = TRUE, !.slot = FALSE,
                      !.phase = IF s.phase = "armed" THEN "cancelled" ELSE @]
LateBusy ==
    /\ s.phase = "claimed" /\ s.ordinary
    /\ LET phase == IF s.cancelled /\ ~RearmAfterCancel THEN "cancelled"
                     ELSE IF ConsumeOnClaim THEN "done"
                     ELSE "armed"
       IN s' = [s EXCEPT !.busy = TRUE, !.phase = phase, !.slot = (phase = "armed")]
Bind ==
    /\ s.phase = "claimed" /\ ~s.ordinary /\ ~s.cancelled
    /\ s' = [s EXCEPT !.phase = "bound", !.admitted = TRUE, !.slot = FALSE]
CloseCancelled ==
    /\ s.phase = "claimed" /\ s.cancelled /\ ~s.ordinary
    /\ s' = [s EXCEPT !.phase = "cancelled"]
Next == ObserveClaim \/ OrdinaryStarts \/ OrdinaryEnds \/ CompetingSchedule
        \/ HumanCancels \/ LateBusy \/ Bind \/ CloseCancelled
Spec == Init /\ [][Next]_vars

TypeOK == s \in [phase: Phases, slot: BOOLEAN, otherSlot: BOOLEAN,
                  ordinary: BOOLEAN, busy: BOOLEAN, cancelled: BOOLEAN, admitted: BOOLEAN]
BusyDoesNotConsumeOneShot == s.busy /\ ~s.cancelled /\ ~s.admitted => s.phase \in {"armed", "claimed"}
CancellationSurvivesBusy == s.cancelled => s.phase # "armed"
WithinScheduleCapacity == ~(s.slot /\ s.otherSlot)

NeverBusyRetried == ~(s.busy /\ s.admitted)
NeverBusyCancelled == ~(s.busy /\ s.phase = "cancelled")
NeverAnotherAfterBind == ~(s.admitted /\ s.otherSlot)
NeverLateBusyRearms == ~(s.busy /\ s.phase = "armed")
====
