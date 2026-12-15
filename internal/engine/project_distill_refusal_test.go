package engine

import (
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// An operation with a successful transport can still fail. Even if a
// reviewer repeats its exact quote as evidence, no note may land from it.
// Use a later successful receipt to prove the batch can still be repaired.
func TestDistillationFullTextRejectsFailedEvidenceButKeepsAnIndependentObservation(t *testing.T) {
	const rejected = "error: request was refused"
	const observed = "The check is complete."
	e, calls := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, step int) {
		input := req.Messages[1].Content
		if !strings.Contains(input, observed) || strings.Contains(input, rejected) || strings.Contains(input, "Exclude this record") {
			t.Error("reviewer received the wrong full-text sources")
		}
		if step == 1 {
			scriptedToolReply(w, req, "original", distillBatchName, `{"changes":[
    {"target":"memory","action":"add","content":"The check was accepted.","evidence":[{"seq":2,"quote":"error: request was refused"}]}
   ]}`)
			return
		}
		scriptedToolReply(w, req, "revision", distillBatchName, `{"changes":[
   {"target":"memory","action":"add","content":"The check is complete.","evidence":[{"seq":2,"quote":"The check is complete."}]}
  ]}`)
	})
	p, err := e.CreateProject("Check", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	th := distillFixtureThread(t, e, p.ID, "Observations")
	turn, _ := distillEvent(t, e, th, store.TurnDone, KindUser, "Review the observations.")
	for _, pair := range [][2]string{{"a", rejected}, {"b", `{"message":"Exclude this record` + strings.Repeat("x", 80<<10) + `","status":"pending"}`}, {"c", observed}} {
		for _, v := range [][2]string{{"tool_call", "inspect()"}, {"tool_result", pair[1]}} {
			ev := store.Event{ThreadID: th.ID, TurnID: turn.ID, Kind: v[0], AgentID: "worker", ToolCallID: pair[0], Text: v[1]}
			if err := e.store.AppendEvent(&ev); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := e.StartProjectDistillation(t.Context(), p.ID, DistillationRequest{Scope: "project", FullText: true}); err != nil {
		t.Fatal(err)
	}
	result := waitDistill(t, e, p.ID)
	notes, err := e.ProjectMemory(p.ID).Read()
	if err != nil {
		t.Fatal(err)
	}
	if len(notes.Entries) != 1 || notes.Entries[0] != observed {
		t.Errorf("invalid receipt became a durable note or prevented repair: %v", notes.Entries)
	}
	if result.State != "completed" || calls.Load() != 2 || result.Progress.Processed != 4 || result.Progress.Skipped != 2 {
		t.Errorf("state=%s calls=%d progress=%+v", result.State, calls.Load(), result.Progress)
	}
}
