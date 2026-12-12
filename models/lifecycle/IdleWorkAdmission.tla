---------------------------- MODULE IdleWorkAdmission ----------------------------
EXTENDS Naturals

(* HTTP clients and data transfers need not hold shell presence. Scheduled work
   never has one. All reserve engine ownership before preparing or restoring a
   runtime. The watcher samples runtimes without holding the engine lock. *)
CONSTANTS IgnorePreparingAdmission, IgnoreAdmissionEpoch, IgnoreRestoreEpoch,
          IgnoreFinalizingTurn, AdmitAfterIdle
VARIABLE s
vars == <<s>>

Origins == {"http", "schedule", "restore"}
Stages == {"idle", "preparing", "running", "finalizing", "done"}

Init == s = [phase |-> "serving", stage |-> "idle", origin |-> "none",
             revision |-> 1, sampled |-> 0, late |-> FALSE]

Prepare(origin) ==
    /\ s.stage = "idle" /\ s.revision < 3
    /\ s.phase = "serving" \/ AdmitAfterIdle
    /\ s' = [s EXCEPT !.stage = "preparing", !.origin = origin,
                       !.revision = IF origin = "restore" /\ IgnoreRestoreEpoch THEN @ ELSE @ + 1,
                       !.late = s.phase # "serving"]

Refuse ==
    /\ s.stage = "preparing" /\ s.phase = "serving"
    /\ s' = [s EXCEPT !.stage = "idle", !.origin = "none"]

Occupy ==
    /\ s.stage = "preparing" /\ s.phase = "serving"
    /\ s' = [s EXCEPT !.stage = "running"]

(* The runtime may appear idle to a new sender while the finish gate still
   owns persistence of the terminal event and turn row. *)
ReleaseRuntime ==
    /\ s.stage = "running" /\ s.phase = "serving"
    /\ s' = [s EXCEPT !.stage = "finalizing"]

PersistTerminal ==
    /\ s.stage = "finalizing" /\ s.phase = "serving"
    /\ s' = [s EXCEPT !.stage = "done"]

SampleIdle ==
    /\ s.phase = "serving"
    /\ \/ s.stage \in {"idle", "done"}
       \/ IgnorePreparingAdmission /\ s.stage = "preparing"
       \/ IgnoreFinalizingTurn /\ s.stage = "finalizing"
    /\ s' = [s EXCEPT !.sampled = s.revision]

CommitIdle ==
    /\ s.phase = "serving" /\ s.sampled # 0
    /\ s.sampled = s.revision \/ IgnoreAdmissionEpoch
    /\ s.stage # "preparing" \/ IgnorePreparingAdmission
    /\ s' = [s EXCEPT !.phase = "stopping"]

Next == (\E origin \in Origins : Prepare(origin)) \/ Refuse \/ Occupy
        \/ ReleaseRuntime \/ PersistTerminal \/ SampleIdle \/ CommitIdle
Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ s.phase \in {"serving", "stopping"} /\ s.stage \in Stages
    /\ s.origin \in Origins \cup {"none"} /\ s.revision \in 1..3 /\ s.sampled \in 0..3
    /\ s.late \in BOOLEAN

PreparedWorkKeepsEngine == (s.phase = "stopping" /\ ~s.late) => s.stage # "preparing"
NewTurnInvalidatesIdleSample == s.phase = "stopping" => s.stage # "running"
TerminalWritesKeepEngine == s.phase = "stopping" => s.stage # "finalizing"
IdleClosesWorkAdmission == ~s.late
NeverPrepareHTTP == ~(s.origin = "http" /\ s.stage = "preparing")
NeverPrepareSchedule == ~(s.origin = "schedule" /\ s.stage = "preparing")
NeverPrepareRestore == ~(s.origin = "restore" /\ s.stage = "preparing")
NeverFinishBeforeExit == ~(s.stage = "done" /\ s.phase = "stopping")
NeverReevaluateAfterRefusal == ~(s.stage = "idle" /\ s.revision > 1 /\ s.phase = "stopping")
==================================================================================
