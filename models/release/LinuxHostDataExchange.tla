-------------------------- MODULE LinuxHostDataExchange --------------------------

(* One durable trial record identifies both trees before any directory move.
   Layout is <<live, sibling, spare>>. Only one rename can be unsynced.
   Boot chooses the original for any uncommitted trial. *)
CONSTANTS OpenBeforeSync, MoveBeforeJournal, RestoreCommitted
VARIABLES disk, visible, journal, goal, engine, powered

vars == <<disk, visible, journal, goal, engine, powered>>
Original == <<"old", "new", "empty">>
Candidate == <<"new", "old", "empty">>
Layouts == {Original, Candidate, <<"empty", "new", "old">>,
            <<"new", "empty", "old">>, <<"empty", "old", "new">>,
            <<"old", "empty", "new">>}

Init ==
    /\ disk = Original /\ visible = Original /\ journal = "none"
    /\ goal = "old" /\ engine = "none" /\ powered = TRUE

Prepare ==
    /\ powered /\ journal = "none"
    /\ journal' = "trial" /\ goal' = "new"
    /\ UNCHANGED <<disk, visible, engine, powered>>

Move ==
    /\ powered /\ engine = "none" /\ visible = disk
    /\ (journal = "trial" \/ (journal = "none" /\ MoveBeforeJournal) \/
        (journal = "committed" /\ RestoreCommitted))
    /\ LET l == disk[1] s == disk[2] p == disk[3]
            wanted == IF journal = "none" THEN "new" ELSE goal IN
       /\ (l # wanted \/ p # "empty")
       /\ CASE p = "empty" /\ l # wanted -> visible' = <<"empty", s, l>>
              [] l = "empty" /\ p = wanted -> visible' = <<p, s, "empty">>
              [] l = "empty" /\ p # wanted -> visible' = <<s, "empty", p>>
              [] s = "empty" /\ l = wanted -> visible' = <<l, p, "empty">>
              [] s = "empty" /\ l # wanted -> visible' = <<"empty", l, p>>
    /\ UNCHANGED <<disk, journal, goal, engine, powered>>

Sync ==
    /\ powered /\ disk # visible /\ disk' = visible
    /\ UNCHANGED <<visible, journal, goal, engine, powered>>

Start ==
    /\ powered /\ journal # "none" /\ engine = "none"
    /\ visible[1] = goal /\ (visible[3] = "empty" \/ OpenBeforeSync)
    /\ (visible = disk \/ OpenBeforeSync)
    /\ engine' = goal
    /\ UNCHANGED <<disk, visible, journal, goal, powered>>

Accept ==
    /\ powered /\ journal = "trial" /\ engine = "new" /\ disk = Candidate
    /\ journal' = "committed"
    /\ UNCHANGED <<disk, visible, goal, engine, powered>>

Reject ==
    /\ powered /\ journal = "trial" /\ goal = "new"
    /\ goal' = "old" /\ engine' = "none"
    /\ UNCHANGED <<disk, visible, journal, powered>>

Crash ==
    /\ powered /\ powered' = FALSE /\ engine' = "none"
    /\ disk' \in {disk, visible} /\ visible' = disk'
    /\ UNCHANGED <<journal, goal>>

Boot ==
    /\ ~powered /\ powered' = TRUE
    /\ goal' = IF journal = "committed" /\ ~RestoreCommitted THEN "new" ELSE "old"
    /\ UNCHANGED <<disk, visible, journal, engine>>

Next == Prepare \/ Move \/ Sync \/ Start \/ Accept \/ Reject \/ Crash \/ Boot
Spec == Init /\ [][Next]_vars

TypeOK == /\ disk \in Layouts /\ visible \in Layouts
          /\ journal \in {"none", "trial", "committed"} /\ goal \in {"old", "new"}
          /\ engine \in {"none", "old", "new"} /\ powered \in BOOLEAN
TrialBeforeRename == journal = "none" => (disk = Original /\ visible = Original)
EngineUsesSyncedLayout == engine # "none" =>
    (disk = visible /\ disk = (IF engine = "old" THEN Original ELSE Candidate))
CommittedCandidate == journal = "committed" => (disk = Candidate /\ visible = Candidate)
NeverMissingLive == powered \/ visible[1] # "empty"
NeverRestoredOriginal == ~(journal = "trial" /\ engine = "old" /\ disk = Original)
NeverBootedCommitted == ~(journal = "committed" /\ engine = "none" /\ powered)

=============================================================================
