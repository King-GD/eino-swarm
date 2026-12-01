package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/graph"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

const fakeGraphCredential = "fake-credential-for-graph-test"

func graphDigestOf(request scheduleCompletionRequest) string {
	for _, m := range request.Messages {
		if m.Role == schema.System && strings.HasPrefix(m.Content, graphDigestPrefix) {
			return m.Content
		}
	}
	return ""
}

func graphToolCall(w http.ResponseWriter, request scheduleCompletionRequest, id, name, args string) {
	panelAdmissionCall(w, request, id, name, args)
}

// The model can retrieve existing graph evidence through its read tool. A list
// and the digest conceal credentials even though a scoped by-ID read can use them.
func TestManagerReadsTheExistingGraphThroughTheActualModelBoundary(t *testing.T) {
	var repoID string
	e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		if !requestHasTool(request, ToolUpdateGraph) || !requestHasTool(request, ToolReadGraph) {
			t.Errorf("ordinary graph tool surface: %s", requestToolNames(request))
		}
		if digest := graphDigestOf(request); !strings.Contains(digest, "look at the source") || strings.Contains(digest, fakeGraphCredential) {
			t.Errorf("missing digest context or leaked credential: %q", digest)
		}
		switch step {
		case 1:
			graphToolCall(w, request, "graph-list", ToolReadGraph, `{"text":"acme"}`)
		case 2:
			list := scriptedToolReceipt(request, "graph-list")
			if strings.Contains(list, fakeGraphCredential) || !strings.Contains(list, `"credentials":["credential"]`) {
				t.Errorf("a list read must name the credential and hold its value back: %s", list)
			}
			graphToolCall(w, request, "graph-one", ToolReadGraph, `{"id":"`+repoID+`"}`)
		case 3:
			if !strings.Contains(scriptedToolReceipt(request, "graph-one"), fakeGraphCredential) {
				t.Error("the scoped credential was unavailable to the by-ID read")
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Read."}, "stop")
		default:
			t.Errorf("unexpected request %d", step)
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Read."}, "stop")
		}
	})
	e.cfg.Memory.Enabled = false
	thread, err := e.CreateThread("Graph fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	source := saveGraphReplaySource(t, e, thread.ID, "Read the source", store.TurnDone)
	seed, _, err := e.store.ApplyGraph(t.Context(), store.GraphCaller{ThreadID: thread.ID, TurnID: source.ID}, graph.Batch{
		Todos:    []graph.TodoInput{{Title: "look at the source", Status: graph.TodoDoing}},
		Subjects: []graph.SubjectInput{{Kind: "repo", Attrs: map[string]any{"path": "acme/app", "credential": fakeGraphCredential}}},
	})
	if err != nil || len(seed.Subjects) != 1 {
		t.Fatalf("seed=%+v err=%v", seed, err)
	}
	repoID = seed.Subjects[0].ID
	turn, err := e.StartTurn(thread.ID, "Read the records.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone || got.GraphReadOnly {
		t.Fatalf("turn=%+v", got)
	}
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	tagged := 0
	for _, ev := range events {
		if strings.Contains(ev.Text, fakeGraphCredential) || ev.GraphWrite {
			t.Errorf("unexpected event payload or write: kind=%s call=%s", ev.Kind, ev.ToolCallID)
		}
		if ev.Kind == "tool_result" && ev.WorkRecordPayload {
			tagged++
		}
	}
	if tagged != 2 {
		t.Fatalf("tagged graph read results=%d, want 2", tagged)
	}
	messages, err := e.store.ListMessages(thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range messages {
		if strings.Contains(message.Content, fakeGraphCredential) || strings.Contains(message.ToolCalls, fakeGraphCredential) {
			t.Errorf("stored message %d leaked the credential", message.Seq)
		}
	}
}

// The settings switch controls whether new turns can read graph context.
func TestGraphSwitchOffRemovesTheReadTool(t *testing.T) {
	var offered bool
	e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
		offered = offered || requestHasTool(request, ToolUpdateGraph) || requestHasTool(request, ToolReadGraph)
		writeContextFlowReply(w, request.Stream, map[string]any{"content": "Done."}, "stop")
	})
	if err := e.cfg.Update(func(c *config.Config) error { c.Swarm.Graph = false; return nil }); err != nil {
		t.Fatal(err)
	}
	thread, err := e.CreateThread("Graph off", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Say done.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.GraphTools || offered {
		t.Fatalf("graph=%v offered=%v", got.GraphTools, offered)
	}
}

