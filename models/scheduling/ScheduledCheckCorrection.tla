----------------------- MODULE ScheduledCheckCorrection ----------------------
EXTENDS Naturals

(* One scheduled turn, one possible replacement, and two potential corrective
   dispatches so that granting a fresh allowance at restart is observable.
   An ordinary resumption is distinct from issuing another correction. *)
CONSTANTS ForgetSpentOnRestart, DispatchOnWriteFailure

VARIABLE s

Init ==
    s = [phase |-> "read", spent |-> FALSE, cached |-> FALSE,
         replacements |-> 0, dispatches |-> 0, noReceipt |-> FALSE]

FinishOutput ==
    /\ s.phase = "read"
    /\ s' = [s EXCEPT !.phase = "done"]

EmptyOutput ==
    /\ s.phase = "read"
    /\ s' = [s EXCEPT !.phase = IF s.cached THEN "empty-error" ELSE "persist"]

Persist ==
    /\ s.phase = "persist"
    /\ s' = [s EXCEPT !.phase = "admitted", !.spent = TRUE, !.cached = TRUE]

WriteFailure ==
    /\ s.phase = "persist"
    /\ s' = [s EXCEPT !.phase = IF DispatchOnWriteFailure THEN "admitted" ELSE "storage-error"]

Dispatch ==
    /\ s.phase = "admitted"
    /\ s.dispatches < 2
    /\ s' = [s EXCEPT !.phase = "read", !.dispatches = @ + 1,
                      !.noReceipt = @ \/ ~s.spent]

Replace ==
    /\ s.phase \in {"read", "persist", "admitted"}
    /\ s.replacements = 0
    /\ s' = [s EXCEPT !.phase = "read", !.replacements = 1,
                      !.cached = IF ForgetSpentOnRestart THEN FALSE ELSE s.spent]

Stop ==
    /\ s.phase \in {"read", "persist", "admitted"}
    /\ s' = [s EXCEPT !.phase = "stopped"]

Next == FinishOutput \/ EmptyOutput \/ Persist \/ WriteFailure
        \/ Dispatch \/ Replace \/ Stop
        \/ (s.phase \in {"done", "stopped", "empty-error", "storage-error"} /\ UNCHANGED s)
Spec == Init /\ [][Next]_s

TypeOK ==
    s \in [phase : {"read", "persist", "admitted", "done", "stopped", "empty-error", "storage-error"},
          spent : BOOLEAN, cached : BOOLEAN, replacements : 0..1, dispatches : 0..2, noReceipt : BOOLEAN]

OneCorrectionPerTurn == s.dispatches <= 1
CorrectionRequiresReceipt == ~s.noReceipt

NeverCorrected == ~(s.phase = "done" /\ s.dispatches = 1)
NeverEmptyAfterReplacement == ~(s.phase = "empty-error" /\ s.replacements = 1 /\ s.dispatches = 1)
NeverWriteRefused == ~(s.phase = "storage-error" /\ s.dispatches = 0)
NeverStoppedAfterAdmission == ~(s.phase = "stopped" /\ s.spent /\ s.dispatches = 0)
=============================================================================
