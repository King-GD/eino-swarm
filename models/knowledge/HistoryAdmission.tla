------------------------- MODULE HistoryAdmission --------------------------
EXTENDS Naturals
(* One trusted reader, one refresh of its owner before the SQLite snapshot,
   one optional read and a complete JSON envelope. Project names stand for
   distinct IDs. The budget includes the host envelope and truncation note. *)
CONSTANTS IgnoreReceipt, TrustRewrite, StaleScope, GlobalFallback, AdmitWrite,
          PrivateRoot, WrongOwner, CrossProject, ClipRow, LoseText, OverBudget,
          InferReport
VARIABLES phase, bound, actual, receipt, request, read, scope, output, cost, mode, explicit
vars == <<phase,bound,actual,receipt,request,read,scope,output,cost,mode,explicit>>
Projects == {"standalone","A","B"}
Receipts == {"exact","absent","altered","retired"}
Queries == {"schema","own","foreign","private","write","workPeer","invalidText","large"}
Init == /\ phase = "bind" /\ bound \in {"standalone","A"}
        /\ actual \in Projects \cup {"deleted"} /\ receipt \in Receipts
        /\ request \in Queries /\ mode \in BOOLEAN /\ explicit = mode
        /\ read = FALSE /\ scope = "none" /\ output = "none" /\ cost = 0
Start ==
   /\ phase = "bind" /\ phase' = "start"
   /\ read' = (receipt = "exact" \/ (receipt = "absent" /\ IgnoreReceipt)
                    \/ (receipt \in {"altered","retired"} /\ TrustRewrite))
   /\ mode' = (mode \/ (read' /\ InferReport))
   /\ UNCHANGED <<bound,actual,receipt,request,scope,output,cost,explicit>>
Snapshot ==
   /\ phase = "start" /\ phase' = "snapshot"
   /\ scope' = IF ~read THEN "none"
               ELSE IF actual = bound \/ StaleScope THEN bound
               ELSE IF GlobalFallback THEN "standalone" ELSE "none"
   /\ UNCHANGED <<bound,actual,receipt,request,read,output,cost,mode,explicit>>
Emit ==
   /\ phase = "snapshot" /\ phase' = "end"
   /\ output' = CASE scope = "none" -> "none"
                   [] request = "write" -> IF AdmitWrite THEN "write" ELSE "none"
                   [] request = "private" -> IF PrivateRoot THEN "row" ELSE "none"
                   [] request = "workPeer" -> IF WrongOwner THEN "row" ELSE "none"
                   [] request = "foreign" -> IF scope = "standalone" \/ CrossProject THEN "row" ELSE "none"
                   [] request = "large" -> IF ClipRow THEN "part" ELSE IF OverBudget THEN "row" ELSE "notice"
                   [] request = "invalidText" -> IF LoseText THEN "part" ELSE "none"
                   [] OTHER -> "row"
   /\ cost' = IF output' = "none" THEN 0 ELSE IF output' = "row" /\ request = "large" THEN 3 ELSE 2
   /\ UNCHANGED <<bound,actual,receipt,request,read,scope,mode,explicit>>
Next == Start \/ Snapshot \/ Emit \/ (phase = "end" /\ UNCHANGED vars)
Spec == Init /\ [][Next]_vars
TypeOK == /\ phase \in {"bind","start","snapshot","end"} /\ bound \in Projects
          /\ scope \in Projects \cup {"none"} /\ output \in {"none","row","part","write","notice"}
          /\ {read,mode} \subseteq BOOLEAN /\ cost \in 0..3
Authorized == read => receipt = "exact"
Ownership == scope # "none" => scope = bound /\ bound = actual /\ read
Readonly == output # "write"
Public == request \in {"private","workPeer"} => output = "none"
Scoped == request = "foreign" /\ bound # "standalone" => output = "none"
Whole == output # "part"
Budget == cost <= 2
Explicit == mode = explicit
NeverSchema == ~(output = "row" /\ request = "schema" /\ bound = "A")
NeverGlobal == ~(output = "row" /\ request = "foreign" /\ bound = "standalone")
NeverTruncate == ~(output = "notice" /\ request = "large")
NeverMove == ~(phase = "end" /\ read /\ bound = "standalone" /\ actual = "B" /\ output = "none")
=============================================================================
