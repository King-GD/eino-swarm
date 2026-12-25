------------------------------- MODULE SideChat -------------------------------
EXTENDS Naturals, Sequences, FiniteSets

(* A request can settle after cancellation or after the panel is hidden. Its
   identity is never reused within this bound. Task steps represent legitimate
   main progress and answers independently of the side request's outcomes.
   Closing or switching conversations hides a panel; it does not discard that
   conversation's saved side-chat history. *)
CONSTANTS
    UseMainSend,
    RebindContext,
    SkipReplyOwner,
    EnableSideTools,
    HoldMainDuringModel,
    DiscardOnHide

Threads == {"a", "b"}
NoThread == "none"
Requests == 1..2
NoRequest == 0
TaskPhases == {"running", "paused", "done"}
RequestPhases == {"unused", "sent", "model", "ok", "failed"}
MainState == [phase: TaskPhases, seq: 0..2, queued: BOOLEAN]

VARIABLES selected, panel, opened, saved, active, answers, failure, req, main,
          mainChangedBySide, staleApplied, toolsExposed, lateDropped, lostSaved

vars == <<selected, panel, opened, saved, active, answers, failure, req, main,
          mainChangedBySide, staleApplied, toolsExposed, lateDropped, lostSaved>>
mainVars == <<main, mainChangedBySide>>
ui == <<selected, panel, opened, saved, active, answers, failure>>

Init ==
    /\ selected = "a"
    /\ panel = FALSE /\ opened = [thread \in Threads |-> FALSE]
    /\ saved = [thread \in Threads |-> <<>>]
    /\ active = NoRequest /\ answers = <<>> /\ failure = NoRequest
    /\ req = [id \in Requests |-> [thread |-> NoThread, contextThread |-> NoThread,
                                  phase |-> "unused", mainAtModel |-> "running",
                                  progressed |-> FALSE, afterError |-> FALSE]]
    /\ main = [thread \in Threads |-> [phase |-> "running", seq |-> 0, queued |-> FALSE]]
    /\ mainChangedBySide = FALSE /\ staleApplied = FALSE
    /\ toolsExposed = FALSE /\ lateDropped = FALSE /\ lostSaved = FALSE

AdvanceMain(thread) ==
    /\ main[thread].phase # "done"
    /\ (~HoldMainDuringModel
        \/ ~\E id \in Requests : req[id].thread = thread /\ req[id].phase = "model")
    /\ main' = [main EXCEPT
                    ![thread].phase = IF @ = "running" THEN "paused" ELSE "done",
                    ![thread].seq = @ + 1]
    /\ UNCHANGED <<ui, req, mainChangedBySide, staleApplied, toolsExposed, lateDropped, lostSaved>>

Open ==
    /\ ~panel
    /\ panel' = TRUE
    /\ opened' = [opened EXCEPT ![selected] = TRUE]
    /\ answers' = saved[selected]
    /\ UNCHANGED <<selected, saved, active, failure, req, mainVars,
                   staleApplied, toolsExposed, lateDropped, lostSaved>>

Close ==
    /\ panel
    /\ panel' = FALSE
    /\ opened' = [opened EXCEPT ![selected] = FALSE]
    /\ saved' = IF DiscardOnHide THEN [t \in Threads |-> <<>>] ELSE saved
    /\ answers' = <<>>
    /\ lostSaved' = (lostSaved \/ (DiscardOnHide /\ \E t \in Threads : saved[t] # <<>>))
    /\ UNCHANGED <<selected, active, failure, req, mainVars, staleApplied, toolsExposed, lateDropped>>

Navigate(thread) ==
    /\ thread # selected
    /\ selected' = thread
    /\ panel' = opened[thread]
    /\ answers' = IF opened[thread] THEN saved[thread] ELSE <<>>
    /\ failure' = NoRequest
    /\ saved' = IF DiscardOnHide THEN [t \in Threads |-> <<>>] ELSE saved
    /\ opened' = IF DiscardOnHide THEN [t \in Threads |-> FALSE] ELSE opened
    /\ lostSaved' = (lostSaved \/ (DiscardOnHide /\ \E t \in Threads : saved[t] # <<>>))
    /\ UNCHANGED <<active, req, mainVars, staleApplied, toolsExposed, lateDropped>>

Cancel ==
    /\ active # NoRequest
    /\ active' = NoRequest
    /\ UNCHANGED <<selected, panel, opened, saved, answers, failure, req, mainVars,
                   staleApplied, toolsExposed, lateDropped, lostSaved>>

