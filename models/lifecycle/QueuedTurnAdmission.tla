------------------------ MODULE QueuedTurnAdmission --------------------------
EXTENDS Naturals

(* An automatic or manual send has selected the exact waiting revision and
   prepared its inputs. The old path deleted the row, created a running turn,
   then wrote the model input in three independent commits. *)
CONSTANTS SplitQueueCommit, IgnoreSuccessor, EagerOrdinaryWrite, EagerHistoryReportWrite

VARIABLES waiting, turn, attempt, reloaded, successor, ordinary, ordinaryOwner, saved,
          historyReport, reportReceipt
queued == <<waiting, turn, attempt, reloaded, successor>>
direct == <<ordinary, ordinaryOwner, saved, historyReport, reportReceipt>>
vars == <<queued, direct>>

Init == /\ waiting = TRUE /\ turn = "absent"
        /\ attempt = "notStarted" /\ reloaded = FALSE /\ successor = "none"
        /\ ordinary = "new" /\ ordinaryOwner = "none" /\ saved = FALSE
        /\ historyReport \in BOOLEAN /\ reportReceipt = FALSE

Prepare == /\ attempt = "notStarted" /\ attempt' = "prepared"
           /\ UNCHANGED <<waiting, turn, reloaded, successor>>

AtomicCommit == /\ ~SplitQueueCommit /\ attempt = "prepared"
                /\ (successor = "none" \/ (IgnoreSuccessor /\ successor = "stopped"))
                /\ waiting' = FALSE /\ turn' = "withInput"
                /\ attempt' = "complete" /\ UNCHANGED <<reloaded, successor>>

OldRemove == /\ SplitQueueCommit /\ attempt = "prepared"
             /\ waiting' = FALSE /\ attempt' = "removed"
             /\ UNCHANGED <<turn, reloaded, successor>>

OldCreate == /\ SplitQueueCommit /\ attempt = "removed"
             /\ turn' = "empty" /\ attempt' = "created"
             /\ UNCHANGED <<waiting, reloaded, successor>>

OldWriteInput == /\ SplitQueueCommit /\ attempt = "created"
                 /\ turn' = "withInput" /\ attempt' = "complete"
                 /\ UNCHANGED <<waiting, reloaded, successor>>

WriteFails == /\ attempt = IF SplitQueueCommit THEN "created" ELSE "prepared"
              /\ waiting' = TRUE /\ attempt' = "failed"
              /\ UNCHANGED <<turn, reloaded, successor>>

StartSuccessor == /\ attempt = "prepared" /\ successor = "none"
                  /\ successor' = "running" /\ UNCHANGED <<waiting, turn, attempt, reloaded>>

StopSuccessor == /\ successor = "running" /\ successor' = "stopped"
                 /\ UNCHANGED <<waiting, turn, attempt, reloaded>>

ProcessReplaced == /\ ~reloaded /\ attempt # "notStarted" /\ reloaded' = TRUE
                   /\ UNCHANGED <<waiting, turn, attempt, successor>>

QueuedNext == /\ ~reloaded
              /\ (Prepare \/ AtomicCommit \/ OldRemove \/ OldCreate \/ OldWriteInput
                   \/ WriteFails \/ StartSuccessor \/ StopSuccessor \/ ProcessReplaced)
              /\ UNCHANGED direct

(* Two explicit sends can observe an idle runtime before either owns it.
   A busy response must leave the rejected draft outside model history. *)
PrepareOrdinary == /\ ordinary = "new" /\ ordinaryOwner = "none"
                   /\ ordinary' = "prepared"
                   /\ UNCHANGED <<ordinaryOwner, saved, historyReport, reportReceipt>>

OtherOrdinaryCommits == /\ ordinaryOwner = "none" /\ ordinaryOwner' = "other"
                        /\ UNCHANGED <<ordinary, saved, historyReport, reportReceipt>>

CommitOrdinary == /\ ordinary = "prepared" /\ ordinaryOwner = "none"
                  /\ ordinary' = "accepted" /\ ordinaryOwner' = "draft" /\ saved' = TRUE
                  /\ reportReceipt' = historyReport /\ UNCHANGED historyReport

RefuseOrdinary == /\ ordinary = "prepared" /\ ordinaryOwner = "other"
                  /\ ordinary' = "busy"
                  /\ saved' = IF historyReport THEN EagerHistoryReportWrite ELSE EagerOrdinaryWrite
                  /\ reportReceipt' = (historyReport /\ EagerHistoryReportWrite)
                  /\ UNCHANGED <<ordinaryOwner, historyReport>>

RefuseReportReceipt == /\ historyReport /\ ordinary = "prepared" /\ ordinaryOwner = "none"
                       /\ ordinary' = "receiptRefused" /\ saved' = EagerHistoryReportWrite
                       /\ UNCHANGED <<ordinaryOwner, historyReport, reportReceipt>>

DirectNext == /\ (PrepareOrdinary \/ OtherOrdinaryCommits \/ CommitOrdinary \/
                   RefuseOrdinary \/ RefuseReportReceipt)
              /\ UNCHANGED queued

Next == QueuedNext \/ DirectNext
Spec == Init /\ [][Next]_vars

TypeOK == /\ waiting \in BOOLEAN /\ turn \in {"absent", "empty", "withInput"}
          /\ attempt \in {"notStarted", "prepared", "removed", "created", "complete", "failed"}
          /\ reloaded \in BOOLEAN /\ successor \in {"none", "running", "stopped"}
          /\ ordinary \in {"new", "prepared", "busy", "accepted", "receiptRefused"}
          /\ ordinaryOwner \in {"none", "other", "draft"} /\ saved \in BOOLEAN
          /\ historyReport \in BOOLEAN /\ reportReceipt \in BOOLEAN
ReplacementRetainsInput == reloaded => waiting \/ turn = "withInput"
FailedStartLeavesNoTurn == attempt = "failed" => waiting /\ turn = "absent"
StopKeepsQueue == successor = "stopped" => waiting
BusyDraftStaysOutOfHistory == ordinary = "busy" /\ ~historyReport => ~saved
BusyReportStaysOutOfHistory == ordinary = "busy" /\ historyReport => ~saved /\ ~reportReceipt
RefusedReportLeavesNoTurn == ordinary = "receiptRefused" => ~saved
NeverRecoverQueued == ~(reloaded /\ waiting /\ turn = "absent")
NeverRecoverAdmitted == ~(reloaded /\ ~waiting /\ turn = "withInput")
NeverRejectInputWrite == attempt # "failed"
NeverStopSuccessorWithWaitingQueue == ~(successor = "stopped" /\ waiting)
NeverRefuseBusyDraft == ~(ordinary = "busy" /\ ~historyReport)
NeverCommitOrdinaryDraft == ~(ordinary = "accepted" /\ saved /\ ~historyReport)
NeverRefuseBusyReport == ~(ordinary = "busy" /\ historyReport)
NeverRefuseReportReceipt == ordinary # "receiptRefused"
NeverCommitHistoryReport == ~(ordinary = "accepted" /\ saved /\ reportReceipt)
=============================================================================
