----------------------- MODULE ProjectDescription -----------------------
EXTENDS Naturals
CONSTANTS LooseArgs, AnyOrigin, IgnoreOwner, BlindWrite, SilentWrite
VARIABLES phase, valid, human, owner, text, revised, edited
vars == <<phase, valid, human, owner, text, revised, edited>>
Init == /\ phase = "snapshot" /\ valid \in BOOLEAN /\ human \in BOOLEAN
        /\ owner = TRUE /\ text = "original" /\ revised = FALSE /\ edited = FALSE
Race == /\ phase = "snapshot" /\ phase' = "check"
        /\ owner' \in BOOLEAN /\ text' \in {"original", "concurrent"}
        /\ edited' = (text' = "concurrent") /\ UNCHANGED <<valid, human, revised>>
Allowed == /\ (valid \/ LooseArgs) /\ (human \/ AnyOrigin)
           /\ (owner \/ IgnoreOwner) /\ (text = "original" \/ BlindWrite)
Write == /\ phase = "check"
         /\ phase' = IF Allowed THEN "commit" ELSE "refused"
         /\ text' = IF Allowed THEN "saved" ELSE text
         /\ UNCHANGED <<valid, human, owner, revised, edited>>
Publish == /\ phase = "commit" /\ phase' = "success" /\ revised' = ~SilentWrite
           /\ UNCHANGED <<valid, human, owner, text, edited>>
Spec == Init /\ [][Race \/ Write \/ Publish]_vars
TypeOK == /\ phase \in {"snapshot", "check", "commit", "refused", "success"}
          /\ text \in {"original", "concurrent", "saved"}
          /\ {valid, human, owner, revised, edited} \subseteq BOOLEAN
ExactArgs == text = "saved" => valid
HumanOnly == text = "saved" => human
StillOwned == text = "saved" => owner
NoLostEdit == edited => text = "concurrent"
SidebarFresh == revised = (phase = "success")
NeverSaved == ~(phase = "success" /\ text = "saved" /\ revised)
NeverConflict == ~(phase = "refused" /\ valid /\ human /\ owner /\ text = "concurrent")
=========================================================================
