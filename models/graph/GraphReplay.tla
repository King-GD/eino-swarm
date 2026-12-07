----------------------------- MODULE GraphReplay -----------------------------
(* Replay supports local extraction, advanced semantic enrichment, and
   basic semantic enrichment. Basic enrichment first publishes subjects
   and then independently records relationships for the same source.
   Empty or legacy model-walker modes are out of the protocol.
   Two independent model runs replay source turns under one extraction turn.
   Both runs can emit the same raw tool call ID. This model fixes that raw ID
   and varies the source and body, so it can also exercise a retry in one run.
   Admission is shared by append and replace. A currently pending human ask
   retains its answer slot, and neither a busy nor a planning conversation
   loses the committed graph on a refused request. A clear confirmed for one
   graph owner cannot clear another after a project move. *)

CONSTANTS IgnoreSourceRound, AcceptChangedBody, ExtractAnswersAsk,
          ClearBeforeAdmission, ClearInPlanning, IgnoreConfirmedOwner, LocalCallsModel,
          DelayBasicSubjects, ShareBasicStageReceipt, BasicRelationsBeforeSubjects,
          ShareBasicWithAdvanced

Sources == {"first", "second"}
Bodies == {"x", "y"}
NoBody == "none"
Owners == {"conversation", "project"}
ModelModes == {"semantic", "semantic_basic"}
Modes == {"local"} \cup ModelModes
Empty == "empty"
BasicBody == {"x", Empty}
NoSource == "none"
BasicReceipt == [subjects: BasicBody \cup {NoBody}, relations: BasicBody \cup {NoBody}]

VARIABLES receipts, source, body, prior, outcome, phase, ask, graphPresent,
          rejected, owner, authorized, mode, modelCalled, basic

vars == <<receipts, source, body, prior, outcome, phase, ask, graphPresent,
          rejected, owner, authorized, mode, modelCalled, basic>>

Init ==
    /\ receipts = [s \in Sources |-> NoBody]
    /\ source = "first" /\ body = "x" /\ prior = NoBody /\ outcome = "none"
    /\ phase = "idle" /\ ask = "none" /\ graphPresent = TRUE /\ rejected = FALSE
    /\ owner = "conversation" /\ authorized = FALSE
    /\ mode = "local" /\ modelCalled = FALSE
    /\ basic = [receipts |-> [s \in Sources |-> [subjects |-> NoBody, relations |-> NoBody]],
                visible |-> {}, active |-> NoSource, completed |-> NoSource,
                failed |-> {}, resumed |-> {}]

Move ==
    /\ phase = "idle" /\ owner = "conversation" /\ owner' = "project"
    /\ UNCHANGED <<receipts, source, body, prior, outcome, phase, ask,
                  graphPresent, rejected, authorized, mode, modelCalled, basic>>

WaitForHuman ==
    /\ phase = "idle"
    /\ phase' = "busy" /\ ask' = "pending"
    /\ UNCHANGED <<receipts, source, body, prior, outcome, graphPresent, rejected, owner, authorized, mode, modelCalled, basic>>

Plan ==
    /\ phase = "idle" /\ phase' = "planning"
    /\ UNCHANGED <<receipts, source, body, prior, outcome, ask, graphPresent, rejected, owner, authorized, mode, modelCalled, basic>>

