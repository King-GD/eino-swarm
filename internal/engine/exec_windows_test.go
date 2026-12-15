package engine

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/provider"
	"github.com/LubyRuffy/eino-swarm/internal/store"
	"github.com/cloudwego/eino/schema"
)

// Verify what each role actually sees at the model boundary. The model's
// next request must contain the corresponding PowerShell result even when
// an opt-in managed command setting is carried over from another platform.
func TestWindowsManagerAndWorkerExecuteTheAdvertisedShellOverHTTP(t *testing.T) {
	shell, err := exec.LookPath("powershell.exe")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Dir(shell))
	if _, err := exec.LookPath("bash"); err == nil {
		t.Fatal("unexpected bash on PATH")
	}
	var manager, worker atomic.Int32
	const workerResult = "Worker command completed."
	const final = "Both commands completed."
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req scheduleCompletionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			http.Error(w, "bad input", 400)
			return
		}
		if len(req.Messages) > 0 && replyNoScheduleClaimsFixture(t, w, req.Messages[0].Content, req.Stream, len(req.Tools)) {
			return
		}
		role, count := "worker", &worker
		described := false
		for _, entry := range req.Tools {
			f := entry.Function
			switch f.Name {
			case "spawn_agent":
				role, count = "manager", &manager
			case "exec":
				described = strings.Contains(f.Description, "PowerShell") && strings.Contains(f.Parameters.Properties["command"].Description, "PowerShell")
			case "exec_status", "wait_exec":
				t.Errorf("unavailable tool: %s", f.Name)
			}
		}
		reply := func(text string) {
			writeContextFlowReply(w, req.Stream, map[string]any{"content": text}, "stop")
		}
		result := func(id string) string {
			for _, m := range req.Messages {
				if m.Role == schema.Tool && m.ToolCallID == id {
					return m.Content
				}
			}
			t.Errorf("%s model lost receipt for %s", role, id)
			return ""
		}
		id := role + "-shell"
		switch count.Add(1) {
		case 1:
			if !described || len(req.Messages) == 0 || !strings.Contains(req.Messages[0].Content, "- Shell: powershell.exe") {
				t.Errorf("%s model received inconsistent shell or schema (PowerShell description=%v)", role, described)
			}
			args, _ := json.Marshal(map[string]any{
				"command": "[Console]::Write($env:ROLE_PROBE + [Console]::ReadLine())",
				"stdin":   "执行\n", "env": map[string]string{"ROLE_PROBE": role}, "timeout_ms": 20000,
			})
			writeSideToolCalls(w, req.Stream, sideFixtureCall(id, "exec", string(args)))
		case 2:
			data := result(id)
			var output struct {
				Stdout string
				Failed bool
				Path   string `json:"resolved_exec"`
				Millis int64  `json:"elapsed_ms"`
			}
			if err := json.Unmarshal([]byte(data), &output); err != nil || output.Failed || output.Stdout != role+"执行" || !strings.EqualFold(filepath.Base(output.Path), "powershell.exe") {
				t.Errorf("%s received wrong exec result: %s", role, data)
			}
			t.Logf("%s PowerShell elapsed_ms=%d", role, output.Millis)
			if role == "worker" {
				reply(workerResult)
				return
			}
			writeSideToolCalls(w, req.Stream, sideFixtureCall("launch", "spawn_agent", `{"role":"operator","task":"Check command execution."}`))
		case 3:
			var spawn struct {
				Agent string `json:"agent_id"`
			}
			if err := json.Unmarshal([]byte(result("launch")), &spawn); err != nil || spawn.Agent == "" {
				t.Error("missing worker identity")
				reply("Missing worker.")
				return
			}
			args, _ := json.Marshal(map[string]any{"agent_ids": []string{spawn.Agent}, "timeout_s": 24})
			writeSideToolCalls(w, req.Stream, sideFixtureCall("collect", "wait_agents", string(args)))
		default:
			if !strings.Contains(result("collect"), workerResult) {
				t.Error("worker result did not reach the manager")
			}
			reply(final)
		}
	}))
	t.Cleanup(endpoint.Close)
	e := newTestEngine(t)
	e.cfg.Swarm.AutoTitle = false
	e.cfg.Memory.Enabled, e.cfg.Memory.AutoReview = false, false
	e.cfg.Tools.Enabled = []string{"exec_session"}
	e.cfg.Models.Providers[0].BaseURL = endpoint.URL
	e.cfg.Models.Providers[0].Model = "offline-windows-shell"
	e.pool = provider.New(e.cfg)
	th, err := e.CreateThread("Windows shell", "", "")
	if err != nil {
		t.Fatal(err)
	}
	active, err := e.StartTurn(th.ID, "Check local and delegated execution.")
	if err != nil {
		t.Fatal(err)
	}
	// The two sequential commands each have a 20s limit. Wait for the
	// manager to settle before checking its durable result and both receipts.
	waitSettled(t, e, th.ID)
	turn, err := e.Store().GetTurn(active.ID)
	if err != nil {
		t.Fatal(err)
	}
	if turn.Status != store.TurnDone || turn.Final != final || manager.Load() != 4 || worker.Load() != 2 {
		t.Fatalf("turn=%s error=%s manager=%d worker=%d", turn.Status, turn.Error, manager.Load(), worker.Load())
	}
}
