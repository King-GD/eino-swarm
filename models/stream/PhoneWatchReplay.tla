-------------------------- MODULE PhoneWatchReplay --------------------------
EXTENDS Naturals

(* A watch reply captures status and a durable cursor, while its first live
   event can arrive before the reply. A reconnect may also miss a rewind whose
   marker is older than the latest tail. The tail is authoritative only after
   dropping the old projection when cursor replay cannot fit in one reply. *)
CONSTANTS ReadyOverwritesLive, DiscardPushStatus, ReconnectFromTail, MergeTruncatedReplay,
          ReplayBufferedDeltasLast, AcceptOlderFollowupSnapshot

VARIABLES scenario, step, queued, status, view, fallback
vars == <<scenario, step, queued, status, view, fallback>>

FollowupScenarios == {"new_watch_before_old_ack", "new_ack_before_old_watch"}

Init == /\ scenario \in {"done", "replacement", "rewind", "oversize", "fragment"} \cup FollowupScenarios
        /\ step = 0 /\ queued = FALSE /\ fallback = FALSE
        /\ status = "old"
        /\ view = IF scenario \in {"rewind", "oversize"} THEN {1, 2}
                   ELSE IF scenario \in FollowupScenarios THEN {1} ELSE {}

(* The higher-seq done can carry a new turn's status if it acquired ownership
   before the PC sampled the push envelope. *)
PushBeforeReady == /\ scenario \in {"done", "replacement", "fragment"} /\ step = 0
                   /\ step' = 1 /\ queued' = TRUE
                   /\ UNCHANGED <<scenario, status, view, fallback>>

Ready == /\ scenario \in {"done", "replacement", "fragment"} /\ step < 2
         /\ step' = 2
         /\ status' = IF ~queued \/ ReadyOverwritesLive THEN "old"
                      ELSE IF scenario = "replacement" /\ ~DiscardPushStatus THEN "new" ELSE "idle"
         (* Buffered fragments 2 and 4 straddle rewind 3. Folding stored
            events ahead of all fragments paints deleted fragment 2 again. *)
         /\ view' = IF scenario = "fragment" /\ queued
                    THEN IF ReplayBufferedDeltasLast THEN {2, 4} ELSE {4}
                    ELSE view
         /\ UNCHANGED <<scenario, queued, fallback>>

LiveAfterReady == /\ scenario \in {"done", "replacement"} /\ step = 2 /\ ~queued
                  /\ step' = 3
                  /\ status' = IF scenario = "replacement" THEN "new" ELSE "idle"
                  /\ UNCHANGED <<scenario, queued, view, fallback>>

(* Durable input 2 was replaced while disconnected. Cursor replay returns
   marker 3 with replacement 4 and its final answer 5. The bounded latest
   tail holds only 4 and 5, so merging that tail would keep the deleted input.
   When replay is too large, request and paint a clean tail, then page for 1. *)
Resume == /\ scenario \in {"rewind", "oversize"} /\ step = 0
          /\ step' = 2
          /\ fallback' = (scenario = "oversize" /\ ~MergeTruncatedReplay /\ ~ReconnectFromTail)
          /\ view' = IF ReconnectFromTail \/ (scenario = "oversize" /\ MergeTruncatedReplay)
                     THEN view \cup {4, 5}
                     ELSE IF fallback' THEN {4, 5} ELSE {1, 4, 5}
          /\ UNCHANGED <<scenario, queued, status>>

PageFallback == /\ fallback /\ step = 2
                /\ step' = 3 /\ view' = view \cup {1}
                /\ UNCHANGED <<scenario, queued, status, fallback>>

(* In either transport order, the second message was sampled before follow-up
   1 left the durable queue. The queue's own clock is independent of chat seq. *)
NewFollowupSnapshot == /\ scenario \in FollowupScenarios /\ step = 0
                       /\ step' = 1 /\ view' = {}
                       /\ UNCHANGED <<scenario, queued, status, fallback>>

OldFollowupSnapshot == /\ scenario \in FollowupScenarios /\ step = 1
                       /\ step' = 2
                       /\ view' = IF AcceptOlderFollowupSnapshot THEN {1} ELSE view
                       /\ UNCHANGED <<scenario, queued, status, fallback>>

Next == PushBeforeReady \/ Ready \/ LiveAfterReady \/ Resume \/ PageFallback
        \/ NewFollowupSnapshot \/ OldFollowupSnapshot
Spec == Init /\ [][Next]_vars

TypeOK == /\ step \in 0..3 /\ queued \in BOOLEAN /\ fallback \in BOOLEAN
          /\ status \in {"old", "new", "idle"} /\ view \subseteq 1..5

NewerCompletionWins == scenario = "done" /\ (step = 3 \/ (step = 2 /\ queued)) => status = "idle"
NewerTurnIdentityWins == scenario = "replacement" /\ (step = 3 \/ (step = 2 /\ queued)) => status = "new"
DeletedInputStaysHidden == scenario \in {"rewind", "oversize"} /\ step >= 2 => 2 \notin view
DeletedFragmentStaysHidden == scenario = "fragment" /\ step = 2 /\ queued => view = {4}
CurrentFollowupSnapshotWins == scenario \in FollowupScenarios /\ step >= 1 => view = {}
NeverLiveBeforeReady == ~(scenario = "replacement" /\ step = 2 /\ queued /\ status = "new")
NeverLiveAfterReady == ~(scenario = "done" /\ step = 3 /\ ~queued /\ status = "idle")
NeverResumeAcrossRewind == ~(scenario = "rewind" /\ step = 2 /\ view = {1, 4, 5})
NeverPageAfterFallback == ~(fallback /\ step = 3 /\ view = {1, 4, 5})
NeverBufferAcrossRewind == ~(scenario = "fragment" /\ step = 2 /\ queued /\ view = {4})
=============================================================================
