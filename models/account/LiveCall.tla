------------------------------ MODULE LiveCall ------------------------------
\* One ticket, one asynchronous capture grant and one interrupted response.
\* Owner includes the signed-in device, selected source, endpoint and model.
\* Revocation means the close or policy change has reached this client.
CONSTANTS ReuseScope, SkipConsent, LateGrant, KeepMedia, IgnoreBarge
VARIABLES phase, owner, ticket, choice, requested, capture, playing, interrupted, pending
vars == <<phase, owner, ticket, choice, requested, capture, playing, interrupted, pending>>
Init == /\ phase = "opening" /\ owner = 1 /\ ticket = 1
        /\ choice \in {"none","camera","screen","both"}
        /\ requested = FALSE /\ capture = "none" /\ pending = FALSE
        /\ playing = FALSE /\ interrupted = FALSE
Switch == /\ phase = "opening" /\ owner = 1 /\ owner' = 2
          /\ UNCHANGED <<phase, ticket, choice, requested, capture, playing, interrupted, pending>>
Connect == /\ phase = "opening" /\ (owner = ticket \/ ReuseScope)
           /\ phase' = "active" /\ playing' = TRUE
           /\ UNCHANGED <<owner, ticket, choice, requested, capture, interrupted, pending>>
Choose == /\ phase = "active" /\ ~requested /\ (choice # "none" \/ SkipConsent)
          /\ requested' = TRUE /\ pending' = TRUE
          /\ UNCHANGED <<phase, owner, ticket, choice, capture, playing, interrupted>>
Granted == /\ pending /\ pending' = FALSE
           /\ capture' = (IF phase = "active" \/ LateGrant
                            THEN IF choice = "none" THEN "screen" ELSE choice
                            ELSE "none")
           /\ UNCHANGED <<phase, owner, ticket, choice, requested, playing, interrupted>>
Barge == /\ phase = "active" /\ playing /\ interrupted' = TRUE
         /\ playing' = IgnoreBarge
         /\ UNCHANGED <<phase, owner, ticket, choice, requested, capture, pending>>
Close == /\ phase # "closed" /\ phase' = "closed" /\ playing' = FALSE
         /\ capture' = (IF KeepMedia THEN capture ELSE "none")
         /\ UNCHANGED <<owner, ticket, choice, requested, interrupted, pending>>
Spec == Init /\ [][Switch \/ Connect \/ Choose \/ Granted \/ Barge \/ Close]_vars
TypeOK == /\ phase \in {"opening","active","closed"} /\ owner \in {1,2}
          /\ capture \in {"none","camera","screen","both"}
          /\ playing \in BOOLEAN /\ pending \in BOOLEAN
Scoped == phase = "active" => owner = ticket
Consented == capture # "none" => requested /\ choice = capture
Stopped == phase = "closed" => ~playing /\ capture = "none"
Interrupted == interrupted => ~playing
NeverShared == ~(phase = "active" /\ playing /\ capture = "both")
NeverClean == ~(phase = "closed" /\ interrupted /\ requested /\ ~pending /\ capture = "none")
=============================================================================