Send(id) ==
    /\ panel /\ active = NoRequest /\ req[id].phase = "unused"
    /\ active' = id /\ failure' = NoRequest
    /\ req' = [req EXCEPT ![id] = [thread |-> selected, contextThread |-> NoThread,
                                    phase |-> "sent", mainAtModel |-> "running",
                                    progressed |-> FALSE, afterError |-> failure # NoRequest]]
    /\ main' = IF UseMainSend
               THEN [main EXCEPT ![selected].queued = TRUE] ELSE main
    /\ mainChangedBySide' = (mainChangedBySide \/ main' # main)
    /\ UNCHANGED <<selected, panel, opened, saved, answers, staleApplied, toolsExposed, lateDropped, lostSaved>>

(* Read after dispatch, when navigation may already have happened. Data is
   indexed by the route's captured thread. No worker tool surface is installed.
   A read-only search of this task and a read of a recorded skill are not that
   surface: EnableSideTools remains the fault of installing action tools. *)
BeginModel(id) ==
    /\ req[id].phase = "sent"
    /\ req' = [req EXCEPT ![id].phase = "model",
                ![id].contextThread = IF RebindContext THEN selected ELSE req[id].thread,
                ![id].mainAtModel = main[req[id].thread].phase]
    /\ toolsExposed' = (toolsExposed \/ EnableSideTools)
    /\ UNCHANGED <<ui, mainVars, staleApplied, lateDropped, lostSaved>>

Owner(id) == panel /\ active = id /\ selected = req[id].thread

Settle(id, ok) ==
    /\ (req[id].phase = "model" \/ (~ok /\ req[id].phase = "sent"))
    /\ req' = [req EXCEPT ![id].phase = IF ok THEN "ok" ELSE "failed",
                ![id].progressed = (req[id].phase = "model" /\ main[req[id].thread].phase # req[id].mainAtModel)]
    /\ LET live == active = id
           apply == (live /\ (Owner(id) \/ SkipReplyOwner))
           keep == live /\ ok
       IN /\ active' = IF live THEN NoRequest ELSE active
          /\ saved' = IF keep THEN [saved EXCEPT ![req[id].thread] = Append(@, id)] ELSE saved
          /\ answers' = IF apply /\ ok THEN Append(answers, id)
                        ELSE IF keep /\ panel /\ selected = req[id].thread THEN Append(saved[req[id].thread], id)
                        ELSE answers
          /\ failure' = IF apply /\ ~ok THEN id ELSE failure
          /\ staleApplied' = (staleApplied \/ (apply /\ ~Owner(id)))
    /\ lateDropped' = (lateDropped \/ (~Owner(id) /\ active # NoRequest /\ active # id))
    /\ UNCHANGED <<selected, panel, opened, mainVars, toolsExposed, lostSaved>>

Next ==
    \/ Open \/ Close \/ Cancel
    \/ \E thread \in Threads : Navigate(thread) \/ AdvanceMain(thread)
    \/ \E id \in Requests : Send(id) \/ BeginModel(id)
                            \/ Settle(id, TRUE) \/ Settle(id, FALSE)

Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ selected \in Threads /\ panel \in BOOLEAN
    /\ opened \in [Threads -> BOOLEAN]
    /\ saved \in [Threads -> Seq(Requests)]
    /\ \A thread \in Threads : Len(saved[thread]) <= Cardinality(Requests)
    /\ active \in Requests \cup {NoRequest} /\ failure \in Requests \cup {NoRequest}
    /\ answers \in Seq(Requests) /\ Len(answers) <= Cardinality(Requests)
    /\ req \in [Requests -> [thread: Threads \cup {NoThread}, contextThread: Threads \cup {NoThread},
                             phase: RequestPhases, mainAtModel: TaskPhases,
                             progressed: BOOLEAN, afterError: BOOLEAN]]
    /\ main \in [Threads -> MainState]
    /\ mainChangedBySide \in BOOLEAN /\ staleApplied \in BOOLEAN
    /\ toolsExposed \in BOOLEAN /\ lateDropped \in BOOLEAN /\ lostSaved \in BOOLEAN

SideLeavesMainUntouched == ~mainChangedBySide
ModelReadsBoundThread == \A id \in Requests :
    (req[id].phase \in {"model", "ok"} \/ req[id].contextThread # NoThread) =>
        req[id].thread = req[id].contextThread
ReplyMatchesActiveOwner == ~staleApplied
SideHasNoTools == ~toolsExposed
MainCanAdvanceWhileSideWaits == \A id \in Requests :
    LET thread == req[id].thread
    IN IF req[id].phase = "model" THEN
           main[thread].phase # "done" => ENABLED AdvanceMain(thread)
       ELSE TRUE
SavedHistorySurvivesHide == ~lostSaved

NeverAnswerAcrossMainProgress ==
    ~(\E i \in DOMAIN answers : req[answers[i]].progressed)
NeverTwoSideAnswers == \A thread \in Threads : Len(saved[thread]) < 2
NeverLateReplyWithNewRequest == ~lateDropped
NeverRecoverAfterSideFailure ==
    ~(\E thread \in Threads : \E i \in DOMAIN saved[thread] : req[saved[thread][i]].afterError)

=============================================================================
