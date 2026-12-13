---------------------------- MODULE TaskNotice -----------------------------
EXTENDS Naturals
(* One loaded recipient event. Its text may also occur on an ordinary process
   row. Repeated delivery represents history overlapping a live subscription. *)
CONSTANTS FoldPeer, QuietPC, QuietPhone, GuessFromText, Duplicate, ShowQuiet
VARIABLES client, kind, quiet, folded, deliveries, rows, tagged
vars == <<client,kind,quiet,folded,deliveries,rows,tagged>>
Init == /\ client \in {"pc","phone"} /\ kind \in {"peer","process","similar"}
        /\ quiet \in BOOLEAN /\ folded \in BOOLEAN
        /\ deliveries = 0 /\ rows = 0 /\ tagged = FALSE
Accept == /\ deliveries < 2 /\ deliveries' = deliveries+1
          /\ tagged' = (kind = "peer" \/ (kind = "similar" /\ GuessFromText))
          /\ rows' = IF Duplicate THEN rows+1 ELSE 1
          /\ UNCHANGED <<client,kind,quiet,folded>>
Toggle == /\ folded' = ~folded /\ UNCHANGED <<client,kind,quiet,deliveries,rows,tagged>>
CompleteQuiet == /\ ~quiet /\ quiet' = TRUE /\ UNCHANGED <<client,kind,folded,deliveries,rows,tagged>>
Spec == Init /\ [][Accept \/ Toggle \/ CompleteQuiet]_vars
TypeOK == /\ client \in {"pc","phone"} /\ kind \in {"peer","process","similar"}
          /\ {quiet,folded,tagged} \subseteq BOOLEAN /\ {deliveries,rows} \subseteq 0..2
Retained == ~quiet \/ (IF tagged THEN ~(IF client = "pc" THEN QuietPC ELSE QuietPhone) ELSE ShowQuiet)
Visible == rows > 0 /\ Retained /\ (client = "phone" \/ ~folded \/ (tagged /\ ~FoldPeer))
AlwaysShown == deliveries > 0 /\ kind = "peer" => Visible
OnlyPeer == tagged => kind = "peer"
NoNoise == quiet /\ kind = "process" => ~Visible
Once == rows <= 1
NeverReplay == ~(client = "pc" /\ tagged /\ deliveries = 2 /\ folded /\ Visible)
NeverQuiet == ~(client = "phone" /\ quiet /\ tagged /\ Visible)
============================================================================
