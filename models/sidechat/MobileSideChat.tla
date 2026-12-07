-------------------------- MODULE MobileSideChat --------------------------
EXTENDS Naturals, FiniteSets

(* Each logical request has a separate record even after cancellation. A frame
   already emitted by the PC can arrive later than a replacement link or visit.
   The desktop model separately checks engine task and tool isolation.
   A stopped job has lost permission to publish. The model does not count
   the time it takes for the cancelled provider call and pump to unwind. *)
CONSTANTS SkipAdmission, AllowOverlapping, IgnoreCancelOwner, KeepRetiredJob,
          ApplyStaleFrame, IgnoreFrameLink, CommitDelta, CommitError, ReplayOnReconnect,
          SkipFreshMeta, KeepOldLibraryHistory

Links == 1..2
Visits == 1..2
Libraries == 1..2
Threads == {"a", "b"}
Requests == 1..2
WireIDs == 1..2
None == 0
Results == {"succeeded", "failed"}
Phases == {"unused", "running", "stopped"} \cup Results
Job == [link: Links, visit: Visits, thread: Threads, library: Libraries, wire: WireIDs, phase: Phases,
        delta: BOOLEAN, done: BOOLEAN, afterFailure: BOOLEAN]

VARIABLES link, connected, visit, thread, panel, freshMeta, library, active, jobs, retired, partial,
          history, unauthorized, foreignCancel, staleApplied, replayed,
          reconnectKeptHistory, silentDeadlineReached, lateDropped, failure, crossLibrarySend

vars == <<link, connected, visit, thread, panel, freshMeta, library, active, jobs, retired, partial,
          history, unauthorized, foreignCancel, staleApplied, replayed,
          reconnectKeptHistory, silentDeadlineReached, lateDropped, failure, crossLibrarySend>>
scope == <<link, connected, visit, thread, panel, retired, freshMeta, library>>
client == <<active, partial, history>>
checks == <<unauthorized, foreignCancel, staleApplied, replayed, reconnectKeptHistory, silentDeadlineReached, lateDropped, failure, crossLibrarySend>>

Init ==
    /\ link = 1 /\ connected = TRUE /\ visit = 1 /\ thread = "a" /\ panel = TRUE
    /\ active = None /\ partial = None /\ history = {} /\ retired = {}
    /\ freshMeta = TRUE /\ library = 1
    /\ jobs = [id \in Requests |-> [link |-> 1, visit |-> 1, thread |-> "a",
                                      library |-> 1, wire |-> 1, phase |-> "unused", delta |-> FALSE, done |-> FALSE, afterFailure |-> FALSE]]
    /\ unauthorized = FALSE /\ foreignCancel = FALSE /\ staleApplied = FALSE
    /\ replayed = FALSE /\ reconnectKeptHistory = FALSE /\ silentDeadlineReached = FALSE
    /\ lateDropped = FALSE /\ failure = None /\ crossLibrarySend = FALSE

Start(id, wire, allowed) ==
    /\ connected /\ panel /\ active = None /\ jobs[id].phase = "unused"
    /\ (AllowOverlapping \/ ~\E r \in Requests : jobs[r].link = link /\ jobs[r].phase = "running")
    /\ ~\E r \in Requests : jobs[r].link = link /\ jobs[r].phase # "unused" /\ jobs[r].wire = wire
    /\ (allowed \/ SkipAdmission) /\ (freshMeta \/ SkipFreshMeta)
    /\ active' = id
    /\ jobs' = [jobs EXCEPT ![id] = [link |-> link, visit |-> visit, thread |-> thread,
                                      library |-> library, wire |-> wire, phase |-> "running", delta |-> FALSE, done |-> FALSE,
                                      afterFailure |-> IF failure = None THEN FALSE
                                                       ELSE jobs[failure].visit = visit /\ jobs[failure].thread = thread
                                                            /\ jobs[failure].library = library]]
    /\ unauthorized' = (unauthorized \/ ~allowed)
    /\ crossLibrarySend' = (crossLibrarySend \/ \E old \in history : jobs[old].library # library)
    /\ UNCHANGED <<scope, partial, history, foreignCancel, staleApplied,
                   replayed, reconnectKeptHistory, silentDeadlineReached, lateDropped, failure>>

SwitchTask(target) ==
    /\ visit < 2 /\ target # thread
    /\ visit' = visit + 1 /\ thread' = target /\ panel' = FALSE
    /\ active' = None /\ partial' = None /\ history' = {}
    /\ UNCHANGED <<link, connected, jobs, retired, freshMeta, library, checks>>

