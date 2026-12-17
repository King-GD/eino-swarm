package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

func TestScheduledPreambleWithoutRecurringOwnerOrDurableCount(t *testing.T) {
	for _, oneShot := range []bool{true, false} {
		name := "storage failure"
		if oneShot {
			name = "one shot"
		}
		t.Run(name, func(t *testing.T) {
			e, f := newScheduledResultEngine(t, func(w http.ResponseWriter, _ int, req scheduleCompletionRequest) {
				writeContextFlowReply(w, req.Stream, map[string]any{"content": "Preparing a check."}, "stop")
			}, func(_ int, _ scheduleCompletionRequest) string {
				return `{"claims":[],"scheduled_result":"preamble_only"}`
			})
			th, err := e.CreateThread("Check a stored value", "", "")
			if err != nil {
				t.Fatal(err)
			}
			in := ScheduleInput{Kind: store.ScheduleThread, ThreadID: th.ID, Title: "Observation", Prompt: scheduleWaitPrompt, CreatedBy: store.ScheduleCreatedHuman}
			if oneShot {
				in.DelayS = 60
			} else {
				in.EveryS = 60
				if err := e.Store().DB().Exec("CREATE TRIGGER ignore_new_count BEFORE UPDATE OF preamble_streak ON schedule_runs BEGIN SELECT RAISE(IGNORE); END").Error; err != nil {
					t.Fatal(err)
				}
			}
			sch, err := e.CreateSchedule(in)
			if err != nil {
				t.Fatal(err)
			}
			turn, err := e.RunScheduleNow(sch.ID)
			if err != nil {
				t.Fatal(err)
			}
			got := waitForTurn(t, e, turn.ID)
			run := waitForScheduleRun(t, e, turn.ScheduleRunID)
			state, err := e.GetSchedule(sch.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got.Status != store.TurnError || got.Final != "" || !strings.Contains(got.Error, scheduledPreambleReason) ||
				strings.Contains(got.Error, "could not be saved") == oneShot || strings.Contains(got.Error, "paused") ||
				run.PreambleStreak != 0 || run.Status != store.ScheduleRunError || run.Summary != got.Error || len(f.snapshot()) != 1 ||
				(oneShot && state.Status != store.ScheduleDone) || (!oneShot && state.Status != store.ScheduleActive) {
				t.Fatalf("status=%q err=%q run=%+v schedule=%q calls=%d", got.Status, got.Error, run, state.Status, len(f.snapshot()))
			}
		})
	}
}

func TestScheduledPreambleSupersededOrStoppedDuringReview(t *testing.T) {
	for _, action := range []string{"steer", "stop"} {
		t.Run(action, func(t *testing.T) {
			const private = "Preparing the next review."
			const result = "The observation is complete."
			entered, release := make(chan struct{}), make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			e, f := newScheduledResultEngine(t, func(w http.ResponseWriter, n int, req scheduleCompletionRequest) {
				for _, m := range req.Messages {
					if strings.Contains(m.Content, private) {
						t.Error("superseded answer was replayed")
					}
				}
				text := private
				if n > 1 {
					text = result
				}
				writeContextFlowReply(w, req.Stream, map[string]any{"content": text}, "stop")
			}, func(n int, _ scheduleCompletionRequest) string {
				if n == 1 {
					close(entered)
					<-release
					return `{"claims":[],"scheduled_result":"preamble_only"}`
				}
				return `{"claims":[],"scheduled_result":"answer"}`
			})
			defer unblock()
			_, turn := startScheduleCompletionTurn(t, e, "automatic")
			select {
			case <-entered:
			case <-time.After(20 * time.Second):
				t.Fatal("review not reached")
			}
			if action == "stop" {
				if err := e.Interrupt(turn.ThreadID); err != nil {
					t.Fatal(err)
				}
			} else if err := e.Steer(turn.ThreadID, "Give the current observation."); err != nil {
				t.Fatal(err)
			}
			unblock()
			got := waitForTurn(t, e, turn.ID)
			run := waitForScheduleRun(t, e, turn.ScheduleRunID)
			if run.PreambleStreak != 0 || strings.Contains(got.Error, scheduledPreambleReason) || strings.Contains(replayDump(t, e, turn.ThreadID), private) {
				t.Fatalf("interrupted policy affected scheduled result: %q %+v", got.Error, run)
			}
			if action == "stop" {
				if got.Status != store.TurnCancelled || len(f.snapshot()) != 1 {
					t.Fatalf("stop=%s requests=%d", got.Status, len(f.snapshot()))
				}
			} else if got.Status != store.TurnDone || got.Final != result || len(f.snapshot()) != 2 {
				t.Fatalf("steer=%s final=%q err=%q calls=%d", got.Status, got.Final, got.Error, len(f.snapshot()))
			}
		})
	}
}

func TestScheduledPreambleResponsesDoesNotReplayWithheldOutputOrCursor(t *testing.T) {
	t.Run("direct", func(t *testing.T) { runScheduledResponsesTest(t, false) })
	t.Run("large account replay", func(t *testing.T) { runScheduledResponsesTest(t, true) })
}

func runScheduledResponsesTest(t *testing.T, account bool) {
	const model = "offline-scheduled"
	const marker = "archived-observation"
	const recent = "latest-observation"
	const requestID = "0123456789abcdef0123456789abcdef"
	auth := ""
	if account {
		auth = "Bearer fixture"
	}
	const private = "I will start checking shortly."
	const final = "No new observations."
	var managers, checks atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Stream   bool                  `json:"stream"`
			Tools    []json.RawMessage     `json:"tools"`
			Model    string                `json:"model"`
			Input    []answerResponsesItem `json:"input"`
			Choice   string                `json:"tool_choice"`
			Previous string                `json:"previous_response_id"`
		}
		if r.URL.Path != "/responses" || r.Header.Get("Authorization") != auth || json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != model || len(req.Input) == 0 || len(req.Input[0].Content) == 0 {
			t.Error("invalid offline Responses request")
			http.Error(w, "invalid", 400)
			return
		}
		input, _ := json.Marshal(req.Input)
		if req.Previous != "" {
			t.Error("unexpected cursor")
		}
		text := final
		switch req.Input[0].Content[0].Text {
		case sessionMemoryPrompt():
			if !account || strings.Contains(string(input), private) {
				t.Error("unexpected memory refresh or leaked candidate")
			}
			text = "The earlier inspection is complete."
		case scheduledResultPrompt:
			n := checks.Add(1)
			if req.Stream || req.Choice != "none" || len(req.Tools) != 0 || len(req.Input) != 2 || strings.Contains(string(input), marker) || strings.Contains(string(input), recent) || strings.Contains(string(input), private) != (n == 1) {
				t.Error("wrong isolated review input")
			}
			text = `{"claims":[],"scheduled_result":"answer"}`
			if n == 1 {
				text = `{"claims":[],"scheduled_result":"preamble_only"}`
			}
		default:
			if !req.Stream || len(req.Tools) == 0 || (req.Choice != "" && req.Choice != "auto") || strings.Contains(string(input), private) {
				t.Error("unexpected manager input")
			}
			if account {
				if strings.Contains(string(input), marker) || !strings.Contains(string(input), recent) || len(req.Input) > 16 {
					t.Errorf("wrong account replay: %d input items", len(req.Input))
				}
				t.Logf("account Responses manager: %d input items, %d serialized input bytes", len(req.Input), len(input))
			}
			if managers.Add(1) == 1 {
				w.Header().Set("X-Request-ID", requestID)
				text = private
			}
		}
		writeAnswerResponses(w, req.Stream, []map[string]any{{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": text}}}})
	}))
	t.Cleanup(endpoint.Close)
	var e *Engine
	if account {
		e = newAccountEngine(t, endpoint.URL, model)
		source, err := provider.NewAccountSource(accountCatalogID, "Test account", endpoint.URL, "fixture", provider.Catalog{
			Names: []string{model}, Windows: map[string]int{model: 1 << 20},
		})
		if err != nil {
			t.Fatal(err)
		}
		source.SetCapabilities(&provider.SourceCapabilities{Authorized: true, Available: true, Configurable: true, Capabilities: map[string]provider.RoleCapability{
			"conversation": {Supported: true, Available: true, Configurable: true, Endpoints: []string{config.APIModeChatCompletions, config.APIModeResponses}},
		}})
		e.pool.SetAccountSource(source)
		if err := e.cfg.Update(func(cfg *config.Config) error {
			cfg.Swarm.AutoCompactTokens, cfg.Swarm.GoalAutoCompactPercent, cfg.Swarm.CompactKeepMessages = 80_000, 80, 5
			cfg.Swarm.ScheduleAnswerModel = config.ScheduleAnswerChat
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	} else {
		e = newTestEngine(t)
		e.cfg.Swarm.AutoTitle, e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false, false
		e.cfg.Models.Default = "offline-results"
		e.cfg.Models.Providers = []config.Provider{{ID: e.cfg.Models.Default, BaseURL: endpoint.URL, Model: model, APIMode: config.APIModeResponses, ContextWindow: 128000}}
		e.pool = provider.New(e.cfg)
	}
	clk := newScheduleClock()
	e.now = clk.Now
	thread, err := e.CreateThread("Inspect recent changes", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if account {
		seedLongScheduledHistory(t, e, thread.ID, marker, recent)
	}
	sch := armDueWake(t, e, clk, thread.ID, 60)
	e.fireDueSchedules()
	turn := onlyContextFlowTurn(t, e, thread.ID)
	got := waitForTurn(t, e, turn.ID)
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	if got.Status != store.TurnError || !strings.Contains(got.Error, scheduledPreambleReason) || run.PreambleStreak != 1 {
		t.Fatalf("turn=%q err=%q streak=%d", got.Status, got.Error, run.PreambleStreak)
	}
	trace, err := e.Store().ReadTurnTrace(t.Context(), turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(trace)
	if strings.Contains(string(raw), private) || !strings.Contains(string(raw), `"response_status":"completed"`) || !strings.Contains(string(raw), `"finish_reason":"stop"`) {
		t.Error("trace lacks completion metadata or exposed the private candidate")
	}
	var managerFound bool
	for _, call := range trace.Calls {
		if isManagerAgent(call.AgentID) {
			managerFound = call.RequestID == requestID && call.ResponseStatus == "completed" && call.FinishReason == "stop" && call.ToolCallSignal == "none"
		}
	}
	if !managerFound {
		t.Fatal("first manager call lacks transport evidence")
	}
	if account {
		saved, err := e.Store().GetThread(thread.ID)
		if err != nil || saved.CompactThroughSeq == 0 || e.pool.WindowFor(saved.ProviderID, saved.Model) != 1<<20 {
			t.Fatal("the compacted account replay was not saved or its model window changed")
		}
	}
	next, err := e.RunScheduleNow(sch.ID)
	if err != nil {
		t.Fatal(err)
	}
	got = waitForTurn(t, e, next.ID)
	run = waitForScheduleRun(t, e, next.ScheduleRunID)
	if got.Status != store.TurnDone || got.Final != final || run.PreambleStreak != 0 || managers.Load() != 2 || checks.Load() != 2 {
		t.Fatalf("turn=%q err=%q manager=%d policy=%d", got.Status, got.Error, managers.Load(), checks.Load())
	}
}
