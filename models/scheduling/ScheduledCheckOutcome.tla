----------------------- MODULE ScheduledCheckOutcome ----------------------
EXTENDS Naturals

(* One recurring schedule. The read-only classifier supplies the verdict for
   an eligible final answer. Cancellation or an edit can revoke the current
   run's right to count. Skips do not claim a run. The independent 'truth'
   counter includes only consecutive failures on the same revision. *)
CONSTANTS Limit, PublishPreamble, IgnoreLimit, CarryAcrossResult, IgnoreOwner
VARIABLE s

Init ==
    s = [phase |-> "ready", last |-> "none", streak |-> 0, truth |-> 0,
         publicPreamble |-> FALSE, staleWrite |-> FALSE]

Claim ==
    /\ s.phase = "ready"
    /\ s' = [s EXCEPT !.phase = "current"]

Change ==
    /\ s.phase = "current"
    /\ s' = [s EXCEPT !.phase = "replaced", !.streak = 0, !.truth = 0]

FinishPreamble ==
    /\ s.phase \in {"current", "replaced"}
    /\ LET current == s.phase = "current"
           write == (current \/ IgnoreOwner) /\ ~PublishPreamble
           count == IF write THEN s.streak + 1 ELSE s.streak
       IN s' = [s EXCEPT
          !.phase = IF write /\ count >= Limit /\ ~IgnoreLimit THEN "paused" ELSE "ready",
          !.last = IF PublishPreamble THEN "done" ELSE "rejected",
          !.publicPreamble = PublishPreamble,
          !.staleWrite = write /\ ~current,
          !.streak = count,
          !.truth = IF current THEN @ + 1 ELSE @]

OtherOutcome ==
    /\ s.phase = "current"
    /\ \E result \in {"done", "other-error"} :
       s' = [s EXCEPT !.phase = "ready", !.last = result, !.truth = 0,
                        !.streak = IF CarryAcrossResult THEN @ ELSE 0]

Resume ==
    /\ s.phase = "paused"
    /\ s' = [s EXCEPT !.phase = "ready", !.streak = 0, !.truth = 0, !.last = "resumed"]

Next == Claim \/ Change \/ FinishPreamble \/ OtherOutcome \/ Resume
Spec == Init /\ [][Next]_s

TypeOK ==
    s \in [phase : {"ready", "current", "replaced", "paused"},
           last : {"none", "done", "other-error", "rejected", "resumed"},
           streak : 0..Limit, truth : 0..Limit, publicPreamble : BOOLEAN, staleWrite : BOOLEAN]

RejectPreamble == ~s.publicPreamble
OnlyCurrentRunCounts == ~s.staleWrite
ConsecutiveOnly == s.streak = s.truth
PauseAtLimit == (s.phase = "paused") <=> (s.truth = Limit)
NeverTextResult == s.last # "done"
NeverPaused == s.phase # "paused"
NeverResumed == s.last # "resumed"
=============================================================================
