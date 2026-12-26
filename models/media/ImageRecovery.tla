--------------------------- MODULE ImageRecovery ---------------------------
EXTENDS Naturals
CONSTANTS TrustStage, TrustRef, IgnoreCall, Replay, IgnoreDigest, AssumeLegacy, RejectLegacy, FollowLink, LatestOnly
VARIABLES path, phase, receipt, media, posts, outcome, sibling
vars == <<path, phase, receipt, media, posts, outcome, sibling>>
Paths == {"command", "manager"}
Receipts == {"running", "failed", "wrongCall", "badRef", "complete", "legacy"}
Media == {"original", "missing", "corrupt", "wrongSize", "substitute", "link"}
\* One tracked call. A later, unrelated card can obscure its receipt.
Init == /\ path \in Paths /\ phase = "recorded" /\ receipt \in Receipts
        /\ sibling \in (IF path = "manager" THEN BOOLEAN ELSE {FALSE})
        /\ media = "original" /\ posts = 1 /\ outcome = "pending"
Restart == /\ phase = "recorded" /\ phase' = "restore" /\ media' \in Media
           /\ UNCHANGED <<path, receipt, posts, outcome, sibling>>
Readable == media \in {"original", "substitute"}
Verified == IF receipt = "legacy" THEN ~RejectLegacy /\ (Readable \/ AssumeLegacy \/ (FollowLink /\ media = "link"))
            ELSE media = "original" \/ (IgnoreDigest /\ media = "substitute")
Accept == CASE receipt \in {"running", "failed"} -> FALSE
            [] receipt = "wrongCall" -> IgnoreCall /\ Verified
            [] receipt = "badRef" -> TrustStage /\ path = "command"
            [] OTHER -> Verified \/ (TrustRef /\ path = "manager" /\ media = "missing")
Recover == /\ phase = "restore" /\ phase' = "settled"
           /\ posts' = IF Replay /\ receipt = "running" THEN posts + 1 ELSE posts
           /\ outcome' = IF Accept /\ ~(LatestOnly /\ sibling) THEN "success" ELSE "refused"
           /\ UNCHANGED <<path, receipt, media, sibling>>
Done == /\ phase = "settled" /\ UNCHANGED vars
Spec == Init /\ [][Restart \/ Recover \/ Done]_vars
TypeOK == /\ sibling \in BOOLEAN
          /\ path \in Paths /\ receipt \in Receipts /\ media \in Media
          /\ phase \in {"recorded", "restore", "settled"} /\ posts \in 1..2
          /\ outcome \in {"pending", "success", "refused"}
NoReplay == posts = 1
Bound == outcome = "success" => receipt \in {"complete", "legacy"}
Present == outcome = "success" => Readable
Original == outcome = "success" /\ receipt = "complete" => media = "original"
Available == phase = "settled" /\ receipt \in {"complete", "legacy"} /\ media = "original" => outcome = "success"
NeverCommand == ~(outcome = "success" /\ path = "command" /\ receipt = "complete")
NeverTool == ~(outcome = "success" /\ path = "manager" /\ receipt = "complete")
NeverLegacy == ~(outcome = "success" /\ receipt = "legacy")
NeverRefused == ~(outcome = "refused" /\ media = "substitute" /\ receipt = "complete")
=============================================================================
