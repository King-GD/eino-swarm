package engine

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestProjectKnowledgeUsesTheOriginalQueryAndDoesNotChangeDuringARealTurn(t *testing.T) {
	var engine *Engine
	var projectID, revision string
	const fact = "Orbit checks require both reviews, except when cancelled."
	const replacement = "Orbit changed during this turn."
	engine, requests := newScheduleCompletionHTTPEngine(t, func(writer http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		system := request.Messages[0].Content
		if !strings.Contains(system, "may be partial") || !strings.Contains(system, "change of subject") || !strings.Contains(system, fact) || !strings.Contains(system, "zulu-orbit") ||
			strings.Contains(system, replacement) || strings.Contains(system, "unrelated-content") || strings.Contains(system, "alpha-first") {
			t.Error("model received stale, unrelated or mid-turn replacement knowledge")
		}
		if step == 1 {
			if _, err := engine.SaveProjectKnowledge(projectID, revision, replacement); err != nil {
				t.Error(err)
			}
			panelAdmissionCall(writer, request, "check", "read_graph", "{}")
			return
		}
		writeContextFlowReply(writer, request.Stream, map[string]any{"content": "Recorded."}, "stop")
	})
	engine.cfg.Memory.AutoReview = false
	engine.cfg.Memory.SkillsIndexMax = 1
	project, thread := projectThread(t, engine)
	projectID = project.ID
	plantProjectSkill(t, engine, projectID, "alpha-first", "Initial", "Separate procedure.")
	plantProjectSkill(t, engine, projectID, "zulu-orbit", "Orbit check", "Verify the records.")
	blank, err := engine.ProjectMemory(projectID).Knowledge()
	if err != nil {
		t.Fatal(err)
	}
	document, err := engine.SaveProjectKnowledge(projectID, blank.Rev, fact+"\n\nunrelated-content")
	if err != nil {
		t.Fatal(err)
	}
	revision = document.Rev
	defaultRecall := engine.cfg.Memory.RelevantContext
	engine.cfg.Memory.RelevantContext = false
	initial, err := engine.projectContextForQuery(thread, "Orbit")
	if err != nil || strings.Contains(initial.sections, "change of subject") || strings.Contains(initial.sections, fact) || !strings.Contains(initial.sections, "alpha-first") {
		t.Fatal("explicit opt-out still selected knowledge or reordered skills")
	}
	engine.cfg.Memory.RelevantContext = defaultRecall
	enabled, err := engine.projectContextForQuery(thread, "Orbit")
	if err != nil || !strings.Contains(enabled.workerText, "change of subject") || !strings.Contains(enabled.workerText, fact) || !strings.Contains(enabled.workerText, "zulu-orbit") {
		t.Fatal("worker snapshot did not receive matching context")
	}
	turn, err := engine.StartTurn(thread.ID, "Orbit")
	if err != nil {
		t.Fatal(err)
	}
	if result := waitForTurn(t, engine, turn.ID); result.Status != store.TurnDone || len(requests.snapshot()) != 2 {
		t.Fatalf("model trial did not finish: %s, %d requests", result.Status, len(requests.snapshot()))
	}
	if _, err := engine.SaveProjectKnowledge("missing", revision, "late"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing project accepted a write: %v", err)
	}
	current, err := engine.ProjectMemory(projectID).Knowledge()
	if err != nil {
		t.Fatal(err)
	}
	engine.BeginRestore()
	if _, err := engine.SaveProjectKnowledge(projectID, current.Rev, "late"); err == nil || errors.Is(err, store.ErrNotFound) {
		t.Fatalf("restore admitted a save: %v", err)
	}
	engine.FinishRestore()
}

