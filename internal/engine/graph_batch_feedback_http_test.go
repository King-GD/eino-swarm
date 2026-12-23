package engine

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestGraphHistoryRepairsSubjectAndTodoInOneRetry(t *testing.T) {
	const name, action = "Orchid", "Inspect register"
	var first, second int64
	var subjectID, todoID string
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		switch step {
		case 1:
			panelAdmissionCall(w, request, "source", "exec", fmt.Sprintf(`{"command":"printf '%s'"}`, name))
		case 2:
			panelAdmissionCall(w, request, "action", "exec", fmt.Sprintf(`{"command":"printf '%s'"}`, action))
		case 3:
			first, subjectID = graphFixturePassage(t, request, "source")
			second, todoID = graphFixturePassage(t, request, "action")
			// A valid first selector, a missing second one, then a quote found
			// in both the command and its output on an independent result.
			args := fmt.Sprintf(`{"links":[],
				"subjects":[{"ref":"s","kind":"company","attrs":{"name":%q},
					"citations":[{"passage":%q},{"source_ref":%d,"quote":"absent phrase"}]}],
				"todos":[{"title":%q,"about":"s","citations":[{"source_ref":%d,"quote":%q}]}]}`,
				name, subjectID, first, action, second, action)
			panelAdmissionCall(w, request, "reject", ToolUpdateGraph, args)
		case 4:
			raw := scriptedToolReceipt(request, "reject")
			var reply struct {
				OK       bool                         `json:"ok"`
				Error    string                       `json:"error"`
				Ref      int64                        `json:"source_ref"`
				Passages []store.GraphCitationPassage `json:"passages"`
				More     []store.GraphCitationIssue   `json:"also_check"`
			}
			if err := json.Unmarshal([]byte(raw), &reply); err != nil || reply.OK || reply.Ref != first ||
				!strings.Contains(reply.Error, "subjects[0]") || !strings.Contains(reply.Error, "citations[1]") || !strings.Contains(reply.Error, "not found") ||
				len(reply.More) != 1 || reply.More[0].SourceRef != second || reply.More[0].Path != "todos[0].citations[0]" ||
				!strings.Contains(reply.More[0].Reason, "more than once") {
				t.Errorf("expected both citation failures in one response: %s", raw)
				writeContextFlowReply(w, request.Stream, map[string]any{"content": "Stopped."}, "stop")
				return
			}
			pick := func(parts []store.GraphCitationPassage, proof, want string) string {
				for _, p := range parts {
					if p.Label == "stdout" && p.Text == fmt.Sprintf("%q", proof) && p.ID == want {
						return p.ID
					}
				}
				t.Error("missing original selectable passage")
				return ""
			}
			args := fmt.Sprintf(`{"links":[],
				"subjects":[{"ref":"s","kind":"company","attrs":{"name":%q},"citations":[{"passage":%q}]}],
				"todos":[{"title":%q,"about":"s","citations":[{"passage":%q}]}]}`,
				name, pick(reply.Passages, name, subjectID), action, pick(reply.More[0].Passages, action, todoID))
			panelAdmissionCall(w, request, "corrected", ToolUpdateGraph, args)
		case 5:
			if !strings.Contains(scriptedToolReceipt(request, "corrected"), `"revision":1`) {
				t.Error("expected one commit on retry")
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Recorded."}, "stop")
		default:
			t.Errorf("extra retry %d", step)
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Stopped."}, "stop")
		}
	})
	threadID, turnID := runGraphHistoryTurn(t, e, requests, 5)
	view, err := e.ReadThreadGraph(t.Context(), threadID, store.GraphQuery{All: true})
	if err != nil || view.Revision != 1 || len(view.Subjects) != 1 || len(view.Todos) != 1 ||
		view.Todos[0].About != view.Subjects[0].ID || len(view.Todos[0].OriginEvidence) != 1 || view.Todos[0].OriginEvidence[0].Seq != second {
		t.Fatalf("bad retry: %+v %v", view, err)
	}
	checkGraphHistoryEvidence(t, e, turnID, view.Subjects[0].Evidence, name)
	check := func(raw string) {
		if !strings.Contains(raw, "also_check") || strings.Contains(raw, action) || strings.Contains(raw, name) ||
			strings.Contains(raw, "absent phrase") || strings.Contains(raw, `"text":`) {
			t.Errorf("unsafe diagnostics: %s", raw)
		}
	}
	events, err := e.store.ListTurnEvents(turnID)
	if err != nil {
		t.Fatal(err)
	}
	receipts := 0
	for _, ev := range events {
		if ev.Kind == "tool_result" && ev.ToolCallID == "reject" {
			check(ev.Text)
			receipts++
		}
	}
	msgs, err := e.store.ListMessages(threadID)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		if m.ToolCallID == "reject" {
			check(m.Content)
			receipts++
		}
	}
	if receipts != 2 {
		t.Fatalf("expected both diagnostic copies, got %d", receipts)
	}
}
