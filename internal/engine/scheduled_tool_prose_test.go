package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	swarm "github.com/LubyRuffy/eino-swarm"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
)

func TestScheduledToolProseShapes(t *testing.T) {
	const call = "<function=inspect_state><parameter=scope>x</parameter></function>"
	for _, tc := range []struct {
		name, text string
		want       bool
	}{
		{"bare", call, true},
		{"embedded", "检查中。" + call + " Next.", true},
		{"wrapper", "<tool_call>\n" + call + "\n</tool_call>", true},
		{"no arguments", "<FUNCTION = 'read-items_2'>\n</FUNCTION>", true},
		{"named attributes", `<function name="task.read"><parameter name="scope">x</parameter></function>`, true},
		{"unfinished parameters", "checking\n<function=inspect>\n<parameter=scope>value", true},
		{"unfinished opener", "checking\n<function=inspect>", true},
		{"json envelope", `<tool_call>{"name":"inspect","arguments":{}}</tool_call>`, true},
		{"after example", "`" + call + "`\n" + call, true},
		{"plain parameter", "<parameter=scope>x</parameter>", false},
		{"ordinary markup", "Done. <status>OK</status>", false},
		{"XML documentation", `<function name="read">Returns the current value.</function>`, false},
		{"plain prose", "The function returned a result.", false},
		{"text about syntax", "An opener like <function=inspect> starts the block.", false},
		{"escaped documentation", "&lt;function=inspect&gt;...&lt;/function&gt;", false},
		{"inline example", "The output was `" + call + "`.", false},
		{"fenced sample", "Example:\n```xml\n" + call + "\n```\nDone.", false},
		{"tilde sample", "~~~\n" + call + "\n~~~", false},
		{"quoted message", "> " + call + "\nRejected.", false},
		{"invalid name", "<function=><parameter=x>v</parameter></function>", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasToolProseCall(tc.text); got != tc.want {
				t.Fatalf("hasToolProseCall(%q)=%t, want %t", tc.text, got, tc.want)
			}
		})
	}
}

func TestScheduledToolProseRequiresAnOfferedToolAndAnUnstructuredFinal(t *testing.T) {
	const text = "<function=probe></function>"
	b := newManagerAnswerBuffer(&accumulator{threadID: "thread", turnID: "turn"})
	state := &adk.ChatModelAgentState{Messages: []*schema.Message{schema.AssistantMessage(text, nil)}}
	if _, _, err := b.AfterModelRewriteState(t.Context(), state, nil); err != nil || b.unexecutedToolProse(text, nil) != nil {
		t.Fatalf("tool-free request was classified as a missed call: %v", err)
	}
	state.ToolInfos = []*schema.ToolInfo{{Name: "probe"}}
	state.Messages[0].ToolCalls = []schema.ToolCall{{ID: "actual"}}
	if _, _, err := b.AfterModelRewriteState(t.Context(), state, nil); err != nil || b.unexecutedToolProse(text, nil) != nil {
		t.Fatalf("a structured call was treated as prose-only: %v", err)
	}
	restored := &pendingScheduleAnswer{Final: text, Events: []store.Event{
		{Kind: "agent_message", MessageID: "original"}, {Kind: kindWorkerProgress},
	}}
	if ev := b.unexecutedToolProse(text, restored); ev == nil || ev.MessageID != "original" || ev.Text != text {
		t.Fatalf("lost original restored output: %+v", ev)
	}
	restored.HistoryReport = &pendingHistoryReport{}
	if b.unexecutedToolProse(text, restored) != nil {
		t.Fatal("host-rendered history was mistaken for model output")
	}
}

