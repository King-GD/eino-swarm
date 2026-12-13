---------------------------- MODULE PeerSnapshot ----------------------------
CONSTANTS AllowInbox, FollowRoot, IgnoreDevice, AfterClose, TrustSize,
          SkipRange, RemoveReplacement, RejectGood
Scopes == {"project", "task", "inbox", "sharedTask"}
States == {"ready", "released", "expired", "restarted"}
Changes == {"same", "mutated", "replaced", "link"}
VARIABLES phase, scope, linked, sameDevice, state, change, inRange, opened, sent, removed
vars == <<phase,scope,linked,sameDevice,state,change,inRange,opened,sent,removed>>
Init == /\ phase = "requested" /\ scope \in Scopes /\ linked \in BOOLEAN
        /\ sameDevice \in BOOLEAN /\ state = "ready" /\ change = "same" /\ inRange \in BOOLEAN
        /\ opened = FALSE /\ sent = FALSE /\ removed = FALSE
Permitted == scope \in {"project","task"}
Prepare == /\ phase = "requested" /\ phase' = "prepared"
           /\ opened' = ((Permitted \/ AllowInbox) /\ (~linked \/ FollowRoot))
           /\ UNCHANGED <<scope,linked,sameDevice,state,change,inRange,sent,removed>>
Change == /\ phase = "prepared" /\ phase' = "fetch"
          /\ state' \in States /\ change' \in Changes
          /\ UNCHANGED <<scope,linked,sameDevice,inRange,opened,sent,removed>>
Access == /\ phase = "fetch" /\ phase' = "end"
          /\ sent' = (opened /\ (sameDevice \/ IgnoreDevice) /\ (state = "ready" \/ AfterClose)
                        /\ (change = "same" \/ TrustSize) /\ (inRange \/ SkipRange) /\ ~RejectGood)
          /\ removed' = (opened /\ sameDevice /\ state = "released"
                          /\ (change \in {"same","mutated"} \/ RemoveReplacement))
          /\ UNCHANGED <<scope,linked,sameDevice,state,change,inRange,opened>>
Spec == Init /\ [][Prepare \/ Change \/ Access \/ (phase = "end" /\ UNCHANGED vars)]_vars
TypeOK == /\ phase \in {"requested","prepared","fetch","end"} /\ scope \in Scopes
          /\ state \in States /\ change \in Changes
          /\ {linked,sameDevice,inRange,opened,sent,removed} \subseteq BOOLEAN
AllowedScope == opened => Permitted
Directory == opened => ~linked
Owner == sent => sameDevice
Live == sent => state = "ready"
Original == sent => change = "same"
Bounded == sent => inRange
Preserve == removed => change \notin {"replaced","link"}
Available == phase = "end" /\ Permitted /\ ~linked /\ sameDevice /\ inRange
             /\ state = "ready" /\ change = "same" => sent
NeverTask == ~(sent /\ scope = "task")
NeverProject == ~(sent /\ scope = "project")
NeverReleased == ~removed
NeverExpired == ~(phase = "end" /\ opened /\ sameDevice /\ state = "expired" /\ ~sent)
=============================================================================
