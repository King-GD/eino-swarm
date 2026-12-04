--------------------------- MODULE WorkerProgress ---------------------------
EXTENDS Naturals

CONSTANTS ReleaseAsFinal, WithholdProgress
VARIABLES phase, collected, resumed, published, pending
vars == <<phase, collected, resumed, published, pending>>

Init ==
    /\ phase = "running"
    /\ collected = FALSE
    /\ resumed = FALSE
    /\ published = FALSE
    /\ pending = 1

Collect ==
    /\ phase = "running" /\ pending > 0
    /\ collected' = TRUE /\ pending' = 0
    /\ UNCHANGED <<phase, resumed, published>>

Resume ==
    /\ phase = "running" /\ ~resumed
    /\ resumed' = TRUE /\ pending' = 2
    /\ UNCHANGED <<phase, collected, published>>

Publish ==
    /\ phase = "running" /\ collected /\ resumed /\ pending = 2 /\ ~published
    /\ published' = ~WithholdProgress
    /\ phase' = IF WithholdProgress THEN "human" ELSE IF ReleaseAsFinal THEN "done" ELSE phase
    /\ UNCHANGED <<collected, resumed, pending>>

Finish ==
    /\ phase = "running" /\ pending = 0
    /\ phase' = "done"
    /\ UNCHANGED <<collected, resumed, published, pending>>

Stop ==
    /\ phase = "running"
    /\ phase' = "stopped"
    /\ UNCHANGED <<collected, resumed, published, pending>>

Next == Collect \/ Resume \/ Publish \/ Finish \/ Stop
Spec == Init /\ [][Next]_vars
TypeOK ==
    /\ phase \in {"running", "done", "stopped", "human"}
    /\ collected \in BOOLEAN
    /\ resumed \in BOOLEAN
    /\ published \in BOOLEAN
    /\ pending \in 0..2

CompletionRequiresCollection == phase = "done" => pending = 0
VerifiedProgressYieldsNoCard == phase # "human"
NeverPublished == ~published
=============================================================================
