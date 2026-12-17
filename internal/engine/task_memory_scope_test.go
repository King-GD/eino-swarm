package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/LubyRuffy/eino-swarm/internal/tools"
)

// A manager can receive a tool before a project move, yet call it after the
// move. Filtering its next request must also block guessed or replayed calls.
func TestManagerCannotWriteOldMemoryAfterAChangeDuringGeneration(t *testing.T) {
	for _, action := range []string{"unchanged", "off", "master", "move", "library", "back-on"} {
		t.Run(action, func(t *testing.T) {
			var requests atomic.Int32
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			const note = "Keep inspection summaries short."
			e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
				if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
					return
				}
				answer := func() { writeContextFlowReply(w, req.Stream, map[string]any{"content": "Finished."}, "stop") }
				if !requestHasTool(req, "spawn_agent") {
					answer()
					return
				}
				n := requests.Add(1)
				want := n == 1 || action == "unchanged" || action == "back-on"
				if requestHasTool(req, memory.ToolMemory) != want || requestHasTool(req, memory.ToolSkillManage) != want {
					t.Errorf("wrong write offer on request %d, want %v", n, want)
				}
				switch n {
				case 1:
					close(entered)
					<-release
					scriptedToolReply(w, req, "remember", memory.ToolMemory, `{"action":"add","content":"Keep inspection summaries short."}`)
				case 2:
					receipt := scriptedToolReceipt(req, "remember")
					if want != strings.Contains(receipt, `"success":true`) || !want && !strings.Contains(receipt, "scope_changed") {
						t.Errorf("unexpected note receipt %q", receipt)
					}
					// Force a second call even when the new request no longer offers it.
					scriptedToolReply(w, req, "procedure", memory.ToolSkillManage, `{"action":"create","name":"inspection","description":"Inspect the report.","content":"Check the report and list changes."}`)
				default:
					receipt := scriptedToolReceipt(req, "procedure")
					if want != strings.Contains(receipt, `"success":true`) || !want && !strings.Contains(receipt, "scope_changed") {
						t.Errorf("unexpected skill receipt %q", receipt)
					}
					answer()
				}
			})
			t.Cleanup(unblock)
			e.cfg.Memory.AutoReview = false
			original, th := projectThread(t, e)
			destination, _ := projectThread(t, e)
			turn, err := e.StartTurn(th.ID, note)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("no manager request")
			}
			switch action {
			case "off", "back-on":
				_, err = e.UpdateProject(original.ID, nil, nil, nil, new(false))
				if err == nil && action == "back-on" {
					_, err = e.UpdateProject(original.ID, nil, nil, nil, new(true))
				}
			case "master":
				err = e.cfg.Update(func(c *config.Config) error { c.Memory.Enabled = false; return nil })
			case "move":
				err = e.MoveThread(th.ID, destination.ID)
			case "library":
				err = e.MoveThread(th.ID, "")
			}
			if err != nil {
				t.Fatal(err)
			}
			unblock()
			if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone || requests.Load() != 3 {
				t.Fatalf("status=%s requests=%d", got.Status, requests.Load())
			}
			want := action == "unchanged" || action == "back-on"
			originalNotes, err := e.ProjectMemory(original.ID).Read()
			if err != nil {
				t.Fatal(err)
			}
			originalSkills := listedSkillNames(t, e, original.ID)
			if want {
				if len(originalNotes.Entries) != 1 || originalNotes.Entries[0] != note || originalSkills != "inspection" {
					t.Fatalf("ordinary writes failed: %v, %s", originalNotes.Entries, originalSkills)
				}
			} else if len(originalNotes.Entries) != 0 || originalSkills != "" {
				t.Errorf("retained tools changed the original project: %v, %s", originalNotes.Entries, originalSkills)
			}
			dest, err := e.ProjectMemory(destination.ID).Read()
			if err != nil || len(dest.Entries) != 0 || listedSkillNames(t, e, destination.ID) != "" {
				t.Fatalf("unexpected write to destination: %v, %v", dest.Entries, err)
			}
			if !want {
				events, err := e.store.ListTurnEvents(turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				refusals := 0
				for _, ev := range events {
					if ev.Kind == "tool_result" && (ev.ToolCallID == "remember" || ev.ToolCallID == "procedure") {
						var reply struct {
							Success *bool
							Code    string
						}
						if json.Unmarshal([]byte(ev.Text), &reply) == nil && reply.Code == "scope_changed" && reply.Success != nil && !*reply.Success {
							refusals++
						}
					}
				}
				if refusals != 2 {
					t.Errorf("only %d durable refusals", refusals)
				}
			}
		})
	}
}

type descriptorOnlyMemoryWriter struct{}

func (descriptorOnlyMemoryWriter) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: memory.ToolMemory}, nil
}

