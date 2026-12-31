# Work graph

The work graph stores subjects, links and ordered to-dos for a task or project.
The manager can save verified reusable findings during a task. The manager
and workers can read existing records. From Work records, the user can
replay supported tool evidence locally, request semantic enrichment from
terminal turns and their source events, or merge committed records into a project.

Code: `internal/graph` (catalog, normalizers, request validation),
`internal/store/graph_*.go` (storage, merge, revisions), `internal/engine/graph_*.go`
(tools, digest, prompt), `internal/server/graph.go`, `internal/remote/graph.go`,
`frontend/src/components/app/graph` and `mobile/src/components/work-records.tsx`
(panels). The write protocol is model-checked in `models/graph/GraphStore.tla`,
the picture in `models/graph/GraphPicture.tla`, ordinary answer delivery in
`models/graph/GraphRecord.tla`, committed revisions in
`models/graph/GraphRevision.tla`, owner changes in `models/graph/GraphDelivery.tla`,
and extraction admission and receipts in `models/graph/GraphReplay.tla`.
`models/graph/GraphLocalProjection.tla` checks automatic local recording,
including cancellation by a clear and replay after restart.

## Owner

A **task** (conversation) owns its graph across all its turns. The manager,
workers, replay and panel all use that task's graph by default, including when
the task belongs to a project or moves between projects. Each **project** owns
a separate graph, selectable from a member task. Desktop, Web and paired
phones show the selected scope in a single dropdown. The project view also
opens its graph directly.

**Merge into project** copies the task's committed subjects, links, to-dos and
evidence into its current project. The task graph stays intact and the open
panel keeps showing it. Select **Project graph** to change the view. The destination must
still match the project shown to the user. Subjects match by their normalized
identity keys; links match by their project endpoints and relation. Existing
project attributes and subject statuses take precedence, and new attributes
and evidence are added. Copied to-dos keep their source identity and update on
a later explicit merge if their contents changed. The project retains its
existing order and appends new to-dos in task order. References point to the
project copies. An ambiguous subject match aborts the whole merge. Repeating
the same task revision is a no-op. Clearing a task, moving it, or later
recording results changes only the task's graph. Merges run only in the
task-to-project direction.

Existing project-owned graphs remain available in project scope. They are
shared historical records, so they are preserved under their existing owner.
Deleting a graph's owner removes that graph. Old `nuwa_nodes`, work-record
and knowledge-base tables stay on disk, are not displayed or imported, and
follow the existing deletion and backup rules.

## Subjects

A subject is a thing the work is about: an address, a domain, a company, a
repository, a person, a query. It has a `kind`, `attrs`, a `status` and a
`version`.

| status | meaning |
|---|---|
| `lead` | recorded, not yet shown to be right (the default) |
| `confirmed` | shown to be right; the write must carry evidence |
| `retracted` | shown to be wrong; kept, greyed, so nobody repeats the dead end |

**Identity.** Each kind declares one or more identity keys (a key may combine
several attributes), each with a normalizer. Writing a subject whose normalized
key matches an existing one merges into it; a write that matches two different
subjects is refused, and the model decides. An identity key's value never
changes: a different value is a different subject, written separately and
linked to the first. A revised FOFA query is therefore a new `fofa_query`
subject linked to its draft, and the failed draft is marked `retracted`.
A relationship between a lead and a confirmed subject does not change either
status. Retract a subject explicitly with its ID, version and supporting
evidence.

**Merge.** Without an id a write merges additively: new attributes are added and
existing ones are kept. Overwriting an attribute, or changing status, needs the
subject's `id` and current `version`; a stale version is a conflict the model
repairs by reading and retrying. Replaying a tool call id with a different body
is refused; the same body returns the original receipt.

**Mechanical repair.** The host treats a supplied id without the host-issued
prefix (`sj_` / `td_`) or a subject id that repeats its ref as an instruction
to create or merge by identity. It drops `null` and undeclared attributes.
Wrong-type values and unknown kinds still refuse. A verified standalone subject may be saved with an empty links array.
Use a local `ref` for any new subject participating in a relationship.
A relative file path stays separate unless a cited paired write proves that
exact submitted path was written to the recorded absolute path.

