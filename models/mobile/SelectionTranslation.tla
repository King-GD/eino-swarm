----------------------- MODULE SelectionTranslation -----------------------
EXTENDS Naturals
CONSTANTS RetainPanel, IgnoreCancel, CancelAny, PublishClosed, ShowLate
VARIABLES state
vars == <<state>>

(* One in-flight call. Model completion precedes the reply lock; a matching
   cancel can still win the lock. A client rebind is independent of the RPC. *)
Init == state = [phase |-> "running", owner |-> 1, panel |-> "loading",
                 cancel |-> "none", closed |-> FALSE, reply |-> "none"]
(* Each preview uses the same publication lock and current panel as the
   final reply. Cancellation may discard the rest of an existing stream. *)
Preview == /\ state.phase = "running" /\ ~state.closed /\ state.cancel # "same"
           /\ (state.owner = 1 \/ ShowLate)
           /\ state' = [state EXCEPT !.panel = "preview"]
Ready == /\ state.phase = "running"
         /\ state' = [state EXCEPT !.phase = "ready"]
Cancel == /\ state.phase # "sent" /\ ~state.closed /\ state.cancel = "none"
          /\ \E target \in {"same", "other"} : state' = [state EXCEPT !.cancel = target]
Close == /\ state.phase # "sent" /\ ~state.closed
         /\ state' = [state EXCEPT !.closed = TRUE]
Rebind == /\ state.owner = 1
          /\ state' = [state EXCEPT !.owner = 2, !.panel = IF RetainPanel THEN @ ELSE "idle"]
Publish ==
    /\ state.phase = "ready"
    /\ LET cancelled == (state.cancel = "same" /\ ~IgnoreCancel) \/ (state.cancel = "other" /\ CancelAny)
           reply == IF state.closed /\ ~PublishClosed THEN "none" ELSE IF cancelled THEN "cancelled" ELSE "result"
       IN state' = [state EXCEPT !.phase = "sent", !.reply = reply,
                    !.panel = IF reply # "none" /\ (state.owner = 1 \/ ShowLate) THEN reply ELSE @]
Spec == Init /\ [][Preview \/ Ready \/ Cancel \/ Close \/ Rebind \/ Publish]_vars
TypeOK == /\ state.phase \in {"running", "ready", "sent"} /\ state.owner \in 1..2
          /\ state.panel \in {"loading", "preview", "idle", "result", "cancelled"}
          /\ state.cancel \in {"none", "same", "other"} /\ state.closed \in BOOLEAN
          /\ state.reply \in {"none", "result", "cancelled"}
FreshPanel == state.owner = 2 => state.panel = "idle"
MatchingWins == state.phase = "sent" /\ ~state.closed /\ state.cancel = "same" => state.reply = "cancelled"
UnrelatedSafe == state.phase = "sent" /\ ~state.closed /\ state.cancel = "other" => state.reply = "result"
ClosedSilent == state.closed => state.reply = "none"
NeverCancelled == state.reply # "cancelled"
NeverLate == ~(state.owner = 2 /\ state.reply = "result")
NeverClosed == ~(state.phase = "sent" /\ state.closed)
=============================================================================
