------------------------- MODULE ContinuePauseAdmission -------------------------
EXTENDS Naturals, Sequences

CONSTANT ReopenDrainedWaiter
VARIABLE s
vars == <<s>>

Decisions == {"continue", "decline"}
Init == s = [phase |-> "waiting", channel |-> "empty", applied |-> "empty",
             accepted |-> <<>>, checkpoint |-> "empty"]

Admit(decision) ==
    /\ s.phase \in {"waiting", "received"}
    /\ s.channel = "empty"
    /\ ReopenDrainedWaiter \/ Len(s.accepted) = 0
    /\ Len(s.accepted) < 2
    /\ s' = [s EXCEPT !.channel = decision, !.accepted = Append(@, decision)]

Receive ==
    /\ s.phase = "waiting" /\ s.channel \in Decisions
    /\ s' = [s EXCEPT !.phase = "received", !.applied = s.channel, !.channel = "empty"]

SaveCheckpoint ==
    /\ s.phase \in {"waiting", "received"} /\ Len(s.accepted) > 0
    /\ s' = [s EXCEPT !.phase = "saved", !.checkpoint = s.accepted[Len(s.accepted)]]

Finish ==
    /\ s.phase = "received"
    /\ s' = [s EXCEPT !.phase = "settled"]

Stop ==
    /\ s.phase \in {"waiting", "received"}
    /\ s' = [s EXCEPT !.phase = "stopped"]

Next == (\E d \in Decisions: Admit(d)) \/ Receive \/ SaveCheckpoint \/ Finish \/ Stop
Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ s.phase \in {"waiting", "received", "saved", "settled", "stopped"}
    /\ Len(s.accepted) <= 2 /\ \A i \in 1..Len(s.accepted): s.accepted[i] \in Decisions
    /\ s.channel \in Decisions \cup {"empty"} /\ s.applied \in Decisions \cup {"empty"}
    /\ s.checkpoint \in Decisions \cup {"empty"}
OnlyOneDecision == Len(s.accepted) <= 1
CheckpointKeepsHumanDecision ==
    (s.phase = "saved" /\ s.applied \in Decisions) => s.checkpoint = s.applied

NeverContinueAfterReceive ==
    ~(s.phase = "received" /\ s.applied = "continue" /\ s.channel = "empty")
NeverDeclineCheckpoint == ~(s.phase = "saved" /\ s.checkpoint = "decline")
NeverContinueCheckpoint == ~(s.phase = "saved" /\ s.checkpoint = "continue")
=================================================================================
