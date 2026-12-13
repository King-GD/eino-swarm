--------------------------- MODULE BackDispatch ---------------------------
EXTENDS Naturals
CONSTANTS RestoreRemoved, PopTwice, TrustUnknown, AcceptExpired, CacheStart
VARIABLES phase, lower, upper, consumed, pending, reply, exited, start
vars == <<phase, lower, upper, consumed, pending, reply, exited, start>>
Init == /\ phase = "gesture" /\ lower \in BOOLEAN /\ upper = FALSE
        /\ start = IF lower THEN "lower" ELSE "root"
        /\ consumed = {} /\ pending = 1 /\ reply = "none" /\ exited = FALSE
Show == /\ phase = "gesture" /\ ~upper /\ upper' = TRUE
        /\ UNCHANGED <<phase, lower, consumed, pending, reply, exited, start>>
Unmount == /\ phase = "gesture" /\ lower /\ lower' = FALSE
           /\ UNCHANGED <<phase, upper, consumed, pending, reply, exited, start>>
Dismiss == /\ phase = "gesture" /\ upper /\ upper' = FALSE
           /\ phase' = "ready"
           /\ UNCHANGED <<lower, consumed, pending, reply, exited, start>>
Top == IF upper THEN "upper" ELSE IF lower THEN "lower" ELSE "root"
Target == IF CacheStart /\ upper /\ start = "root" THEN start
          ELSE IF RestoreRemoved /\ phase = "ready" THEN start ELSE Top
Dispatch == /\ phase \in {"gesture", "ready"} /\ phase' = "reply"
            /\ reply' \in {Target, "unknown"}
            /\ consumed' = IF reply' \in {"unknown", "root"} THEN {}
                           ELSE IF PopTwice /\ upper /\ lower THEN {"upper", "lower"} ELSE {reply'}
            /\ UNCHANGED <<lower, upper, pending, exited, start>>
Expire == /\ phase = "reply" /\ pending = 1 /\ pending' = 2
          /\ UNCHANGED <<phase, lower, upper, consumed, reply, exited, start>>
Complete == /\ phase = "reply" /\ phase' = "done"
            /\ exited' = ((pending = 1 \/ AcceptExpired) /\ (reply = "root" \/ (TrustUnknown /\ reply = "unknown")))
            /\ UNCHANGED <<lower, upper, consumed, pending, reply, start>>
Spec == Init /\ [][Show \/ Unmount \/ Dismiss \/ Dispatch \/ Expire \/ Complete]_vars
TypeOK == /\ phase \in {"gesture", "ready", "reply", "done"}
          /\ {lower, upper, exited} \subseteq BOOLEAN /\ pending \in 1..2
          /\ consumed \subseteq {"upper", "lower"} /\ start \in {"root", "lower"}
          /\ reply \in {"none", "unknown", "root", "upper", "lower"}
OnlyVisible == reply = "lower" => lower
OneLayer == consumed # {"upper", "lower"}
ExplicitRoot == exited => reply = "root"
OwnRequest == exited => pending = 1
CurrentLayer == upper => reply \in {"none", "unknown", "upper"}
NeverRoot == ~exited
NeverOverlay == ~(phase = "done" /\ consumed = {"upper"} /\ lower)
NeverLate == ~(phase = "done" /\ reply = "root" /\ pending = 2 /\ ~exited)
NeverUnmount == ~(start = "lower" /\ ~lower /\ phase = "done" /\ exited)
===========================================================================
