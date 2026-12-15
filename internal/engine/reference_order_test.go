package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
)

// One worker may still be executing its batch while a sibling starts a new
// one. Their reading flags must never reset or block each other.
func TestProjectLookupOrderBelongsToOneWorker(t *testing.T) {
	e := newTestEngine(t)
	_, th := projectThread(t, e)
	set, err := e.conversationTools(t.Context(), th)
	if err != nil {
		t.Fatal(err)
	}
	for _, enabled := range []bool{false, true} {
		e.cfg.Memory.RelevantContext = enabled
		pc, err := e.projectContextFor(th)
		if err != nil {
			t.Fatal(err)
		}
		reg := e.newTurnRegistry(nil, set, pc)
		middlewares := reg.WorkerConfiguration().WorkerMiddlewares
		var guards []*referenceOrder
		for _, id := range []string{"one", "two"} {
			for _, layer := range middlewares(swarm.AgentIdentity{AgentID: id}) {
				if order, ok := layer.(*referenceOrder); ok {
					guards = append(guards, order)
				}
			}
		}
		reg.Close()
		if enabled && (len(guards) != 2 || guards[0] == guards[1]) || !enabled && len(guards) != 0 {
			t.Fatalf("enabled=%v, worker orders %v", enabled, guards)
		}
	}
}

// The same handler is reused for a new model decision. Test both calling
// conventions, including tools that are currently synchronous.
func TestProjectLookupOrderAllowsReadsAndTheNextSubmission(t *testing.T) {
	for _, name := range []string{"write", "edit", "memory", "skill_manage", ToolProposePlan, "read", memory.ToolProjectTopic} {
		r := &referenceOrder{}
		hits := 0
		call := &adk.ToolContext{Name: name, CallID: "current"}
		plain, err := r.WrapInvokableToolCall(t.Context(), func(context.Context, string, ...tool.Option) (string, error) {
			hits++
			return "observed", nil
		}, call)
		if err != nil {
			t.Fatal(err)
		}
		stream, err := r.WrapStreamableToolCall(t.Context(), func(context.Context, string, ...tool.Option) (*schema.StreamReader[string], error) {
			hits++
			return schema.StreamReaderFromArray([]string{"observed"}), nil
		}, call)
		if err != nil {
			t.Fatal(err)
		}
		for _, query := range []string{memory.ToolProjectTopic, "read"} {
			state := &adk.ChatModelAgentState{Messages: []adk.Message{schema.AssistantMessage("", []schema.ToolCall{
				{ID: "current", Function: schema.FunctionCall{Name: name}},
				{ID: "second", Function: schema.FunctionCall{Name: query}},
			})}}
			ctx, _, err := r.AfterModelRewriteState(t.Context(), state, nil)
			if err != nil {
				t.Fatal(err)
			}
			before := hits
			result, err := plain(ctx, "{}")
			if err != nil {
				t.Fatal(err)
			}
			reading, err := stream(ctx, "{}")
			if err != nil {
				t.Fatal(err)
			}
			other, err := reading.Recv()
			reading.Close()
			if err != nil || result != other {
				t.Fatal(name, result, other, err)
			}
			if query == memory.ToolProjectTopic && name != "read" && name != memory.ToolProjectTopic {
				if result != pendingReferenceResult || hits != before {
					t.Error("published prematurely", name)
				}
			} else if result != "observed" || hits != before+2 {
				t.Error("unexpected refusal", name)
			}
		}
	}
}

// Parallel tool calls cannot use one another's results. Observe an actual
// attempted file, draft and memory change before the manager sees the reply.
// A separate publication after inspection must remain possible.
func TestProjectLookupCannotBeBundledWithItsOwnConclusion(t *testing.T) {
	for _, kind := range []string{"write", memory.ToolMemory, ToolProposePlan} {
		t.Run(kind, func(t *testing.T) {
			const rule = "Orbit classification is from the current register."
			var managers atomic.Int32
			var destination atomic.Value
			e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
				if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
					return
				}
				done := func() { writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop") }
				if len(req.Tools) == 0 {
					done()
					return
				}
				args := func(value string) string {
					fields := map[string]string{"file_path": "out", "content": value}
					switch kind {
					case ToolProposePlan:
						fields = map[string]string{"markdown": value}
					case memory.ToolMemory:
						fields = map[string]string{"action": "add", "content": value}
					}
					encoded, _ := json.Marshal(fields)
					return string(encoded)
				}
				switch managers.Add(1) {
				case 1:
					if !requestHasTool(req, kind) || !requestHasTool(req, memory.ToolProjectTopic) {
						t.Error("fixture has no relevant tools")
					}
					writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": []any{
						map[string]any{"index": 0, "id": "early", "type": "function", "function": map[string]any{"name": kind, "arguments": args("early draft")}},
						map[string]any{"index": 1, "id": "doc", "type": "function", "function": map[string]any{"name": memory.ToolProjectTopic, "arguments": `{"query":"Orbit"}`}},
					}}, "tool_calls")
				case 2:
					if !strings.Contains(scriptedToolReceipt(req, "doc"), rule) {
						t.Error("missing project evidence")
					}
					if !strings.Contains(scriptedToolReceipt(req, "early"), "project_evidence_pending") {
						t.Error("simultaneous publication reached the tool")
					}
					if kind != memory.ToolMemory {
						if _, err := os.Stat(destination.Load().(string)); !os.IsNotExist(err) {
							t.Errorf("early output escaped: %v", err)
						}
					}
					graphToolCall(w, req, "checked", kind, args("verified draft"))
				default:
					done()
				}
			})
			e.cfg.Memory.Enabled = true
			e.cfg.Memory.AutoReview = false
			e.cfg.Memory.AutoDream = false
			e.cfg.Memory.RelevantContext = true
			e.cfg.Swarm.AutoTitle = false
			p, err := e.CreateProject("Review", "", "", true)
			if err != nil {
				t.Fatal(err)
			}
			th := distillFixtureThread(t, e, p.ID, "reference ordering")
			mem := e.ProjectMemory(p.ID)
			empty, err := mem.Knowledge()
			if err != nil {
				t.Fatal(err)
			}
			if _, err = mem.SaveKnowledge(empty.Rev, rule); err != nil {
				t.Fatal(err)
			}
			if kind == ToolProposePlan {
				if err := e.SetPlanMode(th.ID, true); err != nil {
					t.Fatal(err)
				}
				destination.Store(e.threadPlanFile(th.ID))
			} else {
				destination.Store(filepath.Join(e.WorkspaceDir(th.ID), "out"))
			}
			turn, err := e.StartTurn(th.ID, "Check the Orbit classification.")
			if err != nil {
				t.Fatal(err)
			}
			end := waitForTurn(t, e, turn.ID)
			waitSettled(t, e, th.ID)
			if end.Status != store.TurnDone || managers.Load() != 3 {
				t.Fatal(end.Status, managers.Load(), end.Error)
			}
			if kind == memory.ToolMemory {
				snap, err := mem.Read()
				if err != nil || len(snap.Records) != 1 || snap.Records[0].Text != "verified draft" {
					t.Error("unexpected notes", snap.Records, err)
				}
				return
			}
			data, err := os.ReadFile(destination.Load().(string))
			if err != nil || string(data) != "verified draft" {
				t.Error(string(data), err)
			}
		})
	}
}
