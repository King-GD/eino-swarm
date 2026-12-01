package engine

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/memory"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/components/tool"
	"gorm.io/gorm"
)

// The durable identity must describe the bytes the tool returned, including
// when the UI receipt truncates the body and later reads see a newer revision.
func TestTaskSkillReadBindsManagerToTheReturnedCatalogAndRevision(t *testing.T) {
	for _, scope := range []string{"project", "library"} {
		t.Run(scope, func(t *testing.T) {
			const name = "check-local-receipt"
			const summary = "When comparing local records"
			body := "Compare the recorded totals.\n" + strings.Repeat("文", 65_000)
			var catalog string
			var skills *memory.Store
			var moveThread func() error
			e, _ := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
				switch step {
				case 1:
					if moveThread != nil {
						if err := moveThread(); err != nil {
							t.Errorf("move thread after tool registration: %v", err)
						}
					}
					writeScheduleCompletionTool(w, req, memory.ToolSkillView, `{"name":"check-local-receipt"}`)
				case 2:
					var found bool
					for _, msg := range req.Messages {
						if msg.Role != "tool" || msg.ToolCallID != "scheduled-completion-call" {
							continue
						}
						var result struct {
							Success bool
							Body    string
						}
						if err := json.Unmarshal([]byte(msg.Content), &result); err != nil ||
							!result.Success || result.Body != body {
							t.Errorf("skill result missing or clipped at the model: success=%t body runes=%d err=%v", result.Success, len([]rune(result.Body)), err)
						}
						found = true
					}
					if !found {
						t.Error("skill tool result did not reach the actual model request")
					}
					if _, err := skills.WriteSkill(name, summary, "Verify the totals and their units."); err != nil {
						t.Errorf("update after reading the first revision: %v", err)
					}
					writeContextFlowReply(w, req.Stream, map[string]any{"content": "Comparison complete."}, "stop")
				default:
					t.Errorf("unexpected manager request %d", step)
					writeContextFlowReply(w, req.Stream, map[string]any{"content": "Unexpected request."}, "stop")
				}
			})
			e.cfg.Memory.AutoReview = false
			projectID := ""
			if scope == "project" {
				project, err := e.CreateProject("Receipt project", "", "", true)
				if err != nil {
					t.Fatal(err)
				}
				projectID, catalog = project.ID, project.ID
				skills = e.ProjectMemory(projectID)
			} else {
				catalog, skills = memory.LibraryID, e.LibraryMemory()
			}
			skill, err := skills.WriteSkill(name, summary, body)
			if err != nil {
				t.Fatal(err)
			}
			thread, err := e.CreateThread("Compare records", "", projectID)
			if err != nil {
				t.Fatal(err)
			}
			if scope == "project" {
				destination, err := e.CreateProject("Another catalog", "", "", true)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := e.ProjectMemory(destination.ID).WriteSkill(name, summary, "Check the archive identifier."); err != nil {
					t.Fatal(err)
				}
				moveThread = func() error { return e.MoveThread(thread.ID, destination.ID) }
			}
			turn, err := e.StartTurn(thread.ID, "Compare the recorded totals.")
			if err != nil {
				t.Fatal(err)
			}
			waitTurn(t, e, turn.ID)
			for range 2 {
				events, err := e.store.ListTurnEvents(turn.ID)
				if err != nil {
					t.Fatal(err)
				}
				reads := 0
				for _, event := range events {
					if event.SkillRead == nil {
						continue
					}
					reads++
					want := memory.TaskSkillRead{Catalog: catalog, Name: name, Revision: skill.ContentDigest}
					if got := *event.SkillRead; got != want || event.AgentID != swarm.DefaultManagerID ||
						event.ToolCallID != "scheduled-completion-call" || event.ThreadID != thread.ID ||
						event.TurnID != turn.ID || event.Kind != swarm.NotifyToolResult.String() || json.Valid([]byte(event.Text)) {
						t.Fatalf("unexpected read %v, event identity=%s/%s/%s kind=%s complete=%t", got, event.ThreadID,
							event.TurnID, event.ToolCallID, event.Kind, json.Valid([]byte(event.Text)))
					}
				}
				if reads != 1 {
					t.Fatalf("got %d durable skill reads, want one", reads)
				}
			}
			if got, err := skills.ReadSkill(name); err != nil || got.Views != 1 || got.ContentDigest == skill.ContentDigest {
				t.Fatalf("reading durable events changed usage or lost the edited revision: views=%d digest=%s err=%v",
					got.Views, got.ContentDigest, err)
			}
		})
	}
}

