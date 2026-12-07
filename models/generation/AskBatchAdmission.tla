--------------------------- MODULE AskBatchAdmission ---------------------------
EXTENDS Naturals

CONSTANTS AdmitEveryValidCall, IncludeSettledRawCallOnRestore
VARIABLES s
vars == <<s>>

Calls == 1..2
States == {"unstarted", "rejected", "waiting", "answered"}

Selection(valid) == IF 1 \in valid THEN 1 ELSE IF 2 \in valid THEN 2 ELSE 0
Init ==
    \E valid \in SUBSET Calls:
        s = [valid |-> valid, state |-> [id \in Calls |-> "unstarted"],
             owner |-> 0, restored |-> FALSE]

(* Tool executors can enter in either order. The assistant batch has already
   been validated. Earlier malformed calls get their own error receipts. *)
Dispatch(id) ==
    /\ s.state[id] = "unstarted"
    /\ LET admitted == id \in s.valid /\ (AdmitEveryValidCall \/ id = Selection(s.valid))
       IN s' = [s EXCEPT !.state[id] = IF admitted THEN "waiting" ELSE "rejected",
                        !.owner = IF admitted THEN id ELSE @]

Answer ==
    /\ s.owner # 0
    /\ s.state[s.owner] = "waiting"
    /\ s' = [s EXCEPT !.state[s.owner] = "answered", !.owner = 0]

(* The earlier raw call is still unpaired in events because its refusal
   write was lost. The existing filtered recovery read takes the original
   checkpoint's settled refusal into account before recovering its pending ask. *)
RestoreAfterLostRefusal ==
    /\ s.owner = 2 /\ s.state[1] = "rejected" /\ ~s.restored
    /\ s' = [s EXCEPT !.restored = TRUE, !.owner = IF IncludeSettledRawCallOnRestore THEN 0 ELSE @]

Next == (\E id \in Calls: Dispatch(id)) \/ Answer \/ RestoreAfterLostRefusal
Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ s.valid \in SUBSET Calls /\ s.state \in [Calls -> States]
    /\ s.owner \in 0..2 /\ s.restored \in BOOLEAN
EveryWaiterOwnsAnswerSlot == \A id \in Calls: s.state[id] = "waiting" => s.owner = id
OnlyOneQuestionPublished ==
    \A id \in Calls: s.state[id] \in {"waiting", "answered"} => id = Selection(s.valid)
NeverRejectSiblingThenAnswer ==
    ~(s.valid = Calls /\ s.state[1] = "answered" /\ s.state[2] = "rejected")
NeverValidCallAfterInvalid ==
    ~(s.valid = {2} /\ s.state[1] = "rejected" /\ s.state[2] = "answered")
NeverRestoreSecondAfterInvalidFirst ==
    ~(s.valid = {2} /\ s.restored /\ s.state[1] = "rejected" /\ s.state[2] = "answered")
=================================================================================
