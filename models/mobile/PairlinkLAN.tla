--------------------------- MODULE PairlinkLAN ---------------------------
EXTENDS Naturals

(* One authenticated pairing and an outstanding write. Tick abstracts the
   control lease. The relay is ordered, whereas a LAN attachment or frame may
   arrive after the phone has already requested fallback. *)
CONSTANTS AcceptLateAttach, AcceptRelayOnLAN, IgnoreExpiredAuthority, ReplayUnknownWrite
VARIABLE state

Lease == 3
Paths == {"pending", "direct", "relay", "switching", "offline"}
Writes == {"idle", "pending", "unknown", "confirmed"}

Init ==
    state = [host |-> "pending", phone |-> "pending", lease |-> Lease,
             offer |-> TRUE, attach |-> FALSE, writes |-> "idle",
             executions |-> 0, wrongPath |-> FALSE, expiredDispatch |-> FALSE]

OpenSocket ==
    /\ state.phone = "pending" /\ state.offer /\ ~state.attach
    /\ state' = [state EXCEPT !.attach = TRUE]

AcceptSocket ==
    /\ state.attach
    /\ state.lease > 0
    /\ ((state.host = "pending" /\ state.offer)
        \/ (AcceptLateAttach /\ state.host = "relay"))
    /\ state' = [state EXCEPT !.host = "direct", !.offer = FALSE, !.attach = FALSE]

LANReady ==
    /\ state.phone = "pending" /\ state.host = "direct" /\ state.lease > 0
    /\ state' = [state EXCEPT !.phone = "direct"]

LANFailed ==
    /\ state.phone \in {"pending", "direct"}
    /\ state' = [state EXCEPT !.phone = "switching",
        !.writes = IF state.writes = "pending" THEN "unknown" ELSE @]

FallbackReady ==
    /\ state.phone = "switching" /\ state.lease > 0
    /\ state' = [state EXCEPT !.host = "relay", !.phone = "relay", !.offer = FALSE]

Authorize ==
    /\ state.lease > 0
    /\ state' = [state EXCEPT !.lease = Lease]

Tick ==
    /\ state.lease > 0
    /\ state' = [state EXCEPT !.lease = @ - 1]

Disconnect ==
    /\ state.lease = 0
    /\ state' = [state EXCEPT !.host = "offline", !.phone = "offline",
        !.offer = FALSE, !.attach = FALSE,
        !.writes = IF state.writes = "pending" THEN "unknown" ELSE @]

Dispatch(path) ==
    /\ path \in {"direct", "relay"}
    /\ (state.host = path \/ (AcceptRelayOnLAN /\ state.host = "direct" /\ path = "relay"))
    /\ (state.lease > 0 \/ IgnoreExpiredAuthority)
    /\ state' = [state EXCEPT !.wrongPath = @ \/ path # state.host,
                              !.expiredDispatch = @ \/ state.lease = 0]

SendWrite ==
    /\ state.phone \in {"direct", "relay"} /\ state.host = state.phone
    /\ state.lease > 0
    /\ (state.writes = "idle" \/ (ReplayUnknownWrite /\ state.writes = "unknown"))
    /\ state' = [state EXCEPT !.writes = "pending", !.executions = @ + 1]

ReadReceipt ==
    /\ state.writes = "pending"
    /\ state' = [state EXCEPT !.writes = "confirmed"]

RetryOffer ==
    /\ state.phone = "relay" /\ state.host = "relay" /\ state.lease > 0
    /\ ~state.offer
    /\ state' = [state EXCEPT !.offer = TRUE, !.attach = FALSE]

RetryAttach ==
    /\ state.phone = "relay" /\ state.host = "relay" /\ state.offer
    /\ state.lease > 0 /\ state.writes # "pending"
    /\ state' = [state EXCEPT !.phone = "pending", !.attach = TRUE]

AcceptRetry ==
    /\ state.phone = "pending" /\ state.host = "relay" /\ state.offer
    /\ state.attach /\ state.lease > 0
    /\ state' = [state EXCEPT !.host = "direct", !.offer = FALSE, !.attach = FALSE]

Next == OpenSocket \/ AcceptSocket \/ LANReady \/ LANFailed \/ FallbackReady
        \/ RetryOffer \/ RetryAttach \/ AcceptRetry
        \/ Authorize \/ Tick \/ Disconnect \/ SendWrite \/ ReadReceipt
        \/ \E p \in {"direct", "relay"} : Dispatch(p)

Spec == Init /\ [][Next]_state

TypeOK ==
    /\ state.host \in Paths /\ state.phone \in Paths
    /\ state.lease \in 0..Lease /\ state.writes \in Writes
    /\ state.executions \in Nat

FallbackFencesLateLAN == state.phone = "relay" => state.host = "relay"
OnlyCurrentPathDispatches == ~state.wrongPath
ExpiredCannotDispatch == ~state.expiredDispatch
WriteIsNotReplayed == state.executions <= 1
NeverLiveLAN == state.phone # "direct"
NeverFallbackAfterWrite == ~(state.phone = "relay" /\ state.writes = "unknown")

=========================================================================
