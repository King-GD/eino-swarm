-------------------------- MODULE KeywordRepair ---------------------------
(* One affected document and one unaffected short document. A failed source
   projection is retried on reopen. Installation of FTS and its update hooks
   has a separate failure boundary. Payload values abstract distinct bodies. *)
CONSTANTS LosePending, EmptyOnly, TrustTable, HalfInstall, IgnoreSkip,
          IgnoreRewrite, PartialCommit, ShowStale, RebuildShort, StaleSnapshot
VARIABLES phase, schema, oldSchema, doc, source, pending, fault, indexed,
          shortChanged, failure, stale
vars == <<phase,schema,oldSchema,doc,source,pending,fault,indexed,shortChanged,failure,stale>>
Schemas == {"missing","partial","complete"}
Docs == {"missing","old","new"}
Faults == {"none","install","skip","rewrite","clear","concurrent"}
Init == /\ phase = "start" /\ schema \in Schemas /\ oldSchema = schema
        /\ doc \in Docs /\ source = "new" /\ pending = (doc = "old")
        /\ fault \in Faults /\ indexed = IF schema = "complete" THEN doc ELSE "missing"
        /\ shortChanged = FALSE /\ failure = FALSE /\ stale = FALSE
Install == /\ phase = "start" /\ phase' = "ready"
           /\ LET need == schema # "complete" /\ ~(TrustTable /\ schema = "partial")
                  failed == need /\ fault = "install"
              IN /\ failure' = failed
                 /\ schema' = IF ~need THEN schema ELSE IF failed THEN (IF HalfInstall THEN "partial" ELSE schema) ELSE "complete"
                 /\ indexed' = IF need /\ ~failed THEN doc ELSE indexed
           /\ UNCHANGED <<oldSchema,doc,source,pending,fault,shortChanged,stale>>
Project == /\ phase = "ready" /\ ~failure /\ phase' = "saved"
           /\ LET need == (pending /\ ~LosePending) \/ (doc = "missing" /\ ~EmptyOnly)
                  race == need /\ fault = "concurrent"
                  fail == need /\ (fault = "clear" \/ (fault = "skip" /\ ~IgnoreSkip)
                             \/ (fault = "rewrite" /\ ~IgnoreRewrite) \/ (race /\ ~StaleSnapshot))
              IN /\ source' = IF race THEN "later" ELSE source
                 /\ failure' = fail
                 /\ doc' = IF ~need \/ (fail /\ ~PartialCommit) \/ fault = "skip" THEN doc
                            ELSE IF fault = "rewrite" THEN "invalid" ELSE source
                 /\ indexed' = IF schema = "complete" THEN doc' ELSE indexed
                 /\ pending' = IF race THEN fail ELSE IF fail THEN pending ELSE FALSE
                 /\ shortChanged' = RebuildShort
           /\ UNCHANGED <<schema,oldSchema,fault,stale>>
Check == /\ phase \in {"saved","ready"} /\ (phase = "saved" \/ failure) /\ phase' = "checked"
         /\ stale' = (~failure /\ doc # "missing" /\ doc # source /\ (~pending \/ ShowStale))
         /\ UNCHANGED <<schema,oldSchema,doc,source,pending,fault,indexed,shortChanged,failure>>
Edit == /\ phase = "checked" /\ ~failure /\ source = "new" /\ phase' = "edited"
        /\ source' = "later" /\ pending' = ~LosePending
        /\ stale' = (ShowStale \/ ~pending')
        /\ UNCHANGED <<schema,oldSchema,doc,fault,indexed,shortChanged,failure>>
Retry == /\ phase \in {"edited","checked"} /\ fault # "none" /\ phase' = "start"
         /\ fault' = "none" /\ oldSchema' = schema /\ failure' = FALSE /\ stale' = FALSE
         /\ UNCHANGED <<schema,doc,source,pending,indexed,shortChanged>>
Spec == Init /\ [][Install \/ Project \/ Check \/ Edit \/ Retry
                   \/ (phase \in {"checked","edited"} /\ UNCHANGED vars)]_vars
TypeOK == /\ phase \in {"start","ready","saved","checked","edited"} /\ schema \in Schemas
          /\ oldSchema \in Schemas /\ fault \in Faults /\ source \in {"new","later"}
          /\ {doc,indexed} \subseteq (Docs \cup {"later","invalid"})
          /\ {pending,shortChanged,failure,stale} \subseteq BOOLEAN
Hooked == phase = "ready" /\ ~failure => schema = "complete"
RollbackDDL == phase = "ready" /\ failure => schema = oldSchema
Complete == phase = "saved" /\ ~failure => doc = source /\ indexed = source /\ ~pending
RollbackDoc == phase = "saved" /\ failure => doc \in {"missing","old"}
Fresh == ~stale
Selective == ~shortChanged
NeverRetry == ~(phase = "saved" /\ fault = "none" /\ source = "later" /\ doc = source)
NeverInstalled == ~(phase = "checked" /\ oldSchema = "partial" /\ schema = "complete" /\ ~failure)
NeverIgnored == ~(phase = "checked" /\ fault = "skip" /\ failure /\ pending)
========================================================================