Close ==
    /\ panel /\ visit < 2
    /\ panel' = FALSE /\ visit' = visit + 1
    /\ active' = None /\ partial' = None /\ history' = {}
    /\ UNCHANGED <<link, connected, thread, jobs, retired, freshMeta, library, checks>>

Open ==
    /\ ~panel /\ panel' = TRUE
    /\ UNCHANGED <<link, connected, visit, thread, client, jobs, retired, freshMeta, library, checks>>

LocalCancel ==
    /\ active # None /\ active' = None /\ partial' = None
    /\ UNCHANGED <<scope, history, jobs, checks>>

(* An RPC received on a link can name the wrong thread or another request.
   The authenticated transport establishes fromLink, not the request body. *)
HostCancel(id, fromLink, fromThread, wire) ==
    /\ jobs[id].phase = "running"
    /\ LET matching == jobs[id].link = fromLink /\ jobs[id].thread = fromThread /\ jobs[id].wire = wire
       IN /\ (matching \/ IgnoreCancelOwner)
          /\ jobs' = [jobs EXCEPT ![id].phase = "stopped"]
          /\ foreignCancel' = (foreignCancel \/ ~matching)
    /\ UNCHANGED <<scope, client, unauthorized, staleApplied, replayed, reconnectKeptHistory, silentDeadlineReached, lateDropped, failure, crossLibrarySend>>

EmitDelta(id) ==
    /\ jobs[id].phase = "running" /\ ~jobs[id].delta
    /\ jobs' = [jobs EXCEPT ![id].delta = TRUE]
    /\ UNCHANGED <<scope, client, checks>>

EmitDone(id, result) ==
    /\ jobs[id].phase = "running"
    /\ jobs' = [jobs EXCEPT ![id].phase = result, ![id].done = TRUE]
    /\ UNCHANGED <<scope, client, checks>>

Owner(id) ==
    connected /\ panel /\ active = id /\ jobs[id].link = link
    /\ jobs[id].visit = visit /\ jobs[id].thread = thread

(* Wire identifiers can repeat on a replacement link. Only its own pending
   wait may consume a matching frame. *)
PendingOwner(id) ==
    /\ connected /\ panel /\ active # None
    /\ IF active = None THEN FALSE ELSE jobs[active].wire = jobs[id].wire
    /\ (jobs[id].link = link \/ IgnoreFrameLink)
    /\ jobs[id].visit = visit /\ jobs[id].thread = thread

Receive(id, final) ==
    /\ (IF final THEN jobs[id].done ELSE jobs[id].delta)
    /\ LET apply == PendingOwner(id) \/ ApplyStaleFrame
       IN /\ active' = IF apply /\ final THEN None ELSE active
          /\ partial' = IF apply THEN IF final THEN None ELSE id ELSE partial
          /\ history' = IF apply /\ (IF final THEN jobs[id].phase = "succeeded" \/ CommitError ELSE CommitDelta) THEN history \cup {id} ELSE history
          /\ staleApplied' = (staleApplied \/ (apply /\ ~Owner(id)))
          /\ lateDropped' = (lateDropped \/ (~apply /\ active # None /\ jobs[id].link # link))
          /\ failure' = IF apply /\ final /\ jobs[id].phase = "failed" THEN id ELSE failure
    /\ jobs' = IF final THEN [jobs EXCEPT ![id].done = FALSE]
                       ELSE [jobs EXCEPT ![id].delta = FALSE]
    /\ UNCHANGED <<scope, unauthorized, foreignCancel, replayed, reconnectKeptHistory, silentDeadlineReached, crossLibrarySend>>

(* A phone socket can disappear before the relay tells the PC. The phone
   immediately discards request ownership. The PC still has the timed engine
   context until it observes link retirement or its provider deadline. *)
Disconnect ==
    /\ connected /\ connected' = FALSE /\ active' = None /\ partial' = None
    /\ UNCHANGED <<link, visit, thread, panel, history, jobs, retired, freshMeta, library, checks>>

SilentDeadline(id) ==
    /\ ~connected /\ jobs[id].phase = "running" /\ jobs[id].link = link
    /\ jobs' = [jobs EXCEPT ![id].phase = "stopped"]
    /\ silentDeadlineReached' = TRUE
    /\ UNCHANGED <<scope, client, unauthorized, foreignCancel, staleApplied,
                   replayed, reconnectKeptHistory, lateDropped, failure, crossLibrarySend>>

