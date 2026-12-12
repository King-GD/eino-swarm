--------------------------- MODULE InboxCompletion ---------------------------
EXTENDS Naturals

CONSTANTS BlindPage, DropReadFence, IgnoreReset, PinCurrent
VARIABLES state
vars == <<state>>

(* One task, one outstanding List or More, one intervening read receipt.
   Numbers are ordered completion identities, not event arrival order. *)
Init == state \in {[reply |-> seq, current |-> 1, unread |-> TRUE,
                    receipt |-> "none", pending |-> TRUE, reset |-> FALSE] : seq \in 1..3}

Receipt == /\ state.pending /\ ~state.reset /\ state.receipt = "none"
           /\ \E kind \in {"read", "newer"} :
                state' = [state EXCEPT !.receipt = kind, !.unread = (kind = "newer"),
                          !.current = IF kind = "newer" THEN 2 ELSE 1]
Reset == /\ state.pending /\ ~state.reset
         /\ state' = [state EXCEPT !.reset = TRUE, !.current = 0, !.unread = FALSE]
Deliver ==
    /\ state.pending
    /\ LET reject == (state.reset /\ ~IgnoreReset)
                     \/ (~BlindPage /\ state.current > state.reply)
                     \/ (PinCurrent /\ state.receipt = "newer")
           read == state.receipt = "read" /\ state.reply = 1 /\ ~DropReadFence
       IN state' = IF reject THEN [state EXCEPT !.pending = FALSE]
                   ELSE [state EXCEPT !.pending = FALSE, !.current = state.reply, !.unread = ~read]

Spec == Init /\ [][Receipt \/ Reset \/ Deliver]_vars
TypeOK == /\ state.current \in 0..3 /\ state.reply \in 1..3
          /\ state.receipt \in {"none", "read", "newer"}
          /\ state.reset \in BOOLEAN /\ state.unread \in BOOLEAN /\ state.pending \in BOOLEAN
KeepsNewer == ~state.reset /\ state.receipt = "newer" => state.current >= 2 /\ state.unread
ReadStaysRead == ~state.reset /\ state.receipt = "read" /\ state.current = 1 => ~state.unread
ResetFencesPage == state.reset => state.current = 0 /\ ~state.unread
AcceptsLater == ~state.reset /\ ~state.pending /\ state.reply = 3 => state.current = 3 /\ state.unread
NeverStalePage == ~(~state.reset /\ ~state.pending /\ state.reply = 1 /\ state.current = 2)
NeverLaterPage == ~(~state.pending /\ state.receipt = "newer" /\ state.current = 3)
=============================================================================