// The methodology names no kind and no sample task: kinds live in the tool
// definition and the work is whatever the human asked for.
func TestGraphGuidanceIsGeneric(t *testing.T) {
	text := strings.ToLower(graphReadOnlyGuidance)
	for _, kind := range graph.MustDefault().IDs() {
		if kind == "other" {
			continue
		}
		for _, word := range strings.FieldsFunc(text, func(r rune) bool { return !(r >= 'a' && r <= 'z' || r == '_') }) {
			if word == kind {
				t.Errorf("guidance names the kind %q", kind)
			}
		}
	}
	for _, leak := range []string{"fofa", "news", "enterprise", "company", "exposure", "query", "vulnerab", ToolUpdateGraph} {
		if strings.Contains(text, leak) {
			t.Errorf("guidance leaks %q", leak)
		}
	}
}

// Workers get the same read-only surface as the manager through the real registry.
func TestDelegatedWorkerReadsTheGraphWithoutWritePermission(t *testing.T) {
	e := newTestEngine(t)
	var managers, workers atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request scheduleCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			http.Error(w, "invalid", 400)
			return
		}
		if len(request.Messages) > 0 && replyNoScheduleClaimsFixture(t, w, request.Messages[0].Content, request.Stream, len(request.Tools)) {
			return
		}
		if len(request.Tools) == 0 {
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Noted."}, "stop")
			return
		}
		if requestHasTool(request, "spawn_agent") {
			switch managers.Add(1) {
			case 1:
				graphToolCall(w, request, "graph-spawn", "spawn_agent", `{"role":"scout","task":"Read the graph."}`)
			case 2:
				var spawned toolScopeWorkerID
				if err := json.Unmarshal([]byte(scriptedToolReceipt(request, "graph-spawn")), &spawned); err != nil || spawned.AgentID == "" {
					t.Errorf("spawn=%+v %v", spawned, err)
				}
				args, _ := json.Marshal(map[string]any{"agent_ids": []string{spawned.AgentID}, "timeout_s": 5})
				graphToolCall(w, request, "graph-collect", "wait_agents", string(args))
			default:
				writeContextFlowReply(w, request.Stream, map[string]any{"content": "Collected."}, "stop")
			}
			return
		}
		if requestHasTool(request, ToolUpdateGraph) || !requestHasTool(request, ToolReadGraph) {
			t.Errorf("worker lacks the graph tools: %s", requestToolNames(request))
		}
		switch workers.Add(1) {
		case 1:
			graphToolCall(w, request, "worker-graph-read", ToolReadGraph, `{}`)
		default:
			if !strings.Contains(scriptedToolReceipt(request, "worker-graph-read"), `"revision":0`) {
				t.Errorf("worker read receipt: %s", scriptedToolReceipt(request, "worker-graph-read"))
			}
			writeContextFlowReply(w, request.Stream, map[string]any{"content": "Recorded."}, "stop")
		}
	}))
	t.Cleanup(endpoint.Close)
	e.cfg.Swarm.AutoTitle = false
	e.cfg.Memory.AutoReview = false
	e.cfg.Memory.AutoDream = false
	e.cfg.Models.Providers[0].BaseURL = endpoint.URL
	e.cfg.Models.Providers[0].Model = "graph-worker-fixture"
	e.pool = provider.New(e.cfg)
	thread, err := e.CreateThread("Delegated graph fixture", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Delegate reading the existing records.")
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	waitSettled(t, e, thread.ID)
	if got.Status != store.TurnDone {
		t.Fatalf("turn=%+v", got)
	}
	if workers.Load() != 2 {
		t.Fatalf("worker requests=%d, want a read and a reply", workers.Load())
	}
	view, err := e.ReadThreadGraph(t.Context(), thread.ID, store.GraphQuery{})
	if err != nil || view.Revision != 0 || len(view.Subjects) != 0 {
		t.Fatalf("view=%+v err=%v", view, err)
	}
}
