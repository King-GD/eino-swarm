-------------------------- MODULE RewindProjection --------------------------
EXTENDS Naturals

(* A removed turn owns row 2 before its user row 4. Row 3 belongs to a
   retained worker whose delivery interleaved with the removed turn.
   The durable marker is row 6. A cached history page can overlap the cut. *)
CONSTANTS IgnoreOwnedRows, ForgetOwnedRowsOnPage, CutContiguousPrefix, PaintBufferedRemovedDelta,
          IgnoreTurnRailBounds
VARIABLES stored, shown, markerSeen, oldPagePending, oldPageJoined, delta, rail
vars == <<stored, shown, markerSeen, oldPagePending, oldPageJoined, delta, rail>>

Removed == {2, 4, 5}
Init == /\ stored = 1..5 /\ shown = 2..5
        /\ markerSeen = FALSE /\ oldPagePending = FALSE /\ oldPageJoined = FALSE
        /\ delta = "none"
        (* Turn ordinal 2 starts the cut but is missing from the open rail. *)
        /\ rail = {1, 3}

CapturePage == /\ 6 \notin stored /\ ~oldPagePending /\ ~oldPageJoined
               /\ oldPagePending' = TRUE
               /\ UNCHANGED <<stored, shown, markerSeen, oldPageJoined, delta, rail>>

BufferDelta == /\ 6 \notin stored /\ delta = "none"
               /\ delta' = "queued"
               /\ UNCHANGED <<stored, shown, markerSeen, oldPagePending, oldPageJoined, rail>>

CommitCut == /\ 6 \notin stored
             /\ stored' = (stored \ Removed) \cup {6}
             /\ UNCHANGED <<shown, markerSeen, oldPagePending, oldPageJoined, delta, rail>>

DeliverCut == /\ 6 \in stored /\ ~markerSeen
              /\ markerSeen' = TRUE
              /\ shown' = shown \ (IF IgnoreOwnedRows THEN {4, 5}
                                   ELSE IF CutContiguousPrefix THEN 2..5 ELSE Removed)
              /\ rail' = IF IgnoreTurnRailBounds THEN rail ELSE rail \ (2..3)
              /\ UNCHANGED <<stored, oldPagePending, oldPageJoined, delta>>

(* Replay reached the marker before the subscriber drained the old delta. *)
DrainDelta == /\ markerSeen /\ delta = "queued"
              /\ delta' = IF PaintBufferedRemovedDelta THEN "painted" ELSE "dropped"
              /\ UNCHANGED <<stored, shown, markerSeen, oldPagePending, oldPageJoined, rail>>

JoinPage == /\ oldPagePending
            /\ oldPagePending' = FALSE /\ oldPageJoined' = TRUE
            /\ shown' = shown \cup (IF markerSeen /\ ~ForgetOwnedRowsOnPage THEN {1, 3} ELSE {1, 2, 3})
            /\ rail' = rail \cup (IF markerSeen /\ ~IgnoreTurnRailBounds THEN {1} ELSE {1, 3})
            /\ UNCHANGED <<stored, markerSeen, delta>>

Replace == /\ markerSeen /\ 7 \notin stored
           /\ stored' = stored \cup {7} /\ shown' = shown \cup {7}
           /\ rail' = rail \cup {4}
           /\ UNCHANGED <<markerSeen, oldPagePending, oldPageJoined, delta>>

Next == CapturePage \/ BufferDelta \/ CommitCut \/ DeliverCut \/ DrainDelta \/ JoinPage \/ Replace
Spec == Init /\ [][Next]_vars

TypeOK == /\ stored \subseteq 1..7 /\ shown \subseteq 1..7
          /\ <<markerSeen, oldPagePending, oldPageJoined>> \in [1..3 -> BOOLEAN]
          /\ delta \in {"none", "queued", "painted", "dropped"}
          /\ rail \subseteq 1..4
OwnedRowsStayHidden == markerSeen => shown \cap Removed = {}
RetainedInterleavingStaysVisible == 3 \in shown
RemovedDeltaStaysHidden == markerSeen => delta # "painted"
TurnRailOmitsRemovedTurns == markerSeen => 3 \notin rail
NeverPageAfterCut == ~(markerSeen /\ oldPageJoined /\ 1 \in shown /\ 7 \in shown)
NeverCutWithPendingPage == ~(markerSeen /\ oldPagePending)
NeverDrainBufferedDelta == ~(markerSeen /\ delta = "dropped" /\ 7 \in shown)
NeverSparseRailAfterCut == ~(markerSeen /\ oldPageJoined /\ rail = {1, 4})
=============================================================================
