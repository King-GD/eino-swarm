------------------------- MODULE ScheduledReportLoop -------------------------
EXTENDS Naturals, FiniteSets

(* One uninterrupted sequence of successful report-only manager responses.
   Each response uses a fresh call ID and the same requested interval.
   Verification begins after the manager yields. Other work, human input,
   action failures and the verification decisions are outside this model. *)
CONSTANTS Limit, CallIDOnly, MoveDeadline, KeepRequesting
VARIABLE s

Init ==
    s = [phase |-> "manager", calls |-> 0, pending |-> {},
         saves |-> 0, rearms |-> 0, duplicate |-> FALSE]

Submit(finding) ==
    /\ s.phase = "manager" /\ s.calls <= Limit
    /\ LET duplicate == finding \in s.pending /\ ~CallIDOnly
       IN s' = [s EXCEPT
            !.phase = "receipt", !.calls = @ + 1, !.duplicate = duplicate,
            !.pending = @ \cup {finding},
            !.saves = IF duplicate THEN @ ELSE @ + 1,
            !.rearms = IF ~duplicate /\ (MoveDeadline \/ @ = 0) THEN @ + 1 ELSE @]

NextRequest ==
    /\ s.phase = "receipt"
    /\ s' = [s EXCEPT !.phase =
        IF ~KeepRequesting /\ (s.duplicate \/ s.saves >= Limit)
        THEN "verify" ELSE "manager"]

Next == (\E finding \in 1..(Limit + 1) : Submit(finding)) \/ NextRequest
        \/ (s.phase = "verify" /\ UNCHANGED s)
Spec == Init /\ [][Next]_s

TypeOK ==
    /\ s.phase \in {"manager", "receipt", "verify"}
    /\ s.calls \in 0..(Limit + 1) /\ s.pending \subseteq 1..(Limit + 1)
    /\ s.saves \in 0..s.calls /\ s.rearms \in 0..s.saves /\ s.duplicate \in BOOLEAN
OneCandidatePerFinding == s.saves = Cardinality(s.pending)
OneDeadline == s.rearms <= 1
BoundedRequests == s.calls <= Limit /\ (s.duplicate => s.phase # "manager")
NeverSettledDuplicate == ~(s.phase = "verify" /\ s.calls = 2 /\ s.saves = 1)
NeverSettledDistinct == ~(s.phase = "verify" /\ Cardinality(s.pending) = Limit)
=============================================================================