New subjects use a shared GitHub address classifier before identity matching.
Repository roots and supported HTTPS or SSH clone addresses resolve to a single
`repo` identity using the case-insensitive GitHub owner and repository name.
Stored display names keep their original spelling. Issue, pull request, branch,
file, release and reserved site routes stay URL subjects. Ambiguous addresses
keep their original classification. The rule checks address shape locally and
does not check remote existence. It applies to new writes through tools,
extraction and corrections. Existing URL rows and their recorded receipts
retain their original identity.

**Credentials.** A kind may mark an attribute `secret`. Its value is stored and
returned only to the model's by-id `read_graph`. The digest, HTTP, phone, panel,
logs and Trace show the attribute's name, never its value. The same redaction
applies to repository URL userinfo, by-ID edits that omit the kind, stored tool
events, transcript and recovery copies, and every backup of those rows. A full backup that keeps subject
credentials still redacts the tool-payload copies.

## Kinds

The catalog is `frontend/src/graph/kinds.json`, shared by Go, desktop and phone.
Built-in kinds: `ip`, `domain`, `url`, `asset`, `app`, `cert`, `company`, `icp`,
`person`, `address`, `vuln`, `repo`, `fofa_query`, `account`, `table`, `file`,
and a generic `other`.
`account` is a login that is not a person. The name is the login only; a host
glued on with `@`, or a bare address, is refused so that host stays its own
subject. The Chinese interface labels `table` as “数据结构”. It represents one
table, column or index, named by its qualified name; a phrase is refused.
`file` is a file or directory, named by its path. A code
repository stays a `repo`.
`other` names one thing that has no kind. A name that explains the work, marked
by a space, a colon, an equals sign or a parenthesis, is refused: that text is a
to-do. Existing records of that shape are left out of the graph snapshot.
Their neighboring subjects and any to-dos remain available. The kind list
appears only in the `update_graph` tool definition.

An entry declares: `id`, localized `name` and `description`, `attrs` (name, type,
localized label, optional `max` and `secret`), `keys` (name, normalizer, the
attributes it combines) and `display` (the attributes that make the subject's
name). Normalizers are in `internal/graph/normalize.go`: `ip`, `domain`, `url`,
`host`, `repo`, `repo_path`, `query`, `email`, `identifier`, `text`, `path`.

**To add a kind**, add an entry to `kinds.json` and, if it needs a normalizer
that does not exist, add it to `normalize.go` with a test. The panel colours a
kind by its catalog slot (`--easm-*` tokens in `index.css`). `GET /api/graph/kinds`
serves the catalog.

## Links

A link records how one subject led to another: `from`, `to`, a short `rel`, and
optional attributes. Both ends are subject ids, or refs to subjects written in
the same batch. Verified subjects with no factual relationship can be stored
on their own. Links are unique per `(from, to, rel)`; repeating one merges
compatible evidence. Use the link ID and version for a correction.

The canvas treats links as traversable in either direction for connectivity.
After filtering or paging the snapshot, it keeps every eligible subject.
Disconnected groups appear separately. Arrows show direction and the subject
details show the recorded relationship name. A stored `recorded_with` link
denotes shared task membership and appears as a dashed line without an arrow.

Older replay data is checked against the original write and tool receipts.
Bulk search results and directories expanded from file paths are left out when
only the old replay created or used them. A fetch, another finding, or an attached
to-do can keep a result in the graph. A legacy physical-address row for an IP
literal shares the existing same-owner IP node when the canonical key matches;
its incident links follow the IP node. Task and project views also omit process
files and their incident links when the original receipts identify them.
Project merges use the same view. The stored records and turn receipts remain.

## To-dos

The ordered list uses `open`, `doing`, `done`, `failed` and `superseded`.
Use `before` to place an item before another to-do. A to-do may be `about` one
subject. Its proposal source stays in `origin_evidence`. Settlement has its
own later evidence. A supersession needs an explicit reason and preserves the
proposal. Acknowledgements, plans and in-progress receipts cannot establish
completion. Subjects and links written in the same call that
settles a to-do are credited to it (`found_by_todo`), which is how the panel
highlights what a to-do touched.

