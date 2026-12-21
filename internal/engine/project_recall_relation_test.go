package engine

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestProjectRecallRelationFallbackAtManagerInput(t *testing.T) {
	const query = "哪些材料经过审计？"
	var refs []string
	check := func(text string) {
		t.Helper()
		for _, want := range append([]string{"Orbit → audits → Comet", "Orbit → audited → Comet"}, refs...) {
			if strings.Count(text, want) != 1 {
				t.Errorf("expected exactly one original %q in context", want)
			}
		}
		if strings.Contains(text, "secret-marker") || strings.Contains(text, "HiddenTarget") {
			t.Error("private or ineligible data in recall")
		}
	}
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, _ int, r scheduleCompletionRequest) {
		check(r.Messages[0].Content)
		writeContextFlowReply(w, r.Stream, map[string]any{"content": "Checked."}, "stop")
	})
	e.cfg.Memory.AutoReview = false
	e.cfg.Swarm.Graph = true
	p, src := projectThread(t, e)
	turn := &store.Turn{ThreadID: src.ID, ProjectID: p.ID, GraphTools: true}
	if err := e.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	batch := graph.Batch{Subjects: []graph.SubjectInput{
		{Kind: "company", Ref: "a", Attrs: map[string]any{"name": "Orbit"}, Status: graph.StatusConfirmed},
		{Kind: "company", Ref: "b", Attrs: map[string]any{"name": "Comet"}, Status: graph.StatusConfirmed},
		{Kind: "company", Ref: "c", Attrs: map[string]any{"name": "HiddenTarget"}},
	}}
	seqs := map[string]int64{}
	for _, rel := range []string{"audits", "audited"} {
		event := store.Event{ThreadID: src.ID, TurnID: turn.ID, AgentID: "manager", Kind: "tool_result", Text: "secret-marker " + rel}
		if err := e.store.AppendEvent(&event); err != nil {
			t.Fatal(err)
		}
		seqs[rel] = event.Seq
		batch.Evidence = []graph.Evidence{{ThreadID: src.ID, TurnID: turn.ID, Seq: event.Seq}}
		batch.Links = []graph.LinkInput{{From: "a", To: "b", Rel: rel}, {From: "a", To: "c", Rel: rel}}
		if _, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: src.ID, TurnID: turn.ID, AgentID: "manager"}, batch); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.MergeTaskGraph(t.Context(), src.ID, p.ID); err != nil {
		t.Fatal(err)
	}
	records := e.projectRecallRecords(p.ID)
	if len(records) != 4 {
		t.Fatalf("expected two confirmed endpoints and two links, got %d records", len(records))
	}
	for _, r := range records[2:] {
		seq, ok := seqs[r.Relation]
		if !ok || !strings.HasSuffix(r.Source, fmt.Sprintf(" %s/%s#%d", src.ID, turn.ID, seq)) {
			t.Fatalf("lost predicate or original event: %v", r)
		}
		refs = append(refs, r.Source)
		delete(seqs, r.Relation)
	}
	before, err := e.store.MergedGraph(t.Context(), p.ID)
	if err != nil {
		t.Fatal(err)
	}
	target, err := e.CreateThread("Recall check", "", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	e.cfg.Swarm.Graph = false
	off, err := e.projectContextForQuery(target, query)
	if err != nil || strings.Contains(off.workerText, refs[0]) || strings.Contains(off.sections, refs[0]) {
		t.Fatal("graph opt-out did not suppress fallback", err)
	}
	e.cfg.Swarm.Graph = true
	pc, err := e.projectContextForQuery(target, query)
	if err != nil {
		t.Fatal(err)
	}
	check(pc.workerText)
	sent, err := e.StartTurn(target.ID, query)
	if err != nil {
		t.Fatal(err)
	}
	if waitForTurn(t, e, sent.ID).Status != store.TurnDone || len(requests.snapshot()) != 1 {
		t.Fatal("expected a single manager request")
	}
	after, err := e.store.MergedGraph(t.Context(), p.ID)
	if err != nil || !reflect.DeepEqual(before.View.Links, after.View.Links) {
		t.Fatal("recall changed stored relationships or evidence", err)
	}
}
