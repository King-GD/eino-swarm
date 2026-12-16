package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/tool"
)

// Finding a relevant passage does not establish that its rule applies.
// Keep the scope guidance in the tool schema that reaches each model.
func checkTopicGuidance(t *testing.T, description string) {
	t.Helper()
	// When a tool read supersedes a partial excerpt, the same ordering
	// must still be visible to both roles at the decision boundary.
	check := strings.ToLower(description)
	if protect, rank := strings.Index(check, "carry"), strings.Index(check, "priority"); protect < 0 || protect >= rank {
		t.Error("missing preservation before comparison")
	}
	if !strings.Contains(check, "independent results") {
		t.Error("missing separation of decisions")
	}
	for _, term := range []string{"trigger", "prerequisite", "exception", "evidence", "next", "exclusion", "independent", "each party", "disprove", "priority"} {
		if !strings.Contains(strings.ToLower(description), term) {
			t.Errorf("topic guidance lacks %q", term)
		}
	}
}

func TestTopicAtManagerHTTPHasSourcesAndCannotCiteItself(t *testing.T) {
	e, requests := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
		if step == 1 {
			for _, offered := range req.Tools {
				if offered.Function.Name == memory.ToolProjectTopic {
					checkTopicGuidance(t, offered.Function.Description)
					panelAdmissionCall(w, req, "topic", memory.ToolProjectTopic, `{"query":"orbit"}`)
					return
				}
			}
			t.Error("missing project topic tool")
		} else {
			found := false
			for _, msg := range req.Messages {
				if msg.Role == "tool" && msg.ToolCallID == "topic" && strings.Contains(msg.Content, "orbit current") && strings.Contains(msg.Content, `"current_edit":[`) && !strings.Contains(msg.Content, "original-private") {
					found = true
					if strings.Contains(msg.Content, graphSourceRefField) || strings.Contains(msg.Content, graphSourcePassagesField) {
						t.Error("a topic read received a fresh graph citation")
					}
				}
			}
			if !found {
				t.Error("topic evidence unavailable to manager")
			}
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop")
	})
	e.cfg.Memory.AutoReview = false
	e.cfg.Swarm.Graph = true
	p, th := projectThread(t, e)
	defaultRecall := e.cfg.Memory.RelevantContext
	e.cfg.Memory.RelevantContext = false
	before, err := e.projectContextFor(th)
	if err != nil || toolNames(t, before.tools)[memory.ToolProjectTopic] {
		t.Fatal("project topic tool offered after opt-out")
	}
	e.cfg.Memory.RelevantContext = defaultRecall
	_, ev := distillEvent(t, e, th, store.TurnDone, KindUser, "original-private")
	batch := testReviewBatch(t, map[int64]store.Event{1: ev})
	batch.store = e.ProjectMemory(p.ID)
	invokeTestReviewBatch(t, batch, []reviewOperation{{Target: memory.ToolMemory, Action: "add", Content: "orbit current", Evidence: []reviewCitation{{1, ev.Text}}}}, true)
	pc, err := e.projectContextFor(th)
	if err != nil || !toolNames(t, pc.viewTools)[memory.ToolProjectTopic] {
		t.Fatal("missing worker topic tool")
	}
	turn, err := e.StartTurn(th.ID, "lookup")
	if err != nil {
		t.Fatal(err)
	}
	if final := waitForTurn(t, e, turn.ID); final.Status != store.TurnDone || len(requests.snapshot()) != 2 {
		t.Fatal("incomplete lookup")
	}
	events, err := e.store.ListEventsByTurn(th.ID, turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	caller := store.GraphCaller{ThreadID: th.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID}
	if eligible, err := e.store.GraphEvidenceSources(t.Context(), caller); err != nil || len(eligible) != 0 {
		t.Error("topic output became evidence for a graph update", err)
	}
	visible := map[int64]store.Event{}
	for _, event := range events {
		visible[event.Seq] = event
	}
	for _, source := range reviewEvidenceSources(events, visible) {
		if source.Kind == "tool_result" {
			t.Fatal("derived knowledge became new evidence")
		}
	}
	for _, rows := range [][]store.Event{events, distillOriginalEvents(events)} {
		if strings.Contains(selectReviewInput(rows, "", "").Transcript, "orbit current") {
			t.Fatal("topic receipt used in review")
		}
	}
	if !derivedDistillationTool(memory.ToolProjectTopic) {
		t.Fatal("full replay can cite a topic")
	}
}

