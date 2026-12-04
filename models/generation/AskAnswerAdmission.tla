----------------------- MODULE AskAnswerAdmission -----------------------
EXTENDS Naturals, Sequences

CONSTANTS AllowSecondAnswer, IgnoreCapturedTurn, AckClearsVisiblePause, AdmitAfterFailedReadiness
VARIABLES host, client
vars == <<host, client>>

Turns == 1..2
Phases == {"published", "waiting", "consumed", "failed", "settled"}

(* The two turns may reuse the same provider call ID. Concrete requests carry
   the turn as well as the original call. One client response can be delayed. *)
Init ==
    /\ host = [turn |-> 1, phase |-> "published", accepted |-> <<>>,
               request |-> 0, routed |-> 0, used |-> 0, checkpoint |-> 0,
               restarted |-> FALSE]
    /\ client = [owner |-> 1, visible |-> TRUE, ack |-> 0, lastAck |-> 0]

CaptureRequest ==
    /\ host.request = 0
    /\ host.phase \in {"published", "waiting"}
    /\ host' = [host EXCEPT !.request = host.turn]
    /\ UNCHANGED client

SubmitAnswer ==
    /\ host.request # 0
    /\ host.phase # "settled"
    /\ host.phase # "failed" \/ AdmitAfterFailedReadiness
    /\ Len(host.accepted) < 2
    /\ IgnoreCapturedTurn \/ host.request = host.turn
    /\ AllowSecondAnswer \/ Len(host.accepted) = 0
    /\ host' = [host EXCEPT !.accepted = Append(@, host.request),
                 !.routed = host.turn, !.request = 0]
    /\ client' = [client EXCEPT !.ack = host.turn]

ArmWaiter ==
    /\ host.phase = "published"
    /\ host' = [host EXCEPT !.phase = "waiting"]
    /\ UNCHANGED client

(* The raw call can still be on disk even after the attempt to create its
   validated waiter failed. An older client may already hold its call ID. *)
FailReadiness ==
    /\ host.phase = "published" /\ Len(host.accepted) = 0
    /\ host' = [host EXCEPT !.phase = "failed"]
    /\ UNCHANGED client

Consume ==
    /\ host.phase = "waiting" /\ Len(host.accepted) > 0
    /\ host' = [host EXCEPT !.phase = "consumed", !.used = Len(host.accepted)]
    /\ UNCHANGED client

Settle ==
    /\ host.phase # "settled"
    /\ host' = [host EXCEPT !.phase = "settled"]
    /\ client' = [client EXCEPT !.visible = IF client.owner = host.turn THEN FALSE ELSE @]

Handoff ==
    /\ host.phase \notin {"settled", "failed"} /\ ~host.restarted
    /\ host' = [host EXCEPT !.checkpoint = Len(host.accepted), !.restarted = TRUE,
                 !.phase = IF Len(host.accepted) = 0 THEN "waiting" ELSE "consumed",
                 !.used = Len(host.accepted)]
    /\ UNCHANGED client

NextTurn ==
    /\ host.turn = 1 /\ host.phase = "settled"
    /\ host' = [host EXCEPT !.turn = 2, !.phase = "published", !.accepted = <<>>,
                 !.routed = 0, !.used = 0, !.checkpoint = 0, !.restarted = FALSE]
    /\ client' = [client EXCEPT !.owner = 2, !.visible = TRUE]

SwitchConversation ==
    /\ client.owner # 3
    /\ UNCHANGED host
    /\ client' = [client EXCEPT !.owner = 3, !.visible = TRUE]

DeliverReply ==
    /\ client.ack # 0
    /\ UNCHANGED host
    /\ client' = [client EXCEPT !.lastAck = client.ack, !.ack = 0,
                   !.visible = IF AckClearsVisiblePause THEN FALSE ELSE @]

Next == CaptureRequest \/ SubmitAnswer \/ ArmWaiter \/ FailReadiness \/ Consume \/ Settle
        \/ Handoff \/ NextTurn \/ SwitchConversation \/ DeliverReply
Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ host.turn \in Turns /\ host.phase \in Phases
    /\ host.request \in 0..2 /\ host.routed \in 0..2
    /\ Len(host.accepted) <= 2 /\ \A i \in 1..Len(host.accepted): host.accepted[i] \in Turns
    /\ host.used \in 0..2 /\ host.checkpoint \in 0..2 /\ host.restarted \in BOOLEAN
    /\ client.owner \in 1..3 /\ client.visible \in BOOLEAN
    /\ client.ack \in 0..2 /\ client.lastAck \in 0..2

OneAcceptedAnswer == Len(host.accepted) <= 1
AnswerOwnsTurn == \A i \in 1..Len(host.accepted): host.accepted[i] = host.routed
VisiblePauseFollowsTurnEvents ==
    (client.owner = 3 \/ (client.owner = host.turn /\ host.phase # "settled")) => client.visible
FirstAnswerSurvivesHandoff == host.checkpoint > 0 => host.used = 1
FailedReadinessRefusesAnswer == host.phase = "failed" => Len(host.accepted) = 0

NeverAcceptedBeforeWaiter == ~(Len(host.accepted) = 1 /\ host.phase = "published")
NeverAwaitingAfterConsumption == ~(host.phase = "consumed" /\ host.used = 1)
NeverFirstAnswerRestarted == ~(host.restarted /\ host.checkpoint = 1 /\ host.used = 1)
NeverSameCallSuccessor == ~(host.turn = 2 /\ host.request = 1 /\ host.phase = "waiting")
NeverAckAfterNewAsk ==
    ~(host.turn = 2 /\ host.phase = "waiting" /\ client.owner = 2 /\ client.lastAck = 1)
NeverAckAfterSwitch == ~(client.owner = 3 /\ client.lastAck # 0 /\ client.visible)
NeverPendingRequestAfterFailedReadiness == ~(host.phase = "failed" /\ host.request = host.turn)
=============================================================================
