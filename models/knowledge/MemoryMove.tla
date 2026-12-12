-------------------------- MODULE MemoryMove --------------------------
EXTENDS Naturals
CONSTANTS FollowAlias, ReuseTemp, SkipCoverage, DeleteFirst, HidePartial
VARIABLES phase, path, covered, source, dest, receipt, copied
vars == <<phase, path, covered, source, dest, receipt, copied>>
Init == /\ phase = "start" /\ path \in {"regular", "alias", "occupied"}
        /\ covered \in BOOLEAN /\ source = TRUE /\ dest \in BOOLEAN
        /\ receipt = "none" /\ copied = FALSE
Admit == /\ (covered \/ SkipCoverage) /\ (path # "alias" \/ FollowAlias)
         /\ (path # "occupied" \/ ReuseTemp)
Save == /\ phase = "start" /\ Admit
        /\ phase' = "saved" /\ copied' = ~dest /\ dest' = TRUE
        /\ receipt' = IF dest THEN "none" ELSE "copy"
        /\ UNCHANGED <<source, path, covered>>
Fail == /\ phase = "start" /\ phase' = "failed"
        /\ source' = ~(Admit /\ DeleteFirst /\ ~dest)
        /\ UNCHANGED <<path, covered, dest, receipt, copied>>
Remove == /\ phase = "saved" /\ phase' \in {"done", "partial", "failed"}
          /\ source' = (phase' = "failed") /\ dest' = (source' \/ path # "alias")
          /\ receipt' = CASE phase' = "done" -> "move"
                          [] phase' = "partial" /\ ~HidePartial -> IF copied THEN "copy+delete" ELSE "delete"
                          [] OTHER -> receipt
          /\ UNCHANGED <<path, covered, copied>>
Spec == Init /\ [][Save \/ Fail \/ Remove]_vars
TypeOK == /\ phase \in {"start", "saved", "done", "partial", "failed"}
          /\ path \in {"regular", "alias", "occupied"}
          /\ {covered, source, dest, copied} \subseteq BOOLEAN
          /\ receipt \in {"none", "copy", "move", "delete", "copy+delete"}
Preserved == source \/ dest
ExactText == ~source => covered
NoTempReuse == path = "occupied" => ~copied
PartialVisible == phase = "partial" => receipt = (IF copied THEN "copy+delete" ELSE "delete")
NeverMoved == ~(phase = "done" /\ copied /\ dest /\ ~source)
NeverRetry == ~(phase = "done" /\ ~copied /\ dest /\ ~source)
NeverPartial == ~(phase = "partial" /\ receipt = "copy+delete")
NeverBoth == ~(phase = "failed" /\ copied /\ source /\ dest)
========================================================================
