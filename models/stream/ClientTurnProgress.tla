------------------------ MODULE ClientTurnProgress ---------------------------
EXTENDS Naturals

(* A Retry receipt confirms admission of the old failed turn. The stream
   can continue or settle that turn, reach a fresh pause, or later replace
   it through a rewind while the HTTP response is still in flight.
   A paired phone separately folds unseen historical events from Watch,
   without giving those rows authority over the current turn controls. *)
CONSTANTS AckClearsFreshPause, AckRevivesRewoundTurn, AckRevivesTerminal,
          HistoricalWatchOverwritesCurrent, WorkerOvertakesManagerTerminal,
          HistoricalSameTurnOverwritesRetry

VARIABLES client, phase, visible, ackAt, sawOlder, workerSeen
vars == <<client, phase, visible, ackAt, sawOlder, workerSeen>>
watchObservations == <<sawOlder, workerSeen>>

Init == /\ client \in {"desktop", "phone"}
        /\ phase = "failed"
        /\ visible = "failed"
        /\ ackAt = "pending"
        /\ sawOlder = FALSE
        /\ workerSeen = FALSE

ContinueRetry == /\ client = "desktop" /\ phase = "failed"
                 /\ phase' = "running" /\ visible' = "running"
                 /\ UNCHANGED <<client, ackAt, watchObservations>>

PauseRetry == /\ client = "desktop" /\ phase = "running"
              /\ phase' = "paused" /\ visible' = "paused"
              /\ UNCHANGED <<client, ackAt, watchObservations>>

CompleteRetry == /\ client = "desktop" /\ phase \in {"running", "paused"}
                 /\ phase' = "done" /\ visible' = "done"
                 /\ UNCHANGED <<client, ackAt, watchObservations>>

RewriteThenStart == /\ client = "desktop" /\ phase = "done"
                    /\ phase' = "replacement" /\ visible' = "replacement"
                    /\ UNCHANGED <<client, ackAt, watchObservations>>

ReceiveRetry == /\ client = "desktop" /\ ackAt = "pending"
                /\ ackAt' = phase
                /\ visible' = IF phase = "failed" \/
                                 (phase = "paused" /\ AckClearsFreshPause) \/
                                 (phase = "replacement" /\ AckRevivesRewoundTurn) \/
                                 (phase = "done" /\ AckRevivesTerminal)
                              THEN "running" ELSE visible
                /\ UNCHANGED <<client, phase, watchObservations>>

WatchCurrent == /\ client = "phone" /\ phase = "failed"
                /\ phase' = "replacement" /\ visible' = "replacement"
                /\ UNCHANGED <<client, ackAt, watchObservations>>

WatchHistorical == /\ client = "phone" /\ phase = "replacement" /\ ~sawOlder
                   /\ sawOlder' = TRUE
                   /\ visible' = IF HistoricalWatchOverwritesCurrent THEN "done" ELSE visible
                   /\ UNCHANGED <<client, phase, ackAt, workerSeen>>

(* Retrying keeps the turn ID but publishes a newer control event. A worker
   has its own progress: observing its higher sequence cannot consume the
   same manager's still-undelivered terminal. *)
WatchRetry == /\ client = "phone" /\ phase = "failed"
              /\ phase' = "running" /\ visible' = "running"
              /\ UNCHANGED <<client, ackAt, watchObservations>>

WatchOlderAttempt == /\ client = "phone" /\ phase = "running" /\ ~sawOlder
                     /\ sawOlder' = TRUE
                     /\ visible' = IF HistoricalSameTurnOverwritesRetry THEN "done" ELSE visible
                     /\ UNCHANGED <<client, phase, ackAt, workerSeen>>

WatchWorker == /\ client = "phone" /\ phase = "running" /\ ~workerSeen
               /\ workerSeen' = TRUE
               /\ UNCHANGED <<client, phase, visible, ackAt, sawOlder>>

WatchManagerTerminal == /\ client = "phone" /\ phase = "running" /\ workerSeen
                        /\ phase' = "done"
                        /\ visible' = IF WorkerOvertakesManagerTerminal THEN visible ELSE "done"
                        /\ UNCHANGED <<client, ackAt, watchObservations>>

Next == ContinueRetry \/ PauseRetry \/ CompleteRetry \/ RewriteThenStart \/
        ReceiveRetry \/ WatchCurrent \/ WatchHistorical \/ WatchRetry \/
        WatchOlderAttempt \/ WatchWorker \/ WatchManagerTerminal
Spec == Init /\ [][Next]_vars

Stages == {"failed", "running", "paused", "done", "replacement"}
TypeOK == /\ client \in {"desktop", "phone"}
          /\ visible \in Stages /\ phase \in Stages
          /\ ackAt \in Stages \cup {"pending"} /\ sawOlder \in BOOLEAN /\ workerSeen \in BOOLEAN
NewPauseRemainsActionable == client = "desktop" /\ phase = "paused" => visible = "paused"
RetryDoesNotReviveRewoundTurn == client = "desktop" /\ phase = "replacement" => visible = "replacement"
RetryReceiptDoesNotUndoTerminal == client = "desktop" /\ phase = "done" => visible = "done"
HistoricalWatchPreservesCurrent == client = "phone" /\ phase = "replacement" /\ sawOlder => visible = "replacement"
OlderAttemptKeepsRetryRunning == client = "phone" /\ phase = "running" /\ sawOlder => visible = "running"
WorkerDoesNotOutrankManagerTerminal == client = "phone" /\ phase = "done" /\ workerSeen => visible = "done"

NeverAcknowledgeBeforeResume == ~(ackAt = "failed" /\ phase = "failed" /\ visible = "running")
NeverAcknowledgeDuringPause == ~(ackAt = "paused" /\ phase = "paused" /\ visible = "paused")
NeverAcknowledgeAfterReplacement == ~(ackAt = "replacement" /\ visible = "replacement")
NeverAcknowledgeAfterTerminal == ~(ackAt = "done" /\ phase = "done" /\ visible = "done")
NeverFoldOlderWhileCurrent == ~(phase = "replacement" /\ sawOlder /\ visible = "replacement")
NeverFoldOlderAttempt == ~(phase = "running" /\ sawOlder /\ visible = "running")
NeverReachTerminalAfterWorker == ~(phase = "done" /\ workerSeen /\ visible = "done")
=============================================================================