func TestManualReviewReadsTheSkillWithoutRecordingTaskUse(t *testing.T) {
	const (
		name = "compare-local-records"
		body = "Check the recorded item count."
	)
	var requests atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode actual review request: %v", err)
			http.Error(w, "invalid test request", http.StatusBadRequest)
			return
		}
		switch step := requests.Add(1); step {
		case 1:
			writeScheduleCompletionTool(w, req, memory.ToolSkillView, `{"name":"compare-local-records"}`)
		case 2:
			var viewed bool
			for _, msg := range req.Messages {
				if msg.Role == "tool" && strings.Contains(msg.Content, body) {
					viewed = true
					if memory.TaskReadFromResult(msg.Content) != nil {
						t.Error("reviewer received a task read receipt")
					}
				}
			}
			if !viewed {
				t.Error("procedure did not reach the actual review model request")
			}
			writeContextFlowReply(w, req.Stream, map[string]any{"tool_calls": []any{map[string]any{
				"index": 0, "id": "finish-compare-review", "type": "function",
				"function": map[string]any{"name": memory.ToolApplyReview, "arguments": `{"changes":[]}`},
			}}}, "tool_calls")
		default:
			t.Errorf("unexpected review request %d", step)
			writeContextFlowReply(w, req.Stream, map[string]any{"content": "Unexpected request."}, "stop")
		}
	}))
	t.Cleanup(endpoint.Close)
	e := newTestEngine(t)
	e.cfg.Models.Providers[0].BaseURL = endpoint.URL
	e.cfg.Models.Providers[0].Model = "offline-skill-review"
	e.pool = provider.New(e.cfg)
	thread, turn, pc := qualityReviewTurn(t, e, store.TurnDone, []store.Event{
		{Kind: KindUser, Text: "Compare the recorded item count."},
	})
	if _, err := pc.memory.WriteSkill(name, "When comparing local stock records", body); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ReviewTurn(thread.ID); err != nil {
		t.Fatal(err)
	}
	review := waitForReview(t, e, turn.ID)
	var outcome reviewOutcome
	if err := json.Unmarshal([]byte(review.Text), &outcome); err != nil ||
		outcome.Trigger != "manual" || outcome.Catalog != thread.ProjectID || outcome.Err != "" {
		t.Fatalf("review outcome = %+v, %v", outcome, err)
	}
	if got, err := pc.memory.ReadSkill(name); err != nil || got.Views != 0 || requests.Load() != 2 {
		t.Fatalf("maintenance views=%d requests=%d err=%v", got.Views, requests.Load(), err)
	}
}

func TestLiveSkillResultDoesNotAdvertiseAnUndurableRead(t *testing.T) {
	e := newTestEngineAt(t, t.TempDir())
	thread, err := e.CreateThread("Trace storage", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn := mustStoredTurn(t, e, thread.ID, store.Turn{})
	mem := e.LibraryMemory()
	if _, err := mem.WriteSkill("read-records", "When reading records", "Check the header."); err != nil {
		t.Fatal(err)
	}
	view := memory.TaskViewTools(mem, memory.LibraryID)[0].(tool.InvokableTool)
	report, err := view.InvokableRun(t.Context(), `{"name":"read-records"}`)
	if err != nil || memory.TaskReadFromResult(report) == nil {
		t.Fatalf("expected a valid tool result: %q, %v", report, err)
	}
	if err := e.store.DB().Callback().Create().Before("gorm:create").Register("fail_skill_read_receipt", func(tx *gorm.DB) {
		if event, ok := tx.Statement.Dest.(*store.Event); ok && event.SkillRead != nil {
			_ = tx.AddError(errors.New("injected skill read storage failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	sub := e.Subscribe(thread.ID)
	defer sub.Close()
	acc := newAccumulator(e, thread.ID, turn.ID, 0)
	acc.onNotify(swarm.Notification{Kind: swarm.NotifyToolResult, ToolName: memory.ToolSkillView,
		ToolCallID: "skill-read", AgentID: swarm.DefaultManagerID, Text: report})
	event := waitLive(t, sub, swarm.NotifyToolResult.String(), time.Second)
	if event.Text != report || event.SkillRead != nil {
		t.Fatal("live output must survive a storage failure without durable read metadata")
	}
	events, err := e.store.ListTurnEvents(turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.ToolCallID == "skill-read" {
			t.Fatalf("storage failure left a durable result: %+v", event)
		}
	}
}