func TestTaskMemoryCannotBindAnUnverifiedWriterOrUseACancelledScope(t *testing.T) {
	e := newTestEngine(t)
	_, th := projectThread(t, e)
	pc, err := e.projectContextFor(th)
	if err != nil {
		t.Fatal(err)
	}
	turn := mustStoredTurn(t, e, th.ID, store.Turn{})
	scope := e.turnMemoryScope(th.ID, turn.ID, pc, false)
	for _, bad := range []tool.BaseTool{nil, &reviewBoundaryBadInfoTool{}, &reviewReceiptFixture{}, descriptorOnlyMemoryWriter{}} {
		if err := scope.bindTaskTools(t.Context(), []tool.BaseTool{bad}); err == nil {
			t.Fatalf("unverified tool %T was mounted", bad)
		}
	}
	mounted := append([]tool.BaseTool(nil), pc.tools...)
	if err := scope.bindTaskTools(t.Context(), mounted); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	pending := make(map[string]bool)
	for _, name := range append(memory.Names(), memory.ToolProjectTopic) {
		pending[name] = true
	}
	for i, base := range mounted {
		writer, ok := base.(*scopedMemoryTool)
		if !ok {
			if pc.tools[i] != base {
				t.Fatal("changed an unrelated tool")
			}
			continue
		}
		if !pending[writer.name] {
			t.Fatalf("unexpected or duplicate scoped tool %q", writer.name)
		}
		delete(pending, writer.name)
		if pc.tools[i] == base {
			t.Fatal("mutated the reusable tool list")
		}
		out, err := writer.InvokableRun(cancelled, `{"action":"add","content":"Unverified text"}`)
		if err != nil || !strings.Contains(out, "memory_scope_unavailable") || !store.ToolResultCannotSettle(out) {
			t.Fatalf("unverified scope produced %q, %v", out, err)
		}
	}
	notes, err := pc.memory.Read()
	if len(pending) != 0 || err != nil || len(notes.Entries) != 0 {
		t.Fatalf("unchecked tools=%v notes=%v err=%v", pending, notes.Entries, err)
	}
}

func TestManagerCanUseOriginallyMountedMemoryAgainAfterItIsEnabled(t *testing.T) {
	const text = "Keep a short delivery summary."
	var requests atomic.Int32
	start := make(chan struct{})
	var e *Engine
	var projectID string
	e, _ = distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
		if replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
			return
		}
		answer := func() { writeContextFlowReply(w, req.Stream, map[string]any{"content": "Done."}, "stop") }
		if !requestHasTool(req, "spawn_agent") {
			answer()
			return
		}
		<-start
		n := requests.Add(1)
		if requestHasTool(req, memory.ToolMemory) != (n != 2) {
			t.Errorf("wrong offer on request %d", n)
		}
		if n == 1 || n == 2 {
			if _, err := e.UpdateProject(projectID, nil, nil, nil, new(n == 2)); err != nil {
				t.Error(err)
			}
			if n == 1 {
				scriptedToolReply(w, req, "stale", memory.ToolMemory, `{"action":"add","content":"Earlier text."}`)
			} else {
				if !strings.Contains(scriptedToolReceipt(req, "stale"), "scope_changed") {
					t.Error("the disabled note was not refused")
				}
				scriptedToolReply(w, req, "observe", memory.ToolSkillView, `{"name":"unlisted"}`)
			}
			return
		}
		if n == 3 {
			scriptedToolReply(w, req, "fresh", memory.ToolMemory, `{"action":"add","content":"Keep a short delivery summary."}`)
			return
		}
		answer()
	})
	e.cfg.Memory.AutoReview = false
	p, th := projectThread(t, e)
	projectID = p.ID
	close(start)
	turn, err := e.StartTurn(th.ID, text)
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone || requests.Load() != 4 {
		t.Fatalf("status=%s requests=%d", got.Status, requests.Load())
	}
	notes, err := e.ProjectMemory(p.ID).Read()
	if err != nil || len(notes.Entries) != 1 || notes.Entries[0] != text {
		t.Fatalf("wrong notes %v err=%v", notes.Entries, err)
	}
}

// Failing to identify a mounted tool must abort manager setup before any
// unverified capability reaches the model or the executor.
func TestTaskMemorySetupStopsOnAnUnidentifiedTool(t *testing.T) {
	e := newTestEngine(t)
	_, th := projectThread(t, e)
	pc, err := e.projectContextFor(th)
	if err != nil {
		t.Fatal(err)
	}
	bad := &reviewBoundaryBadInfoTool{}
	pc.tools = append(pc.tools, bad)
	turn := mustStoredTurn(t, e, th.ID, store.Turn{})
	reg := swarm.NewRegistry()
	defer reg.Close()
	acc := newAccumulator(e, th.ID, turn.ID, 0)
	defer acc.flushAll()
	_, err = e.runtimeFor(th.ID).runOwnedTestManager(t.Context(), turn, reg, acc, &tools.Set{}, pc, nil)
	if err == nil || !strings.Contains(err.Error(), "review tool metadata unavailable") || bad.invoked.Load() {
		t.Fatalf("unverified tool reached task setup: err=%v invoked=%v", err, bad.invoked.Load())
	}
}