func TestScheduledToolProseCorrectionPreservesOnlyRealExecutions(t *testing.T) {
	const final = "The stored state is unchanged."
	const marker = "prose-must-not-run"
	const actual = `{"command":"echo actual-receipt >> executions.txt && echo verified-output"}`
	for _, tc := range []struct {
		name, trigger string
		toolAt        int
	}{
		{"plain text correction", "automatic", 0},
		{"structured correction", "run now", 2},
		{"previous result cannot validate a later printed call", "automatic", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chunks := []string{"Checking.\n<fun", "ction=exec>\n<parameter=command>echo " + marker + " >> executions.txt", "</parameter>\n</function>"}
			raw := strings.Join(chunks, "")
			e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, request scheduleCompletionRequest) {
				switch {
				case step == tc.toolAt:
					writeScheduleCompletionTool(w, request, "exec", actual)
				case step == 1 || step == 2 && tc.toolAt == 1:
					w.Header().Set("Content-Type", "text/event-stream")
					for i, part := range chunks {
						delta := map[string]any{"content": part}
						if i == 0 {
							delta["role"] = "assistant"
						}
						data, err := json.Marshal(map[string]any{"index": 0, "delta": delta})
						if err != nil {
							t.Error(err)
							return
						}
						fmt.Fprintf(w, "data: {\"choices\":[%s]}\n\n", data)
					}
					fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
				default:
					writeContextFlowReply(w, request.Stream, map[string]any{"content": final}, "stop")
				}
			})
			// The structural check must also work with schedule-claim screening disabled.
			e.cfg.Swarm.ScheduleAnswerCheck = tc.toolAt != 0
			clk := newScheduleClock()
			e.now = clk.Now
			thread, err := e.CreateThread("Scheduled verification", "", "")
			if err != nil {
				t.Fatal(err)
			}
			schedule := armDueWake(t, e, clk, thread.ID, 60)
			sub := e.Subscribe(thread.ID)
			defer sub.Close()
			if tc.trigger == "automatic" {
				e.fireDueSchedules()
			} else if _, err := e.RunScheduleNow(schedule.ID); err != nil {
				t.Fatal(err)
			}
			turn := onlyContextFlowTurn(t, e, thread.ID)
			got := waitForTurn(t, e, turn.ID)
			run := waitForScheduleRun(t, e, turn.ScheduleRunID)
			if got.Status != store.TurnDone || got.Final != final || run.Status != store.ScheduleRunFindings || !run.Unread || run.Summary != final {
				t.Fatalf("answer=%q error=%q run=%+v", got.Final, got.Error, run)
			}
			requests := fixture.snapshot()
			assertScheduleRequestsKeepToolsOptional(t, requests)
			wantRequests, wantCalls := 2, 0
			if tc.toolAt != 0 {
				wantRequests, wantCalls = 3, 1
			}
			if len(requests) != wantRequests || len(scheduleRuns(t, e, schedule.ID)) != 1 {
				t.Fatalf("requests=%d want=%d", len(requests), wantRequests)
			}
			correction := requests[1].Messages
			if tc.toolAt == 1 {
				correction = requests[2].Messages
			}
			if last := correction[len(correction)-1]; last.Role != schema.User || last.Content != scheduledToolProseCue || !strings.Contains(last.Content, "tool_calls") {
				t.Fatalf("missing correction: %+v", last)
			}
			var delivered int
			for _, message := range requests[len(requests)-1].Messages {
				if strings.Contains(message.Content, marker) {
					t.Fatal("rejected arguments reached the next request")
				}
				if message.Role == schema.Tool && message.ToolCallID == "scheduled-completion-call" && strings.Contains(message.Content, "verified-output") {
					delivered++
				}
			}
			writes, err := os.ReadFile(filepath.Join(e.WorkspaceDir(thread.ID), "executions.txt"))
			if wantCalls == 0 && !errors.Is(err, os.ErrNotExist) || wantCalls == 1 && (err != nil || strings.TrimSpace(string(writes)) != "actual-receipt") || delivered != wantCalls {
				t.Fatalf("real command writes=%q err=%v delivered=%d", writes, err, delivered)
			}
			trace, err := e.Store().ReadTurnTrace(t.Context(), turn.ID)
			if err != nil {
				t.Fatal(err)
			}
			counts := map[string]int{}
			for _, event := range trace.Events {
				counts[event.Kind]++
				if event.Kind == scheduledToolProseRejected {
					if event.Text != raw || event.MessageID == "" {
						t.Fatalf("truncated diagnostic: %+v", event)
					}
				} else if strings.Contains(event.Text, marker) || strings.Contains(event.Err, marker) {
					t.Fatalf("rejected prose reached %s", event.Kind)
				}
			}
			if counts["agent_message"] != 1 || counts["done"] != 1 || counts[scheduledToolProseRejected] != 1 ||
				counts[KindModelRetry] != 1 || counts["tool_call"] != wantCalls || counts["tool_result"] != wantCalls {
				t.Fatalf("wrong events: %v", counts)
			}
			if replay := replayDump(t, e, thread.ID); strings.Contains(replay, marker) || strings.Contains(replay, scheduledToolProseCue) || !strings.Contains(replay, final) {
				t.Fatalf("unclean assistant replay: %q", replay)
			}
			seen := false
			deadline := time.After(5 * time.Second)
			for {
				select {
				case ev := <-sub.C:
					if strings.Contains(ev.Text, marker) || strings.Contains(ev.Text, "<fun") || strings.Contains(ev.Err, marker) {
						t.Fatalf("live output leaked: %+v", ev)
					}
					if ev.Kind == scheduledToolProseRejected {
						seen = ev.Text == "" && ev.MessageID != ""
					}
					if ev.Kind == swarm.NotifyDone.String() {
						if !seen || ev.Text != final {
							t.Fatalf("live receipt=%t done=%q", seen, ev.Text)
						}
						return
					}
				case <-deadline:
					t.Fatal("missing live terminal")
				}
			}
		})
	}
}

func TestOrdinaryTurnCanDiscussToolProse(t *testing.T) {
	const literal = "<function=inspect_details></function>"
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, _ int, request scheduleCompletionRequest) {
		writeContextFlowReply(w, request.Stream, map[string]any{"content": literal}, "stop")
	})
	thread, err := e.CreateThread("Protocol reference", "", "")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := e.StartTurn(thread.ID, "Describe the format.")
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForTurn(t, e, turn.ID); got.Status != store.TurnDone || got.Final != literal || len(fixture.snapshot()) != 1 {
		t.Fatalf("ordinary turn changed: %+v", got)
	}
}

