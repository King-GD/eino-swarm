--------------------------- MODULE VisionInput ----------------------------
EXTENDS Naturals
CONSTANTS MagicOnly, IgnoreLabel, IgnoreSwap, ConsumeBad, Rewrite, ReuseID,
          LoseCaption, PublishEarly, BlockGood, FollowParent
VARIABLES phase, lane, payload, saved, disk, output, queue, history, caption,
          uploaded, distinct, linked, redirected
vars == <<phase, lane, payload, saved, disk, output, queue, history, caption,
          uploaded, distinct, linked, redirected>>
Lanes == {"queue", "history", "edit", "preview", "ocr"}
Payloads == {"valid", "truncated", "wrongLabel", "wrongURL", "oversized"}
Files == {"none", "original", "changed", "truncated", "link"}
Init == /\ phase = "draft" /\ lane \in Lanes /\ payload \in Payloads
        /\ saved = "none" /\ disk = "none" /\ output = "none"
        /\ queue = FALSE /\ history = "old" /\ caption = TRUE
        /\ uploaded = FALSE /\ distinct = TRUE
        /\ linked \in BOOLEAN /\ redirected = FALSE
Allowed == \/ payload = "valid"
           \/ MagicOnly /\ payload = "truncated"
           \/ IgnoreLabel /\ payload \in {"wrongLabel", "wrongURL"}
Writable == Allowed /\ (~linked \/ FollowParent)
Admit == /\ phase = "draft"
         /\ phase' = IF Writable THEN "stored" ELSE "rejected"
         /\ saved' = IF Writable THEN "original" ELSE "none"
         /\ uploaded' = (Writable \/ PublishEarly)
         /\ distinct' = (~Writable \/ ~ReuseID)
         /\ redirected' = (Allowed /\ linked /\ FollowParent)
         /\ queue' = (Writable /\ lane = "queue")
         /\ UNCHANGED <<lane, payload, disk, output, history, caption, linked>>
Reload == /\ phase = "stored" /\ phase' = "loaded" /\ disk' \in Files
          /\ UNCHANGED <<lane, payload, saved, output, queue, history, caption, uploaded, distinct, linked, redirected>>
Deliver == /\ phase = "loaded" /\ phase' = "done"
           /\ LET good == (disk = saved /\ ~BlockGood) \/ (IgnoreSwap /\ disk = "changed")
                  claim == good \/ ConsumeBad
              IN /\ output' = IF good THEN IF Rewrite THEN "changed" ELSE disk ELSE "none"
                 /\ queue' = (queue /\ ~claim)
                 /\ history' = IF lane = "edit" /\ claim THEN "new" ELSE history
                 /\ caption' = ~(LoseCaption /\ lane = "history" /\ ~good)
           /\ UNCHANGED <<lane, payload, saved, disk, uploaded, distinct, linked, redirected>>
End == /\ phase \in {"done", "rejected"} /\ UNCHANGED vars
Spec == Init /\ [][Admit \/ Reload \/ Deliver \/ End]_vars
TypeOK == /\ phase \in {"draft", "rejected", "stored", "loaded", "done"}
          /\ lane \in Lanes /\ payload \in Payloads /\ {saved, disk, output} \subseteq Files
          /\ history \in {"old", "new"} /\ {queue, caption, uploaded, distinct} \subseteq BOOLEAN
          /\ {linked, redirected} \subseteq BOOLEAN
PrivateTree == ~redirected
Decoded == saved # "none" => payload = "valid"
NoPartial == phase = "rejected" /\ ~Allowed => ~uploaded
PerSend == distinct
Original == output # "none" => output = saved /\ disk = saved
KeepOwners == phase = "done" /\ disk # "original" =>
              history = "old" /\ (lane = "queue" => queue)
KeepCaption == caption
Available == phase = "done" /\ disk = "original" => output # "none"
NeverQueue == ~(phase = "done" /\ lane = "queue" /\ ~queue /\ output = "original")
NeverEdit == ~(phase = "done" /\ history = "new" /\ output = "original")
NeverCaption == ~(phase = "done" /\ lane = "history" /\ output = "none" /\ caption)
NeverRefuse == ~(phase = "done" /\ lane = "ocr" /\ disk = "changed" /\ output = "none")
NeverReject == ~(phase = "rejected" /\ payload = "wrongURL")
===========================================================================
