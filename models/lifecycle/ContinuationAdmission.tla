---------------------------- MODULE ContinuationAdmission ----------------------------
EXTENDS Naturals

(* A goal continuation or a claimed schedule fire has prepared its input.
   Recovery selects durable running turns even if occupation never occurred. *)
CONSTANTS SplitContinuation, EagerGoalReceipt
VARIABLE s
vars == <<s>>

Origins == {"manualGoal", "autoGoal", "schedule"}
Init == \E origin \in Origins:
    s = [origin |-> origin, phase |-> "prepared", turn |-> "none", received |-> FALSE,
         goalChanges |-> 0, run |-> IF origin = "schedule" THEN "running" ELSE "none",
         bound |-> FALSE, restored |-> FALSE]

EagerWrite ==
    /\ s.phase = "prepared" /\ (SplitContinuation \/ EagerGoalReceipt)
    /\ s' = [s EXCEPT !.phase = "staged",
        !.turn = IF SplitContinuation THEN "incomplete" ELSE @,
        !.received = EagerGoalReceipt /\ s.origin = "manualGoal",
        !.bound = SplitContinuation /\ s.origin = "schedule"]

Admit ==
    /\ s.phase \in {"prepared", "staged"}
    /\ s' = [s EXCEPT !.phase = "accepted", !.turn = "complete",
          !.received = s.origin = "manualGoal",
          !.goalChanges = IF s.origin = "schedule" THEN 0 ELSE 1,
          !.bound = s.origin = "schedule"]

Refuse ==
    /\ s.phase \in {"prepared", "staged"}
    /\ s' = [s EXCEPT !.phase = "refused",
          !.run = IF s.origin = "schedule" THEN "error" ELSE @]

Recover ==
    /\ s.phase \in {"accepted", "refused", "staged"}
    /\ s' = [s EXCEPT !.phase = "booted", !.restored = s.turn # "none"]

Next == EagerWrite \/ Admit \/ Refuse \/ Recover
Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ s.origin \in Origins /\ s.phase \in {"prepared", "staged", "accepted", "refused", "booted"}
    /\ s.turn \in {"none", "incomplete", "complete"}
    /\ s.run \in {"none", "running", "error"} /\ s.goalChanges \in 0..1
    /\ s.received \in BOOLEAN /\ s.bound \in BOOLEAN /\ s.restored \in BOOLEAN

FailedStartLeavesNoTurn == s.phase = "refused" => s.turn = "none"
RestoreRequiresCommittedInput == s.restored => s.turn = "complete"
GoalReceiptRequiresAdmission == s.received => s.turn = "complete" /\ s.goalChanges = 1
FailedScheduleRetainsReceipt == s.origin = "schedule" /\ s.phase = "refused" => s.run = "error" /\ ~s.bound
NeverRestoreAccepted == ~s.restored
NeverRefuseSchedule == ~(s.origin = "schedule" /\ s.phase = "refused")
NeverRefuseManualGoal == ~(s.origin = "manualGoal" /\ s.phase = "refused")
NeverCommitAutoGoalBudget == ~(s.origin = "autoGoal" /\ s.goalChanges = 1)
======================================================================================
