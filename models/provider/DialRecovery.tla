------------------------------- MODULE DialRecovery --------------------------
EXTENDS Naturals

(* One model HTTP request. A first dial can fail with a deadline error while
   the caller still owns the request. An acquired connection deliberately
   makes dispatch uncertain in this abstraction. The reconnect spends one
   shared recovery opportunity without asking the manager for another turn. *)
CONSTANTS LoseLiveDialTimeout, RetryAfterConnection, RetryAfterStop, RepeatRecovery

VARIABLES s
Init ==
    \E isolated \in BOOLEAN :
        s = [phase |-> "opening", attempts |-> 1, writes |-> 0,
             isolated |-> isolated, live |-> TRUE, reconnectedUncertain |-> FALSE,
             replacedAfterStop |-> FALSE, firstCause |-> "none"]

AcquireConnection ==
    /\ s.phase = "opening" /\ s.live
    /\ s' = [s EXCEPT !.phase = "connected"]

Send ==
    /\ s.phase = "connected" /\ s.live
    /\ s' = [s EXCEPT !.phase = "sent", !.writes = s.writes + 1]

DialTimeout ==
    /\ s.phase = "opening" /\ s.live
    /\ s' = [s EXCEPT
        !.phase = IF ~s.isolated /\ ~LoseLiveDialTimeout /\
                     (s.attempts = 1 \/ (RepeatRecovery /\ s.attempts = 2))
                  THEN "waiting" ELSE "failed",
        !.firstCause = IF s.attempts = 1 THEN "dial" ELSE s.firstCause]

LoseHeaders ==
    /\ s.phase = "sent" /\ s.live
    /\ s' = [s EXCEPT
        !.phase = IF RetryAfterConnection /\ ~s.isolated /\ s.attempts = 1
                  THEN "waiting" ELSE "failed",
        !.firstCause = IF s.attempts = 1 THEN "headers" ELSE s.firstCause]

Reconnect ==
    /\ s.phase = "waiting" /\ (s.live \/ RetryAfterStop)
    /\ s' = [s EXCEPT !.phase = "opening", !.attempts = s.attempts + 1,
        !.reconnectedUncertain = s.writes > 0,
        !.replacedAfterStop = ~s.live]

Stop ==
    /\ s.live /\ s.phase \in {"opening", "connected", "sent", "waiting"}
    /\ s' = [s EXCEPT !.live = FALSE,
        !.phase = IF RetryAfterStop /\ s.phase = "waiting" THEN "waiting" ELSE "stopped"]

Finish ==
    /\ s.phase = "sent" /\ s.live
    /\ s' = [s EXCEPT !.phase = "completed"]

Idle ==
    /\ ((~s.live /\ s.phase = "opening") \/ s.phase \in {"stopped", "failed", "completed"})
    /\ UNCHANGED s

Next == AcquireConnection \/ Send \/ DialTimeout \/ LoseHeaders \/ Reconnect \/ Stop \/ Finish \/ Idle
Spec == Init /\ [][Next]_s

TypeOK ==
    s \in [phase : {"opening", "connected", "sent", "waiting", "completed", "failed", "stopped"},
          attempts : 1..3, writes : 0..2, isolated : BOOLEAN, live : BOOLEAN,
          reconnectedUncertain : BOOLEAN, replacedAfterStop : BOOLEAN, firstCause : {"none", "dial", "headers"}]

LiveFirstDialCanRecover == s.phase = "failed" /\ s.firstCause = "dial" /\ ~s.isolated => s.attempts > 1
NoReplayAfterDispatch == ~s.reconnectedUncertain
NoReconnectAfterStop == ~s.replacedAfterStop
OneReconnect == s.attempts <= 2

NeverRecoverBeforeDispatch == ~(s.phase = "completed" /\ s.firstCause = "dial" /\ s.attempts = 2 /\ s.writes = 1)
NeverExhaustDialBudget == ~(s.phase = "failed" /\ s.firstCause = "dial" /\ s.attempts = 2 /\ s.writes = 0)
NeverStopPendingReconnect == ~(s.phase = "stopped" /\ s.firstCause = "dial" /\ s.attempts = 1)
NeverRefuseManagedHeaderReplay == ~(s.phase = "failed" /\ s.firstCause = "headers" /\ ~s.isolated /\ s.attempts = 1)
NeverKeepIsolatedCallSingle == ~(s.phase = "failed" /\ s.firstCause = "dial" /\ s.isolated /\ s.attempts = 1)
=============================================================================