func TestTopicEvidenceIsScopedAndHistorical(t *testing.T) {
	e := newTestEngine(t)
	p, th := projectThread(t, e)
	other, err := e.CreateProject("other", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	_, old := distillEvent(t, e, th, store.TurnDone, KindUser, "source-one")
	_, current := distillEvent(t, e, th, store.TurnDone, KindUser, "source-two")
	s := e.ProjectMemory(p.ID)
	for i, ev := range []store.Event{old, current} {
		b := testReviewBatch(t, map[int64]store.Event{1: ev})
		b.store = s
		op := reviewOperation{Target: memory.ToolMemory, Action: "add", Content: "previous text", Evidence: []reviewCitation{{1, ev.Text}}}
		if i > 0 {
			op.Action = "replace"
			op.OldText = op.Content
			op.Content = "updated text"
		}
		invokeTestReviewBatch(t, b, []reviewOperation{op}, true)
	}
	snap, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	history := func(id string) string {
		raw, err := json.Marshal(e.topicHistory(id)(t.Context(), snap.Records[0]))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if got := history(p.ID); strings.Count(got, th.ID) != 2 || !strings.Contains(got, "previous_edit") || strings.Contains(got, "previous text") {
		t.Fatal(got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := e.topicHistory(p.ID)(ctx, snap.Records[0]).(topicSources); got.Unavailable != 2 {
		t.Fatal("cancelled history query exposed a source")
	}
	if got := e.topicHistory(p.ID)(t.Context(), memory.NoteRecord{}); got != nil {
		t.Fatal("invented history")
	}
	if got := history(other.ID); strings.Contains(got, th.ID) || !strings.Contains(got, "unavailable") {
		t.Fatal(got)
	}
	if err := e.store.DeleteThread(th.ID); err != nil {
		t.Fatal(err)
	}
	if got := history(p.ID); strings.Contains(got, th.ID) || !strings.Contains(got, "unavailable") {
		t.Fatal(got)
	}
}

// The request sent to a delegated worker must include the read tool, not
// the review writer. A successful worker result exercises the real registry.
// Worker file calls are independent of the manager's tool wrappers. A write
// alongside the lookup must not reach disk until the worker gets the evidence.
func TestTopicReadThroughWorkerHTTP(t *testing.T) {
	var dest atomic.Value
	e, requests := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, step int) {
		for _, candidate := range req.Tools {
			if candidate.Function.Name == memory.ToolProjectTopic {
				checkTopicGuidance(t, candidate.Function.Description)
			}
			if candidate.Function.Name == memory.ToolMemory || candidate.Function.Name == memory.ToolSkillManage {
				t.Error("worker offered write access")
			}
		}
		switch step {
		case 1:
			if !requestHasTool(req, "write") || !requestHasTool(req, memory.ToolProjectTopic) {
				t.Error("missing worker tools")
			}
			writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": []any{
				map[string]any{"index": 0, "id": "early", "type": "function", "function": map[string]any{"name": "write", "arguments": `{"file_path":"review","content":"early"}`}},
				map[string]any{"index": 1, "id": "worker-read", "type": "function", "function": map[string]any{"name": memory.ToolProjectTopic, "arguments": `{"query":"orbit"}`}},
			}}, "tool_calls")
			return
		case 2:
			if !strings.Contains(scriptedToolReceipt(req, "worker-read"), "nested constraint") {
				t.Error("worker did not receive full topic")
			}
			if !strings.Contains(scriptedToolReceipt(req, "early"), "project_evidence_pending") {
				t.Error("missing worker refusal")
			}
			if body, err := os.ReadFile(dest.Load().(string)); !os.IsNotExist(err) {
				t.Errorf("premature worker file: %q, %v", body, err)
			}
			graphToolCall(w, req, "checked", "write", `{"file_path":"review","content":"checked"}`)
			return
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": "topic received"}, "stop")
	})
	p, th := projectThread(t, e)
	k, err := e.ProjectMemory(p.ID).Knowledge()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.SaveProjectKnowledge(p.ID, k.Rev, "# Orbit\n\nDetails.\n\n## Edge\n\nnested constraint"); err != nil {
		t.Fatal(err)
	}
	provider := e.cfg.Models.Providers[0]
	builder, err := e.pool.ModelBuilder(t.Context(), provider.ID, provider.Model, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	set, err := e.conversationTools(t.Context(), th)
	if err != nil {
		t.Fatal(err)
	}
	pc, err := e.projectContextFor(th)
	if err != nil {
		t.Fatal(err)
	}
	dest.Store(filepath.Join(set.WorkspaceDir, "review"))
	owner := mustStoredTurn(t, e, th.ID, store.Turn{ProjectID: p.ID})
	reg := e.newTurnRegistry(builder, set, pc, owner)
	defer reg.Close()
	attachHostNotify(reg, newAccumulator(e, th.ID, owner.ID, 0))
	ctx := withHistoryReadOwner(t.Context(), th.ID, owner.ID)
	tools := map[string]tool.InvokableTool{}
	for _, base := range reg.Tools() {
		info, err := base.Info(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if info.Name == "spawn_agent" || info.Name == "wait_agents" {
			tools[info.Name] = base.(tool.InvokableTool)
		}
	}
	reply, err := tools["spawn_agent"].InvokableRun(ctx, `{"role":"reviewer","task":"Consult the requested topic."}`)
	var worker struct {
		ID string `json:"agent_id"`
	}
	if err != nil || json.Unmarshal([]byte(reply), &worker) != nil || worker.ID == "" {
		t.Fatal("worker creation failed", err)
	}
	args, _ := json.Marshal(map[string]any{"agent_ids": []string{worker.ID}, "timeout_s": 10})
	result, err := tools["wait_agents"].InvokableRun(ctx, string(args))
	if err != nil || !strings.Contains(result, "topic received") || requests.Load() != 3 {
		t.Fatal(result, err)
	}
	if got, err := os.ReadFile(dest.Load().(string)); err != nil || string(got) != "checked" {
		t.Error("worker submission after lookup", string(got), err)
	}
}

// Transfer historical wording into real project stores and event rows.
// This verifies the lookup after a review, not the original model decision.
func TestHistoricalTopicEditsAgainstProjectRows(t *testing.T) {
	path := os.Getenv("ZWAI_NOTE_REPLAY")
	if path == "" {
		t.Skip("requires private transfer")
	}
	var data struct {
		Cases []struct{ Steps []replayEdit }
	}
	raw, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(raw, &data) != nil {
		t.Fatal("invalid transfer")
	}
	e := newTestEngine(t)
	count, refs, eligible := 0, 0, 0
	for _, c := range data.Cases {
		if len(c.Steps) < 2 {
			continue
		}
		p, th := projectThread(t, e)
		s := e.ProjectMemory(p.ID)
		if _, err := s.Overwrite(c.Steps[0].Before); err != nil {
			t.Fatal("seed failed")
		}
		reader := memory.NewTopicTool(s, e.topicHistory(p.ID))
		var previous []topicSource
		for i, step := range c.Steps {
			var current []topicSource
			b := testReviewBatch(t, map[int64]store.Event{})
			b.store = s
			op := reviewOperation{Target: memory.ToolMemory, Action: step.Action, OldText: step.Before, Content: step.After}
			for j, src := range step.Sources {
				_, ev := distillEvent(t, e, th, store.TurnDone, src.Kind, src.Text)
				handle := int64(j + 1)
				b.sources[handle] = ev
				op.Evidence = append(op.Evidence, reviewCitation{handle, src.Text})
				if j < 3 {
					current = append(current, topicSource{ev.ThreadID, ev.Seq, ev.Kind, ev.CreatedAt.UTC()})
				}
			}
			receipt, err := b.InvokableRun(t.Context(), encodeReviewOperations(t, []reviewOperation{op}))
			if err != nil || !strings.Contains(receipt, `"success":true`) {
				t.Fatal("edit failed")
			}
			if i > 0 {
				args, _ := json.Marshal(map[string]string{"query": step.Before})
				result, err := reader.InvokableRun(t.Context(), string(args))
				var page struct {
					Items []struct {
						Text     string
						History  topicSources
						Previous bool `json:"matched_previous_revision"`
					}
				}
				if err != nil || json.Unmarshal([]byte(result), &page) != nil || len(page.Items) != 1 {
					t.Fatal("topic lookup failed")
				}
				item := page.Items[0]
				if item.Text != step.After || !item.Previous || !slices.Equal(item.History.Current, current) || !slices.Equal(item.History.Previous, previous) || item.History.Unavailable != 0 {
					t.Fatal("wrong topic or event attribution")
				}
				if topicCanCiteItself(t, e, th, string(args), result) {
					eligible++
				}
				count++
				refs += len(current) + len(previous)
			}
			previous = current
		}
	}
	if count == 0 {
		t.Fatal("no replacement cases")
	}
	t.Logf("lookups=%d verified locators=%d graph citations offered=%d", count, refs, eligible)
	if eligible != 0 {
		t.Error("derived topic appeared as an independent source")
	}
}

// Persist each result through the same event mapping as a live read.
// A new turn keeps the set of eligible receipts unambiguous.
func topicCanCiteItself(t *testing.T, e *Engine, th *store.Thread, args, result string) bool {
	t.Helper()
	turn, _ := distillEvent(t, e, th, store.TurnDone, KindUser, "lookup")
	a := accumulator{threadID: th.ID, turnID: turn.ID}
	n := swarm.Notification{ToolCallID: "topic", ToolName: memory.ToolProjectTopic, AgentID: swarm.DefaultManagerID, Kind: swarm.NotifyToolCall, Text: memory.ToolProjectTopic + "(" + args + ")"}
	call := a.event(n, n.Kind.String())
	n.Kind, n.Text = swarm.NotifyToolResult, result
	receipt := a.event(n, n.Kind.String())
	if call.Text == "" || receipt.Text != result || e.store.AppendEvent(&call) != nil || e.store.AppendEvent(&receipt) != nil {
		t.Fatal("topic pair not persisted intact")
	}
	sources, err := e.store.GraphEvidenceSources(t.Context(), store.GraphCaller{ThreadID: th.ID, TurnID: turn.ID, AgentID: swarm.DefaultManagerID})
	if err != nil {
		t.Fatal("cannot inspect graph sources")
	}
	return len(sources) > 0
}
