--------------------------- MODULE RewriteAdmission -------------------------
(* Edit-and-resend has a fallible preparation step and a durable commit.
   Once committed, the replacement input belongs to restart recovery. *)
EXTENDS Naturals

CONSTANTS CutBeforePreparation, CommitWithoutReplacement, DispatchEditCommand, PublishAfterHistoryRead,
          ReplaceDespiteModeChange
VARIABLES phase, original, marker, submission, commandEffect, restarted, editing, visible,
          planning, preparedMode
editVars == <<phase, original, marker, submission, commandEffect, restarted, editing, visible>>
vars == <<editVars, planning, preparedMode>>

Init == /\ phase = "editing" /\ original = TRUE /\ marker = FALSE /\ submission = FALSE
        /\ commandEffect = FALSE /\ restarted = FALSE /\ editing = 1
        /\ visible = FALSE
        /\ planning \in BOOLEAN /\ preparedMode = planning

Prepare == /\ phase = "editing" /\ phase' = "prepared"
           /\ UNCHANGED planning /\ preparedMode' = planning
           /\ UNCHANGED <<original, marker, submission, commandEffect, restarted, editing, visible>>

(* Another client can enter or leave planning while the provider and
   replacement message are being prepared. Only the commit point binds. *)
ChangeMode == /\ phase = "prepared"
              /\ planning' = ~planning /\ UNCHANGED <<editVars, preparedMode>>

RejectPreparation ==
    /\ phase = "editing" /\ phase' = "rejected"
    /\ original' = ~CutBeforePreparation /\ marker' = CutBeforePreparation
    /\ UNCHANGED <<submission, commandEffect, restarted, editing, visible>>

RejectCommand ==
    /\ phase = "editing" /\ phase' = "rejected"
    /\ commandEffect' = DispatchEditCommand
    /\ UNCHANGED <<original, marker, submission, restarted, editing, visible>>

Commit == /\ phase = "prepared" /\ phase' = "accepted"
          /\ ReplaceDespiteModeChange \/ planning = preparedMode
          /\ original' = FALSE /\ marker' = TRUE /\ submission' = TRUE
          /\ visible' = ~PublishAfterHistoryRead
          /\ UNCHANGED <<commandEffect, restarted, editing>>

FailHistoryRead ==
    /\ phase = "accepted" /\ phase' = "failed"
    /\ UNCHANGED <<original, marker, submission, commandEffect, restarted, editing, visible>>

RejectWrite ==
    /\ phase = "prepared" /\ phase' = "rejected"
    /\ marker' = (CommitWithoutReplacement /\ planning = preparedMode)
    /\ original' = ~marker'
    /\ UNCHANGED <<submission, commandEffect, restarted, editing, visible>>

Retry == /\ phase = "rejected" /\ original /\ editing = 1
         /\ phase' = "editing" /\ editing' = 2
         /\ UNCHANGED <<original, marker, submission, commandEffect, restarted, visible>>

Restart == /\ phase \in {"accepted", "rejected"} /\ ~restarted
           /\ restarted' = TRUE
           /\ UNCHANGED <<phase, original, marker, submission, commandEffect, editing, visible>>

Next == Prepare \/ ChangeMode
     \/ ((RejectPreparation \/ RejectCommand \/ Commit \/ FailHistoryRead \/ RejectWrite \/ Retry \/ Restart)
         /\ UNCHANGED <<planning, preparedMode>>)
Spec == Init /\ [][Next]_vars

TypeOK == /\ phase \in {"editing", "prepared", "rejected", "accepted", "failed"}
          /\ <<original, marker, submission, commandEffect, restarted, visible>> \in [1..6 -> BOOLEAN]
          /\ editing \in 1..2
          /\ planning \in BOOLEAN /\ preparedMode \in BOOLEAN
ReplacementMatchesMode == submission => planning = preparedMode
NeverRejectChangedMode == ~(phase = "rejected" /\ original /\ ~marker /\ planning # preparedMode)
CutHasReplacement == ~original => marker /\ submission
EditDoesNotDispatchCommand == ~commandEffect
AcceptedFailureShowsInput == phase = "failed" => visible
NeverRetryAndCommit == ~(editing = 2 /\ phase = "accepted")
NeverRestartWithReplacement == ~(restarted /\ submission)
NeverRestartAfterRefusal == ~(restarted /\ phase = "rejected" /\ original)
NeverFailWithVisibleInput == ~(phase = "failed" /\ visible)
=============================================================================
