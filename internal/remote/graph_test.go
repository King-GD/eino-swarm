package remote

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/backup"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func graphWrite(t *testing.T, st *store.Store, thread, project string, batch graph.Batch) graph.Result {
	t.Helper()
	turn := &store.Turn{ThreadID: thread, ProjectID: project, GraphTools: true}
	if err := st.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	res, _, err := st.ApplyGraph(context.Background(), store.GraphCaller{ThreadID: thread, TurnID: turn.ID, AgentID: "manager"}, batch)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestPhoneGraphEnrichmentNegotiatesSubjectsAndLinks(t *testing.T) {
	e := testEngine(t)
	relay := newFollowupRelay(t, e)
	if meta := relay.rpc(t, Request{ID: "mode-meta", Op: OpMeta}); !meta.OK || !meta.GraphBasicAvailable {
		t.Fatalf("subjects and links not advertised: %+v", meta)
	}
	for _, tc := range []struct{ mode, want string }{
		{graph.EnrichmentModeSubjectsAndLinks, store.GraphSemanticBasicMode},
		{"", "semantic"},
	} {
		thread, err := e.CreateThread("Graph enrichment", "", "")
		if err != nil {
			t.Fatal(err)
		}
		for _, req := range []Request{
			{ID: "unknown-" + tc.want, Op: OpGraphEnrich, ThreadID: thread.ID, GraphEnrichmentMode: "unknown"},
			{ID: "local-" + tc.want, Op: OpGraphExtract, ThreadID: thread.ID, GraphEnrichmentMode: graph.EnrichmentModeSubjectsAndLinks},
		} {
			if refused := relay.rpc(t, req); refused.OK || refused.Code != "bad_request" {
				t.Fatalf("mismatched mode accepted: %+v", refused)
			}
		}
		got := relay.rpc(t, Request{ID: "mode-" + tc.want, Op: OpGraphEnrich, ThreadID: thread.ID, GraphEnrichmentMode: tc.mode})
		if !got.OK || got.TurnID == "" {
			t.Fatalf("enrichment not admitted: %+v", got)
		}
		turn, err := e.Store().GetTurn(got.TurnID)
		if err != nil || turn.GraphReplayMode != tc.want || turn.GraphClear {
			t.Fatalf("graph mode %q: turn=%+v err=%v", tc.mode, turn, err)
		}
	}
	if err := e.Config().Update(func(cfg *config.Config) error {
		cfg.Swarm.Graph = false
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if meta := relay.rpc(t, Request{ID: "mode-disabled", Op: OpMeta}); !meta.OK || meta.GraphBasicAvailable {
		t.Fatalf("disabled graph still advertised subjects and links: %+v", meta)
	}
}

// The phone polls with the revision it holds. An unchanged graph costs one
// small frame, a credential never leaves the host, and a graph that cannot
// fit a frame is refused instead of drawn half.
func TestPhoneGraphPollReturnsOnlyChangesAndNeverACredential(t *testing.T) {
	e := testEngine(t)
	th, err := e.CreateThread("graph", "", "")
	if err != nil {
		t.Fatal(err)
	}
	seeded := graphWrite(t, e.Store(), th.ID, "", graph.Batch{Subjects: []graph.SubjectInput{
		{Kind: "repo", Attrs: map[string]any{"path": "acme/app", "credential": "fake-phone-credential"}}}})
	call := func(req Request) Response {
		req.Op = OpGraph
		return Handle(e, config.RemoteConfig{}, req, "relay", "session")
	}
	first := call(Request{ID: "1", ThreadID: th.ID})
	if !first.OK || first.DataGeneration == nil || first.Graph == nil || first.Graph.Revision != 1 || len(first.Graph.Subjects) != 1 {
		t.Fatalf("first=%+v", first)
	}
	raw, _ := json.Marshal(first)
	if strings.Contains(string(raw), "fake-phone-credential") {
		t.Fatal("a credential reached the phone")
	}
	same := call(Request{ID: "2", ThreadID: th.ID, Since: first.Graph.Revision, GraphOwner: first.Graph.Owner})
	if !same.OK || same.DataGeneration == nil || *same.DataGeneration != *first.DataGeneration || !same.Graph.Unchanged || len(same.Graph.Subjects) != 0 {
		t.Fatalf("unchanged poll=%+v", same)
	}
	graphWrite(t, e.Store(), th.ID, "", graph.Batch{
		Subjects: []graph.SubjectInput{{Ref: "addr", Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.20"}}},
		Links:    []graph.LinkInput{{From: "addr", To: seeded.Subjects[0].ID, Rel: "served_from"}},
	})
	next := call(Request{ID: "3", ThreadID: th.ID, Since: first.Graph.Revision})
	if next.Graph.Unchanged || next.Graph.Revision != 2 || len(next.Graph.Subjects) != 2 {
		t.Fatalf("after a commit=%+v", next)
	}
	for name, req := range map[string]Request{
		"neither scope":  {ID: "4"},
		"both scopes":    {ID: "5", ThreadID: th.ID, ProjectID: "pr_x"},
		"negative since": {ID: "6", ThreadID: th.ID, Since: -1},
	} {
		if got := call(req); got.OK || got.Code != "bad_request" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := call(Request{ID: "7", ThreadID: "th_missing"}); got.OK || got.Code != "not_found" {
		t.Errorf("missing conversation: %+v", got)
	}
	if got := call(Request{ID: "8", ProjectID: "pr_missing"}); got.OK || got.Code != "not_found" {
		t.Errorf("missing project: %+v", got)
	}
}

func TestPhoneGraphRefusesWhatDoesNotFitAFrame(t *testing.T) {
	e := testEngine(t)
	th, err := e.CreateThread("big graph", "", "")
	if err != nil {
		t.Fatal(err)
	}
	// Each result is legal and the results alone exceed the frame budget.
	// This reaches the real encoder without depending on catalog heuristics
	// for lengthy subject names.
	todos := make([]graph.TodoInput, plaintextBudget()/graph.MaxResult+1)
	for i := range todos {
		todos[i] = graph.TodoInput{
			Title: fmt.Sprintf("Check %d", i+1), Status: graph.TodoFailed, Result: strings.Repeat("x", graph.MaxResult),
		}
	}
	graphWrite(t, e.Store(), th.ID, "", graph.Batch{Todos: todos})
	got := Handle(e, config.RemoteConfig{}, Request{Op: OpGraph, ID: "big", ThreadID: th.ID}, "relay", "session")
	if got.OK || got.Code != "graph_too_large" {
		t.Fatalf("an oversized graph was not refused: ok=%v code=%q", got.OK, got.Code)
	}
}

func TestPhoneGraphReadsALargeSnapshotWithOnlyOneSubjectOverPairlink(t *testing.T) {
	e := testEngine(t)
	thread, err := e.CreateThread("graph transfer", "", "")
	if err != nil {
		t.Fatal(err)
	}
	batch := graph.Batch{Subjects: []graph.SubjectInput{{Kind: "repo", Attrs: map[string]any{"path": "acme/app", "credential": "fake-chunk-credential"}}}}
	// Six long CJK to-dos exceed the sealed-frame byte budget on their own.
	for i := range 6 {
		batch.Todos = append(batch.Todos, graph.TodoInput{
			Title: fmt.Sprintf("Check %d", i+1), Status: graph.TodoFailed, Result: strings.Repeat("结", graph.MaxResult),
		})
	}
	graphWrite(t, e.Store(), thread.ID, "", batch)
	relay := newFollowupRelay(t, e)
	meta := relay.rpc(t, Request{ID: "meta", Op: OpMeta})
	first := relay.rpc(t, Request{ID: "first", Op: OpGraph, ThreadID: thread.ID, GraphChunks: true})
	if !first.OK || first.Graph == nil || first.Graph.Chunk == nil || first.DataGeneration == nil ||
		meta.DataGeneration == nil || *first.DataGeneration != *meta.DataGeneration {
		t.Fatalf("expected a split reply with the host data generation: ok=%v code=%q graph=%v generation=%v", first.OK, first.Code, first.Graph != nil, first.DataGeneration)
	}
	token := first.Graph.Chunk.ID
	for _, check := range []struct {
		request Request
		code    string
	}{
		{Request{ID: "wrong-scope", Op: OpGraph, ProjectID: "pj_other", GraphTransferID: token, Offset: FileChunkRaw}, "transfer_expired"},
		{Request{ID: "invalid-offset", Op: OpGraph, ThreadID: thread.ID, GraphTransferID: token, Offset: 1}, "bad_request"},
	} {
		if got := relay.rpc(t, check.request); got.OK || got.Code != check.code {
			t.Fatalf("invalid continuation %s: ok=%v code=%q", check.request.ID, got.OK, got.Code)
		}
	}
	graphWrite(t, e.Store(), thread.ID, "", graph.Batch{Todos: []graph.TodoInput{{Title: "New revision during download"}}})
	var body []byte
	for response := first; ; {
		if !response.OK || response.Graph == nil || response.Graph.Chunk == nil || response.Graph.Owner != thread.ID ||
			response.Graph.Revision != first.Graph.Revision || response.DataGeneration == nil || *response.DataGeneration != *meta.DataGeneration {
			t.Fatalf("graph transfer lost snapshot identity: ok=%v code=%q", response.OK, response.Code)
		}
		chunk := response.Graph.Chunk
		raw, err := json.Marshal(response)
		if err != nil || len(raw)+24 > MaxPushPayload || chunk.Offset != len(body) || chunk.ID != first.Graph.Chunk.ID {
			t.Fatalf("invalid chunk frame: bytes=%d offset=%d err=%v", len(raw), chunk.Offset, err)
		}
		data, err := base64.StdEncoding.DecodeString(chunk.Data)
		if err != nil || chunk.NextOffset != len(body)+len(data) || len(data) == 0 {
			t.Fatalf("invalid contiguous chunk: bytes=%d next=%d err=%v", len(data), chunk.NextOffset, err)
		}
		body = append(body, data...)
		if chunk.NextOffset == chunk.Size {
			break
		}
		response = relay.rpc(t, Request{ID: fmt.Sprintf("chunk-%d", chunk.NextOffset), Op: OpGraph, ThreadID: thread.ID,
			GraphTransferID: chunk.ID, Offset: int64(chunk.NextOffset)})
	}
	var graph GraphReply
	if err := json.Unmarshal(body, &graph); err != nil || graph.Revision != 1 || len(graph.Subjects) != 1 || len(graph.Todos) != 6 ||
		graph.Todos[5].Result != batch.Todos[5].Result || strings.Contains(string(body), "fake-chunk-credential") {
		t.Fatalf("reassembled graph changed, truncated, or included a credential: revision=%d subjects=%d todos=%d err=%v", graph.Revision, len(graph.Subjects), len(graph.Todos), err)
	}
	if expired := relay.rpc(t, Request{ID: "finished-transfer", Op: OpGraph, ThreadID: thread.ID, GraphTransferID: token}); expired.OK || expired.Code != "transfer_expired" {
		t.Fatalf("completed snapshot remained available: ok=%v code=%q", expired.OK, expired.Code)
	}

	start := Request{ID: "new-transfer", Op: OpGraph, ThreadID: thread.ID, GraphChunks: true}
	second := relay.rpc(t, start)
	if !second.OK || second.Graph == nil || second.Graph.Revision != 2 || second.Graph.Chunk == nil {
		t.Fatalf("new revision was not transferred: ok=%v code=%q", second.OK, second.Code)
	}
	// A late cancellation must not clear the newly opened transfer.
	cancel := Request{ID: "cancel", Op: OpGraphCancel, ThreadID: thread.ID, GraphTransferID: token}
	if got := relay.rpc(t, cancel); got.OK || got.Code != "transfer_expired" {
		t.Fatalf("late cancellation addressed a different snapshot: ok=%v code=%q", got.OK, got.Code)
	}
	cancel.GraphTransferID = second.Graph.Chunk.ID
	if got := relay.rpc(t, cancel); !got.OK {
		t.Fatalf("cancellation of the exact transfer failed: %q", got.Code)
	}
	third := relay.rpc(t, start)
	if !third.OK || third.Graph == nil || third.Graph.Chunk == nil {
		t.Fatalf("restart after cancel failed: ok=%v code=%q", third.OK, third.Code)
	}
	if _, err := backup.AdvanceGeneration(e.Config().DataDir()); err != nil {
		t.Fatal(err)
	}
	next := relay.rpc(t, Request{ID: "expired-generation", Op: OpGraph, ThreadID: thread.ID,
		GraphTransferID: third.Graph.Chunk.ID, Offset: FileChunkRaw})
	if next.OK || next.Code != "backup_busy" || next.Graph != nil {
		t.Fatalf("replaced data generation continued an old graph transfer: ok=%v code=%q", next.OK, next.Code)
	}
	fresh := relay.rpc(t, start)
	if !fresh.OK || fresh.Graph == nil || fresh.Graph.Chunk == nil || fresh.DataGeneration == nil ||
		*fresh.DataGeneration != *meta.DataGeneration+1 {
		t.Fatalf("fresh generation could not read the graph: ok=%v code=%q", fresh.OK, fresh.Code)
	}
	if err := e.DeleteThread(thread.ID); err != nil {
		t.Fatal(err)
	}
	if deleted := relay.rpc(t, Request{ID: "deleted-task", Op: OpGraph, ThreadID: thread.ID,
		GraphTransferID: fresh.Graph.Chunk.ID, Offset: FileChunkRaw}); deleted.OK || deleted.Code != "not_found" || deleted.Graph != nil {
		t.Fatalf("deleted task still supplied graph bytes: ok=%v code=%q", deleted.OK, deleted.Code)
	}
}

func TestPhoneGraphSmallRepliesAndMalformedTransferRequests(t *testing.T) {
	e := testEngine(t)
	p, err := e.CreateProject("small graph", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	thread, err := e.CreateThread("member", "", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	graphWrite(t, e.Store(), thread.ID, p.ID, graph.Batch{Todos: []graph.TodoInput{{Title: "Small finding"}}})
	if _, err := e.MergeTaskGraph(t.Context(), thread.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	relay := newFollowupRelay(t, e)
	plain := relay.rpc(t, Request{ID: "legacy-read", Op: OpGraph, ThreadID: thread.ID})
	if !plain.OK || plain.Graph == nil || plain.Graph.Chunk != nil || plain.DataGeneration == nil {
		t.Fatalf("small legacy reply changed shape: %+v", plain)
	}
	hit := relay.rpc(t, Request{ID: "current-project", Op: OpGraph, ProjectID: p.ID, GraphChunks: true, Since: 1, GraphOwner: p.ID})
	if !hit.OK || hit.Graph == nil || !hit.Graph.Unchanged || hit.Graph.Chunk != nil || hit.DataGeneration == nil {
		t.Fatalf("small unchanged reply was split: %+v", hit)
	}
	missing := relay.rpc(t, Request{ID: "missing-project", Op: OpGraph, ProjectID: "pj_missing", GraphChunks: true, Since: 1, GraphOwner: "pj_missing"})
	if missing.OK || missing.Code != "not_found" {
		t.Fatalf("missing cache owner: %+v", missing)
	}
	for _, request := range []Request{
		{ID: "no-transfer-to-cancel", Op: OpGraphCancel, ProjectID: p.ID},
		{ID: "bad-first-offset", Op: OpGraph, ProjectID: p.ID, GraphChunks: true, Offset: 1},
		{ID: "two-scopes", Op: OpGraph, ProjectID: p.ID, ThreadID: thread.ID, GraphChunks: true},
	} {
		if got := relay.rpc(t, request); got.OK || got.Code != "bad_request" || got.Graph != nil {
			t.Errorf("invalid transfer %s: %+v", request.ID, got)
		}
	}
	pump := &LinkPump{eng: e}
	badVersion := pump.graphTransferReply(Request{V: ProtocolV + 1, Op: OpGraph, GraphChunks: true, ThreadID: thread.ID})
	if badVersion.OK || badVersion.Code != "bad_version" {
		t.Fatalf("wrong version was accepted: %+v", badVersion)
	}
	pump.stopGraphTransfer()
	closed := pump.graphTransferReply(Request{Op: OpGraph, GraphChunks: true, ThreadID: thread.ID})
	if closed.OK || closed.Code != "transfer_expired" {
		t.Fatalf("closed connection served graph bytes: %+v", closed)
	}
	if err := os.WriteFile(filepath.Join(e.Config().DataDir(), "data-generation"), []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	corrupt := relay.rpc(t, Request{ID: "invalid-generation", Op: OpGraph, ProjectID: p.ID, GraphChunks: true})
	if corrupt.OK || corrupt.Graph != nil {
		t.Fatalf("graph with unknown data generation was accepted: %+v", corrupt)
	}
}

func TestPhoneGraphUsesTaskScopeAndOnlyMergesToTheConfirmedProject(t *testing.T) {
	e := testEngine(t)
	p := &store.Project{Name: "shared"}
	if err := e.Store().CreateProject(p); err != nil {
		t.Fatal(err)
	}
	th := &store.Thread{Title: "member", ProjectID: p.ID}
	if err := e.Store().CreateThread(th); err != nil {
		t.Fatal(err)
	}
	graphWrite(t, e.Store(), th.ID, p.ID, graph.Batch{Subjects: []graph.SubjectInput{{Kind: "ip", Attrs: map[string]any{"ip": "203.0.113.21"}}}})
	call := func(req Request) Response { return Handle(e, config.RemoteConfig{}, req, "relay", "session") }
	task := call(Request{Op: OpGraph, ThreadID: th.ID})
	empty := call(Request{Op: OpGraph, ProjectID: p.ID})
	if !task.OK || task.Graph.Owner != th.ID || len(task.Graph.Subjects) != 1 || !empty.OK || len(empty.Graph.Subjects) != 0 {
		t.Fatalf("task=%+v project before merge=%+v", task.Graph, empty.Graph)
	}
	if bad := call(Request{Op: OpGraphMerge, ThreadID: th.ID}); bad.OK || bad.Code != "bad_request" {
		t.Fatalf("missing destination: %+v", bad)
	}
	if stale := call(Request{Op: OpGraphMerge, ThreadID: th.ID, ProjectID: "pj_previous"}); stale.OK || stale.Code != "graph_conflict" {
		t.Fatalf("stale destination: %+v", stale)
	}
	for range 2 {
		if merged := call(Request{Op: OpGraphMerge, ThreadID: th.ID, ProjectID: p.ID}); !merged.OK {
			t.Fatalf("could not merge: %+v", merged)
		}
	}
	project := call(Request{Op: OpGraph, ProjectID: p.ID, Since: task.Graph.Revision, GraphOwner: task.Graph.Owner})
	if !project.OK || project.Graph.Unchanged || project.Graph.Owner != p.ID || project.Graph.Revision != 1 ||
		len(project.Graph.Subjects) != 1 || project.Graph.Subjects[0].ID == task.Graph.Subjects[0].ID {
		t.Fatalf("switching to project at the same revision: %+v", project.Graph)
	}
	if again := call(Request{Op: OpGraph, ThreadID: th.ID, Since: task.Graph.Revision, GraphOwner: task.Graph.Owner}); !again.OK || !again.Graph.Unchanged {
		t.Fatalf("merge disturbed the task graph: %+v", again.Graph)
	}
}