When a live write tries to create a terminal row for a matching unresolved
action, the tool asks the manager to use the saved ID and version. A generic
success or a structured result that reports work still underway cannot prove
completion. The manager uses the existing task interaction to check that the
cited result answers the same action, including its scope and verification.

**Evidence.** Each new assertion supplies its own
`citations: [{source_ref, quote}]`. Use an exact contiguous excerpt that
preserves the claim's direction, status, and conditions. The host validates
the event and the unique text span within the offered window and stores byte
offsets and hashes. Those hashes also detect a changed event. A missing or
changed event reads as unavailable even if a sequence is reused after rewind.
The graph stores up to 32 distinct citations per row. Durable legacy requests
can still resolve their original `source_refs` and `own_tool_call_ids`; they
do not acquire precise spans retroactively.

**Relationship corrections.** Read the stored relationship ID and current
version, then submit an explicit edit and newer supporting evidence. A
supersession includes a reason in `attrs.detail`. The current picture omits
superseded relationships. `read_graph` and HTTP can include previous versions
and their evidence with `include_history`.

A subject's analysis state is not stored. It is derived in the front end from
its to-dos: no to-do → unanalysed (dashed ring), open or doing but not running
→ pending (dashed), a `doing` to-do while the turn runs → flowing dashed,
all observed work settled → solid, `retracted` → greyed. Superseded
to-dos do not count as completed analysis. A new to-do about a settled subject
reopens its ring without anyone writing a flag. With reduced motion the flowing
ring is a static dashed one.

## Reading, writing and extraction

With the graph enabled, a new ordinary turn offers `update_graph` to the
manager from its first request. The manager records supported subjects and
directed relationships and checks relevant open to-dos when results arrive.
It writes the outcome with the existing to-do ID, version and evidence. The
answer is admitted independently of graph coverage. The host makes no extra
model request solely to record the graph.
Workers, planning turns, and resumed turns that started read-only can read
existing records.

After an eligible new turn completes, local recording automatically applies
supported paired file and web fetch receipts from that turn. It uses the same
source keys as manual replay and publishes ordinary graph revisions. It does
not execute the tools again or infer to-do completion. Pending work survives a
restart. Clearing a task's graph cancels its pending automatic recording. Older
turns are still available to explicit extraction.

The task's bound `work/` directory holds intermediate files. When a paired
agent write is the first recorded operation on a file there, work records skip
that file and the links to it. Reading the file back keeps its tool receipt
without making it a graph subject. The same rule applies to model writes.
An earlier successful read or edit keeps existing material eligible. An exact
absolute or task-relative path named by the user also keeps the file eligible.
Deliverables under `results/`, files outside the bound work directory and
older files without enough provenance keep the existing rules.

The ordinary write tool schema requires a `links` array for new relationships
and one to sixteen citations on each supplied subject, link, link edit or
to-do. Status-only to-do changes also need their own citation. Put the
to-do's progress or outcome in `result`. A change to a saved to-do needs
its current version and evidence newer than its saved evidence.
Send separate JSON arrays. Give each new subject used by a relationship
or a to-do a unique `ref`. Use that string or a saved subject ID in
`from`, `to` and `about`. The evidence must support
the directed statement read from `from` through `rel` to `to`, including material
conditions, attribution and timing. Use an empty links array for a supported
standalone subject. Send `link_edits` with the existing relationship ID, version
and newer evidence for a correction or supersession. If its predicate or
endpoints change, include the supersession and the supported new relationship
in one batch. The catalog uses
`ip` with `attrs.ip` for IP literals and `address` for physical locations.
When an ordinary write creates an `address` subject containing an exact IP
literal, the host files it under `ip` and keeps the local ref and citations.

The writer can recover a provider-encoded array or a flattened list of complete
array members, with or without the closing outer brace. Each collection must
have a single definition. A relationship or link edit's top-level `detail`
or `description` can supply `attrs.detail`. A subject's `name` or `title`
can supply the same attribute if its kind declares it. A to-do's
`description` can supply its `result`.

An inline endpoint on a new link can be separated into a new subject only
with its own ref, kind, attributes and citations. The same four fields can
identify a subject misplaced among to-dos when no other fields are present.
A to-do change misplaced
among subjects or new links must identify a saved to-do, give its version
and carry its own changes and citations. The adapter refuses competing edits
or mixed fields. For a bare endpoint or `about` the writer can use an exact
unchanged value of a single public identity attribute unique to one new
subject in this batch. It never searches saved names or remembers an
inferred ref for later calls.

