---------------------------- MODULE PlanModeAdmission ----------------------------
EXTENDS Naturals

CONSTANTS AdmitStaleSurface, ClearBeforeClaim, RollBackOverNewPlan, WriteDraftAfterImplementation,
          DelayedImplementationMarker
VARIABLE s
vars == <<s>>

Modes == {"planning", "execution"}
Owners == {"ordinary", "implementation"}
Init == \E mode \in Modes:
    s = [mode |-> mode, revision |-> 0, prepared |-> "none", expected |-> mode,
         surface |-> mode, draft |-> 0, running |-> "none", acceptedDraft |-> 0,
         refuse |-> FALSE, earlyClear |-> FALSE, rollback |-> FALSE, saving |-> FALSE,
         implementationMarker |-> FALSE, restored |-> FALSE, restoredAsHuman |-> FALSE]

PrepareOrdinary ==
    /\ s.prepared = "none" /\ s.running = "none" /\ ~s.refuse
    /\ s' = [s EXCEPT !.prepared = "ordinary", !.expected = s.mode, !.surface = s.mode]

PrepareImplementation ==
    /\ s.prepared = "none" /\ s.running = "none" /\ s.mode = "planning" /\ ~s.refuse
    /\ s' = [s EXCEPT !.prepared = "implementation", !.expected = "planning",
             !.surface = "execution", !.draft = s.revision, !.earlyClear = ClearBeforeClaim,
             !.mode = IF ClearBeforeClaim THEN "execution" ELSE @]

SetMode ==
    /\ s.running = "none" /\ ~s.refuse /\ ~s.saving
    /\ s' = [s EXCEPT !.mode = IF @ = "planning" THEN "execution" ELSE "planning"]

PreparePlanEdit ==
    /\ s.mode = "planning" /\ s.revision < 1 /\ ~s.refuse /\ ~s.saving
    /\ s' = [s EXCEPT !.saving = TRUE]

SavePlanEdit ==
    /\ s.saving
    /\ s.mode = "planning" \/ WriteDraftAfterImplementation
    /\ s' = [s EXCEPT !.revision = @ + 1, !.saving = FALSE]

ClaimOrdinary ==
    /\ s.prepared = "ordinary" /\ s.running = "none"
    /\ AdmitStaleSurface \/ s.expected = s.mode
    /\ s' = [s EXCEPT !.prepared = "none", !.running = "ordinary"]

ClaimImplementation ==
    /\ s.prepared = "implementation" /\ s.running = "none"
    /\ IF ClearBeforeClaim THEN s.mode = "execution" ELSE s.mode = "planning"
    /\ AdmitStaleSurface \/ s.draft = s.revision
    /\ ~s.saving \/ WriteDraftAfterImplementation
    /\ s' = [s EXCEPT !.prepared = "none", !.mode = "execution",
             !.running = "implementation", !.acceptedDraft = s.draft, !.earlyClear = FALSE,
             !.implementationMarker = ~DelayedImplementationMarker]

WriteImplementationMarker ==
    /\ s.running = "implementation" /\ ~s.implementationMarker /\ ~s.restored
    /\ s' = [s EXCEPT !.implementationMarker = TRUE]

RestoreImplementation ==
    /\ s.running = "implementation" /\ ~s.restored
    /\ s' = [s EXCEPT !.restored = TRUE, !.restoredAsHuman = ~s.implementationMarker]

Refuse ==
    /\ s.prepared \in Owners
    /\ s' = [s EXCEPT !.refuse = TRUE, !.prepared = "none", !.earlyClear = FALSE,
             !.mode = IF RollBackOverNewPlan /\ s.prepared = "implementation" THEN "planning" ELSE @,
             !.rollback = RollBackOverNewPlan /\ s.prepared = "implementation" /\ s.mode = "execution"]

Next == PrepareOrdinary \/ PrepareImplementation \/ SetMode \/ PreparePlanEdit \/ SavePlanEdit
        \/ ClaimOrdinary \/ ClaimImplementation \/ Refuse
        \/ WriteImplementationMarker \/ RestoreImplementation
Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ s.mode \in Modes /\ s.expected \in Modes /\ s.surface \in Modes
    /\ s.running \in Owners \cup {"none"} /\ s.prepared \in Owners \cup {"none"}
    /\ s.revision \in 0..1 /\ s.draft \in 0..1 /\ s.acceptedDraft \in 0..1
    /\ s.refuse \in BOOLEAN /\ s.earlyClear \in BOOLEAN /\ s.rollback \in BOOLEAN /\ s.saving \in BOOLEAN
    /\ s.implementationMarker \in BOOLEAN /\ s.restored \in BOOLEAN /\ s.restoredAsHuman \in BOOLEAN

RunningUsesCommittedMode == s.running # "none" => s.mode = s.surface
ImplementUsesAcceptedPlan == s.running = "implementation" => s.revision = s.acceptedDraft
NoTentativeMode == ~s.earlyClear
FailedStartKeepsCurrentPlan == ~s.rollback
RestoredImplementationKeepsItsIdentity == ~s.restoredAsHuman

NeverReadOnlyTurn == ~(s.running = "ordinary" /\ s.surface = "planning")
NeverImplementation == ~(s.running = "implementation" /\ s.mode = "execution" /\ s.revision = 1)
NeverRefuseAfterModeChange == ~(s.refuse /\ s.mode # s.expected)
NeverRefuseAfterPlanEdit == ~(s.refuse /\ s.mode = "planning" /\ s.revision = 1 /\ s.draft = 0)
NeverPrepareWhileSaving == ~(s.saving /\ s.prepared = "implementation")
NeverRestoreImplementation == ~s.restored
=====================================================================================
