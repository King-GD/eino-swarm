package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// The model controls the argument text and nothing else. A malformed, padded
// or unknown-field call must come back as repairable feedback, never as a
// partial write.
// A lead linked to a confirmed subject of the same kind would show two current
// things. Peers that are both still leads stay current, and a lead linked to
// another kind stays a lead.
func TestLeadLinkedToConfirmedSameKindIsRetracted(t *testing.T) {
	batch := graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "keep", Kind: "ip", Status: graph.StatusConfirmed, Attrs: map[string]any{"ip": "203.0.113.10"}},
			{Ref: "old", Kind: "ip", Status: graph.StatusLead, Attrs: map[string]any{"ip": "203.0.113.11"}},
			{Ref: "peer", Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.12"}},
			{Ref: "other", Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.13"}},
			{Ref: "host", Kind: "domain", Status: graph.StatusConfirmed, Attrs: map[string]any{"domain": "example.test"}},
		},
		Links: []graph.LinkInput{
			{From: "old", To: "keep", Rel: "earlier"},
			{From: "peer", To: "other", Rel: "same_network"},
			{From: "old", To: "host", Rel: "resolved"},
		},
	}
	retractLeadsLinkedToConfirmed(&batch, nil)
	status := map[string]string{}
	for _, subject := range batch.Subjects {
		status[subject.Ref] = subject.Status
	}
	if status["old"] != graph.StatusRetracted || status["keep"] != graph.StatusConfirmed || status["peer"] != "" || status["other"] != "" || status["host"] != graph.StatusConfirmed {
		t.Fatalf("statuses=%v", status)
	}
	known := map[string]knownSubject{"sj_keep": {Kind: "ip", Status: graph.StatusConfirmed}}
	later := graph.Batch{
		Subjects: []graph.SubjectInput{{Ref: "next", Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.14"}}},
		Links:    []graph.LinkInput{{From: "next", To: "sj_keep", Rel: "earlier"}},
	}
	retractLeadsLinkedToConfirmed(&later, known)
	if later.Subjects[0].Status != graph.StatusRetracted {
		t.Fatalf("a lead linked to an existing confirmed subject stayed %q", later.Subjects[0].Status)
	}
	// The arrow points the other way. The lead is still the subject to retract.
	reversed := graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "keep", Kind: "ip", Status: graph.StatusConfirmed, Attrs: map[string]any{"ip": "203.0.113.10"}},
			{Ref: "old", Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.11"}},
			{Ref: "other", Kind: "domain", Attrs: map[string]any{"domain": "example.test"}},
		},
		Links: []graph.LinkInput{
			{From: "keep", To: "old", Rel: "replaced"},
			{From: "keep", To: "other", Rel: "resolved"},
		},
	}
	retractLeadsLinkedToConfirmed(&reversed, nil)
	if reversed.Subjects[1].Status != graph.StatusRetracted || reversed.Subjects[2].Status != "" {
		t.Fatalf("reversed statuses=%+v", reversed.Subjects)
	}
	// A stored lead that the call only names on the link is retracted too.
	stored := graph.Batch{Links: []graph.LinkInput{{From: "sj_keep", To: "sj_old", Rel: "replaced"}}}
	retractLeadsLinkedToConfirmed(&stored, map[string]knownSubject{
		"sj_keep": {Kind: "ip", Status: graph.StatusConfirmed},
		"sj_old":  {Kind: "ip", Status: graph.StatusLead},
	})
	if len(stored.Subjects) != 1 || stored.Subjects[0].ID != "sj_old" || !stored.Subjects[0].HostRetract || stored.Subjects[0].Version != 0 {
		t.Fatalf("stored lead was not a status-only retract: %+v", stored.Subjects)
	}
}

