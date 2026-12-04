--------------------------- MODULE RewriteAdmission -------------------------
(* Edit-and-resend has a fallible preparation step and a durable commit.
   Once committed, the replacement input belongs to restart recovery. *)
EXTENDS Naturals

CONSTANTS CutBeforePreparation, CommitWithoutReplacement, DispatchEditCommand, PublishAfterHistoryRead
VARIABLES phase, original, marker, submission, commandEffect, restarted, editing, visible
vars == <<phase, original, marker, submission, commandEffect, restarted, editing, visible>>

Init == /\ phase = "editing" /\ original = TRUE /\ marker = FALSE /\ submission = FALSE
        /\ commandEffect = FALSE /\ restarted = FALSE /\ editing = 1
        /\ visible = FALSE

Prepare == /\ phase = "editing" /\ phase' = "prepared"
           /\ UNCHANGED <<original, marker, submission, commandEffect, restarted, editing, visible>>

RejectPreparation ==
    /\ phase = "editing" /\ phase' = "rejected"
    /\ original' = ~CutBeforePreparation /\ marker' = CutBeforePreparation
    /\ UNCHANGED <<submission, commandEffect, restarted, editing, visible>>

RejectCommand ==
    /\ phase = "editing" /\ phase' = "rejected"
    /\ commandEffect' = DispatchEditCommand
    /\ UNCHANGED <<original, marker, submission, restarted, editing, visible>>

Commit == /\ phase = "prepared" /\ phase' = "accepted"
          /\ original' = FALSE /\ marker' = TRUE /\ submission' = TRUE
          /\ visible' = ~PublishAfterHistoryRead
          /\ UNCHANGED <<commandEffect, restarted, editing>>

FailHistoryRead ==
    /\ phase = "accepted" /\ phase' = "failed"
    /\ UNCHANGED <<original, marker, submission, commandEffect, restarted, editing, visible>>

RejectWrite ==
    /\ phase = "prepared" /\ phase' = "rejected"
    /\ original' = ~CommitWithoutReplacement /\ marker' = CommitWithoutReplacement
    /\ UNCHANGED <<submission, commandEffect, restarted, editing, visible>>

Retry == /\ phase = "rejected" /\ original /\ editing = 1
         /\ phase' = "editing" /\ editing' = 2
         /\ UNCHANGED <<original, marker, submission, commandEffect, restarted, visible>>

Restart == /\ phase \in {"accepted", "rejected"} /\ ~restarted
           /\ restarted' = TRUE
           /\ UNCHANGED <<phase, original, marker, submission, commandEffect, editing, visible>>

Next == Prepare \/ RejectPreparation \/ RejectCommand \/ Commit \/ FailHistoryRead \/ RejectWrite \/ Retry \/ Restart
Spec == Init /\ [][Next]_vars

TypeOK == /\ phase \in {"editing", "prepared", "rejected", "accepted", "failed"}
          /\ <<original, marker, submission, commandEffect, restarted, visible>> \in [1..6 -> BOOLEAN]
          /\ editing \in 1..2
CutHasReplacement == ~original => marker /\ submission
EditDoesNotDispatchCommand == ~commandEffect
AcceptedFailureShowsInput == phase = "failed" => visible
NeverRetryAndCommit == ~(editing = 2 /\ phase = "accepted")
NeverRestartWithReplacement == ~(restarted /\ submission)
NeverRestartAfterRefusal == ~(restarted /\ phase = "rejected" /\ original)
NeverFailWithVisibleInput == ~(phase = "failed" /\ visible)
=============================================================================