func TestScheduledToolProseCorrectionRequiresDurableEvidence(t *testing.T) {
	for _, kind := range []string{scheduledToolProseRejected, KindModelRetry} {
		t.Run(kind, func(t *testing.T) {
			const raw = "<function=verify></function>"
			e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, _ int, req scheduleCompletionRequest) {
				writeContextFlowReply(w, req.Stream, map[string]any{"content": raw}, "stop")
			})
			e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview, e.cfg.Memory.AutoDream = false, false, false
			if err := e.Store().DB().Exec(`CREATE TRIGGER deny_correction BEFORE INSERT ON events
				WHEN NEW.kind = '` + kind + `'
				BEGIN SELECT RAISE(ABORT, 'refused scheduled correction'); END`).Error; err != nil {
				t.Fatal(err)
			}
			_, turn := startScheduleCompletionTurn(t, e, "run now")
			got := waitForTurn(t, e, turn.ID)
			run := waitForScheduleRun(t, e, turn.ScheduleRunID)
			if got.Status != store.TurnError || got.Final != "" || !strings.Contains(got.Error, "refused scheduled correction") ||
				strings.Contains(got.Error, raw) || run.Status != store.ScheduleRunError || !run.Unread ||
				len(fixture.snapshot()) != 1 || countScheduledCorrections(t, e, turn.ID, scheduledToolProseReason) != 0 {
				t.Fatalf("storage failure was ignored or leaked text: turn=%+v run=%+v requests=%d", got, run, len(fixture.snapshot()))
			}
		})
	}
}

func TestScheduledToolProseAndEmptyRepliesHaveSeparateCorrections(t *testing.T) {
	const raw = "<function=inspect></function>"
	const final = "No changes."
	for _, first := range []string{"", raw} {
		order := []string{first, "", final}
		if first == "" {
			order[1] = raw
		}
		e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, _ *http.Request, step int, req scheduleCompletionRequest) {
			writeContextFlowReply(w, req.Stream, map[string]any{"content": order[min(step, len(order))-1]}, "stop")
		})
		_, turn := startScheduleCompletionTurn(t, e, "automatic")
		got := waitForTurn(t, e, turn.ID)
		run := waitForScheduleRun(t, e, turn.ScheduleRunID)
		if got.Status != store.TurnDone || got.Final != final || run.Status != store.ScheduleRunFindings || run.Summary != final ||
			len(fixture.snapshot()) != 3 || countScheduledCorrections(t, e, turn.ID, scheduledToolProseReason) != 1 ||
			countScheduledCorrections(t, e, turn.ID, scheduledNoActivityReason) != 1 {
			t.Fatalf("mixed replies %q got turn=%+v run=%+v requests=%d", order, got, run, len(fixture.snapshot()))
		}
	}
}

func TestScheduledToolProseSupersededBySteerStillHasADiagnostic(t *testing.T) {
	const raw = "<function=inspect><parameter=scope>stale-instruction</parameter></function>"
	const steer = "Use the most recent observation."
	const final = "The current observation agrees."
	entered, release := make(chan struct{}), make(chan struct{})
	e, fixture := newScheduleCompletionHTTPEngine(t, func(w http.ResponseWriter, r *http.Request, step int, req scheduleCompletionRequest) {
		if step == 1 {
			close(entered)
			select {
			case <-release:
				writeContextFlowReply(w, req.Stream, map[string]any{"content": raw}, "stop")
			case <-r.Context().Done():
			}
			return
		}
		writeContextFlowReply(w, req.Stream, map[string]any{"content": final}, "stop")
	})
	_, turn := startScheduleCompletionTurn(t, e, "run now")
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("original request never arrived")
	}
	err := e.Steer(turn.ThreadID, steer)
	close(release)
	if err != nil {
		t.Fatal(err)
	}
	got := waitForTurn(t, e, turn.ID)
	run := waitForScheduleRun(t, e, turn.ScheduleRunID)
	reqs := fixture.snapshot()
	if got.Status != store.TurnDone || got.Final != final || run.Summary != final || len(reqs) != 2 {
		t.Fatalf("superseded scheduled check: turn=%+v run=%+v requests=%d", got, run, len(reqs))
	}
	var delivered int
	for _, message := range reqs[1].Messages {
		if strings.Contains(message.Content, "stale-instruction") {
			t.Error("superseded argument reached another generation")
		}
		if message.Role == schema.User && strings.Contains(message.Content, steer) {
			delivered++
		}
	}
	if delivered != 1 || countScheduledCorrections(t, e, turn.ID, scheduledToolProseReason) != 0 {
		t.Fatalf("human update lost or charged as automatic correction, delivered=%d", delivered)
	}
	trace, err := e.store.ReadTurnTrace(t.Context(), turn.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range trace.Events {
		if event.Kind == scheduledToolProseRejected && event.Text == raw && event.MessageID != "" {
			return
		}
	}
	t.Fatal("late human guidance erased the rejected model output from Trace")
}
