------------------------- MODULE ConversationShare -------------------------
\* One preview, one publication decision and one subsequent read. A new
\* explicit decision starts a new instance. "ambiguous" includes a JSON null
\* in the index array becoming index zero in a permissive decoder.
CONSTANTS Implicit, AcceptNull, ReuseRevision, SwitchOwner, SendAll,
          Replay, AcceptID, ReadRetired, DropValid
Modes == {"download", "cancel", "confirmed"}
Changes == {"none", "ambiguous", "edited", "switched"}
Grants == {"active", "revoked", "expired", "disabled"}
Keys == {"secret", "management", "unknown"}
VARIABLES phase, mode, change, sent, attempts, lost, grant, key, read
vars == <<phase, mode, change, sent, attempts, lost, grant, key, read>>

Init == /\ phase = "review" /\ mode \in Modes /\ change \in Changes
        /\ sent = "nothing" /\ attempts = 0 /\ lost \in BOOLEAN
        /\ grant = "active" /\ key \in Keys /\ read = FALSE

Submit == /\ phase = "review" /\ phase' = "submitted"
          /\ LET allowed == /\ mode = "confirmed" \/ Implicit
                            /\ change # "ambiguous" \/ AcceptNull
                            /\ change # "edited" \/ ReuseRevision
                            /\ change # "switched" \/ SwitchOwner
             IN /\ attempts' = (IF allowed THEN 1 ELSE 0)
                /\ sent' = (IF ~allowed THEN "nothing"
                            ELSE IF SendAll THEN "all" ELSE "selected")
          /\ UNCHANGED <<mode, change, lost, grant, key, read>>

AfterCommit == /\ phase = "submitted" /\ phase' = "access"
               /\ attempts' = (IF attempts = 1 /\ lost /\ Replay THEN 2 ELSE attempts)
               /\ grant' \in Grants
               /\ UNCHANGED <<mode, change, sent, lost, key, read>>

Read == /\ phase = "access" /\ phase' = "end"
        /\ read' = (sent # "nothing" /\ ~DropValid
                      /\ (key = "secret" \/ (AcceptID /\ key = "management"))
                      /\ (grant = "active" \/ ReadRetired))
        /\ UNCHANGED <<mode, change, sent, attempts, lost, grant, key>>

Spec == Init /\ [][Submit \/ AfterCommit \/ Read]_vars
TypeOK == /\ phase \in {"review", "submitted", "access", "end"}
          /\ mode \in Modes /\ change \in Changes /\ sent \in {"nothing", "selected", "all"}
          /\ attempts \in {0, 1, 2} /\ grant \in Grants /\ key \in Keys /\ {lost, read} \subseteq BOOLEAN
Explicit == attempts # 0 => mode = "confirmed"
Unambiguous == attempts # 0 => change # "ambiguous"
Fresh == attempts # 0 => change # "edited"
SameAccount == attempts # 0 => change # "switched"
SelectedOnly == sent # "all"
Once == attempts # 2
ExactKey == read => key = "secret"
Active == read => grant = "active" /\ attempts # 0
Available == phase = "end" /\ mode = "confirmed" /\ change = "none"
             /\ grant = "active" /\ key = "secret" => read
NeverRead == ~read
NeverLost == ~(phase = "end" /\ lost /\ attempts = 1 /\ grant = "revoked" /\ key = "secret" /\ ~read)
=============================================================================
