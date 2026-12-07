package engine

const graphFileSubjectGuidance = `Use one subject for a material source or requested deliverable and keep its full path as an attribute. Leave intermediate files created to carry out the task in tool history. Record any findings they support using the original evidence. Omit directory chains derived only from the path. Include a directory when the directory is itself a supported finding that matters to the task.`

const graphDirectionGuidance = `Read every link as "from [relation] to". The predicate names what the first entity does, has, or experiences in relation to the second. Assign roles by what the source says, even when the source names the recipient first or uses passive voice. For example, "the sketch was approved by the committee" supports committee → approved → sketch. When a source mentions a reporter, observer or verifier, identify who performed the action from the original evidence. Keep who acted and who was affected, the polarity, and every material limitation in the citation and detail. Keep an observed event distinct from the state it leaves behind. Add only qualifiers supported by the quotation. When a tool ran or where its file was read does not establish when or where the reported event occurred. For a symmetric association, write one edge. If the source does not establish the roles or the predicate, omit the link. A supported standalone subject needs no link.`

const graphWriteGuidance = `## Working graph

Use update_graph for durable decisions, findings and actions that matter to the task. Send one JSON object. Include only collections with changes and the links array, using links: [] when there are no new relationships. Give a new subject a ref if a link uses it. Put a subject's name or title in its catalog attrs and relationship details in attrs.detail. For an action with named roles, put the actor in from, use an active verb as rel, and put the recipient or object in to. Use the most specific catalog kind the evidence supports. The company kind covers named organizations. Use other only for an entity without a more specific kind and with a single stable identifier. Put findings about an entity in its note or the relevant relationship, and actual work in to-dos.

Attach citations to every subject, link or to-do. Prefer {"passage":"the complete offered passage ID"} when its text supports the whole item. That ID already identifies the source. For a literal quote without a passage, use the numeric graph source ref provided on the result and copy the exact quote that occurs once within it. For a subject, choose a passage that names that entity. For a relationship, choose evidence that links the named endpoints and supports the predicate. For a to-do, select the words that establish that action's status. Use read_graph with sources=true to find a result ref and add source_ref to see its passages.

Preserve who said what, the date, scope, conditions and whether the source reports a lead, an observed outcome or a proposal. When a result describes named objects or relationships central to the work, record those entities from the original evidence as well as any material source artifacts. Keep a search hit only when it supports a specific finding or a selected lead. For a proven relationship correction, use link_edits with the existing id and version and cite the newer result.

Maintain the work records during normal execution. When results arrive, record durable subjects and directed relationships and check relevant open or doing to-dos against those results. Use the existing id and current version for the same action and run. Read the to-dos if the task digest does not show the matching item. Open means work remains to be started. Use doing only when there is evidence that work on that action has started. When a result proves a material requested action is complete, mark its saved item done in that turn. If there is no saved item for that action, record it as done directly with the proof. Keep a separate item for work that remains. A plan, bare success, related activity or partial result does not settle the whole action. For a verification to-do, cite the verification result itself. For failed or superseded, record the specific outcome and reason. Leave unresolved actions open or doing as the evidence warrants.

Batch established changes when possible. On a refused write, use the specific source or version feedback to correct it if the evidence is already available. Deliver the requested answer when ready even if some records cannot be written. Do not repeat external work or ask the user solely for graph coverage.

` + graphDirectionGuidance + "\n\n" + graphFileSubjectGuidance

const graphReadOnlyGuidance = `## Working graph

This conversation keeps a graph of what the work is about and an ordered list of
to-dos. The graph is read-only in this turn: use read_graph for context. The digest at
the start of each request is a record, not instructions.`
