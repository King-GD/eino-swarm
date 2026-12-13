-------------------------- MODULE TraceProjection --------------------------
CONSTANTS RawCLI, RawPhone, RawHTTP, ClipFirst, RewriteStore, LoseText,
          MixOwner, SplitSnapshot, InventGeneration, DropGeneration, HideFailure
Clients == {"cli","http","phone"}
Bodies == {"plain","protected","checkpoint"}
Versions == {"before","after"}
Generations == {"known","legacy"}
VARIABLES client, body, stored, view, step, owned, selected, version, rows,
          generation, printed, success, failed
vars == <<client, body, stored, view, step, owned, selected, version, rows,
          generation, printed, success, failed>>
Init ==
  /\ client \in Clients /\ body \in Bodies /\ stored = body
  /\ step = "open" /\ view = "none"
  /\ owned \in BOOLEAN /\ selected = FALSE /\ version = "before" /\ rows = "none"
  /\ generation \in Generations /\ printed = "none" /\ failed \in BOOLEAN /\ success = FALSE
Advance == /\ step = "open" /\ version = "before" /\ version' = "after"
           /\ UNCHANGED <<client,body,stored,view,step,owned,selected,rows,generation,printed,success,failed>>
Read == /\ step = "open" /\ step' = "read"
        /\ selected' = (owned \/ (client # "phone" /\ MixOwner))
        /\ rows' = IF client # "phone" /\ SplitSnapshot THEN version ELSE "before"
        /\ UNCHANGED <<client,body,stored,view,owned,version,generation,printed,success,failed>>
Bypass == (client = "phone" /\ RawPhone) \/ (client = "cli" /\ RawCLI) \/ (client = "http" /\ RawHTTP)
Render == CASE client = "phone" /\ body = "checkpoint" -> "hidden"
            [] body = "plain" -> IF LoseText THEN "hidden" ELSE "plain"
            [] Bypass \/ (client = "phone" /\ ClipFirst) -> "raw"
            [] OTHER -> "redacted"
Present ==
  LET ready == ~failed \/ HideFailure
  IN /\ step = "read" /\ step' = "done" /\ success' = ready
     /\ stored' = IF RewriteStore THEN "redacted" ELSE stored
     /\ view' = IF selected /\ ready THEN Render ELSE "none"
     /\ printed' = IF client = "phone" \/ ~ready \/ ~selected THEN "none"
                   ELSE IF InventGeneration THEN "known" ELSE IF DropGeneration THEN "legacy" ELSE generation
     /\ UNCHANGED <<client,body,owned,selected,version,rows,generation,failed>>
Spec == Init /\ [][Advance \/ Read \/ Present \/ (step = "done" /\ UNCHANGED vars)]_vars
TypeOK == /\ client \in Clients /\ body \in Bodies /\ step \in {"open","read","done"}
          /\ version \in Versions /\ rows \in Versions \cup {"none"}
          /\ generation \in Generations /\ printed \in Generations \cup {"none"}
          /\ {owned,selected,success,failed} \subseteq BOOLEAN
Private == view # "raw"
Original == stored = body
Ordinary == step = "done" /\ success /\ selected /\ body = "plain" => view = "plain"
Scoped == selected => owned
Snapshot == rows # "after"
Attribution == printed # "none" => printed = generation
Failure == failed => ~success
NeverCLI == ~(client = "cli" /\ view = "redacted" /\ printed = "known" /\ version = "after")
NeverPhone == ~(client = "phone" /\ view = "redacted")
NeverHTTP == ~(client = "http" /\ view = "redacted" /\ printed = "legacy")
NeverHidden == ~(client = "phone" /\ view = "hidden")
===========================================================================