func TestProjectRecallOnlyCarriesMergedCurrentEvidenceWithoutAttributes(t *testing.T) {
	engine := newTestEngine(t)
	project, thread := projectThread(t, engine)
	turn := &store.Turn{ThreadID: thread.ID, ProjectID: project.ID, GraphTools: true}
	if err := engine.store.CreateTurn(turn); err != nil {
		t.Fatal(err)
	}
	result := store.Event{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager", Kind: "tool_result", Text: "Confirmed record"}
	if err := engine.store.AppendEvent(&result); err != nil {
		t.Fatal(err)
	}
	evidence := graph.Evidence{ThreadID: thread.ID, TurnID: turn.ID, Seq: result.Seq}
	batch := graph.Batch{Evidence: []graph.Evidence{evidence}, Subjects: []graph.SubjectInput{
		{Kind: "repo", Ref: "one", Attrs: map[string]any{"path": "orbit/project", "credential": "private-marker"}, Status: graph.StatusConfirmed},
		{Kind: "company", Ref: "two", Attrs: map[string]any{"name": "Owner"}, Status: graph.StatusConfirmed},
		{Kind: "company", Ref: "three", Attrs: map[string]any{"name": "Unconfirmed"}},
	}, Links: []graph.LinkInput{{From: "two", To: "one", Rel: "owns"}, {From: "one", To: "three", Rel: "observed"}}}
	if _, _, err := engine.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: thread.ID, TurnID: turn.ID, AgentID: "manager"}, batch); err != nil {
		t.Fatal(err)
	}
	if records := engine.projectRecallRecords(project.ID); len(records) != 0 {
		t.Fatal("unmerged records leaked")
	}
	if _, err := engine.MergeTaskGraph(t.Context(), thread.ID, project.ID); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	records := engine.projectRecallRecords(project.ID)
	t.Logf("project recall duration %s", time.Since(started))
	if len(records) != 3 || !strings.Contains(records[2].Text, "owns") {
		t.Fatalf("missing confirmed relationship: %+v", records)
	}
	for _, record := range records {
		if !strings.Contains(record.Source, turn.ID) || strings.Contains(record.Text, "private-marker") || strings.Contains(record.Text, "Unconfirmed") {
			t.Fatal("uncited, unverified or private graph data returned")
		}
	}
	merged, err := engine.store.MergedGraph(t.Context(), project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(merged.View.Subjects) != 2 || len(merged.View.Links) != 1 {
		t.Fatalf("unexpected records: %d subjects and %d links", len(merged.View.Subjects), len(merged.View.Links))
	}
	merged.View.Subjects[1].Status = graph.StatusLead
	if len(citedProjectRecords(merged)) != 1 {
		t.Fatal("lead or relationship with an unconfirmed endpoint was retained")
	}
	merged.View.Subjects[1].Status = graph.StatusConfirmed
	for index := range merged.View.Subjects {
		merged.View.Subjects[index].Evidence[0].Unavailable = true
	}
	merged.View.Subjects[0].Version++
	if len(citedProjectRecords(merged)) != 0 {
		t.Fatal("invalidated evidence was included")
	}
	if err := engine.store.DB().Model(&store.GraphRevision{}).Where("owner_id = ?", project.ID).UpdateColumn("payload", "broken").Error; err != nil {
		t.Fatal(err)
	}
	if len(engine.projectRecallRecords(project.ID)) != 0 {
		t.Fatal("a corrupt merge returned a partial selection")
	}
}

// The human names a section. Its limiting clause has no query terms and
// must reach the actual manager before it makes any further tool calls.
func TestNamedKnowledgeIncludesConditionsInTheFirstRequest(t *testing.T) {
	const condition = "Only the current holder may proceed."
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, _ int, req scheduleCompletionRequest) {
		if system := req.Messages[0].Content; !strings.Contains(system, condition) || strings.Contains(system, "unrelated-content") {
			t.Error("incorrect named section in provider request")
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
	})
	e.cfg.Memory.AutoReview = false
	p, thread := projectThread(t, e)
	k, err := e.ProjectMemory(p.ID).Knowledge()
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.SaveProjectKnowledge(p.ID, k.Rev, "# Orbit Updates\n\n"+condition+"\n\n# Elsewhere\n\nunrelated-content")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Apply Orbit Updates")
	if err != nil {
		t.Fatal(err)
	}
	if result := waitForTurn(t, e, turn.ID); result.Status != store.TurnDone || len(requests.snapshot()) != 1 {
		t.Fatal("expected a single direct manager response")
	}
}

// An omitted section heading must not silently bind a later paragraph
// to the only visible title. Exercise the model request in both modes.
func TestProjectReferenceMarksAnOmittedHeadingAtManagerInput(t *testing.T) {
	const text = "## Orbit\n\nOrbit start.\n\n## Elsewhere\n\nOrbit end."
	for _, enabled := range []bool{false, true} {
		engine, requests := newScheduleCompletionHTTPEngine(t, func(writer http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
			system := request.Messages[0].Content
			for _, cue := range []string{"## Orbit", "Orbit end.", "Section heading omitted for record 3.", "Check exclusions first."} {
				if strings.Contains(system, cue) != enabled {
					t.Errorf("enabled %v changed visibility of %q", enabled, cue)
				}
			}
			if strings.Contains(system, "## Elsewhere") {
				t.Error("missing heading was silently added as a source")
			}
			writeContextFlowReply(writer, request.Stream, map[string]any{"content": "Recorded."}, "stop")
		})
		engine.cfg.Memory.AutoReview = false
		engine.cfg.Memory.RelevantContext = enabled
		project, thread := projectThread(t, engine)
		storeMemory := engine.ProjectMemory(project.ID)
		blank, err := storeMemory.Knowledge()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = engine.SaveProjectKnowledge(project.ID, blank.Rev, text); err != nil {
			t.Fatal(err)
		}
		snapshot, err := engine.projectContextForQuery(thread, "orbit")
		if err != nil || strings.Contains(snapshot.workerText, "Section heading omitted for record 3.") != enabled {
			t.Fatalf("worker context drift, enabled %v, err %v", enabled, err)
		}
		turn, err := engine.StartTurn(thread.ID, "orbit")
		if err != nil {
			t.Fatal(err)
		}
		if result := waitForTurn(t, engine, turn.ID); result.Status != store.TurnDone || len(requests.snapshot()) != 1 {
			t.Fatalf("model intake failed: %+v", result)
		}
	}
}
