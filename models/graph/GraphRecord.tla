---------------------------- MODULE GraphRecord ----------------------------
(* The model chooses whether to write. An ordinary write belongs to the
   enabled manager and requires a genuine scoped tool receipt. An admitted
   answer is published regardless of whether the model writes. *)
CONSTANTS BypassOwner, TrustClaimedEvidence, HoldForGraph
VARIABLES graphOn, manager, planning, result, committed, answer, published

vars == <<graphOn, manager, planning, result, committed, answer, published>>

Init ==
    /\ graphOn \in BOOLEAN /\ manager \in BOOLEAN /\ planning \in BOOLEAN
    /\ result = "none" /\ committed = FALSE
    /\ answer = FALSE /\ published = FALSE

ToolResult ==
    /\ ~answer /\ result = "none"
    /\ result' \in {"scoped", "foreign"}
    /\ UNCHANGED <<graphOn, manager, planning, committed, answer, published>>

Write ==
    /\ ~answer /\ ~committed
    /\ (graphOn /\ manager /\ ~planning) \/ BypassOwner
    /\ result = "scoped" \/ TrustClaimedEvidence
    /\ committed' = TRUE
    /\ UNCHANGED <<graphOn, manager, planning, result, answer, published>>

AdmitAnswer ==
    /\ ~answer
    /\ answer' = TRUE
    /\ published' = ~(HoldForGraph /\ graphOn /\ result = "scoped" /\ ~committed)
    /\ UNCHANGED <<graphOn, manager, planning, result, committed>>

Spec == Init /\ [][ToolResult \/ Write \/ AdmitAnswer]_vars

TypeOK ==
    /\ \A value \in {graphOn, manager, planning, committed, answer, published}: value \in BOOLEAN
    /\ result \in {"none", "scoped", "foreign"}
AuthorizedWrite == committed => (graphOn /\ manager /\ ~planning)
ScopedEvidence == committed => result = "scoped"
AdmittedAnswerPublishes == answer => published
NeverVoluntaryWrite == ~committed
NeverPublishedWithUnrecorded == ~(published /\ graphOn /\ result = "scoped" /\ ~committed)

=============================================================================
