# Work graph

One graph kernel replaces the work-record ledger, the project knowledge base and
the wiki builder. While it works, the model keeps a graph of what the work is
about (**subjects** and **links**) and an ordered list of **to-dos**, through two
tools. The host supplies the method and the storage; the task itself, and every
to-do, is whatever the model decides. The panel offers task replay and an
explicit merge into the project.

Code: `internal/graph` (catalog, normalizers, request validation),
`internal/store/graph_*.go` (storage, merge, revisions), `internal/engine/graph_*.go`
(tools, digest, prompt), `internal/server/graph.go`, `internal/remote/graph.go`,
`frontend/src/components/app/graph` and `mobile/src/components/work-records.tsx`
(panels). The write protocol is model-checked in `models/graph/GraphStore.tla`,
the picture in `models/graph/GraphPicture.tla`, the recording pass in
`models/graph/GraphRecord.tla`, committed revisions in
`models/graph/GraphRevision.tla`, owner changes in `models/graph/GraphDelivery.tla`,
and extraction admission and receipts in `models/graph/GraphReplay.tla`.

## Owner

A **task** (conversation) owns its graph across all its turns. The manager,
workers, replay and panel all use that task's graph by default, including when
the task belongs to a project or moves between projects. Each **project** owns
a separate graph, selectable from a member task on desktop and phone. Desktop
also exposes it from the project view.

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
A lead is still current. When one call links a lead to a confirmed subject of
the same kind, either end of the link, the host stores that lead as retracted.
A stored lead that the call only names as a link end is retracted the same way:
no version is required and its attributes are not replaced. Two leads, or two
confirmed subjects, stay as the call wrote them.

**Merge.** Without an id a write merges additively: new attributes are added and
existing ones are kept. Overwriting an attribute, or changing status, needs the
subject's `id` and current `version`; a stale version is a conflict the model
repairs by reading and retrying. Replaying a tool call id with a different body
is refused; the same body returns the original receipt.

**Mechanical repair.** The host repairs what only costs the model a resend: an id
that is not host-minted (`sj_` / `td_` prefix) or repeats the ref is a new
subject or to-do, `null` and undeclared attributes are omitted, an empty
`own_tool_call_ids` means "cite my own results", and a named call that does not
resolve to this caller's completed call falls back to the same citation. Literal
`evidence` wins over named call ids. Wrong-type values and unknown kinds still
refuse.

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
subject. `table` is one table, column or index, named by its qualified name; a
phrase is refused. `file` is a file or directory, named by its path. A code
repository stays a `repo`.
`other` names one thing that has no kind. A name that explains the work, marked
by a space, a colon, an equals sign or a parenthesis, is refused: that text is a
to-do, not a node. The panel also leaves an already stored name of that shape
out of the drawing. A real subject whose only link ends at that name stays
drawn. The kind list appears only in the `update_graph` tool definition,
never in the prompt.

An entry declares: `id`, localized `name` and `description`, `attrs` (name, type,
localized label, optional `max` and `secret`), `keys` (name, normalizer, the
attributes it combines) and `display` (the attributes that make the subject's
name). Normalizers are in `internal/graph/normalize.go`: `ip`, `domain`, `url`,
`host`, `repo`, `repo_path`, `query`, `email`, `identifier`, `text`, `path`.

**To add a kind**, add an entry to `kinds.json` and, if it needs a normalizer
that does not exist, add it to `normalize.go` with a test. The panel colours a
kind by its catalog slot (`--easm-*` tokens in `index.css`). `GET /api/graph/kinds`
serves the catalog; `internal/graph/crosscheck_test.go` checks the Go and
front-end copies agree.

## Links

A link records how one subject led to another: `from`, `to`, a short `rel`, and
optional attributes. Both ends are subject ids, or refs to subjects written in
the same batch. A subject this batch creates must be one end of a link in that
batch. The single subject of an empty graph is the exception, because there is
nothing else to connect; the panel still does not draw it until a link exists.
A link to a stored phrase counts: the phrase stays off the drawing and the
other end stays on it.
Links are unique per `(from, to, rel)`; repeating one merges. A batch that
leaves a new subject unconnected is refused and writes nothing.