Conflicting values and incomplete data are refused. Recovered arguments go
through the original evidence, identity, version and transaction checks.
Trace keeps the refusal or the commit receipt and omits the opaque array
text, which can contain private evidence.
After two consecutive identical refusals against the same evidence, or four
refusals without an intervening commit or pause, the running manager suspends
graph writes. New evidence between refusals clears the identical-refusal
count. It can still read the graph, use its other tools and publish its answer.
A distinct eligible tool result with a durable receipt can reopen paused
graph writes.

Project topic lookups restate existing records. The host marks both the
call and result as derived, so `read_project_topic` cannot supply a new
graph citation. Its original event pointers remain available for inspection.

The model receives a `Graph source ref` header on recent text results it can
cite, or a `__zwai_graph_source_ref` field in a JSON object. The manager can
also see verified passages alongside up to 16 recent tool results. The newest
results have priority. Short results leave room for earlier evidence within
the shared limit of 48 selectors and 7,680 bytes of passage text. Only text
already visible in the request qualifies. Before writing, the manager is
instructed to check subject identities and link endpoints, put work outcomes
in `todos[].result` and use `links: []` when there is no relationship to record.
A request to record an outcome cannot establish it. When observations cover
only part of a series, keep the gap explicit and the overall work unfinished.
Use just the offered `passage` ID when the entire passage
supports the item. The ID binds the source, so omit the separate `source_ref`.
An ordinary manager run can offer a short ID with the source ref and a
nine-digit suffix. Only an exact lookup in that run's table restores the
full selector. A collision invalidates the short ID. New choices use their
full IDs when the table reaches 4,096 entries. The full selector still
undergoes all storage checks. A later run can request fresh choices.
To quote a result directly, supply `source_ref` and a short exact `quote`.
For a JSON object result, a decoded string excerpt can also select a unique
exact sequence of encoded bytes inside a top-level string value. The stored
span and hash refer to those original bytes.
The annotations are only present in the model request.
`read_graph({"sources":true})` provides a lookup for refs missing from the request. It
lists up to 16 eligible results, newest first, with their short numeric `ref`,
tool name and original call order (`call_seq`). Ref numbers stay stable when
newer results arrive. Eligible results include the caller's completed local
`tool_result` pairs and completed cloud `builtin_tool` receipts that carry a
citable body: Gateway `aigateway.tool` completions with a `result` field from
`tool_result.v2`, and Responses hosted `*_call` items whose details include
actual returned output (`mcp_call.output`, `code_interpreter_call.outputs`,
`file_search_call.results`, or equivalent result fields). Query/input metadata
and completed status alone are not sources and do not invent graph rows. Chat
continues to show only the public tool lifecycle. Semantic citation windows keep
offsets and digests against the full original event; ordinary hosted citations
digest the extracted result body.
For another passage, `read_graph({"sources":true,"source_ref":N})` returns
bounded verbatim passages of that result. A legacy passage ID can still be
used with its original `source_ref`. If supplied for an offered passage, a
quote must occur once in the chosen passage and any separate source reference
must agree with the ID. The host revalidates the exact source and byte range.
Passage text is available to the calling model and omitted from graph tool
diagnostics and persisted tool payloads.
If the original passage ID is no longer visible, look up the source before
writing. A direct quote can match both a command and its output. Choose the
passage that proves the claim.

For a mismatched passage or missing or non-unique quote on a verified source,
the refusal identifies the item and citation index, distinguishes a missing
literal from repeated text and offers the same passages as a source lookup.
After this first failure an ordinary write checks up to 16 more citations in
write order. Empty or oversized citation lists each consume one check.
The optional `also_check` list identifies up to three more selection errors
by path, reason and source ref. Each verified source provides excerpts once
per reply. A missing or ineligible source yields no excerpts. These checks
only diagnose citations. When a refused source is too old to establish a
to-do status change on its own, the reply identifies the sequence number
that new evidence must exceed. The checks do not apply later changes or
validate versions.
Correct the reported selections together and resubmit the supported batch.
Copy an offered passage ID only if its text supports the item.
The host checks the complete call and result within the caller's conversation,
agent generation and receipt scope before storing the citation. A missing,
invalid, or ambiguous required citation refuses the batch atomically.

