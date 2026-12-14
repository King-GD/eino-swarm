-------------------------- MODULE ProjectEdit --------------------------
EXTENDS Naturals
CONSTANTS TrimPath, CommitFirst, Resend, LateReply
VARIABLES phase, choice, ready, switched, stored, changed, effect
vars == <<phase, choice, ready, switched, stored, changed, effect>>
Init == /\ phase = "draft" /\ choice \in {"managed", "selected ", "untouched"}
        /\ ready \in BOOLEAN /\ switched = FALSE /\ stored = "concurrent"
        /\ changed = FALSE /\ effect = "none"
Target == CASE choice = "untouched" -> IF Resend THEN "snapshot" ELSE stored
            [] choice = "selected " /\ TrimPath -> "selected"
            [] OTHER -> choice
Save == /\ phase = "draft" /\ phase' = "pending"
        /\ changed' = (ready \/ CommitFirst)
        /\ stored' = IF changed' THEN Target ELSE stored
        /\ UNCHANGED <<choice, ready, switched, effect>>
Reopen == /\ phase = "pending" /\ ~switched /\ switched' = TRUE
          /\ UNCHANGED <<phase, choice, ready, stored, changed, effect>>
Reply == /\ phase = "pending" /\ phase' = "done"
         /\ effect' = IF switched /\ ~LateReply THEN "none" ELSE IF ready THEN "close" ELSE "error"
         /\ UNCHANGED <<choice, ready, switched, stored, changed>>
Spec == Init /\ [][Save \/ Reopen \/ Reply]_vars
TypeOK == /\ phase \in {"draft", "pending", "done"} /\ {ready, switched, changed} \subseteq BOOLEAN
          /\ choice \in {"managed", "selected ", "untouched"}
          /\ stored \in {"managed", "selected ", "selected", "snapshot", "concurrent"}
          /\ effect \in {"none", "close", "error"}
ExactSelection == changed /\ choice # "untouched" => stored = choice
PrepareFirst == ~ready => ~changed /\ stored = "concurrent"
KeepConcurrent == choice = "untouched" => stored = "concurrent"
OwnReply == switched => effect = "none"
NeverSelected == ~(stored = "selected " /\ effect = "close")
NeverRefused == ~(effect = "error" /\ ~changed)
NeverReopened == ~(phase = "done" /\ switched /\ stored = "managed")
=========================================================================
