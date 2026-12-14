//go:build !windows

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// The original process must generate its own calls, acknowledgements and
// handoff checkpoint. The replacement continues the same running check.
func TestReportLoopAcrossUpgrade(t *testing.T) {
	for _, env := range []string{"OPENAI_API_KEY", "OPENAI_BASE_URL", "OPENAI_MODEL", "ZWAI_MODEL_API_KEY", "ZWAI_MODEL_BASE_URL", "ZWAI_MODEL_NAME"} {
		t.Setenv(env, "")
	}
	oldBinary := os.Getenv("ZWAI_REPORT_LOOP_OLD_BINARY")
	newBinary := os.Getenv("ZWAI_REPORT_LOOP_NEW_BINARY")
	if oldBinary == "" && newBinary == "" {
		t.Skip("provide pre-guard and fixed engines via ZWAI_REPORT_LOOP_OLD_BINARY and ZWAI_REPORT_LOOP_NEW_BINARY")
	}
	if upgradeBinaryHash(t, oldBinary) == upgradeBinaryHash(t, newBinary) {
		t.Fatal("expected distinct engines")
	}
	policyPrompt := scheduleAnswerProcessPrompt(t)
	for _, rearm := range []bool{false, true} {
		t.Run(fmt.Sprintf("rearm-%t", rearm), func(t *testing.T) {
			const oldReports = 256
			const finding = "The inspection has finished."
			var managers, checks atomic.Int32
			inflight := make(chan struct{})
			fixture := &restartProcessFixture{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var input struct {
					Messages   []*schema.Message `json:"messages"`
					Tools      []json.RawMessage `json:"tools"`
					Stream     bool              `json:"stream"`
					ToolChoice string            `json:"tool_choice"`
				}
				if r.Method != "POST" || r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "" || json.NewDecoder(r.Body).Decode(&input) != nil || len(input.Messages) == 0 || input.Messages[0] == nil || input.Messages[0].Role != schema.System {
					t.Error("invalid isolated model request")
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if input.Messages[0].Content == policyPrompt {
					var cand struct {
						Messages []string `json:"messages"`
					}
					if len(input.Messages) != 2 || input.Messages[1] == nil || input.Messages[1].Role != schema.User || len(input.Tools) != 0 || input.Stream || input.ToolChoice != "none" || json.Unmarshal([]byte(input.Messages[1].Content), &cand) != nil || len(cand.Messages) != 1 || cand.Messages[0] != finding {
						t.Error("unexpected policy candidate")
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					checks.Add(1)
					fixture.reply(w, false, `{"claims":[]}`, "", "", nil)
					return
				}
				if strings.HasPrefix(input.Messages[0].Content, "Write a dense briefing of the conversation so a later turn can continue the work, and so a later memory review") && len(input.Tools) == 0 {
					t.Log("isolated post-turn session briefing")
					fixture.reply(w, input.Stream, "The inspection was completed.", "", "", nil)
					return
				}
				if !input.Stream || !strings.Contains(input.Messages[0].Content, "## Waiting") || len(input.Tools) == 0 {
					t.Errorf("unexpected model %.45s", input.Messages[0].Content)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				n := int(managers.Add(1))
				if n == oldReports+1 {
					close(inflight)
					<-r.Context().Done()
					return
				}
				if n > oldReports+2 {
					fixture.reply(w, true, "", "", "", nil)
					return
				}
				args := map[string]any{"findings": finding}
				if rearm {
					args["next_in_s"] = 120
				}
				fixture.reply(w, true, "", fmt.Sprintf("report-%d", n), "report_schedule", args)
			}))
			t.Cleanup(server.Close)
			dir := t.TempDir()
			data := filepath.Join(dir, "data")
			cfg, err := config.Load(data)
			if err != nil {
				t.Fatal(err)
			}
			cfg.Product.Mode = config.ProductModeLocal
			cfg.Models.Default = "offline-report-restart"
			cfg.Models.Providers = []config.Provider{{ID: cfg.Models.Default, BaseURL: server.URL, Model: "offline-report-restart", APIMode: config.APIModeChatCompletions, TimeoutSeconds: 40, ContextWindow: 128000}}
			cfg.Swarm.ScheduleAnswerModel = config.ScheduleAnswerChat
			cfg.Swarm.ManagerMaxIterations = 2000
			cfg.Swarm.AutoTitle, cfg.Memory.Enabled, cfg.Memory.AutoReview = false, false, false
			if err := cfg.Save(); err != nil {
				t.Fatal(err)
			}
			old := startRestartProcess(t, dir, oldBinary, "engine", "--data-dir", data, "--addr", "127.0.0.1:0")
			first := waitRestartRecord(t, data, 0, 15*time.Second, old)
			if first.PID != old.cmd.Process.Pid {
				t.Fatal("wrong private engine")
			}
			waitRestartReady(t, first.URL, 10*time.Second)
			var th struct {
				Thread store.Thread `json:"thread"`
			}
			restartJSON(t, "POST", first.URL+"/api/threads", map[string]string{"title": "Report recovery"}, 201, &th)
			var plan struct {
				Schedule store.Schedule `json:"schedule"`
			}
			restartJSON(t, "POST", first.URL+"/api/schedules", map[string]any{"title": "Inspection", "kind": "thread", "prompt": "Inspect the work.", "thread_id": th.Thread.ID, "every_s": 300}, 201, &plan)
			path := "/api/schedules/" + plan.Schedule.ID
			var turn struct {
				Turn store.Turn `json:"turn"`
			}
			restartJSON(t, "POST", first.URL+path+"/run", nil, 202, &turn)
			select {
			case <-inflight:
			case <-time.After(60 * time.Second):
				t.Fatalf("never reached original report count, managers=%d policy=%d", managers.Load(), checks.Load())
			}
			if checks.Load() != 0 {
				t.Fatal("original had already verified")
			}
			var before struct {
				Schedule store.Schedule `json:"schedule"`
			}
			restartJSON(t, "GET", first.URL+path, nil, 200, &before)
			proc, replacement := handoffUpgradePrivateEngine(t, dir, data, newBinary, old, first)
			var trace restartProcessTrace
			waitRestartCondition(t, 15*time.Second, "the recovered check", func() bool {
				trace = restartTrace(t, replacement.URL, turn.Turn.ID)
				return trace.Turn.Status != store.TurnRunning
			})
			var after struct {
				Schedule store.Schedule      `json:"schedule"`
				Runs     []store.ScheduleRun `json:"runs"`
			}
			restartJSON(t, "GET", replacement.URL+path, nil, 200, &after)
			counts := map[string]int{}
			receipts := make(map[string]string)
			for _, ev := range trace.Events {
				counts[ev.Kind]++
				if ev.Kind == "tool_result" {
					receipts[ev.ToolCallID] = ev.Text
				}
			}
			for i := 1; i <= oldReports; i++ {
				var got struct {
					OK      bool `json:"ok"`
					Pending bool `json:"report_pending"`
					Armed   bool `json:"armed_this_turn"`
				}
				body := receipts[fmt.Sprintf("report-%d", i)]
				if json.Unmarshal([]byte(body), &got) != nil || !got.OK || !got.Pending || got.Armed != rearm {
					t.Errorf("lost the original committed receipt for report %d", i)
					break
				}
			}
			var duplicate struct {
				Original string `json:"duplicate_of"`
			}
			body := receipts[fmt.Sprintf("report-%d", oldReports+2)]
			if json.Unmarshal([]byte(body), &duplicate) != nil || receipts[duplicate.Original] == "" || duplicate.Original == fmt.Sprintf("report-%d", oldReports+2) {
				t.Error("resumed call did not acknowledge the original pending finding")
			}
			t.Logf("same-turn=%t status=%s managers=%d checks=%d results=%d published=%d same-deadline=%t", trace.Turn.ID == turn.Turn.ID, trace.Turn.Status, managers.Load(), checks.Load(), counts["tool_result"], counts["schedule_report"], after.Schedule.NextRunAt.Equal(before.Schedule.NextRunAt))
			if trace.Turn.ID != turn.Turn.ID || trace.Turn.Status != store.TurnDone || managers.Load() != oldReports+2 || checks.Load() != 1 || counts["tool_result"] != oldReports+1 || counts["schedule_report"] != 1 || len(after.Runs) != 1 || after.Runs[0].TurnID != turn.Turn.ID || after.Runs[0].Status != store.ScheduleRunFindings || after.Runs[0].Summary != finding || !after.Schedule.NextRunAt.Equal(before.Schedule.NextRunAt) {
				t.Errorf("backlog repeated admissions or changed its deadline")
			}
			stopScheduleAnswerRecoveryProcess(t, proc)
		})
	}
}