The source list accepts an optional nonnegative `limit`, capped at 16. Zero
uses the default. Use a separate call for a passage lookup, graph filters or
pagination.
`kind_schema` is a separate read mode for one kind's full schema. The PC tool
row shows each supplied `read_graph` parameter and its value in the collapsed
summary.

The **Work graph** setting controls graph tools and the Work records panel.
Local replay and semantic enrichment are the only replay modes. Empty or
legacy model-walker modes are refused. Switching the graph off preserves
stored records and refuses pending writes. Older automatic recording keys are
ignored.

## Digest

Repeated requests in a turn reuse the rendered text while the data generation,
task revision, workspace and latest relevant event identities match. Reads
that include unrecorded progress always recalculate. Project poll validators
also track the latest event for each source conversation. Preview frames
bypass conditional reuse. See the [HTTP API](API.md).

Manager and worker requests with graph context enabled can carry one bounded
digest of existing records. It includes the revision, counts by kind and
status, up to 12 open to-dos and up to 12 recent subjects. It replaces the
previous digest and omits attribute values. Ordinary requests skip the count
of unrecorded results. That count remains available in Trace and never delays
an answer.

## Surfaces

The board summarizes confirmed subjects, leads, open or in-progress to-dos
and completed items in the loaded snapshot. Open items unchanged for at
least seven days and completed items without usable evidence get reminders.
Neither reminder edits the graph. Subject details include source turn and
event numbers where available.

Optional project context considers the latest 64 explicit merge receipts.
One read transaction checks merge versions and evidence, with up to 2,000
subjects and 2,000 links. Only confirmed subjects and current links between
eligible subjects with available local evidence can be included. It excludes
co-occurrence links, unverified replay links and attribute maps. References
identify the project record, version and source event. They do not authorize
task graph writes. A shared source in review details indicates that two
records cite the same event. It does not prove that their claims agree.

Project recall first searches project knowledge and eligible graph records
using the original query. If no complete match fits the character budget,
a local Chinese and English alias lookup selects eligible links by their
original predicate. The same budget and tie rules apply. Each selected link
keeps its direction, wording, ID, version and event reference. Distinct links
stay separate even if their predicates share an alias. The lookup leaves
graph storage, evidence and task-to-project merge rules unchanged.

- **HTTP** — see [API.md](API.md): `GET /api/threads/:id/graph`,
  `GET /api/projects/:id/graph`, `POST /api/threads/:id/graph/merge`,
  `POST /api/threads/:id/graph/extract`, `POST /api/threads/:id/graph/enrich`,
  `GET /api/graph/kinds`, and the `graph_updated`
  SSE frame on a thread's `events` stream with `graph=1`. The frame identifies
  the task owner and revision. Project views poll independently. Desktop uses
  `preview=1` on unfiltered reads to show temporary progress without changing
  the committed revision. Paged and filtered reads keep their requested scope.
- **Phone** — encrypted RPC `graph` with the revision and graph owner the phone
  holds. The reply is unchanged only when both still match. The paired
  `graph_merge` RPC takes the task and its confirmed project. The scope dropdown
  switches between the current task and project graph. Task replay and
  enrichment use `graph_extract` and `graph_enrich`, which share desktop's
  admission and execution. A clear requires explicit confirmation for the
  current task graph. Larger snapshots
  transfer in frame-sized chunks. The phone shows one complete owner and revision
  after all chunks in its data generation arrive. Transfer size depends on
  encoded details and relationships as well as subject count. See
  [mobile/README.md](../mobile/README.md).
