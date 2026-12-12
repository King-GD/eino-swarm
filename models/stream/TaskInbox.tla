------------------------------ MODULE TaskInbox ------------------------------
EXTENDS Naturals
(* A send competes with archive / removal after discovery. A page competes
   with a cut or a second reader after selecting the last message. EventStream
   owns sequence allocation, marker and broadcast order. Here 1 and 2 stand
   for old inbox positions. A cut leaves no retained messages. *)
CONSTANTS StaleSource, StaleTarget, SkipVerify, FakeReceipt, NotifyOld,
          AsHuman, SplitRead, IgnoreCursor, Regress, DropValid
VARIABLES phase, source, target, write, recipient, saved, receipt, notice,
          role, page, conflict, cursor, returned
vars == <<phase, source, target, write, recipient, saved, receipt, notice,
          role, page, conflict, cursor, returned>>
States == {"live","archived","gone","rewound"}
Writes == {"ok","refused","missing","forged"}
Races == {"none","cut","reader","ignored","altered"}
Init == /\ phase = "start" /\ source = "live" /\ target = "live"
        /\ write = "ok" /\ recipient = "running"
        /\ saved = FALSE /\ receipt = FALSE /\ notice = FALSE /\ role = "peer"
        /\ page = 0 /\ conflict = "none" /\ cursor = 0 /\ returned = FALSE
Send == /\ phase = "start" /\ phase' = "send"
        /\ source' \in States /\ target' \in States \ {"rewound"}
        /\ write' \in Writes /\ recipient' \in {"running","idle","removed"}
        /\ UNCHANGED <<saved,receipt,notice,role,page,conflict,cursor,returned>>
Publish == /\ phase = "send" /\ phase' = "sent"
           /\ saved' = ((source = "live" \/ StaleSource) /\ (target = "live" \/ StaleTarget)
                         /\ (write = "ok" \/ (SkipVerify /\ write \in {"missing","forged"}))
                         /\ ~DropValid)
           /\ receipt' = (saved' \/ FakeReceipt)
           /\ notice' = (receipt' /\ (recipient = "running" \/ NotifyOld))
           /\ role' = IF AsHuman THEN "user" ELSE "peer"
           /\ UNCHANGED <<source,target,write,recipient,page,conflict,cursor,returned>>
Read == /\ phase = "start" /\ phase' = "select"
        /\ cursor' \in 0..2 /\ page' \in 0..2
        /\ UNCHANGED <<source,target,write,recipient,saved,receipt,notice,role,conflict,returned>>
Interleave == /\ phase = "select" /\ phase' = "commit"
              /\ conflict' \in Races
              /\ UNCHANGED <<source,target,write,recipient,saved,receipt,notice,role,page,cursor,returned>>
Prior == CASE conflict = "cut" -> 0 [] conflict = "reader" -> 2 [] OTHER -> cursor
Advance == /\ phase = "commit" /\ phase' = "read"
           /\ LET newer == page > Prior
                  persist == newer /\ conflict \in {"ignored","altered"}
                  stale == conflict = "cut" /\ page > 0
              IN /\ returned' = ((~stale \/ SplitRead) /\ (~persist \/ IgnoreCursor))
                 /\ cursor' = IF ~returned' \/ page = 0 THEN Prior
                              ELSE IF persist THEN (IF conflict = "ignored" THEN Prior ELSE 3)
                              ELSE IF newer \/ Regress THEN page ELSE Prior
           /\ UNCHANGED <<source,target,write,recipient,saved,receipt,notice,role,page,conflict>>
Spec == Init /\ [][Send \/ Publish \/ Read \/ Interleave \/ Advance
                    \/ (phase \in {"read","sent"} /\ UNCHANGED vars)]_vars
TypeOK == /\ phase \in {"start","send","sent","select","commit","read"}
          /\ source \in States /\ target \in States /\ write \in Writes
          /\ recipient \in {"running","idle","removed"} /\ role \in {"peer","user"}
          /\ conflict \in Races /\ page \in 0..2 /\ cursor \in 0..3
          /\ {saved,receipt,notice,returned} \subseteq BOOLEAN
Sender == saved => source = "live"
Destination == saved => target = "live"
Original == saved => write = "ok"
Durable == receipt => saved
Manager == notice => recipient = "running"
Advisory == saved => role = "peer"
Usable == phase = "sent" /\ source = "live" /\ target = "live" /\ write = "ok" => receipt
Cut == phase = "read" /\ conflict = "cut" => cursor = 0
Confirmed == returned /\ conflict \in {"ignored","altered"} => cursor >= page /\ cursor <= 2
Forward == returned /\ conflict = "reader" => cursor = 2
NeverNotice == ~notice
NeverIdle == ~(receipt /\ recipient = "idle")
NeverRead == ~(returned /\ cursor = 2 /\ page = 2 /\ conflict = "none")
NeverCut == ~(phase = "read" /\ page > 0 /\ conflict = "cut" /\ ~returned)
=============================================================================
