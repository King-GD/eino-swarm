-------------------------- MODULE HistoryReceipt ----------------------------
(* One history request, worker inheritance edge, or read marker. The turn and
   receipt are checked together. Cancellation after commit preserves the
   durable start but must not let the canceled caller begin a read. *)
CONSTANTS SkipCheck, TrustInsert, LoseOwner, ForgetMode, LateRead, EraseStart,
          KeepInvalid, CommitCancelled, PublishFailed
VARIABLES phase, kind, fault, durable, adopted, visible, proceed
vars == <<phase,kind,fault,durable,adopted,visible,proceed>>
Kinds == {"report","edit","parent","read"}
Faults == {"none","skip","alter","retire","beforeCommit","afterCommit"}
Init == /\ phase = "start" /\ kind \in Kinds /\ fault \in Faults
        /\ durable = FALSE /\ adopted = FALSE /\ visible = FALSE /\ proceed = FALSE
Write ==
   /\ phase = "start" /\ phase' = "verify"
   /\ LET ok == fault \in {"none","afterCommit"}
                \/ (SkipCheck /\ fault = "skip")
                \/ (TrustInsert /\ fault = "alter")
                \/ (LoseOwner /\ fault = "retire")
                \/ (CommitCancelled /\ fault = "beforeCommit")
      IN /\ durable' = (ok \/ (KeepInvalid /\ fault = "alter"))
         /\ adopted' = (ok \/ (ForgetMode /\ kind = "edit" /\ fault = "skip"))
   /\ UNCHANGED <<kind,fault,visible,proceed>>
Publish ==
   /\ phase = "verify" /\ phase' = "done"
   /\ visible' = (adopted \/ (PublishFailed /\ fault = "alter"))
   /\ durable' = (durable /\ ~(EraseStart /\ fault = "afterCommit"))
   /\ proceed' = (adopted /\ (fault # "afterCommit" \/ LateRead))
   /\ UNCHANGED <<kind,fault,adopted>>
Spec == Init /\ [][Write \/ Publish \/ (phase = "done" /\ UNCHANGED vars)]_vars
TypeOK == /\ phase \in {"start","verify","done"} /\ kind \in Kinds /\ fault \in Faults
          /\ {durable,adopted,visible,proceed} \subseteq BOOLEAN
Atomic == phase # "start" => durable = (fault \in {"none","afterCommit"})
Confirmed == adopted => durable
Published == visible => durable
Stopped == proceed => fault = "none"
NeverRollback == ~(phase = "done" /\ kind = "parent" /\ fault = "alter" /\ ~adopted)
NeverLate == ~(phase = "done" /\ kind = "read" /\ fault = "afterCommit" /\ visible /\ ~proceed)
NeverEdit == ~(phase = "done" /\ kind = "edit" /\ proceed)
=============================================================================