- **Panel** — the 工作记录 / Work records tab: the graph on top (the EASM graph
  components, generalized), the ordered to-dos below. The top-right legend lists
  the kinds drawn in the current graph, using the same type colors as the nodes.
  IP addresses are blue and vulnerabilities are red. File and directory labels
  show the last component of the path, with the complete path in node details.
  The sidebar attempts to show names for up to 8 visible nodes, and full
  screen for up to 30. Above that limit only hovered and selected nodes
  qualify. Hovered and selected names get first choice of space. Each name
  tries the bottom, top, right and left of its node in order. Names that cannot
  fit without covering a node, fold badge or another name are omitted.
  Even a partially visible ring or badge reserves space at the viewport edge.
  Each view counts node centers in its current viewport, including the task
  or project anchor. Zooming, panning and folding can change that count.
  Hovering a partially visible ring or badge also makes its name eligible
  for display without adding an offscreen center to the count.
  Selecting a subject shows its full directed relationships. To-do states are
  readable as text, and only a matching active turn animates a doing item.
  Clicking a to-do
  highlights its subject and the batch that settled it; clicking a subject
  filters the list to its to-dos.

  Each legend entry is a button carrying the kind's icon; the kind's name and
  its subject count are in the accessible name and in the keyboard-navigable
  menu the button opens. Enter or Space opens it and focuses the first
  available action. Escape returns focus to the button. On Android, Back
  closes the menu before leaving the full-screen graph or Work records.
  The menu hides that kind (re-attaching any shown
  descendants to their nearest visible ancestor and remembering a prior merge
  when shown again) and leaves the entry dimmed in place; **Show all kinds**
  reserves its toolbar slot and appears whenever a kind is hidden or only some
  kinds are merged. Every subject kind can be hidden or merged, because the
  picture hangs from the task anchor rather than from a subject. The menu can also merge a kind into one
  group node hung directly off the task anchor with its real members below it,
  starting folded with `+N` so clicking the badge expands just that kind's
  members; clicking a group node opens a member card listing its real subjects
  with expand/fold and direct jump actions, and the same menu entry splits it
  again. A toolbar button toggles merging every shown kind (including kinds
  that arrive in later revisions) into star-shaped collapsed groups around the
  task anchor. Switching to another task or project graph resets folds and selection.
  While any group or branch is collapsed, pointing at an expanded
  member reads its real unmerged ties from the saved graph, temporarily reveals
  the related nodes hidden inside folded groups or branches, and overlays the
  real parent and cross-branch arrows without lighting classification edges;
  leaving folds them back. On the canvas each node pair draws at most one
  straight line (preferring a verified relation over a scope or unverified
  replay link). The winning relation determines whether the line is always
  drawn or revealed on hover. A line touching a retracted subject stays dim
  on hover and when grouping or hiding kinds redraws that line. Panning or
  zooming takes precedence over restoring the previous frame after a graph
  update. All recorded relationships remain
  listed in the subject details. A highlighted to-do or corrected relationship
  lands on the folded group until it is expanded.

  The root of every non-empty picture is the **task anchor**: one node named
  after the graph (**Current task** in the task view, **Project graph** in the
  project view). It is not a subject or a catalog kind. It draws as a deep
  indigo disc (`--graph-task`) with a white clipboard-and-check icon, in the
  same disc, ring and icon form as the kinds, and wears the root's two
  concentric rings and soft glow, matching the EASM graph. Each connected
  group of subjects, including a lone subject, hangs from it by one dashed
  scope line without an arrow, drawn to the group's most connected subject
  (the lower ID when tied). A later round that records an unrelated group
  therefore joins the same picture instead of floating apart, and the root
  never moves: the anchor appears even when only one group exists. Scope
  lines are not stored relationships, are excluded from subject details and
  from the link count, and a real relationship always remains a solid arrow.
  The anchor never leaves the picture, opens no details and has no fold badge;
  it stays out of the kind legend. Sidebar names use one line up to eight
  em wide, with an ellipsis for overflow. Hovering a sidebar node shows
  its full display name (the basename for files) in a floating tooltip
  outside the canvas clipping boundary. Full-screen names wrap
  to at most two lines. Pointing at a subject
  emphasises its path to the task anchor together with everything below it, and draws
  any cross-branch verified relations from that subject as overlay arrows while
  lighting their far ends. A subject with subjects below it carries a fold badge
  on its lower-right diagonal: folded it quotes the hidden count (`+3`, capped
  at `99+`), open it reveals `−` on hover. Clicking the badge folds or opens
  that branch. The fold follows verified relationships
  only: an unverified legacy replay link is drawn but never decides which branch
  a subject folds with, and a repeated relation between the same two subjects
  counts once. Hiding a kind and folding a branch are views of the same records:
  the unpainted subjects keep their place in the force layout, so both come back
  where they were. A folded `+N` counts the branch as recorded, so it covers only
  the subjects the page loaded and still counts a subject whose kind is switched
  off. Members of a merged kind each count once, and the group node adds zero.
  Hovering replaces a to-do highlight while it lasts and the to-do highlight
  returns when the pointer leaves.

  In the task graph, **Update work records** opens a draft from selected text
  in a saved message. Select the final answer's body to cite it. A new
  relationship can also start from the work records panel with an empty draft.
  Select an existing relationship from a subject's details to edit it, replace it with
  a corrected relationship, or withdraw it with a reason. A saved draft is a
  human decision. Its optional source
  points to the selected original bytes in that task. A correction without
  a source is labeled as a manual record. Replace and undo create a new
  revision and preserve the earlier versions. Undo refuses when a later edit
  has already changed one of the affected relationships. Resuming replay of
  older evidence cannot overwrite the corrected version. Project aggregation
  remains an explicit action.

  On a conversation, **Replay into the graph** adds new, paired file and successful
  web fetch results from completed source turns. Each file whose absolute
  location is known uses one node with its full path. Parent directories are
  represented by that path. A directory can be a separate subject when source
  evidence establishes it as a finding in its own right. Fetches provide URL-to-host links for HTTP(S) addresses
  without userinfo or a query string. Search hit lists remain in tool history.
  Each supported receipt can also link its results to the task's replay anchor
  with `recorded_with`, which identifies their shared task. The initial anchor is
  the first eligible subject by kind and name. Later runs reuse the first
  eligible anchor from a completed receipt, including a file that started the graph.
  The host cites the original result event and commits each supported batch
  locally, without a model request or repeating the original tools. The URL-host
  pair keeps its direct receipt and can gain its task link on resume. A file and
  its optional task link commit together with the completion receipt. Older
  receipts remain valid, including a pending file result whose original pair
  had already committed. A skipped process file receives a completion receipt
  with no graph items. Subsequent replay and automatic recovery reuse it.
  Appending preserves historical records and receipts. The explicit clear
  choice deletes them, including any records local replay
  cannot reconstruct, and starts with a fresh set of source receipts. Its
  confirmation is bound to the task graph and its receipt survives a restart
  of the same replay. Both buttons stay disabled from submission until the
  conversation is idle, including after switching inspector tabs. Each
  action starts a dedicated graph turn. Busy and planning conversations
  refuse either action.
