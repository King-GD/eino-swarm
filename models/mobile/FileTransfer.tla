--------------------------- MODULE FileTransfer ---------------------------
EXTENDS Naturals
CONSTANTS IgnoreRevision, IgnoreRoot, AcceptGap, PublishLate, KeepPaging
VARIABLES phase, reply, cancelled, offset, delivered, continued
vars == <<phase, reply, cancelled, offset, delivered, continued>>
Init == /\ phase = "first" /\ cancelled = FALSE /\ offset = 0
        /\ delivered = FALSE /\ continued = FALSE
        /\ reply \in {"same", "legacy", "root", "revision", "gap"}
First == /\ phase = "first" /\ phase' = "waiting" /\ offset' = 1
         /\ UNCHANGED <<reply, cancelled, delivered, continued>>
Cancel == /\ phase \in {"waiting", "progress"} /\ ~cancelled /\ cancelled' = TRUE
          /\ UNCHANGED <<phase, reply, offset, delivered, continued>>
Accept == CASE reply = "root" -> IgnoreRoot
            [] reply = "revision" -> IgnoreRevision
            [] reply = "gap" -> AcceptGap
            [] OTHER -> TRUE
NextPage == /\ phase = "waiting" /\ continued' = (~cancelled \/ KeepPaging)
            /\ phase' = IF continued' THEN "request" ELSE "refused"
            /\ UNCHANGED <<reply, cancelled, delivered, offset>>
Receive == /\ phase = "request" /\ phase' = IF Accept THEN "progress" ELSE "refused"
           /\ offset' = IF Accept THEN 2 ELSE offset
           /\ UNCHANGED <<reply, cancelled, delivered, continued>>
Publish == /\ phase = "progress" /\ phase' = "done"
           /\ delivered' = (~cancelled \/ PublishLate)
           /\ UNCHANGED <<reply, cancelled, offset, continued>>
Spec == Init /\ [][First \/ Cancel \/ NextPage \/ Receive \/ Publish]_vars
TypeOK == /\ phase \in {"first", "waiting", "request", "progress", "refused", "done"}
          /\ reply \in {"same", "legacy", "root", "revision", "gap"}
          /\ offset \in 0..2 /\ {cancelled, delivered, continued} \subseteq BOOLEAN
SameRevision == reply = "revision" => offset < 2
SameRoot == reply = "root" => offset < 2
Contiguous == reply = "gap" => offset < 2
NoLateDelivery == cancelled => ~delivered
NoMorePages == cancelled /\ phase = "request" => ~continued
NeverComplete == ~(reply = "same" /\ delivered /\ offset = 2)
NeverLegacy == ~(reply = "legacy" /\ delivered)
NeverCancel == ~(cancelled /\ offset = 2 /\ phase = "done" /\ ~delivered)
NeverReject == ~(reply = "revision" /\ phase = "refused" /\ ~cancelled)
===========================================================================