Extract(replace, expectedOwner, requestedMode) ==
    /\ (requestedMode # "semantic_basic" \/ ~replace)
    /\ CASE phase = "idle" ->
             /\ IF replace /\ expectedOwner # owner /\ ~IgnoreConfirmedOwner
                THEN /\ rejected' = TRUE /\ UNCHANGED <<phase, graphPresent, authorized>>
                ELSE /\ phase' = "extracting" /\ graphPresent' = ~replace
                     /\ authorized' = (expectedOwner = owner) /\ rejected' = FALSE
             /\ UNCHANGED ask
         [] phase = "busy" ->
             /\ ask' = IF ExtractAnswersAsk THEN "consumed-by-extraction" ELSE ask
             /\ graphPresent' = (graphPresent /\ ~(ClearBeforeAdmission /\ replace))
             /\ rejected' = ~ExtractAnswersAsk
             /\ UNCHANGED <<phase, authorized>>
         [] phase = "planning" ->
             /\ graphPresent' = (graphPresent /\ ~(ClearInPlanning /\ replace))
             /\ rejected' = ~ClearInPlanning
             /\ UNCHANGED <<phase, ask, authorized>>
         [] OTHER -> FALSE
    /\ UNCHANGED <<receipts, source, body, prior, outcome, owner, basic>>
    /\ mode' = IF phase' = "extracting" THEN requestedMode ELSE mode
    /\ modelCalled' = IF phase' = "extracting" THEN FALSE ELSE modelCalled

Attempt(s, b) ==
    LET effective == CASE IgnoreSourceRound /\ receipts[s] = NoBody ->
                           receipts[CHOOSE other \in Sources : other # s]
                       [] ShareBasicWithAdvanced /\ mode = "semantic" /\ receipts[s] = NoBody ->
                           basic.receipts[s].relations
                       [] OTHER -> receipts[s]
    IN /\ phase = "extracting" /\ mode # "semantic_basic"
       /\ source' = s /\ body' = b /\ prior' = receipts[s]
       /\ CASE effective = NoBody ->
                 /\ receipts' = [receipts EXCEPT ![s] = b] /\ outcome' = "committed"
            [] effective = b \/ AcceptChangedBody ->
                 /\ UNCHANGED receipts /\ outcome' = "replayed"
            [] OTHER -> /\ UNCHANGED receipts /\ outcome' = "refused"
       /\ UNCHANGED <<phase, ask, graphPresent, rejected, owner, authorized, mode, modelCalled, basic>>

CallModel ==
    /\ phase = "extracting" /\ (mode \in ModelModes \/ LocalCallsModel)
    /\ modelCalled' = TRUE
    /\ UNCHANGED <<receipts, source, body, prior, outcome, phase, ask, graphPresent,
                  rejected, owner, authorized, mode, basic>>

BasicJob == phase = "extracting" /\ mode = "semantic_basic"

SaveBasicSubjects(s, b) ==
    /\ BasicJob /\ basic.active = NoSource
    /\ basic.receipts[s].subjects = NoBody
    /\ basic' = [basic EXCEPT !.receipts[s].subjects = b,
                             !.active = s,
                             !.visible = IF b = Empty \/ DelayBasicSubjects THEN @ ELSE @ \cup {s}]
    /\ UNCHANGED <<receipts, source, body, prior, outcome, phase, ask, graphPresent,
                  rejected, owner, authorized, mode, modelCalled>>

ReadBasicSubjects(s) ==
    /\ BasicJob /\ basic.active = NoSource
    /\ basic.receipts[s].subjects # NoBody /\ basic.receipts[s].relations = NoBody
    /\ basic' = [basic EXCEPT !.active = s,
                             !.resumed = IF s \in basic.failed THEN @ \cup {s} ELSE @]
    /\ UNCHANGED <<receipts, source, body, prior, outcome, phase, ask, graphPresent,
                  rejected, owner, authorized, mode, modelCalled>>

SaveBasicRelations(s, b) ==
    /\ BasicJob /\ (basic.active = s \/ BasicRelationsBeforeSubjects)
    /\ basic.receipts[s].relations = NoBody
    /\ (basic.receipts[s].subjects # Empty \/ b = Empty)
    /\ basic' = [basic EXCEPT !.receipts[s].relations = IF ShareBasicStageReceipt THEN @ ELSE b,
                             !.active = NoSource, !.completed = s,
                             !.visible = IF basic.receipts[s].subjects = "x" THEN @ \cup {s} ELSE @]
    /\ UNCHANGED <<receipts, source, body, prior, outcome, phase, ask, graphPresent,
                  rejected, owner, authorized, mode, modelCalled>>

FailBasicRelations ==
    /\ BasicJob /\ basic.active # NoSource
    /\ phase' = "idle"
    /\ basic' = [basic EXCEPT !.failed = @ \cup {basic.active}, !.active = NoSource]
    /\ UNCHANGED <<receipts, source, body, prior, outcome, ask, graphPresent,
                  rejected, owner, authorized, mode, modelCalled>>

