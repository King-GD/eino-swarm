# Work graph

The work graph stores subjects, links and ordered to-dos for a task or project.
The manager can save verified reusable findings during a task. The manager
and workers can read existing records. From Work records, the user can
replay supported tool evidence locally, request semantic enrichment from
saved answers, or merge committed records into a project.

Code: `internal/graph` (catalog, normalizers, request validation),
`internal/store/graph_*.go` (storage, merge, revisions), `internal/engine/graph_*.go`
(tools, digest, prompt), `internal/server/graph.go`, `internal/remote/graph.go`,
`frontend/src/components/app/graph` and `mobile/src/components/work-records.tsx`
(panels). The write protocol is model-checked in `models/graph/GraphStore.tla`,
the picture in `models/graph/GraphPicture.tla`, ordinary answer delivery in
`models/graph/GraphRecord.tla`, committed revisions in
`models/graph/GraphRevision.tla`, owner changes in `models/graph/GraphDelivery.tla`,
and extraction admission and receipts in `models/graph/GraphReplay.tla`.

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

**Mechanical repair.** The host treats a supplied id without the host-issued
prefix (`sj_` / `td_`) or a subject id that repeats its ref as an instruction
to create or merge by identity. It drops `null` and undeclared attributes.
Wrong-type values and unknown kinds still refuse. Each new subject uses its
local `ref` as a link endpoint in the same batch, with the single-subject
exception for an empty graph.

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

**Evidence.** Ordinary graph writes use `source_refs`, which the host resolves
to the caller's completed tool results. Stored tool calls using the legacy
`own_tool_call_ids` field still resolve through the same receipt checks.
Explicit extraction can cite `evidence` by conversation and event sequence or
by HTTP(S) URL. The host checks the citation's identity and scope. It excludes
graph-tool traffic. Evidence whose event disappears, for example after a rewind,
reads as unavailable. A later turn that reuses the sequence does not make the
old citation available. Each row retains up to 32 distinct citations, including
new citations that replace older entries once the row is full.

A subject's analysis state is not stored. It is derived in the front end from
its to-dos: no to-do → unanalysed (dashed ring), open or doing but not running
→ pending (dashed), a `doing` to-do while the turn runs → flowing dashed,
all settled → solid, `retracted` → greyed. A new to-do about a settled subject
reopens its ring without anyone writing a flag. With reduced motion the flowing
ring is a static dashed one.

## Reading, writing and extraction

With the graph enabled, a new ordinary turn offers `update_graph` to the
manager from its first request. The model decides whether a fact or relation
is worth keeping. The answer is admitted independently of graph coverage.
Workers, planning turns, and resumed turns that started read-only can read
existing records.

The ordinary write tool schema requires a `links` array. Submit a verified
relationship's subjects, links and citations in one call. Give each new subject
a `ref` and use it as `from` or `to`. An empty array is valid for edits that
need no links and for the sole subject of an empty graph. The catalog uses
`ip` with `attrs.ip` for IP literals and `address` for physical locations.
When an ordinary write creates an `address` subject containing an exact IP
literal, the host files it under `ip` and keeps the local ref and citations.

The model receives a `Graph source ref` header on recent text results it can
cite, or a `__zwai_graph_source_ref` field in a JSON object. These are present
only in the model request. Copy the numbers for supporting results into
`update_graph.source_refs`.
`read_graph({"sources":true})` provides a lookup for refs missing from the request. It
lists up to 16 eligible results, newest first, with their short numeric `ref`,
tool name and original call order (`call_seq`). Ref numbers stay stable when
newer results arrive.
The host checks the complete call and result within the caller's conversation,
agent generation and receipt scope before storing the citation. Invalid or
ambiguous citations refuse the batch, and exactly one eligible result can be
cited automatically if the field is omitted.

The sources read accepts an optional nonnegative `limit`, capped at 16. Zero
uses the default. Use a separate call for graph filters or pagination.
`kind_schema` is a separate read mode for one kind's full schema. The PC tool
row shows each supplied `read_graph` parameter and its value in the collapsed
summary.

