-------------------------- MODULE FollowupDelivery --------------------------
EXTENDS Naturals

(* A delayed client targets turn 1 and the second queued message. Finishing
   can race with delivery. SplitInterrupt models the old second RPC, which
   accepts only a conversation ID and can preempt its successor. The
   explicit queue fallback can also encounter a new turn's human question
   after it observed idle. QueueFallbackAnswers restores the old implicit
   text answer on that path. LiveSteerWithoutInput allows a delivery even
   though storage omitted a required row. *)
CONSTANTS
    SplitInterrupt, QueueFallbackAnswers, LiveSteerWithoutInput

VARIABLES active, queue, delivered, interrupt, pending, inputSaved, composer, request
insertion == <<active, queue, delivered, interrupt, pending, inputSaved>>
fallback == <<composer, request>>
vars == <<insertion, fallback>>

Init == /\ active = 1 /\ queue = {"first", "selected"}
        /\ delivered = 0 /\ interrupt = 0 /\ pending = FALSE /\ inputSaved = FALSE
        /\ composer = "idle" /\ request = "unsent"

Finish == /\ active = 1 /\ active' = 2
          /\ UNCHANGED <<queue, delivered, interrupt, pending, inputSaved, fallback>>

Insert == /\ active = 1 /\ "selected" \in queue
          /\ queue' = queue \ {"selected"} /\ delivered' = active
          /\ inputSaved' = ~LiveSteerWithoutInput
          /\ UNCHANGED <<active, pending, interrupt, fallback>>

InsertNow == /\ active = 1 /\ "selected" \in queue
             /\ queue' = queue \ {"selected"} /\ delivered' = active
             /\ inputSaved' = ~LiveSteerWithoutInput
             /\ IF SplitInterrupt
                   THEN /\ pending' = TRUE /\ UNCHANGED interrupt
                   ELSE /\ interrupt' = active /\ UNCHANGED pending
             /\ UNCHANGED <<active, fallback>>

DelayedInterrupt == /\ SplitInterrupt /\ pending
                    /\ interrupt' = active /\ pending' = FALSE
                    /\ UNCHANGED <<active, queue, delivered, inputSaved, fallback>>

ObserveIdle == /\ composer = "idle" /\ request = "unsent"
               /\ request' = "observedIdle" /\ UNCHANGED <<composer, insertion>>

OtherTurnAsks == /\ composer = "idle"
                 /\ composer' = "asking" /\ UNCHANGED <<request, insertion>>

FallbackStart == /\ composer = "idle" /\ request = "observedIdle"
                 /\ composer' = "started" /\ request' = "started"
                 /\ UNCHANGED insertion

FallbackQueue == /\ composer = "asking" /\ request = "observedIdle"
                 /\ IF QueueFallbackAnswers
                      THEN /\ composer' = "answered" /\ request' = "answered"
                      ELSE /\ UNCHANGED composer /\ request' = "queued"
                 /\ UNCHANGED insertion

Next == Finish \/ Insert \/ InsertNow \/ DelayedInterrupt \/
        ObserveIdle \/ OtherTurnAsks \/ FallbackStart \/ FallbackQueue
Spec == Init /\ [][Next]_vars

TypeOK == /\ active \in 1..2 /\ queue \subseteq {"first", "selected"}
          /\ delivered \in 0..1 /\ interrupt \in 0..2 /\ pending \in BOOLEAN
          /\ inputSaved \in BOOLEAN
          /\ composer \in {"idle", "asking", "started", "answered"}
          /\ request \in {"unsent", "observedIdle", "started", "queued", "answered"}
InterruptMatchesDelivery == interrupt # 0 => interrupt = delivered
ExplicitQueueNeverAnswers == request # "answered"
DeliveryHasSavedInput == delivered # 0 => inputSaved
NeverInsertNow == interrupt = 0
NeverInsertWithoutInterrupt == delivered = 0 \/ interrupt # 0
NeverKeepOtherRow == delivered = 0 \/ "first" \notin queue
NeverQueueBehindAsk == ~(composer = "asking" /\ request = "queued")
NeverStartAfterIdle == request # "started"
=============================================================================
