--------------------------- MODULE ComposerDraft ---------------------------
EXTENDS Naturals
CONSTANTS KeepMarker, BlindRetry, EarlyClear, ReplaySend, LateReceipt, KeepClearing, DropRefusedScope, IgnoreStoredScope, ResetOnEdit
VARIABLES state
vars == <<state>>

(* One saved input, one marker PUT, one competing revision or lost PUT ACK.
   A retry is a storage action, never permission to dispatch. *)
Init == state = [phase |-> "put", local |-> "sending", stored |-> "editing",
                 revision |-> 1, expected |-> 1, deliveries |-> 0, ack |-> FALSE,
                 changed |-> "none", receipt |-> 0, restricted |-> FALSE]
Edit == /\ state.phase \in {"put", "ready", "pending", "clearing"} /\ state.changed = "none"
        /\ state' = [state EXCEPT !.changed = state.phase]
Marker ==
    /\ state.phase = "put"
    /\ \/ state' = [state EXCEPT !.phase = "ready", !.stored = "sending",
                               !.revision = 2, !.expected = 2, !.restricted = TRUE]
       \/ \E outcome \in {"editing", "sending", "other"} :
            state' = [state EXCEPT !.phase = "failed", !.stored = outcome,
                      !.revision = IF outcome = "editing" THEN 1 ELSE 2,
                      !.local = IF KeepMarker THEN "sending" ELSE "editing"]
Retry ==
    /\ state.phase = "failed"
    /\ state' = IF state.expected # state.revision /\ ~BlindRetry
                THEN [state EXCEPT !.phase = "conflict"]
                ELSE [state EXCEPT !.phase = "retried", !.stored = state.local,
                                   !.revision = @ + 1, !.expected = state.revision + 1]
Send == /\ state.phase = "ready"
        /\ state' = [state EXCEPT !.phase = "pending", !.deliveries = 1,
                     !.receipt = IF LateReceipt /\ state.changed = "put" THEN 1 ELSE 0,
                     !.stored = IF EarlyClear THEN "empty" ELSE @]
Accept == /\ state.phase = "pending"
          /\ state' = [state EXCEPT !.phase = IF state.changed = "none" \/ state.receipt = 1 THEN "clearing" ELSE "resave",
                       !.ack = TRUE]
Clear == /\ state.phase = "clearing"
         /\ state' = [state EXCEPT !.phase = IF state.changed = "clearing" THEN "resave" ELSE "done",
                      !.stored = "empty", !.local = IF KeepClearing /\ state.changed = "clearing" THEN @ ELSE "editing",
                      !.revision = @ + 1, !.expected = @ + 1]
Resave == /\ state.phase = "resave"
          /\ state' = [state EXCEPT !.phase = "done", !.stored = IF state.changed = "clearing" THEN state.local ELSE "editing",
                       !.local = IF state.changed = "clearing" THEN @ ELSE "editing", !.revision = @ + 1, !.expected = @ + 1]
Reload == /\ state.phase # "restored" /\ state.stored = "sending" /\ ~state.ack
          /\ state' = [state EXCEPT !.phase = "restored", !.local = "uncertain",
                       !.deliveries = IF ReplaySend THEN @ + 1 ELSE @]
(* Planning ends between submit and admission. This branch has a
   definitive refusal, not an ambiguous delivery or storage failure.
   A new submission after reopening is a separate user action. *)
Refuse == /\ state.phase = "pending" /\ state.changed = "none"
          /\ state' = [state EXCEPT !.phase = "refused", !.stored = "editing", !.local = "editing",
                       !.restricted = @ /\ ~DropRefusedScope, !.revision = @ + 1, !.expected = @ + 1]
EditRefused == /\ state.phase = "refused"
               /\ state' = [state EXCEPT !.phase = "edited", !.restricted = @ /\ ~ResetOnEdit,
                            !.revision = @ + 1, !.expected = @ + 1]
Reopen == /\ state.phase \in {"refused", "edited"}
          /\ state' = [state EXCEPT !.phase = "reopened", !.restricted = @ /\ ~IgnoreStoredScope]
Resubmit ==
    /\ state.phase \in {"refused", "reopened"}
    /\ \E planning \in BOOLEAN :
        state' = [state EXCEPT !.phase = IF planning THEN "planned" ELSE IF state.restricted THEN "blocked" ELSE "executing"]
Spec == Init /\ [][Marker \/ Retry \/ Send \/ Accept \/ Reload \/ Edit \/ Clear \/ Resave
                    \/ Refuse \/ EditRefused \/ Reopen \/ Resubmit]_vars
TypeOK == /\ state.phase \in {"put", "ready", "failed", "conflict", "retried", "pending", "done", "restored", "clearing", "resave",
                            "refused", "edited", "reopened", "planned", "blocked", "executing"}
          /\ state.changed \in {"none", "put", "ready", "pending", "clearing"} /\ state.receipt \in 0..1
          /\ state.local \in {"editing", "sending", "uncertain"}
          /\ state.stored \in {"editing", "sending", "other", "empty"}
          /\ state.revision \in 1..4 /\ state.expected \in 1..4
          /\ state.deliveries \in 0..2 /\ state.ack \in BOOLEAN /\ state.restricted \in BOOLEAN
RetryEditable == state.phase = "retried" => state.local = "editing" /\ state.stored = "editing" /\ state.deliveries = 0
RetryFenced == state.phase = "retried" => state.revision = 2
ClearAfterAck == state.stored = "empty" => state.ack
NoDuplicate == state.deliveries <= 1
NoWiderRetry == state.phase # "executing"
NeverResavedScope == ~(state.phase = "reopened" /\ state.revision = 4 /\ state.restricted)
NeverProtectedRetry == state.phase # "blocked"
NeverReturnToPlan == state.phase # "planned"
NeverRetry == state.phase # "retried"
NeverLostAck == ~(state.phase = "conflict" /\ state.stored = "sending")
NeverRecovered == ~(state.phase = "restored" /\ state.deliveries = 1)
PreserveEdit == state.phase = "done" /\ state.changed # "none" => state.stored # "empty"
UnlockEdit == state.phase = "done" => state.local = "editing"
NeverCleared == ~(state.phase = "done" /\ state.stored = "empty")
NeverEditedPut == ~(state.phase = "done" /\ state.changed = "put")
NeverEditedClear == ~(state.phase = "done" /\ state.changed = "clearing")
=============================================================================
