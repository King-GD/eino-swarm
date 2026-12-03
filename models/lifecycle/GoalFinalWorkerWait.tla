----------------------------- MODULE GoalFinalWorkerWait -----------------------------
EXTENDS Naturals

(* Last automatic goal continuation, with no active same-thread wake.
   A running worker generation may be waited again after resume. That wait
   does not ask the human and does not stick when the generation finishes.
   An ordinary turn still gets one automatic wait; the next running yield
   is a human pause. Finished debt may still become human, including on a
   goal. FreezeAfterOneWake spends the goal's wait on the first completion,
   so the next running generation asks the human and then sticks if the
   worker finishes while that card is up.

   MaxGen bounds resume. This is the wait decision, not admission or the
   card view. *)

CONSTANTS FreezeAfterOneWake

VARIABLES
    goalFinal,
    phase,
    generation,
    wakeUsed,
    waits,
    stuck,
    collected,
    stopStored

vars == <<goalFinal, phase, generation, wakeUsed, waits, stuck, collected, stopStored>>

MaxGen == 2
MaxWaits == 2

Init ==
    /\ goalFinal \in BOOLEAN
    /\ phase = "idle"
    /\ generation = 0
    /\ wakeUsed = FALSE
    /\ waits = 0
    /\ stuck = FALSE
    /\ collected = FALSE
    /\ stopStored = FALSE

Begin ==
    /\ phase = "idle"
    /\ phase' = "working"
    /\ UNCHANGED <<goalFinal, generation, wakeUsed, waits, stuck, collected, stopStored>>

Spawn ==
    /\ phase = "working"
    /\ generation < MaxGen
    /\ generation' = generation + 1
    /\ UNCHANGED <<goalFinal, phase, wakeUsed, waits, stuck, collected, stopStored>>

YieldRunning ==
    /\ phase = "working"
    /\ generation > 0
    /\ phase' = IF goalFinal
                THEN IF ~wakeUsed \/ ~FreezeAfterOneWake THEN "waiting" ELSE "human"
                ELSE IF ~wakeUsed THEN "waiting" ELSE "human"
    /\ UNCHANGED <<goalFinal, generation, wakeUsed, waits, stuck, collected, stopStored>>

WorkerDone ==
    /\ phase = "waiting"
    /\ waits < MaxWaits
    /\ phase' = "collecting"
    /\ generation' = 0
    /\ waits' = waits + 1
    /\ wakeUsed' = IF goalFinal THEN wakeUsed \/ FreezeAfterOneWake ELSE TRUE
    /\ UNCHANGED <<goalFinal, stuck, collected, stopStored>>

WorkerDoneWhileHuman ==
    /\ phase = "human"
    /\ generation > 0
    /\ generation' = 0
    /\ stuck' = IF goalFinal THEN TRUE ELSE stuck
    /\ UNCHANGED <<goalFinal, phase, wakeUsed, waits, collected, stopStored>>

HumanContinue ==
    /\ phase = "human"
    /\ phase' = "collecting"
    /\ UNCHANGED <<goalFinal, generation, wakeUsed, waits, stuck, collected, stopStored>>

ResumeOrFinish ==
    /\ phase = "collecting"
    /\ \/ /\ generation < MaxGen
          /\ generation' = generation + 1
          /\ phase' = "working"
          /\ UNCHANGED <<goalFinal, wakeUsed, waits, stuck, collected, stopStored>>
       \/ /\ generation = 0
          /\ phase' = "done"
          /\ collected' = TRUE
          /\ UNCHANGED <<goalFinal, generation, wakeUsed, waits, stuck, stopStored>>

AbandonFinished ==
    /\ phase = "collecting"
    /\ generation = 0
    /\ phase' = "human"
    /\ UNCHANGED <<goalFinal, generation, wakeUsed, waits, stuck, collected, stopStored>>

Stop ==
    /\ phase \in {"working", "waiting", "human", "collecting"}
    /\ ~stopStored
    /\ stopStored' = TRUE
    /\ phase' = "stopped"
    /\ UNCHANGED <<goalFinal, generation, wakeUsed, waits, stuck, collected>>

Terminal ==
    /\ phase \in {"done", "stopped"}
    /\ UNCHANGED vars

Next ==
    Begin \/ Spawn \/ YieldRunning \/ WorkerDone \/ WorkerDoneWhileHuman
    \/ HumanContinue \/ ResumeOrFinish \/ AbandonFinished \/ Stop \/ Terminal

Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ goalFinal \in BOOLEAN
    /\ phase \in {"idle", "working", "waiting", "human", "collecting", "done", "stopped"}
    /\ generation \in 0..MaxGen
    /\ wakeUsed \in BOOLEAN
    /\ waits \in 0..MaxWaits
    /\ stuck \in BOOLEAN
    /\ collected \in BOOLEAN
    /\ stopStored \in BOOLEAN

RunningGoalDoesNotAskHuman ==
    ~(goalFinal /\ generation > 0 /\ phase = "human")

GoalFinishDoesNotStick ==
    ~stuck

NeverTwoGoalWaits ==
    ~(goalFinal /\ waits >= 2 /\ phase = "collecting")

NeverOrdinaryRunningHuman ==
    ~(~goalFinal /\ wakeUsed /\ generation > 0 /\ phase = "human")

NeverStopBeforeCollection ==
    ~(stopStored /\ ~collected /\ phase = "stopped")

NeverGoalCollected ==
    ~(goalFinal /\ collected /\ phase = "done")
=============================================================================
