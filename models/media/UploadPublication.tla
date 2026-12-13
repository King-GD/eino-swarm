------------------------ MODULE UploadPublication -------------------------
CONSTANTS FollowLink, ReplaceEntry, TrimName, SkipReadback, IgnoreCopy,
          IgnoreStore, LeakFile, DeleteOther, BlockSuccess
Sources == {"http", "phone", "peer"}
Slots == {"free", "occupied", "link"}
Results == {"ok", "short", "copyError", "metadataError", "newFile", "newParent"}
VARIABLES source, slot, phase, result, name, own, outside, damaged, recorded
vars == <<source, slot, phase, result, name, own, outside, damaged, recorded>>
Init == /\ source \in Sources /\ slot \in Slots /\ phase = "start" /\ result = "none"
        /\ name = "exact" /\ own = FALSE /\ outside = FALSE /\ damaged = FALSE /\ recorded = FALSE
Create ==
  /\ phase = "start"
  /\ phase' = "open" /\ own' = TRUE
  /\ name' = IF TrimName /\ source = "phone" THEN "trimmed"
             ELSE IF slot = "free" THEN "exact" ELSE "sibling"
  /\ outside' = (slot = "link" /\ FollowLink)
  /\ damaged' = (slot = "occupied" /\ ReplaceEntry)
  /\ UNCHANGED <<source, slot, result, recorded>>
Write ==
  /\ phase = "open" /\ phase' = "verify" /\ result' \in Results
  /\ UNCHANGED <<source, slot, name, own, outside, damaged, recorded>>
Finish ==
  LET changed == result \in {"newFile", "newParent"}
      badCopy == result \in {"short", "copyError"}
      commit == ~BlockSuccess /\ (~changed \/ SkipReadback) /\ (~badCopy \/ IgnoreCopy)
                /\ (result # "metadataError" \/ IgnoreStore)
  IN /\ phase = "verify" /\ phase' = "done"
     /\ recorded' = commit
     /\ damaged' = (damaged \/ (~commit /\ changed /\ DeleteOther))
     /\ own' = (commit \/ LeakFile)
     /\ UNCHANGED <<source, slot, result, name, outside>>
Next == Create \/ Write \/ Finish
Spec == Init /\ [][Next \/ UNCHANGED vars]_vars
TypeOK == /\ source \in Sources /\ slot \in Slots /\ result \in Results \cup {"none"}
          /\ phase \in {"start","open","verify","done"} /\ name \in {"exact","trimmed","sibling"}
          /\ {own, outside, damaged, recorded} \subseteq BOOLEAN
Inside == ~outside
Preserved == ~damaged
Identity == phase # "start" => name = (IF slot = "free" THEN "exact" ELSE "sibling")
Receipt == recorded => result = "ok"
Cleanup == phase = "done" /\ ~recorded /\ result # "newFile" => ~own
Published == phase = "done" /\ result = "ok" => recorded /\ own
NeverRetryName == ~(recorded /\ slot = "link" /\ source = "phone")
NeverRollback == ~(phase = "done" /\ result = "metadataError" /\ source = "http")
NeverSwap == ~(phase = "done" /\ result = "newParent" /\ source = "peer")
===========================================================================
