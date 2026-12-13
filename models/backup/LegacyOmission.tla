-------------------------- MODULE LegacyOmission --------------------------
EXTENDS Naturals
CONSTANTS ScopeOnly, TrustDelete, DropOthers, EditSource, PublishOnError
VARIABLES mode, phase, present, source, copy, restored, failure
vars == <<mode, phase, present, source, copy, restored, failure>>
Private == {"thread", "projectLinked", "slot"}
Other == {"neighbor", "unlinked"}
Rows == Private \cup Other \cup {"foreign"}
Snapshot == IF mode = "full" THEN present ELSE present \ {"foreign"}
Init == /\ mode \in {"full", "project"}
        /\ present \in {Rows, {}, {"slot"}, {"projectLinked", "neighbor"}}
        /\ phase = "live" /\ source = present /\ copy = {} /\ restored = {}
        /\ failure = "none"
Copy == /\ phase = "live" /\ copy' = Snapshot /\ phase' = "copied"
        /\ UNCHANGED <<mode, present, source, restored, failure>>
Filter == /\ phase = "copied" /\ phase' = "filtered"
          /\ failure' \in {"none", "ignored", "error"}
          /\ LET targets == IF ScopeOnly THEN Private \ {"projectLinked"} ELSE Private
                 removed == IF DropOthers THEN Rows ELSE targets
             IN /\ copy' = (IF failure' = "none" THEN copy \ removed ELSE copy)
                /\ source' = (IF EditSource THEN source \ removed ELSE source)
          /\ UNCHANGED <<mode, present, restored>>
Decide == /\ phase = "filtered"
          /\ phase' = (IF failure = "error" THEN (IF PublishOnError THEN "published" ELSE "aborted")
                       ELSE IF ~TrustDelete /\ copy \cap Private # {} THEN "aborted" ELSE "published")
          /\ UNCHANGED <<mode, present, source, copy, restored, failure>>
Restore == /\ phase = "published" /\ phase' = "restored" /\ restored' = copy
           /\ UNCHANGED <<mode, present, source, copy, failure>>
Done == /\ phase \in {"restored", "aborted"} /\ UNCHANGED vars
Spec == Init /\ [][Copy \/ Filter \/ Decide \/ Restore \/ Done]_vars
TypeOK == /\ phase \in {"live", "copied", "filtered", "published", "restored", "aborted"}
          /\ mode \in {"full", "project"} /\ failure \in {"none", "ignored", "error"}
          /\ {source, copy, restored, present} \subseteq SUBSET Rows
SourceUntouched == source = present
Filtered == phase = "filtered" /\ failure = "none" => copy \cap Private = {}
NoLeak == phase \in {"published", "restored"} /\ failure # "error" => copy \cap Private = {}
ErrorStops == failure = "error" => phase \notin {"published", "restored"}
Kept == phase = "restored" => restored = Snapshot \ Private
NeverFull == ~(phase = "restored" /\ restored = Other \cup {"foreign"})
NeverProject == ~(phase = "restored" /\ mode = "project" /\ restored = Other)
NeverEmpty == ~(phase = "restored" /\ present = {})
NeverRefused == ~(phase = "aborted" /\ failure = "ignored")
===========================================================================
