package engine

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestLegacyGraphReplayKeepsRepositoryCredentialsPrivate(t *testing.T) {
	const secret = "dummy-audit-repo-password"
	const secretByID = "dummy-audit-by-id-password"
	e, _ := newGraphReplayHTTPEngine(t, func(w http.ResponseWriter, step int, request scheduleCompletionRequest) {
		switch step {
		case 1:
			graphToolCall(w, request, "audit-write", ToolUpdateGraph, `{"evidence":[{"url":"https://source.example.test/reference"}],"subjects":[{"ref":"repo","kind":"repo","attrs":{"url":"https://fixture:`+secret+`@example.test/acme/audit.git"}},{"ref":"addr","kind":"ip","attrs":{"ip":"203.0.113.9"}}],"links":[{"from":"repo","to":"addr","rel":"served_from"}],"todos":[{"title":"audit","status":"done"}]}`)
		case 2:
			var receipt struct{ Result graph.Result }
			if err := json.Unmarshal([]byte(scriptedToolReceipt(request, "audit-write")), &receipt); err != nil || len(receipt.Result.Subjects) != 2 {
				t.Error("write receipt", err)
				return
			}
			repo := receipt.Result.Subjects[0]
			args, _ := json.Marshal(graph.Batch{Subjects: []graph.SubjectInput{{ID: repo.ID, Version: repo.Version, Attrs: map[string]any{"credential": secretByID}}}})
			graphToolCall(w, request, "audit-by-id", ToolUpdateGraph, string(args))
		default:
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Recorded."}, "stop")
		}
	})
	th, err := e.CreateThread("Audit", "", "")
	if err != nil {
		t.Fatal(err)
	}
	saveGraphReplaySource(t, e, th.ID, "Record a repository.", store.TurnDone, store.Message{Role: "assistant", Content: "Found a repository."})
	turn, err := e.startGraphReplay(th.ID, "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, th.ID)
	view, err := e.ReadThreadGraph(t.Context(), th.ID, store.GraphQuery{All: true, Limit: -1})
	if err != nil || got.Status != store.TurnDone || view.Revision != 2 || len(view.Subjects) != 2 {
		t.Fatalf("status=%s revision=%d subjects=%d err=%v", got.Status, view.Revision, len(view.Subjects), err)
	}
	raw, err := json.Marshal(view)
	if err != nil || strings.Contains(string(raw), secret) || strings.Contains(string(raw), secretByID) {
		t.Fatal("the graph snapshot exposed a credential or could not be encoded")
	}
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if strings.Contains(ev.Text, secret) || strings.Contains(ev.Text, secretByID) {
			t.Errorf("credential escaped through event %s (%s)", ev.Kind, ev.ToolCallID)
		}
	}
}