Reconnect(nextLibrary) ==
    /\ ~connected /\ link < 2 /\ link' = link + 1 /\ connected' = TRUE
    /\ freshMeta' = FALSE /\ library' = nextLibrary
    /\ retired' = retired \cup {link}
    /\ jobs' = [r \in Requests |->
          IF ~KeepRetiredJob /\ jobs[r].link = link /\ jobs[r].phase = "running"
          THEN [jobs[r] EXCEPT !.phase = "stopped"] ELSE jobs[r]]
    /\ replayed' = (replayed \/ (ReplayOnReconnect /\
         \E id \in Requests : jobs[id].link = link /\ jobs[id].phase \in {"running", "stopped"}))
    /\ UNCHANGED <<visit, thread, panel, client, unauthorized, foreignCancel, staleApplied,
                   reconnectKeptHistory, silentDeadlineReached, lateDropped, failure, crossLibrarySend>>

(* The new link may connect after the PC restored a different task library.
   A fresh metadata acknowledgement allows history reuse only at the same
   generation. Library 1 is the original and there is only one reconnect. *)
ConfirmMeta ==
    /\ connected /\ ~freshMeta
    /\ freshMeta' = TRUE
    /\ panel' = IF library = 1 \/ KeepOldLibraryHistory THEN panel ELSE FALSE
    /\ history' = IF library = 1 \/ KeepOldLibraryHistory THEN history ELSE {}
    /\ reconnectKeptHistory' = (reconnectKeptHistory \/ (library = 1 /\ history # {}))
    /\ UNCHANGED <<link, connected, visit, thread, library, active, jobs, retired, partial,
                   unauthorized, foreignCancel, staleApplied, replayed, silentDeadlineReached,
                   lateDropped, failure, crossLibrarySend>>

Next ==
    \/ Open \/ Close \/ LocalCancel \/ Disconnect \/ ConfirmMeta
    \/ \E l \in Libraries : Reconnect(l)
    \/ \E t \in Threads : SwitchTask(t)
    \/ \E id \in Requests :
          \/ \E allowed \in BOOLEAN, wire \in WireIDs : Start(id, wire, allowed)
          \/ \E l \in Links, t \in Threads, wire \in WireIDs : HostCancel(id, l, t, wire)
          \/ EmitDelta(id) \/ SilentDeadline(id)
          \/ \E result \in Results : EmitDone(id, result)
          \/ Receive(id, FALSE) \/ Receive(id, TRUE)

Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ link \in Links /\ connected \in BOOLEAN /\ visit \in Visits
    /\ thread \in Threads /\ panel \in BOOLEAN /\ jobs \in [Requests -> Job]
    /\ retired \subseteq Links /\ freshMeta \in BOOLEAN /\ library \in Libraries
    /\ active \in Requests \cup {None} /\ partial \in Requests \cup {None}
    /\ history \subseteq Requests
    /\ unauthorized \in BOOLEAN /\ foreignCancel \in BOOLEAN /\ staleApplied \in BOOLEAN
    /\ replayed \in BOOLEAN /\ reconnectKeptHistory \in BOOLEAN /\ silentDeadlineReached \in BOOLEAN
    /\ lateDropped \in BOOLEAN /\ failure \in Requests \cup {None} /\ crossLibrarySend \in BOOLEAN

AuthorizedStart == ~unauthorized
OneJobPerLink ==
    \A l \in Links : Cardinality({id \in Requests : jobs[id].link = l /\ jobs[id].phase = "running"}) <= 1
CancelMatchesLinkAndThread == ~foreignCancel
RetiredLinkHasNoJob ==
    \A id \in Requests : jobs[id].phase = "running" => jobs[id].link \notin retired
CurrentRequestOwnsFrames == ~staleApplied
HistoryRequiresTerminal ==
    \A id \in history : jobs[id].phase = "succeeded" /\ ~jobs[id].done
NoReconnectReplay == ~replayed
HistoryStaysInLibrary == ~crossLibrarySend
NeverRetainHistoryAcrossReconnect == ~reconnectKeptHistory
NeverShowDelta == partial = None
NeverReachSilentDeadline == ~silentDeadlineReached
NeverDropLateFrameOnNewLink == ~lateDropped
NeverCompleteAfterError == ~\E id \in history : jobs[id].afterFailure
NeverFollowUpAfterReconnect == ~(connected /\ link = 2 /\ active # None)
=============================================================================
