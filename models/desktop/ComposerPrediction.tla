------------------------- MODULE ComposerPrediction -------------------------
EXTENDS Naturals
CONSTANTS TrimInput, IgnoreContext, SkipReset, AcceptOld, AutoSend
VARIABLES state
vars == <<state>>

(* One completed turn, a possible reset and an out-of-order reply.
   The draft can change after a suggestion first becomes visible. *)
Init == state = [latest |-> 1, offer |-> 0, draft |-> "empty", reset |-> FALSE,
                 action |-> "none", delivered |-> FALSE]
Reply == /\ state.action = "none"
         /\ \E turn \in 1..state.latest :
              /\ turn = state.latest \/ AcceptOld
              /\ state' = [state EXCEPT !.offer = turn]
Reset == /\ state.action = "none" /\ ~state.reset
         /\ state' = [state EXCEPT !.reset = TRUE, !.latest = 2,
                      !.offer = IF SkipReset THEN @ ELSE 0]
Edit == /\ state.action = "none" /\ state.draft = "empty"
        /\ \E content \in {"space", "text", "quote", "file"} :
             state' = [state EXCEPT !.draft = content]
Use == /\ state.action = "none" /\ state.offer # 0
       /\ state.draft = "empty" \/ (TrimInput /\ state.draft = "space")
          \/ (IgnoreContext /\ state.draft \in {"quote", "file"})
       /\ \E choice \in {"insert", "chip"} :
            state' = [state EXCEPT !.action = choice, !.delivered = (choice = "chip" \/ AutoSend)]
Spec == Init /\ [][Reply \/ Reset \/ Edit \/ Use]_vars
TypeOK == /\ state.latest \in 1..2 /\ state.offer \in 0..2 /\ state.reset \in BOOLEAN
          /\ state.draft \in {"empty", "space", "text", "quote", "file"}
          /\ state.action \in {"none", "insert", "chip"} /\ state.delivered \in BOOLEAN
OnlyCurrent == state.offer \in {0, state.latest}
PreservesInput == state.action # "none" => state.draft = "empty"
InsertOnly == state.action = "insert" => ~state.delivered
NeverInsert == state.action # "insert"
NeverNewChip == ~(state.reset /\ state.action = "chip" /\ state.delivered)
NeverLateEdit == ~(state.offer # 0 /\ state.draft = "space")
=============================================================================
