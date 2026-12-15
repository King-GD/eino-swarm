package engine

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/LubyRuffy/eino-swarm/internal/config"
	"github.com/LubyRuffy/eino-swarm/internal/store"
)

// Chat formatting and the default results directory must never ask the
// model for an extra wrapper or a second copy. Planning still needs the
// correct upload location even though it cannot publish a workspace file.
func TestExplicitDeliveryInstructionsReachActualManagersAndPlanningWorkers(t *testing.T) {
	var folder atomic.Value
	var plans, workers, normal atomic.Int32
	e, _ := distillWire(t, func(w http.ResponseWriter, req scheduleCompletionRequest, _ int) {
		system := req.Messages[0].Content
		if replyNoScheduleClaimsFixture(t, w, system, req.Stream, len(req.Tools)) {
			return
		}
		done := func() { writeContextFlowReply(w, req.Stream, map[string]any{"content": "Checked."}, "stop") }
		if len(req.Tools) == 0 {
			done()
			return
		}
		root := folder.Load().(string)
		writes := requestHasTool(req, "write")
		if !strings.Contains(system, filepath.Join(root, config.TaskUploads)) ||
			!strings.Contains(system, "relative input paths") || strings.Contains(system, filepath.Join(root, config.TaskResults)) != writes {
			t.Errorf("missing task input path or wrong delivery location guidance, writable=%v", writes)
		}
		if !requestHasTool(req, "spawn_agent") {
			workers.Add(1)
			done()
			return
		}
		if strings.Contains(system, "Write in Markdown.") || !strings.Contains(system, "machine-readable") ||
			!strings.Contains(system, "without code fences") || !strings.Contains(system, "lists attached files") {
			t.Error("chat formatting overrode the requested reply format")
		}
		if writes {
			if !strings.Contains(system, "explicit destination") || !strings.Contains(system, "second copy") {
				t.Error("missing destination precedence")
			}
			normal.Add(1)
			done()
			return
		}
		switch plans.Add(1) {
		case 1:
			graphToolCall(w, req, "worker", "spawn_agent", `{"role":"scout","task":"Check the available input."}`)
		case 2:
			var child toolScopeWorkerID
			if json.Unmarshal([]byte(scriptedToolReceipt(req, "worker")), &child) != nil || child.AgentID == "" {
				t.Error("missing worker")
				done()
				return
			}
			args, _ := json.Marshal(map[string]any{"agent_ids": []string{child.AgentID}, "timeout_s": 5})
			graphToolCall(w, req, "wait", "wait_agents", string(args))
		default:
			done()
		}
	})
	e.cfg.Memory.AutoReview = false
	e.cfg.Memory.AutoDream = false
	e.cfg.Swarm.AutoTitle = false
	p, err := e.CreateProject("Fixture", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	th := distillFixtureThread(t, e, p.ID, "task locations")
	folder.Store(e.TaskFileDir(th.ID))
	attachment, err := e.SaveUpload(th.ID, "attachment.txt", writeUpload("example input"))
	if err != nil {
		t.Fatal(err)
	}
	for _, plan := range []bool{true, false} {
		if err := e.SetPlanMode(th.ID, plan); err != nil {
			t.Fatal(err)
		}
		turn, err := e.StartTurnInput(th.ID, UserInput{Text: "Check this input.", Files: []string{attachment.RelPath}})
		if err != nil {
			t.Fatal(err)
		}
		if end := waitForTurn(t, e, turn.ID); end.Status != store.TurnDone {
			t.Fatal(end.Status, end.Error)
		}
		waitSettled(t, e, th.ID)
	}
	if plans.Load() < 3 || workers.Load() != 1 || normal.Load() != 1 {
		t.Fatal(plans.Load(), workers.Load(), normal.Load())
	}
}