- **Subjects and relationships** works in two steps. It reads bounded source excerpts,
  saves the named subjects they support, and makes those subjects visible.
  It then uses their stored identities to add explicit relationships from the
  same sources. A source can produce subjects without a relationship. A
  failed relationship request leaves the saved subjects available. Repeating
  the action can finish an incomplete stage without duplicating its writes.
  An exact quote can still contain a pattern that cannot identify a subject
  or refer to one endpoint by implication. The engine skips these proposals
  and records a reason in Trace, even when no relationship qualifies.
  It accepts a name in place of a handle only if it exactly matches one
  offered subject. Both endpoints must still appear independently in the
  quote, either by name or by an explicitly introduced alias. Missing or
  ambiguous references, invented quotes and write failures keep the affected
  stage retryable. The process is the same for every supported conversation model.
- **Enrich from text** is available from the same task view for updates to
  existing relationships and to-dos. It processes bounded windows
  from terminal turns in chronological order, with relevant earlier turns and
  current graph state. The model can cite human input, paired tool outcomes and
  assistant excerpts. A citation can select an offered passage by ID or give
  a shorter literal quote inside that passage. Locators carry a short preview.
  A later round reuses the source reference for an identical excerpt already
  included in the request. The verifier
  checks the exact text, offset and source event before writing evidence.
  If a new relationship draft selects a short, complete original event and
  omits its quote, the existing reviewer receives that event in full. The
  relation still needs review before the exact span can be written.
  The host supplies the round identity for a single-round request. For multiple
  rounds, the proposal identifies the round or one of its displayed events.
  Each proposal needs current source evidence and earlier context can supply
  qualifiers. An assistant excerpt can preserve a reported
  observation as a lead. Confirmations and completed work require qualifying
  original evidence. A new standalone subject with its own citation can be
  recorded as a lead. Later source events can revise relationships or supersede
  obsolete work using stable IDs and versions. Each source group can make one
  additional request on the same model to check new and changed relationships
  and terminal to-do states against their precise quoted evidence. A to-do
  settlement needs proof of that same action and its outcome from the current
  round. An action to verify a change needs evidence of the verification.
  A verified tool result or explicit human confirmation can prove
  completion. An assistant recap or an unknown recovery receipt cannot settle
  it. A refused settlement leaves the original action and unrelated valid
  changes intact. A new open action keeps its cited text when its optional
  reference names no offered subject or batch reference. Relationship review
  checks direction, predicate and material
  conditions. For a new relationship cited only to an
  assistant recap, the reviewer can select a bounded primary passage from the
  same source round. The engine keeps the relationship and its conditions
  intact and checks the selected span against the original event.
  Unsupported relationships are left out.
  A replacement commits with the supersession of its previous relationship.
  A repair for an unbound edit can select a valid earlier draft target and
  still requires evidence and review. Already bound edits keep their target.
  A targetless edit in a complete draft abstains when the review group has
  no earlier relation or offered stored target. Trace records the refusal
  alongside the other review results.
  An invalid standalone subject can use the same single-item repair budget.
  A proper name quoted exactly can use its normalized catalog identity.
  The repair keeps the subject's identity and cited source. If the original
  draft selected a current source but left out the quote, the repair can supply
  exact text from that source. Valid neighboring items can commit when the
  repair leaves the source incomplete.
  The engine groups rounds by serialized evidence size before extraction.
  Responses routes can use native JSON schemas for drafts and review decisions.
  Draft endpoints and new standalone subjects use public identity attributes
  from the graph catalog. Draft citation references are limited to the offered
  source windows. Existing subjects still use their ID and version.
  An explicit rejection of the format falls back to JSON text on the same model.
  Invalid or truncated responses can split or retry within the existing limits.
  A timed-out packet stays incomplete. Each model call uses the phase deadline
  for response headers and sends one request. Earlier commits stay visible if a
  later source fails. Completed sources with legacy or current receipts
  are skipped. Sources with no committed proposal remain eligible. Both replay
  actions are absent in project scope.