FinishBasic ==
    /\ BasicJob /\ basic.active = NoSource
    /\ phase' = "idle"
    /\ UNCHANGED <<receipts, source, body, prior, outcome, ask, graphPresent,
                  rejected, owner, authorized, mode, modelCalled, basic>>

Next == Move \/ WaitForHuman \/ Plan
        \/ (\E replace \in BOOLEAN, expected \in Owners, requested \in Modes :
            Extract(replace, expected, requested))
        \/ (\E s \in Sources, b \in Bodies : Attempt(s, b)) \/ CallModel
        \/ (\E s \in Sources, b \in BasicBody : SaveBasicSubjects(s, b) \/ SaveBasicRelations(s, b))
        \/ (\E s \in Sources : ReadBasicSubjects(s))
        \/ FailBasicRelations \/ FinishBasic
Spec == Init /\ [][Next]_vars

TypeOK ==
    /\ receipts \in [Sources -> Bodies \cup {NoBody}]
    /\ source \in Sources /\ body \in Bodies /\ prior \in Bodies \cup {NoBody}
    /\ outcome \in {"none", "committed", "replayed", "refused"}
    /\ phase \in {"idle", "busy", "planning", "extracting"}
    /\ ask \in {"none", "pending", "consumed-by-extraction"}
    /\ graphPresent \in BOOLEAN /\ rejected \in BOOLEAN
    /\ owner \in Owners /\ authorized \in BOOLEAN
    /\ mode \in Modes /\ modelCalled \in BOOLEAN
    /\ basic.receipts \in [Sources -> BasicReceipt]
    /\ basic.visible \subseteq Sources /\ basic.failed \subseteq Sources /\ basic.resumed \subseteq Sources
    /\ basic.active \in Sources \cup {NoSource} /\ basic.completed \in Sources \cup {NoSource}

OnlySemanticCallsModel == modelCalled => mode \in ModelModes
NeverCallsModel == ~modelCalled

BusyAskSurvives == phase = "busy" => ask = "pending"
BusyGraphSurvives == phase = "busy" => graphPresent
PlanningGraphSurvives == phase = "planning" => graphPresent
ClearHonorsConfirmedOwner == (phase = "extracting" /\ ~graphPresent) => authorized

NewSourceGetsItsOwnReceipt ==
    (outcome # "none" /\ prior = NoBody) => (outcome = "committed" /\ receipts[source] = body)

RetryUsesOriginalBody ==
    prior # NoBody => /\ outcome = (IF prior = body THEN "replayed" ELSE "refused")
                      /\ receipts[source] = prior

BasicSubjectsAreVisible ==
    basic.visible = {s \in Sources : basic.receipts[s].subjects = "x"}

BasicRelationsFollowSubjects ==
    \A s \in Sources : basic.receipts[s].relations # NoBody =>
        /\ basic.receipts[s].subjects # NoBody
        /\ (basic.receipts[s].subjects = Empty => basic.receipts[s].relations = Empty)

BasicRelationCompletionHasReceipt ==
    basic.completed # NoSource => basic.receipts[basic.completed].relations # NoBody

NeverBothSourcesCommit == ~(\A s \in Sources : receipts[s] \in Bodies)
NeverReplays == outcome # "replayed"
NeverRefusesChangedBody == outcome # "refused"
NeverRefusesBusy == ~(phase = "busy" /\ rejected)
NeverRefusesPlanning == ~(phase = "planning" /\ rejected)
NeverRefusesStaleOwner == ~(phase = "idle" /\ owner = "project" /\ rejected /\ graphPresent)
NeverClearsAfterAdmission == ~(phase = "extracting" /\ ~graphPresent)

NeverPublishesBasicSubjectsFirst ==
    ~(\E s \in basic.visible : basic.receipts[s].relations = NoBody)

NeverCompletesEmptyBasicSource ==
    ~(\E s \in Sources : basic.receipts[s].subjects = Empty /\ basic.receipts[s].relations = Empty)

NeverResumesFailedBasicSource ==
    ~(\E s \in basic.resumed : s \in basic.failed /\ s \in basic.visible /\ basic.receipts[s].relations = "x")

NeverCompletesBasicThenAdvanced ==
    ~(\E s \in Sources : basic.receipts[s].relations # NoBody /\ receipts[s] # NoBody /\ mode = "semantic")

=============================================================================
