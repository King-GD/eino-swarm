---------------------- MODULE ScheduledReportBacklog -----------------------
EXTENDS Naturals, FiniteSets

(* Two original, still pending tool calls from an older engine. Equality of
   their requested actions and findings is independent of the interrupted
   manager's tool sequence. A successful group uses one admission transaction.
   Classifier retries and rejection decisions belong to the answer model. *)
CONSTANTS SeparateDuplicates, IgnoreBoundary, IgnoreAction, DropReceipt
VARIABLE s

Init ==
    \E shared, uninterrupted \in BOOLEAN :
       s = [same |-> shared, consecutive |-> uninterrupted,
            pending |-> {1, 2}, accepted |-> {}, published |-> 0]

Duplicate == s.same /\ s.consecutive
Admit ==
    /\ s.pending # {}
    /\ LET group == IF ~SeparateDuplicates /\ (s.same \/ IgnoreAction)
                                       /\ (s.consecutive \/ IgnoreBoundary)
                    THEN s.pending ELSE {IF 1 \in s.pending THEN 1 ELSE 2}
       IN s' = [s EXCEPT !.pending = @ \ group,
                         !.accepted = @ \cup (IF DropReceipt /\ Cardinality(group) > 1
                                             THEN {1} ELSE group),
                         !.published = @ + 1]
Next == Admit \/ (s.pending = {} /\ UNCHANGED s)
Spec == Init /\ [][Next]_s
TypeOK ==
    /\ s.same \in BOOLEAN /\ s.consecutive \in BOOLEAN
    /\ s.pending \subseteq {1, 2} /\ s.accepted \subseteq {1, 2}
    /\ s.published \in 0..2
RetainCalls == s.pending \cup s.accepted = {1, 2} /\ s.pending \cap s.accepted = {}
OnePublication == Duplicate => s.published <= 1
SeparateWork == ~Duplicate => s.published = Cardinality(s.accepted)
NeverGrouped == ~(s.accepted = {1, 2} /\ s.published = 1)
NeverDistinct == ~(s.accepted = {1, 2} /\ s.published = 2)
=============================================================================
