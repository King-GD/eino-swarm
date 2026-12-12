------------------------- MODULE WorkDisclosure -------------------------
EXTENDS Naturals
CONSTANTS CountHidden, FindHidden, MissFailure, LoseChoice, HideAction
VARIABLES receipt, extra, manual, stored, searching, collapsed, updates
vars == <<receipt, extra, manual, stored, searching, collapsed, updates>>
Init == /\ receipt = "pending" /\ extra = FALSE /\ manual = FALSE
        /\ stored = FALSE /\ searching = FALSE /\ collapsed = FALSE /\ updates = 0
Complete == /\ receipt = "pending" /\ receipt' \in {"success", "refused", "error"}
            /\ UNCHANGED <<extra, manual, stored, searching, collapsed, updates>>
Append == /\ ~extra /\ extra' = TRUE
          /\ UNCHANGED <<receipt, manual, stored, searching, collapsed, updates>>
Toggle == /\ ~collapsed /\ ~searching /\ manual' = ~manual /\ stored' = ~stored
          /\ UNCHANGED <<receipt, extra, searching, collapsed, updates>>
Find == /\ searching' = ~searching /\ UNCHANGED <<receipt, extra, manual, stored, collapsed, updates>>
Fold == /\ collapsed' = ~collapsed /\ manual' = FALSE /\ stored' = FALSE
        /\ UNCHANGED <<receipt, extra, searching, updates>>
Update == /\ updates < 2 /\ updates' = updates + 1
          /\ stored' = (stored /\ ~LoseChoice)
          /\ UNCHANGED <<receipt, extra, manual, searching, collapsed>>
Spec == Init /\ [][Complete \/ Append \/ Toggle \/ Find \/ Fold \/ Update]_vars
TypeOK == /\ receipt \in {"pending", "success", "refused", "error"}
          /\ {extra, manual, stored, searching, collapsed} \subseteq BOOLEAN /\ updates \in 0..2
\* One thought follows a tool whose arguments also match the query. A human
\* action sits outside the process. The optional second row is an ordinary tool.
Failure == receipt \in {"refused", "error"}
Marked == Failure /\ ~(MissFailure /\ receipt = "refused")
Aggregate == extra \/ Failure \/ (CountHidden /\ receipt = "success")
Hit == IF ~searching THEN "none" ELSE IF Failure \/ FindHidden THEN "tool" ELSE "thought"
Expanded == Hit = "thought" \/ stored
ActionVisible == ~HideAction \/ ~collapsed \/ searching
CorrectCount == Aggregate = (extra \/ Failure)
ReachableHit == searching /\ ~Failure => Hit = "thought"
FailureMarked == Failure => Marked
PreserveChoice == ~searching => (Expanded = manual)
HumanReachable == ActionVisible
NeverSingle == ~(receipt = "success" /\ ~Aggregate /\ searching /\ Hit = "thought")
NeverFailed == ~(receipt = "refused" /\ searching /\ Hit = "tool" /\ Marked)
NeverUpdated == ~(updates = 2 /\ manual /\ ~searching /\ Expanded /\ ~extra)
NeverMulti == ~(receipt = "success" /\ extra /\ Aggregate /\ collapsed)
=========================================================================
