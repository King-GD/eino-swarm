--------------------------- MODULE InboxIntent ---------------------------
EXTENDS Naturals
CONSTANTS ForgetBack, ForgetSwitch, ResetOnRetry, DropDetail
VARIABLES intent, screen, resume, attempts, listed
vars == <<intent, screen, resume, attempts, listed>>
Init == /\ intent = "cold" /\ screen = "inbox" /\ resume = TRUE
        /\ attempts = 0 /\ listed = FALSE
Select == /\ intent # "selected" /\ intent' = "selected" /\ screen' = "inbox"
          /\ resume' = ForgetSwitch /\ listed' = FALSE /\ UNCHANGED attempts
Open == /\ screen = "inbox" /\ listed /\ intent' = "opened" /\ screen' = "detail"
        /\ UNCHANGED <<listed, resume, attempts>>
Back == /\ screen = "detail" /\ intent' = "back" /\ screen' = "inbox"
        /\ resume' = (ForgetBack /\ resume) /\ UNCHANGED <<listed, attempts>>
Retry == /\ attempts < 2 /\ attempts' = attempts + 1 /\ listed' = FALSE
         /\ resume' = ((ResetOnRetry /\ intent = "selected") \/ resume)
         /\ screen' = (IF DropDetail THEN "inbox" ELSE screen) /\ UNCHANGED intent
List == /\ ~listed /\ listed' = TRUE /\ UNCHANGED attempts
        /\ \/ /\ resume /\ screen = "inbox" /\ screen' = "detail" /\ resume' = FALSE
              /\ intent' = IF intent = "cold" THEN "restored" ELSE intent
           \/ UNCHANGED <<screen, resume, intent>>
Spec == Init /\ [][Select \/ Open \/ Back \/ Retry \/ List]_vars
TypeOK == /\ intent \in {"cold", "selected", "back", "opened", "restored"} /\ attempts \in 0..2
          /\ screen \in {"inbox", "detail"} /\ {listed, resume} \subseteq BOOLEAN
BackStays == intent = "back" => screen = "inbox"
SwitchStays == intent = "selected" => screen = "inbox"
KeepsDetail == intent \in {"opened", "restored"} => screen = "detail"
NeverResume == intent # "restored"
NeverBack == ~(intent = "back" /\ attempts = 2 /\ listed)
NeverSwitch == ~(intent = "selected" /\ listed /\ attempts > 0)
===========================================================================
