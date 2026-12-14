-------------------------- MODULE HumanContinueTarget ---------------------------
EXTENDS Naturals

(* A client sends a decision for the displayed pause. Another client or worker
   completion can retire that pause before the request reaches the engine. A
   later pause can belong to the same turn, or to its successor. Pause labels
   are opaque to the client and interpreted alongside their owner turn. Stop
   represents the runtime fence established before notifying the waiter and
   acknowledging the stop. *)

CONSTANTS IgnoreTurn, IgnorePause, IgnoreStop
VARIABLE s
vars == <<s>>

Turns == 1..2
Pauses == 1..2
Choices == {"continue", "decline"}
Init == s = [turn |-> 1, pause |-> 1, stopped |-> FALSE,
             requestTurn |-> 0, requestPause |-> 0, choice |-> "none",
             result |-> "pending", reason |-> "none",
             decidedTurn |-> 0, decidedPause |-> 0, stoppedAtDecision |-> FALSE]

Send(c) ==
    /\ s.choice = "none" /\ ~s.stopped
    /\ s' = [s EXCEPT !.requestTurn = s.turn, !.requestPause = s.pause,
                       !.choice = c]

NextPause ==
    /\ s.pause = 1 /\ ~s.stopped /\ s.result = "pending"
    /\ s' = [s EXCEPT !.pause = 2]

NextTurn ==
    /\ s.turn = 1 /\ s.result = "pending"
    /\ s' = [s EXCEPT !.turn = 2, !.pause = 1, !.stopped = FALSE]

Stop ==
    /\ ~s.stopped /\ s.result = "pending"
    /\ s' = [s EXCEPT !.stopped = TRUE]

Refusal ==
    IF ~IgnoreTurn /\ s.requestTurn # s.turn THEN "turn"
    ELSE IF ~IgnorePause /\ s.requestPause # s.pause THEN "pause"
    ELSE IF ~IgnoreStop /\ s.stopped THEN "stop"
    ELSE "none"

Deliver ==
    /\ s.choice \in Choices /\ s.result = "pending"
    /\ s' = IF Refusal = "none"
            THEN [s EXCEPT !.result = "accepted", !.decidedTurn = s.turn,
                           !.decidedPause = s.pause, !.stoppedAtDecision = s.stopped]
            ELSE [s EXCEPT !.result = "refused", !.reason = Refusal]

Next == (\E c \in Choices: Send(c)) \/ NextPause \/ NextTurn \/ Stop \/ Deliver
Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ s.turn \in Turns /\ s.pause \in Pauses /\ s.stopped \in BOOLEAN
    /\ s.requestTurn \in Turns \cup {0} /\ s.requestPause \in Pauses \cup {0}
    /\ s.choice \in Choices \cup {"none"}
    /\ s.result \in {"pending", "accepted", "refused"}
    /\ s.reason \in {"none", "turn", "pause", "stop"}
    /\ s.decidedTurn \in Turns \cup {0} /\ s.decidedPause \in Pauses \cup {0}
    /\ s.stoppedAtDecision \in BOOLEAN

DecisionMatchesTurn == s.result = "accepted" => s.requestTurn = s.decidedTurn
DecisionMatchesPause == s.result = "accepted" => s.requestPause = s.decidedPause
StopPrecedesDecision == s.result = "accepted" => ~s.stoppedAtDecision

NeverExactAccepted == ~(s.result = "accepted" /\ s.choice = "continue")
NeverStaleTurnRefused == ~(s.result = "refused" /\ s.reason = "turn")
NeverStalePauseRefused == ~(s.result = "refused" /\ s.reason = "pause")
NeverStopRefused == ~(s.result = "refused" /\ s.reason = "stop")
================================================================================
