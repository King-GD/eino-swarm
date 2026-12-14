--------------------------- MODULE LegacyDeletion ---------------------------
EXTENDS Naturals
CONSTANTS TrustWrite, IgnoreLookup, LoseRollback, WrongOwner, TrustOwner
VARIABLES kind, initial, pending, phase, fault, owner
vars == <<kind, initial, pending, phase, fault, owner>>
Rows == {"linked", "projectOnly", "movedIn", "other", "wiki"}
Target == CASE kind = "thread" -> {"linked"}
            [] kind = "emptyProject" -> {"projectOnly", "wiki"}
            [] OTHER -> Rows \ {"other"}
Init == /\ kind \in {"thread", "project", "emptyProject"}
        /\ initial \in SUBSET Rows /\ pending = initial
        /\ phase = "start" /\ owner = TRUE /\ fault = "none"
Erase == /\ phase = "start" /\ phase' = "verify"
         /\ fault' \in {"none", "ignored", "lookup", "error", "reinsert", "owner"}
         /\ LET keep == IF WrongOwner THEN {} ELSE pending \ Target
             IN pending' = CASE fault' \in {"none", "owner"} -> keep
                            [] fault' = "reinsert" -> keep \cup ({"linked"} \cap Target)
                            [] fault' = "error" -> pending \ {"linked"}
                            [] OTHER -> pending
         /\ UNCHANGED <<kind, initial, owner>>
Decide == /\ phase = "verify"
          /\ LET reject == CASE fault = "lookup" -> ~IgnoreLookup
                              [] fault = "error" -> TRUE
                              [] fault = "owner" -> ~TrustOwner
                              [] OTHER -> ~TrustWrite /\ pending \cap Target # {}
             IN /\ phase' = IF reject THEN "rollback" ELSE "commit"
                /\ owner' = (reject \/ fault = "owner")
                /\ pending' = IF reject /\ ~LoseRollback THEN initial ELSE pending
          /\ UNCHANGED <<kind, initial, fault>>
Done == /\ phase \in {"commit", "rollback"} /\ UNCHANGED vars
Spec == Init /\ [][Erase \/ Decide \/ Done]_vars
TypeOK == /\ kind \in {"thread", "project", "emptyProject"}
          /\ initial \subseteq Rows /\ pending \subseteq Rows /\ owner \in BOOLEAN
          /\ phase \in {"start", "verify", "commit", "rollback"}
          /\ fault \in {"none", "ignored", "lookup", "error", "reinsert", "owner"}
Known == fault \in {"lookup", "error"} => phase # "commit"
Clean == phase = "commit" /\ fault # "lookup" => ~owner /\ pending \cap Target = {}
Atomic == phase = "rollback" => owner /\ pending = initial
Unrelated == phase = "commit" => initial \ Target \subseteq pending
NeverThread == ~(phase = "commit" /\ kind = "thread" /\ initial = Rows)
NeverProject == ~(phase = "commit" /\ kind = "project" /\ initial = Rows)
NeverEmpty == ~(phase = "commit" /\ kind = "emptyProject" /\ initial = {"wiki"})
NeverRollback == ~(phase = "rollback" /\ fault = "reinsert")
=============================================================================
