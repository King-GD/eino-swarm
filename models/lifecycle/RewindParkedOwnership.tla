---------------------- MODULE RewindParkedOwnership -------------------------
EXTENDS Naturals

(* Refinement of EngineLifecycle's parked successor. An edit can cut the
   parked Registry's owner, or cut a later failed turn while retaining it. *)
CONSTANTS DetachBeforeCommit, KeepRemovedRegistry, DetachRetainedRegistry, MoveDuringEdit
VARIABLES phase, ownerRemoved, parked, project, editProject, claimProject, inherited
vars == <<phase, ownerRemoved, parked, project, editProject, claimProject, inherited>>

Init == /\ phase = "idle" /\ ownerRemoved \in BOOLEAN
        /\ parked = TRUE /\ project = 0 /\ editProject = 0 /\ claimProject = 0
        /\ inherited = FALSE

Prepare == /\ phase = "idle"
           /\ phase' = "prepared" /\ editProject' = project
           /\ parked' = ~(ownerRemoved /\ DetachBeforeCommit)
           /\ UNCHANGED <<ownerRemoved, project, claimProject, inherited>>

Move == /\ project = 0 /\ (phase \in {"idle", "failed", "claimed"} \/ MoveDuringEdit)
        /\ project' = 1
        /\ UNCHANGED <<phase, ownerRemoved, parked, editProject, claimProject, inherited>>

Commit == /\ phase = "prepared"
          /\ phase' = "committed"
          /\ parked' = (parked /\ (IF ownerRemoved THEN KeepRemovedRegistry ELSE ~DetachRetainedRegistry))
          /\ UNCHANGED <<ownerRemoved, project, editProject, claimProject, inherited>>

Fail == /\ phase = "prepared"
        /\ phase' = "failed"
        /\ UNCHANGED <<ownerRemoved, parked, project, editProject, claimProject, inherited>>

Claim == /\ phase = "committed"
         /\ phase' = "claimed" /\ claimProject' = project
         /\ inherited' = parked /\ parked' = FALSE
         /\ UNCHANGED <<ownerRemoved, project, editProject>>

Next == Prepare \/ Move \/ Commit \/ Fail \/ Claim
Spec == Init /\ [][Next]_vars

TypeOK == /\ phase \in {"idle", "prepared", "committed", "failed", "claimed"}
          /\ <<ownerRemoved, parked, inherited>> \in [1..3 -> BOOLEAN]
          /\ <<project, editProject, claimProject>> \in [1..3 -> 0..1]
FailedCutKeepsOwner == phase \in {"prepared", "failed"} => parked
DeletedOwnerCannotRun == (phase = "committed" /\ ownerRemoved => ~parked)
                         /\ (phase = "claimed" /\ ownerRemoved => ~inherited)
SurvivingOwnerCanContinue == (phase = "committed" /\ ~ownerRemoved => parked)
                             /\ (phase = "claimed" /\ ~ownerRemoved => inherited)
ProjectStableThroughClaim == phase = "claimed" => editProject = claimProject
NeverClaimAfterDetach == ~(phase = "claimed" /\ ownerRemoved /\ ~inherited)
NeverFailedCut == ~(phase = "failed" /\ ownerRemoved /\ parked)
NeverRetainedOwnerClaim == ~(phase = "claimed" /\ ~ownerRemoved /\ inherited)
NeverMoveAfterClaim == ~(phase = "claimed" /\ editProject = 0 /\ claimProject = 0 /\ project = 1)
=============================================================================