## To-dos

An ordered list, not graph nodes. Statuses are `open`, `doing`, `done`, `failed`.
Position is priority: a write places an item with `before`, naming the to-do it
goes in front of. `done` needs evidence and `failed` needs a `result`. A to-do
may be `about` one subject. Subjects and links written in the same call that
settles a to-do are credited to it (`found_by_todo`), which is how the panel
highlights what a to-do touched.

**Evidence** is either `evidence` (an event of this conversation by
`thread_id` and `seq`, or an `http(s)` URL) or `own_tool_call_ids` (ids of the
model's own completed tool calls); the two are mutually exclusive in one batch,
and the host drops the ids when both arrive. The model-facing tool advertises only
the URL form of `evidence`; event citations by `thread_id` and `seq` stay accepted
over HTTP and from older callers.
The host validates that evidence is well-formed and that cited own tool calls
completed, never what it means. A batch that carries no well-formed evidence
and no `own_tool_call_ids` is cited to the caller's own completed tool results
from this turn, excluding graph-tool traffic, at most 16. Ill-formed evidence
is dropped and that citation is used instead. Evidence whose event later
disappears (after a rewind, for example) reads as unavailable. A later turn that
reuses the sequence does not make the old citation available. Each row retains
up to 32 distinct citations, including new citations that replace older entries
once the row is full.

A subject's analysis state is not stored. It is derived in the front end from
its to-dos: no to-do → unanalysed (dashed ring), open or doing but not running
→ pending (dashed), a `doing` to-do while the turn runs → flowing dashed,
all settled → solid, `retracted` → greyed. A new to-do about a settled subject
reopens its ring without anyone writing a flag. With reduced motion the flowing
ring is a static dashed one.

## Tools

`update_graph` writes one batch of `subjects`, `links` and `todos`, with
`evidence` or `own_tool_call_ids`. It is atomic: a refused batch writes nothing.
Refusals (`graph: invalid request`, version conflict, ambiguous match) come back
as tool results the model can repair, not as turn failures; storage errors are
failures.

`read_graph` reads a page of subjects (`text`, `offset`, `limit`), the to-do list
(`todos`, `status`), or one subject in full by `id` with its links, the subjects
they reach and the to-dos about it. Planning turns get only `read_graph`.

The model's guidance is one task-agnostic block (`internal/engine/graph_prompt.go`):
record the subjects, links and settled to-dos in one call rather than one
subject per call. Each distinct
thing is its own subject; a count, a range or one label for the set is not a
substitute. A new id that only repeats the ref is dropped, a `ref:` prefix on
a link end is removed, and an attribute the kind does not declare is omitted
and named in the receipt instead of refusing the batch. A ref used earlier in
this process still denotes that subject. When nothing is already in progress, the host draws the first newly finished
to-do as doing for a short moment, then commits the batch once with that to-do
done. The in-progress picture is not a revision and not a row: a refused batch
never shows it and writes nothing. The model is not asked to spend a call on
that flip. A later call that repeats the title of a to-do still in progress
settles that to-do.
Confirm only
with evidence. An identity value that turned out wrong is a new subject linked
to the old one, and the old one is retracted, so one current subject remains.
A lead linked in that call to a confirmed subject of the same kind is stored
retracted, whichever end it is on, including a stored lead named only by the
link. The guidance also says not to hand the same check to a worker, and
to stop when no to-do is open or doing. The kind list on the tool names
attributes and identity fields. A successful receipt returns the subject ids
and a link count, not every link.
Cite tool calls instead of copying results, and do not read the graph back
after a write that succeeded. It names no kind and no task.

## Automatic recording

The **Automatic graph recording** drawer in **Settings → Models → Optional AI
features** controls graph writes in ordinary turns. When disabled, the work
records panel and graph reads remain available. New turns freeze a read-only
tool surface and any later automatic commit checks the live preference. The
explicit replay action can still write while automatic recording is disabled.

## Digest

Every model request of a turn (manager and workers) carries a bounded digest as
a system message: the revision, counts by kind and status, the current counts
with retracted subjects left out, up to 12 open to-dos,
up to 12 latest subjects, and how many tool results this turn have not been
recorded since the last `update_graph` that actually committed. A read and a
refused write do not move that mark. It replaces the previous
digest instead of stacking. It is a record to check work against, not
instruction. When the manager offers a final answer while this turn still has
unrecorded tool results, that answer waits. The host asks once, in the same
turn, for one `update_graph` covering those results, and does not run the
tools again or invent the subjects. The answer is then kept even if that call
writes nothing. The allowance is one `model_retry` with reason
`graph_unrecorded`; a restart does not grant another. A planning turn, a turn
with the graph off, or a failed read or write of the recording allowance keeps
the original answer. A failed count read does the same. What is still
unrecorded appears in Trace.

## Surfaces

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
  `graph_merge` RPC takes the task and its confirmed project. Larger snapshots
  transfer in frame-sized chunks. The phone shows one complete owner and revision
  after all chunks in its data generation arrive. Transfer size depends on
  encoded details and relationships as well as subject count. See
  [mobile/README.md](../mobile/README.md).
- **Panel** — the 工作记录 / Work records tab: the graph on top (the EASM graph
  components, generalized), the ordered to-dos below. Clicking a to-do
  highlights its subject and the batch that settled it; clicking a subject
  filters the list to its to-dos. The panel does not edit rows. On a
  conversation, **Replay into the graph** adds new, paired file and Web tool
  results from completed source turns. File outputs provide file-to-directory
  links when the receipt or original call identifies an absolute location.
  Web results provide URL-to-host links for HTTP(S) addresses without userinfo
  or a query string. The host cites the original result event and commits each
  supported batch locally, without a model request or repeating the original
  tools. A source receipt already applied to this task is skipped.
  Existing committed graph records stay available in the append path. The
  explicit clear choice deletes them, including any records local replay
  cannot reconstruct, and starts with a fresh set of source receipts. Its
  confirmation is bound to the task graph and its receipt survives a restart
  of the same replay. Busy and planning conversations refuse either action.
- **Enrich from text** is a separate task action. It sends up to four excerpts
  of saved answers directly to generation in their original turn order,
  with at most 3,000 characters per excerpt. Stop cancels the active request.
  Generation uses low reasoning effort where supported, with a 3,072-token
  output budget and a 45-second deadline per request. It returns a JSON
  object containing source-specific fact and open-action proposals.
  Generation has no tools. A malformed, truncated, or timed-out response can
  split a batch. An exhausted single excerpt can retry with twice the
  output budget. A proposal refused by graph validation can retry once
  for that excerpt. Earlier commits remain visible if a later excerpt fails.
  The host binds added subjects and links to the original answer events
  from the request. Proposed subjects stay leads and suggested to-dos stay
  open. Running enrichment again offers completed answer excerpts that
  still lack a graph write receipt to the model. An omitted excerpt stays
  eligible, and an excerpt with a committed addition is skipped. The
  receipt tracks the source write, and the original answer remains the
  reference for checking a relationship and its conditions. Both replay
  actions are absent in project scope.
- **Trace** — `update_graph` and `read_graph` are ordinary tool events in the
  turn's timeline; `GET /api/trace/:turn` adds `graph_unrecorded` when the turn
  had the graph on. Semantic generation records the action, reason, source
  sequences and output budget in a `graph_enrichment_retry` event for each
  split, single-source repair, or budget increase.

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
- `internal/engine`: tools through the real Registry/HTTP adapter, digest, and
  the offline acceptance runs `TestAcceptance*` (exposure analysis; query
  refinement with a failed draft) that observe the progress timeline.
- `frontend` (vitest, Playwright `graph-panel.spec.ts`) and `mobile`
  (vitest, `e2e/work-records.spec.ts`).
- Evals: tasks `graph-exposure-analysis` and `graph-fofa-query` with the
  `graph_count` check; see [TESTING.md](TESTING.md#graph-evals).
- `make model-check` runs the models under `models/graph`.
