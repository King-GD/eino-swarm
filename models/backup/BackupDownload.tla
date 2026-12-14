------------------------- MODULE BackupDownload ---------------------------
(* One Web export, including a busy refusal, an object URL, one browser
   handoff and cleanup. Accepted means only that click returned normally. *)
CONSTANTS OnRefusal, SuccessOnly, EarlyRelease, SuccessOnError, WrongArchive, RetryClick
VARIABLES phase, fault, url, sent, picked, outcome, repeated
vars == <<phase,fault,url,sent,picked,outcome,repeated>>
Faults == {"none","busy","fetch","url","prepare","click"}
Init == /\ phase = "fetch" /\ fault \in Faults /\ url = FALSE
        /\ sent = FALSE /\ picked = "none" /\ outcome = "pending" /\ repeated = FALSE
Allocate ==
   /\ phase = "fetch" /\ phase' = "ready"
   /\ url' = (fault # "url" /\ (fault \notin {"busy","fetch"} \/ OnRefusal))
   /\ UNCHANGED <<fault,sent,picked,outcome,repeated>>
Handoff ==
   /\ phase = "ready" /\ phase' = "attempt"
   /\ sent' = (url /\ fault # "prepare")
   /\ picked' = IF ~sent' THEN "none" ELSE IF WrongArchive THEN "other" ELSE "selected"
   /\ url' = (url /\ ~EarlyRelease)
   /\ UNCHANGED <<fault,outcome,repeated>>
Finish ==
   /\ phase = "attempt" /\ phase' = "end"
   /\ repeated' = (sent /\ fault = "click" /\ RetryClick)
   /\ outcome' = IF (sent /\ fault # "click") \/ SuccessOnError THEN "handedOff" ELSE "failed"
   /\ url' = (url /\ SuccessOnly /\ fault \in {"prepare","click"})
   /\ UNCHANGED <<fault,sent,picked>>
Spec == Init /\ [][Allocate \/ Handoff \/ Finish \/ (phase = "end" /\ UNCHANGED vars)]_vars
TypeOK == /\ phase \in {"fetch","ready","attempt","end"} /\ fault \in Faults
          /\ {url,sent,repeated} \subseteq BOOLEAN /\ picked \in {"none","selected","other"}
          /\ outcome \in {"pending","handedOff","failed"}
Available == fault \in {"busy","fetch","url"} => ~url /\ ~sent
Held == phase = "attempt" /\ sent => url
Released == phase = "end" => ~url
Truthful == phase = "end" => (outcome = "handedOff") = (fault = "none")
Selected == sent => picked = "selected"
Single == ~repeated
NeverSuccess == ~(phase = "end" /\ outcome = "handedOff" /\ ~url)
NeverRefusal == ~(phase = "end" /\ fault = "click" /\ sent /\ ~url)
NeverPrepare == ~(phase = "end" /\ fault = "prepare" /\ ~sent /\ ~url)
=============================================================================
