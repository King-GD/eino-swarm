-------------------------- MODULE ProfileAdmission -------------------------
(* A refresh replaces a previous managed profile. One subsequent turn can
   use the service or a personal source. Tools abstract two catalog entries.
   The host history and coordination APIs are outside this workspace set. *)
CONSTANTS LastWins, RepairBytes, TrustWindow, KeepPrevious, Vendor, TraceBody,
          IgnoreEmpty, IgnoreLocal, IgnoreList, RestrictedMCP, LocalLeak
VARIABLES phase, wire, account, enabled, policy, model, note, logged, tools, mcp
vars == <<phase,wire,account,enabled,policy,model,note,logged,tools,mcp>>
Catalog == {"read","write"}
Valid == {"omitted","empty","one"}
Invalid == {"duplicate","encoding","window","badList"}
Allowed(p) == CASE p = "empty" -> {} [] p = "one" -> {"read"} [] OTHER -> Catalog
Init == /\ phase = "old" /\ wire \in Valid \cup Invalid \cup {"gone"}
        /\ account \in BOOLEAN /\ enabled \in SUBSET Catalog
        /\ policy = "one" /\ model = "none" /\ note = FALSE /\ logged = FALSE
        /\ tools = {} /\ mcp = FALSE
Refresh ==
    /\ phase = "old" /\ phase' = "fresh"
    /\ policy' = CASE wire \in Valid -> wire
                   [] (LastWins /\ wire = "duplicate") \/ (RepairBytes /\ wire = "encoding")
                       \/ (TrustWindow /\ wire = "window") -> "omitted"
                   [] KeepPrevious -> policy [] OTHER -> "none"
    /\ UNCHANGED <<wire,account,enabled,model,note,logged,tools,mcp>>
Begin ==
    /\ phase = "fresh" /\ phase' = "turn"
    /\ LET managed == policy # "none" /\ (account \/ LocalLeak)
           restricted == managed /\ policy # "omitted"
       IN /\ model' = IF managed THEN (IF Vendor THEN "vendor" ELSE "alias")
                      ELSE IF account THEN "none" ELSE "personal"
          /\ note' = managed /\ logged' = (managed /\ TraceBody)
          /\ tools' = IF model' = "none" THEN {}
                      ELSE (IF IgnoreLocal /\ managed THEN Catalog ELSE enabled)
                           \cap (IF restricted /\ ~IgnoreList /\ ~(IgnoreEmpty /\ policy = "empty") THEN Allowed(policy) ELSE Catalog)
          /\ mcp' = (model' # "none" /\ (~restricted \/ RestrictedMCP))
    /\ UNCHANGED <<wire,account,enabled,policy>>
Spec == Init /\ [][Refresh \/ Begin \/ (phase = "turn" /\ UNCHANGED vars)]_vars
TypeOK == /\ phase \in {"old","fresh","turn"} /\ policy \in Valid \cup {"none"}
          /\ model \in {"none","vendor","alias","personal"}
          /\ tools \subseteq Catalog /\ {note,logged,mcp,account} \subseteq BOOLEAN
Admission == phase # "old" => policy = (IF wire \in Valid THEN wire ELSE "none")
Identity == phase = "turn" /\ account => model = (IF wire \in Valid THEN "alias" ELSE "none")
Private == ~logged
Personal == phase = "turn" /\ ~account => model = "personal" /\ ~note /\ tools = enabled /\ mcp
Intersection == phase = "turn" /\ account =>
   tools = (IF wire \in Valid THEN enabled \cap Allowed(wire) ELSE {})
Isolation == phase = "turn" /\ account => mcp = (wire = "omitted") /\ note = (wire \in Valid)
NeverEmpty == ~(phase = "turn" /\ account /\ wire = "empty" /\ enabled = Catalog /\ tools = {})
NeverOmitted == ~(phase = "turn" /\ account /\ wire = "omitted" /\ mcp)
NeverRevoke == ~(phase = "turn" /\ account /\ wire = "duplicate" /\ model = "none")
NeverPersonal == ~(phase = "turn" /\ ~account /\ wire = "one" /\ tools = Catalog)
=============================================================================
