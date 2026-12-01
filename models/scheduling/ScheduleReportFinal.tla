------------------------- MODULE ScheduleReportFinal -------------------------
(*
   One scheduled check creates a private report and a separate private final.
   The report may already have committed a scheduling action. Rejecting its
   prose cannot reverse that action or decide the final's publication. This
   model starts after extraction and abstracts the final's verified schedule
   evidence into one outcome. Classification infrastructure failures remain
   distinct from a definitive rejection.
*)
CONSTANTS ReportRefusalHidesFinal, ReportRefusalTrustsFinal

VARIABLES report, final, phase, checked
vars == <<report, final, phase, checked>>

Init ==
    /\ report \in {"verified", "unsupported", "stale", "unavailable"}
    /\ final \in {"verified", "unsupported", "empty"}
    /\ phase = "report"
    /\ checked = FALSE

ReportRefused == report \in {"unsupported", "stale"}

CheckReport ==
    /\ phase = "report"
    /\ phase' =
       IF report = "unavailable" THEN "blocked"
       ELSE IF ReportRefused /\
               (ReportRefusalHidesFinal \/ final = "empty") THEN "correction"
       ELSE IF ReportRefused /\ ReportRefusalTrustsFinal THEN "published"
       ELSE "final"
    /\ UNCHANGED <<report, final, checked>>

CheckFinal ==
    /\ phase = "final"
    /\ phase' = IF final = "unsupported" THEN "correction" ELSE "ready"
    /\ checked' = TRUE
    /\ UNCHANGED <<report, final>>

Publish ==
    /\ phase = "ready" /\ checked
    /\ phase' = "published"
    /\ UNCHANGED <<report, final, checked>>

Stop ==
    /\ phase \in {"report", "final", "ready"}
    /\ phase' = "stopped"
    /\ UNCHANGED <<report, final, checked>>

Idle ==
    /\ phase \in {"correction", "published", "blocked", "stopped"}
    /\ UNCHANGED vars

Next == CheckReport \/ CheckFinal \/ Publish \/ Stop \/ Idle
Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ report \in {"verified", "unsupported", "stale", "unavailable"}
    /\ final \in {"verified", "unsupported", "empty"}
    /\ phase \in {"report", "final", "ready", "correction", "published", "blocked", "stopped"}
    /\ checked \in BOOLEAN

VerifiedFinalNeedsNoCorrection == final = "verified" => phase # "correction"
FinalPublicationRequiresCheck == phase = "published" => checked /\ final # "unsupported"

NeverVerifiedFinalAfterRefusal ==
    ~(ReportRefused /\ final = "verified" /\ phase = "published")
NeverUnverifiedFinalRefused ==
    ~(ReportRefused /\ final = "unsupported" /\ checked /\ phase = "correction")
NeverEmptyFinalRequiresCorrection ==
    ~(ReportRefused /\ final = "empty" /\ phase = "correction")
NeverUnavailableReportBlocksFinal ==
    ~(report = "unavailable" /\ phase = "blocked")
NeverStopAfterFinalCheck ==
    ~(checked /\ final = "verified" /\ phase = "stopped")
=============================================================================
