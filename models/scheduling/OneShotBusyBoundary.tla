---- MODULE OneShotBusyBoundary ----
EXTENDS TLC
\* The checked design retains a one-shot's active slot until its fire actually
\* binds. ConsumeOnClaim restores the earlier split claim/start. An unbound
\* claim is process-local and a replacement can claim the same armed wait.
CONSTANTS ConsumeOnClaim, RearmAfterCancel, RearmOverCapacity, KeepClaimOnRestart
VARIABLES s
vars == <<s>>
Phases == {"armed", "claimed", "bound", "cancelled", "done"}
Init ==
    s = [phase |-> "armed", slot |-> TRUE, otherSlot |-> FALSE,
         ordinary |-> FALSE, busy |-> FALSE, cancelled |-> FALSE,
         admitted |-> FALSE, restarted |-> FALSE, reclaimed |-> FALSE]

ObserveClaim ==
    /\ s.phase = "armed" /\ ~s.ordinary
    /\ s' = [s EXCEPT !.phase = "claimed", !.restarted = FALSE,
                      !.reclaimed = @ \/ s.restarted,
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
Restart ==
    /\ s.phase = "claimed" /\ ~s.restarted
    /\ LET phase == IF KeepClaimOnRestart THEN "claimed"
                    ELSE IF s.cancelled THEN "cancelled"
                    ELSE IF ConsumeOnClaim THEN "done"
                    ELSE "armed"
       IN s' = [s EXCEPT !.restarted = TRUE, !.phase = phase, !.ordinary = FALSE]
Next == ObserveClaim \/ OrdinaryStarts \/ OrdinaryEnds \/ CompetingSchedule
        \/ HumanCancels \/ LateBusy \/ Bind \/ CloseCancelled \/ Restart
Spec == Init /\ [][Next]_vars

TypeOK == s \in [phase: Phases, slot: BOOLEAN, otherSlot: BOOLEAN,
                  ordinary: BOOLEAN, busy: BOOLEAN, cancelled: BOOLEAN, admitted: BOOLEAN,
                  restarted: BOOLEAN, reclaimed: BOOLEAN]
BusyDoesNotConsumeOneShot == s.busy /\ ~s.cancelled /\ ~s.admitted => s.phase \in {"armed", "claimed"}
CancellationSurvivesBusy == s.cancelled => s.phase # "armed"
WithinScheduleCapacity == ~(s.slot /\ s.otherSlot)
RestartReleasesUnbound ==
    s.restarted => IF s.cancelled THEN s.phase = "cancelled" /\ ~s.slot
                                ELSE s.phase = "armed" /\ s.slot

NeverBusyRetried == ~(s.busy /\ s.admitted)
NeverBusyCancelled == ~(s.busy /\ s.phase = "cancelled")
NeverAnotherAfterBind == ~(s.admitted /\ s.otherSlot)
NeverLateBusyRearms == ~(s.busy /\ s.phase = "armed")
NeverRestartReleases == ~(s.restarted /\ s.phase = "armed" /\ s.slot)
NeverBindsAfterRestart == ~(s.reclaimed /\ s.admitted)
====