// The model chooses which end of a link is which. A lead on either end of a
// same-kind confirmed subject is stored retracted, including one the call only
// names on the link, and its attributes stay.
func TestLeadOnEitherEndIsStoredRetractedWithoutAVersion(t *testing.T) {
	e := newTestEngine(t)
	thread, err := e.CreateThread("versions", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := &store.Turn{ThreadID: thread.ID, GraphTools: true}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	apply := func(callID string, batch graph.Batch) graph.Result {
		t.Helper()
		known, err := e.knownGraphSubjects(t.Context(), thread.ID, &batch)
		if err != nil {
			t.Fatal(err)
		}
		retractLeadsLinkedToConfirmed(&batch, known)
		hash, err := store.HashGraphBatch(batch)
		if err != nil {
			t.Fatal(err)
		}
		result, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{
			ThreadID: thread.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID,
			CurrentToolCallID: callID, ReceiptKey: callID, ReceiptHash: hash,
		}, batch)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	// Seed a confirmed subject as it would exist in a graph from an older release.
	seed, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: thread.ID, TurnID: turn.ID}, graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "keep", Kind: "ip", Status: graph.StatusConfirmed, Attrs: map[string]any{"ip": "203.0.113.10"}},
			{Ref: "old", Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.11"}},
		},
		Links:    []graph.LinkInput{{From: "keep", To: "old", Rel: "replaced"}},
		Evidence: []graph.Evidence{{URL: "https://records.example.test/run"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	keep, old := seed.Subjects[0].ID, seed.Subjects[1].ID
	apply("arrow", graph.Batch{Links: []graph.LinkInput{{From: keep, To: old, Rel: "replaced"}}})
	heldResult := apply("held", graph.Batch{
		Subjects: []graph.SubjectInput{{Ref: "held", Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.12", "country": "A"}}},
		Links:    []graph.LinkInput{{From: "held", To: old, Rel: "same_network"}},
	})
	heldID := heldResult.Subjects[0].ID
	apply("named-on-the-link", graph.Batch{Links: []graph.LinkInput{{From: keep, To: heldID, Rel: "replaced"}}})
	view, err := e.store.ReadGraph(context.Background(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil {
		t.Fatal(err)
	}
	byIP := map[string]store.GraphSubject{}
	for _, subject := range view.Subjects {
		byIP[fmt.Sprint(subject.Attrs["ip"])] = subject
	}
	if byIP["203.0.113.10"].Status != graph.StatusConfirmed || byIP["203.0.113.11"].Status != graph.StatusRetracted {
		t.Fatalf("arrow statuses=%v %v", byIP["203.0.113.10"].Status, byIP["203.0.113.11"].Status)
	}
	held := byIP["203.0.113.12"]
	if held.Status != graph.StatusRetracted || held.Attrs["country"] != "A" {
		t.Fatalf("a lead named only on the link stayed %+v", held)
	}
}

func TestPreviewShowsAStoredLeadRetractedBeforeCommit(t *testing.T) {
	frame := previewGraph(store.GraphView{Subjects: []store.GraphSubject{
		{ID: "sj_old", Kind: "ip", Status: graph.StatusLead, Attrs: map[string]any{"ip": "203.0.113.11", "country": "A"}},
		{ID: "sj_keep", Kind: "ip", Status: graph.StatusConfirmed, Attrs: map[string]any{"ip": "203.0.113.10"}},
	}}, graph.Batch{Subjects: []graph.SubjectInput{
		{ID: "sj_old", HostRetract: true},
		{ID: "sj_keep", HostRetract: true},
	}})
	if frame.Subjects[0].Status != graph.StatusRetracted || frame.Subjects[0].Attrs["country"] != "A" || frame.Subjects[1].Status != graph.StatusConfirmed {
		t.Fatalf("preview=%+v", frame.Subjects)
	}
}

func TestPreviewResolvesBatchRefsBeforeDrawingLinksAndTodos(t *testing.T) {
	base := store.GraphView{Subjects: []store.GraphSubject{{ID: "sj_shadowed", Kind: "ip"}, {ID: "sj_existing", Kind: "ip"}}}
	batch := graph.Batch{
		Subjects: []graph.SubjectInput{
			{Ref: "sj_shadowed", Kind: "ip", Attrs: map[string]any{"ip": "192.0.2.25"}},
			{ID: "sj_existing", Ref: "existing"},
		},
		Links: []graph.LinkInput{{From: "sj_shadowed", To: "existing", Rel: "observed_with"}},
		Todos: []graph.TodoInput{{Title: "Verify the new subject", About: "sj_shadowed", Status: graph.TodoDone}},
	}
	frame := previewGraph(base, batch)
	if len(frame.Subjects) != 3 || len(frame.Links) != 1 || len(frame.Todos) != 1 {
		t.Fatalf("incomplete preview: %+v", frame)
	}
	id := frame.Subjects[2].ID
	if id == "sj_shadowed" || frame.Links[0].FromID != id || frame.Links[0].ToID != "sj_existing" || frame.Todos[0].About != id {
		t.Fatalf("preview leaked a batch ref into durable identity: %+v", frame)
	}
	for len(base.Subjects) < store.GraphMaxRows {
		base.Subjects = append(base.Subjects, store.GraphSubject{ID: fmt.Sprintf("sj_%d", len(base.Subjects))})
	}
	clipped := previewGraph(base, batch)
	if !clipped.More || len(clipped.Links) != 0 || clipped.Todos[0].About != "" {
		t.Fatalf("off-page preview attached to a shadowed subject: more=%v links=%+v about=%q", clipped.More, clipped.Links, clipped.Todos[0].About)
	}
}

func TestGraphPreviewKeepsOneRelationshipUntilItsCorrectionCommits(t *testing.T) {
	base := store.GraphView{
		Subjects: []store.GraphSubject{{ID: "sj_first"}, {ID: "sj_second"}},
		Links:    []store.GraphLink{{ID: "lk_original", FromID: "sj_first", ToID: "sj_second", Rel: "related_to", Version: 1}},
	}
	batch := graph.Batch{Links: []graph.LinkInput{{
		ID: "lk_original", From: "sj_first", To: "sj_second", Rel: "related_to", Version: 1, Status: graph.LinkSuperseded,
	}}}
	if actual := previewGraph(base, batch).Links; len(actual) != 1 || actual[0].ID != "lk_original" || actual[0].Version != 1 {
		t.Fatalf("uncommitted correction should leave a single original relationship: %+v", actual)
	}
}

func TestIllFormedEvidenceIsDroppedAndOwnResultsAreCited(t *testing.T) {
	batch := graph.Batch{Evidence: []graph.Evidence{{URL: "file:///tmp/report.json", Label: "the file"}}}
	prepareGraphEvidence(&batch)
	if len(batch.Evidence) != 0 || !batch.CiteOwnResults {
		t.Fatalf("ill-formed evidence stayed: %+v", batch)
	}
	kept := graph.Batch{Evidence: []graph.Evidence{{URL: "https://records.example.test/run"}}}
	prepareGraphEvidence(&kept)
	if len(kept.Evidence) != 1 || kept.CiteOwnResults {
		t.Fatalf("a usable address was replaced: %+v", kept)
	}
	named := graph.Batch{OwnToolCallIDs: []string{"call-1"}}
	prepareGraphEvidence(&named)
	if named.CiteOwnResults || len(named.OwnToolCallIDs) != 1 {
		t.Fatalf("an explicit tool-call citation was replaced: %+v", named)
	}
}

func TestGraphToolArgumentsAreStrictlyDecoded(t *testing.T) {
	var batch graph.Batch
	if err := decodeGraphArgs("  ", &batch); err != nil {
		t.Fatalf("blank arguments are an empty object: %v", err)
	}
	for name, args := range map[string]string{
		"unknown field":  `{"subjects":[],"colour":"red"}`,
		"not json":       `{`,
		"trailing value": `{"todos":[{"title":"x"}]} {"todos":[]}`,
	} {
		err := decodeGraphArgs(args, &batch)
		if !errors.Is(err, graph.ErrInvalid) || !isGraphFeedback(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if isGraphFeedback(errors.New("disk full")) {
		t.Error("a storage failure is not something the model can repair")
	}
	for _, err := range []error{graph.ErrConflict, store.ErrNotFound, ErrGraphDisabled} {
		if !isGraphFeedback(fmt.Errorf("wrapped: %w", err)) {
			t.Errorf("%v must read as feedback", err)
		}
	}
}

// A read result is bounded by whole rows: cutting JSON mid-row would hand the
// model text it cannot parse, so rows drop and More says so.
func TestGraphReadReplyShrinksByWholeRowsAndSaysThereIsMore(t *testing.T) {
	reply := &graphReadReply{
		Subjects: []graphReadSubject{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "d"}},
		Links:    []graphReadLink{{From: "a", To: "b"}, {From: "b", To: "c"}},
	}
	steps := 0
	for reply.shrink() {
		steps++
	}
	if len(reply.Links) != 0 || len(reply.Subjects) != 1 || !reply.More || steps < 3 {
		t.Fatalf("after shrinking: %d subjects, %d links, more=%v, %d steps", len(reply.Subjects), len(reply.Links), reply.More, steps)
	}
	todos := &graphReadReply{Todos: []graphReadTodo{{ID: "1"}, {ID: "2"}, {ID: "3"}}}
	for todos.shrink() {
	}
	if len(todos.Todos) != 1 || !todos.More {
		t.Fatalf("to-dos: %+v", todos)
	}
	if (&graphReadReply{}).shrink() {
		t.Fatal("an empty reply has nothing to drop")
	}
}

func TestGraphReplyShowsACredentialOnlyInTheByIDRead(t *testing.T) {
	view := store.GraphView{Revision: 3, Total: 1, Subjects: []store.GraphSubject{{
		ID: "sj_1", Kind: "repo", Name: "acme/app", Status: "lead", Version: 1,
		Attrs: map[string]any{"path": "acme/app", "credential": fakeGraphCredential},
	}}, Links: []store.GraphLink{{FromID: "sj_1", ToID: "sj_2", Rel: "uses"}}, Todos: []store.GraphTodo{{ID: "td_1", Title: "look", About: "sj_1", Status: "open", Version: 1}}}
	list, one := graphReply(view, ""), graphReply(view, "sj_1")
	if _, leaked := list.Subjects[0].Attrs["credential"]; leaked || len(list.Subjects[0].Credentials) != 1 {
		t.Fatalf("list read: %+v", list.Subjects[0])
	}
	if one.Subjects[0].Attrs["credential"] != fakeGraphCredential || len(one.Subjects[0].Credentials) != 0 {
		t.Fatalf("by-id read: %+v", one.Subjects[0])
	}
	if len(list.Links) != 1 || list.Links[0].Rel != "uses" || len(list.Todos) != 1 || list.Todos[0].About != "sj_1" {
		t.Fatalf("links and to-dos were not projected: %+v", list)
	}
}

func TestPreviewFrameIsVisibleWithoutACommitAndThenGoesAway(t *testing.T) {
	e := newTestEngine(t)
	thread, err := e.CreateThread("preview", "", "")
	if err != nil {
		t.Fatal(err)
	}
	const secret = "fake-credential-for-preview"
	frame := previewGraph(store.GraphView{OwnerID: thread.ID}, graph.Batch{
		Todos:    []graph.TodoInput{{Ref: "t", Title: "Record the finding", Status: graph.TodoDone}},
		Subjects: []graph.SubjectInput{{Ref: "r", Kind: "repo", Attrs: map[string]any{"path": "acme/app", "credential": secret}}},
	})
	e.showGraphPreview(thread.ID, frame)
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1, Preview: true})
	if err != nil {
		t.Fatal(err)
	}
	if view.Revision != 0 || len(view.Todos) != 1 || view.Todos[0].Status != graph.TodoDoing {
		t.Fatalf("preview=%+v", view)
	}
	if len(view.Subjects) != 1 || view.Subjects[0].Attrs["path"] != "acme/app" {
		t.Fatalf("subjects=%+v", view.Subjects)
	}
	if _, leaked := view.Subjects[0].Attrs["credential"]; leaked || strings.Contains(view.Subjects[0].Name, secret) {
		t.Fatalf("preview leaked a credential: %+v", view.Subjects[0])
	}
	if _, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{ID: "r"}); !errors.Is(err, store.ErrGraphNotFound) {
		t.Fatalf("a by-id read used the preview: %v", err)
	}
	e.clearGraphPreview(thread.ID)
	after, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || len(after.Todos) != 0 || len(after.Subjects) != 0 || after.Revision != 0 {
		t.Fatalf("after clear=%+v err=%v", after, err)
	}
}

func TestGraphWritesAreRefusedWithoutTrustedRuntimeProvenance(t *testing.T) {
	e := newTestEngine(t)
	turn := &store.Turn{ID: "tn_x", ThreadID: "th_x", GraphTools: true}
	cancelled, cancel := context.WithCancelCause(context.Background())
	cancel(errors.New("stopped by a person"))
	if _, _, err := e.graphCaller(cancelled, turn); err == nil || !strings.Contains(err.Error(), "stopped by a person") {
		t.Errorf("a cancelled call must carry its cause: %v", err)
	}
	if _, _, err := e.graphCaller(context.Background(), &store.Turn{ID: "tn_x"}); !errors.Is(err, ErrGraphDisabled) {
		t.Errorf("a turn that froze the graph off: %v", err)
	}
	if _, _, err := e.graphCaller(context.Background(), turn); err == nil || !strings.Contains(err.Error(), "trusted turn owner") {
		t.Errorf("no owner in the context: %v", err)
	}
	owned := context.WithValue(context.Background(), historyReadOwnerKey{}, historyReadOwner{ThreadID: "th_other", TurnID: "tn_x"})
	if _, _, err := e.graphCaller(owned, turn); err == nil || !strings.Contains(err.Error(), "trusted turn owner") {
		t.Errorf("an owner of another thread: %v", err)
	}
	owned = context.WithValue(context.Background(), historyReadOwnerKey{}, historyReadOwner{ThreadID: "th_x", TurnID: "tn_x"})
	if _, _, err := e.graphCaller(owned, turn); err == nil || !strings.Contains(err.Error(), "actual agent invocation") {
		t.Errorf("no agent identity: %v", err)
	}
	planReplay := *turn
	planReplay.GraphReplay, planReplay.GraphReadOnly = true, true
	if _, err := e.updateGraphTool(owned, &planReplay, `{}`); err == nil || !strings.Contains(err.Error(), "actual agent invocation") {
		t.Errorf("a read-only graph job without an agent identity was accepted: %v", err)
	}
	if _, err := e.readGraphTool(cancelled, turn, `{}`); err == nil {
		t.Error("a cancelled read succeeded")
	}
	if _, err := e.readGraphTool(context.Background(), &store.Turn{ID: "tn_x"}, `{}`); !errors.Is(err, ErrGraphDisabled) {
		t.Errorf("read with the graph off: %v", err)
	}
	if _, err := e.readGraphTool(context.Background(), turn, `{}`); err == nil {
		t.Error("a read without a trusted owner succeeded")
	}
	if _, err := e.readGraphTool(owned, turn, `{"offset":-1}`); !errors.Is(err, graph.ErrInvalid) {
		t.Errorf("negative offset: %v", err)
	}
	if _, err := e.readGraphTool(owned, turn, `{"colour":"red"}`); !errors.Is(err, graph.ErrInvalid) {
		t.Errorf("unknown read field: %v", err)
	}
	for args, hint := range map[string]string{
		`{"sources":true,"offset":1}`:                  "only sources and optional limit",
		`{"sources":true,"limit":-1}`:                  "limit must be nonnegative",
		`{"kind_schema":"domain","id":"incompatible"}`: "separate read_graph call",
		`{"kind_schema":"missing"}`:                    "unknown graph kind",
	} {
		if _, err := e.readGraphTool(owned, turn, args); !errors.Is(err, graph.ErrInvalid) || !strings.Contains(err.Error(), hint) {
			t.Errorf("invalid read_graph mode %s should explain %q: %v", args, hint, err)
		}
	}
	schema, err := e.readGraphTool(owned, turn, `{"kind_schema":"domain"}`)
	if err != nil || !strings.Contains(schema, `"id":"domain"`) || !strings.Contains(schema, `"keys"`) {
		t.Errorf("on-demand catalog: response=%s err=%v", schema, err)
	}
	if _, err := e.readGraphTool(owned, turn, `{"sources":true}`); err == nil || !strings.Contains(err.Error(), "actual agent invocation") {
		t.Errorf("receipt lookup did not require trusted agent provenance: %v", err)
	}
}

// A late write must not recreate state for a turn that a rewind removed or a
// settings change switched off, and must not outlive a cancellation.
func TestGraphWriteLockRefusesDroppedTurnsDisabledGraphAndCancellation(t *testing.T) {
	e := newTestEngine(t)
	unlock, err := e.lockGraphWrite(context.Background(), "tn_live")
	if err != nil {
		t.Fatal(err)
	}
	unlock()

	e.recordMu.Lock()
	e.droppedTurns["tn_rewound"] = struct{}{}
	e.recordMu.Unlock()
	if _, err := e.lockGraphWrite(context.Background(), "tn_rewound"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("rewound turn: %v", err)
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(errors.New("handoff"))
	if _, err := e.lockGraphWrite(ctx, "tn_live"); err == nil || !strings.Contains(err.Error(), "handoff") {
		t.Errorf("cancelled: %v", err)
	}
	// Both locks must be free again after every refusal.
	unlock, err = e.lockGraphWrite(context.Background(), "tn_live")
	if err != nil {
		t.Fatalf("a refusal left a lock held: %v", err)
	}
	unlock()

	e.configUpdateMu.Lock()
	e.cfg.Swarm.Graph = false
	e.configUpdateMu.Unlock()
	if _, err := e.lockGraphWrite(context.Background(), "tn_live"); !errors.Is(err, ErrGraphDisabled) {
		t.Errorf("graph switched off: %v", err)
	}
}

func TestPanelReadsRefuseUnknownOwnersAndNeverReturnCredentials(t *testing.T) {
	e := newTestEngine(t)
	ctx := context.Background()
	if _, err := e.ReadThreadGraph(ctx, "th_missing", store.GraphQuery{}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown thread: %v", err)
	}
	if _, err := e.ThreadGraphRevision(ctx, "th_missing"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown thread revision: %v", err)
	}
	if _, err := e.ReadProjectGraph(ctx, "pr_missing", store.GraphQuery{}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown project: %v", err)
	}
	project, err := e.CreateProject("Graph panel", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	view, err := e.ReadProjectGraph(ctx, project.ID, store.GraphQuery{All: true})
	if err != nil || view.OwnerID != project.ID || len(view.Subjects) != 0 {
		t.Fatalf("empty project graph: %+v, %v", view, err)
	}
	thread, err := e.CreateThread("Panel", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if rev, err := e.ThreadGraphRevision(ctx, thread.ID); err != nil || rev != 0 {
		t.Fatalf("a graph nothing was written to has revision 0: %d, %v", rev, err)
	}
	member, err := e.CreateThread("Member", "", project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := e.MergeTaskGraph(ctx, member.ID, project.ID); err != nil || got.OwnerID != project.ID || got.Changed {
		t.Fatalf("empty task merge: %+v %v", got, err)
	}
	if err := e.cfg.Update(func(c *config.Config) error {
		c.Swarm.Graph = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.MergeTaskGraph(ctx, member.ID, project.ID); !errors.Is(err, ErrGraphDisabled) {
		t.Fatalf("graph-disabled merge: %v", err)
	}

}

// Stored receipts survive the upgrade: the payload boundary is the marker or
// either generation of tool name, never a guess from the result text.
func TestStoredGraphPayloadIsRecognisedByMarkerOrEitherToolGeneration(t *testing.T) {
	for _, name := range []string{ToolUpdateGraph, ToolReadGraph, "record_work", "read_work"} {
		if !isWorkRecordTool(name) {
			t.Errorf("%s is graph traffic", name)
		}
	}
	if isWorkRecordTool("exec") {
		t.Error("an unrelated tool was classified as graph traffic")
	}
	marked := restoredToolReceipt("{}", "call", true)
	plain := restoredToolReceipt("{}", "call", false)
	named := schema.ToolMessage("{}", "call")
	named.ToolName = ToolReadGraph
	if !workRecordToolResult(marked) || workRecordToolResult(plain) || !workRecordToolResult(named) {
		t.Fatalf("marked=%v plain=%v named=%v", workRecordToolResult(marked), workRecordToolResult(plain), workRecordToolResult(named))
	}
	if workRecordToolResult(schema.UserMessage("{}")) {
		t.Error("only a tool result can be graph payload")
	}
}

// A copied ref, a ref: prefix and an attribute the kind does not declare used
// to refuse the whole batch and make the model send it again.
func TestGraphBatchRepairsRefCopiesAndUnknownAttributes(t *testing.T) {
	e := &Engine{graphRefs: map[string]map[string]string{"owner": {"example-corp": "sj_known"}}}
	batch := graph.Batch{
		Subjects: []graph.SubjectInput{{
			ID: "draft", Ref: "draft", Kind: "fofa_query",
			Attrs: map[string]any{"query": `title="x"`, "note": "extra"},
		}},
		Links: []graph.LinkInput{{From: "ref:draft", To: "draft", Rel: "earlier"}},
	}
	dropped := e.relaxGraphBatch("owner", &batch)
	if batch.Subjects[0].ID != "" || batch.Subjects[0].Attrs["note"] != nil {
		t.Fatalf("subject was not repaired: %+v", batch.Subjects[0])
	}
	if batch.Links[0].From != "draft" || batch.Links[0].To != "draft" {
		t.Fatalf("a ref in this batch was rewritten: %+v", batch.Links[0])
	}
	if len(dropped) != 1 || dropped[0] != "fofa_query.note" {
		t.Fatalf("omitted=%v", dropped)
	}
	later := graph.Batch{Links: []graph.LinkInput{{From: "example-corp", To: "sj_other", Rel: "owns"}}}
	e.relaxGraphBatch("owner", &later)
	if later.Links[0].From != "sj_known" {
		t.Fatalf("an earlier ref was not the stored id: %+v", later.Links[0])
	}
}

// A name the model chose for a new subject or to-do, an empty evidence list and
// repeated omitted attributes used to refuse the batch or bloat its receipt.
func TestGraphBatchTreatsInventedIdsAsNewAndDeduplicatesOmissions(t *testing.T) {
	e := &Engine{}
	batch := graph.Batch{
		Subjects: []graph.SubjectInput{
			{ID: "company-example", Version: 3, Ref: "company", Kind: "company", Attrs: map[string]any{"name": "x", "reg_no": nil}},
			{ID: "sj_real", Version: 2, Kind: "company", Status: "confirmed"},
			{Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.1", "cloud": "a"}},
			{Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.2", "cloud": "b"}},
		},
		Todos:          []graph.TodoInput{{ID: "todo-1", Version: 2, Title: "t"}, {ID: "td_real", Version: 4, Status: "done"}},
		OwnToolCallIDs: []string{},
	}
	prepareGraphEvidence(&batch)
	dropped := e.relaxGraphBatch("owner", &batch)
	if batch.Subjects[0].ID != "" || batch.Subjects[0].Version != 0 || len(batch.Subjects[0].Attrs) != 1 {
		t.Fatalf("invented subject id kept: %+v", batch.Subjects[0])
	}
	if batch.Subjects[1].ID != "sj_real" || batch.Subjects[1].Version != 2 {
		t.Fatalf("a real id was changed: %+v", batch.Subjects[1])
	}
	if batch.Todos[0].ID != "" || batch.Todos[0].Version != 0 || batch.Todos[1].ID != "td_real" || batch.Todos[1].Version != 4 {
		t.Fatalf("to-ids: %+v", batch.Todos)
	}
	if len(dropped) != 1 || dropped[0] != "ip.cloud" {
		t.Fatalf("omitted=%v", dropped)
	}
	if batch.OwnToolCallIDs != nil || !batch.CiteOwnResults {
		t.Fatalf("an empty id list blocked citing the caller's results: %+v", batch)
	}
}

func TestGraphNormalizesOnlyIPLiteralCreates(t *testing.T) {
	subjects := []graph.SubjectInput{
		{Ref: "host", Kind: "address", Attrs: map[string]any{"address": " ::ffff:192.0.2.5 ", "note": "observed"}},
		{Kind: "address", Attrs: map[string]any{"address": "5 Example Road"}},
		{ID: "sj_existing", Kind: "address", Attrs: map[string]any{"address": "192.0.2.6"}},
		{Kind: "address", Attrs: map[string]any{"address": "[2001:db8::1]:443"}},
		{Kind: "domain", Attrs: map[string]any{"domain": "example.test"}},
	}
	normalizeGraphAddressLiterals(subjects)
	got := subjects[0]
	if got.Ref != "host" || got.Kind != "ip" || got.Attrs["ip"] != "192.0.2.5" ||
		got.Attrs["address"] != nil || got.Attrs["note"] != "observed" {
		t.Fatalf("IP classification lost identity or metadata: %+v", got)
	}
	for i, want := range []string{"address", "address", "address", "domain"} {
		if got := subjects[i+1]; got.Kind != want || got.Attrs["ip"] != nil {
			t.Errorf("subject outside the repair scope changed: %+v", got)
		}
	}
}
