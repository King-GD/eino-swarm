---------------------------- MODULE FenceSource ----------------------------
EXTENDS Naturals, FiniteSets
CONSTANTS TrustTokens, CopyPaint, OldReceipt, OldExpiry
VARIABLES source, shown, click, pending, timers, badge, payload, snapshot
vars == <<source, shown, click, pending, timers, badge, payload, snapshot>>
Init == /\ source = 1 /\ shown = 1 /\ click = 0 /\ badge = 0
        /\ pending = {} /\ timers = {} /\ payload = 0 /\ snapshot = 0
AppendText == /\ source = 1 /\ source' = 2 /\ shown' = 2
              /\ UNCHANGED <<click, pending, timers, badge, payload, snapshot>>
Paint == /\ shown' = IF TrustTokens THEN 0 ELSE source
         /\ UNCHANGED <<source, click, pending, timers, badge, payload, snapshot>>
Copy == /\ click < 2 /\ click' = click + 1 /\ pending' = pending \cup {click'}
        /\ snapshot' = source /\ payload' = IF CopyPaint THEN 3 ELSE source
        /\ badge' = 0 /\ UNCHANGED <<source, shown, timers>>
Reply == \E id \in pending, ok \in BOOLEAN :
         /\ pending' = pending \ {id}
         /\ LET accept == ok /\ (id = click \/ OldReceipt) IN
             /\ timers' = IF accept THEN timers \cup {id} ELSE timers
             /\ badge' = IF accept THEN id ELSE badge
         /\ UNCHANGED <<source, shown, click, payload, snapshot>>
Expire == \E id \in timers :
          /\ timers' = timers \ {id}
          /\ badge' = IF id = click \/ OldExpiry THEN 0 ELSE badge
          /\ UNCHANGED <<source, shown, click, pending, payload, snapshot>>
Spec == Init /\ [][AppendText \/ Paint \/ Copy \/ Reply \/ Expire]_vars
TypeOK == /\ source \in 1..2 /\ shown \in 0..2 /\ click \in 0..2
          /\ pending \subseteq 1..click /\ timers \subseteq 1..click
          /\ badge \in 0..click /\ payload \in 0..3 /\ snapshot \in 0..2
ExactSource == shown = source
ClickSnapshot == payload = snapshot
CurrentReceipt == badge \in {0, click}
FullInterval == click \in timers => badge # 0
NeverAppended == ~(source = 2 /\ snapshot = 1 /\ badge = 1)
NeverRepeated == ~(click = 2 /\ badge = 2 /\ Cardinality(timers) = 2)
NeverOutOfOrder == ~(badge = 2 /\ 1 \in pending)
============================================================================
