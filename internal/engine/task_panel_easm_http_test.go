package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/panelplugins/easm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/taskpanel"
)

// A saved portrait must still be readable through the real model and Registry.
// Even a model that remembers its panel ID and former source cannot resume it.
func TestHistoricalEASMPanelIsReadOnlyThroughActualManagerHTTP(t *testing.T) {
	var saved taskpanel.Panel
	var previous taskpanel.Update
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		last := request.Messages[len(request.Messages)-1].Content
		checkPanel := func() {
			t.Helper()
			var got taskpanel.Panel
			if err := json.Unmarshal([]byte(last), &got); err != nil || got.ID != saved.ID ||
				got.Revision != saved.Revision || !bytes.Equal(got.State, saved.State) {
				t.Errorf("saved portrait changed: revision %d, state %s, error %v", got.Revision, got.State, err)
			}
		}
		requireFeedback := func(expected string) {
			t.Helper()
			if !strings.Contains(last, expected) {
				t.Errorf("expected tool feedback %q, got %q", expected, last)
			}
		}
		call := func(name, args string) {
			panelAdmissionCall(w, request, fmt.Sprintf("history-%d", step), name, args)
		}
		panelArg := fmt.Sprintf(`{"panel_id":%q}`, saved.ID)
		switch step {
		case 1:
			for _, msg := range request.Messages {
				if msg != nil && strings.Contains(msg.Content, "- "+easm.PanelID+":") {
					t.Error("model prompt offered the retired portrait")
				}
			}
			call("read_panel_state", "{}")
		case 2:
			var index struct {
				Plugins []taskpanel.Definition
				Panels  []struct{ ID string }
			}
			if err := json.Unmarshal([]byte(last), &index); err != nil || len(index.Panels) != 1 || index.Panels[0].ID != saved.ID {
				t.Errorf("wanted the existing portrait identity: %s (%v)", last, err)
			}
			var hasEASM, hasFOFA bool
			for _, plugin := range index.Plugins {
				hasEASM = hasEASM || plugin.ID == easm.PanelID
				hasFOFA = hasFOFA || plugin.ID == "fofa-world-map"
			}
			if hasEASM || !hasFOFA {
				t.Errorf("wanted FOFA but no EASM in the available plugins: %s", last)
			}
			call("open_task_panel", fmt.Sprintf(`{"plugin_id":%q}`, easm.PanelID))
		case 3:
			requireFeedback("unknown task panel plugin")
			call("read_panel_state", panelArg)
		case 4:
			checkPanel()
			call("run_panel_source", fmt.Sprintf(`{"panel_id":%q,"input":{"subject":"Fixture","query":"older query"}}`, saved.ID))
		case 5:
			requireFeedback("panel source is unavailable")
			call("publish_panel_update", fmt.Sprintf(`{"protocol_version":1,"panel_id":%q,"operation_id":"new-write","base_revision":%d,"kind":"patch","operations":[{"op":"replace","path":"/title","value":"Changed"}]}`, saved.ID, saved.Revision))
		case 6:
			requireFeedback("retired EASM panel is read-only")
			raw, err := json.Marshal(previous)
			if err != nil {
				t.Error(err)
			}
			call("publish_panel_update", string(raw))
		default:
			var got taskpanel.Panel
			if err := json.Unmarshal([]byte(last), &got); err != nil ||
				got.ID != saved.ID || got.Revision != saved.Revision {
				t.Errorf("historical operation lost its receipt: %s (%v)", last, err)
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "The historical portrait is available for reference."}, "stop")
		}
	})
	thread, err := e.CreateThread("Historical portrait fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	historical := &store.Turn{ThreadID: thread.ID, Status: store.TurnDone}
	if err := e.store.CreateTurn(historical); err != nil {
		t.Fatal(err)
	}
	_, definition, err := easm.PanelDefinitions()
	if err != nil {
		t.Fatal(err)
	}
	source := taskpanel.Source{ThreadID: thread.ID, TurnID: historical.ID, AgentID: "manager", ToolCallID: "saved-call"}
	opened, err := e.store.OpenTaskPanel(t.Context(), definition, source)
	if err != nil {
		t.Fatal(err)
	}
	previous = taskpanel.Update{ProtocolVersion: 1, PanelID: opened.ID, OperationID: "saved-op", BaseRevision: opened.Revision,
		Kind: "patch", Operations: json.RawMessage(`[{"op":"add","path":"/query","value":"historical query"}]`)}
	saved, err = e.store.PublishTaskPanel(t.Context(), source, previous)
	if err != nil {
		t.Fatal(err)
	}

	turn, err := e.StartTurn(thread.ID, "Inspect the saved observations.")
	if err != nil {
		t.Fatal(err)
	}
	finished := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if finished.Status != store.TurnDone || len(fixture.snapshot()) != 7 {
		t.Fatalf("turn=%s model calls=%d", finished.Status, len(fixture.snapshot()))
	}
	got, err := e.store.VisibleTaskPanel(t.Context(), thread.ID, saved.ID)
	if err != nil || got.Revision != saved.Revision || !bytes.Equal(got.State, saved.State) {
		t.Fatalf("historical portrait changed: revision %d, state %s, error %v", got.Revision, got.State, err)
	}
}

// Ordinary tasks keep MCP, while a plan cannot mount it.
func TestTurnMCPAdmissionFollowsPlanAndReadOnly(t *testing.T) {
	e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, _ int, request scheduleCompletionRequest) {
		writeContextFlowReply(w, request.Stream, map[string]any{"content": "done"}, "stop")
	})
	th := &store.Thread{}
	if !e.turnMountsMCP(th) || e.turnMountsMCP(&store.Thread{PlanMode: true}) || e.turnMountsMCP(nil) {
		t.Fatal("admission does not follow plan mode")
	}
}
