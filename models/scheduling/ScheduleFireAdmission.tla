---- MODULE ScheduleFireAdmission ----
EXTENDS Naturals, TLC
\* One persisted schedule. A due observation can outlive a destination or
\* cadence edit. A failed SQLite statement may split an unsafe admission.
CONSTANTS StaleClaim, StaleSkip, SplitClaim, SplitSkip, IgnoreLimit, IgnoreDeadline
VARIABLES phase, edited, now, due, count, running, observed, evidence

vars == <<phase, edited, now, due, count, running, observed, evidence>>
Phases == {"active", "paused", "cancelled", "done"}
Receipts == {"old claim", "old skip", "ghost claim", "lost skip", "past deadline",
             "refused edit", "refused close", "wrote skip", "write failure", "retired"}
Limit == 2
Deadline == 3
Init ==
    /\ phase = "active" /\ edited = FALSE /\ now = 0 /\ due = 0 /\ count = 0
    /\ running = FALSE /\ observed = "none" /\ evidence = {}

TypeOK ==
    /\ phase \in Phases /\ {edited, running} \subseteq BOOLEAN
    /\ now \in 0..3 /\ due \in 0..4 /\ count \in 0..3
    /\ observed \in {"none", "original", "edited"}
    /\ evidence \subseteq Receipts

StepClock == now < Deadline /\ now' = now + 1
             /\ UNCHANGED <<phase, edited, due, count, running, observed, evidence>>
Edit == phase = "active" /\ ~edited /\ edited' = TRUE /\ due' = 2
        /\ UNCHANGED <<phase, now, count, running, observed, evidence>>
Close == phase = "active" /\ phase' \in {"paused", "cancelled"}
         /\ UNCHANGED <<edited, now, due, count, running, observed, evidence>>
Read(manual) ==
    /\ phase = "active" /\ observed = "none" /\ ~running /\ (manual \/ due <= now)
    /\ observed' = IF edited THEN "edited" ELSE "original"
    /\ UNCHANGED <<phase, edited, now, due, count, running, evidence>>

Old == observed = "original" /\ edited
Claimable == observed # "none" /\ phase = "active" /\ count < 3
Bounds == count < Limit /\ now < Deadline

Claim ==
    /\ Claimable /\ (StaleClaim \/ ~Old)
    /\ (IgnoreLimit \/ count < Limit) /\ (IgnoreDeadline \/ now < Deadline)
    /\ count' = count + 1 /\ running' = TRUE /\ observed' = "none" /\ due' = now + 1
    /\ phase' = IF count' = Limit /\ ~IgnoreLimit THEN "done" ELSE phase
    /\ evidence' = evidence \cup (IF Old THEN {"old claim"} ELSE {})
                             \cup (IF now >= Deadline THEN {"past deadline"} ELSE {})
    /\ UNCHANGED <<edited, now>>

Skip ==
    /\ Claimable /\ Bounds /\ (StaleSkip \/ ~Old)
    /\ due' = now + 1 /\ observed' = "none"
    /\ evidence' = evidence \cup {"wrote skip"} \cup (IF Old THEN {"old skip"} ELSE {})
    /\ UNCHANGED <<phase, edited, now, count, running>>

FailWrite ==
    /\ Claimable /\ Bounds /\ ~Old /\ observed' = "none"
    /\ \/ /\ due' = due
          /\ evidence' = evidence \cup {"write failure"}
                                  \cup (IF SplitClaim THEN {"ghost claim"} ELSE {})
       \/ /\ due' = IF SplitSkip THEN now + 1 ELSE due
          /\ evidence' = evidence \cup {"write failure"}
                                  \cup (IF SplitSkip /\ due # due' THEN {"lost skip"} ELSE {})
    /\ UNCHANGED <<phase, edited, now, count, running>>

Refuse ==
    /\ observed # "none" /\ (Old \/ phase # "active") /\ observed' = "none"
    /\ evidence' = evidence \cup (IF phase = "active" THEN {"refused edit"} ELSE {"refused close"})
    /\ UNCHANGED <<phase, edited, now, due, count, running>>

Retire ==
    /\ phase = "active" /\ ~Bounds /\ phase' = "done"
    /\ evidence' = evidence \cup {"retired"}
    /\ UNCHANGED <<edited, now, due, count, running, observed>>

Finish ==
    /\ running /\ running' = FALSE
    /\ UNCHANGED <<phase, edited, now, due, count, observed, evidence>>

Next == StepClock \/ Edit \/ Close \/ Read(FALSE) \/ Read(TRUE)
        \/ Claim \/ Skip \/ FailWrite \/ Refuse \/ Retire \/ Finish
Spec == Init /\ [][Next]_vars

ClaimOwnsObservedSchedule == "old claim" \notin evidence
SkipOwnsObservedSchedule == "old skip" \notin evidence
NoClaimOnFailedAdvance == "ghost claim" \notin evidence
NoAdvanceOnFailedSkipReceipt == "lost skip" \notin evidence
RespectsRunLimit == count <= Limit
RespectsDeadline == "past deadline" \notin evidence

NeverRunNowBeforeDue == ~(count > 0 /\ edited /\ now = 0)
NeverEditRefused == "refused edit" \notin evidence
NeverCloseRefused == "refused close" \notin evidence
NeverSkipThenFire == ~("wrote skip" \in evidence /\ count > 0)
NeverFailureThenFire == ~("write failure" \in evidence /\ count > 0)
NeverLastFireStillRunning == ~(phase = "done" /\ count = Limit /\ running)
NeverExpiredWithoutFire == ~("retired" \in evidence /\ count = 0)
====
