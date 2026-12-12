--------------------------- MODULE TaskBinding ---------------------------
EXTENDS Naturals
CONSTANTS FollowCreate, FollowRead, FollowDelete, DeleteMoved, DeleteExternal
VARIABLES phase, managed, linked, moved, bound, read, foreignWrite, removed
vars == <<phase, managed, linked, moved, bound, read, foreignWrite, removed>>
Init == /\ phase = "new" /\ managed \in BOOLEAN /\ linked \in BOOLEAN
        /\ moved = FALSE /\ bound = FALSE /\ read = FALSE /\ foreignWrite = FALSE /\ removed = FALSE
Prepare == /\ phase = "new" /\ bound' = (~managed \/ ~linked \/ FollowCreate)
           /\ phase' = IF bound' THEN "active" ELSE "refused"
           /\ foreignWrite' = (managed /\ linked /\ bound')
           /\ UNCHANGED <<managed, linked, moved, read, removed>>
Change == /\ phase = "active" /\ phase' = "changed"
          /\ moved' \in BOOLEAN /\ linked' \in BOOLEAN
          /\ UNCHANGED <<managed, bound, read, foreignWrite, removed>>
Resolve == /\ phase = "changed" /\ phase' = "resolved"
           /\ read' = (~managed \/ ~linked \/ FollowRead)
           /\ UNCHANGED <<managed, linked, moved, bound, foreignWrite, removed>>
DeleteOrigin == /\ phase = "resolved" /\ phase' = "deleted"
                /\ removed' = ((managed \/ DeleteExternal) /\ (~moved \/ DeleteMoved)
                               /\ (~linked \/ FollowDelete))
                /\ UNCHANGED <<managed, linked, moved, bound, read, foreignWrite>>
Spec == Init /\ [][Prepare \/ Change \/ Resolve \/ DeleteOrigin]_vars
TypeOK == /\ phase \in {"new", "refused", "active", "changed", "resolved", "deleted"}
          /\ {managed, linked, moved, bound, read, foreignWrite, removed} \subseteq BOOLEAN
NoRedirectedCreate == ~foreignWrite
NoRedirectedRead == managed /\ linked => ~read
NoRedirectedDelete == managed /\ linked => ~removed
MovedSurvives == moved => ~removed
ExternalSurvives == ~managed => ~removed
NeverOwned == ~(removed /\ read /\ bound)
NeverMoved == ~(phase = "deleted" /\ moved /\ managed /\ read /\ ~removed)
NeverRedirect == ~(phase = "deleted" /\ managed /\ linked /\ ~removed /\ ~read)
NeverExternal == ~(phase = "deleted" /\ ~managed /\ read /\ ~removed)
===========================================================================
