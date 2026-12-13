--------------------------- MODULE StagedInput ----------------------------
EXTENDS Naturals
CONSTANTS EarlyDrop, Concurrent, DropOther, KeepClaim, SkipDestination, SkipShape
Clients == {"first", "second"}
Batch == {"photo", "note"}
Initial == Batch \cup {"other"}
VARIABLES staged, active, finished, accepted, refused, raw
vars == <<staged, active, finished, accepted, refused, raw>>
Init == /\ staged = Initial /\ active = {} /\ finished = {} /\ accepted = {}
        /\ refused = {} /\ raw = FALSE
Claim(client) ==
  /\ client \notin finished \cup active /\ Batch \subseteq staged
  /\ Concurrent \/ active = {}
  /\ active' = active \cup {client}
  /\ staged' = IF EarlyDrop THEN staged \ Batch ELSE staged
  /\ UNCHANGED <<finished, accepted, refused, raw>>
Outcomes == {"ready", "badMedia", "missingDestination", "badDelivery"}
Settle(client, outcome) ==
  LET ok == outcome = "ready" \/ (SkipDestination /\ outcome = "missingDestination")
             \/ (SkipShape /\ outcome = "badDelivery")
  IN
  /\ client \in active
  /\ active' = IF KeepClaim /\ ~ok THEN active ELSE active \ {client}
  /\ finished' = finished \cup {client}
  /\ accepted' = IF ok THEN accepted \cup {client} ELSE accepted
  /\ refused' = IF outcome = "ready" THEN refused ELSE refused \cup {client}
  /\ staged' = IF ok THEN IF DropOther THEN {} ELSE staged \ Batch ELSE staged
  /\ UNCHANGED raw
Take == /\ ~raw /\ "note" \in staged /\ (Concurrent \/ active = {})
        /\ raw' = TRUE /\ staged' = staged \ {"note"}
        /\ UNCHANGED <<active, accepted, refused, finished>>
Next == Take \/ (\E client \in Clients : Claim(client) \/ (\E result \in Outcomes : Settle(client, result)))
Spec == Init /\ [][Next \/ UNCHANGED vars]_vars
TypeOK == /\ staged \subseteq Initial /\ raw \in BOOLEAN
          /\ {active, accepted, finished, refused} \subseteq SUBSET Clients
Retryable == accepted = {} /\ ~raw => staged = Initial
Exclusive == /\ active # Clients /\ accepted # Clients /\ (raw => accepted = {} /\ active = {})
Unrelated == "other" \in staged
Released == active \cap finished = {}
Admitted == accepted \cap refused = {}
NeverRetry == ~(refused = {"first"} /\ accepted = {"second"})
NeverTake == ~(raw /\ refused # {})
NeverAccepted == ~(accepted = {"first"} /\ staged = {"other"})
===========================================================================