The **Work graph** setting controls graph tools and the Work records panel.
Local replay and semantic enrichment are the only replay modes. Empty or
legacy model-walker modes are refused. Switching the graph off preserves
stored records and refuses pending writes. Older automatic recording keys are
ignored.

## Digest

Manager and worker requests with graph context enabled can carry one bounded
digest of existing records. It includes the revision, counts by kind and
status, up to 12 open to-dos and up to 12 recent subjects. It replaces the
previous digest and omits attribute values. Ordinary requests skip the count
of unrecorded results. That count remains available in Trace and never delays
an answer.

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
  The canvas places labels according to zoom, visible space, and overlap with
  nodes and other labels. Hovered, selected and to-do-highlighted nodes have
  priority. Clicking a to-do
  highlights its subject and the batch that settled it; clicking a subject
  filters the list to its to-dos. The panel does not edit rows. On a
  conversation, **Replay into the graph** adds new, paired file and Web tool
  results from completed source turns. File outputs provide file-to-directory
  links when the receipt or original call identifies an absolute location, and
  each directory links to its parent up to the first directory on that volume.
  The filesystem root is not a subject, so two volumes stay apart until a
  shared task link joins them. Web results provide URL-to-host links for
  HTTP(S) addresses without userinfo or a query string. Each such receipt also
  links its results to the task's replay anchor with `recorded_with`, meaning
  the connected subjects were kept for the same task. The initial anchor is
  the first subject by kind and name. Later runs reuse the destination of the
  first committed task link, including after interruption. The host cites
  the original result event and commits each supported batch locally, without
  a model request or repeating the original tools. The direct pair keeps its
  original receipt. Ancestors and `recorded_with` use a second receipt, so a
  graph written before those links existed is repaired the next time replay
  runs. A source whose connectivity receipt is already stored is skipped.
  Existing committed graph records stay available in the append path. The
  explicit clear choice deletes them, including any records local replay
  cannot reconstruct, and starts with a fresh set of source receipts. Its
  confirmation is bound to the task graph and its receipt survives a restart
  of the same replay. Both buttons stay disabled from submission until the
  conversation is idle, including after switching inspector tabs. Each
  action starts a dedicated graph turn. Busy and planning conversations
  refuse either action.
- **Enrich from text** is a separate task action. It sends up to four excerpts
  of saved answers directly to generation in their original turn order,
  with at most 3,000 characters per excerpt. Stop cancels the active request.
  Generation uses low reasoning effort where supported, with a 3,072-token
  output budget and a 45-second deadline per request. It returns a JSON
  object containing source-specific fact and open-action proposals.
  Generation has no tools. A malformed, truncated, or timed-out response can
  split a batch. A single excerpt with unparseable JSON gets one
  format-guided retry with the same budget. If that attempt also fails,
  the generation failure is reported for that excerpt. A single excerpt
  that first exhausts its output budget can retry with twice the budget.
  A proposal refused by graph validation can retry once for that excerpt.
  Earlier commits remain visible if a later excerpt fails.
  The host binds added subjects and links to the original answer events
  from the request. Proposed subjects stay leads and suggested to-dos stay
  open. Running enrichment again offers completed answer excerpts that
  still lack a graph write receipt to the model. An omitted excerpt stays
  eligible, and an excerpt with a committed addition is skipped. The
  receipt tracks the source write, and the original answer remains the
  reference for checking a relationship and its conditions. Both replay
  actions are absent in project scope.
- **Trace** — `update_graph` and `read_graph` calls appear
  in the tool timeline; `GET /api/trace/:turn` adds `graph_unrecorded` when the turn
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
- `internal/engine`: real Registry/HTTP regressions exercise evidence-backed
  writes chosen by the manager, direct answer delivery, read-only planning,
  digests and explicit extraction.
- `frontend` (vitest, Playwright `graph-panel.spec.ts`) and `mobile`
  (vitest, `e2e/work-records.spec.ts`).
- Evals: tasks `graph-exposure-analysis` and `graph-fofa-query` with the
  `graph_count` check; see [TESTING.md](TESTING.md#graph-evals).
- `make model-check` runs the models under `models/graph`.