- **Trace** — `update_graph` and `read_graph` calls appear
  in the tool timeline; `GET /api/trace/:turn` adds `graph_unrecorded` when the turn
  had the graph on. Semantic generation records the action, reason, source
  sequences and output budget in a `graph_enrichment_retry` event for each
  split, single-source repair, or budget increase. The
  `graph_enrichment_review` event records the review result and source counts.
  `graph_enrichment_call` records the phase, elapsed time, output ceiling and
  available usage for each model invocation. It contains no evidence text.

## Settings

`swarm.graph` (default on) mounts the tools, digest and panel. A turn freezes the
switch when it starts; turning it off stops writes at once. The older
`work_ledger` and `knowledge` keys are ignored. See [CONFIG.md](CONFIG.md).

## Limits

A page or snapshot returns at most 2000 rows and reports `more`. A to-do title is
at most 300 characters and a result 4000; a link relation 64; a link has at most
16 attributes of 2048 bytes each; a batch cites at most 32 evidence items or 16
own tool calls. Attribute `max` values are in the catalog.

## Tests

- `internal/graph`: catalog, normalizers, attribute and batch validation.
- `internal/store`: merge, identity, replay, conflicts, revisions, deletion,
  concurrent writers, on real SQLite.
- `internal/engine`: real Registry/HTTP regressions exercise evidence-backed
  writes chosen by the manager, direct answer delivery, read-only planning,
  digests and explicit extraction.
- `frontend` (vitest, Playwright `graph-panel.spec.ts`) and `mobile`
  (vitest, `e2e/work-records.spec.ts`).
- Evals: tasks `graph-exposure-analysis` and `graph-fofa-query` with the
  `graph_count` check; see [TESTING.md](TESTING.md#graph-evals).
- `make model-check` runs the models under `models/graph`.
